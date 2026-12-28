package adapters

import (
	"maps"
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
)

// Clientes cableados que cambian de boca, callan o cuelgan de una unidad que no
// informa de su FDB.

const fgTestNow = int64(1_700_000_000_000)

// gwAPPolled: un AP en la lan2 del gateway. Pi cuelga de la lan3 del AP, y TV de
// un switch no gestionado entre ambos.
func gwAPPolled() map[string]*routerPolled {
	return map[string]*routerPolled{
		"gateway": {
			cfg: RouterConfig{ID: "gateway", IsGateway: true}, brMac: fgMacGW,
			fdb: map[macaddr.MAC]string{fgMacBase: "lan2", fgMacPi: "lan2", fgMacTV: "lan2"},
		},
		"ap": {
			cfg: RouterConfig{ID: "ap"}, brMac: fgMacBase,
			fdb: map[macaddr.MAC]string{fgMacGW: "lan1", fgMacPi: "lan3", fgMacTV: "lan1"},
		},
	}
}

// addSecondAP cuelga otro AP (ap2) de la lan5 del gateway.
func addSecondAP(polled map[string]*routerPolled) {
	polled["gateway"].fdb[fgMacSat] = "lan5"
	polled["ap2"] = &routerPolled{
		cfg: RouterConfig{ID: "ap2"}, brMac: fgMacSat,
		fdb: map[macaddr.MAC]string{fgMacGW: "lan1"},
	}
}

func assertDeviceRouters(t *testing.T, devs []Device, want map[macaddr.MAC]string) {
	t.Helper()
	for mac, routerID := range want {
		if d := mustDevice(t, devs, mac.String()); d.RouterID != routerID {
			t.Errorf("%s: RouterID=%q, esperaba %q", mac, d.RouterID, routerID)
		}
	}
}

// Los clientes que el gateway ve por la boca de un AP sin FDB siguen en línea,
// atribuidos a él. Mientras el AP calle conservan esa boca, y cuando vuelve a
// informar se olvida: no decía dónde están enchufados.
func TestUnitWithoutFdbKeepsClientsPresent(t *testing.T) {
	arp := map[macaddr.MAC]string{fgMacPi: "192.0.2.5", fgMacTV: "192.0.2.6"}
	silent := gwAPPolled()
	silent["gateway"].arp = arp
	silent["ap"].fdb = nil
	l := NewLive(nil, nil, routersFromPolled(silent), nil)
	attrsAt := func(polled map[string]*routerPolled, now int64) (routerID, port string) {
		devs, _ := runFleetGraphTick(l, polled, now)
		d := mustDevice(t, devs, fgMacPi.String())
		if !d.Online {
			t.Errorf("%s fuera de línea", d.MAC)
		}
		return d.RouterID, d.Port
	}
	if id, port := attrsAt(silent, fgTestNow); id != "gateway" || port != "lan2" {
		t.Errorf("AP sin FDB: %s/%s, esperaba gateway/lan2", id, port)
	}

	// Los clientes callan: el gateway solo los tiene en su ARP.
	delete(silent["gateway"].fdb, fgMacPi)
	delete(silent["gateway"].fdb, fgMacTV)
	if id, port := attrsAt(silent, fgTestNow+60_000); id != "gateway" || port != "lan2" {
		t.Errorf("cliente callado: %s/%s, esperaba gateway/lan2", id, port)
	}

	back := gwAPPolled()
	back["gateway"].arp = arp
	for _, p := range back {
		delete(p.fdb, fgMacPi)
		delete(p.fdb, fgMacTV)
	}
	if id, port := attrsAt(back, fgTestNow+120_000); id != "gateway" || port != "" {
		t.Errorf("AP de vuelta: %s/%s, esperaba gateway sin boca", id, port)
	}
}

