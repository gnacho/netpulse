package probe

// #2408: el contrato de `wwand` contra las dos capturas reales que mandó el
// reportero, una con el equipo en LTE puro y otra en 5G-NSA. Las dos son del
// mismo Zyxel NR7101 con un Quectel RG502Q-EA dentro, y llegaron con horas de
// diferencia, así que la pareja sirve justo para lo que importa aquí: ver qué
// claves desaparecen al caerse el 5G en vez de adivinarlo.
//
// Lo único que se les ha cambiado son las direcciones IP que el operador
// asignó a su línea, sustituidas por las de documentación. No las lee nadie en
// este parser, y no son dato que deba vivir en el repositorio.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return string(b)
}

func soloModem(t *testing.T, statusFile string) Modem {
	t.Helper()
	mods := ParseWwandStatus(fixture(t, statusFile))
	if len(mods) != 1 {
		t.Fatalf("%s: %d módems, se esperaba 1", statusFile, len(mods))
	}
	return mods[0]
}

func TestWwandStatusLte(t *testing.T) {
	m := soloModem(t, "wwand-status-lte.json")

	if m.Name != "wwmodem_auto" {
		t.Errorf("nombre: %q", m.Name)
	}
	if m.State != "READY" || m.Rat != "LTE" {
		t.Errorf("estado/rat: %q %q", m.State, m.Rat)
	}
	if m.Manufacturer != "Quectel" || m.Model != "RG502Q-EA" {
		t.Errorf("módulo: %q %q", m.Manufacturer, m.Model)
	}
	if m.Firmware != "RG502QEAACR13A02M4G_ZYXEL" {
		t.Errorf("firmware: %q", m.Firmware)
	}
	// La etiqueta de la SIM es lo que pidió el reportero para poder separar
	// dos SIM en la interfaz, y lleva espacios de verdad.
	if m.SimName != "Wind - Iot" {
		t.Errorf("sim: %q", m.SimName)
	}
	if !m.Attached || m.Apn != "internet.it" {
		t.Errorf("sesión: attached=%v apn=%q", m.Attached, m.Apn)
	}
	if m.Operator != "WINDTRE" || m.Roaming {
		t.Errorf("red: %q roaming=%v", m.Operator, m.Roaming)
	}
	if m.TempC == nil || *m.TempC != 36 {
		t.Errorf("temperatura: %s", grados(m.TempC))
	}
	if m.ThermalMitigated || m.ThermalLevel != 0 {
		t.Errorf("térmico: mitigado=%v nivel=%d", m.ThermalMitigated, m.ThermalLevel)
	}
	if m.PinEnabled || m.SimBlocked != "" {
		t.Errorf("sim: pin=%v bloqueo=%q", m.PinEnabled, m.SimBlocked)
	}
	if m.ProtoErrors != 0 || m.QmiErrors != 0 || m.TxTimeouts != 0 {
		t.Errorf("errores: %d %d %d", m.ProtoErrors, m.QmiErrors, m.TxTimeouts)
	}
}

// Lo que NO se guarda es tan parte del contrato como lo que sí: la captura
// trae imei, imsi, iccid y msisdn, y ninguno debe aparecer en el payload.
func TestWwandStatusNoLlevaIdentidadDeAbonado(t *testing.T) {
	mods := ParseWwandStatus(fixture(t, "wwand-status-nsa.json"))
	b, err := json.Marshal(mods)
	if err != nil {
		t.Fatal(err)
	}
	for _, prohibido := range []string{"imei", "imsi", "iccid", "msisdn", "euicc"} {
		if containsFold(string(b), prohibido) {
			t.Errorf("el payload menciona %q", prohibido)
		}
	}
}

func TestWwandStatusNsa(t *testing.T) {
	m := soloModem(t, "wwand-status-nsa.json")
	// El módem dice en qué tecnología está; no se deduce de qué celdas haya.
	if m.Rat != "5G-NSA" {
		t.Errorf("rat: %q", m.Rat)
	}
	if m.TempC == nil || *m.TempC != 35 {
		t.Errorf("temperatura: %s", grados(m.TempC))
	}
}

