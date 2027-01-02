// integrationsApi.ts - wire types and calls for the external router pushers
// ("integrations") admin API. Mirrors rackApi.ts (req<T> + json helpers) but
// the error envelope here carries a machine code in `error` plus an optional
// human `message`, so ApiError keeps both for the i18n code -> key mapping.

export interface Integration {
  slug: string
  vendor: string
  /** local: managed child on the server host. ssh: installed in the router.
   *  node: installed by the operator on the monitored host (#2272). */
  mode: 'local' | 'ssh' | 'node'
  host: string
  username: string
  version: string
  /** Published version to update to (#2668). Absent when up to date. */
  updateAvailable?: string
  arch: string
  intervalS: number
  enabled: boolean
  state: string
  lastError: string
  /** Código estable del motivo offline (#1718): vacío si empuja o está pausada. */
  offlineReason?: string
  /** Último fallo de poll del pusher, en crudo (#2039). */
  pollError?: string
  lastStartMs: number
  lastPushMs: number
  fresh: boolean
}

/** A pusher that feeds the fleet without an integration record (#1743). */
export interface UnmanagedIntegration {
  slug: string
  kind: string
  version?: string
  intervalS?: number
  lastPushMs: number
  fresh: boolean
}

export interface IntegrationListResponse {
  integrations: Integration[]
  /** Pushers installed by hand: they push, but the app cannot manage them. */
  unmanaged?: UnmanagedIntegration[]
}

export interface Vendor {
  id: string
  /** local: the server runs it. ssh: installed in the router. node: the
   *  operator installs it on the monitored host (#2272). */
  mode: 'local' | 'ssh' | 'node'
  arches: string[]
  tagPrefix: string
  description: string
}

/** Catalog served by GET /api/integrations/vendors (#1697). */
export interface VendorsResponse {
  vendors: Vendor[]
  /** Unix ms of the last successful fetch, 0 when only the seed was served. */
  lastRefreshedAt?: number
}

export interface CreateIntegrationInput {
  slug: string
  vendor: string
  /** Row label. Mode "node" pushers use it only as a display name (optional). */
  host: string
  /** Credentials of the device. Empty for mode "node", which runs on the
   *  monitored host and is configured there. */
  username: string
  password: string
  intervalS: number
  arch?: string
}

/** Editable fields of an existing integration. Omitted fields are left as they are. */
export interface EditIntegrationInput {
  host?: string
  username?: string
  password?: string
  intervalS?: number
}

/** Error carrying the backend machine code plus a human-readable message. */
export class ApiError extends Error {
  code?: string
  constructor(message: string, code?: string) {
    super(message)
    this.name = 'ApiError'
    this.code = code
  }
}

async function req<T>(input: string, init?: RequestInit): Promise<T> {
  const res = await fetch(input, init)
  if (!res.ok) {
    let code: string | undefined
    let msg = `HTTP ${res.status}`
    try {
      const body = (await res.json()) as { error?: string; message?: string }
      if (body?.error) code = body.error
      if (body?.message) msg = body.message
      else if (body?.error) msg = body.error
    } catch {
      /* default message */
    }
    throw new ApiError(msg, code)
  }
  if (res.status === 204) return undefined as T
  return res.json() as Promise<T>
}

const json = (method: string, body: unknown): RequestInit => ({
  method,
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify(body),
})

export function fetchVendors(): Promise<VendorsResponse> {
  return req<VendorsResponse>('/api/integrations/vendors')
}

/** Forces the vendor catalog discovery (admin). Returns the refreshed catalog. */
export function refreshVendors(): Promise<VendorsResponse> {
  return req<VendorsResponse>('/api/integrations/vendors/refresh', { method: 'POST' })
}

export function fetchIntegrations(): Promise<IntegrationListResponse> {
  return req<IntegrationListResponse>('/api/integrations')
}

export function createIntegration(
  input: CreateIntegrationInput,
): Promise<{ integration: Integration; token: string; env?: Record<string, string> }> {
  return req<{ integration: Integration; token: string; env?: Record<string, string> }>(
    '/api/integrations',
    json('POST', input),
  )
}

export function startIntegration(slug: string): Promise<{ integration: Integration }> {
  return req<{ integration: Integration }>(`/api/integrations/${encodeURIComponent(slug)}/start`, {
    method: 'POST',
  })
}

export function stopIntegration(slug: string): Promise<{ integration: Integration }> {
  return req<{ integration: Integration }>(`/api/integrations/${encodeURIComponent(slug)}/stop`, {
    method: 'POST',
  })
}

export function updateIntegration(slug: string): Promise<{ integration: Integration }> {
  return req<{ integration: Integration }>(`/api/integrations/${encodeURIComponent(slug)}/update`, {
    method: 'POST',
  })
}

export function editIntegration(
  slug: string,
  input: EditIntegrationInput,
): Promise<{ integration: Integration }> {
  return req<{ integration: Integration }>(
    `/api/integrations/${encodeURIComponent(slug)}`,
    json('PUT', input),
  )
}

export function checkIntegration(slug: string): Promise<{ integration: Integration; running: boolean }> {
  return req<{ integration: Integration; running: boolean }>(
    `/api/integrations/${encodeURIComponent(slug)}/check`,
    { method: 'POST' },
  )
}

export function deleteIntegration(slug: string): Promise<void> {
  return req<void>(`/api/integrations/${encodeURIComponent(slug)}`, { method: 'DELETE' })
}
