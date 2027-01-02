// Package adapters — contrato entre el núcleo (handlers, poller, SSE) y los
// adapters de datos (demo / live OpenWrt).
//
// El tipo central es Snapshotter (SPEC §7): los handlers NUNCA hablan con
// routers directamente, solo con esta interfaz. Las formas JSON de este
// fichero son CONTRATO EXACTO con el frontend (camelCase, null vs ausente):
//   - Campos con omitempty = ausentes cuando no aplican (paridad `undefined`).
//   - Slices nil serializan como null; slices vacíos no-nil como [].
//     En RouterDetail.Radios la demo devuelve null si no hay radios y el live
//     devuelve [] (quirk del SPEC §7.8) — se expresa con nil vs no-nil.
//   - Epochs: ms en DB, SEGUNDOS en Overview.Ts.
package adapters

import (
	"context"
	"net"
	"strconv"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/alerts"
	"github.com/gnacho/netpulse/server-go/internal/security"
)

// ---------------------------------------------------------------------------
// Bloques del Overview (SPEC §7.8)
// ---------------------------------------------------------------------------

// HealthDelta es una penalización del health score.
type HealthDelta struct {
	Label string `json:"label"`
	Delta int    `json:"delta"`
}

// HealthScore global (demo: canon; live: computeHealth).
type HealthScore struct {
	Score     int           `json:"score"`
	Label     string        `json:"label"` // "Excelente"|"Bueno"|"Atención"
	Caption   string        `json:"caption"`
	Note      string        `json:"note"`
	Breakdown []HealthDelta `json:"breakdown"`
	Subscores []Subscore    `json:"subscores,omitempty"`
}

// Subscore is a component score within the health breakdown (#334).
type Subscore struct {
	Key   string `json:"key"`   // "wan"|"wifi"|"infra"|"services"
	Label string `json:"label"` // display name
	Score int    `json:"score"` // 0-100
	// NoData (#2450): no hay fuente para esta dimensión, así que no hay nota
	// que dar. Existe porque la alternativa es peor: WAN y WiFi salían a 100
	// pasara lo que pasara y una barra verde afirmaba algo que nadie había
	// medido. Con esto la UI pinta "sin datos" en vez de un sobresaliente
	// inventado. Score se ignora cuando está puesto.
	NoData bool `json:"noData,omitempty"`
}

// WANRangeStat es el resumen de un rango. Samples = 0 significa que no hay
// datos para ese rango, y entonces la UI no pinta cifras inventadas.
type WANRangeStat struct {
	PeakMbps   float64 `json:"peakMbps"`
	AvgMbps    float64 `json:"avgMbps"`
	TotalBytes float64 `json:"totalBytes"`
	Samples    int64   `json:"samples"`
	// LossPct: opcional a propósito. Hoy no hay serie histórica de pérdida
	// (solo el último ping), así que no se rellena. Cuando exista, entra aquí
	// sin cambiar la forma ni tocar la UI.
	LossPct *float64 `json:"lossPct,omitempty"`
}

// WAN stats (vía gateway).
type WAN struct {
	Plan      string  `json:"plan"`
	DownMbps  float64 `json:"downMbps"`
	UpMbps    float64 `json:"upMbps"`
	LatencyMs float64 `json:"latencyMs"`
	LossPct   float64 `json:"lossPct"`
	PublicIP  string  `json:"publicIp"`
	Isp       string  `json:"isp"`
	// ConnectionType (#2371): tipo de conexión declarado por el admin en
	// Ajustes (fiber, cable, dsl, cellular, satellite, fixed-wireless,
	// other). Vacío = sin configurar, y la UI no pinta etiqueta de tipo.
	// Lo inyecta el server en handleOverview desde el kv; el adapter no lo
	// conoce (igual que ContractDownMbps/ContractUpMbps).
	ConnectionType string  `json:"connectionType,omitempty"`
	PeakTodayMbps  float64 `json:"peakTodayMbps"`
	PeakTodayTime  string  `json:"peakTodayTime"`
	AvgDownMbps    float64 `json:"avgDownMbps"`
	Total24h       float64 `json:"total24h"` // bytes; el cliente formatea con su locale (#899)
	// RangeStats (#2047): resumen del tráfico de bajada POR RANGO, indexado
	// por "1h", "24h", "7d" y "30d". Existe para que las cifras que hay bajo
	// la gráfica sigan al rango seleccionado en vez de ser cuatro campos
	// atados a 24 horas. Sale de las muestras crudas, no de los puntos de la
	// gráfica: esos ya vienen agregados (MAX por bucket) y promediarlos daría
	// una media de picos, no la media real.
	RangeStats map[string]WANRangeStat `json:"rangeStats,omitempty"`
	// Conexión WAN real (issue #276), solo live (el demo las omite):
	// protocolo ("pppoe"), gateway y DNS. Proto vacío en el demo/datos viejos.
	Proto   string   `json:"proto,omitempty"`
	Gateway string   `json:"gateway,omitempty"`
	DNS     []string `json:"dns,omitempty"`
	// RateIface: interfaz de cuyos contadores salen las cifras de tráfico
	// (#2418). Con PPPoE no es el device lógico sino la boca física, que es
	// la única que cuenta la bajada cuando hay flow offloading por hardware;
	// esa boca puede llevar más VLANs que la de internet, así que se publica
	// para que se vea de dónde sale el dato. Vacía = se mide el agregado o el
	// origen no lo reporta (agentes antiguos, demo).
	RateIface string `json:"rateIface,omitempty"`
	// IPv6 (#2226): la dirección global (sin ULA) del uplink, opcional. La
	// manda el origen que la conoce (hoy, un pusher externo), no el agente
	// nativo. Ausente = el origen no la reporta, que es lo que ya pasaba.
	IPv6 string `json:"ipv6,omitempty"`
	// ContractDownMbps/ContractUpMbps: velocidad contratada declarada por el
	// admin en Ajustes (issue #151). Punteros: ausentes (null) si no está
	// configurado. Los inyecta el server en handleOverview desde el kv — el
	// adapter no los conoce.
	ContractDownMbps *float64 `json:"contractDownMbps,omitempty"`
	ContractUpMbps   *float64 `json:"contractUpMbps,omitempty"`
	// Medición real del test de velocidad (issue #511), inyectada igual que
	// la contratada: último resultado del scheduler. Puntero/0 = sin datos
	// (feature desactivada o sin ningún test aún).
	SpeedtestDownMbps *float64 `json:"speedtestDownMbps,omitempty"`
	SpeedtestUpMbps   *float64 `json:"speedtestUpMbps,omitempty"`
	SpeedtestTs       *int64   `json:"speedtestTsMs,omitempty"`
	SpeedtestServer   string   `json:"speedtestServer,omitempty"`
}

// TrafficPoint es un punto {t, down, up} de las series de tráfico WAN.
type TrafficPoint struct {
	T    string  `json:"t"`
	Down float64 `json:"down"`
	Up   float64 `json:"up"`
}

// TrafficByRange son las 4 series del gateway (claves fijas del contrato).
type TrafficByRange struct {
	H1  []TrafficPoint `json:"1h"`
	H24 []TrafficPoint `json:"24h"`
	D7  []TrafficPoint `json:"7d"`
	D30 []TrafficPoint `json:"30d"`
}

// TopBlocked es un dominio bloqueado por AdGuard.
type TopBlocked struct {
	Domain string `json:"domain"`
	Count  int64  `json:"count"`
}

// AdGuardStats (SPEC §7.3/§7.4). El fallback inactivo es el valor cero con
// Status "inactive" (host "" y port 0 si no configurado).
type AdGuardStats struct {
	Scheme          string       `json:"scheme,omitempty"`
	Host            string       `json:"host"`
	Port            int          `json:"port"`
	Status          string       `json:"status"` // "active"|"inactive"
	Queries24h      int64        `json:"queries24h"`
	Blocked24h      int64        `json:"blocked24h"`
	BlockedPct      float64      `json:"blockedPct"`
	TrackersBlocked int64        `json:"trackersBlocked"`
	DNSLatencyMs    int          `json:"dnsLatencyMs"`
	ClientsUsing    int          `json:"clientsUsing"`
	ClientsTotal    int          `json:"clientsTotal"`
	TopBlocked      []TopBlocked `json:"topBlocked"`
	FilterLists     int          `json:"filterLists"`
	Rules           int          `json:"rules"`
}

