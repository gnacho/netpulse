// openports.go - what the router lets in from the Internet (#2671).
//
// Read from the router's own configuration, never by scanning: port forwards
// and accept rules of /etc/config/firewall, and the mappings devices asked
// miniupnpd for. It says what is open ON the router. Whether the Internet can
// reach it also depends on the provider and on any router in front.
package probe

import (
	"context"
	"net/netip"
	"strings"
)

const (
	// CmdUciFirewall: the firewall configuration. It stays on the router: the
	// payload only carries the openings found in it.
	CmdUciFirewall = `uci -q show firewall 2>/dev/null || true`
	// CmdUpnpLeases: active UPnP/NAT-PMP mappings. Only with the daemon
	// running: its lease file survives a stop, but the mappings do not.
	CmdUpnpLeases = `pidof miniupnpd >/dev/null 2>&1 && { f=$(uci -q get upnpd.config.upnp_lease_file); cat "${f:-/var/run/miniupnpd.leases}" 2>/dev/null; } || true`
)

// Kinds of opening.
const (
	OpenPortForward = "forward" // port forward to a device
	OpenPortRouter  = "router"  // a service of the router itself
	OpenPortNetwork = "network" // rule letting IPv6 traffic through to a network
	OpenPortUpnp    = "upnp"    // a device asked for it
)

// OpenPorts is nil when the router could not be read or has no Internet
// connection of its own (an access point); an empty list means it was read and nothing is open.
type OpenPorts struct {
	Items []OpenPort `json:"items"`
}

// OpenPort is one opening from the Internet.
type OpenPort struct {
	Kind  string `json:"kind"`
	Name  string `json:"name,omitempty"`
	Proto string `json:"proto"`           // "tcp" | "udp" | "tcp/udp" | "all"
	Ports string `json:"ports,omitempty"` // "443", "5000-5010", "80,443"; empty = all
	// Dest: address of the device, or the zone when the rule names no device.
	Dest     string `json:"dest,omitempty"`
	DestPort string `json:"destPort,omitempty"` // only when it differs from Ports
	// Source: who it is limited to. Empty = anyone.
	Source string `json:"source,omitempty"`
}

// probeOpenPorts needs the uplink of this same round (probeWan).
func (p *Prober) probeOpenPorts(ctx context.Context, ifaces []NetIface) *OpenPorts {
	if p.lastWan == nil {
		return nil
	}
	out := p.runBest(ctx, CmdUciFirewall, 0)
	if out == "" {
		return nil
	}
	var uplinks []string
	for _, i := range ifaces {
		for _, d := range i.Devices {
			if d == p.lastWan.Device || d == p.lastWan.Port {
				uplinks = append(uplinks, i.Name)
				break
			}
		}
	}
	if uplinkIsLan(out, uplinks) {
		return nil
	}
	items := ParseFirewallOpenPorts(out, uplinks)
	items = append(items, ParseUpnpLeases(p.runBest(ctx, CmdUpnpLeases, 0))...)
	return &OpenPorts{Items: items}
}

// uplinkIsLan: an access point reaches the Internet through its LAN. Its WAN
// zone, and any rule left from when it was the main router, lead nowhere.
func uplinkIsLan(out string, uplinks []string) bool {
	sections, order := uciSections(out, "firewall")
	for _, name := range order {
		s := sections[name]
		if s["@type"] != "zone" || s["masq"] == "1" || isWanZone(s, uplinks) {
			continue
		}
		for _, n := range splitUciList(s["network"]) {
			for _, u := range uplinks {
				if n == u {
					return true
				}
			}
		}
	}
	return false
}

// ParseFirewallOpenPorts reads `uci show firewall`. uplinks are the logical
// interfaces that carry the Internet connection right now.
func ParseFirewallOpenPorts(out string, uplinks []string) []OpenPort {
	sections, order := uciSections(out, "firewall")
	wan := map[string]bool{"*": true}
	items := []OpenPort{}
	for _, name := range order {
		s := sections[name]
		if s["@type"] != "zone" || !isWanZone(s, uplinks) {
			continue
		}
		wan[s["name"]] = true
		if strings.EqualFold(s["input"], "ACCEPT") && s["enabled"] != "0" {
			items = append(items, OpenPort{Kind: OpenPortRouter, Name: uciText(s["name"]), Proto: "all"})
		}
	}
	seen := map[OpenPort]bool{}
	for _, name := range order {
		s := sections[name]
		if !wan[s["src"]] || s["enabled"] == "0" {
			continue
		}
		proto := openProto(s["proto"])
		source, reachable := openSource(s)
		if proto == "" || !reachable {
			continue
		}
		it := OpenPort{Name: uciText(s["name"]), Proto: proto, Source: source}
		switch s["@type"] {
		case "redirect":
			if t := s["target"]; t != "" && !strings.EqualFold(t, "DNAT") {
				continue
			}
			it.Kind, it.Ports, it.Dest = OpenPortForward, openPortList(s["src_dport"]), s["dest_ip"]
			if it.Dest == "" {
				it.Kind = OpenPortRouter
			}
			if d := openPortList(s["dest_port"]); d != it.Ports {
				it.DestPort = d
			}
		case "rule":
			if !strings.EqualFold(s["target"], "ACCEPT") || isStockRule(s) {
				continue
			}
			it.Kind, it.Ports = OpenPortRouter, openPortList(s["dest_port"])
			if dest := s["dest"]; dest != "" {
				// IPv4 devices sit behind NAT: without a port forward an
				// accept rule does not open them. IPv6 ones it does.
				ips := splitUciList(s["dest_ip"])
				if strings.EqualFold(s["family"], "ipv4") || (len(ips) > 0 && !anyIPv6(ips)) {
					continue
				}
				it.Kind, it.Dest = OpenPortNetwork, strings.Join(ips, ",")
				if it.Dest == "" {
					it.Dest = dest
				}
			}
		default:
			continue
		}
		// The same opening written twice (two panels configuring the same
		// VPN, say) is one opening.
		key := it
		key.Name = ""
		if !seen[key] {
			seen[key] = true
			items = append(items, it)
		}
	}
	return items
}

