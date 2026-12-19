package adapters

import (
	"testing"

	"github.com/gnacho/netpulse/agent/probe"
)

// #2418: la ruta de sondeo por SSH debe elegir la misma interfaz que el agente
// nativo. Con PPPoE sobre VLAN y offloading por hardware, el rx de la VLAN es
// cero y el de la boca física es el real.
func TestPickRouterNetPrefersThePhysicalPortOnPppoe(t *testing.T) {
	agg := &NetDevBps{RxBps: netFptr(50e6), TxBps: netFptr(50e6)}
	rates := map[string]probe.IfRate{
		"wan":    rate(27.6e6, 7.4e6),
		"wan.20": rate(0, 43.2e6),
	}
	wan := probe.WanInfo{Proto: "pppoe", Device: "pppoe-wan", Port: "wan.20"}
	got := pickRouterNet(agg, probe.WanRateIface(wan, rates), rates)
	if got.RxBps == nil || got.TxBps == nil {
		t.Fatal("sin tasas publicadas")
	}
	if *got.RxBps != 27.6e6 {
		t.Fatalf("rx = %v; want 27.6e6 (la boca física). Un 0 significa que se mide la VLAN", *got.RxBps)
	}
	if *got.TxBps != 7.4e6 {
		t.Fatalf("tx = %v; want 7.4e6", *got.TxBps)
	}
}

// Sin PPPoE la VLAN sigue siendo la fuente: el cambio no toca DHCP ni estático.
func TestPickRouterNetKeepsTheVlanWithoutPppoe(t *testing.T) {
	agg := &NetDevBps{RxBps: netFptr(50e6), TxBps: netFptr(50e6)}
	rates := map[string]probe.IfRate{
		"eth1":    rate(99e6, 99e6),
		"eth1.20": rate(20e6, 2e6),
	}
	wan := probe.WanInfo{Proto: "dhcp", Port: "eth1.20"}
	got := pickRouterNet(agg, probe.WanRateIface(wan, rates), rates)
	if got.RxBps == nil || *got.RxBps != 20e6 {
		t.Fatalf("rx = %v; want 20e6 (la VLAN declarada)", got.RxBps)
	}
}
