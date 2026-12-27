package probe

import (
	"context"
	"encoding/json"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// fakeResolver answers each query with the packets reply returns.
func fakeResolver(t *testing.T, reply func(q dnsmessage.Message) [][]byte) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			var q dnsmessage.Message
			if q.Unpack(buf[:n]) != nil {
				continue
			}
			for _, p := range reply(q) {
				_, _ = pc.WriteTo(p, from)
			}
		}
	}()
	return pc.LocalAddr().String()
}

func dnsReply(t *testing.T, q dnsmessage.Message, change func(m *dnsmessage.Message)) []byte {
	t.Helper()
	m := dnsmessage.Message{Header: dnsmessage.Header{ID: q.ID, Response: true}, Questions: slices.Clone(q.Questions)}
	if change != nil {
		change(&m)
	}
	p, err := m.Pack()
	if err != nil {
		t.Error(err)
	}
	return p
}

func TestQueryResolver(t *testing.T) {
	code := func(c dnsmessage.RCode) func(*dnsmessage.Message) {
		return func(m *dnsmessage.Message) { m.RCode = c }
	}
	wrongID := func(m *dnsmessage.Message) { m.ID++ }
	for name, c := range map[string]struct {
		packets func(q dnsmessage.Message) [][]byte
		want    string
	}{
		"answered": {func(q dnsmessage.Message) [][]byte { return [][]byte{dnsReply(t, q, nil)} }, DNSAnswered},
		"nxdomain": {func(q dnsmessage.Message) [][]byte { return [][]byte{dnsReply(t, q, code(dnsmessage.RCodeNameError))} }, DNSAnswered},
		"servfail": {func(q dnsmessage.Message) [][]byte {
			return [][]byte{dnsReply(t, q, code(dnsmessage.RCodeServerFailure))}
		}, DNSServFail},
		"refused": {func(q dnsmessage.Message) [][]byte { return [][]byte{dnsReply(t, q, code(dnsmessage.RCodeRefused))} }, DNSRefused},
		"notimpl": {func(q dnsmessage.Message) [][]byte {
			return [][]byte{dnsReply(t, q, code(dnsmessage.RCodeNotImplemented))}
		}, DNSOther},
		"silence":   {func(dnsmessage.Message) [][]byte { return nil }, DNSTimeout},
		"garbage":   {func(dnsmessage.Message) [][]byte { return [][]byte{[]byte("not dns"), {}} }, DNSOther},
		"cut short": {func(q dnsmessage.Message) [][]byte { return [][]byte{dnsReply(t, q, nil)[:14]} }, DNSOther},
		"tc bit": {func(q dnsmessage.Message) [][]byte {
			return [][]byte{dnsReply(t, q, func(m *dnsmessage.Message) { m.Truncated = true })}
		}, DNSAnswered},
		"wrong id": {func(q dnsmessage.Message) [][]byte { return [][]byte{dnsReply(t, q, wrongID)} }, DNSOther},
		"wrong question": {func(q dnsmessage.Message) [][]byte {
			return [][]byte{dnsReply(t, q, func(m *dnsmessage.Message) { m.Questions[0].Type = dnsmessage.TypeA })}
		}, DNSOther},
		"our own query back": {func(q dnsmessage.Message) [][]byte {
			return [][]byte{dnsReply(t, q, func(m *dnsmessage.Message) { m.Response = false })}
		}, DNSOther},
		// The forged one says SERVFAIL and gets there first.
		"wrong id, then the real one": {func(q dnsmessage.Message) [][]byte {
			forged := dnsReply(t, q, func(m *dnsmessage.Message) { wrongID(m); m.RCode = dnsmessage.RCodeServerFailure })
			return [][]byte{forged, dnsReply(t, q, nil)}
		}, DNSAnswered},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			status, ms := queryResolver(context.Background(), fakeResolver(t, c.packets), 300*time.Millisecond)
			if status != c.want || (ms != nil) != (c.want == DNSAnswered) {
				t.Fatalf("status %q latency %v, want %q", status, ms, c.want)
			}
		})
	}
}

func TestQueryResolverNobodyListening(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := pc.LocalAddr().String()
	pc.Close()
	if status, ms := queryResolver(context.Background(), addr, 300*time.Millisecond); status != DNSOther || ms != nil {
		t.Fatalf("status %q latency %v", status, ms)
	}
}

