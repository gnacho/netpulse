// fleetgraph.go — árbol dirigido de la flota para atribuir los clientes
// cableados por FDB.
//
// Problema: cada unidad aprende en su FDB a todos los equipos que hay al otro
// lado de cualquiera de sus bocas, también por su uplink. Sin saber hacia
// dónde lleva cada boca, un cliente tras un switch no gestionado entre dos
// unidades se atribuía a la que lo veía en tránsito, o caía al gateway.
//
// Solución, una vez por tick:
//  1. mergeUplinks fusiona los uplinks de override, LLDP y FDB sin ciclos, y
//     directedUplinks se queda con los que forman un árbol fiable.
//  2. Cada boca se clasifica (portRole): subida, bajada, enlace sin dirección u
//     hoja. portRoleMemo recuerda los roles, porque las entradas FDB de las
//     propias unidades caducan.
//  3. resolveWiredFdb ancla cada cliente en la mejor boca (hoja antes que
//     bajada, y la unidad más profunda), e inferTopologyWithGraph no infiere
//     switches en los enlaces entre unidades.
package adapters

import (
	"iter"
	"slices"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
)

// fleetGraph: árbol dirigido de la flota y clasificación de puertos (portRole)
// de un tick de sondeo. Los llamadores siempre pasan un grafo no nil. Un
// &fleetGraph{} vacío no clasifica ningún puerto, así que toda consulta de
// puerto sobre él devuelve false.
type fleetGraph struct {
	gatewayID    string
	ownerOf      map[macaddr.MAC]string        // MAC -> routerID de toda MAC de identidad de la flota
	dbRouterMACs []macaddr.MAC                 // MACs de routers.mac en BD
	fdbEv        map[string]topoParent         // childID -> enlace al padre según FDB (nombres del bridge)
	uplinks      map[string]topoParent         // childID -> uplink elegido (override > lldp > fdb), el que dibuja el mapa
	uplinkSrc    map[string]uplinkSource       // childID -> fuente ganadora de uplinks[childID]
	parent       map[string]topoParent         // childID -> uplink de dirección fiable (directedUplinks)
	depth        map[string]int                // routerID -> saltos desde el gateway (gateway = 0)
	roles        portRoles                     // routerID -> puerto -> rol
	blind        map[routerPort]bool           // bocas que llevan a una unidad sin FDB este tick (blindPorts)
	wired        map[macaddr.MAC]fdbAttachment // MAC de cliente -> anclaje cableado ganador del tick (resolveWiredFdb)
}

// portRole: hacia dónde lleva un puerto del router dentro de la flota. Los
// valores van de menor a mayor precedencia cuando la evidencia discrepa.
type portRole uint8

const (
	roleLeaf       portRole = iota // dispositivos finales, quizá tras un switch (valor cero)
	roleUndirected                 // lleva a otra unidad, pero no se sabe si sube o baja
	roleDown                       // interior de bajada: lleva a una unidad descendiente
	roleRoot                       // subida: lleva hacia el gateway
)

// portRoles: routerID -> puerto -> rol. Cada puerto tiene un solo rol, así que
// no puede ser de subida y de bajada a la vez. Los puertos ausentes son hojas.
type portRoles map[string]map[string]portRole

func (pr portRoles) role(routerID, port string) portRole {
	return pr[routerID][port]
}

// hasRoot indica si se conoce el puerto de uplink de routerID.
func (pr portRoles) hasRoot(routerID string) bool {
	return hasRootRole(pr[routerID])
}

func hasRootRole(ports map[string]portRole) bool {
	for _, r := range ports {
		if r == roleRoot {
			return true
		}
	}
	return false
}

