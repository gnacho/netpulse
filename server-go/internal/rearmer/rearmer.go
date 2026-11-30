// Package rearmer — Fase 5: rearme de agentes netpulse.
//
// Dos disparadores comparten exactamente la misma lógica de rearme:
//
//  1. Manual (Plan B): POST /api/agents/{slug}/rearm desde la UI.
//  2. Automático: el Supervisor detecta agentes cuyo último push expiró
//     (TTL del registry) y los rearma solo si NETPULSE_AUTO_REARM=1.
//     Nunca rearma un slug sin token registrado y respeta un cooldown por
//     slug para no martillear un router que está roto de verdad.
package rearmer

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/adapters"
	"github.com/gnacho/netpulse/server-go/internal/alerts"
	"github.com/gnacho/netpulse/server-go/internal/reinstall"
	"github.com/gnacho/netpulse/server-go/internal/routerstore"
)

const (
	// Cmd es el comando de reinicio del servicio procd del agente.
	Cmd = "/etc/init.d/netpulse-agent restart"
	// CmdNetgrip (#569): reinicia el servicio NetGrip del router. El agente
	// embebido vive DENTRO del proceso netgrip: reiniciar el servicio recarga
	// el env desde disco (NETPULSE_*) y relanza el agente, lo que recupera un
	// NetGrip cuyo proceso arrastra un token/estado obsoleto en memoria (401s
	// eternos en ingest). NO instala nada sobre el panel: solo lo reinicia.
	// stop explícito + arranque: "restart" de procd puede ser no-op en NetGrip
	// (PID intacto), stop+start es el patrón verificado.
	CmdNetgrip = "/etc/init.d/netgrip stop; sleep 1; /etc/init.d/netgrip start"
	// SSHWait: timeout del comando SSH de reinicio.
	SSHWait = 10 * time.Second
	// PollWait: cuánto esperar el push de vuelta tras el reinicio.
	PollWait = 30 * time.Second
	// Cooldown: anti-martilleo por slug (rearme manual, Fase 5).
	Cooldown = 60 * time.Second
	// AutoCooldownDefault: anti-martilleo del supervisor (10 min por slug:
	// si el rearme automático no lo arregla, el problema no es el proceso).
	AutoCooldownDefault = 600 * time.Second
	// SupervisorIntervalDefault: cadencia del supervisor.
	SupervisorIntervalDefault = 30 * time.Second

	// ReinstallSSHWait: margen del script de instalación (descarga incluida).
	ReinstallSSHWait = 300 * time.Second
	// ReinstallCooldownDefault: anti-martilleo del escalado reinstall del
	// supervisor (#457): 1 h por slug.
	ReinstallCooldownDefault = 3600 * time.Second
)

// TokenPrefix: prefijo de las claves kv que marcan un slug con agente
// registrado. Duplicado de httpapi.agentTokenKeyPrefix a propósito: httpapi
// importa rearmer (no al revés) y el supervisor necesita consultarlo.
const TokenPrefix = "agent.token."

// SSHRunner ejecuta comandos en los routers (adapters.SSHPool en
// producción; fake en tests).
type SSHRunner interface {
	Run(host, cmd string, timeout time.Duration) (string, error)
}

// scriptRunner lo implementa el pool real: manda el script por stdin (#1737).
// Va en su propia interfaz para no obligar a los fakes de test, que solo
// necesitan Run.
type scriptRunner interface {
	RunScript(host, script string, timeout time.Duration) (string, error)
}

// El pool de producción tiene que saber ejecutar por stdin: el script de
// reinstalación pasa de 9000 bytes y dropbear cierra la conexión si viaja por
// argv, sin dejar ni exit status ni stderr (#1737).
var _ scriptRunner = (*adapters.SSHPool)(nil)

// runScript manda el script por stdin cuando el pool lo soporta y cae a Run
// con los fakes de test, que ya prueban el contenido con argv.
func runScript(pool SSHRunner, host, script string, timeout time.Duration) (string, error) {
	if sr, ok := pool.(scriptRunner); ok {
		return sr.RunScript(host, script, timeout)
	}
	return pool.Run(host, script, timeout)
}

// AlertsEngine: mínimo del motor de alertas que necesita el rearmer.
// EmitOrUpdate consolida alertas "en curso" por ID (issue #271): el primer
// fallo crea la alerta; los reintentos la actualizan en vez de duplicar.
type AlertsEngine interface {
	Emit(alerts.AlertEvent) bool
	EmitOrUpdate(alerts.AlertEvent) bool
}

