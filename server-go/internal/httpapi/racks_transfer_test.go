package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/config"
	"github.com/gnacho/netpulse/server-go/internal/db"
	"github.com/gnacho/netpulse/server-go/internal/rack"
)

func newRackTransferServer(t *testing.T) (*server, string) {
	t.Helper()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	dataDir := t.TempDir()
	s := &server{db: d, cfg: &config.Config{DataDir: dataDir}}
	// Un rack con un dispositivo montado: suficiente para export e import.
	r, err := rack.CreateRack(d.DB, rack.Rack{Name: "rack lab", UHeight: 6, Location: "despacho"})
	if err != nil {
		t.Fatalf("CreateRack: %v", err)
	}
	if _, err := rack.AddCable(d.DB, rack.Cable{
		FromMount: "no-existe", FromPort: "a", ToMount: "no-existe2", ToPort: "b",
	}); err == nil {
		t.Fatalf("AddCable a montajes inexistentes no deberia funcionar")
	}
	if err := rack.SaveLayout(d.DB, rack.LayoutChange{
		RackID: r.ID,
		Upsert: []rack.Mount{{ID: "m-blank", FaceplateID: "blank-1u", UStart: 2, ColStart: 0}},
	}); err != nil {
		t.Fatalf("SaveLayout: %v", err)
	}
	return s, dataDir
}

func TestHandleRacksExport(t *testing.T) {
	s, _ := newRackTransferServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/racks/export", nil)
	rec := httptest.NewRecorder()
	s.handleRacksExport(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("export: %d %s", rec.Code, rec.Body.String())
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "netpulse-rack-") || !strings.Contains(cd, ".json") {
		t.Fatalf("Content-Disposition inesperado: %q", cd)
	}
	var doc rack.TransferFile
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("unmarshal export: %v", err)
	}
	if doc.Kind != rack.TransferKind || doc.SchemaVersion != rack.TransferSchemaVersion {
		t.Fatalf("cabecera inesperada: %+v", doc)
	}
	if len(doc.Racks) != 1 || doc.Racks[0].Name != "rack lab" {
		t.Fatalf("racks inesperados: %+v", doc.Racks)
	}
	if doc.AppVersion == "" {
		t.Fatal("appVersion vacio")
	}
	if doc.Redacted {
		t.Fatal("el export normal no va redactado")
	}

	req = httptest.NewRequest(http.MethodGet, "/api/racks/export?redact=1", nil)
	rec = httptest.NewRecorder()
	s.handleRacksExport(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("export redactado: %d %s", rec.Code, rec.Body.String())
	}
	var redacted rack.TransferFile
	if err := json.Unmarshal(rec.Body.Bytes(), &redacted); err != nil {
		t.Fatalf("unmarshal export redactado: %v", err)
	}
	if !redacted.Redacted || redacted.Racks[0].Name != "Rack 1" || redacted.Racks[0].Location != "" {
		t.Fatalf("export redactado inesperado: %+v", redacted.Racks[0])
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "redacted") {
		t.Fatalf("falta redacted en el nombre: %q", cd)
	}
}

func TestHandleRacksImportDryRunAndBackup(t *testing.T) {
	s, dataDir := newRackTransferServer(t)

	// Documento valido nuevo: un rack distinto.
	doc := rack.TransferFile{
		Kind:          rack.TransferKind,
		SchemaVersion: rack.TransferSchemaVersion,
		Racks:         []rack.TransferRack{{ID: "r-new", Name: "rack importado", UHeight: 8}},
		Mounts:        []rack.TransferMount{},
		Cables:        []rack.TransferCable{},
		Profiles:      []rack.TransferProfile{},
	}
	raw, _ := json.Marshal(doc)

	req := httptest.NewRequest(http.MethodPost, "/api/racks/import?mode=replace&dry_run=1", strings.NewReader(string(raw)))
	rec := httptest.NewRecorder()
	s.handleRacksImport(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("dry-run: %d %s", rec.Code, rec.Body.String())
	}
	var resp rackImportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal dry-run: %v", err)
	}
	if !resp.DryRun || resp.Backup != "" || resp.Racks.Created != 1 || resp.Racks.Deleted != 1 {
		t.Fatalf("respuesta dry-run inesperada: %+v", resp)
	}
	racks, _ := rack.ListRacks(s.db.DB)
	if len(racks) != 1 || racks[0].Name != "rack lab" {
		t.Fatalf("el dry-run ha escrito: %+v", racks)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/racks/import?mode=replace", strings.NewReader(string(raw)))
	rec = httptest.NewRecorder()
	s.handleRacksImport(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("import: %d %s", rec.Code, rec.Body.String())
	}
	resp = rackImportResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal import: %v", err)
	}
	if resp.Backup == "" || !strings.HasPrefix(resp.Backup, "rack-import-backup-") {
		t.Fatalf("sin backup previo: %+v", resp)
	}
	backupPath := filepath.Join(dataDir, resp.Backup)
	data, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("backup no escrita: %v", err)
	}
	if !strings.Contains(string(data), "rack lab") {
		t.Fatalf("el backup no contiene el canvas previo: %s", data)
	}
	racks, _ = rack.ListRacks(s.db.DB)
	if len(racks) != 1 || racks[0].Name != "rack importado" {
		t.Fatalf("import no aplicado: %+v", racks)
	}
}

func TestHandleRacksImportRejectsBadFiles(t *testing.T) {
	s, _ := newRackTransferServer(t)
	for _, body := range []string{
		`{"kind":"netpulse-rack","schemaVersion":99}`,
		`{"kind":"netpulse-rack","schemaVersion":1,"racks":[{"id":"r1","name":"","u_height":0}]}`,
		`no es json`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/racks/import?dry_run=1", strings.NewReader(body))
		rec := httptest.NewRecorder()
		s.handleRacksImport(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q: esperaba 400, obtuve %d %s", body, rec.Code, rec.Body.String())
		}
	}
}
