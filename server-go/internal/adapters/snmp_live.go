package adapters

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math"
	"net"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/alerts"
	"github.com/gnacho/netpulse/server-go/internal/db"
	npsnmp "github.com/gnacho/netpulse/server-go/internal/snmp"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

// snmpSessionConfig traduce la configuración de la unidad al contrato del
// poller. En v1/v2c va la comunidad y en v3 las credenciales USM (#2042):
// mandar las dos cosas no rompe nada, pero deja el error más claro cuando
// falta lo que la versión pide.
func snmpSessionConfig(cfg RouterConfig) npsnmp.Config {
	c := npsnmp.Config{
		Host:    cfg.Host,
		Port:    cfg.SnmpPort,
		Version: npsnmp.ParseVersion(cfg.SnmpVersion),
	}
	if cfg.SnmpVersion == "3" {
		c.V3User = cfg.SnmpV3User
		c.V3SecurityLevel = cfg.SnmpV3SecurityLevel
		c.V3AuthProto = cfg.SnmpV3AuthProto
		c.V3AuthPass = cfg.SnmpV3AuthPass
		c.V3PrivProto = cfg.SnmpV3PrivProto
		c.V3PrivPass = cfg.SnmpV3PrivPass
	} else {
		c.Community = cfg.SnmpCommunity
	}
	return c
}

