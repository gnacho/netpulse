package adapters

import (
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/config"
	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/sshkey"
)

func newOverviewTestLive(t *testing.T, d *db.DB, routers []RouterConfig) (*Live, *AgentRegistry) {
	t.Helper()
	keyPath := t.TempDir() + "/id_ed25519"
	if err := sshkey.EnsureKeypair(keyPath); err != nil {
		t.Fatalf("ssh key: %v", err)
	}
	pool, err := NewSSHPool(keyPath)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	l := NewLive(&config.Config{}, d, routers, pool)
	reg := NewAgentRegistry(time.Minute)
	l.SetAgents(reg)
	return l, reg
}

// #2183: los vecinos del segmento WAN y el peer de la ruta por defecto del
// gateway que una versión anterior guardó en device_seen no pueden volver como
// fantasmas offline. Con IP de puerta de enlace WAN, ni los vecinos
// (wanIgnored, incluidos los IPv6 de #2200) ni el peer (#1791) llegan a ser
// dispositivos, así que la purga no puede depender de la marca WanSide.
func TestWanSegmentNeighbourLeavesNoGhost(t *testing.T) {
	const (
		peer      = "0C:EF:15:00:00:01" // peer de la ruta por defecto
		neighbour = "0C:EF:15:00:00:02" // otro abonado IPv4 del segmento
		neighV6   = "0C:EF:15:00:00:03" // vecino IPv6 confirmado en la boca WAN (#2200)
		lanMAC    = "AA:BB:CC:00:00:01"
		wifiMAC   = "AA:BB:CC:00:00:02" // cliente Wi-Fi con entrada ARP en la boca WAN
	)

	cases := []struct {
		name      string
		wanPort   string
		peerDev   string
		gatewayIP string   // wanInfo.Gateway
		peerIP    string   // IP del peer en el ARP
		purged    []string // MACs del segmento que se deben purgar
	}{
		// El caso del issue: DHCP sobre eth1, vecinos IPv4/IPv6 y peer en esa boca.
		{name: "vecinos en la boca WAN", wanPort: "eth1", peerDev: "eth1", gatewayIP: "203.0.113.1", peerIP: "203.0.113.1", purged: []string{peer, neighbour, neighV6}},
		// Sin IP de puerta de enlace WAN: siguen como dispositivos WanSide para
		// la topología, pero sus filas viejas del registro se purgan igual.
		{name: "sin IP de puerta de enlace WAN (WanSide)", wanPort: "eth1", peerDev: "eth1", gatewayIP: "", peerIP: "203.0.113.1", purged: []string{peer, neighbour, neighV6}},
		// PPPoE: la boca WAN es pppoe-wan y el peer no está en ella. Lo
		// absorbe #1791 por su IP, y también se purga.
		{name: "peer fuera de la boca WAN (PPPoE)", wanPort: "pppoe-wan", peerDev: "eth1", gatewayIP: "203.0.113.1", peerIP: "203.0.113.1", purged: []string{peer}},
		// La IP del peer se compara sin distinguir mayúsculas, como en el
		// bloque #1485: una IPv6 puede llegar escrita de las dos formas.
		{name: "peer IPv6 con otra capitalización", wanPort: "pppoe-wan", peerDev: "eth1", gatewayIP: "2001:DB8::1", peerIP: "2001:db8::1", purged: []string{peer}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, err := db.Open(t.TempDir())
			if err != nil {
				t.Fatalf("db.Open: %v", err)
			}
			defer d.Close()

			// Filas que dejaron versiones anteriores (first_seen=1): vecinos del
			// segmento, peer y dos clientes de la LAN que no se pueden tocar.
			for _, mac := range []string{peer, neighbour, neighV6, lanMAC, wifiMAC} {
				if _, err := d.Exec(`INSERT INTO device_seen (mac, first_seen, last_seen, name) VALUES (?, 1, 1, '')`, mac); err != nil {
					t.Fatalf("sembrar %s: %v", mac, err)
				}
			}

			gwCfg := RouterConfig{ID: "gw", Name: "Gateway", Host: "127.0.0.1", SSHPort: 1, IsGateway: true, AgentOnly: true}
			l, reg := newOverviewTestLive(t, d, []RouterConfig{gwCfg})
			reg.Ingest(&probe.Payload{
				Router:  "gw",
				Ts:      time.Now().Unix(),
				Version: "3.0.49",
				Data: probe.PayloadData{
					Wan: &probe.WanInfo{Gateway: tc.gatewayIP, Port: tc.wanPort},
					Arp: map[string]string{
						peer:      tc.peerIP,
						neighbour: "203.0.113.248",
						neighV6:   "fe80::c:efff:fe15:3",
						lanMAC:    "192.168.1.60",
						wifiMAC:   "192.168.1.61",
					},
					ArpDevs: map[string]string{
						peer:      tc.peerDev,
						neighbour: "eth1",
						neighV6:   "eth1",
						lanMAC:    "br-lan",
						wifiMAC:   tc.wanPort,
					},
					Wireless: &probe.WirelessData{
						Clients: map[string]probe.WirelessClient{
							wifiMAC: {SignalDbm: -55, Band: "5 GHz"},
						},
					},
				},
			})

			ov, err := l.GetOverview(t.Context())
			if err != nil {
				t.Fatalf("GetOverview: %v", err)
			}

			byMAC := map[string]Device{}
			for _, dev := range ov.Devices {
				byMAC[dev.MAC.String()] = dev
			}
			for _, mac := range tc.purged {
				if n := countRows(t, d, "SELECT COUNT(*) FROM device_seen WHERE mac = ?", mac); n != 0 {
					t.Errorf("%s sigue en device_seen (%d filas)", mac, n)
				}
				if dev, ok := byMAC[mac]; ok {
					if tc.gatewayIP != "" {
						t.Errorf("%s no debe aparecer en el overview: %+v", mac, dev)
					} else if !dev.Online {
						t.Errorf("%s vuelve como fantasma offline: %+v", mac, dev)
					}
				}
			}
			if tc.gatewayIP == "" {
				if dev, ok := byMAC[neighbour]; !ok || !dev.WanSide {
					t.Errorf("sin IP de gateway WAN el vecino debe seguir como WanSide para la topología: %+v", dev)
				}
			}
			// Gate negativo: los clientes de la LAN siguen presentes y con
			// first_seen=1 (noteDevicesSeen los recrearía con el timestamp nuevo
			// si la purga los hubiera borrado).
			for _, mac := range []string{lanMAC, wifiMAC} {
				if _, ok := byMAC[mac]; !ok {
					t.Errorf("cliente LAN %s ausente del overview", mac)
				}
				if n := countRows(t, d, "SELECT COUNT(*) FROM device_seen WHERE mac = ? AND first_seen = 1", mac); n != 1 {
					t.Errorf("%s es un cliente de la LAN y su fila no se toca (filas con first_seen=1: %d)", mac, n)
				}
			}
		})
	}
}

