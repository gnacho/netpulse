package portseries

import (
	"testing"
	"time"
)

// #2528: el día y el bucket del borde de la ventana no se sustituyen por una
// versión parcial.
func TestRollupEdgesStayWhole(t *testing.T) {
	s := openTestDB(t)
	edge := time.Now().UTC().Truncate(24 * time.Hour).Add(-dailyRollupWindow)
	for i := 0; i < 288; i++ {
		if _, err := s.db.Exec(`INSERT INTO port_series_5m (router_id,port_id,bucket_ts,n)
			VALUES ('rt1','lan1',?,1)`, edge.UnixMilli()+int64(i)*BucketMS); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Rollup5mToDaily(dailyRollupWindow); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow("SELECT n FROM port_series_daily WHERE date=?", edge.Format("2006-01-02")).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 288 {
		t.Fatalf("día del borde recortado: n=%d", n)
	}

	bucket := (time.Now().UnixMilli() - RawRetentionMS) / BucketMS * BucketMS
	if _, err := s.db.Exec(`INSERT INTO port_series_5m (router_id,port_id,bucket_ts,n)
		VALUES ('rt1','lan1',?,60)`, bucket); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO port_series_raw (router_id,port_id,ts)
		VALUES ('rt1','lan1',?)`, bucket+BucketMS-1); err != nil {
		t.Fatal(err)
	}
	if err := s.RollupRawTo5m(rollupRawWindow); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow("SELECT n FROM port_series_5m WHERE bucket_ts=?", bucket).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 60 {
		t.Fatalf("bucket del borde sustituido por uno parcial: n=%d", n)
	}
}
