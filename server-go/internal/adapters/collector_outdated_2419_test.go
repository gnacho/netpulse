// collector_outdated_2419_test.go - #2419.
//
// Un colector sidecar no tiene vía de actualización: se queda en el build con
// el que nació. La instalación auditada llevaba cuatro meses de retraso
// (colector 2.9.1 junto a un servidor 2.59.0) y nada lo decía, porque era una
// fila de un panel que nadie abre y además no decía qué hacer. Aquí se
// verifica la alerta hermana de agent-outdated: se emite cuando el colector
// está por detrás del servidor, lleva la pista con el one-liner del instalador,
// no notifica en bucle y se resuelve sola al ponerse al día.
package adapters

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/alerts"
)

// liveConColector monta un Live sin red ni BD (NewLive(nil, nil, ...)) y le
// inyecta las dos fuentes del check: la versión observada del colector y la de
// referencia del servidor. El check solo toca el engine en memoria.
func liveConColector(version string, present bool, ref string) *Live {
	l := NewLive(nil, nil, nil, nil)
	l.SetServerVersionSource(func() string { return ref })
	l.SetCollectorVersionSource(func() (string, bool) { return version, present })
	return l
}

// El caso de la issue: un colector de agosto (2.9.1) junto a un servidor
// 2.59.0. Por qué importa: es exactamente la instalación auditada y la que
// llevaba meses sin que nadie lo viera. Debe salir UNA alerta con el slug y la
// pista que dicen qué hacer.
func TestColectorPorDetrasEmiteUnaAlertaConPista2419(t *testing.T) {
	l := liveConColector("2.9.1", true, "2.59.0")
	l.checkCollectorVersion()

	a := findAlert(l.engine.List(), "Collector outdated")
	if a == nil {
		t.Fatalf("falta la alerta de colector desactualizado")
	}
	if a.Type != alerts.HintCollectorOutdated {
		t.Fatalf("slug = %q, want %q", a.Type, alerts.HintCollectorOutdated)
	}
	// Por qué importa: sin la pista la alerta solo dice "hay algo viejo" y no
	// qué hacer, que es justo lo que la hacía pasar desapercibida.
	if a.Hint == "" || a.Hint != alerts.HintFor(alerts.HintCollectorOutdated) {
		t.Fatalf("pista vacía o equivocada: %q", a.Hint)
	}
	if !strings.Contains(a.Hint, "install-collector.sh") {
		t.Fatalf("la pista no lleva el one-liner del instalador: %q", a.Hint)
	}
	if a.Vars["version"] != "2.9.1" || a.Vars["latest"] != "2.59.0" {
		t.Fatalf("vars = %+v, esperaba version=2.9.1 latest=2.59.0", a.Vars)
	}
}

// Colector al día: misma versión que el servidor. Por qué importa: la
// referencia correcta es la del servidor (mismo repo, mismo tren de releases),
// y una igualdad no puede alertar.
func TestColectorAlDiaNoAlerta2419(t *testing.T) {
	l := liveConColector("2.59.0", true, "2.59.0")
	l.checkCollectorVersion()
	if n := countAlerts(l.engine.List(), "Collector outdated"); n != 0 {
		t.Fatalf("colector al día no debe alertar, hay %d", n)
	}
}

// Decisión: un colector que NO reporta versión cuenta como desactualizado. Por
// qué: collectorStale (httpapi/system.go) lo trata así porque "no lo dice" es,
// por construcción, ser anterior al cambio que publica la versión (#2419). El
// mismo criterio aquí: es un build viejo, no un dato ausente, así que se emite.
func TestColectorSinVersionCuentaComoDesactualizado2419(t *testing.T) {
	l := liveConColector("", true, "2.59.0")
	l.checkCollectorVersion()
	a := findAlert(l.engine.List(), "Collector outdated")
	if a == nil {
		t.Fatalf("un colector sin versión debe contar como desactualizado")
	}
	// El texto no puede comparar contra nada: con una sola frase para los dos
	// casos, el operador leía "runs version ; the latest is 2.59.0", con el
	// hueco a la vista. El desenlace va en vars.result (#796) para que el
	// front y el push elijan la frase que de verdad describe lo que se sabe.
	if got := a.Vars["result"]; got != collectorResultUnknown {
		t.Fatalf("result = %q, esperaba %q", got, collectorResultUnknown)
	}
	if strings.Contains(a.Description, "version ;") || strings.Contains(a.Description, "version  ") {
		t.Fatalf("la descripción deja el hueco de la versión a la vista: %q", a.Description)
	}
	// La versión vacía tampoco se manda como variable: una plantilla que la
	// interpola dejaría el mismo hueco en el idioma traducido.
	if _, ok := a.Vars["version"]; ok {
		t.Fatalf("no debe mandarse vars.version vacía: %#v", a.Vars)
	}
}

