// share_test.go — tests de seguridad de los enlaces compartidos de solo
// lectura (issue #2266): lista blanca de rutas, caducidad, revocación,
// single-use y contador de usos, contra una DB temporal.
package httpapi_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/adapters"
	"github.com/gnacho/netpulse/server-go/internal/apitoken"
	"github.com/gnacho/netpulse/server-go/internal/auth"
	"github.com/gnacho/netpulse/server-go/internal/channelplan"
	"github.com/gnacho/netpulse/server-go/internal/config"
	"github.com/gnacho/netpulse/server-go/internal/configbackup"
	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/enroll"
	"github.com/gnacho/netpulse/server-go/internal/httpapi"
	"github.com/gnacho/netpulse/server-go/internal/orchestr"
	"github.com/gnacho/netpulse/server-go/internal/sharelink"
	"github.com/gnacho/netpulse/server-go/internal/sse"
)

func makeShareTestServer(t *testing.T) *testServer {
	t.Helper()
	dataDir := t.TempDir()
	cfg, err := config.Load(map[string]string{
		"AUTH_USER": "admin", "AUTH_PASS": "test123456",
		"DEMO_MODE": "0", "DATA_DIR": dataDir, "NODE_ENV": "test",
	}, dataDir)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	d, err := db.Open(dataDir)
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	secret, err := auth.EnsureSessionSecret(d, cfg)
	if err != nil {
		t.Fatalf("secret: %v", err)
	}
	if err := auth.EnsureUsers(d, cfg); err != nil {
		t.Fatalf("users: %v", err)
	}
	if err := apitoken.EnsureSchema(d); err != nil {
		t.Fatalf("api_tokens schema: %v", err)
	}
	if err := sharelink.EnsureSchema(d); err != nil {
		t.Fatalf("share_links schema: %v", err)
	}
	tokenStore := apitoken.NewStore(d, secret)
	shareStore := sharelink.NewStore(d, secret)
	if err := enroll.EnsureSchema(d); err != nil {
		t.Fatalf("enroll schema: %v", err)
	}
	enrollStore := enroll.NewStore(d, secret)
	configBackup, err := configbackup.NewStore(d)
	if err != nil {
		t.Fatalf("config backup store: %v", err)
	}
	handler := httpapi.NewHandler(httpapi.Deps{
		Config: cfg, DB: d, Adapter: adapters.NewDemo(), Hub: sse.NewHub(d, cfg.MaxSSEClients, func() any { return nil }),
		Secret: secret, Started: time.Now(), TokenStore: tokenStore, ShareStore: shareStore, EnrollStore: enrollStore,
		ConfigBackup: configBackup, Orchestr: orchestr.New(d), Agents: adapters.NewAgentRegistry(0),
		ChannelPlan: channelplan.NewStore(d.DB),
	})
	srv := httptest.NewServer(handler)
	t.Cleanup(func() { srv.Close(); d.Close() })
	return &testServer{Server: srv, db: d, secret: secret}
}

func createShare(t *testing.T, srv *testServer, hours int, singleUse bool) (id, token string) {
	t.Helper()
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")
	req, _ := http.NewRequest("POST", srv.URL+"/api/share",
		strings.NewReader(fmt.Sprintf(`{"hours":%d,"singleUse":%v}`, hours, singleUse)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "session="+cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("create share: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("create share: got %d want 201 (%s)", res.StatusCode, b)
	}
	var out struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatalf("decode share: %v", err)
	}
	return out.ID, out.Token
}

func shareReq(t *testing.T, base, method, path, token string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, base+path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	return res
}

func TestShareOverview200(t *testing.T) {
	srv := makeShareTestServer(t)
	_, token := createShare(t, srv, 24, false)
	res := shareReq(t, srv.URL, http.MethodGet, "/api/overview", token)
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("share GET /api/overview: got %d want 200", res.StatusCode)
	}
}

func TestSharePostForbidden(t *testing.T) {
	srv := makeShareTestServer(t)
	_, token := createShare(t, srv, 24, false)
	res := shareReq(t, srv.URL, http.MethodPost, "/api/alerts/read", token)
	body := readJSON(t, res)
	if res.StatusCode != http.StatusForbidden || body["error"] != "forbidden_share_scope" {
		t.Fatalf("share POST /api/alerts/read: got %d %v", res.StatusCode, body)
	}
}

func TestShareSettingsForbidden(t *testing.T) {
	srv := makeShareTestServer(t)
	_, token := createShare(t, srv, 24, false)
	for _, path := range []string{"/api/settings", "/api/users", "/api/apitokens", "/api/share"} {
		res := shareReq(t, srv.URL, http.MethodGet, path, token)
		body := readJSON(t, res)
		if res.StatusCode != http.StatusForbidden || body["error"] != "forbidden_share_scope" {
			t.Fatalf("share GET %s: got %d %v", path, res.StatusCode, body)
		}
	}
}

