/// <reference types="node" />
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { BADGE_BASE, LABEL_BASE, MAX_W, MIN_BADGE_PX, MIN_LABEL_PX, SEP_ROTULO, SUB_BASE, VB_H, VB_W, buildTopologyModel, clampView, distintivosVisibles, dyRotulo, factorTexto, fitView } from './model'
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

// ---------------------------------------------------------------------------
// #2438: una flota repartida entre dos sitios
// ---------------------------------------------------------------------------
// La etiqueta de sitio existía desde #2269 y el mapa ya la usaba para el color
// y para saber qué enlace cruza de un sitio a otro, pero el DIBUJO la ignoraba:
// las unidades de la casa de la familia salían en el arco de APs del gateway de
// aquí, a 280 px de un router que está a kilómetros, y sus clientes se mezclaban
// con los del AP vecino.

const dosSitios: Router[] = [
  mkRouter({ id: 'gw', name: 'Gateway', roleBadge: 'Principal', site: 'Casa' }),
  mkRouter({ id: 'ap1', name: 'Salón', roleBadge: 'AP', site: 'Casa' }),
  mkRouter({ id: 'sinsitio', name: 'Trastero', roleBadge: 'AP' }),
  mkRouter({ id: 'fam-gw', name: 'Familia GW', roleBadge: 'Principal', site: 'Casa familia', lanSubnet: '192.168.9.0/24' }),
  mkRouter({ id: 'fam-ap', name: 'Familia AP', roleBadge: 'AP', site: 'Casa familia' }),
  mkRouter({ id: 'ofi-a', name: 'Oficina A', roleBadge: 'AP', site: 'Oficina', lanSubnet: '192.168.8.0/24' }),
  mkRouter({ id: 'ofi-b', name: 'Oficina B', roleBadge: 'AP', site: 'Oficina' }),
]

// Con clientes: un recinto medido sobre unidades peladas no prueba nada, y lo
// que hay que encerrar es el sitio ENTERO, cacharros incluidos.
const dosSitiosDevices: Device[] = [
  ...Array.from({ length: 6 }, (_, i) => mkDevice({ id: `d-fam-${i}`, name: `Familia ${i}`, routerId: 'fam-gw', band: '5 GHz' })),
  ...Array.from({ length: 5 }, (_, i) => mkDevice({ id: `d-famap-${i}`, name: `FamiliaAP ${i}`, routerId: 'fam-ap', band: '2.4 GHz' })),
  ...Array.from({ length: 7 }, (_, i) => mkDevice({ id: `d-ofia-${i}`, name: `OfiA ${i}`, routerId: 'ofi-a', band: '5 GHz' })),
  ...Array.from({ length: 4 }, (_, i) => mkDevice({ id: `d-ofib-${i}`, name: `OfiB ${i}`, routerId: 'ofi-b', band: '5 GHz' })),
  ...Array.from({ length: 5 }, (_, i) => mkDevice({ id: `d-casa-${i}`, name: `Casa ${i}`, routerId: 'ap1', band: '5 GHz' })),
]

test('#2438: las unidades de otro sitio salen del arco de APs y forman su propio grupo', () => {
  const m = buildTopologyModel({ routers: dosSitios, devices: noDevices, wan, wireguard: wg })

  assert.deepEqual(
    m.apNodes.map((n) => n.id).sort(),
    ['ap1', 'sinsitio'],
    'en el arco de aquí solo queda lo de aquí; una unidad SIN etiqueta es de aquí, que es como está toda instalación existente',
  )
  assert.deepEqual(m.siteGroups.map((g) => g.site), ['Casa familia', 'Oficina'], 'un grupo por sitio, ordenados por nombre')
  assert.deepEqual(m.siteGroups.map((g) => g.root.id), ['fam-gw', 'ofi-a'], 'la raíz es quien se declara principal o, si nadie, quien enruta una LAN')
  assert.deepEqual(m.siteGroups.map((g) => g.units.map((u) => u.id)), [['fam-ap'], ['ofi-b']], 'el resto del sitio cuelga de su raíz')
  assert.ok(
    m.routerNodes.some((n) => n.id === 'fam-ap'),
    'las unidades remotas siguen en routerNodes: son nodos del mapa, no un listado aparte',
  )
})

test('#2438: una unidad remota cuelga de la raíz de SU sitio, no del gateway de aquí', () => {
  const m = buildTopologyModel({ routers: dosSitios, devices: noDevices, wan, wireguard: wg })
  const padre = (id: string) => m.links.find((l) => l.id === `uplink-${id}`)?.from

  assert.equal(padre('fam-ap'), 'fam-gw', 'el AP de la casa de la familia llega por el router de allí')
  assert.equal(padre('ofi-b'), 'ofi-a', 'y el de la oficina por el suyo')
  assert.equal(padre('fam-gw'), 'gw', 'la raíz del sitio sí cuelga del gateway: ese enlace es el que cruza')
  assert.equal(padre('ap1'), 'gw', 'y lo de aquí no cambia')
  for (const id of ['fam-gw', 'ofi-a']) {
    assert.ok(m.links.find((l) => l.id === `uplink-${id}`)?.interSite, `${id}: el enlace al otro sitio se marca como tal`)
  }
})

