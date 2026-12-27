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
/** Same codes as the agent (#2576). */
export type DnsFailure = 'timeout' | 'servfail' | 'refused' | 'other'
export interface InternetResolver {
  resolver: string
  latencyMs?: number
  failPct: number
  failures?: Partial<Record<DnsFailure, number>>
  points: { ts: number; latencyMs?: number }[]
}
export interface InternetHealth {
  settings: { enabled: boolean; targets: string[]; dnsEnabled: boolean; resolvers: string[] }
  hasAgent: boolean
  report: {
    lastAt?: number
    down: boolean
    neverUp: boolean
    targets: InternetTarget[]
    outages: InternetOutage[]
    downtimeS: number
    step: number
    dns?: InternetResolver[]
    /** The ping answers and no resolver does. It is not an outage. */
    dnsDown?: boolean
  }
}

export type InternetState = 'off' | 'noAgent' | 'waiting' | 'filtered' | 'stale' | 'down' | 'dns' | 'up'

/** Past this without a round nobody is measuring any more. */
const STALE_MS = 25 * 60 * 1000

export function internetState(h: InternetHealth, now = Date.now()): InternetState {
  if (!h.settings.enabled) return 'off'
  if (!h.report.lastAt) return h.hasAgent ? 'waiting' : 'noAgent'
  if (now - h.report.lastAt > STALE_MS) return 'stale'
  if (h.report.neverUp) return 'filtered'
  if (h.report.down) return 'down'
  return h.report.dnsDown ? 'dns' : 'up'
}

/** One row per bucket with a column per target (t0, t1...) and per resolver
 *  (d0, d1). A bucket in which one never answered, or was not measured, leaves
 *  its line broken there. */
export function chartRows(
  targets: InternetTarget[], stepS: number, resolvers: InternetResolver[] = [],
): Record<string, number | null>[] {
  const step = Math.max(stepS, 60) * 1000
  const rows = new Map<number, Record<string, number | null>>()
  const columns = [
    ...targets.map((t, i) => ({ id: `t${i}`, points: t.points })),
    ...resolvers.map((r, i) => ({ id: `d${i}`, points: r.points })),
  ]
  for (const { id, points } of columns) {
    for (const p of points) {
      const key = Math.floor(p.ts / step)
      const row = rows.get(key) ?? { ts: key * step }
      row[id] = p.latencyMs ?? null
      rows.set(key, row)
    }
  }
  const out = [...rows.entries()].sort((a, b) => a[0] - b[0])
  return out.flatMap(([key, row], i) => {
    const gap = i > 0 && key - out[i - 1]![0] > 3
    return gap ? [{ ts: (out[i - 1]![0] + 1) * step, ...Object.fromEntries(columns.map((c) => [c.id, null])) }, row] : [row]
  })
}

/** Made-up but stable history for the demo, with two outages in the last day
 *  and a while in which the line worked and one resolver did not. */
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
  const resolver = (name: string, base: number, seed: number, badFrom: number, badTo: number): InternetResolver => {
    const points = Array.from({ length: n }, (_, i) => {
      const ts = now - (n - 1 - i) * (span / n)
      const off = outages.some((o) => ts + span / n > o.startedAt && ts < o.endedAt)
      if (off || (ts > now - badFrom * 3600_000 && ts < now - badTo * 3600_000)) return { ts }
      return { ts, latencyMs: base + Math.sin(i / 9 + seed) * base * 0.15 + (i % 47 === seed ? base : 0) }
    })
    const failed = points.filter((p) => p.latencyMs === undefined).length
    return {
      resolver: name, latencyMs: base, failPct: (failed * 100) / n, points,
      failures: failed > 0 ? { timeout: failed } : undefined,
    }
  }
  return {
    settings: { enabled: true, targets: ['1.1.1.1', '9.9.9.9'], dnsEnabled: true, resolvers: ['192.168.1.1', '9.9.9.9'] },
    hasAgent: true,
    report: {
      lastAt: now, down: false, neverUp: false, outages, step: span / n / 1000,
      targets: [target('1.1.1.1', 8, 7), target('9.9.9.9', 13, 21)],
      downtimeS, dnsDown: false,
      dns: [resolver('192.168.1.1', 3, 5, 12.5, 11), resolver('9.9.9.9', 17, 11, 0, 0)],
    },
  }
}
