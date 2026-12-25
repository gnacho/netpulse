package adapters

import (
	"log"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
)

const (
	maxModems      = 8
	maxCarriers    = 16
	maxModemString = 64
)

// capModems acota lo que manda un agente antes de guardarlo o servirlo:
// cualquiera con un token de agente puede mandar lo que quiera, y el nombre
// del módem acaba de clave en la base de datos. Copia, no toca el payload,
// que otras goroutines leen.
func capModems(in []probe.Modem) []probe.Modem {
	var out []probe.Modem
	for _, m := range in {
		if m.Name == "" || len(m.Name) > maxModemString || len(out) == maxModems {
			continue
		}
		for _, s := range []*string{&m.State, &m.Rat, &m.Manufacturer, &m.Model, &m.Firmware,
			&m.SimName, &m.Apn, &m.SimBlocked, &m.Operator} {
			if r := []rune(*s); len(r) > maxModemString {
				*s = string(r[:maxModemString])
			}
		}
		if len(m.Carriers) > maxCarriers {
			m.Carriers = m.Carriers[:maxCarriers:maxCarriers]
		}
		out = append(out, m)
	}
	return out
}

// recordModemSamples guarda una lectura de los módems de la unidad.
func (l *Live) recordModemSamples(routerID string, modems []probe.Modem, ts time.Time) {
	if l.db == nil || l.db.ModemSeries == nil {
		return
	}
	for _, m := range modems {
		if err := l.db.ModemSeries.Record(routerID, ts, m); err != nil {
			log.Printf("[netpulse] modem series of %s: %v", routerID, err)
			return
		}
	}
}
