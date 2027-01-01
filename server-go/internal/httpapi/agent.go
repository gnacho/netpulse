// agent.go — Fase 3 piloto (SPEC-AGENTE-PILOTO §1):
//
//	POST /api/ingest/agent  — ingesta de agentes nativos. NO va detrás del
//	                          middleware de sesión: auth propia Bearer con
//	                          token por equipo (guardado sha256 en kv
//	                          agent.token.<slug>). Rate limit por IP 30/min,
//	                          body cap 2 MB.
//	POST   /api/agents      — crear token para un slug (sesión). El token se
//	                          muestra UNA sola vez, con el one-liner de
//	                          instalación. Nunca se vuelve a servir.
//	GET    /api/agents      — slugs con agente + last_seen + versión.
//	DELETE /api/agents/{slug} — revocar (borra el token; el agente recibe 401).
package httpapi

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/agentbin"
	"github.com/gnacho/netpulse/server-go/internal/agentinstall"
	"github.com/gnacho/netpulse/server-go/internal/auth"
	"github.com/gnacho/netpulse/server-go/internal/logonce"
	"github.com/gnacho/netpulse/server-go/internal/openwrtpkg"
	"github.com/gnacho/netpulse/server-go/internal/rearmer"
	"github.com/gnacho/netpulse/server-go/internal/reinstall"
	"github.com/gnacho/netpulse/server-go/internal/routerstore"
	"github.com/gnacho/netpulse/server-go/internal/tlsmode"
	"github.com/gnacho/netpulse/server-go/internal/uninstall"
	"github.com/gnacho/netpulse/server-go/internal/vercmp"
)

// macWarn avisa una sola vez por valor de las MAC inválidas que llegan en los
// pushes del agente y en las peticiones de la API: se repiten en cada envío.
var macWarn = logonce.New("[netpulse:httpapi] ")

const (
	// ingestBodyCap: body máximo del push del agente (2 MB, SPEC §1).
	ingestBodyCap = 2 << 20
	// ingestRateLimit: pushes por IP y ventana (30/min, SPEC §1).
	ingestRateLimit  = 30
	ingestRateWindow = time.Minute
	// agentTokenKeyPrefix: kv agent.token.<slug> = sha256 hex del token.
	agentTokenKeyPrefix = "agent.token."
	// agentRejectKeyPrefix: kv agent.reject_ts.<slug> = unix del último push
	// rechazado por autenticación (#1717). Se limpia con el primer push
	// válido, de modo que el badge de la tabla de agentes desaparece solo
	// cuando el agente vuelve a autenticarse (tras Rearm/Reinstall).
	agentRejectKeyPrefix = "agent.reject_ts."
	// agentRejectReasonKeyPrefix: kv agent.reject_reason.<slug> = motivo del
	// último rechazo (#2211): unauthorized, invalid_signature o stale_payload.
	// El 401 solo dice "rechazado", y sin el motivo un reloj desfasado (que
	// no se arregla reiniciando nada) parece un agente muerto. Se guarda con
	// la misma vida que el timestamp: el primer push válido borra los dos.
	agentRejectReasonKeyPrefix = "agent.reject_reason."
	// agentEnrolledKeyPrefix: kv agent.enrolled.<slug> = unix SECONDS de
	// cuándo se creó el agente (#2267). No hay fecha de enrolamiento
	// histórica: los agentes registrados antes de este cambio no la tienen,
	// y la máquina de estados usa enrolledAt solo cuando existe.
	agentEnrolledKeyPrefix = "agent.enrolled."
	// maxTsDrift: ventana de frescura del `ts` del agente (anti-replay,
	// auditoría de seguridad #2). Payloads con ts fuera de |±maxTsDrift|
	// respecto al reloj del servidor se rechazan con 401 (evita reinyectar
	// pushes viejos capturados). Configurable vía AGENT_MAX_TS_DRIFT_S.
	maxTsDriftDefault = 5 * time.Minute
)

// agentSlugRe: slugs de equipo válidos (mismo alfabeto que routerstore).
var agentSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// SSHRunner ejecuta comandos en los routers (adapters.SSHPool en
// producción; fake en tests). Fase 5: rearme de agentes.
type SSHRunner interface {
	Run(host, cmd string, timeout time.Duration) (string, error)
}

// scriptRunner lo implementa el pool real: manda el script por stdin (#1737).
// Va aparte para no obligar a los fakes de test, que solo necesitan Run.
type scriptRunner interface {
	RunScript(host, script string, timeout time.Duration) (string, error)
}

// runScript manda el script por stdin cuando el pool lo soporta y cae a Run
// con los fakes. Dropbear corta la conexión con "String too long" cuando un
// string del paquete pasa de 9000 bytes, y el script de reinstalación ronda
// los 15 KB: por argv el cliente solo ve EOF, sin exit status ni stderr.
// outputTail recorta la salida de un script remoto para llevarla al journal
// y a la respuesta HTTP (#1894): interesa el final, donde está el error, y un
// script de instalación puede escupir miles de líneas de descarga.
func outputTail(out string, max int) string {
	out = strings.TrimSpace(out)
	if len(out) <= max {
		return out
	}
	return "…" + out[len(out)-max:]
}

func runScript(pool SSHRunner, host, script string, timeout time.Duration) (string, error) {
	if sr, ok := pool.(scriptRunner); ok {
		return sr.RunScript(host, script, timeout)
	}
	return pool.Run(host, script, timeout)
}

// ---------------------------------------------------------------------------
// Rate limit por IP (ventana fija de 1 min; purga oportunista)
// ---------------------------------------------------------------------------

type ipRateLimit struct {
	mu     sync.Mutex
	hits   map[string]*ipHit
	limit  int
	window time.Duration
	now    func() time.Time
}

type ipHit struct {
	count int
	reset time.Time
}

func newIPRateLimit(limit int, window time.Duration) *ipRateLimit {
	return &ipRateLimit{hits: map[string]*ipHit{}, limit: limit, window: window, now: time.Now}
}

// allow registra un intento de ip; false → retryAfterSec hasta el reset.
func (l *ipRateLimit) allow(ip string) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// Purga oportunista para no crecer sin límite en redes con muchos clientes
	if len(l.hits) > 1024 {
		now := l.now()
		for k, h := range l.hits {
			if now.After(h.reset) {
				delete(l.hits, k)
			}
		}
	}
	h, ok := l.hits[ip]
	if !ok || l.now().After(h.reset) {
		l.hits[ip] = &ipHit{count: 1, reset: l.now().Add(l.window)}
		return true, 0
	}
	if h.count >= l.limit {
		return false, int(time.Until(h.reset).Seconds()) + 1
	}
	h.count++
	return true, 0
}

// ---------------------------------------------------------------------------
// Tokens de agente (kv, sha256 — el token en claro solo vive en la respuesta
// de creación y en el env del router)
// ---------------------------------------------------------------------------

func agentTokenKey(slug string) string { return agentTokenKeyPrefix + slug }

func agentEnrolledKey(slug string) string { return agentEnrolledKeyPrefix + slug }

func agentRejectKey(slug string) string { return agentRejectKeyPrefix + slug }

func agentRejectReasonKey(slug string) string { return agentRejectReasonKeyPrefix + slug }

// recordAgentReject deja constancia (best-effort) de un push rechazado por
// autenticación (#1717): la tabla de agentes lo muestra como badge hasta que
// un push válido lo limpia. Con el motivo (#2211) el panel puede decir por
// qué, que es la diferencia entre "mira el reloj del router" y "reinícialo".
//
// #2219: solo se anota si el slug tiene token registrado. Un slug inventado
// que llega con un Bearer incorrecto es lo que ve cualquiera que alcance el
// endpoint, y sin esta guarda cada nombre dejaba dos filas en kv para
// siempre (nada las limpia: un push válido y la baja de agente necesitan un
// agente real).
func (s *server) recordAgentReject(slug, reason string) {
	if s.db == nil {
		return
	}
	var exists int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM kv WHERE key = ?", agentTokenKey(slug)).Scan(&exists); err != nil || exists == 0 {
		return
	}
	_, _ = s.db.Exec(
		`INSERT INTO kv (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
		agentRejectKey(slug), strconv.FormatInt(time.Now().Unix(), 10))
	if reason != "" {
		_, _ = s.db.Exec(
			`INSERT INTO kv (key, value) VALUES (?, ?)
			 ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
			agentRejectReasonKey(slug), reason)
	}
}

// clearAgentReject borra el badge y su motivo. Lo llaman el primer push
// válido y la baja del agente.
func (s *server) clearAgentReject(slug string) {
	if s.db == nil {
		return
	}
	_, _ = s.db.Exec("DELETE FROM kv WHERE key IN (?, ?)", agentRejectKey(slug), agentRejectReasonKey(slug))
}

// hashAgentToken: sha256 hex del token (lo único que se persiste).
func hashAgentToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// newAgentToken genera un token aleatorio de 32 bytes en hex (64 chars).
func newAgentToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// rotateAgentTokenAtomic instala un token nuevo en kv (el hash del server) y
// ejecuta `apply`, que debe desplegarlo en el router. Si `apply` falla, se
// restaura el hash previo para que el agente no se quede en 401 eterno (#630).
// Devuelve el token en claro (la única vez que viaja).
func (s *server) rotateAgentTokenAtomic(slug string, apply func(token string) error) (string, error) {
	oldHash, hadOld := "", false
	if s.db != nil {
		if err := s.db.QueryRow("SELECT value FROM kv WHERE key = ?", agentTokenKey(slug)).Scan(&oldHash); err == nil {
			hadOld = true
		}
	}
	token, err := newAgentToken()
	if err != nil {
		return "", err
	}
	if _, err := s.db.Exec(
		"INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value",
		agentTokenKey(slug), hashAgentToken(token)); err != nil {
		return "", err
	}
	if err := apply(token); err != nil {
		if hadOld {
			_, _ = s.db.Exec("UPDATE kv SET value = ? WHERE key = ?", oldHash, agentTokenKey(slug))
		} else {
			_, _ = s.db.Exec("DELETE FROM kv WHERE key = ?", agentTokenKey(slug))
		}
		return "", err
	}
	return token, nil
}

// checkAgentToken: ¿el Bearer es válido para el slug? (comparación en
// tiempo constante sobre los hashes).
func (s *server) checkAgentToken(slug, token string) bool {
	if token == "" || s.db == nil {
		return false
	}
	var stored string
	if err := s.db.QueryRow("SELECT value FROM kv WHERE key = ?", agentTokenKey(slug)).Scan(&stored); err != nil {
		return false
	}
	got := hashAgentToken(token)
	return subtle.ConstantTimeCompare([]byte(got), []byte(stored)) == 1
}

