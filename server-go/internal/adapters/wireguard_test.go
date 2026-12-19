// wireguard_test.go — tests de parseo del adapter WireGuard (issue #659):
// resolución del nombre del peer por la option `description` de UCI.
package adapters

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestParseWGUciDescs(t *testing.T) {
	uci := `network.wg0=interface
network.wg0.proto='wireguard'
network.wg0.private_key='x'
network.peer1=wireguard_wg0
network.peer1.public_key='AAA='
network.peer1.allowed_ips='10.0.0.2/32'
network.peer1.description='iPhone'
network.peer2=wireguard_wg0
network.peer2.public_key='BBB='
network.peer2.allowed_ips='10.1.0.0/24'
network.peer2.description='Site A'
network.peer3=wireguard_wg0
network.peer3.public_key='CCC='
network.peer3.allowed_ips='10.0.0.4/32'`

	descs := parseWGUciDescs(uci)

	cases := map[string]string{
		"AAA=":        "iPhone",
		"10.0.0.2":    "iPhone", // allowed_ip /32 normalizada
		"BBB=":        "Site A",
		"10.1.0.0/24": "Site A", // allowed_ip /24 → clave tal cual (solo se recorta /32)
		"CCC=":        "",
		"10.0.0.4":    "", // peer sin description → descartado
		"peerX=":      "",
		"10.0.0.99":   "",
	}
	for key, want := range cases {
		if got := descs[key]; got != want {
			t.Errorf("descs[%q] = %q, want %q", key, got, want)
		}
	}
}

func TestSplitWGUci(t *testing.T) {
	out := "peer-a\tAAA=\t10.0.0.2/32\n===NETPULSE_UCI===\nnetwork.wg0=interface\n===NETPULSE_GL===\nwireguard_server.peer_1.name='Nacho'\n"
	dump, uci, gl := splitWGParts(out)
	if dump != "peer-a\tAAA=\t10.0.0.2/32\n" {
		t.Errorf("dump = %q, want dump", dump)
	}
	if uci != "network.wg0=interface" {
		t.Errorf("uci = %q, want uci sin salto final", uci)
	}
	if gl != "wireguard_server.peer_1.name='Nacho'\n" {
		t.Errorf("gl = %q, want sección wireguard_server", gl)
	}

	// Sin marker GL: la parte UCI conserva todo y gl queda vacío (routers
	// no-GL.iNet no emiten nada tras el segundo marker).
	dump, uci, gl = splitWGParts("solo-dump\n===NETPULSE_UCI===\nnetwork.wg0=interface\n")
	if dump != "solo-dump\n" || uci != "network.wg0=interface\n" || gl != "" {
		t.Errorf("sin marker GL: dump=%q uci=%q gl=%q", dump, uci, gl)
	}

	// Sin markers: todo es dump.
	dump, uci, gl = splitWGParts("solo-dump\n")
	if dump != "solo-dump\n" || uci != "" || gl != "" {
		t.Errorf("sin marker: dump=%q uci=%q gl=%q, want dump con resto vacío", dump, uci, gl)
	}
}

