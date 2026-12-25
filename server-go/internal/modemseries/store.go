// Package modemseries: señal de los módems móviles en el tiempo (#2408).
//
// El agente lee el módem cada dos minutos y solo entonces manda la sección,
// así que cada sección que llega es una muestra. Se guarda una fila por
// tecnología (LTE y 5G) porque son dos enlaces distintos con su propia celda.
//
// Retención: raw 30 días y después una fila por día. Nada de identificadores
// de la SIM ni del equipo: el agente no los lee y aquí no hay dónde meterlos.
package modemseries

import (
	"database/sql"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
)

const (
	// RawRetention cubre las vistas de 24 h, 7 días y 30 días.
	RawRetention = 30 * 24 * time.Hour
	// maxPoints acota la respuesta: por encima se promedia por tramos.
	maxPoints = 360
)

// Techs son las tecnologías que se guardan, como las nombra la API.
var Techs = []string{"lte", "nr"}

// Signal es la señal de una tecnología. Punteros porque un cero es una
// lectura válida (0 dB de SINR) y no una ausencia.
type Signal struct {
	RsrpDbm  *float64 `json:"rsrpDbm,omitempty"`
	RsrqDb   *float64 `json:"rsrqDb,omitempty"`
	SinrDb   *float64 `json:"sinrDb,omitempty"`
	RssiDbm  *float64 `json:"rssiDbm,omitempty"`
	WidthMHz *float64 `json:"widthMhz,omitempty"`
}

func (s *Signal) fields() []**float64 {
	return []**float64{&s.RsrpDbm, &s.RsrqDb, &s.SinrDb, &s.RssiDbm, &s.WidthMHz}
}

func (s *Signal) empty() bool {
	for _, f := range s.fields() {
		if *f != nil {
			return false
		}
	}
	return true
}

// Point es un instante de la serie. Sin una tecnología, su campo no va.
type Point struct {
	TS  int64   `json:"ts"`
	Lte *Signal `json:"lte,omitempty"`
	Nr  *Signal `json:"nr,omitempty"`
}

// Store guarda las series de módems.
type Store struct {
	db *sql.DB
}

const columns = "rsrp, rsrq, sinr, rssi, width_mhz"

// SchemaSQL devuelve el DDL de las dos tablas.
func SchemaSQL() string {
	return `
CREATE TABLE IF NOT EXISTS modem_series_raw (
  router_id TEXT NOT NULL,
  modem TEXT NOT NULL,
  tech TEXT NOT NULL,
  ts INTEGER NOT NULL,
  rsrp REAL, rsrq REAL, sinr REAL, rssi REAL, width_mhz REAL,
  PRIMARY KEY (router_id, modem, tech, ts)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS idx_modem_series_raw_ts ON modem_series_raw(ts);

CREATE TABLE IF NOT EXISTS modem_series_daily (
  router_id TEXT NOT NULL,
  modem TEXT NOT NULL,
  tech TEXT NOT NULL,
  ts INTEGER NOT NULL,
  rsrp REAL, rsrq REAL, sinr REAL, rssi REAL, width_mhz REAL,
  PRIMARY KEY (router_id, modem, tech, ts)
) WITHOUT ROWID;
`
}

// NewStore crea el store y aplica el esquema.
func NewStore(db *sql.DB) (*Store, error) {
	if _, err := db.Exec(SchemaSQL()); err != nil {
		return nil, fmt.Errorf("modem_series schema: %w", err)
	}
	return &Store{db: db}, nil
}

// within descarta lo que no puede ser una medida: un firmware sin lectura
// contesta con valores de relleno (0, -32768) que hundirían la gráfica.
func within(v *float64, lo, hi float64) *float64 {
	if v == nil || *v < lo || *v > hi {
		return nil
	}
	return v
}

// signalOf junta la celda servidora de una tecnología con el ancho que suman
// sus portadoras activas. Sin lista de portadoras vale el de la celda.
func signalOf(cell *probe.CellSignal, carriers []probe.Carrier, tech string) Signal {
	var out Signal
	var width float64
	for _, c := range carriers {
		if c.Active && techOf(c.Rat) == tech {
			width += c.WidthMHz
		}
	}
	if cell != nil {
		out.RsrpDbm = within(cell.RsrpDbm, -200, -1)
		out.RsrqDb = within(cell.RsrqDb, -60, 30)
		out.SinrDb = within(cell.SinrDb, -40, 60)
		out.RssiDbm = within(cell.RssiDbm, -200, -1)
		if width == 0 {
			width = cell.WidthMHz
		}
	}
	if width > 0 && width < 5000 {
		out.WidthMHz = &width
	}
	return out
}

