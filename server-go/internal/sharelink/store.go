// Package sharelink — enlaces compartidos de solo lectura y caducables para
// enseñar la flota sin crear cuenta (issue #2266, fase 1: flota completa).
//
// El token en claro se devuelve UNA sola vez al crearlo; en la base solo se
// guarda su hash HMAC-SHA256 (igual que internal/apitoken). Cada acceso válido
// actualiza uses y last_used_at y deja una línea de auditoría en el log con el
// id del enlace (nunca el token).
package sharelink

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"log"

	"github.com/gnacho/netpulse/server-go/internal/auth"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

// TokenPrefix distingue un enlace compartido de un token de API (np_).
const TokenPrefix = "sl_"

// SessionPrefix distingue la sesion de solo lectura que se canjea por un
// enlace de un solo uso (no es el enlace: sobrevive a sus peticiones).
const SessionPrefix = "shs_"

// Link es la fila de share_links.
type Link struct {
	ID         string
	CreatedAt  int64
	ExpiresAt  int64
	SingleUse  bool
	Uses       int
	LastUsedAt int64
	RevokedAt  int64
	// Scope (#2266 fase 2): "fleet" (todo) o "unit" (una unidad concreta).
	ScopeKind string
	ScopeID   string
}

func hashToken(secret, raw string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(raw))
	return hex.EncodeToString(m.Sum(nil))
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func newID() string { return randomHex(16) }

// Store valida y lista enlaces compartidos contra SQLite.
type Store struct {
	db     *db.DB
	secret string
}

func NewStore(d *db.DB, secret string) *Store {
	return &Store{db: d, secret: secret}
}

// EnsureSchema crea la tabla share_links de forma idempotente (patrón de
// internal/apitoken: cada store crea su tabla de feature; no hay PRAGMA
// user_version en este repo).
func EnsureSchema(d *db.DB) error {
	_, err := d.Exec(`
		CREATE TABLE IF NOT EXISTS share_links (
			id TEXT PRIMARY KEY,
			token_hash TEXT NOT NULL UNIQUE,
			created_at INTEGER NOT NULL,
			expires_at INTEGER NOT NULL DEFAULT 0,
			single_use INTEGER NOT NULL DEFAULT 0,
			uses INTEGER NOT NULL DEFAULT 0,
			last_used_at INTEGER NOT NULL DEFAULT 0,
			revoked_at INTEGER NOT NULL DEFAULT 0,
			scope_kind TEXT NOT NULL DEFAULT 'fleet',
			scope_id TEXT NOT NULL DEFAULT ''
		)
	`)
	if err != nil {
		return err
	}
	// Fase 2 (#2266): tablas creadas antes del scope. Un ALTER duplicado falla
	// con "duplicate column", que aqui se ignora a proposito.
	_, _ = d.Exec("ALTER TABLE share_links ADD COLUMN scope_kind TEXT NOT NULL DEFAULT 'fleet'")
	_, _ = d.Exec("ALTER TABLE share_links ADD COLUMN scope_id TEXT NOT NULL DEFAULT ''")
	// Single use (#2266): el enlace de un solo uso se canjea UNA vez por una
	// sesion de solo lectura (bearer `shs_`); las peticiones del panel usan la
	// sesion, no el enlace, asi el primer refresco no lo consume.
	_, err = d.Exec(`
		CREATE TABLE IF NOT EXISTS share_sessions (
			token_hash TEXT PRIMARY KEY,
			link_id TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			expires_at INTEGER NOT NULL
		)
	`)
	return err
}

