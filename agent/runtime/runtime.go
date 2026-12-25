// Package runtime expone el bucle del agente NetPulse como paquete público
// para que otras aplicaciones (p. ej. NetGrip) lo embeban sin replicar
// lógica. Run hace todo lo que hacía cmd/netpulse-agent: sondeo local
// (probe), push con Bearer + backoff + buffer RAM acotado, eventos nl80211
// en tiempo real, SSE bidireccional (refresh/apply/upgrade) y modo pairing
// bootstrap. El logger y el estado del agente son observables via Options.
package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gnacho/netpulse/agent/executor"
	"github.com/gnacho/netpulse/agent/internal/heartbeat"
	"github.com/gnacho/netpulse/agent/internal/iwevents"
	"github.com/gnacho/netpulse/agent/internal/push"
	"github.com/gnacho/netpulse/agent/internal/sseclient"
	"github.com/gnacho/netpulse/agent/internal/tlspin"
	"github.com/gnacho/netpulse/agent/probe"
)

const (
	// DefaultInterval: ciclo completo de sistema + wireless + DHCP + FDB (30s).
	DefaultInterval = 30 * time.Second
	// ubusMinGap: tiempo mínimo entre pushes wireless consecutivos disparados
	// por eventos nl80211 (evita martillear al servidor con ráfagas).
	ubusMinGap = 3 * time.Second
)

// Options configura Run. Server/Slug y Token (o PairingToken) son
// obligatorios; Validate los comprueba antes de arrancar.
type Options struct {
	Server       string // URL del servidor ("https://..." o "http://...:3000")
	Token        string // token del equipo (64 hex)
	Slug         string // slug del equipo (agent.token.<slug> en el servidor)
	ServerFP     string // SHA-256 del SPKI del servidor en hex (https obligatorio)
	PairingToken string // modo bootstrap: pairing una vez y salir
	// AllowInsecureCommands permite aceptar comandos privilegiados por HTTP
	// (NETPULSE_ALLOW_INSECURE_COMMANDS=1). Solo para la transicion a HTTPS:
	// el valor por defecto los rechaza y deja el agente reportando.
	AllowInsecureCommands bool
	Interval              time.Duration
	// ScanInterval: mínimo entre scans de vecinos del prober (#699). 0 =
	// probe.DefaultScanInterval; probe.ScanDisabled = sin scans periódicos
	// (env NETPULSE_SCAN_INTERVAL, "0" lo desactiva).
	ScanInterval time.Duration
	// ModemInterval: mínimo entre lecturas del módem WWAN (#2408). 0 =
	// probe.DefaultModemInterval; probe.ModemDisabled = no leerlo
	// (env NETPULSE_MODEM_INTERVAL, "0" lo desactiva).
	ModemInterval time.Duration
	WanTarget     string
	GwTarget      string
	HeartbeatFile string
	EnvFile       string // ruta del env file (para escribir el token tras pairing)
	Version       string // la reporta cada push
	// Kind etiqueta el SABOR del pusher en el payload (#363): "" = agente
	// standalone netpulse-agent; "netgrip" = agente embebido en el panel
	// NetGrip. El servidor lo usa para la UI y para NO reinstalar el
	// binario standalone sobre un NetGrip.
	Kind string

	// PanelPort is the port the embedder's own web panel listens on. It
	// travels with every push so the monitoring side can link to it
	// instead of assuming a default that is wrong as often as not.
	PanelPort int

	// MultiWan lets an embedder (the NetGrip panel) report the uplink policy
	// it manages: which connections exist, which one carries traffic, how
	// the load is split. nil = nothing to report, and the payload then
	// carries no multi-WAN section at all.
	//
	// Called once per full poll. The wireless event push deliberately skips
	// it: an absent section means "no news" to the server, not "no policy",
	// and re-probing the policy on every association would cost more than
	// it tells anyone.
	MultiWan func() *probe.MultiWanInfo

	// OnStatus recibe el estado en cada cambio (arranque, cada push, parada).
	// Nunca rompe el bucle: un panic dentro del callback se recupera.
	OnStatus func(Status)

	// Logger opcional; nil usa slog.Default().
	Logger *slog.Logger

	// ApplyDelegate permite delegar la ejecución de Ops a otro proceso
	// (NetGrip via HTTP local). nil o (ok=false) ejecuta el executor local.
	ApplyDelegate func(ops []executor.Op) (executor.ApplyResult, bool)

	// SelfMQTT informa de que el equipo se expone ÉL MISMO a Home Assistant
	// por MQTT (#832): devuelve (true, node) cuando el panel del equipo (p.
	// ej. NetGrip) tiene su MQTT activado. nil = no informa (agente
	// standalone). Lo lee el embedder en caliente en cada push, así que un
	// cambio en el toggle se refleja sin reiniciar el agente.
	SelfMQTT func() (enabled bool, node string)

	// OnUpgrade sustituye el self-upgrade integrado (evento SSE "upgrade").
	// nil usa el comportamiento estándar: descargar binario + swap + restart.
	OnUpgrade func(data string)

	// OnConfigBackup sustituye el backup de config integrado (evento SSE
	// "config_backup", #1462). nil usa el estándar: sysupgrade -b + subida a
	// POST /api/config-backup. Los embedders (NetGrip) lo sobreescriben para
	// usar su propio módulo de snapshots (netgrip#553).
	OnConfigBackup func(data string)
}

