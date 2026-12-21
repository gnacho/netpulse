// orchestr.go — Fase 10: endpoints de plan/apply/audit (solo admin).
//
//	POST   /api/plans              — crear plan (routerId + resource + diff)
//	GET    /api/plans/{id}         — ver plan + diff + estado + resultado
//	POST   /api/plans/{id}/apply   — aplicar (envía Ops al agente vía SSE)
//	POST   /api/agents/{slug}/apply-result — el agente reporta el resultado
//	GET    /api/audit              — log de auditoría (últimos N)
package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gnacho/netpulse/agent/executor"
	"github.com/gnacho/netpulse/server-go/internal/auth"
	"github.com/gnacho/netpulse/server-go/internal/orchestr"
	"github.com/gnacho/netpulse/server-go/internal/routerstore"
	"github.com/gnacho/netpulse/server-go/internal/sse"
)

// registerOrchestrRoutes registra las rutas de orquestación (solo admin).
func (s *server) registerOrchestrRoutes(mux *http.ServeMux, mgr *orchestr.Manager) {
	if mgr == nil {
		return
	}

	mux.Handle("POST /api/plans", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			RouterID string          `json:"routerId"`
			Resource string          `json:"resource"`
			Diff     []executor.Op   `json:"diff"`
			Desired  json.RawMessage `json:"desired"`
		}
		if st := readJSONBody(w, r, &body); st != 0 {
			writeBodyError(w, st, "invalid_body",
				`Se esperaba { "routerId": "...", "resource": "adguard", "desired": {...} }`)
			return
		}
		if body.RouterID == "" || body.Resource == "" {
			writeError(w, http.StatusBadRequest, "invalid_body",
				`Se esperaba { "routerId": "...", "resource": "adguard", "desired": {...} }`)
			return
		}
		// Si no hay diff explícito, calcularlo desde desired vía el módulo.
		// El módulo AdGuard ejecuta un probe SSH (Fase 17.1) y aborta con
		// managed_by_firmware si el router trae un fork de fabricante.
		diff := body.Diff
		var method string
		if len(diff) == 0 && len(body.Desired) > 0 {
			computed, m, err := s.computeModuleDiff(body.Resource, body.RouterID, body.Desired)
			if err != nil {
				s.writeModuleErr(w, err)
				return
			}
			diff = computed
			method = m
		}

		// Fase 18: añadir ownership_mode y uci_set_managed para las secciones
		// que el plan va a tocar. Esto evita que un módulo pise configuración
		// manual ajena sin marcarla primero como gestionada por NetPulse.
		diff = orchestr.WrapOwnership(diff)

		user := auth.UserFromContext(r.Context())
		username := ""
		if user != nil {
			username = user.Username
		}
		verify := s.planVerify(body.RouterID, diff)
		plan, err := mgr.CreatePlan(body.RouterID, body.Resource, body.Desired, diff, username, verify)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "plan_error")
			return
		}
		plan.Method = method // metadato no persistido (escenario detectado)
		writeJSON(w, http.StatusCreated, plan)
	})))

	mux.Handle("GET /api/plans/{id}", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		plan, err := mgr.GetPlan(r.PathValue("id"))
		if err != nil {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		writeJSON(w, http.StatusOK, plan)
	})))

	mux.Handle("POST /api/plans/{id}/apply", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.applyPlanHandler(w, r, mgr, r.PathValue("id"))
	})))

	// POST /api/orchestr/apply — crea un plan y lo aplica en un solo paso
	// (equivalente a POST /api/plans seguido de POST /api/plans/{id}/apply).
	mux.Handle("POST /api/orchestr/apply", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			RouterID string          `json:"routerId"`
			Resource string          `json:"resource"`
			Diff     []executor.Op   `json:"diff"`
			Desired  json.RawMessage `json:"desired"`
		}
		if st := readJSONBody(w, r, &body); st != 0 {
			writeBodyError(w, st, "invalid_body",
				`Se esperaba { "routerId": "...", "resource": "adguard", "desired": {...} }`)
			return
		}
		if body.RouterID == "" || body.Resource == "" {
			writeError(w, http.StatusBadRequest, "invalid_body",
				`Se esperaba { "routerId": "...", "resource": "adguard", "desired": {...} }`)
			return
		}
		diff := body.Diff
		var method string
		if len(diff) == 0 && len(body.Desired) > 0 {
			computed, m, err := s.computeModuleDiff(body.Resource, body.RouterID, body.Desired)
			if err != nil {
				s.writeModuleErr(w, err)
				return
			}
			diff = computed
			method = m
		}
		diff = orchestr.WrapOwnership(diff)

		user := auth.UserFromContext(r.Context())
		username := ""
		if user != nil {
			username = user.Username
		}
		verify := s.planVerify(body.RouterID, diff)
		plan, err := mgr.CreatePlan(body.RouterID, body.Resource, body.Desired, diff, username, verify)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "plan_error")
			return
		}
		plan.Method = method
		s.applyPlanHandler(w, r, mgr, plan.ID)
	})))

	// POST /api/plans/{id}/rollback — revertir un plan ya aplicado.
	//
	// Calcula el "desired inverso" del módulo (p. ej. AdGuard: si el plan era
	// enabled=true, el inverso es enabled=false), vuelve a sondear el router
	// (para detectar el escenario actual) y envía las Ops inversas al agente
	// por el comando apply (el único que el agente ejecuta). El resultado real
	// llega por POST /api/agents/{slug}/apply-result.
	mux.Handle("POST /api/plans/{id}/rollback", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		plan, err := mgr.GetPlan(id)
		if err != nil {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		if plan.Status != "applied" {
			writeError(w, http.StatusConflict, "plan_not_applied",
				"Solo se puede revertir un plan aplicado (estado actual: "+plan.Status+")")
			return
		}
		inverseDesired, err := invertDesired(plan.Resource, plan.Desired)
		if err != nil {
			writeError(w, http.StatusBadRequest, "rollback_unsupported", err.Error())
			return
		}
		// Recalcular ops inversas (vuelve a sondear el escenario del router).
		diff, _, err := s.computeModuleDiff(plan.Resource, plan.RouterID, inverseDesired)
		if err != nil {
			s.writeModuleErr(w, err)
			return
		}
		// Mismo envoltorio de ownership que un apply: las ops inversas tocan
		// secciones que NetPulse marcó como gestionadas.
		diff = orchestr.WrapOwnership(diff)
		user := auth.UserFromContext(r.Context())
		actor := ""
		if user != nil {
			actor = user.Username
		}
		if s.agentHub == nil {
			writeError(w, http.StatusServiceUnavailable, "no_agent_hub")
			return
		}
		// El agente solo implementa el comando "apply" (payload plan_id +
		// ops), así que el rollback reutiliza ESE comando con las ops
		// inversas. El estado rolling_back se fija ANTES de enviar y hace que
		// SetResult traduzca el resultado applied del agente a rolled_back.
		if err := mgr.SetRollingBack(id, actor); err != nil {
			if errors.Is(err, orchestr.ErrPlanNotFound) {
				writeError(w, http.StatusNotFound, "not_found")
				return
			}
			if errors.Is(err, orchestr.ErrInvalidTransition) {
				writeError(w, http.StatusConflict, "plan_not_applied",
					"El plan cambió de estado antes de revertir")
				return
			}
			writeError(w, http.StatusInternalServerError, "plan_error")
			return
		}
		cmdData, _ := json.Marshal(map[string]any{"plan_id": id, "ops": diff})
		if err := s.agentHub.SendPrivileged(plan.RouterID, "apply", json.RawMessage(cmdData)); err != nil {
			s.restorePlan(mgr, id, "rolling_back", "applied", actor, "sse delivery failed")
			if errors.Is(err, sse.ErrInsecureAgentTransport) {
				writeError(w, http.StatusConflict, "insecure_agent_transport",
					"el agente sigue en HTTP; los comandos privilegiados exigen HTTPS")
				return
			}
			writeError(w, http.StatusServiceUnavailable, "agent_not_connected",
				"El agente no está conectado vía SSE")
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "rolling_back", "planId": id})
	})))

	// El agente reporta el resultado del apply. Auth por token de agente
	// (Bearer, mismo que ingesta — ya validado por RequireAuth bypass).
	mux.HandleFunc("POST /api/agents/{slug}/apply-result", func(w http.ResponseWriter, r *http.Request) {
		// Auth: Bearer token del agente (validado por checkAgentToken en el
		// middleware o aquí). El middleware RequireAuth ya deja pasar
		// /api/agents/{slug}/apply-result si lo añadimos al bypass, pero
		// como el agente ya tiene token, usamos el mismo patrón que binary.
		slug := r.PathValue("slug")
		token := bearerToken(r)
		if !s.checkAgentToken(slug, token) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		var body struct {
			PlanID string               `json:"planId"`
			Result executor.ApplyResult `json:"result"`
		}
		if st := readJSONBody(w, r, &body); st != 0 {
			writeBodyError(w, st, "invalid_body", "")
			return
		}
		if body.PlanID == "" {
			writeError(w, http.StatusBadRequest, "invalid_body")
			return
		}
		if err := mgr.SetResult(body.PlanID, body.Result); err != nil {
			if errors.Is(err, orchestr.ErrPlanNotFound) {
				// Un plan que no existe no se arregla reintentando: 404, no 500.
				writeError(w, http.StatusNotFound, "not_found", "El plan no existe en este servidor")
				return
			}
			writeError(w, http.StatusInternalServerError, "update_error")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"ok": "true"})
	})

	mux.Handle("GET /api/audit", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entries, err := mgr.RecentAudit(50)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "audit_error")
			return
		}
		if entries == nil {
			entries = []orchestr.AuditEntry{}
		}
		writeJSON(w, http.StatusOK, entries)
	})))
}

