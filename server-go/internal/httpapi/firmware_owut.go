// firmware_owut.go - ciclo owut completo y recurrencia de firmware (#761).
//
// Endpoints: lista de versiones (dropdown), instalación del paquete owut,
// upgrade desatendido (máquina de estados running -> rebooting -> done) y
// programación recurrente (once/weekly/monthly, idempotente). El resultado
// de cada intento (éxito o fallo) se emite como alerta urgent, que llega al
// feed, push, webhook y Telegram con la configuración existente.
package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/adapters"
	"github.com/gnacho/netpulse/server-go/internal/alerts"
	"github.com/gnacho/netpulse/server-go/internal/auth"
	"github.com/gnacho/netpulse/server-go/internal/firmware"
	"github.com/gnacho/netpulse/server-go/internal/routerstore"
)

// Cinturones de plataforma (#761): firmware de fabricante fuera, y sin owut
// instalado no se lanza nada.
var (
	errVendorFirmware   = errors.New("vendor firmware (GL.iNet) unsupported")
	ErrOwutNotInstalled = errors.New("owut is not installed on the router")
)

// alertEmitter lo cumple *alerts.Engine (mismo patrón que speedtest).
type alertEmitter interface {
	Emit(ev alerts.AlertEvent) bool
}

// platformCacheEntry cachea la plataforma (owut + vendor) por router (1 h):
// el loop de recurrencia y los endpoints la consultan y sondear por SSH en
// cada operación sería ruido innecesario.
type platformCacheEntry struct {
	p  firmware.Platform
	at time.Time
}

var (
	owutDetectCacheTTL = time.Hour
	// owutRebootGrace: margen para que el router reinicie, vuelva el sondeo
	// y el board info reporte la versión nueva.
	owutRebootGrace = 15 * time.Minute
	// owutSSHMinRun: si la sesión SSH muere antes de este umbral, no fue el
	// reinicio del sysupgrade: el comando ni arrancó. No es suficiente por
	// sí solo (#1771): un flash rápido muere antes y caía a "failed".
	owutSSHMinRun = 30 * time.Second
	// owutRebootPoll: cadencia de sondeo dentro de awaitReboot.
	owutRebootPoll = 20 * time.Second
	recTickEvery   = time.Minute
)

