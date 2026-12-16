/**
 * Insights de Reports (#2374): cronología de caídas, horas punta y mapa
 * semanal de presencia. Datos de los endpoints nuevos:
 *   GET /api/reports/outages?days=30&gapMin=15
 *   GET /api/reports/busiest?days=30&by=traffic|cpu|latency&n=5
 *   GET /api/reports/presence-week?days=14
 */
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Activity, CalendarClock, Wifi } from 'lucide-react'
import { fetchJson } from '@/lib/utils'
import { routerName } from '@/data/mock'

interface OutageHour {
  routerId: string
  startTs: number
  endTs: number
  durationMin: number
  lastLatencyMs?: number
  lastCpu?: number
  lastRam?: number
  latencyWasRising?: boolean
}

interface BusiestHour {
  hourMs: number
  trafficMbps: number
  cpu: number
  ram: number
  latencyMs: number | null
  routers: number
  samples: number
}

interface PresenceWeekCell {
  dow: number
  hour: number
  clientHours: number
  clients: number
}

function fmtDurationMin(m: number): string {
  const v = Math.round(m)
  if (v < 60) return `${v} min`
  const h = Math.floor(v / 60)
  const mm = v % 60
  return mm > 0 ? `${h} h ${mm} min` : `${h} h`
}

function cardClass(): string {
  return 'rounded-2xl border border-border bg-surface p-5 md:p-6'
}

export function InsightsReports() {
  return (
    <>
      <OutageTimelineSection />
      <div className="grid grid-cols-1 gap-4 md:gap-5 lg:grid-cols-2">
        <BusiestHoursSection />
        <PresenceWeekSection />
      </div>
    </>
  )
}

