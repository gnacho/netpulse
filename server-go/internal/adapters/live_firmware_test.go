package adapters

import (
	"errors"
	"strings"
	"testing"

	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

// TestFirmwareCompare cubre la comparación pura (issues #241 y #1412): con
// versiones parseables compara componente a componente; si no, cae al
// Contains insensible a mayúsculas (resultado fwAmbiguous).
func TestFirmwareCompare(t *testing.T) {
	cases := []struct {
		name      string
		installed string
		target    string
		want      int
	}{
		{"sin target", "OpenWrt 23.05.5", "", fwMatch},
		{"target solo espacios", "OpenWrt 23.05.5", "   ", fwMatch},
		{"coincide exacto", "23.05.5", "23.05.5", fwMatch},
		{"coincide dentro de descripción", "OpenWrt 25.12.5 r33051-abc", "25.12.5", fwMatch},
		{"target más nuevo", "OpenWrt 25.12.5 r33051-abc", "25.12.6", fwNewer},
		{"target más viejo (downgrade)", "OpenWrt 25.12.5 r33051-abc", "25.12.4", fwOlder},
		{"salto de major", "OpenWrt 23.05.5 r20134-abc", "24.10.1", fwNewer},
		{"minor con patch", "OpenWrt 24.10.0", "24.10.1", fwNewer},
		{"target con major y minor", "OpenWrt 25.12.5", "25.13", fwNewer},
		{"instalado vacío", "", "24.10.1", fwAmbiguous},
		{"target con espacios alrededor", "OpenWrt 23.05.5", " 23.05.5 ", fwMatch},
		{"target no parseable legacy", "OpenWrt 23.05.5", "snapshot", fwAmbiguous},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := firmwareCompare(c.installed, c.target); got != c.want {
				t.Fatalf("firmwareCompare(%q, %q) = %d, esperaba %d", c.installed, c.target, got, c.want)
			}
		})
	}
}

// boardWithDesc construye un BoardInfo con la descripción de firmware dada.
func boardWithDesc(desc string) *BoardInfo {
	b := &BoardInfo{}
	b.Release.Description = desc
	return b
}

// TestBuildRouterFirmwareTarget cubre la integración en buildRouter: flag
// FirmwareOutdated, FirmwareTarget, penalización de salud y alerta CatSystem.
func TestBuildRouterFirmwareTarget(t *testing.T) {
	// Target no coincide → flag, health -5 y alerta no urgente.
	l := NewLive(nil, nil, []RouterConfig{
		{ID: "r1", Host: "192.168.8.1", IsGateway: true},
	}, nil)
	p := &routerPolled{
		cfg:   RouterConfig{ID: "r1", Name: "Salón", Host: "192.168.8.2", FirmwareTarget: "25.12.5"},
		board: boardWithDesc("OpenWrt 23.05.5 r20134-abc"),
	}
	r := l.buildRouter(p, nil)
	if !r.FirmwareOutdated {
		t.Fatalf("FirmwareOutdated debería ser true: %+v", r)
	}
	if r.FirmwareTarget != "25.12.5" {
		t.Fatalf("FirmwareTarget=%q, esperaba 25.12.5", r.FirmwareTarget)
	}
	if r.Firmware != "OpenWrt 23.05.5 r20134-abc" {
		t.Fatalf("Firmware=%q", r.Firmware)
	}
	if r.Health != 95 {
		t.Fatalf("Health=%d, esperaba 95 (100-5)", r.Health)
	}
	list := l.AlertsEngine().List()
	if len(list) != 1 {
		t.Fatalf("alertas=%d, esperaba 1", len(list))
	}
	ev := list[0]
	if ev.Category != "system" || ev.Urgent || ev.Severity != "warn" || ev.RouterID != "r1" {
		t.Fatalf("alerta mal formada: %+v", ev)
	}
	if ev.Title != "Firmware outdated" {
		t.Fatalf("Title=%q", ev.Title)
	}
	if !strings.Contains(ev.Description, "25.12.5") || !strings.Contains(ev.Description, "23.05.5") {
		t.Fatalf("Description=%q", ev.Description)
	}

	// Target coincide → sin flag, health intacto, sin alerta nueva.
	l2 := NewLive(nil, nil, []RouterConfig{{ID: "g", Host: "192.168.8.1", IsGateway: true}}, nil)
	p2 := &routerPolled{
		cfg:   RouterConfig{ID: "r2", Name: "Estudio", Host: "192.168.8.3", FirmwareTarget: "23.05.5"},
		board: boardWithDesc("OpenWrt 23.05.5 r20134-abc"),
	}
	r2 := l2.buildRouter(p2, nil)
	if r2.FirmwareOutdated {
		t.Fatalf("FirmwareOutdated no debería marcarse: %+v", r2)
	}
	if r2.FirmwareTarget != "23.05.5" {
		t.Fatalf("FirmwareTarget=%q", r2.FirmwareTarget)
	}
	if r2.Health != 100 {
		t.Fatalf("Health=%d, esperaba 100", r2.Health)
	}
	if n := len(l2.AlertsEngine().List()); n != 0 {
		t.Fatalf("alertas=%d, esperaba 0", n)
	}

	// Sin target → sin flag y sin alerta.
	l3 := NewLive(nil, nil, []RouterConfig{{ID: "g", Host: "192.168.8.1", IsGateway: true}}, nil)
	p3 := &routerPolled{
		cfg:   RouterConfig{ID: "r3", Name: "Patio", Host: "192.168.8.4"},
		board: boardWithDesc("OpenWrt 23.05.5"),
	}
	r3 := l3.buildRouter(p3, nil)
	if r3.FirmwareOutdated || r3.FirmwareTarget != "" {
		t.Fatalf("sin target no debería marcar nada: %+v", r3)
	}
	if n := len(l3.AlertsEngine().List()); n != 0 {
		t.Fatalf("alertas=%d, esperaba 0", n)
	}
}

