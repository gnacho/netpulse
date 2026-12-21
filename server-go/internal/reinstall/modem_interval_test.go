package reinstall_test

// #2408: NETPULSE_MODEM_INTERVAL se pone a mano en el equipo que lleva la SIM,
// y "0" es la forma de decir "no gastes datos en leer el módem". Si una
// reinstalación lo borra, el equipo vuelve a la cadencia por defecto sin que
// nadie lo note hasta que llega la factura.
//
// El script ya conserva cualquier NETPULSE_* que no esté en su lista de
// exclusión, así que no hace falta tocarlo; lo que falta es una prueba de que
// esa lista sigue dejando pasar esta variable. Se comprueba ejecutando el
// filtro de verdad con sh en vez de buscar su texto, porque lo que importa es
// lo que el filtro hace y no cómo está escrito.

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/agentinstall"
)

func filtroDeVarsDeUsuario(t *testing.T) string {
	t.Helper()
	s := scriptForTest()
	re := regexp.MustCompile(`(?m)^\tUSER_VARS=\$\((.*)\) \|\| true$`)
	m := re.FindStringSubmatch(s)
	if m == nil {
		t.Fatal("no se encontró la línea USER_VARS en el script")
	}
	return m[1]
}

func TestReinstallConservaElIntervaloDelModem(t *testing.T) {
	filtro := filtroDeVarsDeUsuario(t)

	ruta := filepath.Join(t.TempDir(), "agent.conf")
	contenido := strings.Join([]string{
		"# netpulse-agent",
		"NETPULSE_SERVER=http://s:3000",
		"NETPULSE_SLUG=cpe-lte",
		"NETPULSE_TOKEN=" + strings.Repeat("ab", 32),
		"NETPULSE_SERVER_FP=cafe",
		// Lo que el dueño del CPE escribió a mano.
		"NETPULSE_MODEM_INTERVAL=0",
		"NETPULSE_INTERVAL=60",
		"",
	}, "\n")
	if err := os.WriteFile(ruta, []byte(contenido), 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := exec.Command("sh", "-c", "ENV_FILE="+ruta+"; "+filtro).Output()
	if err != nil {
		t.Fatalf("filtro: %v", err)
	}
	conservado := string(out)

	if !strings.Contains(conservado, "NETPULSE_MODEM_INTERVAL=0") {
		t.Errorf("la reinstalación se lleva el intervalo del módem por delante: %q", conservado)
	}
	// Y lo que el propio script reescribe no puede duplicarse: el token y el
	// servidor los pone él, y una segunda copia dejaría dos líneas con el
	// mismo nombre.
	for _, fuera := range []string{"NETPULSE_TOKEN=", "NETPULSE_SERVER=", "NETPULSE_SLUG="} {
		if strings.Contains(conservado, fuera) {
			t.Errorf("%s no debía conservarse: lo reescribe el propio script", fuera)
		}
	}
}

// El mismo filtro vive por duplicado en el instalador inicial, que es el otro
// camino por el que se reescribe la configuración de un equipo. Excluir la
// variable en uno solo de los dos dejaría un fallo que depende de si al router
// le tocó una instalación o una reinstalación.
func TestInstaladorConservaElIntervaloDelModem(t *testing.T) {
	s := string(agentinstall.Script())
	re := regexp.MustCompile(`grep -vE '\^NETPULSE_\(([A-Z0-9_|]+)\)='`)
	ms := re.FindAllStringSubmatch(s, -1)
	if len(ms) == 0 {
		t.Fatal("no se encontró el filtro de vars de usuario en el instalador")
	}
	for _, m := range ms {
		for _, excluida := range strings.Split(m[1], "|") {
			if excluida == "MODEM_INTERVAL" {
				t.Error("el instalador borra NETPULSE_MODEM_INTERVAL del equipo")
			}
		}
	}
}
