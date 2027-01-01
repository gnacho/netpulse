import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useSearchParams } from 'react-router'
import { AnimatePresence, motion, useReducedMotion } from 'framer-motion'
import {
  AlertTriangle,
  ArrowRight,
  Check,
  CheckCheck,
  CheckCircle2,
  ChevronRight,
  CircleArrowUp,
  Clock,
  Globe,
  Info,
  Laptop,
  MoreVertical,
  OctagonX,
  Router,
  Server,
  Settings2,
  Shield,
  ShieldCheck,
  Signal,
  Smartphone,
  Tablet,
  Trash2,
  Users,
} from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { alertRelTime, relTime } from '@/i18n'
import { alertDescription, alertHint, alertTitle } from '@/lib/alerts-i18n'
import { suppressorName, type NamedUnit } from '@/lib/unitName'
import { snoozeLabel } from '@/lib/snooze'
import type { SnoozeWhen } from '@/lib/snooze'
import type { AlertCategory, AlertConfigLevel, AlertSeverity } from '@/data/types'
import { ALERT_CATEGORIES, isHiddenByLevel } from '@/data/alertConfig'
import { CountUp } from '@/components/CountUp'
import { EmptyState } from '@/components/EmptyState'
import { SegmentedControl } from '@/components/SegmentedControl'
import { SnoozeMenu } from '@/components/SnoozeMenu'
import { Switch } from '@/components/ui/switch'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { buildAlertFeed, buildLiveFeed, DAY_ORDER } from '@/data/alertFeed'
import type { FeedDay, FeedEvent, FeedSpark } from '@/data/alertFeed'
import { useNetPulse } from '@/data/DataProvider'
import { readUnreadOnly, writeUnreadOnly } from '@/lib/alertViewPrefs'
import { RulesManager } from '@/components/RulesManager'
import { AlertExceptions } from '@/components/AlertExceptions'
import { cn } from '@/lib/utils'

// ---------------------------------------------------------------------------
// Severidad (misma paleta que AlertItem, design.md §6)
// ---------------------------------------------------------------------------

const SEVERITY: Record<AlertSeverity, { icon: LucideIcon; tile: string; dot: string; stripe: string }> = {
  warn: { icon: AlertTriangle, tile: 'bg-warn/10 text-warn', dot: 'bg-warn', stripe: 'border-l-warn' },
  critical: { icon: OctagonX, tile: 'bg-danger/10 text-danger', dot: 'bg-danger', stripe: 'border-l-danger' },
  info: { icon: Info, tile: 'bg-info/10 text-info', dot: 'bg-info', stripe: 'border-l-info' },
  ok: { icon: CheckCircle2, tile: 'bg-ok/10 text-ok', dot: 'bg-ok', stripe: 'border-l-ok' },
}

const PEER_ICONS = { movil: Smartphone, portatil: Laptop, tablet: Tablet } as const

// FORK: the MAC an unknown-device alert can be identified by. Upstream (#827)
// sent the click straight to the identify dialog; here the click expands the
// alert, and this feeds its identify action and the row icon instead.
const intakeMacOf = (ev: FeedEvent) => (ev.type === 'unknown-device' ? ev.vars?.mac : undefined)

// ---------------------------------------------------------------------------
// Categorías (SPEC-ALERTAS §1): chips de filtro + configuración por nivel
// ---------------------------------------------------------------------------

const CATEGORY_META: Record<AlertCategory, { icon: LucideIcon; tile: string }> = {
  router: { icon: Router, tile: 'bg-warn/10 text-warn' },
  internet: { icon: Globe, tile: 'bg-info/10 text-info' },
  clients: { icon: Users, tile: 'bg-accent-soft text-accent' },
  signal: { icon: Signal, tile: 'bg-tunnel/10 text-tunnel' },
  vpn: { icon: Shield, tile: 'bg-tunnel/10 text-tunnel' },
  system: { icon: Server, tile: 'bg-ok/10 text-ok' },
}

const LEVEL_ORDER: readonly AlertConfigLevel[] = ['urgent', 'all', 'none']

// #1122/#2217: la preferencia de vista "solo no leídas" vive en
// `@/lib/alertViewPrefs`, compartida con la tarjeta del Resumen.

// ---------------------------------------------------------------------------
// Filtros
// ---------------------------------------------------------------------------

type SevFilter = 'todas' | 'avisos' | 'info' | 'resueltas'

const SEV_OPTIONS = [
  { value: 'todas', labelKey: 'alerts.sevAll' },
  { value: 'avisos', labelKey: 'alerts.sevWarnings' },
  { value: 'info', labelKey: 'alerts.sevInfo' },
  { value: 'resueltas', labelKey: 'alerts.sevResolved' },
] as const

const SEV_MATCH: Record<Exclude<SevFilter, 'todas'>, AlertSeverity> = {
  avisos: 'warn',
  info: 'info',
  resueltas: 'ok',
}

// ---------------------------------------------------------------------------
// Sparkline con línea de umbral (contexto expandible, alerts.md §④)
// ---------------------------------------------------------------------------

function ThresholdSpark({ spark, animateIn }: { spark: FeedSpark; animateIn: boolean }) {
  const W = 260
  const H = 64
  const pad = 6
  const values = spark.threshold !== undefined ? [...spark.data, spark.threshold] : spark.data
  const min = Math.min(...values)
  const max = Math.max(...values)
  const span = max - min || 1
  const x = (i: number) => pad + (i * (W - pad * 2)) / (spark.data.length - 1)
  const y = (v: number) => pad + (1 - (v - min) / span) * (H - pad * 2 - 10)
  const pts = spark.data.map((v, i) => `${x(i).toFixed(1)},${y(v).toFixed(1)}`).join(' ')

  return (
    <div>
      <div className="mb-2 flex items-baseline justify-between gap-3">
        <span className="text-caption font-semibold uppercase tracking-[0.06em] text-text-muted">{spark.label}</span>
        <span className="font-mono text-mono-sm text-text-primary">{spark.current}</span>
      </div>
      <svg viewBox={`0 0 ${W} ${H}`} className="h-16 w-full" role="img" aria-label={`${spark.label}: ${spark.current}`}>
        {spark.threshold !== undefined && (
          <>
            <line
              x1={pad}
              x2={W - pad}
              y1={y(spark.threshold)}
              y2={y(spark.threshold)}
              stroke="rgb(var(--warn))"
              strokeWidth="1"
              strokeDasharray="4 3"
              opacity="0.7"
            />
            <text
              x={W - pad}
              y={y(spark.threshold) - 3}
              textAnchor="end"
              className="fill-warn"
              fontSize="8"
              fontFamily="JetBrains Mono, monospace"
            >
              {spark.thresholdLabel}
            </text>
          </>
        )}
        <motion.polyline
          points={pts}
          fill="none"
          stroke={spark.color}
          strokeWidth="2"
          strokeLinecap="round"
          strokeLinejoin="round"
          initial={animateIn ? { pathLength: 0 } : false}
          animate={{ pathLength: 1 }}
          transition={{ duration: 0.5, ease: 'easeOut' }}
        />
      </svg>
    </div>
  )
}

