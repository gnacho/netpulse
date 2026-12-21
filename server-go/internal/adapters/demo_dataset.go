// demo_dataset.go — Dataset demo canónico COMPLETO (port literal de
// server/src/demo/dataset.js, SPEC §7.1): 4 routers, WAN, trafficByRange,
// health score, AdGuard, WireGuard, alertas, los 65 dispositivos (canon +
// adicionales + fixtures topología v5, sparklines deterministas con el LCG),
// routerExtras, perfSeries, WAN_LATENCY_24H, adguardSeries24h, wgPeerExtras
// y WG_TOTALS_30D. Cada llamada a los builders devuelve estructuras NUEVAS
// (el adapter muta su copia con el random walk; el canon no se toca).
// SPEC-CANON (fase 6): D1 switch gestionado = Device + distnode managed;
// D3 una sola identidad por ID; D4 puertos del gateway; D5 totales
// DERIVADOS del dataset (deviceTotalsOf / onlineClientsOf), no literales.
// SPEC-65 D65-2: Device.Infra sellado en el canon (pve=hypervisor, sus
// CTs/VMs=ct, switch-netgear=managed-switch).
// ALERTAS BILINGÜES (issue #239): el canon de alertas guarda title/description
// en es/en (canonAlertSpecs). El seed de NewDemo sirve EN, el idioma canónico
// (#1014; sin contexto de
// petición); localizedCanonAlerts(lang) permite servir la lengua activa cuando
// el handler la propague.
//
//go:generate go run ../../cmd/gen-demo-canon
package adapters

import (
	"fmt"
	"math"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/alerts"
)

func iptr(v int) *int { return &v }

// ---------------------------------------------------------------------------
// Routers / WAN / tráfico / health / AdGuard / WireGuard / alertas (canon)
// ---------------------------------------------------------------------------

// canonRouters: SPEC-CANON D5 — Clients es el recuento real de clientes
// ONLINE por router del dataset (NewDemo lo re-deriva con onlineClientsOf;
// estos literales solo documentan el canon y deben coincidir con él).
func canonRouters() []Router {
	return []Router{
		{ID: "flint2", Name: "Gateway", Model: "GL.iNet Flint 2 (GL-MT6000)", ModelShort: "GL.iNet Flint 2",
			Role: "Gateway principal", RoleBadge: "Principal", IP: "192.168.8.1", Status: "online",
			// #2269/#2472: la flota del canon está repartida en dos sitios. Los
			// cuatro de casa comparten "Casa"; el quinto vive en otro sitio y se
			// llega a él por el túnel, que es lo que #2439 dibuja como arista.
			Site: "Casa",
			// LanSubnet solo en quien ENRUTA su LAN: los APs son bridge y
			// declararla en ellos marcaría la subred como compartida (#2270).
			LanSubnet: "192.168.8.0/24",
			Health:    98, CPU: iptr(23), RAM: iptr(41), Temp: iptr(54), Uptime: "32d 14h", Clients: 26,
			Backhaul: "cable",
			// #2343: dos conexiones a Internet (la fibra activa y un 5G de
			// respaldo en espera) para que el mapa enseñe el WAN de respaldo.
			MultiWan: &MultiWanInfo{
				Mode: "failover", Managed: true, Active: "wan", Primary: "wan",
				Uplinks: []WanUplink{
					{Name: "wan", Proto: "pppoe", Port: "eth1", IP: "84.122.x.x", Up: true, Active: true, Primary: true, Online: "online"},
					{Name: "5g", Proto: "dhcp", IP: "10.64.0.2", Up: true, Metered: true, Online: "online"},
				},
			},
			Sparkline: []float64{8, 6, 5, 5, 6, 9, 18, 32, 41, 38, 35, 44, 52, 48, 45, 55, 68, 84, 96, 120, 150, 110, 84, 40}},
		{ID: "living", Name: "Salón", Model: "OpenWrt AP (Xiaomi AX3000T)", ModelShort: "Xiaomi AX3000T",
			Role: "Punto de acceso", RoleBadge: "AP", IP: "192.168.8.2", Status: "online",
			Site:   "Casa",
			Health: 95, CPU: iptr(12), RAM: iptr(38), Temp: iptr(47), Uptime: "32d 14h", Clients: 20,
			Backhaul: "cable",
			// Uplink cableado al gateway identificado por LLDP (sufijo "· LLDP")
			Lldp:      &LldpInfo{Chassis: "Flint 2", Mgmt: "192.168.8.1", Caps: "Bridge, Router", PortDesc: "lan1"},
			Sparkline: []float64{4, 3, 3, 2, 3, 5, 10, 22, 28, 26, 24, 30, 38, 35, 33, 42, 55, 72, 88, 105, 132, 92, 61, 28}},
		{ID: "estudio", Name: "Estudio", Model: "OpenWrt (NanoPi R4S)", ModelShort: "NanoPi R4S",
			Role: "AP + switch", RoleBadge: "AP", IP: "192.168.8.3", Status: "online",
			Site:   "Casa",
			Health: 92, CPU: iptr(18), RAM: iptr(44), Temp: iptr(51), Uptime: "11d 3h", Clients: 8,
			Backhaul: "cable",
			// Uplink cableado al gateway identificado por LLDP (sufijo "· LLDP")
			Lldp:      &LldpInfo{Chassis: "Flint 2", Mgmt: "192.168.8.1", Caps: "Bridge, Router", PortDesc: "lan2"},
			Sparkline: []float64{2, 2, 1, 1, 2, 4, 8, 15, 22, 25, 24, 22, 26, 24, 21, 24, 28, 31, 29, 24, 18, 12, 8, 4}},
		// Patio: único AP con uplink inalámbrico del dataset (backhaul "wifi").
		{ID: "patio", Name: "Patio", Model: "OpenWrt (TP-Link EAP225)", ModelShort: "TP-Link EAP225",
			Role: "AP exterior", RoleBadge: "AP", IP: "192.168.8.4", Status: "warn",
			Site:   "Casa",
			Health: 68, CPU: iptr(31), RAM: iptr(57), Temp: iptr(71), Uptime: "4d 2h", Clients: 5, HotMetric: "temp",
			Backhaul:  "wifi",
			Sparkline: []float64{1, 1, 1, 1, 1, 2, 3, 5, 7, 8, 8, 9, 10, 9, 8, 9, 11, 12, 13, 12, 9, 6, 4, 2}},
		// #2472: la unidad del segundo sitio. Es el gateway DE SU sitio
		// (RoleBadge "Principal", su propia LAN), y hasta aquí no llega por un
		// cable sino por el túnel WireGuard "Casa familia": su LanSubnet es la
		// red que ese peer enruta, que es como matchSitePeers empareja los dos
		// extremos. Sin ella, toda la cadena #2461 -> #2468 -> #2439 era
		// indemostrable en la demo.
		{ID: "familia", Name: "Casa familia", Model: "GL.iNet Beryl AX (GL-MT3000)", ModelShort: "GL.iNet Beryl AX",
			Role: "Gateway del sitio", RoleBadge: "Principal", IP: "192.168.20.1", Status: "online",
			Health: 91, CPU: iptr(16), RAM: iptr(39), Temp: iptr(49), Uptime: "19d 7h", Clients: 3,
			Backhaul: "cable",
			Site:     "Casa familia", LanSubnet: "192.168.20.0/24",
			Sparkline: []float64{3, 2, 2, 2, 3, 4, 6, 9, 12, 14, 13, 12, 15, 17, 16, 14, 18, 22, 26, 24, 19, 13, 8, 5}},
	}
}

