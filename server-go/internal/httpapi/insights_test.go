package httpapi_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/db"
)

func insFloat(v float64) *float64 { return &v }

func insGet(t *testing.T, srv *testServer, path string) (int, map[string]any) {
	t.Helper()
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")
	req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
	req.Header.Set("Cookie", "session="+cookie)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer res.Body.Close()
	var body map[string]any
	_ = json.NewDecoder(res.Body).Decode(&body)
	return res.StatusCode, body
}

func insertBucket(t *testing.T, srv *testServer, router string, bucketTS int64, lat, cpu, ram *float64, rxAvg, txAvg float64) {
	t.Helper()
	_, err := srv.db.Exec(`INSERT INTO metrics_buckets
		(router_id, bucket_ts, n, min_ts, cpu_avg, ram_avg, lat_avg, rx_avg, tx_avg)
		VALUES (?, ?, 10, ?, ?, ?, ?, ?, ?)`,
		router, bucketTS, bucketTS, cpu, ram, lat, rxAvg, txAvg)
	if err != nil {
		t.Fatalf("insert bucket: %v", err)
	}
}

func TestOutagesReportFindsGapWithContext(t *testing.T) {
	srv := makeTestServer(t)
	base := time.Now().UTC().Add(-2 * time.Hour).Truncate(db.BucketMS).UnixMilli()
	// Hora previa con latencia baja y estable, ultimo bucket con latencia
	// >=25% por encima de la media previa, y hueco de 60 min hasta el siguiente.
	for i := 3; i >= 1; i-- {
		insertBucket(t, srv, "r1", base-int64(i)*db.BucketMS, insFloat(5), insFloat(30), insFloat(40), 0, 0)
	}
	insertBucket(t, srv, "r1", base, insFloat(12), insFloat(44), insFloat(55), 0, 0)
	insertBucket(t, srv, "r1", base+65*60*1000, insFloat(6), insFloat(31), insFloat(42), 0, 0)

	code, body := insGet(t, srv, "/api/reports/outages?days=7&gapMin=15")
	if code != http.StatusOK {
		t.Fatalf("outages: status %d (%v)", code, body)
	}
	items, _ := body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("items = %v, quiero 1 hueco", body["items"])
	}
	it := items[0].(map[string]any)
	if it["routerId"] != "r1" {
		t.Fatalf("routerId = %v", it["routerId"])
	}
	if got := int(it["durationMin"].(float64)); got != 60 {
		t.Fatalf("durationMin = %d, quiero 60", got)
	}
	if it["latencyWasRising"] != true {
		t.Fatalf("latencyWasRising = %v, quiero true", it["latencyWasRising"])
	}
	if got := it["lastLatencyMs"].(float64); got != 12 {
		t.Fatalf("lastLatencyMs = %v", got)
	}
	if got := it["lastCpu"].(float64); got != 44 {
		t.Fatalf("lastCpu = %v", got)
	}

	if code, _ := insGet(t, srv, "/api/reports/outages?gapMin=2"); code != http.StatusBadRequest {
		t.Fatalf("gapMin invalido: status %d, quiero 400", code)
	}
}

