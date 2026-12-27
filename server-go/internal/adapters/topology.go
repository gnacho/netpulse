package adapters

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/gnacho/netpulse/agent/macaddr"
)

// ---------------------------------------------------------------------------
// Inferencia de topología v5 (FDB): puertos físicos, switches/bridges e
// hipervisores. Función pura (sin SSH ni BD) para ser testeable.
//
// Reglas (plan 2-Ago-2026; regla de anclaje refinada 2-Ago-2026):
//   - Un puerto físico (lanN) con UNA MAC aprendida = cableado directo →
//     Device.Port.
//   - Un puerto con VARIAS MACs = algo multiplexándolo (switch, hipervisor,
//     PLC…). El FDB no dice qué: OUI heterogéneo → "inferred" (círculo
//     dashed, sin afirmar); alguna MAC con OUI de hipervisor y exactamente
//     un host → "hypervisor" (sus VMs se anidan bajo el host).
//   - Se excluyen las MACs de los propios routers (su bridge br-lan) y las
//     de clientes atribuidos a OTROS routers (los clientes wifi de un AP
//     aparecen en el FDB del gateway por el puerto del uplink).
//   - Anclaje: un nodo "inferred" se crea en el gateway, en las unidades
//     AgentOnly y en las bocas que el grafo de la flota sabe que no son uplink
//     (canInferSwitch). Un uplink aprende las MACs de toda la LAN y el FDB solo
//     no lo distingue de un switch local: sin esa certeza no se afirma nada, los
//     clientes quedan "sin evidencia" y el frontend los cuelga del gateway.
//     Única excepción: hipervisor con evidencia clara (MACs OUI de hipervisor +
//     exactamente un host) = servidor con VMs tras ese AP.
//   - LLDP (Fase 2, contrato C2): si en un puerto multi-MAC se anuncia un
//     vecino LLDP cuya chassis-MAC está entre las aprendidas, el equipo que
//     multiplexa queda IDENTIFICADO → nodo "managed" (nombre/mgmt-ip/caps
//     anunciados). Es evidencia positiva, como la de hipervisor: aplica
//     también tras un AP (el uplink al gateway no puede promover porque su
//     MAC está excluida de las aprendidas). Además, cualquier vecino cuya
//     chassis-MAC sea un Device conocido puebla Device.Lldp. Sin datos LLDP
//     todo sigue exactamente como antes (inferred/hypervisor + reglas OUI).
// ---------------------------------------------------------------------------

// hypervisorOUI: prefijos de MAC de hipervisores conocidos.
var hypervisorOUI = [][3]byte{
	{0xBC, 0x24, 0x11}, // Proxmox VE
	{0x00, 0x50, 0x56}, // VMware (ESXi/Workstation)
	{0x00, 0x0C, 0x29}, // VMware
	{0x00, 0x15, 0x5D}, // Hyper-V
	{0x52, 0x54, 0x00}, // KVM/QEMU
	{0x08, 0x00, 0x27}, // VirtualBox
}

func isHypervisorMAC(mac macaddr.MAC) bool {
	b := mac.As6()
	oui := [3]byte{b[0], b[1], b[2]}
	for _, p := range hypervisorOUI {
		if oui == p {
			return true
		}
	}
	return false
}

// fdbByPort invierte el FDB: puerto → MACs (el WAN no es distribución LAN).
func fdbByPort(fdb map[macaddr.MAC]string) map[string][]macaddr.MAC {
	byPort := map[string][]macaddr.MAC{}
	for mac, port := range fdb {
		if port == "wan" {
			continue
		}
		byPort[port] = append(byPort[port], mac)
	}
	return byPort
}

// filterPortClients filtra las MACs aprendidas en una boca de FDB a los
// clientes cableados que cumplen acceptRouter, deduplicando los alias
// enlazados (#1151) mediante la MAC canónica del dispositivo para no depender
// del orden de iteración del mapa FDB.
func filterPortClients(portMACs []macaddr.MAC, byMAC map[macaddr.MAC]int, devices []Device, routerMACs map[macaddr.MAC]bool, requireOnline bool, acceptRouter func(Device) bool) []macaddr.MAC {
	kept := make([]macaddr.MAC, 0, len(portMACs))
	seenDev := map[int]bool{}
	for _, mac := range portMACs {
		if routerMACs[mac] {
			continue
		}
		if idx, ok := byMAC[mac]; ok {
			d := devices[idx]
			if !acceptRouter(d) || (requireOnline && !d.Online) {
				continue
			}
			if d.Band != "cable" && d.Band != "—" {
				continue
			}
			if seenDev[idx] {
				continue
			}
			seenDev[idx] = true
			mac = d.MAC
		} else if requireOnline {
			continue
		}
		kept = append(kept, mac)
	}
	return kept
}

// keptMacsForPort: MACs del puerto `port` que cuentan como clientes reales
// del router (excluye las MACs de identidad de la flota y los clientes de OTROS
// routers: los clientes wifi de un AP aparecen en el FDB del gateway por el
// puerto del uplink). Con requireOnline=true (puertos interiores de bajada) solo
// cuentan los dispositivos en línea atribuidos al router. Ese puerto ve tránsito
// de todo el subárbol aguas abajo (MACs bloqueadas, filtradas o de
// infraestructura), y un cliente apagado cae al gateway solo por defecto: ni unas
// ni otro prueban que haya un switch en el enlace.
func keptMacsForPort(portMACs []macaddr.MAC, routerID string, byMAC map[macaddr.MAC]int, devices []Device, routerMACs map[macaddr.MAC]bool, requireOnline bool) []macaddr.MAC {
	return filterPortClients(portMACs, byMAC, devices, routerMACs, requireOnline, func(d Device) bool {
		return d.RouterID == routerID
	})
}

