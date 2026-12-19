package adapters

import (
	"math"
	"testing"
	"time"
)

// gatewayLive monta un Live con un gateway sondeado cuyas bocas suman 5,5 Gbps,
// que es la forma del equipo donde se midió #2412 (una boca de 2,5 Gbps y tres
// gigabit).
func gatewayLive(t *testing.T) *Live {
	t.Helper()
	d := openLiveTestDB(t)
	return &Live{db: d, now: fixedNow, lastPolled: map[string]*routerPolled{
		"gw": {
			cfg: RouterConfig{ID: "gw", IsGateway: true},
			ports: []EthPort{
				{Speed: "2.5 Gbps"}, {Speed: "1 Gbps"}, {Speed: "1 Gbps"}, {Speed: "1 Gbps"},
			},
		},
	}}
}

func setContracted(t *testing.T, l *Live, down, up string) {
	t.Helper()
	for _, kv := range []struct{ k, v string }{{wanSpeedDownKey, down}, {wanSpeedUpKey, up}} {
		if kv.v == "" {
			continue
		}
		if _, err := l.db.Exec("INSERT INTO kv (key, value) VALUES (?, ?)", kv.k, kv.v); err != nil {
			t.Fatalf("insert kv %s: %v", kv.k, err)
		}
	}
}

func insertGwBucket(t *testing.T, l *Live, ts time.Time, n int64, rxMax, rxAvg float64) {
	t.Helper()
	if _, err := l.db.Exec(`INSERT INTO metrics_buckets
		(router_id, bucket_ts, n, min_ts, rx_max, rx_avg)
		VALUES (?,?,?,?,?,?)`, "gw", ts.UnixMilli(), n, ts.UnixMilli(), rxMax, rxAvg); err != nil {
		t.Fatalf("insert bucket: %v", err)
	}
}

// minCapBps: el techo que no se conoce no manda, y sin ninguno no hay filtro.
func TestMinCapBps(t *testing.T) {
	cases := []struct{ a, b, want float64 }{
		{0, 0, math.MaxFloat64},
		{0, 1.25e9, 1.25e9},
		{6.05e9, 0, 6.05e9},
		{6.05e9, 1.25e9, 1.25e9},
		{1.25e9, 6.05e9, 1.25e9},
	}
	for _, c := range cases {
		if got := minCapBps(c.a, c.b); got != c.want {
			t.Fatalf("minCapBps(%v, %v) = %v, esperaba %v", c.a, c.b, got, c.want)
		}
	}
}

// La velocidad contratada del kv se lee en Mbps y sale en bps con el margen de
// sobreaprovisionamiento. Sin ajuste no hay techo contratado.
func TestContractedCapBps(t *testing.T) {
	l := gatewayLive(t)
	if got := l.contractedCapBps(wanSpeedDownKey); got != 0 {
		t.Fatalf("sin ajuste = %v, esperaba 0", got)
	}
	setContracted(t, l, "1000", "600")
	if got := l.contractedCapBps(wanSpeedDownKey); got != 1.25e9 {
		t.Fatalf("bajada = %v, esperaba 1.25e9 (1000 Mbps + 25%%)", got)
	}
	if got := l.contractedCapBps(wanSpeedUpKey); got != 750e6 {
		t.Fatalf("subida = %v, esperaba 750e6 (600 Mbps + 25%%)", got)
	}
}

// Un valor corrupto o a cero en el kv no debe convertirse en un techo de cero,
// que dejaría la tarjeta vacía: se trata como "no configurado".
func TestContractedCapBpsIgnoresGarbage(t *testing.T) {
	for _, v := range []string{"", "0", "-100", "no soy un número"} {
		l := gatewayLive(t)
		if _, err := l.db.Exec("INSERT INTO kv (key, value) VALUES (?, ?)", wanSpeedDownKey, v); err != nil {
			t.Fatalf("insert kv: %v", err)
		}
		if got := l.contractedCapBps(wanSpeedDownKey); got != 0 {
			t.Fatalf("valor %q dio techo %v, esperaba 0", v, got)
		}
	}
}

