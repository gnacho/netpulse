// alerts_test.go — tests del motor (SPEC-ALERTAS §2-4): defaults, validación,
// política de notificación none/urgent/all (#1413: la ingesta ya no se
// filtra), dedup 5 min, cap 100, read-state (FIFO 200, persistencia kv) y
// hook Notifier.
package alerts

import (
	"fmt"
	"testing"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/db"
)

func ev(id, cat string, urgent bool) AlertEvent {
	return AlertEvent{ID: id, Category: cat, Urgent: urgent, Severity: "warn",
		Title: "t-" + id, RouterID: "r1"}
}

func TestDefaultConfig(t *testing.T) {
	e := New(nil, nil)
	cfg := e.Config()
	want := DefaultConfig()
	if len(cfg) != 6 {
		t.Fatalf("config: %d claves, esperaba 6", len(cfg))
	}
	for _, cat := range Categories {
		if cfg[cat] != want[cat] {
			t.Fatalf("default %s: %q, esperaba %q", cat, cfg[cat], want[cat])
		}
	}
	// Defaults exactos del SPEC §2 (clients=all desde #196)
	if cfg[CatRouter] != "urgent" || cfg[CatInternet] != "urgent" ||
		cfg[CatClients] != "all" || cfg[CatSignal] != "none" ||
		cfg[CatVPN] != "none" || cfg[CatSystem] != "all" {
		t.Fatalf("defaults SPEC: %v", cfg)
	}
}

func TestSetConfigPartialAndValidation(t *testing.T) {
	e := New(nil, nil)
	if err := e.SetConfig(map[string]string{"vpn": "all"}); err != nil {
		t.Fatalf("SetConfig parcial: %v", err)
	}
	cfg := e.Config()
	if cfg["vpn"] != "all" {
		t.Fatalf("vpn: %q", cfg["vpn"])
	}
	// El resto sigue en defaults
	if cfg["router"] != "urgent" || cfg["signal"] != "none" {
		t.Fatalf("merge parcial rompió defaults: %v", cfg)
	}
	// Categoría desconocida → error
	if err := e.SetConfig(map[string]string{"wifi": "all"}); err == nil {
		t.Fatal("categoría desconocida debía fallar")
	}
	// Nivel inválido → error
	if err := e.SetConfig(map[string]string{"vpn": "todo"}); err == nil {
		t.Fatal("nivel inválido debía fallar")
	}
	// Y no deja la config a medias
	if e.Config()["vpn"] != "all" {
		t.Fatalf("config tras error: %v", e.Config())
	}
}

