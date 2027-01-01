// users.go — CRUD de usuarios (paridad routes/users.js).
//
//	PUT  /api/auth/password      (autenticado — cambia la PROPIA contraseña)
//	PUT  /api/users/me/language   (cualquier rol — fuera del gate admin)
//	PUT  /api/users/me/display-name (cualquier rol — fuera del gate admin)
//	GET  /api/users               (admin)
//	POST /api/users               (admin) → 201 · 400 · 409
//	PUT  /api/users/:id/password  (admin) → 204 (invalida sus sesiones)
//	PUT  /api/users/:id/role?role= (admin) → rol nuevo en QUERY STRING (quirk)
//	DELETE /api/users/:id         (admin) → 204 (no self, no último admin)
package httpapi

import (
	"database/sql"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gnacho/netpulse/server-go/internal/applang"
	"github.com/gnacho/netpulse/server-go/internal/auth"
	"github.com/gnacho/netpulse/server-go/internal/config"
	"github.com/gnacho/netpulse/server-go/internal/db"
)

var usernameRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)

// clearUCIBootstrapPassword (#1701): tras un cambio de contraseña correcto,
// la contraseña inicial generada en el bootstrap on-box deja de ser útil
// (el hash vive en la DB) y no debe seguir en texto plano en
// /etc/config/netpulse. Best-effort y solo en on-box: sin uci (CT/Docker)
// no hace nada; si el borrado falla se queda registrada en el log pero el
// cambio de contraseña ya se aplicó.
func clearUCIBootstrapPassword() {
	if os.Getenv("NETPULSE_ONBOX") != "1" {
		return
	}
	if err := config.ClearUCIAuthPass(); err != nil {
		log.Printf("[netpulse] warning: could not remove auth_pass from UCI after password change: %v", err)
	}
}

// parseUserID replica Number(:id): no numérico → NaN → no encontrado (404).
func parseUserID(s string) (float64, bool) {
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func (s *server) findUser(id float64) *auth.User {
	if id != float64(int64(id)) {
		return nil
	}
	return auth.GetUserByID(s.db, int64(id))
}

// Los grupos pueden cambiar en cada acceso. Conservar un administrador local.
func (s *server) localAdminCount() int {
	var n int
	_ = s.db.QueryRow("SELECT COUNT(*) FROM users WHERE role = 'admin' AND pass_hash <> ''").Scan(&n)
	return n
}

// handleMyDisplayName (SPEC-65 D65-5): {displayName: string} → 204 (fuera del
// gate admin). Trim, máx 40 runes, vacío permitido (= volver al username) y
// sin '<' ni '>' (el frontend ya escapa, pero no se permite HTML).
func (s *server) handleMyDisplayName(w http.ResponseWriter, r *http.Request) {
	me := auth.UserFromContext(r.Context())
	var body struct {
		DisplayName *string `json:"displayName"`
	}
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_input", `Se esperaba { "displayName": string }`)
		return
	}
	if body.DisplayName == nil {
		writeError(w, http.StatusBadRequest, "invalid_input", `Se esperaba { "displayName": string }`)
		return
	}
	name := strings.TrimSpace(*body.DisplayName)
	if utf8.RuneCountInString(name) > 40 {
		writeError(w, http.StatusBadRequest, "invalid_input", "displayName máximo 40 caracteres")
		return
	}
	if strings.ContainsAny(name, "<>") {
		writeError(w, http.StatusBadRequest, "invalid_input", "displayName no puede contener '<' ni '>'")
		return
	}
	_, _ = s.db.Exec("UPDATE users SET display_name = ? WHERE id = ?", name, me.ID)
	w.WriteHeader(http.StatusNoContent)
}

// handleMyLanguage: {language: auto o un código de applang.Codes} → 204 (fuera del gate admin).
func (s *server) handleMyLanguage(w http.ResponseWriter, r *http.Request) {
	me := auth.UserFromContext(r.Context())
	var body struct {
		Language string `json:"language"`
	}
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_input", "language must be "+applang.List(true))
		return
	}
	if !applang.ValidChoice(body.Language) {
		writeError(w, http.StatusBadRequest, "invalid_input", "language must be "+applang.List(true))
		return
	}
	_, _ = s.db.Exec("UPDATE users SET language = ? WHERE id = ?", body.Language, me.ID)
	w.WriteHeader(http.StatusNoContent)
}