// Result es el resultado de un intento de rearme.
type Result struct {
	Slug      string
	Restarted bool // el comando SSH se ejecutó
	Recovered bool // llegó un push nuevo tras el reinicio
	Message   string
}

// --- helpers de token (atómicos, #630) ----------------------------------------

// newAgentToken genera un token aleatorio de 32 bytes en hex (64 chars).
func newAgentToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (r *Rearmer) readKV(key string) (string, bool) {
	if r.db == nil {
		return "", false
	}
	var v string
	if err := r.db.QueryRow("SELECT value FROM kv WHERE key = ?", key).Scan(&v); err != nil {
		return "", false
	}
	return v, true
}

func (r *Rearmer) writeKV(key, value string) error {
	_, err := r.db.Exec(
		"INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value",
		key, value)
	return err
}

// rotateTokenAtomic instala un token nuevo en el *servidor* (kv), ejecuta
// `apply` (que debe instalarlo en el router) y, si apply falla, restaura el
// hash previo. Así un reinstall/rearme que falle a mitad NO deja al agente
// empujando un token que el servidor ya no acepta (401 eterno, #630).
func (r *Rearmer) rotateTokenAtomic(slug string, apply func(token string) error) error {
	oldHash, hadOld := r.readKV(TokenPrefix + slug)
	token, err := newAgentToken()
	if err != nil {
		return err
	}
	if err := r.writeKV(TokenPrefix+slug, tokenHash(token)); err != nil {
		return err
	}
	if err := apply(token); err != nil {
		// Rollback: restaura el hash previo (o borra la clave si no había).
		if hadOld {
			_ = r.writeKV(TokenPrefix+slug, oldHash)
		} else if r.db != nil {
			_, _ = r.db.Exec("DELETE FROM kv WHERE key = ?", TokenPrefix+slug)
		}
		return err
	}
	return nil
}

// ErrCooldown se devuelve cuando el slug se rearmó hace poco.
type ErrCooldown struct{ Wait time.Duration }

func (e ErrCooldown) Error() string {
	return fmt.Sprintf("rearme reciente; espera %d s", int(e.Wait.Seconds()))
}

// Errores tipificados (el handler HTTP los mapea a 404/409/503).
var (
	ErrNoToken  = fmt.Errorf("that slug has no registered agent")
	ErrNoRouter = fmt.Errorf("no router with that slug in the routers table")
	// ErrExternalAgent: el slug es un pusher EXTERNO (tipo no OpenWrt,
	// p. ej. switch gestionado por beacon): sin SSH, no se instala, no se
	// rearmera ni se actualiza - solo alerta (#291).
	ErrExternalAgent = fmt.Errorf("external agent: no SSH and no rearm")
	// ErrNetgripAgent (#363): el agente de este slug es el NetGrip embebido;
	// no se rearma ni se reinstala desde el servidor.
	ErrNetgripAgent = fmt.Errorf("agent embedded in NetGrip: manage it from the NetGrip panel")
	ErrNoSSH        = fmt.Errorf("the server has no SSH pool (demo mode or missing key)")
	ErrNoDB         = fmt.Errorf("db unavailable")
)

// Rearmer ejecuta rearmes (compartido entre el handler manual y el
// supervisor automático).
type Rearmer struct {
	db       *sql.DB
	agents   *adapters.AgentRegistry
	pool     SSHRunner
	engine   AlertsEngine
	pollWait time.Duration
	cooldown time.Duration

	mu        sync.Mutex
	lastRearm map[string]time.Time

	// FORK: how a reinstalled agent should reach the server (HTTPS). Set
	// once at start-up, possibly after the supervisor is already running.
	trust atomic.Pointer[func(base string) reinstall.Trust]
}

// SetTrust sets how reinstalled agents reach the server. FORK.
func (r *Rearmer) SetTrust(f func(base string) reinstall.Trust) { r.trust.Store(&f) }

// New construye un Rearmer. engine puede ser nil (sin alertas; tests).
// pollWait <= 0 → PollWait.
func New(db *sql.DB, agents *adapters.AgentRegistry, pool SSHRunner, engine AlertsEngine, pollWait time.Duration) *Rearmer {
	if pollWait <= 0 {
		pollWait = PollWait
	}
	return &Rearmer{
		db: db, agents: agents, pool: pool, engine: engine,
		pollWait: pollWait, cooldown: Cooldown, lastRearm: map[string]time.Time{},
	}
}

