// transfer.go - export/import portable del canvas del rack (#2590).
//
// Un unico documento JSON versionado lleva racks, montajes, cables y perfiles
// fisicos. El export puede redactar los datos privados (MACs, etiquetas,
// ubicaciones) para compartirlo sin soltar la instalacion. El import valida
// el estado final completo (solapes, referencias, capacidad de puertos) antes
// de escribir y se aplica en una transaccion: o entra entero o no entra.
package rack

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
)

const (
	// TransferKind identifica el documento portable del rack.
	TransferKind = "netpulse-rack"
	// TransferSchemaVersion es la version del formato que se escribe y acepta.
	TransferSchemaVersion = 1

	// ImportMerge conserva lo existente y aplica encima el documento.
	ImportMerge = "merge"
	// ImportReplace deja el canvas exactamente como el documento.
	ImportReplace = "replace"
)

// ErrInvalidTransfer indica un documento mal formado o incoherente.
var ErrInvalidTransfer = errors.New("rack: invalid import file")

// ErrUnsupportedSchema indica un documento de una version futura.
var ErrUnsupportedSchema = errors.New("rack: unsupported export schema version")

// TransferFile es el documento portable del canvas.
type TransferFile struct {
	Kind          string            `json:"kind"`
	SchemaVersion int               `json:"schemaVersion"`
	ExportedAt    string            `json:"exportedAt,omitempty"`
	AppVersion    string            `json:"appVersion,omitempty"`
	Redacted      bool              `json:"redacted"`
	Racks         []TransferRack    `json:"racks"`
	Mounts        []TransferMount   `json:"mounts"`
	Cables        []TransferCable   `json:"cables"`
	Profiles      []TransferProfile `json:"profiles"`
}

// TransferRack es un rack fisico. Mismas claves que el wire de /api/racks.
type TransferRack struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	UHeight       int     `json:"u_height"`
	WidthStandard string  `json:"width_standard"`
	Numbering     string  `json:"numbering"`
	Style         string  `json:"style,omitempty"`
	Location      string  `json:"location,omitempty"`
	PositionX     float64 `json:"position_x"`
	PositionY     float64 `json:"position_y"`
}

// TransferMount es un montaje. La huella (alto y ancho) la da el perfil o el
// catalogo de accesorios, no el montaje.
type TransferMount struct {
	ID             string `json:"id"`
	RackID         string `json:"rack_id"`
	DeviceMAC      string `json:"device_mac,omitempty"`
	FaceplateID    string `json:"faceplate_id"`
	UStart         int    `json:"u_start"`
	ColStart       int    `json:"col_start"`
	Label          string `json:"label,omitempty"`
	StatusPin      string `json:"status_pin,omitempty"`
	PortVisibility string `json:"port_visibility,omitempty"`
}

// TransferCable conecta dos puertos de dos montajes.
type TransferCable struct {
	ID         string `json:"id"`
	FromMount  string `json:"from_mount"`
	FromPort   string `json:"from_port"`
	ToMount    string `json:"to_mount"`
	ToPort     string `json:"to_port"`
	Type       string `json:"type"`
	Label      string `json:"label,omitempty"`
	Properties string `json:"properties,omitempty"`
	Origin     string `json:"origin,omitempty"`
	CreatedAt  int64  `json:"created_at,omitempty"`
}

// TransferProfile es el modelo fisico de un dispositivo (clave MAC).
type TransferProfile struct {
	MAC         string `json:"mac"`
	FaceplateID string `json:"faceplate_id"`
	UHeight     int    `json:"u_height"`
	ColSpan     int    `json:"col_span"`
	Color       string `json:"color,omitempty"`
	Ports       []Port `json:"ports"`
}

// ExportOptions controla el export.
type ExportOptions struct {
	Redact     bool
	AppVersion string
	Now        time.Time
}

// ChangeCounts resume cuantas entradas de un tipo han cambiado.
type ChangeCounts struct {
	Created int `json:"created"`
	Updated int `json:"updated"`
	Deleted int `json:"deleted"`
}

