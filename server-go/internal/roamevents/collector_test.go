package roamevents

import (
	"database/sql"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	_ "modernc.org/sqlite"
)

// TestParseLogreadFlint2 usa líneas reales de logread del Flint2 (capturadas
// vía SSH durante el diseño de Fase 14.5).
// TestListEventsSameSecondOrdering (#1097): los logs de OpenWrt no llevan
// millis, y un burst del mismo segundo debe conservar el orden del log:
// el desempate es el id autoincrement (orden de inserción), no el azar.
// #2570: el AP de un evento se guarda y vuelve en ListEvents; dos eventos
// del mismo minuto con AP distinto no se deduplican (el hash lo incluye).
func TestEventAPStoredAndDeduped(t *testing.T) {
	db := openMemDB(t)
	mac := macaddr.MustParse("AA:AA:AA:AA:AA:02")
	base := int64(1_700_000_000_000)
	ev := func(ts int64, ap, detail string) {
		t.Helper()
		if err := InsertEvent(db, Event{TsMs: ts, RouterID: "unifi", Type: TypeConnected, MAC: mac, Ap: ap, Detail: detail}); err != nil {
			t.Fatalf("InsertEvent: %v", err)
		}
	}
	ev(base, "74:AC:B9:00:00:01", "roamed from A to B")
	ev(base+5_000, "74:AC:B9:00:00:02", "roamed from B to C")
	ev(base+1_000, "74:AC:B9:00:00:01", "duplicado del primero")
	evs, err := ListEvents(db, 10, base-1, "", "", nil)
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	if len(evs) != 2 {
		t.Fatalf("eventos = %d, quiero 2: %+v", len(evs), evs)
	}
	aps := map[string]bool{}
	for _, e := range evs {
		aps[e.Ap] = true
	}
	if !aps["74:AC:B9:00:00:01"] || !aps["74:AC:B9:00:00:02"] {
		t.Fatalf("los eventos no traen su AP: %+v", evs)
	}
}

func TestListEventsSameSecondOrdering(t *testing.T) {
	db := openMemDB(t)
	m1 := macaddr.MustParse("AA:AA:AA:AA:AA:01")
	// Mismo ts_ms, inserción en orden: conectado primero, desconectado después.
	ordered := []Event{
		{TsMs: 5000, RouterID: "rt1", Type: TypeConnected, MAC: m1, Iface: "wlan0"},
		{TsMs: 5000, RouterID: "rt1", Type: TypeDisconnected, MAC: m1, Iface: "wlan0"},
	}
	for _, ev := range ordered {
		if err := InsertEvent(db, ev); err != nil {
			t.Fatal(err)
		}
	}
	got, err := ListEvents(db, 10, 0, "", "", nil)
	if err != nil || len(got) != 2 {
		t.Fatalf("list: %v %+v", err, got)
	}
	// Más reciente arriba: el desconectado (insertado después, id mayor).
	if got[0].Type != TypeDisconnected || got[1].Type != TypeConnected {
		t.Fatalf("orden a mismo segundo roto: %+v", got)
	}
	// Filtro por cliente (#1097): MAC en minúsculas debe normalizarse.
	one, err := ListEvents(db, 10, 0, "", "", []macaddr.MAC{macaddr.MustParse("aa:aa:aa:aa:aa:01")})
	if err != nil || len(one) != 2 {
		t.Fatalf("filtro mac: %v %+v", err, one)
	}
	none, _ := ListEvents(db, 10, 0, "", "", []macaddr.MAC{macaddr.MustParse("BB:BB:BB:BB:BB:02")})
	if len(none) != 0 {
		t.Fatalf("filtro mac negativo: %+v", none)
	}
}

