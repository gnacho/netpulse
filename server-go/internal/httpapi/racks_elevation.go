// racks_elevation.go - elevacion del rack en SVG (#2591).
//
// GET /api/racks/elevation.svg?rack=<id>&theme=dark|light&redact=1&labels=1
// Cualquier sesion, misma frontera de auth que GET /api/racks. rack vacio =
// todos los racks apilados. La conversion a PNG se hace en el navegador.
package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/rack"
)

func (s *server) handleRacksElevation(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	redact := queryBool(q.Get("redact"))
	labels := queryBool(q.Get("labels"))

	// Nombres visibles de dispositivos y unidades de flota: el canvas los usa
	// cuando el montaje no trae label propia. Con redact no se resuelven.
	names := map[macaddr.MAC]string{}
	if !redact {
		if s.lastOv != nil {
			if ov := s.lastOv(); ov != nil {
				for _, ro := range ov.Routers {
					if ro.MAC.IsValid() && ro.Name != "" {
						names[ro.MAC] = ro.Name
					}
				}
			}
		}
		if s.adapter != nil {
			for _, d := range s.adapter.GetDevices(r.Context()) {
				if d.MAC.IsValid() && d.Name != "" {
					names[d.MAC] = d.Name
				}
			}
		}
	}

	svg, err := rack.RenderSVG(s.db.DB, rack.RenderOptions{
		RackID:      q.Get("rack"),
		Theme:       q.Get("theme"),
		Redact:      redact,
		CableLabels: labels,
		Names:       names,
		Now:         time.Now().UTC(),
	})
	if err != nil {
		switch {
		case errors.Is(err, sql.ErrNoRows):
			writeError(w, http.StatusNotFound, "not_found", "rack not found")
		case errors.Is(err, rack.ErrNoRacks):
			writeError(w, http.StatusNotFound, "not_found", "no racks")
		default:
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		}
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(svg)
}

func queryBool(v string) bool {
	switch strings.ToLower(v) {
	case "1", "true", "yes":
		return true
	}
	return false
}