// ImportReport es el resultado (o simulacion) de un import.
type ImportReport struct {
	Mode     string       `json:"mode"`
	DryRun   bool         `json:"dry_run"`
	Racks    ChangeCounts `json:"racks"`
	Mounts   ChangeCounts `json:"mounts"`
	Cables   ChangeCounts `json:"cables"`
	Profiles ChangeCounts `json:"profiles"`
}

// Export lee el estado actual del canvas y lo devuelve como documento
// portable, opcionalmente redactado.
func Export(db *sql.DB, opts ExportOptions) (TransferFile, error) {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	racks, err := ListRacks(db)
	if err != nil {
		return TransferFile{}, err
	}
	mounts, err := ListMountRows(db)
	if err != nil {
		return TransferFile{}, err
	}
	cables, err := ListCables(db)
	if err != nil {
		return TransferFile{}, err
	}
	profiles, err := ListProfiles(db)
	if err != nil {
		return TransferFile{}, err
	}
	f := TransferFile{
		Kind:          TransferKind,
		SchemaVersion: TransferSchemaVersion,
		ExportedAt:    now.UTC().Format(time.RFC3339),
		AppVersion:    opts.AppVersion,
		Racks:         make([]TransferRack, 0, len(racks)),
		Mounts:        make([]TransferMount, 0, len(mounts)),
		Cables:        make([]TransferCable, 0, len(cables)),
		Profiles:      make([]TransferProfile, 0, len(profiles)),
	}
	for _, r := range racks {
		f.Racks = append(f.Racks, TransferRack{
			ID: r.ID, Name: r.Name, UHeight: r.UHeight, WidthStandard: r.WidthStandard,
			Numbering: r.Numbering, Style: r.StyleJSON, Location: r.Location,
			PositionX: r.PositionX, PositionY: r.PositionY,
		})
	}
	for _, m := range mounts {
		f.Mounts = append(f.Mounts, TransferMount{
			ID: m.ID, RackID: m.RackID, DeviceMAC: m.DeviceMAC.String(),
			FaceplateID: m.FaceplateID, UStart: m.UStart, ColStart: m.ColStart,
			Label: m.Label, StatusPin: m.StatusPin, PortVisibility: m.PortVisibility,
		})
	}
	for _, c := range cables {
		f.Cables = append(f.Cables, TransferCable{
			ID: c.ID, FromMount: c.FromMount, FromPort: c.FromPort, ToMount: c.ToMount,
			ToPort: c.ToPort, Type: c.Type, Label: c.Label, Properties: c.PropertiesJSON,
			Origin: c.Origin, CreatedAt: c.CreatedAt,
		})
	}
	for _, p := range profiles {
		ports := p.Ports
		if ports == nil {
			ports = []Port{}
		}
		f.Profiles = append(f.Profiles, TransferProfile{
			MAC: p.MAC.String(), FaceplateID: p.FaceplateID, UHeight: p.UHeight,
			ColSpan: p.ColSpan, Color: p.Color, Ports: ports,
		})
	}
	if opts.Redact {
		f = Redact(f)
	}
	return f, nil
}

