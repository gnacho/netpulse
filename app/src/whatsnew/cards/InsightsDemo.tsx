import { useTranslation } from 'react-i18next'
import { useDemoClock } from '../useDemoClock'

const METRICS = [
  { key: 'traffic', values: [148.6, 121.2, 96.4] },
  { key: 'cpu', values: [71, 54, 47] },
  { key: 'latency', values: [18.4, 12.4, 7.9] },
] as const

const HOURS = [
  Date.UTC(2026, 11, 14, 20),
  Date.UTC(2026, 11, 10, 21),
  Date.UTC(2026, 11, 15, 19),
]

const HEAT = [
  [0.15, 0.1, 0.2, 0.55, 0.85, 0.7],
  [0.12, 0.1, 0.25, 0.5, 0.7, 0.6],
  [0.15, 0.12, 0.3, 0.45, 0.75, 0.8],
  [0.2, 0.14, 0.35, 0.5, 0.9, 0.95],
  [0.18, 0.12, 0.3, 0.6, 0.8, 0.85],
  [0.25, 0.2, 0.45, 0.7, 0.65, 0.6],
  [0.3, 0.25, 0.5, 0.75, 0.6, 0.55],
]

/**
 * Demo de los Insights de Reports (#2374): una fila de la cronología de
 * cortes, las horas más cargadas cambiando de métrica y el mapa semanal.
 */
export function InsightsDemo() {
  const { t, i18n } = useTranslation()
  const step = useDemoClock(12, 500)
  const metric = METRICS[Math.floor(step / 4) % METRICS.length] ?? METRICS[0]
  const max = Math.max(...metric.values)
  const lang = i18n.language || 'en'
  const hourFmt = new Intl.DateTimeFormat(lang, { weekday: 'short', hour: '2-digit', minute: '2-digit' })
  const dayFmt = new Intl.DateTimeFormat(lang, { weekday: 'narrow' })
  const dayLabels = Array.from({ length: 7 }, (_, i) => dayFmt.format(new Date(Date.UTC(2024, 0, 1 + i))))

  const valueLabel = (v: number) => {
    if (metric.key === 'traffic') return t('reports.insights.busiest.traffic', { v: v.toFixed(1) })
    if (metric.key === 'cpu') return t('reports.insights.busiest.cpu', { v: Math.round(v) })
    return t('reports.insights.busiest.latency', { v: v.toFixed(1) })
  }
  const metricLabel =
    metric.key === 'traffic'
      ? t('reports.insights.busiest.byTraffic')
      : metric.key === 'cpu'
        ? t('reports.insights.busiest.byCpu')
        : t('reports.insights.busiest.byLatency')

  return (
    <div className="flex h-full min-h-[240px] flex-col gap-2">
      <div className="rounded-lg border border-border bg-surface px-3 py-2">
        <p className="text-[10px] font-semibold uppercase tracking-wide text-text-muted">
          {t('reports.insights.outages.title')}
        </p>
        <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-[10px]">
          <span className="font-medium text-text-primary">Gateway</span>
          <span className="rounded-full bg-danger/10 px-1.5 py-0.5 font-semibold text-danger">42 min</span>
          <span className="text-text-muted">{t('reports.insights.outages.cpu', { v: 41 })}</span>
          <span className="text-text-muted">{t('reports.insights.outages.ram', { v: 52 })}</span>
          <span className="text-text-muted">{t('reports.insights.outages.latency', { v: '18.4' })}</span>
          <span className="rounded-full bg-warn/10 px-1.5 py-0.5 font-medium text-warn">
            {t('reports.insights.outages.rising')}
          </span>
        </div>
      </div>

      <div className="grid grid-cols-2 gap-2">
        <div className="rounded-lg border border-border bg-surface px-3 py-2">
          <div className="flex items-center justify-between gap-2">
            <p className="truncate text-[10px] font-semibold uppercase tracking-wide text-text-muted">
              {t('reports.insights.busiest.title')}
            </p>
            <span className="shrink-0 rounded bg-hover px-1.5 py-0.5 text-[9px] text-text-secondary">
              {metricLabel}
            </span>
          </div>
          <ul className="mt-1.5 space-y-1.5">
            {metric.values.map((v, i) => (
              <li key={metric.key + i}>
                <div className="flex items-center justify-between gap-1 text-[10px]">
                  <span className="truncate font-mono text-text-muted">
                    {hourFmt.format(new Date(HOURS[i] ?? 0))}
                  </span>
                  <span className="shrink-0 font-semibold text-text-primary">{valueLabel(v)}</span>
                </div>
                <div className="mt-0.5 h-1.5 overflow-hidden rounded-full bg-elevated">
                  <div
                    className="h-full rounded-full bg-accent transition-all duration-500"
                    style={{ width: `${Math.max(6, Math.round((v / max) * 100))}%` }}
                  />
                </div>
              </li>
            ))}
          </ul>
        </div>

        <div className="rounded-lg border border-border bg-surface px-3 py-2">
          <p className="truncate text-[10px] font-semibold uppercase tracking-wide text-text-muted">
            {t('reports.insights.presenceWeek.title')}
          </p>
          <div className="mt-1.5 space-y-[2px]">
            {HEAT.map((row, dow) => (
              <div key={dow} className="flex items-center gap-1">
                <span className="w-3 shrink-0 text-[8px] text-text-muted">{dayLabels[dow]}</span>
                <div className="grid flex-1 gap-[2px]" style={{ gridTemplateColumns: 'repeat(6, minmax(0, 1fr))' }}>
                  {row.map((ratio, h) => (
                    <span
                      key={h}
                      className="h-2.5 rounded-[2px] bg-elevated"
                      style={
                        ratio > 0
                          ? { backgroundColor: `rgb(var(--accent) / ${Math.max(0.12, Math.min(1, ratio))})` }
                          : undefined
                      }
                    />
                  ))}
                </div>
              </div>
            ))}
          </div>
        </div>
      </div>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.insights.caption')}
      </p>
    </div>
  )
}