// Status es una foto del agente para que el embedder pinte estado.
type Status struct {
	Running   bool
	PushOk    bool
	LastPush  time.Time
	LastError string
	Slug      string
	Server    string
}

// withMeta añade al payload los metadatos que el embedder puede informar: el
// sabor del pusher (Kind) y, si lo expone, su MQTT propio (#832).
func withMeta(payload *probe.Payload, opts Options) {
	payload.Kind = opts.Kind
	if opts.SelfMQTT != nil {
		enabled, node := opts.SelfMQTT()
		payload.Data.MQTT = &probe.MQTTData{Enabled: enabled, Node: node}
	}
}

// Run ejecuta el bucle del agente hasta que ctx se cancele. Si
// Options.PairingToken está puesto, hace el pairing bootstrap y devuelve.
// proberOptions traduce la configuracion del agente a la del prober. Es una
// funcion aparte y no un literal dentro de Run porque un campo que se parsea
// bien y no se cablea es un fallo mudo: el intervalo del modem (#2408) quedaria
// en cero y la sonda leeria en cada push, que es justo lo que se queria evitar.
func proberOptions(opts Options, activeUplink func() string, internet *probe.InternetMonitor) probe.Options {
	return probe.Options{
		WanPingTarget: opts.WanTarget,
		GwPingTarget:  opts.GwTarget,
		ScanInterval:  opts.ScanInterval,
		ModemInterval: opts.ModemInterval,
		ActiveUplink:  activeUplink,
		Internet:      internet,
		Logger:        opts.logger(),
	}
}

