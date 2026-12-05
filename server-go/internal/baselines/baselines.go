// Package baselines — baseline EWMA por franja horaria (issue #333) con la
// detección endurecida de #2291: escala logarítmica, mínimos por métrica y
// CUSUM para la deriva lenta.
//
// Cada métrica de cada unidad se compara con su propio histórico en la misma
// hora de la semana (168 franjas). El cálculo vive en log1p(x) para que un
// cambio de 10x pese casi lo mismo en cualquier orden de magnitud: el +1 de
// log1p se nota en valores pequeños y desaparece en los grandes. La fase de
// aprendizaje promedia exactamente
// (Welford) y después pasa a EWMA, que se adapta despacio a una red que
// cambia.
//
// El paquete solo mide y expone. No emite alertas: el consumidor decide qué
// hacer con Verdict.Reported y Verdict.Drift.
package baselines

import (
	"encoding/json"
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/db"
)

const (
	// baselinesKey cambia de v1 a v2 porque la media pasó de unidades crudas
	// a log1p. Los datos v1 no existen en producción (el store nunca se
	// alimentó), así que no hay migración.
	baselinesKey = "baselines.v2"

	// buckets: una franja por hora de la semana (7 x 24).
	buckets = 168

	// alpha: peso del EWMA tras la fase de aprendizaje. Cubre ~500 muestras
	// (1/alpha) y tarda ~350 en olvidar la mitad.
	alpha = 0.002

	// warmup: muestras por franja que se promedian exactamente (Welford)
	// antes de pasar a EWMA. Con un tick de 30 s esa franja recibe ~120
	// muestras por semana: el aprendizaje exacto cubre las primeras 4
	// semanas y luego manda la EWMA.
	warmup = 500

	// minSamples: mínimo para calcular z. Por debajo la varianza no es fiable.
	minSamples = 10

	// zThreshold: desviaciones estándar para reportar un valor atípico.
	zThreshold = 3.0

	// cusumInterval: el CUSUM se evalúa cada 5 min, no en cada tick. Con 30 s
	// de tick, acumular cada muestra convertiría el ruido en deriva.
	cusumInterval = 5 * time.Minute

	// saveInterval: el estado se guarda como mucho una vez por hora. El kv
	// reescribe el mapa entero, así que no se toca en cada observación.
	saveInterval = time.Hour
)

// Métricas que alimenta el poller desde MetricsRow.
const (
	MetricCPU        = "cpu"
	MetricRAM        = "ram"
	MetricTemp       = "temp"
	MetricWANLatency = "wan_latency"
	MetricWANRxBps   = "wan_rx_bps"
	MetricWANTxBps   = "wan_tx_bps"
)

// MetricSpec fija el mínimo en unidades crudas y los parámetros del CUSUM de
// una métrica. DriftH <= 0 desactiva la deriva para esa métrica.
type MetricSpec struct {
	// Floor: valor mínimo para reportar o acumular deriva. Evita hits
	// estadísticamente correctos e irrelevantes (una impresora que pasa de
	// 1 MB a 20 MB).
	Floor float64 `json:"floor"`
	// DriftK: referencia del CUSUM. Un cambio sostenido de 1 sigma o más
	// acumula, el ruido por debajo de 1 sigma no.
	DriftK float64 `json:"driftK"`
	// DriftH: umbral de la suma CUSUM para declarar deriva.
	DriftH float64 `json:"driftH"`
}

// DefaultSpecs es el mínimo y la deriva de las métricas que publica el
// poller. Los valores son deliberadamente conservadores: el primer consumidor
// de esto será una alerta y no puede nacer ruidosa.
func DefaultSpecs() map[string]MetricSpec {
	return map[string]MetricSpec{
		MetricCPU:        {Floor: 50, DriftK: 1, DriftH: 10},
		MetricRAM:        {Floor: 50, DriftK: 1, DriftH: 10},
		MetricTemp:       {Floor: 40, DriftK: 1, DriftH: 10},
		MetricWANLatency: {Floor: 50, DriftK: 1, DriftH: 10},
		MetricWANRxBps:   {Floor: 5e6, DriftK: 1, DriftH: 10},
		MetricWANTxBps:   {Floor: 5e6, DriftK: 1, DriftH: 10},
	}
}

// Bucket es una franja: media y varianza de ln(1+x) y la media en unidades
// crudas, que es lo que se enseña.
type Bucket struct {
	N       int     `json:"n"`
	MeanLog float64 `json:"meanLog"`
	Var     float64 `json:"var"`
	Typical float64 `json:"typical,omitempty"`
}

// MetricBaseline son las 168 franjas de una métrica.
type MetricBaseline struct {
	Buckets [buckets]Bucket `json:"buckets"`
}

