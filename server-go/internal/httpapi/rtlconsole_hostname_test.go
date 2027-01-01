// rtlconsole_hostname_test.go — #2356: el switch adopta como nombre el
// hostname de su firmware, pero solo mientras la fila siga con el nombre
// automático.
package httpapi

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/routerstore"
)

// consoleWithHostname levanta una consola falsa que reporta el hostname dado.
// El resto del protocolo es el mínimo que necesita el poll.
func consoleWithHostname(t *testing.T, hostname string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Set-Cookie", "session=test-session-abc; SameSite=Strict")
		w.Header().Set("Location", "index.html")
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/information.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"hostname":"` + hostname + `","sw_ver":"v0.1.0-8b49d69","hw_ver":"Mercusys MS108GS-M2","mac_address":"06:00:11:dd:24:2a"}`))
	})
	mux.HandleFunc("/cmd", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0x0000012c\n"))
	})
	return httptest.NewServer(mux)
}

// switchRow crea la fila del switch con el nombre dado y devuelve la BD.
func switchRow(t *testing.T, name string) (*sql.DB, string) {
	t.Helper()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	r, err := routerstore.AddRouter(d.DB, routerstore.AddInput{
		Name: name, Host: "192.168.1.5", Type: "managed-switch",
	})
	if err != nil {
		t.Fatalf("add router: %v", err)
	}
	return d.DB, r.ID
}

func routerName(t *testing.T, conn *sql.DB, id string) string {
	t.Helper()
	var name string
	if err := conn.QueryRow(`SELECT name FROM routers WHERE id = ?`, id).Scan(&name); err != nil {
		t.Fatalf("select name: %v", err)
	}
	return name
}

func TestPollAdoptsHostnameWhenRowIsAutomatic(t *testing.T) {
	conn, id := switchRow(t, "") // AddRouter: sin nombre, queda el host o el id
	// La fila de un switch registrado por beacon acaba con el slug como nombre.
	if _, err := conn.Exec(`UPDATE routers SET name = id WHERE id = ?`, id); err != nil {
		t.Fatalf("preparar nombre automático: %v", err)
	}

	hw := consoleWithHostname(t, "switch-lan")
	defer hw.Close()
	host := strings.TrimPrefix(hw.URL, "http://")

	c := newRtlConsoleCache("1234", 300)
	c.db = conn
	c.poll(id, host)

	if got := routerName(t, conn, id); got != "switch-lan" {
		t.Fatalf("nombre = %q, esperaba el hostname del firmware switch-lan", got)
	}
	// El poll deja el hostname accesible sin volver a preguntar.
	if got := c.cachedHostname(id); got != "switch-lan" {
		t.Errorf("cachedHostname = %q", got)
	}
}

func TestPollKeepsNameSetByOperator(t *testing.T) {
	conn, id := switchRow(t, "Switch del salón")
	hw := consoleWithHostname(t, "mercurys")
	defer hw.Close()

	c := newRtlConsoleCache("1234", 300)
	c.db = conn
	c.poll(id, strings.TrimPrefix(hw.URL, "http://"))

	if got := routerName(t, conn, id); got != "Switch del salón" {
		t.Fatalf("nombre = %q, un nombre puesto a mano no se toca", got)
	}
	// El hostname del firmware sí queda visible.
	if got := c.cachedHostname(id); got != "mercurys" {
		t.Errorf("cachedHostname = %q, esperaba mercurys", got)
	}
}

func TestPollIgnoresEmptyHostname(t *testing.T) {
	conn, id := switchRow(t, "")
	if _, err := conn.Exec(`UPDATE routers SET name = id WHERE id = ?`, id); err != nil {
		t.Fatalf("preparar: %v", err)
	}
	before := routerName(t, conn, id)

	hw := consoleWithHostname(t, "")
	defer hw.Close()

	c := newRtlConsoleCache("1234", 300)
	c.db = conn
	c.poll(id, strings.TrimPrefix(hw.URL, "http://"))

	if got := routerName(t, conn, id); got != before {
		t.Fatalf("nombre = %q, esperaba que siguiera %q", got, before)
	}
}

func TestPollDoesNotTouchOtherRouterTypes(t *testing.T) {
	conn, _ := switchRow(t, "Switch")
	// Un router OpenWrt con nombre automático no debe adoptar el hostname de
	// un firmware que no es suyo: el UPDATE filtra por managed-switch.
	r, err := routerstore.AddRouter(conn, routerstore.AddInput{
		Name: "Router OpenWrt", Host: "192.168.1.1", Type: "openwrt",
	})
	if err != nil {
		t.Fatalf("add openwrt: %v", err)
	}
	if _, err := conn.Exec(`UPDATE routers SET name = id WHERE id = ?`, r.ID); err != nil {
		t.Fatalf("preparar: %v", err)
	}
	before := routerName(t, conn, r.ID)

	hw := consoleWithHostname(t, "switch-lan")
	defer hw.Close()
	c := newRtlConsoleCache("1234", 300)
	c.db = conn
	c.poll(r.ID, strings.TrimPrefix(hw.URL, "http://"))

	if got := routerName(t, conn, r.ID); got != before {
		t.Fatalf("nombre del openwrt = %q, esperaba %q", got, before)
	}
}

func TestCleanSwitchHostname(t *testing.T) {
	cases := []struct{ in, want string }{
		{"mercurys", "mercurys"},
		{"  mercurys  ", "mercurys"},
		{"mercurys\x00", "mercurys"},
		{"", ""},
		{"   ", ""},
		{"a\x01b", "ab"},
		{strings.Repeat("x", 80), strings.Repeat("x", 63)},
	}
	for _, c := range cases {
		if got := cleanSwitchHostname(c.in); got != c.want {
			t.Errorf("cleanSwitchHostname(%q) = %q, esperaba %q", c.in, got, c.want)
		}
	}
}

func TestApplySwitchHostnameWithoutDBIsNoop(t *testing.T) {
	// El caché puede crearse sin BD (tests, arranques sin persistencia): el
	// poll no debe entrar en pánico.
	applySwitchHostname(nil, "x", "nombre")
}

// consoleWithoutTime imita un switch cuyo reloj no está sincronizado: el
// firmware responde "Time not synchronised" al comando time (#2363).
func consoleWithoutTime(t *testing.T, hostname string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Set-Cookie", "session=s1; SameSite=Strict")
		w.Header().Set("Location", "index.html")
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/information.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"hostname":"` + hostname + `","sw_ver":"v0.1.0-ca60063","hw_ver":"Mercusys MS108GS-M2","mac_address":"06:00:11:dd:24:2a"}`))
	})
	mux.HandleFunc("/cmd", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("Time not synchronised\n"))
	})
	return httptest.NewServer(mux)
}