test('#2438: ninguna raíz remota cae en la vertical del gateway', () => {
  // Medido en el render: con un solo sitio la fila quedaba centrada bajo el
  // gateway, justo donde el arco local pone su AP central, y el túnel bajaba
  // pasando por encima de él. Se lee como "para llegar al otro sitio se pasa
  // por este AP", que es exactamente lo contrario de lo que ocurre.
  const unSolo = dosSitios.filter((r) => r.site !== 'Oficina')
  for (const [caso, routers] of [['un sitio', unSolo], ['dos sitios', dosSitios]] as const) {
    const m = buildTopologyModel({ routers, devices: noDevices, wan, wireguard: wg })
    const gwX = m.gatewayNode!.x
    for (const g of m.siteGroups) {
      assert.ok(Math.abs(g.root.x - gwX) > 120, `${caso}: ${g.site} se aparta de la vertical del gateway`)
    }
    for (const ap of m.apNodes) {
      for (const g of m.siteGroups) {
        assert.ok(Math.hypot(g.root.x - ap.x, g.root.y - ap.y) > 150, `${caso}: ${g.site} no se echa encima de ${ap.id}`)
      }
    }
  }
})

test('#2438: cada recinto encierra su sitio entero y no invade el de al lado', () => {
  const m = buildTopologyModel({ routers: dosSitios, devices: dosSitiosDevices, wan, wireguard: wg })
  const [a, b] = m.siteGroups.map((g) => g.bbox)
  assert.ok(a && b, 'dos recintos')
  const solapan = a!.x < b!.x + b!.w && b!.x < a!.x + a!.w && a!.y < b!.y + b!.h && b!.y < a!.y + a!.h
  assert.ok(!solapan, 'dos sitios distintos no pueden compartir recinto: el recinto es la respuesta a "qué hay en cada sitio"')

  for (const g of m.siteGroups) {
    const dentro = (x: number, y: number) => x > g.bbox.x && x < g.bbox.x + g.bbox.w && y > g.bbox.y && y < g.bbox.y + g.bbox.h
    const suyos = new Set(g.nodes.map((n) => n.id))
    for (const n of g.nodes) assert.ok(dentro(n.x, n.y), `${n.id} queda dentro del recinto de ${g.site}`)
    const chips = m.chips.filter((c) => suyos.has(c.hubId))
    assert.ok(chips.length >= 9, `${g.site}: el sitio tiene clientes que encerrar`)
    for (const c of chips) {
      assert.ok(dentro(c.x, c.y), `${c.device.name} está en ${g.site} y tiene que caer dentro de su recinto`)
    }
    // Y al revés: el recinto no puede tragarse equipos de otro sitio, o deja de
    // contestar la pregunta por la que existe.
    for (const c of m.chips) {
      if (suyos.has(c.hubId)) continue
      assert.ok(!dentro(c.x, c.y), `${c.device.name} NO está en ${g.site} y el recinto se lo está comiendo`)
    }
    for (const n of [...m.apNodes, ...(m.gatewayNode ? [m.gatewayNode] : [])]) {
      assert.ok(!dentro(n.x, n.y), `${n.id} es de aquí y el recinto de ${g.site} se lo está comiendo`)
    }
  }
})

test('#2438: una flota sin etiquetas de sitio se dibuja exactamente igual que antes', () => {
  // La compatibilidad no es un detalle: así está TODA instalación existente, y
  // un grupo fantasma por no haber rellenado una etiqueta sería una regresión
  // para todo el mundo menos para quien pidió esto.
  const m = buildTopologyModel({ routers: fleetRouters, devices: noDevices, wan, wireguard: wg })
  assert.deepEqual(m.siteGroups, [], 'sin etiquetas no hay sitios remotos')
  assert.deepEqual(m.apNodes.map((n) => n.id), ['ap1'], 'y el arco de APs es el de siempre')

  // Y con etiqueta en TODAS las unidades tampoco: un solo sitio es "aquí".
  const unSitio = fleetRouters.map((r) => ({ ...r, site: 'Casa' }))
  const m2 = buildTopologyModel({ routers: unSitio, devices: noDevices, wan, wireguard: wg })
  assert.deepEqual(m2.siteGroups, [], 'una flota entera en un sitio no es una flota repartida')
  assert.deepEqual(m2.apNodes.map((n) => n.id), ['ap1'], 'el arco no cambia')
})



