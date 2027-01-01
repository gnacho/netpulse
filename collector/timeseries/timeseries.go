// timeseries.go — módulo de referencia: series temporales en SQLite (Go + modernc.org/sqlite)
// Uso:
//
//	ts, _ := NewTimeSeries("data/metrics.db")
//	ts.RegisterMetric(Metric{Key: "latency_ms", Unit: "ms", Kind: "gauge", MaxValue: ptr(60000.0)})
//	ts.Write("latency_ms", 12.3)          // buffer; flush cada 1s/50 muestras
//	ts.RunNightlyJob(ctx, 3, 30)          // job diario 03:30 local (rollup+purga+mantenimiento)
//	ts.Series("latency_ms", from, to, 800)
//	ts.Close()                            // SIGTERM: flush + checkpoint
package timeseries

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const (
	rawRetentionS    = 7 * 86400
	bucketRetentionS = 366 * 86400
	bucketS          = 300
	flushBatch       = 50
	// bufferCap acota la memoria si la DB falla (FS RO/disco lleno): drop-oldest.
	bufferCap = 10000
	// dropLogEvery limita el spam del aviso de drops (como mucho 1 aviso/intervalo).
	dropLogEvery = time.Minute
	// Umbral del VACUUM: fracción de páginas libres y mínimo absoluto. Un 25%
	// libre sí justifica reescribir; el 9% que deja la purga diaria no.
	vacuumFreeRatio    = 0.25
	vacuumMinFreePages = 1000
	// Tamaño al que vuelve el WAL tras un checkpoint. Con un escritor y flush
	// cada segundo el WAL de trabajo es de kilobytes; 16 MB solo acota los
	// picos sin forzar truncados en la escritura normal.
	walSizeLimitBytes = 16 << 20
	// Caché de páginas en KiB. Medido sobre la base de 68 MB de una instancia
	// real, ejecutando el trabajo del job nocturno: con 64 MB de caché el
	// proceso se queda en 88 MB de RSS y con 8 MB en 32 MB, con la misma
	// duración dentro del ruido de medida. Eran 56 MB de residente a cambio de
	// nada, en un daemon pensado también para equipos con poca memoria.
	cacheSizeKiB = 8000
)

type Metric struct {
	ID       int64
	Key      string
	Unit     string
	Kind     string // "gauge" | "counter"
	MaxValue *float64
	MaxRate  *float64
	MaxDaily *float64
}

type sample struct {
	ts       int64
	metricID int64
	value    float64
}

type TimeSeries struct {
	db          *sql.DB
	mu          sync.Mutex
	metrics     map[string]Metric
	lastGood    map[int64]float64
	buffer      []sample
	dropped     int64 // muestras descartadas por buffer lleno (drop-oldest)
	lastDropLog time.Time
	done        chan struct{}
	wg          sync.WaitGroup
}