// checkHMAC verifica que X-Agent-Signature coincida con HMAC-SHA256(token, body).
// Devuelve nil si la firma es correcta; error si falta o no coincide.
func checkHMAC(token string, body []byte, sig string) error {
	if sig == "" {
		return errors.New("missing X-Agent-Signature")
	}
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(sig), []byte(expected)) != 1 {
		return errors.New("HMAC mismatch")
	}
	return nil
}

// ---------------------------------------------------------------------------
// POST /api/ingest/agent (auth Bearer propia; exenta del middleware de sesión)
// ---------------------------------------------------------------------------

func (s *server) handleIngestAgent(w http.ResponseWriter, r *http.Request) {
	// 429: ráfaga por IP (antes de leer el body, como el login)
	if ok, retry := s.ingestLimit.allow(auth.ClientIP(r)); !ok {
		w.Header().Set("Retry-After", fmt.Sprintf("%d", retry))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error":         "rate_limited",
			"retryAfterSec": retry,
		})
		return
	}
	// 413: body cap 2 MB
	body, err := io.ReadAll(io.LimitReader(r.Body, ingestBodyCap+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_payload")
		return
	}
	if len(body) > ingestBodyCap {
		writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large")
		return
	}
	// 400: JSON + campos mínimos del contrato
	var p probe.Payload
	if err := json.Unmarshal(body, &p); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_payload", "JSON inválido")
		return
	}
	if !agentSlugRe.MatchString(p.Router) || p.Ts <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_payload",
			`Se esperaba { "router": "<slug>", "ts": <unix>, "data": {...} }`)
		return
	}
	// 401: Bearer inválido para ese slug
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !s.checkAgentToken(p.Router, token) {
		// #1717: anota el rechazo para el badge de la tabla de agentes.
		s.recordAgentReject(p.Router, "unauthorized")
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	// 401: HMAC-SHA256 del payload no coincide (R4: firma obligatoria)
	sig := r.Header.Get("X-Agent-Signature")
	if err := checkHMAC(token, body, sig); err != nil {
		// #1717: la firma va ligada al token, así que un fallo de firma es
		// también un token que no sirve (mismo badge). El motivo importa:
		// una firma que no cuadra suele ser un agente viejo (#2211).
		s.recordAgentReject(p.Router, "invalid_signature")
		writeError(w, http.StatusUnauthorized, "invalid_signature", err.Error())
		return
	}
	// 401: anti-replay (auditoría #2) — el `ts` debe estar dentro de la
	// ventana de frescura respecto al reloj del servidor. Rechaza pushes
	// viejos capturados/reinyectados y saltos de reloj grandes del agente.
	if drift := time.Since(time.Unix(p.Ts, 0)); drift < -s.maxTsDrift || drift > s.maxTsDrift {
		s.recordAgentReject(p.Router, "stale_payload")
		writeError(w, http.StatusUnauthorized, "stale_payload",
			"ts fuera de la ventana de frescura (revisa el reloj del router)")
		return
	}
	if s.agents == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable",
			"el servidor no tiene registry de agentes")
		return
	}
	// En modo demo los scrapers/colectores externos siguen empujando (issue
	// #168): se acepta como no-op (202) sin tocar el registry ni la BD. La
	// demo sirve un dataset canónico en memoria; los datos reales no existen.
	if s.cfg != nil && s.cfg.DemoMode {
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "demo": true})
		return
	}
	// Un pusher externo puede mandar MAC en minúsculas o con guiones y el resto
	// del servidor compara las claves de forma exacta: se normaliza una vez aquí.
	normalizePayloadMACs(&p)
	stripPayloadSecrets(&p)
	internetPlan := s.takeInternetRounds(&p)
	if !s.acceptAgentPush(&p) {
		writeJSON(w, http.StatusOK, ingestAnswer(internetPlan, map[string]any{"ok": true, "stale": true}))
		return
	}
	// FORK: which agents still report over plain HTTP (Settings > HTTPS).
	s.noteAgentTransport(p.Router, auth.IsSecureRequest(r))
	// Fase 18 (#452): persistir scans pasivos de vecinos si el payload trae
	// datos wireless. Se guardan incluso si el payload no es "fresco" para no
	// perder la muestra recién recibida.
	if s.channelPlan != nil && p.Data.Wireless != nil && len(p.Data.Wireless.Scans) > 0 {
		if err := s.channelPlan.SaveScan(p.Router, p.Ts, p.Data.Wireless.Scans); err != nil {
			log.Printf("[netpulse] error saving scans from %s: %v", p.Router, err)
		}
		// #1358: con el scan recién guardado, reevalúa impostores de SSID
		// (BSSID ajeno anunciando un SSID de la flota). Solo adaptadores que
		// lo implementan (live); demo se omite.
		if ev, ok := s.adapter.(interface{ EvalSsidImpostors() }); ok {
			ev.EvalSsidImpostors()
		}
		// #1359: misma coyuntura para SSIDs vecinos nuevos con dwell.
		if ev, ok := s.adapter.(interface{ EvalNewNeighborSsids() }); ok {
			ev.EvalNewNeighborSsids()
		}
	}
	// #1848: el resultado del scan tambien llega en los pushes que escanean
	// sin encontrar nada, asi que se guarda aparte de los vecinos. Sin esto la
	// vista de canales no puede distinguir "el driver lo rechazo" de "banda
	// vacia".
	if s.channelPlan != nil && p.Data.Wireless != nil && len(p.Data.Wireless.ScanOutcomes) > 0 {
		if err := s.channelPlan.SaveScanOutcomes(p.Router, p.Ts, p.Data.Wireless.ScanOutcomes); err != nil {
			log.Printf("[netpulse] error saving scanOutcomes from %s: %v", p.Router, err)
		}
	}
	// #1214: survey crudo del agente para la lente "Ahora" en unidades
	// agent-only. El adaptador Live lo cachea en memoria con TTL; los
	// adaptadores sin survey (demo) no implementan la interfaz y se omiten.
	if p.Data.Wireless != nil && p.Data.Wireless.SurveyRaw != "" {
		if st, ok := s.adapter.(interface{ StoreAgentSurvey(string, string) }); ok {
			st.StoreAgentSurvey(p.Router, p.Data.Wireless.SurveyRaw)
		}
	}
	// #401: si hay un upgrade en marcha y este push ya reporta la versión
	// objetivo, el ciclo se cierra con el paso terminal "done" en vez de
	// dejar el estado en "restarting" hasta el TTL.
	s.upgrades.finishIfTarget(p.Router, p.Version)
	// Fase 8.2 (R8): persistir el último push en kv (agent.state.<slug>) para
	// que lastSeen/versión/payload sobrevivan a un reinicio del servidor.
	s.persistAgentState(p.Router, s.agents.Snapshot(p.Router))
	writeJSON(w, http.StatusAccepted, ingestAnswer(internetPlan, map[string]any{"ok": true}))
}

// ---------------------------------------------------------------------------
// GET /api/agents/{slug}/binary?arch=... — Fase 6.2: servir el binario del
// agente desde el propio servidor (embebido vía go:embed en agentbin/).
// Elimina la dependencia de GitHub para instalar/reinstalar agentes.
// Auth por token de agente (Bearer), igual que la ingesta — el one-liner de
// instalación incluye el token y se ejecuta en el router.
// ---------------------------------------------------------------------------

// agentDowngradeBlocked (#1840) decide si el servidor debe negarse a servir su
// binario embebido a un router que ya corre una versión más nueva. Sin esto,
// un reinstall, un self-heal o la descarga del paquete .ipk revertían fixes en
// silencio cuando el servidor se construyó con un agente más viejo que el que
// corre en la flota.
//
// Solo aplica a agentes nativos que reportan versión: los external y netgrip
// se actualizan por su cuenta y usan otra numeración. Sin estado no bloquea,
// para que un agente caído o recién instalado pueda curarse. ?force=1 es la
// confirmación explícita del operador.
func (s *server) agentDowngradeBlocked(slug string, r *http.Request) (reported string, blocked bool) {
	return s.agentDowngradeBlockedFor(slug, r != nil && r.URL.Query().Get("force") == "1")
}

// agentDowngradeBlockedFor es agentDowngradeBlocked sin *http.Request: los
// caminos internos (upgrade por SSH, auto-upgrade al arrancar) no tienen
// petición y siempre bloquean el downgrade salvo force explícito.
func (s *server) agentDowngradeBlockedFor(slug string, force bool) (reported string, blocked bool) {
	if force {
		return "", false
	}
	// Build de desarrollo: la versión embebida no es real (default 0.1.0).
	if v := agentbin.EmbeddedAgentVersion; v == "" || v == "0.1.0" {
		return "", false
	}
	if s.agents == nil {
		return "", false
	}
	_, version, kind, _, ok := s.agents.Info(slug)
	if !ok || version == "" || (kind != "" && kind != "native") {
		return "", false
	}
	if vercmp.CmpBuild(version, agentbin.EmbeddedAgentVersion) > 0 {
		return version, true
	}
	return "", false
}

