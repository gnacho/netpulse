package orchestr

import (
	"encoding/base64"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/gnacho/netpulse/agent/executor"
)

// validateAll ejecuta executor.Validate sobre cada op y falla el test si
// alguna no pasa el allowlist del agente. Garantiza que el plan generado por
// orchestr es ejecutable (contrato orchestr→executor).
func validateAll(t *testing.T, ops []executor.Op) {
	t.Helper()
	for i, op := range ops {
		if err := executor.Validate(op); err != nil {
			t.Errorf("op[%d] kind=%s NO pasa Validate: %v\n  args=%v", i, op.Kind, err, op.Args)
		}
	}
}

func TestAdGuardOpsAbortaSiForkFabricante(t *testing.T) {
	sc := AdGuardScenario{ManagedByFirmware: true}
	_, err := AdGuardOps(AdGuardDesired{Enabled: true}, sc)
	if !errors.Is(err, ErrManagedByFirmware) {
		t.Fatalf("esperaba ErrManagedByFirmware, got %v", err)
	}
}

func TestAdGuardOpsDisable(t *testing.T) {
	ops, err := AdGuardOps(AdGuardDesired{Enabled: false}, AdGuardScenario{Dnsmasq: map[string][]string{"server": {adGuardServer}}})
	if err != nil {
		t.Fatalf("disable inesperado error: %v", err)
	}
	// Sin ops de install/download (solo limpia DNS + para servicio).
	for _, op := range ops {
		if op.Kind == "install" || op.Kind == "apk_install" || op.Kind == "download" {
			t.Errorf("disable no debe instalar: encontró %s", op.Kind)
		}
	}
	// Debe tener uci_delete server + service stop.
	hasDel, hasStop := false, false
	for _, op := range ops {
		if op.Kind == "uci_delete" && op.Args["option"] == "server" {
			hasDel = true
		}
		if op.Kind == "service" && op.Args["action"] == "stop" {
			hasStop = true
		}
	}
	if !hasDel || !hasStop {
		t.Errorf("disable incompleto: hasDel=%v hasStop=%v", hasDel, hasStop)
	}
	validateAll(t, ops)
}

func TestAdGuardOpsEscenarioApk(t *testing.T) {
	sc := AdGuardScenario{Dnsmasq: map[string][]string{}, ApkAvailable: true, Arch: "x86_64", AdguardSuffix: "amd64"}
	ops, err := AdGuardOps(AdGuardDesired{Enabled: true, Port: "5300", UpstreamDNS: "9.9.9.9"}, sc)
	if err != nil {
		t.Fatalf("apk inesperado error: %v", err)
	}
	if ops[0].Kind != "apk_install" || ops[0].Args["package"] != "adguard-home" {
		t.Errorf("primera op debe ser apk_install adguard-home, got %+v", ops[0])
	}
	// Sin download (usa gestor de paquetes).
	for _, op := range ops {
		if op.Kind == "download" || op.Kind == "extract_tarball" || op.Kind == "mv" {
			t.Errorf("apk no debe descargar binario: encontró %s", op.Kind)
		}
	}
	// El reenvío DNS va al puerto DNS fijo (adGuardDNSPort), NO al puerto de la UI.
	// El puerto deseado (5300) solo afecta a la UI (bind_port/tcp_check).
	hasForward := false
	for _, op := range ops {
		if op.Kind == "uci_add_list" && op.Args["option"] == "server" && op.Args["value"] == "127.0.0.1#"+adGuardDNSPort {
			hasForward = true
		}
	}
	if !hasForward {
		t.Errorf("apk debe forwardear DNS al puerto DNS fijo %s, no al de la UI", adGuardDNSPort)
	}
	// El tcp_check de la UI usa el puerto deseado, no el del DNS.
	hasTCP := false
	for _, op := range ops {
		if op.Kind == "tcp_check" && op.Args["port"] == "5300" {
			hasTCP = true
		}
	}
	if !hasTCP {
		t.Error("tcp_check de la UI debe apuntar al puerto 5300 (bind_port)")
	}
	validateAll(t, ops)
}

