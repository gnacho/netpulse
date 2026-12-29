package rack

import (
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
)

// seedTransferCanvas deja un rack con dos dispositivos, un patch panel y dos
// cables: suficiente para cubrir huellas, perfiles y capacidad pass-through.
func seedTransferCanvas(t *testing.T, db *sql.DB) Rack {
	t.Helper()
	r, err := CreateRack(db, Rack{Name: "rack lab", UHeight: 12, WidthStandard: Width19, Location: "despacho", PositionX: 10, PositionY: 20})
	if err != nil {
		t.Fatalf("CreateRack: %v", err)
	}
	swMAC := macaddr.MustParse("AA:BB:CC:DD:EE:01")
	srvMAC := macaddr.MustParse("AA:BB:CC:DD:EE:02")
	if err := UpsertProfile(db, DeviceProfile{
		MAC: swMAC, FaceplateID: "switch", UHeight: 1, ColSpan: 12, Color: "#112233",
		Ports: []Port{
			{ID: "p1", Kind: PortRJ45, X: 0.3, Y: 0.5, Label: "lan1"},
			{ID: "p2", Kind: PortRJ45, X: 0.4, Y: 0.5, Label: "lan2"},
		},
	}); err != nil {
		t.Fatalf("UpsertProfile switch: %v", err)
	}
	if err := UpsertProfile(db, DeviceProfile{
		MAC: srvMAC, FaceplateID: "server-1u", UHeight: 1, ColSpan: 12,
		Ports: []Port{{ID: "eth0", Kind: PortRJ45, X: 0.3, Y: 0.5}},
	}); err != nil {
		t.Fatalf("UpsertProfile server: %v", err)
	}
	if err := SaveLayout(db, LayoutChange{
		RackID: r.ID,
		Upsert: []Mount{
			{ID: "m-switch", DeviceMAC: swMAC, FaceplateID: "switch", UStart: 1, ColStart: 0, Label: "sw lab"},
			{ID: "m-patch", FaceplateID: "patch-panel-12p", UStart: 3, ColStart: 0, Label: "parcheo"},
			{ID: "m-server", DeviceMAC: srvMAC, FaceplateID: "server-1u", UStart: 5, ColStart: 0},
		},
	}); err != nil {
		t.Fatalf("SaveLayout: %v", err)
	}
	if _, err := AddCable(db, Cable{
		FromMount: "m-switch", FromPort: "p1", ToMount: "m-patch", ToPort: "pp01",
		Type: CableEthernet, Label: "uplink", CreatedAt: 1700000000,
	}); err != nil {
		t.Fatalf("AddCable 1: %v", err)
	}
	if _, err := AddCable(db, Cable{
		FromMount: "m-server", FromPort: "eth0", ToMount: "m-patch", ToPort: "pp02",
		Type: CableEthernet, CreatedAt: 1700000001,
	}); err != nil {
		t.Fatalf("AddCable 2: %v", err)
	}
	return r
}

func TestTransferRoundTrip(t *testing.T) {
	src := openTestDB(t)
	seedTransferCanvas(t, src)
	doc, err := Export(src, ExportOptions{AppVersion: "test", Now: time.Unix(1700000100, 0)})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if doc.Kind != TransferKind || doc.SchemaVersion != TransferSchemaVersion || doc.Redacted {
		t.Fatalf("cabecera inesperada: %+v", doc)
	}
	if len(doc.Racks) != 1 || len(doc.Mounts) != 3 || len(doc.Cables) != 2 || len(doc.Profiles) != 2 {
		t.Fatalf("contenido inesperado: %d racks, %d mounts, %d cables, %d profiles",
			len(doc.Racks), len(doc.Mounts), len(doc.Cables), len(doc.Profiles))
	}

	dst := openTestDB(t)
	rep, err := Import(dst, doc, ImportReplace, false)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if rep.Racks.Created != 1 || rep.Mounts.Created != 3 || rep.Cables.Created != 2 || rep.Profiles.Created != 2 {
		t.Fatalf("informe inesperado: %+v", rep)
	}
	again, err := Export(dst, ExportOptions{})
	if err != nil {
		t.Fatalf("Export destino: %v", err)
	}
	for _, pair := range []struct {
		name string
		a, b any
	}{
		{"racks", doc.Racks, again.Racks},
		{"mounts", doc.Mounts, again.Mounts},
		{"cables", doc.Cables, again.Cables},
		{"profiles", doc.Profiles, again.Profiles},
	} {
		if !reflect.DeepEqual(pair.a, pair.b) {
			t.Errorf("%s no sobreviven al round-trip:\n origen=%+v\n destino=%+v", pair.name, pair.a, pair.b)
		}
	}

	// Reimportar lo mismo (merge) es un no-op contable.
	noop, err := Import(dst, doc, ImportMerge, true)
	if err != nil {
		t.Fatalf("Import merge no-op: %v", err)
	}
	if noop.Racks != (ChangeCounts{}) || noop.Mounts != (ChangeCounts{}) || noop.Cables != (ChangeCounts{}) || noop.Profiles != (ChangeCounts{}) {
		t.Fatalf("merge sobre el mismo estado no deberia tener cambios: %+v", noop)
	}
}

