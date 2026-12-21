import assert from 'node:assert/strict'
import test from 'node:test'

import { allowsDownwardPan, pullIsClaimed } from './pullGesture'

test('allowsDownwardPan deja pasar lo que no reserva el eje vertical', () => {
  for (const ta of ['auto', 'manipulation', 'pan-y', 'pan-down', 'pan-y pinch-zoom', 'pan-down pinch-zoom']) {
    assert.equal(allowsDownwardPan(ta), true, `${ta} debería dejar tirar hacia abajo`)
  }
})

test('allowsDownwardPan respeta a quien se queda el arrastre hacia abajo', () => {
  // `none` es el caso del mapa de topología. `pan-x` y `pan-up` se quedan el
  // tirón hacia abajo igual de fuerte, aunque suelten otros ejes, y
  // `pinch-zoom` a secas solo deja el pellizco.
  for (const ta of ['none', 'pan-x', 'pan-up', 'pan-x pinch-zoom', 'pinch-zoom']) {
    assert.equal(allowsDownwardPan(ta), false, `${ta} no debería armar el pull-to-refresh`)
  }
})

test('allowsDownwardPan no confunde un eje con otro por parecido', () => {
  // `pan-down` contiene `pan-d`, `pan-up` contiene `pan-u`: si la
  // comprobación fuese por subcadena, `pan-up` colaría como vertical válido.
  assert.equal(allowsDownwardPan('pan-up'), false)
  assert.equal(allowsDownwardPan('pan-down'), true)
})

test('pullIsClaimed mira TODA la cadena de ancestros, no solo lo tocado', () => {
  // El caso real de #1983: el dedo cae sobre un `<g>` del SVG, que no declara
  // nada, y el `touch-action: none` vive tres niveles más arriba, en el
  // contenedor del mapa. Mirar solo el elemento tocado no ve el defecto.
  assert.equal(pullIsClaimed(['auto', 'auto', 'none', 'auto', 'auto']), true)
  assert.equal(pullIsClaimed(['auto', 'auto', 'auto']), false)
})

test('pullIsClaimed no bloquea el tirón en una página corriente', () => {
  // Lo que mide el navegador en el resto de la app: nadie reserva nada, así
  // que el pull-to-refresh de #139 sigue siendo suyo.
  assert.equal(pullIsClaimed(['auto', 'auto', 'auto', 'auto', 'auto', 'auto']), false)
  // Y sin cadena (gesto sin elemento debajo) tampoco se bloquea: no se
  // cancela un gesto por no haber podido mirar.
  assert.equal(pullIsClaimed([]), false)
})
