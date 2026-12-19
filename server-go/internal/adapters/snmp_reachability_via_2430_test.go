package adapters

import (
	"net"
	"strings"
	"testing"
	"time"
)

// #2430: el respaldo TCP de #2427 arregló la detección y dejó el texto
// mintiendo. Cuando quien contesta es un dial TCP, el ping no se ha probado
// siquiera (el respaldo existe porque no había ICMP), así que la alerta no
// puede decir "responds to ping".
//
// Importa porque quien lee la alerta la comprueba: va al servidor, hace ping,
// no recibe nada y concluye que la alerta está mal, cuando lo único mal era la
// frase.
func TestFraseNoAfirmaPingCuandoRespondioTCP2430(t *testing.T) {
	got := reachabilityPhrase(true, viaTCP)
	if strings.Contains(got, "responds to ping") {
		t.Fatalf("vía TCP y la frase afirma ping: %q", got)
	}
	if !strings.Contains(got, "TCP") {
		t.Fatalf("vía TCP y la frase no dice cómo se comprobó: %q", got)
	}
	// Y tiene que decir por qué no hubo ping, que es la mitad útil del aviso.
	if !strings.Contains(strings.ToUpper(got), "ICMP") {
		t.Fatalf("la frase no menciona que no hay ICMP: %q", got)
	}
}

// Con ICMP de verdad la frase no cambia: lo de #2427 ya estaba bien y esto no
// puede empeorarlo.
func TestFraseSigueDiciendoPingConICMP2430(t *testing.T) {
	if got := reachabilityPhrase(true, viaICMP); got != "responds to ping" {
		t.Fatalf("vía ICMP -> %q", got)
	}
}

// Sin comprobar, manda el "no se pudo": da igual la vía, no hubo ninguna.
func TestFraseSinComprobarIgnoraLaVia2430(t *testing.T) {
	for _, via := range []string{"", viaICMP, viaTCP} {
		got := reachabilityPhrase(false, via)
		if strings.Contains(got, "responds to ping") || strings.Contains(got, "accepts TCP") {
			t.Fatalf("tested=false, via=%q -> %q: afirma algo que no se midió", via, got)
		}
	}
}

// Las tres salidas de reachable tienen que venir etiquetadas, porque la frase
// sale de ahí. Un via vacío con tested=true volvería a producir el texto de
// ping sin haber medido ICMP.
func TestReachableEtiquetaLaVia2430(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	l.pingCheck = func(string) (bool, bool) { return true, true }
	if up, tested, via := l.reachable("192.168.1.10"); !up || !tested || via != viaICMP {
		t.Fatalf("ICMP contesta -> (%v, %v, %q), se esperaba (true, true, %q)", up, tested, via, viaICMP)
	}

	l2 := NewLive(nil, nil, nil, nil)
	l2.pingCheck = func(string) (bool, bool) { return false, false }
	l2.tcpCheck = func(string) bool { return false }
	if up, tested, via := l2.reachable("192.168.1.10"); up || tested || via != "" {
		t.Fatalf("sin comprobar -> (%v, %v, %q), se esperaba (false, false, \"\")", up, tested, via)
	}
}

// El caso que produce el bug, determinista: el ICMP no se pudo probar y el
// respaldo TCP sí contesta. Es la situación exacta del servidor auditado, con
// ICMP prohibido al proceso y el switch aceptando TCP/80, y antes de #2430 la
// alerta salía diciendo "responds to ping".
func TestRespaldoTCPConcluyeYSeEtiqueta2430(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	l.pingCheck = func(string) (bool, bool) { return false, false } // sin ICMP
	l.tcpCheck = func(string) bool { return true }                  // pero contesta TCP

	up, tested, via := l.reachable("192.168.1.6")
	if !up || !tested {
		t.Fatalf("(%v, %v): un dial TCP que contesta demuestra vida", up, tested)
	}
	if via != viaTCP {
		t.Fatalf("etiquetado como %q, se esperaba %q", via, viaTCP)
	}
	if got := reachabilityPhrase(tested, via); strings.Contains(got, "responds to ping") {
		t.Fatalf("la alerta diría %q sin haber probado el ping", got)
	}
}

// Misma lección que #2427 con `ping: pingHost`: si NewLive rellenara tcpCheck,
// reachable cogería la inyección en producción y el probe real nunca correría,
// con los tests igual de verdes.
func TestLiveNoTraeTcpCheckPorDefecto2430(t *testing.T) {
	if l := NewLive(nil, nil, nil, nil); l.tcpCheck != nil {
		t.Fatal("NewLive rellena tcpCheck: el respaldo TCP real quedaría sin ejecutarse")
	}
}

// El camino real del respaldo, sin inyectar nada: un listener de verdad en uno
// de los puertos de gestión y ningún probe inyectado, que es exactamente la
// situación del servidor auditado (ICMP prohibido al proceso, switch
// aceptando TCP/80). Tiene que salir vía TCP, no vía ICMP.
//
// Se salta si este entorno sí tiene ICMP sin privilegios: ahí `reachable`
// contestaría por ICMP antes de llegar al respaldo y el caso no aplica.
func TestRespaldoTCPSeEtiquetaComoTCP2430(t *testing.T) {
	if _, ok := pingHostChecked("127.0.0.1"); ok {
		t.Skip("este entorno tiene ICMP sin privilegios: el respaldo TCP no se ejerce")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("no se pudo abrir un listener: %v", err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.SetDeadline(time.Now().Add(time.Second))
			c.Close()
		}
	}()

	// tcpAlive prueba los puertos de gestión, no uno arbitrario, así que lo
	// que se afirma aquí es el contrato de la vía, no el puerto concreto.
	if !tcpAlive("127.0.0.1") {
		t.Skip("localhost no tiene ninguno de los puertos de gestión abierto en este entorno")
	}
	l := NewLive(nil, nil, nil, nil)
	up, tested, via := l.reachable("127.0.0.1")
	if !up || !tested {
		t.Fatalf("respaldo TCP -> (%v, %v), se esperaba vivo y comprobado", up, tested)
	}
	if via != viaTCP {
		t.Fatalf("respaldo TCP etiquetado como %q, se esperaba %q", via, viaTCP)
	}
	if got := reachabilityPhrase(tested, via); strings.Contains(got, "responds to ping") {
		t.Fatalf("la alerta diría %q tras un dial TCP", got)
	}
}