func TestFetchKeepsHostnameWhenUptimeUnavailable(t *testing.T) {
	hw := consoleWithoutTime(t, "mercurys")
	defer hw.Close()

	c := newRtlConsoleCache("1234", 300)
	e, err := c.fetch(strings.TrimPrefix(hw.URL, "http://"))
	if err != nil {
		t.Fatalf("un switch sin NTP no debe tumbar el sondeo: %v", err)
	}
	if e.Hostname != "mercurys" {
		t.Errorf("Hostname = %q, esperaba mercurys", e.Hostname)
	}
	if e.Firmware != "v0.1.0-ca60063" {
		t.Errorf("Firmware = %q", e.Firmware)
	}
	if !e.BootUnix.IsZero() {
		t.Errorf("BootUnix = %v, esperaba cero sin uptime", e.BootUnix)
	}
}

func TestAttachWithoutUptimeOmitsSysInfo(t *testing.T) {
	c := newRtlConsoleCache("1234", 300)
	e := &rtlConsoleEntry{Firmware: "v0.1.0-ca60063", Model: "MS108GS-M2", MAC: "06:00:11:DD:24:2A", Hostname: "mercurys", PolledAt: time.Now()}
	c.mu.Lock()
	c.byID["sw"] = e
	c.mu.Unlock()

	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	if _, err := routerstore.AddRouter(d.DB, routerstore.AddInput{Name: "sw", Host: "192.168.1.5", Type: "managed-switch"}); err != nil {
		t.Fatalf("add sw: %v", err)
	}
	s := &server{rtlConsole: c, db: d}
	pl := &probe.Payload{}
	s.attachRTLConsole("sw", pl)
	if pl.Data.System == nil {
		t.Fatal("sin System")
	}
	if pl.Data.System.SysInfo != nil {
		t.Errorf("SysInfo = %+v, esperaba nil sin uptime", pl.Data.System.SysInfo)
	}
	if pl.Data.System.Board == nil || pl.Data.System.Board.Release.Description != "RTLPlayground v0.1.0-ca60063" {
		t.Errorf("Board = %+v", pl.Data.System.Board)
	}
}

