package adapters

import "strings"

// suppressionParents construye el mapa hijo→padre que recorre la supresión de
// alertas (#332) respetando los sitios (#2482).
//
// Hasta ahora el mapa era una estrella: todas las unidades colgaban del
// gateway de casa, incluidas las que están a kilómetros detrás de un túnel.
// Como el gateway sigue perfectamente vivo cuando se cae ese túnel, ninguna de
// las unidades del otro extremo quedaba suprimida: cuatro unidades allí eran
// cuatro alertas críticas urgentes y cuatro notificaciones, cada una con el
// nombre de un cacharro distinto y ninguna diciendo lo que pasó de verdad.
//
// La raíz de un sitio no se adivina: #2439 ya resuelve qué unidad de la flota
// está al otro extremo de cada túnel (WGPeer.SiteRouterID), casando las redes
// que el peer enruta con la LAN de cada unidad. Esa unidad ES la entrada del
// sitio, así que el resto del sitio cuelga de ella y ella cuelga del gateway.
//
// Dos cautelas, las dos en la dirección de no inventar silencio:
//
//   - Sin evidencia de túnel para un sitio (ninguna unidad casada: sin
//     LanSubnet, o subredes duplicadas, que #2270 ya marca como ambiguas) sus
//     unidades siguen colgando del gateway como hasta ahora. Un padre
//     adivinado silencia una caída real, y equivocarse por ese lado es lo caro.
//   - Si el gateway no tiene sitio no hay sitios remotos, igual que en el
//     dibujo (#2438). Un mapa que pinta la flota entera aquí y unas alertas
//     que la tratan como repartida se contradicen, y eso es peor que
//     cualquiera de las dos lecturas por separado. Para agrupar hace falta la
//     etiqueta; para elegir la raíz, el túnel.
func suppressionParents(routers []Router, gatewayID string, wg *WireGuardStats) map[string]string {
	parents := make(map[string]string, len(routers))
	if gatewayID == "" {
		return parents
	}
	siteOf := make(map[string]string, len(routers))
	gwSite := ""
	for _, r := range routers {
		site := strings.TrimSpace(r.Site)
		siteOf[r.ID] = site
		if r.ID == gatewayID {
			gwSite = site
		}
	}
	// Raíz de cada sitio remoto, tomada del extremo del túnel. Si dos unidades
	// del mismo sitio casan con sendos túneles no se elige ninguna: con dos
	// entradas declaradas no se puede afirmar por cuál llegan las demás.
	roots := map[string]string{}
	if gwSite != "" && wg != nil {
		for _, p := range wg.Peers {
			id := strings.TrimSpace(p.SiteRouterID)
			if id == "" || id == gatewayID {
				continue
			}
			site := siteOf[id]
			if site == "" || site == gwSite {
				continue
			}
			if prev, dup := roots[site]; dup && prev != id {
				roots[site] = ""
				continue
			}
			roots[site] = id
		}
	}
	for _, r := range routers {
		if r.ID == gatewayID {
			continue
		}
		if root, ok := roots[siteOf[r.ID]]; ok && root != "" && root != r.ID {
			parents[r.ID] = root
			continue
		}
		parents[r.ID] = gatewayID
	}
	return parents
}

// offlineCountsAsDown dice si el fallo de este ciclo cuenta como caída a
// efectos de alerta y de supresión. Es la MISMA guarda que aplica
// trackRouterOffline, compartida para que el marcado previo del ciclo
// (#2482) no pueda separarse de ella: un fallo de acceso (#257) o una host key
// cambiada (#603) no es una caída, el router está vivo.
func offlineCountsAsDown(err error, fails int) bool {
	return fails >= 2 && !isAccessError(err) && !isHostKeyError(err)
}
