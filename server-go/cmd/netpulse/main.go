// NetPulse backend (Go) — entry point (paridad src/index.js):
//
//	loadDotEnv → loadConfig (fail-fast) → openDb (+ migración Node→Go) →
//	ensureSessionSecret → ensureUsers (seed admin) → adapter (stub demo;
//	el live llega con el agente B) → hub SSE → poller → HTTP → graceful
//	shutdown SIGTERM/SIGINT (salvavidas 3 s).
//
// Base de rutas relativas (STATIC_DIR/DATA_DIR/.env): el WORKING DIRECTORY
// del proceso (equivalente al SERVER_ROOT de Node; systemd usa
// WorkingDirectory=/opt/netpulse/server).
package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/adapters"
	"github.com/gnacho/netpulse/server-go/internal/agentbin"
	"github.com/gnacho/netpulse/server-go/internal/alertlang"
	"github.com/gnacho/netpulse/server-go/internal/alerts"
	"github.com/gnacho/netpulse/server-go/internal/apitoken"
	"github.com/gnacho/netpulse/server-go/internal/auth"
	"github.com/gnacho/netpulse/server-go/internal/baselines"
	"github.com/gnacho/netpulse/server-go/internal/channelplan"
	"github.com/gnacho/netpulse/server-go/internal/collectorreader"
	"github.com/gnacho/netpulse/server-go/internal/config"
	"github.com/gnacho/netpulse/server-go/internal/configbackup"
	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/deviceevents"
	"github.com/gnacho/netpulse/server-go/internal/dnsactivity"
	"github.com/gnacho/netpulse/server-go/internal/enroll"
	"github.com/gnacho/netpulse/server-go/internal/firmware"
	"github.com/gnacho/netpulse/server-go/internal/httpapi"
	"github.com/gnacho/netpulse/server-go/internal/mcp"
	"github.com/gnacho/netpulse/server-go/internal/mqttpub"
	"github.com/gnacho/netpulse/server-go/internal/ntfy"
	"github.com/gnacho/netpulse/server-go/internal/orchestr"
	"github.com/gnacho/netpulse/server-go/internal/pathanalysis"
	"github.com/gnacho/netpulse/server-go/internal/poller"
	"github.com/gnacho/netpulse/server-go/internal/push"
	"github.com/gnacho/netpulse/server-go/internal/rearmer"
	"github.com/gnacho/netpulse/server-go/internal/reinstall"
	"github.com/gnacho/netpulse/server-go/internal/rintegration"
	"github.com/gnacho/netpulse/server-go/internal/roamevents"
	"github.com/gnacho/netpulse/server-go/internal/routerstore"
	"github.com/gnacho/netpulse/server-go/internal/sharelink"
	"github.com/gnacho/netpulse/server-go/internal/speedtest"
	"github.com/gnacho/netpulse/server-go/internal/sse"
	"github.com/gnacho/netpulse/server-go/internal/sshkey"
	"github.com/gnacho/netpulse/server-go/internal/staticspa"
	"github.com/gnacho/netpulse/server-go/internal/telegram"
	"github.com/gnacho/netpulse/server-go/internal/telemetry"
	"github.com/gnacho/netpulse/server-go/internal/tlscert"
	"github.com/gnacho/netpulse/server-go/internal/tlsmode"
	"github.com/gnacho/netpulse/server-go/internal/updater"
	"github.com/gnacho/netpulse/server-go/internal/webhook"
	"github.com/gnacho/netpulse/server-go/internal/wifisle"
)

// Timeouts de http.Server (issue #210): ReadTimeout/WriteTimeout acotan una
// conexión lenta (slowloris) sin cuerpo. Los endpoints SSE (/api/stream y
// /api/agents/{slug}/stream) son conexiones largas que escriben de forma
// continua: su write deadline se extiende vía http.ResponseController antes
// de delegar en el handler (con WriteTimeout plano, la conexión moriría a los
// 15 s aunque hubiera heartbeats).
const (
	serverReadTimeout  = 15 * time.Second
	serverWriteTimeout = 15 * time.Second
	sseWriteTimeout    = 24 * time.Hour
)

// isSSEStreamPath devuelve true para los endpoints SSE de larga duración.
func isSSEStreamPath(p string) bool {
	// FORK: /api/update/stream is an SSE stream too; with the normal write
	// timeout it was cut every time and the update dialog fell back to
	// polling.
	if p == "/api/stream" || p == "/api/update/stream" {
		return true
	}
	return strings.HasPrefix(p, "/api/agents/") && strings.HasSuffix(p, "/stream")
}

// webhookHostForLog devuelve solo el host del webhook para el log de arranque:
// la URL completa puede incrustar credenciales (https://user:pass@host) y
// acabarían en el log (issue #217).
func webhookHostForLog(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return "(no host)"
	}
	return u.Host
}

// withSSEWriteTimeout extiende el write deadline para los endpoints SSE: el
// server lo fija a WriteTimeout al leer la petición y, sin este override, una
// conexión SSE se cerraría a los 15 s.
func withSSEWriteTimeout(next http.Handler, long time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isSSEStreamPath(r.URL.Path) {
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(long))
		}
		next.ServeHTTP(w, r)
	})
}

// newHTTPServer construye un http.Server con los timeouts comunes (issue #210).
// Compartido entre el listener HTTP de PORT y el listener HTTPS adicional (#696).
// listenAddr joins the configured bind address and port. An empty bind keeps
// the historical all-interfaces listener.
func listenAddr(bind string, port int) string {
	if bind == "" {
		return fmt.Sprintf(":%d", port)
	}
	return net.JoinHostPort(bind, strconv.Itoa(port))
}

func newHTTPServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       serverReadTimeout,
		WriteTimeout:      serverWriteTimeout,
		IdleTimeout:       2 * time.Minute,
	}
}

// #2058: systemd's journal already stamps every line with the date and the
// time, and the default prefix of the log package wrote a second one in front
// of it. JOURNAL_STREAM is set for any process whose output goes to the
// journal, so the prefix is dropped only there: in a terminal or in a
// redirected file that timestamp is the only one there is.
func configureLogging() {
	if os.Getenv("JOURNAL_STREAM") != "" {
		log.SetFlags(0)
	}
}

func main() {
	configureLogging()
	if err := run(); err != nil {
		log.Printf("[netpulse] fatal error during startup: %v", err)
		os.Exit(1)
	}
}

