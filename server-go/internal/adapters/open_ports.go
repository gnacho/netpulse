// open_ports.go - what each router lets in from the Internet (#2671).
package adapters

import (
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/alerts"
)

const (
	maxOpenPorts      = 200
	maxOpenPortString = 128
	openPortsSeenKey  = "open_ports_seen:"
)

// capOpenPorts bounds what an agent sends before it is stored or served. It
// copies: other goroutines read the payload.
func capOpenPorts(in *OpenPortsInfo) *OpenPortsInfo {
	if in == nil {
		return nil
	}
	out := &OpenPortsInfo{Items: []probe.OpenPort{}}
	for _, it := range in.Items {
		if len(out.Items) == maxOpenPorts {
			break
		}
		for _, s := range []*string{&it.Kind, &it.Name, &it.Proto, &it.Ports, &it.Dest, &it.DestPort, &it.Source} {
			if r := []rune(*s); len(r) > maxOpenPortString {
				*s = string(r[:maxOpenPortString])
			}
		}
		out.Items = append(out.Items, it)
	}
	return out
}

// openPortKey identifies an opening. The name is not part of it: renaming a
// rule opens nothing. UPnP counts once per device, because games and download
// clients ask for a different port every time.
func openPortKey(it probe.OpenPort) string {
	if it.Kind == probe.OpenPortUpnp {
		return it.Kind + "|" + it.Dest
	}
	return strings.Join([]string{it.Kind, it.Proto, it.Ports, it.Dest, it.DestPort, it.Source}, "|")
}

// trackOpenPorts alerts about openings that were not there before. The first
// reading of a unit is its baseline and is kept in the database, so neither an
// upgrade nor a restart announces what was already open, and something opened
// while the server was down is still announced. Must be called with l.mu held.
func (l *Live) trackOpenPorts(cfg RouterConfig, p *routerPolled, now time.Time) {
	if p == nil || p.openPorts == nil {
		return
	}
	seen, known := l.openPortsSeen[cfg.ID]
	if !known {
		seen, known = l.loadOpenPortsSeen(cfg.ID)
	}
	current := make(map[string]bool, len(p.openPorts.Items))
	var fresh []probe.OpenPort
	for _, it := range p.openPorts.Items {
		key := openPortKey(it)
		if !seen[key] && !current[key] {
			fresh = append(fresh, it)
		}
		current[key] = true
	}
	// A rule that is removed and comes back is news again. A device that used
	// UPnP is remembered: its mappings come and go all day.
	for key := range seen {
		if strings.HasPrefix(key, probe.OpenPortUpnp+"|") {
			current[key] = true
		}
	}
	if !known || len(fresh) > 0 || len(current) != len(seen) {
		l.saveOpenPortsSeen(cfg.ID, current)
	}
	l.openPortsSeen[cfg.ID] = current
	if !known {
		return
	}
	for i, it := range fresh {
		l.emitOpenPort(cfg, p, it, i, now)
	}
}

func (l *Live) loadOpenPortsSeen(routerID string) (map[string]bool, bool) {
	if l.db == nil {
		return nil, false
	}
	var raw string
	var keys []string
	if err := l.db.QueryRow("SELECT value FROM kv WHERE key = ?", openPortsSeenKey+routerID).Scan(&raw); err != nil {
		return nil, false
	}
	if err := json.Unmarshal([]byte(raw), &keys); err != nil {
		return nil, false
	}
	seen := make(map[string]bool, len(keys))
	for _, k := range keys {
		seen[k] = true
	}
	return seen, true
}

func (l *Live) saveOpenPortsSeen(routerID string, seen map[string]bool) {
	if l.db == nil {
		return
	}
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	raw, _ := json.Marshal(keys)
	if _, err := l.db.Exec("INSERT INTO kv (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		openPortsSeenKey+routerID, string(raw)); err != nil {
		log.Printf("[netpulse] open ports of %s: could not save: %v", routerID, err)
	}
}

func (l *Live) emitOpenPort(cfg RouterConfig, p *routerPolled, it probe.OpenPort, n int, now time.Time) {
	name := cfg.Name
	if name == "" {
		name = cfg.Host
	}
	ports := it.Ports
	if ports == "" {
		ports = "1-65535"
	}
	port := ports
	if it.Proto != "all" {
		port = strings.ToUpper(it.Proto) + " " + ports
	}
	target := openPortTarget(p, it.Dest)
	ev := AlertEvent{
		ID: fmt.Sprintf("alert-open-port-%s-%d-%d", cfg.ID, now.UnixMilli(), n),
		// The internet category only lets urgent events through by default.
		Category: alerts.CatInternet, Urgent: true, Severity: "warn",
		Title:       "New port open to the Internet: " + port,
		Description: fmt.Sprintf("%s now lets %s in from the Internet, to %s", name, port, target),
		Type:        alerts.HintOpenPort,
		Vars:        map[string]string{"router": name, "port": port, "target": target},
		Time:        "just now", RouterID: cfg.ID,
	}
	switch it.Kind {
	case probe.OpenPortRouter:
		ev.Type = alerts.HintOpenPortRouter
		ev.Description = fmt.Sprintf("%s now accepts %s from the Internet on the router itself", name, port)
		delete(ev.Vars, "target")
	case probe.OpenPortUpnp:
		ev.Type = alerts.HintOpenPortUpnp
		ev.Title = target + " opened a port to the Internet"
		ev.Description = fmt.Sprintf("It asked %s for %s over UPnP", name, port)
	}
	ev.Hint = alerts.HintFor(ev.Type)
	l.engine.Emit(ev)
}

// openPortTarget names the device behind an address when the router knows it.
func openPortTarget(p *routerPolled, dest string) string {
	for _, r := range p.reservations {
		if r.IP == dest && r.Name != "" {
			return r.Name + " (" + dest + ")"
		}
	}
	for _, r := range p.leases {
		if r.IP == dest && r.Hostname != "" && r.Hostname != "*" {
			return r.Hostname + " (" + dest + ")"
		}
	}
	return dest
}

func demoOpenPorts() *OpenPortsInfo {
	return &OpenPortsInfo{Items: []probe.OpenPort{
		{Kind: probe.OpenPortForward, Name: "Web", Proto: "tcp", Ports: "443", Dest: "192.168.8.10"},
		{Kind: probe.OpenPortRouter, Name: "WireGuard", Proto: "udp", Ports: "51820"},
		{Kind: probe.OpenPortUpnp, Name: "PS5", Proto: "udp", Ports: "9308", Dest: "192.168.8.31"},
	}}
}