func TestAdGuardOpsEscenarioOpkg(t *testing.T) {
	sc := AdGuardScenario{Dnsmasq: map[string][]string{}, OpkgAvailable: true, Arch: "mips", AdguardSuffix: "mips"}
	ops, err := AdGuardOps(AdGuardDesired{Enabled: true}, sc)
	if err != nil {
		t.Fatalf("opkg inesperado error: %v", err)
	}
	if ops[0].Kind != "install" || ops[0].Args["package"] != "adguard-home" {
		t.Errorf("primera op debe ser install (opkg) adguard-home, got %+v", ops[0])
	}
	validateAll(t, ops)
}

func TestAdGuardOpsEscenarioNoneBinarioYaPresente(t *testing.T) {
	sc := AdGuardScenario{Dnsmasq: map[string][]string{}, BinaryPresent: true, Arch: "aarch64", AdguardSuffix: "arm64"}
	ops, err := AdGuardOps(AdGuardDesired{Enabled: true}, sc)
	if err != nil {
		t.Fatalf("none inesperado error: %v", err)
	}
	// Sin install ni download (binario ya está).
	for _, op := range ops {
		if op.Kind == "install" || op.Kind == "apk_install" || op.Kind == "download" {
			t.Errorf("none no debe instalar/descargar: encontró %s", op.Kind)
		}
	}
	validateAll(t, ops)
}

func TestAdGuardOpsEscenarioBinary(t *testing.T) {
	sc := AdGuardScenario{Dnsmasq: map[string][]string{}, Arch: "aarch64", AdguardSuffix: "arm64"}
	ops, err := AdGuardOps(AdGuardDesired{Enabled: true, Port: "3000", UpstreamDNS: "1.1.1.1"}, sc)
	if err != nil {
		t.Fatalf("binary inesperado error: %v", err)
	}
	// Secuencia esperada: download → extract → mv → chmod → write_file config
	// → write_file init.d → chmod init.d → enable → start → tcp_check UI →
	// tcp_check DNS → server + noresolv + marca → commit → dnsmasq restart.
	kinds := make([]string, len(ops))
	for i, op := range ops {
		kinds[i] = op.Kind
	}
	wantSeq := []string{"download", "extract_tarball", "mv", "chmod", "write_file", "write_file", "chmod", "service", "service", "tcp_check", "tcp_check", "uci_add_list", "uci_set", "uci_set", "uci_commit", "service"}
	if len(kinds) != len(wantSeq) {
		t.Fatalf("binary plan length: got %d want %d\nkinds: %v", len(kinds), len(wantSeq), kinds)
	}
	for i, want := range wantSeq {
		if kinds[i] != want {
			t.Errorf("binary step %d: got %s want %s\nfull: %v", i, kinds[i], want, kinds)
		}
	}
	validateAll(t, ops)
}

func TestAdGuardOpsBinaryURLContieneVersionYSuffix(t *testing.T) {
	sc := AdGuardScenario{Dnsmasq: map[string][]string{}, Arch: "aarch64", AdguardSuffix: "arm64"}
	ops, err := AdGuardOps(AdGuardDesired{Enabled: true}, sc)
	if err != nil {
		t.Fatalf("binary inesperado error: %v", err)
	}
	if len(ops) == 0 || ops[0].Kind != "download" {
		t.Fatal("primera op debe ser download")
	}
	url := ops[0].Args["url"]
	if !strings.Contains(url, adguardVersion) {
		t.Errorf("URL no contiene versión %s: %s", adguardVersion, url)
	}
	if !strings.Contains(url, "_arm64.tar.gz") {
		t.Errorf("URL no contiene suffix arm64: %s", url)
	}
	// Validate pasa (allowlist de URL).
	if err := executor.Validate(ops[0]); err != nil {
		t.Errorf("download op no valida: %v", err)
	}
}

