package alerts

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/db"
)

func openExceptionsDB(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func TestExceptionCRUD(t *testing.T) {
	d := openExceptionsDB(t)
	expires := time.Now().Add(7 * 24 * time.Hour).UnixMilli()

	x, err := CreateException(d, Exception{
		Kind: "high-temperature", Host: "gw", Target: "70", Comment: "horno del salón", ExpiresAt: expires,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if x.ID == 0 || x.CreatedAt == 0 {
		t.Fatalf("id/created missing: %+v", x)
	}

	list, err := ListExceptions(d)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: err=%v len=%d", err, len(list))
	}

	updated, err := UpdateException(d, x.ID, Exception{
		Kind: "high-temperature", Host: "gw", Target: "", Comment: "ya no", ExpiresAt: 0,
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Comment != "ya no" || updated.Target != "" || updated.ExpiresAt != 0 {
		t.Fatalf("update not applied: %+v", updated)
	}

	if err := DeleteException(d, x.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	list, _ = ListExceptions(d)
	if len(list) != 0 {
		t.Fatalf("expected 0 after delete, got %d", len(list))
	}
	if err := DeleteException(d, x.ID); !errors.Is(err, ErrExceptionNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestExceptionValidation(t *testing.T) {
	d := openExceptionsDB(t)
	if _, err := CreateException(d, Exception{}); !errors.Is(err, ErrExceptionInvalid) {
		t.Fatalf("empty exception must be invalid: %v", err)
	}
	if _, err := CreateException(d, Exception{Kind: strings.Repeat("x", exceptionKindMax+1)}); !errors.Is(err, ErrExceptionInvalid) {
		t.Fatalf("long kind must be invalid: %v", err)
	}
	if _, err := CreateException(d, Exception{Kind: "x", ExpiresAt: -1}); !errors.Is(err, ErrExceptionInvalid) {
		t.Fatalf("negative expiry must be invalid: %v", err)
	}
}

func TestExceptionMatching(t *testing.T) {
	d := openExceptionsDB(t)
	now := time.Now()
	event := AlertEvent{
		Category: CatSystem, Type: "high-temperature", RouterID: "gw", Title: "hot",
		Vars: map[string]string{"mac": "AA:BB:CC:DD:EE:FF", "port": "lan5"},
	}

	cases := []struct {
		name string
		x    Exception
		want bool
	}{
		{"all three", Exception{Kind: "high-temperature", Host: "gw", Target: "lan5"}, true},
		{"any kind on host", Exception{Host: "gw"}, true},
		{"mac as host", Exception{Host: "aa:bb:cc:dd:ee:ff"}, true},
		{"wrong kind", Exception{Kind: "link-down", Host: "gw"}, false},
		{"wrong host", Exception{Kind: "high-temperature", Host: "ap1"}, false},
		{"target in vars", Exception{Target: "LAN5"}, true},
		{"target missing", Exception{Target: "lan9"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			x, err := CreateException(d, tc.x)
			if err != nil {
				t.Fatalf("create: %v", err)
			}
			_, ok := MatchException(d, event, now)
			if ok != tc.want {
				t.Fatalf("match = %v, want %v (exception %+v)", ok, tc.want, x)
			}
			_ = DeleteException(d, x.ID)
		})
	}
}

func TestExceptionExpiredDoesNotMatchAndCountsHits(t *testing.T) {
	d := openExceptionsDB(t)
	now := time.Now()
	x, err := CreateException(d, Exception{Kind: "high-temperature", Host: "gw", ExpiresAt: now.Add(time.Hour).UnixMilli()})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	event := AlertEvent{Category: CatSystem, Type: "high-temperature", RouterID: "gw", Title: "hot"}

	if _, ok := MatchException(d, event, now); !ok {
		t.Fatal("active exception must match")
	}
	if _, ok := MatchException(d, event, now); !ok {
		t.Fatal("second match must also match")
	}
	got, _ := GetException(d, x.ID)
	if got.Hits != 2 || got.LastHit == 0 {
		t.Fatalf("hits not counted: %+v", got)
	}

	if _, err := UpdateException(d, x.ID, Exception{Kind: "high-temperature", Host: "gw", ExpiresAt: now.Add(-time.Minute).UnixMilli()}); err != nil {
		t.Fatalf("expire: %v", err)
	}
	expired, _ := GetException(d, x.ID)
	if !expired.Expired(now) {
		t.Fatalf("exception should be expired: %+v", expired)
	}
	if _, ok := MatchException(d, event, now); ok {
		t.Fatal("expired exception must not match")
	}
}

func TestEngineSuppressesMatchingException(t *testing.T) {
	d := openExceptionsDB(t)
	if _, err := CreateException(d, Exception{Kind: "high-temperature", Host: "gw"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	e := New(d, nil)

	blocked := e.Emit(AlertEvent{
		ID: "a1", Category: CatSystem, Severity: "warn", Type: "high-temperature",
		RouterID: "gw", Title: "hot",
	})
	if blocked {
		t.Fatal("matching alert must be suppressed")
	}
	if len(e.List()) != 0 {
		t.Fatalf("feed should be empty, got %d", len(e.List()))
	}
	xs, _ := ListExceptions(d)
	if len(xs) != 1 || xs[0].Hits != 1 {
		t.Fatalf("hit not counted: %+v", xs)
	}

	allowed := e.Emit(AlertEvent{
		ID: "a2", Category: CatSystem, Severity: "warn", Type: "link-down",
		RouterID: "gw", Title: "link",
	})
	if !allowed || len(e.List()) != 1 {
		t.Fatalf("non-matching alert must pass: ok=%v feed=%d", allowed, len(e.List()))
	}
}

// TestEmitOrUpdateExceptionMutesUpdate: una excepción creada con la alerta ya
// abierta calla sus actualizaciones sin sumar un impacto por cada una.
func TestEmitOrUpdateExceptionMutesUpdate(t *testing.T) {
	d := openExceptionsDB(t)
	n := &spyNotifier{}
	e := New(d, n)
	hot := AlertEvent{
		ID: "a1", Category: CatSystem, Severity: "warn", Type: "high-temperature",
		RouterID: "gw", Title: "hot", Description: "70",
	}
	e.EmitOrUpdate(hot)
	x, err := CreateException(d, Exception{Kind: "high-temperature", Host: "gw"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	hot.Description = "75"
	if !e.EmitOrUpdate(hot) {
		t.Fatal("la alerta abierta debe actualizarse")
	}
	if list := e.List(); len(list) != 1 || list[0].Description != "75" {
		t.Fatalf("feed sin actualizar: %+v", list)
	}
	if len(n.got) != 1 {
		t.Fatalf("notificaciones=%d, esperaba solo la de apertura", len(n.got))
	}
	if x, err = GetException(d, x.ID); err != nil || x.Hits != 0 {
		t.Fatalf("la actualización no debe contar impactos: %+v (%v)", x, err)
	}

	if err := DeleteException(d, x.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	e.EmitOrUpdate(hot)
	if len(n.got) != 2 {
		t.Fatalf("notificaciones=%d, esperaba 2 sin la excepción", len(n.got))
	}
}

func TestExceptionSchemaRecreatedOnOldDatabase(t *testing.T) {
	dir := t.TempDir()
	d, err := db.Open(dir)
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	if _, err := d.Exec("DROP TABLE alert_exceptions"); err != nil {
		t.Fatalf("drop: %v", err)
	}
	d.Close()

	d2, err := db.Open(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer d2.Close()
	if _, err := CreateException(d2, Exception{Kind: "high-temperature"}); err != nil {
		t.Fatalf("schema not recreated: %v", err)
	}
}