// WGPeer es un peer WireGuard (bytes formateados ES: "1,2 GB").
type WGPeer struct {
	ID string `json:"id"`
	// Key es el identificador ESTABLE del peer (#1441): la clave pública en
	// base64url. ID no sirve para persistir nada (depende de los devices de
	// NetPulse o del índice del dump) y la pubkey en base64 estándar lleva
	// '+' y '/' y rompería la ruta del endpoint.
	Key           string `json:"key"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	TunnelIP      string `json:"tunnelIp"`
	Active        bool   `json:"active"`
	LastHandshake string `json:"lastHandshake"`
	Rx            string `json:"rx"`
	Tx            string `json:"tx"`
	// RxBytes/TxBytes: los mismos contadores sin formatear (#2019). No van al
	// contrato JSON; existen para que el poller pueda persistir la serie por
	// peer y calcular la ventana de 30 días.
	RxBytes int64 `json:"-"`
	TxBytes int64 `json:"-"`
	// Urgent (#1441): el peer merece notificación cuando se cae (túnel
	// site-to-site, servidor). Un portátil o un móvil que entra y sale no.
	Urgent bool `json:"urgent"`
	// Networks (#2439): las REDES que enruta el peer, normalizadas igual que
	// Router.LanSubnet (forma enmascarada, p. ej. "192.168.20.0/24"). Venían
	// en los allowed IPs del dump y se tiraban: buildWGPeer solo conservaba la
	// primera entrada como TunnelIP. Excluye los hosts (/32, /128) y el /0,
	// así que un móvil llega con la lista vacía.
	Networks []string `json:"networks,omitempty"`
	// SiteRouterID (#2439): unidad de la flota que está al otro extremo del
	// túnel, cuando alguna de las redes de Networks es su LAN. Vacío si el
	// otro extremo no es una unidad conocida, que es el caso de un sitio que
	// NetPulse no monitoriza.
	SiteRouterID string `json:"siteRouterId,omitempty"`
}

// WireGuardStats (quirk: Status siempre "active" si `wg show` respondió).
type WireGuardStats struct {
	Interface string   `json:"interface"`
	Subnet    string   `json:"subnet"`
	Status    string   `json:"status"` // "active"|"inactive"
	Peers     []WGPeer `json:"peers"`
	// Transfer (#2017): suma de los contadores de los peers del túnel.
	// Ausente si no se sondeó ningún peer.
	Transfer *WGTransfer `json:"transfer,omitempty"`
	// Transfer30d (#2019): transferido en la ventana de 30 días, calculado
	// con las muestras persistidas. Ausente cuando no hay histórico (una
	// instalación nueva), que es un estado distinto de "cero bytes".
	Transfer30d *WGWindow `json:"transfer30d,omitempty"`
	// RouterID no va al contrato: identifica de quién es la serie que hay que
	// consultar para rellenar Transfer30d.
	RouterID string `json:"-"`
}

// WGWindow es el tráfico de un periodo con la cobertura real del histórico.
type WGWindow struct {
	Rx string `json:"rx"`
	Tx string `json:"tx"`
	// Peers: peers distintos que han aportado en la ventana.
	Peers int `json:"peers"`
	// Days: días que cubre el histórico disponible (puede ser menor que la
	// ventana pedida en una instalación reciente).
	Days int `json:"days"`
	// Since: primera muestra disponible, ya formateada (día y mes).
	Since string `json:"since,omitempty"`
}

// Router es la tarjeta de router (demo canon + live buildRouter).
// CPU/RAM/Temp son *int porque el live puede emitir null en el primer tick
// (primera muestra de /proc/stat; SPEC §7.2 getCpuPercent).
type Router struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Model      string      `json:"model"`
	ModelShort string      `json:"modelShort"`
	Role       string      `json:"role"`
	RoleBadge  string      `json:"roleBadge"`
	IP         string      `json:"ip"`
	MAC        macaddr.MAC `json:"mac,omitzero"`       // ausente si no se conoce (undefined)
	Firmware   string      `json:"firmware,omitempty"` // ausente si no se conoce
	// FirmwareTarget: versión objetivo configurada por el admin (issue #241).
	// Ausente si no está configurado (sin comprobación).
	FirmwareTarget string `json:"firmwareTarget,omitempty"`
	// FirmwareOutdated: true si hay target y el firmware instalado no lo
	// cumple (live buildRouter). Ausente en el resto de casos.
	FirmwareOutdated bool `json:"firmwareOutdated,omitempty"`
	// FirmwareSeriesEOL (#2346): serie OpenWrt del firmware instalado (p. ej.
	// "24.10") cuando ya no recibe parches de seguridad. Ausente = serie
	// soportada o sin lista de releases con la que decidirlo (nunca "bien").
	FirmwareSeriesEOL string `json:"firmwareSeriesEol,omitempty"`
	// Kernel (#2314): versión del kernel en ejecución (osrelease leído por el
	// agente). Ausente cuando la fuente no lo reporta (agente antiguo o
	// sondeo SSH sin ese dato), que el servidor trata como desconocido.
	Kernel string `json:"kernel,omitempty"`
	// SecurityAdvisory (#2314): true si el kernel de la unidad queda por
	// debajo del fix de alguna CVE conocida (badge en la flota); false si el
	// kernel se conoce y está al día. nil (ausente) cuando el kernel se
	// desconoce: un agente antiguo nunca se marca como "no afectado".
	SecurityAdvisory *bool `json:"securityAdvisory,omitempty"`
	// AgentOnly: el router está configurado para funcionar SOLO con agente
	// (sin SSH). El frontend lo usa para marcar "agente no instalado" cuando
	// no hay agente registrado (certeza: el router no es sondeable por SSH).
	AgentOnly bool `json:"agentOnly,omitempty"`
	// Disabled (issue #1085): unidad pausada (no se sondea ni alerta; el
	// status llega como "paused" y la UI la excluye de los desplegables).
	Disabled bool `json:"disabled,omitempty"`
	// SelfExpose (#832): el equipo se expone ÉL MISMO a Home Assistant por
	// MQTT (NetGrip con su MQTT activado). El publisher de flota NO crea
	// dispositivo ni entidades por router en ese caso. Ausente = no se
	// expone (lo hace NetPulse).
	SelfExpose *bool `json:"selfExpose,omitempty"`
	// Type: "glinet"|"openwrt"|"managed-switch"|"external". El frontend lo usa
	// para NO ofrecer reinstall/upgrade de agentes en dispositivos que no usan
	// el agente nativo (scrapers de switches, etc.).
	Type string `json:"type,omitempty"`
	// Site (#2269): sitio de la unidad ("" = sin sitio). Ausente si vacío.
	Site string `json:"site,omitempty"`
	// MultiWan (#2343): conexiones a Internet de la unidad y cuál lleva el
	// tráfico. La topología dibuja las de respaldo al lado de la WAN cuando
	// hay dos o más; con una sola no cambia nada. Ausente si la unidad nunca
	// reportó la sección (el detalle lo llama igual).
	MultiWan *MultiWanInfo `json:"multiWan,omitempty"`
	// Vlans (#1757): bridge VLAN filtering por puerto (id, tagged, pvid y el
	// nombre declarado en LuCI). La topología cruza el puerto del cliente con
	// esta lista para etiquetar su VLAN. Ausente si la unidad no lo reporta.
	Vlans []VlanPort `json:"vlans,omitempty"`
	// InventorySource (#1917): vía que produjo el inventario de esta unidad
	// ("agent", "external", "snmp" o "ssh"). Un inventario leído por SSH es
	// válido, pero no es lo mismo que un push del agente: la UI necesita
	// poder decirlo. Ausente cuando no hay sondeo que lo justifique.
	InventorySource string `json:"inventorySource,omitempty"`
	// InventoryAt (#1917): epoch ms del sondeo que produjo ese inventario,
	// para que la UI pueda enseñar su antigüedad en vez de dar por bueno un
	// dato de hace horas.
	InventoryAt int64 `json:"inventoryAt,omitempty"`
	// InventoryMode (#1917): "auto" | "agent" | "ssh", tal como esta
	// configurada la unidad. La UI lo usa para no ofrecer acciones de agente
	// en una unidad que nunca lo va a tener.
	InventoryMode string `json:"inventoryMode,omitempty"`
	Status        string `json:"status"` // "online"|"warn"|"offline"|"unreachable"
	Health        int    `json:"health"`
	// LatencyMs (#1384): latencia sondeada de la unidad (ping unidad→gateway
	// en no-gateway; latencia WAN en el gateway). Null cuando la fuente no la
	// sondea (agent-only/external/SNMP) - la tabla de enlaces pinta "—".
	LatencyMs *float64 `json:"latencyMs,omitempty"`
	// AccessMissing: el router responde pero el acceso SSH/ubus no está
	// configurado (clave del servidor no autorizada) — issue #257. La UI lo
	// pinta como "sin acceso" en vez de "offline" (config issue, no power).
	AccessMissing bool `json:"accessMissing,omitempty"`
	// HostKeyChanged: el host presenta una clave SSH distinta a la registrada
	// (issue #603). Se rechaza la conexión (posible MITM) hasta que el admin
	// confirme el re-onboard explícito tras verificar fuera de banda.
	HostKeyChanged bool `json:"hostKeyChanged,omitempty"`
	// StatusReason (#1703): código estable del motivo de caída de una unidad
	// empujada por una integración (p. ej. RouterOS): credenciales rechazadas,
	// endpoint ausente (firmware viejo), conexión rechazada o pusher parado.
	// Lo inyecta EnrichOverview desde la tabla router_integrations y el log
	// del pusher; la UI lo traduce y solo lo pinta con la unidad caída.
	StatusReason string `json:"statusReason,omitempty"`
	// StatusReasonMsg (#1703): texto crudo del último error registrado del
	// pusher, para el tooltip junto al motivo traducido.
	StatusReasonMsg string `json:"statusReasonMsg,omitempty"`
	// VitalsAvailable: false cuando la fuente de datos del router no puede
	// reportar métricas de sistema (#441): switches sondeados por SNMP (#309)
	// o pushers externos por beacon/scraper (#291). En ese caso CPU/RAM/Temp
	// van a null y la UI no los pinta. Ausente = vitals disponibles.
	VitalsAvailable *bool `json:"vitalsAvailable,omitempty"`
	// SnmpEnabled: true si el router se sondea por SNMP (#309). Distingue un
	// managed-switch sondeado por SNMP (que sí reporta contadores de bytes →
	// la UI pinta bps) de un beacon/external que solo reporta tramas (fps)
	// (#661). Ausente/false = no se sondea por SNMP.
	SnmpEnabled bool `json:"snmpEnabled,omitempty"`
	// sparklineFromPorts: la unidad no tiene serie nativa de throughput (SNMP
	// o pusher external), así que su línea de 24 h se rellena desde
	// port_series. No se serializa (#1741).
	sparklineFromPorts bool
	CPU                *int   `json:"cpu"`
	RAM                *int   `json:"ram"`
	Temp               *int   `json:"temp"`
	Uptime             string `json:"uptime"` // "<d>d <h>h" | "—"
	Clients            int    `json:"clients"`
	// BandSplit: clientes online por banda (2.4/5/6 GHz + cable) — issue #645.
	// Misma fuente que Clients (mismo recuento), suma ≤ Clients (los clientes
	// con banda desconocida "—" no caen en ninguna banda).
	BandSplit *demoBandSplit `json:"bandSplit,omitempty"`
	// HasWifi (#2517): la unidad tiene radios WiFi según el último sondeo
	// conocido (la caché anti-parpadeo de radios conserva el último dato
	// bueno). No depende de los clientes: un AP sin estaciones sigue siendo
	// un AP. Ausente = sin sondeo todavía; la UI da el beneficio de la duda.
	HasWifi *bool `json:"hasWifi,omitempty"`
	// HotMetric: métrica en umbral, p. ej. "temp" cuando supera el umbral
	// de temperatura del router (issue #716).
	HotMetric string `json:"hotMetric,omitempty"`
	// TempThreshold: umbral efectivo de temperatura alta (°C) resuelto para
	// este router (el configurado o DefaultTempThreshold). Lo usa computeHealth
	// y la UI para pintar el umbral real en el tooltip (issue #716).
	TempThreshold int       `json:"tempThreshold,omitempty"`
	Sparkline     []float64 `json:"sparkline"`
	// Backhaul: medio del uplink del router ("cable"|"wifi"). Ausente =
	// cable/desconocido (router sin wifi o sonda no disponible).
	Backhaul string `json:"backhaul,omitempty"`
	// Lldp: vecino LLDP del puerto de uplink cuando es OTRO router conocido
	// (uplink identificado por LLDP). Ausente si no hay dato — la app lo usa
	// para el sufijo "· LLDP" en la etiqueta del uplink.
	Lldp *LldpInfo `json:"lldp,omitempty"`
	// LldpAvailable: nil = sin dato (lldpd presente o sonda aún no ejecutada);
	// false = lldpd NO está instalado en el router (ErrLldpUnavailable) — la
	// UI muestra el hint "instala lldpd" para identificar switches gestionados
	// (issue #247). Nunca emite true (ausente = OK).
	LldpAvailable *bool `json:"lldpAvailable,omitempty"`
	// LldpHint: aviso de config subóptima del lldpd del router, reportado por
	// el agente (#1369). Código estable (p. ej. "lldpd-bridge-only"); la UI
	// lo traduce. Ausente = sin aviso.
	LldpHint string `json:"lldpHint,omitempty"`
	// Tunnels (#2271): pilas de túnel activas detectadas en la unidad
	// (wireguard|tailscale|zerotier|openvpn|tor). Ausente/vacío con agentes
	// antiguos que no reportan el campo o sin pilas detectadas.
	Tunnels []string `json:"tunnels,omitempty"`
	// TunnelDefault (#2271): pila dueña de la ruta por defecto cuando sale por
	// una interfaz de túnel. Vacío si no la hay o no es de túnel.
	TunnelDefault string `json:"tunnelDefault,omitempty"`
	// LanSubnet (#2270): subred de la LAN de la unidad, normalizada
	// ("192.168.1.0/24"), tomada de la red `lan` o de `br-lan`. Vacío si no se
	// conoce.
	LanSubnet string `json:"lanSubnet,omitempty"`
	// SubnetShared (#2270): nombres de OTRAS unidades de sitio distinto que
	// comparten esa misma subred LAN. Vacío = sin conflicto.
	SubnetShared []string `json:"subnetShared,omitempty"`
	// DefaultRoute (#2269 fase 2): interfaz que lleva la ruta por defecto en la
	// unidad. Con esto se puede decir que unidad es la salida a Internet de su
	// sitio. Vacío con agentes que no lo reportan.
	DefaultRoute string `json:"defaultRoute,omitempty"`
}

// DeviceTotals del overview. NewToday: clientes cuyo alta en device_seen
// (#954) es de hoy; en el demo lo suma deviceTotalsOf sobre IsNew, mismo
// criterio y mismo número.
type DeviceTotals struct {
	Total        int `json:"total"`
	Online       int `json:"online"`
	KnownOffline int `json:"knownOffline"`
	NewToday     int `json:"newToday"`
}

// Device es un cliente de red. Las 12 primeras claves son el contrato base
// (SPEC §2.9); el resto solo existe en demo (ausentes en live).
// SignalDbm es null cuando no hay medida (nunca ausente).
type Device struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// NameSource: evidencia que produjo el nombre visible. Vacío = desconocida.
	NameSource string `json:"nameSource,omitempty"`
	// NameCandidates (#2163 fase 2): todo lo que cada fuente propone para
	// este cliente, en orden de precedencia y sin valores repetidos. Solo
	// viaja cuando hay mas de una: con una sola repetiria nameSource. La
	// seleccion no cambia (esa es la fase de la preferencia).
	NameCandidates []NameCandidate `json:"nameCandidates,omitempty"`
	// NameSourceOverride (#2163): fuente que el usuario eligió a mano para
	// este cliente. Vacío = automática. Viaja para que el formulario muestre
	// lo elegido sin adivinarlo a partir del nombre resuelto.
	NameSourceOverride string      `json:"nameSourceOverride,omitempty"`
	Type               string      `json:"type"`
	Manufacturer       string      `json:"manufacturer"`
	IP                 string      `json:"ip"`
	MAC                macaddr.MAC `json:"mac"`
	RouterID           string      `json:"routerId"`
	Band               string      `json:"band"` // "5 GHz"|"2.4 GHz"|"cable"|"—"
	// WifiIface/SSID (#1757): interfaz AP y red a la que esta asociado un
	// cliente inalambrico. El agente los declara desde iw; vacios cuando la
	// fuente no los expone. La topologia cruza WifiIface con el bridge VLAN
	// filtering del router para etiquetar la VLAN de la estacion.
	WifiIface string `json:"wifiIface,omitempty"`
	SSID      string `json:"ssid,omitempty"`
	// ApBssid (#2570): BSSID del AP al que esta asociada una estacion wifi,
	// tal como lo manda la fuente (el agente, o un controlador que habla por
	// varios APs). ApID/ApName: el nodo del grafo al que resuelve cuando es
	// un AP del mismo router. Vacios si la fuente no lo dice o no hay nodo.
	ApBssid     string    `json:"apBssid,omitempty"`
	ApID        string    `json:"apId,omitempty"`
	ApName      string    `json:"apName,omitempty"`
	SignalDbm   *int      `json:"signalDbm"`
	TrafficMbps float64   `json:"trafficMbps"`
	Online      bool      `json:"online"`
	Sparkline   []float64 `json:"sparkline"`
	// --- topología v5 (FDB/LLDP; omitempty: ausentes si no hay datos) ---
	// Port: puerto físico del bridge donde se aprende la MAC (cableados, FDB).
	Port string `json:"port,omitempty"`
	// PortLabel: nombre amigable del puerto definido en LuCI (issue #258)
	// (`config switchvlan 'port_labels'` en /etc/config/luci). La app lo
	// muestra como nombre preferente sobre Port cuando existe.
	PortLabel string `json:"portLabel,omitempty"`
	// Lldp: identificación del vecino cuando se anuncia por LLDP.
	Lldp *LldpInfo `json:"lldp,omitempty"`
	// WanSide (#1485): la única evidencia de este equipo es una entrada ARP en
	// el puerto WAN del gateway (ONT/módem en bridge tras PPPoE, fuera de toda
	// FDB). Lo dibuja como peer WAN bajo Internet, no como cliente LAN.
	WanSide bool `json:"wanSide,omitempty"`
	// AttachTo: hub del que cuelga en el mapa (router por defecto; id de
	// DistributionNode inferido o de otro Device — hipervisor/switch).
	AttachTo string `json:"attachTo,omitempty"`
	// Facet (NETPULSE-ONE-LEGION): an enabled facet override marks an
	// agent router (target = agent slug, #1485 ids) as another face of
	// THIS device (parent = this MAC). The fold (facet.go) drops the
	// router from the box list and hangs the pointer here so the agent's
	// panels render inside the device's detail view. nil = no facet.
	Facet *DeviceFacet `json:"facet,omitempty"`
	// SpeedMbps: velocidad negociada de la boca donde está enchufado, si la
	// conocemos (boca del switch vía controlador). 0 = desconocida.
	SpeedMbps int `json:"speedMbps,omitempty"`
	// Infra: rol de infraestructura sellado server-side (Fase 4). La app NO
	// infiere: pinta badge si viene. "hypervisor" (host Proxmox/VMware/…),
	// "ct" (contenedor anidado bajo hipervisor), "vm" (máquina virtual, que
	// solo el inventario del hipervisor distingue de un contenedor),
	// "managed-switch" (switch con gestión identificado por LLDP — hoy
	// switch-netgear), "ap" (punto de acceso gestionado, p. ej. reportado
	// por el controlador UniFi).
	Infra string `json:"infra,omitempty"` // "hypervisor"|"ct"|"vm"|"managed-switch"|"ap"
	// Vlan: VLAN del dispositivo cuando la declara una fuente que la conoce y
	// el router no puede verla. Hoy solo el inventario de Proxmox la aporta,
	// leyendo tag=<vid> de la config del invitado (#1757). 0 con
	// VlanKnown = false = sin dato.
	Vlan int `json:"vlan,omitempty"`
	// VlanKnown: una fuente resolvió la VLAN de este dispositivo (el FDB del
	// bridge o el tag= del hipervisor) y el valor de Vlan es su respuesta.
	// Vlan = 0 con VlanKnown = true significa "no está en ninguna VLAN que
	// conozcamos", no "sin dato": el frontend no debe caer al puerto, que en
	// un trunk no dice nada (#1757, el host y los invitados de Proxmox se
	// pintaban con la VLAN de otro invitado).
	VlanKnown bool `json:"vlanKnown,omitempty"`
	// --- mDNS/SSDP fingerprinting (#338) ---
	// MdnsServices: mDNS service types advertised by this device (from umdns).
	// e.g. ["_airplay._tcp", "_raop._tcp"] for an Apple TV.
	MdnsServices []string `json:"mdnsServices,omitempty"`
	// RandomMAC: true if the MAC has the locally-administered bit set
	// (typical of iOS/Android WiFi privacy features).
	RandomMAC bool `json:"randomMac,omitempty"`
	// --- tiempos / overrides ---
	// LeaseRemaining: segundos restantes del lease DHCP (nil si no hay lease).
	LeaseRemaining *int `json:"leaseRemaining,omitempty"`
	// IconOverride: icono manual elegido por el usuario (issue #437).
	IconOverride string `json:"iconOverride,omitempty"`
	// NameOverride/TypeOverride: overrides manuales de nombre visible y tipo
	// (#797). Los valores EFECTIVOS viajan en Name/Type; estos campos llevan
	// el override crudo para que la UI de edición pueda mostrarlo y limpiarlo.
	NameOverride string `json:"nameOverride,omitempty"`
	TypeOverride string `json:"typeOverride,omitempty"`
	// namePinned: el nombre viene de una reserva, un alias o una edición manual.
	// Es interno y nunca viaja en JSON. mDNS no puede sustituirlo por un nombre
	// automático mejor (#2159).
	namePinned bool
	// NotifyOffline (#1354): opt-in del usuario para alertar cuando este
	// dispositivo se desconecta (override persistido notify_offline).
	NotifyOffline bool `json:"notifyOffline,omitempty"`
	// --- extras demo (omitempty = ausentes en live) ---
	Hostname  string `json:"hostname,omitempty"`
	DHCPLease string `json:"dhcpLease,omitempty"`
	// FirstSeenMs/LastSeenMs: epoch ms de la primera/última vez que el server
	// vio al cliente (#954; persistidos en la tabla device_seen). 0/ausente =
	// desconocido. La app formatea en relativo con el locale del usuario; el
	// server NO pre-formatea (lección #899).
	FirstSeenMs int64 `json:"firstSeenMs,omitempty"`
	LastSeenMs  int64 `json:"lastSeenMs,omitempty"`
	// AliasMacs: MACs enlazadas a este cliente (#1151, mismo dispositivo con
	// varias MACs - p. ej. una por SSID). Solo viaja en el canónico.
	AliasMacs    []macaddr.MAC `json:"aliasMacs,omitempty"`
	Traffic24hRx string        `json:"traffic24hRx,omitempty"`
	Traffic24hTx string        `json:"traffic24hTx,omitempty"`
	Adguard      *bool         `json:"adguard,omitempty"` // puntero: demo emite true/false explícito; live lo omite (paridad Node)
	Group        string        `json:"group,omitempty"`
	// IsNew: el alta del registro device_seen (#954) es de hoy. Lo fijan
	// applyDeviceSeen y ghostDevices leyendo first_seen; la app lo usa para el
	// pill "Nuevo" y para el "+N hoy" de deviceTotals.newToday.
	IsNew bool `json:"isNew,omitempty"`
	// NewThisWeek: el alta cayó en los últimos 7 días (ventana móvil). Es el
	// tile "New (7 days)"; en el canon demo viene a mano junto a los tres
	// IsNew (que también son de esta semana).
	NewThisWeek bool `json:"newThisWeek,omitempty"`
}

// LldpInfo identifica un vecino que se anuncia por LLDP (switch gestionado,
// AP, host…). Campos del `lldpcli -f json show neighbors`.
type LldpInfo struct {
	Chassis  string `json:"chassis,omitempty"`
	Mgmt     string `json:"mgmt,omitempty"`
	Caps     string `json:"caps,omitempty"`
	PortDesc string `json:"portDesc,omitempty"`
}

// DistributionNode: puerto físico con varias MACs aprendidas en el FDB.
// "inferred" = OUI heterogéneo (switch o bridge desconocido, sin IP);
// "hypervisor" = OUI de hipervisor (Proxmox/VMware/Hyper-V/KVM) → sus
// CTs/VMs se anidan bajo el host en el mapa;
// "managed" = identificado por LLDP (vecino anunciado en ese puerto cuya
// chassis-MAC está entre las aprendidas): lleva Name (chassis), Ip (mgmt)
// y Lldp con las capacidades/puerto remoto anunciados.
type DistributionNode struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"` // "inferred"|"hypervisor"|"managed"
	RouterID string `json:"routerId"`
	Port     string `json:"port"`
	// Parent: id de otro DistributionNode del que cuelga este switch en una
	// cadena LLDP switch→switch (issue #300). Vacío = cuelga del router
	// (RouterID), como siempre.
	Parent string `json:"parent,omitempty"`
	// PortLabel: nombre amigable del puerto definido en LuCI (issue #258).
	// Preferente sobre Port cuando existe.
	PortLabel string `json:"portLabel,omitempty"`
	MacCount  int    `json:"macCount"`
	// HostDeviceID: hipervisor → id del Device host (Proxmox…), si es cliente.
	HostDeviceID string `json:"hostDeviceId,omitempty"`
	Name         string `json:"name,omitempty"`
	Ip           string `json:"ip,omitempty"` // managed: mgmt-ip anunciada por LLDP
	// Source: origen del nodo de hipervisor. "" = inferido por L2 (OUI);
	// "proxmox" = sellado con el inventario read-only de la API PVE (#561).
	Source string `json:"source,omitempty"`
	// Instance: instancia Proxmox (multi-endpoint #764) a la que pertenece
	// el host ("casa", "ofi"…); vacío en los inferidos y en single.
	Instance string `json:"instance,omitempty"`
	// Mac: chassis-MAC del vecino cuando kind='managed' (SPEC-CANON D1). La
	// app la usa para excluir del mapa el chip del Device del switch (que
	// existe como Device Y como nodo managed, sin duplicar el render).
	Mac  macaddr.MAC `json:"mac,omitzero"`
	Lldp *LldpInfo   `json:"lldp,omitempty"`
	// SpeedMbps: velocidad negociada del enlace por el que cuelga, cuando
	// alguien la sabe de verdad (hoy: la boca del switch que reporta el
	// controlador UniFi). 0 = no se conoce, y la UI escribe "—" en vez de
	// inventarse un "1 Gbps" que nadie ha medido.
	SpeedMbps int `json:"speedMbps,omitempty"`
	// Role: what the managed box actually is, "switch" or "ap". Kind stays
	// "managed" for both because it drives the layout (a box known by MAC
	// and IP, drawn as a node instead of a client chip), but an access point
	// is not a switch and must not be labelled or drawn as one. Empty on a
	// node whose role is unknown, which reads as a switch, the only thing
	// LLDP inference has ever found.
	Role string `json:"role,omitempty"`
}

