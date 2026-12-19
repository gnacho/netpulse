// snmp_redundant_poll_2434_test.go - #2434 y #2435.
//
// #2434: medido en la instalación auditada. Un switch cuyo firmware no lleva
// agente SNMP llevaba días con la alerta "check community/port", mientras el
// mismo aparato publicaba sus nueve puertos cada 12 s por el beacon embebido.
// No hay community que arreglar y la monitorización no está caída: lo que sobra
// es el sondeo.
//
// #2435: la UI traduce por clave, no por literal, así que un arreglo que solo
// cambie la frase del servidor no llega a la pantalla. De ahí vars.result.
package adapters

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/alerts"
	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/portseries"
)

// liveConDatosDePuerto monta un Live con BD real (así se ejerce también la
// consulta de lastPortSampleFromDB, no un doble) y una muestra de puerto en el
// instante pedido.
func liveConDatosDePuerto(t *testing.T, ahora time.Time, muestra time.Time, sembrar bool) *Live {
	t.Helper()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { d.Close() })

	l := NewLive(nil, d, nil, nil)
	l.now = func() time.Time { return ahora }
	// El host no se prueba de verdad: sin esto el test haría dials reales
	// (la lección de #2430).
	l.pingCheck = func(string) (bool, bool) { return false, false }
	l.tcpCheck = func(string) bool { return false }

	if sembrar {
		if err := d.PortSeries.RecordSample(portseries.PortSample{
			RouterID: "sw16", PortID: "lan1", TS: muestra,
			RxBytes: 1024, TxBytes: 2048, SpeedMbps: 1000,
		}); err != nil {
			t.Fatalf("RecordSample: %v", err)
		}
	}
	return l
}

func cfg2434() RouterConfig {
	return RouterConfig{ID: "sw16", Name: "Switch KP-9000", Host: "192.168.1.6", SnmpEnabled: true}
}

func fallar3Veces(l *Live, cfg RouterConfig) {
	for i := 0; i < 3; i++ {
		l.recordSnmpFailure(cfg, fmt.Errorf("snmp ifTable 192.168.1.6: no ports"))
	}
}

// El caso de la issue: el SNMP falla, pero los puertos siguen llegando por otra
// vía. La alerta sale (es una mala configuración y se reporta), pero no puede
// decir que la monitorización está caída ni mandar a revisar la community.
func TestAlertaDiceSondeoRedundanteCuandoLlegaDatoPorOtraVia2434(t *testing.T) {
	ahora := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	l := liveConDatosDePuerto(t, ahora, ahora.Add(-12*time.Second), true)
	cfg := cfg2434()

	fallar3Veces(l, cfg)

	n, ev := findAlerts(l.engine, "SNMP polling failing on Switch KP-9000")
	if n != 1 {
		t.Fatalf("se esperaba 1 alerta, hay %d", n)
	}
	if strings.Contains(strings.ToLower(ev.Description), "check community") {
		t.Fatalf("manda a revisar la community habiendo dato fresco de otra vía: %q", ev.Description)
	}
	if !strings.Contains(ev.Description, "another source") {
		t.Fatalf("la descripción no dice que el dato llega por otra vía: %q", ev.Description)
	}
	if ev.Hint != alerts.HintFor(alerts.HintSnmpFailingRedundant) {
		t.Fatalf("pista equivocada: %q", ev.Hint)
	}
	if ev.Vars["result"] != resultReporting {
		t.Fatalf("vars.result = %q, se esperaba %q", ev.Vars["result"], resultReporting)
	}
	// El tipo NO cambia: es la misma alerta, con otro desenlace. Cambiarlo
	// rompería las excepciones y los silenciados que el usuario ya tenga.
	if ev.Type != alerts.HintSnmpFailing {
		t.Fatalf("el slug del tipo cambió: %q", ev.Type)
	}
}

// Sin otra fuente viva, la alerta de siempre: el fallo SÍ es una monitorización
// caída y la community es una pista legítima.
func TestAlertaNormalCuandoNoHayOtraVia2434(t *testing.T) {
	ahora := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	l := liveConDatosDePuerto(t, ahora, time.Time{}, false)
	cfg := cfg2434()

	fallar3Veces(l, cfg)

	_, ev := findAlerts(l.engine, "SNMP polling failing on Switch KP-9000")
	if !strings.Contains(ev.Description, "check community/port") {
		t.Fatalf("sin otra fuente la alerta debe mantener la pista de siempre: %q", ev.Description)
	}
	if ev.Hint != alerts.HintFor(alerts.HintSnmpFailing) {
		t.Fatalf("pista equivocada: %q", ev.Hint)
	}
	if ev.Vars["result"] == resultReporting {
		t.Fatalf("sin otra fuente no puede decir que sigue reportando")
	}
}

// Si las DOS vías mueren, la alerta vuelve a ser una caída de verdad: un beacon
// que aguantó un rato más que el SNMP no deja al aparato monitorizado para
// siempre.
func TestOtraViaMuertaNoCuentaComoReportando2434(t *testing.T) {
	ahora := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	l := liveConDatosDePuerto(t, ahora, ahora.Add(-2*time.Hour), true)
	cfg := cfg2434()

	fallar3Veces(l, cfg)

	_, ev := findAlerts(l.engine, "SNMP polling failing on Switch KP-9000")
	if strings.Contains(ev.Description, "another source") {
		t.Fatalf("muestra de hace 2 h y la trata como fuente viva: %q", ev.Description)
	}
	if ev.Vars["result"] == resultReporting {
		t.Fatalf("vars.result dice reporting con la otra vía muerta")
	}
}

