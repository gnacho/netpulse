import { test } from 'node:test'
import assert from 'node:assert/strict'
import { isWifiUnit } from './wifiUnits'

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
