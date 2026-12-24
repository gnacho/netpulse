package adapters

import (
	"testing"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/db"
)

// openLiveTestDB abre una BD SQLite real en un dir temporal (patrón de
// db/rollup_test.go, pero en el paquete adapters para probar wanDayStats).
func openLiveTestDB(t *testing.T) *db.DB {
	t.Helper()
	dataDir := t.TempDir()
	d, err := db.Open(dataDir)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func insertMetric(t *testing.T, d *db.DB, routerID string, ts time.Time, rxBps float64) {
	t.Helper()
	_, err := d.Exec(
		"INSERT INTO metrics (router_id, ts, cpu, ram, temp, latency_ms, rx_bps, tx_bps) VALUES (?,?,0,0,0,0,?,0)",
		routerID, ts.UnixMilli(), rxBps)
	if err != nil {
		t.Fatalf("insert metric: %v", err)
	}
}

// Reloj fijo: 12-Ago-2026 21:00 local (ventana "hoy" = 12-Ago 00:00–23:59).
func fixedNow() time.Time {
	return time.Date(2026, 8, 12, 21, 0, 0, 0, time.Local)
}

// wanDayStats calcula pico de hoy, media y total 24h desde la tabla raw del
// gateway (issue #169: solo la demo poblaba estos campos en live).
func TestWanDayStats(t *testing.T) {
	d := openLiveTestDB(t)
	l := &Live{db: d, now: fixedNow}
	now := fixedNow()

	// Ayer (fuera del rango de hoy, pero 2 muestras dentro de la ventana 24h
	// si caen >= now-24h). now-24h = 11-Ago 21:00.
	insertMetric(t, d, "gw", now.Add(-25*time.Hour), 10e6) // 11-Ago 20:00 → fuera de 24h
	insertMetric(t, d, "gw", now.Add(-24*time.Hour), 20e6) // 11-Ago 21:00 → dentro (borde)
	// Hoy (12-Ago): pico a las 15:00 con 90 Mbps.
	insertMetric(t, d, "gw", time.Date(2026, 8, 12, 10, 0, 0, 0, time.Local), 30e6)
	insertMetric(t, d, "gw", time.Date(2026, 8, 12, 15, 0, 0, 0, time.Local), 90e6)
	insertMetric(t, d, "gw", time.Date(2026, 8, 12, 18, 0, 0, 0, time.Local), 50e6)
	// Otro router: no debe contaminar las stats del gateway.
	insertMetric(t, d, "rt2", time.Date(2026, 8, 12, 15, 0, 0, 0, time.Local), 999e6)

	res := l.wanDayStats("gw")
	if res.peakMbps != 90 {
		t.Fatalf("peakMbps=%v, esperaba 90", res.peakMbps)
	}
	if res.peakTime != "15:00" {
		t.Fatalf("peakTime=%q, esperaba 15:00", res.peakTime)
	}
	// Media de los 4 puntos del gateway dentro de 24h: (20+30+90+50)/4 = 47.5.
	if res.avgMbps != 47.5 {
		t.Fatalf("avgMbps=%v, esperaba 47.5", res.avgMbps)
	}
	// Total: cada muestra vale por el tiempo desde la anterior, con tope de
	// 10 min porque aquí van separadas horas. La primera no tiene anterior:
	// (30+90+50)e6 × 600 / 8 = 1.275e10 bytes.
	// #899: bytes crudos; el formateo con locale vive en el cliente.
	if res.totalBytes != 1.275e10 {
		t.Fatalf("totalBytes=%v, esperaba 1.275e10", res.totalBytes)
	}
}

// #2532: una hora a 8 Mbps son 3,6 GB, no 86,4. Ni recién instalado ni con el
// servidor parado casi todo el día se rellena el tiempo sin muestras.
func TestWanDayStatsTotalWithGaps(t *testing.T) {
	hour := func(d *db.DB, end time.Time) {
		for i := 0; i <= 360; i++ {
			insertMetric(t, d, "gw", end.Add(-time.Duration(i)*10*time.Second), 8e6)
		}
	}
	d := openLiveTestDB(t)
	l := &Live{db: d, now: fixedNow}
	hour(d, fixedNow())
	if got := l.wanDayStats("gw").totalBytes; got != 3.6e9 {
		t.Fatalf("instalación nueva: %v bytes, esperaba 3.6e9", got)
	}
	// Otra hora 20 h antes: 7,2 GB más el tope de un hueco (0,6 GB).
	hour(d, fixedNow().Add(-20*time.Hour))
	got := l.wanDayStats("gw")
	if got.totalBytes != 7.8e9 {
		t.Fatalf("tras un corte: %v bytes, esperaba 7.8e9", got.totalBytes)
	}
	if st := l.wanRangeStats("gw")["24h"]; st.TotalBytes != got.totalBytes || st.AvgMbps != got.avgMbps {
		t.Fatalf("dos cifras para las mismas 24 h: %+v y %+v", st, got)
	}
}

// wanDayStats con gateway sin datos: devuelve los marcadores "—"/0 de partida
// (no pánico, no datos inventados).
func TestWanDayStatsSinDatos(t *testing.T) {
	d := openLiveTestDB(t)
	l := &Live{db: d, now: fixedNow}
	res := l.wanDayStats("gw")
	if res.peakMbps != 0 || res.avgMbps != 0 {
		t.Fatalf("stats sin datos deberían ser 0: %+v", res)
	}
	if res.peakTime != "—" || res.totalBytes != 0 {
		t.Fatalf("marcadores sin datos deberían ser '—': %+v", res)
	}
}

// wanDayStats sin BD (db nil, p. ej. modo demo): cero y "—" sin pánico.
func TestWanDayStatsSinBD(t *testing.T) {
	l := &Live{db: nil}
	res := l.wanDayStats("gw")
	if res.peakMbps != 0 || res.avgMbps != 0 || res.totalBytes != 0 {
		t.Fatalf("sin BD debería devolver zeros/'—': %+v", res)
	}
}

// latencySpark24h: solo muestras con sonda (latency_ms NOT NULL) dentro de
// la ventana 24h, en orden (#1148).
func TestLatencySpark24h(t *testing.T) {
	d := openLiveTestDB(t)
	l := &Live{db: d, now: fixedNow}
	now := fixedNow()

	insertLatency := func(ts time.Time, lat *float64) {
		t.Helper()
		if lat != nil {
			if _, err := d.Exec(
				"INSERT INTO metrics (router_id, ts, cpu, ram, temp, latency_ms, rx_bps, tx_bps) VALUES ('gw', ?, 0,0,0, ?, 0, 0)",
				ts.UnixMilli(), *lat); err != nil {
				t.Fatalf("insert: %v", err)
			}
			return
		}
		// Muestra sin sonda (latency_ms NULL): no debe entrar en la serie.
		if _, err := d.Exec(
			"INSERT INTO metrics (router_id, ts, cpu, ram, temp, rx_bps, tx_bps) VALUES ('gw', ?, 0,0,0, 0, 0)",
			ts.UnixMilli()); err != nil {
			t.Fatalf("insert null: %v", err)
		}
	}
	f := func(v float64) *float64 { return &v }

	insertLatency(now.Add(-25*time.Hour), f(99)) // fuera de ventana
	insertLatency(now.Add(-3*time.Hour), f(20))
	insertLatency(now.Add(-2*time.Hour), f(12.5))
	insertLatency(now.Add(-1*time.Hour), nil) // NULL: fuera
	insertLatency(now.Add(-30*time.Minute), f(25))
	// Otra unidad: no contamina.
	if _, err := d.Exec(
		"INSERT INTO metrics (router_id, ts, cpu, ram, temp, latency_ms, rx_bps, tx_bps) VALUES ('rt2', ?, 0,0,0, 77, 0, 0)",
		now.Add(-2*time.Hour).UnixMilli()); err != nil {
		t.Fatalf("insert rt2: %v", err)
	}

	got := l.latencySpark24h("gw")
	if len(got) != 3 {
		t.Fatalf("len=%d, want 3 muestras en ventana con sonda", len(got))
	}
	if got[0] != 20 || got[1] != 12.5 || got[2] != 25 {
		t.Fatalf("serie = %v, want [20 12.5 25] en orden temporal", got)
	}
}