func TestAdGuardOpsBinaryFallbackSuffix(t *testing.T) {
	// Arch desconocida → fallback "arm64" en la URL (no rompe, el plan sigue
	// siendo válido; fallaría en apply-time si la arch real no es arm64).
	sc := AdGuardScenario{Dnsmasq: map[string][]string{}, Arch: "exotic", AdguardSuffix: ""}
	ops, err := AdGuardOps(AdGuardDesired{Enabled: true}, sc)
	if err != nil {
		t.Fatalf("binary fallback inesperado error: %v", err)
	}
	if !strings.Contains(ops[0].Args["url"], "_arm64.tar.gz") {
		t.Errorf("fallback URL debe usar arm64: %s", ops[0].Args["url"])
	}
	validateAll(t, ops)
}

func TestAdGuardOpsDNSForwardMatchConfigBinary(t *testing.T) {
	// Regresión issue #269: el puerto que dnsmasq reenvía (127.0.0.1#X) debe
	// coincidir con el dns.port de la config de AdGuard, y el DNS no debe
	// chocar con la UI (bind_port). Antes reenviaba al puerto de la UI.
	sc := AdGuardScenario{Dnsmasq: map[string][]string{}, Arch: "aarch64", AdguardSuffix: "arm64"}
	ops, err := AdGuardOps(AdGuardDesired{Enabled: true, Port: "3000", UpstreamDNS: "1.1.1.1"}, sc)
	if err != nil {
		t.Fatalf("binary inesperado error: %v", err)
	}

	// puerto de reenvío dnsmasq
	var fwdPort string
	for _, op := range ops {
		if op.Kind == "uci_add_list" && op.Args["option"] == "server" {
			fwdPort = strings.TrimPrefix(op.Args["value"], "127.0.0.1#")
		}
	}
	if fwdPort == "" {
		t.Fatal("no se encontró op uci_add_list server de reenvío")
	}
	if fwdPort != adGuardDNSPort {
		t.Errorf("dnsmasq reenvía a %q, esperado %q", fwdPort, adGuardDNSPort)
	}

	// puerto de la UI (bind_port / tcp_check) debe ser distinto del DNS
	var uiPort string
	for _, op := range ops {
		if op.Kind == "tcp_check" && uiPort == "" {
			uiPort = op.Args["port"]
		}
	}
	if uiPort == fwdPort {
		t.Errorf("UI y DNS comparten puerto %q: colisión", uiPort)
	}

	// la config embebida debe tener dns.port == fwdPort
	for _, op := range ops {
		if op.Kind == "write_file" && strings.Contains(op.Args["path"], "AdGuardHome.yaml") {
			raw, err := base64.StdEncoding.DecodeString(op.Args["content_b64"])
			if err != nil {
				t.Fatalf("config no es base64 válido: %v", err)
			}
			if !strings.Contains(string(raw), "  port: "+fwdPort) {
				t.Errorf("config dns.port no coincide con reenvío %q\nconfig:\n%s", fwdPort, raw)
			}
			if !strings.Contains(string(raw), "  port: 53") {
				t.Errorf("config no debe usar el puerto fijo 53 (mal):\n%s", raw)
			}
		}
	}
	validateAll(t, ops)
}

// dnsmasqAfter aplica a una copia de opts las ops que tocan dnsmasq, con la
// semántica de uci: borrar una opción que no existe es un error.
func dnsmasqAfter(t *testing.T, opts map[string][]string, ops []executor.Op) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for k, v := range opts {
		out[k] = v
	}
	for _, op := range ops {
		opt := op.Args["option"]
		switch op.Kind {
		case "uci_set":
			out[opt] = []string{op.Args["value"]}
		case "uci_add_list":
			out[opt] = append(append([]string{}, out[opt]...), op.Args["value"])
		case "uci_delete":
			if _, ok := out[opt]; !ok {
				t.Errorf("uci_delete de %q, que no existe", opt)
			}
			delete(out, opt)
		}
	}
	return out
}

