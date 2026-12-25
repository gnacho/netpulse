/// <reference types="node" />
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { coveredSlots, netSpan, spanAmp } from './spectrumGeometry'

const C24 = Array.from({ length: 13 }, (_, i) => i + 1)
const C5 = [36, 40, 44, 48, 52, 56, 60, 64, 100, 104, 108, 112, 116, 120, 124, 128, 132, 136, 140, 144, 149, 153, 157, 161, 165]

const chans = (band: string, chs: number[], ch: number, w: number) => coveredSlots(netSpan(band, chs, ch, w)!).map((k) => chs[k])

test('5 GHz: la red ocupa su bloque, sea cual sea el canal principal', () => {
  for (const ch of [36, 40, 44, 48]) assert.deepEqual(chans('5 GHz', C5, ch, 80), [36, 40, 44, 48])
  assert.deepEqual(chans('5 GHz', C5, 44, 40), [44, 48])
  assert.deepEqual(chans('5 GHz', C5, 52, 20), [52])
  assert.deepEqual(chans('5 GHz', C5, 116, 160), [100, 104, 108, 112, 116, 120, 124, 128])
})

test('5 GHz: no salta a otro tramo de la banda', () => {
  assert.deepEqual(chans('5 GHz', C5, 149, 80), [149, 153, 157, 161])
  assert.deepEqual(chans('5 GHz', C5, 165, 40), [165])
  const s = netSpan('5 GHz', C5, 149, 80)!
  assert.equal(spanAmp(s, C5.indexOf(144) + 0.9), 0)
})

test('2,4 GHz: 20 MHz son cuatro slots de 5 MHz, y se recorta en el borde', () => {
  const s = netSpan('2.4 GHz', C24, 6, 20)!
  assert.deepEqual([s.from, s.to], [3.5, 7.5])
  assert.deepEqual(chans('2.4 GHz', C24, 6, 20), [4, 5, 6, 7, 8])
  assert.deepEqual(chans('2.4 GHz', C24, 1, 20), [1, 2, 3])
  assert.deepEqual(chans('2.4 GHz', C24, 13, 20), [11, 12, 13])
})

test('sin ancho cuenta como 20 MHz y un canal desconocido no se dibuja', () => {
  assert.deepEqual(chans('5 GHz', C5, 36, 0), [36])
  assert.equal(netSpan('5 GHz', C5, 37, 20), null)
})

test('techo plano dentro de la red y caída rápida fuera', () => {
  const s = netSpan('5 GHz', C5, 44, 40)!
  assert.equal(spanAmp(s, s.from), 1)
  assert.equal(spanAmp(s, 3), 1)
  assert.ok(spanAmp(s, s.to + 0.8) < 0.01)
})