// TestEmitFiltering cubre la semántica de niveles: "none" oculta la categoría
// por completo (#1659: no entra al feed, no cuenta en la campana, no se
// persiste); "urgent" solo gobierna el Notifier (#1413) y "all" lo deja pasar
// todo.
func TestEmitFiltering(t *testing.T) {
	e := New(nil, nil)
	spy := &spyNotifier{}
	e.SetNotifier(spy)
	// none → no se guarda ni notifica (signal por defecto)
	if e.Emit(ev("s1", CatSignal, true)) {
		t.Fatal("signal:none no debía guardar el evento")
	}
	if got := len(e.List()); got != 0 {
		t.Fatalf("signal:none no debía aparecer en el feed, hay %d", got)
	}
	if got := e.UnreadCount(); got != 0 {
		t.Fatalf("signal:none no debía contar en la campana, hay %d", got)
	}
	if len(spy.got) != 0 {
		t.Fatalf("signal:none no debía notificar, notificó %d", len(spy.got))
	}
	// urgent → se guarda el no-urgente pero solo notifica el urgente (router)
	if !e.Emit(ev("r1", CatRouter, false)) {
		t.Fatal("router:urgent debía guardar el no-urgente")
	}
	if len(spy.got) != 0 {
		t.Fatalf("router:urgent no debía notificar el no-urgente, notificó %d", len(spy.got))
	}
	if !e.Emit(ev("r2", CatRouter, true)) {
		t.Fatal("router:urgent debía guardar el urgente")
	}
	if len(spy.got) != 1 || spy.got[0].ID != "r2" {
		t.Fatalf("router:urgent debía notificar solo el urgente: %+v", spy.got)
	}
	// all → guarda y notifica todo (clients=all desde #196, system por defecto)
	if !e.Emit(ev("c1", CatClients, false)) || !e.Emit(ev("c2", CatClients, true)) {
		t.Fatal("clients:all debía guardar todo")
	}
	if !e.Emit(ev("y1", CatSystem, false)) {
		t.Fatal("system:all debía aceptar no-urgente")
	}
	if len(spy.got) != 4 {
		t.Fatalf("notificados: %d, esperaba 4 (todo salvo signal:none y el no-urgente de router)", len(spy.got))
	}
	// #1659: el evento de signal:none no está en el feed (5 de 6 emitidos).
	if got := len(e.List()); got != 5 {
		t.Fatalf("lista: %d, esperaba 5 (signal:none se descarta)", got)
	}
	// Cambio de nivel a "all" hace visible y notificable la categoría
	if err := e.SetConfig(map[string]string{"signal": "all"}); err != nil {
		t.Fatal(err)
	}
	if !e.Emit(ev("s2", CatSignal, false)) {
		t.Fatal("signal:all debía guardar")
	}
	if len(spy.got) != 5 {
		t.Fatalf("signal:all debía notificar: %d notificados", len(spy.got))
	}
}

func TestEmitDefaultsFillTsAndTime(t *testing.T) {
	e := New(nil, nil)
	e.Emit(AlertEvent{ID: "a1", Category: CatSystem, Severity: "ok", Title: "x", RouterID: "r"})
	got := e.List()[0]
	if got.Ts == 0 || got.Time == "" {
		t.Fatalf("Ts/Time no rellenados: %+v", got)
	}
	if got.Read {
		t.Fatal("Read debe nacer false")
	}
}

func TestDedupWindow(t *testing.T) {
	e := New(nil, nil)
	now := time.Unix(1_700_000_000, 0)
	e.SetClock(func() time.Time { return now })
	base := AlertEvent{ID: "d1", Category: CatSystem, Severity: "ok", Title: "mismo", RouterID: "r1"}
	if !e.Emit(base) {
		t.Fatal("primer emit debía pasar")
	}
	// Mismo (category,title,routerId) dentro de 5 min → ignorado (aunque cambie el ID)
	dup := base
	dup.ID = "d2"
	if e.Emit(dup) {
		t.Fatal("dedup 5 min debía ignorar")
	}
	// Distinto routerId → otra clave, pasa
	other := base
	other.ID, other.RouterID = "d3", "r2"
	if !e.Emit(other) {
		t.Fatal("routerId distinto debía pasar")
	}
	// Tras la ventana → vuelve a pasar
	now = now.Add(DedupWindow + time.Second)
	dup.ID = "d4"
	if !e.Emit(dup) {
		t.Fatal("tras 5 min debía pasar de nuevo")
	}
}

func TestCap100(t *testing.T) {
	e := New(nil, nil)
	for i := 0; i < 105; i++ {
		e.Emit(AlertEvent{ID: fmt.Sprintf("e%d", i), Category: CatSystem,
			Severity: "ok", Title: fmt.Sprintf("t%d", i), RouterID: "r"})
	}
	list := e.List()
	if len(list) != MaxEvents {
		t.Fatalf("cap: %d, esperaba %d", len(list), MaxEvents)
	}
	if list[0].ID != "e104" {
		t.Fatalf("más reciente primero: %s", list[0].ID)
	}
}

