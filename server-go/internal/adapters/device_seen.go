package adapters

import (
	"errors"
	"fmt"
	"log"
	"net"
	"strings"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/alerts"
)

// device_seen.go — seguimiento first/last seen de clientes (#954).
//
// noteDevicesSeen se llama una vez por ciclo del poller con TODOS los
// clientes y persiste, en una sola transacción, la primera vez (alta) y la
// última vez (cada ciclo online) que se vio cada MAC. applyDeviceSeen
// rellena FirstSeenMs/LastSeenMs del payload final leyendo la tabla de una
// vez (sin N+1). Con db nil (demo/tests sin BD) ambos son no-op y los campos
// quedan ausentes, como hasta ahora.

// noteDevicesSeen upsert de las MACs online en device_seen (#954): alta con
// first_seen=last_seen=now; las ya conocidas solo actualizan last_seen.
// #1145: guarda también el último nombre conocido (hostname de lease o nombre
// visible) para que un cliente que deje de verse conserve su nombre en la
// lista (el nombre nuevo pisa al viejo solo si no es vacío). Una MAC nunca se
// guarda como nombre (isMACLike, #1315): el registro recuerda nombres, no
// identidades. Lo mismo para el tipo inferido: solo valores no genéricos y
// nunca overrides manuales (#1315, stickiness del tipo al expirar el lease).
// saneIP: nil si el valor no es una IP (#1278). Algunas fuentes reportan
// el hostname con formato MAC-con-guiones en el campo ip y acaba pintándose
// en la columna IP de la tabla.
func saneIP(ip string) string {
	if ip == "" {
		return ""
	}
	if net.ParseIP(ip) == nil {
		return ""
	}
	return ip
}

// #1315: una MAC no es un nombre. El fallback del server sin hostname es la
// propia MAC (en la MAC del dispositivo o, con MACs enlazadas #1151, en la
// de una alias) y el registro existe para recordar NOMBRES: persistir una
// MAC contaminaría la restauración (#1315: el hostname mostraba una MAC
// enlazada en formato guionado). Acepta los dos formatos (dashes/colons) en
// cualquier mayúscula. Exige 17 caracteres (con separadores) para no tratar
// un hostname de 12 dígitos hex como si fuera una MAC.
func isMACLike(v string) bool {
	_, err := macaddr.ParseSeparated(v)
	return err == nil
}

// #1315: stickiness del tipo inferido. Al expirar el lease la clasificación
// viva se rehace con el nombre ya degradado (la MAC) y vuelve a caer en
// "desconocido", perdiendo el icono que el cliente llevaba. Se persiste el
// último tipo INFERIDO (nunca un override manual: esos ya sobreviven porque
// se aplican en cada ciclo) y se conserva mientras la inferencia viva dé el
// genérico. "" cuando no hay nada que conservar.
func inferredDeviceType(d Device) string {
	if d.TypeOverride != "" || d.Type == "" || d.Type == "desconocido" {
		return ""
	}
	return d.Type
}

// filterTombstoned (#1292): quita de la LISTA FINAL las MACs enterradas.
// Una fuente viva (una estación stale del AP) puede seguir emitiéndolas en
// cada ciclo sin que pasen por device_seen (ni first_seen ni last_seen):
// el filtro del registro no basta, la lista misma se filtra.
// #1307: el mismo razonamiento aplica a las MACs propias de flota (base,
// bridge y BSSID de radios): aunque el purge las borre del registro, la
// fuente viva las re-emitiría como cliente nuevo en el mismo ciclo.
func (l *Live) filterTombstoned(devices []Device) []Device {
	if l.db == nil || len(devices) == 0 {
		return devices
	}
	tomb, err := l.db.DeletedClients()
	if err != nil {
		tomb = map[macaddr.MAC]bool{}
	}
	// #1984: si el cliente vuelve con una IP real, el borrado se levanta.
	l.reviveTombstoned(tomb, devices)
	fleet := l.fleetSeenMACs()
	if len(tomb) == 0 && len(fleet) == 0 {
		return devices
	}
	out := devices[:0]
	for _, d := range devices {
		if tomb[d.MAC] || fleet[d.MAC] {
			continue
		}
		out = append(out, d)
	}
	return out
}

