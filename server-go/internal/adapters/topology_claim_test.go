package adapters

import (
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
)

// #1417: flota con switches gestionados sondeados por SNMP como "external"
// (el montaje de #1137). El gateway los ve por LLDP en su puerto de uplink;
// como su Type no es "managed-switch", inferLldpLinks trata el enlace como
// router↔router y marca el puerto como resuelto SIN crear distnode.
// claimSwitchFdbClients reclama para cada switch de flota los clientes
// cableados (atribuidos al gateway) que SU FDB aprendió en un puerto que no
// es su root port.
//
// Desde #1791 la inferencia de hojas #1325 SI cubre estos switches: un puerto
// con 2+ clientes genera su nodo "inferred" y los clientes cuelgan de el con
// su puerto fisico. Los puertos con un solo cliente los sigue resolviendo
// claim, que no re-ancla los clientes de una hoja ya creada.

var (
	claimGwMac   = macaddr.MustParse("AA:BB:CC:00:00:01")
	claimSw1Mac  = macaddr.MustParse("22:22:22:22:22:01")
	claimSw2Mac  = macaddr.MustParse("22:22:22:22:22:02")
	claimSw16Mac = macaddr.MustParse("22:22:22:22:22:16")
)

func claimFlotaPolled() map[string]*routerPolled {
	return map[string]*routerPolled{
		"gateway": {
			cfg:   RouterConfig{ID: "gateway", Type: "openwrt", IsGateway: true},
			brMac: claimGwMac,
			fdb: map[macaddr.MAC]string{
				macaddr.MustParse("11:11:11:11:11:01"): "lan1", // sonos1 (detrás de sw1)
				macaddr.MustParse("11:11:11:11:11:02"): "lan1", // sonos2 (detrás de sw1)
				macaddr.MustParse("11:11:11:11:11:03"): "lan1", // sonos3 (detrás de sw1)
				macaddr.MustParse("11:11:11:11:11:04"): "lan1", // sonos4 (detrás de sw2)
				macaddr.MustParse("11:11:11:11:11:09"): "lan4", // cableado directo del gateway
				claimSw1Mac:                            "lan1",
				claimSw2Mac:                            "lan1",
			},
			lldp: []LldpNeighbor{{Port: "lan1", ChassisMac: claimSw1Mac, Chassis: "sw1", Mgmt: "192.168.1.2"}},
		},
		"sw1": {
			cfg:   RouterConfig{ID: "sw1", Type: "external", SnmpEnabled: true, Host: "192.168.1.2"},
			brMac: claimSw1Mac,
			fdb: map[macaddr.MAC]string{
				claimGwMac:                             "Port 1", // root port (hacia el gateway)
				macaddr.MustParse("11:11:11:11:11:01"): "Port 5",
				macaddr.MustParse("11:11:11:11:11:02"): "Port 5",
				macaddr.MustParse("11:11:11:11:11:03"): "Port 6",
				macaddr.MustParse("11:11:11:11:11:04"): "Port 2", // trunk hacia sw2
				claimSw2Mac:                            "Port 2",
			},
		},
		"sw2": {
			cfg:   RouterConfig{ID: "sw2", Type: "external", SnmpEnabled: true, Host: "192.168.1.3"},
			brMac: claimSw2Mac,
			fdb: map[macaddr.MAC]string{
				claimGwMac:                             "Port 1", // root port
				macaddr.MustParse("11:11:11:11:11:04"): "Port 3", // acceso
			},
		},
	}
}

