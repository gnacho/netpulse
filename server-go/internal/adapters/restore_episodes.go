// restore_episodes.go - episodios de alerta abiertos que sobreviven a un
// reinicio (#2529).
//
// El registro de alertas se persiste, pero el seguimiento que decide cuándo
// cerrarlas vive en memoria. Las de ID estable se cierran consultando
// engine.Has. Las de aquí necesitan además su estado: sin él, la señal débil
// abría otra alerta tras cada reinicio y la anterior quedaba abierta.
package adapters

import (
	"strconv"
	"strings"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/alerts"
)

// restoreOpenEpisodes reconstruye el seguimiento desde las alertas abiertas.
// Se llama una vez desde NewLive, antes de que haya sondeos.
func (l *Live) restoreOpenEpisodes() {
	// alert-weak-<mac>-<ms>. Llegan de más reciente a más antigua: si una MAC
	// tiene varias, manda la última y las demás son restos de reinicios.
	for _, ev := range l.engine.OpenWithPrefix("alert-weak-") {
		rest := strings.TrimPrefix(ev.ID, "alert-weak-")
		i := strings.LastIndexByte(rest, '-')
		if i < 0 {
			continue
		}
		openTs, err := strconv.ParseInt(rest[i+1:], 10, 64)
		if err != nil {
			continue // alert-weak-<mac>-ok: es un cierre
		}
		mac, ok := macaddr.ParseOrWarn(macWarn, "alert_log.weak", rest[:i])
		if !ok {
			continue
		}
		if l.weakStates[mac].OpenID != "" {
			l.engine.Resolve(ev.ID)
			continue
		}
		l.weakStates[mac] = alerts.WeakSignalState{OpenID: ev.ID, OpenTs: openTs, LastFire: openTs}
	}

	for _, ev := range l.engine.OpenWithPrefix("alert-ssid-impostor-") {
		if mac, ok := macaddr.ParseOrWarn(macWarn, "alert_log.impostor", strings.TrimPrefix(ev.ID, "alert-ssid-impostor-")); ok {
			l.impostorActive[mac] = ev.ID
		}
	}

	// alert-wan-stall-<router>-<down|up>. Un router solo tiene una dirección
	// parada a la vez, así que otra más antigua ya había vuelto.
	for _, ev := range l.engine.OpenWithPrefix("alert-wan-stall-") {
		dir := ev.ID[strings.LastIndexByte(ev.ID, '-')+1:]
		if ev.RouterID == "" || (dir != "down" && dir != "up") {
			continue
		}
		if l.wanStall[ev.RouterID] != nil {
			l.engine.Resolve(ev.ID)
			continue
		}
		hours, _ := strconv.Atoi(ev.Vars["hours"])
		l.wanStall[ev.RouterID] = &wanStallWatch{
			dir: dir, open: true,
			since: time.Unix(ev.Ts, 0).Add(-time.Duration(hours) * time.Hour),
		}
	}
}