// #2366: un cambio de hostname en el firmware llega al panel sin tocar nada,
// pero sin sondear más de la cuenta y sin pisar un nombre de operador.
func TestApplySwitchHostnameRefreshesAdoptedName(t *testing.T) {
	conn, id := switchRow(t, "")
	if _, err := conn.Exec(`UPDATE routers SET name = id WHERE id = ?`, id); err != nil {
		t.Fatalf("preparar: %v", err)
	}
	// Primera adopción.
	applySwitchHostname(conn, id, "mercurys")
	if got := routerName(t, conn, id); got != "mercurys" {
		t.Fatalf("nombre = %q", got)
	}
	if got := storedSwitchHostname(conn, id); got != "mercurys" {
		t.Fatalf("hostname recordado = %q", got)
	}
	// Cambio en el firmware: la fila sigue con el adoptado, así que se refresca.
	applySwitchHostname(conn, id, "switch-salon")
	if got := routerName(t, conn, id); got != "switch-salon" {
		t.Fatalf("nombre = %q, esperaba el nuevo hostname", got)
	}
	if got := storedSwitchHostname(conn, id); got != "switch-salon" {
		t.Fatalf("hostname recordado = %q", got)
	}
}

func TestApplySwitchHostnameLeavesOperatorRename(t *testing.T) {
	conn, id := switchRow(t, "Switch del salón")
	applySwitchHostname(conn, id, "mercurys")
	if got := routerName(t, conn, id); got != "Switch del salón" {
		t.Fatalf("nombre = %q, el de un operador no se toca", got)
	}
	if got := storedSwitchHostname(conn, id); got != "" {
		t.Errorf("no debería recordar un hostname que no adoptó: %q", got)
	}
}

func TestApplySwitchHostnameStopsAfterOperatorRename(t *testing.T) {
	conn, id := switchRow(t, "")
	if _, err := conn.Exec(`UPDATE routers SET name = id WHERE id = ?`, id); err != nil {
		t.Fatalf("preparar: %v", err)
	}
	applySwitchHostname(conn, id, "mercurys")
	// El operador renombra: a partir de aquí el firmware manda poco.
	if _, err := conn.Exec(`UPDATE routers SET name = 'Switch troncal' WHERE id = ?`, id); err != nil {
		t.Fatalf("renombrar: %v", err)
	}
	applySwitchHostname(conn, id, "otro-nombre")
	if got := routerName(t, conn, id); got != "Switch troncal" {
		t.Fatalf("nombre = %q, esperaba conservar el del operador", got)
	}
}

func TestRefreshIsRateLimited(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	r, err := routerstore.AddRouter(d.DB, routerstore.AddInput{
		Name: "", Host: "192.168.1.5", Type: "managed-switch",
	})
	if err != nil {
		t.Fatalf("add router: %v", err)
	}
	id := r.ID
	conn := d.DB
	if _, err := conn.Exec(`UPDATE routers SET name = id, console_polling = 1 WHERE id = ?`, id); err != nil {
		t.Fatalf("preparar: %v", err)
	}
	var logins int32
	hw := consoleCounting(t, "mercurys", &logins)
	defer hw.Close()
	pointConsoleAt(t, hw.URL)

	s := &server{rtlConsole: newRtlConsoleCache("1234", 300), db: d}
	s.rtlConsole.db = conn

	// Primera pasada: nombre automático, sondea y adopta.
	s.maybeAdoptSwitchHostname(id)
	if got := waitRouterName(t, s, id, "mercurys"); got != "mercurys" {
		t.Fatalf("nombre = %q", got)
	}
	first := atomic.LoadInt32(&logins)
	if first == 0 {
		t.Fatal("la primera adopción debería sondear")
	}

	// Segunda pasada inmediata: ya adoptado, no debe volver a sondear.
	s.maybeAdoptSwitchHostname(id)
	time.Sleep(200 * time.Millisecond)
	if got := atomic.LoadInt32(&logins); got != first {
		t.Fatalf("logins %d → %d, no debería repetir dentro del refresco", first, got)
	}

	// Simula que el último sondeo fue hace más de la ventana: ahora sí.
	s.rtlConsole.mu.Lock()
	s.rtlConsole.byID[id].PolledAt = time.Now().Add(-switchHostnameRefresh - time.Minute)
	s.rtlConsole.mu.Unlock()
	s.maybeAdoptSwitchHostname(id)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && atomic.LoadInt32(&logins) == first {
		time.Sleep(50 * time.Millisecond)
	}
	if got := atomic.LoadInt32(&logins); got == first {
		t.Fatalf("pasada la ventana de refresco debería sondear (logins %d)", got)
	}
}