func (s *server) handleAgentBinary(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !agentSlugRe.MatchString(slug) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	// Auth por token de agente (no sesión admin)
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !s.checkAgentToken(slug, token) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	// #1367: sin default silencioso. El default arm64 hizo que un router
	// MIPS instalado con el one-liner recibiera un binario aarch64 (exec
	// format error) sin ningún aviso. Todos los consumidores automáticos
	// (reinstall, self-heal, self-upgrade) mandan arch explícita; si falta,
	// se pide en vez de adivinar.
	arch := r.URL.Query().Get("arch")
	if arch == "" {
		writeError(w, http.StatusBadRequest, "invalid_request",
			"falta ?arch= (amd64, arm64, armv7, mips, mipsle)")
		return
	}
	// #1840: no degradar un agente que ya va por delante del binario embebido.
	if reported, blocked := s.agentDowngradeBlocked(slug, r); blocked {
		writeError(w, http.StatusConflict, "agent_downgrade_refused",
			"el router corre el agente "+reported+" y este servidor embebe "+agentbin.EmbeddedAgentVersion+"; repite con ?force=1 para forzar")
		return
	}
	f, err := agentbin.Open(arch)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found",
			"binario no disponible para "+arch+" (compila el servidor con los binarios de agente embebidos)")
		return
	}
	defer f.Close()
	st, _ := f.Stat()
	rs, ok := f.(io.ReadSeeker)
	if !ok {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="netpulse-agent-%s"`, arch))
	// #284: sha256 del binario embebido para que el agente verifique la
	// integridad de la descarga antes de hacer el swap.
	if d := agentbin.Digest(arch); d != "" {
		w.Header().Set("X-Checksum-Sha256", d)
	}
	http.ServeContent(w, r, st.Name(), st.ModTime(), rs)
}

// handleAgentPackage sirve el paquete .ipk del agente, generado al vuelo
// desde el binario embebido (#1476). Misma auth que el binario: el instalador
// ya lleva el token del equipo.
//
// Es el camino que instala el agente como paquete OpenWrt, con su config UCI
// nativa como conffile, en vez de dejar binario, init y fichero de entorno
// sueltos por SSH. Un router sin opkg (o con un fallo de descarga) sigue
// teniendo el camino de ficheros sueltos en el script de reinstall.
func (s *server) handleAgentPackage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !agentSlugRe.MatchString(slug) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !s.checkAgentToken(slug, token) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	arch := r.URL.Query().Get("arch")
	if arch == "" {
		writeError(w, http.StatusBadRequest, "invalid_request",
			"falta ?arch= (amd64, arm64, arm, mips, mipsle)")
		return
	}
	// #1840: no degradar un agente que ya va por delante del binario embebido.
	if reported, blocked := s.agentDowngradeBlocked(slug, r); blocked {
		writeError(w, http.StatusConflict, "agent_downgrade_refused",
			"el router corre el agente "+reported+" y este servidor embebe "+agentbin.EmbeddedAgentVersion+"; repite con ?force=1 para forzar")
		return
	}
	// #1476: format=ipk (por defecto) lo compone el servidor al vuelo desde el
	// binario embebido. format=apk sirve el asset que firma el CI: el formato
	// v3 de apk-tools no se puede fabricar aqui sin su SDK.
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "ipk"
	}
	switch format {
	case "ipk":
		f, err := agentbin.Open(arch)
		if err != nil {
			writeError(w, http.StatusNotFound, "not_found",
				"binario no disponible para "+arch+" (compila el servidor con los binarios de agente embebidos)")
			return
		}
		binary, readErr := io.ReadAll(f)
		f.Close()
		if readErr != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		ipk, err := openwrtpkg.BuildIPK(arch, agentbin.EmbeddedAgentVersion, binary)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="netpulse-agent_%s_%s.ipk"`, agentbin.EmbeddedAgentVersion, arch))
		if d := agentbin.Digest(arch); d != "" {
			w.Header().Set("X-Binary-Checksum-Sha256", d)
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(ipk)))
		_, _ = w.Write(ipk)
	case "apk":
		f, err := agentbin.OpenAsset(arch, "apk")
		if err != nil {
			writeError(w, http.StatusNotFound, "not_found",
				"paquete .apk no empaquetado para "+arch+" (lo firma el CI y se copia a agents/)")
			return
		}
		pkg, readErr := io.ReadAll(f)
		f.Close()
		if readErr != nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="netpulse-agent_%s_%s.apk"`, agentbin.EmbeddedAgentVersion, arch))
		w.Header().Set("Content-Length", strconv.Itoa(len(pkg)))
		_, _ = w.Write(pkg)
	default:
		writeError(w, http.StatusBadRequest, "invalid_request", "format no soportado: "+format)
	}
}

// ---------------------------------------------------------------------------
// Gestión de tokens (sesión): POST/GET /api/agents, DELETE /api/agents/{slug}
// ---------------------------------------------------------------------------

// agentCreateResponse es la ÚNICA respuesta que incluye el token en claro.
type agentCreateResponse struct {
	Slug    string `json:"slug"`
	Token   string `json:"token"`
	Install string `json:"install"`
	// Method indica si el token nuevo se aplicó al agente "en caliente" vía
	// SSH ("hot") o si hay que instalarlo a mano ("manual", ver Install).
	Method string `json:"method"`
	// ManualReason explica por qué no se pudo aplicar en caliente cuando
	// method == "manual" (#719): "no_ssh" (servidor sin pool SSH o demo),
	// "netgrip" (agente embebido en NetGrip), "no_router" (sin router en la
	// tabla o no actualizable) o "ssh_failed" (el push SSH falló). Vacío si
	// method == "hot" o si el cliente no pidió hot.
	ManualReason string `json:"manualReason,omitempty"`
}

// handleAgentsCreate: genera (o rota) el token de un slug. 201 con el token
// en claro UNA vez + el one-liner de instalación. Cuando el router es un
// agente nativo OpenWrt al que el servidor llega por SSH, el token también
// se aplica "en caliente" (reescribe el .env del router + restart) para que
// el agente no se quede offline esperando un reinstall.
func (s *server) handleAgentsCreate(w http.ResponseWriter, r *http.Request) {
	// #2112: rotateTokenHot empuja el token al .env del router antes de responder.
	setLongWriteDeadline(w, rearmWriteCeiling)
	var body struct {
		Slug string `json:"slug"`
		// Hot pide aplicar el token en caliente (reescribir el .env del
		// router + restart por SSH). La UI de "Regenerar token" lo envía
		// true; el rearm NO (va a reinstalar de todos modos, evitar un SSH
		// redundante). Default false = solo se rota en kv (comportamiento
		// previo) y se entrega el one-liner para instalar a mano.
		Hot bool `json:"hot"`
	}
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_body", `Se esperaba { "slug": "<equipo>" } (a-z, 0-9, guiones)`)
		return
	}
	if !agentSlugRe.MatchString(body.Slug) {
		writeError(w, http.StatusBadRequest, "invalid_body",
			`Se esperaba { "slug": "<equipo>" } (a-z, 0-9, guiones)`)
		return
	}
	token, err := newAgentToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "token_error")
		return
	}
	if _, err := s.db.Exec(
		"INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value",
		agentTokenKey(body.Slug), hashAgentToken(token)); err != nil {
		writeError(w, http.StatusInternalServerError, "token_error")
		return
	}
	// #2267: fecha de enrolamiento, solo la primera vez. Rotar el token (este
	// mismo handler) no la resetea; los agentes registrados antes de este
	// cambio no la tienen y el estado cae a never_seen hasta su primer push.
	// Best-effort: un fallo de kv no rompe la creación del agente.
	if _, err := s.db.Exec(
		"INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT(key) DO NOTHING",
		agentEnrolledKey(body.Slug), strconv.FormatInt(time.Now().Unix(), 10)); err != nil {
		log.Printf("[netpulse] warning: could not persist enrollment for %s: %v", body.Slug, err)
	}
	method := "manual"
	reason := ""
	if body.Hot {
		if m := s.rotateTokenHot(body.Slug, token); m == "hot" {
			method = "hot"
		} else {
			reason = m
		}
	}
	writeJSON(w, http.StatusCreated, agentCreateResponse{
		Slug:         body.Slug,
		Token:        token,
		Install:      s.agentInstallLine(r, body.Slug, token),
		Method:       method,
		ManualReason: reason,
	})
}

// rotateTokenHot aplica el token nuevo en el .env del router por SSH cuando
// es posible (agente nativo OpenWrt con router en la tabla). Devuelve "hot"
// si se aplicó o el motivo del fallback manual (#719): "no_ssh" (servidor
// sin pool SSH o demo), "netgrip" (agente embebido en NetGrip), "no_router"
// (sin router en la tabla o no actualizable) o "ssh_failed" (fallo del SSH).
// Nunca rompe el flujo: si no hay SSH o el push falla, el token ya rotado se
// entrega vía Install.
func (s *server) rotateTokenHot(slug, token string) string {
	if s.db == nil || s.pool == nil {
		return "no_ssh"
	}
	// #363: jamás tocar un agente NetGrip embebido vía SSH.
	if s.agentKindOf(slug) == "netgrip" {
		return "netgrip"
	}
	host := ""
	for _, rc := range routerstore.ListRouters(s.db.DB) {
		if rc.ID == slug {
			host = rc.SSHAddr()
			break
		}
	}
	if host == "" || !s.routerUpgradeable(slug) {
		return "no_router"
	}
	if _, err := s.pool.Run(host, reinstall.TokenPushScript(slug, token), 60*time.Second); err != nil {
		return "ssh_failed"
	}
	return "hot"
}

// validHostPattern: caracteres que puede llevar un host (nombre, IPv4/IPv6 y
// puerto) antes de convertirlo en URL base. El Host HTTP lo elige quien pide,
// y este valor acaba dentro de los scripts que el servidor ejecuta como root
// por SSH: $, comillas, paréntesis, backticks, espacios o punto y coma no
// pasan. Se permite "_" porque es inofensivo dentro de comillas y algunos
// nombres de contenedor lo usan.
var validHostPattern = regexp.MustCompile(`^[A-Za-z0-9._:\[\]-]{1,255}$`)

// isAdminRequest: la petición la hace un administrador (rol admin, sesión o
// token con scope admin), no un enlace compartido ni un usuario de lectura.
// Solo esas peticiones pueden fijar la URL base de los agentes.
func isAdminRequest(r *http.Request) bool {
	if r == nil || auth.ShareTokenFromContext(r.Context()) {
		return false
	}
	user := auth.UserFromContext(r.Context())
	if user == nil || user.Role != "admin" {
		return false
	}
	if scope := auth.APITokenFromContext(r.Context()); scope != "" && scope != auth.ScopeAdmin {
		return false
	}
	return true
}

// agentBaseURL: URL base con la que los agentes deben alcanzar al server.
// Cadena de precedencia (#1335): NETPULSE_AGENT_URL (URL de la LAN para los
// agentes) > NETPULSE_PUBLIC_URL > la URL de la petición actual. Antes de
// #1335 el install line ignoraba ambas variables y siempre usaba el Host de
// la sesión, así que tras un reverse proxy con dominio público el comando
// copiado hacía los routers salir a internet para volver a entrar.
func (s *server) agentBaseURL(r *http.Request) string {
	if u := s.agentConfigURL(); u != "" {
		return u
	}
	if r == nil {
		return ""
	}
	scheme := "http"
	if auth.IsSecureRequest(r) {
		scheme = "https"
	}
	// El Host de la petición no es de fiar: si no tiene forma de host, no se
	// usa ni se guarda (una URL con metacaracteres de shell acabaría en el
	// script que corre como root en los routers).
	if !validHostPattern.MatchString(r.Host) {
		return ""
	}
	u := scheme + "://" + r.Host
	// #2310: recordar la URL por la que un operador alcanza el panel. El
	// auto-upgrade y el upgrade por SSH no tienen petición y, sin config,
	// necesitan una URL a la que mandar al router a descargar el binario.
	// Solo un administrador puede fijarla: un enlace compartido (solo
	// lectura) o un usuario normal no.
	if isAdminRequest(r) {
		s.rememberAgentBaseURL(u)
	}
	return u
}

// agentBaseURLKey guarda en kv la última URL base buena vista (#2310).
const agentBaseURLKey = "agents.baseurl"

// agentConfigURL devuelve la URL base de los agentes sin petición:
// AGENT_URL > PUBLIC_URL > última URL buena vista en kv.
func (s *server) agentConfigURL() string {
	if s.cfg != nil {
		if s.cfg.AgentURL != "" {
			return s.cfg.AgentURL
		}
		if s.cfg.PublicURL != "" {
			return s.cfg.PublicURL
		}
	}
	if s.db != nil {
		// El valor guardado también se valida al leerlo: si en la BD quedó uno
		// que no pasa el filtro (una versión anterior lo aceptó), se ignora y
		// se deja que la próxima petición de un admin lo sustituya.
		if u := kvGet(s.db.DB, agentBaseURLKey); u != "" && usableAgentBaseURL(u) {
			return u
		}
	}
	return ""
}

// usableAgentBaseURL filtra lo que no sirve para que un router descargue: solo
// http/https, con IP no loopback o un nombre con dominio. Un host de una sola
// etiqueta (el hostname del contenedor, "webs") lo resuelve el panel, no el
// router, así que no se guarda.
func usableAgentBaseURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if !validHostPattern.MatchString(u.Host) {
		return false
	}
	host := u.Hostname()
	if host == "" || strings.EqualFold(host, "localhost") {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return !ip.IsLoopback() && !ip.IsUnspecified()
	}
	return strings.Contains(host, ".")
}

// rememberAgentBaseURL persiste la URL si sirve y cambió (best-effort: un
// fallo de kv no rompe la petición que la descubrió).
func (s *server) rememberAgentBaseURL(raw string) {
	if s.db == nil || !usableAgentBaseURL(raw) {
		return
	}
	if kvGet(s.db.DB, agentBaseURLKey) == raw {
		return
	}
	_ = kvSetString(s.db.DB, agentBaseURLKey, raw)
}

// handleAgentInstallScript sirve el instalador desde el propio servidor
// (#1751). Es público: el script no lleva secretos, el host y el token viajan
// en los argumentos del one-liner. Antes se bajaba de
// raw.githubusercontent.com, así que instalar o reinstalar fallaba sin salida
// a internet (o con el rate limit de GitHub) y el script no estaba atado a la
// versión del servidor: un cambio en main llegaba a todas las instalaciones al
// instante, incluido uno roto.
func (s *server) handleAgentInstallScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="install-agent.sh"`)
	http.ServeContent(w, r, "install-agent.sh", time.Time{}, bytes.NewReader(agentinstall.Script()))
}

