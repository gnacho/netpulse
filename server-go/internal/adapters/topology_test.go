package adapters

import (
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/agent/probe"
)

// FDB/port helpers para los tests de inferencia.
func polledWithFDB(routerID, brMac string, fdb map[string]string) map[string]*routerPolled {
	var parsedBr macaddr.MAC
	if brMac != "" {
		parsedBr = macaddr.MustParse(brMac)
	}
	parsedFdb := make(map[macaddr.MAC]string, len(fdb))
	for k, v := range fdb {
		parsedFdb[macaddr.MustParse(k)] = v
	}
	return map[string]*routerPolled{
		routerID: {cfg: RouterConfig{ID: routerID}, brMac: parsedBr, fdb: parsedFdb},
	}
}

func dev(mac, routerID, band string) Device {
	return Device{ID: "d-" + mac, MAC: macaddr.MustParse(mac), RouterID: routerID, Band: band, Online: true}
}

func TestInferTopologyCableadoDirecto(t *testing.T) {
	polled := polledWithFDB("flint2", "94:83:C4:00:00:01", map[string]string{
		"00:11:32:9C:51:B7": "lan1",
	})
	devices := []Device{dev("00:11:32:9C:51:B7", "flint2", "cable")}
	devices, dists := inferTopology(polled, devices)
	if len(dists) != 0 {
		t.Fatalf("no debería haber distnodes: %+v", dists)
	}
	if devices[0].Port != "lan1" {
		t.Fatalf("port: %q", devices[0].Port)
	}
	if devices[0].AttachTo != "" {
		t.Fatalf("attachTo debería estar vacío: %q", devices[0].AttachTo)
	}
}

func TestInferTopologySwitchInferido(t *testing.T) {
	polled := polledWithFDB("flint2", "94:83:C4:00:00:01", map[string]string{
		"78:2B:CB:AA:01:01": "lan3",
		"8C:EA:48:AA:02:02": "lan3",
		"3C:D9:2B:AA:03:03": "lan3",
	})
	devices := []Device{
		dev("78:2B:CB:AA:01:01", "flint2", "cable"),
		dev("8C:EA:48:AA:02:02", "flint2", "cable"),
		// la 3ª MAC es desconocida (sin device): solo cuenta en macCount
	}
	devices, dists := inferTopology(polled, devices)
	if len(dists) != 1 {
		t.Fatalf("distnodes: %+v", dists)
	}
	dn := dists[0]
	if dn.ID != "dist-flint2-lan3" || dn.Kind != "inferred" || dn.RouterID != "flint2" || dn.Port != "lan3" || dn.MacCount != 3 {
		t.Fatalf("distnode: %+v", dn)
	}
	for _, d := range devices {
		if d.AttachTo != "dist-flint2-lan3" {
			t.Fatalf("attachTo de %s: %q", d.MAC, d.AttachTo)
		}
		if d.Port != "lan3" {
			t.Fatalf("port de %s: %q", d.MAC, d.Port)
		}
	}
}

func TestInferTopologyHipervisor(t *testing.T) {
	polled := polledWithFDB("flint2", "94:83:C4:00:00:01", map[string]string{
		"3C:52:82:10:20:30": "lan2", // host (OUI normal)
		"BC:24:11:00:20:10": "lan2", // CT1 (OUI Proxmox)
		"BC:24:11:00:20:11": "lan2", // CT2
	})
	devices := []Device{
		dev("3C:52:82:10:20:30", "flint2", "cable"),
		dev("BC:24:11:00:20:10", "flint2", "cable"),
		dev("BC:24:11:00:20:11", "flint2", "cable"),
	}
	devices, dists := inferTopology(polled, devices)
	if len(dists) != 1 {
		t.Fatalf("distnodes: %+v", dists)
	}
	dn := dists[0]
	hostID := devices[0].ID
	if dn.Kind != "hypervisor" || dn.HostDeviceID != hostID || dn.MacCount != 3 {
		t.Fatalf("distnode hipervisor: %+v", dn)
	}
	if devices[0].AttachTo != "" {
		t.Fatalf("el host cuelga del router, no del distnode: %q", devices[0].AttachTo)
	}
	for _, d := range devices[1:] {
		if d.AttachTo != hostID {
			t.Fatalf("CT %s attachTo: %q (esperaba host %s)", d.MAC, d.AttachTo, hostID)
		}
	}
}