// AlertEvent vive en internal/alerts (SPEC-ALERTAS §1: Category/Urgent/Ts);
// el alias mantiene el contrato adapters.AlertEvent para handlers y tests.
type AlertEvent = alerts.AlertEvent

// ViewModelVersion es la versión del view-model de presentación (SPEC-65
// D65-4). La API es un view-model versionado: un cliente debe rechazar/avisar
// si `vm` supera la versión que soporta. Bump = cualquier cambio incompatible
// de forma (añadir campos opcionales NO bumpea).
const ViewModelVersion = 1

// TopologyOverride: capa 2 manual sobre el autodiscover (issue #142). El
// builder la aplica tras inferTopology y antes de buildTopoSemantics.
//   - Kind "hypervisor" (MAC): ese host es un hipervisor; las MACs con OUI
//     de hipervisor del mismo puerto+router se anidan bajo él.
//   - Kind "switch" (MAC): ese equipo es un switch gestionado (aunque sin
//     LLDP); su puerto se convierte en distnode managed.
//   - Kind "attach" (MAC + Parent): el target cuelga de `parent` (hipervisor
//     o switch manual).
type TopologyOverride struct {
	ID        string `json:"id"`
	MAC       string `json:"mac"` // target normalizado (minúsculas, ':')
	Kind      string `json:"kind"`
	Name      string `json:"name,omitempty"`
	Parent    string `json:"parent,omitempty"`
	Enabled   bool   `json:"enabled"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

// TopoSemantics: modelo semántico de la topología (Fase 4). La app conserva
// SOLO la geometría de píxeles; asignaciones de anillo, enlaces y conteos de
// peers ocultos llegan calculados.
type TopoSemantics struct {
	Links []TopoLink `json:"links"`
	// Rings: routerId → ids de Device en su anillo (orden: cableados primero,
	// luego por banda 5GHz/2.4GHz, estable).
	Rings map[string][]string `json:"rings"`
	// HiddenPeers: routerId → nº de clientes no pintados como chip (el "+N").
	HiddenPeers map[string]int `json:"hiddenPeers,omitempty"`
	// WanPeer (#1042): id del Device aguas arriba del gateway (módem/ONT del
	// ISP), identificado porque su IP coincide con la puerta de enlace WAN.
	// El mapa lo dibuja bajo el nodo Internet en vez de como cliente LAN.
	// Vacío si no hay coincidencia.
	WanPeer string `json:"wanPeer,omitempty"`
	// AbsorbedDists (#1374): ids de distnodes inferred absorbidos como sombra
	// de un switch gestionado. El caller filtra su lista con un slice NUEVO:
	// reescribir el backing array compartido duplicaba el último elemento
	// (#1378).
	AbsorbedDists []string `json:"absorbedDists,omitempty"`
}

// TopoLink es un enlace semántico del mapa (sin geometría).
type TopoLink struct {
	From string `json:"from"` // id: router | device | distnode | "internet" | "peer-<wgPeerId>"
	To   string `json:"to"`
	Kind string `json:"kind"`           // "wan"|"uplink"|"wired"|"dist"|"wg"
	Port string `json:"port,omitempty"` // puerto físico si aplica
	// SpeedMbps del enlace cuando el padre la reporta en esa boca (#1321):
	// el padre es un switch sondeado y su EthPort da la velocidad negociada.
	// 0 = desconocida (el front pinta "—" en vez de inventar).
	SpeedMbps int `json:"speedMbps,omitempty"`
	// Evidence (#1325): capa que resolvió el uplink del hijo ("override",
	// "lldp", "device", "fdb"). Vacío = fallback al gateway (sin evidencia:
	// el front no pinta tag). Solo en enlaces kind="uplink".
	Evidence string `json:"evidence,omitempty"`
}

// RoamingDaemon clasifica el daemon de roaming/band-steering activo en la
// red según lo que reportan los routers (#428).
type RoamingDaemon string

const (
	RoamingDaemonNone   RoamingDaemon = "none"
	RoamingDaemonDawn   RoamingDaemon = "dawn"
	RoamingDaemonUsteer RoamingDaemon = "usteer"
	RoamingDaemonBoth   RoamingDaemon = "both"
)

// RoamingAnomaly describe un problema detectado en la configuracion de roaming.
// Se devuelve junto con GET /api/dot11r para pintar avisos en la pestana 802.11r.
type RoamingAnomaly struct {
	Kind     string `json:"kind"`
	SSID     string `json:"ssid,omitempty"`
	Message  string `json:"message"`
	RouterID string `json:"routerId,omitempty"`
}

// Overview es el bundle completo (SPEC §7.8). Ts en SEGUNDOS.
type Overview struct {
	Health       HealthScore    `json:"health"`
	WAN          WAN            `json:"wan"`
	Traffic      TrafficByRange `json:"traffic"`
	Adguard      AdGuardStats   `json:"adguard"`   // fallback inactivo si no configurado (nunca null en live)
	Wireguard    WireGuardStats `json:"wireguard"` // fallback inactivo si error SSH
	Routers      []Router       `json:"routers"`
	DeviceTotals DeviceTotals   `json:"deviceTotals"`
	TopDevices   []Device       `json:"topDevices"` // 5 por trafficMbps desc
	Alerts       []AlertEvent   `json:"alerts"`
	UnreadAlerts int            `json:"unreadAlerts"`
	// ServerUptimeSec: segundos desde el arranque del proceso server. Lo usa
	// el frontend para el período de gracia post-arranque (#887): justo tras
	// un reinicio los agentes aún no han vuelto a empujar y no debe saltar
	// el banner drástico de "agente caído / reinstalar".
	ServerUptimeSec int64 `json:"serverUptimeSec,omitempty"`
	// DistributionNodes: switches/hipervisores inferidos del FDB (topología
	// v5). Vacío/ausente si aún no hay datos FDB: el mapa cuelga los
	// cableados del router (degradación amable).
	DistributionNodes []DistributionNode `json:"distributionNodes,omitempty"`
	// Topology: semántica de topología precalculada (SPEC-65 D65-3). Puntero:
	// ausente en snapshots viejos → la app usa su cálculo actual como fallback.
	Topology *TopoSemantics `json:"topology,omitempty"`
	// Devices: lista completa de dispositivos (misma snapshot que topology.rings).
	// Omitido en snapshots viejos → el frontend sigue usando /api/devices.
	// Cuando está presente, el frontend lo usa en vez de fetch independiente
	// para garantizar consistencia con los anillos de topología.
	Devices []Device `json:"devices,omitempty"`
	// Usteer: disponibilidad de usteer (roaming/band-steering) para decidir si
	// la app muestra la entrada /roaming. Puntero: ausente en snapshots viejos y
	// cuando ningún router tiene usteer → nil = no mostrar la página.
	Usteer *UsteerOverview `json:"usteer,omitempty"`
	// DawnDeprecated: true si algún router sigue reportando DAWN. DAWN ya no
	// se mantiene activamente; la UI muestra un aviso recomendando migrar a
	// usteer (#426).
	DawnDeprecated bool `json:"dawnDeprecated,omitempty"`
	// RoamingDaemon: daemon de roaming/band-steering activo detectado en la
	// red: none, dawn, usteer o both (#428).
	RoamingDaemon RoamingDaemon `json:"roamingDaemon,omitempty"`
	// Orchestration: el menú de orquestación (escritura en routers) está
	// oculto por defecto y solo se muestra si el admin lo activa en Ajustes
	// (#121). Default false (omitempty).
	Orchestration bool `json:"orchestration,omitempty"`
	// VM: versión del view-model (SPEC-65 D65-4). SIEMPRE presente.
	VM int   `json:"vm"`
	Ts int64 `json:"ts"` // floor(now/1000) — SEGUNDOS
}

// UsteerOverview indica si la red tiene usteer (roaming/band-steering)
// disponible. Lo usa el frontend para mostrar/ocultar la entrada /roaming.
type UsteerOverview struct {
	Available bool `json:"available"`
}

// ---------------------------------------------------------------------------
// Re-anchor (issue #403)
// ---------------------------------------------------------------------------

// ReanchorRecommendation describe una sugerencia para mover un cliente WiFi
// a un AP con mejor señal. Los campos siguen la convención del dominio:
// señal en -dBm (más cercano a 0 = mejor).
type ReanchorRecommendation struct {
	MAC                 macaddr.MAC `json:"mac"`
	CurrentBSSID        macaddr.MAC `json:"currentBssid"`
	CurrentHostname     string      `json:"currentHostname"`
	CurrentIface        string      `json:"currentIface"`
	CurrentHost         string      `json:"-"`
	CurrentSignal       int         `json:"currentSignal"`
	RecommendedBSSID    macaddr.MAC `json:"recommendedBssid"`
	RecommendedHostname string      `json:"recommendedHostname"`
	RecommendedIface    string      `json:"recommendedIface"`
	RecommendedSignal   int         `json:"recommendedSignal"`
	DeltaDbm            int         `json:"deltaDbm"`
}

// ReanchorConfig contiene los umbrales de la recomendación.
type ReanchorConfig struct {
	MinRecommendedSignal int `json:"minRecommendedSignal"`
	MinDeltaDbm          int `json:"minDeltaDbm"`
}

// ReanchorResponse es la respuesta de GET /api/wifi-reanchor/recommendations.
type ReanchorResponse struct {
	Daemon          RoamingDaemon            `json:"daemon"`
	Recommendations []ReanchorRecommendation `json:"recommendations"`
}

// RouterDetail (GET /api/routers/:id; SPEC §7.8 y demo §7.1)
// ---------------------------------------------------------------------------

// PerfPoint es un punto de las series de rendimiento {t, cpu, ram, temp}.
type PerfPoint struct {
	T    string  `json:"t"`
	CPU  float64 `json:"cpu"`
	RAM  float64 `json:"ram"`
	Temp float64 `json:"temp"`
}

// PerfSeries son las 3 series del detalle (claves fijas).
type PerfSeries struct {
	H1  []PerfPoint `json:"1h"`
	H24 []PerfPoint `json:"24h"`
	D7  []PerfPoint `json:"7d"`
}

// SfpInfo: diagnóstico digital (DDM/DOM) de un módulo SFP (#313).
type SfpInfo struct {
	Temperature float64 `json:"temperature"`
	Voltage     float64 `json:"voltage,omitempty"`
	TxPower     float64 `json:"txPower"`
	RxPower     float64 `json:"rxPower"`
	Vendor      string  `json:"vendor,omitempty"`
	PartNumber  string  `json:"partNumber,omitempty"`
	Present     bool    `json:"present"`
}

// EthPort es una boca ethernet ({id, label, up, speed?} + enriquecimiento de
// vecino en el detalle: connectedTo/deviceMac/detail, SPEC §7.8 + contadores
// por puerto #305: iface física, bytes/errores acumulados y rates + SFP #313).
// PeerKind* son los valores del contrato PeerKind (EthPort) que el frontend
// traduce (#1039). Un solo sitio de verdad: el consumidor TS los replica en
// app/src/components/routers/routerExtras.ts.
const (
	PeerKindRouterLink     = "router-link"
	PeerKindRouterLinkLLDP = "router-link-lldp"
	PeerKindAPWiFi         = "ap-wifi"
	PeerKindCurated        = "curated"
	PeerKindMAC            = "mac"
	PeerKindInferredSwitch = "inferred-switch"
)

type EthPort struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Up    bool   `json:"up"`
	Speed string `json:"speed,omitempty"` // solo si up ("1 Gbps"|"100 Mbps")
	Iface string `json:"iface,omitempty"` // iface física (/proc/net/dev)
	// #1125: familia para interfaces NO físicas ("lag"|"vlan"|"bridge"|
	// "tunnel"|"virtual"); vacío/ausente = boca física. El frontend las
	// agrupa en la sección colapsada de la tarjeta de puertos.
	Family      string      `json:"family,omitempty"`
	RxBytes     uint64      `json:"rxBytes,omitempty"`
	TxBytes     uint64      `json:"txBytes,omitempty"`
	RxErrs      uint64      `json:"rxErrors,omitempty"`
	TxErrs      uint64      `json:"txErrors,omitempty"`
	RxBps       float64     `json:"rxBps,omitempty"`
	TxBps       float64     `json:"txBps,omitempty"`
	Sfp         *SfpInfo    `json:"sfp,omitempty"`
	ConnectedTo string      `json:"connectedTo,omitempty"`
	DeviceMac   macaddr.MAC `json:"deviceMac,omitzero"`
	// DeviceCount > 0 indica agregación: hay N MACs detrás de la boca y no
	// podemos nombrar un único par (hipervisor o switch). El cliente traduce
	// con su i18n; el server NO pre-formatea (#1036).
	DeviceCount int `json:"deviceCount,omitempty"`
	// PeerKind clasifica cómo se resolvió el par para que el CLIENTE
	// traduzca las plantillas (#1039); "" = par nominal ya traducible tal
	// cual (nombre/IP/alias). Valores en las constantes PeerKind* de abajo.
	PeerKind string `json:"peerKind,omitempty"`
	Detail   string `json:"detail,omitempty"`
	// Snmp indica que el puerto proviene de un switch gestionado por SNMP
	// (issue #414). Se usa para aplicar histeresis temporal en ghost-port.
	Snmp bool `json:"-"`
	// Health: per-port health score (issue #299). Ausente si no se ha
	// calculado (demo sin datos, puertos sin muestras).
	Health *PortHealth `json:"health,omitempty"`
	// LldpPeers (#2182): todos los vecinos que anuncian por LLDP en esta
	// boca, cuando son mas de uno. La etiqueta principal sigue siendo
	// ConnectedTo; esto es lo que la tarjeta lista para no esconder al
	// resto. Ausente en el caso normal (cero o un vecino).
	LldpPeers []LldpInfo `json:"lldpPeers,omitempty"`
}

// Radio agrega una banda wifi ({name, channel, widthMhz, powerDbm, clients}).
type Radio struct {
	Name      string  `json:"name"` // "5 GHz"|"2.4 GHz"
	Channel   int     `json:"channel"`
	WidthMhz  int     `json:"widthMhz"`
	PowerDbm  float64 `json:"powerDbm"`
	Clients   int     `json:"clients"`
	Congested bool    `json:"congested,omitempty"` // solo demo
	// #1213/#1206: ruido de la banda y BSSID de la interfaz AP (del agente o
	// de iwinfo vía SSH). nil/vacío = el driver no los reporta.
	NoiseDbm *int        `json:"noiseDbm,omitempty"`
	BSSID    macaddr.MAC `json:"bssid,omitzero"`
}

// Backhaul del AP (null en gateway): {kind:'cable', headline, latencyMs} o el
// objeto wireless de la demo (routerExtras.backhaul). Por eso es `any`.
// El detalle de gateway emite null (nil).

// RouterDetail es la respuesta de GET /api/routers/:id.
// Radios: nil → null (demo sin radios), no-nil vacío → [] (live). Quirk SPEC.
// Backhaul y Extras son `any`: la demo tiene objetos ricos canónicos
// (routerExtras, dataset.js) y el live construye los suyos (SPEC §7.8).
// FdbUplink: el router (hijo) se aprende en el puerto Port del router
// ParentID. Evidencia directa del FDB de los pollers (#1051).
type FdbUplink struct {
	ChildID   string `json:"childId"`
	ParentID  string `json:"parentId"`
	Port      string `json:"port"`
	ChildPort string `json:"childPort,omitempty"`
}

// FleetFdbProvider lo implementan los adapters capaces de exponer la
// evidencia FDB de uplinks de flota (live).
type FleetFdbProvider interface {
	// FleetFdbUplinks: enlaces derivados del FDB de la unidad designada
	// (#1186). infraID vacío o inexistente → vacío.
	FleetFdbUplinks(infraID string, infraMAC macaddr.MAC) map[string]FdbUplink
}

// DiscoveryMode es el modo de descubrimiento de clientes elegido para una red o
// un dispositivo. Solo se guardan los explícitos (On, Off); ausente = Auto.
type DiscoveryMode string

const (
	DiscoveryAuto DiscoveryMode = "auto"
	DiscoveryOn   DiscoveryMode = "on"
	DiscoveryOff  DiscoveryMode = "off"
)

// Explicit indica si el modo es un ajuste explícito (On u Off).
func (m DiscoveryMode) Explicit() bool {
	return m == DiscoveryOn || m == DiscoveryOff
}

// Resolve devuelve si con este modo los vecinos cuentan como clientes, dado lo
// que vale Automático (auto) para esa fila.
func (m DiscoveryMode) Resolve(auto bool) bool {
	switch m {
	case DiscoveryOn:
		return true
	case DiscoveryOff:
		return false
	}
	return auto
}

// DiscoveryKind distingue las filas del panel de descubrimiento.
type DiscoveryKind string

const (
	DiscoveryKindNetwork DiscoveryKind = "network" // red lógica de OpenWrt
	DiscoveryKindDevice  DiscoveryKind = "device"  // dispositivo fuera de toda red
)

// DiscoveryOverrides guarda el modo explícito de descubrimiento de clientes por
// red lógica de OpenWrt y por dispositivo Linux (On | Off; ausente = Auto).
type DiscoveryOverrides struct {
	Networks map[string]DiscoveryMode `json:"networks,omitempty"` // red -> modo
	Devices  map[string]DiscoveryMode `json:"devices,omitempty"`  // dispositivo -> modo
}

// IsZero indica si no hay ningún override explícito guardado, para omitir el
// campo al serializar a JSON con omitzero.
func (d DiscoveryOverrides) IsZero() bool {
	return len(d.Networks) == 0 && len(d.Devices) == 0
}

// DiscoveryIface describe el estado de descubrimiento de clientes en una red
// lógica de OpenWrt o en un dispositivo Linux de respaldo para el detalle del
// router (GET /api/routers/{id}).
type DiscoveryIface struct {
	Kind       DiscoveryKind `json:"kind"`
	Name       string        `json:"name"`              // red o dispositivo
	Devices    []string      `json:"devices,omitempty"` // solo kind=network
	Up         *bool         `json:"up,omitempty"`      // solo kind=network
	Mode       DiscoveryMode `json:"mode"`              // lo guardado
	Auto       bool          `json:"auto"`
	Effective  bool          `json:"effective"`
	Neighbours int           `json:"neighbours"`
}

type RouterDetail struct {
	Router   Router     `json:"router"`
	Ports    []EthPort  `json:"ports"`
	Radios   []Radio    `json:"radios"` // nil → null (demo), [] (live)
	Backhaul any        `json:"backhaul"`
	Series   PerfSeries `json:"series"`
	Clients  []Device   `json:"clients"`
	Extras   any        `json:"extras"`
	// Vlans: VLANs del bridge (issue #315). nil = sin datos (demo/routers
	// sin bridge vlan filtering); slice vacio = sondeo sin VLANs.
	Vlans []VlanPort `json:"vlans,omitempty"`
	// Networks (#1889): las redes logicas de OpenWrt tal como las declara UCI,
	// con su device, subred, VLAN, miembros y el trafico del device.
	Networks []NetworkInfo `json:"networks,omitempty"`
	// MultiWan: the router's internet connections and which one carries
	// traffic — a read-only mirror of what its own panel manages. nil =
	// the router never reported any; an empty uplink list = it reported
	// and there is nothing to show, which is what removes the panel.
	MultiWan *MultiWanInfo `json:"multiWan,omitempty"`
	// OpenPorts (#2671): what the router lets in from the Internet. nil =
	// never reported; an empty list = it reported and nothing is open.
	OpenPorts *OpenPortsInfo `json:"openPorts,omitempty"`
	// Discovery: estado y override de descubrimiento de clientes por red lógica
	// de OpenWrt (o dispositivo Linux de respaldo). nil si aún no hay sondeo.
	Discovery []DiscoveryIface `json:"discovery,omitempty"`
	// Modems (#2408): mobile modems of the unit, as last read at ModemsAt
	// (epoch ms). Absent on a unit without one.
	Modems   []ModemInfo `json:"modems,omitempty"`
	ModemsAt int64       `json:"modemsAt,omitempty"`
	// Workloads (#2227): the nested guests a hypervisor-class host runs,
	// straight from its pusher's `workloads` section - census for the
	// detail page, never clients or graph nodes. nil = the unit never
	// reported the section; an empty item list = it reported, and runs
	// nothing.
	Workloads *WorkloadsInfo `json:"workloads,omitempty"`
	// --- salud del sondeo SNMP (#930): solo routers sondeados por SNMP ---
	// Contadores de éxito/fallo del poll SNMP por router (omitempty: ausente
	// en routers que no se sondean por SNMP).
	SnmpOk         int64  `json:"snmpOk,omitempty"`
	SnmpFail       int64  `json:"snmpFail,omitempty"`
	SnmpConsecFail int64  `json:"snmpConsecFail,omitempty"`
	LastSnmpErr    string `json:"lastSnmpErr,omitempty"`
	// SecurityAdvisories (#2314): CVEs cuyo fix el kernel de la unidad aún no
	// alcanza (visto en el detalle). Ausente cuando no aplica ninguna o el
	// kernel se desconoce; la UI lo trata como "sin aviso".
	SecurityAdvisories []security.Advisory `json:"securityAdvisories,omitempty"`
	// --- solo gateway (demo: solo flint2; live: solo el gateway) ---
	Adguard          *AdGuardStats   `json:"adguard,omitempty"`
	Wireguard        *WireGuardStats `json:"wireguard,omitempty"`
	AdguardSeries24h []AdGuardHour   `json:"adguardSeries24h,omitempty"`
	WANLatency       *WANLatency     `json:"wanLatency,omitempty"`
	WGPeerExtras     any             `json:"wgPeerExtras,omitempty"`
}

// AdGuardHour es un punto de la serie horaria AdGuard del detalle del gateway
// (demo; shape literal de dataset.js buildAdGuardSeries: {t,permitidas,bloqueadas}).
type AdGuardHour struct {
	T          string `json:"t"`
	Permitidas int64  `json:"permitidas"`
	Bloqueadas int64  `json:"bloqueadas"`
}

// WANLatency (solo detalle del gateway, demo).
type WANLatency struct {
	Last24h []float64       `json:"last24h"`
	Stats   WANLatencyStats `json:"stats"`
}

// WANLatencyStats {avgMs, jitterMs, lossPct}.
type WANLatencyStats struct {
	AvgMs    float64 `json:"avgMs"`
	JitterMs float64 `json:"jitterMs"`
	LossPct  float64 `json:"lossPct"`
}

// WGTransfer: total transferido por los peers del túnel, {rx, tx}
// formateados ES. Es la suma de los contadores del `wg show dump`, es decir,
// lo acumulado desde que el túnel (o cada peer) arrancó: WireGuard no guarda
// ventanas y sus contadores de interfaz en /proc/net/dev no se mueven, así
// que no hay forma honesta de recortarlo a 30 días (#2017).
type WGTransfer struct {
	Rx string `json:"rx"`
	Tx string `json:"tx"`
}

// ---------------------------------------------------------------------------
// DAWN (legacy: solo usado por el asesor de re-anclaje, issue #403)
// ---------------------------------------------------------------------------

// DawnClient es un cliente visto por un AP en el hearing map de DAWN.
type DawnClient struct {
	MAC    macaddr.MAC `json:"mac"`
	Signal int         `json:"signal"` // -dBm (ej. -65)
	HT     bool        `json:"ht"`
	VHT    bool        `json:"vht"`
}

// DawnAP es un punto de acceso visto por DAWN.
type DawnAP struct {
	SSID           string       `json:"ssid"`
	BSSID          macaddr.MAC  `json:"bssid"`
	Hostname       string       `json:"hostname"`
	Band           string       `json:"band"` // freq >= 5000 ? "5 GHz" : "2.4 GHz"
	Channel        int          `json:"channel"`
	UtilizationPct float64      `json:"utilizationPct"`
	ClientCount    int          `json:"clientCount"`
	Clients        []DawnClient `json:"clients"`
	Local          bool         `json:"local"`
	Iface          string       `json:"iface"`
}

// ---------------------------------------------------------------------------
// usteer (GET /api/usteer; SPEC §7.6) y AdGuard clients (§2.13)
// ---------------------------------------------------------------------------

// UsteerClient es un cliente WiFi conectado visto por usteer. Signal en -dBm
// (más cercano a 0 = mejor).
type UsteerClient struct {
	MAC    macaddr.MAC `json:"mac"`
	Signal int         `json:"signal"` // -dBm (ej. -65)
}

// UsteerAP es un punto de acceso visto por usteer (local o remoto).
type UsteerAP struct {
	SSID           string         `json:"ssid"`
	BSSID          macaddr.MAC    `json:"bssid"`
	Hostname       string         `json:"hostname"`
	Band           string         `json:"band"`           // freq >= 5000 ? "5 GHz" : "2.4 GHz"
	Freq           int            `json:"freq"`           // MHz
	UtilizationPct int            `json:"utilizationPct"` // load reportado por usteer
	ClientCount    int            `json:"clientCount"`    // n_assoc
	Clients        []UsteerClient `json:"clients"`
	Local          bool           `json:"local"`
	Iface          string         `json:"iface"`
}

// UsteerMesh marca por router si tiene usteer y cuántos APs ve.
type UsteerMesh struct {
	RouterID string `json:"routerId"`
	Name     string `json:"name"`
	Usteer   bool   `json:"usteer"`
	ApsSeen  int    `json:"apsSeen"`
}

// Usteer es la respuesta de /api/usteer (503 si ningún router tiene usteer).
type Usteer struct {
	APs  []UsteerAP   `json:"aps"`
	Mesh []UsteerMesh `json:"mesh"`
}

// ---------------------------------------------------------------------------
// 802.11r (Fast BSS Transition) — Fase 14.3
// ---------------------------------------------------------------------------

// Dot11rIface es una sección wifi-iface de `uci show wireless` con los campos
// relevantes para 802.11r (FT) y sus estándares compañeros (k/v/w) que together
// habilitan el roaming suave en una malla DAWN/hostapd.
type Dot11rIface struct {
	Section string      `json:"section"` // uci section name (wifi2g, wifi5g, guest, ...)
	Device  string      `json:"device"`  // radio0, radio1
	Ifname  string      `json:"ifname"`  // wlan0, wlan1 (puede estar vacío en configs muy nuevas)
	SSID    string      `json:"ssid"`
	MAC     macaddr.MAC `json:"mac"`               // macaddr (BSSID del BSS)
	Channel int         `json:"channel,omitempty"` // mapeado desde radio.channel
	Band    string      `json:"band,omitempty"`    // "2.4 GHz"|"5 GHz" desde radio.band

	// Network es la red del bridge a la que pertenece la iface (lan/guest/iot...)
	// y Disabled si la iface está desactivada (#541): las redes invitadas/iot y
	// las ifaces inactivas no deben contar para usteer.
	Network  string `json:"network,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`

	Encryption string `json:"encryption,omitempty"` // psk2/sae/psk2-mixed...

	// 802.11r (Fast BSS Transition)
	Dot11REnabled      bool   `json:"dot11rEnabled"`
	MobilityDomain     string `json:"mobilityDomain,omitempty"` // 4 hex
	FTOverDS           bool   `json:"ftOverDs"`                 // true=over-the-ds, false=over-the-air
	FTPSKGenerateLocal bool   `json:"ftPskGenerateLocal"`       // true=local PSK, false=RADIUS externo
	PMKR1Push          bool   `json:"pmkR1Push,omitempty"`      // push PMK R1 a otros APs
	NASID              string `json:"nasid,omitempty"`          // solo configs con RADIUS externo

	// 802.11k (Radio Resource Measurement) — vecino de 802.11r para que el
	// cliente sepa a qué AP saltar (beacon report, neighbor report).
	Dot11KEnabled bool `json:"dot11kEnabled,omitempty"`
	// 802.11v (BSS Transition Management) — el AP sugiere al cliente saltar.
	Dot11VEnabled bool `json:"dot11vEnabled,omitempty"`
	BSSTransition bool `json:"bssTransition,omitempty"`
	// 802.11w (Management Frame Protection / PMF) — required por WPA3.
	MFP bool `json:"mfp,omitempty"`
}

