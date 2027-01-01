// beacon.go — listener UDP de beacons de dispositivos embebidos (#291).
//
// Los pushers embebidos sin Linux (RTLPlayground en el KP-9000) emiten un
// datagrama UDP cada 30 s con sus stats: payload NEUTRO (spec v1 documentada
// en el repo del firmware), sin depender de NetPulse. Este listener valida
// el token del agente (mismo kv sha256 que el ingest HTTP), estampa el ts de
// llegada (el emisor no tiene RTC) y alimenta el MISMO registry: el agente
// queda kind=external, interval=30 y fresh con cada beacon.
//
// La tabla MAC/FDB NO viaja en el beacon (crece con la red): se omite en el
// payload y el merge anti-parpadeo de polledFromAgent conserva la última
// buena del scraper. Reparto: beacon = estado/counters a 30 s; scraper =
// FDB a 5 min.
//
// Seguridad (decisión consciente v1): token en claro y sin firma (modelo LAN
// de confianza; ver #291). Mitigaciones: rate limit por IP origen (mismo
// modelo que el ingest HTTP) y log de seq que retrocede (replay/reorden).
package httpapi

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/alerts"
	"github.com/gnacho/netpulse/server-go/internal/logonce"
	"github.com/gnacho/netpulse/server-go/internal/portseries"
)

// beaconWarn avisa una sola vez por valor de las MAC del beacon que no son
// válidas: el switch las repite en cada datagrama.
var beaconWarn = logonce.New("[netpulse:beacon] ")

// beaconPort: una boca del beacon. n = número 1..9; l = código de link
// (0 down · 1 10M · 2 100M · 3 1G · 4 500M · 5 10G · 6 2.5G · 7 5G);
// tx/rx = contadores acumulados de tramas good (uint32, decimal).
// ih/il y oh/ol = mitades alta/baja de 32 bits de los octetos acumulados
// ifInOctets/ifOutOctets (nativos de 64 bits del MIB del RTL837x,
// gnacho/netpulse#1535, beacon del firmware a partir de v0.1.0-f25dfc6).
// ie/oe = contadores acumulados de errores RX/TX del puerto, equivalentes a
// ifInErrors/ifOutErrors de la IF-MIB (selector 48 del RTL837x,
// gnacho/netpulse#1620, beacon del firmware a partir de v0.1.0-<fork>).
// Ausentes (0) en beacons antiguos: la serie deriva fps de tramas y bps
// solo cuando hay bytes.
type beaconPort struct {
	N  int    `json:"n"`
	L  int    `json:"l"`
	Tx uint32 `json:"tx"`
	Rx uint32 `json:"rx"`
	Ih uint32 `json:"ih,omitempty"`
	Il uint32 `json:"il,omitempty"`
	Oh uint32 `json:"oh,omitempty"`
	Ol uint32 `json:"ol,omitempty"`
	Ie uint32 `json:"ie,omitempty"`
	Oe uint32 `json:"oe,omitempty"`
}

// beaconSFP: diagnóstico digital (DDM/DOM) de una boca óptica del beacon
// (#313). Solo bocas con módulo SFP y soporte DOM; ausente en el datagrama
// si el switch no tiene bocas ópticas. Campos en unidades SI: temp en °C,
// rxp/txp en dBm (negativos).
type beaconSFP struct {
	N    int     `json:"n"`
	Temp float64 `json:"temp"`
	RxP  float64 `json:"rxp"`
	TxP  float64 `json:"txp"`
}

// beaconLldp: un vecino LLDP recibido por el switch (#2184). El firmware lo
// manda como lista opcional porque el 8051 paga cada byte: claves cortas y
// campos que no se anuncian se omiten. El servidor lo traduce al contrato que
// ya consumen el agente (`probe.LldpNeighbor`) y el adaptador SNMP, así que no
// añade reglas nuevas a la topología.
type beaconLldp struct {
	P     int      `json:"p"`              // puerto local 1..32
	Cmac  string   `json:"cmac,omitempty"` // id del chasis tipo MAC
	Cname string   `json:"cn,omitempty"`   // system name del chasis
	Mgmt  string   `json:"mgmt,omitempty"` // primera dirección de gestión
	Caps  []string `json:"caps,omitempty"` // capacidades enabled
	PD    string   `json:"pd,omitempty"`   // descripción del puerto remoto
}

