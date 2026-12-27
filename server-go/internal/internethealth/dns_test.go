package internethealth

import (
	"testing"

	"github.com/gnacho/netpulse/agent/probe"
)

const lan, quad = "192.168.1.1", "9.9.9.9"

func dnsRes(resolver, status string, ms float64) probe.InternetDNS {
	r := probe.InternetDNS{Resolver: resolver, Status: status}
	if status == probe.DNSAnswered {
		r.LatencyMs = &ms
	}
	return r
}

func withDNS(r probe.InternetRound, a, b string) probe.InternetRound {
	r.DNS = []probe.InternetDNS{dnsRes(lan, a, 2), dnsRes(quad, b, 12)}
	return r
}

func TestDNSFailureNeverOpensAnOutage(t *testing.T) {
	d, s := open(t)
	// The line has to be known to work: before that, nothing opens an outage.
	rounds := []probe.InternetRound{withDNS(round(49, 10, 20), probe.DNSAnswered, probe.DNSAnswered)}
	for m := int64(50); m < 60; m++ {
		rounds = append(rounds, withDNS(round(m, 10, 20), probe.DNSTimeout, probe.DNSServFail))
	}
	record(t, s, rounds...)
	r := report(t, s)
	if len(r.Outages) != 0 || r.Down || r.DowntimeS != 0 || !r.DNSDown {
		t.Fatalf("%+v", r)
	}
	if len(r.Targets) != 2 || r.Targets[0].LossPct != 0 {
		t.Fatalf("targets %+v", r.Targets)
	}
	if len(r.DNS) != 2 || r.DNS[0].FailPct != 1000.0/11 || *r.DNS[0].LatencyMs != 2 ||
		r.DNS[0].Failures[probe.DNSTimeout] != 10 || r.DNS[1].Failures[probe.DNSServFail] != 10 {
		t.Fatalf("dns %+v", r.DNS)
	}
	// The answer comes from the database, so a restart keeps it.
	if r = report(t, reopen(t, d, 60)); !r.DNSDown {
		t.Fatal("lost on restart")
	}
	// Nobody measuring: nothing to say about now.
	if r = report(t, reopen(t, d, 120)); r.DNSDown {
		t.Fatal("stale")
	}
}

func TestDNSDown(t *testing.T) {
	const ok, no = probe.DNSAnswered, probe.DNSTimeout
	for name, c := range map[string]struct {
		rounds []probe.InternetRound
		want   bool
	}{
		"two rounds":            {[]probe.InternetRound{withDNS(round(58, 10, 20), no, no), withDNS(round(59, 10, 20), no, no)}, true},
		"one target is a line":  {[]probe.InternetRound{withDNS(round(58, -1, 20), no, no), withDNS(round(59, 10, -1), no, no)}, true},
		"one round":             {[]probe.InternetRound{withDNS(round(58, 10, 20), ok, no), withDNS(round(59, 10, 20), no, no)}, false},
		"only one ever":         {[]probe.InternetRound{withDNS(round(59, 10, 20), no, no)}, false},
		"one resolver left":     {[]probe.InternetRound{withDNS(round(58, 10, 20), no, ok), withDNS(round(59, 10, 20), no, ok)}, false},
		"back again":            {[]probe.InternetRound{withDNS(round(57, 10, 20), no, no), withDNS(round(58, 10, 20), no, no), withDNS(round(59, 10, 20), ok, no)}, false},
		"the line is down":      {[]probe.InternetRound{withDNS(round(58, -1, -1), no, no), withDNS(round(59, -1, -1), no, no)}, false},
		"line back in the last": {[]probe.InternetRound{withDNS(round(58, -1, -1), no, no), withDNS(round(59, 10, 20), no, no)}, false},
		"old agent":             {[]probe.InternetRound{round(58, 10, 20), round(59, 10, 20)}, false},
		"far apart":             {[]probe.InternetRound{withDNS(round(20, 10, 20), no, no), withDNS(round(59, 10, 20), no, no)}, false},
	} {
		_, s := open(t)
		record(t, s, c.rounds...)
		if r := report(t, s); r.DNSDown != c.want {
			t.Errorf("%s: %v", name, r.DNSDown)
		}
	}
}

