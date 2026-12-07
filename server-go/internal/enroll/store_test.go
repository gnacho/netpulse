package enroll

import (
	"sync"
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/db"
)

func newTestStore(t *testing.T) (*Store, *db.DB) {
	t.Helper()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	if err := EnsureSchema(d); err != nil {
		t.Fatalf("schema: %v", err)
	}
	return NewStore(d, "test-secret"), d
}

func TestCreateAndRedeemOnce(t *testing.T) {
	s, _ := newTestStore(t)
	code, expiresAt, err := s.Create("rt1")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if len(code) != CodeLength {
		t.Fatalf("codigo de %d caracteres, esperaba %d", len(code), CodeLength)
	}
	if expiresAt <= 0 {
		t.Fatal("expiresAt debe ser positivo")
	}
	if slug, ok := s.Redeem(code); !ok || slug != "rt1" {
		t.Fatalf("primer canje = %q %v", slug, ok)
	}
	if _, ok := s.Redeem(code); ok {
		t.Fatal("el segundo canje debe fallar")
	}
}

func TestRedeemAcceptsLowercaseAndSpaces(t *testing.T) {
	s, _ := newTestStore(t)
	code, _, err := s.Create("rt2")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, ok := s.Redeem("  " + code + " "); !ok {
		t.Fatal("el canje debe normalizar espacios y mayusculas")
	}
}

func TestRedeemExpired(t *testing.T) {
	s, d := newTestStore(t)
	code, _, err := s.Create("rt3")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := d.Exec("UPDATE enroll_codes SET expires_at = 1"); err != nil {
		t.Fatalf("expire: %v", err)
	}
	if _, ok := s.Redeem(code); ok {
		t.Fatal("un codigo caducado no debe canjearse")
	}
}

func TestRedeemBogus(t *testing.T) {
	s, _ := newTestStore(t)
	if _, ok := s.Redeem("ZZZZZZZZ"); ok {
		t.Fatal("un codigo inventado no debe canjearse")
	}
	if _, ok := s.Redeem(""); ok {
		t.Fatal("un codigo vacio no debe canjearse")
	}
}

// Dos canjes simultaneos del mismo codigo: exactamente uno gana.
func TestRedeemConcurrentOnlyOneWins(t *testing.T) {
	s, _ := newTestStore(t)
	code, _, err := s.Create("rt4")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, ok := s.Redeem(code); ok {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("canjes validos = %d, esperaba exactamente 1", wins)
	}
}
