package adapters

import (
	"testing"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/config"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

// #2287: al reiniciar el servidor se reproduce el payload persistido antes de
// que llegue el push nuevo. Las muestras de la serie deben llevar el ts del
// payload (no el reloj del server), o el trafico del paron se comprime en
// pocos segundos y sale un pico de cientos de Gbps.
func TestPolledFromAgentPortSeriesUsesPayloadTS(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	defer d.Close()

	cfg := RouterConfig{ID: "patio", Host: "192.168.8.2", Name: "Patio"}
	base := int64(1_766_000_000)
	l := NewLive(&config.Config{}, d, []RouterConfig{cfg}, nil)
	l.polledFromAgent(cfg, ghostPayload(base, 1_000_000_000, 500_000_000))

	// Reinicio: otro Live sin lastObsTs. Se procesa el payload restaurado con
	// los mismos contadores viejos y después llega el push real 5 min despues.
	l2 := NewLive(&config.Config{}, d, []RouterConfig{cfg}, nil)
	l2.polledFromAgent(cfg, ghostPayload(base, 1_000_000_000, 500_000_000))
	// 375 MB rx y 75 MB tx en 300 s = 10 Mbps rx, 2 Mbps tx.
	l2.polledFromAgent(cfg, ghostPayload(base+300, 1_375_000_000, 575_000_000))

	pts, err := d.PortSeries.GetSeries("patio", "lan1", time.Unix(base-10, 0), time.Unix(base+310, 0), "raw")
	if err != nil {
		t.Fatalf("GetSeries: %v", err)
	}
	if len(pts) != 2 {
		t.Fatalf("points = %d, want 2: %+v", len(pts), pts)
	}
	if !pts[0].TS.Equal(time.Unix(base, 0)) || !pts[1].TS.Equal(time.Unix(base+300, 0)) {
		t.Fatalf("ts = [%v, %v], want payload ts", pts[0].TS, pts[1].TS)
	}
	if pts[1].RxBps != 10_000_000 || pts[1].TxBps != 2_000_000 {
		t.Fatalf("bps = (%.0f, %.0f), want (10000000, 2000000)", pts[1].RxBps, pts[1].TxBps)
	}
}
