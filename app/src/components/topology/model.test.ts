/// <reference types="node" />
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { VB_H, VB_W, buildTopologyModel, fitView } from './model'
import type { Device, DistributionNode, Router, WanInfo, WGPeer, WireGuardStats } from '@/data/mock'
import canon from '@/data/demo-canon.json'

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

// ---------------------------------------------------------------------------
// #2439: una unidad al otro extremo de un túnel WireGuard se dibujaba con el
// mismo uplink que un AP del pasillo, etiquetado "Cable 1G". Para un sitio a
// cientos de kilómetros eso no es aproximado: es falso. El servidor resuelve
// qué unidad está al otro extremo (`WGPeer.siteRouterId`) y aquí se consume.
// ---------------------------------------------------------------------------

test('el uplink de una unidad unida por túnel deja de decir que es un cable', () => {
  const routers = [
    mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' }),
    mkRouter({ id: 'apartamento', name: 'Apartamento', roleBadge: 'AP' }),
  ]
  const wireguard: WireGuardStats = {
    ...wg,
    peers: [mkPeer({ id: 'p1', active: true, name: 'apartamento', type: 'sitio', siteRouterId: 'apartamento' })],
  }
  const model = buildTopologyModel({ routers, devices: noDevices, wan, wireguard })

  const uplink = model.links.find((l) => l.id === 'uplink-apartamento')
  assert.ok(uplink, 'la unidad remota sigue teniendo su enlace')
  assert.equal(uplink?.tunnel, true, 'el enlace se marca como túnel')
  assert.match(uplink!.label, /Túnel WireGuard/, `la etiqueta dice que es un túnel, no un cable: ${uplink!.label}`)
  assert.doesNotMatch(uplink!.label, /Cable/, 'y no puede seguir diciendo Cable')
})

test('una unidad que NO está al otro lado de ningún túnel conserva su etiqueta de cable', () => {
  // El control: sin esto, marcar todo como túnel pasaría el test de arriba.
  const routers = [
    mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' }),
    mkRouter({ id: 'ap1', name: 'Salón', roleBadge: 'AP' }),
  ]
  const model = buildTopologyModel({ routers, devices: noDevices, wan, wireguard: wg })

  const uplink = model.links.find((l) => l.id === 'uplink-ap1')
  assert.ok(uplink, 'el AP tiene su enlace')
  assert.ok(!uplink?.tunnel, 'un AP del pasillo no es un túnel')
  assert.match(uplink!.label, /Cable/, `sigue siendo un cable: ${uplink!.label}`)
})

test('el peer caído sigue siendo un túnel, y lo dice', () => {
  // Es justo cuando el enlace está roto cuando llamarlo "Cable 1G" más
  // confunde: manda a mirar un cable que no existe.
  const routers = [
    mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' }),
    mkRouter({ id: 'apartamento', name: 'Apartamento', roleBadge: 'AP' }),
  ]
  const wireguard: WireGuardStats = {
    ...wg,
    peers: [mkPeer({ id: 'p1', active: false, name: 'apartamento', type: 'sitio', siteRouterId: 'apartamento' })],
  }
  const model = buildTopologyModel({ routers, devices: noDevices, wan, wireguard })

  const uplink = model.links.find((l) => l.id === 'uplink-apartamento')
  assert.equal(uplink?.tunnel, true, 'un túnel caído sigue siendo un túnel')
  assert.match(uplink!.label, /caído/, `la etiqueta dice que está caído: ${uplink!.label}`)
})

test('el túnel apaga el ámbar de wifi: ese backhaul es del otro sitio, no el camino hasta aquí', () => {
  const routers = [
    mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' }),
    mkRouter({ id: 'apartamento', name: 'Apartamento', roleBadge: 'AP', backhaul: 'wifi' }),
  ]
  const wireguard: WireGuardStats = {
    ...wg,
    peers: [mkPeer({ id: 'p1', active: true, name: 'apartamento', type: 'sitio', siteRouterId: 'apartamento' })],
  }
  const model = buildTopologyModel({ routers, devices: noDevices, wan, wireguard })

  const uplink = model.links.find((l) => l.id === 'uplink-apartamento')
  assert.equal(uplink?.tunnel, true)
  assert.ok(!uplink?.wifi, 'el wifi de la unidad remota no es la forma en que llega hasta aquí')
  assert.doesNotMatch(uplink!.label, /WiFi uplink/, 'ni la etiqueta puede decirlo')
})

