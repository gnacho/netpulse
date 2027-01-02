package openwrtpkg

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// #2665: the SDK can come from a mirror, but it is always checked against the
// sha256sums of the official server.
func TestSDKDownloadFallsBackToAMirror(t *testing.T) {
	for _, tool := range []string{"bash", "curl", "tar", "zstd"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	const (
		dir  = "/releases/25.12.5/targets/x86/64/"
		name = "openwrt-sdk-25.12.5-x86-64_gcc-14.3.0_musl.Linux-x86_64"
	)
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, name, "marker"), []byte("good"), 0o644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(src, "sdk.tar.zst")
	if out, err := exec.Command("tar", "--zstd", "-cf", archive, "-C", src, name).CombinedOutput(); err != nil {
		t.Fatalf("tar: %v: %s", err, out)
	}
	good, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	sums := fmt.Sprintf("%064d *config.buildinfo\n%x *%s.tar.zst\n", 0, sha256.Sum256(good), name)

	// A nil archive answers 503.
	serve := func(prefix, sums string, archive []byte) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == prefix+dir+"sha256sums" && sums != "":
				_, _ = w.Write([]byte(sums))
			case r.URL.Path == prefix+dir+name+".tar.zst" && archive != nil:
				_, _ = w.Write(archive)
			default:
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
			}
		}))
		t.Cleanup(srv.Close)
		return srv.URL + prefix
	}
	altered := append([]byte("altered"), good...)
	alteredSums := fmt.Sprintf("%x *%s.tar.zst\n", sha256.Sum256(altered), name)

	cases := map[string]struct {
		official string
		mirrors  []string
		ok       bool
	}{
		"official server works":   {serve("", sums, good), nil, true},
		"official archive down":   {serve("", sums, nil), []string{serve("/openwrt", "", good)}, true},
		"first mirror is altered": {serve("", sums, nil), []string{serve("/a", alteredSums, altered), serve("/b", "", good)}, true},
		"only an altered mirror":  {serve("", sums, nil), []string{serve("/openwrt", alteredSums, altered)}, false},
		"no official checksums":   {serve("", "", nil), []string{serve("/openwrt", sums, good)}, false},
	}
	sdk, err := filepath.Abs("../../../deploy/openwrt/sdk.sh")
	if err != nil {
		t.Fatal(err)
	}
	for label, c := range cases {
		t.Run(label, func(t *testing.T) {
			t.Parallel()
			work := t.TempDir()
			cmd := exec.Command("bash", "-euo", "pipefail", "-c",
				`SDK_RETRY_DELAY=1 SDK_MIRRORS="$4"; . "$1"; download_verified_sdk "$2" "$3"`,
				"sdk-test", sdk, c.official+dir, work, strings.Join(c.mirrors, " "))
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err := cmd.Run()
			if !c.ok {
				if err == nil {
					t.Fatalf("an SDK without a valid checksum was accepted\n%s", stderr.String())
				}
				return
			}
			if err != nil {
				t.Fatalf("%v\n%s", err, stderr.String())
			}
			got, err := os.ReadFile(filepath.Join(strings.TrimSpace(stdout.String()), "marker"))
			if err != nil || string(got) != "good" {
				t.Fatalf("marker = %q, %v", got, err)
			}
		})
	}
}
