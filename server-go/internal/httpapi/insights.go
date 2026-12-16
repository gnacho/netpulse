// insights.go - informes de Insights (#2374):
//
//	GET /api/reports/outages?days=30&gapMin=15  - huecos de datos por unidad con
//	                                              contexto previo (sin afirmar causa)
//	GET /api/reports/busiest?days=30&by=traffic|cpu|latency&n=5 - horas punta
//	                                              sobre metrics_buckets (5 min)
//	GET /api/reports/presence-week?days=14      - mapa semanal (dia x hora) de
//	                                              presencia de clientes (UTС)
package httpapi

import (
	"database/sql"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/deviceevents"
)

// outageEntry es un hueco de datos de una unidad. StartTs/EndTs son el
// último bucket con datos antes del hueco y el primero despues; la duracion
// descuenta el bucket que representa el ultimo dato (5 min). El contexto
// (ultima latencia/CPU/RAM y si la latencia venia subiendo) nunca es una
// causa: solo lo medido justo antes.
type outageEntry struct {
	RouterID         string   `json:"routerId"`
	StartTs          int64    `json:"startTs"`
	EndTs            int64    `json:"endTs"`
	DurationMin      int      `json:"durationMin"`
	LastLatencyMs    *float64 `json:"lastLatencyMs,omitempty"`
	LastCPU          *float64 `json:"lastCpu,omitempty"`
	LastRAM          *float64 `json:"lastRam,omitempty"`
	LatencyWasRising bool     `json:"latencyWasRising,omitempty"`
}

// handleOutagesReport sirve GET /api/reports/outages.
func (s *server) handleOutagesReport(w http.ResponseWriter, r *http.Request) {
	days := 30
	if raw := r.URL.Query().Get("days"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 90 {
			writeError(w, http.StatusBadRequest, "invalid_query", "days must be an integer between 1 and 90")
			return
		}
		days = v
	}
	gapMin := 15
	if raw := r.URL.Query().Get("gapMin"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 5 || v > 240 {
			writeError(w, http.StatusBadRequest, "invalid_query", "gapMin must be an integer between 5 and 240")
			return
		}
		gapMin = v
	}
	if s.cfg != nil && s.cfg.DemoMode {
		writeJSON(w, http.StatusOK, map[string]any{"items": demoOutages(days, gapMin), "days": days, "gapMin": gapMin})
		return
	}
	now := time.Now().UTC()
	since := now.Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
	minGapMS := int64(gapMin+minPerBucket) * 60 * 1000
	rows, err := s.db.Query(`
		SELECT router_id, bucket_ts, prev_ts, prev_lat, prev_cpu, prev_ram, lat_base
		FROM (
			SELECT router_id, bucket_ts, lat_avg, cpu_avg, ram_avg,
			       LAG(bucket_ts) OVER (PARTITION BY router_id ORDER BY bucket_ts) AS prev_ts,
			       LAG(lat_avg) OVER (PARTITION BY router_id ORDER BY bucket_ts) AS prev_lat,
			       LAG(cpu_avg) OVER (PARTITION BY router_id ORDER BY bucket_ts) AS prev_cpu,
			       LAG(ram_avg) OVER (PARTITION BY router_id ORDER BY bucket_ts) AS prev_ram,
			       AVG(lat_avg) OVER (PARTITION BY router_id ORDER BY bucket_ts ROWS BETWEEN 13 PRECEDING AND 2 PRECEDING) AS lat_base
			FROM metrics_buckets
			WHERE bucket_ts >= ? AND bucket_ts <= ?
		)
		WHERE prev_ts IS NOT NULL AND bucket_ts - prev_ts >= ?
		ORDER BY prev_ts DESC
		LIMIT 200`, since, now.UnixMilli(), minGapMS)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error")
		return
	}
	defer rows.Close()
	out := []outageEntry{}
	for rows.Next() {
		var rid string
		var bucket, prev int64
		var lat, cpu, ram, base sql.NullFloat64
		if err := rows.Scan(&rid, &bucket, &prev, &lat, &cpu, &ram, &base); err != nil {
			continue
		}
		e := outageEntry{
			RouterID:    rid,
			StartTs:     prev,
			EndTs:       bucket,
			DurationMin: int((bucket - prev - db.BucketMS) / 60000),
		}
		if e.DurationMin < 1 {
			e.DurationMin = 1
		}
		if lat.Valid {
			v := lat.Float64
			e.LastLatencyMs = &v
		}
		if cpu.Valid {
			v := cpu.Float64
			e.LastCPU = &v
		}
		if ram.Valid {
			v := ram.Float64
			e.LastRAM = &v
		}
		// "latencia ya degradandose": el ultimo bucket previo esta >=25% por
		// encima de la media de la hora anterior (solo contexto, no causa).
		if lat.Valid && base.Valid && base.Float64 > 0 && lat.Float64 >= base.Float64*1.25 {
			e.LatencyWasRising = true
		}
		out = append(out, e)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "days": days, "gapMin": gapMin})
}