func canonWAN() WAN {
	return WAN{
		Plan: "600/600 Mbps", DownMbps: 84.2, UpMbps: 12.6, LatencyMs: 8, LossPct: 0,
		PublicIP: "84.122.x.x", Isp: "Digi", PeakTodayMbps: 412, PeakTodayTime: "21:14",
		AvgDownMbps: 61, Total24h: 1.32e12,
		// #2047: el resumen por rango de la demo, coherente con sus series
		// (pico mayor cuanto más larga la ventana, total proporcional).
		RangeStats: map[string]WANRangeStat{
			"1h":  {PeakMbps: 118, AvgMbps: 74, TotalBytes: 33.3e9, Samples: 60},
			"24h": {PeakMbps: 412, AvgMbps: 61, TotalBytes: 1.32e12, Samples: 1440},
			"7d":  {PeakMbps: 486, AvgMbps: 58, TotalBytes: 8.8e12, Samples: 10080},
			"30d": {PeakMbps: 512, AvgMbps: 55, TotalBytes: 35.6e12, Samples: 43200},
		},
	}
}

func tp(t string, down, up float64) TrafficPoint { return TrafficPoint{T: t, Down: down, Up: up} }

func canonTraffic() TrafficByRange {
	return TrafficByRange{
		H1: []TrafficPoint{
			tp("21:30", 68, 9), tp("21:33", 74, 10), tp("21:36", 81, 11), tp("21:39", 92, 12),
			tp("21:42", 88, 10), tp("21:45", 96, 13), tp("21:48", 104, 14), tp("21:51", 98, 12),
			tp("21:54", 90, 11), tp("21:57", 86, 10), tp("22:00", 82, 11), tp("22:03", 78, 12),
			tp("22:06", 84, 13), tp("22:09", 91, 14), tp("22:12", 88, 12), tp("22:15", 84, 11),
			tp("22:18", 80, 10), tp("22:21", 83, 12), tp("22:24", 86, 13), tp("22:27", 84, 12.6),
		},
		H24: []TrafficPoint{
			tp("00", 42, 8), tp("01", 28, 6), tp("02", 15, 5), tp("03", 9, 4),
			tp("04", 7, 4), tp("05", 8, 5), tp("06", 14, 6), tp("07", 32, 9),
			tp("08", 58, 14), tp("09", 74, 18), tp("10", 88, 21), tp("11", 96, 24),
			tp("12", 112, 26), tp("13", 124, 28), tp("14", 118, 25), tp("15", 132, 27),
			tp("16", 148, 30), tp("17", 176, 34), tp("18", 224, 42), tp("19", 298, 55),
			tp("20", 356, 71), tp("21", 412, 96), tp("22", 284, 48), tp("23", 122, 21),
		},
		D7: []TrafficPoint{
			tp("Lun", 61, 12), tp("Mar", 58, 11), tp("Mié", 64, 13), tp("Jue", 71, 15),
			tp("Vie", 88, 19), tp("Sáb", 96, 22), tp("Dom", 84, 18),
		},
		D30: []TrafficPoint{
			tp("1", 54, 10), tp("4", 58, 11), tp("7", 62, 12), tp("10", 57, 11),
			tp("13", 66, 13), tp("16", 72, 15), tp("19", 68, 14), tp("22", 75, 16),
			tp("25", 81, 18), tp("28", 78, 17), tp("30", 84, 19),
		},
	}
}

func canonHealthScore() HealthScore {
	return HealthScore{
		Score: 92, Label: "Excelente", Caption: "Puntuación de salud de la red",
		Note: "Penalizado por la temperatura del Patio.",
		Breakdown: []HealthDelta{
			{Label: "temp. Patio", Delta: -4},
			{Label: "cobertura Patio", Delta: -2},
			{Label: "canal 2.4 GHz congestionado", Delta: -2},
		},
		Subscores: []Subscore{
			{Key: "wan", Label: "WAN", Score: 98},
			{Key: "wifi", Label: "WiFi", Score: 88},
			{Key: "infra", Label: "Infra", Score: 92},
			{Key: "services", Label: "Servicios", Score: 100},
		},
	}
}

func canonAdguard() AdGuardStats {
	return AdGuardStats{
		Scheme: "http", Host: "192.168.8.1", Port: 3000, Status: "active",
		Queries24h: 84312, Blocked24h: 15687, BlockedPct: 18.6, TrackersBlocked: 9204,
		// ClientsTotal = IDs únicos del dataset (D5; NewDemo lo re-deriva).
		DNSLatencyMs: 14, ClientsUsing: 60, ClientsTotal: 65,
		TopBlocked: []TopBlocked{
			{Domain: "graph.facebook.com", Count: 1204},
			{Domain: "adservice.google.com", Count: 986},
			{Domain: "metrics.icloud.com", Count: 731},
			{Domain: "telemetry.nvidia.com", Count: 512},
			{Domain: "ads.tiktok.com", Count: 448},
		},
		FilterLists: 6, Rules: 218442,
	}
}

func canonWireguard() WireGuardStats {
	stats := WireGuardStats{
		Interface: "wg0", Subnet: "10.0.0.1/24", Status: "active",
		// RouterID: WireGuard se sondea en el gateway, y matchSitePeers lo
		// necesita para no pintar un túnel de una unidad a sí misma.
		RouterID: "flint2",
		// Key: identificador estable del peer (#1441). En el demo son ids sintéticos
		// legibles para no parecer secretos ante el escáner (gitleaks).
		// Urgent: el túnel site-to-site es el único que avisa si se cae; los
		// portátiles y móviles son rutina (el resto, false).
		Peers: []WGPeer{
			{ID: "pixel-8-pro", Key: "demo-pixel-8-pro", Name: "Pixel 8 Pro", Type: "movil", TunnelIP: "10.0.0.2", Active: true, LastHandshake: "hace 38 s", Rx: "1,2 GB", Tx: "214 MB"},
			{ID: "macbook-air", Key: "demo-macbook-air", Name: "MacBook Air", Type: "portatil", TunnelIP: "10.0.0.3", Active: true, LastHandshake: "hace 1 min", Rx: "640 MB", Tx: "88 MB"},
			{ID: "ipad-air", Key: "demo-ipad-air", Name: "iPad Air", Type: "tablet", TunnelIP: "10.0.0.4", Active: false, LastHandshake: "hace 2 días", Rx: "3,1 GB", Tx: "402 MB"},
			{ID: "portatil-trabajo", Key: "demo-portatil-trabajo", Name: "Portátil trabajo", Type: "portatil", TunnelIP: "10.0.0.5", Active: false, LastHandshake: "hace 6 h", Rx: "812 MB", Tx: "121 MB"},
			// #2472: el túnel de sitio está EN PIE y enruta la LAN de la unidad
			// remota. Estaba caído hace nueve días, lo que dejaba la mitad
			// interesante sin enseñar: con el túnel roto no hay datos del otro
			// lado que dibujar. Las caídas las siguen demostrando los dos peers
			// de cliente que sí están caídos.
			{ID: "casa-familia", Key: "demo-casa-familia", Name: "Casa familia", Type: "sitio", TunnelIP: "10.0.0.6", Active: true, LastHandshake: "hace 24 s", Rx: "12 GB", Tx: "4,2 GB", Urgent: true,
				Networks: []string{"192.168.20.0/24"}},
		},
	}
	// El id de la unidad al otro extremo NO se escribe a mano: lo resuelve la
	// MISMA función que en producción, así que si el casado se rompe, la demo
	// se rompe con él en vez de seguir enseñando un enlace que ya no se infiere.
	matchSitePeers(&stats, canonRouters())
	return stats
}

// alertText: pareja de textos de una alerta demo en es/en (issue #239). El
// canon de alertas es bilingüe; la lengua se elige al construir el evento.
type alertText struct {
	Es string
	En string
}

// alertSpec describe una alerta canónica con textos bilingües. tsOffset es el
// escalonado hacia atrás desde now ("hace 12 min" → now-720, ...).
type alertSpec struct {
	id, category, severity, routerID string
	urgent, read                     bool
	tsOffset                         int64
	title, description               alertText
	time                             string
}