func (s *server) registerFirmwareOwutRoutes(mux *http.ServeMux) {
	if s.firmware == nil {
		return
	}

	// GET versions: candidatos del dropdown (requiere owut en el router).
	mux.Handle("GET /api/firmware-upgrades/{routerId}/owut-versions", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("routerId")
		host := s.hostOfRouter(id)
		if host == "" {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		if s.pool == nil {
			writeError(w, http.StatusServiceUnavailable, "no_ssh_pool")
			return
		}
		resp := struct {
			Current        string                 `json:"current"`
			OwutAvailable  bool                   `json:"owutAvailable"`
			VendorFirmware string                 `json:"vendorFirmware,omitempty"`
			Versions       []firmware.OwutVersion `json:"versions"`
			Error          string                 `json:"error,omitempty"`
		}{Current: s.detectedFirmwareVersion(id)}
		plat := s.platform(id, host)
		if plat.Vendor != "" {
			// Firmware de fabricante: sus updates los gestiona el vendor.
			resp.VendorFirmware = plat.Vendor
			resp.Versions = []firmware.OwutVersion{}
			writeJSON(w, http.StatusOK, resp)
			return
		}
		if !plat.Owut {
			resp.Versions = []firmware.OwutVersion{}
			writeJSON(w, http.StatusOK, resp)
			return
		}
		resp.OwutAvailable = true
		versions, err := firmware.ListOwutVersions(s.pool, host, resp.Current)
		if err != nil {
			resp.Error = err.Error()
			resp.Versions = []firmware.OwutVersion{}
		} else {
			resp.Versions = versions
		}
		writeJSON(w, http.StatusOK, resp)
	})))

	// POST owut-install: instala el paquete owut con apk u opkg.
	mux.Handle("POST /api/firmware-upgrades/{routerId}/owut-install", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("routerId")
		host := s.hostOfRouter(id)
		if host == "" {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		if s.pool == nil {
			writeError(w, http.StatusServiceUnavailable, "no_ssh_pool")
			return
		}
		if s.platform(id, host).Vendor != "" {
			writeError(w, http.StatusUnprocessableEntity, "vendor_firmware",
				"El router lleva firmware del fabricante (GL.iNet): NetPulse no gestiona sus actualizaciones, usa su propio panel.")
			return
		}
		output, err := firmware.InstallOwut(s.pool, host)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "owut_install_failed", err.Error())
			return
		}
		s.invalidatePlatformCache(id)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "output": output})
	})))

	// POST owut-upgrade: lanza el attended upgrade desatendido (ASU).
	mux.Handle("POST /api/firmware-upgrades/{routerId}/owut-upgrade", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("routerId")
		var body struct {
			TargetVersion string   `json:"targetVersion"`
			RemovePkgs    []string `json:"removePackages"`
			Force         bool     `json:"force"`
		}
		if st := readJSONBody(w, r, &body); st != 0 {
			writeBodyError(w, st, "invalid_body", "")
			return
		}
		if body.TargetVersion == "" {
			writeError(w, http.StatusBadRequest, "invalid_body", "targetVersion es requerido")
			return
		}
		if !firmware.ValidOpenWrtVersion(body.TargetVersion) {
			writeError(w, http.StatusBadRequest, "invalid_target_version",
				"targetVersion debe ser una versión OpenWrt (p. ej. 25.12.5), no un texto libre")
			return
		}
		if host := s.hostOfRouter(id); host != "" && s.platform(id, host).Vendor != "" {
			writeError(w, http.StatusUnprocessableEntity, "vendor_firmware",
				"El router lleva firmware del fabricante (GL.iNet): NetPulse no gestiona sus actualizaciones, usa su propio panel.")
			return
		}
		upgradeID, err := s.startOwutUpgrade(id, body.TargetVersion, "manual", body.RemovePkgs, body.Force)
		switch {
		case errors.Is(err, firmware.ErrUpgradeInProgress):
			writeError(w, http.StatusConflict, "upgrade_in_progress", "Ya hay un upgrade en curso")
		case errors.Is(err, errVendorFirmware):
			writeError(w, http.StatusUnprocessableEntity, "vendor_firmware",
				"El router lleva firmware del fabricante (GL.iNet): NetPulse no gestiona sus actualizaciones, usa su propio panel.")
		case errors.Is(err, ErrOwutNotInstalled):
			writeError(w, http.StatusPreconditionFailed, "owut_not_installed",
				"owut is not installed on the router: instálalo primero con el botón Instalar owut.")
		case errors.Is(err, errRouterNotFound):
			writeError(w, http.StatusNotFound, "not_found")
		case err != nil:
			writeError(w, http.StatusInternalServerError, "firmware_error", err.Error())
		default:
			writeJSON(w, http.StatusAccepted, map[string]any{"upgradeId": upgradeID, "engine": "owut"})
		}
	})))

	// POST owut-download: construye y descarga la imagen en el router SIN
	// flashear (paso intermedio del flujo por pasos, #1414). Síncrono: la
	// salida completa es la revisión del admin antes de instalar.
	mux.Handle("POST /api/firmware-upgrades/{routerId}/owut-download", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setLongWriteDeadline(w, owutDownloadWriteCeiling)
		id := r.PathValue("routerId")
		host := s.hostOfRouter(id)
		if host == "" {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		if s.pool == nil {
			writeError(w, http.StatusServiceUnavailable, "no_ssh_pool")
			return
		}
		plat := s.platform(id, host)
		if plat.Vendor != "" {
			writeError(w, http.StatusUnprocessableEntity, "vendor_firmware",
				"El router lleva firmware del fabricante (GL.iNet): NetPulse no gestiona sus actualizaciones, usa su propio panel.")
			return
		}
		if !plat.Owut {
			writeError(w, http.StatusPreconditionFailed, "owut_not_installed",
				"owut is not installed on the router: instálalo primero con el botón Instalar owut.")
			return
		}
		var body struct {
			TargetVersion string   `json:"targetVersion"`
			RemovePkgs    []string `json:"removePackages"`
			Force         bool     `json:"force"`
		}
		if st := readJSONBody(w, r, &body); st != 0 {
			writeBodyError(w, st, "invalid_body", "")
			return
		}
		cmd := firmware.OwutDownloadCmd(firmware.OwutCmd{
			Target:      body.TargetVersion,
			Current:     s.detectedFirmwareVersion(id),
			RemovePkgs:  body.RemovePkgs,
			RemoveInUCI: firmware.EnsureOwutRemoveInUCI(s.pool, host, body.RemovePkgs),
			Force:       body.Force,
		})
		exit, out, err := firmware.RunOwutDownload(s.pool, host, cmd)
		if err != nil || exit != 0 {
			msg := owutTail(out, err)
			if msg == "" {
				msg = fmt.Sprintf("owut download falló (exit %d)", exit)
			}
			writeJSON(w, http.StatusBadGateway, map[string]any{
				"error": "owut_download_failed", "message": msg,
				"command": cmd, "output": owutEcho(cmd, out),
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "command": cmd, "output": owutEcho(cmd, out)})
	})))

	// POST owut-install-image: flashea la imagen que owut-download dejó en el
	// router (#1414, paso final del flujo por pasos). Igual que owut-upgrade:
	// 202 inmediata, la máquina de estados confirma tras el reboot.
	mux.Handle("POST /api/firmware-upgrades/{routerId}/owut-install-image", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("routerId")
		host := s.hostOfRouter(id)
		if host == "" {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		if s.pool == nil {
			writeError(w, http.StatusServiceUnavailable, "no_ssh_pool")
			return
		}
		plat := s.platform(id, host)
		if plat.Vendor != "" {
			writeError(w, http.StatusUnprocessableEntity, "vendor_firmware",
				"El router lleva firmware del fabricante (GL.iNet): NetPulse no gestiona sus actualizaciones, usa su propio panel.")
			return
		}
		if !plat.Owut {
			writeError(w, http.StatusPreconditionFailed, "owut_not_installed",
				"owut is not installed on the router: instálalo primero con el botón Instalar owut.")
			return
		}
		// #1769: sin imagen descargada no se entra en la máquina de estados:
		// el error crudo de sysupgrade no dice al admin qué hacer.
		if !firmware.HasOwutDownloadedImage(s.pool, host) {
			writeError(w, http.StatusPreconditionFailed, "owut_no_image",
				"No hay imagen descargada en el router: ejecuta antes Descargar imagen (owut download) y revisa su salida.")
			return
		}
		target := ""
		if t, _ := s.firmware.GetTarget(id); t != nil {
			target = t.TargetVersion
		}
		uid, err := s.firmware.BeginUpgradeIfIdle(id, target, "", "")
		if err != nil {
			if errors.Is(err, firmware.ErrUpgradeInProgress) {
				writeError(w, http.StatusConflict, "upgrade_in_progress", "Ya hay un upgrade en curso")
			} else {
				writeError(w, http.StatusInternalServerError, "firmware_error", err.Error())
			}
			return
		}
		_ = s.firmware.SetEngine(uid, "owut")
		go s.runOwutInstallImage(uid, id, host, target)
		writeJSON(w, http.StatusAccepted, map[string]any{"upgradeId": uid, "engine": "owut"})
	})))

	// GET/PUT/DELETE recurrence: programación once/weekly/monthly.
	mux.Handle("GET /api/firmware-upgrades/{routerId}/recurrence", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("routerId")
		rc := firmware.LoadRecurrence(s.db.DB, id)
		out := map[string]any{"recurrence": rc}
		if rc.Enabled {
			next := firmware.NextRecurrenceAt(rc, time.Now())
			if !next.IsZero() {
				out["nextRunMs"] = next.UnixMilli()
			}
		}
		writeJSON(w, http.StatusOK, out)
	})))

	mux.Handle("PUT /api/firmware-upgrades/{routerId}/recurrence", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("routerId")
		var body firmware.Recurrence
		if st := readJSONBody(w, r, &body); st != 0 {
			writeBodyError(w, st, "invalid_body", "")
			return
		}
		prev := firmware.LoadRecurrence(s.db.DB, id)
		body.LastRunMs = prev.LastRunMs
		if err := firmware.SaveRecurrence(s.db.DB, id, body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_body", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})))

	mux.Handle("DELETE /api/firmware-upgrades/{routerId}/recurrence", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("routerId")
		firmware.DisableRecurrence(s.db.DB, id)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})))
}