// Redact devuelve una copia del documento sin datos privados: nombres de rack
// y ubicaciones genericos, MACs locales deterministas (02:00:00:00:xx:xx),
// etiquetas numeradas y propiedades de cable vacias. La geometria, los
// faceplates y los tipos de cable se conservan para que el dibujo siga
// siendo util.
func Redact(f TransferFile) TransferFile {
	out := f
	out.Redacted = true

	macMap := map[string]string{}
	next := 1
	redactMAC := func(raw string) string {
		if raw == "" {
			return ""
		}
		key := strings.ToUpper(raw)
		if v, ok := macMap[key]; ok {
			return v
		}
		v := fmt.Sprintf("02:00:00:00:%02X:%02X", (next>>8)&0xFF, next&0xFF)
		macMap[key] = v
		next++
		return v
	}

	out.Racks = make([]TransferRack, len(f.Racks))
	for i, r := range f.Racks {
		r.Name = fmt.Sprintf("Rack %d", i+1)
		r.Location = ""
		out.Racks[i] = r
	}
	out.Profiles = make([]TransferProfile, len(f.Profiles))
	for i, p := range f.Profiles {
		p.MAC = redactMAC(p.MAC)
		ports := make([]Port, len(p.Ports))
		for j, pt := range p.Ports {
			pt.Label = ""
			ports[j] = pt
		}
		p.Ports = ports
		out.Profiles[i] = p
	}
	out.Mounts = make([]TransferMount, len(f.Mounts))
	deviceN := 0
	for i, m := range f.Mounts {
		m.DeviceMAC = redactMAC(m.DeviceMAC)
		if m.Label != "" {
			deviceN++
			m.Label = fmt.Sprintf("Device %d", deviceN)
		}
		out.Mounts[i] = m
	}
	out.Cables = make([]TransferCable, len(f.Cables))
	cableN := 0
	for i, c := range f.Cables {
		if c.Label != "" {
			cableN++
			c.Label = fmt.Sprintf("Cable %d", cableN)
		}
		c.Properties = "{}"
		out.Cables[i] = c
	}
	return out
}

// state es el canvas normalizado en memoria (mapas por clave).
type state struct {
	racks    map[string]Rack
	mounts   map[string]Mount
	cables   map[string]Cable
	profiles map[macaddr.MAC]DeviceProfile
}

func emptyState() state {
	return state{
		racks:    map[string]Rack{},
		mounts:   map[string]Mount{},
		cables:   map[string]Cable{},
		profiles: map[macaddr.MAC]DeviceProfile{},
	}
}

func currentState(db *sql.DB) (state, error) {
	st := emptyState()
	racks, err := ListRacks(db)
	if err != nil {
		return st, err
	}
	for _, r := range racks {
		st.racks[r.ID] = r
	}
	mounts, err := ListMountRows(db)
	if err != nil {
		return st, err
	}
	for _, m := range mounts {
		st.mounts[m.ID] = m.Mount
	}
	cables, err := ListCables(db)
	if err != nil {
		return st, err
	}
	for _, c := range cables {
		st.cables[c.ID] = c
	}
	profiles, err := ListProfiles(db)
	if err != nil {
		return st, err
	}
	for _, p := range profiles {
		st.profiles[p.MAC] = p
	}
	return st, nil
}

