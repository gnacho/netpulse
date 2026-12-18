package adapters

import "testing"

// #2407: señal de presión real de memoria (MemAvailable/total), aparte del
// ram RSS-based. El reportero mostró un router con ram=40% (RSS) pero solo
// 26% de MemAvailable/total: es ese segundo número el que debe penalizar la
// salud y disparar su propia alerta, no el primero.
func TestBuildRouterMemHeadroomHealthAndAlert(t *testing.T) {
	l := NewLive(nil, nil, []RouterConfig{{ID: "g", Host: "192.168.8.1", IsGateway: true}}, nil)

	p := &routerPolled{
		cfg: RouterConfig{ID: "r1", Name: "Salón", Host: "192.168.8.2"},
	}

	// Sin hasMemHeadroom (agente que no reporta available): ni penaliza ni
	// alerta, salud base 100.
	r := l.buildRouter(p, nil)
	if r.Health != 100 {
		t.Fatalf("Health=%d sin hasMemHeadroom, esperaba 100", r.Health)
	}
	if n := len(l.AlertsEngine().List()); n != 0 {
		t.Fatalf("alertas=%d sin hasMemHeadroom, esperaba 0", n)
	}

	// Banda warn (8-15%): penaliza -10 y abre la alerta warn, no urgente.
	p.hasMemHeadroom = true
	p.memHeadroom = 12
	r = l.buildRouter(p, nil)
	if r.Health != 90 {
		t.Fatalf("Health=%d en banda warn, esperaba 90", r.Health)
	}
	list := l.AlertsEngine().List()
	if len(list) != 1 {
		t.Fatalf("alertas=%d en banda warn, esperaba 1", len(list))
	}
	ev := list[0]
	if ev.ID != "alert-mem-headroom-r1" || ev.Type != "low-memory-headroom" {
		t.Fatalf("alerta mal formada: %+v", ev)
	}
	if ev.Severity != "warn" || ev.Urgent {
		t.Fatalf("metadatos de severidad mal formados: %+v", ev)
	}
	if ev.Vars["router"] != "Salón" || ev.Vars["headroomPct"] != "12" {
		t.Fatalf("Vars=%v", ev.Vars)
	}
	if ev.Hint == "" {
		t.Fatalf("Hint vacío, esperaba sugerencia")
	}

	// Repetir la misma banda no re-abre el episodio.
	l.buildRouter(p, nil)
	if n := len(l.AlertsEngine().List()); n != 1 {
		t.Fatalf("alertas=%d tras re-sondar en warn, esperaba 1 (episodio único)", n)
	}

	// Banda critical (<8%): penaliza -20 y la alerta pasa a critical/urgent,
	// mismo ID (se actualiza, no se duplica).
	p.memHeadroom = 5
	r = l.buildRouter(p, nil)
	if r.Health != 80 {
		t.Fatalf("Health=%d en banda critical, esperaba 80", r.Health)
	}
	list = l.AlertsEngine().List()
	if len(list) != 1 {
		t.Fatalf("alertas=%d en banda critical, esperaba 1 (mismo episodio)", len(list))
	}
	if list[0].Severity != "critical" || !list[0].Urgent {
		t.Fatalf("metadatos tras pasar a critical: %+v", list[0])
	}

	// Recuperado por encima del umbral warn: resuelve el episodio.
	p.memHeadroom = 40
	r = l.buildRouter(p, nil)
	if r.Health != 100 {
		t.Fatalf("Health=%d recuperado, esperaba 100", r.Health)
	}
	if n := len(l.AlertsEngine().List()); n != 0 {
		t.Fatalf("alertas=%d recuperado, esperaba 0", n)
	}

	// Vuelve a caer en critical y luego el agente deja de reportar
	// available (hasMemHeadroom=false): se resuelve igualmente, no se
	// sostiene una alerta sobre un dato que dejó de llegar.
	p.memHeadroom = 3
	l.buildRouter(p, nil)
	if n := len(l.AlertsEngine().List()); n != 1 {
		t.Fatalf("alertas=%d antes de perder el dato, esperaba 1", n)
	}
	p.hasMemHeadroom = false
	r = l.buildRouter(p, nil)
	if r.Health != 100 {
		t.Fatalf("Health=%d sin dato tras critical, esperaba 100 (no se penaliza lo desconocido)", r.Health)
	}
	if n := len(l.AlertsEngine().List()); n != 0 {
		t.Fatalf("alertas=%d sin dato tras critical, esperaba 0 (resuelta)", n)
	}
}
