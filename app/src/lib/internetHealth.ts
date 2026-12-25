export interface InternetPoint {
  ts: number
  latencyMs?: number
  lossPct: number
}
export interface InternetTarget {
  target: string
  latencyMs?: number
  lossPct: number
  points: InternetPoint[]
}
/** How far the route got during an outage (#343). */
export interface InternetBreak {
  kind: 'noRoute' | 'first' | 'hop' | 'normal'
  hop?: number
  ip?: string
  usual?: number
}
export interface InternetOutage {
  startedAt: number
  endedAt?: number
  break?: InternetBreak
}
export interface InternetHealth {
  settings: { enabled: boolean; targets: string[] }
  hasAgent: boolean
  report: {
    lastAt?: number
    down: boolean
    neverUp: boolean
    targets: InternetTarget[]
    outages: InternetOutage[]
    downtimeS: number
    step: number
  }
}

export type InternetState = 'off' | 'noAgent' | 'waiting' | 'filtered' | 'stale' | 'down' | 'up'

/** Past this without a round nobody is measuring any more. */
const STALE_MS = 25 * 60 * 1000

export function internetState(h: InternetHealth, now = Date.now()): InternetState {
  if (!h.settings.enabled) return 'off'
  if (!h.report.lastAt) return h.hasAgent ? 'waiting' : 'noAgent'
  if (now - h.report.lastAt > STALE_MS) return 'stale'
  if (h.report.neverUp) return 'filtered'
  return h.report.down ? 'down' : 'up'
}

/** One row per bucket with a column per target. A bucket in which a target
 *  never answered, or was not measured, leaves its line broken there. */
export function chartRows(targets: InternetTarget[], stepS: number): Record<string, number | null>[] {
  const step = Math.max(stepS, 60) * 1000
  const rows = new Map<number, Record<string, number | null>>()
  targets.forEach((t, i) => {
    for (const p of t.points) {
      const key = Math.floor(p.ts / step)
      const row = rows.get(key) ?? { ts: key * step }
      row[`t${i}`] = p.latencyMs ?? null
      rows.set(key, row)
    }
  })
  const out = [...rows.entries()].sort((a, b) => a[0] - b[0])
  return out.flatMap(([key, row], i) => {
    const gap = i > 0 && key - out[i - 1]![0] > 3
    return gap ? [{ ts: (out[i - 1]![0] + 1) * step, ...Object.fromEntries(targets.map((_, n) => [`t${n}`, null])) }, row] : [row]
  })
}

/** Made-up but stable history for the demo, with two outages in the last day. */
export function demoInternetHealth(hours: number, now = Date.now()): InternetHealth {
  const n = 240
  const span = hours * 3600_000
  const recent: (InternetOutage & { endedAt: number })[] = [
    { startedAt: now - 6.2 * 3600_000, endedAt: now - 6.2 * 3600_000 + 14 * 60_000, break: { kind: 'hop', hop: 2, ip: '10.20.0.1', usual: 7 } },
    { startedAt: now - 19.5 * 3600_000, endedAt: now - 19.5 * 3600_000 + 3 * 60_000, break: { kind: 'first', usual: 7 } },
    { startedAt: now - 101 * 3600_000, endedAt: now - 101 * 3600_000 + 47 * 60_000, break: { kind: 'noRoute' } },
  ]
  const outages = recent.filter((o) => o.endedAt > now - span)
  const downtimeS = outages.reduce((s, o) => s + (o.endedAt - o.startedAt) / 1000, 0)
  const target = (name: string, base: number, seed: number): InternetTarget => ({
    target: name,
    latencyMs: base + 0.4,
    lossPct: (downtimeS * 100_000) / span,
    points: Array.from({ length: n }, (_, i) => {
      const ts = now - (n - 1 - i) * (span / n)
      if (outages.some((o) => ts + span / n > o.startedAt && ts < o.endedAt)) return { ts, lossPct: 100 }
      const v = base + Math.sin(i / 13 + seed) * 1.3 + Math.sin(i * 1.7 + seed) * 0.7 + (i % 53 === seed ? 9 : 0)
      return { ts, latencyMs: v, lossPct: 0 }
    }),
  })
  return {
    settings: { enabled: true, targets: ['1.1.1.1', '9.9.9.9'] },
    hasAgent: true,
    report: {
      lastAt: now, down: false, neverUp: false, outages, step: span / n / 1000,
      targets: [target('1.1.1.1', 8, 7), target('9.9.9.9', 13, 21)],
      downtimeS,
    },
  }
}
