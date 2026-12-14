// rtlconsole_hostname_test.go — #2356: el switch adopta como nombre el
// hostname de su firmware, pero solo mientras la fila siga con el nombre
// automático.
package httpapi

import (
	"database/sql"
	"github.com/gnacho/netpulse/agent/probe"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
	e := &rtlConsoleEntry{Firmware: "v0.1.0-ca60063", Model: "MS108GS-M2", MAC: "06:00:11:DD:24:2A", Hostname: "mercurys"}
	c.mu.Lock()
	c.byID["sw"] = e
	c.mu.Unlock()

	s := &server{rtlConsole: c, db: nil}
	pl := &probe.Payload{}
	s.attachRTLConsole("sw", "192.168.1.5", pl)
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