// normalizeTransfer valida el documento y lo lleva al dominio, aplicando los
// mismos defaults que el store. now se usa solo para cables sin created_at.
func normalizeTransfer(f TransferFile, now time.Time) (state, error) {
	st := emptyState()
	if f.Kind != "" && f.Kind != TransferKind {
		return st, fmt.Errorf("%w: unknown kind %q", ErrInvalidTransfer, f.Kind)
	}
	if f.SchemaVersion != TransferSchemaVersion {
		return st, fmt.Errorf("%w: %d (supported: %d)", ErrUnsupportedSchema, f.SchemaVersion, TransferSchemaVersion)
	}
	for _, r := range f.Racks {
		if r.ID == "" {
			return st, fmt.Errorf("%w: rack without id", ErrInvalidTransfer)
		}
		if _, dup := st.racks[r.ID]; dup {
			return st, fmt.Errorf("%w: duplicated rack %s", ErrInvalidTransfer, r.ID)
		}
		rr := Rack{
			ID: r.ID, Name: r.Name, UHeight: r.UHeight, WidthStandard: r.WidthStandard,
			Numbering: r.Numbering, StyleJSON: r.Style, Location: r.Location,
			PositionX: r.PositionX, PositionY: r.PositionY,
		}
		if rr.WidthStandard == "" {
			rr.WidthStandard = Width19
		}
		if rr.Numbering == "" {
			rr.Numbering = NumBottomUp
		}
		if rr.StyleJSON == "" {
			rr.StyleJSON = "{}"
		}
		if !rr.Valid() {
			return st, fmt.Errorf("%w: invalid rack %s", ErrInvalidTransfer, r.ID)
		}
		st.racks[rr.ID] = rr
	}
	for _, p := range f.Profiles {
		mac, err := macaddr.Parse(p.MAC)
		if err != nil {
			return st, fmt.Errorf("%w: profile with invalid MAC %q", ErrInvalidTransfer, p.MAC)
		}
		if _, dup := st.profiles[mac]; dup {
			return st, fmt.Errorf("%w: duplicated profile %s", ErrInvalidTransfer, mac)
		}
		prof := DeviceProfile{
			MAC: mac, FaceplateID: p.FaceplateID, UHeight: p.UHeight,
			ColSpan: p.ColSpan, Color: p.Color, Ports: p.Ports,
		}
		if prof.UHeight < 1 {
			prof.UHeight = 1
		}
		if prof.ColSpan < 1 {
			prof.ColSpan = RackColumns
		}
		if prof.Ports == nil {
			prof.Ports = []Port{}
		}
		st.profiles[mac] = prof
	}
	for _, m := range f.Mounts {
		if m.ID == "" {
			return st, fmt.Errorf("%w: mount without id", ErrInvalidTransfer)
		}
		if _, dup := st.mounts[m.ID]; dup {
			return st, fmt.Errorf("%w: duplicated mount %s", ErrInvalidTransfer, m.ID)
		}
		var devMAC macaddr.MAC
		if m.DeviceMAC != "" {
			parsed, err := macaddr.Parse(m.DeviceMAC)
			if err != nil {
				return st, fmt.Errorf("%w: mount %s: %v", ErrInvalidTransfer, m.ID, ErrInvalidMAC)
			}
			devMAC = parsed
		}
		mount := Mount{
			ID: m.ID, RackID: m.RackID, DeviceMAC: devMAC, FaceplateID: m.FaceplateID,
			UStart: m.UStart, ColStart: m.ColStart, Label: m.Label,
			StatusPin: m.StatusPin, PortVisibility: m.PortVisibility,
		}
		if mount.StatusPin == "" {
			mount.StatusPin = StatusAuto
		}
		if mount.PortVisibility == "" {
			mount.PortVisibility = "auto"
		}
		st.mounts[mount.ID] = mount
	}
	for _, c := range f.Cables {
		if c.ID == "" {
			return st, fmt.Errorf("%w: cable without id", ErrInvalidTransfer)
		}
		if _, dup := st.cables[c.ID]; dup {
			return st, fmt.Errorf("%w: duplicated cable %s", ErrInvalidTransfer, c.ID)
		}
		cable := Cable{
			ID: c.ID, FromMount: c.FromMount, FromPort: c.FromPort, ToMount: c.ToMount,
			ToPort: c.ToPort, Type: c.Type, Label: c.Label, PropertiesJSON: c.Properties,
			Origin: c.Origin, CreatedAt: c.CreatedAt,
		}
		if cable.Type == "" {
			cable.Type = CableEthernet
		}
		if cable.Origin == "" {
			cable.Origin = OriginManual
		}
		if cable.PropertiesJSON == "" {
			cable.PropertiesJSON = "{}"
		}
		if cable.CreatedAt == 0 {
			cable.CreatedAt = now.Unix()
		}
		st.cables[cable.ID] = cable
	}
	return st, nil
}

