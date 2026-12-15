package snmp

import (
	"fmt"
	"math/big"
	"strings"
	"testing"

	"github.com/gnacho/netpulse/agent/macaddr"
	"github.com/gnacho/netpulse/server-go/internal/logonce"
	"github.com/gosnmp/gosnmp"
)

// #1036: la MAC base del bridge se normaliza a MAYÚSCULAS (#960) o MAC{} si
// el dato no es usable (OID ausente, vacío o longitud distinta de 6 octetos).
func TestMacFromPDU(t *testing.T) {
	good := gosnmp.SnmpPDU{Name: OidDot1dBaseBridgeAddress, Type: gosnmp.OctetString, Value: []byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x01}}
	if got := macFromPDU(good); got != macaddr.MustParse("02:00:00:00:00:01") {
		t.Errorf("bytes: obtuve %q, esperaba 02:00:00:00:00:01", got)
	}
	str := gosnmp.SnmpPDU{Name: OidDot1dBaseBridgeAddress, Type: gosnmp.OctetString, Value: string([]byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x02})}
	if got := macFromPDU(str); got != macaddr.MustParse("02:00:00:00:00:02") {
		t.Errorf("string: obtuve %q, esperaba 02:00:00:00:00:02", got)
	}
	short := gosnmp.SnmpPDU{Name: OidDot1dBaseBridgeAddress, Type: gosnmp.OctetString, Value: []byte{0x01, 0x02}}
	if got := macFromPDU(short); got.IsValid() {
		t.Errorf("PDU corta: obtuve %q, esperaba vacío", got)
	}
	long := gosnmp.SnmpPDU{Name: OidDot1dBaseBridgeAddress, Type: gosnmp.OctetString, Value: []byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x01, 0x99}}
	if got := macFromPDU(long); got.IsValid() {
		t.Errorf("PDU de 7 bytes: obtuve %q, esperaba vacío", got)
	}
	empty := gosnmp.SnmpPDU{Name: OidDot1dBaseBridgeAddress, Type: gosnmp.OctetString, Value: []byte{}}
	if got := macFromPDU(empty); got.IsValid() {
		t.Errorf("PDU vacía: obtuve %q, esperaba vacío", got)
	}
	noObj := gosnmp.SnmpPDU{Name: OidDot1dBaseBridgeAddress, Type: gosnmp.NoSuchObject, Value: nil}
	if got := macFromPDU(noObj); got.IsValid() {
		t.Errorf("nosuchobject: obtuve %q, esperaba vacío", got)
	}
}

// TestMacFromPDUWarnsOnce verifica que una PDU de longitud distinta de 6 bytes
// registra un único aviso con prefijo [netpulse:snmp] nombrando su OID y
// longitud, que un segundo sondeo idéntico no repite el aviso y que una PDU
// vacía se descarta en silencio.
func TestMacFromPDUWarnsOnce(t *testing.T) {
	var lines []string
	old := snmpWarn
	snmpWarn = logonce.NewWithLogf("[netpulse:snmp] ", func(f string, a ...any) {
		lines = append(lines, fmt.Sprintf(f, a...))
	})
	t.Cleanup(func() { snmpWarn = old })

	pdu := gosnmp.SnmpPDU{
		Name:  OidDot1dBaseBridgeAddress,
		Type:  gosnmp.OctetString,
		Value: []byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x01, 0x99},
	}
	empty := gosnmp.SnmpPDU{
		Name:  OidDot1dBaseBridgeAddress,
		Type:  gosnmp.OctetString,
		Value: []byte{},
	}

	if got := macFromPDU(empty); got.IsValid() {
		t.Fatalf("PDU vacía: obtuve %q, esperaba vacío", got)
	}
	if got := macFromPDU(pdu); got.IsValid() {
		t.Fatalf("primera PDU de 7 bytes: obtuve %q, esperaba vacío", got)
	}
	if got := macFromPDU(pdu); got.IsValid() {
		t.Fatalf("segunda PDU de 7 bytes: obtuve %q, esperaba vacío", got)
	}

	if len(lines) != 1 {
		t.Fatalf("avisos = %d (%q), esperaba exactamente 1", len(lines), lines)
	}
	if !strings.HasPrefix(lines[0], "[netpulse:snmp] ") ||
		!strings.Contains(lines[0], OidDot1dBaseBridgeAddress) ||
		!strings.Contains(lines[0], "len=7") {
		t.Fatalf("aviso inesperado: %q (esperaba prefijo [netpulse:snmp], OID %s y len=7)", lines[0], OidDot1dBaseBridgeAddress)
	}
}

