package httpapi

// #2310: el upgrade de un agente nativo con SSH debe ir por reinstalación SSH
// (una sola copia en overlay) en vez del swap local; y al arrancar, el server
// propaga la versión embebida a la flota una vez por versión. Tests internos
// sobre upgradeViaSSH, sendOrQueueUpgrade y autoUpgradeAgents.

import (
	"sync"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/adapters"
	"github.com/gnacho/netpulse/server-go/internal/agentbin"
	"github.com/gnacho/netpulse/server-go/internal/config"
	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/routerstore"
	"github.com/gnacho/netpulse/server-go/internal/sse"
)

// recordingPool graba los hosts SSH contactados y falla si fail != nil.
type recordingPool struct {
	mu    sync.Mutex
	hosts []string
	fail  error
}

func (p *recordingPool) Run(host, cmd string, _ time.Duration) (string, error) {
	p.mu.Lock()
	p.hosts = append(p.hosts, host)
	p.mu.Unlock()
	return "", p.fail
}

func (p *recordingPool) hostCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.hosts)
}

func (p *recordingPool) contacted(host string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, h := range p.hosts {
		if h == host {
			return true
		}
	}
	return false
}

// newSSHUpgradeServer monta un server con db + pool + upgrades (sin agents,
// sin cfg): lo justo para ejercitar el camino SSH de sendOrQueueUpgrade.
func newSSHUpgradeServer(t *testing.T) (*server, *recordingPool) {
	t.Helper()
	dataDir := t.TempDir()
	d, err := db.Open(dataDir)
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	pool := &recordingPool{}
	cfg := &config.Config{AgentURL: "https://netpulse.test"}
	return &server{db: d, pool: pool, cfg: cfg, upgrades: newUpgradeTracker()}, pool
}

func addTestRouter(t *testing.T, s *server, name, host, typ string) string {
	t.Helper()
	rc, err := routerstore.AddRouter(s.db.DB, routerstore.AddInput{Name: name, Host: host, Type: typ})
	if err != nil {
		t.Fatalf("add router: %v", err)
	}
	return rc.ID
}

func TestUpgradeViaSSHUsesSSH(t *testing.T) {
	s, _ := newSSHUpgradeServer(t)
	slug := addTestRouter(t, s, "Patio", "192.168.1.60", "openwrt")
	if !s.upgradeViaSSH(slug) {
		t.Fatal("un agente nativo openwrt con host SSH debe ir por SSH")
	}
}

func TestUpgradeViaSSHNoPool(t *testing.T) {
	s := &server{upgrades: newUpgradeTracker()} // pool nil
	if s.upgradeViaSSH("patio") {
		t.Fatal("sin pool SSH no debe ir por SSH")
	}
}

func TestUpgradeViaSSHNetgrip(t *testing.T) {
	s, _ := newSSHUpgradeServer(t)
	slug := addTestRouter(t, s, "NG", "192.168.1.61", "openwrt")
	reg := adapters.NewAgentRegistry(90 * time.Second)
	reg.Ingest(&probe.Payload{Router: slug, Ts: time.Now().Unix(), Version: "v0.75.0", Kind: "netgrip"})
	s.agents = reg
	if s.upgradeViaSSH(slug) {
		t.Fatal("un agente netgrip no debe ir por reinstalación SSH")
	}
}

func TestUpgradeViaSSHNotOpenWrt(t *testing.T) {
	s, _ := newSSHUpgradeServer(t)
	slug := addTestRouter(t, s, "Switch", "192.168.1.62", "external")
	if s.upgradeViaSSH(slug) {
		t.Fatal("un scraper external no debe ir por SSH")
	}
}

func TestUpgradeViaSSHNoRouterRow(t *testing.T) {
	s, _ := newSSHUpgradeServer(t)
	if s.upgradeViaSSH("fantasma") {
		t.Fatal("sin fila de router no debe ir por SSH")
	}
}

func TestSendOrQueueUpgradeReinstallsOverSSH(t *testing.T) {
	s, pool := newSSHUpgradeServer(t)
	slug := addTestRouter(t, s, "Patio", "192.168.1.60", "openwrt")
	reg := adapters.NewAgentRegistry(90 * time.Second)
	s.agents = reg
	// El reinstall espera a que el agente vuelva a empujar. Se simula con un
	// push con Ts futuro mientras el handler espera.
	go func() {
		time.Sleep(300 * time.Millisecond)
		reg.Ingest(&probe.Payload{Router: slug, Ts: time.Now().Add(10 * time.Second).Unix(), Version: agentbin.EmbeddedAgentVersion})
	}()
	status, err := s.sendOrQueueUpgrade(slug)
	if err != nil {
		t.Fatalf("sendOrQueueUpgrade: %v", err)
	}
	if status != "reinstalled" {
		t.Fatalf("status = %q, want reinstalled", status)
	}
	if pool.hostCount() == 0 {
		t.Fatal("el reinstall por SSH no se ejecutó")
	}
}

