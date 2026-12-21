import { test } from 'node:test'
import assert from 'node:assert/strict'
import { suppressorName } from './unitName'

const flota = [
  { id: 'gw', name: 'Flint2' },
  { id: 'fam-gw', name: 'Familia' },
  { id: 'sin-nombre', name: '   ' },
]

// #2484: la nota del feed decía "suprimida por fam-gw" mientras el resto de la
// página llamaba a esa unidad "Familia".
test('#2484 la unidad que suprime se nombra como en el resto de la página', () => {
  assert.equal(suppressorName(flota, 'fam-gw'), 'Familia')
})

// Una alerta sobrevive en el feed a la unidad que la provocó: se borra del
// inventario y el histórico sigue ahí. Ahí el slug es peor que un nombre y
// mucho mejor que un hueco en blanco.
test('#2484 una unidad que ya no está en el inventario deja ver su id', () => {
  assert.equal(suppressorName(flota, 'patio-retirado'), 'patio-retirado')
  assert.equal(suppressorName([], 'fam-gw'), 'fam-gw')
})

test('#2484 una unidad sin nombre utilizable cae al id, no a un hueco', () => {
  assert.equal(suppressorName(flota, 'sin-nombre'), 'sin-nombre')
})

test('#2484 sin unidad que suprimir no se inventa texto', () => {
  assert.equal(suppressorName(flota, ''), '')
  assert.equal(suppressorName(flota, '   '), '')
})
