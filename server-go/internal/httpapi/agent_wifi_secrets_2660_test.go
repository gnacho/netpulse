package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/adapters"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

// #2660: a state saved by an earlier version loses its Wi-Fi secrets when the
// server starts, in memory and in the database, and keeps everything else.
func TestRestoreRemovesStoredWifiSecrets(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer d.Close()
	const dump = "wireless.a=wifi-iface\nwireless.a.ssid='home'\nwireless.a.sae_password='hush'\nwireless.a.r0kh='m,n,hush'\n"
	for _, slug := range []string{"rt1", "rt2"} {
		raw, err := json.Marshal(persistedAgentState{
			Payload: &probe.Payload{Router: slug, Data: probe.PayloadData{
				Wireless: &probe.WirelessData{UciWirelessRaw: dump},
			}},
			LastSeen: 1700000000, Version: "3.0.65", Host: "192.0.2.1",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Exec("INSERT INTO kv (key, value) VALUES (?, ?)", agentStateKey(slug), string(raw)); err != nil {
			t.Fatal(err)
		}
	}

	reg := adapters.NewAgentRegistry(0)
	NewStateRestorer(d)(reg)

	const want = "wireless.a=wifi-iface\nwireless.a.ssid='home'\n"
	for _, slug := range []string{"rt1", "rt2"} {
		if got := reg.Snapshot(slug).Payload.Data.Wireless.UciWirelessRaw; got != want {
			t.Fatalf("%s: restored dump = %q, want %q", slug, got, want)
		}
		var stored string
		if err := d.QueryRow("SELECT value FROM kv WHERE key = ?", agentStateKey(slug)).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(stored, "hush") {
			t.Fatalf("%s: the database still has the secret: %s", slug, stored)
		}
		var ps persistedAgentState
		if err := json.Unmarshal([]byte(stored), &ps); err != nil {
			t.Fatal(err)
		}
		if ps.LastSeen != 1700000000 || ps.Version != "3.0.65" || ps.Host != "192.0.2.1" || ps.Payload.Data.Wireless.UciWirelessRaw != want {
			t.Fatalf("%s: the rest of the state changed: %s", slug, stored)
		}
	}
}