func (l *Live) pollRouterSNMP(cfg RouterConfig) (*routerPolled, error) {
	// issue #414: si no ha pasado el intervalo configurado, reutiliza el último
	// sondeo real para no martillear al switch con SNMP cada 5 s.
	interval := cfg.SnmpPollInterval
	if interval <= 0 {
		interval = 60
	}
	now := l.now()
	l.mu.Lock()
	last, hasLast := l.lastPolled[cfg.ID]
	lastPoll := l.snmpLastPoll[cfg.ID]
	l.mu.Unlock()
	if hasLast && last != nil && now.Sub(lastPoll) < time.Duration(interval)*time.Second {
		return last, nil
	}

	session, err := npsnmp.NewSession(snmpSessionConfig(cfg))
	if err != nil {
		// #930: error de sesión = fallo del poll SNMP (lastErr + consecFail).
		l.recordSnmpFailure(cfg, err)
		return nil, fmt.Errorf("snmp %s: %w", cfg.Host, err)
	}
	defer npsnmp.CloseSession(session)

	// #2546: un equipo mudo no puede frenar la ronda de toda la flota.
	probeErr := npsnmp.Probe(session)
	sysInfo, sysErr := npsnmp.PollSystem(session)
	if sysErr != nil {
		log.Printf("[netpulse] SNMP system %s: %v", cfg.LogLabel(), sysErr)
	}
	// #1256 + #1725: temperatura del chasis en switches MikroTik. Se lee la
	// health table por el NOMBRE de la sonda ("cpu-temperature"), no por el
	// índice 52 con `.0` que #1256 fijó de un SwOS: en RouterOS la tabla está
	// ahí mismo pero en otra fila, y el Get nunca contestaba (medido:
	// NoSuchObject en un CRS305 con 51 °C disponibles). Best-effort: los
	// switches que no exponen nada dejan hasTemp false (vitals a null como
	// antes, #441).
	descr := ""
	if sysInfo != nil {
		descr = sysInfo.Descr
	}
	mikroTemp, hasTemp := npsnmp.PollMikrotikTemp(session, descr)
	// Netgear FastPath (XS708T, GS728TXP/S3300…): CPU por proceso y sensores
	// de temperatura en su MIB privada (4526.11). Best-effort igual que el
	// MikroTik: sin esos árboles, ok=false y los vitales siguen a null.
	ngCpu, hasNgCpu, ngTemp, hasNgTemp := npsnmp.PollNetgearVitals(session)
	// #1725: HOST-RESOURCES (hrProcessorLoad / hrStorageTable "main memory")
	// para los equipos sin MIB privada de vitales (RouterOS por SNMP es el
	// caso real). Se pregunta primero y una sola vez por equipo
	// (hostResourcesKnown), porque hay agentes que descartan el árbol en
	// silencio y cada operación así cuesta DefaultTimeout×(Retries+1)=10 s.
	hrCpu, hasHrCpu, hrRam, hasHrRam := 0, false, 0, false
	if probeErr == nil && l.hostResourcesKnown(cfg.ID, func() bool { return npsnmp.HostResourcesPresent(session) }) {
		hrCpu, hasHrCpu, hrRam, hasHrRam = npsnmp.PollHostResourcesVitals(session)
	}
	// #1036: MAC propia del switch (dot1dBaseBridgeAddress). Sin ella el
	// equipo no tenía MAC en flota ni casaba por MAC en topología. Cache:
	// si el OID no contesta en este poll se conserva la última conocida.
	brMac, _ := npsnmp.PollBridgeAddress(session)
	l.mu.Lock()
	if !brMac.IsValid() {
		brMac = l.snmpBrMac[cfg.ID]
	} else {
		l.snmpBrMac[cfg.ID] = brMac
	}
	l.mu.Unlock()
	// #1767: ENTITY-MIB identity (firmware and short model). Generic RFC
	// 6933 columns; one walk, and a switch without the table leaves both
	// fields empty. Best-effort like the bridge MAC above.
	entity, _ := npsnmp.PollEntityInfo(session)
	// #1802: TP-Link firmware ignores ENTITY-MIB and HOST-RESOURCES-MIB but
	// publishes the same identity and vitals in its enterprise subtree. The
	// sysObjectID selects the vendor before paying for its OIDs; the private
	// MIB wins over the generic fallback, as the panel of the unit does.
	tpLink := npsnmp.TpLinkInfo{}
	if sysInfo != nil && npsnmp.IsTpLink(sysInfo.ObjectID) {
		tpLink = npsnmp.PollTpLinkInfo(session)
	}
	// Netgear FastPath publica además el chip del switch en su subtree
	// (BCM53412 / BCM53346). Ninguna otra fuente SNMP lo da: las unidades
	// OpenWrt lo leen por agente, y un gestionado sin agente no tiene dónde
	// decirlo. El firmware y el modelo corto también están aquí, pero ENTITY-MIB
	// ya los responde en esta familia, así que se usan solo de respaldo.
	netgear := npsnmp.NetgearIdentity{}
	if sysInfo != nil && npsnmp.IsNetgear(sysInfo.ObjectID) {
		netgear = npsnmp.PollNetgearIdentity(session)
	}
	ports, ifErr := npsnmp.PollIfTable(session)
	if ifErr != nil {
		log.Printf("[netpulse] SNMP ifTable %s: %v", cfg.LogLabel(), ifErr)
	}
	fdbPoll, fdbErr := npsnmp.PollFdbTable(session)
	fdb := fdbPoll.Entries
	if fdbErr != nil {
		log.Printf("[netpulse] SNMP FDB %s: %v", cfg.LogLabel(), fdbErr)
	} else {
		// #928: visibilidad mínima del resultado del FDB. Se loguea cuando el
		// conteo cambia respecto al ciclo anterior (o en el primer poll), no
		// cada 60 s: suficiente para diagnosticar "walk vacío/fallido" sin
		// inundar el journal. #948: la línea lleva además los PDUs crudos de
		// cada walk para distinguir "tabla vacía" de "datos no utilizables".
		l.mu.Lock()
		last, seen := l.snmpFdbCount[cfg.ID]
		l.snmpFdbCount[cfg.ID] = len(fdb)
		l.mu.Unlock()
		if !seen || last != len(fdb) {
			log.Printf("[netpulse] SNMP FDB %s: %d entries (source %s, pdus dot1d=%d dot1q=%d)", cfg.LogLabel(), len(fdb), fdbPoll.Source, fdbPoll.RawDot1d, fdbPoll.RawDot1q)
		}
	}

	// #930: salud del poll SNMP. Un poll se considera fallido cuando la
	// sesión falla (arriba), el Get de sistema no responde o el walk ifTable
	// no devuelve puertos. En fallo NO se devuelve error al caller (el router
	// puede estar vivo: es la comunidad/el puerto lo que falla); el error se
	// refleja en los contadores y, al 3.er fallo, en el ping de respaldo.
	if len(ports) == 0 {
		pollErr := probeErr
		if pollErr == nil {
			pollErr = ifErr
		}
		if pollErr == nil {
			if sysErr != nil {
				pollErr = sysErr
			} else {
				pollErr = fmt.Errorf("snmp ifTable %s: no ports", cfg.Host)
			}
		}
		l.recordSnmpFailure(cfg, pollErr)
	} else {
		l.recordSnmpSuccess(cfg)
	}

	// #931: vecinos LLDP del switch vía LLDP-MIB (mismo contrato que la
	// sonda lldpd de los routers, #300). Alimenta routerPolled.lldp y con
	// ello la fase LLDP-first de la topología (inferLldpLinks). Un switch
	// sin LLDP devuelve (nil, nil) sin ruido; el error solo se loguea.
	lldpRem, lldpErr := npsnmp.PollLldpRemTable(session)
	if lldpErr != nil {
		log.Printf("[netpulse] SNMP LLDP %s: %v", cfg.LogLabel(), lldpErr)
	}

	portIdxToName := map[int]string{}
	for _, p := range ports {
		portIdxToName[p.Index] = p.DisplayName()
	}

	ethPorts := make([]EthPort, 0, len(ports))
	for _, p := range ports {
		name := p.DisplayName()
		label := name
		ethPorts = append(ethPorts, EthPort{
			ID:      fmt.Sprintf("snmp-%d", p.Index),
			Label:   label,
			Up:      p.OperUp,
			Speed:   p.SpeedString(),
			Iface:   name,
			Family:  p.Family,
			RxBytes: p.RxBytes,
			TxBytes: p.TxBytes,
			RxErrs:  p.RxErrors,
			TxErrs:  p.TxErrors,
		})
	}

	for i := range ethPorts {
		ethPorts[i].Snmp = true
	}

	prevPorts := l.snmpPrevPorts(cfg.ID)
	l.mu.Lock()
	l.snmpPortCache(cfg.ID, ethPorts)
	l.mu.Unlock()
	for i := range ethPorts {
		prev, ok := prevPorts[ethPorts[i].ID]
		if !ok {
			continue
		}
		dt := time.Since(prev.at).Seconds()
		if dt <= 0 {
			continue
		}
		if ethPorts[i].RxBytes >= prev.rxBytes {
			ethPorts[i].RxBps = math.Round(float64(ethPorts[i].RxBytes-prev.rxBytes)*8/dt*10) / 10
		}
		if ethPorts[i].TxBytes >= prev.txBytes {
			ethPorts[i].TxBps = math.Round(float64(ethPorts[i].TxBytes-prev.txBytes)*8/dt*10) / 10
		}
	}

	// #661: el path SNMP nunca persistía las muestras de puerto, así que el
	// historial de tráfico del switch quedaba vacío aunque el sondeo leyera los
	// contadores correctamente. Ahora se registran (misma ruta que SSH/agente).
	l.recordPortSamples(cfg.ID, ethPorts, time.Now())

	// FDB → mapa MAC→puerto. Antes se descartaban las entradas cuyo ifIndex no
	// resolvía a un puerto conocido, lo que dejaba el switch con 0 dispositivos
	// conectados aunque el FDB viniera lleno (#661). Se cae a bridgePort y a un
	// nombre generado para no perder MACs (el conteo de clientes solo necesita
	// la clave; el nombre es secundario).
	fdbMap := snmpFdbMap(fdb, portIdxToName)
	selfMacs := snmpSelfMacs(fdb, portIdxToName)

	l.portMon.Observe(cfg.ID, ethPorts, l.engine)

	// #661: agregado de red del switch (suma de la tasa de todos los puertos)
	// para que la tarjeta de la flota pinte un sparkline con bps reales en
	// lugar de la línea plana a 0 (los switches SNMP sí tienen contadores de
	// bytes, a diferencia de los beacons, que solo reportan tramas).
	netPtr := snmpAggregateNet(ethPorts)

	var uptimeSec float64
	if sysInfo != nil {
		uptimeSec = float64(sysInfo.UpTimeSec)
	}

	p := &routerPolled{
		cfg:       cfg,
		uptimeSec: uptimeSec,
		hasUptime: sysInfo != nil,
		net:       netPtr,
		ports:     ethPorts,
		fdb:       fdbMap,
		selfMacs:  selfMacs,
		brMac:     brMac,
		lldp:      snmpLldpNeighbors(lldpRem, portIdxToName),
		polledAt:  now.UnixMilli(),
	}
	// #1767: ENTITY-MIB is optional identity, not a vitals source.
	p.snmpFirmware = entity.Firmware
	p.snmpModelShort = entity.ModelShort
	// #1802: fill only what the generic readers could not answer.
	if p.snmpFirmware == "" {
		p.snmpFirmware = tpLink.Firmware
	}
	if p.snmpModelShort == "" {
		p.snmpModelShort = tpLink.Hardware
	}
	if p.snmpFirmware == "" {
		p.snmpFirmware = netgear.Firmware
	}
	if p.snmpModelShort == "" {
		p.snmpModelShort = netgear.ModelShort
	}
	// El chip no tiene equivalente genérico: lo que dice el firmware del
	// switch es la única fuente, y se conserva tal cual (sin recorte ni
	// sustituto por arquitectura, que es lo que #43 y #45 retiraron).
	if netgear.SoC != "" {
		p.snmpSoC = netgear.SoC
	}
	if tpLink.HasCPU {
		p.cpu, p.hasCpu = tpLink.CPU, true
	}
	if tpLink.HasMemory {
		p.ram, p.hasRam = tpLink.Memory, true
	}
	if sysInfo != nil {
		// #1256: sysDescr declara el modelo completo del equipo (p. ej.
		// "CSS610-8G-2S+ SwOS v2.21") y sysName el hostname que define el
		// usuario; buildRouter los reparte entre Model y Name.
		p.sysDescr = sysInfo.Descr
		p.sysName = sysInfo.Name
	}
	p.temp, p.hasTemp = mikroTemp, hasTemp
	if !p.hasTemp && hasNgTemp {
		p.temp, p.hasTemp = ngTemp, true
	}
	if hasNgCpu {
		p.cpu, p.hasCpu = ngCpu, true
	}
	// #1725: HOST-RESOURCES solo rellena huecos (veáse
	// applyHostResourcesVitals).
	applyHostResourcesVitals(p, hrCpu, hasHrCpu, hrRam, hasHrRam)
	l.mu.Lock()
	l.snmpLastPoll[cfg.ID] = now
	l.mu.Unlock()
	return p, nil
}

