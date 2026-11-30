// facet_test.go — el plegado de facets (NETPULSE-ONE-LEGION): una fila de
// agente declarada facet de un device existente NO es una caja; desaparece
// del listado y deja su puntero en el device padre.
package adapters

import "testing"

func facetRouter(id, name, status string) Router {
	return Router{ID: id, Name: name, Status: status}
}

func facetDevice(id, mac string) Device {
	return Device{ID: id, MAC: mac}
}

func TestFoldFacetRouters(t *testing.T) {
	macLegion := "24:4B:FE:5D:1C:25"
	facet := TopologyOverride{ID: "rke2-legion", MAC: "rke2-legion", Kind: "facet",
		Parent: macLegion, Name: "RKE2", Enabled: true}
	ovs := []TopologyOverride{facet}

	census := func(id string) (int, bool) {
		if id == "rke2-legion" {
			return 101, true
		}
		return 0, false
	}

	t.Run("folds the agent row onto the parent device", func(t *testing.T) {
		routers := []Router{facetRouter("gw", "gw", "online"), facetRouter("rke2-legion", "RKE2", "online")}
		devices := []Device{facetDevice("legion", macLegion), facetDevice("other", "AA:BB:CC:DD:EE:FF")}

		ro, de := foldFacetRouters(routers, devices, ovs, census)
		if len(ro) != 1 || ro[0].ID != "gw" {
			t.Fatalf("faceted router must drop out of the list, got %v", ro)
		}
		if de[0].Facet == nil {
			t.Fatal("parent device must carry the facet pointer")
		}
		f := de[0].Facet
		if f.RouterID != "rke2-legion" || f.Label != "RKE2" || !f.Online {
			t.Fatalf("facet payload wrong: %+v", f)
		}
		if !f.WorkloadsKnown || f.Workloads != 101 {
			t.Fatalf("census stamp wrong: %+v", f)
		}
		if de[1].Facet != nil {
			t.Fatal("non-parent device must stay facet-free")
		}
		if devices[0].Facet != nil {
			t.Fatal("inputs must not be rewritten (shared backing array, #1378)")
		}
	})

	t.Run("offline agent folds with the down flag, no ghost box", func(t *testing.T) {
		routers := []Router{facetRouter("rke2-legion", "RKE2", "offline")}
		devices := []Device{facetDevice("legion", macLegion)}
		ro, de := foldFacetRouters(routers, devices, ovs, nil)
		if len(ro) != 0 {
			t.Fatalf("offline facet must NOT resurrect the box, got %v", ro)
		}
		if de[0].Facet == nil || de[0].Facet.Online {
			t.Fatalf("facet must report agent down: %+v", de[0].Facet)
		}
	})

	t.Run("missing parent device keeps the box", func(t *testing.T) {
		routers := []Router{facetRouter("rke2-legion", "RKE2", "online")}
		devices := []Device{facetDevice("other", "AA:BB:CC:DD:EE:FF")}
		ro, de := foldFacetRouters(routers, devices, ovs, census)
		if len(ro) != 1 {
			t.Fatal("a facet whose host is absent must keep its box (never swallow a row)")
		}
		if de[0].Facet != nil {
			t.Fatal("no fold without the parent")
		}
	})

	t.Run("label falls back to the agent row name", func(t *testing.T) {
		ov := TopologyOverride{MAC: "rke2-legion", Kind: "facet", Parent: macLegion, Enabled: true}
		routers := []Router{facetRouter("rke2-legion", "RKE2", "online")}
		devices := []Device{facetDevice("legion", macLegion)}
		_, de := foldFacetRouters(routers, devices, []TopologyOverride{ov}, nil)
		if de[0].Facet == nil || de[0].Facet.Label != "RKE2" {
			t.Fatalf("override without a name must borrow the row's display name: %+v", de[0].Facet)
		}
	})

	t.Run("disabled facet and other kinds are inert", func(t *testing.T) {
		off := facet
		off.Enabled = false
		attach := TopologyOverride{MAC: "rke2-legion", Kind: "attach", Parent: macLegion, Enabled: true}
		routers := []Router{facetRouter("rke2-legion", "RKE2", "online")}
		devices := []Device{facetDevice("legion", macLegion)}
		ro, de := foldFacetRouters(routers, devices, []TopologyOverride{off, attach}, census)
		if len(ro) != 1 || de[0].Facet != nil {
			t.Fatal("only enabled facet rows fold")
		}
	})

	t.Run("router-list-only fold (nil devices)", func(t *testing.T) {
		routers := []Router{facetRouter("gw", "gw", "online"), facetRouter("rke2-legion", "RKE2", "online")}
		ro, de := foldFacetRouters(routers, nil, ovs, census)
		if len(ro) != 1 || ro[0].ID != "gw" {
			t.Fatalf("nil-device fold must drop the faceted row, got %v", ro)
		}
		if de != nil {
			t.Fatal("nil devices stay nil")
		}
	})
}
