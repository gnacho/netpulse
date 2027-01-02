// beacon_hostname_test.go — #2361: con el beacon v1.3+ (fw/up en el
// datagrama) el ingest no entra en la consola, así que el hostname del
// firmware solo se puede leer mientras el nombre de la fila siga siendo el
// automático. El sondeo del nombre es un caso aparte del de System.
package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/routerstore"
)

// consoleCounting levanta una consola falsa que cuenta logins y devuelve el
// hostname pedido. Sirve para distinguir "sondeó" de "no sondeó".
func consoleCounting(t *testing.T, hostname string, logins *int32) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(logins, 1)
		w.Header().Set("Set-Cookie", "session=s1; SameSite=Strict")
		w.Header().Set("Location", "index.html")
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/information.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"hostname":"` + hostname + `","sw_ver":"v0.1.0-ca60063","hw_ver":"Mercusys MS108GS-M2","mac_address":"06:00:11:dd:24:2a"}`))
	})
	mux.HandleFunc("/cmd", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0x0000012c\n"))
	})
	return httptest.NewServer(mux)
}

// pointConsoleAt fuerza la base de la consola hacia la URL del falso durante
// el test (en producción el firmware escucha en el 80 del host del beacon).
func pointConsoleAt(t *testing.T, raw string) {
	t.Helper()
	old := rtlConsoleBase
	rtlConsoleBase = func(string) string { return raw }
	t.Cleanup(func() { rtlConsoleBase = old })
}

// beaconServerWithSwitch: server de beacon con el switch dado de alta y su
// token en kv, más un caché de consola listo para recibir polls.
func beaconServerWithSwitch(t *testing.T, name string) (*server, string, string) {
	t.Helper()
	s, token := newBeaconTestServer(t)
	r, err := routerstore.AddRouter(s.db.DB, routerstore.AddInput{
		Name: name, Host: "192.168.1.5", Type: "managed-switch",
	})
	if err != nil {
		t.Fatalf("add switch: %v", err)
	}
	// El registro por beacon deja el slug como nombre: así se prueba el caso
	// real (nombre automático) sin depender de AddRouter.
	if _, err := s.db.Exec(`UPDATE routers SET name = id, console_polling = 1 WHERE id = ?`, r.ID); err != nil {
		t.Fatalf("preparar fila: %v", err)
	}
	// El token del switch tiene que estar en kv para el slug de la fila.
	sum := sha256.Sum256([]byte(token))
	if _, err := s.db.Exec(`INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
		agentTokenKey(r.ID), hex.EncodeToString(sum[:])); err != nil {
		t.Fatalf("token kv: %v", err)
	}
	s.rtlConsole = newRtlConsoleCache("1234", 300)
	s.rtlConsole.db = s.db.DB
	return s, token, r.ID
}

// sendBeaconV13 manda un datagrama como los del firmware actual: con fw y up,
// que es lo que hace que el ingest NO consulte la consola por System.
func sendBeaconV13(t *testing.T, s *server, token, slug string, seq int) {
	t.Helper()
	addr := s.beaconConn.LocalAddr()
	sendUDP(t, addr, fmt.Sprintf(
		`{"v":1,"seq":%d,"slug":%q,"token":%q,"ports":[{"n":1,"l":3,"tx":1,"rx":2}],"up":120,"mac":"060011dd242a","fw":"v0.1.0-ca60063"}`,
		seq, slug, token))
}

// waitRouterName espera a que la fila tome el nombre dado.
func waitRouterName(t *testing.T, s *server, slug, want string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var got string
	for time.Now().Before(deadline) {
		if err := s.db.QueryRow(`SELECT name FROM routers WHERE id = ?`, slug).Scan(&got); err == nil && got == want {
			return got
		}
		time.Sleep(50 * time.Millisecond)
	}
	return got
}