// snmpHrEntry (#1725): si el agente de este equipo publica HOST-RESOURCES, y
// cuándo se preguntó por última vez.
type snmpHrEntry struct {
	at time.Time
	ok bool
}

// snmpHrProbeTTL: cada cuánto se vuelve a preguntar. Un firmware nuevo puede
// añadir el árbol, y seis horas es un margen con el que nadie espera ver una
// vital distinta; a cambio, un equipo que lo descarta en silencio paga UN
// timeout por ventana en lugar de uno por poll (pollRouterSNMP corre cada
// snmp_poll_interval, 60 s por defecto).
const snmpHrProbeTTL = 6 * time.Hour

// hostResourcesKnown cachea la respuesta de la pregunta "¿este agente tiene
// HOST-RESOURCES?". El probe va como callback porque el paquete adapters no
// importa gosnmp: la sesión SNMP sigue siendo un detalle de internal/snmp.
func (l *Live) hostResourcesKnown(routerID string, probe func() bool) bool {
	now := l.now()
	l.mu.Lock()
	entry, seen := l.snmpHr[routerID]
	l.mu.Unlock()
	if seen && now.Sub(entry.at) < snmpHrProbeTTL {
		return entry.ok
	}
	ok := probe()
	l.mu.Lock()
	if l.snmpHr == nil {
		l.snmpHr = map[string]snmpHrEntry{}
	}
	l.snmpHr[routerID] = snmpHrEntry{at: now, ok: ok}
	l.mu.Unlock()
	return ok
}

