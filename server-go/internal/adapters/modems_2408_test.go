package adapters

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

func modemPayload(ts int64, modems ...probe.Modem) *probe.Payload {
	return &probe.Payload{Router: "cpe", Ts: ts, Data: probe.PayloadData{Modems: modems}}
}

// Un push sin sección conserva la última lectura con SU hora y no cuenta
// como muestra nueva; repetir el mismo payload tampoco.
func TestModemsAreKeptAndRecordedOnce(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	l := NewLive(nil, d, []RouterConfig{{ID: "cpe", Host: "192.0.2.1", Name: "cpe", IsGateway: true, AgentOnly: true}}, nil)
	now, rsrp := time.Now().Unix(), -94.0
	m := probe.Modem{Name: "wwmodem_auto", Serving: &probe.ServingCells{Lte: &probe.CellSignal{RsrpDbm: &rsrp}}}

	read := modemPayload(now-60, m)
	l.polledFromAgent(l.routers[0], read)
	l.polledFromAgent(l.routers[0], read)
	p := l.polledFromAgent(l.routers[0], modemPayload(now-30))
	if len(p.modems) != 1 || p.modemsAt != (now-60)*1000 {
		t.Fatalf("modems = %+v at %d, want the last reading at %d", p.modems, p.modemsAt, (now-60)*1000)
	}
	pts, _, err := d.ModemSeries.Series("cpe", "wwmodem_auto", time.Unix(now-3600, 0), time.Unix(now, 0))
	if err != nil || len(pts) != 1 {
		t.Fatalf("series = %+v, err = %v, want one point", pts, err)
	}
}

func TestCapModems(t *testing.T) {
	long := strings.Repeat("ñ", 500)
	in := []probe.Modem{{Name: ""}, {Name: long}, {Name: "a", Operator: long, Carriers: make([]probe.Carrier, 99)}}
	for i := 0; i < 20; i++ {
		in = append(in, probe.Modem{Name: "b"})
	}
	out := capModems(in)
	if len(out) != maxModems || out[0].Name != "a" || len([]rune(out[0].Operator)) != maxModemString || len(out[0].Carriers) != maxCarriers {
		t.Errorf("capped to %d, first %+v", len(out), out[0])
	}
	if in[2].Operator != long || len(in[2].Carriers) != 99 {
		t.Error("the payload was modified")
	}
	if capModems(nil) != nil {
		t.Error("no section must stay nil")
	}
}