// agentInstallLine: one-liner de instalación vía SSH desde esta máquina.
// El host del router se resuelve de la tabla routers si el slug existe.
// Fase 6.2: el binario lo sirve el propio servidor, eliminando la
// dependencia de GitHub. #1367: el one-liner ya NO pre-descarga el binario
// (sin arch no puede acertar en MIPS); install-agent.sh detecta la
// arquitectura del router por SSH y descarga del server con ?arch= (verdad
// del router, no del servidor), con GitHub como fallback.
// #1751: el instalador también lo sirve el servidor, atado a su versión. Antes
// se bajaba de raw.githubusercontent.com, así que instalar o reinstalar
// dependía de la salida a internet del servidor (o del rate limit de GitHub) y
// un cambio en main llegaba a todas las instalaciones al instante.
func (s *server) agentInstallLine(r *http.Request, slug, token string) string {
	host := "<ip-del-router>"
	if s.db != nil {
		for _, rc := range routerstore.ListRouters(s.db.DB) {
			if rc.ID == slug {
				host = rc.Host
				break
			}
		}
	}
	server := s.agentBaseURL(r)
	// #572: el copy-command corre en el server, donde la llave de routers del
	// app (cfg.SSHKeyPath) puede ser la única autorizada en el router. Si el
	// script no la pasa, el SSH cae a la default (~/.ssh/id_*) y falla.
	sshKeyArg := ""
	if s.cfg != nil && s.cfg.SSHKeyPath != "" {
		sshKeyArg = " --ssh-key=" + s.cfg.SSHKeyPath
	}
	// FORK: with HTTPS on, the line points the agent at it and pins the
	// root; the root travels inside the line - copied from the admin's own
	// session - so the download of the binary from the server, token
	// included, is verified too (install-agent.sh lo usa vía --ca-file).
	caArg, fpArg, caFileArg := "", "", ""
	// #1751: el mismo CA verifica la descarga del instalador desde el server.
	curlCACert := ""
	if tr := tlsmode.AgentTrust(s.tlsMgr, s.fingerprint, server); tr.ServerURL != "" {
		server = tr.ServerURL
		pemEsc := strings.ReplaceAll(strings.TrimSpace(string(tr.CAPEM)), "\n", `\n`)
		caArg = fmt.Sprintf("NPCA=$(mktemp) && printf '%%b' '%s\\n' > \"$NPCA\" && ", pemEsc)
		caFileArg = ` --ca-file="$NPCA"`
		curlCACert = ` --cacert "$NPCA"`
		fpArg = " --server-fp=" + tr.ServerFP
	} else if tr.ServerFP != "" {
		fpArg = " --server-fp=" + tr.ServerFP
	}
	scriptURL := strings.TrimRight(server, "/") + "/api/agents/install-agent.sh"
	// #1737: el one-liner solo usaba curl y en un router sin curl (BusyBox
	// pelado, lo que reportó MassiPi) fallaba con "curl: not found" antes de
	// llegar al instalador. Se mantiene curl cuando está y se cae a wget, que
	// sí viene en todos los firmwares OpenWrt.
	// #2661: a download that cannot be verified stops here. The script runs
	// as root and is the one that applies the server pin, so a substituted
	// script would skip it. BusyBox wget has no --ca-certificate.
	dest := "/tmp/netpulse-install-agent.sh"
	var download string
	if curlCACert != "" {
		download = fmt.Sprintf(
			"if command -v curl >/dev/null 2>&1; then curl -fsSL --retry 3%s -o %s %s; else wget -q --ca-certificate=\"$NPCA\" -O %s %s || { echo 'netpulse: the download failed or this wget cannot verify the server certificate; check the address, or install curl and run the line again' >&2; false; }; fi",
			curlCACert, dest, scriptURL, dest, scriptURL)
	} else {
		download = fmt.Sprintf(
			"if command -v curl >/dev/null 2>&1; then curl -fsSL --retry 3 -o %s %s; else wget -q -O %s %s; fi",
			dest, scriptURL, dest, scriptURL)
	}
	// #1577: descarga a fichero y ejecuta SOLO si el descargador terminó bien.
	// Con `curl | sh` el código de salida se perdía: una descarga truncada
	// (proxy, corte de red) llegaba al shell como script incompleto y moría
	// con un "Syntax error: Unterminated quoted string" en una línea sin
	// relación con la causa.
	return fmt.Sprintf(
		"%s%s && sh %s --host=%s --server=%s --slug=%s --token=%s%s%s%s",
		caArg, download, dest, host, server, slug, token, caFileArg, fpArg, sshKeyArg)
}

// ---------------------------------------------------------------------------
// Máquina de estados por agente (#2267)
// ---------------------------------------------------------------------------

// Estados posibles de un agente. La prioridad la fija la función agentState y
// es la que ve la UI: rejected > online > reconnecting > stale > pending >
// never_seen.
const (
	agentStateRejected     = "rejected"
	agentStateOnline       = "online"
	agentStateReconnecting = "reconnecting"
	agentStateStale        = "stale"
	agentStatePending      = "pending"
	agentStateNeverSeen    = "never_seen"
)

// agentStateFreshWindow es la antigüedad (en segundos) bajo la que un agente
// sin conexión se considera "reconnecting" (tiene lastSeen) o "pending" (solo
// enrolado) en vez de "stale"/"never_seen".
const agentStateFreshWindow = 15 * 60

// agentState decide el estado de un agente a partir de datos que ya existen.
// Es una función PURA (misma entrada, misma salida) para poder probarla en
// tabla. Los punteros son nil cuando el dato no existe; fresh es el pulso del
// registry y connected el stream SSE abierto. Devuelve el estado y desde
// cuándo (unix SECONDS, 0 si no se conoce).
func agentState(lastSeen, rejectedAt, enrolledAt *int64, fresh, connected bool, now int64) (state string, since int64) {
	// 1. rejected: hay un rechazo de autenticación posterior al último push
	//    (o sin push nunca). Un rechazo anterior a lastSeen ya fue superado
	//    por un push válido y no cuenta.
	if rejectedAt != nil && *rejectedAt > 0 && (lastSeen == nil || *rejectedAt > *lastSeen) {
		return agentStateRejected, *rejectedAt
	}
	// 2. online: pulso fresco o stream SSE abierto.
	if fresh || connected {
		if lastSeen != nil {
			return agentStateOnline, *lastSeen
		}
		return agentStateOnline, 0
	}
	// 3-4. con lastSeen: reciente → reconnecting; si no, stale.
	if lastSeen != nil {
		if now-*lastSeen < agentStateFreshWindow {
			return agentStateReconnecting, *lastSeen
		}
		return agentStateStale, *lastSeen
	}
	// 5-6. sin lastSeen: enrolado hace poco → pending; si no (o sin fecha de
	//      enrolamiento), never_seen.
	if enrolledAt != nil && *enrolledAt > 0 && now-*enrolledAt < agentStateFreshWindow {
		return agentStatePending, *enrolledAt
	}
	return agentStateNeverSeen, 0
}

