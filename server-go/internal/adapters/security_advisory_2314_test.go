package adapters

import (
	"context"
	"testing"

	"github.com/gnacho/netpulse/agent/probe"
)

// #2314: el kernel en ejecución viaja hasta el view-model de la unidad y su
// estado de aviso CVE se sella en buildRouter. Un kernel desconocido (agente
// antiguo que no lo manda) nunca se marca como "no afectado".
func TestBuildRouterSecurityAdvisory(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	cfg := RouterConfig{ID: "r1", Host: "192.168.1.1", Name: "R1"}

	// Kernel afectado: serie 6.12, parche 112 < 119.
	affected := l.polledFromAgent(cfg, &probe.Payload{
		Router: "r1", Ts: 1,
		Data: probe.PayloadData{System: &probe.SystemData{SysInfo: &probe.SysInfo{Uptime: 100, Kernel: "6.12.112"}}},
	})
	ra := l.buildRouter(affected, nil)
	if ra.Kernel != "6.12.112" {
		t.Fatalf("Kernel=%q, esperaba 6.12.112", ra.Kernel)
	}
	if ra.SecurityAdvisory == nil || !*ra.SecurityAdvisory {
		t.Fatal("SecurityAdvisory debería ser true para 6.12.112")
	}

	// Kernel corregido: 6.12.119 no queda afectado.
	fixed := l.polledFromAgent(cfg, &probe.Payload{
		Router: "r1", Ts: 1,
		Data: probe.PayloadData{System: &probe.SystemData{SysInfo: &probe.SysInfo{Uptime: 100, Kernel: "6.12.119"}}},
	})
	rf := l.buildRouter(fixed, nil)
	if rf.Kernel != "6.12.119" || rf.SecurityAdvisory == nil || *rf.SecurityAdvisory {
		t.Fatalf("6.12.119: Kernel=%q SecurityAdvisory=%v, esperaba sin aviso", rf.Kernel, rf.SecurityAdvisory)
	}

	// Kernel vacío (agente antiguo): desconocido, nunca "no afectado".
	unknown := l.polledFromAgent(cfg, &probe.Payload{
		Router: "r1", Ts: 1,
		Data: probe.PayloadData{System: &probe.SystemData{SysInfo: &probe.SysInfo{Uptime: 100}}},
	})
	ru := l.buildRouter(unknown, nil)
	if ru.Kernel != "" || ru.SecurityAdvisory != nil {
		t.Fatalf("kernel desconocido: Kernel=%q SecurityAdvisory=%v", ru.Kernel, ru.SecurityAdvisory)
	}
}

// #2314: el detalle del router expone la lista de CVEs que aplican al kernel
// y la deja vacía cuando el kernel se desconoce.
func TestGetRouterDetailSecurityAdvisories(t *testing.T) {
	d := openLiveTestDB(t)
	l := NewLive(nil, d, nil, nil)

	cfg := RouterConfig{ID: "r1", Host: "192.168.1.1", Name: "R1"}
	l.routers = []RouterConfig{cfg}
	l.lastPolled = map[string]*routerPolled{
		"r1": {cfg: cfg, sysInfo: &probe.SysInfo{Uptime: 100, Kernel: "6.12.112"}},
	}

	det, err := l.GetRouterDetail(context.Background(), "r1")
	if err != nil || det == nil {
		t.Fatalf("detalle: det=%v err=%v", det, err)
	}
	if det.Router.Kernel != "6.12.112" {
		t.Fatalf("Kernel=%q, esperaba 6.12.112", det.Router.Kernel)
	}
	if det.Router.SecurityAdvisory == nil || !*det.Router.SecurityAdvisory {
		t.Fatal("SecurityAdvisory debería ser true")
	}
	if len(det.SecurityAdvisories) != 1 || det.SecurityAdvisories[0].ID != "CVE-2026-139281" {
		t.Fatalf("SecurityAdvisories=%+v, esperaba 1 aviso CVE-2026-139281", det.SecurityAdvisories)
	}

	// Kernel desconocido: sin avisos.
	l.lastPolled["r1"] = &routerPolled{cfg: cfg, sysInfo: &probe.SysInfo{Uptime: 100}}
	det2, err := l.GetRouterDetail(context.Background(), "r1")
	if err != nil || det2 == nil {
		t.Fatalf("detalle sin kernel: det=%v err=%v", det2, err)
	}
	if det2.Router.Kernel != "" || det2.Router.SecurityAdvisory != nil {
		t.Fatalf("kernel desconocido: Kernel=%q SecurityAdvisory=%v", det2.Router.Kernel, det2.Router.SecurityAdvisory)
	}
	if len(det2.SecurityAdvisories) != 0 {
		t.Fatalf("SecurityAdvisories=%+v, esperaba vacío", det2.SecurityAdvisories)
	}
}
