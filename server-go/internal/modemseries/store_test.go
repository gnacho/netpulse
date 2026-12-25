package modemseries

import (
	"database/sql"
	"os"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/gnacho/netpulse/agent/probe"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	d, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	d.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = d.Close() })
	s, err := NewStore(d)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func f(v float64) *float64 { return &v }

func modem(rsrp, sinr float64) probe.Modem {
	return probe.Modem{
		Name:    "wwmodem_auto",
		Serving: &probe.ServingCells{Lte: &probe.CellSignal{WidthMHz: 20, RsrpDbm: f(rsrp), SinrDb: f(sinr)}},
		Carriers: []probe.Carrier{
			{Rat: "lte", Role: "PCC", WidthMHz: 20, Active: true},
			{Rat: "lte", Role: "SCC", WidthMHz: 10, Active: true},
			{Rat: "lte", Role: "SCC", WidthMHz: 15},
		},
	}
}

func TestRecordAndReadBack(t *testing.T) {
	s, now := newStore(t), time.Now()
	if err := s.Record("cpe", now, modem(-94, 0)); err != nil {
		t.Fatal(err)
	}
	pts, _, err := s.Series("cpe", "wwmodem_auto", now.Add(-time.Hour), now)
	if err != nil || len(pts) != 1 || pts[0].Lte == nil {
		t.Fatalf("points = %+v, err = %v", pts, err)
	}
	got := pts[0].Lte
	if *got.RsrpDbm != -94 {
		t.Errorf("rsrp = %v", *got.RsrpDbm)
	}
	// 0 dB de SINR es una lectura, no una ausencia.
	if got.SinrDb == nil || *got.SinrDb != 0 {
		t.Errorf("sinr = %v, want 0", got.SinrDb)
	}
	if got.RssiDbm != nil {
		t.Errorf("rssi = %v, want none", *got.RssiDbm)
	}
	// Solo suman las portadoras activas.
	if got.WidthMHz == nil || *got.WidthMHz != 30 {
		t.Errorf("width = %v, want 30", got.WidthMHz)
	}
	if pts[0].Nr != nil {
		t.Errorf("nr = %+v, want none", pts[0].Nr)
	}
}

// Los valores de relleno de un módem sin lectura no entran en la serie.
func TestRecordDropsFillerValues(t *testing.T) {
	s, now := newStore(t), time.Now()
	m := probe.Modem{Name: "m", Serving: &probe.ServingCells{Nr: &probe.CellSignal{RsrpDbm: f(-32768), RssiDbm: f(0)}}}
	if err := s.Record("cpe", now, m); err != nil {
		t.Fatal(err)
	}
	if pts, _, _ := s.Series("cpe", "m", now.Add(-time.Hour), now); len(pts) != 0 {
		t.Errorf("points = %+v, want none", pts)
	}
}

func TestSeriesIsBounded(t *testing.T) {
	s, now := newStore(t), time.Now()
	for i := 0; i < 7*24*30; i++ {
		if err := s.Record("cpe", now.Add(-time.Duration(i)*2*time.Minute), modem(-90, 10)); err != nil {
			t.Fatal(err)
		}
	}
	pts, step, err := s.Series("cpe", "wwmodem_auto", now.Add(-7*24*time.Hour), now)
	if err != nil || len(pts) < 300 || len(pts) > maxPoints+1 || step != 7*24*3600/maxPoints {
		t.Errorf("%d points, step %d, err %v", len(pts), step, err)
	}
}

// Repetir el resumen noche tras noche no cambia un día ya resumido, tampoco
// el que está justo en el borde de la purga.
func TestRollupKeepsTheDailyAverage(t *testing.T) {
	s := newStore(t)
	now := time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -29)
	_ = s.Record("cpe", day.Add(2*time.Hour), modem(-100, 10))
	_ = s.Record("cpe", day.Add(20*time.Hour), modem(-80, 10))
	for night := 0; night < 4; night++ {
		if err := s.rollup(now.AddDate(0, 0, night)); err != nil {
			t.Fatal(err)
		}
	}
	var raw int
	_ = s.db.QueryRow("SELECT COUNT(*) FROM modem_series_raw").Scan(&raw)
	if raw != 0 {
		t.Errorf("%d raw rows left", raw)
	}
	pts, _, err := s.Series("cpe", "wwmodem_auto", now.AddDate(-1, 0, 0), now)
	if err != nil || len(pts) != 1 || *pts[0].Lte.RsrpDbm != -90 || pts[0].TS != day.UnixMilli() {
		t.Errorf("points = %+v, err = %v, want one at -90 on %v", pts, err, day)
	}
}

// Las capturas del agente, de la salida de wwand a la serie: cada tecnología
// en su lado, y dos módems de la misma unidad sin mezclarse.
func TestAgentCapturesReachTheSeries(t *testing.T) {
	s, now := newStore(t), time.Now()
	read := func(kind string) probe.Modem {
		t.Helper()
		var out [2]string
		for i, part := range []string{"status", "cells"} {
			b, err := os.ReadFile("../../../agent/probe/testdata/wwand-" + part + "-" + kind + ".json")
			if err != nil {
				t.Fatal(err)
			}
			out[i] = string(b)
		}
		ms := probe.ParseWwandStatus(out[0])
		if len(ms) == 0 {
			t.Fatalf("%s: no modem parsed", kind)
		}
		probe.ApplyModemCells(&ms[0], out[1])
		ms[0].Name = kind
		return ms[0]
	}
	for _, kind := range []string{"lte", "nsa"} {
		m := read(kind)
		if err := s.Record("cpe", now, m); err != nil {
			t.Fatal(err)
		}
		pts, _, err := s.Series("cpe", kind, now.Add(-time.Hour), now)
		if err != nil || len(pts) != 1 {
			t.Fatalf("%s: points = %+v, err = %v", kind, pts, err)
		}
		p := pts[0]
		if p.Lte == nil || p.Lte.RsrpDbm == nil || *p.Lte.RsrpDbm != *m.Serving.Lte.RsrpDbm || p.Lte.WidthMHz == nil {
			t.Errorf("%s: lte = %+v", kind, p.Lte)
		}
		if (p.Nr != nil) != (kind == "nsa") {
			t.Errorf("%s: nr = %+v", kind, p.Nr)
		}
		t.Logf("%s: lte width %v, nr %+v", kind, *p.Lte.WidthMHz, p.Nr)
	}
}