// TestBuildRouterFirmwareDowngrade (#1412): un target MÁS VIEJO que lo
// instalado alerta con wording propio, NO marca FirmwareOutdated y NO
// penaliza la salud.
func TestBuildRouterFirmwareDowngrade(t *testing.T) {
	l := NewLive(nil, nil, []RouterConfig{{ID: "g", Host: "192.168.8.1", IsGateway: true}}, nil)
	p := &routerPolled{
		cfg:   RouterConfig{ID: "r5", Name: "Salón", Host: "192.168.8.2", FirmwareTarget: "25.12.4"},
		board: boardWithDesc("OpenWrt 25.12.5 r33051-abc"),
	}
	r := l.buildRouter(p, nil)
	if r.FirmwareOutdated {
		t.Fatalf("downgrade no debe marcar FirmwareOutdated: %+v", r)
	}
	if r.Health != 100 {
		t.Fatalf("Health=%d, esperaba 100 (el downgrade no penaliza como desactualizado)", r.Health)
	}
	list := l.AlertsEngine().List()
	if len(list) != 1 {
		t.Fatalf("alertas=%d, esperaba 1", len(list))
	}
	ev := list[0]
	if ev.Title != "Firmware downgrade target" || ev.Type != "firmware-downgrade-target" {
		t.Fatalf("alerta de downgrade mal formada: %+v", ev)
	}
	if !strings.Contains(ev.Description, "25.12.4") || !strings.Contains(ev.Description, "25.12.5") {
		t.Fatalf("Description=%q", ev.Description)
	}
}

