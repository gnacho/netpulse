package httpapi_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
)

func TestModemSeriesEndpoint(t *testing.T) {
	srv := makeTestServer(t)
	defer srv.Close()
	_, cookie, _ := loginCookie(t, srv.URL, "admin", "test123456")
	rsrp := -89.0
	m := probe.Modem{Name: "wwmodem_auto", Serving: &probe.ServingCells{Nr: &probe.CellSignal{RsrpDbm: &rsrp}}}
	if err := srv.db.ModemSeries.Record("cpe", time.Now().Add(-time.Minute), m); err != nil {
		t.Fatal(err)
	}
	get := func(path, cookie string) *http.Response {
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		if cookie != "" {
			req.Header.Set("Cookie", "session="+cookie)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	const path = "/api/routers/cpe/modems/wwmodem_auto/series"
	res := get(path, cookie)
	defer res.Body.Close()
	points, _ := readJSON(t, res)["points"].([]any)
	if res.StatusCode != 200 || len(points) != 1 {
		t.Fatalf("status %d, points %v", res.StatusCode, points)
	}
	nr, _ := points[0].(map[string]any)["nr"].(map[string]any)
	if nr["rsrpDbm"] != -89.0 {
		t.Errorf("nr = %v", nr)
	}
	anon := get(path, "")
	defer anon.Body.Close()
	if anon.StatusCode != http.StatusUnauthorized {
		t.Errorf("without a session: %d, want 401", anon.StatusCode)
	}
}
