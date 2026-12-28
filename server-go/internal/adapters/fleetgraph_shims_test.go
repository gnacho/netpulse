package adapters

import (
	"maps"
	"time"

	"github.com/gnacho/netpulse/agent/macaddr"
)

// Shims con las firmas previas al grafo de la flota, para que los tests
// existentes sigan llamando al pipeline de un tick sin construir el grafo. El
// código de producción construye el grafo una vez por tick y llama a las
// variantes *WithGraph.

// testGatewayID da el gateway configurado o, en los tests que no lo fijan, la
// unidad sondeada que se declara gateway. Si ninguna lo hace no elige otra: sus
// VLAN se aplicarían a los clientes de las demás (fillVlanFromGateway).
func testGatewayID(l *Live, polled map[string]*routerPolled) string {
	if l.gatewayCfg != nil {
		return l.gatewayCfg.ID
	}
	for _, id := range polledIDs(polled) {
		if polled[id].cfg.IsGateway {
			return id
		}
	}
	return ""
}

func (l *Live) buildDevices(polled map[string]*routerPolled, wanPort string) []Device {
	nowMs := time.Now().UnixMilli()
	l.mu.Lock()
	memo := maps.Clone(l.fdbMemo)
	l.mu.Unlock()
	return l.buildDevicesWithGraph(polled, l.buildFleetGraph(polled, testGatewayID(l, polled), nil, nil, nowMs), wanPort, memo, nowMs).devices
}

func (l *Live) updateFdbMemo(polled map[string]*routerPolled, nowMs int64) map[macaddr.MAC]fdbPortMemo {
	return l.updateFdbMemoWithGraph(polled, l.buildFleetGraph(polled, testGatewayID(l, polled), nil, nil, nowMs), nowMs)
}

// inferTopology corre con un grafo que solo conoce el gateway, que conserva el
// comportamiento previo al grafo que fijan los tests de topología existentes.
func inferTopology(polled map[string]*routerPolled, devices []Device) ([]Device, []DistributionNode) {
	fg := &fleetGraph{gatewayID: gatewayID(pickGatewayCfg(polled))}
	return inferTopologyWithGraph(polled, devices, fg)
}