func TestReadStateAndUnread(t *testing.T) {
	e := New(nil, nil)
	e.Emit(ev("a", CatSystem, false))
	e.Emit(ev("b", CatSystem, false))
	e.Emit(ev("c", CatSystem, false))
	if got := e.UnreadCount(); got != 3 {
		t.Fatalf("unread: %d, esperaba 3", got)
	}
	e.MarkRead("a", "b")
	if got := e.UnreadCount(); got != 1 {
		t.Fatalf("unread tras read: %d, esperaba 1", got)
	}
	for _, x := range e.List() {
		want := x.ID == "a" || x.ID == "b"
		if x.Read != want {
			t.Fatalf("Read de %s: %v, esperaba %v", x.ID, x.Read, want)
		}
	}
	e.MarkAllRead()
	if got := e.UnreadCount(); got != 0 {
		t.Fatalf("unread tras read-all: %d", got)
	}
}

func TestReadSetFIFOCap(t *testing.T) {
	e := New(nil, nil)
	ids := make([]string, 0, MaxReadIDs+10)
	for i := 0; i < MaxReadIDs+10; i++ {
		ids = append(ids, fmt.Sprintf("id%d", i))
	}
	e.MarkRead(ids...)
	if len(e.readOrd) != MaxReadIDs {
		t.Fatalf("readOrd: %d, esperaba %d", len(e.readOrd), MaxReadIDs)
	}
	if e.readSet["id0"] {
		t.Fatal("FIFO debía expulsar el más antiguo")
	}
	if !e.readSet["id209"] {
		t.Fatal("el más reciente debe seguir en el set")
	}
}

func TestPersistenceRoundtrip(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	defer d.Close()

	e := New(d, nil)
	if err := e.SetConfig(map[string]string{"vpn": "all", "signal": "urgent"}); err != nil {
		t.Fatal(err)
	}
	e.Emit(ev("p1", CatSystem, false))
	e.Emit(ev("p2", CatSystem, false))
	e.MarkRead("p1")

	// Motor nuevo sobre la misma DB: config y read-state sobreviven
	e2 := New(d, nil)
	cfg := e2.Config()
	if cfg["vpn"] != "all" || cfg["signal"] != "urgent" || cfg["router"] != "urgent" {
		t.Fatalf("config persistida: %v", cfg)
	}
	e2.Seed(ev("p1", CatSystem, false))
	e2.Seed(ev("p2", CatSystem, false))
	for _, x := range e2.List() {
		if (x.ID == "p1") != x.Read {
			t.Fatalf("read persistido de %s: %v", x.ID, x.Read)
		}
	}
	if got := e2.UnreadCount(); got != 1 {
		t.Fatalf("unread persistido: %d, esperaba 1", got)
	}
}

type spyNotifier struct{ got []AlertEvent }

func (s *spyNotifier) Notify(ev AlertEvent) { s.got = append(s.got, ev) }

// #874: el engine dispara el Notifier con TODO lo que pasa el filtro de
// config (salvo suprimidos); el filtro de URGENCIA vive en cada canal
// (urgencyGate en main), no aquí.
func TestNotifierAllPassingNotSuppressed(t *testing.T) {
	spy := &spyNotifier{}
	e := New(nil, spy)
	e.Emit(ev("n1", CatSystem, false)) // pasa, no urgente → notify (lo recorta el canal)
	e.Emit(ev("n2", CatSystem, true))  // pasa, urgente → notify
	e.Emit(ev("n3", CatSignal, true))  // signal:none → descartado, sin notify
	if len(spy.got) != 2 || spy.got[0].ID != "n1" || spy.got[1].ID != "n2" {
		t.Fatalf("notifier: %+v", spy.got)
	}
}

// Suprimidas (SuppressedBy != "") nunca disparan Notifier, urgente o no.
func TestNotifierSuppressedNeverNotifies(t *testing.T) {
	spy := &spyNotifier{}
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := New(d, spy)
	// Sin grafo de supresión no hay SuppressedBy: se inyecta directo.
	evSup := ev("s1", CatRouter, true)
	evSup.SuppressedBy = "gateway"
	e.Emit(evSup)
	e.EmitOrUpdate(ev("s2", CatRouter, true))
	if len(spy.got) != 1 || spy.got[0].ID != "s2" {
		t.Fatalf("notifier: %+v", spy.got)
	}
}

