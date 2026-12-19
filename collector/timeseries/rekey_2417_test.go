// rekey_2417_test.go — reatar una serie a otra clave sin perder el histórico.
//
// El daño que cubren estos tests es el de #2417: renombrar un router partía su
// serie en dos y el histórico anterior quedaba inalcanzable. La comprobación
// que importa no es que el renombrado no falle, sino que después de moverla la
// serie destino contenga TODO lo que había en las dos.
package timeseries

import "testing"

// seedBucket mete una fila de rollup a pelo. Se escribe directa y no a través
// del flush porque lo que se prueba es el movimiento de agregados ya
// consolidados, que es justo lo que el renombrado dejaba atrás.
func seedBucket(t *testing.T, ts *TimeSeries, key string, bucketTS int64, n int, min, max, sum float64) {
	t.Helper()
	var id int64
	if err := ts.db.QueryRow("SELECT id FROM metrics WHERE key = ?", key).Scan(&id); err != nil {
		t.Fatalf("id de %s: %v", key, err)
	}
	if _, err := ts.db.Exec(`INSERT INTO buckets (bucket_ts, metric_id, n, min, max, avg, sum)
	                         VALUES (?, ?, ?, ?, ?, ?, ?)`, bucketTS, id, n, min, max, sum/float64(n), sum); err != nil {
		t.Fatalf("sembrar bucket de %s: %v", key, err)
	}
	if _, err := ts.db.Exec(`INSERT INTO daily (date, metric_id, n, min, max, avg, sum)
	                         VALUES (?, ?, ?, ?, ?, ?, ?)`, "2026-12-01", id, n, min, max, sum/float64(n), sum); err != nil {
		t.Fatalf("sembrar daily de %s: %v", key, err)
	}
}

func bucketCount(t *testing.T, ts *TimeSeries, key string) int {
	t.Helper()
	var n int
	if err := ts.db.QueryRow(`SELECT COUNT(*) FROM buckets
	                          WHERE metric_id = (SELECT id FROM metrics WHERE key = ?)`, key).Scan(&n); err != nil {
		t.Fatalf("contar buckets de %s: %v", key, err)
	}
	return n
}

func metricExists(t *testing.T, ts *TimeSeries, key string) bool {
	t.Helper()
	var n int
	if err := ts.db.QueryRow("SELECT COUNT(*) FROM metrics WHERE key = ?", key).Scan(&n); err != nil {
		t.Fatalf("existe %s: %v", key, err)
	}
	return n > 0
}

// Caso del gateway renombrado una sola vez: la clave destino no existe, así
// que basta cambiar la etiqueta. El histórico no se mueve ni se duplica.
func TestRekeyMetricRenamesWhenTheTargetKeyIsFree(t *testing.T) {
	ts := newTestTS(t)
	defer ts.Close()
	mustRegister(t, ts, "tcp_latency_ms.mercurys")
	seedBucket(t, ts, "tcp_latency_ms.mercurys", 1000, 10, 1, 9, 50)

	res, err := ts.RekeyMetric("tcp_latency_ms.mercurys", "tcp_latency_ms.switch-ms108gs")
	if err != nil {
		t.Fatalf("RekeyMetric: %v", err)
	}
	if !res.Renamed || res.Merged {
		t.Fatalf("se esperaba un renombrado puro, no una fusión: %+v", res)
	}
	if metricExists(t, ts, "tcp_latency_ms.mercurys") {
		t.Error("la clave antigua sigue existiendo tras el renombrado")
	}
	if got := bucketCount(t, ts, "tcp_latency_ms.switch-ms108gs"); got != 1 {
		t.Errorf("buckets en la clave nueva = %d, se esperaba 1", got)
	}
}