// Dot11rRouter es el estado 802.11r de un router: lista de ifaces wifi-iface
// parseadas de su `uci show wireless`. Available=false si SSH falló.
type Dot11rRouter struct {
	RouterID  string        `json:"routerId"`
	Name      string        `json:"name"`
	Available bool          `json:"available"`
	Ifaces    []Dot11rIface `json:"ifaces"`
}

// Dot11rSSID agrega el estado 802.11r por SSID. Lo construye el servidor a
// partir de los ifaces de todos los routers: EnabledEverywhere=true solo si
// TODOS los ifaces con ese SSID tienen ieee80211r=1.
type Dot11rSSID struct {
	SSID               string   `json:"ssid"`
	EnabledEverywhere  bool     `json:"enabledEverywhere"`
	EnabledCount       int      `json:"enabledCount"`
	TotalCount         int      `json:"totalCount"`
	MobilityDomain     string   `json:"mobilityDomain,omitempty"`
	FTOverDS           bool     `json:"ftOverDs"`
	FTPSKGenerateLocal bool     `json:"ftPskGenerateLocal"`
	IfaceCount         int      `json:"ifaceCount"`
	RouterIDs          []string `json:"routerIds"`
}

// Dot11rOverview es la respuesta de GET /api/dot11r. Available=false si ningún
// router tiene 802.11r (el handler devuelve 503 en ese caso, igual que /usteer).
type Dot11rOverview struct {
	Available bool           `json:"available"`
	SSIDs     []Dot11rSSID   `json:"ssids"`
	Routers   []Dot11rRouter `json:"routers"`
	// Anomalies: problemas detectados en la configuración de roaming
	// (mobility domain distinto, FT mode mixto, etc.; #428).
	Anomalies []RoamingAnomaly `json:"anomalies,omitempty"`
}