func NewTimeSeries(path string) (*TimeSeries, error) {
	// journal_size_limit acota el fichero WAL al que se vuelve tras un
	// checkpoint. Sin él, cualquier transacción grande (un VACUUM, o una purga
	// acumulada tras días parado) deja el WAL en su tamaño máximo histórico
	// para siempre, porque el checkpoint automático recicla el espacio sin
	// devolverlo. Es la red de seguridad del checkpoint del job nocturno.
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_pragma=cache_size(%d)&_pragma=busy_timeout(5000)&_pragma=journal_size_limit(%d)", path, -cacheSizeKiB, walSizeLimitBytes)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite: 1 escritor; serializa también lecturas para evitar SQLITE_BUSY
	if _, err := db.Exec(schemaSQL); err != nil {
		db.Close()
		return nil, err
	}
	t := &TimeSeries{db: db, metrics: map[string]Metric{}, lastGood: map[int64]float64{}, done: make(chan struct{})}
	rows, err := db.Query("SELECT id, key, unit, kind, max_value, max_rate, max_daily FROM metrics")
	if err != nil {
		db.Close()
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var m Metric
		if err := rows.Scan(&m.ID, &m.Key, &m.Unit, &m.Kind, &m.MaxValue, &m.MaxRate, &m.MaxDaily); err != nil {
			db.Close() // no fugues la conexión si el scan inicial falla
			return nil, err
		}
		t.metrics[m.Key] = m
	}
	if err := rows.Err(); err != nil {
		db.Close()
		return nil, err
	}
	t.wg.Add(1)
	go t.flushLoop()
	return t, nil
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS metrics (
  id INTEGER PRIMARY KEY, key TEXT NOT NULL UNIQUE, unit TEXT NOT NULL,
  kind TEXT NOT NULL DEFAULT 'gauge',
  max_value REAL, max_rate REAL, max_daily REAL
);
CREATE TABLE IF NOT EXISTS samples (
  ts INTEGER NOT NULL, metric_id INTEGER NOT NULL REFERENCES metrics(id), value REAL NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_samples_metric_ts ON samples(metric_id, ts);
CREATE TABLE IF NOT EXISTS buckets (
  bucket_ts INTEGER NOT NULL, metric_id INTEGER NOT NULL REFERENCES metrics(id),
  n INTEGER NOT NULL, min REAL NOT NULL, max REAL NOT NULL, avg REAL NOT NULL, sum REAL NOT NULL,
  PRIMARY KEY (metric_id, bucket_ts)
);
CREATE TABLE IF NOT EXISTS daily (
  date TEXT NOT NULL, metric_id INTEGER NOT NULL REFERENCES metrics(id),
  n INTEGER NOT NULL, min REAL NOT NULL, max REAL NOT NULL, avg REAL NOT NULL, sum REAL NOT NULL,
  PRIMARY KEY (metric_id, date)
);
-- meta (#2419): datos del proceso que escribe esta base. El colector no tiene
-- vía de actualización y nada reportaba su versión, así que una instalación se
-- quedaba en el build con el que nació, en silencio: la auditada llevaba
-- cuatro meses y cincuenta versiones de retraso. La BD es el único canal que
-- el servidor ya tiene con el colector (la lee directa, sin red ni puertos),
-- de modo que la versión viaja por aquí y no por el /healthz, que puede no
-- ser alcanzable desde el servidor.
CREATE TABLE IF NOT EXISTS meta (
  key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at INTEGER NOT NULL
);`

// SetMeta guarda un dato del proceso escritor (#2419). Escritura directa y no
// por el buffer de muestras: son cuatro filas que se tocan al arrancar y en
// cada latido, no series temporales, y deben estar visibles de inmediato para
// que el servidor pueda reportar la versión aunque el colector muera después.
func (t *TimeSeries) SetMeta(key, value string) error {
	_, err := t.db.Exec(
		`INSERT INTO meta (key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, time.Now().Unix())
	return err
}

// Meta lee un dato del escritor. Devuelve "" si no está.
func (t *TimeSeries) Meta(key string) (string, error) {
	var v string
	err := t.db.QueryRow("SELECT value FROM meta WHERE key = ?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func (t *TimeSeries) RegisterMetric(m Metric) error {
	if _, err := t.db.Exec(`INSERT OR IGNORE INTO metrics (key, unit, kind, max_value, max_rate, max_daily)
	                     VALUES (?, ?, ?, ?, ?, ?)`,
		m.Key, m.Unit, orDefault(m.Kind, "gauge"), m.MaxValue, m.MaxRate, m.MaxDaily); err != nil {
		return err
	}
	if err := t.db.QueryRow("SELECT id FROM metrics WHERE key = ?", m.Key).Scan(&m.ID); err != nil {
		return err
	}
	t.mu.Lock()
	t.metrics[m.Key] = m
	t.mu.Unlock()
	return nil
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// Write aplica el filtro de sanidad y encola.
func (t *TimeSeries) Write(key string, value float64) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	m, ok := t.metrics[key]
	if !ok {
		return false
	}
	if value < 0 {
		slog.Warn("[SANITY] muestra descartada (negativo)", "key", key, "value", value)
		return false
	}
	if m.MaxValue != nil && value > *m.MaxValue {
		slog.Warn("[SANITY] muestra descartada (> max_value)", "key", key, "value", value, "max_value", *m.MaxValue)
		return false
	}
	if m.Kind == "counter" {
		if prev, ok := t.lastGood[m.ID]; ok {
			delta := value - prev
			if delta < 0 {
				slog.Warn("[SANITY] reset de counter, nueva base", "key", key, "prev", prev, "value", value)
			} else if m.MaxRate != nil && delta > *m.MaxRate {
				slog.Warn("[SANITY] muestra descartada (delta > max_rate)", "key", key, "value", value, "delta", delta, "max_rate", *m.MaxRate)
				return false
			}
		}
	}
	t.lastGood[m.ID] = value
	t.buffer = append(t.buffer, sample{ts: time.Now().Unix(), metricID: m.ID, value: value})
	if len(t.buffer) >= flushBatch {
		t.flushLocked()
	}
	t.capBufferLocked()
	return true
}

// capBufferLocked aplica la cota del buffer (drop-oldest): si la DB falla el
// buffer no puede crecer sin límite — crítico en un FS degradado (router).
func (t *TimeSeries) capBufferLocked() {
	if len(t.buffer) <= bufferCap {
		return
	}
	drop := len(t.buffer) - bufferCap
	copy(t.buffer, t.buffer[drop:])
	t.buffer = t.buffer[:bufferCap]
	t.dropped += int64(drop)
	if time.Since(t.lastDropLog) >= dropLogEvery {
		t.lastDropLog = time.Now()
		slog.Warn("buffer lleno: descartando muestras antiguas (drop-oldest)",
			"dropped_total", t.dropped, "cap", bufferCap)
	}
}

// Dropped: total acumulado de muestras descartadas por buffer lleno.
func (t *TimeSeries) Dropped() int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.dropped
}

func (t *TimeSeries) flushLoop() {
	defer t.wg.Done()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-t.done:
			return
		case <-tick.C:
			t.mu.Lock()
			t.flushLocked()
			t.mu.Unlock()
		}
	}
}

