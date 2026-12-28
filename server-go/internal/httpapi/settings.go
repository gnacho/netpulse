// settings.go — ajustes globales persistidos en kv (issue #121).
//
// Por ahora el flag de orquestación y la velocidad WAN contratada (issue
// #151): el menú de orquestación (escritura en routers) está oculto por
// defecto y se muestra solo si el admin lo activa.
package httpapi

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/adapters"
	"github.com/gnacho/netpulse/server-go/internal/apprise"
	"github.com/gnacho/netpulse/server-go/internal/auth"
	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/mqttpub"
)

// orchestrationKey es la clave kv que activa el menú de orquestación (#121).
const orchestrationKey = "settings.orchestration_enabled"

// integrationKeys: claves kv de los toggles de integraciones server-side
// (#968). Ausente = activo (compat: instalaciones previas no tenían el flag).
// MQTT no tiene clave propia aquí: reutiliza mqtt.enabled (#838).
const (
	integrationNtfyKey     = "settings.integrations.ntfy"
	integrationTelegramKey = "settings.integrations.telegram"
	integrationProxmoxKey  = "settings.integrations.proxmox"
	// integrationMCPKey: toggle del endpoint /mcp (#1114). El endpoint solo
	// EXISTE si el env NETPULSE_MCP_ENABLED=1 (opt-in duro del despliegue);
	// esta clave (default activa) permite apagarlo desde Ajustes sin reinicio.
	integrationMCPKey = "settings.integrations.mcp"
	// integrationExternalAgentsKey: toggle de la fila Agentes externos
	// (#1782). Ausente = activo, como el resto de toggles del grupo.
	integrationExternalAgentsKey = "settings.integrations.external_agents"
)

// adguardServiceKey: si el usuario monitoriza AdGuard (#813). Ausente = SÍ
// (compat: instalaciones previas no tenían este flag). Ajustes > Servicios.
const adguardServiceKey = "settings.services.adguard"

// Claves kv de la velocidad WAN contratada (#151).
const (
	wanSpeedDownKey = "settings.wan.speed_down"
	wanSpeedUpKey   = "settings.wan.speed_up"
)

// Claves kv de la conexión WAN declarada (#2371): nombre del ISP y tipo de
// conexión, ambos configurables en Ajustes y sin auto-detección.
const (
	wanIspKey            = "settings.wan.isp"
	wanConnectionTypeKey = "settings.wan.connection_type"
)

// wanConnectionTypes es el conjunto cerrado de tipos de conexión (#2371).
// El valor se valida contra este mapa antes de persistirse; un tipo no
// contemplado se rechaza en vez de inventar una etiqueta.
var wanConnectionTypes = map[string]bool{
	"fiber": true, "cable": true, "dsl": true, "cellular": true,
	"satellite": true, "fixed-wireless": true, "other": true,
}

// maxContractMbps es el techo de sanidad de la velocidad contratada (1 Gbps
// simétrico → 100000 Mbps; por encima es casi seguro un error de entrada).
const maxContractMbps = 100000.0

// kvGetBool lee un flag "1"/"0" del kv. Ausente o inválido → false.
func kvGetBool(db *sql.DB, key string) bool {
	return kvGet(db, key) == "1" || kvGet(db, key) == "true"
}

// kvSetBool escribe un flag "1"/"0" en el kv (UPSERT).
func kvSetBool(db *sql.DB, key string, val bool) error {
	v := "0"
	if val {
		v = "1"
	}
	_, err := db.Exec(
		`INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, v)
	return err
}

// kvSetStr escribe una cadena en el kv (UPSERT).
func kvSetStr(db *sql.DB, key, val string) error {
	_, err := db.Exec(
		`INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, val)
	return err
}

// kvGetDefaultOn lee un flag "1"/"0" con default TRUE cuando la clave está
// ausente o vacía (a diferencia de kvGetBool, cuyo default es false). Se usa
// para servicios que se monitorizan salvo que el usuario los desactive (#813).
func kvGetDefaultOn(db *sql.DB, key string) bool {
	raw := kvGet(db, key)
	return raw != "0" && raw != "false"
}

// kvGetFloat lee un número del kv. Devuelve (valor, false) si la clave está
// ausente o no es un número válido (→ "no configurado").
func kvGetFloat(db *sql.DB, key string) (float64, bool) {
	raw := kvGet(db, key)
	if raw == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v <= 0 {
		return 0, false
	}
	return v, true
}

