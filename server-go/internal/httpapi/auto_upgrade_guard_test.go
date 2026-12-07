package httpapi

// El pase de auto-upgrade sin URL base no puede hacer nada. Antes contaba los
// agentes como "omitidos", que no es un fallo, y persistía la versión: una sola
// pasada sin URL quemaba esa versión y la flota se quedaba sin actualizar hasta
// la siguiente release.

import (
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/adapters"
)

func TestAutoUpgradeWithoutBaseURLDoesNotBurnVersion(t *testing.T) {
	setEmbeddedVersion(t, "2.25.0")
	s, pool := newSSHUpgradeServer(t)
	s.cfg = nil // sin AGENT_URL, sin PUBLIC_URL, sin URL recordada
	slug := addTestRouter(t, s, "Patio", "192.168.1.60", "openwrt")
	if _, err := s.db.Exec("INSERT INTO kv (key, value) VALUES (?, ?)", agentTokenKey(slug), "x"); err != nil {
		t.Fatalf("token: %v", err)
	}

	s.autoUpgradeAgents()

	if pool.hostCount() != 0 {
		t.Fatalf("sin URL base no debe tocar ningun router, se ejecutaron %d SSH", pool.hostCount())
	}
	if got := kvGet(s.db.DB, agentAutoUpgradeVersionKey); got != "" {
		t.Fatalf("sin URL base NO debe persistir la version, guardo %q", got)
	}
}

// Un agente atrasado que no se puede tocar (sin SSH y sin AgentHub) deja el
// pase sin aplicar: no puede persistirse la version como si se hubiera hecho.
func TestAutoUpgradePendingWithoutHubDoesNotPersist(t *testing.T) {
	setEmbeddedVersion(t, "2.25.0")
	s, _ := newSSHUpgradeServer(t)
	s.cfg = nil
	slug := addTestRouter(t, s, "Patio", "192.168.1.60", "openwrt")
	if _, err := s.db.Exec("INSERT INTO kv (key, value) VALUES (?, ?)", agentTokenKey(slug), "x"); err != nil {
		t.Fatalf("token: %v", err)
	}
	reg := adapters.NewAgentRegistry(90 * time.Second)
	reg.Ingest(&probe.Payload{Router: slug, Ts: time.Now().Unix(), Version: "2.24.0"})
	s.agents = reg

	s.autoUpgradeAgents()

	if got := kvGet(s.db.DB, agentAutoUpgradeVersionKey); got != "" {
		t.Fatalf("con un agente atrasado sin tocar NO debe persistir la version, guardo %q", got)
	}
}
