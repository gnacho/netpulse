package rack

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
)

func TestRenderSVG(t *testing.T) {
	db := openTestDB(t)
	r := seedTransferCanvas(t, db)

	svg, err := RenderSVG(db, RenderOptions{RackID: r.ID, Theme: "dark", CableLabels: true})
	if err != nil {
		t.Fatalf("RenderSVG: %v", err)
	}
	body := string(svg)
	for _, want := range []string{
		`<svg xmlns="http://www.w3.org/2000/svg"`,
		`fill="#070B12"`,
		"rack lab",
		"despacho",
		"sw lab",
		">12</text>", // numeracion U (12U)
		"lan1",       // label de boca del perfil
		"uplink",     // label de cable
	} {
		if !strings.Contains(body, want) {
			t.Errorf("el SVG no contiene %q", want)
		}
	}
	if n := strings.Count(body, `fill="none" stroke=`); n != 2 {
		t.Errorf("esperaba 2 cables dibujados, hay %d", n)
	}
	if !strings.Contains(body, `height="6" rx="1.5"`) {
		t.Errorf("faltan los jacks de puerto")
	}

	// Sin etiquetas de cable.
	noLabels, err := RenderSVG(db, RenderOptions{RackID: r.ID, Theme: "dark"})
	if err != nil {
		t.Fatalf("RenderSVG sin labels: %v", err)
	}
	if strings.Contains(string(noLabels), "uplink") {
		t.Errorf("CableLabels=false no deberia pintar la etiqueta del cable")
	}

	// Tema claro.
	light, err := RenderSVG(db, RenderOptions{RackID: r.ID, Theme: "light"})
	if err != nil {
		t.Fatalf("RenderSVG light: %v", err)
	}
	if !strings.Contains(string(light), `fill="#F3F5F9"`) {
		t.Errorf("el tema claro no usa su fondo")
	}

	// Redaccion: sin datos privados y con placeholders.
	red, err := RenderSVG(db, RenderOptions{RackID: r.ID, Redact: true, CableLabels: true})
	if err != nil {
		t.Fatalf("RenderSVG redactado: %v", err)
	}
	redBody := string(red)
	for _, secret := range []string{"rack lab", "despacho", "sw lab", "lan1", "uplink", "parcheo"} {
		if strings.Contains(redBody, secret) {
			t.Errorf("la imagen redactada filtra %q", secret)
		}
	}
	for _, want := range []string{"Rack 1", "Device 1", "Device 2", "Cable 1"} {
		if !strings.Contains(redBody, want) {
			t.Errorf("la imagen redactada no contiene %q", want)
		}
	}
}

func TestRenderSVGAllRacks(t *testing.T) {
	db := openTestDB(t)
	r1 := seedTransferCanvas(t, db)
	if _, err := CreateRack(db, Rack{Name: "rack dos", UHeight: 6}); err != nil {
		t.Fatalf("CreateRack: %v", err)
	}
	svg, err := RenderSVG(db, RenderOptions{Theme: "dark"})
	if err != nil {
		t.Fatalf("RenderSVG all: %v", err)
	}
	body := string(svg)
	if !strings.Contains(body, r1.Name) || !strings.Contains(body, "rack dos") {
		t.Errorf("faltan racks en la vista de todos")
	}
	// Dos cabeceras de rack => dos marcos con rx=6.
	if n := strings.Count(body, `rx="6" fill=`); n != 2 {
		t.Errorf("esperaba 2 marcos de rack, hay %d", n)
	}
	// La vista de todos es mas alta que la de uno.
	one, _ := RenderSVG(db, RenderOptions{RackID: r1.ID})
	if len(body) <= len(string(one)) {
		t.Errorf("la vista de todos deberia ser mayor que la de un rack")
	}
}

func TestRenderSVGErrors(t *testing.T) {
	db := openTestDB(t)
	if _, err := RenderSVG(db, RenderOptions{}); !errors.Is(err, ErrNoRacks) {
		t.Fatalf("esperaba ErrNoRacks, obtuve %v", err)
	}
	seedTransferCanvas(t, db)
	if _, err := RenderSVG(db, RenderOptions{RackID: "no-existe"}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("esperaba sql.ErrNoRows, obtuve %v", err)
	}
}
