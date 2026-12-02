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
