package adapters

import (
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/agent/probe"
)

// #2570: una estación que reporta un pusher (o cualquier router) con el
// BSSID de un AP de OTRA unidad se atribuye a esa unidad, con la interfaz y
// el SSID de ese AP, en vez de quedarse en el que la reporta.
func TestStationFromAPOfAnotherUnitIsAttributedToIt(t *testing.T) {
	reg := NewAgentRegistry(0)
	reg.Ingest(&probe.Payload{
		Router:  "ap1",
		Version: "3.0.62",
		Data: probe.PayloadData{Wireless: &probe.WirelessData{
			OwnBssids: []probe.OwnBSSID{{Iface: "phy0-ap0", BSSID: "AA:BB:CC:00:00:10", SSID: "casa"}},
		}},
	})
	l := NewLive(nil, nil, nil, nil)
	l.SetAgents(reg)
	cli := macaddr.MustParse("A8:BB:CC:DD:EE:01")
	polled := map[string]*routerPolled{
		"ap1": {cfg: RouterConfig{ID: "ap1", Name: "AP1"}},
		"pusher": {cfg: RouterConfig{ID: "pusher", Name: "Controlador"},
			wireless: map[macaddr.MAC]WirelessClient{
				cli: {SignalDbm: -62, Band: "5 GHz", ApBssid: "aa:bb:cc:00:00:10"},
			}},
	}
	var got *Device
	for _, d := range l.buildDevices(polled, "") {
		if d.MAC == cli {
			dd := d
			got = &dd
		}
	}
	if got == nil {
		t.Fatal("cliente no encontrado")
	}
	if got.RouterID != "ap1" || got.WifiIface != "phy0-ap0" || got.SSID != "casa" || got.ApBssid != "AA:BB:CC:00:00:10" {
		t.Fatalf("device = %+v, quiero ap1/phy0-ap0/casa con apBssid normalizado", got)
	}
}

// Un apBssid que no es de ninguna unidad ni de ningún nodo no cambia la
// atribución: el cliente se queda en el router que lo reporta y guarda el
// BSSID tal cual (normalizado) para el detalle.
func TestUnknownApBssidKeepsTheReportingRouter(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	cli := macaddr.MustParse("A8:BB:CC:DD:EE:02")
	polled := map[string]*routerPolled{
		"pusher": {cfg: RouterConfig{ID: "pusher", Name: "Controlador"},
			wireless: map[macaddr.MAC]WirelessClient{
				cli: {SignalDbm: -60, Band: "5 GHz", ApBssid: "74:ac:b9:00:00:99"},
			}},
	}
	var got *Device
	for _, d := range l.buildDevices(polled, "") {
		if d.MAC == cli {
			dd := d
			got = &dd
		}
	}
	if got == nil {
		t.Fatal("cliente no encontrado")
	}
	if got.RouterID != "pusher" || got.ApBssid != "74:AC:B9:00:00:99" || got.ApID != "" || got.ApName != "" {
		t.Fatalf("device = %+v, quiero pusher con el BSSID crudo y sin nodo", got)
	}
}

// resolveApNodes: el BSSID de un nodo del grafo del mismo router da id y
// nombre al cliente; el de otro router o sin nodo deja los campos vacíos.
func TestResolveApNodes(t *testing.T) {
	apMac := macaddr.MustParse("74:AC:B9:00:00:22")
	devices := []Device{
		{MAC: macaddr.MustParse("A8:BB:CC:DD:EE:01"), RouterID: "unifi", ApBssid: "74:AC:B9:00:00:22"},
		{MAC: macaddr.MustParse("A8:BB:CC:DD:EE:02"), RouterID: "otro", ApBssid: "74:AC:B9:00:00:22"},
		{MAC: macaddr.MustParse("A8:BB:CC:DD:EE:03"), RouterID: "unifi", ApBssid: "74:AC:B9:00:00:23"},
		{MAC: macaddr.MustParse("A8:BB:CC:DD:EE:04"), RouterID: "unifi"},
	}
	dists := []DistributionNode{
		{ID: "ap-salon", RouterID: "unifi", Mac: apMac, Name: "Salón", Role: "ap"},
	}
	resolveApNodes(devices, dists)
	if d := devices[0]; d.ApID != "ap-salon" || d.ApName != "Salón" {
		t.Fatalf("nodo del mismo router: %+v", d)
	}
	if d := devices[1]; d.ApID != "" || d.ApName != "" {
		t.Fatalf("nodo de otro router no resuelve: %+v", d)
	}
	if d := devices[2]; d.ApID != "" || d.ApName != "" {
		t.Fatalf("BSSID sin nodo: %+v", d)
	}
	if d := devices[3]; d.ApID != "" || d.ApName != "" || d.ApBssid != "" {
		t.Fatalf("cliente sin apBssid: %+v", d)
	}
}

// La atribución que comparten el overview, el detalle de router y /api/devices
// resuelve el apBssid contra los nodos que infiere en ese mismo pase.
func TestAttributeDevicesResolvesApNode(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	ap := macaddr.MustParse("74:AC:B9:00:00:22")
	wired := macaddr.MustParse("A8:BB:CC:DD:EE:01")
	station := macaddr.MustParse("A8:BB:CC:DD:EE:02")
	polled := map[string]*routerPolled{
		"gw": {
			cfg:      RouterConfig{ID: "gw", Name: "Gateway", IsGateway: true},
			fdb:      map[macaddr.MAC]string{ap: "lan1", wired: "lan1"},
			lldp:     []LldpNeighbor{{Port: "lan1", ChassisMac: ap, Chassis: "AP Salón"}},
			wireless: map[macaddr.MAC]WirelessClient{station: {SignalDbm: -60, Band: "5 GHz", ApBssid: ap.String()}},
		},
	}

	_, built, _ := l.attributeDeviceSet(polled, "gw", nil, nil, 1000)
	for _, d := range built.devices {
		if d.MAC == station {
			if d.ApID != "dist-gw-lan1" || d.ApName != "AP Salón" {
				t.Fatalf("estación: %+v, esperaba el nodo dist-gw-lan1 (AP Salón)", d)
			}
			return
		}
	}
	t.Fatalf("la estación no aparece en devices: %+v", built.devices)
}
