package adapters

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

var (
	fgMacGW     = macaddr.MustParse("AA:BB:CC:00:00:01")
	fgMacBase   = macaddr.MustParse("AA:BB:CC:00:00:02")
	fgMacSat    = macaddr.MustParse("AA:BB:CC:00:00:03")
	fgMacPi     = macaddr.MustParse("10:00:00:00:00:01")
	fgMacTV     = macaddr.MustParse("10:00:00:00:00:02")
	fgMacDirect = macaddr.MustParse("10:00:00:00:00:03")
	fgMacSatCli = macaddr.MustParse("10:00:00:00:00:04")
	fgMacGwCli  = macaddr.MustParse("10:00:00:00:00:05")
)

func scenarioARouters() []RouterConfig {
	return []RouterConfig{
		{ID: "gateway", Name: "Gateway", IsGateway: true},
		{ID: "base", Name: "Base"},
		{ID: "sat", Name: "Sat"},
	}
}

func scenarioAPolled() map[string]*routerPolled {
	return map[string]*routerPolled{
		"gateway": {
			cfg:   RouterConfig{ID: "gateway", Name: "Gateway", IsGateway: true},
			brMac: fgMacGW,
			fdb: map[macaddr.MAC]string{
				fgMacGW:     "lan1",
				fgMacGwCli:  "lan1",
				fgMacBase:   "lan2",
				fgMacSat:    "lan2",
				fgMacDirect: "lan2",
				fgMacPi:     "lan2",
				fgMacTV:     "lan2",
				fgMacSatCli: "lan2",
			},
		},
		"base": {
			cfg:   RouterConfig{ID: "base", Name: "Base"},
			brMac: fgMacBase,
			fdb: map[macaddr.MAC]string{
				fgMacGW:     "lan1",
				fgMacGwCli:  "lan1",
				fgMacSat:    "lan3",
				fgMacPi:     "lan3",
				fgMacTV:     "lan3",
				fgMacSatCli: "lan3",
				fgMacDirect: "lan4",
			},
		},
		"sat": {
			cfg:   RouterConfig{ID: "sat", Name: "Sat"},
			brMac: fgMacSat,
			fdb: map[macaddr.MAC]string{
				fgMacGW:     "lan1",
				fgMacBase:   "lan1",
				fgMacGwCli:  "lan1",
				fgMacDirect: "lan1",
				fgMacPi:     "lan1",
				fgMacTV:     "lan1",
				fgMacSatCli: "lan2",
			},
		},
	}
}

func scenarioBPolled() map[string]*routerPolled {
	p := scenarioAPolled()
	p["base"].cfg = RouterConfig{ID: "base", Name: "Base", Type: "external", AgentOnly: true}
	delete(p["base"].fdb, fgMacGW)
	delete(p["base"].fdb, fgMacGwCli)
	p["sat"].cfg = RouterConfig{ID: "sat", Name: "Sat", Type: "external", AgentOnly: true}
	p["sat"].fdb = map[macaddr.MAC]string{fgMacSatCli: "lan2"}
	return p
}