func TestSeedSkipsConfigButKeepsDedup(t *testing.T) {
	e := New(nil, nil)
	// Seed ignora el filtro de nivel al insertar — historia del demo (SPEC §5)
	if !e.Seed(ev("h1", CatVPN, false)) {
		t.Fatal("Seed debía guardar pese a vpn:none")
	}
	if e.Seed(AlertEvent{ID: "h2", Category: CatVPN, Title: "t-h1", RouterID: "r1"}) {
		t.Fatal("Seed debía respetar dedup")
	}
	// #1659: los fixtures sembrados quedan exentos del nivel "none" del demo,
	// así que se sirven aunque vpn esté en "none".
	if got := len(e.List()); got != 1 {
		t.Fatalf("el fixture sembrado debía servirse, hay %d", got)
	}
}

// TestEmitOrUpdateReepisodeAfterRestart (#1094): una alerta leída en una
// sesión previa que se re-emite tras el arranque (p. ej. "Agent outdated"
// al reiniciar el server) vuelve a NO-leída: es un episodio nuevo y el
// humano debe verla. Un refresh del mismo episodio (Ts posterior al
// arranque, p. ej. port flapping) conserva su read.
func TestEmitOrUpdateReepisodeAfterRestart(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	// Sesión 1: la alerta se emite y el humano la marca leída.
	e1 := New(d, nil)
	if !e1.EmitOrUpdate(ev("r1", CatSystem, false)) {
		t.Fatal("insert sesión 1")
	}
	e1.MarkRead("r1")
	if !e1.List()[0].Read {
		t.Fatal("setup: r1 debería estar leída en la sesión 1")
	}

	// "Reinicio": engine nuevo sobre la MISMA bd (el log persiste read=1).
	// startedAt se adelanta para simular un arranque posterior de verdad:
	// todo el test ocurre dentro del mismo segundo unix.
	e2 := New(d, nil)
	e2.startedAt = time.Now().Add(2 * time.Second)
	if got := e2.List(); len(got) != 1 || !got[0].Read {
		t.Fatalf("restore: %+v", got)
	}
	// El agente vuelve a detectar la condición → re-emite (update).
	if !e2.EmitOrUpdate(ev("r1", CatSystem, false)) {
		t.Fatal("re-emisión tras reinicio")
	}
	if e2.List()[0].Read {
		t.Fatalf("episodio nuevo tras reinicio debe volver a no-leído: %+v", e2.List()[0])
	}

	// Mismo episodio en curso (refresh rápido): conserva el read.
	e2.startedAt = time.Now().Add(-2 * time.Second)
	e2.MarkRead("r1")
	e2b := ev("r2", CatSystem, false)
	if !e2.EmitOrUpdate(e2b) {
		t.Fatal("insert r2")
	}
	e2.MarkRead("r2")
	if !e2.EmitOrUpdate(ev("r2", CatSystem, false)) {
		t.Fatal("refresh del mismo episodio")
	}
	found := false
	for _, x := range e2.List() {
		if x.ID == "r2" {
			found = x.Read
		}
	}
	if !found {
		t.Fatal("refresh en curso debe conservar el read")
	}
}