// SetPollWait ajusta la espera del push de vuelta (solo tests).
func (r *Rearmer) SetPollWait(d time.Duration) {
	if d > 0 {
		r.pollWait = d
	}
}

// SetCooldown ajusta el anti-martilleo manual por slug (solo tests; en prod
// el cooldown del supervisor de 600 s manda y nunca llega a este de 60 s).
func (r *Rearmer) SetCooldown(d time.Duration) {
	if d > 0 {
		r.cooldown = d
	}
}

// nativeAgentType: ¿el tipo de router admite agente nativo (OpenWrt) y por
// tanto rearme/reinstalación por SSH? Los tipos externos (managed-switch,
// p. ej. un switch por beacon) NO: solo alertan.
func nativeAgentType(t string) bool {
	return t == "" || t == "openwrt" || t == "glinet"
}

// Rearm ejecuta un rearme completo del slug. Errores tipificados
// (ErrNoDB, ErrNoToken, ErrNoRouter, ErrNoSSH, ErrExternalAgent,
// ErrCooldown) para que el handler HTTP los mapee a su status; cualquier
// otro error es fallo SSH.
func (r *Rearmer) Rearm(slug string) (Result, error) {
	if r.db == nil {
		return Result{}, ErrNoDB
	}
	// #363 + #569: un agente embebido en NetGrip NO se rearma con el init del
	// agente nativo (el servicio del agente es el propio panel NetGrip).
	// - FRESH (el panel empuja): no hay nada que rearmar → ErrNetgripAgent.
	// - STALE (el panel no reporta): se reinicia el SERVICIO netgrip por SSH
	//   (CmdNetgrip), que recarga el env y relanza el agente embebido; es la
	//   vía de recuperación real para un NetGrip caído (#569).
	cmd := Cmd
	netgripKind := false
	if r.agents != nil {
		if _, _, kind, _, ok := r.agents.Info(slug); ok && kind == "netgrip" {
			if _, fresh := r.agents.Fresh(slug); fresh {
				return Result{}, ErrNetgripAgent
			}
			cmd = CmdNetgrip
			netgripKind = true
		}
	}
	// El slug debe tener token registrado (si no, 404 como DELETE).
	var exists int
	if err := r.db.QueryRow("SELECT COUNT(*) FROM kv WHERE key = ?", TokenPrefix+slug).Scan(&exists); err != nil || exists == 0 {
		return Result{}, ErrNoToken
	}
	// Resolver host del router (tabla routers; misma fuente que el handler
	// original: routerstore.ListRouters).
	host := ""
	for _, rc := range routerstore.ListRouters(r.db) {
		if rc.ID == slug {
			if !nativeAgentType(rc.Type) {
				return Result{}, ErrExternalAgent
			}
			host = rc.SSHAddr()
			break
		}
	}
	if host == "" {
		return Result{}, ErrNoRouter
	}
	if r.pool == nil {
		return Result{}, ErrNoSSH
	}

	// Anti-martilleo por slug (manual).
	r.mu.Lock()
	if last, ok := r.lastRearm[slug]; ok && time.Since(last) < r.cooldown {
		wait := r.cooldown - time.Since(last)
		r.mu.Unlock()
		return Result{}, ErrCooldown{Wait: wait}
	}
	r.lastRearm[slug] = time.Now()
	r.mu.Unlock()

	before := time.Now()
	// Marcar el lastSeen previo para saber si el push que llega es NUEVO.
	var prevSeen time.Time
	if r.agents != nil {
		if seen, _, _, _, ok := r.agents.Info(slug); ok {
			prevSeen = seen
		}
	}

	log.Printf("[netpulse] rearmer: restarting agent service on %s (%s) via SSH, timeout %v",
		slug, host, SSHWait)
	if _, err := r.pool.Run(host, cmd, SSHWait); err != nil {
		log.Printf("[netpulse] rearmer: SSH to %s (%s) failed: %v", slug, host, err)
		return Result{}, fmt.Errorf("could not restart the service on %s: %w", host, err)
	}

	log.Printf("[netpulse] rearmer: service restarted on %s, waiting for a new agent push (up to %v)", slug, r.pollWait)
	recovered := r.waitForPush(slug, prevSeen, before)

	// #630: si reiniciar el proceso no recuperó el agente, puede ser un 401
	// por desincronización de token (el server rotó el token pero el .env del
	// router lo mantiene antiguo). Se regenera el token y se aplica en
	// caliente (reescribe el .env + restart), que es la vía que arregla el
	// desync sin reinstalar.
	// #2208: el agente embebido en NetGrip lee SU env (/etc/netgrip/netpulse.env),
	// no el del agente nativo, así que la rotación va al fichero del panel.
	// Antes un NetGrip con token viejo no se recuperaba nunca: el supervisor
	// reiniciaba el panel cada cooldown y anunciaba una rotación que no hacía.
	if !recovered {
		log.Printf("[netpulse] rearmer: %s did not push after restart - rotating token and rewriting env via SSH (timeout %v)", slug, SSHWait)
		before2 := time.Now()
		prevSeen2 := prevSeen
		if err := r.rotateTokenAtomic(slug, func(t string) error {
			cmdTok := reinstall.TokenPushScript(slug, t)
			if netgripKind {
				cmdTok = reinstall.TokenPushScriptNetgrip(slug, t)
			}
			_, err := r.pool.Run(host, cmdTok, SSHWait)
			return err
		}); err == nil {
			if r.waitForPush(slug, prevSeen2, before2) {
				recovered = true
				log.Printf("[netpulse] rearmer: %s recovered after token rotation", slug)
			} else {
				// #2238: antes este caso quedaba mudo (ni recuperado ni
				// error), y el journal solo enseñaba el intento.
				log.Printf("[netpulse] rearmer: token rotation on %s applied but the agent did not push within %v - check the unit clock and its agent version",
					slug, r.pollWait)
			}
		} else {
			log.Printf("[netpulse] rearmer: token rotation on %s failed: %v", slug, err)
		}
	}

	res := Result{Slug: slug, Restarted: true, Recovered: recovered}
	if recovered {
		res.Message = "servicio reiniciado y el agente volvió a empujar"
		if r.engine != nil {
			r.engine.Emit(alerts.AlertEvent{
				ID:       fmt.Sprintf("alert-agent-rearm-%s-%d", slug, time.Now().UnixMilli()),
				Category: alerts.CatSystem, Urgent: false, Severity: "info",
				Title:       fmt.Sprintf("Agent rearmed on %s", slug),
				Description: "Agent service restarted from the server - the agent is pushing again",
				Type:        alerts.TypeAgentRearmed,
				Vars:        map[string]string{"router": slug},
				Time:        "just now", RouterID: slug,
			})
		}
	} else {
		res.Message = fmt.Sprintf("servicio reiniciado, pero el agente aún no ha empujado en %d s", int(r.pollWait.Seconds()))
	}
	return res, nil
}