// El caso de #2412: el techo de bocas del equipo son 5,5 Gbps, así que los
// buckets de 1,3 a 2,5 Gbps lo atravesaban y el pico de 30 días seguía siendo
// imposible para una línea de 1 Gbps. Con la contratada configurada, el pico
// pasa a ser el mayor valor que cabe en la línea.
func TestWanRangeStatsUsesContractedSpeedAsCeiling(t *testing.T) {
	l := gatewayLive(t)
	setContracted(t, l, "1000", "1000")
	now := fixedNow()

	// La forma medida en producción: una semana con picos por encima de la
	// línea y un valor plausible que debe sobrevivir.
	insertGwBucket(t, l, now.AddDate(0, 0, -24), 2, 1002.8e6, 100e6) // plausible
	insertGwBucket(t, l, now.AddDate(0, 0, -23), 2, 2562.2e6, 1282.4e6)
	insertGwBucket(t, l, now.AddDate(0, 0, -22), 2, 2146.4e6, 1073.3e6)
	insertGwBucket(t, l, now.AddDate(0, 0, -21), 2, 1421.2e6, 714.5e6)
	insertGwBucket(t, l, now.AddDate(0, 0, -20), 1, 1729.8e6, 1729.8e6)

	st, ok := l.wanRangeStats("gw")["30d"]
	if !ok {
		t.Fatal("sin resumen de 30d")
	}
	if st.PeakMbps != 1002.8 {
		t.Fatalf("peak=%v Mbps, esperaba 1002.8: nada por encima de la línea debe pasar", st.PeakMbps)
	}
	if st.Samples != 2 {
		t.Fatalf("samples=%d, esperaba 2 (solo el bucket plausible)", st.Samples)
	}
}

// El techo contratado es de la línea, no del equipo: aplicarlo a un AP
// escondería tráfico interno real, que sí puede superar la WAN.
func TestRouterCapBpsAppliesContractOnlyToGateway(t *testing.T) {
	l := gatewayLive(t)
	setContracted(t, l, "1000", "1000")
	l.lastPolled["ap"] = &routerPolled{
		cfg:   RouterConfig{ID: "ap"},
		ports: []EthPort{{Speed: "2.5 Gbps"}, {Speed: "1 Gbps"}, {Speed: "1 Gbps"}, {Speed: "1 Gbps"}},
	}

	gwRx, _ := l.routerCapBps("gw")
	if gwRx != 1.25e9 {
		t.Fatalf("techo del gateway = %v, esperaba 1.25e9 (manda la línea)", gwRx)
	}
	apRx, _ := l.routerCapBps("ap")
	if !nearBps(apRx, 6.05e9) {
		t.Fatalf("techo del AP = %v, esperaba 6.05e9 (suma de bocas, 5.5 Gbps + 10%%)", apRx)
	}
}

// nearBps: los techos de bocas se calculan multiplicando, así que la igualdad
// exacta en coma flotante no es el contrato que se quiere comprobar.
func nearBps(got, want float64) bool {
	return math.Abs(got-want) < 1e3
}

// Bajada y subida se juzgan con su propio techo: una línea asimétrica no debe
// descartar bajada legítima por el límite de subida.
func TestRouterCapBpsSplitsDownAndUp(t *testing.T) {
	l := gatewayLive(t)
	setContracted(t, l, "1000", "300")
	rx, tx := l.routerCapBps("gw")
	if rx != 1.25e9 {
		t.Fatalf("rx=%v, esperaba 1.25e9", rx)
	}
	if tx != 375e6 {
		t.Fatalf("tx=%v, esperaba 375e6 (300 Mbps + 25%%)", tx)
	}
}

// Sin velocidad contratada el comportamiento es el de #2410: manda la suma de
// las bocas y no se esconde nada más.
func TestRouterCapBpsFallsBackToPortSum(t *testing.T) {
	l := gatewayLive(t)
	rx, tx := l.routerCapBps("gw")
	if !nearBps(rx, 6.05e9) || !nearBps(tx, 6.05e9) {
		t.Fatalf("rx=%v tx=%v, esperaba 6.05e9 en ambos sin contrato", rx, tx)
	}
}

// El gráfico de 24 h sale de la tabla raw y tenía el mismo agujero que el
// resumen: una muestra imposible se pintaba como pico de su punto y aplastaba
// la curva. Es la superficie donde se ve el síntoma reportado.
func TestMetricsHistoryIgnoresImplausibleRawSamples(t *testing.T) {
	l := gatewayLive(t)
	setContracted(t, l, "1000", "1000")
	// metricsHistory acota el rango con el reloj real, no con l.now, así que
	// las muestras van sobre la hora actual y no sobre fixedNow.
	insertMetric(t, l.db, "gw", time.Now().Add(-90*time.Minute), 120e6)
	insertMetric(t, l.db, "gw", time.Now().Add(-30*time.Minute), 2562.2e6)

	var peak float64
	for _, p := range l.metricsHistory("gw", "24h") {
		if p.down > peak {
			peak = p.down
		}
	}
	if peak != 120 {
		t.Fatalf("pico del gráfico = %v Mbps, esperaba 120: la muestra imposible no debe pintarse", peak)
	}
}

// Un router que todavía no se ha sondeado no tiene techo: mejor enseñar el dato
// crudo que esconderlo por no saber nada del equipo.
func TestRouterCapBpsUnknownRouterHasNoCeiling(t *testing.T) {
	l := gatewayLive(t)
	setContracted(t, l, "1000", "1000")
	rx, tx := l.routerCapBps("desconocido")
	if rx != math.MaxFloat64 || tx != math.MaxFloat64 {
		t.Fatalf("rx=%v tx=%v, esperaba infinito para un router sin sondear", rx, tx)
	}
}