// Límites de la sección LLDP: un datagrama llega de la red y el vecino es un
// tercero, así que nada de lo que traiga puede crecer sin tope.
const (
	maxBeaconLldpNeighbors = 64
	maxBeaconLldpRunes     = 128
	maxBeaconLldpCaps      = 8
)

// beaconLldpData traduce la sección opcional al contrato compartido. nil =
// sección ausente, y entonces el servidor conserva la última buena (mismo
// anti-parpadeo que el resto de extras). Una entrada sin identidad (ni chasis
// ni MAC) o con puerto imposible se descarta sin tirar el resto.
func beaconLldpData(entries *[]beaconLldp) *probe.LldpData {
	if entries == nil {
		return nil
	}
	out := &probe.LldpData{Available: true, Neighbors: []probe.LldpNeighbor{}}
	for _, e := range *entries {
		if len(out.Neighbors) >= maxBeaconLldpNeighbors {
			break
		}
		if e.P < 1 || e.P > 32 {
			continue
		}
		cmac, _ := macaddr.Parse(e.Cmac)
		n := probe.LldpNeighbor{
			Port:       fmt.Sprintf("lan%d", e.P),
			ChassisMac: cmac.String(),
			Chassis:    beaconLldpText(e.Cname),
			PortDesc:   beaconLldpText(e.PD),
		}
		if mgmt := beaconLldpText(e.Mgmt); net.ParseIP(mgmt) != nil {
			n.Mgmt = mgmt
		}
		for _, c := range e.Caps {
			if len(n.Caps) >= maxBeaconLldpCaps {
				break
			}
			if c := beaconLldpText(c); c != "" {
				n.Caps = append(n.Caps, c)
			}
		}
		if n.Chassis == "" && n.ChassisMac == "" {
			continue
		}
		out.Neighbors = append(out.Neighbors, n)
	}
	return out
}

// beaconLldpText limpia un texto del anuncio: sin caracteres de control, sin
// espacios sobrantes y acotado en runas para no cortar un UTF-8 a la mitad.
func beaconLldpText(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > maxBeaconLldpRunes {
		s = string(r[:maxBeaconLldpRunes])
	}
	return s
}

// beaconPacket: spec v1 del datagrama (una línea JSON ASCII, ~400 B).
// Dev/Fw son opcionales: los lleva el ANUNCIO de descubrimiento (broadcast,
// sin token) para que el switch pueda encontrarse antes del pareado.
// Ev (con Port/Mac) convierte el datagrama en EVENTO inmediato (spec v1.1:
// loop, port_up, port_down, port_disabled, port_recovered).
type beaconPacket struct {
	V     int    `json:"v"` // versión de esquema; solo se acepta 1
	Seq   uint32 `json:"seq"`
	Slug  string `json:"slug"`
	Token string `json:"token"`
	Dev   string `json:"dev,omitempty"`
	Fw    string `json:"fw,omitempty"`
	Ev    string `json:"ev,omitempty"`
	// Spec 2026-09 (gnacho/netpulse#865): el datagrama de estado puede
	// traer firmware/uptime/MAC al final ("up": segundos desde el boot,
	// "mac": MAC de gestión sin separadores). Opcionales; un beacon sin
	// ellos sigue alimentándose del sondeo de consola (#639).
	Up    uint32       `json:"up,omitempty"`
	Port  int          `json:"port,omitempty"`
	Mac   string       `json:"mac,omitempty"`
	Ports []beaconPort `json:"ports"`
	// FDB (v1.2): datagrama dedicado de tabla MAC cada 5 min. nil = no va
	// en este datagrama (el beacon periódico no la lleva); {} = sin entradas
	// (estado real). Valores = puerto ("3", sin prefijo lan: la
	// normalización de polledFromAgent los alinea con las bocas).
	FDB map[string]string `json:"fdb,omitempty"`
	// SFP (#313): diagnóstico digital de bocas ópticas con DOM. Opcional;
	// solo si el switch tiene módulos SFP. Por puerto (n = número de boca).
	SFP []beaconSFP `json:"sfp,omitempty"`
	// LLDP (#2184): vecinos recibidos por el switch. Puntero a propósito:
	// ausente = build sin tabla LLDP (se conserva la última buena), [] =
	// cero vecinos, que sí es un dato.
	Lldp *[]beaconLldp `json:"lldp,omitempty"`
}

