package alerts

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/db"
)

// Exception (#2292) descarta futuras alertas que casan por tipo, host y
// destino. Los tres campos son opcionales, pero al menos uno debe estar
// puesto: una excepción vacía silenciaría todo. ExpiresAt 0 = sin caducidad.
// Epochs en milisegundos, como el resto de la BD.
type Exception struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Host      string `json:"host"`
	Target    string `json:"target"`
	Comment   string `json:"comment"`
	ExpiresAt int64  `json:"expiresAt"`
	CreatedAt int64  `json:"createdAt"`
	Hits      int64  `json:"hits"`
	LastHit   int64  `json:"lastHit"`
}

// Expired indica si la excepción ya no aplica. Sin fecha (0) nunca caduca.
func (x Exception) Expired(now time.Time) bool {
	return x.ExpiresAt > 0 && x.ExpiresAt <= now.UnixMilli()
}

var (
	ErrExceptionNotFound = errors.New("excepción no encontrada")
	ErrExceptionInvalid  = errors.New("excepción inválida")
)

const (
	exceptionKindMax    = 64
	exceptionHostMax    = 128
	exceptionTargetMax  = 128
	exceptionCommentMax = 280
)

// ValidateException comprueba los límites y que la excepción no sea vacía.
func ValidateException(x Exception) error {
	x.Kind = strings.TrimSpace(x.Kind)
	x.Host = strings.TrimSpace(x.Host)
	x.Target = strings.TrimSpace(x.Target)
	if x.Kind == "" && x.Host == "" && x.Target == "" {
		return fmt.Errorf("%w: tipo, host o destino requerido", ErrExceptionInvalid)
	}
	if len(x.Kind) > exceptionKindMax || len(x.Host) > exceptionHostMax ||
		len(x.Target) > exceptionTargetMax || len(x.Comment) > exceptionCommentMax {
		return fmt.Errorf("%w: campo demasiado largo", ErrExceptionInvalid)
	}
	if x.ExpiresAt < 0 {
		return fmt.Errorf("%w: caducidad inválida", ErrExceptionInvalid)
	}
	return nil
}

const exceptionColumns = "id, kind, host, target, comment, expires_at, created_at, hits, last_hit"

func scanException(scan func(...any) error) (Exception, error) {
	var x Exception
	err := scan(&x.ID, &x.Kind, &x.Host, &x.Target, &x.Comment, &x.ExpiresAt, &x.CreatedAt, &x.Hits, &x.LastHit)
	return x, err
}

// ListExceptions devuelve todas, activas y caducadas, las más nuevas primero.
func ListExceptions(d *db.DB) ([]Exception, error) {
	if d == nil {
		return nil, nil
	}
	rows, err := d.Query("SELECT " + exceptionColumns + " FROM alert_exceptions ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Exception{}
	for rows.Next() {
		x, err := scanException(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// GetException carga una por id.
func GetException(d *db.DB, id int64) (Exception, error) {
	if d == nil {
		return Exception{}, ErrExceptionNotFound
	}
	x, err := scanException(d.QueryRow("SELECT "+exceptionColumns+" FROM alert_exceptions WHERE id = ?", id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return Exception{}, ErrExceptionNotFound
	}
	return x, err
}

// CreateException valida, inserta y devuelve la fila con su id.
func CreateException(d *db.DB, in Exception) (Exception, error) {
	in.Kind = strings.TrimSpace(in.Kind)
	in.Host = strings.TrimSpace(in.Host)
	in.Target = strings.TrimSpace(in.Target)
	in.Comment = strings.TrimSpace(in.Comment)
	if err := ValidateException(in); err != nil {
		return Exception{}, err
	}
	in.CreatedAt = time.Now().UnixMilli()
	res, err := d.Exec(
		`INSERT INTO alert_exceptions (kind, host, target, comment, expires_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		in.Kind, in.Host, in.Target, in.Comment, in.ExpiresAt, in.CreatedAt)
	if err != nil {
		return Exception{}, err
	}
	in.ID, _ = res.LastInsertId()
	in.Hits = 0
	in.LastHit = 0
	return in, nil
}

// UpdateException cambia el ámbito y la caducidad. Los impactos se conservan.
func UpdateException(d *db.DB, id int64, in Exception) (Exception, error) {
	in.Kind = strings.TrimSpace(in.Kind)
	in.Host = strings.TrimSpace(in.Host)
	in.Target = strings.TrimSpace(in.Target)
	in.Comment = strings.TrimSpace(in.Comment)
	if err := ValidateException(in); err != nil {
		return Exception{}, err
	}
	res, err := d.Exec(
		`UPDATE alert_exceptions SET kind = ?, host = ?, target = ?, comment = ?, expires_at = ? WHERE id = ?`,
		in.Kind, in.Host, in.Target, in.Comment, in.ExpiresAt, id)
	if err != nil {
		return Exception{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Exception{}, ErrExceptionNotFound
	}
	return GetException(d, id)
}

// DeleteException borra una excepción.
func DeleteException(d *db.DB, id int64) error {
	res, err := d.Exec("DELETE FROM alert_exceptions WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrExceptionNotFound
	}
	return nil
}

// MatchException busca una excepción activa que case con el evento, suma un
// impacto y la devuelve.
func MatchException(d *db.DB, ev AlertEvent, now time.Time) (Exception, bool) {
	x, ok := findException(d, ev, now)
	if !ok {
		return Exception{}, false
	}
	x.Hits++
	x.LastHit = now.UnixMilli()
	_, _ = d.Exec("UPDATE alert_exceptions SET hits = hits + 1, last_hit = ? WHERE id = ?", x.LastHit, x.ID)
	return x, true
}

// findException busca una excepción activa que case con el evento, sin contar
// el impacto. El orden por id hace determinista el desempate.
func findException(d *db.DB, ev AlertEvent, now time.Time) (Exception, bool) {
	if d == nil {
		return Exception{}, false
	}
	rows, err := d.Query(
		"SELECT "+exceptionColumns+" FROM alert_exceptions WHERE expires_at = 0 OR expires_at > ? ORDER BY id",
		now.UnixMilli())
	if err != nil {
		return Exception{}, false
	}
	// La BD abre UNA sola conexión (db.go: SetMaxOpenConns(1)): el iterador
	// debe quedar cerrado al volver, o el UPDATE de MatchException se queda
	// esperando para siempre.
	defer rows.Close()
	for rows.Next() {
		x, err := scanException(rows.Scan)
		if err != nil {
			break
		}
		if x.matches(ev) {
			return x, true
		}
	}
	return Exception{}, false
}

func (x Exception) matches(ev AlertEvent) bool {
	if x.Kind != "" && !strings.EqualFold(x.Kind, ev.Type) {
		return false
	}
	if x.Host != "" && !exceptionHostMatches(x.Host, ev) {
		return false
	}
	if x.Target != "" && !exceptionTargetMatches(x.Target, ev) {
		return false
	}
	return true
}

// exceptionHostMatches casa con el router del evento o con la MAC que lleve
// en las variables (alertas de cliente).
func exceptionHostMatches(host string, ev AlertEvent) bool {
	if ev.RouterID != "" && strings.EqualFold(host, ev.RouterID) {
		return true
	}
	mac := ev.Vars["mac"]
	return mac != "" && strings.EqualFold(host, mac)
}

// exceptionTargetMatches casa con cualquier valor de las variables del
// evento (puerto, dominio, MAC, nombre...). El destino vacío casa con todo.
func exceptionTargetMatches(target string, ev AlertEvent) bool {
	for _, v := range ev.Vars {
		if strings.EqualFold(target, v) {
			return true
		}
	}
	return false
}