func TestWGStatsCommand(t *testing.T) {
	cmd := wgStatsCommand("wg0")
	if !contains(cmd, "wg show wg0 dump") {
		t.Errorf("comando no incluye el dump de la interfaz: %q", cmd)
	}
	if !contains(cmd, "===NETPULSE_UCI===") {
		t.Errorf("comando no incluye el marker UCI: %q", cmd)
	}
	if !contains(cmd, wgGlMarker) {
		t.Errorf("comando no incluye el marker wireguard_server: %q", cmd)
	}
	if !contains(cmd, "wireguard_server") || !contains(cmd, "grep") {
		t.Errorf("comando no vuelca wireguard_server filtrado: %q", cmd)
	}
	if contains(cmd, "private_key") {
		t.Errorf("el comando no debe mencionar private_key: %q", cmd)
	}
	if !contains(cmd, "exit $rc") {
		t.Errorf("comando no preserva el exit de wg: %q", cmd)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// --- Descubrimiento multi-interfaz (#713) ---

// fakeWGRunner implementa sshRunner: responde por comando vía un handler y
// registra los comandos ejecutados para poder afirmar qué se sondeó.
type fakeWGRunner struct {
	run   func(cmd string) (string, error)
	calls []string
}

func (f *fakeWGRunner) Run(host, cmd string, timeout time.Duration) (string, error) {
	f.calls = append(f.calls, cmd)
	if f.run == nil {
		return "", nil
	}
	return f.run(cmd)
}

// wgPeerDump construye la salida de `wg show <iface> dump`: una línea de
// interfaz (ignorada por ParseWGDump) y una línea por peer (8 campos TSV).
func wgPeerDump(iface string, peers ...string) string {
	out := iface + "\tPRIVKEY\t\t51820\n"
	for _, p := range peers {
		out += p + "\n"
	}
	return out
}

// wgPeerLine construye la línea de un peer (8 campos TSV).
func wgPeerLine(pubkey, allowedIPs, handshake string) string {
	return fmt.Sprintf("%s\t\t(none)\t%s\t%s\t1000\t2000\t25", pubkey, allowedIPs, handshake)
}

// wgStatsOutput compone la salida combinada dump + marker + UCI que
// GetWireGuardStats espera del comando de stats.
func wgStatsOutput(dump, uci string) string {
	return dump + wgUciMarker + "\n" + uci
}

// wgStatsOutputGL añade el volcado filtrado de wireguard_server tras el
// segundo marker (formato real del comando tras #1433).
func wgStatsOutputGL(dump, uci, gl string) string {
	return wgStatsOutput(dump, uci) + "\n" + wgGlMarker + "\n" + gl
}

func TestParseWGServerNames(t *testing.T) {
	// Volcado REAL (filtrado) de un Flint2 GL.iNet: solo name/public_key/
	// client_ip; las private_key nunca salen del router.
	gl := `wireguard_server.peer_659.name='Nacho Serra'
wireguard_server.peer_659.peer_id='659'
wireguard_server.peer_659.public_key='WKja9B/ZIjO2xkTS5P4X5iMuKLw0Q8wRGeMewOABNWI='
wireguard_server.peer_659.client_ip='10.0.0.2/24'
wireguard_server.peer_7607.name='Alvaro'
wireguard_server.peer_7607.public_key='LwjAqGFYTNo8+Hxo+hZjmiT6vgZXyQq/rJJH3upjzQc='
wireguard_server.peer_7607.client_ip='10.0.0.3/24'
wireguard_server.peer_780.name=''
wireguard_server.peer_780.public_key='NbWwCCTAQj49uLrXPTCcKr+CmPrFehScgOLiisNjRm0='
wireguard_server.peer_780.client_ip='10.0.0.6/24'
wireguard_server.main_server=server
wireguard_server.main_server.private_key='NO-DEBE-APARECER'`

	names := parseWGServerNames(gl)

	cases := map[string]string{
		"WKja9B/ZIjO2xkTS5P4X5iMuKLw0Q8wRGeMewOABNWI=": "Nacho Serra",
		"10.0.0.2": "Nacho Serra", // client_ip normalizada
		"LwjAqGFYTNo8+Hxo+hZjmiT6vgZXyQq/rJJH3upjzQc=": "Alvaro",
		"10.0.0.3": "Alvaro",
		"NbWwCCTAQj49uLrXPTCcKr+CmPrFehScgOLiisNjRm0=": "", // name vacío → descartado
		"10.0.0.6":         "",
		"NO-DEBE-APARECER": "",
	}
	for key, want := range cases {
		if got := names[key]; got != want {
			t.Errorf("names[%q] = %q, want %q", key, got, want)
		}
	}
}

func TestGetWireGuardStatsGLServerNames(t *testing.T) {
	// #1433: en firmware GL.iNet los peers NO están en uci show network (el
	// servidor WG usa proto propietario 'wgserver'); los nombres viven en
	// wireguard_server y deben resolver igual que la description UCI.
	dump := wgPeerDump("wgserver", wgPeerLine("WKja9B/ZIjO2xkTS5P4X5iMuKLw0Q8wRGeMewOABNWI=", "10.0.0.2/32", "0"))
	gl := "wireguard_server.peer_659.name='Nacho Serra'\nwireguard_server.peer_659.public_key='WKja9B/ZIjO2xkTS5P4X5iMuKLw0Q8wRGeMewOABNWI='\nwireguard_server.peer_659.client_ip='10.0.0.2/24'\n"
	f := &fakeWGRunner{run: func(cmd string) (string, error) {
		switch {
		case cmd == wgListCommand:
			return "wgserver\n", nil
		case strings.Contains(cmd, "wg show wgserver dump"):
			return wgStatsOutputGL(dump, "", gl), nil
		}
		return "", fmt.Errorf("comando inesperado: %s", cmd)
	}}
	stats, err := GetWireGuardStats(f, "host", "auto", "", nil, nil)
	if err != nil {
		t.Fatalf("GetWireGuardStats: %v", err)
	}
	if len(stats.Peers) != 1 {
		t.Fatalf("len(Peers) = %d, want 1", len(stats.Peers))
	}
	if p := stats.Peers[0]; p.Name != "Nacho Serra" {
		t.Errorf("Name = %q, want Nacho Serra (wireguard_server)", p.Name)
	}
	// El comando sondeado debe filtrar las options en el router (nunca
	// vuelca private_key).
	var sawGlCmd bool
	for _, c := range f.calls {
		if strings.Contains(c, "wireguard_server") && strings.Contains(c, "grep") {
			sawGlCmd = true
		}
		if strings.Contains(c, "private_key") {
			t.Errorf("el comando exfiltra private_key: %q", c)
		}
	}
	if !sawGlCmd {
		t.Errorf("ninguna llamada vuelca wireguard_server filtrado: %v", f.calls)
	}
}

func TestGetWireGuardStatsUciDescWinsOverGL(t *testing.T) {
	// description UCI (OpenWrt estándar) pisa al name de wireguard_server.
	dump := wgPeerDump("wg0", wgPeerLine("AAA=", "10.0.0.2/32", "0"))
	uci := "network.peer1=wireguard_wg0\nnetwork.peer1.public_key='AAA='\nnetwork.peer1.allowed_ips='10.0.0.2/32'\nnetwork.peer1.description='iPhone'\n"
	gl := "wireguard_server.peer_1.name='Otro nombre'\nwireguard_server.peer_1.public_key='AAA='\nwireguard_server.peer_1.client_ip='10.0.0.2/24'\n"
	f := &fakeWGRunner{run: func(cmd string) (string, error) {
		switch {
		case cmd == wgListCommand:
			return "wg0\n", nil
		case strings.Contains(cmd, "wg show wg0 dump"):
			return wgStatsOutputGL(dump, uci, gl), nil
		}
		return "", fmt.Errorf("comando inesperado: %s", cmd)
	}}
	stats, err := GetWireGuardStats(f, "host", "auto", "", nil, nil)
	if err != nil {
		t.Fatalf("GetWireGuardStats: %v", err)
	}
	if len(stats.Peers) != 1 {
		t.Fatalf("len(Peers) = %d, want 1", len(stats.Peers))
	}
	if p := stats.Peers[0]; p.Name != "iPhone" {
		t.Errorf("Name = %q, want iPhone (description UCI pisa a wireguard_server)", p.Name)
	}
}

func TestParseWGInterfaces(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"wg0\n", []string{"wg0"}},
		{"wg0 wg1 wg2\n", []string{"wg0", "wg1", "wg2"}},
		{"  wg0\t wg1 \n", []string{"wg0", "wg1"}},
		{"", []string{}},
		{"   \n", []string{}},
	}
	for _, c := range cases {
		got := parseWGInterfaces(c.in)
		if len(got) != len(c.want) {
			t.Errorf("parseWGInterfaces(%q) = %v, want %v", c.in, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("parseWGInterfaces(%q)[%d] = %q, want %q", c.in, i, got[i], c.want[i])
			}
		}
	}
}

