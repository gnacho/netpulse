package adapters

import (
	"reflect"
	"slices"
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
)

var (
	siteMacRoot = macaddr.MustParse("AA:BB:CC:00:01:01")
	siteMacAP   = macaddr.MustParse("AA:BB:CC:00:01:02")
	siteMacFar  = macaddr.MustParse("AA:BB:CC:00:01:03")

	siteRootCli1 = macaddr.MustParse("10:00:00:00:01:01")
	siteRootCli2 = macaddr.MustParse("20:00:00:00:01:02")
	siteAPCli1   = macaddr.MustParse("10:00:00:00:02:01")
	siteAPCli2   = macaddr.MustParse("20:00:00:00:02:02")
	siteFarCli   = macaddr.MustParse("10:00:00:00:03:01")
	siteMidCli1  = macaddr.MustParse("10:00:00:00:04:01")
	siteMidCli2  = macaddr.MustParse("20:00:00:00:04:02")
)

// remoteSitePolled: un gateway y, tras un túnel que no comparte L2 con él, la
// cadena router (root) -lan2- AP (ap) -lan3- AP (far). Los siteMidCli cuelgan de
// un switch no gestionado entre el router y el primer AP.
func remoteSitePolled(ids remoteSiteIDs) map[string]*routerPolled {
	return map[string]*routerPolled{
		"gateway": {
			cfg: RouterConfig{ID: "gateway", IsGateway: true}, brMac: fgMacGW,
			fdb: map[macaddr.MAC]string{fgMacGwCli: "lan1"},
		},
		ids.root: {
			cfg: RouterConfig{ID: ids.root}, brMac: siteMacRoot,
			fdb: map[macaddr.MAC]string{
				siteRootCli1: "lan3", siteRootCli2: "lan3",
				siteMacAP: "lan2", siteAPCli1: "lan2", siteAPCli2: "lan2",
				siteMacFar: "lan2", siteFarCli: "lan2", siteMidCli1: "lan2", siteMidCli2: "lan2",
			},
			arp: map[macaddr.MAC]string{
				siteRootCli1: "192.0.2.11", siteRootCli2: "192.0.2.12",
				siteAPCli1: "192.0.2.21", siteAPCli2: "192.0.2.22", siteFarCli: "192.0.2.31",
				siteMidCli1: "192.0.2.41", siteMidCli2: "192.0.2.42",
			},
		},
		ids.ap: {
			cfg: RouterConfig{ID: ids.ap}, brMac: siteMacAP,
			fdb: map[macaddr.MAC]string{
				siteMacRoot: "lan1", siteRootCli1: "lan1", siteRootCli2: "lan1", siteMidCli1: "lan1", siteMidCli2: "lan1",
				siteAPCli1: "lan2", siteAPCli2: "lan2",
				siteMacFar: "lan3", siteFarCli: "lan3",
			},
		},
		ids.far: {
			cfg: RouterConfig{ID: ids.far}, brMac: siteMacFar,
			fdb: map[macaddr.MAC]string{
				siteMacRoot: "lan1", siteMacAP: "lan1", siteRootCli1: "lan1", siteRootCli2: "lan1",
				siteAPCli1: "lan1", siteAPCli2: "lan1", siteMidCli1: "lan1", siteMidCli2: "lan1",
				siteFarCli: "lan2",
			},
		},
	}
}

type remoteSiteIDs struct{ root, ap, far string }

// newPolledLive crea un Live que acaba de sondear a polled.
func newPolledLive(polled map[string]*routerPolled) *Live {
	l := NewLive(nil, nil, routersFromPolled(polled), nil)
	for id, p := range polled {
		l.routerMacs[id] = p.brMac
	}
	return l
}

// Los desempates por id no deben decidir: cada escenario corre con el router
// remoto primero y último en orden alfabético.
func forRemoteSiteIDs(t *testing.T, run func(t *testing.T, ids remoteSiteIDs)) {
	t.Helper()
	t.Run("root sorts first", func(t *testing.T) { run(t, remoteSiteIDs{"a-root", "b-ap", "c-far"}) })
	t.Run("root sorts last", func(t *testing.T) { run(t, remoteSiteIDs{"z-root", "b-ap", "a-far"}) })
}

// assertSiteClients comprueba que cada cliente del sitio remoto cuelga de la
// unidad donde está enchufado.
func assertSiteClients(t *testing.T, devs []Device, ids remoteSiteIDs) {
	t.Helper()
	assertDeviceRouters(t, devs, map[macaddr.MAC]string{
		siteRootCli1: ids.root, siteRootCli2: ids.root, siteMidCli1: ids.root, siteMidCli2: ids.root,
		siteAPCli1: ids.ap, siteAPCli2: ids.ap,
		siteFarCli: ids.far,
	})
}

func assertDists(t *testing.T, dists []DistributionNode, want ...string) {
	t.Helper()
	var got []string
	for _, dn := range dists {
		got = append(got, dn.ID)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("switches inferidos = %v, esperaba %v", got, want)
	}
}

