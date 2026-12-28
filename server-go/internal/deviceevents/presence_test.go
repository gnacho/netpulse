package deviceevents

import (
	"database/sql"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
)

// openTestDB crea SQLite en memoria con el schema mínimo de eventos.
func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	d, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	_, err = d.Exec(`CREATE TABLE device_events (
		id INTEGER PRIMARY KEY AUTOINCREMENT, ts_ms INTEGER NOT NULL, mac TEXT NOT NULL,
		router_id TEXT, state TEXT NOT NULL, signal_dbm INTEGER, detail TEXT);
	CREATE TABLE roam_events (
		id INTEGER PRIMARY KEY AUTOINCREMENT, ts_ms INTEGER NOT NULL, router_id TEXT NOT NULL,
		type TEXT NOT NULL, mac TEXT, iface TEXT, ap TEXT, detail TEXT, content_hash TEXT NOT NULL)`)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func insertDev(t *testing.T, db *sql.DB, ts int64, mac macaddr.MAC, router, state string) {
	t.Helper()
	if _, err := db.Exec("INSERT INTO device_events (ts_ms, mac, router_id, state) VALUES (?,?,?,?)", ts, mac, router, state); err != nil {
		t.Fatalf("insert device_event: %v", err)
	}
}

func insertRoamAP(t *testing.T, db *sql.DB, ts int64, mac macaddr.MAC, router, typ, ap string) {
	t.Helper()
	if _, err := db.Exec("INSERT INTO roam_events (ts_ms, router_id, type, mac, ap, content_hash) VALUES (?,?,?,?,?,?)", ts, router, typ, mac, ap, typ+router+ap+string(rune(ts%256))); err != nil {
		t.Fatalf("insert roam_event ap: %v", err)
	}
}

// #2570: dentro del mismo router (un controlador que habla por varios APs),
// un cambio de AP corta el tramo de presencia y abre uno con el AP nuevo.
func TestIntervalsCutsOnAPChange(t *testing.T) {
	db := openTestDB(t)
	base := time.Now().Add(-time.Hour).UnixMilli()
	mac := macaddr.MustParse("AA:BB:CC:DD:EE:0A")
	insertRoamAP(t, db, base, mac, "unifi", "connected", "74:AC:B9:00:00:01")
	t2 := base + 10*60*1000
	insertRoamAP(t, db, t2, mac, "unifi", "connected", "74:AC:B9:00:00:02")

	ivs, err := Intervals(db, mac, 0)
	if err != nil {
		t.Fatalf("Intervals: %v", err)
	}
	if len(ivs) != 2 {
		t.Fatalf("tramos = %d, quiero 2: %+v", len(ivs), ivs)
	}
	if ivs[0].RouterID != "unifi" || ivs[0].Ap != "74:AC:B9:00:00:01" || ivs[0].StartMs != base || ivs[0].EndMs == nil || *ivs[0].EndMs != t2 {
		t.Fatalf("tramo 0 = %+v", ivs[0])
	}
	if ivs[1].RouterID != "unifi" || ivs[1].Ap != "74:AC:B9:00:00:02" || ivs[1].StartMs != t2 || ivs[1].EndMs != nil {
		t.Fatalf("tramo 1 = %+v", ivs[1])
	}
}

// Un connected en el mismo AP no parte el tramo.
func TestIntervalsSameAPKeepsTheSpan(t *testing.T) {
	db := openTestDB(t)
	base := time.Now().Add(-time.Hour).UnixMilli()
	mac := macaddr.MustParse("AA:BB:CC:DD:EE:0B")
	insertRoamAP(t, db, base, mac, "unifi", "connected", "74:AC:B9:00:00:01")
	insertRoamAP(t, db, base+5*60*1000, mac, "unifi", "connected", "74:AC:B9:00:00:01")
	ivs, err := Intervals(db, mac, 0)
	if err != nil {
		t.Fatalf("Intervals: %v", err)
	}
	if len(ivs) != 1 || ivs[0].Ap != "74:AC:B9:00:00:01" {
		t.Fatalf("tramos = %+v, quiero uno en el mismo AP", ivs)
	}
}

func insertRoam(t *testing.T, db *sql.DB, ts int64, mac macaddr.MAC, router, typ string) {
	t.Helper()
	if _, err := db.Exec("INSERT INTO roam_events (ts_ms, router_id, type, mac, content_hash) VALUES (?,?,?,?,?)", ts, router, typ, mac, typ+router); err != nil {
		t.Fatalf("insert roam_event: %v", err)
	}
}

func TestIntervalsOnlineOffline(t *testing.T) {
	db := openTestDB(t)
	base := time.Now().Add(-time.Hour).UnixMilli()
	mac := macaddr.MustParse("AA:BB:CC:DD:EE:01")
	insertDev(t, db, base, mac, "rt1", StateOnline)
	end := base + 30*60*1000
	insertDev(t, db, end, mac, "rt1", StateOffline)

	ivs, err := Intervals(db, mac, 0)
	if err != nil {
		t.Fatalf("Intervals: %v", err)
	}
	if len(ivs) != 1 {
		t.Fatalf("len(intervals) = %d, want 1", len(ivs))
	}
	if ivs[0].RouterID != "rt1" || ivs[0].StartMs != base {
		t.Fatalf("intervalo = %+v", ivs[0])
	}
	if ivs[0].EndMs == nil || *ivs[0].EndMs != end {
		t.Fatalf("EndMs = %v, want %d", ivs[0].EndMs, end)
	}
}

