// rackApi.ts - tipos del wire (snake_case, espejo del contrato Go) y
// llamadas al API del rack canvas.

export interface RackDTO {
  id: string
  name: string
  u_height: number
  width_standard: string
  numbering: string
  style: string
  location?: string
  position_x: number
  position_y: number
}

export interface MountDTO {
  id: string
  rack_id: string
  device_mac?: string
  faceplate_id: string
  u_start: number
  u_height: number
  col_start: number
  col_span: number
  label?: string
  status_pin: string
  port_visibility: string
}

export interface CableDTO {
  id: string
  from_mount: string
  from_port: string
  to_mount: string
  to_port: string
  type: string
  label?: string
  properties?: string
  origin: string
  created_at: number
}

export type RackPortKindWire = 'rj45' | 'sfp' | 'sfp+'

export interface ProfilePortDTO {
  id: string
  kind: RackPortKindWire
  x: number
  y: number
  /** #1804: nombre legible de la boca; el id sigue siendo la clave. */
  label?: string
}

export interface ProfileDTO {
  mac: string
  faceplate_id: string
  u_height: number
  col_span: number
  color: string
  ports: ProfilePortDTO[]
}

/** #2592: problema detectado en el servidor (rack.FindProblems). */
export interface RackProblemDTO {
  kind:
    | 'mount_out_of_rack'
    | 'mount_overlap'
    | 'cable_missing_mount'
    | 'cable_missing_port'
    | 'cable_conflict'
    | 'cable_unconfirmed'
    | 'link_undeclared'
  mount_id?: string
  other_mount_id?: string
  cable_id?: string
  port?: string
}

export interface RackBundle {
  racks: RackDTO[]
  mounts: MountDTO[]
  cables: CableDTO[]
  profiles: ProfileDTO[]
  /** estado de auditoría por cable: confirmed | manual-only | detected */
  audit: Record<string, string>
  problems?: RackProblemDTO[]
}

async function req<T>(input: string, init?: RequestInit): Promise<T> {
  const res = await fetch(input, init)
  if (!res.ok) {
    let msg = `HTTP ${res.status}`
    try {
      const body = await res.json()
      if (body?.message) msg = body.message
    } catch {
      /* mensaje por defecto */
    }
    throw new Error(msg)
  }
  return res.json() as Promise<T>
}

const json = (method: string, body: unknown): RequestInit => ({
  method,
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify(body),
})

export function fetchRackBundle(): Promise<RackBundle> {
  return req<RackBundle>('/api/racks')
}

export function createRack(body: Partial<RackDTO>): Promise<RackDTO> {
  return req<RackDTO>('/api/racks', json('POST', body))
}

export function saveRack(rack: RackDTO): Promise<{ ok: boolean }> {
  return req<{ ok: boolean }>(`/api/racks/${rack.id}`, json('PUT', rack))
}

export function deleteRack(id: string): Promise<{ ok: boolean }> {
  return req<{ ok: boolean }>(`/api/racks/${id}`, { method: 'DELETE' })
}

export function saveLayout(body: { rack_id: string; upsert: MountDTO[]; delete: string[] }): Promise<{ ok: boolean }> {
  return req<{ ok: boolean }>('/api/racks/layout', json('PUT', body))
}

export function addCable(body: Partial<CableDTO>): Promise<CableDTO> {
  return req<CableDTO>('/api/racks/cables', json('POST', body))
}

export function deleteCable(id: string): Promise<{ ok: boolean }> {
  return req<{ ok: boolean }>(`/api/racks/cables/${id}`, { method: 'DELETE' })
}

export function upsertProfile(mac: string, body: Omit<ProfileDTO, 'mac'>): Promise<ProfileDTO> {
  return req<ProfileDTO>(`/api/racks/profiles/${encodeURIComponent(mac)}`, json('PUT', body))
}

export interface ImportResultDTO {
  hints: number
  created: number
  skipped: number
  noFreePort: number
}

/** #1186: unidad designada como central del auto-cableado ("" = sin designar). */
export function fetchUplinkUnit(): Promise<{ id: string }> {
  return req<{ id: string }>('/api/racks/uplink-unit')
}

export function setUplinkUnit(id: string): Promise<{ id: string }> {
  if (id === '') {
    return req<{ id: string }>('/api/racks/uplink-unit', { method: 'DELETE' })
  }
  return req<{ id: string }>('/api/racks/uplink-unit', json('PUT', { id }))
}

export function importCables(): Promise<ImportResultDTO> {
  return req<ImportResultDTO>('/api/racks/import-cables', { method: 'POST' })
}

// #2590: documento portable del canvas (mismo contrato que /api/racks/export).
export interface TransferCounts {
  created: number
  updated: number
  deleted: number
}

export interface RackImportReport {
  mode: 'merge' | 'replace'
  dry_run: boolean
  racks: TransferCounts
  mounts: TransferCounts
  cables: TransferCounts
  profiles: TransferCounts
  /** nombre del backup previo escrito en el servidor (solo import real) */
  backup?: string
}

export function exportRackFile(redact: boolean): Promise<unknown> {
  return req<unknown>(redact ? '/api/racks/export?redact=1' : '/api/racks/export')
}

export function importRackFile(
  doc: unknown,
  mode: 'merge' | 'replace',
  dryRun: boolean,
): Promise<RackImportReport> {
  const q = new URLSearchParams({ mode, dry_run: dryRun ? '1' : '0' })
  return req<RackImportReport>(`/api/racks/import?${q.toString()}`, json('POST', doc))
}

// #2591: elevacion del rack (o de todos) como SVG autocontenido.
export interface RackElevationOpts {
  rack?: string
  theme: 'dark' | 'light'
  redact: boolean
  labels: boolean
}

export async function fetchRackElevation(opts: RackElevationOpts): Promise<string> {
  const q = new URLSearchParams({
    theme: opts.theme,
    redact: opts.redact ? '1' : '0',
    labels: opts.labels ? '1' : '0',
  })
  if (opts.rack) q.set('rack', opts.rack)
  const res = await fetch(`/api/racks/elevation.svg?${q.toString()}`)
  if (!res.ok) {
    let msg = `HTTP ${res.status}`
    try {
      const body = await res.json()
      if (body?.message) msg = body.message
    } catch {
      /* mensaje por defecto */
    }
    throw new Error(msg)
  }
  return res.text()
}
