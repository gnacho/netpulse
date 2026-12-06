package reinstall_test

// #2310: el script de reinstalación (rama de ficheros sueltos) debe gastar una
// sola copia en overlay y poder volver atrás. Comprueba las dos ramas del
// reemplazo (rename atómico junto al destino y camino destructivo) y la
// comprobación `-version` con restauración.

import (
	"strings"
	"testing"
)

func TestScriptSwapTwoPaths(t *testing.T) {
	s := scriptForTest()
	for _, want := range []string{
		// Failback del binario actual en /tmp (tmpfs, no overlay).
		`cp -f "$BIN" /tmp/netpulse-agent.prev`,
		// Rama rápida: copia junto al destino (mismo filesystem).
		`cp /tmp/netpulse-agent.new "$BIN.new"`,
		`mv -f "$BIN.new" "$BIN"`,
		// Rama destructiva: borrar el viejo y copiar el nuevo (una copia).
		`rm -f "$BIN"`,
		`cp /tmp/netpulse-agent.new "$BIN"`,
		// Comprobación del binario nuevo antes de arrancar.
		`"$BIN" -version`,
		// Restauración del anterior si -version falla.
		`cp -f /tmp/netpulse-agent.prev "$BIN"`,
		`exit 25`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("script sin %q", want)
		}
	}
}

func TestScriptSwapKeepsFailbackExit23(t *testing.T) {
	s := scriptForTest()
	// El failback histórico del reemplazo fallido sigue presente (exit 23).
	if !strings.Contains(s, "exit 23") {
		t.Error("el script debe mantener el failback exit 23 si el reemplazo falla")
	}
}
