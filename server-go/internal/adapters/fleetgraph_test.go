package adapters

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
)

var (
	fgMacGW     = macaddr.MustParse("AA:BB:CC:00:00:01")
	fgMacBase   = macaddr.MustParse("AA:BB:CC:00:00:02")
	fgMacSat    = macaddr.MustParse("AA:BB:CC:00:00:03")
	fgMacPi     = macaddr.MustParse("10:00:00:00:00:01")
	fgMacTV     = macaddr.MustParse("10:00:00:00:00:02")
	fgMacDirect = macaddr.MustParse("10:00:00:00:00:03")
	fgMacSatCli = macaddr.MustParse("10:00:00:00:00:04")
	fgMacGwCli  = macaddr.MustParse("10:00:00:00:00:05")
)

func scenarioAPolled() map[string]*routerPolled {
	return map[string]*routerPolled{
		"gateway": {
			cfg:   RouterConfig{ID: "gateway", Name: "Gateway", IsGateway: true},
			brMac: fgMacGW,
			fdb: map[macaddr.MAC]string{
				fgMacGW:     "lan1",
				fgMacGwCli:  "lan1",
				fgMacBase:   "lan2",
				fgMacSat:    "lan2",
				fgMacDirect: "lan2",
				fgMacPi:     "lan2",
				fgMacTV:     "lan2",
				fgMacSatCli: "lan2",
			},
		},
		"base": {
			cfg:   RouterConfig{ID: "base", Name: "Base"},
			brMac: fgMacBase,
			fdb: map[macaddr.MAC]string{
				fgMacGW:     "lan1",
				fgMacGwCli:  "lan1",
				fgMacSat:    "lan3",
				fgMacPi:     "lan3",
				fgMacTV:     "lan3",
				fgMacSatCli: "lan3",
				fgMacDirect: "lan4",
			},
		},
		"sat": {
			cfg:   RouterConfig{ID: "sat", Name: "Sat"},
			brMac: fgMacSat,
			fdb: map[macaddr.MAC]string{
				fgMacGW:     "lan1",
				fgMacBase:   "lan1",
				fgMacGwCli:  "lan1",
				fgMacDirect: "lan1",
				fgMacPi:     "lan1",
				fgMacTV:     "lan1",
				fgMacSatCli: "lan2",
			},
		},
	}
}

// uplinkDepths solo da profundidad a las unidades cuya cadena de uplinks
// llega al gateway.
func TestUplinkDepthsAnchoredOnly(t *testing.T) {
	ids := []string{"gw", "sw1", "sw2", "swX", "a", "b", "c"}
	parent := map[string]topoParent{
		"sw1": {parent: "gw"},
		"sw2": {parent: "sw1"},
		"c":   {parent: "swX"}, // cadena cortada: swX no tiene uplink
		"a":   {parent: "b"},   // ciclo a <-> b
		"b":   {parent: "a"},
	}
	got := uplinkDepths("gw", ids, parent)
	want := map[string]int{"gw": 0, "sw1": 1, "sw2": 2}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("uplinkDepths = %v, esperaba %v", got, want)
	}
	for u, w := range map[string]int{"sw2": 2, "swX": 1, "c": 2, "a": len(parent) + 1} {
		if h, _ := uplinkHops("gw", u, parent); h != w {
			t.Errorf("uplinkHops(%s) = %d, esperaba %d", u, h, w)
		}
	}
}