test('#2438: dos sitios grandes tampoco se pisan el recinto', () => {
  // El caso que destapó el fallo: con un paso fijo entre sitios, dos de tres
  // APs y nueve clientes cada uno acababan con los recintos montados
  // (x 130..573 contra 442..1035), y un recinto que se come medio sitio vecino
  // deja de contestar la pregunta por la que existe.
  const routers = [
    ...dosSitios,
    mkRouter({ id: 'ofi-c', name: 'Oficina C', roleBadge: 'AP', site: 'Oficina' }),
    mkRouter({ id: 'ofi-d', name: 'Oficina D', roleBadge: 'AP', site: 'Oficina' }),
    mkRouter({ id: 'fam-b', name: 'Familia B', roleBadge: 'AP', site: 'Casa familia' }),
    mkRouter({ id: 'fam-c', name: 'Familia C', roleBadge: 'AP', site: 'Casa familia' }),
  ]
  const pobla = (routerId: string, n: number) =>
    Array.from({ length: n }, (_, i) => mkDevice({ id: `d-${routerId}-${i}`, name: `${routerId} ${i}`, routerId, band: '5 GHz' }))
  const devices = [
    ...dosSitiosDevices,
    ...pobla('ofi-c', 9), ...pobla('ofi-d', 9), ...pobla('fam-b', 9),
    // Y uno con un aforo que saca anillos extra, que crecen hacia fuera.
    ...pobla('fam-c', 34),
  ]
  // Y el aforo también manda: medido, el recinto de un sitio pasa de 602 a 701
  // px de ancho entre 9 y 60 clientes en una unidad, porque los anillos de
  // cliente crecen hacia fuera.
  // Poblando la unidad que mira HACIA el vecino: un aforo grande en el extremo
  // de dentro del abanico es el que se come el hueco. Con uno del extremo de
  // fuera el recinto crece alejándose y no prueba nada.
  for (const extra of [0, 25, 51, 111]) {
    const mm = buildTopologyModel({ routers, devices: [...devices, ...pobla('fam-ap', extra)], wan, wireguard: wg })
    const [p, q] = mm.siteGroups.map((g) => g.bbox)
    const hueco = Math.max(p!.x, q!.x) - Math.min(p!.x + p!.w, q!.x + q!.w)
    assert.ok(
      hueco >= 35,
      `+${extra} clientes: entre los dos recintos quedan ${Math.round(hueco)} px y eso se lee como que se tocan: ` +
        mm.siteGroups.map((g) => `${g.site} ${Math.round(g.bbox.x)}..${Math.round(g.bbox.x + g.bbox.w)}`).join(' | '),
    )
  }

  const m = buildTopologyModel({ routers, devices, wan, wireguard: wg })
  for (const g of m.siteGroups) {
    const suyos = new Set(g.nodes.map((n) => n.id))
    for (const c of m.chips) {
      const dentro = c.x > g.bbox.x && c.x < g.bbox.x + g.bbox.w && c.y > g.bbox.y && c.y < g.bbox.y + g.bbox.h
      assert.equal(dentro, suyos.has(c.hubId), `${c.device.name} y el recinto de ${g.site}`)
    }
  }
})



// ---------------------------------------------------------------------------
// #2438, segunda mitad: FILTRAR. Agrupar no era filtrar, y el dato lo deja
// claro: medido sobre el modelo, con tres sitios y veinte clientes por unidad
// la vista encajada obliga a una escala de 0.20, a la que no se lee ninguna
// etiqueta. Colapsar solo los clientes de los sitios remotos la deja en 0.41,
// porque el ancho de la fila lo marca CUÁNTOS sitios hay y no lo que contienen.
// Quitar un sitio de la fila es lo único que la devuelve a algo legible.
// ---------------------------------------------------------------------------

