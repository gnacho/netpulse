package httpapi

import (
	"net/http"
	"strings"

	"github.com/gnacho/netpulse/server-go/internal/apprise"
	"github.com/gnacho/netpulse/server-go/internal/auth"
)

func (s *server) registerAppriseRoutes(mux *http.ServeMux) {
	kv := &dbKVAdapter{db: s.db.DB}
	mux.Handle("GET /api/settings/apprise", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := apprise.LoadConfig(kv)
		// Stateful Apprise URLs contain the configuration key. Never send it back.
		writeJSON(w, http.StatusOK, map[string]any{
			"urlSet": cfg.URL != "", "tag": cfg.Tag, "enabled": cfg.Enabled, "urgentOnly": cfg.UrgentOnly,
		})
	})))
	mux.Handle("PUT /api/settings/apprise", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			URL        string  `json:"url"`
			Tag        *string `json:"tag"`
			Enabled    *bool   `json:"enabled"`
			UrgentOnly *bool   `json:"urgentOnly"`
			Clear      bool    `json:"clear"`
		}
		if st := readJSONBody(w, r, &body); st != 0 {
			writeBodyError(w, st, "invalid_body", "")
			return
		}
		cfg := apprise.Config{UrgentOnly: true}
		if !body.Clear {
			cfg = apprise.LoadConfig(kv)
			if url := strings.TrimSpace(body.URL); url != "" {
				cfg.URL = url
			}
			if body.Tag != nil {
				cfg.Tag = *body.Tag
			}
			if body.Enabled != nil {
				cfg.Enabled = *body.Enabled
			}
			if body.UrgentOnly != nil {
				cfg.UrgentOnly = *body.UrgentOnly
			}
		}
		if err := apprise.SaveConfig(kv, cfg); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_input", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})))
	mux.Handle("POST /api/settings/apprise/test", auth.RequireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := apprise.SendTest(kv); err != nil {
			writeError(w, http.StatusBadRequest, "apprise_test_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})))
}
