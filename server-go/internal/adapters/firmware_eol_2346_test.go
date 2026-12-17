package adapters

import (
	"strings"
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/alerts"
)

// #2346: la serie soportada es la mayor X.Y con un release final; una serie
// nueva que solo existe en rc no cuenta, y una lista vacia o solo-rc significa
// "no se puede saber".
func TestSupportedOpenWrtSeries(t *testing.T) {
	cases := []struct {
		name     string
		releases []string
		want     string
		wantOK   bool
	}{
		{"normal", []string{"25.12.6", "25.12.0-rc1", "24.10.8", "23.05.5"}, "25.12", true},
		{"solo rc de la nueva: sigue la anterior", []string{"26.02.0-rc1", "25.12.6", "24.10.8"}, "25.12", true},
		{"desordenada", []string{"24.10.8", "25.12.6"}, "25.12", true},
		{"vacia", nil, "", false},
		{"solo rc", []string{"25.12.0-rc1"}, "", false},
		{"basura", []string{"snapshot", "fa"}, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := supportedOpenWrtSeries(c.releases)
			if got != c.want || ok != c.wantOK {
				t.Fatalf("supportedOpenWrtSeries(%v) = %q, %v; esperaba %q, %v", c.releases, got, ok, c.want, c.wantOK)
			}
		})
	}
}

func TestFirmwareSeries(t *testing.T) {
	cases := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"OpenWrt 24.10.8 r33051-abc", "24.10", true},
		{"24.10.8", "24.10", true},
		{"OpenWrt 25.12.0-rc1 r3-abc", "25.12", true},
		{"SNAPSHOT r34000", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := firmwareSeries(c.in)
		if got != c.want || ok != c.wantOK {
			t.Errorf("firmwareSeries(%q) = %q, %v; esperaba %q, %v", c.in, got, ok, c.want, c.wantOK)
		}
	}
}

// #2346: una unidad al dia de su target puede correr una serie sin parches.
// El aviso es un episodio por unidad, con su propio tipo (no "outdated") y
// se resuelve cuando la serie vuelve a estar soportada.
func TestBuildRouterFirmwareSeriesEOL(t *testing.T) {
	l := NewLive(nil, nil, []RouterConfig{{ID: "g", Host: "192.168.8.1", IsGateway: true}}, nil)
	l.SetFirmwareReleases([]string{"25.12.6", "25.12.0-rc1", "24.10.8", "23.05.5"}, 1)

	p := &routerPolled{
		cfg:   RouterConfig{ID: "r1", Name: "Salón", Host: "192.168.8.2", FirmwareTarget: "24.10.8"},
		board: boardWithDesc("OpenWrt 24.10.8 r33051-abc"),
	}
	r := l.buildRouter(p, nil)
	if r.FirmwareSeriesEOL != "24.10" {
		t.Fatalf("FirmwareSeriesEOL=%q, esperaba 24.10", r.FirmwareSeriesEOL)
	}
	if r.FirmwareOutdated {
		t.Fatalf("el target coincide: no debe marcarse FirmwareOutdated")
	}
	list := l.AlertsEngine().List()
	if len(list) != 1 {
		t.Fatalf("alertas=%d, esperaba 1", len(list))
	}
	ev := list[0]
	if ev.ID != "alert-fw-series-eol-r1" || ev.Type != "firmware-series-eol" {
		t.Fatalf("alerta mal formada: %+v", ev)
	}
	if ev.Title != "Firmware series no longer supported" {
		t.Fatalf("Title=%q", ev.Title)
	}
	if !strings.Contains(ev.Description, "24.10") || !strings.Contains(ev.Description, "security fixes") {
		t.Fatalf("Description=%q", ev.Description)
	}
	if ev.Vars["series"] != "24.10" || ev.Vars["router"] != "Salón" {
		t.Fatalf("Vars=%v", ev.Vars)
	}
	if ev.Hint == "" || !strings.Contains(ev.Hint, "openwrt.org") {
		t.Fatalf("Hint=%q, esperaba enlace a OpenWrt", ev.Hint)
	}
	if ev.Category != "system" || ev.Urgent || ev.Severity != "warn" || ev.RouterID != "r1" {
		t.Fatalf("metadatos mal formados: %+v", ev)
	}

	// Re-sondear la misma condicion no re-firea el episodio.
	l.buildRouter(p, nil)
	if n := len(l.AlertsEngine().List()); n != 1 {
		t.Fatalf("alertas=%d tras re-sondar, esperaba 1 (episodio unico)", n)
	}

	// Una unidad en la serie soportada no alerta.
	p2 := &routerPolled{
		cfg:   RouterConfig{ID: "r2", Name: "Estudio", Host: "192.168.8.3"},
		board: boardWithDesc("OpenWrt 25.12.6 r33051-abc"),
	}
	if r2 := l.buildRouter(p2, nil); r2.FirmwareSeriesEOL != "" {
		t.Fatalf("25.12 no deberia estar sin soporte: %q", r2.FirmwareSeriesEOL)
	}
	if n := len(l.AlertsEngine().List()); n != 1 {
		t.Fatalf("alertas=%d tras unidad soportada, esperaba 1", n)
	}

	// Si la lista deja de existir no se puede saber: no se emite ni se
	// resuelve, y se conserva lo que ya se sabia de la unidad.
	l.SetFirmwareReleases(nil, 0)
	if got := l.buildRouter(p, nil).FirmwareSeriesEOL; got != "24.10" {
		t.Fatalf("con lista vacia deberia conservar 24.10, obtuve %q", got)
	}
	if n := len(l.AlertsEngine().List()); n != 1 {
		t.Fatalf("alertas=%d con lista vacia, esperaba 1", n)
	}

	// Cuando la serie vuelve a estar soportada, el episodio se resuelve.
	l.SetFirmwareReleases([]string{"24.10.8"}, 2)
	if got := l.buildRouter(p, nil).FirmwareSeriesEOL; got != "" {
		t.Fatalf("con la serie soportada no deberia marcar nada, obtuve %q", got)
	}
	if n := len(l.AlertsEngine().List()); n != 0 {
		t.Fatalf("alertas=%d tras resolver, esperaba 0", n)
	}
}

