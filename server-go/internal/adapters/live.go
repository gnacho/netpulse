// live.go — Adapter live (port de src/adapters/index.js, SPEC §7.2-§7.8):
// compone el snapshot por router con degradación elegante (router caído →
// offline + alerta tras 2 fallos seguidos; el resto sigue), single-flight en
// GetOverview (los SSH son lo caro), persistencia de atribución en
// device_attrib (solo wireless) y alertas en memoria (máx 100).
package adapters

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"math"
	"net"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/alerts"
	"github.com/gnacho/netpulse/server-go/internal/config"
	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/deviceevents"
	"github.com/gnacho/netpulse/server-go/internal/logonce"
	"github.com/gnacho/netpulse/server-go/internal/oui"
	"github.com/gnacho/netpulse/server-go/internal/portseries"
	"github.com/gnacho/netpulse/server-go/internal/roamevents"
	"github.com/gnacho/netpulse/server-go/internal/security"
)

// macWarn avisa una sola vez por valor de las MAC inválidas que llegan de
// fuera (sondeos, pushes del agente, descubrimiento): se repiten en cada sondeo.
var macWarn = logonce.New("[netpulse:adapters] ")

// uptimeLabel: "—" cuando ninguna fuente declaró uptime (#55). Un pusher que
// no recoge la sección system.sysinfo dejaba uptimeSec en 0 y la tarjeta
// pintaba "0d 0h", que se lee como un uptime real de cero.
func uptimeLabel(p *routerPolled) string {
	if p == nil || !p.hasUptime {
		return "—"
	}
	return fmtUptime(p.uptimeSec)
}

// fmtUptime: "<d>d <h>h" (index.js:32-36).
func fmtUptime(sec float64) string {
	d := int(sec) / 86400
	h := (int(sec) % 86400) / 3600
	return fmt.Sprintf("%dd %dh", d, h)
}

// bptr: puntero a bool (el view-model usa *bool para distinguir "ausente" de
// "false" explícito, p.ej. Router.LldpAvailable).
func bptr(v bool) *bool { return &v }

// mbps: bps → Mbps 1 decimal (null → 0).
func mbps(bps *float64) float64 {
	if bps == nil {
		return 0
	}
	return math.Round(*bps/1e6*10) / 10
}

// pickGateway: is_gateway → glinet → primero.
func pickGateway(routers []RouterConfig) *RouterConfig {
	for i := range routers {
		if routers[i].IsGateway {
			return &routers[i]
		}
	}
	for i := range routers {
		if routers[i].Type == "glinet" {
			return &routers[i]
		}
	}
	if len(routers) > 0 {
		return &routers[0]
	}
	return nil
}

// gatewayID devuelve el id del gateway, o "" si no hay ninguno.
func gatewayID(gw *RouterConfig) string {
	if gw == nil {
		return ""
	}
	return gw.ID
}

// polledIDs: los ids de las unidades sondeadas (sin entradas nil), ordenados.
func polledIDs(polled map[string]*routerPolled) []string {
	ids := make([]string, 0, len(polled))
	for id, p := range polled {
		if p != nil {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// pickGatewayCfg: same logic as pickGateway but from polled router configs.
func pickGatewayCfg(polled map[string]*routerPolled) *RouterConfig {
	ids := polledIDs(polled)
	for _, id := range ids {
		if polled[id].cfg.IsGateway {
			return &polled[id].cfg
		}
	}
	for _, id := range ids {
		if polled[id].cfg.Type == "glinet" {
			return &polled[id].cfg
		}
	}
	if len(ids) > 0 {
		return &polled[ids[0]].cfg
	}
	return nil
}

// routerPolled es el sondeo de un tick de un router.
type routerPolled struct {
	cfg     RouterConfig
	client  *OpenWrtClient
	sysInfo *SysInfo
	board   *BoardInfo
	cpu     int
	ram     int
	temp    int
	// #1256: SNMP rellena sysDescr (nombre/modelo completo del switch) y,
	// en MikroTik SwOS, la temperatura del chasis (hasTemp). hasTemp
	// distingue "no aplica" de "0 °C" para no pisar el null de #441.
	hasTemp bool
	// hasCpu: mismo contrato que hasTemp para la CPU de los switches SNMP
	// (tabla de procesos Netgear FastPath): sin bandera, el null de #441
	// pisaría la lectura real.
	hasCpu bool
	// hasRam: mismo contrato para la RAM. Solo una fuente que declara memoria
	// (Mem.Total>0 en el payload del agente/pusher) la pone; un SNMP sin
	// lectura de memoria sigue sirviendo nil.
	hasRam bool
	// memHeadroom/hasMemHeadroom (#2407): señal de presión real de memoria
	// (MemAvailable/total), independiente de ram (RSS-based). hasMemHeadroom
	// sigue el mismo contrato que hasRam: solo una fuente que reporta
	// Available>0 la pone.
	memHeadroom    int
	hasMemHeadroom bool
	sysDescr       string
	// sysName (#1256): hostname que el usuario define en el equipo; para
	// SNMP alimenta el Name visible de la unidad en flota.
	sysName string
	// snmpFirmware/snmpModelShort (#1767): identity read from ENTITY-MIB.
	// Empty when the unit has no table, so the sysDescr fallback stays.
	snmpFirmware   string
	snmpModelShort string
	// snmpSoC: chip declarado por la MIB privada del fabricante (#1802). No
	// tiene equivalente genérico en SNMP; nil board = sin chip hasta ahora.
	snmpSoC           string
	flash             string
	firmwareAvailable string
	// tunnels/tunnelDefault (#2271): pilas de túnel activas y dueña de la ruta
	// por defecto, copiadas del SystemData del payload del agente. Vacías con
	// agentes antiguos o fuentes que no reportan la sección.
	tunnels       []string
	tunnelDefault string
	uptimeSec     float64
	// hasUptime: alguna fuente declaró el uptime. Sin este flag, un payload sin
	// system.sysinfo (un pusher que no lo recoge) deja uptimeSec en 0 y la
	// tarjeta pinta "0d 0h", que es un dato falso, no "sin dato" (#55).
	hasUptime bool
	net       *NetDevBps
	leases    []DhcpLease
	// reservations: the `config host` entries of /etc/config/dhcp. They name
	// clients that never take a lease because their address is fixed on the
	// device itself.
	reservations []DhcpReservation
	// glClients (GL.iNet): base de clientes del firmware, superset de las
	// leases. Se usa SOLO para resolver IPs de dispositivos ya conocidos que
	// salen sin IP (dnsmasq sin lease), nunca para crear dispositivos nuevos.
	glClients []DhcpLease
	// arp: MAC→IP de /proc/net/arp (#377). Último recurso de resolución de
	// IP cuando ni el lease ni gl-clients la tienen (DHCP en otro equipo).
	arp map[macaddr.MAC]string
	// arpDevs: MAC→interfaz de la tabla ARP (#1485). Permite distinguir el
	// ARP aprendido en el puerto WAN (primer salto del enlace) del de la LAN.
	arpDevs map[macaddr.MAC]string
	// uplinkDevs: interfaces del uplink de la unidad (L3 y boca), aunque no
	// sea el gateway. A diferencia de wanInfo (solo gateway, #1383) sirven
	// solo para no tomar por clientes a los vecinos del uplink, y son
	// estructurales: un push event-driven sin sección WAN conserva las últimas.
	uplinkDevs []string
	// selfMacs: MACs de identidad del propio equipo aprendidas en sus puertos
	// internos/CPU (#1489). No son clientes y se absorben aunque las vea otro
	// miembro de la flota.
	selfMacs []macaddr.MAC
	// arpStale: the subset of `arp` the kernel remembers without having
	// confirmed (STALE/FAILED/INCOMPLETE). Good enough to resolve an IP,
	// never enough to claim the host is connected -- an entry outlives the
	// device by minutes. Empty when the source could not report states.
	arpStale map[macaddr.MAC]bool
	wireless map[macaddr.MAC]WirelessClient
	ports    []EthPort
	radios   []Radio
	fdb      map[macaddr.MAC]string
	// fdbVlans: MAC → VLAN con la que el bridge aprendió esa MAC (#1757). El
	// PVID de un puerto dice por dónde entra una trama sin etiquetar, no en
	// qué VLAN vive el cliente: solo este dato lo dice. Vacío = sin dato (el
	// bridge no tiene VLAN filtering, o la sonda es por SSH y no lo reporta).
	fdbVlans map[macaddr.MAC]int
	// networks: redes logicas declaradas en UCI (#1889).
	networks []probe.UciNetwork
	// netIfaces: interfaces lógicas en ejecución de `ubus call
	// network.interface dump` (lan, wan, wwan, wg0...), usadas por el panel
	// y las reglas de descubrimiento de clientes.
	netIfaces []probe.NetIface
	// wifiNet: ifname inalambrico -> red UCI (#1942). Mismo anti-parpadeo
	// que networks: se conserva la ultima lectura buena.
	wifiNet map[string]string
	// wirelessSide: MACs que el bridge del router aprende en sus propios
	// puertos de radio (wl0.1, wlan0…) pero que la tabla de estaciones no
	// lista (MACs rotadas que siguen emitiendo, backhaul 4-address). El
	// agente las etiqueta con la banda de la radio; aquí mandan sobre el
	// fallback del FDB del gateway, que si no las dibuja como cableadas.
	wirelessSide map[macaddr.MAC]string
	brMac        macaddr.MAC
	latencyMs    *float64
	lossPct      *float64
	// backhaul: "cable"|"wifi"|"" (desconocido → se omite en el contrato).
	backhaul string
	// lldp: vecinos LLDP del tier lento (nil = sin lldpd o sonda fallida).
	lldp []LldpNeighbor
	// lldpUnavailable: lldpd no está instalado en este router (issue #247) →
	// el view-model expone `lldpAvailable:false` para el hint de instalación.
	lldpUnavailable bool
	// lldpHint: aviso de config subóptima reportado por el agente (#1369,
	// p. ej. probe.HintLldpdBridgeOnly). Se recicla con la cache igual que
	// los vecinos; vacío = sin aviso.
	lldpHint string
	// clientBw (#551): contadores nlbwmon por MAC del último payload del
	// agente. nil = nlbwmon no instalado o sonda no disponible (→ la fuente
	// de tráfico por cliente cae a hostapd bytes de wireless).
	clientBw *probe.ClientBwData
	// luci: etiquetas de puertos/VLANs de LuCI (issue #258), si el router las
	// define en /etc/config/luci. Fuente de nombres para la topología.
	luci *probe.LuCILabels
	// wanInfo: estado de la conexión WAN (solo gateway, issue #276). Los APs
	// dejan el struct vacío (sin datos WAN).
	wanInfo probe.WanInfo
	// vlans: VLANs del bridge (issue #315, bridge vlan show). nil = sin
	// datos (router sin bridge vlan filtering o sonda fallida).
	vlans []VlanPort
	// multiWan: the router's several internet connections and which one is
	// carrying traffic, as its own panel manages them. nil = never
	// reported (no such panel, or an older agent); an empty uplink list =
	// reported, and there is nothing to show.
	multiWan *MultiWanInfo
	// openPorts (#2671): openings from the Internet; nil = never reported.
	openPorts *OpenPortsInfo
	// workloads (#2227): the nested guests a hypervisor-class host runs, as
	// its pusher's `workloads` section reports them. Detail-page census
	// data only: these never become clients or graph nodes. nil = never
	// reported.
	workloads *WorkloadsInfo
	// modems (#2408): mobile modems as last read, and when (epoch ms).
	modems   []probe.Modem
	modemsAt int64
	// discovery: mDNS services + randomized MACs (#338). nil = sin datos
	// (umdns no instalado o sonda fallida).
	discovery *discoverySnapshot
	// dawnDetected: el agente reportó una sección DAWN en el payload. Se
	// usa para mostrar el aviso de deprecación (#426).
	dawnDetected bool
	// polledAt (issue #414): epoch ms en que se realizó el sondeo real. Se
	// usa para deduplicar filas de métricas cuando SNMP se cachea.
	polledAt int64
	// agentKind (#441): kind del agente cuyo payload construyó este sondeo
	// ("" = sondeo SSH/SNMP directo). "external" = pusher beacon/scraper sin
	// sección system → sin vitals.
	agentKind string
	// agentStale: agent-only unit whose pusher is past the down-confirm
	// window. The cached payload is still served (#850) but the card reads
	// offline, not online, so it agrees with the probe table.
	agentStale bool
	// selfExpose (#832): el equipo se expone él mismo a Home Assistant por
	// MQTT (NetGrip con su MQTT activado) → el publisher de flota no publica
	// sus entidades por router.
	selfExpose bool
}

// extrasSnapshot es la caché anti-parpadeo por router.
type extrasSnapshot struct {
	ports    []EthPort
	radios   []Radio
	wireless map[macaddr.MAC]WirelessClient
	fdb      map[macaddr.MAC]string
	// fdbVlans: MAC → VLAN del FDB (#1757). Mismo anti-parpadeo que fdb: solo
	// nace del payload del agente y una sonda SSH exitosa lo limpia.
	fdbVlans map[macaddr.MAC]int
	// networks: última lista buena de redes UCI (#1889).
	networks []probe.UciNetwork
	// netIfaces: última lista buena de interfaces lógicas en ejecución.
	netIfaces []probe.NetIface
	// wifiNet: último mapa ifname -> red UCI bueno (#1942).
	wifiNet map[string]string
	// wirelessSide: último hint bueno de MACs detrás de radios propias
	// (ver routerPolled.wirelessSide). Mismo anti-parpadeo que fdb.
	wirelessSide map[macaddr.MAC]string
	luci         *probe.LuCILabels
	vlans        []VlanPort
	// multiWan: last good multi-WAN section. The event-driven pushes carry
	// no such section, and without keeping it the panel would blink out of
	// the page every time a device associates. Unlike wanInfo, which is a
	// live address and must never be recycled, this is structural.
	multiWan *MultiWanInfo
	// openPorts: last good section, same rule as multiWan.
	openPorts *OpenPortsInfo
	// uplinkDevs: las últimas interfaces de uplink conocidas (ver
	// routerPolled.uplinkDevs). Estructurales, como multiWan.
	uplinkDevs []string
	// workloads: last good `workloads` section (#2227). Same anti-blink
	// rule as multiWan: it only ever arrives in a full push, and an
	// event-driven push without it must not empty the panel.
	workloads *WorkloadsInfo
	// modems: last modem reading and its time (see routerPolled.modems).
	modems   []probe.Modem
	modemsAt int64
	// system (#441): última sección system BUENA del payload del agente.
	// Los pushes event-driven (wireless-only) van sin ella; sin este cache
	// las vitales del router parpadeaban a 0 entre pushes completos.
	system *probe.SystemData
	// systemKind: el agent kind (probe.Payload.Kind) que escribió system. El
	// cache se clave solo por ID, y una fuente sin sección system no debe
	// heredar las vitales que confirmó otra fuente del mismo router.
	systemKind string
	// lldp (#489): última sección lldp del payload. Mismo anti-parpadeo:
	// los pushes event-driven van sin ella y la topología no debe perder
	// los switches managed entre pushes completos.
	lldp *probe.LldpData
	// clientBw (#551): última sección clientbw del payload del agente.
	// Los pushes event-driven van sin ella; conservar la última buena evita
	// que la fuente nlbwmon parpadee entre pushes completos.
	clientBw *probe.ClientBwData
}

// backhaulCacheTTL: el medio del uplink cambia muy raro; no se sondea cada 5 s.
const backhaulCacheTTL = 5 * time.Minute

// backhaulCacheEntry: resultado cacheado de la detección de uplink wifi
// (value "" = desconocido/sonda fallida → el campo se omite).
type backhaulCacheEntry struct {
	value string
	at    time.Time
}

// lldpCacheTTL: tier lento LLDP (45 s, como los extras cacheados).
const lldpCacheTTL = 45 * time.Second

// lldpCacheEntry: vecinos LLDP cacheados por router (nil = sin datos).
// unavailable=true cuando lldpd NO está instalado en el router (ErrLldpUnavailable);
// la UI lo usa para el hint "instala lldpd" (issue #247).
type lldpCacheEntry struct {
	neighbors   []LldpNeighbor
	unavailable bool
	at          time.Time
}

// wanInfoCacheTTL: tier lento del estado WAN del gateway. La conexión WAN no
// cambia cada tick; un sondeo cada 60 s sobra y evita martillear ubus.
const wanInfoCacheTTL = 60 * time.Second

// wanInfoCacheEntry: WanInfo e interfaces lógicas cacheados por router (issue #276).
type wanInfoCacheEntry struct {
	dump probe.InterfaceDump
	at   time.Time
}

// Live es el Snapshotter del modo live.
type Live struct {
	cfg  *config.Config
	db   *db.DB
	pool *SSHPool

	mu         sync.Mutex
	surveyMu   sync.Mutex
	surveyRaw  map[string]surveyEntry
	routers    []RouterConfig
	gatewayCfg *RouterConfig
	clients    map[string]*OpenWrtClient
	// #1818: MAC nuevas que aun no han demostrado permanencia (60 s).
	transientMu sync.Mutex
	transient   map[macaddr.MAC]transientSeen

	lastGood    map[string]*Router
	lastStatus  map[string]string
	boardCache  map[string]*BoardInfo
	layoutCache map[string][]PortLayout
	extrasCache map[string]*extrasSnapshot
	// lastAgentIf: /proc/net/dev por iface del ÚLTIMO payload del agente
	// (contadores absolutos + ts) para calcular los rates por boca con el
	// delta entre payloads (issue #305). Protegido por mu.
	lastAgentIf map[string]*agentIfSample
	// lastClientBw (#551): contadores absolutos por (router, mac) de la
	// última muestra observada, para calcular el delta por cliente entre
	// polls. Mapa: routerID → mac → estado. Protegido por mu.
	lastClientBw map[string]map[macaddr.MAC]*clientBwCounter
	// lastObsTs: ts del último payload del agente que alimentó las series
	// por puerto y el PortMonitor (issue #365). Protegido por mu.
	lastObsTs map[string]int64
	// snmpPorts (issue #309): contadores del último poll SNMP por router y
	// puerto. Se usa para calcular rxBps/txBps entre polls sucesivos.
	snmpPorts map[string]map[string]snmpPortSample
	// snmpLastPoll (issue #414): timestamp del último poll SNMP real por router.
	snmpLastPoll map[string]time.Time
	// snmpSurface (#1726): última superficie leída por SNMP (velocidad de
	// boca, errores y LLDP) de las unidades que además van por pusher, para
	// no sondear SNMP en cada push. Protegido por mu.
	snmpSurface map[string]snmpSurfaceEntry
	// fwAlert (#1411): episodio de la alerta de firmware abierto por unidad,
	// sea el target el configurado o la versión que reporta su agente: qué
	// relación se alertó y contra qué versiones. Se abre una vez, se actualiza
	// solo si cambia la versión o el target, y se resuelve al coincidir.
	// Protegido por mu.
	fwAlert map[string]fwAlertState
	// #1444: lista cacheada de releases publicados de OpenWrt (la publica el
	// ReleasesRefresher tras cada chequeo periódico) y episodios abiertos del
	// aviso "target no disponible upstream" (routerID → target alertado).
	fwReleases      []string
	fwReleasesTs    int64
	fwUnknownTarget map[string]string
	// #2346: episodios abiertos del aviso de serie OpenWrt sin soporte de
	// seguridad (routerID → serie alertada). Protegido por mu.
	fwSeriesEOL map[string]string
	// #2407: episodios abiertos del aviso de bajo margen real de memoria
	// (routerID → banda alertada, 1 warn / 2 critical). Protegido por mu.
	memHeadroomAlert map[string]int

	// snmpFdbCount (#928): último conteo de entradas FDB por router SNMP,
	// para loguear solo cuando el resultado cambia.
	snmpFdbCount map[string]int
	// snmpHr (#1725): si el agente de cada router publica HOST-RESOURCES y
	// cuándo se preguntó. Se cachea porque hay agentes que descartan el árbol
	// sin responder, y eso cuesta 10 s por operación.
	snmpHr map[string]snmpHrEntry
	// snmpBrMac (#1036): última MAC base del bridge leída por SNMP por
	// router. Cache para no perderla cuando el equipo no contesta el OID
	// en un poll (la MAC alimenta el matching por MAC de la topología).
	snmpBrMac map[string]macaddr.MAC
	// snmpPollStats (#930): contadores de éxito/fallo del poll SNMP por
	// router (ok, fail, consecFail, timestamps, último error). Protegido
	// por mu; en memoria (no persiste entre reinicios).
	snmpPollStats map[string]*snmpPollStat
	// ping (issue #930): probe ICMP inyectable para el ping de respaldo del
	// sondeo SNMP. SOLO inyección: nil en producción, donde el default lo
	// pone `reachable` (pingHostChecked con respaldo TCP, #2427). Si se
	// rellenara por defecto, `reachable` daría por comprobada toda prueba.
	ping func(host string) bool
	// pingCheck (#2427): variante que además dice si la prueba pudo hacerse.
	// Separada de `ping` para no cambiar el significado de la inyección que ya
	// usaban los tests previos ("el ICMP va y esto contesta, o no").
	pingCheck func(host string) (up, tested bool)
	// tcpCheck (#2430): el respaldo TCP de reachable. Es la única rama que
	// produce el texto equivocado en producción ("responds to ping" tras un
	// dial TCP), y sin inyección solo se puede probar en una máquina donde el
	// ICMP sin privilegios esté prohibido, así que el test se saltaba justo
	// donde está el bug. Como ping y pingCheck: SOLO inyección, nunca
	// rellenada por NewLive.
	tcpCheck func(host string) bool
	// lastPortSample (#2434): marca de tiempo de la muestra de puerto más
	// reciente del router. Devuelve el instante, no la antigüedad, porque la
	// pregunta no es "¿hay datos?" sino "¿llegaron DESPUÉS del último sondeo
	// SNMP que sí funcionó?": si el SNMP está fallando no ha podido escribir
	// esas filas, así que una muestra posterior prueba que hay otra fuente
	// (beacon embebido, agente) sin inventarse umbrales.
	//
	// A diferencia de ping/pingCheck/tcpCheck, SÍ la rellena NewLive: sin
	// implementación real la rama no se recorrería nunca en producción, que es
	// exactamente el defecto que arrastraban #2427 y #2430.
	lastPortSample func(routerID string) (time.Time, bool)
	// lastMetricsTick (#414, generalizado en #2444): polledAt del último tick que se persistió
	// en la tabla metrics, para evitar filas duplicadas cuando se reutiliza un
	// snapshot cacheado (SNMP con su intervalo, o cualquier unidad con cadencia
	// propia desde #2444).
	lastMetricsTick map[string]int64
	lastPolled      map[string]*routerPolled
	failCount       map[string]int
	lastErr         map[string]error // último error del sondeo (issue #257: distinguir sin-acceso de caído)
	// offlineOpen (issue #846): routers con un incidente de offline ABIERTO
	// (alerta emitida y aún no recuperados). Mientras esté abierto no se
	// re-emite la alerta aunque el estado flapee: un incidente = una alerta.
	// recoverStreak: éxitos seguidos del router con el incidente abierto; la
	// recuperación hay que estabilizarla (offlineRecoverTicks) para que un
	// flap breve no cierre el incidente.
	offlineOpen   map[string]bool
	recoverStreak map[string]int
	engine        *alerts.Engine
	wgActive      map[string]bool
	wgActiveSince map[string]time.Time // when each active peer became active (disconnect duration)
	// wgPrimed (#1443): la primera pasada tras el arranque NO emite connects
	// (warmup: los peers activos al boot no son "conexiones"). Antes el
	// warmup se deducía de len(wgActive)>0, que además tragaba la primera
	// conexión real cuando el ciclo previo no tenía ningún peer activo
	// (túnel iniciado por la unidad local tras estar caído).
	wgPrimed bool
	// wgUrgent (#1441): claves de peer (WGPeer.Key) marcadas como urgentes:
	// sus caídas avisan (Urgent=true en la alerta), las del resto solo van al
	// log. Persistido en kv (wgUrgentKey).
	wgUrgent map[string]bool
	// wgUrgentMiss (#1445): ausencias consecutivas del peer en el dump por
	// clave urgente; a wgUrgentPruneMisses seguidas se recoge el flag.
	wgUrgentMiss map[string]int
	// weakStates (#1452): estado del ciclo de vida de la alerta de señal
	// débil por MAC (antes sólo se guardaba el último disparo). La máquina
	// pura vive en alerts.WeakSignalStep.
	weakStates map[macaddr.MAC]alerts.WeakSignalState
	onlineMacs map[macaddr.MAC]bool
	// unknownGrace: ticks consecutivos online+sin nombre (Name == MAC) por
	// MAC. unknownAlerted: MACs que ya dispararon la alerta de desconocido
	// (issue #248, persistido en kv: cada MAC alerta UNA sola vez).
	unknownGrace    map[macaddr.MAC]int
	unknownAlerted  map[macaddr.MAC]bool
	unknownGraceNum int // ticks antes de declarar desconocido (default 3, #234)
	// unverifiedSince: primera vez (unix ms) que una MAC sin ninguna prueba
	// de host se ve en una tabla de reenvío. unverifiedNoted: MACs que ya
	// dejaron su nota informativa (#1873, persistida en kv). unverifiedAfterMs
	// es el umbral en tiempo real (0 = default), no en ticks: la cadencia de
	// sondeo cambia con el kind de la unidad y con la configuración.
	unverifiedSince   map[macaddr.MAC]int64
	unverifiedNoted   map[macaddr.MAC]bool
	unverifiedAfterMs int64
	// #2111: un cliente asociado por WiFi que no tiene IP es un cliente real
	// (la asociación lo prueba) pero sin dirección. wifiNoIPSince/Noted
	// acumulan su persistencia y dejan UNA nota informativa por MAC, sin
	// contador urgente. wifiNoIPAfterMs es el umbral en tiempo real (0 =
	// default), igual que el de #1873.
	wifiNoIPSince   map[macaddr.MAC]int64
	wifiNoIPNoted   map[macaddr.MAC]bool
	wifiNoIPAfterMs int64
	// rdns: reverse DNS fallback for devices nothing else named (rdns.go).
	rdns *rdnsCache
	// impostorActive (#1358): BSSID impostor → alertID emitida. Solo en
	// memoria a propósito: si el server reinicia y el impostor sigue
	// visible, la alerta se re-emite (seguridad prima sobre re-aviso).
	impostorActive map[macaddr.MAC]string
	// impostorAllow (#1400): BSSIDs aprobados a mano como propios (APs
	// conocidos fuera de la flota: UniFi, Omada...). Persistido en kv
	// (impostorAllowKey) para sobrevivir reinicios.
	impostorAllow map[macaddr.MAC]bool
	// impostorEnabled (#1400): interruptor global de la regla de impostores
	// (default true; persistido en kv impostorEnabledKey).
	impostorEnabled bool
	// Presencia wireless (issue #184): devicePresence = MAC → online del
	// último ciclo evaluado; presenceMisses = ticks seguidos sin verse.
	// presenceSeen evita la avalancha del primer ciclo (anti-arranque).
	presenceSeen         bool
	devicePresence       map[macaddr.MAC]bool
	presenceMisses       map[macaddr.MAC]int
	presenceOfflineAfter int // ticks sin verse antes de declarar offline (default 3)
	// presencePruneAfter: ticks sin verse que eliminan la MAC de los mapas
	// (dispositivo que se fue para siempre; ~2h a 5s/tick, issue #206).
	presencePruneAfter int
	// offlineAlert (#1354): seguimiento opt-in de desconexión de dispositivos
	// marcados (notify_offline). offlineOnline marca qué MACs se vieron online
	// alguna vez (línea base del arranque); offlineMisses cuenta ticks offline
	// seguidos antes de confirmar; offlineAlerted evita re-emitir mientras el
	// incidente sigue abierto.
	offlineOnline   map[macaddr.MAC]bool
	offlineMisses   map[macaddr.MAC]int
	offlineAlerted  map[macaddr.MAC]bool
	offlineAlertNum int // ticks offline seguidos antes de emitir (default 3)
	// usteerAvailable: cache de "¿hay usteer en algún router?" para el flag del
	// overview (entrada /roaming). Refrescado asíncronamente (TTL 30s, 1 SSH
	// al gateway) por usteerAvailableCached para no bloquear buildOverview.
	usteerAvailable bool
	usteerCheckedAt time.Time
	usteerChecking  bool
	seenOnlineMacs  bool
	wanDown         map[string]int
	wanDownSince    map[string]time.Time
	// wanStall (#2449): evidencia por router de una dirección de la WAN que
	// lleva horas sin medirse mientras la otra mueve tráfico.
	wanStall map[string]*wanStallWatch
	// uplinkWatch: which internet connection each router was last seen
	// using, per router id, plus a candidate not yet believed. Memory
	// only: after a restart the first poll records in silence rather than
	// announcing a change that happened while nobody was looking.
	uplinkWatch map[string]*uplinkWatch
	// internetExitWatch (#2269): última interfaz confirmada con la ruta por
	// defecto por unidad (la salida a Internet de su sitio) y candidato en
	// observación. Protegido por mu.
	internetExitWatch map[string]*internetExitWatch
	// openPortsSeen (#2671): openings already known per unit, loaded from the
	// kv table on first use. Guarded by mu.
	openPortsSeen map[string]map[string]bool
	backhaulCache     map[string]backhaulCacheEntry
	lldpCache         map[string]lldpCacheEntry
	wanInfoCache      map[string]wanInfoCacheEntry
	// roams derivados (#1740): último salto emitido por MAC, para no rebotar
	// A→B→A cuando buildDevices corre con una foto cacheada del poll
	// (attributedDevices) y la atribución guardada es más nueva. Mutex
	// propio: la derivación ocurre fuera de mu.
	roamMu   sync.Mutex
	lastRoam map[macaddr.MAC]roamMark

	// Agentes nativos (Tier 2): último payload por slug + flag de caída
	// (degradado a SSH tras emitir la alerta, SPEC-AGENTE-PILOTO §1).
	agents           *AgentRegistry
	agentDown        map[string]bool
	agentDownConfirm time.Duration // Dead Man's Switch: confirmar caída tras este periodo sin alertar

	// agentLatest (issue #400): fuente de la versión de referencia por kind
	// del agente ("" = check desactivado); agentOutdatedAlerted evita
	// re-emitir la recuperación ok más de una vez.
	agentLatest          func(kind string) string
	agentOutdatedAlerted map[string]bool
	// #910: último "version|ref" reportado por router para la alerta de
	// desactualizado. EmitOrUpdate notifica en CADA actualización en sitio,
	// así que sin este guard cada push (30 s) reenviaba el push y refrescaba
	// el timestamp: solo se emite cuando el dato realmente cambia.
	agentOutdatedKey map[string]string

	// collectorVersion (issue #2419): versión observada del colector sidecar
	// y si hay colector presente (present=false → sin colector, check apagado).
	// serverVersion es la referencia (build del servidor): el colector y el
	// servidor son el mismo repo, así que la versión del servidor manda.
	// collectorOutdatedAlerted evita re-emitir el cierre más de una vez;
	// collectorOutdatedKey guarda el último "version|ref" para no notificar
	// en bucle (mismo guard que agent-outdated, #910). El colector es ÚNICO,
	// así que son campos escalares y no mapas por router.
	collectorVersion         func() (version string, present bool)
	serverVersion            func() string
	collectorOutdatedAlerted bool
	collectorOutdatedKey     string

	// routerMacs: id → bridge MAC persistida en DB. Permite emparejar un agente
	// con su router aunque el slug elegido por el usuario no coincida con el id
	// autogenerado del router (#282).
	routerMacs map[string]macaddr.MAC

	// sshAuthFailAlerted evita repetir la alerta de "SSH sin clave pero agente
	// vivo" (#281). Se limpia cuando el acceso SSH se recupera.
	sshAuthFailAlerted map[string]bool

	// portMon (issue #303/#307/#308): monitor de estado de puertos para
	// detección de flapping, ghost port y link degradado.
	portMon *PortMonitor

	// suppression (issue #332): grafo de dependencias topológicas para
	// suprimir alertas hijas cuando un router padre está offline.
	suppression *alerts.SuppressionGraph

	// now: reloj inyectable para tests deterministas (nil → time.Now).
	// Mismo patrón que AgentRegistry.SetClock.
	now func() time.Time

	agStd *AdGuardClient
	agGL  *AdGuardGlinetClient
	agKey string

	// PVE (#561/#764): clientes por instancia Proxmox + caché del
	// inventario. Los clientes se reconstruyen si cambia la lista de
	// instancias (pveKey); el inventario se refresca con TTL.
	pveClients []pveInstClient
	pveKey     string
	pveInv     *pveInventory
	pveInvAt   time.Time

	// fdbMemo (#656): última boca REAL donde el FDB vio cada MAC (epoch ms).
	// Los dispositivos callados (AV: TV, receptor, shield…) caducan su entrada
	// FDB a los ~5 min sin hablar y "saltaban" del switch inferido al anchor
	// del gateway entre ticks. La memo se usa SOLO como overlay de inferTopology
	// (nunca para crear presencia/online) mientras la entrada sea fresca.
	fdbMemo map[macaddr.MAC]fdbPortMemo

	// uplinkPorts (#694): clasificación PERSISTENTE de puertos de subida por
	// router (routerID → puertos que ALGUNA VEZ aprendieron una brMac de otro
	// router). Sobrevive a los ticks donde la brMac del AP no está en el FDB
	// del gateway y a los sondeos fallidos, de modo que el puerto gateway→AP
	// siga tratándose como uplink y no como boca local (evita que el gateway
	// pise la memo de un satélite y que el cliente salte al principal).
	uplinkPorts map[string]map[string]bool

	sfMu   sync.Mutex
	sfCall *sfCall
}

type sfCall struct {
	done chan struct{}
	ov   *Overview
	err  error
}

// NewLive crea el adapter live (db puede ser nil en tests).
func NewLive(cfg *config.Config, d *db.DB, initial []RouterConfig, pool *SSHPool) *Live {
	l := &Live{
		cfg:             cfg,
		db:              d,
		pool:            pool,
		now:             time.Now,
		lastGood:        map[string]*Router{},
		lastStatus:      map[string]string{},
		fwAlert:         map[string]fwAlertState{},
		fwSeriesEOL:     map[string]string{},
		fwUnknownTarget: map[string]string{},
		boardCache:      map[string]*BoardInfo{},
		layoutCache:     map[string][]PortLayout{},
		extrasCache:     map[string]*extrasSnapshot{},
		lastAgentIf:     map[string]*agentIfSample{},
		lastClientBw:    map[string]map[macaddr.MAC]*clientBwCounter{},
		lastObsTs:       map[string]int64{},
		snmpPorts:       map[string]map[string]snmpPortSample{},
		snmpLastPoll:    map[string]time.Time{},
		snmpSurface:     map[string]snmpSurfaceEntry{},
		snmpFdbCount:    map[string]int{},
		snmpBrMac:       map[string]macaddr.MAC{},
		snmpHr:          map[string]snmpHrEntry{},
		snmpPollStats:   map[string]*snmpPollStat{},
		// #2427: aquí había `ping: pingHost`, y eso anulaba el arreglo entero
		// en producción: `reachable` veía el campo no nulo, se creía que la
		// prueba siempre se había podido hacer y no llegaba nunca ni al
		// respaldo TCP ni al tercer estado. El default vive ahora dentro de
		// `reachable`, y estos campos quedan SOLO como punto de inyección.
		lastMetricsTick:      map[string]int64{},
		lastPortSample:       lastPortSampleFromDB(d),
		lastPolled:           map[string]*routerPolled{},
		failCount:            map[string]int{},
		lastErr:              map[string]error{},
		offlineOpen:          map[string]bool{},
		recoverStreak:        map[string]int{},
		engine:               alerts.New(d, nil),
		wgActive:             map[string]bool{},
		wgActiveSince:        map[string]time.Time{},
		wgUrgent:             map[string]bool{},
		wgUrgentMiss:         map[string]int{},
		weakStates:           map[macaddr.MAC]alerts.WeakSignalState{},
		onlineMacs:           map[macaddr.MAC]bool{},
		unknownGrace:         map[macaddr.MAC]int{},
		unknownAlerted:       map[macaddr.MAC]bool{},
		unknownGraceNum:      3, // default de #234; el engine/demo puede afinarlo
		unverifiedSince:      map[macaddr.MAC]int64{},
		unverifiedNoted:      map[macaddr.MAC]bool{},
		wifiNoIPSince:        map[macaddr.MAC]int64{},
		wifiNoIPNoted:        map[macaddr.MAC]bool{},
		impostorActive:       map[macaddr.MAC]string{},
		impostorAllow:        map[macaddr.MAC]bool{},
		impostorEnabled:      true,
		devicePresence:       map[macaddr.MAC]bool{},
		presenceMisses:       map[macaddr.MAC]int{},
		presenceOfflineAfter: 3,
		presencePruneAfter:   2000,
		offlineOnline:        map[macaddr.MAC]bool{},
		offlineMisses:        map[macaddr.MAC]int{},
		offlineAlerted:       map[macaddr.MAC]bool{},
		offlineAlertNum:      3,
		wanDown:              map[string]int{},
		wanDownSince:         map[string]time.Time{},
		wanStall:             map[string]*wanStallWatch{},
		uplinkWatch:          map[string]*uplinkWatch{},
		internetExitWatch:    map[string]*internetExitWatch{},
		openPortsSeen:        map[string]map[string]bool{},
		backhaulCache:        map[string]backhaulCacheEntry{},
		lldpCache:            map[string]lldpCacheEntry{},
		wanInfoCache:         map[string]wanInfoCacheEntry{},
		agentDown:            map[string]bool{},
		agentDownConfirm:     3 * time.Minute, // Dead Man's Switch (P6): 3 min por defecto
		agentOutdatedAlerted: map[string]bool{},
		agentOutdatedKey:     map[string]string{},
		routerMacs:           map[string]macaddr.MAC{},
		sshAuthFailAlerted:   map[string]bool{},
		fdbMemo:              map[macaddr.MAC]fdbPortMemo{},
		uplinkPorts:          map[string]map[string]bool{},
		portMon:              NewPortMonitor(cfg != nil && cfg.GhostPortEnabled),
		suppression:          alerts.NewSuppressionGraph(),
	}
	l.loadRouterMacs()
	l.engine.SetSuppression(l.suppression)
	// Migración una vez (attrib_v2): tabla limpia (index.js:385-394)
	if d != nil {
		var flag string
		if err := d.QueryRow("SELECT value FROM kv WHERE key = 'attrib_v2'").Scan(&flag); err == sql.ErrNoRows {
			_, _ = d.Exec("DELETE FROM device_attrib")
			_, _ = d.Exec("INSERT INTO kv (key, value) VALUES ('attrib_v2', '1')")
			log.Printf("[netpulse] device_attrib cleared (attrib_v2: only wireless persists)")
		}
		// issue #248: memoria per-MAC de "desconocido ya alertado", persistida
		// en kv para que un reinicio del servidor no vuelva a alertar las
		// MACs ya conocidas (clave `unknown_alerted:<mac>`).
		if rows, err := d.Query("SELECT key FROM kv WHERE key LIKE 'unknown_alerted:%'"); err == nil {
			for rows.Next() {
				var key string
				if rows.Scan(&key) == nil {
					if m, ok := macaddr.ParseOrWarn(macWarn, "kv.unknown_alerted", strings.TrimPrefix(key, "unknown_alerted:")); ok {
						l.unknownAlerted[m] = true
					}
				}
			}
			rows.Close()
		}
		// #1873: MACs que ya dejaron su nota de baja prioridad, para no
		// repetirla tras un reinicio (clave `unverified_mac_noted:<mac>`).
		if rows, err := d.Query("SELECT key FROM kv WHERE key LIKE 'wifi_noip_noted:%'"); err == nil {
			for rows.Next() {
				var key string
				if rows.Scan(&key) == nil {
					if m, ok := macaddr.ParseOrWarn(macWarn, "kv.wifi_noip_noted", strings.TrimPrefix(key, "wifi_noip_noted:")); ok {
						l.wifiNoIPNoted[m] = true
					}
				}
			}
			rows.Close()
		}
		if rows, err := d.Query("SELECT key FROM kv WHERE key LIKE 'unverified_mac_noted:%'"); err == nil {
			for rows.Next() {
				var key string
				if rows.Scan(&key) == nil {
					if m, ok := macaddr.ParseOrWarn(macWarn, "kv.unverified_mac_noted", strings.TrimPrefix(key, "unverified_mac_noted:")); ok {
						l.unverifiedNoted[m] = true
					}
				}
			}
			rows.Close()
		}
		// #1400: BSSIDs de impostor aprobados a mano, persistidos en kv.
		var allowRaw string
		if err := d.QueryRow("SELECT value FROM kv WHERE key = ?", "impostor_allowlist_v1").Scan(&allowRaw); err == nil {
			var list []string
			if json.Unmarshal([]byte(allowRaw), &list) == nil {
				for _, b := range list {
					if m, ok := macaddr.ParseOrWarn(macWarn, "impostor.allowlist", b); ok {
						l.impostorAllow[m] = true
					}
				}
			}
		}
		// #1400: interruptor global de la regla (ausente = activada).
		var enRaw string
		if err := d.QueryRow("SELECT value FROM kv WHERE key = ?", "alerts.impostor_enabled").Scan(&enRaw); err == nil {
			l.impostorEnabled = enRaw != "0"
		}
	}
	l.restoreOpenEpisodes()
	// #1441: peers marcados como urgentes (persistidos en kv).
	l.loadWGUrgent()
	l.SetRouters(initial)
	// Only a real, non-demo server resolves names: NewLive(nil, ...) in tests
	// and the demo dataset stay off the network.
	if cfg != nil && !cfg.DemoMode {
		l.rdns = newRDNSCache()
	}
	return l
}

// loadRouterMacs carga las MACs persistidas de routers para poder emparejar
// agentes con routers por bridge MAC (#282).
func (l *Live) loadRouterMacs() {
	if l.db == nil {
		return
	}
	l.routerMacs = map[string]macaddr.MAC{}
	rows, err := l.db.Query("SELECT id, mac FROM routers WHERE mac IS NOT NULL AND mac != ''")
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var mac macaddr.MAC
		if rows.Scan(&id, &mac) == nil {
			l.routerMacs[id] = mac
		}
	}
}

// Mode: "live".
func (l *Live) Mode() string { return "live" }

// El rack comprueba FleetFdbProvider en tiempo de ejecución: si la firma
// diverge, los hints de flota desaparecen sin error (pasó con #1190).
var _ FleetFdbProvider = (*Live)(nil)

// FleetFdbUplinks (rack canvas): enlaces derivados del FDB de la unidad
// designada como central para el auto-cableado (#1186/#1190). Cada MAC bridge
// de flota que la central aprende en un puerto es un cable central(puerto) ↔
// unidad(puerto donde la unidad aprende a la central), incluido el propio
// gateway. infraMAC sustituye a la MAC bridge de la central si el sondeo no
// la tiene. Central vacía o sin sondeo → vacío: el auto-cableado no inventa
// nada.
func (l *Live) FleetFdbUplinks(infraID string, infraMAC macaddr.MAC) map[string]FdbUplink {
	l.mu.Lock()
	polled := cloneLastPolled(l.lastPolled)
	l.mu.Unlock()
	out := map[string]FdbUplink{}
	infra := polled[infraID]
	if infraID == "" || infra == nil {
		return out
	}
	ownerOf := map[macaddr.MAC]string{} // MAC bridge → unidad
	for id, p := range polled {
		if p != nil && p.brMac.IsValid() {
			ownerOf[p.brMac] = id
		}
	}
	infraBr := infra.brMac
	if !infraBr.IsValid() {
		infraBr = infraMAC
	}
	for mac, port := range infra.fdb {
		owner, ok := ownerOf[mac]
		if !ok || owner == infraID {
			continue
		}
		childPort := ""
		if child := polled[owner]; child != nil && infraBr.IsValid() {
			childPort = child.fdb[infraBr]
		}
		out[owner] = FdbUplink{ChildID: owner, ParentID: infraID, Port: port, ChildPort: childPort}
	}
	return out
}

// Tick: no-op (el sondeo real ocurre en GetOverview, como el JS).
func cloneLastPolled(src map[string]*routerPolled) map[string]*routerPolled {
	if src == nil {
		return nil
	}
	dst := make(map[string]*routerPolled, len(src))
	for id, p := range src {
		dst[id] = p
	}
	return dst
}

// Tick: en live no hay random walk (el sondeo real ocurre en GetOverview).
// Aprovecha el tick periódico del poller para comprobar el colector sidecar
// (#2419): una consulta barata a su BD, que ya está abierta de solo lectura.
func (l *Live) Tick(context.Context) error {
	l.checkCollectorVersion()
	return nil
}

// Close cierra el pool SSH.
func (l *Live) Close() error {
	l.pool.Close()
	return nil
}

// SetRouters actualiza la lista en caliente y limpia cachés de bajas.
func (l *Live) SetRouters(list []RouterConfig) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.routers = append([]RouterConfig(nil), list...)
	l.gatewayCfg = pickGateway(l.routers)
	l.clients = map[string]*OpenWrtClient{}
	for _, c := range l.routers {
		if !c.AgentOnly {
			l.clients[c.ID] = NewOpenWrtClient(c, l.pool, "root", "")
		}
	}
	ids := map[string]bool{}
	for _, r := range l.routers {
		ids[r.ID] = true
	}
	for id := range l.lastGood {
		if !ids[id] {
			delete(l.lastGood, id)
		}
	}
	for id := range l.lastStatus {
		if !ids[id] {
			delete(l.lastStatus, id)
		}
	}
	for id := range l.boardCache {
		if !ids[id] {
			delete(l.boardCache, id)
		}
	}
	for id := range l.layoutCache {
		if !ids[id] {
			delete(l.layoutCache, id)
		}
	}
	for id := range l.extrasCache {
		if !ids[id] {
			delete(l.extrasCache, id)
		}
	}
	for id := range l.lastAgentIf {
		if !ids[id] {
			delete(l.lastAgentIf, id)
		}
	}
	for id := range l.lastClientBw {
		if !ids[id] {
			delete(l.lastClientBw, id)
		}
	}
	for id := range l.snmpPorts {
		if !ids[id] {
			delete(l.snmpPorts, id)
		}
	}
	for id := range l.snmpLastPoll {
		if !ids[id] {
			delete(l.snmpLastPoll, id)
		}
	}
	for id := range l.snmpBrMac {
		if !ids[id] {
			delete(l.snmpBrMac, id)
		}
	}
	for id := range l.lastMetricsTick {
		if !ids[id] {
			delete(l.lastMetricsTick, id)
		}
	}
	for id := range l.snmpPollStats {
		if !ids[id] {
			delete(l.snmpPollStats, id)
		}
	}
	// lastPolled se reemplaza, no se borra en el sitio: pollAll devuelve el
	// mismo mapa a buildOverview, que lo recorre sin l.mu. Se refresca cfg en
	// una copia superficial para que el detalle y buildDevices apliquen al
	// instante los cambios de configuración sin esperar al próximo sondeo.
	cfgByID := make(map[string]RouterConfig, len(l.routers))
	for _, r := range l.routers {
		cfgByID[r.ID] = r
	}
	nextPolled := make(map[string]*routerPolled, len(l.lastPolled))
	for id, p := range l.lastPolled {
		if cfg, ok := cfgByID[id]; ok {
			if p != nil {
				cp := *p
				cp.cfg = cfg
				p = &cp
			}
			nextPolled[id] = p
		}
	}
	l.lastPolled = nextPolled
	for id := range l.failCount {
		if !ids[id] {
			delete(l.failCount, id)
		}
	}
	for id := range l.lastErr {
		if !ids[id] {
			delete(l.lastErr, id)
		}
	}
	// unknownGrace es per-MAC (no por router): se poda por ausencia en
	// trackUnknownDevices; aquí solo se limpia la lista completa si no queda
	// ningún router (config vacía tras un reset).
	if len(l.routers) == 0 {
		l.unknownGrace = map[macaddr.MAC]int{}
	}
	for id := range l.backhaulCache {
		if !ids[id] {
			delete(l.backhaulCache, id)
		}
	}
	for id := range l.lldpCache {
		if !ids[id] {
			delete(l.lldpCache, id)
		}
	}
	for id := range l.wanInfoCache {
		if !ids[id] {
			delete(l.wanInfoCache, id)
		}
	}
	for id := range l.sshAuthFailAlerted {
		if !ids[id] {
			delete(l.sshAuthFailAlerted, id)
		}
	}
	l.loadRouterMacs()
}

// probeBackhaul detecta el medio del uplink (interfaz STA asociada → "wifi";
// si no → "cable") con caché de 5 min: no se sondea cada tick. Error (router
// sin wifi, ubus caído) → "" cacheado igualmente (el campo se omite y el
// sondeo no se rompe).
func (l *Live) probeBackhaul(routerID string, client *OpenWrtClient) string {
	l.mu.Lock()
	e, ok := l.backhaulCache[routerID]
	l.mu.Unlock()
	if ok && time.Since(e.at) < backhaulCacheTTL {
		return e.value
	}
	value := ""
	if wifi, err := client.GetWirelessUplink(); err == nil {
		value = "cable"
		if wifi {
			value = "wifi"
		}
	}
	l.mu.Lock()
	l.backhaulCache[routerID] = backhaulCacheEntry{value: value, at: time.Now()}
	l.mu.Unlock()
	return value
}

// sshUplinkDevs: los dispositivos de uplink de una unidad sondeada por SSH.
// Si la lectura de ubus no trae uplink (un fallo transitorio, que además se
// cachea un minuto) se conserva la última lista buena, igual que en la vía del
// agente: sin ella, Automático contaría como clientes a los vecinos de la red
// de arriba.
func sshUplinkDevs(wan probe.WanInfo, cached []string) []string {
	if wan.Device != "" || wan.Port != "" {
		return []string{wan.Device, wan.Port}
	}
	return cached
}

// probeWanInfo: estado de la conexión WAN e interfaces lógicas del router
// (issue #276) con caché de 60 s. En routers sin interfaz wan (APs) devuelve
// Wan vacío pero conserva sus interfaces lógicas. Fallo de ubus → vacío
// cacheado (el detalle sigue mostrando lo demás, sin romper).
func (l *Live) probeWanInfo(routerID string, client *OpenWrtClient) probe.InterfaceDump {
	l.mu.Lock()
	e, ok := l.wanInfoCache[routerID]
	l.mu.Unlock()
	if ok && time.Since(e.at) < wanInfoCacheTTL {
		return e.dump
	}
	dump := client.GetInterfaceDump()
	l.mu.Lock()
	l.wanInfoCache[routerID] = wanInfoCacheEntry{dump: dump, at: time.Now()}
	l.mu.Unlock()
	return dump
}

// probeLldp: vecinos LLDP del router con caché de 45 s (tier lento, como los
// extras anti-parpadeo). Error o lldpd ausente → nil (sin datos; el FDB solo
// sigue mandando, comportamiento actual intacto). Devuelve además si lldpd
// NO está instalado (ErrLldpUnavailable) para que el view-model lo exponga
// (issue #247): hint "instala lldpd" en la UI.
func (l *Live) probeLldp(ctx context.Context, routerID string, client *OpenWrtClient) ([]LldpNeighbor, bool) {
	l.mu.Lock()
	e, ok := l.lldpCache[routerID]
	l.mu.Unlock()
	if ok && time.Since(e.at) < lldpCacheTTL {
		return e.neighbors, e.unavailable
	}
	neighbors, err := client.LldpNeighbors(ctx)
	unavailable := false
	if err != nil {
		if errors.Is(err, ErrLldpUnavailable) {
			unavailable = true
		} else {
			log.Printf("[netpulse] LLDP %s: %v", routerID, err)
		}
		neighbors = nil
	}
	l.mu.Lock()
	l.lldpCache[routerID] = lldpCacheEntry{neighbors: neighbors, unavailable: unavailable, at: time.Now()}
	l.mu.Unlock()
	return neighbors, unavailable
}

// getAdguardClient: kv (GL.iNet o estándar remoto) con fallback a .env (AGH estándar).
func (l *Live) getAdguardClient() (std *AdGuardClient, gl *AdGuardGlinetClient) {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := ""
	if l.db != nil {
		mode := "glinet"
		_ = l.db.QueryRow("SELECT value FROM kv WHERE key='adguard_mode'").Scan(&mode)
		var host string
		if err := l.db.QueryRow("SELECT value FROM kv WHERE key='adguard_host'").Scan(&host); err == nil && host != "" {
			user := "root"
			_ = l.db.QueryRow("SELECT value FROM kv WHERE key='adguard_user'").Scan(&user)
			pass := ""
			_ = l.db.QueryRow("SELECT value FROM kv WHERE key='adguard_pass'").Scan(&pass)
			if pass != "" {
				if mode == "standard" {
					port := 3000
					var portStr string
					_ = l.db.QueryRow("SELECT value FROM kv WHERE key='adguard_port'").Scan(&portStr)
					if p, err := strconv.Atoi(portStr); err == nil && p > 0 {
						port = p
					}
					scheme := "http"
					_ = l.db.QueryRow("SELECT value FROM kv WHERE key='adguard_scheme'").Scan(&scheme)
					if scheme != "https" {
						scheme = "http"
					}
					var insecureValue string
					_ = l.db.QueryRow("SELECT value FROM kv WHERE key='adguard_insecure'").Scan(&insecureValue)
					insecure := scheme == "https" && insecureValue == "1"
					url := fmt.Sprintf("%s://%s:%d", scheme, host, port)
					key = "std|" + url + "|" + user + "|" + strconv.FormatBool(insecure)
					if l.agKey != key {
						l.agStd = NewAdGuardClientWithTLS(url, user, pass, insecure)
						l.agGL = nil
					}
				} else {
					key = "gl|" + host + "|" + user
					if l.agKey != key {
						l.agGL = NewAdGuardGlinetClient(host, user, pass, l.pool)
						l.agStd = nil
					}
				}
			}
		}
	}
	if key == "" && l.cfg.Adguard != nil && l.cfg.Adguard.Pass != "" {
		key = "std|" + l.cfg.Adguard.URL
		if l.agKey != key {
			l.agStd = NewAdGuardClientWithTLS(l.cfg.Adguard.URL, l.cfg.Adguard.User, l.cfg.Adguard.Pass, l.cfg.Adguard.InsecureSkipVerify)
			l.agGL = nil
		}
	}
	if key == "" {
		l.agStd = nil
		l.agGL = nil
		l.agKey = ""
		return nil, nil
	}
	if l.agKey != key {
		l.agKey = key
		if strings.HasPrefix(key, "gl|") {
			l.agStd = nil
		} else {
			l.agGL = nil
		}
	}
	return l.agStd, l.agGL
}

// vitalInt descarta un CERO no confirmado (#1947): sin hasTemp/hasCpu/hasRam
// el 0 es "sin sensor", no una lectura. Un valor distinto de cero se mantiene
// para no romper fuentes que no marcan el flag.
func vitalInt(ok bool, v int) *int {
	if !ok && v == 0 {
		return nil
	}
	return &v
}

// vitalFloat es la variante para metrics: el cero sin confirmar no se
// persiste, que era lo que dejaba la grafica de temperatura plana en 0.
func vitalFloat(ok bool, v int) *float64 {
	if !ok && v == 0 {
		return nil
	}
	f := float64(v)
	return &f
}

// histPoint es un punto de metricsHistory {t, down, up, cpu, ram, temp}.
type histPoint struct {
	t              string
	down, up       float64
	cpu, ram, temp int
}

// routerCapBps: techo de plausibilidad del router en bps para bajada y subida
// (#2410). Las filas ya guardadas por encima de ese techo se excluyen al leer
// en vez de borrarse: el clamp de ingesta corta las nuevas, pero un bucket
// envenenado vive un año y seguiría distorsionando el pico, la media y el total
// de 30 días en una instancia que acaba de actualizar. Sin techo conocido
// devuelve infinito y la consulta se comporta como antes.
//
// El techo base es la suma de las bocas del equipo, pero en el gateway lo que
// se mide es la línea, no el equipo: un router con una boca de 2,5 Gbps y tres
// gigabit da un techo de ~6 Gbps y deja pasar 2,5 Gbps de WAN sobre una línea
// de 1 Gbps (#2412). Cuando la velocidad contratada está configurada manda
// ella, que es además la referencia que la app ya usa para la alerta de WAN
// lenta.
func (l *Live) routerCapBps(routerID string) (float64, float64) {
	// La lectura del kv va fuera del lock para no retener el mutex del
	// poller durante una consulta a la BD.
	rxContract := l.contractedCapBps(wanSpeedDownKey)
	txContract := l.contractedCapBps(wanSpeedUpKey)

	l.mu.Lock()
	defer l.mu.Unlock()
	p := l.lastPolled[routerID]
	if p == nil {
		return math.MaxFloat64, math.MaxFloat64
	}
	ports := capBpsOrMax(routerNetCapMbps(p.ports))
	rx, tx := ports, ports
	if gw := pickGatewayCfg(l.lastPolled); gw != nil && gw.ID == routerID {
		rx = minCapBps(rx, rxContract)
		tx = minCapBps(tx, txContract)
	}
	return rx, tx
}

// contractedCapBps traduce una velocidad contratada del kv (en Mbps) al techo
// en bps, con margen para el sobreaprovisionamiento del operador. Devuelve 0
// cuando el ajuste no está puesto, que es lo normal en una instalación recién
// hecha: entonces no hay techo contratado y manda el de las bocas.
func (l *Live) contractedCapBps(key string) float64 {
	if l.db == nil {
		return 0
	}
	var raw string
	if err := l.db.QueryRow("SELECT value FROM kv WHERE key = ?", key).Scan(&raw); err != nil {
		return 0
	}
	mbps, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || mbps <= 0 {
		return 0
	}
	return mbps * 1e6 * contractedSpeedMargin
}

// metricsHistory consulta las métricas históricas (index.js:122-147).
// metricsHistoryBuckets lee el histórico largo desde la escalera de retención
// (metrics_buckets, 5 min → 1 año). Usado para el rango 30d, cuyo raw ya se
// purgó (7 días). Agrega los buckets de 5 min a ventanas de `bucket` ms para
// limitar los puntos devueltos (~120 en 30d con ventanas de 6 h).
func (l *Live) metricsHistoryBuckets(routerID string, span, bucket int64, fmtLabel func(time.Time) string) []histPoint {
	if l.db == nil || routerID == "" {
		return []histPoint{}
	}
	now := time.Now().UnixMilli()
	// #2410: un bucket por encima de lo que cabe en el enlace aplasta el
	// resto de la curva, así que no entra en el punto.
	rxCap, txCap := l.routerCapBps(routerID)
	rows, err := l.db.Query(
		`SELECT (bucket_ts / ?) AS win,
		        MAX(CASE WHEN rx_max <= ? THEN rx_max END) AS rx,
		        MAX(CASE WHEN tx_max <= ? THEN tx_max END) AS tx,
		        AVG(cpu_avg) AS cpu, AVG(ram_avg) AS ram, AVG(temp_avg) AS temp,
		        MIN(bucket_ts) AS t0
		 FROM metrics_buckets WHERE router_id = ? AND bucket_ts >= ?
		 GROUP BY win ORDER BY win`,
		bucket, rxCap, txCap, routerID, now-span)
	if err != nil {
		return []histPoint{}
	}
	defer rows.Close()
	out := []histPoint{}
	for rows.Next() {
		var b, t0 int64
		var rx, tx, cpu, ram, temp sql.NullFloat64
		if err := rows.Scan(&b, &rx, &tx, &cpu, &ram, &temp, &t0); err != nil {
			continue
		}
		hp := histPoint{t: fmtLabel(time.UnixMilli(t0).Local())}
		if rx.Valid {
			hp.down = math.Round(rx.Float64/1e6*10) / 10
		}
		if tx.Valid {
			hp.up = math.Round(tx.Float64/1e6*10) / 10
		}
		if cpu.Valid {
			hp.cpu = int(math.Round(cpu.Float64))
		}
		if ram.Valid {
			hp.ram = int(math.Round(ram.Float64))
		}
		if temp.Valid {
			hp.temp = int(math.Round(temp.Float64))
		}
		out = append(out, hp)
	}
	return out
}

func (l *Live) metricsHistory(routerID, rang string) []histPoint {
	if l.db == nil || routerID == "" {
		return []histPoint{}
	}
	now := time.Now().UnixMilli()
	var span, bucket int64
	var fmtLabel func(time.Time) string
	switch rang {
	case "1h":
		span, bucket = 3600e3, 180e3
		fmtLabel = func(d time.Time) string { return fmt.Sprintf("%02d:%02d", d.Hour(), d.Minute()) }
	case "24h":
		// #2046: 15 min en vez de una hora. 96 puntos siguen siendo legibles
		// en el gráfico y dan la forma real del día (antes se perdían los
		// picos entre horas).
		span, bucket = 86400e3, 900e3
		fmtLabel = func(d time.Time) string { return fmt.Sprintf("%02d:%02d", d.Hour(), d.Minute()) }
	case "7d":
		// #2046: 6 h en vez de un día, 28 puntos. La etiqueta lleva el día y
		// la hora porque con cuatro puntos por día solo el día no distingue.
		// #2062: el día de la semana dependía del idioma (weekdayES lo
		// pintaba en español también en una UI en inglés). El día del mes es
		// neutro y coincide con el formato del rango 30d.
		span, bucket = 7*86400e3, 6*3600e3
		fmtLabel = func(d time.Time) string { return fmt.Sprintf("%02d %02dh", d.Day(), d.Hour()) }
	case "30d":
		span, bucket = 30*86400e3, 6*3600e3
		fmtLabel = func(d time.Time) string { return fmt.Sprintf("%d", d.Day()) }
	default:
		return []histPoint{}
	}
	// Rango 30d: los raw se purgan a los 7 días, así que se lee de la escalera
	// de retención (metrics_buckets). El resto de rangos usa la tabla raw
	// (suficiente y más fino).
	if rang == "30d" {
		return l.metricsHistoryBuckets(routerID, span, bucket, fmtLabel)
	}
	// Mismo techo que el resumen (#2410, #2412): el raw se purga a los siete
	// días, así que sin filtrar al leer una instancia recién actualizada
	// seguiría viendo el pico imposible en el gráfico de 24 h durante toda
	// esa semana, que es justo donde se ve.
	rxCap, txCap := l.routerCapBps(routerID)
	rows, err := l.db.Query(
		`SELECT (ts / ?) AS bucket,
		        MAX(CASE WHEN rx_bps <= ? THEN rx_bps END) AS rx,
		        MAX(CASE WHEN tx_bps <= ? THEN tx_bps END) AS tx,
		        AVG(cpu) AS cpu, AVG(ram) AS ram, AVG(temp) AS temp, MIN(ts) AS t0
		 FROM metrics WHERE router_id = ? AND ts >= ? GROUP BY bucket ORDER BY bucket`,
		bucket, rxCap, txCap, routerID, now-span)
	if err != nil {
		return []histPoint{}
	}
	defer rows.Close()
	out := []histPoint{}
	for rows.Next() {
		var b, t0 int64
		var rx, tx, cpu, ram, temp sql.NullFloat64
		if err := rows.Scan(&b, &rx, &tx, &cpu, &ram, &temp, &t0); err != nil {
			continue
		}
		hp := histPoint{t: fmtLabel(time.UnixMilli(t0).Local())}
		if rx.Valid {
			hp.down = math.Round(rx.Float64/1e6*10) / 10
		}
		if tx.Valid {
			hp.up = math.Round(tx.Float64/1e6*10) / 10
		}
		if cpu.Valid {
			hp.cpu = int(math.Round(cpu.Float64))
		}
		if ram.Valid {
			hp.ram = int(math.Round(ram.Float64))
		}
		if temp.Valid {
			hp.temp = int(math.Round(temp.Float64))
		}
		out = append(out, hp)
	}
	return out
}

// wanDayStats rellena los campos del resumen WAN que solo el modo demo
// calculaba (issue #169): pico de hoy (Mbps + hora), media de bajada y total
// de 24 h, todo desde la tabla raw de métricas del gateway. La hora del pico
// usa el ts de la fila del máximo; media y total salen de wanRangeStat.
// Sin BD, sin gateway o sin datos devuelve los valores cero/"—" de partida.
type wanDayStatsResult struct {
	peakMbps   float64
	peakTime   string
	avgMbps    float64
	totalBytes float64
}

func (l *Live) wanDayStats(gwID string) wanDayStatsResult {
	out := wanDayStatsResult{peakTime: "—"}
	if l.db == nil || gwID == "" {
		return out
	}
	now := time.Now()
	if l.now != nil {
		now = l.now()
	}
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).UnixMilli()
	start24h := now.Add(-24 * time.Hour)

	// #2410: el techo del enlace deja fuera las muestras imposibles, que de
	// lo contrario serían siempre "el pico de hoy".
	capBps, _ := l.routerCapBps(gwID)

	// Pico de hoy: fila con MAX(rx_bps) y su ts (la hora del pico).
	row := l.db.QueryRow(
		`SELECT rx_bps, ts FROM metrics WHERE router_id = ? AND ts >= ? AND rx_bps IS NOT NULL
		 AND rx_bps <= ? ORDER BY rx_bps DESC LIMIT 1`, gwID, startOfDay, capBps)
	var peakBps float64
	var peakTs int64
	if err := row.Scan(&peakBps, &peakTs); err == nil {
		out.peakMbps = math.Round(peakBps/1e6*10) / 10
		out.peakTime = time.UnixMilli(peakTs).Local().Format("15:04")
	}

	// Media y total de 24 h: los mismos del resumen por rango (#2532).
	if st, ok := l.wanRangeStat(gwID, start24h, 24*time.Hour, capBps); ok {
		out.avgMbps = st.AvgMbps
		out.totalBytes = st.TotalBytes
	}
	return out
}

// wanRangeSpans son los rangos que sirve la gráfica de tráfico. La clave es la
// misma que usa el contrato de las series ("1h", "24h", "7d", "30d").
var wanRangeSpans = []struct {
	key  string
	span time.Duration
}{
	{"1h", time.Hour},
	{"24h", 24 * time.Hour},
	{"7d", 7 * 24 * time.Hour},
	{"30d", 30 * 24 * time.Hour},
}

// wanRawRetention: los samples crudos de metrics se purgan a los 7 días, así
// que por encima de eso el resumen sale de metrics_buckets.
const wanRawRetention = 7 * 24 * time.Hour

// wanMaxSampleGap: tiempo máximo que representa una muestra. Un hueco mayor es
// el servidor parado o la unidad sin responder, no tráfico a esa velocidad.
const wanMaxSampleGap = 10 * time.Minute

// wanRangeStats resume el tráfico de bajada del gateway en cada rango (#2047).
// Sale de las muestras, no de los puntos del gráfico: los puntos ya vienen
// agregados (MAX por bucket) y promediarlos daría la media de los picos.
func (l *Live) wanRangeStats(gwID string) map[string]WANRangeStat {
	if l.db == nil || gwID == "" {
		return nil
	}
	now := time.Now()
	if l.now != nil {
		now = l.now()
	}
	// #2410: un solo techo para los cuatro rangos; se calcula aquí porque
	// routerCapBps toma el mutex y no conviene hacerlo cuatro veces.
	capBps, _ := l.routerCapBps(gwID)
	out := make(map[string]WANRangeStat, len(wanRangeSpans))
	for _, r := range wanRangeSpans {
		if st, ok := l.wanRangeStat(gwID, now.Add(-r.span), r.span, capBps); ok {
			out[r.key] = st
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (l *Live) wanRangeStat(gwID string, from time.Time, span time.Duration, capBps float64) (WANRangeStat, bool) {
	if span > wanRawRetention {
		// Largo plazo: cada bucket de 5 min guarda la media del tramo, así que
		// el volumen es SUM(rx_avg) × 300 s entre 8 bits por byte.
		row := l.db.QueryRow(
			`SELECT MAX(rx_max), SUM(rx_avg), SUM(rx_avg * n), SUM(n)
			 FROM metrics_buckets
			 WHERE router_id = ? AND bucket_ts >= ? AND rx_avg IS NOT NULL
			   AND rx_max <= ?`,
			gwID, from.UnixMilli(), capBps)
		var peak, sumAvg, sumAvgN sql.NullFloat64
		var n sql.NullFloat64
		if err := row.Scan(&peak, &sumAvg, &sumAvgN, &n); err != nil || !n.Valid || n.Float64 <= 0 {
			return WANRangeStat{}, false
		}
		st := WANRangeStat{Samples: int64(n.Float64)}
		if peak.Valid {
			st.PeakMbps = math.Round(peak.Float64/1e6*10) / 10
		}
		if sumAvgN.Valid {
			st.AvgMbps = math.Round(sumAvgN.Float64/n.Float64/1e6*10) / 10
		}
		if sumAvg.Valid {
			st.TotalBytes = sumAvg.Float64 * (float64(db.BucketMS) / 1000) / 8
		}
		return st, true
	}

	// Corto plazo: muestras crudas. Cada una vale por el tiempo desde la
	// anterior, con tope: ni un router instalado hace una hora ha transferido
	// 24 h de tráfico, ni lo hubo mientras el servidor estaba parado (#2532).
	row := l.db.QueryRow(
		`SELECT MAX(rx), AVG(rx), COUNT(rx), SUM(rx * MIN(ts - prev, ?))
		 FROM (SELECT rx_bps AS rx, ts, LAG(ts) OVER (ORDER BY ts) AS prev
		       FROM metrics
		       WHERE router_id = ? AND ts >= ? AND rx_bps IS NOT NULL
		         AND rx_bps <= ?)`,
		wanMaxSampleGap.Milliseconds(), gwID, from.UnixMilli(), capBps)
	var peak, avg, bitMs sql.NullFloat64
	var n sql.NullInt64
	if err := row.Scan(&peak, &avg, &n, &bitMs); err != nil || !n.Valid || n.Int64 == 0 {
		return WANRangeStat{}, false
	}
	st := WANRangeStat{Samples: n.Int64}
	if peak.Valid {
		st.PeakMbps = math.Round(peak.Float64/1e6*10) / 10
	}
	if avg.Valid {
		st.AvgMbps = math.Round(avg.Float64/1e6*10) / 10
	}
	if bitMs.Valid {
		st.TotalBytes = bitMs.Float64 / 1000 / 8
	}
	return st, true
}

// pollRouter sondea un router; error si está inalcanzable. Si el router tiene
// agente nativo con payload fresco (Tier 2), el sondeo viene del último push
// y NO se toca SSH; si el agente expiró, se degrada a Tier 0 (SSH) con aviso.
// pollDue dice si a la unidad le toca sondeo según SU cadencia (#2444), y
// devuelve el último sondeo real cuando no le toca.
//
// La referencia es el polledAt de ese último sondeo, no un reloj aparte: así un
// sondeo que falla no deja a la unidad esperando su intervalo (lastPolled
// conserva el anterior, cuyo polledAt ya es viejo, así que al tick siguiente le
// vuelve a tocar y reintenta).
func (l *Live) pollDue(cfg RouterConfig) (*routerPolled, bool) {
	if cfg.PollInterval <= 0 {
		return nil, true // sigue el ticker global
	}
	l.mu.Lock()
	last, hasLast := l.lastPolled[cfg.ID]
	l.mu.Unlock()
	if !hasLast || last == nil {
		return nil, true // nunca se ha sondeado: no hay nada que reutilizar
	}
	// Una entrada con polledAt a 0 (snapshot que no viene de un sondeo real)
	// no necesita guarda aparte: fechada en 1970, el cálculo de abajo da un
	// elapsed de décadas y la unidad sale "due" igual. Se probó con la guarda
	// explícita y resultó ser una rama inalcanzable.
	elapsed := l.now().Sub(time.UnixMilli(last.polledAt))
	if elapsed < time.Duration(cfg.PollInterval)*time.Second {
		return last, false
	}
	return nil, true
}

func (l *Live) pollRouter(ctx context.Context, cfg RouterConfig) (*routerPolled, error) {
	if fresh, p := l.pollRouterAgent(cfg); fresh {
		// Estado WAN del gateway (issue #276). Los agentes nuevos lo traen en
		// el payload; para los viejos queda la sonda SSH (cache de 60 s), que
		// no existe si el router es agent_only.
		l.mu.Lock()
		gw := l.gatewayCfg
		client := l.clients[cfg.ID]
		l.mu.Unlock()
		hasWan := p.wanInfo.Proto != "" || p.wanInfo.IP != "" || p.wanInfo.Gateway != "" || p.wanInfo.IPv6 != ""
		if gw != nil && cfg.ID == gw.ID && client != nil && !hasWan {
			p.wanInfo = l.probeWanInfo(cfg.ID, client).Wan
		}
		// #1726: si la unidad también tiene SNMP configurado, completar con
		// SNMP lo que el payload no puede dar (velocidad de boca, errores,
		// LLDP). Sin esto el ajuste era un no-op silencioso.
		l.mergeSNMPSurface(cfg, p)
		return p, nil
	}
	if cfg.SnmpEnabled {
		return l.pollRouterSNMP(cfg)
	}
	// #2444: la unidad puede llevar su propia cadencia. Si no le toca, se
	// reutiliza el último sondeo REAL sin abrir SSH, igual que #414 hace con
	// SNMP. Va aquí y no arriba a propósito: el agente empuja por su cuenta
	// (saltárselo no ahorra tráfico, solo tira datos ya recibidos) y SNMP tiene
	// su propia puerta. Esta es la ruta que cuesta bytes en el enlace medido.
	if last, due := l.pollDue(cfg); !due {
		return last, nil
	}
	l.mu.Lock()
	client := l.clients[cfg.ID]
	gw := l.gatewayCfg
	layout, hasLayout := l.layoutCache[cfg.ID]
	board, hasBoard := l.boardCache[cfg.ID]
	cached := l.extrasCache[cfg.ID]
	l.mu.Unlock()
	if client == nil {
		return nil, fmt.Errorf("router %s has no client", cfg.ID)
	}

	// Calienta la conexión SSH en serie (equivalente al `ssh true` del JS:
	// las llamadas de abajo multiplexan sobre la conexión ya establecida).
	if _, err := l.pool.Run(cfg.SSHAddr(), "true", 0); err != nil {
		return nil, err
	}
	// Layout de puertos (board.json): se lee una vez y se cachea
	if !hasLayout {
		if lay, err := client.GetPortLayout(); err == nil && len(lay) > 0 {
			layout = lay
			l.mu.Lock()
			l.layoutCache[cfg.ID] = lay
			l.mu.Unlock()
		}
	}
	// sysInfo es la única sonda obligatoria (sin catch en el JS)
	sysInfo, err := client.GetSysInfo()
	if err != nil {
		return nil, err
	}
	cpu, _ := client.GetCPUPercent()
	temp, _ := client.GetTempC()
	// NetDev: total agregado + rates POR IFACE (#305) en una sola lectura.
	netAgg, ifRates := client.GetNetDev()
	ifDump := l.probeWanInfo(cfg.ID, client)
	wanIface, netIfaces := ifDump.Wan, ifDump.Ifaces
	// #2048: el tráfico del router es el de su WAN, no la suma de todas las
	// bocas (que cuenta la bajada dos veces: entra por la WAN y sale por la
	// LAN). Sin WAN identificable se mantiene el agregado.
	// #2418: con PPPoE los contadores que miden los dos sentidos son los de la
	// boca física, no los del device lógico ni los de su VLAN.
	wanRateIface := probe.WanRateIface(wanIface, ifRates)
	wanIface.RateIface = wanRateIface
	net := pickRouterNet(netAgg, wanRateIface, ifRates)
	leases := client.GetDhcpLeases()
	reservations := client.GetDhcpReservations()
	arp, arpStale, arpDevs := client.GetArp()
	// gl-clients (GL.iNet): complementa la resolución de IP donde dnsmasq no
	// tiene lease (issue #5 bug 1). En routers sin el objeto ubus sale vacío
	// — coste: una llamada ubus local por poll.
	glClients := client.GetGlClients()
	wireless := client.GetWirelessClients()
	ports := client.GetEthPorts(layout, ifRates, wanIface.Port)
	// #2410: una tasa que no cabe en los cables del equipo se descarta aquí,
	// antes de que el poller la persista en metrics y el rollup la promueva a
	// un bucket de un año de vida.
	net = dropImplausibleNet(net, routerNetCapMbps(ports))
	radios := client.GetRadios()
	fdb := client.GetBridgeFdb()
	brMac := client.GetBridgeMac()
	// Tier lento: backhaul (5 min) y vecinos LLDP (45 s), ambos cacheados y
	// tolerantes a error (router sin wifi/lldpd → campo ausente, sin romper).
	backhaul := l.probeBackhaul(cfg.ID, client)
	lldp, lldpUnavailable := l.probeLldp(ctx, cfg.ID, client)
	if !hasBoard {
		if b, err := client.GetBoard(); err == nil {
			board = b
			l.mu.Lock()
			l.boardCache[cfg.ID] = b
			l.mu.Unlock()
		}
	}

	// Anti-parpadeo: conserva la última lista buena en sondas puntuales
	// (null = sonda fallida; colección vacía = resultado real).
	if cached == nil {
		cached = &extrasSnapshot{ports: []EthPort{}, radios: []Radio{},
			wireless: map[macaddr.MAC]WirelessClient{}, fdb: map[macaddr.MAC]string{}}
	}
	portsGood := cached.ports
	if len(ports) > 0 {
		portsGood = ports
	}
	radiosGood := cached.radios
	if len(radios) > 0 {
		radiosGood = radios
	}
	wirelessGood := cached.wireless
	if wireless != nil {
		wirelessGood = wireless
	}
	fdbGood := cached.fdb
	if fdb != nil {
		fdbGood = fdb
	}
	// wirelessSide solo nace del payload del agente: en la vía SSH una sonda
	// FDB exitosa lo LIMPIA (nadie lo refresca por este camino y un hint
	// huérfano seguiría atribuyendo MACs rotadas como wireless para siempre);
	// una sonda fallida conserva el cache, mismo anti-parpadeo que fdbGood.
	wsGood := cached.wirelessSide
	if fdb != nil {
		wsGood = nil
	}
	// La VLAN del FDB viaja solo en el payload del agente: la sonda SSH no la
	// lee y una lectura buena sin ella LIMPIA el cache (un valor viejo pintaría
	// al cliente en un segmento que ya dejó).
	fdbVlansGood := cached.fdbVlans
	if fdb != nil {
		fdbVlansGood = nil
	}
	luciGood := cached.luci
	if luci := client.GetLuCILabels(); luci != nil {
		luciGood = luci
	}
	vlansGood := cached.vlans
	if vlans := client.GetBridgeVlans(); vlans != nil {
		vlansGood = vlans
	}
	// #1889: la misma configuracion UCI dice las redes logicas de la unidad.
	networksGood := cached.networks
	if nets := client.GetNetworks(); nets != nil {
		networksGood = nets
	}
	netIfacesGood := cached.netIfaces
	if netIfaces != nil {
		netIfacesGood = netIfaces
	}
	uplinkDevsGood := sshUplinkDevs(wanIface, cached.uplinkDevs)
	// #1942: la config wireless dice a que red pertenece cada iface AP, la
	// unica fuente que atribuye clientes WiFi sin adivinar por el puerto.
	wifiNetGood := cached.wifiNet
	if raw, err := client.pool.Run(client.Host, "uci show wireless", 0); err == nil {
		wifiNetGood = wifiNetworkMap(parseUciWireless(raw))
	}
	l.mu.Lock()
	l.extrasCache[cfg.ID] = &extrasSnapshot{ports: portsGood, radios: radiosGood, wireless: wirelessGood, fdb: fdbGood, fdbVlans: fdbVlansGood, luci: luciGood, vlans: vlansGood, networks: networksGood, netIfaces: netIfacesGood, wifiNet: wifiNetGood, uplinkDevs: uplinkDevsGood}
	l.mu.Unlock()

	// Uso de RAM: #513. Si el agente reporta memory.used (procesos) lo
	// usamos (lo que el usuario percibe como uso real); si no, la fórmula
	// clásica sin caché reclamable (Cached) o MemAvailable. Ver memUsagePct.
	mem := sysInfo.Memory
	ramPct := 0
	if mem.Total > 0 {
		ramPct = memUsagePct(mem.Total, mem.Free, mem.Buffered, mem.Cached, mem.Available, mem.Used)
	}
	// #2407: señal de presión real de memoria (MemAvailable/total), aparte
	// del ramPct de arriba (RSS-based). Ver memHeadroomPct.
	memHeadroom, hasMemHeadroom := memHeadroomPct(mem.Total, mem.Available)

	isGw := gw != nil && cfg.ID == gw.ID
	var latencyMs, lossPct *float64
	if isGw {
		latencyMs, lossPct, _ = client.GetWanLatency("")
	} else if gw != nil {
		latencyMs, _ = client.GetGatewayLatency(gw.Host)
	}
	// Estado WAN solo en el gateway (issue #276), reutilizando el dump ya leído.
	var wanInfo probe.WanInfo
	if isGw {
		wanInfo = wanIface
	}

	cpuV := 0
	if cpu != nil {
		cpuV = *cpu
	}
	tempV := 0
	if temp != nil {
		tempV = *temp
	}
	l.recordPortSamples(cfg.ID, portsGood, time.Now())
	// #551: tráfico por cliente. La vía SSH no sondea nlbwmon (el router
	// gestionado por SSH raramente lo corre); la fuente resuelta es hostapd
	// bytes por estación cuando el driver los expone. Gate de frescura:
	// solo con la sonda wireless de ESTE poll (wireless != nil); si falló y
	// se recicla la cache, los contadores repetidos darían deltas 0.
	if wireless != nil {
		if samples, source, ok := resolveClientBwSources(cfg.ID, wireless, nil); ok {
			l.recordClientBwSamples(cfg.ID, time.Now(), samples, source)
		}
	}
	l.portMon.Observe(cfg.ID, portsGood, l.engine)
	return &routerPolled{
		cfg: cfg, client: client, sysInfo: sysInfo, board: board,
		cpu: cpuV, ram: ramPct, temp: tempV,
		memHeadroom: memHeadroom, hasMemHeadroom: hasMemHeadroom,
		hasCpu: cpu != nil, hasRam: mem.Total > 0, hasTemp: temp != nil,
		uptimeSec: sysInfo.Uptime, net: net, leases: leases, reservations: reservations, arp: arp, arpStale: arpStale, arpDevs: arpDevs, glClients: glClients,
		wireless: wirelessGood, ports: portsGood, radios: radiosGood,
		fdb: withoutBatadvBla(fdbGood), fdbVlans: fdbVlansGood, wirelessSide: wsGood, brMac: brMac, latencyMs: latencyMs, lossPct: lossPct,
		backhaul: backhaul, lldp: lldp, lldpUnavailable: lldpUnavailable,
		luci: luciGood, wanInfo: wanInfo, uplinkDevs: uplinkDevsGood, vlans: vlansGood, networks: networksGood, netIfaces: netIfacesGood, wifiNet: wifiNetGood,
		polledAt: l.now().UnixMilli(),
	}, nil
}

// fwAlertState (#1411): episodio de alerta de firmware abierto para una
// unidad. cmp es el resultado de firmwareCompare que se alertó; installed y
// target recuerdan contra qué se abrió para detectar el cambio de episodio.
type fwAlertState struct {
	cmp       int
	installed string
	target    string
}

// evalFirmwareAlert (#1411/#1412) abre, refresca o resuelve la alerta de
// firmware de una unidad; el target es el configurado o la versión nueva que
// reporta su agente. Un episodio por unidad: se emite al detectarse el
// mismatch (ID estable alert-firmware-<id>), se actualiza en sitio
// (EmitOrUpdate = episodio nuevo notificado) si cambia la versión instalada o
// el target, y se resuelve (modelo #1349) al volver a coincidir. Mientras el
// episodio sigue igual NO se re-emite: el feed no se re-firea cada ciclo. El
// downgrade (target más viejo) alerta con wording propio (#1412).
func (l *Live) evalFirmwareAlert(routerID, name, installed, target string, cmp int) {
	id := "alert-firmware-" + routerID
	l.mu.Lock()
	if l.fwAlert == nil {
		l.fwAlert = map[string]fwAlertState{}
	}
	st, active := l.fwAlert[routerID]
	if cmp == fwMatch {
		delete(l.fwAlert, routerID)
		l.mu.Unlock()
		// Has cubre el episodio persistido tras un reinicio, cuando fwAlert aún
		// está vacío.
		if active || l.engine.Has(id) {
			l.engine.Resolve(id)
		}
		return
	}
	episode := fwAlertState{cmp: cmp, installed: installed, target: target}
	if active && st == episode {
		// Episodio en curso sin cambios: nada que hacer (#1411).
		l.mu.Unlock()
		return
	}
	l.fwAlert[routerID] = episode
	l.mu.Unlock()
	ev := AlertEvent{
		ID: id, Category: alerts.CatSystem, Urgent: false,
		Severity: "warn", RouterID: routerID,
		Vars: map[string]string{"router": name, "firmware": installed, "target": target},
		Time: "just now",
	}
	if cmp == fwOlder {
		ev.Title = "Firmware downgrade target"
		ev.Description = fmt.Sprintf("%s: configured target %q is older than the installed firmware %q", name, target, installed)
		ev.Type = alerts.HintFirmwareDowngrade
		ev.Hint = alerts.HintFor(alerts.HintFirmwareDowngrade)
	} else {
		ev.Title = "Firmware outdated"
		ev.Description = fmt.Sprintf("%s: firmware %q does not match the target %q", name, installed, target)
		ev.Type = alerts.HintFirmware
		ev.Hint = alerts.HintFor(alerts.HintFirmware)
	}
	if !l.engine.EmitOrUpdate(ev) {
		// El motor no la guardó (dedup, silencio, excepción o categoría en
		// "none"): se olvida el episodio para reintentarlo en el siguiente
		// ciclo, salvo que otra goroutine ya haya registrado uno distinto.
		// Con una excepción activa, cada reintento fuera del dedup suma un
		// impacto.
		l.mu.Lock()
		if l.fwAlert[routerID] == episode {
			delete(l.fwAlert, routerID)
		}
		l.mu.Unlock()
	}
}

// SetFirmwareReleases (#1444) publica la lista cacheada de releases
// publicados (la alimenta el ReleasesRefresher tras cada chequeo periódico).
func (l *Live) SetFirmwareReleases(v []string, ts int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fwReleases = append([]string(nil), v...)
	l.fwReleasesTs = ts
}

// firmwareTargetKnown (#1444): ¿figura el target entre los releases
// publicados? Con la lista vacía (chequeo aún sin éxito) NO se gatea: se
// conserva el comportamiento previo en flotas sin salida a
// downloads.openwrt.org.
func (l *Live) firmwareTargetKnown(target string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.fwReleases) == 0 {
		return true
	}
	for _, v := range l.fwReleases {
		if v == target {
			return true
		}
	}
	return false
}

// evalFirmwareUnknownTarget (#1444): episodio del aviso "el target no existe
// upstream" (configuración, no firmware desactualizado). target == "" resuelve
// el episodio (target corregido, retirado o vuelto conocido).
func (l *Live) evalFirmwareUnknownTarget(routerID, name, target string) {
	id := "alert-fw-target-unknown-" + routerID
	l.mu.Lock()
	if l.fwUnknownTarget == nil {
		l.fwUnknownTarget = map[string]string{}
	}
	if target == "" {
		_, active := l.fwUnknownTarget[routerID]
		delete(l.fwUnknownTarget, routerID)
		// Con la lista de releases aún vacía todo target pasa por conocido:
		// no prueba que el aviso de antes del reinicio esté resuelto (#2529).
		known := len(l.fwReleases) > 0
		l.mu.Unlock()
		if active || (known && l.engine.Has(id)) {
			l.engine.Resolve(id)
		}
		return
	}
	if prev, active := l.fwUnknownTarget[routerID]; active && prev == target {
		l.mu.Unlock()
		return
	}
	l.fwUnknownTarget[routerID] = target
	l.mu.Unlock()
	l.engine.EmitOrUpdate(AlertEvent{
		ID: id, Category: alerts.CatSystem, Urgent: false,
		Severity: "warn", RouterID: routerID,
		Title:       "Firmware target not available",
		Description: fmt.Sprintf("%s: configured target %q is not among the published OpenWrt releases", name, target),
		Type:        alerts.HintFirmwareUnknownTarget,
		Vars:        map[string]string{"router": name, "target": target},
		Time:        "just now",
	})
}

// supportedOpenWrtSeries (#2346): serie estable soportada segun la lista de
// releases publicados: la mayor X.Y con al menos un release final (sin -rc).
// Una serie nueva que solo existe en rc aun no cuenta como soportada y la
// anterior sigue siendolo. ok=false = no se puede saber (lista vacia o sin
// versiones parseables): nunca se afirma que la serie sea "fine".
func supportedOpenWrtSeries(releases []string) (string, bool) {
	bestMajor, bestMinor := -1, -1
	for _, raw := range releases {
		v := strings.TrimSpace(raw)
		if v == "" || strings.Contains(v, "-rc") {
			continue
		}
		parts := strings.Split(v, ".")
		if len(parts) < 2 {
			continue
		}
		maj, err1 := strconv.Atoi(parts[0])
		min, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil || maj < 0 || min < 0 {
			continue
		}
		if maj > bestMajor || (maj == bestMajor && min > bestMinor) {
			bestMajor, bestMinor = maj, min
		}
	}
	if bestMajor < 0 {
		return "", false
	}
	return fmt.Sprintf("%d.%d", bestMajor, bestMinor), true
}

// firmwareSeries devuelve la serie X.Y del firmware instalado ("OpenWrt
// 24.10.8 r33051-..." -> "24.10"). false si no hay version parseable.
func firmwareSeries(firmware string) (string, bool) {
	v := parseReleaseVersion(firmware)
	if v == "" {
		return "", false
	}
	parts := strings.Split(v, ".")
	if len(parts) < 2 {
		return "", false
	}
	maj, err1 := strconv.Atoi(parts[0])
	min, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || maj < 0 || min < 0 {
		return "", false
	}
	return fmt.Sprintf("%d.%d", maj, min), true
}

// compareSeries compara dos series X.Y numericamente.
func compareSeries(a, b string) int {
	var an, bn [2]int
	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	for i := 0; i < 2 && i < len(pa); i++ {
		an[i], _ = strconv.Atoi(pa[i])
	}
	for i := 0; i < 2 && i < len(pb); i++ {
		bn[i], _ = strconv.Atoi(pb[i])
	}
	if an[0] != bn[0] {
		if an[0] < bn[0] {
			return -1
		}
		return 1
	}
	if an[1] != bn[1] {
		if an[1] < bn[1] {
			return -1
		}
		return 1
	}
	return 0
}

// isOpenWrtUnitType: solo las unidades que corren firmware OpenWrt tienen
// una serie OpenWrt que vigilar. managed-switch, external y demas tipos no
// cuentan aunque su board traiga una version que parezca X.Y (#2403).
func isOpenWrtUnitType(typ string) bool {
	return typ == "" || typ == "openwrt" || typ == "glinet"
}

// evalFirmwareSeriesEOL (#2346): aviso de serie OpenWrt sin soporte de
// seguridad, independiente del target configurado. Un episodio por unidad
// (ID estable) que se actualiza si cambia la serie y se resuelve cuando la
// serie vuelve a estar soportada. Con la lista de releases vacia o ilegible
// no se puede saber: no se emite ni se resuelve, y se devuelve lo que ya se
// supiera. Devuelve la serie sin soporte ("" si no la hay o no se sabe).
func (l *Live) evalFirmwareSeriesEOL(routerID, name, firmware string) string {
	id := "alert-fw-series-eol-" + routerID
	series, ok := firmwareSeries(firmware)
	if !ok {
		l.clearFirmwareSeriesEOL(routerID, id)
		return ""
	}
	l.mu.Lock()
	supported, known := supportedOpenWrtSeries(l.fwReleases)
	if !known {
		prev := l.fwSeriesEOL[routerID]
		l.mu.Unlock()
		return prev
	}
	if compareSeries(series, supported) >= 0 {
		prev, active := l.fwSeriesEOL[routerID]
		delete(l.fwSeriesEOL, routerID)
		l.mu.Unlock()
		if (active && prev != "") || l.engine.Has(id) { // Has: episodio de antes de un reinicio (#2529)
			l.engine.Resolve(id)
		}
		return ""
	}
	if l.fwSeriesEOL == nil {
		l.fwSeriesEOL = map[string]string{}
	}
	if prev, active := l.fwSeriesEOL[routerID]; active && prev == series {
		l.mu.Unlock()
		return series
	}
	l.fwSeriesEOL[routerID] = series
	l.mu.Unlock()
	l.engine.EmitOrUpdate(AlertEvent{
		ID: id, Category: alerts.CatSystem, Urgent: false,
		Severity: "warn", RouterID: routerID,
		Title:       "Firmware series no longer supported",
		Description: fmt.Sprintf("%s: OpenWrt %s no longer receives security fixes; check the device support list before upgrading", name, series),
		Hint:        alerts.HintFor(alerts.HintFirmwareSeriesEOL),
		Type:        alerts.HintFirmwareSeriesEOL,
		Vars:        map[string]string{"router": name, "series": series},
		Time:        "just now",
	})
	return series
}

// clearFirmwareSeriesEOL resuelve el episodio de serie sin soporte de una
// unidad (firmware desconocido o serie ya soportada).
func (l *Live) clearFirmwareSeriesEOL(routerID, id string) {
	l.mu.Lock()
	_, active := l.fwSeriesEOL[routerID]
	delete(l.fwSeriesEOL, routerID)
	l.mu.Unlock()
	// Has cubre el episodio persistido tras un reinicio, cuando el mapa en
	// memoria aun no lo ha visto (#2403).
	if l.engine != nil && (active || l.engine.Has(id)) {
		l.engine.Resolve(id)
	}
}

// evalMemHeadroom (#2407): aviso de margen real de memoria bajo, basado en
// MemAvailable/total (ver memHeadroomPct), independiente del ram RSS-based
// que ya penaliza el health score por su lado (y que tiene su propia
// penalización arriba, sin alerta dedicada). Un router puede ir con ram
// bajo y aun así muy poco margen real, porque el resto lo retiene el kernel
// (slab, buffers de red, NSS/WiFi) sin que RSS lo vea. Un episodio por
// unidad (ID estable), que se actualiza si cambia de banda (warn/critical)
// y se resuelve cuando el margen vuelve a superar memHeadroomWarnPct.
// known=false (el agente no reportó MemAvailable en este ciclo) resuelve
// cualquier episodio abierto: no se sostiene una alerta sobre un dato que
// dejó de llegar.
func (l *Live) evalMemHeadroom(routerID, name string, headroomPct int, known bool) {
	id := "alert-mem-headroom-" + routerID
	l.mu.Lock()
	if l.memHeadroomAlert == nil {
		l.memHeadroomAlert = map[string]int{}
	}
	prevBand, active := l.memHeadroomAlert[routerID]
	if !known || headroomPct >= memHeadroomWarnPct {
		delete(l.memHeadroomAlert, routerID)
		l.mu.Unlock()
		// Tras un reinicio el episodio solo está en el registro (#2529). Sin
		// dato (known=false) no se toca: cerrarlo lo volvería a notificar en
		// cuanto el agente reporte.
		if active || (known && l.engine.Has(id)) {
			l.engine.Resolve(id)
		}
		return
	}
	band, severity := 1, "warn"
	if headroomPct < memHeadroomCriticalPct {
		band, severity = 2, "critical"
	}
	if active && prevBand == band {
		// Episodio en curso sin cambio de banda: nada que hacer.
		l.mu.Unlock()
		return
	}
	l.memHeadroomAlert[routerID] = band
	l.mu.Unlock()
	l.engine.EmitOrUpdate(AlertEvent{
		ID: id, Category: alerts.CatSystem, Urgent: band == 2,
		Severity: severity, RouterID: routerID,
		Title:       "Low memory headroom",
		Description: fmt.Sprintf("%s: only %d%% of RAM available, regardless of per-process usage", name, headroomPct),
		Hint:        alerts.HintFor(alerts.HintLowMemoryHeadroom),
		Type:        alerts.HintLowMemoryHeadroom,
		Vars:        map[string]string{"router": name, "headroomPct": strconv.Itoa(headroomPct)},
		Time:        "just now",
	})
}

// buildRouter construye el Router del contrato (index.js:221-249).
// countBand acumula un cliente en la banda del desglose (issue #645). La
// banda "—" (desconocida) no cae en ninguna: suma ≤ total de clientes.
func countBand(split *demoBandSplit, band string) {
	switch {
	case strings.HasPrefix(band, "2.4"):
		split.Band24++
	case strings.HasPrefix(band, "5"):
		split.Band5++
	case strings.HasPrefix(band, "6"):
		split.Band6++
	case band == "cable":
		split.Cable++
	}
}

// allZeroF: ¿todos los valores del slice son 0 (o vacío)?
func allZeroF(v []float64) bool {
	for _, x := range v {
		if x != 0 {
			return false
		}
	}
	return true
}

// vlanPortsWithNames joins the VLAN numbers from `bridge vlan show` with the
// names LuCI keeps for them (uci show network, #258). The bridge output only
// carries numbers and both arrive in the same poll, so the join is by id and
// only where a label exists (#1757).
func vlanPortsWithNames(ports []VlanPort, luci *probe.LuCILabels) []VlanPort {
	if luci == nil || len(luci.VlanLabels) == 0 {
		return ports
	}
	out := make([]VlanPort, len(ports))
	for i, vp := range ports {
		out[i] = vp
		out[i].Vlans = make([]VlanEntry, len(vp.Vlans))
		copy(out[i].Vlans, vp.Vlans)
		for j := range out[i].Vlans {
			if name := luci.VlanLabels[strconv.Itoa(out[i].Vlans[j].ID)]; name != "" {
				out[i].Vlans[j].Name = name
			}
		}
	}
	return out
}

// inventorySource (#1917) nombra la vía que produjo este sondeo. El sondeo
// del agente llega con su Kind ya resuelto; el resto sale del cliente SSH o
// del recolector SNMP, que es lo que distingue "ssh" de "snmp".
func (p *routerPolled) inventorySource() string {
	switch p.agentKind {
	case "native", "netgrip":
		return "agent"
	case "":
		if p.cfg.SnmpEnabled {
			return "snmp"
		}
		return "ssh"
	default:
		return p.agentKind
	}
}

// isWanPeer (#2440): la unidad es el módem de la flota si el gateway sale a
// Internet A TRAVÉS de ella, es decir, si su dirección de gestión casa con la
// puerta de enlace WAN del gateway. La comparación es textual (TrimSpace +
// EqualFold, como #1485/#1791): un Host con nombre, o que no casa, no
// reclasifica, que es lo seguro: una clasificación equivocada aquí invierte
// la dirección del mundo y es más cara que no clasificar.
func isWanPeer(cfg RouterConfig, gwWanPeer string) bool {
	if gwWanPeer == "" {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(cfg.Host), gwWanPeer)
}

// displayRole (#1892): rol visible de una unidad a partir de la evidencia de
// su payload. Una unidad external con agent_only se pintaba como Switch aunque
// fuese un AP o un NAS, porque el badge leia el mismo flag que autoriza a
// reclamar clientes con la FDB (#1417). Aqui solo se decide el texto:
//   - clientes inalambricos y sin WAN -> AP (un AP puente no enruta).
//   - managed-switch o SNMP -> Switch (un switch de flota se anuncia asi).
//   - pusher agent-only con 4 o mas bocas fisicas, sin radios y sin
//     interfaces que solo expone un host (docker0, sit0, bridges, VLAN) ->
//     Switch (crs305). Un NAS con Docker anuncia diez interfaces y no es un
//     chasis: los puertos no fisicos lo delatan (#1892).
//   - external sin nada de lo anterior -> External (un NAS no es un switch).
//   - el resto -> AP, que es el papel de las unidades OpenWrt de la flota.
//
// p == nil es una unidad sin sondeo (offline): decide la configuracion.
func displayRole(p *routerPolled, cfg RouterConfig, isGw bool, gwWanPeer string) (string, string) {
	if isGw {
		return "Gateway principal", "Principal"
	}
	if p == nil {
		if cfg.Type == "managed-switch" || cfg.SnmpEnabled {
			return "Switch", "SW"
		}
		if cfg.Type == "external" {
			return "External", "EXT"
		}
		// #2440: un módem caído conserva su sitio mientras el gateway siga
		// saliendo por él. La seña sale del gateway (su WAN), no del sondeo
		// del módem, así que aguanta la caída de la unidad.
		if isWanPeer(cfg, gwWanPeer) {
			return "Modem", "modem"
		}
		return "Punto de acceso", "AP"
	}
	wireless := len(p.wireless) > 0 || len(p.wirelessSide) > 0 || len(p.radios) > 0
	wan := p.wanInfo.Proto != "" || p.wanInfo.IP != "" || p.wanInfo.Gateway != "" ||
		p.wanInfo.Port != "" || p.wanInfo.IPv6 != "" || p.multiWan != nil
	if wireless && !wan {
		return "Punto de acceso", "AP"
	}
	if cfg.Type == "managed-switch" || cfg.SnmpEnabled {
		return "Switch", "SW"
	}
	if cfg.AgentOnly && !wireless && len(p.ports) >= 4 && !hostLikePorts(p.ports) {
		return "Switch", "SW"
	}
	if cfg.Type == "external" {
		return "External", "EXT"
	}
	// #2440: una unidad que enruta sin wifi (WAN y sin radios) solo es el
	// módem si el gateway sale A TRAVÉS de ella. Un router en cascada (doble
	// NAT, WAN hacia el gateway, wifi apagado) cumple "wan && !wireless"
	// igual, pero está aguas ABAJO: pintarlo como salida invertiría la
	// dirección del mundo. Sin correspondencia se queda como está hoy ("AP").
	if wan && !wireless && isWanPeer(cfg, gwWanPeer) {
		return "Modem", "modem"
	}
	return "Punto de acceso", "AP"
}

// gatewayWanPeer (#2440): la puerta de enlace WAN del gateway (su siguiente
// salto), que es la seña del módem de flota. Vacía si no hay gateway o si su
// WAN no se conoce. Se lee del último sondeo completo (l.lastPolled), que
// pollAll actualiza antes de construir el overview.
func (l *Live) gatewayWanPeer() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.gatewayCfg == nil {
		return ""
	}
	p := l.lastPolled[l.gatewayCfg.ID]
	if p == nil {
		return ""
	}
	return strings.TrimSpace(p.wanInfo.Gateway)
}

// hostLikePorts dice si el payload anuncia interfaces que solo expone un host:
// puentes de Docker, tuneles, VLAN, LAG o WiFi. Un chasis anuncia sus bocas
// ethernet y nada mas, asi que ver una de estas significa que la unidad es una
// maquina con varias NICs, no un switch (#1892). Familia vacia o "ethernet" es
// boca fisica.
func hostLikePorts(ports []EthPort) bool {
	for _, port := range ports {
		switch port.Family {
		case "", "ethernet":
		default:
			return true
		}
	}
	return false
}

// overrideInfo es el override manual persistido por MAC (#437/#797).
type overrideInfo struct {
	Icon          string
	Name          string
	DeviceType    string
	BannedBands   string
	NotifyOffline bool
	// NameSource (#2163): fuente de nombre que el usuario eligió para este
	// cliente. Vacío = automática (la precedencia del servidor).
	NameSource string
}

// preferredNameOrder lee la preferencia global de fuentes de nombre (#2163)
// de la tabla kv. Sin BD o sin clave devuelve nil, que es la precedencia de
// siempre. El valor es una lista separada por comas en orden de prioridad.
func (l *Live) preferredNameOrder() []string {
	if l.db == nil {
		return nil
	}
	var raw string
	if err := l.db.QueryRow("SELECT value FROM kv WHERE key = ?", NameOrderKey).Scan(&raw); err != nil {
		return nil
	}
	return EffectiveNameOrder(PreferredNameSources(raw))
}

// NameOrderKey es la clave kv de la preferencia global de fuentes (#2163).
const NameOrderKey = "devices.name_order"

// loadDeviceOverrides lee los overrides manuales, con clave por la MAC tal
// como está guardada: ya canónica (AA:BB:CC:DD:EE:FF), porque el handler la
// normaliza al escribir y la migración pasó las filas antiguas. Las MAC de
// los dispositivos también lo son desde su fuente (#960), así que el lookup
// es exacto. Lo usan tanto buildDevices (clientes vivos) como ghostDevices
// (retenidos offline): un override debe verse igual esté el cliente online u
// offline (#797).
func (l *Live) loadDeviceOverrides() map[macaddr.MAC]overrideInfo {
	out := map[macaddr.MAC]overrideInfo{}
	if l.db == nil {
		return out
	}
	rows, err := l.db.Query("SELECT mac, icon, name, device_type, banned_bands, notify_offline, name_source FROM device_overrides")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var mac macaddr.MAC
		var name, deviceType, bannedBands, nameSource string
		var icon sql.NullString
		var notifyOffline bool
		if err := rows.Scan(&mac, &icon, &name, &deviceType, &bannedBands, &notifyOffline, &nameSource); err == nil && mac.IsValid() {
			out[mac] = overrideInfo{Icon: icon.String, Name: name, DeviceType: deviceType, BannedBands: bannedBands, NotifyOffline: notifyOffline, NameSource: nameSource}
		}
	}
	return out
}

func (l *Live) buildRouter(p *routerPolled, history []histPoint) Router {
	l.mu.Lock()
	gw := l.gatewayCfg
	l.mu.Unlock()
	// issue #716: umbral de temperatura alta del router (default 65 °C).
	thr := p.cfg.TempThresholdValue()
	model := p.cfg.Name
	if model == "" {
		model = p.cfg.Host
	}
	if p.board != nil && p.board.Model != "" {
		model = p.board.Model
	}
	// #1256: los switches SNMP no tienen board (sondeo sin SSH); el
	// sysDescr declara el nombre/modelo completo del equipo.
	if p.cfg.SnmpEnabled && p.sysDescr != "" {
		model = p.sysDescr
	}
	name := p.cfg.Name
	if name == "" {
		name = p.cfg.Host
	}
	if p.board != nil && p.board.Hostname != "" {
		name = p.board.Hostname
	}
	// #1256: los switches SNMP no tienen board; el sysName (hostname que el
	// usuario define en el equipo, p. ej. la página de sistema de SwOS) es
	// el nombre natural de la unidad.
	if p.cfg.SnmpEnabled && p.sysName != "" {
		name = p.sysName
	}
	health := 100
	if p.cpu > 85 {
		health -= 20
	} else if p.cpu > 70 {
		health -= 10
	}
	if p.temp > 75 {
		health -= 25
	} else if p.temp > thr {
		health -= 12
	}
	if p.ram > 90 {
		health -= 15
	}
	// #2407: margen real de memoria (MemAvailable/total), aparte del ram
	// RSS-based de arriba: un router puede ir con ram bajo y aun así muy
	// poco margen porque el resto lo retiene el kernel (slab, buffers de
	// red, NSS/WiFi), que RSS no ve.
	if p.hasMemHeadroom {
		if p.memHeadroom < memHeadroomCriticalPct {
			health -= 20
		} else if p.memHeadroom < memHeadroomWarnPct {
			health -= 10
		}
	}
	// issue #241: firmware fuera del target configurado penaliza la salud.
	// #1412: la comparación es por versión de release parseada; un target más
	// viejo que lo instalado (downgrade) no se penaliza como "desactualizado".
	fwCmp := fwMatch
	if p.cfg.FirmwareTarget != "" && p.board != nil {
		fwCmp = firmwareCompare(p.board.Release.Description, p.cfg.FirmwareTarget)
		if fwCmp == fwNewer || fwCmp == fwAmbiguous {
			health -= 5
		}
	}
	if health < 0 {
		health = 0
	}
	isGw := gw != nil && p.cfg.ID == gw.ID
	status := "online"
	if p.temp > thr || p.cpu > 85 {
		status = "warn"
	}
	if p.agentStale {
		status = "offline"
		health = 0
	}
	sparkline := make([]float64, 0, len(history))
	for _, h := range history {
		sparkline = append(sparkline, h.down)
	}
	// #441: SNMP y pushers externos no siempre pueden reportar CPU/RAM/temp.
	// Se marca el router y las vitals van a null (la UI no pinta ceros falsos);
	// las lecturas que la fuente sí confirma (hasCpu/hasRam/hasTemp) se conservan.
	noVitals := p.cfg.SnmpEnabled || p.agentKind == "external"
	r := Router{
		ID: p.cfg.ID, Name: name, Model: model, ModelShort: model,
		IP: p.cfg.Host, Status: status, Health: health,
		CPU: vitalInt(p.hasCpu, p.cpu), RAM: vitalInt(p.hasRam, p.ram), Temp: vitalInt(p.hasTemp, p.temp),
		Uptime: uptimeLabel(p), Clients: len(p.leases),
		Sparkline: sparkline, TempThreshold: thr,
		LatencyMs: p.latencyMs,
		Site:      p.cfg.Site,
	}
	if noVitals {
		r.CPU, r.RAM, r.Temp = nil, nil, nil
		v := resolvePartialVitals(p)
		r.CPU, r.RAM, r.Temp = v.cpu, v.ram, v.temp
		r.VitalsAvailable = bptr(v.available)
	}
	r.SnmpEnabled = p.cfg.SnmpEnabled
	// #2517: capacidad WiFi por radios, no por clientes (bandSplit).
	r.HasWifi = bptr(len(p.radios) > 0)
	// #2343: conexiones a Internet de la unidad para que la topología pinte
	// también las de respaldo. Con una sola, el mapa no cambia nada.
	if p.multiWan != nil {
		r.MultiWan = p.multiWan
	}
	// #2314: kernel en ejecución y su estado de aviso CVE. Solo con kernel
	// conocido; un agente antiguo (o una fuente que no lo reporta) lo deja
	// ausente, nunca "no afectado".
	if p.sysInfo != nil && p.sysInfo.Kernel != "" {
		r.Kernel = p.sysInfo.Kernel
		r.SecurityAdvisory = bptr(len(security.AdvisoriesForKernel(p.sysInfo.Kernel)) > 0)
	}
	// #2269 fase 2: interfaz que lleva la ruta por defecto (salida a Internet).
	if p.sysInfo != nil && p.sysInfo.DefaultRoute != "" {
		r.DefaultRoute = p.sysInfo.DefaultRoute
	}
	// #2271: pilas de túnel activas y dueña de la ruta por defecto. Solo
	// cuando la fuente las reporta: un agente antiguo deja el slice nil y el
	// campo vacío, y la UI no pinta aviso (decide con len(tunnels) > 1).
	if len(p.tunnels) > 0 {
		r.Tunnels = p.tunnels
	}
	if p.tunnelDefault != "" {
		r.TunnelDefault = p.tunnelDefault
	}
	// #2270: subred LAN de la unidad, para detectar sitios con la misma red.
	if p != nil {
		r.LanSubnet = lanSubnetOf(p.networks)
	}
	// #1917: de dónde salió este inventario y de cuándo es. Se calcula aquí,
	// donde ya se conoce el agentKind, para no exponer ese detalle interno.
	r.InventorySource = p.inventorySource()
	// #1917: el modo configurado viaja con la tarjeta para que la UI no ofrezca
	// agente en una unidad que se inventaria por SSH.
	r.InventoryMode = p.cfg.InventoryMode
	r.InventoryAt = p.polledAt
	// #2086: la unidad agent-only stale lee offline con sus últimas lecturas.
	// El motivo: las integraciones pusher reciben su código pusher_* más
	// específico desde EnrichOverview; un agent nativo no tiene ninguno, así
	// que lleva agent_stale para que la tarjeta no quede roja sin explicación.
	if p.agentStale {
		r.StatusReason = "agent_stale"
	}
	// #1741: la serie de 24 h de una unidad sin throughput nativo (SNMP o
	// pusher external) sale de sus puertos. Se decide aquí, donde se conoce el
	// agent kind, porque Router no lo expone y VitalsAvailable ya no sirve de
	// proxy: un pusher que confirma CPU/temp la deja en true.
	r.sparklineFromPorts = p.cfg.SnmpEnabled || p.agentKind == "external"
	if p.selfExpose {
		r.SelfExpose = bptr(true)
	}
	// #1892: el badge sale de lo que la unidad demuestra, no de `cfgIsSwitch`,
	// que ademas gobierna los claims de la FDB (#1417) y por eso no se toca.
	r.Role, r.RoleBadge = displayRole(p, p.cfg, isGw, l.gatewayWanPeer())
	r.MAC = p.brMac
	// #1757: bridge VLAN filtering por puerto. nil cuando la unidad no lo
	// reporta, para no publicar una lista vacía como si no hubiera VLANs.
	if len(p.vlans) > 0 {
		r.Vlans = vlanPortsWithNames(p.vlans, p.luci)
	}
	if p.backhaul != "" {
		r.Backhaul = p.backhaul
	}
	if uplink := l.uplinkLldp(p); uplink != nil {
		r.Lldp = uplink
	}
	if p.lldpUnavailable {
		r.LldpAvailable = bptr(false)
	}
	if p.lldpHint != "" {
		r.LldpHint = p.lldpHint
	}
	if p.board != nil {
		r.Firmware = p.board.Release.Description
	}
	// #1767: an SNMP switch has no board; ENTITY-MIB is its own declaration.
	if p.snmpFirmware != "" {
		r.Firmware = p.snmpFirmware
	}
	if p.snmpModelShort != "" {
		r.ModelShort = p.snmpModelShort
	}
	if p.cfg.FirmwareTarget != "" {
		r.FirmwareTarget = p.cfg.FirmwareTarget
	}
	if p.cfg.AgentOnly {
		r.AgentOnly = true
	}
	if p.cfg.Type != "" {
		r.Type = p.cfg.Type
	}
	if p.firmwareAvailable != "" && r.FirmwareTarget == "" {
		r.FirmwareTarget = p.firmwareAvailable
	}
	// Alertas de firmware: ver evalFirmwareAlert y evalFirmwareUnknownTarget.
	switch target := p.cfg.FirmwareTarget; {
	case p.firmwareAvailable != "":
		// Lo disponible lo dice el agente: esa versión es el target de la
		// alerta, haya o no uno configurado.
		r.FirmwareOutdated = true
		l.evalFirmwareUnknownTarget(p.cfg.ID, name, "")
		if r.Firmware != "" {
			l.evalFirmwareAlert(p.cfg.ID, name, r.Firmware, p.firmwareAvailable, fwNewer)
		}
	case r.Firmware == "":
		// Push parcial o unidad sin firmware leído: no se sabe nada, así que
		// no se abre ni se cierra ningún aviso.
	case target != "" && !l.firmwareTargetKnown(target):
		// #1444: un target que no existe upstream es un error de
		// configuración, no firmware viejo.
		l.evalFirmwareAlert(p.cfg.ID, name, r.Firmware, "", fwMatch)
		l.evalFirmwareUnknownTarget(p.cfg.ID, name, target)
	default:
		// Sin target configurado fwCmp es fwMatch y ambos avisos se resuelven.
		r.FirmwareOutdated = fwCmp == fwNewer || fwCmp == fwAmbiguous
		l.evalFirmwareUnknownTarget(p.cfg.ID, name, "")
		l.evalFirmwareAlert(p.cfg.ID, name, r.Firmware, target, fwCmp)
	}
	// #2346: serie OpenWrt sin soporte de seguridad, independiente del target
	// (una unidad al dia de su target puede correr una serie ya sin parches).
	// #2403: solo unidades OpenWrt, no switches gestionados ni pushers.
	if isOpenWrtUnitType(p.cfg.Type) && p.board != nil && r.Firmware != "" {
		r.FirmwareSeriesEOL = l.evalFirmwareSeriesEOL(p.cfg.ID, name, r.Firmware)
	} else {
		l.clearFirmwareSeriesEOL(p.cfg.ID, "alert-fw-series-eol-"+p.cfg.ID)
	}
	// #2407: margen real de memoria, aparte de la penalización de health de
	// arriba. Con hasMemHeadroom=false (agente sin available en este ciclo)
	// resuelve cualquier episodio abierto.
	l.evalMemHeadroom(p.cfg.ID, name, p.memHeadroom, p.hasMemHeadroom)
	if p.temp > thr {
		r.HotMetric = "temp"
	}
	return r
}

// uplinkLldp: vecino LLDP del router que es OTRO router conocido → el uplink
// está identificado por LLDP y la app muestra el sufijo "· LLDP". El vecino se
// casa por chassis-MAC = bridge MAC de otro router (matching original) o, si
// el chassis-ID que anuncia lldpd difiere de la br-lan (habitual en OpenWrt,
// issue #252), por su mgmt-IP o nombre del chasis. Si el FDB dice dónde se
// aprendió esa MAC, el anuncio debe llegar por ese puerto (uplink); sin FDB,
// la MAC ya es evidencia suficiente. nil si no hay dato.
func (l *Live) uplinkLldp(p *routerPolled) *LldpInfo {
	if len(p.lldp) == 0 {
		return nil
	}
	l.mu.Lock()
	polled := cloneLastPolled(l.lastPolled)
	l.mu.Unlock()
	routers := routerIdentities(polled)
	for i := range p.lldp {
		nb := &p.lldp[i]
		if neighborIsRouter(nb, routers, p.cfg.ID) == nil {
			continue
		}
		if port, ok := p.fdb[nb.ChassisMac]; ok && port != nb.Port {
			continue
		}
		return nb.info()
	}
	return nil
}

// offlineRouter: último bueno marcado offline o placeholder (index.js:251-272).
// pausedRouter (#1085): una unidad pausada no se sondea ni alerta. Se
// muestra con la última snapshot conocida (o el esqueleto básico) y el
// estado "paused", que la UI distingue con la insignia de pausada. Reutiliza
// offlineRouter para el esqueleto y le pisa el estado: pausar no es estar
// caído, y los flags de acceso/host key no aplican mientras no se sondea.
func (l *Live) pausedRouter(cfg RouterConfig) Router {
	r := l.offlineRouter(cfg)
	r.Status = "paused"
	r.AccessMissing = false
	r.HostKeyChanged = false
	r.Disabled = true
	return r
}

// issue #257: si el último fallo fue de ACCESO (el router responde pero la
// clave SSH no está autorizada), el estado es "unreachable" + accessMissing,
// no un "offline" de apagado/inalcanzable (config issue, no power issue).
func (l *Live) offlineRouter(cfg RouterConfig) Router {
	l.mu.Lock()
	prev := l.lastGood[cfg.ID]
	gw := l.gatewayCfg
	l.mu.Unlock()
	var r Router
	if prev != nil {
		r = *prev
	} else {
		model := "OpenWrt"
		switch cfg.Type {
		case "glinet":
			model = "GL.iNet"
		case "managed-switch":
			model = "Managed Switch"
		}
		name := cfg.Name
		if name == "" {
			name = cfg.Host
		}
		r = Router{
			ID: cfg.ID, Name: name, Model: model, ModelShort: model,
			IP: cfg.Host, Health: 0,
			CPU: iptr(0), RAM: iptr(0), Temp: iptr(0),
			Uptime: "—", Clients: 0, Sparkline: []float64{},
			Type: cfg.Type,
			Site: cfg.Site,
		}
		r.Role, r.RoleBadge = displayRole(nil, cfg, gw != nil && cfg.ID == gw.ID, l.gatewayWanPeer())
	}
	r.Type = cfg.Type
	r.Site = cfg.Site
	r.Status = "offline"
	if l.accessMissing(cfg.ID) {
		r.Status = "unreachable"
		r.AccessMissing = true
	}
	if l.hostKeyChanged(cfg.ID) {
		r.Status = "unreachable"
		r.HostKeyChanged = true
	}
	return r
}

// accessMissing: el último fallo de sondeo de este router fue de ACCESO
// (SSH responde pero la clave no está autorizada / ubus rechaza), es decir
// el router está vivo pero el servidor no puede entrar (issue #257).
func (l *Live) accessMissing(routerID string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return isAccessError(l.lastErr[routerID])
}

// hostKeyChanged: el último fallo de sondeo fue una clave SSH distinta a la
// registrada (issue #603). El router está vivo; la conexión se rechaza hasta
// que el admin confirme el re-onboard.
func (l *Live) hostKeyChanged(routerID string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return isHostKeyError(l.lastErr[routerID])
}

// AcceptHostKey confirma el re-onboard de un router tras una host key cambiada
// (#603): borra su entrada known_hosts (siguiente sondeo = TOFU) y resetea el
// error para que el router deje de mostrarse como "host key changed".
func (l *Live) AcceptHostKey(routerID string) error {
	if l.pool == nil {
		return errors.New("ssh pool not configured")
	}
	l.mu.Lock()
	var cfg *RouterConfig
	for i := range l.routers {
		if l.routers[i].ID == routerID {
			cfg = &l.routers[i]
			break
		}
	}
	l.mu.Unlock()
	if cfg == nil {
		return fmt.Errorf("router %q not configured", routerID)
	}
	// #1524: la entrada known_hosts se escribe con la forma de la dirección
	// que diala el pool ([host]:puerto en puertos no estándar, host pelado en
	// el 22). Se pasan ambas formas: la SSHAddr efectiva y el host pelado, por
	// si queda una entrada vieja de cuando el router no tenía puerto custom.
	if err := l.pool.RemoveHostKey(cfg.SSHAddr(), cfg.Host); err != nil {
		return err
	}
	l.mu.Lock()
	delete(l.lastErr, routerID)
	l.failCount[routerID] = 0
	l.mu.Unlock()
	return nil
}

// isAccessError: ¿el error indica que el router RESPONDE pero el acceso
// SSH/ubus no está configurado? (handshake SSH que rechaza la clave del
// servidor). Un fallo de conexión (refused/timeout/red) NO es un fallo de
// acceso: ahí el router puede estar apagado o inalcanzable (issue #257).
func isAccessError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, hint := range []string{
		"unable to authenticate",
		"no supported methods",
		"permission denied",
		"authentication failed",
		"not authorized",
	} {
		if strings.Contains(msg, hint) {
			return true
		}
	}
	return false
}

// isHostKeyError: el router responde pero su host key no casa con la
// registrada (issue #603). No es un fallo de acceso ni una caída: requiere
// confirmación explícita de re-onboard.
func isHostKeyError(err error) bool {
	if err == nil {
		return false
	}
	var hk *HostKeyChangedError
	return errors.As(err, &hk) || strings.Contains(strings.ToLower(err.Error()), "re-onboard required")
}

// pollAll sondea todos los routers en paralelo (Promise.allSettled).
// issue #1085: las unidades pausadas (disabled) NO se sondean; se limpian
// sus contadores de fallo y sus alertas de offline abiertas, y quedan con
// estado "paused" en el overview (ver pausedRouter).
func (l *Live) pollAll(ctx context.Context) map[string]*routerPolled {
	l.mu.Lock()
	routers := append([]RouterConfig(nil), l.routers...)
	l.mu.Unlock()

	active := make([]RouterConfig, 0, len(routers))
	for _, cfg := range routers {
		if cfg.Disabled {
			continue
		}
		active = append(active, cfg)
	}

	type result struct {
		cfg RouterConfig
		p   *routerPolled
		err error
	}
	results := make([]result, len(active))
	var wg sync.WaitGroup
	for i, cfg := range active {
		wg.Add(1)
		go func(i int, cfg RouterConfig) {
			defer wg.Done()
			p, err := l.pollRouter(ctx, cfg)
			results[i] = result{cfg, p, err}
		}(i, cfg)
	}
	wg.Wait()

	polled := map[string]*routerPolled{}
	l.mu.Lock()
	defer l.mu.Unlock()
	// #1085: una unidad pausada no se sondea: sus fallos en curso se anulan
	// (al reanudar, el sondeo arranca limpio) y sus alertas de offline se
	// resuelven: pausar no es estar caído.
	for _, cfg := range routers {
		if !cfg.Disabled {
			continue
		}
		l.failCount[cfg.ID] = 0
		delete(l.lastErr, cfg.ID)
		delete(l.lastStatus, cfg.ID)
		l.resolveOfflineAlerts(cfg.ID)
	}
	// Caídas del ciclo, emitidas en lote al final (#2482).
	hits := make([]offlineHit, 0, len(results))
	for _, res := range results {
		if res.err == nil {
			polled[res.cfg.ID] = res.p
			l.failCount[res.cfg.ID] = 0
			delete(l.lastErr, res.cfg.ID)
			// Persiste la bridgeMAC del router (issue #196): la exclusión de
			// "dispositivo desconocido" no debe depender de que este router se
			// sondee bien en el tick actual.
			if l.db != nil && res.p.brMac.IsValid() {
				_, _ = l.db.Exec("UPDATE routers SET mac = ? WHERE id = ?", res.p.brMac, res.cfg.ID)
				// #1334: la identidad MAC también se actualiza EN PROCESO;
				// el write a BD solo era útil tras un reinicio, y el
				// matching de agentes (MatchRouter) la consulta en vivo.
				l.routerMacs[res.cfg.ID] = res.p.brMac
			}
			// Router recuperado (offline→online, SPEC-ALERTAS §1). issue #846:
			// con incidente abierto la recuperación debe estabilizarse antes
			// de cerrarlo (un flap breve no rearma ni cierra la alerta).
			if l.offlineOpen[res.cfg.ID] || l.lastStatus[res.cfg.ID] == "offline" {
				l.trackRouterRecovered(&res.cfg)
			}
			l.lastStatus[res.cfg.ID] = "online"
			// WAN/Internet caído: gateway OK pero ping a internet con 100 %
			// de pérdida en 2 sondeos seguidos (mismo debounce que offline).
			if l.gatewayCfg != nil && res.cfg.ID == l.gatewayCfg.ID {
				l.trackWanDown(&res.cfg, res.p, time.Now())
				// #2449: y el espejo de #2410, una dirección que deja de
				// medirse mientras la otra sigue moviendo tráfico.
				l.trackWanDirectionStall(&res.cfg, res.p, time.Now())
			}
			// Any router can have two lines; this is not a gateway-only
			// arrangement.
			l.trackUplinkChange(res.cfg, res.p, time.Now())
			// #2269: cambio de la interfaz que lleva la ruta por defecto (la
			// salida a Internet de la unidad y de su sitio).
			l.trackInternetExitChange(res.cfg, res.p, time.Now())
			l.trackOpenPorts(res.cfg, res.p, time.Now())
			continue
		}
		fails := l.failCount[res.cfg.ID] + 1
		l.failCount[res.cfg.ID] = fails
		l.lastErr[res.cfg.ID] = res.err
		log.Printf("[netpulse] router %s inalcanzable (%d): %v", res.cfg.LogLabel(), fails, res.err)
		// #2482: la emisión se aplaza al final del ciclo. Ver trackOfflineBatch.
		hits = append(hits, offlineHit{cfg: res.cfg, err: res.err, fails: fails})
		if fails >= 2 {
			l.lastStatus[res.cfg.ID] = "offline"
		}
	}
	l.trackOfflineBatch(hits)
	// Reconciliación de huérfanas (issue #846): cada ciclo, los routers que
	// responden SIN incidente abierto se limpian de alertas de offline de
	// procesos anteriores (offlineOpen vive en memoria y no sobrevive a un
	// reinicio; si el router responde, el que estuvo caído fue el servidor).
	// Corre en cada ciclo (no solo en el arranque) para ser auto-sanante
	// aunque el router falle justo en el primer ciclo tras arrancar. Los
	// routers caídos conservan la suya hasta que trackRouterOffline la
	// sustituye por la del incidente nuevo.
	l.reconcileOfflineOrphans(polled)
	l.lastPolled = polled
	return polled
}

// reconcileOfflineOrphans retira las alertas de offline huérfanas de los
// routers que responden sin incidente abierto (issue #846). Debe llamarse
// con l.mu tomado.
func (l *Live) reconcileOfflineOrphans(polled map[string]*routerPolled) {
	for id := range polled {
		if !l.offlineOpen[id] {
			l.resolveOfflineAlerts(id)
		}
	}
}

// emitRouterRecovered: evento "router recuperado" (offline→online;
// category router, urgent false, severity ok — SPEC-ALERTAS §1).
// Debe llamarse con l.mu tomado (mismo contexto que el resto de emisiones).
func (l *Live) emitRouterRecovered(routerID, name string) {
	if l.suppression != nil {
		l.suppression.MarkUp(routerID)
	}
	l.engine.Emit(AlertEvent{
		ID:       fmt.Sprintf("alert-recovered-%s-%d", routerID, time.Now().UnixMilli()),
		Category: alerts.CatRouter, Urgent: false,
		Severity:    "ok",
		Title:       name + " recovered",
		Description: fmt.Sprintf("%s is responding again", name),
		Type:        alerts.TypeRouterRecovered,
		Vars:        map[string]string{"router": name},
		Time:        "just now", RouterID: routerID,
	})
}

// offlineRecoverTicks: sondeos seguidos con éxito necesarios para cerrar un
// incidente de offline (issue #846). Un flap breve (online transitorio entre
// fallos) no cierra el incidente: la alerta de caída sigue abierta y no se
// emite "recuperado" hasta que el router responde de forma estable.
const offlineRecoverTicks = 3

// offlineHit: una unidad que no ha respondido en el ciclo actual.
type offlineHit struct {
	cfg   RouterConfig
	err   error
	fails int
}

// trackOfflineBatch (#2482) marca como caídas TODAS las unidades del ciclo y
// solo después emite sus alertas.
//
// Por qué en dos pasadas: Emit resuelve SuppressedBy en el momento de emitir y
// no vuelve a mirarlo nunca, así que marcar y emitir unidad por unidad hacía
// que la supresión dependiera del ORDEN en que se recorre la flota. Y ese
// orden es el de ListRouters, is_gateway DESC, created_at ASC: si el AP remoto
// se dio de alta antes que la unidad por la que entra su sitio, el AP emitía su
// alerta antes de que nadie hubiera marcado a su padre, salía sin suprimir y no
// se re-emite nunca (un incidente = una alerta, #846), de modo que el fallo se
// quedaba fijado para esa caída entera. Funcionaba para el gateway solo porque
// ListRouters lo pone el primero, es decir, por suerte.
//
// Debe llamarse con l.mu tomado, como el resto de emisiones.
func (l *Live) trackOfflineBatch(hits []offlineHit) {
	if l.suppression != nil {
		for _, h := range hits {
			if offlineCountsAsDown(h.err, h.fails) {
				l.suppression.MarkDown(h.cfg.ID)
			}
		}
	}
	for i := range hits {
		l.trackRouterOffline(&hits[i].cfg, hits[i].err, hits[i].fails)
	}
}

// trackRouterOffline (issue #846): alerta crítica de offline tras 2 fallos
// seguidos. Un fallo de ACCESO (SSH responde pero la clave no está
// autorizada, #257) o una host key cambiada (#603) no es una caída — el
// router está vivo; la UI lo marca "sin acceso" y no merece alerta crítica.
// Mientras el incidente esté abierto NO se re-emite (aunque el estado flapee
// entre offline y online): un incidente = una alerta = una notificación.
// Debe llamarse con l.mu tomado.
func (l *Live) trackRouterOffline(cfg *RouterConfig, err error, fails int) {
	quietErr := isAccessError(err) || isHostKeyError(err)
	if fails < 2 || quietErr || l.offlineOpen[cfg.ID] {
		return
	}
	if l.offlineOpen == nil {
		l.offlineOpen = map[string]bool{}
		l.recoverStreak = map[string]int{}
	}
	name := cfg.Name
	if name == "" {
		name = cfg.Host
	}
	if l.suppression != nil {
		l.suppression.MarkDown(cfg.ID)
	}
	ev := AlertEvent{
		ID:       fmt.Sprintf("alert-offline-%s-%d", cfg.ID, time.Now().UnixMilli()),
		Category: alerts.CatRouter, Urgent: true,
		Severity:    "critical",
		Title:       name + " offline",
		Description: fmt.Sprintf("No response from %s: %v", cfg.Host, err),
		Hint:        alerts.HintFor(alerts.HintDeviceOffline),
		Type:        alerts.TypeRouterOffline,
		Vars:        map[string]string{"router": name, "host": cfg.Host, "error": fmt.Sprint(err)},
		Time:        "just now", RouterID: cfg.ID,
	}
	// Sin dedup de 5 min: al cerrarse, el incidente anterior retiró su alerta
	// del feed (resolveOfflineAlerts) y la ventana bloquearía ésta — el "una
	// alerta por outage" lo garantiza offlineOpen, no el dedup.
	l.engine.EmitNoDedup(ev)
	// Huérfanas de un proceso anterior (reinicio del servidor durante una
	// caída): la alerta del incidente nuevo las sustituye, nunca se acumulan.
	l.removeStaleOfflineAlerts(cfg.ID, ev.ID)
	l.offlineOpen[cfg.ID] = true
	l.recoverStreak[cfg.ID] = 0
}

// removeStaleOfflineAlerts elimina las alertas de offline del router salvo
// keepID (issue #846): al abrir un incidente sustituye las huérfanas que un
// proceso anterior dejó en alert_log (offlineOpen vive en memoria y no
// sobrevive a un reinicio). Debe llamarse con l.mu tomado.
func (l *Live) removeStaleOfflineAlerts(routerID, keepID string) {
	ids := []string{}
	for _, ev := range l.engine.List() {
		if ev.RouterID == routerID && strings.HasPrefix(ev.ID, "alert-offline-") && ev.ID != keepID {
			ids = append(ids, ev.ID)
		}
	}
	if len(ids) > 0 {
		l.engine.Remove(ids...)
	}
}

// trackRouterRecovered (issue #846): cierra el incidente de offline cuando la
// recuperación es estable (offlineRecoverTicks éxitos seguidos): elimina las
// alertas de caída del router y emite el evento "recuperado" como relevo
// positivo en el feed. Con incidente abierto, un éxito aislado NO cierra nada
// (la caída sigue viva y no se insiste). Sin incidente abierto —caída sin
// alerta por error de acceso (#257/#603)— se resuelve en el primer éxito,
// como antes. Debe llamarse con l.mu tomado.
func (l *Live) trackRouterRecovered(cfg *RouterConfig) {
	if l.offlineOpen[cfg.ID] {
		if l.recoverStreak == nil {
			l.recoverStreak = map[string]int{}
		}
		l.recoverStreak[cfg.ID]++
		if l.recoverStreak[cfg.ID] < offlineRecoverTicks {
			return
		}
		delete(l.offlineOpen, cfg.ID)
		delete(l.recoverStreak, cfg.ID)
	}
	name := cfg.Name
	if name == "" {
		name = cfg.Host
	}
	l.resolveOfflineAlerts(cfg.ID)
	l.emitRouterRecovered(cfg.ID, name)
}

// resolveOfflineAlerts elimina las alertas de offline pendientes del router
// (issue #846; antes #256 las marcaba leídas): al volver online la caída se
// retira del feed en vez de quedar ahí para siempre. El evento "recuperado"
// (emitRouterRecovered) es el relevo positivo que sustituye la caída. Debe
// llamarse con l.mu tomado.
func (l *Live) resolveOfflineAlerts(routerID string) {
	ids := []string{}
	for _, ev := range l.engine.List() {
		if ev.RouterID == routerID && strings.HasPrefix(ev.ID, "alert-offline-") {
			ids = append(ids, ev.ID)
		}
	}
	if len(ids) > 0 {
		l.engine.Remove(ids...)
	}
}

// normalizeMultiWan makes a reported section safe to serve.
//
// Anything holding an agent token can push whatever it likes, and a section
// without its list of connections would go out as a null the page then
// reads a length from. A nil slice becomes an empty one, which already
// means "nothing to show" everywhere downstream.
//
// m es parte de un payload ya publicado en AgentRegistry, que leen otras
// goroutines (persistAgentState lo serializa), así que la lista vacía va en
// una copia y no en m.
func normalizeMultiWan(m *MultiWanInfo) *MultiWanInfo {
	if m == nil || m.Uplinks != nil {
		return m
	}
	cp := *m
	cp.Uplinks = []WanUplink{}
	return &cp
}

// uplinkWatch is one router's multi-WAN history, as much of it as an alert
// needs.
type uplinkWatch struct {
	active    string    // the connection last CONFIRMED as carrying traffic
	primary   string    // the preferred one at that moment, for "moved back"
	candidate string    // a different one seen, not yet believed
	since     time.Time // when the candidate was first seen
}

// uplinkSettle is how long a new connection must hold the traffic before it
// counts as a change. A failover that bounces straight back — a link
// renegotiating, a tracker blip while rules reload — then produces no alert
// at all, which is the point: the interesting event is the one that lasts.
const uplinkSettle = 45 * time.Second

// trackUplinkChange alerts when the internet starts going out through a
// different connection, and again when it comes back to the main one.
//
// The first observation of a router is recorded in silence. Otherwise every
// restart of this server would announce a failover that happened days ago,
// and the feed would fill with history on each deploy. Must be called with
// l.mu held.
func (l *Live) trackUplinkChange(cfg RouterConfig, p *routerPolled, now time.Time) {
	if p == nil || p.multiWan == nil {
		return
	}
	// Fewer than two connections is nothing to fail over between: forget
	// the router, so a second line added later starts from silence.
	if len(p.multiWan.Uplinks) < 2 {
		delete(l.uplinkWatch, cfg.ID)
		return
	}
	active := p.multiWan.Active
	if active == "" {
		// Nothing is steering. Not a move, and not something to guess at.
		return
	}
	w := l.uplinkWatch[cfg.ID]
	if w == nil {
		l.uplinkWatch[cfg.ID] = &uplinkWatch{active: active, primary: p.multiWan.Primary}
		return
	}
	w.primary = p.multiWan.Primary
	if active == w.active {
		w.candidate, w.since = "", time.Time{}
		return
	}
	if active != w.candidate {
		w.candidate, w.since = active, now
		return
	}
	if now.Sub(w.since) < uplinkSettle {
		return
	}
	from := w.active
	w.active, w.candidate, w.since = active, "", time.Time{}
	l.emitUplinkChange(cfg, p.multiWan, from, active, now)
}

// internetExitWatch is the last confirmed default-route interface of a unit
// (#2269) and the candidate seen but not believed yet.
type internetExitWatch struct {
	current   string
	candidate string
	seen      int
}

// trackInternetExitChange alerts when the default-route interface of a unit
// changes (the Internet exit of its site). The first observation is silent,
// so a deploy does not announce history, and a change must be seen twice in a
// row to rule out a transient probe. An empty value means the source does not
// report the default route (old agent) and is ignored: it is never a change.
// Must be called with l.mu held.
func (l *Live) trackInternetExitChange(cfg RouterConfig, p *routerPolled, now time.Time) {
	if p == nil || p.sysInfo == nil {
		return
	}
	observed := strings.TrimSpace(p.sysInfo.DefaultRoute)
	if observed == "" {
		return
	}
	w := l.internetExitWatch[cfg.ID]
	if w == nil {
		l.internetExitWatch[cfg.ID] = &internetExitWatch{current: observed}
		return
	}
	if observed == w.current {
		w.candidate, w.seen = "", 0
		return
	}
	if observed != w.candidate {
		w.candidate, w.seen = observed, 1
		return
	}
	w.seen++
	if w.seen < 2 {
		return
	}
	from := w.current
	w.current, w.candidate, w.seen = observed, "", 0
	name := cfg.Name
	if name == "" {
		name = cfg.Host
	}
	vars := map[string]string{"router": name, "from": from, "to": observed}
	if cfg.Site != "" {
		vars["site"] = cfg.Site
	}
	l.engine.Emit(AlertEvent{
		ID:       fmt.Sprintf("alert-internet-exit-%s-%d", cfg.ID, now.UnixMilli()),
		Category: alerts.CatInternet, Urgent: true, Severity: "warn",
		Title:       "Internet exit changed to " + observed,
		Description: fmt.Sprintf("%s: default route moved from %s to %s", name, from, observed),
		Hint:        alerts.HintFor(alerts.HintInternetExit),
		Type:        alerts.HintInternetExit,
		Vars:        vars,
		Time:        "just now", RouterID: cfg.ID,
	})
}

// emitUplinkChange reports the move. Coming back to the preferred
// connection is its own event: after a failover, "it is over" is the part
// somebody is waiting for. Must be called with l.mu held.
func (l *Live) emitUplinkChange(cfg RouterConfig, mw *MultiWanInfo, from, to string, now time.Time) {
	name := cfg.Name
	if name == "" {
		name = cfg.Host
	}
	vars := map[string]string{"router": name, "from": from, "to": to}
	restored := to == mw.Primary && mw.Primary != ""
	for _, u := range mw.Uplinks {
		if u.Name == to && u.Metered {
			// Moving onto a pay-per-use line is different news: it starts
			// costing money.
			vars["metered"] = "1"
		}
	}
	ev := AlertEvent{
		// #2452: el desambiguador sale del instante del propio evento, no de
		// time.Now(). Un fallo y su recuperación son dos alertas distintas y
		// el ID es lo que las separa en el feed, así que no puede depender de
		// un reloj que el llamante no controla: dos eventos dentro del mismo
		// milisegundo compartían ID. Mismo patrón que alert-internet-exit,
		// aquí al lado, que ya usa el now que recibe.
		ID:       fmt.Sprintf("alert-uplink-%s-%d", cfg.ID, now.UnixMilli()),
		Category: alerts.CatInternet,
		// The internet category only lets urgent events through by
		// default, so a quiet one here would simply never be seen.
		Urgent:   true,
		Severity: "warn",
		// The destination is part of the title on purpose: the engine
		// deduplicates on category+title+router, and a failover and its
		// recovery inside that window would otherwise collapse into one.
		Title:       "Internet is going out through " + to,
		Description: fmt.Sprintf("%s moved the traffic from %s to %s", name, from, to),
		Hint:        alerts.HintFor(alerts.HintUplinkSwitch),
		Type:        alerts.HintUplinkSwitch,
		Vars:        vars,
		Time:        "just now", RouterID: cfg.ID,
	}
	if restored {
		ev.Severity = "ok"
		ev.Title = "Internet is back on " + to
		ev.Description = fmt.Sprintf("%s moved the traffic back to %s", name, to)
		ev.Hint = ""
		ev.Type = alerts.TypeUplinkRestored
	}
	l.engine.Emit(ev)
}

// trackUnknownDevices emite "dispositivo desconocido se conecta" cuando un
// cliente SIN nombre (Name == MAC, sin hostname DHCP ni alias — device_attrib
// no guarda alias) pasa de no-online a online y PERMANECE nameless durante
// `unknownGraceNum` ticks seguidos (issue #234): un dispositivo conocido que
// reconecta resuelve su lease DHCP en 1-2 ticks y nunca alcanza el umbral.
// La memoria per-MAC persistida (issue #248) garantiza que cada MAC desconocida
// alerta UNA sola vez en la vida del servidor, hasta que se confíe en
// Settings (known_macs) o se resete. El primer ciclo de sondeo del proceso
// NO alerta (evita la avalancha de arranque: todo lo ya conectado sería
// "nuevo"). Las MAC de la allowlist known_macs (issue #196) nunca alertan,
// haya alias o no. Toma l.mu internamente.
// unknownDeviceHasEvidence reports whether an unnamed MAC carries at least
// one sign that a real host is present: an address resolved by DHCP, ARP, ND
// or mDNS, a wireless association, or an LLDP neighbour. A row that only
// exists in a bridge or switch FDB is not enough on its own (#1818): firmware
// recovery protocols such as Netgear NMRP announce short-lived addresses that
// way while a unit reboots to flash.
func unknownDeviceHasEvidence(d Device) bool {
	if d.IP != "" || d.Lldp != nil {
		return true
	}
	return d.Band != "" && d.Band != "cable" && d.Band != "—"
}

func (l *Live) trackUnknownDevices(devices []Device, dists []DistributionNode) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// issue #196: MACs de la allowlist (confiables) → nunca "desconocido".
	trusted := map[macaddr.MAC]bool{}
	if l.db != nil {
		if rows, err := l.db.Query("SELECT mac FROM known_macs"); err == nil {
			for rows.Next() {
				var mac macaddr.MAC
				if rows.Scan(&mac) == nil && mac.IsValid() {
					trusted[mac] = true
				}
			}
			rows.Close()
		}
	}
	nowOnline := map[macaddr.MAC]bool{}
	for _, d := range devices {
		if !d.Online {
			continue
		}
		// #2183: un vecino del segmento WAN (ISP) no es un dispositivo de
		// esta red y no puede disparar "dispositivo desconocido".
		if d.WanSide {
			continue
		}
		nowOnline[d.MAC] = true
		if trusted[d.MAC] {
			delete(l.unknownGrace, d.MAC)
			delete(l.unverifiedSince, d.MAC)
			continue
		}
		// issue #234: con hostname (lease resuelto) el dispositivo es
		// conocido; se resetea su gracia y nunca alerta.
		if d.Name != d.MAC.String() {
			delete(l.unknownGrace, d.MAC)
			delete(l.unverifiedSince, d.MAC)
			continue
		}
		// issue #1818: una MAC sin ninguna prueba de que hay un host real
		// solo está en una FDB (bridge, AP o switch). Los protocolos de
		// recuperación de firmware (NMRP de Netgear) publican direcciones
		// así durante un reinicio, y alertar de ellas convierte cada
		// actualización en un "dispositivo desconocido".
		if !unknownDeviceHasEvidence(d) {
			delete(l.unknownGrace, d.MAC)
			l.noteUnverifiedMac(d, devices, dists)
			continue
		}
		// issue #248: esta MAC ya alertó alguna vez → no vuelve a hacerlo.
		if l.unknownAlerted[d.MAC] {
			delete(l.unknownGrace, d.MAC)
			delete(l.unverifiedSince, d.MAC)
			continue
		}
		// Solo los dispositivos que ACABAN de conectarse (o que ya estaban en
		// gracia) acumulan ticks; los conectados antes del arranque no entran.
		_, counting := l.unknownGrace[d.MAC]
		if l.seenOnlineMacs && (counting || !l.onlineMacs[d.MAC]) {
			l.unknownGrace[d.MAC]++
			if l.unknownGrace[d.MAC] >= l.unknownGraceNum {
				l.emitUnknownDevice(d, devices, dists)
				l.unknownAlerted[d.MAC] = true
				l.persistUnknownAlerted(d.MAC)
				delete(l.unknownGrace, d.MAC)
			}
		}
	}
	// La gracia solo acumula en estado "online + sin nombre": cualquier otra
	// transición la resetea (una reconexión futura parte de cero).
	for mac := range l.unknownGrace {
		if !nowOnline[mac] {
			delete(l.unknownGrace, mac)
		}
	}
	// #1873: el reloj de la nota solo corre mientras la MAC siga ahí. Si se
	// va, el siguiente avistamiento empieza a contar de cero.
	for mac := range l.unverifiedSince {
		if !nowOnline[mac] {
			delete(l.unverifiedSince, mac)
		}
	}
	l.onlineMacs = nowOnline
	l.seenOnlineMacs = true
}

// unverifiedMacNoteAfter es cuánto tiene que persistir una MAC sin ninguna
// prueba de host antes de dejar su nota (#1873). Diez minutos: suficiente
// para que un protocolo de recuperación de firmware (NMRP de Netgear dura
// segundos) no la dispare y poco para una MAC que se ha quedado a vivir en
// una tabla de reenvío.
const unverifiedMacNoteAfter int64 = 10 * 60 * 1000

// unverifiedThreshold devuelve el umbral efectivo en ms. Los Live montados a
// mano (tests, demo) dejan unverifiedAfterMs a 0 y usan el default.
// Debe llamarse con l.mu tomado.
func (l *Live) unverifiedThreshold() int64 {
	if l.unverifiedAfterMs > 0 {
		return l.unverifiedAfterMs
	}
	return unverifiedMacNoteAfter
}

// noteUnverifiedMac deja una nota informativa cuando una MAC sin lease, ARP,
// ND ni mDNS sigue apareciendo en una tabla de reenvío (#1873). No toca el
// gate de #1818 ni el contador de desconocidos: es el rastro de lo que hasta
// ahora se descartaba en silencio, que es justo lo que pidió el reportero.
// Debe llamarse con l.mu tomado.
func (l *Live) noteUnverifiedMac(d Device, devices []Device, dists []DistributionNode) {
	if l.unverifiedNoted[d.MAC] {
		return
	}
	if l.unverifiedSince == nil {
		l.unverifiedSince = map[macaddr.MAC]int64{}
	}
	if l.unverifiedNoted == nil {
		l.unverifiedNoted = map[macaddr.MAC]bool{}
	}
	now := time.Now().UnixMilli()
	first, seen := l.unverifiedSince[d.MAC]
	if !seen {
		l.unverifiedSince[d.MAC] = now
		return
	}
	if now-first < l.unverifiedThreshold() {
		return
	}
	l.emitUnverifiedMac(d, devices, dists, (now-first)/60000)
	l.unverifiedNoted[d.MAC] = true
	l.persistUnverifiedNoted(d.MAC)
	delete(l.unverifiedSince, d.MAC)
}

// emitUnverifiedMac: nota de baja prioridad (category clients, info, no
// urgente) para una MAC que persiste sin evidencia. No comparte ID con la
// alerta de desconocido: esta es informativa y el motor deduplica por ID.
// Debe llamarse con l.mu tomado.
func (l *Live) emitUnverifiedMac(d Device, devices []Device, dists []DistributionNode, minutes int64) {
	where, port := l.deviceLocation(d, devices, dists)
	if minutes < 1 {
		minutes = 1
	}
	macStr := d.MAC.String()
	vars := map[string]string{
		"mac":     macStr,
		"router":  l.routerDisplayName(d.RouterID),
		"where":   where,
		"minutes": fmt.Sprintf("%d", minutes),
	}
	if port != "" {
		vars["port"] = port
	}
	desc := fmt.Sprintf("%s has been in %s for %d min with no lease, ARP, ND or mDNS", macStr, where, minutes)
	if port != "" {
		desc = fmt.Sprintf("%s has been on %s (%s) for %d min with no lease, ARP, ND or mDNS", macStr, where, port, minutes)
	}
	l.engine.Emit(AlertEvent{
		ID:       "alert-unverified-mac-" + macStr,
		Category: alerts.CatClients, Urgent: false,
		Severity:    "info",
		Title:       "Unverified device",
		Description: desc,
		Type:        alerts.TypeUnverifiedMac,
		Vars:        vars,
		Time:        "just now", RouterID: d.RouterID,
	})
}

// persistUnverifiedNoted guarda en kv que esta MAC ya dejó su nota (#1873),
// para no repetirla tras un reinicio. Con db nil (demo/tests) es no-op.
// Debe llamarse con l.mu tomado.
func (l *Live) persistUnverifiedNoted(mac macaddr.MAC) {
	if l.db == nil {
		return
	}
	_, _ = l.db.Exec("INSERT INTO kv (key, value) VALUES (?, '1') ON CONFLICT(key) DO NOTHING", "unverified_mac_noted:"+mac.String())
}

// wifiNoIPNoteAfter es cuánto tiene que persistir un cliente asociado por
// WiFi sin dirección antes de dejar su nota (#2111). Dos minutos: un cliente
// que acaba de asociarse pide DHCP en segundos, así que el que sigue sin IP
// pasado ese rato es el caso que interesa (un equipo que no pide lease, un
// DHCP agotado, una VLAN sin servidor).
const wifiNoIPNoteAfter int64 = 2 * 60 * 1000

// isWirelessBand: la asociación WiFi es la prueba de que el cliente existe.
func isWirelessBand(band string) bool {
	return band != "" && band != "cable" && band != "—"
}

// wifiNoIPThreshold devuelve el umbral efectivo en ms. Los Live montados a
// mano (tests, demo) dejan wifiNoIPAfterMs a 0 y usan el default.
// Debe llamarse con l.mu tomado.
func (l *Live) wifiNoIPThreshold() int64 {
	if l.wifiNoIPAfterMs > 0 {
		return l.wifiNoIPAfterMs
	}
	return wifiNoIPNoteAfter
}

// trackWiFiNoIP deja una nota informativa por cliente que lleva un rato
// asociado por WiFi sin IP (#2111). No alerta, no es urgente y no toca el
// contador de desconocidos: la asociación ya prueba que el equipo existe, lo
// que falta es la dirección.
func (l *Live) trackWiFiNoIP(devices []Device, dists []DistributionNode) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// Los Live montados a mano (tests, demo) pueden no haber inicializado los
	// mapas; se crean aquí como hace noteUnverifiedMac con los suyos.
	if l.wifiNoIPSince == nil {
		l.wifiNoIPSince = map[macaddr.MAC]int64{}
	}
	if l.wifiNoIPNoted == nil {
		l.wifiNoIPNoted = map[macaddr.MAC]bool{}
	}
	nowOnline := map[macaddr.MAC]bool{}
	now := time.Now().UnixMilli()
	for _, d := range devices {
		if !d.Online || !isWirelessBand(d.Band) || d.IP != "" {
			continue
		}
		nowOnline[d.MAC] = true
		if l.wifiNoIPNoted[d.MAC] {
			continue
		}
		first, seen := l.wifiNoIPSince[d.MAC]
		if !seen {
			l.wifiNoIPSince[d.MAC] = now
			continue
		}
		if now-first < l.wifiNoIPThreshold() {
			continue
		}
		l.emitWiFiNoIP(d, devices, dists, (now-first)/60000)
		l.wifiNoIPNoted[d.MAC] = true
		l.persistWiFiNoIPNoted(d.MAC)
		delete(l.wifiNoIPSince, d.MAC)
	}
	// El reloj solo corre mientras el cliente siga asociado sin IP.
	for mac := range l.wifiNoIPSince {
		if !nowOnline[mac] {
			delete(l.wifiNoIPSince, mac)
		}
	}
}

// emitWiFiNoIP: nota de baja prioridad (clients, info, no urgente). ID estable
// por MAC para que el motor la deduplique.
// Debe llamarse con l.mu tomado.
func (l *Live) emitWiFiNoIP(d Device, devices []Device, dists []DistributionNode, minutes int64) {
	where, port := l.deviceLocation(d, devices, dists)
	if minutes < 1 {
		minutes = 1
	}
	macStr := d.MAC.String()
	vars := map[string]string{
		"mac":     macStr,
		"router":  l.routerDisplayName(d.RouterID),
		"where":   where,
		"minutes": fmt.Sprintf("%d", minutes),
		"band":    d.Band,
	}
	if port != "" {
		vars["port"] = port
	}
	desc := fmt.Sprintf("%s has been associated by Wi-Fi on %s for %d min with no IP address", macStr, where, minutes)
	if port != "" {
		desc = fmt.Sprintf("%s has been associated by Wi-Fi on %s (%s) for %d min with no IP address", macStr, where, port, minutes)
	}
	l.engine.Emit(AlertEvent{
		ID:       "alert-wifi-noip-" + macStr,
		Category: alerts.CatClients, Urgent: false,
		Severity:    "info",
		Title:       "Wi-Fi client with no IP",
		Description: desc,
		Type:        alerts.TypeWiFiNoIP,
		Vars:        vars,
		Time:        "just now", RouterID: d.RouterID,
	})
}

// persistWiFiNoIPNoted guarda en kv que esta MAC ya dejó su nota (#2111).
// Con db nil (demo/tests) es no-op.
// Debe llamarse con l.mu tomado.
func (l *Live) persistWiFiNoIPNoted(mac macaddr.MAC) {
	if l.db == nil {
		return
	}
	_, _ = l.db.Exec("INSERT INTO kv (key, value) VALUES (?, '1') ON CONFLICT(key) DO NOTHING", "wifi_noip_noted:"+mac.String())
}

// persistUnknownAlerted guarda en kv la memoria per-MAC (issue #248) para que
// sobreviva a reinicios del servidor. Con db nil (demo/tests) es no-op.
// Debe llamarse con l.mu tomado.
func (l *Live) persistUnknownAlerted(mac macaddr.MAC) {
	if l.db == nil {
		return
	}
	_, _ = l.db.Exec("INSERT INTO kv (key, value) VALUES (?, '1') ON CONFLICT(key) DO NOTHING", "unknown_alerted:"+mac.String())
}

// routerDisplayName: nombre visible de un router por id ("" si no está en la
// flota). Usado por las alertas para interpolar la clave i18n {{router}}.
// Debe llamarse con l.mu tomado.
func (l *Live) routerDisplayName(id string) string {
	for _, r := range l.routers {
		if r.ID == id {
			return r.Name
		}
	}
	return id
}

// emitUnknownDevice: evento "dispositivo desconocido se conecta" (category
// clients, warn, NO urgente — issue #196). "Desconocido" = sin nombre/alias:
// device_attrib no guarda alias, así que la señal práctica es un cliente sin
// hostname DHCP (Name == MAC). Debe llamarse con l.mu tomado.
//
// The alert has to be actionable: a MAC on its own tells nobody which box to
// walk up to, so it also carries the IP, what the client hangs off and the
// port there, when those are known. They are: this runs after the topology
// pass and the Proxmox/UniFi seals, so AttachTo is already resolved.
func (l *Live) emitUnknownDevice(d Device, devices []Device, dists []DistributionNode) {
	where, port := l.deviceLocation(d, devices, dists)
	macStr := d.MAC.String()
	vars := map[string]string{
		"mac":    macStr,
		"router": l.routerDisplayName(d.RouterID),
		"where":  where,
	}
	// Only the facts we actually have: the app renders one row per var and an
	// empty one would read as "we know this and it is blank".
	if d.IP != "" {
		vars["ip"] = d.IP
	}
	if port != "" {
		vars["port"] = port
	}
	if d.Band != "" && d.Band != "—" {
		vars["band"] = d.Band
	}
	if d.SignalDbm != nil {
		vars["signal"] = fmt.Sprintf("%d", *d.SignalDbm)
	}
	desc := fmt.Sprintf("%s connected to %s", macStr, where)
	if d.IP != "" {
		desc = fmt.Sprintf("%s · %s connected to %s", macStr, d.IP, where)
	}
	if d.Band != "" && d.Band != "cable" {
		desc += " · " + d.Band
	}
	if d.SignalDbm != nil {
		desc += fmt.Sprintf(" · %d dBm", *d.SignalDbm)
	}
	l.engine.Emit(AlertEvent{
		ID:       fmt.Sprintf("alert-unknown-%s-%d", macStr, time.Now().UnixMilli()),
		Category: alerts.CatClients, Urgent: true,
		Severity:    "warn",
		Title:       "Unknown device",
		Description: desc,
		Hint:        alerts.HintFor(alerts.HintUnknownDevice),
		Type:        alerts.HintUnknownDevice,
		Vars:        vars,
		Time:        "just now", RouterID: d.RouterID,
	})
}

// DismissUnknownDevice implementa Snapshotter (#772): marca la MAC como ya
// avisada para que trackUnknownDevices no vuelva a alertar ("dejar como
// anónimo"). Persiste en kv (issue #248) para sobrevivir a reinicios.
func (l *Live) DismissUnknownDevice(mac macaddr.MAC) {
	if !mac.IsValid() {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.unknownAlerted[mac] = true
	l.persistUnknownAlerted(mac)
	delete(l.unknownGrace, mac)
}

// deviceLocation: where a client is plugged in, as the two strings the alert
// interpolates. `where` is the box it hangs off — the AP, switch or
// hypervisor named by AttachTo, which may be a distribution node or another
// device acting as a hub — falling back to its router, which is always known.
// `port` is the physical port when the bridge FDB or the controller reports
// one (empty for wireless clients). Must be called with l.mu held.
func (l *Live) deviceLocation(d Device, devices []Device, dists []DistributionNode) (where, port string) {
	port = d.PortLabel
	if port == "" {
		port = d.Port
	}
	if d.AttachTo != "" {
		for _, n := range dists {
			if n.ID != d.AttachTo {
				continue
			}
			where = firstNonEmpty(n.Name, n.Ip)
			// A client behind a switch is learnt on the router port that the
			// switch itself hangs off, so that port describes the uplink, not
			// the client: naming it next to the switch would send someone to
			// the wrong socket.
			if n.Port == d.Port {
				port = ""
			}
			break
		}
		if where == "" {
			for _, o := range devices {
				if o.ID == d.AttachTo {
					where = firstNonEmpty(o.Name, o.IP)
					break
				}
			}
		}
	}
	if where == "" {
		where = l.routerDisplayName(d.RouterID)
	}
	return where, port
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// trackDevicePresence emite device_offline/device_online cuando una MAC
// wireless pasa de vista a no-vista (N ticks) o viceversa (issue #184).
// Solo se rastrean MACs wireless (Band != "cable"): el FDB de cableados es
// volátil y daría falsos offline. Anti-falsos positivos: un tick perdido no
// dispara — hace falta `presenceOfflineAfter` ticks seguidos sin verse.
// Anti-arranque: el primer ciclo solo puebla el estado (todo lo ya conectado
// en boot no genera online). Poda: una MAC offline desde hace muchos ticks
// (dispositivo que se fue para siempre) se elimina de los mapas para que no
// crezcan sin límite (issue #206). Toma l.mu.
func (l *Live) trackDevicePresence(devices []Device, nowMs int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	seen := map[macaddr.MAC]bool{}
	for _, d := range devices {
		if !d.Online || d.Band == "cable" {
			continue
		}
		seen[d.MAC] = true
		if l.presenceSeen && !l.devicePresence[d.MAC] {
			l.insertDeviceEvent(d.MAC, d.RouterID, deviceevents.StateOnline, d.SignalDbm, nowMs)
		}
		l.devicePresence[d.MAC] = true
		l.presenceMisses[d.MAC] = 0
	}
	for mac, wasOnline := range l.devicePresence {
		if !wasOnline {
			// Ya offline: la MAC no re-emite, pero el contador sigue
			// creciendo para que la poda pueda eliminarla (issue #206).
			l.presenceMisses[mac]++
			continue
		}
		if seen[mac] {
			continue
		}
		l.presenceMisses[mac]++
		if l.presenceMisses[mac] >= l.presenceOfflineAfter {
			l.insertDeviceEvent(mac, l.lastRouterFor(mac), deviceevents.StateOffline, nil, nowMs)
			l.devicePresence[mac] = false
		}
	}
	// Poda: MACs offline desde hace muchos ticks (se fueron para siempre) se
	// eliminan para que los mapas no crezcan sin límite (issue #206).
	// Zero-value (pruneAfter==0) = poda desactivada.
	if l.presencePruneAfter > 0 {
		for mac, misses := range l.presenceMisses {
			if misses >= l.presencePruneAfter {
				delete(l.presenceMisses, mac)
				delete(l.devicePresence, mac)
			}
		}
	}
	l.presenceSeen = true
}

// trackOfflineDevices (#1354): alerta volátil opt-in cuando un dispositivo
// marcado (override notify_offline) cae de la red. La transición
// online->offline se CONFIRMA tras offlineAlertNum (default 3) ticks offline
// seguidos, espejo de trackDevicePresence; un flap corto dentro de la gracia
// no emite nada. Anti-arranque: solo alerta para MACs vistas online alguna vez
// (una MAC ya offline al arrancar nunca "se desconecta"). Al volver online se
// retira la entrada volátil (engine.Remove), de modo que el feed se
// auto-resuelve. Toma l.mu internamente.
func (l *Live) trackOfflineDevices(devices []Device) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, d := range devices {
		if !d.NotifyOffline {
			continue
		}
		if d.Online {
			l.offlineOnline[d.MAC] = true
			if l.offlineAlerted[d.MAC] {
				l.offlineAlerted[d.MAC] = false
				l.engine.Remove("alert-device-offline-" + d.MAC.String())
			}
			l.offlineMisses[d.MAC] = 0
			continue
		}
		// Solo transiciones reales: MACs que ya vimos online en un ciclo previo.
		if !l.offlineOnline[d.MAC] {
			continue
		}
		l.offlineMisses[d.MAC]++
		if l.offlineMisses[d.MAC] >= l.offlineAlertNum && !l.offlineAlerted[d.MAC] {
			l.offlineAlerted[d.MAC] = true
			l.emitDeviceOffline(d)
		}
	}
}

// emitDeviceOffline emite la alerta volátil de desconexión (category clients,
// warn, urgente). ID estable por MAC: un incidente = una entrada del feed.
// Debe llamarse con l.mu tomado.
func (l *Live) emitDeviceOffline(d Device) {
	macStr := d.MAC.String()
	name := d.Name
	if name == "" {
		name = macStr
	}
	router := l.routerDisplayName(d.RouterID)
	l.engine.EmitVolatile(AlertEvent{
		ID:       "alert-device-offline-" + macStr,
		Category: alerts.CatClients, Urgent: true,
		Severity:    "warn",
		Title:       fmt.Sprintf("Device offline: %s", name),
		Description: fmt.Sprintf("%s went offline on %s", name, router),
		Hint:        alerts.HintFor(alerts.HintDeviceOffline),
		Type:        alerts.TypeDeviceOffline,
		Vars:        map[string]string{"device": name, "router": router},
		Time:        "just now", RouterID: d.RouterID,
	})
}

// insertDeviceEvent persiste una transición de presencia. Con db nil
// (demo/tests sin BD) es no-op. Debe llamarse con l.mu tomado.
func (l *Live) insertDeviceEvent(mac macaddr.MAC, routerID, state string, signalDbm *int, nowMs int64) {
	if l.db == nil {
		return
	}
	_ = deviceevents.Insert(l.db.DB, deviceevents.Event{
		TsMs: nowMs, MAC: mac, RouterID: routerID, State: state,
		SignalDbm: signalDbm,
	})
}

// lastRouterFor devuelve el último router conocido de una MAC desde
// device_attrib (o vacío si no hay registro). Debe llamarse con l.mu tomado.
func (l *Live) lastRouterFor(mac macaddr.MAC) string {
	if l.db == nil {
		return ""
	}
	var routerID string
	_ = l.db.QueryRow("SELECT router_id FROM device_attrib WHERE mac = ?", mac).Scan(&routerID)
	return routerID
}

// parseSpeedMbps converts a human speed string ("1 Gbps", "100 Mbps", "2.5G")
// to Mbps. Returns 0 on unknown formats.
func parseSpeedMbps(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	s = strings.ReplaceAll(s, "bps", "")
	s = strings.ReplaceAll(s, "Bps", "")
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "G") {
		numStr := strings.TrimSpace(strings.TrimSuffix(s, "G"))
		if v, err := strconv.ParseFloat(numStr, 64); err == nil {
			return int(v * 1000)
		}
	}
	if strings.HasSuffix(s, "M") {
		numStr := strings.TrimSpace(strings.TrimSuffix(s, "M"))
		if v, err := strconv.ParseFloat(numStr, 64); err == nil {
			return int(v)
		}
	}
	return 0
}

// recordPortSamples persists per-port time series samples (issue #302).
// Called after port stats are collected (SSH or agent path).
func (l *Live) recordPortSamples(routerID string, ports []EthPort, ts time.Time) {
	if l.db == nil || l.db.PortSeries == nil || len(ports) == 0 {
		return
	}
	for _, p := range ports {
		if p.ID == "" {
			continue
		}
		_ = l.db.PortSeries.RecordSample(portseries.PortSample{
			RouterID: routerID, PortID: p.ID, TS: ts,
			RxBytes: p.RxBytes, TxBytes: p.TxBytes,
			RxErrors: p.RxErrs, TxErrors: p.TxErrs,
			RxBps: p.RxBps, TxBps: p.TxBps,
			SpeedMbps: parseSpeedMbps(p.Speed),
		})
	}
}

// AdguardClients expone el cliente configurado (estándar o GL) para la
// ingesta del query log (#2078). Respeta el toggle de servicios: desactivado
// devuelve nil, nil. Se resuelve en cada llamada: la integración se puede
// configurar o apagar en caliente.
func (l *Live) AdguardClients() (*AdGuardClient, *AdGuardGlinetClient) {
	if l.db != nil {
		var v string
		if err := l.db.QueryRow("SELECT value FROM kv WHERE key = 'settings.services.adguard'").Scan(&v); err == nil && (v == "0" || v == "false") {
			return nil, nil
		}
	}
	return l.getAdguardClient()
}

// pollAdGuard: stats del cliente configurado; fallback inactivo si falla.
func (l *Live) pollAdGuard(ctx context.Context) *AdGuardStats {
	// Servicio desactivado en Ajustes > Servicios (#813): ni sondeo ni
	// penalización. Clave ausente = activo (compat).
	if l.db != nil {
		var v string
		if err := l.db.QueryRow("SELECT value FROM kv WHERE key = 'settings.services.adguard'").Scan(&v); err == nil && (v == "0" || v == "false") {
			return nil
		}
	}
	std, gl := l.getAdguardClient()
	if std == nil && gl == nil {
		return nil
	}
	var stats *AdGuardStats
	var err error
	host := ""
	if std != nil {
		scheme, host, port := std.endpoint()
		stats, err = std.GetStats(ctx)
		if err != nil {
			return &AdGuardStats{
				Scheme: scheme, Host: host, Port: port, Status: "inactive",
				TopBlocked: []TopBlocked{},
			}
		}
		return stats
	} else {
		host = gl.Host
		stats, err = gl.GetStats(ctx)
	}
	if err != nil {
		log.Printf("[netpulse] AdGuard inalcanzable: %v", err)
		return &AdGuardStats{
			Scheme: "http", Host: host, Port: 3000, Status: "inactive",
			TopBlocked: []TopBlocked{},
		}
	}
	return stats
}

// pollWireGuard: gateway WireGuard stats plus connect/disconnect alerts.
func (l *Live) pollWireGuard(devices []Device) *WireGuardStats {
	l.mu.Lock()
	gw := l.gatewayCfg
	l.mu.Unlock()
	if gw == nil {
		return nil
	}
	peerNames := map[string]WGPeerName{}
	for _, d := range devices {
		if d.IP != "" {
			peerNames[d.IP] = WGPeerName{ID: d.ID, Name: d.Name, Type: d.Type}
		}
	}
	// #1441: copia del conjunto de urgentes para estamparlo en cada peer sin
	// tener el mutex tomado durante el sondeo SSH.
	l.mu.Lock()
	urgent := l.wgUrgentCopyLocked()
	l.mu.Unlock()
	stats, err := GetWireGuardStats(l.pool, gw.SSHAddr(), l.cfg.WGInterface, "", peerNames, urgent)
	if err != nil {
		log.Printf("[netpulse] WireGuard unavailable: %v", err)
		return &WireGuardStats{Interface: l.cfg.WGInterface, Subnet: "", Status: "inactive", Peers: []WGPeer{}, RouterID: gw.ID}
	}
	// #2019: el poller necesita saber de qué router son estos peers para
	// persistir la serie y calcular la ventana de 30 días.
	stats.RouterID = gw.ID
	// Transitions run only on a successful poll: a failed poll would mark every
	// previously active peer as spuriously disconnected.
	l.applyWireGuardTransitions(stats, gw.ID)
	// #1445: recoge los flags urgentes de peers que dejaron de existir.
	l.pruneWGUrgent(stats.Peers)
	return stats
}

// wgUrgentPruneMisses (#1445): ausencias consecutivas en el dump antes de
// recoger un flag urgente. Un dump parcial (una interfaz no respondió, #714)
// no borra flags de peers vivos; sólo desaparece del router de verdad quien
// lleva varios sondeos seguidos sin aparecer.
const wgUrgentPruneMisses = 3

// pruneWGUrgent recoge las claves urgentes que llevan wgUrgentPruneMisses
// sondeos seguidos sin casar con ningún peer configurado. Con dumps vacíos no
// cuenta ausencias (no borra nada): sin peers no hay evidencia de nada.
func (l *Live) pruneWGUrgent(peers []WGPeer) {
	if len(peers) == 0 {
		return
	}
	present := map[string]bool{}
	for _, p := range peers {
		k := p.Key
		if k == "" {
			k = p.ID
		}
		present[k] = true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	changed := false
	for k := range l.wgUrgent {
		if present[k] {
			if l.wgUrgentMiss[k] != 0 {
				delete(l.wgUrgentMiss, k)
				changed = true
			}
			continue
		}
		l.wgUrgentMiss[k]++
		if l.wgUrgentMiss[k] >= wgUrgentPruneMisses {
			delete(l.wgUrgent, k)
			delete(l.wgUrgentMiss, k)
			changed = true
		}
	}
	if changed {
		l.saveWGUrgentLocked()
	}
}

// applyWireGuardTransitions emits connect (handshake) and disconnect alerts for
// peers whose active state changed since the last successful poll, and keeps
// wgActive/wgActiveSince in sync. A peer that was never active cannot emit a
// disconnect; the first post-boot cycle never emits a connect (warmup).
//
// #1443: el tracker se indexa por Key (pubkey base64url estable, #1441) con
// fallback a ID: WGPeer.ID puede cambiar entre sondeos ("peer-<idx>" según
// la posición en el dump) y un cambio de identificador simulaba un
// disconnect+connect fantasma. Los eventos de transición salen por
// EmitNoDedup: cada uno es un incidente real (un connect y un disconnect
// del mismo peer llevan el mismo título y el dedup de 5 min se comía los
// flaps). El warmup es un flag propio (wgPrimed), no len(wgActive)>0: con
// el guarda viejo, la primera conexión de un túnel iniciado por la unidad
// local (ciclo previo con 0 peers activos) se perdía para siempre.
//
// #1441: la alerta de un peer URGENTE sale con Urgent=true (aviso push); la de
// un peer normal con Urgent=false (solo queda en el log). La categoría y los
// IDs no cambian: lo único que distingue a un site-to-site de un portátil es
// el flag que puso el admin.
func (l *Live) applyWireGuardTransitions(stats *WireGuardStats, gwID string) {
	// wgTrackKey: identidad estable del peer para el tracker (#1443).
	wgTrackKey := func(p WGPeer) string {
		if p.Key != "" {
			return p.Key
		}
		return p.ID
	}
	activeNow := map[string]bool{}
	peerByKey := map[string]WGPeer{}
	for _, p := range stats.Peers {
		k := wgTrackKey(p)
		peerByKey[k] = p
		if p.Active {
			activeNow[k] = true
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	// Urgencia por peer: el flag viene estampado del sondeo (Urgent) y, por si
	// el llamador construyó los WGPeer a mano, se cruza con el conjunto
	// persistido por Key o por ID.
	urgentNow := map[string]bool{}
	for k, p := range peerByKey {
		urgentNow[k] = p.Urgent || l.wgUrgent[p.Key] || l.wgUrgent[p.ID]
	}

	// Disconnects: previously active peers no longer present in activeNow.
	// #1445: si el peer desapareció del dump en el mismo ciclo de su caída,
	// urgentNow no lo ve: se respalda con el conjunto persistido (la clave
	// trackeada ES la Key, así que l.wgUrgent[id] devuelve su flag aunque el
	// peer no esté en la muestra).
	for id := range l.wgActive {
		if activeNow[id] {
			continue
		}
		name := id
		if p, ok := peerByKey[id]; ok {
			name = p.Name
		}
		dur := wgDuration(time.Since(l.wgActiveSince[id]))
		l.engine.EmitNoDedup(AlertEvent{
			ID:          fmt.Sprintf("alert-wg-down-%s-%d", id, time.Now().UnixMilli()),
			Category:    alerts.CatVPN,
			Urgent:      urgentNow[id] || l.wgUrgent[id],
			Severity:    "info",
			Title:       "WireGuard disconnect",
			Description: fmt.Sprintf("%s disconnected after %s", name, dur),
			Type:        alerts.TypeWireguardDisconnect,
			Vars:        map[string]string{"peer": name, "duration": dur},
			Time:        "just now",
			RouterID:    gwID,
		})
		delete(l.wgActiveSince, id)
	}
	// Connects: newly active peers, skipping the first post-boot cycle
	// (warmup, wgPrimed) y sin dedup de 5 min: cada reconexión es un
	// incidente propio que el operador espera ver (#1443).
	for id := range activeNow {
		if l.wgActive[id] {
			continue
		}
		if l.wgPrimed {
			name := id
			if p, ok := peerByKey[id]; ok {
				name = p.Name
			}
			l.engine.EmitNoDedup(AlertEvent{
				ID:          fmt.Sprintf("alert-wg-%s-%d", id, time.Now().UnixMilli()),
				Category:    alerts.CatVPN,
				Urgent:      urgentNow[id],
				Severity:    "info",
				Title:       "WireGuard handshake",
				Description: name + " connected",
				Type:        alerts.TypeWireguardHandshake,
				Vars:        map[string]string{"peer": name},
				Time:        "just now",
				RouterID:    gwID,
			})
		}
		l.wgActiveSince[id] = time.Now()
	}
	l.wgActive = activeNow
	l.wgPrimed = true
}

// roamEchoWindow: durante cuánto tiempo se ignora el salto exactamente inverso
// al último emitido para la misma MAC (#1740). buildDevices se llama también
// con la foto cacheada del poll, así que una petición que caiga entre la
// escritura de la atribución y el refresco de la foto vería el AP anterior y
// emitiría el salto de vuelta.
const roamEchoWindow = 10 * time.Minute

// roamMark: último salto emitido para una MAC.
type roamMark struct {
	from string
	to   string
	at   time.Time
}

// roamIsEcho: true si (from → to) es el inverso exacto del último salto
// emitido para esa MAC y está dentro de la ventana de eco.
func (l *Live) roamIsEcho(mac macaddr.MAC, from, to string) bool {
	l.roamMu.Lock()
	defer l.roamMu.Unlock()
	m, ok := l.lastRoam[mac]
	if !ok {
		return false
	}
	return m.from == to && m.to == from && time.Since(m.at) < roamEchoWindow
}

func (l *Live) markRoam(mac macaddr.MAC, from, to string, at time.Time) {
	l.roamMu.Lock()
	defer l.roamMu.Unlock()
	if l.lastRoam == nil {
		l.lastRoam = map[macaddr.MAC]roamMark{}
	}
	l.lastRoam[mac] = roamMark{from: from, to: to, at: at}
}

// wgDuration humanizes a WireGuard session duration as "Xh Ym" (hours and
// minutes). Negative values collapse to "0h 0m".
func wgDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	return fmt.Sprintf("%dh %dm", h, m)
}

// arpUplinkDevs: las interfaces por las que la unidad sale a internet (la L3
// del uplink, la boca por debajo y las de cada uplink multi-WAN). Un bridge
// no cuenta: en un AP el uplink es la propia LAN (br-lan con DHCP cliente) y
// sus vecinos sí son clientes.
func arpUplinkDevs(p *routerPolled) map[string]bool {
	devs := map[string]bool{}
	add := func(dev string) {
		if dev != "" && !strings.HasPrefix(dev, "br-") {
			devs[dev] = true
		}
	}
	add(p.wanInfo.Device)
	add(p.wanInfo.Port)
	for _, d := range p.uplinkDevs {
		add(d)
	}
	if p.multiWan != nil {
		for _, u := range p.multiWan.Uplinks {
			add(u.Port)
		}
	}
	return devs
}

// netIfaceAuto devuelve false si alguno de los dispositivos Linux de la red
// lógica está en uplinks; en caso contrario true.
func netIfaceAuto(ni probe.NetIface, uplinks map[string]bool) bool {
	for _, d := range ni.Devices {
		if uplinks[d] {
			return false
		}
	}
	return true
}

// discoveryVerdict es cómo queda un dispositivo al combinar las filas del
// panel que lo cubren (varias redes pueden compartirlo, como wan y wan6 sobre
// la misma boca). Va de menor a mayor precedencia: se queda la mayor, así que
// un ajuste explícito manda sobre Automático y, entre explícitos, Off gana a On.
type discoveryVerdict int

const (
	verdictNone    discoveryVerdict = iota // sin ninguna fila que cubra el dispositivo
	verdictAutoOn                          // Automático: cuenta clientes
	verdictAutoOff                         // Automático: no cuenta (uplink)
	verdictOn                              // On explícito
	verdictOff                             // Off explícito: nada lo supera
)

// allowed indica si con este veredicto los vecinos cuentan como clientes.
func (v discoveryVerdict) allowed() bool {
	return v == verdictAutoOn || v == verdictOn
}

// rowVerdict es el veredicto de una sola fila con el modo guardado y lo que
// vale Automático para ella.
func rowVerdict(mode DiscoveryMode, auto bool) discoveryVerdict {
	switch mode {
	case DiscoveryOff:
		return verdictOff
	case DiscoveryOn:
		return verdictOn
	}
	if auto {
		return verdictAutoOn
	}
	return verdictAutoOff
}

// resolveDiscovery combina las filas que cubren el dispositivo dev de la
// unidad p: todas las redes que lo usan o, si no está en ninguna, su fila de
// dispositivo. Sin dispositivo (dev == "", agente antiguo) cuenta como
// siempre. uplinks puede ser nil y entonces se calcula aquí.
func resolveDiscovery(p *routerPolled, dev string, uplinks map[string]bool) discoveryVerdict {
	if p == nil || dev == "" {
		return verdictAutoOn
	}
	if uplinks == nil {
		uplinks = arpUplinkDevs(p)
	}
	v := verdictNone
	for _, ni := range p.netIfaces {
		if !slices.Contains(ni.Devices, dev) {
			continue
		}
		v = max(v, rowVerdict(p.cfg.DiscoveryOverrides.Networks[ni.Name], netIfaceAuto(ni, uplinks)))
		if v == verdictOff {
			return verdictOff // ninguna otra red puede cambiarlo
		}
	}
	if v != verdictNone {
		return v
	}
	return rowVerdict(p.cfg.DiscoveryOverrides.Devices[dev], !uplinks[dev])
}

// discoveryExplicitOn indica si dev queda decidido por un On explícito (alguna
// fila que lo cubre está en On y ninguna en Off).
func discoveryExplicitOn(p *routerPolled, dev string) bool {
	return resolveDiscovery(p, dev, nil) == verdictOn
}

// newDiscoveryRow construye una fila del panel normalizando el modo guardado
// y calculando su estado efectivo.
func newDiscoveryRow(kind DiscoveryKind, name string, saved DiscoveryMode, auto bool, neighbours int) DiscoveryIface {
	mode := DiscoveryAuto
	if saved.Explicit() {
		mode = saved
	}
	return DiscoveryIface{
		Kind:       kind,
		Name:       name,
		Mode:       mode,
		Auto:       auto,
		Effective:  mode.Resolve(auto),
		Neighbours: neighbours,
	}
}

// buildDiscoveryIfaces construye la tabla de descubrimiento del detalle del
// router (GET /api/routers/{id}): primero una fila "network" por cada entrada
// de p.netIfaces en su orden, y después una fila "device" (ordenada por
// nombre) por cada dispositivo fuera de cualquier red visto en arpDevs,
// uplinks u overrides de dispositivos. Devuelve nil si p es nil o no hay filas.
func buildDiscoveryIfaces(p *routerPolled) []DiscoveryIface {
	if p == nil {
		return nil
	}
	uplinks := arpUplinkDevs(p)
	neighbours := map[string]int{}
	for mac := range p.arp {
		if p.arpStale[mac] {
			continue
		}
		if dev := p.arpDevs[mac]; dev != "" {
			neighbours[dev]++
		}
	}

	coveredDevs := map[string]bool{}
	seenNets := map[string]bool{}
	out := make([]DiscoveryIface, 0, len(p.netIfaces))
	for _, ni := range p.netIfaces {
		seenNets[ni.Name] = true
		nb := 0
		for _, d := range ni.Devices {
			coveredDevs[d] = true
			nb += neighbours[d]
		}
		row := newDiscoveryRow(DiscoveryKindNetwork, ni.Name, p.cfg.DiscoveryOverrides.Networks[ni.Name], netIfaceAuto(ni, uplinks), nb)
		up := ni.Up
		row.Devices = ni.Devices
		row.Up = &up
		out = append(out, row)
	}
	// Overrides guardados de redes que ahora no aparecen en p.netIfaces:
	// se emiten igual que los de dispositivos para poder verlos, quitarlos y
	// no borrarlos al guardar cambios desde el panel.
	var missingNets []string
	for name, m := range p.cfg.DiscoveryOverrides.Networks {
		if name != "" && m.Explicit() && !seenNets[name] {
			missingNets = append(missingNets, name)
		}
	}
	sort.Strings(missingNets)
	for _, name := range missingNets {
		out = append(out, newDiscoveryRow(DiscoveryKindNetwork, name, p.cfg.DiscoveryOverrides.Networks[name], true, 0))
	}

	devSet := map[string]bool{}
	addDev := func(dev string) {
		if dev != "" && !coveredDevs[dev] {
			devSet[dev] = true
		}
	}
	for _, dev := range p.arpDevs {
		addDev(dev)
	}
	for dev := range uplinks {
		addDev(dev)
	}
	for dev, m := range p.cfg.DiscoveryOverrides.Devices {
		if m.Explicit() {
			addDev(dev)
		}
	}
	for _, dev := range slices.Sorted(maps.Keys(devSet)) {
		out = append(out, newDiscoveryRow(DiscoveryKindDevice, dev, p.cfg.DiscoveryOverrides.Devices[dev], !uplinks[dev], neighbours[dev]))
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// deviceBuild es la salida de construir los dispositivos de un tick: la lista
// viva junto con las MACs que las reglas de exclusión descartaron por no ser
// clientes.
//
// excluded (solo lectura) evita que ghostDevices saque como fantasma offline
// una MAC presente este tick que no es un cliente. purgeable es el subconjunto
// que seguro no corresponde a clientes (flota, sondas BLA, segmento WAN y peer
// de la ruta por defecto del gateway) y puede borrarse de device_seen.
type deviceBuild struct {
	devices   []Device
	excluded  map[macaddr.MAC]bool
	purgeable map[macaddr.MAC]bool
}

// buildDevices: unión de leases + MACs vistas (wireless > FDB satélites >
// FDB gateway si no hay memoria) + device_attrib (index.js:396-460).
func (l *Live) buildDevices(polled map[string]*routerPolled, wanPort string) []Device {
	l.mu.Lock()
	gw := l.gatewayCfg
	l.mu.Unlock()
	return l.buildDeviceSet(polled, gatewayID(gw), wanPort).devices
}

// buildDeviceSet construye los dispositivos del tick y recoge las MACs que sus
// reglas de exclusión dejaron fuera por no ser clientes (ver deviceBuild).
//
// gwID y wanPort los fija quien llama a partir de la misma lectura del
// gateway: si se leyera l.gatewayCfg aquí otra vez, un SetRouters entre medias
// podría aplicar la boca WAN de un gateway al ARP de otro.
func (l *Live) buildDeviceSet(polled map[string]*routerPolled, gwID, wanPort string) deviceBuild {
	leasesByMac := map[macaddr.MAC]DhcpLease{}
	leaseRouter := map[macaddr.MAC]string{}
	arpByMac := map[macaddr.MAC]string{}
	glByMac := map[macaddr.MAC]DhcpLease{}
	resByMac := map[macaddr.MAC]DhcpReservation{}
	for rID, p := range polled {
		for mac, ip := range p.arp {
			arpByMac[mac] = ip
		}
		for _, le := range p.leases {
			if le.MAC.IsValid() {
				leasesByMac[le.MAC] = le
				leaseRouter[le.MAC] = rID
			}
		}
		// Static reservations: the name and address pinned in
		// /etc/config/dhcp, and the only ones a client with a fixed address
		// of its own ever gets, since it never takes a lease.
		for _, r := range p.reservations {
			if r.MAC.IsValid() {
				resByMac[r.MAC] = r
			}
		}
		// gl-clients: fallback de IP para MACs sin lease (dnsmasq sin ese
		// cliente). No crea dispositivos: solo enriquece los ya resueltos
		// por wireless/FDB (issue #5 bug 1).
		for _, le := range p.glClients {
			if le.MAC.IsValid() && le.IP != "" {
				glByMac[le.MAC] = le
			}
		}
	}
	// Discovery (#338): aggregate mDNS host-by-IP and random MAC sets from
	// all polled routers. Used to enrich devices below.
	mdnsHostByIP := map[string]string{}
	randomMACs := map[macaddr.MAC]bool{}
	mdnsSvcByHost := map[string][]string{}
	mdnsModelByHost := map[string]string{}
	mdnsManufacturerByHost := map[string]string{}
	for _, p := range polled {
		if p.discovery == nil {
			continue
		}
		for ip, host := range p.discovery.HostByIP {
			mdnsHostByIP[ip] = host
		}
		for _, mac := range p.discovery.RandomMACs {
			randomMACs[mac] = true
		}
		for host, svcs := range p.discovery.Services {
			mdnsSvcByHost[host] = svcs
		}
		for host, model := range p.discovery.Models {
			mdnsModelByHost[host] = model
		}
		for host, manufacturer := range p.discovery.Manufacturers {
			mdnsManufacturerByHost[host] = manufacturer
		}
	}
	type knownInfo struct {
		routerID string
		band     string
		ap       string // #2570: BSSID del AP del último ciclo con asociación
		signal   *int
	}
	known := map[macaddr.MAC]knownInfo{}
	if l.db != nil {
		rows, err := l.db.Query("SELECT mac, router_id, band, signal_dbm, ap FROM device_attrib")
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var mac macaddr.MAC
				var routerID, band string
				var signal sql.NullInt64
				var ap sql.NullString
				if rows.Scan(&mac, &routerID, &band, &signal, &ap) == nil && mac.IsValid() {
					k := knownInfo{routerID: routerID, band: band, ap: ap.String}
					if signal.Valid {
						v := int(signal.Int64)
						k.signal = &v
					}
					known[mac] = k
				}
			}
		}
	}
	now := time.Now().UnixMilli()

	type seenInfo struct {
		routerID  string
		band      string
		wifiIface string
		ssid      string
		apBssid   string
		signal    *int
	}
	seen := map[macaddr.MAC]seenInfo{}
	// assocSeen (#1740): en qué routers vio ESTE ciclo a cada MAC. Solo se usa
	// para derivar roams. Si aparece en más de uno el dato es ambiguo (el orden
	// de iteración del mapa decide la atribución), así que no se emite nada.
	assocSeen := map[macaddr.MAC][]seenInfo{}
	// #2570: BSSID propio → unidad dueña, con su interfaz AP y SSID, de los
	// OwnBssids que manda cada agente. Una estación cuyo ApBssid es el AP de
	// otra unidad se atribuye a esa unidad aunque la reporte otro (un pusher
	// que habla por varios APs).
	type ownAp struct{ routerID, iface, ssid string }
	ownAps := map[macaddr.MAC]ownAp{}
	if l.agents != nil {
		for routerID := range polled {
			st := l.agents.Snapshot(routerID)
			if st == nil || st.Payload == nil || st.Payload.Data.Wireless == nil {
				continue
			}
			for _, ob := range st.Payload.Data.Wireless.OwnBssids {
				m, ok := macaddr.ParseOrWarn(macWarn, "agent.own_bssid", ob.BSSID)
				if !ok {
					continue
				}
				if _, dup := ownAps[m]; !dup {
					ownAps[m] = ownAp{routerID: routerID, iface: ob.Iface, ssid: ob.SSID}
				}
			}
		}
	}
	// (1) wireless de cualquier router: la ÚNICA que se persiste
	for routerID, p := range polled {
		for mac, w := range p.wireless {
			attRouter, attIface, attSSID := routerID, w.Iface, w.SSID
			apBssid := ""
			if raw := strings.TrimSpace(w.ApBssid); raw != "" {
				if apMac, err := macaddr.Parse(raw); err == nil {
					apBssid = apMac.String()
					if own, ok := ownAps[apMac]; ok && own.routerID != routerID {
						attRouter = own.routerID
						if own.iface != "" {
							attIface = own.iface
						}
						if own.ssid != "" {
							attSSID = own.ssid
						}
					}
				}
			}
			sig := w.SignalDbm
			seen[mac] = seenInfo{routerID: attRouter, band: w.Band, wifiIface: attIface, ssid: attSSID, apBssid: apBssid, signal: &sig}
			assocSeen[mac] = append(assocSeen[mac], seenInfo{routerID: attRouter, band: w.Band, wifiIface: attIface, ssid: attSSID, apBssid: apBssid, signal: &sig})
			if l.db != nil {
				_, _ = l.db.Exec(
					`INSERT INTO device_attrib (mac, router_id, band, signal_dbm, ap, last_seen) VALUES (?, ?, ?, ?, ?, ?)
					 ON CONFLICT(mac) DO UPDATE SET router_id=excluded.router_id, band=excluded.band, signal_dbm=excluded.signal_dbm, ap=excluded.ap, last_seen=excluded.last_seen`,
					mac, attRouter, w.Band, w.SignalDbm, apBssid, now)
			}
		}
	}
	// (1c) Roams derivados de la atribución (#1740): una flota agent-only no
	// tiene logread/hostapd que leer, así que el salto de AP se detecta
	// comparando la atribución del ciclo anterior (device_attrib, leída arriba
	// en known) con la de este. El evento entra por roamevents.InsertEvent, el
	// mismo camino que usa el colector SSH, así que la dedup por content_hash
	// y la retención son las mismas.
	if l.db != nil {
		for mac, obs := range assocSeen {
			if len(obs) != 1 {
				continue
			}
			cur := obs[0]
			prev, ok := known[mac]
			if !ok || prev.routerID == "" {
				continue // primera atribución: no es un salto
			}
			var detail string
			switch {
			case prev.routerID != cur.routerID:
				detail = fmt.Sprintf("roamed from %s to %s", prev.routerID, cur.routerID)
			case prev.ap != "" && cur.apBssid != "" && prev.ap != cur.apBssid:
				// #2570: mismo router (un controlador que habla por varios
				// APs), otro AP.
				detail = fmt.Sprintf("roamed from %s to %s", prev.ap, cur.apBssid)
			case prev.band != "" && cur.band != "" && prev.band != cur.band:
				detail = fmt.Sprintf("changed band from %s to %s on %s", prev.band, cur.band, cur.routerID)
			default:
				continue
			}
			if l.roamIsEcho(mac, prev.routerID, cur.routerID) {
				continue
			}
			if err := roamevents.InsertEvent(l.db.DB, roamevents.Event{
				TsMs:     now,
				RouterID: cur.routerID,
				Type:     roamevents.TypeConnected,
				MAC:      mac,
				Ap:       cur.apBssid,
				Detail:   detail,
			}); err == nil {
				l.markRoam(mac, prev.routerID, cur.routerID, time.UnixMilli(now))
			}
		}
	}
	// Bocas locales de los satélites y MACs de bridge de todos los routers
	// sondeados (#291/#656/#2533). Una boca de satélite que aprende una MAC de
	// bridge de otro router es un UPLINK (enlaza con otro equipo de red) y lo
	// que aprende por ahí es la LAN en tránsito, no clientes locales. En una
	// boca local está el cable del cliente: el primer satélite (orden fijo por
	// ID, sin el gateway) que la ve se la queda.
	brMacByRouter := map[macaddr.MAC]bool{}
	for _, pr := range polled {
		if pr.brMac.IsValid() {
			brMacByRouter[pr.brMac] = true
		}
	}
	satIDs := make([]string, 0, len(polled))
	for routerID := range polled {
		if routerID != gwID {
			satIDs = append(satIDs, routerID)
		}
	}
	sort.Strings(satIDs)
	satLocal := map[macaddr.MAC]string{}
	for _, routerID := range satIDs {
		p := polled[routerID]
		if p == nil {
			continue
		}
		infraPorts := l.uplinkPortsFor(routerID, p.fdb, brMacByRouter)
		for mac, port := range p.fdb {
			if infraPorts[port] {
				continue // uplink: MACs en tránsito, no clientes de este equipo
			}
			if _, ok := satLocal[mac]; !ok {
				satLocal[mac] = routerID
			}
		}
	}
	// (1b) hint wireless-side del FDB (#rotMAC): MACs que el bridge de un
	// router aprende en sus propios puertos de radio pero que la tabla de
	// estaciones no lista (MACs rotadas/aleatorias que siguen emitiendo,
	// clientes en backhaul 4-address). Sin esto la única evidencia que queda
	// es el FDB de tránsito del gateway y su fallback las dibuja como
	// cableadas colgadas del switch. Mandan sobre (2)/(3) pero NO sobre (1):
	// una asociación real de iw es siempre mejor evidencia que un FDB.
	// Orden determinista para MACs vistas por varios routers: ids ordenados y
	// first-wins (cada mapa wirelessSide clavea MACs distintas dentro de un
	// mismo router, así que el único empate posible es entre routers).
	{
		ids := make([]string, 0, len(polled))
		for routerID := range polled {
			ids = append(ids, routerID)
		}
		sort.Strings(ids)
		for _, routerID := range ids {
			p := polled[routerID]
			if p == nil {
				continue
			}
			for mac, band := range p.wirelessSide {
				if _, ok := seen[mac]; ok {
					continue
				}
				// #2531: un cliente cableado a un satélite WDS. El AP de arriba
				// aprende su MAC en el puerto del radio (este hint) y el
				// satélite en una boca LAN local. Si el satélite tiene la MAC
				// bridge de este router (la aprende por su radio o su FDB: es
				// un equipo que cuelga de él), la boca local es la evidencia
				// del cable y manda.
				if sat, ok := satLocal[mac]; ok && sat != routerID && p.brMac.IsValid() {
					sp := polled[sat]
					_, inFdb := sp.fdb[p.brMac]
					_, inSide := sp.wirelessSide[p.brMac]
					if inFdb || inSide {
						continue
					}
				}
				seen[mac] = seenInfo{routerID: routerID, band: band}
				// #1818: una MAC local sin IP ni lease no se recuerda.
				_, hasLocalLease := leasesByMac[mac]
				_, localWasKnown := known[mac]
				if l.db != nil && persistLocalMAC(mac, arpByMac[mac], hasLocalLease, localWasKnown) {
					// Sin signal_dbm en el DO UPDATE: el hint no trae RSSI y
					// pisar con NULL el último bueno de una asociación real
					// rompería la serie de señal del dispositivo.
					_, _ = l.db.Exec(
						`INSERT INTO device_attrib (mac, router_id, band, signal_dbm, last_seen) VALUES (?, ?, ?, ?, ?)
						 ON CONFLICT(mac) DO UPDATE SET router_id=excluded.router_id, band=excluded.band, last_seen=excluded.last_seen`,
						mac, routerID, band, nil, now)
				}
			}
		}
	}
	l.mu.Lock()
	registered := make(map[string]bool, len(l.routers))
	for _, rc := range l.routers {
		registered[rc.ID] = true
	}
	l.mu.Unlock()
	// A stored attribution outlives the router it names. Deleting a router --
	// or an integration that registered some, as the UniFi scraper did for
	// each AP -- leaves its clients in device_attrib pointing at an id that
	// no longer exists, and every per-router count then attributes them to
	// nothing: the gateway's card showed 18 of the 45 clients it serves.
	// Hand them to the gateway, which is the router actually serving them
	// once the one they remember is gone.
	if gwID != "" {
		for mac, k := range known {
			if k.routerID != "" && !registered[k.routerID] {
				k.routerID = gwID
				known[mac] = k
			}
		}
	}
	// (2) FDB de satélites: pista solo de ESTE tick (no se guarda).
	// REGLA DE RECONCILIACIÓN (issue #656): una MAC aprendida por un satélite
	// en una boca que NO es su uplink (boca no-infra) es un cliente cableado
	// directo de ESE satélite — el FDB la aprendió en un puerto físico suyo.
	// Aunque el gateway también la vea en su FDB (porque el satélite está
	// bridged al mismo segmento L2, como un dumb AP/bridge), la boca local
	// del satélite es la evidencia más específica de dónde va el cable, así
	// que se atribuye al satélite.
	// El uplink queda excluido por infraPorts (boca donde se aprende una MAC
	// de bridge de otro router = tránsito); aquí NO se cuenta.
	// (3) FDB del gateway: solo las MACs que ningún satélite haya reclamado
	// en una boca local, para no quedarse fuera si el gateway las ve en su
	// propio FDB (misma LAN bridged).
	// EXCEPCIÓN preservada: los routers agent-only (switches con agente
	// propio) son la fuente más específica — sus dispositivos se conservan
	// con RouterID del switch (esta ruta ya los trataba por separado).
	// MACs de bridge de todos los routers sondeados: una boca de satélite
	// que aprende una de ellas es un UPLINK (enlaza con otro equipo de red),
	// y lo que aprende por ahí es el resto de la LAN en tránsito, no clientes
	// locales. Sin esto, un switch agent-only (excepción de abajo) se
	// atribuía toda la red vista por su uplink (#291).
	for mac, routerID := range satLocal {
		if _, ok := seen[mac]; ok {
			continue
		}
		seen[mac] = seenInfo{routerID: routerID, band: "cable"}
	}
	// (3) FDB del gateway (mala pista; no se guarda). La memoria WiFi solo
	// descarta lo aprendido por un uplink: ahí el gateway sigue viendo en
	// tránsito al cliente WiFi que ya se fue de un satélite. En una boca
	// local es un cable enchufado al gateway, aunque ese equipo fuera WiFi
	// alguna vez (#2516: quedaba offline hasta caducar device_attrib).
	if gwID != "" {
		if gwPolled := polled[gwID]; gwPolled != nil {
			gwInfra := l.uplinkPortsFor(gwID, gwPolled.fdb, brMacByRouter)
			for mac, port := range gwPolled.fdb {
				if _, ok := seen[mac]; ok {
					continue
				}
				if _, ok := known[mac]; ok && gwInfra[port] {
					continue
				}
				seen[mac] = seenInfo{routerID: gwID, band: "cable"}
			}
		}
	}
	// (4) ARP (#507): hosts cableados con IP estática visibles SOLO en la
	// tabla ARP del router (ni wireless, ni FDB, ni lease).
	// Se itera en orden de router ID para atribuir deterministamente el
	// RouterID correcto cuando varios routers ven la misma MAC (misma LAN).
	// La exclusión de MACs de router/bridge se aplica en el bucle de
	// dispositivos (routerMacs), igual que para leases/known: aquí no se
	// duplica ese filtro.
	//
	// Presence needs a CONFIRMED neighbour, not merely an entry in the
	// table: the kernel keeps a stale neighbour for minutes after the host
	// has gone, and this branch is the last resort -- the host has no lease,
	// no FDB entry and no wireless association, so nothing else would
	// contradict it. The map then drew a device that is not there, and, with
	// no port either, hung it off the gateway bubble. A host that really is
	// connected answers, so the kernel reconfirms it and it stays; a host
	// that is only remembered drops out on the next tick instead of waiting
	// for the entry to age out. A source that cannot report states (old
	// agent, /proc/net/arp fallback) marks nothing stale and keeps the old
	// behaviour.
	// excluded (solo lectura) y purgeable (subconjunto seguro para borrar de
	// device_seen) recogen en este mismo pase las MACs descartadas como no
	// clientes. Se normalizan una sola vez al entrar.
	excluded := map[macaddr.MAC]bool{}
	purgeable := map[macaddr.MAC]bool{}
	markNonClient := func(m macaddr.MAC, purge bool) {
		if m.IsValid() {
			excluded[m] = true
			if purge {
				purgeable[m] = true
			}
		}
	}
	// #1485: el ARP aprendido en el puerto WAN del gateway identifica al
	// primer salto del enlace (ONT/módem en bridge tras PPPoE). Va antes del
	// paso ARP general para que ese MAC no se atribuya como cliente LAN: se
	// marca WanSide y lo dibuja el mapa como peer WAN bajo Internet. Solo si
	// no tiene ya evidencia LAN (la LAN manda) y solo en la boca WAN del
	// gateway, nunca en sus bocas LAN.
	wanSide := map[macaddr.MAC]bool{}
	// wanIgnored (#2183): ARP del puerto WAN que no es el peer de la ruta
	// por defecto. Se absorben en `seen` (no se atribuyen a una boca LAN)
	// pero no se materializan como dispositivo: en una WAN con subred
	// pública compartida son decenas de equipos ajenos.
	wanIgnored := map[macaddr.MAC]bool{}
	if gwID != "" && wanPort != "" {
		if gwP := polled[gwID]; gwP != nil && !discoveryExplicitOn(gwP, wanPort) {
			peerIP := strings.TrimSpace(gwP.wanInfo.Gateway)
			for mac, dev := range gwP.arpDevs {
				if dev != wanPort {
					continue
				}
				if _, ok := seen[mac]; ok {
					continue
				}
				seen[mac] = seenInfo{routerID: gwID, band: "cable"}
				markNonClient(mac, true)
				// Sin IP de puerta de enlace WAN no hay forma de saber cuál
				// es el primer salto: se conserva el comportamiento anterior
				// (#1485) en vez de esconder el peer a ciegas.
				if peerIP == "" || strings.EqualFold(strings.TrimSpace(gwP.arp[mac]), peerIP) {
					wanSide[mac] = true
				} else {
					wanIgnored[mac] = true
				}
			}
		}
	}
	arpConfirmed := map[macaddr.MAC]bool{}
	for _, p := range polled {
		for mac := range p.arp {
			if !p.arpStale[mac] {
				arpConfirmed[mac] = true
			}
		}
	}
	arpRouterIDs := make([]string, 0, len(polled))
	for routerID := range polled {
		arpRouterIDs = append(arpRouterIDs, routerID)
	}
	sort.Strings(arpRouterIDs)
	for _, routerID := range arpRouterIDs {
		p := polled[routerID]
		uplinks := arpUplinkDevs(p)
		for mac := range p.arp {
			if _, ok := seen[mac]; ok {
				continue
			}
			// La memoria WiFi no veta un vecino confirmado (#2516): el kernel
			// lo acaba de validar, así que el equipo está, sea cual sea el
			// medio por el que se conectaba antes.
			if !arpConfirmed[mac] {
				continue
			}
			// Un vecino aprendido en una red o dispositivo con el descubrimiento
			// desactivado (por defecto, el uplink de la unidad) no es cliente.
			// El del gateway ya lo recogió arriba #1485 como WanSide salvo que
			// haya un override explícito "on" para wanPort.
			if !resolveDiscovery(p, p.arpDevs[mac], uplinks).allowed() {
				// Solo se oculta, nunca se purga: un Off no debe borrar el
				// historial de una red, y un vecino del uplink de una unidad
				// puede ser cliente de otra.
				markNonClient(mac, false)
				continue
			}
			seen[mac] = seenInfo{routerID: routerID, band: "cable"}
		}
	}
	// (5) Atribución sticky (#678): un cableado que este tick solo aparece en el
	// FDB del gateway por su UPLINK (tránsito) o en la tabla ARP —donde gana el
	// gateway por orden alfabético— recupera el router real donde la memo lo vio
	// por última vez en una boca local. Solo corrige ATRIBUCIÓN: no crea
	// presencia (el dispositivo ya estaba en `seen`). Si el gateway lo ve en una
	// boca NO-uplink, esa evidencia fresca manda y no se toca.
	// Copia bajo l.mu: otras peticiones concurrentes actualizan la memo
	// mientras este bucle la lee.
	l.mu.Lock()
	memo := maps.Clone(l.fdbMemo)
	l.mu.Unlock()
	if gwID != "" && len(memo) > 0 {
		gwPolled := polled[gwID]
		gwInfraPorts := map[string]bool{}
		if gwPolled != nil {
			gwInfraPorts = l.uplinkPortsFor(gwID, gwPolled.fdb, brMacByRouter)
		}
		nowMs := time.Now().UnixMilli()
		ttlMs := fdbStickyTTL.Milliseconds()
		for mac, s := range seen {
			if s.band != "cable" || s.routerID != gwID {
				continue
			}
			m, ok := memo[mac]
			if !ok || nowMs-m.ts > ttlMs || m.routerID == "" || m.routerID == gwID {
				continue
			}
			// El gateway solo lo ve por el uplink (o no lo ve en su FDB): el
			// cable está en el satélite según la última observación local.
			if gwPolled != nil {
				if port, inFdb := gwPolled.fdb[mac]; inFdb && !gwInfraPorts[port] {
					continue // boca local del gateway: evidencia fresca, no tocar
				}
			}
			seen[mac] = seenInfo{routerID: m.routerID, band: "cable"}
		}
	}

	allMacs := map[macaddr.MAC]bool{}
	for mac := range leasesByMac {
		allMacs[mac] = true
	}
	for mac := range seen {
		allMacs[mac] = true
	}
	for mac := range known {
		allMacs[mac] = true
	}
	routerMacs := map[macaddr.MAC]bool{}
	addRouterMAC := func(m macaddr.MAC, purge bool) {
		if !m.IsValid() {
			return
		}
		routerMacs[m] = true
		markNonClient(m, purge)
	}
	// issue #196: MACs de bridge de los routers REGISTRADOS (persistidas),
	// no solo las de los routers que sondeó bien en este tick. Un router que
	// falló el sondeo sigue sin ser "cliente desconocido".
	if l.db != nil {
		if rows, err := l.db.Query("SELECT mac FROM routers WHERE mac IS NOT NULL AND mac != ''"); err == nil {
			for rows.Next() {
				var mac macaddr.MAC
				if rows.Scan(&mac) == nil {
					addRouterMAC(mac, true)
				}
			}
			rows.Close()
		}
	}
	// #1206: los BSSID propios de la flota (reportados por los agentes,
	// #1087) son infraestructura, no clientes: sin esto aparecían en la
	// tabla de clientes al dejar de filtrarse por la retención de #1145.
	if l.agents != nil {
		for _, b := range l.agents.LocalBssids() {
			addRouterMAC(b, true)
		}
	}
	for _, p := range polled {
		addRouterMAC(p.brMac, true)
		// #1307: los BSSID de radios sondeados por SSH se purgan y se ocultan
		// como fantasmas, pero no entran en routerMacs para no alterar la lista
		// que reciben inferTopology ni las alertas (filterTombstoned ya los
		// retira de la lista final).
		for _, r := range p.radios {
			markNonClient(r.BSSID, true)
		}
		// #1489: identidades del propio switch (MACs de su puerto interno/CPU).
		// Un vecino las aprende al gestionarlo y sin esto salen como clientes.
		for _, mac := range p.selfMacs {
			addRouterMAC(mac, true)
		}
	}
	// #1489: la MAC que responde por la IP de gestion de una unidad de flota es
	// la propia unidad (pila de mgmt del switch), no un cliente: su FDB la ve en
	// el puerto interno y las FDB vecinas la aprenden al gestionarla. Se absorbe
	// junto a las MACs de bridge, pero solo en lectura (no se purga de
	// device_seen): una IP de Host reasignada o mal escrita, o subredes
	// solapadas, podrían apuntar a un cliente real. Si el Host es un nombre, no
	// casa con ninguna IP de ARP y no absorbe nada.
	mgmtHosts := map[string]bool{}
	for _, p := range polled {
		if p.cfg.Host != "" {
			mgmtHosts[p.cfg.Host] = true
		}
	}
	l.mu.Lock()
	for _, rc := range l.routers {
		if rc.Host != "" {
			mgmtHosts[rc.Host] = true
		}
	}
	// #1278/#1307: cubrir también bridge MACs y BSSIDs del último sondeo
	// conocido (unidades caídas en este tick), igual que fleetSeenMACs.
	for _, p := range l.lastPolled {
		markNonClient(p.brMac, true)
		for _, r := range p.radios {
			markNonClient(r.BSSID, true)
		}
	}
	l.mu.Unlock()
	if len(mgmtHosts) > 0 {
		for _, p := range polled {
			for mac, ip := range p.arp {
				if mgmtHosts[ip] {
					addRouterMAC(mac, false)
				}
			}
		}
	}
	// #1791: el vecino de la ruta por defecto del gateway (su siguiente salto
	// WAN) no es un cliente de la LAN. Aparecía en la lista porque su MAC está
	// en la tabla ARP y ninguna otra evidencia lo reclamaba. Se absorbe por la
	// IP de la puerta de enlace WAN, no por un prefijo de MAC ni por un puerto,
	// que en PPPoE no existe.
	defaultRouteMacs := map[macaddr.MAC]bool{}
	for routerID, p := range polled {
		gwIP := strings.TrimSpace(p.wanInfo.Gateway)
		if gwIP == "" {
			continue
		}
		for mac, ip := range p.arp {
			if strings.EqualFold(strings.TrimSpace(ip), gwIP) {
				defaultRouteMacs[mac] = true
				// #2183: el peer del gateway tampoco es un cliente y se purga
				// del registro, esté o no en wanPort; el de otras unidades se
				// excluye solo en lectura.
				markNonClient(mac, gwID != "" && routerID == gwID)
			}
		}
	}
	// issue #196: allowlist de dispositivos confiables (mac → alias).
	knownMacs := map[macaddr.MAC]string{}
	if l.db != nil {
		if rows, err := l.db.Query("SELECT mac, name FROM known_macs"); err == nil {
			for rows.Next() {
				var mac macaddr.MAC
				var name string
				if rows.Scan(&mac, &name) == nil && mac.IsValid() {
					knownMacs[mac] = name
				}
			}
			rows.Close()
		}
	}
	// issue #437/#797: overrides manuales de dispositivo (icono, nombre
	// visible y tipo) sobre el dispositivo auto-descubierto.
	deviceOverrides := l.loadDeviceOverrides()
	lldpCapsByMac := map[macaddr.MAC]string{}
	for _, p := range polled {
		for _, nb := range p.lldp {
			if nb.ChassisMac.IsValid() && len(nb.Caps) > 0 {
				lldpCapsByMac[nb.ChassisMac] = strings.Join(nb.Caps, ",")
			}
		}
	}
	// #2163: preferencia global de fuentes de nombre. Vacía = precedencia de
	// siempre; con orden manda sobre ella, salvo en los nombres fijados
	// (manual y alias) y salvo la elección por cliente.
	nameOrder := l.preferredNameOrder()
	devices := []Device{}
	for mac := range allMacs {
		if routerMacs[mac] || defaultRouteMacs[mac] {
			continue // los routers y la ruta por defecto no son clientes
		}
		if wanIgnored[mac] {
			continue // #2183: vecino del segmento WAN, no es de esta red
		}
		if isBatadvBlaMAC(mac) {
			markNonClient(mac, true)
			continue // #1818: sonda LOOP DETECT del mesh, no es un host
		}
		macStr := mac.String()
		lease, hasLease := leasesByMac[mac]
		s, isSeen := seen[mac]
		// Fabricante desconocido = campo VACÍO, no un literal. El server no
		// tiene idioma: "Desconocido" viajaba tal cual hasta la UI y salía en
		// español en una interfaz en inglés. Quien pinta, traduce.
		manufacturer := oui.Lookup(macStr)
		defaultRouterID := gwID
		if defaultRouterID == "" {
			if rID, ok := leaseRouter[mac]; ok {
				defaultRouterID = rID
			}
		}
		d := Device{
			ID:  mac.DeviceID(),
			MAC: mac, Manufacturer: manufacturer,
			TrafficMbps: 0, Sparkline: []float64{},
			RouterID: defaultRouterID, Band: "—",
			Online: isSeen, WanSide: wanSide[mac],
		}
		res, hasRes := resByMac[mac]
		// #2163 fase 2: lo que cada fuente propone para este cliente. No
		// cambia la seleccion, solo se publica para que el panel lo liste.
		evidence := nameEvidence{}
		if hasRes {
			evidence.Reservation = res.Name
		}
		if hasLease {
			evidence.DHCP = lease.Hostname
		}
		if hasLease {
			switch {
			case lease.Hostname != "":
				d.Name = lease.Hostname
				d.NameSource = "dhcp"
			case hasRes && res.Name != "":
				d.Name = res.Name
				d.NameSource = "reservation"
			default:
				d.Name = macStr
			}
			d.IP = lease.IP
			if lease.LeaseExpiresAt != nil {
				remaining := int(*lease.LeaseExpiresAt - now/1000)
				if remaining < 0 {
					remaining = 0
				}
				d.LeaseRemaining = &remaining
			}
		} else {
			d.Name = macStr
			// The name pinned in /etc/config/dhcp: a client with a fixed
			// address of its own never takes a lease, so this is the only
			// name the router has for it.
			if hasRes {
				if res.Name != "" {
					d.Name = res.Name
					d.NameSource = "reservation"
				}
				d.IP = res.IP
			}
			// Fallback gl-clients (GL.iNet): el cliente no tiene lease pero el
			// firmware sí conoce su IP (y a veces nombre). (issue #5 bug 1)
			if gl, ok := glByMac[mac]; ok {
				d.IP = gl.IP
				if gl.Hostname != "" {
					d.Name = gl.Hostname
					d.NameSource = "glinet"
					evidence.GLinet = gl.Hostname
				}
			}
		}
		// Fallback ARP (#377): el DHCP vive en otro equipo, pero cualquier
		// router de la flota que enrute la LAN conoce la MAC→IP.
		if d.IP == "" {
			if ip, ok := arpByMac[mac]; ok {
				d.IP = ip
			}
		}
		if hasRes && res.Name != "" && d.Name == res.Name {
			d.namePinned = true
		}
		// issue #196: la allowlist manda sobre el nombre por defecto. Con
		// alias (Name != MAC) el dispositivo deja de ser "desconocido".
		if alias, ok := knownMacs[mac]; ok && alias != "" {
			d.Name = alias
			d.NameSource = "known_mac"
			evidence.KnownMAC = alias
			d.namePinned = true
		}
		// issue #437/#797: overrides manuales (icono, nombre) se aplican sobre
		// el dispositivo auto-descubierto; el nombre manual manda incluso
		// sobre el alias de la allowlist.
		if ov, ok := deviceOverrides[mac]; ok {
			if ov.Icon != "" {
				d.IconOverride = ov.Icon
			}
			if ov.Name != "" {
				d.Name = ov.Name
				d.NameOverride = ov.Name
				d.NameSource = "manual"
				evidence.Manual = ov.Name
				d.namePinned = true
			}
		}
		vendorClass := ""
		clientID := ""
		if hasLease {
			vendorClass = lease.VendorClass
			clientID = lease.ClientID
		}
		// Tipo estimado con reglas deterministas (hostname, huella DHCP y
		// capacidades LLDP). Con nombre-MAC (sin hostname) queda "desconocido".
		d.Type = GuessDeviceType(d.Name, d.Manufacturer, vendorClass, clientID, lldpCapsByMac[mac])
		// mDNS enrichment (#338): resolve hostname from IP → lookup services.
		mdnsModel, mdnsManufacturer := "", ""
		if d.IP != "" {
			if host, ok := mdnsHostByIP[d.IP]; ok {
				mdnsModel = mdnsModelByHost[host]
				mdnsManufacturer = mdnsManufacturerByHost[host]
				evidence.MDNS = host
				if svcs, ok := mdnsSvcByHost[host]; ok {
					d.MdnsServices = svcs
				}
				// mDNS can replace a MAC fallback or an unpinned generated name.
				// A meaningful DHCP name, reservation, alias or manual name stays.
				if !d.namePinned && !isGeneratedDeviceName(host) && (d.Name == macStr || isGeneratedDeviceName(d.Name)) {
					previousName := d.Name
					d.Name = host
					d.NameSource = "mdns"
					// The first guess only had the MAC or a placeholder. Let the
					// mDNS hostname feed the same rules without replacing other evidence.
					if d.Type == "desconocido" || isGeneratedDeviceName(previousName) {
						d.Type = GuessDeviceType(d.Name, d.Manufacturer, vendorClass, clientID, lldpCapsByMac[mac])
					}
				}
			}
		}
		// Static-IP hosts never take a lease: fall back to their PTR record.
		if d.Name == macStr && d.IP != "" {
			if host := l.rdns.Name(d.IP); host != "" {
				d.Name = host
				d.NameSource = "rdns"
				evidence.RDNS = host
				// The type above was guessed from the MAC, which says
				// nothing. Guess it again now that there is a hostname.
				d.Type = GuessDeviceType(d.Name, d.Manufacturer, vendorClass, clientID, lldpCapsByMac[mac])
			}
		}
		// #1818: el bit localmente administrado se calcula aquí. La lista del
		// agente es una foto del escaneo de discovery, así que una MAC
		// efímera (el NMRP de Netgear al reiniciar para actualizar firmware)
		// vive en el FDB unos segundos y nunca entra en ella.
		if randomMACs[mac] || mac.IsLocallyAdministered() {
			d.RandomMAC = true
		}
		// mDNS-based type refinement (#338): if the hostname/DHCP classification
		// yielded "desconocido" but mDNS services are available, try to classify.
		// A real product signature is more specific than the generic service map.
		if d.Type == "desconocido" && len(d.MdnsServices) > 0 {
			if signature := guessFromMdnsSignatures(d.MdnsServices, mdnsModel, mdnsManufacturer); signature != "" {
				d.Type = signature
			} else {
				d.Type = guessFromMdns(d.MdnsServices)
			}
		}
		// issue #797: el tipo manual manda sobre la clasificación (reglas,
		// huella DHCP y refinación mDNS).
		if ov, ok := deviceOverrides[mac]; ok && ov.DeviceType != "" {
			d.Type = ov.DeviceType
			d.TypeOverride = ov.DeviceType
		}
		// #1354: flag opt-in de alerta por desconexión (override persistido).
		if ov, ok := deviceOverrides[mac]; ok {
			d.NotifyOffline = ov.NotifyOffline
		}
		if isSeen {
			d.RouterID = s.routerID
			d.Band = s.band
			d.WifiIface = s.wifiIface
			d.SSID = s.ssid
			d.ApBssid = s.apBssid
			d.SignalDbm = s.signal
		} else if k, ok := known[mac]; ok {
			d.RouterID = k.routerID
			d.Band = k.band
			d.SignalDbm = k.signal
		} else if rID, ok := leaseRouter[mac]; ok && d.RouterID == "" {
			d.RouterID = rID
		}
		// #551: TrafficMbps del cliente desde el rate en memoria (nlbwmon u
		// hostapd) sin consultar la store en cada rebuild. Solo online; los
		// offline no tienen rate (la UI pinta "—").
		if isSeen {
			if rxBps, txBps := l.clientBwRateFor(mac); rxBps+txBps > 0 {
				d.TrafficMbps = (rxBps + txBps) / 1e6
			}
		}
		// #2163 fase 2: la lista de candidatos sale con el cliente. Solo se
		// emite cuando hay mas de uno (ver nameCandidates).
		d.NameCandidates = nameCandidates(evidence)
		// #2163: si el usuario eligió una fuente para este cliente, manda
		// sobre la precedencia mientras esa fuente tenga algo que proponer.
		// Un nombre manual completo (ov.Name) sigue por encima: eso es un
		// nombre escrito, no una fuente, y ya se aplicó y fijó arriba.
		if o, ok := deviceOverrides[mac]; ok && o.NameSource != "" {
			d.NameSourceOverride = o.NameSource
			if o.Name == "" {
				if v := candidateValue(evidence, o.NameSource); v != "" {
					d.Name = v
					d.NameSource = o.NameSource
				}
			}
		} else if len(nameOrder) > 0 && !d.namePinned {
			// #2163: la preferencia global reordena las fuentes que no son
			// nombres escritos por el usuario.
			if v, src := preferredName(evidence, nameOrder); v != "" {
				d.Name = v
				d.NameSource = src
			}
		}
		devices = append(devices, d)
	}
	// #1757: la VLAN de un cliente sale de la evidencia exacta del bridge (la
	// VLAN con la que aprendió su MAC), no del PVID del puerto por el que
	// entró. Solo rellena el hueco: el `tag=` que declara el hipervisor para un
	// invitado manda y se aplica después.
	for i := range devices {
		if devices[i].Vlan > 0 || !devices[i].MAC.IsValid() {
			continue
		}
		if p := polled[devices[i].RouterID]; p != nil {
			if v := p.fdbVlans[devices[i].MAC]; v > 0 {
				devices[i].Vlan = v
				devices[i].VlanKnown = true
			}
		}
	}
	fillVlanFromGateway(devices, polled, gwID)
	// Give clients learned only in an SNMP switch's FDB a traffic figure from
	// that port's counters (see switchporttraffic.go).
	l.applySnmpSwitchPortTraffic(polled, devices)
	// Orden estable por MAC (issue #656): buildDevices itera un mapa de Go
	// (allMacs), cuyo orden es aleatorio entre ticks. Ese orden llega al
	// frontend y alimenta la asignación de ranuras de los anillos de la
	// topología → los chips saltaban de posición al refrescar. Ordenar por
	// MAC hace el contrato determinista para el mismo set de dispositivos.
	sort.Slice(devices, func(i, j int) bool { return devices[i].MAC.Compare(devices[j].MAC) < 0 })
	// #1151: canónicas + fusión de enlazadas (orden: normalizar -> fusionar).
	return deviceBuild{
		devices:   normalizeDevices(mergeLinkedDevices(devices, l.deviceLinks())),
		excluded:  excluded,
		purgeable: purgeable,
	}
}

// normalizeDevices: deduplica por MAC (la forma canónica ya la impone
// macaddr.MAC). La caché gl-clients de GL.iNet emite MACs con guiones y
// entradas caducadas: sin deduplicar el mismo cliente puede aparecer repetido
// (#1145). Gana la entrada online; hostname/IP/fabricante de la descartada
// enriquecen a la conservada.
func normalizeDevices(devices []Device) []Device {
	byMac := make(map[macaddr.MAC]int, len(devices))
	out := make([]Device, 0, len(devices))
	for _, d := range devices {
		if i, ok := byMac[d.MAC]; ok {
			a, b := out[i], d
			if b.Online && !a.Online {
				a, b = b, a
			}
			if a.Hostname == "" {
				a.Hostname = b.Hostname
			}
			if a.IP == "" {
				a.IP = b.IP
			}
			if a.Manufacturer == "" {
				a.Manufacturer = b.Manufacturer
			}
			if a.Name == "" {
				a.Name = b.Name
			}
			out[i] = a
			continue
		}
		byMac[d.MAC] = len(out)
		out = append(out, d)
	}
	return out
}

// emitTempAlert emite la alerta de temperatura alta UNA vez por proceso
// (flag, como el JS), usando el umbral del router (issue #716; default 65).
// Debe llamarse con l.mu tomado.
func (l *Live) emitTempAlert(cfg RouterConfig, router Router) {
	thr := cfg.TempThresholdValue()
	if router.Temp == nil || *router.Temp <= thr || l.lastStatus[cfg.ID+":temp"] == "warn" {
		return
	}
	l.lastStatus[cfg.ID+":temp"] = "warn"
	l.engine.Emit(AlertEvent{
		ID:       fmt.Sprintf("alert-temp-%s-%d", cfg.ID, time.Now().UnixMilli()),
		Category: alerts.CatRouter, Urgent: true,
		Severity:    "warn",
		Title:       "High temperature on " + router.Name,
		Description: fmt.Sprintf("%d °C, above the threshold (%d °C)", *router.Temp, thr),
		Hint:        alerts.HintFor(alerts.HintHighTemp),
		Type:        alerts.HintHighTemp,
		Vars:        map[string]string{"router": router.Name, "temp": strconv.Itoa(*router.Temp), "threshold": strconv.Itoa(thr)},
		Time:        "just now", RouterID: cfg.ID,
	})
}

// computeHealth (index.js:462-486).
// Umbrales de la subnota WAN (#2450). La latencia no tiene ajuste en
// Ajustes como sí lo tienen la temperatura o la señal débil, así que estos
// valores son el default del producto y no una preferencia del usuario:
// 100 ms es donde una línea fija deja de sentirse inmediata y 250 ms donde
// una videollamada ya molesta. Por debajo de 100 ms no se penaliza nada.
const (
	wanLatencyOkMs   = 100.0
	wanLatencyBadMs  = 250.0
	wanLatencyMaxPen = 30 // penalización máxima de la subnota por latencia
)

// healthSignals agrupa lo que las subnotas WAN y WiFi necesitan y que
// computeHealth no recibía (#2450). nil, o cualquiera de sus dos mitades sin
// fuente, se traduce en NoData para esa barra: es la diferencia entre "no hay
// nada que reprochar" y "no lo he mirado", y antes las dos se pintaban igual.
type healthSignals struct {
	// wan nil = la vista no tiene WAN que juzgar.
	wan *WAN
	// wanLossKnown/wanLatencyKnown: el cero de LossPct y LatencyMs es
	// ambiguo (puede ser "perfecto" o "la fuente no lo reporta", que es
	// exactamente lo que pasa en un gateway cuyo agente no manda latencia),
	// así que quien construye la señal dice si el dato existe.
	wanLossKnown    bool
	wanLatencyKnown bool
	// wifiTotal: clientes WiFi online con señal medida. 0 = sin fuente.
	wifiTotal int
	// wifiWeak: de ellos, los que están por debajo del umbral de señal
	// débil configurado (el MISMO que ya dispara la alerta, no uno nuevo).
	wifiWeak int
}

// wifiHealthSignals cuenta clientes WiFi online por señal usando el umbral
// configurado en Ajustes (#2450). Un cliente sin señal medida no cuenta ni a
// favor ni en contra: la ausencia de medida no es una medida.
func wifiHealthSignals(devices []Device, weakDbm int) (total, weak int) {
	for _, d := range devices {
		if !d.Online || d.SignalDbm == nil || d.Band == "cable" {
			continue
		}
		total++
		if *d.SignalDbm <= weakDbm {
			weak++
		}
	}
	return total, weak
}

func computeHealth(routers []Router, adguard *AdGuardStats, wg *WireGuardStats, sig *healthSignals) HealthScore {
	score := 100
	breakdown := []HealthDelta{}
	wanScore := 100
	wifiScore := 100
	infraScore := 100
	svcScore := 100
	// #2450: sin señal no hay nota. Las dos barras nacen "sin datos" y solo
	// dejan de estarlo si abajo se encuentra algo que medir.
	wanNoData := sig == nil || sig.wan == nil
	wifiNoData := sig == nil || sig.wifiTotal == 0

	for _, r := range routers {
		if r.Status == "offline" {
			score -= 30
			infraScore -= 40
			breakdown = append(breakdown, HealthDelta{Label: r.Name + " offline", Delta: -30})
		} else if r.Temp != nil {
			thr := r.TempThreshold
			if thr <= 0 {
				thr = DefaultTempThreshold
			}
			if *r.Temp > thr {
				score -= 8
				infraScore -= 10
				breakdown = append(breakdown, HealthDelta{Label: "temp. " + r.Name, Delta: -8})
			}
		}
	}
	if adguard != nil && adguard.Status != "active" {
		score -= 5
		svcScore -= 20
		breakdown = append(breakdown, HealthDelta{Label: "AdGuard inactivo", Delta: -5})
	}
	// #1442: VPN en la nota de salud. "inactive" con interfaces descubiertas
	// = túnel caído (quirk #714: sin interfaces WireGuard en el router el
	// estado también es "inactive", pero Interface queda vacío y NO se
	// penaliza: no hay nada que vigilar). Con la interfaz caída no se
	// cuentan peers: están caídos por ella, no por sí mismos (no doble
	// penalización). Cada peer importante (urgente, #1441) caído resta
	// acotado para que uno solo no domine la nota.
	if wg != nil && wg.Status != "active" && wg.Interface != "" {
		score -= 10
		svcScore -= 15
		breakdown = append(breakdown, HealthDelta{Label: "WireGuard caído", Delta: -10})
	} else if wg != nil {
		urgentDown := []string{}
		for _, p := range wg.Peers {
			if p.Urgent && !p.Active {
				urgentDown = append(urgentDown, p.Name)
			}
		}
		if len(urgentDown) > 0 {
			delta := 6 * len(urgentDown)
			if delta > 12 {
				delta = 12
			}
			score -= delta
			svcScore -= delta + 3
			if len(urgentDown) == 1 {
				breakdown = append(breakdown, HealthDelta{Label: "peer WireGuard " + urgentDown[0] + " caído", Delta: -delta})
			} else {
				breakdown = append(breakdown, HealthDelta{Label: fmt.Sprintf("%d peers WireGuard importantes caídos", len(urgentDown)), Delta: -delta})
			}
		}
	}
	// #2450: la subnota WAN. Solo la caída TOTAL toca la nota global y entra
	// en el desglose: es inequívoca y es la que alguien está esperando ver.
	// La pérdida parcial y la latencia se quedan en su propia barra, que para
	// eso existe: degradan la experiencia sin que la red esté rota, y
	// mezclarlas en la nota global convertiría cualquier tarde regular en un
	// "Atención" que nadie sabría interpretar.
	if !wanNoData {
		w := sig.wan
		if sig.wanLossKnown && w.LossPct >= 100 {
			// Misma señal con la que trackWanDown declara la WAN caída; allí
			// hace falta debounce porque emite una alerta, aquí no porque la
			// nota se recalcula entera en cada vista.
			wanScore = 0
			score -= 30
			breakdown = append(breakdown, HealthDelta{Label: "WAN caída", Delta: -30})
		} else if sig.wanLossKnown && w.LossPct > 0 {
			// 1 % de pérdida ya se nota en una llamada; 20 % deja la barra
			// en rojo y es la cota (40 puntos) para que la pérdida sola no
			// vacíe la nota.
			pen := int(math.Round(w.LossPct * 2))
			if pen > 40 {
				pen = 40
			}
			wanScore -= pen
		}
		if sig.wanLatencyKnown && w.LatencyMs > wanLatencyOkMs {
			// Rampa lineal entre el umbral bueno y el malo, acotada: una
			// línea a 250 ms o peor pierde los 30 puntos y ahí se queda.
			frac := (w.LatencyMs - wanLatencyOkMs) / (wanLatencyBadMs - wanLatencyOkMs)
			if frac > 1 {
				frac = 1
			}
			wanScore -= int(math.Round(frac * float64(wanLatencyMaxPen)))
		}
	}
	// #2450: la subnota WiFi mide qué parte de los clientes inalámbricos está
	// mal servida, con el umbral de señal débil que ya hay configurado en
	// Ajustes (no se inventa otro). Un móvil al fondo del jardín no es un
	// fallo de la red, así que la nota global solo se entera cuando la
	// proporción deja de ser anecdótica.
	if !wifiNoData {
		ratio := float64(sig.wifiWeak) / float64(sig.wifiTotal)
		wifiScore -= int(math.Round(ratio * 100))
		if ratio >= 0.25 {
			score -= 5
			breakdown = append(breakdown, HealthDelta{
				Label: fmt.Sprintf("señal WiFi débil en %d de %d clientes", sig.wifiWeak, sig.wifiTotal),
				Delta: -5,
			})
		}
	}
	if score < 0 {
		score = 0
	}
	if wanScore < 0 {
		wanScore = 0
	}
	if wifiScore < 0 {
		wifiScore = 0
	}
	if infraScore < 0 {
		infraScore = 0
	}
	if svcScore < 0 {
		svcScore = 0
	}
	label := "Atención"
	if score >= 85 {
		label = "Excelente"
	} else if score >= 65 {
		label = "Bueno"
	}
	note := "Sin penalizaciones."
	if len(breakdown) > 0 {
		labels := make([]string, len(breakdown))
		for i, b := range breakdown {
			labels[i] = b.Label
		}
		note = "Penalizado por: " + strings.Join(labels, ", ") + "."
	}
	return HealthScore{
		Score: score, Label: label, Caption: "Puntuación de salud de la red",
		Note: note, Breakdown: breakdown,
		Subscores: []Subscore{
			{Key: "wan", Label: "WAN", Score: wanScore, NoData: wanNoData},
			{Key: "wifi", Label: "WiFi", Score: wifiScore, NoData: wifiNoData},
			{Key: "infra", Label: "Infra", Score: infraScore},
			{Key: "services", Label: "Servicios", Score: svcScore},
		},
	}
}

// defaultWan (index.js:488-503).
func (l *Live) defaultWan(gw *RouterConfig) WAN {
	l.mu.Lock()
	var p *routerPolled
	if gw != nil {
		p = l.lastPolled[gw.ID]
	}
	l.mu.Unlock()
	wan := WAN{
		Plan: "—", PublicIP: "—", Isp: "—", PeakTodayTime: "—", Total24h: 0,
	}
	if p != nil {
		if p.net != nil {
			wan.DownMbps = mbps(p.net.RxBps)
			wan.UpMbps = mbps(p.net.TxBps)
		}
		if p.latencyMs != nil {
			wan.LatencyMs = *p.latencyMs
		}
		if p.lossPct != nil {
			wan.LossPct = *p.lossPct
		}
		// Conexión WAN real (issue #276): proto/IP/gateway/DNS desde ubus.
		// #2226: una unidad que solo publica IPv6 (pusher K8s, gateway con
		// v6 y sin v4) también entra, o su dirección se quedaría fuera.
		if wi := p.wanInfo; wi.IP != "" || wi.Proto != "" || wi.IPv6 != "" {
			wan.Proto = wi.Proto
			if wi.IP != "" {
				wan.PublicIP = wi.IP
			}
			wan.Gateway = wi.Gateway
			wan.DNS = wi.DNS
			wan.IPv6 = wi.IPv6
			// #2418: de qué interfaz salen las cifras de tráfico.
			wan.RateIface = wi.RateIface
		}
	}
	// Resumen del día desde la BD (issue #169): pico de hoy, media y total
	// 24h solo los poblaba el modo demo; aquí se calculan con la tabla raw.
	if gw != nil {
		ds := l.wanDayStats(gw.ID)
		wan.PeakTodayMbps = ds.peakMbps
		wan.PeakTodayTime = ds.peakTime
		wan.AvgDownMbps = ds.avgMbps
		wan.Total24h = ds.totalBytes
		// #2047: el mismo resumen, por rango, para que las cifras de debajo
		// de la gráfica sigan al rango seleccionado.
		wan.RangeStats = l.wanRangeStats(gw.ID)
	}
	return wan
}

// GetOverview: single-flight (los llamantes concurrentes comparten sondeo).
// Si buildOverview paniquea, el líder lo transforma en error y todos los
// seguidores reciben ese error en vez de bloquear para siempre.
func (l *Live) GetOverview(ctx context.Context) (ov *Overview, err error) {
	l.sfMu.Lock()
	if c := l.sfCall; c != nil {
		l.sfMu.Unlock()
		<-c.done
		return c.ov, c.err
	}
	c := &sfCall{done: make(chan struct{})}
	l.sfCall = c
	l.sfMu.Unlock()

	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic en buildOverview: %v\n%s", r, debug.Stack())
			ov = nil
		}
		c.ov, c.err = ov, err
		close(c.done)
		l.sfMu.Lock()
		l.sfCall = nil
		l.sfMu.Unlock()
	}()
	return l.buildOverview(ctx)
}

// fillSparklineFromPorts rellena la línea de 24 h de las unidades que no
// publican serie propia de throughput (switch beacon, SNMP sin métricas
// agregadas, pusher external): sale de sus puertos en port_series, no de la
// tabla metrics (siempre 0 ahí).
//
// #1741: la condición no puede colgar de VitalsAvailable (un pusher que
// confirma CPU/temp la deja en true y el respaldo nunca corría) y un pusher
// RouterOS/AsusWRT manda tasas por boca en vez de contadores de tramas, así
// que se prueba primero la serie en bps y se cae a frames solo si está vacía.
func (l *Live) fillSparklineFromPorts(routerList []Router) {
	for i := range routerList {
		l.fillSparklineFromPortsOne(&routerList[i])
	}
}

// fillSparklineFromPortsOne aplica el respaldo de #1741 a un solo router.
// #1871: el detalle de la unidad construye con buildRouter sin pasar por
// buildOverview, así que la línea de 24 h del detalle seguía a cero en un
// pusher aunque la tarjeta de flota ya estuviera bien.
func (l *Live) fillSparklineFromPortsOne(r *Router) {
	if l.db == nil || l.db.PortSeries == nil || r == nil {
		return
	}
	if !r.sparklineFromPorts || !allZeroF(r.Sparkline) {
		return
	}
	if sp, err := l.db.PortSeries.HourlyBpsTotal(r.ID, len(r.Sparkline)); err == nil && len(sp) > 0 && !allZeroF(sp) {
		r.Sparkline = sp
		return
	}
	if sp, err := l.db.PortSeries.HourlyFpsTotal(r.ID, len(r.Sparkline)); err == nil && len(sp) > 0 && !allZeroF(sp) {
		r.Sparkline = sp
	}
}

func (l *Live) buildOverview(ctx context.Context) (*Overview, error) {
	polled := l.pollAll(ctx)
	l.mu.Lock()
	routers := append([]RouterConfig(nil), l.routers...)
	gw := l.gatewayCfg
	l.mu.Unlock()

	routerList := make([]Router, 0, len(routers))
	for _, cfg := range routers {
		p := polled[cfg.ID]
		if cfg.Disabled {
			// #1085: unidad pausada: última snapshot conocida (o el
			// esqueleto) con estado "paused"; nunca offline ni alerta.
			routerList = append(routerList, l.pausedRouter(cfg))
			continue
		}
		if p == nil {
			l.mu.Lock()
			prev := l.lastGood[cfg.ID]
			fails := l.failCount[cfg.ID]
			l.mu.Unlock()
			if prev != nil && fails < 2 {
				routerList = append(routerList, *prev)
			} else {
				routerList = append(routerList, l.offlineRouter(cfg))
			}
			continue
		}
		router := l.buildRouter(p, l.metricsHistory(cfg.ID, "24h"))
		l.mu.Lock()
		l.lastGood[cfg.ID] = &router
		l.emitTempAlert(cfg, router)
		l.mu.Unlock()
		routerList = append(routerList, router)
	}
	gwID := gatewayID(gw)
	built, distNodes := l.attributeDeviceSet(polled, gwID, time.Now().UnixMilli())
	devices := built.devices
	// Capa 2 manual (issue #142): overrides de topología tras el autodiscover.
	// Sin BD (tests/demo) → no-op.
	var overrides []TopologyOverride
	if l.db != nil {
		overrides = loadTopologyOverrides(l.db)
		devices, distNodes = applyTopologyOverrides(routerList, devices, distNodes, overrides)
	}
	// Capa 3 PVE (#561): si hay cluster Proxmox configurado, el inventario
	// read-only sella hypervisor/ct con attachTo correcto (la relación
	// CT→host no es deducible del L2) y crea los distnodes kind=hypervisor
	// para que el frontend anide los CTs bajo el host. Va DESPUÉS de los
	// overrides manuales: un override explícito del usuario tiene prioridad
	// sobre el sello.
	distNodes = l.sealProxmoxInfra(devices, distNodes)

	// Aviso de señal débil con ciclo de vida completo (#1452): un episodio
	// abierto por MAC, disparo con guarda de 24 h entre episodios y cierre
	// automático cuando la señal se mantiene por encima del umbral + margen
	// de histéresis durante N muestras consecutivas. Un cliente sin datos
	// (offline o sin señal reportada) no cuenta como recuperado. La
	// itinerancia no abre ni cierra nada: se juzga la señal del cliente.
	var weakSignalDB *sql.DB
	if l.db != nil {
		weakSignalDB = l.db.DB
	}
	weakDbm := alerts.WeakSignalDbm(weakSignalDB)
	weakHyst := alerts.WeakSignalHysteresisDbm(weakSignalDB)
	weakSamples := alerts.WeakSignalResolveSamples(weakSignalDB)
	weakNow := time.Now().UnixMilli()
	for i := range devices {
		d := &devices[i]
		l.mu.Lock()
		st := l.weakStates[d.MAC]
		fireID, resolveID, episodeStart := alerts.WeakSignalStep(&st, d.MAC.String(), d.SignalDbm, d.Online, weakDbm, weakHyst, weakSamples, weakNow)
		l.weakStates[d.MAC] = st
		if fireID != "" || resolveID != "" {
			routerName := l.routerDisplayName(d.RouterID)
			if routerName == "" {
				routerName = d.RouterID
			}
			if fireID != "" {
				l.engine.Emit(AlertEvent{
					ID:       fireID,
					Category: alerts.CatSignal, Urgent: false,
					Severity: "warn", Title: "Weak signal on " + d.Name,
					Description: fmt.Sprintf("%d dBm on %s - check coverage or move closer to an AP", *d.SignalDbm, routerName),
					Hint:        alerts.HintFor(alerts.HintWifiWeak),
					Type:        alerts.HintWifiWeak,
					Vars:        map[string]string{"device": d.Name, "signal": strconv.Itoa(*d.SignalDbm), "router": routerName},
					Time:        "just now", RouterID: d.RouterID,
				})
			}
			if resolveID != "" {
				// El episodio cerrado se conserva en el log con su ts de
				// cierre (#1349); el evento ok referencia qué cierra y lleva
				// el valor de recuperación y la duración del episodio. Si el
				// usuario desestimó la alerta a mano antes, no se emite el
				// cierre (su ID ya no está en el feed).
				wasOpen := l.engine.Has(resolveID)
				l.engine.Resolve(resolveID)
				if wasOpen {
					l.emitWeakRecovered(d, routerName, resolveID, episodeStart, weakNow)
				}
			}
		}
		l.mu.Unlock()
	}
	// #1292: lápidas filtradas de la lista final (una estación stale del AP
	// re-emite la MAC en cada ciclo sin pasar por device_seen).
	devices = l.filterTombstoned(devices)
	// #1818: fuera los MAC que duran menos de un minuto, ANTES de alertar de
	// desconocidos y de escribir en device_seen.
	devices = l.settleTransient(devices, time.Now().UnixMilli())
	// #2183: los no-clientes confirmados (flota, sondas BLA, segmento WAN y
	// peer del gateway) no se registran; si quedaron filas viejas, se purgan
	// para que no reaparezcan como fantasmas offline.
	l.purgeSeenMACs(built.purgeable)
	l.trackUnknownDevices(devices, distNodes)
	l.trackWiFiNoIP(devices, distNodes)
	l.trackOfflineDevices(devices)
	l.trackDevicePresence(devices, time.Now().UnixMilli())
	// #954: first/last seen persistente de TODOS los clientes online.
	// #1323: los que entran al registro por primera vez CON nombre alertan
	// ("new client"); los sin nombre los cubre unknown-device (#234).
	firstTimers := l.noteDevicesSeen(devices, time.Now().UnixMilli())
	l.trackNewClients(firstTimers, devices, distNodes)
	// #1095: el overview (snapshot SSE del que vive la tabla de clientes)
	// escribía las marcas pero NUNCA las aplicaba: la UI en vivo mostraba
	// "—" aunque la API REST las tuviera (sólo los detalles las aplicaban).
	l.applyDeviceSeen(devices)
	// #1145: retención indefinida - clientes del registro que ya no se ven
	// en ninguna fuente viva salen como offline (con último nombre y seen).
	// El overview es el snapshot SSE del que vive la tabla de clientes.
	devices = append(devices, l.ghostDevices(devices, built.excluded)...)
	// Clientes reales por router (atribución wireless/FDB, no leases)
	countClientsPerRouter(routerList, devices)
	// Sparkline de la tarjeta para fuentes sin throughput bps (#1741).
	l.fillSparklineFromPorts(routerList)
	adguard := l.pollAdGuard(ctx)
	wireguard := l.pollWireGuard(devices)
	// #2439: con la flota ya construida se puede decir qué unidad está al otro
	// extremo de cada túnel de sitio. pollWireGuard no puede hacerlo: solo ve
	// el dump del gateway.
	matchSitePeers(wireguard, routerList)
	// Supresión topológica (#332): actualizar el grafo hijo→padre. Va AQUÍ y no
	// antes porque desde #2482 el grafo respeta los sitios, y para eso hace
	// falta saber qué unidad está al otro extremo de cada túnel, que es
	// justamente lo que acaba de resolver matchSitePeers.
	l.mu.Lock()
	if gw != nil && l.suppression != nil {
		l.suppression.SetTopology(suppressionParents(routerList, gw.ID, wireguard))
	}
	l.mu.Unlock()
	// MACs registradas (routers.mac): permiten a fleetFdbEvidence anclar
	// unidades sin bridge MAC utilizable (DSM: docker0 en bridgeDetect, sin
	// lldpd) desde el FDB del switch que aprende su NIC (p. ej. NAS en xg4).
	registeredMacs := make(map[string]macaddr.MAC, len(routerList))
	for _, r := range routerList {
		if r.MAC.IsValid() {
			registeredMacs[r.ID] = r.MAC
		}
	}
	// #1279: uplinks resueltos por LLDP (regla de puerto raíz); mandan sobre
	// la evidencia FDB/device en buildTopoSemantics. Se calcula ANTES que la
	// FDB para sembrar profundidades: un switch core cuya MAC de chasis nadie
	// aprende no tiene candidato padre por FDB y, sin semilla, su profundidad
	// queda desconocida y las unidades cableadas en él caen al gateway.
	lldpEvidence := fleetLldpEvidence(polled, gwID)
	seedDepth := uplinkDepths(gwID, polledIDs(polled), lldpEvidence)
	fdbEvidence := fleetFdbEvidence(polled, gwID, registeredMacs, seedDepth)
	// #1321: los attaches manuales (#142) cuya MAC es la bridge de una unidad
	// de flota fijan su uplink por encima de toda inferencia.
	overrideUplinks := fleetOverrideEvidence(overrides, routerList)
	uplinks, uplinkSrc := mergeUplinks(gwID, fdbEvidence, lldpEvidence, overrideUplinks)
	wan := l.defaultWan(gw)
	for _, r := range routerList {
		if r.ID == gwID && r.Status == "offline" {
			wan.PublicIP = "—"
		}
	}
	trafficOf := func(rang string) []TrafficPoint {
		h := l.metricsHistory(gwID, rang)
		out := make([]TrafficPoint, 0, len(h))
		for _, p := range h {
			out = append(out, TrafficPoint{T: p.t, Down: p.down, Up: p.up})
		}
		return out
	}
	ag := AdGuardStats{Status: "inactive", TopBlocked: []TopBlocked{}}
	if adguard != nil {
		ag = *adguard
	}
	wgStats := WireGuardStats{Interface: l.cfg.WGInterface, Subnet: "", Status: "inactive", Peers: []WGPeer{}}
	if wireguard != nil {
		wgStats = *wireguard
	}
	online := 0
	for _, d := range devices {
		if d.Online {
			online++
		}
	}
	top := append([]Device(nil), devices...)
	sort.SliceStable(top, func(i, j int) bool { return top[i].TrafficMbps > top[j].TrafficMbps })
	if len(top) > 5 {
		top = top[:5]
	}
	// #1051: evidencia FDB directa para anclar uplinks de flota sin depender
	// de que la unidad aparezca como device (la MAC bridge de cada router
	// aprendida en el FDB de otro miembro dice dónde cuelga).
	// El motor de alertas es el dueño de la lista y del read-state
	// (SPEC-ALERTAS §3-4): UnreadAlerts = no leídas que pasaron config.
	alertsCopy := l.engine.List()
	unread := l.engine.UnreadCount()
	usteerAvailable := l.usteerAvailableCached()
	dawnDetected := dawnDeprecatedFromPolled(polled)
	// #1417: los clientes cableados que la FDB de un switch de flota aprendió
	// en un puerto no-raíz cuelgan físicamente de él (switches SNMP externos
	// de #1137 incluidos). Antes de la semántica: los blobs del gateway que
	// queden vacíos los absorbe después #1374 sin dejar huérfanos.
	claimSwitchFdbClients(polled, devices, distNodes, gwID, uplinks)
	// Facet fold (NETPULSE-ONE-LEGION): an agent row the fleet declared
	// facet of an existing device is not a box - it drops out of the
	// canvas and the overview's router list, and the parent device
	// carries the pointer (Device.Facet) so its panels render inside the
	// device's detail view. Health still scores the FULL fleet: a stopped
	// agent keeps costing the pill, the badge lives on the device.
	healthRouters := routerList
	routerList, devices = foldFacetRouters(routerList, devices, overrides, func(id string) ([]probe.WorkloadItem, int, bool) {
		p := polled[id]
		if p == nil {
			return nil, 0, false
		}
		// #2236 freshness: past the TTL the census is not data, it is a
		// fossil - fold without chips (gnacho on #2233).
		w := freshWorkloads(p.workloads, p.polledAt, l.nowMillis())
		if w == nil {
			return nil, 0, false
		}
		return w.Items, len(w.Items), true
	})
	topo := buildTopoSemantics(routerList, devices, wgStats, distNodes, wan.Gateway, uplinks, uplinkSrc) // SPEC-65 D65-3 + #1042/#1051/#1279/#1321
	// #1374: retirar de la lista que ve el frontend los distnodes absorbidos
	// como sombra de un switch gestionado. Slice NUEVO: filtrar in situ
	// reescribe el backing array compartido y duplica el último (#1378).
	if len(topo.AbsorbedDists) > 0 {
		absorbed := map[string]bool{}
		for _, id := range topo.AbsorbedDists {
			absorbed[id] = true
		}
		filtered := make([]DistributionNode, 0, len(distNodes))
		for _, dn := range distNodes {
			if !absorbed[dn.ID] {
				filtered = append(filtered, dn)
			}
		}
		distNodes = filtered
	}
	fillUplinkSpeeds(polled, distNodes, topo.Links)
	fillWiredSpeeds(polled, distNodes, topo.Links) // #1384
	// #1429/#1471: la boca del hijo sale de los uplinks ya fusionados.
	fillUplinkSpeedsFromChild(polled, uplinks, topo.Links)
	// #2450: señales de las subnotas WAN y WiFi, que hasta ahora salían a 100
	// fijo porque computeHealth no recibía nada con lo que juzgarlas. Los
	// "known" se leen del polled del gateway y NO del WAN ya montado: ahí el
	// cero de pérdida y de latencia es indistinguible de "la fuente no lo
	// reporta", que es justo el caso de un gateway cuyo agente no manda
	// latencia. El umbral de señal débil es el que ya hay en Ajustes.
	hsig := &healthSignals{wan: &wan}
	if gp := polled[gwID]; gp != nil {
		hsig.wanLossKnown = gp.lossPct != nil
		hsig.wanLatencyKnown = gp.latencyMs != nil
	}
	hsig.wifiTotal, hsig.wifiWeak = wifiHealthSignals(devices, weakDbm)
	return &Overview{
		Health:  computeHealth(healthRouters, adguard, wireguard, hsig),
		WAN:     wan,
		Traffic: TrafficByRange{H1: trafficOf("1h"), H24: trafficOf("24h"), D7: trafficOf("7d"), D30: trafficOf("30d")},
		Adguard: ag, Wireguard: wgStats, Routers: routerList,
		DeviceTotals: DeviceTotals{
			Total: len(devices), Online: online, KnownOffline: len(devices) - online,
			NewToday: countNewToday(devices),
		},
		TopDevices: top, Alerts: alertsCopy, UnreadAlerts: unread,
		DistributionNodes: distNodes,
		Topology:          topo,
		Devices:           devices,
		Usteer:            &UsteerOverview{Available: usteerAvailable},
		DawnDeprecated:    dawnDetected,
		RoamingDaemon:     classifyRoamingDaemon(usteerAvailable, dawnDetected),
		VM:                ViewModelVersion, // SPEC-65 D65-4
		Ts:                time.Now().Unix(),
	}, nil
}

// emitWeakRecovered emite el cierre del episodio de señal débil (#1452).
// El cierre lleva ID ESTABLE por MAC (alert-weak-<mac>-ok) y va con
// EmitOrUpdate (#1518): un episodio nuevo del mismo dispositivo REEMPLAZA la
// entrada anterior en el log en vez de apilar otra "resuelta" idéntica (un
// cliente que oscila de cobertura dejaba dos cierres iguales a los 27 min).
// El histórico de episodios no se pierde: queda en los avisos originales
// (warn), marcados como resueltos por #1349. Se llama con l.mu tomado, igual
// que el resto de emisiones del bucle de dispositivos.
func (l *Live) emitWeakRecovered(d *Device, routerName, resolveID string, episodeStart, weakNow int64) {
	recSignal := ""
	if d.SignalDbm != nil {
		recSignal = strconv.Itoa(*d.SignalDbm)
	}
	durMin := int((weakNow - episodeStart) / 60000)
	dur := "<1 min"
	if durMin >= 1 {
		dur = fmt.Sprintf("%d min", durMin)
	}
	l.engine.EmitOrUpdate(AlertEvent{
		ID:       fmt.Sprintf("alert-weak-%s-ok", d.MAC),
		Category: alerts.CatSignal, Urgent: false,
		Severity: "ok", Title: "Weak signal resolved on " + d.Name,
		Description: fmt.Sprintf("back to %s dBm on %s after %s", recSignal, routerName, dur),
		Type:        alerts.TypeWifiWeakRecovered,
		Vars:        map[string]string{"device": d.Name, "signal": recSignal, "router": routerName, "duration": dur},
		Resolves:    []string{resolveID},
		Time:        "just now", RouterID: d.RouterID,
	})
}

// classifyRoamingDaemon decide que daemon de roaming esta activo en la red a
// partir de los flags recogidos del sondeo (#428).
func classifyRoamingDaemon(usteerAvailable, dawnDetected bool) RoamingDaemon {
	switch {
	case usteerAvailable && dawnDetected:
		return RoamingDaemonBoth
	case usteerAvailable:
		return RoamingDaemonUsteer
	case dawnDetected:
		return RoamingDaemonDawn
	default:
		return RoamingDaemonNone
	}
}

// dawnDeprecatedFromPolled devuelve true si algún router reporta DAWN en
// el payload del agente. Extraído para poder testearlo sin levantar SSH.
func dawnDeprecatedFromPolled(polled map[string]*routerPolled) bool {
	for _, p := range polled {
		if p.dawnDetected {
			return true
		}
	}
	return false
}

// usteerAvailableCached devuelve si hay usteer en la red (cacheado). Lanza un
// refresco asíncrono (1 SSH al gateway, TTL 30s) cuando el cache está stale,
// sin bloquear el overview: la primera llamada devuelve false y el flag llega
// en el overview siguiente una vez refrescado.
func (l *Live) usteerAvailableCached() bool {
	l.mu.Lock()
	avail := l.usteerAvailable
	checked := l.usteerCheckedAt
	checking := l.usteerChecking
	gw := l.gatewayCfg
	l.mu.Unlock()
	if gw == nil {
		return false
	}
	if checking || time.Since(checked) < 30*time.Second {
		return avail
	}
	l.mu.Lock()
	l.usteerChecking = true
	host := gw.SSHAddr()
	l.mu.Unlock()
	go func() {
		out, err := l.pool.Run(host, "ubus call usteer local_info", 4*time.Second)
		l.mu.Lock()
		l.usteerChecking = false
		l.usteerCheckedAt = time.Now()
		l.usteerAvailable = err == nil && strings.TrimSpace(out) != ""
		l.mu.Unlock()
	}()
	return avail
}

// BoardInfoFor (#477): último ubus system board cacheado del router, ya sea
// por push del agente (polledFromAgent) o por sondeo SSH. Solo lectura.
func (l *Live) BoardInfoFor(id string) *BoardInfo {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.boardCache[id]
}

// GetRouters: tarjetas desde la caché del último tick (index.js:600-610).
// routerRows: base fleet rows (sin plegar). The facet fold lives in the
// GetRouters wrapper so foldFacetedDevices can see the faceted rows too.
func (l *Live) routerRows() []Router {
	l.mu.Lock()
	routers := append([]RouterConfig(nil), l.routers...)
	polled := cloneLastPolled(l.lastPolled)
	l.mu.Unlock()
	out := make([]Router, 0, len(routers))
	for _, cfg := range routers {
		p := polled[cfg.ID]
		if cfg.Disabled {
			out = append(out, l.pausedRouter(cfg))
			continue
		}
		if p == nil {
			l.mu.Lock()
			prev := l.lastGood[cfg.ID]
			fails := l.failCount[cfg.ID]
			l.mu.Unlock()
			if prev != nil && fails < 2 {
				out = append(out, *prev)
			} else {
				out = append(out, l.offlineRouter(cfg))
			}
			continue
		}
		out = append(out, l.buildRouter(p, l.metricsHistory(cfg.ID, "24h")))
	}
	// buildRouter leaves Clients as the DHCP lease count, which is not the
	// number the card means: it counts devices that are offline and misses
	// every device without a lease. The overview has always corrected it;
	// this endpoint did not, so the routers page and the map disagreed --
	// 34 against 45 on the same router.
	countClientsPerRouter(out, l.attributedDevices())
	return out
}

// GetRouters: filas de la flota con el plegado de facets aplicado
// (NETPULSE-ONE-LEGION): una fila de agente declarada facet de un device
// es un panel de su anfitrión, no una tarjeta en la lista.
func (l *Live) GetRouters(context.Context) []Router {
	routers := l.foldFacetedRouters(l.routerRows())
	markSharedSubnets(routers)
	return routers
}

// lanSubnetOf (#2270) devuelve la subred normalizada de la red LAN: prioriza
// la red llamada `lan` y, si no, el device `br-lan`. Vacio si no hay dato o el
// CIDR no parsea.
func lanSubnetOf(nets []probe.UciNetwork) string {
	fallback := ""
	for _, n := range nets {
		if strings.EqualFold(n.Name, "lan") {
			if s := normalizeCIDR(n.Subnet); s != "" {
				return s
			}
		}
		if fallback == "" && strings.EqualFold(n.Device, "br-lan") {
			fallback = normalizeCIDR(n.Subnet)
		}
	}
	return fallback
}

func normalizeCIDR(raw string) string {
	_, ipnet, err := net.ParseCIDR(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return ipnet.String()
}

// markSharedSubnets (#2270) marca las unidades que comparten subred LAN con
// otra de sitio distinto. Dos unidades del mismo sitio no son conflicto, y una
// sin sitio tampoco (no se puede afirmar que sea otro sitio).
func markSharedSubnets(routers []Router) {
	bySubnet := map[string][]int{}
	for i := range routers {
		if s := routers[i].LanSubnet; s != "" {
			bySubnet[s] = append(bySubnet[s], i)
		}
	}
	for _, idxs := range bySubnet {
		if len(idxs) < 2 {
			continue
		}
		for _, i := range idxs {
			for _, j := range idxs {
				if i == j {
					continue
				}
				a, b := routers[i], routers[j]
				if a.Site == "" || b.Site == "" || a.Site == b.Site {
					continue
				}
				label := b.Name
				if b.Site != "" {
					label += " (" + b.Site + ")"
				}
				routers[i].SubnetShared = append(routers[i].SubnetShared, label)
			}
		}
	}
}

// countClientsPerRouter sets each router's client count and band split to
// the online devices attributed to it. Attribution is per router, not per
// subtree: in a mesh each node counts its own stations, and clients of gear
// that is not a NetPulse router (a UniFi AP, say) belong to the router that
// serves them.
func countClientsPerRouter(routers []Router, devices []Device) {
	counts := make(map[string]int, len(routers))
	splits := make(map[string]*demoBandSplit, len(routers))
	for i := range routers {
		splits[routers[i].ID] = &demoBandSplit{}
	}
	for _, d := range devices {
		if !d.Online {
			continue
		}
		if split, ok := splits[d.RouterID]; ok {
			counts[d.RouterID]++
			countBand(split, d.Band)
		}
	}
	for i := range routers {
		routers[i].Clients = counts[routers[i].ID]
		routers[i].BandSplit = splits[routers[i].ID]
	}
}

// liveExtras es el objeto extras del detalle live (index.js:677-700).
type liveExtras struct {
	MAC               string `json:"mac"`
	Firmware          string `json:"firmware"`
	FirmwareUpdated   bool   `json:"firmwareUpdated"`
	FirmwareAvailable string `json:"firmwareAvailable,omitempty"`
	LastReboot        string `json:"lastReboot"`
	Soc               string `json:"soc"`
	Flash             string `json:"flash"`
	RamMb             int    `json:"ramMb"`
	// Timezone (#1500): nombre IANA del equipo; lo aporta el agente desde
	// /etc/localtime (ubus nunca lo dio y ningún sondeo SSH/SNMP tampoco).
	Timezone string `json:"timezone,omitempty"`
	// UsedMb (#1501): RAM en uso en MiB con la misma fórmula del porcentaje
	// (memUsedBytes); el front la pinta directamente en vez de derivarla de
	// pct × total, que acumulaba el error de redondeo.
	UsedMb int `json:"usedMb,omitempty"`
	// AvailMb (#2407): MemAvailable en MiB, la señal de presión real de
	// memoria (ver memHeadroomPct), aparte de UsedMb (RSS-based). El front la
	// pinta como subtítulo en la tarjeta de RAM junto al uso por procesos.
	AvailMb             int           `json:"availMb,omitempty"`
	BandSplit           demoBandSplit `json:"bandSplit"`
	TrafficNow          float64       `json:"trafficNow"`
	GatewayLatencySpark []float64     `json:"gatewayLatencySpark"`
	BackhaulSignal      []float64     `json:"backhaulSignal"`
	Radios              []Radio       `json:"radios"`
	Ports               []EthPort     `json:"ports"`
	EthPorts            []EthPort     `json:"ethPorts"`
}

// GetRouterDetail (index.js:612-715). Id desconocido → (nil, nil).
// nowMillis: epoch en ms con el reloj inyectable. Live puede construirse sin
// reloj en los tests (now == nil), y ahí se usa time.Now.
func (l *Live) nowMillis() int64 {
	if l.now == nil {
		return time.Now().UnixMilli()
	}
	return l.now().UnixMilli()
}

func (l *Live) GetRouterDetail(ctx context.Context, id string) (*RouterDetail, error) {
	l.mu.Lock()
	var cfg *RouterConfig
	for i := range l.routers {
		if l.routers[i].ID == id {
			cfg = &l.routers[i]
			break
		}
	}
	p := l.lastPolled[id]
	gw := l.gatewayCfg
	polledAll := cloneLastPolled(l.lastPolled)
	l.mu.Unlock()
	if cfg == nil {
		return nil, nil
	}
	var router Router
	if p != nil {
		router = l.buildRouter(p, l.metricsHistory(id, "24h"))
	} else {
		router = l.offlineRouter(*cfg)
	}
	l.fillSparklineFromPortsOne(&router)
	// Mapa global MAC → lease + MAC de bridge → nombre de router
	leaseMap := map[macaddr.MAC]DhcpLease{}
	routerByMac := map[macaddr.MAC]string{}
	// Clientes WiFi por MAC → AP que los sirve (#291): si la única MAC de
	// una boca del switch es un cliente WiFi, el equipo ENCHUFADO es el AP,
	// no el cliente. La atribución correcta de la boca es el AP.
	wifiByMac := map[macaddr.MAC]string{}
	for _, polled := range polledAll {
		apName := polled.cfg.Name
		if apName == "" {
			apName = polled.cfg.Host
		}
		for mac := range polled.wireless {
			wifiByMac[mac] = apName
		}
	}
	// Alias manuales (Settings > known_macs): fallback de nombre para MACs
	// sin lease (estáticas, equipos sin DHCP), mismo criterio que la lista
	// de dispositivos (#291: match MAC→nombre también en bocas de switch).
	aliasByMac := map[macaddr.MAC]string{}
	if l.db != nil {
		if rows, err := l.db.Query("SELECT mac, name FROM known_macs"); err == nil {
			for rows.Next() {
				var mac macaddr.MAC
				var name string
				if rows.Scan(&mac, &name) == nil && mac.IsValid() && name != "" {
					aliasByMac[mac] = name
				}
			}
			rows.Close()
		}
	}
	for _, polled := range polledAll {
		for _, le := range polled.leases {
			if le.MAC.IsValid() {
				leaseMap[le.MAC] = le
			}
		}
		if polled.brMac.IsValid() {
			name := polled.cfg.Name
			if name == "" {
				name = polled.cfg.Host
			}
			routerByMac[polled.brMac] = name
		}
	}
	// Boca → MACs aprendidas (vecino inmediato). Indexado por INTERFAZ: el
	// FDB y los vecinos LLDP vienen con el nombre de la interfaz, y el id de
	// la boca no siempre lo es (una boca WAN se llama "wan" aunque su
	// interfaz sea "eth1", o "lan1" cuando el uplink es un PPPoE sobre esa
	// boca). Sin esto, esa boca sale sin el dispositivo que tiene enfrente.
	portMacs := map[string][]macaddr.MAC{}
	if p != nil {
		for mac, portName := range p.fdb {
			portMacs[portName] = append(portMacs[portName], mac)
		}
	}
	ports := []EthPort{}
	if p != nil {
		ports = p.ports
	}
	var depsLldp []LldpNeighbor
	if p != nil {
		depsLldp = p.lldp
	}
	unitByMac := map[macaddr.MAC]string{}
	fdbByUnit := map[string]map[macaddr.MAC]string{}
	for _, pr := range polledAll {
		if pr == nil || !pr.brMac.IsValid() {
			continue
		}
		unitByMac[pr.brMac] = pr.cfg.ID
		fdbByUnit[pr.cfg.ID] = pr.fdb
	}
	var selfBrMac macaddr.MAC
	if p != nil {
		selfBrMac = p.brMac
	}
	deps := portEnrichDeps{
		routerByMac: routerByMac,
		leaseMap:    leaseMap,
		aliasByMac:  aliasByMac,
		wifiByMac:   wifiByMac,
		portMacs:    portMacs,
		lldp:        depsLldp,
		unitByMac:   unitByMac,
		fdbByUnit:   fdbByUnit,
		selfBrMac:   selfBrMac,
	}
	enriched := make([]EthPort, 0, len(ports))
	for _, port := range ports {
		if !port.Up {
			enriched = append(enriched, port)
			continue
		}
		e := withLldpPeers(enrichEthPort(port, portNetdev(port), deps), deps.lldp)
		enriched = append(enriched, e)
	}
	// Per-port health score (issue #299): compute from recent series + flapping.
	l.enrichPortHealth(id, enriched)
	radios := []Radio{}
	if p != nil && p.radios != nil {
		radios = p.radios
	}
	seriesOf := func(rang string) []PerfPoint {
		h := l.metricsHistory(id, rang)
		out := make([]PerfPoint, 0, len(h))
		for _, hp := range h {
			out = append(out, PerfPoint{T: hp.t, CPU: float64(hp.cpu), RAM: float64(hp.ram), Temp: float64(hp.temp)})
		}
		return out
	}
	clients := []Device{}
	built, _ := l.attributeDeviceSet(polledAll, gatewayID(gw), time.Now().UnixMilli())
	detDevices := built.devices
	// #954: first/last seen también en los clientes del detalle del router.
	// #1818: mismo gate de permanencia que el overview.
	detDevices = l.settleTransient(detDevices, time.Now().UnixMilli())
	l.applyDeviceSeen(detDevices)
	for _, d := range detDevices {
		if d.RouterID == id && !d.WanSide {
			clients = append(clients, d)
		}
	}
	// Desglose por banda de los clientes online (issue #645): mismo criterio
	// que la tarjeta de la flota (solo online; "—" no cae en ninguna banda).
	var bandSplit demoBandSplit
	for _, d := range clients {
		if d.Online {
			countBand(&bandSplit, d.Band)
		}
	}
	extras := liveExtras{
		MAC: "—", Firmware: "—", FirmwareUpdated: true, LastReboot: "—",
		Soc: "—", Flash: "—", RamMb: 0,
		BandSplit:           bandSplit,
		GatewayLatencySpark: l.latencySpark24h(id),
		BackhaulSignal:      []float64{},
		Radios:              radios,
		Ports:               enriched,
		EthPorts:            enriched,
	}
	if p != nil {
		if p.brMac.IsValid() {
			extras.MAC = p.brMac.String()
		}
		if p.board != nil {
			extras.Firmware = p.board.Release.Description
			extras.Soc = p.board.System
			if extras.Soc == "" {
				extras.Soc = "—"
			}
		}
		// Unidad SNMP sin board (gestionado sin agente): el chip lo declara la
		// MIB privada del fabricante, que es la única fuente posible aquí.
		if extras.Soc == "—" && p.snmpSoC != "" {
			extras.Soc = p.snmpSoC
		}
		if p.firmwareAvailable != "" {
			extras.FirmwareAvailable = p.firmwareAvailable
			extras.FirmwareUpdated = false
		}
		if p.flash != "" {
			extras.Flash = p.flash
		}
		if p.uptimeSec > 0 {
			rb := time.Now().Add(-time.Duration(p.uptimeSec) * time.Second)
			extras.LastReboot = fmt.Sprintf("%02d/%02d/%d, %02d:%02d", rb.Day(), int(rb.Month()), rb.Year(), rb.Hour(), rb.Minute())
		}
		if p.sysInfo != nil && p.sysInfo.Memory.Total > 0 {
			// MiB, no MB SI: un módulo de 2 GiB debe leerse "2048 MB" en el
			// panel, que es como el usuario lee el tamaño del chip (#1501;
			// antes /1e6 daba 2097).
			extras.RamMb = int(math.Round(p.sysInfo.Memory.Total / (1024 * 1024)))
			m := p.sysInfo.Memory
			extras.UsedMb = int(math.Round(memUsedBytes(m.Total, m.Free, m.Buffered, m.Cached, m.Available, m.Used) / (1024 * 1024)))
			if m.Available > 0 {
				extras.AvailMb = int(math.Round(m.Available / (1024 * 1024)))
			}
		}
		if p.sysInfo != nil && p.sysInfo.Timezone != "" {
			extras.Timezone = p.sysInfo.Timezone
		}
		if p.net != nil {
			extras.TrafficNow = mbps(p.net.RxBps)
		}
	}
	var vlans []VlanPort
	if p != nil && len(p.vlans) > 0 {
		vlans = vlanPortsWithNames(p.vlans, p.luci)
	}
	var networks []NetworkInfo
	if p != nil && len(p.networks) > 0 {
		networks = attributeNetworkClients(networkInfos(p.networks, p.ports), clients, p.wifiNet)
	}
	var multiWan *MultiWanInfo
	if p != nil {
		multiWan = p.multiWan
	}
	var openPorts *OpenPortsInfo
	if p != nil {
		openPorts = p.openPorts
	}
	var workloads *WorkloadsInfo
	if p != nil {
		// #2236: un censo de un pusher que dejó de empujar no se queda
		// pintado para siempre.
		workloads = freshWorkloads(p.workloads, p.polledAt, l.nowMillis())
	}
	detail := &RouterDetail{
		Router: router, Ports: enriched, Radios: radios, Backhaul: nil,
		Series:  PerfSeries{H1: seriesOf("1h"), H24: seriesOf("24h"), D7: seriesOf("7d")},
		Clients: clients, Extras: extras, Vlans: vlans, Networks: networks, MultiWan: multiWan, OpenPorts: openPorts,
		Discovery: buildDiscoveryIfaces(p),
		Workloads: workloads,
	}
	if p != nil && len(p.modems) > 0 {
		detail.Modems, detail.ModemsAt = p.modems, p.modemsAt
	}
	// #2314: CVEs que aplican al kernel de la unidad (lista vacía/ausente
	// cuando no hay ninguna o el kernel se desconoce).
	detail.SecurityAdvisories = security.AdvisoriesForKernel(router.Kernel)
	// #930: contadores de salud SNMP del router (solo si se sondea por SNMP).
	if cfg.SnmpEnabled {
		l.mu.Lock()
		if st := l.snmpPollStats[id]; st != nil {
			detail.SnmpOk = st.Ok
			detail.SnmpFail = st.Fail
			detail.SnmpConsecFail = st.ConsecFail
			detail.LastSnmpErr = st.LastErr
		}
		l.mu.Unlock()
	}
	if gw != nil && id == gw.ID {
		detail.Adguard = l.pollAdGuard(ctx)
		detail.Wireguard = l.pollWireGuard(clients)
	} else {
		// Backhaul real del AP: boca que enlaza con otro router + latencia
		// (la elección de boca vive en backhaul.go).
		uplink := pickBackhaulUplink(enriched)
		speed := "—"
		if uplink != nil && uplink.Speed != "" {
			speed = uplink.Speed
		}
		latency := 0.0
		if p != nil && p.latencyMs != nil {
			latency = *p.latencyMs
		}
		detail.Backhaul = demoBackhaul{
			Kind: "cable", Headline: "Cable · " + speed + " · full duplex", LatencyMs: latency,
		}
	}
	return detail, nil
}

// GetDevices: buildDevices sobre el último sondeo (+ inferencia FDB de
// topología: Port/AttachTo, como en buildOverview).
func (l *Live) GetDevices(context.Context) []Device {
	// Facet fold (NETPULSE-ONE-LEGION): parent devices carry the facet
	// pointer so the fleet list and the detail drawer see the same truth.
	return l.foldFacetedDevices(l.attributedDevices())
}

// latencySpark24h: serie 24h de latencia de la unidad en buckets horarios
// (AVG de latency_ms en la tabla metrics, solo muestras con sonda). #1148:
// alimenta el spark real del detalle; vacía si no hay historial (sin sonda
// o unidad recién añadida) para que el front pinte "sin datos" y no ceros.
func (l *Live) latencySpark24h(routerID string) []float64 {
	if l.db == nil || routerID == "" {
		return []float64{}
	}
	rows, err := l.db.Query(
		`SELECT (ts / 3600000) AS bucket, AVG(latency_ms) AS lat
		 FROM metrics WHERE router_id = ? AND ts >= ? AND latency_ms IS NOT NULL
		 GROUP BY bucket ORDER BY bucket`,
		routerID, l.now().UnixMilli()-86400e3)
	if err != nil {
		return []float64{}
	}
	defer rows.Close()
	out := []float64{}
	for rows.Next() {
		var bucket int64
		var lat float64
		if err := rows.Scan(&bucket, &lat); err != nil {
			continue
		}
		out = append(out, lat)
	}
	return out
}

// attributeDeviceSet atribuye los dispositivos de un sondeo: memo sticky de la
// FDB, deviceBuild completo (devices, excluded y purgeable para purgar
// device_seen y filtrar fantasmas en el mismo pase) y topología inferida. El
// overview, el detalle de router y /api/devices pasan por aquí para atribuir
// igual.
//
//   - #656/#678: la memo sticky se refresca ANTES de buildDevices (su paso 5
//     la usa para atribuir al satélite los dispositivos callados) y sirve
//     también de overlay de inferTopology (puerto/attachTo).
//   - #1485: buildDevices necesita la boca WAN del gateway (ARP del primer
//     salto del enlace); sin ella la ONT bridged sale como cliente cableado.
//   - #2570: con los nodos ya inferidos, el apBssid de cada estación se
//     resuelve al id y nombre de su AP.
//
// gwID lo fija quien llama, con la misma lectura del gateway que usa para el
// resto del tick: un SetRouters entre medias podría cambiar l.gatewayCfg.
func (l *Live) attributeDeviceSet(polled map[string]*routerPolled, gwID string, nowMs int64) (deviceBuild, []DistributionNode) {
	memo := l.updateFdbMemo(polled, nowMs)
	wanPort := ""
	if gp := polled[gwID]; gp != nil {
		wanPort = gp.wanInfo.Port
	}
	built := l.buildDeviceSet(polled, gwID, wanPort)
	var dists []DistributionNode
	built.devices, dists = inferTopology(overlayStickyFdb(polled, memo, nowMs), built.devices)
	resolveApNodes(built.devices, dists)
	return built, dists
}

// attributedDevices builds the device list with everything that decides who
// a device belongs to and whether it is online: inference over the sticky
// FDB overlay, then the Proxmox and UniFi seals. The seals are not optional
// for a count -- the UniFi one is what marks a station on a controller AP as
// online, and without it a router's clients come out short.
func (l *Live) attributedDevices() []Device {
	l.mu.Lock()
	polled := cloneLastPolled(l.lastPolled)
	gw := l.gatewayCfg
	l.mu.Unlock()
	// #656/#678: misma atribución que el overview, ANTES del sellado PVE (que
	// sobreescribe attachTo con ground truth del cluster).
	built, _ := l.attributeDeviceSet(polled, gatewayID(gw), time.Now().UnixMilli())
	devices := built.devices
	// #1292: lápidas fuera de la lista del detalle (la fuente viva puede
	// seguir emitiendo la MAC borrada).
	devices = l.filterTombstoned(devices)
	// #561: sellado de infraestructura con el inventario PVE (si configurado).
	// El detalle no consume distnodes, pero el sellado de devices sí corre.
	l.sealProxmoxInfra(devices, nil)
	// #954 + #1095: first/last seen persistente (device_seen) en el payload
	// final. La escritura vivía SOLO en buildOverview: si por lo que fuera
	// esa lista no contenía un cliente (p. ej. flota agent-only), el visto
	// nunca se persistía y aquí se mostraba "—" para siempre. Escribir también
	// desde la lista que la UI realmente consume hace el write-through
	// inevitable; el upsert es idempotente y barato.
	// #1818: mismo gate de permanencia antes de persistir.
	devices = l.settleTransient(devices, time.Now().UnixMilli())
	// #2183: misma purga única que buildOverview para no-clientes confirmados.
	l.purgeSeenMACs(built.purgeable)
	l.noteDevicesSeen(devices, time.Now().UnixMilli())
	l.applyDeviceSeen(devices)
	// #1145: retención indefinida - clientes del registro que ya no se ven
	// en ninguna fuente viva salen como offline con su último nombre y seen,
	// omitiendo las MACs que buildDeviceSet excluyó como no-clientes.
	devices = append(devices, l.ghostDevices(devices, built.excluded)...)
	return devices
}

// RouterServingDHCP devuelve el id del router cuyo último sondeo reportó la
// MAC en su tabla de leases DHCP (issue #537). Ese router es el que sirve
// DHCP al dispositivo (no necesariamente el gateway global: una LAN separada
// tras un router/AP con su propio dnsmasq, p. ej. rt-lab en 192.168.2.x, es
// quien concede el lease). Vacío si ningún router la reportó (IP estática o
// sin lease en el último snapshot).
func (l *Live) RouterServingDHCP(mac macaddr.MAC) string {
	if !mac.IsValid() {
		return ""
	}
	l.mu.Lock()
	polled := cloneLastPolled(l.lastPolled)
	l.mu.Unlock()
	for id, p := range polled {
		if p == nil || p.cfg.AgentOnly {
			continue // agent-only no tiene vía SSH para escribir la reserva
		}
		for _, le := range p.leases {
			if le.MAC == mac {
				return id
			}
		}
	}
	return ""
}

// GetAlerts: copia de las alertas en memoria.
func (l *Live) GetAlerts(context.Context) []AlertEvent {
	return l.engine.List()
}

// AlertsEngine: motor de alertas del adapter (SPEC-ALERTAS §3).
func (l *Live) AlertsEngine() *alerts.Engine { return l.engine }

// GetMetricsRows: filas para el poller (index.js:725-739).
func (l *Live) GetMetricsRows(context.Context) []MetricsRow {
	l.mu.Lock()
	polled := l.lastPolled
	rows := []MetricsRow{}
	for id, p := range polled {
		// issue #414 (generalizado en #2444): una unidad cacheada repite el
		// MISMO snapshot entre sondeos reales; no se vuelve a persistir la
		// misma fila. Era solo para SNMP y la condición no puede serlo: con
		// cadencia propia, un equipo sondeado cada 30 min sobre un tick de
		// 30 s escribiría 60 filas idénticas y le enseñaría al baseline que su
		// valor repetido es la norma. El criterio es el de observeBaselines,
		// una función más abajo: no inventar un dato que nadie midió.
		//
		// Para una unidad que SÍ se sondea cada tick esto no cambia nada: su
		// polledAt es nuevo cada vez y la condición nunca se cumple. Lo mismo
		// vale para los agentes, cuyo polledAt se refija al convertir el
		// payload (polledFromAgent), no al recibirlo.
		if p.polledAt != 0 && p.polledAt <= l.lastMetricsTick[id] {
			continue
		}
		row := MetricsRow{
			RouterID:  id,
			CPU:       vitalFloat(p.hasCpu, p.cpu),
			RAM:       vitalFloat(p.hasRam, p.ram),
			Temp:      vitalFloat(p.hasTemp, p.temp),
			LatencyMs: p.latencyMs,
		}
		// #441/#1568: sin lecturas no se persisten ceros falsos, pero una
		// fuente SNMP/external con CPU, memoria o temperatura confirmada sí
		// las conserva.
		if p.cfg.SnmpEnabled || p.agentKind == "external" {
			v := resolvePartialVitals(p)
			row.CPU, row.RAM, row.Temp = nil, nil, nil
			if v.cpu != nil {
				row.CPU = fptr(float64(*v.cpu))
			}
			if v.ram != nil {
				row.RAM = fptr(float64(*v.ram))
			}
			if v.temp != nil {
				row.Temp = fptr(float64(*v.temp))
			}
		}
		if p.net != nil {
			row.RxBps = p.net.RxBps
			row.TxBps = p.net.TxBps
		}
		rows = append(rows, row)
		// #2444: se anota para TODA unidad, no solo las SNMP. La entrada se
		// limpia con el resto de mapas cuando la unidad desaparece del
		// registro (mismo bloque que lastPolled).
		l.lastMetricsTick[id] = p.polledAt
	}
	l.mu.Unlock()
	return rows
}

// GetAdguardClients: los clientes de AdGuard Home (nil si no configurado).
func (l *Live) GetAdguardClients(ctx context.Context) ([]AdguardClient, error) {
	std, gl := l.getAdguardClient()
	if gl != nil {
		return gl.QueryClients(ctx)
	}
	if std != nil {
		return std.QueryClients(ctx)
	}
	return nil, nil
}

// usteerAPRaw es la forma cruda de una entrada de `ubus call usteer
// local_info` / `remote_info` (por iface o ip#iface).
type usteerAPRaw struct {
	BSSID  string `json:"bssid"`
	SSID   string `json:"ssid"`
	Freq   int    `json:"freq"`
	NAssoc int    `json:"n_assoc"`
	Load   int    `json:"load"`
}

// usteerClientRaw es la forma cruda de una entrada de `ubus call usteer
// connected_clients` (por MAC).
type usteerClientRaw struct {
	Signal int `json:"signal"`
}

// GetUsteer: red usteer (roaming/steering). nil si ningún router responde.
//
// A diferencia de DAWN (que distribuía el hearing map en get_network), usteer
// expone `local_info` por router (los APs propios) y `connected_clients` por
// iface. Se sondea cada router con SSH (local_info + connected_clients) y se
// agregan sus APs locales; el mesh marca por router si usteer está activo y
// cuántos APs ve. Los clientes se asocian a cada AP por nombre de iface.
func (l *Live) GetUsteer(context.Context) (*Usteer, error) {
	l.mu.Lock()
	routers := append([]RouterConfig(nil), l.routers...)
	reg := l.agents
	macs := make(map[string]macaddr.MAC, len(l.routerMacs))
	for k, v := range l.routerMacs {
		macs[k] = v
	}
	l.mu.Unlock()

	aps := []UsteerAP{}
	mesh := []UsteerMesh{}
	for _, cfg := range routers {
		name := cfg.Name
		if name == "" {
			name = cfg.ID
		}
		if cfg.SnmpEnabled {
			mesh = append(mesh, UsteerMesh{RouterID: cfg.ID, Name: name, Usteer: false, ApsSeen: 0})
			continue
		}
		if cfg.AgentOnly {
			// #1431: en flotas agent-only no hay sondeo SSH; la vista se
			// alimenta del payload que el agente empuja (usteer + wireless).
			apsR, seen := []UsteerAP{}, 0
			if reg != nil {
				if _, p, fresh := reg.MatchRouter(cfg, macs); fresh && p != nil {
					apsR, seen = usteerAPsFromPayload(name, p)
				}
			}
			mesh = append(mesh, UsteerMesh{RouterID: cfg.ID, Name: name, Usteer: seen > 0, ApsSeen: seen})
			aps = append(aps, apsR...)
			continue
		}
		localOut, err := l.pool.Run(cfg.SSHAddr(), "ubus call usteer local_info", 0)
		if err != nil {
			mesh = append(mesh, UsteerMesh{RouterID: cfg.ID, Name: name, Usteer: false, ApsSeen: 0})
			continue
		}
		var local map[string]usteerAPRaw
		if json.Unmarshal([]byte(localOut), &local) != nil {
			mesh = append(mesh, UsteerMesh{RouterID: cfg.ID, Name: name, Usteer: false, ApsSeen: 0})
			continue
		}
		clientsOut, _ := l.pool.Run(cfg.SSHAddr(), "ubus call usteer connected_clients", 0)
		clientsByIface := map[string]map[string]usteerClientRaw{}
		_ = json.Unmarshal([]byte(clientsOut), &clientsByIface)

		seen := 0
		for iface, raw := range local {
			if raw.SSID == "" || raw.BSSID == "" {
				continue
			}
			aps = append(aps, buildUsteerAPWithClients(iface, raw, clientsByIface[iface], name, true))
			seen++
		}
		mesh = append(mesh, UsteerMesh{RouterID: cfg.ID, Name: name, Usteer: true, ApsSeen: seen})
	}
	if len(aps) == 0 {
		return nil, nil
	}
	return &Usteer{APs: aps, Mesh: mesh}, nil
}

// sshRunner es el subconjunto de *SSHPool que usan las funciones live que
// ejecutan comandos remotos. Permite inyectar runners falsos en tests.
type sshRunner interface {
	Run(host, cmd string, timeout time.Duration) (string, error)
}

// KickUsteerClient busca la MAC en los connected_clients de cada router y la
// expulsa del AP hostapd donde esté conectada. El motivo 5 (DISASSOC_DUE_TO_BSS_TRANSITION_PROHIBITED)
// con deauth=true fuerza al cliente a reasociarse; ban_time corto (120 ms) evita
// que vuelva inmediatamente al mismo AP sin impedir la reconexión normal.
//
// Si el cliente aparece en varios routers (transición de roaming) o un
// del_client falla por un estado transitorio del AP, intenta expulsarlo de
// cada uno hasta que un intento tenga éxito. Solo devuelve error cuando el
// cliente no está en ningún router o cuando todos los intentos fallan.
func (l *Live) KickUsteerClient(ctx context.Context, mac macaddr.MAC) error {
	if !mac.IsValid() {
		return fmt.Errorf("invalid MAC")
	}
	l.mu.Lock()
	routers := append([]RouterConfig(nil), l.routers...)
	l.mu.Unlock()

	return kickUsteerClient(mac, routers, l.pool)
}

func kickUsteerClient(target macaddr.MAC, routers []RouterConfig, runner sshRunner) error {
	if !target.IsValid() {
		return fmt.Errorf("invalid MAC")
	}
	var failures []string

	for _, cfg := range routers {
		if cfg.AgentOnly {
			continue
		}
		out, err := runner.Run(cfg.SSHAddr(), "ubus call usteer connected_clients", 0)
		if err != nil {
			continue
		}
		var clients map[string]map[string]usteerClientRaw
		if err := json.Unmarshal([]byte(out), &clients); err != nil {
			continue
		}
		for iface, macs := range clients {
			var found bool
			for raw := range macs {
				if m, ok := macaddr.ParseOrWarn(macWarn, "usteer.kick_client", raw); ok && m == target {
					found = true
					break
				}
			}
			if !found {
				continue
			}
			cmd := fmt.Sprintf("ubus call %s del_client '{\"addr\":\"%s\",\"reason\":5,\"deauth\":true,\"ban_time\":120000}'", iface, target)
			if _, err := runner.Run(cfg.SSHAddr(), cmd, 0); err != nil {
				name := cfg.Name
				if name == "" {
					name = cfg.Host
				}
				failures = append(failures, name)
				continue
			}
			return nil
		}
	}

	if len(failures) > 0 {
		return fmt.Errorf("could not disconnect from %s", strings.Join(failures, "; "))
	}
	return fmt.Errorf("client not found")
}

// buildUsteerAP construye un UsteerAP desde una entrada cruda de local_info.
// Band se deriva de freq (>= 5000 MHz → 5 GHz). Función pura para testear.
func buildUsteerAP(iface string, raw usteerAPRaw, hostname string, local bool) UsteerAP {
	band := "2.4 GHz"
	if raw.Freq >= 5000 {
		band = "5 GHz"
	}
	bssid, _ := macaddr.ParseOrWarn(macWarn, "usteer.ap_bssid", raw.BSSID)
	return UsteerAP{
		SSID:           raw.SSID,
		BSSID:          bssid,
		Hostname:       hostname,
		Band:           band,
		Freq:           raw.Freq,
		UtilizationPct: raw.Load,
		ClientCount:    raw.NAssoc,
		Clients:        []UsteerClient{},
		Local:          local,
		Iface:          iface,
	}
}

// buildUsteerAPWithClients enriquece un AP con los clientes de
// connected_clients para ese mismo iface. Los clientes se ordenan por MAC
// para respuestas deterministas.
func buildUsteerAPWithClients(iface string, raw usteerAPRaw, clients map[string]usteerClientRaw, hostname string, local bool) UsteerAP {
	ap := buildUsteerAP(iface, raw, hostname, local)
	for mac, c := range clients {
		if c.Signal >= 0 {
			continue // señal 0/positiva = sin datos
		}
		parsed, ok := macaddr.ParseOrWarn(macWarn, "usteer.client_mac", mac)
		if !ok {
			continue
		}
		ap.Clients = append(ap.Clients, UsteerClient{
			MAC:    parsed,
			Signal: c.Signal,
		})
	}
	sort.Slice(ap.Clients, func(i, j int) bool { return ap.Clients[i].MAC.Compare(ap.Clients[j].MAC) < 0 })
	return ap
}

// ---------------------------------------------------------------------------
// 802.11r (Fast BSS Transition) — Fase 14.3
// ---------------------------------------------------------------------------

// parseUciWireless parsea la salida de `uci show wireless` (líneas
// `wireless.SECTION.FIELD='VALUE'` y `wireless.SECTION=TYPE`) y devuelve los
// wifi-iface con sus campos relevantes para 802.11r. Ignora wifi-device y
// cualquier otra sección que no sea wifi-iface (pero usa wifi-device para
// mapear device → {channel, band}). Función pura — fácil de testear.
//
// Formato uci: las comillas simples envuelven los valores; los campos lista
// (como rrm_nr_list) se emiten como varias líneas con el mismo nombre — aquí
// nos quedamos con el último valor escalar (no nos interesan las listas).
func parseUciWireless(out string) []Dot11rIface {
	type sec struct {
		typ    string
		fields map[string]string
	}
	sections := map[string]*sec{}
	order := []string{}

	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if !strings.HasPrefix(line, "wireless.") {
			continue
		}
		rest := line[len("wireless."):]
		// Caso 1: wireless.SECTION=TYPE (declaración de sección, sin punto en SECTION).
		if eq := strings.IndexByte(rest, '='); eq > 0 {
			head := rest[:eq]
			if !strings.Contains(head, ".") {
				if _, ok := sections[head]; !ok {
					sections[head] = &sec{fields: map[string]string{}}
					order = append(order, head)
				}
				sections[head].typ = unquoteUci(rest[eq+1:])
				continue
			}
		}
		// Caso 2: wireless.SECTION.FIELD='VALUE'
		parts := strings.SplitN(rest, ".", 2)
		if len(parts) != 2 {
			continue
		}
		section, field := parts[0], parts[1]
		if _, ok := sections[section]; !ok {
			sections[section] = &sec{fields: map[string]string{}}
			order = append(order, section)
		}
		if eq := strings.IndexByte(field, '='); eq > 0 {
			fname := field[:eq]
			fval := field[eq+1:]
			sections[section].fields[fname] = unquoteUci(fval)
		}
	}

	// device → {channel, band} desde las secciones wifi-device.
	type devInfo struct {
		channel int
		band    string
	}
	devMap := map[string]devInfo{}
	for _, name := range order {
		s := sections[name]
		if s.typ != "wifi-device" {
			continue
		}
		ch, _ := strconv.Atoi(s.fields["channel"])
		band := ""
		switch s.fields["band"] {
		case "2g":
			band = "2.4 GHz"
		case "5g":
			band = "5 GHz"
		case "6g":
			band = "6 GHz"
		case "60g":
			band = "60 GHz"
		}
		devMap[name] = devInfo{channel: ch, band: band}
	}

	ifaces := []Dot11rIface{}
	for _, name := range order {
		s := sections[name]
		if s.typ != "wifi-iface" {
			continue
		}
		f := s.fields
		dev := f["device"]
		di := devMap[dev]
		mac, _ := macaddr.ParseOrWarn(macWarn, "dot11r.iface_mac", f["macaddr"])
		ifaces = append(ifaces, Dot11rIface{
			Section:            name,
			Device:             dev,
			Ifname:             f["ifname"],
			SSID:               f["ssid"],
			MAC:                mac,
			Channel:            di.channel,
			Band:               di.band,
			Network:            f["network"],
			Disabled:           f["disabled"] == "1",
			Encryption:         f["encryption"],
			Dot11REnabled:      f["ieee80211r"] == "1",
			MobilityDomain:     f["mobility_domain"],
			FTOverDS:           f["ft_over_ds"] == "1",
			FTPSKGenerateLocal: f["ft_psk_generate_local"] == "1",
			PMKR1Push:          f["pmk_r1_push"] == "1",
			NASID:              f["nasid"],
			Dot11KEnabled:      f["ieee80211k"] == "1",
			Dot11VEnabled:      f["ieee80211v"] == "1",
			BSSTransition:      f["bss_transition"] == "1",
			MFP:                f["ieee80211w"] == "1",
		})
	}
	return ifaces
}

// dot11rSkip (#541): una iface no debe contar para usteer si pertenece a una
// red invitada/aislada (guest/iot/wan) o está deshabilitada. La red principal
// de roaming es "lan" (o la red no aislada). Si no puede determinarse, se deja
// pasar (mejor mostrar de más que ocultar la principal por un nombre raro).
func dot11rSkip(ifc Dot11rIface) bool {
	if ifc.Disabled {
		return true
	}
	switch ifc.Network {
	case "guest", "iot", "wan":
		return true
	}
	return false
}

// unquoteUci quita las comillas simples que uci envuelve a los valores y
// desescapa \' → '. `uci show` SIEMPRE envuelve en comillas simples.
func unquoteUci(s string) string {
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], `\'`, `'`)
	}
	return s
}

type dot11rIfaceRef struct {
	routerID string
	iface    Dot11rIface
}

// GetDot11r: estado 802.11r (Fast BSS Transition) por router y SSID. Recorre
// los routers (saltando agent-only, que son switches sin wifi) y hace SSH
// `uci show wireless` a cada uno. Devuelve (nil, nil) si ningún router con
// wifi tiene 802.11r habilitado -> el handler responde 503.
func (l *Live) GetDot11r(ctx context.Context) (*Dot11rOverview, error) {
	l.mu.Lock()
	routers := append([]RouterConfig(nil), l.routers...)
	reg := l.agents
	macs := make(map[string]macaddr.MAC, len(l.routerMacs))
	for k, v := range l.routerMacs {
		macs[k] = v
	}
	l.mu.Unlock()

	out := Dot11rOverview{Routers: []Dot11rRouter{}, SSIDs: []Dot11rSSID{}}
	ssidIfaces := map[string][]dot11rIfaceRef{}

	for _, cfg := range routers {
		name := cfg.Name
		if name == "" {
			name = cfg.ID
		}
		r := Dot11rRouter{RouterID: cfg.ID, Name: name, Ifaces: []Dot11rIface{}}
		// #1450: en flotas agent-only no hay llave SSH. La config sale del
		// último payload del agente (uciWirelessRaw), parseado con la MISMA
		// parseUciWireless del camino SSH. Solo payload fresco (mismo
		// criterio que la vista usteer, #1431): un router que dejó de
		// empujar no debe seguir pintando su config como actual.
		// SNMP (sin SSH en absoluto, #1026) y agentes antiguos sin el campo
		// se listan con Available=false, como antes.
		var ifaces []Dot11rIface
		switch {
		case cfg.AgentOnly:
			if reg != nil {
				if _, p, fresh := reg.MatchRouter(cfg, macs); fresh && p != nil {
					ifaces = dot11rIfacesFromPayload(p)
				}
			}
			if len(ifaces) == 0 {
				out.Routers = append(out.Routers, r)
				continue
			}
		case cfg.SnmpEnabled:
			out.Routers = append(out.Routers, r)
			continue
		default:
			uciOut, err := l.pool.Run(cfg.SSHAddr(), "uci show wireless", 0)
			if err != nil {
				out.Routers = append(out.Routers, r)
				continue
			}
			ifaces = parseUciWireless(uciOut)
		}
		r.Available = true
		r.Ifaces = ifaces
		out.Routers = append(out.Routers, r)
		for _, ifc := range ifaces {
			if ifc.SSID == "" || dot11rSkip(ifc) {
				continue
			}
			ssidIfaces[ifc.SSID] = append(ssidIfaces[ifc.SSID], dot11rIfaceRef{routerID: cfg.ID, iface: ifc})
		}
	}

	// Agregar por SSID.
	ssids := make([]Dot11rSSID, 0, len(ssidIfaces))
	for ssid, refs := range ssidIfaces {
		enabled := 0
		mobilityDomain := ""
		ftOverDS := false
		ftPSK := false
		routerSet := map[string]bool{}
		for _, ref := range refs {
			if ref.iface.Dot11REnabled {
				enabled++
				if mobilityDomain == "" {
					mobilityDomain = ref.iface.MobilityDomain
					ftOverDS = ref.iface.FTOverDS
					ftPSK = ref.iface.FTPSKGenerateLocal
				}
			}
			routerSet[ref.routerID] = true
		}
		routerIDs := make([]string, 0, len(routerSet))
		for id := range routerSet {
			routerIDs = append(routerIDs, id)
		}
		sort.Strings(routerIDs)
		ssids = append(ssids, Dot11rSSID{
			SSID:               ssid,
			EnabledEverywhere:  enabled > 0 && enabled == len(refs),
			EnabledCount:       enabled,
			TotalCount:         len(refs),
			MobilityDomain:     mobilityDomain,
			FTOverDS:           ftOverDS,
			FTPSKGenerateLocal: ftPSK,
			IfaceCount:         len(refs),
			RouterIDs:          routerIDs,
		})
	}
	sort.Slice(ssids, func(i, j int) bool { return ssids[i].SSID < ssids[j].SSID })
	out.SSIDs = ssids

	for _, s := range ssids {
		if s.EnabledCount > 0 {
			out.Available = true
			break
		}
	}
	// #1450: si la configuración wifi SÍ se pudo leer pero ningún SSID tiene
	// 802.11r, la vista está disponible (el panel pinta el estado "inactivo"
	// en vez de un error de lectura). Antes este caso devolvía (nil, nil) y el
	// handler respondía 503, que la UI mostraba como "no se pudo leer".
	if !out.Available {
		for _, r := range out.Routers {
			if r.Available {
				out.Available = true
				break
			}
		}
	}
	if !out.Available {
		return nil, nil
	}
	out.Anomalies = buildRoamingAnomalies(ssidIfaces)
	return &out, nil
}

// buildRoamingAnomalies detecta problemas de configuración de roaming a partir
// de las interfaces wifi-iface agrupadas por SSID (#428).
func buildRoamingAnomalies(ssidIfaces map[string][]dot11rIfaceRef) []RoamingAnomaly {
	var anomalies []RoamingAnomaly
	for ssid, refs := range ssidIfaces {
		// Solo consideramos interfaces con 802.11r habilitado para las
		// comprobaciones de consistencia.
		enabled := make([]dot11rIfaceRef, 0, len(refs))
		for _, ref := range refs {
			if ref.iface.Dot11REnabled {
				enabled = append(enabled, ref)
			}
		}
		if len(enabled) == 0 {
			continue
		}

		// 802.11r parcial: algunas interfaces del SSID lo tienen y otras no.
		if len(enabled) < len(refs) {
			anomalies = append(anomalies, RoamingAnomaly{
				Kind:    "partial_11r",
				SSID:    ssid,
				Message: fmt.Sprintf("802.11r habilitado solo en %d de %d interfaces del SSID %q", len(enabled), len(refs), ssid),
			})
		}

		// Mobility domain inconsistente.
		md := ""
		mdOk := true
		for _, ref := range enabled {
			if md == "" {
				md = ref.iface.MobilityDomain
			} else if ref.iface.MobilityDomain != "" && ref.iface.MobilityDomain != md {
				mdOk = false
				break
			}
		}
		if !mdOk {
			anomalies = append(anomalies, RoamingAnomaly{
				Kind:    "mobility_domain_mismatch",
				SSID:    ssid,
				Message: fmt.Sprintf("Mobility domain distinto entre routers para el SSID %q", ssid),
			})
		}

		// FT mode inconsistente.
		ftOverDS := enabled[0].iface.FTOverDS
		ftMixed := false
		for _, ref := range enabled[1:] {
			if ref.iface.FTOverDS != ftOverDS {
				ftMixed = true
				break
			}
		}
		if ftMixed {
			anomalies = append(anomalies, RoamingAnomaly{
				Kind:    "ft_mode_mismatch",
				SSID:    ssid,
				Message: fmt.Sprintf("Modo FT mixto (over-the-DS / over-the-air) para el SSID %q", ssid),
			})
		}
	}
	return anomalies
}

// ---------------------------------------------------------------------------
// WiFi Survey (canal utilization) — Fase 14.4
// ---------------------------------------------------------------------------

// freqToChannel mapea frecuencia MHz → número de canal IEEE 802.11.
// 2.4 GHz: 2412-2472 → 1-13; 2484 → 14. 5 GHz: 5000+5*N → N (5180=36, ...).
// 60 GHz: 56160+2160*N → N+1.
func freqToChannel(freq int) int {
	switch {
	case freq >= 2412 && freq <= 2472:
		return (freq-2412)/5 + 1
	case freq == 2484:
		return 14
	case freq >= 5160 && freq <= 5885:
		// Canales UNII: 5160=ch32 ... 5885=ch177. Fórmula general (freq-5000)/5.
		return (freq - 5000) / 5
	case freq >= 5940 && freq <= 7115:
		// 6 GHz (Wi-Fi 6E): 5950=ch1 ... 7115=ch233. Mismo (freq-5000)/5, con offset.
		return (freq-5950)/5 + 1
	case freq == 56160:
		return 1
	case freq >= 56160:
		return (freq-56160)/2160 + 1
	}
	return 0
}

// freqToBand devuelve "2.4 GHz"|"5 GHz"|"6 GHz"|"60 GHz"|"" según la frecuencia.
func freqToBand(freq int) string {
	switch {
	case freq >= 2412 && freq <= 2484:
		return "2.4 GHz"
	case freq >= 5160 && freq <= 5885:
		return "5 GHz"
	case freq >= 5945 && freq <= 7115:
		return "6 GHz"
	case freq >= 56160:
		return "60 GHz"
	}
	return ""
}

// parseIwSurvey parsea la salida de `iw dev wlanX survey dump` y devuelve
// un map device → lista de SurveyChannel (uno por frecuencia). Función pura
// para testear con fixtures reales sin SSH.
//
// Formato (ejemplo Flint2):
//
//	Survey data from wlan0
//		frequency:			2412 MHz [in use]
//		noise:				-90 dBm
//		channel active time:		3632796925 ms
//		channel busy time:		878259766 ms
//		channel receive time:		440957725 ms
//		channel transmit time:		340995043 ms
//	Survey data from wlan0
//		frequency:			2417 MHz
//		noise:				-92 dBm
//		channel active time:		72 ms
//		channel busy time:		20 ms
//		...
//
// Cada bloque empieza con "Survey data from <dev>". Los valores están
// tabulados y separados por ":". El "[in use]" marca el canal operativo.
// ParseIwSurvey parsea la salida de `iw dev wlanX survey dump` (#1214):
// exportada para que el httpapi pueda parsear el survey crudo que empuja el
// agente en unidades agent-only.
func ParseIwSurvey(out string) map[string][]SurveyChannel {
	type rawChannel struct {
		freq     int
		inUse    bool
		noise    int
		activeMs float64
		busyMs   float64
		rxMs     float64
		txMs     float64
	}
	result := map[string][]SurveyChannel{}
	var currentDev string
	var current *rawChannel

	flush := func() {
		if currentDev == "" || current == nil {
			return
		}
		ch := SurveyChannel{
			Freq:     current.freq,
			Channel:  freqToChannel(current.freq),
			InUse:    current.inUse,
			NoiseDbm: current.noise,
		}
		if current.activeMs > 0 {
			ch.BusyPct = current.busyMs / current.activeMs * 100
			ch.RxPct = current.rxMs / current.activeMs * 100
			ch.TxPct = current.txMs / current.activeMs * 100
		}
		result[currentDev] = append(result[currentDev], ch)
		current = nil
	}

	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(trimmed, "Survey data from ") {
			flush()
			currentDev = strings.TrimPrefix(trimmed, "Survey data from ")
			continue
		}
		if currentDev == "" {
			continue
		}
		parts := strings.SplitN(trimmed, ":", 2)
		if len(parts) != 2 {
			continue
		}
		// Solo inicializamos el canal si la línea tiene un campo válido.
		// Evita crear un canal vacío al final de cada bloque (línea "" final).
		if current == nil {
			current = &rawChannel{}
		}
		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])

		switch key {
		case "frequency":
			fmt.Sscanf(val, "%d MHz", &current.freq)
			if strings.Contains(val, "[in use]") {
				current.inUse = true
			}
		case "noise":
			fmt.Sscanf(val, "%d dBm", &current.noise)
		case "channel active time":
			fmt.Sscanf(val, "%f ms", &current.activeMs)
		case "channel busy time":
			fmt.Sscanf(val, "%f ms", &current.busyMs)
		case "channel receive time":
			fmt.Sscanf(val, "%f ms", &current.rxMs)
		case "channel transmit time":
			fmt.Sscanf(val, "%f ms", &current.txMs)
		}
	}
	flush()
	return result
}

// surveyEntry: survey crudo del agente con su marca de tiempo (#1214).
type surveyEntry struct {
	raw string
	at  time.Time
}

const agentSurveyTTL = 15 * time.Minute

// StoreAgentSurvey guarda el texto crudo de `iw survey dump` que empuja un
// agente (#1214): fuente de la lente "Ahora" en unidades agent-only sin SSH.
// El httpapi lo llama en cada push que traiga surveyRaw.
func (l *Live) StoreAgentSurvey(routerID, raw string) {
	if raw == "" {
		return
	}
	l.surveyMu.Lock()
	if l.surveyRaw == nil {
		l.surveyRaw = map[string]surveyEntry{}
	}
	l.surveyRaw[routerID] = surveyEntry{raw: raw, at: time.Now()}
	l.surveyMu.Unlock()
}

// agentSurveyRadios parsea el survey crudo del agente si está fresco
// (agentSurveyTTL); nil si no hay datos o caducaron.
func (l *Live) agentSurveyRadios(routerID string) []SurveyRadio {
	l.surveyMu.Lock()
	e, ok := l.surveyRaw[routerID]
	l.surveyMu.Unlock()
	if !ok || time.Since(e.at) > agentSurveyTTL {
		return nil
	}
	per := ParseIwSurvey(e.raw)
	radios := []SurveyRadio{}
	for dev, channels := range per {
		if len(channels) == 0 {
			continue
		}
		band := ""
		for _, c := range channels {
			if c.InUse {
				band = freqToBand(c.Freq)
				break
			}
		}
		if band == "" {
			band = freqToBand(channels[0].Freq)
		}
		radios = append(radios, SurveyRadio{Device: dev, Band: band, Channels: channels})
	}
	return radios
}

// GetSurvey: utilización por canal wifi (iw survey dump) por router y radio.
// Recorre los routers (saltando agent-only, que no tienen wifi) y hace SSH
// `iw dev` para listar interfaces, luego `iw dev wlanX survey dump` por cada
// una. Devuelve (nil, nil) si ningún router responde → el handler 503.
func (l *Live) GetSurvey(ctx context.Context) (*SurveyOverview, error) {
	l.mu.Lock()
	routers := append([]RouterConfig(nil), l.routers...)
	l.mu.Unlock()

	out := SurveyOverview{Routers: []SurveyRouter{}}
	any := false
	// #1308: el gateway YA NO se excluye. La exclusión venía de #1214, cuando
	// el survey vivía en la pestaña de roaming (los clientes no reanclan al
	// gateway en flotas con APs). Desde #1229 la lente es de CANALES, donde el
	// gateway es un AP más: su agente empuja iw survey dump igual que los
	// demás (#1270) y su espectro importa para el análisis.
	for _, cfg := range routers {
		name := cfg.Name
		if name == "" {
			name = cfg.ID
		}
		r := SurveyRouter{RouterID: cfg.ID, Name: name, Radios: []SurveyRadio{}}
		// Agent-only y SNMP (#1026): unidades sin SSH. Las agent-only pueden
		// traer survey vía push del agente (#1214); SNMP se lista sin radios.
		if cfg.AgentOnly {
			if radios := l.agentSurveyRadios(cfg.ID); len(radios) > 0 {
				r.Available = true
				r.Radios = radios
				any = true
			} else {
				// #1742: el agente solo empuja iw survey dump si el driver lo
				// expone. En Broadcom/dhd no existe y la unidad queda sin datos
				// sin que se pueda distinguir de "no lo intentó".
				r.Reason = SurveyReasonAgentNoSurvey
			}
			out.Routers = append(out.Routers, r)
			continue
		}
		if cfg.SnmpEnabled {
			r.Reason = SurveyReasonSnmpOnly
			out.Routers = append(out.Routers, r)
			continue
		}
		// Lista de interfaces wifi (wlanX).
		devsOut, err := l.pool.Run(cfg.SSHAddr(), "iw dev 2>/dev/null | awk '/Interface/ {print $2}'", 0)
		if err != nil {
			r.Reason = SurveyReasonSSHUnreachable
			out.Routers = append(out.Routers, r)
			continue
		}
		devs := []string{}
		for _, line := range strings.Split(devsOut, "\n") {
			d := strings.TrimSpace(line)
			// iw dev solo lista interfaces wifi, pero el nombre puede ser
			// wlan0/wlan1 (driver estándar) o phy0-ap0/phy1-ap0 (mt76,
			// Xiaomi AX6). Aceptamos cualquier token no vacío que awk haya
			// extraído de la línea "Interface <name>".
			if d != "" {
				devs = append(devs, d)
			}
		}
		if len(devs) == 0 {
			r.Reason = SurveyReasonNoWifi
			out.Routers = append(out.Routers, r)
			continue
		}
		for _, dev := range devs {
			surveyOut, err := l.pool.Run(cfg.SSHAddr(), "iw dev "+dev+" survey dump 2>/dev/null", 0)
			if err != nil {
				continue
			}
			channels := ParseIwSurvey(surveyOut)[dev]
			if len(channels) == 0 {
				continue
			}
			band := ""
			// El canal in use define la banda del radio.
			for _, c := range channels {
				if c.InUse {
					band = freqToBand(c.Freq)
					break
				}
			}
			if band == "" {
				band = freqToBand(channels[0].Freq)
			}
			r.Radios = append(r.Radios, SurveyRadio{Device: dev, Band: band, Channels: channels})
		}
		// #1742: SSH respondió pero ningún radio devolvió canales (iw survey
		// dump vacío). Se dice, en vez de listar la unidad como participante
		// sin datos.
		if len(r.Radios) > 0 {
			r.Available = true
			any = true
		} else {
			r.Reason = SurveyReasonNoSurveyData
		}
		out.Routers = append(out.Routers, r)
	}
	// #1742: se devuelve SIEMPRE la lista, con el motivo de cada unidad que no
	// aporta. El handler ya no responde 503: la UI explica el caso concreto.
	out.Available = any
	return &out, nil
}

// allWifiOfOneAP: ¿todas las MACs de la boca son clientes WiFi del mismo AP?
func allWifiOfOneAP(macs []macaddr.MAC, wifiByMac map[macaddr.MAC]string) bool {
	if len(macs) == 0 {
		return false
	}
	ap := wifiByMac[macs[0]]
	if ap == "" {
		return false
	}
	for _, m := range macs[1:] {
		if wifiByMac[m] != ap {
			return false
		}
	}
	return true
}

// prefijos OUI de virtualización: la MAC aprendida es una NIC virtual.
var virtualMACPrefixes = [][3]byte{
	{0x52, 0x54, 0x00}, // QEMU/KVM (Proxmox VMs por defecto)
	{0xBC, 0x24, 0x11}, // Proxmox Server Solutions
	{0x00, 0x15, 0x5D}, // Microsoft Hyper-V
	{0x00, 0x50, 0x56}, // VMware ESX
	{0x00, 0x1C, 0x14}, // VMware
	{0x08, 0x00, 0x27}, // VirtualBox
}

func isVirtualMAC(mac macaddr.MAC) bool {
	b := mac.As6()
	oui := [3]byte{b[0], b[1], b[2]}
	for _, p := range virtualMACPrefixes {
		if oui == p {
			return true
		}
	}
	return false
}

// virtualDetail: nombre legible de la VM/CT detrás del hypervisor.
func virtualDetail(mac macaddr.MAC, leases map[macaddr.MAC]DhcpLease, aliases map[macaddr.MAC]string) string {
	if n := deviceDisplayName(mac, leases, aliases); n != mac.String() {
		return n + " (VM/CT detrás)"
	}
	return "VM/CT detrás"
}

// isCuratedLabel: label renombrada a mano (no el "Port N" por defecto).
func isCuratedLabel(port EthPort) bool {
	if port.Label == "" {
		return false
	}
	n := strings.TrimPrefix(port.Label, "Port ")
	if n == port.Label {
		return true // no sigue el patrón por defecto
	}
	_, err := strconv.Atoi(n)
	return err != nil // "Port <número>" = default; cualquier otra cosa, curada
}

// labelMatchesDevice: ¿la label curada nombra al propio dispositivo
// aprendido (p. ej. "hikvision") y no a la infraestructura que hay delante?
func labelMatchesDevice(label string, mac macaddr.MAC, leases map[macaddr.MAC]DhcpLease, aliases map[macaddr.MAC]string) bool {
	name := strings.ToLower(deviceDisplayName(mac, leases, aliases))
	l := strings.ToLower(label)
	if name == "" || l == "" {
		return false
	}
	return strings.Contains(name, l) || strings.Contains(l, name)
}

// deviceDisplayName: hostname de lease > alias > MAC.
func deviceDisplayName(mac macaddr.MAC, leases map[macaddr.MAC]DhcpLease, aliases map[macaddr.MAC]string) string {
	if le, ok := leases[mac]; ok && le.Hostname != "" {
		return le.Hostname
	}
	if a := aliases[mac]; a != "" {
		return a
	}
	return mac.String()
}

// portEnrichDeps: mapas compartidos del enriquecimiento de bocas del
// detalle (extraído de GetRouterDetail, #1150, para poder testearlo).
type portEnrichDeps struct {
	routerByMac map[macaddr.MAC]string
	leaseMap    map[macaddr.MAC]DhcpLease
	aliasByMac  map[macaddr.MAC]string
	wifiByMac   map[macaddr.MAC]string
	portMacs    map[string][]macaddr.MAC
	lldp        []LldpNeighbor
	// #1976: para desambiguar cuando una boca ve varias unidades de flota.
	// unitByMac (MAC de bridge → id), fdbByUnit (id → su FDB) y selfBrMac
	// (la MAC de bridge de la unidad que se está enriqueciendo).
	unitByMac map[macaddr.MAC]string
	fdbByUnit map[string]map[macaddr.MAC]string
	selfBrMac macaddr.MAC
}

// directFleetPeer (#1976): elige, entre varias unidades de flota visibles en
// la misma boca, la que tiene a ESTA unidad en un puerto dedicado, es decir,
// un puerto de su FDB donde no aparece ninguna otra unidad de flota. Es la
// diferencia entre el cable directo y el uplink que arrastra el tráfico de
// toda la cadena: sw1 aprende test-gw en el puerto donde solo está test-gw,
// sw2 lo aprende en el uplink que también lleva a sw1.
//
// Sin FDB de las candidatas, sin MAC de bridge propia o con empate, no hay
// ganador y se devuelve false: la boca se queda sin par antes que con el
// equivocado.
func directFleetPeer(d portEnrichDeps, candidates []macaddr.MAC) (macaddr.MAC, bool) {
	if !d.selfBrMac.IsValid() || len(d.fdbByUnit) == 0 {
		return macaddr.MAC{}, false
	}
	var best macaddr.MAC
	bestOthers, tie := 0, false
	for _, mac := range candidates {
		unit := d.unitByMac[mac]
		fdb := d.fdbByUnit[unit]
		if unit == "" || len(fdb) == 0 {
			continue
		}
		port, ok := fdb[d.selfBrMac]
		if !ok {
			continue
		}
		others := 0
		for otherMac, otherPort := range fdb {
			if otherPort != port || otherMac == d.selfBrMac {
				continue
			}
			if _, fleet := d.unitByMac[otherMac]; fleet {
				others++
			}
		}
		switch {
		case !best.IsValid() || others < bestOthers:
			best, bestOthers, tie = mac, others, false
		case others == bestOthers:
			tie = true
		}
	}
	if !best.IsValid() || tie || bestOthers > 0 {
		return macaddr.MAC{}, false
	}
	return best, true
}

// enrichEthPort: enriquece UNA boca encendida con el par que tiene enfrente
// (router-link, cliente WiFi detrás del AP, dispositivo único, agregación).
// Mismo comportamiento que el bucle inline que sustituye (#1150).
func enrichEthPort(port EthPort, netdev string, d portEnrichDeps) EthPort {
	all := d.portMacs[netdev]
	// #1036: d.portMacs se construye iterando el FDB (mapa), así que el
	// ORDEN de las MACs por boca cambia en cada tick. Con 2-3 MACs la
	// heurística de "primera con hostname DHCP" elegía un dispositivo
	// distinto por ciclo y la etiqueta del puerto flappeaba. Orden
	// estable: la selección queda determinista entre polls.
	slices.SortFunc(all, macaddr.MAC.Compare)
	// 1) ¿Otro router al otro lado? (uplink router↔router)
	var neighbor macaddr.MAC
	for _, mac := range all {
		if _, ok := d.routerByMac[mac]; ok {
			neighbor = mac
			break
		}
	}
	if neighbor.IsValid() {
		port.ConnectedTo = d.routerByMac[neighbor]
		// El cliente traduce la plantilla según PeerKind (#1039).
		port.PeerKind = PeerKindRouterLink
		// #1976: sin LLDP, una boca que ve el bridge de VARIAS unidades no
		// puede nombrar a una sin adivinar. La candidata válida es la que
		// aprende a esta unidad en un puerto dedicado; si no hay una clara,
		// la boca se queda sin par antes que con el equivocado.
		if lldpNeighborOnPort(d.lldp, netdev) == nil {
			cands := make([]macaddr.MAC, 0, 2)
			for _, mac := range all {
				if _, ok := d.routerByMac[mac]; ok {
					cands = append(cands, mac)
				}
			}
			if len(cands) > 1 {
				if mac, ok := directFleetPeer(d, cands); ok {
					port.ConnectedTo = d.routerByMac[mac]
					port.DeviceMac = mac
					port.PeerKind = PeerKindRouterLink
				} else {
					port.ConnectedTo = ""
					port.PeerKind = ""
					return port
				}
			}
			return port
		}
		// #1150: con switches encadenados la boca aprende las MACs de bridge
		// de VARIAS unidades (el tráfico de sw2 atraviesa sw1) y la primera
		// MAC ordenada puede nombrar al switch LEJANO. El LLDP anuncia al
		// vecino DIRECTO de la boca: su chassis MAC (si es unidad conocida)
		// o su sysName manda sobre la MAC ordenada, y la mgmt-ip va al
		// detalle del hover.
		if nb := lldpNeighborOnPort(d.lldp, netdev); nb != nil {
			port.PeerKind = PeerKindRouterLinkLLDP
			if nb.ChassisMac.IsValid() {
				// La MAC del vecino (su bridge) va al hover como en las bocas
				// de dispositivo único (#1150).
				port.DeviceMac = nb.ChassisMac
				if name, ok := d.routerByMac[nb.ChassisMac]; ok {
					port.ConnectedTo = name
				} else if dn := nb.displayName(); dn != "" {
					port.ConnectedTo = dn
				}
			} else if dn := nb.displayName(); dn != "" {
				port.ConnectedTo = dn
			}
			if nb.Mgmt != "" {
				port.Detail = nb.Mgmt + " · LLDP"
			}
		}
		return port
	}
	// 1.5) Cliente WiFi detrás de un AP: la boca del switch lleva al AP
	// (el cliente viaja por su radio). Atribuir la boca al AP y señalar
	// el cliente como "detrás" (#291). Guard de longitud PRIMERO: una
	// boca up sin MACs aprendidas llega con all vacío.
	if len(all) > 0 {
		if ap, isWifi := d.wifiByMac[all[0]]; isWifi && allWifiOfOneAP(all, d.wifiByMac) {
			port.ConnectedTo = ap
			port.DeviceMac = all[0]
			// La pista "cliente WiFi detrás" la traduce el cliente
			// según PeerKind (#1039); el nombre del AP viaja en ConnectedTo.
			port.PeerKind = PeerKindAPWiFi
			return port
		}
	}
	// 2) Un solo dispositivo final
	if len(all) == 1 {
		mac := all[0]
		lease, ok := d.leaseMap[mac]
		// #931: un vecino LLDP en esta boca es el propio equipo
		// anunciándose; su sysName/mgmt-ip son mejor identificación que
		// la MAC pelada cuando no hay hostname DHCP ni alias.
		lldpName, lldpMgmt := "", ""
		if nb := lldpNeighborOnPort(d.lldp, netdev); nb != nil {
			lldpName = nb.displayName()
			lldpMgmt = nb.Mgmt
		}
		// MAC de virtualización (QEMU/KVM, Proxmox, VMware, Hyper-V):
		// el equipo enchufado es el hypervisor; lo aprendido es una
		// NIC virtual de una VM/CT (#291).
		if isVirtualMAC(mac) {
			port.ConnectedTo = "Hypervisor"
			port.DeviceMac = mac
			port.Detail = virtualDetail(mac, d.leaseMap, d.aliasByMac)
			return port
		}
		// Label curada que no coincide con el dispositivo resuelto:
		// - si el dispositivo tiene nombre real (lease/alias), la label
		//   nombra la infraestructura física y lo aprendido está DETRÁS
		//   (p. ej. ngxpm detrás de citadel-02);
		// - si el dispositivo no tiene nombre mejor que su MAC, la label
		//   ES su nombre (bautizada a mano: "hikvision"), y la MAC queda
		//   como detalle.
		if isCuratedLabel(port) && !labelMatchesDevice(port.Label, mac, d.leaseMap, d.aliasByMac) {
			name := deviceDisplayName(mac, d.leaseMap, d.aliasByMac)
			port.DeviceMac = mac
			if name != "" && name != mac.String() {
				// El cliente compone "nombre · detrás de <label>" con
				// su i18n (#1039); aquí viaja el nombre a pelo.
				port.ConnectedTo = name
				port.PeerKind = PeerKindCurated
			} else if lldpName != "" {
				// #931: sin nombre mejor, el equipo se anuncia por LLDP.
				port.ConnectedTo = lldpName
				port.PeerKind = PeerKindMAC
			} else {
				port.ConnectedTo = port.Label
				port.PeerKind = PeerKindMAC
			}
			if ok && lease.IP != "" {
				port.Detail = lease.IP
			} else if lldpMgmt != "" && lldpName != "" {
				port.Detail = lldpMgmt + " · LLDP"
			}
			return port
		}
		switch {
		case ok && lease.Hostname != "":
			port.ConnectedTo = lease.Hostname
		case ok && lease.IP != "":
			port.ConnectedTo = lease.IP
		case d.aliasByMac[mac] != "":
			port.ConnectedTo = d.aliasByMac[mac]
		case lldpName != "":
			// #931: sin lease ni alias, el nombre anunciado por el
			// propio equipo (LLDP sysName) es la mejor etiqueta.
			port.ConnectedTo = lldpName
			if lldpMgmt != "" {
				port.Detail = lldpMgmt + " · LLDP"
			}
		default:
			port.ConnectedTo = mac.String()
		}
		port.DeviceMac = mac
		if ok && lease.IP != "" {
			port.Detail = lease.IP + " · full duplex"
		}
		return port
	}
	// 3) Varios: el vecino es un switch/hub/hipervisor
	if len(all) > 1 {
		// Muchas MACs detrás de una boca = agregación (hipervisor Proxmox
		// con CTs, switch tonto): nombrar UN CT al azar engaña (la MAC es
		// virtual, no el equipo enchufado). La label curada del puerto ya
		// identifica el físico; aquí se cuenta lo que hay detrás (#291).
		if len(all) > 3 {
			// deviceCount lo traduce la app; aquí NO se formatea texto (#1036).
			port.DeviceCount = len(all)
			return port
		}
		// Si se anuncia por LLDP, esa identificación (chassis + mgmt-ip)
		// es mejor pista que el hostname DHCP.
		if nb := lldpNeighborOnPort(d.lldp, netdev); nb != nil && nb.displayName() != "" {
			port.ConnectedTo = nb.displayName()
			if nb.Mgmt != "" {
				port.Detail = nb.Mgmt + " · LLDP"
			} else {
				port.Detail = "LLDP"
			}
			return port
		}
		var infraMac macaddr.MAC
		for _, mac := range all {
			if le, ok := d.leaseMap[mac]; ok && le.Hostname != "" {
				infraMac = mac
				break
			}
		}
		if !infraMac.IsValid() {
			// Sin hostname DHCP: primer alias manual como pista (#291).
			for _, mac := range all {
				if d.aliasByMac[mac] != "" {
					infraMac = mac
					break
				}
			}
		}
		if infraMac.IsValid() {
			if lease, ok := d.leaseMap[infraMac]; ok && lease.Hostname != "" {
				port.ConnectedTo = lease.Hostname
				port.DeviceMac = infraMac
				if lease.IP != "" {
					port.Detail = lease.IP
				}
			} else if alias := d.aliasByMac[infraMac]; alias != "" {
				port.ConnectedTo = alias
				port.DeviceMac = infraMac
			}
		} else {
			// Switch/bridge tonto inferido: sin lease ni alias que lo
			// nombre. El cliente traduce la etiqueta (#1039/#1040).
			port.PeerKind = PeerKindInferredSwitch
		}
		return port
	}
	return port
}

// networkInfos convierte la configuracion UCI en la vista de redes (#1889).
// El trafico es el del DEVICE de la red (br-iot), que ya llega como puerto
// virtual con rates: una bridge suma lo de sus puertos y eso no es lo que el
// operador lee en su panel. Sin contadores la fila simplemente no lo muestra.
func networkInfos(nets []probe.UciNetwork, ports []EthPort) []NetworkInfo {
	byIface := map[string]EthPort{}
	for _, pt := range ports {
		if pt.Iface != "" {
			byIface[pt.Iface] = pt
		}
	}
	out := make([]NetworkInfo, 0, len(nets))
	for _, n := range nets {
		ni := NetworkInfo{Name: n.Name, Device: n.Device, Proto: n.Proto, Subnet: n.Subnet, Vlan: n.Vlan, Ports: n.Ports}
		if pt, ok := byIface[n.Device]; ok {
			ni.RxBps = pt.RxBps
			ni.TxBps = pt.TxBps
		}
		out = append(out, ni)
	}
	return out
}
