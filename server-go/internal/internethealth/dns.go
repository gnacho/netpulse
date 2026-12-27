package internethealth

import (
	"github.com/gnacho/netpulse/agent/probe"
)

const (
	// maxDNSLatencyMs: el agente espera 2 s por resolutor. Más que esto no es
	// una medida.
	maxDNSLatencyMs = 10_000
	// dnsRounds son las rondas seguidas sin DNS que hacen saltar el aviso.
	dnsRounds = 2
)

// DNSPoint es un tramo de la serie de un resolutor. LatencyMs nil = no resolvió.
type DNSPoint struct {
	TS        int64    `json:"ts"`
	LatencyMs *float64 `json:"latencyMs,omitempty"`
}

// Resolver es la serie de un resolutor (#2576) con sus totales del periodo.
type Resolver struct {
	Resolver  string   `json:"resolver"`
	LatencyMs *float64 `json:"latencyMs,omitempty"`
	FailPct   float64  `json:"failPct"`
	// Failures cuenta los fallos por estado (probe.DNSTimeout y compañía).
	Failures map[string]int `json:"failures,omitempty"`
	Points   []DNSPoint     `json:"points"`
}

// saveDNS guarda los resolutores de una ronda. Va aparte de los cortes: un DNS
// que falla no dice nada de la línea. Lo que no cuadra se descarta sin tirar
// los pings de la misma ronda.
func (s *Store) saveDNS(ts int64, results []probe.InternetDNS) error {
	if len(results) > probe.InternetMaxResolvers {
		return nil
	}
	for _, x := range results {
		if !probe.ValidInternetResolver(x.Resolver) {
			continue
		}
		status, latency := x.Status, x.LatencyMs
		switch status {
		case probe.DNSAnswered:
			if latency == nil || *latency < 0 || *latency > maxDNSLatencyMs {
				continue
			}
		case probe.DNSTimeout, probe.DNSServFail, probe.DNSRefused:
			latency = nil
		default:
			// También un estado que añada un agente más nuevo.
			status, latency = probe.DNSOther, nil
		}
		if _, err := s.db.Exec(`INSERT OR REPLACE INTO internet_dns (resolver, ts, status, latency_ms)
			VALUES (?, ?, ?, ?)`, x.Resolver, ts, status, latency); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) resolvers(from, step int64) ([]Resolver, error) {
	rows, err := s.db.Query(`SELECT resolver, status, COUNT(*), AVG(latency_ms)
		FROM internet_dns WHERE ts >= ? GROUP BY resolver, status ORDER BY resolver`, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Resolver
	totals := []int{}
	for rows.Next() {
		var name, status string
		var n int
		var latency *float64
		if err := rows.Scan(&name, &status, &n, &latency); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].Resolver != name {
			out = append(out, Resolver{Resolver: name, Failures: map[string]int{}})
			totals = append(totals, 0)
		}
		r := &out[len(out)-1]
		totals[len(totals)-1] += n
		if status == probe.DNSAnswered {
			r.LatencyMs = latency
		} else {
			r.Failures[status] += n
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Una sola conexión: hay que soltar el cursor antes de volver a consultar.
	rows.Close()
	for i := range out {
		failed := 0
		for _, n := range out[i].Failures {
			failed += n
		}
		out[i].FailPct = float64(failed) * 100 / float64(totals[i])
		if out[i].Points, err = s.dnsPoints(out[i].Resolver, from, step); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) dnsPoints(resolver string, from, step int64) ([]DNSPoint, error) {
	rows, err := s.db.Query(`SELECT MIN(ts), AVG(latency_ms) FROM internet_dns
		WHERE resolver = ? AND ts >= ? GROUP BY ts / ? ORDER BY 1`, resolver, from, step)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DNSPoint{}
	for rows.Next() {
		var p DNSPoint
		if err := rows.Scan(&p.TS, &p.LatencyMs); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// dnsDown dice si la línea va y el DNS no: en las dos últimas rondas contestó
// algún ping y no resolvió ningún resolutor. Se mira en la base de datos, así
// que sobrevive a un reinicio.
func (s *Store) dnsDown(now int64) (bool, error) {
	rows, err := s.db.Query(`SELECT p.ts, MIN(p.loss_pct) < 100,
			(SELECT COUNT(*) FROM internet_dns d WHERE d.ts = p.ts),
			(SELECT COUNT(*) FROM internet_dns d WHERE d.ts = p.ts AND d.status = ?)
		FROM internet_probes p GROUP BY p.ts ORDER BY p.ts DESC LIMIT ?`, probe.DNSAnswered, dnsRounds)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	n, next := 0, now
	for rows.Next() {
		var ts int64
		var up bool
		var asked, answered int
		if err := rows.Scan(&ts, &up, &asked, &answered); err != nil {
			return false, err
		}
		if !up || asked == 0 || answered > 0 || next-ts > maxGap.Milliseconds() {
			return false, nil
		}
		n, next = n+1, ts
	}
	return n == dnsRounds, rows.Err()
}
