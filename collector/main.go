// netpulse-collector — piloto Go: latencia TCP a los routers de NetPulse.
//
// Sondea cada router (tabla `routers` de la netpulse.db, leída en SOLO LECTURA)
// con un dial TCP al puerto 22 cada 5s y persiste latencia/disponibilidad en su
// propia SQLite (frontera: 1 fichero = 1 escritor; nunca escribe en netpulse.db).
//
// Decisiones de diseño:
//   - Apagado con WaitGroup solo para lo que drena/persiste.
//   - Schema metrics/samples/buckets/daily + NightlyJob.
//   - Beszel/OMV: heartbeat + fichero de estado (state.json) desde el día 1.
//   - LXC sin cap_net_raw: no hay ping ICMP; el dial TCP es la sonda.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	_ "modernc.org/sqlite"

	"github.com/gnacho/netpulse/collector/timeseries"
)

const (
	probeTimeout = 2 * time.Second
	reloadEvery  = 5 * time.Minute
	reloadRetry  = 5 * time.Second
)

// Defaults de la sonda. Los dos se pueden cambiar por entorno al arrancar
// (PROBE_INTERVAL y PROBE_PORT): cada sonda abre una conexión TCP contra el
// router, así que cadencia y puerto deciden cuánto ruido deja en el log del
// propio router (#1893).
var (
	probeInterval = 5 * time.Second
	probePort     = "22"
)

// Version del collector (la reporta /healthz y state.json; se fija con
// -ldflags "-X main.Version=x.y.z" en las releases).
var Version = "0.1.0"

type Target struct {
	Name string
	Addr string // host:port
	// Legacy es la clave con la que esta serie se guardó antes, cuando se
	// indexaba por el nombre visible del router en vez de por su id (#2417).
	// Solo se usa para reatar el histórico al arrancar; vacía si no aplica.
	Legacy string
}

type probeResult struct {
	OK        bool    `json:"ok"`
	LatencyMs float64 `json:"latency_ms,omitempty"`
	Error     string  `json:"error,omitempty"`
}