// Create crea un enlace con caducidad en horas (1|24|168) y devuelve id, token
// en claro (solo aquí) y expiresAt en ms.
func (s *Store) Create(hours int, singleUse bool, scopeKind, scopeID string) (id, raw string, expiresAt int64, err error) {
	id = newID()
	raw = TokenPrefix + randomHex(24)
	h := hashToken(s.secret, raw)
	now := db.NowMS()
	expiresAt = now + int64(hours)*60*60*1000
	switch scopeKind {
	case "unit", "site", "device":
	default:
		scopeKind = "fleet"
		scopeID = ""
	}
	_, err = s.db.Exec(
		`INSERT INTO share_links (id, token_hash, created_at, expires_at, single_use, uses, last_used_at, revoked_at, scope_kind, scope_id)
		 VALUES (?, ?, ?, ?, ?, 0, 0, 0, ?, ?)`,
		id, h, now, expiresAt, boolToInt(singleUse), scopeKind, scopeID,
	)
	return id, raw, expiresAt, err
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// List devuelve todos los enlaces, más recientes primero.
func (s *Store) List() ([]Link, error) {
	rows, err := s.db.Query(
		`SELECT id, created_at, expires_at, single_use, uses, last_used_at, revoked_at
		 FROM share_links ORDER BY created_at DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Link
	for rows.Next() {
		var l Link
		var singleUse int
		if err := rows.Scan(&l.ID, &l.CreatedAt, &l.ExpiresAt, &singleUse, &l.Uses, &l.LastUsedAt, &l.RevokedAt); err != nil {
			return nil, err
		}
		l.SingleUse = singleUse != 0
		out = append(out, l)
	}
	return out, rows.Err()
}

// Revoke marca el enlace como revocado (revoked_at = ahora).
func (s *Store) Revoke(id string) error {
	_, err := s.db.Exec("UPDATE share_links SET revoked_at = ? WHERE id = ?", db.NowMS(), id)
	return err
}

// ShareGrant (#2266 fase 2) devuelve el alcance del enlace: "fleet" o "unit"
// con el id de la unidad. Vacio si el enlace no existe.
func (s *Store) ShareGrant(linkID string) (kind, id string) {
	if linkID == "" {
		return "", ""
	}
	var k, sid string
	if err := s.db.QueryRow("SELECT scope_kind, scope_id FROM share_links WHERE id = ?", linkID).Scan(&k, &sid); err != nil {
		return "", ""
	}
	return k, sid
}

// RedeemOnce canjea un enlace (#2266): para uno de un solo uso lo consume de
// forma atómica y emite una sesión de solo lectura (`shs_`) ligada a su
// caducidad; para uno reutilizable solo comprueba que sigue vigente (no lo
// consume, no hace falta sesión). ok=false si el enlace no existe, está
// revocado, caducado o un single-use ya consumido.
func (s *Store) RedeemOnce(raw string) (session, linkID string, expiresAt int64, singleUse, ok bool) {
	if raw == "" {
		return "", "", 0, false, false
	}
	h := hashToken(s.secret, raw)
	now := db.NowMS()
	var id string
	var exp int64
	var su int
	err := s.db.QueryRow(
		"SELECT id, expires_at, single_use FROM share_links WHERE token_hash = ? AND revoked_at = 0 AND (expires_at = 0 OR expires_at > ?)",
		h, now,
	).Scan(&id, &exp, &su)
	if err != nil {
		return "", "", 0, false, false
	}
	linkID, expiresAt, singleUse = id, exp, su != 0
	if !singleUse {
		return "", linkID, expiresAt, false, true
	}
	// Validacion y consumo en UNA sola sentencia: si dos canjes llegan a la
	// vez con el mismo single-use, solo uno actualiza la fila.
	res, err := s.db.Exec(
		`UPDATE share_links SET uses = uses + 1, last_used_at = ?
		 WHERE token_hash = ? AND revoked_at = 0
		   AND (expires_at = 0 OR expires_at > ?)
		   AND (single_use = 0 OR uses = 0)`,
		now, h, now,
	)
	if err != nil {
		return "", "", 0, false, false
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return "", "", 0, false, false
	}
	// La sesion caduca con el enlace; si el enlace no caduca nunca (exp 0),
	// se le da un dia para que el canje no quede eterno.
	sessExp := exp
	if sessExp == 0 {
		sessExp = now + 24*60*60*1000
	}
	session = SessionPrefix + randomHex(24)
	if _, err := s.db.Exec(
		"INSERT INTO share_sessions (token_hash, link_id, created_at, expires_at) VALUES (?, ?, ?, ?)",
		hashToken(s.secret, session), linkID, now, sessExp,
	); err != nil {
		return "", "", 0, false, false
	}
	log.Printf("[netpulse] share link %s redeemed (single use)", linkID)
	return session, linkID, expiresAt, true, true
}

// ValidateShareBearer implementa auth.ShareBearerValidator. Devuelve el usuario
// sintético de solo lectura y el id del enlace; id "" si el token no es un
// enlace válido (inexistente, revocado, caducado o single-use ya consumido)
// ni una sesión de solo uso vigente (single-use #2266).
func (s *Store) ValidateShareBearer(raw string) (*auth.User, string) {
	if raw == "" {
		return nil, ""
	}
	h := hashToken(s.secret, raw)
	now := db.NowMS()
	// Validacion y consumo en UNA sola sentencia: si dos peticiones llegan a
	// la vez con un enlace de un solo uso, solo una actualiza la fila (la otra
	// ve RowsAffected 0). Leer primero y actualizar despues permitia consumirlo
	// dos veces por carrera.
	res, err := s.db.Exec(
		`UPDATE share_links SET uses = uses + 1, last_used_at = ?
		 WHERE token_hash = ? AND revoked_at = 0
		   AND (expires_at = 0 OR expires_at > ?)
		   AND (single_use = 0 OR uses = 0)`,
		now, h, now,
	)
	if err == nil {
		if n, aerr := res.RowsAffected(); aerr == nil && n == 1 {
			var id string
			if err := s.db.QueryRow("SELECT id FROM share_links WHERE token_hash = ?", h).Scan(&id); err == nil {
				log.Printf("[netpulse] share link %s accessed", id)
				return &auth.User{ID: 0, Username: "share", Role: "user"}, id
			}
		}
	}
	// Sesion canjeada por un single-use: vale mientras el enlace siga sin
	// revocar y sin caducar. No incrementa uses (el enlace ya se consumio).
	var linkID string
	if err := s.db.QueryRow(
		`SELECT ss.link_id FROM share_sessions ss
		 JOIN share_links sl ON sl.id = ss.link_id
		 WHERE ss.token_hash = ? AND ss.expires_at > ?
		   AND sl.revoked_at = 0 AND (sl.expires_at = 0 OR sl.expires_at > ?)`,
		h, now, now,
	).Scan(&linkID); err != nil {
		return nil, ""
	}
	_, _ = s.db.Exec("UPDATE share_links SET last_used_at = ? WHERE id = ?", now, linkID)
	log.Printf("[netpulse] share link %s accessed", linkID)
	return &auth.User{ID: 0, Username: "share", Role: "user"}, linkID
}

var _ auth.ShareBearerValidator = (*Store)(nil)
