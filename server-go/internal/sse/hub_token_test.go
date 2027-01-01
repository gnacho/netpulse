package sse_test

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/apitoken"
	"github.com/gnacho/netpulse/server-go/internal/auth"
	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/sse"
)

// A stream opened with an API token lasts while the token is valid, and gets
// no more data once it is not.
func TestStreamFollowsTheAPIToken(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := apitoken.EnsureSchema(d); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("INSERT INTO users (id, username, pass_hash, role, created_at) VALUES (7, 'ana', 'x', 'admin', 1)"); err != nil {
		t.Fatal(err)
	}
	store := apitoken.NewStore(d, "secret")
	hub := sse.NewHub(d, 10, func() any { return map[string]int{"n": 0} })
	srv := httptest.NewServer(auth.RequireAuth(d, "secret", store, http.HandlerFunc(hub.HandleStream)))
	defer srv.Close()

	for _, c := range []struct{ name, scope, end string }{
		{"revoked", apitoken.ScopeRead, "DELETE FROM api_tokens WHERE id = ?"},
		{"expired", apitoken.ScopeRead, "UPDATE api_tokens SET expires_at = 1 WHERE id = ?"},
		{"admin demoted", apitoken.ScopeAdmin, "UPDATE users SET role = 'viewer' WHERE id = (SELECT user_id FROM api_tokens WHERE id = ?)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			id, raw, err := store.Create(c.name, c.scope, 7, 1)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/stream", nil)
			req.Header.Set("Authorization", "Bearer "+raw)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			lines := bufio.NewScanner(res.Body)
			next := func() string {
				for lines.Scan() {
					if ev, ok := strings.CutPrefix(lines.Text(), "event: "); ok {
						return ev
					}
				}
				return "closed"
			}
			if got := next(); got != "snapshot" {
				t.Fatalf("first event = %q, want snapshot", got)
			}
			for range 3 {
				hub.Broadcast("update", 1)
				if got := next(); got != "update" {
					t.Fatalf("event with a valid token = %q, want update", got)
				}
			}

			if _, err := d.Exec(c.end, id); err != nil {
				t.Fatal(err)
			}
			hub.Broadcast("update", 2)
			if got := next(); got != "bye" {
				t.Errorf("event once the token is not valid = %q, want bye", got)
			}
			if got := next(); got != "closed" {
				t.Errorf("after bye = %q, want the stream closed", got)
			}
		})
	}
}
