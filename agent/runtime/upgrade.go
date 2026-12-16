// upgrade.go: self-update del agente (Fase 6.3, issue #243).
//
// Al recibir el evento SSE "upgrade", el agente descarga el binario embebido
// del propio servidor (GET /api/agents/{slug}/binary?arch=...), lo verifica,
// lo intercambia atómicamente por el binario en marcha y reinicia su servicio
// procd (el proceso actual muere y procd relanza el binario nuevo). El
// resultado se reporta a POST /api/agents/{slug}/upgrade-result ANTES del
// reinicio (que mata este proceso). Los embedders pueden sustituir todo esto
// con Options.OnUpgrade.
package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const defaultBinPath = "/usr/sbin/netpulse-agent"

// agentInitScript: script procd que supervisa el agente en OpenWrt y GL.iNet.
// Es una var para que los tests puedan apuntarla a un directorio temporal.
var agentInitScript = "/etc/init.d/netpulse-agent"

// execSelf sustituye la imagen del proceso en marcha por otro binario. Es una
// var para que los tests puedan observarla sin reemplazar el proceso de test.
var execSelf = syscall.Exec

// tmpBinPath es la descarga temporal del binario nuevo antes del swap atómico.
var tmpBinPath = "/tmp/netpulse-agent.new"

// #2372: upgrade seguro. Antes del swap se guarda una copia del binario
// anterior (`<dst>.prev`) y se escribe un marcador pendiente
// (`<dst>.upgrade-pending`) con el plazo de confirmación. El binario nuevo
// confirma al arrancar contra el servidor; si no lo consigue dentro de la
// ventana, el guard de rollback (o el propio proceso si no hay procd)
// restaura el anterior y deja el fallo para reportarlo.
var (
	upgradeConfirmWindow = 60 * time.Second
	upgradeConfirmEvery  = 2 * time.Second
	rollbackGuardScript  = "/tmp/netpulse-agent-rollback.sh"
	// startRollbackGuard es una var para los tests (no lanzar procesos reales).
	startRollbackGuard = spawnRollbackGuard
)

func prevBinaryPath(dst string) string    { return dst + ".prev" }
func upgradeMarkerPath(dst string) string { return dst + ".upgrade-pending" }
func upgradeFailedPath(dst string) string { return dst + ".upgrade-failed" }

// netpulseArch traduce runtime.GOARCH al nombre de binario que sirve el
// servidor (agentbin: amd64/arm64/armv7). GOARCH "arm" (armv7) no casa con
// el sufijo del fichero embebido, así que se normaliza.
func netpulseArch(goarch string) string {
	switch goarch {
	case "arm":
		return "armv7"
	case "amd64", "arm64":
		return goarch
	default:
		return goarch
	}
}

// currentBinPath devuelve la ruta del binario del agente en marcha, para
// intercambiarlo en el sitio correcto (resuelve la variante --tmp en RAM).
// Es una var para poder redirigirla en tests.
var currentBinPath = func() string {
	if exe, err := os.Executable(); err == nil && exe != "" {
		return exe
	}
	return defaultBinPath
}

// progressReader cuenta los bytes leídos y dispara onPct al cruzar cada
// frontera del 5% del total (100% incluido). Los reportes son síncronos:
// el callback hace el POST del paso desde el hilo de la copia (#284: 5%
// para que la timeline muestre movimiento incluso en descargas rápidas).
type progressReader struct {
	r        io.Reader
	total    int64
	done     int64
	boundary int // última frontera del 5% reportada
	onPct    func(pct int)
}

func (p *progressReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	p.done += int64(n)
	if p.total > 0 && p.onPct != nil {
		// Emitir TODAS las fronteras del 5% cruzadas en esta lectura (una
		// Read grande puede saltarse varias).
		for b := int(p.done * 20 / p.total); p.boundary < b; p.boundary++ {
			p.onPct((p.boundary + 1) * 5)
		}
	}
	return n, err
}