// kvSetFloat escribe un número en el kv (UPSERT).
func kvSetString(db *sql.DB, key, val string) error {
	_, err := db.Exec(
		`INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, val)
	return err
}

func kvSetFloat(db *sql.DB, key string, val float64) error {
	_, err := db.Exec(
		`INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, strconv.FormatFloat(val, 'f', -1, 64))
	return err
}

// wanSpeedResponse es la forma JSON de GET /api/settings/wanspeed. Los campos
// son punteros: null cuando la velocidad no está configurada.
type wanSpeedResponse struct {
	DownMbps *float64 `json:"downMbps"`
	UpMbps   *float64 `json:"upMbps"`
}

// wanIdentityResponse es la forma JSON de GET /api/settings/wan (#2371):
// nombre del ISP y tipo de conexión declarados por el admin. Cadenas vacías
// cuando no están configurados.
type wanIdentityResponse struct {
	Isp            string `json:"isp"`
	ConnectionType string `json:"connectionType"`
}

// validWanSpeed valida una velocidad contratada (> 0, ≤ maxContractMbps).
func validWanSpeed(v float64) bool {
	return v > 0 && v <= maxContractMbps
}

// WanContractDown expone el plan contratado de bajada (#151) fuera del
// paquete: lo usa cmd/netpulse para inyectárselo al scheduler del speedtest
// (#511) sin duplicar la clave kv.
func WanContractDown(handle *sql.DB) (float64, bool) {
	return kvGetFloat(handle, wanSpeedDownKey)
}

