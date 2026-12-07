package httpapi_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// El token del agente se guarda como sha256 hex en kv (agent.token.<slug>).
func agentTokenHash(t *testing.T, srv *testServer, slug string) string {
	t.Helper()
	var v string
	if err := srv.db.QueryRow("SELECT value FROM kv WHERE key = ?", "agent.token."+slug).Scan(&v); err != nil {
		t.Fatalf("token kv: %v", err)
	}
	return v
}

func TestEnrollCodeRoundtrip(t *testing.T) {
	srv := makeShareTestServer(t)
	// Un agente enrolado previamente: basta con su token en kv.
	if _, err := srv.db.Exec("INSERT INTO kv (key, value) VALUES (?, ?)", "agent.token.rt9", "oldhash"); err != nil {
		t.Fatalf("seed token: %v", err)
	}
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")

	req, _ := http.NewRequest("POST", srv.URL+"/api/agents/rt9/enroll-code", nil)
	req.Header.Set("Cookie", "session="+cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("create code: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create code: got %d want 201", res.StatusCode)
	}
	var created struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(res.Body).Decode(&created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(created.Code) != 8 {
		t.Fatalf("codigo %q, esperaba 8 caracteres", created.Code)
	}

	redeem := func(code string) (*http.Response, map[string]any) {
		body := fmt.Sprintf(`{"code":%q}`, code)
		r, _ := http.NewRequest("POST", srv.URL+"/api/agents/enroll", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		rr, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatalf("redeem: %v", err)
		}
		var out map[string]any
		_ = json.NewDecoder(rr.Body).Decode(&out)
		rr.Body.Close()
		return rr, out
	}

	res1, out := redeem(created.Code)
	if res1.StatusCode != http.StatusOK {
		t.Fatalf("primer canje: got %d want 200 (%v)", res1.StatusCode, out)
	}
	if out["slug"] != "rt9" {
		t.Fatalf("slug = %v", out["slug"])
	}
	token, _ := out["token"].(string)
	if token == "" {
		t.Fatal("el canje debe devolver token")
	}
	sum := sha256.Sum256([]byte(token))
	if got := agentTokenHash(t, srv, "rt9"); got != hex.EncodeToString(sum[:]) {
		t.Fatal("el token devuelto no es el que quedo guardado (no hubo rotacion)")
	}

	res2, _ := redeem(created.Code)
	if res2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("segundo canje: got %d want 401", res2.StatusCode)
	}
	res3, _ := redeem("ZZZZZZZZ")
	if res3.StatusCode != http.StatusUnauthorized {
		t.Fatalf("codigo inventado: got %d want 401", res3.StatusCode)
	}
}

func TestEnrollCodeUnknownSlug(t *testing.T) {
	srv := makeShareTestServer(t)
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")
	req, _ := http.NewRequest("POST", srv.URL+"/api/agents/nope/enroll-code", nil)
	req.Header.Set("Cookie", "session="+cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("slug inexistente: got %d want 404", res.StatusCode)
	}
}
