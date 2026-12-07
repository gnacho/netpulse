package adapters

import (
	"testing"

	"github.com/gnacho/netpulse/agent/probe"
)

func TestLanSubnetOf(t *testing.T) {
	cases := []struct {
		name string
		nets []probe.UciNetwork
		want string
	}{
		{"red lan por nombre", []probe.UciNetwork{{Name: "lan", Subnet: "192.168.1.1/24"}}, "192.168.1.0/24"},
		{"lan en mayusculas", []probe.UciNetwork{{Name: "LAN", Subnet: "10.0.0.1/16"}}, "10.0.0.0/16"},
		{"br-lan sin red lan", []probe.UciNetwork{{Name: "other", Device: "br-lan", Subnet: "192.168.9.1/24"}}, "192.168.9.0/24"},
		{"lan gana a br-lan", []probe.UciNetwork{
			{Name: "lan", Subnet: "172.16.5.1/24"},
			{Name: "other", Device: "br-lan", Subnet: "10.9.9.1/24"},
		}, "172.16.5.0/24"},
		{"sin lan", []probe.UciNetwork{{Name: "guest", Subnet: "10.1.1.1/24"}}, ""},
		{"cidr invalido", []probe.UciNetwork{{Name: "lan", Subnet: "no-es-cidr"}}, ""},
		{"vacio", nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := lanSubnetOf(c.nets); got != c.want {
				t.Fatalf("lanSubnetOf = %q, esperaba %q", got, c.want)
			}
		})
	}
}

func TestMarkSharedSubnets(t *testing.T) {
	build := func(site, subnet, name string) Router {
		return Router{ID: name, Name: name, Site: site, LanSubnet: subnet}
	}

	t.Run("dos sitios comparten", func(t *testing.T) {
		rs := []Router{build("casa", "192.168.1.0/24", "rt1"), build("ofi", "192.168.1.0/24", "rt2")}
		markSharedSubnets(rs)
		if len(rs[0].SubnetShared) != 1 || len(rs[1].SubnetShared) != 1 {
			t.Fatalf("ambas deben marcarse: %+v", rs)
		}
	})

	t.Run("mismo sitio no es conflicto", func(t *testing.T) {
		rs := []Router{build("casa", "192.168.1.0/24", "rt1"), build("casa", "192.168.1.0/24", "rt2")}
		markSharedSubnets(rs)
		if len(rs[0].SubnetShared) != 0 || len(rs[1].SubnetShared) != 0 {
			t.Fatalf("mismo sitio no debe marcarse: %+v", rs)
		}
	})

	t.Run("sin sitio no se afirma", func(t *testing.T) {
		rs := []Router{build("", "192.168.1.0/24", "rt1"), build("ofi", "192.168.1.0/24", "rt2")}
		markSharedSubnets(rs)
		if len(rs[0].SubnetShared) != 0 || len(rs[1].SubnetShared) != 0 {
			t.Fatalf("una sin sitio no debe marcarse: %+v", rs)
		}
	})

	t.Run("subredes distintas", func(t *testing.T) {
		rs := []Router{build("casa", "192.168.1.0/24", "rt1"), build("ofi", "10.0.0.0/24", "rt2")}
		markSharedSubnets(rs)
		if len(rs[0].SubnetShared) != 0 || len(rs[1].SubnetShared) != 0 {
			t.Fatalf("subredes distintas no deben marcarse: %+v", rs)
		}
	})

	t.Run("tres sitios mismo /24", func(t *testing.T) {
		rs := []Router{
			build("casa", "192.168.1.0/24", "rt1"),
			build("ofi", "192.168.1.0/24", "rt2"),
			build("playa", "192.168.1.0/24", "rt3"),
		}
		markSharedSubnets(rs)
		for i := range rs {
			if len(rs[i].SubnetShared) != 2 {
				t.Fatalf("%s debe listar las otras dos: %+v", rs[i].Name, rs[i].SubnetShared)
			}
		}
	})
}
