package clientbw

import (
	"testing"
	"time"
)

// #2528: el día y el bucket del borde de la ventana no se sustituyen por una
// versión parcial.
func TestRollupEdgesStayWhole(t *testing.T) {
	s := openTestStore(t)
	const mac = "AA:BB:CC:DD:EE:FF"
	edge := time.Now().UTC().Truncate(24 * time.Hour).Add(-dailyRollupWindow)
	for i := 0; i < 288; i++ {
		if _, err := s.db.Exec(`INSERT INTO client_bw_5m (mac,router_id,bucket_ts,n,rx_bytes,tx_bytes)
			VALUES (?,'rt1',?,1,10,20)`, mac, edge.UnixMilli()+int64(i)*BucketMS); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Rollup5mToDaily(dailyRollupWindow); err != nil {
		t.Fatal(err)
	}
	var rx int64
	if err := s.db.QueryRow("SELECT rx_bytes FROM client_bw_daily WHERE date=?", edge.Format("2006-01-02")).Scan(&rx); err != nil {
		t.Fatal(err)
	}
	if rx != 2880 {
		t.Fatalf("día del borde recortado: rx=%d", rx)
	}

	bucket := (time.Now().UnixMilli() - RawRetentionMS) / BucketMS * BucketMS
	if _, err := s.db.Exec(`INSERT INTO client_bw_5m (mac,router_id,bucket_ts,n,rx_bytes,tx_bytes)
		VALUES (?,'rt1',?,60,6000,6000)`, mac, bucket); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO client_bw_raw (mac,router_id,ts,rx_bytes,tx_bytes)
		VALUES (?,'rt1',?,1,1)`, mac, bucket+BucketMS-1); err != nil {
		t.Fatal(err)
	}
	if err := s.RollupRawTo5m(rollupRawWindow); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow("SELECT rx_bytes FROM client_bw_5m WHERE bucket_ts=?", bucket).Scan(&rx); err != nil {
		t.Fatal(err)
	}
	if rx != 6000 {
		t.Fatalf("bucket del borde sustituido por uno parcial: rx=%d", rx)
	}
}