// ---------------------------------------------------------------------------
// WiFi Survey (canal utilization) — Fase 14.4
// ---------------------------------------------------------------------------

// SurveyChannel es un canal visto por `iw dev wlanX survey dump`: noise floor
// + contadores busy/active/rx/tx. BusyPct = busy/active (uso del canal),
// RxPct/TxPct desglosan parte de ese uso.
type SurveyChannel struct {
	Freq     int     `json:"freq"`     // MHz (2412, 5180, ...)
	Channel  int     `json:"channel"`  // 1, 6, 11, 36, ... (computado desde freq)
	InUse    bool    `json:"inUse"`    // true si la radio está operando en este canal
	NoiseDbm int     `json:"noiseDbm"` // -90, -76, ... (más cercano a 0 = peor)
	BusyPct  float64 `json:"busyPct"`  // busy_time / active_time * 100
	RxPct    float64 `json:"rxPct"`
	TxPct    float64 `json:"txPct"`
}

// SurveyRadio agrupa los canales survey de un device wifi (wlan0, wlan1).
type SurveyRadio struct {
	Device   string          `json:"device"` // wlan0, wlan1
	Band     string          `json:"band"`   // "2.4 GHz"|"5 GHz" (inferido del primer canal)
	Channels []SurveyChannel `json:"channels"`
}