// handleListUsers: {users:[{id, username, role, language, displayName, created_at}]}
// por username (SPEC-65 D65-5: displayName, "" si no puesto).
func (s *server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(`SELECT id, username, role, language, display_name, created_at, o.user_id IS NOT NULL
		FROM users LEFT JOIN oidc_identities o ON o.user_id = users.id ORDER BY username`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	defer rows.Close()
	users := []map[string]any{}
	for rows.Next() {
		var (
			id          int64
			username    string
			role        string
			language    sql.NullString
			displayName sql.NullString
			createdAt   int64
			oidc        bool
		)
		if err := rows.Scan(&id, &username, &role, &language, &displayName, &createdAt, &oidc); err != nil {
			continue
		}
		var lang any
		if language.Valid {
			lang = language.String
		}
		users = append(users, map[string]any{
			"id": id, "username": username, "role": role, "language": lang,
			"displayName": displayName.String, "created_at": createdAt, "oidc": oidc,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

// handleCreateUser: alta (admin). bcrypt cost 10.
func (s *server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username *string `json:"username"`
		Password *string `json:"password"`
		Role     *string `json:"role"`
		Language *string `json:"language"`
	}
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_input", "Required")
		return
	}
	// Validación (orden zod: username → password → role → language)
	if body.Username == nil {
		writeError(w, http.StatusBadRequest, "invalid_input", "Required")
		return
	}
	username := strings.TrimSpace(*body.Username)
	if len(username) < 2 {
		writeError(w, http.StatusBadRequest, "invalid_input", "String must contain at least 2 character(s)")
		return
	}
	if len(username) > 32 {
		writeError(w, http.StatusBadRequest, "invalid_input", "String must contain at most 32 character(s)")
		return
	}
	if !usernameRe.MatchString(username) {
		writeError(w, http.StatusBadRequest, "invalid_input", "usuario debe ser alfanumérico (.-_ permitidos)")
		return
	}
	if body.Password == nil {
		writeError(w, http.StatusBadRequest, "invalid_input", "Required")
		return
	}
	password := *body.Password
	if len(password) < 10 {
		writeError(w, http.StatusBadRequest, "invalid_input", "String must contain at least 10 character(s)")
		return
	}
	if len(password) > 128 {
		writeError(w, http.StatusBadRequest, "invalid_input", "String must contain at most 128 character(s)")
		return
	}
	role := "user"
	if body.Role != nil {
		if *body.Role != "admin" && *body.Role != "user" {
			writeError(w, http.StatusBadRequest, "invalid_input",
				"Invalid enum value. Expected 'admin' | 'user'")
			return
		}
		role = *body.Role
	}
	language := "auto"
	if body.Language != nil {
		if !applang.ValidChoice(*body.Language) {
			writeError(w, http.StatusBadRequest, "invalid_input",
				"Invalid enum value. Expected "+applang.List(true))
			return
		}
		language = *body.Language
	}

	var exists int
	_ = s.db.QueryRow("SELECT 1 FROM users WHERE username = ?", username).Scan(&exists)
	if exists == 1 {
		writeError(w, http.StatusConflict, "duplicate_user", "Ya existe el usuario "+username)
		return
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	res, err := s.db.Exec(
		"INSERT INTO users (username, pass_hash, role, language, created_at) VALUES (?, ?, ?, ?, ?)",
		username, hash, role, language, db.NowMS(),
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, http.StatusCreated, map[string]any{
		"user": map[string]any{"id": id, "username": username, "role": role, "language": language},
	})
}

// handleMyPassword (#465): PUT /api/auth/password
// {current, password, revokeTokens?} → 204.
// Verifica la contraseña actual contra el hash almacenado, aplica la misma
// política que el alta (10..128) e invalida las demás sesiones del usuario;
// la sesión que pide el cambio sigue viva (no se desloguea a sí mismo).
// Los tokens de API siguen activos salvo que se pida revocarlos (#2626).
func (s *server) handleMyPassword(w http.ResponseWriter, r *http.Request) {
	me := auth.UserFromContext(r.Context())
	if me.OIDC {
		writeError(w, http.StatusForbidden, "oidc_managed")
		return
	}
	var body struct {
		Current      *string `json:"current"`
		Password     *string `json:"password"`
		RevokeTokens bool    `json:"revokeTokens"`
	}
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_input", "current y password son obligatorios")
		return
	}
	if body.Current == nil || body.Password == nil {
		writeError(w, http.StatusBadRequest, "invalid_input", "current y password son obligatorios")
		return
	}
	if len(*body.Password) < 10 || len(*body.Password) > 128 {
		writeError(w, http.StatusBadRequest, "invalid_input", "password mínimo 10 caracteres")
		return
	}
	var hash string
	err := s.db.QueryRow("SELECT pass_hash FROM users WHERE id = ?", me.ID).Scan(&hash)
	if err != nil || !auth.CheckPassword(*body.Current, hash) {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "la contraseña actual no es correcta")
		return
	}
	newHash, err := auth.HashPassword(*body.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	current := auth.SessionIDFromRequest(s.db, s.secret, r)
	if err := s.changeOwnPassword(me.ID, newHash, current, body.RevokeTokens); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	clearUCIBootstrapPassword()
	w.WriteHeader(http.StatusNoContent)
}

// changeOwnPassword saves the new hash and ends the user's other sessions, and
// their API tokens if asked to. All or nothing: a token that was meant to be
// revoked must not survive a change reported as done.
func (s *server) changeOwnPassword(userID int64, hash, keepSession string, revokeTokens bool) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec("UPDATE users SET pass_hash = ? WHERE id = ?", hash, userID); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM sessions WHERE user_id = ? AND id <> ?", userID, keepSession); err != nil {
		return err
	}
	if revokeTokens {
		if _, err := tx.Exec("DELETE FROM api_tokens WHERE user_id = ?", userID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// handleSetPassword: {password 6..128} → 204 + destroyUserSessions.
func (s *server) handleSetPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUserID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	target := s.findUser(id)
	if target == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if target.OIDC {
		writeError(w, http.StatusForbidden, "oidc_managed")
		return
	}
	var body struct {
		Password *string `json:"password"`
	}
	if st := readJSONBody(w, r, &body); st != 0 {
		writeBodyError(w, st, "invalid_input", "password mínimo 10 caracteres")
		return
	}
	if body.Password == nil || len(*body.Password) < 10 || len(*body.Password) > 128 {
		writeError(w, http.StatusBadRequest, "invalid_input", "password mínimo 10 caracteres")
		return
	}
	hash, err := auth.HashPassword(*body.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	_, _ = s.db.Exec("UPDATE users SET pass_hash = ? WHERE id = ?", hash, target.ID)
	clearUCIBootstrapPassword()
	auth.DestroyUserSessions(s.db, target.ID) // fuerza re-login
	w.WriteHeader(http.StatusNoContent)
}

// handleSetRole: rol nuevo en QUERY STRING (quirk del contrato) → 204.
func (s *server) handleSetRole(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUserID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	me := auth.UserFromContext(r.Context())
	target := s.findUser(id)
	if target == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	role := r.URL.Query().Get("role")
	if role != "admin" && role != "user" {
		writeError(w, http.StatusBadRequest, "invalid_input", "role debe ser admin|user")
		return
	}
	if target.ID == me.ID {
		writeError(w, http.StatusBadRequest, "cannot_change_self", "No puedes cambiar tu propio rol")
		return
	}
	if !target.OIDC && target.Role == "admin" && role == "user" && s.localAdminCount() <= 1 {
		writeError(w, http.StatusBadRequest, "last_admin", "Debe quedar al menos un admin")
		return
	}
	if _, err := s.db.Exec("UPDATE users SET role = ? WHERE id = ?", role, target.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	auth.DestroyUserSessions(s.db, target.ID) // fuerza re-login con el nuevo rol
	w.WriteHeader(http.StatusNoContent)
}

// handleDeleteUser: 204 (no self, no último admin); borra sesiones y la fila.
func (s *server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, ok := parseUserID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	me := auth.UserFromContext(r.Context())
	target := s.findUser(id)
	if target == nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if target.ID == me.ID {
		writeError(w, http.StatusBadRequest, "cannot_delete_self", "No puedes borrar tu propio usuario")
		return
	}
	if !target.OIDC && target.Role == "admin" && s.localAdminCount() <= 1 {
		writeError(w, http.StatusBadRequest, "last_admin", "Debe quedar al menos un admin")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	defer tx.Rollback()
	if err := auth.RevokeUserAccess(tx, target.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if _, err := tx.Exec("DELETE FROM users WHERE id = ?", target.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