// applyPlanHandler aplica un plan pendiente enviando sus Ops al agente del
// router vía SSE (evento apply). El estado applying se fija ANTES de enviar:
// un agente que aplica y reporta al instante no puede encontrar el plan
// todavía pendiente. Si el envío no se entrega, se deshace la transición con
// auditoría y se responde 503 (nunca 202 de éxito). No devuelve nada.
func (s *server) applyPlanHandler(w http.ResponseWriter, r *http.Request, mgr *orchestr.Manager, id string) {
	plan, err := mgr.GetPlan(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if plan.Status != "pending" {
		writeError(w, http.StatusConflict, "plan_not_pending", "El plan ya fue aplicado o está en curso")
		return
	}
	if s.agentHub == nil {
		writeError(w, http.StatusServiceUnavailable, "no_agent_hub")
		return
	}
	actor := ""
	if user := auth.UserFromContext(r.Context()); user != nil {
		actor = user.Username
	}
	if err := mgr.SetApplying(id, actor); err != nil {
		if errors.Is(err, orchestr.ErrPlanNotFound) {
			writeError(w, http.StatusNotFound, "not_found")
			return
		}
		if errors.Is(err, orchestr.ErrInvalidTransition) {
			writeError(w, http.StatusConflict, "plan_not_pending", "El plan cambió de estado antes de aplicar")
			return
		}
		writeError(w, http.StatusInternalServerError, "plan_error")
		return
	}
	payload := map[string]any{"plan_id": id, "ops": plan.Diff}
	if len(plan.Verify) > 0 {
		payload["verify"] = plan.Verify
	}
	applyData, _ := json.Marshal(payload)
	if err := s.agentHub.SendPrivileged(plan.RouterID, "apply", json.RawMessage(applyData)); err != nil {
		s.restorePlan(mgr, id, "applying", "pending", actor, "sse delivery failed")
		if errors.Is(err, sse.ErrInsecureAgentTransport) {
			writeError(w, http.StatusConflict, "insecure_agent_transport",
				"el agente sigue en HTTP; los comandos privilegiados exigen HTTPS")
			return
		}
		writeError(w, http.StatusServiceUnavailable, "agent_not_connected",
			"El agente no está conectado vía SSE")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "applying", "planId": id})
}

