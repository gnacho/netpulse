package probe

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

// #2372: el payload del agente es el contrato entre el agente, el servidor y
// los pushers. Estos golden fijan sus bytes (json.Marshal) por sabor de
// agente y documentan la forma completa; un campo renombrado en ambos lados
// a la vez rompe el test. Regenerar con: go test ./probe -run TestPayloadGolden -update-golden
var updateGolden = flag.Bool("update-golden", false, "regenerate testdata/golden payload fixtures")

func iptr(v int) *int         { return &v }
func fptr(v float64) *float64 { return &v }
func i64ptr(v int64) *int64   { return &v }

func goldenPayloads() map[string]*Payload {
	// Native full push: todo lo que manda el agente netpulse-agent en un ciclo.
	native := &Payload{
		Router:  "rt1",
		Ts:      1799999999,
		Version: "3.0.57",
	}
	native.Data = PayloadData{
		System: &SystemData{
			SysInfo: &SysInfo{
				Uptime:       86400.5,
				Load:         []float64{0.12, 0.08, 0.05},
				Timezone:     "Europe/Madrid",
				DefaultRoute: "wan",
				Kernel:       "6.12.112",
				Memory: struct {
					Total     float64 `json:"total"`
					Free      float64 `json:"free"`
					Buffered  float64 `json:"buffered"`
					Available float64 `json:"available"`
					Cached    float64 `json:"cached,omitempty"`
					Used      float64 `json:"used"`
				}{Total: 256e6, Free: 96e6, Buffered: 8e6, Available: 180e6, Cached: 40e6, Used: 112e6},
			},
			Board: &BoardInfo{
				Model:     "GL.iNet Flint 2 (GL-MT6000)",
				Hostname:  "rt1",
				System:    "OpenWrt",
				BoardName: "glinet,gl-mt6000",
				Release: struct {
					Version     string `json:"version"`
					Description string `json:"description"`
					Target      string `json:"target"`
				}{Version: "25.12.6", Description: "OpenWrt 25.12.6 r33051-f5dae5ece4", Target: "mediatek/filogic"},
			},
			CPU:           iptr(23),
			Temp:          iptr(54),
			RxBps:         fptr(84.2e6),
			TxBps:         fptr(12.6e6),
			LatencyMs:     fptr(8.1),
			LossPct:       fptr(0),
			Backhaul:      "cable",
			BridgeMAC:     "AA:BB:CC:DD:EE:01",
			IfaceMACs:     []string{"AA:BB:CC:DD:EE:01", "AA:BB:CC:DD:EE:02"},
			Tunnels:       []string{"wireguard"},
			TunnelDefault: "wg0",
		},
		Wireless: &WirelessData{
			Clients: map[string]WirelessClient{
				"11:22:33:44:55:66": {SignalDbm: -58, Band: "5 GHz", RxBytes: 123456, TxBytes: 654321, Iface: "phy1-ap0", SSID: "temiscira"},
				"77:88:99:AA:BB:CC": {SignalDbm: -71, Band: "2.4 GHz", Iface: "phy0-ap0", SSID: "temiscira"},
			},
			Radios: []Radio{
				{Name: "2.4 GHz", Channel: 6, WidthMhz: 20, PowerDbm: 20, Clients: 1, Section: "radio0", NoiseDbm: iptr(-92), BSSID: "AA:BB:CC:DD:EE:02"},
				{Name: "5 GHz", Channel: 36, WidthMhz: 80, PowerDbm: 23, Clients: 1, Section: "radio1", NoiseDbm: iptr(-95), BSSID: "AA:BB:CC:DD:EE:03"},
			},
			Scans: []ScanResult{
				{Iface: "phy1-ap0", BSSID: "DE:AD:BE:EF:00:10", SSID: "vecino", Channel: 36, Freq: 5180, Signal: -78, WidthMhz: 80},
			},
			OwnBssids: []OwnBSSID{
				{Iface: "phy0-ap0", BSSID: "AA:BB:CC:DD:EE:02", SSID: "temiscira"},
				{Iface: "phy1-ap0", BSSID: "AA:BB:CC:DD:EE:03", SSID: "temiscira"},
			},
		},
		DHCP: &DHCPData{
			Leases: []DhcpLease{
				{MAC: "11:22:33:44:55:66", IP: "192.168.1.50", Hostname: "portatil", VendorClass: "android-dhcp", ClientID: "01:11:22:33:44:55:66", LeaseExpiresAt: i64ptr(1800003600)},
			},
			Reservations: []DhcpReservation{{MAC: "AA:BB:CC:DD:EE:FF", Name: "nas", IP: "192.168.1.10"}},
		},
		FDB: &FDBData{
			MACs: map[string]string{"11:22:33:44:55:66": "lan2", "AA:BB:CC:DD:EE:FF": "lan3"},
			Ports: []EthPort{
				{ID: "lan2", Label: "LAN 2", Up: true, Speed: "1 Gbps", Iface: "lan2", RxBytes: 1000000, TxBytes: 2000000, RxBps: fptr(1200), TxBps: fptr(3400)},
				{ID: "lan3", Label: "LAN 3", Up: true, Speed: "2.5 Gbps", Iface: "lan3"},
			},
		},
		Arp:      map[string]string{"11:22:33:44:55:66": "192.168.1.50", "AA:BB:CC:DD:EE:FF": "192.168.1.10"},
		ArpDevs:  map[string]string{"11:22:33:44:55:66": "br-lan", "AA:BB:CC:DD:EE:FF": "br-lan"},
		ArpStale: []string{"AA:BB:CC:DD:EE:FF"},
		Lldp: &LldpData{
			Available: true,
			Neighbors: []LldpNeighbor{
				{Port: "lan3", ChassisMac: "D8:EC:5E:60:C7:82", Chassis: "switch-sotano", Mgmt: "192.168.1.6", Caps: []string{"Bridge", "Router"}, PortDesc: "lan1"},
			},
		},
		Wan: &WanInfo{Proto: "pppoe", Device: "pppoe-wan", IP: "84.122.1.2", Gateway: "84.122.0.1", DNS: []string{"84.122.0.2", "84.122.0.3"}, Port: "eth1"},
		MultiWan: &MultiWanInfo{
			Mode: "failover", Managed: true, Active: "wan", Primary: "wan",
			Uplinks: []WanUplink{
				{Name: "wan", Proto: "pppoe", Port: "eth1", IP: "84.122.1.2", Up: true, Active: true, Primary: true, Online: "online"},
				{Name: "5g", Proto: "dhcp", IP: "10.64.0.2", Up: true, Metered: true, Online: "online"},
			},
		},
		NetIf: map[string]IfCounters{
			"lan2": {Rx: 1000000, Tx: 2000000, RxErr: 0, TxErr: 0},
		},
	}

	// Native wireless-only event push (BuildWireless): wireless + dhcp + arp.
	nativeWireless := &Payload{Router: "rt1", Ts: 1799999999, Version: "3.0.57"}
	nativeWireless.Data = PayloadData{
		Wireless: &WirelessData{
			Clients: map[string]WirelessClient{"11:22:33:44:55:66": {SignalDbm: -60, Band: "5 GHz"}},
			Radios:  []Radio{{Name: "5 GHz", Channel: 36, WidthMhz: 80, PowerDbm: 23, Clients: 1}},
		},
		DHCP: &DHCPData{Leases: []DhcpLease{{MAC: "11:22:33:44:55:66", IP: "192.168.1.50", Hostname: "portatil"}}},
		Arp:  map[string]string{"11:22:33:44:55:66": "192.168.1.50"},
	}

	// NetGrip embedded agent: same runtime inside the panel, with its kind,
	// MQTT self-exposure and panel port.
	netgrip := &Payload{Router: "rt2", Ts: 1799999999, Version: "3.0.57", Kind: "netgrip", Interval: 30, PanelPort: 8080}
	netgrip.Data = PayloadData{
		System: &SystemData{
			Board: &BoardInfo{
				Model: "Xiaomi AX3000T", Hostname: "rt2", System: "OpenWrt", BoardName: "xiaomi,mi-router-ax3000t",
				Release: struct {
					Version     string `json:"version"`
					Description string `json:"description"`
					Target      string `json:"target"`
				}{Version: "25.12.6", Description: "OpenWrt 25.12.6 r33051-f5dae5ece4", Target: "mediatek/filogic"},
			},
			CPU: iptr(12), Temp: iptr(47), RxBps: fptr(4e6), TxBps: fptr(1e6), LatencyMs: fptr(3.4), LossPct: fptr(0),
			Backhaul: "cable", BridgeMAC: "AA:BB:CC:DD:EE:10",
		},
		MQTT: &MQTTData{Enabled: true, Node: "rt2"},
	}

	// External pusher (scraper / third-party integration): declares kind and
	// interval and reports fewer sections.
	external := &Payload{Router: "sw1", Ts: 1799999999, Version: "0.1.10", Kind: "external", Interval: 300}
	external.Data = PayloadData{
		System: &SystemData{
			Board: &BoardInfo{
				Model: "Managed Switch", Hostname: "sw1", System: "SwOS", BoardName: "",
				Release: struct {
					Version     string `json:"version"`
					Description string `json:"description"`
					Target      string `json:"target"`
				}{Version: "2.18", Description: "SwOS 2.18"},
			},
			Flash: "2 MB", FirmwareAvailable: "2.19",
		},
		Wan: &WanInfo{Proto: "dhcp", Device: "eth0", IP: "84.122.1.2", Gateway: "84.122.0.1"},
		FDB: &FDBData{MACs: map[string]string{"11:22:33:44:55:66": "port1"}, Ports: []EthPort{{ID: "port1", Label: "Port 1", Up: true, Speed: "1 Gbps"}}},
	}

	return map[string]*Payload{
		"native_full":      native,
		"native_wireless":  nativeWireless,
		"netgrip_full":     netgrip,
		"external_minimal": external,
	}
}

