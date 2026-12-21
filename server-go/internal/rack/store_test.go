package rack

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d.DB
}

func createTestRack(t *testing.T, db *sql.DB) Rack {
	t.Helper()
	r, err := CreateRack(db, Rack{Name: "rack-test", UHeight: 12})
	if err != nil {
		t.Fatalf("CreateRack: %v", err)
	}
	return r
}

func TestRackCRUD(t *testing.T) {
	db := openTestDB(t)

	r, err := CreateRack(db, Rack{Name: "lab", UHeight: 24, WidthStandard: Width10, Numbering: NumTopDown, Location: "despacho"})
	if err != nil {
		t.Fatalf("CreateRack: %v", err)
	}
	if r.ID == "" || r.WidthStandard != Width10 {
		t.Fatalf("rack creado incompleto: %+v", r)
	}

	got, err := GetRack(db, r.ID)
	if err != nil || got.Name != "lab" || got.Location != "despacho" {
		t.Fatalf("GetRack: %+v err=%v", got, err)
	}

	got.Name = "lab-2"
	if err := UpdateRack(db, got); err != nil {
		t.Fatalf("UpdateRack: %v", err)
	}

	list, err := ListRacks(db)
	if err != nil || len(list) != 1 || list[0].Name != "lab-2" {
		t.Fatalf("ListRacks: %+v err=%v", list, err)
	}

	if err := DeleteRack(db, r.ID); err != nil {
		t.Fatalf("DeleteRack: %v", err)
	}
	if _, err := GetRack(db, r.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("GetRack tras delete: err=%v", err)
	}
	// Update sobre id inexistente: ErrNoRows.
	if err := UpdateRack(db, got); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("UpdateRack inexistente: err=%v", err)
	}
}

func TestSaveLayoutAtomicAndOverlap(t *testing.T) {
	db := openTestDB(t)
	rack := createTestRack(t, db)

	m1 := Mount{FaceplateID: "blank-half-1u", UStart: 1, ColStart: 0}
	m2 := Mount{FaceplateID: "blank-half-1u", UStart: 1, ColStart: 6}
	if err := SaveLayout(db, LayoutChange{RackID: rack.ID, Upsert: []Mount{m1, m2}}); err != nil {
		t.Fatalf("SaveLayout mitades compartiendo U: %v", err)
	}
	rows, err := ListMountRows(db)
	if err != nil || len(rows) != 2 {
		t.Fatalf("ListMountRows: %d rows err=%v", len(rows), err)
	}

	// Tercera mitad en la misma U: solapa a una de las dos. Debe fallar y NO
	// persistir nada (atomicidad).
	m3 := Mount{UStart: 1, ColStart: 0, Label: "intruso"}
	if err := SaveLayout(db, LayoutChange{RackID: rack.ID, Upsert: []Mount{m3}}); !errors.Is(err, ErrOverlap) {
		t.Fatalf("SaveLayout solape: err=%v", err)
	}
	rows, _ = ListMountRows(db)
	if len(rows) != 2 {
		t.Fatalf("el layout rechazado persistió: %d rows", len(rows))
	}

	// Fuera del rack por arriba: perfil 2U en un rack de 12U con u_start 12.
	tallMAC := macaddr.MustParse("aa:bb:cc:dd:ee:ff")
	tall := Mount{DeviceMAC: tallMAC, UStart: 12, ColStart: 0}
	if err := UpsertProfile(db, DeviceProfile{MAC: tallMAC, UHeight: 2, ColSpan: 12}); err != nil {
		t.Fatalf("UpsertProfile: %v", err)
	}
	if err := SaveLayout(db, LayoutChange{RackID: rack.ID, Upsert: []Mount{tall}}); !errors.Is(err, ErrOverlap) {
		t.Fatalf("SaveLayout fuera de rack: err=%v", err)
	}

	// El montaje del dispositivo creó perfil por defecto; lo comprobamos con
	// un dispositivo nuevo sin perfil.
	noProfileMAC := macaddr.MustParse("11:22:33:44:55:66")
	noProfile := Mount{DeviceMAC: noProfileMAC, UStart: 6, ColStart: 0}
	if err := SaveLayout(db, LayoutChange{RackID: rack.ID, Upsert: []Mount{noProfile}}); err != nil {
		t.Fatalf("SaveLayout dispositivo sin perfil: %v", err)
	}
	p, err := GetProfile(db, noProfileMAC)
	if err != nil || p.UHeight != 1 || p.ColSpan != 12 {
		t.Fatalf("perfil por defecto no creado: %+v err=%v", p, err)
	}

	// Mover un montaje: upsert con id existente en otra posición.
	rows, _ = ListMountRows(db)
	var target string
	for _, m := range rows {
		if m.ColStart == 6 && m.UStart == 1 {
			target = m.ID
		}
	}
	if target == "" {
		t.Fatal("montaje esperado no encontrado")
	}
	mv := Mount{ID: target, UStart: 3, ColStart: 0}
	if err := SaveLayout(db, LayoutChange{RackID: rack.ID, Upsert: []Mount{mv}}); err != nil {
		t.Fatalf("SaveLayout mover: %v", err)
	}
	rows, _ = ListMountRows(db)
	moved := false
	for _, m := range rows {
		if m.ID == target && m.UStart == 3 {
			moved = true
		}
	}
	if !moved {
		t.Fatal("el montaje no se movió")
	}

	// Borrado por id.
	if err := SaveLayout(db, LayoutChange{RackID: rack.ID, Delete: []string{target}}); err != nil {
		t.Fatalf("SaveLayout delete: %v", err)
	}
	rows, _ = ListMountRows(db)
	if len(rows) != 2 {
		t.Fatalf("tras delete hay %d rows; want 2", len(rows))
	}
}

