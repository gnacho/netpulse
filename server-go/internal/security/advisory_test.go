package security

import "testing"

func TestAdvisoriesForKernel(t *testing.T) {
	cases := []struct {
		name   string
		kernel string
		want   int // número de avisos que aplican
	}{
		{"6.12.112 afectado", "6.12.112", 1},
		{"6.12.119 corregido", "6.12.119", 0},
		{"6.12.200 posterior", "6.12.200", 0},
		{"5.10.274 afectado", "5.10.274", 1},
		{"5.10.275 corregido", "5.10.275", 0},
		{"6.1.193 corregido", "6.1.193", 0},
		{"6.1.192 afectado", "6.1.192", 1},
		{"6.6.163 corregido", "6.6.163", 0},
		{"6.18.64 afectado", "6.18.64", 1},
		{"7.3.5 afectado", "7.3.5", 1},
		{"vacío", "", 0},
		{"basura", "not-a-kernel", 0},
		{"sufijo -r1", "6.12.112-r1", 1},
		{"sufijo -1", "6.12.112-1", 1},
		{"sufijo +", "6.12.112+", 1},
		{"serie sin aviso", "6.9.5", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := AdvisoriesForKernel(tc.kernel)
			if len(got) != tc.want {
				t.Fatalf("AdvisoriesForKernel(%q) = %d avisos (%+v), esperaba %d", tc.kernel, len(got), got, tc.want)
			}
		})
	}
}
