// Package internethealth: salud de la conexión a Internet (#335).
//
// El router principal hace ping a unos pocos objetivos y manda las rondas con
// su propia hora. Aquí se guardan y se decide qué es un corte: que no conteste
// NINGÚN objetivo en dos rondas seguidas. Un objetivo caído solo es problema de
// ese objetivo.
package internethealth

import (
	"database/sql"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
)

const (
	// Retention cubre las vistas de 24 h, 7 días y 30 días.
	Retention = 30 * 24 * time.Hour
	// OutageRetention: los cortes son pocos y se miran a largo plazo.
	OutageRetention = 365 * 24 * time.Hour
	// outageRounds son las rondas seguidas sin respuesta que hacen un corte.
	outageRounds = 2
	// maxGap: sin rondas durante más tiempo nadie estaba midiendo (router
	// apagado, agente parado) y ese hueco no puede contar como corte.
	maxGap = 25 * time.Minute
	// maxAge y maxAhead acotan la hora que dice el router.
	maxAge    = 48 * time.Hour
	maxAhead  = 5 * time.Minute
	maxPoints = 360
)

// Outage es un corte. EndedAt nil = sigue abierto.
type Outage struct {
	StartedAt int64  `json:"startedAt"`
	EndedAt   *int64 `json:"endedAt,omitempty"`
	Break     *Break `json:"break,omitempty"`
}

// Point es un tramo de la serie de un objetivo. LatencyMs nil = no contestó.
type Point struct {
	TS        int64    `json:"ts"`
	LatencyMs *float64 `json:"latencyMs,omitempty"`
	LossPct   float64  `json:"lossPct"`
}

// Target es la serie de un objetivo con sus medias del periodo.
type Target struct {
	Target    string   `json:"target"`
	LatencyMs *float64 `json:"latencyMs,omitempty"`
	LossPct   float64  `json:"lossPct"`
	Points    []Point  `json:"points"`
}

// Report es lo que pinta la pantalla para un periodo.
type Report struct {
	LastAt    int64    `json:"lastAt,omitempty"` // última ronda recibida (ms)
	Down      bool     `json:"down"`
	Targets   []Target `json:"targets"`
	Outages   []Outage `json:"outages"`
	DowntimeS int64    `json:"downtimeS"`
	StepS     int64    `json:"step"`
	NeverUp   bool     `json:"neverUp"` // hay rondas y nadie ha contestado nunca
	// DNS y DNSDown (#2576) no cuentan para Down ni para los cortes.
	DNS     []Resolver `json:"dns,omitempty"`
	DNSDown bool       `json:"dnsDown,omitempty"` // la línea va y el DNS no contesta
}