// El caso de crowedavid: los Sonos cableados tras sw1/sw2 (externos SNMP)
// deben quedar anclados al nodo del switch que los aprendió en puerto de
// acceso, con el puerto físico del switch, y no colgar del gateway.
func TestClaim1417SonosDetrasDeSwitchSNMP(t *testing.T) {
	polled := claimFlotaPolled()
	devices := []Device{
		dev("11:11:11:11:11:01", "gateway", "cable"),
		dev("11:11:11:11:11:02", "gateway", "cable"),
		dev("11:11:11:11:11:03", "gateway", "cable"),
		dev("11:11:11:11:11:04", "gateway", "cable"),
		dev("11:11:11:11:11:09", "gateway", "cable"),
	}
	devices, dists := inferTopology(polled, devices)
	// #1791: Port 5 de sw1 aprende dos clientes, asi que su hoja ya existe y
	// los dos cuelgan de ella con el puerto fisico conservado.
	if len(dists) != 1 || dists[0].ID != "dist-sw1-Port 5" || dists[0].Kind != "inferred" {
		t.Fatalf("prepara: hoja de sw1 ausente: %+v", dists)
	}
	for i := 0; i < 2; i++ {
		if devices[i].AttachTo != "dist-sw1-Port 5" || devices[i].Port != "Port 5" {
			t.Fatalf("prepara: sonos%d = (%q, %q), quiero la hoja con Port 5", i+1, devices[i].AttachTo, devices[i].Port)
		}
	}
	if devices[2].AttachTo != "" || devices[3].AttachTo != "" {
		t.Fatalf("prepara: sonos3/sonos4 no deben anclarse aun: %q %q", devices[2].AttachTo, devices[3].AttachTo)
	}
	gwID := "gateway"
	uplinks, _ := mergeUplinks(gwID, fleetFdbEvidence(polled, gwID, nil, nil), fleetLldpEvidence(polled, gwID), nil)
	claimSwitchFdbClients(polled, devices, dists, gwID, uplinks)

	// sonos1/2: la hoja de sw1 los conserva (claim no re-ancla una hoja) y el
	// puerto fisico sigue en el chip. sonos3, solo en su puerto, lo reclama
	// claim para el propio switch, como antes.
	for i := 0; i < 2; i++ {
		if devices[i].AttachTo != "dist-sw1-Port 5" || devices[i].Port != "Port 5" {
			t.Fatalf("sonos%d: got (%q, %q), want (dist-sw1-Port 5, Port 5)", i+1, devices[i].AttachTo, devices[i].Port)
		}
	}
	if devices[2].AttachTo != "sw1" || devices[2].Port != "Port 6" {
		t.Fatalf("sonos3: got (%q, %q), want (sw1, Port 6)", devices[2].AttachTo, devices[2].Port)
	}
	// sonos4 lo ven sw1 (trunk) y sw2 (acceso): gana el más profundo.
	if devices[3].AttachTo != "sw2" || devices[3].Port != "Port 3" {
		t.Fatalf("sonos4: got (%q, %q), want (sw2, Port 3)", devices[3].AttachTo, devices[3].Port)
	}
	// El cableado directo del gateway no se toca.
	if devices[4].AttachTo != "" || devices[4].Port != "lan4" {
		t.Fatalf("lan4: got (%q, %q), want (\"\", lan4)", devices[4].AttachTo, devices[4].Port)
	}
}

// El caso de casa (#1374): el uplink de switch16 y PC/Marantz (switch tonto)
// comparten el puerto lan1 del gateway. La FDB de switch16 ve a PC/Marantz en
// lan7, su ROOT port (tráfico upstream): no debe reclamarlos. Un equipo en un
// puerto de acceso (beelink, lan5) sí se reclama aunque hoy cuelgue del blob
// inferido del gateway.
func TestClaim1417RootPortNoReclama(t *testing.T) {
	polled := map[string]*routerPolled{
		"flint2": {
			cfg:   RouterConfig{ID: "flint2", Type: "glinet", IsGateway: true},
			brMac: claimGwMac,
			fdb: map[macaddr.MAC]string{
				macaddr.MustParse("11:11:11:11:11:01"): "lan1", // PC (switch tonto)
				macaddr.MustParse("11:11:11:11:11:02"): "lan1", // marantz
				macaddr.MustParse("11:11:11:11:11:05"): "lan1", // beelink (detrás de switch16)
				claimSw16Mac:                           "lan1",
			},
		},
		"switch16": {
			cfg:   RouterConfig{ID: "switch16", Type: "managed-switch", AgentOnly: true},
			brMac: claimSw16Mac,
			fdb: map[macaddr.MAC]string{
				claimGwMac:                             "lan7", // root port de switch16
				macaddr.MustParse("11:11:11:11:11:01"): "lan7", // PC: upstream, NO reclamar
				macaddr.MustParse("11:11:11:11:11:02"): "lan7", // marantz: upstream, NO reclamar
				macaddr.MustParse("11:11:11:11:11:05"): "lan5", // beelink: acceso, SÍ
			},
		},
	}
	devices := []Device{
		dev("11:11:11:11:11:01", "flint2", "cable"),
		dev("11:11:11:11:11:02", "flint2", "cable"),
		dev("11:11:11:11:11:05", "flint2", "cable"),
	}
	devices, dists := inferTopology(polled, devices)
	before := []string{devices[0].AttachTo, devices[1].AttachTo}
	gwID := "flint2"
	uplinks, _ := mergeUplinks(gwID, fleetFdbEvidence(polled, gwID, nil, nil), fleetLldpEvidence(polled, gwID), nil)
	claimSwitchFdbClients(polled, devices, dists, gwID, uplinks)

	if devices[0].AttachTo != before[0] || devices[1].AttachTo != before[1] {
		t.Fatalf("PC/Marantz (root port upstream) no deben moverse: antes (%q, %q), después (%q, %q)",
			before[0], before[1], devices[0].AttachTo, devices[1].AttachTo)
	}
	if devices[2].AttachTo != "switch16" || devices[2].Port != "lan5" {
		t.Fatalf("beelink: got (%q, %q), want (switch16, lan5)", devices[2].AttachTo, devices[2].Port)
	}
}

