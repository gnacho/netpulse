package adapters

import (
	"testing"

	"github.com/gnacho/netpulse/agent/probe"
)

// #2269 fase 2: la interfaz que lleva la ruta por defecto viaja al view-model,
// para poder decir que unidad es la salida a Internet de su sitio.
func TestBuildRouterDefaultRoute(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	cfg := RouterConfig{ID: "r1", Host: "192.168.1.1", Name: "R1"}

	with := l.polledFromAgent(cfg, &probe.Payload{
		Router: "r1", Ts: 1,
		Data: probe.PayloadData{System: &probe.SystemData{
			SysInfo: &probe.SysInfo{Uptime: 100, DefaultRoute: "wan"},
		}},
	})
	if got := l.buildRouter(with, nil).DefaultRoute; got != "wan" {
		t.Fatalf("DefaultRoute = %q, esperaba wan", got)
	}

	// Agente viejo o sin dato: vacio, y la UI no afirma nada.
	without := l.polledFromAgent(cfg, &probe.Payload{
		Router: "r1", Ts: 1,
		Data: probe.PayloadData{System: &probe.SystemData{
			SysInfo: &probe.SysInfo{Uptime: 100},
		}},
	})
	if got := l.buildRouter(without, nil).DefaultRoute; got != "" {
		t.Fatalf("DefaultRoute = %q, esperaba vacio", got)
	}
}