// agentListItem: lo que ve la UI — NUNCA el token ni su hash.
type agentListItem struct {
	Slug     string `json:"slug"`
	RouterID string `json:"routerId,omitempty"` // id del router asociado (#282)
	// Hostname del board del último payload: los routers legacy del overview
	// se llaman por hostname (flint2) y su id de tabla es otro (gateway);
	// con esta tercera clave la UI puede emparejar fila↔router sin duplicar
	// (#483).
	Hostname string `json:"hostname,omitempty"`
	LastSeen *int64 `json:"lastSeen"` // unix SEGUNDOS; null si nunca empujó
	Version  string `json:"version,omitempty"`
	Fresh    bool   `json:"fresh"`
	// State: estado del agente calculado por la máquina de estados (#2267):
	// rejected/online/reconnecting/stale/pending/never_seen. Se mantiene
	// `fresh` por compatibilidad con clientes viejos que solo leen eso.
	State string `json:"state"`
	// StateSince: unix SEGUNDOS desde cuándo vale el estado (0 si no se
	// conoce): LastSeen en online/reconnecting/stale, RejectedAt en rejected
	// y enrolledAt en pending.
	StateSince int64 `json:"stateSince,omitempty"`
	// UpdateAvailable: true si el agente reportó una versión distinta de la
	// del binario embebido (agentbin.EmbeddedAgentVersion) → hay upgrade
	// disponible vía POST /api/agents/{slug}/upgrade (Fase 6.3, issue #243).
	// SOLO se marca para routers OpenWrt (type openwrt/glinet): los de tipo
	// managed-switch/external son scrapers que no usan el agente nativo.
	UpdateAvailable bool `json:"updateAvailable"`
	// Upgrade: último paso del self-update en marcha (requested/downloading/
	// swapping/restarting/failed) con su marca de tiempo. null si no hay
	// actividad reciente (#284: progreso en vivo para la UI).
	Upgrade *agentUpgradeInfo `json:"upgrade,omitempty"`
	// RejectedReason: motivo del último 401 (#2211): unauthorized,
	// invalid_signature o stale_payload. Con RejectedAt, la UI puede decir
	// qué mirar (token, versión del agente o reloj) en vez de solo "rechazado".
	RejectedReason string `json:"rejectedReason,omitempty"`
	// Kind: "native" (agente netpulse-agent) o "external" (pusher externo
	// tipo scraper de switch gestionado, #285/#288). Default "native".
	Kind string `json:"kind"`
	// RejectedAt: unix del último push rechazado por autenticación (401,
	// #1717). 0/ausente = sin rechazos pendientes; el primer push válido lo
	// limpia, así que el badge de la UI desaparece solo al recuperar el token
	// (Rearm/Reinstall).
	RejectedAt int64 `json:"rejectedAt,omitempty"`
	// Interval: cadencia de push declarada en segundos (solo externos, #288).
	Interval int `json:"interval,omitempty"`
	// PanelPort: the port the router's own panel answers on, as the agent
	// reports it. The UI links there, and a guessed default is wrong on
	// any router that does not use it. 0 = not reported.
	PanelPort int `json:"panelPort,omitempty"`
}

// agentUpgradeStep es un paso de la historia (timeline de la UI, #284).
type agentUpgradeStep struct {
	Step string `json:"step"`
	Pct  int    `json:"pct,omitempty"`
	Ts   int64  `json:"ts"` // unix segundos
}

// agentUpgradeInfo es el paso de progreso expuesto en GET /api/agents.
type agentUpgradeInfo struct {
	Step  string             `json:"step"`
	Pct   int                `json:"pct,omitempty"` // 0-100 en "downloading"
	Error string             `json:"error,omitempty"`
	Ts    int64              `json:"ts"`              // unix segundos del último reporte
	Steps []agentUpgradeStep `json:"steps,omitempty"` // historia de pasos (#284)
}

// agentUpgradeable: ¿un agente de un router con este type es actualizable?
// Un router openwrt/glinet (o sin type) usa el binario netpulse-agent y es
// actualizable; los de type managed-switch/external NO (son scrapers que no
// usan el agente nativo y no entienden el comando "upgrade").
func agentUpgradeable(typ string) bool {
	return typ == "" || typ == "openwrt" || typ == "glinet"
}

// agentUpdateEligible: ¿procede ofrecer el upgrade en la tabla de flota? El
// tipo descarta los scrapers sin agente nativo, pero desde la migración a
// external (2.49.x) una unidad conserva su agente y el hub sabe quién tiene el
// stream abierto. Sin esta pata la bandera decía "al día" mientras
// upgrade-all sí le mandaba el comando: dos respuestas opuestas para la misma
// unidad (#1883, #1900).
func (s *server) agentUpdateEligible(slug, typ string) bool {
	if agentUpgradeable(typ) {
		return true
	}
	return s.agentHub != nil && s.agentHub.Connected(slug)
}

// routerTypeOf: tipo de la fila routers para el slug ("" si no existe).
func (s *server) routerTypeOf(slug string) string {
	if s.db == nil {
		return ""
	}
	var typ string
	if err := s.db.QueryRow("SELECT type FROM routers WHERE id = ?", slug).Scan(&typ); err != nil {
		return ""
	}
	return typ
}

// routerUpgradeable: variante por slug que consulta la tabla routers. NO usar
// dentro de un bucle con rows abiertos (SetMaxOpenConns(1) → deadlock);
// para listados precarga los types (ver handleAgentsList).
func (s *server) routerUpgradeable(slug string) bool {
	if s.db == nil {
		return true
	}
	var typ string
	if err := s.db.QueryRow("SELECT type FROM routers WHERE id = ?", slug).Scan(&typ); err != nil {
		return true
	}
	return agentUpgradeable(typ)
}

// sshHostFor devuelve el destino SSH (host:port) de un slug desde la tabla de
// routers, o "" si el slug no tiene fila.
func (s *server) sshHostFor(slug string) string {
	if s.db == nil {
		return ""
	}
	for _, rc := range routerstore.ListRouters(s.db.DB) {
		if rc.ID == slug {
			return rc.SSHAddr()
		}
	}
	return ""
}

