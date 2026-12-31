package httpapi

// #2310: el auto-upgrade y el upgrade por SSH no tienen petición HTTP, así que
// sin NETPULSE_AGENT_URL ni NETPULSE_PUBLIC_URL no sabrían a qué URL mandar al
// router a descargar. El servidor recuerda la última URL buena vista en una
// petición y la usa como fallback.

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/auth"
)

// asAdmin: petición con un administrador en el contexto, como la deja
// RequireAuth. Solo esas peticiones pueden fijar la URL base.
func asAdmin(r *http.Request) *http.Request {
	return r.WithContext(auth.WithUser(r.Context(), &auth.User{ID: 1, Username: "admin", Role: "admin"}))
}

func asViewer(r *http.Request) *http.Request {
	return r.WithContext(auth.WithUser(r.Context(), &auth.User{ID: 2, Username: "viewer", Role: "user"}))
}

func TestUsableAgentBaseURL(t *testing.T) {
	ok := []string{
		"https://192.168.1.226:8443",
		"http://192.168.1.226:3000",
		"https://netpulse.example.com",
		"http://[2001:db8::1]:3000",
	}
	for _, raw := range ok {
		if !usableAgentBaseURL(raw) {
			t.Errorf("%q debería valer como URL base", raw)
		}
	}
	bad := []string{
		"",
		"http://localhost:8443",
		"http://127.0.0.1:3000",
		"http://[::1]:3000",
		"http://0.0.0.0:3000",
		"http://webs:8443", // host de una sola etiqueta: lo resuelve el panel, no el router
		"ftp://192.168.1.226",
		"192.168.1.226:8443",
		// El host acaba dentro de scripts que corren como root por SSH: nada
		// de metacaracteres de shell ni credenciales en la URL.
		"http://x.$(touch$IFS$9pwned).y:80",
		"http://x.`id`.y:80",
		"http://x.y;id:80",
		"http://user:pass@192.168.1.226:3000",
		"http://192.168.1.226;id:3000",
	}
	for _, raw := range bad {
		if usableAgentBaseURL(raw) {
			t.Errorf("%q NO debería valer como URL base", raw)
		}
	}
}

func TestAgentBaseURLRemembersRequestHostAsFallback(t *testing.T) {
	s, _ := newSSHUpgradeServer(t)
	s.cfg = nil // sin AGENT_URL ni PUBLIC_URL

	req := asAdmin(httptest.NewRequest("GET", "http://192.168.1.226:8443/api/agents", nil))
	got := s.agentBaseURL(req)
	if got != "http://192.168.1.226:8443" {
		t.Fatalf("agentBaseURL = %q", got)
	}
	if stored := kvGet(s.db.DB, agentBaseURLKey); stored != got {
		t.Fatalf("kv %q, want %q", stored, got)
	}
	if cfg := s.agentConfigURL(); cfg != got {
		t.Fatalf("agentConfigURL = %q, want %q (fallback de kv)", cfg, got)
	}
}

// Un usuario de solo lectura no fija la URL base de los agentes (y menos un
// enlace compartido, que llega aquí con su bandera en el contexto).
func TestAgentBaseURLDoesNotRememberForNonAdmin(t *testing.T) {
	s, _ := newSSHUpgradeServer(t)
	s.cfg = nil

	req := asViewer(httptest.NewRequest("GET", "http://192.168.1.226:8443/api/agents", nil))
	s.agentBaseURL(req)
	if stored := kvGet(s.db.DB, agentBaseURLKey); stored != "" {
		t.Fatalf("un usuario normal no debe guardar la URL, guardó %q", stored)
	}

	anon := httptest.NewRequest("GET", "http://192.168.1.226:8443/api/agents", nil)
	s.agentBaseURL(anon)
	if stored := kvGet(s.db.DB, agentBaseURLKey); stored != "" {
		t.Fatalf("sin usuario no debe guardar la URL, guardó %q", stored)
	}
}

// Un Host con metacaracteres de shell no se usa ni se guarda, ni siquiera
// cuando quien pide es administrador.
func TestAgentBaseURLRejectsHostWithShellMetaChars(t *testing.T) {
	s, _ := newSSHUpgradeServer(t)
	s.cfg = nil

	req := httptest.NewRequest("GET", "http://example.com/api/agents", nil)
	req.Host = "x.$(touch$IFS$9pwned).y:80"
	req = asAdmin(req)
	if got := s.agentBaseURL(req); got != "" {
		t.Fatalf("agentBaseURL = %q, debería rechazar el Host", got)
	}
	if stored := kvGet(s.db.DB, agentBaseURLKey); stored != "" {
		t.Fatalf("no debe guardar el Host con metacaracteres, guardó %q", stored)
	}
}

// Un valor envenenado que ya estuviera en kv (de una versión anterior) se
// ignora al leerlo.
func TestAgentConfigURLIgnoresPoisonedStoredValue(t *testing.T) {
	s, _ := newSSHUpgradeServer(t)
	s.cfg = nil
	if err := kvSetString(s.db.DB, agentBaseURLKey, "http://x.$(touch$IFS$9pwned).y:80"); err != nil {
		t.Fatal(err)
	}
	if got := s.agentConfigURL(); got != "" {
		t.Fatalf("agentConfigURL = %q, no debe devolver el valor envenenado", got)
	}
}

func TestAgentBaseURLDoesNotRememberLocalhost(t *testing.T) {
	s, _ := newSSHUpgradeServer(t)
	s.cfg = nil

	req := asAdmin(httptest.NewRequest("GET", "http://localhost:3000/api/agents", nil))
	s.agentBaseURL(req)
	if stored := kvGet(s.db.DB, agentBaseURLKey); stored != "" {
		t.Fatalf("no debe guardar localhost, guardó %q", stored)
	}
}

// Con la URL sembrada, el camino SSH del upgrade deja de omitirse sin config.
func TestUpgradeViaSSHUsesRememberedURL(t *testing.T) {
	s, _ := newSSHUpgradeServer(t)
	s.cfg = nil
	slug := addTestRouter(t, s, "Patio", "192.168.1.60", "openwrt")
	if s.upgradeViaSSH(slug) {
		t.Fatal("sin config ni URL vista no debe ir por SSH")
	}
	req := asAdmin(httptest.NewRequest("GET", "https://192.168.1.226:8443/api/agents", nil))
	s.agentBaseURL(req)
	if !s.upgradeViaSSH(slug) {
		t.Fatal("con la URL recordada debe ir por SSH")
	}
}
