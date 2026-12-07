package adapters

import "testing"

// #2269: la tarjeta Router expone el sitio configurado de la unidad. El dato
// viaja con el sondeo (online) y también con la reconstrucción offline.
func TestRouterExposesSite(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	cfg := RouterConfig{ID: "rt2", Name: "rt2", Host: "192.168.1.2", Site: "Casa"}

	p := &routerPolled{cfg: cfg, agentKind: "native"}
	if r := l.buildRouter(p, nil); r.Site != "Casa" {
		t.Fatalf("buildRouter Site = %q, esperaba %q", r.Site, "Casa")
	}
	if r := l.offlineRouter(cfg); r.Site != "Casa" {
		t.Fatalf("offlineRouter Site = %q, esperaba %q", r.Site, "Casa")
	}
}