// restorePlan deshace una transición transitoria cuando el envío al agente no
// se entregó. El UPDATE va condicionado al estado de partida, así que no pisa
// un resultado que el agente ya haya reportado; si la restauración choca con
// ese caso, solo queda registrado en el log.
func (s *server) restorePlan(mgr *orchestr.Manager, id, from, to, actor, reason string) {
	if err := mgr.RestoreTransition(id, from, to, actor, reason); err != nil {
		log.Printf("[netpulse] orchestr: could not restore plan %s (%s -> %s): %v", id, from, to, err)
	}
}

func bearerToken(r *http.Request) string {
	const prefix = "Bearer "
	t := r.Header.Get("Authorization")
	if len(t) > len(prefix) {
		return t[len(prefix):]
	}
	return ""
}

// Errores sentinelas del cálculo de diff (mapeados a códigos HTTP por
// writeModuleErr).
var (
	errRouterNotFound          = errors.New("router_not_found")
	errUnknownModule           = errors.New("unknown_module")
	errProbeFailed             = errors.New("probe_failed")
	errInvalidDesired          = errors.New("invalid_desired")
	errAdGuardGatewayOnly      = errors.New("adguard_gateway_only")
	errAdGuardAlreadyOnGateway = errors.New("adguard_already_on_gateway")
	errAdGuardInsufficientRAM  = errors.New("adguard_insufficient_ram")
	errGatewayOnly             = errors.New("gateway_only")
)