func TestPayloadGoldenWireFormat(t *testing.T) {
	dir := filepath.Join("testdata", "golden")
	if *updateGolden {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	for name, pl := range goldenPayloads() {
		t.Run(name, func(t *testing.T) {
			got, err := json.Marshal(pl)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			path := filepath.Join(dir, name+".json")
			if *updateGolden {
				if err := os.WriteFile(path, append(got, '\n'), 0o644); err != nil {
					t.Fatalf("write %s: %v", path, err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("leer %s: %v (regenerar con: go test ./probe -run TestPayloadGolden -update-golden)", path, err)
			}
			want = bytes.TrimSuffix(want, []byte("\n"))
			if !bytes.Equal(got, want) {
				t.Fatalf("wire format cambiado para %s:\n got: %s\nwant: %s", name, got, want)
			}
			// Roundtrip: el fixture debe volver al mismo payload y a los mismos bytes.
			var back Payload
			if err := json.Unmarshal(want, &back); err != nil {
				t.Fatalf("unmarshal %s: %v", path, err)
			}
			again, err := json.Marshal(&back)
			if err != nil {
				t.Fatalf("re-marshal: %v", err)
			}
			if !bytes.Equal(got, again) {
				t.Fatalf("roundtrip distinto para %s:\n got: %s\nback: %s", name, got, again)
			}
		})
	}
}