// portRoleTTL acota cuánto sobrevive un rol recordado a su última evidencia
// fresca. El propio tráfico de una unidad cableada lo renueva en casi cada
// sondeo, así que diez minutos cubren muchos sondeos perdidos y el doble del
// tiempo de caducidad del FDB. Caduca cuando la unidad desaparece o se
// recablea: el puerto de bajada obsoleto deja entonces de tratar a un cliente
// enchufado en él como tránsito de uplink. Es más corto que fdbStickyTTL
// porque, hasta que caduca, el paso 5 de buildDevicesWithGraph mantiene a ese
// cliente en la unidad que colgaba de ese puerto.
const portRoleTTL = 10 * time.Minute

type rememberedRole struct {
	role   portRole
	seenMs int64 // último tick con evidencia fresca de este rol (epoch ms)
}

// portRoleMemo (#694) conserva los roles de puerto entre ticks (routerID ->
// puerto -> rol recordado), mientras las entradas FDB de las propias unidades
// caducan entre uno y otro.
type portRoleMemo map[string]map[string]rememberedRole

// update aplica los roles frescos de un router. Un puerto raíz fresco
// sustituye a los recordados, así un uplink recableado se mueve. Fuera de eso,
// la evidencia fresca nunca degrada un rol recordado de mayor precedencia.
func (m portRoleMemo) update(routerID string, fresh map[string]portRole, nowMs int64) {
	if len(fresh) == 0 {
		return
	}
	ports := m[routerID]
	if ports == nil {
		ports = map[string]rememberedRole{}
		m[routerID] = ports
	}
	if hasRootRole(fresh) {
		for port, r := range ports {
			if r.role == roleRoot && fresh[port] != roleRoot {
				delete(ports, port)
			}
		}
	}
	for port, role := range fresh {
		if role >= ports[port].role {
			ports[port] = rememberedRole{role, nowMs}
		}
	}
}

// expire olvida los roles sin evidencia fresca durante portRoleTTL, incluidos
// los de routers que ya no están en la flota.
func (m portRoleMemo) expire(nowMs int64) {
	ttlMs := portRoleTTL.Milliseconds()
	for routerID, ports := range m {
		for port, r := range ports {
			if nowMs-r.seenMs > ttlMs {
				delete(ports, port)
			}
		}
		if len(ports) == 0 {
			delete(m, routerID)
		}
	}
}

// roles devuelve una copia de los roles recordados para el grafo de un tick.
func (m portRoleMemo) roles() portRoles {
	out := make(portRoles, len(m))
	for routerID, ports := range m {
		if len(ports) == 0 {
			continue
		}
		cp := make(map[string]portRole, len(ports))
		for port, r := range ports {
			cp[port] = r.role
		}
		out[routerID] = cp
	}
	return out
}

// anchorsNoClients indica si lo que se aprende en el puerto no dice de qué unidad
// cuelga: la subida, o un enlace que no se sabe si sube.
func (fg *fleetGraph) anchorsNoClients(routerID, port string) bool {
	role := fg.roles.role(routerID, port)
	return role == roleRoot || role == roleUndirected
}

func (fg *fleetGraph) isDownPort(routerID, port string) bool {
	return fg.roles.role(routerID, port) == roleDown
}

// canMoveDown indica si un cliente cableado atribuido a from, sondeada en
// fromPolled, puede estar en realidad en to, la unidad donde la memo lo vio por
// última vez:
//   - Si from no lo tiene en su FDB, sí: solo lo conoce por ARP, que no dice
//     dónde está enchufado.
//   - Si to cuelga de from, from debe verlo en la boca que baja hacia la rama de
//     to (bridgePortTo) o, si no se conoce, en cualquier boca de bajada.
//   - Si no cuelga (es de otra rama, falló el sondeo, o el árbol no sitúa a las
//     dos), from debe verlo por una boca que no ancla clientes, o ver también a
//     to por la misma boca.
func (fg *fleetGraph) canMoveDown(from, to string, fromPolled *routerPolled, mac macaddr.MAC) bool {
	port, inFdb := fromPolled.fdb[mac]
	if !inFdb {
		return true
	}
	child, below := ancestorHop(fg.parent, fg.gatewayID, from, to)
	if !below {
		return fg.anchorsNoClients(from, port) || fg.seesUnitOn(fromPolled, to, port)
	}
	if !fg.isDownPort(from, port) {
		return false
	}
	branch := fg.bridgePortTo(child)
	return branch == "" || branch == port
}

