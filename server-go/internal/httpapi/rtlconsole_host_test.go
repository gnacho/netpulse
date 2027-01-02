package httpapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/routerstore"
)

// The console password is shared by every switch, so it only goes to the
// address an administrator saved for a managed switch. The beacons arrive
// over real UDP from 127.0.0.1, which is never that address.
func TestBeaconSourceNeverReceivesTheConsolePassword(t *testing.T) {
	const saved = "192.0.2.10"
	off := false
	beacons := map[string]string{
		"without firmware": `{"v":1,"seq":1,"slug":"switch16","token":%q,"ports":[{"n":1,"l":3}]}`,
		"with firmware":    `{"v":1,"seq":1,"slug":"switch16","token":%q,"up":60,"fw":"1.0","ports":[{"n":1,"l":3}]}`,
		"mac table":        `{"v":1,"seq":1,"slug":"switch16","token":%q,"fdb":{"AABBCCDDEEFF":"1"}}`,
	}
	units := map[string]struct {
		row  *routerstore.AddInput
		want string
	}{
		"unknown unit":   {nil, ""},
		"router":         {&routerstore.AddInput{Name: "switch16", Host: saved, Type: "openwrt"}, ""},
		"external unit":  {&routerstore.AddInput{Name: "switch16", Host: saved, Type: "external"}, ""},
		"polling off":    {&routerstore.AddInput{Name: "switch16", Host: saved, Type: "managed-switch", ConsolePolling: &off}, ""},
		"managed switch": {&routerstore.AddInput{Name: "switch16", Host: saved, Type: "managed-switch"}, saved},
	}
	for unit, u := range units {
		for kind, datagram := range beacons {
			t.Run(unit+"/"+kind, func(t *testing.T) {
				s, token := newBeaconTestServer(t)
				if u.row != nil {
					r, err := routerstore.AddRouter(s.db.DB, *u.row)
					if err != nil {
						t.Fatal(err)
					}
					if r.ID != "switch16" {
						t.Fatalf("id = %q", r.ID)
					}
				}
				console := httptest.NewServer(http.NotFoundHandler())
				t.Cleanup(console.Close)
				var mu sync.Mutex
				var asked []string
				old := rtlConsoleBase
				rtlConsoleBase = func(host string) string {
					mu.Lock()
					defer mu.Unlock()
					asked = append(asked, host)
					return console.URL
				}
				s.rtlConsole = newRtlConsoleCache("shared-secret", 300)
				// Registered after the server cleanup, so it runs before it:
				// no poll may still be reading the hook.
				t.Cleanup(func() {
					waitUntil(time.Second, func() bool {
						s.rtlConsole.mu.Lock()
						defer s.rtlConsole.mu.Unlock()
						for _, e := range s.rtlConsole.byID {
							if e.InFlight {
								return false
							}
						}
						return true
					})
					rtlConsoleBase = old
				})

				addr, err := s.startBeaconListener("127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = s.beaconConn.Close() })
				sendUDP(t, addr, fmt.Sprintf(datagram, token))
				if !waitUntil(3*time.Second, func() bool { _, ok := s.agents.Fresh("switch16"); return ok }) {
					t.Fatal("the beacon was not accepted")
				}
				hosts := func() []string {
					mu.Lock()
					defer mu.Unlock()
					return append([]string(nil), asked...)
				}
				if u.want != "" {
					waitUntil(time.Second, func() bool { return len(hosts()) > 0 })
				} else {
					time.Sleep(50 * time.Millisecond)
				}
				got := hosts()
				if u.want == "" && len(got) != 0 {
					t.Fatalf("the password was sent to %v, want nobody", got)
				}
				if u.want != "" && (len(got) != 1 || got[0] != u.want) {
					t.Fatalf("the password was sent to %v, want only %s", got, u.want)
				}
			})
		}
	}
}

func waitUntil(limit time.Duration, done func() bool) bool {
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if done() {
			return true
		}
	}
	return done()
}
