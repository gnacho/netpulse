package sharelink

import (
	"sync"
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/db"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	if err := EnsureSchema(d); err != nil {
		t.Fatalf("schema: %v", err)
	}
	return NewStore(d, "test-secret")
}

func TestSingleUseConsumedOnce(t *testing.T) {
	s := newTestStore(t)
	_, raw, _, err := s.Create(24, true, "fleet", "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if u, id := s.ValidateShareBearer(raw); u == nil || id == "" {
		t.Fatal("el primer uso debe valer")
	}
	if u, _ := s.ValidateShareBearer(raw); u != nil {
		t.Fatal("el segundo uso de un enlace de un solo uso debe rechazarse")
	}
}

// Dos peticiones simultaneas con el mismo enlace de un solo uso: solo una
// puede consumirlo. Antes habia una carrera (leer uses y luego actualizar).
func TestSingleUseConcurrentOnlyOneWins(t *testing.T) {
	s := newTestStore(t)
	_, raw, _, err := s.Create(24, true, "fleet", "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if u, _ := s.ValidateShareBearer(raw); u != nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("usos validos = %d, esperaba exactamente 1", ok)
	}
}
