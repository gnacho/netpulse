// upgrade.go - Fase 6.3 (issue #243): self-update del agente usando el binario
// que ya sirve el servidor (GET /api/agents/{slug}/binary).
//
//	POST /api/agents/{slug}/upgrade          - admin: envía el comando "upgrade"
//	                                          al agente vía SSE para que descargue
//	                                          el binario embebido, lo intercambie
//	                                          y reinicie su servicio procd.
//	POST /api/agents/{slug}/upgrade-progress - el agente reporta pasos
//	                                          intermedios (downloading con
//	                                          porcentaje, swapping, restarting).
//	                                          Auth por token de agente (#284).
//	POST /api/agents/{slug}/upgrade-result   - el agente reporta el resultado
//	                                          (auth por token de agente).
//	POST /api/agents/upgrade-all             - admin (#251): envía "upgrade" a
//	                                          todos los agentes con update
//	                                          disponible y devuelve el resultado
//	                                          por slug.
package httpapi

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/agentbin"
	"github.com/gnacho/netpulse/server-go/internal/sse"
	"github.com/gnacho/netpulse/server-go/internal/vercmp"
)

// Pasos del progreso de upgrade (los intermedios los envía el agente; los
// terminales los fija el server a partir de upgrade-result).
const (
	upgradeStepRequested   = "requested"      // comando enviado por SSE
	upgradeStepDownloading = "downloading"    // descargando el binario (con pct)
	upgradeStepVerifying   = "verifying"      // comprobando sha256 de la descarga
	upgradeStepSwapping    = "swapping"       // intercambio atómico del binario
	upgradeStepRestarting  = "restarting"     // swap ok, reinicio del servicio
	upgradeStepRestartFail = "restart_failed" // el reinicio no llegó a arrancar el binario nuevo (#1900)
	upgradeStepDone        = "done"           // el agente ya empuja la versión objetivo (#401)
	upgradeStepFailed      = "failed"         // upgrade-result con error
	upgradeStepQueued      = "queued"         // en cola hasta que el agente conecte
)

// upgradeStateTTL: cuánto se expone un paso sin actividad antes de dejar de
// incluirlo en GET /api/agents. Cubre el ciclo completo (descarga + swap +
// reinicio + primer push) con margen amplio. El estado "queued" vive más:
// el agente puede tardar minutos en re-conectar su stream (backoff SSE).
// El paso terminal "done" vive poco: su trabajo es cerrar el ciclo en el
// feed y mostrar "actualizado" un instante (#401).
const (
	upgradeStateTTL   = 3 * time.Minute
	upgradeQueuedTTL  = 30 * time.Minute
	upgradeDoneTTL    = 45 * time.Second
	upgradeFailedTTL  = 10 * time.Minute
	upgradeHistoryCap = 16
	// upgradeRestartGrace: margen desde "restarting" para que el binario nuevo
	// empuje su versión. Pasado ese tiempo el reinicio no ocurrió y el estado
	// tiene que decirlo en vez de quedarse quieto (#1900).
	upgradeRestartGrace = 90 * time.Second
)

// upgradeStepEntry es un paso de la historia del upgrade (timeline de la UI).
type upgradeStepEntry struct {
	Step string
	Pct  int
	Ts   time.Time
}

// upgradeState es el último paso conocido del self-update de un agente, con
// la historia de pasos recorridos (para la timeline aunque vayan rápido).
type upgradeState struct {
	Step string
	Pct  int // 0-100, solo tiene sentido en "downloading"
	// Target es la versión que cierra el ciclo (#401): el primer push del
	// agente que la alcance marca el paso terminal "done" en vez de esperar
	// al TTL. Para agentes nativos es la versión del binario embebido; para
	// los NetGrip embebidos, su última release pública.
	Target  string
	Error   string // solo en "failed"
	Ts      time.Time
	History []upgradeStepEntry
}

// upgradeTracker mantiene en memoria el último paso por slug (no se persiste:
// es estado efímero de una operación en marcha). El server lo alimenta desde
// los comandos upgrade/upgrade-all y los reportes del agente, y lo expone en
// GET /api/agents para que la UI muestre progreso en vivo (#284). Además
// guarda los slugs con upgrade ENCOLA (agente sin stream SSE): se envían
// cuando el agente vuelve a conectar (flush on-connect).
type upgradeTracker struct {
	mu      sync.Mutex
	states  map[string]upgradeState
	pending map[string]bool
	now     func() time.Time // inyectable en tests
}

