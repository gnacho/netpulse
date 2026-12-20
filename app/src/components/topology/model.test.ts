/// <reference types="node" />
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { buildTopologyModel } from './model'
import type { Device, DistributionNode, Router, WanInfo, WGPeer, WireGuardStats } from '@/data/mock'

const wan: WanInfo = {
  plan: 'Fibra 600',
  downMbps: 600,
  upMbps: 600,
  latencyMs: 12,
  lossPct: 0,
  publicIp: '1.2.3.4',
  isp: 'ISP',
  peakTodayMbps: 500,
  peakTodayTime: '21:00',
  avgDownMbps: 300,
  total24h: 0,
}

const wg: WireGuardStats = { interface: 'wg0', subnet: '10.0.0.0/24', status: 'active', peers: [] }

function mkRouter(over: Partial<Router> & Pick<Router, 'id' | 'name' | 'roleBadge'>): Router {
  return {
    model: 'Model',
    modelShort: 'Model',
    role: over.roleBadge,
    ip: '192.168.1.1',
    status: 'online',
    health: 90,
    uptime: '1d',
    clients: 0,
    cpu: 10,
    ram: 20,
    temp: 40,
    sparkline: [],
    ...over,
  }
}

function mkDevice(over: Partial<Device> & Pick<Device, 'id' | 'name' | 'routerId'>): Device {
  return {
    type: 'ordenador',
    manufacturer: 'Fabricante',
    ip: '192.168.1.50',
    mac: 'aa:bb:cc:dd:ee:ff',
    band: 'cable',
    signalDbm: null,
    trafficMbps: 0,
    online: true,
    sparkline: [],
    ...over,
  }
}

function mkPeer(over: Partial<WGPeer> & Pick<WGPeer, 'id' | 'active'>): WGPeer {
  return {
    key: `clave-${over.id}`,
    name: over.id,
    type: 'movil',
    tunnelIp: '10.0.0.2',
    urgent: false,
    lastHandshake: '1 min',
    rx: '0 B',
    tx: '0 B',
    ...over,
  }
}

const noDevices: Device[] = []

// Fixture con las cuatro clases de unidad: gateway, AP, switch y módem.
const fleetRouters: Router[] = [
  mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' }),
  mkRouter({ id: 'ap1', name: 'Salón', roleBadge: 'AP' }),
  mkRouter({ id: 'sw1', name: 'Switch', roleBadge: 'SW' }),
  mkRouter({ id: 'modem1', name: 'CPE', roleBadge: 'modem' }),
]

test('una unidad badgeada modem se clasifica en el camino de salida, no en el anillo de APs', () => {
  const model = buildTopologyModel({ routers: fleetRouters, devices: noDevices, wan, wireguard: wg })

  // Clasificación de cada unidad.
  assert.equal(model.gatewayNode?.id, 'gw', 'el gateway es Principal')
  assert.deepEqual(model.apNodes.map((n) => n.id), ['ap1'], 'solo el AP queda en el anillo de APs')
  assert.deepEqual(model.switchNodes.map((n) => n.id), ['sw1'], 'el switch gestionado queda aparte')
  assert.ok(model.modemNode, 'el módem se dibuja como nodo real')
  assert.equal(model.modemNode?.id, 'modem1', 'el nodo del camino de salida es el módem')

  // El módem no está en el anillo de APs (el defecto de #2440).
  assert.ok(!model.apNodes.some((n) => n.id === 'modem1'), 'el módem NO debe caer en el anillo de APs')
  assert.ok(model.routerNodes.some((n) => n.id === 'modem1'), 'el módem sí está entre los nodos router')

  // El camino de salida es internet→módem→gateway (dos saltos WAN).
  const wanLinks = model.links.filter((l) => l.kind === 'wan')
  assert.ok(wanLinks.some((l) => l.from === 'internet' && l.to === 'modem1'), 'falta internet→módem')
  assert.ok(wanLinks.some((l) => l.from === 'modem1' && l.to === 'gw'), 'falta módem→gateway')
  assert.ok(!wanLinks.some((l) => l.from === 'internet' && l.to === 'gw'), 'no debe quedar el salto directo internet→gateway')
})

