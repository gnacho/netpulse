package httpapi

// #2310: el auto-upgrade y el upgrade por SSH no tienen petición HTTP, así que
// sin NETPULSE_AGENT_URL ni NETPULSE_PUBLIC_URL no sabrían a qué URL mandar al
// router a descargar. El servidor recuerda la última URL buena vista en una
// petición y la usa como fallback.

import (
	"net/http/httptest"
	"testing"
)

func TestUsableAgentBaseURL(t *testing.T) {
	ok := []string{
		"https://192.168.1.226:8443",
		"http://192.168.1.226:3000",
		"https://netpulse.example.com",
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

	req := httptest.NewRequest("GET", "http://192.168.1.226:8443/api/agents", nil)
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

func TestAgentBaseURLDoesNotRememberLocalhost(t *testing.T) {
	s, _ := newSSHUpgradeServer(t)
	s.cfg = nil

	req := httptest.NewRequest("GET", "http://localhost:3000/api/agents", nil)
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
	req := httptest.NewRequest("GET", "https://192.168.1.226:8443/api/agents", nil)
	s.agentBaseURL(req)
	if !s.upgradeViaSSH(slug) {
		t.Fatal("con la URL recordada debe ir por SSH")
	}
}