// fdbPortMACs: las MACs que el FDB aprendio en un puerto (orden indiferente).
func fdbPortMACs(fdb map[macaddr.MAC]string, port string) []macaddr.MAC {
	out := make([]macaddr.MAC, 0, 8)
	for mac, p := range fdb {
		if p == port {
			out = append(out, mac)
		}
	}
	return out
}

// portHasForeignUnit: el puerto aprende equipos que ya estan atribuidos a OTRA
// unidad de flota (distinta del propio switch y del gateway). Eso solo pasa en
// un enlace entre unidades (el uplink de un switch aprende toda la red del otro
// lado), asi que el puerto no es una rama local y no debe generar hoja #2348.
func portHasForeignUnit(portMACs []macaddr.MAC, byMAC map[macaddr.MAC]int, devices []Device, switchID, gatewayID string) bool {
	for _, mac := range portMACs {
		idx, ok := byMAC[mac]
		if !ok {
			continue
		}
		rid := devices[idx].RouterID
		if rid != switchID && rid != gatewayID && rid != "" {
			return true
		}
	}
	return false
}

// leafSwitchClients (#1325): MACs de un puerto del FDB de un SWITCH gestionado
// que cuentan como clientes para el umbral de switch hoja (>= 2). Excluye las
// bridge-MACs de la flota y los clientes wifi conocidos (los de un AP que
// transitan por el switch). A diferencia de keptMacsForPort, no filtra por
// RouterID: los clientes cableados de un switch se atribuyen al DHCP server
// (casi siempre el gateway), no al switch, y aquí importa el enlace físico.
//
// #2348: la excepción son los equipos que YA estan atribuidos a otra unidad de
// flota por su propia FDB. Esos estan al otro lado del puerto (un uplink entre
// switches aprende toda la red remota) y reclamarlos aquí pintaba el uplink
// como switch hoja y colgaba hipervisores del switch equivocado. requireOnline
// significa lo mismo que en keptMacsForPort.
func leafSwitchClients(portMACs []macaddr.MAC, byMAC map[macaddr.MAC]int, devices []Device, routerMACs map[macaddr.MAC]bool, switchID, gatewayID string, requireOnline bool) []macaddr.MAC {
	return filterPortClients(portMACs, byMAC, devices, routerMACs, requireOnline, func(d Device) bool {
		return d.RouterID == switchID || d.RouterID == gatewayID
	})
}

// hypervisorHostMAC: MAC del host de un hipervisor claro en `kept` (MACs OUI
// de hipervisor + exactamente un host normal, siendo ese host un Device del
// router). Vacío+false si el puerto no es un hipervisor claro.
func hypervisorHostMAC(kept []macaddr.MAC, routerID string, byMAC map[macaddr.MAC]int, devices []Device) (macaddr.MAC, bool) {
	var vmMACs, hostMACs []macaddr.MAC
	for _, mac := range kept {
		if isHypervisorMAC(mac) {
			vmMACs = append(vmMACs, mac)
		} else {
			hostMACs = append(hostMACs, mac)
		}
	}
	if len(vmMACs) > 0 && len(hostMACs) == 1 {
		// #2348: el host de un hipervisor es hardware fisico, con MAC
		// universal. Una MAC local (bit 0x02 del primer octeto), como la de
		// un CT/VM de Proxmox, no puede ser el host de la caja: era la
		// firma de un "hipervisor" falso con dos invitados en el mismo puerto.
		if !isUniversalMAC(hostMACs[0]) {
			return macaddr.MAC{}, false
		}
		if hidx, ok := byMAC[hostMACs[0]]; ok && devices[hidx].RouterID == routerID {
			return hostMACs[0], true
		}
	}
	return macaddr.MAC{}, false
}

// isUniversalMAC: MAC asignada por el fabricante (bit local del primer octeto
// a 0). Las MAC de invitados virtuales (Proxmox, Docker, aleatorias de
// privacidad) llevan ese bit a 1.
func isUniversalMAC(mac macaddr.MAC) bool {
	return mac.IsValid() && !mac.IsLocallyAdministered()
}

// canonicalDeviceMAC devuelve la MAC canónica del Device al que corresponde mac
// (incluidos sus alias enlazados #1151), o mac tal cual si no es un dispositivo
// conocido.
func canonicalDeviceMAC(mac macaddr.MAC, byMAC map[macaddr.MAC]int, devices []Device) macaddr.MAC {
	if idx, ok := byMAC[mac]; ok {
		return devices[idx].MAC
	}
	return mac
}

// attachKeptToDist: setPort para los clientes cableados del puerto y cuelga
// del distnode a todos salvo al propio switch (SPEC-CANON D2: sin self-attach).
func attachKeptToDist(devices []Device, byMAC map[macaddr.MAC]int, routerID, distID, port, portLabel string, kept []macaddr.MAC, switchMac macaddr.MAC) {
	switchIdx := -1
	if switchMac.IsValid() {
		if idx, ok := byMAC[switchMac]; ok {
			switchIdx = idx
		}
	}
	for _, mac := range kept {
		idx, ok := byMAC[mac]
		if !ok || devices[idx].RouterID != routerID {
			continue
		}
		devices[idx].Port = port
		devices[idx].PortLabel = portLabel
		if mac == switchMac || idx == switchIdx {
			continue
		}
		devices[idx].AttachTo = distID
	}
}

