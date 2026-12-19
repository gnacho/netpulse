package adapters

import (
	"math"

	"github.com/gnacho/netpulse/agent/probe"
)

// pickRouterNet decide qué tasa se publica como tráfico del router (#2048).
//
// El agregado de /proc/net/dev suma TODAS las bocas físicas. En un router que
// enruta eso cuenta los mismos bytes dos veces, una por cada tramo de la ruta:
// la bajada entra por la WAN y sale por la LAN, así que rx y tx acaban
// parecidos y la tarjeta WAN muestra una subida que no existe (el reporte de
// #2048: 70/69 Mbps con una línea de 120/10).
//
// Cuando la unidad sabe cuál es su interfaz WAN se usan sus contadores, que es
// la única medida de la línea. El agregado queda como respaldo para las
// unidades sin WAN identificable (APs, donde todas las bocas son la misma
// dirección de tráfico y el agregado sí es honesto) y para cuando la interfaz
// WAN no aparece en /proc/net/dev.
// El nombre llega ya resuelto por probe.WanRateIface, compartida con el agente
// nativo: con PPPoE no es el device lógico ni su VLAN sino la boca física, la
// única que cuenta la bajada cuando hay flow offloading por hardware (#2418).
func pickRouterNet(agg *NetDevBps, wan string, ifRates map[string]probe.IfRate) *NetDevBps {
	if wan != "" {
		if r, ok := ifRates[wan]; ok && r.RxBps != nil && r.TxBps != nil {
			return &NetDevBps{RxBps: r.RxBps, TxBps: r.TxBps}
		}
	}
	if agg == nil {
		return &NetDevBps{}
	}
	return agg
}

// routerNetCapMbps: techo de plausibilidad para la tasa publicada como tráfico
// del router (#2410). Es la suma de las velocidades negociadas de sus bocas, o
// sea lo máximo que el equipo puede mover por sus cables, se haya medido la
// WAN o el agregado. Una tasa por encima de eso no es tráfico: es un salto de
// contador o un intervalo comprimido. Sin velocidades conocidas devuelve 0 y
// no se descarta nada.
func routerNetCapMbps(ports []EthPort) int {
	total := 0
	for _, p := range ports {
		if mb := parseSpeedMbps(p.Speed); mb > 0 {
			total += mb
		}
	}
	return total
}

const (
	// Claves del kv con la velocidad de la línea en Mbps, las mismas que
	// escribe la página de ajustes y lee la alerta de WAN lenta (#151).
	wanSpeedDownKey = "settings.wan.speed_down"
	wanSpeedUpKey   = "settings.wan.speed_up"

	// contractedSpeedMargin: margen sobre la velocidad contratada antes de
	// considerar imposible una lectura (#2412). Es más ancho que el de un
	// enlace negociado porque el operador puede servir por encima de lo
	// contratado, y porque el contador del interfaz cuenta cabeceras que una
	// prueba de velocidad no ve. Un cuarto por encima deja sitio a eso sin
	// dar por buena una lectura del doble de la línea.
	contractedSpeedMargin = 1.25
)

// minCapBps se queda con el techo más restrictivo de los dos, ignorando los
// que no se conocen (0). Con ninguno conocido devuelve infinito.
func minCapBps(a, b float64) float64 {
	switch {
	case a <= 0 && b <= 0:
		return math.MaxFloat64
	case a <= 0:
		return b
	case b <= 0:
		return a
	}
	return math.Min(a, b)
}

// capBpsOrMax traduce el techo de bocas a bps para las consultas de resumen.
// Sin velocidades conocidas devuelve un techo efectivamente infinito, de modo
// que la consulta es siempre la misma y no hay dos ramas que mantener.
func capBpsOrMax(capMbps int) float64 {
	if capMbps <= 0 {
		return math.MaxFloat64
	}
	return float64(capMbps) * 1e6 * probe.LinkSpeedMargin
}

// dropImplausibleNet pone a nil la dirección que supere el techo, igual que
// hace portseries con las bocas desde #2287: una lectura imposible se descarta
// en vez de guardarse, porque el rollup la promueve a un bucket que vive un
// año y envenena las cifras de 30 días mucho después de que la muestra cruda
// se haya purgado (#2410). La otra dirección se conserva si es plausible.
func dropImplausibleNet(net *NetDevBps, capMbps int) *NetDevBps {
	if net == nil || capMbps <= 0 {
		return net
	}
	if net.RxBps != nil && !probe.PlausibleLinkBps(*net.RxBps, capMbps) {
		net.RxBps = nil
	}
	if net.TxBps != nil && !probe.PlausibleLinkBps(*net.TxBps, capMbps) {
		net.TxBps = nil
	}
	return net
}