// En LTE puro `cells.serving.nr` llega como null y no hay `signal.nr5g`: no
// puede salir una celda 5G vacía de ahí.
func TestWwandCeldasLteSinNr(t *testing.T) {
	m := soloModem(t, "wwand-status-lte.json")
	ApplyModemCells(&m, fixture(t, "wwand-cells-lte.json"))

	if m.Serving == nil || m.Serving.Lte == nil {
		t.Fatalf("sin celda LTE: %+v", m.Serving)
	}
	if m.Serving.Nr != nil {
		t.Errorf("celda 5G inventada: %+v", m.Serving.Nr)
	}
	c := m.Serving.Lte
	if c.Band != 7 || c.Pci != 211 || c.WidthMHz != 20 {
		t.Errorf("identidad: banda=%d pci=%d ancho=%v", c.Band, c.Pci, c.WidthMHz)
	}
	// La celda LTE llama earfcn a su frecuencia y la 5G la llama arfcn; el
	// panel las lee por el mismo campo.
	if c.Arfcn != 3350 {
		t.Errorf("arfcn: %d", c.Arfcn)
	}
	if c.RsrpDbm == nil || *c.RsrpDbm != -95 {
		t.Errorf("rsrp: %s", db(c.RsrpDbm))
	}
	if c.RsrqDb == nil || *c.RsrqDb != -10 {
		t.Errorf("rsrq: %s", db(c.RsrqDb))
	}
	if c.RssiDbm == nil || *c.RssiDbm != -64 {
		t.Errorf("rssi: %s", db(c.RssiDbm))
	}
	// 13 dB de la celda servidora, no los 100 de `signal.lte.snr`, que son
	// décimas y de otro camino.
	if c.SinrDb == nil || *c.SinrDb != 13 {
		t.Errorf("sinr: %s", db(c.SinrDb))
	}
}

func TestWwandCeldasNsa(t *testing.T) {
	m := soloModem(t, "wwand-status-nsa.json")
	ApplyModemCells(&m, fixture(t, "wwand-cells-nsa.json"))

	if m.Serving == nil || m.Serving.Nr == nil || m.Serving.Lte == nil {
		t.Fatalf("en NSA hacen falta las dos celdas: %+v", m.Serving)
	}
	// En NSA el ancla LTE sigue ahí: un panel que solo enseñe la 5G esconde la
	// mitad del enlace.
	if lte := m.Serving.Lte; lte.Band != 3 || lte.Arfcn != 1650 {
		t.Errorf("ancla LTE: banda=%d arfcn=%d", lte.Band, lte.Arfcn)
	}
	nr := m.Serving.Nr
	if nr.Mode != "NSA" {
		t.Errorf("modo: %q", nr.Mode)
	}
	if nr.Band != 78 || nr.Arfcn != 638016 || nr.Pci != 498 || nr.WidthMHz != 60 {
		t.Errorf("identidad 5G: banda=%d arfcn=%d pci=%d ancho=%v", nr.Band, nr.Arfcn, nr.Pci, nr.WidthMHz)
	}
	if nr.RsrpDbm == nil || *nr.RsrpDbm != -89 {
		t.Errorf("rsrp 5G: %s", db(nr.RsrpDbm))
	}
	if nr.SinrDb == nil || *nr.SinrDb != 14 {
		t.Errorf("sinr 5G: %s", db(nr.SinrDb))
	}
	// `nr5g_rsrq` viaja fuera del objeto nr5g, pero aquí la celda servidora ya
	// trae el suyo y manda ella.
	if nr.RsrqDb == nil || *nr.RsrqDb != -11 {
		t.Errorf("rsrq 5G: %s", db(nr.RsrqDb))
	}
}

// Las portadoras agregadas son el ancho real del enlace. La principal no trae
// `state` y está activa por definición; una secundaria con state distinto de 1
// está configurada y apagada, que no es lo mismo.
func TestWwandPortadorasAgregadas(t *testing.T) {
	m := soloModem(t, "wwand-status-nsa.json")
	ApplyModemCells(&m, fixture(t, "wwand-cells-nsa.json"))

	if len(m.Carriers) != 4 {
		t.Fatalf("%d portadoras, se esperaban 4: %+v", len(m.Carriers), m.Carriers)
	}
	pcc := m.Carriers[0]
	if pcc.Role != "PCC" || !pcc.Active {
		t.Errorf("principal: rol=%q activa=%v", pcc.Role, pcc.Active)
	}
	if pcc.Arfcn != 1650 || pcc.WidthMHz != 20 {
		t.Errorf("principal: arfcn=%d ancho=%v", pcc.Arfcn, pcc.WidthMHz)
	}
	total := 0.0
	for _, c := range m.Carriers {
		if c.Active {
			total += c.WidthMHz
		}
	}
	// 20 + 20 + 10 + 20: el total se calcula al pintar, no se guarda, pero el
	// dato para calcularlo tiene que estar completo.
	if total != 70 {
		t.Errorf("ancho agregado: %v MHz", total)
	}
}