// ---------------------------------------------------------------------------
// Panel de contexto expandible
// ---------------------------------------------------------------------------

function Fact({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-center justify-between gap-3 rounded-lg bg-surface px-3 py-2">
      <span className="text-caption text-text-muted">{label}</span>
      <span className="font-mono text-mono-sm text-text-primary">{value}</span>
    </div>
  )
}

function ContextPanel({
  ev,
  animateIn,
  onDismiss,
  onApproveImpostor,
}: {
  ev: FeedEvent
  animateIn: boolean
  onDismiss?: (id: string) => void
  onApproveImpostor?: (bssid: string) => void
}) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const c = ev.context
  const PeerIcon = c?.wg ? PEER_ICONS[c.wg.peerType] : null
  // Unknown device: the point of the alert is finding the thing, so the
  // panel lists where it is (IP, the box it hangs off, the port) and links
  // to it in the client list. The server only sends the facts it has.
  const v = ev.type === 'unknown-device' ? (ev.vars ?? {}) : {}
  const locate: { label: string; value: string }[] = []
  if (v.ip) locate.push({ label: 'IP', value: v.ip })
  if (v.mac) locate.push({ label: 'MAC', value: v.mac })
  if (v.where) locate.push({ label: t('alerts.connectedTo'), value: v.where })
  if (v.port) locate.push({ label: t('alerts.port'), value: v.port })
  if (v.band) locate.push({ label: t('devices.colBand'), value: v.band })
  return (
    <div className="space-y-3 rounded-xl border border-border bg-elevated/60 p-4">
      {c?.spark && <ThresholdSpark spark={c.spark} animateIn={animateIn} />}

      {c?.wg && PeerIcon && (
        <div className="space-y-2">
          <div className="flex items-center gap-2.5">
            <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-tunnel/10 text-tunnel">
              <PeerIcon className="h-4 w-4" strokeWidth={1.75} />
            </span>
            <div>
              <div className="text-sm font-medium text-text-primary">{c.wg.peer}</div>
              <div className="text-caption text-text-muted">{t('alerts.wgPeerCaption')}</div>
            </div>
          </div>
          <div className="grid gap-2 sm:grid-cols-3">
            <Fact label="Endpoint" value={c.wg.endpoint} />
            <Fact label={t('common.tunnelIp')} value={c.wg.tunnelIp} />
            <Fact label="Handshake" value={relTime(c.wg.handshake)} />
          </div>
        </div>
      )}

      {c?.device && (
        <div className="grid gap-2 sm:grid-cols-2">
          <Fact label="IP" value={c.device.ip} />
          <Fact label="MAC" value={c.device.mac} />
          <Fact label={t('devices.colBand')} value={c.device.band} />
          <Fact label={t('devices.colSignal')} value={c.device.signal} />
        </div>
      )}

      {locate.length > 0 && (
        <div className="grid gap-2 sm:grid-cols-2">
          {locate.map((f) => (
            <Fact key={f.label} label={f.label} value={f.value} />
          ))}
        </div>
      )}

      {c?.facts && (
        <div className="grid gap-2 sm:grid-cols-2">
          {c.facts.map((f) => (
            <Fact key={f.label} label={f.label} value={f.value} />
          ))}
        </div>
      )}

      {c?.note && <p className="text-caption leading-relaxed text-text-muted">{c.note}</p>}

      {/* FORK: finding the device and identifying it are separate actions.
          Upstream pointed this link at the identify dialog for unknown
          devices, so there was no longer a way to see it in the list. */}
      {ev.vars?.mac && (
        <Link
          to={`/devices?q=${encodeURIComponent(ev.vars.mac)}`}
          className="group mr-4 inline-flex items-center gap-1 text-caption font-semibold text-accent transition-colors hover:text-accent/80"
        >
          {t('alerts.findDevice')}
          <ArrowRight className="h-3.5 w-3.5 transition-transform duration-150 group-hover:translate-x-0.5" strokeWidth={1.75} />
        </Link>
      )}

      {intakeMacOf(ev) && (
        <Link
          to={`/devices?intake=${encodeURIComponent(intakeMacOf(ev) ?? '')}`}
          className="group mr-4 inline-flex items-center gap-1 text-caption font-semibold text-accent transition-colors hover:text-accent/80"
        >
          {t('alerts.identifyDevice')}
          <ArrowRight className="h-3.5 w-3.5 transition-transform duration-150 group-hover:translate-x-0.5" strokeWidth={1.75} />
        </Link>
      )}

      {ev.routerId && (
        <Link
          to={`/routers/${ev.routerId}`}
          className="group inline-flex items-center gap-1 text-caption font-semibold text-accent transition-colors hover:text-accent/80"
        >
          {t('alerts.viewRouter')}
          <ArrowRight className="h-3.5 w-3.5 transition-transform duration-150 group-hover:translate-x-0.5" strokeWidth={1.75} />
        </Link>
      )}

      {/* #2185: las acciones secundarias viven en el detalle; la fila queda
          con los tres botones (leído, posponer, ver más). */}
      {(onDismiss || (onApproveImpostor && ev.type === 'wifi-ssid-impostor' && ev.vars?.bssid) || ev.type === 'agent-outdated') && (
        <div className="flex flex-wrap items-center gap-4 border-t border-border/60 pt-3">
          {ev.type === 'agent-outdated' && (
            <button
              type="button"
              onClick={() => navigate('/routers#agentes')}
              className="inline-flex items-center gap-1 text-caption font-semibold text-accent transition-colors hover:text-accent/80"
            >
              <CircleArrowUp className="h-3.5 w-3.5" strokeWidth={1.75} />
              {t('alerts.actions.updateAgent')}
            </button>
          )}
          {onApproveImpostor && ev.type === 'wifi-ssid-impostor' && ev.vars?.bssid && (
            <button
              type="button"
              onClick={() => onApproveImpostor(ev.vars!.bssid!)}
              className="inline-flex items-center gap-1 text-caption font-semibold text-ok transition-colors hover:text-ok/80"
            >
              <ShieldCheck className="h-3.5 w-3.5" strokeWidth={1.75} />
              {t('alerts.approveBssidAction')}
            </button>
          )}
          {onDismiss && (
            <button
              type="button"
              onClick={() => onDismiss(ev.id)}
              className="inline-flex items-center gap-1 text-caption font-semibold text-danger transition-colors hover:text-danger/80"
            >
              <Trash2 className="h-3.5 w-3.5" strokeWidth={1.75} />
              {t('alerts.actions.dismiss')}
            </button>
          )}
        </div>
      )}
    </div>
  )
}