// bridgePortTo devuelve la boca, con el nombre que usa el bridge, por la que el
// padre de child baja hacia él. La del uplink fusionado puede venir del PortDesc
// del LLDP, con otros nombres (#1380). Vacía si el FDB no la sitúa.
func (fg *fleetGraph) bridgePortTo(child string) string {
	if ev := fg.fdbEv[child]; ev.parent == fg.parent[child].parent {
		return ev.port
	}
	return ""
}

// placed indica si el árbol sitúa a la unidad: su cadena de uplinks llega al
// gateway.
func (fg *fleetGraph) placed(id string) bool {
	return reachesGateway(fg.gatewayID, fg.parent, id)
}

// seesUnitOn indica si p aprende a la unidad id en port.
func (fg *fleetGraph) seesUnitOn(p *routerPolled, id, port string) bool {
	for mac, seenOn := range p.fdb {
		if seenOn == port && fg.ownerOf[mac] == id {
			return true
		}
	}
	return false
}

// canInferSwitch indica si se sabe que un puerto que ancla clientes, de una
// unidad no gateway, no es su uplink: está clasificado como de bajada, o se
// conoce el puerto raíz de la unidad (y ya se ha saltado).
func (fg *fleetGraph) canInferSwitch(routerID, port string) bool {
	return fg.isDownPort(routerID, port) || fg.roles.hasRoot(routerID)
}

// isCabledBehind indica si mac está cableada a una unidad que cuelga por WDS del
// AP routerID (#2531). El AP aprende la MAC en el puerto del radio, como si fuera
// WiFi, y la otra unidad en una boca hoja. Si esa unidad aprende además la MAC
// bridge del AP, por su FDB o por su radio, cuelga de él y el cable está en ella.
// Sin esa relación manda el AP (#1513).
func (fg *fleetGraph) isCabledBehind(mac macaddr.MAC, routerID string, polled map[string]*routerPolled) bool {
	att, ok := fg.wired[mac]
	if !ok || !att.leaf || att.routerID == fg.gatewayID || att.routerID == routerID {
		return false
	}
	apMAC := polled[routerID].brMac
	if !apMAC.IsValid() {
		return false
	}
	unit := polled[att.routerID]
	_, inFdb := unit.fdb[apMAC]
	_, inRadio := unit.wirelessSide[apMAC]
	return inFdb || inRadio
}

// blindPorts: bocas que llevan a una unidad sin FDB este tick, porque no informa
// de él o porque falló el sondeo. Lo que se aprende en ellas puede estar enchufado
// en esa unidad. Son las que aprenden una MAC suya y las que tiene por encima en
// el árbol.
func (fg *fleetGraph) blindPorts(polled map[string]*routerPolled) map[routerPort]bool {
	reports := func(id string) bool {
		p := polled[id]
		return p != nil && p.fdb != nil
	}
	blind := map[routerPort]bool{}
	for id, p := range polled {
		if p == nil {
			continue
		}
		for mac, port := range p.fdb {
			if owner := fg.ownerOf[mac]; owner != "" && !reports(owner) {
				blind[routerPort{id, port}] = true
			}
		}
	}
	for id := range fg.parent {
		if reports(id) {
			continue
		}
		for child, up := range uplinkChain(fg.parent, id) {
			port := fg.bridgePortTo(child)
			if port == "" {
				port = up.port
			}
			blind[routerPort{up.parent, port}] = true
		}
	}
	return blind
}

