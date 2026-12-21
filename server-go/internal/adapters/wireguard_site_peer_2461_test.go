package adapters

import (
	"slices"
	"testing"
	"time"
)

// #2461: el tipo de un peer salía SIEMPRE de casar su IP de túnel con un
// device de la LAN. El otro extremo de un túnel de sitio no es un cliente de
// la LAN, así que esa búsqueda nunca acierta y "sitio" era inalcanzable fuera
// del dataset demo: todos los túneles de sitio salían "desconocido" y el mapa
// los dibujaba como un portátil. La señal para distinguirlos ya venía en el
// dump y se tiraba: un peer que enruta una RED no es un móvil.

func TestUnPeerQueEnrutaUnaRedEsUnSitio(t *testing.T) {
	now := time.Now().Unix()
	peer := buildWGPeer(
		WGDumpPeer{Pubkey: realPubkey(61), AllowedIPs: "10.0.0.6/32,192.168.20.0/24", HandshakeSec: now},
		nil, map[string]string{}, now, 1, nil)
	if peer.Type != "sitio" {
		t.Fatalf("Type = %q, want \"sitio\": un peer con una /24 entre sus allowed IPs es el otro extremo de un túnel de sitio", peer.Type)
	}
	if peer.TunnelIP != "10.0.0.6" {
		t.Errorf("TunnelIP = %q, want \"10.0.0.6\": clasificar no puede cambiar la IP del túnel", peer.TunnelIP)
	}
}

func TestUnPeerConSoloSuDireccionSigueSiendoDesconocido(t *testing.T) {
	now := time.Now().Unix()
	peer := buildWGPeer(
		WGDumpPeer{Pubkey: realPubkey(62), AllowedIPs: "10.0.0.2/32", HandshakeSec: now},
		nil, map[string]string{}, now, 1, nil)
	if peer.Type != "desconocido" {
		t.Fatalf("Type = %q, want \"desconocido\": un móvil solo trae su propia dirección", peer.Type)
	}
}

func TestElEtiquetadoDelOperadorMandaSobreLaHeuristica(t *testing.T) {
	// Quien nombró un peer sabe más que la heurística: si hay tipo puesto a
	// mano, la red entre los allowed IPs no puede pisarlo.
	now := time.Now().Unix()
	names := map[string]WGPeerName{
		"10.0.0.6": {ID: "portatil-curro", Name: "Portátil del curro", Type: "portatil"},
	}
	peer := buildWGPeer(
		WGDumpPeer{Pubkey: realPubkey(63), AllowedIPs: "10.0.0.6/32,192.168.20.0/24", HandshakeSec: now},
		names, map[string]string{}, now, 1, nil)
	if peer.Type != "portatil" {
		t.Fatalf("Type = %q, want \"portatil\": el tipo puesto a mano manda", peer.Type)
	}
}

func TestQueCuentaComoRedYQueNo(t *testing.T) {
	// #2439: la función pasó de decir sí/no a devolver las redes, porque
	// casar el otro extremo del túnel necesita saber CUÁLES son. Las redes
	// salen normalizadas por normalizeCIDR, el mismo helper que rellena
	// Router.LanSubnet, así que casar las dos cosas es comparar cadenas.
	casos := []struct {
		allowedIPs string
		redes      []string
		porque     string
	}{
		{"10.0.0.2/32", nil, "una /32 es un host: el caso del móvil"},
		{"10.0.0.6/32,192.168.20.0/24", []string{"192.168.20.0/24"}, "una /24 detrás del host es una red, y el host no cuela"},
		{"192.168.20.0/24", []string{"192.168.20.0/24"}, "una red sola también cuenta"},
		{"10.0.0.2/32,10.0.0.3/32", nil, "dos hosts siguen siendo hosts"},
		{"0.0.0.0/0", nil, "/0 es todo el tráfico, no un sitio: llamarlo sitio sería adivinar"},
		{"10.0.0.2/32,0.0.0.0/0", nil, "ni mezclado con un host"},
		{"fd00::2/128", nil, "una /128 es un host en IPv6"},
		{"fd00:20::/64", []string{"fd00:20::/64"}, "una /64 es una red en IPv6"},
		{"", nil, "sin allowed IPs no hay nada que afirmar"},
		{"(none)", nil, "lo que no parsea se ignora, no cuenta"},
		{"basura, 192.168.30.0/24", []string{"192.168.30.0/24"}, "una entrada rota no puede tapar una red válida"},
		{"10.0.0.2", nil, "una dirección sin prefijo no es un prefijo"},
		{"192.168.20.5/24", []string{"192.168.20.0/24"}, "una red escrita con la IP del router dentro sale ENMASCARADA, o no casaría con LanSubnet"},
		{"10.8.0.0/16,192.168.40.0/24", []string{"10.8.0.0/16", "192.168.40.0/24"}, "un peer puede enrutar varias redes y se conservan todas, en orden"},
	}
	for _, c := range casos {
		got := peerNetworks(c.allowedIPs)
		if !slices.Equal(got, c.redes) {
			t.Errorf("peerNetworks(%q) = %v, want %v: %s", c.allowedIPs, got, c.redes, c.porque)
		}
	}
}

func TestUnSitioSeClasificaIgualConElTunelCaido(t *testing.T) {
	// Un sitio remoto caído sigue siendo un sitio: el tipo no puede depender
	// de que haya habido handshake, o el mapa cambiaría el dibujo de un nodo
	// justo cuando más interesa saber qué es.
	now := time.Now().Unix()
	peer := buildWGPeer(
		WGDumpPeer{Pubkey: realPubkey(64), AllowedIPs: "10.0.0.7/32,192.168.30.0/24"},
		nil, map[string]string{}, now, 1, nil)
	if peer.Type != "sitio" {
		t.Fatalf("Type = %q, want \"sitio\": un sitio caído sigue siendo un sitio", peer.Type)
	}
	if peer.Active {
		t.Error("sin handshake el peer no puede salir activo")
	}
}
