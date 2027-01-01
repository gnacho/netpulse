package rack

import (
	"reflect"
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
)

var (
	probSwitch = macaddr.MustParse("AA:BB:CC:00:02:00")
	probNAS    = macaddr.MustParse("AA:BB:CC:00:02:01")
	probServer = macaddr.MustParse("AA:BB:CC:00:02:02")
)

func probMount(id string, mac macaddr.MAC, u int) MountRow {
	return MountRow{Mount: Mount{ID: id, RackID: "r1", DeviceMAC: mac, UStart: u}, UHeight: 1, ColSpan: 12}
}

// Escenario base: switch, NAS, servidor y un patch panel sin MAC.
func probMounts() []MountRow {
	panel := probMount("panel", macaddr.MAC{}, 4)
	panel.FaceplateID = "patch-panel-1u"
	return []MountRow{probMount("sw", probSwitch, 1), probMount("nas", probNAS, 2), probMount("srv", probServer, 3), panel}
}

func probCable(id, fromMount, fromPort, toMount, toPort string) Cable {
	return Cable{ID: id, FromMount: fromMount, FromPort: fromPort, ToMount: toMount, ToPort: toPort, Origin: OriginManual}
}

func TestFindProblems(t *testing.T) {
	racks := []Rack{{ID: "r1", UHeight: 10}}
	profiles := []DeviceProfile{{MAC: probSwitch, Ports: []Port{{ID: "lan1"}, {ID: "lan2"}}}, {MAC: probNAS}}
	swToSrv := CableHint{FromDeviceID: probSwitch, ToDeviceID: probServer, FromPortHint: "lan1"}
	swToNAS := CableHint{FromDeviceID: probSwitch, ToDeviceID: probNAS, FromPortHint: "lan2"}

	cases := []struct {
		name   string
		mounts func([]MountRow) []MountRow
		cables []Cable
		hints  []CableHint
		want   []Problem
	}{
		{name: "clean rack", want: []Problem{}},
		{
			name:   "mount taller than the rack",
			mounts: func(m []MountRow) []MountRow { m[3].UStart = 10; m[3].UHeight = 2; return m },
			want:   []Problem{{Kind: ProblemMountOutOfRack, MountID: "panel"}},
		},
		{
			name:   "profile resized over its neighbour",
			mounts: func(m []MountRow) []MountRow { m[0].UHeight = 2; return m },
			want:   []Problem{{Kind: ProblemMountOverlap, MountID: "sw", OtherMountID: "nas"}},
		},
		{
			name:   "same position in another rack is fine",
			mounts: func(m []MountRow) []MountRow { m[1].RackID = "r2"; m[1].UStart = 1; return m },
			want:   []Problem{},
		},
		{
			name:   "cable to a mount that is gone",
			cables: []Cable{probCable("c1", "sw", "lan1", "gone", "eth0")},
			want:   []Problem{{Kind: ProblemCableNoMount, CableID: "c1", MountID: "sw", Port: "eth0"}},
		},
		{
			name:   "cable to a port the profile no longer has",
			cables: []Cable{probCable("c1", "sw", "lan9", "nas", "eth0")},
			want:   []Problem{{Kind: ProblemCableNoPort, CableID: "c1", MountID: "sw", Port: "lan9"}},
		},
		{
			name:   "no evidence, nothing to contradict",
			cables: []Cable{probCable("c1", "sw", "lan1", "nas", "eth0")},
			want:   []Problem{},
		},
		{
			name:   "confirmed cable",
			cables: []Cable{probCable("c1", "nas", "eth0", "sw", "lan1")},
			hints:  []CableHint{swToNAS},
			want:   []Problem{},
		},
		{
			name:   "the port sees another device",
			cables: []Cable{probCable("c1", "sw", "lan1", "nas", "eth0")},
			hints:  []CableHint{swToSrv},
			want:   []Problem{{Kind: ProblemCableConflict, CableID: "c1", MountID: "sw", OtherMountID: "srv", Port: "lan1"}},
		},
		{
			name:   "the other device hangs behind the cabled one",
			cables: []Cable{probCable("c1", "sw", "lan1", "nas", "eth0"), probCable("c2", "nas", "eth1", "srv", "eth0")},
			hints:  []CableHint{swToSrv},
			want: []Problem{
				{Kind: ProblemCableUnconfirmed, CableID: "c1", MountID: "sw", OtherMountID: "nas"},
				{Kind: ProblemCableUnconfirmed, CableID: "c2", MountID: "nas", OtherMountID: "srv"},
			},
		},
		{
			name:  "detected link without a cable",
			hints: []CableHint{swToSrv},
			want:  []Problem{{Kind: ProblemLinkUndeclared, MountID: "sw", OtherMountID: "srv", Port: "lan1"}},
		},
		{
			name:   "link through one port of a patch panel",
			cables: []Cable{probCable("c1", "sw", "lan1", "panel", "p1"), probCable("c2", "panel", "p1", "srv", "eth0")},
			hints:  []CableHint{swToSrv},
			want:   []Problem{},
		},
		{
			name:   "two ports of a patch panel are not joined",
			cables: []Cable{probCable("c1", "sw", "lan1", "panel", "p1"), probCable("c2", "panel", "p2", "srv", "eth0")},
			hints:  []CableHint{swToSrv},
			want:   []Problem{{Kind: ProblemLinkUndeclared, MountID: "sw", OtherMountID: "srv", Port: "lan1"}},
		},
		{
			name:   "manual cable nobody confirms",
			cables: []Cable{probCable("c1", "nas", "eth0", "srv", "eth0")},
			hints:  []CableHint{swToNAS},
			want: []Problem{
				{Kind: ProblemLinkUndeclared, MountID: "sw", OtherMountID: "nas", Port: "lan2"},
				{Kind: ProblemCableUnconfirmed, CableID: "c1", MountID: "nas", OtherMountID: "srv"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mounts := probMounts()
			if tc.mounts != nil {
				mounts = tc.mounts(mounts)
			}
			got := FindProblems(racks, mounts, tc.cables, profiles, tc.hints)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}