func (t *TimeSeries) flushLocked() {
	if len(t.buffer) == 0 {
		return
	}
	tx, err := t.db.Begin()
	if err != nil {
		slog.Error("flush: begin", "err", err)
		return
	}
	stmt, err := tx.Prepare("INSERT INTO samples (ts, metric_id, value) VALUES (?, ?, ?)")
	if err != nil {
		slog.Error("flush: prepare", "err", err)
		tx.Rollback()
		return
	}
	for _, s := range t.buffer {
		if _, err := stmt.Exec(s.ts, s.metricID, s.value); err != nil {
			slog.Error("flush: insert", "err", err)
		}
	}
	stmt.Close()
	if err := tx.Commit(); err != nil {
		slog.Error("flush: commit", "err", err)
		return
	}
	t.buffer = t.buffer[:0]
}

// NightlyJob ejecuta el orden obligatorio: rollup → purga → optimize →
// ANALYZE → VACUUM condicional → checkpoint. El checkpoint cierra la lista
// porque cada paso anterior escribe en el WAL.
func (t *TimeSeries) NightlyJob() {
	t.mu.Lock()
	t.flushLocked()
	t.mu.Unlock()
	start := time.Now()
	now := time.Now().Unix()

	// Se agrega desde el último bucket, no solo las últimas 48 h: si el equipo
	// ha estado varias noches apagado, lo pendiente aún está en samples y la
	// purga de abajo no debe llegar antes. Siempre en límite de bucket: el
	// REPLACE de uno a medias perdería la otra parte.
	from := (now - 48*3600) / bucketS * bucketS
	var last sql.NullInt64
	if err := t.db.QueryRow("SELECT MAX(bucket_ts) FROM buckets").Scan(&last); err != nil {
		slog.Error("NightlyJob: último bucket", "err", err)
	} else {
		from = min(from, last.Int64)
	}

	// Cada paso loguea su error: un fallo nocturno silencioso es inobservable.
	if _, err := t.db.Exec(fmt.Sprintf(`
	  INSERT OR REPLACE INTO buckets (bucket_ts, metric_id, n, min, max, avg, sum)
	  SELECT (ts / %d) * %d, metric_id, COUNT(*), MIN(value), MAX(value), AVG(value),
	         CASE WHEN (SELECT kind FROM metrics WHERE id = metric_id) = 'counter'
	              THEN MAX(value) - MIN(value) ELSE SUM(value) END
	  FROM samples WHERE ts >= ?
	  GROUP BY metric_id, ts / %d`, bucketS, bucketS, bucketS), from); err != nil {
		slog.Error("NightlyJob: rollup 5min", "err", err)
	}

	fromDate := time.Unix(min(from, now-35*86400), 0).UTC().Format("2006-01-02")
	if _, err := t.db.Exec(`
	  INSERT OR REPLACE INTO daily (date, metric_id, n, min, max, avg, sum)
	  SELECT date(bucket_ts, 'unixepoch'), metric_id, SUM(n), MIN(min), MAX(max),
	         SUM(sum) * 1.0 / SUM(n), SUM(sum)
	  FROM buckets WHERE date(bucket_ts, 'unixepoch') >= ?
	  GROUP BY metric_id, date(bucket_ts, 'unixepoch')`, fromDate); err != nil {
		slog.Error("NightlyJob: rollup diario", "err", err)
	}

	if _, err := t.db.Exec("DELETE FROM samples WHERE ts < ?", now-rawRetentionS); err != nil {
		slog.Error("NightlyJob: purga raw", "err", err)
	}
	if _, err := t.db.Exec("DELETE FROM buckets WHERE bucket_ts < ?", now-bucketRetentionS); err != nil {
		slog.Error("NightlyJob: purga buckets", "err", err)
	}
	if _, err := t.db.Exec("PRAGMA optimize"); err != nil {
		slog.Error("NightlyJob: optimize", "err", err)
	}
	if _, err := t.db.Exec("ANALYZE"); err != nil {
		slog.Error("NightlyJob: analyze", "err", err)
	}
	var freelist int
	if err := t.db.QueryRow("PRAGMA freelist_count").Scan(&freelist); err != nil {
		slog.Error("NightlyJob: freelist_count", "err", err)
	}
	var pageCount int
	if err := t.db.QueryRow("PRAGMA page_count").Scan(&pageCount); err != nil {
		slog.Error("NightlyJob: page_count", "err", err)
	}
	if shouldVacuum(freelist, pageCount) {
		if _, err := t.db.Exec("VACUUM"); err != nil {
			slog.Error("NightlyJob: vacuum", "err", err)
		}
	}

	// El checkpoint va al final, después de las purgas, de ANALYZE y sobre todo
	// del VACUUM: ese reescribe cada página de la base dentro del WAL, así que
	// truncar antes deja un WAL del tamaño de la base entera hasta el job del
	// día siguiente. En la instancia medida eran 68 MB de WAL junto a 68 MB de
	// base, el doble de disco del necesario en un daemon pensado para equipos
	// con poco espacio.
	if _, err := t.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		slog.Error("NightlyJob: checkpoint", "err", err)
	}
	if err := t.SetMeta(nightlyMetaKey, start.Format(time.RFC3339)); err != nil {
		slog.Error("NightlyJob: marca", "err", err)
	}
	slog.Info("NightlyJob completado", "duracion", time.Since(start), "freelist", freelist)
}