// registerSettingsRoutes: GET/PUT /api/settings/orchestration (admin) y
// GET/PUT /api/settings/wanspeed (admin, #151).
func (s *server) registerSettingsRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/settings/orchestration", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"enabled": kvGetBool(s.db.DB, orchestrationKey)})
	})))
	mux.Handle("PUT /api/settings/orchestration", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Enabled bool `json:"enabled"`
		}
		if st := readJSONBody(w, r, &body); st != 0 {
			writeBodyError(w, st, "invalid_body", "")
			return
		}
		if err := kvSetBool(s.db.DB, orchestrationKey, body.Enabled); err != nil {
			writeError(w, http.StatusInternalServerError, "kv_error")
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"enabled": body.Enabled})
	})))

	// GET /api/settings/integrations - toggles server-side de integraciones
	// (#968): ntfy/telegram/proxmox (ausente = activo) y mqtt (lee la clave
	// existente mqtt.enabled via el manager, que ya fusiona env + kv).
	// GET/PUT /api/settings/nameorder - preferencia global de fuentes de
	// nombre de cliente (#2163). Lista vacia = precedencia automatica.
	mux.Handle("GET /api/settings/nameorder", auth.RequireAdmin(http.HandlerFunc(s.handleSettingsNameOrderGet)))
	mux.Handle("PUT /api/settings/nameorder", auth.RequireAdmin(http.HandlerFunc(s.handleSettingsNameOrderPut)))

	mux.Handle("GET /api/settings/integrations", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.integrationsView())
	})))
	// PUT /api/settings/integrations - parche parcial: SOLO se escriben las
	// claves presentes en el body (un toggle no pisa el resto). Los gates
	// leen la kv por evento, así que el cambio aplica sin reiniciar.
	mux.Handle("PUT /api/settings/integrations", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Apprise        *bool `json:"apprise"`
			Ntfy           *bool `json:"ntfy"`
			Telegram       *bool `json:"telegram"`
			Proxmox        *bool `json:"proxmox"`
			MQTT           *bool `json:"mqtt"`
			MCP            *bool `json:"mcp"`
			ExternalAgents *bool `json:"externalAgents"`
		}
		if st := readJSONBody(w, r, &body); st != 0 {
			writeBodyError(w, st, "invalid_body", "")
			return
		}
		if body.Apprise == nil && body.Ntfy == nil && body.Telegram == nil && body.Proxmox == nil && body.MQTT == nil && body.MCP == nil && body.ExternalAgents == nil {
			writeError(w, http.StatusBadRequest, "invalid_input", "at least one integration key is required")
			return
		}
		for _, p := range []struct {
			flag *bool
			key  string
			// channelKey: clave "enabled" propia del canal (ntfy.enabled,
			// telegram.enabled). El toggle de la fila es la ÚNICA fuente de
			// verdad (#1016/#1017): se espeja aquí para que el path de envío
			// (que lee la clave del canal) y el integrationGate nunca desincronicen.
			channelKey string
		}{
			{body.Apprise, apprise.EnabledKey, ""},
			{body.Ntfy, integrationNtfyKey, "ntfy.enabled"},
			{body.Telegram, integrationTelegramKey, "telegram.enabled"},
			{body.Proxmox, integrationProxmoxKey, ""},
			{body.MCP, integrationMCPKey, ""},
			{body.ExternalAgents, integrationExternalAgentsKey, ""},
		} {
			if p.flag == nil {
				continue
			}
			// Formato "true"/"false" (como mqtt.enabled): los gates de
			// main.go y del adapter leen "false" literal.
			if err := kvSetStr(s.db.DB, p.key, strconv.FormatBool(*p.flag)); err != nil {
				writeError(w, http.StatusInternalServerError, "kv_error")
				return
			}
			if p.channelKey != "" {
				if err := kvSetStr(s.db.DB, p.channelKey, strconv.FormatBool(*p.flag)); err != nil {
					writeError(w, http.StatusInternalServerError, "kv_error")
					return
				}
			}
		}
		if body.MQTT != nil {
			if err := s.setMQTTEnabled(*body.MQTT); err != nil {
				writeError(w, http.StatusBadRequest, "invalid_input", err.Error())
				return
			}
		}
		writeJSON(w, http.StatusOK, s.integrationsView())
	})))

	// GET /api/settings/services — servicios monitorizados (#813). Ausente = activo.
	mux.Handle("GET /api/settings/services", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"adguard": kvGetDefaultOn(s.db.DB, adguardServiceKey)})
	})))
	// PUT /api/settings/services — activa/desactiva AdGuard. Desactivado: el
	// poller deja de sondearlo y la salud no aplica la penalización (#813).
	mux.Handle("PUT /api/settings/services", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Adguard *bool `json:"adguard"`
		}
		if st := readJSONBody(w, r, &body); st != 0 {
			writeBodyError(w, st, "invalid_body", "")
			return
		}
		if body.Adguard == nil {
			writeError(w, http.StatusBadRequest, "invalid_input", "adguard is required")
			return
		}
		if err := kvSetBool(s.db.DB, adguardServiceKey, *body.Adguard); err != nil {
			writeError(w, http.StatusInternalServerError, "kv_error")
			return
		}
		if s.pollNow != nil {
			s.pollNow()
		}
		writeJSON(w, http.StatusOK, map[string]bool{"adguard": *body.Adguard})
	})))

	// GET /api/settings/wanspeed — velocidad contratada declarada (#151).
	mux.Handle("GET /api/settings/wanspeed", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res := wanSpeedResponse{}
		if v, ok := kvGetFloat(s.db.DB, wanSpeedDownKey); ok {
			res.DownMbps = &v
		}
		if v, ok := kvGetFloat(s.db.DB, wanSpeedUpKey); ok {
			res.UpMbps = &v
		}
		writeJSON(w, http.StatusOK, res)
	})))

	// PUT /api/settings/wanspeed — guarda ambas velocidades (down y up).
	mux.Handle("PUT /api/settings/wanspeed", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body wanSpeedResponse
		if st := readJSONBody(w, r, &body); st != 0 {
			writeBodyError(w, st, "invalid_body", "")
			return
		}
		if body.DownMbps == nil || body.UpMbps == nil {
			writeError(w, http.StatusBadRequest, "invalid_input", "downMbps and upMbps are required")
			return
		}
		if !validWanSpeed(*body.DownMbps) || !validWanSpeed(*body.UpMbps) {
			writeError(w, http.StatusBadRequest, "invalid_input", "velocidad contratada debe ser mayor que 0 y como máximo 100000 Mbps")
			return
		}
		if err := kvSetFloat(s.db.DB, wanSpeedDownKey, *body.DownMbps); err != nil {
			writeError(w, http.StatusInternalServerError, "kv_error")
			return
		}
		if err := kvSetFloat(s.db.DB, wanSpeedUpKey, *body.UpMbps); err != nil {
			writeError(w, http.StatusInternalServerError, "kv_error")
			return
		}
		writeJSON(w, http.StatusOK, wanSpeedResponse{DownMbps: body.DownMbps, UpMbps: body.UpMbps})
	})))

	// GET /api/settings/wan - identidad de la conexión declarada (#2371):
	// nombre del ISP y tipo de conexión.
	mux.Handle("GET /api/settings/wan", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, wanIdentityResponse{
			Isp:            kvGet(s.db.DB, wanIspKey),
			ConnectionType: kvGet(s.db.DB, wanConnectionTypeKey),
		})
	})))

	// PUT /api/settings/wan - guarda el ISP y el tipo de conexión. Ambos son
	// opcionales; un tipo fuera del conjunto cerrado se rechaza.
	mux.Handle("PUT /api/settings/wan", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body wanIdentityResponse
		if st := readJSONBody(w, r, &body); st != 0 {
			writeBodyError(w, st, "invalid_body", "")
			return
		}
		if body.Isp == "" && body.ConnectionType == "" {
			writeError(w, http.StatusBadRequest, "invalid_input", "isp or connectionType is required")
			return
		}
		if body.ConnectionType != "" && !wanConnectionTypes[body.ConnectionType] {
			writeError(w, http.StatusBadRequest, "invalid_input", "connectionType must be one of fiber, cable, dsl, cellular, satellite, fixed-wireless, other")
			return
		}
		if err := kvSetStr(s.db.DB, wanIspKey, body.Isp); err != nil {
			writeError(w, http.StatusInternalServerError, "kv_error")
			return
		}
		if err := kvSetStr(s.db.DB, wanConnectionTypeKey, body.ConnectionType); err != nil {
			writeError(w, http.StatusInternalServerError, "kv_error")
			return
		}
		writeJSON(w, http.StatusOK, body)
	})))

	s.registerKnownMacsRoutes(mux)
	s.registerTelegramRoutes(mux)
	s.registerNtfyRoutes(mux)
	s.registerAppriseRoutes(mux)
	s.registerAlertsLangRoutes(mux)
	s.registerRoamingSettingsRoutes(mux)
	s.registerThresholdsRoutes(mux)
}