// attachmentAt: el anclaje que ofrece la boca port de routerID a un cliente
// cableado, o false si esa boca no ancla clientes: un enlace que no baja
// (anchorsNoClients), la wan del gateway (en las demás unidades es una boca más
// del bridge) o un backhaul bat* (#2154: las MACs que aprende vienen de nodos
// remotos de la malla BATMAN).
func (fg *fleetGraph) attachmentAt(routerID, port string) (fdbAttachment, bool) {
	isWan := port == "wan" && routerID == fg.gatewayID
	if port == "" || isWan || fg.anchorsNoClients(routerID, port) || isBatadvBackhaulPort(port) {
		return fdbAttachment{}, false
	}
	blind := fg.blind[routerPort{routerID, port}]
	return fdbAttachment{
		routerID: routerID,
		port:     port,
		leaf:     !blind && !fg.isDownPort(routerID, port),
		blind:    blind,
		depth:    fg.depth[routerID],
	}, true
}

func isAncestor(parent map[string]topoParent, gatewayID, cand, rid string) bool {
	_, ok := ancestorHop(parent, gatewayID, cand, rid)
	return ok
}

// ancestorHop indica si cand es ancestro de rid y devuelve el hijo directo de
// cand en la rama que baja hacia rid. El gateway cuenta como ancestro de toda
// unidad aunque la cadena de padres no llegue a él (con hijo vacío): así
// aprender la MAC del gateway marca puerto raíz en cualquier unidad, y
// aprender cualquier MAC de la flota marca puerto de bajada en el gateway.
func ancestorHop(parent map[string]topoParent, gatewayID, cand, rid string) (child string, ok bool) {
	if cand == "" || rid == "" || cand == rid {
		return "", false
	}
	for child, p := range uplinkChain(parent, rid) {
		if p.parent == cand {
			return child, true
		}
	}
	return "", cand == gatewayID
}

// uplinkSource identifica qué capa de evidencia ganó el uplink en mergeUplinks,
// ordenada de menor a mayor precedencia.
type uplinkSource int

const (
	uplinkSrcFdb uplinkSource = iota
	uplinkSrcLldp
	uplinkSrcOverride
)

// mergeUplinks elige el uplink de cada unidad por precedencia: override >
// lldp > fdb (la misma de buildTopoSemantics) y devuelve también la fuente
// ganadora de cada unidad. Descarta el gateway, los padres vacíos y los
// autoenlaces. Las bocas que un override deja vacías (port, childPort) salen del
// LLDP y, si él no las da, de la FDB, pero solo de la fuente que apunte al mismo
// padre: con otro padre esa boca es de otra unidad.
//
// El LLDP y la FDB por separado no tienen ciclos, pero los overrides (dos
// attaches cruzados) y la mezcla (un override viejo tras recablear) sí pueden
// tenerlos. En cada ciclo, las unidades cuyo uplink viene de la fuente más
// fuerte del ciclo bajan a su siguiente fuente; sin más fuentes se quedan sin
// uplink. Si empatan varias bajan todas, como en breakEvidenceCycles: nada
// dice cuál de ellas está mal.
func mergeUplinks(gwID string, fdbEv, lldpEv, overrideEv map[string]topoParent) (map[string]topoParent, map[string]uplinkSource) {
	type candidate struct {
		link topoParent
		src  uplinkSource
	}
	// Candidatos de cada unidad, del más débil al más fuerte: el último manda, y
	// bajar a la siguiente fuente es quitarlo.
	candidates := map[string][]candidate{}
	for i, evidence := range []map[string]topoParent{fdbEv, lldpEv, overrideEv} {
		src := uplinkSource(i)
		for id, link := range evidence {
			if id == gwID || link.parent == "" || link.parent == id {
				continue
			}
			weaker := candidates[id]
			if src == uplinkSrcOverride {
				for _, w := range slices.Backward(weaker) {
					link = link.inheritPorts(w.link)
				}
			}
			candidates[id] = append(weaker, candidate{link, src})
		}
	}
	// Cada pasada que encuentra un ciclo quita al menos un candidato, así que el
	// bucle termina.
	for {
		parent := map[string]topoParent{}
		source := map[string]uplinkSource{}
		for id, cands := range candidates {
			if len(cands) > 0 {
				best := cands[len(cands)-1]
				parent[id], source[id] = best.link, best.src
			}
		}
		demoted := false
		for id := range parent {
			if isStrongestInCycle(parent, source, id) {
				candidates[id] = candidates[id][:len(candidates[id])-1]
				demoted = true
			}
		}
		if !demoted {
			return parent, source
		}
	}
}

