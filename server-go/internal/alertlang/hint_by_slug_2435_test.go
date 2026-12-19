// hint_by_slug_2435_test.go - #2435: la pista del push se buscaba SOLO por el
// slug del tipo. Una alerta que cambia de pista según lo que se haya medido
// (#2434: el SNMP falla, pero el aparato sigue entregando sus puertos por otra
// vía) salía con la pista vieja, contradiciendo su propia descripción.
package alertlang

import (
	"testing"
	"testing/fstest"

	"github.com/gnacho/netpulse/server-go/internal/alerts"
)

// catalogoDePrueba deja un FS sintético: así el test no depende de que alguien
// haya corrido `npm run build` para tener app/dist/locales.
func catalogoDePrueba(t *testing.T) {
	t.Helper()
	const es = `{
  "alerts": {
    "types": {
      "snmp-failing": {
        "title": "Sondeo SNMP fallando en {{router}}",
        "description": "El sondeo SNMP de {{router}} falla",
        "results": {
          "reporting": "El sondeo SNMP de {{router}} falla, pero sus datos siguen llegando por otra vía"
        }
      }
    },
    "hints": {
      "snmp-failing": "PISTA_BASE revisa la community",
      "snmp-failing-redundant": "PISTA_REDUNDANTE desactiva el sondeo"
    }
  }
}`
	oldFS, oldCache, oldSup := localesFS, cache, supported
	t.Cleanup(func() {
		mu.Lock()
		localesFS, cache, supported = oldFS, oldCache, oldSup
		mu.Unlock()
	})
	mu.Lock()
	cache = map[string]*catalog{}
	supported = map[string]bool{}
	mu.Unlock()
	SetLocalesFS(fstest.MapFS{"es/translation.json": &fstest.MapFile{Data: []byte(es)}})
}

func evSnmp(result, hintSlug string) alerts.AlertEvent {
	vars := map[string]string{"router": "Switch KP-9000"}
	if result != "" {
		vars["result"] = result
	}
	if hintSlug != "" {
		vars["hint"] = hintSlug
	}
	return alerts.AlertEvent{
		ID:          "alert-snmp-failing-sw16",
		Category:    alerts.CatSystem,
		Type:        alerts.HintSnmpFailing,
		Title:       "SNMP polling failing on Switch KP-9000",
		Description: "SNMP polling for Switch KP-9000 has failed 3 times",
		Hint:        alerts.HintFor(alerts.HintSnmpFailingRedundant),
		Vars:        vars,
	}
}

// El caso del bug: el evento dice que su pista es la redundante y el push tiene
// que traducir ESA, no la del tipo.
func TestPistaSeTraducePorSuPropioSlug2435(t *testing.T) {
	catalogoDePrueba(t)

	out := LocalizeLang(evSnmp("reporting", alerts.HintSnmpFailingRedundant), "es")
	if out.Hint != "PISTA_REDUNDANTE desactiva el sondeo" {
		t.Fatalf("pista traducida = %q, se esperaba la del slug del evento", out.Hint)
	}
	if out.Description != "El sondeo SNMP de Switch KP-9000 falla, pero sus datos siguen llegando por otra vía" {
		t.Fatalf("descripción = %q", out.Description)
	}
}

// Sin slug de pista en vars (todas las alertas anteriores a esto), el
// comportamiento no cambia: se traduce por el tipo.
func TestSinSlugDePistaSigueTraduciendoPorTipo2435(t *testing.T) {
	catalogoDePrueba(t)

	out := LocalizeLang(evSnmp("", ""), "es")
	if out.Hint != "PISTA_BASE revisa la community" {
		t.Fatalf("pista traducida = %q, se esperaba la del tipo", out.Hint)
	}
}

// Un slug que el catálogo no conoce (servidor nuevo, catálogo viejo) no puede
// dejar la alerta sin pista: cae a la del tipo.
func TestSlugDesconocidoCaeALaPistaDelTipo2435(t *testing.T) {
	catalogoDePrueba(t)

	out := LocalizeLang(evSnmp("reporting", "no-existe-esta-pista"), "es")
	if out.Hint != "PISTA_BASE revisa la community" {
		t.Fatalf("pista traducida = %q, se esperaba el respaldo del tipo", out.Hint)
	}
}
