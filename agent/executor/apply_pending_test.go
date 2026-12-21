package executor

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func pendingTestSetup(t *testing.T) *[]string {
	t.Helper()
	oldDir := applyPendingDir
	oldStart := startApplyWatchdogFn
	applyPendingDir = filepath.Join(t.TempDir(), "apply-pending")
	scripts := []string{}
	startApplyWatchdogFn = func(_ string, script string) error {
		scripts = append(scripts, script)
		return nil
	}
	t.Cleanup(func() {
		applyPendingDir = oldDir
		startApplyWatchdogFn = oldStart
	})
	return &scripts
}

func callIndex(calls []string, needle string) int {
	for i, call := range calls {
		if strings.Contains(call, needle) {
			return i
		}
	}
	return -1
}

func TestApplyHealthcheckFailureRestoresWithRevertAndReloads(t *testing.T) {
	pendingTestSetup(t)
	fr := newFakeRunner()
	fr.outputs["uci export wireless"] = "package wireless\nconfig wifi-iface 'x'\n option ssid 'Casa'\n"
	fr.responses["ping"] = 1
	e := &Executor{run: fr, now: time.Now, gwTarget: "192.168.1.1"}
	ops := []Op{
		{Kind: "uci_set", Args: map[string]string{"config": "wireless", "section": "x", "option": "ssid", "value": "Nueva"}, Desc: "set ssid"},
		{Kind: "uci_commit", Args: map[string]string{"config": "wireless"}, Desc: "commit"},
		{Kind: "service", Args: map[string]string{"name": "dnsmasq", "action": "restart"}, Desc: "restart dnsmasq"},
	}

	res := e.Apply(ops)
	if res.Status != "rolled_back" || res.Error != "healthcheck_failed" {
		t.Fatalf("result = %+v, want rolled_back/healthcheck_failed", res)
	}
	revert := callIndex(fr.calls, "uci revert wireless")
	importAt := callIndex(fr.calls, "uci import wireless")
	if revert < 0 || importAt < 0 || revert > importAt {
		t.Fatalf("restore must revert staged deltas before import, calls=%v", fr.calls)
	}
	if callIndex(fr.calls, "/etc/init.d/dnsmasq restart") < 0 {
		t.Fatalf("rollback must reload the touched service, calls=%v", fr.calls)
	}
	if _, err := os.Stat(applyPendingMetaPath()); !os.IsNotExist(err) {
		t.Fatalf("pending marker left behind after the in-process rollback: %v", err)
	}
}

func TestArmPendingApplyIsRestoredOnStartupAfterACrash(t *testing.T) {
	scripts := pendingTestSetup(t)
	snapshots := map[string]string{
		"wireless": "package wireless\nconfig wifi-iface 'x'\n option ssid 'Casa'\n",
		"dhcp":     "package dhcp\nconfig dnsmasq\n",
	}
	e := &Executor{}
	if !e.armApplyPending(snapshots, []string{"adguardhome"}) {
		t.Fatal("armApplyPending returned false")
	}
	if _, err := os.Stat(applyPendingMetaPath()); err != nil {
		t.Fatalf("meta was not written: %v", err)
	}
	if len(*scripts) != 1 {
		t.Fatalf("watchdog scripts = %d, want 1", len(*scripts))
	}
	for _, want := range []string{
		"uci revert wireless", "uci import wireless <", "uci commit wireless",
		"uci revert dhcp", "uci import dhcp <", "uci commit dhcp",
		"/etc/init.d/dnsmasq reload", "/etc/init.d/adguardhome restart",
	} {
		if !strings.Contains((*scripts)[0], want) {
			t.Fatalf("watchdog script lacks %q:\n%s", want, (*scripts)[0])
		}
	}
	syntaxFile := filepath.Join(t.TempDir(), "watchdog.sh")
	if err := os.WriteFile(syntaxFile, []byte((*scripts)[0]), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/bin/sh", "-n", syntaxFile).CombinedOutput(); err != nil {
		t.Fatalf("watchdog script is not valid sh: %v (%s)", err, out)
	}

	fr := newFakeRunner()
	if !resolvePendingApplyWith(fr) {
		t.Fatal("startup resolver found no pending apply")
	}
	for _, want := range []string{"uci revert wireless", "uci import wireless", "uci commit wireless", "uci revert dhcp", "uci import dhcp", "uci commit dhcp", "/etc/init.d/dnsmasq reload", "/etc/init.d/adguardhome restart"} {
		if callIndex(fr.calls, want) < 0 {
			t.Fatalf("startup rollback lacks %q, calls=%v", want, fr.calls)
		}
	}
	if len(fr.inputs) < 2 || !strings.Contains(strings.Join(fr.inputs, "\n"), "package wireless") {
		t.Fatalf("snapshot contents were not fed to uci import: %v", fr.inputs)
	}
	if _, err := os.Stat(applyPendingMetaPath()); !os.IsNotExist(err) {
		t.Fatalf("startup resolver left the marker behind: %v", err)
	}
	if resolvePendingApplyWith(newFakeRunner()) {
		t.Fatal("a second resolve must find nothing to do")
	}
}

func TestApplySuccessAndFailureLeaveNoPendingMarker(t *testing.T) {
	pendingTestSetup(t)

	okRunner := newFakeRunner()
	e := &Executor{run: okRunner, now: time.Now, gwTarget: "192.168.1.1"}
	res := e.Apply([]Op{{Kind: "uci_commit", Args: map[string]string{"config": "dhcp"}, Desc: "commit"}})
	if res.Status != "applied" {
		t.Fatalf("status = %q, want applied", res.Status)
	}
	if _, err := os.Stat(applyPendingMetaPath()); !os.IsNotExist(err) {
		t.Fatalf("pending marker survived a successful apply: %v", err)
	}

	failRunner := newFakeRunner()
	failRunner.responses["uci set"] = 1
	e2 := &Executor{run: failRunner, now: time.Now, gwTarget: "192.168.1.1"}
	res = e2.Apply([]Op{{Kind: "uci_set", Args: map[string]string{"config": "dhcp", "section": "s", "option": "o", "value": "v"}, Desc: "fail"}})
	if res.Status != "failed" {
		t.Fatalf("status = %q, want failed", res.Status)
	}
	if _, err := os.Stat(applyPendingMetaPath()); !os.IsNotExist(err) {
		t.Fatalf("pending marker survived a failed staging: %v", err)
	}
}
