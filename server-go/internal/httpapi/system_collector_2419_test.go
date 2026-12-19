// system_collector_2419_test.go — #2419: el colector no tiene vía de
// actualización y nada reportaba su versión, así que una instalación se
// quedaba en el build con el que nació sin que nadie se enterara. Aquí se
// prueba la regla que decide si se avisa.
package httpapi

import "testing"

func TestCollectorStale2419(t *testing.T) {
	cases := []struct {
		name   string
		server string
		col    string
		want   bool
	}{
		// El caso que motiva la issue: colector de agosto, servidor de
		// diciembre, cincuenta versiones de diferencia y nadie avisando.
		{"colector cuatro meses atrás", "v2.59.0", "2.9.1", true},

		// Los dos formatos NO coinciden de serie: el servidor lleva "v" y el
		// colector el sufijo del commit que mete -X main.Version. Comparar con
		// == daría "desactualizado" en una pareja perfectamente al día, que es
		// el falso positivo que haría ignorar el aviso.
		{"misma versión con prefijo y sufijo distintos", "v2.59.0", "2.59.0+9ad87d0c", false},
		{"misma versión exacta", "2.59.0", "2.59.0", false},
		{"misma versión, servidor sin v y colector con v", "2.59.0", "v2.59.0", false},

		// Sin versión: la tabla meta no existe, o sea un colector anterior a
		// este cambio. Para el operador "no la dice" y "es vieja" son lo mismo.
		{"colector que no reporta versión", "v2.59.0", "", true},
		{"solo espacios cuenta como ausente", "v2.59.0", "   ", true},

		// Un colector compilado a mano por delante del servidor no es un
		// problema que haya que ir a resolver.
		{"colector por delante del servidor", "v2.59.0", "2.60.0", false},
		{"colector por delante en el parche", "v2.59.0", "2.59.1", false},
		{"colector por detrás en el parche", "v2.59.1", "2.59.0", true},
		{"colector por detrás en el mayor", "v3.0.0", "2.59.0", true},
		{"colector por delante en el mayor", "v2.59.0", "3.0.0", false},

		// 0.1.0 es lo que reporta un colector compilado sin -X main.Version,
		// trampa ya pisada en esta sesión: debe salir como desactualizado y no
		// como dato ausente.
		{"colector compilado sin -X main.Version", "v2.59.0", "0.1.0", true},

		// Versiones que no son tres números: no se puede ordenar, así que solo
		// la diferencia literal cuenta.
		{"versión no semver igual", "dev", "dev", false},
		{"versión no semver distinta", "v2.59.0", "dev", true},
		{"colector con cuatro componentes", "v2.59.0", "2.59.0.1", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := collectorStale(c.server, c.col); got != c.want {
				t.Fatalf("collectorStale(%q, %q) = %v, se esperaba %v", c.server, c.col, got, c.want)
			}
		})
	}
}

func TestNormalizeVersion2419(t *testing.T) {
	cases := map[string]string{
		"v2.59.0":            "2.59.0",
		"2.59.0+9ad87d0c":    "2.59.0",
		"v2.59.0+9ad87d0c":   "2.59.0",
		"2.59.0-rc1":         "2.59.0",
		"  v2.59.0  ":        "2.59.0",
		"2.59.0+build.1.2.3": "2.59.0",
	}
	for in, want := range cases {
		if got := normalizeVersion(in); got != want {
			t.Errorf("normalizeVersion(%q) = %q, se esperaba %q", in, got, want)
		}
	}
}