func routersFromPolled(polled map[string]*routerPolled) []RouterConfig {
	ids := make([]string, 0, len(polled))
	for id := range polled {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := make([]RouterConfig, 0, len(ids))
	for _, id := range ids {
		out = append(out, polled[id].cfg)
	}
	return out
}

func runFleetGraphTick(l *Live, polled map[string]*routerPolled, now int64) ([]Device, []DistributionNode) {
	_, built, dists := l.attributeDeviceSet(polled, testGatewayID(l, polled), nil, nil, now)
	return built.devices, dists
}

type wantDevAttr struct {
	routerID string
	port     string
	attachTo string
}

func assertDeviceAttrs(t *testing.T, devs []Device, want map[macaddr.MAC]wantDevAttr) {
	t.Helper()
	byMAC := make(map[macaddr.MAC]Device, len(devs))
	for _, d := range devs {
		byMAC[d.MAC] = d
	}
	for mac, w := range want {
		d, ok := byMAC[mac]
		if !ok {
			t.Errorf("no se encontró el dispositivo esperado %s en %+v", mac, devs)
			continue
		}
		if d.RouterID != w.routerID || d.Port != w.port || d.AttachTo != w.attachTo {
			t.Errorf("dispositivo %s = {RouterID:%q Port:%q AttachTo:%q}, esperaba %+v",
				mac, d.RouterID, d.Port, d.AttachTo, w)
		}
	}
}

func TestFleetGraphAttribution(t *testing.T) {
	var (
		macSw1 = macaddr.MustParse("AA:BB:CC:00:00:11")
		macSw2 = macaddr.MustParse("AA:BB:CC:00:00:12")
		macAP  = macaddr.MustParse("AA:BB:CC:00:00:13")
		macMid = macaddr.MustParse("10:00:00:00:00:30")
	)

	wantScenarioAB := map[macaddr.MAC]wantDevAttr{
		fgMacPi:     {routerID: "base", port: "lan3", attachTo: "dist-base-lan3"},
		fgMacTV:     {routerID: "base", port: "lan3", attachTo: "dist-base-lan3"},
		fgMacDirect: {routerID: "base", port: "lan4", attachTo: ""},
		fgMacSatCli: {routerID: "sat", port: "lan2", attachTo: ""},
		fgMacGwCli:  {routerID: "gateway", port: "lan1", attachTo: ""},
	}

	nilSatPolled := scenarioAPolled()
	nilSatPolled["sat"].fdb = nil

	noLan3Polled := scenarioBPolled()
	noLan3Polled["base"].fdb = map[macaddr.MAC]string{fgMacDirect: "lan4"}

	tests := []struct {
		name       string
		polled     map[string]*routerPolled
		wantDevs   map[macaddr.MAC]wantDevAttr
		wantAbsent []macaddr.MAC
		wantDists  map[string]int // conjunto exacto de distnodes inferidos esperados (nil = ninguno)
	}{
		{
			name:       "escenario A tablas crudas",
			polled:     scenarioAPolled(),
			wantDevs:   wantScenarioAB,
			wantAbsent: []macaddr.MAC{fgMacGW, fgMacBase, fgMacSat},
			wantDists:  map[string]int{"dist-base-lan3": 2},
		},
		{
			name:       "escenario B pusher prefiltrado sin puertos raíz",
			polled:     scenarioBPolled(),
			wantDevs:   wantScenarioAB,
			wantAbsent: []macaddr.MAC{fgMacGW, fgMacBase, fgMacSat},
			wantDists:  map[string]int{"dist-base-lan3": 2},
		},
		{
			name: "tres saltos gw -> sw1 -> sw2 -> ap",
			polled: map[string]*routerPolled{
				"gateway": {
					cfg:   RouterConfig{ID: "gateway", IsGateway: true},
					brMac: fgMacGW,
					fdb:   map[macaddr.MAC]string{macSw1: "lan2", macSw2: "lan2", macAP: "lan2", macMid: "lan2"},
				},
				"sw1": {
					cfg:   RouterConfig{ID: "sw1"},
					brMac: macSw1,
					fdb:   map[macaddr.MAC]string{fgMacGW: "lan1", macSw2: "lan3", macAP: "lan3", macMid: "lan3"},
				},
				"sw2": {
					cfg:   RouterConfig{ID: "sw2"},
					brMac: macSw2,
					fdb:   map[macaddr.MAC]string{fgMacGW: "lan1", macSw1: "lan1", macMid: "lan1", macAP: "lan2"},
				},
				"ap": {
					cfg:   RouterConfig{ID: "ap"},
					brMac: macAP,
					fdb:   map[macaddr.MAC]string{fgMacGW: "lan1", macSw1: "lan1", macSw2: "lan1"},
				},
			},
			wantDevs:   map[macaddr.MAC]wantDevAttr{macMid: {routerID: "sw1", port: "lan3"}},
			wantAbsent: []macaddr.MAC{fgMacGW, macSw1, macSw2, macAP},
		},
		{
			name: "switch no gestionado en puerto del gateway con sat detrás",
			polled: map[string]*routerPolled{
				"gateway": {
					cfg:   RouterConfig{ID: "gateway", IsGateway: true},
					brMac: fgMacGW,
					fdb:   map[macaddr.MAC]string{fgMacSat: "lan2", fgMacPi: "lan2", fgMacTV: "lan2", fgMacSatCli: "lan2"},
				},
				"sat": {
					cfg:   RouterConfig{ID: "sat"},
					brMac: fgMacSat,
					fdb:   map[macaddr.MAC]string{fgMacGW: "lan1", fgMacPi: "lan1", fgMacTV: "lan1", fgMacSatCli: "lan2"},
				},
			},
			wantDevs: map[macaddr.MAC]wantDevAttr{
				fgMacPi:     {routerID: "gateway", port: "lan2", attachTo: "dist-gateway-lan2"},
				fgMacTV:     {routerID: "gateway", port: "lan2", attachTo: "dist-gateway-lan2"},
				fgMacSatCli: {routerID: "sat", port: "lan2"},
			},
			wantAbsent: []macaddr.MAC{fgMacGW, fgMacSat},
			wantDists:  map[string]int{"dist-gateway-lan2": 2},
		},
		{
			name:   "hijo con fdb nil no convierte a sus clientes en un switch por encima",
			polled: nilSatPolled,
			wantDevs: map[macaddr.MAC]wantDevAttr{
				fgMacPi:     {routerID: "base", port: "lan3"},
				fgMacTV:     {routerID: "base", port: "lan3"},
				fgMacSatCli: {routerID: "base", port: "lan3"},
				fgMacDirect: {routerID: "base", port: "lan4"},
				fgMacGwCli:  {routerID: "gateway", port: "lan1"},
			},
			wantAbsent: []macaddr.MAC{fgMacGW, fgMacBase, fgMacSat},
		},
		{
			name:   "sin puerto de bajada cae al gateway",
			polled: noLan3Polled,
			wantDevs: map[macaddr.MAC]wantDevAttr{
				fgMacPi:     {routerID: "gateway", port: "lan2", attachTo: "dist-gateway-lan2"},
				fgMacTV:     {routerID: "gateway", port: "lan2", attachTo: "dist-gateway-lan2"},
				fgMacDirect: {routerID: "base", port: "lan4"},
				fgMacSatCli: {routerID: "sat", port: "lan2"},
				fgMacGwCli:  {routerID: "gateway", port: "lan1"},
			},
			wantAbsent: []macaddr.MAC{fgMacGW, fgMacBase, fgMacSat},
			wantDists:  map[string]int{"dist-gateway-lan2": 2},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := NewLive(nil, nil, routersFromPolled(tt.polled), nil)
			devs, dists := runFleetGraphTick(l, tt.polled, 1_700_000_000_000)

			for _, d := range devs {
				if slices.Contains(tt.wantAbsent, d.MAC) {
					t.Errorf("la MAC %s no debería estar como dispositivo, obtuve %+v", d.MAC, d)
				}
			}
			assertDeviceAttrs(t, devs, tt.wantDevs)

			distByID := make(map[string]DistributionNode, len(dists))
			for _, dn := range dists {
				distByID[dn.ID] = dn
			}
			if len(dists) != len(tt.wantDists) {
				t.Errorf("esperaba %d distnodes (%v), obtuve %+v", len(tt.wantDists), tt.wantDists, dists)
			}
			for id, wantCount := range tt.wantDists {
				dn, ok := distByID[id]
				if !ok {
					t.Errorf("no se encontró el distnode esperado %s en %+v", id, dists)
					continue
				}
				if dn.Kind != "inferred" || dn.MacCount != wantCount {
					t.Errorf("distnode %s = %+v, esperaba Kind=inferred MacCount=%d", id, dn, wantCount)
				}
			}
		})
	}
}

