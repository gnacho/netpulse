package sse

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/apitoken"
	"github.com/gnacho/netpulse/server-go/internal/auth"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

// A stream opened with an API token used to get a `bye` on the first
// broadcast, because the hub looked for a session it never had (#2627).
func TestStreamWithAPITokenLastsUntilRevoked(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := apitoken.EnsureSchema(d); err != nil {
		t.Fatal(err)
	}
	res, err := d.Exec("INSERT INTO users (username, pass_hash, role, language, created_at) VALUES ('u','x','viewer','en',1)")
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := res.LastInsertId()
	store := apitoken.NewStore(d, "secret")
	id, raw, err := store.Create("script", apitoken.ScopeRead, uid, 0)
	if err != nil {
		t.Fatal(err)
	}

	h := NewHub(d, 5, nil)
	srv := httptest.NewServer(auth.RequireAuth(d, "secret", store, http.HandlerFunc(h.HandleStream)))
	defer srv.Close()

	req, _ := http.NewRequest("GET", srv.URL+"/api/stream", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}

	events := make(chan string, 8)
	go func() {
		defer close(events)
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if e, ok := strings.CutPrefix(sc.Text(), "event: "); ok {
				events <- e
			}
		}
	}()
	expect := func(want string) {
		t.Helper()
		select {
		case got, ok := <-events:
			if !ok || got != want {
				t.Fatalf("event %q (open=%v), want %q", got, ok, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("no event, want %q", want)
		}
	}

	h.Broadcast("tick", 1)
	expect("tick")
	h.Broadcast("tick", 2)
	expect("tick")

	if err := store.Delete(id, uid, false); err != nil {
		t.Fatal(err)
	}
	h.Broadcast("tick", 3)
	expect("bye")
	select {
	case e, ok := <-events:
		if ok {
			t.Fatalf("event %q after bye", e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stream still open after bye")
	}
}