// shouldVacuum decide si compensa reescribir la base entera. El criterio es la
// fracción de páginas libres, no un número absoluto: en una base que ha crecido,
// la purga diaria de un solo día ya supera cualquier umbral fijo y la
// reescritura completa deja de ser excepcional para volverse diaria, lo que en
// la flash de un router es justo lo que no se quiere. El mínimo absoluto evita
// vacuar una base recién creada, donde cualquier fracción es ruido.
func shouldVacuum(freelist, pageCount int) bool {
	if freelist < vacuumMinFreePages {
		return false
	}
	if pageCount <= 0 {
		return false
	}
	return float64(freelist)/float64(pageCount) >= vacuumFreeRatio
}

// nightlyMetaKey guarda en meta cuándo corrió el último job.
const nightlyMetaKey = "nightly_job"

// nightlyPending indica si el job programado más reciente se quedó sin correr.
func (t *TimeSeries) nightlyPending(now time.Time, hour, min int) bool {
	due := time.Date(now.Year(), now.Month(), now.Day(), hour, min, 0, 0, now.Location())
	if due.After(now) {
		due = due.AddDate(0, 0, -1)
	}
	v, err := t.Meta(nightlyMetaKey)
	if err != nil {
		slog.Error("NightlyJob: leer marca", "err", err)
		return false
	}
	ran, err := time.Parse(time.RFC3339, v)
	return err != nil || ran.Before(due)
}

// RunNightlyJob programa el job a hour:min local cada día hasta ctx.Done(). Si
// el equipo estaba apagado a esa hora, lo ejecuta al arrancar.
func (t *TimeSeries) RunNightlyJob(ctx context.Context, hour, min int) {
	t.wg.Add(1)
	go t.runNightlyJob(ctx, hour, min)
}

func (t *TimeSeries) runNightlyJob(ctx context.Context, hour, min int) {
	defer t.wg.Done()
	if t.nightlyPending(time.Now(), hour, min) {
		t.NightlyJob()
	}
	for {
		now := time.Now()
		next := time.Date(now.Year(), now.Month(), now.Day(), hour, min, 0, 0, now.Location())
		if !next.After(now) {
			next = next.Add(24 * time.Hour)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(next)):
			t.NightlyJob()
		}
	}
}

