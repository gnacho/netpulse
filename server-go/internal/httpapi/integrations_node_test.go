// integrations_node_test.go - #2272: modo de catálogo "node" para pushers que
// corre el operador en el host monitorizado. El servidor registra la fila,
// emite el token y devuelve el env; no descarga, no instala y no arranca ni
// para nada. Los tests usan un GitHub falso y un catálogo inyectado.
package httpapi_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/rintegration"
)

const labNodeCatalog = `{"vendors":[{"id":"labnode","mode":"node","arches":["amd64","arm64"],"tagPrefix":"labnode/v","binary":"labnode-pusher","target":"labnode/cmd/labnode-pusher","description":"Lab node vendor"}]}`

// fakeReleaseServer sirve la API de releases de GitHub para el catálogo. El
// puntero a version permite simular una publicación nueva entre dos pasos.
func fakeReleaseServer(t *testing.T, version *atomic.Value) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	var base string
	mux.HandleFunc("/repos/gnacho/netpulse-integrations/releases", func(w http.ResponseWriter, _ *http.Request) {
		v := version.Load().(string)
		asset := fmt.Sprintf("labnode_%s_linux_amd64.tar.gz", v)
		fmt.Fprintf(w, `[{"tag_name":"labnode/v%s","prerelease":false,"assets":[
			{"name":%q,"browser_download_url":"%s/assets/%s"},
			{"name":%q,"browser_download_url":"%s/sha256"}]}]`,
			v, asset, base, asset, asset+".sha256", base)
	})
	mux.HandleFunc("/sha256", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, strings.Repeat("a", 64))
	})
	srv := httptest.NewServer(mux)
	base = srv.URL
	t.Cleanup(srv.Close)
	return srv
}

// nodeTestServer levanta el servidor completo con el catálogo de un vendor
// modo node servido por el fetch inyectado y el fetcher apuntando al GitHub
// falso. El GET de vendors del principio refresca la caché para que el alta
// resuelva el vendor.
func nodeTestServer(t *testing.T, releases *httptest.Server) (*testServer, *rintegration.Manager, string) {
	t.Helper()
	var apiHits atomic.Int32
	ts, mgr := makeIntegrationsTestServerFull(t, func(_ *db.DB, mgr *rintegration.Manager) {
		mgr.Fetch().APIBase = releases.URL
		mgr.Fetch().Client = releases.Client()
	}, func(d *db.DB) *rintegration.Catalog {
		c := rintegration.NewCatalog(d.DB)
		c.FetchOverride = func(string) ([]byte, error) {
			apiHits.Add(1)
			return []byte(labNodeCatalog), nil
		}
		return c
	})
	_, cookie, _ := loginCookie(t, ts.URL, "admin", "test123456")
	if res := get(t, ts.URL, "/api/integrations/vendors", cookie); res.StatusCode != http.StatusOK {
		t.Fatalf("GET vendors: status %d", res.StatusCode)
	}
	if apiHits.Load() == 0 {
		t.Fatalf("the catalog fetch must run to cache the labnode vendor")
	}
	return ts, mgr, cookie
}

func send(t *testing.T, method, url, cookie, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		req.Header.Set("Cookie", "session="+cookie)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	return res
}