func TestTransferRedacted(t *testing.T) {
	db := openTestDB(t)
	seedTransferCanvas(t, db)
	doc, err := Export(db, ExportOptions{Redact: true})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if !doc.Redacted {
		t.Fatal("redacted deberia ser true")
	}
	if doc.Racks[0].Name != "Rack 1" || doc.Racks[0].Location != "" {
		t.Fatalf("rack sin redactar: %+v", doc.Racks[0])
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	body := string(raw)
	for _, secret := range []string{"AA:BB:CC:DD:EE", "despacho", "sw lab", "uplink", "lan1", "parcheo"} {
		if strings.Contains(body, secret) {
			t.Errorf("el export redactado filtra %q: %s", secret, body)
		}
	}
	if !strings.Contains(body, `"mac":"02:00:00:00:00:01"`) {
		t.Errorf("falta la MAC redactada del primer perfil: %s", body)
	}
	// Las MACs de perfiles y montajes siguen enlazadas.
	byMAC := map[string]string{}
	for _, p := range doc.Profiles {
		byMAC[p.MAC] = p.MAC
	}
	for _, m := range doc.Mounts {
		if m.DeviceMAC != "" && byMAC[m.DeviceMAC] == "" {
			t.Errorf("el montaje %s apunta a una MAC sin perfil redactado: %s", m.ID, m.DeviceMAC)
		}
	}
	// Un export redactado se puede importar tal cual.
	dst := openTestDB(t)
	if _, err := Import(dst, doc, ImportReplace, false); err != nil {
		t.Fatalf("Import redactado: %v", err)
	}
	// Las etiquetas de puertos tambien se vacian.
	for _, p := range doc.Profiles {
		for _, pt := range p.Ports {
			if pt.Label != "" {
				t.Errorf("puerto %s/%s conserva etiqueta %q", p.MAC, pt.ID, pt.Label)
			}
		}
	}
}

func TestTransferMergeKeepsExistingAndReplaceResets(t *testing.T) {
	first := openTestDB(t)
	seedTransferCanvas(t, first)

	second := openTestDB(t)
	r2, err := CreateRack(second, Rack{Name: "rack nuevo", UHeight: 6})
	if err != nil {
		t.Fatalf("CreateRack: %v", err)
	}
	other, err := Export(second, ExportOptions{})
	if err != nil {
		t.Fatalf("Export other: %v", err)
	}

	// Merge: el rack existente se queda y entra el nuevo.
	rep, err := Import(first, other, ImportMerge, false)
	if err != nil {
		t.Fatalf("Import merge: %v", err)
	}
	if rep.Racks.Created != 1 || rep.Racks.Deleted != 0 {
		t.Fatalf("merge inesperado: %+v", rep)
	}
	racks, err := ListRacks(first)
	if err != nil {
		t.Fatal(err)
	}
	if len(racks) != 2 {
		t.Fatalf("merge deberia dejar 2 racks, hay %d", len(racks))
	}
	cables, _ := ListCables(first)
	if len(cables) != 2 {
		t.Fatalf("merge deberia conservar los cables existentes, hay %d", len(cables))
	}

	// Replace: el canvas queda igual al documento.
	rep, err = Import(first, other, ImportReplace, false)
	if err != nil {
		t.Fatalf("Import replace: %v", err)
	}
	if rep.Racks.Deleted != 1 || rep.Cables.Deleted != 2 || rep.Mounts.Deleted != 3 {
		t.Fatalf("replace inesperado: %+v", rep)
	}
	racks, _ = ListRacks(first)
	if len(racks) != 1 || racks[0].ID != r2.ID {
		t.Fatalf("replace deberia dejar solo el rack del documento: %+v", racks)
	}
	if mounts, _ := ListMountRows(first); len(mounts) != 0 {
		t.Fatalf("replace deberia dejar sin montajes el rack nuevo: %+v", mounts)
	}
}

func TestTransferDryRunDoesNotWrite(t *testing.T) {
	db := openTestDB(t)
	doc, err := Export(openTestDBSeed(t), ExportOptions{})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	rep, err := Import(db, doc, ImportReplace, true)
	if err != nil {
		t.Fatalf("Import dry-run: %v", err)
	}
	if !rep.DryRun || rep.Racks.Created != 1 {
		t.Fatalf("informe dry-run inesperado: %+v", rep)
	}
	if racks, _ := ListRacks(db); len(racks) != 0 {
		t.Fatalf("dry-run escribio %d racks", len(racks))
	}
}

func openTestDBSeed(t *testing.T) *sql.DB {
	t.Helper()
	src := openTestDB(t)
	seedTransferCanvas(t, src)
	return src
}

func TestTransferUpdatedCount(t *testing.T) {
	db := openTestDBSeed(t)
	doc, err := Export(db, ExportOptions{})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	doc.Racks[0].Name = "rack renombrado"
	rep, err := Import(db, doc, ImportMerge, true)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if rep.Racks.Updated != 1 || rep.Racks.Created != 0 {
		t.Fatalf("esperaba 1 rack actualizado: %+v", rep)
	}
}

func TestTransferRejectsInvalidFiles(t *testing.T) {
	db := openTestDB(t)

	base, err := Export(openTestDBSeed(t), ExportOptions{})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}

	cases := []struct {
		name string
		mut  func(f *TransferFile)
		want error
	}{
		{"schema futuro", func(f *TransferFile) { f.SchemaVersion = 99 }, ErrUnsupportedSchema},
		{"kind desconocido", func(f *TransferFile) { f.Kind = "otra-cosa" }, ErrInvalidTransfer},
		{"rack duplicado", func(f *TransferFile) { f.Racks = append(f.Racks, f.Racks[0]) }, ErrInvalidTransfer},
		{"mac invalida", func(f *TransferFile) { f.Profiles[0].MAC = "no-es-mac" }, ErrInvalidTransfer},
		{"montaje solapado", func(f *TransferFile) {
			f.Mounts = append(f.Mounts, TransferMount{ID: "m-overlap", RackID: f.Racks[0].ID, FaceplateID: "blank-1u", UStart: 1, ColStart: 0})
		}, ErrOverlap},
		{"rack inexistente", func(f *TransferFile) { f.Mounts[0].RackID = "nope" }, ErrInvalidTransfer},
		{"cable a montaje inexistente", func(f *TransferFile) { f.Cables[0].ToMount = "nope" }, ErrInvalidTransfer},
		{"puerto no declarado", func(f *TransferFile) { f.Cables[0].FromPort = "p99" }, ErrUnknownPort},
		{"puerto ocupado", func(f *TransferFile) {
			f.Cables = append(f.Cables, TransferCable{
				ID: "c-dup", FromMount: "m-switch", FromPort: "p1", ToMount: "m-server", ToPort: "eth0", Type: CableEthernet,
			})
		}, ErrPortBusy},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := base
			doc.Racks = append([]TransferRack{}, base.Racks...)
			doc.Mounts = append([]TransferMount{}, base.Mounts...)
			doc.Cables = append([]TransferCable{}, base.Cables...)
			doc.Profiles = append([]TransferProfile{}, base.Profiles...)
			tc.mut(&doc)
			_, err := Import(db, doc, ImportReplace, true)
			if err == nil {
				t.Fatalf("esperaba error %v, obtuve nil", tc.want)
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("esperaba %v, obtuve %v", tc.want, err)
			}
			if racks, _ := ListRacks(db); len(racks) != 0 {
				t.Fatalf("un documento invalido no debe escribir nada")
			}
		})
	}
}