// Si el script termina pero el agente no vuelve a empujar, el upgrade por SSH
// es un fallo visible, no un "reinstalado" silencioso.
func TestSendOrQueueUpgradeReportsUnrecovered(t *testing.T) {
	s, _ := newSSHUpgradeServer(t)
	slug := addTestRouter(t, s, "Patio", "192.168.1.60", "openwrt")
	status, err := s.sendOrQueueUpgrade(slug)
	if err == nil {
		t.Fatal("sin push del agente debe devolver error")
	}
	if status != "reinstall_failed" {
		t.Fatalf("status = %q, want reinstall_failed", status)
	}
}

// Sin URL base configurada el router no sabría de dónde descargar: se cae al
// comando SSE en vez de fallar el reinstall.
func TestUpgradeViaSSHRequiresBaseURL(t *testing.T) {
	s, _ := newSSHUpgradeServer(t)
	s.cfg = nil
	slug := addTestRouter(t, s, "Patio", "192.168.1.60", "openwrt")
	if s.upgradeViaSSH(slug) {
		t.Fatal("sin AGENT_URL/PUBLIC_URL no debe ir por SSH")
	}
}

func TestSendOrQueueUpgradeFallsBackToSSEWithoutPool(t *testing.T) {
	s := &server{upgrades: newUpgradeTracker(), agentHub: sse.NewAgentHub(func(slug, token string) bool { return true })}
	status, err := s.sendOrQueueUpgrade("patio")
	if err != nil {
		t.Fatalf("sendOrQueueUpgrade: %v", err)
	}
	// Sin pool: cae al comando SSE; sin stream conectado, se encola.
	if status != "queued" {
		t.Fatalf("status = %q, want queued", status)
	}
}

func setEmbeddedVersion(t *testing.T, v string) {
	t.Helper()
	old := agentbin.EmbeddedAgentVersion
	agentbin.EmbeddedAgentVersion = v
	t.Cleanup(func() { agentbin.EmbeddedAgentVersion = old })
}

func TestAutoUpgradeNoopWhenVersionPersisted(t *testing.T) {
	setEmbeddedVersion(t, "2.25.0")
	s, pool := newSSHUpgradeServer(t)
	slug := addTestRouter(t, s, "Patio", "192.168.1.60", "openwrt")
	if _, err := s.db.Exec("INSERT INTO kv (key, value) VALUES (?, ?)", agentTokenKey(slug), "x"); err != nil {
		t.Fatalf("token: %v", err)
	}
	if _, err := s.db.Exec("INSERT INTO kv (key, value) VALUES (?, ?)", agentAutoUpgradeVersionKey, "2.25.0"); err != nil {
		t.Fatalf("version kv: %v", err)
	}
	s.autoUpgradeAgents()
	if pool.hostCount() != 0 {
		t.Fatalf("la versión ya persistida no debe tocar nada, pero se ejecutaron %d SSH", pool.hostCount())
	}
}

func TestAutoUpgradeSkipsNewerAgents(t *testing.T) {
	setEmbeddedVersion(t, "2.25.0")
	s, pool := newSSHUpgradeServer(t)
	oldSlug := addTestRouter(t, s, "Old", "192.168.1.10", "openwrt")
	newSlug := addTestRouter(t, s, "New", "192.168.1.20", "openwrt")
	for _, slug := range []string{oldSlug, newSlug} {
		if _, err := s.db.Exec("INSERT INTO kv (key, value) VALUES (?, ?)", agentTokenKey(slug), "x"); err != nil {
			t.Fatalf("token %s: %v", slug, err)
		}
	}
	reg := adapters.NewAgentRegistry(90 * time.Second)
	reg.Ingest(&probe.Payload{Router: oldSlug, Ts: time.Now().Unix(), Version: "2.24.0"})
	reg.Ingest(&probe.Payload{Router: newSlug, Ts: time.Now().Unix(), Version: "9.9.9"})
	s.agents = reg
	// El push posterior del agente viejo hace que el reinstall se dé por bueno.
	go func() {
		time.Sleep(300 * time.Millisecond)
		reg.Ingest(&probe.Payload{Router: oldSlug, Ts: time.Now().Add(10 * time.Second).Unix(), Version: "2.25.0"})
	}()

	s.autoUpgradeAgents()

	if !pool.contacted("192.168.1.10:22") {
		t.Fatal("el agente más viejo debió recibir un reinstall por SSH")
	}
	if pool.contacted("192.168.1.20:22") {
		t.Fatal("el agente más nuevo NO debió tocarse")
	}
	if got := kvGet(s.db.DB, agentAutoUpgradeVersionKey); got != "2.25.0" {
		t.Fatalf("la versión se persiste al terminar sin fallos: got %q", got)
	}
}
