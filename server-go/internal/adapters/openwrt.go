// openwrt.go — Cliente live para routers OpenWrt / GL.iNet (port de
// src/adapters/openwrt.js, SPEC §7.2):
//
//  1. ubus JSON-RPC sobre HTTP (POST http://<host>/ubus, session login con
//     token cacheado y un solo re-login ante sesión caducada).
//  2. Fallback SSH con pool persistente (sshpool.go; equivalente al
//     ControlMaster del JS).
//
// Comandos y parseo literales del JS; timeouts cortos y errores controlados:
// el caller (live) marca el router offline y sigue con el resto.
package adapters

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/agent/probe"
)

const (
	ubusHTTPTimeout = 4 * time.Second
	// ubusHTTPDownTTL (#1893): tras un fallo de transporte HTTP no se vuelve
	// a intentar hasta que pase este tiempo. Sin esta ventana, cada UbusCall
	// reintentaba el POST (login incluido) antes de caer a SSH, de modo que
	// un ciclo de poll multiplicaba las conexiones fallidas a la unidad.
	ubusHTTPDownTTL = 10 * time.Minute
	iwinfoTimeout   = 8 * time.Second
	// radiosTTL (#368/#373, paridad con el agente): el resumen de radios
	// (canal/htmode/txpower) apenas cambia; cachearlo evita correr iwinfo en
	// cada poll de 5 s del server contra APs de bajas prestaciones (p.ej.
	// Archer A7 v5). El agente usa el mismo TTL desde el PR #373.
	radiosTTL = 5 * time.Minute
)

// poolRunner es el subconjunto de *SSHPool que usa OpenWrtClient (Run para
// los comandos y RunCtx para LLDP). Permite inyectar un runner falso en
// tests, igual que sshRunner para las funciones live sueltas.
type poolRunner interface {
	Run(host, cmd string, timeout time.Duration) (string, error)
	RunCtx(ctx context.Context, host, cmd string, timeout time.Duration) (string, error)
}

// OpenWrtClient es el cliente de un router (uno por router del config).
type OpenWrtClient struct {
	Host     string
	User     string // para ubus HTTP (default root)
	Password string

	// httpHost es el destino del transporte ubus HTTP ("host:80"), que NO es
	// el destino SSH (#1893): `Host` es `ip:puertoSSH` y un POST HTTP contra
	// el puerto 22 acaba en dropbear como "Exit before auth" en cada
	// llamada. Se deriva del host plano, nunca del puerto SSH configurado.
	httpHost string

	pool poolRunner

	// mu protege el estado mutable del cliente (sid, lastStat, lastNetDev,
	// lldpDownUntil, ubusHTTPDownUntil): los handlers HTTP pueden sondear
	// (p.ej. GetSurvey) en paralelo con el poller.
	mu sync.Mutex

	sid        string     // sesión ubus HTTP cacheada
	lastStat   *cpuSample // /proc/stat previo
	lastNetDev *netSample // /proc/net/dev previo
	// ubusHTTPDownUntil (#1893): el transporte HTTP falló y no se reintenta
	// antes de este instante. Acceso serializado por mu.
	ubusHTTPDownUntil time.Time
	// lastNetIf: /proc/net/dev previo POR INTERFAZ (contadores por boca,
	// issue #305). Acceso serializado por mu.
	lastNetIf *netIfSample
	// lldpDownUntil: indisponibilidad de lldpd cacheada (≥5 min) para no
	// martillear con un comando que no existe. Acceso serializado por mu.
	lldpDownUntil time.Time

	// radiosMu serializa la caché de radios (radiosCache/radiosAt): el
	// poller y los handlers HTTP pueden sondear el mismo cliente en paralelo.
	radiosMu    sync.Mutex
	radiosCache []Radio // resumen por banda, refrescado cada radiosTTL
	radiosAt    time.Time

	// stalePing (#2073): recheck activo de vecinos ARP en STALE. El ping sale
	// de la propia unidad (esta en la subred), no del servidor, y va con
	// throttle para no lanzarlo en cada poll.
	stalePingMu sync.Mutex
	stalePingAt time.Time

	// presenceAt (#2110): última ronda del barrido de subredes enrutadas.
	presenceMu sync.Mutex
	presenceAt time.Time
}

type cpuSample struct{ total, idleAll float64 }
type netSample struct {
	rx, tx float64
	at     time.Time
}

type netIfSample struct {
	at     time.Time
	ifaces map[string]probe.IfCounters
}

// Aliases a los shapes compartidos de agent/probe: el agente nativo parsea
// LOCALMENTE con el mismo package (misma fuente de verdad) y empuja esos
// shapes al endpoint de ingesta (SPEC-AGENTE-PILOTO §1-2).
type (
	SysInfo        = probe.SysInfo
	BoardInfo      = probe.BoardInfo
	WirelessClient = probe.WirelessClient
	PortState      = probe.PortState
	PortLayout     = probe.PortLayout
	VlanPort       = probe.VlanPort
	MultiWanInfo   = probe.MultiWanInfo
	ModemInfo      = probe.Modem
	OpenPortsInfo  = probe.OpenPorts
	WanUplink      = probe.WanUplink
	VlanEntry      = probe.VlanEntry
	WorkloadsInfo  = probe.Workloads
	WorkloadItem   = probe.WorkloadItem
)

// DhcpLease es un lease DHCP (o cliente GL.iNet) con la MAC ya validada y
// parseada en la frontera de adapters.
type DhcpLease struct {
	MAC            macaddr.MAC `json:"mac"`
	IP             string      `json:"ip"`
	Hostname       string      `json:"hostname"`
	VendorClass    string      `json:"vendorClass,omitempty"`
	ClientID       string      `json:"clientId,omitempty"`
	LeaseExpiresAt *int64      `json:"leaseExpiresAt,omitempty"`
}

