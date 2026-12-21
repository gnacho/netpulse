package adapters

import "testing"

// #2439: un túnel site-to-site se dibujaba como una hoja colgando del
// gateway, igual que el móvil de alguien, cuando en realidad une dos unidades
// de la flota. Para dibujarlo como arista hay que saber primero QUÉ unidad
// está al otro extremo, y eso sale de casar las redes que enruta el peer con
// la LAN de cada unidad.

func peersConRedes(gw string, redes ...[]string) *WireGuardStats {
	st := &WireGuardStats{RouterID: gw, Status: "active"}
	for i, nets := range redes {
		st.Peers = append(st.Peers, WGPeer{
			ID: string(rune('a' + i)), Key: string(rune('a' + i)), Networks: nets,
		})
	}
	return st
}

func TestElExtremoDelTunelSeCasaConLaUnidadDeEsaLan(t *testing.T) {
	st := peersConRedes("gw", []string{"192.168.20.0/24"})
	matchSitePeers(st, []Router{
		{ID: "gw", LanSubnet: "192.168.1.0/24"},
		{ID: "apartamento", LanSubnet: "192.168.20.0/24"},
	})
	if got := st.Peers[0].SiteRouterID; got != "apartamento" {
		t.Fatalf("SiteRouterID = %q, want \"apartamento\"", got)
	}
}

func TestUnSitioQueNoEstaEnLaFlotaNoSeInventa(t *testing.T) {
	// Un túnel a casa de un cliente que NetPulse no monitoriza sigue siendo un
	// peer normal: sin unidad al otro lado no hay arista que dibujar.
	st := peersConRedes("gw", []string{"10.44.0.0/16"})
	matchSitePeers(st, []Router{
		{ID: "gw", LanSubnet: "192.168.1.0/24"},
		{ID: "apartamento", LanSubnet: "192.168.20.0/24"},
	})
	if got := st.Peers[0].SiteRouterID; got != "" {
		t.Fatalf("SiteRouterID = %q, want \"\": esa red no es de ninguna unidad", got)
	}
}

func TestUnPeerSinRedesNoCasaConNada(t *testing.T) {
	// El caso del móvil: solo trae su dirección de túnel, así que Networks
	// viene vacía y no hay nada que casar.
	st := peersConRedes("gw", nil)
	matchSitePeers(st, []Router{{ID: "apartamento", LanSubnet: "192.168.20.0/24"}})
	if got := st.Peers[0].SiteRouterID; got != "" {
		t.Fatalf("SiteRouterID = %q, want \"\"", got)
	}
}

func TestLaLanDelPropioGatewayNoEsUnTunelDeSitio(t *testing.T) {
	// Un cliente de acceso remoto enruta normalmente la LAN del gateway. Eso
	// no une dos sitios, y un enlace de la unidad a sí misma no diría nada.
	st := peersConRedes("gw", []string{"192.168.1.0/24"})
	matchSitePeers(st, []Router{{ID: "gw", LanSubnet: "192.168.1.0/24"}})
	if got := st.Peers[0].SiteRouterID; got != "" {
		t.Fatalf("SiteRouterID = %q, want \"\": es la LAN del propio gateway", got)
	}
}

func TestUnaUnidadDelMISMOSitioNoEsElOtroExtremo(t *testing.T) {
	// Un cliente de acceso remoto enruta la LAN de casa, y esa LAN la declaran
	// también los APs. Con los sitios puestos, una unidad del mismo sitio que
	// el gateway no puede ser el otro extremo de un túnel ENTRE sitios: eso
	// pintaría un túnel hasta el AP del salón.
	st := peersConRedes("gw", []string{"192.168.9.0/24"})
	matchSitePeers(st, []Router{
		{ID: "gw", Site: "casa", LanSubnet: "192.168.1.0/24"},
		{ID: "ap-salon", Site: "casa", LanSubnet: "192.168.9.0/24"},
	})
	if got := st.Peers[0].SiteRouterID; got != "" {
		t.Fatalf("SiteRouterID = %q, want \"\": está en el mismo sitio que el gateway", got)
	}
}

func TestElSitioPropioNoTapaLaRedDelSitioDeVerdad(t *testing.T) {
	// Un túnel de sitio suele enrutar también alguna red de casa. Descartar
	// esas redes no puede hacer que se descarte el peer entero: tiene que
	// seguir buscando en las demás.
	st := peersConRedes("gw", []string{"192.168.9.0/24", "192.168.20.0/24"})
	matchSitePeers(st, []Router{
		{ID: "gw", Site: "casa", LanSubnet: "192.168.1.0/24"},
		{ID: "ap-salon", Site: "casa", LanSubnet: "192.168.9.0/24"},
		{ID: "apartamento", Site: "apartamento", LanSubnet: "192.168.20.0/24"},
	})
	if got := st.Peers[0].SiteRouterID; got != "apartamento" {
		t.Fatalf("SiteRouterID = %q, want \"apartamento\"", got)
	}
}