// startOwutUpgrade crea la fila del upgrade y lanza la goroutine que lo
// ejecuta por SSH. El POST responde 202 inmediatamente; el progreso se sigue
// por GET /api/firmware-upgrades (item.upgrade).
func (s *server) startOwutUpgrade(routerID, targetVersion, origin string, removePkgs []string, force bool) (int64, error) {
	host := s.hostOfRouter(routerID)
	if host == "" {
		return 0, errRouterNotFound
	}
	if s.pool == nil {
		return 0, errors.New("no SSH pool")
	}
	// Cinturones de platform (#761): firmware de fabricante fuera, y sin
	// owut instalado no se lanza nada (el comando moriría en 127).
	if plat := s.platform(routerID, host); plat.Vendor != "" {
		return 0, errVendorFirmware
	} else if !plat.Owut {
		return 0, ErrOwutNotInstalled
	}
	id, err := s.firmware.BeginUpgradeIfIdle(routerID, targetVersion, "", "")
	if err != nil {
		return 0, err
	}
	_ = s.firmware.SetEngine(id, "owut")
	removeInUCI := firmware.EnsureOwutRemoveInUCI(s.pool, host, removePkgs)
	go s.runOwutUpgrade(id, routerID, host, targetVersion, origin, removePkgs, removeInUCI, force)
	return id, nil
}