// #2346: sin lista de releases (chequeo aun sin exito) no se afirma nada: ni
// badge ni alerta, nunca "bien".
func TestBuildRouterFirmwareSeriesEOLUnknownReleases(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	p := &routerPolled{
		cfg:   RouterConfig{ID: "r1", Name: "Salón", Host: "192.168.8.2"},
		board: boardWithDesc("OpenWrt 24.10.8 r33051-abc"),
	}
	if got := l.buildRouter(p, nil).FirmwareSeriesEOL; got != "" {
		t.Fatalf("sin lista no deberia marcar serie, obtuve %q", got)
	}
	if n := len(l.AlertsEngine().List()); n != 0 {
		t.Fatalf("alertas=%d, esperaba 0", n)
	}
}

// #2403: un switch gestionado no corre OpenWrt, aunque su firmware anuncie
// una version que parezca X.Y, y no debe marcarse ni alertar.
func TestBuildRouterFirmwareSeriesEOLIgnoresNonOpenWrtTypes(t *testing.T) {
	for _, typ := range []string{"managed-switch", "external"} {
		t.Run(typ, func(t *testing.T) {
			l := NewLive(nil, nil, nil, nil)
			l.SetFirmwareReleases([]string{"25.12.6", "24.10.8"}, 1)
			p := &routerPolled{
				cfg:   RouterConfig{ID: "sw1", Name: "Switch", Host: "192.168.8.9", Type: typ},
				board: boardWithDesc("OpenWrt 0.1"),
			}
			if got := l.buildRouter(p, nil).FirmwareSeriesEOL; got != "" {
				t.Fatalf("%s no deberia marcar serie OpenWrt, obtuve %q", typ, got)
			}
			if n := len(l.AlertsEngine().List()); n != 0 {
				t.Fatalf("alertas=%d, esperaba 0", n)
			}
		})
	}

	// Una unidad openwrt con esa misma version si tiene serie que vigilar.
	l := NewLive(nil, nil, nil, nil)
	l.SetFirmwareReleases([]string{"25.12.6", "24.10.8"}, 1)
	p := &routerPolled{
		cfg:   RouterConfig{ID: "r1", Name: "Router", Host: "192.168.8.2", Type: "openwrt"},
		board: boardWithDesc("OpenWrt 0.1"),
	}
	if got := l.buildRouter(p, nil).FirmwareSeriesEOL; got != "0.1" {
		t.Fatalf("openwrt con serie 0.1 deberia marcarse, obtuve %q", got)
	}
}

