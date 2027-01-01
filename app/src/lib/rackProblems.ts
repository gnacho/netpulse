/** #2592: entradas del panel de problemas del rack.
 *
 * El servidor detecta lo que depende de lo guardado y de la detección
 * (geometría, cables, enlaces). Aquí se añade lo que solo sabe el cliente, que
 * es qué bocas informa hoy cada unidad, y se quitan las entradas que el
 * usuario ya ha resuelto en el canvas aunque todavía no haya guardado.
 */
import type { CableDTO, MountDTO, RackProblemDTO } from './rackApi'

export type RackProblemKind = RackProblemDTO['kind'] | 'ports_gone' | 'ports_new'

export interface RackProblem {
  key: string
  kind: RackProblemKind
  mountId?: string
  otherMountId?: string
  cableId?: string
  port?: string
  ports?: string[]
}

export function computeRackProblems(input: {
  server: RackProblemDTO[]
  mounts: Pick<MountDTO, 'id' | 'device_mac'>[]
  cables: Pick<CableDTO, 'id' | 'from_mount' | 'to_mount'>[]
  /** montajes movidos sin guardar: su solape ya no es el que vio el servidor */
  movedMountIds: ReadonlySet<string>
  profiles: ReadonlyMap<string, { ports: { id: string }[] }>
  liveByMac: ReadonlyMap<string, string[]>
}): RackProblem[] {
  const mountIds = new Set(input.mounts.map((m) => m.id))
  const cableIds = new Set(input.cables.map((c) => c.id))
  const out: RackProblem[] = []

  for (const p of input.server) {
    if (p.cable_id && !cableIds.has(p.cable_id)) continue
    const ends = [p.mount_id, p.other_mount_id].filter((id): id is string => !!id)
    if (ends.some((id) => !mountIds.has(id))) continue
    const geometry = p.kind === 'mount_overlap' || p.kind === 'mount_out_of_rack'
    if (geometry && ends.some((id) => input.movedMountIds.has(id))) continue
    if (
      p.kind === 'link_undeclared' &&
      input.cables.some((c) => ends.includes(c.from_mount) && ends.includes(c.to_mount))
    ) {
      continue
    }
    out.push({
      key: [p.kind, p.cable_id, p.mount_id, p.other_mount_id, p.port].join('|'),
      kind: p.kind,
      mountId: p.mount_id,
      otherMountId: p.other_mount_id,
      cableId: p.cable_id,
      port: p.port,
    })
  }

  for (const m of input.mounts) {
    const mac = m.device_mac?.toUpperCase()
    if (!mac) continue
    const stored = input.profiles.get(mac)?.ports.map((p) => p.id) ?? []
    const live = input.liveByMac.get(mac) ?? []
    // Sin perfil o sin sondeo no hay nada que comparar.
    if (stored.length === 0 || live.length === 0) continue
    const gone = stored.filter((id) => !live.includes(id))
    const added = live.filter((id) => !stored.includes(id))
    if (gone.length > 0) out.push({ key: `ports_gone|${m.id}`, kind: 'ports_gone', mountId: m.id, ports: gone })
    if (added.length > 0) out.push({ key: `ports_new|${m.id}`, kind: 'ports_new', mountId: m.id, ports: added })
  }
  return out
}
