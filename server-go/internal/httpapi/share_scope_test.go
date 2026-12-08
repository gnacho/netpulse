package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// #2266 fase 2: un enlace con alcance "unit" solo ve su unidad. El resto de
// rutas agregadas quedan fuera de la lista blanca y las peticiones de escritura
// siguen siendo 403.
func createScopedShare(t *testing.T, srv *testServer, kind, id string) string {
	t.Helper()
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")
	body := fmt.Sprintf(`{"hours":24,"scopeKind":%q,"scopeId":%q}`, kind, id)
	req, _ := http.NewRequest("POST", srv.URL+"/api/share", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "session="+cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("create scoped share: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create scoped share: got %d want 201", res.StatusCode)
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out.Token
}

func TestShareUnitScope(t *testing.T) {
	srv := makeShareTestServer(t)
	for _, slug := range []string{"rtA", "rtB"} {
		if _, err := srv.db.Exec("INSERT INTO kv (key, value) VALUES (?, ?)", "agent.token."+slug, "h"); err != nil {
			t.Fatalf("seed %s: %v", slug, err)
		}
	}
	token := createScopedShare(t, srv, "unit", "rtA")

	t.Run("lista solo su unidad", func(t *testing.T) {
		res := shareReq(t, srv.URL, http.MethodGet, "/api/routers", token)
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("routers: got %d want 200", res.StatusCode)
		}
		var out struct {
			Routers []struct {
				ID string `json:"id"`
			} `json:"routers"`
		}
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		for _, rt := range out.Routers {
			if rt.ID != "rtA" {
				t.Fatalf("el enlace de rtA devolvio %q", rt.ID)
			}
		}
	})

	t.Run("detalle de otra unidad 403", func(t *testing.T) {
		res := shareReq(t, srv.URL, http.MethodGet, "/api/routers/rtB", token)
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Fatalf("detalle de rtB: got %d want 403", res.StatusCode)
		}
	})

	t.Run("dispositivos de otra unidad 403", func(t *testing.T) {
		res := shareReq(t, srv.URL, http.MethodGet, "/api/devices?routerId=rtB", token)
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Fatalf("devices de rtB: got %d want 403", res.StatusCode)
		}
	})

	t.Run("agregados fuera", func(t *testing.T) {
		for _, path := range []string{"/api/overview", "/api/topology", "/api/alerts", "/api/agents"} {
			res := shareReq(t, srv.URL, http.MethodGet, path, token)
			res.Body.Close()
			if res.StatusCode != http.StatusForbidden {
				t.Fatalf("%s: got %d want 403", path, res.StatusCode)
			}
		}
	})

	t.Run("escritura sigue prohibida", func(t *testing.T) {
		req, _ := http.NewRequest("POST", srv.URL+"/api/alerts/read", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("post: %v", err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Fatalf("POST: got %d want 403", res.StatusCode)
		}
	})
}

func TestShareUnitScopeRequiresEnrolledUnit(t *testing.T) {
	srv := makeShareTestServer(t)
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")
	req, _ := http.NewRequest("POST", srv.URL+"/api/share",
		strings.NewReader(`{"hours":24,"scopeKind":"unit","scopeId":"nope"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "session="+cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("unidad inexistente: got %d want 400", res.StatusCode)
	}
}