// inferLldpLinks: Fase LLDP-first (issue #300), ANTES del análisis FDB. Usa
// los vecinos LLDP como ground truth de los enlaces de infraestructura
// (router↔switch y switch↔switch): crea el distnode "managed" de cada switch
// identificado y encadena las cadenas switch→switch con Parent. Devuelve los
// puertos ya resueltos por LLDP para que el bucle FDB los salte.
//
// Un vecino que identifica a un ROUTER regular (glinet/openwrt) NO genera
// nodo managed: es un enlace router↔router (uplink), su puerto queda resuelto.
// Un puerto hipervisor claro se deja para el FDB (la evidencia de hipervisor
// manda sobre la de LLDP).
func inferLldpLinks(polled map[string]*routerPolled, devices []Device, byMAC map[macaddr.MAC]int, routerMACs map[macaddr.MAC]bool, routers []routerIdentity) ([]DistributionNode, map[string]map[string]bool) {
	handled := map[string]map[string]bool{}
	markHandled := func(routerID, port string) {
		if handled[routerID] == nil {
			handled[routerID] = map[string]bool{}
		}
		handled[routerID][port] = true
	}
	distByMac := map[macaddr.MAC]string{}

	routerIDs := slices.Sorted(maps.Keys(polled))

	var dists []DistributionNode
	for _, routerID := range routerIDs {
		p := polled[routerID]
		if len(p.lldp) == 0 {
			continue
		}
		byPort := fdbByPort(p.fdb)
		for i := range p.lldp {
			nb := &p.lldp[i]
			if nb.Port == "" {
				continue
			}
			if handled[routerID][nb.Port] {
				continue
			}
			kept := keptMacsForPort(byPort[nb.Port], routerID, byMAC, devices, routerMACs, false)
			if len(kept) == 0 {
				continue
			}
			ri := neighborIsRouter(nb, routers, routerID)
			if ri != nil {
				if ri.Type != "managed-switch" {
					// Router regular: enlace router↔router (uplink), no switch.
					markHandled(routerID, nb.Port)
					continue
				}
				// Router de tipo managed-switch: es un switch (issue #252).
				//
				// #2084: pero si este router ya aprende la MAC del vecino por
				// OTRO puerto, el enlace real es ese y el LLDP que llega aqui
				// viene de un segmento L2 compartido (un AP en medio). El caso
				// medido: A aprende la MAC de B en su LAG y recibe los LLDP de
				// B por un access port que spanning tree tiene en Discarding.
				// Materializar el nodo ahi dibujaba el mismo switch dos veces,
				// sobre una entrada FDB que oscila con cada trama LLDP.
				if learned, ok := p.fdb[ri.BrMac]; ok && !strings.EqualFold(learned, nb.Port) {
					markHandled(routerID, nb.Port)
					continue
				}
			} else if !nb.ChassisMac.IsValid() || !slices.Contains(kept, canonicalDeviceMAC(nb.ChassisMac, byMAC, devices)) {
				// Ni identidad de router ni chassis-MAC aprendida en el puerto
				// (kept guarda la MAC canónica, así que el chassis-MAC se
				// normaliza por si es un alias enlazado): no hay evidencia de
				// que sea el equipo que multiplexa.
				continue
			}
			if _, isHyp := hypervisorHostMAC(kept, routerID, byMAC, devices); isHyp {
				continue
			}
			if len(kept) == 1 {
				continue // cableado directo, sin nodo de distribución
			}
			if nb.ChassisMac.IsValid() {
				if _, dup := distByMac[nb.ChassisMac]; dup {
					markHandled(routerID, nb.Port)
					continue
				}
			}
			id := fmt.Sprintf("dist-%s-%s", routerID, nb.Port)
			parent := ""
			if p.brMac.IsValid() {
				parent = distByMac[p.brMac]
			}
			if nb.ChassisMac.IsValid() {
				distByMac[nb.ChassisMac] = id
			}
			dists = append(dists, DistributionNode{
				ID: id, Kind: "managed", RouterID: routerID, Port: nb.Port,
				PortLabel: portLabel(p, nb.Port), Parent: parent,
				MacCount: len(kept), Name: nb.displayName(), Ip: nb.Mgmt,
				Mac: nb.ChassisMac, Lldp: nb.info(),
			})
			if nb.ChassisMac.IsValid() {
				if idx, ok := byMAC[nb.ChassisMac]; ok {
					devices[idx].Infra = "managed-switch"
				}
			}
			attachKeptToDist(devices, byMAC, routerID, id, nb.Port, portLabel(p, nb.Port), kept, nb.ChassisMac)
			markHandled(routerID, nb.Port)
		}
	}
	return dists, handled
}

// cfgIsSwitch: el disyuntivo de rol "Switch" de buildRouter (#661/#1137):
// agent-only, managed-switch, o external sondeado por SNMP. La pasada de
// claim (#1417) usa el mismo criterio para decidir qué unidades de flota
// pueden reclamar clientes con su FDB.
func cfgIsSwitch(c RouterConfig) bool {
	return c.AgentOnly || c.Type == "managed-switch" || (c.Type == "external" && c.SnmpEnabled)
}

