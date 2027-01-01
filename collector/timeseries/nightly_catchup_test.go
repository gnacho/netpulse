package timeseries

import (
	"context"
	"testing"
	"time"
)

func countRows(t *testing.T, ts *TimeSeries, table string) int {
	t.Helper()
	var n int
	if err := ts.db.QueryRow("SELECT COALESCE(SUM(n), 0) FROM " + table).Scan(&n); err != nil {
		t.Fatalf("%s: %v", table, err)
	}
	return n
}

func seedSamples(t *testing.T, ts *TimeSeries, from int64, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if _, err := ts.db.Exec("INSERT INTO samples (ts, metric_id, value) VALUES (?, 1, 5)", from+int64(i)); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
}

// Un equipo apagado de noche acumula días sin agregar: lo de hace cuatro días
// también pasa a buckets y daily, y lo ya agregado no cambia.
func TestNightlyJobCatchesUpSkippedDays(t *testing.T) {
	ts := newTestTS(t)
	mustRegister(t, ts, "m")
	now := time.Now().Unix()

	seedSamples(t, ts, now-4*86400, 1000)
	ts.NightlyJob()
	if b, d := countRows(t, ts, "buckets"), countRows(t, ts, "daily"); b != 1000 || d != 1000 {
		t.Fatalf("aggregated samples: buckets=%d daily=%d, want 1000 and 1000", b, d)
	}

	seedSamples(t, ts, now-3*86400, 500)
	ts.NightlyJob()
	if b, d := countRows(t, ts, "buckets"), countRows(t, ts, "daily"); b != 1500 || d != 1500 {
		t.Fatalf("second run: buckets=%d daily=%d, want 1500 and 1500", b, d)
	}
}

// El job que no corrió a su hora se ejecuta al arrancar, y solo una vez.
func TestRunNightlyJobRunsAMissedJobOnStart(t *testing.T) {
	ts := newTestTS(t)
	mustRegister(t, ts, "m")
	seedSamples(t, ts, time.Now().Unix()-4*86400, 100)
	at := time.Now().Add(-time.Hour)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ts.RunNightlyJob(ctx, at.Hour(), at.Minute())
	for i := 0; i < 100 && countRows(t, ts, "daily") == 0; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if got := countRows(t, ts, "daily"); got != 100 {
		t.Fatalf("aggregated on start: got %d want 100", got)
	}
}

func TestNightlyPending(t *testing.T) {
	ts := newTestTS(t)
	day := func(d, h, m int) time.Time { return time.Date(2026, 5, d, h, m, 0, 0, time.Local) }
	cases := []struct {
		name string
		ran  time.Time
		now  time.Time
		want bool
	}{
		{"nunca corrió", time.Time{}, day(10, 12, 0), true},
		{"corrió esta noche", day(10, 3, 30), day(10, 12, 0), false},
		{"aún no toca el de hoy", day(9, 3, 30), day(10, 1, 0), false},
		{"apagado a su hora", day(9, 3, 30), day(10, 9, 0), true},
	}
	for _, c := range cases {
		if !c.ran.IsZero() {
			if err := ts.SetMeta(nightlyMetaKey, c.ran.Format(time.RFC3339)); err != nil {
				t.Fatal(err)
			}
		}
		if got := ts.nightlyPending(c.now, 3, 30); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

// El corte de 48 h cae dentro de un bucket: ese bucket se recalcula entero, no
// con las muestras que quedan a un lado del corte.
func TestNightlyJobKeepsTheBucketAtTheCutComplete(t *testing.T) {
	ts := newTestTS(t)
	mustRegister(t, ts, "m")
	cut := time.Now().Unix() - 48*3600
	seedSamples(t, ts, cut/bucketS*bucketS-bucketS, 3*bucketS)
	for i := 0; i < 2; i++ {
		ts.NightlyJob()
		if got := countRows(t, ts, "buckets"); got != 3*bucketS {
			t.Fatalf("run %d: samples in buckets: got %d want %d", i+1, got, 3*bucketS)
		}
		// Un bucket reciente, para que el corte sea el de 48 h.
		if _, err := ts.db.Exec("INSERT OR REPLACE INTO buckets (bucket_ts, metric_id, n, min, max, avg, sum) VALUES (?, 1, 0, 0, 0, 0, 0)", time.Now().Unix()); err != nil {
			t.Fatal(err)
		}
	}
}
