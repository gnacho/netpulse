// rtlconsole.go — #639: sondeo HTTP de la consola de switches RTLPlayground
// (Keephome KP-9000 con firmware FreeSwitchOS/RTLPlayground) para poblar
// firmware + uptime en routers cuyo agente es external (beacon UDP, #291).
//
// El datagrama del beacon no puede crecer (el banco de código del 8051 está
// lleno), así que el server consulta la consola web del propio switch con
// cadencia lenta. La web sirve UNA petición a la vez (uIP/8051), por eso el
// poll es serial por switch y nunca en paralelo (InFlight).
//
// El resultado se cachea por slug con {firmware, bootUnix}: a partir del
// bootUnix el uptime se deriva del reloj del server entre polls (no hace
// falta re-consultar cada 30 s), y el poll solo re-sincroniza bootUnix con
// la cadencia configurada (NETPULSE_RTL_POLL_S, default 300).
package httpapi

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
)

// rtlConsoleEntry: resultado del último poll OK de la consola del switch.
type rtlConsoleEntry struct {
	Firmware  string    // sw_ver de /information.json ("v0.1.0-e1fa080-dirty")
	Model     string    // hw_ver ("keepLink KP-9000-9XHML-X V3.1")
	MAC       string    // mac_address (la que el switch usa en runtime)
	Hostname  string    // hostname configurado en el firmware (#2356)
	BeaconFw  string    // fw del último datagrama de beacon (#2361, sin sondeo)
	BootUnix  time.Time // now - uptimeSec del poll; el uptime se deriva de aquí
	PolledAt  time.Time // cuándo se hizo el poll (para la cadencia)
	InFlight  bool      // hay un poll en curso (serial por slug)
	FailedAt  time.Time // último fallo (backoff para no martillear un host no-RTL)
	FailCount int
}

// rtlConsoleInfo es la respuesta de /information.json del firmware (solo los
// campos que necesitamos; el JSON tiene más).
type rtlConsoleInfo struct {
	SwVer    string `json:"sw_ver"`
	HwVer    string `json:"hw_ver"`
	Mac      string `json:"mac_address"`
	Hostname string `json:"hostname"`
}

// rtlConsoleCache: estado del sondeo por slug. Protegido por su mutex.
type rtlConsoleCache struct {
	mu     sync.Mutex
	pass   string
	sec    int // cadencia en segundos
	byID   map[string]*rtlConsoleEntry
	paused map[string]bool // #2354: flasheo en curso, no sondear
	db     *sql.DB         // #2356: para adoptar el hostname del firmware
}

func newRtlConsoleCache(pass string, pollSec int) *rtlConsoleCache {
	if pollSec <= 0 {
		pollSec = 300
	}
	if pass == "" {
		pass = "1234"
	}
	return &rtlConsoleCache{pass: pass, sec: pollSec, byID: map[string]*rtlConsoleEntry{}, paused: map[string]bool{}}
}

// pause detiene el sondeo de un slug mientras se le está escribiendo el flash
// (#2354): la web del switch atiende una petición a la vez y un login del
// sondeo competiría con la subida.
func (c *rtlConsoleCache) pause(slug string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.paused == nil {
		c.paused = map[string]bool{}
	}
	c.paused[slug] = true
}

// resume reanuda el sondeo y fuerza un re-poll (tras un flash la versión y el
// uptime cacheados ya no valen).
func (c *rtlConsoleCache) resume(slug string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.paused != nil {
		delete(c.paused, slug)
	}
	if e := c.byID[slug]; e != nil {
		e.PolledAt = time.Time{}
	}
}

// cachedVersion devuelve la última versión conocida sin lanzar ningún poll.
// Prefiere el sondeo de la consola y, si no lo hay, usa el fw que trae el
// propio datagrama de beacon (#2361): el campo existe justo para no tener que
// entrar en la consola.
func (c *rtlConsoleCache) cachedVersion(slug string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.byID[slug]; e != nil {
		if e.Firmware != "" {
			return e.Firmware
		}
		return e.BeaconFw
	}
	return ""
}