// SurveyRouter es el survey de un router: lista de radios wifi-iface.
// Available=false si SSH falló o si la unidad no tiene survey (entonces
// Reason dice por qué).
type SurveyRouter struct {
	RouterID  string        `json:"routerId"`
	Name      string        `json:"name"`
	Available bool          `json:"available"`
	Reason    string        `json:"reason,omitempty"`
	Radios    []SurveyRadio `json:"radios"`
}

// Motivos por los que una unidad no aporta survey (#1742). Cerrado: la UI
// traduce cada uno a una explicación accionable.
const (
	SurveyReasonAgentNoSurvey  = "agent_no_survey" // el agente no empuja iw survey dump
	SurveyReasonNoSurveyData   = "no_survey_data"  // iw survey dump no devolvió canales
	SurveyReasonSSHUnreachable = "ssh_unreachable" // SSH falló
	SurveyReasonNoWifi         = "no_wifi"         // sin interfaces wifi
	SurveyReasonSnmpOnly       = "snmp_only"       // unidad SNMP, sin SSH ni agente
)

// SurveyOverview es la respuesta de GET /api/survey. Available=false cuando
// ninguna unidad aporta survey; el handler responde 200 igualmente para que
// la UI pueda explicar el motivo de cada una (#1742).
type SurveyOverview struct {
	Available bool           `json:"available"`
	Routers   []SurveyRouter `json:"routers"`
}