func TestMergeUplinks(t *testing.T) {
	tests := []struct {
		name                string
		fdb, lldp, override map[string]topoParent
		want                map[string]topoParent
		wantSrc             map[string]uplinkSource
	}{
		{
			name:     "override al mismo padre hereda port y childPort",
			fdb:      map[string]topoParent{"sat": {parent: "base", port: "lan3", childPort: "lan1"}},
			override: map[string]topoParent{"sat": {parent: "base"}},
			want:     map[string]topoParent{"sat": {parent: "base", port: "lan3", childPort: "lan1"}},
			wantSrc:  map[string]uplinkSource{"sat": uplinkSrcOverride},
		},
		{
			// El puerto lan3 es de base: no vale para gateway.
			name:     "override a otro padre no hereda el puerto",
			fdb:      map[string]topoParent{"sat": {parent: "base", port: "lan3", childPort: "lan1"}},
			override: map[string]topoParent{"sat": {parent: "gw"}},
			want:     map[string]topoParent{"sat": {parent: "gw"}},
			wantSrc:  map[string]uplinkSource{"sat": uplinkSrcOverride},
		},
		{
			name:     "override sin puerto hereda de la FDB si el LLDP apunta a otro padre",
			fdb:      map[string]topoParent{"sat": {parent: "base", port: "lan3", childPort: "lan1"}},
			lldp:     map[string]topoParent{"sat": {parent: "sw1", port: "ge5", childPort: "lan4"}},
			override: map[string]topoParent{"sat": {parent: "base"}},
			want:     map[string]topoParent{"sat": {parent: "base", port: "lan3", childPort: "lan1"}},
			wantSrc:  map[string]uplinkSource{"sat": uplinkSrcOverride},
		},
		{
			name:     "la FDB completa la boca que el LLDP del mismo padre no da",
			fdb:      map[string]topoParent{"sat": {parent: "base", port: "lan3", childPort: "lan1"}},
			lldp:     map[string]topoParent{"sat": {parent: "base", childPort: "eth0"}},
			override: map[string]topoParent{"sat": {parent: "base"}},
			want:     map[string]topoParent{"sat": {parent: "base", port: "lan3", childPort: "eth0"}},
			wantSrc:  map[string]uplinkSource{"sat": uplinkSrcOverride},
		},
		{
			name:     "override que cierra un ciclo baja al LLDP",
			fdb:      map[string]topoParent{"base": {parent: "gw", port: "lan2"}, "sat": {parent: "base", port: "lan3"}},
			lldp:     map[string]topoParent{"base": {parent: "gw", port: "lan2", childPort: "lan1"}},
			override: map[string]topoParent{"base": {parent: "sat"}},
			want: map[string]topoParent{
				"base": {parent: "gw", port: "lan2", childPort: "lan1"},
				"sat":  {parent: "base", port: "lan3"},
			},
			wantSrc: map[string]uplinkSource{
				"base": uplinkSrcLldp,
				"sat":  uplinkSrcFdb,
			},
		},
		{
			name:     "dos overrides cruzados sin más evidencia se quedan sin uplink",
			fdb:      map[string]topoParent{"sw1": {parent: "gw", port: "lan1"}},
			override: map[string]topoParent{"a": {parent: "b"}, "b": {parent: "a"}},
			want:     map[string]topoParent{"sw1": {parent: "gw", port: "lan1"}},
			wantSrc:  map[string]uplinkSource{"sw1": uplinkSrcFdb},
		},
		{
			name:     "la cola que entra en un ciclo conserva su uplink",
			override: map[string]topoParent{"a": {parent: "b"}, "b": {parent: "a"}, "c": {parent: "a"}},
			want:     map[string]topoParent{"c": {parent: "a"}},
			wantSrc:  map[string]uplinkSource{"c": uplinkSrcOverride},
		},
		{
			name:    "LLDP y FDB cerrando un ciclo: cede el LLDP",
			fdb:     map[string]topoParent{"a": {parent: "gw", port: "lan1"}, "b": {parent: "a", port: "lan2"}},
			lldp:    map[string]topoParent{"a": {parent: "b", port: "lan3"}},
			want:    map[string]topoParent{"a": {parent: "gw", port: "lan1"}, "b": {parent: "a", port: "lan2"}},
			wantSrc: map[string]uplinkSource{"a": uplinkSrcFdb, "b": uplinkSrcFdb},
		},
		{
			name:    "descarta gateway, padre vacío y autoenlace",
			fdb:     map[string]topoParent{"gw": {parent: "sw1"}, "x": {parent: ""}, "y": {parent: "y"}},
			want:    map[string]topoParent{},
			wantSrc: map[string]uplinkSource{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, gotSrc := mergeUplinks("gw", tt.fdb, tt.lldp, tt.override)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("mergeUplinks = %+v, esperaba %+v", got, tt.want)
			}
			if !reflect.DeepEqual(gotSrc, tt.wantSrc) {
				t.Errorf("fuente ganadora de mergeUplinks = %+v, esperaba %+v", gotSrc, tt.wantSrc)
			}
		})
	}
}

// Al perder todas sus fuentes varias unidades a la vez, el mapa parent encoge;
// mergeUplinks debe seguir degradando hasta que no quede ningún ciclo.
func TestMergeUplinksBreaksCycleAfterDeletions(t *testing.T) {
	fdb := map[string]topoParent{"p": {parent: "a1"}, "a1": {parent: "b"}}
	lldp := map[string]topoParent{"b": {parent: "p"}, "a10": {parent: "p"}}
	override := map[string]topoParent{"b": {parent: "p"}}
	for i := 1; i <= 10; i++ {
		id := fmt.Sprintf("a%d", i)
		override[id] = topoParent{parent: "p"}
		if i < 10 {
			lldp[id] = topoParent{parent: fmt.Sprintf("a%d", i+1)}
		}
	}
	got, gotSrc := mergeUplinks("gw", fdb, lldp, override)
	for rid := range got {
		if cyc := uplinkCycle(got, rid); cyc != nil {
			t.Fatalf("mergeUplinks dejó un ciclo %v en parent=%+v", cyc, got)
		}
	}
	want := map[string]topoParent{"p": {parent: "a1"}, "a1": {parent: "b"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("mergeUplinks = %+v, esperaba %+v", got, want)
	}
	wantSrc := map[string]uplinkSource{"p": uplinkSrcFdb, "a1": uplinkSrcFdb}
	if !reflect.DeepEqual(gotSrc, wantSrc) {
		t.Errorf("fuente ganadora de mergeUplinks = %+v, esperaba %+v", gotSrc, wantSrc)
	}
}
