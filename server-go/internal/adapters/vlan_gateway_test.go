package adapters

import (
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/agent/probe"
)

func TestFillVlanFromGateway(t *testing.T) {
	polled := map[string]*routerPolled{
		"gw": {fdbVlans: map[macaddr.MAC]int{macaddr.MustParse("AA:00:00:00:00:01"): 10, macaddr.MustParse("AA:00:00:00:00:02"): 20, macaddr.MustParse("AA:00:00:00:00:03"): 30}},
		"ap": {fdbVlans: map[macaddr.MAC]int{}},
	}
	cases := []struct {
		name     string
		dev      Device
		wantVlan int
		wantKnow bool
	}{
		{"AP client without VLAN takes the gateway's", Device{MAC: macaddr.MustParse("aa:00:00:00:00:01"), RouterID: "ap"}, 10, true},
		{"own router evidence wins", Device{MAC: macaddr.MustParse("AA:00:00:00:00:02"), RouterID: "ap", Vlan: 99, VlanKnown: true}, 99, true},
		{"gateway clients are left to the #1757 pass", Device{MAC: macaddr.MustParse("AA:00:00:00:00:03"), RouterID: "gw"}, 0, false},
		{"MAC unknown to the gateway stays unknown", Device{MAC: macaddr.MustParse("AA:00:00:00:00:09"), RouterID: "ap"}, 0, false},
		{"no MAC", Device{RouterID: "ap"}, 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			devs := []Device{c.dev}
			fillVlanFromGateway(devs, polled, "gw")
			if devs[0].Vlan != c.wantVlan || devs[0].VlanKnown != c.wantKnow {
				t.Fatalf("vlan=%d known=%v, want %d/%v", devs[0].Vlan, devs[0].VlanKnown, c.wantVlan, c.wantKnow)
			}
		})
	}
	// No gateway, or a gateway without VLAN data: nothing changes, no panic.
	devs := []Device{{MAC: macaddr.MustParse("AA:00:00:00:00:01"), RouterID: "ap"}}
	fillVlanFromGateway(devs, polled, "")
	fillVlanFromGateway(devs, map[string]*routerPolled{}, "gw")
	if devs[0].Vlan != 0 {
		t.Fatalf("vlan changed without gateway data: %d", devs[0].Vlan)
	}
}

// From the gateway's raw bridge table to the device: a MAC learned in two VLANs
// (a trunked host, a client that just changed SSID) must not get either of them,
// while its neighbour in a single VLAN does.
func TestFillVlanFromGatewayAmbiguousMAC(t *testing.T) {
	_, _, vlans := probe.ParseBridgeFdbVlans("==PORTS==br-lan\n1 lan1\n==MACS==br-lan\n" +
		"lan1 aa:00:00:00:00:01 10\nlan1 aa:00:00:00:00:01 20\nlan1 aa:00:00:00:00:02 20\n")
	polled := map[string]*routerPolled{"gw": {fdbVlans: parseMACMap("test", vlans)}, "ap": {}}
	devs := []Device{
		{MAC: macaddr.MustParse("AA:00:00:00:00:01"), RouterID: "ap"},
		{MAC: macaddr.MustParse("AA:00:00:00:00:02"), RouterID: "ap"},
	}
	fillVlanFromGateway(devs, polled, "gw")
	if devs[0].Vlan != 0 || devs[0].VlanKnown {
		t.Errorf("ambiguous MAC: vlan=%d known=%v, want unknown", devs[0].Vlan, devs[0].VlanKnown)
	}
	if devs[1].Vlan != 20 || !devs[1].VlanKnown {
		t.Errorf("single-VLAN MAC: vlan=%d known=%v, want 20", devs[1].Vlan, devs[1].VlanKnown)
	}
}

// The fallback as buildDevices applies it: a client the AP reports no
// VLAN for takes the gateway's, and one the AP does place keeps the AP's.
func TestBuildDevicesTakesVlanFromGateway(t *testing.T) {
	var (
		gap   = macaddr.MustParse("02:00:00:26:63:10")
		known = macaddr.MustParse("02:00:00:26:63:11")
	)
	l := NewLive(nil, nil, nil, nil)
	l.gatewayCfg = &RouterConfig{ID: "gw", Name: "Gateway", IsGateway: true}
	devs := l.buildDevices(map[string]*routerPolled{
		"gw": {cfg: RouterConfig{ID: "gw", Name: "Gateway", IsGateway: true},
			fdbVlans: map[macaddr.MAC]int{gap: 10, known: 10}},
		"ap": {cfg: RouterConfig{ID: "ap", Name: "AP"},
			wireless: map[macaddr.MAC]WirelessClient{
				gap:   {SignalDbm: -50, Band: "5 GHz"},
				known: {SignalDbm: -55, Band: "5 GHz"},
			},
			fdbVlans: map[macaddr.MAC]int{known: 20}},
	}, "")
	want := map[macaddr.MAC]int{gap: 10, known: 20}
	for _, d := range devs {
		if v, ok := want[d.MAC]; ok {
			if d.RouterID != "ap" || d.Vlan != v || !d.VlanKnown {
				t.Errorf("%s: router=%s vlan=%d known=%v, want ap/%d", d.MAC, d.RouterID, d.Vlan, d.VlanKnown, v)
			}
			delete(want, d.MAC)
		}
	}
	if len(want) != 0 {
		t.Errorf("clients missing: %v", want)
	}
}