// applyHostResourcesVitals (#1725): HOST-RESOURCES es respaldo, no segunda
// opinión. Una lectura privada (la health table de MikroTik, el FastPath de
// Netgear) es lo que el panel del propio equipo muestra; el árbol genérico mide
// de otra forma, así que aquí solo rellena lo que quedó sin bandera. Y sin
// bandera no inventa: ok=false no escribe ni un cero (#441).
func applyHostResourcesVitals(p *routerPolled, cpu int, okCpu bool, ramPct int, okRam bool) {
	if p == nil {
		return
	}
	if !p.hasCpu && okCpu {
		p.cpu, p.hasCpu = cpu, true
	}
	if !p.hasRam && okRam {
		p.ram, p.hasRam = ramPct, true
	}
}

// snmpPollStat (issue #930): salud del sondeo SNMP por router. En memoria,
// protegido por l.mu. failingOpen marca el incidente ABIERTO (alerta emitida
// y aún no recuperada) para no repetir la alerta hasta la recuperación.
type snmpPollStat struct {
	Ok          int64
	Fail        int64
	ConsecFail  int64
	LastOkMs    int64
	LastFailMs  int64
	LastErr     string
	failingOpen bool
}

// snmpStat devuelve (creando si falta) el contador de salud SNMP del router.
// Debe llamarse con l.mu tomado.
func (l *Live) snmpStat(id string) *snmpPollStat {
	if l.snmpPollStats == nil {
		l.snmpPollStats = map[string]*snmpPollStat{}
	}
	s := l.snmpPollStats[id]
	if s == nil {
		s = &snmpPollStat{}
		l.snmpPollStats[id] = s
	}
	return s
}

// recordSnmpSuccess registra un poll SNMP con datos (#930): ok++,
// consecFail=0. Si había un incidente abierto, lo resuelve y emite la alerta
// ok de recuperación (patrón agente outdated/updated).
func (l *Live) recordSnmpSuccess(cfg RouterConfig) {
	name := cfg.Name
	if name == "" {
		name = cfg.Host
	}
	now := time.Now().UnixMilli()
	l.mu.Lock()
	s := l.snmpStat(cfg.ID)
	s.Ok++
	s.ConsecFail = 0
	s.LastOkMs = now
	wasOpen := s.failingOpen
	s.failingOpen = false
	l.mu.Unlock()

	failID := fmt.Sprintf("alert-snmp-failing-%s", cfg.ID)
	if wasOpen || l.engine.Has(failID) { // Has: incidente de antes de un reinicio (#2529)
		log.Printf("[netpulse] SNMP recovered %s", cfg.LogLabel())
		l.engine.Resolve(failID)
		l.engine.Emit(AlertEvent{
			ID:       fmt.Sprintf("alert-snmp-recovered-%s-%d", cfg.ID, now),
			Category: alerts.CatSystem, Urgent: false,
			Severity:    "ok",
			Title:       "SNMP polling recovered on " + name,
			Description: fmt.Sprintf("SNMP polling for %s is responding again", name),
			Type:        alerts.TypeSnmpRecovered,
			Vars:        map[string]string{"router": name},
			Resolves:    []string{failID}, // #1349
			Time:        "just now", RouterID: cfg.ID,
		})
	}
}

