// data.go — rutas de datos (paridad routes/data.js). Paginación zod-coerce,
// filtros literales y envelopes exactos.
package httpapi

import (
	"database/sql"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/adapters"
	"github.com/gnacho/netpulse/server-go/internal/alerts"
	"github.com/gnacho/netpulse/server-go/internal/auth"
	"github.com/gnacho/netpulse/server-go/internal/clientbw"
	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/deviceevents"
	"github.com/gnacho/netpulse/server-go/internal/portseries"
	"github.com/gnacho/netpulse/server-go/internal/rintegration"
	"github.com/gnacho/netpulse/server-go/internal/roamcfg"
	"github.com/gnacho/netpulse/server-go/internal/roamevents"
	"github.com/gnacho/netpulse/server-go/internal/speedtest"
	"github.com/gnacho/netpulse/server-go/internal/wgseries"
)

var bands = []string{"5 GHz", "2.4 GHz", "cable"}
var severities = []string{"warn", "critical", "info", "ok"}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// coercePage replica z.coerce.number().int().min(min).max(max): el valor debe
// ser numérico y entero ("" → 0, "abc" → NaN → inválido).
func coerceInt(raw string, def, min, max int64, hasDefault bool) (int64, bool) {
	if raw == "" && hasDefault {
		// zod: undefined → default; "" → Number("")=0 → inválido si min>0.
		// La query de Go no distingue "?page=" de ausencia; r.URL.Query()
		// devuelve [""] en ambos casos, tratado aquí por el llamador.
		return def, true
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(f) || f != math.Trunc(f) {
		return 0, false
	}
	n := int64(f)
	if n < min || n > max {
		return 0, false
	}
	return n, true
}

// parsePagination lee page/pageSize con semántica zod-coerce. hasParam
// distingue ausencia (default) de "?page=" (→ 0 → inválido).
func parsePagination(r *http.Request, defaultPageSize int64) (page, pageSize int64, ok bool) {
	q := r.URL.Query()
	page, pageSize = 1, defaultPageSize
	if _, present := q["page"]; present {
		raw := q.Get("page")
		if raw == "" {
			return 0, 0, false // Number("") = 0 < min
		}
		n, valid := coerceInt(raw, 1, 1, math.MaxInt64, false)
		if !valid {
			return 0, 0, false
		}
		page = n
	}
	if _, present := q["pageSize"]; present {
		raw := q.Get("pageSize")
		if raw == "" {
			return 0, 0, false
		}
		n, valid := coerceInt(raw, defaultPageSize, 1, 1000, false)
		if !valid {
			return 0, 0, false
		}
		pageSize = n
	}
	return page, pageSize, true
}

// paginate: slice (page-1)*pageSize; items nunca null ([] si vacío).
func paginate[T any](items []T, page, pageSize int64) map[string]any {
	total := len(items)
	start := (page - 1) * pageSize
	var out []T
	if start >= 0 && start < int64(total) {
		end := start + pageSize
		if end > int64(total) {
			end = int64(total)
		}
		out = items[start:end]
	}
	if out == nil {
		out = []T{}
	}
	return map[string]any{"items": out, "total": total, "page": page, "pageSize": pageSize}
}

// handleOverview: último overview del poller o GetOverview en caliente.
// El read-state de alertas se aplica SIEMPRE al servir (server truth,
// SPEC-ALERTAS §4): el caché del poller puede llevar hasta 5 s de retraso
// y el badge debe reflejar read/read-all al instante.
func (s *server) handleOverview(w http.ResponseWriter, r *http.Request) {
	var ov *adapters.Overview
	if s.lastOv != nil {
		ov = s.lastOv()
	}
	if ov == nil {
		fresh, err := s.adapter.GetOverview(r.Context())
		if err != nil || fresh == nil {
			writeError(w, http.StatusInternalServerError, "internal_error")
			return
		}
		ov = fresh
	}
	out := *ov
	engine := s.adapter.AlertsEngine()
	out.Alerts = engine.List()
	out.UnreadAlerts = engine.UnreadCount()
	out.ServerUptimeSec = int64(time.Since(s.started).Seconds())
	EnrichOverview(s.db.DB, s.speedtest, &out, s.pusherStatusReasons())
	if s.db != nil {
		EnrichWireGuardWindow(&out, s.db.WGSeries)
	}
	writeJSON(w, http.StatusOK, &out)
}

// EnrichWireGuardWindow rellena Transfer30d del túnel del overview (#2019)
// con las muestras que persiste el poller. Se deja fuera de EnrichOverview a
// propósito: necesita el store y en demo o en los tests sin base de datos no
// hay serie, así que con store nil no hace nada.
func EnrichWireGuardWindow(out *adapters.Overview, store *wgseries.Store) {
	if out == nil {
		return
	}
	EnrichWireGuardStats(&out.Wireguard, store)
}

// EnrichWireGuardStats estampa la ventana de 30 días en un WireGuardStats
// concreto (el overview y el detalle del gateway son sondeos distintos).
func EnrichWireGuardStats(wg *adapters.WireGuardStats, store *wgseries.Store) {
	if wg == nil || store == nil || wg.RouterID == "" || wg.Transfer30d != nil {
		return
	}
	now := time.Now()
	tot, err := store.Window(wg.RouterID, now, wgseries.DefaultWindowDays)
	if err != nil || tot.First.IsZero() {
		return
	}
	days := int(now.Sub(tot.First).Hours()/24) + 1
	if days > wgseries.DefaultWindowDays {
		days = wgseries.DefaultWindowDays
	}
	if days < 1 {
		days = 1
	}
	wg.Transfer30d = &adapters.WGWindow{
		Rx:    adapters.FormatBytes(tot.Rx),
		Tx:    adapters.FormatBytes(tot.Tx),
		Peers: tot.Peers,
		Days:  days,
		Since: tot.First.Format("2 Jan"),
	}
}

// pusherStatusReasons (#1703): motivo de caída por slug de integración, para
// que la tarjeta de la unidad muestre POR QUÉ está offline. nil sin base de
// datos o sin supervisor de pushers (demo).
func (s *server) pusherStatusReasons() map[string]string {
	if s.db == nil || s.integrations == nil {
		return nil
	}
	return rintegration.StatusReasons(s.db.DB, s.integrations)
}

// EnrichOverview inyecta los campos que viven en el kv del server (menú de
// orquestación #121, velocidad contratada #151 y última medición del
// speedtest #511). La usan handleOverview Y el poller antes de emitir el
// snapshot SSE: sin la segunda, el evento pisaría la copia enriquecida del
// HTTP y los campos desaparecerían de la UI al primer snapshot (bug
// preexistente de #151 que el speedtest hizo evidente).
// pusherReasons (#1703) es el mapa slug->motivo de las integraciones que no
// están empujando; solo se aplica a unidades caídas.
func EnrichOverview(handle *sql.DB, sched *speedtest.Scheduler, out *adapters.Overview, pusherReasons map[string]string) {
	// Menú de orquestación: opt-in por admin (#121). Se expone aquí (no en
	// el adapter) porque el kv vive en el server, no en el poller.
	out.Orchestration = kvGetBool(handle, orchestrationKey)
	// Velocidad WAN contratada (#151): declarada por el admin en Ajustes y
	// persistida en kv.
	if v, ok := kvGetFloat(handle, wanSpeedDownKey); ok {
		out.WAN.ContractDownMbps = &v
	}
	if v, ok := kvGetFloat(handle, wanSpeedUpKey); ok {
		out.WAN.ContractUpMbps = &v
	}
	// #849: la topología pinta el plan en el enlace WAN ("Fibra <plan>"), pero
	// en live el poller lo deja en "—" (solo el dataset demo lo rellena). Si
	// hay velocidad contratada configurada, es la mejor fuente del plan.
	if (out.WAN.Plan == "" || out.WAN.Plan == "—") &&
		out.WAN.ContractDownMbps != nil && out.WAN.ContractUpMbps != nil {
		out.WAN.Plan = fmtContractPlan(*out.WAN.ContractDownMbps, *out.WAN.ContractUpMbps)
	}
	// #2371: nombre del ISP y tipo de conexión declarados por el admin en
	// Ajustes. Solo se aplican si están configurados (vacío = sin dato, la UI
	// degrada a lo que ya tenía).
	if v := kvGet(handle, wanIspKey); v != "" {
		out.WAN.Isp = v
	}
	if v := kvGet(handle, wanConnectionTypeKey); v != "" {
		out.WAN.ConnectionType = v
	}
	// Última medición real del speedtest (#511): el scheduler escribe la
	// serie; aquí solo se expone la última para la tarjeta WAN. nil (demo o
	// sin ningún test) → campos ausentes y la UI muestra su estado vacío.
	if sched != nil {
		if last, err := sched.Store().Latest(); err == nil && last != nil {
			down, up := last.DownMbps, last.UpMbps
			ts := last.TS.UnixMilli()
			out.WAN.SpeedtestDownMbps = &down
			out.WAN.SpeedtestUpMbps = &up
			out.WAN.SpeedtestTs = &ts
			out.WAN.SpeedtestServer = last.ServerName
		}
	}
	// #1703: motivo de caída de las unidades empujadas por integraciones
	// (RouterOS y resto de vendors). Solo con la unidad caída: una unidad
	// online no tiene nada que explicar, y "unreachable" por SSH lleva sus
	// propios avisos (accessMissing/hostKeyChanged).
	if len(pusherReasons) > 0 {
		// handleOverview pasa una copia superficial del snapshot del poller:
		// Routers comparte su array con lastOverview, que otros handlers leen
		// a la vez. Se escribe sobre una copia propia.
		out.Routers = slices.Clone(out.Routers)
		for i := range out.Routers {
			r := &out.Routers[i]
			if r.Status != "offline" && r.Status != "unreachable" {
				continue
			}
			if code, ok := pusherReasons[r.ID]; ok {
				r.StatusReason = code
			}
		}
	}
}

// fmtContractPlan formatea el par contratado para el campo plan del overview:
// enteros sin decimales ("600/100 Mbps"), decimales con un decimal.
func fmtContractPlan(down, up float64) string {
	trim := func(v float64) string {
		if v == float64(int64(v)) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', 1, 64)
	}
	return trim(down) + "/" + trim(up) + " Mbps"
}

// handleRouters: {routers: [Router…]}.
func (s *server) handleRouters(w http.ResponseWriter, r *http.Request) {
	routers := s.adapter.GetRouters(r.Context())
	// #2266: un enlace acotado solo ve su unidad, las unidades de su sitio o
	// ninguna (un enlace de dispositivo no enseña la flota).
	if kind, id := auth.ShareScopeFromContext(r.Context()); kind == "unit" || kind == "site" || kind == "device" {
		only := make([]adapters.Router, 0, 1)
		for _, rt := range routers {
			switch kind {
			case "unit":
				if rt.ID == id {
					only = append(only, rt)
				}
			case "site":
				if strings.TrimSpace(rt.Site) == id {
					only = append(only, rt)
				}
			}
		}
		routers = only
	}
	if routers == nil {
		routers = []adapters.Router{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"routers": routers})
}

// handleRouterDetail: RouterDetail o 404 {error:'not_found'}.
func (s *server) handleRouterDetail(w http.ResponseWriter, r *http.Request) {
	detail, err := s.adapter.GetRouterDetail(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if detail == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if s.db != nil {
		EnrichWireGuardStats(detail.Wireguard, s.db.WGSeries)
	}
	writeJSON(w, http.StatusOK, detail)
}

// handleDevices: filtros q/routerId/band/type/status + paginación.
func (s *server) handleDevices(w http.ResponseWriter, r *http.Request) {
	page, pageSize, ok := parsePagination(r, 50)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_query", "page/pageSize inválidos")
		return
	}
	q := r.URL.Query()
	query := strings.ToLower(strings.TrimSpace(q.Get("q")))
	if len([]rune(query)) > 100 {
		query = string([]rune(query)[:100])
	}
	routerID := q.Get("routerId")
	// #2266: alcance del enlace compartido. unit: solo su unidad (pedir otra
	// es 403); site: solo las unidades de ese sitio (pedir otra unidad, 403);
	// device: solo ese dispositivo, pase lo que pase en los filtros.
	scopeKind, scopeID := auth.ShareScopeFromContext(r.Context())
	var shareMAC macaddr.MAC
	var shareSiteRouters map[string]bool
	switch scopeKind {
	case "unit":
		if routerID != "" && routerID != scopeID {
			writeError(w, http.StatusForbidden, "forbidden_share_scope")
			return
		}
		routerID = scopeID
	case "site":
		shareSiteRouters = map[string]bool{}
		for _, rt := range s.adapter.GetRouters(r.Context()) {
			if strings.TrimSpace(rt.Site) == scopeID {
				shareSiteRouters[rt.ID] = true
			}
		}
		if routerID != "" && !shareSiteRouters[routerID] {
			writeError(w, http.StatusForbidden, "forbidden_share_scope")
			return
		}
	case "device":
		m, err := macaddr.Parse(scopeID)
		if err != nil {
			writeError(w, http.StatusForbidden, "forbidden_share_scope")
			return
		}
		shareMAC = m
	}
	band := q.Get("band")
	typ := q.Get("type")
	status := q.Get("status")
	// #2183: los vecinos del segmento WAN (ISP, CPE de otros abonados) no
	// son clientes de esta red y no se listan en el inventario. El snapshot
	// los conserva para dibujar el peer WAN de la topología; con
	// includeWan=1 se pueden pedir explícitamente.
	includeWan := q.Get("includeWan") == "1"

	if band != "" && !contains(bands, band) {
		writeError(w, http.StatusBadRequest, "invalid_query", "band debe ser una de: "+strings.Join(bands, ", "))
		return
	}
	if status != "" && status != "online" && status != "offline" {
		writeError(w, http.StatusBadRequest, "invalid_query", "status debe ser online|offline")
		return
	}

	items := s.adapter.GetDevices(r.Context())
	// visibleByShare aplica el alcance del enlace: device solo ve su MAC y
	// site solo los dispositivos de las unidades de ese sitio.
	visibleByShare := func(d adapters.Device) bool {
		if shareMAC.IsValid() && d.MAC != shareMAC {
			return false
		}
		if shareSiteRouters != nil && !shareSiteRouters[d.RouterID] {
			return false
		}
		return true
	}
	typeCounts := map[string]int{}
	for _, d := range items {
		if d.WanSide && !includeWan {
			continue
		}
		if !visibleByShare(d) {
			continue
		}
		typeCounts[d.Type]++
	}
	filtered := make([]adapters.Device, 0, len(items))
	for _, d := range items {
		if d.WanSide && !includeWan {
			continue // #2183: fuera del inventario de la LAN
		}
		if !visibleByShare(d) {
			continue
		}
		if routerID != "" && d.RouterID != routerID {
			continue
		}
		if band != "" && d.Band != band {
			continue
		}
		if typ != "" && d.Type != typ && d.Group != typ {
			continue
		}
		if status == "online" && !d.Online {
			continue
		}
		if status == "offline" && d.Online {
			continue
		}
		if query != "" && !deviceMatches(d, query) {
			continue
		}
		filtered = append(filtered, d)
	}
	out := paginate(filtered, page, pageSize)
	out["typeCounts"] = typeCounts
	// #1151: candidatos a "mismo dispositivo con varias MACs" (hostname+IP
	// compartidos, nunca simultáneos). Solo sugerencia: el enlazado es manual.
	if suggestions := adapters.LinkSuggestions(items, loadDeviceLinks(s.db)); len(suggestions) > 0 {
		out["linkSuggestions"] = suggestions
	}
	writeJSON(w, http.StatusOK, out)
}

// loadDeviceLinks: mapa alias → canónico desde la tabla device_links (una
// query; vacío si no hay BD o no hay enlaces).
func loadDeviceLinks(d *db.DB) map[macaddr.MAC]macaddr.MAC {
	out := map[macaddr.MAC]macaddr.MAC{}
	if d == nil {
		return out
	}
	rows, err := d.Query(`SELECT mac, canonical FROM device_links`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var alias, canonical macaddr.MAC
		if err := rows.Scan(&alias, &canonical); err != nil || !alias.IsValid() || !canonical.IsValid() {
			continue
		}
		out[alias] = canonical
	}
	return out
}

// deviceMatches: substring (minúsculas) sobre name|hostname|ip|mac|manufacturer.
func deviceMatches(d adapters.Device, query string) bool {
	for _, v := range []string{d.Name, d.Hostname, d.IP, d.MAC.String(), d.Manufacturer} {
		if v != "" && strings.Contains(strings.ToLower(v), query) {
			return true
		}
	}
	return false
}

// handleAlerts: severity + category + unread=1 + paginación (default
// pageSize=20). El read-state lo aplica el motor (SPEC-ALERTAS §3-4).
func (s *server) handleAlerts(w http.ResponseWriter, r *http.Request) {
	page, pageSize, ok := parsePagination(r, 20)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_query", "page/pageSize inválidos")
		return
	}
	severity := r.URL.Query().Get("severity")
	if severity != "" && !contains(severities, severity) {
		writeError(w, http.StatusBadRequest, "invalid_query", "severity debe ser una de: "+strings.Join(severities, ", "))
		return
	}
	category := r.URL.Query().Get("category")
	if category != "" && !alerts.IsCategory(category) {
		writeError(w, http.StatusBadRequest, "invalid_query", "category debe ser una de: "+strings.Join(alerts.Categories, ", "))
		return
	}
	unreadOnly := r.URL.Query().Get("unread") == "1"
	items := s.adapter.GetAlerts(r.Context())
	filtered := make([]adapters.AlertEvent, 0, len(items))
	for _, a := range items {
		if severity != "" && a.Severity != severity {
			continue
		}
		if category != "" && a.Category != category {
			continue
		}
		if unreadOnly && a.Read {
			continue
		}
		filtered = append(filtered, a)
	}
	writeJSON(w, http.StatusOK, paginate(filtered, page, pageSize))
}

