package probe

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"net"
	"net/netip"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// DNS probes (#2576): one query per resolver in each round, to tell a line
// that is down from a line that works with a DNS that does not answer. They
// are a separate reading: nothing here counts for Failed or Line.
const (
	// InternetMaxResolvers bounds what a server can ask for.
	InternetMaxResolvers = 2
	internetDNSTimeout   = 2 * time.Second
)

// What came out of a DNS query. NXDOMAIN is an answer: the resolver works.
const (
	DNSAnswered = "answered"
	DNSTimeout  = "timeout"
	DNSServFail = "servfail"
	DNSRefused  = "refused"
	// DNSOther: another error code, nobody listening on the port, or packets
	// that are not an answer to the query.
	DNSOther = "other"
)

// InternetDNS is one resolver in a round. LatencyMs is only set when it
// answered: a quick SERVFAIL is not a fast resolver.
type InternetDNS struct {
	Resolver  string   `json:"resolver"`
	Status    string   `json:"status"`
	LatencyMs *float64 `json:"latencyMs,omitempty"`
}

// ValidInternetResolver accepts plain unicast addresses. Private ones are the
// usual case (the router itself, an AdGuard Home or a Pi-hole), and loopback is
// fine too: the query leaves from the main router, whose own resolver often
// listens there.
func ValidInternetResolver(s string) bool {
	a, err := netip.ParseAddr(s)
	if err != nil || a.Zone() != "" {
		return false
	}
	a = a.Unmap()
	return !a.IsUnspecified() && !a.IsMulticast() && !a.IsLinkLocalUnicast() &&
		a != netip.AddrFrom4([4]byte{255, 255, 255, 255})
}

// dnsQuestion asks for the name servers of the root. Every resolver has to know
// them, no third party's domain is involved, and it is not made-up traffic for
// the root servers. The price is that it can come from the resolver's cache:
// the latency is the way to the resolver plus its own work, and one that has
// lost its upstream may keep answering until the entry expires (the record
// lives for up to 6 days). dnsmasq does not cache this type by default, so it
// forwards every query.
var dnsQuestion = dnsmessage.Question{
	Name:  dnsmessage.MustNewName("."),
	Type:  dnsmessage.TypeNS,
	Class: dnsmessage.ClassINET,
}

func probeResolver(ctx context.Context, resolver string) InternetDNS {
	res := InternetDNS{Resolver: resolver}
	res.Status, res.LatencyMs = queryResolver(ctx, net.JoinHostPort(resolver, "53"), internetDNSTimeout)
	return res
}

// queryResolver sends one query, with no retry, and waits for its answer.
func queryResolver(ctx context.Context, addr string, timeout time.Duration) (string, *float64) {
	var raw [2]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return DNSOther, nil
	}
	id := binary.BigEndian.Uint16(raw[:])
	query, err := (&dnsmessage.Message{
		Header:    dnsmessage.Header{ID: id, RecursionDesired: true},
		Questions: []dnsmessage.Question{dnsQuestion},
	}).Pack()
	if err != nil {
		return DNSOther, nil
	}
	// A connected socket: the kernel drops what comes from anyone else.
	conn, err := (&net.Dialer{Timeout: timeout}).DialContext(ctx, "udp", addr)
	if err != nil {
		return DNSOther, nil
	}
	defer conn.Close()
	start := time.Now()
	_ = conn.SetDeadline(start.Add(timeout))
	if _, err := conn.Write(query); err != nil {
		return DNSOther, nil
	}
	// A packet that does not match is skipped, not believed: the real answer
	// may still be on its way.
	silence := DNSTimeout
	buf := make([]byte, 4096)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				return silence, nil
			}
			return DNSOther, nil // port unreachable, for one
		}
		took := float64(time.Since(start).Microseconds()) / 1000
		code, ok := dnsAnswerCode(buf[:n], id)
		if !ok {
			silence = DNSOther
			continue
		}
		switch code {
		case dnsmessage.RCodeSuccess, dnsmessage.RCodeNameError:
			return DNSAnswered, &took
		case dnsmessage.RCodeServerFailure:
			return DNSServFail, nil
		case dnsmessage.RCodeRefused:
			return DNSRefused, nil
		}
		return DNSOther, nil
	}
}

// dnsAnswerCode reads the result of an answer to our query. The records are not
// looked at, so an answer with the TC bit is as good as a whole one. ok is
// false when the packet is something else.
func dnsAnswerCode(packet []byte, id uint16) (code dnsmessage.RCode, ok bool) {
	var p dnsmessage.Parser
	h, err := p.Start(packet)
	if err != nil || !h.Response || h.ID != id || h.OpCode != 0 {
		return 0, false
	}
	q, err := p.AllQuestions()
	if err != nil || len(q) != 1 || q[0] != dnsQuestion {
		return 0, false
	}
	return h.RCode, true
}