// beaconCandidate: un switch embebido anunciándose por broadcast SIN parar
// (token vacío). Se expone al admin para completar el pareado (#291).
type beaconCandidate struct {
	IP       string `json:"ip"`
	Dev      string `json:"dev"`
	Fw       string `json:"fw,omitempty"`
	Ports    int    `json:"ports,omitempty"`
	LastSeen int64  `json:"lastSeen"` // unix segundos
}

// beaconCandidateTTL: un anuncio sin refresco caduca a los 10 min.
const beaconCandidateTTL = 10 * time.Minute

// beaconCandidateMax: tope de candidatos guardados a la vez.
const beaconCandidateMax = 256

// beaconLinkSpeed traduce el código de link a la etiqueta de velocidad del
// resto de la app (0 = down).
var beaconLinkSpeed = map[int]string{
	0: "",
	1: "10M",
	2: "100M",
	3: "1G",
	4: "500M",
	5: "10G",
	6: "2.5G",
	7: "5G",
}

const (
	beaconVersion     = "beacon-1.0"
	beaconIntervalSec = 30
	// UIP_BUFSIZE del emisor es 2000: el datagrama no puede pasar de ahí
	// (y de todos modos el MTU lo limita a ~1500).
	beaconMaxDatagram = 2048
)

// ingestBeacon valida y aplica un datagrama recibido. src es la IP origen
// (sin puerto) para el rate limit y los logs. Fallos se ignoran con log: el
// beacon es best-effort, el emisor reintenta en la próxima cadencia.
func (s *server) ingestBeacon(src string, raw []byte) {
	if len(raw) == 0 || len(raw) > beaconMaxDatagram {
		return
	}
	var p beaconPacket
	if err := json.Unmarshal(raw, &p); err != nil {
		log.Printf("[netpulse:beacon] malformed datagram from %s (%d B)", src, len(raw))
		return
	}
	if p.V != 1 {
		log.Printf("[netpulse:beacon] unsupported schema v%d from %s", p.V, src)
		return
	}
	// ANUNCIO de descubrimiento (#291): broadcast sin token pero con
	// identidad de firmware (dev/fw). No es un agente: queda como candidato
	// hasta que el admin lo parea (POST /api/agents + beacon <ip> <token>).
	if p.Token == "" && p.Dev != "" {
		if ok, _ := s.ingestLimit.allow(src); ok {
			s.recordBeaconCandidate(src, p)
		}
		return
	}
	if !agentSlugRe.MatchString(p.Slug) {
		return
	}
	// Rate limit por IP origen, mismo modelo que el ingest HTTP.
	if ok, _ := s.ingestLimit.allow(src); !ok {
		return
	}
	if !s.checkAgentToken(p.Slug, p.Token) {
		log.Printf("[netpulse:beacon] invalid token for %s (source %s)", p.Slug, src)
		return
	}
	// Beacon validado: si esa IP tenía un candidato pendiente, ya está parado.
	s.dropBeaconCandidate(src)
	if s.cfg != nil && s.cfg.DemoMode {
		return
	}
	if s.agents == nil {
		return
	}

	// EVENTO inmediato (spec v1.1): no lleva estado, solo la alerta. No pasa
	// por el payload (un evento sin ports borraría las bocas del registry).
	if p.Ev != "" {
		s.handleBeaconEvent(p)
		s.beaconSeqNote(p.Slug, p.Seq)
		return
	}

	// Datagrama FDB (v1.2, cada 5 min): solo tabla MAC. Las bocas viajan por
	// el beacon periódico; aquí se conservan las últimas conocidas para no
	// borrarlas, y la tabla MAC se sustituye entera ({} = sin entradas).
	if p.FDB != nil && len(p.Ports) == 0 {
		ports := []probe.EthPort{}
		if prev, okPrev := s.agents.StalePayload(p.Slug); okPrev && prev != nil && prev.Data.FDB != nil {
			ports = prev.Data.FDB.Ports
		}
		// El firmware envía las MAC en MAYÚSCULAS sin separadores
		// ("AABBCCDDEEFF"); el resto de la app (leases, wifi, FDB,
		// enriquecimiento) usa "AA:BB:CC:DD:EE:FF". Las irrecuperables se
		// descartan (firmware razonable).
		macs := make(map[string]string, len(p.FDB))
		for mac, port := range p.FDB {
			if m, ok := macaddr.ParseOrWarn(beaconWarn, "beacon.fdb router="+p.Slug, mac); ok {
				macs[m.String()] = port
			}
		}
		fdbPayload := &probe.Payload{
			Router: p.Slug, Ts: time.Now().Unix(), Version: beaconVersion,
			Kind: "external", Interval: beaconIntervalSec,
			Data: probe.PayloadData{FDB: &probe.FDBData{MACs: macs, Ports: ports}},
		}
		// #865: conservar el System del último payload (del propio beacon, con
		// fw/up/mac, o del sondeo de consola #639): el ingest FDB reemplaza el
		// payload entero y sin esto los datos de sistema parpadean cada 5 min.
		if prev, okPrev := s.agents.StalePayload(p.Slug); okPrev && prev != nil && prev.Data.System != nil {
			fdbPayload.Data.System = prev.Data.System
		} else {
			s.attachRTLConsole(p.Slug, src, fdbPayload)
		}
		s.agents.Ingest(fdbPayload)
		s.persistAgentState(p.Slug, s.agents.Snapshot(p.Slug))
		s.beaconSeqNote(p.Slug, p.Seq)
		return
	}

	// Puertos → fdb.ports. El beacon viaja sin labels (ahorro de bytes en
	// el 8051): se reinyectan los ÚLTIMOS labels conocidos del scraper para
	// que los nombres (v2.1) no se pierdan entre push y push (#291).
	labels := s.lastPortLabels(p.Slug)
	// SFP por número de boca (#313): el firmware manda una lista separada;
	// se inyecta en la EthPort correspondiente al construir los puertos.
	sfpByPort := map[int]*probe.SfpInfo{}
	for _, sfp := range p.SFP {
		if sfp.N < 1 || sfp.N > 32 {
			continue
		}
		sfpByPort[sfp.N] = &probe.SfpInfo{
			Temperature: sfp.Temp, TxPower: sfp.TxP, RxPower: sfp.RxP, Present: true,
		}
	}
	ports := make([]probe.EthPort, 0, len(p.Ports))
	for _, bp := range p.Ports {
		if bp.N < 1 || bp.N > 32 {
			continue
		}
		id := fmt.Sprintf("lan%d", bp.N)
		ep := probe.EthPort{ID: id, Label: fmt.Sprintf("Port %d", bp.N)}
		if l, ok := labels[id]; ok && l != "" {
			ep.Label = l
		}
		if sp, ok := beaconLinkSpeed[bp.L]; ok && bp.L != 0 {
			ep.Up = true
			ep.Speed = sp
		}
		if sfp, ok := sfpByPort[bp.N]; ok {
			ep.Sfp = sfp
		}
		ports = append(ports, ep)
	}
	s.recordBeaconPortSamples(p.Slug, p.Up, p.Ports)
	// Alertas SFP (#313): RX baja o temperatura alta en módulos ópticos.
	// Se emiten aquí (no en polledFromAgent) para que el dedup del motor
	// colapse duplicados entre beacons del mismo switch.
	s.emitSFPAlerts(p.Slug, labels, sfpByPort)
	// El beacon no sondea MACs: viaja con la ÚLTIMA tabla conocida (del
	// datagrama FDB) en vez de nil. Así el estado persistido sobrevive a los
	// reinicios del server (restore con MACs) y no hay ventana de 5 min sin
	// atribución tras cada arranque. Un FDB real vacío sigue llegando como {}
	// (estado) y nunca como nil (ausencia).
	var macs map[string]string
	if prev, okPrev := s.agents.StalePayload(p.Slug); okPrev && prev != nil && prev.Data.FDB != nil {
		macs = prev.Data.FDB.MACs
	}
	pl := &probe.Payload{
		Router:   p.Slug,
		Ts:       time.Now().Unix(),
		Version:  beaconVersion,
		Kind:     "external",
		Interval: beaconIntervalSec,
		Data:     probe.PayloadData{FDB: &probe.FDBData{MACs: macs, Ports: ports}},
	}
	// #2184: vecinos LLDP recibidos por el switch. Solo los lleva el
	// datagrama de estado; el de FDB no los repite y el anti-parpadeo del
	// consumidor conserva la última sección buena.
	if ld := beaconLldpData(p.Lldp); ld != nil {
		pl.Data.Lldp = ld
	}
	// #865: si el beacon trae fw/up/mac (spec 2026-09), son más frescos que
	// el sondeo de consola y no necesitan login web, que con la sesión única
	// del firmware le roba la sesión a quien esté usando la UI (#863).
	if p.Up > 0 || p.Fw != "" {
		b := &probe.BoardInfo{}
		b.Release.Description = "RTLPlayground " + p.Fw
		brMac, _ := macaddr.ParseOrWarn(beaconWarn, "beacon.bridge router="+p.Slug, p.Mac)
		pl.Data.System = &probe.SystemData{
			Board:     b,
			SysInfo:   &probe.SysInfo{Uptime: float64(p.Up)},
			BridgeMAC: brMac.String(),
		}
		// #2361: la versión del datagrama sirve para la tarjeta de firmware
		// sin entrar en la consola, y el hostname sigue necesitando un sondeo
		// (no viaja en el beacon) mientras el nombre sea el automático.
		if s.rtlConsole != nil {
			s.rtlConsole.noteBeacon(p.Slug, p.Fw)
		}
		s.maybeAdoptSwitchHostname(p.Slug, src)
	} else {
		// #639: el beacon no lleva firmware/uptime; el server los obtiene de
		// la consola HTTP del switch (poll cacheado) y los adjunta como
		// System para que polledFromAgent los convierta en board/uptimeSec.
		s.attachRTLConsole(p.Slug, src, pl)
	}
	// Fallback de cambios de link por delta entre beacons (#291): si el
	// firmware no manda eventos, el cambio se detecta comparando el payload
	// anterior. Con eventos, el título idéntico hace que el dedup del engine
	// colapse el duplicado. Solo con datagramas que traen bocas (el FDB
	// dedicado repite las anteriores: no hay cambio que evaluar).
	if len(p.Ports) > 0 {
		if prev, okPrev := s.agents.StalePayload(p.Slug); okPrev && prev != nil && prev.Data.FDB != nil {
			was := map[string]bool{}
			for _, ep := range prev.Data.FDB.Ports {
				was[ep.ID] = ep.Up
			}
			for _, np := range ports {
				if before, ok := was[np.ID]; ok && before != np.Up {
					s.emitPortLinkChange(p.Slug, np.Label, np.Up)
				}
			}
		}
	}
	s.agents.Ingest(pl)
	s.persistAgentState(p.Slug, s.agents.Snapshot(p.Slug))
	s.beaconSeqNote(p.Slug, p.Seq)
}