test('#2438: un sitio oculto sale del mapa con sus unidades y sus clientes', () => {
  // El cliente CABLEADO no es un adorno del escenario: es el caso que de
  // verdad falla. Uno inalámbrico de un sitio oculto se cae solo del dibujo
  // (sin su router no hay anillo donde ponerlo), así que con una muestra de
  // puro wifi este test pasaba igual sin filtrar los dispositivos. El cableado
  // sí sobrevive: `hubOf` ancla al gateway todo cliente cuyo router no
  // resuelva, y el NAS de la oficina aparecía colgando del gateway de aquí.
  const devices = [
    ...dosSitiosDevices,
    mkDevice({ id: 'd-ofi-cable', name: 'NAS de la oficina', routerId: 'ofi-a', band: 'cable' }),
  ]
  const visible = buildTopologyModel({ routers: dosSitios, devices, wan, wireguard: wg })
  const m = buildTopologyModel({
    routers: dosSitios,
    devices,
    wan,
    wireguard: wg,
    hiddenSites: ['Oficina'],
  })

  assert.deepEqual(m.siteGroups.map((g) => g.site), ['Casa familia'], 'solo queda el sitio que sigue visible')
  for (const id of ['ofi-a', 'ofi-b']) {
    assert.ok(!m.routerNodes.some((n) => n.id === id), `${id} no puede seguir dibujado`)
  }
  // Y lo que de verdad importa: sus clientes tampoco. hubOf ancla al gateway a
  // todo cliente cuyo router no resuelva, así que dejar fuera la unidad y
  // dentro sus clientes los dibujaría colgando del gateway de AQUÍ, que es una
  // afirmación falsa sobre dónde está esa gente.
  for (const c of m.chips) {
    assert.ok(!c.device.id.startsWith('d-ofi'), `${c.device.name} sigue en el mapa, anclado a ${c.hubId}`)
  }
  assert.equal(
    m.chips.length,
    visible.chips.length - 12,
    'se van los 11 inalámbricos de la oficina y también el cableado, que es el que se reanclaba',
  )
  // El sitio que queda no pierde nada por el camino.
  assert.equal(
    m.chips.filter((c) => c.device.id.startsWith('d-fam')).length,
    visible.chips.filter((c) => c.device.id.startsWith('d-fam')).length,
    'ocultar un sitio no puede llevarse por delante a los clientes del otro',
  )
})

test('#2438: el mapa sigue sabiendo qué sitios hay aunque estén ocultos', () => {
  const m = buildTopologyModel({
    routers: dosSitios,
    devices: dosSitiosDevices,
    wan,
    wireguard: wg,
    hiddenSites: ['Oficina'],
  })
  // Sin esta lista no habría forma de volver a enseñar un sitio escondido, que
  // es la trampa de un filtro que se guarda entre sesiones: el usuario cierra
  // el mapa con una sede oculta y al volver no encuentra dónde reactivarla.
  assert.deepEqual(m.remoteSiteNames, ['Casa familia', 'Oficina'], 'los dos sitios remotos siguen listados')
  assert.deepEqual(m.hiddenSiteNames, ['Oficina'], 'y se sabe cuál está fuera')
})

test('#2438: el sitio del gateway no se puede ocultar', () => {
  const m = buildTopologyModel({
    routers: dosSitios,
    devices: dosSitiosDevices,
    wan,
    wireguard: wg,
    hiddenSites: ['Casa'],
  })
  // Es la raíz del dibujo: sin ella no hay de qué colgar el resto, y un mapa
  // vacío no es una respuesta a "enséñame solo la otra sede".
  assert.ok(m.gatewayNode, 'el gateway sigue ahí')
  assert.ok(m.apNodes.some((n) => n.id === 'ap1'), 'y los APs de su sitio también')
  assert.deepEqual(m.hiddenSiteNames, [], 'la petición se ignora en vez de dejar el mapa sin raíz')
})

test('#2438: un nombre de sitio que ya no existe se ignora', () => {
  // Es lo que queda guardado cuando una sede se retira de la flota: el filtro
  // sobrevive en el navegador y apunta a un sitio que ya no está.
  const m = buildTopologyModel({
    routers: dosSitios,
    devices: dosSitiosDevices,
    wan,
    wireguard: wg,
    hiddenSites: ['Sede que se cerró', '  ', ''],
  })
  const todo = buildTopologyModel({ routers: dosSitios, devices: dosSitiosDevices, wan, wireguard: wg })
  assert.deepEqual(m.hiddenSiteNames, [])
  assert.deepEqual(m.siteGroups.map((g) => g.site), todo.siteGroups.map((g) => g.site))
  assert.equal(m.chips.length, todo.chips.length, 'el mapa se dibuja exactamente igual que sin filtro')
})

test('#2438: ocultar todos los sitios remotos deja el mapa de una flota de un solo sitio', () => {
  const m = buildTopologyModel({
    routers: dosSitios,
    devices: dosSitiosDevices,
    wan,
    wireguard: wg,
    hiddenSites: ['Casa familia', 'Oficina'],
  })
  assert.deepEqual(m.siteGroups, [], 'no queda ningún grupo')
  assert.ok(m.gatewayNode, 'pero el mapa de aquí sigue entero')
  assert.deepEqual(m.apNodes.map((n) => n.id).sort(), ['ap1', 'sinsitio'])
  // Y esto es lo que se buscaba: el contenido vuelve a caber donde cabía antes
  // de que existieran los sitios.
  const soloAqui = buildTopologyModel({
    routers: dosSitios.filter((r) => ['gw', 'ap1', 'sinsitio'].includes(r.id)),
    devices: dosSitiosDevices.filter((d) => ['ap1'].includes(d.routerId)),
    wan,
    wireguard: wg,
  })
  assert.equal(m.chips.length, soloAqui.chips.length, 'los mismos chips que una flota sin sedes remotas')
})

