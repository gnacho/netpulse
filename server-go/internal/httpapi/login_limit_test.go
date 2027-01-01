package httpapi_test

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// Redeeming a link says nothing about the failed sign-ins of that address, so
// it must leave their count alone.
func TestShareRedeemKeepsTheSignInCount(t *testing.T) {
	srv := makeShareTestServer(t)
	_, token := createShare(t, srv, 1, false)
	post := func(path, body string) int {
		res, err := http.Post(srv.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	for i := 1; i <= 5; i++ {
		if got := post("/api/auth/login", `{"username":"admin","password":"wrong"}`); got != http.StatusUnauthorized {
			t.Fatalf("attempt %d: got %d want 401", i, got)
		}
		if i == 3 {
			if got := post("/api/share/redeem", `{"token":"`+token+`"}`); got != http.StatusOK {
				t.Fatalf("redeem: got %d want 200", got)
			}
		}
	}
	if got := post("/api/auth/login", `{"username":"admin","password":"wrong"}`); got != http.StatusTooManyRequests {
		t.Fatalf("sixth attempt: got %d want 429", got)
	}
}

// Attempts sent at the same time count like sequential ones: only the first
// five get their password checked.
func TestConcurrentSignInsShareTheLimit(t *testing.T) {
	srv := makeTestServer(t)
	var checked, limited atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := http.Post(srv.URL+"/api/auth/login", "application/json",
				strings.NewReader(`{"username":"admin","password":"wrong"}`))
			if err != nil {
				t.Error(err)
				return
			}
			res.Body.Close()
			switch res.StatusCode {
			case http.StatusUnauthorized:
				checked.Add(1)
			case http.StatusTooManyRequests:
				limited.Add(1)
			}
		}()
	}
	wg.Wait()
	if checked.Load() != 5 || limited.Load() != 35 {
		t.Fatalf("checked %d, limited %d; want 5 and 35", checked.Load(), limited.Load())
	}
}