// runOwutUpgrade ejecuta `owut upgrade` y decide la transición. La muerte de
// la sesión SSH tras >owutSSHMinRun es el final NORMAL del flash (el sysupgrade
// reinicia el router); el resultado se confirma mirando el board info.
func (s *server) runOwutUpgrade(id int64, routerID, host, target, origin string, removePkgs []string, removeInUCI, force bool) {
	from := ""
	if s.boardVersionFn != nil {
		from = s.boardVersionFn(routerID)
	}
	cmd := firmware.OwutUpgradeCmd(firmware.OwutCmd{
		Target:      target,
		Current:     from,
		RemovePkgs:  removePkgs,
		RemoveInUCI: removeInUCI,
		Force:       force,
	})
	log.Printf("[netpulse:firmware] owut upgrade %s: %s", routerID, cmd)
	_ = s.firmware.SetStatus(id, "running", "", "")
	// #761: antes de flashear, asegurar que el stack presente (netgrip /
	// agente) sobrevive al update (ASU no puede empaquetarlos: sin feed).
	if err := firmware.EnsureStackPreserved(s.pool, host); err != nil {
		log.Printf("[netpulse:firmware] preserve-stack %s failed (continuing): %v", routerID, err)
	}
	start := time.Now()
	exit, out, err := firmware.RunOwutUpgrade(s.pool, host, cmd)
	dur := time.Since(start)
	switch {
	case err == nil && exit == 0 && strings.Contains(out, "no changes"):
		_ = s.firmware.SetStatus(id, "done", "sin cambios: ya estaba al día", "")
	// #1771: la muerte de la sesión SSH es el final normal del flash aunque
	// sea rápida; la línea "rebooting" de owut lo confirma.
	case (err == nil && exit == 0) ||
		(err != nil && (dur >= owutSSHMinRun || strings.Contains(out, "rebooting"))):
		s.awaitReboot(id, routerID, target, origin, from)
	default:
		msg := owutTail(out, err)
		if strings.TrimSpace(msg) == "" {
			msg = fmt.Sprintf("owut terminó sin salida (exit %d)", exit)
		}
		log.Printf("[netpulse:firmware] owut upgrade %s failed (exit %d): %s", routerID, exit, msg)
		_ = s.firmware.SetStatus(id, "failed", msg, "")
		s.emitFirmwareResult(routerID, from, target, origin, false, msg)
	}
}