// AdguardClient es un cliente configurado en AdGuard GL.iNet (§2.13).
type AdguardClient struct {
	Name              string `json:"name"`
	IP                string `json:"ip"`
	UseGlobalSettings bool   `json:"useGlobalSettings"`
	BlockedServices   int    `json:"blockedServices"`
}

// ---------------------------------------------------------------------------
// Filas de persistencia (poller → DB; NO es JSON de API)
// ---------------------------------------------------------------------------

// MetricsRow es una fila de la tabla metrics (ts lo pone el poller, epoch ms).
// Los *float64 admiten null (primera muestra de cpu/bps, SPEC §7.2).
type MetricsRow struct {
	RouterID  string
	CPU       *float64
	RAM       *float64
	Temp      *float64
	LatencyMs *float64
	RxBps     *float64
	TxBps     *float64
}

// DefaultTempThreshold es el umbral de alerta por temperatura alta (°C)
// cuando un router no lo configura (issue #716). Un router que corre más
// caliente puede fijar el suyo sin ocultar problemas en los más frescos.
const DefaultTempThreshold = 65

// RouterConfig es una fila de la tabla routers (fuente de verdad; is_gateway
// como booleano, orden is_gateway DESC, created_at ASC — SPEC §8.2).
type RouterConfig struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Host string `json:"host"`
	Type string `json:"type"` // "glinet"|"openwrt"|"managed-switch"|"external"
	// Site (#2269): sitio de la unidad, etiqueta libre configurada por el
	// admin. "" = sin sitio.
	Site      string `json:"site,omitempty"`
	IsGateway bool   `json:"is_gateway"`
	AgentOnly bool   `json:"agent_only"`
	// InventoryMode (#1917): "auto" (default), "agent" (solo agente, sin SSH)
	// o "ssh" (nunca esperar agente: inventario por SSH, sin alerta de caida
	// del agente). Derivado de agent_only cuando la fila es anterior.
	InventoryMode string `json:"inventory_mode,omitempty"`
	// DiscoveryOverrides: modo de descubrimiento de clientes por red lógica y
	// por dispositivo Linux ("on" | "off"; ausente = "auto").
	DiscoveryOverrides DiscoveryOverrides `json:"discovery_overrides,omitzero"`
	CreatedAt          int64              `json:"created_at"` // epoch ms
	// FirmwareTarget: versión objetivo configurada por el admin (issue #241).
	// "" = sin comprobar (el live no emite aviso de firmware).
	FirmwareTarget string `json:"firmware_target,omitempty"`
	// SNMP (issue #309): credenciales para sondeo SNMP del switch gestionado.
	// SnmpEnabled activa el poller SNMP; Community es la comunidad SNMPv2c
	// ("" = "public"); Port es el puerto UDP (0 = 161 por defecto).
	SnmpEnabled      bool   `json:"snmp_enabled"`
	SnmpCommunity    string `json:"snmp_community,omitempty"`
	SnmpPort         int    `json:"snmp_port,omitempty"`
	SnmpPollInterval int    `json:"snmp_poll_interval,omitempty"` // segundos; 0 → default 60
	// PollInterval (#2444): cadencia del sondeo SSH de ESTA unidad, en
	// segundos. 0 = sigue el global NETPULSE_POLL_INTERVAL. Existe para los
	// equipos detrás de una conexión medida: bajar la frecuencia de uno solo
	// sin ralentizar la flota. No toca al agente, que empuja con su propia
	// cadencia, ni a SNMP, que ya tiene SnmpPollInterval desde #414.
	PollInterval int `json:"poll_interval,omitempty"`
	// SnmpVersion (#2042): "1", "2c" (default) o "3". Con "3" la comunidad
	// no se usa y mandan los campos USM de abajo.
	SnmpVersion string `json:"snmp_version,omitempty"`
	// Credenciales SNMPv3 (USM). SecurityLevel es "noAuthNoPriv",
	// "authNoPriv" o "authPriv"; los protocolos y passphrases solo se usan
	// a partir del nivel que los requiere.
	SnmpV3User          string `json:"-"`
	SnmpV3SecurityLevel string `json:"-"`
	SnmpV3AuthProto     string `json:"-"`
	SnmpV3AuthPass      string `json:"-"`
	SnmpV3PrivProto     string `json:"-"`
	SnmpV3PrivPass      string `json:"-"`
	// AgentInterval (#1476): cadencia de push del agente en segundos. 0 = el
	// default del agente (30 s). Se escribe en la config UCI del paquete, que
	// es el conffile que sobrevive a un sysupgrade.
	AgentInterval int `json:"agent_interval,omitempty"`
	// Disabled (issue #1085): unidad pausada. No se sondea (SSH/SNMP/agente),
	// no alerta y queda fuera de los desplegables de la UI; el histórico se
	// conserva y la insignia "paused" la distingue en la lista de flota.
	Disabled bool `json:"disabled"`
	// ConsolePolling (issue #863): sondeo HTTP de la consola RTLPlayground del
	// switch. true (default) = el server logra en la consola para fw/uptime/MAC;
	// false = nunca (el firmware tiene una sola sesión global y cada login
	// tumba la sesión humana; #863).
	ConsolePolling bool `json:"console_polling"`
	// SSHPort (issue #605): puerto SSH del router (dropbear en puerto no
	// estándar). 0/ausente → 22. Se usa en el pool, discovery e install.
	SSHPort int `json:"ssh_port,omitempty"`
	// TempThreshold (issue #716): umbral de alerta por temperatura alta (°C)
	// de este router. NULL/ausente = DefaultTempThreshold (65). Un router que
	// corre más caliente sube el suyo sin ocultar problemas en los más frescos.
	TempThreshold *int `json:"temp_threshold,omitempty"`
}