// recordSnmpFailure registra un poll SNMP fallido (#930): fail++,
// consecFail++, lastErr. En la transición al 3.er fallo seguido hace un ping
// de respaldo al host: si responde, emite una alerta warn "snmp-failing"
// (una por incidente); si no responde, solo loguea (la caída del router ya
// la cubre el alerteo de offline).
func (l *Live) recordSnmpFailure(cfg RouterConfig, err error) {
	name := cfg.Name
	if name == "" {
		name = cfg.Host
	}
	now := time.Now().UnixMilli()
	l.mu.Lock()
	s := l.snmpStat(cfg.ID)
	s.Fail++
	s.ConsecFail++
	s.LastFailMs = now
	s.LastErr = err.Error()
	consec := s.ConsecFail
	open := s.failingOpen
	lastErr := s.LastErr
	lastOkMs := s.LastOkMs
	l.mu.Unlock()

	switch {
	case consec == 1:
		log.Printf("[netpulse] SNMP failure %s: %v", cfg.LogLabel(), err)
	case consec == 3 && !open:
		// Tres estados, no dos (#2427): "no contesta" y "no he podido
		// comprobarlo" no son lo mismo, y tratarlos igual dejaba esta alerta
		// como código inalcanzable en cualquier instalación sin ICMP no
		// privilegiado. Medido: un switch con el SNMP caído siete días, que
		// responde al ping en 0,35 ms, sin una sola alerta.
		up, tested, via := l.reachable(cfg.Host)
		if tested && !up {
			log.Printf("[netpulse] SNMP %s: 3 consecutive failures and no ping response (device down), no SNMP alert", cfg.LogLabel())
			return
		}
		if !tested {
			// Callar una alerta sobre algo que no se ha podido medir es peor
			// que levantarla de más: el SNMP está fallando de verdad, y eso
			// sí está comprobado.
			log.Printf("[netpulse] SNMP %s: 3 consecutive failures and reachability could not be verified; raising the alert anyway", cfg.LogLabel())
		}
		// Marcar incidente abierto (re-check bajo lock para no duplicar en
		// carreras entre goroutines de distintos routers).
		l.mu.Lock()
		s2 := l.snmpStat(cfg.ID)
		already := s2.failingOpen
		s2.failingOpen = true
		l.mu.Unlock()
		if already {
			return
		}
		// #2434: el aparato puede estar entregando sus puertos por otra vía
		// mientras el SNMP falla. Entonces la monitorización NO está caída y
		// mandar al operador a revisar la community es mandarlo a un callejón
		// sin salida: el firmware puede no llevar agente SNMP siquiera.
		hint := alerts.HintSnmpFailing
		result := reachabilityResult(tested, via)
		desc := fmt.Sprintf("%s %s but SNMP polling has failed 3 times (%s) - check community/port", name, reachabilityPhrase(tested, via), lastErr)
		if seen, fresh := l.portDataStillArriving(cfg.ID, lastOkMs); fresh {
			hint = alerts.HintSnmpFailingRedundant
			result = resultReporting
			desc = fmt.Sprintf("SNMP polling for %s has failed 3 times (%s), but its port data is still arriving through another source (last sample %s ago) - SNMP polling is redundant for this device",
				name, lastErr, l.clock().Sub(seen).Round(time.Second))
			log.Printf("[netpulse] SNMP %s: 3 consecutive failures, but port data still arriving from another source; reporting a redundant poll, not an outage", cfg.LogLabel())
		}
		l.engine.Emit(AlertEvent{
			ID:       fmt.Sprintf("alert-snmp-failing-%s", cfg.ID),
			Category: alerts.CatSystem, Urgent: false,
			Severity:    "warn",
			Title:       "SNMP polling failing on " + name,
			Description: desc,
			Hint:        alerts.HintFor(hint),
			Type:        alerts.HintSnmpFailing,
			// result (#2435): la UI traduce por clave, no por literal, así que
			// sin esta variable la plantilla seguiría afirmando "responds to
			// ping" por mucho que el servidor escriba otra cosa. Con ella, el
			// mecanismo de #796 elige la descripción del desenlace medido.
			// hint (#2435): la pista también se traduce por clave, y por el
			// slug del TIPO, no por el de la pista. Sin mandar cuál es, la
			// pantalla seguiría enseñando "revisa la community" aunque el
			// servidor haya puesto otra: el literal solo es respaldo.
			Vars: map[string]string{"router": name, "error": lastErr, "result": result, "hint": hint},
			Time: "just now", RouterID: cfg.ID,
		})
	}
}

// Cómo se comprobó la vida del aparato. No es un detalle de implementación:
// viaja hasta el texto de la alerta, porque quien la lee puede intentar
// reproducirla.
const (
	viaICMP = "icmp"
	viaTCP  = "tcp"
)

// lastPortSampleFromDB: la implementación real de Live.lastPortSample (#2434).
// Una sola fila, por índice (router_id, ts); se consulta como mucho una vez por
// incidente, en el tercer fallo seguido, no en cada tick.
func lastPortSampleFromDB(d *db.DB) func(string) (time.Time, bool) {
	if d == nil {
		return nil
	}
	return func(routerID string) (time.Time, bool) {
		var ms sql.NullInt64
		err := d.QueryRow(`SELECT MAX(ts) FROM port_series_raw WHERE router_id = ?`, routerID).Scan(&ms)
		if err != nil || !ms.Valid || ms.Int64 <= 0 {
			return time.Time{}, false
		}
		return time.UnixMilli(ms.Int64), true
	}
}

// portDataStillArriving (#2434): ¿sigue entregando este router datos de puerto
// por una vía que no es el sondeo SNMP?
//
// Dos condiciones, ninguna arbitraria:
//
//   - La muestra es POSTERIOR al último sondeo SNMP que funcionó. Con el SNMP
//     fallando no ha podido escribir esas filas, así que vienen de otro sitio.
//     Si nunca hubo un sondeo bueno, lastOkMs es 0 y cualquier muestra cumple.
//   - La muestra es reciente. Sin esto, un aparato cuyas DOS vías murieran
//     seguiría contando como "reportando" solo porque su beacon aguantó un rato
//     más que el SNMP.
func (l *Live) portDataStillArriving(routerID string, lastOkMs int64) (time.Time, bool) {
	if l.lastPortSample == nil {
		return time.Time{}, false
	}
	ts, ok := l.lastPortSample(routerID)
	if !ok {
		return time.Time{}, false
	}
	if lastOkMs > 0 && !ts.After(time.UnixMilli(lastOkMs)) {
		return time.Time{}, false
	}
	if l.clock().Sub(ts) > portDataFreshWindow {
		return time.Time{}, false
	}
	return ts, true
}

// clock: el reloj de Live, con time.Now por defecto. Existe para que la rama de
// #2434 se pueda probar con tiempos fijos sin dormir en el test.
func (l *Live) clock() time.Time {
	if l.now != nil {
		return l.now()
	}
	return time.Now()
}