// canonAlertSpecs: las 5 alertas canónicas (SPEC-ALERTAS §1 y §5), con title/
// description en es/en. Time es el string legado de display.
var canonAlertSpecs = []alertSpec{
	{
		id: "alert-temp-patio", category: alerts.CatRouter, severity: "warn", routerID: "patio",
		urgent: true, tsOffset: 12 * 60, time: "hace 12 min",
		title:       alertText{Es: "Temperatura alta en Patio", En: "High temperature on Patio"},
		description: alertText{Es: "71 °C, por encima del umbral (65 °C)", En: "71 °C, above the threshold (65 °C)"},
	},
	{
		id: "alert-firmware-estudio", category: alerts.CatSystem, severity: "warn", routerID: "estudio",
		tsOffset: 3 * 3600, time: "hace 3 h",
		title:       alertText{Es: "Firmware disponible", En: "Firmware available"},
		description: alertText{Es: "OpenWrt 24.10.1 para Estudio", En: "OpenWrt 24.10.1 for Study"},
	},
	{
		id: "alert-nuevo-tab", category: alerts.CatClients, severity: "info", routerID: "living",
		read: true, tsOffset: 26 * 60, time: "hace 26 min",
		title:       alertText{Es: "Nuevo dispositivo", En: "New device"},
		description: alertText{Es: "'Galaxy Tab S9' se ha unido a Salón", En: "'Galaxy Tab S9' joined Living Room"},
	},
	{
		id: "alert-handshake-wg", category: alerts.CatVPN, severity: "info", routerID: "flint2",
		read: true, tsOffset: 38, time: "hace 38 s",
		title:       alertText{Es: "Handshake WireGuard", En: "WireGuard handshake"},
		description: alertText{Es: "Pixel 8 Pro conectado desde 5.224.x.x", En: "Pixel 8 Pro connected from 5.224.x.x"},
	},
	{
		id: "alert-backup-adguard", category: alerts.CatSystem, severity: "ok", routerID: "flint2",
		read: true, tsOffset: 24 * 3600, time: "hace 1 día",
		title:       alertText{Es: "Copia de AdGuard completada", En: "AdGuard backup completed"},
		description: alertText{Es: "Configuración y listas respaldadas en el NAS", En: "Configuration and lists backed up to the NAS"},
	},
}

// pickText selecciona el texto de una alerta por lengua ("es" → español,
// cualquier otra → inglés).
func pickText(t alertText, lang string) string {
	if lang == "es" {
		return t.Es
	}
	return t.En
}

// buildCanonAlerts construye las 5 alertas canónicas en la lengua dada. Los
// Ts son unix SEGUNDOS escalonados en coherencia con el string legado
// ("hace 38 s" → now-38, "hace 12 min" → now-720, ...).
func buildCanonAlerts(lang string) []AlertEvent {
	now := time.Now().Unix()
	out := make([]AlertEvent, 0, len(canonAlertSpecs))
	for _, s := range canonAlertSpecs {
		out = append(out, AlertEvent{
			ID: s.id, Category: s.category, Urgent: s.urgent, Severity: s.severity,
			Title: pickText(s.title, lang), Description: pickText(s.description, lang),
			Time: s.time, Ts: now - s.tsOffset, Read: s.read, RouterID: s.routerID,
		})
	}
	return out
}

// canonAlerts: las 5 alertas canónicas (SPEC-ALERTAS §1 y §5) en inglés, el
// idioma canónico de las alertas desde #1014. El seed corre en NewDemo sin
// contexto de petición, por eso el canon sirve EN; la localización por lengua
// de la petición se puede conectar pasando la lengua a localizedCanonAlerts
// desde el handler (issue #239).
func canonAlerts() []AlertEvent {
	return buildCanonAlerts("en")
}

// localizedCanonAlerts: alertas canónicas en la lengua de la petición ("es" →
// español, resto → inglés). Punto de entrada para localizar el dataset demo
// server-side cuando el handler propague la lengua (issue #239).
func localizedCanonAlerts(lang string) []AlertEvent {
	return buildCanonAlerts(lang)
}

// ---------------------------------------------------------------------------
// Dispositivos: sparkline determinista (mismo LCG que devices-data.ts) y
// helpers extra()/bulb() del dataset.js
// ---------------------------------------------------------------------------

// spark replica spark(seed, base, spread) de dataset.js: LCG
// s = (s*9301 + 49297) % 233280, 12 puntos, el último es `base`.
func spark(seed int, base, spread float64) []float64 {
	s := seed
	out := make([]float64, 0, 12)
	for i := 0; i < 12; i++ {
		s = (s*9301 + 49297) % 233280
		r := float64(s) / 233280
		v := base + (r-0.45)*spread
		v = math.Round(v*100) / 100 // toFixed(2)
		if v < 0 {
			v = 0
		}
		out = append(out, v)
	}
	out[len(out)-1] = base
	return out
}

// devExtra replica extra(spec): sparkline vacío ([]) si offline.
func devExtra(d Device, seed int, spread float64) Device {
	if d.Online {
		if spread == 0 {
			spread = d.TrafficMbps * 0.8
		}
		d.Sparkline = spark(seed, d.TrafficMbps, spread)
	} else {
		d.Sparkline = []float64{}
	}
	return d
}

// bulb replica bulb(n, name, ip, mac, dbm) del dataset.js.
func bulb(n int, name, ip, mac string, dbm int) Device {
	return Device{
		ID: fmt.Sprintf("bombilla-%d", n), Name: name, Type: "iot", Manufacturer: "Ikea Trådfri",
		IP: ip, MAC: macaddr.MustParse(mac), RouterID: "living", Band: "2.4 GHz", SignalDbm: iptr(dbm),
		TrafficMbps: 0, Online: true, Sparkline: spark(40+n, 0.005, 0.02),
		Hostname: fmt.Sprintf("tradfri-%d", n), DHCPLease: "renueva en 12 h 0 min", FirstSeenMs: seenDaysAgo(280), LastSeenMs: demoSeenBaseMs,
		Traffic24hRx: "4 MB", Traffic24hTx: "1 MB", Adguard: boolp(true), Group: "iot",
	}
}