func TestBeaconV13AdoptsHostnameWhileNameIsAutomatic(t *testing.T) {
	s, token, slug := beaconServerWithSwitch(t, "")
	var logins int32
	hw := consoleCounting(t, "switch-lan", &logins)
	defer hw.Close()

	pointConsoleAt(t, hw.URL)

	addr, err := s.startBeaconListener("127.0.0.1:0")
	if err != nil {
		t.Fatalf("listener: %v", err)
	}
	defer s.beaconConn.Close()

	sendBeaconV13(t, s, token, slug, 1)

	if got := waitRouterName(t, s, slug, "switch-lan"); got != "switch-lan" {
		t.Fatalf("nombre = %q, esperaba adoptar switch-lan", got)
	}
	if atomic.LoadInt32(&logins) == 0 {
		t.Fatal("no se sondeó la consola")
	}
	_ = addr
}

func TestBeaconV13DoesNotPollAfterNameAdopted(t *testing.T) {
	s, token, slug := beaconServerWithSwitch(t, "switch-lan")
	// A name that is not the slug: the helper leaves the automatic one.
	if _, err := s.db.Exec(`UPDATE routers SET name = 'Rack switch' WHERE id = ?`, slug); err != nil {
		t.Fatalf("name: %v", err)
	}
	var logins int32
	hw := consoleCounting(t, "switch-lan", &logins)
	defer hw.Close()
	if _, err := s.db.Exec(`UPDATE routers SET host = ? WHERE id = ?`, strings.TrimPrefix(hw.URL, "http://"), slug); err != nil {
		t.Fatalf("host: %v", err)
	}

	if err := func() error { _, e := s.startBeaconListener("127.0.0.1:0"); return e }(); err != nil {
		t.Fatalf("listener: %v", err)
	}
	defer s.beaconConn.Close()

	for i := 1; i <= 3; i++ {
		sendBeaconV13(t, s, token, slug, i)
	}
	// Margen para que un poll en background termine si se hubiera lanzado.
	time.Sleep(600 * time.Millisecond)

	if n := atomic.LoadInt32(&logins); n != 0 {
		t.Fatalf("logins = %d, un switch ya nombrado no debe sondearse", n)
	}
}

func TestBeaconV13RespectsConsolePollingOff(t *testing.T) {
	s, token, slug := beaconServerWithSwitch(t, "")
	if _, err := s.db.Exec(`UPDATE routers SET console_polling = 0 WHERE id = ?`, slug); err != nil {
		t.Fatalf("toggle: %v", err)
	}
	var logins int32
	hw := consoleCounting(t, "switch-lan", &logins)
	defer hw.Close()
	if _, err := s.db.Exec(`UPDATE routers SET host = ? WHERE id = ?`, strings.TrimPrefix(hw.URL, "http://"), slug); err != nil {
		t.Fatalf("host: %v", err)
	}

	if err := func() error { _, e := s.startBeaconListener("127.0.0.1:0"); return e }(); err != nil {
		t.Fatalf("listener: %v", err)
	}
	defer s.beaconConn.Close()

	sendBeaconV13(t, s, token, slug, 1)
	time.Sleep(600 * time.Millisecond)

	if n := atomic.LoadInt32(&logins); n != 0 {
		t.Fatalf("logins = %d con console_polling off", n)
	}
}

func TestBeaconVersionFeedsCachedVersion(t *testing.T) {
	s, token, slug := beaconServerWithSwitch(t, "Switch KP-9000")
	if err := func() error { _, e := s.startBeaconListener("127.0.0.1:0"); return e }(); err != nil {
		t.Fatalf("listener: %v", err)
	}
	defer s.beaconConn.Close()

	sendBeaconV13(t, s, token, slug, 1)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if got := s.rtlConsole.cachedVersion(slug); got == "v0.1.0-ca60063" {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("cachedVersion = %q, esperaba la versión del datagrama", s.rtlConsole.cachedVersion(slug))
}