// TestBuildRouterFirmwareOncePerUnit (#1411): la alerta de firmware es UN
// episodio por unidad. Re-sondar la misma condición no re-firea; cambiar la
// versión o el target actualiza la misma alerta; al coincidir se resuelve.
func TestBuildRouterFirmwareOncePerUnit(t *testing.T) {
	l := NewLive(nil, nil, []RouterConfig{{ID: "g", Host: "192.168.8.1", IsGateway: true}}, nil)
	p := &routerPolled{
		cfg:   RouterConfig{ID: "r6", Name: "Salón", Host: "192.168.8.2", FirmwareTarget: "25.12.6"},
		board: boardWithDesc("OpenWrt 25.12.5 r33051-abc"),
	}
	l.buildRouter(p, nil)
	l.buildRouter(p, nil) // mismo ciclo: sin re-fire
	list := l.AlertsEngine().List()
	if len(list) != 1 {
		t.Fatalf("alertas=%d tras re-sondar, esperaba 1 (episodio único)", len(list))
	}
	if list[0].ID != "alert-firmware-r6" {
		t.Fatalf("ID=%q, esperaba ID estable alert-firmware-r6", list[0].ID)
	}
	// Cambia el target: misma alerta actualizada en sitio, no una copia.
	p.cfg.FirmwareTarget = "25.13.0"
	l.buildRouter(p, nil)
	list = l.AlertsEngine().List()
	if len(list) != 1 || !strings.Contains(list[0].Description, "25.13.0") {
		t.Fatalf("tras cambio de target: %d alertas, %+v", len(list), list)
	}
	// Cambia la versión instalada: episodio nuevo en la misma alerta.
	p.board = boardWithDesc("OpenWrt 25.12.7 r33051-abc")
	l.buildRouter(p, nil)
	list = l.AlertsEngine().List()
	if len(list) != 1 || !strings.Contains(list[0].Description, "25.12.7") {
		t.Fatalf("tras cambio de versión: %d alertas, %+v", len(list), list)
	}
	// El firmware alcanza el target: la alerta se resuelve y sale del feed.
	p.cfg.FirmwareTarget = "25.12.7"
	l.buildRouter(p, nil)
	if n := len(l.AlertsEngine().List()); n != 0 {
		t.Fatalf("alertas=%d tras resolver, esperaba 0", n)
	}
	// Reincidencia (mismatch otra vez): el mismo ID vuelve a alertar.
	p.cfg.FirmwareTarget = "25.12.8"
	l.buildRouter(p, nil)
	list = l.AlertsEngine().List()
	if len(list) != 1 || list[0].ID != "alert-firmware-r6" {
		t.Fatalf("reincidencia: %d alertas, %+v", len(list), list)
	}
}

// countingNotifier cuenta las notificaciones: el número de alertas en la lista
// no delata un re-aviso, porque el ID estable se actualiza en sitio.
type countingNotifier struct{ n int }

func (c *countingNotifier) Notify(AlertEvent) { c.n++ }

// agentPush construye el push completo de un agente externo; available vacío
// = la unidad está al día.
func agentPush(installed, available string) *probe.Payload {
	p := &probe.Payload{Router: "ap1", Ts: 1, Version: "t", Kind: "external"}
	p.Data.System = &probe.SystemData{Board: boardWithDesc(installed), FirmwareAvailable: available}
	return p
}

// openFirmwareAlerts devuelve las alertas de firmware sin resolver.
func openFirmwareAlerts(l *Live) []AlertEvent {
	var open []AlertEvent
	for _, ev := range l.AlertsEngine().List() {
		if strings.HasPrefix(ev.ID, "alert-firmware-") && ev.ResolvedTs == 0 {
			open = append(open, ev)
		}
	}
	return open
}