// El árbol del gateway no alcanza al sitio remoto, pero una boca que aprende a
// otra unidad sigue siendo un enlace: ni ancla clientes ni infiere switches.
func TestRemoteSiteWithoutRootKeepsOwnClients(t *testing.T) {
	for _, agentOnly := range []bool{false, true} {
		name := "ssh APs"
		if agentOnly {
			name = "agent-only APs"
		}
		t.Run(name, func(t *testing.T) {
			forRemoteSiteIDs(t, func(t *testing.T, ids remoteSiteIDs) {
				polled := remoteSitePolled(ids)
				polled[ids.ap].cfg.AgentOnly = agentOnly
				polled[ids.far].cfg.AgentOnly = agentOnly
				l := newPolledLive(polled)
				devs, dists := runFleetGraphTick(l, polled, fgTestNow)
				assertSiteClients(t, devs, ids)
				if agentOnly {
					assertDists(t, dists, "dist-"+ids.ap+"-lan2")
				} else {
					assertDists(t, dists)
				}
			})
		})
	}
}

// Una unidad que puede inferir switches ve en su uplink MACs que nadie más
// confirma como clientes (sin ARP): no debe pintarlas como un switch propio.
func TestRemoteSiteNoPhantomSwitchOnUplink(t *testing.T) {
	for _, tt := range []struct {
		name string
		cfg  RouterConfig
	}{
		{"agent-only AP", RouterConfig{AgentOnly: true}},
		{"managed switch", RouterConfig{Type: "managed-switch"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			forRemoteSiteIDs(t, func(t *testing.T, ids remoteSiteIDs) {
				polled := remoteSitePolled(ids)
				polled[ids.root].arp = nil
				// Un cliente ya atribuido al router delataría la boca como enlace.
				delete(polled[ids.ap].fdb, siteRootCli1)
				delete(polled[ids.ap].fdb, siteRootCli2)
				polled[ids.ap].cfg.AgentOnly = tt.cfg.AgentOnly
				polled[ids.ap].cfg.Type = tt.cfg.Type
				l := newPolledLive(polled)
				_, dists := runFleetGraphTick(l, polled, fgTestNow)
				assertDists(t, dists, "dist-"+ids.ap+"-lan2")
			})
		})
	}
}

// Dos vecinos LLDP no dicen cuál está encima: si su cadena no llega al gateway,
// el LLDP no orienta las bocas.
func TestRemoteSiteLldpDoesNotInvertTree(t *testing.T) {
	neighbor := func(port, id string, mac macaddr.MAC, portDesc string) LldpNeighbor {
		return LldpNeighbor{Port: port, Chassis: id, ChassisMac: mac, PortDesc: portDesc}
	}
	forRemoteSiteIDs(t, func(t *testing.T, ids remoteSiteIDs) {
		polled := remoteSitePolled(ids)
		polled[ids.root].lldp = []LldpNeighbor{neighbor("lan2", ids.ap, siteMacAP, "lan1")}
		polled[ids.ap].lldp = []LldpNeighbor{
			neighbor("lan1", ids.root, siteMacRoot, "lan2"), neighbor("lan3", ids.far, siteMacFar, "lan1"),
		}
		polled[ids.far].lldp = []LldpNeighbor{neighbor("lan1", ids.ap, siteMacAP, "lan3")}
		l := newPolledLive(polled)
		devs, _ := runFleetGraphTick(l, polled, fgTestNow)
		assertSiteClients(t, devs, ids)
	})
}

// Un AP que falla un sondeo no cede sus clientes a la unidad de arriba.
func TestRemoteSiteMissedPollKeepsClientsOnUnit(t *testing.T) {
	forRemoteSiteIDs(t, func(t *testing.T, ids remoteSiteIDs) {
		polled := remoteSitePolled(ids)
		l := newPolledLive(polled)
		runFleetGraphTick(l, polled, fgTestNow)
		missed := remoteSitePolled(ids)
		delete(missed, ids.ap)
		devs, _ := runFleetGraphTick(l, missed, fgTestNow+10_000)
		assertSiteClients(t, devs, ids)
	})
}

// Los clientes de una unidad que nunca se sondea (pausada) cuelgan de la unidad
// sondeada que los ve más cerca, no del gateway.
func TestNeverPolledUnitLeavesClientsToUnitAbove(t *testing.T) {
	polled := scenarioAPolled()
	l := newPolledLive(polled)
	delete(polled, "sat")
	devs, _ := runFleetGraphTick(l, polled, fgTestNow)
	assertDeviceRouters(t, devs, map[macaddr.MAC]string{fgMacSatCli: "base", fgMacPi: "base"})
}

// Un enlace sin dirección es la evidencia más débil: no degrada un rol
// recordado, y cede en cuanto se conoce la dirección.
func TestPortRoleMemoUndirectedIsWeakest(t *testing.T) {
	m := portRoleMemo{}
	m.update("ap", map[string]portRole{"lan1": roleRoot, "lan2": roleDown, "lan3": roleUndirected}, fgTestNow)
	m.update("ap", map[string]portRole{"lan1": roleUndirected, "lan2": roleUndirected, "lan3": roleDown}, fgTestNow+1)
	want := map[string]portRole{"lan1": roleRoot, "lan2": roleDown, "lan3": roleDown}
	if got := m.roles()["ap"]; !reflect.DeepEqual(got, want) {
		t.Errorf("roles = %v, esperaba %v", got, want)
	}
}
