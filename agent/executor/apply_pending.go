package executor

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Persistent state for an in-flight apply (#2467).
//
// The snapshots used to live only in a map inside Apply. If the agent was
// killed, procd restarted it or the router rebooted after the commit and
// before the healthcheck/confirmation, the map was gone and nothing restored
// the config. Snapshots, the affected config and service names, and a
// deadline now live in flash before staging. A detached watchdog restores
// them when the deadline passes without confirmation, and the next agent
// start rolls back any marker left behind before doing anything else.
var (
	applyPendingDir    = "/etc/netpulse/apply-pending"
	applyConfirmWindow = 90 * time.Second
	applyWatchdogDir   = "/tmp"
	// Swapped in tests so no real detached process is started.
	startApplyWatchdogFn = spawnApplyWatchdog
)

var reSafeApplyName = regexp.MustCompile(`^[a-zA-Z0-9_]+$`)

func applyPendingMetaPath() string {
	return filepath.Join(applyPendingDir, "meta")
}

func applyPendingSnapshotsDir() string {
	return filepath.Join(applyPendingDir, "snapshots")
}

func newPendingID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	return hex.EncodeToString(b[:])
}

func shQuoteSingle(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

type pendingCommand struct {
	name  string
	args  []string
	shell string
}

// pendingReloadCommands is what makes the restored UCI take effect on the
// running stack, shared by the in-process rollback and the detached
// watchdog so both leave the router in the same state.
func pendingReloadCommands(configs, services []string) []pendingCommand {
	seen := map[string]bool{}
	var out []pendingCommand
	add := func(key string, cmd pendingCommand) {
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, cmd)
	}
	for _, cfg := range configs {
		switch cfg {
		case "network":
			add("initd:network:reload", pendingCommand{"/etc/init.d/network", []string{"reload"}, "/etc/init.d/network reload"})
		case "wireless":
			add("wifi:reload", pendingCommand{"/sbin/wifi", []string{"reload"}, "/sbin/wifi reload"})
		case "firewall":
			add("initd:firewall:reload", pendingCommand{"/etc/init.d/firewall", []string{"reload"}, "/etc/init.d/firewall reload"})
		case "dhcp":
			add("initd:dnsmasq:reload", pendingCommand{"/etc/init.d/dnsmasq", []string{"reload"}, "/etc/init.d/dnsmasq reload"})
		}
	}
	for _, svc := range services {
		if !reSafeApplyName.MatchString(svc) {
			continue
		}
		add("initd:"+svc+":restart", pendingCommand{"/etc/init.d/" + svc, []string{"restart"}, "/etc/init.d/" + svc + " restart"})
	}
	return out
}

// restoreSnapshots puts back the exported configs. It runs `uci revert`
// before `uci import` because import replaces the file without clearing the
// savedir deltas; a later commit would merge the half-applied change back in
// (same trap NetGrip fixed in #1323).
func restoreSnapshots(run Runner, snapshots map[string]string) {
	configs := make([]string, 0, len(snapshots))
	for cfg := range snapshots {
		configs = append(configs, cfg)
	}
	sort.Strings(configs)
	for _, cfg := range configs {
		run.Run("uci", "revert", cfg)
		run.RunInput(snapshots[cfg], "uci", "import", cfg)
		run.Run("uci", "commit", cfg)
	}
}

func reloadAfterRollback(run Runner, configs, services []string) {
	for _, cmd := range pendingReloadCommands(configs, services) {
		run.Run(cmd.name, cmd.args...)
	}
}