func TestQueryResolverIDsVary(t *testing.T) {
	ids := make(chan uint16, 8)
	addr := fakeResolver(t, func(q dnsmessage.Message) [][]byte {
		ids <- q.ID
		return [][]byte{dnsReply(t, q, nil)}
	})
	seen := map[uint16]bool{}
	for range 8 {
		queryResolver(context.Background(), addr, time.Second)
		seen[<-ids] = true
	}
	if len(seen) < 4 {
		t.Fatalf("ids %v", seen)
	}
}

func TestValidInternetResolver(t *testing.T) {
	for s, want := range map[string]bool{
		"192.168.1.1": true, "127.0.0.1": true, "::1": true, "9.9.9.9": true, "2620:fe::fe": true, "fd00::53": true,
		"dns.example": false, "1.1.1.1:53": false, "https://1.1.1.1/dns-query": false, "": false, "0.0.0.0": false, "::": false,
		"255.255.255.255": false, "::ffff:255.255.255.255": false, "224.0.0.251": false, "ff02::fb": false, "fe80::1": false, "fe80::1%br-lan": false,
	} {
		if got := ValidInternetResolver(s); got != want {
			t.Errorf("%q: %v", s, got)
		}
	}
}

// A DNS that fails next to a ping that answers is reported and changes nothing
// about the line: not the pace, not Failed, not the WAN figures.
func TestDNSFailureIsNotTheLine(t *testing.T) {
	run := &pingRunner{down: map[string]bool{}}
	m := NewInternetMonitor(run)
	asked := make(chan string, 10)
	m.dns = func(_ context.Context, r string) InternetDNS {
		asked <- r
		return InternetDNS{Resolver: r, Status: DNSTimeout}
	}
	now := time.Unix(1_800_000_000, 0)
	m.now = func() time.Time { now = now.Add(time.Minute); return now }
	ctx := context.Background()
	plan := InternetPlan{IntervalS: 60, Targets: []string{"1.1.1.1"},
		DNS: []string{"192.168.1.1;reboot", "192.168.1.1", "192.168.1.1", "127.0.0.1", "9.9.9.9"}}
	m.SetPlan(&plan)
	for range 3 {
		if wait, active := m.round(ctx); !active || wait != time.Minute {
			t.Fatalf("wait %v active %v", wait, active)
		}
	}
	if len(asked) != 3*InternetMaxResolvers {
		t.Fatalf("%d queries", len(asked))
	}
	for _, r := range m.Pending() {
		if r.Failed() || len(r.DNS) != 2 || r.DNS[0].Resolver != "192.168.1.1" || r.DNS[1].Resolver != "127.0.0.1" {
			t.Fatalf("round %+v", r)
		}
	}
	if lat, loss, ok := m.Line(); !ok || lat == nil || *lat != 9.5 || *loss != 0 {
		t.Fatalf("line %v %v %v", lat, loss, ok)
	}

	// Other resolvers, or none, keep what is known about the line.
	plan.DNS = nil
	m.SetPlan(&plan)
	if _, _, ok := m.Line(); !ok {
		t.Fatal("a change of resolvers forgot the line")
	}
	m.round(ctx)
	p := m.Pending()
	if raw, _ := json.Marshal(p[len(p)-1]); strings.Contains(string(raw), "dns") {
		t.Fatalf("no resolvers and still in the payload: %s", raw)
	}
}

// The other way round: a DNS that answers (from the LAN) does not hide an outage.
func TestDNSAnswerDoesNotHideAnOutage(t *testing.T) {
	run := &pingRunner{down: map[string]bool{}}
	m := NewInternetMonitor(run)
	m.dns = func(_ context.Context, r string) InternetDNS {
		ms := 1.0
		return InternetDNS{Resolver: r, Status: DNSAnswered, LatencyMs: &ms}
	}
	m.SetPlan(&InternetPlan{Targets: []string{"1.1.1.1"}, DNS: []string{"192.168.1.1"}})
	m.round(context.Background())
	run.down["1.1.1.1"] = true
	if wait, _ := m.round(context.Background()); wait != internetConfirm {
		t.Fatalf("a lost round is confirmed soon, not in %v", wait)
	}
	m.round(context.Background())
	if p := m.Pending(); !p[len(p)-1].Failed() {
		t.Fatal("no target answered")
	}
	if lat, loss, ok := m.Line(); !ok || lat != nil || *loss != 100 {
		t.Fatalf("line %v %v %v", lat, loss, ok)
	}
}