func TestUpdateRackGuardShrinkBelowMounted(t *testing.T) {
	db := openTestDB(t)
	rack := createTestRack(t, db)

	// Montaje 2U con el fondo en U3.
	mac := macaddr.MustParse("aa:bb:cc:dd:ee:f1")
	m := Mount{DeviceMAC: mac, UStart: 2, ColStart: 0}
	if err := UpsertProfile(db, DeviceProfile{MAC: mac, UHeight: 2, ColSpan: 12}); err != nil {
		t.Fatalf("UpsertProfile: %v", err)
	}
	if err := SaveLayout(db, LayoutChange{RackID: rack.ID, Upsert: []Mount{m}}); err != nil {
		t.Fatalf("SaveLayout: %v", err)
	}

	// Reducir a U2: el montaje llega hasta U3 -> debe rechazar.
	rack.UHeight = 2
	if err := UpdateRack(db, rack); !errors.Is(err, ErrOverlap) {
		t.Fatalf("UpdateRack shrink: err=%v; want ErrOverlap", err)
	}
	// Ampliar a U24: válido.
	rack.UHeight = 24
	if err := UpdateRack(db, rack); err != nil {
		t.Fatalf("UpdateRack grow: %v", err)
	}
}

func TestProfileCRUD(t *testing.T) {
	db := openTestDB(t)
	p := DeviceProfile{
		MAC: macaddr.MustParse("aa:bb:cc:00:00:01"), FaceplateID: "server-2u", UHeight: 2, ColSpan: 12,
		Color: "#334455", Ports: []Port{{ID: "eth0", Kind: PortRJ45, X: 0.1, Y: 0.5}},
	}
	if err := UpsertProfile(db, p); err != nil {
		t.Fatalf("UpsertProfile: %v", err)
	}
	got, err := GetProfile(db, p.MAC)
	if err != nil {
		t.Fatalf("GetProfile: %v", err)
	}
	if got.UHeight != 2 || len(got.Ports) != 1 || got.Ports[0].ID != "eth0" {
		t.Fatalf("perfil redondeado mal: %+v", got)
	}
	// Upsert actualiza.
	p.Color = "#000000"
	if err := UpsertProfile(db, p); err != nil {
		t.Fatalf("UpsertProfile update: %v", err)
	}
	got, _ = GetProfile(db, p.MAC)
	if got.Color != "#000000" {
		t.Fatalf("update no aplicado: %+v", got)
	}
	list, err := ListProfiles(db)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListProfiles: %v err=%v", list, err)
	}
}