func techOf(rat string) string {
	switch r := strings.ToLower(rat); {
	case strings.Contains(r, "nr"), strings.Contains(r, "5g"):
		return "nr"
	case strings.Contains(r, "lte"), strings.Contains(r, "4g"):
		return "lte"
	}
	return ""
}

// Record guarda la lectura de un módem. Una tecnología sin medidas no deja
// fila: el hueco en la gráfica es la información.
func (s *Store) Record(routerID string, ts time.Time, m probe.Modem) error {
	if routerID == "" || m.Name == "" || ts.UnixMilli() <= 0 {
		return nil
	}
	serving := m.Serving
	if serving == nil {
		serving = &probe.ServingCells{}
	}
	cells := map[string]*probe.CellSignal{"lte": serving.Lte, "nr": serving.Nr}
	for _, tech := range Techs {
		sig := signalOf(cells[tech], m.Carriers, tech)
		if sig.empty() {
			continue
		}
		if _, err := s.db.Exec(`INSERT OR REPLACE INTO modem_series_raw
			(router_id, modem, tech, ts, `+columns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			routerID, m.Name, tech, ts.UnixMilli(),
			sig.RsrpDbm, sig.RsrqDb, sig.SinrDb, sig.RssiDbm, sig.WidthMHz); err != nil {
			return err
		}
	}
	return nil
}

// Series devuelve la serie de un módem en [from, to] y el ancho de cada tramo
// en segundos. Hasta la retención raw sale del detalle, promediado si hace
// falta; más atrás sale de las filas diarias.
func (s *Store) Series(routerID, modem string, from, to time.Time) ([]Point, int64, error) {
	table, step := "modem_series_raw", int64(1)
	if span := to.Sub(from); span > RawRetention+24*time.Hour {
		table, step = "modem_series_daily", (24 * time.Hour).Milliseconds()
	} else if s := span.Milliseconds() / maxPoints; s > (2 * time.Minute).Milliseconds() {
		step = s
	}
	rows, err := s.db.Query(`SELECT tech, MIN(ts),
		AVG(rsrp), AVG(rsrq), AVG(sinr), AVG(rssi), AVG(width_mhz)
		FROM `+table+`
		WHERE router_id = ? AND modem = ? AND ts >= ? AND ts <= ?
		GROUP BY tech, ts / ? ORDER BY 2`,
		routerID, modem, from.UnixMilli(), to.UnixMilli(), step)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	byBucket := map[int64]*Point{}
	for rows.Next() {
		var tech string
		var ts int64
		var sig Signal
		dest := []any{&tech, &ts}
		for _, f := range sig.fields() {
			dest = append(dest, f)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, 0, err
		}
		p := byBucket[ts/step]
		if p == nil {
			p = &Point{TS: ts}
			byBucket[ts/step] = p
		}
		if tech == "nr" {
			p.Nr = &sig
		} else {
			p.Lte = &sig
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	out := make([]Point, 0, len(byBucket))
	for _, p := range byBucket {
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TS < out[j].TS })
	return out, step / 1000, nil
}

// NightlyJob resume los días cerrados y purga el detalle fuera de retención.
// Si el resumen falla no se purga nada: se reintenta a la noche siguiente.
func (s *Store) NightlyJob() {
	if err := s.rollup(time.Now()); err != nil {
		log.Printf("[netpulse:modemseries] nightly rollup error: %v", err)
	}
}

func (s *Store) rollup(now time.Time) error {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if _, err := s.db.Exec(`INSERT OR REPLACE INTO modem_series_daily
		(router_id, modem, tech, ts, `+columns+`)
		SELECT router_id, modem, tech,
			CAST(strftime('%s', strftime('%Y-%m-%d', ts / 1000, 'unixepoch', 'localtime'), 'utc') AS INTEGER) * 1000 AS day,
			AVG(rsrp), AVG(rsrq), AVG(sinr), AVG(rssi), AVG(width_mhz)
		FROM modem_series_raw WHERE ts < ?
		GROUP BY router_id, modem, tech, day`, today.UnixMilli()); err != nil {
		return err
	}
	// Se purga por días enteros. Con un corte a media jornada, el resumen de
	// la noche siguiente pisaría el del día con solo la mitad que quedara.
	cutoff := today.Add(-RawRetention)
	cutoff = time.Date(cutoff.Year(), cutoff.Month(), cutoff.Day(), 0, 0, 0, 0, now.Location())
	_, err := s.db.Exec("DELETE FROM modem_series_raw WHERE ts < ?", cutoff.UnixMilli())
	return err
}
