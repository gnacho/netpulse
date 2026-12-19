// wan_stall_test.go - detección de una dirección de la WAN que no se mide (#2449).
package adapters

import (
	"strings"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
)

func stallLive(t *testing.T) *Live {
	t.Helper()
	return NewLive(nil, nil, []RouterConfig{
		{ID: "gateway", Host: "192.0.2.1", Name: "Gateway", IsGateway: true, AgentOnly: true},
	}, nil)
}

// stallPolled: un sondeo con las dos direcciones medidas en Mbps.
func stallPolled(rxMbps, txMbps float64) *routerPolled {
	rx := rxMbps * 1e6
	tx := txMbps * 1e6
	return &routerPolled{net: &NetDevBps{RxBps: &rx, TxBps: &tx}}
}

// feed los eventos del motor, por tipo.
func stallTypes(l *Live) []string {
	out := []string{}
	for _, ev := range l.engine.List() {
		out = append(out, ev.Type)
	}
	return out
}

func stallEvent(t *testing.T, l *Live, id string) (AlertEvent, bool) {
	t.Helper()
	for _, ev := range l.engine.List() {
		if ev.ID == id {
			return ev, true
		}
	}
	return AlertEvent{}, false
}

// feedStall alimenta n sondeos repartidos en d, con la evidencia dada.
func feedStall(l *Live, cfg *RouterConfig, p *routerPolled, start time.Time, n int, d time.Duration) time.Time {
	step := d / time.Duration(n)
	now := start
	for range n {
		l.trackWanDirectionStall(cfg, p, now)
		now = now.Add(step)
	}
	return now
}

// 1. El caso medido: la bajada plana con la subida moviendo tráfico acaba
// alertando, y la alerta dice cuánto llevaba y qué hacía la otra dirección.
func TestDownloadStallRaisesAlert(t *testing.T) {
	l := stallLive(t)
	cfg := &RouterConfig{ID: "gateway", Name: "Gateway", IsGateway: true}
	start := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	feedStall(l, cfg, stallPolled(0.0, 593.8), start, 20, 8*time.Hour)

	ev, ok := stallEvent(t, l, "alert-wan-stall-gateway-down")
	if !ok {
		t.Fatalf("sin alerta tras 8 h de evidencia: %v", stallTypes(l))
	}
	if ev.Vars["result"] != "downloadStalled" {
		t.Fatalf("result = %q", ev.Vars["result"])
	}
	if ev.Vars["peer"] != "593.8" {
		t.Fatalf("peer = %q, esperado el máximo visto en la otra dirección", ev.Vars["peer"])
	}
	if !ev.Urgent || ev.Severity != "warn" {
		t.Fatalf("urgent=%v severity=%q", ev.Urgent, ev.Severity)
	}
}

// 2. Conservadora a propósito: una tarde suelta no alerta. Sin esto, cualquier
// subida larga de ficheros abriría un incidente.
func TestShortAsymmetryStaysQuiet(t *testing.T) {
	l := stallLive(t)
	cfg := &RouterConfig{ID: "gateway", Name: "Gateway"}
	start := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	feedStall(l, cfg, stallPolled(0.0, 80), start, 20, 2*time.Hour)
	if n := len(l.engine.List()); n != 0 {
		t.Fatalf("%d alertas con solo 2 h de evidencia: %v", n, stallTypes(l))
	}
}

// 3. Tampoco basta el tiempo sin muestras: dos sondeos separados ocho horas no
// son prueba de nada.
func TestFewSamplesStayQuiet(t *testing.T) {
	l := stallLive(t)
	cfg := &RouterConfig{ID: "gateway", Name: "Gateway"}
	start := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	feedStall(l, cfg, stallPolled(0.0, 300), start, 3, 10*time.Hour)
	if n := len(l.engine.List()); n != 0 {
		t.Fatalf("%d alertas con 3 muestras: %v", n, stallTypes(l))
	}
}

// 4. Una línea en reposo NO es una dirección ausente: las dos a cero no prueban
// nada y es el estado normal de una casa de madrugada.
func TestIdleLineIsNotAStall(t *testing.T) {
	l := stallLive(t)
	cfg := &RouterConfig{ID: "gateway", Name: "Gateway"}
	start := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	feedStall(l, cfg, stallPolled(0.1, 0.2), start, 40, 12*time.Hour)
	if n := len(l.engine.List()); n != 0 {
		t.Fatalf("%d alertas con la línea en reposo: %v", n, stallTypes(l))
	}
}

// 5. Un puntero nil no es un cero: una dirección que no se midió en ese sondeo
// no cuenta como evidencia, ni a favor ni en contra.
func TestMissingSampleIsNotEvidence(t *testing.T) {
	l := stallLive(t)
	cfg := &RouterConfig{ID: "gateway", Name: "Gateway"}
	tx := 400.0
	p := &routerPolled{net: &NetDevBps{RxBps: nil, TxBps: &tx}}
	start := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	feedStall(l, cfg, p, start, 40, 12*time.Hour)
	if n := len(l.engine.List()); n != 0 {
		t.Fatalf("%d alertas sin medida de bajada: %v", n, stallTypes(l))
	}
}