// claimSwitchFdbClients (#1417): los clientes cableados atribuidos al gateway
// que la FDB de un switch de flota aprendió en un puerto que NO es su root
// port están físicamente detrás de ese switch, aunque la única atribución
// DHCP disponible sea la del gateway (los switches SNMP no dan DHCP ni LLDP
// útil: para la atribución son clientes del gateway; ver leafSwitchClients).
//
// Reglas:
//   - Root port del switch = el puerto donde su FDB aprende la bridge-MAC del
//     gateway (#1373). Sin esa MAC en su FDB el switch no reclama nada: sin
//     root port no se distingue arriba de abajo.
//   - Si varios switches reclaman la misma MAC (el trunk de sw1 ve también a
//     los clientes de sw2), gana el más profundo según uplinks (ya fusionados
//     con precedencia override > lldp > fdb); empate de profundidad → id menor
//     (determinista).
//   - Un puerto del switch con hoja inferida #1325 ya creada recibe los
//     attach de sus clientes (la hoja se llena; no se rodea).
//   - Solo se re-anclan devices atribuidos al gateway con banda cable/"—"
//     cuyo attach esté vacío o apunte a un distnode del gateway (el blob
//     sombra #1374): un attach a un device-hub (hipervisor) o a un distnode
//     de otro router no se toca. Los blobs del gateway que queden vacíos los
//     absorbe después la pasada #1374 sin dejar huérfanos.
//
// Mutates devices; dists solo se lee.
func claimSwitchFdbClients(polled map[string]*routerPolled, devices []Device, dists []DistributionNode, gatewayID string, uplinks map[string]topoParent) {
	if gatewayID == "" {
		return
	}
	gw := polled[gatewayID]
	if gw == nil || !gw.brMac.IsValid() {
		return
	}
	byMAC := make(map[macaddr.MAC]int, len(devices))
	for i := range devices {
		byMAC[devices[i].MAC] = i
	}
	gwMac := gw.brMac
	routerMACs := map[macaddr.MAC]bool{}
	ids := polledIDs(polled)
	for _, id := range ids {
		if mac := polled[id].brMac; mac.IsValid() {
			routerMACs[mac] = true
		}
	}

	// Profundidad desde el gateway según los uplinks ya fusionados para el
	// desempate entre switches. Un switch sin camino al gateway (sin evidencia,
	// cadena cortada o ciclo) no tiene profundidad: cuenta 0 y pierde frente a
	// cualquiera anclado.
	depth := uplinkDepths(gatewayID, ids, uplinks)

	// Reclamos por MAC: el switch más profundo gana.
	type swClaim struct {
		switchID string // switch que aprende la MAC (para portLabel)
		target   string // id del switch o de su hoja #1325
		port     string
		depth    int
	}
	best := map[macaddr.MAC]swClaim{}
	for _, sid := range ids {
		if sid == gatewayID {
			continue
		}
		p := polled[sid]
		if !cfgIsSwitch(p.cfg) || len(p.fdb) == 0 {
			continue
		}
		root := p.fdb[gwMac]
		if root == "" {
			continue // sin root port conocido: no se distingue arriba de abajo
		}
		for mac, port := range p.fdb {
			if port == root {
				continue
			}
			if routerMACs[mac] {
				continue
			}
			// #2348: un puerto que aprende equipos ya atribuidos a otra
			// unidad de flota es un enlace entre unidades (el uplink de un
			// switch aprende toda la red del otro lado), no una rama del
			// switch: reclamar ahi colgaba del switch equivocado equipos que
			// estaban detras de la otra unidad.
			if portHasForeignUnit(fdbPortMACs(p.fdb, port), byMAC, devices, sid, gatewayID) {
				continue
			}
			// Un puerto con hoja #1325 ya creada reclama para la hoja.
			target := sid
			for _, dn := range dists {
				if dn.RouterID == sid && dn.Port == port && (dn.Kind == "inferred" || dn.Kind == "managed") {
					target = dn.ID
					break
				}
			}
			c := swClaim{switchID: sid, target: target, port: port, depth: depth[sid]}
			if prev, ok := best[mac]; ok {
				if c.depth < prev.depth || (c.depth == prev.depth && target >= prev.target) {
					continue
				}
			}
			best[mac] = c
		}
	}
	if len(best) == 0 {
		return
	}

	// Aplicar: solo gateway-atribuidos cableados con attach vacío o a blob
	// del gateway; device-hubs y distnodes ajenos intactos.
	distRouter := map[string]string{}
	for _, dn := range dists {
		distRouter[dn.ID] = dn.RouterID
	}
	for i := range devices {
		d := &devices[i]
		if d.RouterID != gatewayID || (d.Band != "cable" && d.Band != "—") {
			continue
		}
		if d.AttachTo != "" && distRouter[d.AttachTo] != gatewayID {
			continue // device-hub, distnode de otro router o id desconocido
		}
		c, ok := best[d.MAC]
		if !ok {
			continue
		}
		d.AttachTo = c.target
		d.Port = c.port
		d.PortLabel = portLabel(polled[c.switchID], c.port)
	}
}

// resolveApNodes (#2570): un ApBssid que es la MAC de un nodo del grafo del
// mismo router (el AP de un controlador que habla por varios) da al cliente
// el id y el nombre de su AP. Sin nodo, el cliente se queda con el BSSID tal
// como lo manda la fuente.
func resolveApNodes(devices []Device, dists []DistributionNode) {
	var byMac map[macaddr.MAC]DistributionNode
	for _, dn := range dists {
		if !dn.Mac.IsValid() {
			continue
		}
		if byMac == nil {
			byMac = map[macaddr.MAC]DistributionNode{}
		}
		if _, dup := byMac[dn.Mac]; !dup {
			byMac[dn.Mac] = dn
		}
	}
	if byMac == nil {
		return
	}
	for i := range devices {
		d := &devices[i]
		if d.ApBssid == "" || d.ApID != "" {
			continue
		}
		m, err := macaddr.Parse(d.ApBssid)
		if err != nil {
			continue
		}
		if dn, ok := byMac[m]; ok && dn.RouterID == d.RouterID {
			d.ApID, d.ApName = dn.ID, dn.Name
		}
	}
}