test('#2438: ocultar un sitio no mueve de sitio a los que siguen visibles', () => {
  // Un filtro que recoloca lo que queda obliga a reorientarse cada vez que se
  // marca una casilla, que es justo lo contrario de lo que se pedía.
  const tres = [
    ...dosSitios,
    mkRouter({ id: 'nav-a', name: 'Nave A', roleBadge: 'AP', site: 'Nave', lanSubnet: '192.168.7.0/24' }),
  ]
  const conNave = buildTopologyModel({ routers: tres, devices: dosSitiosDevices, wan, wireguard: wg })
  const sinNave = buildTopologyModel({
    routers: tres,
    devices: dosSitiosDevices,
    wan,
    wireguard: wg,
    hiddenSites: ['Nave'],
  })
  // El sitio del gateway es un punto fijo y no se mueve nunca.
  assert.deepEqual(
    sinNave.apNodes.map((n) => [n.id, n.x, n.y]),
    conNave.apNodes.map((n) => [n.id, n.x, n.y]),
    'el arco de aquí es un punto fijo del dibujo',
  )
  // La fila de sitios sí se recentra, y tiene que hacerlo: con un sitio menos,
  // dejar el hueco vacío sería dibujar una ausencia.
  assert.deepEqual(sinNave.siteGroups.map((g) => g.site), ['Casa familia', 'Oficina'])
})

test('#2438: el modelo filtrado SÍ pierde los enlaces del sitio oculto (por eso la tabla usa el sin filtrar)', () => {
  const todo = buildTopologyModel({ routers: dosSitios, devices: dosSitiosDevices, wan, wireguard: wg })
  const filtrado = buildTopologyModel({
    routers: dosSitios,
    devices: dosSitiosDevices,
    wan,
    wireguard: wg,
    hiddenSites: ['Oficina'],
  })
  const deOficina = (m: typeof todo) => m.backhauls.filter((b) => /ofi-/.test(b.id) || /Oficina/i.test(`${b.a} ${b.b}`))
  assert.ok(deOficina(todo).length > 0, 'con todo visible, la oficina tiene enlaces en la tabla')
  assert.equal(
    deOficina(filtrado).length,
    0,
    'ocultar el sitio se lleva sus enlaces del modelo, que es justo lo que la página NO puede hacer con la tabla: ' +
      'ahí es donde se lee que un backhaul está caído, y esconder la avería junto con el dibujo sería peor que no filtrar',
  )
})

test('#2438: las unidades de un sitio remoto siguen listadas en la tabla de enlaces', () => {
  // Regresión introducida por la PRIMERA mitad de la issue (e80636bf): al
  // sacar esas unidades de `apNodes` para agruparlas, se cayeron del bucle que
  // llena la tabla. Medido: 7 filas con la flota sin etiquetar, 3 en cuanto se
  // etiquetaban los sitios. Y lo que desaparecía era precisamente la fila del
  // túnel de cada sede, que es donde se lee si está caído.
  const m = buildTopologyModel({ routers: dosSitios, devices: dosSitiosDevices, wan, wireguard: wg })
  const ids = m.backhauls.map((b) => b.id)
  for (const esperado of ['uplink-fam-gw', 'uplink-fam-ap', 'uplink-ofi-a', 'uplink-ofi-b']) {
    assert.ok(ids.includes(esperado), `falta ${esperado} en la tabla: ${ids.join(' ')}`)
  }
  // Y el mismo recuento que tendría la flota sin etiquetas de sitio: agrupar
  // es una decisión de DIBUJO y no puede quitar filas de una lista.
  const sinEtiquetas = buildTopologyModel({
    routers: dosSitios.map((r) => ({ ...r, site: undefined })),
    devices: dosSitiosDevices,
    wan,
    wireguard: wg,
  })
  assert.equal(m.backhauls.length, sinEtiquetas.backhauls.length, 'etiquetar los sitios no puede perder enlaces')
})

test('#2438: en la tabla, un AP remoto cuelga de la raíz de SU sitio', () => {
  const m = buildTopologyModel({ routers: dosSitios, devices: dosSitiosDevices, wan, wireguard: wg })
  const fila = m.backhauls.find((b) => b.id === 'uplink-ofi-b')
  assert.equal(fila?.b, 'Oficina B')
  // Sin esto la tabla decía "Gateway ↔ Oficina B": el gateway de aquí no es
  // por donde entra un AP que está en otro edificio, igual que el mapa dejó
  // de dibujarlo colgando de él.
  assert.equal(fila?.a, 'Oficina A', `la fila dice que entra por ${fila?.a}`)
  assert.equal(m.backhauls.find((b) => b.id === 'uplink-fam-ap')?.a, 'Familia GW')
})