// TestBuildRouterAgentFirmwareAvailable recorre la vida de la alerta que abre
// un agente externo al reportar una versión nueva: UN episodio por unidad, con
// esa versión como target.
func TestBuildRouterAgentFirmwareAvailable(t *testing.T) {
	cfg := RouterConfig{ID: "ap1", Name: "Salón", Host: "192.168.8.2", AgentOnly: true}
	l := NewLive(nil, nil, []RouterConfig{cfg}, nil)
	n := &countingNotifier{}
	l.AlertsEngine().SetNotifier(n)

	partial := &probe.Payload{Router: "ap1", Ts: 1, Version: "t", Kind: "external"}
	noBoard := &probe.Payload{Router: "ap1", Ts: 1, Version: "t", Kind: "external"}
	noBoard.Data.System = &probe.SystemData{FirmwareAvailable: "1.2.49"}

	// Los pasos son consecutivos: cada uno parte del estado del anterior.
	steps := []struct {
		name      string
		push      *probe.Payload
		installed string // "" = sin alerta abierta
		target    string
		notified  int // acumuladas
	}{
		{"abre con la versión disponible", agentPush("Vendor V1.2.47", "1.2.48"), "Vendor V1.2.47", "1.2.48", 1},
		{"no se repite", agentPush("Vendor V1.2.47", "1.2.48"), "Vendor V1.2.47", "1.2.48", 1},
		{"sale otra versión", agentPush("Vendor V1.2.47", "1.2.49"), "Vendor V1.2.47", "1.2.49", 2},
		{"un push sin sección system la conserva", partial, "Vendor V1.2.47", "1.2.49", 2},
		{"un push sin board la conserva", noBoard, "Vendor V1.2.47", "1.2.49", 2},
		{"actualización intermedia", agentPush("Vendor V1.2.48", "1.2.49"), "Vendor V1.2.48", "1.2.49", 3},
		{"al día: se resuelve", agentPush("Vendor V1.2.49", ""), "", "", 3},
		{"un push sin board no la abre", noBoard, "", "", 3},
	}
	for _, s := range steps {
		r := l.buildRouter(l.polledFromAgent(cfg, s.push), nil)
		if want := s.push.Data.System != nil && s.push.Data.System.FirmwareAvailable != ""; r.FirmwareOutdated != want {
			t.Fatalf("%s: FirmwareOutdated=%v, esperaba %v", s.name, r.FirmwareOutdated, want)
		}
		if n.n != s.notified {
			t.Fatalf("%s: notificaciones=%d, esperaba %d", s.name, n.n, s.notified)
		}
		open := openFirmwareAlerts(l)
		if s.installed == "" {
			if len(open) != 0 {
				t.Fatalf("%s: esperaba ninguna alerta abierta: %+v", s.name, open)
			}
			continue
		}
		if len(open) != 1 || open[0].ID != "alert-firmware-ap1" {
			t.Fatalf("%s: esperaba solo alert-firmware-ap1: %+v", s.name, open)
		}
		if v := open[0].Vars; v["firmware"] != s.installed || v["target"] != s.target {
			t.Fatalf("%s: vars=%v, esperaba firmware %q y target %q", s.name, v, s.installed, s.target)
		}
	}
}

// TestBuildRouterFirmwareResolvesAfterRestart: la unidad se actualiza con el
// servidor parado. La alerta solo existe en el log y debe cerrarse en el
// primer sondeo.
func TestBuildRouterFirmwareResolvesAfterRestart(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	cfg := RouterConfig{ID: "ap1", Name: "Salón", Host: "192.168.8.2", AgentOnly: true}

	before := NewLive(nil, d, []RouterConfig{cfg}, nil)
	before.buildRouter(before.polledFromAgent(cfg, agentPush("Vendor V1.2.47", "1.2.48")), nil)

	after := NewLive(nil, d, []RouterConfig{cfg}, nil)
	if open := openFirmwareAlerts(after); len(open) != 1 {
		t.Fatalf("la alerta no sobrevivió al reinicio: %+v", open)
	}
	after.buildRouter(after.polledFromAgent(cfg, agentPush("Vendor V1.2.48", "")), nil)
	if open := openFirmwareAlerts(after); len(open) != 0 {
		t.Fatalf("la alerta sigue abierta en una unidad al día: %+v", open)
	}
}

// TestBuildRouterFirmwareSnoozed: con la alerta pospuesta, ni una versión nueva
// ni un reinicio vuelven a notificarla, pero la fila sí se actualiza.
func TestBuildRouterFirmwareSnoozed(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	cfg := RouterConfig{ID: "ap1", Name: "Salón", Host: "192.168.8.2", AgentOnly: true}
	n := &countingNotifier{}
	start := func() *Live {
		l := NewLive(nil, d, []RouterConfig{cfg}, nil)
		l.AlertsEngine().SetNotifier(n)
		return l
	}
	push := func(l *Live, available string) {
		l.buildRouter(l.polledFromAgent(cfg, agentPush("Vendor V1.2.47", available)), nil)
	}
	check := func(step, target string, notified int) {
		t.Helper()
		if n.n != notified {
			t.Fatalf("%s: notificaciones=%d, esperaba %d", step, n.n, notified)
		}
		var stored string
		if err := d.QueryRow("SELECT json_extract(vars, '$.target') FROM alert_log WHERE id = 'alert-firmware-ap1'").Scan(&stored); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		if stored != target {
			t.Fatalf("%s: target=%q, esperaba %q", step, stored, target)
		}
	}

	l := start()
	push(l, "1.2.48")
	check("abre", "1.2.48", 1)
	key := l.AlertsEngine().Silence("alert-firmware-ap1", 0)
	push(l, "1.2.49")
	check("versión nueva pospuesta", "1.2.49", 1)

	l = start()
	push(l, "1.2.49")
	check("reinicio pospuesta", "1.2.49", 1)
	l.AlertsEngine().Unsilence(key)
	push(l, "1.2.50")
	check("versión nueva sin posponer", "1.2.50", 2)
}