// TestListEventsMultiSelect (#1127): router acepta listas separadas por comas
// y macs acepta varias MACs (filtros multi-select de la vista de eventos):
// OR dentro del filtro, AND entre filtros.
func TestListEventsMultiSelect(t *testing.T) {
	db := openMemDB(t)
	m1 := macaddr.MustParse("AA:AA:AA:AA:AA:01")
	m2 := macaddr.MustParse("AA:AA:AA:AA:AA:02")
	m3 := macaddr.MustParse("AA:AA:AA:AA:AA:03")
	seed := []Event{
		{TsMs: 1000, RouterID: "rt1", Type: TypeConnected, MAC: m1, Iface: "wlan0"},
		{TsMs: 2000, RouterID: "rt2", Type: TypeDisconnected, MAC: m2, Iface: "wlan1"},
		{TsMs: 3000, RouterID: "rt1", Type: TypeDawnDecision, MAC: m3},
		{TsMs: 4000, RouterID: "rt3", Type: TypeConnected, MAC: m1, Iface: "wlan0"},
	}
	for _, ev := range seed {
		if err := InsertEvent(db, ev); err != nil {
			t.Fatal(err)
		}
	}
	// OR de MACs (una parseada en minúsculas).
	got, err := ListEvents(db, 10, 0, "", "", []macaddr.MAC{macaddr.MustParse("aa:aa:aa:aa:aa:01"), m2})
	if err != nil || len(got) != 3 {
		t.Fatalf("filtro mac multi: %v %+v", err, got)
	}
	// AND router x mac.
	got, err = ListEvents(db, 10, 0, "rt1", "", []macaddr.MAC{m1})
	if err != nil || len(got) != 1 || got[0].RouterID != "rt1" {
		t.Fatalf("filtro router+mac: %v %+v", err, got)
	}
	// OR de routers.
	got, err = ListEvents(db, 10, 0, "rt2,rt3", "", nil)
	if err != nil || len(got) != 2 {
		t.Fatalf("filtro router multi: %v %+v", err, got)
	}
	// Lista con vacíos/espacios no rompe.
	got, err = ListEvents(db, 10, 0, " rt1 , , rt2 ", "", nil)
	if err != nil || len(got) != 3 {
		t.Fatalf("filtro router multi con vacíos: %v %+v", err, got)
	}
}

func TestParseLogreadFlint2(t *testing.T) {
	lines := []string{
		"Sat Aug  8 19:21:45 2026 daemon.notice hostapd: wlan1: BEACON-RESP-RX 1e:4e:75:a0:6f:6f 35 04",
		"Sat Aug  8 19:21:58 2026 daemon.warn dawn: Client / BSSID = 12:E6:F7:45:D4:40 / 1E:C1:05:C9:48:0D: BEACON REQUEST failed",
	}
	// Línea 1: BEACON-RESP-RX → no casa ningún patrón (descartada).
	ev, ok := ParseLogreadLine(lines[0], "gateway")
	if ok {
		t.Errorf("BEACON-RESP-RX debería descartarse, got %+v", ev)
	}
	// Línea 2: dawn Client/BSSID → dawn_decision.
	ev, ok = ParseLogreadLine(lines[1], "gateway")
	if !ok {
		t.Fatalf("dawn line debería parsear")
	}
	if ev.Type != TypeDawnDecision {
		t.Errorf("type = %q, want %q", ev.Type, TypeDawnDecision)
	}
	if ev.MAC != macaddr.MustParse("12:E6:F7:45:D4:40") {
		t.Errorf("mac = %q", ev.MAC)
	}
	if ev.RouterID != "gateway" {
		t.Errorf("routerID = %q", ev.RouterID)
	}
	if ev.Detail == "" || !contains(ev.Detail, "BEACON REQUEST failed") {
		t.Errorf("detail = %q", ev.Detail)
	}
}

// TestParseUsteer cubre las líneas de usteer (user.info usteer:) con
// "station MAC connected/disconnected to/from node".
func TestParseUsteer(t *testing.T) {
	cases := []struct {
		line string
		want string
		mac  macaddr.MAC
	}{
		{
			"Sat Aug  8 19:21:58 2026 user.info usteer: station 04:95:e6:76:55:a1 connected to node 04:95:e6:76:55:b2",
			TypeConnected,
			macaddr.MustParse("04:95:E6:76:55:A1"),
		},
		{
			"Sat Aug  8 19:21:59 2026 user.info usteer: station 04:95:e6:76:55:a1 disconnected from node 04:95:e6:76:55:b2",
			TypeDisconnected,
			macaddr.MustParse("04:95:E6:76:55:A1"),
		},
	}
	for _, tc := range cases {
		ev, ok := ParseLogreadLine(tc.line, "rt3")
		if !ok {
			t.Fatalf("línea usteer debería parsear: %q", tc.line)
		}
		if ev.Type != tc.want {
			t.Errorf("type = %q, want %q", ev.Type, tc.want)
		}
		if ev.MAC != tc.mac {
			t.Errorf("mac = %q, want %q", ev.MAC, tc.mac)
		}
		if ev.Detail == "" || !contains(ev.Detail, "node") {
			t.Errorf("detail = %q", ev.Detail)
		}
	}
}

