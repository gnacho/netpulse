package adapters

import (
	"testing"

	"github.com/gnacho/netpulse/agent/probe"
)

// Un pusher externo puede mandar las MACs de su FDB en minúsculas. El alias de
// known_macs y los overrides manuales, guardados en forma canónica, se aplican
// igual: la búsqueda compara la MAC parseada, no la grafía recibida.
func TestBuildDevicesKnownMacAndOverrideIgnoreSpelling(t *testing.T) {
	const (
		pushed = "aa:bb:cc:00:10:20" // tal cual la manda el pusher
		stored = "AA:BB:CC:00:10:20" // forma canónica de la store
		ip     = "192.0.2.120"
	)
	tests := []struct {
		name         string
		aliasName    string
		overrideType string
		wantName     string
		wantType     string // vacío: no se comprueba (lo decide el clasificador)
		wantSource   string
	}{
		{
			name:       "alias de known_macs",
			aliasName:  "Impresora",
			wantName:   "Impresora",
			wantSource: "known_mac",
		},
		{
			name:         "tipo manual de device_overrides",
			overrideType: "impresora",
			wantName:     stored,
			wantType:     "impresora",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := openLiveTestDB(t)
			if tt.aliasName != "" {
				if _, err := d.Exec("INSERT INTO known_macs (mac, name, created_at) VALUES (?, ?, 1)", stored, tt.aliasName); err != nil {
					t.Fatalf("sembrar alias: %v", err)
				}
			}
			if tt.overrideType != "" {
				if _, err := d.Exec(`INSERT INTO device_overrides (mac, icon, name, device_type, banned_bands, created_at, updated_at)
					VALUES (?, '', '', ?, '', 1, 1)`, stored, tt.overrideType); err != nil {
					t.Fatalf("sembrar override: %v", err)
				}
			}
			cfg := RouterConfig{ID: "gateway", Host: "192.0.2.1", Name: "gw", IsGateway: true, AgentOnly: true}
			l := NewLive(nil, d, []RouterConfig{cfg}, nil)
			payload := &probe.Payload{
				Router: "gateway", Ts: 1, Version: "2.54.0",
				Data: probe.PayloadData{
					FDB: &probe.FDBData{MACs: map[string]string{pushed: "lan2"}},
					Arp: map[string]string{pushed: ip},
				},
			}

			devices := l.buildDevices(map[string]*routerPolled{"gateway": l.polledFromAgent(cfg, payload)}, "")
			if len(devices) != 1 {
				t.Fatalf("dispositivos = %+v, esperaba 1", devices)
			}
			got := devices[0]
			if got.Name != tt.wantName || got.NameSource != tt.wantSource {
				t.Errorf("name/source = %q/%q, esperaba %q/%q", got.Name, got.NameSource, tt.wantName, tt.wantSource)
			}
			if tt.wantType != "" && got.Type != tt.wantType {
				t.Errorf("type = %q, esperaba %q", got.Type, tt.wantType)
			}
		})
	}
}