// TestIntegrationNodeCreateIssuesTokenWithoutInstalling: el alta crea la fila
// en pending, emite token y devuelve el env sin descargar el binario, sin
// escribir fichero de entorno y sin arrancar ningún proceso.
func TestIntegrationNodeCreateIssuesTokenWithoutInstalling(t *testing.T) {
	var version atomic.Value
	version.Store("1.2.3")
	releases := fakeReleaseServer(t, &version)
	ts, mgr, cookie := nodeTestServer(t, releases)

	res := send(t, "POST", ts.URL+"/api/integrations", cookie,
		`{"slug":"labnode-legion","vendor":"labnode","intervalS":60}`)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create: status %d (%v)", res.StatusCode, readJSON(t, res))
	}
	body := readJSON(t, res)
	token, _ := body["token"].(string)
	if token == "" {
		t.Fatalf("create must issue a token: %v", body)
	}
	env, ok := body["env"].(map[string]any)
	if !ok {
		t.Fatalf("create must return the env the operator has to set: %v", body)
	}
	for _, k := range []string{"NETPULSE_SERVER", "NETPULSE_TOKEN", "NETPULSE_SLUG", "NETPULSE_INTERVAL"} {
		if _, ok := env[k]; !ok {
			t.Fatalf("env is missing %s: %v", k, env)
		}
	}
	if env["NETPULSE_TOKEN"] != token {
		t.Fatalf("env token %v does not match the issued token", env["NETPULSE_TOKEN"])
	}
	if env["NETPULSE_SLUG"] != "labnode-legion" || env["NETPULSE_INTERVAL"] != "60s" {
		t.Fatalf("env slug/interval = %v / %v", env["NETPULSE_SLUG"], env["NETPULSE_INTERVAL"])
	}

	item, _ := body["integration"].(map[string]any)
	if item["mode"] != "node" {
		t.Fatalf("integration mode = %v, want node", item["mode"])
	}
	if item["state"] != "pending" {
		t.Fatalf("integration state = %v, want pending (nothing runs on the server)", item["state"])
	}
	if item["version"] != "1.2.3" {
		t.Fatalf("integration version = %v, want the resolved release", item["version"])
	}
	if item["host"] != "labnode-legion" {
		t.Fatalf("host label = %v, want the slug when the form sends none", item["host"])
	}

	if mgr.Running("labnode-legion") {
		t.Fatalf("a node pusher must never be started by the server")
	}
	if _, err := mgr.Env("labnode-legion"); err == nil {
		t.Fatalf("a node pusher has no env file on the server")
	}
}

// TestIntegrationNodeStartStopNotManaged: start y stop responden 409 sin tocar
// el estado, porque el proceso vive en el nodo.
func TestIntegrationNodeStartStopNotManaged(t *testing.T) {
	var version atomic.Value
	version.Store("1.2.3")
	releases := fakeReleaseServer(t, &version)
	ts, _, cookie := nodeTestServer(t, releases)

	if res := send(t, "POST", ts.URL+"/api/integrations", cookie,
		`{"slug":"labnode-legion","vendor":"labnode","intervalS":60}`); res.StatusCode != http.StatusCreated {
		t.Fatalf("create: status %d", res.StatusCode)
	}
	for _, action := range []string{"start", "stop"} {
		res := send(t, "POST", ts.URL+"/api/integrations/labnode-legion/"+action, cookie, "")
		if res.StatusCode != http.StatusConflict {
			t.Fatalf("%s: status %d, want 409", action, res.StatusCode)
		}
		body := readJSON(t, res)
		if body["error"] != "not_managed" {
			t.Fatalf("%s: error = %v, want not_managed", action, body["error"])
		}
	}
	list := readJSON(t, get(t, ts.URL, "/api/integrations", cookie))
	rows, _ := list["integrations"].([]any)
	if len(rows) != 1 {
		t.Fatalf("integrations = %v", rows)
	}
	if state, _ := rows[0].(map[string]any)["state"]; state != "pending" {
		t.Fatalf("state after start/stop = %v, want pending", state)
	}
}

// TestIntegrationNodeCheckReportsUnmanaged: el check no finge un proceso ni
// reconcilia el estado guardado.
func TestIntegrationNodeCheckReportsUnmanaged(t *testing.T) {
	var version atomic.Value
	version.Store("1.2.3")
	releases := fakeReleaseServer(t, &version)
	ts, _, cookie := nodeTestServer(t, releases)

	if res := send(t, "POST", ts.URL+"/api/integrations", cookie,
		`{"slug":"labnode-legion","vendor":"labnode","intervalS":60}`); res.StatusCode != http.StatusCreated {
		t.Fatalf("create: status %d", res.StatusCode)
	}
	res := send(t, "POST", ts.URL+"/api/integrations/labnode-legion/check", cookie, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("check: status %d", res.StatusCode)
	}
	body := readJSON(t, res)
	if body["managed"] != false {
		t.Fatalf("check managed = %v, want false", body["managed"])
	}
	if body["running"] != false {
		t.Fatalf("check running = %v, want false", body["running"])
	}
	item, _ := body["integration"].(map[string]any)
	if item["state"] != "pending" {
		t.Fatalf("check must not touch the stored state, got %v", item["state"])
	}
}

