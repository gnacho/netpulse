// Package roamevents — ingestión y persistencia continua de eventos de
// hostapd/DAWN para la pestaña Eventos de /roaming (Fase 14.5).
//
// El feed viene de `logread` en cada router con SSH. Una goroutine dedicada
// (Collector) corre cada 60s, hace SSH `logread | grep -E 'AP-STA-CONNECTED|
// AP-STA-DISCONNECTED|IEEE 802.11: (dis)associated|dawn:|usteer:'` por router,
// parsea cada línea a un RoamEvent y lo inserta con INSERT OR IGNORE (dedup
// por content_hash). El formato IEEE 802.11 cubre wpad-mbedtls, que no emite
// AP-STA-* (#1038).
//
// Solo se ingestan 3 tipos de eventos: connected, disconnected, dawn_decision.
// BEACON-REQ/RESP se descartan (90% del ruido, valor bajo sin contexto FT).
package roamevents

import (
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/roamcfg"
)

// Tipo de evento roaming.
const (
	TypeConnected    = "connected"
	TypeDisconnected = "disconnected"
	TypeDawnDecision = "dawn_decision"
)

// Event es una fila de roam_events (entrada del feed).
type Event struct {
	ID       int64       `json:"id"`
	TsMs     int64       `json:"ts_ms"`
	RouterID string      `json:"router_id"`
	Type     string      `json:"type"`
	MAC      macaddr.MAC `json:"mac,omitzero"`
	Iface    string      `json:"iface,omitempty"`
	// Ap (#2570): BSSID del AP del router al que se conectó la estación,
	// cuando la fuente lo dice. Vacío en el colector hostapd y en los eventos
	// de antes de este campo.
	Ap     string `json:"ap,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// RouterHost resuelve router_id → host para que el Collector haga SSH.
// Se inyecta desde Live para no acoplar roamevents al adapter.
type RouterHost struct {
	ID   string
	Host string
	// Addr: host:puerto SSH de la unidad. Vacío = Host en el 22.
	Addr      string
	Name      string
	AgentOnly bool
	// Type distingue las unidades que corren logread (OpenWrt y GL.iNet) de
	// las que solo hablan SNMP o publican por su cuenta (#1944).
	Type string
	// Disabled (#1085): unidad pausada, sin sondeo.
	Disabled bool
}

// Eligible: solo se abre SSH en unidades que puedan tener el log de hostapd,
// DAWN o usteer. Un managed-switch o un external solo tienen SNMP y el dial
// acaba en handshake fallido cada ciclo (#1944).
func (h RouterHost) Eligible() bool {
	if h.Host == "" || h.AgentOnly || h.Disabled {
		return false
	}
	switch h.Type {
	case "", "openwrt", "glinet":
		return true
	default:
		return false
	}
}

// Runner es la abstracción de SSH (satisfecha por *sshpool.Pool).
type Runner interface {
	Run(host, cmd string, timeout time.Duration) (string, error)
}

// Collector coordina la ingesta continua de eventos.
type Collector struct {
	db     *sql.DB
	runner Runner
	hosts  func() []RouterHost
	stop   chan struct{}
	wg     sync.WaitGroup
}

// NewCollector construye un Collector. `hosts` se llama en cada ciclo para
// obtener la lista actual de routers (permite alta/baja en caliente).
func NewCollector(db *sql.DB, runner Runner, hosts func() []RouterHost) *Collector {
	return &Collector{db: db, runner: runner, hosts: hosts, stop: make(chan struct{})}
}

// Start lanza la goroutine del ciclo de ingesta (cada 60s).
func (c *Collector) Start() {
	c.wg.Add(1)
	go c.loop()
}

// Stop detiene el ciclo y espera a la goroutine.
func (c *Collector) Stop() {
	close(c.stop)
	c.wg.Wait()
}

func (c *Collector) loop() {
	defer c.wg.Done()
	// Primer ciclo casi inmediato para no esperar en arranque.
	c.tick()
	var lastRun time.Time
	// Ticker fino (15 s): la cadencia efectiva sale del kv
	// roam.collect.interval_sec (#907), releído en cada vuelta para que el
	// cambio de ajuste aplique sin reiniciar el servidor.
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-c.stop:
			return
		case now := <-t.C:
			if now.Sub(lastRun) < time.Duration(roamcfg.CollectIntervalSec(c.db))*time.Second {
				continue
			}
			lastRun = now
			c.tick()
		}
	}
}

func (c *Collector) tick() {
	hosts := c.hosts()
	if len(hosts) == 0 {
		return
	}
	for _, h := range hosts {
		if !h.Eligible() {
			continue
		}
		select {
		case <-c.stop:
			return
		default:
		}
		c.collectRouter(h)
	}
}

func (c *Collector) collectRouter(h RouterHost) {
	// grep extiende el set a futuro (eventos FT, etc.) sin tocar el binario.
	// "IEEE 802.11: (dis)associated" cubre el formato de wpad-mbedtls que
	// no emite AP-STA-CONNECTED/DISCONNECTED (#1038).
	cmd := "logread 2>/dev/null | grep -E 'AP-STA-CONNECTED|AP-STA-DISCONNECTED|IEEE 802\\.11: associated|IEEE 802\\.11: disassociated|dawn:|usteer:' | tail -100"
	addr := h.Addr
	if addr == "" {
		addr = h.Host
	}
	out, err := c.runner.Run(addr, cmd, 8*time.Second)
	if err != nil {
		return
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		ev, ok := ParseLogreadLine(line, h.ID)
		if !ok {
			continue
		}
		InsertEvent(c.db, ev)
	}
}

// InsertEvent inserta un evento con dedup por content_hash. No falla el
// ciclo si el insert choca con el UNIQUE (caso normal: mismo evento en
// varios ciclos de logread).
func InsertEvent(db *sql.DB, ev Event) error {
	hash := contentHash(ev)
	_, err := db.Exec(
		`INSERT OR IGNORE INTO roam_events (ts_ms, router_id, type, mac, iface, ap, detail, content_hash)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.TsMs, ev.RouterID, ev.Type, ev.MAC, ev.Iface, ev.Ap, ev.Detail, hash,
	)
	return err
}

