import { Link } from 'react-router'
import { AlertTriangle, Cable, Clock, Cpu, Globe, MemoryStick, Router as RouterIcon, ShieldAlert, Thermometer, Users, Wifi } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { motion, useReducedMotion } from 'framer-motion'
import { Area, AreaChart, ResponsiveContainer, Tooltip } from 'recharts'
import { useTranslation } from 'react-i18next'
import { fmtUptime, osBadge } from '@/i18n'
import type { Router } from '@/data/mock'
import { fmtRate } from '@/components/routers/PortSeriesChart'
import { HealthRing } from '@/components/HealthRing'
import { MetricBar } from '@/components/MetricBar'
import { StatusPill } from '@/components/StatusPill'
import { AgentBadge } from '@/components/routers/AgentBadge'
import { useAgentFor } from '@/hooks/useAgentFor'
import { getRouterExtras } from '@/components/routers/routerExtras'
import { EMPTY_EXTRAS, useNetPulse } from '@/data/DataProvider'
import { fmtTemp, useTempUnit } from '@/lib/temperature'
import { cn } from '@/lib/utils'

function MetricRow({
  icon: Icon,
  label,
  value,
  pct,
  hot = false,
  title,
}: {
  icon: LucideIcon
  label: string
  value: string
  pct: number
  hot?: boolean
  title?: string
}) {
  return (
    <div
      className={cn('flex items-center gap-3', hot && 'rounded-lg bg-warn/10 px-2 py-1.5 -mx-2')}
      title={title}
    >
      <Icon className={cn('h-4 w-4 shrink-0', hot ? 'text-warn' : 'text-text-muted')} strokeWidth={1.75} />
      <span className={cn('w-28 shrink-0 whitespace-nowrap text-caption font-medium uppercase tracking-[0.04em]', hot ? 'text-warn' : 'text-text-muted')}>
        {label}
      </span>
      <MetricBar value={pct} className="min-w-0 flex-1" />
      <span className={cn('w-16 shrink-0 whitespace-nowrap text-right font-mono text-mono-sm', hot ? 'text-warn' : 'text-text-primary')}>
        {value}
      </span>
    </div>
  )
}

interface FleetCardProps {
  router: Router
  index?: number
  /** Cambia al pulsar "Actualizar": re-anima barras */
  refreshKey?: number
}

/** Tooltip del mini-gráfico de tráfico 24h: hora + valor con su unidad. */
function TrafficTooltip({
  active,
  payload,
  unit,
}: {
  active?: boolean
  payload?: { payload?: { t: string; v: number } }[]
  unit: 'fps' | 'bps'
}) {
  if (!active || !payload?.length || !payload[0]?.payload) return null
  const p = payload[0].payload
  return (
    <div className="rounded-[10px] border border-border-strong bg-elevated px-3 py-2 shadow-lg">
      <div className="mb-0.5 font-mono text-caption text-text-muted">{p.t}</div>
      <div className="font-mono text-mono-sm text-text-primary">
        {unit === 'fps' ? fmtRate('fps', p.v) : `${p.v >= 10 ? p.v.toFixed(0) : p.v.toFixed(1)} Mbps`}
      </div>
    </div>
  )
}

