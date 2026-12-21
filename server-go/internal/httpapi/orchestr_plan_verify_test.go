package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/executor"
)

// verifySSH answers the uci export command planVerify runs when a plan is
// created, so the baseline digest can be checked end to end.
type verifySSH struct {
	content map[string]string
	calls   []string
}

func (v *verifySSH) Run(host, cmd string, _ time.Duration) (string, error) {
	v.calls = append(v.calls, cmd)
	for cfg, content := range v.content {
		if strings.Contains(cmd, "/etc/config/"+cfg) {
			return content, nil
		}
	}
	return "", nil
}

func TestPlanCreationRecordsTheStateDigestAndSendsItToTheAgent(t *testing.T) {
	wireless := "package wireless\nconfig wifi-iface 'guest'\n option ssid 'Casa'\n option key 'secret'\n"
	probe := &verifySSH{content: map[string]string{"wireless": wireless}}
	ts, _ := newSSEPlanServer(t, nil, withPool(probe))
	addPlanRouter(t, ts, "flint2", "192.0.2.10", true, "")
	setAgentToken(t, ts, "flint2", "agent-token")

	_, cookie, _ := loginCookie(t, ts.URL, "admin", "test123456")
	events := connectAgentStream(t, ts.URL, "flint2")

	ops := []executor.Op{{
		Kind: "uci_set",
		Args: map[string]string{"config": "wireless", "section": "guest", "option": "ssid", "value": "Casa Nueva"},
		Desc: "set guest ssid",
	}}
	body, _ := json.Marshal(map[string]any{"routerId": "flint2", "resource": "guestwifi", "diff": ops})
	req, _ := http.NewRequest("POST", ts.URL+"/api/plans", bytes.NewReader(body))
	req.Header.Set("Cookie", "session="+cookie)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("create plan: %v", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create plan: %d %s", res.StatusCode, raw)
	}
	var plan struct {
		ID     string            `json:"id"`
		Verify map[string]string `json:"verify"`
	}
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatalf("decode plan: %v (%s)", err, raw)
	}
	want := executor.DigestConfig(wireless)
	if plan.Verify["wireless"] != want {
		t.Fatalf("plan verify = %v, want wireless=%s", plan.Verify, want)
	}

	applyReq, _ := http.NewRequest("POST", ts.URL+"/api/plans/"+plan.ID+"/apply", nil)
	applyReq.Header.Set("Cookie", "session="+cookie)
	applyRes, err := http.DefaultClient.Do(applyReq)
	if err != nil {
		t.Fatalf("apply plan: %v", err)
	}
	defer applyRes.Body.Close()
	if applyRes.StatusCode != http.StatusAccepted {
		b, _ := io.ReadAll(applyRes.Body)
		t.Fatalf("apply plan: %d %s", applyRes.StatusCode, b)
	}
	ev := waitAgentEvent(t, events, "apply")
	var payload struct {
		PlanID string            `json:"plan_id"`
		Verify map[string]string `json:"verify"`
	}
	if err := json.Unmarshal([]byte(ev.data), &payload); err != nil {
		t.Fatalf("decode SSE apply (%q): %v", ev.data, err)
	}
	if payload.PlanID != plan.ID || payload.Verify["wireless"] != want {
		t.Fatalf("SSE apply payload = %+v, want verify wireless=%s", payload, want)
	}
}
