package adapters

import (
	"testing"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
)

// #2570: mismo router (un controlador que habla por varios APs), otro AP: el
// detector de roams escribe el salto con el AP nuevo, que sale de apBssid.
func TestRoamBetweenAPsOfOneRouterIsRecorded(t *testing.T) {
	d := openLiveTestDB(t)
	l := NewLive(nil, d, nil, nil)
	mac := macaddr.MustParse("A8:BB:CC:DD:EE:10")
	if _, err := d.Exec(
		`INSERT INTO device_attrib (mac, router_id, band, signal_dbm, ap, last_seen) VALUES (?, ?, ?, ?, ?, ?)`,
		mac, "unifi", "5 GHz", -60, "74:AC:B9:00:00:01", time.Now().UnixMilli()-2000); err != nil {
		t.Fatalf("seed device_attrib: %v", err)
	}
	polled := map[string]*routerPolled{
		"unifi": {cfg: RouterConfig{ID: "unifi", Name: "Controlador"},
			wireless: map[macaddr.MAC]WirelessClient{
				mac: {SignalDbm: -58, Band: "5 GHz", ApBssid: "74:ac:b9:00:00:02"},
			}},
	}
	l.buildDevices(polled, "")
	var routerID, ap, detail string
	if err := d.QueryRow(`SELECT router_id, COALESCE(ap,''), COALESCE(detail,'') FROM roam_events WHERE mac = ?`, mac).
		Scan(&routerID, &ap, &detail); err != nil {
		t.Fatalf("sin evento de roam: %v", err)
	}
	if routerID != "unifi" || ap != "74:AC:B9:00:00:02" || detail != "roamed from 74:AC:B9:00:00:01 to 74:AC:B9:00:00:02" {
		t.Fatalf("evento = %s / %s / %s", routerID, ap, detail)
	}
	// El mismo AP en el siguiente ciclo no repite el evento, y la memoria
	// queda en el AP nuevo.
	l.buildDevices(polled, "")
	var n int
	if err := d.QueryRow(`SELECT COUNT(*) FROM roam_events WHERE mac = ?`, mac).Scan(&n); err != nil || n != 1 {
		t.Fatalf("eventos = %d (%v), quiero 1", n, err)
	}
	if err := d.QueryRow(`SELECT COALESCE(ap,'') FROM device_attrib WHERE mac = ?`, mac).Scan(&ap); err != nil || ap != "74:AC:B9:00:00:02" {
		t.Fatalf("device_attrib.ap = %q (%v), quiero el AP nuevo", ap, err)
	}
}