// Reinstall reinstala el agente completo en el router vía SSH (#457):
// rota el token, ejecuta el script canónico (binario verificado + config +
// init self-heal + watchdog) y espera el push de vuelta. Es el escalado
// cuando un rearme no recupera el agente (proceso muerto o binario perdido
// por un sysupgrade).
func (r *Rearmer) Reinstall(slug, agentURL string) (Result, error) {
	if r.db == nil {
		return Result{}, ErrNoDB
	}
	if agentURL == "" {
		return Result{}, fmt.Errorf("automatic reinstall without NETPULSE_PUBLIC_URL")
	}
	if r.agents != nil {
		if _, _, kind, _, ok := r.agents.Info(slug); ok && kind == "netgrip" {
			return Result{}, ErrNetgripAgent
		}
	}
	var exists int
	if err := r.db.QueryRow("SELECT COUNT(*) FROM kv WHERE key = ?", TokenPrefix+slug).Scan(&exists); err != nil || exists == 0 {
		return Result{}, ErrNoToken
	}
	host := ""
	for _, rc := range routerstore.ListRouters(r.db) {
		if rc.ID == slug {
			if !nativeAgentType(rc.Type) {
				return Result{}, ErrExternalAgent
			}
			host = rc.SSHAddr()
			break
		}
	}
	if host == "" {
		return Result{}, ErrNoRouter
	}
	if r.pool == nil {
		return Result{}, ErrNoSSH
	}

	// Rotar el token de forma ATÓMICA (#630): el script lo instala en el
	// router; si el SSH falla se restaura el hash previo en kv, así el agente
	// no se queda empujando un token que el servidor ya no acepta.
	before := time.Now()
	var prevSeen time.Time
	if r.agents != nil {
		if seen, _, _, _, ok := r.agents.Info(slug); ok {
			prevSeen = seen
		}
	}
	// #1204: el env del agente lleva la sonda de latencia ACTIVA (WAN en el
	// gateway, ping al gateway en los APs), resuelta de la tabla routers.
	rows := routerstore.ListRouters(r.db)
	trows := make([]reinstall.RouterRow, 0, len(rows))
	for _, rc := range rows {
		trows = append(trows, reinstall.RouterRow{ID: rc.ID, Host: rc.Host, IsGateway: rc.IsGateway, AgentInterval: rc.AgentInterval})
	}
	targets := reinstall.TargetsFor(trows, slug)
	if err := r.rotateTokenAtomic(slug, func(t string) error {
		var trust []reinstall.Trust
		if f := r.trust.Load(); f != nil {
			trust = append(trust, (*f)(agentURL))
		}
		_, err := runScript(r.pool, host, reinstall.ScriptWithTargets(slug, t, agentURL, reinstall.ServerFP(agentURL), reinstall.Digests(), targets, trust...), ReinstallSSHWait)
		return err
	}); err != nil {
		return Result{}, fmt.Errorf("could not install the agent on %s: %w", host, err)
	}

	recovered := r.waitForPush(slug, prevSeen, before)

	res := Result{Slug: slug, Restarted: true, Recovered: recovered}
	if recovered {
		res.Message = "agente reinstalado y empujando"
		if r.engine != nil {
			r.engine.Emit(alerts.AlertEvent{
				ID:       fmt.Sprintf("alert-agent-reinstall-%s-%d", slug, time.Now().UnixMilli()),
				Category: alerts.CatSystem, Urgent: false, Severity: "info",
				Title:       fmt.Sprintf("Agent reinstalled on %s", slug),
				Description: "Full reinstall from the server (binary, config, init and watchdog) - the agent is pushing again",
				Type:        alerts.TypeAgentReinstalled,
				Vars:        map[string]string{"router": slug},
				Time:        "just now", RouterID: slug,
			})
		}
	} else {
		res.Message = fmt.Sprintf("agente reinstalado, pero aún no ha empujado en %d s", int(r.pollWait.Seconds()))
	}
	return res, nil
}