func Run(ctx context.Context, opts Options) error {
	if err := opts.Validate(); err != nil {
		return err
	}
	opts.normalize()

	// #2467: if the previous process died or the router rebooted in the
	// middle of an apply, put the saved config back before running anything.
	executor.ResolvePendingApply()

	if opts.PairingToken != "" {
		return pairWithServer(opts)
	}

	transport, err := tlspin.BuildTransport(opts.Server, opts.ServerFP)
	if err != nil {
		return err
	}
	// #2372: si este arranque es la confirmacion de un upgrade, avisar al
	// servidor antes de entrar en el bucle (o dejar que el guard restaure el
	// binario anterior si la ventana vence sin confirmar).
	confirmPendingUpgrade(opts, transport)
	client := push.New(opts.Server, opts.Token, &http.Client{Timeout: 10 * time.Second, Transport: transport})
	log := opts.logger()
	client.SetLogger(func(format string, args ...any) { log.Debug("[netpulse-agent] " + fmt.Sprintf(format, args)) })

	// lastMultiWan is read by the prober while it builds the WAN section, so
	// the address reported belongs to the connection the policy is using.
	// Written just before each full poll, below.
	var multiWanMu sync.Mutex
	var lastMultiWan *probe.MultiWanInfo
	activeUplink := func() string {
		multiWanMu.Lock()
		defer multiWanMu.Unlock()
		return probe.ActiveUplinkName(lastMultiWan)
	}

	// #335: what to ping arrives in the answer to each push.
	internet := probe.NewInternetMonitor(probe.ShellRunner{})
	client.SetOnAnswer(func(body []byte) { internet.SetPlan(internetPlan(body)) })
	go internet.Run(ctx)

	prober := probe.NewProber(probe.ShellRunner{}, proberOptions(opts, activeUplink, internet))

	a := &agent{opts: opts, log: log, client: client}
	hbFile := opts.HeartbeatFile
	if hbFile == "" {
		hbFile = heartbeat.DefaultFile
	}
	a.hbFile = hbFile

	log.Info("[netpulse-agent] agent started", "version", opts.Version, "slug", opts.Slug, "server", opts.Server, "interval", opts.Interval, "scan_interval", opts.ScanInterval)
	a.setRunning(true)

	// #453: si existe un upgrade de firmware pendiente de un reboot anterior,
	// reportamos el resultado final ahora que el agente ha vuelto.
	checkPendingFirmwareUpgrade(opts, transport)

	// Eventos nl80211 en tiempo real (new/del station): push inmediato de
	// wireless sin esperar al ciclo de sondeo.
	if iwevents.Available() {
		log.Info("[netpulse-agent] iw detectado: suscribiendo a eventos nl80211")
		var lastEventPush time.Time
		var evMu sync.Mutex
		go func() {
			if err := iwevents.Listen(ctx, func(ev iwevents.Event) {
				evMu.Lock()
				since := time.Since(lastEventPush)
				if since < ubusMinGap {
					evMu.Unlock()
					return
				}
				lastEventPush = time.Now()
				evMu.Unlock()
				action := "assoc"
				if !ev.Connected {
					action = "disassoc"
				}
				// Debug: un cliente que va y viene escribe varias de estas
				// por minuto, y en el embedidor (NetGrip) llegan a syslog.
				log.Debug("[netpulse-agent] iw evento", "action", action, "mac", ev.MAC, "iface", ev.Iface)
				payload := prober.BuildWireless(ctx, opts.Slug, opts.Version)
				withMeta(payload, opts)
				payload.PanelPort = opts.PanelPort
				a.pushOnce(ctx, payload)
			}); err != nil {
				log.Warn("[netpulse-agent] iw event ended", "err", err)
			}
		}()
	}

	ex := executor.New(opts.GwTarget, opts.WanTarget)

	// SSE bidireccional: el servidor envía comandos al agente. Reutiliza el
	// mismo transporte (mismo pinning SPKI que el push).
	refreshCh := make(chan struct{}, 1)
	commandCh := make(chan func(), 16)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case fn := <-commandCh:
				fn()
			}
		}
	}()
	enqueue := func(fn func()) {
		select {
		case commandCh <- fn:
		case <-ctx.Done():
		}
	}
	privilegedErr := privilegedEventAllowed(opts.Server, opts.AllowInsecureCommands)
	if privilegedErr != nil {
		log.Warn("[netpulse-agent] comandos privilegiados deshabilitados", "err", privilegedErr)
	}
	enqueuePrivileged := func(event string, fn func()) {
		if privilegedErr != nil {
			log.Warn("[netpulse-agent] comando privilegiado rechazado",
				"event", event, "err", privilegedErr)
			return
		}
		enqueue(fn)
	}
	go func() {
		sse := sseclient.New(opts.Server, opts.Slug, opts.Token,
			&http.Client{Timeout: 0, Transport: transport},
			func(ev sseclient.Event) {
				if ev.Name == "refresh" {
					select {
					case refreshCh <- struct{}{}:
					default:
					}
				}
				if ev.Name == "apply" && ev.Data != "" {
					data := ev.Data
					enqueuePrivileged("apply", func() { a.handleApply(ex, transport, data) })
				}
				if ev.Name == "upgrade" {
					data := ev.Data
					enqueuePrivileged("upgrade", func() {
						if opts.OnUpgrade != nil {
							opts.OnUpgrade(data)
						} else {
							handleUpgrade(opts, transport, data)
						}
					})
				}
				if ev.Name == "firmware_upgrade" && ev.Data != "" {
					data := ev.Data
					enqueuePrivileged("firmware_upgrade", func() { handleFirmwareUpgrade(opts, transport, data) })
				}
				if ev.Name == "config_backup" {
					data := ev.Data
					enqueuePrivileged("config_backup", func() {
						if opts.OnConfigBackup != nil {
							opts.OnConfigBackup(data)
						} else {
							handleConfigBackup(opts, transport)
						}
					})
				}
				log.Debug("[netpulse-agent] SSE evento", "event", ev.Name)
			})
		sse.SetLogger(func(format string, args ...any) { log.Debug("[netpulse-agent] " + fmt.Sprintf(format, args)) })
		sse.Run(ctx)
	}()

	// Ciclo principal: sondeo completo cada Interval o cuando el servidor
	// lo pide (refresh).
	for {
		// The policy first: the prober reads it while building the WAN
		// section, and the payload carries it as its own section.
		var mw *probe.MultiWanInfo
		if opts.MultiWan != nil {
			mw = opts.MultiWan()
		}
		multiWanMu.Lock()
		lastMultiWan = mw
		multiWanMu.Unlock()

		payload := prober.Build(ctx, opts.Slug, opts.Version)
		withMeta(payload, opts)
		payload.PanelPort = opts.PanelPort
		payload.Data.MultiWan = mw
		// With pushes already waiting, this one may end up waiting too, and
		// the same rounds would pile up in every copy.
		if client.Buffered() == 0 {
			payload.Data.Internet = internet.Pending()
		}
		if a.pushOnce(ctx, payload) {
			if n := len(payload.Data.Internet); n > 0 {
				internet.Ack(payload.Data.Internet[n-1].Ts)
			}
		}
		select {
		case <-ctx.Done():
			log.Info("[netpulse-agent] saliendo")
			a.setRunning(false)
			return nil
		case <-refreshCh:
			// refresh inmediato pedido por el servidor. Además del sondeo,
			// forzamos el scan pasivo (no esperar al throttle #591): el
			// usuario está mirando datos frescos de canales.
			prober.ForceScan()
			// Y el survey en vivo (#1214): la lente "Ahora" quiere datos
			// frescos de ocupación.
			prober.ForceSurvey()
		case <-time.After(client.Delay(opts.Interval)):
		}
	}
}