// downloadBinary descarga el binario desde url (con Bearer token) y lo deja
// en dest con permisos 0755. Error si la petición no es 200 o el cuerpo está
// vacío. onPct (opcional) recibe el progreso 0-100 de la descarga (#284).
// Devuelve el valor de la cabecera X-Checksum-Sha256 (vacía si el server no
// la manda). El llamante exige que no esté vacía antes de instalar.
func downloadBinary(ctx context.Context, hc *http.Client, url, token, dest string, onPct func(pct int)) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	res, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("binary unavailable (HTTP %d)", res.StatusCode)
	}
	digest := strings.TrimSpace(strings.TrimPrefix(res.Header.Get("X-Checksum-Sha256"), "sha256:"))

	var body io.Reader = res.Body
	if onPct != nil && res.ContentLength > 0 {
		body = &progressReader{r: res.Body, total: res.ContentLength, onPct: onPct}
	}

	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return "", err
	}
	n, copyErr := io.Copy(f, body)
	closeErr := f.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	if n == 0 {
		return "", errors.New("empty binary")
	}
	if err := os.Chmod(dest, 0o755); err != nil {
		return "", err
	}
	return digest, nil
}

// swapBinary intercambia atómicamente src por dst. Si src y dst están en
// distintos filesystems (p. ej. /tmp tmpfs → /usr/sbin overlay en OpenWrt),
// os.Rename falla con EXDEV y se cae a copiar a un temp en el dir de destino
// y renombrar allí (atómico dentro de ese filesystem). El rename sobre un
// binario en ejecución es seguro en Linux: el proceso vivo conserva su inode.
func swapBinary(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// restartService arranca el binario que acaba de instalarse.
//
// Con script procd se le pide el reinicio y el supervisor relanza el proceso,
// que es la vía preferida: si el binario nuevo no arranca, procd reintenta y
// el equipo no se queda a oscuras. Los equipos que no tienen ese script
// (Asuswrt-Merlin instalado a la Merlin bajo /jffs, Synology, cualquier
// instalación manual o por Entware) fallaban aquí: el swap quedaba hecho, el
// proceso seguía con el binario viejo en memoria y nadie se enteraba hasta el
// siguiente reinicio (#1900). En esos casos se reemplaza la imagen del propio
// proceso con exec, que conserva PID, argumentos y entorno y arranca el
// binario nuevo en el sitio.
func restartService(bin string) error {
	if _, err := os.Stat(agentInitScript); err == nil {
		cmd := exec.Command(agentInitScript, "restart")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%s restart: %v (%s)", agentInitScript, err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	if bin == "" {
		bin = currentBinPath()
	}
	if err := execSelf(bin, os.Args, os.Environ()); err != nil {
		return fmt.Errorf("no %s and exec of %s failed: %w", agentInitScript, bin, err)
	}
	return nil
}

// backupBinary guarda una copia del binario en marcha en prev (fsync +
// rename atómico). Sin esta copia no se hace el swap (#2372).
func backupBinary(dst, prev string) error {
	data, err := os.ReadFile(dst)
	if err != nil {
		return err
	}
	tmp := prev + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, prev); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// writeUpgradeMarker escribe el marcador de upgrade pendiente (atómico).
func writeUpgradeMarker(marker, prev, dst string, deadline time.Time) error {
	body := fmt.Sprintf("prev=%s\ndst=%s\ndeadline=%d\n", prev, dst, deadline.Unix())
	tmp := marker + ".tmp"
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, marker); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func parseUpgradeMarker(raw []byte) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

// restoreBinary copia prev sobre dst de forma atómica (tmp + rename).
func restoreBinary(prev, dst string) error {
	data, err := os.ReadFile(prev)
	if err != nil {
		return err
	}
	tmp := dst + ".rollback.tmp"
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// rollbackBinary restaura el binario anterior y retira el marcador pendiente.
func rollbackBinary(prev, dst, marker string) error {
	if err := restoreBinary(prev, dst); err != nil {
		return err
	}
	_ = os.Remove(marker)
	return nil
}

// rollbackGuardScriptBody: guard POSIX en segundo plano (setsid) lanzado
// antes de reiniciar. Si el marcador sigue existiendo al vencer el plazo del
// upgrade, restaura el binario anterior, deja el fallo anotado para que el
// binario restaurado lo reporte al arrancar y reinicia el servicio.
const rollbackGuardScriptBody = `#!/bin/sh
# netpulse-agent rollback guard (#2372)
MARKER="$1"; DST="$2"; PREV="$3"; DEADLINE="$4"; INIT="$5"
[ -f "$MARKER" ] || exit 0
while [ -f "$MARKER" ]; do
  NOW=$(date +%s 2>/dev/null || echo 0)
  if [ "$NOW" -ge "$DEADLINE" ]; then
    if [ -x "$PREV" ]; then
      cp "$PREV" "$DST.rollback.tmp" 2>/dev/null && chmod 0755 "$DST.rollback.tmp" 2>/dev/null && mv "$DST.rollback.tmp" "$DST" || exit 1
      printf 'rolled back: the new binary did not confirm the upgrade within the window\n' > "$DST.upgrade-failed"
      rm -f "$MARKER"
      logger -t netpulse-agent "upgrade rolled back: no confirmation before deadline" 2>/dev/null || true
      [ -x "$INIT" ] && "$INIT" restart >/dev/null 2>&1
    else
      rm -f "$MARKER"
    fi
    exit 0
  fi
  sleep 2
done
exit 0
`

// spawnRollbackGuard escribe y lanza el guard de rollback en segundo plano,
// fuera del grupo de procesos del servicio para sobrevivir al reinicio.
func spawnRollbackGuard(marker, dst, prev string, deadline time.Time) error {
	if _, err := os.Stat(agentInitScript); err != nil {
		return nil // sin supervisor procd no hay servicio que reiniciar
	}
	if err := os.WriteFile(rollbackGuardScript, []byte(rollbackGuardScriptBody), 0o755); err != nil {
		return err
	}
	cmd := exec.Command("/bin/sh", rollbackGuardScript, marker, dst, prev, strconv.FormatInt(deadline.Unix(), 10), agentInitScript)
	if devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0); err == nil {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = devNull, devNull, devNull
		defer devNull.Close()
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return nil
}

// confirmPendingUpgrade (#2372) se llama al arrancar el agente. Si hay un
// upgrade pendiente de confirmar para este binario, lo reporta al servidor
// (reintentando hasta el plazo del marcador); al primer 200 borra el marcador
// y el guard sale. Si el plazo vence sin confirmar: con procd el guard hace
// el rollback; sin procd lo hace este mismo proceso antes de reiniciar. Si no
// hay marcador pero si un fallo anotado por el rollback, lo reporta una vez.
func confirmPendingUpgrade(opts Options, transport http.RoundTripper) {
	dst := currentBinPath()
	marker := upgradeMarkerPath(dst)
	raw, err := os.ReadFile(marker)
	if err != nil {
		reportRolledBackUpgrade(opts, transport, dst)
		return
	}
	meta := parseUpgradeMarker(raw)
	if meta["dst"] != "" && meta["dst"] != dst {
		return
	}
	deadline := time.Now().Add(upgradeConfirmWindow)
	if v, perr := strconv.ParseInt(meta["deadline"], 10, 64); perr == nil && v > 0 {
		deadline = time.Unix(v, 0)
	}
	prev := meta["prev"]
	if prev == "" {
		prev = prevBinaryPath(dst)
	}
	log := opts.logger()
	payload, _ := json.Marshal(map[string]any{"slug": opts.Slug, "ok": true})
	for {
		if err := postJSONBytes(opts, transport, "/api/agents/"+opts.Slug+"/upgrade-result", payload); err == nil {
			_ = os.Remove(marker)
			log.Info("[netpulse-agent] upgrade confirmed after restart", "version", opts.Version)
			return
		}
		if !time.Now().Before(deadline) {
			if _, ierr := os.Stat(agentInitScript); ierr == nil {
				log.Error("[netpulse-agent] upgrade not confirmed in time; the rollback guard will restore the previous binary")
				return
			}
			if err := rollbackBinary(prev, dst, marker); err != nil {
				log.Error("[netpulse-agent] upgrade: rollback failed", "err", err)
				return
			}
			_ = os.WriteFile(upgradeFailedPath(dst), []byte("rolled back: the new binary did not reach the server within the confirmation window\n"), 0o644)
			log.Error("[netpulse-agent] upgrade not confirmed in time: previous binary restored")
			_ = restartService(dst)
			return
		}
		wait := upgradeConfirmEvery
		if rem := time.Until(deadline); rem < wait {
			wait = rem
		}
		if wait > 0 {
			time.Sleep(wait)
		}
	}
}

// reportRolledBackUpgrade da por cerrado el upgrade fallido que dejo el
// rollback (una sola vez: consume el fichero de fallo).
func reportRolledBackUpgrade(opts Options, transport http.RoundTripper, dst string) {
	path := upgradeFailedPath(dst)
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	_ = os.Remove(path)
	reason := strings.TrimSpace(string(raw))
	if reason == "" {
		reason = "upgrade rolled back: the new binary did not confirm"
	}
	opts.logger().Warn("[netpulse-agent] reporting rolled back upgrade", "reason", reason)
	payload, _ := json.Marshal(map[string]any{"slug": opts.Slug, "ok": false, "error": reason})
	for i := 0; i < 3; i++ {
		if err := postJSONBytes(opts, transport, "/api/agents/"+opts.Slug+"/upgrade-result", payload); err == nil {
			return
		}
		time.Sleep(time.Second)
	}
}

// verifySha256 comprueba que el fichero descargado coincide con el digest
// esperado (hex, sin prefijo). Vacío o distinto → error (#284).
func verifySha256(path, want string) error {
	if want == "" {
		return errors.New("the server did not publish an integrity digest")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("sha256 mismatch (expected %s, downloaded %s)", want, got)
	}
	return nil
}

// reportUpgradeProgress POSTea un paso intermedio del upgrade al servidor
// (#284: progreso en vivo). Fire-and-forget: un fallo se loguea y se sigue
// (el progreso es best-effort; el resultado final sí es fiable).
func reportUpgradeProgress(opts Options, transport http.RoundTripper, step string, pct int) {
	m := map[string]any{"slug": opts.Slug, "step": step}
	if pct > 0 {
		m["pct"] = pct
	}
	postJSON(opts, transport, "/api/agents/"+opts.Slug+"/upgrade-progress", m)
}

// reportUpgradeResult POSTea el resultado del upgrade al servidor.
func reportUpgradeResult(opts Options, transport http.RoundTripper, ok bool, errMsg string) {
	m := map[string]any{"slug": opts.Slug, "ok": ok}
	if errMsg != "" {
		m["error"] = errMsg
	}
	postJSON(opts, transport, "/api/agents/"+opts.Slug+"/upgrade-result", m)
}

// handleUpgrade procesa el evento SSE "upgrade": descarga el binario, lo
// verifica, hace el swap atómico, reporta el resultado y reinicia el servicio
// (que mata este proceso; procd relanza el binario nuevo).
func handleUpgrade(opts Options, transport http.RoundTripper, data string) {
	arch := runtime.GOARCH
	if data != "" {
		var p struct {
			Arch string `json:"arch"`
		}
		if err := json.Unmarshal([]byte(data), &p); err == nil && p.Arch != "" {
			arch = p.Arch
		}
	}
	arch = netpulseArch(arch)
	log := opts.logger()

	log.Info("[netpulse-agent] upgrade started", "slug", opts.Slug, "arch", arch)
	url := opts.Server + "/api/agents/" + opts.Slug + "/binary?arch=" + arch
	hc := &http.Client{Transport: transport, Timeout: 2 * time.Minute}

	// #2037: el binario descargado vive en /tmp, que en un router es tmpfs
	// (RAM). Cualquier salida entre la descarga y el swap (digest ausente,
	// sha256 distinto, swap fallido, descarga a medias) dejaba el fichero
	// ocupando memoria hasta el reinicio. Tras un swap correcto la ruta ya no
	// existe y este Remove no hace nada.
	temporal := tmpBinPath
	defer func() { _ = os.Remove(temporal) }()

	reportUpgradeProgress(opts, transport, "downloading", 0)
	digest, err := downloadBinary(context.Background(), hc, url, opts.Token, tmpBinPath, func(pct int) {
		reportUpgradeProgress(opts, transport, "downloading", pct)
	})
	if err != nil {
		log.Error("[netpulse-agent] upgrade: download failed", "err", err)
		reportUpgradeResult(opts, transport, false, err.Error())
		return
	}

	// Integridad (#284): sha256 obligatorio contra la cabecera del servidor,
	// ANTES del swap. Sin digest no se instala nada.
	if digest == "" {
		err := errors.New("the server did not send X-Checksum-Sha256; upgrade rejected")
		log.Error("[netpulse-agent] upgrade: missing digest", "err", err)
		reportUpgradeResult(opts, transport, false, err.Error())
		return
	}
	reportUpgradeProgress(opts, transport, "verifying", 0)
	if err := verifySha256(tmpBinPath, digest); err != nil {
		log.Error("[netpulse-agent] upgrade: verification failed", "err", err)
		reportUpgradeResult(opts, transport, false, err.Error())
		return
	}

	dst := currentBinPath()
	prev := prevBinaryPath(dst)
	reportUpgradeProgress(opts, transport, "swapping", 0)
	// #2372: copia del binario anterior ANTES de tocar dst. Sin copia no hay
	// vuelta atras: si no se puede guardar, el upgrade no se hace.
	if err := backupBinary(dst, prev); err != nil {
		log.Error("[netpulse-agent] upgrade: backup of the previous binary failed", "err", err, "dst", dst)
		reportUpgradeResult(opts, transport, false, "no se pudo guardar copia del binario anterior: "+err.Error())
		return
	}
	if err := swapBinary(tmpBinPath, dst); err != nil {
		log.Error("[netpulse-agent] upgrade: swap failed", "err", err, "dst", dst)
		reportUpgradeResult(opts, transport, false, err.Error())
		return
	}
	// #2372: marcador de upgrade pendiente de confirmar y guard de rollback.
	marker := upgradeMarkerPath(dst)
	deadline := time.Now().Add(upgradeConfirmWindow)
	if err := writeUpgradeMarker(marker, prev, dst, deadline); err != nil {
		log.Error("[netpulse-agent] upgrade: cannot write the pending marker, restoring the previous binary", "err", err)
		if rbErr := restoreBinary(prev, dst); rbErr != nil {
			log.Error("[netpulse-agent] upgrade: restore after marker failure also failed", "err", rbErr)
		}
		reportUpgradeResult(opts, transport, false, "no se pudo escribir el marcador de upgrade: "+err.Error())
		return
	}
	if err := startRollbackGuard(marker, dst, prev, deadline); err != nil {
		log.Warn("[netpulse-agent] upgrade: rollback guard not started", "err", err)
	}

	log.Info("[netpulse-agent] upgrade: binary swapped, restarting service", "dst", dst)
	reportUpgradeProgress(opts, transport, "restarting", 0)
	// #2372: el ok NO se reporta aqui: lo confirma el binario nuevo al
	// arrancar (o lo desmiente el rollback). Si el reinicio falla, se vuelve
	// al binario anterior en el acto y se reporta el motivo.
	if err := restartService(dst); err != nil {
		log.Error("[netpulse-agent] upgrade: restart failed, restoring the previous binary", "err", err, "dst", dst)
		if rbErr := rollbackBinary(prev, dst, marker); rbErr != nil {
			log.Error("[netpulse-agent] upgrade: rollback after restart failure failed", "err", rbErr)
		}
		reportUpgradeResult(opts, transport, false, "reinicio falló: "+err.Error())
	}
}