// DhcpReservation es una entrada `config host` de /etc/config/dhcp con la MAC
// ya parseada en la frontera de adapters.
type DhcpReservation struct {
	MAC  macaddr.MAC `json:"mac"`
	Name string      `json:"name,omitempty"`
	IP   string      `json:"ip,omitempty"`
}

// discoverySnapshot es la vista interna de probe.DiscoveryData con las MACs
// aleatorias ya parseadas a macaddr.MAC en la frontera de adapters (#338).
type discoverySnapshot struct {
	Services      map[string][]string
	HostByIP      map[string]string
	Models        map[string]string
	Manufacturers map[string]string
	RandomMACs    []macaddr.MAC
}

func leasesFromProbe(src string, in []probe.DhcpLease) []DhcpLease {
	if in == nil {
		return nil
	}
	out := make([]DhcpLease, 0, len(in))
	for _, le := range in {
		m, ok := macaddr.ParseOrWarn(macWarn, src, le.MAC)
		if !ok {
			continue
		}
		out = append(out, DhcpLease{
			MAC:            m,
			IP:             le.IP,
			Hostname:       le.Hostname,
			VendorClass:    le.VendorClass,
			ClientID:       le.ClientID,
			LeaseExpiresAt: le.LeaseExpiresAt,
		})
	}
	return out
}

func reservationsFromProbe(in []probe.DhcpReservation) []DhcpReservation {
	if in == nil {
		return nil
	}
	out := make([]DhcpReservation, 0, len(in))
	for _, r := range in {
		m, ok := macaddr.ParseOrWarn(macWarn, "dhcp.reservation", r.MAC)
		if !ok {
			continue
		}
		out = append(out, DhcpReservation{
			MAC:  m,
			Name: r.Name,
			IP:   r.IP,
		})
	}
	return out
}

func discoveryFromProbe(in *probe.DiscoveryData) *discoverySnapshot {
	if in == nil {
		return nil
	}
	var randomMACs []macaddr.MAC
	if len(in.RandomMACs) > 0 {
		randomMACs = make([]macaddr.MAC, 0, len(in.RandomMACs))
		for _, raw := range in.RandomMACs {
			if m, ok := macaddr.ParseOrWarn(macWarn, "discovery.random_mac", raw); ok {
				randomMACs = append(randomMACs, m)
			}
		}
	}
	return &discoverySnapshot{
		Services:      in.Services,
		HostByIP:      in.HostByIP,
		Models:        in.Models,
		Manufacturers: in.Manufacturers,
		RandomMACs:    randomMACs,
	}
}

// NewOpenWrtClient crea el cliente de un router.
func NewOpenWrtClient(cfg RouterConfig, pool poolRunner, user, password string) *OpenWrtClient {
	if user == "" {
		user = "root"
	}
	// Host aquí es el destino `host:port` (#605) para el pool SSH. El
	// transporte ubus HTTP va al puerto web del mismo host (#1893).
	return &OpenWrtClient{Host: cfg.SSHAddr(), httpHost: net.JoinHostPort(cfg.Host, "80"), User: user, Password: password, pool: pool}
}

// ubusURL es el endpoint ubus sobre HTTP: host plano en el puerto web, nunca
// el destino SSH (#1893).
func (c *OpenWrtClient) ubusURL() string {
	host := c.httpHost
	if host == "" {
		if h, _, err := net.SplitHostPort(c.Host); err == nil {
			host = net.JoinHostPort(h, "80")
		} else {
			host = net.JoinHostPort(c.Host, "80")
		}
	}
	return "http://" + host + "/ubus"
}

// ubusHTTPReady informa si toca probar el transporte HTTP o si sigue en la
// ventana de indisponibilidad abierta por el último fallo (#1893).
func (c *OpenWrtClient) ubusHTTPReady() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ubusHTTPDownUntil.IsZero() || time.Now().After(c.ubusHTTPDownUntil)
}

// markUbusHTTPDown abre la ventana de indisponibilidad del transporte HTTP.
func (c *OpenWrtClient) markUbusHTTPDown() {
	c.mu.Lock()
	c.ubusHTTPDownUntil = time.Now().Add(ubusHTTPDownTTL)
	c.mu.Unlock()
}

// ---------------------------------------------------------------------------
// Transporte ubus HTTP (JSON-RPC)
// ---------------------------------------------------------------------------

type ubusRPCError struct{ msg string }

func (e *ubusRPCError) Error() string { return e.msg }

