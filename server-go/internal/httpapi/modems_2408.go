package httpapi

import (
	"net/http"
	"strconv"
	"time"
)

// handleModemSeries: GET /api/routers/{id}/modems/{modem}/series
//
// Señal de un módem móvil (#2408), LTE y 5G por separado. Query: from, to
// (unix s); por defecto, las últimas 24 h. `step` son los segundos que cubre
// cada punto.
func (s *server) handleModemSeries(w http.ResponseWriter, r *http.Request) {
	if s.db == nil || s.db.ModemSeries == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	q := r.URL.Query()
	to := time.Now()
	if ts, err := strconv.ParseInt(q.Get("to"), 10, 64); err == nil {
		to = time.Unix(ts, 0)
	}
	from := to.Add(-24 * time.Hour)
	if ts, err := strconv.ParseInt(q.Get("from"), 10, 64); err == nil {
		from = time.Unix(ts, 0)
	}
	points, step, err := s.db.ModemSeries.Series(r.PathValue("id"), r.PathValue("modem"), from, to)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "query_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"points": points, "step": step})
}