func TestCablesCapacityAndCascade(t *testing.T) {
	db := openTestDB(t)
	rack := createTestRack(t, db)

	// Dos switches con perfil con puertos sembrados.
	sw1 := macaddr.MustParse("AA:BB:CC:00:00:01")
	sw2 := macaddr.MustParse("AA:BB:CC:00:00:02")
	for i, mac := range []macaddr.MAC{sw1, sw2} {
		if err := UpsertProfile(db, DeviceProfile{MAC: mac, UHeight: 1, ColSpan: 12,
			Ports: []Port{{ID: "eth0", Kind: PortRJ45}, {ID: "eth1", Kind: PortRJ45}}}); err != nil {
			t.Fatalf("UpsertProfile: %v", err)
		}
		if err := SaveLayout(db, LayoutChange{RackID: rack.ID, Upsert: []Mount{{DeviceMAC: mac, UStart: i + 1, ColStart: 0}}}); err != nil {
			t.Fatalf("SaveLayout: %v", err)
		}
	}
	// Un patch panel (accesorio pass-through).
	if err := SaveLayout(db, LayoutChange{RackID: rack.ID, Upsert: []Mount{{FaceplateID: "patch-panel-1u", UStart: 3, ColStart: 0}}}); err != nil {
		t.Fatalf("SaveLayout patch panel: %v", err)
	}
	rows, _ := ListMountRows(db)
	var mSw1, mSw2, mPP string
	for _, m := range rows {
		switch {
		case m.DeviceMAC == sw1:
			mSw1 = m.ID
		case m.DeviceMAC == sw2:
			mSw2 = m.ID
		case m.FaceplateID == "patch-panel-1u":
			mPP = m.ID
		}
	}

	// Cable válido sw1:eth0 -> sw2:eth0.
	c, err := AddCable(db, Cable{FromMount: mSw1, FromPort: "eth0", ToMount: mSw2, ToPort: "eth0"})
	if err != nil {
		t.Fatalf("AddCable: %v", err)
	}
	// Segundo cable sobre el mismo puerto: capacidad 1.
	if _, err := AddCable(db, Cable{FromMount: mSw1, FromPort: "eth0", ToMount: mSw2, ToPort: "eth1"}); !errors.Is(err, ErrPortBusy) {
		t.Fatalf("puerto ocupado: err=%v", err)
	}
	// Puerto no declarado por el dispositivo.
	if _, err := AddCable(db, Cable{FromMount: mSw1, FromPort: "eth9", ToMount: mSw2, ToPort: "eth1"}); !errors.Is(err, ErrUnknownPort) {
		t.Fatalf("puerto no declarado: err=%v", err)
	}
	// Montaje inexistente.
	if _, err := AddCable(db, Cable{FromMount: "nope", FromPort: "eth0", ToMount: mSw2, ToPort: "eth1"}); !errors.Is(err, ErrUnknownMount) {
		t.Fatalf("montaje inexistente: err=%v", err)
	}
	// Patch panel: admite 2 cables en el mismo puerto.
	if _, err := AddCable(db, Cable{FromMount: mSw1, FromPort: "eth1", ToMount: mPP, ToPort: "1"}); err != nil {
		t.Fatalf("patch panel primer cable: %v", err)
	}
	if _, err := AddCable(db, Cable{FromMount: mSw2, FromPort: "eth1", ToMount: mPP, ToPort: "1"}); err != nil {
		t.Fatalf("patch panel segundo cable: %v", err)
	}
	if _, err := AddCable(db, Cable{FromMount: mPP, FromPort: "1", ToMount: mPP, ToPort: "1"}); !errors.Is(err, ErrPortBusy) {
		t.Fatalf("patch panel tercer cable: err=%v", err)
	}

	cables, err := ListCables(db)
	if err != nil || len(cables) != 3 {
		t.Fatalf("ListCables: %d err=%v", len(cables), err)
	}
	if err := DeleteCable(db, c.ID); err != nil {
		t.Fatalf("DeleteCable: %v", err)
	}

	// Cascada: borrar el rack se lleva montajes y cables.
	if err := DeleteRack(db, rack.ID); err != nil {
		t.Fatalf("DeleteRack: %v", err)
	}
	cables, _ = ListCables(db)
	if len(cables) != 0 {
		t.Fatalf("cables huérfanos tras DeleteRack: %d", len(cables))
	}
	rows, _ = ListMountRows(db)
	if len(rows) != 0 {
		t.Fatalf("mounts huérfanos tras DeleteRack: %d", len(rows))
	}
}

