package probe

import (
	"context"
	"testing"
	"time"
)

func rate(rx, tx float64) IfRate {
	r, t := rx, tx
	return IfRate{RxBps: &r, TxBps: &t}
}

// #2418: en una línea PPPoE con flow offloading por hardware la bajada no pasa
// por la pila del device lógico ni por la de su VLAN, así que el rx de ambos es
// cero. Los contadores que miden los dos sentidos son los de la boca física.
func TestWanRateIfacePrefersThePhysicalPortOnPppoe(t *testing.T) {
	rates := map[string]IfRate{
		"wan":       rate(27_600_000, 7_400_000), // la boca: ve bajada y subida
		"wan.20":    rate(0, 43_200_000),         // la VLAN: solo subida
		"pppoe-wan": rate(0, 42_500_000),         // el device L3: solo subida
	}
	wan := WanInfo{Proto: "pppoe", Device: "pppoe-wan", Port: "wan.20"}
	if got := WanRateIface(wan, rates); got != "wan" {
		t.Fatalf("se mide %q, que publica la bajada como cero; esperada la boca física \"wan\"", got)
	}
}

// PPPoE directamente sobre una boca: el Port ya es el dispositivo físico y no
// hay nada que resolver.
func TestWanRateIfaceKeepsThePortWithoutVlan(t *testing.T) {
	rates := map[string]IfRate{"lan1": rate(10e6, 1e6)}
	wan := WanInfo{Proto: "pppoe", Device: "pppoe-wan", Port: "lan1"}
	if got := WanRateIface(wan, rates); got != "lan1" {
		t.Fatalf("got %q, want \"lan1\"", got)
	}
}

// Sin PPPoE por medio la VLAN sí cuenta los dos sentidos: el comportamiento
// anterior se mantiene intacto.
func TestWanRateIfaceKeepsTheVlanWithoutPppoe(t *testing.T) {
	rates := map[string]IfRate{
		"eth1":    rate(99e6, 99e6),
		"eth1.20": rate(20e6, 2e6),
	}
	wan := WanInfo{Proto: "dhcp", Device: "eth1.20", Port: "eth1.20"}
	if got := WanRateIface(wan, rates); got != "eth1.20" {
		t.Fatalf("got %q, want \"eth1.20\" (solo PPPoE cambia de interfaz)", got)
	}
}

// Si la boca física no aparece en /proc/net/dev se conserva la VLAN: medir de
// menos es mejor que no medir.
func TestWanRateIfaceFallsBackToTheVlanWhenThePortIsMissing(t *testing.T) {
	rates := map[string]IfRate{"wan.20": rate(0, 43e6)}
	wan := WanInfo{Proto: "pppoe", Device: "pppoe-wan", Port: "wan.20"}
	if got := WanRateIface(wan, rates); got != "wan.20" {
		t.Fatalf("got %q, want \"wan.20\"", got)
	}
}

// Una WAN declarada que no está en /proc/net/dev no elige ninguna interfaz: el
// llamante cae al agregado (#2048).
func TestWanRateIfaceEmptyWhenNothingMatches(t *testing.T) {
	rates := map[string]IfRate{"eth0": rate(1e6, 1e6)}
	if got := WanRateIface(WanInfo{Proto: "pppoe", Port: "pppoe-wan"}, rates); got != "" {
		t.Fatalf("got %q, want \"\"", got)
	}
	if got := WanRateIface(WanInfo{}, rates); got != "" {
		t.Fatalf("sin Port no hay interfaz que elegir, got %q", got)
	}
}

// Un nombre con punto que no es una etiqueta VLAN no se recorta.
func TestWanRateIfaceDoesNotTrimANonVlanSuffix(t *testing.T) {
	rates := map[string]IfRate{
		"ppp":     rate(50e6, 50e6),
		"ppp.foo": rate(1e6, 2e6),
	}
	wan := WanInfo{Proto: "pppoe", Port: "ppp.foo"}
	if got := WanRateIface(wan, rates); got != "ppp.foo" {
		t.Fatalf("got %q, want \"ppp.foo\"", got)
	}
}

// Integración por el camino real del agente: con la VLAN plana en rx y la boca
// física moviendo bajada, la tasa publicada deja de ser cero.
func TestSystemRatesUseThePhysicalPortOnPppoe(t *testing.T) {
	// wan: +10 MB de bajada. wan.20: rx congelado, solo sube.
	first := "  wan: 10000000 0 0 0 0 0 0 0 1000000 0 0 0 0 0 0 0\n" +
		"  wan.20: 1000 0 0 0 0 0 0 0 1000000 0 0 0 0 0 0 0\n"
	second := "  wan: 20000000 0 0 0 0 0 0 0 1200000 0 0 0 0 0 0 0\n" +
		"  wan.20: 1000 0 0 0 0 0 0 0 1200000 0 0 0 0 0 0 0\n"

	p := NewProber(&seqNetRunner{netdev: []string{first, second}}, Options{})
	p.lastWan = &WanInfo{Proto: "pppoe", Device: "pppoe-wan", Port: "wan.20"}
	p.probeSystem(context.Background()) // abre la ventana
	time.Sleep(10 * time.Millisecond)
	sd := p.probeSystem(context.Background())
	if sd.RxBps == nil || sd.TxBps == nil {
		t.Fatal("sin tasas en la segunda muestra")
	}
	if *sd.RxBps <= 0 {
		t.Fatalf("la bajada se publica como cero (rx=%v, tx=%v): se está midiendo la VLAN", *sd.RxBps, *sd.TxBps)
	}
	// La bajada crece 10 MB y la subida 0,2 MB: rx debe dominar.
	if *sd.RxBps < *sd.TxBps {
		t.Fatalf("rx=%v tx=%v: no son los contadores de la boca física", *sd.RxBps, *sd.TxBps)
	}
}