// TestBuildRouterFirmwareUnknownTarget: con un target que no está entre los
// releases publicados, el aviso de configuración se notifica una sola vez y no
// deja abierta la alerta que abrió el agente.
func TestBuildRouterFirmwareUnknownTarget(t *testing.T) {
	cfg := RouterConfig{ID: "ap1", Name: "Salón", Host: "192.168.8.2", Type: "external", AgentOnly: true, FirmwareTarget: "1.2.48"}
	l := NewLive(nil, nil, []RouterConfig{cfg}, nil)
	l.SetFirmwareReleases([]string{"25.12.6"}, 1)
	n := &countingNotifier{}
	l.AlertsEngine().SetNotifier(n)

	l.buildRouter(l.polledFromAgent(cfg, agentPush("Vendor V1.2.47", "1.2.48")), nil)
	if open := openFirmwareAlerts(l); len(open) != 1 {
		t.Fatalf("esperaba la alerta del agente: %+v", open)
	}
	partial := &probe.Payload{Router: "ap1", Ts: 1, Version: "t", Kind: "external"}
	for i := 0; i < 3; i++ {
		l.buildRouter(l.polledFromAgent(cfg, agentPush("Vendor V1.2.48", "")), nil)
		l.buildRouter(l.polledFromAgent(cfg, partial), nil)
	}
	if open := openFirmwareAlerts(l); len(open) != 0 {
		t.Fatalf("la alerta del agente sigue abierta tras actualizar: %+v", open)
	}
	if !l.AlertsEngine().Has("alert-fw-target-unknown-ap1") {
		t.Fatal("falta el aviso de target desconocido")
	}
	if n.n != 2 {
		t.Fatalf("notificaciones=%d, esperaba 2 (una por aviso)", n.n)
	}
}

// TestBuildRouterFirmwareAlertRejected: si el motor descarta la alerta (aquí,
// por el dedup), el episodio no cuenta como abierto y se reintenta en el
// siguiente ciclo.
func TestBuildRouterFirmwareAlertRejected(t *testing.T) {
	l := NewLive(nil, nil, []RouterConfig{{ID: "g", Host: "192.168.8.1", IsGateway: true}}, nil)
	p := &routerPolled{
		cfg:               RouterConfig{ID: "ap2", Name: "Salón", Host: "192.168.8.2", AgentOnly: true},
		board:             boardWithDesc("Vendor V1.2.47"),
		firmwareAvailable: "1.2.48",
	}
	// La misma alerta con otro ID, como las que dejaba la versión anterior:
	// ocupa la ventana de dedup.
	const oldID = "alert-firmware-ap2-1"
	l.AlertsEngine().Emit(AlertEvent{ID: oldID, Category: "system", Severity: "warn",
		Title: "Firmware outdated", RouterID: "ap2"})
	l.buildRouter(p, nil)
	if list := l.AlertsEngine().List(); len(list) != 1 || list[0].ID != oldID {
		t.Fatalf("dentro de la ventana de dedup esperaba solo %s: %+v", oldID, list)
	}
	l.AlertsEngine().Resolve(oldID) // libera la ventana
	l.buildRouter(p, nil)
	if list := l.AlertsEngine().List(); len(list) != 1 || list[0].ID != "alert-firmware-ap2" {
		t.Fatalf("esperaba el episodio alert-firmware-ap2 tras el rechazo: %+v", list)
	}
}

