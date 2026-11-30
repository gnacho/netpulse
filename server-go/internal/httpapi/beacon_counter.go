package httpapi

// Los contadores tx/rx del beacon son acumulados de 32 bits (ver
// docs/RTL-SWITCH-BEACON.md) y `portseries.deriveFps` lee cualquier bajada
// como un reset, así que una envoltura de 2^32 perdía ese intervalo. El
// desenrollo se hace aquí, donde la anchura es parte del contrato: la tabla
// de series también la alimentan los puertos del agente, con contadores de
// 64 bits, y un heurístico genérico convertiría un reinicio del router en un
// pico de 2^32 tramas (#2221).

const (
	beaconCounterWrap = uint64(1) << 32
	// Solo es envoltura si el valor anterior estaba en el último cuarto del
	// rango y el nuevo en el primero. Un reinicio del proceso del beacon
	// deja el contador a cero con el uptime del equipo intacto, y sin esta
	// condición se tomaría por una vuelta completa.
	beaconWrapHigh = uint32(3) << 30
	beaconWrapLow  = uint32(1) << 30
)

// beaconCounter es el último datagrama crudo visto para un contador concreto
// (un puerto y un sentido).
type beaconCounter struct {
	raw  uint32
	up   uint32 // uptime del datagrama: distingue envoltura de reinicio
	high uint64 // múltiplos de 2^32 ya desenrollados
}

// unwrapBeaconCounter devuelve el valor monótono de 64 bits y el estado que
// hay que guardar para el siguiente datagrama.
func unwrapBeaconCounter(prev beaconCounter, hasPrev bool, raw, up uint32) (uint64, beaconCounter) {
	if !hasPrev {
		return uint64(raw), beaconCounter{raw: raw, up: up}
	}
	if raw >= prev.raw {
		return prev.high + uint64(raw), beaconCounter{raw: raw, up: up, high: prev.high}
	}
	// El contador bajó: reinicio del equipo, envoltura o reset del proceso.
	if prev.up != 0 && up != 0 && up < prev.up {
		return uint64(raw), beaconCounter{raw: raw, up: up}
	}
	if prev.raw >= beaconWrapHigh && raw < beaconWrapLow {
		high := prev.high + beaconCounterWrap
		return high + uint64(raw), beaconCounter{raw: raw, up: up, high: high}
	}
	return uint64(raw), beaconCounter{raw: raw, up: up}
}
