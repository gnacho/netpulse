// health_wan_wifi_test.go - las subnotas WAN y WiFi miden algo (#2450).
//
// computeHealth declaraba wanScore y wifiScore a 100 y no volvía a tocarlas:
// dos de las cuatro barras de la portada eran constantes pasara lo que pasara
// en la red. Lo tapó la demo, que sirve 98 y 88 fijos, así que la captura
// parecía correcta. Estos tests fijan tanto el cálculo como la distinción
// entre "no hay nada que reprochar" y "no hay fuente que mirar".
package adapters

import "testing"

// sub devuelve la subnota por clave.
func sub(t *testing.T, h HealthScore, key string) Subscore {
	t.Helper()
	for _, s := range h.Subscores {
		if s.Key == key {
			return s
		}
	}
	t.Fatalf("falta la subnota %q en %+v", key, h.Subscores)
	return Subscore{}
}

func wifiDev(signal *int, online bool, band string) Device {
	return Device{SignalDbm: signal, Online: online, Band: band}
}

func dbm(v int) *int { return &v }

// 1. Sin señales, las dos barras dicen "sin datos" en vez de un 100 verde.
// Este era el caso del gateway auditado: salud 100/100 "sin penalizaciones"
// con la bajada WAN plana desde hacía diecinueve días.
func TestSubscoresNoDataWithoutSignals(t *testing.T) {
	h := computeHealth(nil, nil, nil, nil)
	for _, key := range []string{"wan", "wifi"} {
		if s := sub(t, h, key); !s.NoData {
			t.Fatalf("%s: NoData=false sin ninguna fuente (score=%d)", key, s.Score)
		}
	}
	// Infra y servicios SÍ tienen nota: su fuente es la lista de routers,
	// que puede estar legítimamente vacía y sin nada que penalizar.
	if s := sub(t, h, "infra"); s.NoData {
		t.Fatal("infra no debería quedar sin datos")
	}
}

// 2. La WAN caída (100 % de pérdida) vacía su barra, baja la nota global y
// aparece en el desglose: es la parte que alguien está esperando ver.
func TestWanDownZeroesSubscoreAndGlobal(t *testing.T) {
	h := computeHealth(nil, nil, nil, &healthSignals{
		wan: &WAN{LossPct: 100}, wanLossKnown: true,
	})
	if s := sub(t, h, "wan"); s.Score != 0 || s.NoData {
		t.Fatalf("wan = %+v, esperado 0 con datos", s)
	}
	if h.Score != 70 {
		t.Fatalf("nota global = %d, esperado 70", h.Score)
	}
	if len(h.Breakdown) != 1 || h.Breakdown[0].Label != "WAN caída" {
		t.Fatalf("desglose = %+v", h.Breakdown)
	}
}

// 3. La pérdida parcial y la latencia se quedan en la barra de WAN y NO
// arrastran la nota global: degradan la experiencia sin que la red esté rota.
func TestWanLossAndLatencyStayInTheirOwnBar(t *testing.T) {
	cases := []struct {
		name string
		sig  healthSignals
		want int
	}{
		{"5 % de pérdida", healthSignals{wan: &WAN{LossPct: 5}, wanLossKnown: true}, 90},
		{"pérdida acotada al 40", healthSignals{wan: &WAN{LossPct: 80}, wanLossKnown: true}, 60},
		{"latencia justo en el umbral", healthSignals{wan: &WAN{LatencyMs: 100}, wanLatencyKnown: true}, 100},
		{"latencia a mitad de rampa", healthSignals{wan: &WAN{LatencyMs: 175}, wanLatencyKnown: true}, 85},
		{"latencia pasada de vueltas", healthSignals{wan: &WAN{LatencyMs: 900}, wanLatencyKnown: true}, 70},
	}
	for _, c := range cases {
		sig := c.sig
		h := computeHealth(nil, nil, nil, &sig)
		if s := sub(t, h, "wan"); s.Score != c.want {
			t.Fatalf("%s: wan = %d, esperado %d", c.name, s.Score, c.want)
		}
		if h.Score != 100 {
			t.Fatalf("%s: la nota global bajó a %d sin que la WAN esté caída", c.name, h.Score)
		}
		if len(h.Breakdown) != 0 {
			t.Fatalf("%s: desglose = %+v, esperado vacío", c.name, h.Breakdown)
		}
	}
}

// 4. El cero ambiguo: una WAN que reporta 0 ms porque su agente no manda
// latencia no puede puntuar igual que una que midió 0 ms de verdad. Sin el
// flag, el dato no entra.
func TestWanZeroWithoutSourceIsNotAMeasurement(t *testing.T) {
	h := computeHealth(nil, nil, nil, &healthSignals{wan: &WAN{LatencyMs: 0, LossPct: 0}})
	s := sub(t, h, "wan")
	if s.NoData {
		t.Fatal("hay WAN que juzgar, no debería ser NoData")
	}
	if s.Score != 100 {
		t.Fatalf("wan = %d: un cero sin fuente no debe penalizar ni premiar de más", s.Score)
	}
}