// runOwutInstallImage ejecuta `owut install` (flash de la imagen ya
// descargada por owut-download, paso final de #1414). Igual semántica que
// runOwutUpgrade: la muerte de la sesión SSH tras >owutSSHMinRun es el final
// NORMAL del flash; el resultado se confirma mirando el board info.
func (s *server) runOwutInstallImage(id int64, routerID, host, target string) {
	from := ""
	if s.boardVersionFn != nil {
		from = s.boardVersionFn(routerID)
	}
	_ = s.firmware.SetStatus(id, "running", "", "")
	if err := firmware.EnsureStackPreserved(s.pool, host); err != nil {
		log.Printf("[netpulse:firmware] preserve-stack %s failed (continuing): %v", routerID, err)
	}
	start := time.Now()
	exit, out, err := firmware.RunOwutUpgrade(s.pool, host, firmware.OwutInstallCmd())
	dur := time.Since(start)
	switch {
	case err == nil && exit == 0 && strings.Contains(out, "rebooting"):
		// #1771: al reiniciar el router la sesión SSH puede cerrar limpia
		// (sin error de transporte) y el marcador __owut_exit__ nunca se
		// imprime (el shell muere): la línea de reboot confirma el flash.
		s.awaitReboot(id, routerID, target, "manual", from)
	case err == nil && exit == 0:
		// owut install puede terminar sin reiniciar si no había imagen
		// descargada: no es un éxito, es un no-op que hay que decir.
		msg := strings.TrimSpace(out)
		if msg == "" {
			msg = "owut install terminó sin flashear (¿sin imagen descargada con owut download?)"
		}
		_ = s.firmware.SetStatus(id, "failed", msg, "")
		s.emitFirmwareResult(routerID, from, target, "manual", false, msg)
	case err != nil && (dur >= owutSSHMinRun || strings.Contains(out, "rebooting")):
		// #1771: "Installing ... and rebooting..." con la sesión muerta es un
		// flash en curso, no un fallo, aunque muera antes de owutSSHMinRun.
		s.awaitReboot(id, routerID, target, "manual", from)
	default:
		msg := owutTail(out, err)
		if strings.TrimSpace(msg) == "" {
			msg = fmt.Sprintf("owut install falló (exit %d)", exit)
		}
		// #1769: si el fallo es "no hay imagen", el detalle debe decir qué
		// hacer, no repetir el error de sysupgrade.
		if strings.Contains(out, "Image file") && strings.Contains(out, "does not exist") {
			msg = "No hay imagen descargada en el router: ejecuta antes Descargar imagen (owut download) y revisa su salida."
		}
		log.Printf("[netpulse:firmware] owut install %s failed (exit %d): %s", routerID, exit, owutTail(out, err))
		_ = s.firmware.SetStatus(id, "failed", msg, "")
		s.emitFirmwareResult(routerID, from, target, "manual", false, msg)
	}
}

// awaitReboot espera a que el router vuelva del sysupgrade y su board info
// reporte la versión objetivo. Deadline: owutRebootGrace.
func (s *server) awaitReboot(id int64, routerID, target, origin, from string) {
	_ = s.firmware.SetStatus(id, "rebooting", "", "")
	deadline := time.Now().Add(owutRebootGrace)
	for time.Now().Before(deadline) {
		time.Sleep(owutRebootPoll)
		if v := s.detectedFirmwareVersion(routerID); (target != "" && v == target) || (target == "" && v != "" && v != from) {
			_ = s.firmware.SetStatus(id, "done", "", "")
			// #1825: el flujo owut no pasa por el callback del agente, así
			// que el target guardado se quedaba con la versión anterior. Se
			// actualiza aquí, con la que acaba de confirmar el board.
			if t, _ := s.firmware.GetTarget(routerID); t != nil && v != "" {
				t.CurrentVersion = v
				_ = s.firmware.SetTarget(*t)
			}
			s.emitFirmwareResult(routerID, from, target, origin, true, "")
			return
		}
	}
	msg := "sin confirmación tras el reinicio (¿versión instalada distinta del objetivo?)"
	_ = s.firmware.SetStatus(id, "failed", msg, "")
	s.emitFirmwareResult(routerID, from, target, origin, false, msg)
}

// detectedFirmwareVersion: última versión reportada por el board info.
func (s *server) detectedFirmwareVersion(routerID string) string {
	if s.adapter == nil {
		return ""
	}
	if bi := s.adapter.BoardInfoFor(routerID); bi != nil {
		return bi.Release.Version
	}
	return ""
}