func TestFleetGraphChildBrMacAgesOutKeepsDownstreamRole(t *testing.T) {
	l := NewLive(nil, nil, scenarioARouters(), nil)
	now := int64(1_700_000_000_000)

	polled1 := scenarioAPolled()
	l.updateFdbMemoWithGraph(polled1, l.buildFleetGraph(polled1, testGatewayID(l, polled1), nil, nil, now), now)

	polled2 := scenarioAPolled()
	delete(polled2["base"].fdb, fgMacSat)

	fg2 := l.buildFleetGraph(polled2, testGatewayID(l, polled2), nil, nil, now+10_000)
	if fg2.roles.role("base", "lan3") != roleDown {
		t.Fatalf("base/lan3 debería seguir de bajada vía portRoleMemo, obtuve %+v", fg2.roles["base"])
	}
	devs2, _ := runFleetGraphTick(l, polled2, now+10_000)

	pi := mustDevice(t, devs2, fgMacPi.String())
	if pi.RouterID != "base" || pi.Port != "lan3" {
		t.Fatalf("Pi = {RouterID:%q Port:%q}, esperaba base/lan3", pi.RouterID, pi.Port)
	}
}

func TestFleetGraphKnownWirelessNotClaimedByInteriorPort(t *testing.T) {
	d := openLiveTestDB(t)
	l := NewLive(nil, d, scenarioARouters(), nil)
	roamingWifi := macaddr.MustParse("10:00:00:00:00:99")
	if _, err := d.Exec(
		`INSERT INTO device_attrib (mac, router_id, band, signal_dbm, last_seen) VALUES (?, ?, ?, ?, ?)`,
		roamingWifi.String(), "sat", "5 GHz", -58, db.NowMS(),
	); err != nil {
		t.Fatalf("sembrar device_attrib: %v", err)
	}

	polled := scenarioAPolled()
	polled["base"].fdb[roamingWifi] = "lan3"
	polled["gateway"].fdb[roamingWifi] = "lan2"

	const now = int64(1_700_000_000_000)
	fg := l.buildFleetGraph(polled, testGatewayID(l, polled), nil, nil, now)
	for _, dev := range l.buildDevicesWithGraph(polled, fg, "", nil, now).devices {
		if dev.MAC == roamingWifi {
			if dev.RouterID == "base" || dev.Band == "cable" || dev.Online {
				t.Fatalf("un cliente wireless conocido no debería reclamarse como cableado online en base/lan3: %+v", dev)
			}
		}
	}
}

func TestFleetGraphLeafMemoPrecedenceOverInterior(t *testing.T) {
	l := NewLive(nil, nil, scenarioARouters(), nil)
	t0 := int64(1_700_000_000_000)

	updateMemo := func(p map[string]*routerPolled, ts int64) map[macaddr.MAC]fdbPortMemo {
		return l.updateFdbMemoWithGraph(p, l.buildFleetGraph(p, testGatewayID(l, p), nil, nil, ts), ts)
	}

	polled1 := scenarioAPolled()
	memo1 := updateMemo(polled1, t0)
	if m := memo1[fgMacSatCli]; m.routerID != "sat" || m.port != "lan2" || !m.leaf {
		t.Fatalf("memo del tick 1 = %+v, esperaba sat/lan2 leaf=true", m)
	}

	polled2 := scenarioAPolled()
	delete(polled2["sat"].fdb, fgMacSatCli)
	memo2 := updateMemo(polled2, t0+5*60_000)
	if m := memo2[fgMacSatCli]; m.routerID != "sat" || m.port != "lan2" || !m.leaf {
		t.Fatalf("dentro del TTL, la memo hoja debe sobrevivir a un avistamiento interior: obtuve %+v", m)
	}

	memo3 := updateMemo(polled2, t0+fdbStickyTTL.Milliseconds()+60_000)
	if m := memo3[fgMacSatCli]; m.routerID != "base" || m.port != "lan3" || m.leaf {
		t.Fatalf("tras el TTL, el avistamiento interior debería sustituir la memo hoja caducada: obtuve %+v", m)
	}
}

func TestFleetGraphResolveWiredDeterminism(t *testing.T) {
	var (
		macA   = macaddr.MustParse("AA:BB:CC:00:00:A1")
		macB   = macaddr.MustParse("AA:BB:CC:00:00:B1")
		macTie = macaddr.MustParse("10:00:00:00:00:77")
	)
	polled := map[string]*routerPolled{
		"gateway": {
			cfg:   RouterConfig{ID: "gateway", IsGateway: true},
			brMac: fgMacGW,
			fdb:   map[macaddr.MAC]string{macA: "lan1", macB: "lan2", macTie: "lan1"},
		},
		"apA": {
			cfg:   RouterConfig{ID: "apA"},
			brMac: macA,
			fdb:   map[macaddr.MAC]string{fgMacGW: "lan1", macTie: "lan3"},
		},
		"apB": {
			cfg:   RouterConfig{ID: "apB"},
			brMac: macB,
			fdb:   map[macaddr.MAC]string{fgMacGW: "lan1", macTie: "lan2"},
		},
	}
	l := NewLive(nil, nil, routersFromPolled(polled), nil)
	fg := l.buildFleetGraph(polled, testGatewayID(l, polled), nil, nil, int64(1_700_000_000_000))
	first := resolveWiredFdb(polled, fg)
	want := fdbAttachment{routerID: "apA", port: "lan3", leaf: true, depth: 1}
	if got := first[macTie]; got != want {
		t.Fatalf("resolución inicial = %+v, esperaba %+v", got, want)
	}
	for i := 0; i < 50; i++ {
		if got := resolveWiredFdb(polled, fg); !reflect.DeepEqual(got, first) {
			t.Fatalf("la ejecución %d difiere: obtuve %+v, primera %+v", i, got, first)
		}
	}
}