// canonDevices son los 10 destacados (el agregado bombillas-ikea NO está:
// se expande en 6 bulb()), ya fusionados con CANON_DETAILS.
func canonDevices() []Device {
	return []Device{
		{ID: "imac-salon", Name: "iMac Salón", Type: "ordenador", Manufacturer: "Apple",
			IP: "192.168.8.21", MAC: macaddr.MustParse("A4:83:E7:21:0B:3C"), RouterID: "living", Band: "5 GHz",
			SignalDbm: iptr(-48), TrafficMbps: 32.4, Online: true,
			Sparkline: []float64{12, 15, 18, 22, 26, 30, 34, 32, 28, 30, 32, 31},
			Hostname:  "imac-de-marc", DHCPLease: "IP fija (reserva)", FirstSeenMs: seenDaysAgo(320), LastSeenMs: demoSeenBaseMs,
			Traffic24hRx: "38 GB", Traffic24hTx: "2,1 GB", Adguard: boolp(true), Group: "ordenadores"},
		{ID: "tv-samsung", Name: "TV Samsung", Type: "tv", Manufacturer: "Samsung",
			IP: "192.168.8.34", MAC: macaddr.MustParse("8C:EA:48:5D:2F:91"), RouterID: "living", Band: "5 GHz",
			SignalDbm: iptr(-52), TrafficMbps: 18.1, Online: true,
			Sparkline: []float64{8, 10, 14, 16, 18, 20, 19, 18, 17, 18, 18, 18},
			Hostname:  "samsung-tv-salon", DHCPLease: "renueva en 7 h 48 min", FirstSeenMs: seenDaysAgo(290), LastSeenMs: demoSeenBaseMs,
			Traffic24hRx: "54 GB", Traffic24hTx: "1,2 GB", Adguard: boolp(true), Group: "tv"},
		{ID: "pixel-8-pro", Name: "Pixel 8 Pro", Type: "movil", Manufacturer: "Google",
			IP: "192.168.8.45", MAC: macaddr.MustParse("F2:6D:19:A8:44:C2"), RouterID: "flint2", Band: "5 GHz",
			SignalDbm: iptr(-41), TrafficMbps: 6.2, Online: true,
			Sparkline: []float64{3, 4, 5, 7, 6, 8, 6, 5, 7, 6, 6, 6},
			Hostname:  "pixel-8-pro", DHCPLease: "renueva en 9 h 12 min", FirstSeenMs: seenDaysAgo(214), LastSeenMs: demoSeenBaseMs,
			Traffic24hRx: "4,2 GB", Traffic24hTx: "310 MB", Adguard: boolp(true), Group: "moviles"},
		{ID: "macbook-air", Name: "MacBook Air", Type: "portatil", Manufacturer: "Apple",
			IP: "192.168.8.23", MAC: macaddr.MustParse("3C:22:FB:71:9E:05"), RouterID: "estudio", Band: "5 GHz",
			SignalDbm: iptr(-45), TrafficMbps: 4.8, Online: true,
			Sparkline: []float64{2, 3, 4, 5, 5, 6, 5, 4, 5, 5, 5, 5},
			Hostname:  "macbook-air-de-ana", DHCPLease: "renueva en 5 h 31 min", FirstSeenMs: seenDaysAgo(260), LastSeenMs: demoSeenBaseMs,
			Traffic24hRx: "18 GB", Traffic24hTx: "2,2 GB", Adguard: boolp(true), Group: "ordenadores"},
		{ID: "ps5", Name: "PS5", Type: "consola", Manufacturer: "Sony",
			IP: "192.168.8.31", MAC: macaddr.MustParse("78:C8:81:0A:6B:D4"), RouterID: "living", Band: "cable",
			SignalDbm: nil, TrafficMbps: 12.7, Online: true, Port: "lan1",
			Sparkline: []float64{4, 6, 8, 10, 12, 14, 13, 12, 13, 12, 13, 13},
			Hostname:  "ps5-salon", DHCPLease: "IP fija (reserva)", FirstSeenMs: seenDaysAgo(300), LastSeenMs: demoSeenBaseMs,
			Traffic24hRx: "92 GB", Traffic24hTx: "4,8 GB", Adguard: boolp(true), Group: "tv"},
		{ID: "robot-aspirador", Name: "Robot aspirador", Type: "iot", Manufacturer: "Roborock",
			IP: "192.168.8.61", MAC: macaddr.MustParse("B0:4A:39:2E:77:10"), RouterID: "patio", Band: "2.4 GHz",
			SignalDbm: iptr(-67), TrafficMbps: 0.02, Online: true,
			Sparkline: []float64{0.01, 0.02, 0.02, 0.03, 0.02, 0.02, 0.02, 0.02, 0.02, 0.02, 0.02, 0.02},
			Hostname:  "roborock-s8", DHCPLease: "renueva en 10 h 2 min", FirstSeenMs: seenDaysAgo(180), LastSeenMs: demoSeenBaseMs,
			Traffic24hRx: "340 MB", Traffic24hTx: "28 MB", Adguard: boolp(true), Group: "iot"},
		{ID: "camara-porche", Name: "Cámara porche", Type: "camara", Manufacturer: "Reolink",
			IP: "192.168.8.71", MAC: macaddr.MustParse("EC:71:DB:44:12:8A"), RouterID: "patio", Band: "2.4 GHz",
			SignalDbm: iptr(-72), TrafficMbps: 1.1, Online: true,
			Sparkline: []float64{1, 1.1, 1.1, 1.2, 1.1, 1, 1.1, 1.1, 1.2, 1.1, 1.1, 1.1},
			Hostname:  "reolink-porche", DHCPLease: "renueva en 3 h 57 min", FirstSeenMs: seenDaysAgo(150), LastSeenMs: demoSeenBaseMs,
			Traffic24hRx: "11 GB", Traffic24hTx: "640 MB", Adguard: boolp(true), Group: "iot"},
		{ID: "nest-mini", Name: "Nest Mini", Type: "altavoz", Manufacturer: "Google",
			IP: "192.168.8.52", MAC: macaddr.MustParse("1A:2B:3C:4D:5E:6F"), RouterID: "estudio", Band: "2.4 GHz",
			SignalDbm: iptr(-55), TrafficMbps: 0.4, Online: true,
			Sparkline: []float64{0.3, 0.4, 0.4, 0.5, 0.4, 0.4, 0.4, 0.4, 0.4, 0.4, 0.4, 0.4},
			Hostname:  "nest-mini-estudio", DHCPLease: "renueva en 8 h 20 min", FirstSeenMs: seenDaysAgo(240), LastSeenMs: demoSeenBaseMs,
			// #2178: el altavoz vive en la VLAN de IoT.
			Vlan: 20, VlanKnown: true,
			Traffic24hRx: "1,4 GB", Traffic24hTx: "88 MB", Adguard: boolp(true), Group: "iot"},
		{ID: "nas-synology", Name: "NAS Synology", Type: "servidor", Manufacturer: "Synology",
			IP: "192.168.8.10", MAC: macaddr.MustParse("00:11:32:9C:51:B7"), RouterID: "flint2", Band: "cable",
			SignalDbm: nil, TrafficMbps: 2.3, Online: true, Port: "lan4",
			Sparkline: []float64{1, 1.5, 2, 2.5, 3, 2.8, 2.4, 2.2, 2.3, 2.3, 2.3, 2.3},
			Hostname:  "diskstation", DHCPLease: "IP fija (reserva)", FirstSeenMs: seenDaysAgo(320), LastSeenMs: demoSeenBaseMs,
			// #2178: VLAN resuelta por el FDB del bridge (demo: servidores en la 1).
			Vlan: 1, VlanKnown: true,
			// #2163 fase 2: nombre elegido por reserva y las otras fuentes que
			// también proponen uno (DHCP y mDNS del propio NAS).
			NameSource: "reservation",
			NameCandidates: []NameCandidate{
				{Source: "reservation", Value: "NAS Synology"},
				{Source: "dhcp", Value: "diskstation"},
				{Source: "mdns", Value: "diskstation.local"},
			},
			Traffic24hRx: "96 GB", Traffic24hTx: "1,1 TB", Adguard: boolp(true), Group: "red"},
		{ID: "galaxy-tab-s9", Name: "Galaxy Tab S9", Type: "tablet", Manufacturer: "Samsung",
			IP: "192.168.8.48", MAC: macaddr.MustParse("D6:91:2F:07:B3:55"), RouterID: "living", Band: "5 GHz",
			SignalDbm: iptr(-50), TrafficMbps: 1.8, Online: true, IsNew: true,
			Sparkline: []float64{0, 0, 0, 0, 0, 0, 0, 0, 0.5, 1.2, 1.6, 1.8},
			Hostname:  "galaxy-tab-s9", DHCPLease: "renueva en 11 h 5 min", FirstSeenMs: seenDaysAgo(0), LastSeenMs: demoSeenBaseMs,
			Traffic24hRx: "640 MB", Traffic24hTx: "48 MB", Adguard: boolp(true), Group: "moviles", NewThisWeek: true},
	}
}

