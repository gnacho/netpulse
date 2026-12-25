package internethealth

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"

	"github.com/gnacho/netpulse/agent/probe"
)

// maxHops acota lo que se guarda de una traza.
const maxHops = 30

// Break dice hasta dónde llegaba la ruta durante un corte (#343). Se compara
// por profundidad y no por IP: el operador reparte el tráfico y el mismo salto
// contesta con direcciones distintas de una traza a otra.
type Break struct {
	// Kind: noRoute (el router no tenía salida), first (no contestó ni el
	// primer salto), hop (se paró tras Hop) o normal (llegó como siempre).
	Kind  string `json:"kind"`
	Hop   int    `json:"hop,omitempty"`
	IP    string `json:"ip,omitempty"`
	Usual int    `json:"usual,omitempty"` // saltos que contestan normalmente
}

func (s *Store) saveTrace(ts int64, up bool, t *probe.InternetTrace) error {
	if t == nil || len(t.Hops) > maxHops || (up && len(t.Hops) == 0) {
		return nil
	}
	for _, h := range t.Hops {
		if _, err := netip.ParseAddr(h.IP); h.IP != "" && err != nil {
			return nil
		}
	}
	raw, err := json.Marshal(t)
	if err != nil {
		return err
	}
	_, err = s.db.Exec("INSERT OR REPLACE INTO internet_traces (ts, up, trace) VALUES (?, ?, ?)", ts, up, string(raw))
	return err
}

// breakOf compara la traza hecha durante el corte con la última buena anterior.
// nil = no hay con qué decirlo.
func (s *Store) breakOf(from, to int64) (*Break, error) {
	bad, err := s.traceAt("SELECT trace FROM internet_traces WHERE up = 0 AND ts BETWEEN ? AND ? ORDER BY ts LIMIT 1", from, to)
	if bad == nil || err != nil {
		return nil, err
	}
	if bad.NoRoute {
		return &Break{Kind: "noRoute"}, nil
	}
	good, err := s.traceAt("SELECT trace FROM internet_traces WHERE up = 1 AND ts < ? ORDER BY ts DESC LIMIT 1", from)
	if good == nil || err != nil {
		return nil, err
	}
	b := &Break{Kind: "hop", Hop: len(bad.Hops), Usual: len(good.Hops)}
	switch {
	case b.Hop >= b.Usual:
		b.Kind = "normal"
	case b.Hop > 0:
		b.IP = bad.Hops[b.Hop-1].IP
	case good.Hops[0].IP == "":
		// El primer salto tampoco contesta con la línea bien.
		return nil, nil
	default:
		b.Kind = "first"
	}
	return b, nil
}

func (s *Store) traceAt(query string, args ...any) (*probe.InternetTrace, error) {
	var raw string
	if err := s.db.QueryRow(query, args...).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	var t probe.InternetTrace
	if err := json.Unmarshal([]byte(raw), &t); err != nil {
		return nil, err
	}
	return &t, nil
}