func affectedServices(ops []Op) []string {
	seen := map[string]bool{}
	var out []string
	for _, op := range ops {
		if op.Kind != "service" {
			continue
		}
		name := strings.TrimSpace(op.Args["name"])
		if name == "" || seen[name] || !reSafeApplyName.MatchString(name) {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func buildApplyWatchdogScript(id string, deadline int64, snapshots map[string]string, services []string) string {
	configs := make([]string, 0, len(snapshots))
	for cfg := range snapshots {
		configs = append(configs, cfg)
	}
	sort.Strings(configs)
	snapDir := applyPendingSnapshotsDir()
	var restore strings.Builder
	for _, cfg := range configs {
		file := filepath.Join(snapDir, cfg+".uci")
		fmt.Fprintf(&restore, "uci revert %s 2>/dev/null\n", cfg)
		fmt.Fprintf(&restore, "uci import %s < %s && uci commit %s\n", cfg, shQuoteSingle(file), cfg)
	}
	for _, cmd := range pendingReloadCommands(configs, services) {
		restore.WriteString(cmd.shell + " >/dev/null 2>&1\n")
	}
	return fmt.Sprintf(`#!/bin/sh
trap 'rm -f "$0"' 0
META=%s
SNAP=%s
ID=%s
DEADLINE=%s
while [ -f "$META" ]; do
  grep -q "^id=$ID\$" "$META" 2>/dev/null || exit 0
  NOW=$(date +%%s 2>/dev/null || echo 0)
  [ "$NOW" -ge "$DEADLINE" ] || { sleep 1; continue; }
%srm -f "$META"
rm -rf "$SNAP"
logger -t netpulse-agent "apply rolled back: the agent did not confirm before the deadline" 2>/dev/null || true
exit 0
done
exit 0
`, shQuoteSingle(applyPendingMetaPath()), shQuoteSingle(applyPendingSnapshotsDir()), shQuoteSingle(id), strconv.FormatInt(deadline, 10), restore.String())
}

func spawnApplyWatchdog(id, script string) error {
	path := filepath.Join(applyWatchdogDir, "netpulse-apply-watchdog-"+id+".sh")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		return err
	}
	cmd := exec.Command("/bin/sh", path)
	if devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0); err == nil {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = devNull, devNull, devNull
		defer devNull.Close()
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

// armApplyPending records snapshots and a deadline on flash and starts the
// detached watchdog. Best effort: a router that cannot write the marker
// still gets the in-process rollback it had before.
func (e *Executor) armApplyPending(snapshots map[string]string, services []string) bool {
	if len(snapshots) == 0 && len(services) == 0 {
		return false
	}
	id := newPendingID()
	snapDir := applyPendingSnapshotsDir()
	if err := os.MkdirAll(snapDir, 0o700); err != nil {
		log.Printf("[netpulse-agent] apply-pending: cannot create %s: %v", snapDir, err)
		return false
	}
	configs := make([]string, 0, len(snapshots))
	for cfg := range snapshots {
		if !reSafeApplyName.MatchString(cfg) {
			log.Printf("[netpulse-agent] apply-pending: unsafe config name %q", cfg)
			return false
		}
		configs = append(configs, cfg)
	}
	sort.Strings(configs)
	// Drop snapshots of a previous run before writing the new ones.
	if entries, err := os.ReadDir(snapDir); err == nil {
		for _, entry := range entries {
			_ = os.RemoveAll(filepath.Join(snapDir, entry.Name()))
		}
	}
	for _, cfg := range configs {
		file := filepath.Join(snapDir, cfg+".uci")
		if err := os.WriteFile(file, []byte(snapshots[cfg]), 0o600); err != nil {
			log.Printf("[netpulse-agent] apply-pending: cannot write %s: %v", file, err)
			return false
		}
	}
	deadline := time.Now().Add(applyConfirmWindow).Unix()
	meta := fmt.Sprintf("id=%s\ndeadline=%d\nconfigs=%s\nservices=%s\n",
		id, deadline, strings.Join(configs, " "), strings.Join(services, " "))
	tmp := applyPendingMetaPath() + ".tmp"
	if err := os.WriteFile(tmp, []byte(meta), 0o600); err != nil {
		log.Printf("[netpulse-agent] apply-pending: cannot write meta: %v", err)
		return false
	}
	if err := os.Rename(tmp, applyPendingMetaPath()); err != nil {
		log.Printf("[netpulse-agent] apply-pending: cannot install meta: %v", err)
		return false
	}
	script := buildApplyWatchdogScript(id, deadline, snapshots, services)
	if err := startApplyWatchdogFn(id, script); err != nil {
		log.Printf("[netpulse-agent] apply-pending: cannot start watchdog: %v", err)
	}
	return true
}

func parsePendingMeta(raw string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || k == "" {
			continue
		}
		out[k] = v
	}
	return out
}

func splitPendingList(v string) []string {
	fields := strings.Fields(v)
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if reSafeApplyName.MatchString(f) {
			out = append(out, f)
		}
	}
	return out
}

// clearPendingApply removes the marker first (so the watchdog exits) and
// then the snapshot directory.
func clearPendingApply() {
	_ = os.Remove(applyPendingMetaPath())
	_ = os.RemoveAll(applyPendingSnapshotsDir())
}

// resolvePendingApplyWith is what ResolvePendingApply runs at startup: a
// marker left behind means the previous process died or the router rebooted
// inside the window, so the config goes back before serving anything.
func resolvePendingApplyWith(run Runner) bool {
	raw, err := os.ReadFile(applyPendingMetaPath())
	if err != nil {
		return false
	}
	meta := parsePendingMeta(string(raw))
	if meta["id"] == "" {
		clearPendingApply()
		return false
	}
	configs := splitPendingList(meta["configs"])
	services := splitPendingList(meta["services"])
	snapshots := map[string]string{}
	for _, cfg := range configs {
		b, err := os.ReadFile(filepath.Join(applyPendingSnapshotsDir(), cfg+".uci"))
		if err != nil {
			log.Printf("[netpulse-agent] apply-pending: snapshot for %s missing: %v", cfg, err)
			continue
		}
		snapshots[cfg] = string(b)
	}
	restoreSnapshots(run, snapshots)
	reloadAfterRollback(run, configs, services)
	clearPendingApply()
	log.Printf("[netpulse-agent] apply rolled back on startup: an unconfirmed apply was left pending")
	return true
}

// ResolvePendingApply is called once when the agent starts, before it can
// run any new command.
func ResolvePendingApply() {
	resolvePendingApplyWith(shellRunner{})
}
