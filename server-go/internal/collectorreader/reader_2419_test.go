// reader_2419_test.go — #2419: leer la versión del colector de su propia base.
package collectorreader

import (
	"database/sql"
	"testing"
)

// El fixture de setupTestDB crea el esquema SIN tabla meta, que es exactamente
// la base de un colector anterior a este cambio: el caso que motiva la issue.
// Tiene que devolver vacío y NO un error, porque el servidor pinta el resto de
// la información del sistema con lo que venga y un error aquí se la cargaría.
func TestInfoSinTablaMeta2419(t *testing.T) {
	r, err := Open(setupTestDB(t))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	info, err := r.Info()
	if err != nil {
		t.Fatalf("un colector viejo no es un fallo de lectura: %v", err)
	}
	if info.Version != "" || info.StartedAt != 0 {
		t.Fatalf("se esperaba información vacía, llegó %+v", info)
	}
}

func TestInfoConTablaMeta2419(t *testing.T) {
	path := setupTestDB(t)
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at INTEGER NOT NULL);
		INSERT INTO meta (key, value, updated_at) VALUES ('version', '2.59.0+9ad87d0c', 1766000000);
		INSERT INTO meta (key, value, updated_at) VALUES ('started_at', '1766000000', 1766000000);
		INSERT INTO meta (key, value, updated_at) VALUES ('otra_cosa', 'ignorame', 1766000000);
	`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	info, err := r.Info()
	if err != nil {
		t.Fatal(err)
	}
	if info.Version != "2.59.0+9ad87d0c" {
		t.Errorf("version = %q", info.Version)
	}
	if info.StartedAt != 1766000000 {
		t.Errorf("startedAt = %d", info.StartedAt)
	}
}

// started_at ilegible no puede impedir que se reporte la versión, que es el
// dato por el que existe todo esto.
func TestInfoStartedAtCorrupto2419(t *testing.T) {
	path := setupTestDB(t)
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at INTEGER NOT NULL);
		INSERT INTO meta (key, value, updated_at) VALUES ('version', '2.9.1', 1766000000);
		INSERT INTO meta (key, value, updated_at) VALUES ('started_at', 'no-soy-un-numero', 1766000000);
	`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	info, err := r.Info()
	if err != nil {
		t.Fatal(err)
	}
	if info.Version != "2.9.1" {
		t.Errorf("version = %q, se esperaba 2.9.1", info.Version)
	}
	if info.StartedAt != 0 {
		t.Errorf("startedAt = %d, se esperaba 0", info.StartedAt)
	}
}
