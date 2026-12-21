package adapters

import (
	"context"
	"testing"
	"time"
)

// #2444: una unidad con cadencia propia reutiliza su último sondeo real
// mientras no le toca, sin abrir SSH. Es el mismo trato que #414 le da a SNMP,
// y existe porque hay equipos detrás de un enlace medido (5G con tope de
// 2 GB/mes) a los que no se puede sondear cada 30 s.
func TestPollDueReusesTheLastPollWithinTheInterval(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	l.now = time.Now
	cfg := RouterConfig{ID: "cpe", Host: "192.168.1.10", PollInterval: 1800}

	cached := &routerPolled{cfg: cfg, uptimeSec: 123, polledAt: time.Now().Add(-5 * time.Minute).UnixMilli()}
	l.lastPolled[cfg.ID] = cached

	last, due := l.pollDue(cfg)
	if due {
		t.Fatal("5 minutes into a 30 minute cadence the unit is not due")
	}
	if last != cached {
		t.Fatal("expected the cached routerPolled pointer, not a rebuild")
	}
}

func TestPollDueWhenTheIntervalHasElapsed(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	l.now = time.Now
	cfg := RouterConfig{ID: "cpe", Host: "192.168.1.10", PollInterval: 60}
	l.lastPolled[cfg.ID] = &routerPolled{cfg: cfg, polledAt: time.Now().Add(-90 * time.Second).UnixMilli()}

	if last, due := l.pollDue(cfg); !due || last != nil {
		t.Fatalf("90s into a 60s cadence the unit is due: due=%v last=%v", due, last)
	}
}

// Sin cadencia propia (0) la unidad sigue el ticker global: la puerta no puede
// tocar a nadie que no la haya pedido.
func TestPollDueIsTransparentWithoutAPerDeviceInterval(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	l.now = time.Now
	cfg := RouterConfig{ID: "rt1", Host: "192.168.1.1"}
	l.lastPolled[cfg.ID] = &routerPolled{cfg: cfg, polledAt: time.Now().UnixMilli()}

	if last, due := l.pollDue(cfg); !due || last != nil {
		t.Fatalf("interval 0 = follow the global ticker: due=%v last=%v", due, last)
	}
}

// La primera vez no hay nada que reutilizar: una unidad recién añadida se
// sondea ya, no dentro de media hora.
func TestPollDueOnTheFirstEverPoll(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	l.now = time.Now
	cfg := RouterConfig{ID: "cpe", Host: "192.168.1.10", PollInterval: 1800}

	if _, due := l.pollDue(cfg); !due {
		t.Fatal("a unit that has never been polled is due")
	}
	// Y con una entrada sin polledAt (snapshot de otra ruta) tampoco se espera.
	l.lastPolled[cfg.ID] = &routerPolled{cfg: cfg}
	if _, due := l.pollDue(cfg); !due {
		t.Fatal("a cached entry with no polledAt cannot date the cadence")
	}
}

// Un sondeo FALLIDO no aparca la unidad hasta el siguiente intervalo: lastPolled
// conserva el sondeo bueno anterior, cuyo polledAt ya es viejo, así que al tick
// siguiente le vuelve a tocar. Sin esto, un equipo con cadencia de 30 min que
// falla una vez se quedaría media hora sin reintento.
func TestAFailedPollDoesNotParkTheUnitUntilTheNextInterval(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	l.now = time.Now
	cfg := RouterConfig{ID: "cpe", Host: "192.168.1.10", PollInterval: 60}
	l.lastPolled[cfg.ID] = &routerPolled{cfg: cfg, polledAt: time.Now().Add(-61 * time.Second).UnixMilli()}

	if _, due := l.pollDue(cfg); !due {
		t.Fatal("due at 61s")
	}
	// El sondeo falla: nadie actualiza lastPolled. Debe seguir tocándole.
	if _, due := l.pollDue(cfg); !due {
		t.Fatal("a failed poll must not count as a poll")
	}
}

// #2444 sobre #414: la deduplicación de filas de métricas no puede seguir
// colgando de SnmpEnabled. Una unidad SSH cacheada repite el mismo snapshot, y
// persistirlo en cada tick inventa puntos que nadie midió y le enseña al
// baseline que ese valor repetido es la norma.
func TestCachedSSHPollDoesNotPersistASecondMetricsRow(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	cfg := RouterConfig{ID: "cpe", Host: "192.168.1.10", PollInterval: 1800}
	cpu := 7
	polledAt := time.Now().Add(-5 * time.Minute).UnixMilli()
	l.lastPolled[cfg.ID] = &routerPolled{cfg: cfg, cpu: cpu, hasCpu: true, polledAt: polledAt}

	first := l.GetMetricsRows(nil)
	if len(first) != 1 {
		t.Fatalf("the real poll persists one row, got %d", len(first))
	}
	second := l.GetMetricsRows(nil)
	if len(second) != 0 {
		t.Fatalf("the same snapshot must not be persisted twice, got %d rows", len(second))
	}

	// Un sondeo nuevo (polledAt distinto) sí vuelve a escribir.
	l.lastPolled[cfg.ID] = &routerPolled{cfg: cfg, cpu: cpu, hasCpu: true, polledAt: polledAt + 1800_000}
	if rows := l.GetMetricsRows(nil); len(rows) != 1 {
		t.Fatalf("a fresh poll persists again, got %d rows", len(rows))
	}
}

// Y la unidad normal, sin cadencia propia, sigue escribiendo una fila por tick:
// la generalización no puede dejar huecos en las series de la flota.
func TestANormallyPolledUnitStillPersistsEveryTick(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	cfg := RouterConfig{ID: "rt1", Host: "192.168.1.1"}
	cpu := 3
	for i := 0; i < 3; i++ {
		// Cada tick trae un sondeo real, con su propio polledAt.
		l.lastPolled[cfg.ID] = &routerPolled{
			cfg: cfg, cpu: cpu, hasCpu: true,
			polledAt: time.Now().Add(time.Duration(i) * 30 * time.Second).UnixMilli(),
		}
		if rows := l.GetMetricsRows(nil); len(rows) != 1 {
			t.Fatalf("tick %d persisted %d rows, want 1", i, len(rows))
		}
	}
}

// El gate tiene que estar CONECTADO a pollRouter, no solo existir: los tests de
// arriba llaman a pollDue directamente y pasarían igual con la puerta
// desconectada. Aquí se entra por donde entra el poller de verdad.
//
// La unidad no tiene cliente SSH ni agente registrado, así que si el gate no
// cortara, la ruta SSH seguiría adelante en vez de devolver el snapshot
// cacheado: eso es justo lo que no debe pasar en un enlace medido.
func TestPollRouterHonoursThePerDeviceInterval(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	l.now = time.Now
	cfg := RouterConfig{ID: "cpe", Host: "192.168.1.10", PollInterval: 1800}
	l.SetRouters([]RouterConfig{cfg})

	cached := &routerPolled{cfg: cfg, uptimeSec: 4242, polledAt: time.Now().Add(-2 * time.Minute).UnixMilli()}
	l.mu.Lock()
	l.lastPolled[cfg.ID] = cached
	l.mu.Unlock()

	p, err := l.pollRouter(context.Background(), cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p != cached {
		t.Fatalf("expected the cached snapshot, got %#v", p)
	}
}
