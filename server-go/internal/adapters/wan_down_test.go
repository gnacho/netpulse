package adapters

import (
	"testing"
	"time"

	"github.com/gnacho/netpulse/server-go/internal/alerts"
)

func wanTick(l *Live, id string, loss *float64, at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.trackWanDown(&RouterConfig{ID: id, Name: id}, &routerPolled{lossPct: loss}, at)
}

func TestWanBackClosesTheOutage(t *testing.T) {
	l := liveTestLive()
	none, all := 0.0, 100.0
	at := time.Now().Add(-2 * time.Hour)
	wanTick(l, "gw", &none, at)
	if n := len(l.engine.List()); n != 0 {
		t.Fatalf("the first good reading is no news: %d alerts", n)
	}
	wanTick(l, "gw", &all, at)
	wanTick(l, "gw", &all, at.Add(time.Minute))
	down := l.openWanDown("gw")
	if len(down) != 1 {
		t.Fatalf("open outages: %+v", down)
	}
	wanTick(l, "gw", nil, at.Add(2*time.Minute))
	if len(l.openWanDown("gw")) != 1 {
		t.Fatal("no reading is not a recovery")
	}
	wanTick(l, "gw", &none, at.Add(65*time.Minute))
	list := l.engine.List()
	if len(list) != 1 || list[0].Type != alerts.TypeWanRestored || !list[0].Urgent {
		t.Fatalf("expected only the closing alert: %+v", list)
	}
	if list[0].Vars["duration"] != "1 h 5 min" || len(list[0].Resolves) != 1 || list[0].Resolves[0] != down[0].ID {
		t.Fatalf("closing alert: %+v", list[0])
	}
	wanTick(l, "gw", &none, at.Add(66*time.Minute))
	// A second outage right after must be announced at both ends too.
	for i, loss := range []*float64{&all, &all, &none} {
		wanTick(l, "gw", loss, at.Add(time.Duration(67+i)*time.Minute))
	}
	if n := len(l.engine.List()); n != 2 {
		t.Fatalf("second outage: %d alerts, want 2", n)
	}
}

func TestWanOutageSurvivesARestart(t *testing.T) {
	l := liveTestLive()
	none, all := 0.0, 100.0
	at := time.Now().Add(-time.Hour)
	wanTick(l, "gw", &all, at)
	wanTick(l, "gw", &all, at.Add(time.Minute))
	restart := func() {
		l.wanDown, l.wanDownSince, l.lastStatus = map[string]int{}, map[string]time.Time{}, map[string]string{}
	}
	restart()
	wanTick(l, "gw", &all, at.Add(5*time.Minute))
	wanTick(l, "gw", &all, at.Add(6*time.Minute))
	if n := len(l.openWanDown("gw")); n != 1 {
		t.Fatalf("the same outage was announced again: %d", n)
	}
	restart()
	wanTick(l, "gw", &none, at.Add(10*time.Minute))
	if list := l.engine.List(); len(list) != 1 || list[0].Vars["duration"] != "10 min" {
		t.Fatalf("closing alert: %+v", list)
	}
}

// Alerts from older versions never closed, so their age says nothing.
func TestWanDownWithoutStartClosesQuietly(t *testing.T) {
	l := liveTestLive()
	none := 0.0
	for _, id := range []string{"gw", "gw-2"} {
		l.engine.Emit(AlertEvent{ID: "alert-wan-" + id + "-1", Category: alerts.CatInternet, Urgent: true,
			Severity: "critical", Title: "Internet down", Type: alerts.HintWanDown, RouterID: id})
	}
	wanTick(l, "gw", &none, time.Now())
	if list := l.engine.List(); len(list) != 1 || list[0].RouterID != "gw-2" {
		t.Fatalf("only the other router's alert should remain: %+v", list)
	}
}