func main() {
	slog.Info("netpulse-collector arrancando", "version", Version)
	if err := applyProbeEnv(os.Getenv); err != nil {
		slog.Error("config de sonda", "err", err)
		os.Exit(1)
	}
	// La sonda es un dial TCP que se cierra sin autenticar: en un router con
	// dropbear eso deja "Child connection" + "Exit before auth: Exited
	// normally" en su log. Se dice al arrancar para que nadie lo confunda con
	// un intento de login ni con un fallo de SSH (#1893).
	slog.Info("sonda TCP configurada", "cada", probeInterval.String(), "puerto", probePort,
		"nota", "cada sonda abre y cierra una conexión TCP sin autenticar; el router la registra como Exit before auth")

	dataDir := envOr("DATA_DIR", "/opt/netpulse-collector/data")
	// Ruta real donde install.sh del servidor deja netpulse.db
	// (WorkingDirectory=/var/lib/netpulse + DATA_DIR=./data).
	netpulseDB := envOr("NETPULSE_DB", "/var/lib/netpulse/data/netpulse.db")
	listen := envOr("LISTEN", "127.0.0.1:9100")

	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		slog.Error("data dir", "err", err)
		os.Exit(1)
	}

	ts, err := timeseries.NewTimeSeries(filepath.Join(dataDir, "metrics.db"))
	if err != nil {
		slog.Error("timeseries", "err", err)
		os.Exit(1)
	}

	// Versión en la propia BD (#2419): el servidor lee esta base directamente
	// y es el único canal que tiene con el colector garantizado, así que es
	// por donde debe viajar el dato. Por el /healthz no: escucha en loopback
	// y el colector puede estar en otra máquina. Un fallo aquí no justifica
	// no arrancar; se avisa y se sigue sondeando, que es lo que importa.
	if err := ts.SetMeta("version", Version); err != nil {
		slog.Warn("no pude registrar la versión en la BD", "err", err)
	}
	if err := ts.SetMeta("started_at", strconv.FormatInt(time.Now().Unix(), 10)); err != nil {
		slog.Warn("no pude registrar el arranque en la BD", "err", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	started := time.Now()
	if err := ts.RegisterMetric(timeseries.Metric{Key: "collector_uptime_s", Unit: "s", Kind: "gauge"}); err != nil {
		slog.Error("register uptime", "err", err)
	}

	// Resultados recientes por target (para state.json y /healthz).
	// RWMutex: /healthz lee un snapshot bajo RLock corto y nunca queda
	// bloqueado por las sondas que publican resultados.
	var mu sync.RWMutex
	last := map[string]probeResult{}
	snapshotLast := func() map[string]probeResult {
		mu.RLock()
		defer mu.RUnlock()
		snap := make(map[string]probeResult, len(last))
		for k, v := range last {
			snap[k] = v
		}
		return snap
	}

	// Recarga de targets: netpulse.db es la fuente de verdad (CRUD en caliente
	// desde la UI de NetPulse; el collector la relee, nunca la escribe).
	targetCh := make(chan []Target, 1)
	go reloadTargets(ctx, func() ([]Target, error) { return loadTargets(netpulseDB) }, targetCh, reloadEvery, reloadRetry)

	// Supervisor: mantiene una goroutine sonda por target; las que desaparecen
	// de la config mueren por ctx; las nuevas arrancan en caliente; las que
	// cambian de host se reinician con el host nuevo.
	// wg: sondas (drenan en el apagado). supWg: supervisor + state.json —
	// ninguna goroutine que toque `ts` queda viva tras supWg.Wait().
	var wg, supWg sync.WaitGroup
	children := map[string]childProc{}
	onStart := func(t Target) {
		// Antes de registrar nada: si esta serie se guardó con la clave
		// antigua, reatarla ahora para que el histórico siga siendo el mismo
		// y no nazca una serie paralela (#2417).
		rekeyLegacySeries(ts, t)
		if err := registerTargetMetrics(ts, t); err != nil {
			slog.Error("register metric", "target", t.Name, "err", err)
			return
		}
		cctx, ccancel := context.WithCancel(ctx)
		done := make(chan struct{})
		children[t.Name] = childProc{cancel: ccancel, addr: t.Addr, done: done}
		wg.Add(1)
		go func(t Target) {
			defer wg.Done()
			defer close(done)
			runProbe(cctx, ts, t, &mu, last)
		}(t)
		slog.Info("target añadido", "name", t.Name, "addr", t.Addr)
	}
	onStop := func(name string) {
		// Purgar `last`: sin esto, state.json y /healthz muestran targets
		// eliminados para siempre (stale).
		mu.Lock()
		delete(last, name)
		mu.Unlock()
		slog.Info("target eliminado", "name", name)
	}
	supWg.Add(1)
	go func() {
		defer supWg.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case targets := <-targetCh:
				reconcileTargets(children, targets, onStart, onStop)
			}
		}
	}()

	// Fichero de estado atómico (lección OMV/Beszel): la salud del collector
	// es un dato más, sondeable sin hablar con el proceso. Bajo supWg para que
	// pare (y deje de escribir en ts) antes de ts.Close().
	supWg.Add(1)
	go func() {
		defer supWg.Done()
		tick := time.NewTicker(probeInterval)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				ts.Write("collector_uptime_s", time.Since(started).Seconds())
				writeStateFile(dataDir, started, snapshotLast())
			}
		}
	}()

	// Job nocturno: rollup → purga → checkpoint → optimize → VACUUM condicional
	ts.RunNightlyJob(ctx, 3, 30)

	// /healthz — snapshot de `last` bajo RLock corto: las consultas a la DB del
	// store (lentas con DB ocupada) NO se hacen con el mutex de sondas cogido.
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		targets := snapshotLast()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"version":  Version,
			"uptime_s": int(time.Since(started).Seconds()),
			"store":    ts.Health(filepath.Join(dataDir, "metrics.db")),
			"targets":  targets,
		})
	})
	srv := &http.Server{Addr: listen, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		slog.Info("healthz escuchando", "addr", listen)
		if err := srv.ListenAndServe(); err != http.ErrServerClosed {
			slog.Error("http", "err", err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	<-sig
	slog.Info("apagando: parando sondas, drenando writer…")
	cancel()
	supWg.Wait() // supervisor + state.json: ya nadie registra métricas
	wg.Wait()    // sondas: acotadas por probeTimeout
	ts.Close()   // flush final + checkpoint (drena de verdad)
	srv.Close()
	slog.Info("apagado limpio")
}

// childProc: sonda viva supervisada — cancel para matarla y addr para detectar
// que el router cambió de host (hay que reiniciar la sonda, no basta el nombre).
type childProc struct {
	cancel context.CancelFunc
	addr   string
	done   <-chan struct{}
}

// reconcileTargets arranca sondas nuevas, reinicia las que cambiaron de host y
// para las que ya no están en la config. onStart/onStop son callbacks para que
// el supervisor enchufe el registro de métricas y la purga de `last`
// (factorizado así para ser testeable sin DB ni red).
func reconcileTargets(children map[string]childProc, targets []Target, onStart func(Target), onStop func(string)) {
	seen := map[string]bool{}
	for _, t := range targets {
		seen[t.Name] = true
		if c, ok := children[t.Name]; ok {
			if c.addr == t.Addr {
				continue // sin cambios
			}
			c.cancel()
			waitChild(t.Name, c)
			delete(children, t.Name)
			slog.Warn("target cambió de host: reiniciando sonda",
				"name", t.Name, "antes", c.addr, "ahora", t.Addr)
		}
		onStart(t)
	}
	for name, c := range children {
		if !seen[name] {
			c.cancel()
			waitChild(name, c)
			delete(children, name)
			onStop(name)
		}
	}
}

// waitChild espera a que la sonda haya terminado para que no escriba en `last`
// después de purgarla ni después de arrancar la sonda del host nuevo.
func waitChild(name string, c childProc) {
	if c.done == nil {
		return
	}
	select {
	case <-c.done:
	case <-time.After(probeTimeout + time.Second):
		slog.Warn("sonda no terminó tras cancelar", "name", name)
	}
}

// reloadTargets relee los targets cada every. Si la lectura falla, reintenta a
// los retry: al arrancar a la vez que el servidor, la BD puede no abrirse
// todavía y esperar el ciclo entero dejaba la latencia sin medir (#2678).
// Una racha de fallos se registra una sola vez.
func reloadTargets(ctx context.Context, load func() ([]Target, error), out chan<- []Target, every, retry time.Duration) {
	failing := false
	for {
		wait := every
		targets, err := load()
		if err != nil {
			if !failing {
				slog.Error("load targets", "err", err, "retry", retry)
			}
			failing = true
			wait = retry
		} else {
			failing = false
			select {
			case out <- targets:
			default:
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// loadTargets lee los routers de NetPulse en SOLO LECTURA + targets extra por env
// (EXTRA_TARGETS="internet=1.1.1.1:443,nas=192.168.1.50:22").
func loadTargets(netpulseDB string) ([]Target, error) {
	var targets []Target
	db, err := sql.Open("sqlite", "file:"+netpulseDB+"?mode=ro&_pragma=busy_timeout(2000)")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query("SELECT id, name, host FROM routers ORDER BY is_gateway DESC, created_at ASC")
	if err != nil {
		return nil, fmt.Errorf("routers: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, name, host string
		if err := rows.Scan(&id, &name, &host); err != nil {
			return nil, err
		}
		// La serie cuelga del id, que es la clave primaria del router y no
		// cambia nunca; el nombre sí, y cada cambio partía la serie en dos
		// (#2417). El slug del nombre se conserva como clave anterior para
		// poder reatar lo ya guardado.
		key := metricKey(id)
		legacy := slug(name)
		if legacy == key {
			legacy = ""
		}
		targets = append(targets, Target{Name: key, Addr: net.JoinHostPort(host, probePort), Legacy: legacy})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, extra := range strings.Split(os.Getenv("EXTRA_TARGETS"), ",") {
		if extra == "" {
			continue
		}
		name, addr, ok := strings.Cut(extra, "=")
		if !ok {
			slog.Error("EXTRA_TARGETS malformado", "entrada", extra)
			continue
		}
		targets = append(targets, Target{Name: slug(name), Addr: addr})
	}
	return dedupeSlugs(targets), nil
}

// dedupeSlugs garantiza nombres únicos (las métricas cuelgan del slug: una
// colisión silenciosa mezclaría series de dos routers). Colisión → sufijo
// -2, -3… + aviso.
func dedupeSlugs(targets []Target) []Target {
	used := map[string]bool{}
	for i, t := range targets {
		if !used[t.Name] {
			used[t.Name] = true
			continue
		}
		base := t.Name
		name := ""
		for n := 2; ; n++ {
			name = fmt.Sprintf("%s-%d", base, n)
			if !used[name] {
				break
			}
		}
		slog.Warn("colisión de slug: target renombrado",
			"slug", base, "nuevo", name, "addr", t.Addr)
		used[name] = true
		targets[i].Name = name
	}
	return targets
}

func registerTargetMetrics(ts *timeseries.TimeSeries, t Target) error {
	if err := ts.RegisterMetric(timeseries.Metric{Key: "tcp_latency_ms." + t.Name, Unit: "ms", Kind: "gauge", MaxValue: ptr(30000.0)}); err != nil {
		return err
	}
	return ts.RegisterMetric(timeseries.Metric{Key: "tcp_ok." + t.Name, Unit: "bool", Kind: "gauge", MaxValue: ptr(1.0)})
}

func runProbe(ctx context.Context, ts *timeseries.TimeSeries, t Target, mu *sync.RWMutex, last map[string]probeResult) {
	// Arranque escalonado (jitter) para no sondear todos los targets a la vez
	select {
	case <-ctx.Done():
		return
	case <-time.After(time.Duration(hashJitter(t.Name, 4000)) * time.Millisecond):
	}
	tick := time.NewTicker(probeInterval)
	defer tick.Stop()
	for {
		res := probe(t.Addr)
		if ctx.Err() != nil {
			return
		}
		if res.OK {
			ts.Write("tcp_latency_ms."+t.Name, res.LatencyMs)
		}
		if res.OK {
			ts.Write("tcp_ok."+t.Name, 1)
		} else {
			ts.Write("tcp_ok."+t.Name, 0)
		}
		mu.Lock()
		last[t.Name] = res
		mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func probe(addr string) probeResult {
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, probeTimeout)
	if err != nil {
		return probeResult{OK: false, Error: err.Error()}
	}
	conn.Close()
	return probeResult{OK: true, LatencyMs: float64(time.Since(start).Microseconds()) / 1000}
}

// writeStateFile escribe state.json de forma atómica (tmp + rename): un lector
// nunca ve el fichero a medias.
func writeStateFile(dataDir string, started time.Time, last map[string]probeResult) {
	state := map[string]any{
		"ts":       time.Now().Unix(),
		"version":  Version,
		"uptime_s": int(time.Since(started).Seconds()),
		"targets":  last,
	}
	buf, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return
	}
	tmp := filepath.Join(dataDir, ".state.json.tmp")
	if err := os.WriteFile(tmp, buf, 0o644); err != nil {
		slog.Error("state tmp", "err", err)
		return
	}
	if err := os.Rename(tmp, filepath.Join(dataDir, "state.json")); err != nil {
		slog.Error("state rename", "err", err)
	}
}

func slug(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 32
		case r == ' ', r == '_':
			return '-'
		default:
			return -1
		}
	}, s)
}

// metricKey normaliza un id de router para usarlo como sufijo de la clave de
// una métrica. No vale slug() aquí: slug borra los guiones, y los ids los
// llevan ("redmi-ax6"), así que pasarlos por slug los deformaría y volvería a
// cortar la serie que esto viene a proteger. El punto sí se sustituye, porque
// separa la métrica de su target dentro de la clave.
func metricKey(id string) string {
	out := make([]rune, 0, len(id))
	prevDash := false
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			out = append(out, r)
			prevDash = false
		case r >= 'A' && r <= 'Z':
			out = append(out, r+32)
			prevDash = false
		default:
			if !prevDash && len(out) > 0 {
				out = append(out, '-')
				prevDash = true
			}
		}
	}
	for len(out) > 0 && out[len(out)-1] == '-' {
		out = out[:len(out)-1]
	}
	return string(out)
}

// metricSeries son los sufijos de las métricas que cuelgan de un target; la
// migración de #2417 tiene que mover todas, no solo la que se mire primero.
var metricSeries = []string{"tcp_latency_ms", "tcp_ok"}

// rekeyLegacySeries reata el histórico guardado con la clave antigua (el slug
// del nombre) a la clave nueva (el id del router). Es idempotente y barata:
// en una instancia ya migrada no encuentra nada que mover.
//
// Un error no aborta el arranque. Perder el histórico de una serie es malo,
// pero dejar de sondear la red por no haber podido reatarlo es peor.
func rekeyLegacySeries(ts *timeseries.TimeSeries, t Target) {
	if t.Legacy == "" {
		return
	}
	for _, m := range metricSeries {
		res, err := ts.RekeyMetric(m+"."+t.Legacy, m+"."+t.Name)
		if err != nil {
			slog.Error("reatar la serie al id del router", "de", res.From, "a", res.To, "err", err)
			continue
		}
		if !res.Done() {
			continue
		}
		slog.Info("serie reatada al id del router", "de", res.From, "a", res.To,
			"fusionada", res.Merged, "buckets", res.Buckets, "daily", res.Daily, "muestras", res.Samples)
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// applyProbeEnv ajusta cadencia y puerto de la sonda desde el entorno. Ambos
// son opcionales: sin ellos se mantiene el comportamiento de siempre (puerto
// 22 cada 5 s). El puerto existe para poder apuntar la sonda a una boca cuyo
// listener no escriba una línea por conexión (p. ej. la web del router) y
// dejar el log de dropbear limpio (#1893).
func applyProbeEnv(getenv func(string) string) error {
	if raw := strings.TrimSpace(getenv("PROBE_INTERVAL")); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d < time.Second || d > time.Hour {
			return fmt.Errorf("PROBE_INTERVAL inválido: %q (1s..1h, p. ej. 30s)", raw)
		}
		probeInterval = d
	}
	if raw := strings.TrimSpace(getenv("PROBE_PORT")); raw != "" {
		port, err := strconv.Atoi(raw)
		if err != nil || port < 1 || port > 65535 {
			return fmt.Errorf("PROBE_PORT inválido: %q (1..65535)", raw)
		}
		probePort = strconv.Itoa(port)
	}
	return nil
}

func ptr(f float64) *float64 { return &f }

// hashJitter devuelve un número determinista [0, max) basado en el nombre
// del target, para que el jitter no dependa de la longitud (targets con
// nombres de igual tamaño sondeaban a la vez con len(s)*137%max).
func hashJitter(s string, max int) int {
	var h uint32
	for _, c := range s {
		h = h*31 + uint32(c)
	}
	return int(h % uint32(max))
}
