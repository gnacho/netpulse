package adapters

import (
	"fmt"
	"slices"
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
)

// Cadena de APs: el gateway gw (única boca LAN, eth1) cableado directo a ap1
// (br0 y eth0 propia en selfMacs), ap1/lan3 hacia un switch no gestionado (2
// clientes y ap2), ap2/lan1 con 2 clientes y ap1/ath2 hacia ap3 (backhaul wifi).
// Ninguna MAC de eth1 forma un switch propio de gw: no debe inferirse
// dist-gw-eth1.
var (
	chainMacGw      = macaddr.MustParse("02:00:00:00:00:01")
	chainMacAP1     = macaddr.MustParse("02:00:00:00:00:10")
	chainMacAP1Eth0 = macaddr.MustParse("02:00:00:00:00:11")
	chainMacAP2     = macaddr.MustParse("02:00:00:00:00:20")
	chainMacAP3     = macaddr.MustParse("02:00:00:00:00:30")
	chainMacAlias   = macaddr.MustParse("02:00:00:00:01:99")
	chainMacWatch   = macaddr.MustParse("02:00:00:00:01:98")

	chainAP1Lan3Clients = chainClientMACs(0x10, 2)
	chainAP2Lan1Clients = chainClientMACs(0x20, 2)
	chainAP1WifiClients = chainClientMACs(0x30, 2)
	chainAP2WifiClients = chainClientMACs(0x40, 2)
	chainAP3WifiClients = chainClientMACs(0x50, 2)
)

func chainClientMACs(group byte, n int) []macaddr.MAC {
	out := make([]macaddr.MAC, n)
	for i := range n {
		out[i] = macaddr.MustParse(fmt.Sprintf("02:00:00:00:%02X:%02X", group, i+1))
	}
	return out
}

func apChainPolled(aliasOnAP2Wifi bool) map[string]*routerPolled {
	gwFdb := map[macaddr.MAC]string{
		chainMacAP1:     "eth1",
		chainMacAP1Eth0: "eth1",
		chainMacAP2:     "eth1",
		chainMacAP3:     "eth1",
		chainMacAlias:   "eth1",
		chainMacWatch:   "eth1",
	}
	ap1Fdb := map[macaddr.MAC]string{
		chainMacAP2: "lan3",
		chainMacAP3: "ath2",
	}
	ap2Fdb := map[macaddr.MAC]string{}
	ap1Wifi := map[macaddr.MAC]WirelessClient{}
	ap2Wifi := map[macaddr.MAC]WirelessClient{}
	ap3Wifi := map[macaddr.MAC]WirelessClient{}

	for _, mac := range chainAP1Lan3Clients {
		gwFdb[mac] = "eth1"
		ap1Fdb[mac] = "lan3"
	}
	for _, mac := range chainAP2Lan1Clients {
		gwFdb[mac] = "eth1"
		ap2Fdb[mac] = "lan1"
	}
	for _, mac := range chainAP1WifiClients {
		gwFdb[mac] = "eth1"
		ap1Wifi[mac] = WirelessClient{Band: "5 GHz", SignalDbm: -55}
	}
	for _, mac := range chainAP2WifiClients {
		gwFdb[mac] = "eth1"
		ap2Wifi[mac] = WirelessClient{Band: "2.4 GHz", SignalDbm: -60}
	}
	for _, mac := range chainAP3WifiClients {
		gwFdb[mac] = "eth1"
		ap3Wifi[mac] = WirelessClient{Band: "5 GHz", SignalDbm: -62}
	}
	if aliasOnAP2Wifi {
		ap2Wifi[chainMacAlias] = WirelessClient{Band: "5 GHz", SignalDbm: -43}
	}

	return map[string]*routerPolled{
		"gw": {
			cfg:    RouterConfig{ID: "gw", Name: "gw", Type: "openwrt", IsGateway: true},
			brMac:  chainMacGw,
			fdb:    gwFdb,
			arp:    map[macaddr.MAC]string{chainMacAlias: "192.0.2.119"},
			leases: []DhcpLease{{MAC: chainMacAlias, IP: "192.0.2.119"}},
		},
		"ap1": {
			cfg:       RouterConfig{ID: "ap1", Name: "ap1", Type: "external", AgentOnly: true},
			agentKind: "external",
			brMac:     chainMacAP1,
			selfMacs:  []macaddr.MAC{chainMacAP1, chainMacAP1Eth0},
			fdb:       ap1Fdb,
			wireless:  ap1Wifi,
		},
		"ap2": {
			cfg:       RouterConfig{ID: "ap2", Name: "ap2", Type: "external", AgentOnly: true},
			agentKind: "external",
			brMac:     chainMacAP2,
			selfMacs:  []macaddr.MAC{chainMacAP2},
			fdb:       ap2Fdb,
			wireless:  ap2Wifi,
		},
		"ap3": {
			cfg:       RouterConfig{ID: "ap3", Name: "ap3", Type: "external", AgentOnly: true},
			agentKind: "external",
			brMac:     chainMacAP3,
			selfMacs:  []macaddr.MAC{chainMacAP3},
			fdb:       map[macaddr.MAC]string{},
			wireless:  ap3Wifi,
		},
	}
}