// Store guarda las rondas y lleva la cuenta del corte en curso.
type Store struct {
	db  *sql.DB
	now func() time.Time

	mu        sync.Mutex
	lastTs    int64 // última ronda procesada (ms)
	seenUp    bool  // algún objetivo ha contestado alguna vez
	fails     int
	failSince int64
	open      int64 // started_at del corte abierto, 0 = ninguno
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS internet_probes (
  target TEXT NOT NULL,
  ts INTEGER NOT NULL,
  latency_ms REAL,
  loss_pct REAL NOT NULL,
  PRIMARY KEY (target, ts)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS idx_internet_probes_ts ON internet_probes(ts);

CREATE TABLE IF NOT EXISTS internet_outages (
  started_at INTEGER PRIMARY KEY,
  ended_at INTEGER
);

CREATE TABLE IF NOT EXISTS internet_traces (
  ts INTEGER PRIMARY KEY,
  up INTEGER NOT NULL,
  trace TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS internet_dns (
  resolver TEXT NOT NULL,
  ts INTEGER NOT NULL,
  status TEXT NOT NULL,
  latency_ms REAL,
  PRIMARY KEY (resolver, ts)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS idx_internet_dns_ts ON internet_dns(ts);
`

// NewStore crea el store, aplica el esquema y retoma el corte abierto.
func NewStore(db *sql.DB) (*Store, error) {
	if _, err := db.Exec(schemaSQL); err != nil {
		return nil, fmt.Errorf("internet_health schema: %w", err)
	}
	s := &Store{db: db, now: time.Now}
	if err := db.QueryRow(`SELECT COALESCE(MAX(ts), 0),
		EXISTS(SELECT 1 FROM internet_probes WHERE loss_pct < 100),
		COALESCE((SELECT MAX(started_at) FROM internet_outages WHERE ended_at IS NULL), 0)
		FROM internet_probes`).Scan(&s.lastTs, &s.seenUp, &s.open); err != nil {
		return nil, fmt.Errorf("internet_health state: %w", err)
	}
	return s, nil
}

// Record procesa las rondas de un push, de la más vieja a la más nueva. Una ya
// vista se ignora: el agente reenvía las que no sabe si llegaron.
func (s *Store) Record(rounds []probe.InternetRound) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for _, r := range rounds {
		ts := r.Ts * 1000
		if ts <= s.lastTs || len(r.Results) == 0 || len(r.Results) > probe.InternetMaxTargets ||
			ts < now.Add(-maxAge).UnixMilli() || ts > now.Add(maxAhead).UnixMilli() {
			continue
		}
		if err := s.record(ts, r); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) record(ts int64, r probe.InternetRound) error {
	for _, x := range r.Results {
		if !probe.ValidInternetTarget(x.Target) {
			continue
		}
		if _, err := s.db.Exec(`INSERT OR REPLACE INTO internet_probes (target, ts, latency_ms, loss_pct)
			VALUES (?, ?, ?, ?)`, x.Target, ts, x.LatencyMs, min(max(x.LossPct, 0), 100)); err != nil {
			return err
		}
	}
	if err := s.saveTrace(ts, !r.Failed(), r.Trace); err != nil {
		return err
	}
	if err := s.saveDNS(ts, r.DNS); err != nil {
		return err
	}
	prev := s.lastTs
	s.lastTs = ts
	if prev > 0 && ts-prev > maxGap.Milliseconds() {
		// Nadie midió en ese hueco: el corte se cierra donde se dejó de ver.
		s.fails = 0
		if err := s.close(prev); err != nil {
			return err
		}
	}
	if !r.Failed() {
		s.fails, s.seenUp = 0, true
		return s.close(ts)
	}
	if s.fails == 0 {
		s.failSince = ts
	}
	s.fails++
	// Si nunca ha contestado nadie, la red filtra el ping: no es un corte.
	if s.open != 0 || !s.seenUp || s.fails < outageRounds {
		return nil
	}
	if _, err := s.db.Exec("INSERT OR IGNORE INTO internet_outages (started_at) VALUES (?)", s.failSince); err != nil {
		return err
	}
	s.open = s.failSince
	return nil
}

func (s *Store) close(ts int64) error {
	if s.open == 0 {
		return nil
	}
	_, err := s.db.Exec("UPDATE internet_outages SET ended_at = ? WHERE started_at = ?", max(ts, s.open), s.open)
	if err == nil {
		s.open = 0
	}
	return err
}

// Report resume el periodo que acaba ahora.
func (s *Store) Report(span time.Duration) (Report, error) {
	s.mu.Lock()
	out := Report{LastAt: s.lastTs, NeverUp: s.lastTs > 0 && !s.seenUp}
	open := s.open
	s.mu.Unlock()

	now := s.now().UnixMilli()
	from := now - span.Milliseconds()
	out.Down = open != 0 && now-out.LastAt <= maxGap.Milliseconds()
	step := max(span.Milliseconds()/maxPoints, 1000)
	out.StepS = step / 1000

	var err error
	if out.Targets, err = s.targets(from, step); err != nil {
		return out, err
	}
	if out.DNS, err = s.resolvers(from, step); err != nil {
		return out, err
	}
	if out.DNSDown, err = s.dnsDown(now); err != nil {
		return out, err
	}
	out.Outages = []Outage{}
	rows, err := s.db.Query(`SELECT started_at, ended_at FROM internet_outages
		WHERE ended_at IS NULL OR ended_at >= ? ORDER BY started_at DESC`, from)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var o Outage
		if err := rows.Scan(&o.StartedAt, &o.EndedAt); err != nil {
			return out, err
		}
		end := now
		switch {
		case o.EndedAt != nil:
			end = *o.EndedAt
		case !out.Down:
			// Abierto pero sin rondas desde hace rato: hasta donde se vio.
			end = max(out.LastAt, o.StartedAt)
			o.EndedAt = &end
		}
		out.DowntimeS += max(end-max(o.StartedAt, from), 0) / 1000
		out.Outages = append(out.Outages, o)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	// Una sola conexión: hay que soltar el cursor antes de volver a consultar.
	rows.Close()
	for i := range out.Outages {
		o := &out.Outages[i]
		to := now
		if o.EndedAt != nil {
			to = *o.EndedAt
		}
		if o.Break, err = s.breakOf(o.StartedAt, to); err != nil {
			return out, err
		}
	}
	return out, nil
}

func (s *Store) targets(from, step int64) ([]Target, error) {
	rows, err := s.db.Query(`SELECT target, MIN(ts), AVG(latency_ms), AVG(loss_pct), COUNT(latency_ms), COUNT(*)
		FROM internet_probes WHERE ts >= ? GROUP BY target, ts / ? ORDER BY target, 2`, from, step)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Target{}
	var lat, loss float64
	var answered, total int
	flush := func() {
		if len(out) == 0 {
			return
		}
		t := &out[len(out)-1]
		if answered > 0 {
			v := lat / float64(answered)
			t.LatencyMs = &v
		}
		t.LossPct = loss / float64(total)
		lat, loss, answered, total = 0, 0, 0, 0
	}
	for rows.Next() {
		var name string
		var p Point
		var ok, n int
		if err := rows.Scan(&name, &p.TS, &p.LatencyMs, &p.LossPct, &ok, &n); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].Target != name {
			flush()
			out = append(out, Target{Target: name})
		}
		if p.LatencyMs != nil {
			lat += *p.LatencyMs * float64(ok)
		}
		loss += p.LossPct * float64(n)
		answered += ok
		total += n
		t := &out[len(out)-1]
		t.Points = append(t.Points, p)
	}
	flush()
	return out, rows.Err()
}

// NightlyJob purga lo que sale de retención.
func (s *Store) NightlyJob() {
	now := s.now()
	for q, keep := range map[string]time.Duration{
		"DELETE FROM internet_probes WHERE ts < ?":        Retention,
		"DELETE FROM internet_dns WHERE ts < ?":           Retention,
		"DELETE FROM internet_outages WHERE ended_at < ?": OutageRetention,
		"DELETE FROM internet_traces WHERE ts < ?":        OutageRetention,
	} {
		if _, err := s.db.Exec(q, now.Add(-keep).UnixMilli()); err != nil {
			log.Printf("[netpulse:internethealth] purge error: %v", err)
		}
	}
}
