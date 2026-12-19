// rekey.go: mover una serie a otra clave sin perder el histórico (#2417).
//
// Las series del colector cuelgan de la clave textual de metrics, y esa clave
// lleva el nombre del target. Renombrar un router cambiaba el nombre, así que
// la serie viva se cortaba y nacía otra: el histórico anterior quedaba
// inalcanzable, con sus buckets apuntando a una métrica que ya nadie consulta.
//
// RekeyMetric reata una clave a otra. Si la clave destino no existe es un
// renombrado puro y el metric_id no cambia, así que samples, buckets y daily
// siguen donde estaban. Si ya existe (el caso de un router cuyo id coincide
// con un nombre que tuvo antes) se fusionan las dos series en la destino, y
// los buckets que caigan en el mismo instante se combinan en vez de perderse.
package timeseries

import (
	"database/sql"
	"errors"
	"fmt"
)

// Rekey describe lo que hizo RekeyMetric, para poder registrarlo y para que
// los tests comprueben el camino tomado y no solo el resultado.
type Rekey struct {
	From    string
	To      string
	Renamed bool  // la destino no existía: cambió la clave, mismo metric_id
	Merged  bool  // la destino existía: se fusionaron dos series
	Buckets int64 // buckets movidos desde la serie origen (solo en fusión)
	Daily   int64 // filas diarias movidas (solo en fusión)
	Samples int64 // muestras crudas movidas (solo en fusión)
}

// Done dice si hubo algo que hacer. Una clave origen inexistente no es un
// error: el caso normal es arrancar con la migración ya aplicada.
func (r Rekey) Done() bool { return r.Renamed || r.Merged }

// RekeyMetric mueve la serie de from a to. Es idempotente: si from no existe
// no toca nada y devuelve un Rekey vacío.
//
// Debe llamarse antes de registrar métricas y de escribir muestras. Aun así
// reasigna el buffer en memoria, porque una muestra pendiente de la serie
// origen apuntaría a un metric_id que la fusión borra.
func (t *TimeSeries) RekeyMetric(from, to string) (Rekey, error) {
	res := Rekey{From: from, To: to}
	if from == "" || to == "" || from == to {
		return res, nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	fromID, err := t.metricIDLocked(from)
	if err != nil {
		return res, err
	}
	if fromID == 0 {
		return res, nil // nada que mover
	}
	toID, err := t.metricIDLocked(to)
	if err != nil {
		return res, err
	}

	tx, err := t.db.Begin()
	if err != nil {
		return res, err
	}
	defer func() { _ = tx.Rollback() }()

	if toID == 0 {
		// Renombrado puro: el histórico no se mueve, solo cambia la etiqueta.
		if _, err := tx.Exec("UPDATE metrics SET key = ? WHERE id = ?", to, fromID); err != nil {
			return res, fmt.Errorf("renombrar %s -> %s: %w", from, to, err)
		}
		if err := tx.Commit(); err != nil {
			return res, err
		}
		res.Renamed = true
		t.renameCacheLocked(from, to)
		return res, nil
	}

	// Fusión. El orden importa: primero se copian los agregados a la serie
	// destino y después se borra la origen, para que un fallo a mitad deje la
	// transacción entera fuera y no media serie.
	if res.Buckets, err = mergeRollup(tx, "buckets", "bucket_ts", fromID, toID); err != nil {
		return res, err
	}
	if res.Daily, err = mergeRollup(tx, "daily", "date", fromID, toID); err != nil {
		return res, err
	}
	sr, err := tx.Exec("UPDATE samples SET metric_id = ? WHERE metric_id = ?", toID, fromID)
	if err != nil {
		return res, fmt.Errorf("mover samples de %s: %w", from, err)
	}
	res.Samples, _ = sr.RowsAffected()
	if _, err := tx.Exec("DELETE FROM buckets WHERE metric_id = ?", fromID); err != nil {
		return res, err
	}
	if _, err := tx.Exec("DELETE FROM daily WHERE metric_id = ?", fromID); err != nil {
		return res, err
	}
	if _, err := tx.Exec("DELETE FROM metrics WHERE id = ?", fromID); err != nil {
		return res, fmt.Errorf("borrar la metrica origen %s: %w", from, err)
	}
	if err := tx.Commit(); err != nil {
		return res, err
	}
	res.Merged = true
	t.dropCacheLocked(from)
	t.retargetBufferLocked(fromID, toID)
	return res, nil
}

// mergeRollup copia las filas agregadas de una tabla de rollup a la serie
// destino. Las que coinciden en el mismo instante se combinan: n y sum suman,
// min y max se extienden y avg se recalcula desde el total, porque promediar
// dos medias de distinto tamaño daría un número que no significa nada.
func mergeRollup(tx *sql.Tx, table, tsCol string, fromID, toID int64) (int64, error) {
	q := fmt.Sprintf(`INSERT INTO %[1]s (%[2]s, metric_id, n, min, max, avg, sum)
	                  SELECT %[2]s, ?, n, min, max, avg, sum FROM %[1]s WHERE metric_id = ?
	                  ON CONFLICT(metric_id, %[2]s) DO UPDATE SET
	                    n   = %[1]s.n + excluded.n,
	                    min = min(%[1]s.min, excluded.min),
	                    max = max(%[1]s.max, excluded.max),
	                    sum = %[1]s.sum + excluded.sum,
	                    avg = (%[1]s.sum + excluded.sum) / (%[1]s.n + excluded.n)`, table, tsCol)
	r, err := tx.Exec(q, toID, fromID)
	if err != nil {
		return 0, fmt.Errorf("fusionar %s: %w", table, err)
	}
	n, _ := r.RowsAffected()
	return n, nil
}

// metricIDLocked resuelve una clave a su id, o 0 si no existe.
func (t *TimeSeries) metricIDLocked(key string) (int64, error) {
	var id int64
	err := t.db.QueryRow("SELECT id FROM metrics WHERE key = ?", key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("buscar la metrica %s: %w", key, err)
	}
	return id, nil
}

func (t *TimeSeries) renameCacheLocked(from, to string) {
	if m, ok := t.metrics[from]; ok {
		delete(t.metrics, from)
		m.Key = to
		t.metrics[to] = m
	}
}

func (t *TimeSeries) dropCacheLocked(from string) {
	delete(t.metrics, from)
}

// retargetBufferLocked reapunta las muestras aún sin volcar: la fusión borra
// el metric_id origen y la inserción fallaría por clave foránea.
func (t *TimeSeries) retargetBufferLocked(fromID, toID int64) {
	for i := range t.buffer {
		if t.buffer[i].metricID == fromID {
			t.buffer[i].metricID = toID
		}
	}
	if v, ok := t.lastGood[fromID]; ok {
		delete(t.lastGood, fromID)
		if _, exists := t.lastGood[toID]; !exists {
			t.lastGood[toID] = v
		}
	}
}