// DriftState es el estado del CUSUM de una métrica. FiredMS se queda fijado
// mientras la suma no vuelva a cero, para que el consumidor pueda deduplicar.
type DriftState struct {
	S       float64 `json:"s"`
	SinceMS int64   `json:"sinceMs,omitempty"`
	LastMS  int64   `json:"lastMs,omitempty"`
	FiredMS int64   `json:"firedMs,omitempty"`
}

// Verdict es el resultado de comparar un valor con su baseline. No modifica
// nada.
type Verdict struct {
	Z          float64 `json:"z"`
	Typical    float64 `json:"typical"`
	Samples    int     `json:"samples"`
	Reported   bool    `json:"reported"`
	Floor      float64 `json:"floor"`
	Drift      bool    `json:"drift"`
	DriftScore float64 `json:"driftScore"`
	DriftSince int64   `json:"driftSinceMs,omitempty"`
}

// Report es lo que sirve GET /api/baselines.
type Report struct {
	Buckets map[string]map[string]map[string]Bucket `json:"buckets"`
	Drift   map[string]map[string]DriftState        `json:"drift"`
	Specs   map[string]MetricSpec                   `json:"specs"`
}

// Store guarda el estado en memoria y lo persiste en el kv del servidor.
type Store struct {
	mu       sync.RWMutex
	data     map[string]map[string]*MetricBaseline
	drift    map[string]map[string]*DriftState
	specs    map[string]MetricSpec
	db       *db.DB
	lastSave int64
}

// NewStore carga el estado persistido. Sin db (tests, demo) solo vive en
// memoria.
func NewStore(d *db.DB) *Store {
	s := &Store{
		data:  map[string]map[string]*MetricBaseline{},
		drift: map[string]map[string]*DriftState{},
		specs: DefaultSpecs(),
		db:    d,
	}
	s.load()
	return s
}

type persisted struct {
	Buckets map[string]map[string]*MetricBaseline `json:"buckets"`
	Drift   map[string]map[string]*DriftState     `json:"drift,omitempty"`
}

func (s *Store) load() {
	if s.db == nil {
		return
	}
	var raw string
	if err := s.db.QueryRow("SELECT value FROM kv WHERE key = ?", baselinesKey).Scan(&raw); err != nil {
		return
	}
	var loaded persisted
	if json.Unmarshal([]byte(raw), &loaded) != nil {
		return
	}
	if loaded.Buckets != nil {
		s.data = loaded.Buckets
	}
	if loaded.Drift != nil {
		s.drift = loaded.Drift
	}
}

// saveLocked persiste el estado. El llamador mantiene el lock.
func (s *Store) saveLocked() {
	if s.db == nil {
		return
	}
	raw, err := json.Marshal(persisted{Buckets: s.data, Drift: s.drift})
	if err != nil {
		return
	}
	_, _ = s.db.Exec(
		"INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value",
		baselinesKey, string(raw))
}

// save persiste ahora. Lo usan los tests y Flush.
func (s *Store) save() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saveLocked()
	s.lastSave = time.Now().UnixMilli()
}

// Flush fuerza un guardado. main lo llama al apagar.
func (s *Store) Flush() { s.save() }

// maybeSaveLocked guarda como mucho una vez por hora. El kv reescribe todo el
// mapa, así que un guardado por observación sería un derroche de WAL.
func (s *Store) maybeSaveLocked(t time.Time) {
	if s.db == nil {
		return
	}
	if t.UnixMilli()-s.lastSave < saveInterval.Milliseconds() {
		return
	}
	s.saveLocked()
	s.lastSave = t.UnixMilli()
}

func slotOfWeek(t time.Time) int {
	return int(t.Weekday())*24 + t.Hour()
}

// Observe incorpora una muestra. Es la única vía que mueve el baseline y el
// CUSUM.
func (s *Store) Observe(routerID, metric string, value float64, t time.Time) {
	if routerID == "" || metric == "" || math.IsNaN(value) || math.IsInf(value, 0) {
		return
	}
	if value < 0 {
		value = 0
	}
	y := math.Log1p(value)

	s.mu.Lock()
	defer s.mu.Unlock()

	mb := s.metricLocked(routerID, metric)
	b := &mb.Buckets[slotOfWeek(t)]
	spec := s.specs[metric]

	if value < spec.Floor {
		s.resetDriftLocked(routerID, metric)
	} else if z, ok := zScore(b, y); ok && spec.DriftH > 0 {
		s.stepDriftLocked(routerID, metric, z, t, spec)
	}

	updateBucket(b, y)
	s.maybeSaveLocked(t)
}

func (s *Store) metricLocked(routerID, metric string) *MetricBaseline {
	if s.data[routerID] == nil {
		s.data[routerID] = map[string]*MetricBaseline{}
	}
	mb := s.data[routerID][metric]
	if mb == nil {
		mb = &MetricBaseline{}
		s.data[routerID][metric] = mb
	}
	return mb
}

