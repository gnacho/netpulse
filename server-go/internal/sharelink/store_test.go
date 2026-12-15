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

// #2266: un enlace de un solo uso se canjea UNA vez por una sesion de solo
// lectura; la sesion sirve para las siguientes peticiones y hereda el alcance.
func TestRedeemSingleUseIssuesSession(t *testing.T) {
	s := newTestStore(t)
	id, raw, _, err := s.Create(24, true, "unit", "rt1")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	session, linkID, _, singleUse, ok := s.RedeemOnce(raw)
	if !ok || !singleUse || session == "" || linkID != id {
		t.Fatalf("canje = (%q, %q, %v, %v), esperaba sesion", session, linkID, singleUse, ok)
	}
	if u, _ := s.ValidateShareBearer(raw); u != nil {
		t.Fatal("el enlace gastado no deberia volver a valer")
	}
	if _, _, _, _, ok := s.RedeemOnce(raw); ok {
		t.Fatal("el segundo canje debe rechazarse")
	}
	for i := 0; i < 3; i++ {
		u, lid := s.ValidateShareBearer(session)
		if u == nil || lid != id {
			t.Fatalf("sesion uso %d: usuario=%v id=%q", i, u, lid)
		}
	}
	if kind, sid := s.ShareGrant(id); kind != "unit" || sid != "rt1" {
		t.Fatalf("alcance = %q/%q, esperaba unit/rt1", kind, sid)
	}
	if err := s.Revoke(id); err != nil {
		t.Fatal(err)
	}
	if u, _ := s.ValidateShareBearer(session); u != nil {
		t.Fatal("la sesion tras revocar el enlace no deberia valer")
	}
}

func TestRedeemReusableDoesNotConsume(t *testing.T) {
	s := newTestStore(t)
	_, raw, _, err := s.Create(24, false, "fleet", "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if session, _, _, singleUse, ok := s.RedeemOnce(raw); !ok || singleUse || session != "" {
		t.Fatalf("canje reutilizable = (%q, %v, %v), esperaba valido sin sesion", session, singleUse, ok)
	}
	for i := 0; i < 2; i++ {
		if u, _ := s.ValidateShareBearer(raw); u == nil {
			t.Fatalf("uso %d: el enlace reutilizable debe seguir valiendo", i)
		}
	}
}

func TestShareSessionExpiresWithLink(t *testing.T) {
	s := newTestStore(t)
	id, raw, _, err := s.Create(1, true, "fleet", "")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	session, _, _, _, ok := s.RedeemOnce(raw)
	if !ok {
		t.Fatal("canje fallo")
	}
	if _, err := s.db.Exec("UPDATE share_links SET expires_at = 1 WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	if u, _ := s.ValidateShareBearer(session); u != nil {
		t.Fatal("la sesion con el enlace caducado no deberia valer")
	}
}
