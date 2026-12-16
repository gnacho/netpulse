// share_api.go — endpoints admin de enlaces compartidos de solo lectura
// (issue #2266): POST /api/share (crear), GET /api/share (listar sin token) y
// DELETE /api/share/{id} (revocar). Van tras RequireAdmin, como los api_tokens.
package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/gnacho/netpulse/agent/macaddr"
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
	// #2266: single use = el enlace se canjea UNA vez por una sesion de solo
	// lectura (`POST /api/share/redeem`); el panel usa la sesion y no consume
	// el enlace en cada GET.
	var body struct {
		Hours     int    `json:"hours"`
		SingleUse bool   `json:"singleUse"`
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
	case "site":
		scopeID = strings.TrimSpace(body.ScopeID)
		if scopeID == "" || !s.siteExists(r.Context(), scopeID) {
			writeError(w, http.StatusBadRequest, "invalid_input", "scopeId must be a configured site")
			return
		}
	case "device":
		mac, err := macaddr.Parse(body.ScopeID)
		if err != nil || !s.deviceExists(r.Context(), mac) {
			writeError(w, http.StatusBadRequest, "invalid_input", "scopeId must be a known device MAC")
			return
		}
		scopeID = mac.String()
	default:
		writeError(w, http.StatusBadRequest, "invalid_input", "scopeKind must be fleet, unit, site or device")
		return
	}
	id, raw, expiresAt, err := s.shareStore.Create(body.Hours, body.SingleUse, scopeKind, scopeID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "create_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id":        id,
		"url":       s.shareBaseURL(r) + "/?share=" + raw,
		"token":     raw,
		"expiresAt": expiresAt,
		"singleUse": body.SingleUse,
		"scopeKind": scopeKind,
		"scopeId":   scopeID,
	})
}

// handleShareRedeem (#2266): POST /api/share/redeem (publico, rate limited
// como el login). Un enlace de un solo uso se consume aqui y devuelve la
// sesion de solo lectura (`session`) que el panel usa como bearer; uno
// reutilizable solo se valida (singleUse=false, sin sesion).
func (s *server) handleShareRedeem(w http.ResponseWriter, r *http.Request) {
	if s.shareStore == nil {
		writeError(w, http.StatusServiceUnavailable, "share_disabled")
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
		Token string `json:"token"`
	}
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_body", "")
		return
	}
	session, _, expiresAt, singleUse, ok := s.shareStore.RedeemOnce(body.Token)
	if !ok {
		auth.RegisterLoginFail(s.db, r)
		writeError(w, http.StatusUnauthorized, "invalid_token")
		return
	}
	auth.LoginOk(s.db, r)
	resp := map[string]any{"singleUse": singleUse}
	if singleUse {
		resp["session"] = session
		resp["expiresAt"] = expiresAt
	}
	writeJSON(w, http.StatusOK, resp)
}

// siteExists (#2266): el sitio es una etiqueta libre de las unidades; existe
// si alguna unidad configurada lo lleva.
func (s *server) siteExists(ctx context.Context, site string) bool {
	for _, rt := range s.adapter.GetRouters(ctx) {
		if strings.TrimSpace(rt.Site) == site {
			return true
		}
	}
	return false
}

// deviceExists (#2266): la MAC debe corresponder a un dispositivo conocido de
// la flota actual.
func (s *server) deviceExists(ctx context.Context, mac macaddr.MAC) bool {
	for _, d := range s.adapter.GetDevices(ctx) {
		if d.MAC == mac {
			return true
		}
	}
	return false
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
