package adapters

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

func TestOpenPortsAlertOnlyOnNewOnes(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	cfg := RouterConfig{ID: "gateway", Host: "192.0.2.1", Name: "Gateway", AgentOnly: true}
	start := func() *Live { return NewLive(nil, d, []RouterConfig{cfg}, nil) }
	l, now := start(), time.Now()
	step := func(want int, items ...probe.OpenPort) []AlertEvent {
		t.Helper()
		before := len(l.engine.List())
		now = now.Add(10 * time.Minute)
		l.trackOpenPorts(cfg, &routerPolled{
			openPorts: capOpenPorts(&probe.OpenPorts{Items: items}),
			leases:    []DhcpLease{{IP: "192.0.2.10", Hostname: "nas"}},
		}, now)
		list := l.engine.List()
		if got := len(list) - before; got != want {
			t.Fatalf("%d new alerts, want %d: %+v", got, want, list)
		}
		return list
	}
	web := probe.OpenPort{Kind: "forward", Name: "Web", Proto: "tcp", Ports: "443", Dest: "192.0.2.10"}
	ssh := probe.OpenPort{Kind: "router", Proto: "tcp", Ports: "22"}
	game := probe.OpenPort{Kind: "upnp", Proto: "udp", Ports: "9308", Dest: "192.0.2.31"}

	step(0, web) // what was already open is the baseline
	renamed := web
	renamed.Name = "Other name"
	step(0, renamed)
	if ev := step(1, web, ssh)[0]; ev.Type != "open-port-router" || ev.Vars["port"] != "TCP 22" || ev.Hint == "" {
		t.Fatalf("router port alert = %+v", ev)
	}
	step(0, web, ssh)

	// UPnP: once per device, whatever port it asks for next.
	step(1, web, ssh, game)
	step(0, web, ssh)
	game.Ports = "40001"
	step(0, web, ssh, game)

	// Nothing reported is not the same as nothing open.
	l.trackOpenPorts(cfg, &routerPolled{}, now)
	step(0, web, ssh)

	// Opened while the server was down: announced on the first reading.
	l = start()
	rdp := probe.OpenPort{Kind: "forward", Proto: "tcp/udp", Ports: "3389", Dest: "192.0.2.10", DestPort: "3390"}
	ev := step(1, web, ssh, rdp)[0]
	if ev.Type != "open-port" || ev.Vars["target"] != "nas (192.0.2.10)" || !strings.Contains(ev.Title, "TCP/UDP 3389") {
		t.Fatalf("forward alert = %+v", ev)
	}

	// Closed and opened again is news.
	step(0, ssh, rdp)
	step(1, web, ssh, rdp)
}