// Un AP anclado a mano que falla un sondeo no hace desaparecer a sus clientes,
// ni en el resumen (que lista toda la flota) ni en el detalle (solo lo sondeado).
func TestPinnedUnitMissedPollKeepsClients(t *testing.T) {
	pin := []TopologyOverride{{Kind: "attach", MAC: "ap", Parent: "gateway:lan2", Enabled: true}}
	fleet := []Router{{ID: "gateway", MAC: fgMacGW}, {ID: "ap", MAC: fgMacBase}}
	for name, routerList := range map[string][]Router{"resumen": fleet, "detalle": nil} {
		t.Run(name, func(t *testing.T) {
			polled := gwAPPolled()
			l := NewLive(nil, nil, routersFromPolled(polled), nil)
			l.routerMacs["ap"] = fgMacBase
			l.attributeDeviceSet(polled, testGatewayID(l, polled), routerList, pin, fgTestNow)
			missed := gwAPPolled()
			delete(missed, "ap")
			_, built, _ := l.attributeDeviceSet(missed, testGatewayID(l, missed), routerList, pin, fgTestNow+10_000)
			assertDeviceRouters(t, built.devices, map[macaddr.MAC]string{fgMacPi: "ap", fgMacTV: "gateway"})
		})
	}
}

// Una unidad que falla un sondeo no cede sus clientes a la de arriba.
func TestMissedPollKeepsClientsOnUnitAtHome(t *testing.T) {
	polled := scenarioAPolled()
	l := NewLive(nil, nil, routersFromPolled(polled), nil)
	l.routerMacs["sat"] = fgMacSat
	runFleetGraphTick(l, polled, fgTestNow)
	missed := scenarioAPolled()
	delete(missed, "sat")
	devs, _ := runFleetGraphTick(l, missed, fgTestNow+10_000)
	assertDeviceRouters(t, devs, map[macaddr.MAC]string{fgMacSatCli: "sat", fgMacPi: "base", fgMacTV: "base"})
}

// En un AP tonto la boca "wan" es una más del bridge: el cliente enchufado en
// ella es suyo, no del gateway que lo ve en tránsito.
func TestClientOnBridgedWanPort(t *testing.T) {
	polled := gwAPPolled()
	polled["ap"].fdb[fgMacPi] = "wan"
	l := NewLive(nil, nil, routersFromPolled(polled), nil)
	devs, _ := runFleetGraphTick(l, polled, fgTestNow)
	assertDeviceRouters(t, devs, map[macaddr.MAC]string{fgMacPi: "ap"})
}

// Un cliente que pasa del AP al switch intermedio cuelga del gateway en cuanto el
// AP lo ve por su subida, sin esperar a que caduque la memo.
func TestClientMovedAboveItsUnitLeavesIt(t *testing.T) {
	polled := gwAPPolled()
	l := NewLive(nil, nil, routersFromPolled(polled), nil)
	runFleetGraphTick(l, polled, fgTestNow)
	moved := gwAPPolled()
	moved["ap"].fdb[fgMacPi] = "lan1"
	devs, _ := runFleetGraphTick(l, moved, fgTestNow+60_000)
	assertDeviceAttrs(t, devs, map[macaddr.MAC]wantDevAttr{
		fgMacPi: {routerID: "gateway", port: "lan2", attachTo: "dist-gateway-lan2"},
	})
}

// Un cliente que cambia de rama y luego calla se queda donde se le vio por última
// vez: la memo de su boca anterior no lo devuelve a ella.
func TestClientMovedToOtherBranchStaysWhenQuiet(t *testing.T) {
	build := func() map[string]*routerPolled {
		polled := gwAPPolled()
		addSecondAP(polled)
		polled["gateway"].arp = map[macaddr.MAC]string{fgMacPi: "192.0.2.5"}
		return polled
	}
	polled := build()
	l := NewLive(nil, nil, routersFromPolled(polled), nil)
	runFleetGraphTick(l, polled, fgTestNow)

	moved := build() // ahora entre el gateway y ap2
	delete(moved["ap"].fdb, fgMacPi)
	moved["gateway"].fdb[fgMacPi] = "lan5"
	moved["ap2"].fdb[fgMacPi] = "lan1"
	runFleetGraphTick(l, moved, fgTestNow+60_000)

	quiet := build()
	delete(quiet["ap"].fdb, fgMacPi)
	delete(quiet["gateway"].fdb, fgMacPi)
	devs, _ := runFleetGraphTick(l, quiet, fgTestNow+120_000)
	assertDeviceAttrs(t, devs, map[macaddr.MAC]wantDevAttr{fgMacPi: {routerID: "gateway", port: "lan5"}})
}