// additionalDevices: ADDITIONAL (flint2) + LIVING + ESTUDIO + PATIO.
func additionalDevices() []Device {
	out := []Device{
		// —— Gateway (flint2) ——
		withDetails(devExtra(Device{ID: "iphone-ana", Name: "iPhone de Ana", Type: "movil", Manufacturer: "Apple",
			IP: "192.168.8.44", MAC: macaddr.MustParse("F4:D4:88:19:C2:71"), RouterID: "flint2", Band: "5 GHz",
			SignalDbm: iptr(-46), TrafficMbps: 2.1, Online: true}, 11, 0),
			"iphone-de-ana", "renueva en 6 h 40 min", 190, "2,8 GB", "240 MB", true, "moviles", ""),
		withDetails(devExtra(Device{ID: "macbook-pro", Name: "MacBook Pro de Marc", Type: "portatil", Manufacturer: "Apple",
			IP: "192.168.8.26", MAC: macaddr.MustParse("F0:18:98:5A:11:E9"), RouterID: "flint2", Band: "5 GHz",
			SignalDbm: iptr(-44), TrafficMbps: 8.6, Online: true}, 12, 0),
			"macbook-pro-marc", "renueva en 4 h 16 min", 230, "12,4 GB", "1,9 GB", true, "ordenadores", ""),
		withDetails(devExtra(Device{ID: "pc-sobremesa", Name: "PC de sobremesa", Type: "ordenador", Manufacturer: "ASUSTeK",
			IP: "192.168.8.11", MAC: macaddr.MustParse("04:D4:C4:8B:30:A7"), RouterID: "flint2", Band: "cable",
			SignalDbm: nil, TrafficMbps: 21.3, Online: true, AttachTo: "dist-flint2-lan3"}, 13, 0),
			"desktop-8f2k1", "IP fija (reserva)", 310, "84 GB", "6,2 GB", true, "ordenadores", ""),
		withDetails(devExtra(Device{ID: "raspberry-pi", Name: "Raspberry Pi 4", Type: "servidor", Manufacturer: "Raspberry Pi",
			IP: "192.168.8.12", MAC: macaddr.MustParse("DC:A6:32:4F:77:02"), RouterID: "flint2", Band: "cable",
			SignalDbm: nil, TrafficMbps: 0.8, Online: true, AttachTo: "dist-flint2-lan3"}, 14, 0),
			"raspberrypi", "IP fija (reserva)", 320, "3,4 GB", "890 MB", true, "red", ""),
		// NOTA (SPEC-CANON D1): el switch gestionado GS308E (Salón lan3)
		// vuelve a ser Device — ver topologyDevices, junto a sus clientes —
		// ADEMÁS de seguir siendo el DistributionNode "managed"
		// dist-living-lan3. La app excluye su chip del mapa cruzando
		// Device.MAC con DistributionNode.Mac.
		withDetails(devExtra(Device{ID: "timbre-nest", Name: "Timbre Nest", Type: "camara", Manufacturer: "Google",
			IP: "192.168.8.72", MAC: macaddr.MustParse("F4:F5:D8:66:01:B8"), RouterID: "flint2", Band: "2.4 GHz",
			SignalDbm: iptr(-58), TrafficMbps: 0.6, Online: true}, 16, 0),
			"nest-doorbell", "renueva en 9 h 44 min", 170, "1,2 GB", "140 MB", true, "iot", ""),
		withDetails(devExtra(Device{ID: "enchufe-lavadora", Name: "Enchufe lavadora", Type: "iot", Manufacturer: "TP-Link",
			IP: "192.168.8.81", MAC: macaddr.MustParse("50:C7:BF:22:E1:9C"), RouterID: "flint2", Band: "2.4 GHz",
			SignalDbm: iptr(-62), TrafficMbps: 0.01, Online: true}, 17, 0.02),
			"tapo-p110-lavadora", "renueva en 12 h 0 min", 140, "8 MB", "2 MB", false, "iot", ""),
		withDetails(devExtra(Device{ID: "pixel-7", Name: "Pixel 7", Type: "movil", Manufacturer: "Google",
			IP: "192.168.8.46", MAC: macaddr.MustParse("3C:5A:B4:08:D7:5E"), RouterID: "flint2", Band: "5 GHz",
			SignalDbm: iptr(-49), TrafficMbps: 1.4, Online: true}, 18, 0),
			"pixel-7", "renueva en 7 h 3 min", 205, "1,9 GB", "180 MB", true, "moviles", ""),
		// SPEC-CANON D3: la identidad vieja wifi/offline de impresora-hp se
		// elimina — la única es la cableada al switch inferido
		// (topologyDevices, attachTo dist-flint2-lan3).
		withDetails(devExtra(Device{ID: "ipad-air", Name: "iPad Air", Type: "tablet", Manufacturer: "Apple",
			IP: "192.168.8.47", MAC: macaddr.MustParse("8C:85:90:2F:B4:11"), RouterID: "flint2", Band: "5 GHz",
			SignalDbm: iptr(-54), TrafficMbps: 0, Online: false}, 1, 0),
			"ipad-air", "Expirado", 260, "6,4 GB", "520 MB", true, "moviles", ""),
		withDetails(devExtra(Device{ID: "portatil-trabajo", Name: "Portátil trabajo", Type: "portatil", Manufacturer: "Lenovo",
			IP: "192.168.8.27", MAC: macaddr.MustParse("54:EE:75:9A:03:F1"), RouterID: "flint2", Band: "5 GHz",
			SignalDbm: iptr(-50), TrafficMbps: 0, Online: false}, 1, 0),
			"thinkpad-t14", "Expirado", 160, "812 MB", "121 MB", true, "ordenadores", ""),
		withDetails(devExtra(Device{ID: "kindle", Name: "Kindle Paperwhite", Type: "desconocido", Manufacturer: "Amazon",
			IP: "192.168.8.49", MAC: macaddr.MustParse("44:65:0D:71:28:C3"), RouterID: "flint2", Band: "2.4 GHz",
			SignalDbm: iptr(-58), TrafficMbps: 0, Online: false}, 1, 0),
			"kindle-paperwhite", "Expirado", 220, "220 MB", "8 MB", true, "otros", "BookOpen"),
		// —— Salón (living) ——
		bulb(1, "Bombilla salón 1", "192.168.8.90", "CC:86:EC:10:04:21", -58),
		bulb(2, "Bombilla salón 2", "192.168.8.91", "CC:86:EC:10:04:22", -59),
		bulb(3, "Bombilla lámpara pie", "192.168.8.92", "CC:86:EC:10:04:23", -61),
		bulb(4, "Bombilla entrada", "192.168.8.93", "CC:86:EC:10:04:24", -64),
		bulb(5, "Bombilla pasillo", "192.168.8.94", "CC:86:EC:10:04:25", -66),
		bulb(6, "Bombilla cocina", "192.168.8.95", "CC:86:EC:10:04:26", -60),
		withDetails(devExtra(Device{ID: "chromecast", Name: "Chromecast HD", Type: "tv", Manufacturer: "Google",
			IP: "192.168.8.36", MAC: macaddr.MustParse("54:60:09:E3:5B:0A"), RouterID: "living", Band: "5 GHz",
			SignalDbm: iptr(-54), TrafficMbps: 3.9, Online: true}, 21, 0),
			"chromecast-hd", "renueva en 6 h 12 min", 200, "21 GB", "380 MB", true, "tv", ""),
		withDetails(devExtra(Device{ID: "homepod-mini", Name: "HomePod mini", Type: "altavoz", Manufacturer: "Apple",
			IP: "192.168.8.53", MAC: macaddr.MustParse("F0:D1:A9:3E:77:5C"), RouterID: "living", Band: "5 GHz",
			SignalDbm: iptr(-47), TrafficMbps: 0.3, Online: true}, 22, 0),
			"homepod-mini", "renueva en 10 h 41 min", 190, "2,2 GB", "96 MB", true, "iot", ""),
		withDetails(devExtra(Device{ID: "galaxy-s23", Name: "Galaxy S23", Type: "movil", Manufacturer: "Samsung",
			IP: "192.168.8.42", MAC: macaddr.MustParse("5C:0A:5B:88:1D:E4"), RouterID: "living", Band: "5 GHz",
			SignalDbm: iptr(-51), TrafficMbps: 0.9, Online: true}, 23, 0),
			"galaxy-s23", "renueva en 8 h 55 min", 175, "3,2 GB", "290 MB", true, "moviles", ""),
		withDetails(devExtra(Device{ID: "echo-dot", Name: "Echo Dot", Type: "altavoz", Manufacturer: "Amazon",
			IP: "192.168.8.54", MAC: macaddr.MustParse("74:C2:46:19:F0:6B"), RouterID: "living", Band: "2.4 GHz",
			SignalDbm: iptr(-56), TrafficMbps: 0.2, Online: true}, 24, 0),
			"echo-dot-cocina", "renueva en 11 h 18 min", 210, "1,1 GB", "74 MB", true, "iot", ""),
		withDetails(devExtra(Device{ID: "nintendo-switch", Name: "Nintendo Switch", Type: "consola", Manufacturer: "Nintendo",
			IP: "192.168.8.33", MAC: macaddr.MustParse("58:BD:A3:4C:E2:09"), RouterID: "living", Band: "5 GHz",
			SignalDbm: iptr(-53), TrafficMbps: 0.1, Online: true}, 25, 0.3),
			"switch-oled", "renueva en 5 h 47 min", 240, "8,6 GB", "310 MB", true, "tv", ""),
		withDetails(devExtra(Device{ID: "portatil-invitado", Name: "Portátil invitado", Type: "portatil", Manufacturer: "",
			IP: "192.168.8.29", MAC: macaddr.MustParse("A2:7E:9C:41:0B:6D"), RouterID: "living", Band: "5 GHz",
			SignalDbm: iptr(-58), TrafficMbps: 0.7, Online: true, IsNew: true}, 26, 0),
			"unknown-7f2a", "renueva en 2 h 9 min", 0, "480 MB", "62 MB", false, "ordenadores", ""),
		// SPEC-CANON D3: la identidad vieja wifi/offline de xbox-series-s se
		// elimina — la única es la cableada al GS308E (topologyDevices,
		// attachTo dist-living-lan3).
		withDetails(devExtra(Device{ID: "portatil-antiguo", Name: "Portátil antiguo", Type: "portatil", Manufacturer: "HP",
			IP: "192.168.8.28", MAC: macaddr.MustParse("3C:52:82:5D:90:17"), RouterID: "living", Band: "2.4 GHz",
			SignalDbm: iptr(-62), TrafficMbps: 0, Online: false}, 1, 0),
			"hp-pavilion-15", "Expirado", 300, "0 MB", "0 MB", true, "ordenadores", ""),
		// —— Estudio ——
		withDetails(devExtra(Device{ID: "mac-mini", Name: "Mac mini", Type: "ordenador", Manufacturer: "Apple",
			IP: "192.168.8.22", MAC: macaddr.MustParse("A4:83:E7:66:2C:98"), RouterID: "estudio", Band: "cable",
			SignalDbm: nil, TrafficMbps: 1.9, Online: true}, 31, 0),
			"mac-mini", "IP fija (reserva)", 280, "44 GB", "5,6 GB", true, "ordenadores", ""),
		withDetails(devExtra(Device{ID: "enchufe-ventilador", Name: "Enchufe ventilador", Type: "iot", Manufacturer: "TP-Link",
			IP: "192.168.8.82", MAC: macaddr.MustParse("9C:53:22:B1:4E:70"), RouterID: "estudio", Band: "2.4 GHz",
			SignalDbm: iptr(-59), TrafficMbps: 0.01, Online: true}, 32, 0.02),
			"tapo-p110-ventilador", "renueva en 12 h 0 min", 120, "7 MB", "2 MB", true, "iot", ""),
		withDetails(devExtra(Device{ID: "ipad-pro", Name: "iPad Pro", Type: "tablet", Manufacturer: "Apple",
			IP: "192.168.8.51", MAC: macaddr.MustParse("F0:18:98:91:5A:2B"), RouterID: "estudio", Band: "5 GHz",
			SignalDbm: iptr(-49), TrafficMbps: 0.8, Online: true}, 33, 0),
			"ipad-pro", "renueva en 9 h 26 min", 160, "5,1 GB", "390 MB", true, "moviles", ""),
		withDetails(devExtra(Device{ID: "hue-hub", Name: "Hub Philips Hue", Type: "iot", Manufacturer: "Signify",
			IP: "192.168.8.15", MAC: macaddr.MustParse("00:17:88:2A:91:CE"), RouterID: "estudio", Band: "cable",
			SignalDbm: nil, TrafficMbps: 0.02, Online: true}, 34, 0.04),
			"philips-hue-bridge", "IP fija (reserva)", 280, "96 MB", "22 MB", false, "iot", ""),
		withDetails(devExtra(Device{ID: "sonos-one", Name: "Sonos One", Type: "altavoz", Manufacturer: "Sonos",
			IP: "192.168.8.55", MAC: macaddr.MustParse("48:A6:B8:14:72:E0"), RouterID: "estudio", Band: "2.4 GHz",
			SignalDbm: iptr(-57), TrafficMbps: 0.5, Online: true}, 35, 0),
			"sonos-one-estudio", "renueva en 10 h 4 min", 195, "3,8 GB", "110 MB", true, "iot", ""),
		withDetails(devExtra(Device{ID: "iphone-trabajo", Name: "iPhone de trabajo", Type: "movil", Manufacturer: "Apple",
			IP: "192.168.8.50", MAC: macaddr.MustParse("8C:85:90:47:C1:93"), RouterID: "estudio", Band: "5 GHz",
			SignalDbm: iptr(-47), TrafficMbps: 0.3, Online: true, IsNew: true}, 36, 0),
			"iphone-15-pro-work", "renueva en 3 h 38 min", 0, "320 MB", "41 MB", true, "moviles", ""),
		withDetails(devExtra(Device{ID: "macbook-viejo", Name: "MacBook viejo", Type: "portatil", Manufacturer: "Apple",
			IP: "192.168.8.25", MAC: macaddr.MustParse("3C:22:FB:0E:66:A1"), RouterID: "estudio", Band: "2.4 GHz",
			SignalDbm: iptr(-60), TrafficMbps: 0, Online: false}, 1, 0),
			"macbook-pro-2015", "Expirado", 320, "0 MB", "0 MB", true, "ordenadores", ""),
		// —— Patio ——
		withDetails(devExtra(Device{ID: "camara-jardin", Name: "Cámara jardín", Type: "camara", Manufacturer: "Reolink",
			IP: "192.168.8.73", MAC: macaddr.MustParse("EC:71:DB:44:12:9B"), RouterID: "patio", Band: "2.4 GHz",
			SignalDbm: iptr(-74), TrafficMbps: 1.4, Online: true}, 41, 0),
			"reolink-jardin", "renueva en 8 h 49 min", 4, "14 GB", "820 MB", true, "iot", ""),
		withDetails(devExtra(Device{ID: "sensor-riego", Name: "Sensor de riego", Type: "iot", Manufacturer: "Tuya",
			IP: "192.168.8.89", MAC: macaddr.MustParse("D8:1F:12:5B:08:44"), RouterID: "patio", Band: "2.4 GHz",
			SignalDbm: iptr(-71), TrafficMbps: 0.01, Online: true}, 42, 0.02),
			"tuya-riego-01", "renueva en 12 h 0 min", 5, "2 MB", "1 MB", false, "iot", ""),
		withDetails(devExtra(Device{ID: "enchufe-calefactor", Name: "Enchufe calefactor", Type: "iot", Manufacturer: "TP-Link",
			IP: "192.168.8.80", MAC: macaddr.MustParse("50:C7:BF:31:7A:05"), RouterID: "patio", Band: "2.4 GHz",
			SignalDbm: iptr(-75), TrafficMbps: 0.02, Online: true}, 43, 0.03),
			"tapo-p110-calefactor", "renueva en 12 h 0 min", 96, "6 MB", "2 MB", true, "iot", ""),
		withDetails(devExtra(Device{ID: "camara-garaje", Name: "Cámara garaje", Type: "camara", Manufacturer: "Reolink",
			IP: "192.168.8.74", MAC: macaddr.MustParse("EC:71:DB:44:13:02"), RouterID: "patio", Band: "2.4 GHz",
			SignalDbm: iptr(-78), TrafficMbps: 0, Online: false}, 1, 0),
			"reolink-garaje", "Expirado", 130, "0 MB", "0 MB", false, "iot", ""),
	}
	// newThisWeek (queda fuera de CANON_DETAILS en el JS)
	for i := range out {
		switch out[i].ID {
		case "portatil-invitado", "iphone-trabajo", "camara-jardin", "sensor-riego":
			out[i].NewThisWeek = true
		}
	}
	return out
}