// integrationsView: estado efectivo de los toggles server-side (#968).
// Ausente = activo para ntfy/telegram/proxmox; MQTT refleja la config
// efectiva del manager (env + kv). MCP (#1114): false con mcpLocked=true
// cuando el despliegue no lo habilitó por env (el endpoint no existe).
func (s *server) integrationsView() map[string]any {
	mqtt := kvGet(s.db.DB, "mqtt.enabled") == "true"
	if s.mqtt != nil {
		mqtt = s.mqtt.Config().Enabled
	}
	return map[string]any{
		"apprise":        kvGet(s.db.DB, apprise.EnabledKey) == "true",
		"ntfy":           kvGetDefaultOn(s.db.DB, integrationNtfyKey),
		"telegram":       kvGetDefaultOn(s.db.DB, integrationTelegramKey),
		"proxmox":        kvGetDefaultOn(s.db.DB, integrationProxmoxKey),
		"externalAgents": kvGetDefaultOn(s.db.DB, integrationExternalAgentsKey),
		"mqtt":           mqtt,
		"mcp":            s.mcpMounted() && kvGetDefaultOn(s.db.DB, integrationMCPKey),
		"mcpLocked":      !s.mcpMounted(),
	}
}

// mcpMounted: el endpoint /mcp existe en este proceso (opt-in duro por env,
// #1114). El toggle de integración solo puede apagarlo, nunca montarlo.
func (s *server) mcpMounted() bool {
	return s.cfg != nil && s.cfg.MCPEnabled && s.mcp != nil
}

// setMQTTEnabled cambia SOLO el flag enabled del publisher MQTT (#968): carga
// la config efectiva, conmuta y reaplica (sin tocar host/credenciales). Sin
// manager (tests) cae a escribir la clave kv directamente.
func (s *server) setMQTTEnabled(enabled bool) error {
	if s.mqtt == nil {
		return kvSetStr(s.db.DB, "mqtt.enabled", strconv.FormatBool(enabled))
	}
	cfg := s.mqtt.Config()
	cfg.Enabled = enabled
	if err := mqttpub.SaveConfig(&dbKVAdapter{db: s.db.DB}, cfg); err != nil {
		return err
	}
	s.mqtt.Apply(cfg)
	return nil
}

// knownMacItem es la forma JSON de una entrada de la allowlist (#196).
type knownMacItem struct {
	MAC  macaddr.MAC `json:"mac"`
	Name string      `json:"name"`
	Note string      `json:"note,omitempty"`
}