// handleAlertsConfig (GET): las 6 categorías con su nivel efectivo.
func (s *server) handleAlertsConfigGet(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.adapter.AlertsEngine().Config())
}

// handleAlertsConfigPut (PUT): parche parcial {"signal":"all"}; valida
// categorías y niveles (400 en inválido, SPEC-ALERTAS §4).
func (s *server) handleAlertsConfigPut(w http.ResponseWriter, r *http.Request) {
	var patch map[string]string
	if st := readJSONBody(w, r, &patch); st != 0 {
		writeBodyError(w, st, "invalid_body", "body JSON inválido")
		return
	}
	if patch == nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "body JSON inválido")
		return
	}
	if err := s.adapter.AlertsEngine().SetConfig(patch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_config", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.adapter.AlertsEngine().Config())
}

// handleAlertsRead (POST): body {"ids":["a","b"]} → marca leídas.
func (s *server) handleAlertsRead(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_body", "body JSON inválido")
		return
	}
	s.adapter.AlertsEngine().MarkRead(body.IDs...)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleAlertsReadAll (POST): marca todas como leídas.
func (s *server) handleAlertsReadAll(w http.ResponseWriter, _ *http.Request) {
	s.adapter.AlertsEngine().MarkAllRead()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleAlertsClear (POST): acción destructiva "Vaciar registro" (#1034) -
// limpia (dismiss) todas las alertas actualmente visibles. Las borra de
// alert_log y guarda sus IDs en el conjunto dismissed (kv): el feed queda
// vacío y no se repuebla tras un reload. Una alerta viva (volátil, p.ej.
// agent-down con el agente aún caído) puede volver al re-evaluarse su
// condición; el histórico NO vuelve. Para SOLO marcar leídas sin borrar,
// POST /api/alerts/read-all.
func (s *server) handleAlertsClear(w http.ResponseWriter, _ *http.Request) {
	s.adapter.AlertsEngine().DismissAll()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleAlertsDismiss (POST): body {"ids":["a","b"]} → limpia alertas del
// feed (issue #833). Las elimina del log y no reaparecen tras un reinicio;
// si la condición se re-dispara, la alerta vuelve con el mismo ID.
func (s *server) handleAlertsDismiss(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_body", "body JSON inválido")
		return
	}
	if len(body.IDs) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_input", "ids is required")
		return
	}
	s.adapter.AlertsEngine().Dismiss(body.IDs...)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleAlertsSilence (POST): body {"id":"...","duration":"1h|2h|8h|24h|7d|forever"}
// o {"id":"...","until":<unix segundos>} → pospone las alertas con la misma
// dedup key (category|title|routerId). Uno de los dos campos es obligatorio
// (#2223): sin ellos no se pospone nada, forever se pide por nombre. Desde
// #2185 la alerta no se oculta: queda marcada como pospuesta en el feed.
func (s *server) handleAlertsSilence(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID       string `json:"id"`
		Duration string `json:"duration"` // "1h", "2h", "8h", "24h", "7d", "forever"
		Until    int64  `json:"until"`    // unix segundos; gana sobre duration
	}
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_body", "body JSON inválido")
		return
	}
	if body.ID == "" {
		writeError(w, http.StatusBadRequest, "invalid_input", "id is required")
		return
	}
	// #2223: sin duración ni fecha el switch caía en forever, así que un
	// cliente que olvidaba el campo posponía la alerta para siempre en
	// silencio. Uno de los dos es obligatorio; forever se pide por nombre.
	if body.Duration == "" && body.Until <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_input", `duration or until is required ("forever" silences without expiry)`)
		return
	}
	var dur time.Duration
	switch body.Duration {
	case "":
		// hasta: lo fija until más abajo
	case "1h":
		dur = time.Hour
	case "2h":
		dur = 2 * time.Hour
	case "8h":
		dur = 8 * time.Hour
	case "24h":
		dur = 24 * time.Hour
	case "7d":
		dur = 7 * 24 * time.Hour
	case "forever":
		dur = 0
	default:
		writeError(w, http.StatusBadRequest, "invalid_input", "duration must be 1h, 2h, 8h, 24h, 7d or forever")
		return
	}
	if body.Until > 0 {
		dur = time.Until(time.Unix(body.Until, 0))
		if dur <= 0 {
			writeError(w, http.StatusBadRequest, "invalid_input", "until must be in the future")
			return
		}
		if dur > 31*24*time.Hour {
			writeError(w, http.StatusBadRequest, "invalid_input", "until is too far away")
			return
		}
	}
	key := s.adapter.AlertsEngine().Silence(body.ID, dur)
	if key == "" {
		writeError(w, http.StatusNotFound, "not_found", "alert not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "key": key})
}

// handleAlertsUnsilence (POST): body {"key":"cat|title|routerId"} o {"id":"..."}
// → quita la posposicion.
func (s *server) handleAlertsUnsilence(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key string `json:"key"`
		ID  string `json:"id"`
	}
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_body", "body JSON inválido")
		return
	}
	if body.Key == "" && body.ID != "" {
		body.Key = s.adapter.AlertsEngine().SnoozeKey(body.ID)
	}
	if body.Key == "" {
		writeError(w, http.StatusBadRequest, "invalid_input", "key is required")
		return
	}
	s.adapter.AlertsEngine().Unsilence(body.Key)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleAlertsSilenced (GET): devuelve las dedup keys silenciadas activas.
