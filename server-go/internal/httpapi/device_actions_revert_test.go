package httpapi

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// shellRunner runs the script in a local shell, with a fake uci in PATH.
type shellRunner struct{ dir string }

func (r shellRunner) Run(_, cmd string, _ time.Duration) (string, error) {
	out, err := exec.Command("sh", "-c", "PATH="+r.dir+":$PATH; "+cmd).CombinedOutput()
	return string(out), err
}

func TestRunUCICommandsRevertsOnFailure(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	fake := "#!/bin/sh\necho \"$*\" >> " + log + "\n[ \"$1 $2\" != 'set bad' ]\n"
	if err := os.WriteFile(filepath.Join(dir, "uci"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	s := &server{pool: shellRunner{dir}}
	calls := func() string {
		raw, _ := os.ReadFile(log)
		_ = os.Remove(log)
		return strings.Join(strings.Split(strings.TrimSpace(string(raw)), "\n"), ",")
	}

	err := s.runUCICommands("192.0.2.1", "dhcp", []string{"uci set ok", "uci set bad", "uci set never"})
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Errorf("a failed command must still return an error, got %v", err)
	}
	if got, want := calls(), "set ok,set bad,revert dhcp"; got != want {
		t.Errorf("uci calls = %q, want %q", got, want)
	}

	if err := s.runUCICommands("192.0.2.1", "dhcp", []string{"uci set ok"}); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if got, want := calls(), "set ok,commit dhcp"; got != want {
		t.Errorf("uci calls = %q, want %q", got, want)
	}
}