// agent acumula el estado observable del bucle.
type agent struct {
	opts   Options
	log    *slog.Logger
	client *push.Client
	hbFile string

	mu     sync.Mutex
	status Status
}

// pushOnce envía el payload, toca el heartbeat y actualiza el estado. Devuelve
// si el servidor lo ha recibido.
func (a *agent) pushOnce(ctx context.Context, payload *probe.Payload) bool {
	if err := a.client.Push(ctx, payload); err != nil {
		a.log.Warn("[netpulse-agent] push failed", "err", err, "buffered", a.client.Buffered(), "dropped", a.client.Dropped())
		a.setPush(false, err.Error())
		return false
	}
	if err := heartbeat.Touch(a.hbFile, time.Now()); err != nil {
		a.log.Warn("[netpulse-agent] heartbeat error", "err", err)
	}
	a.setPush(true, "")
	return true
}

// internetPlan reads what the server wants measured from the answer to a push.
// An older server says nothing, and nothing is measured.
func internetPlan(body []byte) *probe.InternetPlan {
	var answer struct {
		Internet *probe.InternetPlan `json:"internet"`
	}
	if json.Unmarshal(body, &answer) != nil {
		return nil
	}
	return answer.Internet
}

func (a *agent) setRunning(running bool) {
	a.mu.Lock()
	a.status.Running = running
	a.status.Slug = a.opts.Slug
	a.status.Server = a.opts.Server
	a.mu.Unlock()
	a.emit()
}