// TempThresholdValue resuelve el umbral efectivo de temperatura alta (°C) de
// este router: el configurado o DefaultTempThreshold si no lo hay (issue #716).
func (c RouterConfig) TempThresholdValue() int {
	if c.TempThreshold != nil && *c.TempThreshold > 0 {
		return *c.TempThreshold
	}
	return DefaultTempThreshold
}

// LogLabel identifica al router en las líneas de log (#951): el nombre que
// se ve en la UI seguido del slug entre paréntesis cuando difieren. Los
// slugs se autogeneran en el alta y no se muestran en la web (salvo el
// título del diálogo de edición), así que una línea de log con solo el slug
// no es atribuible a un dispositivo.
func (c RouterConfig) LogLabel() string {
	name := c.Name
	if name == "" {
		name = c.Host
	}
	if name == "" || name == c.ID {
		return c.ID
	}
	return name + " (" + c.ID + ")"
}

// SSHAddr devuelve el destino `host:port` para conectar por SSH, usando
// SSHPort (default 22). Es lo que recibe el pool (`pool.Run`) y los probes
// que arman `ssh` con `-p`.
func (c RouterConfig) SSHAddr() string {
	port := c.SSHPort
	if port <= 0 {
		port = 22
	}
	return net.JoinHostPort(c.Host, strconv.Itoa(port))
}

// ---------------------------------------------------------------------------
// Snapshotter — la interfaz que consumen handlers, poller y SSE
// ---------------------------------------------------------------------------

// Snapshotter es el contrato del adapter de datos (paridad con la interfaz JS
// de SPEC §7: mode/tick/setRouters/getOverview/getRouters/getRouterDetail/
// getDevices/getAlerts/getMetricsRows/getUsteer/getDot11r/getSurvey/getAdguardClients/close;
// getAdguardRow() está muerto en Node y NO se porta).
//
// Convenciones de retorno (consumidas por internal/httpapi):
//   - GetRouterDetail: (nil, nil) → 404 {"error":"not_found"}.
//   - GetUsteer: (nil, nil) → 503 {"error":"unavailable"}.
//   - GetDot11r: (nil, nil) → 503 {"error":"unavailable"}.
//   - GetSurvey: (nil, nil) → 503 {"error":"unavailable"}.
//   - GetAdguardClients: (nil, nil) → 404 {"error":"not_configured"};
//     (x, err) → 502 {"error":"adguard_error","message":err}.
//   - GetOverview nunca devuelve nil sin error; el handler lo serializa tal
//     cual (shape Overview exacto).
type Snapshotter interface {
	// Mode es "demo" | "live" (lo reportan /api/health y /api/auth/me).
	Mode() string
	// Tick avanza el estado interno (demo: random walk; live: no-op, el
	// sondeo ocurre en GetOverview). Lo llama el poller cada 5 s.
	Tick(ctx context.Context) error
	// SetRouters resincroniza la configuración de routers en caliente (CRUD
	// de /api/config/routers). En demo es no-op.
	SetRouters(list []RouterConfig)
	// GetOverview construye el snapshot completo (single-flight en live).
	GetOverview(ctx context.Context) (*Overview, error)
	// GetRouters lista las tarjetas de router actuales.
	GetRouters(ctx context.Context) []Router
	// GetRouterDetail devuelve el detalle o (nil, nil) si el id no existe.
	GetRouterDetail(ctx context.Context, id string) (*RouterDetail, error)
	// BoardInfoFor devuelve el último ubus system board conocido del router
	// (vía push del agente o sondeo SSH); nil si nunca se ha visto (#477 P2).
	BoardInfoFor(id string) *BoardInfo
	// GetDevices lista todos los dispositivos (sin paginar; la paginación y
	// filtros los aplica el handler de /api/devices).
	GetDevices(ctx context.Context) []Device
	// DismissUnknownDevice silencia la alerta de "dispositivo desconocido"
	// para una MAC (#772 "dejar como anónimo"): la marca como ya avisada en
	// memoria y en kv (sobrevive a reinicios). En demo es no-op.
	DismissUnknownDevice(mac macaddr.MAC)
	// GetAlerts lista las alertas (más recientes primero, máx 100).
	GetAlerts(ctx context.Context) []AlertEvent
	// AlertsEngine expone el motor de alertas (SPEC-ALERTAS §3): config,
	// read-state y UnreadCount viven ahí (server truth).
	AlertsEngine() *alerts.Engine
	// GetMetricsRows devuelve las filas para la tabla metrics del tick
	// actual (el poller solo persiste si Mode() != "demo").
	GetMetricsRows(ctx context.Context) []MetricsRow
	// GetUsteer devuelve la malla usteer o (nil, nil) si no hay usteer.
	GetUsteer(ctx context.Context) (*Usteer, error)
	// KickUsteerClient desconecta un cliente de su AP usteer actual.
	// Devuelve error si no se encuentra o falla el comando hostapd.
	KickUsteerClient(ctx context.Context, mac macaddr.MAC) error
	// GetReanchorRecommendations devuelve recomendaciones de re-anclaje WiFi
	// basadas en usteer (preferido) o DAWN, o (slice vacío, "none", nil) si
	// ningún daemon está disponible.
	GetReanchorRecommendations(ctx context.Context, cfg ReanchorConfig) ([]ReanchorRecommendation, RoamingDaemon, error)
	// GetDot11r devuelve el estado 802.11r (FT) por router y SSID, o
	// (nil, nil) si ningún router lo soporta → el handler responde 503.
	GetDot11r(ctx context.Context) (*Dot11rOverview, error)
	// GetSurvey devuelve la utilización por canal wifi (iw survey dump)
	// por router y radio, o (nil, nil) si ningún router responde → 503.
	GetSurvey(ctx context.Context) (*SurveyOverview, error)
	// GetAdguardClients devuelve los clientes AdGuard, (nil, nil) si no hay
	// cliente configurado, o error → 502.
	GetAdguardClients(ctx context.Context) ([]AdguardClient, error)
	// Close libera recursos (conexiones SSH, clientes HTTP).
	Close() error
}

// NetworkInfo (#1889): una red logica de OpenWrt, la unidad en la que el
// operador piensa cuando mira su router. El trafico es el del device de la
// red; ausente cuando la unidad no reporta contadores.
type NetworkInfo struct {
	Name   string   `json:"name"`
	Device string   `json:"device,omitempty"`
	Proto  string   `json:"proto,omitempty"`
	Subnet string   `json:"subnet,omitempty"`
	Vlan   int      `json:"vlan,omitempty"`
	Ports  []string `json:"ports,omitempty"`
	// ClientMacs (#1942): clientes atribuidos a esta red por puerto FDB, VLAN
	// observada o wifi-iface declarada. Ausente = ninguno atribuible, no "0".
	ClientMacs []macaddr.MAC `json:"clientMacs,omitempty"`
	RxBps      float64       `json:"rxBps,omitempty"`
	TxBps      float64       `json:"txBps,omitempty"`
}
