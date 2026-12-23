package httpapi_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/coreos/go-oidc/v3/oidc/oidctest"
	"golang.org/x/oauth2"

	"github.com/gnacho/netpulse/server-go/internal/adapters"
	"github.com/gnacho/netpulse/server-go/internal/apitoken"
	"github.com/gnacho/netpulse/server-go/internal/auth"
	"github.com/gnacho/netpulse/server-go/internal/config"
	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/httpapi"
	"github.com/gnacho/netpulse/server-go/internal/push"
	"github.com/gnacho/netpulse/server-go/internal/sse"
	"github.com/gnacho/netpulse/server-go/internal/tlsmode"
)

func TestOIDCDisabled(t *testing.T) {
	srv := makeTestServer(t)
	if body := readJSON(t, get(t, srv.URL, "/api/health", "")); body["oidcEnabled"] == true {
		t.Fatal("advertised OIDC without configuration")
	}
	for _, path := range []string{"/api/auth/oidc/login", "/api/auth/oidc/callback"} {
		res := get(t, srv.URL, path, "")
		res.Body.Close()
		if res.StatusCode != 404 {
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
	}
}

func TestOIDCStartupRevokesInactiveAccounts(t *testing.T) {
	for _, next := range []string{"", "https://replacement.example"} {
		t.Run("issuer="+next, func(t *testing.T) {
			srv := makeTestServer(t)
			d := srv.db
			if _, err := d.Exec(`INSERT INTO users (username, pass_hash, role, created_at)
				VALUES ('operator', '', 'admin', 0)`); err != nil {
				t.Fatal(err)
			}
			const issuer = "https://login.example"
			if _, err := d.Exec(`INSERT INTO oidc_identities (user_id, issuer, subject) VALUES (2, ?, 'sub')`, issuer); err != nil {
				t.Fatal(err)
			}
			store := apitoken.NewStore(d, srv.secret)
			type access struct {
				cookie, token, endpoint string
				id                      int64
			}
			issue := func(id int64) access {
				t.Helper()
				_, token, err := store.Create("test", apitoken.ScopeAdmin, id, 0)
				if err != nil {
					t.Fatal(err)
				}
				endpoint := "https://push.example/" + strconv.FormatInt(id, 10)
				if _, err := push.UpsertSubscription(d, push.Subscription{UserID: id, Endpoint: endpoint}); err != nil {
					t.Fatal(err)
				}
				return access{auth.SignSessionID(srv.secret, auth.CreateSession(d, "", id)), token, endpoint, id}
			}
			local, managed := issue(1), issue(2)
			check := func(a access, want int) {
				t.Helper()
				res := get(t, srv.URL, "/api/users", a.cookie)
				res.Body.Close()
				req, err := http.NewRequest("GET", srv.URL+"/api/users", nil)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Authorization", "Bearer "+a.token)
				bearer, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				bearer.Body.Close()
				_, subscribed, err := push.SubscriptionForUser(d, a.endpoint, a.id)
				if err != nil || res.StatusCode != want || bearer.StatusCode != want ||
					(store.Validate(a.token) != nil) != (want == 200) || subscribed != (want == 200) {
					t.Fatalf("user %d: session %d, bearer %d, push %t, want %d: %v", a.id, res.StatusCode, bearer.StatusCode, subscribed, want, err)
				}
			}
			start := func(active string) {
				t.Helper()
				cfg := &config.Config{}
				if active != "" {
					cfg.OIDC = &config.OIDC{Issuer: active}
				}
				if err := auth.EnsureUsers(d, cfg); err != nil {
					t.Fatal(err)
				}
			}
			start(issuer)
			check(managed, 200)
			start(next)
			check(managed, 401)
			check(local, 200)
			start(issuer)
			check(managed, 401)
			if user := auth.GetUserByID(d, managed.id); user == nil || !user.OIDC || user.Role != "admin" {
				t.Fatalf("lost account or role: %v", user)
			}
		})
	}
}

func TestOIDCLogin(t *testing.T) {
	const origin = "https://net.example.org"
	const callback = "/api/auth/oidc/callback"
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	provider := &oidctest.Server{
		Algorithms: []string{oidc.ES256},
		PublicKeys: []oidctest.PublicKey{{PublicKey: key.Public(), KeyID: "key", Algorithm: oidc.ES256}},
	}
	mux := http.NewServeMux()
	mux.Handle("/", provider)
	issuer := httptest.NewServer(mux)
	defer issuer.Close()
	provider.SetIssuer(issuer.URL)
	var exchanges atomic.Int32
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		exchanges.Add(1)
		client, secret, _ := r.BasicAuth()
		// El código de prueba incluye el caso, el nonce y el desafío PKCE.
		code := strings.Split(r.FormValue("code"), ".")
		if client != "netpulse" || secret != "test-client-secret" || r.FormValue("redirect_uri") != origin+callback ||
			len(code) != 3 || oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) != code[2] {
			t.Error("invalid client authentication, redirect or PKCE verifier")
			w.WriteHeader(400)
			return
		}
		claims := map[string]any{
			"iss": issuer.URL, "aud": client, "nonce": code[1], "sub": "known-subject",
			"iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(),
			"preferred_username": "reader", "role": "admin", "groups": []string{"admins"},
			"membership": []string{"unrelated", "readers"},
		}
		signer := key
		switch code[0] {
		case "nonce":
			claims["nonce"] = "wrong"
		case "issuer":
			claims["iss"] = "https://other.example.org"
		case "audience":
			claims["aud"] = "other"
		case "azp":
			claims["azp"] = "other"
		case "missing":
			delete(claims, "membership")
		case "malformed":
			claims["membership"] = []any{"readers", 42}
		case "overage":
			delete(claims, "membership")
			claims["_claim_names"] = map[string]string{"membership": "src1"}
		case "null":
			claims["membership"] = nil
		case "null-element":
			claims["membership"] = []any{"readers", nil}
		case "empty":
			claims["membership"] = []string{}
		case "forbidden":
			claims["membership"] = []string{"Readers", "readers-extra", "operators"}
		case "empty-sub":
			claims["sub"] = ""
		case "collision":
			claims["sub"] = "other-subject"
			claims["preferred_username"] = "admin"
		case "first-admin":
			claims["sub"] = "operator-subject"
			claims["preferred_username"] = "operator"
			claims["membership"] = []string{"admins"}
		case "operator-without-admin-group":
			claims["sub"] = "operator-subject"
		case "added-admin-group":
			claims["preferred_username"] = "changed"
			claims["membership"] = []string{"operators", "readers"}
		case "single":
			claims["membership"] = "readers"
		case "expired":
			claims["exp"] = time.Now().Add(-time.Minute).Unix()
		case "signature":
			signer, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		}
		raw, _ := json.Marshal(claims)
		id := oidctest.SignIDToken(signer, "key", oidc.ES256, string(raw))
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"access_token": "not-for-the-browser", "token_type": "Bearer", "id_token": id})
	})

	root := t.TempDir()
	cfg, err := config.Load(map[string]string{
		"AUTH_PASS": "test123456", "NETPULSE_PUBLIC_URL": origin + "/", "OIDC_ISSUER_URL": issuer.URL,
		"OIDC_CLIENT_ID": "netpulse", "OIDC_CLIENT_SECRET": "test-client-secret",
		"OIDC_ALLOWED_GROUPS": "readers,admins", "OIDC_ADMIN_GROUPS": "admins,operators",
		"OIDC_GROUPS_CLAIM": "membership", "OIDC_SCOPES": "openid profile membership",
	}, root)
	if err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := auth.EnsureUsers(d, cfg); err != nil {
		t.Fatal(err)
	}
	if err := apitoken.EnsureSchema(d); err != nil {
		t.Fatal(err)
	}
	secret := rand.Text()
	deps := httpapi.Deps{
		Config: cfg, DB: d, Secret: secret, Adapter: adapters.NewDemo(),
		Hub: sse.NewHub(d, 10, func() any { return nil }),
		TLS: tlsmode.New(tlsmode.Options{DB: d, DataDir: root, Port: 3443}),
	}
	h := httpapi.NewHandler(deps)
	do := func(method, path string, cookies ...*http.Cookie) *http.Response {
		r := httptest.NewRequest(method, origin+path, nil)
		for _, cookie := range cookies {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Result()
	}
	if health := readJSON(t, do("GET", "/api/health")); health["oidcEnabled"] != true {
		t.Fatal("OIDC not advertised")
	}
	begin := func(t *testing.T, scenario string) (*http.Cookie, string) {
		t.Helper()
		res := do("GET", "/api/auth/oidc/login")
		loc, err := res.Location()
		if err != nil || res.StatusCode != 303 || loc.Scheme+"://"+loc.Host+loc.Path != issuer.URL+"/auth" || len(res.Cookies()) != 1 {
			t.Fatalf("bad authorization redirect: %v", loc)
		}
		cookie := res.Cookies()[0]
		q := loc.Query()
		if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.MaxAge <= 0 ||
			q.Get("state") == "" || q.Get("nonce") == "" || q.Get("code_challenge_method") != "S256" ||
			q.Get("redirect_uri") != origin+callback || q.Get("response_type") != "code" || q.Get("scope") != "openid profile membership" || q.Has("client_secret") {
			t.Fatal("missing OIDC request protections")
		}
		code := scenario + "." + q.Get("nonce") + "." + q.Get("code_challenge")
		return cookie, callback + "?state=" + url.QueryEscape(q.Get("state")) + "&code=" + url.QueryEscape(code)
	}
	denied := func(t *testing.T, res *http.Response) {
		t.Helper()
		if res.StatusCode != 303 || res.Header.Get("Location") != "/login?oidc=error" || res.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected failure response: %d %s", res.StatusCode, res.Header.Get("Location"))
		}
		for _, c := range res.Cookies() {
			if c.MaxAge >= 0 {
				t.Fatalf("issued %s on failure", c.Name)
			}
		}
	}
	first, path := begin(t, "ok")
	other, _ := begin(t, "ok")
	denied(t, do("GET", path))
	denied(t, do("GET", path, other))
	denied(t, do("GET", path+"&error=access_denied", first))
	denied(t, do("GET", path, first))
	if exchanges.Load() != 0 {
		t.Fatal("sent an unbound, rejected or replayed code to the provider")
	}
	for _, scenario := range []string{"nonce", "issuer", "audience", "azp", "empty-sub", "expired", "signature", "missing", "malformed", "forbidden"} {
		t.Run(scenario, func(t *testing.T) {
			cookie, path := begin(t, scenario)
			denied(t, do("GET", path, cookie))
		})
	}
	if n, err := auth.CountUsers(d); err != nil || n != 1 {
		t.Fatalf("rejected claims provisioned an account: %d, %v", n, err)
	}
	old := &http.Cookie{Name: auth.SecureSessionCookie, Value: auth.SignSessionID(secret, auth.CreateSession(d, "", 1))}
	cookie, path := begin(t, "ok")
	res := do("GET", path, cookie, old)
	if res.StatusCode != 303 || res.Header.Get("Location") != "/" || res.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("unexpected login response: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	var session *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == auth.SecureSessionCookie {
			session = c
		}
	}
	if session == nil || !session.HttpOnly || !session.Secure || do("GET", "/api/auth/me", old).StatusCode != 401 {
		t.Fatal("did not rotate session")
	}
	if me := readJSON(t, do("GET", "/api/auth/me", session)); me["user"] != "reader" || me["role"] != "user" || me["oidc"] != true {
		t.Fatalf("wrong local identity: %v", me)
	}
	denied(t, do("GET", path, cookie))
	if do("POST", "/api/auth/logout", session).StatusCode != 204 || do("GET", "/api/auth/me", session).StatusCode != 401 {
		t.Fatal("local logout failed")
	}
	login := func(scenario string) *http.Cookie {
		t.Helper()
		binding, path := begin(t, scenario)
		res := do("GET", path, binding)
		for _, c := range res.Cookies() {
			if c.Name == auth.SecureSessionCookie {
				return c
			}
		}
		t.Fatalf("%s: no session issued", scenario)
		return nil
	}
	collision := login("collision")
	if me := readJSON(t, do("GET", "/api/auth/me", collision)); me["user"] == "admin" || me["role"] != "user" {
		t.Fatalf("linked to a local admin by username: %v", me)
	}
	if auth.HandleLogin(d, secret, httptest.NewRequest("POST", origin+"/api/auth/login", nil), "admin", "test123456") == nil {
		t.Fatal("local admin login stopped working")
	}
	reader := login("added-admin-group")
	if me := readJSON(t, do("GET", "/api/auth/me", reader)); me["user"] != "reader" || me["role"] != "user" {
		t.Fatalf("provider changed an existing account: %v", me)
	}
	admin := login("first-admin")
	if do("GET", "/api/users", admin).StatusCode != 200 {
		t.Fatal("admin group did not grant the initial admin role")
	}
	admin = login("operator-without-admin-group")
	if res := do("GET", "/api/users", admin); res.StatusCode != 200 || len(readJSON(t, res)["users"].([]any)) != 4 {
		t.Fatal("loss of admin group changed the local role or reprovisioned the operator")
	}
	t.Run("HTTPS changes require a local admin", func(t *testing.T) {
		if do("GET", "/api/settings/https", admin).StatusCode != 200 {
			t.Fatal("OIDC admin cannot read HTTPS status")
		}
		for range 5 {
			res := do("POST", "/api/settings/https", admin)
			if res.StatusCode != 403 || readJSON(t, res)["error"] != "local_admin_required" {
				t.Fatal("OIDC admin entered password verification")
			}
		}
		if locked, _ := auth.LoginRateLimited(d, httptest.NewRequest("POST", origin+"/api/auth/login", nil)); locked {
			t.Fatal("OIDC admin locked out local sign-in")
		}
	})
	for _, path := range []string{"/api/auth/password", "/api/users/2/password"} {
		if res := do("PUT", path, admin); res.StatusCode != 403 || readJSON(t, res)["error"] != "oidc_managed" {
			t.Fatalf("OIDC account not protected on %s", path)
		}
	}
	if res := do("DELETE", "/api/users/1", admin); res.StatusCode != 400 || readJSON(t, res)["error"] != "last_admin" {
		t.Fatal("OIDC admin can remove the last local admin")
	}
	if res := do("PUT", "/api/users/1/role?role=user", admin); res.StatusCode != 400 || readJSON(t, res)["error"] != "last_admin" {
		t.Fatal("OIDC admin can demote the last local admin")
	}
	setRole := func(role string, current *http.Cookie) {
		t.Helper()
		if res := do("PUT", "/api/users/2/role?role="+role, admin); res.StatusCode != 204 {
			t.Fatalf("set role %s: %d", role, res.StatusCode)
		}
		if do("GET", "/api/auth/me", current).StatusCode != 401 {
			t.Fatal("local role change did not revoke the old session")
		}
	}
	setRole("admin", reader)
	reader = login("single")
	if do("GET", "/api/users", reader).StatusCode != 200 {
		t.Fatal("local promotion was lost on login without the admin group")
	}
	if res := do("PUT", "/api/users/2/role?role=user", reader); res.StatusCode != 400 || readJSON(t, res)["error"] != "cannot_change_self" {
		t.Fatal("OIDC admin can change their own role")
	}
	setRole("user", reader)
	reader = login("added-admin-group")
	if do("GET", "/api/users", reader).StatusCode != 403 {
		t.Fatal("provider admin group overrode a local demotion")
	}
	setRole("admin", reader)
	reader = login("ok")
	store := apitoken.NewStore(d, secret)
	_, raw, err := store.Create("old-token", apitoken.ScopeRead, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	subscribe := func(id int64) {
		t.Helper()
		_, err := push.UpsertSubscription(d, push.Subscription{UserID: id, Endpoint: "https://push.example/" + strconv.FormatInt(id, 10)})
		if err != nil {
			t.Fatal(err)
		}
	}
	subscribe(1)
	subscribe(2)
	for _, scenario := range []string{"missing", "overage", "malformed", "null", "null-element"} {
		t.Run("undetermined/"+scenario, func(t *testing.T) {
			binding, callback := begin(t, scenario)
			denied(t, do("GET", callback, binding, reader))
			_, subscribed, err := push.SubscriptionForUser(d, "https://push.example/2", 2)
			if err != nil || !subscribed || store.Validate(raw) == nil || do("GET", "/api/users", reader).StatusCode != 200 {
				t.Fatalf("undetermined groups revoked existing access: %v", err)
			}
		})
	}
	cookie, path = begin(t, "forbidden")
	denied(t, do("GET", path, cookie))
	if do("GET", "/api/auth/me", reader).StatusCode != 401 || store.Validate(raw) != nil {
		t.Fatal("group removal did not revoke existing credentials")
	}
	checkOnlyLocalPush := func() {
		t.Helper()
		subs, err := push.ListSubscriptions(d)
		if err != nil || len(subs) != 1 || subs[0].UserID != 1 {
			t.Fatalf("expected only the local subscription: %v, %v", subs, err)
		}
	}
	checkOnlyLocalPush()
	reader = login("ok")
	if do("GET", "/api/users", reader).StatusCode != 200 {
		t.Fatal("temporary loss of admission changed the locally assigned role")
	}
	cookie, path = begin(t, "empty")
	denied(t, do("GET", path, cookie))
	if do("GET", "/api/auth/me", reader).StatusCode != 401 {
		t.Fatal("an explicit empty group list must revoke access")
	}
	if do("GET", "/api/auth/me", collision).StatusCode != 200 {
		t.Fatal("group removal affected a different identity")
	}
	t.Run("delete revokes all access atomically", func(t *testing.T) {
		subscribe(2)
		user := login("ok")
		_, raw, err := store.Create("delete-me", apitoken.ScopeRead, 2, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Exec(`CREATE TRIGGER prevent_delete BEFORE DELETE ON users
			BEGIN SELECT RAISE(ABORT, 'blocked'); END`); err != nil {
			t.Fatal(err)
		}
		if do("DELETE", "/api/users/2", admin).StatusCode != 500 {
			t.Fatal("failed delete reported success")
		}
		subs, err := push.ListSubscriptions(d)
		if err != nil || len(subs) != 2 || store.Validate(raw) == nil || do("GET", "/api/auth/me", user).StatusCode != 200 {
			t.Fatal("failed delete left a partially revoked account")
		}
		if _, err := d.Exec("DROP TRIGGER prevent_delete"); err != nil {
			t.Fatal(err)
		}
		if do("DELETE", "/api/users/2", admin).StatusCode != 204 || store.Validate(raw) != nil || do("GET", "/api/auth/me", user).StatusCode != 401 {
			t.Fatal("deleted account retained access")
		}
		checkOnlyLocalPush()
	})
	t.Run("rate limit isolates IPs and permits pending callbacks", func(t *testing.T) {
		limited := httpapi.NewHandler(deps)
		start := func(addr string) *http.Response {
			r := httptest.NewRequest("GET", origin+"/api/auth/oidc/login", nil)
			r.RemoteAddr = addr
			w := httptest.NewRecorder()
			limited.ServeHTTP(w, r)
			return w.Result()
		}
		const addr = "192.0.2.2:4000"
		first := start(addr)
		for range 29 {
			if start(addr).StatusCode != 303 {
				t.Fatal("login blocked before the limit")
			}
		}
		res := start("192.0.2.2:5000")
		retry, err := strconv.Atoi(res.Header.Get("Retry-After"))
		if res.StatusCode != 429 || err != nil || retry < 1 || retry > 60 || len(res.Cookies()) != 0 {
			t.Fatalf("invalid rate limit response: %d, retry %d", res.StatusCode, retry)
		}
		if start("192.0.2.3:4000").StatusCode != 303 {
			t.Fatal("blocked unrelated client")
		}
		loc, err := first.Location()
		if err != nil {
			t.Fatal(err)
		}
		q := loc.Query()
		code := "collision." + q.Get("nonce") + "." + q.Get("code_challenge")
		r := httptest.NewRequest("GET", origin+callback+"?state="+q.Get("state")+"&code="+code, nil)
		r.RemoteAddr = addr
		r.AddCookie(first.Cookies()[0])
		w := httptest.NewRecorder()
		limited.ServeHTTP(w, r)
		if w.Code != 303 || w.Header().Get("Location") != "/" {
			t.Fatal("rate limit prevented completion of a pending login")
		}
	})
}
