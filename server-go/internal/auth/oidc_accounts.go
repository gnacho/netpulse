package auth

import (
	"crypto/rand"
	"database/sql"
	"net/http"
	"regexp"
	"strings"

	"github.com/gnacho/netpulse/server-go/internal/db"
)

// preferred_username solo da nombre a la cuenta nueva. Recibir «admin» del
// proveedor no da acceso a la cuenta local del mismo nombre.
var invalidUsernameChars = regexp.MustCompile(`[^a-zA-Z0-9_.-]+`)

func provisionOIDC(tx *sql.Tx, issuer, subject, preferred, role string) (*User, error) {
	name := strings.Trim(invalidUsernameChars.ReplaceAllString(preferred, "-"), "-._")
	if len(name) < 2 {
		name = "oidc-" + rand.Text()
	}
	user := &User{Username: name[:min(len(name), 32)], Role: role, OIDC: true}
	// Un pass_hash vacío no es una credencial bcrypt. Si el nombre ya existe,
	// se crea otra cuenta sin modificar la anterior.
	insert := func() error {
		return tx.QueryRow(`INSERT INTO users (username, pass_hash, role, created_at)
			VALUES (?, '', ?, ?) ON CONFLICT(username) DO NOTHING RETURNING id`,
			user.Username, role, db.NowMS()).Scan(&user.ID)
	}
	err := insert()
	if err == sql.ErrNoRows {
		user.Username = name[:min(len(name), 23)] + "-" + rand.Text()[:8]
		err = insert()
	}
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(`INSERT INTO oidc_identities (user_id, issuer, subject) VALUES (?, ?, ?)`, user.ID, issuer, subject)
	return user, err
}

// Al desactivar OIDC (emisor vacío) o cambiar de proveedor se conservan
// las cuentas y sus roles, pero no se reactivan las credenciales antiguas.
func revokeInactiveOIDC(d *db.DB, issuer string) error {
	const inactive = "SELECT user_id FROM oidc_identities WHERE issuer <> ?"
	var found bool
	if err := d.QueryRow("SELECT EXISTS("+inactive+")", issuer).Scan(&found); err != nil || !found {
		return err
	}
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := revokeAccess(tx, "user_id IN ("+inactive+")", issuer); err != nil {
		return err
	}
	return tx.Commit()
}

// loginOIDC solo aplica el rol del proveedor al dar de alta la cuenta.
// Después lo gestionan los administradores de NetPulse desde Ajustes.
func loginOIDC(d *db.DB, secret string, r *http.Request, issuer, subject, preferred, initialRole string) (*LoginResult, error) {
	prevID := SessionIDFromRequest(d, secret, r)
	tx, err := d.BeginTx(r.Context(), nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	user := &User{OIDC: true}
	err = tx.QueryRow(`SELECT u.id, u.username, u.role FROM users u
		JOIN oidc_identities o ON u.id = o.user_id WHERE o.issuer = ? AND o.subject = ?`, issuer, subject).
		Scan(&user.ID, &user.Username, &user.Role)
	switch {
	case err == sql.ErrNoRows:
		if initialRole == "" {
			return nil, nil
		}
		user, err = provisionOIDC(tx, issuer, subject, preferred, initialRole)
		if err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	case initialRole == "":
		// Sin acceso, revocar las credenciales sin modificar el rol local.
		if err := RevokeUserAccess(tx, user.ID); err != nil {
			return nil, err
		}
		return nil, tx.Commit()
	}
	result := startSession(tx, prevID, r.UserAgent(), user)
	if result.SessionID == "" {
		return nil, nil
	}
	return result, tx.Commit()
}