func TestIntervalsOpenEndsNil(t *testing.T) {
	db := openTestDB(t)
	mac := macaddr.MustParse("AA:BB:CC:DD:EE:02")
	insertDev(t, db, 1000, mac, "rt1", StateOnline)
	ivs, err := Intervals(db, mac, 0)
	if err != nil {
		t.Fatalf("Intervals: %v", err)
	}
	if len(ivs) != 1 || ivs[0].EndMs != nil {
		t.Fatalf("intervalo abierto: %+v", ivs)
	}
}

func TestIntervalsRoamSplitsInterval(t *testing.T) {
	db := openTestDB(t)
	mac := macaddr.MustParse("AA:BB:CC:DD:EE:03")
	base := int64(1000000)
	insertDev(t, db, base, mac, "rt1", StateOnline)
	// El cliente salta a rt2: CONNECTED en rt2 cierra el tramo y abre otro.
	insertRoam(t, db, base+10*60*1000, mac, "rt2", "connected")

	ivs, err := Intervals(db, mac, 0)
	if err != nil {
		t.Fatalf("Intervals: %v", err)
	}
	if len(ivs) != 2 {
		t.Fatalf("len(intervals) = %d, want 2 (roam divide)", len(ivs))
	}
	if ivs[0].RouterID != "rt1" || ivs[1].RouterID != "rt2" {
		t.Fatalf("routers = [%s %s], want [rt1 rt2]", ivs[0].RouterID, ivs[1].RouterID)
	}
	if ivs[0].EndMs == nil || ivs[1].StartMs != base+10*60*1000 {
		t.Fatalf("corte de roam incorrecto: %+v / %+v", ivs[0], ivs[1])
	}
	if ivs[1].EndMs != nil {
		t.Fatalf("el segundo tramo debe quedar abierto: %+v", ivs[1])
	}
}

func TestIntervalsSameRouterOnlineIsNoop(t *testing.T) {
	db := openTestDB(t)
	mac := macaddr.MustParse("AA:BB:CC:DD:EE:04")
	insertDev(t, db, 1000, mac, "rt1", StateOnline)
	insertDev(t, db, 2000, mac, "rt1", StateOnline) // reconexión rápida: no-op
	ivs, err := Intervals(db, mac, 0)
	if err != nil {
		t.Fatalf("Intervals: %v", err)
	}
	if len(ivs) != 1 {
		t.Fatalf("len(intervals) = %d, want 1 (mismo router no divide)", len(ivs))
	}
}

func TestRoamCountsAndPrune(t *testing.T) {
	db := openTestDB(t)
	now := time.Now().UnixMilli()
	old := now - 40*24*3600*1000
	m5 := macaddr.MustParse("AA:BB:CC:DD:EE:05")
	m6 := macaddr.MustParse("AA:BB:CC:DD:EE:06")
	// MAC flap: 5 connects recientes; MAC estable: 1 (no entra, HAVING > 1).
	for i := 0; i < 5; i++ {
		insertRoam(t, db, now-int64(i)*3600*1000, m5, "rt1", "connected")
	}
	insertRoam(t, db, now, m6, "rt1", "connected")
	insertRoam(t, db, old, m5, "rt1", "connected") // viejo: se poda

	rc, err := RoamCounts(db, now-24*3600*1000, 20)
	if err != nil {
		t.Fatalf("RoamCounts: %v", err)
	}
	if len(rc) != 1 || rc[0].Connects != 5 {
		t.Fatalf("RoamCounts = %+v, want 1 entrada con 5", rc)
	}
	n, err := CountConnects(db, m5, now-24*3600*1000)
	if err != nil || n != 5 {
		t.Fatalf("CountConnects = %d, %v; want 5", n, err)
	}

	cutoff := now - 30*24*3600*1000
	deleted, err := Prune(db, cutoff)
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if deleted != 1 { // solo el roam viejo (device_events no tiene filas viejas)
		t.Fatalf("Prune deleted = %d, want 1", deleted)
	}
	rc, _ = RoamCounts(db, 0, 20)
	if len(rc) != 1 || rc[0].Connects != 5 {
		t.Fatalf("tras poda RoamCounts = %+v", rc)
	}
}

// #1493: un cliente online desde ANTES de la ventana no tiene eventos dentro
// de ella; su tramo debe entrar abierto en sinceMs (si no, el timeline sale
// vacío para casi todos los equipos fijos).
func TestIntervalsCarriesOpenSpanFromBeforeWindow(t *testing.T) {
	db := openTestDB(t)
	now := time.Now()
	mac := macaddr.MustParse("AA:BB:CC:00:00:01")
	// Se conectó hace 3 días y siguió online; la ventana es de 1 día.
	insertDev(t, db, now.Add(-72*time.Hour).UnixMilli(), mac, "gw", StateOnline)
	since := now.Add(-24 * time.Hour).UnixMilli()
	got, err := Intervals(db, mac, since)
	if err != nil {
		t.Fatalf("intervals: %v", err)
	}
	if len(got) != 1 || got[0].StartMs != since || got[0].EndMs != nil {
		t.Fatalf("tramos %+v, want uno abierto desde since", got)
	}
	// Y un offline dentro de la ventana lo cierra.
	off := now.Add(-2 * time.Hour).UnixMilli()
	insertDev(t, db, off, mac, "gw", StateOffline)
	got, _ = Intervals(db, mac, since)
	if len(got) != 1 || got[0].EndMs == nil || *got[0].EndMs != off {
		t.Fatalf("tramos tras offline %+v, want cerrado en %d", got, off)
	}
	// Si el último estado previo era offline, no se arrastra nada.
	mac2 := macaddr.MustParse("AA:BB:CC:00:00:02")
	insertDev(t, db, now.Add(-72*time.Hour).UnixMilli(), mac2, "gw", StateOffline)
	if got, _ := Intervals(db, mac2, since); len(got) != 0 {
		t.Fatalf("tramos %+v, want vacío (venía offline)", got)
	}
}
