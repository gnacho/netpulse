import type { ModemCarrier, ModemInfo, ModemPoint } from '@/data/types'

/** Downlink EARFCN ranges, 3GPP TS 36.101 table 5.7.3-1: [first, last, band]. */
const LTE_BANDS: [number, number, number][] = [
  [0, 599, 1], [600, 1199, 2], [1200, 1949, 3], [1950, 2399, 4], [2400, 2649, 5], [2750, 3449, 7],
  [3450, 3799, 8], [5010, 5179, 12], [5180, 5279, 13], [5280, 5379, 14], [5730, 5849, 17],
  [5850, 5999, 18], [6000, 6149, 19], [6150, 6449, 20], [6450, 6599, 21], [8040, 8689, 25],
  [8690, 9039, 26], [9210, 9659, 28], [9660, 9769, 29], [9770, 9869, 30], [9920, 10359, 32],
  [37750, 38249, 38], [38250, 38649, 39], [38650, 39649, 40], [39650, 41589, 41], [41590, 43589, 42],
  [43590, 45589, 43], [46790, 54539, 46], [55240, 56739, 48], [66436, 67335, 66], [68586, 68935, 71],
]

export type ModemTech = 'lte' | 'nr'

export function carrierTech(c: ModemCarrier): ModemTech {
  return /nr|5g/i.test(c.rat ?? '') ? 'nr' : 'lte'
}

/** "B3" or "n78". The carrier list only brings the channel number. In LTE it
 *  names one band. In 5G the ranges overlap, so it is only known when the
 *  serving cell is on that same channel. */
export function carrierBand(c: ModemCarrier, m: ModemInfo): string {
  if (carrierTech(c) === 'nr') {
    const nr = m.serving?.nr
    return nr?.band && nr.arfcn === c.arfcn ? `n${nr.band}` : '5G'
  }
  const ch = c.arfcn
  const hit = ch === undefined ? undefined : LTE_BANDS.find(([a, b]) => ch >= a && ch <= b)
  return hit ? `B${hit[2]}` : 'LTE'
}

export type SignalQuality = 'excellent' | 'good' | 'fair' | 'weak'

/** Reading of the signal strength, the same scale for LTE and 5G. */
export function signalQuality(rsrpDbm: number | undefined): SignalQuality | null {
  if (rsrpDbm === undefined) return null
  if (rsrpDbm >= -80) return 'excellent'
  if (rsrpDbm >= -90) return 'good'
  if (rsrpDbm >= -100) return 'fair'
  return 'weak'
}

/** Adds an empty point where readings are missing, so the line breaks there
 *  instead of joining both sides. The normal distance is the median one: the
 *  agent's cadence can be changed. */
export function withGaps(points: ModemPoint[]): ModemPoint[] {
  if (points.length < 3) return points
  const steps = points.slice(1).map((p, i) => p.ts - points[i]!.ts).sort((a, b) => a - b)
  const limit = steps[Math.floor(steps.length / 2)]! * 3
  return points.flatMap((p, i) =>
    i > 0 && p.ts - points[i - 1]!.ts > limit ? [{ ts: points[i - 1]!.ts + limit / 3 }, p] : [p],
  )
}
