package adapters

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/config"
)

// buildTopoSemanticsWithEvidence fusiona la evidencia de uplinks como
// buildOverview antes de construir la semántica.
func buildTopoSemanticsWithEvidence(routers []Router, devices []Device, dists []DistributionNode, fdb, lldp, override map[string]topoParent) *TopoSemantics {
	gwID := ""
	if len(routers) > 0 {
		gwID = routers[0].ID
		for _, r := range routers {
			if r.RoleBadge == "Principal" {
				gwID = r.ID
				break
			}
		}
	}
	uplinks, src := mergeUplinks(gwID, fdb, lldp, override)
	return BuildTopoSemantics(routers, devices, WireGuardStats{}, dists, "", uplinks, src)
}

// Golden test de la topología semántica (SPEC-65 D65-3): para el canon demo,
// los links/rings/hiddenPeers del builder Go deben coincidir con lo que
// produce hoy buildTopologyModel de app/src/components/topology/model.ts
// (revisado a mano contra model.ts @ audit/v2-main):
//   - wan + 3 uplinks (living/estudio con puerto LLDP del gateway; patio wifi)
//   - 2 enlaces dist (switch inferido del gateway y GS308E managed del Salón)
//   - cableados directos: nas/mac-mini/hue-hub anclados al GATEWAY (mac-mini y
//     hue-hub son de Estudio pero no tienen evidencia: ni attachTo ni puerto
//     FDB → regla de anclaje al gateway), ps5 al Salón, pve (host hipervisor)
//   - 8 clientes tras el switch inferido + 3 tras el GS308E + 10 CTs del pve
//   - 2 túneles WG (los 2 peers activos)
//   - El GS308E (switch-netgear) NO genera chips/enlaces: su MAC es la
//     chassis-MAC del distnode managed (D1)
//   - Anillos: cableados primero, luego 5GHz, luego 2.4GHz (orden dataset)
//   - hiddenPeers ausente: todos los anillos bajo el límite de chips visibles
//     de la app (gateway 13, AP 20)
func TestTopoSemanticsGoldenCanon(t *testing.T) {
	sem := BuildTopoSemantics(canonRouters(), canonAllDevices(), canonWireguard(), canonDistributionNodes(), "", nil, nil)

	wantLinks := []TopoLink{
		{From: "internet", To: "flint2", Kind: "wan"},
		{From: "flint2", To: "living", Kind: "uplink", Port: "lan1"},
		{From: "flint2", To: "estudio", Kind: "uplink", Port: "lan2"},
		{From: "flint2", To: "patio", Kind: "uplink"},
		// #2472: la unidad del segundo sitio. Hoy cuelga del gateway como una
		// más porque el layout sigue siendo de una sola raíz (#2438); lo que
		// la distingue es que su enlace es el túnel, no un cable.
		{From: "flint2", To: "familia", Kind: "uplink"},
		{From: "flint2", To: "dist-flint2-lan3", Kind: "dist", Port: "lan3"},
		{From: "living", To: "dist-living-lan3", Kind: "dist", Port: "lan3"},
		{From: "flint2", To: "nas-synology", Kind: "wired", Port: "lan4"},
		{From: "flint2", To: "mac-mini", Kind: "wired"},
		{From: "flint2", To: "hue-hub", Kind: "wired"},
		{From: "living", To: "ps5", Kind: "wired", Port: "lan1"},
		{From: "flint2", To: "pve", Kind: "wired", Port: "lan5"},
		{From: "dist-flint2-lan3", To: "pc-sobremesa", Kind: "wired"},
		{From: "dist-flint2-lan3", To: "raspberry-pi", Kind: "wired"},
		{From: "dist-flint2-lan3", To: "tv-salon-cable", Kind: "wired"},
		{From: "dist-flint2-lan3", To: "impresora-hp", Kind: "wired"},
		{From: "dist-flint2-lan3", To: "xbox-one", Kind: "wired"},
		{From: "dist-flint2-lan3", To: "receptor-av", Kind: "wired"},
		{From: "dist-flint2-lan3", To: "deco-orange", Kind: "wired"},
		{From: "dist-flint2-lan3", To: "pc-invitado", Kind: "wired"},
		{From: "dist-living-lan3", To: "xbox-series-s", Kind: "wired"},
		{From: "dist-living-lan3", To: "apple-tv-4k", Kind: "wired"},
		{From: "dist-living-lan3", To: "receptor-denon", Kind: "wired"},
		{From: "pve", To: "ct-pihole", Kind: "wired"},
		{From: "pve", To: "ct-home-assistant", Kind: "wired"},
		{From: "pve", To: "ct-nextcloud", Kind: "wired"},
		{From: "pve", To: "ct-jellyfin", Kind: "wired"},
		{From: "pve", To: "ct-immich", Kind: "wired"},
		{From: "pve", To: "ct-gitea", Kind: "wired"},
		{From: "pve", To: "ct-uptime-kuma", Kind: "wired"},
		{From: "pve", To: "ct-adguard-sync", Kind: "wired"},
		{From: "pve", To: "ct-postgres", Kind: "wired"},
		{From: "pve", To: "ct-redis", Kind: "wired"},
		{From: "peer-pixel-8-pro", To: "internet", Kind: "wg"},
		{From: "peer-macbook-air", To: "internet", Kind: "wg"},
	}
	if !reflect.DeepEqual(sem.Links, wantLinks) {
		t.Fatalf("links:\n got: %+v\nwant: %+v", sem.Links, wantLinks)
	}

	wantRings := map[string][]string{
		"flint2": {"nas-synology", "mac-mini", "hue-hub", "pve",
			"pixel-8-pro", "iphone-ana", "macbook-pro", "pixel-7",
			"timbre-nest", "enchufe-lavadora"},
		"living": {"ps5",
			"imac-salon", "tv-samsung", "galaxy-tab-s9", "chromecast", "homepod-mini",
			"galaxy-s23", "nintendo-switch", "portatil-invitado",
			"bombilla-1", "bombilla-2", "bombilla-3", "bombilla-4", "bombilla-5",
			"bombilla-6", "echo-dot"},
		"estudio": {"macbook-air", "ipad-pro", "iphone-trabajo",
			"nest-mini", "enchufe-ventilador", "sonos-one"},
		"patio": {"robot-aspirador", "camara-porche", "camara-jardin",
			"sensor-riego", "enchufe-calefactor"},
		// #2472: los clientes del segundo sitio cuelgan de SU unidad, no del
		// gateway de casa. Es lo que hace que una caída del túnel se lea como
		// "se queda sin red la casa de la familia" y no como cuatro cajas sueltas.
		"familia": {"fire-tv-familia", "ipad-mini-familia", "echo-dot-familia"},
	}
	if !reflect.DeepEqual(sem.Rings, wantRings) {
		t.Fatalf("rings:\n got: %+v\nwant: %+v", sem.Rings, wantRings)
	}

	// Todos los anillos bajo el límite de chips visibles → sin "+N".
	if len(sem.HiddenPeers) != 0 {
		t.Fatalf("hiddenPeers debería estar vacío en el canon: %+v", sem.HiddenPeers)
	}
}

// HiddenPeers: superado el límite de chips visibles del anillo (gateway 60,
// AP 40), el exceso se reporta como "+N" por router.
func TestTopoSemanticsHiddenPeers(t *testing.T) {
	routers := []Router{
		{ID: "gw", RoleBadge: "Principal"},
		{ID: "ap", RoleBadge: "AP"},
	}
	devices := make([]Device, 0, 62+42)
	for i := 0; i < 62; i++ {
		devices = append(devices, Device{
			ID: fmt.Sprintf("gw-%02d", i), MAC: macaddr.MustParse(fmt.Sprintf("00:00:00:00:01:%02d", i)),
			RouterID: "gw", Band: "5 GHz", Online: true,
		})
	}
	for i := 0; i < 42; i++ {
		devices = append(devices, Device{
			ID: fmt.Sprintf("ap-%02d", i), MAC: macaddr.MustParse(fmt.Sprintf("00:00:00:00:02:%02d", i)),
			RouterID: "ap", Band: "2.4 GHz", Online: true,
		})
	}
	sem := BuildTopoSemantics(routers, devices, WireGuardStats{}, nil, "", nil, nil)
	want := map[string]int{"gw": 2, "ap": 2} // 62-60 y 42-40
	if !reflect.DeepEqual(sem.HiddenPeers, want) {
		t.Fatalf("hiddenPeers: got %+v want %+v", sem.HiddenPeers, want)
	}
	if got := len(sem.Rings["gw"]); got != 62 {
		t.Fatalf("el anillo conserva TODOS los clientes (visibles+ocultos): %d", got)
	}
}

