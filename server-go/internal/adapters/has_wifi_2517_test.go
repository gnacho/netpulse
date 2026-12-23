package adapters

import (
	"testing"

	"github.com/gnacho/netpulse/agent/probe"
)

// #2517: la capacidad WiFi de la unidad sale de sus radios, no de los
// clientes. Un AP sin estaciones seguía desapareciendo del selector de
// Canales porque la UI filtraba por bandSplit (recuento de clientes).
func TestBuildRouterHasWifi(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	sys := &probe.SystemData{SysInfo: &probe.SysInfo{Uptime: 100}}

	ap := RouterConfig{ID: "ap", Host: "192.168.1.2", Name: "AP"}
	p := l.polledFromAgent(ap, &probe.Payload{
		Router: "ap", Ts: 1,
		Data: probe.PayloadData{System: sys, Wireless: &probe.WirelessData{
			Clients: map[string]probe.WirelessClient{},
			Radios:  []probe.Radio{{Name: "5 GHz", Channel: 36}},
		}},
	})
	routers := []Router{l.buildRouter(p, nil)}
	countClientsPerRouter(routers, nil)
	if r := routers[0]; r.Clients != 0 || r.HasWifi == nil || !*r.HasWifi {
		t.Fatalf("AP sin clientes: clients=%d hasWifi=%v, esperaba hasWifi=true", r.Clients, r.HasWifi)
	}

	// Push sin sección wireless (event-driven o sonda fallida): manda el
	// último dato conocido de radios, no se pierde la capacidad.
	p = l.polledFromAgent(ap, &probe.Payload{Router: "ap", Ts: 2, Data: probe.PayloadData{System: sys}})
	if r := l.buildRouter(p, nil); r.HasWifi == nil || !*r.HasWifi {
		t.Fatalf("push sin wireless: hasWifi=%v, esperaba true por el último dato conocido", r.HasWifi)
	}

	// Gateway/switch sin radios: false explícito.
	gw := RouterConfig{ID: "gw", Host: "192.168.1.1", Name: "GW"}
	p = l.polledFromAgent(gw, &probe.Payload{Router: "gw", Ts: 1, Data: probe.PayloadData{System: sys}})
	if r := l.buildRouter(p, nil); r.HasWifi == nil || *r.HasWifi {
		t.Fatalf("sin radios: hasWifi=%v, esperaba false", r.HasWifi)
	}

	// Sin sondeo todavía: ausente (la UI da el beneficio de la duda).
	if r := l.offlineRouter(RouterConfig{ID: "new", Host: "192.168.1.9"}); r.HasWifi != nil {
		t.Fatalf("sin dato: hasWifi=%v, esperaba ausente", *r.HasWifi)
	}
}