func TestFleetGraphCousinMACKeepsUplinkRoot(t *testing.T) {
	fgMacSat2 := macaddr.MustParse("AA:BB:CC:00:00:04")
	routers := append(scenarioARouters(), RouterConfig{ID: "sat2", Name: "Sat2"})
	withSat2 := func() map[string]*routerPolled {
		p := scenarioAPolled()
		p["gateway"].fdb[fgMacSat2] = "lan3"
		p["sat"].fdb[fgMacSat2] = "lan1" // tránsito por el uplink de sat
		p["sat2"] = &routerPolled{
			cfg:   RouterConfig{ID: "sat2", Name: "Sat2"},
			brMac: fgMacSat2,
			fdb:   map[macaddr.MAC]string{fgMacGW: "lan1"},
		}
		return p
	}
	l := NewLive(nil, nil, routers, nil)
	now := int64(1_700_000_000_000)

	polled1 := withSat2()
	memo1 := l.updateFdbMemoWithGraph(polled1, l.buildFleetGraph(polled1, testGatewayID(l, polled1), nil, nil, now), now)

	polled2 := withSat2()
	delete(polled2["sat"].fdb, fgMacGW)
	delete(polled2["sat"].fdb, fgMacBase)
	fg2 := l.buildFleetGraph(polled2, testGatewayID(l, polled2), nil, nil, now+10_000)
	if got := fg2.roles.role("sat", "lan1"); got != roleRoot {
		t.Fatalf("sat/lan1: role=%v, esperaba raíz (%v)", got, roleRoot)
	}
	devs := l.buildDevicesWithGraph(polled2, fg2, "", memo1, now+10_000).devices
	for _, mac := range []macaddr.MAC{fgMacPi, fgMacTV} {
		if d := mustDevice(t, devs, mac.String()); d.RouterID != "base" {
			t.Errorf("%s: RouterID=%q, esperaba base", mac, d.RouterID)
		}
	}
}

// recabledAPPolled: un AP colgado del puerto apPort del gateway; pcOnAP decide
// si el PC va cableado a la lan3 del AP (true) o a la lan4 del gateway.
func recabledAPPolled(apPort string, pcOnAP bool) map[string]*routerPolled {
	gwFdb := map[macaddr.MAC]string{fgMacGW: "lan1", fgMacBase: apPort}
	apFdb := map[macaddr.MAC]string{fgMacBase: "lan1"}
	if pcOnAP {
		gwFdb[fgMacPi] = apPort
		apFdb[fgMacPi] = "lan3"
	} else {
		gwFdb[fgMacPi] = "lan4"
	}
	return map[string]*routerPolled{
		"gateway": {cfg: RouterConfig{ID: "gateway", Name: "GW", IsGateway: true}, brMac: fgMacGW, fdb: gwFdb,
			arp: map[macaddr.MAC]string{fgMacPi: "192.0.2.50"}},
		"ap": {cfg: RouterConfig{ID: "ap", Name: "AP"}, brMac: fgMacBase, fdb: apFdb},
	}
}

// TestFleetGraphDownstreamRoleExpires: el AP pasa de la lan4 a la lan2 del
// gateway y el PC que colgaba del AP se enchufa en la lan4 liberada. El rol de
// bajada de lan4 sobrevive hasta el límite de portRoleTTL; superado el TTL sin
// evidencia, lo que el gateway ve ahí vuelve a ser local y gana a la memo que
// aún sitúa el PC en el AP.
func TestFleetGraphDownstreamRoleExpires(t *testing.T) {
	polled1 := recabledAPPolled("lan4", true)
	l := NewLive(nil, nil, routersFromPolled(polled1), nil)
	const t0 = int64(1_700_000_000_000)
	runFleetGraphTick(l, polled1, t0)

	polled2 := recabledAPPolled("lan2", false)
	beforeTTL := l.buildFleetGraph(polled2, testGatewayID(l, polled2), nil, nil, t0+portRoleTTL.Milliseconds()-60_000)
	if got := beforeTTL.roles.role("gateway", "lan4"); got != roleDown {
		t.Fatalf("gateway/lan4 justo antes de portRoleTTL: role=%v, esperaba aún de bajada (%v)", got, roleDown)
	}

	afterTTL := t0 + portRoleTTL.Milliseconds() + 60_000
	devs, _ := runFleetGraphTick(l, polled2, afterTTL)
	fg := l.buildFleetGraph(polled2, testGatewayID(l, polled2), nil, nil, afterTTL)
	if got := fg.roles.role("gateway", "lan4"); got != roleLeaf {
		t.Fatalf("gateway/lan4 tras portRoleTTL: role=%v, esperaba hoja (%v)", got, roleLeaf)
	}
	if got := fg.roles.role("gateway", "lan2"); got != roleDown {
		t.Fatalf("gateway/lan2: role=%v, esperaba de bajada (%v)", got, roleDown)
	}
	if d := mustDevice(t, devs, fgMacPi.String()); d.RouterID != "gateway" {
		t.Fatalf("PC en la lan4 del gateway: RouterID=%q, esperaba gateway", d.RouterID)
	}
}

