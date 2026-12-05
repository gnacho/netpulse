package main

import (
	"testing"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/baselines"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

// #2299: el guardado de apagado tiene que correr antes de cerrar la BD. Si se
// invierte el orden, el INSERT falla en silencio y se pierde lo observado
// desde el último guardado por hora.
func TestFlushAndCloseSavesBeforeClosing(t *testing.T) {
	dir := t.TempDir()
	d, err := db.Open(dir)
	if err != nil {
		t.Fatalf("db: %v", err)
	}

	now := time.Now()
	s := baselines.NewStore(d)
	s.Observe("gw", baselines.MetricCPU, 50, now) // primer Observe: guarda
	s.Observe("gw", baselines.MetricRAM, 60, now) // dentro de la hora: no guarda

	flushAndClose(s, d)

	reopened, err := db.Open(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()

	snap := baselines.NewStore(reopened).Snapshot()
	if snap["gw"]["ram"] == nil {
		t.Fatal("the observation after the last hourly save was lost: Flush must run before Close")
	}
}