func (s *Store) driftLocked(routerID, metric string) *DriftState {
	if s.drift[routerID] == nil {
		s.drift[routerID] = map[string]*DriftState{}
	}
	ds := s.drift[routerID][metric]
	if ds == nil {
		ds = &DriftState{}
		s.drift[routerID][metric] = ds
	}
	return ds
}

func (s *Store) resetDriftLocked(routerID, metric string) {
	ds := s.driftLocked(routerID, metric)
	ds.S = 0
	ds.SinceMS = 0
	ds.FiredMS = 0
}

// stepDriftLocked acumula z - k, con el mínimo en cero, y sella la primera
// vez que la suma llega al umbral. Se evalúa como mucho cada cusumInterval.
func (s *Store) stepDriftLocked(routerID, metric string, z float64, t time.Time, spec MetricSpec) {
	ds := s.driftLocked(routerID, metric)
	now := t.UnixMilli()
	if ds.LastMS != 0 && now-ds.LastMS < cusumInterval.Milliseconds() {
		return
	}
	ds.LastMS = now
	ds.S = cusumStep(ds.S, z, spec.DriftK)
	if ds.S == 0 {
		ds.SinceMS = 0
		ds.FiredMS = 0
		return
	}
	if ds.SinceMS == 0 {
		ds.SinceMS = now
	}
	if ds.S >= spec.DriftH && ds.FiredMS == 0 {
		ds.FiredMS = now
	}
}

// cusumStep es el CUSUM de una cola: S = max(0, S + z - k).
func cusumStep(prev, z, k float64) float64 {
	next := prev + z - k
	if next < 0 {
		return 0
	}
	return next
}

func zScore(b *Bucket, y float64) (float64, bool) {
	if b.N < minSamples || b.Var <= 1e-12 {
		return 0, false
	}
	return (y - b.MeanLog) / math.Sqrt(b.Var), true
}

// updateBucket aplica Welford mientras aprende y EWMA después. La varianza
// es poblacional (M2 / n).
func updateBucket(b *Bucket, y float64) {
	if b.N == 0 {
		b.MeanLog = y
		b.Var = 0
		b.N = 1
		return
	}
	n := float64(b.N)
	if b.N < warmup {
		m2 := b.Var * n
		n++
		delta := y - b.MeanLog
		b.MeanLog += delta / n
		m2 += delta * (y - b.MeanLog)
		b.Var = m2 / n
		b.N = int(n)
		return
	}
	delta := y - b.MeanLog
	b.MeanLog += alpha * delta
	b.Var = (1 - alpha) * (b.Var + alpha*delta*delta)
	b.N++
}

// Check compara un valor con el baseline sin modificarlo.
func (s *Store) Check(routerID, metric string, value float64, t time.Time) Verdict {
	v := Verdict{Floor: s.specs[metric].Floor}
	if value < 0 {
		value = 0
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	mb := s.data[routerID]
	if mb == nil {
		return v
	}
	baseline := mb[metric]
	if baseline == nil {
		return v
	}
	bucket := baseline.Buckets[slotOfWeek(t)]
	v.Samples = bucket.N
	v.Typical = math.Expm1(bucket.MeanLog)

	z, ok := zScore(&bucket, math.Log1p(value))
	if !ok {
		return v
	}
	v.Z = z
	v.Reported = z >= zThreshold && value >= v.Floor

	if ds := s.drift[routerID][metric]; ds != nil {
		v.DriftScore = ds.S
		v.DriftSince = ds.SinceMS
		v.Drift = ds.FiredMS != 0
	}
	return v
}

// Report devuelve buckets, deriva y especificaciones para GET /api/baselines.
func (s *Store) Report() Report {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := Report{
		Buckets: map[string]map[string]map[string]Bucket{},
		Drift:   map[string]map[string]DriftState{},
		Specs:   map[string]MetricSpec{},
	}
	for metric, spec := range s.specs {
		out.Specs[metric] = spec
	}
	for rid, metrics := range s.data {
		out.Buckets[rid] = map[string]map[string]Bucket{}
		for metric, mb := range metrics {
			bucketsOut := map[string]Bucket{}
			for i := range mb.Buckets {
				b := mb.Buckets[i]
				if b.N == 0 {
					continue
				}
				b.Typical = math.Expm1(b.MeanLog)
				bucketsOut[strconv.Itoa(i)] = b
			}
			if len(bucketsOut) > 0 {
				out.Buckets[rid][metric] = bucketsOut
			}
		}
	}
	for rid, metrics := range s.drift {
		for metric, ds := range metrics {
			if ds.S == 0 && ds.LastMS == 0 {
				continue
			}
			if out.Drift[rid] == nil {
				out.Drift[rid] = map[string]DriftState{}
			}
			out.Drift[rid][metric] = *ds
		}
	}
	return out
}

// Snapshot mantiene la forma anterior (solo buckets) para tests y para
// cualquier consumidor que no necesite la deriva.
func (s *Store) Snapshot() map[string]map[string]map[string]Bucket {
	return s.Report().Buckets
}