// uplinkDepths solo da profundidad a las unidades cuya cadena de uplinks
// llega al gateway; buildFleetGraph mantiene su respaldo para el resto.
func TestUplinkDepthsAnchoredOnly(t *testing.T) {
	ids := []string{"gw", "sw1", "sw2", "swX", "a", "b", "c"}
	parent := map[string]topoParent{
		"sw1": {parent: "gw"},
		"sw2": {parent: "sw1"},
		"c":   {parent: "swX"}, // cadena cortada: swX no tiene uplink
		"a":   {parent: "b"},   // ciclo a <-> b
		"b":   {parent: "a"},
	}
	got := uplinkDepths("gw", ids, parent)
	want := map[string]int{"gw": 0, "sw1": 1, "sw2": 2}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("uplinkDepths = %v, esperaba %v", got, want)
	}
	for u, w := range map[string]int{"sw2": 2, "swX": 1, "c": 2, "a": len(parent) + 1} {
		if h, _ := uplinkHops("gw", u, parent); h != w {
			t.Errorf("uplinkHops(%s) = %d, esperaba %d", u, h, w)
		}
	}
}

// Un override viejo tras recablear (base colgando de sat, cuando la física es
// gateway -> base -> sat) cierra un ciclo con el LLDP/FDB. El override baja a
// la evidencia inferida: base no toma lan3 por puerto raíz y Pi/TV siguen en
// el switch tonto de base lan3 en vez de caer al gateway.
func TestFleetGraphStaleOverrideCycle(t *testing.T) {
	polled := scenarioAPolled()
	routers := []Router{{ID: "gateway", MAC: fgMacGW}, {ID: "base", MAC: fgMacBase}, {ID: "sat", MAC: fgMacSat}}
	overrides := []TopologyOverride{{Kind: "attach", MAC: fgMacBase.String(), Parent: fgMacSat.String(), Enabled: true}}
	const now = 1_700_000_000_000
	l := NewLive(nil, nil, routersFromPolled(polled), nil)
	fg, built, _ := l.attributeDeviceSet(polled, testGatewayID(l, polled), routers, overrides, now)

	if got := fg.parent["base"].parent; got != "gateway" {
		t.Errorf("padre de base = %q, esperaba gateway (el override cierra un ciclo)", got)
	}
	if got := fg.parent["sat"].parent; got != "base" {
		t.Errorf("padre de sat = %q, esperaba base", got)
	}
	if !fg.isDownPort("base", "lan3") {
		t.Errorf("base lan3 debe ser puerto de bajada, roles = %v", fg.roles["base"])
	}

	assertDeviceAttrs(t, built.devices, map[macaddr.MAC]wantDevAttr{
		fgMacPi:     {routerID: "base", port: "lan3", attachTo: "dist-base-lan3"},
		fgMacTV:     {routerID: "base", port: "lan3", attachTo: "dist-base-lan3"},
		fgMacSatCli: {routerID: "sat", port: "lan2"},
	})
}