func TestFleetGraphDownPortNoEmptySwitch(t *testing.T) {
	tests := []struct {
		name           string
		aliasOnAP2Wifi bool
		linkAliasTo    string
	}{
		{
			name:           "MAC enlazada como alias en device_links",
			aliasOnAP2Wifi: true,
			linkAliasTo:    chainAP2Lan1Clients[0].String(), // cliente cableado de ap2
		},
		{
			name:           "MAC sin enlazar como cliente cableado real junto a la selfMac de ap1",
			aliasOnAP2Wifi: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := openLiveTestDB(t)
			now := int64(1_700_000_000_000)

			polled := apChainPolled(tt.aliasOnAP2Wifi)
			l := NewLive(nil, d, routersFromPolled(polled), nil)

			// Watch offline atribuido previamente por wifi a ap1 (sembrado tras
			// NewLive porque la migración attrib_v2 vacía device_attrib al abrir).
			if _, err := d.Exec(
				`INSERT INTO device_attrib (mac, router_id, band, signal_dbm, last_seen) VALUES (?, ?, ?, ?, ?)`,
				chainMacWatch.String(), "ap1", "2.4 GHz", -70, now,
			); err != nil {
				t.Fatalf("sembrar device_attrib: %v", err)
			}

			if tt.linkAliasTo != "" {
				if _, err := d.Exec(
					`INSERT INTO device_links (mac, canonical) VALUES (?, ?)`,
					chainMacAlias.String(), tt.linkAliasTo,
				); err != nil {
					t.Fatalf("sembrar device_links: %v", err)
				}
			}

			_, built, dists := l.attributeDeviceSet(polled, testGatewayID(l, polled), nil, nil, now)

			distByID := map[string]DistributionNode{}
			for _, dn := range dists {
				distByID[dn.ID] = dn
			}
			if dn, bad := distByID["dist-gw-eth1"]; bad {
				attached := []string{}
				for _, dev := range built.devices {
					if dev.AttachTo == dn.ID {
						attached = append(attached, dev.MAC.String())
					}
				}
				t.Errorf("no debía crearse dist-gw-eth1, obtuve %+v (adjuntos=%v)", dn, attached)
			}
			for id, wantCount := range map[string]int{
				"dist-ap1-lan3": len(chainAP1Lan3Clients),
				"dist-ap2-lan1": len(chainAP2Lan1Clients),
			} {
				dn, ok := distByID[id]
				if !ok {
					t.Errorf("faltaba el distnode esperado %s en %+v", id, dists)
					continue
				}
				if dn.Kind != "inferred" || dn.MacCount != wantCount {
					t.Errorf("distnode %s = %+v, esperaba Kind=inferred MacCount=%d", id, dn, wantCount)
				}
			}
		})
	}
}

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

// Un cliente apagado cae al gateway solo por defecto: su recuerdo en una boca
// que lleva a otra unidad no es prueba de un switch.
func TestFleetGraphOfflineClientsInferNoSwitchOnDownPort(t *testing.T) {
	const t0 = int64(1_700_000_000_000)
	clients := []macaddr.MAC{fgMacPi, fgMacTV}
	l := NewLive(nil, nil, scenarioARouters(), nil)

	// Tras reiniciar el servidor, solo el gateway los recuerda todavía.
	runFleetGraphTick(l, leasedAt(clients, "base", "sat"), t0)

	devs, dists := runFleetGraphTick(l, leasedAt(clients, "gateway", "base", "sat"), t0+60_000)
	assertNoDist(t, dists, "dist-gateway-lan2")
	for _, mac := range clients {
		if d := mustDevice(t, devs, mac.String()); d.Online || d.Port != "" || d.AttachTo != "" {
			t.Errorf("%s = {Online:%v Port:%q AttachTo:%q}, esperaba apagado y sin boca", mac, d.Online, d.Port, d.AttachTo)
		}
	}
}