// handleAgentsList: slugs con token + last_seen + versión.
func (s *server) handleAgentsList(w http.ResponseWriter, r *http.Request) {
	// #2310: sembrar la última URL base buena vista (el panel pide esta lista
	// al abrir la flota). Sin config, es la que usa el auto-upgrade.
	_ = s.agentBaseURL(r)
	out := []agentListItem{}
	// Routers precargados en UNA consulta: con SetMaxOpenConns(1) un QueryRow
	// dentro del bucle de rows de abajo esperaría la conexión que el rows
	// activo mantiene (deadlock). Guardamos id, type, name, host y mac para
	// resolver la asociación agente↔router (#282).
	routerByID := map[string]routerIdentity{}
	if s.db != nil {
		if rows, err := s.db.Query("SELECT id, type, name, host, COALESCE(mac,'') FROM routers"); err == nil {
			for rows.Next() {
				var id, typ, name, host, rawMac string
				if rows.Scan(&id, &typ, &name, &host, &rawMac) == nil {
					mac, _ := macaddr.ParseOrWarn(macWarn, "agent.routers_mac router="+id, rawMac)
					routerByID[id] = routerIdentity{ID: id, Type: typ, Name: name, Host: host, Mac: mac}
				}
			}
			rows.Close()
		}
	}
	if s.db != nil {
		// #1717: rechazos precargados en su propia consulta y ANTES de abrir
		// el cursor de tokens (con SetMaxOpenConns(1) dos rows abiertos a la
		// vez hacen deadlock, misma razón del preload de routers de arriba).
		rejects := map[string]int64{}
		if rrows, rerr := s.db.Query("SELECT key, value FROM kv WHERE key LIKE ?", agentRejectKeyPrefix+"%"); rerr == nil {
			for rrows.Next() {
				var k, v string
				if rrows.Scan(&k, &v) == nil {
					if sec, perr := strconv.ParseInt(v, 10, 64); perr == nil {
						rejects[strings.TrimPrefix(k, agentRejectKeyPrefix)] = sec
					}
				}
			}
			rrows.Close()
		}
		// #2211: el motivo del rechazo, en su propia consulta por la misma
		// razón que los routers (una sola conexión).
		rejectReasons := map[string]string{}
		if qrows, qerr := s.db.Query("SELECT key, value FROM kv WHERE key LIKE ?", agentRejectReasonKeyPrefix+"%"); qerr == nil {
			for qrows.Next() {
				var k, v string
				if qrows.Scan(&k, &v) == nil {
					rejectReasons[strings.TrimPrefix(k, agentRejectReasonKeyPrefix)] = v
				}
			}
			qrows.Close()
		}
		// #2267: fechas de enrolamiento, en su propia consulta por la misma
		// razón que las anteriores (una sola conexión).
		enrolled := map[string]int64{}
		if erows, eerr := s.db.Query("SELECT key, value FROM kv WHERE key LIKE ?", agentEnrolledKeyPrefix+"%"); eerr == nil {
			for erows.Next() {
				var k, v string
				if erows.Scan(&k, &v) == nil {
					if sec, perr := strconv.ParseInt(v, 10, 64); perr == nil {
						enrolled[strings.TrimPrefix(k, agentEnrolledKeyPrefix)] = sec
					}
				}
			}
			erows.Close()
		}
		nowUnix := time.Now().Unix()
		rows, err := s.db.Query("SELECT key FROM kv WHERE key LIKE ? ORDER BY key", agentTokenKeyPrefix+"%")
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var key string
				if rows.Scan(&key) != nil {
					continue
				}
				slug := strings.TrimPrefix(key, agentTokenKeyPrefix)
				item := agentListItem{Slug: slug}
				var payload *probe.Payload
				agentKind := ""
				if s.agents != nil {
					if st := s.agents.Snapshot(slug); st != nil {
						payload = st.Payload
					}
					if seen, version, kind, interval, ok := s.agents.Info(slug); ok {
						ts := seen.Unix()
						item.LastSeen = &ts
						item.Version = version
						agentKind = kind
						switch kind {
						case "external", "netgrip":
							item.Kind = kind
						default:
							item.Kind = "native"
						}
						item.Interval = interval
					}
					_, item.Fresh = s.agents.Fresh(slug)
				}
				item.RejectedAt = rejects[slug]
				item.RejectedReason = rejectReasons[slug]
				// #2267: estado calculado de datos ya existentes (máquina de
				// estados pura). EnrolledAt viene del kv agent.enrolled.<slug>;
				// RejectedAt solo cuenta si > 0 (0 = sin rechazos pendientes).
				var enrolledAt *int64
				if v, ok := enrolled[slug]; ok {
					enrolledAt = &v
				}
				var rejectedAt *int64
				if item.RejectedAt > 0 {
					rejectedAt = &item.RejectedAt
				}
				connected := s.agentHub != nil && s.agentHub.Connected(slug)
				item.State, item.StateSince = agentState(item.LastSeen, rejectedAt, enrolledAt, item.Fresh, connected, nowUnix)
				if payload != nil {
					item.PanelPort = payload.PanelPort
				}
				// #1874: un push event-driven (wireless-only) no trae sección
				// system, y resolver la asociación con el payload actual dejaba
				// el router sin id: la UI pintaba "agente no instalado" con el
				// agente vivo. La identidad retenida por el registry (#852) es
				// la que sobrevive a esos pushes.
				host := ""
				var bridgeMAC macaddr.MAC
				if s.agents != nil {
					host, bridgeMAC, _ = s.agents.Identity(slug)
				}
				if payload != nil && payload.Data.System != nil {
					if b := payload.Data.System.Board; b != nil {
						if h := strings.TrimSpace(b.Hostname); h != "" {
							host = h
						}
					}
					if !bridgeMAC.IsValid() {
						bridgeMAC, _ = macaddr.ParseOrWarn(macWarn, "agent.bridge_mac router="+slug, payload.Data.System.BridgeMAC)
					}
				}
				item.RouterID = resolveAgentRouterIdentity(slug, host, bridgeMAC, routerByID)
				item.Hostname = strings.ToLower(strings.TrimSpace(host))
				// Fase 6.3 (issue #243): upgrade disponible si el agente
				// reporta una versión distinta del binario embebido y el router
				// asociado es actualizable (nativo OpenWrt/GL.iNet).
				matchedType := ""
				if r, ok := routerByID[item.RouterID]; ok {
					matchedType = r.Type
				}
				// #363: un agente embebido en NetGrip se actualiza vía el
				// evento SSE upgrade (NetGrip corre su propio self-update);
				// "hay novedad" = versión reportada < última release de NetGrip.
				// #447: hay upgrade disponible solo si el agente reporta una
				// versión MÁS VIEJA que la del binario embebido, build incluido
				// (mismo criterio que finishIfTarget y upgrade-all: un agente
				// más nuevo que el embebido no está desactualizado).
				if agentKind == "netgrip" {
					item.UpdateAvailable = item.Fresh && item.Version != "" && cmpSemver(netgripLatest(), item.Version) > 0
				} else {
					item.UpdateAvailable = item.Fresh && !agentbin.EmbeddedMismatch() && s.agentUpdateEligible(slug, matchedType) && item.Version != "" && vercmp.CmpBuild(item.Version, agentbin.EmbeddedAgentVersion) < 0
				}
				// #1382: un agente sin pulso reciente (equipo apagado o
				// retirado de la red) no puede actualizarse; marcarlo como
				// pendiente es ruido permanente en la tabla de flota.
				// Progreso en vivo del upgrade (#284), si hay actividad reciente.
				if st, ok := s.upgrades.snapshot(slug); ok {
					ts := st.Ts.Unix()
					info := &agentUpgradeInfo{Step: st.Step, Pct: st.Pct, Error: st.Error, Ts: ts}
					for _, e := range st.History {
						info.Steps = append(info.Steps, agentUpgradeStep{Step: e.Step, Pct: e.Pct, Ts: e.Ts.Unix()})
					}
					item.Upgrade = info
				}
				out = append(out, item)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": out})
}

// routerIdentity es la información mínima de un router para resolver la
// asociación agente↔router sin exponer credenciales.
type routerIdentity struct {
	ID   string
	Type string
	Name string
	Host string
	Mac  macaddr.MAC
}

// resolveAgentRouter devuelve el id del router asociado a un agente a partir
// de un payload suelto (sin acceso al registry). Es la variante que usan los
// llamadores que no tienen la identidad retenida; handleAgentsList y el plan
// de canales usan resolveAgentRouterIdentity con la identidad del registry.
func resolveAgentRouter(slug string, payload *probe.Payload, routers map[string]routerIdentity) string {
	host := ""
	var bridgeMAC macaddr.MAC
	if payload != nil && payload.Data.System != nil {
		bridgeMAC, _ = macaddr.ParseOrWarn(macWarn, "agent.bridge_mac router="+slug, payload.Data.System.BridgeMAC)
		if payload.Data.System.Board != nil {
			host = payload.Data.System.Board.Hostname
		}
	}
	return resolveAgentRouterIdentity(slug, host, bridgeMAC, routers)
}

// resolveAgentRouterIdentity devuelve el id del router asociado a un agente.
// Primero intenta slug == router.id; si no, empareja por bridge MAC y solo usa
// un hostname de board cuando es único (#1334): el hostname suele estar
// duplicado en APs puente idénticos y un match ambiguo no debe inventar una
// asociación. La MAC es la identidad física autoritativa. Recibe host y MAC
// por separado porque el último push puede ser event-driven y no traerlos
// (#1874): ahí se pasan los retenidos por el registry (#852).
func resolveAgentRouterIdentity(slug, host string, bridgeMAC macaddr.MAC, routers map[string]routerIdentity) string {
	if slug != "" {
		if _, ok := routers[slug]; ok {
			return slug
		}
	}
	if bridgeMAC.IsValid() {
		for _, r := range routers {
			if r.Mac == bridgeMAC {
				return r.ID
			}
		}
	}
	norm := func(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
	hostname := norm(host)
	if hostname == "" {
		return ""
	}
	match := ""
	for _, r := range routers {
		if hostname == norm(r.Host) || hostname == norm(r.Name) {
			if match != "" {
				// Hostname duplicado (APs puente idénticos): un hostname
				// ambiguo no se usa para inventar una asociación.
				return ""
			}
			match = r.ID
		}
	}
	return match
}

// forgetAgent borra todo rastro de un slug: token, estado persistido del
// registry, badge de rechazos y la entrada en memoria. Lo usan la baja de
// token y la desinstalación. Sin borrar agent.state.<slug>, el siguiente
// arranque restaura el estado y una unidad que ya no tiene agente emite
// "Agent down - falling back to SSH" (#1979).
func (s *server) forgetAgent(slug string) (tokenRevoked bool) {
	if res, err := s.db.Exec("DELETE FROM kv WHERE key = ?", agentTokenKey(slug)); err == nil {
		if n, _ := res.RowsAffected(); n > 0 {
			tokenRevoked = true
		}
	}
	s.clearAgentReject(slug)
	if _, err := s.db.Exec("DELETE FROM kv WHERE key = ?", agentStateKey(slug)); err != nil {
		log.Printf("[netpulse] warning: could not purge agent state for %s: %v", slug, err)
	}
	// #2267: la fecha de enrolamiento se borra con el agente; si se re-enrola,
	// la nueva alta graba una fecha fresca (no la vieja).
	if _, err := s.db.Exec("DELETE FROM kv WHERE key = ?", agentEnrolledKey(slug)); err != nil {
		log.Printf("[netpulse] warning: could not purge enrollment for %s: %v", slug, err)
	}
	if s.agents != nil {
		s.agents.Forget(slug)
	}
	return tokenRevoked
}

// handleAgentsDelete: revoca el token del slug (el agente recibirá 401 en su
// próximo push) y olvida su estado. 404 si no existía.
func (s *server) handleAgentsDelete(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !agentSlugRe.MatchString(slug) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if !s.forgetAgent(slug) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------------------
// POST /api/agents/{slug}/rearm — Fase 5 (Plan B): reiniciar el servicio
// procd del agente en el router vía SSH (el mismo canal del sondeo). La
// lógica completa vive en el paquete rearmer (compartida con el supervisor
// de auto-rearme); este handler solo mapea errores tipificados a status.
// ---------------------------------------------------------------------------

type rearmResponse struct {
	Slug      string `json:"slug"`
	Restarted bool   `json:"restarted"` // el comando SSH se ejecutó
	Recovered bool   `json:"recovered"` // llegó un push nuevo tras el reinicio
	Message   string `json:"message,omitempty"`
}

func (s *server) handleAgentRearm(w http.ResponseWriter, r *http.Request) {
	// #2112: el rearm reinicia el agente por SSH y espera su push.
	setLongWriteDeadline(w, rearmWriteCeiling)
	slug := r.PathValue("slug")
	if !agentSlugRe.MatchString(slug) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if s.rearmer == nil {
		writeError(w, http.StatusInternalServerError, "db_error")
		return
	}

	res, err := s.rearmer.Rearm(slug)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, rearmResponse{
			Slug: res.Slug, Restarted: res.Restarted, Recovered: res.Recovered, Message: res.Message,
		})
	case errors.Is(err, rearmer.ErrNoDB):
		writeError(w, http.StatusInternalServerError, "db_error")
	case errors.Is(err, rearmer.ErrNoToken):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, rearmer.ErrNoRouter):
		writeError(w, http.StatusConflict, "router_unknown", err.Error())
	case errors.Is(err, rearmer.ErrExternalAgent):
		writeError(w, http.StatusConflict, "not_openwrt", err.Error())
	case errors.Is(err, rearmer.ErrNetgripAgent):
		writeError(w, http.StatusConflict, "netgrip_managed", err.Error())
	case errors.Is(err, rearmer.ErrNoSSH):
		writeError(w, http.StatusServiceUnavailable, "ssh_unavailable", err.Error())
	default:
		var cd rearmer.ErrCooldown
		if errors.As(err, &cd) {
			writeError(w, http.StatusTooManyRequests, "cooldown", cd.Error())
			return
		}
		writeError(w, http.StatusBadGateway, "ssh_failed", err.Error())
	}
}

// ---------------------------------------------------------------------------
// POST /api/agents/{slug}/reinstall — #246: reinstalar el agente en el router
// vía SSH (recupera un agente borrado por update de firmware/desinstalación).
// Replica el flujo de install-agent.sh sin depender del PC del admin:
//   1. Verifica slug + router en la tabla routers.
//   2. Rota el token (genera uno nuevo en claro y persiste su hash en kv).
//   3. Ejecuta por SSH: detecta arch, descarga el binario del propio server
//      (GET /api/agents/{slug}/binary con el token nuevo), lo instala,
//      escribe /etc/netpulse-agent.env, instala el init procd y lo arranca.
//   4. Espera a que el agente vuelva a empujar (misma lógica que el rearm).
// ---------------------------------------------------------------------------

type reinstallResponse struct {
	Slug      string `json:"slug"`
	Token     string `json:"token"` // en claro UNA vez, para reutilizar en el router
	Installed bool   `json:"installed"`
	Recovered bool   `json:"recovered"` // llegó un push nuevo tras la instalación
	Message   string `json:"message,omitempty"`
	// #1894: salida del script de instalación (cola). Sin ella el operador solo
	// veía "exit status 1" en rojo durante unos segundos y nada en el journal.
	Output string `json:"output,omitempty"`
}

