package rack

// problems.go - lista de problemas del rack (#2592). Solo lectura: junta en un
// sitio lo que está mal o se contradice, para que el canvas lo enseñe.
//
// Regla de la casa: sin evidencia no se acusa. Un cable a un accesorio no se
// puede confirmar nunca (el patch panel no informa de nada) y un enlace que
// pasa por otro equipo cableado es coherente con la detección; ninguno de los
// dos es un problema.

import "github.com/gnacho/netpulse/agent/macaddr"

// Tipos de problema que detecta el servidor.
const (
	ProblemMountOutOfRack   = "mount_out_of_rack"
	ProblemMountOverlap     = "mount_overlap"
	ProblemCableNoMount     = "cable_missing_mount"
	ProblemCableNoPort      = "cable_missing_port"
	ProblemCableConflict    = "cable_conflict"
	ProblemCableUnconfirmed = "cable_unconfirmed"
	ProblemLinkUndeclared   = "link_undeclared"
)

// Problem es una entrada del panel. Los campos vacíos no aplican a ese tipo.
type Problem struct {
	Kind    string `json:"kind"`
	MountID string `json:"mount_id,omitempty"`
	// OtherMountID: el segundo montaje (solape, enlace sin cable) o el equipo
	// que la detección ve de verdad en la boca (conflicto).
	OtherMountID string `json:"other_mount_id,omitempty"`
	CableID      string `json:"cable_id,omitempty"`
	Port         string `json:"port,omitempty"`
}

// FindProblems revisa geometría, cables y evidencia. El orden es estable:
// primero lo que está roto, después lo que se contradice y al final lo que
// falta por confirmar.
func FindProblems(racks []Rack, mounts []MountRow, cables []Cable, profiles []DeviceProfile, hints []CableHint) []Problem {
	out := geometryProblems(racks, mounts)

	byID := make(map[string]MountRow, len(mounts))
	byMAC := make(map[macaddr.MAC]MountRow, len(mounts))
	for _, m := range mounts {
		byID[m.ID] = m
		if m.DeviceMAC.IsValid() {
			byMAC[m.DeviceMAC] = m
		}
	}
	ports := make(map[macaddr.MAC]map[string]bool, len(profiles))
	for _, p := range profiles {
		if len(p.Ports) == 0 {
			continue // sin bocas declaradas vale cualquiera, como en AddCable
		}
		set := make(map[string]bool, len(p.Ports))
		for _, port := range p.Ports {
			set[port.ID] = true
		}
		ports[p.MAC] = set
	}

	broken := map[string]bool{}
	for _, c := range cables {
		ends := [2][2]string{{c.FromMount, c.FromPort}, {c.ToMount, c.ToPort}}
		for i, e := range ends {
			m, ok := byID[e[0]]
			if !ok {
				broken[c.ID] = true
				p := Problem{Kind: ProblemCableNoMount, CableID: c.ID, Port: e[1]}
				if other, ok := byID[ends[1-i][0]]; ok {
					p.MountID = other.ID
				}
				out = append(out, p)
				continue
			}
			if set := ports[m.DeviceMAC]; m.DeviceMAC.IsValid() && set != nil && !set[e[1]] {
				broken[c.ID] = true
				out = append(out, Problem{Kind: ProblemCableNoPort, CableID: c.ID, MountID: m.ID, Port: e[1]})
			}
		}
	}

	return append(out, evidenceProblems(cables, hints, byID, byMAC, broken)...)
}

func geometryProblems(racks []Rack, mounts []MountRow) []Problem {
	out := []Problem{}
	height := make(map[string]int, len(racks))
	for _, r := range racks {
		height[r.ID] = r.UHeight
	}
	for i, m := range mounts {
		if h, ok := height[m.RackID]; ok && !FitsRack(h, m.Footprint()) {
			out = append(out, Problem{Kind: ProblemMountOutOfRack, MountID: m.ID})
		}
		for _, o := range mounts[i+1:] {
			if m.RackID == o.RackID && Overlaps(m.Footprint(), o.Footprint()) {
				out = append(out, Problem{Kind: ProblemMountOverlap, MountID: m.ID, OtherMountID: o.ID})
			}
		}
	}
	return out
}