/** FleetCard grande de /routers (routers.md §②) */
export function FleetCard({ router, index = 0, refreshKey = 0 }: FleetCardProps) {
  const { t } = useTranslation()
  const { isDemo, serverUptimeSec, adguard } = useNetPulse()
  const [tempUnit] = useTempUnit()
  const agent = useAgentFor(router.id)
  // #887: período de gracia post-arranque del server. Justo tras un reinicio
  // los agentes aún no han vuelto a empujar (push cada 15 s + reconexión SSE)
  // y no es honesto gritar "agente caído / reinstalar": se muestra un aviso
  // suave de espera. Pasado el grace, el banner drástico de siempre.
  const STARTUP_GRACE_SEC = 90
  const inStartupGrace = (serverUptimeSec ?? Number.MAX_SAFE_INTEGER) < STARTUP_GRACE_SEC
  const extras = isDemo ? getRouterExtras(router.id) : EMPTY_EXTRAS
  const warn = router.status === 'warn'
  const osLabel = osBadge(router.type)
  const isOpenWrt = osLabel !== ''
  const agentDown = isOpenWrt && agent !== undefined && !agent.fresh
  const agentMissing = isOpenWrt && agent === undefined && router.agentOnly
  const reduce = useReducedMotion()
  // El gateway real lo marca el server (roleBadge 'Principal'): su tarjeta
  // lleva la pill verde "puerta de enlace", el tile en acento y su modelo.
  const isPrimary = router.roleBadge === 'Principal'
  // Sparkline 24h (buckets horarios, último = hora actual). Etiqueta cada
  // punto con su hora para el tooltip (#654).
  const traffic = router.sparkline.map((v, i) => {
    const d = new Date()
    d.setMinutes(0, 0, 0)
    d.setHours(d.getHours() - (router.sparkline.length - 1 - i))
    return { t: d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }), v }
  })
  // Fuentes sin throughput bps (switch beacon, #648) dibujan el sparkline
  // como frames/s agregados; el resto, Mbps. Un managed-switch sondeado por
  // SNMP sí tiene contadores de bytes → bps (#661).
  const trafficUnit: 'fps' | 'bps' = router.snmpEnabled
    ? 'bps'
    : router.vitalsAvailable === false
      ? 'fps'
      : 'bps'

  return (
    <motion.article
      initial={reduce ? false : { opacity: 0, y: 24 }}
      animate={{ opacity: 1, y: 0 }}
      transition={{ type: 'spring', stiffness: 240, damping: 26, delay: index * 0.1 }}
      className="h-full"
    >
      <Link
        to={`/routers/${router.id}`}
        aria-label={t('common.viewDetail', { name: router.name })}
        className={cn(
          'group relative flex h-full flex-col overflow-hidden rounded-2xl border bg-surface p-6 transition-all duration-150',
          'hover:-translate-y-[3px] hover:border-accent/40',
          warn ? 'border-warn/50 shadow-glow-warn' : 'border-border',
        )}
      >
        {/* Banner interno de aviso (Patio) */}
        {warn && (
          <div className="mb-4 -mx-6 -mt-6 flex items-center gap-2 border-b border-warn/30 bg-warn/10 px-6 py-2.5">
            <AlertTriangle className="h-4 w-4 shrink-0 text-warn" strokeWidth={1.75} />
            <span className="text-caption font-semibold text-warn">
              {t('routers.highTemp', { temp: fmtTemp(router.temp, tempUnit) })}
            </span>
          </div>
        )}

        {/* Banner de agente caído (el router tiene agente registrado pero no
            responde). Durante la gracia post-arranque (#887) se suaviza: es
            normal que los agentes aún no hayan vuelto a empujar. */}
        {agentDown && inStartupGrace && (
          <div className="mb-4 -mx-6 -mt-6 flex items-center gap-2 border-b border-border bg-elevated px-6 py-2.5">
            <Clock className="h-4 w-4 shrink-0 animate-pulse text-text-muted" strokeWidth={1.75} />
            <span className="text-caption font-semibold text-text-muted">
              {t('routers.agent.warmingBanner')}
            </span>
          </div>
        )}
        {agentDown && !inStartupGrace && (
          <div className="mb-4 -mx-6 -mt-6 flex items-center gap-2 border-b border-warn/30 bg-warn/10 px-6 py-2.5">
            <AlertTriangle className="h-4 w-4 shrink-0 text-warn" strokeWidth={1.75} />
            <span className="text-caption font-semibold text-warn">{t('routers.agent.downBanner')}</span>
          </div>
        )}

        {/* Banner de agente no instalado (router agent-only sin agente registrado) */}
        {agentMissing && (
          <div className="mb-4 -mx-6 -mt-6 flex items-center gap-2 border-b border-danger/30 bg-danger/10 px-6 py-2.5">
            <AlertTriangle className="h-4 w-4 shrink-0 text-danger" strokeWidth={1.75} />
            <span className="text-caption font-semibold text-danger">{t('routers.agent.notInstalledBanner')}</span>
          </div>
        )}

        {/* Fila superior */}
        <div className="flex items-start justify-between gap-4">
          <div className="flex min-w-0 items-center gap-3.5">
            <motion.div
              layoutId={`router-tile-${router.id}`}
              className={cn(
                'flex h-11 w-11 shrink-0 items-center justify-center rounded-xl',
                isPrimary
                  ? 'bg-gradient-to-br from-accent to-tunnel text-canvas'
                  : 'bg-accent-soft text-accent',
              )}
            >
              <RouterIcon className="h-[22px] w-[22px]" strokeWidth={1.75} />
            </motion.div>
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                <h3 className="truncate font-display text-h2 text-text-primary">{router.name}</h3>
                {isPrimary && <StatusPill tone="ok" label={t('routers.mainGateway')} />}
                {router.defaultRoute && (
                  <span
                    title={`${t('routers.internetExit')}: ${router.defaultRoute}`}
                    className="inline-flex items-center gap-1 rounded-full bg-ok/10 px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-ok"
                  >
                    <Globe className="h-3 w-3" strokeWidth={1.75} />
                    WAN
                  </span>
                )}
                
                {router.subnetShared && router.subnetShared.length > 0 && (
                  <span
                    title={`${t('routers.subnetShared')}: ${router.subnetShared.join(', ')}`}
                    className="inline-flex items-center gap-1 rounded-full bg-warn/10 px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-warn"
                  >
                    <ShieldAlert className="h-3 w-3" strokeWidth={1.75} />
                    LAN
                  </span>
                )}
                
                {router.securityAdvisory && (
                  <span
                    title={t('routers.securityAdvisory')}
                    className="inline-flex items-center gap-1 rounded-full bg-warn/10 px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-warn"
                  >
                    <ShieldAlert className="h-3 w-3" strokeWidth={1.75} />
                    CVE
                  </span>
                )}
                <AgentBadge agent={agent} agentOnly={router.agentOnly} deviceType={router.type} />
              </div>
              <div className="truncate text-caption text-text-muted">
                {router.type === 'managed-switch'
                  ? (router.model || 'Switch')
                  : isPrimary
                    ? router.model
                    : osLabel
                      ? `${osLabel} · ${router.modelShort}`
                      : router.modelShort}
              </div>
              {isPrimary && router.type !== 'managed-switch' && (
                <div className="mt-1.5 inline-flex items-center gap-1.5 rounded-full bg-elevated px-2 py-0.5">
                  {/* #1136: el punto AdGuard solo con AdGuard configurado. */}
                  {adguard.host && (
                    <>
                      <span className="h-1.5 w-1.5 rounded-full bg-ok" />
                      <span className="text-[10px] font-semibold uppercase tracking-wide text-text-secondary">AdGuard</span>
                    </>
                  )}
                  <span className="h-1.5 w-1.5 rounded-full bg-tunnel" />
                  <span className="text-[10px] font-semibold uppercase tracking-wide text-text-secondary">WireGuard</span>
                </div>
              )}
            </div>
          </div>
          <div className="flex shrink-0 flex-col items-center gap-1.5">
            <motion.div layoutId={`router-ring-${router.id}`}>
              <HealthRing
                value={router.health}
                size={72}
                stroke={6}
                variant="status"
                status={router.status}
                delay={0.2 + index * 0.1}
                ariaLabel={t('common.healthOf', { name: router.name, health: router.health })}
                center={
                  <span className="kpi-value text-lg font-bold text-text-primary">{router.health}</span>
                }
              />
            </motion.div>
            <StatusPill
              tone={router.status === 'online' ? 'ok' : router.status === 'warn' ? 'warn' : router.status === 'paused' ? 'muted' : 'danger'}
              label={t(`common.status.${router.status}`)}
              pulse={router.status !== 'online' && router.status !== 'paused'}
            />
          </div>
        </div>

        {/* Fila identidad */}
        <div className="mt-4 grid grid-cols-2 gap-x-4 gap-y-1.5 rounded-xl bg-elevated/60 px-3.5 py-3">
          {[
            ['IP', router.ip],
            ['MAC', router.mac ?? extras.mac],
            ['Firmware', router.firmware ?? (extras.firmwareBase ? `${extras.firmware} / ${extras.firmwareBase}` : extras.firmware)],
            ['Uptime', fmtUptime(router.uptime)],
          ].map(([k, v]) => (
            <div key={k} className="min-w-0">
              <span className="text-[10px] font-medium uppercase tracking-[0.06em] text-text-muted">{k}</span>
              <div
                className="truncate font-mono text-mono-sm text-text-secondary"
                title={k === 'Firmware' && extras.firmwareAvailable ? t('routers.firmwareAvailable', { version: extras.firmwareAvailable }) : undefined}
              >
                {v}
                {k === 'Firmware' && router.firmwareOutdated && (
                  <span
                    className="ml-1.5 rounded-full bg-warn/10 px-1.5 py-0.5 text-[10px] font-semibold text-warn"
                    title={router.firmwareTarget ? t('routers.firmwareTargetHint', { target: router.firmwareTarget }) : undefined}
                  >
                    {t('routers.firmwareOutdated')}
                  </span>
                )}
                {k === 'Firmware' && router.firmwareSeriesEol && (
                  <span
                    className="ml-1.5 rounded-full bg-warn/10 px-1.5 py-0.5 text-[10px] font-semibold text-warn"
                    title={t('routers.firmwareEolHint', { series: router.firmwareSeriesEol })}
                  >
                    {t('routers.firmwareEolBadge', { series: router.firmwareSeriesEol })}
                  </span>
                )}
                {k === 'Firmware' && extras.firmwareAvailable && (
                  <span className="ml-1.5 rounded-full bg-warn/10 px-1.5 py-0.5 text-[10px] font-semibold text-warn">
                    {extras.firmwareAvailable}
                  </span>
                )}
              </div>
            </div>
          ))}
        </div>

        {/* Métricas con barras (#441: sin pintar para fuentes sin vitals) */}
        <div key={refreshKey} className="mt-4 space-y-2.5">
          {router.vitalsAvailable === false ? (
            <p className="text-caption text-text-muted" title={t('routers.noVitalsTip')}>
              {t('routers.noVitals')}
            </p>
          ) : (
            <>
              {router.cpu !== null && <MetricRow icon={Cpu} label="CPU" value={`${router.cpu} %`} pct={router.cpu ?? 0} hot={router.hotMetric === 'cpu'} />}
              {router.ram !== null && <MetricRow icon={MemoryStick} label={t('common.memory')} value={`${router.ram} %`} pct={router.ram ?? 0} hot={router.hotMetric === 'ram'} />}
              {router.temp !== null && (
                <MetricRow
                  icon={Thermometer}
                  label={t('common.temperature')}
                  value={fmtTemp(router.temp, tempUnit)}
                  pct={Math.min(100, ((router.temp ?? 0) / 90) * 100)}
                  hot={router.hotMetric === 'temp'}
                  title={router.hotMetric === 'temp' ? t('routers.tempThreshold', { value: fmtTemp(router.tempThreshold ?? 65, tempUnit) }) : undefined}
                />
              )}
            </>
          )}
        </div>

        {/* Mini-gráfico de tráfico 24h */}
        <div className="mt-4">
          <div className="mb-1 text-[10px] font-medium uppercase tracking-[0.06em] text-text-muted">{t('routers.traffic24h')}</div>
          <div className="h-16" role="img" aria-label={t('routers.trafficAria', { name: router.name })}>
            <ResponsiveContainer width="100%" height="100%">
              <AreaChart data={traffic} margin={{ top: 2, right: 0, bottom: 0, left: 0 }}>
                <defs>
                  <linearGradient id={`fleet-grad-${router.id}`} x1="0" y1="0" x2="0" y2="1">
                    <stop offset="0%" stopColor="#22D3EE" stopOpacity={0.25} />
                    <stop offset="100%" stopColor="#22D3EE" stopOpacity={0} />
                  </linearGradient>
                </defs>
                <Tooltip content={<TrafficTooltip unit={trafficUnit} />} cursor={{ stroke: 'rgb(var(--border-strong))', strokeWidth: 1 }} />
                <Area
                  // Curva suave, como la del tráfico WAN: el sparkline se lee
                  // de un vistazo y el escalón marcaba cada bucket como un
                  // peldaño sin aportar nada.
                  type="monotone"
                  dataKey="v"
                  stroke="#22D3EE"
                  strokeWidth={1.75}
                  fill={`url(#fleet-grad-${router.id})`}
                  dot={false}
                  activeDot={{ r: 3, strokeWidth: 0, fill: '#22D3EE' }}
                  animationDuration={800}
                  animationEasing="ease-out"
                />
              </AreaChart>
            </ResponsiveContainer>
          </div>
        </div>

        {/* Fila clientes (#645): desglose por banda solo cuando hay clientes
            en esa banda; un switch sin radios wifi no muestra pills de banda. */}
        {(() => {
          const bs = router.bandSplit ?? extras.bandSplit
          const bands: { key: string; label: string; n: number; Icon: typeof Wifi | typeof Cable }[] = [
            { key: '24', label: '2.4 GHz', n: bs.band24, Icon: Wifi },
            { key: '5', label: '5 GHz', n: bs.band5, Icon: Wifi },
            { key: '6', label: '6 GHz', n: bs.band6, Icon: Wifi },
            { key: 'cable', label: t('common.cable'), n: bs.cable, Icon: Cable },
          ].filter((b) => b.n > 0)
          if (router.clients === 0 && bands.length === 0) return null
          return (
            <div className="mt-4 flex flex-wrap items-center gap-2">
              <span className="inline-flex items-center gap-1.5 text-caption font-medium text-text-secondary">
                <Users className="h-3.5 w-3.5 text-text-muted" strokeWidth={1.75} />
                {t('common.clientsCount', { count: router.clients })}
              </span>
              {bands.map((b) => (
                <span
                  key={b.key}
                  className="inline-flex items-center gap-1 rounded-full bg-elevated px-2 py-0.5 text-caption text-text-secondary"
                >
                  <b.Icon className="h-3 w-3 text-text-muted" strokeWidth={1.75} /> {b.label} · {b.n}
                </span>
              ))}
            </div>
          )
        })()}
      </Link>
    </motion.article>
  )
}
