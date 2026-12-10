package adapters

import "testing"

// #2348: el puerto de uplink de un switch de flota aprende toda la LAN que
// hay al otro lado. Tratarlo como nodo de distribucion pintaba un
// "switch or bridge" fantasma y ademas colgaba de el los equipos de la otra
// unidad (hipervisores incluidos). Un switch de flota se comporta como un AP:
// puerto multi-MAC no genera nodo propio.
func TestInferTopologySwitchUplinkNoGeneraNodoInferido(t *testing.T) {
	gwMac := "94:83:C4:00:00:01"
	swUpMac := "78:55:36:00:00:02"
	swDownMac := "06:00:11:00:00:03"
	polled := map[string]*routerPolled{
		"gw": {cfg: RouterConfig{ID: "gw", IsGateway: true}, brMac: gwMac, fdb: map[string]string{swUpMac: "lan2"}},
		// switch de arriba: sus hipervisores van por lan7
		"sw-up": {cfg: RouterConfig{ID: "sw-up", Type: "managed-switch"}, brMac: swUpMac, fdb: map[string]string{
			"BC:24:11:00:00:11": "lan7",
			"C8:FF:BF:00:00:12": "lan7",
			"BC:24:11:00:00:13": "lan7",
		}},
		// switch de abajo: su puerto 7 es el cable hacia sw-up (uplink) y
		// aprende alli los equipos remotos
		"sw-down": {cfg: RouterConfig{ID: "sw-down", Type: "managed-switch"}, brMac: swDownMac, fdb: map[string]string{
			"BC:24:11:00:00:11": "7",
			"BC:24:11:00:00:13": "7",
			"C8:FF:BF:00:00:12": "7",
		}},
	}
	devices := []Device{
		dev("BC:24:11:00:00:11", "sw-up", "cable"),
		dev("C8:FF:BF:00:00:12", "sw-up", "cable"),
		dev("BC:24:11:00:00:13", "sw-up", "cable"),
	}
	devices, dists := inferTopology(polled, devices)
	for _, dn := range dists {
		if dn.RouterID == "sw-down" {
			t.Fatalf("el uplink del switch genero un nodo fantasma: %+v", dn)
		}
	}
	for _, d := range devices {
		if d.MAC == "BC:24:11:00:00:11" || d.MAC == "BC:24:11:00:00:13" {
			continue // CT de un hipervisor: cuelgan de su host
		}
		if d.AttachTo != "" {
			t.Fatalf("%s quedo colgado de %q, quiero sin attach", d.MAC, d.AttachTo)
		}
	}
}

// La excepcion de hipervisor detras de un switch se mantiene: OUI de
// hipervisor + exactamente un host del mismo router sigue siendo evidencia.
func TestInferTopologyHipervisorTrasSwitchSeMantiene(t *testing.T) {
	gwMac := "94:83:C4:00:00:01"
	swMac := "78:55:36:00:00:02"
	hostMac := "C8:FF:BF:00:00:12"
	polled := map[string]*routerPolled{
		"gw": {cfg: RouterConfig{ID: "gw", IsGateway: true}, brMac: gwMac, fdb: map[string]string{swMac: "lan2"}},
		"sw": {cfg: RouterConfig{ID: "sw", Type: "managed-switch"}, brMac: swMac, fdb: map[string]string{
			hostMac:             "lan5",
			"BC:24:11:00:00:21": "lan5",
			"BC:24:11:00:00:22": "lan5",
		}},
	}
	devices := []Device{
		dev(hostMac, "sw", "cable"),
		dev("BC:24:11:00:00:21", "sw", "cable"),
		dev("BC:24:11:00:00:22", "sw", "cable"),
	}
	devices, dists := inferTopology(polled, devices)
	var hyp *DistributionNode
	for i := range dists {
		if dists[i].Kind == "hypervisor" && dists[i].RouterID == "sw" {
			hyp = &dists[i]
		}
	}
	if hyp == nil {
		t.Fatalf("se perdio el hipervisor tras el switch: %+v", dists)
	}
	if hyp.HostDeviceID == "" {
		t.Fatalf("hipervisor sin host: %+v", *hyp)
	}
}

// leafSwitchClients no reclama equipos que ya estan atribuidos a otra unidad
// de flota: esos estan al otro lado del puerto.
func TestLeafSwitchClientsExcluyeOtraUnidad(t *testing.T) {
	devices := []Device{
		{MAC: "AA:00:00:00:00:01", RouterID: "gw", Band: "cable"},
		{MAC: "AA:00:00:00:00:02", RouterID: "swA", Band: "cable"},
		{MAC: "AA:00:00:00:00:03", RouterID: "swB", Band: "cable"},
	}
	byMAC := map[string]int{}
	for i, d := range devices {
		byMAC[d.MAC] = i
	}
	got := leafSwitchClients(
		[]string{"AA:00:00:00:00:01", "AA:00:00:00:00:02", "AA:00:00:00:00:03"},
		byMAC, devices, map[string]bool{}, "swB", "gw",
	)
	if len(got) != 2 || got[0] != "AA:00:00:00:00:01" || got[1] != "AA:00:00:00:00:03" {
		t.Fatalf("kept = %v, quiero gw + propia unidad", got)
	}
}
