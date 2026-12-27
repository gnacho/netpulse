package runtime

// #2408: NETPULSE_MODEM_INTERVAL. La lectura del módem WWAN va a una cadencia
// propia porque la sección pesa 841 bytes por envío (medidos sobre la captura
// del reportero) y el único equipo que trae módem es justo el que paga los
// datos. Que "0" apague la sonda es la salida para una línea muy justa, así
// que ese valor tiene que distinguirse de "sin configurar".

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
)

// Parsear bien el intervalo no sirve de nada si luego no llega al prober: sin
// cablear, el campo queda a cero y probe.NewProber lo lee como "usa el default",
// que por casualidad acierta, mientras que un "0" del usuario acabaría leyendo
// el módem en cada push. Un fallo así no se nota mirando la configuración.
func TestProberOptionsCableaLaConfiguracion(t *testing.T) {
	opts := Options{
		WanTarget:     "1.1.1.1",
		GwTarget:      "192.0.2.1",
		ScanInterval:  17 * time.Minute,
		ModemInterval: 11 * time.Minute,
	}
	got := proberOptions(opts, func() string { return "wan2" }, nil)

	if got.ModemInterval != opts.ModemInterval {
		t.Errorf("ModemInterval: %v, se esperaba %v", got.ModemInterval, opts.ModemInterval)
	}
	if got.ScanInterval != opts.ScanInterval {
		t.Errorf("ScanInterval: %v, se esperaba %v", got.ScanInterval, opts.ScanInterval)
	}
	if got.WanPingTarget != opts.WanTarget || got.GwPingTarget != opts.GwTarget {
		t.Errorf("objetivos de ping: %q %q", got.WanPingTarget, got.GwPingTarget)
	}
	if got.ActiveUplink == nil || got.ActiveUplink() != "wan2" {
		t.Error("el callback del uplink activo no llegó")
	}

	// Y la sonda apagada tiene que viajar como tal, no convertirse en cero por
	// el camino.
	apagada := proberOptions(Options{ModemInterval: probe.ModemDisabled}, nil, nil)
	if apagada.ModemInterval != probe.ModemDisabled {
		t.Errorf("sonda apagada: %v", apagada.ModemInterval)
	}
}

func TestLoadConfigModemIntervalFormats(t *testing.T) {
	dir := t.TempDir()
	base := "NETPULSE_SERVER=http://s\nNETPULSE_TOKEN=t\nNETPULSE_SLUG=s\n"

	for _, c := range []struct {
		nombre string
		linea  string
		quiero time.Duration
	}{
		{"unset", "", probe.DefaultModemInterval},
		// "0" apaga la sonda; no es "cero segundos", que sería leerlo en cada
		// ronda, exactamente lo contrario de lo que pide quien lo escribe.
		{"off", "NETPULSE_MODEM_INTERVAL=0", probe.ModemDisabled},
		{"segundos", "NETPULSE_MODEM_INTERVAL=300", 5 * time.Minute},
		{"duracion", "NETPULSE_MODEM_INTERVAL=10m", 10 * time.Minute},
		// Un valor sin sentido no puede dejar el intervalo a cero: eso sería
		// leer el módem en cada push por culpa de una errata.
		{"invalido", "NETPULSE_MODEM_INTERVAL=manana", probe.DefaultModemInterval},
		{"negativo", "NETPULSE_MODEM_INTERVAL=-5", probe.DefaultModemInterval},
	} {
		ruta := filepath.Join(dir, c.nombre+".conf")
		writeFile(t, ruta, base+c.linea)
		opts, err := LoadConfigFromEnv(ruta)
		if err != nil {
			t.Fatalf("%s: %v", c.nombre, err)
		}
		if opts.ModemInterval != c.quiero {
			t.Errorf("%s (%q): %v, se esperaba %v", c.nombre, c.linea, opts.ModemInterval, c.quiero)
		}
	}
}

// The plan of the internet probe (#335) comes in the answer to a push, and an
// answer without one, or that is not JSON, means no probing.
func TestInternetPlanFromAnswer(t *testing.T) {
	p := internetPlan([]byte(`{"ok":true,"internet":{"targets":["1.1.1.1"],"intervalS":60}}`))
	if p == nil || len(p.Targets) != 1 || p.IntervalS != 60 || p.DNS != nil {
		t.Fatalf("plan %+v", p)
	}
	p = internetPlan([]byte(`{"ok":true,"internet":{"targets":["1.1.1.1"],"intervalS":60,"dns":["192.168.1.1"]}}`))
	if p == nil || len(p.DNS) != 1 {
		t.Fatalf("plan with resolvers %+v", p)
	}
	for _, body := range []string{`{"ok":true}`, ``, `<html>`} {
		if internetPlan([]byte(body)) != nil {
			t.Fatalf("%q gave a plan", body)
		}
	}
}
