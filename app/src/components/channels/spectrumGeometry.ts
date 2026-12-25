// Geometría del espectro de Canales (#2527). Todo va en SLOTS: el canal i de
// `chs` ocupa de i a i+1. Un slot son 5 MHz en 2,4 GHz y 20 MHz en 5 GHz.

export interface Span {
  /** Bordes de la red, en slots, ya recortados a su tramo de la banda. */
  from: number
  to: number
  /** Tramo contiguo de la banda: el eje salta del 64 al 100 y del 144 al 149. */
  segFrom: number
  segTo: number
}

const SEGMENTS_5: [number, number][] = [
  [36, 64],
  [100, 144],
  [149, 165],
]

/**
 * Slots que ocupa de verdad una red. En 5 GHz el canal anunciado es el
 * principal y el bloque sale de la rejilla fija: 80 MHz en el 44 son 36-48. En
 * 2,4 GHz el scan no dice hacia qué lado crecen los 40 MHz, así que se centra.
 */
export function netSpan(band: string, chs: number[], channel: number, widthMhz: number): Span | null {
  const i = chs.indexOf(channel)
  if (i < 0) return null
  const width = Math.max(widthMhz, 20)
  if (band === '5 GHz') {
    const seg = SEGMENTS_5.find(([a, b]) => channel >= a && channel <= b)
    if (!seg) return null
    const segFrom = chs.indexOf(seg[0])
    const segTo = chs.indexOf(seg[1]) + 1
    const n = Math.round(width / 20)
    const from = segFrom + Math.floor((i - segFrom) / n) * n
    return { from, to: Math.min(from + n, segTo), segFrom, segTo }
  }
  const half = width / 10
  return { from: Math.max(i + 0.5 - half, 0), to: Math.min(i + 0.5 + half, chs.length), segFrom: 0, segTo: chs.length }
}

/** Caída de los lados, en slots. Es estética, no la máscara de 802.11. */
const SKIRT = 0.3
export const SKIRT_REACH = SKIRT * 2.4

/** Altura relativa (0-1) de la red en la posición `s`, en slots. */
export function spanAmp(span: Span, s: number): number {
  if (s < span.segFrom || s > span.segTo) return 0
  const out = Math.max(span.from - s, s - span.to, 0)
  return Math.exp(-(out * out) / (SKIRT * SKIRT))
}

/** Índices de los canales que la red pisa al menos a medias. */
export function coveredSlots(span: Span): number[] {
  const out: number[] = []
  for (let k = Math.floor(span.from); k < span.to; k++) {
    if (Math.min(k + 1, span.to) - Math.max(k, span.from) >= 0.5) out.push(k)
  }
  return out
}
