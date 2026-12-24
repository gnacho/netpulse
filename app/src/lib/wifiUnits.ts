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

/**
 * Orden de las unidades en los selectores: el gateway primero y el resto por
 * nombre.
 *
 * #2517: el comparador anterior era `(a es Principal ? -1 : 1) || nombre`. La
 * primera parte nunca vale 0, así que el nombre no llegaba a compararse y el
 * comparador ni siquiera era consistente: con 50-100 APs la lista salía en un
 * orden sin criterio. `numeric` pone "AP-2" antes de "AP-10" y `base` no
 * distingue mayúsculas, que es lo que se espera al buscar un AP con la vista.
 */
export function compareUnits(
  a: Pick<Router, 'roleBadge' | 'name'>,
  b: Pick<Router, 'roleBadge' | 'name'>,
): number {
  const gw = Number(b.roleBadge === 'Principal') - Number(a.roleBadge === 'Principal')
  return gw || a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' })
}
