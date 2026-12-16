/**
 * NetPulse - enlace compartido de solo lectura (issue #2266).
 *
 * El token de share viaja en `#share=<token>` o `?share=` al abrir el enlace,
 * se guarda en sessionStorage y se limpia de la URL. Desde entonces todas las
 * peticiones same-origin a `/api/*` llevan `Authorization: Bearer <token>`.
 */
export const SHARE_STORAGE_KEY = 'netpulse-share'

export function getShareToken(): string | null {
  try {
    return sessionStorage.getItem(SHARE_STORAGE_KEY)
  } catch {
    return null
  }
}

export function hasShare(): boolean {
  const token = getShareToken()
  return token !== null && token !== ''
}

/** Borra el token de share (usado al salir de un enlace inválido). */
export function clearShare(): void {
  try {
    sessionStorage.removeItem(SHARE_STORAGE_KEY)
  } catch {
    /* storage no disponible: ignorar */
  }
}

/** Lee `#share=` o `?share=`, lo guarda en sessionStorage y limpia la URL. */
export function captureShareFromURL(): void {
  try {
    const url = new URL(window.location.href)
    let token = url.searchParams.get('share')
    if (!token && url.hash) {
      const m = /[#&?]share=([^&]+)/.exec(url.hash)
      if (m) token = m[1] ?? null
    }
    if (!token) return
    sessionStorage.setItem(SHARE_STORAGE_KEY, token)
    url.searchParams.delete('share')
    const cleanHash = url.hash
      .replace(/[#&?]share=[^&]+/, '')
      .replace(/^[#&?]+/, '')
    window.history.replaceState(
      null,
      '',
      url.pathname + url.search + (cleanHash ? `#${cleanHash}` : ''),
    )
  } catch {
    /* URL inválida o storage no disponible: no bloquea el arranque */
  }
}

/**
 * True solo para peticiones al API del MISMO origen. El Bearer de un enlace
 * compartido no puede viajar a un tercero: una URL absoluta a otro host se
 * rechaza aunque su path empiece por /api/.
 */
function isSameOriginApi(input: RequestInfo | URL): boolean {
  const raw = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
  if (!raw) return false
  try {
    const u = new URL(raw, window.location.href)
    return u.origin === window.location.origin && u.pathname.startsWith('/api/')
  } catch {
    return false
  }
}

/**
 * Canjea el enlace de un solo uso (#2266) por una sesion de solo lectura
 * (`shs_`), que sustituye al token en sessionStorage. Un enlace reutilizable
 * no se toca: sigue usandose como bearer directamente. Si el canje falla se
 * deja el token tal cual para que AuthGate muestre el enlace invalido.
 */
export async function prepareShareLink(): Promise<void> {
  const token = getShareToken()
  if (!token) return
  try {
    const res = await fetch('/api/share/redeem', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ token }),
    })
    if (!res.ok) return
    const data = (await res.json()) as { singleUse?: boolean; session?: string }
    if (data.singleUse && data.session) {
      sessionStorage.setItem(SHARE_STORAGE_KEY, data.session)
    }
  } catch {
    /* sin red: AuthGate decide con /api/auth/me */
  }
}

/**
 * Envuelve window.fetch para inyectar el Bearer de share en las peticiones
 * same-origin a /api/ cuando hay share activo. Un único punto de centralización
 * para DataProvider, las páginas (fetchJson) y AuthGate/Login. Lee el token en
 * cada llamada para que el cambio enlace -> sesion (single use) aplique sin
 * reinstalar el wrapper.
 */
export function installShareFetch(): void {
  if (!hasShare()) return
  const native = window.fetch.bind(window)
  window.fetch = (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const token = getShareToken()
    if (token && isSameOriginApi(input)) {
      const headers = new Headers(init?.headers)
      if (!headers.has('Authorization')) headers.set('Authorization', `Bearer ${token}`)
      return native(input, { ...init, headers })
    }
    return native(input, init)
  }
}

/** Alcance del enlace compartido (#2266 fase 2), tal como lo dice /api/auth/me. */
export interface ShareScope {
  kind: string
  id: string
}

const SCOPE_KEY = 'netpulse-share-scope'

export function setShareScope(kind: string, id: string): void {
  if (!kind) return
  sessionStorage.setItem(SCOPE_KEY, kind + ':' + id)
}

export function getShareScope(): ShareScope | null {
  const raw = sessionStorage.getItem(SCOPE_KEY)
  if (!raw) return null
  const i = raw.indexOf(':')
  if (i < 0) return { kind: raw, id: '' }
  return { kind: raw.slice(0, i), id: raw.slice(i + 1) }
}

export function isShareUnit(): boolean {
  return hasShare() && getShareScope()?.kind === 'unit' && (getShareScope()?.id ?? '') !== ''
}

/** Enlace compartido con alcance de sitio (#2266). */
export function isShareSite(): boolean {
  return hasShare() && getShareScope()?.kind === 'site' && (getShareScope()?.id ?? '') !== ''
}

/** Enlace compartido con alcance de un solo dispositivo (#2266). */
export function isShareDevice(): boolean {
  return hasShare() && getShareScope()?.kind === 'device' && (getShareScope()?.id ?? '') !== ''
}

/** Cualquiera de los alcances acotados: no pueden pedir /api/overview. */
export function isShareScoped(): boolean {
  return isShareUnit() || isShareSite() || isShareDevice()
}