type Point [2]float64 // [ts, value]

// Series devuelve la serie downsampleada y selecciona la fuente según el rango.
func (t *TimeSeries) Series(key string, from, to int64, points int) (string, []Point, error) {
	t.mu.Lock()
	m, ok := t.metrics[key]
	t.mu.Unlock()
	if !ok {
		return "", nil, fmt.Errorf("métrica desconocida: %s", key)
	}
	var rows *sql.Rows
	var err error
	var resolution string
	switch span := to - from; {
	case span <= 2*86400:
		resolution = "raw"
		rows, err = t.db.Query("SELECT ts, value FROM samples WHERE metric_id = ? AND ts BETWEEN ? AND ? ORDER BY ts", m.ID, from, to)
	case span <= 60*86400:
		resolution = "5m"
		rows, err = t.db.Query("SELECT bucket_ts, avg FROM buckets WHERE metric_id = ? AND bucket_ts BETWEEN ? AND ? ORDER BY bucket_ts", m.ID, from, to)
	default:
		resolution = "1d"
		rows, err = t.db.Query("SELECT CAST(strftime('%s', date) AS INTEGER), avg FROM daily WHERE metric_id = ? AND date BETWEEN date(?, 'unixepoch') AND date(?, 'unixepoch') ORDER BY date", m.ID, from, to)
	}
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()
	var data []Point
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p[0], &p[1]); err != nil {
			return "", nil, err
		}
		data = append(data, p)
	}
	if points > 2000 {
		points = 2000
	}
	return resolution, LTTB(data, points), nil
}

// Health: tamaño del WAL, freelist y última muestra por métrica.
func (t *TimeSeries) Health(dbPath string) map[string]any {
	var walBytes int64
	if st, err := os.Stat(dbPath + "-wal"); err == nil {
		walBytes = st.Size()
	}
	var freelist int
	t.db.QueryRow("PRAGMA freelist_count").Scan(&freelist)
	last := map[int64]int64{}
	rows, err := t.db.Query("SELECT metric_id, MAX(ts) FROM samples GROUP BY metric_id")
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, ts int64
			rows.Scan(&id, &ts)
			last[id] = ts
		}
	}
	t.mu.Lock()
	pending := len(t.buffer)
	dropped := t.dropped
	t.mu.Unlock()
	return map[string]any{
		"wal_bytes": walBytes, "freelist_pages": freelist, "last_sample": last,
		"buffer_pending": pending, "buffer_dropped": dropped,
	}
}

// Close: SIGTERM — para el loop, vuelca el lote pendiente, checkpoint, espera a
// las goroutines (flushLoop/NightlyJob) y SOLO ENTONCES cierra la conexión:
// nadie toca la DB después de db.Close().
func (t *TimeSeries) Close() {
	close(t.done)
	t.mu.Lock()
	t.flushLocked()
	t.mu.Unlock()
	t.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	t.wg.Wait()
	t.db.Close()
}

// LTTB — Largest-Triangle-Three-Buckets; conserva la forma visual de la serie.
func LTTB(data []Point, threshold int) []Point {
	n := len(data)
	if threshold >= n || threshold <= 0 {
		return data
	}
	sampled := make([]Point, 0, threshold)
	sampled = append(sampled, data[0])
	every := float64(n-2) / float64(threshold-2)
	a := 0
	for i := 0; i < threshold-2; i++ {
		rangeStart := int(float64(i+1)*every) + 1
		rangeEnd := int(float64(i+2)*every) + 1
		if rangeEnd > n {
			rangeEnd = n
		}
		var avgX, avgY float64
		for j := rangeStart; j < rangeEnd; j++ {
			avgX += data[j][0]
			avgY += data[j][1]
		}
		avgX /= float64(rangeEnd - rangeStart)
		avgY /= float64(rangeEnd - rangeStart)
		bucketStart := int(float64(i)*every) + 1
		bucketEnd := int(float64(i+1)*every) + 1
		ax, ay := data[a][0], data[a][1]
		maxArea := -1.0
		nextA := bucketStart
		for j := bucketStart; j < bucketEnd; j++ {
			area := abs((ax-avgX)*(data[j][1]-ay) - (ax-data[j][0])*(avgY-ay))
			if area > maxArea {
				maxArea = area
				nextA = j
			}
		}
		sampled = append(sampled, data[nextA])
		a = nextA
	}
	return append(sampled, data[n-1])
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
