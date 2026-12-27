package httpapi_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// The loop of #2576: off until asked for, then the plan carries the resolvers
// and what comes back shows up without ever becoming an outage.
func TestInternetDNSLoop(t *testing.T) {
	ts := makeAgentTestServer(t)
	_, token, _ := createAgentToken(t, ts, "patio")
	if _, err := ts.db.Exec(`INSERT INTO routers (id, name, host, type, is_gateway, created_at) VALUES ('patio', 'patio', '10.9.0.1', 'openwrt', 1, 1)
		ON CONFLICT(id) DO UPDATE SET is_gateway = 1`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	seq := now - 100
	push := func(internet string) map[string]any {
		t.Helper()
		seq++
		res := ingest(t, ts, token, "10.9.0.1", fmt.Sprintf(
			`{"router":"patio","ts":%d,"version":"test","data":{"internet":[%s]}}`, seq, internet))
		defer res.Body.Close()
		plan, _ := readJSON(t, res)["internet"].(map[string]any)
		return plan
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
	put := func(body string) (int, map[string]any) {
		t.Helper()
		return call("PUT", "/api/settings/internet-health", body)
	}
	report := func() map[string]any {
		t.Helper()
		_, body := call("GET", "/api/internet-health", "")
		rep, _ := body["report"].(map[string]any)
		return rep
	}
	round := func(ago int64) string {
		return fmt.Sprintf(`{"ts":%d,"results":[{"target":"1.1.1.1","lossPct":0}],"dns":[{"resolver":"192.168.1.1","status":"timeout"}]}`, now-ago)
	}

	if plan := push(""); plan == nil || plan["dns"] != nil {
		t.Fatalf("off by default: %v", plan)
	}
	const ping = `"enabled":true,"targets":["1.1.1.1"]`
	for body, code := range map[string]string{
		`{` + ping + `,"dnsEnabled":true}`:                                                "invalid_resolver_count",
		`{` + ping + `,"dnsEnabled":true,"resolvers":[]}`:                                 "invalid_resolver_count",
		`{` + ping + `,"dnsEnabled":true,"resolvers":["10.0.0.1","10.0.0.2","10.0.0.3"]}`: "invalid_resolver_count",
		`{` + ping + `,"dnsEnabled":true,"resolvers":["dns.example"]}`:                    "invalid_resolver",
		`{` + ping + `,"dnsEnabled":true,"resolvers":["1.1.1.1:53"]}`:                     "invalid_resolver",
	} {
		if status, got := put(body); status != 400 || got["error"] != code {
			t.Errorf("%s: %d %v", body, status, got)
		}
	}
	if status, got := put(`{` + ping + `,"dnsEnabled":true,"resolvers":["192.168.1.1"," 127.0.0.1 "]}`); status != 200 || got["dnsEnabled"] != true {
		t.Fatalf("save: %d %v", status, got)
	}
	// A panel from before this setting says nothing about it.
	put(`{` + ping + `}`)
	if got := fmt.Sprint(push(round(120) + "," + round(60))["dns"]); got != "[192.168.1.1 127.0.0.1]" {
		t.Fatalf("plan %s", got)
	}
	rep := report()
	if dns, _ := rep["dns"].([]any); len(dns) != 1 || rep["dnsDown"] != true || rep["down"] != false || len(rep["outages"].([]any)) != 0 {
		t.Fatalf("report %v", rep)
	}

	put(`{` + ping + `,"dnsEnabled":false,"resolvers":["192.168.1.1"]}`)
	if plan := push(""); plan == nil || plan["dns"] != nil {
		t.Fatalf("switched off: %v", plan)
	}
	if rep = report(); rep["dns"] != nil || rep["dnsDown"] != nil {
		t.Fatalf("switched off: %v", rep)
	}
}
