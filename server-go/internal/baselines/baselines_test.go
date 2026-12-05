package baselines

import (
	"math"
	"testing"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/db"
)

var base = time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC) // lunes 10:00

func meanVar(values []float64) (float64, float64) {
	var sum float64
	for _, v := range values {
		sum += v
	}
	mean := sum / float64(len(values))
	var m2 float64
	for _, v := range values {
		d := v - mean
		m2 += d * d
	}
	return mean, m2 / float64(len(values))
}

func TestWelfordPhaseMatchesArithmeticValues(t *testing.T) {
	s := NewStore(nil)
	raw := []float64{2, 4, 4, 4, 5, 5, 7, 9}
	logs := make([]float64, len(raw))
	for i, v := range raw {
		logs[i] = math.Log1p(v)
		s.Observe("gw", "custom", v, base)
	}

	wantMean, wantVar := meanVar(logs)
	b := s.Snapshot()["gw"]["custom"]["34"]
	if b.N != len(raw) {
		t.Fatalf("n = %d, want %d", b.N, len(raw))
	}
	if math.Abs(b.MeanLog-wantMean) > 1e-12 {
		t.Fatalf("meanLog = %f, want %f", b.MeanLog, wantMean)
	}
	if math.Abs(b.Var-wantVar) > 1e-12 {
		t.Fatalf("var = %f, want %f", b.Var, wantVar)
	}
	if math.Abs(b.Typical-math.Expm1(wantMean)) > 1e-9 {
		t.Fatalf("typical = %f, want %f", b.Typical, math.Expm1(wantMean))
	}
}

func TestEWMATakesOverAfterWarmup(t *testing.T) {
	s := NewStore(nil)
	for i := 0; i < warmup; i++ {
		s.Observe("gw", "custom", 10, base)
	}
	s.Observe("gw", "custom", 1000, base)

	b := s.Snapshot()["gw"]["custom"]["34"]
	wantMean := math.Log1p(10) + alpha*(math.Log1p(1000)-math.Log1p(10))
	if math.Abs(b.MeanLog-wantMean) > 1e-12 {
		t.Fatalf("meanLog = %f, want %f", b.MeanLog, wantMean)
	}
	if b.N != warmup+1 {
		t.Fatalf("n = %d, want %d", b.N, warmup+1)
	}
}

func TestLogScaleIsFactorFree(t *testing.T) {
	small := NewStore(nil)
	big := NewStore(nil)
	// Dos redes con el mismo patrón relativo: 1e6 +/- 10% y 1e7 +/- 10%. Con
	// valores grandes el +1 de log1p ya no distorsiona la comparación.
	for i := 0; i < 20; i++ {
		small.Observe("gw", "custom", 9e5+2e5*float64(i%2), base)
		big.Observe("gw", "custom", 9e6+2e6*float64(i%2), base)
	}
	zSmall := small.Check("gw", "custom", 1e7, base).Z
	zBig := big.Check("gw", "custom", 1e8, base).Z
	if math.Abs(zSmall-zBig) > 1e-3 {
		t.Fatalf("10x jump should weigh the same at any scale: %f vs %f", zSmall, zBig)
	}
}

func TestFloorSuppressesHighZSmallValue(t *testing.T) {
	s := NewStore(nil)
	for i := 0; i < 20; i++ {
		s.Observe("gw", MetricCPU, 0.9+0.2*float64(i%2), base)
	}
	small := s.Check("gw", MetricCPU, 10, base)
	if small.Z < zThreshold {
		t.Fatalf("10x jump should be a high z, got %f", small.Z)
	}
	if small.Reported {
		t.Fatal("10% CPU is below the 50% floor and must not be reported")
	}
	big := s.Check("gw", MetricCPU, 100, base)
	if !big.Reported {
		t.Fatalf("100%% CPU should be reported, z=%f floor=%f", big.Z, big.Floor)
	}
}

func TestMinimumSamples(t *testing.T) {
	s := NewStore(nil)
	for i := 0; i < 5; i++ {
		s.Observe("gw", MetricCPU, 50, base)
	}
	v := s.Check("gw", MetricCPU, 200, base)
	if v.Reported || v.Z != 0 {
		t.Fatalf("under minSamples there is no verdict: %+v", v)
	}
	if v.Samples != 5 {
		t.Fatalf("samples = %d, want 5", v.Samples)
	}
}

func TestUnknownRouter(t *testing.T) {
	v := NewStore(nil).Check("unknown", MetricCPU, 100, base)
	if v.Reported || v.Z != 0 || v.Samples != 0 {
		t.Fatalf("unknown router: %+v", v)
	}
}

func TestCUSUMStep(t *testing.T) {
	if got := cusumStep(0, 0.9, 1); got != 0 {
		t.Fatalf("noise below k must not accumulate: %f", got)
	}
	if got := cusumStep(0, 2, 1); got != 1 {
		t.Fatalf("a 2 sigma sample adds 1: %f", got)
	}
	if got := cusumStep(9, 2, 1); got != 10 {
		t.Fatalf("the sum accumulates: %f", got)
	}
	if got := cusumStep(3, -5, 1); got != 0 {
		t.Fatalf("a negative sample resets to zero: %f", got)
	}
}