// portDataFreshWindow: cuánto puede tener la última muestra de puerto para que
// la vía alternativa cuente como viva. Holgado a propósito respecto a las
// cadencias reales (un beacon embebido publica cada pocos segundos, un agente
// cada pocos minutos): el objetivo es descartar una fuente MUERTA, no medir su
// puntualidad.
const portDataFreshWindow = 5 * time.Minute

// reachabilityPhrase redacta la alerta según lo que se haya podido comprobar:
// afirmar "responds to ping" sin haberlo medido es justo el error que #2427
// arrastraba en el log.
//
// Y afirmarlo cuando quien contestó fue un dial TCP es el mismo error en
// pequeño (#2430): el respaldo TCP existe precisamente porque no había ICMP,
// así que el ping no llegó a probarse. Decir cuál de los dos respondió deja la
// alerta consistente con lo que verá el operador si lo comprueba a mano, y de
// paso le dice que este proceso no tiene ICMP, que es algo que querrá saber.
// Desenlaces que viajan en vars.result para que la UI traduzca lo MEDIDO
// (#2435). Van pegados a reachabilityPhrase a propósito: si el texto y la clave
// viven separados, uno de los dos se queda atrás, que es justo lo que pasó
// cuando #2430 cambió la frase del servidor y dejó la plantilla intacta.
const (
	resultICMP       = "icmp"
	resultTCP        = "tcp"
	resultUnverified = "unverified"
	resultReporting  = "reporting"
)

func reachabilityResult(tested bool, via string) string {
	if !tested {
		return resultUnverified
	}
	if via == viaTCP {
		return resultTCP
	}
	return resultICMP
}

func reachabilityPhrase(tested bool, via string) string {
	if !tested {
		return "could not be probed (ICMP unavailable to this process)"
	}
	switch via {
	case viaTCP:
		return "accepts TCP connections (ICMP unavailable to this process, so ping was not tested)"
	default:
		return "responds to ping"
	}
}

// reachable dice si el host está vivo y SI SE HA PODIDO COMPROBAR (#2427).
//
// El segundo valor es el que faltaba: pingHost devolvía false tanto cuando el
// aparato no contestaba como cuando el proceso no podía ni crear el socket
// ICMP, y quien llamaba no tenía forma de distinguirlo.
func (l *Live) reachable(host string) (up, tested bool, via string) {
	// Inyecciones: pingCheck permite probar los tres estados; ping es la que
	// ya usaban los tests previos y significa "el ICMP funciona y esto
	// contesta (o no)".
	//
	// Cuando el ICMP no concluye, la ejecución CONTINÚA al respaldo TCP, y eso
	// vale también para la inyección (#2430): si pingCheck cortara ahí, el
	// único camino que produce el texto equivocado solo se podría ejercer en
	// una máquina sin ICMP sin privilegios, que es justo donde los tests se
	// saltaban. Una inyección que no puede recorrer la rama del bug no lo
	// protege de nada.
	switch {
	case l.pingCheck != nil:
		if up, ok := l.pingCheck(host); ok {
			return up, true, viaICMP
		}
	case l.ping != nil:
		return l.ping(host), true, viaICMP
	default:
		if up, ok := pingHostChecked(host); ok {
			return up, true, viaICMP
		}
	}
	// Sin ICMP: un dial TCP también demuestra vida, y un RST la demuestra
	// igual de bien que un SYN-ACK (hay alguien ahí para rechazarlo).
	probe := tcpAlive
	if l.tcpCheck != nil {
		probe = l.tcpCheck
	}
	if probe(host) {
		return true, true, viaTCP
	}
	return false, false, ""
}

// icmpUnavailableOnce: el motivo de que no haya ICMP se dice UNA vez, con la
// receta, en vez de repetir una conclusión falsa sobre el aparato en cada
// racha de fallos.
var icmpUnavailableOnce sync.Once

func warnICMPUnavailable(err error) {
	icmpUnavailableOnce.Do(func() {
		log.Printf("[netpulse] no unprivileged ICMP for this process (%v): the fallback ping will use TCP. %s",
			err, icmpEnableHint(os.Getgid()))
	})
}

// icmpEnableHint: la receta para habilitar el socket ICMP de datagrama, con el
// gid REAL del proceso (#2445).
//
// Lo que arregla: antes se imprimía `ping_group_range="0 2147483647"`, un valor
// que el kernel RECHAZA dentro de un contenedor, que es justo donde este aviso
// suele aparecer. Un LXC mapea un rango acotado de gids y el rango no puede
// nombrar uno fuera del mapeo. Medido en el CT auditado:
//
//	sysctl -w net.ipv4.ping_group_range="0 2147483647"
//	  -> sysctl: setting key "net.ipv4.ping_group_range": Invalid argument
//
// El socket solo necesita el grupo con el que corre el servicio, así que se
// nombra ese gid y nada más: funciona dentro del contenedor (el gid está por
// definición dentro del mapeo), es el mínimo privilegio, y no hace falta
// CAP_NET_RAW, que el socket de datagrama no usa.
func icmpEnableHint(gid int) string {
	if gid < 0 {
		gid = 0
	}
	return fmt.Sprintf("to enable it, allow this service's group to open ICMP sockets: "+
		"sysctl -w net.ipv4.ping_group_range=\"%d %d\" "+
		"(persist it in /etc/sysctl.d/). Do not widen the range to every gid: inside a container the kernel "+
		"rejects a range outside its gid mapping (#2445)", gid, gid)
}