// computeModuleDiff despacha al módulo correcto, ejecutando el probe SSH si
// el módulo lo requiere (AdGuard). Devuelve las Ops, el método detectado
// (apk|opkg|none|binary, para mostrarlo en el plan) y errores sentinelas
// para que el handler los mapee a códigos HTTP adecuados (422
// managed_by_firmware, etc.).
//
// s.pool es httpapi.SSHRunner; como orchestr.CommandRunner tiene la misma
// firma (Run(host, cmd, timeout)), Go lo acepta por satisfacción estructural.
func (s *server) computeModuleDiff(resource, routerID string, desired json.RawMessage) ([]executor.Op, string, error) {
	switch resource {
	case "adguard":
		var d orchestr.AdGuardDesired
		if err := json.Unmarshal(desired, &d); err != nil {
			return nil, "", fmt.Errorf("%w: %v", errInvalidDesired, err)
		}
		host := s.hostOfRouter(routerID)
		if host == "" {
			return nil, "", errRouterNotFound
		}
		// AdGuard filtra el DNS de la red → por defecto solo el gateway
		// (#120). El resto de checks aplican a un target no-gateway.
		isGateway, gwHost := s.gatewayInfo(routerID)
		if !isGateway && !d.AllowNonGateway {
			return nil, "", errAdGuardGatewayOnly
		}
		sc, err := orchestr.DetectAdGuard(s.pool, host)
		if err != nil {
			return nil, "", fmt.Errorf("%w: %v", errProbeFailed, err)
		}
		// Solo se despliega (enabled) en no-gateway con RAM suficiente.
		if !isGateway && d.Enabled && sc.AvailableRAM > 0 && sc.AvailableRAM < 150 {
			return nil, "", errAdGuardInsufficientRAM
		}
		// Si el gateway ya tiene AdGuard (fork de fabricante o binario
		// nuestro), desplegar en otro router es redundante.
		if !isGateway && gwHost != "" && gwHost != host {
			if gwSc, err := orchestr.DetectAdGuard(s.pool, gwHost); err == nil &&
				(gwSc.ManagedByFirmware || gwSc.BinaryPresent) {
				return nil, "", errAdGuardAlreadyOnGateway
			}
		}
		ops, err := orchestr.AdGuardOps(d, sc)
		if err != nil {
			return nil, "", err
		}
		return ops, sc.InstallMethod(), nil
	case "guestwifi":
		var d orchestr.GuestWiFiDesired
		if err := json.Unmarshal(desired, &d); err != nil {
			return nil, "", fmt.Errorf("%w: %v", errInvalidDesired, err)
		}
		host := s.hostOfRouter(routerID)
		if host == "" {
			return nil, "", errRouterNotFound
		}
		// La guest red solo tiene sentido en el gateway (distribuye la red)
		// o en un AP de distribución. Por defecto gateway-only, como AdGuard.
		isGateway, _ := s.gatewayInfo(routerID)
		if !isGateway && !d.AllowNonGateway {
			return nil, "", errGatewayOnly
		}
		sc, err := orchestr.DetectGuestWiFi(s.pool, host)
		if err != nil {
			return nil, "", fmt.Errorf("%w: %v", errProbeFailed, err)
		}
		ops := orchestr.GuestWiFiOps(d, sc)
		return ops, guestWiFiMethod(d.Enabled), nil
	case "ddns":
		var d orchestr.DdnsDesired
		if err := json.Unmarshal(desired, &d); err != nil {
			return nil, "", fmt.Errorf("%w: %v", errInvalidDesired, err)
		}
		host := s.hostOfRouter(routerID)
		if host == "" {
			return nil, "", errRouterNotFound
		}
		// Gateway-only por defecto (patrón #120/#17.2).
		isGateway, _ := s.gatewayInfo(routerID)
		if !isGateway && !d.AllowNonGateway {
			return nil, "", errGatewayOnly
		}
		sc, err := orchestr.DetectDdns(s.pool, host)
		if err != nil {
			return nil, "", fmt.Errorf("%w: %v", errProbeFailed, err)
		}
		ops := orchestr.DdnsOps(d, sc)
		return ops, guestWiFiMethod(d.Enabled), nil
	case "sqm":
		var d orchestr.SqmDesired
		if err := json.Unmarshal(desired, &d); err != nil {
			return nil, "", fmt.Errorf("%w: %v", errInvalidDesired, err)
		}
		host := s.hostOfRouter(routerID)
		if host == "" {
			return nil, "", errRouterNotFound
		}
		// Gateway-only por defecto (patrón #120/#17.2).
		isGateway, _ := s.gatewayInfo(routerID)
		if !isGateway && !d.AllowNonGateway {
			return nil, "", errGatewayOnly
		}
		sc, err := orchestr.DetectSqm(s.pool, host)
		if err != nil {
			return nil, "", fmt.Errorf("%w: %v", errProbeFailed, err)
		}
		ops := orchestr.SqmOps(d, sc)
		return ops, guestWiFiMethod(d.Enabled), nil
	case "wireguard":
		var d orchestr.WireGuardDesired
		if err := json.Unmarshal(desired, &d); err != nil {
			return nil, "", fmt.Errorf("%w: %v", errInvalidDesired, err)
		}
		host := s.hostOfRouter(routerID)
		if host == "" {
			return nil, "", errRouterNotFound
		}
		// Los peers viven en cualquier router con un túnel WireGuard (no hay
		// gate de gateway: el túnel puede existir en un sitio remoto).
		sc, err := orchestr.DetectWireGuard(s.pool, host)
		if err != nil {
			return nil, "", fmt.Errorf("%w: %v", errProbeFailed, err)
		}
		ops := orchestr.WireGuardOps(d, sc)
		return ops, wireGuardMethod(sc, d.Interface), nil
	case "usteer":
		var d orchestr.UsteerDesired
		if err := json.Unmarshal(desired, &d); err != nil {
			return nil, "", fmt.Errorf("%w: %v", errInvalidDesired, err)
		}
		host := s.hostOfRouter(routerID)
		if host == "" {
			return nil, "", errRouterNotFound
		}
		// usteer es un servicio de steering por AP: puede desplegarse en
		// cualquier router que sea AP de distribución, no solo en el gateway.
		sc, err := orchestr.DetectUsteer(s.pool, host)
		if err != nil {
			return nil, "", fmt.Errorf("%w: %v", errProbeFailed, err)
		}
		ops := orchestr.UsteerOps(d, sc)
		return ops, orchestr.UsteerMethod(sc), nil
	default:
		return nil, "", fmt.Errorf("%w: %s", errUnknownModule, resource)
	}
}

