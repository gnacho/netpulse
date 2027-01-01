package httpapi_test

// GHSA-p8xw-966j-6g4v: un enlace compartido (o un usuario normal) podía fijar
// la URL base de los agentes con el Host de GET /api/agents, y ese valor
// acababa sin escapar en el script que el servidor ejecuta como root por SSH.
// Regresión: solo un administrador fija agents.baseurl, y un Host con
// metacaracteres de shell no se guarda.

import (
	"net/http"
	"testing"
)

const injectedHost = "x.$(touch$IFS$9pwned).y:80"

func storedAgentBaseURL(t *testing.T, srv *testServer) string {
	t.Helper()
	var v string
	if err := srv.db.QueryRow("SELECT value FROM kv WHERE key = 'agents.baseurl'").Scan(&v); err != nil {
		return "" // no row
	}
	return v
}

func TestShareLinkCannotSetAgentBaseURL(t *testing.T) {
	srv := makeShareTestServer(t)
	_, token := createShare(t, srv, 24, false)

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/agents", nil)
	req.Host = injectedHost
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/agents: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/agents con el enlace: got %d want 200", res.StatusCode)
	}
	if got := storedAgentBaseURL(t, srv); got != "" {
		t.Fatalf("el enlace compartido fijó agents.baseurl = %q", got)
	}
}

func TestAdminCraftedHostIsNotStored(t *testing.T) {
	srv := makeShareTestServer(t)
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/agents", nil)
	req.Host = injectedHost
	req.Header.Set("Cookie", "session="+cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/agents: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/agents admin: got %d want 200", res.StatusCode)
	}
	if got := storedAgentBaseURL(t, srv); got != "" {
		t.Fatalf("un Host con metacaracteres no debe guardarse, guardó %q", got)
	}
}

func TestAdminRequestSeedsAgentBaseURL(t *testing.T) {
	srv := makeShareTestServer(t)
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/agents", nil)
	req.Host = "192.168.1.226:8443"
	req.Header.Set("Cookie", "session="+cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/agents: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/agents admin: got %d want 200", res.StatusCode)
	}
	if got := storedAgentBaseURL(t, srv); got != "http://192.168.1.226:8443" {
		t.Fatalf("agents.baseurl = %q, want http://192.168.1.226:8443", got)
	}
}
