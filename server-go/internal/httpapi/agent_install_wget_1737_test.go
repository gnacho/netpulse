package httpapi_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// #1737: en un router sin curl (BusyBox pelado) el one-liner moría con
// "curl: not found" antes de llegar al instalador. Tiene que haber rama wget.
func TestInstallLineHasAWgetBranch(t *testing.T) {
	ts := makeURLTestServer(t, nil)
	_, _, line := createAgentToken(t, ts, "rt1")

	if !strings.Contains(line, "if command -v curl") {
		t.Fatalf("install line does not check for curl:\n%s", line)
	}
	if !strings.Contains(line, "wget -q -O /tmp/netpulse-install-agent.sh") {
		t.Fatalf("install line does not fall back to wget:\n%s", line)
	}
	// La descarga sigue siendo a fichero y el script solo se ejecuta si el
	// descargador terminó bien (#1577).
	if !strings.Contains(line, "fi && sh /tmp/netpulse-install-agent.sh") {
		t.Fatalf("install line does not gate the run on the download:\n%s", line)
	}
}

// #2661: with HTTPS on a private CA, the wget branch verifies the certificate
// or stops. The script runs as root, so it is never fetched unverified.
func TestInstallLineWgetBranchNeverSkipsTheCertificate(t *testing.T) {
	ts, mgr := makeHTTPSTestServer(t)
	enableHTTPS(t, mgr)
	_, _, line := createAgentToken(t, ts, "rt2")

	for _, want := range []string{
		`wget -q --ca-certificate="$NPCA" -O /tmp/netpulse-install-agent.sh`,
		"--server-fp=" + mgr.Fingerprint(),
	} {
		if !strings.Contains(line, want) {
			t.Fatalf("install line lacks %q:\n%s", want, line)
		}
	}
	if strings.Contains(line, "--no-check-certificate") {
		t.Fatalf("install line downloads without checking the certificate:\n%s", line)
	}

	// Run it with a wget that fails, as BusyBox does on the unknown option,
	// and no curl: nothing may be executed and stderr must say why.
	paths := map[string]string{}
	for _, name := range []string{"sh", "env", "mktemp"} {
		p, err := exec.LookPath(name)
		if err != nil {
			t.Skip("needs " + name)
		}
		paths[name] = p
	}
	bin := t.TempDir()
	if err := os.Symlink(paths["mktemp"], filepath.Join(bin, "mktemp")); err != nil {
		t.Fatal(err)
	}
	ran := filepath.Join(bin, "ran")
	for name, body := range map[string]string{"wget": "exit 1", "sh": ": > " + ran} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!"+paths["sh"]+"\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	out, err := exec.Command(paths["env"], "-i", "PATH="+bin, "TMPDIR="+bin, paths["sh"], "-c", line).CombinedOutput()
	if err == nil {
		t.Fatalf("the line succeeded without a verified download:\n%s", out)
	}
	if _, statErr := os.Stat(ran); statErr == nil {
		t.Fatal("the installer ran after a failed download")
	}
	if !strings.Contains(string(out), "install curl") {
		t.Fatalf("the failure does not say what to do:\n%s", out)
	}
}