// Guardas del reclamo: un cliente wifi (aunque su RouterID sea el gateway) no
// se reclama; un device ya colgado de un device-hub (attachTo que no es
// distnode) se conserva; un switch sin la MAC del gateway en su FDB (root
// port desconocido) no reclama nada.
func TestClaim1417Guardas(t *testing.T) {
	polled := map[string]*routerPolled{
		"gw": {
			cfg:   RouterConfig{ID: "gw", Type: "openwrt", IsGateway: true},
			brMac: claimGwMac,
		},
		"sw1": {
			cfg:   RouterConfig{ID: "sw1", Type: "external", SnmpEnabled: true},
			brMac: claimSw1Mac,
			fdb: map[macaddr.MAC]string{
				// SIN la MAC del gateway: root port desconocido → no reclama.
				macaddr.MustParse("11:11:11:11:11:01"): "Port 5",
				macaddr.MustParse("11:11:11:11:11:02"): "Port 5",
				macaddr.MustParse("11:11:11:11:11:03"): "Port 5",
			},
		},
	}
	devices := []Device{
		dev("11:11:11:11:11:01", "gw", "cable"),
		dev("11:11:11:11:11:02", "gw", "5GHz"),
		{ID: "d-hub", MAC: macaddr.MustParse("11:11:11:11:11:03"), RouterID: "gw", Band: "cable", Online: true, AttachTo: "d-citadel-01"},
	}
	dists := []DistributionNode{}
	gwID := "gw"
	uplinks, _ := mergeUplinks(gwID, fleetFdbEvidence(polled, gwID, nil, nil), fleetLldpEvidence(polled, gwID), nil)
	claimSwitchFdbClients(polled, devices, dists, gwID, uplinks)

	if devices[0].AttachTo != "" || devices[1].AttachTo != "" {
		t.Fatalf("sin root port no hay reclamo: got (%q, %q)", devices[0].AttachTo, devices[1].AttachTo)
	}
	if devices[2].AttachTo != "d-citadel-01" {
		t.Fatalf("el attach al device-hub debe conservarse, got %q", devices[2].AttachTo)
	}
}

// Un puerto de sw1 con hoja inferida #1325 ya creada (switch tonto con >=2
// clientes bajo un switch Type "managed-switch"): el claim llena la hoja
// (attach al distnode) en vez de rodearla colgando los clientes del switch.
func TestClaim1417LlenaHoja1325(t *testing.T) {
	polled := map[string]*routerPolled{
		"gw": {
			cfg:   RouterConfig{ID: "gw", Type: "openwrt", IsGateway: true},
			brMac: claimGwMac,
			fdb: map[macaddr.MAC]string{
				macaddr.MustParse("11:11:11:11:11:01"): "lan1", // tras el switch tonto de sw1
				macaddr.MustParse("11:11:11:11:11:02"): "lan1",
				claimSw1Mac:                            "lan1",
			},
		},
		"sw1": {
			cfg:   RouterConfig{ID: "sw1", Type: "managed-switch"},
			brMac: claimSw1Mac,
			fdb: map[macaddr.MAC]string{
				claimGwMac:                             "Port 1",
				macaddr.MustParse("11:11:11:11:11:01"): "Port 5", // switch tonto (hoja #1325)
				macaddr.MustParse("11:11:11:11:11:02"): "Port 5",
			},
		},
	}
	devices := []Device{
		dev("11:11:11:11:11:01", "gw", "cable"),
		dev("11:11:11:11:11:02", "gw", "cable"),
	}
	hoja := DistributionNode{ID: "dist-sw1-Port 5", Kind: "inferred", RouterID: "sw1", Port: "Port 5", MacCount: 2}
	dists := []DistributionNode{hoja}
	gwID := "gw"
	uplinks, _ := mergeUplinks(gwID, fleetFdbEvidence(polled, gwID, nil, nil), fleetLldpEvidence(polled, gwID), nil)
	claimSwitchFdbClients(polled, devices, dists, gwID, uplinks)

	for i, d := range devices {
		if d.AttachTo != "dist-sw1-Port 5" {
			t.Fatalf("device %d: got %q, want la hoja dist-sw1-Port 5", i, d.AttachTo)
		}
	}
}
