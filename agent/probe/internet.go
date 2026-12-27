package probe

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"sync"
	"time"
)

// Internet monitor (#335): the server names a few addresses and the main
// router pings them on its own clock, away from the push cycle. Rounds stay
// in memory until a push delivers them, so an outage that also cuts the
// router off from the server is still reported, with its real times, once
// the line is back.
const (
	// InternetMaxTargets bounds what a server can ask for.
	InternetMaxTargets = 4
	internetMinEvery   = 30 * time.Second
	internetMaxEvery   = 10 * time.Minute
	// internetConfirm is how soon a round with no answer at all is repeated:
	// one lost round is noise, two in a row is an outage.
	internetConfirm = 10 * time.Second
	// internetKeep is a day of rounds at the default pace.
	internetKeep = 1440
)

// InternetPlan is what the server asks the main router to measure. It travels
// in the answer to a push; no plan means no probing.
type InternetPlan struct {
	Targets   []string `json:"targets"`
	IntervalS int      `json:"intervalS"`
	// DNS are the resolvers to query (#2576). An older server never sends it.
	DNS []string `json:"dns,omitempty"`
}

// InternetRound is one pass over every target.
type InternetRound struct {
	Ts      int64            `json:"ts"` // epoch seconds
	Results []InternetResult `json:"results"`
	// Trace comes with some rounds only: see internetTraceEach.
	Trace *InternetTrace `json:"trace,omitempty"`
	// DNS is only there when the plan names resolvers.
	DNS []InternetDNS `json:"dns,omitempty"`
}

// InternetResult is one target in a round. LatencyMs is nil when nothing came
// back.
type InternetResult struct {
	Target    string   `json:"target"`
	LatencyMs *float64 `json:"latencyMs,omitempty"`
	LossPct   float64  `json:"lossPct"`
}

// Failed tells whether no target answered. DNS has no say in it.
func (r InternetRound) Failed() bool {
	for _, x := range r.Results {
		if x.LossPct < 100 {
			return false
		}
	}
	return true
}

// ValidInternetTarget accepts plain unicast addresses only. The value ends up
// in a shell command, so names and zoned addresses are out.
func ValidInternetTarget(s string) bool {
	a, err := netip.ParseAddr(s)
	return err == nil && a.Zone() == "" && !a.IsUnspecified() && !a.IsLoopback() &&
		!a.IsMulticast() && !a.IsLinkLocalUnicast()
}

// InternetMonitor runs the rounds and keeps the ones not delivered yet.
type InternetMonitor struct {
	run Runner
	dns func(ctx context.Context, resolver string) InternetDNS
	now func() time.Time

	mu        sync.Mutex
	targets   []string
	resolvers []string
	every     time.Duration
	pending   []InternetRound
	last      *InternetRound
	fails     int       // rounds in a row with no answer
	seenUp    bool      // some target has answered since the start
	traced    time.Time // last trace with the line up
	wake      chan struct{}
}

// NewInternetMonitor returns a monitor that does nothing until SetPlan.
func NewInternetMonitor(run Runner) *InternetMonitor {
	return &InternetMonitor{run: run, dns: probeResolver, now: time.Now, wake: make(chan struct{}, 1)}
}