// Las clases que seguro no son clientes (IfaceMACs del equipo, sondas BLA)
// se purgan de device_seen en el overview; la MAC de una IP de gestión y el
// peer de ruta por defecto de una unidad que no es el gateway se ocultan en
// lectura sin borrar su fila.
func TestExcludedNonClientsPurgeVsReadSkip(t *testing.T) {
	const (
		selfMAC     = "AA:BB:CC:00:00:10" // interfaz propia de una unidad (#1489/#1765)
		mgmtMAC     = "AA:BB:CC:00:00:11" // MAC que responde por la IP de gestión (#1489)
		blaMAC      = "BA:BE:00:00:00:01" // sonda BATMAN loop-detect (#1818)
		foreignPeer = "0C:EF:15:00:00:20" // peer de ruta por defecto de un router no-gateway
		lanMAC      = "AA:BB:CC:00:00:30"
	)

	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer d.Close()

	for _, mac := range []string{selfMAC, mgmtMAC, blaMAC, foreignPeer, lanMAC} {
		if _, err := d.Exec(`INSERT INTO device_seen (mac, first_seen, last_seen, name) VALUES (?, 1, 1, '')`, mac); err != nil {
			t.Fatalf("sembrar %s: %v", mac, err)
		}
	}

	routers := []RouterConfig{
		{ID: "gw", Name: "Gateway", Host: "127.0.0.1", SSHPort: 1, IsGateway: true, AgentOnly: true},
		{ID: "sw", Name: "Switch", Host: "192.168.1.2", AgentOnly: true},
	}
	l, reg := newOverviewTestLive(t, d, routers)
	now := time.Now().Unix()
	reg.Ingest(&probe.Payload{
		Router:  "gw",
		Ts:      now,
		Version: "3.0.49",
		Data: probe.PayloadData{
			System: &probe.SystemData{IfaceMACs: []string{selfMAC}},
			Arp: map[string]string{
				mgmtMAC: "192.168.1.2",
				blaMAC:  "192.168.1.99",
				lanMAC:  "192.168.1.60",
			},
			ArpDevs: map[string]string{
				mgmtMAC: "br-lan",
				blaMAC:  "br-lan",
				lanMAC:  "br-lan",
			},
		},
	})
	reg.Ingest(&probe.Payload{
		Router:  "sw",
		Ts:      now,
		Version: "3.0.49",
		Data: probe.PayloadData{
			Wan: &probe.WanInfo{Gateway: "10.20.0.1"},
			Arp: map[string]string{
				foreignPeer: "10.20.0.1",
			},
		},
	})

	ov, err := l.GetOverview(t.Context())
	if err != nil {
		t.Fatalf("GetOverview: %v", err)
	}

	for _, mac := range []string{selfMAC, blaMAC} {
		if n := countRows(t, d, "SELECT COUNT(*) FROM device_seen WHERE mac = ?", mac); n != 0 {
			t.Errorf("%s debía purgarse de device_seen (%d filas)", mac, n)
		}
	}
	// La MAC de IP de gestión y el peer de una unidad no-gateway se ocultan
	// en lectura pero no se borran de device_seen.
	for _, mac := range []string{mgmtMAC, foreignPeer} {
		if n := countRows(t, d, "SELECT COUNT(*) FROM device_seen WHERE mac = ? AND first_seen = 1", mac); n != 1 {
			t.Errorf("la exclusión de solo lectura %s no debe borrarse de device_seen (filas=%d)", mac, n)
		}
	}
	if n := countRows(t, d, "SELECT COUNT(*) FROM device_seen WHERE mac = ? AND first_seen = 1", lanMAC); n != 1 {
		t.Errorf("el cliente LAN %s no debe tocarse (filas=%d)", lanMAC, n)
	}
	for _, dev := range ov.Devices {
		mac := dev.MAC.String()
		if mac == foreignPeer || mac == selfMAC || mac == mgmtMAC || mac == blaMAC {
			t.Errorf("%s no debe aparecer en el overview: %+v", dev.MAC, dev)
		}
	}
}