// isStrongestInCycle indica si id está en un ciclo de uplinks y ninguna otra
// unidad del ciclo tiene una fuente más fuerte.
func isStrongestInCycle(parent map[string]topoParent, source map[string]uplinkSource, id string) bool {
	cycle := uplinkCycle(parent, id)
	return cycle != nil && !slices.ContainsFunc(cycle, func(other string) bool {
		return source[other] > source[id]
	})
}

// uplinkChain recorre la cadena de uplinks desde rid hacia el gateway y da
// cada salto como (hijo, enlace a su padre). Para cuando una unidad no tiene
// padre; el tope de len(parent)+1 saltos corta un ciclo.
func uplinkChain(parent map[string]topoParent, rid string) iter.Seq2[string, topoParent] {
	return func(yield func(string, topoParent) bool) {
		cur := rid
		for step := 0; step <= len(parent); step++ {
			p, ok := parent[cur]
			if !ok || p.parent == "" || !yield(cur, p) {
				return
			}
			cur = p.parent
		}
	}
}

// uplinkCycle devuelve las unidades del ciclo de uplinks por el que pasa rid,
// o nil si subiendo desde rid no se vuelve a rid.
func uplinkCycle(parent map[string]topoParent, rid string) []string {
	cyc := []string{rid}
	for _, p := range uplinkChain(parent, rid) {
		if p.parent == rid {
			return cyc
		}
		cyc = append(cyc, p.parent)
	}
	return nil
}

// uplinkHops cuenta los saltos de u hasta el gateway subiendo por parent.
// anchored dice si la cadena llega al gateway. Si se corta antes, la unidad
// de arriba cuenta un salto más, como si colgara del gateway. El tope de
// pasos corta un ciclo.
func uplinkHops(gwID, u string, parent map[string]topoParent) (hops int, anchored bool) {
	top := u
	for _, p := range uplinkChain(parent, u) {
		hops++
		if p.parent == gwID {
			return hops, true
		}
		top = p.parent
	}
	// Cadena cortada (no un ciclo): la unidad de arriba cuelga del gateway.
	if up := parent[top]; up.parent == "" && top != gwID {
		hops++
	}
	return hops, false
}

// reachesGateway indica si id es el gateway o su cadena de uplinks llega a él.
func reachesGateway(gwID string, parent map[string]topoParent, id string) bool {
	_, anchored := uplinkHops(gwID, id, parent)
	return anchored || id == gwID
}

// directedUplinks descarta los uplinks LLDP cuya cadena no llega al gateway.
// Dos vecinos LLDP se anuncian el uno al otro, así que sin llegar a él su
// evidencia no dice cuál está encima. Un override sí lo dice.
func directedUplinks(gwID string, uplinks map[string]topoParent, src map[string]uplinkSource) map[string]topoParent {
	directed := make(map[string]topoParent, len(uplinks))
	for id, p := range uplinks {
		if src[id] != uplinkSrcLldp || reachesGateway(gwID, uplinks, id) {
			directed[id] = p
		}
	}
	return directed
}

// uplinkDepths: saltos hasta el gateway (gateway = 0) de las unidades de ids
// cuya cadena de uplinks llega a él. Las que no llegan quedan fuera del mapa.
func uplinkDepths(gwID string, ids []string, parent map[string]topoParent) map[string]int {
	depth := map[string]int{}
	if gwID != "" {
		depth[gwID] = 0
	}
	for _, u := range ids {
		if u == gwID {
			continue
		}
		if hops, anchored := uplinkHops(gwID, u, parent); anchored {
			depth[u] = hops
		}
	}
	return depth
}

