import { useTranslation } from 'react-i18next'
import type { AgentInfo, AgentState } from '@/data/types'
import { StatusPill, type PillTone } from '@/components/StatusPill'
import { relTimeFromTs } from '@/i18n'
import { cn } from '@/lib/utils'

interface AgentBadgeProps {
  /** Agente del router; undefined/null → no se renderiza nada (demo, sin agentes) */
  agent: AgentInfo | undefined
  /**
   * Router configurado para funcionar solo con agente (sin SSH). Con esto hay
   * certeza: si `agent` es undefined y `agentOnly`, el agente NO está instalado
   * (rojo); sin agentOnly, simplemente no hay agente (nada que avisar).
   */
  agentOnly?: boolean
  /** Tipo de dispositivo ("openwrt"/"glinet"/"managed-switch"/"external"). */
  deviceType?: string
  className?: string
}

function isOpenWrtDevice(t?: string): boolean {
  if (!t) return true
  return t === 'glinet' || t === 'openwrt'
}

// Tono del pill por estado (#2267): online ok, pending/reconnecting warn,
// stale muted, rejected danger, never_seen muted.
const AGENT_STATE_TONE: Record<AgentState, PillTone> = {
  online: 'ok',
  pending: 'warn',
  reconnecting: 'warn',
  stale: 'muted',
  rejected: 'danger',
  never_seen: 'muted',
}

// El punto pulsa en estados vivos o que piden atención.
const AGENT_STATE_PULSE: Record<AgentState, boolean> = {
  online: true,
  pending: true,
  reconnecting: true,
  stale: false,
  rejected: true,
  never_seen: false,
}

/**
 * Badge "Agente" (Fase 3 piloto), con el estado por agente (#2267) cuando el
 * servidor lo envía:
 * - `state` presente → pill con el estado (online/pending/reconnecting/stale/
 *   rejected/never_seen) y tooltip con la hora (stateSince).
 * - sin `state` (servidor viejo) → comportamiento binario fresh/caído de antes.
 * - no instalado (agentOnly sin agente) → rojo, tooltip "reinstalar desde el
 *   detalle". Solo aplica a dispositivos OpenWrt: un managed-switch/external
 *   es un scraper, no un agente nativo.
 */
export function AgentBadge({ agent, agentOnly, deviceType, className }: AgentBadgeProps) {
  const { t } = useTranslation()
  const openWrt = isOpenWrtDevice(deviceType)
  if (!agent && !(openWrt && agentOnly)) return null
  if (!agent) {
    return (
      <span title={t('routers.agent.notInstalledTip')} className={cn('inline-flex', className)}>
        <StatusPill tone="danger" label={t('routers.agent.notInstalled')} pulse />
      </span>
    )
  }
  if (agent.state) {
    const stateLabel = t(`agents.state.${agent.state}`)
    // NetGrip conserva su etiqueta (identifica el agente embebido): el estado
    // va en el color y en el tooltip, no en el texto.
    const isNetgripState = agent.kind === 'netgrip'
    const label = isNetgripState ? t('routers.agent.netgripBadge') : stateLabel
    const full = isNetgripState ? `${label} · ${stateLabel}` : stateLabel
    const since = relTimeFromTs(agent.stateSince)
    const title = since ? t('agents.state.since', { state: full, time: since }) : full
    return (
      <span title={title} className={cn('inline-flex', className)}>
        <StatusPill tone={AGENT_STATE_TONE[agent.state]} label={label} pulse={AGENT_STATE_PULSE[agent.state]} />
      </span>
    )
  }
  const isNetgrip = agent.kind === 'netgrip'
  const title = agent.fresh
    ? agent.version
      ? isNetgrip
        ? t('routers.agent.netgripFreshTip', { version: agent.version })
        : t('routers.agent.freshTip', { version: agent.version })
      : t('routers.agent.freshTipUnknown')
    : t('routers.agent.staleTip')
  return (
    <span title={title} className={cn('inline-flex', className)}>
      <StatusPill
        tone={agent.fresh ? 'info' : 'danger'}
        label={agent.fresh ? (isNetgrip ? t('routers.agent.netgripBadge') : t('routers.agent.badge')) : t('routers.agent.stale')}
        pulse={!agent.fresh}
      />
    </span>
  )
}