// boardInfoFor expone el board info completo (tests y debug).
func (s *server) boardInfoFor(routerID string) *adapters.BoardInfo {
	if s.adapter == nil {
		return nil
	}
	return s.adapter.BoardInfoFor(routerID)
}

// owutTail recorta la salida de owut para el campo error (últimas líneas).
func owutTail(out string, err error) string {
	msg := strings.TrimSpace(out)
	if err != nil {
		if msg != "" {
			msg += "; "
		}
		msg += err.Error()
	}
	if len(msg) > 400 {
		msg = "..." + msg[len(msg)-400:]
	}
	return msg
}

// owutEcho antepone el comando ejecutado a la salida (#1978). El admin veía
// el error en una caja roja sin saber qué se había lanzado en la unidad, y la
// respuesta de owut no incluye la línea de invocación.
func owutEcho(cmd, out string) string {
	if strings.TrimSpace(cmd) == "" {
		return out
	}
	return "$ " + cmd + "\n\n" + out
}

// emitFirmwareResult notifica el resultado de un intento de upgrade (éxito o
// fallo, manual o programado). Urgent para cruzar el Notifier (Telegram,
// push, webhook); severity info/warn según resultado.
func (s *server) emitFirmwareResult(routerID, from, to, origin string, ok bool, detail string) {
	if s.alertEmitter == nil {
		return
	}
	name := routerID
	if rt := s.routerName(routerID); rt != "" {
		name = rt
	}
	originTxt := "manual"
	if origin == "scheduled" {
		originTxt = "programado"
	}
	ev := alerts.AlertEvent{
		ID:       fmt.Sprintf("alert-firmware-upgrade-%s-%d", routerID, time.Now().UnixMilli()),
		Category: alerts.CatSystem,
		// #1776: un upgrade lanzado a mano no necesita avisar urgent a toda
		// la flota: quien lo lanzó lo está viendo. Fallos y programados sí.
		Urgent:   !ok || origin != "manual",
		RouterID: routerID,
		Time:     "just now",
		Ts:       time.Now().Unix(),
		Vars:     map[string]string{"router": name, "from": from, "to": to, "origin": originTxt},
	}
	if ok {
		ev.Severity = "info"
		ev.Type = "firmware-upgrade-done"
		ev.Title = "Firmware actualizado"
		ev.Description = fmt.Sprintf("%s: %s -> %s (owut, %s)", name, from, to, originTxt)
	} else {
		ev.Severity = "warn"
		ev.Type = "firmware-upgrade-failed"
		ev.Title = "Actualización de firmware fallida"
		ev.Description = fmt.Sprintf("%s: objetivo %s (owut, %s): %s", name, to, originTxt, detail)
		ev.Vars["detail"] = detail
	}
	s.alertEmitter.Emit(ev)
}

// emitFirmwareConfigAlert avisa de una recurrencia desactivada por config
// inválida (sin target guardado, sin motor disponible).
func (s *server) emitFirmwareConfigAlert(routerID, reason string) {
	if s.alertEmitter == nil {
		return
	}
	name := routerID
	if rt := s.routerName(routerID); rt != "" {
		name = rt
	}
	s.alertEmitter.Emit(alerts.AlertEvent{
		ID:          fmt.Sprintf("alert-firmware-recurrence-%s-%d", routerID, time.Now().UnixMilli()),
		Category:    alerts.CatSystem,
		Urgent:      true,
		Severity:    "warn",
		RouterID:    routerID,
		Title:       "Firmware schedule disabled",
		Description: fmt.Sprintf("%s: %s", name, reason),
		Time:        "just now",
		Ts:          time.Now().Unix(),
	})
}

// routerName resuelve el nombre visible del router (fallback: su ID).
func (s *server) routerName(routerID string) string {
	if s.db == nil {
		return ""
	}
	for _, rt := range routerstore.ListRouters(s.db.DB) {
		if rt.ID == routerID {
			return rt.Name
		}
	}
	return ""
}

// --- Detección owut cacheada ---

func (s *server) platform(routerID, host string) firmware.Platform {
	s.owutMu.Lock()
	defer s.owutMu.Unlock()
	if s.owutCache == nil {
		s.owutCache = map[string]platformCacheEntry{}
	}
	if e, ok := s.owutCache[routerID]; ok && time.Since(e.at) < owutDetectCacheTTL {
		return e.p
	}
	p := firmware.DetectPlatform(s.pool, host)
	s.owutCache[routerID] = platformCacheEntry{p: p, at: time.Now()}
	return p
}

