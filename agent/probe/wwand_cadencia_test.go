package probe

// #2408: la cadencia del módem WWAN. La sección cuesta 841 bytes por envío,
// medidos sobre la captura real, y el único equipo que trae módem es
// precisamente el que paga los datos, así que no va a la cadencia general.

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// wwandRunner cuenta las llamadas a ubus del módem y responde con las capturas
// reales, para que la cadencia se mida sobre la carga de verdad.
type wwandRunner struct {
	statusCalls int
	cellsCalls  int
	status      string
	cells       string
}

func (r *wwandRunner) Run(_ context.Context, cmd string, _ time.Duration) (string, error) {
	switch {
	case cmd == CmdWwandStatus:
		r.statusCalls++
		return r.status, nil
	case strings.Contains(cmd, "wwand modem_cells"):
		r.cellsCalls++
		return r.cells, nil
	}
	return "", &fakeErr{cmd}
}

func nuevoWwandRunner(t *testing.T) *wwandRunner {
	t.Helper()
	st, err := os.ReadFile("testdata/wwand-status-nsa.json")
	if err != nil {
		t.Fatal(err)
	}
	ce, err := os.ReadFile("testdata/wwand-cells-nsa.json")
	if err != nil {
		t.Fatal(err)
	}
	return &wwandRunner{status: string(st), cells: string(ce)}
}

func TestModemIntervalDefaultCuandoCero(t *testing.T) {
	p := NewProber(fakeRunner{}, Options{})
	if p.modemInterval != DefaultModemInterval {
		t.Fatalf("intervalo=%v, se esperaba %v", p.modemInterval, DefaultModemInterval)
	}
	// Y el default no puede ser la cadencia general: ahí está todo el sentido
	// de este cambio.
	if DefaultModemInterval <= 30*time.Second {
		t.Errorf("el default (%v) no ahorra nada frente a la cadencia general", DefaultModemInterval)
	}
}

// La primera ronda sí lee: un CPE recién arrancado tiene que aparecer con su
// módem sin esperar dos minutos.
func TestModemPrimeraRondaLee(t *testing.T) {
	run := nuevoWwandRunner(t)
	p := NewProber(run, Options{})
	pl := p.Build(context.Background(), "cpe", "test")
	if len(pl.Data.Modems) != 1 {
		t.Fatalf("%d módems en la primera ronda", len(pl.Data.Modems))
	}
	if run.statusCalls != 1 || run.cellsCalls != 1 {
		t.Errorf("llamadas: status=%d cells=%d", run.statusCalls, run.cellsCalls)
	}
}

// Las rondas intermedias no vuelven a leer ni mandan la sección. El servidor
// conserva la última buena, igual que con el censo de cargas de trabajo: por
// eso omitirla no deja al panel sin datos.
func TestModemRondasIntermediasNoRepiten(t *testing.T) {
	run := nuevoWwandRunner(t)
	p := NewProber(run, Options{})
	ctx := context.Background()

	primera := p.Build(ctx, "cpe", "test")
	if len(primera.Data.Modems) == 0 {
		t.Fatal("la primera ronda tenía que traer el módem")
	}
	for i := 0; i < 5; i++ {
		pl := p.Build(ctx, "cpe", "test")
		if pl.Data.Modems != nil {
			t.Fatalf("ronda %d mandó la sección otra vez", i+2)
		}
	}
	if run.statusCalls != 1 {
		t.Errorf("%d lecturas de status en seis rondas", run.statusCalls)
	}
}

// Cumplido el intervalo vuelve a leer.
func TestModemVuelveALeerAlVencer(t *testing.T) {
	run := nuevoWwandRunner(t)
	p := NewProber(run, Options{ModemInterval: time.Millisecond})
	ctx := context.Background()
	p.Build(ctx, "cpe", "test")
	time.Sleep(3 * time.Millisecond)
	pl := p.Build(ctx, "cpe", "test")
	if len(pl.Data.Modems) != 1 {
		t.Fatalf("no releyó: %d módems", len(pl.Data.Modems))
	}
	if run.statusCalls != 2 {
		t.Errorf("%d lecturas", run.statusCalls)
	}
}

// Desactivado no toca el módem ni una vez. Es la salida para quien tenga la
// línea muy justa y prefiera no saber nada de la señal.
func TestModemDesactivadoNoLlamaAUbus(t *testing.T) {
	run := nuevoWwandRunner(t)
	p := NewProber(run, Options{ModemInterval: ModemDisabled})
	for i := 0; i < 3; i++ {
		pl := p.Build(context.Background(), "cpe", "test")
		if pl.Data.Modems != nil {
			t.Fatalf("ronda %d leyó el módem con la sonda apagada", i+1)
		}
	}
	if run.statusCalls != 0 || run.cellsCalls != 0 {
		t.Errorf("llamadas con la sonda apagada: status=%d cells=%d", run.statusCalls, run.cellsCalls)
	}
}

// Un equipo sin wwand: la primera ronda pregunta una vez, no encuentra nada y
// la sección queda ausente. Lo que no puede pasar es que pregunte por las
// celdas de un módem que no existe.
func TestModemSinWwandNoPreguntaPorCeldas(t *testing.T) {
	run := &wwandRunner{status: "", cells: ""}
	p := NewProber(run, Options{})
	pl := p.Build(context.Background(), "cpe", "test")
	if pl.Data.Modems != nil {
		t.Errorf("sección presente sin módems: %+v", pl.Data.Modems)
	}
	if run.cellsCalls != 0 {
		t.Errorf("%d llamadas a modem_cells sin módem", run.cellsCalls)
	}
}

// El nombre del módem acaba dentro de una línea de shell. Viene del firmware y
// no de un usuario, pero sigue siendo una cadena ajena: si no es un nombre
// limpio, no se pregunta por sus celdas en vez de fiarse del escapado de ash.
func TestModemNombreRaroNoEntraEnElShell(t *testing.T) {
	st, err := os.ReadFile("testdata/wwand-status-nsa.json")
	if err != nil {
		t.Fatal(err)
	}
	crudo := strings.Replace(string(st), `"wwmodem_auto"`, `"ww'; reboot; '"`, 1)
	run := &wwandRunner{status: crudo, cells: "{}"}
	mods := ProbeWwand(context.Background(), run)
	if len(mods) != 1 {
		t.Fatalf("%d módems", len(mods))
	}
	if run.cellsCalls != 0 {
		t.Errorf("se compuso un comando con el nombre %q", mods[0].Name)
	}
	// Y el módem sigue reportándose: se pierde su señal, no el equipo.
	if mods[0].Rat != "5G-NSA" {
		t.Errorf("el módem se perdió: %+v", mods[0])
	}
}