// ImpostorRuleToggle (#1400): interruptor global de la detección de SSID
// impostor. Vive en el diálogo "Configurar alertas"; fetch propio (no
// pertenece al bundle: solo se consulta aquí). En demo es solo local.
function ImpostorRuleToggle() {
  const { t } = useTranslation()
  const { isDemo } = useNetPulse()
  const [enabled, setEnabled] = useState<boolean | null>(null)
  useEffect(() => {
    if (isDemo) {
      setEnabled(true)
      return
    }
    let cancelled = false
    void (async () => {
      try {
        const res = await fetch('/api/alerts/impostor-rule')
        if (res.ok && !cancelled) {
          const data = (await res.json()) as { enabled?: boolean }
          setEnabled(data.enabled !== false)
        }
      } catch {
        /* sin estado: el toggle queda oculto */
      }
    })()
    return () => {
      cancelled = true
    }
  }, [isDemo])
  const toggle = (v: boolean) => {
    setEnabled(v)
    if (isDemo) return
    void fetch('/api/alerts/impostor-rule', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ enabled: v }),
    }).catch(() => setEnabled((prev) => prev))
  }
  if (enabled === null) return null
  return (
    <div className="mt-4 flex items-center justify-between gap-4 border-t border-border/60 pt-4">
      <div className="min-w-0">
        <div className="text-sm font-medium text-text-primary">{t('alerts.impostorRule')}</div>
        <p className="mt-0.5 text-caption leading-snug text-text-muted">{t('alerts.impostorRuleDesc')}</p>
      </div>
      <Switch checked={enabled} onCheckedChange={toggle} aria-label={t('alerts.impostorRule')} />
    </div>
  )
}

// ---------------------------------------------------------------------------
// Fila del feed (timeline, alerts.md §④)
// ---------------------------------------------------------------------------

interface FeedRowProps {
  ev: FeedEvent
  index: number
  read: boolean
  expanded: boolean
  onToggle: () => void
  reduce: boolean
  /** #2185: las tres acciones de la fila. */
  onMarkRead: (id: string) => void
  onSnooze: (id: string, when: SnoozeWhen) => void
  onUnsnooze: (id: string) => void
  onDismiss?: (id: string) => void
  /** #1400: aprobar el BSSID de una alerta wifi-ssid-impostor como propio. */
  onApproveImpostor?: (bssid: string) => void
  /** #1349: feed por id para resolver los eventos que un evento de cierre
   *  (`ev.resolves`) cerró y listarlos al expandirlo. */
  feedById?: Map<string, FeedEvent>
  /** #2484: unidades de la flota, para nombrar a la que suprime la alerta. */
  units?: readonly NamedUnit[]
}

// #862: RowAction vive en components/RowAction.tsx (compartido con AlertItem).

const ROW_ACTION =
  'flex items-center justify-center rounded-md p-1.5 text-text-muted transition-colors hover:bg-hover hover:text-accent disabled:cursor-default disabled:opacity-30 disabled:hover:bg-transparent disabled:hover:text-text-muted pointer-coarse:p-2.5'

// #2214: marcar leído es la acción principal de la fila, con objetivo táctil
// de 32 px (36 con puntero grueso) sin cambiar el alto de la fila.
const MARK_READ_ACTION = cn(ROW_ACTION, 'h-8 w-8 p-0 pointer-coarse:h-9 pointer-coarse:w-9')