// inferTopologyWithGraph enriquece devices con Port/AttachTo e infiere los
// DistributionNode del FDB sondeado. `polled` lleva fdb (MAC→puerto, ya
// filtrado a lanN/wan por parseBridgeFdb) y brMac por router.
// Se saltan los puertos que no anclan clientes según fg. Una unidad no gateway
// solo infiere un switch si es AgentOnly o si fg autoriza el puerto
// (canInferSwitch). Con un grafo que solo conoce el gateway no se salta nada, y
// solo él (y las unidades AgentOnly) infieren switches.
func inferTopologyWithGraph(polled map[string]*routerPolled, devices []Device, fg *fleetGraph) ([]Device, []DistributionNode) {
	byMAC := make(map[macaddr.MAC]int, len(devices))
	for i, d := range devices {
		byMAC[d.MAC] = i
		// #1151: las MACs enlazadas fusionadas en un canónico siguen
		// apareciendo en el FDB; resolverlas aquí evita contarlas como
		// clientes desconocidos del puerto de tránsito.
		for _, alias := range d.AliasMacs {
			if _, exists := byMAC[alias]; !exists {
				byMAC[alias] = i
			}
		}
	}
	routerMACs := map[macaddr.MAC]bool{}
	for _, p := range polled {
		if p.brMac.IsValid() {
			routerMACs[p.brMac] = true
		}
		// #1765: las demás interfaces propias de cada unidad (p. ej. eth0 del
		// AP) tampoco son clientes, aunque un vecino las aprenda en su FDB.
		for _, mac := range p.selfMacs {
			if mac.IsValid() {
				routerMACs[mac] = true
			}
		}
	}
	for mac := range fg.ownerOf {
		routerMACs[mac] = true
	}

	var dists []DistributionNode
	// routers en orden determinista (el mapa polled no lo es)
	routerIDs := slices.Sorted(maps.Keys(polled))

	gatewayID := fg.gatewayID
	// Identidades de routers para el matching LLDP tolerante (issue #252):
	// un vecino cuya mgmt-IP/nombre coincide con un router conocido identifica
	// el switch/AP aunque su chassis-ID no esté entre las MACs aprendidas.
	routers := routerIdentities(polled)

	// Fase LLDP-first (issue #300): enlaces de infraestructura por LLDP antes
	// del análisis FDB. Los puertos resueltos aquí se saltan en el bucle FDB.
	lldpDists, lldpHandled := inferLldpLinks(polled, devices, byMAC, routerMACs, routers)
	dists = append(dists, lldpDists...)

	for _, routerID := range routerIDs {
		p := polled[routerID]
		byPort := fdbByPort(p.fdb)
		ports := slices.Sorted(maps.Keys(byPort))

		for _, port := range ports {
			if fg.anchorsNoClients(routerID, port) {
				continue
			}
			if lldpHandled[routerID][port] {
				continue
			}
			kept := keptMacsForPort(byPort[port], routerID, byMAC, devices, routerMACs, fg.isDownPort(routerID, port))
			if len(kept) == 0 {
				continue
			}
			setPort := func() {
				for _, mac := range kept {
					if idx, ok := byMAC[mac]; ok && devices[idx].RouterID == routerID {
						devices[idx].Port = port
						devices[idx].PortLabel = portLabel(p, port)
					}
				}
			}
			if len(kept) == 1 {
				// cableado directo: puerto conocido, sin nodo de distribución
				setPort()
				continue
			}

			// puerto multi-MAC
			id := fmt.Sprintf("dist-%s-%s", routerID, port)
			var vmMACs, hostMACs []macaddr.MAC
			for _, mac := range kept {
				if isHypervisorMAC(mac) {
					vmMACs = append(vmMACs, mac)
				} else {
					hostMACs = append(hostMACs, mac)
				}
			}
			if len(vmMACs) > 0 && len(hostMACs) == 1 {
				if hidx, ok := byMAC[hostMACs[0]]; ok && devices[hidx].RouterID == routerID && isUniversalMAC(hostMACs[0]) {
					// Hipervisor con host identificado: evidencia clara, válida
					// también tras un AP (servidor con VMs colgando de ese AP).
					setPort()
					dists = append(dists, DistributionNode{
						ID: id, Kind: "hypervisor", RouterID: routerID, Port: port,
						PortLabel: portLabel(p, port),
						MacCount:  len(kept), HostDeviceID: devices[hidx].ID, Name: devices[hidx].Name,
					})
					// SPEC-65 D65-2: sellado de infra — host = hypervisor,
					// las MACs con OUI de hipervisor anidadas bajo él = ct.
					devices[hidx].Infra = "hypervisor"
					for _, mac := range vmMACs {
						if idx, ok := byMAC[mac]; ok && devices[idx].RouterID == routerID {
							devices[idx].AttachTo = devices[hidx].ID
							devices[idx].Infra = "ct"
						}
					}
					continue
				}
			}
			// LLDP: los switches gestionados se resolvieron ya en la fase
			// LLDP-first (inferLldpLinks); este puerto solo llega aquí sin
			// evidencia LLDP, así que sigue el flujo FDB desde el hipervisor
			// ya descartado arriba.
			if fg.blind[routerPort{routerID, port}] {
				// Una unidad tras este puerto no informa de su FDB: los clientes
				// pueden estar enchufados en ella, sin ningún switch de por medio.
				setPort()
				continue
			}
			if cfg := p.cfg; routerID != gatewayID && !cfg.AgentOnly && !fg.canInferSwitch(routerID, port) {
				// Unidad no gateway con puerto multi-MAC sin evidencia de
				// hipervisor ni certeza del grafo de que no sea su uplink:
				// aprende toda la LAN del otro lado, así que no se infiere
				// nodo propio. Un switch de flota (#2348) conserva el puerto
				// de sus clientes propios (una rama real con switch tonto la
				// resuelve después la fase de hojas #1325); un AP ni siquiera
				// anota puerto para que los clientes queden "sin evidencia" y
				// el frontend los ancle al gateway. Las unidades AgentOnly se
				// saltan esta guarda y siguen infiriendo el switch local.
				if cfgIsSwitch(cfg) {
					setPort()
				}
				continue
			}
			// OUI heterogéneo (o hipervisor ambiguo sin host claro): algo
			// multiplexa ese puerto → nodo inferido colgando de este router.
			setPort()
			dn := DistributionNode{
				ID: id, Kind: "inferred", RouterID: routerID, Port: port, PortLabel: portLabel(p, port), MacCount: len(kept),
			}
			if routerID == gatewayID {
				for _, rpID := range routerIDs {
					rp := polled[rpID]
					if !rp.cfg.AgentOnly {
						continue
					}
					swMacs := map[macaddr.MAC]bool{}
					for mac := range rp.fdb {
						swMacs[canonicalDeviceMAC(mac, byMAC, devices)] = true
					}
					allKnown := true
					for _, mac := range kept {
						if !swMacs[mac] {
							allKnown = false
							break
						}
					}
					if allKnown && len(kept) > 0 {
						dn.Name = rp.cfg.Name
						dn.Ip = rp.cfg.Host
						break
					}
				}
			}
			dists = append(dists, dn)
			for _, mac := range kept {
				if idx, ok := byMAC[mac]; ok && devices[idx].RouterID == routerID {
					devices[idx].AttachTo = id
				}
			}
		}
	}

	// #1325: switches hoja inferidos tras switches gestionados. Un switch
	// gestionado (distnode kind="managed") aprende en SU FDB los clientes
	// cableados de un switch hoja no gestionado: cada puerto que NO sea su
	// uplink (puerto raíz por FDB del gateway o por el grafo de flota) y que
	// aprenda >= 2 clientes cableados -> nodo inferido hoja anclado al switch
	// (Parent) para que cuelgue de él en el mapa, no del router. Los APs
	// (no-switch) siguen excluidos: su puerto multi-MAC es su propio uplink.
	// La fase FDB no los veía porque keptMacsForPort filtra por RouterID y
	// los clientes de un switch se atribuyen al DHCP server (el gateway).
	if gatewayID != "" {
		var gwMac macaddr.MAC
		if gw := polled[gatewayID]; gw != nil {
			gwMac = gw.brMac
		}
		// #1791: se recorre la unidad gestionada aunque NINGUN distnode la case
		// por MAC. Antes hacian falta dos cosas a la vez: un distnode "managed"
		// con Mac, y que esa Mac fuera exactamente el bridge address del switch
		// (y solo si cfg.Type == "managed-switch"). Un switch SNMP suele
		// anunciar por LLDP una chassis-MAC distinta de su bridge address, y un
		// switch declarado external+SNMP ni siquiera entraba por el tipo, asi
		// que el switch hoja nunca se inferia y sus clientes se quedaban en el
		// fan-out del switch gestionado. Sin ancla por MAC el nodo hoja cuelga
		// de la propia unidad de flota (Parent vacio).
		type swCandidate struct{ id, parent string }
		var candidates []swCandidate
		for _, id := range routerIDs {
			p := polled[id]
			if p == nil || !p.brMac.IsValid() || len(p.fdb) == 0 {
				continue
			}
			// Solo switches gestionados de verdad: un AP con agente (AgentOnly)
			// sigue fuera, porque su puerto multi-MAC es su propio uplink.
			if p.cfg.Type != "managed-switch" && !(p.cfg.Type == "external" && p.cfg.SnmpEnabled) {
				continue
			}
			parent := ""
			for _, dn := range dists {
				if dn.Kind == "managed" && dn.Mac == p.brMac {
					parent = dn.ID
					break
				}
			}
			candidates = append(candidates, swCandidate{id: id, parent: parent})
		}
		for _, cand := range candidates {
			switchID := cand.id
			p := polled[switchID]
			rootPort := p.fdb[gwMac]
			byPort := fdbByPort(p.fdb)
			ports := slices.Sorted(maps.Keys(byPort))
			for _, port := range ports {
				if port == rootPort || fg.anchorsNoClients(switchID, port) {
					continue // uplink del switch o enlace entre unidades
				}
				if fg.blind[routerPort{switchID, port}] {
					continue // los clientes pueden estar en la unidad sin FDB
				}
				if lldpHandled[switchID][port] {
					continue
				}
				occupied := false
				for _, d2 := range dists {
					// #2084: cualquier nodo del mismo puerto lo ocupa, tambien
					// el de hipervisor. Antes solo se miraban managed/inferred,
					// asi que un puerto con hipervisor recibia ademas un nodo
					// inferred con el MISMO id y el grafo emitia dos entradas.
					if d2.RouterID == switchID && d2.Port == port {
						occupied = true
						break
					}
				}
				if occupied {
					continue // el puerto ya tiene distnode managed/inferred
				}
				if portHasForeignUnit(byPort[port], byMAC, devices, switchID, gatewayID) {
					// Enlace hacia otra unidad de flota: su FDB es la del otro
					// lado. No es rama local (#2348).
					continue
				}
				kept := leafSwitchClients(byPort[port], byMAC, devices, routerMACs, switchID, gatewayID, fg.isDownPort(switchID, port))
				if len(kept) < 2 {
					continue
				}
				id := fmt.Sprintf("dist-%s-%s", switchID, port)
				dists = append(dists, DistributionNode{
					ID: id, Kind: "inferred", RouterID: switchID, Port: port,
					PortLabel: portLabel(p, port), MacCount: len(kept), Parent: cand.parent,
				})
				// #1791: los clientes del puerto cuelgan del nodo hoja, no del
				// gateway que les dio la IP. Sin AttachTo, hubOf los anclaba al
				// router y el nodo inferido quedaba vacío.
				for _, mac := range kept {
					if idx, ok := byMAC[mac]; ok {
						devices[idx].AttachTo = id
						// El puerto fisico del switch se conserva: claim no
						// re-ancla los clientes de una hoja (#1417), asi que
						// sin esto el chip perdia el dato.
						devices[idx].Port = port
						devices[idx].PortLabel = portLabel(p, port)
					}
				}
			}
		}
	}

	// Post-paso LLDP: un vecino cuya chassis-MAC es un Device conocido lo
	// identifica (Device.Lldp), en el puerto que sea y aunque no multiplexe.
	for _, routerID := range routerIDs {
		for i := range polled[routerID].lldp {
			nb := &polled[routerID].lldp[i]
			if !nb.ChassisMac.IsValid() {
				continue
			}
			if idx, ok := byMAC[nb.ChassisMac]; ok {
				devices[idx].Lldp = nb.info()
			}
		}
	}
	dists = dedupeDistributionNodes(dists)
	fillNodeSpeeds(polled, dists)
	return devices, dists
}

