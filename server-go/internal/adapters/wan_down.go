// wan_down.go - "Internet down" y su cierre, "Internet is back" (#335).
package adapters

import (
	"fmt"
	"strconv"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/alerts"
)

// trackWanDown detecta "WAN/Internet caído" (category internet, urgent true,
// critical - SPEC-ALERTAS §1): el router responde pero su ping a internet da
// 100 % de pérdida en 2 sondeos seguidos. La primera lectura con respuesta
// cierra la alerta y avisa de la vuelta. Debe llamarse con l.mu tomado.
func (l *Live) trackWanDown(cfg *RouterConfig, p *routerPolled, now time.Time) {
	key := cfg.ID + ":wan"
	if p == nil || p.lossPct == nil {
		// Sin medida no se sabe si ha vuelto: la caída abierta sigue abierta.
		l.wanDown[cfg.ID] = 0
		return
	}
	if *p.lossPct < 100 {
		l.wanDown[cfg.ID] = 0
		if l.lastStatus[key] != "up" {
			l.lastStatus[key] = "up"
			l.closeWanDown(cfg, now)
		}
		return
	}
	if l.wanDown[cfg.ID] == 0 {
		l.wanDownSince[cfg.ID] = now
	}
	l.wanDown[cfg.ID]++
	if l.wanDown[cfg.ID] < 2 || l.lastStatus[key] == "down" {
		return
	}
	l.lastStatus[key] = "down"
	if len(l.openWanDown(cfg.ID)) > 0 {
		return // el servidor se reinició durante la caída: ya está avisada
	}
	l.engine.Emit(AlertEvent{
		ID:       fmt.Sprintf("alert-wan-%s-%d", cfg.ID, now.UnixMilli()),
		Category: alerts.CatInternet, Urgent: true,
		Severity:    "critical",
		Title:       "Internet down",
		Description: fmt.Sprintf("%s responds but cannot reach the internet (100%% packet loss)", wanName(cfg)),
		Hint:        alerts.HintFor(alerts.HintWanDown),
		Type:        alerts.HintWanDown,
		Vars: map[string]string{
			"router": wanName(cfg),
			"since":  strconv.FormatInt(l.wanDownSince[cfg.ID].Unix(), 10),
		},
		Time: "just now", RouterID: cfg.ID,
	})
}

// closeWanDown resuelve las caídas abiertas del router y avisa de la vuelta.
// Parte del registro y no de la memoria, así que también cierra las que
// quedaron abiertas antes de un reinicio.
func (l *Live) closeWanDown(cfg *RouterConfig, now time.Time) {
	for i, ev := range l.openWanDown(cfg.ID) {
		l.engine.Resolve(ev.ID)
		// Las alertas de versiones anteriores no llevan "since" y nunca se
		// cerraban: pueden ser de hace días, así que se cierran sin aviso.
		since, err := strconv.ParseInt(ev.Vars["since"], 10, 64)
		if i > 0 || err != nil {
			continue
		}
		dur := wanOutageLength(now.Sub(time.Unix(since, 0)))
		// Urgente para que llegue a quien recibió la caída: es el nivel de
		// serie de la categoría. Sin dedup: lo hace el propio episodio.
		l.engine.EmitNoDedup(AlertEvent{
			ID:       ev.ID + "-ok",
			Category: alerts.CatInternet, Urgent: true, Severity: "ok",
			Title:       "Internet is back",
			Description: fmt.Sprintf("%s reaches the internet again after %s", wanName(cfg), dur),
			Type:        alerts.TypeWanRestored,
			Vars:        map[string]string{"router": wanName(cfg), "duration": dur},
			Resolves:    []string{ev.ID},
			Time:        "just now", RouterID: cfg.ID,
		})
	}
}

// openWanDown: caídas sin resolver del router, de más reciente a más antigua.
// Se mira RouterID porque el prefijo de "gw" también casa con "gw-2".
func (l *Live) openWanDown(routerID string) []AlertEvent {
	var out []AlertEvent
	for _, ev := range l.engine.OpenWithPrefix("alert-wan-" + routerID + "-") {
		if ev.RouterID == routerID && ev.Type == alerts.HintWanDown {
			out = append(out, ev)
		}
	}
	return out
}

func wanName(cfg *RouterConfig) string {
	if cfg.Name != "" {
		return cfg.Name
	}
	return cfg.Host
}

// wanOutageLength redondea a minutos, que es cada cuánto se mide.
func wanOutageLength(d time.Duration) string {
	m := max(int(d.Round(time.Minute)/time.Minute), 1)
	if m < 60 {
		return fmt.Sprintf("%d min", m)
	}
	if m%60 == 0 {
		return fmt.Sprintf("%d h", m/60)
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}
