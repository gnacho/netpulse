import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CartesianGrid, Line, LineChart, ReferenceArea, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { LoadError } from '@/components/LoadError'
import { SectionHeader } from '@/components/SectionHeader'
import { SegmentedControl } from '@/components/SegmentedControl'
import { StatusPill, type PillTone } from '@/components/StatusPill'
import { useNetPulse } from '@/data/DataProvider'
import { fmtEs } from '@/data/mock'
import { dateLocale, fmtSeenAgo } from '@/i18n'
import {
  chartRows, demoInternetHealth, internetState, type DnsFailure, type InternetHealth as Health, type InternetState,
} from '@/lib/internetHealth'
import { cn } from '@/lib/utils'

const COLORS = ['#22D3EE', '#A78BFA', '#F59E0B', '#34D399']
const DNS_COLORS = ['#F472B6', '#A3E635']
const HOURS = { '24h': 24, '7d': 168, '30d': 720 }
type Range = keyof typeof HOURS
const REFRESH_MS = 60_000
/** The list opens with these; the rest are one click away. */
const FEW = 4

const TONE: Record<InternetState, PillTone> = {
  up: 'ok', down: 'danger', dns: 'warn', stale: 'warn', filtered: 'warn', waiting: 'muted', noAgent: 'muted', off: 'muted',
}

/** Internet health (#335): is the line up, how fast it answers, and when it
 *  went down. Measured from the main router. */
