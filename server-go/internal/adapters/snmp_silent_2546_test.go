package adapters

import (
	"net"
	"testing"
	"time"
)

// #2546: con SNMP como segunda fuente, tras tres fallos se deja de insistir en
// cada ronda, y se vuelve a probar a los cinco minutos.
func TestMergeSNMPSurfaceBacksOff(t *testing.T) {
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := c.LocalAddr().(*net.UDPAddr).Port
	_ = c.Close() // puerto cerrado: falla al momento, sin esperas
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	l := &Live{now: func() time.Time { return now }, snmpPollStats: map[string]*snmpPollStat{"sw": {ConsecFail: 5, failingOpen: true}}}
	cfg := RouterConfig{ID: "sw", Host: "127.0.0.1", SnmpEnabled: true, SnmpPort: port}
	for _, step := range []struct {
		after time.Duration
		fails int64
	}{{0, 6}, {time.Minute, 6}, {3 * time.Minute, 6}, {time.Minute, 7}} {
		now = now.Add(step.after)
		l.mergeSNMPSurface(cfg, &routerPolled{})
		if got := l.snmpPollStats["sw"].ConsecFail; got != step.fails {
			t.Fatalf("a los %v: %d fallos, esperaba %d", step.after, got, step.fails)
		}
	}
}
