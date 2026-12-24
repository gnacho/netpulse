package snmp

import (
	"net"
	"testing"
	"time"

	"github.com/gosnmp/gosnmp"
)

// fakeAgent escucha en loopback y contesta solo a los tipos de petición dados.
func fakeAgent(t *testing.T, answers ...gosnmp.PDUType) *gosnmp.GoSNMP {
	t.Helper()
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	go func() {
		b := make([]byte, 4096)
		dec := &gosnmp.GoSNMP{Version: gosnmp.Version2c}
		for {
			n, from, err := c.ReadFrom(b)
			if err != nil {
				return
			}
			req, err := dec.SnmpDecodePacket(b[:n])
			if err != nil {
				continue
			}
			for _, a := range answers {
				if a != req.PDUType {
					continue
				}
				resp := &gosnmp.SnmpPacket{
					Version: gosnmp.Version2c, Community: req.Community, PDUType: gosnmp.GetResponse, RequestID: req.RequestID,
					Variables: []gosnmp.SnmpPDU{{Name: OidIfIndex + ".1", Type: gosnmp.Integer, Value: 1}},
				}
				if out, err := resp.MarshalMsg(); err == nil {
					_, _ = c.WriteTo(out, from)
				}
			}
		}
	}()
	s, err := NewSession(Config{Host: "127.0.0.1", Port: c.LocalAddr().(*net.UDPAddr).Port})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { CloseSession(s) })
	return s
}

// #2546: con un equipo mudo, la tabla de interfaces costaba 240 s.
func TestProbeSilentUnit(t *testing.T) {
	old := probeTimeout
	probeTimeout = 50 * time.Millisecond
	t.Cleanup(func() { probeTimeout = old })
	s := fakeAgent(t)
	start := time.Now()
	if err := Probe(s); err == nil {
		t.Fatal("un equipo mudo no puede dar por buena la prueba")
	}
	if ports, _ := PollIfTable(s); len(ports) != 0 {
		t.Fatalf("puertos inventados: %+v", ports)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("un equipo mudo ha costado %v", d)
	}
}

// Un agente que descarta el grupo system pero sirve interfaces sigue valiendo,
// y la sesión conserva su espera normal.
func TestProbePartialUnit(t *testing.T) {
	old := probeTimeout
	probeTimeout = 200 * time.Millisecond
	t.Cleanup(func() { probeTimeout = old })
	for _, a := range []gosnmp.PDUType{gosnmp.GetRequest, gosnmp.GetNextRequest} {
		s := fakeAgent(t, a)
		if err := Probe(s); err != nil {
			t.Fatalf("contesta a %v: %v", a, err)
		}
		if s.Timeout != DefaultTimeout || s.Retries != DefaultRetries {
			t.Fatalf("sesión alterada: %v/%d", s.Timeout, s.Retries)
		}
	}
}