// Mientras el árbol no sitúa a sat, base ve a su cliente en una boca interior:
// eso no borra que estaba en una boca hoja de sat.
func TestLeafMemoSurvivesUnknownBranch(t *testing.T) {
	l := NewLive(nil, nil, scenarioARouters(), nil)
	runFleetGraphTick(l, scenarioAPolled(), fgTestNow)
	missed := scenarioAPolled()
	delete(missed, "sat")
	delete(missed["base"].fdb, fgMacSat)
	delete(missed["gateway"].fdb, fgMacSat)
	runFleetGraphTick(l, missed, fgTestNow+10_000)
	back := scenarioAPolled()
	delete(back["sat"].fdb, fgMacSatCli) // sat vuelve, pero el cliente calla
	devs, _ := runFleetGraphTick(l, back, fgTestNow+20_000)
	assertDeviceRouters(t, devs, map[macaddr.MAC]string{fgMacSatCli: "sat"})
}

// El ARP de una unidad no dice dónde está enchufado el cliente: uno callado
// conserva su unidad aunque otra rama también lo tenga en su ARP.
func TestQuietClientKeepsUnitWhenSiblingHasArp(t *testing.T) {
	build := func() map[string]*routerPolled {
		polled := gwAPPolled()
		addSecondAP(polled)
		polled["ap2"].fdb[fgMacPi] = "lan4"
		polled["ap"].fdb[fgMacPi] = "lan1"
		polled["ap"].arp = map[macaddr.MAC]string{fgMacPi: "192.0.2.5"}
		return polled
	}
	polled := build()
	l := NewLive(nil, nil, routersFromPolled(polled), nil)
	runFleetGraphTick(l, polled, fgTestNow)
	quiet := build()
	for _, p := range quiet {
		delete(p.fdb, fgMacPi)
	}
	devs, _ := runFleetGraphTick(l, quiet, fgTestNow+60_000)
	assertDeviceAttrs(t, devs, map[macaddr.MAC]wantDevAttr{fgMacPi: {routerID: "ap2", port: "lan4"}})
}

// Un rol que caduca en un tick no debe tapar la evidencia fresca de ese tick: la
// antigua subida de sat baja ahora hacia base.
func TestExpiredRootPortYieldsToFreshDownRole(t *testing.T) {
	l := NewLive(nil, nil, scenarioARouters(), nil)
	l.buildFleetGraph(scenarioAPolled(), testGatewayID(l, scenarioAPolled()), nil, nil, fgTestNow)
	polled := scenarioAPolled()
	polled["sat"].fdb = map[macaddr.MAC]string{fgMacPi: "lan1"}
	swapped := []TopologyOverride{
		{Kind: "attach", MAC: "sat", Parent: "gateway:lan2", Enabled: true},
		{Kind: "attach", MAC: "base", Parent: "sat:lan1", Enabled: true},
	}
	fg := l.buildFleetGraph(polled, testGatewayID(l, polled), nil, swapped, fgTestNow+portRoleTTL.Milliseconds()+1_000)
	if got := fg.roles.role("sat", "lan1"); got != roleDown {
		t.Errorf("sat/lan1: role=%v, esperaba de bajada (%v)", got, roleDown)
	}
}

// Lo mismo si el cliente pasa a una boca interior de otra unidad, aunque la memo
// antigua fuera de una boca hoja.
func TestClientMovedBehindAnotherUnitStaysWhenQuiet(t *testing.T) {
	macSw := macaddr.MustParse("AA:BB:CC:00:00:12")
	build := func() map[string]*routerPolled {
		polled := gwAPPolled()
		addSecondAP(polled) // ap2, ahora tras sw
		polled["gateway"].arp = map[macaddr.MAC]string{fgMacPi: "192.0.2.5"}
		polled["gateway"].fdb[macSw] = "lan5"
		polled["ap2"].fdb[macSw] = "lan1"
		polled["sw"] = &routerPolled{
			cfg: RouterConfig{ID: "sw"}, brMac: macSw,
			fdb: map[macaddr.MAC]string{fgMacGW: "lan1", fgMacSat: "lan3"},
		}
		return polled
	}
	l := NewLive(nil, nil, routersFromPolled(build()), nil)
	runFleetGraphTick(l, build(), fgTestNow)

	moved := build() // entre sw y ap2
	delete(moved["ap"].fdb, fgMacPi)
	moved["gateway"].fdb[fgMacPi] = "lan5"
	moved["sw"].fdb[fgMacPi] = "lan3"
	moved["ap2"].fdb[fgMacPi] = "lan1"
	runFleetGraphTick(l, moved, fgTestNow+60_000)

	quiet := build()
	delete(quiet["ap"].fdb, fgMacPi)
	delete(quiet["gateway"].fdb, fgMacPi)
	devs, _ := runFleetGraphTick(l, quiet, fgTestNow+120_000)
	assertDeviceAttrs(t, devs, map[macaddr.MAC]wantDevAttr{fgMacPi: {routerID: "sw", port: "lan3"}})
}

