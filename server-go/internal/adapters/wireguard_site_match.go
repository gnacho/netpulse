package adapters

import "strings"

// matchSitePeers (#2439) resuelve qué unidad de la flota está al otro extremo
// de cada túnel de sitio, casando las redes que enruta el peer con la LAN de
// cada unidad.
//
// Por qué aquí y no en buildWGPeer: el constructor del peer no conoce la
// flota. WireGuard se sondea solo en el gateway (un único call site), así que
// el casado necesita el inventario de routers, que existe un nivel más arriba.
//
// La comparación es de cadenas porque las dos partes salen de normalizeCIDR:
// Router.LanSubnet se rellena con él (live.go) y WGPeer.Networks también
// (peerNetworks). Hacerlo con contención de direcciones habría sido más
// tolerante y menos cierto: dos sitios distintos pueden tener IPs que caen
// dentro de la misma red sin ser esa red.
//
// Una unidad sin LanSubnet (no sondeada aún, no OpenWrt, pausada) no casa con
// nada, en vez de casar con la primera que haya. Y si dos unidades declaran la
// misma LAN - que es exactamente lo que marca SubnetShared (#2270) - no se
// elige ninguna: con la subred duplicada no se puede afirmar cuál de las dos
// está al otro lado, y pintar un enlace a la equivocada es peor que no
// pintarlo.
func matchSitePeers(stats *WireGuardStats, routers []Router) {
	if stats == nil || len(stats.Peers) == 0 || len(routers) == 0 {
		return
	}
	// Subred LAN → unidad, con las subredes duplicadas marcadas como ambiguas.
	owner := make(map[string]string, len(routers))
	for _, r := range routers {
		if r.LanSubnet == "" {
			continue
		}
		if prev, dup := owner[r.LanSubnet]; dup && prev != r.ID {
			owner[r.LanSubnet] = ""
			continue
		}
		owner[r.LanSubnet] = r.ID
	}
	gw := stats.RouterID
	// Sitio del gateway, para no llamar túnel entre sitios a algo que une dos
	// unidades del MISMO sitio. Un cliente de acceso remoto enruta la LAN de
	// casa, y esa LAN la declaran también los APs: sin este descarte, ese
	// cliente pinta un túnel hasta el AP del salón.
	//
	// Honestidad sobre el alcance: con los dos sitios vacíos (flota de un solo
	// sitio, que es el caso por defecto) esto no discrimina nada. Ahí quien
	// tapa el agujero es el descarte por subred duplicada de arriba, porque el
	// gateway y sus APs declaran la misma LAN. Queda un hueco real: gateway
	// SIN LanSubnet (no sondeado aún, no OpenWrt) y un AP que sí la declara;
	// entonces el AP es el dueño único de la LAN de casa y casa de más. Se
	// acepta: para cerrarlo haría falta saber aquí quién cuelga de quién, que
	// es justo lo que esta función no puede ver.
	gwSite := ""
	for _, r := range routers {
		if r.ID == gw {
			gwSite = strings.TrimSpace(r.Site)
			break
		}
	}
	siteOf := make(map[string]string, len(routers))
	for _, r := range routers {
		siteOf[r.ID] = strings.TrimSpace(r.Site)
	}
	for i := range stats.Peers {
		for _, net := range stats.Peers[i].Networks {
			id, ok := owner[net]
			if ok && id != "" && gwSite != "" && siteOf[id] == gwSite {
				continue
			}
			if !ok || id == "" || id == gw {
				// id == gw: el peer enruta la LAN del propio gateway, que es
				// la configuración normal de un cliente de acceso remoto. Eso
				// no es un túnel entre sitios y un enlace de la unidad a sí
				// misma no significaría nada.
				continue
			}
			stats.Peers[i].SiteRouterID = id
			break
		}
	}
}
