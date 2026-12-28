package apprise

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/alerts"
)

type memoryKV map[string]string

func (kv memoryKV) Get(key string) (string, bool) {
	v, ok := kv[key]
	return v, ok
}

func (kv memoryKV) Set(key, value string) error {
	kv[key] = value
	return nil
}

func saved(t *testing.T, endpoint, tag string) memoryKV {
	t.Helper()
	kv := memoryKV{}
	if err := SaveConfig(kv, Config{URL: endpoint, Tag: tag, Enabled: true, UrgentOnly: true}); err != nil {
		t.Fatal(err)
	}
	return kv
}

func TestSaveConfigAcceptsPrivateEndpointsAndRejectsInvalidUpdates(t *testing.T) {
	const key = "private-value"
	good := "http://apprise:8000/proxy/notify/" + key + "/"
	kv := saved(t, good, "ops")
	for _, bad := range []string{
		"ftp://host/notify/" + key, "/notify/" + key, "http:///notify/" + key,
		"http://user:password@host/notify/" + key, "http://host/notify/" + key + "?",
		"http://host/notify/" + key + "#", "http://host/notify/" + key + "/extra",
		"http://host/notify/", "http://host/notify", "http://host/notify/..",
		"http://host/old/%2e%2e/notify/" + key, "http://host/proxy%2fnotify/" + key,
		"http://host:99999/notify/" + key, "http://host/notify/key%zz" + key,
	} {
		err := SaveConfig(kv, Config{URL: bad})
		if err == nil || strings.Contains(err.Error(), key) || LoadConfig(kv).URL != good {
			t.Fatalf("invalid update %q was accepted, disclosed the key, or changed the destination", bad)
		}
	}
	for _, endpoint := range []string{"https://example.org/notify/k", "https://example.org/notify/r%C3%A9seau", "http://[::1]:8000/prefix/notify/Ab_c-9/"} {
		if err := SaveConfig(kv, Config{URL: endpoint}); err != nil {
			t.Fatal(err)
		}
	}
}

type failingKV struct{ memoryKV }

func (kv failingKV) Set(key, value string) error { return errors.New("storage rejected: " + value) }

func TestConfigCredentialNotExposed(t *testing.T) {
	const key = "secret-config-key"
	cfg := Config{URL: "http://apprise:8000/notify/" + key, Tag: "ops"}
	public, err := json.Marshal(cfg)
	if err != nil || strings.Contains(string(public), key) {
		t.Fatal("serialized configuration exposed the key or failed")
	}
	err = SaveConfig(failingKV{}, cfg)
	if err == nil || strings.Contains(err.Error(), key) || errors.Unwrap(err) != nil {
		t.Fatal("storage failure exposed sensitive data")
	}
}

func TestAlertDelivery(t *testing.T) {
	messages := make(chan map[string]string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/proxy/notify/secret/" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("unexpected method, path, or content type")
		}
		var m map[string]string
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
			t.Error(err)
		}
		messages <- m
	}))
	defer srv.Close()
	n := NewNotifier(saved(t, srv.URL+"/proxy/notify/secret/", "network,ops"))
	defer n.Close()
	for _, tc := range []struct{ severity, kind, description string }{
		{"warn", "warning", "Temperatura alta"}, {"critical", "failure", "WAN offline"},
		{"info", "info", "Firmware available"}, {"ok", "success", ""},
	} {
		n.Notify(alerts.AlertEvent{Title: "Gateway", Description: tc.description, Severity: tc.severity, RouterID: "router-2"})
		select {
		case got := <-messages:
			body := tc.description
			if body == "" {
				body = "Gateway"
			}
			if got["title"] != "Gateway" || !strings.Contains(got["body"], body) || !strings.Contains(got["body"], "router-2") || got["type"] != tc.kind || got["tag"] != "network,ops" {
				t.Fatalf("wrong payload for %s: %v", tc.severity, got)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for queued alert")
		}
	}
}

func TestSendTestUsesSavedEnabledDestination(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var m map[string]string
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
			t.Error(err)
		}
		if _, tagged := m["tag"]; tagged || m["title"] == "" || m["body"] == "" || r.URL.Path != "/notify/saved" {
			t.Error("expected an untagged test with a title and body at the saved endpoint")
		}
	}))
	defer srv.Close()
	kv := saved(t, srv.URL+"/notify/saved", "")
	kv[EnabledKey] = "false"
	if err := SendTest(kv); err == nil || calls.Load() != 0 {
		t.Fatal("disabled channel attempted to send a test")
	}
	kv[EnabledKey] = "true"
	if err := SendTest(kv); err != nil || calls.Load() != 1 {
		t.Fatalf("send test: %v", err)
	}
}

func TestDeliveryDoesNotFollowRedirectsOrReplayAmbiguousFailures(t *testing.T) {
	const key = "private-config-key"
	var forwarded atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forwarded.Add(1) }))
	defer target.Close()
	for _, status := range []int{301, 307, 401, 424, 500, 502, 504} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Location", target.URL+"/redirect/"+key)
				w.WriteHeader(status)
				fmt.Fprint(w, "upstream diagnostic: "+key)
			}))
			defer srv.Close()
			kv := saved(t, srv.URL+"/notify/"+key, "")
			err := deliver(context.Background(), kv, LoadConfig(kv), message{Body: "private alert"}, 1)
			if err == nil || !strings.Contains(err.Error(), strconv.Itoa(status)) || strings.Contains(err.Error(), key) || calls.Load() != 1 || forwarded.Load() != 0 {
				t.Fatalf("status %d: expected a sanitized failure with no replay or redirect", status)
			}
		})
	}
}

func TestTransportFailureDoesNotExposeURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	kv := saved(t, srv.URL+"/notify/private-secret", "")
	srv.Close()
	err := SendTest(kv)
	if err == nil || strings.Contains(err.Error(), "private-secret") || strings.Contains(err.Error(), srv.URL) || errors.Unwrap(err) != nil {
		t.Fatal("expected a sanitized transport error")
	}
}

func TestRateLimitRetriesThenDelivers(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	defer srv.Close()
	kv := saved(t, srv.URL+"/notify/test", "")
	err := deliver(context.Background(), kv, LoadConfig(kv), message{Body: "test"}, 1)
	if err != nil || calls.Load() != 2 {
		t.Fatalf("rate-limited delivery: %v (%d attempts)", err, calls.Load())
	}
}

func TestCloseCancelsBlockedDelivery(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()
	defer close(release)
	n := NewNotifier(saved(t, srv.URL+"/notify/test", ""))
	defer n.Close()
	n.Notify(alerts.AlertEvent{Title: "blocked"})
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("request never arrived")
	}
	closed := make(chan struct{})
	go func() {
		n.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("Close waited for the server instead of cancelling the request")
	}
}
