// facet.go — the "facet" topology-override kind (NETPULSE-ONE-LEGION).
//
// An external agent push is contractually a router, so a pusher that
// describes an EXISTING host (the RKE2 agent on the legion box) mints a
// box for a machine the fleet already draws — two representations of one
// host is a lie on the map. A facet override says: the target row (agent
// slug, non-MAC ids accepted per the #1485 precedent) is not a new box
// but another face of the device whose MAC is the parent.
//
// The fold is a projection, not a data migration: polled state, alerts
// and the agent ledger keep the full fleet; only the boxes the map and
// the router list show drop the faceted row, and the parent device
// carries a DeviceFacet pointer so the frontend renders the agent's
// panels (system vitals + workloads) inside the device's detail view.
//
// Graceful-degradation rule: a facet only folds when BOTH ends are
// present — the target router in the list and the parent device in the
// census. A facet that cannot render leaves the box standing (a box is
// honest; a swallowed row is not), and no ghost box can reappear while
// the override is enabled: staleness rides on DeviceFacet.Online, which
// tracks the row's own status, so an offline agent badges the device
// instead of resurrecting a second box.
package adapters

import "strings"

// DeviceFacet is the facet pointer a parent device carries: which agent
// row folds into it, under which label, and whether that agent is
// currently pushing.
type DeviceFacet struct {
	RouterID string `json:"routerId"`
	// Label is the panel header: the override's name when the admin set
	// one, otherwise the agent row's own display name.
	Label string `json:"label"`
	// Online mirrors the faceted router row's status so a stopped pusher
	// badges the device instead of drawing a box.
	Online bool `json:"online"`
	// Workloads is the agent's last reported guest census (count only —
	// the full list is detail data, fetched from the router's detail
	// endpoint when the panel opens). 0 with WorkloadsKnown false means
	// the agent never reported the section.
	Workloads      int  `json:"workloadCount,omitempty"`
	WorkloadsKnown bool `json:"workloadsKnown,omitempty"`
}

// foldFacetRouters applies enabled facet overrides to the view lists.
// routers/devices may be nil (fold only the half the caller has).
// census reports, per agent id, the last workload census the polled
// state holds (ok=false = the agent never reported workloads).
//
// Returns NEW slices (never rewrites shared backing arrays, #1378 law):
// routers without the folded targets, devices with Facet set on folded
// parents. When nothing folds, the inputs are returned untouched.
func foldFacetRouters(routers []Router, devices []Device, overrides []TopologyOverride,
	census func(routerID string) (count int, ok bool)) ([]Router, []Device) {
	// Index enabled facets: target id (lowercased — targets may be router
	// slugs, and the #1485 lane already matches those case-insensitively)
	// → override. First enabled row per target wins (List is ordered by
	// enabled DESC, created ASC).
	facets := map[string]TopologyOverride{}
	for _, o := range overrides {
		if !o.Enabled || o.Kind != "facet" {
			continue
		}
		t := strings.ToLower(strings.TrimSpace(o.MAC))
		if t == "" || strings.TrimSpace(o.Parent) == "" {
			continue
		}
		if _, dup := facets[t]; !dup {
			facets[t] = o
		}
	}
	if len(facets) == 0 {
		return routers, devices
	}

	// A facet only folds onto a device that exists right now: parents
	// indexed by normalized MAC. When devices is nil (router-list-only
	// call) the caller has already resolved presence, so accept the fold.
	parentMACs := map[string]bool{}
	if devices != nil {
		for _, d := range devices {
			parentMACs[NormalizeMAC(d.MAC)] = true
		}
	}

	folded := map[string]*DeviceFacet{} // parent MAC → facet pointer
	kept := make([]Router, 0, len(routers))
	for _, r := range routers {
		ov, isTarget := facets[strings.ToLower(r.ID)]
		parent := NormalizeMAC(strings.TrimSpace(ov.Parent))
		if isTarget && (devices == nil || parentMACs[parent]) {
			online := r.Status == "online"
			f := &DeviceFacet{RouterID: r.ID, Label: ov.Name, Online: online}
			if f.Label == "" {
				f.Label = r.Name
			}
			if census != nil {
				if n, ok := census(r.ID); ok {
					f.Workloads, f.WorkloadsKnown = n, true
				}
			}
			folded[parent] = f
			continue // folded: the box is not drawn
		}
		kept = append(kept, r)
	}
	if len(folded) == 0 {
		return routers, devices
	}

	var devOut []Device
	if devices != nil {
		devOut = make([]Device, len(devices))
		copy(devOut, devices)
		for i := range devOut {
			if f, ok := folded[NormalizeMAC(devOut[i].MAC)]; ok {
				cp := *f
				devOut[i].Facet = &cp
			}
		}
	}
	if len(routers) == len(kept) {
		return routers, devOut
	}
	return kept, devOut
}

// censusOfLastPolled reports the last workload census an agent pushed
// (live state; ok=false when the agent never reported the section).
func (l *Live) censusOfLastPolled(id string) (int, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	p := l.lastPolled[id]
	if p == nil || p.workloads == nil {
		return 0, false
	}
	return len(p.workloads.Items), true
}

// foldFacetedRouters drops agent rows the fleet declared as facets of an
// existing device from a router list, checking parent presence against
// the attributed device census (a facet whose host is gone keeps its
// box — the fold never swallows a row it cannot render).
func (l *Live) foldFacetedRouters(routers []Router) []Router {
	if l.db == nil {
		return routers
	}
	ov := loadTopologyOverrides(l.db)
	if len(ov) == 0 {
		return routers
	}
	r, _ := foldFacetRouters(routers, l.attributedDevices(), ov, l.censusOfLastPolled)
	return r
}

// foldFacetedDevices hangs the facet pointer on parent devices (the
// router half is the caller's business).
func (l *Live) foldFacetedDevices(devices []Device) []Device {
	if l.db == nil {
		return devices
	}
	ov := loadTopologyOverrides(l.db)
	if len(ov) == 0 {
		return devices
	}
	// The fold learns the facet's status and census from the ROUTER rows,
	// so the device half needs them too: pass the unfolded base list (the
	// nil-routers call would fold nothing — there would be no target).
	_, d := foldFacetRouters(l.routerRows(), devices, ov, l.censusOfLastPolled)
	return d
}
