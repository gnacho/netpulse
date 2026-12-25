package httpapi_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// The whole loop of #335: the answer to a push tells the main router what to
// ping, the rounds it brings back become an outage, and nobody else is asked.
func TestInternetHealthLoop(t *testing.T) {
	ts := makeAgentTestServer(t)
	tokens := map[string]string{}
	for i, slug := range []string{"patio", "attic"} {
		_, tokens[slug], _ = createAgentToken(t, ts, slug)
		if _, err := ts.db.Exec(`INSERT INTO routers (id, name, host, type, is_gateway, created_at) VALUES (?, ?, ?, 'openwrt', ?, 1)
			ON CONFLICT(id) DO UPDATE SET is_gateway = excluded.is_gateway`,
			slug, slug, fmt.Sprintf("10.9.0.%d", i+1), 1-i); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Unix()
	seq := now - 100
	push := func(slug, internet string) map[string]any {
		t.Helper()
		seq++
		res := ingest(t, ts, tokens[slug], "10.9.0.1", fmt.Sprintf(
			`{"router":%q,"ts":%d,"version":"test","data":{"internet":[%s]}}`, slug, seq, internet))
		defer res.Body.Close()
		return readJSON(t, res)
	}
	call := func(method, path, body string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Cookie", "session="+ts.cookie)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		return res.StatusCode, readJSON(t, res)
	}
	round := func(ago int64, loss int) string {
		return fmt.Sprintf(`{"ts":%d,"results":[{"target":"1.1.1.1","lossPct":%d}]}`, now-ago, loss)
	}

	plan, _ := push("patio", strings.Join([]string{round(240, 0), round(180, 100), round(120, 100), round(60, 0)}, ","))["internet"].(map[string]any)
	if targets, _ := plan["targets"].([]any); len(targets) != 2 || plan["intervalS"] != 60.0 {
		t.Fatalf("plan for the main router: %v", plan)
	}
	if got := push("attic", round(1, 100)); got["internet"] != nil {
		t.Fatalf("a secondary unit was asked to probe: %v", got)
	}

	status, body := call("GET", "/api/internet-health?hours=24", "")
	rep, _ := body["report"].(map[string]any)
	if outages, _ := rep["outages"].([]any); status != 200 || len(outages) != 1 || rep["downtimeS"] != 120.0 || body["hasAgent"] != true {
		t.Fatalf("report %d %v", status, body)
	}

	for _, bad := range []string{`{"enabled":true,"targets":["example.com"]}`, `{"enabled":true,"targets":[]}`,
		`{"enabled":true,"targets":["1.1.1.1","1.1.1.2","1.1.1.3","1.1.1.4","1.1.1.5"]}`} {
		if status, _ = call("PUT", "/api/settings/internet-health", bad); status != 400 {
			t.Errorf("%s: %d", bad, status)
		}
	}
	if status, _ = call("PUT", "/api/settings/internet-health", `{"enabled":true,"targets":["149.112.112.112"]}`); status != 200 {
		t.Fatalf("save: %d", status)
	}
	if got := fmt.Sprint(push("patio", "")["internet"]); !strings.Contains(got, "149.112.112.112") {
		t.Errorf("new target not sent: %s", got)
	}
	call("PUT", "/api/settings/internet-health", `{"enabled":false,"targets":["149.112.112.112"]}`)
	if got := push("patio", ""); got["internet"] != nil {
		t.Errorf("switched off and still asking: %v", got)
	}
	if status, _ = call("GET", "/api/internet-health?hours=9999", ""); status != 400 {
		t.Errorf("hours: %d", status)
	}
}