// registerKnownMacsRoutes: GET/PUT/DELETE /api/settings/known-macs (admin,
// issue #196) — allowlist de dispositivos confiables que no alertan como
// "desconocido" y cuyo nombre se usa como alias.
func (s *server) registerKnownMacsRoutes(mux *http.ServeMux) {
	// GET /api/settings/known-macs — lista completa de la allowlist.
	mux.Handle("GET /api/settings/known-macs", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		items, err := s.db.ListKnownMacs()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error")
			return
		}
		out := make([]knownMacItem, 0, len(items))
		for _, k := range items {
			out = append(out, knownMacItem{MAC: k.MAC, Name: k.Name, Note: k.Note})
		}
		writeJSON(w, http.StatusOK, map[string][]knownMacItem{"items": out})
	})))

	// PUT /api/settings/known-macs — alta o actualización de una MAC.
	mux.Handle("PUT /api/settings/known-macs", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			MAC  string `json:"mac"`
			Name string `json:"name"`
			Note string `json:"note,omitempty"`
		}
		if st := readJSONBody(w, r, &body); st != 0 {
			writeBodyError(w, st, "invalid_body", "")
			return
		}
		mac, err := macaddr.Parse(body.MAC)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_input", "dirección MAC inválida (AA:BB:CC:DD:EE:FF)")
			return
		}
		if err := s.db.UpsertKnownMac(db.KnownMac{MAC: mac, Name: body.Name, Note: body.Note}); err != nil {
			writeError(w, http.StatusInternalServerError, "db_error")
			return
		}
		// #1278: re-alta manual quita la lápida (en el camino de éxito: en el
		// de error no se registró nada y la lápida debe quedarse).
		_ = s.db.DeleteDeletedClient(mac)
		writeJSON(w, http.StatusOK, knownMacItem{MAC: mac, Name: body.Name, Note: body.Note})
	})))

	// DELETE /api/settings/known-macs/{mac} — baja de la allowlist.
	mux.Handle("DELETE /api/settings/known-macs/{mac}", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mac, err := macaddr.Parse(r.PathValue("mac"))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_input", "dirección MAC inválida (AA:BB:CC:DD:EE:FF)")
			return
		}
		if err := s.db.DeleteKnownMac(mac); err != nil {
			writeError(w, http.StatusInternalServerError, "db_error")
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})))
}

// handleSettingsNameOrderGet devuelve la preferencia global de fuentes de
// nombre (#2163) y las fuentes que esta flota puede producir (#2307). Lista
// vacía = precedencia automática del servidor.
func (s *server) handleSettingsNameOrderGet(w http.ResponseWriter, r *http.Request) {
	// Siempre un array: null obligaria al cliente a distinguir dos vacios.
	sources := adapters.PreferredNameSources(kvGet(s.db.DB, adapters.NameOrderKey))
	if sources == nil {
		sources = []string{}
	}
	// El adapter puede faltar en tests; en produccion siempre esta.
	var available []string
	if s.adapter != nil {
		available = adapters.AvailableNameSources(s.adapter.GetRouters(r.Context()))
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": sources, "available": available})
}

// handleSettingsNameOrderPut guarda la preferencia global. Solo admite las
// fuentes reordenables: el nombre manual y el alias de una MAC conocida son
// nombres escritos por el usuario y mandan siempre.
func (s *server) handleSettingsNameOrderPut(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Sources []string `json:"sources"`
	}
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_body", "")
		return
	}
	allowed := map[string]bool{}
	for _, src := range adapters.ReorderableNameSources {
		allowed[src] = true
	}
	seen := map[string]bool{}
	for _, src := range body.Sources {
		if !allowed[src] || seen[src] {
			writeError(w, http.StatusBadRequest, "invalid_name_source")
			return
		}
		seen[src] = true
	}
	if err := kvSetString(s.db.DB, adapters.NameOrderKey, strings.Join(body.Sources, ",")); err != nil {
		writeError(w, http.StatusInternalServerError, "kv_error")
		return
	}
	// Un sondeo inmediato para que el orden se vea en la siguiente vista.
	if s.pollNow != nil {
		s.pollNow()
	}
	sources := adapters.PreferredNameSources(strings.Join(body.Sources, ","))
	if sources == nil {
		sources = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": sources})
}
