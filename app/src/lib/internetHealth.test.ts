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
  assert.equal(internetState({ ...base, settings: { enabled: false, targets: [] } }, now), 'off')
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