test('sin módem propio el modelo no cambia respecto a hoy', () => {
  const routers = fleetRouters.filter((r) => r.roleBadge !== 'modem')
  const model = buildTopologyModel({ routers, devices: noDevices, wan, wireguard: wg })

  assert.equal(model.modemNode, null, 'sin módem no hay nodo de salida')
  assert.deepEqual(model.apNodes.map((n) => n.id), ['ap1'], 'el AP sigue en el anillo')
  assert.deepEqual(model.switchNodes.map((n) => n.id), ['sw1'], 'el switch sigue aparte')
  assert.equal(model.gatewayNode?.id, 'gw', 'el gateway no cambia')

  // Un único salto WAN directo internet→gateway, como siempre.
  const wanLinks = model.links.filter((l) => l.kind === 'wan')
  assert.equal(wanLinks.length, 1, 'sin módem hay exactamente un enlace WAN')
  assert.equal(wanLinks[0]?.from, 'internet')
  assert.equal(wanLinks[0]?.to, 'gw')
})

// ---------------------------------------------------------------------------
// #2457: `buildTopologyModel` es la función de la que cuelga toda vista de
// topología y no tenía más red que los dos casos del módem de arriba. Los
// tests de Go cubren `BuildTopoSemantics`, que es el contrato, pero se paran
// ahí: lo que el navegador hace DESPUÉS con ese contrato (qué nodos nacen,
// dónde cae Internet, cómo se reparten las unidades, qué peers desbordan y
// con qué tipo sale cada enlace) no lo miraba nadie.
// ---------------------------------------------------------------------------

test('con varios switches gestionados todos reciben sitio propio, no solo tres', () => {
  // El comentario del contrato decía "hasta 3 (#1279)". Medido: el reparto es
  // un abanico calculado sobre el total, así que el cuarto switch sale con
  // coordenadas válidas igual que los otros. Si alguien reintroduce un tope
  // fijo, el cuarto desaparece del mapa sin que nada avise.
  const routers = [
    mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' }),
    mkRouter({ id: 'sw1', name: 'Switch 1', roleBadge: 'SW' }),
    mkRouter({ id: 'sw2', name: 'Switch 2', roleBadge: 'SW' }),
    mkRouter({ id: 'sw3', name: 'Switch 3', roleBadge: 'SW' }),
    mkRouter({ id: 'sw4', name: 'Switch 4', roleBadge: 'SW' }),
  ]
  const model = buildTopologyModel({ routers, devices: noDevices, wan, wireguard: wg })

  assert.deepEqual(model.switchNodes.map((n) => n.id), ['sw1', 'sw2', 'sw3', 'sw4'],
    'los cuatro switches están en el modelo')
  for (const node of model.switchNodes) {
    assert.ok(Number.isFinite(node.x) && Number.isFinite(node.y),
      `el switch ${node.id} tiene que caer en algún punto del lienzo`)
  }
  const xs = new Set(model.switchNodes.map((n) => `${n.x},${n.y}`))
  assert.equal(xs.size, 4, 'dos switches no pueden compartir posición')
})

test('una unidad externa cuelga de la flota por cable, no como cliente ni con anillos wifi', () => {
  // `EXT` es el badge de una unidad que no es AP ni switch (un NAS con agente,
  // un Asuswrt vía netpulse-integrations). Cae en `apNodes` porque ahí es
  // donde viven las unidades que cuelgan de la LAN del gateway, pero su
  // enlace sale con `wifi: false` y no estrena anillos: se dibuja por el
  // medio real, que es lo que importa.
  const routers = [
    mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' }),
    mkRouter({ id: 'nas', name: 'NAS', roleBadge: 'EXT' }),
  ]
  const model = buildTopologyModel({ routers, devices: noDevices, wan, wireguard: wg })

  assert.ok(model.routerNodes.some((n) => n.id === 'nas'), 'la unidad externa es flota, no cliente')
  assert.ok(!model.chips.some((c) => c.id === 'nas'), 'y no debe aparecer como chip de cliente')
  const uplink = model.links.find((l) => l.from === 'gw' && l.to === 'nas')
  assert.ok(uplink, 'la unidad externa cuelga del gateway')
  assert.equal(uplink?.kind, 'uplink')
  assert.equal(uplink?.wifi, false, 'sin radios medidas el enlace es cable, no wifi')
  assert.ok(!model.ringRadii.has('nas'), 'una unidad sin clientes wifi no estrena anillos')
})

test('el nodo de Internet está en su sitio aunque no haya ni una unidad', () => {
  // El mapa se pinta antes de que llegue el primer sondeo y en instalaciones
  // a medio configurar. Sin gateway no hay enlaces, pero el lienzo no puede
  // quedarse sin su ancla de arriba ni reventar al construirse.
  const model = buildTopologyModel({ routers: [], devices: noDevices, wan, wireguard: wg })

  assert.equal(model.gatewayNode, null, 'sin unidades no hay gateway')
  assert.deepEqual(model.apNodes, [], 'ni anillo de APs')
  assert.equal(model.internetNode.id, 'internet')
  assert.deepEqual({ x: model.internetNode.x, y: model.internetNode.y }, { x: 500, y: 26 },
    'Internet se ancla centrado y arriba del lienzo')
  assert.equal(model.links.length, 0, 'sin unidades no hay nada que enlazar')
})