func TestSinSitiosPuestosQuienTapaElAgujeroEsLaSubredDuplicada(t *testing.T) {
	// El caso por defecto: flota de un solo sitio, nadie ha puesto la etiqueta.
	// Ahí el descarte por sitio no discrimina nada, y el que impide el falso
	// positivo es el de subred duplicada, porque el gateway y sus APs declaran
	// la MISMA LAN. Este test fija esa dependencia, que no es obvia leyendo el
	// código.
	st := peersConRedes("gw", []string{"192.168.1.0/24"})
	matchSitePeers(st, []Router{
		{ID: "gw", LanSubnet: "192.168.1.0/24"},
		{ID: "ap-salon", LanSubnet: "192.168.1.0/24"},
	})
	if got := st.Peers[0].SiteRouterID; got != "" {
		t.Fatalf("SiteRouterID = %q, want \"\"", got)
	}
}

func TestConLaSubredDUPLICADANoSeEligeNinguna(t *testing.T) {
	// Dos unidades declarando la misma LAN es justo lo que marca
	// SubnetShared (#2270). Con la subred duplicada no se puede afirmar cuál
	// está al otro lado, y pintar el enlace a la equivocada es peor que no
	// pintarlo.
	st := peersConRedes("gw", []string{"192.168.20.0/24"})
	matchSitePeers(st, []Router{
		{ID: "gw", LanSubnet: "192.168.1.0/24"},
		{ID: "apartamento", LanSubnet: "192.168.20.0/24"},
		{ID: "oficina", LanSubnet: "192.168.20.0/24"},
	})
	if got := st.Peers[0].SiteRouterID; got != "" {
		t.Fatalf("SiteRouterID = %q, want \"\": con la subred duplicada no se puede saber cuál es", got)
	}
}

func TestUnaUnidadSinLanSubnetNoCasaPorDescarte(t *testing.T) {
	// Una unidad no sondeada aún, pausada o no-OpenWrt llega sin LanSubnet.
	// No puede acabar siendo el extremo de cualquier túnel por ser la única.
	//
	// Honestidad sobre este test: quitar el guardián de LanSubnet vacía NO lo
	// pone rojo, porque peerNetworks jamás devuelve una cadena vacía y la
	// clave "" del mapa no se consulta nunca. El guardián es defensa, no
	// lógica viva. El test fija la intención por si algún día Networks pasa a
	// llegar de otra fuente menos cuidadosa.
	st := peersConRedes("gw", []string{"192.168.20.0/24"})
	matchSitePeers(st, []Router{{ID: "gw"}, {ID: "misterio"}})
	if got := st.Peers[0].SiteRouterID; got != "" {
		t.Fatalf("SiteRouterID = %q, want \"\": sin LanSubnet no hay nada que casar", got)
	}
}

func TestConVariasRedesBastaQueCaseUna(t *testing.T) {
	// Un túnel de sitio suele enrutar la LAN del otro extremo Y alguna red de
	// servicios. Casa por la que identifica a la unidad, sin depender del
	// orden en que vengan.
	st := peersConRedes("gw", []string{"10.8.0.0/16", "192.168.20.0/24"})
	matchSitePeers(st, []Router{{ID: "apartamento", LanSubnet: "192.168.20.0/24"}})
	if got := st.Peers[0].SiteRouterID; got != "apartamento" {
		t.Fatalf("SiteRouterID = %q, want \"apartamento\"", got)
	}
}

func TestCadaPeerSeCasaConSuPropiaUnidad(t *testing.T) {
	// Dos sitios a la vez: el riesgo es estampar el mismo id en todos.
	st := peersConRedes("gw", []string{"192.168.20.0/24"}, []string{"192.168.30.0/24"}, nil)
	matchSitePeers(st, []Router{
		{ID: "apartamento", LanSubnet: "192.168.20.0/24"},
		{ID: "pueblo", LanSubnet: "192.168.30.0/24"},
	})
	if got := st.Peers[0].SiteRouterID; got != "apartamento" {
		t.Errorf("peer 0: %q, want \"apartamento\"", got)
	}
	if got := st.Peers[1].SiteRouterID; got != "pueblo" {
		t.Errorf("peer 1: %q, want \"pueblo\"", got)
	}
	if got := st.Peers[2].SiteRouterID; got != "" {
		t.Errorf("peer 2 (sin redes): %q, want \"\"", got)
	}
}

func TestMatchSitePeersAguantaLoVacio(t *testing.T) {
	// Se llama en cada poll del overview: un stats nil (WireGuard caído) o una
	// flota vacía no pueden hacerlo caer.
	matchSitePeers(nil, []Router{{ID: "gw", LanSubnet: "192.168.1.0/24"}})
	st := peersConRedes("gw", []string{"192.168.20.0/24"})
	matchSitePeers(st, nil)
	if got := st.Peers[0].SiteRouterID; got != "" {
		t.Fatalf("SiteRouterID = %q, want \"\" sin flota", got)
	}
	matchSitePeers(&WireGuardStats{RouterID: "gw"}, []Router{{ID: "gw"}})
}
