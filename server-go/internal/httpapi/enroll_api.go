// enroll_api.go — codigos cortos de enrolamiento de agentes (issue #2268).
//
//	POST /api/agents/{slug}/enroll-code  (admin) crea un codigo de 8 caracteres
//	     valido 10 minutos y de un solo uso, y devuelve el comando para el router.
//	POST /api/agents/enroll              (publico, con rate limit) canjea el
//	     codigo por el slug y un token nuevo.
package httpapi

import (
	"log"
	"net/http"

	"github.com/gnacho/netpulse/server-go/internal/auth"
)

// handleEnrollCodeCreate genera el codigo para un slug existente.
func (s *server) handleEnrollCodeCreate(w http.ResponseWriter, r *http.Request) {
	if s.enrollStore == nil {
		writeError(w, http.StatusServiceUnavailable, "enroll_disabled")
		return
	}
	slug := r.PathValue("slug")
	if !agentSlugRe.MatchString(slug) || !s.agentTokenExists(slug) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	code, expiresAt, err := s.enrollStore.Create(slug)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error")
		return
	}
	base := s.shareBaseURL(r)
	curl := "curl -fsSL -X POST " + base + "/api/agents/enroll" +
		" -H 'Content-Type: application/json' -d '{\"code\":\"" + code + "\"}'"
	log.Printf("[netpulse] enroll code issued for %s", slug)
	writeJSON(w, http.StatusCreated, map[string]any{
		"code":      code,
		"slug":      slug,
		"expiresAt": expiresAt,
		"curl":      curl,
	})
}

// handleEnrollRedeem canjea el codigo por el slug y un token nuevo. Es publico
// (isAnonymousPath) pero con el mismo cubo de rate limit por IP que el login.
func (s *server) handleEnrollRedeem(w http.ResponseWriter, r *http.Request) {
	if s.enrollStore == nil {
		writeError(w, http.StatusServiceUnavailable, "enroll_disabled")
		return
	}
	if limited, retryAfterSec := auth.LoginRateLimited(s.db, r); limited {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error":         "rate_limited",
			"retryAfterSec": retryAfterSec,
		})
		return
	}
	var body struct {
		Code string `json:"code"`
	}
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_body", `Se esperaba { "code": string }`)
		return
	}
	slug, ok := s.enrollStore.Redeem(body.Code)
	if !ok {
		auth.RegisterLoginFail(s.db, r)
		writeError(w, http.StatusUnauthorized, "invalid_code")
		return
	}
	auth.LoginOk(s.db, r)
	// El canje rota el token (igual que un reinstall): el router recibe uno
	// nuevo y el anterior deja de valer. apply no-op: no hay nada que instalar
	// aqui, el router lo hara con lo que devuelve esta respuesta.
	token, err := s.rotateAgentTokenAtomic(slug, func(string) error { return nil })
	if err != nil {
		writeError(w, http.StatusInternalServerError, "token_error")
		return
	}
	log.Printf("[netpulse] enroll redeemed for %s", slug)
	writeJSON(w, http.StatusOK, map[string]any{
		"slug":   slug,
		"token":  token,
		"server": s.shareBaseURL(r),
	})
}