func TestAdGuardKeepsTheUserDnsmasqOptions(t *testing.T) {
	mark := adGuardNoResolvMark
	cases := []struct {
		name                     string
		before, enabled, restore map[string][]string
	}{
		{"por defecto",
			map[string][]string{},
			map[string][]string{"server": {adGuardServer}, "noresolv": {"1"}, mark: {"1"}},
			map[string][]string{}},
		{"servers del usuario",
			map[string][]string{"server": {"/lan/192.0.2.1", "192.0.2.53"}},
			map[string][]string{"server": {"/lan/192.0.2.1", "192.0.2.53", adGuardServer}, "noresolv": {"1"}, mark: {"1"}},
			map[string][]string{"server": {"/lan/192.0.2.1", "192.0.2.53"}}},
		{"noresolv del usuario",
			map[string][]string{"noresolv": {"1"}, "server": {"192.0.2.53"}},
			map[string][]string{"noresolv": {"1"}, "server": {"192.0.2.53", adGuardServer}},
			map[string][]string{"noresolv": {"1"}, "server": {"192.0.2.53"}}},
		{"restos de una versión anterior",
			map[string][]string{"no_resolv": {"1"}, "server": {adGuardServer}},
			map[string][]string{"server": {adGuardServer}, "noresolv": {"1"}, mark: {"1"}},
			map[string][]string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sc := AdGuardScenario{BinaryPresent: true, Dnsmasq: c.before}
			ops, err := AdGuardOps(AdGuardDesired{Enabled: true}, sc)
			if err != nil {
				t.Fatal(err)
			}
			validateAll(t, ops)
			sc.Dnsmasq = dnsmasqAfter(t, c.before, ops)
			if !reflect.DeepEqual(sc.Dnsmasq, c.enabled) {
				t.Errorf("activado: got %v want %v", sc.Dnsmasq, c.enabled)
			}
			again, _ := AdGuardOps(AdGuardDesired{Enabled: true}, sc)
			if got := dnsmasqAfter(t, sc.Dnsmasq, again); !reflect.DeepEqual(got, c.enabled) {
				t.Errorf("activado dos veces: got %v want %v", got, c.enabled)
			}
			ops, err = AdGuardOps(AdGuardDesired{}, sc)
			if err != nil {
				t.Fatal(err)
			}
			validateAll(t, ops)
			sc.Dnsmasq = dnsmasqAfter(t, sc.Dnsmasq, ops)
			if !reflect.DeepEqual(sc.Dnsmasq, c.restore) {
				t.Errorf("desactivado: got %v want %v", sc.Dnsmasq, c.restore)
			}
			ops, _ = AdGuardOps(AdGuardDesired{}, sc)
			if got := dnsmasqAfter(t, sc.Dnsmasq, ops); !reflect.DeepEqual(got, c.restore) {
				t.Errorf("desactivado dos veces: got %v want %v", got, c.restore)
			}
		})
	}
}

// AdGuard tiene que contestar antes de que dnsmasq dependa de él.
func TestAdGuardChecksDNSBeforeTouchingDnsmasq(t *testing.T) {
	for _, sc := range []AdGuardScenario{{BinaryPresent: true}, {ApkAvailable: true}, {OpkgAvailable: true}, {AdguardSuffix: "arm64"}} {
		sc.Dnsmasq = map[string][]string{}
		ops, err := AdGuardOps(AdGuardDesired{Enabled: true}, sc)
		if err != nil {
			t.Fatal(err)
		}
		checked := false
		for _, op := range ops {
			if op.Kind == "tcp_check" && op.Args["port"] == adGuardDNSPort {
				checked = true
			}
			if op.Args["config"] == "dhcp" && !checked {
				t.Errorf("%s: %s antes de comprobar el DNS", sc.InstallMethod(), op.Kind)
			}
		}
	}
}

func TestAdGuardRefusesWhatItCannotKeep(t *testing.T) {
	if _, err := AdGuardOps(AdGuardDesired{}, AdGuardScenario{}); err == nil {
		t.Error("sin leer dnsmasq no debe haber plan")
	}
	sc := AdGuardScenario{Dnsmasq: map[string][]string{"server": {adGuardServer, "192.0.2.1@eth0"}}}
	if _, err := AdGuardOps(AdGuardDesired{}, sc); err == nil {
		t.Error("un server que el agente no admite debe parar el plan, no perderse")
	}
}