test('cada enlace sale con el tipo del medio que representa', () => {
  // Cinco medios distintos en un solo modelo: salida WAN, uplink de unidad,
  // cable a un cliente, tramo de distribución y túnel WireGuard. El tipo es
  // lo que decide color y trazo, así que confundir dos es dibujar una mentira.
  const routers = [
    mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' }),
    mkRouter({ id: 'ap1', name: 'Salón', roleBadge: 'AP' }),
  ]
  const devices = [mkDevice({ id: 'pc', name: 'PC', routerId: 'gw', port: 'lan2' })]
  const distributionNodes: DistributionNode[] = [
    { id: 'dist-1', kind: 'inferred', routerId: 'gw', port: 'lan3', macCount: 5 } as DistributionNode,
  ]
  const peers = [mkPeer({ id: 'p1', active: true })]
  const model = buildTopologyModel({
    routers,
    devices,
    wan,
    wireguard: { ...wg, peers },
    distributionNodes,
  })

  const kinds = new Map(model.links.map((l) => [`${l.from}->${l.to}`, l.kind]))
  assert.equal(kinds.get('internet->gw'), 'wan', 'la salida a Internet es WAN')
  assert.equal(kinds.get('gw->ap1'), 'uplink', 'una unidad de la flota cuelga por uplink')
  assert.equal(kinds.get('gw->pc'), 'wired', 'un cliente en una boca física va por cable')
  assert.equal(kinds.get('gw->dist-1'), 'dist', 'el tramo hasta un nodo de distribución es de distribución')
  assert.equal(kinds.get('peer-p1->internet'), 'wg', 'un peer entra por el túnel, no por la LAN')
})

test('un cliente cableado se dibuja con su cable y uno wifi va al anillo de su router', () => {
  // Las dos formas de colgar un cliente son distintas a propósito: la boca
  // física se dibuja como cable y el wifi como anillo alrededor del router.
  // Si un cliente wifi se cuela como enlace, el mapa gana un cable que no
  // existe.
  const routers = [
    mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' }),
    mkRouter({ id: 'ap1', name: 'Salón', roleBadge: 'AP' }),
  ]
  const devices = [
    mkDevice({ id: 'pc', name: 'PC', routerId: 'gw', port: 'lan2' }),
    mkDevice({ id: 'movil', name: 'Móvil', routerId: 'ap1', band: '5 GHz', signalDbm: -55 }),
  ]
  const model = buildTopologyModel({ routers, devices, wan, wireguard: wg })

  const chipIds = model.chips.map((c) => c.id).sort()
  assert.deepEqual(chipIds, ['movil', 'pc'], 'los dos clientes son chips del mapa')
  assert.ok(model.links.some((l) => l.from === 'gw' && l.to === 'pc' && l.kind === 'wired'),
    'el cableado se dibuja con su cable')
  assert.ok(!model.links.some((l) => l.to === 'movil'),
    'el cliente wifi NO lleva cable: su sitio es el anillo')
  assert.ok(model.ringRadii.has('ap1'), 'el router con clientes wifi estrena anillos')
  assert.ok((model.ringRadii.get('ap1') ?? []).length > 0, 'y con radios de verdad')
})