func (s *server) handleAlertsSilenced(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.adapter.AlertsEngine().Silenced())
}

// handleAlertsImpostorApprove (POST): body {"bssid":"AA:BB:..."} → aprueba el
// BSSID como propio (#1400): la regla wifi-ssid-impostor lo ignora y la
// alerta activa (si la hay) se resuelve. Persistido en kv.
func (s *server) handleAlertsImpostorApprove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Bssid string `json:"bssid"`
	}
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_body", "body JSON inválido")
		return
	}
	ap, ok := s.adapter.(interface{ ApproveImpostorBssid(macaddr.MAC) error })
	if !ok {
		writeError(w, http.StatusNotImplemented, "not_supported", "adapter does not support impostor approval")
		return
	}
	bssid, err := macaddr.Parse(body.Bssid)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_input", "invalid bssid")
		return
	}
	if err := ap.ApproveImpostorBssid(bssid); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_input", "invalid bssid")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleAlertsImpostorRevoke (POST): body {"bssid":"..."} → quita el BSSID de
// la lista de aprobados (#1400); si sigue visible, la regla re-alerta.
func (s *server) handleAlertsImpostorRevoke(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Bssid string `json:"bssid"`
	}
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_body", "body JSON inválido")
		return
	}
	ap, ok := s.adapter.(interface{ RevokeImpostorBssid(macaddr.MAC) })
	if !ok {
		writeError(w, http.StatusNotImplemented, "not_supported", "adapter does not support impostor approval")
		return
	}
	if bssid, err := macaddr.Parse(body.Bssid); err == nil {
		ap.RevokeImpostorBssid(bssid)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleAlertsImpostorApproved (GET): lista de BSSIDs aprobados (#1400).
func (s *server) handleAlertsImpostorApproved(w http.ResponseWriter, _ *http.Request) {
	ap, ok := s.adapter.(interface{ ImpostorApproved() []macaddr.MAC })
	if !ok {
		writeJSON(w, http.StatusOK, []macaddr.MAC{})
		return
	}
	writeJSON(w, http.StatusOK, ap.ImpostorApproved())
}

// handleAlertsImpostorRuleGet (GET): interruptor global de la regla de
// impostores (#1400) → {"enabled": bool}. Default true.
func (s *server) handleAlertsImpostorRuleGet(w http.ResponseWriter, _ *http.Request) {
	ap, ok := s.adapter.(interface{ ImpostorRuleEnabled() bool })
	if !ok {
		writeJSON(w, http.StatusOK, map[string]bool{"enabled": true})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": ap.ImpostorRuleEnabled()})
}

// handleAlertsImpostorRuleSet (POST): body {"enabled": bool} → activa o
// desactiva la regla entera (#1400). Al desactivar, las alertas de impostor
// activas se resuelven.
func (s *server) handleAlertsImpostorRuleSet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_body", "body JSON inválido")
		return
	}
	if body.Enabled == nil {
		writeError(w, http.StatusBadRequest, "invalid_input", "enabled is required")
		return
	}
	ap, ok := s.adapter.(interface{ SetImpostorRuleEnabled(bool) })
	if !ok {
		writeError(w, http.StatusNotImplemented, "not_supported", "adapter does not support impostor rule toggle")
		return
	}
	ap.SetImpostorRuleEnabled(*body.Enabled)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": *body.Enabled})
}

// handleTopology: {routers, devices} sin paginar.
func (s *server) handleTopology(w http.ResponseWriter, r *http.Request) {
	routers := s.adapter.GetRouters(r.Context())
	if routers == nil {
		routers = []adapters.Router{}
	}
	devices := s.adapter.GetDevices(r.Context())
	if devices == nil {
		devices = []adapters.Device{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"routers": routers, "devices": devices})
}

// handleUsteer: 503 {error:'unavailable'} si ningún router tiene usteer.
func (s *server) handleUsteer(w http.ResponseWriter, r *http.Request) {
	usteer, err := s.adapter.GetUsteer(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if usteer == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	writeJSON(w, http.StatusOK, usteer)
}

// handleUsteerKick: POST /api/usteer/{mac}/kick - expulsa un cliente de su AP
// usteer actual para forzar la reconexión a otro AP.
func (s *server) handleUsteerKick(w http.ResponseWriter, r *http.Request) {
	mac, err := macaddr.Parse(r.PathValue("mac"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_mac", "invalid MAC")
		return
	}
	if err := s.adapter.KickUsteerClient(r.Context(), mac); err != nil {
		if strings.Contains(err.Error(), "client not found") {
			writeError(w, http.StatusNotFound, "not_found", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleDot11r: 503 {error:'unavailable'} si ningún router tiene 802.11r.
func (s *server) handleDot11r(w http.ResponseWriter, r *http.Request) {
	dot11r, err := s.adapter.GetDot11r(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if dot11r == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	writeJSON(w, http.StatusOK, dot11r)
}

// handleSurvey: 200 con la lista de unidades y el motivo de las que no
// aportan (#1742). Antes era 503 cuando nadie respondía y la UI no podía
// explicar por qué.
func (s *server) handleSurvey(w http.ResponseWriter, r *http.Request) {
	survey, err := s.adapter.GetSurvey(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if survey == nil {
		writeJSON(w, http.StatusOK, &adapters.SurveyOverview{Routers: []adapters.SurveyRouter{}})
		return
	}
	writeJSON(w, http.StatusOK, survey)
}

// handleRoamEvents: lista paginada de eventos hostapd/DAWN desde SQLite.
// Query params: limit (default 100, máx 1000), since (epoch ms), router, type, mac.
func (s *server) handleRoamEvents(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	var since int64
	if v := r.URL.Query().Get("since"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			since = n
		}
	}
	routerID := r.URL.Query().Get("router")
	eventType := r.URL.Query().Get("type")
	// El filtro mac admite lista separada por comas (#1127): cada elemento se
	// valida y normaliza al tipo canónico antes de consultar roam_events.
	var macs []macaddr.MAC
	for _, part := range strings.Split(r.URL.Query().Get("mac"), ",") {
		if strings.TrimSpace(part) == "" {
			continue
		}
		m, err := macaddr.Parse(part)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_mac")
			return
		}
		macs = append(macs, m)
	}
	events, err := roamevents.ListEvents(s.db.DB, limit, since, routerID, eventType, macs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if events == nil {
		events = []roamevents.Event{}
	}
	// #907: la cabecera de la tabla muestra la retención y la cadencia
	// efectivas (retención: ajuste presence existente; cadencia:
	// /api/settings/roaming) en vez de texto hardcodeado.
	writeJSON(w, http.StatusOK, map[string]any{
		"events":             events,
		"retentionDays":      PresenceRetentionDays(s.db.DB),
		"collectIntervalSec": roamcfg.CollectIntervalSec(s.db.DB),
	})
}

// handleDeviceEvents: eventos offline/online de dispositivos detectados por
// el poller (issue #184), espejo de /api/roam-events.
// Query params: limit (default 100, máx 1000), since (epoch ms), router, mac,
// state ('offline' | 'online').
func (s *server) handleDeviceEvents(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	var since int64
	if v := r.URL.Query().Get("since"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			since = n
		}
	}
	routerID := r.URL.Query().Get("router")
	var mac macaddr.MAC
	if raw := r.URL.Query().Get("mac"); raw != "" {
		// La tabla guarda MAC canónicas: ?mac=aa-bb-... debe encontrarlas.
		parsed, err := macaddr.Parse(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_mac")
			return
		}
		mac = parsed
	}
	state := r.URL.Query().Get("state")
	events, err := deviceevents.ListEvents(s.db.DB, limit, since, routerID, mac, state)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if events == nil {
		events = []deviceevents.Event{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

// handleAdguardClients: 404 not_configured · 502 adguard_error.
func (s *server) handleAdguardClients(w http.ResponseWriter, r *http.Request) {
	clients, err := s.adapter.GetAdguardClients(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "adguard_error", err.Error())
		return
	}
	if clients == nil {
		writeError(w, http.StatusNotFound, "not_configured")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"clients": clients})
}

// handlePortSeries: GET /api/routers/{id}/ports/{portId}/series
// Query params: from (unix seconds), to (unix seconds), resolution (raw|5m|daily).
func (s *server) handlePortSeries(w http.ResponseWriter, r *http.Request) {
	if s.db == nil || s.db.PortSeries == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	routerID := r.PathValue("id")
	portID := r.PathValue("portId")
	q := r.URL.Query()
	now := time.Now()
	to := now
	from := now.Add(-24 * time.Hour)
	if v := q.Get("from"); v != "" {
		if ts, err := strconv.ParseInt(v, 10, 64); err == nil {
			from = time.Unix(ts, 0)
		}
	}
	if v := q.Get("to"); v != "" {
		if ts, err := strconv.ParseInt(v, 10, 64); err == nil {
			to = time.Unix(ts, 0)
		}
	}
	resolution := q.Get("resolution")
	if resolution == "" {
		resolution = portseries.Resolution(from, to)
	}
	if resolution != "raw" && resolution != "5m" && resolution != "daily" {
		writeError(w, http.StatusBadRequest, "invalid_resolution")
		return
	}
	points, err := s.db.PortSeries.GetSeries(routerID, portID, from, to, resolution)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "query_error", err.Error())
		return
	}
	if points == nil {
		points = []portseries.PortPoint{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"points":     points,
		"resolution": resolution,
		"routerId":   routerID,
		"portId":     portID,
	})
}

// handleDeviceTraffic: GET /api/devices/{mac}/traffic
// Serie de tráfico por cliente (issue #551) agregando a través de TODOS los
// routers (roaming). Query params: from (unix s), to (unix s), resolution
// (raw|5m|daily). La UI del detalle lo llama bajo demanda (patrón portseries).
func (s *server) handleDeviceTraffic(w http.ResponseWriter, r *http.Request) {
	if s.db == nil || s.db.ClientBW == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	mac, err := macaddr.Parse(r.PathValue("mac"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_mac")
		return
	}
	q := r.URL.Query()
	now := time.Now()
	to := now
	from := now.Add(-24 * time.Hour)
	if v := q.Get("from"); v != "" {
		if ts, err := strconv.ParseInt(v, 10, 64); err == nil {
			from = time.Unix(ts, 0)
		}
	}
	if v := q.Get("to"); v != "" {
		if ts, err := strconv.ParseInt(v, 10, 64); err == nil {
			to = time.Unix(ts, 0)
		}
	}
	resolution := q.Get("resolution")
	if resolution == "" {
		resolution = clientbwResolution(from, to)
	}
	if resolution != "raw" && resolution != "5m" && resolution != "daily" {
		writeError(w, http.StatusBadRequest, "invalid_resolution")
		return
	}
	points, err := s.db.ClientBW.GetMACSeries(mac, from, to, resolution)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "query_error", err.Error())
		return
	}
	if points == nil {
		points = []clientbw.Point{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"points":     points,
		"resolution": resolution,
		"mac":        mac,
	})
}

// clientbwResolution elige el tier según el rango (misma escala que portseries).
func clientbwResolution(from, to time.Time) string {
	dur := to.Sub(from)
	if dur <= 24*time.Hour {
		return "raw"
	}
	if dur <= 30*24*time.Hour {
		return "5m"
	}
	return "daily"
}
