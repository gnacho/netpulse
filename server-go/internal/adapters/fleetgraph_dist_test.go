package adapters

import (
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
)

// leasedAt es el sondeo del escenario A con concesión DHCP para clients, a los
// que las unidades de forgottenBy ya han olvidado en su FDB.
func leasedAt(clients []macaddr.MAC, forgottenBy ...string) map[string]*routerPolled {
	polled := scenarioAPolled()
	for _, mac := range clients {
		polled["gateway"].leases = append(polled["gateway"].leases, DhcpLease{MAC: mac})
		for _, id := range forgottenBy {
			delete(polled[id].fdb, mac)
		}
	}
	return polled
}

func assertNoDist(t *testing.T, dists []DistributionNode, id string) {
	t.Helper()
	for _, dn := range dists {
		if dn.ID == id {
			t.Errorf("no debía inferirse %s: %+v", id, dn)
		}
	}
}

// Dos clientes tras el switch entre base y sat se apagan. Cada unidad los olvida
// en un sondeo distinto y la concesión DHCP sobrevive: en ningún momento debe
// aparecer un switch en el enlace entre gateway y base.
func TestFleetGraphDepartingClientsNoSwitchOnUplink(t *testing.T) {
	const t0 = int64(1_700_000_000_000)
	const gwSwitch = "dist-gateway-lan2"
	clients := []macaddr.MAC{fgMacPi, fgMacTV}
	l := NewLive(nil, nil, scenarioARouters(), nil)

	_, dists := runFleetGraphTick(l, leasedAt(clients), t0)
	assertNoDist(t, dists, gwSwitch)

	// base y sat ya los han olvidado; el gateway aún los recuerda en tránsito.
	devs, dists := runFleetGraphTick(l, leasedAt(clients, "base", "sat"), t0+60_000)
	assertNoDist(t, dists, gwSwitch)
	want := wantDevAttr{routerID: "base", port: "lan3", attachTo: "dist-base-lan3"}
	assertDeviceAttrs(t, devs, map[macaddr.MAC]wantDevAttr{fgMacPi: want, fgMacTV: want})

	// Solo queda la concesión.
	_, dists = runFleetGraphTick(l, leasedAt(clients, "gateway", "base", "sat"), t0+120_000)
	assertNoDist(t, dists, gwSwitch)
}