func TestWGInterfacesFilter(t *testing.T) {
	// Filtro explícito: no se ejecuta ningún comando en el router.
	f := &fakeWGRunner{}
	for _, tc := range []struct {
		iface string
		want  []string
	}{
		{"wg0", []string{"wg0"}},
		{"wg0,wg1", []string{"wg0", "wg1"}},
		{" wg0 , wg1 , ", []string{"wg0", "wg1"}},
	} {
		got := wgInterfaces(f, "host", tc.iface)
		if len(got) != len(tc.want) {
			t.Errorf("wgInterfaces(%q) = %v, want %v", tc.iface, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("wgInterfaces(%q)[%d] = %q, want %q", tc.iface, i, got[i], tc.want[i])
			}
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("filtro explícito no debe sondear el router, llamadas: %v", f.calls)
	}

	// auto / vacío: descubre con `wg show interfaces` + `awg show interfaces`.
	for _, iface := range []string{"auto", ""} {
		f := &fakeWGRunner{run: func(cmd string) (string, error) {
			return "wg0 wg1\n", nil
		}}
		got := wgInterfaces(f, "host", iface)
		if len(got) != 2 || got[0] != "wg0" || got[1] != "wg1" {
			t.Errorf("wgInterfaces(%q) = %v, want [wg0 wg1]", iface, got)
		}
		if len(f.calls) != 2 || f.calls[0] != wgListCommand || f.calls[1] != awgListCommand {
			t.Errorf("wgInterfaces(%q) llamadas = %v, want [%s %s]", iface, f.calls, wgListCommand, awgListCommand)
		}
	}
}

func TestWGInterfacesAmneziaWG(t *testing.T) {
	// #776: AmneziaWG vive en su propia familia netlink; `wg` no lista nada
	// (o ni siquiera existe awg), `awg` lista wg_srv.
	f := &fakeWGRunner{run: func(cmd string) (string, error) {
		switch cmd {
		case wgListCommand:
			return "\n", nil // sin interfaces wireguard estándar
		case awgListCommand:
			return "wg_srv\n", nil
		}
		return "", fmt.Errorf("comando inesperado: %s", cmd)
	}}
	got := wgInterfaces(f, "host", "auto")
	if len(got) != 1 || got[0] != "wg_srv" {
		t.Errorf("wgInterfaces(auto) = %v, want [wg_srv]", got)
	}

	// Mixto: una interfaz estándar + una AmneziaWG, sin duplicados.
	f = &fakeWGRunner{run: func(cmd string) (string, error) {
		switch cmd {
		case wgListCommand:
			return "wg0\n", nil
		case awgListCommand:
			return "wg0 wg_srv\n", nil
		}
		return "", fmt.Errorf("comando inesperado: %s", cmd)
	}}
	got = wgInterfaces(f, "host", "auto")
	if len(got) != 2 || got[0] != "wg0" || got[1] != "wg_srv" {
		t.Errorf("wgInterfaces(auto) mixto = %v, want [wg0 wg_srv]", got)
	}

	// `awg` no instalado (fork puro): el error se trata como "sin interfaces".
	f = &fakeWGRunner{run: func(cmd string) (string, error) {
		if cmd == awgListCommand {
			return "", fmt.Errorf("ash: awg: not found")
		}
		return "wg0\n", nil
	}}
	got = wgInterfaces(f, "host", "auto")
	if len(got) != 1 || got[0] != "wg0" {
		t.Errorf("wgInterfaces(auto) sin awg = %v, want [wg0]", got)
	}
}

// remoteCommandError imita el error del pool cuando el comando SÍ se ejecutó en
// el router y salió con código distinto de cero (mismo envoltorio que `run`).
func remoteCommandError(msg string) error {
	return fmt.Errorf("ssh host: %w: %s", &ssh.ExitError{Waitmsg: ssh.Waitmsg{}}, msg)
}

// unreachableError imita un fallo ANTES de ejecutar nada: credencial rechazada
// o host en backoff. No es un exit status y no dice nada del router.
func unreachableError() error {
	return errors.New("ssh host: en backoff tras 3 fallos")
}

// #2041: si el listado no se pudo ejecutar (sin credencial SSH autorizada en el
// router, host en backoff, timeout) no hay evidencia de ninguna interfaz. El
// wg0 inventado fijaba la penalización de la nota de salud (#1442) para
// siempre, porque la guarda solo se salta la penalización con Interface vacío.
func TestWGInterfacesNotExecutedNoFallback(t *testing.T) {
	f := &fakeWGRunner{run: func(cmd string) (string, error) {
		return "", unreachableError()
	}}
	got := wgInterfaces(f, "host", "auto")
	if len(got) != 0 {
		t.Fatalf("wgInterfaces(auto) sin poder ejecutar = %v, want ninguna interfaz", got)
	}

	// Y el efecto que importa: la nota de salud no penaliza.
	stats, err := GetWireGuardStats(f, "host", "auto", "", nil, nil)
	if err != nil {
		t.Fatalf("GetWireGuardStats: %v", err)
	}
	if stats.Interface != "" {
		t.Errorf("Interface = %q, want \"\" (sin evidencia de interfaz)", stats.Interface)
	}
	if stats.Status != "inactive" {
		t.Errorf("Status = %q, want inactive", stats.Status)
	}
	if h := computeHealth(nil, nil, stats, nil); h.Score != 100 {
		t.Errorf("health = %d, want 100 (sin WireGuard no hay penalización, %+v)", h.Score, h.Breakdown)
	}
}

func TestGetWireGuardStatsSingleInterface(t *testing.T) {
	dump := wgPeerDump("wg0", wgPeerLine("AAA=", "10.0.0.2/32", fmt.Sprintf("%d", time.Now().Unix()-10)))
	uci := "network.peer1=wireguard_wg0\nnetwork.peer1.public_key='AAA='\nnetwork.peer1.allowed_ips='10.0.0.2/32'\nnetwork.peer1.description='iPhone'\n"
	f := &fakeWGRunner{run: func(cmd string) (string, error) {
		switch {
		case cmd == wgListCommand:
			return "wg0\n", nil
		case strings.Contains(cmd, "wg show wg0 dump"):
			return wgStatsOutput(dump, uci), nil
		}
		return "", fmt.Errorf("comando inesperado: %s", cmd)
	}}
	stats, err := GetWireGuardStats(f, "host", "auto", "", nil, nil)
	if err != nil {
		t.Fatalf("GetWireGuardStats: %v", err)
	}
	if stats.Interface != "wg0" {
		t.Errorf("Interface = %q, want wg0", stats.Interface)
	}
	if stats.Status != "active" {
		t.Errorf("Status = %q, want active", stats.Status)
	}
	if len(stats.Peers) != 1 {
		t.Fatalf("len(Peers) = %d, want 1", len(stats.Peers))
	}
	p := stats.Peers[0]
	if p.Name != "iPhone" {
		t.Errorf("Name = %q, want iPhone", p.Name)
	}
	if p.TunnelIP != "10.0.0.2" {
		t.Errorf("TunnelIP = %q, want 10.0.0.2", p.TunnelIP)
	}
	if p.ID != "peer-1" {
		t.Errorf("ID = %q, want peer-1", p.ID)
	}
	if !p.Active {
		t.Errorf("Active = false, want true (handshake reciente)")
	}
}

func TestGetWireGuardStatsMultipleInterfaces(t *testing.T) {
	dump0 := wgPeerDump("wg0", wgPeerLine("AAA=", "10.0.0.2/32", "0"))
	dump1 := wgPeerDump("wg1", wgPeerLine("BBB=", "10.1.0.2/32", "0"))
	f := &fakeWGRunner{run: func(cmd string) (string, error) {
		switch {
		case cmd == wgListCommand:
			return "wg0 wg1\n", nil
		case strings.Contains(cmd, "wg show wg0 dump"):
			return wgStatsOutput(dump0, ""), nil
		case strings.Contains(cmd, "wg show wg1 dump"):
			return wgStatsOutput(dump1, ""), nil
		}
		return "", fmt.Errorf("comando inesperado: %s", cmd)
	}}
	stats, err := GetWireGuardStats(f, "host", "auto", "", nil, nil)
	if err != nil {
		t.Fatalf("GetWireGuardStats: %v", err)
	}
	if stats.Interface != "wg0, wg1" {
		t.Errorf("Interface = %q, want \"wg0, wg1\"", stats.Interface)
	}
	if len(stats.Peers) != 2 {
		t.Fatalf("len(Peers) = %d, want 2", len(stats.Peers))
	}
	if stats.Peers[0].ID == stats.Peers[1].ID {
		t.Errorf("IDs de peer no únicos: %q", stats.Peers[0].ID)
	}
	if stats.Peers[0].ID != "peer-1" || stats.Peers[1].ID != "peer-2" {
		t.Errorf("IDs = [%q %q], want [peer-1 peer-2]", stats.Peers[0].ID, stats.Peers[1].ID)
	}
	// Nombres caen al tunnelIP (sin peerNames ni UCI).
	if stats.Peers[0].Name != "10.0.0.2" || stats.Peers[1].Name != "10.1.0.2" {
		t.Errorf("Names = [%q %q], want [10.0.0.2 10.1.0.2]", stats.Peers[0].Name, stats.Peers[1].Name)
	}
}

func TestGetWireGuardStatsNoInterfaces(t *testing.T) {
	f := &fakeWGRunner{run: func(cmd string) (string, error) {
		if cmd == wgListCommand {
			return "", nil
		}
		return "", fmt.Errorf("comando inesperado: %s", cmd)
	}}
	stats, err := GetWireGuardStats(f, "host", "auto", "", nil, nil)
	if err != nil {
		t.Fatalf("GetWireGuardStats: %v", err)
	}
	if stats.Status != "inactive" {
		t.Errorf("Status = %q, want inactive", stats.Status)
	}
	if len(stats.Peers) != 0 {
		t.Errorf("len(Peers) = %d, want 0", len(stats.Peers))
	}
	if stats.Interface != "" {
		t.Errorf("Interface = %q, want \"\"", stats.Interface)
	}
}

func TestGetWireGuardStatsExplicitFilter(t *testing.T) {
	dump := wgPeerDump("wg1", wgPeerLine("AAA=", "10.1.0.2/32", "0"))
	f := &fakeWGRunner{run: func(cmd string) (string, error) {
		if strings.Contains(cmd, "wg show wg1 dump") {
			return wgStatsOutput(dump, ""), nil
		}
		if cmd == wgListCommand {
			return "wg0 wg1\n", nil // no debería llamarse
		}
		return "", fmt.Errorf("comando inesperado: %s", cmd)
	}}
	stats, err := GetWireGuardStats(f, "host", "wg1", "", nil, nil)
	if err != nil {
		t.Fatalf("GetWireGuardStats: %v", err)
	}
	if stats.Interface != "wg1" {
		t.Errorf("Interface = %q, want wg1", stats.Interface)
	}
	if len(stats.Peers) != 1 {
		t.Fatalf("len(Peers) = %d, want 1", len(stats.Peers))
	}
	if len(f.calls) != 1 {
		t.Errorf("llamadas = %v, want 1 (solo el dump de wg1)", f.calls)
	}
	if len(f.calls) == 1 && !strings.Contains(f.calls[0], "wg show wg1 dump") {
		t.Errorf("llamada inesperada: %v", f.calls[0])
	}
}

func TestWGInterfacesFallsBackOnListError(t *testing.T) {
	// #714: el comando SE EJECUTA y falla en el router (un `wg` sin el
	// subcomando `interfaces`): se conserva el default wg0 para no dejar el
	// panel sin datos.
	f := &fakeWGRunner{run: func(cmd string) (string, error) {
		if cmd == wgListCommand {
			return "", remoteCommandError("wg: unknown command")
		}
		return "", remoteCommandError("ash: awg: not found")
	}}
	got := wgInterfaces(f, "host", "auto")
	if len(got) != 1 || got[0] != "wg0" {
		t.Errorf("wgInterfaces(auto) = %v, want [wg0]", got)
	}
	if len(f.calls) != 2 || f.calls[0] != wgListCommand || f.calls[1] != awgListCommand {
		t.Errorf("llamadas = %v, want [%s %s]", f.calls, wgListCommand, awgListCommand)
	}
}

func TestGetWireGuardStatsOneInterfaceFails(t *testing.T) {
	dump0 := wgPeerDump("wg0", wgPeerLine("AAA=", "10.0.0.2/32", "0"))
	f := &fakeWGRunner{run: func(cmd string) (string, error) {
		switch {
		case cmd == wgListCommand:
			return "wg0 wg1\n", nil
		case strings.Contains(cmd, "wg show wg0 dump"):
			return wgStatsOutput(dump0, ""), nil
		case strings.Contains(cmd, "wg show wg1 dump"):
			return "", fmt.Errorf("exit status 1")
		}
		return "", fmt.Errorf("comando inesperado: %s", cmd)
	}}
	stats, err := GetWireGuardStats(f, "host", "auto", "", nil, nil)
	if err != nil {
		t.Fatalf("GetWireGuardStats: %v (no debe abortar por una interfaz caída)", err)
	}
	if stats.Status != "active" {
		t.Errorf("Status = %q, want active", stats.Status)
	}
	if len(stats.Peers) != 1 {
		t.Fatalf("len(Peers) = %d, want 1 (solo wg0)", len(stats.Peers))
	}
	if stats.Peers[0].Name != "10.0.0.2" {
		t.Errorf("Name = %q, want 10.0.0.2", stats.Peers[0].Name)
	}
}

func TestGetWireGuardStatsAllFail(t *testing.T) {
	f := &fakeWGRunner{run: func(cmd string) (string, error) {
		if cmd == wgListCommand {
			return "wg0 wg1\n", nil
		}
		return "", fmt.Errorf("exit status 1")
	}}
	stats, err := GetWireGuardStats(f, "host", "auto", "", nil, nil)
	if err != nil {
		t.Fatalf("GetWireGuardStats: %v (todas fallan → inactive sin error)", err)
	}
	if stats.Status != "inactive" {
		t.Errorf("Status = %q, want inactive", stats.Status)
	}
	if len(stats.Peers) != 0 {
		t.Errorf("len(Peers) = %d, want 0", len(stats.Peers))
	}
}

func TestGetWireGuardStatsAmneziaWG(t *testing.T) {
	// #776: interfaz AmneziaWG (wg_srv) invisible para `wg`: el listado viene
	// de `awg show interfaces` y el dump de `awg show wg_srv dump` tras el
	// fallo de `wg show wg_srv dump`.
	dump := wgPeerDump("wg_srv", wgPeerLine("DDD=", "10.9.0.2/32", "0"))
	uci := "network.peersrv=wireguard_wg_srv\nnetwork.peersrv.public_key='DDD='\nnetwork.peersrv.allowed_ips='10.9.0.2/32'\nnetwork.peersrv.description='Laptop'\n"
	f := &fakeWGRunner{run: func(cmd string) (string, error) {
		switch {
		case cmd == wgListCommand:
			return "\n", nil
		case cmd == awgListCommand:
			return "wg_srv\n", nil
		case cmd == wgStatsCommand("wg_srv"):
			return "", fmt.Errorf("Unable to access interface: No such device")
		case cmd == awgStatsCommand("wg_srv"):
			return wgStatsOutput(dump, uci), nil
		}
		return "", fmt.Errorf("comando inesperado: %s", cmd)
	}}
	stats, err := GetWireGuardStats(f, "host", "auto", "", nil, nil)
	if err != nil {
		t.Fatalf("GetWireGuardStats: %v", err)
	}
	if stats.Interface != "wg_srv" {
		t.Errorf("Interface = %q, want wg_srv", stats.Interface)
	}
	if stats.Status != "active" {
		t.Errorf("Status = %q, want active", stats.Status)
	}
	if len(stats.Peers) != 1 {
		t.Fatalf("len(Peers) = %d, want 1", len(stats.Peers))
	}
	if stats.Peers[0].Name != "Laptop" {
		t.Errorf("Name = %q, want Laptop (description UCI)", stats.Peers[0].Name)
	}
	// El dump debe haberse leído con awg, no con wg.
	var sawAwgDump bool
	for _, c := range f.calls {
		if strings.Contains(c, "awg show wg_srv dump") {
			sawAwgDump = true
		}
	}
	if !sawAwgDump {
		t.Errorf("llamadas = %v, falta awg show wg_srv dump", f.calls)
	}
}
