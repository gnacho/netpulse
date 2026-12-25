package internethealth

import (
	"testing"

	"github.com/gnacho/netpulse/agent/probe"
)

func traced(r probe.InternetRound, ips ...string) probe.InternetRound {
	r.Trace = &probe.InternetTrace{}
	for _, ip := range ips {
		r.Trace.Hops = append(r.Trace.Hops, probe.InternetHop{IP: ip})
	}
	return r
}

func TestWhereTheOutageStopped(t *testing.T) {
	noRoute := round(3, -1, -1)
	noRoute.Trace = &probe.InternetTrace{NoRoute: true}
	usual := traced(round(1, 10, 20), "10.0.0.1", "10.1.0.1", "", "10.3.0.1")
	for name, c := range map[string]struct {
		up, down probe.InternetRound
		want     *Break
	}{
		"no wan":         {usual, noRoute, &Break{Kind: "noRoute"}},
		"first hop":      {usual, traced(round(3, -1, -1)), &Break{Kind: "first", Usual: 4}},
		"inside":         {usual, traced(round(3, -1, -1), "10.0.0.1", "10.1.0.9"), &Break{Kind: "hop", Hop: 2, IP: "10.1.0.9", Usual: 4}},
		"beyond":         {usual, traced(round(3, -1, -1), "10.0.0.1", "10.1.0.1", "", "10.3.0.7"), &Break{Kind: "normal", Hop: 4, Usual: 4}},
		"always silent":  {traced(round(1, 10, 20), "", "10.1.0.1"), traced(round(3, -1, -1)), nil},
		"no usual route": {round(1, 10, 20), traced(round(3, -1, -1)), nil},
		"no trace":       {usual, round(3, -1, -1), nil},
		"bogus hop":      {usual, traced(round(3, -1, -1), "<b>"), nil},
	} {
		_, s := open(t)
		record(t, s, c.up, round(2, -1, -1), c.down, round(5, 10, 20))
		r := report(t, s)
		if len(r.Outages) != 1 {
			t.Fatalf("%s: outages %+v", name, r.Outages)
		}
		got := r.Outages[0].Break
		if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%s: got %+v want %+v", name, got, c.want)
		}
	}
}