// tcpAlive: ¿hay algo escuchando o rechazando en los puertos de gestión
// habituales? Un "connection refused" prueba que el host está vivo.
func tcpAlive(host string) bool {
	for _, port := range []string{"80", "443", "22"} {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), 1200*time.Millisecond)
		if err == nil {
			conn.Close()
			return true
		}
		if errors.Is(err, syscall.ECONNREFUSED) {
			return true
		}
	}
	return false
}

// pingHostChecked hace un ping ICMP (echo request) sin privilegios (#930):
// usa un socket UDP no privilegiado (ListenPacket("udp4"), soportado por el
// ping_group_range del kernel) en vez de un socket raw que requeriría root.
//
// Devuelve (contesta, se pudo probar). El segundo valor es
// false cuando ni siquiera se pudo montar la prueba: sin ICMP no privilegiado
// (ping_group_range que no incluye al grupo del servicio, que es el caso
// medido) ListenPacket falla con EACCES, y eso no dice NADA del aparato.
func pingHostChecked(host string) (bool, bool) {
	ip, err := net.ResolveIPAddr("ip4", host)
	if err != nil {
		// Ni se pudo formar la prueba: no es información sobre el aparato.
		return false, false
	}
	c, err := icmp.ListenPacket("udp4", "0.0.0.0")
	if err != nil {
		// EACCES aquí = el grupo del servicio no está en ping_group_range.
		// Es el caso medido en #2427, y antes se devolvía como "está caído".
		warnICMPUnavailable(err)
		return false, false
	}
	defer c.Close()
	// #2442: en un socket ICMP de datagrama el ID del eco lo manda el kernel,
	// que reescribe la petición con el puerto local y devuelve la respuesta con
	// ese mismo puerto. El PID no viaja nunca. Se guarda el puerto para poder
	// reconocer la respuesta propia.
	socketID := 0
	if ua, ok := c.LocalAddr().(*net.UDPAddr); ok {
		socketID = ua.Port & 0xffff
	}
	msg := icmp.Message{
		Type: ipv4.ICMPTypeEcho,
		Code: 0,
		Body: &icmp.Echo{
			ID:   os.Getpid() & 0xffff,
			Seq:  1,
			Data: []byte(icmpEchoPayload),
		},
	}
	b, err := msg.Marshal(nil)
	if err != nil {
		return false, false
	}
	if _, err := c.WriteTo(b, &net.UDPAddr{IP: ip.IP}); err != nil {
		// El echo no llegó a salir: tampoco se ha probado nada.
		return false, false
	}
	if err := c.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return false, false
	}
	rb := make([]byte, 1500)
	for {
		n, peer, err := c.ReadFrom(rb)
		if err != nil {
			// Sonda enviada y nada de vuelta: ESTE sí es el "no contesta".
			return false, true
		}
		rm, err := icmp.ParseMessage(1, rb[:n])
		if err != nil {
			continue
		}
		if echoReplyIsOurs(rm, peerIP(peer), ip.IP, socketID, os.Getpid()&0xffff) {
			return true, true
		}
	}
}

// icmpEchoPayload: el cuerpo del eco. Viaja de ida y vuelta sin que el kernel
// lo toque, así que sirve para distinguir la respuesta propia de la de otra
// sonda en vuelo sobre el mismo socket.
const icmpEchoPayload = "netpulse"

// peerIP extrae la IP del remitente sin asumir el tipo: un socket de datagrama
// ("udp4") entrega *net.UDPAddr y uno crudo ("ip4:icmp") entrega *net.IPAddr.
func peerIP(addr net.Addr) net.IP {
	switch a := addr.(type) {
	case *net.UDPAddr:
		return a.IP
	case *net.IPAddr:
		return a.IP
	}
	return nil
}

// echoReplyIsOurs decide si una respuesta recibida es la del eco que acabamos
// de enviar (#2442).
//
// El fallo que arregla: se exigía que el ID del eco fuese el PID, pero en un
// socket de datagrama el kernel lo reescribe con el puerto local, así que la
// comparación NUNCA coincidía y la lectura se agotaba por deadline. El valor
// devuelto entonces era "sonda enviada y nada de vuelta", es decir, el aparato
// está caído, para cualquier host vivo. Medido contra un switch que responde en
// 0,377 ms: ID recibido 42917 (el puerto), ID exigido 22516 (el PID).
//
// Se aceptan los dos IDs porque los dos son legítimos según el tipo de socket:
// el puerto en datagrama, el PID en crudo (donde el kernel no toca nada). El
// remitente y el cuerpo se comprueban para no dar por viva una máquina por la
// respuesta de otra sonda que compartiera el socket.
func echoReplyIsOurs(rm *icmp.Message, from, want net.IP, socketID, pid int) bool {
	if rm == nil || rm.Type != ipv4.ICMPTypeEchoReply {
		return false
	}
	echo, ok := rm.Body.(*icmp.Echo)
	if !ok {
		return false
	}
	// Una respuesta de otra IP no dice nada del host preguntado. Si el socket
	// no entregó remitente no se descarta por eso: el dato que importa es el
	// eco, y descartarlo devolvería el falso "caído" que se está arreglando.
	if from != nil && want != nil && !from.Equal(want) {
		return false
	}
	if string(echo.Data) != icmpEchoPayload {
		return false
	}
	return echo.ID == socketID || echo.ID == pid
}

