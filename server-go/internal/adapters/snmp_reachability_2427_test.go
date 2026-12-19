// snmp_reachability_2427_test.go — #2427: "no contesta" y "no he podido
// comprobarlo" no son lo mismo. Tratarlos igual dejaba la alerta SNMP como
// código inalcanzable en cualquier instalación sin ICMP no privilegiado:
// medido, un switch con el SNMP caído siete días que responde al ping en
// 0,35 ms, sin una sola alerta.
package adapters

import (
	"fmt"
	"strings"
	"testing"
)

// El caso que motiva la issue: el ICMP no se puede ni intentar (el grupo del
// servicio no está en ping_group_range), el SNMP falla de verdad, y la alerta
// TIENE que salir. Antes se callaba.
func TestSnmpAlertSeLevantaCuandoNoSePuedeComprobar2427(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	l.pingCheck = func(string) (bool, bool) { return false, false } // no probado
	cfg := RouterConfig{ID: "sw1", Name: "Switch 1", Host: "192.168.1.10", SnmpEnabled: true}

	for i := 0; i < 3; i++ {
		l.recordSnmpFailure(cfg, fmt.Errorf("snmp ifTable 192.168.1.10: no ports"))
	}

	n, ev := findAlerts(l.engine, "SNMP polling failing on Switch 1")
	if n != 1 {
		t.Fatalf("alertas = %d, se esperaba 1: callar una alerta sobre algo no medido es peor que levantarla de más", n)
	}
	// Y el texto no puede afirmar lo que no se ha comprobado.
	if ev.Description == "" {
		t.Fatal("descripción vacía")
	}
	if strings.Contains(ev.Description, "responds to ping") {
		t.Fatalf("la alerta afirma que responde al ping sin haberlo medido: %q", ev.Description)
	}
	if !strings.Contains(ev.Description, "ICMP unavailable") {
		t.Fatalf("la alerta debería decir que no se pudo sondear: %q", ev.Description)
	}
}

// Comprobado y vivo: la alerta sale y el texto sí puede afirmarlo.
func TestSnmpAlertCuandoRespondeAlPing2427(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	l.pingCheck = func(string) (bool, bool) { return true, true }
	cfg := RouterConfig{ID: "sw1", Name: "Switch 1", Host: "192.168.1.10", SnmpEnabled: true}

	for i := 0; i < 3; i++ {
		l.recordSnmpFailure(cfg, fmt.Errorf("snmp ifTable: timeout"))
	}

	n, ev := findAlerts(l.engine, "SNMP polling failing on Switch 1")
	if n != 1 {
		t.Fatalf("alertas = %d, se esperaba 1", n)
	}
	if !strings.Contains(ev.Description, "responds to ping") {
		t.Fatalf("descripción = %q", ev.Description)
	}
}

// Comprobado y caído: se sigue callando, que es lo correcto y lo que ya hacía.
// Sin esto, el arreglo podría haber convertido todo equipo apagado en una
// alerta de SNMP.
func TestSnmpSinAlertaCuandoSeComprobuebaYEstaCaido2427(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	l.pingCheck = func(string) (bool, bool) { return false, true }
	cfg := RouterConfig{ID: "sw1", Name: "Switch 1", Host: "192.168.1.10", SnmpEnabled: true}

	for i := 0; i < 3; i++ {
		l.recordSnmpFailure(cfg, fmt.Errorf("snmp connect: timeout"))
	}

	if n, _ := findAlerts(l.engine, "SNMP polling failing on Switch 1"); n != 0 {
		t.Fatalf("alertas con equipo comprobadamente caído = %d, se esperaba 0", n)
	}
}

// La inyección antigua (func(string) bool) sigue significando lo mismo: el
// ICMP funciona y el aparato contesta o no. Si cambiara, los tests de #930
// estarían midiendo otra cosa sin que nadie se diera cuenta.
func TestInyeccionPingAntiguaSigueSiendoComprobada2427(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	l.ping = func(string) bool { return true }
	if up, tested := l.reachable("192.168.1.10"); !up || !tested {
		t.Fatalf("ping=true -> (%v, %v), se esperaba (true, true)", up, tested)
	}

	l2 := NewLive(nil, nil, nil, nil)
	l2.ping = func(string) bool { return false }
	if up, tested := l2.reachable("192.168.1.10"); up || !tested {
		t.Fatalf("ping=false -> (%v, %v), se esperaba (false, true)", up, tested)
	}
}

// pingCheck manda sobre ping cuando están las dos: es la específica.
func TestPingCheckTienePrioridad2427(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	l.ping = func(string) bool { return true }
	l.pingCheck = func(string) (bool, bool) { return false, false }
	if up, tested := l.reachable("192.168.1.10"); up || tested {
		t.Fatalf("(%v, %v), se esperaba (false, false)", up, tested)
	}
}

// Un Live recién creado NO puede traer el probe relleno por defecto. Con
// `ping: pingHost` en NewLive (como estaba), `reachable` cogía la rama de la
// inyección, daba por comprobada toda prueba y ni el respaldo TCP ni el tercer
// estado se ejecutaban jamás en producción: el arreglo quedaba anulado y solo
// los tests, que inyectan, lo veían funcionar.
func TestLiveNoTraeProbePorDefecto2427(t *testing.T) {
	l := NewLive(nil, nil, nil, nil)
	if l.ping != nil || l.pingCheck != nil {
		t.Fatal("NewLive rellena el probe: reachable cogerá la rama de inyección y el tercer estado no se ejecutará nunca en producción")
	}
}

func TestReachabilityPhrase2427(t *testing.T) {
	if got := reachabilityPhrase(true); got != "responds to ping" {
		t.Errorf("tested=true -> %q", got)
	}
	if got := reachabilityPhrase(false); strings.Contains(got, "responds to ping") {
		t.Errorf("tested=false no puede afirmar el ping: %q", got)
	}
}

func TestReachabilityPhraseFor2430(t *testing.T) {
	if got := reachabilityPhraseFor(probeICMP); got != "responds to ping" {
		t.Errorf("probeICMP -> %q", got)
	}
	tcpMsg := reachabilityPhraseFor(probeTCP)
	if strings.Contains(tcpMsg, "responds to ping") {
		t.Errorf("probeTCP must not claim responds to ping: %q", tcpMsg)
	}
	if !strings.Contains(tcpMsg, "TCP") || !strings.Contains(tcpMsg, "ICMP unavailable") {
		t.Errorf("probeTCP should mention TCP and ICMP unavailable: %q", tcpMsg)
	}
	noneMsg := reachabilityPhraseFor(probeNone)
	if strings.Contains(noneMsg, "responds to ping") {
		t.Errorf("probeNone must not claim responds to ping: %q", noneMsg)
	}
}

// Un host que no existe no se puede sondear por ICMP ni por TCP: el resultado
// debe ser "no comprobado", no "comprobadamente caído", porque lo segundo
// silenciaría la alerta de una configuración rota.
func TestHostInexistenteNoEsComprobado2427(t *testing.T) {
	up, tested := pingHostChecked("no-existe.invalid")
	if up {
		t.Fatalf("up = true para un host inexistente")
	}
	if tested {
		t.Fatalf("tested = true: no se pudo enviar ninguna sonda, no se ha comprobado nada")
	}
}
