package adapters

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/config"
)

// adguardStub answers with the shapes of the AdGuard Home API. Its stats carry
// no client total, only top_clients.
func adguardStub(t *testing.T, clientsStatus int) *AdGuardClient {
	t.Helper()
	mux := http.NewServeMux()
	reply := func(path string, status int, body string) {
		mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		})
	}
	reply("/control/status", 200, `{"protection_enabled":true,"running":true}`)
	reply("/control/stats", 200, `{"num_dns_queries":87296,"num_blocked_filtering":10,
		"top_clients":[{"192.0.2.10":500},{"192.0.2.11":40},{"192.0.2.12":3}]}`)
	reply("/control/filtering/status", 200, `{"filters":[]}`)
	reply("/control/clients", clientsStatus, `{
		"clients":[{"name":"Laptop","ids":["192.0.2.10"],"use_global_settings":false,"blocked_services":["tiktok"]}],
		"auto_clients":[{"ip":"192.0.2.10","name":"laptop.lan"},{"ip":"192.0.2.11","name":"tv.lan"},{"ip":"192.0.2.99","name":"idle.lan"}]}`)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return NewAdGuardClient(srv.URL, "u", "p")
}

func TestAdGuardStatsCountsTopClients(t *testing.T) {
	st, err := adguardStub(t, 200).GetStats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.ClientsUsing != 3 || st.ClientsTotal != 3 {
		t.Fatalf("clients = %d/%d, want 3/3", st.ClientsUsing, st.ClientsTotal)
	}
}

func TestLiveAdguardClientsStandardMode(t *testing.T) {
	l := NewLive(&config.Config{Adguard: &config.AdGuard{
		URL: adguardStub(t, 200).url, User: "u", Pass: "p",
	}}, nil, nil, nil)
	got, err := l.GetAdguardClients(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []AdguardClient{
		{Name: "Laptop", IP: "192.0.2.10", BlockedServices: 1},
		{Name: "tv.lan", IP: "192.0.2.11", UseGlobalSettings: true},
		{Name: "192.0.2.12", IP: "192.0.2.12", UseGlobalSettings: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("clients = %+v, want %+v", got, want)
	}
}

func TestAdGuardClientsWithoutNames(t *testing.T) {
	got, err := adguardStub(t, 500).QueryClients(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Name != "192.0.2.10" {
		t.Fatalf("a failed name lookup must not hide the clients: %+v", got)
	}
}

func TestParseTopClientsMalformed(t *testing.T) {
	for _, raw := range []string{"", "null", "{}", `["x"]`} {
		if got := parseTopClients([]byte(raw)); len(got) != 0 {
			t.Errorf("parseTopClients(%q) = %v, want none", raw, got)
		}
	}
}
