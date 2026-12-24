// wan_stall.go - una dirección de la WAN que deja de medirse (#2449).
//
// NetPulse ya descarta lo implausiblemente ALTO: una tasa que no cabe en los
// cables del equipo no se guarda (#2410). Lo implausiblemente AUSENTE no lo
// miraba nadie, y resulta ser el caso que de verdad pasa desapercibido: la
// instancia auditada llevaba diecinueve días publicando 0,0 Mbps de bajada
// mientras la subida picaba a 593 Mbps, con la nota de salud en 100/100 y sin
// una sola alerta. De las noventa horas de la última semana con subida por
// encima de 20 Mbps, las noventa tenían la bajada por debajo de 0,5.
//
// La asimetría es el síntoma, y a veces se sabe la causa: cuando la unidad no
// ha resuelto de qué interfaz salen sus contadores y su línea es PPPoE sobre
// VLAN, es la firma de #2418 y el remedio es actualizar su agente, no revisar
// la línea. El aviso lo dice en ese caso en vez de mandar a nadie a mirar el
// router.
package adapters

import (
	"fmt"
	"strings"
	"time"

	"github.com/gnacho/netpulse/agent/probe"
	"github.com/gnacho/netpulse/server-go/internal/alerts"
)

const (
	// wanStallFloorMbps: por debajo de esto la dirección se considera no
	// medida. No es cero exacto a propósito: un contador parado puede dejar
	// un goteo de unos pocos kbps de tráfico de control.
	wanStallFloorMbps = 0.5
	// wanStallBusyMbps: tráfico en la otra dirección que hace la ausencia
	// significativa. Una línea doméstica en reposo tiene las dos direcciones
	// casi a cero y eso no prueba nada; veinte megas en un sentido con cero
	// en el otro no pasa en una línea sana.
	wanStallBusyMbps = 20
	// wanStallMinDuration/wanStallMinSamples: evidencia mínima antes de
	// abrir la boca. Deliberadamente conservadoras: esto vigila algo que
	// lleva días pasando, no necesita ser rápido, y una alerta que salta la
	// primera tarde que alguien sube un vídeo no la creería nadie.
	wanStallMinDuration = 6 * time.Hour
	wanStallMinSamples  = 12
)

// wanStallWatch es la evidencia acumulada de una dirección que no se mide.
type wanStallWatch struct {
	dir      string    // "down"|"up": la dirección ausente
	since    time.Time // primera muestra del episodio
	samples  int       // muestras con la otra dirección ocupada
	busyMbps float64   // lo más alto visto en la otra dirección
	open     bool      // el aviso ya está emitido
}

// mbpsOf traduce bps a Mbps. Devuelve (0, false) si no hay medida: un puntero
// nil NO es un cero, es una dirección que no se midió en ese sondeo, y
// confundir las dos cosas es justo el error que esta alerta persigue.
func mbpsOf(bps *float64) (float64, bool) {
	if bps == nil {
		return 0, false
	}
	return *bps / 1e6, true
}

// wanStallSourceSuspect: la unidad no ha resuelto de qué interfaz salen sus
// contadores y su línea es PPPoE sobre VLAN. Es la firma de #2418, donde el
// camino de vuelta de un flujo descargado al hardware no atraviesa ni el
// device lógico ni su VLAN y la bajada se publica como cero. Con la interfaz
// resuelta la causa es otra y no se acusa a la fuente.
func wanStallSourceSuspect(wi probe.WanInfo) bool {
	if wi.RateIface != "" {
		return false
	}
	if !strings.EqualFold(wi.Proto, "pppoe") {
		return false
	}
	return strings.Contains(wi.Port, ".")
}

