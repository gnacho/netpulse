// dedup_id_2452_test.go - el feed no acumula copias del mismo ID (#2452).
//
// insertaLocked deduplicaba por Category|Title|RouterID en una ventana de 5
// min y luego apilaba sin mirar el ID, así que una condición que se re-dispara
// fuera de esa ventana dejaba dos entradas con el mismo id en el feed mientras
// alert_log, que hace upsert por id, guardaba una sola. Medido en producción:
// "total 58, ids distintos 57, 2x alert-snmp-failing-switch16".
package alerts

import (
	"fmt"
	"testing"
	"time"
)

// snmpFailing reproduce la alerta real que destapó el defecto: ID estable por
// router, emitida con Emit (no EmitOrUpdate) cada vez que el sondeo acumula 3
// fallos consecutivos.
func snmpFailing(router, desc string) AlertEvent {
	return AlertEvent{
		ID:          fmt.Sprintf("alert-snmp-failing-%s", router),
		Category:    CatSystem,
		Severity:    "warn",
		Title:       "SNMP polling failing on " + router,
		Description: desc,
		Type:        HintSnmpFailing,
		RouterID:    router,
	}
}

// feedCount: entradas del feed con ese ID.
func feedCount(e *Engine, id string) int {
	n := 0
	for _, ev := range e.List() {
		if ev.ID == id {
			n++
		}
	}
	return n
}

// 1. El caso de producción: dos episodios separados casi dos horas dejan UNA
// entrada, la del episodio nuevo, y el feed coincide con la tabla.
func TestReemitSameIDKeepsOneEntry(t *testing.T) {
	e := newPersistTestEngine(t, t.TempDir(), false)
	base := time.Date(2026, 12, 19, 20, 47, 0, 0, time.UTC)
	e.SetClock(func() time.Time { return base })

	if !e.Emit(snmpFailing("switch16", "primer episodio")) {
		t.Fatal("primera emisión descartada")
	}
	// 1 h 52 min, la separación real de los dos episodios medidos.
	e.SetClock(func() time.Time { return base.Add(112 * time.Minute) })
	if !e.Emit(snmpFailing("switch16", "segundo episodio")) {
		t.Fatal("segunda emisión descartada (fuera de la ventana de dedup)")
	}

	id := "alert-snmp-failing-switch16"
	if n := feedCount(e, id); n != 1 {
		t.Fatalf("feed: %d entradas con %s, esperado 1", n, id)
	}
	if n := alertLogCount(t, e, id); n != 1 {
		t.Fatalf("alert_log: %d filas con %s, esperado 1", n, id)
	}
	list := e.List()
	if list[0].ID != id {
		t.Fatalf("la re-emisión debe quedar al frente, feed[0]=%s", list[0].ID)
	}
	if list[0].Description != "segundo episodio" {
		t.Fatalf("se conservó la copia vieja: %q", list[0].Description)
	}
	if want := base.Add(112 * time.Minute).Unix(); list[0].Ts != want {
		t.Fatalf("ts=%d, esperado %d (el del episodio nuevo)", list[0].Ts, want)
	}
}

// 2. El feed y la tabla no divergen: antes el reinicio "arreglaba" el feed
// porque se reconstruye de alert_log, que nunca tuvo el duplicado.
func TestReemitFeedMatchesPersistedLog(t *testing.T) {
	dir := t.TempDir()
	e := newPersistTestEngine(t, dir, false)
	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	for i := range 5 {
		e.SetClock(func() time.Time { return base.Add(time.Duration(i) * 10 * time.Minute) })
		e.Emit(snmpFailing("switch16", fmt.Sprintf("episodio %d", i)))
	}
	before := len(e.List())
	if before != 1 {
		t.Fatalf("feed con %d entradas tras 5 episodios, esperado 1", before)
	}
	// Reinicio: el motor se rehidrata de alert_log.
	e2 := newPersistTestEngine(t, dir, false)
	if after := len(e2.List()); after != before {
		t.Fatalf("feed tras reinicio: %d, antes %d (divergen)", after, before)
	}
}

// 3. Una alerta que aletea no desaloja al resto del feed. Con MaxEvents=100 y
// la ventana de 5 min, 200 re-disparos llenaban el feed con copias de sí misma.
func TestFlappingAlertDoesNotEvictFeed(t *testing.T) {
	e := newPersistTestEngine(t, t.TempDir(), false)
	base := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	e.SetClock(func() time.Time { return base })
	for i := range 10 {
		e.Emit(AlertEvent{
			ID: fmt.Sprintf("alert-vecina-%d", i), Category: CatSystem, Severity: "info",
			Title: fmt.Sprintf("Vecina %d", i), Type: HintSnmpFailing, RouterID: "rt2",
		})
	}
	for i := range 200 {
		e.SetClock(func() time.Time { return base.Add(time.Duration(i+1) * 6 * time.Minute) })
		e.Emit(snmpFailing("switch16", fmt.Sprintf("aleteo %d", i)))
	}
	if n := feedCount(e, "alert-snmp-failing-switch16"); n != 1 {
		t.Fatalf("la alerta que aletea dejó %d copias, esperado 1", n)
	}
	for i := range 10 {
		if feedCount(e, fmt.Sprintf("alert-vecina-%d", i)) != 1 {
			t.Fatalf("la vecina %d fue desalojada del feed", i)
		}
	}
	if n := len(e.List()); n != 11 {
		t.Fatalf("feed con %d entradas, esperado 11 (10 vecinas + 1 alerta)", n)
	}
}

// 4. Un evento sin ID no colapsa contra otro sin ID: la condición mira el ID y
// el vacío no es una clave.
func TestEmptyIDsDoNotCollapse(t *testing.T) {
	e := newPersistTestEngine(t, t.TempDir(), false)
	base := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	e.SetClock(func() time.Time { return base })
	e.Emit(AlertEvent{Category: CatSystem, Severity: "info", Title: "sin id A", Type: HintSnmpFailing})
	e.SetClock(func() time.Time { return base.Add(10 * time.Minute) })
	e.Emit(AlertEvent{Category: CatSystem, Severity: "info", Title: "sin id B", Type: HintSnmpFailing})
	if n := len(e.List()); n != 2 {
		t.Fatalf("feed con %d entradas, esperado 2 (los eventos sin ID no colapsan)", n)
	}
}

// 5. El leído se sigue derivando de readSet por ID: una re-emisión no resucita
// como no leída por el camino nuevo (quien decide re-abrir es EmitOrUpdate,
// #1094, y esto no lo toca).
func TestReemitKeepsReadStateByID(t *testing.T) {
	e := newPersistTestEngine(t, t.TempDir(), false)
	base := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	e.SetClock(func() time.Time { return base })
	id := "alert-snmp-failing-switch16"
	e.Emit(snmpFailing("switch16", "primero"))
	e.MarkRead(id)
	if list := e.List(); len(list) != 1 || !list[0].Read {
		t.Fatalf("la alerta debería quedar leída: %+v", list)
	}
	e.SetClock(func() time.Time { return base.Add(30 * time.Minute) })
	e.Emit(snmpFailing("switch16", "segundo"))
	list := e.List()
	if len(list) != 1 {
		t.Fatalf("feed con %d entradas, esperado 1", len(list))
	}
	if !list[0].Read {
		t.Fatal("la re-emisión perdió el leído, que se deriva de readSet[ID]")
	}
}