// reviveTombstoned (#1984): levanta la lapida de un cliente borrado a mano
// cuando vuelve a verse con evidencia real de presencia, es decir con una IP
// de lease o ARP. La entrada cacheada de una estacion en el AP no trae IP, que
// es justo lo que protegia el borrado desde #1278. Best effort: un fallo de la
// BD deja la lapida como estaba.
func (l *Live) reviveTombstoned(tomb map[macaddr.MAC]bool, devices []Device) {
	if l.db == nil || len(tomb) == 0 || len(devices) == 0 {
		return
	}
	for _, d := range devices {
		if !d.Online || saneIP(d.IP) == "" {
			continue
		}
		if !tomb[d.MAC] {
			continue
		}
		if err := l.db.DeleteDeletedClient(d.MAC); err != nil {
			continue
		}
		delete(tomb, d.MAC)
	}
}

// fleetSeenMACs (#1278/#1307): MACs propias de la flota que nunca deben
// tratarse como clientes - MAC base de cada unidad (tabla routers), MAC de
// bridge del último push de cada agente (la "mgmt" que los switches aprenden
// por FDB) y BSSID de cada radio (#1307, p.ej. ap1-phy1-mac-addr: los AP se
// ven a sí mismos como estaciones stale). La usa filterTombstoned para
// retirarlas de la lista final.
func (l *Live) fleetSeenMACs() map[macaddr.MAC]bool {
	macs := map[macaddr.MAC]bool{}
	// MAC base de cada unidad (tabla routers).
	if l.db != nil {
		if rows, err := l.db.Query("SELECT mac FROM routers WHERE mac IS NOT NULL AND mac != ''"); err == nil {
			for rows.Next() {
				var m macaddr.MAC
				if err := rows.Scan(&m); err == nil {
					macs[m] = true
				}
			}
			rows.Close()
		}
	}
	l.mu.Lock()
	for _, p := range l.lastPolled {
		if m, ok := macaddr.ParseOrWarn(macWarn, "device_seen.br_mac", p.brMac); ok {
			macs[m] = true
		}
		for _, r := range p.radios {
			if r.BSSID.IsValid() {
				macs[r.BSSID] = true
			}
		}
	}
	l.mu.Unlock()
	return macs
}