func newUpgradeTracker() *upgradeTracker {
	return &upgradeTracker{states: map[string]upgradeState{}, pending: map[string]bool{}, now: time.Now}
}

// set registra un paso del slug y lo añade a la historia (mismo paso
// consecutivo → refresca pct/ts del último entry en vez de duplicar).
func (u *upgradeTracker) set(slug, step string, pct int, errMsg string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.setLocked(slug, step, pct, errMsg)
}

func (u *upgradeTracker) setLocked(slug, step string, pct int, errMsg string) {
	st := u.states[slug]
	ts := u.now()
	if n := len(st.History); n > 0 && st.History[n-1].Step == step {
		st.History[n-1].Pct = pct
		st.History[n-1].Ts = ts
	} else {
		st.History = append(st.History, upgradeStepEntry{Step: step, Pct: pct, Ts: ts})
		if len(st.History) > upgradeHistoryCap {
			st.History = st.History[len(st.History)-upgradeHistoryCap:]
		}
	}
	st.Step, st.Pct, st.Error, st.Ts = step, pct, errMsg, ts
	u.states[slug] = st
	if step != upgradeStepQueued {
		delete(u.pending, slug)
	}
}

// queue marca un upgrade como pendiente para cuando el agente reconecte.
func (u *upgradeTracker) queue(slug string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.pending[slug] = true
	u.setLocked(slug, upgradeStepQueued, 0, "")
}

// begin registra el arranque del upgrade con la versión objetivo que cerrará
// el ciclo (#401). El campo Target sobrevive a los pasos intermedios.
func (u *upgradeTracker) begin(slug, target string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.setLocked(slug, upgradeStepRequested, 0, "")
	if st, ok := u.states[slug]; ok {
		st.Target = target
		u.states[slug] = st
	}
}

