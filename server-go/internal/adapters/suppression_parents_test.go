package adapters

import (
	"errors"
	"testing"

	"github.com/gnacho/netpulse/server-go/internal/alerts"
)

// Flota de la casa de la familia: gateway de aquí, un AP de aquí, y al otro
// extremo del túnel una unidad que enruta su LAN con dos APs detrás.
func flotaDosSitios() []Router {
	return []Router{
		{ID: "gw", Name: "Flint2", RoleBadge: "Principal", Site: "Casa", LanSubnet: "192.168.1.0/24"},
		{ID: "salon", Name: "Salón", RoleBadge: "AP", Site: "Casa"},
		{ID: "fam-gw", Name: "Familia", RoleBadge: "Principal", Site: "Casa familia", LanSubnet: "192.168.20.0/24"},
		{ID: "fam-ap1", Name: "Familia planta 1", RoleBadge: "AP", Site: "Casa familia"},
		{ID: "fam-ap2", Name: "Familia garaje", RoleBadge: "AP", Site: "Casa familia"},
	}
}

func tunelA(ids ...string) *WireGuardStats {
	st := &WireGuardStats{RouterID: "gw"}
	for _, id := range ids {
		st.Peers = append(st.Peers, WGPeer{SiteRouterID: id, Active: true})
	}
	return st
}

// Lo de siempre: una flota de un solo sitio no cambia de forma. Es el caso de
// toda instalación existente y el grafo tiene que quedar idéntico.
func TestSuppressionParentsUnSitioSigueSiendoUnaEstrella(t *testing.T) {
	routers := []Router{
		{ID: "gw", RoleBadge: "Principal", Site: "Casa"},
		{ID: "salon", RoleBadge: "AP", Site: "Casa"},
		{ID: "patio", RoleBadge: "AP"},
	}
	got := suppressionParents(routers, "gw", tunelA())
	want := map[string]string{"salon": "gw", "patio": "gw"}
	for id, parent := range want {
		if got[id] != parent {
			t.Fatalf("%s debería colgar de %s, cuelga de %q", id, parent, got[id])
		}
	}
	if _, ok := got["gw"]; ok {
		t.Fatal("el gateway no cuelga de nadie")
	}
}

// El fallo de #2482: las unidades de un sitio remoto cuelgan de la unidad por
// la que entra ese sitio, no del gateway de casa.
func TestSuppressionParentsSitioRemotoCuelgaDeSuRaiz(t *testing.T) {
	got := suppressionParents(flotaDosSitios(), "gw", tunelA("fam-gw"))
	if got["fam-ap1"] != "fam-gw" || got["fam-ap2"] != "fam-gw" {
		t.Fatalf("los APs de la familia deberían colgar de fam-gw: %v", got)
	}
	// La raíz sí cuelga del gateway: ese enlace es el túnel.
	if got["fam-gw"] != "gw" {
		t.Fatalf("fam-gw debería colgar del gateway, cuelga de %q", got["fam-gw"])
	}
	// Y lo de aquí no se mueve.
	if got["salon"] != "gw" {
		t.Fatalf("salon debería seguir colgando del gateway, cuelga de %q", got["salon"])
	}
}

// Sin evidencia de túnel no se inventa un padre: un padre adivinado silencia
// una caída real y equivocarse por ese lado es lo caro.
func TestSuppressionParentsSinTunelNoSeAdivinaPadre(t *testing.T) {
	got := suppressionParents(flotaDosSitios(), "gw", tunelA())
	for _, id := range []string{"fam-gw", "fam-ap1", "fam-ap2"} {
		if got[id] != "gw" {
			t.Fatalf("sin túnel casado %s debe colgar del gateway, cuelga de %q", id, got[id])
		}
	}
}

// Dos túneles entrando al MISMO sitio: no se puede afirmar por cuál llegan las
// demás unidades, así que no se elige ninguna.
func TestSuppressionParentsDosEntradasAlMismoSitioNoEligeNinguna(t *testing.T) {
	got := suppressionParents(flotaDosSitios(), "gw", tunelA("fam-gw", "fam-ap1"))
	for _, id := range []string{"fam-gw", "fam-ap1", "fam-ap2"} {
		if got[id] != "gw" {
			t.Fatalf("con dos entradas declaradas %s debe colgar del gateway, cuelga de %q", id, got[id])
		}
	}
}

