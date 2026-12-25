import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { AlertTriangle, RadioTower } from 'lucide-react'
import { CartesianGrid, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { LoadError } from '@/components/LoadError'
import { SectionHeader } from '@/components/SectionHeader'
import { StatusPill, type PillTone } from '@/components/StatusPill'
import { demoModemSeries } from '@/components/routers/modemDemo'
import { useNetPulse } from '@/data/DataProvider'
import { fmtEs } from '@/data/mock'
import type { ModemInfo, ModemPoint, ModemSignal } from '@/data/types'
import { dateLocale, fmtSeenAgo } from '@/i18n'
import { carrierBand, carrierTech, signalQuality, withGaps, type ModemTech, type SignalQuality } from '@/lib/modem'
import { fmtTemp, useTempUnit } from '@/lib/temperature'
import { cn } from '@/lib/utils'

const QUALITY_TONE: Record<SignalQuality, PillTone> = { excellent: 'ok', good: 'ok', fair: 'warn', weak: 'danger' }

const TECHS: { id: ModemTech; label: string; color: string }[] = [
  { id: 'lte', label: 'LTE', color: '#22D3EE' },
  { id: 'nr', label: '5G', color: '#A78BFA' },
]

type Metric = 'rsrpDbm' | 'sinrDb' | 'rsrqDb' | 'rssiDbm' | 'widthMhz'
const METRICS: { id: Metric; label?: string; unit: string }[] = [
  { id: 'rsrpDbm', label: 'RSRP', unit: 'dBm' },
  { id: 'sinrDb', label: 'SINR', unit: 'dB' },
  { id: 'rsrqDb', label: 'RSRQ', unit: 'dB' },
  { id: 'rssiDbm', label: 'RSSI', unit: 'dBm' },
  { id: 'widthMhz', unit: 'MHz' },
]

const DAY = 24 * 3600
const RANGES = { '24h': DAY, '7d': 7 * DAY, '30d': 30 * DAY, '12m': 365 * DAY }
type Range = keyof typeof RANGES

/** Older than this and the figures no longer describe the line right now. */
const STALE_MS = 15 * 60 * 1000

const num = (v: number, unit: string) => `${fmtEs(v, Number.isInteger(v) ? 0 : 1)} ${unit}`

function Segmented<T extends string>({ items, value, onChange, label }: {
  items: { id: T; label: string }[]
  value: T
  onChange: (v: T) => void
  label: string
}) {
  return (
    <div role="group" aria-label={label} className="flex gap-0.5 rounded-lg border border-border bg-elevated p-0.5">
      {items.map((it) => (
        <button
          key={it.id}
          type="button"
          aria-pressed={value === it.id}
          onClick={() => onChange(it.id)}
          className={cn(
            'rounded px-1.5 py-0.5 text-[10px] font-medium transition-colors',
            value === it.id ? 'bg-accent/15 text-accent' : 'text-text-muted hover:bg-canvas hover:text-text-secondary',
          )}
        >
          {it.label}
        </button>
      ))}
    </div>
  )
}

function SignalCard({ tech, color, cell }: { tech: string; color: string; cell: ModemSignal }) {
  const { t } = useTranslation()
  const quality = signalQuality(cell.rsrpDbm)
  const band = cell.band ? `${tech === '5G' ? 'n' : 'B'}${cell.band}` : ''
  const where = [band, cell.widthMhz ? num(cell.widthMhz, 'MHz') : '', cell.pci ? `PCI ${cell.pci}` : '']
  return (
    <div className="rounded-xl border border-border/60 bg-elevated/30 p-4">
      <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
        <span className="h-2 w-2 shrink-0 rounded-full" style={{ backgroundColor: color }} aria-hidden="true" />
        <span className="font-semibold text-text-primary">{tech}</span>
        <span className="font-mono text-caption text-text-muted">{where.filter(Boolean).join(' · ')}</span>
        <span className="flex-1" />
        {quality && <StatusPill tone={QUALITY_TONE[quality]} label={t(`routerDetail.modem.quality.${quality}`)} />}
      </div>
      <dl className="mt-3 grid grid-cols-2 gap-3 sm:grid-cols-4">
        {METRICS.filter((m) => m.label).map((m) => {
          const v = cell[m.id]
          return (
            <div key={m.id} title={t(`routerDetail.modem.metricHint.${m.id}`)}>
              <dt className="text-label uppercase text-text-muted">{m.label}</dt>
              <dd className="mt-0.5 font-mono text-mono-sm font-semibold text-text-primary">
                {v === undefined ? '-' : num(v, m.unit)}
              </dd>
            </div>
          )
        })}
      </dl>
    </div>
  )
}

function Carriers({ modem }: { modem: ModemInfo }) {
  const { t } = useTranslation()
  const carriers = modem.carriers ?? []
  if (carriers.length === 0) return null
  const totals = TECHS.map(({ id, label }) => {
    const mhz = carriers.reduce((sum, c) => sum + (c.active && carrierTech(c) === id ? (c.widthMhz ?? 0) : 0), 0)
    return mhz > 0 ? `${label} ${num(mhz, 'MHz')}` : ''
  }).filter(Boolean)
  return (
    <div className="mt-4">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <span className="text-label uppercase text-text-muted">{t('routerDetail.modem.carriers')}</span>
        <span className="font-mono text-caption text-text-secondary">{totals.join(' · ')}</span>
      </div>
      <ul className="mt-2 flex flex-wrap gap-2">
        {carriers.map((c, i) => (
          <li
            key={`${c.rat}-${c.arfcn}-${c.pci}-${i}`}
            className={cn(
              'flex items-center gap-1.5 rounded-lg border px-2.5 py-1 text-caption',
              c.active ? 'border-border-strong text-text-primary' : 'border-dashed border-border text-text-muted',
            )}
          >
            <span className="font-mono font-semibold">{carrierBand(c, modem)}</span>
            {c.widthMhz ? <span className="font-mono">{num(c.widthMhz, 'MHz')}</span> : null}
            {c.role === 'PCC' && <span className="text-text-muted">{t('routerDetail.modem.primary')}</span>}
            {!c.active && <span>{t('routerDetail.modem.inactive')}</span>}
          </li>
        ))}
      </ul>
    </div>
  )
}

function History({ routerId, modem }: { routerId: string; modem: string }) {
  const { t } = useTranslation()
  const { isDemo } = useNetPulse()
  const [range, setRange] = useState<Range>('24h')
  const [metric, setMetric] = useState<Metric>('rsrpDbm')
  const [points, setPoints] = useState<ModemPoint[] | null>(null)
  const [failed, setFailed] = useState(false)
  // Only the last request counts: a late answer must not replace a newer one.
  const reqRef = useRef(0)

  const load = useCallback(async () => {
    const req = ++reqRef.current
    setFailed(false)
    if (isDemo) {
      setPoints(demoModemSeries(RANGES[range]))
      return
    }
    setPoints(null)
    try {
      const to = Math.floor(Date.now() / 1000)
      const res = await fetch(
        `/api/routers/${encodeURIComponent(routerId)}/modems/${encodeURIComponent(modem)}/series?from=${to - RANGES[range]}&to=${to}`,
      )
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      const json = (await res.json()) as { points?: ModemPoint[] }
      if (req === reqRef.current) setPoints(json.points ?? [])
    } catch {
      if (req === reqRef.current) setFailed(true)
    }
  }, [routerId, modem, range, isDemo])

  useEffect(() => {
    void load()
  }, [load])

  const data = useMemo(
    () => withGaps(points ?? []).map((p) => ({ ts: p.ts, lte: p.lte?.[metric], nr: p.nr?.[metric] })),
    [points, metric],
  )
  const shown = TECHS.filter(({ id }) => data.some((p) => p[id] !== undefined))
  const { unit } = METRICS.find((m) => m.id === metric)!
  const time = (ts: number, long = false) =>
    range === '24h'
      ? new Date(ts).toLocaleTimeString(dateLocale(), { hour: '2-digit', minute: '2-digit' })
      : new Date(ts).toLocaleString(dateLocale(), {
          day: 'numeric',
          month: 'short',
          ...(long && range !== '12m' ? { hour: '2-digit', minute: '2-digit' } : {}),
        })
  const box = 'mt-3 flex h-48 items-center justify-center rounded-xl border border-border/60 bg-elevated/30'

  return (
    <div className="mt-5 border-t border-border pt-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Segmented
          label={t('routerDetail.modem.metric')}
          items={METRICS.map((m) => ({ id: m.id, label: m.label ?? t('routerDetail.modem.width') }))}
          value={metric}
          onChange={setMetric}
        />
        <Segmented
          label={t('routerDetail.modem.range')}
          items={(Object.keys(RANGES) as Range[]).map((r) => ({ id: r, label: r }))}
          value={range}
          onChange={setRange}
        />
      </div>
      <p className="mt-2 text-caption text-text-muted">{t(`routerDetail.modem.metricHint.${metric}`)}</p>
      {failed ? (
        <LoadError onRetry={() => void load()} className={box} />
      ) : points === null ? (
        <div className={cn(box, 'text-caption text-text-muted')}>...</div>
      ) : shown.length === 0 || data.length < 2 ? (
        <div className={cn(box, 'px-4 text-center text-caption text-text-muted')}>{t('routerDetail.modem.noHistory')}</div>
      ) : (
        <>
          <div className="mt-3 h-48" role="img" aria-label={t('routerDetail.modem.historyAria')}>
            <ResponsiveContainer width="100%" height="100%">
              <LineChart data={data} margin={{ top: 4, right: 4, bottom: 0, left: 0 }}>
                <CartesianGrid vertical={false} stroke="rgb(var(--border) / 0.5)" strokeDasharray="3 6" />
                <XAxis
                  dataKey="ts"
                  type="number"
                  scale="time"
                  domain={['dataMin', 'dataMax']}
                  tickFormatter={(ts: number) => time(ts)}
                  tickLine={false}
                  axisLine={false}
                  minTickGap={48}
                  tick={{ fill: 'rgb(var(--text-muted))', fontSize: 10 }}
                />
                <YAxis
                  width={40}
                  domain={metric === 'widthMhz' ? [0, 'auto'] : ['auto', 'auto']}
                  tickLine={false}
                  axisLine={false}
                  allowDecimals={false}
                  tick={{ fill: 'rgb(var(--text-muted))', fontSize: 10 }}
                />
                <Tooltip
                  cursor={{ stroke: 'rgb(var(--border-strong))', strokeWidth: 1 }}
                  content={({ active, payload, label }) =>
                    active && payload?.length ? (
                      <div className="rounded-[10px] border border-border-strong bg-elevated px-3 py-2 shadow-lg">
                        <div className="mb-1 font-mono text-caption text-text-muted">{time(Number(label), true)}</div>
                        {payload.map((p) => (
                          <div key={String(p.dataKey)} className="flex items-center gap-2 font-mono text-mono-sm text-text-primary">
                            <span className="h-2 w-2 rounded-full" style={{ backgroundColor: p.color }} />
                            {p.name} {num(Number(p.value), unit)}
                          </div>
                        ))}
                      </div>
                    ) : null
                  }
                />
                {shown.map(({ id, label, color }) => (
                  <Line
                    key={id}
                    type={metric === 'widthMhz' ? 'stepAfter' : 'linear'}
                    dataKey={id}
                    name={label}
                    stroke={color}
                    strokeWidth={1.75}
                    dot={false}
                    activeDot={{ r: 3, strokeWidth: 0 }}
                    isAnimationActive={false}
                  />
                ))}
              </LineChart>
            </ResponsiveContainer>
          </div>
          <div className="mt-1 flex gap-3 text-caption text-text-secondary">
            {shown.map(({ id, label, color }) => (
              <span key={id} className="inline-flex items-center gap-1.5">
                <span className="h-2 w-2 rounded-full" style={{ backgroundColor: color }} /> {label}
              </span>
            ))}
          </div>
        </>
      )}
    </div>
  )
}

/** One mobile modem of the unit (#2408): the signal now, the carriers it adds
 *  up, and how the signal has been. Read-only. */
export function ModemPanel({ routerId, modem, readAt }: { routerId: string; modem: ModemInfo; readAt?: number }) {
  const { t } = useTranslation()
  const [tempUnit] = useTempUnit()
  const warnings = [
    modem.simBlocked ? t('routerDetail.modem.simBlocked', { reason: modem.simBlocked }) : '',
    modem.thermalMitigated ? t('routerDetail.modem.thermal') : '',
    readAt && Date.now() - readAt > STALE_MS ? t('routerDetail.modem.stale', { ago: fmtSeenAgo(readAt) }) : '',
  ].filter(Boolean)
  const facts = [
    [t('routerDetail.modem.model'), [modem.manufacturer, modem.model].filter(Boolean).join(' ')],
    ['SIM', modem.simName],
    ['APN', modem.apn],
    [t('routerDetail.modem.temperature'), modem.tempC === undefined ? '' : fmtTemp(modem.tempC, tempUnit)],
  ].filter((f) => f[1])
  const cells = TECHS.filter(({ id }) => modem.serving?.[id])

  return (
    <section className="rounded-2xl border border-border bg-surface p-5 md:p-6 lg:col-span-12">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <RadioTower className="h-4 w-4 text-text-muted" strokeWidth={1.75} aria-hidden="true" />
          <SectionHeader title={t('routerDetail.modem.title')} />
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {modem.roaming && <StatusPill tone="warn" label={t('routerDetail.modem.roaming')} />}
          {modem.rat && <StatusPill tone="accent" label={modem.rat} />}
          <StatusPill
            tone={modem.attached ? 'ok' : 'danger'}
            label={t(modem.attached ? 'routerDetail.modem.connected' : 'routerDetail.modem.disconnected')}
          />
        </div>
      </div>
      <p className="mt-1 text-caption text-text-muted">
        {[modem.operator, readAt ? t('routerDetail.modem.readAt', { ago: fmtSeenAgo(readAt) }) : ''].filter(Boolean).join(' · ')}
      </p>

      {warnings.map((w) => (
        <p key={w} className="mt-3 flex items-start gap-2 text-sm text-warn">
          <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" strokeWidth={1.75} aria-hidden="true" />
          {w}
        </p>
      ))}

      {cells.length > 0 ? (
        <div className={cn('mt-4 grid grid-cols-1 gap-3', cells.length > 1 && 'lg:grid-cols-2')}>
          {cells.map(({ id, label, color }) => (
            <SignalCard key={id} tech={label} color={color} cell={modem.serving![id]!} />
          ))}
        </div>
      ) : (
        <p className="mt-4 text-sm text-text-secondary">{t('routerDetail.modem.noSignal')}</p>
      )}
      <Carriers modem={modem} />
      <History routerId={routerId} modem={modem.name} />

      {facts.length > 0 && (
        <dl className="mt-4 grid grid-cols-2 gap-3 border-t border-border pt-4 md:grid-cols-4">
          {facts.map(([label, value]) => (
            <div key={label} className="min-w-0">
              <dt className="text-label uppercase text-text-muted">{label}</dt>
              <dd className="mt-0.5 truncate font-mono text-mono-sm font-semibold text-text-primary" title={value}>
                {value}
              </dd>
            </div>
          ))}
        </dl>
      )}
    </section>
  )
}
