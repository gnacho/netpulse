// store_test.go — consultas del agregado DNS (#2078).
package dnsactivity

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/adapters"
	"github.com/gnacho/netpulse/server-go/internal/logonce"
)

func TestTopForMACAggregatesAndOrders(t *testing.T) {
	d := testDB(t)
	st := NewStore(d)
	ctx := context.Background()
	hour := time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)
	m1 := macaddr.MustParse("AA:BB:CC:DD:EE:01")
	m2 := macaddr.MustParse("AA:BB:CC:DD:EE:02")

	if err := st.Apply(ctx,
		[]Bucket{
			{MAC: m1, Domain: "a.example", Hour: hour, Queries: 5, Blocked: 1, FirstSeen: hour, LastSeen: hour.Add(time.Minute)},
			{MAC: m1, Domain: "b.example", Hour: hour, Queries: 9, Blocked: 0, FirstSeen: hour, LastSeen: hour},
			{MAC: m2, Domain: "c.example", Hour: hour, Queries: 50, Blocked: 0, FirstSeen: hour, LastSeen: hour},
		},
		nil); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	from := hour.Add(-time.Hour)
	to := hour.Add(2 * time.Hour)
	top, err := st.TopForMAC(ctx, macaddr.MustParse("aa:bb:cc:dd:ee:01"), from, to, 10)
	if err != nil {
		t.Fatalf("TopForMAC: %v", err)
	}
	if len(top) != 2 {
		t.Fatalf("len = %d, want 2", len(top))
	}
	if top[0].Domain != "b.example" || top[0].Queries != 9 {
		t.Errorf("primero = %+v, want b.example con 9", top[0])
	}
	if top[1].Domain != "a.example" || top[1].Blocked != 1 {
		t.Errorf("segundo = %+v", top[1])
	}

	q, b, err := st.TotalsForMAC(ctx, macaddr.MustParse("aa:bb:cc:dd:ee:01"), from, to)
	if err != nil {
		t.Fatal(err)
	}
	if q != 14 || b != 1 {
		t.Errorf("totales = %d/%d, want 14/1", q, b)
	}
}