// noteBeacon guarda lo que el datagrama ya trae (fw) sin tocar la red (#2361).
// No toca PolledAt a propósito: no es un sondeo y no debe frenar el del
// hostname ni finge datos que no se han leído de la consola.
func (c *rtlConsoleCache) noteBeacon(slug, fw string) {
	if fw == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.byID[slug]
	if e == nil {
		e = &rtlConsoleEntry{}
		c.byID[slug] = e
	}
	e.BeaconFw = fw
}

// lastPoll devuelve cuándo se completó el último sondeo correcto (cero si
// nunca), sin lanzar ninguno.
func (c *rtlConsoleCache) lastPoll(slug string) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.byID[slug]; e != nil {
		return e.PolledAt
	}
	return time.Time{}
}

// cachedHostname devuelve el hostname que el firmware reporta en su última
// respuesta de /information.json, sin lanzar ningún poll (#2356).
func (c *rtlConsoleCache) cachedHostname(slug string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.byID[slug]; e != nil {
		return e.Hostname
	}
	return ""
}

// snapshot devuelve la entrada cacheada para adjuntar System al payload del
// beacon. Si la entrada es vieja o no existe y no hay poll en curso, lanza el
// poll en background (no bloquea el handler del beacon). Devuelve nil hasta
// que el primer poll tenga éxito (el beacon de turno no lleva System).
func (c *rtlConsoleCache) snapshot(slug, host string) *rtlConsoleEntry {
	now := time.Now()
	c.mu.Lock()
	e := c.byID[slug]
	if e == nil {
		e = &rtlConsoleEntry{}
		c.byID[slug] = e
	}
	needPoll := e.Firmware == "" || now.Sub(e.PolledAt) >= time.Duration(c.sec)*time.Second
	// #2354: durante un flasheo no se sondea (la web sirve una petición a la
	// vez y el login del sondeo competiría con la subida).
	if c.paused[slug] {
		needPoll = false
	}
	// Backoff tras fallos: reintentar como mucho cada max(sec, 15 min) si el
	// host no habla el protocolo (login fallido), para no martillearlo.
	if needPoll && e.FailCount > 0 && now.Sub(e.FailedAt) < 15*time.Minute {
		needPoll = false
	}
	if needPoll && !e.InFlight {
		e.InFlight = true
		c.mu.Unlock()
		go c.poll(slug, host)
		c.mu.Lock()
	}
	// Copia bajo el lock: el caller lee los campos ya fuera del mutex y el
	// poll en background los puede estar escribiendo en paralelo (#1167).
	out := *e
	c.mu.Unlock()
	if out.Firmware == "" {
		return nil
	}
	return &out
}

// invalidate marca la entrada para re-poll inmediato (reboot detectado por el
// seq del beacon: el bootUnix cacheado ya no es válido).
func (c *rtlConsoleCache) invalidate(slug string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.byID[slug]; e != nil {
		e.PolledAt = time.Time{}
	}
}

// poll consulta la consola del switch (login + /information.json + /cmd time)
// y guarda el resultado. Serial por slug (InFlight) y con timeouts cortos:
// la web del firmware atiende una conexión cada vez.
func (c *rtlConsoleCache) poll(slug, host string) {
	entry, err := c.fetch(host)
	c.mu.Lock()
	e := c.byID[slug]
	if e == nil {
		e = &rtlConsoleEntry{}
		c.byID[slug] = e
	}
	e.InFlight = false
	if err != nil {
		e.FailCount++
		e.FailedAt = time.Now()
		c.mu.Unlock()
		log.Printf("[netpulse:rtl] poll %s (%s) failed: %v", slug, host, err)
		return
	}
	e.Firmware = entry.Firmware
	e.Model = entry.Model
	e.MAC = entry.MAC
	e.Hostname = entry.Hostname
	e.BootUnix = entry.BootUnix
	e.PolledAt = time.Now()
	e.FailCount = 0
	c.mu.Unlock()
	// #2356: el nombre que el operador puso en el firmware es mejor que el
	// slug, pero solo si el nombre de la fila sigue siendo el automático.
	applySwitchHostname(c.db, slug, entry.Hostname)
}