// handleBeaconEvent traduce un evento del firmware a alertas del feed (#291).
func (s *server) handleBeaconEvent(p beaconPacket) {
	eng := s.alertsEngine()
	if eng == nil {
		return
	}
	labels := s.lastPortLabels(p.Slug)
	portName := fmt.Sprintf("port %d", p.Port)
	if l := labels[fmt.Sprintf("lan%d", p.Port)]; l != "" {
		portName = fmt.Sprintf("%s (port %d)", l, p.Port)
	}
	id := fmt.Sprintf("beacon-%s-%s-%d-%d", p.Ev, p.Slug, p.Port, time.Now().UnixMilli())
	ev := alerts.AlertEvent{
		ID: id, Category: alerts.CatSystem, Urgent: false,
		Severity: "warn", Time: "just now", RouterID: p.Slug,
	}
	switch p.Ev {
	case "loop":
		ev.Urgent = true
		ev.Title = "Loop detected on " + portName
		ev.Description = fmt.Sprintf(
			"The switch guard detected MAC %s on two ports and disabled %s",
			p.Mac, portName)
		ev.Type = alerts.TypeSwitchLoop
		ev.Vars = map[string]string{"port": portName, "mac": p.Mac}
	case "port_disabled":
		ev.Title = "Port disabled: " + portName
		ev.Description = "Disabled by the loop guard; will retry in 5 min (max 3 times)"
		ev.Type = alerts.TypePortDisabled
		ev.Vars = map[string]string{"port": portName}
	case "port_recovered":
		ev.Severity = "ok"
		ev.Title = "Port re-enabled: " + portName
		ev.Description = "The loop guard re-enabled the port"
		ev.Type = alerts.TypePortRecovered
		ev.Vars = map[string]string{"port": portName}
	case "port_down":
		ev.Title = "Link down on " + portName
		ev.Description = "The switch beacon reports a link loss"
		ev.Type = alerts.TypeLinkDown
		ev.Vars = map[string]string{"port": portName}
	case "port_up":
		ev.Severity = "ok"
		ev.Title = "Link restored on " + portName
		ev.Description = "The switch beacon reports an active link"
		ev.Type = alerts.TypeLinkUp
		ev.Vars = map[string]string{"port": portName}
	default:
		log.Printf("[netpulse:beacon] unknown event %q from %s", p.Ev, p.Slug)
		return
	}
	eng.Emit(ev)
}

