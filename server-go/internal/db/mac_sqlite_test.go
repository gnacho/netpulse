package db_test

import (
	"database/sql"
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

// TestMACRoundTripSQLite comprueba macaddr.MAC contra el driver SQLite real:
// NULL y la cadena vacía se leen como valor cero sin error, el valor cero se
// escribe como cadena vacía (no NULL) y una MAC válida vuelve en forma
// canónica. Dicho con palabras y no con el literal SQL porque gofmt reescribe
// dos apóstrofos seguidos en un comentario como comilla tipográfica (#2477).
func TestMACRoundTripSQLite(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer d.Close()

	if _, err := d.Exec(`CREATE TABLE mac_rt (id INTEGER PRIMARY KEY, mac TEXT)`); err != nil {
		t.Fatalf("crear tabla: %v", err)
	}
	valid := macaddr.MustParse("02:00:00:00:00:01")
	for id, v := range map[int]any{1: nil, 2: "", 3: macaddr.MAC{}, 4: valid} {
		if _, err := d.Exec(`INSERT INTO mac_rt (id, mac) VALUES (?, ?)`, id, v); err != nil {
			t.Fatalf("insertar id=%d: %v", id, err)
		}
	}

	var stored sql.NullString
	if err := d.QueryRow(`SELECT mac FROM mac_rt WHERE id = 3`).Scan(&stored); err != nil {
		t.Fatalf("leer valor cero como texto: %v", err)
	}
	if !stored.Valid || stored.String != "" {
		t.Fatalf("el valor cero se guardó como %+v, esperaba ''", stored)
	}

	for id, want := range map[int]macaddr.MAC{1: {}, 2: {}, 3: {}, 4: valid} {
		var got macaddr.MAC
		if err := d.QueryRow(`SELECT mac FROM mac_rt WHERE id = ?`, id).Scan(&got); err != nil {
			t.Fatalf("Scan id=%d: %v", id, err)
		}
		if got != want {
			t.Errorf("id=%d: leído %v, esperaba %v", id, got, want)
		}
	}
}
