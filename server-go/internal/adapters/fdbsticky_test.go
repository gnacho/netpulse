// fdbsticky_test.go — memoria pegajosa del puerto FDB (issue #656).
package adapters

import (
	"context"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/config"
)

// TestOverlayStickyFdb: las MACs recordadas (frescas) que faltan en el FDB
// actual se añaden al router correspondiente; las caducadas y las ya
// presentes no se tocan (el FDB real manda); polled no se muta.
func TestOverlayStickyFdb(t *testing.T) {
	now := int64(1_700_000_000_000)
	gwMAC := macaddr.MustParse("60:60:60:60:60:60")
	polled := map[string]*routerPolled{
		"gateway": {cfg: RouterConfig{ID: "gateway", IsGateway: true}, brMac: gwMAC,
			fdb: map[macaddr.MAC]string{gwMAC: "lan1", macaddr.MustParse("11:11:11:11:11:11"): "lan1"}},
	}
	memo := map[macaddr.MAC]fdbPortMemo{
		// fresca y ausente del FDB → se añade
		macaddr.MustParse("AA:AA:AA:AA:AA:AA"): {routerID: "gateway", port: "lan1", ts: now - 60_000},
		// caducada → fuera
		macaddr.MustParse("BB:BB:BB:BB:BB:BB"): {routerID: "gateway", port: "lan2", ts: now - fdbStickyTTL.Milliseconds() - 1},
		// ya presente con OTRA boca → el FDB real manda
		macaddr.MustParse("11:11:11:11:11:11"): {routerID: "gateway", port: "lan3", ts: now},
		// de un router que ya no existe → fuera
		macaddr.MustParse("CC:CC:CC:CC:CC:CC"): {routerID: "borrado", port: "lan1", ts: now},
	}
	out := overlayStickyFdb(polled, memo, now)

	gw := out["gateway"]
	if gw.fdb[macaddr.MustParse("AA:AA:AA:AA:AA:AA")] != "lan1" {
		t.Fatalf("la memo fresca debería añadirse: %+v", gw.fdb)
	}
	if _, ok := gw.fdb[macaddr.MustParse("BB:BB:BB:BB:BB:BB")]; ok {
		t.Fatal("la memo caducada no debería añadirse")
	}
	if gw.fdb[macaddr.MustParse("11:11:11:11:11:11")] != "lan1" {
		t.Fatalf("el FDB real manda sobre la memo: %q", gw.fdb[macaddr.MustParse("11:11:11:11:11:11")])
	}
	if _, ok := gw.fdb[macaddr.MustParse("CC:CC:CC:CC:CC:CC")]; ok {
		t.Fatal("la memo de un router inexistente no debería añadirse")
	}
	// polled original intacto (no mutación)
	if _, ok := polled["gateway"].fdb[macaddr.MustParse("AA:AA:AA:AA:AA:AA")]; ok {
		t.Fatal("overlayStickyFdb no debe mutar polled")
	}
}

// TestInferTopologyStickyKeepsSwitchAttach: un dispositivo callado (online por
// ARP, RouterID=gateway) cuya entrada FDB caducó conserva su puesto bajo el
// switch inferido de su boca gracias al overlay.
func TestInferTopologyStickyKeepsSwitchAttach(t *testing.T) {
	now := int64(1_700_000_000_000)
	gwMAC := macaddr.MustParse("60:60:60:60:60:60")
	// FDB actual: el gateway solo ve la MAC del citadel en lan1 (la del
	// marantz caducó por silencio).
	polled := map[string]*routerPolled{
		"gateway": {cfg: RouterConfig{ID: "gateway", Name: "GW", IsGateway: true}, brMac: gwMAC,
			fdb: map[macaddr.MAC]string{
				gwMAC:                                  "lan1",
				macaddr.MustParse("04:D4:C4:8B:30:A7"): "lan1",
			}},
	}
	memo := map[macaddr.MAC]fdbPortMemo{
		macaddr.MustParse("AA:BB:CC:DD:EE:FF"): {routerID: "gateway", port: "lan1", ts: now - 5*60_000},
	}
	sticky := overlayStickyFdb(polled, memo, now)

	devices := []Device{
		// marantz: online vía ARP (RouterID gateway), sin entrada FDB propia
		{ID: "aa-bb-cc-dd-ee-ff", MAC: macaddr.MustParse("AA:BB:CC:DD:EE:FF"), Name: "marantz", RouterID: "gateway", Band: "cable", Online: true},
		{ID: "04-d4-c4-8b-30-a7", MAC: macaddr.MustParse("04:D4:C4:8B:30:A7"), Name: "shield", RouterID: "gateway", Band: "cable", Online: true},
	}
	devices, dists := inferTopology(sticky, devices)

	if len(dists) == 0 || dists[0].ID != "dist-gateway-lan1" || dists[0].Kind != "inferred" {
		t.Fatalf("esperado dist-gateway-lan1 inferred, got %+v", dists)
	}
	var marantz *Device
	for i := range devices {
		if devices[i].MAC == macaddr.MustParse("AA:BB:CC:DD:EE:FF") {
			marantz = &devices[i]
		}
	}
	if marantz == nil {
		t.Fatal("marantz no encontrado")
	}
	if marantz.Port != "lan1" || marantz.AttachTo != "dist-gateway-lan1" {
		t.Fatalf("marantz debería conservar lan1/dist-gateway-lan1: port=%q attachTo=%q", marantz.Port, marantz.AttachTo)
	}
}

