package openwrtpkg

// Que el init declare una variable no significa que el agente la reciba. De eso
// va este fichero. La identidad entre esta copia y la de deploy/ ya la vigila
// TestEmbeddedFilesMatchDeploy.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// En OpenWrt los export de load_config no llegan al proceso: procd lanza el
// binario desde su propio entorno y solo ve lo que se le pasa en
// procd_set_param env (#1772). Así que cada variable que load_config exporta
// tiene que estar también en esa lista, y olvidarla no rompe nada visible: el
// agente arranca, reporta, y simplemente ignora esa parte de la configuración.
// Le pasó al intervalo del módem (#2408) mientras se escribía.
func TestInitPasaAProcdTodoLoQueExporta(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("files", "netpulse-agent.init"))
	if err != nil {
		t.Fatal(err)
	}
	init := string(b)

	i := strings.Index(init, "procd_set_param env")
	if i < 0 {
		t.Fatal("el init no pasa variables a procd")
	}
	// El bloque env acaba en la primera línea que no continúa con backslash.
	bloque := init[i:]
	if fin := strings.Index(bloque, "\"\n"); fin > 0 {
		for j := i; j < len(init); j++ {
			if init[j] == '\n' && (j == 0 || init[j-1] != '\\') {
				bloque = init[i:j]
				break
			}
		}
	}

	exportadas := regexp.MustCompile(`export (NETPULSE_[A-Z0-9_]+)=`).FindAllStringSubmatch(init, -1)
	if len(exportadas) < 5 {
		t.Fatalf("solo %d variables exportadas: el patrón dejó de casar", len(exportadas))
	}
	for _, m := range exportadas {
		if !strings.Contains(bloque, m[1]+"=") {
			t.Errorf("%s se exporta en load_config pero no se le pasa a procd: el agente la ignoraría", m[1])
		}
	}
	// Y la de #2408 en concreto, que es la que motivó el test.
	if !strings.Contains(bloque, "NETPULSE_MODEM_INTERVAL=") {
		t.Error("NETPULSE_MODEM_INTERVAL no llega al proceso")
	}
}