// La condición exacta: la muestra tiene que ser POSTERIOR al último sondeo SNMP
// que funcionó. Si no, podría ser el propio SNMP quien la escribió y no probaría
// que exista otra fuente.
func TestMuestraAnteriorAlUltimoSondeoBuenoNoCuenta2434(t *testing.T) {
	ahora := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	muestra := ahora.Add(-90 * time.Second)
	l := liveConDatosDePuerto(t, ahora, muestra, true)

	// Un sondeo SNMP bueno POSTERIOR a la muestra: entonces la muestra pudo
	// salir de él y no prueba nada.
	if _, ok := l.portDataStillArriving("sw16", muestra.Add(30*time.Second).UnixMilli()); ok {
		t.Fatal("una muestra anterior al último sondeo bueno no puede contar como otra fuente")
	}
	// Y al revés: posterior al último sondeo bueno, sí.
	if _, ok := l.portDataStillArriving("sw16", muestra.Add(-30*time.Second).UnixMilli()); !ok {
		t.Fatal("una muestra posterior al último sondeo bueno debe contar")
	}
}

// Sin BD no hay consulta posible: la rama tiene que caer al comportamiento de
// siempre en vez de reventar (NewLive(nil, nil, ...) es como arrancan varios
// tests del paquete).
func TestSinBaseDeDatosNoRevienta2434(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	l.pingCheck = func(string) (bool, bool) { return false, false }
	l.tcpCheck = func(string) bool { return false }
	cfg := cfg2434()

	fallar3Veces(l, cfg)

	n, ev := findAlerts(l.engine, "SNMP polling failing on Switch KP-9000")
	if n != 1 {
		t.Fatalf("se esperaba 1 alerta, hay %d", n)
	}
	if !strings.Contains(ev.Description, "check community/port") {
		t.Fatalf("sin BD debe salir la alerta de siempre: %q", ev.Description)
	}
}

// #2435: el desenlace que viaja en vars.result tiene que corresponderse con la
// frase que compone el servidor. Si divergen, la pantalla y la API cuentan cosas
// distintas, que es el bug.
func TestResultadoYFraseNoDivergen2435(t *testing.T) {
	casos := []struct {
		tested bool
		via    string
		result string
	}{
		{true, viaICMP, resultICMP},
		{true, viaTCP, resultTCP},
		{false, "", resultUnverified},
	}
	for _, c := range casos {
		if got := reachabilityResult(c.tested, c.via); got != c.result {
			t.Errorf("reachabilityResult(%v, %q) = %q, se esperaba %q", c.tested, c.via, got, c.result)
		}
	}
	// Coherencia con la frase: el desenlace TCP no puede afirmar ping, y el
	// no comprobado no puede afirmar nada.
	if strings.Contains(reachabilityPhrase(true, viaTCP), "responds to ping") {
		t.Error("la frase de TCP afirma ping")
	}
	if !strings.Contains(reachabilityPhrase(true, viaICMP), "responds to ping") {
		t.Error("la frase de ICMP debería afirmar el ping, que sí se midió")
	}
}

// #2435: la UI renderiza alerts.types.<slug>.results.<result>, así que cada
// desenlace que el servidor puede emitir necesita su clave en los cuatro
// catálogos. Sin esto, el arreglo se queda en el payload de la API.
func TestDesenlacesTienenClaveEnLosCuatroIdiomas2435(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	desenlaces := []string{resultICMP, resultTCP, resultUnverified, resultReporting}

	for _, lang := range []string{"en", "es", "ru", "zh"} {
		path := filepath.Join(root, "app", "public", "locales", lang, "translation.json")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("no se pudo leer %s: %v", path, err)
		}
		var tree map[string]any
		if err := json.Unmarshal(data, &tree); err != nil {
			t.Fatalf("json inválido en %s: %v", path, err)
		}
		alertsNode, _ := tree["alerts"].(map[string]any)
		if alertsNode == nil {
			t.Fatalf("%s: falta alerts", lang)
		}

		types, _ := alertsNode["types"].(map[string]any)
		node, _ := types[alerts.HintSnmpFailing].(map[string]any)
		if node == nil {
			t.Fatalf("%s: falta alerts.types.%s", lang, alerts.HintSnmpFailing)
		}
		results, _ := node["results"].(map[string]any)
		if results == nil {
			t.Fatalf("%s: falta alerts.types.%s.results", lang, alerts.HintSnmpFailing)
		}
		for _, r := range desenlaces {
			s, _ := results[r].(string)
			if strings.TrimSpace(s) == "" {
				t.Errorf("%s: falta alerts.types.%s.results.%s", lang, alerts.HintSnmpFailing, r)
			}
		}
		// La descripción base ya no puede afirmar un ping que quizá no se
		// probó: ese era el literal que #2430 arregló solo en el servidor.
		if desc, _ := node["description"].(string); strings.Contains(strings.ToLower(desc), "ping") {
			t.Errorf("%s: la descripción base sigue hablando de ping: %q", lang, desc)
		}

		hints, _ := alertsNode["hints"].(map[string]any)
		if s, _ := hints[alerts.HintSnmpFailingRedundant].(string); strings.TrimSpace(s) == "" {
			t.Errorf("%s: falta alerts.hints.%s", lang, alerts.HintSnmpFailingRedundant)
		}
	}
}
