package adapters

import (
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
)

// #2348: el puerto de uplink de un switch de flota aprende toda la LAN que
// hay al otro lado. Tratarlo como nodo de distribucion pintaba un
// "switch or bridge" fantasma y ademas colgaba de el los equipos de la otra
// unidad (hipervisores incluidos). Un switch de flota se comporta como un AP:
// puerto multi-MAC no genera nodo propio.
func TestInferTopologySwitchUplinkNoGeneraNodoInferido(t *testing.T) {
	gwMac := macaddr.MustParse("94:83:C4:00:00:01")
	swUpMac := macaddr.MustParse("78:55:36:00:00:02")
	swDownMac := macaddr.MustParse("06:00:11:00:00:03")
	polled := map[string]*routerPolled{
		"gw": {cfg: RouterConfig{ID: "gw", IsGateway: true}, brMac: gwMac, fdb: map[macaddr.MAC]string{swUpMac: "lan2"}},
		// switch de arriba: sus hipervisores van por lan7
		"sw-up": {cfg: RouterConfig{ID: "sw-up", Type: "managed-switch"}, brMac: swUpMac, fdb: map[macaddr.MAC]string{
			macaddr.MustParse("BC:24:11:00:00:11"): "lan7",
			macaddr.MustParse("C8:FF:BF:00:00:12"): "lan7",
			macaddr.MustParse("BC:24:11:00:00:13"): "lan7",
		}},
		// switch de abajo: su puerto 7 es el cable hacia sw-up (uplink) y
		// aprende alli los equipos remotos
		"sw-down": {cfg: RouterConfig{ID: "sw-down", Type: "managed-switch"}, brMac: swDownMac, fdb: map[macaddr.MAC]string{
			macaddr.MustParse("BC:24:11:00:00:11"): "7",
			macaddr.MustParse("BC:24:11:00:00:13"): "7",
			macaddr.MustParse("C8:FF:BF:00:00:12"): "7",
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
		if d.MAC == macaddr.MustParse("BC:24:11:00:00:11") || d.MAC == macaddr.MustParse("BC:24:11:00:00:13") {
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
	gwMac := macaddr.MustParse("94:83:C4:00:00:01")
	swMac := macaddr.MustParse("78:55:36:00:00:02")
	hostMac := macaddr.MustParse("C8:FF:BF:00:00:12")
	polled := map[string]*routerPolled{
		"gw": {cfg: RouterConfig{ID: "gw", IsGateway: true}, brMac: gwMac, fdb: map[macaddr.MAC]string{swMac: "lan2"}},
		"sw": {cfg: RouterConfig{ID: "sw", Type: "managed-switch"}, brMac: swMac, fdb: map[macaddr.MAC]string{
			hostMac:                                "lan5",
			macaddr.MustParse("BC:24:11:00:00:21"): "lan5",
			macaddr.MustParse("BC:24:11:00:00:22"): "lan5",
		}},
	}
	devices := []Device{
		dev(hostMac.String(), "sw", "cable"),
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
		{MAC: macaddr.MustParse("AA:00:00:00:00:01"), RouterID: "gw", Band: "cable"},
		{MAC: macaddr.MustParse("AA:00:00:00:00:02"), RouterID: "swA", Band: "cable"},
		{MAC: macaddr.MustParse("AA:00:00:00:00:03"), RouterID: "swB", Band: "cable"},
	}
	byMAC := map[macaddr.MAC]int{}
	for i, d := range devices {
		byMAC[d.MAC] = i
	}
	got := leafSwitchClients(
		[]macaddr.MAC{devices[0].MAC, devices[1].MAC, devices[2].MAC},
		byMAC, devices, map[macaddr.MAC]bool{}, "swB", "gw",
	)
	if len(got) != 2 || got[0] != devices[0].MAC || got[1] != devices[2].MAC {
		t.Fatalf("kept = %v, quiero gw + propia unidad", got)
	}
}

// #2348 (segunda parte): un switch no reclama clientes en su puerto uplink.
// El puerto aprende equipos atribuidos a otra unidad, asi que es un enlace
// entre switches, no una rama: reclamarlos colgaba del switch equivocado
// equipos que estaban detras de la otra unidad.
func TestClaimSwitchFdbClientsNoReclamaEnUplink(t *testing.T) {
	gwMac := macaddr.MustParse("64:64:4A:00:00:01")
	upMac := macaddr.MustParse("78:D8:00:00:00:02")
	downMac := macaddr.MustParse("06:00:11:00:00:03")
	polled := map[string]*routerPolled{
		"gw": {cfg: RouterConfig{ID: "gw", IsGateway: true}, brMac: gwMac, fdb: map[macaddr.MAC]string{}},
		"sw-up": {cfg: RouterConfig{ID: "sw-up", Type: "managed-switch"}, brMac: upMac, fdb: map[macaddr.MAC]string{
			macaddr.MustParse("AA:00:00:00:00:11"): "lan5",
		}},
		// el uplink del switch de abajo aprende la MAC del gateway y la de un
		// equipo ya atribuido a sw-up (esta al otro lado)
		"sw-down": {cfg: RouterConfig{ID: "sw-down", Type: "managed-switch"}, brMac: downMac, fdb: map[macaddr.MAC]string{
			gwMac:                                  "1",
			macaddr.MustParse("AA:00:00:00:00:11"): "7",
			macaddr.MustParse("E8:FF:1E:00:00:22"): "7",
		}},
	}
	devices := []Device{
		{MAC: macaddr.MustParse("AA:00:00:00:00:11"), ID: "d-aa11", RouterID: "sw-up", Band: "cable"},
		{MAC: macaddr.MustParse("E8:FF:1E:00:00:22"), ID: "d-e822", RouterID: "gw", Band: "cable"},
	}
	claimSwitchFdbClients(polled, devices, nil, "gw", nil, nil, nil)
	if devices[1].AttachTo != "" {
		t.Fatalf("el switch reclamo un equipo del uplink: attach=%q", devices[1].AttachTo)
	}
}

// El host de un hipervisor es hardware fisico: una MAC local (invitado de
// Proxmox) no vale como host.
func TestIsUniversalMAC(t *testing.T) {
	for raw, want := range map[string]bool{
		"E8:FF:1E:DD:C7:ED": true,
		"C8:FF:BF:0C:60:12": true,
		"CA:BE:4B:FA:B0:46": false,
		"BC:24:11:27:5C:1D": true, // OUI de Proxmox, universal
		"02:78:F4:02:8A:94": false,
	} {
		if got := isUniversalMAC(macaddr.MustParse(raw)); got != want {
			t.Fatalf("isUniversalMAC(%s)=%v, quiero %v", raw, got, want)
		}
	}
	if isUniversalMAC(macaddr.MAC{}) {
		t.Fatal("una MAC vacia no es universal")
	}
}

// #2348 (tercera parte): el host de un hipervisor se ve desde el gateway por
// el que arranca el camino comun, pero sus invitados solo pueden estar donde
// esta el host. Con >=2 invitados en el mismo router/puerto, el host se mueve
// alli: el arbol Proxmox se pinta en su switch real.
func TestApplyPVEInfraHostSigueASusInvitados(t *testing.T) {
	inv := &pveInventory{
		ctByMAC: map[macaddr.MAC]pveVM{
			macaddr.MustParse("BC:24:11:27:5C:1D"): {Name: "pbs", Node: "citadel-02", Type: "lxc", Instance: "default"},
			macaddr.MustParse("CA:BE:4B:FA:B0:46"): {Name: "ngxpm", Node: "citadel-02", Type: "lxc", Instance: "default"},
			macaddr.MustParse("BC:24:11:A4:9E:BB"): {Name: "webs", Node: "citadel-02", Type: "lxc", Instance: "default"},
		},
		nodes: map[string]pveNode{"default|citadel-02": {Instance: "default", Node: "citadel-02"}},
	}
	devices := []Device{
		{ID: "e8-ff-1e-dd-c7-ed", MAC: macaddr.MustParse("E8:FF:1E:DD:C7:ED"), Name: "citadel-02", RouterID: "gateway", Port: "lan4", Band: "cable"},
		{ID: "bc-24-11-27-5c-1d", MAC: macaddr.MustParse("BC:24:11:27:5C:1D"), Name: "pbs", RouterID: "switch16", Port: "lan8", Band: "cable"},
		{ID: "ca-be-4b-fa-b0-46", MAC: macaddr.MustParse("CA:BE:4B:FA:B0:46"), Name: "ngxpm", RouterID: "switch16", Port: "lan8", Band: "cable"},
		{ID: "bc-24-11-a4-9e-bb", MAC: macaddr.MustParse("BC:24:11:A4:9E:BB"), Name: "webs", RouterID: "gateway", Port: "lan4", Band: "cable"},
	}
	applyPVEInfra(devices, nil, inv)
	if devices[0].RouterID != "switch16" || devices[0].Port != "lan8" {
		t.Fatalf("host = %s/%s, quiero switch16/lan8 (donde estan sus invitados)",
			devices[0].RouterID, devices[0].Port)
	}
	if devices[0].AttachTo != "" {
		t.Fatalf("host conserva attach %q", devices[0].AttachTo)
	}
}
