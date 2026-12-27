/**
 * Resumen traducido de "actualizar todos" (#2494).
 *
 * `POST /api/agents/upgrade-all` devuelve una frase ya redactada por el
 * servidor, en castellano, y el panel la pintaba tal cual. Como el idioma por
 * defecto es el inglés y los catálogos son diez, esa frase la leía en castellano
 * todo el mundo, y es el ÚNICO texto de resultado que tiene ese botón.
 *
 * Peor que el idioma: decía lo mismo pasara lo que pasara. Medido en el
 * servidor con un agente en cada caso:
 *
 *     al día          message="upgrade enviado a 0 de 1 agentes"
 *     nunca reportó   message="upgrade enviado a 0 de 1 agentes"
 *
 * Byte por byte la misma frase para "no había nada que hacer" y para "la única
 * unidad que tienes se ha quedado fuera", porque `not_connected` y
 * `up_to_date` eran los dos únicos desenlaces sin cláusula propia (#2463 puso
 * la de `insecure_transport` y dejó estos dos). El motivo sí venía en la
 * respuesta, por slug; lo que no llegaba a la pantalla.
 *
 * Así que el resumen se compone aquí, con los estados que ya vienen, igual que
 * las alertas se traducen por clave desde #671. La frase del servidor se
 * conserva como respaldo: un servidor viejo (o un desenlace que este panel
 * todavía no conozca) sigue enseñando lo que mandó, que es más honesto que
 * inventarse un recuento.
 */
import type { TFunction } from 'i18next'

/** Los ocho desenlaces que produce `handleAgentsUpgradeAll`. */
export type UpgradeAllStatus =
  | 'sent'
  | 'queued'
  | 'not_connected'
  | 'up_to_date'
  | 'insecure_transport'
  | 'not_openwrt'
  | 'reinstalled'
  | 'reinstall_failed'

export type UpgradeAllItem = { slug: string; status: string }

export type UpgradeAllResult = {
  sent: number
  total: number
  message: string
  agents: UpgradeAllItem[]
}

/** Recuento por desenlace, con `unknown` para lo que este panel no conozca. */
export type UpgradeAllCounts = Record<UpgradeAllStatus, number> & { unknown: number }

const KNOWN: UpgradeAllStatus[] = [
  'sent',
  'queued',
  'not_connected',
  'up_to_date',
  'insecure_transport',
  'not_openwrt',
  'reinstalled',
  'reinstall_failed',
]

export function countUpgradeAll(agents: UpgradeAllItem[]): UpgradeAllCounts {
  const counts = Object.fromEntries(KNOWN.map((k) => [k, 0])) as UpgradeAllCounts
  counts.unknown = 0
  for (const a of agents) {
    if ((KNOWN as string[]).includes(a.status)) counts[a.status as UpgradeAllStatus]++
    else counts.unknown++
  }
  return counts
}

/** Cláusulas en el orden en que se leen: primero lo que se hizo, después lo
 *  que se quedó fuera y por qué. `up_to_date` no lleva cláusula: una flota al
 *  día se dice entera con su propia frase, y mezclada con envíos reales no
 *  aporta (lo que importa es a cuántos se mandó). */
const CLAUSES: { status: UpgradeAllStatus; key: string }[] = [
  { status: 'reinstalled', key: 'routers.upgradeAllReinstalled' },
  { status: 'reinstall_failed', key: 'routers.upgradeAllSshFailed' },
  { status: 'queued', key: 'routers.upgradeAllQueued' },
  { status: 'not_connected', key: 'routers.upgradeAllNotConnected' },
  { status: 'insecure_transport', key: 'routers.upgradeAllInsecure' },
  { status: 'not_openwrt', key: 'routers.upgradeAllExternal' },
]

/**
 * Frase que lee el operador tras pulsar "actualizar todos".
 *
 * Devuelve `null` cuando la respuesta trae un desenlace que este panel no
 * conoce: ahí manda el texto del servidor, porque un recuento que ignora
 * unidades es justo el defecto que esto viene a arreglar.
 */
export function summarizeUpgradeAll(result: UpgradeAllResult, t: TFunction): string | null {
  const counts = countUpgradeAll(result.agents)
  if (counts.unknown > 0) return null
  const total = result.agents.length
  // Flota entera al día: decirlo. "Enviado a 0 de 3" es un cero que se lee
  // como un fallo cuando no ha fallado nada.
  if (total > 0 && counts.up_to_date === total) {
    return t('routers.upgradeAllUpToDate', { count: total })
  }
  const parts = [t('routers.upgradeAllSent', { sent: counts.sent, count: total })]
  for (const { status, key } of CLAUSES) {
    if (counts[status] > 0) parts.push(t(key, { count: counts[status] }))
  }
  return parts.join(', ')
}
