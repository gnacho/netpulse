// settings_wan_test.go — contrato de GET/PUT /api/settings/wan (issue #2371):
// nombre del ISP y tipo de conexión declarados por el admin.
package httpapi_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// wanIdentityRequest hace una petición con body JSON + cookie de sesión.
func wanIdentityRequest(t *testing.T, method, base, path, cookie, body string) (*http.Response, map[string]any) {
	t.Helper()
	var req *http.Request
	if body != "" {
		req, _ = http.NewRequest(method, base+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req, _ = http.NewRequest(method, base+path, nil)
	}
	if cookie != "" {
		req.Header.Set("Cookie", "session="+cookie)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	var parsed map[string]any
	raw, _ := io.ReadAll(res.Body)
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &parsed)
	}
	return res, parsed
}

// TestWanIdentityDefaultEmpty: sin configurar, GET devuelve cadenas vacías.
func TestWanIdentityDefaultEmpty(t *testing.T) {
	srv := makeTestServer(t)
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")
	if cookie == "" {
		t.Fatal("login no devolvió cookie")
	}
	res, body := wanIdentityRequest(t, "GET", srv.URL, "/api/settings/wan", cookie, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET: status %d, esperado 200", res.StatusCode)
	}
	if body["isp"] != "" || body["connectionType"] != "" {
		t.Errorf("valores por defecto no vacíos: %v", body)
	}
}

// TestWanIdentityRoundtrip: PUT válido guarda y GET lo devuelve.
func TestWanIdentityRoundtrip(t *testing.T) {
	srv := makeTestServer(t)
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")
	if cookie == "" {
		t.Fatal("login no devolvió cookie")
	}
	res, body := wanIdentityRequest(t, "PUT", srv.URL, "/api/settings/wan", cookie, `{"isp":"Digi","connectionType":"fiber"}`)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("PUT: status %d, esperado 200 (%v)", res.StatusCode, body)
	}
	if body["isp"] != "Digi" || body["connectionType"] != "fiber" {
		t.Errorf("PUT echo incorrecto: %v", body)
	}
	res, body = wanIdentityRequest(t, "GET", srv.URL, "/api/settings/wan", cookie, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET tras PUT: status %d, esperado 200", res.StatusCode)
	}
	if body["isp"] != "Digi" || body["connectionType"] != "fiber" {
		t.Errorf("GET tras PUT: %v, esperado isp=Digi connectionType=fiber", body)
	}
}

// TestWanIdentityRejectsUnknownConnectionType: un tipo fuera del conjunto
// cerrado se rechaza en la frontera y no se guarda nada.
func TestWanIdentityRejectsUnknownConnectionType(t *testing.T) {
	srv := makeTestServer(t)
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")
	if cookie == "" {
		t.Fatal("login no devolvió cookie")
	}
	res, body := wanIdentityRequest(t, "PUT", srv.URL, "/api/settings/wan", cookie, `{"isp":"Digi","connectionType":"dialup"}`)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("PUT tipo desconocido: status %d, esperado 400 (%v)", res.StatusCode, body)
	}
	res, body = wanIdentityRequest(t, "PUT", srv.URL, "/api/settings/wan", cookie, `{"isp":"Digi","connectionType":""}`)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("PUT solo isp: status %d, esperado 200 (%v)", res.StatusCode, body)
	}
	if body["isp"] != "Digi" || body["connectionType"] != "" {
		t.Errorf("PUT solo isp: echo incorrecto %v", body)
	}
}

// TestWanIdentityEmptyRejected: PUT con ambos campos vacíos → 400.
func TestWanIdentityEmptyRejected(t *testing.T) {
	srv := makeTestServer(t)
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")
	if cookie == "" {
		t.Fatal("login no devolvió cookie")
	}
	for _, body := range []string{`{}`, `{"isp":"","connectionType":""}`, `not-json`} {
		res, _ := wanIdentityRequest(t, "PUT", srv.URL, "/api/settings/wan", cookie, body)
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("PUT %s: status %d, esperado 400", body, res.StatusCode)
		}
	}
}

// TestWanIdentityRequiresAuth: sin sesión → 401.
func TestWanIdentityRequiresAuth(t *testing.T) {
	srv := makeTestServer(t)
	res, _ := wanIdentityRequest(t, "GET", srv.URL, "/api/settings/wan", "", "")
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("GET sin auth: status %d, esperado 401", res.StatusCode)
	}
	res, _ = wanIdentityRequest(t, "PUT", srv.URL, "/api/settings/wan", "", `{"isp":"Digi","connectionType":"fiber"}`)
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("PUT sin auth: status %d, esperado 401", res.StatusCode)
	}
}