// TestParseHostapdConnected cubre las dos variantes (con y sin segundo iface).
func TestParseHostapdConnected(t *testing.T) {
	cases := []struct {
		name  string
		line  string
		want  string
		iface string
	}{
		{
			name:  "long-form",
			line:  "Sat Aug  8 19:21:45 2026 daemon.notice hostapd: wlan0: AP-STA-CONNECTED wlan0 04:95:e6:76:55:a1",
			want:  TypeConnected,
			iface: "wlan0",
		},
		{
			name:  "short-form",
			line:  "Sat Aug  8 19:21:45 2026 daemon.notice hostapd: AP-STA-CONNECTED 04:95:e6:76:55:a1",
			want:  TypeConnected,
			iface: "",
		},
		{
			name:  "disconnect",
			line:  "Sat Aug  8 19:21:45 2026 daemon.notice hostapd: wlan1: AP-STA-DISCONNECTED wlan1 04:95:e6:76:55:a1",
			want:  TypeDisconnected,
			iface: "wlan1",
		},
		{
			// #908: variante más común en OpenWrt (iface una sola vez).
			name:  "single-iface-connect",
			line:  "Sat Aug  8 19:21:45 2026 daemon.notice hostapd: wlan0: AP-STA-CONNECTED 04:95:e6:76:55:a1",
			want:  TypeConnected,
			iface: "wlan0",
		},
		{
			name:  "single-iface-connect-with-suffix",
			line:  "Sat Aug  8 19:21:45 2026 daemon.notice hostapd: wlan0: AP-STA-CONNECTED 04:95:e6:76:55:a1 (wpa2_psk)",
			want:  TypeConnected,
			iface: "wlan0",
		},
		{
			name:  "single-iface-disconnect-with-reason",
			line:  "Sat Aug  8 19:21:45 2026 daemon.notice hostapd: wlan0: AP-STA-DISCONNECTED 04:95:e6:76:55:a1 reason=3",
			want:  TypeDisconnected,
			iface: "wlan0",
		},
		{
			// #1038: wpad-mbedtls no emite AP-STA-*; formato real de
			// OpenWrt 25.12.5 reportado por crowedavid.
			name:  "mbedtls-associated",
			line:  "Thu Oct  1 19:56:50 2026 daemon.info hostapd: phy1-ap0: STA 04:95:e6:76:55:a1 IEEE 802.11: associated (aid 1)",
			want:  TypeConnected,
			iface: "phy1-ap0",
		},
		{
			name:  "mbedtls-disassociated",
			line:  "Thu Oct  1 20:04:52 2026 daemon.info hostapd: phy1-ap0: STA 04:95:e6:76:55:a1 IEEE 802.11: disassociated",
			want:  TypeDisconnected,
			iface: "phy1-ap0",
		},
		{
			name:  "mbedtls-disassociated-inactivity",
			line:  "Thu Oct  1 20:04:52 2026 daemon.info hostapd: phy1-ap0: STA 04:95:e6:76:55:a1 IEEE 802.11: disassociated due to inactivity",
			want:  TypeDisconnected,
			iface: "phy1-ap0",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ev, ok := ParseLogreadLine(c.line, "rt1")
			if !ok {
				t.Fatalf("no parseó")
			}
			if ev.Type != c.want {
				t.Errorf("type = %q, want %q", ev.Type, c.want)
			}
			if ev.Iface != c.iface {
				t.Errorf("iface = %q, want %q", ev.Iface, c.iface)
			}
			if ev.MAC != macaddr.MustParse("04:95:E6:76:55:A1") {
				t.Errorf("mac = %q", ev.MAC)
			}
		})
	}
}

// TestParseUnknownLine cubre líneas no reconocidas (deben descartarse).
func TestParseUnknownLine(t *testing.T) {
	cases := []string{
		"",
		"unrelated log line",
		"random daemon.notice foo: bar baz",
	}
	for _, line := range cases {
		_, ok := ParseLogreadLine(line, "rt1")
		if ok {
			t.Errorf("línea %q no debería parsear", line)
		}
	}
}

