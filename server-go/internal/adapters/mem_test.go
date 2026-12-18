// mem_test.go — contraste de memUsagePct con mediciones reales (issue #513).
package adapters

import "testing"

func TestMemUsagePct(t *testing.T) {
	cases := []struct {
		name                                  string
		total, free, buff, cach, av, usedProc float64
		want                                  int
	}{
		{
			// Con usedProc (RSS de procesos) se usa ese valor directamente: es
			// lo que el usuario percibe como uso real (netgrip #279).
			name: "rt3 con usedProc rss", total: 414264, free: 57364, buff: 0, cach: 94136, av: 99684, usedProc: 78000, want: 19,
		},
		{
			// Sin usedProc pero con Cached (fórmula clásica) baja del 79% al 67%.
			name: "rt3 con cached", total: 414264, free: 45780, buff: 0, cach: 90464, av: 88088, want: 67,
		},
		{
			// Sin Cached (payload viejo/ubus): se mantiene el comportamiento
			// anterior basado en MemAvailable.
			name: "rt3 fallback available", total: 414264, free: 45780, buff: 0, cach: 0, av: 88088, want: 79,
		},
		{
			// rt4 AX6: 60% con la fórmula previa; la clásica baja.
			name: "rt4 con cached", total: 414264, free: 120000, buff: 0, cach: 48876, av: 165268, want: 59,
		},
		{
			// Sin available, cae a free+buffered.
			name: "sin available", total: 1000, free: 100, buff: 50, cach: 0, av: 0, want: 85,
		},
		{
			// usedProc mayor que total se ignora y cae a la fórmula clásica
			// (con Cached): used = total - free - buffered - cached.
			name: "usedProc invalido", total: 1000, free: 100, buff: 0, cach: 400, av: 0, usedProc: 5000, want: 50,
		},
		{name: "cached mayor que el resto", total: 100, free: 0, buff: 0, cach: 500, av: 0, want: 0},
		{name: "total cero", total: 0, free: 0, buff: 0, cach: 0, av: 0, want: 0},
	}
	for _, tc := range cases {
		got := memUsagePct(tc.total, tc.free, tc.buff, tc.cach, tc.av, tc.usedProc)
		if got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}

// TestMemHeadroomPct (#2407): señal de presión real de memoria
// (MemAvailable/total), aparte de memUsagePct (RSS-based). 0 o negativo en
// total/available es "no sabido" (known=false), no "cero de margen": el
// agente que no reporta available no debe leerse como "memoria agotada".
func TestMemHeadroomPct(t *testing.T) {
	cases := []struct {
		name         string
		total, avail float64
		wantPct      int
		wantKnown    bool
	}{
		{name: "openwrt-2-2 del reportero", total: 444652 * 1024, avail: 117048 * 1024, wantPct: 26, wantKnown: true},
		{name: "margen amplio", total: 1000, avail: 800, wantPct: 80, wantKnown: true},
		{name: "margen critico", total: 1000, avail: 50, wantPct: 5, wantKnown: true},
		{name: "sin available: no sabido", total: 1000, avail: 0, wantPct: 0, wantKnown: false},
		{name: "sin total: no sabido", total: 0, avail: 100, wantPct: 0, wantKnown: false},
		{name: "available mayor que total: tope 100", total: 100, avail: 500, wantPct: 100, wantKnown: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pct, known := memHeadroomPct(tc.total, tc.avail)
			if pct != tc.wantPct || known != tc.wantKnown {
				t.Errorf("memHeadroomPct(%v, %v) = %d, %v; esperaba %d, %v", tc.total, tc.avail, pct, known, tc.wantPct, tc.wantKnown)
			}
		})
	}
}