// Errores de gate de reinstallAgentSSH, mapeados a códigos HTTP por
// handleAgentReinstall. Compartidos con el camino de upgrade por SSH (#2310).
var (
	errReinstallNoSSH      = errors.New("ssh_unavailable")
	errReinstallNetgrip    = errors.New("netgrip_managed")
	errReinstallNoRouter   = errors.New("router_unknown")
	errReinstallNotOpenWrt = errors.New("not_openwrt")
	// errReinstallNotRecovered: el script salió bien pero el agente no volvió a
	// empujar en la ventana. Para el upgrade por SSH es un fallo, no un éxito
	// silencioso: el operador tiene que verlo.
	errReinstallNotRecovered = errors.New("agent did not push after reinstall")
)

// reinstallDowngradeError lleva la versión reportada para el mensaje 409 de
// downgrade. Es un tipo aparte para que el camino de upgrade por SSH distinga
// "no hagas nada" (agente más nuevo) de un fallo real del SSH.
type reinstallDowngradeError struct{ reported string }

func (e reinstallDowngradeError) Error() string { return "agent downgrade refused" }

// reinstallAgentSSH ejecuta el camino completo de reinstalación por SSH que
// antes vivía entero en handleAgentReinstall: lookup de host, gates de tipo
// (netgrip) y downgrade, targets de sonda, rotación atómica del token,
// runScript con reinstall.ScriptWithTargets, log del output y espera del
// primer push. serverURL vacío → se resuelve desde la config (AGENT_URL >
// PUBLIC_URL). Devuelve el token en claro (la única vez que viaja), la salida
// del script y si el agente volvió a empujar.
func (s *server) reinstallAgentSSH(slug, serverURL string, force bool) (token, output string, recovered bool, err error) {
	if s.db == nil || s.pool == nil {
		return "", "", false, errReinstallNoSSH
	}
	// #363: jamás desplegar el binario standalone sobre un router cuyo
	// agente es el NetGrip embebido (lo destrozaría: duplicado + token roto).
	if s.agentKindOf(slug) == "netgrip" {
		return "", "", false, errReinstallNetgrip
	}
	// #1840: no reinstalar un agente que ya va por delante del binario
	// embebido. El script le dejaría una versión más vieja y perdería fixes
	// sin avisar; force es la confirmación explícita del operador.
	if reported, blocked := s.agentDowngradeBlockedFor(slug, force); blocked {
		return "", "", false, reinstallDowngradeError{reported: reported}
	}
	// Router del slug (tabla routers; mismo host que usa el rearm).
	host := s.sshHostFor(slug)
	if host == "" {
		return "", "", false, errReinstallNoRouter
	}
	// Solo agentes nativos OpenWrt: un dispositivo managed-switch/external es
	// un scraper que no usa el binario netpulse-agent → no se reinstala así.
	if !s.routerUpgradeable(slug) {
		return "", "", false, errReinstallNotOpenWrt
	}
	if serverURL == "" {
		serverURL = s.agentConfigURL()
	}
	// #1204: el env del agente lleva la sonda de latencia ACTIVA (WAN en el
	// gateway, ping al gateway en los APs): el server resuelve el rol desde
	// la tabla routers.
	var targets reinstall.WanTargets
	if s.db != nil {
		rows := routerstore.ListRouters(s.db.DB)
		trows := make([]reinstall.RouterRow, 0, len(rows))
		for _, rc := range rows {
			trows = append(trows, reinstall.RouterRow{ID: rc.ID, Host: rc.Host, IsGateway: rc.IsGateway, AgentInterval: rc.AgentInterval})
		}
		targets = reinstall.TargetsFor(trows, slug)
	}

	before := time.Now()
	var prevSeen time.Time
	if s.agents != nil {
		if seen, _, _, _, ok := s.agents.Info(slug); ok {
			prevSeen = seen
		}
	}

	// Rotar el token de forma ATÓMICA (#630): el script lo instala en el router
	// y, si el SSH falla, se restaura el hash previo en kv — así el agente no
	// se queda empujando un token que el servidor ya no acepta (401 eterno).
	// #1894: la salida del script se captura, no se descarta. Es la única
	// evidencia de qué pasó dentro del router.
	scriptOut := ""
	tok, err := s.rotateAgentTokenAtomic(slug, func(t string) error {
		// FORK: with HTTPS on, the agent moves to it and pins the root.
		trust := tlsmode.AgentTrust(s.tlsMgr, s.fingerprint, serverURL)
		out, runErr := runScript(s.pool, host, reinstall.ScriptWithTargets(slug, t, serverURL, reinstall.ServerFP(serverURL), reinstall.Digests(), targets, trust), 300*time.Second)
		scriptOut = out
		return runErr
	})
	// #1894: al journal SIEMPRE, éxito o fallo, para que el servidor tenga el
	// rastro aunque el operador cierre la pestaña.
	if tail := outputTail(scriptOut, 4000); tail != "" {
		log.Printf("[netpulse:agent] reinstall %s: installation script output:\n%s", slug, tail)
	}
	if err != nil {
		return tok, scriptOut, false, err
	}

	// Esperar a que el agente vuelva a empujar (poll 2s hasta 40s).
	recovered = false
	deadline := time.Now().Add(40 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		if s.agents == nil {
			break
		}
		if seen, _, _, _, ok := s.agents.Info(slug); ok && seen.After(prevSeen) && seen.After(before.Add(-5*time.Second)) {
			recovered = true
			break
		}
	}
	return tok, scriptOut, recovered, nil
}

func (s *server) handleAgentReinstall(w http.ResponseWriter, r *http.Request) {
	// #2112: el handler espera al script y al primer push antes de responder.
	setLongWriteDeadline(w, reinstallWriteCeiling)
	slug := r.PathValue("slug")
	if !agentSlugRe.MatchString(slug) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if s.db == nil || s.pool == nil {
		writeError(w, http.StatusServiceUnavailable, "ssh_unavailable", "el servidor no tiene pool SSH")
		return
	}
	token, output, recovered, err := s.reinstallAgentSSH(slug, s.agentBaseURL(r), r.URL.Query().Get("force") == "1")
	if err != nil {
		var dg reinstallDowngradeError
		switch {
		case errors.Is(err, errReinstallNetgrip):
			writeError(w, http.StatusConflict, "netgrip_managed", "agente embebido en NetGrip: actualiza o reinstala el panel NetGrip en el propio router")
		case errors.As(err, &dg):
			writeError(w, http.StatusConflict, "agent_downgrade_refused",
				"el router corre el agente "+dg.reported+" y este servidor embebe "+agentbin.EmbeddedAgentVersion+"; repite con ?force=1 para forzar")
		case errors.Is(err, errReinstallNoRouter):
			writeError(w, http.StatusConflict, "router_unknown", "no router with that slug in the routers table")
		case errors.Is(err, errReinstallNotOpenWrt):
			writeError(w, http.StatusConflict, "not_openwrt",
				"este dispositivo no usa el agente nativo OpenWrt (scraper); reinstálalo con su propio mecanismo")
		case errors.Is(err, errReinstallNoSSH):
			writeError(w, http.StatusServiceUnavailable, "ssh_unavailable", "el servidor no tiene pool SSH")
		default:
			writeJSON(w, http.StatusBadGateway, map[string]any{
				"error": "ssh_failed", "message": err.Error(), "output": outputTail(output, 8000),
			})
		}
		return
	}
	writeJSON(w, http.StatusOK, reinstallResponse{
		Slug: slug, Token: token, Installed: true, Recovered: recovered,
		Message: map[bool]string{true: "agente instalado y empujando", false: "agente instalado; aún no ha empujado en 40 s"}[recovered],
		Output:  outputTail(output, 8000),
	})
}

// ---------------------------------------------------------------------------
// POST /api/agents/reemit — #1294: re-emitir el env de conexión a TODA la
// flota de agentes nativos SSH-reachable tras un cambio de TLS/HTTPS. El
// reinstall por unidad ya reescribía el env (scheme, CA raíz y pin SPKI
// actuales), pero había que lanzarlo a mano unidad a unidad: activar HTTPS
// después de instalar la flota dejaba los agentes empujando a http para
// siempre. Este endpoint corre la variante ligera (reinstall.EnvScript: solo
// CA + env + restart, sin descargar binario) por cada slug, rotando el token
// de forma atómica igual que el reinstall (#630). Las unidades no
// alcanzables por SSH (NetGrip-embebidos, scrapers) se saltan con su causa.
// ---------------------------------------------------------------------------

type reemitItem struct {
	Slug   string `json:"slug"`
	Status string `json:"status"` // reemitted | ssh_failed | not_openwrt | netgrip_managed | router_unknown
	Error  string `json:"error,omitempty"`
}

func (s *server) handleAgentsReemit(w http.ResponseWriter, r *http.Request) {
	if s.db == nil || s.pool == nil {
		writeError(w, http.StatusServiceUnavailable, "ssh_unavailable", "el servidor no tiene pool SSH")
		return
	}
	slugs, err := s.registeredAgentSlugs()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error")
		return
	}
	// #2112: un SSH por agente, en serie, antes de responder.
	setLongWriteDeadline(w, reemitWriteCeiling(len(slugs)))

	// URL base y trust: mismas reglas que el reinstall por unidad
	// (AGENT_URL > PUBLIC_URL > Host de la petición, #1335).
	serverURL := s.agentBaseURL(r)
	trust := tlsmode.AgentTrust(s.tlsMgr, s.fingerprint, serverURL)

	rows := routerstore.ListRouters(s.db.DB)
	trows := make([]reinstall.RouterRow, 0, len(rows))
	hostOf := map[string]string{}
	for _, rc := range rows {
		trows = append(trows, reinstall.RouterRow{ID: rc.ID, Host: rc.Host, IsGateway: rc.IsGateway, AgentInterval: rc.AgentInterval})
		hostOf[rc.ID] = rc.SSHAddr()
	}

	out := []reemitItem{}
	reemitted := 0
	for _, slug := range slugs {
		item := reemitItem{Slug: slug}
		switch {
		case s.agentKindOf(slug) == "netgrip":
			// #363: el binario standalone destrozaría el embebido de NetGrip.
			item.Status = "netgrip_managed"
		case !s.routerUpgradeable(slug):
			item.Status = "not_openwrt"
		default:
			host := hostOf[slug]
			if host == "" {
				item.Status = "router_unknown"
				break
			}
			t := reinstall.TargetsFor(trows, slug)
			_, err := s.rotateAgentTokenAtomic(slug, func(tok string) error {
				_, runErr := s.pool.Run(host, reinstall.EnvScript(slug, tok, serverURL, reinstall.ServerFP(serverURL), t, trust), 120*time.Second)
				return runErr
			})
			if err != nil {
				item.Status = "ssh_failed"
				item.Error = err.Error()
			} else {
				item.Status = "reemitted"
				reemitted++
			}
		}
		out = append(out, item)
	}
	log.Printf("[netpulse] reemit: env re-emitted to %d/%d agents", reemitted, len(out))
	writeJSON(w, http.StatusOK, map[string]any{
		"agents":    out,
		"reemitted": reemitted,
		"total":     len(out),
		"message":   fmt.Sprintf("env re-emitido a %d de %d agentes", reemitted, len(out)),
	})
}