// TestParseSyslogTimeYearWrap cubre el salto de año: evento de 31 dic
// parseado en enero debe caer al año pasado. Usa un "ahora" fijo: antes
// asumía que hoy era agosto y fallaba si el test corría el 31 de diciembre.
func TestParseSyslogTimeYearWrap(t *testing.T) {
	now := time.Date(2027, time.January, 2, 10, 0, 0, 0, time.Local)
	ts := parseSyslogTimeAt("Dec", "31", "23", "59", "59", now)
	if ts == 0 {
		t.Fatal("ts = 0")
	}
	parsed := time.UnixMilli(ts)
	if parsed.Year() != 2026 {
		t.Errorf("evento Dec 31 parseado en enero debería ser del año pasado, got %v", parsed)
	}
	// El 31 de diciembre por la mañana, las 23:59 de ese día están a menos de
	// 24 h: se quedan en el año en curso (mismo día).
	sameDay := time.Date(2026, time.December, 31, 7, 0, 0, 0, time.Local)
	ts2 := parseSyslogTimeAt("Dec", "31", "23", "59", "59", sameDay)
	if got := time.UnixMilli(ts2); got.Year() != 2026 || got.Day() != 31 {
		t.Errorf("evento Dec 31 el mismo día: got %v", got)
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

// openMemDB abre SQLite en memoria y crea solo el schema de roam_events.
// (db.Open arranca goroutines de mantenimiento que cuelgan el test runner.)
func openMemDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	schema := `
CREATE TABLE roam_events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ts_ms INTEGER NOT NULL,
  router_id TEXT NOT NULL,
  type TEXT NOT NULL,
  mac TEXT, iface TEXT, ap TEXT, detail TEXT,
  content_hash TEXT NOT NULL
);
CREATE UNIQUE INDEX idx_roam_events_dedup ON roam_events(content_hash);
CREATE INDEX idx_roam_events_ts ON roam_events(ts_ms DESC);
`
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("schema: %v", err)
	}
	return db
}

// TestInsertEventDedup verifica que una línea idéntica no se inserta dos
// veces (gracias a content_hash UNIQUE) y que un evento distinto sí entra.
func TestInsertEventDedup(t *testing.T) {
	db := openMemDB(t)
	ev := Event{
		TsMs: 1700000000000, RouterID: "rt1", Type: TypeConnected,
		MAC: macaddr.MustParse("AA:BB:CC:DD:EE:FF"), Iface: "wlan0",
	}
	if err := InsertEvent(db, ev); err != nil {
		t.Fatalf("insert 1: %v", err)
	}
	if err := InsertEvent(db, ev); err != nil {
		t.Fatalf("insert 2 (dedup): %v", err)
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM roam_events").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("dedup esperado 1 fila, got %d", n)
	}

	// Evento distinto (mac diferente) en mismo minuto → se inserta.
	ev2 := ev
	ev2.MAC = macaddr.MustParse("11:22:33:44:55:66")
	if err := InsertEvent(db, ev2); err != nil {
		t.Fatalf("insert distinto: %v", err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM roam_events").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("tras evento distinto esperado 2 filas, got %d", n)
	}
}

// TestListEventsFilters cubre los filtros del endpoint.
func TestListEventsFilters(t *testing.T) {
	db := openMemDB(t)
	events := []Event{
		{TsMs: 1000, RouterID: "rt1", Type: TypeConnected, MAC: macaddr.MustParse("AA:AA:AA:AA:AA:01"), Iface: "wlan0"},
		{TsMs: 2000, RouterID: "rt2", Type: TypeDisconnected, MAC: macaddr.MustParse("AA:AA:AA:AA:AA:02"), Iface: "wlan1"},
		{TsMs: 3000, RouterID: "rt1", Type: TypeDawnDecision, MAC: macaddr.MustParse("AA:AA:AA:AA:AA:03")},
	}
	for _, ev := range events {
		if err := InsertEvent(db, ev); err != nil {
			t.Fatal(err)
		}
	}

	// Sin filtro: 3 eventos, orden DESC por ts.
	got, err := ListEvents(db, 100, 0, "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("sin filtro: %d, want 3", len(got))
	}
	if got[0].TsMs != 3000 {
		t.Errorf("primero debería ser ts=3000 (DESC), got %d", got[0].TsMs)
	}

	got, _ = ListEvents(db, 100, 0, "rt1", "", nil)
	if len(got) != 2 {
		t.Errorf("filtro router rt1: %d, want 2", len(got))
	}

	got, _ = ListEvents(db, 100, 0, "", TypeConnected, nil)
	if len(got) != 1 {
		t.Errorf("filtro tipo connected: %d, want 1", len(got))
	}

	got, _ = ListEvents(db, 100, 2000, "", "", nil)
	if len(got) != 2 {
		t.Errorf("filtro since 2000: %d, want 2", len(got))
	}
}
