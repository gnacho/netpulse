// icmp_hint_2445_test.go - #2445.
//
// El aviso de "no hay ICMP" traía una receta que NO funciona donde el aviso
// aparece. Decía `sysctl -w net.ipv4.ping_group_range="0 2147483647"`, y un
// contenedor LXC mapea un rango acotado de gids: el rango no puede nombrar uno
// fuera del mapeo, así que el kernel lo rechaza. Medido en el CT auditado:
// `Invalid argument`. El operador que copia la línea recibe un error y concluye
// razonablemente que no se puede habilitar, que es como esa instancia pasó
// meses sin ICMP.
//
// La receta correcta nombra SOLO el grupo con el que corre el servicio: ese gid
// está por definición dentro del mapeo, es el mínimo privilegio, y evita
// CAP_NET_RAW, que un socket de datagrama no necesita.
package adapters

import (
	"strings"
	"testing"
)

// El caso del bug: el valor que se imprimía antes no puede volver a aparecer,
// porque es exactamente el que el kernel rechaza en contenedor.
func TestLaPistaNoRecomiendaElRangoQueElKernelRechaza2445(t *testing.T) {
	hint := icmpEnableHint(986)
	if strings.Contains(hint, "2147483647") {
		t.Fatalf("la pista vuelve a recomendar el rango completo, que da Invalid argument en LXC: %s", hint)
	}
	if strings.Contains(hint, "CAP_NET_RAW") {
		t.Fatalf("un socket ICMP de datagrama no necesita CAP_NET_RAW; pedirlo es privilegio de más: %s", hint)
	}
}

// La pista tiene que llevar el gid REAL, porque su valor está en que el
// operador pueda copiarla tal cual en ESE host.
func TestLaPistaLlevaElGidDelProceso2445(t *testing.T) {
	hint := icmpEnableHint(986)
	if !strings.Contains(hint, `net.ipv4.ping_group_range="986 986"`) {
		t.Fatalf("la pista debe traer el comando exacto con el gid del servicio: %s", hint)
	}
}

// Otro gid produce otro comando: si el número estuviera incrustado, la pista
// sería correcta solo en la máquina donde se escribió.
func TestLaPistaCambiaConElGid2445(t *testing.T) {
	a, b := icmpEnableHint(986), icmpEnableHint(1001)
	if a == b {
		t.Fatalf("la pista no depende del gid, así que estaría incrustada")
	}
	if !strings.Contains(b, `"1001 1001"`) {
		t.Fatalf("gid 1001 no aparece en su propia pista: %s", b)
	}
}

// Correr como root es legítimo (gid 0) y el rango "0 0" es válido: la pista no
// debe quedarse en blanco ni inventar otro número en ese caso.
func TestGidCeroSigueDandoUnComandoValido2445(t *testing.T) {
	hint := icmpEnableHint(0)
	if !strings.Contains(hint, `"0 0"`) {
		t.Fatalf("con gid 0 la pista debe decir \"0 0\": %s", hint)
	}
}

// Un gid negativo no existe; antes que imprimir un comando que el kernel
// rechazaría, se acota. Es defensa contra un valor imposible, no un caso real.
func TestGidNegativoNoProduceUnComandoRoto2445(t *testing.T) {
	hint := icmpEnableHint(-7)
	if strings.Contains(hint, "-7") {
		t.Fatalf("un gid negativo no puede llegar al comando: %s", hint)
	}
}

// La pista solo sirve si dice qué hace falta para que sobreviva a un reinicio:
// el sysctl suelto se pierde y el operador vuelve al mismo sitio.
func TestLaPistaDiceComoHacerloPersistente2445(t *testing.T) {
	hint := icmpEnableHint(986)
	if !strings.Contains(hint, "sysctl.d") {
		t.Fatalf("sin la parte persistente la receta se pierde en el siguiente reinicio: %s", hint)
	}
}
