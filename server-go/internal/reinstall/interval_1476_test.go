package reinstall_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/reinstall"
)

// #1476: el intervalo del agente es un ajuste por router y el script lo
// escribe en la config UCI del paquete, que es el conffile que sobrevive a
// un sysupgrade. Con 0 se borra la clave y el agente vuelve a su default.
func TestScriptSyncsAgentInterval(t *testing.T) {
	token := strings.Repeat("a1", 32)

	s := reinstall.ScriptWithTargets(
		"test-router", token, "https://192.168.1.226:3000", "sha256//AAAA",
		map[string]string{"arm64": "cafebabe"},
		reinstall.WanTargets{Interval: 90},
	)
	if !strings.Contains(s, `uci -q set netpulse-agent.main.interval="90"`) {
		t.Error("el script no escribe el intervalo configurado")
	}
	if err := exec.Command("sh", "-n", "-c", s).Run(); err != nil {
		t.Fatalf("script inválido con intervalo: %v", err)
	}

	zero := reinstall.ScriptWithTargets(
		"test-router", token, "https://192.168.1.226:3000", "sha256//AAAA",
		map[string]string{"arm64": "cafebabe"},
		reinstall.WanTargets{},
	)
	if !strings.Contains(zero, "uci -q delete netpulse-agent.main.interval") {
		t.Error("con intervalo 0 el script debe borrar la clave")
	}
	if strings.Contains(zero, `uci -q set netpulse-agent.main.interval=""`) {
		t.Error("no debe escribir un intervalo vacío")
	}
}

// #2505: la cadencia la resuelve TargetsFor junto a los objetivos de ping, y
// ahí se perdía. Los dos primeros casos ya funcionaban; el tercero es el que
// dejaba el ajuste mudo: una unidad sin sonda que configurar salía con
// Interval 0 y el script borraba su clave UCI, de modo que el número guardado
// en el panel no llegaba nunca al agente.
func TestTargetsForKeepsIntervalWithoutProbe(t *testing.T) {
	casos := []struct {
		nombre string
		filas  []reinstall.RouterRow
	}{
		{
			"gateway (sonda WAN)",
			[]reinstall.RouterRow{{ID: "rt1", Host: "192.168.8.1", IsGateway: true, AgentInterval: 300}},
		},
		{
			"AP con gateway en la flota (ping al gateway)",
			[]reinstall.RouterRow{
				{ID: "rt1", Host: "192.168.8.1", IsGateway: true},
				{ID: "ap1", Host: "192.168.8.2", AgentInterval: 300},
			},
		},
		{
			"unidad suelta, sin gateway marcado: ninguna sonda que configurar",
			[]reinstall.RouterRow{{ID: "ap1", Host: "192.168.8.2", AgentInterval: 300}},
		},
	}
	for _, c := range casos {
		slug := c.filas[len(c.filas)-1].ID
		if got := reinstall.TargetsFor(c.filas, slug).Interval; got != 300 {
			t.Errorf("%s: Interval=%d, esperaba 300", c.nombre, got)
		}
	}

	// Y una unidad que no está en la tabla sigue sin inventarse cadencia: no
	// hay fila de la que sacarla.
	if got := reinstall.TargetsFor([]reinstall.RouterRow{{ID: "rt1", AgentInterval: 300}}, "otro").Interval; got != 0 {
		t.Errorf("unidad ausente: Interval=%d, esperaba 0", got)
	}
}
