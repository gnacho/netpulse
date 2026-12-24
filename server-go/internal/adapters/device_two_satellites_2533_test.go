package adapters

import (
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
)

// #2533: una MAC vista por dos satélites en una boca local se atribuía a uno u
// otro según el orden del mapa, y el cliente cambiaba de unidad en cada sondeo.
func TestClientSeenByTwoSatellitesIsStable(t *testing.T) {
	mac := macaddr.MustParse("A8:BB:CC:DD:EE:02")
	gw := RouterConfig{ID: "g", IsGateway: true}
	for i := 0; i < 200; i++ {
		l := &Live{now: fixedNow, gatewayCfg: &gw}
		found := false
		for _, dev := range l.buildDevices(map[string]*routerPolled{
			"g":  {cfg: gw},
			"s1": {cfg: RouterConfig{ID: "s1"}, fdb: map[macaddr.MAC]string{mac: "lan1"}},
			"s2": {cfg: RouterConfig{ID: "s2"}, fdb: map[macaddr.MAC]string{mac: "lan4"}},
		}, "") {
			if dev.MAC != mac {
				continue
			}
			found = true
			if dev.RouterID != "s1" {
				t.Fatalf("pasada %d: atribuido a %q, esperaba s1", i, dev.RouterID)
			}
		}
		if !found {
			t.Fatal("el cliente no sale en la lista")
		}
	}
}

// La memoria de puertos sigue la misma regla, con el gateway al final aunque su
// ID vaya antes en orden alfabético.
func TestFdbMemoSeenByTwoSatellitesIsStable(t *testing.T) {
	mac := macaddr.MustParse("A8:BB:CC:DD:EE:02")
	for i := 0; i < 200; i++ {
		l := &Live{gatewayCfg: &RouterConfig{ID: "g", IsGateway: true}}
		memo := l.updateFdbMemo(map[string]*routerPolled{
			"g":  {fdb: map[macaddr.MAC]string{mac: "lan2"}},
			"s1": {fdb: map[macaddr.MAC]string{mac: "lan1"}},
			"s2": {fdb: map[macaddr.MAC]string{mac: "lan4"}},
		}, 1000)
		if got := memo[mac]; got.routerID != "s1" || got.port != "lan1" {
			t.Fatalf("pasada %d: %+v, esperaba s1/lan1", i, got)
		}
	}
}
