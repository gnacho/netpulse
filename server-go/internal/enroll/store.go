// Package enroll — codigos cortos de enrolamiento de agentes (issue #2268).
//
// Un admin genera un codigo de 8 caracteres para un slug; el router lo canjea
// en un endpoint publico y recibe el slug y un token nuevo. El codigo se
// guarda hasheado (HMAC-SHA256 con el secret de sesion), caduca a los 10
// minutos y solo se puede canjear una vez.
package enroll

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"strings"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/db"
)

// CodeLength y el alfabeto sin caracteres ambiguos (sin 0/O, 1/I/L).
const (
	CodeLength   = 8
	codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	codeTTL      = 10 * time.Minute
)

func hashCode(secret, code string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(strings.ToUpper(strings.TrimSpace(code))))
	return hex.EncodeToString(m.Sum(nil))
}

func randomCode() (string, error) {
	b := make([]byte, CodeLength)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, CodeLength)
	for i, v := range b {
		out[i] = codeAlphabet[int(v)%len(codeAlphabet)]
	}
	return string(out), nil
}

// Store crea y canjea codigos contra SQLite.
type Store struct {
	db     *db.DB
	secret string
}

func NewStore(d *db.DB, secret string) *Store {
	return &Store{db: d, secret: secret}
}

// EnsureSchema crea la tabla de forma idempotente (patron apitoken/sharelink).
func EnsureSchema(d *db.DB) error {
	_, err := d.Exec(`
		CREATE TABLE IF NOT EXISTS enroll_codes (
			id TEXT PRIMARY KEY,
			code_hash TEXT NOT NULL UNIQUE,
			slug TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			expires_at INTEGER NOT NULL,
			uses INTEGER NOT NULL DEFAULT 0,
			last_used_at INTEGER NOT NULL DEFAULT 0
		)
	`)
	return err
}

// Create genera un codigo para el slug, valido 10 minutos y de un solo uso.
// Devuelve el codigo en claro (unica vez) y su caducidad en ms.
func (s *Store) Create(slug string) (code string, expiresAt int64, err error) {
	code, err = randomCode()
	if err != nil {
		return "", 0, err
	}
	now := db.NowMS()
	expiresAt = now + codeTTL.Milliseconds()
	id, err := randomID()
	if err != nil {
		return "", 0, err
	}
	_, err = s.db.Exec(
		`INSERT INTO enroll_codes (id, code_hash, slug, created_at, expires_at, uses, last_used_at)
		 VALUES (?, ?, ?, ?, ?, 0, 0)`,
		id, hashCode(s.secret, code), slug, now, expiresAt,
	)
	return code, expiresAt, err
}

func randomID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Redeem consume el codigo y devuelve su slug. Valida y consume en UNA sola
// sentencia: dos canjes simultaneos no pueden pasar los dos. Caducado, usado o
// inexistente devuelven ok=false y el llamante responde 401.
func (s *Store) Redeem(code string) (slug string, ok bool) {
	if strings.TrimSpace(code) == "" {
		return "", false
	}
	now := db.NowMS()
	res, err := s.db.Exec(
		`UPDATE enroll_codes SET uses = uses + 1, last_used_at = ?
		 WHERE code_hash = ? AND uses = 0 AND expires_at > ?`,
		now, hashCode(s.secret, code), now,
	)
	if err != nil {
		return "", false
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		return "", false
	}
	if err := s.db.QueryRow(
		"SELECT slug FROM enroll_codes WHERE code_hash = ?", hashCode(s.secret, code),
	).Scan(&slug); err != nil {
		return "", false
	}
	log.Printf("[netpulse] enroll code redeemed for %s", slug)
	return slug, true
}