// validateState comprueba el estado final completo: montajes dentro de su
// rack y sin solapes, perfiles por defecto para dispositivos sin uno, y
// cables con referencias, puertos declarados y capacidad validos.
func validateState(st *state) error {
	for _, m := range st.mounts {
		if _, ok := st.racks[m.RackID]; !ok {
			return fmt.Errorf("%w: mount %s references unknown rack %s", ErrInvalidTransfer, m.ID, m.RackID)
		}
		if m.DeviceMAC.IsValid() {
			if _, ok := st.profiles[m.DeviceMAC]; !ok {
				// Mismo default que SaveLayout: el dispositivo montado sin
				// perfil se queda con 1U a ancho completo.
				st.profiles[m.DeviceMAC] = DeviceProfile{
					MAC: m.DeviceMAC, UHeight: 1, ColSpan: RackColumns, Ports: []Port{},
				}
			}
		}
	}
	byRack := map[string][]MountRow{}
	for _, m := range st.mounts {
		uHeight, colSpan := AccessorySize(m.FaceplateID)
		if m.DeviceMAC.IsValid() {
			p := st.profiles[m.DeviceMAC]
			uHeight, colSpan = p.UHeight, p.ColSpan
			if uHeight < 1 {
				uHeight = 1
			}
			if colSpan < 1 {
				colSpan = RackColumns
			}
		}
		byRack[m.RackID] = append(byRack[m.RackID], MountRow{Mount: m, UHeight: uHeight, ColSpan: colSpan})
	}
	for rackID, rows := range byRack {
		r := st.racks[rackID]
		if err := validateLayout(r.UHeight, rows); err != nil {
			return err
		}
	}
	// Cables en orden estable para que un fallo sea reproducible.
	cableIDs := make([]string, 0, len(st.cables))
	for id := range st.cables {
		cableIDs = append(cableIDs, id)
	}
	sort.Strings(cableIDs)
	used := map[string]int{}
	for _, id := range cableIDs {
		c := st.cables[id]
		for _, end := range [][2]string{{c.FromMount, c.FromPort}, {c.ToMount, c.ToPort}} {
			m, ok := st.mounts[end[0]]
			if !ok {
				return fmt.Errorf("%w: cable %s references unknown mount %s", ErrInvalidTransfer, c.ID, end[0])
			}
			if m.DeviceMAC.IsValid() {
				if p, ok := st.profiles[m.DeviceMAC]; ok && len(p.Ports) > 0 {
					found := false
					for _, pt := range p.Ports {
						if pt.ID == end[1] {
							found = true
							break
						}
					}
					if !found {
						return fmt.Errorf("%w: cable %s: %w: %s", ErrInvalidTransfer, c.ID, ErrUnknownPort, end[1])
					}
				}
			}
			key := end[0] + "\x00" + end[1]
			used[key]++
			capacity := 1
			if IsPassThrough(m.FaceplateID) {
				capacity = 2
			}
			if used[key] > capacity {
				return fmt.Errorf("%w: cable %s: %w: %s/%s", ErrInvalidTransfer, c.ID, ErrPortBusy, end[0], end[1])
			}
		}
	}
	return nil
}

// Import aplica un documento al canvas. Con dryRun no escribe: devuelve el
// informe de lo que cambiaria. Errores de validacion envuelven ErrInvalidTransfer,
// ErrUnsupportedSchema, ErrOverlap, ErrPortBusy o ErrUnknownPort.
func Import(db *sql.DB, f TransferFile, mode string, dryRun bool) (ImportReport, error) {
	if mode != ImportMerge && mode != ImportReplace {
		return ImportReport{}, fmt.Errorf("%w: unknown mode %q", ErrInvalidTransfer, mode)
	}
	now := time.Now()
	doc, err := normalizeTransfer(f, now)
	if err != nil {
		return ImportReport{}, err
	}
	cur, err := currentState(db)
	if err != nil {
		return ImportReport{}, err
	}

	final := emptyState()
	if mode == ImportMerge {
		for k, v := range cur.racks {
			final.racks[k] = v
		}
		for k, v := range cur.mounts {
			final.mounts[k] = v
		}
		for k, v := range cur.cables {
			final.cables[k] = v
		}
		for k, v := range cur.profiles {
			final.profiles[k] = v
		}
	}
	for k, v := range doc.racks {
		final.racks[k] = v
	}
	for k, v := range doc.mounts {
		final.mounts[k] = v
	}
	for k, v := range doc.cables {
		final.cables[k] = v
	}
	for k, v := range doc.profiles {
		final.profiles[k] = v
	}

	if err := validateState(&final); err != nil {
		return ImportReport{}, err
	}

	rep := ImportReport{
		Mode:     mode,
		DryRun:   dryRun,
		Racks:    diffCounts(cur.racks, final.racks),
		Mounts:   diffCounts(cur.mounts, final.mounts),
		Cables:   diffCounts(cur.cables, final.cables),
		Profiles: diffCounts(cur.profiles, final.profiles),
	}
	if dryRun {
		return rep, nil
	}
	if err := writeState(db, final); err != nil {
		return ImportReport{}, err
	}
	return rep, nil
}

