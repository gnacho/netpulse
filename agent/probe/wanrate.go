package probe

import "strings"

// vlanBaseDevice devuelve la boca física que hay por debajo de un device con
// etiqueta VLAN: "wan.20" → "wan", "eth1.835" → "eth1". Devuelve "" cuando no
// hay etiqueta o cuando lo que sigue al punto no es un número de VLAN, de modo
// que un nombre cualquiera con punto no se recorta por error.
func vlanBaseDevice(dev string) string {
	i := strings.LastIndexByte(dev, '.')
	if i <= 0 || i == len(dev)-1 {
		return ""
	}
	for _, r := range dev[i+1:] {
		if r < '0' || r > '9' {
			return ""
		}
	}
	return dev[:i]
}

// WanRateIface elige de qué interfaz salen los contadores que se publican como
// tráfico de la línea (#2418).
//
// Con PPPoE y flow offloading por hardware (`flow_offloading_hw=1`, el defecto
// de OpenWrt) el camino de VUELTA de un flujo descargado al hardware no
// atraviesa la pila del device lógico ni la de su VLAN, así que el contador rx
// de ambos deja de verlo: la bajada se publica como CERO mientras la subida,
// que sí se encapsula al salir, se mide bien. Medido en una línea real: una
// descarga de 79,8 MB aparece entera en la boca física (86,9 MB contando la
// cabecera PPPoE) y como 0,0 MB tanto en `wan.20` como en `pppoe-wan`.
//
// Por eso, cuando el protocolo es PPPoE y la WAN sale por una VLAN, se
// prefieren los contadores de la boca física, que ven los dos sentidos. El
// precio es que esa boca puede llevar más VLANs que la de internet (IPTV es el
// caso típico) y entonces su tasa incluye ese tráfico: es un error acotado y
// del lado de medir de más, frente al actual de no medir la mitad.
//
// Sin VLAN por medio (PPPoE directamente sobre una boca) no hay nada que
// resolver: el Port ya es el dispositivo físico. Devuelve "" si ninguna
// candidata tiene tasas, que es la señal para caer al agregado (#2048).
func WanRateIface(w WanInfo, rates map[string]IfRate) string {
	if w.Port == "" {
		return ""
	}
	if strings.EqualFold(w.Proto, "pppoe") {
		if base := vlanBaseDevice(w.Port); base != "" && hasRates(rates, base) {
			return base
		}
	}
	if hasRates(rates, w.Port) {
		return w.Port
	}
	return ""
}

func hasRates(rates map[string]IfRate, name string) bool {
	r, ok := rates[name]
	return ok && r.RxBps != nil && r.TxBps != nil
}