// applySwitchHostname adopta el hostname del firmware como nombre del switch
// (#2356). Solo escribe cuando la fila sigue con el nombre automático: vacío o
// igual al slug (el id). Un nombre puesto a mano por un operador no se toca
// nunca, y un hostname vacío o inservible no cambia nada. El UPDATE es
// condicional, así que repetirlo en cada poll no reescribe nada una vez
// adoptado.
// rtlHostnameKey recuerda qué hostname se adoptó por última vez para un
// switch (#2366). Sin ese dato no se puede distinguir "el nombre lo puso el
// firmware" de "lo puso un operador", y por tanto no se puede refrescar uno
// sin pisar el otro.
func rtlHostnameKey(slug string) string { return "rtl.hostname." + slug }

// storedSwitchHostname devuelve el último hostname adoptado ("" si no hay).
func storedSwitchHostname(db *sql.DB, slug string) string {
	if db == nil {
		return ""
	}
	var v string
	if err := db.QueryRow(`SELECT value FROM kv WHERE key = ?`, rtlHostnameKey(slug)).Scan(&v); err != nil {
		return ""
	}
	return v
}

// storesTrlsHostname guarda el hostname adoptado. Un error aquí solo cuesta un
// refresco de menos, así que se registra y se sigue.
func storeSwitchHostname(db *sql.DB, slug, name string) {
	if db == nil {
		return
	}
	if _, err := db.Exec(
		`INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		rtlHostnameKey(slug), name,
	); err != nil {
		log.Printf("[netpulse:rtl] remember hostname for %s failed: %v", slug, err)
	}
}

// applySwitchHostname adopta el hostname del firmware como nombre del switch
// (#2356) y lo recuerda para poder refrescarlo después (#2366). Nunca pisa un
// nombre que no sea automático ni el que el propio firmware puso antes: si un
// operador renombró la unidad, esta función no escribe nada.
func applySwitchHostname(db *sql.DB, slug, hostname string) {
	if db == nil {
		return
	}
	name := cleanSwitchHostname(hostname)
	if name == "" {
		return
	}
	var current string
	if err := db.QueryRow(
		`SELECT name FROM routers WHERE id = ? AND type = 'managed-switch'`, slug,
	).Scan(&current); err != nil {
		return
	}
	adopted := storedSwitchHostname(db, slug)
	auto := strings.TrimSpace(current) == "" || current == slug
	follows := adopted != "" && current == adopted
	if !auto && !follows {
		// Lo renombró una persona: no se toca, y no se recuerda nada nuevo.
		return
	}
	if current == name {
		storeSwitchHostname(db, slug, name)
		return
	}
	if _, err := db.Exec(
		`UPDATE routers SET name = ? WHERE id = ? AND type = 'managed-switch'`,
		name, slug,
	); err != nil {
		log.Printf("[netpulse:rtl] adopt hostname for %s failed: %v", slug, err)
		return
	}
	storeSwitchHostname(db, slug, name)
}

// cleanSwitchHostname normaliza el hostname que publica el firmware: sin
// espacios en los extremos, sin caracteres de control y con el límite de un
// nombre de host (63). Devuelve "" si no queda nada usable.
func cleanSwitchHostname(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	name := strings.TrimSpace(b.String())
	if runes := []rune(name); len(runes) > 63 {
		name = strings.TrimSpace(string(runes[:63]))
	}
	return name
}

// fetch hace login en la consola y lee /information.json (sw_ver/hw_ver) y el
// uptime por POST /cmd "time". Devuelve bootUnix = now - uptimeSec.
// switchHostnameRefresh es cada cuánto se vuelve a leer el hostname de un
// switch cuyo nombre ya se adoptó (#2366). Largo a propósito: el cambio se
// propaga en horas, no en minutos, y cada lectura es un login que tumba la
// sesión del operador en la consola.
const switchHostnameRefresh = 6 * time.Hour

// rtlConsoleBase construye la URL de la consola a partir del host de la fila.
// Variable para que los tests puedan apuntar a una consola falsa en un puerto
// efímero: en producción el firmware siempre escucha en el 80.
var rtlConsoleBase = func(host string) string { return "http://" + host }

func (c *rtlConsoleCache) fetch(host string) (*rtlConsoleEntry, error) {
	base := rtlConsoleBase(host)
	// No seguir el 302 del login (Location: index.html): necesitamos la
	// cookie del Set-Cookie y la respuesta es el propio redirect.
	client := &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// 1) login: POST /login pwd=<pass> → 302 + Set-Cookie: session=...
	form := url.Values{"pwd": {c.pass}}
	req, err := http.NewRequest(http.MethodPost, base+"/login", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	cookie := ""
	for _, ck := range resp.Cookies() {
		if ck.Name == "session" && ck.Value != "" {
			cookie = ck.Name + "=" + ck.Value
			break
		}
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound && resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("login HTTP %d", resp.StatusCode)
	}
	if cookie == "" {
		return nil, fmt.Errorf("login without session cookie")
	}

	// 2) /information.json → sw_ver + hw_ver
	infoReq, err := http.NewRequest(http.MethodGet, base+"/information.json", nil)
	if err != nil {
		return nil, err
	}
	infoReq.Header.Set("Cookie", cookie)
	infoResp, err := client.Do(infoReq)
	if err != nil {
		return nil, err
	}
	infoBody, _ := io.ReadAll(io.LimitReader(infoResp.Body, 4096))
	infoResp.Body.Close()
	if infoResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("information.json HTTP %d", infoResp.StatusCode)
	}
	var info rtlConsoleInfo
	if err := json.Unmarshal(infoBody, &info); err != nil {
		return nil, fmt.Errorf("invalid information.json: %w", err)
	}

	// 3) POST /cmd "time" → uptime en segundos (hex, p. ej. "0x00028e9d").
	// El firmware exige Content-Type en todo POST (sin él responde 404).
	cmdReq, err := http.NewRequest(http.MethodPost, base+"/cmd", strings.NewReader("time"))
	if err != nil {
		return nil, err
	}
	cmdReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	cmdReq.Header.Set("Cookie", cookie)
	cmdResp, err := client.Do(cmdReq)
	if err != nil {
		return nil, err
	}
	cmdBody, _ := io.ReadAll(io.LimitReader(cmdResp.Body, 256))
	cmdResp.Body.Close()
	if cmdResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("/cmd time HTTP %d", cmdResp.StatusCode)
	}
	entry := &rtlConsoleEntry{
		Firmware: info.SwVer, Model: info.HwVer, MAC: info.Mac,
		Hostname: cleanSwitchHostname(info.Hostname),
	}
	// El uptime es un extra, no un requisito (#2363): un switch sin NTP
	// responde "Time not synchronised" y ahí se perdía también el hostname y
	// la versión, que ya se habían leído. Sin uptime la entrada sigue siendo
	// válida, con BootUnix a cero.
	upSec, err := parseTimeUptime(string(cmdBody))
	if err != nil {
		log.Printf("[netpulse:rtl] %s: uptime unavailable (%v), keeping firmware and hostname", strings.TrimPrefix(base, "http://"), err)
		return entry, nil
	}
	entry.BootUnix = time.Now().Add(-time.Duration(upSec) * time.Second)
	return entry, nil
}

// parseTimeUptime extrae el uptime en segundos del cuerpo de POST /cmd time.
// Acepta los dos formatos del firmware RTLPlayground (#785):
//
//   - legado: un contador hex único ("0x00028e9d").
//   - nuevo (firmwares desde 2026-09-16): dos contadores en líneas o una
//     sola línea, "Tick counter: 0x…   Sec Counter: 0x…" — el uptime es el
//     Sec Counter (el Tick counter es un reloj distinto, no segundos).
func parseTimeUptime(body string) (uint64, error) {
	s := strings.TrimSpace(body)
	// Formato nuevo: localizar "Sec Counter:" y parsear el hex que sigue.
	if i := strings.Index(s, "Sec Counter:"); i >= 0 {
		rest := strings.TrimSpace(s[i+len("Sec Counter:"):])
		if nl := strings.IndexAny(rest, "\r\n"); nl >= 0 {
			rest = rest[:nl]
		}
		rest = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(rest, "0x"), "0X"))
		if sec, err := strconv.ParseUint(rest, 16, 32); err == nil {
			return sec, nil
		}
		return 0, fmt.Errorf("/cmd time: Sec Counter is not hex (%q)", strings.TrimSpace(body))
	}
	upHex := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(s, "0x"), "0X"))
	upSec, err := strconv.ParseUint(upHex, 16, 32)
	if err != nil {
		return 0, fmt.Errorf("/cmd time is not a hex counter (%q): %w", s, err)
	}
	return upSec, nil
}

// attachSystem adjunta la sección System (board + uptime + MAC) al payload de
// un beacon periódico si hay datos de consola cacheados. Es el punto de
// inyección: polledFromAgent mapea System.Board→board, SysInfo.Uptime→
// uptimeSec y BridgeMAC→brMac, y buildRouter pinta Firmware/Uptime/MAC sin
// cambios en el front.
func (s *server) attachRTLConsole(slug string, pl *probe.Payload) {
	if s.rtlConsole == nil || pl == nil {
		return
	}
	// #863: toggle por router. La consola del firmware tiene UNA sola sesión
	// global: cada login del sondeo regenera session_id y tumba la sesión
	// humana. Con el sondeo desactivado este camino no toca la red (los datos
	// de sistema llegan por el beacon v1.3+, #865, cuando el firmware lo
	// soporta).
	host := s.rtlConsoleHost(slug)
	if host == "" {
		return
	}
	e := s.rtlConsole.snapshot(slug, host)
	if e == nil {
		return
	}
	// Board.Release es un struct anónimo; se rellena campo a campo igual que
	// boardWithDesc en los tests de buildRouter.
	b := &probe.BoardInfo{}
	b.Model = e.Model
	b.Release.Description = "RTLPlayground " + e.Firmware
	sd := &probe.SystemData{
		Board:     b,
		BridgeMAC: canonMAC(e.MAC),
	}
	// Sin /cmd time (reloj sin sincronizar) no hay uptime que dar: se omite en
	// vez de inventar una cifra desde el epoch (#2363).
	if !e.BootUnix.IsZero() {
		sd.SysInfo = &probe.SysInfo{Uptime: time.Since(e.BootUnix).Seconds()}
	}
	pl.Data.System = sd
}

// rtlConsoleHost returns the address of the console of a managed switch, or ""
// when it must not be polled: unknown unit, another type, or polling turned
// off (#863). The poll sends the console password, which all the switches
// share, so the address comes only from what an administrator saved. The
// source of a beacon is not proof of anything: whoever holds the token of any
// unit chooses it.
func (s *server) rtlConsoleHost(slug string) string {
	if s.db == nil {
		return ""
	}
	var host string
	if err := s.db.DB.QueryRow(
		`SELECT host FROM routers WHERE id = ? AND type = 'managed-switch' AND console_polling = 1`, slug,
	).Scan(&host); err != nil {
		return ""
	}
	return strings.TrimSpace(host)
}

// maybeAdoptSwitchHostname sondea la consola solo mientras el nombre de la
// fila siga siendo el automático (#2361). Con el beacon v1.3+ el ingest no
// llama a attachRTLConsole porque el datagrama ya trae firmware y uptime, y
// ese fue el arreglo deliberado de #639/#865 para no tumbar la sesión del
// operador. El hostname no viaja en el datagrama, así que para nombrar el
// switch hay que entrar en la consola UNA vez: en cuanto el nombre se adopta
// (o si un operador ya lo puso), este camino deja de tocar la red.
func (s *server) maybeAdoptSwitchHostname(slug string) {
	if s.rtlConsole == nil || s.db == nil {
		return
	}
	host := s.rtlConsoleHost(slug)
	if host == "" {
		return
	}
	var name string
	if err := s.db.DB.QueryRow(
		`SELECT name FROM routers WHERE id = ? AND type = 'managed-switch'`, slug,
	).Scan(&name); err != nil {
		return
	}
	auto := strings.TrimSpace(name) == "" || name == slug
	follows := storedSwitchHostname(s.db.DB, slug) == name && name != ""
	if !auto && !follows {
		// Nombre puesto por una persona: el switch no se vuelve a tocar.
		return
	}
	if follows && time.Since(s.rtlConsole.lastPoll(slug)) < switchHostnameRefresh {
		// Ya adoptado: se refresca despacio para no encadenar logins en la
		// consola, que tumban la sesión de quien la esté usando (#863).
		return
	}
	// snapshot respeta la cadencia y el backoff: llamarlo en cada beacon no
	// multiplica los logins.
	s.rtlConsole.snapshot(slug, host)
}