func (s *server) invalidatePlatformCache(routerID string) {
	s.owutMu.Lock()
	defer s.owutMu.Unlock()
	delete(s.owutCache, routerID)
}

// --- Loop de recurrencia (#761) ---

// firmwareRecurrenceLoop: tick corto; el vencimiento se deriva del last_run
// persistido (reboot-safe). Solo en live (en demo no hay datos que actualizar).
func (s *server) firmwareRecurrenceLoop(ctx context.Context, tickEvery time.Duration) {
	ticker := time.NewTicker(tickEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.recurrenceTick()
		}
	}
}

func (s *server) recurrenceTick() {
	if s.db == nil || s.firmware == nil {
		return
	}
	now := time.Now()
	for _, rt := range routerstore.ListRouters(s.db.DB) {
		if !agentUpgradeable(rt.Type) {
			continue
		}
		rc := firmware.LoadRecurrence(s.db.DB, rt.ID)
		if !firmware.RecurrenceDue(rc, now) {
			continue
		}
		s.recMu.Lock()
		if s.recInFlight[rt.ID] {
			s.recMu.Unlock()
			continue
		}
		if s.recInFlight == nil {
			s.recInFlight = map[string]bool{}
		}
		s.recInFlight[rt.ID] = true
		s.recMu.Unlock()
		go func(id string) {
			defer func() {
				s.recMu.Lock()
				delete(s.recInFlight, id)
				s.recMu.Unlock()
			}()
			s.runRecurrenceShot(id)
		}(rt.ID)
	}
}

// runRecurrenceShot ejecuta un disparo vencido. Idempotente por contrato: si
// la versión instalada ya coincide con el target, no-op silencioso; el
// resultado real (éxito/fallo) se notifica desde la máquina de estados owut.
func (s *server) runRecurrenceShot(routerID string) {
	target, err := s.firmware.GetTarget(routerID)
	if err != nil || target == nil || target.TargetVersion == "" {
		firmware.DisableRecurrence(s.db.DB, routerID)
		s.emitFirmwareConfigAlert(routerID, "no firmware target saved")
		return
	}
	current := ""
	if s.boardVersionFn != nil {
		current = s.boardVersionFn(routerID)
	}
	if current != "" && current == target.TargetVersion {
		// Al día: el disparo consume el slot sin flashear nada (#761).
		firmware.SetRecurrenceLastRun(s.db.DB, routerID, time.Now().UnixMilli())
		return
	}
	firmware.SetRecurrenceLastRun(s.db.DB, routerID, time.Now().UnixMilli())
	host := s.hostOfRouter(routerID)
	if host != "" && s.pool != nil {
		if plat := s.platform(routerID, host); plat.Vendor != "" {
			firmware.DisableRecurrence(s.db.DB, routerID)
			s.emitFirmwareConfigAlert(routerID, "router running vendor firmware (GL.iNet): its updates are managed by its own panel")
			return
		}
	}
	if host != "" && s.pool != nil && s.platform(routerID, host).Owut {
		// El flujo programado no puede pedir confirmacion: nunca fuerza los
		// avisos de owut (downgrades). Si aparecen, el intento falla y la
		// alerta lo dice, que es preferible a un downgrade silencioso.
		if _, err := s.startOwutUpgrade(routerID, target.TargetVersion, "scheduled", nil, false); err != nil {
			s.emitFirmwareResult(routerID, current, target.TargetVersion, "scheduled", false, err.Error())
		}
		return
	}
	// Sin owut: motor clásico si hay imagen URL+checksum configurada.
	if target.TargetURL != "" && s.firmwareEngine != nil {
		if _, err := s.firmwareEngine.StartUpgrade(routerID); err != nil {
			s.emitFirmwareResult(routerID, current, target.TargetVersion, "scheduled", false, err.Error())
		}
		return
	}
	firmware.DisableRecurrence(s.db.DB, routerID)
	s.emitFirmwareConfigAlert(routerID, "router without owut and without an image URL for the classic engine")
}