// Un equipo sin wwand: el comando no existe, la salida viene vacía y la sección
// tiene que quedar AUSENTE del payload, no vacía. Es el caso de todos los
// equipos de todas las instalaciones de hoy.
func TestWwandSinModem(t *testing.T) {
	for _, salida := range []string{"", "   \n", "{}", `{"modems":{}}`, "Command failed: Not found", `{"modems":`} {
		if got := ParseWwandStatus(salida); got != nil {
			t.Errorf("salida %q: %+v", salida, got)
		}
	}
}

// Una segunda llamada que falla deja el módem con lo que dio la primera, en vez
// de tirarlo entero: la identidad y la temperatura siguen siendo útiles sin
// señal.
func TestWwandCeldasRotasNoBorranElModem(t *testing.T) {
	for _, salida := range []string{"", "Command failed: Not found", "{}", `{"cells":{"serving":{"lte":null,"nr":null}}}`} {
		m := soloModem(t, "wwand-status-nsa.json")
		ApplyModemCells(&m, salida)
		if m.Rat != "5G-NSA" || m.TempC == nil {
			t.Errorf("salida %q se llevó el módem por delante: %+v", salida, m)
		}
		if m.Serving != nil {
			t.Errorf("salida %q inventó celda: %+v", salida, m.Serving)
		}
	}
}

// El respaldo por `signal.*`. No se ha visto en campo todavía: en las dos
// capturas reales la celda servidora siempre trae sus medidas, así que esta
// rama nunca llega a tocarse con ellas. Que exista es porque el firmware trata
// `signal` y `cells` como secciones independientes, cada una con su propio
// `_result`, así que una puede responder y la otra no.
//
// La fixtura se deriva de la real quitándole `cells`, en vez de escribirla a
// mano: así lo que se prueba es la misma carga que manda el equipo.
func TestWwandRespaldoPorSignal(t *testing.T) {
	var crudo map[string]any
	if err := json.Unmarshal([]byte(fixture(t, "wwand-cells-nsa.json")), &crudo); err != nil {
		t.Fatal(err)
	}
	delete(crudo, "cells")
	b, err := json.Marshal(crudo)
	if err != nil {
		t.Fatal(err)
	}

	m := soloModem(t, "wwand-status-nsa.json")
	ApplyModemCells(&m, string(b))
	if m.Serving == nil || m.Serving.Lte == nil || m.Serving.Nr == nil {
		t.Fatalf("sin celdas de respaldo: %+v", m.Serving)
	}
	// Aquí sí manda `signal`, con sus decimales.
	if got := m.Serving.Lte.RsrpDbm; got == nil || *got != -80.3 {
		t.Errorf("rsrp LTE: %s", db(got))
	}
	// Y aquí está la trampa del contrato: `snr` llega en décimas de decibelio.
	// 146 es 14,6 dB. Sin dividir, el panel diría que hay 146 dB de SINR, que
	// no es una señal buenísima sino un número imposible.
	if got := m.Serving.Lte.SinrDb; got == nil || *got != 14.6 {
		t.Errorf("sinr LTE desde signal: %s", db(got))
	}
	if got := m.Serving.Nr.SinrDb; got == nil || *got != 14.5 {
		t.Errorf("sinr 5G desde signal: %s", db(got))
	}
	// `nr5g_rsrq` cuelga fuera del objeto nr5g; sin leerlo ahí, la celda 5G se
	// queda sin calidad.
	if got := m.Serving.Nr.RsrqDb; got == nil || *got != -11 {
		t.Errorf("rsrq 5G desde nr5g_rsrq: %s", db(got))
	}
}