// emitPortLinkChange: alerta de cambio de link detectada por delta (#291).
// Mismos títulos que los eventos para que el dedup colapse duplicados.
func (s *server) emitPortLinkChange(slug, label string, up bool) {
	eng := s.alertsEngine()
	if eng == nil {
		return
	}
	name := label
	if name == "" {
		name = "a port"
	}
	var ev alerts.AlertEvent
	if up {
		ev = alerts.AlertEvent{
			ID:       fmt.Sprintf("beacon-port-up-%s-%d", slug, time.Now().UnixMilli()),
			Category: alerts.CatSystem, Severity: "ok", Time: "just now",
			RouterID: slug, Title: "Link restored on " + name,
			Description: "Detected by the change between beacons",
			Type:        alerts.TypeLinkUp,
			Vars:        map[string]string{"port": name},
		}
	} else {
		ev = alerts.AlertEvent{
			ID:       fmt.Sprintf("beacon-port-down-%s-%d", slug, time.Now().UnixMilli()),
			Category: alerts.CatSystem, Severity: "warn", Time: "just now",
			RouterID: slug, Title: "Link down on " + name,
			Description: "Detected by the change between beacons",
			Type:        alerts.TypeLinkDown,
			Vars:        map[string]string{"port": name},
		}
	}
	eng.Emit(ev)
}

