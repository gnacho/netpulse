// racks_transfer.go - export/import portable del canvas del rack (#2590).
//
// GET  /api/racks/export           documento JSON (cualquier sesion, como GET /api/racks)
// GET  /api/racks/export?redact=1  documento sin MACs, etiquetas ni ubicaciones
// POST /api/racks/import?mode=merge|replace&dry_run=1  (solo admin)
//
// Antes de escribir se guarda una copia del canvas actual en DataDir
// (rack-import-backup-<ts>.json, 0600). El import es atomico en SQLite.
package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/rack"
)

// rackImportResponse anade al informe el nombre del backup previo (si se escribio).
type rackImportResponse struct {
	rack.ImportReport
	Backup string `json:"backup,omitempty"`
}

func (s *server) handleRacksExport(w http.ResponseWriter, r *http.Request) {
	redact := false
	switch strings.ToLower(r.URL.Query().Get("redact")) {
	case "1", "true", "yes":
		redact = true
	}
	f, err := rack.Export(s.db.DB, rack.ExportOptions{
		Redact:     redact,
		AppVersion: Version,
		Now:        time.Now().UTC(),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	name := fmt.Sprintf("netpulse-rack-%s.json", f.ExportedAt[:10])
	if redact {
		name = fmt.Sprintf("netpulse-rack-redacted-%s.json", f.ExportedAt[:10])
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	writeJSON(w, http.StatusOK, f)
}

func (s *server) handleRacksImport(w http.ResponseWriter, r *http.Request) {
	mode := r.URL.Query().Get("mode")
	if mode == "" {
		mode = rack.ImportMerge
	}
	dryRun := false
	switch strings.ToLower(r.URL.Query().Get("dry_run")) {
	case "1", "true", "yes":
		dryRun = true
	}
	var doc rack.TransferFile
	if st := readJSONBody(w, r, &doc); st != 0 {
		writeBodyError(w, st, "invalid_body", "invalid JSON body")
		return
	}
	backup := ""
	if !dryRun {
		prev, err := rack.Export(s.db.DB, rack.ExportOptions{Now: time.Now().UTC()})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		backup, err = s.writeRackImportBackup(prev)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "backup_failed", err.Error())
			return
		}
	}
	rep, err := rack.Import(s.db.DB, doc, mode, dryRun)
	if err != nil {
		switch {
		case errors.Is(err, rack.ErrInvalidTransfer),
			errors.Is(err, rack.ErrUnsupportedSchema),
			errors.Is(err, rack.ErrOverlap),
			errors.Is(err, rack.ErrPortBusy),
			errors.Is(err, rack.ErrUnknownMount),
			errors.Is(err, rack.ErrUnknownPort):
			writeError(w, http.StatusBadRequest, "invalid_import", err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "db_error", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, rackImportResponse{ImportReport: rep, Backup: backup})
}

// writeRackImportBackup deja el canvas actual en un fichero antes de tocar
// nada. Si no hay DataDir o no se puede escribir, el import se aborta.
func (s *server) writeRackImportBackup(f rack.TransferFile) (string, error) {
	dir := ""
	if s.cfg != nil {
		dir = s.cfg.DataDir
	}
	if dir == "" {
		return "", errors.New("rack import: data dir not configured")
	}
	name := "rack-import-backup-" + time.Now().UTC().Format("20060102-150405") + ".json"
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, name), append(raw, '\n'), 0o600); err != nil {
		return "", err
	}
	return name, nil
}