// csvValues divide una lista separada por comas en valores recortados no
// vacíos (#1127: filtros multi-select de la vista de eventos).
func csvValues(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if v := strings.TrimSpace(p); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// placeholders devuelve "?,?,?" con n marcadores.
func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// contentHash calcula el hash de dedup: minute + router + type + mac + iface
// + ap. Granularidad minuto: dos eventos idénticos en el mismo minuto = dup.
// Con ap, un cambio de AP dentro del mismo router en el mismo minuto no se
// come el segundo evento (#2570).
func contentHash(ev Event) string {
	minute := ev.TsMs / 60_000
	h := sha1.New()
	fmt.Fprintf(h, "%d|%s|%s|%s|%s|%s", minute, ev.RouterID, ev.Type, ev.MAC, ev.Iface, ev.Ap)
	return hex.EncodeToString(h.Sum(nil))
}

// ListEvents lee eventos desde SQLite ordenados por ts DESC. Filtros opcionales.
func ListEvents(db *sql.DB, limit int, sinceMs int64, routerID, eventType string, macs []macaddr.MAC) ([]Event, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	q := "SELECT id, ts_ms, router_id, type, COALESCE(mac,''), COALESCE(iface,''), COALESCE(ap,''), COALESCE(detail,'') FROM roam_events WHERE ts_ms >= ?"
	args := []any{sinceMs}
	// #1127: router y mac aceptan filtros multi-select: OR dentro del filtro,
	// AND entre filtros.
	if ids := csvValues(routerID); len(ids) > 0 {
		q += " AND router_id IN (" + placeholders(len(ids)) + ")"
		for _, id := range ids {
			args = append(args, id)
		}
	}
	if len(macs) > 0 {
		q += " AND mac IN (" + placeholders(len(macs)) + ")"
		for _, m := range macs {
			args = append(args, m)
		}
	}
	if eventType != "" {
		q += " AND type = ?"
		args = append(args, eventType)
	}
	// #1097: ts_ms tiene precisión de segundo en los logs de OpenWrt (sin
	// millis) y eventos del mismo segundo quedaban en orden arbitrario. El
	// id autoincrement preserva el orden de inserción (== orden del log).
	q += " ORDER BY ts_ms DESC, id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var ev Event
		if err := rows.Scan(&ev.ID, &ev.TsMs, &ev.RouterID, &ev.Type, &ev.MAC, &ev.Iface, &ev.Ap, &ev.Detail); err != nil {
			continue
		}
		out = append(out, ev)
	}
	return out, nil
}

// --- Parser -------------------------------------------------------------