// sfpAlertRxLow: umbral de RX power (dBm) por debajo del cual se alerta (#313).
const sfpAlertRxLow = -14.0

// sfpAlertTempHigh: umbral de temperatura (°C) por encima del cual se alerta (#313).
const sfpAlertTempHigh = 70.0

// emitSFPAlerts emite alertas por diagnóstico SFP fuera de rango (#313).
// RX power < -14 dBm o temperatura > 70 °C. No urgentes, categoría System.
func (s *server) emitSFPAlerts(slug string, labels map[string]string, sfpByPort map[int]*probe.SfpInfo) {
	eng := s.alertsEngine()
	if eng == nil {
		return
	}
	for portNum, sfp := range sfpByPort {
		id := fmt.Sprintf("lan%d", portNum)
		portName := fmt.Sprintf("port %d", portNum)
		if l := labels[id]; l != "" {
			portName = fmt.Sprintf("%s (port %d)", l, portNum)
		}
		if sfp.RxPower < sfpAlertRxLow {
			eng.Emit(alerts.AlertEvent{
				ID:       fmt.Sprintf("sfp-rx-%s-%d", slug, portNum),
				Category: alerts.CatSystem, Urgent: false,
				Severity: "warn", Time: "just now", RouterID: slug,
				Title:       fmt.Sprintf("SFP RX low on %s", portName),
				Description: fmt.Sprintf("RX power %.1f dBm (threshold %.0f dBm)", sfp.RxPower, sfpAlertRxLow),
				Type:        alerts.TypeSfpRxLow,
				Vars:        map[string]string{"port": portName, "rx": fmt.Sprintf("%.1f", sfp.RxPower), "threshold": fmt.Sprintf("%.0f", sfpAlertRxLow)},
			})
		}
		if sfp.Temperature > sfpAlertTempHigh {
			eng.Emit(alerts.AlertEvent{
				ID:       fmt.Sprintf("sfp-temp-%s-%d", slug, portNum),
				Category: alerts.CatSystem, Urgent: false,
				Severity: "warn", Time: "just now", RouterID: slug,
				Title:       fmt.Sprintf("SFP hot on %s", portName),
				Description: fmt.Sprintf("Temperature %.1f °C (threshold %.0f °C)", sfp.Temperature, sfpAlertTempHigh),
				Type:        alerts.TypeSfpTempHigh,
				Vars:        map[string]string{"port": portName, "temp": fmt.Sprintf("%.1f", sfp.Temperature), "threshold": fmt.Sprintf("%.0f", sfpAlertTempHigh)},
			})
		}
	}
}