// SetPlan replaces what is measured. nil, or a plan without a single valid
// address, stops the probing.
func (m *InternetMonitor) SetPlan(p *InternetPlan) {
	var targets, resolvers []string
	every := time.Minute
	if p != nil {
		targets = pickAddrs(p.Targets, InternetMaxTargets, ValidInternetTarget)
		resolvers = pickAddrs(p.DNS, InternetMaxResolvers, ValidInternetResolver)
		if p.IntervalS > 0 {
			every = min(max(time.Duration(p.IntervalS)*time.Second, internetMinEvery), internetMaxEvery)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// Other resolvers wait for the next round: they are no reason to forget
	// what is known about the line.
	m.resolvers = resolvers
	if every == m.every && fmt.Sprint(targets) == fmt.Sprint(m.targets) {
		return
	}
	m.targets, m.every = targets, every
	m.last, m.fails, m.seenUp, m.traced = nil, 0, false, time.Time{}
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// pickAddrs keeps the first limit valid addresses, without repeats.
func pickAddrs(in []string, limit int, valid func(string) bool) (out []string) {
	for _, a := range in {
		if len(out) < limit && valid(a) && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

// Run probes until ctx ends.
func (m *InternetMonitor) Run(ctx context.Context) {
	for {
		var next <-chan time.Time
		if wait, active := m.round(ctx); active {
			next = time.After(wait)
		}
		select {
		case <-ctx.Done():
			return
		case <-m.wake:
		case <-next:
		}
	}
}

// round does one pass and says how long to wait for the next one.
func (m *InternetMonitor) round(ctx context.Context) (wait time.Duration, active bool) {
	m.mu.Lock()
	targets, resolvers, every := m.targets, m.resolvers, m.every
	m.mu.Unlock()
	if len(targets) == 0 {
		return 0, false
	}
	r := InternetRound{Ts: m.now().Unix(), Results: make([]InternetResult, len(targets))}
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// No summary at all (no route, for one) counts as no answer.
			res := InternetResult{Target: t, LossPct: 100}
			out, _ := m.run.Run(ctx, fmt.Sprintf(CmdPingWan, t), 10*time.Second)
			if lat, loss := ParsePingSummary(out); loss != nil {
				res.LatencyMs, res.LossPct = lat, *loss
			}
			r.Results[i] = res
		}()
	}
	if len(resolvers) > 0 {
		r.DNS = make([]InternetDNS, len(resolvers))
	}
	for i, addr := range resolvers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.DNS[i] = m.dns(ctx, addr)
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return 0, false // cut short on the way out, not a measurement
	}

	// Only round touches fails, seenUp and traced, besides a plan change, and
	// that one is caught below.
	m.mu.Lock()
	usual := !r.Failed() && m.now().Sub(m.traced) >= internetTraceEach
	broken := r.Failed() && m.seenUp && m.fails == 1
	m.mu.Unlock()
	if usual || broken {
		r.Trace = m.trace(ctx, targets[0])
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if fmt.Sprint(targets) != fmt.Sprint(m.targets) {
		return 0, true // the plan changed meanwhile: start over
	}
	if len(m.pending) >= internetKeep {
		m.pending = m.pending[1:]
	}
	m.pending = append(m.pending, r)
	m.last = &r
	if usual {
		m.traced = m.now()
	}
	if !r.Failed() {
		m.fails, m.seenUp = 0, true
		return every, true
	}
	m.fails++
	if m.fails == 1 {
		return internetConfirm, true
	}
	return every, true
}

// Pending returns a copy of the rounds not delivered yet, oldest first.
func (m *InternetMonitor) Pending() []InternetRound {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]InternetRound(nil), m.pending...)
}

// Ack forgets the rounds up to ts, once a push has delivered them.
func (m *InternetMonitor) Ack(ts int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := 0
	for i < len(m.pending) && m.pending[i].Ts <= ts {
		i++
	}
	m.pending = append([]InternetRound(nil), m.pending[i:]...)
}

// Line sums up the last round as the WAN figures of the system section: the
// best target, because the line is as good as its best answer. ok is false
// while there is nothing trustworthy to say: no round yet, a single lost
// round waiting for its confirmation, or a network where no target has ever
// answered (ping blocked upstream), which is not an outage.
func (m *InternetMonitor) Line() (latency, loss *float64, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.last == nil || !m.seenUp || m.fails == 1 {
		return nil, nil, false
	}
	for _, r := range m.last.Results {
		if loss == nil || r.LossPct < *loss {
			v := r.LossPct
			loss = &v
		}
		if r.LatencyMs != nil && (latency == nil || *r.LatencyMs < *latency) {
			v := *r.LatencyMs
			latency = &v
		}
	}
	return latency, loss, true
}

func (m *InternetMonitor) lineOrNone() (latency, loss *float64, ok bool) {
	if m == nil {
		return nil, nil, false
	}
	return m.Line()
}
