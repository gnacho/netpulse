import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { ChevronRight, RefreshCw, Rocket } from 'lucide-react'
import { motion, useReducedMotion } from 'framer-motion'
import { useNetPulse } from '@/data/DataProvider'
import { numLocale } from '@/i18n'
import { AgentsSection } from '@/components/routers/AgentsSection'
import { FleetCard } from '@/components/routers/FleetCard'
import { FleetTable } from '@/components/routers/FleetTable'
import { activeUpgrade, upgradeElapsed, upgradeStepText } from '@/components/routers/AgentUpgradeButton'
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
import { cn } from '@/lib/utils'
import { summarizeUpgradeAll } from '@/lib/upgradeAll-i18n'

/** Tiempo máximo SIN NOTICIAS por agente antes de marcarlo como fallido (ms).
 * El self-update real tarda ~10-20 s (descarga + swap + restart + primer push);
 * con los pasos en vivo (#284) cada reporte renueva la ventana, así que el
 * timeout actúa solo como detector de parón: un agente que no reporta nada
 * (versión previa a #284, con "requested" sembrado por el server) o que no
 * marca updateAvailable=false en ese plazo requiere un reinstall. El poll de
 * agentes (2 s durante upgrades) fuerza el render que lo marca. */
const UPGRADE_TIMEOUT_MS = 25_000

