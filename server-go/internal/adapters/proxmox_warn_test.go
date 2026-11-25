package adapters

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/logonce"
	"github.com/gnacho/netpulse/server-go/internal/pve"
)

// TestFetchPveInventoryWarnsOncePerInvalidHwaddr: una hwaddr que no es MAC
// descarta la NIC y avisa una sola vez por invitado y NIC aunque el inventario
// se sondee varias veces. Dos NICs del mismo invitado con el mismo valor
// inválido avisan las dos.
func TestFetchPveInventoryWarnsOncePerInvalidHwaddr(t *testing.T) {
	var mu sync.Mutex
	var lines []string
	old := pveWarn
	pveWarn = logonce.NewWithLogf("[netpulse:pve] ", func(f string, a ...any) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, fmt.Sprintf(f, a...))
	})
	t.Cleanup(func() { pveWarn = old })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api2/json/cluster/resources":
			w.Write([]byte(`{"data":[
				{"id":"node/pve1","node":"pve1","type":"node","status":"online"},
				{"id":"lxc/100","vmid":100,"node":"pve1","type":"lxc","status":"running","name":"app"}
			]}`))
		case r.URL.Path == "/api2/json/cluster/status":
			w.Write([]byte(`{"data":[{"type":"node","name":"pve1","ip":"192.0.2.2","online":1}]}`))
		case strings.HasSuffix(r.URL.Path, "/network"):
			w.Write([]byte(`{"data":[{"iface":"vmbr0","type":"bridge","address":"192.0.2.2"}]}`))
		case strings.HasSuffix(r.URL.Path, "/config"):
			w.Write([]byte(`{"data":{
				"net0":"bridge=vmbr0,hwaddr=xyz,ip=dhcp",
				"net1":"bridge=vmbr0,hwaddr=xyz,ip=dhcp",
				"net2":"virtio=BC:24:11:00:00:02,bridge=vmbr1"
			}}`))
		default:
			t.Errorf("ruta inesperada %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := pve.Config{URL: srv.URL, TokenID: "netpulse@pam!t", Secret: "s"}
	clients := []pveInstClient{{inst: pve.Instance{ID: "pve-main", Name: "main", Config: cfg}, c: pve.NewClient(cfg)}}
	live := NewLive(nil, nil, nil, nil)
	for i := 0; i < 3; i++ {
		inv := live.fetchPveInventory(clients)
		if inv == nil {
			t.Fatalf("sondeo %d: inventario nil", i)
		}
		if len(inv.ctByMAC) != 1 {
			t.Fatalf("sondeo %d: ctByMAC = %+v (want solo la NIC válida)", i, inv.ctByMAC)
		}
		if _, ok := inv.ctByMAC[macaddr.MustParse("BC:24:11:00:00:02")]; !ok {
			t.Fatalf("sondeo %d: falta la NIC válida en ctByMAC: %+v", i, inv.ctByMAC)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if len(lines) != 2 {
		t.Fatalf("avisos = %q (want uno para net0 y otro para net1)", lines)
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, "[netpulse:pve] ") || !strings.Contains(line, "pve-main lxc/100:") || !strings.Contains(line, `"xyz"`) {
			t.Fatalf("aviso sin contexto esperado: %q", line)
		}
	}
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "NIC net0") || !strings.Contains(joined, "NIC net1") {
		t.Fatalf("avisos = %q (want net0 y net1)", lines)
	}
}