// TestResolveForgetsRead (#1107): una alerta leída que se RESUELVE (episodio
// cerrado, p. ej. "Agent outdated" que desaparece al actualizar el agente)
// no debe dejar rastro en el read-set. Antes el kv readOrd conservaba el ID
// y List()/UnreadCount() derivan el read de ahí: al re-dispararse la misma
// condición con ID estable (otra actualización del server vuelve a dejar el
// agente desactualizado), el episodio nuevo heredaba el leído viejo y el
// humano no veía la alerta. Mismo criterio que Remove (#846).
func TestResolveForgetsRead(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	e1 := New(d, nil)
	if !e1.EmitOrUpdate(ev("agent-outdated-sw1", CatSystem, false)) {
		t.Fatal("insert episodio 1")
	}
	e1.MarkRead("agent-outdated-sw1")
	e1.Resolve("agent-outdated-sw1")

	// El agente se actualiza (episodio cerrado) y meses después otra
	// actualización del server vuelve a dejarlo desactualizado: mismo ID,
	// episodio nuevo.
	if !e1.EmitOrUpdate(ev("agent-outdated-sw1", CatSystem, false)) {
		t.Fatal("re-emisión tras Resolve")
	}
	if e1.List()[0].Read {
		t.Fatalf("episodio nuevo tras Resolve debe ser no-leído: %+v", e1.List()[0])
	}
	if e1.UnreadCount() != 1 {
		t.Fatalf("unread tras re-emisión: %d", e1.UnreadCount())
	}

	// El read purgado no revive tras un reinicio (kv readOrd limpio).
	e2 := New(d, nil)
	if got := e2.List(); len(got) != 1 || got[0].Read {
		t.Fatalf("el read resucitó tras reinicio: %+v", got)
	}
}

// TestEmitOrUpdateInsertNotificaConTs (#1074): la rama de INSERCIÓN de
// EmitOrUpdate notificaba la `ev` original sin el default de Ts que
// insertaLocked aplica a su copia local: el notifier recibía Ts=0 y los
// pushes (ntfy/Telegram) pintaban la hora estática 16:00:00 (epoch en
// UTC-8). El default debe aplicarse ANTES de Notify, como en Emit (#914).
func TestEmitOrUpdateInsertNotificaConTs(t *testing.T) {
	spy := &spyNotifier{}
	e := New(nil, spy)
	ev := ev("ou1", CatSystem, false)
	ev.Ts = 0
	if !e.EmitOrUpdate(ev) {
		t.Fatal("EmitOrUpdate insert debe pasar")
	}
	if len(spy.got) != 1 {
		t.Fatalf("notifier: %+v", spy.got)
	}
	if spy.got[0].Ts == 0 {
		t.Fatalf("el notifier recibió Ts=0: %+v", spy.got[0])
	}
}

// TestEmitOrUpdateUpdateSobreescribeTs (#1074): la rama de UPDATE sigue
// refrescando el timestamp a ahora (comportamiento previo, regresión).
func TestEmitOrUpdateUpdateSobreescribeTs(t *testing.T) {
	spy := &spyNotifier{}
	e := New(nil, spy)
	base := ev("ou2", CatSystem, false)
	base.Ts = 123
	if !e.EmitOrUpdate(base) {
		t.Fatal("primer EmitOrUpdate debe insertar")
	}
	upd := ev("ou2", CatSystem, false)
	upd.Ts = 0 // el emisor no fija Ts en la actualización
	if !e.EmitOrUpdate(upd) {
		t.Fatal("segundo EmitOrUpdate debe actualizar")
	}
	if len(spy.got) != 2 {
		t.Fatalf("notifier: %+v", spy.got)
	}
	if spy.got[1].Ts <= 123 {
		t.Fatalf("el update debe refrescar Ts a ahora: %+v", spy.got[1])
	}
}

// TestEmitOrUpdateConsolida (#271): re-emitir con el MISMO ID actualiza la
// alerta existente (ts nuevo, al frente, sin duplicar) en vez de insertar.
func TestEmitOrUpdateConsolida(t *testing.T) {
	e := New(nil, nil)
	now := time.Unix(1_700_000_000, 0)
	e.SetClock(func() time.Time { return now })

	base := AlertEvent{ID: "fail-patio-1", Category: CatSystem, Severity: "warn",
		Title: "Auto-rearm without recovery on patio", Description: "intento 1",
		RouterID: "patio"}
	if !e.EmitOrUpdate(base) {
		t.Fatal("primer emit debía pasar")
	}
	// Mismo ID, descripción nueva: debe actualizar, no duplicar.
	now = now.Add(10 * time.Minute) // fuera del dedup, pero consolidación por ID
	upd := base
	upd.Description = "intento 2"
	upd.Urgent = true
	if !e.EmitOrUpdate(upd) {
		t.Fatal("update del mismo ID debía pasar")
	}
	list := e.List()
	if len(list) != 1 {
		t.Fatalf("consolidación: quiero 1 evento, hay %d", len(list))
	}
	if list[0].Description != "intento 2" {
		t.Fatalf("descripción no actualizada: %s", list[0].Description)
	}
	if list[0].Ts != now.Unix() {
		t.Fatalf("ts no refrescado: %d, esperaba %d", list[0].Ts, now.Unix())
	}
}