// recordBeaconPortSamples persists beacon frame counts as port series samples
// (issue #302). Beacon ports carry cumulative tx/rx frame counts and link speed
// but no byte counters (the 8051 firmware does not track bytes per port).
func (s *server) recordBeaconPortSamples(slug string, up uint32, bps []beaconPort) {
	if s.db == nil || s.db.PortSeries == nil || len(bps) == 0 {
		return
	}
	// #2221: los contadores viajan en 32 bits y la serie los espera
	// monótonos. El desenrollo va aquí, con el uptime del datagrama para
	// distinguir una vuelta de un reinicio; deriveFps no cambia.
	samples := make([]portseries.PortSample, len(bps))
	s.beaconCntMu.Lock()
	if s.beaconCnt == nil {
		s.beaconCnt = map[string]beaconCounter{}
	}
	for i, bp := range bps {
		portID := fmt.Sprintf("lan%d", bp.N)
		rxKey := slug + "|" + portID + "|rx"
		txKey := slug + "|" + portID + "|tx"
		rxPrev, rxOK := s.beaconCnt[rxKey]
		txPrev, txOK := s.beaconCnt[txKey]
		rx, rxNext := unwrapBeaconCounter(rxPrev, rxOK, bp.Rx, up)
		tx, txNext := unwrapBeaconCounter(txPrev, txOK, bp.Tx, up)
		s.beaconCnt[rxKey] = rxNext
		s.beaconCnt[txKey] = txNext
		samples[i] = portseries.PortSample{
			RouterID: slug,
			PortID:   portID,
			RxBytes:  uint64(bp.Ih)<<32 | uint64(bp.Il),
			TxBytes:  uint64(bp.Oh)<<32 | uint64(bp.Ol),
			RxFrames: rx,
			TxFrames: tx,
			RxErrors: uint64(bp.Ie),
			TxErrors: uint64(bp.Oe),
		}
	}
	s.beaconCntMu.Unlock()
	now := time.Now()
	for i, bp := range bps {
		if bp.N < 1 || bp.N > 32 {
			continue
		}
		speedMbps := 0
		if sp, ok := beaconLinkSpeed[bp.L]; ok && bp.L != 0 {
			switch {
			case sp == "10G":
				speedMbps = 10000
			case sp == "5G":
				speedMbps = 5000
			case sp == "2.5G":
				speedMbps = 2500
			case sp == "1G":
				speedMbps = 1000
			case sp == "500M":
				speedMbps = 500
			case sp == "100M":
				speedMbps = 100
			case sp == "10M":
				speedMbps = 10
			}
		}
		sample := samples[i]
		sample.TS = now
		sample.SpeedMbps = speedMbps
		_ = s.db.PortSeries.RecordSample(sample)
	}
}

// alertsEngine devuelve el motor de alertas del adapter (nil si no hay).
func (s *server) alertsEngine() *alerts.Engine {
	if s.adapter == nil {
		return nil
	}
	return s.adapter.AlertsEngine()
}

// lastPortLabels extrae {id: label} del último payload conocido del slug
// (el del scraper, que viaja con nombres desde v2.1). Usado para enriquecer
// los puertos del beacon, que viajan sin labels.
func (s *server) lastPortLabels(slug string) map[string]string {
	out := map[string]string{}
	if s.agents == nil {
		return out
	}
	st, ok := s.agents.StalePayload(slug)
	if !ok || st == nil || st.Data.FDB == nil {
		return out
	}
	for _, p := range st.Data.FDB.Ports {
		if p.Label != "" {
			out[p.ID] = p.Label
		}
	}
	return out
}

