package probe

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

const firewallZones = `firewall.@zone[0]=zone
firewall.@zone[0].name='lan'
firewall.@zone[0].network='lan'
firewall.@zone[0].input='ACCEPT'
firewall.wan=zone
firewall.wan.name='wan'
firewall.wan.network='wan' 'wan6'
firewall.wan.input='DROP'
firewall.wan.masq='1'
firewall.wgserver=zone
firewall.wgserver.name='wgserver'
firewall.wgserver.network='wgserver'
firewall.wgserver.input='ACCEPT'
firewall.wgserver.masq='1'
`

// The rules every OpenWrt ships with.
const firewallStock = `firewall.@rule[0]=rule
firewall.@rule[0].name='Allow-DHCP-Renew'
firewall.@rule[0].src='wan'
firewall.@rule[0].proto='udp'
firewall.@rule[0].dest_port='68'
firewall.@rule[0].target='ACCEPT'
firewall.@rule[1]=rule
firewall.@rule[1].name='Allow-Ping'
firewall.@rule[1].src='wan'
firewall.@rule[1].proto='icmp'
firewall.@rule[1].target='ACCEPT'
firewall.@rule[3]=rule
firewall.@rule[3].name='Allow-DHCPv6'
firewall.@rule[3].src='wan'
firewall.@rule[3].proto='udp'
firewall.@rule[3].dest_port='546'
firewall.@rule[3].family='ipv6'
firewall.@rule[3].target='ACCEPT'
firewall.@rule[7]=rule
firewall.@rule[7].name='Allow-IPSec-ESP'
firewall.@rule[7].src='wan'
firewall.@rule[7].dest='lan'
firewall.@rule[7].proto='esp'
firewall.@rule[7].target='ACCEPT'
firewall.@rule[8]=rule
firewall.@rule[8].name='Allow-ISAKMP'
firewall.@rule[8].src='wan'
firewall.@rule[8].dest='lan'
firewall.@rule[8].dest_port='500'
firewall.@rule[8].proto='udp'
firewall.@rule[8].target='ACCEPT'
`

func section(kind, name string, opts ...string) string {
	out := "firewall." + name + "=" + kind + "\n"
	for _, o := range opts {
		k, v, _ := strings.Cut(o, "=")
		out += "firewall." + name + "." + k + "='" + v + "'\n"
	}
	return out
}