// TestIntegrationNodeUpdateRefreshesVersionOnly: el update solo refleja la
// versión publicada, sin instalar ni arrancar.
func TestIntegrationNodeUpdateRefreshesVersionOnly(t *testing.T) {
	var version atomic.Value
	version.Store("1.2.3")
	releases := fakeReleaseServer(t, &version)
	ts, mgr, cookie := nodeTestServer(t, releases)

	if res := send(t, "POST", ts.URL+"/api/integrations", cookie,
		`{"slug":"labnode-legion","vendor":"labnode","intervalS":60}`); res.StatusCode != http.StatusCreated {
		t.Fatalf("create: status %d", res.StatusCode)
	}
	version.Store("1.3.0")
	res := send(t, "POST", ts.URL+"/api/integrations/labnode-legion/update", cookie, "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("update: status %d (%v)", res.StatusCode, readJSON(t, res))
	}
	item, _ := readJSON(t, res)["integration"].(map[string]any)
	if item["version"] != "1.3.0" {
		t.Fatalf("version after update = %v, want 1.3.0", item["version"])
	}
	if item["state"] != "pending" {
		t.Fatalf("state after update = %v, want pending", item["state"])
	}
	if mgr.Running("labnode-legion") {
		t.Fatalf("update must not start a node pusher")
	}
}

// TestIntegrationNodeEditOnlyLabelAndInterval: la edición acepta etiqueta e
// intervalo y rechaza credenciales, que se configuran en el nodo.
func TestIntegrationNodeEditOnlyLabelAndInterval(t *testing.T) {
	var version atomic.Value
	version.Store("1.2.3")
	releases := fakeReleaseServer(t, &version)
	ts, _, cookie := nodeTestServer(t, releases)

	if res := send(t, "POST", ts.URL+"/api/integrations", cookie,
		`{"slug":"labnode-legion","vendor":"labnode","intervalS":60}`); res.StatusCode != http.StatusCreated {
		t.Fatalf("create: status %d", res.StatusCode)
	}
	res := send(t, "PUT", ts.URL+"/api/integrations/labnode-legion", cookie,
		`{"host":"legion","intervalS":120}`)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("edit: status %d (%v)", res.StatusCode, readJSON(t, res))
	}
	item, _ := readJSON(t, res)["integration"].(map[string]any)
	if item["host"] != "legion" || item["intervalS"].(float64) != 120 {
		t.Fatalf("edited row = %v", item)
	}
	if item["state"] != "pending" {
		t.Fatalf("edit must not set a state, got %v", item["state"])
	}

	for _, bad := range []string{`{"username":"root"}`, `{"password":"secret"}`} {
		res := send(t, "PUT", ts.URL+"/api/integrations/labnode-legion", cookie, bad)
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("edit %s: status %d, want 400", bad, res.StatusCode)
		}
	}
}

// TestIntegrationNodeDeleteLeavesNothingBehind: el borrado quita fila, router y
// token sin llamar al supervisor ni al pool SSH.
func TestIntegrationNodeDeleteLeavesNothingBehind(t *testing.T) {
	var version atomic.Value
	version.Store("1.2.3")
	releases := fakeReleaseServer(t, &version)
	ts, mgr, cookie := nodeTestServer(t, releases)

	if res := send(t, "POST", ts.URL+"/api/integrations", cookie,
		`{"slug":"labnode-legion","vendor":"labnode","intervalS":60}`); res.StatusCode != http.StatusCreated {
		t.Fatalf("create: status %d", res.StatusCode)
	}
	if res := send(t, "DELETE", ts.URL+"/api/integrations/labnode-legion", cookie, ""); res.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: status %d", res.StatusCode)
	}
	list := readJSON(t, get(t, ts.URL, "/api/integrations", cookie))
	if rows, _ := list["integrations"].([]any); len(rows) != 0 {
		t.Fatalf("integration still listed after delete: %v", rows)
	}
	if mgr.Running("labnode-legion") {
		t.Fatalf("delete must not leave a process")
	}
	if _, err := mgr.Env("labnode-legion"); err == nil {
		t.Fatalf("no env file was ever written for a node pusher")
	}
}