// ---------------------------------------------------------------------------
// POST /api/agents/{slug}/uninstall — #624: desinstalar el agente nativo del
// router vía SSH y olvidar su token. Es la inversa del reinstall: detiene y
// deshabilita el init procd, borra binario/watchdog/env y la línea de cron,
// y termina borrando el token del slug en kv (el agente ya no empujará).
// Pensado para routers con poco espacio libre (p. ej. UniFi 6 Lite) donde el
// reinstall no cabe y hay que liberar espacio antes de reinstalar.
// ---------------------------------------------------------------------------

type uninstallResponse struct {
	Slug  string `json:"slug"`
	Gone  bool   `json:"gone"`  // el script SSH se ejecutó (agente fuera del router)
	Token bool   `json:"token"` // el token del slug se revocó
}

func (s *server) handleAgentUninstall(w http.ResponseWriter, r *http.Request) {
	// #2112: corre el script de desinstalación antes de responder.
	setLongWriteDeadline(w, uninstallWriteCeiling)
	slug := r.PathValue("slug")
	if !agentSlugRe.MatchString(slug) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if s.db == nil || s.pool == nil {
		writeError(w, http.StatusServiceUnavailable, "ssh_unavailable", "el servidor no tiene pool SSH")
		return
	}
	// Igual que el reinstall: jamás desinstalar un agente embebido en NetGrip
	// (lo gestiona el propio panel NetGrip del router).
	if s.agentKindOf(slug) == "netgrip" {
		writeError(w, http.StatusConflict, "netgrip_managed", "agente embebido en NetGrip: desinstálalo desde el panel NetGrip del propio router")
		return
	}

	// Router del slug (misma resolución de host que usa rearm/reinstall).
	host := s.sshHostFor(slug)
	if host == "" {
		writeError(w, http.StatusConflict, "router_unknown", "no router with that slug in the routers table")
		return
	}
	// Solamente agentes nativos OpenWrt: un managed-switch/external es un
	// scraper sin el binario netpulse-agent → no se desinstala por SSH.
	if !s.routerUpgradeable(slug) {
		writeError(w, http.StatusConflict, "not_openwrt",
			"este dispositivo no usa el agente nativo OpenWrt (scraper); quítalo con su propio mecanismo")
		return
	}

	// Ejecutar la desinstalación en el router (idempotente; margen moderado).
	// #1894: con la salida del script, no solo el error. Uninstall no dejaba
	// ni una línea en el journal y el operador no tenía forma de saber qué
	// había pasado dentro de la unidad.
	out, err := runScript(s.pool, host, uninstall.Script(), 60*time.Second)
	if tail := outputTail(out, 4000); tail != "" {
		log.Printf("[netpulse:agent] uninstall %s: uninstall script output:\n%s", slug, tail)
	}
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"error": "ssh_failed", "message": err.Error(), "output": outputTail(out, 8000),
		})
		return
	}

	// Revocar el token y borrar el estado persistido: el agente ya no volverá
	// a empujar y, tras un reinicio, no debe reaparecer como "caído" (#1979).
	tokenRevoked := s.forgetAgent(slug)

	writeJSON(w, http.StatusOK, uninstallResponse{
		Slug: slug, Gone: true, Token: tokenRevoked,
	})
}

// ---------------------------------------------------------------------------
// POST /api/agents/{slug}/refresh — Fase 7.3: enviar comando refresh al
// agente vía SSE para que haga un sondeo inmediato. Admin solo.
// ---------------------------------------------------------------------------

func (s *server) handleAgentRefresh(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !agentSlugRe.MatchString(slug) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if s.agentHub == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "SSE agentHub no configurado")
		return
	}
	if !s.agentHub.Send(slug, "refresh", map[string]any{}) {
		writeError(w, http.StatusNotFound, "not_found", "el agente "+slug+" no está conectado por SSE")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true})
}

// agentKindOf devuelve el kind del último push del slug ("" si no hay).
func (s *server) agentKindOf(slug string) string {
	if s.agents == nil {
		return ""
	}
	if _, _, kind, _, ok := s.agents.Info(slug); ok {
		return kind
	}
	return ""
}

// ------------------------------------------------------------ netgrip latest --
// netgripLatest resuelve la última release de gnacho/netgrip con cache (TTL):
// los agentes kind=netgrip comparan su versión contra ELLA (el binario
// embebido del server no aplica). Falla de red → cache/"" → sin botón.
// NetgripLatestVersion es la puerta pública para el cableado del check de
// agentes desactualizados (issue #400).
func NetgripLatestVersion() string { return netgripLatest() }

var (
	netgripLatestMu    sync.Mutex
	netgripLatestVer   string
	netgripLatestNext  time.Time                   // antes de esto no se vuelve a preguntar
	netgripLatestFetch = fetchNetgripLatestVersion // sustituible en tests
	netgripLatestURL   = "https://github.com/gnacho/netgrip/releases/latest"
)

const (
	netgripLatestTTL = 5 * time.Minute
	// netgripLatestRetry: espera tras un fallo. Sin ella cada fila de agente,
	// cada check de desactualizado y cada upgrade volvia a preguntar al
	// instante, y con la cuota agotada NetPulse la mantenia agotada (#2561).
	netgripLatestRetry = time.Minute
)

// fetchNetgripLatestVersion lee la ultima release de la redireccion de
// github.com/<repo>/releases/latest a .../releases/tag/vX. Es la web publica y
// NO api.github.com a proposito (#2561, mismo motivo que #956): la API anonima
// tiene cuota de 60 req/h por IP, compartida con todo lo que sale por la misma
// IP publica (routers NetGrip, app movil).
func fetchNetgripLatestVersion() string {
	client := &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequest(http.MethodHead, netgripLatestURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "netpulse-server")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	resp.Body.Close()
	if resp.StatusCode < 300 || resp.StatusCode > 399 {
		return ""
	}
	return tagFromReleaseURL(resp.Header.Get("Location"))
}

var netgripVersionRe = regexp.MustCompile(`^\d+\.\d+\.\d+([.+-][0-9A-Za-z.+-]*)?$`)

// tagFromReleaseURL saca la version de una URL .../releases/tag/vX; "" si la
// URL no tiene esa forma o la etiqueta no parece una version.
func tagFromReleaseURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	const marker = "/releases/tag/"
	i := strings.LastIndex(u.Path, marker)
	if i < 0 {
		return ""
	}
	tag := strings.TrimPrefix(u.Path[i+len(marker):], "v")
	if !netgripVersionRe.MatchString(tag) {
		return ""
	}
	return tag
}

// netgripLatest devuelve la ultima version conocida. Pregunta como mucho una
// vez por TTL si va bien y una vez por netgripLatestRetry si falla; tras un
// fallo sigue sirviendo la ultima version buena.
func netgripLatest() string {
	netgripLatestMu.Lock()
	defer netgripLatestMu.Unlock()
	now := time.Now()
	if now.Before(netgripLatestNext) {
		return netgripLatestVer
	}
	if v := netgripLatestFetch(); v != "" {
		netgripLatestVer = v
		netgripLatestNext = now.Add(netgripLatestTTL)
	} else {
		netgripLatestNext = now.Add(netgripLatestRetry)
	}
	return netgripLatestVer
}

// cmpSemver compara dos versiones x.y.z (-rN se ignora): -1, 0, 1. Malparse
// → 0 (sin señal de novedad). Implementación compartida en internal/vercmp.
func cmpSemver(a, b string) int { return vercmp.Cmp(a, b) }

// handleAgentExecutorToken registra el token del executor de NetGrip (#838).
// Lo llama el propio NetGrip al arrancar: NetPulse lo necesita para delegarle
// ops (p. ej. la propagación de MQTT) sin depender de que haya subido un
// backup de configuración antes.
func (s *server) acceptAgentPush(p *probe.Payload) bool {
	s.pushMu.Lock()
	defer s.pushMu.Unlock()

	key := "agent.last_push_ts." + p.Router
	var last int64
	if s.db != nil {
		var raw string
		if err := s.db.QueryRow("SELECT value FROM kv WHERE key = ?", key).Scan(&raw); err == nil {
			last, _ = strconv.ParseInt(raw, 10, 64)
		}
	}
	if p.Ts <= last {
		return false
	}
	s.agents.Ingest(p)
	if s.db != nil {
		if _, err := s.db.Exec(
			`INSERT INTO kv (key, value) VALUES (?, ?)
			 ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
			key, strconv.FormatInt(p.Ts, 10)); err != nil {
			log.Printf("[netpulse] could not persist last push from %s: %v", p.Router, err)
		}
		// #1717: el primer push válido limpia el badge de rechazos y su motivo.
		s.clearAgentReject(p.Router)
	}
	return true
}

func (s *server) handleAgentExecutorToken(w http.ResponseWriter, r *http.Request) {
	slug := r.Header.Get("X-Router-ID")
	token := bearerToken(r)
	if slug == "" || !s.checkAgentToken(slug, token) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if status := readJSONBody(w, r, &body); status != 0 {
		writeBodyError(w, status, "invalid_json", "invalid json")
		return
	}
	if len(body.Token) == 0 || len(body.Token) > 512 {
		writeError(w, http.StatusBadRequest, "invalid_token", "token must be 1-512 bytes")
		return
	}
	if _, err := s.db.Exec(
		`INSERT INTO kv (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
		"netgrip.executor_token."+slug, body.Token); err != nil {
		writeError(w, http.StatusInternalServerError, "store executor token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "saved"})
}