func TestMergeUplinks(t *testing.T) {
	tests := []struct {
		name                string
		fdb, lldp, override map[string]topoParent
		want                map[string]topoParent
		wantSrc             map[string]uplinkSource
	}{
		{
			name:     "override al mismo padre hereda port y childPort",
			fdb:      map[string]topoParent{"sat": {parent: "base", port: "lan3", childPort: "lan1"}},
			override: map[string]topoParent{"sat": {parent: "base"}},
			want:     map[string]topoParent{"sat": {parent: "base", port: "lan3", childPort: "lan1"}},
			wantSrc:  map[string]uplinkSource{"sat": uplinkSrcOverride},
		},
		{
			// El puerto lan3 es de base: no vale para gateway.
			name:     "override a otro padre no hereda el puerto",
			fdb:      map[string]topoParent{"sat": {parent: "base", port: "lan3", childPort: "lan1"}},
			override: map[string]topoParent{"sat": {parent: "gw"}},
			want:     map[string]topoParent{"sat": {parent: "gw"}},
			wantSrc:  map[string]uplinkSource{"sat": uplinkSrcOverride},
		},
		{
			name:     "override sin puerto hereda de la FDB si el LLDP apunta a otro padre",
			fdb:      map[string]topoParent{"sat": {parent: "base", port: "lan3", childPort: "lan1"}},
			lldp:     map[string]topoParent{"sat": {parent: "sw1", port: "ge5", childPort: "lan4"}},
			override: map[string]topoParent{"sat": {parent: "base"}},
			want:     map[string]topoParent{"sat": {parent: "base", port: "lan3", childPort: "lan1"}},
			wantSrc:  map[string]uplinkSource{"sat": uplinkSrcOverride},
		},
		{
			name:     "la FDB completa la boca que el LLDP del mismo padre no da",
			fdb:      map[string]topoParent{"sat": {parent: "base", port: "lan3", childPort: "lan1"}},
			lldp:     map[string]topoParent{"sat": {parent: "base", childPort: "eth0"}},
			override: map[string]topoParent{"sat": {parent: "base"}},
			want:     map[string]topoParent{"sat": {parent: "base", port: "lan3", childPort: "eth0"}},
			wantSrc:  map[string]uplinkSource{"sat": uplinkSrcOverride},
		},
		{
			name:     "override que cierra un ciclo baja al LLDP",
			fdb:      map[string]topoParent{"base": {parent: "gw", port: "lan2"}, "sat": {parent: "base", port: "lan3"}},
			lldp:     map[string]topoParent{"base": {parent: "gw", port: "lan2", childPort: "lan1"}},
			override: map[string]topoParent{"base": {parent: "sat"}},
			want: map[string]topoParent{
				"base": {parent: "gw", port: "lan2", childPort: "lan1"},
				"sat":  {parent: "base", port: "lan3"},
			},
			wantSrc: map[string]uplinkSource{
				"base": uplinkSrcLldp,
				"sat":  uplinkSrcFdb,
			},
		},
		{
			name:     "dos overrides cruzados sin más evidencia se quedan sin uplink",
			fdb:      map[string]topoParent{"sw1": {parent: "gw", port: "lan1"}},
			override: map[string]topoParent{"a": {parent: "b"}, "b": {parent: "a"}},
			want:     map[string]topoParent{"sw1": {parent: "gw", port: "lan1"}},
			wantSrc:  map[string]uplinkSource{"sw1": uplinkSrcFdb},
		},
		{
			name:     "la cola que entra en un ciclo conserva su uplink",
			override: map[string]topoParent{"a": {parent: "b"}, "b": {parent: "a"}, "c": {parent: "a"}},
			want:     map[string]topoParent{"c": {parent: "a"}},
			wantSrc:  map[string]uplinkSource{"c": uplinkSrcOverride},
		},
		{
			name:    "LLDP y FDB cerrando un ciclo: cede el LLDP",
			fdb:     map[string]topoParent{"a": {parent: "gw", port: "lan1"}, "b": {parent: "a", port: "lan2"}},
			lldp:    map[string]topoParent{"a": {parent: "b", port: "lan3"}},
			want:    map[string]topoParent{"a": {parent: "gw", port: "lan1"}, "b": {parent: "a", port: "lan2"}},
			wantSrc: map[string]uplinkSource{"a": uplinkSrcFdb, "b": uplinkSrcFdb},
		},
		{
			name:    "descarta gateway, padre vacío y autoenlace",
			fdb:     map[string]topoParent{"gw": {parent: "sw1"}, "x": {parent: ""}, "y": {parent: "y"}},
			want:    map[string]topoParent{},
			wantSrc: map[string]uplinkSource{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, gotSrc := mergeUplinks("gw", tt.fdb, tt.lldp, tt.override)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("mergeUplinks = %+v, esperaba %+v", got, tt.want)
			}
			if !reflect.DeepEqual(gotSrc, tt.wantSrc) {
				t.Errorf("fuente ganadora de mergeUplinks = %+v, esperaba %+v", gotSrc, tt.wantSrc)
			}
		})
	}
}