// #1256: el Gauge32 del OID MikroTik da grados enteros; NoSuchInstance u
// otro tipo dejan la vital a null (ok=false), y un valor fuera de rango
// físico se descarta como basura.
func TestMikrotikTempFromPDU(t *testing.T) {
	good := gosnmp.SnmpPDU{Name: OidMikrotikTemp, Type: gosnmp.Gauge32, Value: big.NewInt(60)}
	if n, ok := mikrotikTempFromPDU(good); !ok || n != 60 {
		t.Errorf("gauge 60: got (%d,%v)", n, ok)
	}
	noObj := gosnmp.SnmpPDU{Name: OidMikrotikTemp, Type: gosnmp.NoSuchInstance, Value: nil}
	if _, ok := mikrotikTempFromPDU(noObj); ok {
		t.Error("nosuchinstance debe dar ok=false")
	}
	str := gosnmp.SnmpPDU{Name: OidMikrotikTemp, Type: gosnmp.OctetString, Value: "60"}
	if _, ok := mikrotikTempFromPDU(str); ok {
		t.Error("octetstring debe dar ok=false")
	}
	hot := gosnmp.SnmpPDU{Name: OidMikrotikTemp, Type: gosnmp.Gauge32, Value: big.NewInt(900)}
	if _, ok := mikrotikTempFromPDU(hot); ok {
		t.Error("900 fuera de rango debe dar ok=false")
	}
}

// #1725: la health table de RouterOS. Muestra real de un CRS305 (RouterOS
// 7.25), que es el caso que #1256 no cubría:
//
//	.100.1.2.17 = STRING: "cpu-temperature"
//	.100.1.3.17 = INTEGER: 48
//	.100.1.4.17 = INTEGER: 1
//
// El Get de 100.1.3.52.0 no contestaba nunca aquí (NoSuchObject), así que la
// temperatura se quedaba en null con el dato puesto en la tabla de al lado.
func TestMikrotikHealthRowsPareaNombreYValor(t *testing.T) {
	names := []gosnmp.SnmpPDU{
		{Name: OidMikrotikHealthName + ".17", Type: gosnmp.OctetString, Value: "cpu-temperature"},
		{Name: OidMikrotikHealthName + ".18", Type: gosnmp.OctetString, Value: "switch-fan-state"},
		{Name: OidMikrotikHealthName + ".19", Type: gosnmp.OctetString, Value: "board-temperature"},
	}
	values := []gosnmp.SnmpPDU{
		{Name: OidMikrotikHealthValue + ".17", Type: gosnmp.Integer, Value: big.NewInt(48)},
		{Name: OidMikrotikHealthValue + ".18", Type: gosnmp.Integer, Value: big.NewInt(1)},
		{Name: OidMikrotikHealthValue + ".19", Type: gosnmp.Integer, Value: big.NewInt(51)},
		{Name: OidMikrotikHealthValue + ".52.0", Type: gosnmp.Integer, Value: big.NewInt(60)},
	}
	rows := mikrotikHealthRows(names, values)
	if len(rows) != 3 {
		t.Fatalf("filas = %d, want 3 (el scalar .52.0 no es una fila de la tabla): %v", len(rows), rows)
	}
	if rows["cpu-temperature"] != 48 || rows["board-temperature"] != 51 {
		t.Fatalf("apareadas mal: %v", rows)
	}
	if temp, ok := ParseMikrotikHealth(rows); !ok || temp != 48 {
		t.Fatalf("temp = %d/%v, want 48/true (cpu-temperature manda)", temp, ok)
	}
}

func TestParseMikrotikHealthFallbackYDescartes(t *testing.T) {
	// Equipo que no nombra la sonda "cpu-temperature": el punto caliente de
	// las filas de temperatura, no la primera que responde el walk.
	rows := map[string]int{"board-temperature": 47, "switch-temperature": 53, "fan-state": 1}
	if temp, ok := ParseMikrotikHealth(rows); !ok || temp != 53 {
		t.Errorf("temp = %d/%v, want 53 (máximo de las filas de temperatura)", temp, ok)
	}
	// cpu-temperature gana aunque haya otra fila más caliente: es la lectura
	// que /system health imprime como CPU.
	conCpu := map[string]int{"cpu-temperature": 48, "switch-temperature": 61}
	if temp, ok := ParseMikrotikHealth(conCpu); !ok || temp != 48 {
		t.Errorf("temp = %d/%v, want 48 (la sonda nombrada manda)", temp, ok)
	}
	if _, ok := ParseMikrotikHealth(map[string]int{"fan-state": 1, "pcie-power": 12}); ok {
		t.Error("una tabla sin ninguna fila de temperatura no da temperatura")
	}
	if _, ok := ParseMikrotikHealth(nil); ok {
		t.Error("tabla vacía ok=false: la vital se queda en null (#441)")
	}
}

// Las descripciones reales de los cuatro equipos de la flota que sirvieron de
// muestra: dos MikroTik (un firmware y otro) y dos que no, para los que
// preguntar la tabla costaría un timeout por poll.
func TestDeclaresMikrotik(t *testing.T) {
	for _, descr := range []string{
		"RouterOS CRS305-1G-4S+ 7.25",
		"RouterOS hEX",
		"CSS610-8G-2S+ SwOS v2.21",
	} {
		if !declaresMikrotik(descr) {
			t.Errorf("%q es MikroTik y se descartó", descr)
		}
	}
	for _, descr := range []string{
		"FN SWITCH 8 PRO",
		"Netgear XS708T 8-Port 10-Gigabit Copper Smart Managed Pro Switch",
		"Linux ds1821plus 5.2",
		"",
	} {
		if declaresMikrotik(descr) {
			t.Errorf("%q no es MikroTik y se caminaría su tabla", descr)
		}
	}
}