// demoSeenBaseMs: base fija para los first/last seen del dataset demo
// (#954). El canon exige epochs deterministas; la app formatea el relativo
// ("hace N días") en render con el locale del usuario, así que el texto
// deriva despacio con el tiempo, que es lo esperado en una demo.
const demoSeenBaseMs = int64(1788220800000) // 2026-09-01 00:00:00 UTC

// seenDaysAgo devuelve el epoch ms de hace N días respecto a la base demo.
func seenDaysAgo(days int) int64 { return demoSeenBaseMs - int64(days)*86400000 }

// withDetails fusiona los literales de detalle (segundo objeto del spread JS).
// firstSeenDays son los días desde la base demo (#954); el last seen demo es
// la propia base (todos los clientes del canon están online).
func withDetails(d Device, hostname, lease string, firstSeenDays int, rx, tx string, adguard bool, group, icon string) Device {
	d.Hostname, d.DHCPLease = hostname, lease
	d.FirstSeenMs, d.LastSeenMs = seenDaysAgo(firstSeenDays), demoSeenBaseMs
	d.Traffic24hRx, d.Traffic24hTx = rx, tx
	d.Adguard, d.Group, d.IconOverride = &adguard, group, icon
	return d
}

// canonAllDevices: los 65 clientes (canon expandido + adicionales + fixtures
// de topología v5: hipervisor con CTs, clientes tras switch inferido FDB y
// tras el switch gestionado — espejo del mock front app/src/data/mock.ts).
// SPEC-CANON D1/D3: el GS308E vuelve a ser Device (además del distnode
// managed) y xbox-series-s/impresora-hp tienen UNA sola identidad.
func canonAllDevices() []Device {
	out := canonDevices()
	out = append(out, additionalDevices()...)
	out = append(out, topologyDevices()...)
	out = append(out, remoteSiteDevices()...)
	return out
}