// waitForPush: poll del registry hasta pollWait esperando un push NUEVO.
// Extraído del cuerpo de Rearm para compartirlo con Reinstall.
func (r *Rearmer) waitForPush(slug string, prevSeen, before time.Time) bool {
	deadline := time.Now().Add(r.pollWait)
	pollInterval := 2 * time.Second
	if r.pollWait < pollInterval {
		pollInterval = 50 * time.Millisecond
	}
	for time.Now().Before(deadline) {
		time.Sleep(pollInterval)
		if r.agents == nil {
			return false
		}
		if seen, _, _, _, ok := r.agents.Info(slug); ok && seen.After(prevSeen) && seen.After(before.Add(-5*time.Second)) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Supervisor: auto-rearme tras expiración del TTL (NETPULSE_AUTO_REARM=1)
// ---------------------------------------------------------------------------

// Supervisor vigila el registry de agentes: slug con token registrado cuyo
// último push expiró (TTL) → Rearm con cooldown largo + alerta de fallo si
// no se recupera. Coherente con la regla Fase 10: solo actúa si el usuario
// lo activó explícitamente (flag en .env).
type Supervisor struct {
	rearmer  *Rearmer
	registry *adapters.AgentRegistry
	db       *sql.DB
	engine   AlertsEngine
	interval time.Duration
	cooldown time.Duration

	// Escalado rearm→reinstall (#457): opt-in (NETPULSE_AUTO_REINSTALL=1 y
	// NETPULSE_PUBLIC_URL). Cuando un rearme ejecutado NO recupera el push,
	// se reinstala el agente completo con cooldown propio (1 h por slug).
	autoReinstall     bool
	agentURL          string
	reinstallSlots    map[string]time.Time
	reinstallCooldown time.Duration

	mu    sync.Mutex
	slots map[string]time.Time

	// unknownLogged (#1247): slugs registrados sin fila en la tabla routers
	// (router dado de baja). Se omiten del rearme de forma permanente hasta
	// que el slug vuelva a existir; el log es único por slug para no ruido
	// en cada tick del supervisor.
	unknownLogged map[string]bool

	// failIDs: slug → ID de la alerta de fallo abierta (issue #271). Mientras
	// el incidente persiste, los reintentos actualizan esa misma alerta en vez
	// de insertar una copia cada cooldown. Al recuperarse se borra la entrada
	// y el próximo fallo vuelve a crear una alerta nueva.
	failIDs map[string]string

	stop chan struct{}
	done chan struct{}
}

// NewSupervisor crea el supervisor. interval <= 0 → 30 s; cooldown <= 0 →
// AutoCooldownDefault.
func NewSupervisor(r *Rearmer, registry *adapters.AgentRegistry, db *sql.DB, engine AlertsEngine, interval, cooldown time.Duration) *Supervisor {
	if interval <= 0 {
		interval = SupervisorIntervalDefault
	}
	if cooldown <= 0 {
		cooldown = AutoCooldownDefault
	}
	return &Supervisor{
		rearmer: r, registry: registry, db: db, engine: engine,
		interval: interval, cooldown: cooldown,
		slots: map[string]time.Time{}, failIDs: map[string]string{},
		reinstallSlots: map[string]time.Time{}, reinstallCooldown: ReinstallCooldownDefault,
		unknownLogged: map[string]bool{},
		stop:          make(chan struct{}), done: make(chan struct{}),
	}
}

// EnableReinstall activa el escalado rearm→reinstall del supervisor (#457).
// Requiere agentURL: la URL efectiva con la que los routers descargan el
// binario del servidor (NETPULSE_AGENT_URL o NETPULSE_PUBLIC_URL; #1335).
// cooldown <= 0 → 1 h.
func (s *Supervisor) EnableReinstall(agentURL string, cooldown time.Duration) {
	if cooldown <= 0 {
		cooldown = ReinstallCooldownDefault
	}
	s.autoReinstall = true
	s.agentURL = agentURL
	s.reinstallCooldown = cooldown
}

// Start lanza el loop en una goroutine (no bloquea).
func (s *Supervisor) Start() {
	go s.run()
}

// Stop detiene el loop y espera a que salga.
func (s *Supervisor) Stop() {
	close(s.stop)
	<-s.done
}

func (s *Supervisor) run() {
	defer close(s.done)
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-ticker.C:
			s.CheckOnce()
		}
	}
}

