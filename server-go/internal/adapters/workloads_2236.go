package adapters

import (
	"time"

	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/logonce"
)

// El censo de workloads llega de un pusher y se guarda tal cual (#2227). Un
// pusher roto, o un token comprometido, puede mandar un censo enorme, y un
// censo sin caducidad sigue pintado cuando el pusher lleva media hora muerto
// (#2236). El servidor recorta y caduca; el contrato no cambia.
const (
	workloadsMaxItems = 256
	workloadsMaxField = 128 // runas por campo de texto
	workloadsTTL      = 15 * time.Minute
)

// workloadsWarn avisa una vez por unidad cuando hay que recortar.
var workloadsWarn = logonce.New("[netpulse:workloads] ")

// capWorkloads devuelve una copia recortada de la sección: como mucho
// workloadsMaxItems items y workloadsMaxField runas por campo. No muta la
// original (el payload publicado viaja a otras goroutines, #2171) y devuelve
// cuántos items se descartaron y cuántos campos se acortaron.
func capWorkloads(w *probe.Workloads) (*probe.Workloads, int, int) {
	if w == nil {
		return nil, 0, 0
	}
	out := &probe.Workloads{
		Parent:    truncRunes(w.Parent, workloadsMaxField),
		NodeRole:  truncRunes(w.NodeRole, workloadsMaxField),
		NodeReady: truncRunes(w.NodeReady, workloadsMaxField),
	}
	items := w.Items
	dropped := 0
	if len(items) > workloadsMaxItems {
		dropped = len(items) - workloadsMaxItems
		items = items[:workloadsMaxItems]
	}
	out.Items = make([]probe.WorkloadItem, 0, len(items))
	truncated := 0
	for _, it := range items {
		c := probe.WorkloadItem{
			ID:    truncRunes(it.ID, workloadsMaxField),
			Name:  truncRunes(it.Name, workloadsMaxField),
			Kind:  truncRunes(it.Kind, workloadsMaxField),
			State: truncRunes(it.State, workloadsMaxField),
		}
		if c.ID != it.ID || c.Name != it.Name || c.Kind != it.Kind || c.State != it.State {
			truncated++
		}
		out.Items = append(out.Items, c)
	}
	return out, dropped, truncated
}

// truncRunes corta por runas, no por bytes: un nombre con acentos no puede
// quedar partido a la mitad.
func truncRunes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// freshWorkloads devuelve nil cuando el censo tiene más de workloadsTTL sin
// un sondeo nuevo: un panel con datos de ayer es peor que un panel vacío.
func freshWorkloads(w *probe.Workloads, polledAt, nowMs int64) *probe.Workloads {
	if w == nil {
		return nil
	}
	if polledAt <= 0 || nowMs-polledAt > int64(workloadsTTL/time.Millisecond) {
		return nil
	}
	return w
}
