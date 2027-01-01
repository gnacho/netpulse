import assert from 'node:assert/strict'
import test from 'node:test'
import { computeRackProblems } from './rackProblems.ts'
import type { RackProblemDTO } from './rackApi.ts'

const MAC = 'AA:BB:CC:00:00:01'
const mounts = [{ id: 'a', device_mac: MAC }, { id: 'b' }]
const run = (over: Partial<Parameters<typeof computeRackProblems>[0]>) =>
  computeRackProblems({
    server: [],
    mounts,
    cables: [],
    movedMountIds: new Set(),
    profiles: new Map(),
    liveByMac: new Map(),
    ...over,
  }).map((p) => p.kind)

test('server entries clear as the user fixes them, before saving', () => {
  const overlap: RackProblemDTO = { kind: 'mount_overlap', mount_id: 'a', other_mount_id: 'b' }
  assert.deepEqual(run({ server: [overlap] }), ['mount_overlap'])
  assert.deepEqual(run({ server: [overlap], movedMountIds: new Set(['b']) }), [])
  assert.deepEqual(run({ server: [overlap], mounts: mounts.slice(0, 1) }), [])

  const cable: RackProblemDTO = { kind: 'cable_missing_port', cable_id: 'c1', mount_id: 'a', port: 'x' }
  assert.deepEqual(run({ server: [cable], cables: [{ id: 'c1', from_mount: 'a', to_mount: 'b' }] }), ['cable_missing_port'])
  assert.deepEqual(run({ server: [cable] }), [])

  const link: RackProblemDTO = { kind: 'link_undeclared', mount_id: 'a', other_mount_id: 'b' }
  assert.deepEqual(run({ server: [link] }), ['link_undeclared'])
  assert.deepEqual(run({ server: [link], cables: [{ id: 'new', from_mount: 'b', to_mount: 'a' }] }), [])
})

test('compares the stored ports with the live ones only when both are known', () => {
  const profiles = new Map([[MAC, { ports: [{ id: 'lan1' }, { id: 'br-lan' }] }]])
  assert.deepEqual(run({ profiles }), [])
  assert.deepEqual(run({ liveByMac: new Map([[MAC, ['lan1']]]) }), [])
  assert.deepEqual(run({ profiles, liveByMac: new Map([[MAC, ['lan1', 'lan2']]]) }), ['ports_gone', 'ports_new'])
  assert.deepEqual(run({ profiles, liveByMac: new Map([[MAC, ['br-lan', 'lan1']]]) }), [])
})
