import assert from 'node:assert/strict'
import { test } from 'node:test'
import { chartRows, demoInternetHealth, internetState } from './internetHealth.ts'

const now = 1_800_000_000_000
const base = demoInternetHealth(24, now)
const withReport = (r: Partial<typeof base.report>) => ({ ...base, report: { ...base.report, ...r } })
test('internetState tells apart no data, no answer and an outage', () => {
  assert.equal(internetState(base, now), 'up')
  assert.equal(internetState(withReport({ down: true }), now), 'down')
  assert.equal(internetState(withReport({ neverUp: true }), now), 'filtered')
  assert.equal(internetState(withReport({ lastAt: now - 3600_000, down: true }), now), 'stale')
  assert.equal(internetState(withReport({ lastAt: undefined }), now), 'waiting')
  assert.equal(internetState({ ...withReport({ lastAt: undefined }), hasAgent: false }, now), 'noAgent')
  assert.equal(internetState({ ...base, settings: { ...base.settings, enabled: false } }, now), 'off')
})

test('a DNS failure has its own state and never hides an outage', () => {
  assert.equal(internetState(withReport({ dnsDown: true }), now), 'dns')
  assert.equal(internetState(withReport({ dnsDown: true, down: true }), now), 'down')
  assert.equal(internetState(withReport({ dnsDown: true, neverUp: true }), now), 'filtered')
  assert.equal(internetState(withReport({ dnsDown: true, lastAt: now - 3600_000 }), now), 'stale')
  // A server from before the DNS probes.
  assert.equal(internetState(withReport({ dnsDown: undefined, dns: undefined }), now), 'up')
})

test('chartRows puts the resolvers next to the targets', () => {
  const rows = chartRows(
    [{ target: 'a', lossPct: 0, points: [{ ts: 60_000, latencyMs: 10, lossPct: 0 }, { ts: 1_200_000, latencyMs: 11, lossPct: 0 }] }],
    1,
    [{ resolver: 'r', failPct: 50, points: [{ ts: 60_000, latencyMs: 2 }, { ts: 1_200_000 }] }],
  )
  assert.deepEqual(rows, [
    { ts: 60_000, t0: 10, d0: 2 },
    { ts: 120_000, t0: null, d0: null },
    { ts: 1_200_000, t0: 11, d0: null },
  ])
})

test('chartRows joins the targets and breaks the line where nobody measured', () => {
  const p = (m: number, latencyMs?: number) => ({ ts: m * 60_000, latencyMs, lossPct: latencyMs === undefined ? 100 : 0 })
  const rows = chartRows(
    [
      { target: 'a', lossPct: 0, points: [p(1, 10), p(2), p(20, 11)] },
      { target: 'b', lossPct: 0, points: [p(1, 20), p(2, 21)] },
    ],
    1,
  )
  assert.deepEqual(rows, [
    { ts: 60_000, t0: 10, t1: 20 },
    { ts: 120_000, t0: null, t1: 21 },
    { ts: 180_000, t0: null, t1: null },
    { ts: 1_200_000, t0: 11 },
  ])
})
