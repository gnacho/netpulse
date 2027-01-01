package httpapi_test

import (
	"net/http"
	"strings"
	"testing"
)

// A body that could not be read must not look like a saved change.
func TestInvalidBodyIsNotAnswered200(t *testing.T) {
	ts, rid := makeOwutTestServer(t, &scriptedSSH{})
	_, cookie, _ := loginCookie(t, ts.URL, "admin", "test123456")
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/firmware-upgrades/" + rid + "/target"},
		{"POST", "/api/firmware-upgrades/" + rid + "/owut-upgrade"},
		{"PUT", "/api/firmware-upgrades/" + rid + "/method"},
		{"PUT", "/api/firmware-upgrades/" + rid + "/recurrence"},
		{"PUT", "/api/settings/autoupdate"},
		{"PUT", "/api/settings/ntfy"},
	} {
		res := deviceReq(t, c.method, ts.URL, c.path, cookie, `{"broken"`)
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s %s with invalid JSON: %d, want 400", c.method, c.path, res.StatusCode)
			res.Body.Close()
			continue
		}
		if got := decodeBody(t, res)["error"]; got != "invalid_body" {
			t.Errorf("%s %s: error = %v, want invalid_body", c.method, c.path, got)
		}

		res = deviceReq(t, c.method, ts.URL, c.path, cookie, `{"x":"`+strings.Repeat("a", 4<<20)+`"}`)
		if res.StatusCode != http.StatusRequestEntityTooLarge {
			t.Errorf("%s %s with a large body: %d, want 413", c.method, c.path, res.StatusCode)
		}
		res.Body.Close()
	}
}