// logread usa formato syslog: "Sat Aug  8 19:21:45 2026 daemon.notice hostapd: wlan0: AP-STA-CONNECTED wlan0 04:95:e6:76:55:a1"
// El año puede faltar en algunos sistemas; asumimos el año actual.
//
// Regex principal: captura timestamp + resto. Las sub-regex descomponen
// hostapd y dawn por separado porque su estructura es muy distinta.
var (
	// syslog formato completo: "Sat Aug  8 19:21:45 2026 daemon.notice hostapd: <resto>".
	// Weekday opcional (algunos sistemas lo omiten). Múltiples espacios
	// entre día y mes en logread de OpenWrt (alineación).
	syslogRe = regexp.MustCompile(`^(?:\w{3}\s+)?(\w{3})\s+(\d+)\s+(\d{2}):(\d{2}):(\d{2})\s+\d{4}\s+(?:daemon|user)\.\w+\s+(\w+):\s+(.+)$`)
	// Variante sin año: "Sat Aug  8 19:21:45 daemon.notice hostapd: <resto>".
	syslogNoYearRe = regexp.MustCompile(`^(?:\w{3}\s+)?(\w{3})\s+(\d+)\s+(\d{2}):(\d{2}):(\d{2})\s+(?:daemon|user)\.\w+\s+(\w+):\s+(.+)$`)

	// hostapd: variantes reales observadas en OpenWrt:
	//   "wlan0: AP-STA-CONNECTED 04:95:e6:76:55:a1"            (iface una vez, la más común)
	//   "wlan0: AP-STA-CONNECTED wlan0 04:95:e6:76:55:a1"      (iface repetida)
	//   "wlan0: AP-STA-CONNECTED 04:95:e6:76:55:a1 (wpa2_psk)" (sufijo de motivo)
	//   "wlan0: AP-STA-DISCONNECTED 04:95:e6:76:55:a1 reason=3" (sufijo reason)
	// La iface interior es opcional y el sufijo lo ignora la MAC con \b (#908:
	// la variante de iface única no casaba con ninguna regex y los CONNECTED
	// desaparecían del feed de eventos).
	hostapdRe = regexp.MustCompile(`^(\S+):\s+AP-STA-(CONNECTED|DISCONNECTED)\s+(?:(\S+)\s+)?([0-9a-fA-F:]{17})\b`)
	// hostapd sin prefijo de iface: "AP-STA-CONNECTED <mac>"
	hostapdConnShortRe = regexp.MustCompile(`^AP-STA-(CONNECTED|DISCONNECTED)\s+([0-9a-fA-F:]{17})`)

	// hostapd formato wpad-mbedtls (#1038): no emite AP-STA-* sino
	//   "phy1-ap0: STA <mac> IEEE 802.11: associated (aid 1)"
	//   "phy1-ap0: STA <mac> IEEE 802.11: disassociated"
	//   "phy1-ap0: STA <mac> IEEE 802.11: disassociated due to inactivity"
	// El sufijo (aid N / due to inactivity) lo tolera el \b final.
	hostapdAssocRe = regexp.MustCompile(`^(\S+):\s+STA\s+([0-9a-fA-F:]{17})\s+IEEE 802\.11:\s+(dis)?associated\b`)

	// dawn: "Client / BSSID = <mac> / <bssid>: <action>"
	dawnClientRe = regexp.MustCompile(`Client\s*/\s*BSSID\s*=\s*([0-9a-fA-F:]{17})\s*/\s*([0-9a-fA-F:]{17}):\s*(.+)`)

	// usteer: "station <mac> connected to node <node>" /
	//         "station <mac> disconnected from node <node>"
	usteerStationRe = regexp.MustCompile(`station\s+([0-9a-fA-F:]{17})\s+(connected to|disconnected from)\s+node\s+(\S+)`)
)

// ParseLogreadLine intenta parsear una línea de logread a un Event.
// Devuelve (event, true) si casa; (zero, false) si no casa ningún tipo
// reconocido. routerID se inyecta desde el caller (no está en la línea).
//
// El timestamp se interpreta en la zona horaria local del servidor (los
// routers usan NTP sincronizado a la misma hora).
func ParseLogreadLine(line, routerID string) (Event, bool) {
	var mon, day, hh, mm, ss, prog, rest string
	m := syslogRe.FindStringSubmatch(line)
	if m == nil {
		m = syslogNoYearRe.FindStringSubmatch(line)
	}
	if m == nil {
		return Event{}, false
	}
	mon, day, hh, mm, ss, prog, rest = m[1], m[2], m[3], m[4], m[5], m[6], m[7]
	ts := parseSyslogTime(mon, day, hh, mm, ss)
	if ts == 0 {
		return Event{}, false
	}

	var ev Event
	var ok bool
	switch prog {
	case "hostapd":
		ev, ok = parseHostapd(rest, routerID, ts)
	case "dawn":
		ev, ok = parseDawn(rest, routerID, ts)
	case "usteer":
		ev, ok = parseUsteer(rest, routerID, ts)
	default:
		return Event{}, false
	}
	if !ok {
		return Event{}, false
	}
	return ev, true
}

