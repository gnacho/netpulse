package probe

import "testing"

// A MAC learned in more than one VLAN has no single VLAN. The result must not
// depend on the order of the table, which the kernel does not guarantee.
func TestFdbVlanAmbiguousMAC(t *testing.T) {
	const mac = "AA:BB:CC:00:00:01"
	head := "==PORTS==br-lan\n1 lan1\n2 lan2\n==MACS==br-lan\n"
	cases := []struct {
		name string
		macs string
		want int // 0 = no VLAN reported
	}{
		{"two VLANs", "lan1 aa:bb:cc:00:00:01 10\nlan1 aa:bb:cc:00:00:01 20\n", 0},
		{"two VLANs, reversed", "lan1 aa:bb:cc:00:00:01 20\nlan1 aa:bb:cc:00:00:01 10\n", 0},
		{"a repeat does not settle it", "lan1 aa:bb:cc:00:00:01 10\nlan1 aa:bb:cc:00:00:01 20\nlan1 aa:bb:cc:00:00:01 10\n", 0},
		{"different case, same MAC", "lan1 aa:bb:cc:00:00:01 10\nlan1 AA:BB:CC:00:00:01 20\n", 0},
		{"different bridges", "lan1 aa:bb:cc:00:00:01 10\n==PORTS==br-iot\n1 eth0.20\n==MACS==br-iot\neth0.20 aa:bb:cc:00:00:01 20\n", 0},
		{"same VLAN twice", "lan1 aa:bb:cc:00:00:01 10\nlan2 aa:bb:cc:00:00:01 10\n", 10},
		{"entry without VLAN is not a second one", "1 aa:bb:cc:00:00:01\nlan1 aa:bb:cc:00:00:01 10\nlan1 aa:bb:cc:00:00:01 0\n", 10},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wired, _, vlans := ParseBridgeFdbVlans(head + c.macs + "lan2 aa:bb:cc:00:00:02 30\n")
			if got, ok := vlans[mac]; got != c.want || ok != (c.want > 0) {
				t.Errorf("vlans[%s] = %d (present %v), want %d", mac, got, ok, c.want)
			}
			if wired[mac] == "" {
				t.Errorf("the client lost its port: %v", wired)
			}
		})
	}
	// Neighbours are unaffected.
	_, _, vlans := ParseBridgeFdbVlans(head + "lan1 aa:bb:cc:00:00:01 10\nlan1 aa:bb:cc:00:00:01 20\nlan2 aa:bb:cc:00:00:02 30\n")
	if vlans["AA:BB:CC:00:00:02"] != 30 {
		t.Errorf("neighbour: %v", vlans)
	}
}
