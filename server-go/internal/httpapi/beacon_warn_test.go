package httpapi

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/logonce"
)

// TestBeaconWarnsOncePerInvalidMAC: una entrada FDB y una MAC de puente que
// no son MAC se descartan y se avisan una sola vez por valor, aunque el
// switch repita el datagrama. Usar el mismo valor inválido en ambos sitios
// comprueba además que FDB y puente tienen claves separadas.
func TestBeaconWarnsOncePerInvalidMAC(t *testing.T) {
	var lines []string
	old := beaconWarn
	beaconWarn = logonce.NewWithLogf("[netpulse:beacon] ", func(f string, a ...any) {
		lines = append(lines, fmt.Sprintf(f, a...))
	})
	t.Cleanup(func() { beaconWarn = old })

	s, token := newBeaconTestServer(t)

	for i := 0; i < 3; i++ {
		s.ingestBeacon("127.0.0.1", []byte(fmt.Sprintf(
			`{"v":1,"seq":%d,"slug":"switch16","token":"%s","fdb":{"AABBCCDDEE01":"3","mala":"1"}}`,
			i*2+1, token)))
		s.ingestBeacon("127.0.0.1", []byte(fmt.Sprintf(
			`{"v":1,"seq":%d,"slug":"switch16","token":"%s","ports":[{"n":1,"l":3,"tx":1,"rx":2}],`+
				`"up":12345,"mac":"mala","fw":"v0.1.0-aac5ea2"}`,
			i*2+2, token)))
	}

	if len(lines) != 2 {
		t.Fatalf("avisos: %q (want uno por FDB y otro por la MAC del puente)", lines)
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, "[netpulse:beacon] ") {
			t.Fatalf("aviso sin prefijo esperado: %q", line)
		}
	}
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, `beacon.fdb router=switch16: ignoring invalid MAC "mala"`) ||
		!strings.Contains(joined, `beacon.bridge router=switch16: ignoring invalid MAC "mala"`) {
		t.Fatalf("avisos: %q", lines)
	}

	p, ok := s.agents.Fresh("switch16")
	if !ok || p == nil || p.Data.FDB == nil || p.Data.System == nil {
		t.Fatalf("payload guardado incompleto: ok=%v payload=%+v", ok, p)
	}
	if len(p.Data.FDB.MACs) != 1 || p.Data.FDB.MACs["AA:BB:CC:DD:EE:01"] != "3" {
		t.Fatalf("FDB.MACs = %+v (want solo la MAC válida)", p.Data.FDB.MACs)
	}
	if p.Data.System.BridgeMAC != "" {
		t.Fatalf("System.BridgeMAC = %q (want vacío)", p.Data.System.BridgeMAC)
	}
}
