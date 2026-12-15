package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/agent/runtime"
)

// doctorCheck es una comprobacion del doctor: clave estable, ok y detalle
// legible (sin secretos: nunca se imprime el token).
type doctorCheck struct {
	Key    string `json:"key"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

type doctorResult struct {
	Version  string        `json:"version"`
	Time     string        `json:"time"`
	Hostname string        `json:"hostname,omitempty"`
	Board    string        `json:"board,omitempty"`
	Model    string        `json:"model,omitempty"`
	Release  string        `json:"release,omitempty"`
	Kernel   string        `json:"kernel,omitempty"`
	Report   string        `json:"report"`
	OK       bool          `json:"ok"`
	Checks   []doctorCheck `json:"checks"`
}

// runDoctor es el subcomando `netpulse-agent doctor`: imprime en una pasada
// que puede reportar este router, que falta y si el servidor responde.
// Flags: --json (salida JSON), --report (una linea para la matriz de
// hardware). Exit 0 si todas las comprobaciones pasan, 1 si alguna falla.
func runDoctor(args []string, stdout io.Writer) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stdout)
	jsonOut := fs.Bool("json", false, "print the diagnosis as JSON")
	reportOnly := fs.Bool("report", false, "print a single report line for the hardware matrix")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	res := diagnose(context.Background(), Version)
	if *reportOnly {
		fmt.Fprintln(stdout, res.Report)
		return doctorExitCode(res)
	}
	if *jsonOut {
		b, _ := json.MarshalIndent(res, "", "  ")
		fmt.Fprintln(stdout, string(b))
		return doctorExitCode(res)
	}
	fmt.Fprintf(stdout, "netpulse-agent doctor %s (%s)\n", res.Version, res.Time)
	for _, c := range res.Checks {
		status := "ok  "
		if !c.OK {
			status = "FAIL"
		}
		if c.Detail != "" {
			fmt.Fprintf(stdout, "  [%s] %s: %s\n", status, c.Key, c.Detail)
		} else {
			fmt.Fprintf(stdout, "  [%s] %s\n", status, c.Key)
		}
	}
	fmt.Fprintf(stdout, "report: %s\n", res.Report)
	return doctorExitCode(res)
}

func doctorExitCode(res doctorResult) int {
	if res.OK {
		return 0
	}
	return 1
}

// diagnose ejecuta todas las comprobaciones con los valores reales del
// entorno. Las funciones de red/proceso son las mismas que usa el agente.
func diagnose(ctx context.Context, version string) doctorResult {
	now := time.Now()
	snap, envFile := runtime.ConfigSnapshot("")
	res := doctorResult{
		Version: version,
		Time:    now.Format(time.RFC3339),
	}
	res.Hostname, _ = os.Hostname()

	// Configuracion (sin fail-fast; el token nunca se imprime).
	res.Checks = append(res.Checks, configChecks(snap, envFile)...)

	// Binarios opcionales del router.
	res.Checks = append(res.Checks, binaryChecks())

	// Objetos ubus que responden.
	res.Checks = append(res.Checks, ubusCheck(ctx))

	// Reloj y una sonda local completa (resumen de lo que reportaria).
	res.Checks = append(res.Checks, doctorCheck{
		Key:    "clock",
		OK:     true,
		Detail: now.Format("2006-01-02 15:04:05 MST"),
	})
	pctx, pcancel := context.WithTimeout(ctx, 20*time.Second)
	probeCheck, board, model, release, kernel := probeSummary(pctx, snap["NETPULSE_SLUG"], version)
	pcancel()
	res.Checks = append(res.Checks, probeCheck)
	res.Board, res.Model, res.Release, res.Kernel = board, model, release, kernel

	// Servidor: health y stream SSE con el token del agente.
	res.Checks = append(res.Checks, serverChecks(ctx, snap)...)

	okCount, failCount := 0, 0
	for _, c := range res.Checks {
		if c.OK {
			okCount++
		} else {
			failCount++
		}
	}
	res.OK = failCount == 0
	res.Report = doctorReport(version, res.Hostname, res.Board, res.Model, res.Release, res.Kernel, okCount, failCount)
	return res
}

// doctorReport compone la linea unica de --report (matriz de hardware): sin
// secretos, con espacios convertidos a guion bajo.
func doctorReport(version, host, board, model, release, kernel string, okCount, failCount int) string {
	return fmt.Sprintf(
		"netpulse-agent=%s host=%s board=%s model=%s release=%s kernel=%s checks_ok=%d checks_fail=%d",
		version, dashIfEmpty(host), dashIfEmpty(board), dashIfEmpty(model), dashIfEmpty(release), dashIfEmpty(kernel), okCount, failCount,
	)
}

func dashIfEmpty(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return strings.ReplaceAll(strings.TrimSpace(s), " ", "_")
}

func configChecks(snap map[string]string, envFile string) []doctorCheck {
	var out []doctorCheck
	_, statErr := os.Stat(envFile)
	envOK := statErr == nil
	detail := envFile
	if !envOK {
		detail = envFile + " (not found; using process env only)"
	}
	// Si no hay fichero pero el entorno trae lo indispensable, no es un fallo.
	if !envOK && snap["NETPULSE_SERVER"] != "" && snap["NETPULSE_TOKEN"] != "" && snap["NETPULSE_SLUG"] != "" {
		envOK = true
	}
	out = append(out, doctorCheck{Key: "config_file", OK: envOK, Detail: detail})

	server := snap["NETPULSE_SERVER"]
	out = append(out, doctorCheck{Key: "server", OK: server != "", Detail: serverOrMissing(server)})

	slug := snap["NETPULSE_SLUG"]
	out = append(out, doctorCheck{Key: "slug", OK: slug != "", Detail: slugOrMissing(slug)})

	token := snap["NETPULSE_TOKEN"]
	tokenOK := len(token) == 64 && isHex(token)
	tokenDetail := "missing"
	switch {
	case token == "":
		tokenDetail = "missing"
	case tokenOK:
		tokenDetail = "set (64 hex)"
	default:
		tokenDetail = fmt.Sprintf("set but unexpected format (len=%d, want 64 hex)", len(token))
	}
	out = append(out, doctorCheck{Key: "token", OK: tokenOK, Detail: tokenDetail})

	fp := snap["NETPULSE_SERVER_FP"]
	if strings.HasPrefix(strings.ToLower(server), "https://") {
		out = append(out, doctorCheck{Key: "tls_pin", OK: fp != "", Detail: map[bool]string{true: "set", false: "missing (required for https)"}[fp != ""]})
	} else if server != "" {
		out = append(out, doctorCheck{
			Key:    "tls_plain_http",
			OK:     !isNonLoopbackHTTP(server),
			Detail: map[bool]string{true: "plain HTTP to a remote host: panel commands refuse it", false: "plain HTTP (local loopback)"}[isNonLoopbackHTTP(server)],
		})
	}
	if pt := snap["NETPULSE_PAIRING_TOKEN"]; pt != "" {
		out = append(out, doctorCheck{Key: "pairing", OK: true, Detail: "pairing token pending (bootstrap)"})
	}
	return out
}

func serverOrMissing(v string) string {
	if v == "" {
		return "missing"
	}
	return v
}

func slugOrMissing(v string) string {
	if v == "" {
		return "missing"
	}
	return v
}

func isHex(s string) bool {
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return len(s) > 0
}

func isNonLoopbackHTTP(server string) bool {
	if !strings.HasPrefix(strings.ToLower(server), "http://") {
		return false
	}
	rest := server[len("http://"):]
	host := rest
	if i := strings.IndexAny(rest, "/:"); i >= 0 {
		host = rest[:i]
	}
	return host != "localhost" && host != "127.0.0.1" && host != "::1" && host != "[::1]"
}

// optionalBinaries son los binarios opcionales que el agente sondea si
// existen; ubus es el unico imprescindible en OpenWrt.
var optionalBinaries = []string{"ubus", "iwinfo", "iw", "hostapd_cli", "ip", "ping"}

func binaryChecks() doctorCheck {
	var found, missing []string
	for _, name := range optionalBinaries {
		if _, err := exec.LookPath(name); err == nil {
			found = append(found, name)
		} else {
			missing = append(missing, name)
		}
	}
	ubusFound := false
	for _, n := range found {
		if n == "ubus" {
			ubusFound = true
		}
	}
	detail := "found: " + joinOrDash(found) + "; missing: " + joinOrDash(missing)
	return doctorCheck{Key: "binaries", OK: ubusFound, Detail: detail}
}

func joinOrDash(v []string) string {
	if len(v) == 0 {
		return "-"
	}
	return strings.Join(v, ",")
}

func ubusCheck(ctx context.Context) doctorCheck {
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "ubus", "list").Output()
	if err != nil {
		return doctorCheck{Key: "ubus", OK: false, Detail: err.Error()}
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		if l := strings.TrimSpace(line); l != "" {
			seen[l] = true
		}
	}
	var want []string
	for _, key := range []string{"system", "network.interface", "dhcp", "iwinfo"} {
		if seen[key] {
			want = append(want, key)
		}
	}
	return doctorCheck{
		Key:    "ubus",
		OK:     true,
		Detail: fmt.Sprintf("%d objects (answered: %s)", len(seen), joinOrDash(want)),
	}
}

func probeSummary(ctx context.Context, slug, version string) (check doctorCheck, board, model, release, kernel string) {
	type probeOut struct {
		p   *probe.Payload
		err error
	}
	ch := make(chan probeOut, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- probeOut{err: fmt.Errorf("probe panic: %v", r)}
			}
		}()
		prober := probe.NewProber(probe.ShellRunner{}, probe.Options{ScanInterval: probe.ScanDisabled})
		if slug == "" {
			slug = "doctor"
		}
		ch <- probeOut{p: prober.Build(ctx, slug, version)}
	}()
	select {
	case <-ctx.Done():
		return doctorCheck{Key: "probe", OK: false, Detail: "timed out"}, "", "", "", ""
	case out := <-ch:
		if out.err != nil || out.p == nil {
			detail := "no payload"
			if out.err != nil {
				detail = out.err.Error()
			}
			return doctorCheck{Key: "probe", OK: false, Detail: detail}, "", "", "", ""
		}
		p := out.p
		if sd := p.Data.System; sd != nil {
			if sd.Board != nil {
				board = sd.Board.Hostname
				model = sd.Board.Model
				release = sd.Board.Release.Description
			}
			if sd.SysInfo != nil {
				kernel = sd.SysInfo.Kernel
			}
		}
		clients, leases, radios := 0, 0, 0
		if wd := p.Data.Wireless; wd != nil {
			clients = len(wd.Clients)
			radios = len(wd.Radios)
		}
		if dh := p.Data.DHCP; dh != nil {
			leases = len(dh.Leases)
		}
		detail := fmt.Sprintf("clients=%d leases=%d radios=%d", clients, leases, radios)
		if p.Data.Wan != nil {
			detail += " wan=" + map[bool]string{true: "set", false: "empty"}[p.Data.Wan.IP != ""]
		}
		return doctorCheck{Key: "probe", OK: p.Data.System != nil, Detail: detail}, board, model, release, kernel
	}
}

func serverChecks(ctx context.Context, snap map[string]string) []doctorCheck {
	server := strings.TrimRight(snap["NETPULSE_SERVER"], "/")
	slug := snap["NETPULSE_SLUG"]
	token := snap["NETPULSE_TOKEN"]
	if server == "" {
		return []doctorCheck{
			{Key: "server_health", OK: false, Detail: "skipped: no server configured"},
			{Key: "stream", OK: false, Detail: "skipped: no server configured"},
		}
	}
	tr, err := runtime.ServerTransport(server, snap["NETPULSE_SERVER_FP"])
	if err != nil {
		return []doctorCheck{
			{Key: "server_health", OK: false, Detail: "transport: " + err.Error()},
			{Key: "stream", OK: false, Detail: "transport: " + err.Error()},
		}
	}
	client := &http.Client{Transport: tr}

	health := doctorCheck{Key: "server_health"}
	{
		hctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(hctx, http.MethodGet, server+"/api/health", nil)
		resp, err := client.Do(req)
		if err != nil {
			health.Detail = err.Error()
		} else {
			resp.Body.Close()
			health.OK = resp.StatusCode == http.StatusOK
			health.Detail = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
	}

	stream := doctorCheck{Key: "stream"}
	if slug == "" || token == "" {
		stream.Detail = "skipped: slug or token missing"
	} else {
		sctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(sctx, http.MethodGet, server+"/api/agents/"+slug+"/stream", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "text/event-stream")
		resp, err := client.Do(req)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				stream.Detail = "timed out opening the stream"
			} else {
				stream.Detail = err.Error()
			}
		} else {
			stream.OK = resp.StatusCode == http.StatusOK
			switch resp.StatusCode {
			case http.StatusOK:
				stream.Detail = "HTTP 200 (SSE stream open)"
			case http.StatusUnauthorized:
				stream.Detail = "HTTP 401 (token rejected or revoked)"
			default:
				stream.Detail = fmt.Sprintf("HTTP %d", resp.StatusCode)
			}
			resp.Body.Close()
		}
	}
	return []doctorCheck{health, stream}
}