func TestInferTopologyExclusiones(t *testing.T) {
	polled := polledWithFDB("flint2", "94:83:C4:00:00:01", map[string]string{
		"94:83:C4:00:00:02": "lan1", // bridge MAC de un AP (no es cliente)
		"F2:6D:19:A8:44:C2": "lan1", // cliente wifi del AP (otro routerId)
	})
	// El AP también aparece en polled con su propia brMac
	polled["living"] = &routerPolled{cfg: RouterConfig{ID: "living"}, brMac: macaddr.MustParse("94:83:C4:00:00:02"), fdb: map[macaddr.MAC]string{}}
	devices := []Device{
		dev("F2:6D:19:A8:44:C2", "living", "5 GHz"),
	}
	devices, dists := inferTopology(polled, devices)
	if len(dists) != 0 {
		t.Fatalf("no debería inferir nada del uplink: %+v", dists)
	}
	if devices[0].Port != "" || devices[0].AttachTo != "" {
		t.Fatalf("cliente wifi del AP tocado: port=%q attachTo=%q", devices[0].Port, devices[0].AttachTo)
	}
}

func TestInferTopologyWanIgnorado(t *testing.T) {
	polled := polledWithFDB("flint2", "94:83:C4:00:00:01", map[string]string{
		"A0:B1:C2:D3:E4:F5": "wan",
		"A0:B1:C2:D3:E4:F6": "wan",
	})
	devices, dists := inferTopology(polled, nil)
	if len(dists) != 0 || len(devices) != 0 {
		t.Fatalf("el puerto WAN no genera distribución: %+v %+v", dists, devices)
	}
}

// Regla de anclaje al gateway (2-Ago-2026): un puerto multi-MAC en un AP sin
// evidencia de hipervisor es casi seguro su uplink → no se crea nodo ni se
// anota puerto; esos clientes quedan "sin evidencia" (el front los ancla al
// gateway). El mismo patrón en el gateway SÍ crea nodo inferido.
func TestInferTopologyApMultiMacSinEvidencia(t *testing.T) {
	polled := map[string]*routerPolled{
		"flint2": {cfg: RouterConfig{ID: "flint2", IsGateway: true}, brMac: macaddr.MustParse("94:83:C4:00:00:01"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("78:2B:CB:AA:01:01"): "lan3",
			macaddr.MustParse("8C:EA:48:AA:02:02"): "lan3",
		}},
		"rt2": {cfg: RouterConfig{ID: "rt2"}, brMac: macaddr.MustParse("94:83:C4:00:00:02"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("3C:D9:2B:AA:03:03"): "lan2",
			macaddr.MustParse("50:EC:50:AA:04:04"): "lan2",
		}},
	}
	devices := []Device{
		dev("78:2B:CB:AA:01:01", "flint2", "cable"),
		dev("8C:EA:48:AA:02:02", "flint2", "cable"),
		dev("3C:D9:2B:AA:03:03", "rt2", "cable"),
		dev("50:EC:50:AA:04:04", "rt2", "cable"),
	}
	devices, dists := inferTopology(polled, devices)
	if len(dists) != 1 || dists[0].ID != "dist-flint2-lan3" || dists[0].Kind != "inferred" {
		t.Fatalf("solo el gateway genera nodo inferido: %+v", dists)
	}
	for _, d := range devices[2:] {
		if d.Port != "" || d.AttachTo != "" {
			t.Fatalf("cliente tras AP sin evidencia tocado: %s port=%q attachTo=%q", d.MAC, d.Port, d.AttachTo)
		}
	}
}