// managedSwitchPolled: un switch gestionado (sw) en la lan2 del gateway, con un
// AP en su boca p5. mystery son MACs que solo aprende esa boca.
func managedSwitchPolled(mystery ...macaddr.MAC) map[string]*routerPolled {
	polled := map[string]*routerPolled{
		"gateway": {
			cfg: RouterConfig{ID: "gateway", IsGateway: true}, brMac: fgMacGW,
			fdb: map[macaddr.MAC]string{fgMacBase: "lan2", fgMacSat: "lan2"},
		},
		"sw": {
			cfg: RouterConfig{ID: "sw", Type: "managed-switch"}, brMac: fgMacBase,
			fdb: map[macaddr.MAC]string{fgMacGW: "p1", fgMacSat: "p5"},
		},
		"ap": {
			cfg: RouterConfig{ID: "ap"}, brMac: fgMacSat,
			fdb: map[macaddr.MAC]string{fgMacGW: "lan1"},
		},
	}
	for _, mac := range mystery {
		polled["sw"].fdb[mac] = "p5"
	}
	return polled
}

// La boca de un switch gestionado que baja a un AP también aprende en tránsito
// MACs que no son dispositivos (p. ej. bloqueadas): no forman un switch hoja.
func TestManagedSwitchDownPortIgnoresUnknownMacs(t *testing.T) {
	polled := managedSwitchPolled(fgMacPi, fgMacTV)
	l := NewLive(nil, nil, routersFromPolled(polled), nil)
	fg := l.buildFleetGraph(polled, testGatewayID(l, polled), nil, nil, fgTestNow)
	_, dists := inferTopologyWithGraph(polled, nil, fg)
	assertNoDist(t, dists, "dist-sw-p5")
}

// Si el AP no informa de su FDB, lo que el switch gestionado ve por esa boca
// puede estar enchufado en el AP: tampoco es un switch hoja.
func TestManagedSwitchPortAboveUnitWithoutFdbInfersNoSwitch(t *testing.T) {
	polled := managedSwitchPolled(fgMacPi, fgMacTV)
	polled["ap"].fdb = nil
	polled["gateway"].arp = map[macaddr.MAC]string{fgMacPi: "192.0.2.5", fgMacTV: "192.0.2.6"}
	l := NewLive(nil, nil, routersFromPolled(polled), nil)
	_, dists := runFleetGraphTick(l, polled, fgTestNow)
	assertNoDist(t, dists, "dist-sw-p5")
}

// Lo mismo en el gateway, con un AP que no informa de su FDB.
func TestGatewayPortAboveUnitWithoutFdbInfersNoSwitch(t *testing.T) {
	polled := gwAPPolled()
	polled["ap"].fdb = nil
	l := NewLive(nil, nil, routersFromPolled(polled), nil)
	devs, dists := runFleetGraphTick(l, polled, fgTestNow)
	assertNoDist(t, dists, "dist-gateway-lan2")
	want := wantDevAttr{routerID: "gateway", port: "lan2"}
	assertDeviceAttrs(t, devs, map[macaddr.MAC]wantDevAttr{fgMacPi: want, fgMacTV: want})
}

// Un AP que falla un sondeo tampoco convierte en switch a los clientes que el
// gateway ve por su boca, esté anclado a mano o no.
func TestMissedPollInfersNoSwitchAbove(t *testing.T) {
	pin := []TopologyOverride{{Kind: "attach", MAC: "ap", Parent: "gateway:lan2", Enabled: true}}
	for name, overrides := range map[string][]TopologyOverride{"sin anclar": nil, "anclado": pin} {
		t.Run(name, func(t *testing.T) {
			polled := gwAPPolled()
			l := NewLive(nil, nil, routersFromPolled(polled), nil)
			l.routerMacs["ap"] = fgMacBase
			delete(polled, "ap")
			_, _, dists := l.attributeDeviceSet(polled, testGatewayID(l, polled), nil, overrides, fgTestNow)
			assertNoDist(t, dists, "dist-gateway-lan2")
		})
	}
}

// Dos clientes en línea entre un switch gestionado y un AP que sí informa de su
// FDB son un switch hoja; apagados, con solo la concesión DHCP, no.
func TestManagedSwitchDownPortNeedsOnlineClients(t *testing.T) {
	polled := managedSwitchPolled(fgMacPi, fgMacTV)
	l := NewLive(nil, nil, routersFromPolled(polled), nil)
	fg := l.buildFleetGraph(polled, testGatewayID(l, polled), nil, nil, fgTestNow)
	for _, online := range []bool{true, false} {
		devices := []Device{dev(fgMacPi.String(), "gateway", "cable"), dev(fgMacTV.String(), "gateway", "cable")}
		for i := range devices {
			devices[i].Online = online
		}
		_, dists := inferTopologyWithGraph(polled, devices, fg)
		got := slices.ContainsFunc(dists, func(dn DistributionNode) bool { return dn.ID == "dist-sw-p5" })
		if got != online {
			t.Errorf("clientes en línea=%v: dist-sw-p5=%v", online, got)
		}
	}
}