// GET /api/devices (GetDevices) aplica la misma purga única para las MACs del
// segmento WAN que buildOverview y oculta en lectura el peer de una unidad
// no-gateway sin borrar su fila, incluso antes de que corra GetOverview.
func TestGetDevicesPurgesWanAndHidesNonPurgeableGhosts(t *testing.T) {
	const (
		peer        = "0C:EF:15:00:00:01"
		neighbour   = "0C:EF:15:00:00:02"
		foreignPeer = "0C:EF:15:00:00:20"
		lanMAC      = "AA:BB:CC:00:00:01"
	)

	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer d.Close()

	for _, mac := range []string{peer, neighbour, foreignPeer, lanMAC} {
		if _, err := d.Exec(`INSERT INTO device_seen (mac, first_seen, last_seen, name) VALUES (?, 1, 1, '')`, mac); err != nil {
			t.Fatalf("sembrar %s: %v", mac, err)
		}
	}

	gwCfg := RouterConfig{ID: "gw", Name: "Gateway", Host: "192.168.1.1", IsGateway: true, AgentOnly: true}
	swCfg := RouterConfig{ID: "sw", Name: "Switch", Host: "192.168.1.2", AgentOnly: true}
	l := NewLive(nil, d, []RouterConfig{gwCfg, swCfg}, nil)
	l.lastPolled["gw"] = &routerPolled{
		cfg:     gwCfg,
		wanInfo: probe.WanInfo{Gateway: "203.0.113.1", Port: "eth1"},
		arp: map[macaddr.MAC]string{
			macaddr.MustParse(peer):      "203.0.113.1",
			macaddr.MustParse(neighbour): "203.0.113.248",
			macaddr.MustParse(lanMAC):    "192.168.1.60",
		},
		arpDevs: map[macaddr.MAC]string{
			macaddr.MustParse(peer):      "eth1",
			macaddr.MustParse(neighbour): "eth1",
			macaddr.MustParse(lanMAC):    "br-lan",
		},
	}
	l.lastPolled["sw"] = &routerPolled{
		cfg:     swCfg,
		wanInfo: probe.WanInfo{Gateway: "10.20.0.1"},
		arp: map[macaddr.MAC]string{
			macaddr.MustParse(foreignPeer): "10.20.0.1",
		},
	}

	devs := l.GetDevices(t.Context())
	foundLAN := false
	for _, dev := range devs {
		mac := dev.MAC.String()
		if mac == peer || mac == neighbour || mac == foreignPeer {
			t.Errorf("GetDevices devolvió una MAC excluida: %+v", dev)
		}
		if mac == lanMAC {
			foundLAN = true
		}
	}
	if !foundLAN {
		t.Fatalf("GetDevices omitió el cliente LAN %s: %+v", lanMAC, devs)
	}
	for _, mac := range []string{peer, neighbour} {
		if n := countRows(t, d, "SELECT COUNT(*) FROM device_seen WHERE mac = ?", mac); n != 0 {
			t.Errorf("GetDevices debía purgar la fila WAN %s (%d filas)", mac, n)
		}
	}
	if n := countRows(t, d, "SELECT COUNT(*) FROM device_seen WHERE mac = ? AND first_seen = 1", foreignPeer); n != 1 {
		t.Errorf("el peer no-gateway %s no debe borrarse de device_seen (%d filas)", foreignPeer, n)
	}
	if n := countRows(t, d, "SELECT COUNT(*) FROM device_seen WHERE mac = ? AND first_seen = 1", lanMAC); n != 1 {
		t.Errorf("el cliente LAN %s no debe tocarse (%d filas)", lanMAC, n)
	}
}