func run() error {
	serverStarted := time.Now()
	serverRoot, err := os.Getwd()
	if err != nil {
		return err
	}
	config.LoadDotEnv(serverRoot + "/.env")
	// Fase 9 (R5): en on-box la config vive en /etc/config/netpulse. El
	// loader la traduce a entorno SIN pisar lo ya presente — precedencia:
	// entorno real > .env > UCI > defaults. Fail-soft: sin uci se sigue.
	if os.Getenv("NETPULSE_ONBOX") == "1" {
		if err := config.LoadUCIEnv(); err != nil {
			log.Printf("[netpulse] warning: UCI config not loaded (%v), continuing with environment/defaults", err)
		}
	}
	envMap := config.FromEnviron()
	cfg, err := config.Load(envMap, serverRoot)
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
	// Auditoría de seguridad #1: la IP confiable (XFF) solo si TRUST_PROXY.
	auth.SetTrustProxy(cfg.TrustProxy)

	// Fase 9 (R6) REVISADO por #1700: TODOS los despliegues (on-box
	// incluido) usan el mismo motor SQLite WAL + synchronous=NORMAL +
	// temp_store=MEMORY. El DELETE+FULL de la Fase 9 R6 escribía ~3,3x más
	// en flash/USB (45 GB/día medidos con la misma flota que en WAL da
	// 13,7 GB/día): cada transacción reescribía páginas + journal y el
	// journal de ext4 duplicaba cada byte. WAL no se corrompe con un corte
	// de luz, solo pierde los commits aún no sincronizados (docs de
	// PRAGMA synchronous: "NORMAL is a good choice for most applications
	// running in WAL mode"). NETPULSE_DB_ROLLBACK_JOURNAL=1 restaura el
	// modo anterior.
	var dbOpts []db.OpenOption
	if cfg.DBRollbackJournal {
		dbOpts = append(dbOpts, db.WithRollbackJournal())
	}
	dbOpts = append(dbOpts, db.WithTempStore(cfg.DBTempStore))
	dbHandle, err := db.Open(cfg.DBDir, dbOpts...)
	if err != nil {
		return err
	}
	if err := ensureDataLayout(cfg.DataDir); err != nil {
		return err
	}

	// Modo mantenimiento: `-rollup` ejecuta el rollup nocturno de la escalera
	// de retención y sale. Con `-rollup-repair` primero purga metrics_buckets
	// y metrics_daily (útil tras un rollup previo mal formado, issue #54).
	if os.Getenv("NETPULSE_ROLLUP") == "1" {
		if os.Getenv("NETPULSE_ROLLUP_REPAIR") == "1" {
			log.Print("[netpulse] rollup: purgando metrics_buckets y metrics_daily")
			if _, err := dbHandle.Exec("DELETE FROM metrics_buckets"); err != nil {
				return err
			}
			if _, err := dbHandle.Exec("DELETE FROM metrics_daily"); err != nil {
				return err
			}
		}
		log.Print("[netpulse] rollup: running NightlyJob (5 min buckets + daily)")
		dbHandle.NightlyJob()
		_ = dbHandle.Close()
		log.Print("[netpulse] rollup: OK")
		os.Exit(0)
	}

	secret, err := auth.EnsureSessionSecret(dbHandle, cfg)
	if err != nil {
		return err
	}
	// Fase 9 (R4): bootstrap on-box sin AUTH_PASS. Solo en el PRIMER
	// arranque (sin usuarios): se genera una contraseña aleatoria, se
	// intenta persistir en UCI (netpulse.server.auth_pass) y se imprime UNA
	// vez en el log (logread). Con usuarios ya creados no se toca nada:
	// EnsureUsers es no-op y el login usa el hash de la DB.
	if cfg.Onbox && cfg.AuthPass == "" {
		n, err := auth.CountUsers(dbHandle)
		if err != nil {
			return fmt.Errorf("onbox: contando usuarios: %w", err)
		}
		if n == 0 {
			pass, err := config.GenerateInitialPassword()
			if err != nil {
				return fmt.Errorf("onbox: generating initial password: %w", err)
			}
			cfg.AuthPass = pass
			if err := config.PersistUCIAuthPass(pass); err != nil {
				log.Printf("[netpulse] onbox: auth_pass NOT persisted in UCI (%v): copy it from the log NOW", err)
			} else {
				log.Print("[netpulse] onbox: auth_pass saved in UCI (uci get netpulse.server.auth_pass)")
			}
			log.Print("[netpulse] ==================================================")
			log.Print("[netpulse] ONBOX first boot - webapp credentials")
			log.Printf("[netpulse]   usuario:    %s", cfg.AuthUser)
			log.Printf("[netpulse]   password: %s", pass)
			log.Print("[netpulse] ==================================================")
		}
	}
	if err := apitoken.EnsureSchema(dbHandle); err != nil {
		return fmt.Errorf("api tokens schema: %w", err)
	}
	if err := auth.EnsureUsers(dbHandle, cfg); err != nil {
		return err
	}
	tokenStore := apitoken.NewStore(dbHandle, secret)
	if err := sharelink.EnsureSchema(dbHandle); err != nil {
		return fmt.Errorf("share links schema: %w", err)
	}
	shareStore := sharelink.NewStore(dbHandle, secret)
	if err := enroll.EnsureSchema(dbHandle); err != nil {
		return fmt.Errorf("enroll codes schema: %w", err)
	}
	enrollStore := enroll.NewStore(dbHandle, secret)
	var collReader *collectorreader.Reader
	if collPath := os.Getenv("COLLECTOR_DB"); collPath != "" {
		if cr, err := collectorreader.Open(collPath); err != nil {
			log.Printf("[netpulse] warning: collector sidecar unavailable (%v)", err)
		} else {
			collReader = cr
			log.Printf("[netpulse] collector sidecar: %s", collPath)
		}
	} else {
		// #2429: sin COLLECTOR_DB el servidor ignora al colector, y el síntoma
		// (la UI sin datos del colector) es idéntico al de un colector recién
		// arrancado, así que nadie lo nota. Medido: un colector sano al lado
		// con 397.230 buckets escritos que nada leía.
		log.Printf("[netpulse] no collector sidecar configured (COLLECTOR_DB unset): collector series will not be served")
	}
	if err := wifisle.EnsureSchema(dbHandle); err != nil {
		return fmt.Errorf("wifi sle schema: %w", err)
	}
	wifiSLE := wifisle.NewStore(dbHandle)
	if err := pathanalysis.EnsureSchema(dbHandle); err != nil {
		return fmt.Errorf("path analysis schema: %w", err)
	}
	pathStore := pathanalysis.NewStore(dbHandle)
	// Baselines por hora de la semana (#333/#2291): el poller las alimenta y
	// GET /api/baselines las publica. Sin consumidor de alertas todavía.
	baseStore := baselines.NewStore(dbHandle)
	// Cubre los returns tempranos de run(). El camino de SIGTERM lo hace
	// explícito antes de cerrar la BD: un defer aquí correría después del
	// Close y el INSERT fallaría en silencio (#2299).
	defer baseStore.Flush()
	cfgBackup, err := configbackup.NewStore(dbHandle)
	if err != nil {
		return fmt.Errorf("config backup schema: %w", err)
	}
	fwStore := firmware.NewStore(dbHandle.DB)

	// Channel plan (#452/#475): la tabla wifi_scans la crea db.Open; el store
	// la envuelve. Sin esto la ruta /api/wifi/channel-plan nunca se registra
	// (not_found en la UI) y la ingesta descarta los scans en silencio.
	chPlan := channelplan.NewStore(dbHandle.DB)
	// Los scans llegan con cada push de cada agente y las consultas miran
	// 24h: sin purga la tabla crecería sin límite. Retención 48h, barrido 6h.
	go pruneWifiScans(chPlan)

	// Clave SSH propia para sondear routers (se genera la primera vez)
	if err := sshkey.EnsureKeypair(cfg.SSHKeyPath); err != nil {
		log.Printf("[netpulse] warning: could not generate SSH key: %v", err)
	}
	// Bootstrap de routers: tabla vacía → ROUTERS_JSON o autodetección
	if n := routerstore.NormalizeExternalHosts(dbHandle.DB); n > 0 {
		log.Printf("[netpulse] normalized the host of %d external units (#1968)", n)
	}
	routers := routerstore.EnsureInitialRouters(dbHandle.DB, cfg)

	// Adapter: DEMO_MODE=1 → demo (dataset canónico + random walk);
	// live → sondeo real (SSH/ubus) de los routers configurados.
	// Registry de agentes nativos (Fase 3): en live alimenta el adapter
	// live-agent (Tier 2 con degrade a SSH); en demo solo registra pushes
	// (last_seen/versión para GET /api/agents) sin tocar el dataset canónico.
	agentTTL := adapters.AgentTTLDefault
	if v := os.Getenv("NETPULSE_AGENT_TTL_S"); v != "" {
		if sec, err := strconv.Atoi(v); err == nil && sec > 0 {
			agentTTL = time.Duration(sec) * time.Second
		}
	}
	agentReg := adapters.NewAgentRegistry(agentTTL)
	// #1082: los agentes conocen sus propios BSSIDs (dawn/usteer local);
	// el channel-plan los usa para no contar las propias como vecinas.
	chPlan.SetOwnSeeds(agentReg.LocalBssids)
	var adapter adapters.Snapshotter
	var sshPool *adapters.SSHPool
	var eventsCollector *roamevents.Collector
	// #2078: ingesta del query log de AdGuard (agregado por dispositivo y
	// dominio). Solo en modo live: en demo no hay AdGuard al que preguntar.
	var dnsIng *dnsactivity.Ingestor
	ctxDNS, cancelDNS := context.WithCancel(context.Background())
	defer cancelDNS()
	if cfg.DemoMode {
		// Volatile: el dataset demo es sintético; no se persiste ni restaura
		// el log de alertas (issue #798).
		adapter = adapters.NewDemo(alerts.NewVolatile(dbHandle, nil))
	} else {
		// Fase 8.2 (R8): restaurar el último push persistido de cada agente
		// (kv agent.state.<slug>) para que lastSeen/versión sobrevivan a un
		// reinicio. El siguiente push del agente refresca el estado igual.
		restore := httpapi.NewStateRestorer(dbHandle)
		restore(agentReg)
		pool, err := adapters.NewSSHPool(cfg.SSHKeyPath)
		if err != nil {
			log.Printf("[netpulse] warning: SSH pool unavailable (%v), serving demo dataset", err)
			adapter = adapters.NewDemo(alerts.NewVolatile(dbHandle, nil))
		} else {
			sshPool = pool
			live := adapters.NewLive(cfg, dbHandle, routers, pool)
			live.SetAgents(agentReg)
			// Issue #400: versión de referencia para el check de agente
			// desactualizado. Native → binario embebido (sin binarios
			// embebidos no hay señal válida); netgrip → última release
			// pública de NetGrip; external → "" (nunca alerta).
			live.SetAgentLatestSource(func(kind string) string {
				switch kind {
				case "netgrip":
					return httpapi.NetgripLatestVersion()
				case "external":
					return ""
				default:
					if agentbin.HasBinaries() {
						return agentbin.EmbeddedAgentVersion
					}
					return ""
				}
			})
			// #2419: check de colector desactualizado. La referencia es la
			// versión del servidor (mismo repo que el colector); la versión
			// observada sale de la BD del colector, ya abierta de solo lectura.
			live.SetServerVersionSource(func() string { return httpapi.Version })
			live.SetCollectorVersionSource(func() (string, bool) {
				if collReader == nil {
					return "", false
				}
				info, err := collReader.Info()
				if err != nil {
					return "", false
				}
				return info.Version, true
			})
			// Dead Man's Switch (P6): periodo de confirmación antes de
			// alertar caída de agente (default 3 min, config por env).
			if v := os.Getenv("NETPULSE_AGENT_DOWN_CONFIRM_S"); v != "" {
				if sec, err := strconv.Atoi(v); err == nil && sec > 0 {
					live.SetAgentDownConfirm(time.Duration(sec) * time.Second)
				}
			}
			adapter = live
			// #2078: el query log se agrega en el servidor, nunca se guarda
			// crudo. El provider se resuelve en cada tick: la integración se
			// puede configurar o apagar sin reiniciar.
			dnsIng = dnsactivity.NewIngestor(func() dnsactivity.Source {
				std, gl := live.AdguardClients()
				if std == nil && gl == nil {
					return nil
				}
				return adapters.AdGuardSource{Std: std, GL: gl}
			}, dnsactivity.NewStore(dbHandle.DB), dbHandle.DB)
			// Fase 14.5: collector continuo de eventos hostapd/DAWN.
			// Goroutine dedicada cada 60s, lee logread por router y
			// persiste en roam_events con dedup. Solo en modo live.
			eventsCollector = roamevents.NewCollector(dbHandle.DB, sshPool, func() []roamevents.RouterHost {
				out := []roamevents.RouterHost{}
				for _, r := range routerstore.ListRouters(dbHandle.DB) {
					out = append(out, roamevents.RouterHost{
						ID: r.ID, Host: r.Host, Addr: r.SSHAddr(), Name: r.Name, AgentOnly: r.AgentOnly,
						Type: r.Type, Disabled: r.Disabled,
					})
				}
				return out
			})
		}
	}

	// Web Push (Bloque C): par VAPID en kv (primer arranque) + Notifier
	// asíncrono conectado al motor de alertas del adapter (solo eventos
	// urgentes que pasan config). Si falla, el resto del servidor sigue.
	var pushNotifier *push.Notifier
	if pub, priv, err := push.EnsureVAPIDKeys(dbHandle); err != nil {
		log.Printf("[netpulse] warning: Web Push disabled (%v)", err)
	} else {
		pushNotifier = push.NewNotifier(dbHandle, pub, priv)
		// #1974: Apple rechaza un sub mailto:localhost con 403 BadJwtToken.
		subj := push.SubjectFor(os.Getenv("NETPULSE_VAPID_SUBJECT"), cfg.PublicURL)
		pushNotifier.SetSubject(subj)
		log.Printf("[netpulse] web push VAPID subject: %s", subj)
	}

	// Webhook saliente (Fase 8.7b): si WEBHOOK_URL está configurado, las
	// alertas urgentes también se envían a esa URL (HMAC + retry + DLQ).
	var webhookNotifier *webhook.Notifier
	if cfg.Webhook != nil && cfg.Webhook.Enabled {
		webhookNotifier = webhook.NewNotifier(*cfg.Webhook, dbHandle)
		log.Printf("[netpulse] outgoing webhook active: %s", webhookHostForLog(cfg.Webhook.URL))
	}

	// Telegram (#326): transport nativo si está configurado en kv.
	var telegramNotifier *telegram.Notifier
	tgKV := &mainKVAdapter{db: dbHandle.DB}
	tgCfg := telegram.LoadConfig(tgKV)
	if tgCfg.Enabled && tgCfg.BotToken != "" && tgCfg.ChatID != "" {
		telegramNotifier = telegram.NewNotifier(tgKV)
		log.Printf("[netpulse] telegram active: chat %s", tgCfg.ChatID)
	}

	// ntfy (#766): el notifier vive SIEMPRE (el worker decide por config en
	// cada evento): activable desde la UI sin reiniciar el servicio.
	ntfyNotifier := ntfy.NewNotifier(&mainKVAdapter{db: dbHandle.DB})
	if ntfyCfg := ntfy.LoadConfig(&mainKVAdapter{db: dbHandle.DB}); ntfyCfg.Enabled && ntfyCfg.Topic != "" {
		log.Printf("[netpulse] ntfy active: %s/%s", ntfyCfg.Server, ntfy.MaskTopic(ntfyCfg.Topic))
	}

	// Notifier compuesto: push + webhook + telegram + ntfy (SetNotifier solo admite UNO).
	// OJO nil-encapsulado (issue #57): meter un `(*webhook.Notifier)(nil)` en
	// la cadena lo empaqueta en la interfaz con tipo pero valor nil → la
	// interfaz NO es nil y `if n != nil` de notifierChain no lo filtra →
	// panic al Notify. Filtrar ANTES de empaquetar.
	var notifyChain alerts.Notifier
	if pushNotifier != nil || webhookNotifier != nil || telegramNotifier != nil || ntfyNotifier != nil {
		// #874: el filtro de urgencia vive en cada canal (default: solo
		// urgentes, comportamiento de siempre). El engine dispara todo lo que
		// pasa config; cada gate recorta según su kv <canal>.urgent_only.
		kv := &mainKVAdapter{db: dbHandle.DB}
		chain := notifierChain{}
		if pushNotifier != nil {
			chain = append(chain, urgencyGate{n: pushNotifier, kv: kv, key: "push.urgent_only"})
		}
		if webhookNotifier != nil {
			chain = append(chain, urgencyGate{n: webhookNotifier, kv: kv, key: "webhook.urgent_only"})
		}
		if telegramNotifier != nil {
			chain = append(chain, integrationGate{
				n:   urgencyGate{n: telegramNotifier, kv: kv, key: "telegram.urgent_only"},
				kv:  kv,
				key: "settings.integrations.telegram",
			})
		}
		if ntfyNotifier != nil {
			chain = append(chain, integrationGate{
				n:   urgencyGate{n: ntfyNotifier, kv: kv, key: "ntfy.urgent_only"},
				kv:  kv,
				key: "settings.integrations.ntfy",
			})
		}
		notifyChain = chain
	}

	// Dependencia sse↔poller resuelta con un holder (como index.js:40-45).
	var p *poller.Poller
	hub := sse.NewHub(dbHandle, cfg.MaxSSEClients, func() any {
		if p == nil {
			return nil
		}
		return p.LastOverview()
	})
	p = poller.New(adapter, dbHandle, hub, time.Duration(cfg.PollIntervalSec)*time.Second)
	p.SetBaselines(baseStore)

	// Estáticos: STATIC_DIR explícito → disco; si no → dist embebido.
	staticDir := ""
	if _, set := envMap["STATIC_DIR"]; set {
		staticDir = cfg.StaticDir
	}
	static := staticspa.New(staticDir)

	// #888/#889: los pushes (ntfy/telegram/webhook/push) salen traducidos al
	// idioma del ajuste alerts.lang, con los catálogos embebidos del dist.
	// El wrap debe hacerse DESPUÉS de construir la cadena y de tener el FS.
	if notifyChain != nil {
		mainKV := &mainKVAdapter{db: dbHandle.DB}
		alertlang.SetLocalesFS(staticspa.LocalesFS())
		adapter.AlertsEngine().SetNotifier(alertlang.Notifier(mainKV, notifyChain))
	}

	// Actualizador: repoRoot = padre de serverRoot (paridad index.js:49-53).
	// La versión embebida (httpapi.Version) se usa para comparar contra el
	// último release tag en modo estable (layout install.sh). ConDataDir
	// habilita el auto-apply estable (#480): staging y marcadores en DATA_DIR.
	upd := updater.New(filepath.Clean(filepath.Join(cfg.ServerRoot, "..")), cfg.GithubRepo, cfg.GithubToken, httpapi.Version, dbHandle.DB).
		WithDataDir(cfg.DataDir)

	// Fase 10: motor de orquestación (plan→apply→state).
	orchMgr := orchestr.New(dbHandle)

	// Rearmer compartido (endpoint manual + supervisor de auto-rearme).
	// El supervisor solo arranca con NETPULSE_AUTO_REARM=1 y en modo live
	// con pool SSH: nada autónomo sobre equipamiento de red sin opt-in
	// explícito (regla Fase 10).
	rearmEngine := adapter.AlertsEngine()
	arm := rearmer.New(dbHandle.DB, agentReg, sshPool, rearmEngine, 0)
	var rearmSup *rearmer.Supervisor
	if cfg.AutoRearm && sshPool != nil {
		var cooldown time.Duration
		if v := os.Getenv("NETPULSE_AUTO_REARM_COOLDOWN_S"); v != "" {
			if sec, err := strconv.Atoi(v); err == nil && sec > 0 {
				cooldown = time.Duration(sec) * time.Second
			}
		}
		rearmSup = rearmer.NewSupervisor(arm, agentReg, dbHandle.DB, rearmEngine, 0, cooldown)
		// #457: escalado rearm→reinstall (opt-in doble: AUTO_REINSTALL=1 y
		// alguna URL de agentes configurada; la config ya lo valida como
		// par). #1335: AGENT_URL (LAN) manda sobre PUBLIC_URL.
		agentURL := cfg.AgentURL
		if agentURL == "" {
			agentURL = cfg.PublicURL
		}
		if cfg.AutoReinstall && agentURL != "" {
			var rcool time.Duration
			if v := os.Getenv("NETPULSE_AUTO_REINSTALL_COOLDOWN_S"); v != "" {
				if sec, err := strconv.Atoi(v); err == nil && sec > 0 {
					rcool = time.Duration(sec) * time.Second
				}
			}
			rearmSup.EnableReinstall(agentURL, rcool)
			log.Printf("[netpulse] auto-reinstall escalation enabled (agent URL %s)", agentURL)
		}
		rearmSup.Start()
		if cooldown <= 0 {
			cooldown = rearmer.AutoCooldownDefault
		}
		log.Printf("[netpulse] auto-rearm supervisor active (cooldown %ds)", int(cooldown.Seconds()))
	}

	// Fase 7.3: SSE bidireccional agente↔servidor (AgentHub permite al
	// servidor enviar comandos al agente vía SSE).
	agentHub := sse.NewAgentHub(func(slug, token string) bool {
		return checkAgentToken(dbHandle, slug, token)
	})
	agentHub.SetAllowInsecureCommands(cfg.AllowInsecureAgentCommands)

	// Scheduler de upgrades programados (#494): tick 30 s, reutiliza el motor
	// compartido (firmware.Engine) del flujo manual vía el AgentHub.
	fwScheduler := firmware.NewScheduler(fwStore, firmware.NewEngine(fwStore, agentHub))

	// Chequeo periódico de releases publicados (#1444): mantiene en kv la
	// lista real de versiones OpenWrt (mismo host que el resolver de
	// imágenes) y la publica en el adapter para el gating de la alerta de
	// firmware. Demo: nil (las rutas responden 503).
	var fwReleases *firmware.ReleasesRefresher
	if live, ok := adapter.(*adapters.Live); ok {
		fwReleases = firmware.NewReleasesRefresher(dbHandle.DB, firmware.DefaultImageBase)
		fwReleases.SetSink(live.SetFirmwareReleases)
	}

	// Fase 9 R2/R3: TLS autofirmado + pairing token (on-box only).
	// Se generan ANTES del handler para que serverFP esté disponible en Deps.
	var (
		serverFP string
		tlsConf  *tls.Config
	)
	if cfg.Onbox {
		certPath := filepath.Join(cfg.DataDir, "cert.pem")
		keyPath := filepath.Join(cfg.DataDir, "key.pem")
		var err2 error
		tlsConf, serverFP, err2 = tlscert.Ensure(certPath, keyPath)
		if err2 != nil {
			return fmt.Errorf("cert on-box: %w", err2)
		}
		log.Printf("[netpulse] TLS autofirmado on-box: %s", certPath)
		log.Printf("[netpulse] FINGERPRINT SPKI (sha256): %s", serverFP)

		// Pairing token (generado en el primer arranque). NO se loguea (issue
		// #214): está disponible en la UI de Ajustes > Adopción (GET
		// /api/pairing/token, admin) y un proceso cualquiera con acceso a los
		// logs podría adoptar agentes con él.
		if _, perr := httpapi.EnsurePairingToken(dbHandle); perr != nil {
			return fmt.Errorf("pairing token: %w", perr)
		}
	}

	// #696: listener HTTPS adicional (NETPULSE_TLS_ENABLED=1). El HTTP de PORT
	// se mantiene intacto (los agentes y el updater siguen hablando HTTP); la
	// UI/PWA puede usar HTTPS en NETPULSE_TLS_PORT sin romper la flota. Con
	// certs del usuario (NETPULSE_TLS_CERT/NETPULSE_TLS_KEY) se cargan; si no,
	// se genera un autofirmado en DATA_DIR.
	var extraTLSConf *tls.Config
	// FORK: the fingerprint of a user-supplied certificate, read live (it can
	// change key on renewal). Set only when the extra listener is the one
	// agents reach over TLS, i.e. not on-box, where PORT's own certificate is
	// the one they pin.
	var serverFPFunc func() string
	// FORK: with NETPULSE_TLS_CA the extra listener belongs to tlsmode below.
	if cfg.TLSEnabled && !cfg.TLSCA {
		certPath := cfg.TLSCert
		keyPath := cfg.TLSKey
		userCerts := certPath != "" && keyPath != ""
		if !userCerts {
			certPath = filepath.Join(cfg.DataDir, "cert.pem")
			keyPath = filepath.Join(cfg.DataDir, "key.pem")
		}
		var err2 error
		var fp string
		if userCerts {
			// #769: con certs del usuario (Let's Encrypt, renovados por
			// acme.sh/certbot) el listener recarga el par en caliente cuando
			// cambia en disco; con el autofirmado on-box NO (el agente fija
			// el SPKI en el pairing y una recarga rompería el pin).
			var reloader *tlscert.Reloader
			reloader, err2 = tlscert.NewReloader(certPath, keyPath)
			if err2 == nil {
				extraTLSConf = reloader.Config()
				fp = reloader.Fingerprint()
				if !cfg.Onbox {
					serverFPFunc = reloader.Fingerprint
				}
			}
		} else {
			extraTLSConf, fp, err2 = tlscert.Ensure(certPath, keyPath)
		}
		if err2 != nil {
			return fmt.Errorf("TLS adicional: %w", err2)
		}
		origen := "autofirmado"
		if userCerts {
			origen = "usuario (recarga en caliente al renovar)"
		} else {
			log.Printf("[netpulse] TLS autofirmado: %s", certPath)
		}
		log.Printf("[netpulse] FINGERPRINT SPKI (sha256): %s", fp)
		// FORK: agents pin this, so pairing must hand it out. It was only
		// logged, and pairing returned an empty server_fp in this mode.
		if !cfg.Onbox && !userCerts {
			serverFP = fp
		}
		log.Printf("[netpulse] HTTPS adicional en :%d (cert %s: %s)", cfg.TLSPort, origen, certPath)
	}

	// FORK: HTTPS with the server's private CA, managed from Settings > HTTPS
	// (internal/tlsmode). The environment, when it says anything, wins; on-box
	// and a certificate of the admin's own keep their own HTTPS as above.
	// Only an explicit NETPULSE_TLS_ENABLED=1 with NETPULSE_TLS_CA=1 locks
	// the switch: .env.example ships NETPULSE_TLS_ENABLED=0, which is
	// upstream's default, not a decision to keep HTTPS off. Recovery never
	// needs HTTPS forced off here - NETPULSE_HTTP_MODE=full restores plain
	// HTTP, and a CA that cannot be opened leaves plain HTTP as it was.
	var tlsEnvEnabled *bool
	if cfg.TLSEnabled && cfg.TLSCA {
		on := true
		tlsEnvEnabled = &on
	}
	tlsUnavailable := ""
	switch {
	case cfg.Onbox:
		tlsUnavailable = "on-box, the server's own port already serves HTTPS"
	case cfg.TLSEnabled && !cfg.TLSCA:
		tlsUnavailable = "HTTPS is set up in the server's environment with its own certificate"
	}
	tlsMgr := tlsmode.New(tlsmode.Options{
		DB:          dbHandle,
		DataDir:     cfg.DataDir,
		Port:        cfg.TLSPort,
		EnvPort:     cfg.TLSPortSet,
		PlainPort:   cfg.Port,
		Names:       cfg.TLSNames,
		PublicURL:   cfg.PublicURL,
		EnvEnabled:  tlsEnvEnabled,
		EnvMode:     tlsmode.Mode(cfg.HTTPMode),
		Unavailable: tlsUnavailable,
		NewServer: func(addr string, h http.Handler) *http.Server {
			return newHTTPServer(addr, withSSEWriteTimeout(h, sseWriteTimeout))
		},
		Logf: log.Printf,
	})
	if serverFPFunc == nil && serverFP == "" && tlsMgr.Available() {
		serverFPFunc = tlsMgr.Fingerprint
	}
	legacyFP := func() string {
		if serverFPFunc != nil {
			return serverFPFunc()
		}
		return serverFP
	}
	arm.SetTrust(func(base string) reinstall.Trust { return tlsmode.AgentTrust(tlsMgr, legacyFP, base) })

	// Speedtest WAN periódico (#511): store + runner + scheduler. Las
	// alertas de "velocidad por debajo del plan" se emiten por el MISMO
	// motor del adapter (la lista de eventos es por instancia). Solo en
	// live: en demo no hay red real que medir y las rutas quedan en 503.
	// Supervisor de pushers externos (#1674): procesos en memoria como usuario
	// netpulse (sin systemd). La raíz de datos vive bajo DATA_DIR/integrations.
	// Se crea antes del SetEnrich (#1703) para que el snapshot SSE lleve el
	// motivo de caída de las integraciones igual que /api/overview.
	integrationsMgr := rintegration.NewManager(filepath.Join(cfg.DataDir, "integrations"))
	var stScheduler *speedtest.Scheduler
	if !cfg.DemoMode {
		stStore, err := speedtest.NewStore(dbHandle.DB)
		if err != nil {
			return fmt.Errorf("speedtest schema: %w", err)
		}
		stScheduler = speedtest.NewScheduler(stStore, dbHandle.DB, speedtest.SpeedtestNetRunner{})
		if adapter != nil {
			stScheduler.SetAlertEmitter(adapter.AlertsEngine())
		}
		stScheduler.SetContractDown(func() (float64, bool) {
			return httpapi.WanContractDown(dbHandle.DB)
		})
		// El snapshot SSE debe llevar las mismas inyecciones kv que
		// /api/overview (contratado #151, speedtest #511): sin esto el
		// primer evento pisaría los campos en la UI. #1703: también el
		// motivo de caída de las unidades empujadas por integraciones.
		p.SetEnrich(func(ov *adapters.Overview) {
			httpapi.EnrichOverview(dbHandle.DB, stScheduler, ov, rintegration.StatusReasons(dbHandle.DB, integrationsMgr))
			// #2019: la ventana de WireGuard sale de las muestras persistidas.
			httpapi.EnrichWireGuardWindow(ov, dbHandle.WGSeries)
			// #887: el snapshot SSE también lleva el uptime para la gracia
			// post-arranque en el frontend.
			ov.ServerUptimeSec = int64(time.Since(serverStarted).Seconds())
		})
		go stScheduler.Start()
	}

	// Auto-update programado (#759): opt-in del admin, nunca en demo. El
	// disparo deriva del last_run persistido (reboot-safe: el propio update
	// reinicia el proceso y no debe re-disparar el mismo slot).
	if !cfg.DemoMode {
		autoSched := updater.NewScheduler(dbHandle.DB, upd)
		if adapter != nil {
			autoSched.SetAlertEmitter(adapter.AlertsEngine())
		}
		go autoSched.Start()
	}

	// Retención de eventos de presencia/roaming (#771): poda horaria de
	// device_events y roam_events según presence.retention_days (kv; 0 =
	// conservar siempre). Sin esto ambas tablas crecen sin límite. El
	// interruptor maestro history.limit_enabled (#975) desactiva la poda
	// por completo (retención ilimitada).
	// El mismo tick horario poda alert_log por antigüedad (#1034) según
	// alerts.retentionDays (kv; 0 = poda temporal off, la cota de 500 filas
	// sigue aplicando). Es independiente del interruptor maestro #975: el
	// log de alertas tiene su propio ajuste.
	presenceStop := make(chan struct{})
	if !cfg.DemoMode {
		go func() {
			tick := time.NewTicker(time.Hour)
			defer tick.Stop()
			prune := func() {
				if !httpapi.HistoryLimitEnabled(dbHandle.DB) {
					return
				}
				retention := httpapi.PresenceRetentionDays(dbHandle.DB)
				if retention <= 0 {
					return
				}
				cutoff := time.Now().Add(-time.Duration(retention) * 24 * time.Hour).UnixMilli()
				if n, err := deviceevents.Prune(dbHandle.DB, cutoff); err != nil {
					log.Printf("[netpulse] presence purge failed: %v", err)
				} else if n > 0 {
					log.Printf("[netpulse] presence purge: %d events (> %d days)", n, retention)
				}
			}
			pruneAlerts := func() {
				if adapter == nil {
					return
				}
				if n := adapter.AlertsEngine().PruneLogByRetention(); n > 0 {
					log.Printf("[netpulse] alert log prune: %d entries by age", n)
				}
			}
			prune() // primera pasada al arrancar
			pruneAlerts()
			for {
				select {
				case <-tick.C:
					prune()
					pruneAlerts()
				case <-presenceStop:
					return
				}
			}
		}()
	}

	mqttMgr := mqttpub.NewManager(mqttpub.LoadConfig(mqttpub.SQLKV{DB: dbHandle.DB}), httpapi.Version, p.LastOverview, cfg.DemoMode)

	// MCP (#1114): servidor MCP embebido (streamable-HTTP en /mcp), solo si
	// NETPULSE_MCP_ENABLED=1. Sin token store NO se monta: el endpoint solo
	// existe con su auth Bearer (fail-closed, también en mcp.Handler).
	var mcpSrv *mcp.Server
	if cfg.MCPEnabled && tokenStore != nil {
		var engine *alerts.Engine
		if adapter != nil {
			engine = adapter.AlertsEngine()
		}
		mcpSrv = mcp.New(mcp.Deps{
			LastOverview: p.LastOverview,
			Engine:       engine,
			Version:      httpapi.Version,
		})
		log.Printf("[netpulse] MCP server active on /mcp (streamable HTTP, auth: API token Bearer, LAN-only)")
	} else if cfg.MCPEnabled {
		log.Printf("[netpulse] warning: NETPULSE_MCP_ENABLED=1 but no token store, MCP disabled")
	}

	// Catálogo de vendors por descubrimiento (#1697): fetch de vendors.json
	// del repo de integraciones con TTL y caché en kv, semilla embebida como
	// respaldo offline.
	vendorCatalog := rintegration.NewCatalog(dbHandle.DB)

	// #1973: endpoint POST /api/push/test. Se pasa el notifier real; si VAPID
	// fallo al arrancar, la ruta responde 503 en vez de fingir un envio.
	var pushDep httpapi.PushTester
	if pushNotifier != nil {
		pushDep = pushNotifier
	}

	handler, startAgentAutoUpgrade := httpapi.NewHandlerWithBoot(httpapi.Deps{
		Config:           cfg,
		Push:             pushDep,
		DB:               dbHandle,
		Adapter:          adapter,
		Hub:              hub,
		Secret:           secret,
		Static:           static,
		Updater:          upd,
		Agents:           agentReg,
		Pool:             sshPool,
		Rearmer:          arm,
		AgentHub:         agentHub,
		ServerFP:         serverFP,
		ServerFPFunc:     serverFPFunc,
		TLS:              tlsMgr,
		Orchestr:         orchMgr,
		MQTT:             mqttMgr,
		TokenStore:       tokenStore,
		ShareStore:       shareStore,
		EnrollStore:      enrollStore,
		CollectorReader:  collReader,
		Baselines:        baseStore,
		WiFiSLE:          wifiSLE,
		PathAnalysis:     pathStore,
		ConfigBackup:     cfgBackup,
		Firmware:         fwStore,
		FirmwareReleases: fwReleases,
		Speedtest:        stScheduler,
		AlertEmitter:     adapter.AlertsEngine(),
		ChannelPlan:      chPlan,
		MCP:              mcpSrv,
		LastOverview: func() *adapters.Overview {
			return p.LastOverview()
		},
		PollNow:       p.PollNow,
		Started:       serverStarted,
		Integrations:  integrationsMgr,
		VendorCatalog: vendorCatalog,
	})

	// Envolver el handler con GET /fingerprint (sin auth) si on-box.
	// FORK: and whenever the extra TLS listener is up, which serves TLS too.
	if cfg.Onbox || extraTLSConf != nil || tlsMgr.Available() {
		fp := func() string { return serverFP }
		if serverFPFunc != nil {
			fp = serverFPFunc
		}
		fpMux := http.NewServeMux()
		fpMux.HandleFunc("GET /fingerprint", func(w http.ResponseWriter, r *http.Request) {
			v := fp()
			if v == "" { // HTTPS is off: there is nothing to pin
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"spki_sha256":%q}`, v)
		})
		fpMux.Handle("/", handler)
		handler = fpMux
	}

	// FORK: the TLS listener, when HTTPS is on, serves the same handler.
	if err := tlsMgr.Start(handler); err != nil {
		return fmt.Errorf("HTTPS: %w", err)
	}
	defer tlsMgr.Close()
	// FORK: on the plain port, what the HTTP mode allows (a no-op in full).
	srv := newHTTPServer(listenAddr(cfg.BindAddr, cfg.Port), withSSEWriteTimeout(tlsMgr.PlainHandler(handler), sseWriteTimeout))

	// Listener HTTPS adicional (#696): mismo handler y timeouts que el HTTP.
	var tlsSrv *http.Server
	if extraTLSConf != nil {
		tlsSrv = newHTTPServer(listenAddr(cfg.BindAddr, cfg.TLSPort), withSSEWriteTimeout(handler, sseWriteTimeout))
		tlsSrv.TLSConfig = extraTLSConf
	}

	errCh := make(chan error, 2)
	// #1246: guard de coherencia de los binarios embebidos del agente. Un
	// build manual puede embeber binarios viejos con EmbeddedAgentVersion
	// nueva: los agentes verían updateAvailable, descargarían, reiniciarían
	// en la misma versión y repetirían para siempre. Si la versión no está
	// en los ELF, se desactivan los upgrades y se avisa en el log.
	if ok, bad := agentbin.VerifyEmbedded(); !ok {
		log.Printf("[netpulse] ERROR: embedded agent binaries (%s) lack version %s: agent upgrades DISABLED until rebuild (#1246)", bad, agentbin.EmbeddedAgentVersion)
		agentbin.SetEmbeddedMismatch(true)
	}
	fwScheduler.Start()
	if fwReleases != nil {
		fwReleases.Start()
	}
	go func() {
		scheme := "http"
		if cfg.Onbox {
			scheme = "https"
			srv.TLSConfig = tlsConf
		}
		listenHost := cfg.BindAddr
		if listenHost == "" {
			listenHost = "0.0.0.0"
		}
		log.Printf("[netpulse] v%s · mode %s · %s://%s:%d", httpapi.Version, adapter.Mode(), scheme, listenHost, cfg.Port)
		if cfg.BindAddr == "127.0.0.1" || cfg.BindAddr == "localhost" {
			log.Print("[netpulse] listener on loopback only: the UI is not reachable from the LAN (NETPULSE_BIND=0.0.0.0 to open it, or enable TLS)")
		}
		staticDesc := staticDir
		if staticDesc == "" {
			staticDesc = "(embed)"
		}
		log.Printf("[netpulse] data: %s · db: %s · static: %s", cfg.DataDir, cfg.DBDir, staticDesc)
		// Aviso anónimo diario de instancia activa (#822). Fail-silent.
		telemetry.New(dbHandle, httpapi.Version, cfg.DemoMode).Start(context.Background())
		p.Start()
		mqttMgr.Start()
		upd.Start()
		if eventsCollector != nil {
			eventsCollector.Start()
		}
		if dnsIng != nil {
			go dnsIng.Run(ctxDNS)
		}
		// #2310: auto-upgrade de la flota al arrancar (una vez por versión
		// embebida). Lanza una goroutine con su propio retardo (90 s) para que
		// el listener esté arriba antes de que los agentes descarguen el binario.
		startAgentAutoUpgrade()
		if cfg.Onbox {
			errCh <- srv.ListenAndServeTLS("", "")
		} else {
			// FORK: through the sniffing listener, so a browser upgraded to
			// https on this port by an HSTS policy is still served.
			ln, err := net.Listen("tcp", srv.Addr)
			if err != nil {
				errCh <- err
				return
			}
			errCh <- srv.Serve(tlsMgr.SniffListener(ln))
		}
	}()

	if tlsSrv != nil {
		go func() {
			errCh <- tlsSrv.ListenAndServeTLS("", "")
		}()
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case sig := <-sigCh:
		name := "SIGINT"
		if sig == syscall.SIGTERM {
			name = "SIGTERM"
		}
		log.Printf("[netpulse] %s received, shutting down...", name)
		if rearmSup != nil {
			rearmSup.Stop()
		}
		p.Stop()
		integrationsMgr.StopAll()
		upd.Stop()
		fwScheduler.Stop()
		if fwReleases != nil {
			fwReleases.Stop()
		}
		if eventsCollector != nil {
			eventsCollector.Stop()
		}
		close(presenceStop)
		hub.NotifyShutdown()
		_ = adapter.Close()
		// Tras parar poller y adapter ya nadie emite alertas: se puede
		// cerrar el worker de push sin riesgo de Notify sobre canal cerrado.
		if pushNotifier != nil {
			pushNotifier.Close()
		}
		if webhookNotifier != nil {
			webhookNotifier.Close()
		}
		if telegramNotifier != nil {
			telegramNotifier.Close()
		}
		if ntfyNotifier != nil {
			ntfyNotifier.Close()
		}
		// Salvavidas de 3 s: salir igualmente aunque el server no cierre.
		lifeline := time.AfterFunc(3*time.Second, func() {
			flushAndClose(baseStore, dbHandle)
			os.Exit(0)
		})
		defer lifeline.Stop()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		if tlsSrv != nil {
			_ = tlsSrv.Shutdown(ctx)
		}
		flushAndClose(baseStore, dbHandle)
	}
	return nil
}

// checkAgentToken valida el token de un agente contra su hash sha256 en kv.
// Usado por AgentHub y por el endpoint de binario.
func checkAgentToken(d *db.DB, slug, token string) bool {
	if token == "" || d == nil {
		return false
	}
	var stored string
	if err := d.QueryRow("SELECT value FROM kv WHERE key = ?", "agent.token."+slug).Scan(&stored); err != nil {
		return false
	}
	sum := sha256.Sum256([]byte(token))
	got := hex.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(got), []byte(stored)) == 1
}

// urgencyGate implementa alerts.Notifier filtrando por urgencia según un
// flag por canal en kv (#874). Default (sin flag o "true") = solo urgentes,
// el comportamiento histórico; con "false" el canal recibe todo lo que pasa
// el filtro de config del engine. La lectura es por evento: los cambios en
// la UI aplican sin reiniciar.
type urgencyGate struct {
	n   alerts.Notifier
	kv  *mainKVAdapter
	key string
}

func (g urgencyGate) Notify(ev alerts.AlertEvent) {
	if !ev.Urgent {
		if v, ok := g.kv.Get(g.key); ok && v == "false" {
			g.n.Notify(ev)
		}
		return
	}
	g.n.Notify(ev)
}

// integrationGate implementa alerts.Notifier descartando TODOS los eventos
// de un canal cuando su integración está desactivada en Ajustes (#968,
// settings.integrations.<canal> = "false"). Ausente = activo. La lectura es
// por evento (patrón urgencyGate): el toggle aplica sin reiniciar.
type integrationGate struct {
	n   alerts.Notifier
	kv  *mainKVAdapter
	key string
}

func (g integrationGate) Notify(ev alerts.AlertEvent) {
	if v, ok := g.kv.Get(g.key); ok && v == "false" {
		return
	}
	g.n.Notify(ev)
}

// notifierChain implementa alerts.Notifier encadenando varios notifiers
// (push + webhook). El motor de alertas solo admite UNO (SetNotifier), así
// que este compuesto reparte cada evento a todos los miembros no nulos.
type notifierChain []alerts.Notifier

func (c notifierChain) Notify(ev alerts.AlertEvent) {
	for _, n := range c {
		if n == nil {
			continue
		}
		// Defensa en profundidad (issue #57): si un nil-encapsulado entra en
		// la cadena, la interfaz no es nil pero el valor sí. No debe paniquear.
		if reflect.ValueOf(n).Kind() == reflect.Ptr && reflect.ValueOf(n).IsNil() {
			continue
		}
		n.Notify(ev)
	}
}

// mainKVAdapter implements telegram.kvStore over *sql.DB.
type mainKVAdapter struct {
	db *sql.DB
}

func (a *mainKVAdapter) Get(key string) (string, bool) {
	var v string
	if err := a.db.QueryRow("SELECT value FROM kv WHERE key = ?", key).Scan(&v); err != nil {
		return "", false
	}
	return v, true
}

func (a *mainKVAdapter) Set(key, value string) error {
	_, err := a.db.Exec(
		`INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, value)
	return err
}

// pruneWifiScans purga los scans de vecinos más allá de la retención (#475).
// Corre en su propia goroutine: un barrido al arrancar y luego cada 6h.
func pruneWifiScans(store *channelplan.Store) {
	const retention = 48 * time.Hour
	if err := store.Prune(retention); err != nil {
		log.Printf("[netpulse] warning: initial wifi_scans purge: %v", err)
	}
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()
	for range ticker.C {
		if err := store.Prune(retention); err != nil {
			log.Printf("[netpulse] warning: wifi_scans purge: %v", err)
		}
	}
}

// ensureDataLayout normaliza los directorios persistentes para que los
// miembros del grupo netpulse puedan leer backups y artefactos (#1795).
func ensureDataLayout(dataDir string) error {
	for _, dir := range []string{
		dataDir,
		filepath.Join(dataDir, "backups"),
		filepath.Join(dataDir, "backups", "firmware"),
		filepath.Join(dataDir, "updates"),
	} {
		if err := os.MkdirAll(dir, 0o770); err != nil {
			return err
		}
		if err := os.Chmod(dir, 0o770); err != nil {
			return err
		}
	}
	return nil
}

// flushAndClose guarda el baseline y cierra la BD en ese orden. Al revés el
// INSERT falla en silencio, porque saveLocked ignora el error (#2299).
func flushAndClose(store *baselines.Store, d *db.DB) {
	store.Flush()
	_ = d.Close()
}