// Excepción a la regla: hipervisor claro tras un AP (MACs OUI hipervisor +
// exactamente un host) = servidor con VMs colgando de ese AP.
func TestInferTopologyApHipervisor(t *testing.T) {
	polled := map[string]*routerPolled{
		"flint2": {cfg: RouterConfig{ID: "flint2", IsGateway: true}, brMac: macaddr.MustParse("94:83:C4:00:00:01"), fdb: map[macaddr.MAC]string{}},
		"rt2": {cfg: RouterConfig{ID: "rt2"}, brMac: macaddr.MustParse("94:83:C4:00:00:02"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("3C:52:82:10:20:30"): "lan1", // host
			macaddr.MustParse("BC:24:11:00:20:10"): "lan1", // CT1
			macaddr.MustParse("BC:24:11:00:20:11"): "lan1", // CT2
		}},
	}
	devices := []Device{
		dev("3C:52:82:10:20:30", "rt2", "cable"),
		dev("BC:24:11:00:20:10", "rt2", "cable"),
		dev("BC:24:11:00:20:11", "rt2", "cable"),
	}
	devices, dists := inferTopology(polled, devices)
	if len(dists) != 1 || dists[0].Kind != "hypervisor" || dists[0].RouterID != "rt2" {
		t.Fatalf("hipervisor tras AP: %+v", dists)
	}
	hostID := devices[0].ID
	for _, d := range devices[1:] {
		if d.AttachTo != hostID {
			t.Fatalf("CT %s attachTo: %q (esperaba host)", d.MAC, d.AttachTo)
		}
	}
}

// Puerto con 1 MAC en un AP: evidencia clara de cable directo → Port (igual
// que en el gateway).
func TestInferTopologyApCableadoDirecto(t *testing.T) {
	polled := map[string]*routerPolled{
		"flint2": {cfg: RouterConfig{ID: "flint2", IsGateway: true}, brMac: macaddr.MustParse("94:83:C4:00:00:01"), fdb: map[macaddr.MAC]string{}},
		"rt2": {cfg: RouterConfig{ID: "rt2"}, brMac: macaddr.MustParse("94:83:C4:00:00:02"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("00:11:32:9C:51:B7"): "lan3",
		}},
	}
	devices := []Device{dev("00:11:32:9C:51:B7", "rt2", "cable")}
	devices, dists := inferTopology(polled, devices)
	if len(dists) != 0 {
		t.Fatalf("no debería haber distnodes: %+v", dists)
	}
	if devices[0].Port != "lan3" {
		t.Fatalf("port: %q", devices[0].Port)
	}
}

// --- LLDP (contrato C2): promoción a "managed" y Device.Lldp ---

// gs308eNeighbor: switch gestionado anunciándose en lan3 (fixture GS308E).
func gs308eNeighbor() []LldpNeighbor {
	return []LldpNeighbor{{
		Port: "lan3", Chassis: "GS308E", ChassisMac: macaddr.MustParse("28:C6:8E:1D:90:44"),
		Mgmt: "192.168.8.13", Caps: []string{"Bridge"}, PortDesc: "ge5",
	}}
}