// Al perder todas sus fuentes varias unidades a la vez, el mapa parent encoge;
// mergeUplinks debe seguir degradando hasta que no quede ningún ciclo.
func TestMergeUplinksBreaksCycleAfterDeletions(t *testing.T) {
	fdb := map[string]topoParent{"p": {parent: "a1"}, "a1": {parent: "b"}}
	lldp := map[string]topoParent{"b": {parent: "p"}, "a10": {parent: "p"}}
	override := map[string]topoParent{"b": {parent: "p"}}
	for i := 1; i <= 10; i++ {
		id := fmt.Sprintf("a%d", i)
		override[id] = topoParent{parent: "p"}
		if i < 10 {
			lldp[id] = topoParent{parent: fmt.Sprintf("a%d", i+1)}
		}
	}
	got, gotSrc := mergeUplinks("gw", fdb, lldp, override)
	for rid := range got {
		if cyc := uplinkCycle(got, rid); cyc != nil {
			t.Fatalf("mergeUplinks dejó un ciclo %v en parent=%+v", cyc, got)
		}
	}
	want := map[string]topoParent{"p": {parent: "a1"}, "a1": {parent: "b"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("mergeUplinks = %+v, esperaba %+v", got, want)
	}
	wantSrc := map[string]uplinkSource{"p": uplinkSrcFdb, "a1": uplinkSrcFdb}
	if !reflect.DeepEqual(gotSrc, wantSrc) {
		t.Errorf("fuente ganadora de mergeUplinks = %+v, esperaba %+v", gotSrc, wantSrc)
	}
}

// #2154 con el grafo: el desempate entre hojas es por routerID, así que el
// test de upstream pasa por orden alfabético. Aquí la unidad con el puerto
// bat* va primero y aun así el cliente queda en la unidad de la boca LAN física.
func TestResolveWiredFdbSkipsBatadvBackhaul(t *testing.T) {
	clientMAC := macaddr.MustParse("10:00:00:00:00:40")
	polled := map[string]*routerPolled{
		"gw": {
			cfg:   RouterConfig{ID: "gw", IsGateway: true},
			brMac: fgMacGW,
		},
		"mx2": {
			cfg:   RouterConfig{ID: "mx2"},
			brMac: fgMacBase,
			fdb:   map[macaddr.MAC]string{clientMAC: "lan3"},
		},
		"mx1": {
			cfg:   RouterConfig{ID: "mx1"},
			brMac: fgMacSat,
			fdb:   map[macaddr.MAC]string{clientMAC: "bat0.40"},
		},
	}
	l := NewLive(nil, nil, routersFromPolled(polled), nil)
	fg := l.buildFleetGraph(polled, testGatewayID(l, polled), nil, nil, 1_700_000_000_000)
	got := resolveWiredFdb(polled, fg)
	att, ok := got[clientMAC]
	if !ok {
		t.Fatalf("falta la MAC %s en resolveWiredFdb: %+v", clientMAC, got)
	}
	want := fdbAttachment{routerID: "mx2", port: "lan3", leaf: true, depth: 1}
	if att != want {
		t.Fatalf("resolveWiredFdb[%s] = %+v, esperaba %+v", clientMAC, att, want)
	}
}

// Un cliente cableado callado a dos saltos del gateway debe conservar su memo
// hoja en el satélite aunque la unidad intermedia aún lo vea en tránsito.
func TestFleetGraphQuietLeafClientTwoHopsDown(t *testing.T) {
	const t0 = int64(1_700_000_000_000)
	l := NewLive(nil, nil, scenarioARouters(), nil)
	runFleetGraphTick(l, scenarioAPolled(), t0)

	polled2 := scenarioAPolled()
	delete(polled2["sat"].fdb, fgMacSatCli)
	devs2, _ := runFleetGraphTick(l, polled2, t0+60_000)

	assertDeviceAttrs(t, devs2, map[macaddr.MAC]wantDevAttr{
		fgMacSatCli: {routerID: "sat", port: "lan2"},
	})
}

// La corrección sticky del paso 5 debe evaluar la frescura de la memo con el
// instante del llamador y no con el reloj del sistema.
func TestFleetGraphStep5UsesCallerClock(t *testing.T) {
	const t0 = int64(1_700_000_000_000)
	polled1 := recabledAPPolled("lan4", true)
	l := NewLive(nil, nil, routersFromPolled(polled1), nil)
	runFleetGraphTick(l, polled1, t0)

	polled2 := recabledAPPolled("lan4", true)
	delete(polled2["ap"].fdb, fgMacPi)
	devs2, _ := runFleetGraphTick(l, polled2, t0+60_000)

	assertDeviceAttrs(t, devs2, map[macaddr.MAC]wantDevAttr{
		fgMacPi: {routerID: "ap", port: "lan3"},
	})
}

// Si un satélite se elimina de la flota con SetRouters, su memo sticky previa
// no debe sacar del gateway a un cliente visto solo por el gateway.
func TestFleetGraphStep5SkipsUnregisteredMemoRouter(t *testing.T) {
	const t0 = int64(1_700_000_000_000)
	l := NewLive(nil, nil, scenarioARouters(), nil)
	runFleetGraphTick(l, scenarioAPolled(), t0)

	// Se elimina sat de la flota; el cliente queda visible solo vía ARP del gateway.
	l.SetRouters([]RouterConfig{
		{ID: "gateway", Name: "Gateway", IsGateway: true},
		{ID: "base", Name: "Base"},
	})
	polled2 := map[string]*routerPolled{
		"gateway": {
			cfg:   RouterConfig{ID: "gateway", Name: "Gateway", IsGateway: true},
			brMac: fgMacGW,
			fdb:   map[macaddr.MAC]string{fgMacGW: "lan1", fgMacBase: "lan2"},
			arp:   map[macaddr.MAC]string{fgMacSatCli: "192.0.2.40"},
		},
		"base": {
			cfg:   RouterConfig{ID: "base", Name: "Base"},
			brMac: fgMacBase,
			fdb:   map[macaddr.MAC]string{fgMacGW: "lan1"},
		},
	}
	devs2, _ := runFleetGraphTick(l, polled2, t0+60_000)
	d := mustDevice(t, devs2, fgMacSatCli.String())
	if d.RouterID != "gateway" {
		t.Errorf("cliente tras borrar sat = {RouterID:%q Port:%q}, esperaba gateway", d.RouterID, d.Port)
	}
}

// Una unidad intermedia que ve al cliente por su puerto raíz tiene evidencia
// fresca de que está por encima de ella: la memo de un satélite por debajo no
// lo baja.
func TestFleetGraphStep5KeepsClientSeenOnRootPort(t *testing.T) {
	const t0 = int64(1_700_000_000_000)
	l := NewLive(nil, nil, scenarioARouters(), nil)
	runFleetGraphTick(l, scenarioAPolled(), t0)

	polled2 := scenarioAPolled()
	delete(polled2["sat"].fdb, fgMacSatCli)
	delete(polled2["gateway"].fdb, fgMacSatCli)
	polled2["base"].fdb[fgMacSatCli] = "lan1" // puerto raíz de base
	polled2["base"].arp = map[macaddr.MAC]string{fgMacSatCli: "192.0.2.40"}
	polled2["base"].arpDevs = map[macaddr.MAC]string{fgMacSatCli: "br-lan"}
	devs2, _ := runFleetGraphTick(l, polled2, t0+60_000)

	if d := mustDevice(t, devs2, fgMacSatCli.String()); d.RouterID != "base" {
		t.Errorf("cliente visto por el puerto raíz de base = {RouterID:%q Port:%q}, esperaba base", d.RouterID, d.Port)
	}
}

// Si la unidad intermedia ve al cliente por la bajada hacia OTRA rama, la memo
// del satélite de la rama vieja no lo devuelve allí.
func TestFleetGraphStep5KeepsClientOnSiblingBranch(t *testing.T) {
	const t0 = int64(1_700_000_000_000)
	macSat2 := macaddr.MustParse("AA:BB:CC:00:00:04")
	withSat2 := func() map[string]*routerPolled {
		p := scenarioAPolled()
		p["gateway"].fdb[macSat2] = "lan2"
		p["base"].fdb[macSat2] = "lan5"
		p["sat2"] = &routerPolled{
			cfg:   RouterConfig{ID: "sat2", Name: "Sat2"},
			brMac: macSat2,
			fdb:   map[macaddr.MAC]string{fgMacGW: "lan1", fgMacBase: "lan1"},
		}
		return p
	}
	l := NewLive(nil, nil, append(scenarioARouters(), RouterConfig{ID: "sat2", Name: "Sat2"}), nil)
	runFleetGraphTick(l, withSat2(), t0)

	// El cliente se recablea tras sat2 y queda callado allí: base lo ve en
	// tránsito por lan5, la bajada hacia sat2, no por lan3 (hacia sat).
	polled2 := withSat2()
	delete(polled2["sat"].fdb, fgMacSatCli)
	polled2["base"].fdb[fgMacSatCli] = "lan5"
	devs2, _ := runFleetGraphTick(l, polled2, t0+60_000)

	assertDeviceAttrs(t, devs2, map[macaddr.MAC]wantDevAttr{
		fgMacSatCli: {routerID: "base", port: "lan5"},
	})
}

// La boca de la rama se compara con los nombres del bridge: un uplink que gana
// por LLDP con otro PortDesc ("3" frente a "lan3", #1380) no impide devolver
// al satélite un cliente callado que la unidad intermedia ve en tránsito.
func TestFleetGraphStep5MatchesBranchByFdbPortName(t *testing.T) {
	const t0 = int64(1_700_000_000_000)
	withLldp := func() map[string]*routerPolled {
		p := scenarioAPolled()
		p["sat"].lldp = []LldpNeighbor{{Port: "lan1", Chassis: "Base", ChassisMac: fgMacBase, PortDesc: "3"}}
		return p
	}
	l := NewLive(nil, nil, scenarioARouters(), nil)
	runFleetGraphTick(l, withLldp(), t0)

	polled2 := withLldp()
	delete(polled2["sat"].fdb, fgMacSatCli)
	devs2, _ := runFleetGraphTick(l, polled2, t0+60_000)

	assertDeviceAttrs(t, devs2, map[macaddr.MAC]wantDevAttr{
		fgMacSatCli: {routerID: "sat", port: "lan2"},
	})
}

// SetRouters olvida las memos de FDB y de roles de puerto de un router borrado:
// si no, un cliente online seguiría renovando la memo del router borrado.
func TestSetRoutersForgetsRemovedRouterMemos(t *testing.T) {
	const t0 = int64(1_700_000_000_000)
	l := NewLive(nil, nil, scenarioARouters(), nil)
	runFleetGraphTick(l, scenarioAPolled(), t0)

	memoRouters := func() map[string]bool {
		l.mu.Lock()
		defer l.mu.Unlock()
		out := map[string]bool{}
		for _, m := range l.fdbMemo {
			out["fdb:"+m.routerID] = true
		}
		for routerID, ports := range l.portRoleMemo {
			if len(ports) > 0 {
				out["rol:"+routerID] = true
			}
		}
		return out
	}
	before := memoRouters()
	for _, k := range []string{"fdb:sat", "rol:sat", "rol:base"} {
		if !before[k] {
			t.Fatalf("el escenario debería dejar %s en las memos, hay %v", k, before)
		}
	}

	l.SetRouters([]RouterConfig{
		{ID: "gateway", Name: "Gateway", IsGateway: true},
		{ID: "base", Name: "Base"},
	})

	after := memoRouters()
	if after["fdb:sat"] || after["rol:sat"] {
		t.Errorf("las memos siguen nombrando a sat tras borrarlo: %v", after)
	}
	if !after["rol:base"] {
		t.Errorf("los roles de base deberían sobrevivir a SetRouters: %v", after)
	}
}

// Un switch gestionado no debe inferir un switch hoja en su puerto raíz
// conocido por el grafo de flota aunque la MAC del gateway caduque en su FDB.
func TestInferTopologyLeafSwitchSkipsFleetRootPort(t *testing.T) {
	const t0 = int64(1_700_000_000_000)
	gwCfg := RouterConfig{ID: "gateway", Name: "Gateway", IsGateway: true}
	swCfg := RouterConfig{ID: "sw", Name: "Switch", Type: "managed-switch"}
	l := NewLive(nil, nil, []RouterConfig{gwCfg, swCfg}, nil)

	polled1 := map[string]*routerPolled{
		"gateway": {cfg: gwCfg, brMac: fgMacGW, fdb: map[macaddr.MAC]string{fgMacBase: "lan2"}},
		"sw":      {cfg: swCfg, brMac: fgMacBase, fdb: map[macaddr.MAC]string{fgMacGW: "Port 1"}},
	}
	l.buildFleetGraph(polled1, testGatewayID(l, polled1), nil, nil, t0)

	polled2 := map[string]*routerPolled{
		"gateway": {cfg: gwCfg, brMac: fgMacGW, fdb: map[macaddr.MAC]string{fgMacBase: "lan2"}},
		"sw": {
			cfg:   swCfg,
			brMac: fgMacBase,
			fdb: map[macaddr.MAC]string{
				fgMacPi: "Port 1",
				fgMacTV: "Port 1",
			},
		},
	}
	fg := l.buildFleetGraph(polled2, testGatewayID(l, polled2), nil, nil, t0+10_000)
	if fg.roles.role("sw", "Port 1") != roleRoot {
		t.Fatalf("sw/Port 1 debería seguir marcado como puerto raíz en fg, obtuve %+v", fg.roles["sw"])
	}

	devices := []Device{
		dev(fgMacPi.String(), "gateway", "cable"),
		dev(fgMacTV.String(), "gateway", "cable"),
	}
	_, dists := inferTopologyWithGraph(polled2, devices, fg)
	for _, dn := range dists {
		if dn.RouterID == "sw" && dn.Port == "Port 1" {
			t.Errorf("no esperaba nodo inferido en el puerto raíz de sw, obtuve %+v", dn)
		}
	}
}
