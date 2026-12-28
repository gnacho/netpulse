package adapters

import (
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
)

// #2531: cliente cableado a un satélite WDS. El AP principal aprende su MAC
// en el puerto del radio (hint wirelessSide) y el satélite en una boca LAN
// local. El satélite aprende la MAC bridge del AP por su uplink (cuelga de
// él), así que la boca local es la evidencia del cable y manda.
func TestClientBehindWdsSatelliteStaysOnSatellite(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	gw := RouterConfig{ID: "gw", Name: "Gateway", IsGateway: true}
	l.gatewayCfg = &gw
	apMac := macaddr.MustParse("AA:BB:CC:00:00:0A")
	cli := macaddr.MustParse("A8:BB:CC:DD:EE:99")
	polled := map[string]*routerPolled{
		"gw": {cfg: gw, brMac: macaddr.MustParse("AA:BB:CC:00:00:01")},
		"ap": {cfg: RouterConfig{ID: "ap", Name: "AP"}, brMac: apMac, wirelessSide: map[macaddr.MAC]string{cli: "5 GHz"}},
		"sat": {cfg: RouterConfig{ID: "sat", Name: "Sat"}, brMac: macaddr.MustParse("AA:BB:CC:00:00:0B"),
			fdb: map[macaddr.MAC]string{cli: "lan1"}, wirelessSide: map[macaddr.MAC]string{apMac: "5 GHz"}},
	}
	for i := 0; i < 50; i++ {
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
		if got.RouterID != "sat" || got.Band != "cable" {
			t.Fatalf("pasada %d: %s/%s, quiero sat/cable", i, got.RouterID, got.Band)
		}
	}
}

// Sin esa relación (otro equipo lo ve en una boca local pero no aprende la
// MAC bridge del AP), el hint del AP sigue mandando. Es la regla de la review
// de #1513.
func TestClientWirelessSideKeepsAPWithoutRelation(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	gw := RouterConfig{ID: "gw", Name: "Gateway", IsGateway: true}
	l.gatewayCfg = &gw
	cli := macaddr.MustParse("AA:BB:CC:DD:EE:98")
	polled := map[string]*routerPolled{
		"gw": {cfg: gw, brMac: macaddr.MustParse("AA:BB:CC:00:00:01")},
		"ap": {cfg: RouterConfig{ID: "ap", Name: "AP"}, brMac: macaddr.MustParse("AA:BB:CC:00:00:0A"),
			wirelessSide: map[macaddr.MAC]string{cli: "2.4 GHz"}},
		"sw": {cfg: RouterConfig{ID: "sw", Name: "sw"}, brMac: macaddr.MustParse("AA:BB:CC:00:00:0C"),
			fdb: map[macaddr.MAC]string{cli: "5"}},
	}
	var got *Device
	for _, d := range l.buildDevices(polled, "") {
		if d.MAC == cli {
			dd := d
			got = &dd
		}
	}
	if got == nil || got.RouterID != "ap" || got.Band != "2.4 GHz" {
		t.Fatalf("device = %+v, quiero ap/2.4 GHz (el hint manda sin relación con el otro equipo)", got)
	}
}