// remoteSiteDevices (#2472): los clientes del segundo sitio, detrás del túnel.
// Sin ellos el sitio remoto sería una caja sola, y lo que hace que un sitio sea
// un sitio es que hay gente usándolo: son los que convierten "se ha caído un
// enlace" en "se ha quedado sin red la casa de la familia".
func remoteSiteDevices() []Device {
	return []Device{
		withDetails(devExtra(Device{ID: "fire-tv-familia", Name: "Fire TV", Type: "tv", Manufacturer: "Amazon",
			IP: "192.168.20.42", MAC: macaddr.MustParse("FC:65:DE:3A:71:08"), RouterID: "familia", Band: "5 GHz",
			SignalDbm: iptr(-57), TrafficMbps: 11.3, Online: true}, 37, 0),
			"fire-tv", "renueva en 9 h 12 min", 120, "16 GB", "740 MB", true, "tv", ""),
		withDetails(devExtra(Device{ID: "ipad-mini-familia", Name: "iPad mini", Type: "tablet", Manufacturer: "Apple",
			IP: "192.168.20.47", MAC: macaddr.MustParse("DC:2B:2A:64:9F:15"), RouterID: "familia", Band: "5 GHz",
			SignalDbm: iptr(-61), TrafficMbps: 1.8, Online: true}, 41, 0),
			"ipad-mini", "renueva en 4 h 05 min", 95, "3,4 GB", "280 MB", true, "tablets", ""),
		withDetails(devExtra(Device{ID: "echo-dot-familia", Name: "Echo Dot", Type: "iot", Manufacturer: "Amazon",
			IP: "192.168.20.53", MAC: macaddr.MustParse("44:65:0D:12:C7:B3"), RouterID: "familia", Band: "2,4 GHz",
			SignalDbm: iptr(-66), TrafficMbps: 0.3, Online: true}, 43, 0),
			"echo-dot", "renueva en 11 h 30 min", 80, "420 MB", "61 MB", true, "iot", ""),
	}
}