// dedupeDistributionNodes: un mismo puerto puede calificar por varias vias y
// acabar con el mismo id mas de una vez (#2084). Se queda una sola entrada,
// con precedencia determinista hypervisor > managed > inferred: manda la
// evidencia mas fuerte y el orden de aparicion se conserva para el resto.
func dedupeDistributionNodes(dists []DistributionNode) []DistributionNode {
	rank := map[string]int{"hypervisor": 3, "managed": 2, "inferred": 1}
	pos := make(map[string]int, len(dists))
	out := make([]DistributionNode, 0, len(dists))
	for _, d := range dists {
		if i, ok := pos[d.ID]; ok {
			if rank[d.Kind] > rank[out[i].Kind] {
				out[i] = d
			}
			continue
		}
		pos[d.ID] = len(out)
		out = append(out, d)
	}
	return out
}

// portLabel devuelve la etiqueta LuCI del puerto (issue #258) si el router
// la define ("" si no existe): la app la usa como nombre preferente.
func portLabel(p *routerPolled, port string) string {
	if p == nil || p.luci == nil {
		return ""
	}
	return p.luci.PortLabels[port]
}

// routerIdentity: datos de un router de la config para casar un vecino LLDP
// aunque su chassis-ID no coincida con la bridge MAC. En OpenWrt/GLuON lldpd
// suele anunciar como chassis la MAC de la primera interfaz (p.ej. eth0/WAN),
// que NO es la br-lan que aprende el FDB del vecino: el matching exclusivo por
// chassis-MAC dejaba links sin descubrir con lldpd instalado en todo (issue #252).
type routerIdentity struct {
	ID, Name, Host string
	BrMac          macaddr.MAC
	// Type: tipo del router en la config ("glinet"|"openwrt"|"managed-switch"|…).
	// Distingue un switch gestionado (managed-switch) de un router regular:
	// un vecino LLDP que identifica a un router regular es un enlace
	// router↔router (uplink), no un switch que multiplexa (issue #300).
	Type string
}