// beaconSeqNote registra el seq por slug: un salto distinto de +1 indica
// pérdida, reorden o replay. Acepta siempre (el beacon es idempotente); el
// salto queda logueado para diagnóstico.
func (s *server) beaconSeqNote(slug string, seq uint32) {
	s.beaconSeqMu.Lock()
	old, had := s.beaconSeq[slug]
	if s.beaconSeq == nil {
		s.beaconSeq = map[string]uint32{}
	}
	if had && seq != old+1 {
		log.Printf("[netpulse:beacon] %s: seq %d after %d (loss, reordering, or replay)", slug, seq, old)
	}
	s.beaconSeq[slug] = seq
	s.beaconSeqMu.Unlock()

	// Firma de reboot (regalo del firmware): el seq arranca en 1 tras el
	// boot, así que un salto a 1 (o 0) desde uno mayor = reinicio del
	// switch. El wrap de uint32 daría el mismo salto una vez cada 136 años.
	if had && seq <= 1 && old > 1 {
		// #639: un reboot invalida el bootUnix cacheado de la consola (el
		// contador de segundos del switch volvió a 0); el próximo beacon
		// re-sincroniza con un poll nuevo.
		if s.rtlConsole != nil {
			s.rtlConsole.invalidate(slug)
		}
		if eng := s.alertsEngine(); eng != nil {
			eng.Emit(alerts.AlertEvent{
				ID:       fmt.Sprintf("beacon-reboot-%s-%d", slug, time.Now().UnixMilli()),
				Category: alerts.CatSystem, Severity: "info", Time: "just now",
				RouterID: slug, Title: "Switch rebooted",
				Description: fmt.Sprintf("The beacon counter of %s restarted (seq %d after %d): the switch booted again", slug, seq, old),
				Type:        alerts.TypeSwitchRebooted,
				Vars:        map[string]string{"router": slug, "seq": fmt.Sprintf("%d", seq), "prev": fmt.Sprintf("%d", old)},
			})
		}
	}
}

// startBeaconListener abre el socket UDP y sirve beacons hasta que el
// proceso termine (o se cierre el conn). Devuelve la dirección bindeada
// (útil con :0 en tests).
func (s *server) startBeaconListener(addr string) (net.Addr, error) {
	if s.agents == nil {
		return nil, fmt.Errorf("no agent registry")
	}
	pc, err := net.ListenPacket("udp", addr)
	if err != nil {
		return nil, err
	}
	s.beaconConn = pc
	go func() {
		buf := make([]byte, beaconMaxDatagram)
		for {
			n, src, err := pc.ReadFrom(buf)
			if err != nil {
				return // socket cerrado
			}
			if src == nil {
				continue
			}
			// #367: probe de descubrimiento zero-touch (NetGrip). Se
			// contesta unicast y no entra en la vía del beacon.
			if isDiscoveryProbe(buf[:n]) {
				s.answerDiscovery(pc, src)
				continue
			}
			host, _, splitErr := net.SplitHostPort(src.String())
			if splitErr != nil {
				host = src.String()
			}
			s.ingestBeacon(host, buf[:n])
		}
	}()
	return pc.LocalAddr(), nil
}

// recordBeaconCandidate guarda/refresca un anuncio de descubrimiento (#291).
func (s *server) recordBeaconCandidate(src string, p beaconPacket) {
	s.beaconCandMu.Lock()
	defer s.beaconCandMu.Unlock()
	if s.beaconCand == nil {
		s.beaconCand = map[string]beaconCandidate{}
	}
	if _, known := s.beaconCand[src]; !known && len(s.beaconCand) >= beaconCandidateMax {
		s.purgeBeaconCandidates(time.Now())
		if len(s.beaconCand) >= beaconCandidateMax {
			return
		}
	}
	s.beaconCand[src] = beaconCandidate{
		IP: src, Dev: p.Dev, Fw: p.Fw, Ports: len(p.Ports),
		LastSeen: time.Now().Unix(),
	}
}

// dropBeaconCandidate elimina el candidato de una IP (beacon validado).
func (s *server) dropBeaconCandidate(src string) {
	s.beaconCandMu.Lock()
	defer s.beaconCandMu.Unlock()
	delete(s.beaconCand, src)
}

// purgeBeaconCandidates borra los caducados. Requiere beaconCandMu.
func (s *server) purgeBeaconCandidates(now time.Time) {
	for ip, c := range s.beaconCand {
		if now.Sub(time.Unix(c.LastSeen, 0)) > beaconCandidateTTL {
			delete(s.beaconCand, ip)
		}
	}
}

// beaconCandidates lista los candidatos vivos (TTL), ordenados por IP.
func (s *server) beaconCandidates() []beaconCandidate {
	s.beaconCandMu.Lock()
	defer s.beaconCandMu.Unlock()
	out := []beaconCandidate{}
	s.purgeBeaconCandidates(time.Now())
	for _, c := range s.beaconCand {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].IP < out[j].IP })
	return out
}
