import { test } from 'node:test'
import assert from 'node:assert/strict'
import { compareUnits, isWifiUnit } from './wifiUnits'

// #2517: un AP sin clientes conectados sigue siendo un AP. El recuento de
// clientes no interviene: va a cero a propósito.
test('#2517 un AP con radios y cero clientes se ofrece', () => {
  const ap = { hasWifi: true, bandSplit: { band24: 0, band5: 0, band6: 0, cable: 0 } }
  assert.equal(isWifiUnit(ap), true)
})

test('#2517 una unidad sin radios (switch, gateway cableado) queda fuera', () => {
  const sw = { hasWifi: false, bandSplit: { band24: 0, band5: 0, band6: 0, cable: 5 } }
  assert.equal(isWifiUnit(sw), false)
})

test('#2517 sin dato de radios se da el beneficio de la duda', () => {
  assert.equal(isWifiUnit({}), true)
})

test('#1085 una unidad pausada no se ofrece', () => {
  assert.equal(isWifiUnit({ disabled: true, hasWifi: true }), false)
})

// #2517 (segunda parte): con decenas de APs la lista tiene que ir por nombre.
test('#2517 el gateway primero y el resto por nombre', () => {
  const units = [
    { roleBadge: 'AP' as const, name: 'c2600-office' },
    { roleBadge: 'AP' as const, name: 'C2600-Attic' },
    { roleBadge: 'Principal' as const, name: 'zz-gateway' },
    { roleBadge: 'AP' as const, name: 'ax3000t' },
  ]
  assert.deepEqual(
    [...units].sort(compareUnits).map((u) => u.name),
    ['zz-gateway', 'ax3000t', 'C2600-Attic', 'c2600-office'],
  )
})

test('#2517 los números del nombre se ordenan como números', () => {
  const units = ['AP-10', 'AP-2', 'AP-1'].map((name) => ({ roleBadge: 'AP' as const, name }))
  assert.deepEqual([...units].sort(compareUnits).map((u) => u.name), ['AP-1', 'AP-2', 'AP-10'])
})

test('#2517 el orden no depende del orden de entrada', () => {
  const names = ['delta', 'alpha', 'charlie', 'bravo', 'echo']
  const units = names.map((name) => ({ roleBadge: 'AP' as const, name }))
  const expected = [...names].sort()
  for (let i = 0; i < names.length; i++) {
    const rotated = [...units.slice(i), ...units.slice(0, i)]
    assert.deepEqual(rotated.sort(compareUnits).map((u) => u.name), expected)
  }
})