// CheckOnce: una pasada del supervisor (los tests la llaman directamente).
func (s *Supervisor) CheckOnce() {
	if s.registry == nil || s.db == nil || s.rearmer == nil {
		return
	}
	if s.unknownLogged == nil {
		s.unknownLogged = map[string]bool{}
	}
	// Externos (p. ej. switch gestionado por beacon): sin SSH, nunca se
	// rearman. Se resuelven una vez por pasada (misma tabla que Rearm).
	// known (#1247): cualquier slug con fila en routers; los registrados sin
	// fila (router dado de baja, agente fantasma) se omiten del rearme.
	external := map[string]bool{}
	known := map[string]bool{}
	for _, rc := range routerstore.ListRouters(s.db) {
		known[rc.ID] = true
		delete(s.unknownLogged, rc.ID)
		if !nativeAgentType(rc.Type) {
			external[rc.ID] = true
		}
	}
	for _, slug := range s.registeredSlugs() {
		if !known[slug] {
			if !s.unknownLogged[slug] {
				s.unknownLogged[slug] = true
				log.Printf("[netpulse] supervisor: agent %s has no row in routers, skipping rearm (router removed)", slug)
			}
			s.closeFailID(slug)
			continue
		}
		if external[slug] {
			// El Dead Man's Switch ya alerta la caída; aquí solo se ignora.
			s.closeFailID(slug)
			continue
		}
		// Solo rearma si el agente EXPIRÓ (TTL): conocido y último push
		// fuera del TTL. Un slug sin push nunca visto no se rearma (no hay
		// evidencia de que el servicio haya estado vivo).
		if !s.registry.Expired(slug) {
			// El agente volvió a empujar (recuperado sin rearme): si había
			// una alerta de fallo abierta, se cierra el incidente (issue
			// #271) para que el próximo fallo cree una alerta nueva.
			s.closeFailID(slug)
			continue
		}
		if !s.slotFree(slug) {
			continue
		}
		// #2238: si el servidor rechaza los pushes por el reloj del equipo,
		// reiniciar el servicio o rotar el token no arregla nada (el payload
		// se rechaza por su timestamp). Se deja el aviso con el motivo una
		// vez por cooldown y no se toca el router.
		if s.rejectReason(slug) == "stale_payload" {
			s.markSlot(slug)
			log.Printf("[netpulse] supervisor: agent %s is rejected as stale_payload (unit clock) - not rearming, sync the clock", slug)
			s.emitStaleFail(slug)
			continue
		}
		// #890: visibilidad de la estrategia de recuperación — el usuario
		// debe poder seguir qué pasa con un agente caído sin mirar código.
		log.Printf("[netpulse] supervisor: agent %s has no pushes within TTL - rearming via SSH (timeout %v, push wait %v, cooldown %v)",
			slug, SSHWait, PollWait, s.cooldown)
		res, err := s.rearmer.Rearm(slug)
		if err == ErrNetgripAgent {
			// #363: NetGrip embebido: ni rearme ni alerta de rearme (la caída
			// ya la reporta el Dead Man's Switch como cualquier agente).
			s.closeFailID(slug)
			continue
		}
		if err != nil {
			// ErrCooldown (rearme manual reciente), SSH caído, etc.:
			// no consume el slot; se reintenta en el próximo tick.
			var cd ErrCooldown
			if errors.As(err, &cd) {
				log.Printf("[netpulse] supervisor: rearm of %s in cooldown (retry in %v)", slug, cd.Wait)
			} else {
				log.Printf("[netpulse] supervisor: rearm of %s failed: %v (retry in %v)", slug, err, s.cooldown)
			}
			continue
		}
		s.markSlot(slug)
		if res.Recovered {
			log.Printf("[netpulse] supervisor: agent %s recovered by rearm", slug)
			// Rearme con éxito: incidente cerrado.
			s.closeFailID(slug)
			continue
		}
		log.Printf("[netpulse] supervisor: rearm did not recover %s - escalating (token rotation%s)",
			slug, map[bool]string{true: ", luego reinstall si sigue caído", false: ""}[s.autoReinstall && s.agentURL != ""])
		// #457: el rearme no recuperó el agente (proceso muerto o binario
		// perdido). Si el escalado está activo, reinstalación completa con
		// cooldown propio; solo para slugs con preconditions válidas.
		if s.autoReinstall && s.agentURL != "" && s.reinstallSlotFree(slug) {
			log.Printf("[netpulse] supervisor: reinstalling agent on %s via SSH (timeout %v)", slug, ReinstallSSHWait)
			if r2, err := s.rearmer.Reinstall(slug, s.agentURL); err == nil {
				s.markReinstallSlot(slug)
				if r2.Recovered {
					log.Printf("[netpulse] supervisor: agent %s recovered by reinstall", slug)
					s.closeFailID(slug)
					continue
				}
				log.Printf("[netpulse] supervisor: reinstall did not recover %s, next retry after cooldown", slug)
			} else if !isPreconditionError(err) {
				// El intento llegó al SSH y falló (router apagado, red
				// caída): también consume el slot de reinstall.
				log.Printf("[netpulse] supervisor: reinstall of %s failed via SSH: %v (consumes slot, cooldown)", slug, err)
				s.markReinstallSlot(slug)
			} else {
				log.Printf("[netpulse] supervisor: reinstall of %s skipped (precondition): %v", slug, err)
			}
		}
		if s.engine != nil {
			s.emitFail(slug)
		}
	}
}

