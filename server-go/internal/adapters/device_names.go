package adapters

import "strings"

// device_names.go — candidatos de nombre de un cliente (#2163 fase 2).
//
// La seleccion de nombre es implicita: el server resuelve un nombre y guarda
// la fuente que lo produjo (fase 1, #2177). Antes de ofrecer una preferencia
// global o una eleccion por cliente hace falta lo contrario de un nombre: la
// lista de TODO lo que cada fuente propone. Eso es lo que expone este fichero,
// sin tocar la seleccion.

// NameCandidate: una fuente de nombre y lo que propone para este cliente.
type NameCandidate struct {
	Source string `json:"source"` // dhcp | reservation | glinet | known_mac | manual | mdns | rdns
	Value  string `json:"value"`
}

// nameEvidence agrupa lo que cada fuente propone, ya resuelto por el
// llamante. Vacio = esa fuente no tiene nada que decir de este cliente.
type nameEvidence struct {
	Manual      string
	KnownMAC    string
	Reservation string
	DHCP        string
	GLinet      string
	MDNS        string
	RDNS        string
}

// nameCandidateOrder es la precedencia con la que el server elige hoy, de
// mas fuerte a mas debil. La lista que viaja al panel respeta este orden para
// que la primera fila sea, casi siempre, el nombre que se esta mostrando.
var nameCandidateOrder = []struct {
	source string
	value  func(nameEvidence) string
}{
	{"manual", func(e nameEvidence) string { return e.Manual }},
	{"known_mac", func(e nameEvidence) string { return e.KnownMAC }},
	{"reservation", func(e nameEvidence) string { return e.Reservation }},
	{"dhcp", func(e nameEvidence) string { return e.DHCP }},
	{"glinet", func(e nameEvidence) string { return e.GLinet }},
	{"mdns", func(e nameEvidence) string { return e.MDNS }},
	{"rdns", func(e nameEvidence) string { return e.RDNS }},
}

// nameCandidates devuelve las fuentes con algo que proponer, en orden de
// precedencia y sin repetir el mismo valor dos veces (un router que copia el
// hostname DHCP en la reserva no aporta dos nombres distintos). Una sola
// candidata no se emite: repetiria el campo nameSource sin anadir nada.
func nameCandidates(e nameEvidence) []NameCandidate {
	out := make([]NameCandidate, 0, len(nameCandidateOrder))
	seen := make(map[string]bool, len(nameCandidateOrder))
	for _, f := range nameCandidateOrder {
		v := f.value(e)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, NameCandidate{Source: f.source, Value: v})
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

// NameSources es la lista cerrada de fuentes que un cliente puede elegir a
// mano. El orden es el de precedencia por defecto.
var NameSources = []string{"manual", "known_mac", "reservation", "dhcp", "glinet", "mdns", "rdns"}

// ValidNameSource dice si la fuente forma parte del contrato.
func ValidNameSource(source string) bool {
	for _, s := range NameSources {
		if s == source {
			return true
		}
	}
	return false
}

// candidateValue devuelve lo que propone una fuente concreta, o vacío si esa
// fuente no tiene nada para este cliente. Es la pieza que usa la elección por
// cliente (#2163): el nombre elegido sale de la evidencia, no se inventa.
func candidateValue(e nameEvidence, source string) string {
	for _, f := range nameCandidateOrder {
		if f.source == source {
			return f.value(e)
		}
	}
	return ""
}

// PreferredNameSources ordena las fuentes no fijadas según la preferencia
// global (#2163). Vacío o desconocido no cambia nada: el cliente sigue con la
// precedencia de siempre.
func PreferredNameSources(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	out := make([]string, 0, len(NameSources))
	seen := map[string]bool{}
	for _, tok := range strings.Split(raw, ",") {
		s := strings.TrimSpace(tok)
		// "manual" y "known_mac" no entran: son nombres escritos por el
		// usuario y mandan siempre, no son candidatos a reordenar.
		if s == "" || s == "manual" || s == "known_mac" || seen[s] || !ValidNameSource(s) {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// preferredName devuelve el primer valor que proponen las fuentes en el orden
// pedido, con su fuente. Vacío cuando ninguna tiene nada.
func preferredName(e nameEvidence, order []string) (string, string) {
	for _, source := range order {
		if v := candidateValue(e, source); v != "" {
			return v, source
		}
	}
	return "", ""
}

// ReorderableNameSources son las fuentes que la preferencia global puede
// mover. Las fijadas (nombre manual y alias de MAC conocida) quedan fuera.
var ReorderableNameSources = []string{"reservation", "dhcp", "glinet", "mdns", "rdns"}