func TestDriftFiresOnSustainedJump(t *testing.T) {
	s := NewStore(nil)
	for i := 0; i < 30; i++ {
		s.Observe("gw", MetricCPU, 50+2*float64(i%3), base)
	}
	// Un salto sostenido, una muestra cada 5 min (el CUSUM no se evalúa más
	// a menudo). Se queda dentro de la misma franja horaria.
	for i := 1; i <= 3; i++ {
		s.Observe("gw", MetricCPU, 200, base.Add(time.Duration(i)*5*time.Minute))
	}
	v := s.Check("gw", MetricCPU, 200, base.Add(15*time.Minute))
	if !v.Drift {
		t.Fatalf("sustained jump should fire the CUSUM: %+v", v)
	}
	if v.DriftSince == 0 || v.DriftScore < 10 {
		t.Fatalf("drift state incomplete: %+v", v)
	}
}

func TestDriftResetsBelowFloor(t *testing.T) {
	s := NewStore(nil)
	for i := 0; i < 30; i++ {
		s.Observe("gw", MetricCPU, 50+2*float64(i%3), base)
	}
	for i := 1; i <= 3; i++ {
		s.Observe("gw", MetricCPU, 200, base.Add(time.Duration(i)*5*time.Minute))
	}
	s.Observe("gw", MetricCPU, 10, base.Add(20*time.Minute))
	v := s.Check("gw", MetricCPU, 10, base.Add(20*time.Minute))
	if v.Drift || v.DriftScore != 0 {
		t.Fatalf("dropping below the floor ends the drift: %+v", v)
	}
}

func TestCUSUMNotEvaluatedTwiceInFiveMinutes(t *testing.T) {
	s := NewStore(nil)
	for i := 0; i < 30; i++ {
		s.Observe("gw", MetricCPU, 50+2*float64(i%3), base)
	}
	s.Observe("gw", MetricCPU, 200, base.Add(time.Minute))
	first := s.Check("gw", MetricCPU, 200, base.Add(time.Minute)).DriftScore
	s.Observe("gw", MetricCPU, 200, base.Add(2*time.Minute))
	second := s.Check("gw", MetricCPU, 200, base.Add(2*time.Minute)).DriftScore
	if first != second {
		t.Fatalf("two samples in the same 5 min window must count once: %f vs %f", first, second)
	}
}

func TestPersistence(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	defer d.Close()

	s := NewStore(d)
	for i := 0; i < 20; i++ {
		s.Observe("gw", MetricCPU, 50, base)
	}
	s.Flush()

	s2 := NewStore(d)
	snap := s2.Snapshot()
	if snap["gw"] == nil || snap["gw"]["cpu"] == nil {
		t.Fatal("persisted data not loaded")
	}
	bucket := snap["gw"]["cpu"]["34"]
	if bucket.N != 20 {
		t.Fatalf("n = %d, want 20", bucket.N)
	}
	if math.Abs(bucket.Typical-50) > 1e-9 {
		t.Fatalf("typical = %f, want 50", bucket.Typical)
	}
}

func TestSaveIsThrottled(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	defer d.Close()

	s := NewStore(d)
	s.Observe("gw", MetricCPU, 50, base)

	reloaded := NewStore(d).Snapshot()
	if reloaded["gw"]["cpu"]["34"].N != 1 {
		t.Fatalf("first observation should persist: %+v", reloaded)
	}

	s.Observe("gw", MetricCPU, 50, base.Add(30*time.Minute))
	reloaded = NewStore(d).Snapshot()
	if reloaded["gw"]["cpu"]["34"].N != 1 {
		t.Fatalf("within the hour there is no second save: %+v", reloaded)
	}

	s.Observe("gw", MetricCPU, 50, base.Add(61*time.Minute))
	reloaded = NewStore(d).Snapshot()
	if reloaded["gw"]["cpu"]["34"].N != 2 {
		t.Fatalf("after an hour the state is saved: %+v", reloaded)
	}
}

func TestReportIncludesSpecsAndDrift(t *testing.T) {
	s := NewStore(nil)
	for i := 0; i < 30; i++ {
		s.Observe("gw", MetricCPU, 50+2*float64(i%3), base)
	}
	s.Observe("gw", MetricCPU, 200, base.Add(5*time.Minute))

	r := s.Report()
	if r.Specs[MetricCPU].Floor != 50 {
		t.Fatalf("specs missing: %+v", r.Specs)
	}
	if r.Buckets["gw"]["cpu"] == nil {
		t.Fatal("buckets missing")
	}
	if r.Drift["gw"]["cpu"].FiredMS == 0 {
		t.Fatalf("drift should be sealed in the report: %+v", r.Drift)
	}
}