// isPreconditionError: true para errores de guard (sin token, router
// desconocido, externo, netgrip, sin SSH/DB): no consumen el slot.
func isPreconditionError(err error) bool {
	return errors.Is(err, ErrNoToken) || errors.Is(err, ErrNoRouter) ||
		errors.Is(err, ErrExternalAgent) || errors.Is(err, ErrNetgripAgent) ||
		errors.Is(err, ErrNoSSH) || errors.Is(err, ErrNoDB)
}

// emitFail: alerta consolidada de fallo (issue #271). La primera vez del
// incidente crea la alerta con ID = slug + timestamp del primer fallo; cada
// reintento del MISMO incidente la actualiza (EmitOrUpdate) en vez de
// insertar una copia. Al recuperarse se cierra el incidente (closeFailID) y
// el próximo fallo vuelve a crear una alerta nueva.
func (s *Supervisor) emitFail(slug string) {
	desc := fmt.Sprintf("The supervisor restarted netpulse-agent on %s but the agent has not pushed again; next attempt in %d s", slug, int(s.cooldown.Seconds()))
	// #2211: si el servidor está rechazando los pushes, el motivo manda sobre
	// "reiniciado y no volvió". Un reloj desfasado se ve como agente muerto y
	// ningún rearme lo arregla, así que la alerta tiene que decirlo.
	if reason := s.rejectReason(slug); reason != "" {
		desc = fmt.Sprintf("The supervisor restarted netpulse-agent on %s but its pushes are being rejected (401 %s). %s Next attempt in %d s",
			slug, reason, rejectHint(reason), int(s.cooldown.Seconds()))
	}
	s.emitFailDesc(fmt.Sprintf("Auto-rearm without recovery on %s", slug), slug, desc)
}