func TestTopUsesWindow(t *testing.T) {
	d := testDB(t)
	st := NewStore(d)
	ctx := context.Background()
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	m1 := macaddr.MustParse("AA:BB:CC:DD:EE:01")

	if err := st.Apply(ctx, []Bucket{
		{MAC: m1, Domain: "old.example", Hour: now.Add(-30 * time.Hour), Queries: 99, FirstSeen: now, LastSeen: now},
		{MAC: m1, Domain: "new.example", Hour: now.Add(-time.Hour), Queries: 3, FirstSeen: now, LastSeen: now},
	}, nil); err != nil {
		t.Fatal(err)
	}

	top, err := st.TopAll(ctx, now.Add(-24*time.Hour), now, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 1 || top[0].Domain != "new.example" {
		t.Errorf("top = %+v, la ventana de 24h no debe incluir 30h atrás", top)
	}
}

func TestNewDomains(t *testing.T) {
	d := testDB(t)
	st := NewStore(d)
	ctx := context.Background()
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	m1 := macaddr.MustParse("AA:BB:CC:DD:EE:01")
	m2 := macaddr.MustParse("AA:BB:CC:DD:EE:02")
	m3 := macaddr.MustParse("AA:BB:CC:DD:EE:03")

	if err := st.Apply(ctx, nil, []FirstSeen{
		{Domain: "new.example", MAC: m1, FirstSeenMS: now.Add(-time.Minute).UnixMilli()},
		{Domain: "old.example", MAC: m2, FirstSeenMS: now.Add(-72 * time.Hour).UnixMilli()},
	}); err != nil {
		t.Fatal(err)
	}
	// Repetir no debe duplicar ni mover la fecha.
	if err := st.Apply(ctx, nil, []FirstSeen{
		{Domain: "new.example", MAC: m3, FirstSeenMS: now.UnixMilli()},
	}); err != nil {
		t.Fatal(err)
	}

	got, err := st.NewDomains(ctx, now.Add(-24*time.Hour), now, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Domain != "new.example" || got[0].MAC != m1 {
		t.Errorf("new domains = %+v", got)
	}
}

func TestApplyIsAdditive(t *testing.T) {
	d := testDB(t)
	st := NewStore(d)
	ctx := context.Background()
	hour := time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)
	m1 := macaddr.MustParse("AA:BB:CC:DD:EE:01")
	b := Bucket{MAC: m1, Domain: "a.example", Hour: hour, Queries: 2, Blocked: 1,
		FirstSeen: hour.Add(time.Minute), LastSeen: hour.Add(2 * time.Minute)}

	if err := st.Apply(ctx, []Bucket{b}, nil); err != nil {
		t.Fatal(err)
	}
	b.Queries = 3
	b.Blocked = 0
	b.FirstSeen = hour
	b.LastSeen = hour.Add(5 * time.Minute)
	if err := st.Apply(ctx, []Bucket{b}, nil); err != nil {
		t.Fatal(err)
	}

	var queries, blocked, first, last int64
	if err := d.QueryRow(`SELECT queries, blocked, first_seen, last_seen FROM dns_activity
		WHERE mac='AA:BB:CC:DD:EE:01' AND domain='a.example'`).Scan(&queries, &blocked, &first, &last); err != nil {
		t.Fatal(err)
	}
	if queries != 5 || blocked != 1 {
		t.Errorf("queries/blocked = %d/%d, want 5/1", queries, blocked)
	}
	if first != hour.UnixMilli() || last != hour.Add(5*time.Minute).UnixMilli() {
		t.Errorf("first/last = %d/%d", first, last)
	}
}

func TestResolveMACsCanonicalizes(t *testing.T) {
	d := testDB(t)
	m1 := macaddr.MustParse("02:00:00:00:00:01")
	if _, err := d.Exec(`INSERT INTO device_seen (mac, first_seen, last_seen, ip) VALUES
		('02:00:00:00:00:01', 0, 0, ' 192.0.2.42 ')`); err != nil {
		t.Fatal(err)
	}
	macs, err := resolveMACs(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	if macs["192.0.2.42"] != m1 {
		t.Errorf("mapa = %+v", macs)
	}
}

// TestResolveMACsNormalizesAndSkipsInvalidRows comprueba que resolveMACs
// normaliza las MACs de device_seen a forma canónica (para que TopForMAC y
// TotalsForMAC las encuentren), descarta filas con MAC no válida y evita que
// una fila vacía pise una atribución válida de la misma IP.
func TestResolveMACsNormalizesAndSkipsInvalidRows(t *testing.T) {
	d := testDB(t)
	st := NewStore(d)
	ctx := context.Background()
	mAA := macaddr.MustParse("02:00:00:00:00:AA")
	mBB := macaddr.MustParse("02:00:00:00:00:BB")

	if _, err := d.Exec(`INSERT INTO device_seen (mac, first_seen, last_seen, ip) VALUES
		('02:00:00:00:00:aa', 0, 0, '192.0.2.10'),
		('no-es-mac', 0, 0, '192.0.2.11'),
		('02:00:00:00:00:bb', 0, 0, '192.0.2.12'),
		('', 0, 0, '192.0.2.12')`); err != nil {
		t.Fatalf("sembrar device_seen: %v", err)
	}

	macs, err := resolveMACs(ctx, d)
	if err != nil {
		t.Fatalf("resolveMACs: %v", err)
	}

	t.Run("fila en minúsculas se canonicaliza para que TotalsForMAC la encuentre", func(t *testing.T) {
		if macs["192.0.2.10"] != mAA {
			t.Errorf("resolveMACs[192.0.2.10] = %q, esperaba 02:00:00:00:00:AA", macs["192.0.2.10"])
		}
		now := time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)
		buckets, firsts := aggregate([]adapters.DNSQuery{
			{Time: now, ClientIP: "192.0.2.10", Domain: "service.example"},
		}, macs)
		if err := st.Apply(ctx, buckets, firsts); err != nil {
			t.Fatalf("Apply: %v", err)
		}
		q, _, err := st.TotalsForMAC(ctx, mAA, now.Add(-time.Hour), now.Add(time.Hour))
		if err != nil {
			t.Fatalf("TotalsForMAC: %v", err)
		}
		if q != 1 {
			t.Fatalf("TotalsForMAC devolvió %d consultas para 02:00:00:00:00:AA, esperaba 1", q)
		}
	})

	t.Run("fila corrupta no-MAC se descarta", func(t *testing.T) {
		if got, ok := macs["192.0.2.11"]; ok {
			t.Fatalf("la fila corrupta no debía atribuirse: obtuve %q", got)
		}
	})

	t.Run("fila con MAC vacía no pisa una MAC válida de la misma IP", func(t *testing.T) {
		if got := macs["192.0.2.12"]; got != mBB {
			t.Fatalf("resolveMACs[192.0.2.12] = %q, esperaba 02:00:00:00:00:BB", got)
		}
	})
}

// TestResolveMACsWarnsOncePerInvalidMAC comprueba que una fila de device_seen
// con MAC no vacía que no normaliza se descarta y se avisa una sola vez por
// valor entre ticks; una fila con MAC vacía se descarta en silencio.
func TestResolveMACsWarnsOncePerInvalidMAC(t *testing.T) {
	var lines []string
	old := macWarn
	macWarn = logonce.NewWithLogf("[netpulse:dnsactivity] ", func(f string, a ...any) {
		lines = append(lines, fmt.Sprintf(f, a...))
	})
	t.Cleanup(func() { macWarn = old })

	d := testDB(t)
	if _, err := d.Exec(`INSERT INTO device_seen (mac, first_seen, last_seen, ip) VALUES
		('no-es-mac', 0, 0, '192.0.2.20'),
		('', 0, 0, '192.0.2.21'),
		('02:00:00:00:00:01', 0, 0, '192.0.2.22')`); err != nil {
		t.Fatalf("sembrar device_seen: %v", err)
	}

	ctx := context.Background()
	var macs map[string]macaddr.MAC
	for i := 0; i < 3; i++ {
		var err error
		macs, err = resolveMACs(ctx, d)
		if err != nil {
			t.Fatalf("resolveMACs %d: %v", i, err)
		}
	}

	if len(lines) != 1 || !strings.HasPrefix(lines[0], "[netpulse:dnsactivity] ") ||
		!strings.Contains(lines[0], `"no-es-mac"`) {
		t.Fatalf("avisos = %q, esperaba uno solo con prefijo y valor crudo", lines)
	}
	if macs["192.0.2.22"] != macaddr.MustParse("02:00:00:00:00:01") {
		t.Fatalf("resolveMACs[192.0.2.22] = %q, esperaba 02:00:00:00:00:01", macs["192.0.2.22"])
	}
	if got, ok := macs["192.0.2.20"]; ok {
		t.Fatalf("fila inválida no debía atribuirse: %q", got)
	}
	if got, ok := macs["192.0.2.21"]; ok {
		t.Fatalf("fila con MAC vacía no debía atribuirse: %q", got)
	}
}

// TestSkipsCorruptLegacyMACRows comprueba que filas heredadas con MAC corrupta
// en dns_domain_first se descartan sin romper NewDomains.
func TestSkipsCorruptLegacyMACRows(t *testing.T) {
	d := testDB(t)
	st := NewStore(d)
	ctx := context.Background()
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	validMAC := macaddr.MustParse("02:00:00:00:00:01")

	if _, err := d.Exec(`INSERT INTO dns_domain_first (domain, first_seen, mac) VALUES
		('corrupt.example', ?, 'basura-no-mac'),
		('ok.example', ?, '02:00:00:00:00:01')`,
		now.Add(-time.Minute).UnixMilli(), now.Add(-2*time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	got, err := st.NewDomains(ctx, now.Add(-time.Hour), now, 10)
	if err != nil {
		t.Fatalf("NewDomains falló por fila corrupta: %v", err)
	}
	if len(got) != 1 || got[0].Domain != "ok.example" || got[0].MAC != validMAC {
		t.Fatalf("esperaba solo ok.example con %s, obtuve %+v", validMAC, got)
	}
}
