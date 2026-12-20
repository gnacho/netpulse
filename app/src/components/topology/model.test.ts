/// <reference types="node" />
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { buildTopologyModel } from './model'
import type { Device, Router, WanInfo, WireGuardStats } from '@/data/mock'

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
