package security

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Advisory es una CVE conocida cuyo fix se publica en series concretas del
// kernel Linux. El servidor compara el kernel que un router tiene en
// ejecución (leído de /proc/sys/kernel/osrelease por el agente) contra la
// primera release que corrige cada aviso, y la UI lo muestra en el detalle.
type Advisory struct {
	// ID es el identificador de la CVE, p. ej. "CVE-2026-139281".
	ID string `json:"id"`
	// Title es un resumen corto legible.
	Title string `json:"title"`
	// URL es el enlace al registro de la CVE.
	URL string `json:"url"`
	// Description es una explicación corta del fallo y su corrección.
	Description string `json:"description"`
	// Fixed mapea una serie del kernel ("6.12") a la primera release que
	// corrige la CVE ("6.12.119"). No forma parte de la respuesta JSON: solo
	// la usa el servidor para decidir si un kernel queda afectado.
	Fixed map[string]string `json:"-"`
}

// advisories es la lista estática de CVEs conocidas que afectan a kernels
// Linux que un router NetPulse puede ejecutar. Origen de la lista:
//
//	CVE-2026-139281: fallo en nf_conntrack_reasm.c (reensamblado de
//	fragmentos IPv6), corregido en 5.10.275, 5.15.226, 6.1.193, 6.6.163,
//	6.12.119, 6.18.65 y 7.3.6. Solo explotable si el router tiene una
//	dirección IPv6 global en la WAN.
var advisories = []Advisory{
	{
		ID:    "CVE-2026-139281",
		Title: "IPv6 fragment reassembly flaw in nf_conntrack_reasm.c",
		URL:   "https://nvd.nist.gov/vuln/detail/CVE-2026-139281",
		Description: "A flaw in the Linux kernel IPv6 fragment reassembly " +
			"(nf_conntrack_reasm.c). It applies only when the router has a " +
			"global IPv6 address on the WAN. Fixed in 5.10.275, 5.15.226, " +
			"6.1.193, 6.6.163, 6.12.119, 6.18.65 and 7.3.6.",
		Fixed: map[string]string{
			"5.10": "5.10.275",
			"5.15": "5.15.226",
			"6.1":  "6.1.193",
			"6.6":  "6.6.163",
			"6.12": "6.12.119",
			"6.18": "6.18.65",
			"7.3":  "7.3.6",
		},
	},
}

// kernelRe captura "major.minor.patch" al inicio de la cadena del kernel,
// tolerando sufijos como "-1", "+" o "-r1" (p. ej. "6.12.112-r1").
var kernelRe = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)`)

// AdvisoriesForKernel devuelve los avisos cuyo fix el kernel en ejecución aún
// NO ha alcanzado. Un kernel queda afectado cuando su serie casa con una
// entrada de Fixed y su versión de parche es estrictamente inferior a la
// release que corrige la CVE. Un kernel vacío o no parseable devuelve ningún
// aviso (nunca se inventa uno).
func AdvisoriesForKernel(kernel string) []Advisory {
	series, patch, ok := parseKernel(kernel)
	if !ok {
		return nil
	}
	var out []Advisory
	for _, a := range advisories {
		fixed, found := a.Fixed[series]
		if !found {
			continue
		}
		fixedPatch, ok := parsePatch(fixed)
		if ok && patch < fixedPatch {
			out = append(out, a)
		}
	}
	return out
}

// parseKernel extrae la serie ("major.minor") y el parche de una cadena de
// versión de kernel. Devuelve ok=false si la cadena no empieza por una terna
// numérica major.minor.patch.
func parseKernel(s string) (series string, patch int, ok bool) {
	m := kernelRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", 0, false
	}
	major, err1 := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	pat, err3 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil || err3 != nil {
		return "", 0, false
	}
	return fmt.Sprintf("%d.%d", major, minor), pat, true
}

// parsePatch devuelve el componente de parche de una release "major.minor.patch".
func parsePatch(s string) (int, bool) {
	m := kernelRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	pat, err := strconv.Atoi(m[3])
	if err != nil {
		return 0, false
	}
	return pat, true
}