function FeedRow({ ev, index, read, expanded, onToggle, reduce, onMarkRead, onSnooze, onUnsnooze, onDismiss, onApproveImpostor, feedById, units = [] }: FeedRowProps) {
  const { t, i18n } = useTranslation()
  const sev = SEVERITY[ev.severity]
  const Icon = ev.icon ?? sev.icon
  // #1357: badge de categoría por fila - la fila se tiñe por severidad y la
  // categoría solo vivía en los chips de filtro (info-azul == internet-azul
  // confundía a quien leía el color como categoría).
  const catMeta = CATEGORY_META[ev.category]
  const CatIcon = catMeta?.icon
  // #393: posición del pointerdown para distinguir click (sin movimiento →
  // togglear) de arrastre de selección de texto (movimiento → no togglear).
  const downAt = useRef<{ x: number; y: number } | null>(null)
  return (
    <motion.li
      initial={reduce ? false : { opacity: 0, y: 14 }}
      animate={{ opacity: 1, y: 0 }}
      transition={{ duration: 0.25, ease: 'easeOut', delay: reduce ? 0 : index * 0.06 }}
      className="relative pl-12"
    >
      {/* Tile de severidad sobre la línea del timeline */}
      <span
        className={cn(
          'absolute left-0 top-2.5 z-10 flex h-10 w-10 items-center justify-center rounded-lg ring-4 ring-canvas',
          sev.tile,
        )}
      >
        <Icon className="h-5 w-5" strokeWidth={1.75} />
      </span>

      {/* #393: div role=button (no <button>) para permitir seleccionar/copiar
          el texto de la alerta; los navegadores desactivan la selección dentro
          de los <button>. Guard por movimiento: un click (≤4 px entre
          pointerdown y click) togglear; un arrastre de selección no. Teclado:
          Enter/Espacio como un botón real. */}
      <div
        role="button"
        tabIndex={0}
        onPointerDown={(e) => { downAt.current = { x: e.clientX, y: e.clientY } }}
        onClick={(e) => {
          const d = downAt.current
          if (d && Math.hypot(e.clientX - d.x, e.clientY - d.y) > 4) return
          onToggle()
        }}
        onKeyDown={(e) => {
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault()
            onToggle()
          }
        }}
        aria-expanded={expanded}
        className={cn(
          'group flex w-full cursor-pointer select-text items-center gap-3 rounded-xl border-l-[3px] px-3 py-3 text-left transition-colors duration-150 hover:bg-hover focus-visible:outline-2 focus-visible:outline-accent',
          sev.stripe,
          !read && 'bg-elevated',
        )}
      >
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center justify-between gap-2 sm:flex-nowrap">
            <span className="flex min-w-0 items-center gap-2">
              <span className="truncate text-sm font-medium text-text-primary">{alertTitle(t, ev)}</span>
              {ev.urgent && ev.severity !== 'ok' && (
                <span className="shrink-0 rounded-md bg-danger/10 px-1.5 py-0.5 text-[10px] font-bold uppercase tracking-[0.05em] text-danger">
                  {t('alerts.urgentBadge')}
                </span>
              )}
              {/* #1349: marca visible del episodio cerrado en el log */}
              {!!ev.resolvedTs && ev.resolvedTs > 0 && (
                <span className="shrink-0 rounded-md bg-ok/10 px-1.5 py-0.5 text-[10px] font-bold uppercase tracking-[0.05em] text-ok">
                  {t('alerts.resolvedBadge')}
                </span>
              )}
              {catMeta && CatIcon && (
                <span
                  className={cn(
                    'inline-flex shrink-0 items-center gap-1 rounded-md px-1.5 py-0.5 text-[10px] font-semibold uppercase tracking-[0.05em]',
                    catMeta.tile,
                  )}
                >
                  <CatIcon className="h-3 w-3" strokeWidth={2} />
                  {t(`alerts.categories.${ev.category}`)}
                </span>
              )}
              {/* #2185: la alerta pospuesta sigue visible; esta marca dice
                  hasta cuándo está en pausa. */}
              {ev.snoozed && (
                <span className="inline-flex shrink-0 items-center gap-1 rounded-md bg-accent-soft px-1.5 py-0.5 text-[11px] font-medium text-accent">
                  <Clock className="h-3 w-3" strokeWidth={2} />
                  {ev.snoozedUntil
                    ? t('alerts.snoozedUntil', { time: snoozeLabel(ev.snoozedUntil, i18n.language || 'es') })
                    : t('alerts.snoozedIndefinitely')}
                </span>
              )}
            </span>
            <span className="flex shrink-0 items-center gap-1 pointer-coarse:basis-full">
              <AnimatePresence initial={false}>
                {!read && !ev.snoozed && (
                  <motion.span
                    key="dot"
                    exit={{ scale: 0, opacity: 0 }}
                    transition={{ duration: 0.2, delay: reduce ? 0 : index * 0.04 }}
                    className={cn('h-1.5 w-1.5 rounded-full', sev.dot)}
                    aria-label={t('alerts.unread')}
                  />
                )}
              </AnimatePresence>
              {/* #2185: tres acciones explícitas. Marcar leído no expande ni
                  borra; el reloj pospone sin ocultar la fila; ver más abre el
                  detalle (igual que el click en la fila). */}
              <button
                type="button"
                disabled={read}
                onClick={(e) => { e.stopPropagation(); onMarkRead(ev.id) }}
                className={MARK_READ_ACTION}
                title={t('alerts.actions.markRead')}
                aria-label={t('alerts.actions.markRead')}
              >
                <Check className="h-4 w-4 shrink-0" strokeWidth={1.75} />
              </button>
              <SnoozeMenu
                snoozed={ev.snoozed}
                onSnooze={(when) => onSnooze(ev.id, when)}
                onUnsnooze={() => onUnsnooze(ev.id)}
              />
              <button
                type="button"
                onClick={(e) => { e.stopPropagation(); onToggle() }}
                aria-expanded={expanded}
                className={cn(ROW_ACTION, 'gap-1 hover:text-accent')}
                title={expanded ? t('alerts.actions.viewLess') : t('alerts.actions.viewMore')}
              >
                <ChevronRight
                  className={cn('h-4 w-4 shrink-0 transition-transform duration-200', expanded && 'rotate-90')}
                  strokeWidth={1.75}
                />
                <span className="hidden text-caption font-medium md:inline">
                  {expanded ? t('alerts.actions.viewLess') : t('alerts.actions.viewMore')}
                </span>
              </button>
              <span className="font-mono text-caption text-text-muted">{alertRelTime(ev)}</span>
            </span>
          </div>
          <p className="mt-0.5 truncate text-caption text-text-secondary">{alertDescription(t, ev)}</p>
          {alertHint(t, ev) && (
            <p className="mt-0.5 truncate text-caption italic text-text-muted">{alertHint(t, ev)}</p>
          )}
          {ev.suppressedBy && (
            <p className="mt-0.5 truncate text-caption text-text-muted" title={t('alertSuppression.suppressedHint')}>
              {t('alertSuppression.suppressedBy', { router: suppressorName(units, ev.suppressedBy) })}
            </p>
          )}
        </div>
      </div>

      <AnimatePresence initial={false}>
        {expanded && (
          <motion.div
            key="ctx"
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: 'auto', opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={{ type: 'spring', stiffness: 320, damping: 32 }}
            className="overflow-hidden"
          >
            <div className="mx-3 mb-2 mt-1">
              <ContextPanel ev={ev} animateIn={!reduce} onDismiss={onDismiss} onApproveImpostor={onApproveImpostor} />
              {/* #1349: el evento de cierre lista los eventos que resolvió
                  (conservados en el log marcados, no borrados).
                  #1466: el server manda `resolved` autocontenido (título,
                  ts, type/vars): el feed se pagina y el evento resuelto
                  puede no estar en la página local. `resolves` queda como
                  fallback para servidores viejos. */}
              {expanded && (ev.resolved?.length ?? 0) > 0 && (
                <div className="mt-2 rounded-lg border border-border bg-canvas px-3 py-2">
                  <p className="text-[11px] font-semibold uppercase tracking-[0.05em] text-text-muted">
                    {t('alerts.resolvesTitle', { count: ev.resolved?.length ?? 0 })}
                  </p>
                  <ul className="mt-1 space-y-1">
                    {ev.resolved?.map((r) => (
                      <li key={r.id} className="flex items-center justify-between gap-2 text-caption">
                        <span className="min-w-0 truncate text-text-secondary">
                          {alertTitle(t, { title: r.title ?? r.id, type: r.type, vars: r.vars })}
                        </span>
                        {r.ts > 0 && (
                          <span className="shrink-0 font-mono text-[10px] text-text-muted">
                            {alertRelTime({ ts: r.ts, time: '' })}
                          </span>
                        )}
                      </li>
                    ))}
                  </ul>
                </div>
              )}
              {expanded && (ev.resolved?.length ?? 0) === 0 && ev.resolves && ev.resolves.length > 0 && feedById && (
                <div className="mt-2 rounded-lg border border-border bg-canvas px-3 py-2">
                  <p className="text-[11px] font-semibold uppercase tracking-[0.05em] text-text-muted">
                    {t('alerts.resolvesTitle', { count: ev.resolves.length })}
                  </p>
                  <ul className="mt-1 space-y-1">
                    {ev.resolves.map((rid) => {
                      const orig = feedById.get(rid)
                      return (
                        <li key={rid} className="flex items-center justify-between gap-2 text-caption">
                          <span className="min-w-0 truncate text-text-secondary">
                            {orig ? alertTitle(t, orig) : rid}
                          </span>
                          {orig && (
                            <span className="shrink-0 font-mono text-[10px] text-text-muted">{alertRelTime(orig)}</span>
                          )}
                        </li>
                      )
                    })}
                  </ul>
                </div>
              )}
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </motion.li>
  )
}

// ---------------------------------------------------------------------------
// Página Alertas `/alerts` (alerts.md)
// ---------------------------------------------------------------------------

export default function Alerts() {
  const { t } = useTranslation()
  const reduce = useReducedMotion() ?? false
  const {
    alerts,
    wireguard,
    routers,
    isDemo,
    unreadAlerts,
    alertsConfig,
    setAlertConfig,
    markAlertsRead,
    markAllAlertsRead,
    clearAllAlerts,
    snoozeAlert,
    unsnoozeAlert,
    dismissAlert,
    approveImpostorBssid,
  } = useNetPulse()
  // Feed: demo = diseño enriquecido del mockup; live = SOLO alertas reales
  // #1662: una categoría en "Nada" tampoco aparece en el historial. En live ya
  // lo filtra el servidor, pero en demo el dataset es estático y sin esto la
  // lista y la campana se contradicen.
  const rawFeed = useMemo(
    () =>
      isDemo
        ? buildAlertFeed(alerts, wireguard, (id) => routers.find((r) => r.id === id)?.modelShort)
        : buildLiveFeed(alerts),
    [alerts, wireguard, routers, isDemo],
  )
  // #1662: el filtro va sobre el feed ya construido. En demo buildAlertFeed
  // incorpora su propio canon de eventos, así que filtrar la lista de entrada
  // los dejaba pasar; en live el servidor ya filtra y esto es defensivo.
  const alertFeed = useMemo(
    () => rawFeed.filter((ev) => !isHiddenByLevel(ev, alertsConfig)),
    [rawFeed, alertsConfig],
  )
  const [sev, setSev] = useState<SevFilter>('todas')
  const [cats, setCats] = useState<ReadonlySet<AlertCategory>>(new Set())
  const [searchParams] = useSearchParams()
  // Persistencia de la opción de vista: sobrevive a recargas y sesiones, y es
  // la misma que usa la tarjeta del Resumen (#2217). Sin preferencia guardada
  // arranca mostrando solo las no leídas; `?unread=1` la fuerza desde la URL.
  const [onlyUnread, setOnlyUnread] = useState(() => {
    if (searchParams.get('unread') === '1') return true
    return readUnreadOnly()
  })
  const [expandedId, setExpandedId] = useState<string | null>(null)
  const [burst, setBurst] = useState(0)
  const [configOpen, setConfigOpen] = useState(false)
  // #1518: ocultar eventos de recuperación (severity ok). El estado vive aquí
  // (no en el toggle) para que el filtro del feed pueda aplicarlo; se carga
  // del endpoint de umbrales y se oculta si no responde (p. ej. sin permiso
  // de admin). En demo es solo local.
  const [hideRecovery, setHideRecovery] = useState(false)
  const [recoveryToggleReady, setRecoveryToggleReady] = useState(false)
  const [saveState, setSaveState] = useState<'idle' | 'saving' | 'saved' | 'error'>('idle')
  const saveTimerRef = useRef<number | undefined>(undefined)
  const [loadState, setLoadState] = useState<'idle' | 'loading' | 'done'>('idle')
  const sentinelRef = useRef<HTMLDivElement>(null)

  // Read state: el SERVIDOR es la fuente de verdad (ev.read viene del backend
  // vía overview/SSE; en demo, del estado del provider). Nada de useState local.
  const isRead = (ev: FeedEvent) => ev.read
  const unread = unreadAlerts
  // #2214: no leídas que este feed puede mostrar (ya sin las categorías en
  // "Nada"). Es el número que acompaña al chip del filtro.
  const unreadInFeed = useMemo(() => alertFeed.filter((ev) => !ev.read).length, [alertFeed])

  const setOnlyUnreadPersisted = (v: boolean) => {
    writeUnreadOnly(v)
    setOnlyUnread(v)
  }

  const [confirmClear, setConfirmClear] = useState(false)

  const markAllRead = () => {
    // #1034: "Marcar todo como leído" SOLO marca leídas las alertas visibles;
    // el feed se conserva (las entradas quedan como leídas) y la acción de
    // vaciado destructiva vive en el botón "Vaciar registro".
    markAllAlertsRead()
    setBurst((b) => b + 1)
  }

  const clearLog = () => {
    setConfirmClear(false)
    clearAllAlerts()
    setBurst((b) => b + 1)
  }

  const toggleEvent = (ev: FeedEvent) => {
    if (!ev.read) markAlertsRead([ev.id])
    // FORK: every alert expands, the unknown-device one included. Upstream
    // (#827) sent that one straight to the identify dialog, which hid where
    // the device is and what to do about it. Identifying it is one of the
    // actions in the expanded panel, and upstream's row icon (#833) still
    // offers it as a shortcut.
    setExpandedId((cur) => (cur === ev.id ? null : ev.id))
  }

  const toggleCat = (cat: AlertCategory) => {
    setCats((prev) => {
      const next = new Set(prev)
      if (next.has(cat)) next.delete(cat)
      else next.add(cat)
      return next
    })
  }

  const changeLevel = (cat: AlertCategory, level: AlertConfigLevel) => {
    window.clearTimeout(saveTimerRef.current)
    setSaveState('saving')
    void setAlertConfig(cat, level).then((ok) => {
      setSaveState(ok ? 'saved' : 'error')
      saveTimerRef.current = window.setTimeout(() => setSaveState('idle'), 2500)
    })
  }

  useEffect(() => () => window.clearTimeout(saveTimerRef.current), [])

  // #1518: valor inicial del ajuste "ocultar eventos de recuperación".
  useEffect(() => {
    if (isDemo) {
      setRecoveryToggleReady(true)
      return
    }
    let cancelled = false
    void (async () => {
      try {
        const res = await fetch('/api/settings/thresholds')
        if (!res.ok || cancelled) return
        const data = (await res.json()) as { hideRecoveryEvents?: boolean }
        setHideRecovery(data.hideRecoveryEvents === true)
        setRecoveryToggleReady(true)
      } catch {
        /* sin estado: el toggle queda oculto */
      }
    })()
    return () => {
      cancelled = true
    }
  }, [isDemo])

  const toggleHideRecovery = (v: boolean) => {
    setHideRecovery(v)
    if (isDemo) return
    void fetch('/api/settings/thresholds', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ hideRecoveryEvents: v }),
    }).catch(() => setHideRecovery((prev) => prev))
  }

  const filtered = useMemo(
    () =>
      alertFeed.filter((ev) => {
        // #1518: con el ajuste activo, los cierres informativos (severity ok)
        // no se muestran; los avisos resueltos (resolvedTs) siguen en Resueltas.
        if (hideRecovery && ev.severity === 'ok') return false
        // #1349: un evento resuelto (resolvedTs) pertenece a la pestaña
        // Resueltas; en Avisos/Info ya no cuenta (su condición cerró).
        // "Todas" lo muestra: es el registro de actividad completo.
        if (sev === 'resueltas') {
          if (ev.severity !== 'ok' && !(ev.resolvedTs && ev.resolvedTs > 0)) return false
        } else if (sev !== 'todas') {
          if (ev.resolvedTs && ev.resolvedTs > 0) return false
          if (ev.severity !== SEV_MATCH[sev]) return false
        }
        if (cats.size > 0 && !cats.has(ev.category)) return false
        // Opening an alert marks it read, so the open one stays listed until
        // it is collapsed or another one is opened (#2662).
        if (onlyUnread && isRead(ev) && ev.id !== expandedId) return false
        return true
      }),
    [alertFeed, sev, cats, onlyUnread, hideRecovery, expandedId],
  )

  const groups = useMemo(
    () =>
      DAY_ORDER.map((day) => ({ day, items: filtered.filter((ev) => ev.day === day) })).filter(
        (g) => g.items.length > 0,
      ),
    [filtered],
  )

  // #1349: lookup por id para el dropdown de "eventos que resuelve".
  const feedById = useMemo(() => new Map(alertFeed.map((ev) => [ev.id, ev])), [alertFeed])

  // Infinite scroll simulado: skeleton → fin del historial (alerts.md §Scroll)
  useEffect(() => {
    const el = sentinelRef.current
    if (!el || loadState !== 'idle') return
    const io = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) {
          setLoadState('loading')
          window.setTimeout(() => setLoadState('done'), 1200)
        }
      },
      { rootMargin: '120px' },
    )
    io.observe(el)
    return () => io.disconnect()
  }, [loadState, filtered.length])

  const filterKey = `${sev}|${[...cats].sort().join(',')}|${onlyUnread}`

  return (
    <div className="w-full">
      {/* ① Page header */}
      <div className="flex flex-wrap items-end justify-between gap-x-4 gap-y-3">
        <div>
        <nav aria-label={t('common.breadcrumb')} className="mb-1 flex items-center gap-1 text-caption text-text-muted">
          <Link to="/" className="transition-colors hover:text-accent">{t('common.home')}</Link>
          <ChevronRight className="h-3 w-3" strokeWidth={1.75} aria-hidden />
          <span className="text-text-secondary">{t('nav.alerts')}</span>
        </nav>
          <motion.p
            initial={reduce ? false : { opacity: 0 }}
            animate={{ opacity: 1 }}
            transition={{ duration: 0.3, delay: reduce ? 0 : 0.15 }}
            className="mt-0.5 text-sm text-text-secondary"
          >
            {unread > 0 ? (
              <>
                <CountUp value={unread} className="font-mono" /> {t('alerts.unreadCount', { count: unread })}
              </>
            ) : (
              t('alerts.allRead')
            )}
          </motion.p>
        </div>

        {/* Desktop: botones ghost · Móvil: menú MoreVertical */}
        <div className="hidden shrink-0 items-center gap-2 md:flex">
          <button
            type="button"
            onClick={() => setConfigOpen((v) => !v)}
            aria-expanded={configOpen}
            className={cn(
              'inline-flex h-9 items-center gap-2 rounded-lg border px-3 text-sm font-medium transition-colors duration-150',
              configOpen
                ? 'border-accent/40 bg-accent-soft text-accent'
                : 'border-border bg-elevated text-text-secondary hover:border-accent/40 hover:text-accent',
            )}
          >
            <Settings2 className="h-4 w-4" strokeWidth={1.75} />
            {t('alerts.configButton')}
          </button>
          <button
            type="button"
            onClick={markAllRead}
            disabled={alertFeed.length === 0}
            className="inline-flex h-9 items-center gap-2 rounded-lg border border-border bg-elevated px-3 text-sm font-medium text-text-secondary transition-colors duration-150 hover:border-accent/40 hover:text-accent disabled:cursor-not-allowed disabled:opacity-40"
          >
            <motion.span key={burst} animate={reduce ? undefined : { scale: [1, 1.2, 1] }} transition={{ duration: 0.35 }}>
              <CheckCheck className="h-4 w-4" strokeWidth={1.75} />
            </motion.span>
            {t('alerts.markAllRead')}
          </button>
          <button
            type="button"
            onClick={() => setConfirmClear(true)}
            disabled={alertFeed.length === 0}
            className="inline-flex h-9 items-center gap-2 rounded-lg border border-danger/30 bg-danger/10 px-3 text-sm font-medium text-danger transition-colors duration-150 hover:bg-danger/15 disabled:cursor-not-allowed disabled:opacity-40"
          >
            <Trash2 className="h-4 w-4" strokeWidth={1.75} />
            {t('alerts.clearLog')}
          </button>
        </div>
        <div className="md:hidden">
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <button
                type="button"
                aria-label={t('alerts.moreActions')}
                className="flex h-9 w-9 items-center justify-center rounded-lg border border-border bg-elevated text-text-secondary transition-colors hover:border-accent/40 hover:text-accent"
              >
                <MoreVertical className="h-4 w-4" strokeWidth={1.75} />
              </button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="border-border bg-elevated">
              <DropdownMenuItem
                onSelect={() => setConfigOpen((v) => !v)}
                className="gap-2 text-text-primary focus:bg-hover"
              >
                <Settings2 className="h-4 w-4" strokeWidth={1.75} />
                {t('alerts.configButton')}
              </DropdownMenuItem>
              <DropdownMenuItem
                disabled={alertFeed.length === 0}
                onSelect={markAllRead}
                className="gap-2 text-text-primary focus:bg-hover"
              >
                <CheckCheck className="h-4 w-4" strokeWidth={1.75} />
                {t('alerts.markAllRead')}
              </DropdownMenuItem>
              <DropdownMenuItem
                disabled={alertFeed.length === 0}
                onSelect={() => setConfirmClear(true)}
                className="gap-2 text-danger focus:bg-hover"
              >
                <Trash2 className="h-4 w-4" strokeWidth={1.75} />
                {t('alerts.clearLog')}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </div>

      {/* ② Resumen — 3 chips-stats (datos reales del feed) */}
      {(() => {
        const warns = alertFeed.filter((ev) => ev.severity === 'warn' && !isRead(ev))
        const crits = alertFeed.filter((ev) => ev.severity === 'critical' && !isRead(ev))
        const today = alertFeed.filter((ev) => ev.day === 'hoy')
        const reasonOf = (id: string) =>
          id.startsWith('alert-temp')
            ? t('alerts.reason.temp')
            : id.startsWith('alert-offline')
              ? t('alerts.reason.offline')
              : id.startsWith('alert-weak')
                ? t('alerts.reason.weak')
                : id.startsWith('alert-wg')
                  ? 'WireGuard'
                  : t('alerts.reason.other')
        const summarize = (list: typeof alertFeed) => {
          const counts = new Map<string, number>()
          for (const a of list) counts.set(reasonOf(a.id), (counts.get(reasonOf(a.id)) ?? 0) + 1)
          return [...counts].map(([k, n]) => `${n} ${k}`).join(' · ')
        }
        const chips = [
          { icon: AlertTriangle, tone: 'bg-warn/10 text-warn', value: warns.length, label: t('alerts.chipWarnings'), caption: warns.length ? summarize(warns) : null, wiggle: false },
          { icon: Info, tone: 'bg-info/10 text-info', value: today.length, label: t('alerts.chipToday'), caption: null, wiggle: false },
          { icon: CheckCircle2, tone: crits.length ? 'bg-danger/10 text-danger' : 'bg-ok/10 text-ok', value: crits.length, label: t('alerts.chipCritical'), caption: crits.length ? summarize(crits) : t('alerts.chipCriticalCaption'), wiggle: crits.length === 0 },
        ]
        return (
      <div className="mt-5 grid grid-cols-3 gap-3 md:gap-4">
        {chips.map((chip, i) => (
          <motion.div
            key={chip.label}
            initial={reduce ? false : { opacity: 0, y: 12 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.3, ease: 'easeOut', delay: reduce ? 0 : 0.1 + i * 0.08 }}
            className="rounded-2xl border border-border bg-surface p-3 md:p-4"
          >
            <motion.div
              animate={chip.wiggle && !reduce ? { rotate: [0, 2, -2, 0] } : undefined}
              transition={{ duration: 0.4, delay: reduce ? 0 : 0.5 }}
              className="flex items-center gap-2.5 md:gap-3"
            >
              <span className={cn('flex h-9 w-9 shrink-0 items-center justify-center rounded-lg', chip.tone)}>
                <chip.icon className="h-[18px] w-[18px]" strokeWidth={1.75} />
              </span>
              <div className="min-w-0">
                <div className="font-display text-h2 leading-none text-text-primary md:text-stat">
                  <CountUp value={chip.value} />
                </div>
                <div className="mt-1 truncate text-caption font-semibold uppercase tracking-[0.06em] text-text-secondary">
                  {chip.label}
                </div>
              </div>
            </motion.div>
            {chip.caption && (
              <p className="mt-2 hidden text-caption leading-snug text-text-muted sm:block">{chip.caption}</p>
            )}
          </motion.div>
        ))}
      </div>
        )
      })()}

      {/* ②bis Configuración de alertas por categoría (SPEC-ALERTAS §2) */}
      <AnimatePresence initial={false}>
        {configOpen && (
          <motion.section
            key="alerts-config"
            initial={reduce ? false : { height: 0, opacity: 0 }}
            animate={{ height: 'auto', opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={{ duration: 0.25, ease: 'easeOut' }}
            className="overflow-hidden"
            aria-label={t('alerts.configTitle')}
          >
            <div className="mt-4 rounded-2xl border border-border bg-surface p-4 md:p-5">
              <div className="flex items-start justify-between gap-3">
                <div>
                  <h2 className="font-display text-h2 text-text-primary">{t('alerts.configTitle')}</h2>
                  <p className="mt-1 max-w-prose text-caption leading-snug text-text-muted">
                    {t('alerts.configDescription')}
                  </p>
                </div>
                <span
                  aria-live="polite"
                  className={cn(
                    'flex shrink-0 items-center gap-1.5 text-caption font-medium',
                    saveState === 'error' ? 'text-danger' : 'text-ok',
                    (saveState === 'idle' || saveState === 'saving') && 'invisible',
                  )}
                >
                  {saveState === 'error' ? (
                    t('alerts.configSaveError')
                  ) : (
                    <>
                      <Check className="h-3.5 w-3.5" strokeWidth={2} />
                      {t('alerts.configSaved')}
                    </>
                  )}
                </span>
              </div>
              <ul className="mt-3 divide-y divide-border/60">
                {ALERT_CATEGORIES.map((cat) => {
                  const meta = CATEGORY_META[cat]
                  const Icon = meta.icon
                  return (
                    <li
                      key={cat}
                      className="flex flex-col gap-2.5 py-3 sm:flex-row sm:items-center sm:justify-between sm:gap-4"
                    >
                      <div className="flex min-w-0 items-start gap-3">
                        <span className={cn('flex h-9 w-9 shrink-0 items-center justify-center rounded-lg', meta.tile)}>
                          <Icon className="h-[18px] w-[18px]" strokeWidth={1.75} />
                        </span>
                        <div className="min-w-0">
                          <div className="text-sm font-medium text-text-primary">
                            {t(`alerts.categories.${cat}`)}
                          </div>
                          <p className="mt-0.5 text-caption leading-snug text-text-muted">
                            {t(`alerts.categoryDescriptions.${cat}`)}
                          </p>
                        </div>
                      </div>
                      <SegmentedControl
                        size="sm"
                        options={LEVEL_ORDER.map((lv) => ({ value: lv, label: t(`alerts.levels.${lv}`) }))}
                        value={alertsConfig[cat]}
                        onChange={(v) => changeLevel(cat, v)}
                        ariaLabel={t(`alerts.categories.${cat}`)}
                        className="shrink-0 self-start sm:self-auto"
                      />
                    </li>
                  )
                })}
              </ul>
              <ImpostorRuleToggle />
              {recoveryToggleReady && (
                <div className="mt-4 flex items-center justify-between gap-4 border-t border-border/60 pt-4">
                  <div className="min-w-0">
                    <div className="text-sm font-medium text-text-primary">{t('alerts.hideRecovery')}</div>
                    <p className="mt-0.5 text-caption leading-snug text-text-muted">{t('alerts.hideRecoveryDesc')}</p>
                  </div>
                  <Switch checked={hideRecovery} onCheckedChange={toggleHideRecovery} aria-label={t('alerts.hideRecovery')} />
                </div>
              )}
              <div className="mt-4 border-t border-border/60 pt-4">
                <RulesManager />
              </div>
              <div className="mt-4 border-t border-border/60 pt-4">
                <AlertExceptions />
              </div>
            </div>
          </motion.section>
        )}
      </AnimatePresence>

      {/* ③ Filtros */}
      <div className="mt-5 flex flex-wrap items-center gap-2.5 md:gap-3">
        <SegmentedControl options={SEV_OPTIONS.map((o) => ({ value: o.value, label: t(o.labelKey) }))} value={sev} onChange={(v) => setSev(v)} ariaLabel={t('alerts.filterBySeverity')} />
        <div role="group" aria-label={t('alerts.filterByCategory')} className="flex flex-wrap items-center gap-1.5">
          {ALERT_CATEGORIES.map((cat) => {
            const Icon = CATEGORY_META[cat].icon
            const active = cats.has(cat)
            return (
              <button
                key={cat}
                type="button"
                aria-pressed={active}
                onClick={() => toggleCat(cat)}
                className={cn(
                  'inline-flex h-8 items-center gap-1.5 rounded-full border px-2.5 text-xs font-medium transition-colors duration-150',
                  active
                    ? 'border-accent/40 bg-accent-soft text-accent'
                    : 'border-border bg-elevated text-text-secondary hover:text-text-primary',
                )}
              >
                <Icon className="h-3.5 w-3.5" strokeWidth={1.75} />
                {t(`alerts.categories.${cat}`)}
              </button>
            )
          })}
        </div>
        <button
          type="button"
          role="switch"
          aria-checked={onlyUnread}
          onClick={() => setOnlyUnreadPersisted(!onlyUnread)}
          className={cn(
            'inline-flex h-8 items-center gap-2 rounded-full border px-3 text-sm font-medium transition-colors duration-150',
            onlyUnread
              ? 'border-accent/40 bg-accent-soft text-accent'
              : 'border-border bg-elevated text-text-secondary hover:text-text-primary',
          )}
        >
          <span className={cn('h-1.5 w-1.5 rounded-full', onlyUnread ? 'bg-accent' : 'bg-text-muted')} />
          {t('alerts.onlyUnread')}
          {unreadInFeed > 0 && (
            <span
              className={cn(
                'rounded-full px-1.5 font-mono text-[11px] leading-4',
                onlyUnread ? 'bg-accent/15 text-accent' : 'bg-hover text-text-muted',
              )}
            >
              {unreadInFeed}
            </span>
          )}
        </button>
        <span className="ml-auto font-mono text-caption text-text-muted">
          {t('alerts.eventCount', { count: filtered.length })}
        </span>
      </div>

      {/* ④ Feed agrupado por día */}
      {groups.length === 0 ? (
        <div className="mt-5 rounded-2xl border border-border bg-surface">
          {/* #2214: si el filtro es lo único que vacía la lista, el estado
              vacío lo dice y ofrece volver al registro completo. */}
          {onlyUnread && unreadInFeed === 0 && alertFeed.length > 0 ? (
            <EmptyState
              image="/empty-alerts.svg"
              title={t('alerts.emptyFilteredTitle')}
              description={t('alerts.emptyFilteredDesc')}
              actionLabel={t('alerts.emptyFilteredAction')}
              onAction={() => setOnlyUnreadPersisted(false)}
            />
          ) : (
            <EmptyState
              image="/empty-alerts.svg"
              title={t('alerts.emptyTitle')}
              description={t('alerts.emptyDesc')}
            />
          )}
        </div>
      ) : (
        <motion.div
          key={filterKey}
          initial={reduce ? false : { opacity: 0 }}
          animate={{ opacity: 1 }}
          transition={{ duration: 0.25 }}
          className="mt-2"
        >
          {groups.map((group) => (
            <section key={group.day} aria-label={t(`alerts.days.${group.day as FeedDay}`)}>
              <div className="sticky top-14 z-20 flex items-baseline gap-2 bg-canvas/90 py-2.5 backdrop-blur-md">
                <h2 className="font-display text-h2 text-text-primary">{t(`alerts.days.${group.day as FeedDay}`)}</h2>
                <span className="font-mono text-caption text-text-muted">
                  {t('alerts.eventCount', { count: group.items.length })}
                </span>
              </div>
              <ul className="relative pb-2">
                {/* Línea del timeline (se dibuja al montar) */}
                <motion.span
                  aria-hidden="true"
                  initial={reduce ? false : { scaleY: 0 }}
                  animate={{ scaleY: 1 }}
                  transition={{ duration: 0.8, ease: 'easeOut' }}
                  className="absolute bottom-2 left-5 top-2 w-px origin-top bg-border"
                />
                {group.items.map((ev, i) => (
                  <FeedRow
                    key={ev.id}
                    ev={ev}
                    units={routers}
                    index={i}
                    read={isRead(ev)}
                    expanded={expandedId === ev.id}
                    onToggle={() => toggleEvent(ev)}
                    reduce={reduce}
                    onMarkRead={(id) => markAlertsRead([id])}
                    onSnooze={snoozeAlert}
                    onUnsnooze={unsnoozeAlert}
                    onDismiss={dismissAlert}
                    onApproveImpostor={approveImpostorBssid}
                    feedById={feedById}
                  />
                ))}
              </ul>
            </section>
          ))}
        </motion.div>
      )}

      {/* Infinite scroll simulado */}
      {groups.length > 0 && (
        <div ref={sentinelRef} className="py-4">
          {loadState === 'loading' && (
            <div className="space-y-2" aria-live="polite">
              <p className="mb-3 text-center text-caption text-text-muted">{t('alerts.loadingOld')}</p>
              {[0, 1, 2].map((i) => (
                <div key={i} className="flex animate-pulse items-center gap-3 rounded-xl px-3 py-3">
                  <div className="h-10 w-10 rounded-lg bg-elevated" />
                  <div className="flex-1 space-y-2">
                    <div className="h-3 w-2/5 rounded bg-elevated" />
                    <div className="h-2.5 w-3/5 rounded bg-elevated" />
                  </div>
                </div>
              ))}
            </div>
          )}
          {loadState === 'done' && (
            <p className="text-center font-mono text-caption text-text-muted">
              {t('alerts.noMoreEvents')}
            </p>
          )}
        </div>
      )}

      {/* #1034: confirmación de la acción destructiva "Vaciar registro".
          Marcar todo como leído ya no toca el log. */}
      <AlertDialog open={confirmClear} onOpenChange={setConfirmClear}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('alerts.clearLogTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('alerts.clearLogDesc')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('settings.users.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={clearLog}
              className="bg-danger text-danger-foreground hover:bg-danger/90"
            >
              {t('alerts.clearLogConfirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