// wireGuardMethod es la etiqueta del método (para la UI): el túnel está
// activo en el kernel (active) o no (inactive).
func wireGuardMethod(sc orchestr.WireGuardScenario, iface string) string {
	if iface == "" {
		iface = "wg0"
	}
	for _, a := range sc.ActiveIfaces {
		if a == iface {
			return "active"
		}
	}
	return "inactive"
}

// guestWiFiMethod es la etiqueta del método (para la UI): enabled/disabled.
func guestWiFiMethod(enabled bool) string {
	if enabled {
		return "enabled"
	}
	return "disabled"
}

// gatewayInfo devuelve (esGateway, gwHost). esGateway: si routerID ES el
// gateway. gwHost: host del gateway (vacío si no hay gateway configurado).
func (s *server) gatewayInfo(routerID string) (bool, string) {
	gwHost := ""
	for _, r := range routerstore.ListRouters(s.db.DB) {
		if r.IsGateway {
			gwHost = r.Host
			if r.ID == routerID {
				return true, r.Host
			}
		}
	}
	return false, gwHost
}

// hostOfRouter busca el host SSH de un router por ID (scan de ListRouters).
// Vacío si no existe o es agent-only (sin SSH).
func (s *server) hostOfRouter(routerID string) string {
	for _, r := range routerstore.ListRouters(s.db.DB) {
		if r.ID == routerID && !r.AgentOnly && r.Host != "" {
			return r.SSHAddr()
		}
	}
	return ""
}