// 6. Cuando la dirección vuelve, el episodio se cierra y el aviso se resuelve.
func TestStallRecoveryResolvesTheAlert(t *testing.T) {
	l := stallLive(t)
	cfg := &RouterConfig{ID: "gateway", Name: "Gateway"}
	start := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	now := feedStall(l, cfg, stallPolled(0.0, 300), start, 20, 8*time.Hour)
	if _, ok := stallEvent(t, l, "alert-wan-stall-gateway-down"); !ok {
		t.Fatal("no se abrió el episodio")
	}
	l.trackWanDirectionStall(cfg, stallPolled(120, 20), now)
	ev, ok := stallEvent(t, l, "alert-wan-stall-gateway-down-ok")
	if !ok {
		t.Fatalf("sin cierre: %v", stallTypes(l))
	}
	if len(ev.Resolves) != 1 || ev.Resolves[0] != "alert-wan-stall-gateway-down" {
		t.Fatalf("resolves = %v", ev.Resolves)
	}
	if ev.Severity != "ok" || ev.Urgent {
		t.Fatalf("el cierre no debería ser urgente: %+v", ev)
	}
	// Y el episodio queda cerrado: otra ronda de evidencia tendría que
	// volver a acumularse desde cero.
	if l.wanStall[cfg.ID] != nil {
		t.Fatal("el estado del episodio no se limpió")
	}
}

// 7. El aviso no se repite mientras el episodio sigue abierto: una sola
// entrada, que es lo que #2452 arregló en la capa de abajo.
func TestStallDoesNotReAlertWhileOpen(t *testing.T) {
	l := stallLive(t)
	cfg := &RouterConfig{ID: "gateway", Name: "Gateway"}
	start := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	feedStall(l, cfg, stallPolled(0.0, 300), start, 200, 72*time.Hour)
	n := 0
	for _, ev := range l.engine.List() {
		if ev.ID == "alert-wan-stall-gateway-down" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d entradas del mismo episodio", n)
	}
}

// 8. La regla es simétrica: una subida que desaparece con la bajada activa
// también se detecta.
func TestUploadStallIsDetectedToo(t *testing.T) {
	l := stallLive(t)
	cfg := &RouterConfig{ID: "gateway", Name: "Gateway"}
	start := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	feedStall(l, cfg, stallPolled(400, 0.0), start, 20, 8*time.Hour)
	ev, ok := stallEvent(t, l, "alert-wan-stall-gateway-up")
	if !ok {
		t.Fatalf("sin alerta de subida: %v", stallTypes(l))
	}
	if ev.Vars["result"] != "uploadStalled" {
		t.Fatalf("result = %q", ev.Vars["result"])
	}
	if !strings.Contains(ev.Description, "upload") {
		t.Fatalf("descripción = %q", ev.Description)
	}
}

// 9. El chivato de la fuente: con la interfaz de tasas sin resolver y PPPoE
// sobre VLAN, la pista apunta al agente de la unidad y no a la línea. Es la
// firma de #2418 y el caso real del gateway auditado.
func TestStallBlamesTheSourceWhenItIsTheSource(t *testing.T) {
	l := stallLive(t)
	cfg := &RouterConfig{ID: "gateway", Name: "Gateway"}
	p := stallPolled(0.0, 593.8)
	p.wanInfo = probe.WanInfo{Proto: "pppoe", Port: "wan.20", RateIface: ""}
	start := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	feedStall(l, cfg, p, start, 20, 8*time.Hour)
	ev, ok := stallEvent(t, l, "alert-wan-stall-gateway-down")
	if !ok {
		t.Fatalf("sin alerta: %v", stallTypes(l))
	}
	if ev.Vars["hint"] != "wan-direction-stall-source" {
		t.Fatalf("hint = %q, esperado el que acusa a la fuente", ev.Vars["hint"])
	}
}

// 10. Con la interfaz resuelta la causa es otra, y la alerta no acusa a la
// fuente: manda a mirar la línea, que es lo que queda.
func TestStallDoesNotBlameAResolvedSource(t *testing.T) {
	cases := []probe.WanInfo{
		{Proto: "pppoe", Port: "wan.20", RateIface: "wan"}, // ya resuelta
		{Proto: "dhcp", Port: "wan.20"},                    // sin PPPoE no es la firma
		{Proto: "pppoe", Port: "wan"},                      // sin VLAN no hay nada que resolver
		{},                                                 // unidad que no reporta su WAN
	}
	for i, wi := range cases {
		if wanStallSourceSuspect(wi) {
			t.Fatalf("caso %d: acusa a la fuente con %+v", i, wi)
		}
	}
	// Y el caso que sí es.
	if !wanStallSourceSuspect(probe.WanInfo{Proto: "PPPoE", Port: "eth1.835"}) {
		t.Fatal("no reconoce la firma de #2418")
	}
}

// 11. La dirección que falla puede cambiar: el episodio se reinicia en vez de
// heredar la evidencia de la otra mitad.
func TestStallDirectionSwitchRestartsEvidence(t *testing.T) {
	l := stallLive(t)
	cfg := &RouterConfig{ID: "gateway", Name: "Gateway"}
	start := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	now := feedStall(l, cfg, stallPolled(0.0, 300), start, 10, 4*time.Hour)
	l.trackWanDirectionStall(cfg, stallPolled(300, 0.0), now)
	w := l.wanStall[cfg.ID]
	if w == nil || w.dir != "up" {
		t.Fatalf("estado = %+v, esperado un episodio nuevo de subida", w)
	}
	if w.samples != 1 {
		t.Fatalf("samples = %d, esperado 1 (no hereda la evidencia de la bajada)", w.samples)
	}
	if n := len(l.engine.List()); n != 0 {
		t.Fatalf("%d alertas: %v", n, stallTypes(l))
	}
}