// fleetOwners reúne el mapa MAC -> routerID de toda MAC de identidad de la
// flota y la lista de MACs de routers persistidas en la BD, que reutiliza
// buildDevicesWithGraph.
func (l *Live) fleetOwners(polled map[string]*routerPolled, ids []string, routerList []Router) (map[macaddr.MAC]string, []macaddr.MAC) {
	ownerOf := map[macaddr.MAC]string{}
	setOwner := func(mac macaddr.MAC, id string, overwrite bool) {
		if mac.IsValid() && (overwrite || ownerOf[mac] == "") {
			ownerOf[mac] = id
		}
	}
	for _, r := range routerList {
		setOwner(r.MAC, r.ID, true)
	}
	l.mu.Lock()
	for id, mac := range l.routerMacs {
		setOwner(mac, id, false)
	}
	l.mu.Unlock()
	var dbRouterMACs []macaddr.MAC
	if l.db != nil {
		if rows, err := l.db.Query("SELECT id, mac FROM routers WHERE mac IS NOT NULL AND mac != ''"); err == nil {
			for rows.Next() {
				var id string
				var mac macaddr.MAC
				if rows.Scan(&id, &mac) == nil {
					setOwner(mac, id, false)
					if mac.IsValid() {
						dbRouterMACs = append(dbRouterMACs, mac)
					}
				}
			}
			rows.Close()
		}
	}
	for _, id := range ids {
		p := polled[id]
		for _, mac := range p.selfMacs {
			setOwner(mac, id, true)
		}
		setOwner(p.brMac, id, true)
	}
	return ownerOf, dbRouterMACs
}

// classifyFreshPortRoles clasifica, a partir del FDB y del árbol de uplinks de
// un tick, los puertos raíz (subida), interiores de bajada y enlaces sin
// dirección de cada unidad. Si la evidencia de un puerto discrepa, gana el rol
// de mayor precedencia.
func classifyFreshPortRoles(polled map[string]*routerPolled, ids []string, gwID string, parent map[string]topoParent, ownerOf map[macaddr.MAC]string) portRoles {
	fresh := portRoles{}
	for _, u := range ids {
		p := polled[u]
		if p == nil || p.fdb == nil {
			continue
		}
		roles := map[string]portRole{}
		mark := func(port string, role portRole) {
			if port != "" && role > roles[port] {
				roles[port] = role
			}
		}
		if u != gwID {
			mark(parent[u].childPort, roleRoot)
		}
		for _, ev := range parent {
			if ev.parent == u {
				mark(ev.port, roleDown)
			}
		}
		placed := reachesGateway(gwID, parent, u)
		for mac, port := range p.fdb {
			owner := ownerOf[mac]
			if owner == "" || owner == u {
				continue
			}
			switch {
			case u != gwID && isAncestor(parent, gwID, owner, u):
				mark(port, roleRoot)
			case isAncestor(parent, gwID, u, owner):
				// Solo la MAC de un descendiente hace que un puerto sea de
				// bajada; la de un hermano o primo es tránsito que llega por el
				// uplink de u.
				mark(port, roleDown)
			case polled[owner] != nil && !(placed && reachesGateway(gwID, parent, owner)):
				// Si el árbol no sitúa a las dos no se sabe quién está encima de
				// quién, pero la boca lleva a otra unidad: no es una hoja. Una
				// unidad sin sondear no cuenta: nadie más puede anclar a sus
				// clientes.
				mark(port, roleUndirected)
			}
		}
		fresh[u] = roles
	}
	return fresh
}

// fleetRouters da la identidad de cada unidad de la flota, también de las que no
// respondieron este tick, como la lista de routers del overview: así un attach
// manual vale igual en todas las vistas. Requiere l.mu.
func (l *Live) fleetRouters(polled map[string]*routerPolled, ids []string) []Router {
	routers := make([]Router, 0, len(l.routers))
	for _, id := range ids {
		routers = append(routers, Router{ID: id, MAC: polled[id].brMac})
	}
	for _, cfg := range l.routers {
		if polled[cfg.ID] == nil {
			routers = append(routers, Router{ID: cfg.ID, MAC: l.routerMacs[cfg.ID]})
		}
	}
	return routers
}