// Si el gateway no tiene sitio no hay sitios remotos, igual que en el dibujo
// (#2438): el mapa y las alertas no pueden discrepar sobre qué está lejos.
func TestSuppressionParentsGatewaySinSitioNoAgrupa(t *testing.T) {
	routers := flotaDosSitios()
	routers[0].Site = ""
	got := suppressionParents(routers, "gw", tunelA("fam-gw"))
	for _, id := range []string{"fam-gw", "fam-ap1", "fam-ap2", "salon"} {
		if got[id] != "gw" {
			t.Fatalf("con el gateway sin sitio %s debe colgar del gateway, cuelga de %q", id, got[id])
		}
	}
}

// Una unidad no puede colgar de sí misma: el ciclo dejaría SuppressedBy en su
// propio id y la alerta de la raíz se suprimiría sola.
func TestSuppressionParentsLaRaizNoCuelgaDeSiMisma(t *testing.T) {
	got := suppressionParents(flotaDosSitios(), "gw", tunelA("fam-gw"))
	for id, parent := range got {
		if id == parent {
			t.Fatalf("%s cuelga de sí misma", id)
		}
	}
}

// Prueba de lo que se ve: cae el túnel, las tres unidades del sitio dejan de
// responder, y lo que llega es UNA alerta (la de la entrada del sitio) y no
// tres cacharros sueltos.
func TestCaidaDeSitioEmiteUnaSolaAlertaNoTres(t *testing.T) {
	l := liveTestLive()
	g := alerts.NewSuppressionGraph()
	g.SetTopology(suppressionParents(flotaDosSitios(), "gw", tunelA("fam-gw")))
	l.suppression = g
	l.engine.SetSuppression(g)

	// Orden ADVERSO a propósito: los APs antes que la unidad por la que entra
	// su sitio. Es el orden real si se dieron de alta antes (ListRouters
	// ordena is_gateway DESC, created_at ASC) y la supresión no puede depender
	// de en qué orden alguien pulsó "añadir unidad" hace meses.
	caida := errors.New("dial tcp: i/o timeout")
	l.mu.Lock()
	l.trackOfflineBatch([]offlineHit{
		{cfg: RouterConfig{ID: "fam-ap1", Name: "Familia planta 1"}, err: caida, fails: 2},
		{cfg: RouterConfig{ID: "fam-ap2", Name: "Familia garaje"}, err: caida, fails: 2},
		{cfg: RouterConfig{ID: "fam-gw", Name: "Familia"}, err: caida, fails: 2},
	})
	l.mu.Unlock()

	var sueltas []string
	for _, ev := range l.engine.List() {
		if ev.Category != alerts.CatRouter || ev.SuppressedBy != "" {
			continue
		}
		sueltas = append(sueltas, ev.RouterID)
	}
	if len(sueltas) != 1 || sueltas[0] != "fam-gw" {
		t.Fatalf("un sitio incomunicado debe dar UNA alerta sin suprimir, la de su entrada; dio %v", sueltas)
	}
}

// El fallo de acceso (#257) y la host key cambiada (#603) no son una caída: el
// router está vivo. Si contaran, marcarían al padre como caído y silenciarían
// las caídas de verdad de todo su sitio.
func TestOfflineCountsAsDownRespetaLasGuardas(t *testing.T) {
	caida := errors.New("dial tcp: i/o timeout")
	if offlineCountsAsDown(caida, 1) {
		t.Fatal("un solo fallo todavía no es una caída (debounce de 2)")
	}
	if !offlineCountsAsDown(caida, 2) {
		t.Fatal("dos fallos seguidos sí son una caída")
	}
	if offlineCountsAsDown(errors.New("ssh: unable to authenticate"), 3) {
		t.Fatal("un fallo de acceso no es una caída")
	}
}