func TestFirewallOpenPorts(t *testing.T) {
	for name, tc := range map[string]struct {
		conf string
		want []OpenPort
	}{
		"stock configuration": {firewallStock, []OpenPort{}},
		"port forward": {
			section("redirect", "a", "name=Web", "proto=tcp udp", "src=wan", "src_dport=443", "dest=lan", "dest_ip=192.0.2.10", "dest_port=443"),
			[]OpenPort{{Kind: "forward", Name: "Web", Proto: "tcp/udp", Ports: "443", Dest: "192.0.2.10"}},
		},
		"forward to another port, no protocol": {
			section("redirect", "a", "src=wan", "src_dport=8000:8010", "dest_ip=192.0.2.10", "dest_port=80", "target=DNAT"),
			[]OpenPort{{Kind: "forward", Proto: "tcp/udp", Ports: "8000-8010", Dest: "192.0.2.10", DestPort: "80"}},
		},
		"every port to one device": {
			section("redirect", "a", "name=DMZ", "proto=all", "src=wan", "dest_ip=192.0.2.10"),
			[]OpenPort{{Kind: "forward", Name: "DMZ", Proto: "all", Dest: "192.0.2.10"}},
		},
		"disabled, SNAT and LAN redirects": {
			section("redirect", "a", "src=wan", "src_dport=1", "dest_ip=192.0.2.10", "enabled=0") +
				section("redirect", "b", "src=wan", "src_dport=2", "target=SNAT") +
				section("redirect", "c", "src=lan", "src_dport=53", "dest_ip=192.0.2.1") +
				section("redirect", "d", "src=wgserver", "src_dport=53", "dest_ip=192.0.2.1"),
			[]OpenPort{},
		},
		"the same router port from two panels": {
			section("rule", "a", "name=Allow-WireGuard", "src=wan", "proto=udp", "dest_port=51820", "target=ACCEPT", "family=ipv4") +
				section("rule", "b", "name=Other", "src=wan", "proto=udp", "dest_port=51820", "target=ACCEPT"),
			[]OpenPort{{Kind: "router", Name: "Allow-WireGuard", Proto: "udp", Ports: "51820"}},
		},
		"several ports as a list": {
			"firewall.a=rule\nfirewall.a.src='wan'\nfirewall.a.proto='tcp'\nfirewall.a.dest_port='22' '443'\nfirewall.a.target='ACCEPT'\n",
			[]OpenPort{{Kind: "router", Proto: "tcp", Ports: "22,443"}},
		},
		"only private sources": {
			section("rule", "a", "src=wan", "src_ip=192.168.1.0/24", "target=ACCEPT"),
			[]OpenPort{},
		},
		"limited to a public source": {
			section("rule", "a", "src=wan", "proto=tcp", "dest_port=22", "src_ip=203.0.113.7", "target=ACCEPT"),
			[]OpenPort{{Kind: "router", Proto: "tcp", Ports: "22", Source: "203.0.113.7"}},
		},
		"forward rules open IPv6 only": {
			section("rule", "a", "src=wan", "dest=lan", "proto=tcp", "dest_port=80", "dest_ip=192.0.2.10", "target=ACCEPT") +
				section("rule", "b", "src=wan", "dest=lan", "proto=tcp", "dest_port=81", "family=ipv4", "target=ACCEPT") +
				section("rule", "c", "src=wan", "dest=lan", "proto=tcp", "dest_port=82", "dest_ip=2001:db8::5", "target=ACCEPT") +
				section("rule", "d", "src=wan", "dest=lan", "proto=tcp", "dest_port=83", "family=ipv6", "target=ACCEPT"),
			[]OpenPort{
				{Kind: "network", Proto: "tcp", Ports: "82", Dest: "2001:db8::5"},
				{Kind: "network", Proto: "tcp", Ports: "83", Dest: "lan"},
			},
		},
		"any zone includes the Internet": {
			section("rule", "a", "src=*", "proto=tcp", "dest_port=22", "target=ACCEPT"),
			[]OpenPort{{Kind: "router", Proto: "tcp", Ports: "22"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := ParseFirewallOpenPorts(firewallZones+tc.conf, []string{"wan"})
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestFirewallWanZones(t *testing.T) {
	// A zone with another name counts when it carries the uplink.
	conf := section("zone", "z", "name=fiber", "network=isp", "masq=1", "input=REJECT") +
		section("rule", "a", "src=fiber", "proto=tcp", "dest_port=22", "target=ACCEPT")
	if got := ParseFirewallOpenPorts(conf, []string{"isp"}); len(got) != 1 {
		t.Fatalf("uplink zone not recognised: %+v", got)
	}
	if got := ParseFirewallOpenPorts(conf, nil); len(got) != 0 {
		t.Fatalf("zone without uplink taken as Internet: %+v", got)
	}
	// An uplink through lan must not turn the LAN into the Internet.
	lan := section("zone", "z", "name=lan", "network=lan", "input=ACCEPT", "masq=1")
	if got := ParseFirewallOpenPorts(lan, []string{"lan"}); len(got) != 0 {
		t.Fatalf("LAN taken as Internet: %+v", got)
	}
	// A WAN zone that accepts everything leaves the whole router open.
	open := section("zone", "z", "name=wan", "network=wan", "input=ACCEPT")
	want := []OpenPort{{Kind: "router", Name: "wan", Proto: "all"}}
	if got := ParseFirewallOpenPorts(open, nil); !reflect.DeepEqual(got, want) {
		t.Fatalf("open zone = %+v", got)
	}
}

func TestParseUpnpLeases(t *testing.T) {
	got := ParseUpnpLeases("TCP:34000:192.0.2.20:34000:0:libtorrent: a\nUDP:9308:192.0.2.21:9305:1767340000:PS5\n\nbroken\nTCP:1:nope:1:0:x\n")
	want := []OpenPort{
		{Kind: "upnp", Name: "libtorrent: a", Proto: "tcp", Ports: "34000", Dest: "192.0.2.20"},
		{Kind: "upnp", Name: "PS5", Proto: "udp", Ports: "9308", Dest: "192.0.2.21", DestPort: "9305"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

// Without an uplink (an access point) or without an answer there is no
// section: an empty list would claim that nothing is open.
func TestProbeOpenPortsSection(t *testing.T) {
	outs := map[string]string{CmdUciFirewall: firewallZones}
	p := NewProber(&recordingRunner{outs: outs}, Options{})
	if got := p.probeOpenPorts(context.Background(), nil); got != nil {
		t.Fatalf("section without an uplink: %+v", got)
	}
	p.lastWan = &WanInfo{Device: "eth1"}
	if got := p.probeOpenPorts(context.Background(), nil); got == nil || len(got.Items) != 0 {
		t.Fatalf("closed router = %+v, want an empty list", got)
	}
	p.lastWan = &WanInfo{Device: "br-lan"}
	if got := p.probeOpenPorts(context.Background(), []NetIface{{Name: "lan", Devices: []string{"br-lan"}}}); got != nil {
		t.Fatalf("section on an access point: %+v", got)
	}
	outs[CmdUciFirewall] = ""
	if got := p.probeOpenPorts(context.Background(), nil); got != nil {
		t.Fatalf("section without an answer: %+v", got)
	}
}
