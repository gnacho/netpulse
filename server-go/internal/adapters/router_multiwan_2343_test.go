package adapters

import (
	"testing"

	"github.com/gnacho/netpulse/agent/probe"
)

// #2343: el Router del overview lleva la seccion multiWan del agente para que
// la topologia pinte los uplinks de respaldo; sin seccion queda ausente.
func TestBuildRouterCarriesMultiWan(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	cfg := RouterConfig{ID: "r1", Host: "192.168.1.1", Name: "R1"}
	p := l.polledFromAgent(cfg, &probe.Payload{
		Router: "r1", Ts: 1,
		Data: probe.PayloadData{MultiWan: &probe.MultiWanInfo{
			Mode: "failover", Active: "wan", Primary: "wan",
			Uplinks: []probe.WanUplink{{Name: "wan", Up: true, Active: true, Primary: true}, {Name: "5g", Up: true}},
		}},
	})
	r := l.buildRouter(p, nil)
	if r.MultiWan == nil || r.MultiWan.Active != "wan" || len(r.MultiWan.Uplinks) != 2 {
		t.Fatalf("MultiWan = %+v, esperaba la seccion reportada", r.MultiWan)
	}
}

// Sin seccion en el payload (unidad sin multi-WAN o agente viejo) el campo
// queda ausente y la topologia no cambia nada.
func TestBuildRouterWithoutMultiWanStaysNil(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	cfg := RouterConfig{ID: "r1", Host: "192.168.1.1", Name: "R1"}
	p := l.polledFromAgent(cfg, &probe.Payload{Router: "r1", Ts: 1})
	if r := l.buildRouter(p, nil); r.MultiWan != nil {
		t.Fatalf("MultiWan = %+v, esperaba nil", r.MultiWan)
	}
}