// busiestEntry es una hora punta de la flota sobre metrics_buckets.
type busiestEntry struct {
	HourMs      int64    `json:"hourMs"` // inicio de la hora UTC en ms
	TrafficMbps float64  `json:"trafficMbps"`
	CPU         float64  `json:"cpu"`
	RAM         float64  `json:"ram"`
	LatencyMs   *float64 `json:"latencyMs"`
	Routers     int      `json:"routers"`
	Samples     int      `json:"samples"`
}

// handleBusiestReport sirve GET /api/reports/busiest. "traffic" es la media
// de (rx+tx) en Mbps por bucket-router (no suma entre unidades, para no contar
// dos veces el mismo trafico en gateway y AP); cpu/latency son medias.
func (s *server) handleBusiestReport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	days := 30
	if raw := q.Get("days"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 90 {
			writeError(w, http.StatusBadRequest, "invalid_query", "days must be an integer between 1 and 90")
			return
		}
		days = v
	}
	by := q.Get("by")
	if by == "" {
		by = "traffic"
	}
	var orderBy string
	switch by {
	case "traffic":
		orderBy = "traffic_mbps DESC"
	case "cpu":
		orderBy = "cpu_avg DESC"
	case "latency":
		orderBy = "lat_avg DESC"
	default:
		writeError(w, http.StatusBadRequest, "invalid_query", "by must be traffic, cpu or latency")
		return
	}
	n := 5
	if raw := q.Get("n"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 20 {
			writeError(w, http.StatusBadRequest, "invalid_query", "n must be an integer between 1 and 20")
			return
		}
		n = v
	}
	if s.cfg != nil && s.cfg.DemoMode {
		writeJSON(w, http.StatusOK, map[string]any{"items": demoBusiest(by, n), "days": days, "by": by, "n": n})
		return
	}
	now := time.Now().UTC()
	since := now.Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
	having := ""
	if by == "latency" {
		having = "HAVING AVG(lat_avg) IS NOT NULL"
	}
	query := fmt.Sprintf(`
		SELECT (bucket_ts / 3600000) AS hour,
		       AVG((COALESCE(rx_avg,0)+COALESCE(tx_avg,0)) / 1048576.0) AS traffic_mbps,
		       AVG(cpu_avg) AS cpu_avg,
		       AVG(ram_avg) AS ram_avg,
		       AVG(lat_avg) AS lat_avg,
		       COUNT(DISTINCT router_id) AS routers,
		       COUNT(*) AS samples
		FROM metrics_buckets
		WHERE bucket_ts >= ? AND bucket_ts <= ?
		GROUP BY hour
		%s
		ORDER BY %s
		LIMIT ?`, having, orderBy)
	rows, err := s.db.Query(query, since, now.UnixMilli(), n)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error")
		return
	}
	defer rows.Close()
	out := []busiestEntry{}
	for rows.Next() {
		var hour int64
		var traffic, cpu, ram, lat sql.NullFloat64
		var routers, samples int
		if err := rows.Scan(&hour, &traffic, &cpu, &ram, &lat, &routers, &samples); err != nil {
			continue
		}
		e := busiestEntry{HourMs: hour * 3600000, Routers: routers, Samples: samples}
		if traffic.Valid {
			e.TrafficMbps = traffic.Float64
		}
		if cpu.Valid {
			e.CPU = cpu.Float64
		}
		if ram.Valid {
			e.RAM = ram.Float64
		}
		if lat.Valid {
			v := lat.Float64
			e.LatencyMs = &v
		}
		out = append(out, e)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "days": days, "by": by, "n": n})
}

