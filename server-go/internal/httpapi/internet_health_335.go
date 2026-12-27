package httpapi

import (
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/adapters"
	"github.com/gnacho/netpulse/server-go/internal/auth"
)

// Salud de Internet (#335). Mide el agente del router principal, que es quien
// tiene la línea: el servidor puede estar en otra red. Qué medir viaja en la
// respuesta a cada push, así que cambiar los ajustes no toca el router.
const (
	kvInternetHealthEnabled = "settings.internet_health.enabled"
	kvInternetHealthTargets = "settings.internet_health.targets"
	kvInternetDNSEnabled    = "settings.internet_health.dns_enabled"
	kvInternetDNSResolvers  = "settings.internet_health.dns_resolvers"
	internetHealthIntervalS = 60
)

var internetHealthDefaults = []string{"1.1.1.1", "9.9.9.9"}

type internetHealthSettings struct {
	Enabled bool     `json:"enabled"`
	Targets []string `json:"targets"`
	// Sondas DNS (#2576): apagadas hasta que alguien las pide.
	DNSEnabled bool     `json:"dnsEnabled"`
	Resolvers  []string `json:"resolvers"`
}

func (s *server) internetHealthSettings() internetHealthSettings {
	out := internetHealthSettings{Enabled: kvGetDefaultOn(s.db.DB, kvInternetHealthEnabled)}
	if raw := kvGet(s.db.DB, kvInternetHealthTargets); raw != "" {
		out.Targets = strings.Split(raw, ",")
	} else {
		out.Targets = slices.Clone(internetHealthDefaults)
	}
	out.DNSEnabled = kvGetBool(s.db.DB, kvInternetDNSEnabled)
	out.Resolvers = []string{}
	if raw := kvGet(s.db.DB, kvInternetDNSResolvers); raw != "" {
		out.Resolvers = strings.Split(raw, ",")
	}
	return out
}

// gatewayAgent: slug del agente que alimenta al router principal ("" si no
// tiene). El slug puede no ser el id de la fila (MatchRouter, #282). pusher es
// quien está empujando ahora mismo: en su primer push el registry todavía no lo
// conoce, y sus rondas se perderían porque el agente las da por entregadas.
func (s *server) gatewayAgent(pusher string) string {
	var cfg adapters.RouterConfig
	if err := s.db.QueryRow("SELECT id, name, host FROM routers WHERE is_gateway = 1 LIMIT 1").
		Scan(&cfg.ID, &cfg.Name, &cfg.Host); err != nil || s.agents == nil {
		return ""
	}
	if pusher == cfg.ID {
		return pusher
	}
	slug, _, _ := s.agents.MatchRouter(cfg, nil)
	return slug
}

// takeInternetRounds saca del push las rondas de la sonda, las guarda y devuelve
// lo que ese equipo tiene que medir (nil = nada). Se quitan del payload porque
// el resto del servidor lo cachea y lo persiste entero. Valen aunque el push
// sea viejo: llevan su propia hora y el store descarta las repetidas.
func (s *server) takeInternetRounds(p *probe.Payload) *probe.InternetPlan {
	rounds := p.Data.Internet
	p.Data.Internet = nil
	if s.db == nil || s.db.InternetHealth == nil || s.gatewayAgent(p.Router) != p.Router {
		return nil
	}
	st := s.internetHealthSettings()
	if !st.Enabled {
		return nil
	}
	if err := s.db.InternetHealth.Record(rounds); err != nil {
		log.Printf("[netpulse] error saving internet probes from %s: %v", p.Router, err)
	}
	plan := &probe.InternetPlan{Targets: st.Targets, IntervalS: internetHealthIntervalS}
	if st.DNSEnabled {
		plan.DNS = st.Resolvers
	}
	return plan
}

func ingestAnswer(plan *probe.InternetPlan, answer map[string]any) map[string]any {
	if plan != nil {
		answer["internet"] = plan
	}
	return answer
}

func (s *server) registerInternetHealthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/internet-health", s.handleInternetHealth)
	mux.Handle("PUT /api/settings/internet-health", auth.RequireAdmin(http.HandlerFunc(s.handleInternetHealthSettings)))
}

// handleInternetHealth: GET /api/internet-health?hours=24 (hasta 720).
func (s *server) handleInternetHealth(w http.ResponseWriter, r *http.Request) {
	if s.db == nil || s.db.InternetHealth == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	span := 24 * time.Hour
	if raw := r.URL.Query().Get("hours"); raw != "" {
		d, err := time.ParseDuration(raw + "h")
		if err != nil || d < time.Hour || d > 720*time.Hour {
			writeError(w, http.StatusBadRequest, "invalid_input", "hours: 1-720")
			return
		}
		span = d
	}
	rep, err := s.db.InternetHealth.Report(span)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "query_error", err.Error())
		return
	}
	st := s.internetHealthSettings()
	if !st.DNSEnabled {
		// Lo guardado de cuando estaba encendido no se enseña, y el aviso
		// sería de algo que ya no se mide.
		rep.DNS, rep.DNSDown = nil, false
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": st,
		// Sin agente en el router principal no hay quien mida.
		"hasAgent": s.gatewayAgent("") != "",
		"report":   rep,
	})
}

func (s *server) handleInternetHealthSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled bool     `json:"enabled"`
		Targets []string `json:"targets"`
		// Un panel de antes de #2576 no los manda: se quedan como estaban.
		DNSEnabled *bool     `json:"dnsEnabled"`
		Resolvers  *[]string `json:"resolvers"`
	}
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_body", "")
		return
	}
	targets, bad := cleanAddrs(body.Targets, probe.ValidInternetTarget)
	if bad != "" {
		writeError(w, http.StatusBadRequest, "invalid_target", bad)
		return
	}
	if len(targets) > probe.InternetMaxTargets || (body.Enabled && len(targets) == 0) {
		writeError(w, http.StatusBadRequest, "invalid_target_count")
		return
	}
	next := s.internetHealthSettings()
	if body.DNSEnabled != nil {
		next.DNSEnabled = *body.DNSEnabled
	}
	if body.Resolvers != nil {
		if next.Resolvers, bad = cleanAddrs(*body.Resolvers, probe.ValidInternetResolver); bad != "" {
			writeError(w, http.StatusBadRequest, "invalid_resolver", bad)
			return
		}
	}
	if len(next.Resolvers) > probe.InternetMaxResolvers || (next.DNSEnabled && len(next.Resolvers) == 0) {
		writeError(w, http.StatusBadRequest, "invalid_resolver_count")
		return
	}
	err := kvSetBool(s.db.DB, kvInternetHealthEnabled, body.Enabled)
	if err == nil {
		err = kvSetStr(s.db.DB, kvInternetHealthTargets, strings.Join(targets, ","))
	}
	if err == nil {
		err = kvSetBool(s.db.DB, kvInternetDNSEnabled, next.DNSEnabled)
	}
	if err == nil {
		err = kvSetStr(s.db.DB, kvInternetDNSResolvers, strings.Join(next.Resolvers, ","))
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error")
		return
	}
	writeJSON(w, http.StatusOK, s.internetHealthSettings())
}

// cleanAddrs quita huecos y repetidas. bad es la primera que no vale.
func cleanAddrs(in []string, valid func(string) bool) (out []string, bad string) {
	for _, a := range in {
		if a = strings.TrimSpace(a); a == "" || slices.Contains(out, a) {
			continue
		}
		if !valid(a) {
			return nil, a
		}
		out = append(out, a)
	}
	return out, ""
}