// finishIfTarget cierra el upgrade en marcha con el paso terminal "done"
// cuando la versión reportada por el agente alcanza la objetivo (#401).
// Devuelve true si cerró el ciclo. Estados terminales o sin objetivo no
// hacen nada; los pasos intermedios solo se cierran por aquí.
func (u *upgradeTracker) finishIfTarget(slug, version string) bool {
	if version == "" {
		return false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	st, ok := u.states[slug]
	if !ok || st.Target == "" {
		return false
	}
	switch st.Step {
	case upgradeStepDone, upgradeStepFailed, upgradeStepQueued:
		return false
	}
	// #447: comparación con build (-N) para no cerrar el ciclo con un push
	// que reporte el mismo x.y.z con build más viejo que el objetivo.
	if vercmp.CmpBuild(version, st.Target) < 0 {
		return false
	}
	u.setLocked(slug, upgradeStepDone, 0, "")
	return true
}

// takeQueued devuelve true (una sola vez) si el slug tenía upgrade en cola.
func (u *upgradeTracker) takeQueued(slug string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.pending[slug] {
		return false
	}
	delete(u.pending, slug)
	return true
}

// snapshot devuelve el paso del slug si no ha caducado.
func (u *upgradeTracker) snapshot(slug string) (upgradeState, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	st, ok := u.states[slug]
	if !ok {
		return upgradeState{}, false
	}
	// #1900: "restarting" era un pozo sin fondo. Si el agente no volvió a
	// empujar su versión dentro del margen, el reinicio no ocurrió: se expone
	// un paso terminal con el motivo para que la UI deje de decir que la
	// unidad está al día mientras corre el binario viejo. La conversión va
	// antes del TTL para que el fallo herede el suyo (más largo).
	if st.Step == upgradeStepRestarting && u.now().Sub(st.Ts) > upgradeRestartGrace {
		st.Step = upgradeStepRestartFail
		st.Error = "el agente no volvió a reportar tras el reinicio; sigue corriendo el binario anterior"
		st.Pct = 0
	}
	ttl := upgradeStateTTL
	switch st.Step {
	case upgradeStepQueued:
		ttl = upgradeQueuedTTL
	case upgradeStepDone:
		ttl = upgradeDoneTTL
	case upgradeStepRestartFail:
		ttl = upgradeFailedTTL
	}
	if u.now().Sub(st.Ts) > ttl {
		return upgradeState{}, false
	}
	return st, true
}

// upgradeResult es el cuerpo que el agente envía a upgrade-result tras
// intentar el auto-upgrade.
type upgradeResult struct {
	Slug  string `json:"slug"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// upgradeProgress es el cuerpo que el agente envía a upgrade-progress en cada
// paso intermedio del self-update (#284).
type upgradeProgress struct {
	Slug string `json:"slug"`
	Step string `json:"step"`
	Pct  int    `json:"pct,omitempty"`
}

// handleAgentUpgrade (admin): ordena a un agente conectado que se actualice
// descargando el binario embebido del propio servidor.
//
//	Códigos: 404 slug desconocido (sin token), 409 agente en HTTP o no conectado,
//	         202 comando enviado o encolado, 503 sin AgentHub.
func (s *server) handleAgentUpgrade(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !agentSlugRe.MatchString(slug) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if s.agentHub == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "SSE agentHub no configurado")
		return
	}
	// 404 si el slug no tiene token registrado (agente desconocido).
	if !s.agentTokenExists(slug) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	// #363: un agente NetGrip SÍ acepta el upgrade: el evento SSE dispara
	// el self-update del propio NetGrip (sus releases de GitHub). Rearm y
	// reinstall siguen rechazados (no hay proceso standalone que gestionar).
	// El agente conoce su propia arquitectura (runtime.GOARCH); no hace falta
	// pasársela. Data vacía {}. Si no está conectado por SSE, el upgrade se
	// ENCOLA y se enviará en cuanto vuelva a conectar (#284).
	status, err := s.sendOrQueueUpgrade(slug)
	if errors.Is(err, sse.ErrInsecureAgentTransport) {
		writeError(w, http.StatusConflict, "insecure_agent_transport",
			"el agente sigue en HTTP; los comandos privilegiados exigen HTTPS")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "status": status})
}

// upgradeAllEligible decide si upgrade-all puede mandar el comando a la
// unidad. El tipo de la fila routers basta para descartar un scraper sin
// agente, pero no para descartar una unidad con agente nativo: desde la
// migración a external (2.49.x) esas filas conservan su agente y el hub
// sabe quién tiene el stream abierto (#1872).
func (s *server) upgradeAllEligible(slug string) bool {
	if s.routerUpgradeable(slug) {
		return true
	}
	return s.agentHub != nil && s.agentHub.Connected(slug)
}

// upgradeViaSSH decide si un slug debe actualizarse por reinstalación SSH en
// vez del comando SSE (#2310): hace falta pool SSH, un agente nativo (no
// NetGrip), una fila de router actualizable y un host SSH conocido. El swap
// local del agente escribe DOS copias del binario en overlay y revienta
// routers con poco espacio (Archer C7 v2): el reinstall por SSH deja UNA.
func (s *server) upgradeViaSSH(slug string) bool {
	if s.pool == nil {
		return false
	}
	if s.agentKindOf(slug) == "netgrip" {
		return false
	}
	if !s.routerUpgradeable(slug) {
		return false
	}
	// Sin URL base en la config (AGENT_URL o PUBLIC_URL) el script del router
	// no sabría de dónde descargar el binario: en ese caso el comando SSE
	// sigue siendo el camino.
	if s.agentConfigURL() == "" {
		return false
	}
	return s.sshHostFor(slug) != ""
}

// sendOrQueueUpgrade envía el comando upgrade por SSE; si el agente no está
// conectado, lo encola para el flush on-connect del hub. Con SSH disponible el
// agente nativo se actualiza por reinstalación SSH en su lugar (#2310): el
// comando SSE "upgrade" queda para unidades sin SSH. Devuelve el estado.
// Registra la versión objetivo del upgrade para cerrar el ciclo en cuanto el
// agente la empuje (#401): nativos → binario embebido; netgrip → su última
// release pública; external → nunca llega aquí (upgrade-all los filtra y el
// comando individual no tiene sentido para un scraper).
func (s *server) sendOrQueueUpgrade(slug string) (string, error) {
	if s.upgradeViaSSH(slug) {
		_, _, recovered, err := s.reinstallAgentSSH(slug, "", false)
		if err == nil && !recovered {
			// El script terminó pero el agente no volvió a empujar: para el
			// operador es un fallo, no un "reinstalado" sin más.
			err = errReinstallNotRecovered
		}
		if err == nil {
			s.upgrades.begin(slug, agentbin.EmbeddedAgentVersion)
			return "reinstalled", nil
		}
		var dg reinstallDowngradeError
		if errors.As(err, &dg) {
			// El agente ya va por delante del binario embebido: nada que hacer
			// y NUNCA caer al comando SSE, que lo degradaría (#1840).
			return "up_to_date", nil
		}
		return "reinstall_failed", err
	}
	target := agentbin.EmbeddedAgentVersion
	if s.agentKindOf(slug) == "netgrip" {
		target = netgripLatest()
	}
	err := s.agentHub.SendPrivileged(slug, "upgrade", map[string]any{})
	if err == nil {
		// Paso inicial del progreso en vivo (#284): el comando salió.
		s.upgrades.begin(slug, target)
		return "sent", nil
	}
	if errors.Is(err, sse.ErrInsecureAgentTransport) {
		return "insecure_transport", err
	}
	s.upgrades.queue(slug)
	return "queued", nil
}

// FlushQueuedUpgrade envía el upgrade pendiente de un agente que acaba de
// conectar su stream SSE (#284). Lo invoca el hub on-connect; si el envío
// vuelve a fallar (carrera), re-encola para el próximo reintento.
func (s *server) FlushQueuedUpgrade(slug string) {
	if s.agentHub == nil {
		return
	}
	if !s.agentTokenExists(slug) || !s.upgrades.takeQueued(slug) {
		return
	}
	target := agentbin.EmbeddedAgentVersion
	if s.agentKindOf(slug) == "netgrip" {
		target = netgripLatest()
	}
	if err := s.agentHub.SendPrivileged(slug, "upgrade", map[string]any{}); err == nil {
		s.upgrades.begin(slug, target)
	} else {
		s.upgrades.queue(slug)
	}
}

// handleAgentBackup (admin, #1462): pide a un agente conectado un snapshot
// standalone de su config (evento SSE "config_backup"; el agente NetGrip lo
// resuelve con su propio módulo de snapshots, netgrip#553). A diferencia del
// upgrade no se encola: un backup no es imperativo, si el agente no está
// conectado se rechaza y la UI lo muestra.
//
//	Códigos: 404 slug desconocido (sin token), 409 agente no conectado,
//	         202 comando enviado, 503 sin AgentHub.
func (s *server) handleAgentBackup(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if !agentSlugRe.MatchString(slug) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if s.agentHub == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "SSE agentHub no configurado")
		return
	}
	if !s.agentTokenExists(slug) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err := s.agentHub.SendPrivileged(slug, "config_backup", map[string]any{}); err != nil {
		if errors.Is(err, sse.ErrInsecureAgentTransport) {
			writeError(w, http.StatusConflict, "insecure_agent_transport",
				"el agente sigue en HTTP; los comandos privilegiados exigen HTTPS")
			return
		}
		writeError(w, http.StatusConflict, "not_connected", "agente no conectado por SSE")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "status": "sent"})
}

// handleAgentUpgradeProgress: el agente reporta un paso intermedio del
// self-update (downloading/swapping/restarting). Auth por token de agente
// (Bearer), igual que upgrade-result (#284).
func (s *server) handleAgentUpgradeProgress(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	token := bearerToken(r)
	if !s.checkAgentToken(slug, token) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body upgradeProgress
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_body", "")
		return
	}
	switch body.Step {
	case upgradeStepDownloading, upgradeStepVerifying, upgradeStepSwapping, upgradeStepRestarting:
	default:
		writeError(w, http.StatusBadRequest, "invalid_body",
			"step debe ser downloading, verifying, swapping o restarting")
		return
	}
	pct := body.Pct
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	s.upgrades.set(slug, body.Step, pct, "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleAgentUpgradeResult: el agente reporta el resultado del auto-upgrade.
// Auth por token de agente (Bearer), igual que binary/stream/apply-result.
func (s *server) handleAgentUpgradeResult(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	token := bearerToken(r)
	if !s.checkAgentToken(slug, token) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var body upgradeResult
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_body", "")
		return
	}
	if body.OK {
		log.Printf("[netpulse] upgrade: agent %s updated successfully", slug)
		// El agente reporta el ok ANTES de reiniciarse: el paso visible pasa
		// a ser "restarting" hasta que el binario nuevo empuje su versión.
		s.upgrades.set(slug, upgradeStepRestarting, 0, "")
	} else {
		log.Printf("[netpulse] upgrade: agent %s failed: %s", slug, body.Error)
		s.upgrades.set(slug, upgradeStepFailed, 0, body.Error)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// agentTokenExists informa de si hay un token registrado para el slug
// (independientemente de si el agente ha empujado o no).
func (s *server) agentTokenExists(slug string) bool {
	if s.db == nil {
		return false
	}
	var value string
	err := s.db.QueryRow("SELECT value FROM kv WHERE key = ?", agentTokenKey(slug)).Scan(&value)
	return err == nil
}

// upgradeAllItem es el resultado por slug de POST /api/agents/upgrade-all.
type upgradeAllItem struct {
	Slug string `json:"slug"`
	// Status: "sent" | "queued" | "not_connected" | "up_to_date" |
	// "insecure_transport" | "not_openwrt" | "reinstalled" | "reinstall_failed".
	// Decía solo los tres primeros valores, cuando el handler produce los ocho
	// desde hace varias issues (#2463).
	Status   string `json:"status"`
	Version  string `json:"version,omitempty"`
	Upgraded bool   `json:"upgraded"`
}

// handleAgentsUpgradeAll (#251): envía "upgrade" a todos los agentes que
// reportan una versión distinta de la embebida (updateAvailable) y están
// conectados por SSE. Devuelve el resultado por slug para que la UI muestre
// cuáles quedaron pendientes.
func (s *server) handleAgentsUpgradeAll(w http.ResponseWriter, r *http.Request) {
	if s.agentHub == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "SSE agentHub no configurado")
		return
	}
	slugs, err := s.registeredAgentSlugs()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error")
		return
	}
	out := []upgradeAllItem{}
	sent := 0
	for _, slug := range slugs {
		item := upgradeAllItem{Slug: slug}
		if s.agents != nil {
			if _, version, kind, _, ok := s.agents.Info(slug); ok {
				item.Version = version
				switch {
				case kind == "netgrip":
					// #1436: coherente con la fila de flota (y con el
					// botón "Actualizar NetGrip", #363): "hay novedad" =
					// versión reportada < última release de NetGrip. El
					// comando SSE dispara el self-update del propio
					// NetGrip, no el del agente nativo.
					if version != "" && cmpSemver(netgripLatest(), version) > 0 {
						item.Status, err = s.sendOrQueueUpgrade(slug)
						item.Upgraded = item.Status == "sent"
						if errors.Is(err, sse.ErrInsecureAgentTransport) {
							item.Status = "insecure_transport"
						}
						if item.Status == "sent" {
							sent++
						}
					} else {
						item.Status = "up_to_date"
					}
				// El comando "upgrade" solo lo entiende un agente nativo. El tipo
				// de la fila decide para un scraper, pero una unidad con agente
				// nativo y fila external (migración 2.49.x) sí puede actualizarse:
				// ahí manda el stream SSE abierto (#1872).
				case !s.upgradeAllEligible(slug):
					item.Status = "not_openwrt"
				// #447: solo hay novedad si el agente es MÁS VIEJO que el
				// binario embebido (build incluido); un agente más nuevo no
				// está desactualizado y el botón ofrecería un downgrade.
				case !agentbin.EmbeddedMismatch() && version != "" && vercmp.CmpBuild(version, agentbin.EmbeddedAgentVersion) < 0:
					item.Status, err = s.sendOrQueueUpgrade(slug)
					item.Upgraded = item.Status == "sent" || item.Status == "reinstalled"
					if errors.Is(err, sse.ErrInsecureAgentTransport) {
						item.Status = "insecure_transport"
					}
					if item.Status == "sent" {
						sent++
					}
				default:
					item.Status = "up_to_date"
				}
			} else {
				item.Status = "not_connected"
			}
		} else {
			item.Status = "not_connected"
		}
		out = append(out, item)
	}
	queued, external, reinstalled, failed, insecure, mute, uptodate := 0, 0, 0, 0, 0, 0, 0
	for _, it := range out {
		switch it.Status {
		case "queued":
			queued++
		case "not_openwrt":
			external++
		case "reinstalled":
			reinstalled++
		case "reinstall_failed":
			failed++
		case "insecure_transport":
			// #2463: este case faltaba, así que una unidad rechazada por
			// hablar HTTP no entraba en ningún contador y el resumen salía
			// "upgrade enviado a 0 de N agentes" sin decir por qué, con el
			// log igual de mudo. Es el único desenlace que no tenía cláusula.
			insecure++
		case "not_connected":
			// #2494: los dos que #2463 dejó sin cláusula, y justo los dos que
			// producen el "0 de N" mudo. Medido con un agente en cada caso, la
			// frase era idéntica para "la flota está al día" y para "la única
			// unidad que tienes se ha quedado fuera".
			mute++
		case "up_to_date":
			uptodate++
		}
	}
	log.Printf("[netpulse] upgrade-all: %d/%d sent, %d reinstalled, %d failed, %d queued, %d external, %d insecure, %d never reported, %d up to date", sent, len(out), reinstalled, failed, queued, external, insecure, mute, uptodate)
	msg := fmt.Sprintf("upgrade enviado a %d de %d agentes", sent, len(out))
	// Flota entera al día: decirlo en vez de contar un cero. "Enviado a 0 de 3"
	// se lee como un fallo cuando no ha fallado nada (#2494).
	if len(out) > 0 && uptodate == len(out) {
		if len(out) == 1 {
			msg = "el único agente ya está al día"
		} else {
			msg = fmt.Sprintf("los %d agentes ya están al día", len(out))
		}
	}
	if reinstalled > 0 {
		msg += fmt.Sprintf(", %d reinstalados por SSH", reinstalled)
	}
	if failed > 0 {
		msg += fmt.Sprintf(", %d fallos por SSH", failed)
	}
	if queued > 0 {
		msg += fmt.Sprintf(", %d en cola hasta que conecten", queued)
	}
	if external > 0 {
		msg += fmt.Sprintf(", %d externos sin acción", external)
	}
	if insecure > 0 {
		msg += fmt.Sprintf(", %d rechazados por seguir en HTTP", insecure)
	}
	if mute > 0 {
		// Redactado para valer en singular y en plural: el caso de una sola
		// unidad es justo el del informe que destapó esto (#2311).
		msg += fmt.Sprintf(", %d sin haber reportado nunca", mute)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"agents":           out,
		"sent":             sent,
		"reinstalled":      reinstalled,
		"reinstall_failed": failed,
		"total":            len(out),
		"message":          msg,
	})
}

// registeredAgentSlugs devuelve los slugs con token registrado en kv
// (misma fuente que handleAgentsList).
func (s *server) registeredAgentSlugs() ([]string, error) {
	if s.db == nil {
		return nil, nil
	}
	rows, err := s.db.Query("SELECT key FROM kv WHERE key LIKE ? ORDER BY key", agentTokenKeyPrefix+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var key string
		if rows.Scan(&key) != nil {
			continue
		}
		out = append(out, strings.TrimPrefix(key, agentTokenKeyPrefix))
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Auto-upgrade de la flota al arrancar (#2310)
// ---------------------------------------------------------------------------

const (
	// agentAutoUpgradeVersionKey: kv con la versión embebida ya propagada al
	// arrancar. Se guarda ANTES de actuar para no reintentar en cada reinicio.
	agentAutoUpgradeVersionKey = "agents.autoupgrade.version"
	// agentAutoUpgradeBootDelay: margen desde el arranque antes de recorrer la
	// flota, para que el listener HTTP esté arriba (el reinstall descarga el
	// binario del propio servidor).
	agentAutoUpgradeBootDelay = 90 * time.Second
)

// autoUpgradeAgentsOnBoot es la entrada en goroutine: espera el margen de
// arranque y luego propaga la versión embebida a la flota, una vez por versión.
func (s *server) autoUpgradeAgentsOnBoot() {
	time.Sleep(agentAutoUpgradeBootDelay)
	s.autoUpgradeAgents()
}

// autoUpgradeAgents propaga la versión embebida a los agentes nativos MÁS
// viejos, UNA vez por versión (kv agents.autoupgrade.version). Sin versión
// real (dev, 0.1.0) o con la versión ya propagada no hace nada. Los agentes
// más nuevos no se tocan (nunca se fuerza downgrade); netgrip, no_openwrt y
// sin host SSH se saltan. En serie; el tope de tiempo por unidad es el del
// propio reinstall (script 300 s + espera de push 40 s).
func (s *server) autoUpgradeAgents() {
	if s.db == nil {
		return
	}
	if v := agentbin.EmbeddedAgentVersion; v == "" || v == "0.1.0" {
		return
	}
	// Sin URL base el camino SSH no puede descargar, pero el comando SSE
	// sigue sirviendo para las unidades conectadas. El gate por URL vive en
	// upgradeViaSSH, dentro de sendOrQueueUpgrade.
	if kvGet(s.db.DB, agentAutoUpgradeVersionKey) == agentbin.EmbeddedAgentVersion {
		return
	}
	// Sin registro de agentes no hay versiones que comparar: no se persiste
	// nada, que el siguiente arranque decida.
	if s.agents == nil {
		return
	}
	// La persistencia se hace AL FINAL y solo si no hubo fallos: el pase es
	// idempotente (solo toca versiones más viejas), así que repetirlo tras un
	// reinicio a mitad es barato, y un fallo puntual de red o SSH no deja la
	// flota congelada hasta la siguiente versión.
	slugs, err := s.registeredAgentSlugs()
	if err != nil {
		log.Printf("[netpulse] agent auto-upgrade: could not list agents: %v", err)
		return
	}
	upgraded, failed, queued, skipped, pending := 0, 0, 0, 0, 0
	for _, slug := range slugs {
		// NetGrip se actualiza por su propio panel y un scraper no entiende el
		// comando. Sin AgentHub tampoco hay camino SSE que ofrecer.
		if s.agentKindOf(slug) == "netgrip" || !s.upgradeAllEligible(slug) {
			skipped++
			continue
		}
		version := ""
		if s.agents != nil {
			if _, v, _, _, ok := s.agents.Info(slug); ok {
				version = v
			}
		}
		// Sin versión reportada o no es más viejo: no se toca (#447).
		if version == "" || vercmp.CmpBuild(version, agentbin.EmbeddedAgentVersion) >= 0 {
			continue
		}
		pending++
		// Atrasado pero sin ningún camino para tocarlo: no se aplica, y por eso
		// el pase no persistirá la versión.
		if !s.upgradeViaSSH(slug) && s.agentHub == nil {
			skipped++
			continue
		}
		// SSH cuando la unidad se alcanza y el server sabe a qué URL mandarla
		// descargar. Si no, el comando SSE de siempre: el agente se baja el
		// binario y hace su swap local (con su limitación de espacio, pero es
		// el único camino en un equipo sin SSH).
		status, err := s.sendOrQueueUpgrade(slug)
		switch {
		case status == "reinstalled" || status == "sent":
			upgraded++
		case status == "queued":
			// Encolado hasta que conecte: no cuenta como aplicado, así que no
			// se persiste la versión y el pase se reintenta.
			queued++
		case status == "up_to_date":
			skipped++
		default:
			failed++
			if err != nil {
				log.Printf("[netpulse] agent auto-upgrade: %s failed (%s): %v", slug, status, err)
			} else {
				log.Printf("[netpulse] agent auto-upgrade: %s failed (%s)", slug, status)
			}
		}
	}
	log.Printf("[netpulse] agent auto-upgrade: %d upgraded, %d failed, %d queued, %d skipped out of %d agents (version %s)",
		upgraded, failed, queued, skipped, len(slugs), agentbin.EmbeddedAgentVersion)
	if failed > 0 || queued > 0 || upgraded < pending {
		// No se persiste: algo quedó sin aplicar (fallo, en cola o un agente
		// atrasado que no se pudo tocar), y el próximo arranque lo reintenta.
		return
	}
	if _, err := s.db.Exec(
		"INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value",
		agentAutoUpgradeVersionKey, agentbin.EmbeddedAgentVersion); err != nil {
		log.Printf("[netpulse] agent auto-upgrade: could not persist version: %v", err)
	}
}
