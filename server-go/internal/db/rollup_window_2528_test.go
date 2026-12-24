package db

import (
	"testing"
	"time"
)

func utcDay(daysAgo int) time.Time {
	return time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -daysAgo)
}

func fillDay(t *testing.T, d *DB, router string, day time.Time, buckets int) {
	t.Helper()
	for i := 0; i < buckets; i++ {
		ts := day.UnixMilli() + int64(i)*BucketMS
		if _, err := d.Exec(`INSERT INTO metrics_buckets (router_id,bucket_ts,n,min_ts,rx_avg,tx_avg)
			VALUES (?,?,10,?,1000,1000)`, router, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
}

func dailyRow(t *testing.T, d *DB, router string, day time.Time) (upCount int, rx float64) {
	t.Helper()
	if err := d.QueryRow("SELECT up_count, rx_total FROM metrics_daily WHERE router_id=? AND date=?",
		router, day.Format("2006-01-02")).Scan(&upCount, &rx); err != nil {
		t.Fatalf("daily %s %s: %v", router, day.Format("2006-01-02"), err)
	}
	return
}

// #2528: la ventana del rollup empezaba a mitad del día 35 y el REPLACE dejaba
// ese día solo con las horas que caían dentro.
func TestDailyRollupKeepsEdgeDayWhole(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	edge := utcDay(35)
	fillDay(t, d, "g", edge, 288)
	if err := d.rollupBucketsToDaily(35 * 24 * time.Hour); err != nil {
		t.Fatal(err)
	}
	if n, rx := dailyRow(t, d, "g", edge); n != 288 || rx != 288*10*1000 {
		t.Fatalf("día del borde recortado: up_count=%d rx_total=%.0f", n, rx)
	}
}

// El mismo borde un nivel antes: el raw más viejo ya se está purgando, así que
// el bucket a medias del límite no puede sustituir al completo.
func TestRawRollupDoesNotShrinkEdgeBucket(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	window := time.Duration(RetentionMS) * time.Millisecond
	bucket := (NowMS() - window.Milliseconds()) / BucketMS * BucketMS
	if _, err := d.Exec(`INSERT INTO metrics_buckets (router_id,bucket_ts,n,min_ts,rx_avg,tx_avg)
		VALUES ('g',?,60,?,1000,1000)`, bucket, bucket); err != nil {
		t.Fatal(err)
	}
	// Último instante del bucket: dentro de la ventana salvo que now caiga
	// justo en el límite, y en ese caso el bucket ya no está a medias.
	if _, err := d.Exec("INSERT INTO metrics (router_id,ts,rx_bps,tx_bps) VALUES ('g',?,1,1)", bucket+BucketMS-1); err != nil {
		t.Fatal(err)
	}
	if err := d.rollupSamplesToBuckets(window); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := d.QueryRow("SELECT n FROM metrics_buckets WHERE router_id='g' AND bucket_ts=?", bucket).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 60 {
		t.Fatalf("bucket del borde sustituido por uno parcial: n=%d", n)
	}
}

// Los días ya recortados se rehacen una vez desde los buckets (1 año), sin
// empeorar los que tienen menos buckets que su fila ni resucitar filas.
func TestNightlyRepairsTruncatedDaysOnce(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	damaged, purged, gone := utcDay(100), utcDay(200), utcDay(150)
	fillDay(t, d, "g", damaged, 288)
	fillDay(t, d, "g", purged, 50)
	fillDay(t, d, "borrado", gone, 288)
	set := func(day time.Time, up int) {
		if _, err := d.Exec(`INSERT OR REPLACE INTO metrics_daily (router_id,date,n,rx_total,tx_total,up_count)
			VALUES ('g',?,?,?,?,?)`, day.Format("2006-01-02"), up*10, up*10000, up*10000, up); err != nil {
			t.Fatal(err)
		}
	}
	set(damaged, 158)
	set(purged, 288)

	d.NightlyJob()
	if n, rx := dailyRow(t, d, "g", damaged); n != 288 || rx != 288*10*1000 {
		t.Fatalf("día dañado sin reparar: up_count=%d rx_total=%.0f", n, rx)
	}
	if n, _ := dailyRow(t, d, "g", purged); n != 288 {
		t.Fatalf("la reparación empeoró un día con buckets purgados: up_count=%d", n)
	}
	var c int
	if err := d.QueryRow("SELECT COUNT(*) FROM metrics_daily WHERE router_id='borrado'").Scan(&c); err != nil || c != 0 {
		t.Fatalf("la reparación creó filas nuevas: %d (%v)", c, err)
	}

	set(damaged, 158)
	d.NightlyJob()
	if n, _ := dailyRow(t, d, "g", damaged); n != 158 {
		t.Fatalf("la reparación debe correr una sola vez, up_count=%d", n)
	}
}
