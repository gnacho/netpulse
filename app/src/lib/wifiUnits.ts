import type { Router } from '@/data/types'

/**
 * Unidades que se ofrecen en los selectores de AP (Canales y el filtro de
 * eventos de Roaming).
 *
 * #2517: antes se filtraba por `bandSplit`, que es el recuento de clientes
 * online por banda, así que un AP sin estaciones desaparecía del selector y la
 * lista bailaba con los clientes (regresión de #1285). Manda `hasWifi`, que
 * sale de las radios del último sondeo; sin dato se da el beneficio de la
 * duda. Las pausadas (#1085) no aportan nada y quedan fuera.
 */
export function isWifiUnit(r: Pick<Router, 'disabled' | 'hasWifi'>): boolean {
  if (r.disabled) return false
  return r.hasWifi !== false
}