test('#2438: la lista de sitios va ordenada, no en el orden en que aparecen las unidades', () => {
  // La UI pinta una casilla por sitio con esta lista. En orden de aparición,
  // añadir un AP en una sede reordena el menú entero y la casilla que el
  // usuario iba a pulsar se mueve bajo el cursor.
  const routers = [
    ...dosSitios,
    mkRouter({ id: 'alm', name: 'Almacén', roleBadge: 'AP', site: 'Almacén', lanSubnet: '192.168.7.0/24' }),
  ]
  const m = buildTopologyModel({ routers, devices: dosSitiosDevices, wan, wireguard: wg, hiddenSites: ['Oficina', 'Almacén'] })
  assert.deepEqual(m.remoteSiteNames, ['Almacén', 'Casa familia', 'Oficina'], 'el que entra último no va al final')
  assert.deepEqual(m.hiddenSiteNames, ['Almacén', 'Oficina'], 'y los ocultos tampoco van en el orden en que se pulsaron')
})

test('#2438: un sitio guardado con espacios de más se reconoce igual', () => {
  // Lo que se guarda en el navegador puede venir de una versión anterior, de
  // otro equipo o de alguien que editó el almacenamiento a mano. Un espacio
  // sobrante dejaría el filtro sin efecto y sin explicación visible.
  const m = buildTopologyModel({
    routers: dosSitios,
    devices: dosSitiosDevices,
    wan,
    wireguard: wg,
    hiddenSites: ['  Oficina  '],
  })
  assert.deepEqual(m.hiddenSiteNames, ['Oficina'])
  assert.deepEqual(m.siteGroups.map((g) => g.site), ['Casa familia'])
})

test('#2438: con el gateway sin etiquetar no hay sitios remotos que filtrar', () => {
  // Sin saber dónde está el gateway no hay un "aquí", y entonces ninguna
  // unidad está "en otro sitio": el mapa de siempre. Si el filtro se tomara
  // en serio esas etiquetas, una flota a medio etiquetar podría esconder
  // unidades que en realidad están en el pasillo.
  const routers = dosSitios.map((r) => (r.id === 'gw' ? { ...r, site: undefined } : r))
  const m = buildTopologyModel({
    routers,
    devices: dosSitiosDevices,
    wan,
    wireguard: wg,
    hiddenSites: ['Oficina', 'Casa familia'],
  })
  assert.deepEqual(m.remoteSiteNames, [], 'no hay sitios remotos que ofrecer en el menú')
  assert.deepEqual(m.hiddenSiteNames, [], 'y por tanto nada que ocultar')
  assert.deepEqual(m.siteGroups, [])
  const sinFiltro = buildTopologyModel({ routers, devices: dosSitiosDevices, wan, wireguard: wg })
  assert.equal(m.chips.length, sinFiltro.chips.length, 'el mapa es exactamente el de siempre')
  assert.equal(m.apNodes.length, sinFiltro.apNodes.length)
})

test('#2492: clampView no recorta el encuadre que fitView acaba de medir', () => {
  // Medido sobre el código real antes del arreglo: con un tope duro de 2×
  // el lienzo (2000 unidades), `fitView` medía bien y `clampView` cortaba
  // justo después. Tres sitios miden 2650 (se quedaban en 2000, un 25% fuera)
  // y una flota de veinte clientes por unidad mide 5100 (un 61% fuera). El
  // encuadre inicial y el botón de restablecer enseñaban un mapa recortado y
  // nada indicaba que hubiera nodos fuera: solo aparecían paneando.
  for (const ancho of [2000, 2550, 3400, 5000]) {
    const encaje = fitView({ x: 0, y: 0, w: ancho, h: ancho * 0.75 })
    assert.ok(encaje.w > MAX_W, `el escenario ${ancho} ya no prueba nada: ${encaje.w} <= ${MAX_W}`)
    const tras = clampView(encaje, encaje.w)
    assert.equal(tras.w, encaje.w, `el encuadre de ${ancho} se recorta a ${tras.w}`)
    assert.equal(tras.x, encaje.x, 'y tampoco se desplaza')
    assert.equal(tras.y, encaje.y)
  }
})

test('#2492: alejarse más allá de lo dibujado sigue topado', () => {
  // El tope existe para algo: sin él, la rueda del ratón se va a mirar el
  // vacío. Lo que cambia es la referencia, de un número fijo al contenido.
  const encaje = fitView({ x: 0, y: 0, w: 3400, h: 2550 })
  const pasado = clampView({ x: 0, y: 0, w: encaje.w * 3, h: encaje.h * 3 }, encaje.w)
  assert.equal(pasado.w, encaje.w, 'no se puede alejar más de lo que hay dibujado')
})