// presenceWeekCell es una celda del mapa semanal de presencia (dia x hora UTC).
type presenceWeekCell struct {
	Dow         int     `json:"dow"` // 0 = lunes ... 6 = domingo
	Hour        int     `json:"hour"`
	ClientHours float64 `json:"clientHours"`
	Clients     int     `json:"clients"`
}

// handlePresenceWeekReport sirve GET /api/reports/presence-week: cuantas
// horas-cliente estuvieron online los clientes en cada dia de la semana y hora
// (UTC) en los ultimos `days` dias, a partir de los mismos intervalos de
// presencia que /api/devices/{mac}/presence (retencion existente, sin
// almacenamiento nuevo).
func (s *server) handlePresenceWeekReport(w http.ResponseWriter, r *http.Request) {
	days := 14
	if raw := r.URL.Query().Get("days"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 30 {
			writeError(w, http.StatusBadRequest, "invalid_query", "days must be an integer between 1 and 30")
			return
		}
		days = v
	}
	if s.cfg != nil && s.cfg.DemoMode {
		cells, maxHours, clients := demoPresenceWeek(days)
		writeJSON(w, http.StatusOK, map[string]any{"days": days, "cells": cells, "maxClientHours": maxHours, "clients": clients})
		return
	}
	now := time.Now().UTC()
	nowMs := now.UnixMilli()
	since := now.Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
	rows, err := s.db.Query(`SELECT DISTINCT mac FROM device_events WHERE ts_ms >= ?`, since)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error")
		return
	}
	var macs []macaddr.MAC
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			continue
		}
		if m, perr := macaddr.Parse(raw); perr == nil {
			macs = append(macs, m)
		}
	}
	rows.Close()

	var hoursMs [7][24]float64
	var cellClients [7][24]map[string]struct{}
	for i := 0; i < 7; i++ {
		for h := 0; h < 24; h++ {
			cellClients[i][h] = map[string]struct{}{}
		}
	}
	clientsWithData := 0
	for _, mac := range macs {
		ivs, err := deviceevents.Intervals(s.db.DB, mac, since)
		if err != nil {
			continue
		}
		hadSpan := false
		for _, iv := range ivs {
			sMs := iv.StartMs
			if sMs < since {
				sMs = since
			}
			eMs := nowMs
			if iv.EndMs != nil && *iv.EndMs < eMs {
				eMs = *iv.EndMs
			}
			if eMs <= sMs {
				continue
			}
			hadSpan = true
			for t := sMs; t < eMs; {
				tt := time.UnixMilli(t).UTC()
				next := time.Date(tt.Year(), tt.Month(), tt.Day(), tt.Hour()+1, 0, 0, 0, time.UTC).UnixMilli()
				if next > eMs {
					next = eMs
				}
				dow := (int(tt.Weekday()) + 6) % 7
				hoursMs[dow][tt.Hour()] += float64(next - t)
				cellClients[dow][tt.Hour()][mac.String()] = struct{}{}
				t = next
			}
		}
		if hadSpan {
			clientsWithData++
		}
	}
	cells := []presenceWeekCell{}
	maxHours := 0.0
	for dow := 0; dow < 7; dow++ {
		for h := 0; h < 24; h++ {
			ch := math.Round(hoursMs[dow][h]/36000) / 100 // ms -> horas, 2 decimales
			if ch <= 0 {
				continue
			}
			if ch > maxHours {
				maxHours = ch
			}
			cells = append(cells, presenceWeekCell{
				Dow: dow, Hour: h, ClientHours: ch, Clients: len(cellClients[dow][h]),
			})
		}
	}
	sort.Slice(cells, func(i, j int) bool {
		if cells[i].Dow != cells[j].Dow {
			return cells[i].Dow < cells[j].Dow
		}
		return cells[i].Hour < cells[j].Hour
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"days": days, "cells": cells, "maxClientHours": maxHours, "clients": clientsWithData,
	})
}