// El firmware responde en prosa si hay sesión de datos, y "attached" es el
// único valor que lo significa. Un equipo a medio enganchar dice otra cosa, y
// el panel tiene que leerlo como que no hay sesión en vez de como que hay una.
func TestWwandSesionSoloConAttached(t *testing.T) {
	for texto, quiero := range map[string]bool{
		"attached":     true,
		"ATTACHED":     true,
		"detached":     false,
		"attaching":    false,
		"detaching":    false,
		"unknown":      false,
		"":             false,
		"not attached": false,
	} {
		var crudo map[string]any
		if err := json.Unmarshal([]byte(fixture(t, "wwand-status-nsa.json")), &crudo); err != nil {
			t.Fatal(err)
		}
		modems := crudo["modems"].(map[string]any)
		m := modems["wwmodem_auto"].(map[string]any)
		m["attach_info"].(map[string]any)["state_text"] = texto
		b, err := json.Marshal(crudo)
		if err != nil {
			t.Fatal(err)
		}
		got := ParseWwandStatus(string(b))
		if len(got) != 1 {
			t.Fatalf("%q: %d módems", texto, len(got))
		}
		if got[0].Attached != quiero {
			t.Errorf("state_text %q: attached=%v, se esperaba %v", texto, got[0].Attached, quiero)
		}
	}
}

// Una sección `signal` que responde con los objetos vacíos no es una celda. Sin
// esta guarda el panel pintaría una celda sin banda, sin frecuencia y sin un
// solo nivel, que es peor que no pintar nada: parece que hay cobertura.
func TestWwandSignalVacioNoEsCelda(t *testing.T) {
	m := soloModem(t, "wwand-status-nsa.json")
	ApplyModemCells(&m, `{"signal":{"lte":{},"nr5g":{}}}`)
	if m.Serving != nil {
		t.Errorf("celda vacía inventada: %+v", m.Serving)
	}
}

// Varios módems en un equipo: el reportero avisó de que `status` se construye
// sobre una lista. El mapa de ubus no tiene orden y el de Go tampoco, así que
// se ordenan por nombre para que dos rondas seguidas produzcan el mismo
// payload y un diff del servidor signifique que algo cambió de verdad.
//
// Se parsea muchas veces a propósito. Con tres módems, quitar la ordenación
// deja un test que falla una de cada tres veces, que es peor que no tenerlo:
// medido, con tres pasadas pasaba en verde y hacían falta treinta para verlo
// caer. Repitiendo aquí dentro, el fallo es seguro en una sola pasada.
func TestWwandVariosModemsEnOrden(t *testing.T) {
	var crudo map[string]any
	if err := json.Unmarshal([]byte(fixture(t, "wwand-status-nsa.json")), &crudo); err != nil {
		t.Fatal(err)
	}
	modems, _ := crudo["modems"].(map[string]any)
	uno := modems["wwmodem_auto"]
	quiero := []string{"wwmodem_auto"}
	for _, suf := range []string{"a", "b", "m", "x", "z"} {
		modems["wwmodem_"+suf] = uno
		quiero = append(quiero, "wwmodem_"+suf)
	}
	sort.Strings(quiero)
	b, err := json.Marshal(crudo)
	if err != nil {
		t.Fatal(err)
	}

	for pasada := 0; pasada < 50; pasada++ {
		mods := ParseWwandStatus(string(b))
		if len(mods) != len(quiero) {
			t.Fatalf("pasada %d: %d módems", pasada, len(mods))
		}
		for i, n := range quiero {
			if mods[i].Name != n {
				t.Fatalf("pasada %d, posición %d: %q, se esperaba %q", pasada, i, mods[i].Name, n)
			}
		}
	}
}

// db y grados imprimen el valor y no la dirección: un fallo que dice
// "sinr: 0x146db7792d40" obliga a volver a ejecutar el test con un print.
func db(v *float64) string {
	if v == nil {
		return "(ausente)"
	}
	return fmt.Sprintf("%g", *v)
}

func grados(v *int) string {
	if v == nil {
		return "(ausente)"
	}
	return fmt.Sprintf("%d", *v)
}

func containsFold(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if equalFoldASCII(s[i:i+len(sub)], sub) {
			return true
		}
	}
	return false
}

func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if 'A' <= x && x <= 'Z' {
			x += 'a' - 'A'
		}
		if 'A' <= y && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}