// ubusHTTPRpc: POST /ubus; devuelve result[1] si result[0] == 0.
func (c *OpenWrtClient) ubusHTTPRpc(sid, object, method string, params any) (json.RawMessage, error) {
	if params == nil {
		params = map[string]any{}
	}
	// #1893: si el transporte HTTP ya falló, no se reintenta en cada llamada.
	if !c.ubusHTTPReady() {
		return nil, &ubusRPCError{"ubus HTTP no disponible"}
	}
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "call",
		"params": []any{sid, object, method, params},
	})
	ctx, cancel := context.WithTimeout(context.Background(), ubusHTTPTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", c.ubusURL(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.markUbusHTTPDown()
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		c.markUbusHTTPDown()
		return nil, err
	}
	if res.StatusCode != 200 {
		return nil, &ubusRPCError{fmt.Sprintf("ubus HTTP %d", res.StatusCode)}
	}
	var rpc struct {
		Error  json.RawMessage `json:"error"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(data, &rpc); err != nil {
		// Un 200 que no es JSON-RPC es el puerto web de la unidad (LuCI u
		// otra página), no ubus: reintentarlo en cada llamada solo suma
		// peticiones inútiles.
		c.markUbusHTTPDown()
		return nil, &ubusRPCError{"ubus: respuesta no JSON"}
	}
	if len(rpc.Error) > 0 && string(rpc.Error) != "null" {
		return nil, &ubusRPCError{"ubus RPC error: " + string(rpc.Error)}
	}
	// ubus devuelve [exitCode, payload]
	var result []json.RawMessage
	if err := json.Unmarshal(rpc.Result, &result); err != nil || len(result) != 2 {
		return nil, &ubusRPCError{"ubus call falló: " + string(rpc.Result)}
	}
	var code int
	if err := json.Unmarshal(result[0], &code); err != nil || code != 0 {
		return nil, &ubusRPCError{"ubus call falló: " + string(rpc.Result)}
	}
	return result[1], nil
}

// ubusLogin: session login con sid '0'×32 → ubus_rpc_session.
func (c *OpenWrtClient) ubusLogin() error {
	payload, err := c.ubusHTTPRpc("00000000000000000000000000000000", "session", "login",
		map[string]any{"username": c.User, "password": c.Password})
	if err != nil {
		return err
	}
	var res struct {
		Session string `json:"ubus_rpc_session"`
	}
	if err := json.Unmarshal(payload, &res); err != nil || res.Session == "" {
		return &ubusRPCError{"ubus login: sin ubus_rpc_session"}
	}
	c.sid = res.Session
	return nil
}

// UbusCall: ubus call con HTTP + login cacheado; un solo re-login si la
// sesión caducó; fallback a SSH si HTTP no está disponible.
func (c *OpenWrtClient) UbusCall(object, method string, params any) (json.RawMessage, error) {
	if params == nil {
		params = map[string]any{}
	}
	payload, err := func() (json.RawMessage, error) {
		if c.sid == "" {
			if err := c.ubusLogin(); err != nil {
				return nil, err
			}
		}
		payload, err := c.ubusHTTPRpc(c.sid, object, method, params)
		if err != nil {
			// Sesión caducada → un solo re-login
			c.sid = ""
			if lerr := c.ubusLogin(); lerr != nil {
				return nil, lerr
			}
			return c.ubusHTTPRpc(c.sid, object, method, params)
		}
		return payload, nil
	}()
	if err == nil {
		return payload, nil
	}
	// Fallback SSH: ubus call <object> <method> '<json>'
	paramsJSON, _ := json.Marshal(params)
	esc := strings.ReplaceAll(string(paramsJSON), `'`, `'\''`)
	out, serr := c.pool.Run(c.Host, fmt.Sprintf("ubus call %s %s '%s'", object, method, esc), 0)
	if serr != nil {
		return nil, serr
	}
	if !json.Valid([]byte(out)) {
		return nil, &ubusRPCError{"ubus ssh: respuesta no JSON"}
	}
	return json.RawMessage(out), nil
}

// ---------------------------------------------------------------------------
// Sonda de sistema
// ---------------------------------------------------------------------------

// GetBoard: modelo, release, kernel → metadatos estáticos del router.
func (c *OpenWrtClient) GetBoard() (*BoardInfo, error) {
	raw, err := c.UbusCall("system", "board", nil)
	if err != nil {
		return nil, err
	}
	var b BoardInfo
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

// GetSysInfo: uptime, memoria, load.
func (c *OpenWrtClient) GetSysInfo() (*SysInfo, error) {
	raw, err := c.UbusCall("system", "info", nil)
	if err != nil {
		return nil, err
	}
	var s SysInfo
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// ---------------------------------------------------------------------------
// CPU / temperatura / netdev / ping (SSH; parseo literal del JS)
// ---------------------------------------------------------------------------

// GetCPUPercent: CPU % por delta de /proc/stat. Primera muestra: nil.
func (c *OpenWrtClient) GetCPUPercent() (*int, error) {
	out, err := c.pool.Run(c.Host, probe.CmdProcStat, 0)
	if err != nil {
		return nil, err
	}
	cur, err := parseProcStat(out)
	if err != nil {
		return nil, err
	}
	prev := c.lastStat
	c.lastStat = &cur
	if prev == nil {
		return nil, nil
	}
	return probe.CPUPercent(probe.CPUSample{Total: prev.total, IdleAll: prev.idleAll},
		probe.CPUSample{Total: cur.total, IdleAll: cur.idleAll}), nil
}

// parseProcStat parsea "cpu  user nice system idle iowait irq softirq ..."
// (delega en el parseo compartido con el agente nativo).
func parseProcStat(out string) (cpuSample, error) {
	s, err := probe.ParseProcStat(out)
	return cpuSample{total: s.Total, idleAll: s.IdleAll}, err
}

// GetTempC: °C del primer thermal zone disponible (nil si no hay).
func (c *OpenWrtClient) GetTempC() (*int, error) {
	out, err := c.pool.Run(c.Host, probe.CmdTemp, 0)
	if err != nil {
		return nil, err
	}
	return probe.ParseTempC(out), nil
}

// NetDevBps es el resultado del delta de /proc/net/dev.
type NetDevBps struct {
	RxBps *float64
	TxBps *float64
}

// GetNetDev: tráfico agregado por delta de /proc/net/dev (excluye lo,
// bridges, ifb, wg, tun/tap para no duplicar contadores) + rates POR INTERFAZ
// (issue #305, para las bocas del chasis). Una sola lectura de /proc/net/dev;
// primera muestra: rates null.
func (c *OpenWrtClient) GetNetDev() (*NetDevBps, map[string]probe.IfRate) {
	out, err := c.pool.Run(c.Host, probe.CmdNetDev, 0)
	if err != nil {
		return nil, nil
	}
	rx, tx := parseNetDev(out)
	curIf := probe.ParseNetDevIfaces(out)
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	prev := c.lastNetDev
	c.lastNetDev = &netSample{rx: rx, tx: tx, at: now}
	prevIf := c.lastNetIf
	c.lastNetIf = &netIfSample{at: now, ifaces: curIf}
	res := &NetDevBps{}
	if prev != nil {
		res.RxBps, res.TxBps = probe.NetDevBps(prev.rx, prev.tx, rx, tx, now.Sub(prev.at).Seconds())
	}
	var rates map[string]probe.IfRate
	if prevIf != nil {
		rates = probe.IfRates(prevIf.ifaces, curIf, now.Sub(prevIf.at).Seconds())
	}
	return res, rates
}

// parseNetDev suma rx/tx de las interfaces físicas (compartido con el agente).
func parseNetDev(out string) (rx, tx float64) {
	return probe.ParseNetDev(out)
}

// GetWanLatency: ping a internet (solo gateway) → latencia avg + pérdida.
func (c *OpenWrtClient) GetWanLatency(target string) (latency *float64, loss *float64, err error) {
	if target == "" {
		target = "1.1.1.1"
	}
	out, err := c.pool.Run(c.Host, fmt.Sprintf(probe.CmdPingWan, target), 0)
	if err != nil {
		return nil, nil, err
	}
	latency, loss = probe.ParsePingSummary(out)
	return latency, loss, nil
}

// GetGatewayLatency: ping corto al gateway desde un AP (avg, redondeado).
func (c *OpenWrtClient) GetGatewayLatency(gatewayHost string) (*float64, error) {
	out, err := c.pool.Run(c.Host, fmt.Sprintf(probe.CmdPingGateway, gatewayHost), 0)
	if err != nil {
		return nil, err
	}
	latency, _ := probe.ParsePingSummary(out)
	return latency, nil
}

// ---------------------------------------------------------------------------
// Clientes (DHCP + wireless)
// ---------------------------------------------------------------------------

// GetDhcpLeases: ubus dhcp ipv4leases; fallback /tmp/dhcp.leases.
func (c *OpenWrtClient) GetDhcpLeases() []DhcpLease {
	raw, err := c.UbusCall("dhcp", "ipv4leases", nil)
	if err == nil {
		if leases, perr := probe.ParseDhcpUbus(raw); perr == nil {
			return leasesFromProbe("openwrt.dhcp_ubus", leases)
		}
	}
	out, serr := c.pool.Run(c.Host, probe.CmdDhcpFile, 0)
	if serr != nil {
		return []DhcpLease{}
	}
	return parseDhcpLeasesFile(out)
}

// GetInterfaceDump devuelve el estado del uplink (issue #276) y la lista de
// interfaces lógicas de OpenWrt en una única llamada a
// `ubus call network.interface dump`, eligiendo el uplink por su ruta por
// defecto en vez de por llamarse "wan". Si el dump no trae información WAN,
// cae al status de la interfaz "wan" como fallback solo para Wan.
func (c *OpenWrtClient) GetInterfaceDump() probe.InterfaceDump {
	var dump probe.InterfaceDump
	if raw, err := c.UbusCall("network.interface", "dump", nil); err == nil {
		dump = probe.ParseInterfaceDump(raw, "")
		if dump.Wan.Proto != "" || dump.Wan.IP != "" || dump.Wan.Gateway != "" {
			return dump
		}
	}
	if raw, err := c.UbusCall("network.interface.wan", "status", nil); err == nil {
		dump.Wan = probe.ParseWanStatus(raw)
	}
	return dump
}

// GetDhcpReservations: the `config host` entries of /etc/config/dhcp, for
// the routers polled over SSH (the agent sends them in its payload). Error
// or no entries → empty, and clients keep falling back to their MAC.
func (c *OpenWrtClient) GetDhcpReservations() []DhcpReservation {
	out, err := c.pool.Run(c.Host, probe.CmdDhcpReservations, 0)
	if err != nil {
		return nil
	}
	return reservationsFromProbe(probe.ParseDhcpReservations(out))
}

// GetGlClients: base de clientes del firmware GL.iNet (`ubus call gl-clients
// list`). SUPERSET de dhcp.leases: incluye equipos con IP estática o sin
// lease que el dnsmasq del Flint2 no lista. En routers sin el objeto ubus
// gl-clients devuelve vacío (la salida del comando es vacía) — el caller lo
// usa solo para enriquecer IPs de dispositivos ya conocidos, nunca para
// crearlos (issue #5 bug 1).
func (c *OpenWrtClient) GetGlClients() []DhcpLease {
	out, err := c.pool.Run(c.Host, probe.CmdGlClients, 0)
	if err != nil || strings.TrimSpace(out) == "" {
		return []DhcpLease{}
	}
	leases, perr := probe.ParseGlClients([]byte(out))
	if perr != nil {
		return []DhcpLease{}
	}
	return leasesFromProbe("openwrt.gl_client", leases)
}

// parseDhcpLeasesFile parsea /tmp/dhcp.leases:
// <expiry> <mac> <ip> <hostname> <clientid>
func parseDhcpLeasesFile(out string) []DhcpLease {
	return leasesFromProbe("openwrt.dhcp_file", probe.ParseDhcpLeasesFile(out))
}

// parseMACMap convierte un mapa de wire (clave string) a map[macaddr.MAC]V,
// preservando nil frente a {} (nil = sonda fallida, {} = tabla vacía).
func parseMACMap[V any](src string, in map[string]V) map[macaddr.MAC]V {
	if in == nil {
		return nil
	}
	out := make(map[macaddr.MAC]V, len(in))
	for raw, v := range in {
		if m, ok := macaddr.ParseOrWarn(macWarn, src, raw); ok {
			out[m] = v
		}
	}
	return out
}

// parseMACSlice convierte un slice de wire ([]string) a []macaddr.MAC,
// descartando entradas inválidas.
func parseMACSlice(src string, in []string) []macaddr.MAC {
	if len(in) == 0 {
		return nil
	}
	out := make([]macaddr.MAC, 0, len(in))
	for _, raw := range in {
		if m, ok := macaddr.ParseOrWarn(macWarn, src, raw); ok {
			out = append(out, m)
		}
	}
	return out
}

// GetWirelessClients: clientes wifi asociados (MAC → señal/banda). Port del
// fix #373 (#368) al sondeo SSH: ubus hostapd get_clients primero (una
// llamada ubus barata por AP, sin ucode/iwinfo), fallback de iwinfo combinado
// en UNA pasada por interfaz, y como último recurso el par legacy. Vacío si
// el router no expone ninguna fuente wireless.
func (c *OpenWrtClient) GetWirelessClients() map[macaddr.MAC]WirelessClient {
	// 1. ubus hostapd get_clients (barato; APs con hostapd ubus moderno).
	// Autoritativo cuando hay objetos hostapd.* (incluso con 0 clientes: un
	// AP vacío no debe caer al fallback iwinfo en cada poll de 5 s del
	// server). Solo si ubus no expone objetos se baja al fallback.
	if out, err := c.pool.Run(c.Host, probe.CmdHostapdClients, iwinfoTimeout); err == nil && strings.Contains(out, "==AP==") {
		return parseMACMap("openwrt.wireless", probe.ParseHostapdClients(out))
	}
	// 2. iwinfo combinado en UNA pasada (info + assoclist juntos por interfaz;
	// emite clientes y radios). Mitad de spawns que el par legacy de abajo.
	// Las radios se cachean aunque no haya clientes (GetRadios no re-sondea).
	if out, err := c.pool.Run(c.Host, probe.CmdWirelessCombined, iwinfoTimeout); err == nil {
		clients, radios := probe.ParseWirelessCombined(out)
		if len(radios) > 0 {
			c.setRadiosCache(radiosToAdapter(radios))
		}
		if len(clients) > 0 {
			return parseMACMap("openwrt.wireless", clients)
		}
	}
	// 3. Último recurso: par legacy (equipos donde el combinado no aplica).
	out, err := c.pool.Run(c.Host, probe.CmdIwinfoAssoc, iwinfoTimeout)
	if err != nil {
		return map[macaddr.MAC]WirelessClient{}
	}
	return parseMACMap("openwrt.wireless", parseWirelessClients(out))
}

// parseWirelessClients parsea líneas "<mac> <sig> <freq>" del bucle iwinfo.
func parseWirelessClients(out string) map[string]WirelessClient {
	return probe.ParseWirelessClients(out)
}

// GetRadios: radios activas por banda (canal/htmode/txpower + nº clientes).
// Cacheadas radiosTTL (5 min): el resumen de radios apenas cambia y correr
// CmdRadios (iwinfo) en CADA poll de 5 s del server quemaba CPU en APs de
// bajas prestaciones (port #373 al sondeo SSH). Si la caché está fresca se
// devuelve sin tocar el router; si caducó (o está vacía) se refresca.
func (c *OpenWrtClient) GetRadios() []Radio {
	c.radiosMu.Lock()
	cached := c.radiosCache
	if len(cached) > 0 && time.Since(c.radiosAt) < radiosTTL {
		c.radiosMu.Unlock()
		return cached
	}
	c.radiosMu.Unlock()

	// Refresco. Prioridad al combinado (una pasada por interfaz) cuando ubus
	// no estuvo disponible para clientes: el propio comando emite las radios.
	out, err := c.pool.Run(c.Host, probe.CmdWirelessCombined, iwinfoTimeout)
	if err == nil {
		if _, radios := probe.ParseWirelessCombined(out); len(radios) > 0 {
			rs := radiosToAdapter(radios)
			c.setRadiosCache(rs)
			return rs
		}
	}
	out, err = c.pool.Run(c.Host, probe.CmdRadios, iwinfoTimeout)
	if err != nil {
		return []Radio{}
	}
	rs := parseRadios(out)
	if len(rs) > 0 {
		c.setRadiosCache(rs)
	}
	return rs
}

// setRadiosCache guarda el resumen de radios con su timestamp (best-effort:
// no falla si la caché está vacía; el poller reintenta en el próximo ciclo).
func (c *OpenWrtClient) setRadiosCache(rs []Radio) {
	if len(rs) == 0 {
		return
	}
	c.radiosMu.Lock()
	c.radiosCache = rs
	c.radiosAt = time.Now()
	c.radiosMu.Unlock()
}

// GetWirelessUplink: true si el router tiene uplink inalámbrico (alguna
// interfaz STA activa/asociada en `ubus call network.wireless status`).
// Error si el router no soporta la llamada (sin wifi → el caller omite el
// campo backhaul, nunca rompe el sondeo).
func (c *OpenWrtClient) GetWirelessUplink() (bool, error) {
	raw, err := c.UbusCall("network.wireless", "status", nil)
	if err != nil {
		return false, err
	}
	return parseWirelessUplink(raw)
}

// parseWirelessUplink: alguna interfaz con config.mode "sta" activa (radio
// up e ifname asignado = asociada). Tolerante con radios/entradas raras.
func parseWirelessUplink(raw json.RawMessage) (bool, error) {
	return probe.ParseWirelessUplink(raw)
}

// ---------------------------------------------------------------------------
// Puertos
// ---------------------------------------------------------------------------

// GetPortStates: estado de interfaces desde /sys (SSH).
func (c *OpenWrtClient) GetPortStates() []PortState {
	out, err := c.pool.Run(c.Host, probe.CmdPortStates, 0)
	if err != nil {
		return []PortState{}
	}
	return parsePortStates(out)
}

// parsePortStates parsea líneas "<name> <operstate> <speed>".
func parsePortStates(out string) []PortState {
	return probe.ParsePortStates(out)
}

// GetPortLayout: layout canónico desde /etc/board.json (estático; lo cachea
// el live). WAN normalizado a id 'wan'.
func (c *OpenWrtClient) GetPortLayout() ([]PortLayout, error) {
	out, err := c.pool.Run(c.Host, probe.CmdBoardJSON, 0)
	if err != nil {
		return nil, err
	}
	return parsePortLayout(out)
}

// parsePortLayout parsea board.json → [{id, name, label, role}].
func parsePortLayout(out string) ([]PortLayout, error) {
	return probe.ParsePortLayout(out)
}

// GetEthPorts: layout + estado /sys; AP en bridge re-etiqueta wan→LAN N+1;
// fallback heurístico sin config. rates = contadores por iface (#305, de
// GetNetDev; nil = sin stats). Devuelve []EthPort listo para el detalle.
func (c *OpenWrtClient) GetEthPorts(layout []PortLayout, rates map[string]probe.IfRate, uplink string) []EthPort {
	states := c.GetPortStates()
	members := map[string]bool{}
	if len(layout) > 0 {
		// Miembros del bridge: si "wan" está en br-lan, este router es un AP
		brif, _ := c.pool.Run(c.Host, probe.CmdBrifMembers, 0)
		for _, l := range strings.Split(strings.TrimSpace(brif), "\n") {
			if l != "" {
				members[l] = true
			}
		}
	}
	return ethPortsToAdapter(probe.BuildEthPorts(layout, states, members, rates, uplink))
}

// ethPortsToAdapter convierte el shape compartido al EthPort del contrato.
func ethPortsToAdapter(in []probe.EthPort) []EthPort {
	f := func(v *float64) float64 {
		if v == nil {
			return 0
		}
		return *v
	}
	out := make([]EthPort, 0, len(in))
	for _, p := range in {
		ep := EthPort{ID: p.ID, Label: p.Label, Up: p.Up, Iface: p.Iface,
			RxBytes: p.RxBytes, TxBytes: p.TxBytes, RxErrs: p.RxErrs, TxErrs: p.TxErrs,
			RxBps: f(p.RxBps), TxBps: f(p.TxBps)}
		if p.Up {
			ep.Speed = p.Speed
		}
		if p.Sfp != nil {
			ep.Sfp = &SfpInfo{
				Temperature: p.Sfp.Temperature, Voltage: p.Sfp.Voltage,
				TxPower: p.Sfp.TxPower, RxPower: p.Sfp.RxPower,
				Vendor: p.Sfp.Vendor, PartNumber: p.Sfp.PartNumber,
				Present: p.Sfp.Present,
			}
		}
		out = append(out, ep)
	}
	return out
}

// naturalLess ordena lan2 < lan10 (localeCompare numeric del JS).
func naturalLess(a, b string) bool {
	return probe.NaturalLess(a, b)
}

// GetBridgeFdb: MAC aprendida → puerto (brctl showmacs + port_no).
// Devuelve nil en error para que el anti-parpadeo de pollRouter conserve la
// última lista buena en vez de sustituirla por un FDB vacío (#694).
func (c *OpenWrtClient) GetBridgeFdb() map[macaddr.MAC]string {
	out, err := c.pool.Run(c.Host, probe.CmdBridgeFDB, 0)
	if err != nil {
		return nil
	}
	return parseMACMap("openwrt.fdb", parseBridgeFdb(out))
}

// parseBridgeFdb parsea la salida ==PORTS==/==MACS== del JS.
func parseBridgeFdb(out string) map[string]string {
	return probe.ParseBridgeFdb(out)
}

// GetBridgeMac: MAC del bridge br-lan (para reconocer uplinks).
func (c *OpenWrtClient) GetBridgeMac() macaddr.MAC {
	out, err := c.pool.Run(c.Host, probe.CmdBridgeMAC, 0)
	if err != nil {
		return macaddr.MAC{}
	}
	m, _ := macaddr.ParseOrWarn(macWarn, "openwrt.bridge_mac", strings.TrimSpace(out))
	return m
}

// GetLuCILabels: etiquetas de puertos/VLANs de LuCI (issue #258), si el
// router las define en /etc/config/luci. Best-effort: fichero sin secciones
// → nil.
func (c *OpenWrtClient) GetLuCILabels() *probe.LuCILabels {
	out, err := c.pool.Run(c.Host, probe.CmdLuCILabels, 0)
	if err != nil {
		return nil
	}
	return probe.ParseLuCILabels(out)
}

// GetBridgeVlans: VLANs del bridge (issue #315). La salida del kernel se
// fusiona con la configuración (#1757): un router que segmenta con
// subinterfaces 802.1Q contesta con todos los puertos en la VLAN 1 y las
// VLANs reales solo están en `uci show network`. nil si ninguna de las dos
// fuentes dice nada.
func (c *OpenWrtClient) GetBridgeVlans() []probe.VlanPort {
	var kernel []probe.VlanPort
	if out, err := c.pool.Run(c.Host, probe.CmdBridgeVlan, 0); err == nil {
		kernel = probe.ParseBridgeVlan(out)
	}
	var declared []probe.VlanPort
	if out, err := c.pool.Run(c.Host, probe.CmdUciBridgeVlan, 0); err == nil {
		declared = probe.MergeVlanPorts(probe.ParseUciBridgeVlans(out), probe.ParseUciNetworkVlans(out))
	}
	ports := probe.MergeVlanPorts(kernel, declared)
	if len(ports) == 0 {
		return nil
	}
	return ports
}

// ---------------------------------------------------------------------------
// Radios WiFi
// ---------------------------------------------------------------------------

// parseRadios: líneas "freq|ch|ht|tx|n" agregadas por banda (suma clientes).
func parseRadios(out string) []Radio {
	return radiosToAdapter(probe.ParseRadios(out))
}

// radiosToAdapter convierte el shape compartido al Radio del contrato.
func radiosToAdapter(in []probe.Radio) []Radio {
	out := make([]Radio, 0, len(in))
	for _, r := range in {
		bssid, _ := macaddr.ParseOrWarn(macWarn, "openwrt.radio_bssid", r.BSSID)
		out = append(out, Radio{Name: r.Name, Channel: r.Channel,
			WidthMhz: r.WidthMhz, PowerDbm: r.PowerDbm, Clients: r.Clients,
			NoiseDbm: r.NoiseDbm, BSSID: bssid})
	}
	return out
}

// GetArp devuelve la tabla ARP del equipo (MAC→IP, #377). Fuente barata
// para resolver IPs cuando el DHCP no es local.
//
// Reads `ip neigh` so the state of each entry comes with it, and returns the
// MACs the kernel remembers without confirming (stale): their address is
// still usable, but they are not evidence that the host is connected. Falls
// back to /proc/net/arp, where no state is available and nothing is stale.
// GetArp devuelve además MAC -> interfaz (#1485): con esa columna el poller
// distingue el ARP del puerto WAN (primer salto del enlace) del de la LAN.
func (c *OpenWrtClient) GetArp() (arp map[macaddr.MAC]string, stale map[macaddr.MAC]bool, devs map[macaddr.MAC]string) {
	// #2110: despertar las subredes que la unidad enruta antes de leer la
	// tabla, para que la misma lectura vea lo que el barrido confirmó.
	c.scanPresence()
	if out, err := c.pool.Run(c.Host, probe.CmdIpNeigh, 0); err == nil {
		if m, st := probe.ParseIPNeigh(out); len(m) > 0 {
			// #2073: la misma comprobacion activa que hace el agente, pero
			// lanzada desde la unidad (esta en la subred; el servidor puede
			// no estarlo). Un host cableado con IP estatica que lleva rato en
			// silencio deja el ARP en STALE sin estar apagado.
			due := c.stalePingDue()
			freshSrc := out
			if fresh, ok := c.recheckStaleNeighbours(m, st, due); ok {
				freshSrc = fresh
			}
			// #2109: el mismo recheck sobre NDP. Un host solo-IPv6 no tiene
			// entrada en `ip -4 neigh`, así que solo esta pasada lo confirma.
			// #2200: la interfaz confirmada viaja con la pareja, o un vecino
			// IPv6 de la boca WAN no se puede marcar como lado WAN.
			rawDevs := probe.ParseIPNeighDevs(freshSrc)
			v6, v6devs, ok := c.recheckStaleNeighbours6(due)
			if ok {
				for mac, ip := range v6 {
					if _, has := m[mac]; !has {
						m[mac] = ip
					}
					delete(st, mac)
					if _, has := rawDevs[mac]; !has {
						if d := v6devs[mac]; d != "" {
							rawDevs[mac] = d
						}
					}
				}
			}
			return parseMACMap("openwrt.arp", m), parseMACMap("openwrt.arp_stale", st), parseMACMap("openwrt.arp_devs", rawDevs)
		}
	}
	out, err := c.pool.Run(c.Host, probe.CmdProcArp, 0)
	if err != nil {
		return nil, nil, nil
	}
	return parseMACMap("openwrt.arp", probe.ParseArp(out)), nil, parseMACMap("openwrt.arp_devs", probe.ParseArpDevs(out))
}

// recheckStaleNeighbours (#2073): un ping corto por cada vecino STALE, en
// paralelo y desde la unidad, y una relectura de `ip neigh`. El kernel pasa a
// REACHABLE la entrada cuya respuesta ARP llega, asi que lo confirmado es la
// pareja IP-MAC. Devuelve la relectura y si se llego a hacer. Best effort.
// stalePingDue decide si toca ronda y marca el sello. Un sello para v4 y v6:
// la ronda no debe pagar dos veces el throttle ni dejar la pasada v6 sin turno
// por haberlo gastado la v4.
func (c *OpenWrtClient) stalePingDue() bool {
	c.stalePingMu.Lock()
	defer c.stalePingMu.Unlock()
	if !c.stalePingAt.IsZero() && time.Since(c.stalePingAt) < probe.StalePingInterval {
		return false
	}
	c.stalePingAt = time.Now()
	return true
}

func (c *OpenWrtClient) recheckStaleNeighbours(arp map[string]string, stale map[string]bool, due bool) (string, bool) {
	if c.pool == nil || len(stale) == 0 || !due {
		return "", false
	}
	ips := probe.StalePingTargets(arp, stale)
	if len(ips) == 0 {
		return "", false
	}
	var cmd strings.Builder
	for _, ip := range ips {
		cmd.WriteString("ping -c 1 -W 1 ")
		cmd.WriteString(ip)
		cmd.WriteString(" >/dev/null 2>&1 & ")
	}
	cmd.WriteString("wait")
	if _, err := c.pool.Run(c.Host, cmd.String(), probe.StalePingTimeout+2*time.Second); err != nil {
		return "", false
	}
	out, err := c.pool.Run(c.Host, probe.CmdIpNeigh, 0)
	if err != nil || out == "" {
		return "", false
	}
	fresh, stillStale := probe.ParseIPNeigh(out)
	for mac := range stale {
		if stillStale[mac] {
			continue
		}
		if ip := fresh[mac]; ip != "" {
			arp[mac] = ip
		}
		delete(stale, mac)
	}
	return out, true
}

// presenceScanDue: una ronda cada 5 minutos por unidad, compartida por todas
// las subredes.
func (c *OpenWrtClient) presenceScanDue() bool {
	c.presenceMu.Lock()
	defer c.presenceMu.Unlock()
	if !c.presenceAt.IsZero() && time.Since(c.presenceAt) < probe.PresenceScanInterval {
		return false
	}
	c.presenceAt = time.Now()
	return true
}

// scanPresence (#2110) por SSH: en una unidad sin agente no hay forma de
// mandar un datagrama que fuerce el ARP, así que el barrido va con `ping`, que
// en busybox está siempre. Cubre lo mismo salvo hosts que filtren ICMP; el
// agente, cuando está, usa UDP y sí despierta el ARP.
//
// Mismas reglas: solo unidades que enrutan (forwarding y más de una subred),
// o `NETPULSE_PRESENCE_SCAN=on`, como mucho una /24 por subred y en tandas de
// 32 para no lanzar 254 procesos a la vez en un router.
func (c *OpenWrtClient) scanPresence() {
	if c.pool == nil || !c.presenceScanDue() {
		return
	}
	if _, off := probe.PresenceScanEnabled(); off {
		return
	}
	forced, _ := probe.PresenceScanEnabled()
	out, err := c.pool.Run(c.Host, "ip -4 -o addr show scope global 2>/dev/null", 0)
	if err != nil || out == "" {
		return
	}
	subnets := probe.ParseGlobalIPv4Prefixes(out)
	if !forced {
		if len(subnets) < 2 {
			return
		}
		fwd, err := c.pool.Run(c.Host, "cat /proc/sys/net/ipv4/ip_forward 2>/dev/null", 0)
		if err != nil || strings.TrimSpace(fwd) != "1" {
			return
		}
	}
	if len(subnets) > 8 {
		subnets = subnets[:8]
	}
	var script strings.Builder
	for _, pf := range subnets {
		hosts := probe.HostAddrs(pf, probe.PresenceScanMaxHosts)
		for i := 0; i < len(hosts); i += 32 {
			end := i + 32
			if end > len(hosts) {
				end = len(hosts)
			}
			script.WriteString("for ip in ")
			script.WriteString(strings.Join(hosts[i:end], " "))
			script.WriteString("; do ping -c 1 -W 1 \"$ip\" >/dev/null 2>&1 & done; wait; ")
		}
	}
	if script.Len() == 0 {
		return
	}
	_, _ = c.pool.Run(c.Host, script.String(), 90*time.Second)
}

// recheckStaleNeighbours6 (#2109): la pasada NDP por SSH, desde la unidad.
// Mismo tope y mismo throttle que la v4. `ip -6 neigh` declara la interfaz de
// cada entrada, y una link-local necesita `-I` para alcanzarse. Devuelve
// MAC → dirección confirmada; best effort.
func (c *OpenWrtClient) recheckStaleNeighbours6(due bool) (map[string]string, map[string]string, bool) {
	if c.pool == nil || !due {
		return nil, nil, false
	}
	out, err := c.pool.Run(c.Host, probe.CmdIpNeigh6, 0)
	if err != nil || out == "" {
		return nil, nil, false
	}
	arp, stale := probe.ParseIPNeigh(out)
	if len(stale) == 0 {
		return nil, nil, false
	}
	devs := probe.ParseIPNeighDevsAll(out)
	macs := make([]string, 0, len(stale))
	for mac := range stale {
		macs = append(macs, mac)
	}
	sort.Strings(macs)
	var cmd strings.Builder
	n := 0
	for _, mac := range macs {
		ip := arp[mac]
		if net.ParseIP(ip) == nil {
			continue
		}
		cmd.WriteString(probe.StalePing6Command(ip, devs[mac]))
		cmd.WriteString(" & ")
		n++
		if n >= probe.StalePingMax {
			break
		}
	}
	if n == 0 {
		return nil, nil, false
	}
	cmd.WriteString("wait")
	if _, err := c.pool.Run(c.Host, cmd.String(), probe.StalePingTimeout+2*time.Second); err != nil {
		return nil, nil, false
	}
	freshOut, err := c.pool.Run(c.Host, probe.CmdIpNeigh6, 0)
	if err != nil || freshOut == "" {
		return nil, nil, false
	}
	fresh, stillStale := probe.ParseIPNeigh(freshOut)
	freshDevs := probe.ParseIPNeighDevs(freshOut)
	confirmed := map[string]string{}
	confirmedDevs := map[string]string{}
	for _, mac := range macs {
		if stillStale[mac] {
			continue
		}
		if ip := fresh[mac]; ip != "" {
			confirmed[mac] = ip
			if d := freshDevs[mac]; d != "" {
				confirmedDevs[mac] = d
			}
		}
	}
	return confirmed, confirmedDevs, len(confirmed) > 0
}

// GetNetworks: redes logicas que la unidad declara en UCI (#1889). Es la
// misma lectura que alimenta las VLANs, asi que una unidad por SSH tambien
// tiene la vista de redes; lo que no tiene son los contadores por interfaz.
// nil si no hay datos, para que el anti-parpadeo conserve la ultima lista.
func (c *OpenWrtClient) GetNetworks() []probe.UciNetwork {
	out, err := c.pool.Run(c.Host, probe.CmdUciBridgeVlan, 0)
	if err != nil {
		return nil
	}
	nets := probe.ParseUciNetworks(out)
	if len(nets) == 0 {
		return nil
	}
	return nets
}
