package routerstore

import (
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/db"
)

// #2269: el sitio es una etiqueta libre por unidad. Se guarda al crear,
// sobrevive a la lectura y se puede editar o limpiar después.
func TestSiteRoundTrip(t *testing.T) {
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	defer d.Close()

	cfg, err := AddRouter(d.DB, AddInput{Name: "rt1", Host: "192.168.1.10", Type: "openwrt", Site: "Casa"})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if cfg.Site != "Casa" {
		t.Fatalf("Site al crear = %q, esperaba %q", cfg.Site, "Casa")
	}

	listed := ListRouters(d.DB)
	if len(listed) != 1 || listed[0].Site != "Casa" {
		t.Fatalf("ListRouters devolvió %+v", listed)
	}

	// Editar el sitio.
	v := "Oficina"
	upd, ok := UpdateRouter(d.DB, cfg.ID, UpdateInput{Site: &v})
	if !ok {
		t.Fatal("UpdateRouter devolvió ok=false")
	}
	if upd.Site != "Oficina" {
		t.Fatalf("Site tras update = %q, esperaba %q", upd.Site, "Oficina")
	}

	// Limpiar el sitio ("" = sin sitio).
	clear := ""
	upd, _ = UpdateRouter(d.DB, cfg.ID, UpdateInput{Site: &clear})
	if upd.Site != "" {
		t.Fatalf("Site tras limpiar = %q, esperaba vacío", upd.Site)
	}
}