// TestSaveLayoutAndProfileJoinAcrossCases comprueba que guardar un perfil y un
// montaje con distinto formato/caja de MAC normaliza ambos a la forma canónica
// sin duplicar filas en device_rack_profile ni perder el JOIN de la huella.
func TestSaveLayoutAndProfileJoinAcrossCases(t *testing.T) {
	db := openTestDB(t)
	rack := createTestRack(t, db)
	wantMAC := macaddr.MustParse("AA:BB:CC:DD:EE:01")

	if err := UpsertProfile(db, DeviceProfile{
		MAC: macaddr.MustParse("aa:bb:cc:dd:ee:01"), FaceplateID: "server-2u", UHeight: 2, ColSpan: 6,
	}); err != nil {
		t.Fatalf("UpsertProfile: %v", err)
	}
	if err := SaveLayout(db, LayoutChange{
		RackID: rack.ID,
		Upsert: []Mount{{DeviceMAC: macaddr.MustParse("AA-BB-CC-DD-EE-01"), UStart: 1, ColStart: 0}},
	}); err != nil {
		t.Fatalf("SaveLayout: %v", err)
	}

	mounts, err := ListMountRows(db)
	if err != nil || len(mounts) != 1 {
		t.Fatalf("ListMountRows: len=%d err=%v", len(mounts), err)
	}
	if mounts[0].DeviceMAC != wantMAC {
		t.Errorf("esperaba DeviceMAC en forma canónica %s, got %q", wantMAC, mounts[0].DeviceMAC)
	}
	if mounts[0].UHeight != 2 || mounts[0].ColSpan != 6 {
		t.Errorf("el montaje no cruzó con el perfil 2Ux6: got %dUx%d", mounts[0].UHeight, mounts[0].ColSpan)
	}

	profiles, err := ListProfiles(db)
	if err != nil || len(profiles) != 1 {
		t.Fatalf("esperaba 1 único perfil sin duplicado por defecto, got %d (err=%v)", len(profiles), err)
	}
	if profiles[0].MAC != wantMAC || profiles[0].UHeight != 2 {
		t.Errorf("perfil inesperado: %+v", profiles[0])
	}
}

// TestUpsertProfileRejectsZeroMAC comprueba que un perfil sin MAC válida
// se rechaza con el error esperado.
func TestUpsertProfileRejectsZeroMAC(t *testing.T) {
	db := openTestDB(t)
	err := UpsertProfile(db, DeviceProfile{UHeight: 1, ColSpan: 12})
	if err == nil || err.Error() != "rack: mac requerida" {
		t.Fatalf("esperaba error 'rack: mac requerida', obtuve %v", err)
	}
}

