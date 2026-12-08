// share_api.go — endpoints admin de enlaces compartidos de solo lectura
// (issue #2266): POST /api/share (crear), GET /api/share (listar sin token) y
// DELETE /api/share/{id} (revocar). Van tras RequireAdmin, como los api_tokens.
package httpapi

import (
	"net/http"
	"strings"

	"github.com/gnacho/netpulse/server-go/internal/auth"
)

// shareBaseURL devuelve la base pública con la que se compone el enlace:
// NETPULSE_PUBLIC_URL si está configurada, si no scheme+host de la petición.
func (s *server) shareBaseURL(r *http.Request) string {
	if s.cfg != nil && s.cfg.PublicURL != "" {
		return s.cfg.PublicURL
	}
	scheme := "http"
	if auth.IsSecureRequest(r) {
		scheme = "https"
	}
	host := r.Host
	if xfh := r.Header.Get("X-Forwarded-Host"); xfh != "" {
		host = strings.TrimSpace(strings.Split(xfh, ",")[0])
	}
	return scheme + "://" + host
}

func (s *server) handleShareCreate(w http.ResponseWriter, r *http.Request) {
	if s.shareStore == nil {
		writeError(w, http.StatusServiceUnavailable, "share_disabled")
		return
	}
	// Fase 1: sin single use. El panel hace polling y cada GET consume un uso,
	// asi que un enlace de un solo uso moriria al segundo refresco. La columna
	// y la validacion del store se quedan para la fase 2 (cookie de canje).
	var body struct {
		Hours     int    `json:"hours"`
		ScopeKind string `json:"scopeKind"`
		ScopeID   string `json:"scopeId"`
	}
	if status := readJSONBody(w, r, &body); status != 0 {
		writeBodyError(w, status, "invalid_body", "")
		return
	}
	if body.Hours != 1 && body.Hours != 24 && body.Hours != 168 {
		writeError(w, http.StatusBadRequest, "invalid_input", "hours must be 1, 24 or 168")
		return
	}
	scopeKind := body.ScopeKind
	if scopeKind == "" {
		scopeKind = "fleet"
	}
	scopeID := ""
	switch scopeKind {
	case "fleet":
	case "unit":
		scopeID = body.ScopeID
		if scopeID == "" || !s.agentTokenExists(scopeID) {
			writeError(w, http.StatusBadRequest, "invalid_input", "scopeId must be an enrolled unit")
			return
		}
	default:
		writeError(w, http.StatusBadRequest, "invalid_input", "scopeKind must be fleet or unit")
		return
	}
	id, raw, expiresAt, err := s.shareStore.Create(body.Hours, false, scopeKind, scopeID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "create_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":        id,
		"url":       s.shareBaseURL(r) + "/?share=" + raw,
		"token":     raw,
		"expiresAt": expiresAt,
		"scopeKind": scopeKind,
		"scopeId":   scopeID,
	})
}

func (s *server) handleShareList(w http.ResponseWriter, r *http.Request) {
	if s.shareStore == nil {
		writeError(w, http.StatusServiceUnavailable, "share_disabled")
		return
	}
	links, err := s.shareStore.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	type item struct {
		ID         string `json:"id"`
		CreatedAt  int64  `json:"createdAt"`
		ExpiresAt  int64  `json:"expiresAt"`
		SingleUse  bool   `json:"singleUse"`
		Uses       int    `json:"uses"`
		LastUsedAt int64  `json:"lastUsedAt"`
		Revoked    bool   `json:"revoked"`
	}
	out := make([]item, 0, len(links))
	for _, l := range links {
		out = append(out, item{
			ID: l.ID, CreatedAt: l.CreatedAt, ExpiresAt: l.ExpiresAt,
			SingleUse: l.SingleUse, Uses: l.Uses, LastUsedAt: l.LastUsedAt,
			Revoked: l.RevokedAt != 0,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"links": out})
}

func (s *server) handleShareRevoke(w http.ResponseWriter, r *http.Request) {
	if s.shareStore == nil {
		writeError(w, http.StatusServiceUnavailable, "share_disabled")
		return
	}
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "invalid_input")
		return
	}
	if err := s.shareStore.Revoke(id); err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