// Puerto multi-MAC del gateway CON vecino LLDP cuya chassis-MAC está entre
// las aprendidas → nodo "managed" con Name/Ip/Mac/Lldp; los equipos cuelgan
// de él igual que del inferido. SPEC-CANON D1/D2: el switch existe A LA VEZ
// como Device (con Lldp, attachTo al router, port de uplink) y como nodo
// managed (con Mac = chassis-MAC), y NUNCA cuelga de su propio nodo.
func TestInferTopologySwitchManagedLldp(t *testing.T) {
	polled := map[string]*routerPolled{
		"flint2": {cfg: RouterConfig{ID: "flint2", IsGateway: true}, brMac: macaddr.MustParse("94:83:C4:00:00:01"),
			fdb: map[macaddr.MAC]string{
				macaddr.MustParse("28:C6:8E:1D:90:44"): "lan3", // el propio GS308E
				macaddr.MustParse("04:D4:C4:8B:30:A7"): "lan3", // PC tras el switch
				macaddr.MustParse("DC:A6:32:4F:77:02"): "lan3", // Raspberry tras el switch
			},
			lldp: gs308eNeighbor()},
	}
	devices := []Device{
		dev("28:C6:8E:1D:90:44", "flint2", "cable"),
		dev("04:D4:C4:8B:30:A7", "flint2", "cable"),
		dev("DC:A6:32:4F:77:02", "flint2", "cable"),
	}
	devices, dists := inferTopology(polled, devices)
	if len(dists) != 1 {
		t.Fatalf("distnodes: %+v", dists)
	}
	dn := dists[0]
	if dn.Kind != "managed" || dn.ID != "dist-flint2-lan3" || dn.MacCount != 3 {
		t.Fatalf("distnode managed: %+v", dn)
	}
	if dn.Name != "GS308E" || dn.Ip != "192.168.8.13" {
		t.Fatalf("name/ip: %+v", dn)
	}
	// D1: el nodo managed lleva la chassis-MAC del switch (la app la usa para
	// excluir su chip del mapa).
	if dn.Mac != macaddr.MustParse("28:C6:8E:1D:90:44") {
		t.Fatalf("mac del nodo managed: %q", dn.Mac)
	}
	if dn.Lldp == nil || dn.Lldp.Chassis != "GS308E" || dn.Lldp.Mgmt != "192.168.8.13" || dn.Lldp.Caps != "Bridge" || dn.Lldp.PortDesc != "ge5" {
		t.Fatalf("lldp del nodo: %+v", dn.Lldp)
	}
	// D2: los clientes tras el switch cuelgan del nodo managed…
	for _, d := range devices[1:] {
		if d.AttachTo != "dist-flint2-lan3" || d.Port != "lan3" {
			t.Fatalf("%s debería colgar del nodo managed: port=%q attachTo=%q", d.MAC, d.Port, d.AttachTo)
		}
	}
	// …pero el propio switch NO cuelga de su propio nodo: sigue existiendo
	// como Device identificado (Lldp), con su puerto de uplink y attachTo al
	// router (vacío = router por defecto).
	sw := devices[0]
	if sw.AttachTo != "" {
		t.Fatalf("el switch NO debe colgar de su propio nodo: attachTo=%q", sw.AttachTo)
	}
	if sw.Port != "lan3" {
		t.Fatalf("puerto de uplink del switch: %q", sw.Port)
	}
	if sw.Lldp == nil || sw.Lldp.Chassis != "GS308E" {
		t.Fatalf("Device.Lldp del switch: %+v", sw.Lldp)
	}
}

// El mismo puerto multi-MAC SIN datos LLDP (lldpd ausente: lldp nil) sigue
// fantasma: nodo "inferred" exactamente como antes.
func TestInferTopologyMultiMacSinLldpSigueFantasma(t *testing.T) {
	polled := map[string]*routerPolled{
		"flint2": {cfg: RouterConfig{ID: "flint2", IsGateway: true}, brMac: macaddr.MustParse("94:83:C4:00:00:01"),
			fdb: map[macaddr.MAC]string{
				macaddr.MustParse("78:2B:CB:AA:01:01"): "lan3",
				macaddr.MustParse("8C:EA:48:AA:02:02"): "lan3",
			}},
	}
	devices := []Device{
		dev("78:2B:CB:AA:01:01", "flint2", "cable"),
		dev("8C:EA:48:AA:02:02", "flint2", "cable"),
	}
	devices, dists := inferTopology(polled, devices)
	if len(dists) != 1 || dists[0].Kind != "inferred" || dists[0].Lldp != nil || dists[0].Ip != "" {
		t.Fatalf("sin LLDP sigue inferido: %+v", dists)
	}
	// Vecino LLDP cuya chassis-MAC NO está aprendida en ese puerto → tampoco
	// promociona (no es el equipo que multiplexa).
	polled["flint2"].lldp = []LldpNeighbor{{
		Port: "lan3", Chassis: "OtroEquipo", ChassisMac: macaddr.MustParse("00:00:00:00:00:99"),
	}}
	_, dists = inferTopology(polled, devices)
	if len(dists) != 1 || dists[0].Kind != "inferred" {
		t.Fatalf("chassis no aprendida sigue inferido: %+v", dists)
	}
	// Vecino en OTRO puerto → no promociona este
	polled["flint2"].lldp = []LldpNeighbor{{
		Port: "lan1", Chassis: "GS308E", ChassisMac: macaddr.MustParse("78:2B:CB:AA:01:01"),
	}}
	_, dists = inferTopology(polled, devices)
	if len(dists) != 1 || dists[0].Kind != "inferred" {
		t.Fatalf("vecino en otro puerto sigue inferido: %+v", dists)
	}
}

