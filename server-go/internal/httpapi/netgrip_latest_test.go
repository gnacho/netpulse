package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// NetgripTestFetch devuelve el resolver actual de la última release de
// NetGrip (hooks de test para httpapi_test, patrón export_test).
func NetgripTestFetch() func() string { return netgripLatestFetch }

// NetgripTestSetFetch sustituye el resolver y limpia la cache.
func NetgripTestSetFetch(f func() string) {
	netgripLatestMu.Lock()
	defer netgripLatestMu.Unlock()
	netgripLatestFetch = f
	netgripLatestVer = ""
	netgripLatestNext = time.Time{}
}

func TestNetgripLatestCacheAndCmp(t *testing.T) {
	orig := netgripLatestFetch
	t.Cleanup(func() {
		netgripLatestMu.Lock()
		netgripLatestFetch = orig
		netgripLatestVer = ""
		netgripLatestNext = time.Time{}
		netgripLatestMu.Unlock()
	})

	// cmpSemver: orden numérico por campo, tolerante a v/ y sufijos -rN.
	if got := cmpSemver("v0.22.1", "0.23.0"); got != -1 {
		t.Fatalf("cmpSemver(v0.22.1, 0.23.0) = %d, want -1", got)
	}
	if got := cmpSemver("0.23.0-r6", "0.23.0"); got != 0 {
		t.Fatalf("cmpSemver(0.23.0-r6, 0.23.0) = %d, want 0", got)
	}
	if got := cmpSemver("0.23.0", "v0.22.9"); got != 1 {
		t.Fatalf("cmpSemver(0.23.0, v0.22.9) = %d, want 1", got)
	}
	if got := cmpSemver("nonsense", "0.1.0"); got != 0 {
		t.Fatalf("cmpSemver malparseado = %d, want 0", got)
	}

	// netgripLatest usa la cache dentro del TTL aunque el fetch cambie.
	netgripLatestMu.Lock()
	netgripLatestFetch = func() string { return "1.2.3" }
	netgripLatestMu.Unlock()
	if v := netgripLatest(); v != "1.2.3" {
		t.Fatalf("netgripLatest tras fetch = %q, want 1.2.3", v)
	}
	netgripLatestMu.Lock()
	netgripLatestFetch = func() string { return "9.9.9" }
	netgripLatestMu.Unlock()
	if v := netgripLatest(); v != "1.2.3" {
		t.Fatalf("netgripLatest dentro del TTL = %q, want 1.2.3 (cache)", v)
	}
}

func TestNetgripLatestFetchFailVacia(t *testing.T) {
	orig := netgripLatestFetch
	t.Cleanup(func() {
		netgripLatestMu.Lock()
		netgripLatestFetch = orig
		netgripLatestVer = ""
		netgripLatestMu.Unlock()
	})
	netgripLatestMu.Lock()
	netgripLatestFetch = func() string { return "" }
	netgripLatestVer = ""
	netgripLatestNext = time.Time{}
	netgripLatestMu.Unlock()
	if v := netgripLatest(); v != "" {
		t.Fatalf("fetch roto debe dar vacío, got %q", v)
	}
	// Sin latest conocida, cmpSemver da 0 → updateAvailable false (sin botón).
	if cmpSemver(netgripLatest(), "0.23.0") > 0 {
		t.Fatal("latest vacía no debe marcar updateAvailable")
	}
}

func resetNetgripLatest(t *testing.T) {
	t.Helper()
	orig, origURL := netgripLatestFetch, netgripLatestURL
	reset := func() {
		netgripLatestMu.Lock()
		netgripLatestFetch, netgripLatestURL = orig, origURL
		netgripLatestVer, netgripLatestNext = "", time.Time{}
		netgripLatestMu.Unlock()
	}
	reset()
	t.Cleanup(reset)
}

// #2561: un fallo tambien se cachea; si no, cada llamada volvia a preguntar
// y con la cuota agotada NetPulse la mantenia agotada.
func TestNetgripLatestFailureIsNotRetriedAtOnce(t *testing.T) {
	resetNetgripLatest(t)
	calls := 0
	netgripLatestFetch = func() string { calls++; return "" }
	for i := 0; i < 50; i++ {
		netgripLatest()
	}
	if calls != 1 {
		t.Fatalf("50 llamadas tras un fallo hicieron %d consultas, want 1", calls)
	}
	// Pasada la espera vuelve a intentarlo.
	netgripLatestMu.Lock()
	netgripLatestNext = time.Now().Add(-time.Second)
	netgripLatestMu.Unlock()
	netgripLatest()
	if calls != 2 {
		t.Fatalf("tras la espera calls = %d, want 2", calls)
	}
}

func TestNetgripLatestKeepsTheLastGoodVersionAfterAFailure(t *testing.T) {
	resetNetgripLatest(t)
	netgripLatestFetch = func() string { return "0.92.3" }
	netgripLatest()
	netgripLatestMu.Lock()
	netgripLatestNext = time.Now().Add(-time.Second)
	netgripLatestFetch = func() string { return "" }
	netgripLatestMu.Unlock()
	if v := netgripLatest(); v != "0.92.3" {
		t.Fatalf("tras un fallo = %q, want la ultima buena 0.92.3", v)
	}
}

// #2561: la version sale de la redireccion web, no de api.github.com.
func TestFetchNetgripLatestReadsTheWebRedirect(t *testing.T) {
	resetNetgripLatest(t)
	var gotMethod, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		if r.URL.Path == "/gnacho/netgrip/releases/latest" {
			http.Redirect(w, r, "https://github.com/gnacho/netgrip/releases/tag/v0.92.3", http.StatusFound)
			return
		}
		t.Errorf("no debe seguir la redireccion: %s", r.URL.Path)
	}))
	defer srv.Close()
	netgripLatestURL = srv.URL + "/gnacho/netgrip/releases/latest"
	if v := fetchNetgripLatestVersion(); v != "0.92.3" {
		t.Fatalf("version = %q, want 0.92.3", v)
	}
	if gotMethod != http.MethodHead || gotPath != "/gnacho/netgrip/releases/latest" {
		t.Fatalf("peticion = %s %s", gotMethod, gotPath)
	}
}

func TestFetchNetgripLatestWithoutARedirectIsEmpty(t *testing.T) {
	resetNetgripLatest(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	netgripLatestURL = srv.URL + "/x"
	if v := fetchNetgripLatestVersion(); v != "" {
		t.Fatalf("429 dio %q, want vacio", v)
	}
}

func TestTagFromReleaseURL(t *testing.T) {
	cases := map[string]string{
		"https://github.com/gnacho/netgrip/releases/tag/v0.92.3":           "0.92.3",
		"https://github.com/gnacho/netgrip/releases/tag/0.92.4-preview5":   "0.92.4-preview5",
		"https://github.com/gnacho/netgrip/releases/tag/v0.92.3?x=1":       "0.92.3",
		"https://github.com/gnacho/netgrip/releases":                       "",
		"https://github.com/gnacho/netgrip/releases/tag/latest":            "",
		"https://github.com/gnacho/netgrip/releases/tag/v1.2.3/../../evil": "",
		"": "",
	}
	for in, want := range cases {
		if got := tagFromReleaseURL(in); got != want {
			t.Errorf("tagFromReleaseURL(%q) = %q, want %q", in, got, want)
		}
	}
}