func (a *agent) setPush(ok bool, errMsg string) {
	a.mu.Lock()
	a.status.PushOk = ok
	if ok {
		a.status.LastPush = time.Now()
		a.status.LastError = ""
	} else {
		a.status.LastError = errMsg
	}
	a.mu.Unlock()
	a.emit()
}

// emit notifica OnStatus fuera del lock; un panic del callback se recupera
// para que nunca tumbe el bucle del agente.
func (a *agent) emit() {
	if a.opts.OnStatus == nil {
		return
	}
	a.mu.Lock()
	st := a.status
	a.mu.Unlock()
	defer func() { _ = recover() }()
	a.opts.OnStatus(st)
}

// handleApply procesa un comando apply del servidor: parsea las Ops, las
// ejecuta con snapshot+healthcheck+rollback (o delega en NetGrip si
// ApplyDelegate está puesto) y POSTea el resultado.
func (a *agent) handleApply(ex *executor.Executor, transport http.RoundTripper, data string) {
	var payload struct {
		PlanID string            `json:"plan_id"`
		Ops    []executor.Op     `json:"ops"`
		Verify map[string]string `json:"verify,omitempty"`
	}
	if err := jsonUnmarshal(data, &payload); err != nil {
		a.log.Warn("[netpulse-agent] apply: parse error", "err", err)
		return
	}
	if len(payload.Ops) == 0 {
		a.log.Warn("[netpulse-agent] apply: no ops", "plan_id", payload.PlanID)
		return
	}

	a.log.Info("[netpulse-agent] apply started", "plan_id", payload.PlanID, "ops", len(payload.Ops))

	var result executor.ApplyResult
	delegated := false
	if a.opts.ApplyDelegate != nil {
		if cfg, stale := ex.CheckVerify(payload.Verify); stale {
			result = executor.ApplyResult{
				Status: "plan_stale",
				Error:  fmt.Sprintf("config %s changed since the plan was created", cfg),
			}
			delegated = true
			a.log.Info("[netpulse-agent] apply refused: plan stale", "plan_id", payload.PlanID, "config", cfg)
		} else if r, ok := a.opts.ApplyDelegate(payload.Ops); ok {
			result = r
			delegated = true
			a.log.Info("[netpulse-agent] apply delegado a NetGrip", "plan_id", payload.PlanID, "status", result.Status, "ms", result.DurationMs)
		}
	}
	if !delegated {
		result = ex.ApplyWithVerify(payload.Ops, payload.Verify)
		a.log.Info("[netpulse-agent] apply executed by agent", "plan_id", payload.PlanID, "status", result.Status, "ms", result.DurationMs)
	}

	postJSONWithRetry(a.opts, transport, "/api/agents/"+a.opts.Slug+"/apply-result",
		map[string]any{"planId": payload.PlanID, "result": result}, "apply-result")
}

func (o Options) logger() *slog.Logger {
	if o.Logger != nil {
		return o.Logger
	}
	return slog.Default()
}

// normalize sanea Server (sin / final) y ServerFP (hex normalizado).
func (o *Options) normalize() {
	o.Server = strings.TrimRight(o.Server, "/")
	o.ServerFP = tlspin.Normalize(o.ServerFP)
	if o.Interval <= 0 {
		o.Interval = DefaultInterval
	}
}