/** Página `/routers` — vista de flota (routers.md) */
export default function Routers() {
  const { t } = useTranslation()
  const reduce = useReducedMotion()
  const { routers, agents, upgradeAllAgents, refreshAgents } = useNetPulse()
  const [refreshKey, setRefreshKey] = useState(0)
  const [spinning, setSpinning] = useState(false)
  const [upgrading, setUpgrading] = useState(false)
  const [confirmOpen, setConfirmOpen] = useState(false)
  const [upgradeMsg, setUpgradeMsg] = useState<string | null>(null)
  /** Slugs en seguimiento del upgrade de flota con su instante de inicio. */
  const [upgradeTrack, setUpgradeTrack] = useState<{ slug: string; startedAt: number; queued: boolean }[]>([])

  const QUEUED_TIMEOUT_MS = 600_000

  function handleRefresh() {
    setRefreshKey((k) => k + 1)
    if (reduce) return
    setSpinning(true)
    window.setTimeout(() => setSpinning(false), 650)
  }

  const pendingAgents = agents.filter((a) => a.updateAvailable).length

  async function handleUpgradeAll() {
    if (upgrading) return
    setConfirmOpen(false)
    setUpgrading(true)
    setUpgradeMsg(null)
    const res = await upgradeAllAgents()
    setUpgrading(false)
    if (res) {
      // El resumen se compone aquí a partir de los estados por slug (#2494):
      // la frase del servidor viene en castellano y decía lo mismo con la
      // flota al día que con la única unidad que hay fuera. Si trae un
      // desenlace que este panel no conoce, manda la suya.
      setUpgradeMsg(summarizeUpgradeAll(res, t) ?? res.message)
      // Seguimiento: los "sent" Y los "queued" quedan en el panel hasta que
      // el poll de agentes los marque al día (updateAvailable=false) o
      // expire su timeout (los encolados esperan la reconexión del SSE,
      // que con el backoff legacy puede tardar minutos).
      const tracked = res.agents.filter((a) => a.status === 'sent' || a.status === 'queued')
      setUpgradeTrack(tracked.map((a) => ({ slug: a.slug, startedAt: Date.now(), queued: a.status === 'queued' })))
      // Tanda inmediata: encadena el sondeo rápido del provider (2 s mientras
      // haya upgrades activos) en vez de esperar al ciclo lento de reposo -
      // sin esto, un upgrade de flota en LAN (sub-segundo por agente) ocurre
      // entero entre dos polls y el panel no muestrea ni un paso (#284).
      void refreshAgents()
      if (tracked.length === 0) window.setTimeout(() => setUpgradeMsg(null), 5000)
    } else {
      setUpgradeMsg(t('routers.upgradeAllFail'))
      window.setTimeout(() => setUpgradeMsg(null), 5000)
    }
  }

  // Progreso en vivo (#284): por slug, 'done' (al día), 'waiting' (en curso,
  // con el paso que reporta el agente y los segundos transcurridos) o
  // 'failed' (error reportado, parón sin noticias o "requested" que nunca
  // arrancó = agente que no entiende el comando).
  const nowSec = Math.floor(Date.now() / 1000)
  const upgradeProgress = upgradeTrack.map(({ slug, startedAt, queued }) => {
    const agent = agents.find((a) => a.slug === slug)
    const done = agent ? !agent.updateAvailable : false
    const step = activeUpgrade(agent, nowSec)
    const reportedFail = agent?.upgrade?.step === 'failed'
    // "requested" sin reportes del agente tras el timeout: agente legacy o
    // colgado (los agentes con #284 reportan "downloading" enseguida).
    const staleRequested =
      !queued && step?.step === 'requested' && nowSec - step.ts >= UPGRADE_TIMEOUT_MS / 1000
    const lastNewsMs = Math.max(startedAt, (agent?.upgrade?.ts ?? 0) * 1000)
    // Los encolados esperan la reconexión del SSE del agente (backoff legacy
    // hasta 5 min): su timeout es generoso, no los 25 s de un envío directo.
    const timedOut =
      !done && !reportedFail && !step && Date.now() - lastNewsMs >= (queued ? QUEUED_TIMEOUT_MS : UPGRADE_TIMEOUT_MS)
    const status = done ? 'done' : reportedFail || staleRequested || timedOut ? 'failed' : 'waiting'
    // Resumen del recorrido (pasos + duración total) para las filas ya
    // resueltas: en LAN el upgrade es sub-segundo y el panel en vivo no
    // alcanza a muestrear los pasos; el resumen sí informa (#284).
    const hist = agent?.upgrade?.steps ?? []
    const first = hist[0]
    const last = hist[hist.length - 1]
    const durSec = first && last && hist.length > 1 && done ? Math.max(1, last.ts - first.ts) : 0
    return { slug, status, version: agent?.version ?? '…', step, reportedFail, stepCount: hist.length, durSec }
  })
  const upgradeDone = upgradeProgress.filter((p) => p.status === 'done').length
  const upgradeFailed = upgradeProgress.filter((p) => p.status === 'failed').length
  const upgradeWaiting = upgradeProgress.filter((p) => p.status === 'waiting').length
  const trackActive = upgradeTrack.length > 0 && upgradeWaiting > 0

  // Cuando todos los agentes se resolvieron (done o failed), limpiar el
  // seguimiento tras un breve lapso y dejar el mensaje final.
  useEffect(() => {
    if (upgradeTrack.length === 0 || upgradeWaiting > 0) return
    const timer = window.setTimeout(() => setUpgradeTrack([]), 4000)
    return () => window.clearTimeout(timer)
  }, [upgradeWaiting, upgradeTrack.length])

  // Tick cada segundo mientras haya agentes en espera: fuerza el re-render
  // para que el timeout de UPGRADE_TIMEOUT_MS se evalúe en tiempo real (no
  // dependiendo del poll de agentes de 30 s). Sin esto, un agente que no
  // responde al comando "upgrade" se quedaría en "Actualizando…" hasta el
  // siguiente poll.
  const [, setTick] = useState(0)
  useEffect(() => {
    if (upgradeWaiting === 0) return
    const tick = window.setInterval(() => setTick((n) => n + 1), 1000)
    return () => window.clearInterval(tick)
  }, [upgradeWaiting])

  const online = routers.filter((r) => r.status === 'online').length
  const warned = routers.filter((r) => r.status === 'warn').length

  // #2269: agrupación visual por sitio. Solo cuando alguna unidad tiene sitio;
  // si todas están sin sitio el aspecto no cambia. Sitios en orden alfabético,
  // "Sin sitio" al final.
  const siteGroups = useMemo(() => {
    if (!routers.some((r) => r.site && r.site.trim() !== '')) return null
    const map = new Map<string, typeof routers>()
    for (const r of routers) {
      const site = r.site?.trim() || ''
      const key = site || '\u0000' // centinela: va al final
      if (!map.has(key)) map.set(key, [])
      map.get(key)!.push(r)
    }
    return [...map.entries()]
      .sort(([a], [b]) => (a === '\u0000' ? 1 : b === '\u0000' ? -1 : a.localeCompare(b, numLocale())))
      .map(([key, list]) => ({ site: key === '\u0000' ? '' : key, routers: list }))
  }, [routers])

  // Deep-link #agentes: el botón "Actualizar agente" de las alertas navega a
  // /routers#agentes; al montar, bajamos hasta la sección de la flota.
  useEffect(() => {
    if (window.location.hash !== '#agentes') return
    const t = window.setTimeout(() => {
      document.getElementById('agentes')?.scrollIntoView({ behavior: 'smooth', block: 'start' })
    }, 150)
    return () => window.clearTimeout(t)
  }, [])

  return (
    <div className="space-y-4 md:space-y-5">
      {/* ① Page header */}
      <header>
        <div className="flex flex-wrap items-end justify-between gap-x-4 gap-y-3">
          <motion.div
            initial={reduce ? false : { opacity: 0, y: 12 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.25, ease: 'easeOut', delay: 0.06 }}
          >
  <motion.nav
            initial={reduce ? false : { opacity: 0, y: 12 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.25, ease: 'easeOut' }}
            aria-label={t('common.breadcrumb')}
            className="mb-1 flex items-center gap-1 text-caption text-text-muted"
          >
            <Link to="/" className="transition-colors hover:text-accent">{t('common.home')}</Link>
            <ChevronRight className="h-3 w-3" strokeWidth={1.75} aria-hidden />
            <span className="text-text-secondary">{t('nav.routers')}</span>
          </motion.nav>
            <p className="mt-0.5 text-sm text-text-secondary">
              {t('routers.summary', { total: routers.length, online, warnings: warned })}
            </p>
          </motion.div>
          <motion.div
            initial={reduce ? false : { opacity: 0, y: 12 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.25, ease: 'easeOut', delay: 0.12 }}
            className="flex items-center gap-3"
          >
            {/* Estado agregado: 3 online + 1 aviso */}
            <span className="inline-flex items-center gap-1.5 rounded-full border border-border bg-surface px-3 py-1.5" aria-label={t('routers.statusAria', { online, warnings: warned })}>
              {routers.map((r, i) => (
                <motion.span
                  key={r.id}
                  initial={reduce ? false : { scale: 0 }}
                  animate={{ scale: 1 }}
                  transition={{ duration: 0.2, delay: 0.2 + i * 0.1 }}
                  className="relative flex h-2 w-2"
                >
                  {r.status === 'warn' && (
                    <span className="absolute inline-flex h-full w-full rounded-full bg-warn opacity-75 animate-ping-soft" />
                  )}
                  <span className={cn('relative inline-flex h-2 w-2 rounded-full', r.status === 'online' ? 'bg-ok' : r.status === 'warn' ? 'bg-warn' : 'bg-danger')} />
                </motion.span>
              ))}
              <span className="ml-1 text-caption font-medium text-text-secondary">{online}/{routers.length} online</span>
            </span>
            <button
              onClick={handleRefresh}
              aria-label={t('common.refresh')}
              title={t('common.refresh')}
              className="inline-flex h-9 w-9 items-center justify-center rounded-lg border border-border bg-surface text-text-secondary transition-colors hover:border-accent/40 hover:text-accent"
            >
              <RefreshCw className={cn('h-4 w-4 transition-transform duration-500', spinning && 'rotate-[360deg]')} strokeWidth={1.75} />
            </button>
            {pendingAgents > 0 && (
              <span className="inline-flex items-center gap-2 rounded-full border border-warn/40 bg-warn/10 px-3 py-1.5">
                <span className="inline-flex items-center gap-1.5 text-caption font-medium text-warn">
                  <Rocket className="h-3.5 w-3.5" strokeWidth={1.75} />
                  {t('routers.upgradeAllHint', { count: pendingAgents })}
                </span>
                <button
                  onClick={() => setConfirmOpen(true)}
                  disabled={upgrading}
                  className="inline-flex items-center gap-1 rounded-full bg-warn px-2.5 py-1 text-[11px] font-semibold text-canvas transition-opacity hover:opacity-90 disabled:opacity-50"
                >
                  {upgrading ? t('routers.upgradingAll') : t('routers.upgradeAllShort')}
                </button>
              </span>
            )}
            <span className="hidden text-caption text-text-muted sm:inline">{t('common.updatedAgo')}</span>
          </motion.div>
        </div>
        {upgradeMsg && <p className="mt-1 text-caption text-text-secondary">{upgradeMsg}</p>}
      </header>

      {/* Panel de progreso de actualización de flota */}
      {upgradeTrack.length > 0 && (
        <motion.section
          initial={reduce ? false : { opacity: 0, y: 12 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.25, ease: 'easeOut' }}
          className="rounded-2xl border border-accent/30 bg-accent/5 p-4 md:p-5"
          aria-label={t('routers.upgradeProgressAria')}
        >
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex items-center gap-2.5">
              <Rocket className={cn('h-4 w-4', trackActive ? 'text-accent animate-pulse' : upgradeFailed > 0 ? 'text-danger' : 'text-ok')} strokeWidth={1.75} />
              <span className="text-sm font-semibold text-text-primary">
                {trackActive
                  ? t('routers.upgradeProgress', { done: upgradeDone, total: upgradeTrack.length })
                  : upgradeFailed > 0
                    ? t('routers.upgradeProgressFailed', { failed: upgradeFailed, done: upgradeDone, total: upgradeTrack.length })
                    : t('routers.upgradeProgressDone', { total: upgradeTrack.length })}
              </span>
            </div>
            <button
              onClick={() => setUpgradeTrack([])}
              className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-border px-3 text-caption font-medium text-text-secondary transition-colors hover:border-accent/40 hover:text-accent"
            >
              {t('routers.upgradeClose')}
            </button>
          </div>
          <ul className="mt-3 space-y-2">
            {upgradeProgress.map((p) => (
              <li key={p.slug} className="flex items-center gap-2.5">
                <span
                  className={cn(
                    'h-2 w-2 shrink-0 rounded-full',
                    p.status === 'done' ? 'bg-ok' : p.status === 'failed' ? 'bg-danger' : 'bg-accent animate-pulse',
                  )}
                />
                <span className="min-w-0 flex-1 truncate font-mono text-caption text-text-secondary">{p.slug}</span>
                <span className={cn('text-caption', p.status === 'done' ? 'text-ok' : p.status === 'failed' ? 'text-danger' : 'text-text-muted')}>
                  {p.status === 'done'
                    ? p.stepCount > 1
                      ? t('routers.upgradeUpdatedDetail', { count: p.stepCount, secs: p.durSec })
                      : t('routers.upgradeUpdated')
                    : p.status === 'failed'
                      ? p.reportedFail
                        ? t('routers.agent.upgradeFail')
                        : t('routers.upgradeFailed')
                      : p.step
                        ? `${upgradeStepText(p.step, t)} · ${upgradeElapsed(p.step, nowSec)}`
                        : t('routers.upgradeWaiting')}
                </span>
              </li>
            ))}
          </ul>
        </motion.section>
      )}

      {/* ② Fleet cards 2×2 */}
      {siteGroups ? (
        <div className="space-y-5">
          {siteGroups.map((group) => (
            <section key={group.site || '\u0000'}>
              <h2 className="mb-3 flex items-center gap-2 text-label font-semibold uppercase tracking-[0.06em] text-text-muted">
                <span className="h-px flex-1 bg-border" />
                {group.site || t('routers.noSite')}
                <span className="h-px flex-1 bg-border" />
              </h2>
              <div className="grid grid-cols-1 gap-4 md:gap-5 lg:grid-cols-2">
                {group.routers.map((r, i) => (
                  <FleetCard key={r.id} router={r} index={i} refreshKey={refreshKey} />
                ))}
              </div>
            </section>
          ))}
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-4 md:gap-5 lg:grid-cols-2">
          {routers.map((r, i) => (
            <FleetCard key={r.id} router={r} index={i} refreshKey={refreshKey} />
          ))}
        </div>
      )}

      {/* ③ Tabla comparativa */}
      <FleetTable refreshKey={refreshKey} />

      {/* ④ Flota de agentes nativos (#245, reubicada aquí por #284).
          Ancla #agentes: destino del botón "Actualizar agente" de las alertas. */}
      <div id="agentes" className="scroll-mt-20">
        <AgentsSection />
      </div>

      {/* Confirmación in-app del upgrade de flota */}
      <AlertDialog open={confirmOpen} onOpenChange={setConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('routers.upgradeAllTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('routers.upgradeAllConfirm', { count: pendingAgents })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={upgrading}>{t('routers.upgradeCancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={(e) => {
                e.preventDefault()
                void handleUpgradeAll()
              }}
              disabled={upgrading}
            >
              <Rocket className="mr-1.5 h-4 w-4" strokeWidth={2} />
              {upgrading ? t('routers.upgradingAll') : t('routers.upgradeAllShort')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