// TestUpdateFdbMemoRefreshAndPrune: la memo se refresca con el FDB real y las
// entradas viejas se podan.
func TestUpdateFdbMemoRefreshAndPrune(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	now := int64(1_700_000_000_000)
	l.fdbMemo[macaddr.MustParse("AA:AA:AA:AA:AA:AA")] = fdbPortMemo{routerID: "gateway", port: "lan1", ts: now - fdbStickyTTL.Milliseconds() - 5_000}
	polled := map[string]*routerPolled{
		"gateway": {cfg: RouterConfig{ID: "gateway"}, fdb: map[macaddr.MAC]string{macaddr.MustParse("BB:BB:BB:BB:BB:BB"): "lan2"}},
	}
	memo := l.updateFdbMemo(polled, now)
	if _, ok := memo[macaddr.MustParse("AA:AA:AA:AA:AA:AA")]; ok {
		t.Fatal("la entrada caducada debería podarse")
	}
	if m, ok := memo[macaddr.MustParse("BB:BB:BB:BB:BB:BB")]; !ok || m.port != "lan2" || m.routerID != "gateway" {
		t.Fatalf("la entrada fresca debería estar: %+v", memo)
	}
}

// TestUpdateFdbMemoIgnoresUplinkSightings (#678): la memo solo guarda bocas
// LOCALES; una observación en la boca que aprende la MAC de bridge de otro
// router (uplink = tránsito) no se memoriza ni pisa una observación local.
func TestUpdateFdbMemoIgnoresUplinkSightings(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	now := int64(1_700_000_000_000)
	gwMAC := macaddr.MustParse("60:60:60:60:60:60")
	apMAC := macaddr.MustParse("AA:AA:AA:AA:AA:AA")
	cliMAC := macaddr.MustParse("44:44:44:44:44:44")
	polled := map[string]*routerPolled{
		"gateway": {cfg: RouterConfig{ID: "gateway", IsGateway: true}, brMac: gwMAC,
			fdb: map[macaddr.MAC]string{
				gwMAC:  "lan1", // bridge propio
				apMAC:  "lan1", // bridge del AP → lan1 = uplink (infra)
				cliMAC: "lan1", // cliente del AP, visto en tránsito
			}},
		"ap": {cfg: RouterConfig{ID: "ap"}, brMac: apMAC,
			fdb: map[macaddr.MAC]string{
				apMAC:  "lan1",
				cliMAC: "lan3", // boca LOCAL del AP
			}},
	}
	memo := l.updateFdbMemo(polled, now)
	if m, ok := memo[cliMAC]; !ok || m.routerID != "ap" || m.port != "lan3" {
		t.Fatalf("la boca local del AP debe ganar en la memo: %+v", memo[cliMAC])
	}
	// La MAC de bridge del AP en lan1 del gateway no debe memorizarse como cliente.
	if _, ok := memo[apMAC]; ok {
		t.Fatalf("la MAC de bridge no debería estar en la memo: %+v", memo)
	}
}