// TestListProfilesAndMountsSkipCorruptLegacyMAC comprueba que una fila
// heredada con MAC corrupta en SQLite no tumba la lectura del canvas:
// ListProfiles la omite y ListMountRows degrada device_mac a valor cero.
func TestListProfilesAndMountsSkipCorruptLegacyMAC(t *testing.T) {
	db := openTestDB(t)
	rack := createTestRack(t, db)
	validMAC := macaddr.MustParse("AA:BB:CC:DD:EE:09")

	if err := UpsertProfile(db, DeviceProfile{MAC: validMAC, UHeight: 1, ColSpan: 12}); err != nil {
		t.Fatalf("UpsertProfile: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO device_rack_profile (mac, faceplate_id, u_height, col_span, color, ports_json)
		 VALUES ('basura-no-mac', '', 1, 12, '', '[]')`,
	); err != nil {
		t.Fatalf("sembrar perfil corrupto: %v", err)
	}

	profiles, err := ListProfiles(db)
	if err != nil {
		t.Fatalf("ListProfiles falló por fila corrupta: %v", err)
	}
	if len(profiles) != 1 || profiles[0].MAC != validMAC {
		t.Fatalf("esperaba solo el perfil válido %s, obtuve %+v", validMAC, profiles)
	}

	if _, err := db.Exec(
		`INSERT INTO rack_mounts (id, rack_id, device_mac, faceplate_id, u_start, col_start, label, status_pin, port_visibility)
		 VALUES ('m-corrupt', ?, 'basura-no-mac', '', 1, 0, 'legacy', 0, '')`,
		rack.ID,
	); err != nil {
		t.Fatalf("sembrar montaje corrupto: %v", err)
	}
	mounts, err := ListMountRows(db)
	if err != nil {
		t.Fatalf("ListMountRows falló por device_mac corrupta: %v", err)
	}
	if len(mounts) != 1 || mounts[0].ID != "m-corrupt" || mounts[0].DeviceMAC.IsValid() {
		t.Fatalf("esperaba montaje m-corrupt con MAC vacía, obtuve %+v", mounts)
	}
}

// TestSaveLayoutAccessoryStoresNullMAC comprueba contra SQLite que un montaje
// sin dispositivo guarda device_mac como NULL (NULLIF sobre la cadena vacía
// del valor cero) y se relee como accesorio, y que uno con dispositivo guarda
// su MAC.
func TestSaveLayoutAccessoryStoresNullMAC(t *testing.T) {
	db := openTestDB(t)
	rack := createTestRack(t, db)
	devMAC := macaddr.MustParse("02:00:00:00:00:01")

	accessory := Mount{FaceplateID: "blank-half-1u", UStart: 1, ColStart: 0}
	device := Mount{DeviceMAC: devMAC, UStart: 3, ColStart: 0}
	if err := SaveLayout(db, LayoutChange{RackID: rack.ID, Upsert: []Mount{accessory, device}}); err != nil {
		t.Fatalf("SaveLayout: %v", err)
	}

	var nulls, withMAC int
	if err := db.QueryRow(`SELECT COUNT(*) FILTER (WHERE device_mac IS NULL), COUNT(*) FILTER (WHERE device_mac = ?) FROM rack_mounts`, devMAC.String()).Scan(&nulls, &withMAC); err != nil {
		t.Fatalf("contar device_mac: %v", err)
	}
	if nulls != 1 || withMAC != 1 {
		t.Fatalf("device_mac: %d NULL y %d con MAC, esperaba 1 y 1", nulls, withMAC)
	}

	rows, err := ListMountRows(db)
	if err != nil || len(rows) != 2 {
		t.Fatalf("ListMountRows: %+v err=%v", rows, err)
	}
	for _, r := range rows {
		switch r.UStart {
		case 1:
			if r.DeviceMAC.IsValid() {
				t.Errorf("el accesorio se releyó con MAC %v", r.DeviceMAC)
			}
		case 3:
			if r.DeviceMAC != devMAC {
				t.Errorf("el dispositivo se releyó con MAC %v, esperaba %v", r.DeviceMAC, devMAC)
			}
		}
	}
}