// routerIdentities: identidades de todos los routers sondeados, en orden
// determinista (el mapa polled no lo es).
func routerIdentities(polled map[string]*routerPolled) []routerIdentity {
	ids := slices.Sorted(maps.Keys(polled))
	out := make([]routerIdentity, 0, len(ids))
	for _, id := range ids {
		p := polled[id]
		out = append(out, routerIdentity{ID: id, Name: p.cfg.Name, Host: p.cfg.Host, BrMac: p.brMac, Type: p.cfg.Type})
	}
	return out
}

// neighborIsRouter: el vecino LLDP identifica a un router conocido de la
// config. Coincide por cualquiera de (prioridad): chassis-MAC = bridge MAC
// (matching original, SPEC C2), mgmt-IP = Host, o nombre del chasis ≈ nombre
// del router (case-insensitive). Los dos últimos son el fix tolerante al
// chassis-ID distinto de la br-lan (issue #252). selfID se excluye (un router
// no es su propio vecino). nil si no hay coincidencia.
//
// #1041: el match por nombre compara el PRIMER label DNS (case-insensitive):
// un switch enrolado como "sw1.lan" debe casar con el chassis "sw1" que
// anuncia lldpd, si no el uplink cae al gateway y el vecino duplica como
// cliente. Antes exigía igualdad exacta del nombre completo.
func neighborIsRouter(nb *LldpNeighbor, routers []routerIdentity, selfID string) *routerIdentity {
	if nb == nil {
		return nil
	}
	for i := range routers {
		r := &routers[i]
		if r.ID == selfID {
			continue
		}
		if nb.ChassisMac.IsValid() && r.BrMac == nb.ChassisMac {
			return r
		}
	}
	for i := range routers {
		r := &routers[i]
		if r.ID == selfID {
			continue
		}
		if nb.Mgmt != "" && r.Host != "" && nb.Mgmt == r.Host {
			return r
		}
	}
	if chassis := firstDnsLabel(nb.Chassis); chassis != "" {
		for i := range routers {
			r := &routers[i]
			if r.ID == selfID {
				continue
			}
			// Los Host son IPs en la práctica: comparar primer label de una
			// IP sería "192"=="192" (falso positivo trivial). Solo nombres.
			if r.Name != "" && chassis == firstDnsLabel(r.Name) {
				return r
			}
		}
	}
	return nil
}

// firstDnsLabel normaliza a minúsculas y devuelve el primer label DNS
// ("sw1.lan." → "sw1"). "" si no hay nada usable (#1041).
func firstDnsLabel(s string) string {
	s = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
	if i := strings.Index(s, "."); i >= 0 {
		return s[:i]
	}
	return s
}

// fillNodeSpeeds pone la velocidad del PRIMER salto: lo que cuelga de una
// boca del router va a la velocidad que el propio router negoció en ella, y
// eso ya lo mide el agente. El sello de UniFi cubre lo que hay más allá
// (bocas del switch); entre los dos, la tabla de enlaces deja de escribir
// "1 Gbps" por defecto en filas que nadie ha medido.
//
// Solo sobre nodos que cuelgan directamente de un router (sin Parent) y a
// los que nadie ha dado ya una velocidad.
func fillNodeSpeeds(polled map[string]*routerPolled, dists []DistributionNode) {
	for i := range dists {
		if dists[i].SpeedMbps > 0 || dists[i].Parent != "" || dists[i].Port == "" {
			continue
		}
		p := polled[dists[i].RouterID]
		if p == nil {
			continue
		}
		for _, ep := range p.ports {
			if !ep.Up || !portMatchesName(ep, dists[i].Port) {
				continue
			}
			if mbps := parseSpeedMbps(ep.Speed); mbps > 0 {
				dists[i].SpeedMbps = mbps
			}
			break
		}
	}
}

// #1380: los enlaces con evidencia LLDP llevan la boca física del switch
// ("3", del PortDesc LLDP) mientras la tabla de puertos del switch la
// nombra "lan3". Se normaliza el prefijo "lan" (solo si va seguido de un
// dígito) para casar ambos lados sin falsos positivos (lan10 != "1").
func stripLANPrefix(s string) string {
	if len(s) > 3 && s[:3] == "lan" && s[3] >= '0' && s[3] <= '9' {
		return s[3:]
	}
	return s
}

