package probe

import (
	"reflect"
	"testing"
)

// #2271: detección de pilas de túnel activas y dueña de la ruta por defecto.

func TestTunnelStacks(t *testing.T) {
	cases := []struct {
		name   string
		ifaces []string
		procs  []string
		want   []string
	}{
		{"solo wg", []string{"wg0", "eth0", "br-lan"}, nil, []string{"wireguard"}},
		{"wg+tailscale", []string{"wg0", "tailscale0"}, []string{"tailscaled"}, []string{"wireguard", "tailscale"}},
		{"tun+tor", []string{"tun0"}, []string{"openvpn", "tor"}, []string{"openvpn", "tor"}},
		{"ninguno", []string{"eth0", "br-lan"}, []string{"dnsmasq"}, nil},
		{"sufijo tailscaled", nil, []string{"tailscaled"}, []string{"tailscale"}},
		{"sufijo zerotier-one", nil, []string{"zerotier-one"}, []string{"zerotier"}},
		{"tun sin proceso openvpn no cuenta", []string{"tun0"}, nil, nil},
		{"ovpn sin proceso si cuenta", []string{"ovpn0"}, nil, []string{"openvpn"}},
		{"tap con openvpn cuenta", []string{"tap0"}, []string{"openvpn"}, []string{"openvpn"}},
		{"duplicados wg0 y wg1", []string{"wg0", "wg1"}, nil, []string{"wireguard"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := tunnelStacks(c.ifaces, c.procs)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("tunnelStacks(%v, %v) = %v, want %v", c.ifaces, c.procs, got, c.want)
			}
		})
	}
}

func TestDefaultRouteByWg0(t *testing.T) {
	// La ruta por defecto sale por wg0 → la dueña es wireguard.
	procs := []string{"dnsmasq"}
	if got := ifaceTunnelStack("wg0", procHasPrefix(procs, "openvpn")); got != "wireguard" {
		t.Fatalf("wg0 = %q, want wireguard", got)
	}
	// Una ruta por defecto por br-lan no es de túnel.
	if got := ifaceTunnelStack("br-lan", false); got != "" {
		t.Fatalf("br-lan = %q, want vacío", got)
	}
	// tun0 sin proceso openvpn no se atribuye a OpenVPN.
	if got := ifaceTunnelStack("tun0", false); got != "" {
		t.Fatalf("tun0 sin openvpn = %q, want vacío", got)
	}
	// tun0 con proceso openvpn sí es OpenVPN.
	if got := ifaceTunnelStack("tun0", true); got != "openvpn" {
		t.Fatalf("tun0 con openvpn = %q, want openvpn", got)
	}
}