// emitStaleFail (#2238): el supervisor NO ha reiniciado nada porque el
// rechazo es por reloj. La descripción no puede decir "reinició y no volvió".
func (s *Supervisor) emitStaleFail(slug string) {
	s.emitFailDesc(fmt.Sprintf("Agent pushes rejected on %s", slug), slug, fmt.Sprintf(
		"Every push from %s is rejected as stale_payload: the unit clock is outside the server's freshness window. Restarting the agent or rotating its token cannot fix a clock, so the supervisor is not rearming it; sync the unit clock. Next check in %d s",
		slug, int(s.cooldown.Seconds())))
}

func (s *Supervisor) emitFailDesc(title, slug, desc string) {
	s.mu.Lock()
	id, ok := s.failIDs[slug]
	if !ok {
		id = fmt.Sprintf("alert-agent-autorearm-fail-%s-%d", slug, time.Now().UnixMilli())
		s.failIDs[slug] = id
	}
	s.mu.Unlock()
	s.engine.EmitOrUpdate(alerts.AlertEvent{
		ID:       id,
		Category: alerts.CatSystem, Urgent: false, Severity: "warn",
		Title:       title,
		Description: desc,
		Type:        alerts.TypeAutoRearmFailed,
		Vars:        map[string]string{"router": slug, "cooldown": fmt.Sprintf("%d", int(s.cooldown.Seconds()))},
		Time:        "just now", RouterID: slug,
	})
}

// rejectReasonPrefix: duplicado de httpapi.agentRejectReasonKeyPrefix a
// propósito (httpapi importa rearmer, no al revés). Valor: motivo del último
// push rechazado con 401 (#2211).
const rejectReasonPrefix = "agent.reject_reason."

// rejectReason devuelve el motivo del último rechazo del slug, o "" si no hay.
func (s *Supervisor) rejectReason(slug string) string {
	if s.db == nil {
		return ""
	}
	var v string
	if err := s.db.QueryRow("SELECT value FROM kv WHERE key = ?", rejectReasonPrefix+slug).Scan(&v); err != nil {
		return ""
	}
	return v
}

// rejectHint traduce el motivo del ingest a la acción que lo arregla.
func rejectHint(reason string) string {
	switch reason {
	case "stale_payload":
		return "The payload timestamp is outside the server's freshness window, so check the unit clock before anything else."
	case "invalid_signature":
		return "The signature does not match, which usually means the agent build is older than this server."
	case "unauthorized":
		return "The token does not match; the rearm has already rotated it, so the unit is not picking the new one up."
	default:
		return "Check the token, the agent version and the unit clock."
	}
}

// closeFailID: borra el ID de fallo abierto del slug (incidente resuelto).
func (s *Supervisor) closeFailID(slug string) {
	s.mu.Lock()
	delete(s.failIDs, slug)
	s.mu.Unlock()
}

// registeredSlugs: slugs con token en kv (agent.token.*).
func (s *Supervisor) registeredSlugs() []string {
	rows, err := s.db.Query("SELECT key FROM kv WHERE key LIKE ?", TokenPrefix+"%")
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var key string
		if rows.Scan(&key) == nil {
			out = append(out, key[len(TokenPrefix):])
		}
	}
	return out
}

// slotFree: ¿pasó el cooldown largo desde el último auto-rearme del slug?
func (s *Supervisor) slotFree(slug string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	last, ok := s.slots[slug]
	return !ok || time.Since(last) >= s.cooldown
}

// markSlot registra el auto-rearme recién ejecutado.
func (s *Supervisor) markSlot(slug string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.slots[slug] = time.Now()
}

// reinstallSlotFree: ¿pasó el cooldown de reinstall desde el último
// intento del slug? (#457)
func (s *Supervisor) reinstallSlotFree(slug string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	last, ok := s.reinstallSlots[slug]
	return !ok || time.Since(last) >= s.reinstallCooldown
}

// markReinstallSlot registra un intento de reinstalación del slug.
func (s *Supervisor) markReinstallSlot(slug string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reinstallSlots[slug] = time.Now()
}