// TestBuildDevicesStickySatelliteAttribution (#678): un dispositivo callado que
// este tick solo aparece por ARP (atribuido al gateway por orden alfabético)
// recupera el satélite donde la memo lo vio por última vez en una boca local.
func TestBuildDevicesStickySatelliteAttribution(t *testing.T) {
	l := NewLive(nil, nil, []RouterConfig{
		{ID: "gateway", Name: "GW", IsGateway: true},
		{ID: "ap", Name: "Luizjana2"},
	}, nil)
	now := time.Now().UnixMilli()
	gwMAC := macaddr.MustParse("60:60:60:60:60:60")
	apMAC := macaddr.MustParse("AA:AA:AA:AA:AA:AA")
	cliMAC := macaddr.MustParse("44:44:44:44:44:44")
	l.fdbMemo[cliMAC] = fdbPortMemo{routerID: "ap", port: "lan3", ts: now}
	polled := map[string]*routerPolled{
		"gateway": {cfg: RouterConfig{ID: "gateway", IsGateway: true}, brMac: gwMAC,
			fdb: map[macaddr.MAC]string{gwMAC: "lan1", apMAC: "lan1"},
			arp: map[macaddr.MAC]string{cliMAC: "192.168.13.123"}},
		"ap": {cfg: RouterConfig{ID: "ap", Name: "Luizjana2"}, brMac: apMAC,
			fdb: map[macaddr.MAC]string{apMAC: "lan1"}},
	}
	devs := l.buildDevices(polled, "")
	if d := mustDevice(t, devs, "44:44:44:44:44:44"); d.RouterID != "ap" {
		t.Fatalf("RouterID=%q (want ap por la memo sticky)", d.RouterID)
	}
}

// TestBuildDevicesGatewayLocalWinsOverSticky (#678): si el gateway ve el
// dispositivo en una boca NO-uplink, esa evidencia fresca manda sobre la memo.
func TestBuildDevicesGatewayLocalWinsOverSticky(t *testing.T) {
	l := NewLive(nil, nil, []RouterConfig{
		{ID: "gateway", Name: "GW", IsGateway: true},
		{ID: "ap", Name: "AP"},
	}, nil)
	now := time.Now().UnixMilli()
	gwMAC := macaddr.MustParse("60:60:60:60:60:60")
	apMAC := macaddr.MustParse("AA:AA:AA:AA:AA:AA")
	cliMAC := macaddr.MustParse("44:44:44:44:44:44")
	l.fdbMemo[cliMAC] = fdbPortMemo{routerID: "ap", port: "lan3", ts: now}
	polled := map[string]*routerPolled{
		"gateway": {cfg: RouterConfig{ID: "gateway", IsGateway: true}, brMac: gwMAC,
			fdb: map[macaddr.MAC]string{
				gwMAC:  "lan1",
				cliMAC: "lan4", // boca local del gateway (no infra)
			}},
		"ap": {cfg: RouterConfig{ID: "ap"}, brMac: apMAC,
			fdb: map[macaddr.MAC]string{apMAC: "lan1"}},
	}
	devs := l.buildDevices(polled, "")
	if d := mustDevice(t, devs, "44:44:44:44:44:44"); d.RouterID != "gateway" {
		t.Fatalf("RouterID=%q (want gateway: boca local fresca manda)", d.RouterID)
	}
}

// El detalle de un router debe conservar la boca de un cliente callado, como
// hace el overview.
func TestGetRouterDetailKeepsQuietClientPort(t *testing.T) {
	cfg := RouterConfig{ID: "gw", Name: "Gateway", Host: "192.0.2.1", IsGateway: true}
	l := NewLive(&config.Config{}, nil, []RouterConfig{cfg}, noSSHPool())
	cli := macaddr.MustParse("10:00:00:00:00:11")
	poll := func(fdb map[macaddr.MAC]string) *routerPolled {
		return &routerPolled{cfg: cfg, fdb: fdb, arp: map[macaddr.MAC]string{cli: "192.0.2.20"}}
	}
	l.lastPolled = map[string]*routerPolled{"gw": poll(map[macaddr.MAC]string{cli: "lan1"})}
	l.attributedDevices()

	l.lastPolled = map[string]*routerPolled{"gw": poll(map[macaddr.MAC]string{})}
	det, err := l.GetRouterDetail(context.Background(), "gw")
	if err != nil || det == nil {
		t.Fatalf("GetRouterDetail: det=%v err=%v", det, err)
	}
	if len(det.Clients) != 1 || det.Clients[0].Port != "lan1" {
		t.Errorf("det.Clients = %+v, esperaba el cliente callado en lan1", det.Clients)
	}
}
