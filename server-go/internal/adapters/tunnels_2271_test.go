package adapters

import (
	"context"
	"reflect"
	"testing"

	"github.com/gnacho/netpulse/agent/probe"
)

// #2271: las pilas de túnel activas viajan hasta el view-model. Con 0 o 1 pila
// no hay aviso: esa decisión es de la UI (len(tunnels) > 1), el servidor solo
// expone el slice y la dueña de la ruta por defecto.
func TestBuildRouterTunnels(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	cfg := RouterConfig{ID: "r1", Host: "192.168.1.1", Name: "R1"}

	// Dos pilas + dueña de la ruta por defecto.
	two := l.polledFromAgent(cfg, &probe.Payload{
		Router: "r1", Ts: 1,
		Data: probe.PayloadData{System: &probe.SystemData{
			SysInfo:       &probe.SysInfo{Uptime: 100},
			Tunnels:       []string{"wireguard", "tailscale"},
			TunnelDefault: "wireguard",
		}},
	})
	r2 := l.buildRouter(two, nil)
	if !reflect.DeepEqual(r2.Tunnels, []string{"wireguard", "tailscale"}) {
		t.Fatalf("Tunnels=%v, esperaba [wireguard tailscale]", r2.Tunnels)
	}
	if r2.TunnelDefault != "wireguard" {
		t.Fatalf("TunnelDefault=%q, esperaba wireguard", r2.TunnelDefault)
	}

	// Una sola pila: se expone y la UI decide no avisar.
	one := l.polledFromAgent(cfg, &probe.Payload{
		Router: "r1", Ts: 1,
		Data: probe.PayloadData{System: &probe.SystemData{
			SysInfo: &probe.SysInfo{Uptime: 100},
			Tunnels: []string{"tor"},
		}},
	})
	r1 := l.buildRouter(one, nil)
	if len(r1.Tunnels) != 1 || r1.Tunnels[0] != "tor" {
		t.Fatalf("Tunnels=%v, esperaba [tor]", r1.Tunnels)
	}

	// Agente antiguo sin el campo: nada que exponer.
	none := l.polledFromAgent(cfg, &probe.Payload{
		Router: "r1", Ts: 1,
		Data: probe.PayloadData{System: &probe.SystemData{SysInfo: &probe.SysInfo{Uptime: 100}}},
	})
	r0 := l.buildRouter(none, nil)
	if r0.Tunnels != nil || r0.TunnelDefault != "" {
		t.Fatalf("agente antiguo: Tunnels=%v TunnelDefault=%q, esperaba vacío", r0.Tunnels, r0.TunnelDefault)
	}
}

// #2271: el detalle de la unidad expone `tunnels` y `tunnelDefault`.
func TestGetRouterDetailTunnels(t *testing.T) {
	d := openLiveTestDB(t)
	l := NewLive(nil, d, nil, nil)

	cfg := RouterConfig{ID: "r1", Host: "192.168.1.1", Name: "R1"}
	l.routers = []RouterConfig{cfg}
	l.lastPolled = map[string]*routerPolled{
		"r1": {cfg: cfg, tunnels: []string{"wireguard", "zerotier"}, tunnelDefault: "wireguard"},
	}

	det, err := l.GetRouterDetail(context.Background(), "r1")
	if err != nil || det == nil {
		t.Fatalf("detalle: det=%v err=%v", det, err)
	}
	if !reflect.DeepEqual(det.Router.Tunnels, []string{"wireguard", "zerotier"}) {
		t.Fatalf("Tunnels=%v, esperaba [wireguard zerotier]", det.Router.Tunnels)
	}
	if det.Router.TunnelDefault != "wireguard" {
		t.Fatalf("TunnelDefault=%q, esperaba wireguard", det.Router.TunnelDefault)
	}
}
