package routerstore

import (
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/db"
)

// #2444: la cadencia de sondeo es un ajuste por unidad. Se guarda al crear,
// sobrevive a la lectura y se puede cambiar después. 0 significa "sigue la
// cadencia global" y es un valor válido, no un hueco.
func TestPollIntervalRoundTrip(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	defer d.Close()

	cfg, err := AddRouter(d.DB, AddInput{Name: "cpe", Host: "192.168.1.10", Type: "openwrt", PollInterval: 1800})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if cfg.PollInterval != 1800 {
		t.Fatalf("PollInterval al crear = %d, esperaba 1800", cfg.PollInterval)
	}

	listed := ListRouters(d.DB)
	if len(listed) != 1 || listed[0].PollInterval != 1800 {
		t.Fatalf("ListRouters devolvió %+v", listed)
	}

	v := 300
	upd, ok := UpdateRouter(d.DB, cfg.ID, UpdateInput{PollInterval: &v})
	if !ok {
		t.Fatal("UpdateRouter devolvió ok=false")
	}
	if upd.PollInterval != 300 {
		t.Fatalf("PollInterval tras update = %d, esperaba 300", upd.PollInterval)
	}

	// 0 = volver a la cadencia global. Tiene que guardarse como 0, no como un
	// default inventado: es la única forma de deshacer el ajuste.
	zero := 0
	upd, _ = UpdateRouter(d.DB, cfg.ID, UpdateInput{PollInterval: &zero})
	if upd.PollInterval != 0 {
		t.Fatalf("PollInterval tras reset = %d, esperaba 0", upd.PollInterval)
	}
}

// Una fila creada sin el ajuste sigue la cadencia global: el DEFAULT de la
// migración no puede meter a nadie en un intervalo propio por sorpresa.
func TestPollIntervalDefaultsToTheGlobalCadence(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	defer d.Close()

	cfg, err := AddRouter(d.DB, AddInput{Name: "rt1", Host: "192.168.1.1", Type: "openwrt"})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if cfg.PollInterval != 0 {
		t.Fatalf("PollInterval por defecto = %d, esperaba 0 (global)", cfg.PollInterval)
	}
	if listed := ListRouters(d.DB); len(listed) != 1 || listed[0].PollInterval != 0 {
		t.Fatalf("ListRouters devolvió %+v", listed)
	}
}

// #2444 añade una columna al SELECT posicional de ListRouters, y ahí un campo
// de más desplaza a todos los siguientes sin que falle nada: el Scan sigue
// casando tipos porque son todos enteros. Este test guarda valores DISTINTOS en
// los enteros vecinos para que un desplazamiento se vea como un valor cambiado
// de sitio y no como un cero inocente.
func TestNeighbouringIntegerColumnsDoNotShift(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	defer d.Close()

	cfg, err := AddRouter(d.DB, AddInput{
		Name: "cpe", Host: "192.168.1.10", Type: "openwrt",
		SnmpPollInterval: 120,
		AgentInterval:    90,
		PollInterval:     1800,
		SSHPort:          2222,
	})
	if err != nil {
		t.Fatalf("add: %v", err)
	}

	listed := ListRouters(d.DB)
	if len(listed) != 1 {
		t.Fatalf("esperaba 1 fila, hay %d", len(listed))
	}
	got := listed[0]
	for _, c := range []struct {
		campo string
		got   int
		want  int
	}{
		{"SnmpPollInterval", got.SnmpPollInterval, 120},
		{"AgentInterval", got.AgentInterval, 90},
		{"PollInterval", got.PollInterval, 1800},
		{"SSHPort", got.SSHPort, 2222},
	} {
		if c.got != c.want {
			t.Errorf("%s = %d, esperaba %d (¿columnas desplazadas en el SELECT?)", c.campo, c.got, c.want)
		}
	}
	if got.Host != cfg.Host {
		t.Errorf("Host = %q, esperaba %q", got.Host, cfg.Host)
	}
}