func TestBusiestReportRanksByMetric(t *testing.T) {
	srv := makeTestServer(t)
	hour := time.Now().UTC().Truncate(time.Hour).Add(-10 * time.Hour)
	h0 := hour.UnixMilli()
	h1 := hour.Add(time.Hour).UnixMilli()
	h2 := hour.Add(2 * time.Hour).UnixMilli()
	// Hora 0: trafico medio. Hora 1: mayor trafico (100 Mbps de media).
	// Hora 2: mayor CPU y latencia.
	insertBucket(t, srv, "r1", h0, insFloat(8), insFloat(20), insFloat(40), 30*1048576, 30*1048576)
	insertBucket(t, srv, "r1", h1, insFloat(9), insFloat(30), insFloat(42), 60*1048576, 40*1048576)
	insertBucket(t, srv, "r2", h1, insFloat(11), insFloat(25), insFloat(45), 40*1048576, 0)
	insertBucket(t, srv, "r1", h2, insFloat(25), insFloat(80), insFloat(60), 10*1048576, 10*1048576)

	code, body := insGet(t, srv, "/api/reports/busiest?days=7&by=traffic")
	if code != http.StatusOK {
		t.Fatalf("busiest: status %d (%v)", code, body)
	}
	items := body["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("items = %d, quiero 3", len(items))
	}
	first := items[0].(map[string]any)
	if int64(first["hourMs"].(float64)) != h1 {
		t.Fatalf("traffic top = %v, quiero h1=%d", first["hourMs"], h1)
	}
	if got := first["trafficMbps"].(float64); got < 69.9 || got > 70.1 {
		t.Fatalf("trafficMbps = %v, quiero ~70 (media de r1 y r2)", got)
	}

	_, body = insGet(t, srv, "/api/reports/busiest?days=7&by=cpu&n=1")
	items = body["items"].([]any)
	if len(items) != 1 || int64(items[0].(map[string]any)["hourMs"].(float64)) != h2 {
		t.Fatalf("cpu top = %v, quiero h2=%d", body["items"], h2)
	}
	_, body = insGet(t, srv, "/api/reports/busiest?days=7&by=latency&n=1")
	items = body["items"].([]any)
	if len(items) != 1 || int64(items[0].(map[string]any)["hourMs"].(float64)) != h2 {
		t.Fatalf("latency top = %v, quiero h2=%d", body["items"], h2)
	}
	if code, _ := insGet(t, srv, "/api/reports/busiest?by=disk"); code != http.StatusBadRequest {
		t.Fatalf("by invalido: status %d, quiero 400", code)
	}
}

func TestPresenceWeekReportAggregatesIntervals(t *testing.T) {
	srv := makeTestServer(t)
	start := time.Now().UTC().Truncate(time.Hour).Add(-3 * time.Hour)
	insertEv := func(ts int64, mac, state string) {
		t.Helper()
		if _, err := srv.db.Exec(`INSERT INTO device_events (ts_ms, mac, router_id, state) VALUES (?, ?, 'r1', ?)`, ts, mac, state); err != nil {
			t.Fatalf("insert event: %v", err)
		}
	}
	// Cliente 1: 90 min online. Cliente 2: 30 min dentro del anterior.
	insertEv(start.UnixMilli(), "AA:BB:CC:DD:EE:01", "online")
	insertEv(start.Add(90*time.Minute).UnixMilli(), "AA:BB:CC:DD:EE:01", "offline")
	insertEv(start.Add(10*time.Minute).UnixMilli(), "AA:BB:CC:DD:EE:02", "online")
	insertEv(start.Add(40*time.Minute).UnixMilli(), "AA:BB:CC:DD:EE:02", "offline")

	code, body := insGet(t, srv, "/api/reports/presence-week?days=7")
	if code != http.StatusOK {
		t.Fatalf("presence-week: status %d (%v)", code, body)
	}
	if got := int(body["clients"].(float64)); got != 2 {
		t.Fatalf("clients = %d, quiero 2", got)
	}
	cells := body["cells"].([]any)
	total := 0.0
	firstHourCellFound := false
	for _, raw := range cells {
		c := raw.(map[string]any)
		ch := c["clientHours"].(float64)
		total += ch
		if int(c["dow"].(float64)) == (int(start.Weekday())+6)%7 && int(c["hour"].(float64)) == start.Hour() {
			firstHourCellFound = true
			if ch < 1.45 || ch > 1.55 {
				t.Fatalf("celda de la primera hora = %v, quiero ~1.5 (60 min del cliente 1 + 30 min del cliente 2)", ch)
			}
		}
	}
	if !firstHourCellFound {
		t.Fatalf("no se encontro la celda de la primera hora en %v", cells)
	}
	if total < 1.9 || total > 2.1 {
		t.Fatalf("suma clientHours = %v, quiero ~2.0", total)
	}
	if code, _ := insGet(t, srv, "/api/reports/presence-week?days=0"); code != http.StatusBadRequest {
		t.Fatalf("days invalido: status %d, quiero 400", code)
	}
}

func TestInsightsDemoEndpoints(t *testing.T) {
	srv := makeDemoTestServer(t)
	for _, path := range []string{
		"/api/reports/outages?days=7",
		"/api/reports/busiest?days=7&by=traffic",
		"/api/reports/presence-week?days=7",
	} {
		if code, body := insGet(t, srv, path); code != http.StatusOK || body == nil {
			t.Fatalf("demo %s: status %d body %v", path, code, body)
		}
	}
}
