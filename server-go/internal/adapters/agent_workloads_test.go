// agent_workloads_test.go — #2227: la sección neutral `workloads` viaja en
// el payload del pusher y aterriza en el detalle de la unidad. Un host clase
// hipervisor (nodo RKE2, caja PVE) declara aquí sus huéspedes anidados; el
// servidor los guarda tal cual y NO los convierte en clientes del grafo.
package adapters

import (
	"testing"

	"github.com/gnacho/netpulse/agent/probe"
)

func TestPolledFromAgentTakesWorkloadsFromPayload(t *testing.T) {
	l := NewLive(nil, nil, []RouterConfig{
		{ID: "rke2-legion", Host: "192.0.2.9", Name: "legion", AgentOnly: true},
	}, nil)
	payload := &probe.Payload{
		Router: "rke2-legion", Ts: 1, Version: "rke2-pusher/0.1",
		Data: probe.PayloadData{Workloads: &probe.Workloads{
			Parent: "legion",
			Items: []probe.WorkloadItem{
				{ID: "a1b2", Name: "ingress-nginx-controller", Kind: "pod", State: "running"},
				{ID: "c3d4", Name: "postgres-0", Kind: "pod", State: "pending"},
			},
		}},
	}
	p := l.polledFromAgent(l.routers[0], payload)
	if p.workloads == nil || p.workloads.Parent != "legion" || len(p.workloads.Items) != 2 {
		t.Fatalf("workloads = %+v", p.workloads)
	}
	if p.workloads.Items[1].State != "pending" {
		t.Fatalf("workloads items = %+v", p.workloads.Items)
	}
}

// Un push event-driven no trae la sección; descartarla vaciaría el panel del
// detalle entre pushes completos, mismo contrato anti-parpadeo que multiWan.
func TestPolledFromAgentKeepsTheLastWorkloadsSection(t *testing.T) {
	l := NewLive(nil, nil, []RouterConfig{
		{ID: "rke2-legion", Host: "192.0.2.9", Name: "legion", AgentOnly: true},
	}, nil)
	full := &probe.Payload{Router: "rke2-legion", Ts: 1, Data: probe.PayloadData{
		Workloads: &probe.Workloads{Items: []probe.WorkloadItem{{ID: "a1b2", Name: "coredns", State: "running"}}},
	}}
	l.polledFromAgent(l.routers[0], full)

	eventOnly := &probe.Payload{Router: "rke2-legion", Ts: 2, Data: probe.PayloadData{}}
	p := l.polledFromAgent(l.routers[0], eventOnly)
	if p.workloads == nil || len(p.workloads.Items) != 1 || p.workloads.Items[0].Name != "coredns" {
		t.Fatalf("workloads = %+v, want the last good section", p.workloads)
	}
}

// Un pusher viejo (o un router que no es hipervisor) no manda la sección, y
// el detalle no gana campo: nil = nunca reportó.
func TestPolledFromAgentWithoutWorkloadsStaysNil(t *testing.T) {
	l := NewLive(nil, nil, []RouterConfig{
		{ID: "gw", Host: "192.0.2.1", Name: "gateway", AgentOnly: true},
	}, nil)
	p := l.polledFromAgent(l.routers[0], &probe.Payload{Router: "gw", Ts: 1, Version: "2.28.0"})
	if p.workloads != nil {
		t.Fatalf("workloads = %+v, want nothing", p.workloads)
	}
}