// topologyDevices: fixtures NUEVAS de topología v5 (mockup aprobado
// 2-Ago-2026). Los clientes preexistentes (pc-sobremesa, raspberry-pi) se
// enriquecen in situ en additionalDevices — no se duplican. SPEC-CANON D1:
// el GS308E existe como Device (badge "Switch gestionado", con Lldp,
// attachTo al router Salón y port de su uplink) Y como DistributionNode
// managed dist-living-lan3; la app no renderiza su chip cruzando MACs.
func topologyDevices() []Device {
	out := []Device{
		// Switch gestionado Netgear GS308E (Salón lan3), identificado por
		// LLDP. Device + nodo managed a la vez (SPEC-CANON D1): attachTo al
		// router y port de uplink — NUNCA cuelga de su propio nodo (D2).
		withDetails(devExtra(Device{ID: "switch-netgear", Name: "Switch GS308E", Type: "switch", Manufacturer: "Netgear",
			IP: "192.168.8.13", MAC: macaddr.MustParse("28:C6:8E:1D:90:44"), RouterID: "living", Band: "cable",
			SignalDbm: nil, TrafficMbps: 0.02, Online: true, AttachTo: "living", Port: "lan3",
			Infra: "managed-switch",
			Lldp:  &LldpInfo{Chassis: "GS308E", Mgmt: "192.168.8.13", Caps: "Bridge", PortDesc: "ge5"}}, 15, 0.04),
			"gs308e", "IP fija (reserva)", 300, "64 MB", "12 MB", false, "red", "Network"),
		// 3 clientes detrás del switch gestionado identificado por LLDP
		// (nodo managed dist-living-lan3, Salón)
		withDetails(Device{ID: "xbox-series-s", Name: "Xbox Series S", Type: "consola", Manufacturer: "Microsoft",
			IP: "192.168.8.35", MAC: macaddr.MustParse("7C:ED:8D:4A:11:22"), RouterID: "living", Band: "cable",
			SignalDbm: nil, TrafficMbps: 9.8, Online: true, AttachTo: "dist-living-lan3",
			Sparkline: []float64{3, 5, 7, 9, 11, 12, 10, 9, 10, 9, 10, 9.8}},
			"xbox-series-s", "renueva en 4 h 12 min", 140, "31 GB", "1,9 GB", true, "tv", ""),
		withDetails(Device{ID: "apple-tv-4k", Name: "Apple TV 4K", Type: "tv", Manufacturer: "Apple",
			IP: "192.168.8.36", MAC: macaddr.MustParse("F0:18:98:2B:33:44"), RouterID: "living", Band: "cable",
			SignalDbm: nil, TrafficMbps: 15.2, Online: true, AttachTo: "dist-living-lan3",
			Sparkline: []float64{6, 8, 10, 12, 14, 16, 15, 14, 15, 15, 15, 15.2}},
			"apple-tv-4k", "renueva en 6 h 3 min", 210, "88 GB", "3,4 GB", true, "tv", ""),
		withDetails(Device{ID: "receptor-denon", Name: "Receptor Denon", Type: "altavoz", Manufacturer: "Denon",
			IP: "192.168.8.37", MAC: macaddr.MustParse("00:05:CD:55:66:77"), RouterID: "living", Band: "cable",
			SignalDbm: nil, TrafficMbps: 0.6, Online: true, AttachTo: "dist-living-lan3",
			Sparkline: []float64{0.4, 0.5, 0.5, 0.6, 0.6, 0.7, 0.6, 0.6, 0.6, 0.6, 0.6, 0.6}},
			"denon-avr", "IP fija (reserva)", 320, "640 MB", "42 MB", true, "iot", ""),
		// Hipervisor Proxmox (gateway lan5, 2.5G — SPEC-CANON D4); sus 10 CTs
		// se anidan (OUI BC:24:11)
		withDetails(Device{ID: "pve", Name: "Proxmox pve", Type: "servidor", Manufacturer: "Supermicro",
			IP: "192.168.8.5", MAC: macaddr.MustParse("3C:52:82:10:20:30"), RouterID: "flint2", Band: "cable",
			SignalDbm: nil, TrafficMbps: 12.3, Online: true, Port: "lan5", Infra: "hypervisor", SpeedMbps: 2500,
			Sparkline: []float64{8, 9, 10, 11, 12, 13, 12, 12, 12, 12, 12, 12.3}},
			"pve", "IP fija (reserva)", 400, "1,2 TB", "96 GB", true, "red", ""),
	}
	cts := []struct {
		id, name, typ, ip string
		mbps              float64
	}{
		{"ct-pihole", "Pi-hole", "servidor", "192.168.8.41", 6.1},
		{"ct-home-assistant", "Home Assistant", "iot", "192.168.8.42", 4.2},
		{"ct-nextcloud", "Nextcloud", "servidor", "192.168.8.43", 7.8},
		{"ct-jellyfin", "Jellyfin", "servidor", "192.168.8.44", 9.4},
		{"ct-immich", "Immich", "servidor", "192.168.8.45", 3.3},
		{"ct-gitea", "Gitea", "servidor", "192.168.8.46", 1.2},
		{"ct-uptime-kuma", "Uptime Kuma", "iot", "192.168.8.47", 0.4},
		{"ct-adguard-sync", "AdGuard sync", "servidor", "192.168.8.48", 0.8},
		{"ct-postgres", "Postgres", "servidor", "192.168.8.49", 2.1},
		{"ct-redis", "Redis", "servidor", "192.168.8.50", 0.9},
	}
	for i, c := range cts {
		mbps := c.mbps
		sp := make([]float64, 12)
		for j := range sp {
			sp[j] = max(0.1, mbps-2+float64((i+j)%5))
		}
		out = append(out, withDetails(Device{
			ID: c.id, Name: c.name, Type: c.typ, Manufacturer: "Proxmox VE (CT)",
			IP: c.ip, MAC: macaddr.MustParse(fmt.Sprintf("BC:24:11:00:2%d:%02X", i, 0x10+i)), RouterID: "flint2", Band: "cable",
			SignalDbm: nil, TrafficMbps: mbps, Online: true, AttachTo: "pve", Infra: "ct", Sparkline: sp},
			c.id, "renueva en 3 h 10 min", 90, "1,1 GB", "88 MB", true, "red", ""))
	}
	// Tras el switch/bridge inferido (gateway lan3, OUI heterogéneo, sin IP).
	// pc-sobremesa y raspberry-pi ya existen (enriquecidos con AttachTo en
	// additionalDevices): aquí solo los 6 nuevos.
	behind := []struct {
		id, name, typ, man, mac, ip string
		mbps                        float64
	}{
		{"tv-salon-cable", "TV Salón (cable)", "tv", "Samsung", "8C:EA:48:AA:02:02", "192.168.8.61", 24.4},
		{"impresora-hp", "Impresora HP", "iot", "HP", "3C:D9:2B:AA:03:03", "192.168.8.62", 0.1},
		{"xbox-one", "Xbox One", "consola", "Microsoft", "7C:ED:8D:AA:05:05", "192.168.8.64", 4.2},
		{"receptor-av", "Receptor AV", "altavoz", "Denon", "00:05:CD:AA:06:06", "192.168.8.65", 0.3},
		{"deco-orange", "Deco Orange", "tv", "Sagemcom", "48:83:B4:AA:07:07", "192.168.8.66", 1.1},
		{"pc-invitado", "PC invitado", "ordenador", "—", "A2:F4:11:AA:08:08", "192.168.8.67", 0.8},
	}
	for i, b := range behind {
		mbps := b.mbps
		sp := make([]float64, 12)
		for j := range sp {
			sp[j] = max(0.05, mbps-1.5+float64((i+j)%4)*0.5)
		}
		grp := "otros"
		switch b.typ {
		case "ordenador":
			grp = "ordenadores"
		case "tv":
			grp = "tv"
		case "iot":
			grp = "iot"
		case "altavoz":
			grp = "iot"
		}
		icon := ""
		if b.id == "impresora-hp" {
			icon = "Printer" // paridad con el mock viejo (devices-data.ts)
		}
		out = append(out, withDetails(Device{
			ID: b.id, Name: b.name, Type: b.typ, Manufacturer: b.man,
			IP: b.ip, MAC: macaddr.MustParse(b.mac), RouterID: "flint2", Band: "cable",
			SignalDbm: nil, TrafficMbps: mbps, Online: true, AttachTo: "dist-flint2-lan3", Sparkline: sp},
			b.id, "renueva en 5 h 22 min", 60, "2,4 GB", "120 MB", true, grp, icon))
	}
	return out
}

// canonDistributionNodes: distnodes demo (en live los infiere el colector
// FDB/LLDP). Las DOS historias de switch: fantasma inferido (gateway lan3)
// vs gestionado identificado por LLDP (Salón lan3, el GS308E del mockup con
// sus 3 clientes en abanico). SPEC-CANON D1: el nodo managed lleva Mac
// (chassis-MAC) para que la app excluya el chip del Device del switch.
func canonDistributionNodes() []DistributionNode {
	return []DistributionNode{
		{ID: "dist-flint2-lan3", Kind: "inferred", RouterID: "flint2", Port: "lan3", MacCount: 8, SpeedMbps: 1000},
		{ID: "dist-pve", Kind: "hypervisor", RouterID: "flint2", Port: "lan5", MacCount: 11, HostDeviceID: "pve", Name: "Proxmox pve"},
		{ID: "dist-living-lan3", Kind: "managed", RouterID: "living", Port: "lan3", MacCount: 4, SpeedMbps: 1000,
			Name: "GS308E", Ip: "192.168.8.13", Mac: macaddr.MustParse("28:C6:8E:1D:90:44"),
			Lldp: &LldpInfo{Chassis: "GS308E", Mgmt: "192.168.8.13", Caps: "Bridge", PortDesc: "ge5"}},
	}
}

// boolp: los literales demo fijan adguard explícito (true/false) como en el
// dataset JS; live lo deja nil para omitir el campo.
func boolp(b bool) *bool { return &b }

// ---------------------------------------------------------------------------
// D5 — totales DERIVADOS del dataset (nunca literales escritos a mano)
// ---------------------------------------------------------------------------

// deviceTotalsOf enumera el dataset y deriva deviceTotals: total = IDs
// únicos del dataset reconciliado, online/offline por estado, newToday =
// dispositivos con IsNew.
func deviceTotalsOf(devices []Device) DeviceTotals {
	t := DeviceTotals{Total: len(devices)}
	for _, d := range devices {
		if d.Online {
			t.Online++
		} else {
			t.KnownOffline++
		}
		if d.IsNew {
			t.NewToday++
		}
	}
	return t
}

// onlineClientsOf: recuento real de clientes ONLINE de un router
// (router.clients — SPEC-CANON D5).
func onlineClientsOf(devices []Device, routerID string) int {
	n := 0
	for _, d := range devices {
		if d.RouterID == routerID && d.Online {
			n++
		}
	}
	return n
}