// El caso que de verdad dolía: el router se llamaba "redmi-ax6", se renombró a
// "RT2 AX6" y nació tcp_latency_ms.rt2-ax6, mientras el histórico anterior
// seguía bajo la clave que coincide con el id. Mover la serie nueva a la clave
// del id tiene que SUMAR las dos, no pisar una con otra.
func TestRekeyMetricMergesBothHistoriesIntoTheIDKey(t *testing.T) {
	ts := newTestTS(t)
	defer ts.Close()
	mustRegister(t, ts, "tcp_latency_ms.redmi-ax6") // histórico antiguo
	mustRegister(t, ts, "tcp_latency_ms.rt2-ax6")   // serie viva tras renombrar
	seedBucket(t, ts, "tcp_latency_ms.redmi-ax6", 1000, 10, 1, 9, 50)
	seedBucket(t, ts, "tcp_latency_ms.rt2-ax6", 2000, 10, 2, 8, 40)

	res, err := ts.RekeyMetric("tcp_latency_ms.rt2-ax6", "tcp_latency_ms.redmi-ax6")
	if err != nil {
		t.Fatalf("RekeyMetric: %v", err)
	}
	if !res.Merged || res.Renamed {
		t.Fatalf("se esperaba una fusión: %+v", res)
	}
	if metricExists(t, ts, "tcp_latency_ms.rt2-ax6") {
		t.Error("la serie origen sigue existiendo tras la fusión")
	}
	if got := bucketCount(t, ts, "tcp_latency_ms.redmi-ax6"); got != 2 {
		t.Errorf("buckets fusionados = %d, se esperaban 2 (uno de cada serie)", got)
	}
	// daily sí solapa: las dos sembraron el mismo día, y ahí se ve si se
	// combinan de verdad o si una sobrescribe a la otra.
	var n int
	var min, max, avg, sum float64
	if err := ts.db.QueryRow(`SELECT n, min, max, avg, sum FROM daily
	                          WHERE date = '2026-12-01'
	                            AND metric_id = (SELECT id FROM metrics WHERE key = 'tcp_latency_ms.redmi-ax6')`).
		Scan(&n, &min, &max, &avg, &sum); err != nil {
		t.Fatalf("leer el daily fusionado: %v", err)
	}
	if n != 20 || sum != 90 {
		t.Errorf("daily fusionado: n=%d sum=%v, se esperaba n=20 sum=90", n, sum)
	}
	if min != 1 || max != 9 {
		t.Errorf("daily fusionado: min=%v max=%v, se esperaba min=1 max=9", min, max)
	}
	if avg != 4.5 {
		t.Errorf("avg fusionada = %v, se esperaba 4.5 (sum/n), no la media de las medias", avg)
	}
}

// Arrancar dos veces no puede volver a mover nada ni duplicar el histórico:
// la migración se ejecuta en cada arranque de cada sonda.
func TestRekeyMetricIsIdempotent(t *testing.T) {
	ts := newTestTS(t)
	defer ts.Close()
	mustRegister(t, ts, "tcp_ok.rt3-ax6")
	seedBucket(t, ts, "tcp_ok.rt3-ax6", 1000, 4, 1, 1, 4)

	if _, err := ts.RekeyMetric("tcp_ok.rt3-ax6", "tcp_ok.redmi-ax6-2"); err != nil {
		t.Fatalf("primer rekey: %v", err)
	}
	res, err := ts.RekeyMetric("tcp_ok.rt3-ax6", "tcp_ok.redmi-ax6-2")
	if err != nil {
		t.Fatalf("segundo rekey: %v", err)
	}
	if res.Done() {
		t.Errorf("el segundo rekey movió algo: %+v", res)
	}
	if got := bucketCount(t, ts, "tcp_ok.redmi-ax6-2"); got != 1 {
		t.Errorf("buckets tras dos pasadas = %d, se esperaba 1", got)
	}
}

// Una clave origen que no existe es el caso normal en una instalación nueva:
// no es un error y no debe ensuciar el arranque.
func TestRekeyMetricIgnoresAMissingSource(t *testing.T) {
	ts := newTestTS(t)
	defer ts.Close()
	res, err := ts.RekeyMetric("tcp_ok.no-existe", "tcp_ok.gateway")
	if err != nil {
		t.Fatalf("RekeyMetric con origen ausente: %v", err)
	}
	if res.Done() {
		t.Errorf("movió algo sin origen: %+v", res)
	}
	if metricExists(t, ts, "tcp_ok.gateway") {
		t.Error("se creó la clave destino sin que hubiera serie que mover")
	}
}

// Las muestras pendientes de volcar apuntan al metric_id que la fusión borra:
// si no se reapuntan, el siguiente flush falla por clave foránea y se pierde
// todo lo que hubiera en el buffer.
func TestRekeyMetricRetargetsPendingSamples(t *testing.T) {
	ts := newTestTS(t)
	defer ts.Close()
	mustRegister(t, ts, "tcp_latency_ms.redmi-ax6-3")
	mustRegister(t, ts, "tcp_latency_ms.rt4-ax6")
	if !ts.Write("tcp_latency_ms.rt4-ax6", 12) {
		t.Fatal("Write en la serie origen devolvió false")
	}

	if _, err := ts.RekeyMetric("tcp_latency_ms.rt4-ax6", "tcp_latency_ms.redmi-ax6-3"); err != nil {
		t.Fatalf("RekeyMetric: %v", err)
	}
	ts.mu.Lock()
	ts.flushLocked()
	ts.mu.Unlock()

	var n int
	if err := ts.db.QueryRow(`SELECT COUNT(*) FROM samples
	                          WHERE metric_id = (SELECT id FROM metrics WHERE key = 'tcp_latency_ms.redmi-ax6-3')`).
		Scan(&n); err != nil {
		t.Fatalf("contar samples: %v", err)
	}
	if n != 1 {
		t.Errorf("muestras volcadas en la serie destino = %d, se esperaba 1", n)
	}
}