test('un nodo de distribución se interpone entre el router y lo que cuelga de él', () => {
  // Un switch tonto no se anuncia: se infiere de varias MAC en una boca. Lo
  // que cuelga de él tiene que colgar del nodo inferido, no del router: si el
  // cliente vuelve a colgar de la boca, el mapa dice que el switch no está.
  const routers = [mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' })]
  const distributionNodes: DistributionNode[] = [
    { id: 'dist-1', kind: 'inferred', routerId: 'gw', port: 'lan3', macCount: 5, name: 'Switch tonto' } as DistributionNode,
  ]
  const devices = [mkDevice({ id: 'detras', name: 'Detrás', routerId: 'gw', port: 'lan3', attachTo: 'dist-1' })]
  const model = buildTopologyModel({ routers, devices, wan, wireguard: wg, distributionNodes })

  assert.deepEqual(model.distNodes.map((d) => d.id), ['dist-1'], 'el nodo inferido está en el modelo')
  assert.ok(model.links.some((l) => l.from === 'gw' && l.to === 'dist-1' && l.kind === 'dist'),
    'el router llega hasta el nodo de distribución')
  assert.ok(model.links.some((l) => l.from === 'dist-1' && l.to === 'detras' && l.kind === 'wired'),
    'y el cliente cuelga del nodo, no de la boca del router')
  assert.ok(!model.links.some((l) => l.from === 'gw' && l.to === 'detras'),
    'el router no puede enlazar directo con lo que hay detrás del switch')
})

test('los peers que no caben en el mapa se siguen contando', () => {
  // El mapa tiene cuatro sitios para peers. Los que sobran van a
  // `hiddenPeers` para que el "+N" los resuma, pero los contadores de la
  // leyenda se calculan sobre la lista entera: recortar el dibujo nunca
  // puede recortar la cuenta (#2347).
  const peers = [
    mkPeer({ id: 'p1', active: true }),
    mkPeer({ id: 'p2', active: true }),
    mkPeer({ id: 'p3', active: true }),
    mkPeer({ id: 'p4', active: true }),
    mkPeer({ id: 'p5', active: true }),
    mkPeer({ id: 'p6', active: false }),
  ]
  const routers = [mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' })]
  const model = buildTopologyModel({ routers, devices: noDevices, wan, wireguard: { ...wg, peers } })

  assert.equal(model.peerNodes.length, 4, 'en el mapa caben cuatro peers')
  assert.deepEqual(model.peerNodes.map((p) => p.id), ['peer-p1', 'peer-p2', 'peer-p3', 'peer-p4'])
  assert.deepEqual(model.hiddenPeers.map((p) => p.id), ['p5'], 'el quinto activo se resume en el "+N"')
  assert.equal(model.activePeerCount, 5, 'los cinco activos se cuentan aunque uno no se dibuje')
  assert.equal(model.totalPeerCount, 6, 'y el total incluye al caído')
  assert.equal(model.links.filter((l) => l.kind === 'wg').length, 4,
    'solo los peers dibujados tienen túnel dibujado')
})

test('el interruptor de peers caídos cambia lo que se resume, no lo que se cuenta', () => {
  // Con el toggle apagado, un peer sin handshake reciente ni siquiera entra
  // al reparto de sitios. Al encenderlo entra en la lista, pero los activos
  // siguen yendo primero: un peer vivo nunca pierde su sitio por uno caído.
  const peers = [
    mkPeer({ id: 'p1', active: true }),
    mkPeer({ id: 'p2', active: true }),
    mkPeer({ id: 'p3', active: true }),
    mkPeer({ id: 'p4', active: true }),
    mkPeer({ id: 'p5', active: true }),
    mkPeer({ id: 'p6', active: false }),
  ]
  const routers = [mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' })]
  const input = { routers, devices: noDevices, wan, wireguard: { ...wg, peers } }

  const oculto = buildTopologyModel({ ...input, hideDisconnectedPeers: true })
  const visible = buildTopologyModel({ ...input, hideDisconnectedPeers: false })

  assert.deepEqual(oculto.peerNodes.map((p) => p.id), visible.peerNodes.map((p) => p.id),
    'los sitios los ganan los activos en los dos modos')
  assert.deepEqual(oculto.hiddenPeers.map((p) => p.id), ['p5'],
    'con el toggle apagado el caído ni siquiera se resume')
  assert.deepEqual(visible.hiddenPeers.map((p) => p.id), ['p5', 'p6'],
    'al encenderlo el caído entra en el resumen')
  assert.equal(oculto.totalPeerCount, visible.totalPeerCount, 'el total no depende del toggle')
  assert.equal(oculto.activePeerCount, visible.activePeerCount, 'y los activos tampoco')
})

test('señalar un nodo ilumina exactamente a quien habla con él', () => {
  // `relatedTo` es lo que el canvas usa para atenuar todo lo demás al pasar
  // por encima de un nodo. Iluminar de más es tan inútil como no iluminar.
  const routers = [
    mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' }),
    mkRouter({ id: 'ap1', name: 'Salón', roleBadge: 'AP' }),
  ]
  const devices = [mkDevice({ id: 'pc', name: 'PC', routerId: 'gw', port: 'lan2' })]
  const model = buildTopologyModel({ routers, devices, wan, wireguard: wg })

  const delPc = model.relatedTo('pc')
  assert.ok(delPc.nodes.has('pc'), 'el nodo señalado se ilumina a sí mismo')
  assert.ok(delPc.nodes.has('gw'), 'y el router del que cuelga')
  assert.ok(!delPc.nodes.has('ap1'), 'un AP que no tiene nada que ver se queda atenuado')
  assert.ok(delPc.links.size > 0, 'con su cable iluminado')
})
