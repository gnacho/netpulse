// main_2417_test.go — la serie de un target cuelga del id del router, no de
// su nombre visible (#2417).
//
// Con la clave anterior, renombrar un router en la UI de NetPulse creaba una
// serie nueva y dejaba la anterior inalcanzable. El id es la clave primaria y
// no cambia nunca, así que es lo único que puede sostener una serie que dure
// años.
package main

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// fakeNetpulseDB crea la base del servidor con lo justo que lee el colector.
// Los datos son los de una instancia real tras renombrar los routers: el id
// conserva el nombre original y el nombre visible ya es otro.
func fakeNetpulseDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "netpulse.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("abrir la db falsa: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE routers (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, host TEXT NOT NULL,
		is_gateway INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatalf("crear routers: %v", err)
	}
	rows := []struct {
		id, name, host string
		gw, created    int
	}{
		{"gateway", "Gateway", "192.168.1.1", 1, 1},
		{"redmi-ax6", "RT2 AX6", "192.168.1.2", 0, 2},
		{"switch-ms108gs", "mercurys", "192.168.1.5", 0, 3},
	}
	for _, r := range rows {
		if _, err := db.Exec("INSERT INTO routers (id, name, host, is_gateway, created_at) VALUES (?, ?, ?, ?, ?)",
			r.id, r.name, r.host, r.gw, r.created); err != nil {
			t.Fatalf("insertar %s: %v", r.id, err)
		}
	}
	return path
}

func TestLoadTargetsKeysSeriesByRouterID(t *testing.T) {
	targets, err := loadTargets(fakeNetpulseDB(t))
	if err != nil {
		t.Fatalf("loadTargets: %v", err)
	}
	byAddr := map[string]Target{}
	for _, tg := range targets {
		byAddr[tg.Addr] = tg
	}
	cases := []struct {
		addr, wantName, wantLegacy string
	}{
		// Renombrado: la serie va al id y el slug del nombre queda como
		// clave anterior para poder reatar el histórico.
		{"192.168.1.2:22", "redmi-ax6", "rt2-ax6"},
		{"192.168.1.5:22", "switch-ms108gs", "mercurys"},
		// Nunca renombrado: el slug del nombre ya coincide con el id, así
		// que no hay nada que reatar y Legacy debe quedar vacía.
		{"192.168.1.1:22", "gateway", ""},
	}
	for _, c := range cases {
		got, ok := byAddr[c.addr]
		if !ok {
			t.Fatalf("falta el target %s", c.addr)
		}
		if got.Name != c.wantName {
			t.Errorf("%s: la serie cuelga de %q, se esperaba el id %q", c.addr, got.Name, c.wantName)
		}
		if got.Legacy != c.wantLegacy {
			t.Errorf("%s: Legacy = %q, se esperaba %q", c.addr, got.Legacy, c.wantLegacy)
		}
	}
}

// metricKey no puede comportarse como slug: slug borra los guiones y los ids
// los llevan, así que pasar un id por slug volvería a cortar la serie.
func TestMetricKeyKeepsTheHyphensOfAnID(t *testing.T) {
	cases := map[string]string{
		"redmi-ax6":      "redmi-ax6",
		"switch-ms108gs": "switch-ms108gs",
		"gateway":        "gateway",
		"RT2_AX6":        "rt2-ax6",
		"con.punto":      "con-punto", // el punto separa métrica de target
		"raro--doble":    "raro-doble",
		"-borde-":        "borde",
	}
	for in, want := range cases {
		if got := metricKey(in); got != want {
			t.Errorf("metricKey(%q) = %q, se esperaba %q", in, got, want)
		}
	}
	if got := slug("redmi-ax6"); got == metricKey("redmi-ax6") {
		t.Errorf("slug y metricKey coinciden en %q: slug debería borrar el guión", got)
	}
}