func TestDNSAnswersDoNotHideAnOutage(t *testing.T) {
	_, s := open(t)
	record(t, s, round(56, 10, 20), withDNS(round(57, -1, -1), probe.DNSAnswered, probe.DNSAnswered),
		withDNS(round(58, -1, -1), probe.DNSAnswered, probe.DNSAnswered))
	if r := report(t, s); !r.Down || len(r.Outages) != 1 || r.DNSDown {
		t.Fatalf("%+v", r)
	}
}

func TestDNSSeries(t *testing.T) {
	_, s := open(t)
	record(t, s, withDNS(round(10, 10, 20), probe.DNSAnswered, probe.DNSAnswered),
		withDNS(round(20, 10, 20), probe.DNSRefused, probe.DNSAnswered))
	r := report(t, s)
	if len(r.DNS) != 2 || r.DNS[0].Resolver != lan || *r.DNS[0].LatencyMs != 2 || r.DNS[0].FailPct != 50 ||
		len(r.DNS[0].Points) != 2 || r.DNS[0].Points[1].LatencyMs != nil || *r.DNS[1].Points[1].LatencyMs != 12 {
		t.Fatalf("%+v", r.DNS)
	}
	_, s = open(t)
	record(t, s, round(10, 10, 20))
	if r := report(t, s); r.DNS != nil || r.DNSDown {
		t.Fatalf("old agent: %+v", r)
	}
}

func TestDNSFromTheAgentIsChecked(t *testing.T) {
	d, s := open(t)
	neg, huge, fine := -1.0, 1e9, 3.0
	with := func(m int64, res ...probe.InternetDNS) probe.InternetRound {
		r := round(m, 10, 20)
		r.DNS = res
		return r
	}
	record(t, s,
		with(1, probe.InternetDNS{Resolver: "x'; --", Status: probe.DNSTimeout}),
		with(2, probe.InternetDNS{Resolver: lan, Status: probe.DNSAnswered}),
		with(3, probe.InternetDNS{Resolver: lan, Status: probe.DNSAnswered, LatencyMs: &neg}),
		with(4, probe.InternetDNS{Resolver: lan, Status: probe.DNSAnswered, LatencyMs: &huge}),
		with(5, dnsRes(lan, probe.DNSTimeout, 0), dnsRes(quad, probe.DNSTimeout, 0), dnsRes("1.1.1.1", probe.DNSTimeout, 0)),
	)
	count := func(q string) (n int) {
		t.Helper()
		if err := d.QueryRow(q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count("SELECT COUNT(*) FROM internet_dns"); n != 0 {
		t.Fatalf("%d rows", n)
	}
	if n := count("SELECT COUNT(*) FROM internet_probes"); n != 10 {
		t.Fatalf("the pings of those rounds count: %d rows", n)
	}
	record(t, s, with(6, probe.InternetDNS{Resolver: lan, Status: "<b>new</b>", LatencyMs: &fine}))
	if n := count("SELECT COUNT(*) FROM internet_dns WHERE status = 'other' AND latency_ms IS NULL"); n != 1 {
		t.Fatalf("unknown status: %d rows", n)
	}
}

func TestNightlyPurgeDNS(t *testing.T) {
	d, s := open(t)
	record(t, s, withDNS(round(0, 10, 20), probe.DNSAnswered, probe.DNSTimeout))
	n := func() (n int) {
		_ = d.QueryRow("SELECT COUNT(*) FROM internet_dns").Scan(&n)
		return n
	}
	s = reopen(t, d, 29*24*60)
	if s.NightlyJob(); n() != 2 {
		t.Fatalf("purged too early: %d", n())
	}
	s = reopen(t, d, 31*24*60)
	if s.NightlyJob(); n() != 0 {
		t.Fatalf("rows %d", n())
	}
}
