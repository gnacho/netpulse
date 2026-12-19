// meta_2419_test.go — #2419: el colector publica su versión en su propia BD,
// que es el único canal que el servidor ya tiene con él.
package timeseries

import (
	"path/filepath"
	"testing"
)

func openTS(t *testing.T) *TimeSeries {
	t.Helper()
	ts, err := NewTimeSeries(filepath.Join(t.TempDir(), "metrics.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ts.Close() })
	return ts
}

func TestMetaIdaYVuelta2419(t *testing.T) {
	ts := openTS(t)

	if v, err := ts.Meta("version"); err != nil || v != "" {
		t.Fatalf("base nueva: v=%q err=%v, se esperaba vacío sin error", v, err)
	}
	if err := ts.SetMeta("version", "2.59.0+9ad87d0c"); err != nil {
		t.Fatal(err)
	}
	v, err := ts.Meta("version")
	if err != nil || v != "2.59.0+9ad87d0c" {
		t.Fatalf("v=%q err=%v", v, err)
	}
}

// Cada arranque reescribe la clave: si se insertara sin más, el segundo
// arranque reventaría por la primary key y el colector reportaría para siempre
// la versión con la que se instaló, que es justo el fallo de la issue.
func TestMetaSeSobrescribeEnCadaArranque2419(t *testing.T) {
	ts := openTS(t)

	if err := ts.SetMeta("version", "2.9.1"); err != nil {
		t.Fatal(err)
	}
	if err := ts.SetMeta("version", "2.59.0"); err != nil {
		t.Fatalf("el segundo arranque no debe fallar: %v", err)
	}
	v, _ := ts.Meta("version")
	if v != "2.59.0" {
		t.Fatalf("v=%q, se esperaba la versión del último arranque", v)
	}

	var n int
	if err := ts.db.QueryRow("SELECT COUNT(*) FROM meta WHERE key='version'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("filas de 'version' = %d, se esperaba 1", n)
	}
}

// La escritura es directa y no pasa por el buffer de muestras: el servidor debe
// poder leer la versión aunque el colector no llegue a hacer flush de nada.
func TestMetaNoEsperaAlFlush2419(t *testing.T) {
	ts := openTS(t)

	if err := ts.SetMeta("started_at", "1766000000"); err != nil {
		t.Fatal(err)
	}
	var v string
	if err := ts.db.QueryRow("SELECT value FROM meta WHERE key='started_at'").Scan(&v); err != nil {
		t.Fatalf("el dato debería estar en la BD sin flush previo: %v", err)
	}
	if v != "1766000000" {
		t.Fatalf("v=%q", v)
	}
}