test('#2492: en un mapa que cabe, el tope sigue siendo el de siempre', () => {
  // Toda instalación de un solo sitio entra aquí: el contenido es más estrecho
  // que el lienzo, y entonces el suelo de alejamiento sigue siendo 2× para que
  // el mapa no quede encerrado en su propia caja.
  const encaje = fitView({ x: 0, y: 0, w: 700, h: 500 })
  assert.ok(encaje.w <= MAX_W)
  const alejado = clampView({ x: 0, y: 0, w: 99_000, h: 74_250 }, encaje.w)
  assert.equal(alejado.w, MAX_W, 'un mapa pequeño no puede quedarse sin margen de alejamiento')
  // Y sin pasar nada, el comportamiento histórico intacto.
  assert.equal(clampView({ x: 0, y: 0, w: 99_000, h: 74_250 }).w, MAX_W)
  assert.equal(clampView({ x: 0, y: 0, w: 1, h: 1 }).w, VB_W / 2)
})

test('#2492: el alto de la vista sale del ancho, no de lo que le pasen', () => {
  // El SVG tiene proporción fija, así que una vista con otra se vería
  // estirada. El alto de entrada se descarta a propósito: si se respetara,
  // bastaría una vista guardada con el alto editado a mano para deformar el
  // mapa entero, y el encuadre medido llega con el alto de la CAJA, que casi
  // nunca tiene la proporción del lienzo (15 sitios miden 5476 x 1282).
  const deformada = clampView({ x: 0, y: 0, w: 1200, h: 99_999 })
  assert.equal(deformada.h, 1200 * (VB_H / VB_W), 'el alto deja de derivarse del ancho')
  const encajada = clampView({ x: 0, y: 0, w: 5476, h: 1282 }, 5476)
  assert.equal(encajada.w, 5476)
  assert.equal(encajada.h, 5476 * (VB_H / VB_W), 'una caja apaisada no puede salir apaisada')
})

// ---------------------------------------------------------------------------
// #2490: suelo de tamaño del texto del mapa
// ---------------------------------------------------------------------------

test('factorTexto no toca el tamaño mientras el texto se dibuje por encima del suelo', () => {
  // 1412 unidades en 1350 px: escala 0,96, el nombre sale a 12,4 px reales.
  assert.equal(factorTexto(1350, 1412, MIN_LABEL_PX, LABEL_BASE), 1)
  // Justo en el suelo tampoco: 9 px es legible, el factor empieza por debajo.
  const justo = 1412 * (MIN_LABEL_PX / LABEL_BASE)
  assert.equal(factorTexto(justo, 1412, MIN_LABEL_PX, LABEL_BASE), 1)
})

test('factorTexto levanta el texto hasta el suelo exactamente, ni un punto más', () => {
  // El caso medido que abrió la issue: 732 px de SVG sobre un viewBox de 1412
  // dibujaban el nombre a 6,7 px.
  const k = factorTexto(732, 1412, MIN_LABEL_PX, LABEL_BASE)
  assert.ok(k > 1, 'a 1024 px de ventana el nombre necesita ayuda')
  const resultante = LABEL_BASE * k * (732 / 1412)
  assert.ok(Math.abs(resultante - MIN_LABEL_PX) < 1e-9, `el nombre acaba en ${resultante}px y no en el suelo`)
})

test('factorTexto da a los distintivos un factor propio, mayor que el de los nombres', () => {
  // Un distintivo de 6,5 unidades necesita más ayuda que un nombre de 13 para
  // llegar a su suelo, aunque su suelo sea más bajo: 6/6,5 contra 9/13.
  const nombre = factorTexto(732, 1412, MIN_LABEL_PX, LABEL_BASE)
  const distintivo = factorTexto(732, 1412, MIN_BADGE_PX, BADGE_BASE)
  assert.ok(distintivo > nombre, 'con el factor de los nombres el distintivo se queda ilegible')
  // Y sigue siendo el texto más pequeño del mapa: el suelo no lo asciende.
  assert.ok(BADGE_BASE * distintivo < LABEL_BASE * nombre, 'el distintivo adelanta al nombre')
})

test('factorTexto se queda quieto si todavía no hay nada medido', () => {
  // Primer render y SVG oculto: el contenedor mide 0 y no hay escala que valga.
  assert.equal(factorTexto(0, 1412, MIN_LABEL_PX, LABEL_BASE), 1)
  assert.equal(factorTexto(-10, 1412, MIN_LABEL_PX, LABEL_BASE), 1)
  assert.equal(factorTexto(1350, 0, MIN_LABEL_PX, LABEL_BASE), 1)
  assert.equal(factorTexto(Number.NaN, 1412, MIN_LABEL_PX, LABEL_BASE), 1)
  // Un ancho de vista corrupto es el único que se cuela hasta la división sin
  // que el suelo lo tape, y publicar un NaN en la variable CSS dejaría todo el
  // texto del mapa sin tamaño declarado.
  assert.equal(factorTexto(1350, Number.NaN, MIN_LABEL_PX, LABEL_BASE), 1)
})