// purgeSeenMACs borra de device_seen las MACs que seguro no son clientes
// (flota, sondas BLA, segmento WAN y peer de la ruta por defecto del
// gateway). No trocea el IN: modernc.org/sqlite compila con
// SQLITE_MAX_VARIABLE_NUMBER=32766.
func (l *Live) purgeSeenMACs(macs map[macaddr.MAC]bool) {
	if l.db == nil || len(macs) == 0 {
		return
	}
	args := make([]any, 0, len(macs))
	for m := range macs {
		if m.IsValid() {
			args = append(args, m)
		}
	}
	if len(args) == 0 {
		return
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")
	if _, err := l.db.Exec("DELETE FROM device_seen WHERE mac IN ("+placeholders+")", args...); err != nil {
		log.Printf("[netpulse] device_seen: purge failed: %v", err)
	}
}

// noteDevicesSeen actualiza el registro (#954) y devuelve los clientes que
// entran en él por PRIMERA vez y YA tienen nombre (#1323): son el hueco que
// "unknown-device" no cubre (un cliente nuevo con hostname/reserva DHCP
// resuelve nombre en el primer tick y nunca es "desconocido").
//
// Anti-avalancha: si la tabla estaba VACÍA al entrar (primer arranque del
// server o BD nueva), todo lo online es "la red existente" - se siembra el
// registro en silencio y no se devuelve nada. Con tabla poblada (reinicio
// normal), las MACs nuevas sí se devuelven para alertar.
func (l *Live) noteDevicesSeen(devices []Device, nowMs int64) []Device {
	if l.db == nil {
		return nil
	}
	tomb, err := l.db.DeletedClients()
	if err != nil {
		tomb = map[macaddr.MAC]bool{}
	}
	// #1984: un cliente borrado que vuelve a tener IP (lease o ARP) se da de
	// alta otra vez; el borrado es un olvido, no un baneo.
	l.reviveTombstoned(tomb, devices)
	// MACs ya registradas: la diferencia serán las verdaderamente nuevas.
	// Conservamos también la identidad retenida para que un placeholder que
	// reaparece sin mDNS no pise el nombre y el tipo buenos del registro.
	existing := map[macaddr.MAC]bool{}
	retainedNames := map[macaddr.MAC]string{}
	retainedSources := map[macaddr.MAC]string{}
	if rows, err := l.db.Query("SELECT mac, COALESCE(name, ''), COALESCE(name_source, '') FROM device_seen"); err == nil {
		for rows.Next() {
			var m macaddr.MAC
			var name, source string
			if rows.Scan(&m, &name, &source) == nil && m.IsValid() {
				existing[m] = true
				retainedNames[m] = name
				retainedSources[m] = source
			}
		}
		rows.Close()
	}
	tableWasEmpty := len(existing) == 0
	tx, err := l.db.DB.Begin()
	if err != nil {
		return nil
	}
	defer tx.Rollback() //nolint:errcheck // no-op tras Commit
	stmt, err := tx.Prepare(`INSERT INTO device_seen (mac, first_seen, last_seen, name, ip, device_type, name_source) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(mac) DO UPDATE SET last_seen = excluded.last_seen,
			name = CASE WHEN excluded.name != '' THEN excluded.name ELSE device_seen.name END,
			ip = CASE WHEN excluded.ip != '' THEN excluded.ip ELSE device_seen.ip END,
			device_type = CASE WHEN excluded.device_type != '' THEN excluded.device_type ELSE device_seen.device_type END,
			name_source = CASE WHEN excluded.name_source != '' THEN excluded.name_source ELSE device_seen.name_source END`)
	if err != nil {
		return nil
	}
	defer stmt.Close()
	var firstTimers []Device
	for _, d := range devices {
		if !d.Online || !d.MAC.IsValid() {
			continue
		}
		// #2183: los vecinos del segmento WAN (ISP, CPE de otros abonados)
		// no son clientes de esta red: no entran en el registro, así que
		// tampoco generan "cliente nuevo" ni fantasmas al desaparecer.
		if d.WanSide {
			continue
		}
		if tomb[d.MAC] {
			continue // #1278: borrado a mano, no re-alta (ni re-aviso, #1290)
		}
		name := d.Hostname
		if isMACLike(name) || (isGeneratedDeviceName(name) && !d.namePinned) {
			name = ""
		}
		if name == "" && d.Name != "" && !isMACLike(d.Name) && (!isGeneratedDeviceName(d.Name) || d.namePinned) {
			name = d.Name
		}
		deviceType := inferredDeviceType(d)
		nameSource := d.NameSource
		if nameSource == "" && name != "" && retainedNames[d.MAC] == name && retainedSources[d.MAC] != "" {
			nameSource = retainedSources[d.MAC]
		}
		if name == "" && !d.namePinned && isGeneratedDeviceName(d.Name) && retainedNames[d.MAC] != "" && !isGeneratedDeviceName(retainedNames[d.MAC]) {
			// A transient loss of mDNS brought the DHCP placeholder back. Empty
			// name and type make the upsert keep the better retained identity.
			deviceType = ""
			nameSource = ""
		}
		// #1818: el alta guarda el primer avistamiento real, no el del ciclo en
		// que el cliente supero el minuto de permanencia.
		first := nowMs
		if d.FirstSeenMs > 0 && d.FirstSeenMs < nowMs {
			first = d.FirstSeenMs
		}
		if _, err := stmt.Exec(d.MAC, first, nowMs, name, saneIP(d.IP), deviceType, nameSource); err != nil {
			return nil
		}
		// #1323: primera vez CON nombre (los sin nombre los cubre
		// unknown-device con su gracia; alertar ambos sería duplicar ruido).
		if !existing[d.MAC] && name != "" {
			firstTimers = append(firstTimers, d)
		}
	}
	_ = tx.Commit()
	if tableWasEmpty {
		return nil // siembra silenciosa del primer arranque
	}
	return firstTimers
}

// trackNewClients emite "cliente nuevo visto por primera vez" (#1323) para
// las MACs que acaban de entrar en el registro CON nombre. One-shot por MAC
// (kv new_client_alerted:, misma persistencia que unknown_alerted de #248);
// una MAC que ya alertó como desconocida no re-alertar aquí si luego
// resuelve nombre. Toma l.mu internamente.
func (l *Live) trackNewClients(firstTimers []Device, devices []Device, dists []DistributionNode) {
	if len(firstTimers) == 0 || l.db == nil || l.engine == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	alerted := map[string]bool{}
	if rows, err := l.db.Query(`SELECT key FROM kv WHERE key LIKE 'new_client_alerted:%' OR key LIKE 'unknown_alerted:%'`); err == nil {
		for rows.Next() {
			var k string
			if rows.Scan(&k) == nil {
				alerted[k] = true
			}
		}
		rows.Close()
	}
	for _, d := range firstTimers {
		mac := d.MAC.String()
		if alerted["new_client_alerted:"+mac] || alerted["unknown_alerted:"+mac] {
			continue
		}
		name := d.Name
		if d.Hostname != "" {
			name = d.Hostname
		}
		where, port := l.deviceLocation(d, devices, dists)
		vars := map[string]string{
			"mac": mac, "name": name,
			"router": l.routerDisplayName(d.RouterID),
			"where":  where,
		}
		if d.IP != "" {
			vars["ip"] = d.IP
		}
		if port != "" {
			vars["port"] = port
		}
		desc := fmt.Sprintf("%s (%s) connected for the first time to %s", name, mac, where)
		if d.IP != "" {
			desc = fmt.Sprintf("%s (%s · %s) connected for the first time to %s", name, mac, d.IP, where)
		}
		l.engine.Emit(AlertEvent{
			ID:       "alert-new-client-" + mac,
			Category: alerts.CatClients, Urgent: true,
			Severity:    "info",
			Title:       "New client: " + name,
			Description: desc,
			Hint:        alerts.HintFor(alerts.HintNewClient),
			Type:        alerts.HintNewClient,
			Vars:        vars,
			Time:        "just now", RouterID: d.RouterID,
		})
		_, _ = l.db.Exec("INSERT INTO kv (key, value) VALUES (?, '1') ON CONFLICT(key) DO NOTHING", "new_client_alerted:"+mac)
	}
}

// applyDeviceSeen rellena FirstSeenMs/LastSeenMs de cada dispositivo desde
// device_seen (#954). Los sin fila (nunca vistos online por ESTE server, o
// demo sin BD) quedan a 0 y la app muestra "—". Además fija IsNew e
// IsNewThisWeek leyendo el alta del registro: era la única evidencia de
// "nuevo" que tenía el live y nunca se usó, así que el pill, la lista de la
// semana y deviceTotals.newToday salían siempre vacíos.
func (l *Live) applyDeviceSeen(devices []Device) {
	if l.db == nil || len(devices) == 0 {
		return
	}
	byMac, err := l.seenByMac()
	if err != nil {
		return
	}
	now := l.seenNow()
	for i := range devices {
		if s, ok := byMac[devices[i].MAC]; ok {
			devices[i].FirstSeenMs = s.first
			devices[i].LastSeenMs = s.last
			devices[i].IsNew = s.isNewToday(now)
			devices[i].NewThisWeek = s.isNewThisWeek(now)
			// #1315: la fuente viva pierde nombre e IP cuando el lease DHCP
			// expira (el cliente sigue listado vía estación/ARP/FDB): Name
			// vuelve a ser la MAC y la IP queda vacía. El registro (#1145)
			// conserva el último conocido: lo restauramos. Los ghosts
			// (fuera de la lista viva) ya lo hacen en ghostDevices. El guard
			// es isMACLike (no solo "la propia MAC"): con MACs enlazadas
			// (#1151) el merge puede dejar como nombre la MAC de una alias,
			// que tampoco es un nombre. Los alias/override reales nunca son
			// MAC-shaped, así que siguen sin pisarse.
			restoredGeneratedName := false
			if s.name != "" && !isGeneratedDeviceName(s.name) {
				if isMACLike(devices[i].Name) {
					devices[i].Name = s.name
				} else if isGeneratedDeviceName(devices[i].Name) && !devices[i].namePinned {
					devices[i].Name = s.name
					restoredGeneratedName = true
				}
			}
			if s.name != "" && !isGeneratedDeviceName(s.name) && devices[i].Hostname == "" {
				devices[i].Hostname = s.name
			}
			if s.ip != "" && devices[i].IP == "" {
				devices[i].IP = saneIP(s.ip)
			}
			if s.nameSource != "" {
				devices[i].NameSource = s.nameSource
			}
			// #1315: stickiness del tipo. La clasificación viva se rehizo con
			// el nombre ya degradado y cayó en "desconocido": se conserva el
			// último tipo inferido (no override) del registro. Un override
			// manual manda siempre (va en TypeOverride) y una inferencia viva
			// no genérica ya viaja en Type: el sticky solo rellena el hueco.
			if devices[i].TypeOverride == "" && devices[i].Type == "desconocido" && s.deviceType != "" {
				devices[i].Type = s.deviceType
			}
			if devices[i].TypeOverride == "" && restoredGeneratedName && s.deviceType != "" {
				devices[i].Type = s.deviceType
			}
		}
	}
}

type seenRow struct {
	first, last int64
	name, ip    string
	deviceType  string
	nameSource  string
}

// isNewToday: el registro (#954) se abrió en el día local del server. Mismo
// criterio de "hoy" que el pico de tráfico diario (live.go): arranque del
// día en la zona del server, no ventana móvil de 24 h. first_seen=0 —sin
// fila— nunca es nuevo: la app lo muestra como "—".
func (s seenRow) isNewToday(now time.Time) bool {
	if s.first <= 0 {
		return false
	}
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).UnixMilli()
	return s.first >= startOfDay
}