// TestBuildRouterFirmwareTargetRemoved: quitar el target configurado cierra el
// episodio que abrió.
func TestBuildRouterFirmwareTargetRemoved(t *testing.T) {
	l := NewLive(nil, nil, []RouterConfig{{ID: "g", Host: "192.168.8.1", IsGateway: true}}, nil)
	p := &routerPolled{
		cfg:   RouterConfig{ID: "r7", Name: "Salón", Host: "192.168.8.2", FirmwareTarget: "25.12.6"},
		board: boardWithDesc("OpenWrt 25.12.5 r33051-abc"),
	}
	l.buildRouter(p, nil)
	if n := len(l.AlertsEngine().List()); n != 1 {
		t.Fatalf("alertas=%d, esperaba 1", n)
	}
	p.cfg.FirmwareTarget = ""
	l.buildRouter(p, nil)
	if n := len(l.AlertsEngine().List()); n != 0 {
		t.Fatalf("alertas=%d tras quitar el target, esperaba 0", n)
	}
}

// TestBuildRouterFirmwareSinBoard: target sin board (sin firmware leído) no
// debe marcar outdated ni emitir (evita falsos positivos en sondeo parcial).
func TestBuildRouterFirmwareSinBoard(t *testing.T) {
	l := NewLive(nil, nil, []RouterConfig{{ID: "g", Host: "192.168.8.1", IsGateway: true}}, nil)
	p := &routerPolled{
		cfg: RouterConfig{ID: "r4", Name: "Salón", Host: "192.168.8.2", FirmwareTarget: "25.12.5"},
	}
	r := l.buildRouter(p, nil)
	if r.FirmwareOutdated {
		t.Fatalf("sin board no debería marcar outdated: %+v", r)
	}
	if r.FirmwareTarget != "25.12.5" {
		t.Fatalf("FirmwareTarget debería reflejar el config aun sin board: %+v", r)
	}
	if n := len(l.AlertsEngine().List()); n != 0 {
		t.Fatalf("alertas=%d, esperaba 0", n)
	}
}

// Issue #257: un gateway detectado pero SIN acceso SSH (la clave del server
// no está autorizada) NO se muestra como "offline": status "unreachable" +
// accessMissing true (config issue, no power issue). Un fallo de conexión
// real (refused/timeout) sigue siendo "offline".
func TestBuildRouterAccessMissing(t *testing.T) {
	l := NewLive(nil, nil, []RouterConfig{{ID: "gw", Host: "192.168.8.1", IsGateway: true}}, nil)
	cfg := RouterConfig{ID: "gw", Host: "192.168.8.1", IsGateway: true}
	l.mu.Lock()
	l.lastErr["gw"] = errors.New("ssh 192.168.8.1: handshake failed: ssh: unable to authenticate, attempted methods [none publickey]")
	l.mu.Unlock()
	r := l.offlineRouter(cfg)
	if r.Status != "unreachable" || !r.AccessMissing {
		t.Fatalf("sin acceso: status=%q accessMissing=%v", r.Status, r.AccessMissing)
	}
	l.mu.Lock()
	l.lastErr["gw"] = errors.New("ssh 192.168.8.1: dial tcp 192.168.8.1:22: connect: connection refused")
	l.mu.Unlock()
	r = l.offlineRouter(cfg)
	if r.Status != "offline" || r.AccessMissing {
		t.Fatalf("caído real: status=%q accessMissing=%v", r.Status, r.AccessMissing)
	}
	l.mu.Lock()
	delete(l.lastErr, "gw")
	l.mu.Unlock()
	r = l.offlineRouter(cfg)
	if r.Status != "offline" {
		t.Fatalf("sin dato previo: status=%q", r.Status)
	}
}

func TestIsAccessError(t *testing.T) {
	for _, m := range []string{
		"ssh h: handshake failed: ssh: unable to authenticate, attempted methods [none publickey]",
		"ssh h: handshake failed: ssh: no supported methods remain",
		"ssh h: permission denied (publickey)",
	} {
		if !isAccessError(errors.New(m)) {
			t.Fatalf("debería ser access error: %q", m)
		}
	}
	for _, m := range []string{
		"ssh h: dial tcp h:22: connect: connection refused",
		"ssh h: timeout (5s)",
		"ssh h: Process exited with status 127",
		"",
	} {
		if isAccessError(errors.New(m)) {
			t.Fatalf("no debería ser access error: %q", m)
		}
	}
	if isAccessError(nil) {
		t.Fatal("nil no es access error")
	}
}