// ---------------------------------------------------------------------------
// #2495 / #2500: el rótulo no pisa el distintivo del nodo
// ---------------------------------------------------------------------------

/** `dyRotulo` redondea a cuatro decimales de `em`, que sobre una línea de 13
 *  unidades es una milésima: cualquier cosa por debajo de una centésima de
 *  unidad en un lienzo de 1412 no existe. */
const CASI = 0.01

/** Dónde cae cada línea, en unidades, con el factor de texto `k` aplicado. */
function lineas(despeje: number, k: number) {
  const dy = dyRotulo(despeje)
  return {
    titulo: parseFloat(dy.titulo) * LABEL_BASE * k,
    sub: parseFloat(dy.sub) * SUB_BASE * k,
  }
}

test('dyRotulo sin despeje deja el rótulo exactamente donde estaba', () => {
  const { titulo, sub } = lineas(0, 1)
  assert.ok(Math.abs(titulo) < CASI, `el nombre se va a ${titulo} en vez de a la y que le pasan`)
  assert.ok(Math.abs(sub - SEP_ROTULO) < CASI, `la segunda línea cae a ${sub} y no a las ${SEP_ROTULO} de siempre`)
})

test('dyRotulo aparta las DOS líneas por igual, sin tocar la separación', () => {
  const despeje = 14
  const { titulo, sub } = lineas(despeje, 1)
  assert.ok(Math.abs(titulo + despeje) < CASI, 'el nombre no se aparta lo pedido')
  assert.ok(Math.abs(sub - (SEP_ROTULO - despeje)) < CASI, 'la segunda línea no se aparta lo pedido')
  assert.ok(Math.abs((sub - titulo) - SEP_ROTULO) < CASI, 'apartar el rótulo ha cambiado el interlineado')
})

test('dyRotulo mantiene el despeje cuando el suelo de texto agranda la fuente', () => {
  // El caso que dejaba un solape vivo a 1024 px con un hueco fijo: el rótulo
  // crece hacia abajo, contra el nodo, así que el despeje tiene que crecer
  // con él en vez de quedarse en las 14 unidades de la pantalla ancha.
  const despeje = 14
  for (const k of [1, 1.34, 1.61, 2.5]) {
    const { titulo, sub } = lineas(despeje, k)
    assert.ok(Math.abs(titulo + despeje * k) < CASI * k, `con k=${k} el nombre no sigue al factor`)
    assert.ok(Math.abs(sub - (SEP_ROTULO - despeje) * k) < CASI * k, `con k=${k} la segunda línea no sigue al factor`)
    assert.ok(sub < SEP_ROTULO * k, `con k=${k} el rótulo se acerca al nodo en vez de apartarse`)
  }
})

test('dyRotulo habla en em, que es lo único que sigue al tamaño de su línea', () => {
  const dy = dyRotulo(14)
  assert.ok(dy.titulo.endsWith('em'), `el nombre lleva ${dy.titulo}, que no escala con la fuente`)
  assert.ok(dy.sub.endsWith('em'), `la segunda línea lleva ${dy.sub}, que no escala con la fuente`)
})

test('distintivosVisibles los quita en cuanto dejarían de leerse', () => {
  // 1412 unidades en 1350 px (ventana de 1920): el distintivo sale a 6,2 px.
  assert.equal(distintivosVisibles(1350, 1412), true)
  // 732 px (ventana de 1024): saldría a 3,4 px, que es donde se decidió que
  // ya no es discreto sino ilegible.
  assert.equal(distintivosVisibles(732, 1412), false)
  // Justo en el suelo todavía se dibuja.
  assert.equal(distintivosVisibles(1412 * (MIN_BADGE_PX / BADGE_BASE), 1412), true)
  // El distintivo se va ANTES de que el nombre necesite ayuda, y por eso
  // tiene suelo propio. Caso medido en una ventana de 1366: el mapa ocupa
  // 1074 px, el nombre sale a 9,9 px y no hace falta tocarlo, pero el
  // distintivo se quedaría en 4,9 px.
  assert.equal(factorTexto(1074, 1412, MIN_LABEL_PX, LABEL_BASE), 1, 'el nombre no necesita suelo a 1366')
  assert.equal(distintivosVisibles(1074, 1412), false, 'el distintivo aguanta hasta el umbral de los nombres')
})

test('distintivosVisibles no esconde lo que todavía no se ha podido medir', () => {
  assert.equal(distintivosVisibles(0, 1412), true)
  assert.equal(distintivosVisibles(1350, 0), true)
  assert.equal(distintivosVisibles(Number.NaN, 1412), true)
})