// 5. La barra WiFi sigue la proporción de clientes mal servidos con el umbral
// que ya está configurado en Ajustes, no con uno nuevo.
func TestWifiSubscoreFollowsWeakRatio(t *testing.T) {
	// 1 de 4 por debajo de -75 dBm = 25 %.
	devices := []Device{
		wifiDev(dbm(-45), true, "5 GHz"),
		wifiDev(dbm(-60), true, "5 GHz"),
		wifiDev(dbm(-70), true, "2.4 GHz"),
		wifiDev(dbm(-87), true, "2.4 GHz"),
	}
	total, weak := wifiHealthSignals(devices, -75)
	if total != 4 || weak != 1 {
		t.Fatalf("recuento = %d/%d, esperado 1/4", weak, total)
	}
	h := computeHealth(nil, nil, nil, &healthSignals{wifiTotal: total, wifiWeak: weak})
	if s := sub(t, h, "wifi"); s.Score != 75 {
		t.Fatalf("wifi = %d, esperado 75", s.Score)
	}
}

// 6. Un cliente aislado lejos del AP no es un fallo de la red: mueve su barra
// pero no la nota global. Es el caso medido en producción, 1 de 114.
func TestLoneWeakClientDoesNotMoveGlobalScore(t *testing.T) {
	h := computeHealth(nil, nil, nil, &healthSignals{wifiTotal: 114, wifiWeak: 1})
	if s := sub(t, h, "wifi"); s.Score != 99 {
		t.Fatalf("wifi = %d, esperado 99", s.Score)
	}
	if h.Score != 100 {
		t.Fatalf("nota global = %d: un solo cliente débil no debe moverla", h.Score)
	}
	if len(h.Breakdown) != 0 {
		t.Fatalf("desglose = %+v, esperado vacío", h.Breakdown)
	}
}

// 7. A partir de una cuarta parte de los clientes, deja de ser anecdótico y la
// nota global se entera, con su línea en el desglose.
func TestWidespreadWeakSignalReachesGlobalScore(t *testing.T) {
	h := computeHealth(nil, nil, nil, &healthSignals{wifiTotal: 8, wifiWeak: 2})
	if s := sub(t, h, "wifi"); s.Score != 75 {
		t.Fatalf("wifi = %d, esperado 75", s.Score)
	}
	if h.Score != 95 {
		t.Fatalf("nota global = %d, esperado 95", h.Score)
	}
	want := "señal WiFi débil en 2 de 8 clientes"
	if len(h.Breakdown) != 1 || h.Breakdown[0].Label != want {
		t.Fatalf("desglose = %+v, esperado %q", h.Breakdown, want)
	}
}

// 8. Lo que no se mide no cuenta: cable, clientes desconectados y clientes sin
// señal medida quedan fuera del recuento. Si no queda ninguno, la barra dice
// "sin datos" en vez de dar un sobresaliente a un WiFi que nadie ha visto.
func TestWifiSignalsIgnoreWhatIsNotMeasured(t *testing.T) {
	devices := []Device{
		wifiDev(dbm(-90), false, "5 GHz"), // offline
		wifiDev(nil, true, "5 GHz"),       // sin medida
		wifiDev(dbm(-90), true, "cable"),  // cableado
	}
	total, weak := wifiHealthSignals(devices, -75)
	if total != 0 || weak != 0 {
		t.Fatalf("recuento = %d/%d, esperado 0/0", weak, total)
	}
	h := computeHealth(nil, nil, nil, &healthSignals{wifiTotal: total, wifiWeak: weak})
	if s := sub(t, h, "wifi"); !s.NoData {
		t.Fatalf("wifi = %+v, esperado sin datos", s)
	}
}

// 9. Las dos mitades son independientes: tener WAN no inventa una nota de WiFi
// ni al revés.
func TestWanAndWifiNoDataAreIndependent(t *testing.T) {
	h := computeHealth(nil, nil, nil, &healthSignals{wan: &WAN{}, wanLossKnown: true})
	if sub(t, h, "wan").NoData {
		t.Fatal("wan debería tener nota")
	}
	if !sub(t, h, "wifi").NoData {
		t.Fatal("wifi debería quedar sin datos")
	}
	h = computeHealth(nil, nil, nil, &healthSignals{wifiTotal: 3, wifiWeak: 0})
	if !sub(t, h, "wan").NoData {
		t.Fatal("wan debería quedar sin datos")
	}
	if s := sub(t, h, "wifi"); s.NoData || s.Score != 100 {
		t.Fatalf("wifi = %+v, esperado 100 con datos", s)
	}
}