var rePlanConfig = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)

const absentConfigMarker = "__NP_ABSENT__"

// planVerify records the digest of every UCI config the plan touches, as it
// is on the router when the plan is created (#2466). The agent re-reads them
// before staging and refuses a mismatch as plan_stale. Units without SSH (or
// a pool that cannot answer) get no baseline and keep the old behaviour.
func (s *server) planVerify(routerID string, ops []executor.Op) map[string]string {
	host := s.hostOfRouter(routerID)
	if host == "" || s.pool == nil {
		return nil
	}
	configs := executor.AffectedConfigs(ops)
	if len(configs) == 0 {
		return nil
	}
	verify := make(map[string]string, len(configs))
	for _, cfg := range configs {
		if !rePlanConfig.MatchString(cfg) {
			continue
		}
		cmd := fmt.Sprintf("if [ -f /etc/config/%s ]; then uci -q export %s; else printf %s; fi", cfg, cfg, absentConfigMarker)
		out, err := s.pool.Run(host, cmd, 5*time.Second)
		if err != nil || out == "" {
			continue
		}
		if strings.TrimSpace(out) == absentConfigMarker {
			out = ""
		}
		verify[cfg] = executor.DigestConfig(out)
	}
	if len(verify) == 0 {
		return nil
	}
	return verify
}