// Con versión conocida el desenlace es el otro, y la frase sí nombra ambas
// versiones: es la comparación que el operador necesita para decidir.
func TestColectorConVersionUsaElDesenlaceConocido2419(t *testing.T) {
	l := liveConColector("2.9.1", true, "2.59.0")
	l.checkCollectorVersion()
	a := findAlert(l.engine.List(), "Collector outdated")
	if a == nil {
		t.Fatalf("un colector por detrás debe alertar")
	}
	if got := a.Vars["result"]; got != collectorResultKnown {
		t.Fatalf("result = %q, esperaba %q", got, collectorResultKnown)
	}
	if !strings.Contains(a.Description, "2.9.1") || !strings.Contains(a.Description, "2.59.0") {
		t.Fatalf("la descripción debe nombrar ambas versiones: %q", a.Description)
	}
}

// Sin colector configurado (present=false) no hay nada que avisar: el check
// se apaga en la fuente y no deja alertas fantasma en instalaciones sin sidecar.
func TestSinColectorConfiguradoNoAlerta2419(t *testing.T) {
	l := liveConColector("", false, "2.59.0")
	l.checkCollectorVersion()
	if n := countAlerts(l.engine.List(), "Collector outdated"); n != 0 {
		t.Fatalf("sin colector configurado no debe alertar, hay %d", n)
	}
}

// Por qué importa: EmitOrUpdate notifica en cada actualización en sitio, así
// que sin el guard "version|ref" cada tick reenviaría el push y refrescaría el
// timestamp. Dos llamadas con los mismos datos deben dejar UNA sola alerta.
func TestColectorMismoEstadoNoReemite2419(t *testing.T) {
	l := liveConColector("2.9.1", true, "2.59.0")
	l.checkCollectorVersion()
	l.checkCollectorVersion()
	if n := countAlerts(l.engine.List(), "Collector outdated"); n != 1 {
		t.Fatalf("consolidación: %d alertas, esperaba 1", n)
	}
}

// El colector se actualiza y la alerta se resuelve sola y desaparece del feed.
// Por qué importa: el aviso es un episodio, no una marca permanente; si se
// quedara, diría "desactualizado" a un colector ya al día.
func TestColectorActualizadoResuelveYDesaparece2419(t *testing.T) {
	l := liveConColector("2.9.1", true, "2.59.0")
	l.checkCollectorVersion()
	if a := findAlert(l.engine.List(), "Collector outdated"); a == nil {
		t.Fatalf("precondición: la alerta debe existir")
	}
	l.SetCollectorVersionSource(func() (string, bool) { return "2.59.0", true })
	l.checkCollectorVersion()
	if n := countAlerts(l.engine.List(), "Collector outdated"); n != 0 {
		t.Fatalf("tras actualizar el colector la alerta debe desaparecer, hay %d", n)
	}
	if l.engine.Has("alert-collector-outdated") {
		t.Fatal("la alerta sigue en el feed tras resolver")
	}
}

// Por qué importa: la UI traduce por clave, no por literal (#2435). El slug
// collector-outdated necesita title/description/hint en los CUATRO catálogos,
// o el frontend cae al literal en inglés en tres idiomas y el arreglo se queda
// en el payload de la API.
func TestColectorOutdatedTieneClavesEnLosCuatroIdiomas2419(t *testing.T) {
	root := filepath.Join("..", "..", "..")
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
		node, _ := types[alerts.HintCollectorOutdated].(map[string]any)
		if node == nil {
			t.Fatalf("%s: falta alerts.types.%s", lang, alerts.HintCollectorOutdated)
		}
		for _, key := range []string{"title", "description"} {
			if s, _ := node[key].(string); strings.TrimSpace(s) == "" {
				t.Errorf("%s: alerts.types.%s.%s vacío", lang, alerts.HintCollectorOutdated, key)
			}
		}
		// Los dos desenlaces tienen que existir en los cuatro catálogos: si
		// falta uno, el front cae al literal inglés del servidor y el operador
		// lee media alerta en su idioma y media en otro.
		results, _ := node["results"].(map[string]any)
		if results == nil {
			t.Fatalf("%s: falta alerts.types.%s.results", lang, alerts.HintCollectorOutdated)
		}
		for _, key := range []string{collectorResultKnown, collectorResultUnknown} {
			s, _ := results[key].(string)
			if strings.TrimSpace(s) == "" {
				t.Errorf("%s: alerts.types.%s.results.%s vacío", lang, alerts.HintCollectorOutdated, key)
				continue
			}
			// El desenlace "sin versión" no puede interpolar la versión: es
			// justo la que no hay, y la plantilla dejaría el hueco.
			if key == collectorResultUnknown && strings.Contains(s, "{{version}}") {
				t.Errorf("%s: results.%s interpola {{version}}, que está vacía por definición", lang, key)
			}
		}
		hints, _ := alertsNode["hints"].(map[string]any)
		if s, _ := hints[alerts.HintCollectorOutdated].(string); strings.TrimSpace(s) == "" {
			t.Errorf("%s: falta alerts.hints.%s", lang, alerts.HintCollectorOutdated)
		}
	}
}
