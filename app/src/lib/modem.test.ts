import assert from 'node:assert/strict'
import { test } from 'node:test'
import { carrierBand, signalQuality, withGaps } from './modem.ts'

const modem = { name: 'm', attached: true, pinEnabled: false, thermalMitigated: false, roaming: false, serving: { nr: { band: 78, arfcn: 638016 } } }

test('the LTE band comes from the channel number', () => {
  // The four channels of a real capture (#2408).
  for (const [arfcn, band] of [[1650, 'B3'], [100, 'B1'], [6200, 'B20'], [3350, 'B7'], [9999999, 'LTE']] as const)
    assert.equal(carrierBand({ rat: 'lte', arfcn, active: true }, modem), band)
})

test('the 5G band is only named when the serving cell confirms it', () => {
  assert.equal(carrierBand({ rat: 'nr5g', arfcn: 638016, active: true }, modem), 'n78')
  assert.equal(carrierBand({ rat: 'nr5g', arfcn: 1, active: true }, modem), '5G')
})

test('signal quality', () => {
  assert.equal(signalQuality(undefined), null)
  assert.equal(signalQuality(-80), 'excellent')
  assert.equal(signalQuality(-94), 'fair')
  assert.equal(signalQuality(-110), 'weak')
})

test('missing readings break the line', () => {
  const at = (...ts: number[]) => ts.map((t) => ({ ts: t, lte: { rsrpDbm: -90 } }))
  assert.equal(withGaps(at(0, 10, 20, 30)).length, 4)
  assert.deepEqual(withGaps(at(0, 10, 20, 90, 100))[3], { ts: 30 })
})