// TestEmitOrUpdateIDNuevoInserta (#271): un ID distinto con la misma clave de
// dedup dentro de la ventana se descarta (misma semántica que Emit).
func TestEmitOrUpdateIDNuevoInserta(t *testing.T) {
	e := New(nil, nil)
	now := time.Unix(1_700_000_000, 0)
	e.SetClock(func() time.Time { return now })
	base := AlertEvent{ID: "a1", Category: CatSystem, Severity: "warn",
		Title: "mismo", RouterID: "r1"}
	if !e.EmitOrUpdate(base) {
		t.Fatal("primer emit debía pasar")
	}
	// Mismo (cat,title,routerId) pero ID distinto dentro de 5 min → dedup.
	dup := base
	dup.ID = "a2"
	if e.EmitOrUpdate(dup) {
		t.Fatal("dedup 5 min debía ignorar el ID nuevo")
	}
	if got := len(e.List()); got != 1 {
		t.Fatalf("lista: %d, esperaba 1", got)
	}
}

// TestEmitOrUpdateConservaRead (#271): el update no resetea el read-state.
func TestEmitOrUpdateConservaRead(t *testing.T) {
	e := New(nil, nil)
	ev := ev("fail-x", CatSystem, false)
	if !e.EmitOrUpdate(ev) {
		t.Fatal("emit debía pasar")
	}
	e.MarkRead("fail-x")
	now := time.Now()
	e.SetClock(func() time.Time { return now.Add(time.Hour) })
	if !e.EmitOrUpdate(ev) {
		t.Fatal("update debía pasar")
	}
	for _, x := range e.List() {
		if !x.Read {
			t.Fatalf("Read debe conservarse tras el update: %+v", x)
		}
	}
}

// TestHintForMap (#310): the Hints map covers every slug and HintFor returns
// the suggestion or "" for unknown slugs.
func TestHintForMap(t *testing.T) {
	slugs := []string{
		HintAgentDown, HintGatewayUnrch, HintHighTemp, HintPortFlapping,
		HintDeviceOffline, HintUnknownDevice, HintFirmware, HintWanDown, HintWifiWeak,
	}
	for _, slug := range slugs {
		if got := HintFor(slug); got == "" {
			t.Fatalf("HintFor(%q) empty", slug)
		}
	}
	if got := HintFor("no-existe"); got != "" {
		t.Fatalf("HintFor(no-existe) = %q, want \"\"", got)
	}
}

// TestSilenceBlocksEmit (#329): silenced dedup key prevents new emissions.
func TestSilenceBlocksEmit(t *testing.T) {
	e := New(nil, nil)
	e.SetConfig(map[string]string{"router": LevelAll})

	// Emit an alert
	ok := e.Emit(ev("a1", "router", false))
	if !ok {
		t.Fatal("first emit should succeed")
	}

	// Silence it
	key := e.Silence("a1", time.Hour)
	if key == "" {
		t.Fatal("Silence should return the dedup key")
	}

	// Same alert should be blocked by silence (after dedup window)
	e.dedup = map[string]int64{} // clear dedup to isolate silence
	ok = e.Emit(ev("a1-dup", "router", false))
	// The new event has a different ID but same dedup key (cat|title|routerId)
	// Actually ev() generates Title="t-"+id, so dedup keys differ. Let me use same title.
	ev2 := AlertEvent{ID: "a2", Category: "router", Severity: "warn", Title: "t-a1", RouterID: "r1"}
	ok = e.Emit(ev2)
	if ok {
		t.Fatal("emit should be blocked by silence")
	}

	// Unsilence and try again
	e.Unsilence(key)
	ok = e.Emit(ev2)
	if !ok {
		t.Fatal("emit should succeed after unsilence")
	}
}