// --- datos sinteticos del modo demo (deterministas, sin red) ----------------

func demoOutages(days, gapMin int) []outageEntry {
	now := time.Now().UTC().Truncate(time.Minute).UnixMilli()
	f := func(v float64) *float64 { return &v }
	dur := int64(gapMin+27) * 60000
	if days < 2 {
		dur = int64(gapMin+4) * 60000
	}
	return []outageEntry{
		{RouterID: "flint2", StartTs: now - 26*3600*1000, EndTs: now - 26*3600*1000 + dur, DurationMin: int(dur / 60000), LastLatencyMs: f(18.4), LastCPU: f(41), LastRAM: f(52), LatencyWasRising: true},
		{RouterID: "living", StartTs: now - 3*24*3600*1000, EndTs: now - 3*24*3600*1000 + dur, DurationMin: int(dur / 60000), LastLatencyMs: f(3.2), LastCPU: f(12), LastRAM: f(38)},
		{RouterID: "patio", StartTs: now - 6*24*3600*1000, EndTs: now - 6*24*3600*1000 + dur, DurationMin: int(dur / 60000), LastLatencyMs: f(8.9), LastCPU: f(31), LastRAM: f(57), LatencyWasRising: true},
	}
}

func demoBusiest(by string, n int) []busiestEntry {
	now := time.Now().UTC().Truncate(time.Hour).UnixMilli()
	base := []busiestEntry{
		{HourMs: now - 14*24*3600*1000, TrafficMbps: 148.6, CPU: 54, RAM: 61, LatencyMs: floatPtr(9.8), Routers: 4, Samples: 66},
		{HourMs: now - 9*24*3600*1000, TrafficMbps: 96.4, CPU: 71, RAM: 66, LatencyMs: floatPtr(12.4), Routers: 4, Samples: 67},
		{HourMs: now - 5*24*3600*1000, TrafficMbps: 121.2, CPU: 47, RAM: 58, LatencyMs: floatPtr(7.9), Routers: 4, Samples: 70},
		{HourMs: now - 2*24*3600*1000, TrafficMbps: 84.5, CPU: 39, RAM: 55, LatencyMs: floatPtr(15.1), Routers: 4, Samples: 68},
		{HourMs: now - 24*3600*1000, TrafficMbps: 67.3, CPU: 33, RAM: 51, LatencyMs: floatPtr(6.6), Routers: 4, Samples: 69},
	}
	sort.SliceStable(base, func(i, j int) bool {
		switch by {
		case "cpu":
			return base[i].CPU > base[j].CPU
		case "latency":
			return *base[i].LatencyMs > *base[j].LatencyMs
		default:
			return base[i].TrafficMbps > base[j].TrafficMbps
		}
	})
	if n > len(base) {
		n = len(base)
	}
	return base[:n]
}

func floatPtr(v float64) *float64 { return &v }

func demoPresenceWeek(days int) ([]presenceWeekCell, float64, int) {
	cells := []presenceWeekCell{}
	maxH := 0.0
	for dow := 0; dow < 7; dow++ {
		for h := 0; h < 24; h++ {
			var ch float64
			switch {
			case h >= 8 && h < 23:
				ch = 2.4 + float64((dow*3+h*5)%7)
				if dow >= 5 && h >= 10 {
					ch += 2
				}
			case h == 23 || h == 7:
				ch = 0.8
			default:
				ch = 0.2
			}
			if days < 7 { // menos dias = menos horas acumuladas
				ch = math.Round(ch*float64(days)/7*100) / 100
			}
			if ch <= 0 {
				continue
			}
			if ch > maxH {
				maxH = ch
			}
			cells = append(cells, presenceWeekCell{Dow: dow, Hour: h, ClientHours: ch, Clients: 3 + (dow+h)%6})
		}
	}
	return cells, maxH, 12
}
