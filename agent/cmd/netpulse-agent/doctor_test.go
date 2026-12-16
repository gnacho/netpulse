package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gnacho/netpulse/agent/runtime"
)

func TestConfigChecks(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, "agent.conf")
	if err := os.WriteFile(envPath, []byte("NETPULSE_SERVER=x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	token64 := strings.Repeat("ab", 32)
	base := map[string]string{
		"NETPULSE_SERVER": "https://netpulse.example:3000",
		"NETPULSE_TOKEN":  token64,
		"NETPULSE_SLUG":   "rt1",
	}
	byKey := func(checks []doctorCheck) map[string]doctorCheck {
		m := map[string]doctorCheck{}
		for _, c := range checks {
			m[c.Key] = c
		}
		return m
	}

	m := byKey(configChecks(base, envPath))
	if !m["config_file"].OK || !m["server"].OK || !m["slug"].OK || !m["token"].OK {
		t.Fatalf("config valida no deberia fallar: %+v", m)
	}
	if m["tls_pin"].OK {
		t.Fatalf("https sin pin deberia fallar: %+v", m["tls_pin"])
	}
	for _, c := range configChecks(base, envPath) {
		if strings.Contains(c.Detail, token64) {
			t.Fatalf("el detalle no debe imprimir el token: %+v", c)
		}
	}

	withPin := map[string]string{}
	for k, v := range base {
		withPin[k] = v
	}
	withPin["NETPULSE_SERVER_FP"] = strings.Repeat("cd", 32)
	if m := byKey(configChecks(withPin, envPath)); !m["tls_pin"].OK {
		t.Fatalf("https con pin deberia pasar: %+v", m["tls_pin"])
	}

	bad := map[string]string{"NETPULSE_SERVER": "http://10.0.0.5:3000", "NETPULSE_TOKEN": "short", "NETPULSE_SLUG": "rt1"}
	badChecks := byKey(configChecks(bad, filepath.Join(dir, "nope")))
	if badChecks["token"].OK || badChecks["tls_plain_http"].OK {
		t.Fatalf("config invalida deberia marcar fallos: %+v", badChecks)
	}
	// Sin fichero pero con lo esencial en el entorno: se avisa en el detalle y no falla.
	if !badChecks["config_file"].OK || !strings.Contains(badChecks["config_file"].Detail, "not found") {
		t.Fatalf("config_file con entorno: %+v", badChecks["config_file"])
	}
}

func TestConfigSnapshotPrecedence(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, "agent.conf")
	if err := os.WriteFile(envPath, []byte("NETPULSE_SERVER=http://from-file\nNETPULSE_SLUG=file-slug\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NETPULSE_SERVER", "http://from-env")
	t.Setenv("NETPULSE_SLUG", "")
	snap, path := runtime.ConfigSnapshot(envPath)
	if path != envPath {
		t.Fatalf("path = %q", path)
	}
	if snap["NETPULSE_SERVER"] != "http://from-env" {
		t.Fatalf("env debe ganar al fichero: %q", snap["NETPULSE_SERVER"])
	}
	if snap["NETPULSE_SLUG"] != "file-slug" {
		t.Fatalf("el fichero debe rellenar lo que falta: %q", snap["NETPULSE_SLUG"])
	}
}

func TestServerChecks(t *testing.T) {
	token := strings.Repeat("ab", 32)
	var gotAuth string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/api/agents/rt1/stream":
			gotAuth = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()
	snap := map[string]string{
		"NETPULSE_SERVER": ts.URL,
		"NETPULSE_SLUG":   "rt1",
		"NETPULSE_TOKEN":  token,
	}
	checks := serverChecks(context.Background(), snap)
	if len(checks) != 2 || !checks[0].OK || !checks[1].OK {
		t.Fatalf("serverChecks = %+v, esperaba health y stream OK", checks)
	}
	if gotAuth != "Bearer "+token {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	if !strings.Contains(checks[1].Detail, "200") {
		t.Fatalf("detalle del stream = %q", checks[1].Detail)
	}

	// Token rechazado: el stream falla con 401 y se dice asi.
	ts401 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer ts401.Close()
	bad := map[string]string{"NETPULSE_SERVER": ts401.URL, "NETPULSE_SLUG": "rt1", "NETPULSE_TOKEN": token}
	checks = serverChecks(context.Background(), bad)
	if !checks[0].OK || checks[1].OK || !strings.Contains(checks[1].Detail, "401") {
		t.Fatalf("serverChecks 401 = %+v", checks)
	}

	// Sin servidor configurado: no se inventa nada.
	checks = serverChecks(context.Background(), map[string]string{})
	for _, c := range checks {
		if c.OK {
			t.Fatalf("sin servidor no deberia pasar: %+v", c)
		}
	}
}

func TestDoctorReportLine(t *testing.T) {
	line := doctorReport("3.0.57", "rt1", "OpenWrt", "Netgear R7800", "OpenWrt 24.10.8", "6.6.1", 5, 2)
	for _, want := range []string{
		"netpulse-agent=3.0.57", "host=rt1", "board=OpenWrt", "model=Netgear_R7800",
		"release=OpenWrt_24.10.8", "kernel=6.6.1", "checks_ok=5", "checks_fail=2",
	} {
		if !strings.Contains(line, want) {
			t.Errorf("report %q no contiene %q", line, want)
		}
	}
	if strings.Contains(line, "token") {
		t.Errorf("el report no debe mencionar el token: %q", line)
	}
}

func TestDoctorJSONOutputShape(t *testing.T) {
	res := doctorResult{
		Version: "3.0.57",
		Time:    "2026-12-16T00:00:00Z",
		OK:      false,
		Checks: []doctorCheck{
			{Key: "server", OK: true, Detail: "http://x"},
			{Key: "token", OK: false, Detail: "missing"},
		},
		Report: "netpulse-agent=3.0.57",
	}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back["ok"] != false || back["report"] != "netpulse-agent=3.0.57" {
		t.Fatalf("json = %s", b)
	}
	checks, _ := back["checks"].([]any)
	if len(checks) != 2 {
		t.Fatalf("checks = %v", back["checks"])
	}
}

func TestRunDoctorBadFlag(t *testing.T) {
	if code := runDoctor([]string{"--no-such-flag"}, io.Discard); code != 2 {
		t.Fatalf("flag invalido: code = %d, esperaba 2", code)
	}
}