// portMatchesName casa una boca sondeada (EthPort) con el nombre de puerto
// que trae un enlace o un distnode. Comparar solo ep.ID se queda corto en
// dos casos reales: los puertos SNMP viven con ID "snmp-<ifIndex>" y el
// nombre humano ("xg2", "1/g9") en Iface, y el agente puede rotular el ID
// con el rol ("wan") dejando la interfaz física ("eth0") en Iface, que es
// justo la que reportan LLDP/FDB/override como childPort. Se prueban ID e
// Iface con la misma normalización lan* y sin distinguir mayúsculas
// (EqualFold cubre también la igualdad exacta); Label queda fuera porque es
// campo de display ("LAN 1") y nunca sobrevive a la normalización. Sin dato
// en el enlace, false para no afirmar velocidad.
func portMatchesName(ep EthPort, name string) bool {
	if name == "" {
		return false
	}
	n := stripLANPrefix(name)
	for _, cand := range []string{ep.ID, ep.Iface} {
		if cand == "" {
			continue
		}
		if strings.EqualFold(stripLANPrefix(cand), n) {
			return true
		}
	}
	return false
}

// fillUplinkSpeeds (#1321): velocidad del uplink de una unidad cuando el
// padre la reporta en esa boca (EthPort up + parseSpeedMbps, el mismo
// criterio conservador de fillNodeSpeeds). El From del enlace puede ser el
// router o un distnode suyo (salto #1060); en ambos casos la boca vive en
// el router que la sondea. Sin dato, SpeedMbps queda a 0 y el front pinta
// "—" en vez de afirmar una velocidad que nadie midió.
func fillUplinkSpeeds(polled map[string]*routerPolled, dists []DistributionNode, links []TopoLink) {
	if len(links) == 0 {
		return
	}
	routerOfDist := map[string]string{}
	portOfDist := map[string]string{}
	for _, d := range dists {
		routerOfDist[d.ID] = d.RouterID
		portOfDist[d.ID] = d.Port
	}
	for i := range links {
		l := &links[i]
		if l.Kind != "uplink" || l.SpeedMbps > 0 || l.Port == "" {
			continue
		}
		routerID := l.From
		if r, ok := routerOfDist[l.From]; ok {
			routerID = r
			if p := portOfDist[l.From]; p != "" && p != l.Port {
				// El distnode ancla otra boca: su velocidad no describe
				// este enlace.
				continue
			}
		}
		p := polled[routerID]
		if p == nil {
			continue
		}
		for _, ep := range p.ports {
			if ep.Up && portMatchesName(ep, l.Port) {
				if mbps := parseSpeedMbps(ep.Speed); mbps > 0 {
					l.SpeedMbps = mbps
				}
				break
			}
		}
	}
}

// fillWiredSpeeds (#1384): velocidad de un enlace cableado cuando el padre
// es un router de la flota sondeado directamente (gateway o switch
// gestionado vía beacon, p. ej. el KP-9000) y midió esa boca (EthPort up +
// parseSpeedMbps, el mismo criterio conservador de fillUplinkSpeeds). Es lo
// que permite a la tabla de enlaces dar la velocidad del cable de un
// hipervisor (citadel-01 en lan5 a 2,5 Gbps) aunque el device no traiga
// speedMbps de ningún controlador.
//
// Solo enlaces que cuelgan DIRECTO del router: detrás de un distnode
// (switch inferido/gestionado) o de otro device (los CTs de un hipervisor)
// nadie midió la boca del dispositivo y SpeedMbps queda a 0 ("—" honesta).
func fillWiredSpeeds(polled map[string]*routerPolled, dists []DistributionNode, links []TopoLink) {
	if len(links) == 0 {
		return
	}
	isDist := map[string]bool{}
	for _, d := range dists {
		isDist[d.ID] = true
	}
	for i := range links {
		l := &links[i]
		if l.Kind != "wired" || l.SpeedMbps > 0 || l.Port == "" {
			continue
		}
		if isDist[l.From] {
			continue
		}
		p := polled[l.From]
		if p == nil {
			continue
		}
		for _, ep := range p.ports {
			if ep.Up && portMatchesName(ep, l.Port) {
				if mbps := parseSpeedMbps(ep.Speed); mbps > 0 {
					l.SpeedMbps = mbps
				}
				break
			}
		}
	}
}

// fillUplinkSpeedsFromChild (#1429/#1471): los enlaces entre unidades
// resueltos por FDB (los switches SNMP no aportan LLDP útil) ya identifican la
// boca en AMBOS extremos (la evidencia FDB guarda también el childPort: la
// boca del hijo hacia el padre, aprendida del propio FDB del hijo); desde
// #1471 la evidencia LLDP trae ese mismo dato (el puerto local con el que la
// unidad ve a su padre). Cuando el lado del padre no dio velocidad, se mira la
// tabla de puertos del HIJO: un OpenWrt sabe la velocidad negociada de su
// propia boca de uplink. El padre manda cuando ambos extremos reportan: son el
// mismo cable y el dato del lado que sondea el enlace es el directo.
func fillUplinkSpeedsFromChild(polled map[string]*routerPolled, evidence map[string]topoParent, links []TopoLink) {
	if len(links) == 0 {
		return
	}
	for i := range links {
		l := &links[i]
		if l.Kind != "uplink" || l.SpeedMbps > 0 {
			continue
		}
		ev, ok := evidence[l.To]
		if !ok || ev.childPort == "" {
			continue
		}
		p := polled[l.To]
		if p == nil {
			continue
		}
		for _, ep := range p.ports {
			if ep.Up && portMatchesName(ep, ev.childPort) {
				if mbps := parseSpeedMbps(ep.Speed); mbps > 0 {
					l.SpeedMbps = mbps
				}
				break
			}
		}
	}
}