// #2403: si una unidad deja de ser OpenWrt, el episodio se resuelve aunque
// solo exista en el motor (persistido tras un reinicio).
func TestFirmwareSeriesEOLResolvesWhenTypeLeavesOpenWrt(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	l.SetFirmwareReleases([]string{"25.12.6"}, 1)
	p := &routerPolled{
		cfg:   RouterConfig{ID: "r1", Name: "Router", Host: "192.168.8.2", Type: "openwrt"},
		board: boardWithDesc("OpenWrt 0.1"),
	}
	if got := l.buildRouter(p, nil).FirmwareSeriesEOL; got != "0.1" {
		t.Fatalf("FirmwareSeriesEOL=%q, esperaba 0.1", got)
	}
	if !l.AlertsEngine().Has("alert-fw-series-eol-r1") {
		t.Fatalf("esperaba el episodio activo")
	}
	p.cfg.Type = "managed-switch"
	if got := l.buildRouter(p, nil).FirmwareSeriesEOL; got != "" {
		t.Fatalf("un managed-switch no deberia conservar la serie, obtuve %q", got)
	}
	if l.AlertsEngine().Has("alert-fw-series-eol-r1") {
		t.Fatalf("el episodio deberia haberse resuelto al dejar de ser OpenWrt")
	}

	// Reinicio: el mapa en memoria esta vacio, el episodio sigue en el motor.
	l2 := NewLive(nil, nil, nil, nil)
	l2.SetFirmwareReleases([]string{"25.12.6"}, 1)
	l2.AlertsEngine().Emit(AlertEvent{
		ID:       "alert-fw-series-eol-sw2",
		Category: alerts.CatSystem,
		Type:     alerts.HintFirmwareSeriesEOL,
		Severity: "warn",
		Title:    "Firmware series no longer supported",
		RouterID: "sw2",
	})
	if !l2.AlertsEngine().Has("alert-fw-series-eol-sw2") {
		t.Fatalf("el episodio persistido deberia estar en el motor")
	}
	p2 := &routerPolled{
		cfg:   RouterConfig{ID: "sw2", Name: "Switch", Host: "192.168.8.10", Type: "managed-switch"},
		board: boardWithDesc("OpenWrt 0.1"),
	}
	if got := l2.buildRouter(p2, nil).FirmwareSeriesEOL; got != "" {
		t.Fatalf("un managed-switch no deberia marcar serie, obtuve %q", got)
	}
	if l2.AlertsEngine().Has("alert-fw-series-eol-sw2") {
		t.Fatalf("el episodio persistido deberia resolverse en el siguiente poll")
	}
}

// #2346: unidades sin board (sondeo parcial o switch SNMP) no tienen serie
// OpenWrt que evaluar y no deben alertar.
func TestBuildRouterFirmwareSeriesEOLNoBoard(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	l.SetFirmwareReleases([]string{"25.12.6", "24.10.8"}, 1)
	p := &routerPolled{cfg: RouterConfig{ID: "sw1", Name: "Switch", Host: "192.168.8.9"}, snmpFirmware: "1.2.3"}
	if got := l.buildRouter(p, nil).FirmwareSeriesEOL; got != "" {
		t.Fatalf("un switch SNMP no deberia marcar serie OpenWrt, obtuve %q", got)
	}
	if n := len(l.AlertsEngine().List()); n != 0 {
		t.Fatalf("alertas=%d, esperaba 0", n)
	}
}
