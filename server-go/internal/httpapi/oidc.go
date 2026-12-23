package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/auth"
	"github.com/gnacho/netpulse/server-go/internal/config"
)

func (s *server) registerOIDC(mux *http.ServeMux) {
	client := auth.NewOIDCClient(s.cfg.OIDC)
	// Ventana propia: no bloquear el acceso local ni los retornos en curso.
	starts := newIPRateLimit(30, time.Minute)
	// No reenviar a la SPA el código de autorización, el error del proveedor ni el token.
	redirect := func(w http.ResponseWriter, r *http.Request, target string) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if target == "" {
			target = "/login?oidc=error"
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
	}
	mux.HandleFunc("GET /api/auth/oidc/login", func(w http.ResponseWriter, r *http.Request) {
		if ok, retry := starts.allow(auth.ClientIP(r)); !ok {
			w.Header().Set("Cache-Control", "no-store")
			seconds := strconv.Itoa(retry)
			w.Header().Set("Retry-After", seconds)
			http.Error(w, "Too many sign-in attempts. Try again in "+seconds+" seconds.", http.StatusTooManyRequests)
			return
		}
		redirect(w, r, client.Begin(w, r))
	})
	mux.HandleFunc("GET "+config.OIDCCallbackPath, func(w http.ResponseWriter, r *http.Request) {
		result := client.Complete(w, r, s.db, s.secret)
		if result == nil || result.SessionID == "" {
			redirect(w, r, "")
			return
		}
		s.setSessionCookie(w, r, result)
		redirect(w, r, "/")
	})
}
