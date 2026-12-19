package timeseries

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// walSize devuelve el tamaño del -wal en bytes (0 si no existe).
func walSize(t *testing.T, dbPath string) int64 {
	t.Helper()
	fi, err := os.Stat(dbPath + "-wal")
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatalf("stat wal: %v", err)
	}
	return fi.Size()
}

func dbPages(t *testing.T, ts *TimeSeries) (pageCount, freelist, pageSize int) {
	t.Helper()
	if err := ts.db.QueryRow("PRAGMA page_count").Scan(&pageCount); err != nil {
		t.Fatalf("page_count: %v", err)
	}
	if err := ts.db.QueryRow("PRAGMA freelist_count").Scan(&freelist); err != nil {
		t.Fatalf("freelist_count: %v", err)
	}
	if err := ts.db.QueryRow("PRAGMA page_size").Scan(&pageSize); err != nil {
		t.Fatalf("page_size: %v", err)
	}
	return
}

// seedForVacuum deja la base en la forma que tiene en producción al entrar el
// job: muchas filas vivas y bastantes páginas libres por la purga de raw, que
// es lo que dispara el VACUUM. Devuelve la ruta del fichero.
func seedForVacuum(t *testing.T, ts *TimeSeries, dir string) string {
	t.Helper()
	mustRegister(t, ts, "m")
	now := time.Now().Unix()

	// Filas vivas: dan cuerpo a la base para que una reescritura completa se
	// distinga de un WAL normal.
	tx, err := ts.db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	st, err := tx.Prepare("INSERT INTO samples (ts, metric_id, value) VALUES (?,1,?)")
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	for i := 0; i < 120000; i++ {
		if _, err := st.Exec(now-int64(i%(6*86400)), float64(i)); err != nil {
			t.Fatalf("insert vivo: %v", err)
		}
	}
	// Filas caducadas: la purga del job las borra y eso genera el freelist.
	for i := 0; i < 90000; i++ {
		if _, err := st.Exec(now-rawRetentionS-int64(i%86400)-1, float64(i)); err != nil {
			t.Fatalf("insert caducado: %v", err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if _, err := ts.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		t.Fatalf("checkpoint previo: %v", err)
	}
	return filepath.Join(dir, "metrics.db")
}

// El job deja el WAL con una copia completa de la base. El VACUUM reescribe
// cada página dentro del WAL y el único checkpoint del job se ejecuta antes,
// así que nadie lo trunca: en la instancia medida son 68 MB de WAL permanentes
// junto a una base de 68 MB, hasta el job del día siguiente.
func TestNightlyJobLeavesWalInflated(t *testing.T) {
	dir := t.TempDir()
	ts, err := NewTimeSeries(filepath.Join(dir, "metrics.db"))
	if err != nil {
		t.Fatalf("abrir: %v", err)
	}
	defer ts.Close()
	path := seedForVacuum(t, ts, dir)

	// El freelist lo produce la purga que ejecuta el propio job, así que antes
	// de llamarlo la base está compacta.
	pagesBefore, freeBefore, pageSize := dbPages(t, ts)
	walBefore := walSize(t, path)

	ts.NightlyJob()

	walAfter := walSize(t, path)
	pagesAfter, freeAfter, _ := dbPages(t, ts)
	dbBytes := int64(pagesAfter * pageSize)

	// Sin VACUUM el caso no prueba nada, así que se comprueba que ocurrió: una
	// reescritura completa deja la base sin una sola página libre.
	if freeAfter != 0 {
		t.Fatalf("el sembrado no llegó a disparar el VACUUM (freelist tras el job = %d): el caso no prueba nada", freeAfter)
	}

	t.Logf("antes:  base %d páginas, freelist %d, wal %d B", pagesBefore, freeBefore, walBefore)
	t.Logf("después: base %d páginas (%d B), freelist %d, wal %d B (%.0f%% de la base)",
		pagesAfter, dbBytes, freeAfter, walAfter, 100*float64(walAfter)/float64(dbBytes))

	// Medio tamaño de la base es muy por encima de cualquier WAL de trabajo y
	// muy por debajo de la reescritura completa que deja el orden actual.
	if walAfter > dbBytes/2 {
		t.Errorf("el job deja un WAL de %d B con una base de %d B: el checkpoint tiene que ir después del VACUUM",
			walAfter, dbBytes)
	}
}

// Los pragmas del DSN se aplican en silencio: un nombre mal escrito no devuelve
// error, simplemente no tiene efecto. Este caso comprueba sobre la conexión
// abierta que los tres que acotan el consumo del daemon están realmente puestos.
func TestDSNPragmasApplied(t *testing.T) {
	ts := newTestTS(t)

	var cache int
	if err := ts.db.QueryRow("PRAGMA cache_size").Scan(&cache); err != nil {
		t.Fatalf("cache_size: %v", err)
	}
	if cache != -cacheSizeKiB {
		t.Errorf("cache_size = %d, esperaba %d: el pragma del DSN no se aplicó", cache, -cacheSizeKiB)
	}

	var limit int64
	if err := ts.db.QueryRow("PRAGMA journal_size_limit").Scan(&limit); err != nil {
		t.Fatalf("journal_size_limit: %v", err)
	}
	if limit != walSizeLimitBytes {
		t.Errorf("journal_size_limit = %d, esperaba %d: sin él un WAL inflado no vuelve a su sitio", limit, walSizeLimitBytes)
	}

	var mode string
	if err := ts.db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatalf("journal_mode: %v", err)
	}
	if mode != "wal" {
		t.Errorf("journal_mode = %q, esperaba wal", mode)
	}
}

// El umbral de VACUUM es un número absoluto de páginas, así que en una base que
// ha crecido lo supera la purga de cualquier día y la reescritura completa pasa
// de excepcional a diaria. La instancia medida lleva diez noches seguidas con el
// freelist entre 1510 y 1646 páginas, siempre por encima del umbral de 1000, lo
// que son 6 MB recuperados reescribiendo 68 MB.
func TestVacuumThresholdIsRelativeToSize(t *testing.T) {
	cases := []struct {
		name            string
		pages, freelist int
		want            bool
	}{
		{"base pequeña muy fragmentada", 2000, 1200, true},
		{"producción: 9 por ciento libre", 17594, 1646, false},
		{"base grande realmente fragmentada", 17594, 6000, true},
		{"base limpia", 17594, 10, false},
	}
	for _, c := range cases {
		if got := shouldVacuum(c.freelist, c.pages); got != c.want {
			t.Errorf("%s (%d libres de %d, %.0f%%): shouldVacuum=%v, esperaba %v",
				c.name, c.freelist, c.pages, 100*float64(c.freelist)/float64(c.pages), got, c.want)
		}
	}
	_ = fmt.Sprint()
}
