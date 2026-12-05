package db

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// El VACUUM nocturno corre con temp_store=FILE (con MEMORY copiaba la BD
// entera a RAM y un contenedor con límite de memoria moría por OOM) y
// devuelve la conexión compartida al modo configurado, también si falla.

// fillFreelist inserta rows filas de ~4 KB (una página cada una) y borra
// la mitad: con rows >= 2100 quedan más de 1024 páginas libres (el umbral
// del VACUUM de NightlyJob) y rows/2 páginas vivas que el VACUUM copia.
func fillFreelist(t *testing.T, d *DB, rows int) {
	t.Helper()
	if _, err := d.Exec("CREATE TABLE IF NOT EXISTS vacuum_pad (x TEXT)"); err != nil {
		t.Fatalf("create: %v", err)
	}
	tx, err := d.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	pad := strings.Repeat("x", 4000)
	for i := 0; i < rows; i++ {
		if _, err := tx.Exec("INSERT INTO vacuum_pad VALUES (?)", pad); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := d.Exec("DELETE FROM vacuum_pad WHERE rowid % 2 = 0"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if n := freelistCount(t, d); n <= 1024 {
		t.Fatalf("freelist = %d, esperaba > 1024 para el test", n)
	}
}

func freelistCount(t *testing.T, d *DB) int {
	t.Helper()
	var n int
	if err := d.QueryRow("PRAGMA freelist_count").Scan(&n); err != nil {
		t.Fatalf("PRAGMA freelist_count: %v", err)
	}
	return n
}

// TestNightlyJobVacuumKeepsTempStore: el job nocturno hace VACUUM (el
// freelist queda a cero) y la conexión sigue en temp_store=MEMORY después.
// Que la copia no vaya a RAM lo comprueba vacuum_rss_test.go.
func TestNightlyJobVacuumKeepsTempStore(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()
	fillFreelist(t, d, 3000)

	d.NightlyJob()

	if n := freelistCount(t, d); n != 0 {
		t.Fatalf("freelist tras NightlyJob = %d, esperaba 0 (VACUUM)", n)
	}
	if got := pragmaTempStore(t, d); got != 2 {
		t.Fatalf("temp_store tras NightlyJob = %d, esperaba 2 (MEMORY)", got)
	}
}

// TestVacuumRestoresConfiguredTempStore: vacuum devuelve cada modo
// configurable (memory, file, default) tal como estaba.
func TestVacuumRestoresConfiguredTempStore(t *testing.T) {
	cases := []struct {
		mode string
		want int
	}{
		{"memory", 2},
		{"file", 1},
		{"default", 0},
	}
	for _, c := range cases {
		t.Run(c.mode, func(t *testing.T) {
			d, err := Open(t.TempDir(), WithTempStore(c.mode))
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			defer d.Close()
			fillFreelist(t, d, 3000)
			if err := d.vacuum(); err != nil {
				t.Fatalf("vacuum: %v", err)
			}
			if n := freelistCount(t, d); n != 0 {
				t.Fatalf("freelist = %d, esperaba 0", n)
			}
			if got := pragmaTempStore(t, d); got != c.want {
				t.Fatalf("temp_store = %d, esperaba %d", got, c.want)
			}
		})
	}
}

// TestVacuumFailureRestoresTempStore: si VACUUM falla (otra conexión tiene
// el lock de escritura), el error llega al llamador y temp_store vuelve a
// MEMORY igualmente.
func TestVacuumFailureRestoresTempStore(t *testing.T) {
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()
	fillFreelist(t, d, 3000)
	if _, err := d.Exec("PRAGMA busy_timeout = 50"); err != nil {
		t.Fatalf("busy_timeout: %v", err)
	}

	other, err := sql.Open("sqlite", filepath.Join(dir, databaseFile))
	if err != nil {
		t.Fatalf("open other: %v", err)
	}
	defer other.Close()
	other.SetMaxOpenConns(1)
	tx, err := other.Begin()
	if err != nil {
		t.Fatalf("begin other: %v", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("INSERT INTO vacuum_pad VALUES ('lock')"); err != nil {
		t.Fatalf("lock: %v", err)
	}

	if err := d.vacuum(); err == nil {
		t.Fatal("vacuum sin error con otra conexión escribiendo, esperaba SQLITE_BUSY")
	}
	if got := pragmaTempStore(t, d); got != 2 {
		t.Fatalf("temp_store tras el fallo = %d, esperaba 2 (MEMORY)", got)
	}
}