// Managed también aplica tras un AP (evidencia positiva, como el hipervisor):
// switch gestionado identificado colgando del AP, no del gateway.
func TestInferTopologyManagedTrasAP(t *testing.T) {
	polled := map[string]*routerPolled{
		"flint2": {cfg: RouterConfig{ID: "flint2", IsGateway: true}, brMac: macaddr.MustParse("94:83:C4:00:00:01"), fdb: map[macaddr.MAC]string{}},
		"living": {cfg: RouterConfig{ID: "living"}, brMac: macaddr.MustParse("94:83:C4:00:00:02"),
			fdb: map[macaddr.MAC]string{
				macaddr.MustParse("28:C6:8E:1D:90:44"): "lan3",
				macaddr.MustParse("04:D4:C4:8B:30:A7"): "lan3",
			},
			lldp: gs308eNeighbor()},
	}
	devices := []Device{
		dev("28:C6:8E:1D:90:44", "living", "cable"),
		dev("04:D4:C4:8B:30:A7", "living", "cable"),
	}
	devices, dists := inferTopology(polled, devices)
	if len(dists) != 1 || dists[0].Kind != "managed" || dists[0].RouterID != "living" || dists[0].Name != "GS308E" {
		t.Fatalf("managed tras AP: %+v", dists)
	}
	if devices[1].AttachTo != "dist-living-lan3" {
		t.Fatalf("cliente tras el switch: %q", devices[1].AttachTo)
	}
}

// Issue #252: switch gestionado que es un router de la config cuyo chassis-ID
// anunciado NO está entre las MACs aprendidas (lldpd anuncia la MAC de la 1ª
// interfaz, no la br-lan), pero su mgmt-IP coincide con su Host → el puerto
// multi-MAC se promueve a "managed" igualmente.
func TestInferTopologyManagedPorIdentidad(t *testing.T) {
	polled := map[string]*routerPolled{
		"flint2": {cfg: RouterConfig{ID: "flint2", IsGateway: true}, brMac: macaddr.MustParse("94:83:C4:00:00:01"),
			fdb: map[macaddr.MAC]string{
				macaddr.MustParse("04:D4:C4:8B:30:A7"): "lan3", // PC tras el switch
				macaddr.MustParse("DC:A6:32:4F:77:02"): "lan3", // Raspberry tras el switch
			}},
		"switch1": {cfg: RouterConfig{ID: "switch1", Name: "LGS352C", Host: "192.168.8.20", Type: "managed-switch", AgentOnly: true},
			brMac: macaddr.MustParse("94:83:C4:00:00:0A"), fdb: map[macaddr.MAC]string{}},
	}
	// El gateway recibe el anuncio del switch en lan3 con chassis-MAC que NO
	// está en su FDB, pero con mgmt-IP = Host del switch.
	polled["flint2"].lldp = []LldpNeighbor{{
		Port: "lan3", Chassis: "lgs352c", ChassisMac: macaddr.MustParse("AA:BB:CC:DD:EE:0A"),
		Mgmt: "192.168.8.20", Caps: []string{"Bridge"}, PortDesc: "lan3",
	}}
	devices := []Device{
		dev("04:D4:C4:8B:30:A7", "flint2", "cable"),
		dev("DC:A6:32:4F:77:02", "flint2", "cable"),
	}
	devices, dists := inferTopology(polled, devices)
	if len(dists) != 1 {
		t.Fatalf("distnodes: %+v", dists)
	}
	dn := dists[0]
	if dn.Kind != "managed" || dn.ID != "dist-flint2-lan3" || dn.Name != "lgs352c" || dn.Ip != "192.168.8.20" {
		t.Fatalf("managed por identidad: %+v", dn)
	}
	for _, d := range devices {
		if d.AttachTo != "dist-flint2-lan3" {
			t.Fatalf("%s debería colgar del nodo managed: %q", d.MAC, d.AttachTo)
		}
	}
	// Sin coincidencia de identidad → vuelve a "inferred" (no se afirma nada).
	polled["flint2"].lldp[0].Mgmt = "192.168.8.99"
	polled["flint2"].lldp[0].Chassis = "otro-equipo"
	_, dists = inferTopology(polled, devices)
	if len(dists) != 1 || dists[0].Kind != "inferred" {
		t.Fatalf("sin identidad debería seguir inferred: %+v", dists)
	}
}

