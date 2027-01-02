package httpapi_test

import (
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/rintegration"
)

const labLocalCatalog = `{"vendors":[{"id":"labnode","mode":"local","arches":["amd64"],"tagPrefix":"labnode/v","binary":"labnode","target":"labnode/cmd/labnode","description":"Lab"}]}`

// #2668: the list says which integrations have a newer published version.
func TestIntegrationListReportsAvailableUpdate(t *testing.T) {
	var version atomic.Value
	version.Store("0.1.9")
	releases := fakeReleaseServer(t, &version)
	ts, _ := makeIntegrationsTestServerFull(t, func(d *db.DB, mgr *rintegration.Manager) {
		mgr.Fetch().APIBase = releases.URL
		mgr.Fetch().Client = releases.Client()
		store := rintegration.NewStore(d.DB)
		for slug, v := range map[string]string{"old": "0.1.7", "current": "0.1.9"} {
			if err := store.Upsert(rintegration.Row{Slug: slug, Vendor: "labnode", Mode: "local", Version: v, Arch: "amd64", IntervalS: 60}); err != nil {
				t.Fatal(err)
			}
		}
	}, func(d *db.DB) *rintegration.Catalog {
		c := rintegration.NewCatalog(d.DB)
		c.FetchOverride = func(string) ([]byte, error) { return []byte(labLocalCatalog), nil }
		return c
	})
	_, cookie, _ := loginCookie(t, ts.URL, "admin", "test123456")
	if res := get(t, ts.URL, "/api/integrations/vendors", cookie); res.StatusCode != http.StatusOK {
		t.Fatalf("GET vendors: status %d", res.StatusCode)
	}

	updates := func() map[string]any {
		out := map[string]any{}
		for _, raw := range readJSON(t, get(t, ts.URL, "/api/integrations", cookie))["integrations"].([]any) {
			it := raw.(map[string]any)
			out[it["slug"].(string)] = it["updateAvailable"]
		}
		return out
	}
	// The first answer does not wait for GitHub.
	got := updates()
	for deadline := time.Now().Add(5 * time.Second); got["old"] == nil && time.Now().Before(deadline); got = updates() {
		time.Sleep(20 * time.Millisecond)
	}
	if got["old"] != "0.1.9" || got["current"] != nil {
		t.Fatalf("updateAvailable = %v, want 0.1.9 only for the old one", got)
	}
}

// A node integration is replaced by its operator: the version that counts is
// the one the pusher reports, so without a push there is nothing to say.
func TestIntegrationNodeWithoutPushHasNoUpdate(t *testing.T) {
	var version atomic.Value
	version.Store("1.2.3")
	ts, _, cookie := nodeTestServer(t, fakeReleaseServer(t, &version))
	if res := send(t, "POST", ts.URL+"/api/integrations", cookie, `{"slug":"lab-host","vendor":"labnode","intervalS":60}`); res.StatusCode != http.StatusCreated {
		t.Fatalf("create: status %d", res.StatusCode)
	}
	version.Store("1.2.4")
	for range 5 {
		it := readJSON(t, get(t, ts.URL, "/api/integrations", cookie))["integrations"].([]any)[0].(map[string]any)
		if it["updateAvailable"] != nil {
			t.Fatalf("updateAvailable = %v without a reported version", it["updateAvailable"])
		}
		time.Sleep(20 * time.Millisecond)
	}
}
