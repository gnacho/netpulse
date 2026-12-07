// device_names_test.go — #2163 fase 2: candidatos de nombre de un cliente.
package adapters

import "testing"

// TestNameCandidatesOrdenYValores: la lista respeta la precedencia con la que
// el server elige hoy, y cada fuente aporta su valor.
func TestNameCandidatesOrdenYValores(t *testing.T) {
	got := nameCandidates(nameEvidence{
		Manual: "nas", KnownMAC: "synology-casa", Reservation: "nas-fija",
		DHCP: "diskstation", GLinet: "gl-nas", MDNS: "diskstation.local", RDNS: "nas.example.net",
	})
	want := []NameCandidate{
		{"manual", "nas"},
		{"known_mac", "synology-casa"},
		{"reservation", "nas-fija"},
		{"dhcp", "diskstation"},
		{"glinet", "gl-nas"},
		{"mdns", "diskstation.local"},
		{"rdns", "nas.example.net"},
	}
	if len(got) != len(want) {
		t.Fatalf("candidatos=%+v, esperaba %d", got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("candidato %d = %+v, esperaba %+v", i, got[i], want[i])
		}
	}
}

// Una reserva que copia el hostname DHCP no aporta un segundo nombre.
func TestNameCandidatesSinRepetirValor(t *testing.T) {
	got := nameCandidates(nameEvidence{Reservation: "lo-mismo", DHCP: "lo-mismo", MDNS: "otro.local"})
	if len(got) != 2 || got[0].Source != "reservation" || got[1].Source != "mdns" {
		t.Fatalf("candidatos=%+v, esperaba reservation y mdns", got)
	}
}

// Con una sola fuente (o ninguna) no viaja lista: repetiria nameSource.
func TestNameCandidatesUnaSolaFuenteNoEmite(t *testing.T) {
	if got := nameCandidates(nameEvidence{DHCP: "solo-uno"}); got != nil {
		t.Fatalf("un candidato no debe emitir lista: %+v", got)
	}
	if got := nameCandidates(nameEvidence{}); got != nil {
		t.Fatalf("sin evidencia no debe emitir lista: %+v", got)
	}
}

// #2163: la fuente elegida a mano para un cliente devuelve lo que esa fuente
// propone, y nada cuando no tiene evidencia.
func TestCandidateValuePorFuente(t *testing.T) {
	e := nameEvidence{DHCP: "diskstation", MDNS: "nas.local", RDNS: "nas.example.net"}
	if got := candidateValue(e, "mdns"); got != "nas.local" {
		t.Fatalf("mdns = %q", got)
	}
	if got := candidateValue(e, "reservation"); got != "" {
		t.Fatalf("una fuente sin evidencia debe devolver vacío, got %q", got)
	}
	if got := candidateValue(e, "inventada"); got != "" {
		t.Fatalf("fuente desconocida = %q, want vacío", got)
	}
	for _, s := range NameSources {
		if !ValidNameSource(s) {
			t.Fatalf("%s debería ser válida", s)
		}
	}
	if ValidNameSource("nope") {
		t.Fatal("una fuente fuera del contrato no puede ser válida")
	}
}

// #2163: la preferencia global reordena solo las fuentes que no son nombres
// escritos a mano, ignora lo desconocido y no repite.
func TestPreferredNameSources(t *testing.T) {
	got := PreferredNameSources("mdns, dhcp,manual,known_mac,mdns,nope,rdns")
	want := []string{"mdns", "dhcp", "rdns"}
	if len(got) != len(want) {
		t.Fatalf("orden = %v, esperaba %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("orden = %v, esperaba %v", got, want)
		}
	}
	if PreferredNameSources("  ") != nil {
		t.Fatal("vacío debe devolver nil (precedencia automática)")
	}
}

// La primera fuente del orden con algo que proponer gana, aunque la
// precedencia por defecto eligiera otra.
func TestPreferredName(t *testing.T) {
	e := nameEvidence{DHCP: "diskstation", MDNS: "nas.local"}
	if v, src := preferredName(e, []string{"mdns", "dhcp"}); v != "nas.local" || src != "mdns" {
		t.Fatalf("mdns primero = %q (%s)", v, src)
	}
	if v, src := preferredName(e, []string{"rdns", "dhcp", "mdns"}); v != "diskstation" || src != "dhcp" {
		t.Fatalf("con rdns vacío debe caer a dhcp: %q (%s)", v, src)
	}
	if v, _ := preferredName(e, []string{"glinet"}); v != "" {
		t.Fatalf("sin evidencia debe quedar vacío, got %q", v)
	}
}

// #2307: sin unidades GL.iNet la fuente no se ofrece, porque no puede aportar
// nada. Con una, aparece en su sitio del orden de fábrica.
func TestAvailableNameSources(t *testing.T) {
	got := AvailableNameSources(nil)
	want := []string{"reservation", "dhcp", "mdns", "rdns"}
	if len(got) != len(want) {
		t.Fatalf("sin GL.iNet = %v, esperaba %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sin GL.iNet = %v, esperaba %v", got, want)
		}
	}

	got = AvailableNameSources([]Router{{ID: "a", Type: "openwrt"}, {ID: "b", Type: "glinet"}})
	want = []string{"reservation", "dhcp", "glinet", "mdns", "rdns"}
	if len(got) != len(want) {
		t.Fatalf("con GL.iNet = %v, esperaba %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("con GL.iNet = %v, esperaba %v", got, want)
		}
	}
}

// #2307: la preferencia guardada es un orden parcial. Las fuentes que no
// menciona se añaden al final en el orden de fábrica, no se apagan.
func TestEffectiveNameOrder(t *testing.T) {
	if EffectiveNameOrder(nil) != nil {
		t.Fatal("sin preferencia debe devolver nil (precedencia automática)")
	}
	cases := []struct {
		stored []string
		want   []string
	}{
		{[]string{"mdns", "dhcp"}, []string{"mdns", "dhcp", "reservation", "glinet", "rdns"}},
		{[]string{"rdns"}, []string{"rdns", "reservation", "dhcp", "glinet", "mdns"}},
		{[]string{"dhcp", "nope", "dhcp"}, []string{"dhcp", "reservation", "glinet", "mdns", "rdns"}},
		{[]string{"reservation", "dhcp", "glinet", "mdns", "rdns"}, []string{"reservation", "dhcp", "glinet", "mdns", "rdns"}},
	}
	for _, c := range cases {
		got := EffectiveNameOrder(c.stored)
		if len(got) != len(c.want) {
			t.Fatalf("%v = %v, esperaba %v", c.stored, got, c.want)
		}
		for i := range c.want {
			if got[i] != c.want[i] {
				t.Fatalf("%v = %v, esperaba %v", c.stored, got, c.want)
			}
		}
	}
}

// #2307: guardar un orden sin GL.iNet y añadir el router después recupera la
// fuente sin tocar la preferencia. Ese es el criterio de aceptación.
func TestEffectiveNameOrderRevivesGlinet(t *testing.T) {
	order := EffectiveNameOrder([]string{"mdns", "dhcp"})
	if v, src := preferredName(nameEvidence{GLinet: "gl-nas"}, order); v != "gl-nas" || src != "glinet" {
		t.Fatalf("glinet debería seguir consultándose: %q (%s)", v, src)
	}
}