// Y si pasa a la rama de un AP que no informa de su FDB.
func TestClientMovedBehindSilentUnitLeavesOldOne(t *testing.T) {
	build := func() map[string]*routerPolled {
		polled := gwAPPolled()
		addSecondAP(polled)
		polled["gateway"].arp = map[macaddr.MAC]string{fgMacPi: "192.0.2.5"}
		return polled
	}
	l := NewLive(nil, nil, routersFromPolled(build()), nil)
	runFleetGraphTick(l, build(), fgTestNow)

	moved := build()
	delete(moved["ap"].fdb, fgMacPi)
	moved["gateway"].fdb[fgMacPi] = "lan5"
	moved["ap2"].fdb = nil
	runFleetGraphTick(l, moved, fgTestNow+60_000)

	quiet := build()
	delete(quiet["ap"].fdb, fgMacPi)
	delete(quiet["gateway"].fdb, fgMacPi)
	quiet["ap2"].fdb = nil
	devs, _ := runFleetGraphTick(l, quiet, fgTestNow+120_000)
	assertDeviceRouters(t, devs, map[macaddr.MAC]string{fgMacPi: "gateway"})
}

// Un AP que recuerda por su subida a un cliente callado de otra rama, y lo tiene
// en su ARP, no se lo queda.
func TestQuietClientKeepsUnitWhenSiblingSeesItUpstream(t *testing.T) {
	build := func() map[string]*routerPolled {
		polled := gwAPPolled()
		addSecondAP(polled)
		polled["gateway"].fdb[fgMacPi] = "lan5"
		polled["ap2"].fdb[fgMacPi] = "lan4"
		polled["ap"].fdb[fgMacPi] = "lan1"
		polled["ap"].arp = map[macaddr.MAC]string{fgMacPi: "192.0.2.5"}
		return polled
	}
	l := NewLive(nil, nil, routersFromPolled(build()), nil)
	runFleetGraphTick(l, build(), fgTestNow)
	quiet := build()
	delete(quiet["ap2"].fdb, fgMacPi)
	delete(quiet["gateway"].fdb, fgMacPi)
	devs, _ := runFleetGraphTick(l, quiet, fgTestNow+60_000)
	assertDeviceAttrs(t, devs, map[macaddr.MAC]wantDevAttr{fgMacPi: {routerID: "ap2", port: "lan4"}})
}

// La boca por encima de una unidad sin FDB se marca con el nombre del bridge,
// aunque el uplink gane por LLDP con otro PortDesc (#1380).
func TestBlindPortUsesBridgeName(t *testing.T) {
	polled := scenarioAPolled()
	polled["sat"].fdb = nil
	polled["sat"].lldp = []LldpNeighbor{{Port: "lan1", Chassis: "Base", ChassisMac: fgMacBase, PortDesc: "3"}}
	delete(polled["gateway"].fdb, fgMacSat) // solo el árbol sabe que sat está ahí
	l := NewLive(nil, nil, scenarioARouters(), nil)
	fg := l.buildFleetGraph(polled, testGatewayID(l, polled), nil, nil, fgTestNow)
	want := map[routerPort]bool{{"base", "lan3"}: true, {"gateway", "lan2"}: true}
	if !maps.Equal(fg.blind, want) {
		t.Errorf("blind = %v, esperaba %v", fg.blind, want)
	}
}
