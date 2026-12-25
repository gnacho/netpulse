package probe

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

type pingRunner struct {
	mu   sync.Mutex
	down map[string]bool
	cmds []string
}

func (p *pingRunner) Run(_ context.Context, cmd string, _ time.Duration) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cmds = append(p.cmds, cmd)
	for t, d := range p.down {
		if d && strings.Contains(cmd, " "+t+" ") {
			return "3 packets transmitted, 0 packets received, 100% packet loss\n", nil
		}
	}
	return "3 packets transmitted, 3 packets received, 0% packet loss\nround-trip min/avg/max = 8.1/9.5/11.0 ms\n", nil
}

func TestInternetMonitor(t *testing.T) {
	run := &pingRunner{down: map[string]bool{}}
	m := NewInternetMonitor(run)
	now := time.Unix(1_800_000_000, 0)
	m.now = func() time.Time { now = now.Add(time.Minute); return now }
	ctx := context.Background()

	if _, active := m.round(ctx); active || len(run.cmds) != 0 {
		t.Fatal("without a plan nothing may be probed")
	}
	m.SetPlan(&InternetPlan{IntervalS: 60, Targets: []string{
		"1.1.1.1", "8.8.8.8;reboot", "example.com", "fe80::1%eth0", "127.0.0.1", "1.1.1.1", "8.8.8.8"}})
	if wait, active := m.round(ctx); !active || wait != time.Minute || len(run.cmds) != 3 { // two pings and the usual route
		t.Fatalf("wait %v active %v cmds %v", wait, active, run.cmds)
	}
	lat, loss, ok := m.Line()
	if !ok || *lat != 9.5 || *loss != 0 {
		t.Fatalf("line %v %v %v", lat, loss, ok)
	}

	// One target down is not the line being down.
	run.down["1.1.1.1"] = true
	m.round(ctx)
	if _, loss, ok = m.Line(); !ok || *loss != 0 {
		t.Fatal("the best target decides")
	}

	// All down: retried soon, and only believed the second time.
	run.down["8.8.8.8"] = true
	if wait, _ := m.round(ctx); wait != internetConfirm {
		t.Fatalf("confirm wait %v", wait)
	}
	if _, _, ok = m.Line(); ok {
		t.Fatal("a single lost round is not an outage")
	}
	if wait, _ := m.round(ctx); wait != time.Minute {
		t.Fatalf("wait %v", wait)
	}
	if lat, loss, ok = m.Line(); !ok || *loss != 100 || lat != nil {
		t.Fatal("two lost rounds are an outage")
	}

	p := m.Pending()
	if len(p) != 4 {
		t.Fatalf("pending %d", len(p))
	}
	m.Ack(p[2].Ts)
	if left := m.Pending(); len(left) != 1 || left[0].Ts != p[3].Ts {
		t.Fatalf("after ack %+v", left)
	}

	m.SetPlan(nil)
	if _, active := m.round(ctx); active {
		t.Fatal("no plan, no probing")
	}
}

// A network that filters ping must not look like a dead line.
func TestInternetMonitorNeverAnswered(t *testing.T) {
	m := NewInternetMonitor(&pingRunner{down: map[string]bool{"1.1.1.1": true}})
	m.SetPlan(&InternetPlan{Targets: []string{"1.1.1.1"}})
	for range 3 {
		m.round(context.Background())
	}
	if _, _, ok := m.Line(); ok {
		t.Fatal("no target has ever answered: nothing to report")
	}
}