// diffCounts compara dos mapas por clave: alta si no existia, cambio si la
// representacion difiere, y baja si desaparece.
func diffCounts[K comparable, V any](before, after map[K]V) ChangeCounts {
	var out ChangeCounts
	for k, v := range after {
		old, ok := before[k]
		switch {
		case !ok:
			out.Created++
		case !reflect.DeepEqual(old, v):
			out.Updated++
		}
	}
	for k := range before {
		if _, ok := after[k]; !ok {
			out.Deleted++
		}
	}
	return out
}

// writeState reconstruye el canvas entero dentro de una transaccion. El
// estado final ya esta validado, y reescribir todo evita diferencias entre
// merge y replace.
func writeState(db *sql.DB, st state) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`DELETE FROM rack_cables`,
		`DELETE FROM rack_mounts`,
		`DELETE FROM racks`,
		`DELETE FROM device_rack_profile`,
	} {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	macs := make([]macaddr.MAC, 0, len(st.profiles))
	for mac := range st.profiles {
		macs = append(macs, mac)
	}
	sort.Slice(macs, func(i, j int) bool { return macs[i].Compare(macs[j]) < 0 })
	for _, mac := range macs {
		p := st.profiles[mac]
		ports := p.Ports
		if ports == nil {
			ports = []Port{}
		}
		raw, err := json.Marshal(ports)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO device_rack_profile (mac, faceplate_id, u_height, col_span, color, ports_json)
			VALUES (?, ?, ?, ?, ?, ?)`, p.MAC, p.FaceplateID, p.UHeight, p.ColSpan, p.Color, string(raw)); err != nil {
			return err
		}
	}
	rackIDs := make([]string, 0, len(st.racks))
	for id := range st.racks {
		rackIDs = append(rackIDs, id)
	}
	sort.Strings(rackIDs)
	for _, id := range rackIDs {
		r := st.racks[id]
		if _, err := tx.Exec(`INSERT INTO racks (id, name, u_height, width_standard, numbering, style_json, location, position_x, position_y)
			VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?)`,
			r.ID, r.Name, r.UHeight, r.WidthStandard, r.Numbering, r.StyleJSON, r.Location, r.PositionX, r.PositionY); err != nil {
			return err
		}
	}
	mountIDs := make([]string, 0, len(st.mounts))
	for id := range st.mounts {
		mountIDs = append(mountIDs, id)
	}
	sort.Strings(mountIDs)
	for _, id := range mountIDs {
		m := st.mounts[id]
		if _, err := tx.Exec(`INSERT INTO rack_mounts (id, rack_id, device_mac, faceplate_id, u_start, col_start, label, status_pin, port_visibility)
			VALUES (?, ?, NULLIF(?, ''), ?, ?, ?, NULLIF(?, ''), ?, ?)`,
			m.ID, m.RackID, m.DeviceMAC, m.FaceplateID, m.UStart, m.ColStart, m.Label, m.StatusPin, m.PortVisibility); err != nil {
			return err
		}
	}
	cableIDs := make([]string, 0, len(st.cables))
	for id := range st.cables {
		cableIDs = append(cableIDs, id)
	}
	sort.Strings(cableIDs)
	for _, id := range cableIDs {
		c := st.cables[id]
		if _, err := tx.Exec(`INSERT INTO rack_cables (id, from_mount, from_port, to_mount, to_port, type, label, properties_json, origin, created_at)
			VALUES (?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?, ?, ?)`,
			c.ID, c.FromMount, c.FromPort, c.ToMount, c.ToPort, c.Type, c.Label, c.PropertiesJSON, c.Origin, c.CreatedAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}
