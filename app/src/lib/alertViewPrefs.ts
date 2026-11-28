/**
 * #2217: una sola preferencia de vista "solo no leídas" para el registro de
 * alertas (`/alerts`) y la tarjeta del Resumen. Antes cada vista guardaba su
 * clave y su default: la tarjeta arrancaba mostrando el feed completo (leídas
 * incluidas) y la página, filtrada.
 *
 * Default: activada. Quien no tiene preferencia guardada no ve leídas.
 */

export const UNREAD_ONLY_KEY = 'netpulse-alerts-onlyUnread'

/** Clave de la tarjeta del Resumen anterior a #2217: se migra al leerla. */
const LEGACY_RECENT_UNREAD_ONLY_KEY = 'netpulse-recentalerts-unread-only'

/** Valores guardados aceptados: '1' activo, '0' desactivado. */
function storedBoolean(raw: string | null): boolean | null {
  if (raw === '1') return true
  if (raw === '0') return false
  return null
}

export function readUnreadOnly(): boolean {
  try {
    const current = storedBoolean(localStorage.getItem(UNREAD_ONLY_KEY))
    if (current !== null) return current
    // Migración: la preferencia antigua de la tarjeta pasa a la clave común.
    const legacy = storedBoolean(localStorage.getItem(LEGACY_RECENT_UNREAD_ONLY_KEY))
    if (legacy !== null) {
      localStorage.setItem(UNREAD_ONLY_KEY, legacy ? '1' : '0')
      localStorage.removeItem(LEGACY_RECENT_UNREAD_ONLY_KEY)
      return legacy
    }
  } catch {
    /* modo privado: se aplica el default */
  }
  return true
}

export function writeUnreadOnly(value: boolean): void {
  try {
    localStorage.setItem(UNREAD_ONLY_KEY, value ? '1' : '0')
  } catch {
    /* modo privado */
  }
}