func TestShareExpired401(t *testing.T) {
	srv := makeShareTestServer(t)
	id, token := createShare(t, srv, 1, false)
	if _, err := srv.db.Exec("UPDATE share_links SET expires_at = 1 WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	res := shareReq(t, srv.URL, http.MethodGet, "/api/overview", token)
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired share: got %d want 401", res.StatusCode)
	}
}

func TestShareRevoked401(t *testing.T) {
	srv := makeShareTestServer(t)
	id, token := createShare(t, srv, 24, false)
	if _, err := srv.db.Exec("UPDATE share_links SET revoked_at = ? WHERE id = ?", db.NowMS(), id); err != nil {
		t.Fatal(err)
	}
	res := shareReq(t, srv.URL, http.MethodGet, "/api/overview", token)
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked share: got %d want 401", res.StatusCode)
	}
}

// #2266: single use real. El enlace se canjea una vez por una sesion de solo
// lectura; la sesion vale para las siguientes peticiones (con lista blanca) y
// el enlace gastado ya no canjea ni sirve como bearer. Uno reutilizable no se
// consume en el canje.
func TestShareSingleUseRedeemFlow(t *testing.T) {
	srv := makeShareTestServer(t)
	_, token := createShare(t, srv, 24, true)
	redeem := func(tok string) (*http.Response, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest("POST", srv.URL+"/api/share/redeem", strings.NewReader(fmt.Sprintf(`{"token":%q}`, tok)))
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("redeem: %v", err)
		}
		return res, readJSON(t, res)
	}
	res, body := redeem(token)
	if res.StatusCode != http.StatusOK || body["singleUse"] != true || body["session"] == "" {
		t.Fatalf("canje: %d %v", res.StatusCode, body)
	}
	session, _ := body["session"].(string)
	for i := 0; i < 2; i++ {
		r := shareReq(t, srv.URL, http.MethodGet, "/api/overview", session)
		r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("sesion uso %d: got %d want 200", i, r.StatusCode)
		}
	}
	r := shareReq(t, srv.URL, http.MethodPost, "/api/alerts/read", session)
	r.Body.Close()
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("sesion POST: got %d want 403", r.StatusCode)
	}
	res2, body2 := redeem(token)
	if res2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("segundo canje: %d %v, esperaba 401", res2.StatusCode, body2)
	}
	rl := shareReq(t, srv.URL, http.MethodGet, "/api/overview", token)
	rl.Body.Close()
	if rl.StatusCode != http.StatusUnauthorized {
		t.Fatalf("enlace gastado como bearer: got %d want 401", rl.StatusCode)
	}

	_, reusable := createShare(t, srv, 24, false)
	res4, body4 := redeem(reusable)
	if res4.StatusCode != http.StatusOK || body4["singleUse"] != false {
		t.Fatalf("canje reutilizable: %d %v", res4.StatusCode, body4)
	}
	rr := shareReq(t, srv.URL, http.MethodGet, "/api/overview", reusable)
	rr.Body.Close()
	if rr.StatusCode != http.StatusOK {
		t.Fatalf("reutilizable tras canje: got %d want 200", rr.StatusCode)
	}
}

func TestShareBogus401(t *testing.T) {
	srv := makeShareTestServer(t)
	res := shareReq(t, srv.URL, http.MethodGet, "/api/overview", "sl_bogus")
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bogus share: got %d want 401", res.StatusCode)
	}
}

func TestShareNoToken401(t *testing.T) {
	srv := makeShareTestServer(t)
	res := shareReq(t, srv.URL, http.MethodGet, "/api/overview", "")
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: got %d want 401", res.StatusCode)
	}
}

func TestShareUsesIncrement(t *testing.T) {
	srv := makeShareTestServer(t)
	id, token := createShare(t, srv, 24, false)
	for i := 0; i < 2; i++ {
		res := shareReq(t, srv.URL, http.MethodGet, "/api/overview", token)
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("access %d: got %d want 200", i, res.StatusCode)
		}
	}
	var uses int
	var lastUsedAt int64
	if err := srv.db.QueryRow("SELECT uses, last_used_at FROM share_links WHERE id = ?", id).Scan(&uses, &lastUsedAt); err != nil {
		t.Fatal(err)
	}
	if uses != 2 {
		t.Fatalf("uses: got %d want 2", uses)
	}
	if lastUsedAt <= 0 {
		t.Fatalf("last_used_at: got %d want > 0", lastUsedAt)
	}
}
