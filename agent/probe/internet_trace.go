package probe

import (
	"context"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Where an outage stops (#343). A trace is taken while the line works and
// another as soon as an outage is confirmed: comparing how far each one got
// tells whether the break is right after the router or further into the
// provider. The target itself rarely answers these packets, so the last hops
// being silent means nothing on its own.
const (
	// cmdTraceroute: 12 hops, 2 probes each, 1 s: 24 s when nobody answers.
	cmdTraceroute     = "traceroute -n -q 2 -w 1 -m 12 "
	traceTimeout      = 40 * time.Second
	internetTraceEach = 6 * time.Hour
)

// InternetHop is one step of a trace. An empty IP did not answer.
type InternetHop struct {
	IP string   `json:"ip,omitempty"`
	Ms *float64 `json:"ms,omitempty"`
}

// InternetTrace is the way out as seen from the router. NoRoute means the
// router had nowhere to send the packets: its own WAN was down.
type InternetTrace struct {
	NoRoute bool          `json:"noRoute,omitempty"`
	Hops    []InternetHop `json:"hops,omitempty"` // up to the last one that answered
}

var traceMs = regexp.MustCompile(`([0-9.]+) ms`)

// ParseTraceroute reads the output of BusyBox or classic traceroute.
func ParseTraceroute(out string) []InternetHop {
	var hops []InternetHop
	last := 0
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		if n, err := strconv.Atoi(f[0]); err != nil || n != len(hops)+1 {
			continue
		}
		var h InternetHop
		for _, w := range f[1:] {
			if _, err := netip.ParseAddr(w); err == nil {
				h.IP = w
				break
			}
		}
		if m := traceMs.FindStringSubmatch(line); h.IP != "" && m != nil {
			if v, err := strconv.ParseFloat(m[1], 64); err == nil {
				h.Ms = &v
			}
		}
		hops = append(hops, h)
		if h.IP != "" {
			last = len(hops)
		}
	}
	return hops[:last]
}

// trace returns nil when it could not be done (no traceroute on the router).
func (m *InternetMonitor) trace(ctx context.Context, target string) *InternetTrace {
	out, err := m.run.Run(ctx, cmdTraceroute+target, traceTimeout)
	if err != nil {
		if s := strings.ToLower(err.Error()); strings.Contains(s, "network unreachable") || strings.Contains(s, "network is unreachable") {
			return &InternetTrace{NoRoute: true}
		}
		return nil
	}
	if !strings.Contains(out, "*") && !strings.Contains(out, " ms") {
		return nil
	}
	return &InternetTrace{Hops: ParseTraceroute(out)}
}
