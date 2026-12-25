package internethealth

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/gnacho/netpulse/agent/probe"
)

const base = int64(1_800_000_000)

func open(t *testing.T) (*sql.DB, *Store) {
	t.Helper()
	d, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	d.SetMaxOpenConns(1)
	t.Cleanup(func() { d.Close() })
	return d, reopen(t, d, 60)
}

// reopen builds the store again, with the clock `min` minutes after base.
func reopen(t *testing.T, d *sql.DB, min int64) *Store {
	t.Helper()
	s, err := NewStore(d)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Unix(base+min*60, 0) }
	return s
}

// round at minute m; each value is a latency, or a negative for no answer.
func round(m int64, a, b float64) probe.InternetRound {
	res := func(ip string, v float64) probe.InternetResult {
		if v < 0 {
			return probe.InternetResult{Target: ip, LossPct: 100}
		}
		return probe.InternetResult{Target: ip, LatencyMs: &v}
	}
	return probe.InternetRound{Ts: base + m*60, Results: []probe.InternetResult{res("1.1.1.1", a), res("8.8.8.8", b)}}
}

func report(t *testing.T, s *Store) Report {
	t.Helper()
	r, err := s.Report(24 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func record(t *testing.T, s *Store, rounds ...probe.InternetRound) {
	t.Helper()
	if err := s.Record(rounds); err != nil {
		t.Fatal(err)
	}
}

func TestOutageNeedsEveryTargetTwice(t *testing.T) {
	_, s := open(t)
	record(t, s, round(0, 10, 20), round(1, -1, 20), round(2, -1, 20), round(3, -1, 20))
	if r := report(t, s); len(r.Outages) != 0 {
		t.Fatalf("one target down is not an outage: %+v", r.Outages)
	}
	record(t, s, round(4, -1, -1), round(5, 10, 20))
	if r := report(t, s); len(r.Outages) != 0 {
		t.Fatalf("one lost round is not an outage: %+v", r.Outages)
	}
	record(t, s, round(6, -1, -1), round(7, -1, -1), round(8, -1, -1), round(9, 10, -1))
	r := report(t, s)
	if len(r.Outages) != 1 || r.Outages[0].StartedAt != (base+6*60)*1000 ||
		r.Outages[0].EndedAt == nil || *r.Outages[0].EndedAt != (base+9*60)*1000 || r.DowntimeS != 180 || r.Down {
		t.Fatalf("outage %+v", r)
	}
	if len(r.Targets) != 2 || *r.Targets[1].LatencyMs != 20 || len(r.Targets[0].Points) == 0 {
		t.Fatalf("targets %+v", r.Targets)
	}
}

func TestResentRoundsCountOnce(t *testing.T) {
	d, s := open(t)
	rounds := []probe.InternetRound{round(0, 10, 20), round(1, -1, -1)}
	record(t, s, rounds...)
	record(t, s, rounds...)
	var n int
	_ = d.QueryRow("SELECT COUNT(*) FROM internet_probes").Scan(&n)
	if n != 4 || len(report(t, s).Outages) != 0 {
		t.Fatalf("rows %d", n)
	}
}

func TestOpenOutageSurvivesRestart(t *testing.T) {
	d, s := open(t)
	record(t, s, round(50, 10, 20), round(51, -1, -1), round(52, -1, -1))
	s = reopen(t, d, 55)
	if r := report(t, s); !r.Down || r.DowntimeS != 240 || r.Outages[0].EndedAt != nil {
		t.Fatalf("still down: %+v", r)
	}
	record(t, s, round(54, 10, 20))
	if r := report(t, s); r.Down || r.DowntimeS != 180 {
		t.Fatalf("closed: %+v", r)
	}
}

// A router switched off during an outage was measuring nothing: the hours
// until it came back are not downtime.
func TestGapClosesOutageWhereItWasLastSeen(t *testing.T) {
	d, s := open(t)
	record(t, s, round(0, 10, 20), round(1, -1, -1), round(2, -1, -1))
	if r := report(t, s); r.Down || r.DowntimeS != 60 {
		t.Fatalf("stale: %+v", r)
	}
	s = reopen(t, d, 600)
	record(t, s, round(599, 10, 20))
	if r := report(t, s); r.DowntimeS != 60 || len(r.Outages) != 1 {
		t.Fatalf("gap: %+v", r)
	}
}

func TestPingFilteredIsNotAnOutage(t *testing.T) {
	_, s := open(t)
	record(t, s, round(57, -1, -1), round(58, -1, -1), round(59, -1, -1))
	if r := report(t, s); !r.NeverUp || r.Down || len(r.Outages) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestRejectsImpossibleTimesAndTargets(t *testing.T) {
	d, s := open(t)
	bad := probe.InternetRound{Ts: base + 60, Results: []probe.InternetResult{{Target: "x'; --", LossPct: 0}}}
	record(t, s, round(-60*72, 1, 1), bad, round(60*24, 1, 1))
	var n int
	_ = d.QueryRow("SELECT COUNT(*) FROM internet_probes").Scan(&n)
	if n != 0 {
		t.Fatalf("rows %d", n)
	}
}

func TestNightlyPurge(t *testing.T) {
	d, s := open(t)
	record(t, s, round(0, 10, 20), round(1, -1, -1), round(2, -1, -1), round(3, 10, 20))
	s = reopen(t, d, 31*24*60)
	s.NightlyJob()
	var probes, outages int
	_ = d.QueryRow("SELECT (SELECT COUNT(*) FROM internet_probes), (SELECT COUNT(*) FROM internet_outages)").Scan(&probes, &outages)
	if probes != 0 || outages != 1 {
		t.Fatalf("probes %d outages %d", probes, outages)
	}
}