type snmpPortSample struct {
	at      time.Time
	rxBytes uint64
	txBytes uint64
}

func (l *Live) snmpPrevPorts(routerID string) map[string]snmpPortSample {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.snmpPorts == nil {
		return nil
	}
	return l.snmpPorts[routerID]
}

func (l *Live) snmpPortCache(routerID string, ports []EthPort) {
	if l.snmpPorts == nil {
		l.snmpPorts = map[string]map[string]snmpPortSample{}
	}
	samples := map[string]snmpPortSample{}
	now := time.Now()
	for _, p := range ports {
		samples[p.ID] = snmpPortSample{at: now, rxBytes: p.RxBytes, txBytes: p.TxBytes}
	}
	l.snmpPorts[routerID] = samples
}

// snmpFdbMap convierte el FDB (MAC→puerto) en el mapa que consume la
// topología/dispositivos. #661: NO descarta entradas cuyo ifIndex no resuelve
// a un puerto conocido (antes eso dejaba el switch con 0 dispositivos);
// cae a bridgePort y, en último caso, a un nombre generado.
func snmpFdbMap(fdb []npsnmp.FdbEntry, portIdxToName map[int]string) map[macaddr.MAC]string {
	out := map[macaddr.MAC]string{}
	for _, e := range fdb {
		name := ""
		if n, ok := portIdxToName[e.IfIndex]; ok {
			name = n
		} else if n, ok := portIdxToName[e.BridgePortIndex]; ok {
			name = n
		}
		if name == "" {
			name = fmt.Sprintf("port-%d", e.IfIndex)
		}
		if snmpInternalPort(name) {
			continue
		}
		out[e.MAC] = name
	}
	return out
}

// snmpSelfMacs: MACs aprendidas en los puertos internos de la unidad (CPU,
// stack, mgmt). Son identidades del propio equipo, no clientes: sirven para
// absorberlas también donde las aprenda un vecino (p.ej. la br-lan del
// gateway al gestionarlo), que es el segundo fantasma de #1489.
func snmpSelfMacs(fdb []npsnmp.FdbEntry, portIdxToName map[int]string) []macaddr.MAC {
	out := []macaddr.MAC{}
	for _, e := range fdb {
		name := ""
		if n, ok := portIdxToName[e.IfIndex]; ok {
			name = n
		} else if n, ok := portIdxToName[e.BridgePortIndex]; ok {
			name = n
		}
		if name == "" || !snmpInternalPort(name) {
			continue
		}
		out = append(out, e.MAC)
	}
	return out
}

// snmpInternalPort: puerto interno del propio switch (CPU/stack/mgmt). La MAC
// que aparece ahí es del equipo, no de un cliente: un NETGEAR aprende su
// propio CPU MAC en su puerto interno y lo publicaba como cliente fantasma
// (#1489). Heurística sobre el nombre del puerto, que es lo único que expone
// la ifTable de estos switches para esa interfaz.
func snmpInternalPort(name string) bool {
	u := strings.ToUpper(name)
	return strings.Contains(u, "CPU") || strings.Contains(u, "INTERNAL")
}

// snmpLldpNeighbors convierte los vecinos LLDP-MIB del switch al contrato
// LldpNeighbor (#931). El puerto se nombra como en el FDB (DisplayName del
// ifTable vía ifIndex; fallback al número de puerto de bridge, paridad con
// snmpFdbMap #661) para que inferLldpLinks case el vecino con las MACs
// aprendidas en esa boca.
func snmpLldpNeighbors(rem []npsnmp.LldpRemEntry, portIdxToName map[int]string) []LldpNeighbor {
	if len(rem) == 0 {
		return nil
	}
	out := make([]LldpNeighbor, 0, len(rem))
	for _, e := range rem {
		port := portIdxToName[e.IfIndex]
		if port == "" {
			port = portIdxToName[e.LocalPortNum]
		}
		if port == "" {
			port = fmt.Sprintf("port-%d", e.LocalPortNum)
		}
		out = append(out, LldpNeighbor{
			Port:               port,
			ChassisMac:         e.ChassisMac,
			Chassis:            e.Chassis,
			Mgmt:               e.Mgmt,
			Caps:               e.Caps,
			PortDesc:           e.PortDesc,
			ChassisFromLocDesc: e.ChassisFromLocDesc,
		})
	}
	return out
}

// snmpAggregateNet suma la tasa (bps) de todos los puertos para dar una
// métrica agregada al switch SNMP (#661). Devuelve nil si todo está a 0
// (primera muestra sin delta o sin tráfico).
func snmpAggregateNet(ports []EthPort) *NetDevBps {
	var aggRx, aggTx float64
	for i := range ports {
		aggRx += ports[i].RxBps
		aggTx += ports[i].TxBps
	}
	if aggRx == 0 && aggTx == 0 {
		return nil
	}
	rx, tx := aggRx, aggTx
	return &NetDevBps{RxBps: &rx, TxBps: &tx}
}