export function InternetHealth() {
  const { t } = useTranslation()
  const { isDemo } = useNetPulse()
  const [range, setRange] = useState<Range>('24h')
  const [data, setData] = useState<{ range: Range; health: Health; at: number } | null>(null)
  const [failed, setFailed] = useState(false)
  const [all, setAll] = useState(false)
  // Only the last request counts: a late answer must not replace a newer one.
  const reqRef = useRef(0)

  const load = useCallback(async () => {
    const req = ++reqRef.current
    if (isDemo) {
      setData({ range, health: demoInternetHealth(HOURS[range]), at: Date.now() })
      return
    }
    try {
      const res = await fetch(`/api/internet-health?hours=${HOURS[range]}`)
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      const health = (await res.json()) as Health
      if (req !== reqRef.current) return
      setFailed(false)
      setData({ range, health, at: Date.now() })
    } catch {
      if (req === reqRef.current) setFailed(true)
    }
  }, [range, isDemo])

  useEffect(() => {
    void load()
    const id = window.setInterval(() => void load(), REFRESH_MS)
    return () => window.clearInterval(id)
  }, [load])

  const report = data?.health.report
  const rows = useMemo(() => (report ? chartRows(report.targets, report.step, report.dns) : []), [report])

  // Switched off in Settings: nothing to show, and no empty box to explain.
  if (data && !data.health.settings.enabled) return null

  const state = data ? internetState(data.health, data.at) : null
  const time = (ts: number, long = false) =>
    range === '24h' && !long
      ? new Date(ts).toLocaleTimeString(dateLocale(), { hour: '2-digit', minute: '2-digit' })
      : new Date(ts).toLocaleString(dateLocale(), {
          day: 'numeric', month: 'short', ...(long ? { hour: '2-digit', minute: '2-digit' } : {}),
        })
  const duration = (ms: number) => {
    const min = Math.round(ms / 60_000)
    if (min < 1) return t('home.internet.underMinute')
    return min < 60 ? `${min} min` : `${Math.floor(min / 60)} h ${min % 60} min`
  }
  const box = 'mt-4 flex h-44 items-center justify-center rounded-xl border border-border/60 bg-elevated/30 px-4 text-center text-caption text-text-muted'
  const note = state === 'stale'
    ? t('home.internet.note.stale', { ago: fmtSeenAgo(report!.lastAt!) })
    : state === 'filtered' || state === 'waiting' || state === 'noAgent' || state === 'dns' ? t(`home.internet.note.${state}`) : ''
  const outages = report?.outages ?? []
  const dns = report?.dns ?? []
  const failures = (f: Partial<Record<DnsFailure, number>> = {}) =>
    (Object.entries(f) as [DnsFailure, number][]).map(([k, n]) => `${t(`home.internet.dnsFailure.${k}`)}: ${n}`).join(', ')

  return (
    <section className="h-full rounded-2xl border border-border bg-surface p-5 md:p-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2.5">
          <SectionHeader title={t('home.internet.title')} />
          {state && <StatusPill tone={TONE[state]} pulse={state === 'down'} label={t(`home.internet.state.${state}`)} />}
        </div>
        <SegmentedControl
          size="sm"
          ariaLabel={t('home.internet.range')}
          options={(Object.keys(HOURS) as Range[]).map((r) => ({ value: r, label: r }))}
          value={range}
          onChange={setRange}
        />
      </div>
      <p className="mt-1 text-caption text-text-muted">{t('home.internet.subtitle')}</p>

      {failed ? (
        <LoadError onRetry={() => void load()} className={box} />
      ) : !report || data.range !== range ? (
        <div className={box}>...</div>
      ) : report.targets.length === 0 ? (
        <div className={box}>{note || t('home.internet.note.waiting')}</div>
      ) : (
        <>
          {note && <p className="mt-3 text-sm text-warn">{note}</p>}
          <div className="mt-4 grid grid-cols-1 gap-5 lg:grid-cols-3">
            <div className="min-w-0 lg:col-span-2">
              <div className="h-44" role="img" aria-label={t('home.internet.chartAria')}>
                <ResponsiveContainer width="100%" height="100%">
                  <LineChart data={rows} margin={{ top: 4, right: 4, bottom: 0, left: 0 }}>
                    <CartesianGrid vertical={false} stroke="rgb(var(--border) / 0.5)" strokeDasharray="3 6" />
                    <XAxis
                      dataKey="ts" type="number" scale="time" domain={['dataMin', 'dataMax']}
                      tickFormatter={(ts: number) => time(ts)} tickLine={false} axisLine={false} minTickGap={48}
                      tick={{ fill: 'rgb(var(--text-muted))', fontSize: 10 }}
                    />
                    <YAxis
                      width={46} domain={[0, 'auto']} tickLine={false} axisLine={false} allowDecimals={false}
                      tickFormatter={(v: number) => `${v} ms`} tick={{ fill: 'rgb(var(--text-muted))', fontSize: 10 }}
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
                                {p.name} {typeof p.value === 'number' ? `${fmtEs(p.value, 1)} ms` : t('home.internet.noAnswer')}
                              </div>
                            ))}
                          </div>
                        ) : null
                      }
                    />
                    {rows.length > 0 && outages.map((o) => (
                      <ReferenceArea
                        key={o.startedAt}
                        x1={Math.max(o.startedAt, Number(rows[0]!.ts))}
                        x2={Math.min(o.endedAt ?? data.at, Number(rows[rows.length - 1]!.ts))}
                        fill="rgb(var(--danger))" fillOpacity={0.18} stroke="rgb(var(--danger))" strokeOpacity={0.5}
                        ifOverflow="hidden"
                      />
                    ))}
                    {report.targets.map((tg, i) => (
                      <Line
                        key={tg.target} type="linear" dataKey={`t${i}`} name={tg.target} stroke={COLORS[i % COLORS.length]}
                        strokeWidth={1.75} dot={false} activeDot={{ r: 3, strokeWidth: 0 }} isAnimationActive={false}
                      />
                    ))}
                    {dns.map((d, i) => (
                      <Line
                        key={`dns-${d.resolver}`} type="linear" dataKey={`d${i}`} name={`DNS ${d.resolver}`}
                        stroke={DNS_COLORS[i % DNS_COLORS.length]} strokeDasharray="4 3"
                        strokeWidth={1.5} dot={false} activeDot={{ r: 3, strokeWidth: 0 }} isAnimationActive={false}
                      />
                    ))}
                  </LineChart>
                </ResponsiveContainer>
              </div>
              <ul className="mt-2 flex flex-wrap gap-x-5 gap-y-1 text-caption text-text-secondary">
                {report.targets.map((tg, i) => (
                  <li key={tg.target} className="inline-flex items-center gap-1.5">
                    <span className="h-2 w-2 rounded-full" style={{ backgroundColor: COLORS[i % COLORS.length] }} aria-hidden="true" />
                    <span className="font-mono text-text-primary">{tg.target}</span>
                    <span>
                      {tg.latencyMs === undefined ? t('home.internet.noAnswer') : `${fmtEs(tg.latencyMs, 1)} ms`}
                      {' · '}
                      {t('home.internet.loss', { pct: fmtEs(tg.lossPct, 1) })}
                    </span>
                  </li>
                ))}
                {dns.map((d, i) => (
                  <li key={`dns-${d.resolver}`} className="inline-flex flex-wrap items-center gap-1.5">
                    <span className="h-2 w-2 rounded-full" style={{ backgroundColor: DNS_COLORS[i % DNS_COLORS.length] }} aria-hidden="true" />
                    <span className="font-mono text-text-primary">DNS {d.resolver}</span>
                    <span>
                      {d.latencyMs === undefined ? t('home.internet.noAnswer') : `${fmtEs(d.latencyMs, 1)} ms`}
                      {' · '}
                      {t('home.internet.dnsFailed', { pct: fmtEs(d.failPct, 1) })}
                      {d.failPct > 0 && ` (${failures(d.failures)})`}
                    </span>
                  </li>
                ))}
              </ul>
            </div>

            <div className="min-w-0">
              <div className="flex items-baseline justify-between gap-2">
                <span className="text-label uppercase text-text-muted">{t('home.internet.outages')}</span>
                {outages.length > 0 && (
                  <span className="text-caption text-text-secondary">
                    {t('home.internet.downtime', { time: duration(report.downtimeS * 1000) })}
                  </span>
                )}
              </div>
              {outages.length === 0 ? (
                <p className="mt-2 text-sm text-text-secondary">{t('home.internet.noOutages')}</p>
              ) : (
                <ul className={cn('mt-2 divide-y divide-border', all && 'max-h-52 overflow-y-auto')}>
                  {(all ? outages : outages.slice(0, FEW)).map((o) => (
                    <li key={o.startedAt} className="flex items-start justify-between gap-3 py-2 text-sm">
                      <div className="min-w-0">
                        <span className="text-text-primary">{time(o.startedAt, true)}</span>
                        {o.break && (
                          <p className="break-words text-caption text-text-muted">{t(`home.internet.break.${o.break.kind}`, { ...o.break })}</p>
                        )}
                      </div>
                      <span className={cn('shrink-0 font-mono text-mono-sm', o.endedAt ? 'text-text-secondary' : 'font-semibold text-danger')}>
                        {o.endedAt ? duration(o.endedAt - o.startedAt) : t('home.internet.ongoing')}
                      </span>
                    </li>
                  ))}
                </ul>
              )}
              {outages.length > FEW && (
                <button type="button" onClick={() => setAll(!all)} className="mt-2 text-caption font-medium text-accent hover:underline">
                  {all ? t('home.internet.showLess') : t('home.internet.showAll', { n: outages.length })}
                </button>
              )}
            </div>
          </div>
        </>
      )}
    </section>
  )
}
