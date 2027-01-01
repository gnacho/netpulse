package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/adapters"
	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/rack"
)

func TestHandleRacksElevation(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer d.Close()
	r, err := rack.CreateRack(d.DB, rack.Rack{Name: "rack lab", UHeight: 6, Location: "despacho"})
	if err != nil {
		t.Fatalf("CreateRack: %v", err)
	}
	if err := rack.SaveLayout(d.DB, rack.LayoutChange{
		RackID: r.ID,
		Upsert: []rack.Mount{{ID: "m1", FaceplateID: "blank-1u", UStart: 2, Label: "sw privado"}},
	}); err != nil {
		t.Fatalf("SaveLayout: %v", err)
	}
	s := &server{db: d, lastOv: func() *adapters.Overview { return nil }}

	req := httptest.NewRequest(http.MethodGet, "/api/racks/elevation.svg?theme=light&rack="+r.ID, nil)
	rec := httptest.NewRecorder()
	s.handleRacksElevation(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("elevacion: %d %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "image/svg+xml") {
		t.Fatalf("Content-Type inesperado: %q", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{"<svg", "rack lab", "despacho", "sw privado", `fill="#F3F5F9"`} {
		if !strings.Contains(body, want) {
			t.Errorf("el SVG no contiene %q", want)
		}
	}

	req = httptest.NewRequest(http.MethodGet, "/api/racks/elevation.svg?redact=1", nil)
	rec = httptest.NewRecorder()
	s.handleRacksElevation(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("elevacion redactada: %d %s", rec.Code, rec.Body.String())
	}
	red := rec.Body.String()
	for _, secret := range []string{"rack lab", "despacho", "sw privado"} {
		if strings.Contains(red, secret) {
			t.Errorf("el SVG redactado filtra %q", secret)
		}
	}
	for _, want := range []string{"Rack 1", "Device 1"} {
		if !strings.Contains(red, want) {
			t.Errorf("el SVG redactado no contiene %q", want)
		}
	}

	req = httptest.NewRequest(http.MethodGet, "/api/racks/elevation.svg?rack=no-existe", nil)
	rec = httptest.NewRecorder()
	s.handleRacksElevation(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("rack inexistente: esperaba 404, obtuve %d %s", rec.Code, rec.Body.String())
	}
}