// isWanZone: masquerading alone does not make a zone the Internet one, VPN
// servers masquerade too.
func isWanZone(s uciSection, uplinks []string) bool {
	if strings.HasPrefix(s["name"], "wan") {
		return true
	}
	for _, n := range splitUciList(s["network"]) {
		if strings.HasPrefix(n, "wan") || strings.HasPrefix(n, "wwan") {
			return true
		}
		for _, u := range uplinks {
			if n == u && n != "lan" && s["masq"] == "1" {
				return true
			}
		}
	}
	return false
}

// isStockRule: rules every OpenWrt ships with that do name a port. The rest of
// the stock ones are ICMP, IGMP or ESP and never get here.
func isStockRule(s uciSection) bool {
	switch s["dest_port"] {
	case "68":
		return s["name"] == "Allow-DHCP-Renew"
	case "546":
		return s["name"] == "Allow-DHCPv6"
	case "500":
		return s["name"] == "Allow-ISAKMP"
	}
	return false
}

// openProto: "" when the rule has nothing to do with ports. fw3 and fw4 take a
// missing protocol as TCP and UDP.
func openProto(raw string) string {
	var tcp, udp bool
	fields := splitUciList(raw)
	if len(fields) == 0 {
		tcp, udp = true, true
	}
	for _, f := range fields {
		switch strings.ToLower(f) {
		case "all", "any", "*", "0":
			return "all"
		case "tcpudp":
			tcp, udp = true, true
		case "tcp", "6":
			tcp = true
		case "udp", "17":
			udp = true
		}
	}
	switch {
	case tcp && udp:
		return "tcp/udp"
	case tcp:
		return "tcp"
	case udp:
		return "udp"
	}
	return ""
}

// openSource returns who the rule is limited to. reachable is false when it
// only admits private addresses: nobody on the Internet has one.
func openSource(s uciSection) (source string, reachable bool) {
	ips := splitUciList(s["src_ip"])
	var public []string
	for _, ip := range ips {
		if !isPrivatePrefix(ip) {
			public = append(public, ip)
		}
	}
	if len(ips) > 0 && len(public) == 0 {
		return "", false
	}
	if set := s["ipset"]; set != "" {
		public = append(public, uciText(set))
	}
	return strings.Join(public, ","), true
}

func isPrivatePrefix(raw string) bool {
	host, _, _ := strings.Cut(raw, "/")
	a, err := netip.ParseAddr(host)
	return err == nil && (a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLoopback())
}

func anyIPv6(ips []string) bool {
	for _, ip := range ips {
		if strings.Contains(ip, ":") {
			return true
		}
	}
	return false
}

func openPortList(raw string) string {
	return strings.ReplaceAll(strings.Join(splitUciList(raw), ","), ":", "-")
}

// uciText undoes the quoting of an apostrophe in `uci show`.
func uciText(s string) string { return strings.ReplaceAll(s, `'\''`, `'`) }

// ParseUpnpLeases reads the lease file of miniupnpd, one mapping per line:
// PROTO:external port:address:internal port:expiry:description.
func ParseUpnpLeases(out string) []OpenPort {
	var items []OpenPort
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(strings.TrimSpace(line), ":", 6)
		if len(f) < 5 {
			continue
		}
		proto := openProto(f[0])
		if _, err := netip.ParseAddr(f[2]); err != nil || proto == "" || f[1] == "" {
			continue
		}
		it := OpenPort{Kind: OpenPortUpnp, Proto: proto, Ports: f[1], Dest: f[2]}
		if f[3] != f[1] {
			it.DestPort = f[3]
		}
		if len(f) == 6 {
			it.Name = f[5]
		}
		items = append(items, it)
	}
	return items
}