function OutageTimelineSection() {
  const { t, i18n } = useTranslation()
  const [days, setDays] = useState(30)
  const [items, setItems] = useState<OutageHour[]>([])
  const [status, setStatus] = useState<'loading' | 'ok' | 'error' | 'noapi'>('loading')

  useEffect(() => {
    let cancelled = false
    setStatus('loading')
    fetchJson<{ items: OutageHour[] }>(`/api/reports/outages?days=${days}`).then((res) => {
      if (cancelled) return
      if (res.ok) {
        setItems(res.data.items ?? [])
        setStatus('ok')
      } else if (res.kind === 'no-api') {
        setItems([])
        setStatus('noapi')
      } else {
        setItems([])
        setStatus('error')
      }
    })
    return () => {
      cancelled = true
    }
  }, [days])

  const lang = i18n.language || 'en'
  const dateFmt = new Intl.DateTimeFormat(lang, { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' })
  const routerLabel = (id: string) => {
    const n = routerName(id)
    return n !== id ? n : id
  }

  return (
    <section className={cardClass()}>
      <div className="mb-4 flex flex-wrap items-start gap-3">
        <CalendarClock className="mt-1 h-4 w-4 text-accent" strokeWidth={1.75} />
        <div className="min-w-0 flex-1">
          <h2 className="font-display text-h2 text-text-primary">{t('reports.insights.outages.title')}</h2>
          <p className="mt-1 text-caption text-text-muted">{t('reports.insights.outages.caption')}</p>
        </div>
        <label className="flex items-center gap-2 text-caption text-text-muted">
          <select
            value={days}
            onChange={(e) => setDays(Number(e.target.value))}
            className="h-9 rounded-lg border border-border bg-canvas px-2 text-sm text-text-primary"
          >
            <option value={7}>{t('reports.insights.outages.days', { n: 7 })}</option>
            <option value={30}>{t('reports.insights.outages.days', { n: 30 })}</option>
            <option value={90}>{t('reports.insights.outages.days', { n: 90 })}</option>
          </select>
        </label>
      </div>
      {status === 'loading' && <p className="text-sm text-text-muted">{t('common.loading')}</p>}
      {status === 'error' && <p className="text-sm text-danger">{t('reports.insights.error')}</p>}
      {status === 'noapi' && <p className="text-sm text-text-muted">{t('reports.insights.noapi')}</p>}
      {status === 'ok' && items.length === 0 && (
        <p className="text-sm text-text-muted">{t('reports.insights.outages.empty')}</p>
      )}
      {status === 'ok' && items.length > 0 && (
        <ul className="divide-y divide-border/60">
          {items.map((o, i) => (
            <li key={`${o.routerId}-${o.startTs}-${i}`} className="flex flex-wrap items-center gap-x-4 gap-y-1 py-2.5 text-sm">
              <span className="font-medium text-text-primary">{routerLabel(o.routerId)}</span>
              <span className="font-mono text-caption text-text-secondary">{dateFmt.format(o.startTs)}</span>
              <span className="rounded-full bg-danger/10 px-2 py-0.5 text-caption font-semibold text-danger">
                {fmtDurationMin(o.durationMin)}
              </span>
              <span className="ml-auto flex flex-wrap items-center gap-2 text-caption text-text-muted">
                {o.lastCpu !== undefined && <span>{t('reports.insights.outages.cpu', { v: Math.round(o.lastCpu) })}</span>}
                {o.lastRam !== undefined && <span>{t('reports.insights.outages.ram', { v: Math.round(o.lastRam) })}</span>}
                {o.lastLatencyMs !== undefined && (
                  <span>{t('reports.insights.outages.latency', { v: o.lastLatencyMs.toFixed(1) })}</span>
                )}
                {o.latencyWasRising && (
                  <span className="rounded-full bg-warn/10 px-2 py-0.5 font-medium text-warn">
                    {t('reports.insights.outages.rising')}
                  </span>
                )}
              </span>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

function BusiestHoursSection() {
  const { t, i18n } = useTranslation()
  const [by, setBy] = useState<'traffic' | 'cpu' | 'latency'>('traffic')
  const [items, setItems] = useState<BusiestHour[]>([])
  const [status, setStatus] = useState<'loading' | 'ok' | 'error' | 'noapi'>('loading')

  useEffect(() => {
    let cancelled = false
    setStatus('loading')
    fetchJson<{ items: BusiestHour[] }>(`/api/reports/busiest?days=30&by=${by}&n=5`).then((res) => {
      if (cancelled) return
      if (res.ok) {
        setItems(res.data.items ?? [])
        setStatus('ok')
      } else if (res.kind === 'no-api') {
        setItems([])
        setStatus('noapi')
      } else {
        setItems([])
        setStatus('error')
      }
    })
    return () => {
      cancelled = true
    }
  }, [by])

  const lang = i18n.language || 'en'
  const hourFmt = new Intl.DateTimeFormat(lang, { weekday: 'short', day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' })
  const best = useMemo(() => {
    const pick = items[0]
    if (!pick) return 0
    return by === 'traffic' ? pick.trafficMbps : by === 'cpu' ? pick.cpu : pick.latencyMs ?? 0
  }, [items, by])

  return (
    <section className={cardClass()}>
      <div className="mb-4 flex flex-wrap items-start gap-3">
        <Activity className="mt-1 h-4 w-4 text-accent" strokeWidth={1.75} />
        <div className="min-w-0 flex-1">
          <h2 className="font-display text-h2 text-text-primary">{t('reports.insights.busiest.title')}</h2>
          <p className="mt-1 text-caption text-text-muted">{t('reports.insights.busiest.caption')}</p>
        </div>
        <label className="flex items-center gap-2 text-caption text-text-muted">
          {t('reports.insights.busiest.by')}
          <select
            value={by}
            onChange={(e) => setBy(e.target.value as 'traffic' | 'cpu' | 'latency')}
            className="h-9 rounded-lg border border-border bg-canvas px-2 text-sm text-text-primary"
          >
            <option value="traffic">{t('reports.insights.busiest.byTraffic')}</option>
            <option value="cpu">{t('reports.insights.busiest.byCpu')}</option>
            <option value="latency">{t('reports.insights.busiest.byLatency')}</option>
          </select>
        </label>
      </div>
      {status === 'loading' && <p className="text-sm text-text-muted">{t('common.loading')}</p>}
      {status === 'error' && <p className="text-sm text-danger">{t('reports.insights.error')}</p>}
      {status === 'noapi' && <p className="text-sm text-text-muted">{t('reports.insights.noapi')}</p>}
      {status === 'ok' && items.length === 0 && (
        <p className="text-sm text-text-muted">{t('reports.insights.busiest.empty')}</p>
      )}
      {status === 'ok' && items.length > 0 && (
        <ul className="space-y-2.5">
          {items.map((h) => {
            const value = by === 'traffic' ? h.trafficMbps : by === 'cpu' ? h.cpu : h.latencyMs ?? 0
            const pct = best > 0 ? Math.max(4, Math.round((value / best) * 100)) : 0
            return (
              <li key={h.hourMs} className="text-sm">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="font-mono text-caption text-text-secondary">{hourFmt.format(h.hourMs)}</span>
                  <span className="flex flex-wrap items-center gap-2 text-caption text-text-muted">
                    {by === 'traffic' && <span className="font-semibold text-text-primary">{t('reports.insights.busiest.traffic', { v: h.trafficMbps.toFixed(1) })}</span>}
                    {by === 'cpu' && <span className="font-semibold text-text-primary">{t('reports.insights.busiest.cpu', { v: Math.round(h.cpu) })}</span>}
                    {by === 'latency' && <span className="font-semibold text-text-primary">{t('reports.insights.busiest.latency', { v: (h.latencyMs ?? 0).toFixed(1) })}</span>}
                    <span>{t('reports.insights.busiest.meta', { cpu: Math.round(h.cpu), traffic: h.trafficMbps.toFixed(0), routers: h.routers })}</span>
                  </span>
                </div>
                <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-elevated">
                  <div className="h-full rounded-full bg-accent" style={{ width: `${pct}%` }} />
                </div>
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}

function PresenceWeekSection() {
  const { t, i18n } = useTranslation()
  const [cells, setCells] = useState<PresenceWeekCell[]>([])
  const [maxHours, setMaxHours] = useState(0)
  const [status, setStatus] = useState<'loading' | 'ok' | 'error' | 'noapi'>('loading')

  useEffect(() => {
    let cancelled = false
    setStatus('loading')
    fetchJson<{ cells: PresenceWeekCell[]; maxClientHours: number }>('/api/reports/presence-week?days=14').then((res) => {
      if (cancelled) return
      if (res.ok) {
        setCells(res.data.cells ?? [])
        setMaxHours(res.data.maxClientHours ?? 0)
        setStatus('ok')
      } else if (res.kind === 'no-api') {
        setCells([])
        setStatus('noapi')
      } else {
        setCells([])
        setStatus('error')
      }
    })
    return () => {
      cancelled = true
    }
  }, [])

  const lang = i18n.language || 'en'
  const dayFmt = useMemo(() => new Intl.DateTimeFormat(lang, { weekday: 'short' }), [lang])
  // Lunes de referencia (2024-01-01 es lunes) para etiquetas cortas de dia.
  const dayLabels = useMemo(
    () => Array.from({ length: 7 }, (_, i) => dayFmt.format(new Date(Date.UTC(2024, 0, 1 + i)))),
    [dayFmt],
  )
  const grid = useMemo(() => {
    const m = new Map<string, PresenceWeekCell>()
    for (const c of cells) m.set(`${c.dow}-${c.hour}`, c)
    return m
  }, [cells])

  return (
    <section className={cardClass()}>
      <div className="mb-4 flex items-start gap-3">
        <Wifi className="mt-1 h-4 w-4 text-accent" strokeWidth={1.75} />
        <div className="min-w-0 flex-1">
          <h2 className="font-display text-h2 text-text-primary">{t('reports.insights.presenceWeek.title')}</h2>
          <p className="mt-1 text-caption text-text-muted">{t('reports.insights.presenceWeek.caption')}</p>
        </div>
      </div>
      {status === 'loading' && <p className="text-sm text-text-muted">{t('common.loading')}</p>}
      {status === 'error' && <p className="text-sm text-danger">{t('reports.insights.error')}</p>}
      {status === 'noapi' && <p className="text-sm text-text-muted">{t('reports.insights.noapi')}</p>}
      {status === 'ok' && cells.length === 0 && (
        <p className="text-sm text-text-muted">{t('reports.insights.presenceWeek.empty')}</p>
      )}
      {status === 'ok' && cells.length > 0 && (
        <div className="overflow-x-auto">
          <div className="min-w-[520px]">
            <div
              className="mb-1 ml-9 grid gap-[2px] text-[9px] text-text-muted"
              style={{ gridTemplateColumns: 'repeat(24, minmax(0, 1fr))' }}
            >
              {Array.from({ length: 24 }, (_, h) => (
                <span key={h} className="text-center tabular-nums">
                  {h % 3 === 0 ? h : ''}
                </span>
              ))}
            </div>
            {dayLabels.map((label, dow) => (
              <div key={dow} className="mb-[2px] flex items-center gap-1">
                <span className="w-8 shrink-0 text-caption text-text-muted">{label}</span>
                <div
                  className="grid flex-1 gap-[2px]"
                  style={{ gridTemplateColumns: 'repeat(24, minmax(0, 1fr))' }}
                >
                  {Array.from({ length: 24 }, (_, h) => {
                    const c = grid.get(`${dow}-${h}`)
                    const ratio = c && maxHours > 0 ? c.clientHours / maxHours : 0
                    return (
                      <span
                        key={h}
                        title={
                          c
                            ? t('reports.insights.presenceWeek.tooltip', {
                                day: label,
                                hour: String(h).padStart(2, '0'),
                                hours: c.clientHours.toFixed(1),
                                clients: c.clients,
                              })
                            : undefined
                        }
                        className="h-5 rounded-[3px] bg-elevated"
                        style={ratio > 0 ? { backgroundColor: `rgb(var(--accent) / ${Math.max(0.12, Math.min(1, ratio))})` } : undefined}
                      />
                    )
                  })}
                </div>
              </div>
            ))}
            <div className="mt-2 flex items-center gap-2 text-caption text-text-muted">
              <span>{t('reports.insights.presenceWeek.legendLow')}</span>
              <span className="h-3 w-24 rounded bg-gradient-to-r from-accent/15 to-accent" />
              <span>{t('reports.insights.presenceWeek.legendHigh')}</span>
              <span className="ml-auto">{t('reports.insights.presenceWeek.utc')}</span>
            </div>
          </div>
        </div>
      )}
    </section>
  )
}