test('un siteRouterId que no corresponde a ninguna unidad del mapa no rompe nada', () => {
  // El servidor puede nombrar una unidad que el mapa no dibuja (pausada,
  // filtrada): no hay enlace que marcar y no puede caerse por ello.
  const routers = [mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' })]
  const wireguard: WireGuardStats = {
    ...wg,
    peers: [mkPeer({ id: 'p1', active: true, type: 'sitio', siteRouterId: 'fantasma' })],
  }
  const model = buildTopologyModel({ routers, devices: noDevices, wan, wireguard })

  assert.ok(!model.links.some((l) => l.tunnel), 'ningún enlace se marca como túnel')
  assert.ok(model.links.some((l) => l.kind === 'wan'), 'el resto del mapa sigue en pie')
})

test('con la semántica del servidor (la ruta de producción) el túnel también se dice', () => {
  // `buildTopologyModel` tiene DOS rutas de uplink: el cálculo local y la
  // semántica server-side, que es la que manda con vm>=1 y `topology`
  // presente, o sea la que ve el usuario. Arreglar solo una habría dejado el
  // "Cable 1G" falso exactamente donde se ve.
  // Medido: la rama semántica del uplink solo construye enlace cuando el
  // padre que dice el servidor NO coincide con el que deduce el cálculo local
  // (si coinciden, se reutiliza el derivado por `kind|from|to`). Por eso aquí
  // el padre es el switch: con el gateway como padre este test pasaría sin
  // tocar la rama semántica, que es exactamente lo que me pasó al escribirlo.
  const routers = [
    mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' }),
    mkRouter({ id: 'sw1', name: 'Switch', roleBadge: 'SW' }),
    mkRouter({ id: 'apartamento', name: 'Apartamento', roleBadge: 'AP' }),
  ]
  const wireguard: WireGuardStats = {
    ...wg,
    peers: [mkPeer({ id: 'p1', active: true, name: 'apartamento', type: 'sitio', siteRouterId: 'apartamento' })],
  }
  const model = buildTopologyModel({
    routers, devices: noDevices, wan, wireguard, vm: 1,
    topology: {
      rings: {},
      links: [
        { from: 'internet', to: 'gw', kind: 'wan' },
        { from: 'gw', to: 'sw1', kind: 'uplink' },
        // El servidor manda la velocidad medida: con túnel no aplica, y
        // anunciar "Cable 1 Gbps" por un enlace que va por WireGuard es
        // justo el defecto de #2439.
        { from: 'sw1', to: 'apartamento', kind: 'uplink', speedMbps: 1000, port: 'lan2' },
      ],
    },
  })

  const uplink = model.links.find((l) => l.id === 'uplink-apartamento')
  assert.ok(uplink, 'el enlace semántico existe')
  assert.equal(uplink?.tunnel, true, 'la ruta semántica también marca el túnel')
  assert.match(uplink!.label, /Túnel WireGuard/, `etiqueta: ${uplink!.label}`)
  assert.doesNotMatch(uplink!.label, /Cable|Gbps|lan2/, 'ni velocidad ni puerto: por un túnel no hay boca que medir')
})

test('la tabla de enlaces no anuncia velocidad de cable por un túnel', () => {
  const routers = [
    mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' }),
    mkRouter({ id: 'apartamento', name: 'Apartamento', roleBadge: 'AP' }),
  ]
  const conTunel = (active: boolean): WireGuardStats => ({
    ...wg,
    peers: [mkPeer({ id: 'p1', active, name: 'apartamento', type: 'sitio', siteRouterId: 'apartamento' })],
  })

  // La velocidad de la tabla sale de la semántica del servidor
  // (`uplinkSemByNodeId`), así que sin `topology` siempre es "—" y la
  // aserción no diría nada: medido con una mutación que no puso nada en rojo.
  // Con speedMbps de verdad es cuando la fila podía anunciar "1 Gbps" por un
  // enlace que va por WireGuard.
  const semantica = {
    rings: {},
    links: [
      { from: 'internet', to: 'gw', kind: 'wan' as const },
      { from: 'gw', to: 'apartamento', kind: 'uplink' as const, speedMbps: 1000, port: 'lan2' },
    ],
  }
  const vivo = buildTopologyModel({ routers, devices: noDevices, wan, wireguard: conTunel(true), vm: 1, topology: semantica })
  const fila = vivo.backhauls.find((b) => b.id === 'uplink-apartamento')
  assert.ok(fila, 'la unidad remota sigue en la tabla')
  assert.equal(fila?.type, 'topology.links.siteTunnel', 'la fila dice túnel, no cable')
  assert.equal(fila?.speed, '—', 'por un túnel no hay boca negociada que enseñar')
  assert.equal(fila?.tone, 'tunnel', 'el tono es el de un túnel')

  // Y el control de esa misma velocidad: sin túnel, el 1 Gbps medido sí sale.
  const medido = buildTopologyModel({ routers, devices: noDevices, wan, wireguard: wg, vm: 1, topology: semantica })
  assert.equal(
    medido.backhauls.find((b) => b.id === 'uplink-apartamento')?.speed,
    '1 Gbps',
    'sin túnel la velocidad medida en la boca del padre se sigue enseñando',
  )

  const roto = buildTopologyModel({ routers, devices: noDevices, wan, wireguard: conTunel(false) })
  const filaRota = roto.backhauls.find((b) => b.id === 'uplink-apartamento')
  assert.equal(filaRota?.tone, 'danger', 'un túnel caído se ve como caído, no como un cable sano')
  assert.equal(filaRota?.statusLabel, 'common.status.offline')

  // Control: sin túnel, la fila es exactamente la de siempre.
  const normal = buildTopologyModel({
    routers: [mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' }), mkRouter({ id: 'ap1', name: 'Salón', roleBadge: 'AP' })],
    devices: noDevices, wan, wireguard: wg,
  })
  const filaCable = normal.backhauls.find((b) => b.id === 'uplink-ap1')
  assert.equal(filaCable?.type, 'common.cable', 'un AP de casa sigue siendo cable')
  assert.equal(filaCable?.tone, 'ok')
})

test('el túnel de sitio se dibuja UNA vez: como arista, no además como hoja', () => {
  // Era el defecto de fondo de #2439: el mismo túnel salía dos veces en el
  // mapa (un chip colgando de Internet y el enlace con la unidad) y dos veces
  // en la tabla de enlaces. Quien lo mira no puede saber que es el mismo.
  const routers = [
    mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' }),
    mkRouter({ id: 'apartamento', name: 'Apartamento', roleBadge: 'AP' }),
  ]
  const wireguard: WireGuardStats = {
    ...wg,
    peers: [
      mkPeer({ id: 'p1', active: true, name: 'Apartamento', type: 'sitio', siteRouterId: 'apartamento' }),
      mkPeer({ id: 'p2', active: true, name: 'Móvil de Ana', type: 'movil' }),
    ],
  }
  const model = buildTopologyModel({ routers, devices: noDevices, wan, wireguard })

  assert.ok(!model.peerNodes.some((n) => n.peer.id === 'p1'), 'el túnel de sitio ya no cuelga de Internet como una hoja')
  assert.ok(!model.hiddenPeers.some((p) => p.id === 'p1'), 'ni se cuela en el chip "+N" de peers que no caben')
  assert.ok(!model.links.some((l) => l.kind === 'wg' && l.from === 'peer-p1'), 'ni dibuja su propio túnel hacia Internet')
  assert.equal(model.links.find((l) => l.id === 'uplink-apartamento')?.tunnel, true, 'el túnel sigue dibujado donde toca: entre las dos unidades')

  // Un portátil que marca sí es una hoja: es lo que representa.
  assert.ok(model.peerNodes.some((n) => n.peer.id === 'p2'), 'un cliente que marca sigue siendo una hoja')

  // Y la tabla enseña el enlace una sola vez.
  const filas = model.backhauls.filter((b) => /apartamento/i.test(`${b.a} ${b.b}`))
  assert.deepEqual(filas.map((f) => f.id), ['uplink-apartamento'], `filas: ${JSON.stringify(filas.map((f) => [f.id, f.a, f.b]))}`)

  // El modelo publica el peer para que la tarjeta de la unidad cuente el
  // estado del túnel (handshake, tráfico): sin esto, sacar la hoja del mapa
  // escondería datos que solo estaban en ella.
  assert.equal(model.tunnelPeerByRouter.get('apartamento')?.id, 'p1')
})

test('los contadores siguen contando el túnel de sitio como el peer que es', () => {
  // El resumen dice "N de M peers VPN": habla de la configuración de
  // WireGuard, no de cuántas hojas se pintan. Un túnel de sitio está
  // configurado como peer aunque se dibuje como arista.
  const routers = [
    mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' }),
    mkRouter({ id: 'apartamento', name: 'Apartamento', roleBadge: 'AP' }),
  ]
  const model = buildTopologyModel({
    routers, devices: noDevices, wan,
    wireguard: {
      ...wg,
      peers: [
        mkPeer({ id: 'p1', active: true, name: 'Apartamento', type: 'sitio', siteRouterId: 'apartamento' }),
        mkPeer({ id: 'p2', active: false, name: 'Móvil de Ana', type: 'movil' }),
      ],
    },
  })
  assert.equal(model.totalPeerCount, 2, 'el túnel sigue siendo un peer configurado')
  assert.equal(model.activePeerCount, 1, 'y sigue contando como levantado')
})

test('un túnel cuyo otro extremo no tiene enlace en el mapa sigue siendo una hoja', () => {
  // Es el caso común (#2439: "only one end is in the fleet") y el del peer que
  // nombra una unidad que el mapa no dibuja. Sin arista donde apoyarlo,
  // quitarlo de las hojas lo borraría del mapa entero.
  const soloGateway = buildTopologyModel({
    routers: [mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' })],
    devices: noDevices, wan,
    wireguard: { ...wg, peers: [mkPeer({ id: 'p1', active: true, type: 'sitio', siteRouterId: 'fantasma' })] },
  })
  assert.ok(soloGateway.peerNodes.some((n) => n.peer.id === 'p1'), 'un extremo que el mapa no dibuja sigue viéndose como hoja')

  // La puerta de enlace no tiene uplink: un peer que apunte a ella tampoco
  // tiene arista, así que se queda como hoja en vez de desaparecer.
  const haciaElGateway = buildTopologyModel({
    routers: [mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal' }), mkRouter({ id: 'ap1', name: 'Salón', roleBadge: 'AP' })],
    devices: noDevices, wan,
    wireguard: { ...wg, peers: [mkPeer({ id: 'p1', active: true, type: 'sitio', siteRouterId: 'gw' })] },
  })
  assert.ok(haciaElGateway.peerNodes.some((n) => n.peer.id === 'p1'), 'un túnel contra la puerta de enlace no desaparece del mapa')
  assert.ok(!haciaElGateway.links.some((l) => l.tunnel), 'y no se marca un uplink ajeno como si fuera ese túnel')
})

// ---------------------------------------------------------------------------
// #2469: la vista encaja el contenido, no el lienzo declarado
// ---------------------------------------------------------------------------

test('fitView: sin medida devuelve el lienzo declarado', () => {
  assert.deepEqual(fitView(null), { x: 0, y: 0, w: VB_W, h: VB_H })
  assert.deepEqual(fitView({ x: 0, y: 0, w: 0, h: 0 }), { x: 0, y: 0, w: VB_W, h: VB_H })
})

test('fitView: un mapa que cabe conserva EXACTAMENTE el encuadre de siempre', () => {
  // Si el contenido entra en el lienzo con su margen, nadie ve un cambio de
  // zoom: el lienzo es el suelo, no una sugerencia.
  const dentro = fitView({ x: 120, y: 90, w: 760, h: 650 })
  assert.deepEqual(dentro, { x: 0, y: 0, w: VB_W, h: VB_H })
})

test('fitView: toda caja medida cabe entera en la vista', () => {
  const casos = {
    // Medido con svg.getBBox() sobre el mapa vivo de la demo: dos chips de
    // cliente llegan a x 1051 y el nodo de Internet asoma por y -31.
    demo: { x: 55, y: -31, w: 996, h: 781 },
    // Una flota con mas nodos de los que caben: el abanico de hubs y los
    // anillos colocan por formula desde el centro, asi que el desborde crece.
    alta: { x: 200, y: -500, w: 500, h: 1800 },
    ancha: { x: -400, y: 10, w: 1900, h: 400 },
    desplazada: { x: -300, y: -200, w: 1200, h: 900 },
  }
  for (const [nombre, c] of Object.entries(casos)) {
    const v = fitView(c)
    assert.ok(v.x <= c.x, `${nombre}: recorta por la izquierda (${v.x} > ${c.x})`)
    assert.ok(v.y <= c.y, `${nombre}: recorta por arriba (${v.y} > ${c.y})`)
    assert.ok(v.x + v.w >= c.x + c.w, `${nombre}: recorta por la derecha (${v.x + v.w} < ${c.x + c.w})`)
    assert.ok(v.y + v.h >= c.y + c.h, `${nombre}: recorta por abajo (${v.y + v.h} < ${c.y + c.h})`)
    // Y sigue conteniendo el lienzo declarado: no se pierde nada de lo de antes.
    assert.ok(v.x <= 0 && v.y <= 0 && v.x + v.w >= VB_W && v.y + v.h >= VB_H, `${nombre}: la vista ya no contiene el lienzo`)
  }
})

test('fitView: sin suelo encuadra solo lo dibujado (el fichero exportado)', () => {
  // Una red pequena exportada no viaja rodeada de la franja vacia del lienzo.
  const pequena = { x: 400, y: 300, w: 200, h: 150 }
  const foto = fitView(pequena, { suelo: false })
  assert.ok(foto.w < VB_W, `el fichero sigue arrastrando el lienzo (${foto.w})`)
  assert.ok(foto.x <= pequena.x && foto.y <= pequena.y, 'recorta la red pequena')
  assert.ok(foto.x + foto.w >= pequena.x + pequena.w && foto.y + foto.h >= pequena.y + pequena.h, 'recorta la red pequena')
  assert.equal(foto.h, foto.w * (VB_H / VB_W), 'el fichero pierde la proporción del mapa')
  // Y en pantalla ese mismo mapa no se acerca: el suelo es el de siempre.
  assert.deepEqual(fitView(pequena), { x: 0, y: 0, w: VB_W, h: VB_H })
})

test('fitView: mantiene la proporción del lienzo', () => {
  for (const caso of [
    { x: 55, y: -31, w: 996, h: 781 },
    { x: -400, y: 10, w: 900, h: 400 },
    { x: 200, y: -500, w: 500, h: 1800 },
  ]) {
    const v = fitView(caso)
    // Exacta, no aproximada: clampView deriva el alto del ancho con esta misma
    // cuenta, así que la vista encajada tiene que ser punto fijo del clamp y no
    // moverse sola en cuanto se aplica.
    assert.equal(v.h, v.w * (VB_H / VB_W), `proporción en ${JSON.stringify(caso)}`)
  }
})

test('fitView: el latido de los anillos no cambia el encuadre', () => {
  // Los anillos del nodo de Internet y los de los chips animan en bucle, asi
  // que la caja medida respira: muestreada cada 250 ms sobre la misma
  // topologia da desde {y -18, w 985} hasta {y -31, w 996}. Dos medidas de lo
  // mismo no pueden dar dos encuadres distintos, o el zoom de la portada (y el
  // del usuario) cambia segun el instante en que se mire.
  const pronto = fitView({ x: 55, y: -18, w: 984.9, h: 767.8 })
  const tarde = fitView({ x: 55, y: -31.4, w: 995.9, h: 781.4 })
  assert.deepEqual(pronto, tarde, 'el encuadre depende de la fase de la animacion')
})


// ---------------------------------------------------------------------------
// #2472: el canon de la demo tiene que poder enseñar el túnel de sitio.
// No es un test del modelo sino del DATO: toda la cadena #2461 → #2468 → #2439
// era indemostrable en la demo porque no había ninguna unidad al otro extremo
// de un túnel, y el mapa de la portada se captura de la demo. Si una
// regeneración futura del canon vuelve a dejarla sin sitio remoto, esto cae.
test('#2472: la demo trae un túnel de sitio y se dibuja como arista', () => {
  const c = canon as unknown as {
    routers: Router[]
    devices: Device[]
    wan: WanInfo
    wireguard: WireGuardStats
    distributionNodes?: DistributionNode[]
  }
  const sitios = c.wireguard.peers.filter((p) => p.type === 'sitio')
  assert.equal(sitios.length, 1, 'la demo tiene exactamente un túnel de sitio')
  const sitio = sitios[0]!
  assert.ok(sitio.active, 'el túnel está en pie: con el túnel caído no hay nada del otro lado que enseñar')
  const remoto = sitio.siteRouterId
  assert.ok(remoto, 'el peer está emparejado con una unidad de la flota (lo resuelve matchSitePeers)')

  const m = buildTopologyModel({
    routers: c.routers,
    devices: c.devices,
    wan: c.wan,
    wireguard: c.wireguard,
    distributionNodes: c.distributionNodes ?? [],
  })
  assert.ok(
    m.links.some((l) => l.id === `uplink-${remoto}` && l.tunnel),
    'la unidad remota llega por el túnel, no por un cable',
  )
  assert.ok(
    !m.peerNodes.some((p) => p.peer.type === 'sitio'),
    'y no cuelga además de Internet como una hoja: eso era la duplicación de #2439',
  )
  assert.equal(m.tunnelPeerByRouter.get(remoto)?.id, sitio.id, 'su tarjeta lleva el estado del túnel')
  assert.ok(
    c.devices.some((d) => d.routerId === remoto),
    'el sitio remoto tiene clientes: un sitio sin nadie dentro no es un sitio',
  )
})

// #2472: las etiquetas de los uplinks no pueden pisarse. Salen todas del
// mismo vértice en abanico, así que en el punto medio del enlace caen en una
// banda estrecha: con las cuatro unidades de siempre el solape medido era de
// 7 px y pasaba por bueno, y al entrar la quinta del segundo sitio subió a 66
// y el texto quedó ilegible en el mapa de la portada, que se captura de la
// demo. El ancho se estima a 6 px por carácter (fuente mono a 10 px), que es
// generoso: si pasa con esa caja, pasa con la real.
test('#2472: las etiquetas de los uplinks no se solapan entre sí', () => {
  const c = canon as unknown as {
    routers: Router[]
    devices: Device[]
    wan: WanInfo
    wireguard: WireGuardStats
    distributionNodes?: DistributionNode[]
  }
  const m = buildTopologyModel({
    routers: c.routers,
    devices: c.devices,
    wan: c.wan,
    wireguard: c.wireguard,
    distributionNodes: c.distributionNodes ?? [],
  })
  // Solo las etiquetas con texto literal: las que se traducen (labelKey) no
  // tienen aquí su texto final y medir la clave daría un falso positivo.
  const cajas = m.links
    .filter((l) => l.kind === 'uplink' && l.label)
    .map((l) => {
      const w = l.label.length * 6
      return { id: l.id, x0: l.lanchor === 'end' ? l.lx - w : l.lx, x1: l.lanchor === 'end' ? l.lx : l.lx + w, y: l.ly }
    })
  assert.ok(cajas.length >= 4, `pocas etiquetas para que el test diga algo: ${cajas.length}`)
  for (let i = 0; i < cajas.length; i++) {
    for (let j = i + 1; j < cajas.length; j++) {
      const a = cajas[i]!
      const b = cajas[j]!
      const choca = Math.abs(a.y - b.y) < 12 && a.x0 < b.x1 && b.x0 < a.x1
      assert.ok(!choca, `${a.id} y ${b.id} se pisan: ${JSON.stringify(a)} vs ${JSON.stringify(b)}`)
    }
  }
})
