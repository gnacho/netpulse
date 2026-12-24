package adapters

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/alerts"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

// #2529: una alerta abierta antes de reiniciar el servidor tiene que poder
// cerrarse después. Cada `restartLive` sobre la misma BD es un arranque nuevo.
func restartDB(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func restartLive(d *db.DB) *Live {
	return NewLive(nil, d, []RouterConfig{{ID: "g", Host: "192.168.8.1", IsGateway: true}}, nil)
}

func wantOpen(t *testing.T, l *Live, id string, want bool) {
	t.Helper()
	if got := l.engine.Has(id); got != want {
		t.Fatalf("%s abierta=%v, esperaba %v", id, got, want)
	}
}

func TestRestartMemHeadroom(t *testing.T) {
	d := restartDB(t)
	const id = "alert-mem-headroom-r1"
	restartLive(d).evalMemHeadroom("r1", "R", 5, true)
	l := restartLive(d)
	wantOpen(t, l, id, true)
	// Recién arrancado, un sondeo sin el dato no prueba que se haya resuelto:
	// cerrarla aquí la volvería a notificar en el siguiente.
	l.evalMemHeadroom("r1", "R", 0, false)
	wantOpen(t, l, id, true)
	l.evalMemHeadroom("r1", "R", 60, true)
	wantOpen(t, l, id, false)
}

func TestRestartUnknownTarget(t *testing.T) {
	d := restartDB(t)
	const id = "alert-fw-target-unknown-r1"
	restartLive(d).evalFirmwareUnknownTarget("r1", "R", "99.99.9")
	l := restartLive(d)
	// Sin lista de releases todo target pasa por conocido: aún no se sabe.
	l.evalFirmwareUnknownTarget("r1", "R", "")
	wantOpen(t, l, id, true)
	l.fwReleases = []string{"25.12.1"}
	l.evalFirmwareUnknownTarget("r1", "R", "")
	wantOpen(t, l, id, false)
}

func TestRestartSeriesEOL(t *testing.T) {
	d := restartDB(t)
	const id = "alert-fw-series-eol-r1"
	rel := []string{"24.10.4", "23.05.6", "25.12.1"}
	l := restartLive(d)
	l.fwReleases = rel
	l.evalFirmwareSeriesEOL("r1", "R", "22.03.5")
	l = restartLive(d)
	l.fwReleases = rel
	wantOpen(t, l, id, true)
	l.evalFirmwareSeriesEOL("r1", "R", "25.12.1")
	wantOpen(t, l, id, false)
}

func TestRestartSnmpFailing(t *testing.T) {
	d := restartDB(t)
	cfg := RouterConfig{ID: "r1", Name: "R"}
	const id = "alert-snmp-failing-r1"
	l := restartLive(d)
	for i := 0; i < 50; i++ {
		l.recordSnmpFailure(cfg, errors.New("timeout"))
	}
	l = restartLive(d)
	wantOpen(t, l, id, true)
	l.recordSnmpSuccess(cfg)
	wantOpen(t, l, id, false)
}

func TestWanStallResolves(t *testing.T) {
	cfg := &RouterConfig{ID: "r1", Name: "R"}
	id := wanStallAlertID("r1", "down")
	z, b := 0.0, 100e6
	poll := func(rx, tx float64) *routerPolled { return &routerPolled{net: &NetDevBps{RxBps: &rx, TxBps: &tx}} }
	now := time.Now()
	for _, restart := range []bool{false, true} {
		d := restartDB(t)
		l := restartLive(d)
		for i := 0; i < 20; i++ {
			l.trackWanDirectionStall(cfg, poll(z, b), now.Add(time.Duration(i)*time.Hour))
		}
		wantOpen(t, l, id, true)
		if restart {
			l = restartLive(d)
			if w := l.wanStall["r1"]; w == nil || !w.open || w.dir != "down" {
				t.Fatalf("episodio no recuperado: %+v", w)
			}
		}
		l.trackWanDirectionStall(cfg, poll(b, b), now.Add(30*time.Hour))
		wantOpen(t, l, id, false)
	}
}

func TestRestartWeakSignal(t *testing.T) {
	d := restartDB(t)
	mac := macaddr.MustParse("A8:BB:CC:DD:EE:02")
	l := restartLive(d)
	if err := l.engine.SetConfig(map[string]string{"signal": "all"}); err != nil {
		t.Fatal(err)
	}
	// Fechas recientes: al arrancar se purga lo que pasa de la retención.
	curTs := time.Now().Add(-time.Hour).Unix()
	oldTs := curTs - 600
	old := fmt.Sprintf("alert-weak-A8:BB:CC:DD:EE:02-%d", oldTs*1000)
	cur := fmt.Sprintf("alert-weak-A8:BB:CC:DD:EE:02-%d", curTs*1000)
	// Dos episodios de la misma MAC: el rastro que dejaba cada reinicio.
	l.engine.EmitNoDedup(AlertEvent{ID: old, Ts: oldTs, Category: alerts.CatSignal, Severity: "warn", Title: "a"})
	l.engine.EmitNoDedup(AlertEvent{ID: cur, Ts: curTs, Category: alerts.CatSignal, Severity: "warn", Title: "b"})
	l.engine.EmitNoDedup(AlertEvent{ID: "alert-weak-A8:BB:CC:DD:EE:03-ok", Ts: curTs + 60, Category: alerts.CatSignal, Severity: "ok", Title: "c"})

	l = restartLive(d)
	wantOpen(t, l, old, false)
	wantOpen(t, l, cur, true)
	if len(l.weakStates) != 1 {
		t.Fatalf("un cierre no es un episodio abierto: %v", l.weakStates)
	}
	st := l.weakStates[mac]
	if st.OpenID != cur || st.OpenTs != curTs*1000 {
		t.Fatalf("episodio no recuperado: %+v", st)
	}
	bad, good := -85, -50
	if fire, _, _ := alerts.WeakSignalStep(&st, mac.String(), &bad, true, -70, 3, 3, time.Now().UnixMilli()); fire != "" {
		t.Fatalf("alerta duplicada tras reiniciar: %s", fire)
	}
	var resolve string
	for i := 0; i < 3; i++ {
		_, resolve, _ = alerts.WeakSignalStep(&st, mac.String(), &good, true, -70, 3, 3, time.Now().UnixMilli())
	}
	if resolve != cur {
		t.Fatalf("no pide cerrar el episodio anterior: %q", resolve)
	}
}

func TestRestartImpostor(t *testing.T) {
	d := restartDB(t)
	bssid := macaddr.MustParse("A8:BB:CC:DD:EE:02")
	const id = "alert-ssid-impostor-A8:BB:CC:DD:EE:02"
	restartLive(d).engine.Emit(AlertEvent{ID: id, Category: alerts.CatClients, Urgent: true, Severity: "critical", Title: "x"})
	l := restartLive(d)
	wantOpen(t, l, id, true)
	if err := l.ApproveImpostorBssid(bssid); err != nil {
		t.Fatal(err)
	}
	wantOpen(t, l, id, false)
}
