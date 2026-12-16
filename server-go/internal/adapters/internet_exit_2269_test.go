package adapters

import (
	"strings"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
)

// #2269: la interfaz que lleva la ruta por defecto (la salida a Internet de
// la unidad y su sitio) se vigila; un cambio confirmado en dos sondeos seguidos
// emite una alerta, la primera observacion es silenciosa y un valor vacio
// (agente viejo o sin dato) no es un cambio.
func TestTrackInternetExitChange(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	now := time.Unix(1800000000, 0)
	cfg := RouterConfig{ID: "gw1", Name: "Gateway", Host: "192.168.1.1", Site: "casa"}
	p := &routerPolled{cfg: cfg, sysInfo: &probe.SysInfo{DefaultRoute: "wan"}}

	// Primera observacion: silencio. Mismo valor: nada.
	l.trackInternetExitChange(cfg, p, now)
	l.trackInternetExitChange(cfg, p, now.Add(time.Minute))
	if n := len(l.AlertsEngine().List()); n != 0 {
		t.Fatalf("sin cambio no debe alertar (%d)", n)
	}

	// Cambio a wg0: el primer aviso es candidato; el segundo confirma.
	p.sysInfo.DefaultRoute = "wg0"
	l.trackInternetExitChange(cfg, p, now.Add(2*time.Minute))
	if n := len(l.AlertsEngine().List()); n != 0 {
		t.Fatalf("un solo aviso no debe confirmar un cambio (%d)", n)
	}
	l.trackInternetExitChange(cfg, p, now.Add(3*time.Minute))
	list := l.AlertsEngine().List()
	if len(list) != 1 {
		t.Fatalf("alertas=%d, esperaba 1", len(list))
	}
	ev := list[0]
	if ev.Type != "internet-exit-changed" || ev.RouterID != "gw1" || ev.Category != "internet" || !ev.Urgent {
		t.Fatalf("alerta mal formada: %+v", ev)
	}
	if ev.Vars["from"] != "wan" || ev.Vars["to"] != "wg0" || ev.Vars["site"] != "casa" {
		t.Fatalf("vars = %v", ev.Vars)
	}
	if !strings.Contains(ev.Title, "wg0") || !strings.Contains(ev.Description, "from wan to wg0") {
		t.Fatalf("texto = %q / %q", ev.Title, ev.Description)
	}

	// Volver a wan: otro episodio tras dos avisos.
	p.sysInfo.DefaultRoute = "wan"
	l.trackInternetExitChange(cfg, p, now.Add(4*time.Minute))
	l.trackInternetExitChange(cfg, p, now.Add(5*time.Minute))
	if n := len(l.AlertsEngine().List()); n != 2 {
		t.Fatalf("alertas=%d tras volver a wan, esperaba 2", n)
	}

	// Vacio (agente viejo) o sin sysinfo: no es un cambio ni se toca el estado.
	p.sysInfo.DefaultRoute = ""
	l.trackInternetExitChange(cfg, p, now.Add(6*time.Minute))
	l.trackInternetExitChange(cfg, p, now.Add(7*time.Minute))
	l.trackInternetExitChange(cfg, &routerPolled{cfg: cfg}, now.Add(8*time.Minute))
	if n := len(l.AlertsEngine().List()); n != 2 {
		t.Fatalf("vacio o sin sysinfo no debe alertar (%d)", n)
	}

	// Tras el hueco, el mismo wan no genera ruido.
	p.sysInfo.DefaultRoute = "wan"
	l.trackInternetExitChange(cfg, p, now.Add(9*time.Minute))
	if n := len(l.AlertsEngine().List()); n != 2 {
		t.Fatalf("mismo valor tras hueco no debe alertar (%d)", n)
	}
}
