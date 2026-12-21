import type { Router } from '@/data/types'

/** Lo mínimo para nombrar una unidad; `Router` lo cumple. */
export type NamedUnit = Pick<Router, 'id' | 'name'>

/**
 * Nombre de la unidad que suprime una alerta (#2484).
 *
 * `AlertEvent.suppressedBy` lleva el routerId, que es un slug, así que la nota
 * del feed decía "suprimida por fam-gw" mientras el resto de la página llamaba
 * a esa misma unidad "Familia". Se notó al salir #2482: antes la supresión solo
 * saltaba con el gateway de casa caído, un suceso raro y evidente; ahora
 * cualquier sitio que pierde su túnel genera una de estas notas por unidad.
 *
 * El id es el fallback a propósito, no un error: una alerta sobrevive en el
 * feed a la unidad que la provocó (se borra del inventario y el histórico
 * sigue ahí), y en ese caso un slug es menos útil que un nombre pero mucho más
 * útil que un hueco en blanco.
 */
export function suppressorName(units: readonly NamedUnit[], routerId: string): string {
  const id = routerId.trim()
  if (!id) return ''
  const name = units.find((u) => u.id === id)?.name?.trim()
  return name ? name : id
}
