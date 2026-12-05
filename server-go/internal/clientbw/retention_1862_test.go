package clientbw

import (
	"testing"
	"time"
)

// #2297: los buckets de 5m se guardan 40 días, no 90. Ninguna vista pide 5m
// por encima de 30 días y el rollup diario lee 35. Este test fija la
// frontera: un bucket de hace 45 días se poda, uno de hace 35 sobrevive.
func TestPurgeKeepsFortyDaysOfBuckets(t *testing.T) {
	s := openTestStore(t)
	now := time.Now()

	oldBucket := now.Add(-45 * 24 * time.Hour).UnixMilli()
	recentBucket := now.Add(-35 * 24 * time.Hour).UnixMilli()
	for _, ts := range []int64{oldBucket, recentBucket} {
		_, err := s.db.Exec(`INSERT INTO client_bw_5m
			(mac, router_id, bucket_ts, n, rx_bytes, tx_bytes)
			VALUES ('aa:bb:cc:dd:ee:ff', 'rt1', ?, 1, 10, 20)`, ts)
		if err != nil {
			t.Fatal(err)
		}
	}

	oldRaw := now.Add(-8 * 24 * time.Hour).UnixMilli()
	recentRaw := now.Add(-6 * 24 * time.Hour).UnixMilli()
	for _, ts := range []int64{oldRaw, recentRaw} {
		_, err := s.db.Exec(`INSERT INTO client_bw_raw
			(mac, router_id, ts, rx_bytes, tx_bytes)
			VALUES ('aa:bb:cc:dd:ee:ff', 'rt1', ?, 10, 20)`, ts)
		if err != nil {
			t.Fatal(err)
		}
	}

	if err := s.Purge(); err != nil {
		t.Fatal(err)
	}

	var buckets int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM client_bw_5m WHERE bucket_ts = ?", oldBucket).Scan(&buckets); err != nil {
		t.Fatal(err)
	}
	if buckets != 0 {
		t.Error("un bucket de 45 días debería podarse")
	}
	if err := s.db.QueryRow("SELECT COUNT(*) FROM client_bw_5m WHERE bucket_ts = ?", recentBucket).Scan(&buckets); err != nil {
		t.Fatal(err)
	}
	if buckets != 1 {
		t.Error("un bucket de 35 días debería sobrevivir")
	}

	var raws int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM client_bw_raw WHERE ts = ?", oldRaw).Scan(&raws); err != nil {
		t.Fatal(err)
	}
	if raws != 0 {
		t.Error("una muestra raw de 8 días debería podarse")
	}
	if err := s.db.QueryRow("SELECT COUNT(*) FROM client_bw_raw WHERE ts = ?", recentRaw).Scan(&raws); err != nil {
		t.Fatal(err)
	}
	if raws != 1 {
		t.Error("una muestra raw de 6 días debería sobrevivir")
	}
}

// La retención de 5m tiene que superar la ventana del rollup diario. Si baja,
// una caída larga purgaría buckets antes de agregarlos y abriría un hueco
// permanente en la serie diaria (mismo fallo que #812 con el raw).
func TestBucketRetentionOutlivesDailyRollup(t *testing.T) {
	if BucketRetentionMS <= dailyRollupWindow.Milliseconds() {
		t.Fatalf("BucketRetentionMS (%d ms) debe superar el rollup diario (%d ms)",
			BucketRetentionMS, dailyRollupWindow.Milliseconds())
	}
}
