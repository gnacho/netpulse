package adapters

import (
	"math"
	"testing"
	"time"
)

// #2410: el techo es la suma de las bocas, o sea lo máximo que el equipo puede
// mover por sus cables. Una boca sin velocidad conocida no suma.
func TestRouterNetCapMbpsSumsKnownPortSpeeds(t *testing.T) {
	cases := []struct {
		name  string
		ports []EthPort
		want  int
	}{
		{"sin bocas", nil, 0},
		{"velocidades desconocidas", []EthPort{{Speed: ""}, {Speed: "???"}}, 0},
		{"gigabit y 2.5G", []EthPort{{Speed: "1 Gbps"}, {Speed: "2.5 Gbps"}}, 3500},
		{"mezcla con bocas caídas", []EthPort{{Speed: "1 Gbps"}, {Speed: ""}, {Speed: "100 Mbps"}}, 1100},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := routerNetCapMbps(c.ports); got != c.want {
				t.Fatalf("routerNetCapMbps = %d, esperaba %d", got, c.want)
			}
		})
	}
}

// Cada dirección se juzga por separado: una bajada imposible no debe tirar una
// subida que sí cabe en el enlace.
func TestDropImplausibleNetDropsOnlyTheBadDirection(t *testing.T) {
	rx, tx := 1.31e12, 300e6
	net := dropImplausibleNet(&NetDevBps{RxBps: &rx, TxBps: &tx}, 1000)
	if net.RxBps != nil {
		t.Fatalf("rx=%v, esperaba nil: 1.31 Tbps no cabe en 1 Gbps", *net.RxBps)
	}
	if net.TxBps == nil || *net.TxBps != 300e6 {
		t.Fatalf("tx=%v, esperaba 300 Mbps intactos", net.TxBps)
	}
}

// Sin velocidades conocidas no se descarta nada: una unidad que no reporta sus
// bocas se comporta igual que antes de #2410.
func TestDropImplausibleNetKeepsEverythingWithoutCap(t *testing.T) {
	rx := 1.31e12
	net := dropImplausibleNet(&NetDevBps{RxBps: &rx}, 0)
	if net.RxBps == nil || *net.RxBps != 1.31e12 {
		t.Fatalf("rx=%v, esperaba la lectura intacta sin techo", net.RxBps)
	}
}

// El caso medido en producción: cinco buckets de ~1.3 Tbps en una línea de
// 1 Gbps dejaban el pico de 30 días en 1310083.8 Mbps, la media en 428.4 (el
// real era 0.1) y el total en 212 TB. El raw que los generó ya se purgó, así
// que el filtro tiene que estar también en la lectura de los buckets.
func TestWanRangeStatsIgnoresImplausibleBuckets(t *testing.T) {
	d := openLiveTestDB(t)
	now := fixedNow()
	l := &Live{db: d, now: fixedNow, lastPolled: map[string]*routerPolled{
		"gw": {ports: []EthPort{{Speed: "1 Gbps"}}},
	}}

	ins := func(ts time.Time, n int64, rxMax, rxAvg float64) {
		t.Helper()
		if _, err := d.Exec(`INSERT INTO metrics_buckets
			(router_id, bucket_ts, n, min_ts, rx_max, rx_avg)
			VALUES (?,?,?,?,?,?)`, "gw", ts.UnixMilli(), n, ts.UnixMilli(), rxMax, rxAvg); err != nil {
			t.Fatalf("insert bucket: %v", err)
		}
	}
	for i := 1; i <= 20; i++ {
		ins(now.AddDate(0, 0, -i), 10, 40e6, 1e6)
	}
	// El bucket envenenado: una sola muestra a 1.31 Tbps.
	ins(now.AddDate(0, 0, -15).Add(time.Hour), 1, 1.3100838e12, 1.3100838e12)

	stats := l.wanRangeStats("gw")
	st, ok := stats["30d"]
	if !ok {
		t.Fatal("sin resumen de 30d")
	}
	if st.PeakMbps != 40 {
		t.Fatalf("peak=%v Mbps, esperaba 40: el bucket imposible no debe ser el pico", st.PeakMbps)
	}
	if st.AvgMbps != 1 {
		t.Fatalf("avg=%v Mbps, esperaba 1: el bucket imposible no debe entrar en la media", st.AvgMbps)
	}
	if st.Samples != 200 {
		t.Fatalf("samples=%d, esperaba 200 (las 20 buenas, sin la envenenada)", st.Samples)
	}
}

// Sin bocas conocidas el resumen no filtra, para no esconder tráfico real de
// una unidad que no reporta velocidades.
func TestWanRangeStatsKeepsBucketsWithoutKnownPorts(t *testing.T) {
	d := openLiveTestDB(t)
	now := fixedNow()
	l := &Live{db: d, now: fixedNow}
	for i := 1; i <= 10; i++ {
		if _, err := d.Exec(`INSERT INTO metrics_buckets
			(router_id, bucket_ts, n, min_ts, rx_max, rx_avg)
			VALUES (?,?,?,?,?,?)`, "gw", now.AddDate(0, 0, -i).UnixMilli(), 10,
			now.AddDate(0, 0, -i).UnixMilli(), 9e9, 9e9); err != nil {
			t.Fatalf("insert bucket: %v", err)
		}
	}
	st, ok := l.wanRangeStats("gw")["30d"]
	if !ok {
		t.Fatal("sin resumen de 30d")
	}
	if st.PeakMbps != 9000 {
		t.Fatalf("peak=%v Mbps, esperaba 9000 sin techo conocido", st.PeakMbps)
	}
}

// El pico de hoy sale de la tabla raw y tenía el mismo agujero: una muestra
// imposible era siempre "el pico de hoy".
func TestWanDayStatsIgnoresImplausibleSample(t *testing.T) {
	d := openLiveTestDB(t)
	l := &Live{db: d, now: fixedNow, lastPolled: map[string]*routerPolled{
		"gw": {ports: []EthPort{{Speed: "1 Gbps"}}},
	}}
	insertMetric(t, d, "gw", fixedNow().Add(-3*time.Hour), 120e6)
	insertMetric(t, d, "gw", fixedNow().Add(-2*time.Hour), 1.3100838e12)

	res := l.wanDayStats("gw")
	if res.peakMbps != 120 {
		t.Fatalf("peakMbps=%v, esperaba 120: la muestra imposible no es el pico", res.peakMbps)
	}
}

// capBpsOrMax: sin techo conocido la consulta no debe filtrar nada, y con
// techo deja el margen de cabeceras.
func TestCapBpsOrMax(t *testing.T) {
	if got := capBpsOrMax(0); got != math.MaxFloat64 {
		t.Fatalf("capBpsOrMax(0) = %v, esperaba infinito efectivo", got)
	}
	if got := capBpsOrMax(1000); got != 1.1e9 {
		t.Fatalf("capBpsOrMax(1000) = %v, esperaba 1.1e9 (1 Gbps + 10%%)", got)
	}
}
