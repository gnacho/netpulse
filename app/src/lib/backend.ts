/**
 * NetPulse - sonda del backend (`GET /api/health`).
 *
 * El modo demo (dataset simulado local) SOLO se activa cuando la respuesta
 * prueba que no hay API en vivo:
 * - 200 con content-type NO JSON (fallback SPA de la preview estática) → demo
 * - 200 JSON con `mode: "demo"` → demo
 * - 200 JSON con `mode: "live"` → live
 * El timeout es holgado a proposito: en un enlace de 3-5 s una sonda corta
 * convertiria un servidor vivo en "inalcanzable" para siempre.
 * Cualquier otra cosa (timeout, error de red, 5xx, respuesta rara) es
 * `unreachable`: no es demo. Nunca se mockea con un servidor vivo.
 */
export type BackendMode = 'live' | 'demo' | 'unreachable'

/**
 * Resultado crudo de la sonda. `static` (SPA sin backend, HTML 200) se pliega
 * en `demo` para el modo de la app, pero el login lo distingue: en estático
 * redirige a `/`, mientras que en `mode: "demo"` muestra el botón de demo.
 */
export type HealthProbe = 'live' | 'demo' | 'static' | 'unreachable'

/** Sonda cruda del backend: distingue el fallback SPA estático del modo demo. */
export async function probeHealthRaw(): Promise<HealthProbe> {
  try {
    const res = await fetch('/api/health', { signal: AbortSignal.timeout(10_000) })
    if (!res.ok) return 'unreachable'
    const contentType = res.headers.get('content-type') ?? ''
    if (!contentType.includes('application/json')) return 'static'
    const data = (await res.json()) as { mode?: string }
    if (data.mode === 'live') return 'live'
    if (data.mode === 'demo') return 'demo'
    // 200 JSON sin un `mode` reconocible: no sabemos si hay API en vivo.
    return 'unreachable'
  } catch {
    return 'unreachable'
  }
}

/** Sonda del backend para el modo de la app: pliega `static` dentro de `demo`. */
export async function probeHealth(): Promise<BackendMode> {
  const p = await probeHealthRaw()
  return p === 'static' ? 'demo' : p
}