// Vecino LLDP cuya chassis-MAC es un Device conocido en puerto de UNA sola
// MAC (cableado directo): no hay nodo, pero el Device queda identificado.
func TestInferTopologyLldpIdentificaDeviceDirecto(t *testing.T) {
	polled := map[string]*routerPolled{
		"flint2": {cfg: RouterConfig{ID: "flint2", IsGateway: true}, brMac: macaddr.MustParse("94:83:C4:00:00:01"),
			fdb:  map[macaddr.MAC]string{macaddr.MustParse("28:C6:8E:1D:90:44"): "lan3"},
			lldp: gs308eNeighbor()},
	}
	devices := []Device{dev("28:C6:8E:1D:90:44", "flint2", "cable")}
	devices, dists := inferTopology(polled, devices)
	if len(dists) != 0 {
		t.Fatalf("cableado directo no genera nodo: %+v", dists)
	}
	if devices[0].Lldp == nil || devices[0].Lldp.Chassis != "GS308E" || devices[0].Lldp.Mgmt != "192.168.8.13" {
		t.Fatalf("Device.Lldp: %+v", devices[0].Lldp)
	}
}

// Issue #258: las etiquetas de puertos de LuCI (config switchvlan
// 'port_labels' en /etc/config/luci) se usan como nombre preferente del
// puerto en el view-model: Device.PortLabel y DistributionNode.PortLabel.
func TestInferTopologyPortLabelLuCI(t *testing.T) {
	luci := &probe.LuCILabels{
		PortLabels: map[string]string{"lan1": "Router/Fritzbox", "lan3": "Servidor"},
		VlanLabels: map[string]string{"1": "LAN"},
	}
	polled := map[string]*routerPolled{
		"flint2": {cfg: RouterConfig{ID: "flint2", IsGateway: true}, brMac: macaddr.MustParse("94:83:C4:00:00:01"),
			fdb:  map[macaddr.MAC]string{macaddr.MustParse("28:C6:8E:1D:90:44"): "lan1", macaddr.MustParse("04:D4:C4:8B:30:A7"): "lan3", macaddr.MustParse("DC:A6:32:4F:77:02"): "lan3"},
			luci: luci},
	}
	devices := []Device{
		dev("28:C6:8E:1D:90:44", "flint2", "cable"),
		dev("04:D4:C4:8B:30:A7", "flint2", "cable"),
		dev("DC:A6:32:4F:77:02", "flint2", "cable"),
	}
	devices, dists := inferTopology(polled, devices)
	if devices[0].Port != "lan1" || devices[0].PortLabel != "Router/Fritzbox" {
		t.Fatalf("Device.PortLabel lan1: %+v", devices[0])
	}
	if len(dists) != 1 || dists[0].Kind != "inferred" {
		t.Fatalf("distnodes: %+v", dists)
	}
	if dists[0].Port != "lan3" || dists[0].PortLabel != "Servidor" {
		t.Fatalf("DistributionNode.PortLabel: %+v", dists[0])
	}
	// Sin etiquetas → PortLabel vacío (omitempty).
	noLuci := map[string]*routerPolled{
		"flint2": {cfg: RouterConfig{ID: "flint2", IsGateway: true}, brMac: macaddr.MustParse("94:83:C4:00:00:01"),
			fdb: map[macaddr.MAC]string{macaddr.MustParse("28:C6:8E:1D:90:44"): "lan1"}},
	}
	devices = []Device{dev("28:C6:8E:1D:90:44", "flint2", "cable")}
	devices, _ = inferTopology(noLuci, devices)
	if devices[0].Port != "lan1" || devices[0].PortLabel != "" {
		t.Fatalf("sin etiquetas PortLabel vacío: %+v", devices[0])
	}
}

