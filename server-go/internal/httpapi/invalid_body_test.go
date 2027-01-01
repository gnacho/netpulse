package httpapi_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// A body that could not be read must not look like a saved change.
func TestInvalidBodyIsNotAnswered200(t *testing.T) {
	ts, rid := makeOwutTestServer(t, &scriptedSSH{rules: []sshRule{
		{contains: "command -v owut", out: "__owut__\n"},
	}})
	setAgentToken(t, ts, rid, "agent-token")
	sw := addSwitchRouter(t, ts, "switch", "192.0.2.10")
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/firmware-upgrades/" + rid + "/target"},
		{"POST", "/api/firmware-upgrades/" + rid + "/owut-exclusions"},
		{"POST", "/api/firmware-upgrades/" + rid + "/owut-upgrade"},
		{"POST", "/api/firmware-upgrades/" + rid + "/owut-download"},
		{"PUT", "/api/firmware-upgrades/" + rid + "/method"},
		{"PUT", "/api/firmware-upgrades/" + rid + "/recurrence"},
		{"POST", "/api/agents/" + rid + "/firmware-progress"},
		{"POST", "/api/agents/" + rid + "/firmware-result"},
		{"POST", "/api/switch-firmware/" + sw + "/flash"},
		{"PUT", "/api/settings/autoupdate"},
		{"PUT", "/api/settings/ntfy"},
	} {
		checkInvalidBody(t, ts, c.method, c.path)
	}

	withMQTT, _ := newSSEPlanServer(t, nil)
	checkInvalidBody(t, withMQTT, "PUT", "/api/settings/mqtt")
	checkInvalidBody(t, withMQTT, "POST", "/api/settings/mqtt/test")
}

func checkInvalidBody(t *testing.T, ts *testServer, method, path string) {
	t.Helper()
	_, cookie, _ := loginCookie(t, ts.URL, "admin", "test123456")
	for _, c := range []struct {
		name, body string
		status     int
		code       string
	}{
		{"invalid JSON", `{"broken"`, http.StatusBadRequest, "invalid_body"},
		{"a large body", `{"x":"` + strings.Repeat("a", 4<<20) + `"}`, http.StatusRequestEntityTooLarge, "payload_too_large"},
	} {
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(c.body))
		req.Header.Set("Content-Type", "application/json")
		if strings.HasPrefix(path, "/api/agents/") {
			req.Header.Set("Authorization", "Bearer agent-token")
		} else {
			req.Header.Set("Cookie", "session="+cookie)
		}
		res := mustDo(t, req)
		raw, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != c.status || !strings.Contains(string(raw), `"error":"`+c.code+`"`) {
			t.Errorf("%s %s with %s: %d %s, want %d %s", method, path, c.name, res.StatusCode, raw, c.status, c.code)
		}
	}
}