// isNewThisWeek: el alta cayó en los últimos 7 días (ventana móvil). Es el
// tile "New (7 days)" de la app, que hasta ahora leía isNew —un flag que en
// el canon demo es "hoy", no "7 días"—, así que ambos flags conviven: isNew
// para el pill y el contador de hoy, isNewThisWeek para la semana.
func (s seenRow) isNewThisWeek(now time.Time) bool {
	return s.first > 0 && s.first >= now.Add(-7*24*time.Hour).UnixMilli()
}

// seenNow: reloj del Live con su inyectable (l.now) y fallback al real, para
// que los tests de "hoy" no dependan del calendario.
func (l *Live) seenNow() time.Time {
	if l.now != nil {
		return l.now()
	}
	return time.Now()
}

// countNewToday: clientes cuyo registro se abrió hoy. IsNew lo pone
// applyDeviceSeen (y ghostDevices); en el demo lo suma deviceTotalsOf sobre
// el mismo flag, así que live y demo cuentan lo mismo.
func countNewToday(devices []Device) int {
	n := 0
	for _, d := range devices {
		if d.IsNew {
			n++
		}
	}
	return n
}

// seenByMac carga la tabla device_seen completa (una query, sin N+1).
// #1315: un nombre con forma de MAC (BDs contaminadas por ciclos previos)
// se devuelve vacío: nunca se restaura ni emite una MAC como nombre.
// Las filas corruptas con una MAC inválida se saltan con un aviso para no
// tumbar toda la lectura por un resto heredado.
func (l *Live) seenByMac() (map[macaddr.MAC]seenRow, error) {
	rows, err := l.db.DB.Query(`SELECT mac, first_seen, last_seen, COALESCE(name, ''), COALESCE(ip, ''), COALESCE(device_type, ''), COALESCE(name_source, '') FROM device_seen`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byMac := map[macaddr.MAC]seenRow{}
	for rows.Next() {
		var mac macaddr.MAC
		var s seenRow
		if err := rows.Scan(&mac, &s.first, &s.last, &s.name, &s.ip, &s.deviceType, &s.nameSource); err != nil {
			if errors.Is(err, macaddr.ErrSyntax) {
				log.Printf("[device_seen] skipping row with invalid MAC: %v", err)
				continue
			}
			return nil, err
		}
		if !mac.IsValid() {
			continue
		}
		if isMACLike(s.name) {
			s.name = ""
		}
		byMac[mac] = s
	}
	return byMac, nil
}

// ghostDevices: clientes del registro (device_seen) que ya no aparecen en
// ninguna fuente viva (lease caducado, ARP limpiada, FDB envejecido) y por
// tanto buildDevices no emite. Se listan como offline con su último nombre
// y último seen: retención indefinida (#1145). El front los distingue por
// Online=false y su LastSeenMs antiguo. Omite también las MACs de excluded:
// presentes este tick, pero descartadas como no-clientes por buildDeviceSet.
func (l *Live) ghostDevices(devices []Device, excluded map[macaddr.MAC]bool) []Device {
	if l.db == nil {
		return nil
	}
	live := make(map[macaddr.MAC]bool, len(devices))
	for i := range devices {
		live[devices[i].MAC] = true
	}
	// #1151: una alias enlazada no sale como fantasma propio - su canónico la
	// representa en la lista (si el canónico no está en el registro, la alias
	// se muestra tal cual para no perder al cliente).
	links := l.deviceLinks()
	byMac, err := l.seenByMac()
	if err != nil {
		return nil
	}
	// #1151: aliases registradas de cada canónico (para que la hoja las
	// muestre y permita desenlazarlas).
	revAlias := map[macaddr.MAC][]macaddr.MAC{}
	for alias, canonical := range links {
		if _, registered := byMac[canonical]; registered {
			revAlias[canonical] = append(revAlias[canonical], alias)
		}
	}
	tomb, err := l.db.DeletedClients()
	if err != nil {
		tomb = map[macaddr.MAC]bool{}
	}
	now := l.seenNow()
	overrides := l.loadDeviceOverrides()
	var out []Device
	for mac, s := range byMac {
		if live[mac] || excluded[mac] || tomb[mac] {
			continue // #1278: borrado a mano, excluido o ya vivo, fuera de la lista de fantasmas
		}
		if canonical, linked := links[mac]; linked {
			if _, canonRegistered := byMac[canonical]; canonRegistered {
				continue
			}
		}
		d := Device{
			ID:          mac.DeviceID(),
			MAC:         mac,
			Type:        "desconocido",
			IP:          saneIP(s.ip),
			Online:      false,
			Band:        "—",
			FirstSeenMs: s.first,
			LastSeenMs:  s.last,
			NameSource:  s.nameSource,
			IsNew:       s.isNewToday(now),
			NewThisWeek: s.isNewThisWeek(now),
		}
		// #1315: el fantasma conserva el último tipo inferido (misma
		// stickiness que applyDeviceSeen: al expirar el lease la
		// clasificación viva cae en "desconocido" y sin esto el icono se
		// pierde también en los clientes retenidos).
		if s.deviceType != "" {
			d.Type = s.deviceType
		}
		if s.name != "" {
			d.Hostname = s.name
			d.Name = s.name
		}
		// #437/#797: el override manual manda también en el fantasma offline
		// (icono, nombre y tipo). Sin esto un cliente retenido perdía su icono
		// al caer offline y no reflejaba los cambios hechos estando offline.
		if ov, ok := overrides[mac]; ok {
			if ov.Icon != "" {
				d.IconOverride = ov.Icon
			}
			if ov.Name != "" {
				d.Name = ov.Name
				d.NameOverride = ov.Name
				d.NameSource = "manual"
			}
			if ov.DeviceType != "" {
				d.Type = ov.DeviceType
				d.TypeOverride = ov.DeviceType
			}
			d.NotifyOffline = ov.NotifyOffline
		}
		if aliases := revAlias[mac]; len(aliases) > 0 {
			d.AliasMacs = aliases
		}
		out = append(out, d)
	}
	return out
}
