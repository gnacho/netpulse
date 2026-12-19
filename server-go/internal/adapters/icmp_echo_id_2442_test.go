// icmp_echo_id_2442_test.go - #2442.
//
// El sondeo ICMP declaraba CAÍDO a cualquier host vivo. La causa no era el
// envío sino el filtro de la respuesta: se exigía que el ID del eco fuese el
// PID, y en un socket de datagrama ("udp4", el que se usa para no necesitar
// CAP_NET_RAW) el kernel reescribe ese ID con el puerto local del socket. La
// comparación no coincidía nunca, la lectura se agotaba por deadline y la
// función devolvía "sonda enviada y nada de vuelta", que es justo la respuesta
// que el resto del código interpreta como aparato muerto.
//
// Lo que eso provocaba aguas abajo es lo grave: la alerta de SNMP se CALLA
// cuando el aparato está caído, así que un switch vivo con el SNMP roto dejaba
// de avisar. Medido en producción: "3 consecutive failures and no ping response
// (device down), no SNMP alert" sobre un switch que respondía en 0,377 ms y que
// en ese mismo momento seguía entregando sus nueve puertos cada 12 s.
//
// Aquí no se toca la red: se construyen las respuestas que el kernel entregaría
// y se comprueba la decisión, que es donde estaba el fallo.
package adapters

import (
	"net"
	"testing"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

func echoReply(id int, data string) *icmp.Message {
	return &icmp.Message{
		Type: ipv4.ICMPTypeEchoReply,
		Code: 0,
		Body: &icmp.Echo{ID: id, Seq: 1, Data: []byte(data)},
	}
}

// El caso del bug: la respuesta llega con el ID que puso el kernel (el puerto
// local), no con el PID. Antes se descartaba y el host vivo se daba por muerto.
func TestRespuestaConElIDDelSocketSeAcepta2442(t *testing.T) {
	host := net.ParseIP("192.168.1.6")
	const socketID, pid = 42917, 22516 // los dos valores medidos en la reproducción
	if !echoReplyIsOurs(echoReply(socketID, icmpEchoPayload), host, host, socketID, pid) {
		t.Fatalf("la respuesta con el ID del socket (%d) debe aceptarse: es la que entrega el kernel en un socket de datagrama", socketID)
	}
}

// En un socket crudo el kernel no reescribe nada y el ID sigue siendo el PID,
// así que ese camino tiene que seguir funcionando: el arreglo añade un ID
// válido, no sustituye el que ya lo era.
func TestRespuestaConElPIDSigueAceptandose2442(t *testing.T) {
	host := net.ParseIP("192.168.1.6")
	const socketID, pid = 42917, 22516
	if !echoReplyIsOurs(echoReply(pid, icmpEchoPayload), host, host, socketID, pid) {
		t.Fatalf("la respuesta con el PID debe seguir aceptándose (socket crudo)")
	}
}

// Un ID que no es ninguno de los dos no es nuestro eco: aceptarlo convertiría
// la sonda en "cualquier cosa que pase por el socket demuestra vida".
func TestRespuestaDeOtraSondaNoCuenta2442(t *testing.T) {
	host := net.ParseIP("192.168.1.6")
	if echoReplyIsOurs(echoReply(777, icmpEchoPayload), host, host, 42917, 22516) {
		t.Fatalf("un ID ajeno no debe dar el host por vivo")
	}
}

// Por qué importa el remitente: un socket de datagrama puede recibir la
// respuesta de otra sonda en vuelo. Dar por vivo el host preguntado porque
// contestó OTRO es exactamente el tipo de conclusión falsa que esta alerta no
// se puede permitir.
func TestRespuestaDeOtraIPNoCuenta2442(t *testing.T) {
	want := net.ParseIP("192.168.1.6")
	other := net.ParseIP("192.168.1.7")
	const socketID = 42917
	if echoReplyIsOurs(echoReply(socketID, icmpEchoPayload), other, want, socketID, 22516) {
		t.Fatalf("la respuesta de %s no dice nada sobre %s", other, want)
	}
}

// Si el socket no entrega remitente no se descarta la respuesta: descartarla
// devolvería el falso "caído" que se está arreglando, y el ID y el cuerpo ya
// la identifican.
func TestSinRemitenteSeAceptaPorIDYCuerpo2442(t *testing.T) {
	want := net.ParseIP("192.168.1.6")
	const socketID = 42917
	if !echoReplyIsOurs(echoReply(socketID, icmpEchoPayload), nil, want, socketID, 22516) {
		t.Fatalf("sin remitente, el ID y el cuerpo bastan: lo contrario reintroduce el falso caído")
	}
}

// El cuerpo viaja intacto, así que distingue nuestro eco del de otro proceso
// que coincidiera en puerto tras un reinicio.
func TestCuerpoDistintoNoCuenta2442(t *testing.T) {
	host := net.ParseIP("192.168.1.6")
	const socketID = 42917
	if echoReplyIsOurs(echoReply(socketID, "otra-cosa"), host, host, socketID, 22516) {
		t.Fatalf("un cuerpo que no es el nuestro no identifica nuestra sonda")
	}
}

// Un destino inalcanzable NO es una respuesta de eco: tratarlo como tal daría
// por vivo justo al aparato que el router dice que no existe.
func TestOtroTipoICMPNoCuenta2442(t *testing.T) {
	host := net.ParseIP("192.168.1.6")
	msg := &icmp.Message{
		Type: ipv4.ICMPTypeDestinationUnreachable,
		Body: &icmp.DstUnreach{},
	}
	if echoReplyIsOurs(msg, host, host, 42917, 22516) {
		t.Fatalf("un destination unreachable no demuestra vida")
	}
}

// peerIP no puede asumir el tipo del remitente: el socket de datagrama entrega
// *net.UDPAddr y el crudo *net.IPAddr. Si se asumiera uno, el otro quedaría
// sin remitente y perdería la comprobación.
func TestPeerIPSoportaLosDosTiposDeSocket2442(t *testing.T) {
	ip := net.ParseIP("192.168.1.6")
	if got := peerIP(&net.UDPAddr{IP: ip}); !got.Equal(ip) {
		t.Fatalf("UDPAddr: %v", got)
	}
	if got := peerIP(&net.IPAddr{IP: ip}); !got.Equal(ip) {
		t.Fatalf("IPAddr: %v", got)
	}
	if got := peerIP(&net.TCPAddr{IP: ip}); got != nil {
		t.Fatalf("un tipo inesperado debe dar nil, no una IP inventada: %v", got)
	}
}