// evidenceProblems contrasta los cables dibujados con la detección actual.
func evidenceProblems(cables []Cable, hints []CableHint, byID map[string]MountRow, byMAC map[macaddr.MAC]MountRow, broken map[string]bool) []Problem {
	if len(hints) == 0 {
		return nil // demo o primer arranque: no hay con qué contrastar
	}
	type link struct {
		a, b         MountRow
		aPort, bPort string
	}
	links := []link{}
	linked := map[string]bool{}
	for _, h := range hints {
		a, okA := byMAC[h.FromDeviceID]
		b, okB := byMAC[h.ToDeviceID]
		if !okA || !okB || a.ID == b.ID {
			continue
		}
		links = append(links, link{a, b, h.FromPortHint, h.ToPortHint})
		linked[pairKey(a.ID, b.ID)] = true
	}

	conflicts, unconfirmed, undeclared := []Problem{}, []Problem{}, []Problem{}
	explained := map[string]bool{} // pares ya contados como conflicto
	for _, c := range cables {
		if c.Origin != OriginManual || broken[c.ID] || linked[pairKey(c.FromMount, c.ToMount)] {
			continue
		}
		if !byID[c.FromMount].DeviceMAC.IsValid() || !byID[c.ToMount].DeviceMAC.IsValid() {
			continue
		}
		found := false
		for _, l := range links {
			for _, e := range [2][3]string{{l.a.ID, l.aPort, l.b.ID}, {l.b.ID, l.bPort, l.a.ID}} {
				mount, port, seen := e[0], e[1], e[2]
				if found || port == "" {
					continue
				}
				if (c.FromMount != mount || c.FromPort != port) && (c.ToMount != mount || c.ToPort != port) {
					continue
				}
				if connected(cables, byID, mount, seen) {
					continue
				}
				found = true
				explained[pairKey(mount, seen)] = true
				conflicts = append(conflicts, Problem{
					Kind: ProblemCableConflict, CableID: c.ID, MountID: mount, OtherMountID: seen, Port: port,
				})
			}
		}
		if !found {
			unconfirmed = append(unconfirmed, Problem{Kind: ProblemCableUnconfirmed, CableID: c.ID, MountID: c.FromMount, OtherMountID: c.ToMount})
		}
	}
	for _, l := range links {
		if explained[pairKey(l.a.ID, l.b.ID)] || connected(cables, byID, l.a.ID, l.b.ID) {
			continue
		}
		undeclared = append(undeclared, Problem{Kind: ProblemLinkUndeclared, MountID: l.a.ID, OtherMountID: l.b.ID, Port: l.aPort})
	}
	return append(append(conflicts, undeclared...), unconfirmed...)
}

// connected informa si hay un camino de cables entre dos montajes. En un
// patch panel cada boca es un tramo propio: entrar por la 1 no sale por la 2.
func connected(cables []Cable, byID map[string]MountRow, from, to string) bool {
	node := func(mountID, port string) string {
		if m, ok := byID[mountID]; ok && !m.DeviceMAC.IsValid() {
			return mountID + "|" + port
		}
		return mountID
	}
	next := map[string][]string{}
	for _, c := range cables {
		a, b := node(c.FromMount, c.FromPort), node(c.ToMount, c.ToPort)
		next[a] = append(next[a], b)
		next[b] = append(next[b], a)
	}
	seen := map[string]bool{from: true}
	queue := []string{from}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == to {
			return true
		}
		for _, n := range next[cur] {
			if !seen[n] {
				seen[n] = true
				queue = append(queue, n)
			}
		}
	}
	return false
}
