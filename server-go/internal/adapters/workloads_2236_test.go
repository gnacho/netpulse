package adapters

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

// #2236: el censo se guarda tal cual, así que el servidor lo recorta al
// ingerir: tope de items y de longitud por campo, sin rechazar el push.
func TestPolledFromAgentCapsWorkloads(t *testing.T) {
	l := NewLive(nil, nil, []RouterConfig{{ID: "rke2-legion", Host: "192.0.2.9", AgentOnly: true}}, nil)
	items := make([]probe.WorkloadItem, 300)
	for i := range items {
		items[i] = probe.WorkloadItem{ID: "id", Name: strings.Repeat("ñ", 200), Kind: "pod", State: "running"}
	}
	payload := &probe.Payload{Router: "rke2-legion", Ts: 1, Data: probe.PayloadData{
		Workloads: &probe.Workloads{Items: items},
	}}
	p := l.polledFromAgent(l.routers[0], payload)
	if p.workloads == nil {
		t.Fatal("workloads nil")
	}
	if len(p.workloads.Items) != 256 {
		t.Fatalf("items: %d, esperaba 256", len(p.workloads.Items))
	}
	if got := len([]rune(p.workloads.Items[0].Name)); got != 128 {
		t.Fatalf("nombre: %d runas, esperaba 128", got)
	}
	// El payload publicado no se toca: sigue con sus 300 items.
	if len(payload.Data.Workloads.Items) != 300 {
		t.Fatalf("mutó el payload: %d", len(payload.Data.Workloads.Items))
	}
}

// Un censo de un pusher que dejó de empujar no se queda pintado para siempre.
func TestFreshWorkloadsExpires(t *testing.T) {
	w := &probe.Workloads{Items: []probe.WorkloadItem{{ID: "a", Name: "coredns"}}}
	now := time.Now().UnixMilli()
	if got := freshWorkloads(w, now-int64(time.Minute/time.Millisecond), now); got == nil {
		t.Fatal("un censo de hace un minuto debe verse")
	}
	if got := freshWorkloads(w, now-int64(30*time.Minute/time.Millisecond), now); got != nil {
		t.Fatal("un censo de hace 30 min no debe verse")
	}
	if got := freshWorkloads(nil, now, now); got != nil {
		t.Fatal("nil debe seguir nil")
	}
}

// El detalle de la unidad esconde el censo cuando el último sondeo es viejo.
func TestRouterDetailHidesStaleWorkloads(t *testing.T) {
	cfg := RouterConfig{ID: "rke2", Name: "rke2", Host: "192.0.2.9", AgentOnly: true}
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	defer d.Close()
	l, _ := newOverviewTestLive(t, d, []RouterConfig{cfg})
	now := time.Now()
	l.mu.Lock()
	l.lastPolled["rke2"] = &routerPolled{
		cfg:       cfg,
		polledAt:  now.Add(-30 * time.Minute).UnixMilli(),
		workloads: &probe.Workloads{Items: []probe.WorkloadItem{{ID: "a", Name: "coredns"}}},
	}
	l.mu.Unlock()

	det, err := l.GetRouterDetail(context.Background(), "rke2")
	if err != nil || det == nil {
		t.Fatalf("detalle: %+v err=%v", det, err)
	}
	if det.Workloads != nil {
		t.Fatalf("un censo de hace 30 min no debe verse: %+v", det.Workloads)
	}

	l.mu.Lock()
	l.lastPolled["rke2"].polledAt = now.UnixMilli()
	l.mu.Unlock()
	det, err = l.GetRouterDetail(context.Background(), "rke2")
	if err != nil || det == nil || det.Workloads == nil {
		t.Fatalf("un censo fresco debe verse: %+v err=%v", det, err)
	}
}

// La identidad del nodo (rol + Ready) viaja con el censo: el recorte debe
// conservarla, igual que Parent — truncarla en silencio vaciaría la línea de
// identidad del facet. Y la ingestión la lleva entera al estado sondeado.
func TestCapWorkloadsKeepsNodeIdentity(t *testing.T) {
	w := &probe.Workloads{
		Parent:    "quicksilver",
		NodeRole:  "worker",
		NodeReady: "ready",
		Items:     []probe.WorkloadItem{{ID: "a", Name: "coredns", Kind: "pod", State: "running"}},
	}
	got, dropped, truncated := capWorkloads(w)
	if dropped != 0 || truncated != 0 {
		t.Fatalf("eventos de recorte inesperados: dropped=%d truncated=%d", dropped, truncated)
	}
	if got.Parent != "quicksilver" || got.NodeRole != "worker" || got.NodeReady != "ready" {
		t.Fatalf("identidad perdida en el recorte: %+v", got)
	}

	// Campos de identidad sobredimensionados: se truncan, no se rechazan.
	big := &probe.Workloads{NodeRole: strings.Repeat("ñ", 200), NodeReady: "ready"}
	got2, _, _ := capWorkloads(big)
	if r := []rune(got2.NodeRole); len(r) != 128 {
		t.Fatalf("nodeRole tras truncar: %d runas, esperaba 128", len(r))
	}

	// Identidad ausente sigue ausente: el panel no pinta nada, nunca adivina.
	empty := &probe.Workloads{Items: []probe.WorkloadItem{{ID: "a", Name: "x"}}}
	got3, _, _ := capWorkloads(empty)
	if got3.NodeRole != "" || got3.NodeReady != "" {
		t.Fatalf("la ausencia de identidad debe seguir ausente: %+v", got3)
	}

	// Ingestión: polledFromAgent lleva la identidad al estado sondeado.
	l := NewLive(nil, nil, []RouterConfig{
		{ID: "rke2-quicksilver", Host: "192.0.2.10", Name: "quicksilver", AgentOnly: true},
	}, nil)
	payload := &probe.Payload{Router: "rke2-quicksilver", Ts: 1, Data: probe.PayloadData{
		Workloads: &probe.Workloads{Parent: "quicksilver", NodeRole: "worker", NodeReady: "ready",
			Items: []probe.WorkloadItem{{ID: "a", Name: "coredns", Kind: "pod", State: "running"}}},
	}}
	p := l.polledFromAgent(l.routers[0], payload)
	if p.workloads == nil || p.workloads.NodeRole != "worker" || p.workloads.NodeReady != "ready" {
		t.Fatalf("la identidad no llegó al estado sondeado: %+v", p.workloads)
	}
}