// El primer salto lo mide el propio router: un nodo colgado de una boca
// suya hereda la velocidad negociada en ella, en vez del "1 Gbps" que la
// tabla de enlaces escribía por defecto.
func TestFillNodeSpeedsFromTheRouterPort(t *testing.T) {
	polled := map[string]*routerPolled{
		"gateway": {
			cfg: RouterConfig{ID: "gateway"},
			ports: []EthPort{
				{ID: "lan2", Up: true, Speed: "1 Gbps"},
				{ID: "lan3", Up: true, Speed: "2.5 Gbps"},
				{ID: "lan4", Up: false, Speed: ""},
			},
		},
	}
	dists := []DistributionNode{
		{ID: "a", RouterID: "gateway", Port: "lan2"},
		{ID: "b", RouterID: "gateway", Port: "lan3"},
		// Boca caída: nadie ha medido nada, y "—" es la respuesta honesta.
		{ID: "c", RouterID: "gateway", Port: "lan4"},
		// Cuelga de otro nodo, no del router: su velocidad la pone quien
		// conozca esa boca (el sello del controlador), no el router.
		{ID: "d", RouterID: "gateway", Port: "lan5", Parent: "a"},
		// Una velocidad ya puesta no se toca.
		{ID: "e", RouterID: "gateway", Port: "lan2", SpeedMbps: 100},
		// Router desconocido.
		{ID: "f", RouterID: "fantasma", Port: "lan2"},
	}
	fillNodeSpeeds(polled, dists)

	for i, want := range []int{1000, 2500, 0, 0, 100, 0} {
		if dists[i].SpeedMbps != want {
			t.Errorf("dists[%d] %s: speed=%d (want %d)", i, dists[i].ID, dists[i].SpeedMbps, want)
		}
	}
}

// Cuando en una boca aparecen la MAC canónica universal de un host y su alias
// local enlazado junto a una VM, el nodo inferido debe clasificarse siempre
// como hipervisor sin depender del orden del mapa FDB.
func TestInferTopologyCanonicalMacBeatsAlias(t *testing.T) {
	hostMAC := macaddr.MustParse("10:00:00:00:00:12")
	aliasMAC := macaddr.MustParse("02:00:00:00:00:12")
	vmMAC := macaddr.MustParse("BC:24:11:00:00:21")
	polled := map[string]*routerPolled{
		"gw": {
			cfg:   RouterConfig{ID: "gw", IsGateway: true},
			brMac: fgMacGW,
			fdb: map[macaddr.MAC]string{
				hostMAC:  "lan2",
				aliasMAC: "lan2",
				vmMAC:    "lan2",
			},
		},
	}
	baseDevices := []Device{
		{ID: "host", Name: "host", MAC: hostMAC, AliasMacs: []macaddr.MAC{aliasMAC}, RouterID: "gw", Band: "cable", Online: true},
		{ID: "vm1", Name: "vm1", MAC: vmMAC, RouterID: "gw", Band: "cable", Online: true},
	}

	const runs = 100
	kinds := map[string]int{}
	for range runs {
		devices := append([]Device(nil), baseDevices...)
		_, dists := inferTopologyWithGraph(polled, devices, &fleetGraph{gatewayID: "gw"})
		if len(dists) != 1 {
			t.Fatalf("esperaba 1 nodo de distribución, obtuve %+v", dists)
		}
		kinds[dists[0].Kind]++
	}
	if kinds["hypervisor"] != runs {
		t.Errorf("clasificación del nodo en %d ejecuciones = %v, esperaba hypervisor en todas", runs, kinds)
	}
}

