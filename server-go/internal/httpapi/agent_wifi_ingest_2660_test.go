package httpapi_test

import (
	"strings"
	"testing"
)

// #2660: agents older than 3.0.66 still send some Wi-Fi secrets. The server
// drops them before the state reaches memory or the database.
func TestIngestDropsWifiSecretsFromOlderAgents(t *testing.T) {
	ts := makeAgentTestServer(t)
	_, token, _ := createAgentToken(t, ts, "patio")

	payload := strings.Replace(validPayload(), `"wireless":{"clients":{}}`,
		`"wireless":{"clients":{},"uciWirelessRaw":"wireless.a=wifi-iface\nwireless.a.ssid='home'\nwireless.a.sae_password='hush'\nwireless.a.key1='hush'\n"}`, 1)
	if !strings.Contains(payload, "hush") {
		t.Fatal("the payload template changed and the dump was not added")
	}
	res := ingest(t, ts, token, "10.0.0.1", payload)
	res.Body.Close()
	if res.StatusCode != 202 {
		t.Fatalf("ingest: %d", res.StatusCode)
	}

	var stored string
	if err := ts.db.QueryRow("SELECT value FROM kv WHERE key = 'agent.state.patio'").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, "hush") {
		t.Fatalf("the secret reached the database: %s", stored)
	}
	if !strings.Contains(stored, "ssid='home'") {
		t.Fatalf("the rest of the dump was lost: %s", stored)
	}
}