// writeModuleErr mapea errores de computeModuleDiff a respuestas HTTP.
func (s *server) writeModuleErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, orchestr.ErrManagedByFirmware):
		writeError(w, http.StatusUnprocessableEntity, "managed_by_firmware",
			"El router trae un AdGuard Home del fabricante (GL.iNet). Configúralo desde su propia UI; NetPulse no lo gestiona.")
	case errors.Is(err, errRouterNotFound):
		writeError(w, http.StatusNotFound, "router_not_found",
			"Router no encontrado o sin SSH (agent-only).")
	case errors.Is(err, errAdGuardGatewayOnly):
		writeError(w, http.StatusUnprocessableEntity, "adguard_gateway_only",
			"AdGuard filtra el DNS de la red: por defecto solo se despliega en el gateway. Activa 'permitir en otros routers' en el módulo AdGuard para usar un no-gateway.")
	case errors.Is(err, errAdGuardAlreadyOnGateway):
		writeError(w, http.StatusUnprocessableEntity, "adguard_already_on_gateway",
			"El gateway ya tiene AdGuard Home activo (fork de fabricante o binario instalado). Desplegarlo en otro router es redundante.")
	case errors.Is(err, errAdGuardInsufficientRAM):
		writeError(w, http.StatusUnprocessableEntity, "adguard_insufficient_ram",
			"El router no tiene suficiente RAM libre (<150 MB) para AdGuard Home y sus listas de filtros.")
	case errors.Is(err, errGatewayOnly):
		writeError(w, http.StatusUnprocessableEntity, "gateway_only",
			"Este módulo por defecto solo se despliega en el gateway. Activa 'permitir en otros routers' para usar un no-gateway.")
	case errors.Is(err, errUnknownModule):
		writeError(w, http.StatusBadRequest, "unknown_module", err.Error())
	case errors.Is(err, errInvalidDesired):
		writeError(w, http.StatusBadRequest, "invalid_desired", err.Error())
	case errors.Is(err, errProbeFailed):
		writeError(w, http.StatusServiceUnavailable, "probe_failed",
			"No se pudo sondear el router por SSH para detectar el escenario: "+err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "module_error", err.Error())
	}
}

// invertDesired devuelve el estado deseado opuesto para un módulo, de forma
// que computeModuleDiff(inverseDesired) genere las Ops que deshacen el plan
// original. Solo los módulos que saben invertirse lo soportan (hoy AdGuard:
// toggle Enabled; el rollback de enabled=true es disable).
func invertDesired(resource string, desired json.RawMessage) (json.RawMessage, error) {
	switch resource {
	case "adguard":
		var d orchestr.AdGuardDesired
		if err := json.Unmarshal(desired, &d); err != nil {
			return nil, fmt.Errorf("invalid desired: %w", err)
		}
		d.Enabled = !d.Enabled
		return json.Marshal(d)
	case "guestwifi":
		var d orchestr.GuestWiFiDesired
		if err := json.Unmarshal(desired, &d); err != nil {
			return nil, fmt.Errorf("invalid desired: %w", err)
		}
		d.Enabled = !d.Enabled
		return json.Marshal(d)
	case "ddns":
		var d orchestr.DdnsDesired
		if err := json.Unmarshal(desired, &d); err != nil {
			return nil, fmt.Errorf("invalid desired: %w", err)
		}
		d.Enabled = !d.Enabled
		return json.Marshal(d)
	case "sqm":
		var d orchestr.SqmDesired
		if err := json.Unmarshal(desired, &d); err != nil {
			return nil, fmt.Errorf("invalid desired: %w", err)
		}
		d.Enabled = !d.Enabled
		return json.Marshal(d)
	case "usteer":
		var d orchestr.UsteerDesired
		if err := json.Unmarshal(desired, &d); err != nil {
			return nil, fmt.Errorf("invalid desired: %w", err)
		}
		d.Enabled = !d.Enabled
		return json.Marshal(d)
	default:
		return nil, fmt.Errorf("rollback unsupported for module %q", resource)
	}
}