// Un único cliente cableado con MAC canónica y alias enlazado en una boca de
// acceso de un switch gestionado no debe inferir un switch hoja.
func TestInferTopologyLeafSwitchDedupsAlias(t *testing.T) {
	cliMAC := macaddr.MustParse("10:00:00:00:00:20")
	aliasMAC := macaddr.MustParse("02:00:00:00:00:20")
	polled := map[string]*routerPolled{
		"gw": {
			cfg:   RouterConfig{ID: "gw", IsGateway: true},
			brMac: fgMacGW,
			fdb:   map[macaddr.MAC]string{fgMacBase: "lan2"},
		},
		"sw": {
			cfg:   RouterConfig{ID: "sw", Type: "managed-switch"},
			brMac: fgMacBase,
			fdb: map[macaddr.MAC]string{
				fgMacGW:  "Port 1",
				cliMAC:   "Port 5",
				aliasMAC: "Port 5",
			},
		},
	}
	devices := []Device{
		{ID: "cli1", MAC: cliMAC, AliasMacs: []macaddr.MAC{aliasMAC}, RouterID: "gw", Band: "cable", Online: true},
	}
	_, dists := inferTopologyWithGraph(polled, devices, &fleetGraph{gatewayID: "gw"})
	for _, dn := range dists {
		if dn.RouterID == "sw" && dn.Port == "Port 5" {
			t.Errorf("un solo cliente con alias no debería inferir un switch hoja, obtuve %+v", dn)
		}
	}
}

// Cuando el gateway y un switch agent-only aprenden un cliente por su alias
// enlazado en vez de por su MAC canónica, el nodo inferido del gateway debe
// seguir reconociendo y nombrando al switch.
func TestInferTopologyAgentOnlySwitchMatchesAlias(t *testing.T) {
	canonMAC := macaddr.MustParse("10:00:00:00:00:30")
	aliasMAC := macaddr.MustParse("02:00:00:00:00:30")
	otherMAC := macaddr.MustParse("10:00:00:00:00:31")
	polled := map[string]*routerPolled{
		"gw": {
			cfg:   RouterConfig{ID: "gw", Name: "Gateway", IsGateway: true},
			brMac: fgMacGW,
			fdb: map[macaddr.MAC]string{
				aliasMAC: "lan3",
				otherMAC: "lan3",
			},
		},
		"sw": {
			cfg:   RouterConfig{ID: "sw", Name: "RackSwitch", Host: "192.0.2.50", AgentOnly: true},
			brMac: fgMacBase,
			fdb: map[macaddr.MAC]string{
				aliasMAC: "lan1",
				otherMAC: "lan2",
			},
		},
	}
	devices := []Device{
		{ID: "d1", MAC: canonMAC, AliasMacs: []macaddr.MAC{aliasMAC}, RouterID: "gw", Band: "cable", Online: true},
		{ID: "d2", MAC: otherMAC, RouterID: "gw", Band: "cable", Online: true},
	}
	_, dists := inferTopologyWithGraph(polled, devices, &fleetGraph{gatewayID: "gw"})
	if len(dists) != 1 {
		t.Fatalf("esperaba 1 nodo inferido en gw/lan3, obtuve %+v", dists)
	}
	if dists[0].Name != "RackSwitch" || dists[0].Ip != "192.0.2.50" {
		t.Errorf("nodo inferido = {Name:%q Ip:%q}, esperaba RackSwitch / 192.0.2.50", dists[0].Name, dists[0].Ip)
	}
}

// filterPortClients debe conservar una sola entrada bajo la MAC canónica cuando
// la boca aprende tanto la canónica como un alias enlazado, sin depender del
// orden de entrada.
func TestFilterPortClientsDedupsAliasDeterministic(t *testing.T) {
	canonMAC := macaddr.MustParse("10:00:00:00:00:40")
	aliasMAC := macaddr.MustParse("02:00:00:00:00:40")
	devices := []Device{
		{ID: "d1", MAC: canonMAC, AliasMacs: []macaddr.MAC{aliasMAC}, RouterID: "gw", Band: "cable", Online: true},
	}
	byMAC := map[macaddr.MAC]int{
		canonMAC: 0,
		aliasMAC: 0,
	}
	accept := func(d Device) bool { return d.RouterID == "gw" }

	tests := []struct {
		name     string
		portMACs []macaddr.MAC
	}{
		{name: "canónica antes que alias", portMACs: []macaddr.MAC{canonMAC, aliasMAC}},
		{name: "alias antes que canónica", portMACs: []macaddr.MAC{aliasMAC, canonMAC}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := filterPortClients(tt.portMACs, byMAC, devices, nil, false, accept)
			if len(got) != 1 || got[0] != canonMAC {
				t.Fatalf("filterPortClients = %v, esperaba [%s]", got, canonMAC)
			}
		})
	}
}
