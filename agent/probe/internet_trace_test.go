package probe

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const traceUp = `traceroute to 9.9.9.9 (9.9.9.9), 12 hops max, 46 byte packets
 1  10.0.6.103  1.087 ms  1.988 ms
 2  *  172.16.10.1  2.424 ms
 3  *  *
 4  10.221.229.84  6.835 ms  6.329 ms
 5  *  *
 6  *  *
`

type traceRunner struct {
	down   bool
	noWan  bool
	traces int
}

func (r *traceRunner) Run(_ context.Context, cmd string, _ time.Duration) (string, error) {
	if strings.HasPrefix(cmd, "traceroute") {
		r.traces++
		if r.noWan {
			return "", errors.New("exit status 1: traceroute: can't connect to remote host (9.9.9.9): Network unreachable")
		}
		if r.down {
			return "traceroute to 9.9.9.9\n 1  10.0.6.103  1.0 ms  1.1 ms\n 2  *  *\n 3  *  *\n", nil
		}
		return traceUp, nil
	}
	if r.down {
		return "3 packets transmitted, 0 packets received, 100% packet loss\n", nil
	}
	return "3 packets transmitted, 3 packets received, 0% packet loss\nround-trip min/avg/max = 8.1/9.5/11.0 ms\n", nil
}

func TestParseTraceroute(t *testing.T) {
	h := ParseTraceroute(traceUp)
	if len(h) != 4 || h[0].IP != "10.0.6.103" || *h[0].Ms != 1.087 || h[1].IP != "172.16.10.1" ||
		h[2].IP != "" || h[3].IP != "10.221.229.84" {
		t.Fatalf("%+v", h)
	}
	if h := ParseTraceroute(" 1  *  *\n 2  *  *\n"); len(h) != 0 {
		t.Fatalf("silent: %+v", h)
	}
}

func TestInternetTraceWhenItMatters(t *testing.T) {
	run := &traceRunner{}
	m := NewInternetMonitor(run)
	now := time.Unix(1_800_000_000, 0)
	m.now = func() time.Time { return now }
	m.SetPlan(&InternetPlan{IntervalS: 60, Targets: []string{"9.9.9.9"}})
	round := func() *InternetTrace {
		m.round(context.Background())
		now = now.Add(time.Minute)
		p := m.Pending()
		return p[len(p)-1].Trace
	}
	if tr := round(); tr == nil || len(tr.Hops) != 4 {
		t.Fatalf("usual route: %+v", tr)
	}
	if round() != nil {
		t.Fatal("the usual route is not traced every round")
	}
	run.down = true
	if round() != nil {
		t.Fatal("one lost round is not an outage yet")
	}
	if tr := round(); tr == nil || len(tr.Hops) != 1 {
		t.Fatalf("outage: %+v", tr)
	}
	if round() != nil || run.traces != 2 {
		t.Fatalf("one trace per outage, got %d", run.traces)
	}
	run.down = false
	round()
	run.down, run.noWan = true, true
	round()
	if tr := round(); tr == nil || !tr.NoRoute {
		t.Fatalf("no WAN: %+v", tr)
	}
	run.down, run.noWan = false, false
	now = now.Add(internetTraceEach)
	if tr := round(); tr == nil || len(tr.Hops) != 4 {
		t.Fatalf("refresh: %+v", tr)
	}
}