// buildFleetGraph construye el árbol dirigido de la flota y clasifica los
// puertos del bridge de cada unidad (portRole), combinando las observaciones
// frescas con la memo persistente de roles. nowMs fecha la evidencia fresca y
// caduca los roles obsoletos.
func (l *Live) buildFleetGraph(polled map[string]*routerPolled, gwID string, routerList []Router, overrides []TopologyOverride, nowMs int64) *fleetGraph {
	ids := polledIDs(polled)

	l.mu.Lock()
	if len(routerList) == 0 {
		routerList = l.fleetRouters(polled, ids)
	}
	l.mu.Unlock()

	if overrides == nil && l.db != nil {
		overrides = loadTopologyOverrides(l.db)
	}

	// #1279: uplinks resueltos por LLDP (regla de puerto raíz). Se calcula ANTES
	// que la FDB para sembrar profundidades: un switch core cuya MAC de chasis
	// nadie aprende no tiene candidato padre por FDB y, sin semilla, su
	// profundidad queda desconocida y las unidades cableadas en él caen al gateway.
	lldpEv := fleetLldpEvidence(polled, gwID)
	seedDepth := uplinkDepths(gwID, ids, lldpEv)
	// MACs registradas (routers.mac): permiten a fleetFdbEvidence anclar
	// unidades sin bridge MAC utilizable (DSM: docker0 en bridgeDetect, sin
	// lldpd) desde el FDB del switch que aprende su NIC (p. ej. NAS en xg4).
	registeredMacs := make(map[string]macaddr.MAC, len(routerList))
	for _, r := range routerList {
		if r.MAC.IsValid() {
			registeredMacs[r.ID] = r.MAC
		}
	}
	fdbEv := fleetFdbEvidence(polled, gwID, registeredMacs, seedDepth)
	// #1321: los attaches manuales (#142) cuya MAC es la bridge de una unidad
	// de flota fijan su uplink por encima de toda inferencia.
	overrideEv := fleetOverrideEvidence(overrides, routerList)

	ownerOf, dbRouterMACs := l.fleetOwners(polled, ids, routerList)
	uplinks, uplinkSrc := mergeUplinks(gwID, fdbEv, lldpEv, overrideEv)
	parent := directedUplinks(gwID, uplinks, uplinkSrc)

	depth := make(map[string]int, len(ids))
	if gwID != "" {
		depth[gwID] = 0
	}
	for _, u := range ids {
		if u == gwID {
			continue
		}
		// Sin camino al gateway, uplinkHops cuenta un salto extra como si colgara de él.
		depth[u], _ = uplinkHops(gwID, u, parent)
	}

	fresh := classifyFreshPortRoles(polled, ids, gwID, parent, ownerOf)

	l.mu.Lock()
	if l.portRoleMemo == nil {
		l.portRoleMemo = portRoleMemo{}
	}
	// Caducar antes de aplicar: un rol ya vencido no debe tapar la evidencia
	// fresca de menor precedencia de este tick.
	l.portRoleMemo.expire(nowMs)
	for u, roles := range fresh {
		l.portRoleMemo.update(u, roles, nowMs)
	}
	roles := l.portRoleMemo.roles()
	l.mu.Unlock()

	fg := &fleetGraph{
		gatewayID:    gwID,
		ownerOf:      ownerOf,
		dbRouterMACs: dbRouterMACs,
		fdbEv:        fdbEv,
		uplinks:      uplinks,
		uplinkSrc:    uplinkSrc,
		parent:       parent,
		depth:        depth,
		roles:        roles,
	}
	fg.blind = fg.blindPorts(polled)
	fg.wired = resolveWiredFdb(polled, fg)
	return fg
}
