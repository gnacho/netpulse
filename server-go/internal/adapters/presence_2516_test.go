// presence_2516_test.go — presencia de equipos con memoria WiFi antigua
// (#2516): device_attrib solo veta el FDB de tránsito del gateway, no una
// boca local suya ni un vecino ARP confirmado.
package adapters

import (
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

var (
	p2516GwMac  = macaddr.MustParse("02:00:00:25:16:01")
	p2516ApMac  = macaddr.MustParse("02:00:00:25:16:02")
	p2516Client = macaddr.MustParse("02:00:00:25:16:10")
)

// newWifiMemoryLive deja al cliente recordado como WiFi de 5 GHz en el AP.
func newWifiMemoryLive(t *testing.T) *Live {
	t.Helper()
	d := openLiveTestDB(t)
	l := NewLive(nil, d, nil, nil)
	l.gatewayCfg = &RouterConfig{ID: "gw", Name: "Gateway", IsGateway: true}
	if _, err := d.Exec(
		`INSERT INTO device_attrib (mac, router_id, band, signal_dbm, last_seen) VALUES (?, ?, ?, ?, ?)`,
		p2516Client.String(), "ap", "5 GHz", -60, db.NowMS()); err != nil {
		t.Fatalf("seed device_attrib: %v", err)
	}
	return l
}

func p2516Polled(gwFdb map[macaddr.MAC]string) map[string]*routerPolled {
	return map[string]*routerPolled{
		"gw": {
			cfg:    RouterConfig{ID: "gw", Name: "Gateway", IsGateway: true},
			brMac:  p2516GwMac,
			fdb:    gwFdb,
			leases: []DhcpLease{{MAC: p2516Client, IP: "192.0.2.50", Hostname: "desk"}},
		},
		"ap": {
			cfg:   RouterConfig{ID: "ap", Name: "AP"},
			brMac: p2516ApMac,
			fdb:   map[macaddr.MAC]string{p2516GwMac: "lan1"},
		},
	}
}

func p2516Find(t *testing.T, devs []Device) Device {
	t.Helper()
	for _, d := range devs {
		if d.MAC == p2516Client {
			return d
		}
	}
	t.Fatalf("client missing: %+v", devs)
	return Device{}
}

// A host that was once on WiFi and is now cabled into a local port of the
// gateway is online, and shows as wired.
func TestBuildDevicesWifiMemoryDoesNotHideGatewayLocalPort(t *testing.T) {
	l := newWifiMemoryLive(t)
	devs := l.buildDevices(p2516Polled(map[macaddr.MAC]string{
		p2516ApMac:  "lan4", // uplink to the AP
		p2516Client: "lan1", // local port
	}), "")
	got := p2516Find(t, devs)
	if !got.Online || got.Band != "cable" || got.RouterID != "gw" {
		t.Fatalf("device = %+v, want online/cable/gw", got)
	}
}

// A WiFi client that left the AP still shows up in the gateway's FDB through
// the uplink for a while. That is transit, not presence.
func TestBuildDevicesWifiMemoryIgnoresGatewayUplinkTransit(t *testing.T) {
	l := newWifiMemoryLive(t)
	devs := l.buildDevices(p2516Polled(map[macaddr.MAC]string{
		p2516ApMac:  "lan4",
		p2516Client: "lan4", // learned through the uplink
	}), "")
	got := p2516Find(t, devs)
	if got.Online {
		t.Fatalf("device = %+v, want offline (only uplink transit)", got)
	}
}

// A neighbour the kernel has just confirmed is present whatever the host
// used to connect through.
func TestBuildDevicesWifiMemoryDoesNotHideConfirmedArp(t *testing.T) {
	l := newWifiMemoryLive(t)
	polled := p2516Polled(map[macaddr.MAC]string{p2516ApMac: "lan4"})
	polled["gw"].arp = map[macaddr.MAC]string{p2516Client: "192.0.2.50"}
	got := p2516Find(t, l.buildDevices(polled, ""))
	if !got.Online {
		t.Fatalf("device = %+v, want online (confirmed ARP)", got)
	}

	// An unconfirmed entry is still not presence.
	polled["gw"].arpStale = map[macaddr.MAC]bool{p2516Client: true}
	if got := p2516Find(t, l.buildDevices(polled, "")); got.Online {
		t.Fatalf("device = %+v, want offline (stale ARP only)", got)
	}
}