// TestSnoozeKeepsAlertVisible (#2185): posponer ya no oculta la alerta del
// feed; la marca como pospuesta y deja de contar como pendiente.
func TestSnoozeKeepsAlertVisible(t *testing.T) {
	fakeNow := time.Now()
	e := New(nil, nil)
	e.now = func() time.Time { return fakeNow }
	e.SetConfig(map[string]string{"router": LevelAll, "internet": LevelAll})

	e.Emit(ev("a1", "router", false))
	e.Emit(AlertEvent{ID: "b1", Category: "internet", Urgent: false, Severity: "warn", Title: "internet-down", RouterID: "r1"})

	if len(e.List()) != 2 {
		t.Fatalf("expected 2 alerts, got %d", len(e.List()))
	}
	if n := e.UnreadCount(); n != 2 {
		t.Fatalf("expected 2 unread, got %d", n)
	}

	e.Silence("a1", time.Hour)

	list := e.List()
	if len(list) != 2 {
		t.Fatalf("snoozing must keep the row in the feed, got %d", len(list))
	}
	var snoozed *AlertEvent
	for i := range list {
		if list[i].ID == "a1" {
			snoozed = &list[i]
		}
	}
	if snoozed == nil || !snoozed.Snoozed {
		t.Fatalf("a1 should be flagged as snoozed: %+v", snoozed)
	}
	if want := fakeNow.Add(time.Hour).Unix(); snoozed.SnoozedUntil != want {
		t.Fatalf("SnoozedUntil = %d, want %d", snoozed.SnoozedUntil, want)
	}
	if n := e.UnreadCount(); n != 1 {
		t.Fatalf("snoozed alerts must not count as pending, got %d", n)
	}
}

// TestSnoozeBlocksReEmission (#2185): mientras dure la posposicion el mismo
// incidente no vuelve a entrar (sin avisos ni escalado), pero la fila sigue.
func TestSnoozeBlocksReEmission(t *testing.T) {
	e := New(nil, nil)
	e.SetConfig(map[string]string{"router": LevelAll})

	if !e.Emit(ev("a1", "router", false)) {
		t.Fatal("first emit should succeed")
	}
	key := e.Silence("a1", time.Hour)
	if key == "" {
		t.Fatal("Silence should return the dedup key")
	}
	e.dedup = map[string]int64{} // aislar la posposicion del dedup
	dup := AlertEvent{ID: "a2", Category: "router", Severity: "warn", Title: "t-a1", RouterID: "r1"}
	if e.Emit(dup) {
		t.Fatal("emit should be blocked while snoozed")
	}
	if len(e.List()) != 1 {
		t.Fatalf("the original row must stay, got %d", len(e.List()))
	}
	e.Unsilence(key)
	if !e.Emit(dup) {
		t.Fatal("emit should succeed after unsnooze")
	}
}

// TestSnoozeExpiry (#2185): al expirar, la fila sigue y deja de estar
// marcada; el incidente puede volver a emitirse.
func TestSnoozeExpiry(t *testing.T) {
	fakeNow := time.Now()
	e := New(nil, nil)
	e.now = func() time.Time { return fakeNow }
	e.SetConfig(map[string]string{"router": LevelAll})

	e.Emit(ev("a1", "router", false))
	e.Silence("a1", time.Hour)

	if list := e.List(); len(list) != 1 || !list[0].Snoozed {
		t.Fatalf("alert should be snoozed and visible: %+v", list)
	}

	fakeNow = fakeNow.Add(2 * time.Hour)

	list := e.List()
	if len(list) != 1 {
		t.Fatalf("alert should still be listed after expiry, got %d", len(list))
	}
	if list[0].Snoozed || list[0].SnoozedUntil != 0 {
		t.Fatalf("expired snooze must clear the flag: %+v", list[0])
	}
}

