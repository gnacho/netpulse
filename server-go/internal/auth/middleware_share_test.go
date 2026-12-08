package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSharePathAllowlist(t *testing.T) {
	for _, tc := range []struct {
		path   string
		method string
		want   bool
	}{
		{"/api/overview", http.MethodGet, true},
		{"/api/routers", http.MethodGet, true},
		{"/api/routers/flint2", http.MethodGet, true},
		{"/api/routers/flint2/ports/lan1/series", http.MethodGet, false},
		{"/api/agents", http.MethodGet, true},
		{"/api/agents/x/stream", http.MethodGet, false},
		{"/api/devices", http.MethodGet, true},
		{"/api/topology", http.MethodGet, true},
		{"/api/alerts", http.MethodGet, true},
		{"/api/health", http.MethodGet, true},
		{"/api/auth/me", http.MethodGet, true},
		{"/api/settings", http.MethodGet, false},
		{"/api/users", http.MethodGet, false},
		{"/api/share", http.MethodGet, false},
		{"/api/config-backup", http.MethodGet, false},
		{"/api/overview", http.MethodPost, false},
		{"/api/alerts/read", http.MethodPost, false},
		{"/api/overview", http.MethodOptions, true},
	} {
		if got := sharePathAllowed(tc.path, tc.method, "fleet", ""); got != tc.want {
			t.Errorf("sharePathAllowed(%q, %s) = %v, want %v", tc.path, tc.method, got, tc.want)
		}
	}
}

type fakeShareValidator struct {
	user   *User
	linkID string
}

func (f fakeShareValidator) ValidateBearer(string) (*User, string) { return nil, "" }
func (f fakeShareValidator) ShareGrant(string) (string, string) {
	return "fleet", ""
}

func (f fakeShareValidator) ValidateShareBearer(string) (*User, string) {
	return f.user, f.linkID
}

func TestShareRequireAuthFallback(t *testing.T) {
	shareUser := &User{ID: 0, Username: "share", Role: "user"}

	// GET permitido: contexto marcado con share + linkID.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
	req.Header.Set("Authorization", "Bearer sl_test")
	h := RequireAuth(nil, "secret", fakeShareValidator{user: shareUser, linkID: "l1"},
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !ShareTokenFromContext(r.Context()) {
				t.Error("ctxShareToken no marcado")
			}
			if ShareLinkIDFromContext(r.Context()) != "l1" {
				t.Error("ctxShareLinkID no marcado")
			}
			w.WriteHeader(http.StatusOK)
		}))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/overview: got %d want 200", rec.Code)
	}

	// GET fuera de la lista blanca → 403 forbidden_share_scope.
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/settings", nil)
	req2.Header.Set("Authorization", "Bearer sl_test")
	h2 := RequireAuth(nil, "secret", fakeShareValidator{user: shareUser, linkID: "l1"},
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	h2.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("GET /api/settings: got %d want 403", rec2.Code)
	}

	// POST aunque la ruta esté permitida → 403 (solo lectura).
	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodPost, "/api/overview", nil)
	req3.Header.Set("Authorization", "Bearer sl_test")
	h3 := RequireAuth(nil, "secret", fakeShareValidator{user: shareUser, linkID: "l1"},
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }))
	h3.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusForbidden {
		t.Fatalf("POST /api/overview: got %d want 403", rec3.Code)
	}
}