// El overview demo lleva topology y vm SIEMPRE (SPEC-65 D65-3/D65-4).
func TestDemoOverviewIncluyeTopologyYVM(t *testing.T) {
	d := NewDemo()
	ov, err := d.GetOverview(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if ov.VM != ViewModelVersion {
		t.Fatalf("overview.vm=%d, ViewModelVersion=%d", ov.VM, ViewModelVersion)
	}
	if ov.Topology == nil {
		t.Fatal("overview.Topology ausente en demo")
	}
	// Mismo resultado que el builder puro sobre el canon.
	want := BuildTopoSemantics(canonRouters(), canonAllDevices(), canonWireguard(), canonDistributionNodes(), "", nil, nil)
	if !reflect.DeepEqual(ov.Topology, want) {
		t.Fatalf("overview.Topology != builder canon:\n got: %+v\nwant: %+v", ov.Topology, want)
	}
}

// Sin routers: semántica vacía pero no nil (la app cae a su cálculo propio).
func TestTopoSemanticsSinRouters(t *testing.T) {
	sem := BuildTopoSemantics(nil, nil, WireGuardStats{}, nil, "", nil, nil)
	if sem == nil || sem.Links == nil || sem.Rings == nil {
		t.Fatalf("semántica vacía debe tener links/rings no-nil: %+v", sem)
	}
	if len(sem.Links) != 0 || len(sem.Rings) != 0 {
		t.Fatalf("sin routers no hay links ni anillos: %+v", sem)
	}
}

// TestTopoSemanticsDeviceHubBajoDistnode: un device-hub (host con CTs
// anidados por override, issue #142) que cuelga de un distnode inferred NO
// debe duplicar su cable: lo genera solo el bucle de hijos de distnodes.
func TestTopoSemanticsDeviceHubBajoDistnode(t *testing.T) {
	devices := []Device{
		{RouterID: "gateway", Band: "cable", Port: "lan1", ID: "host", MAC: macaddr.MustParse("c8:ff:bf:08:6f:ba"), AttachTo: "dist-gateway-lan1", Online: true, Infra: "hypervisor"},
		{RouterID: "gateway", Band: "cable", Port: "lan1", ID: "ct1", MAC: macaddr.MustParse("bc:24:11:00:00:01"), AttachTo: "host", Online: true, Infra: "ct"},
		{RouterID: "gateway", Band: "cable", Port: "lan1", ID: "ct2", MAC: macaddr.MustParse("bc:24:11:00:00:02"), AttachTo: "host", Online: true, Infra: "ct"},
	}
	routers := []Router{{ID: "gateway", Name: "gateway", RoleBadge: "Principal", Status: "online"}}
	dists := []DistributionNode{{ID: "dist-gateway-lan1", Kind: "inferred", RouterID: "gateway", Port: "lan1"}}
	sem := BuildTopoSemantics(routers, devices, WireGuardStats{}, dists, "", nil, nil)

	var toHost []TopoLink
	for _, l := range sem.Links {
		if l.To == "host" {
			toHost = append(toHost, l)
		}
	}
	// Un solo cable host→su hub (dist-gateway-lan1), no duplicado.
	if len(toHost) != 1 {
		t.Fatalf("cable del device-hub duplicado (%d): %+v", len(toHost), toHost)
	}
	if toHost[0].From != "dist-gateway-lan1" {
		t.Errorf("host debe colgar de su distnode: %+v", toHost[0])
	}
	// Los CTs cuelgan del host exactamente una vez cada uno.
	ctLinks := map[string]int{}
	for _, l := range sem.Links {
		if l.From == "host" {
			ctLinks[l.To]++
		}
	}
	for _, ct := range []string{"ct1", "ct2"} {
		if ctLinks[ct] != 1 {
			t.Errorf("CT %s debe colgar del host una vez, got %d", ct, ctLinks[ct])
		}
	}
}

// #1042: el dispositivo cuya IP coincide con la puerta de enlace WAN es el
// módem/ONT aguas arriba: va bajo el nodo Internet (sem.WanPeer), queda
// fuera de los anillos y no genera enlace de cliente LAN.
func TestTopoSemanticsWanPeer(t *testing.T) {
	routers := []Router{
		{ID: "gw", Name: "gateway", RoleBadge: "Principal"},
	}
	devices := []Device{
		{ID: "modem", MAC: macaddr.MustParse("AA:BB:CC:00:00:01"), RouterID: "gw", Band: "cable", Online: true, IP: "100.64.0.1"},
		{ID: "nas", MAC: macaddr.MustParse("AA:BB:CC:00:00:02"), RouterID: "gw", Band: "cable", Online: true, IP: "192.168.1.10"},
	}
	sem := BuildTopoSemantics(routers, devices, WireGuardStats{}, nil, "100.64.0.1", nil, nil)
	if sem.WanPeer != "modem" {
		t.Fatalf("WanPeer = %q, want modem", sem.WanPeer)
	}
	for _, id := range sem.Rings["gw"] {
		if id == "modem" {
			t.Fatal("el wan peer no debe estar en el anillo del gateway")
		}
	}
	found := false
	for _, l := range sem.Links {
		if l.Kind == "wan-peer" && l.From == "internet" && l.To == "modem" {
			found = true
		}
		if l.Kind == "wired" && l.To == "modem" {
			t.Fatal("el wan peer no debe tener enlace de cliente cableado")
		}
	}
	if !found {
		t.Fatal("falta el enlace internet→modem (wan-peer)")
	}
	// Sin gateway WAN no hay wan peer aunque haya dispositivos.
	sem2 := BuildTopoSemantics(routers, devices, WireGuardStats{}, nil, "", nil, nil)
	if sem2.WanPeer != "" {
		t.Fatalf("WanPeer sin gateway WAN = %q, want vacío", sem2.WanPeer)
	}
}

// #2440: el módem de la flota (roleBadge "modem") es la salida a Internet:
// sus dos saltos WAN (internet→módem→gateway) sustituyen al salto directo y
// no genera uplink ni anillo de AP.
func TestTopoSemanticsFleetModem(t *testing.T) {
	routers := []Router{
		{ID: "gw", Name: "gateway", RoleBadge: "Principal", MAC: macaddr.MustParse("AA:BB:CC:00:00:01")},
		{ID: "modem", Name: "cpe", RoleBadge: "modem", MAC: macaddr.MustParse("AA:BB:CC:00:00:02")},
		{ID: "ap1", Name: "ap1", RoleBadge: "AP", MAC: macaddr.MustParse("AA:BB:CC:00:00:03")},
	}
	sem := BuildTopoSemantics(routers, nil, WireGuardStats{}, nil, "", nil, nil)

	wanInternetModem, wanModemGw := false, false
	for _, l := range sem.Links {
		if l.Kind == "wan" && l.From == "internet" && l.To == "modem" {
			wanInternetModem = true
		}
		if l.Kind == "wan" && l.From == "modem" && l.To == "gw" {
			wanModemGw = true
		}
		if l.Kind == "uplink" && l.To == "modem" {
			t.Fatal("el módem no debe generar uplink de AP")
		}
	}
	if !wanInternetModem || !wanModemGw {
		t.Fatalf("faltan los saltos WAN del módem: links=%+v", sem.Links)
	}
	if _, ok := sem.Rings["modem"]; ok {
		t.Fatal("el módem no debe tener anillo de clientes")
	}
	// El AP sigue colgando del gateway con su uplink.
	found := false
	for _, l := range sem.Links {
		if l.Kind == "uplink" && l.To == "ap1" {
			found = true
		}
	}
	if !found {
		t.Fatal("el AP debe conservar su uplink")
	}
}

// Sin módem de flota el salto WAN directo no cambia (no-regresión).
func TestTopoSemanticsNoModemKeepsDirectWan(t *testing.T) {
	routers := []Router{
		{ID: "gw", Name: "gateway", RoleBadge: "Principal"},
		{ID: "ap1", Name: "ap1", RoleBadge: "AP"},
	}
	sem := BuildTopoSemantics(routers, nil, WireGuardStats{}, nil, "", nil, nil)
	wan := false
	for _, l := range sem.Links {
		if l.Kind == "wan" && l.From == "internet" && l.To == "gw" {
			wan = true
		}
	}
	if !wan {
		t.Fatalf("sin módem debe quedar el salto directo internet→gateway: links=%+v", sem.Links)
	}
}

// A wired client with no FDB port keeps its real (non-gateway) attribution:
// a Docker container behind the NAS reports Band=cable with an empty Port
// (its veth lands in the port denylist), but RouterID already resolved it to
// the NAS. hubOf must honor that RouterID instead of force-anchoring it to
// the gateway, so it lands in the NAS ring and matches the unit's client
// count. Mirrors the model.ts hubOf guard.
func TestTopoSemanticsWiredNoPortHonorsNonGatewayRouter(t *testing.T) {
	routers := []Router{
		{ID: "gw", Name: "gateway", RoleBadge: "Principal", MAC: macaddr.MustParse("AA:BB:CC:00:00:01")},
		{ID: "nas", Name: "nas", RoleBadge: "SW", MAC: macaddr.MustParse("AA:BB:CC:00:00:02")},
	}
	devices := []Device{
		// The NAS itself, seen on a gateway port (so it is a real switch node).
		{ID: "dev-nas", MAC: macaddr.MustParse("AA:BB:CC:00:00:02"), RouterID: "gw", Band: "cable", Online: true, Port: "3"},
		// Docker container behind the NAS: cable, no port, attributed to nas.
		{ID: "docker", MAC: macaddr.MustParse("02:42:AC:11:00:03"), RouterID: "nas", Band: "cable", Online: true},
	}
	sem := BuildTopoSemantics(routers, devices, WireGuardStats{}, nil, "", nil, nil)

	for _, id := range sem.Rings["gw"] {
		if id == "docker" {
			t.Fatal("the container must not be anchored to the gateway ring")
		}
	}
	found := false
	for _, id := range sem.Rings["nas"] {
		if id == "docker" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the container must be in the NAS ring: rings=%+v", sem.Rings)
	}
}

// #1047: la MAC de una unidad de flota aprendida en el FDB de otro miembro
// ancla su uplink al padre real (ap1 cuelga de sw1, no del gateway), aunque
// no haya LLDP. La unidad deja de duplicarse como chip de cliente.
func TestTopoSemanticsFdbUplinkParent(t *testing.T) {
	routers := []Router{
		{ID: "gw", Name: "gateway", RoleBadge: "Principal", MAC: macaddr.MustParse("AA:BB:CC:00:00:01")},
		{ID: "sw1", Name: "sw1", MAC: macaddr.MustParse("AA:BB:CC:00:00:02")},
		{ID: "ap1", Name: "ap1", MAC: macaddr.MustParse("AA:BB:CC:00:00:03")},
	}
	devices := []Device{
		// sw1 visto en el puerto 1 del gateway; ap1 en el puerto 5 de sw1.
		{ID: "dev-sw1", MAC: macaddr.MustParse("AA:BB:CC:00:00:02"), RouterID: "gw", Band: "cable", Online: true, Port: "1"},
		{ID: "dev-ap1", MAC: macaddr.MustParse("AA:BB:CC:00:00:03"), RouterID: "sw1", Band: "cable", Online: true, Port: "5"},
		{ID: "nas", MAC: macaddr.MustParse("AA:BB:CC:00:00:09"), RouterID: "gw", Band: "cable", Online: true, Port: "2"},
	}
	sem := BuildTopoSemantics(routers, devices, WireGuardStats{}, nil, "", nil, nil)
	links := map[string]TopoLink{}
	for _, l := range sem.Links {
		if l.Kind == "uplink" {
			links[l.To] = l
		}
	}
	if got := links["sw1"]; got.From != "gw" || got.Port != "1" || got.Evidence != "device" {
		t.Fatalf("uplink sw1: %+v, want from gw puerto 1 evidencia device", got)
	}
	if got := links["ap1"]; got.From != "sw1" || got.Port != "5" || got.Evidence != "device" {
		t.Fatalf("uplink ap1: %+v, want from sw1 puerto 5 evidencia device", got)
	}
	// Las unidades de flota no duplican como chips de cliente.
	for _, ring := range sem.Rings {
		for _, id := range ring {
			if id == "dev-sw1" || id == "dev-ap1" {
				t.Fatalf("unidad de flota en anillo: %s", id)
			}
		}
	}
}

// #1051: el anclaje FDB no debe depender de que las unidades de flota
// aparezcan como devices: la evidencia directa del poller basta.
func TestTopoSemanticsFdbEvidenceSinDevices(t *testing.T) {
	routers := []Router{
		{ID: "gw", Name: "gateway", RoleBadge: "Principal", MAC: macaddr.MustParse("AA:BB:CC:00:00:01")},
		{ID: "sw1", Name: "sw1", MAC: macaddr.MustParse("AA:BB:CC:00:00:02")},
		{ID: "ap1", Name: "ap1", MAC: macaddr.MustParse("AA:BB:CC:00:00:03")},
	}
	devices := []Device{
		{ID: "nas", MAC: macaddr.MustParse("AA:BB:CC:00:00:09"), RouterID: "gw", Band: "cable", Online: true, Port: "2"},
	}
	ev := map[string]topoParent{
		"sw1": {parent: "gw", port: "1"},
		"ap1": {parent: "sw1", port: "5"},
	}
	sem := buildTopoSemanticsWithEvidence(routers, devices, nil, ev, nil, nil)
	links := map[string]TopoLink{}
	for _, l := range sem.Links {
		if l.Kind == "uplink" {
			links[l.To] = l
		}
	}
	if got := links["ap1"]; got.From != "sw1" || got.Port != "5" || got.Evidence != "fdb" {
		t.Fatalf("uplink ap1: %+v, want from sw1 puerto 5 evidencia fdb", got)
	}
	if got := links["sw1"]; got.From != "gw" || got.Port != "1" || got.Evidence != "fdb" {
		t.Fatalf("uplink sw1: %+v, want from gw puerto 1 evidencia fdb", got)
	}
}

// #1051: la evidencia de device (attachTo/atribución) manda sobre la FDB
// directa cuando ambas existen.
func TestTopoSemanticsDeviceEvidenceManda(t *testing.T) {
	routers := []Router{
		{ID: "gw", Name: "gateway", RoleBadge: "Principal", MAC: macaddr.MustParse("AA:BB:CC:00:00:01")},
		{ID: "ap1", Name: "ap1", MAC: macaddr.MustParse("AA:BB:CC:00:00:03")},
	}
	devices := []Device{
		{ID: "dev-ap1", MAC: macaddr.MustParse("AA:BB:CC:00:00:03"), RouterID: "gw", Band: "cable", Online: true, Port: "4"},
	}
	ev := map[string]topoParent{"ap1": {parent: "swX", port: "9"}}
	sem := buildTopoSemanticsWithEvidence(routers, devices, nil, ev, nil, nil)
	for _, l := range sem.Links {
		if l.Kind == "uplink" && l.To == "ap1" {
			if l.From != "gw" || l.Port != "4" || l.Evidence != "device" {
				t.Fatalf("la evidencia de device debe mandar: %+v", l)
			}
			return
		}
	}
	t.Fatal("falta el uplink de ap1")
}

// #1051: fleetFdbEvidence deriva el padre del FDB crudo de cada poller.
func TestFleetFdbEvidence(t *testing.T) {
	polled := map[string]*routerPolled{
		"gw":  {brMac: macaddr.MustParse("aa:bb:cc:00:00:01"), fdb: map[macaddr.MAC]string{macaddr.MustParse("AA:BB:CC:00:00:02"): "1"}},
		"sw1": {brMac: macaddr.MustParse("AA:BB:CC:00:00:02"), fdb: map[macaddr.MAC]string{macaddr.MustParse("AA:BB:CC:00:00:03"): "5"}},
		"ap1": {brMac: macaddr.MustParse("AA:BB:CC:00:00:03"), fdb: map[macaddr.MAC]string{}},
	}
	ev := fleetFdbEvidence(polled, "gw", nil, nil)
	if got := ev["sw1"]; got.parent != "gw" || got.port != "1" {
		t.Fatalf("sw1: %+v, want gw/1", got)
	}
	if got := ev["ap1"]; got.parent != "sw1" || got.port != "5" {
		t.Fatalf("ap1: %+v, want sw1/5", got)
	}
	if _, ok := ev["gw"]; ok {
		t.Fatal("gw no debe tener padre (cuelga de internet)")
	}
}

// Cadena gw -> core -> mid -> edge con el NAS colgado de core. La MAC bridge
// del gateway NO aparece en ningún FDB downstream (gateway con bond/macvlan:
// la MAC del cable no es la que el bridge detectado reporta), así que el root
// port de #1373 queda vacío y sin otra fuente la relajación por profundidad
// cuelga el NAS de edge: edge lo aprende EN su propio uplink (tránsito plano
// hacia core), no aguas abajo. El root derivado de la MAC del padre electo sí
// lo detecta y descarta el candidato.
func TestFleetFdbEvidenceGatewayMacInvisibleRootByParent(t *testing.T) {
	var (
		macGW   = macaddr.MustParse("AA:BB:CC:00:00:01")
		macCore = macaddr.MustParse("AA:BB:CC:00:00:02")
		macMid  = macaddr.MustParse("AA:BB:CC:00:00:03")
		macEdge = macaddr.MustParse("AA:BB:CC:00:00:04")
		macNAS  = macaddr.MustParse("AA:BB:CC:00:00:05")
	)
	polled := map[string]*routerPolled{
		"gw": {brMac: macGW, fdb: map[macaddr.MAC]string{
			macCore: "lan1", macMid: "lan1", macEdge: "lan1", macNAS: "lan1",
		}},
		"core": {brMac: macCore, fdb: map[macaddr.MAC]string{
			macMid: "xg2", macEdge: "xg2", macNAS: "xg4", // sin macGW: invisible
		}},
		"mid": {brMac: macMid, fdb: map[macaddr.MAC]string{
			macCore: "sfp1", macEdge: "sfp2", macNAS: "sfp1", // NAS por su uplink
		}},
		"edge": {brMac: macEdge, fdb: map[macaddr.MAC]string{
			// Su uplink Te7 ve TODO el núcleo (tránsito plano), incluido el
			// propio core: eso es lo que hace derivable el root.
			macCore: "Te7", macMid: "Te7", macNAS: "Te7",
		}},
		"nas": {brMac: macNAS, fdb: map[macaddr.MAC]string{macCore: "wan"}},
	}
	ev := fleetFdbEvidence(polled, "gw", nil, nil)
	if got := ev["mid"]; got.parent != "core" || got.port != "xg2" || got.childPort != "sfp1" {
		t.Fatalf("mid: %+v, want core/xg2 con childPort sfp1", got)
	}
	if got := ev["edge"]; got.parent != "mid" || got.port != "sfp2" || got.childPort != "Te7" {
		t.Fatalf("edge: %+v, want mid/sfp2 con childPort Te7", got)
	}
	got := ev["nas"]
	if got.parent != "core" || got.port != "xg4" {
		t.Fatalf("nas: %+v, want core/xg4 (edge lo aprende en su propio root port Te7)", got)
	}
}

// #1186: el caso real del switch gestionado: el switch aprende la MAC del gw
// (su uplink, puerto 7) y la de los routers colgados de él; el router aprende
// la MAC del switch. El padre del router es el switch (NO el gateway, que es
// el artefacto de estrella plana) y el cable lleva ambos puertos.
func TestFleetFdbEvidenceBothPorts(t *testing.T) {
	polled := map[string]*routerPolled{
		"gw": {brMac: macaddr.MustParse("AA:BB:CC:00:00:01"), fdb: map[macaddr.MAC]string{macaddr.MustParse("AA:BB:CC:00:00:02"): "1"}},
		"sw": {brMac: macaddr.MustParse("AA:BB:CC:00:00:02"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("AA:BB:CC:00:00:01"): "7", // uplink hacia el gw
			macaddr.MustParse("AA:BB:CC:00:00:03"): "3", // rt colgado del puerto 3
		}},
		"rt": {brMac: macaddr.MustParse("AA:BB:CC:00:00:03"), fdb: map[macaddr.MAC]string{macaddr.MustParse("AA:BB:CC:00:00:02"): "1"}},
	}
	ev := fleetFdbEvidence(polled, "gw", nil, nil)
	sw := ev["sw"]
	if sw.parent != "gw" || sw.port != "1" || sw.childPort != "7" {
		t.Fatalf("sw: %+v, want gw/1 con childPort 7", sw)
	}
	rt := ev["rt"]
	if rt.parent != "sw" || rt.port != "3" || rt.childPort != "1" {
		t.Fatalf("rt: %+v, want sw/3 con childPort 1", rt)
	}
}

// #1373: matriz FDB real de una flota con switch gestionado (12-Oct-2026):
// la relajación por profundidad dejaba el uplink del switch en un AP
// (rt3/rt4 se inflan la profundidad mutuamente en L2 plana y pisan la
// candidata provisional del gateway). La FDB propia del switch lo desmiente:
// los APs viven AGUAS ABAJO de su root port (lan7, donde aprende la MAC del
// gateway). Un candidato aprendido fuera del root port no puede ser padre.
func TestFleetFdbEvidenceRootPortDescartaDownstream(t *testing.T) {
	polled := map[string]*routerPolled{
		"gateway": {brMac: macaddr.MustParse("94:83:C4:BA:BF:AA"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("8C:DE:F9:33:71:58"): "lan4", // rt2
			macaddr.MustParse("9C:9D:7E:1B:EA:B2"): "lan1", // rt3
			macaddr.MustParse("9C:9D:7E:54:EF:B8"): "lan1", // rt4
			macaddr.MustParse("78:D8:00:32:31:49"): "lan1", // switch16
		}},
		"redmi-ax6": {brMac: macaddr.MustParse("8C:DE:F9:33:71:58"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("94:83:C4:BA:BF:AA"): "wan",
			macaddr.MustParse("9C:9D:7E:1B:EA:B2"): "wan",
			macaddr.MustParse("9C:9D:7E:54:EF:B8"): "wan",
		}},
		"redmi-ax6-2": {brMac: macaddr.MustParse("9C:9D:7E:1B:EA:B2"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("94:83:C4:BA:BF:AA"): "lan1",
			macaddr.MustParse("8C:DE:F9:33:71:58"): "lan1",
			macaddr.MustParse("9C:9D:7E:54:EF:B8"): "lan1",
			macaddr.MustParse("78:D8:00:32:31:49"): "lan1",
		}},
		"redmi-ax6-3": {brMac: macaddr.MustParse("9C:9D:7E:54:EF:B8"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("94:83:C4:BA:BF:AA"): "lan1",
			macaddr.MustParse("8C:DE:F9:33:71:58"): "lan1",
			macaddr.MustParse("9C:9D:7E:1B:EA:B2"): "lan1",
			macaddr.MustParse("78:D8:00:32:31:49"): "lan1",
		}},
		"switch16": {brMac: macaddr.MustParse("78:D8:00:32:31:49"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("94:83:C4:BA:BF:AA"): "lan7", // gateway: root port real
			macaddr.MustParse("8C:DE:F9:33:71:58"): "lan7", // rt2 también cuelga del gateway
			macaddr.MustParse("9C:9D:7E:1B:EA:B2"): "lan3", // rt3: puerto de cobre 3
			macaddr.MustParse("9C:9D:7E:54:EF:B8"): "lan6", // rt4: puerto de cobre 6
		}},
	}
	ev := fleetFdbEvidence(polled, "gateway", nil, nil)
	sw := ev["switch16"]
	if sw.parent != "gateway" || sw.port != "lan1" || sw.childPort != "lan7" {
		t.Fatalf("switch16: %+v, want gateway/lan1 con childPort lan7", sw)
	}
	// Sin regresión en los APs: rt2 sigue colgando del gateway y, como
	// bonus, la FDB sola ya cuelga rt3/rt4 del switch (antes los dejaba en
	// cadena rt2->rt3->rt4): el switch los aprende fuera de su root port.
	if rt2 := ev["redmi-ax6"]; rt2.parent != "gateway" || rt2.port != "lan4" {
		t.Fatalf("rt2: %+v, want gateway/lan4", rt2)
	}
	if rt3 := ev["redmi-ax6-2"]; rt3.parent != "switch16" || rt3.port != "lan3" || rt3.childPort != "lan1" {
		t.Fatalf("rt3: %+v, want switch16/lan3 con childPort lan1", rt3)
	}
	if rt4 := ev["redmi-ax6-3"]; rt4.parent != "switch16" || rt4.port != "lan6" || rt4.childPort != "lan1" {
		t.Fatalf("rt4: %+v, want switch16/lan6 con childPort lan1", rt4)
	}
}

// #1373: no-regresión sobre el árbol documentado del contribuidor de #1279
// (gw -> sw1 -> {ap1, sw2 -> ap2}), con sus dos artefactos: estrella plana
// (el gateway aprende todas las MACs en lan1) y tránsito FDB (ap2 visible en
// la tabla de sw1 por el puerto hacia sw2). La guarda del root port NO debe
// cambiar la resolución: cada padre aprende a su hijo en puerto de bajada.
func TestFleetFdbEvidenceArbolContribuidor(t *testing.T) {
	polled := map[string]*routerPolled{
		"gw": {brMac: macaddr.MustParse("AA:00:00:00:00:01"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("AA:00:00:00:00:02"): "lan1", // sw1
			macaddr.MustParse("AA:00:00:00:00:03"): "lan1", // ap1
			macaddr.MustParse("AA:00:00:00:00:04"): "lan1", // sw2
			macaddr.MustParse("AA:00:00:00:00:05"): "lan1", // ap2 (estrella plana)
		}},
		"sw1": {brMac: macaddr.MustParse("AA:00:00:00:00:02"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("AA:00:00:00:00:01"): "1", // root port hacia el gw
			macaddr.MustParse("AA:00:00:00:00:03"): "3", // ap1
			macaddr.MustParse("AA:00:00:00:00:04"): "4", // sw2
			macaddr.MustParse("AA:00:00:00:00:05"): "4", // ap2 (tránsito FDB)
		}},
		"ap1": {brMac: macaddr.MustParse("AA:00:00:00:00:03"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("AA:00:00:00:00:01"): "1",
			macaddr.MustParse("AA:00:00:00:00:02"): "1", // sw1 por su uplink
		}},
		"sw2": {brMac: macaddr.MustParse("AA:00:00:00:00:04"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("AA:00:00:00:00:01"): "8", // root port hacia sw1
			macaddr.MustParse("AA:00:00:00:00:02"): "8", // sw1 por su uplink
			macaddr.MustParse("AA:00:00:00:00:05"): "7", // ap2
		}},
		"ap2": {brMac: macaddr.MustParse("AA:00:00:00:00:05"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("AA:00:00:00:00:01"): "1",
			macaddr.MustParse("AA:00:00:00:00:02"): "1",
			macaddr.MustParse("AA:00:00:00:00:04"): "1", // sw2 por su uplink
		}},
	}
	ev := fleetFdbEvidence(polled, "gw", nil, nil)
	if sw1 := ev["sw1"]; sw1.parent != "gw" || sw1.port != "lan1" || sw1.childPort != "1" {
		t.Fatalf("sw1: %+v, want gw/lan1 childPort 1", sw1)
	}
	if ap1 := ev["ap1"]; ap1.parent != "sw1" || ap1.port != "3" || ap1.childPort != "1" {
		t.Fatalf("ap1: %+v, want sw1/3 childPort 1", ap1)
	}
	if sw2 := ev["sw2"]; sw2.parent != "sw1" || sw2.port != "4" || sw2.childPort != "8" {
		t.Fatalf("sw2: %+v, want sw1/4 childPort 8", sw2)
	}
	if ap2 := ev["ap2"]; ap2.parent != "sw2" || ap2.port != "7" || ap2.childPort != "1" {
		t.Fatalf("ap2: %+v, want sw2/7 childPort 1", ap2)
	}
}

// Unidad sin bridge MAC utilizable (estilo Synology: bridgeDetect cae en
// docker0 y no corre lldpd): su MAC REGISTRADA (routers.mac) es la que el
// switch aprende en la boca donde está enchufada, y esa es la evidencia FDB
// que la ancla. Sin el mapa de MACs registradas su único anclaje posible era
// un override manual.
func TestFleetFdbEvidenceRegisteredMac(t *testing.T) {
	polled := map[string]*routerPolled{
		"gw": {brMac: macaddr.MustParse("AA:BB:CC:00:00:01"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("AA:BB:CC:00:00:02"): "br-lan", // switch por uplink
			macaddr.MustParse("A0:36:9F:7E:38:BC"): "br-lan", // NAS en tránsito (estrella plana)
		}},
		"sw1": {brMac: macaddr.MustParse("AA:BB:CC:00:00:02"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("AA:BB:CC:00:00:01"): "1",   // root port hacia gw
			macaddr.MustParse("A0:36:9F:7E:38:BC"): "xg4", // NIC del NAS, boca local
		}},
		// NAS: su bridge es docker0 (MAC que nadie aprende en la LAN).
		"nas": {brMac: macaddr.MustParse("02:42:AC:11:00:03"), fdb: map[macaddr.MAC]string{}},
	}
	registered := map[string]macaddr.MAC{
		"gw":  macaddr.MustParse("AA:BB:CC:00:00:01"),
		"sw1": macaddr.MustParse("AA:BB:CC:00:00:02"),
		"nas": macaddr.MustParse("A0:36:9F:7E:38:BC"),
	}
	ev := fleetFdbEvidence(polled, "gw", registered, nil)
	got := ev["nas"]
	if got.parent != "sw1" || got.port != "xg4" {
		t.Fatalf("nas: %+v, want sw1/xg4 por MAC registrada", got)
	}
	// La guarda de root port sigue viva: sw1 no puede colgar del NAS.
	if _, ok := ev["sw1"]; ok && ev["sw1"].parent == "nas" {
		t.Fatalf("sw1: %+v, el root port no puede colgar del NAS", ev["sw1"])
	}

	// Caso de flota real: el switch core cuya MAC de chasis NADIE aprende
	// (su uplink se sabe por LLDP, no por FDB) no tiene profundidad propia;
	// sin semilla el NAS caería al padre provisional del gateway.
	polled2 := map[string]*routerPolled{
		"gw": {brMac: macaddr.MustParse("AA:BB:CC:00:00:01"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("A0:36:9F:7E:38:BC"): "eth1", // NAS en tránsito por el uplink
		}},
		"core": {brMac: macaddr.MustParse("AA:BB:CC:00:00:07"), fdb: map[macaddr.MAC]string{
			macaddr.MustParse("AA:BB:CC:00:00:01"): "xg7", // root port hacia gw
			macaddr.MustParse("A0:36:9F:7E:38:BC"): "xg4", // NIC del NAS
		}},
		"nas": {brMac: macaddr.MustParse("02:42:AC:11:00:03"), fdb: map[macaddr.MAC]string{}},
	}
	registered2 := map[string]macaddr.MAC{
		"nas":  macaddr.MustParse("A0:36:9F:7E:38:BC"),
		"core": macaddr.MustParse("AA:BB:CC:00:00:07"),
		"gw":   macaddr.MustParse("AA:BB:CC:00:00:01"),
	}
	// Sin semilla: el core no tiene candidato padre y su profundidad nunca
	// se conoce → el NAS se queda con el padre provisional (estrella plana).
	if got := fleetFdbEvidence(polled2, "gw", registered2, nil)["nas"]; got.parent != "gw" {
		t.Fatalf("nas sin semilla: %+v, want el padre provisional gw", got)
	}
	// Con la semilla LLDP (core cuelga del gw, profundidad 1): el NAS ancla
	// en la boca local del core.
	seed := map[string]int{"gw": 0, "core": 1}
	if got := fleetFdbEvidence(polled2, "gw", registered2, seed)["nas"]; got.parent != "core" || got.port != "xg4" {
		t.Fatalf("nas con semilla: %+v, want core/xg4", got)
	}
}

// #1060: el uplink sale del distnode (círculo inferido/gestionado) cuando el
// puerto de la evidencia coincide con su (router, puerto): gateway -> círculo
// -> AP, sin saltarse el switch intermedio.
func TestTopoSemanticsUplinkViaDistNode(t *testing.T) {
	routers := []Router{
		{ID: "gw", Name: "gateway", RoleBadge: "Principal", MAC: macaddr.MustParse("AA:BB:CC:00:00:01")},
		{ID: "ap1", Name: "ap1", MAC: macaddr.MustParse("AA:BB:CC:00:00:03")},
	}
	devices := []Device{
		{ID: "nas", MAC: macaddr.MustParse("AA:BB:CC:00:00:09"), RouterID: "gw", Band: "cable", Online: true, Port: "2"},
	}
	dists := []DistributionNode{
		{ID: "dist-gw-lan1", RouterID: "gw", Kind: "inferred", Port: "lan1"},
	}
	ev := map[string]topoParent{"ap1": {parent: "gw", port: "lan1"}}
	sem := buildTopoSemanticsWithEvidence(routers, devices, dists, ev, nil, nil)
	found := false
	for _, l := range sem.Links {
		if l.Kind == "uplink" && l.To == "ap1" {
			found = true
			if l.From != "dist-gw-lan1" {
				t.Fatalf("uplink ap1: from = %q, want dist-gw-lan1 (%+v)", l.From, l)
			}
		}
	}
	if !found {
		t.Fatal("falta el uplink de ap1")
	}
}

// #1279: fleetLldpEvidence resuelve el uplink por LLDP con la regla del
// puerto raíz: el padre es el vecino que vive en el puerto local donde la
// unidad aprende la MAC bridge del gateway. Topología árbol real del
// contribuidor: gw -> sw1 -> {ap1, sw2 -> ap2}; sw2 ve a ap2 y a sw1 por
// LLDP, pero su root port es el 8 (hacia sw1), no el 7.
func TestFleetLldpEvidenceRootPort(t *testing.T) {
	polled := map[string]*routerPolled{
		"gw": {brMac: macaddr.MustParse("AA:BB:CC:00:00:01"), cfg: RouterConfig{ID: "gw", Name: "gateway"}},
		"sw1": {brMac: macaddr.MustParse("AA:BB:CC:00:00:02"), cfg: RouterConfig{ID: "sw1", Name: "sw1", Type: "managed-switch"},
			fdb: map[macaddr.MAC]string{macaddr.MustParse("AA:BB:CC:00:00:01"): "two-gigabitEthernet 1/0/20"},
			lldp: []LldpNeighbor{
				{Port: "two-gigabitEthernet 1/0/20", Chassis: "gateway"},
				{Port: "two-gigabitEthernet 1/0/21", Chassis: "ap1"},
				{Port: "two-gigabitEthernet 1/0/22", Chassis: "sw2"},
			}},
		"sw2": {brMac: macaddr.MustParse("AA:BB:CC:00:00:04"), cfg: RouterConfig{ID: "sw2", Name: "sw2", Type: "managed-switch"},
			fdb: map[macaddr.MAC]string{macaddr.MustParse("AA:BB:CC:00:00:01"): "ten-gigabitEthernet 1/0/8"},
			lldp: []LldpNeighbor{
				{Port: "two-gigabitEthernet 1/0/7", Chassis: "ap2"},
				{Port: "ten-gigabitEthernet 1/0/8", Chassis: "sw1"},
			}},
		"ap2": {brMac: macaddr.MustParse("AA:BB:CC:00:00:05"), cfg: RouterConfig{ID: "ap2", Name: "ap2"},
			lldp: []LldpNeighbor{{Port: "eth0", Chassis: "sw2", PortDesc: "two-gigabitEthernet 1/0/7"}}},
	}
	ev := fleetLldpEvidence(polled, "gw")
	if got := ev["sw1"]; got.parent != "gw" {
		t.Fatalf("sw1: %+v, want gw (root port 20)", got)
	}
	// #1471: la evidencia guarda la boca del hijo (su puerto local hacia el
	// padre), que es de donde se lee la velocidad negociada del enlace.
	if got := ev["sw1"]; got.childPort != "two-gigabitEthernet 1/0/20" {
		t.Fatalf("sw1: %+v, want childPort two-gigabitEthernet 1/0/20", got)
	}
	// sw2: root port 8 -> sw1; el puerto (lado padre) se rellena desde la
	// vista LLDP de sw1, que ve a sw2 en su 1/0/22.
	if got := ev["sw2"]; got.parent != "sw1" || got.port != "two-gigabitEthernet 1/0/22" {
		t.Fatalf("sw2: %+v, want sw1/two-gigabitEthernet 1/0/22", got)
	}
	if got := ev["sw2"]; got.childPort != "ten-gigabitEthernet 1/0/8" {
		t.Fatalf("sw2: %+v, want childPort ten-gigabitEthernet 1/0/8", got)
	}
	// ap2: candidato único, puerto del lado padre (el que sw2 anuncia).
	if got := ev["ap2"]; got.parent != "sw2" || got.port != "two-gigabitEthernet 1/0/7" {
		t.Fatalf("ap2: %+v, want sw2/two-gigabitEthernet 1/0/7", got)
	}
	if got := ev["ap2"]; got.childPort != "eth0" {
		t.Fatalf("ap2: %+v, want childPort eth0", got)
	}
	if _, ok := ev["gw"]; ok {
		t.Fatal("gw no debe tener padre (cuelga de internet)")
	}
}

// #1279: con varios candidatos y sin señal FDB, se prefiere el switch
// gestionado (hacia el núcleo) sobre un router regular.
func TestFleetLldpEvidenceAmbiguoPrefiereSwitch(t *testing.T) {
	polled := map[string]*routerPolled{
		"gw": {brMac: macaddr.MustParse("AA:BB:CC:00:00:01"), cfg: RouterConfig{ID: "gw", Name: "gateway"}},
		"sw": {brMac: macaddr.MustParse("AA:BB:CC:00:00:02"), cfg: RouterConfig{ID: "sw", Name: "sw", Type: "managed-switch"},
			lldp: []LldpNeighbor{
				{Port: "p1", Chassis: "rta"},
				{Port: "p2", Chassis: "swb"},
			}},
		"rta": {brMac: macaddr.MustParse("AA:BB:CC:00:00:03"), cfg: RouterConfig{ID: "rta", Name: "rta"}},
		"swb": {brMac: macaddr.MustParse("AA:BB:CC:00:00:04"), cfg: RouterConfig{ID: "swb", Name: "swb", Type: "managed-switch"}},
	}
	ev := fleetLldpEvidence(polled, "gw")
	if got := ev["sw"]; got.parent != "swb" {
		t.Fatalf("sw: %+v, want swb (switch manda en el empate)", got)
	}
}

// #1279 (reapertura): el Chassis sintetizado desde lldpLocPortDesc (la
// anotación del admin en el puerto LOCAL del Omada, p.ej. "ap2") NO es
// identidad remota: no debe resolver vecinos de flota para el uplink. En la
// flota del contribuidor estas entradas hacían que sw1 eligiera a sw2 (y
// viceversa) por el empate del switch gestionado, cerrando un bucle y
// dejando al gateway sin hijos. La identidad enriquecida sigue sirviendo
// para etiquetas (displayName), solo se excluye de la evidencia.
func TestFleetLldpEvidenceIgnoresLocDescIdentity(t *testing.T) {
	polled := map[string]*routerPolled{
		"gw": {brMac: macaddr.MustParse("AA:BB:CC:00:00:01"), cfg: RouterConfig{ID: "gw", Name: "gateway"}},
		// sw1 estilo Omada: los tres vecinos son anotaciones locPortDesc
		// (rem table sin identidad). Sin FDB de la MAC del gateway.
		"sw1": {brMac: macaddr.MustParse("AA:BB:CC:00:00:02"), cfg: RouterConfig{ID: "sw1", Name: "sw1", Type: "managed-switch"},
			lldp: []LldpNeighbor{
				{Port: "two-gigabitEthernet 1/0/20", Chassis: "gateway", ChassisFromLocDesc: true},
				{Port: "two-gigabitEthernet 1/0/21", Chassis: "ap1", ChassisFromLocDesc: true},
				{Port: "two-gigabitEthernet 1/0/22", Chassis: "sw2", ChassisFromLocDesc: true},
			}},
		"sw2": {brMac: macaddr.MustParse("AA:BB:CC:00:00:04"), cfg: RouterConfig{ID: "sw2", Name: "sw2", Type: "managed-switch"},
			lldp: []LldpNeighbor{
				{Port: "two-gigabitEthernet 1/0/7", Chassis: "ap2", ChassisFromLocDesc: true},
				{Port: "two-gigabitEthernet 1/0/8", Chassis: "sw1", ChassisFromLocDesc: true},
			}},
		"ap1": {brMac: macaddr.MustParse("AA:BB:CC:00:00:03"), cfg: RouterConfig{ID: "ap1", Name: "ap1"}},
		"ap2": {brMac: macaddr.MustParse("AA:BB:CC:00:00:05"), cfg: RouterConfig{ID: "ap2", Name: "ap2"}},
	}
	ev := fleetLldpEvidence(polled, "gw")
	if len(ev) != 0 {
		t.Fatalf("sin candidatos reales no debe haber evidencia LLDP: %+v", ev)
	}
	// Mezcla: un vecino con identidad remota real y otro sintetizado; el
	// real es el único candidato y manda.
	polled["sw1"] = &routerPolled{brMac: macaddr.MustParse("AA:BB:CC:00:00:02"), cfg: RouterConfig{ID: "sw1", Name: "sw1", Type: "managed-switch"},
		lldp: []LldpNeighbor{
			{Port: "two-gigabitEthernet 1/0/21", Chassis: "ap1", ChassisFromLocDesc: true},
			{Port: "ten-gigabitEthernet 1/0/25", Chassis: "rta", PortDesc: "lan2"},
		}}
	polled["rta"] = &routerPolled{brMac: macaddr.MustParse("AA:BB:CC:00:00:06"), cfg: RouterConfig{ID: "rta", Name: "rta"}}
	ev = fleetLldpEvidence(polled, "gw")
	if got := ev["sw1"]; got.parent != "rta" || got.port != "lan2" {
		t.Fatalf("sw1: %+v, want rta/lan2 (el candidato real; el de locDesc no cuenta)", got)
	}
}

// #1279 (reapertura): la evidencia LLDP nunca debe producir un ciclo entre
// unidades de flota. Topología real gw -> ap1 -> ap2 con evidencia cruzada
// falsa (ap1 ve a ap2 y ap2 ve a ap1, un candidato cada uno): sin guarda,
// "un candidato manda" fija padres mutuos. Con la guarda, esa evidencia se
// degrada y decide la FDB: el gateway conserva hijos y no hay bucle.
func TestFleetLldpEvidenceNoCycle(t *testing.T) {
	polled := map[string]*routerPolled{
		"gw": {brMac: macaddr.MustParse("AA:BB:CC:00:00:01"), cfg: RouterConfig{ID: "gw", Name: "gateway"}},
		"ap1": {brMac: macaddr.MustParse("AA:BB:CC:00:00:02"), cfg: RouterConfig{ID: "ap1", Name: "ap1"},
			lldp: []LldpNeighbor{{Port: "eth1", Chassis: "ap2", PortDesc: "eth0"}}},
		"ap2": {brMac: macaddr.MustParse("AA:BB:CC:00:00:03"), cfg: RouterConfig{ID: "ap2", Name: "ap2"},
			lldp: []LldpNeighbor{{Port: "eth0", Chassis: "ap1", PortDesc: "eth1"}}},
	}
	ev := fleetLldpEvidence(polled, "gw")
	for start := range ev {
		seen := map[string]bool{}
		for cur := start; ; {
			if seen[cur] {
				t.Fatalf("ciclo en la evidencia LLDP: %+v", ev)
			}
			seen[cur] = true
			e, ok := ev[cur]
			if !ok {
				break
			}
			cur = e.parent
		}
	}
	// Degradada la evidencia en bucle, la FDB decide y el gateway conserva
	// hijos: gw -> ap1 -> ap2.
	routers := []Router{
		{ID: "gw", Name: "gateway", RoleBadge: "Principal", MAC: macaddr.MustParse("AA:BB:CC:00:00:01")},
		{ID: "ap1", Name: "ap1", MAC: macaddr.MustParse("AA:BB:CC:00:00:02")},
		{ID: "ap2", Name: "ap2", MAC: macaddr.MustParse("AA:BB:CC:00:00:03")},
	}
	fdb := map[string]topoParent{
		"ap1": {parent: "gw", port: "lan1"},
		"ap2": {parent: "ap1", port: "eth1"},
	}
	sem := buildTopoSemanticsWithEvidence(routers, nil, nil, fdb, ev, nil)
	uplink := map[string]string{}
	for _, l := range sem.Links {
		if l.Kind == "uplink" {
			uplink[l.To] = l.From
		}
	}
	if uplink["ap1"] != "gw" || uplink["ap2"] != "ap1" {
		t.Fatalf("uplinks: %+v, want ap1<-gw y ap2<-ap1 (FDB tras degradar el ciclo)", uplink)
	}
}

// #1279: la evidencia LLDP manda sobre la FDB/device en el uplink (ground
// truth de dos equipos que se anuncian por el cable).
func TestTopoSemanticsLldpEvidenceWins(t *testing.T) {
	routers := []Router{
		{ID: "gw", Name: "gateway", RoleBadge: "Principal", MAC: macaddr.MustParse("AA:BB:CC:00:00:01")},
		{ID: "sw1", Name: "sw1", MAC: macaddr.MustParse("AA:BB:CC:00:00:02")},
		{ID: "ap1", Name: "ap1", MAC: macaddr.MustParse("AA:BB:CC:00:00:03")},
	}
	fdb := map[string]topoParent{"ap1": {parent: "gw", port: "9"}}
	lldp := map[string]topoParent{"ap1": {parent: "sw1", port: "two-gigabitEthernet 1/0/21"}}
	sem := buildTopoSemanticsWithEvidence(routers, nil, nil, fdb, lldp, nil)
	for _, l := range sem.Links {
		if l.Kind == "uplink" && l.To == "ap1" {
			if l.From != "sw1" || l.Port != "two-gigabitEthernet 1/0/21" || l.Evidence != "lldp" {
				t.Fatalf("LLDP debe mandar sobre la FDB: %+v", l)
			}
			return
		}
	}
	t.Fatal("falta el uplink de ap1")
}

// #1321: el attach manual de flota manda incluso sobre la evidencia LLDP;
// sin puerto, solo hereda la boca inferida si apunta al mismo padre.
func TestTopoSemanticsOverrideEvidenceWins(t *testing.T) {
	routers := []Router{
		{ID: "gw", Name: "gateway", RoleBadge: "Principal", MAC: macaddr.MustParse("AA:BB:CC:00:00:01")},
		{ID: "sw1", Name: "sw1", MAC: macaddr.MustParse("AA:BB:CC:00:00:02")},
		{ID: "ap1", Name: "ap1", MAC: macaddr.MustParse("AA:BB:CC:00:00:03")},
	}
	t.Run("otro padre no hereda puerto", func(t *testing.T) {
		lldp := map[string]topoParent{"ap1": {parent: "gw", port: "lan4"}}
		ovr := map[string]topoParent{"ap1": {parent: "sw1"}}
		sem := buildTopoSemanticsWithEvidence(routers, nil, nil, nil, lldp, ovr)
		for _, l := range sem.Links {
			if l.Kind == "uplink" && l.To == "ap1" {
				if l.From != "sw1" || l.Port != "" || l.Evidence != "override" {
					t.Fatalf("el override a otro padre no debe heredar la boca de gw: %+v", l)
				}
				return
			}
		}
		t.Fatal("falta el uplink de ap1")
	})
	t.Run("mismo padre conserva puerto", func(t *testing.T) {
		lldp := map[string]topoParent{"ap1": {parent: "sw1", port: "lan4"}}
		ovr := map[string]topoParent{"ap1": {parent: "sw1"}}
		sem := buildTopoSemanticsWithEvidence(routers, nil, nil, nil, lldp, ovr)
		for _, l := range sem.Links {
			if l.Kind == "uplink" && l.To == "ap1" {
				if l.From != "sw1" || l.Port != "lan4" || l.Evidence != "override" {
					t.Fatalf("el override al mismo padre debe conservar la boca inferida: %+v", l)
				}
				return
			}
		}
		t.Fatal("falta el uplink de ap1")
	})
}

// Un override sin puerto a un padre distinto tampoco debe heredar el PortDesc
// del LLDP propio del router (pertenece al padre antiguo).
func TestTopoSemanticsPortlessOverrideIgnoresRouterLldpPortDesc(t *testing.T) {
	routers := []Router{
		{ID: "gw", Name: "gateway", RoleBadge: "Principal", MAC: fgMacGW},
		{ID: "sw1", Name: "sw1", MAC: fgMacBase},
		{ID: "ap1", Name: "ap1", MAC: fgMacSat, Lldp: &LldpInfo{Chassis: "gw", PortDesc: "lan4"}},
	}
	lldp := map[string]topoParent{"ap1": {parent: "gw", port: "lan4"}}
	ovr := map[string]topoParent{"ap1": {parent: "sw1"}}
	sem := buildTopoSemanticsWithEvidence(routers, nil, nil, nil, lldp, ovr)
	for _, l := range sem.Links {
		if l.Kind == "uplink" && l.To == "ap1" {
			if l.From != "sw1" || l.Port != "" || l.Evidence != "override" {
				t.Errorf("uplink de ap1 = %+v, esperaba From=sw1 Port=\"\" Evidence=override sin filtrar PortDesc de gw", l)
			}
			return
		}
	}
	t.Fatal("falta el uplink de ap1")
}

// #1325: sin evidencia de ninguna capa el uplink cae al gateway y no lleva
// tag de evidencia (Evidence vacía). El fallback al gateway no es evidencia.
func TestTopoSemanticsFallbackSinEvidencia(t *testing.T) {
	routers := []Router{
		{ID: "gw", Name: "gateway", RoleBadge: "Principal", MAC: macaddr.MustParse("AA:BB:CC:00:00:01")},
		{ID: "ap1", Name: "ap1", MAC: macaddr.MustParse("AA:BB:CC:00:00:03")},
	}
	sem := BuildTopoSemantics(routers, nil, WireGuardStats{}, nil, "", nil, nil)
	for _, l := range sem.Links {
		if l.Kind == "uplink" && l.To == "ap1" {
			if l.From != "gw" || l.Evidence != "" {
				t.Fatalf("uplink ap1 sin evidencia: %+v, want from gw y Evidence vacía", l)
			}
			return
		}
	}
	t.Fatal("falta el uplink de ap1")
}

// #1374: el distnode inferred que es la sombra no gestionada de un switch
// gestionado de la flota se absorbe: el switch enlaza directo con el padre
// y los clientes del blob pasan a colgar del switch (su posición física).
func TestTopoSemanticsAbsorbeDistnodeSombra(t *testing.T) {
	routers := []Router{
		{ID: "gw", Name: "gateway", Role: "Gateway principal", RoleBadge: "Principal", MAC: macaddr.MustParse("AA:BB:CC:00:00:01")},
		{ID: "sw", Name: "switch", Role: "Switch", RoleBadge: "SW", MAC: macaddr.MustParse("AA:BB:CC:00:00:02")},
	}
	devices := []Device{
		{ID: "cam", MAC: macaddr.MustParse("AA:BB:CC:00:00:09"), RouterID: "sw", Band: "cable", Online: true, AttachTo: "dist-gw-lan1"},
		// Equipo de un switch NO gestionado colgado del gateway: el blob se
		// absorbe pero este cliente NO se re-ancla al switch (no es suyo).
		{ID: "pc", MAC: macaddr.MustParse("AA:BB:CC:00:00:0A"), RouterID: "gw", Band: "cable", Online: true, AttachTo: "dist-gw-lan1"},
	}
	dists := []DistributionNode{
		{ID: "dist-gw-lan1", RouterID: "gw", Kind: "inferred", Port: "lan1"},
	}
	ev := map[string]topoParent{"sw": {parent: "gw", port: "lan1"}}
	sem := buildTopoSemanticsWithEvidence(routers, devices, dists, ev, nil, nil)
	var uplink *TopoLink
	for i := range sem.Links {
		l := &sem.Links[i]
		if l.Kind == "uplink" && l.To == "sw" {
			uplink = l
		}
		if l.From == "dist-gw-lan1" || l.To == "dist-gw-lan1" {
			t.Fatalf("el distnode sombra no debe aparecer en enlaces: %+v", *l)
		}
	}
	if uplink == nil || uplink.From != "gw" || uplink.Port != "lan1" {
		t.Fatalf("uplink sw: %+v, want desde gw por lan1", uplink)
	}
	fromOf := map[string]string{}
	for _, l := range sem.Links {
		if l.Kind == "wired" {
			fromOf[l.To] = l.From
		}
	}
	if fromOf["cam"] != "sw" {
		t.Fatalf("cam cuelga de %q, want sw (cliente atribuido al switch)", fromOf["cam"])
	}
	if fromOf["pc"] != "gw" {
		t.Fatalf("pc cuelga de %q, want gw (cliente del switch tonto, no del gestionado)", fromOf["pc"])
	}
	// #1378: la absorción no debe corromper el slice del caller (aliasing):
	// dists conserva su len y contenido; los absorbidos se exponen aparte.
	if len(dists) != 1 || dists[0].ID != "dist-gw-lan1" {
		t.Fatalf("dists del caller corrupto: %+v", dists)
	}
	if len(sem.AbsorbedDists) != 1 || sem.AbsorbedDists[0] != "dist-gw-lan1" {
		t.Fatalf("AbsorbedDists: %+v", sem.AbsorbedDists)
	}
}

// #1485: con PPPoE la puerta de enlace WAN es el BRAS, así que el ONT/módem
// del primer salto no casa por IP. Su evidencia es el ARP del puerto WAN
// (Device.WanSide): debe dibujarse como peer WAN bajo Internet y no como
// cliente cableado del gateway.
func TestTopoSemanticsWanPeerByWanSide(t *testing.T) {
	routers := []Router{{ID: "gw", Name: "Gateway", RoleBadge: "Principal"}}
	devices := []Device{
		{ID: "ont", MAC: macaddr.MustParse("c0-49-43-a3-d1-34"), IP: "192.168.1.1", Online: true, WanSide: true, Band: "cable", RouterID: "gw"},
		{ID: "pc", MAC: macaddr.MustParse("aa-bb-cc-00-00-01"), Online: true, Band: "cable", RouterID: "gw"},
	}
	sem := BuildTopoSemantics(routers, devices, WireGuardStats{}, nil, "123.113.96.1", nil, nil)
	if sem.WanPeer != "ont" {
		t.Fatalf("WanPeer %q, want ont", sem.WanPeer)
	}
	// Se dibuja como nodo WAN (enlace wan-peer desde Internet), no como
	// cliente cableado del gateway.
	for _, l := range sem.Links {
		if l.To == "ont" && l.Kind != "wan-peer" {
			t.Fatalf("el peer WAN no debe tener enlace LAN: %+v", l)
		}
	}
}

// El match por IP de siempre (#1042) sigue mandando cuando existe.
func TestTopoSemanticsWanPeerByIPWins(t *testing.T) {
	routers := []Router{{ID: "gw", Name: "Gateway", RoleBadge: "Principal"}}
	devices := []Device{
		{ID: "brasa", MAC: macaddr.MustParse("00-00-00-00-00-aa"), IP: "123.113.96.1", Online: true, Band: "cable", RouterID: "gw"},
		{ID: "ont", MAC: macaddr.MustParse("c0-49-43-a3-d1-34"), IP: "192.168.1.1", Online: true, WanSide: true, Band: "cable", RouterID: "gw"},
	}
	sem := BuildTopoSemantics(routers, devices, WireGuardStats{}, nil, "123.113.96.1", nil, nil)
	if sem.WanPeer != "brasa" {
		t.Fatalf("WanPeer %q, want brasa (el match por IP manda)", sem.WanPeer)
	}
}

// #2439/#2472: el contrato no puede mandar un enlace WG hacia un peer que el
// mapa ya dibuja como la arista entre dos unidades. El comentario del bucle
// promete que esos enlaces son exactamente los nodos que el front pinta, y
// desde que el túnel de sitio dejó de ser una hoja esa promesa se rompía: el
// mismo túnel salía contado dos veces, como enlace de la unidad y como hoja
// colgando de Internet.
func TestTopoSemanticsSitePeerNoEsHoja(t *testing.T) {
	routers := []Router{
		{ID: "gw", RoleBadge: "Principal", LanSubnet: "192.168.1.0/24"},
		{ID: "remoto", RoleBadge: "Principal", LanSubnet: "192.168.20.0/24"},
	}
	wg := WireGuardStats{
		RouterID: "gw",
		Peers: []WGPeer{
			{ID: "movil", Active: true},
			{ID: "sitio", Active: true, Urgent: true, Networks: []string{"192.168.20.0/24"}},
		},
	}
	matchSitePeers(&wg, routers)
	if wg.Peers[1].SiteRouterID != "remoto" {
		t.Fatalf("el emparejamiento es premisa de este test: %q", wg.Peers[1].SiteRouterID)
	}

	sem := BuildTopoSemantics(routers, nil, wg, nil, "", nil, nil)
	var hojas []string
	for _, l := range sem.Links {
		if l.Kind == "wg" {
			hojas = append(hojas, l.From)
		}
	}
	if !reflect.DeepEqual(hojas, []string{"peer-movil"}) {
		t.Fatalf("hojas wg: %v (el túnel de sitio no es una de ellas)", hojas)
	}
	// Y la unidad remota sigue estando, con su enlace: quitar la hoja no puede
	// borrar el otro extremo del mapa.
	var visto bool
	for _, l := range sem.Links {
		if l.From == "gw" && l.To == "remoto" {
			visto = true
		}
	}
	if !visto {
		t.Fatal("la unidad remota se quedó sin enlace")
	}
}

func overviewWithAgentsAndOverride(t *testing.T, routers []RouterConfig, payloads []*probe.Payload, ovrMac, ovrParent string) *Overview {
	t.Helper()
	d := openLiveTestDB(t)
	if _, err := d.Exec(
		`INSERT INTO topology_overrides (id, mac, kind, parent, enabled, created_at, updated_at) VALUES (?, ?, 'attach', ?, 1, 1, 1)`,
		"ovr-1", ovrMac, ovrParent,
	); err != nil {
		t.Fatalf("insertar override: %v", err)
	}
	reg := NewAgentRegistry(5 * time.Minute)
	for _, p := range payloads {
		reg.Ingest(p)
	}
	l := NewLive(&config.Config{}, d, nil, noSSHPool())
	l.usteerCheckedAt = time.Now()
	l.SetAgents(reg)
	l.SetRouters(routers)
	ov, err := l.GetOverview(context.Background())
	if err != nil {
		t.Fatalf("GetOverview: %v", err)
	}
	return ov
}

func overviewScenarioAWithOverride(t *testing.T, mac, parent string) *Overview {
	t.Helper()
	now := time.Now().Unix()
	polled := scenarioAPolled()
	routers := make([]RouterConfig, 0, len(polled))
	payloads := make([]*probe.Payload, 0, len(polled))
	for i, id := range []string{"gateway", "base", "sat"} {
		p := polled[id]
		cfg := p.cfg
		cfg.Host = fmt.Sprintf("192.0.2.%d", i+1)
		cfg.AgentOnly = true
		routers = append(routers, cfg)
		fdb := make(map[string]string, len(p.fdb))
		for m, port := range p.fdb {
			fdb[m.String()] = port
		}
		payloads = append(payloads, &probe.Payload{
			Router: id,
			Ts:     now,
			Kind:   "native",
			Data: probe.PayloadData{
				System: &probe.SystemData{BridgeMAC: p.brMac.String()},
				FDB:    &probe.FDBData{MACs: fdb},
			},
		})
	}
	return overviewWithAgentsAndOverride(t, routers, payloads, mac, parent)
}

func uplinkLinkFor(ov *Overview, target string) (TopoLink, bool) {
	for _, l := range ov.Topology.Links {
		if l.Kind == "uplink" && l.To == target {
			return l, true
		}
	}
	return TopoLink{}, false
}

func uplinkParentRouter(ov *Overview, link TopoLink) string {
	for _, dn := range ov.DistributionNodes {
		if dn.ID == link.From {
			return dn.RouterID
		}
	}
	return link.From
}

// Un override obsoleto que cierra un ciclo entre unidades debe degradarse en
// los enlaces de topología del overview igual que en el grafo de flota.
func TestTopoSemanticsOverviewStaleOverrideNoCycle(t *testing.T) {
	ov := overviewScenarioAWithOverride(t, fgMacBase.String(), fgMacSat.String())

	baseLink, ok := uplinkLinkFor(ov, "base")
	if !ok {
		t.Fatalf("falta el enlace uplink de base en %+v", ov.Topology.Links)
	}
	if got := uplinkParentRouter(ov, baseLink); got != "gateway" || baseLink.Port != "lan2" || baseLink.Evidence != "fdb" {
		t.Errorf("uplink de base = {From:%q (padre=%q) Port:%q Evidence:%q}, esperaba padre gateway en boca lan2 con Evidence=fdb sin ciclo",
			baseLink.From, got, baseLink.Port, baseLink.Evidence)
	}
	satLink, ok := uplinkLinkFor(ov, "sat")
	if !ok {
		t.Fatalf("falta el enlace uplink de sat en %+v", ov.Topology.Links)
	}
	if got := uplinkParentRouter(ov, satLink); got != "base" || satLink.Port != "lan3" || satLink.Evidence != "fdb" {
		t.Errorf("uplink de sat = {From:%q (padre=%q) Port:%q Evidence:%q}, esperaba padre base en boca lan3 con Evidence=fdb",
			satLink.From, got, satLink.Port, satLink.Evidence)
	}
}

// Un override sin puerto que apunta a un padre distinto al de la FDB no debe
// copiar la boca del padre FDB en el enlace de topología del overview.
func TestTopoSemanticsOverviewPortlessOverrideDifferentParentNoPort(t *testing.T) {
	ov := overviewScenarioAWithOverride(t, fgMacSat.String(), fgMacGW.String())

	satLink, ok := uplinkLinkFor(ov, "sat")
	if !ok {
		t.Fatalf("falta el enlace uplink de sat en %+v", ov.Topology.Links)
	}
	if satLink.From != "gateway" || satLink.Port != "" || satLink.Evidence != "override" {
		t.Errorf("uplink de sat = {From:%q Port:%q Evidence:%q}, esperaba From=gateway sin puerto heredado de base y Evidence=override",
			satLink.From, satLink.Port, satLink.Evidence)
	}
}

// Con un enlace LLDP ap1 -> sw1 cuya boca local negocia a 2.5 Gbps y un
// override sin puerto ap1 -> gw, el overview no debe pintar los 2500 Mbps en
// el enlace gw -> ap1 (pasa por GetOverview/buildOverview con agentes en vivo).
func TestTopoSemanticsOverviewPortlessOverrideIgnoresOldChildSpeed(t *testing.T) {
	now := time.Now().Unix()
	routers := []RouterConfig{
		{ID: "gw", Name: "Gateway", Host: "192.0.2.1", IsGateway: true, AgentOnly: true},
		{ID: "sw1", Name: "Switch", Host: "192.0.2.2", AgentOnly: true},
		{ID: "ap1", Name: "AP", Host: "192.0.2.3", AgentOnly: true},
	}
	payloads := []*probe.Payload{
		{
			Router: "gw", Ts: now, Kind: "native",
			Data: probe.PayloadData{
				System: &probe.SystemData{BridgeMAC: fgMacGW.String()},
				FDB:    &probe.FDBData{MACs: map[string]string{fgMacBase.String(): "lan2"}},
			},
		},
		{
			Router: "sw1", Ts: now, Kind: "native",
			Data: probe.PayloadData{
				System: &probe.SystemData{BridgeMAC: fgMacBase.String()},
				FDB:    &probe.FDBData{MACs: map[string]string{fgMacGW.String(): "lan1", fgMacSat.String(): "ge5"}},
			},
		},
		{
			Router: "ap1", Ts: now, Kind: "native",
			Data: probe.PayloadData{
				System: &probe.SystemData{BridgeMAC: fgMacSat.String()},
				FDB: &probe.FDBData{
					MACs:  map[string]string{fgMacGW.String(): "lan1", fgMacBase.String(): "lan1"},
					Ports: []probe.EthPort{{ID: "lan1", Up: true, Speed: "2.5 Gbps"}},
				},
				Lldp: &probe.LldpData{
					Available: true,
					Neighbors: []probe.LldpNeighbor{
						{Port: "lan1", Chassis: "sw1", ChassisMac: fgMacBase.String(), PortDesc: "ge5"},
					},
				},
			},
		},
	}

	ov := overviewWithAgentsAndOverride(t, routers, payloads, fgMacSat.String(), fgMacGW.String())
	apLink, ok := uplinkLinkFor(ov, "ap1")
	if !ok {
		t.Fatalf("falta el enlace uplink de ap1 en %+v", ov.Topology.Links)
	}
	if apLink.From != "gw" || apLink.Port != "" || apLink.Evidence != "override" || apLink.SpeedMbps != 0 {
		t.Errorf("uplink de ap1 = {From:%q Port:%q SpeedMbps:%d Evidence:%q}, esperaba From=gw Port=\"\" SpeedMbps=0 Evidence=override",
			apLink.From, apLink.Port, apLink.SpeedMbps, apLink.Evidence)
	}
}
