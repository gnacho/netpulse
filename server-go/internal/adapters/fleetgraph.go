// fleetgraph.go — árbol dirigido de la flota.
//
// Los uplinks de override, LLDP y FDB se fusionan una sola vez por tick
// (mergeUplinks) sin ciclos. Las unidades cuya cadena llega al gateway forman
// su árbol, del que salen las profundidades (uplinkDepths); una cadena cortada
// queda suelta, sin profundidad.
package adapters

import (
	"iter"
	"slices"
)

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