// TestEmitOrUpdateSnoozeMutesUpdate: mientras dure la posposición, actualizar
// la alerta abierta no notifica; al expirar, vuelve a hacerlo.
func TestEmitOrUpdateSnoozeMutesUpdate(t *testing.T) {
	fakeNow := time.Now()
	n := &spyNotifier{}
	e := New(nil, n)
	e.now = func() time.Time { return fakeNow }

	a := ev("a1", CatSystem, false)
	e.EmitOrUpdate(a)
	e.Silence("a1", time.Hour)

	a.Description = "nueva"
	if !e.EmitOrUpdate(a) {
		t.Fatal("la alerta pospuesta debe actualizarse")
	}
	if list := e.List(); len(list) != 1 || list[0].Description != "nueva" || !list[0].Snoozed {
		t.Fatalf("esperaba una fila actualizada y pospuesta: %+v", list)
	}
	if len(n.got) != 1 {
		t.Fatalf("notificaciones=%d, esperaba solo la de apertura", len(n.got))
	}

	fakeNow = fakeNow.Add(2 * time.Hour)
	e.EmitOrUpdate(a)
	if len(n.got) != 2 {
		t.Fatalf("notificaciones=%d, esperaba 2 al expirar la posposición", len(n.got))
	}
}

// TestSnoozeForever (#2185): duration 0 = sin fecha; la fila sigue marcada.
func TestSnoozeForever(t *testing.T) {
	fakeNow := time.Now()
	e := New(nil, nil)
	e.now = func() time.Time { return fakeNow }
	e.SetConfig(map[string]string{"router": LevelAll})

	e.Emit(ev("a1", "router", false))
	e.Silence("a1", 0) // sin fecha

	fakeNow = fakeNow.Add(365 * 24 * time.Hour)

	list := e.List()
	if len(list) != 1 || !list[0].Snoozed {
		t.Fatalf("forever snooze must keep the row flagged: %+v", list)
	}
	if list[0].SnoozedUntil != 0 {
		t.Fatalf("forever snooze must not carry an expiry, got %d", list[0].SnoozedUntil)
	}
}

// TestSilencedReturnsMap (#329): Silenced() returns active silences.
func TestSilencedReturnsMap(t *testing.T) {
	e := New(nil, nil)
	e.SetConfig(map[string]string{"router": LevelAll})

	e.Emit(ev("a1", "router", false))
	e.Silence("a1", time.Hour)

	silenced := e.Silenced()
	if len(silenced) != 1 {
		t.Fatalf("expected 1 silence, got %d", len(silenced))
	}
	for key, expiry := range silenced {
		if key == "" {
			t.Fatal("silence key should not be empty")
		}
		if expiry == 0 {
			t.Fatal("non-forever silence should have non-zero expiry")
		}
	}
}

// #914: el Notifier debe recibir el evento con Ts/Time ya defaulted. Antes
// el default vivía solo en insertaLocked (copia local) y el notifier recibía
// Ts=0, que ntfy/Telegram pintaban como la hora estática 16:00:00.
func TestNotifierReceivesDefaultedTs(t *testing.T) {
	spy := &spyNotifier{}
	e := New(nil, spy)
	bare := AlertEvent{ID: "a1", Category: CatSystem, Severity: "warn", Title: "t"}
	e.Emit(bare)
	e.EmitNoDedup(bare)
	if len(spy.got) != 2 {
		t.Fatalf("notifier: %+v", spy.got)
	}
	for _, g := range spy.got {
		if g.Ts == 0 {
			t.Fatalf("notifier recibió Ts=0: %+v", g)
		}
		if g.Time == "" {
			t.Fatalf("notifier recibió Time vacío: %+v", g)
		}
	}
}
