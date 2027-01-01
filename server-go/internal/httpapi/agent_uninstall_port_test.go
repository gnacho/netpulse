package httpapi_test

import (
	"net/http"
	"testing"
)

// The uninstall has to reach the router on its configured SSH port, like every
// other SSH action.
func TestAgentUninstallUsesTheConfiguredSSHPort(t *testing.T) {
	ssh := &scriptedSSH{}
	ts := makeDeviceActionsTestServer(t, ssh)
	if _, err := ts.db.Exec("UPDATE routers SET ssh_port = 2222 WHERE id = ?", ts.apID); err != nil {
		t.Fatalf("ssh_port: %v", err)
	}
	req, _ := http.NewRequest("POST", ts.URL+"/api/agents/"+ts.apID+"/uninstall", nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: ts.cookie})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status: got %d want 200", res.StatusCode)
	}
	ssh.mu.Lock()
	defer ssh.mu.Unlock()
	if len(ssh.hosts) != 1 || ssh.hosts[0] != "192.168.1.2:2222" {
		t.Errorf("SSH target: got %v want 192.168.1.2:2222", ssh.hosts)
	}
}