func parseHostapd(rest, routerID string, ts int64) (Event, bool) {
	// Caso general (iface opcional repetida + sufijos de motivo tolerados).
	if m := hostapdRe.FindStringSubmatch(rest); m != nil {
		iface := m[1]
		mac, err := macaddr.Parse(m[4])
		if err != nil {
			return Event{}, false
		}
		typ := TypeConnected
		if m[2] == "DISCONNECTED" {
			typ = TypeDisconnected
		}
		return Event{TsMs: ts, RouterID: routerID, Type: typ, MAC: mac, Iface: iface}, true
	}
	// Caso corto: "AP-STA-CONNECTED 04:95:..."
	if m := hostapdConnShortRe.FindStringSubmatch(rest); m != nil {
		mac, err := macaddr.Parse(m[2])
		if err != nil {
			return Event{}, false
		}
		typ := TypeConnected
		if m[1] == "DISCONNECTED" {
			typ = TypeDisconnected
		}
		return Event{TsMs: ts, RouterID: routerID, Type: typ, MAC: mac}, true
	}
	// Caso wpad-mbedtls (#1038): "phy1-ap0: STA <mac> IEEE 802.11: associated (aid 1)"
	if m := hostapdAssocRe.FindStringSubmatch(rest); m != nil {
		iface := m[1]
		mac, err := macaddr.Parse(m[2])
		if err != nil {
			return Event{}, false
		}
		typ := TypeConnected
		if m[3] == "dis" {
			typ = TypeDisconnected
		}
		return Event{TsMs: ts, RouterID: routerID, Type: typ, MAC: mac, Iface: iface}, true
	}
	return Event{}, false
}

func parseDawn(rest, routerID string, ts int64) (Event, bool) {
	if m := dawnClientRe.FindStringSubmatch(rest); m != nil {
		mac, err := macaddr.Parse(m[1])
		if err != nil {
			return Event{}, false
		}
		bssid := m[2]
		action := strings.TrimSpace(m[3])
		return Event{
			TsMs: ts, RouterID: routerID, Type: TypeDawnDecision, MAC: mac,
			Detail: fmt.Sprintf("BSSID %s: %s", bssid, action),
		}, true
	}
	return Event{}, false
}

// parseUsteer parsea las líneas de usteer: "station <mac> connected to node
// <node>" o "station <mac> disconnected from node <node>". Mapea a
// connected/disconnected (mismos tipos que hostapd).
func parseUsteer(rest, routerID string, ts int64) (Event, bool) {
	if m := usteerStationRe.FindStringSubmatch(rest); m != nil {
		mac, err := macaddr.Parse(m[1])
		if err != nil {
			return Event{}, false
		}
		typ := TypeConnected
		if m[2] == "disconnected from" {
			typ = TypeDisconnected
		}
		return Event{TsMs: ts, RouterID: routerID, Type: typ, MAC: mac, Detail: "node " + m[3]}, true
	}
	return Event{}, false
}

var months = map[string]int{
	"Jan": 1, "Feb": 2, "Mar": 3, "Apr": 4, "May": 5, "Jun": 6,
	"Jul": 7, "Aug": 8, "Sep": 9, "Oct": 10, "Nov": 11, "Dec": 12,
}

// parseSyslogTime convierte "Aug 8 19:21:45" → epoch ms (asumiendo año actual).
// Devuelve 0 si el mes no se reconoce.
func parseSyslogTime(mon, day, hh, mm, ss string) int64 {
	return parseSyslogTimeAt(mon, day, hh, mm, ss, time.Now())
}

// parseSyslogTimeAt es parseSyslogTime con un "ahora" explícito, para poder
// probar el salto de año sin depender de la fecha en que corra el test.
func parseSyslogTimeAt(mon, day, hh, mm, ss string, now time.Time) int64 {
	month, ok := months[mon]
	if !ok {
		return 0
	}
	d, _ := strconv.Atoi(day)
	h, _ := strconv.Atoi(hh)
	mi, _ := strconv.Atoi(mm)
	s, _ := strconv.Atoi(ss)
	t := time.Date(now.Year(), time.Month(month), d, h, mi, s, 0, time.Local)
	// Si la fecha parseada es más de 1 día en el futuro, probablemente el
	// evento fue del año pasado (28 dic parseado en enero).
	if t.After(now.Add(24 * time.Hour)) {
		t = t.AddDate(-1, 0, 0)
	}
	return t.UnixMilli()
}

// Ping mantiene el import del paquete context aunque todavía no se use.
// (Lo necesitará un futuro refactor a ctx-aware en el Runner.)
var _ = context.Background