// trackWanDirectionStall acumula evidencia y abre o cierra el episodio. Debe
// llamarse con l.mu tomado, igual que el resto de emisiones del sondeo.
func (l *Live) trackWanDirectionStall(cfg *RouterConfig, p *routerPolled, now time.Time) {
	if cfg == nil || p == nil || p.net == nil {
		return
	}
	rx, rxOK := mbpsOf(p.net.RxBps)
	tx, txOK := mbpsOf(p.net.TxBps)
	if !rxOK || !txOK {
		// Sin las dos direcciones no hay asimetría que juzgar. El estado se
		// conserva: un sondeo sin datos no es prueba de nada, ni a favor ni
		// en contra.
		return
	}
	w := l.wanStall[cfg.ID]
	// ¿Ha vuelto la dirección que faltaba? Entonces el episodio se acabó, lo
	// hubiéramos contado o no.
	if w != nil {
		back := rx
		if w.dir == "up" {
			back = tx
		}
		if back >= wanStallFloorMbps {
			delete(l.wanStall, cfg.ID)
			if w.open {
				l.emitWanDirectionRestored(cfg, w, now)
			}
			// Sin return: este mismo sondeo puede traer la noticia contraria
			// (la bajada vuelve y es la subida la que se queda a cero), y
			// descartarlo entero perdería esa primera muestra.
			w = nil
		}
	}
	// Evidencia nueva: una dirección por debajo del suelo con la otra
	// claramente ocupada.
	dir := ""
	busy := 0.0
	switch {
	case rx < wanStallFloorMbps && tx >= wanStallBusyMbps:
		dir, busy = "down", tx
	case tx < wanStallFloorMbps && rx >= wanStallBusyMbps:
		dir, busy = "up", rx
	default:
		// Ni prueba ni desmiente: la línea puede estar simplemente en reposo.
		return
	}
	if w == nil || w.dir != dir {
		w = &wanStallWatch{dir: dir, since: now}
		l.wanStall[cfg.ID] = w
	}
	w.samples++
	if busy > w.busyMbps {
		w.busyMbps = busy
	}
	if w.open || w.samples < wanStallMinSamples || now.Sub(w.since) < wanStallMinDuration {
		return
	}
	w.open = true
	l.emitWanDirectionStall(cfg, p, w, now)
}

// wanStallAlertID: ID estable por router y dirección. El aviso y su cierre son
// dos eventos distintos y el ID es lo que los separa en el feed (#2452).
func wanStallAlertID(routerID, dir string) string {
	return fmt.Sprintf("alert-wan-stall-%s-%s", routerID, dir)
}

func (l *Live) emitWanDirectionStall(cfg *RouterConfig, p *routerPolled, w *wanStallWatch, now time.Time) {
	name := cfg.Name
	if name == "" {
		name = cfg.Host
	}
	hours := int(now.Sub(w.since).Hours())
	result := "downloadStalled"
	if w.dir == "up" {
		result = "uploadStalled"
	}
	hint := alerts.HintWanDirectionStall
	if wanStallSourceSuspect(p.wanInfo) {
		hint = alerts.HintWanDirectionStallSource
	}
	busy := fmt.Sprintf("%.1f", w.busyMbps)
	desc := fmt.Sprintf("%s has not measured any download for %d h while the upload reached %s Mbps", name, hours, busy)
	if w.dir == "up" {
		desc = fmt.Sprintf("%s has not measured any upload for %d h while the download reached %s Mbps", name, hours, busy)
	}
	l.engine.EmitOrUpdate(AlertEvent{
		ID:       wanStallAlertID(cfg.ID, w.dir),
		Category: alerts.CatInternet,
		// La categoría de internet solo deja pasar lo urgente por defecto, y
		// una medida que lleva horas mintiendo merece pasar: todo lo que se
		// apoya en ella (la nota de salud, el pico del mes, el total) está
		// equivocado mientras tanto.
		Urgent:      true,
		Severity:    "warn",
		Title:       "Traffic in one direction is not being measured on " + name,
		Description: desc,
		Hint:        alerts.HintFor(hint),
		Type:        alerts.HintWanDirectionStall,
		// result/hint (#796/#2435): la interfaz traduce por clave, así que la
		// variante y la pista viajan como variables o la pantalla seguiría
		// enseñando el texto genérico por mucho que el servidor escriba otro.
		Vars: map[string]string{
			"router": name, "hours": fmt.Sprintf("%d", hours),
			"peer": busy, "result": result, "hint": hint,
		},
		Time: "just now", RouterID: cfg.ID,
	})
}

func (l *Live) emitWanDirectionRestored(cfg *RouterConfig, w *wanStallWatch, now time.Time) {
	name := cfg.Name
	if name == "" {
		name = cfg.Host
	}
	hours := int(now.Sub(w.since).Hours())
	result := "downloadRestored"
	if w.dir == "up" {
		result = "uploadRestored"
	}
	// Resolves solo enlaza el cierre con su aviso: quien lo cierra es Resolve.
	l.engine.Resolve(wanStallAlertID(cfg.ID, w.dir))
	l.engine.EmitOrUpdate(AlertEvent{
		ID:       wanStallAlertID(cfg.ID, w.dir) + "-ok",
		Category: alerts.CatInternet, Urgent: false, Severity: "ok",
		Title:       "Traffic is being measured again on " + name,
		Description: fmt.Sprintf("%s is reporting both directions again after %d h", name, hours),
		Type:        alerts.TypeWanDirectionRestored,
		Vars: map[string]string{
			"router": name, "hours": fmt.Sprintf("%d", hours), "result": result,
		},
		Resolves: []string{wanStallAlertID(cfg.ID, w.dir)},
		Time:     "just now", RouterID: cfg.ID,
	})
}
