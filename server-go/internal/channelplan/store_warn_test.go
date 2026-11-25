package channelplan

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/logonce"
)

// TestSaveScanWarnsOncePerInvalidBSSID comprueba que un BSSID no vacío que no
// normaliza se descarta y se avisa una sola vez por valor aunque el scan se
// repita; el BSSID vacío se descarta en silencio.
func TestSaveScanWarnsOncePerInvalidBSSID(t *testing.T) {
	var lines []string
	old := macWarn
	macWarn = logonce.NewWithLogf("[netpulse:channelplan] ", func(f string, a ...any) {
		lines = append(lines, fmt.Sprintf(f, a...))
	})
	t.Cleanup(func() { macWarn = old })

	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer d.Close()

	st := NewStore(d.DB)
	now := time.Now().Unix()
	for i := 0; i < 3; i++ {
		scans := []probe.ScanResult{
			{Iface: "wlan0", BSSID: "no-es-bssid", SSID: "invalido", Channel: 1, Freq: 2412, Signal: -65},
			{Iface: "wlan0", BSSID: "", SSID: "vacio", Channel: 6, Freq: 2437, Signal: -60},
			{Iface: "wlan0", BSSID: "02:00:00:00:00:01", SSID: "valido", Channel: 11, Freq: 2462, Signal: -55},
		}
		if err := st.SaveScan("ap1", now+int64(i), scans); err != nil {
			t.Fatalf("SaveScan %d: %v", i, err)
		}
	}

	if len(lines) != 1 || !strings.HasPrefix(lines[0], "[netpulse:channelplan] ") ||
		!strings.Contains(lines[0], `"no-es-bssid"`) {
		t.Fatalf("avisos = %q, esperaba uno solo con prefijo y valor crudo", lines)
	}

	got, err := st.RecentScans("ap1", time.Hour)
	if err != nil {
		t.Fatalf("RecentScans: %v", err)
	}
	if len(got) != 1 || got[0].BSSID != macaddr.MustParse("02:00:00:00:00:01") {
		t.Fatalf("scans guardados = %+v, esperaba solo 02:00:00:00:00:01", got)
	}
}
