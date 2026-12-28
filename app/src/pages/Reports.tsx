import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { KeyboardEvent as ReactKeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { motion, useReducedMotion } from 'framer-motion'
import { Activity, AlertTriangle, CalendarDays, ChevronRight, Clock, Download, RefreshCw, Users } from 'lucide-react'
import { cn, fetchJson } from '@/lib/utils'
import { relTimeFromTs } from '@/i18n'
import { routerName } from '@/data/mock'
import { useNetPulse } from '@/data/DataProvider'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { InsightsReports } from '@/components/InsightsReports'

// ---------------------------------------------------------------------------
// Tipos del contrato GET /api/reports/availability (server-go/internal/httpapi/reports.go)
// ---------------------------------------------------------------------------

interface AvailabilityEntry {
  routerId: string
  bucket: string // hour "2026-10-02T14" | day "2026-08-07" (el server conserva week/month para API/CSV)
  days: number // en hour: 1 si la hora tiene datos, 0 si es un hueco rellenado (#1032)
  upMin: number
  upPct: number
  latAvg: number | null
  rxTotal: number
  txTotal: number
  cpuAvg: number
  ramAvg: number
}

// #1032: la UI solo ofrece granularidad horaria y diaria (la semanal y la
// mensual no aportaban); el endpoint conserva week/month para API y CSV.
type Range = 'hour' | 'day'

const N_OPTIONS: Record<Range, number[]> = {
  hour: [6, 12, 24, 48],
  day: [7, 14, 30, 60],
}
const DEFAULT_N: Record<Range, number> = { hour: 24, day: 30 }
const SUFFIX: Record<Range, string> = { hour: 'h', day: 'd' }
const RANGE_TABS: Range[] = ['hour', 'day']

// ---------------------------------------------------------------------------
// Umbrales de color (issue #973): el rojo solo marca un problema accionable.
//   >= 99%  ok      (verde)  menos de ~1 h 40 min de huecos a la semana: ruido normal.
//   >= 95%  warn    (ámbar)  huecos menores, hasta ~8 h a la semana.
//   <  95%  danger  (rojo)   más de ~8 h sin datos a la semana (~1,5 días al mes): requiere atención.
// Un 94% semanal son >8 h sin datos, así que sigue siendo rojo, pero ahora el
// rojo aparece UNA vez por router con su tiempo sin datos, no como muro de barras.
// Lo que se mide son minutos con datos recibidos (buckets de 5 min, #987): un
// hueco suele ser el router caído, pero también puede ser el monitor sin datos.
// ---------------------------------------------------------------------------

type Status = 'ok' | 'warn' | 'danger'

function statusOf(pct: number): Status {
  if (pct >= 99) return 'ok'
  if (pct >= 95) return 'warn'
  return 'danger'
}

const STATUS_DOT: Record<Status, string> = {
  ok: 'bg-ok',
  warn: 'bg-warn',
  danger: 'bg-danger',
}
const STATUS_TEXT: Record<Status, string> = {
  ok: 'text-ok',
  warn: 'text-warn',
  danger: 'text-danger',
}

/**
 * Minutos medibles de un bucket según la semántica del server (#987, #1032):
 * el divisor de upPct son los minutos del bucket en los que se puede afirmar
 * algo (1440 por día con datos; 60 por hora; el período en curso solo cuenta
 * los minutos transcurridos). Como upPct = upMin/divisor, se recupera el
 * divisor sin rehacer aritmética de fechas en el cliente.
 *
 * Excepción: un bucket con upPct 0 no permite recuperar el divisor (0/0). En
 * day no ocurre (solo se emiten días con datos), pero en hour el server
 * RELLENA las horas sin muestras con upMin 0 (#1032), así que el divisor se
 * deriva del reloj: 60 min por hora cerrada, los minutos transcurridos en la
 * hora en curso.
 */
function bucketMinutes(e: AvailabilityEntry, range: Range): number {
  if (e.upPct > 0) return e.upMin / (e.upPct / 100)
  if (range === 'hour') {
    const start = Date.parse(`${e.bucket}:00:00Z`)
    if (!Number.isFinite(start)) return 0
    const elapsedMin = (Date.now() - start) / 60000
    return Math.min(60, Math.max(0, elapsedMin))
  }
  return e.days * 1440
}

/** Minutos sin datos de un bucket = duración medible - minutos con datos. */
function bucketDownMin(e: AvailabilityEntry, range: Range): number {
  return Math.max(0, bucketMinutes(e, range) - e.upMin)
}

/**
 * Cobertura mínima para resumir la ventana con un número (#987): con menos
 * de la mitad de las unidades de la ventana (horas o días, según la pestaña)
 * con datos, un % o un tiempo sin datos no representa la ventana y la UI
 * dice "sin datos suficientes" en vez de inventar cifras. El suelo de 2
 * unidades evita resumir una ventana con un único bucket aislado. En hour la
 * unidad es la hora (no n/24 días): con n/24 el suelo de 2 dominaría y un
 * router con 2 horas sueltas en una ventana de 48 h recibiría un % que no
 * representa nada (#1032).
 */
const MIN_COVERAGE = 0.5

/** Formatea minutos a unidades humanas: "45 min", "2 h 14 min", "1 d 3 h". */
function fmtDuration(min: number): string {
  const m = Math.round(min)
  if (m < 60) return `${m} min`
  const h = Math.floor(m / 60)
  const mm = m % 60
  if (h < 48) return mm > 0 ? `${h} h ${mm} min` : `${h} h`
  const d = Math.floor(h / 24)
  const hh = h % 24
  return hh > 0 ? `${d} d ${hh} h` : `${d} d`
}

interface RouterSummary {
  id: string
  pct: number
  downMin: number
  status: Status
  days: number // unidades (horas o días) con datos en la ventana
  sufficient: boolean // cobertura suficiente para resumir la ventana (#987)
  buckets: AvailabilityEntry[] // ordenados de más antiguo a más reciente
}

/** Página `/reports` - Informe de disponibilidad (reports.md, rediseño #973). */
export default function Reports() {
  const { t, i18n } = useTranslation()
  const reduce = useReducedMotion()
  const { isDemo } = useNetPulse()
  // #988: la UI muestra el nombre dado por el usuario, con el slug entre
  // paréntesis cuando difieren (patrón LogLabel #953); nunca el slug a secas.
  const routerLabel = (id: string): string => {
    const n = routerName(id)
    return n !== id ? `${n} (${id})` : id
  }
  const [range, setRange] = useState<Range>('day')
  const [n, setN] = useState<number>(DEFAULT_N.day)
  const [items, setItems] = useState<AvailabilityEntry[]>([])
  // #1029: rango de los items cargados. Al cambiar de pestaña (p.ej. day ->
  // hour) el render inmediato aún ve los items VIEJOS con el rango NUEVO, y
  // bucketLabel formateaba buckets diarios ("2026-10-02") como si fueran
  // horas: Invalid Date -> RangeError -> pantalla en blanco.
  const [itemsRange, setItemsRange] = useState<Range | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [noApi, setNoApi] = useState(false)
  const [spin, setSpin] = useState(false)

  // AbortController del fetch actual (#221): un cambio rápido de rango/n o un
  // Refresh doble aborta la carga anterior en vuelo y descarta la respuesta
  // vieja. En unmount se aborta.
  const loadAc = useRef<AbortController | null>(null)
  // Timer del spin del botón Refresh (#227): limpiado en unmount.
  const spinTimer = useRef<number | null>(null)

  async function load(r: Range, count: number) {
    loadAc.current?.abort()
    const ac = new AbortController()
    loadAc.current = ac
    setLoading(true)
    setError(false)
    setNoApi(false)
    const result = await fetchJson<{ items: AvailabilityEntry[] }>(`/api/reports/availability?range=${r}&n=${count}`, { signal: ac.signal })
    if (ac.signal.aborted) return
    if (result.ok) {
      setItems(result.data.items)
      setItemsRange(r)
    } else if (result.kind === 'no-api' && isDemo) {
      setNoApi(true)
      setItems([])
      setItemsRange(r)
    } else {
      setError(true)
      setItems([])
      setItemsRange(r)
    }
    setLoading(false)
  }

  useEffect(() => () => {
    loadAc.current?.abort()
    if (spinTimer.current !== null) window.clearTimeout(spinTimer.current)
  }, [])

  useEffect(() => {
    void load(range, n)
  }, [range, n])

  function changeRange(r: Range) {
    if (r === range) return
    setRange(r)
    setN(DEFAULT_N[r])
  }

  // -- pestañas WAI-ARIA (issue #229): roving tabindex + flechas + Home/End
  const tabRefs = useRef<(HTMLButtonElement | null)[]>([])

  const onTablistKeyDown = useCallback(
    (e: ReactKeyboardEvent<HTMLDivElement>) => {
      const idx = RANGE_TABS.indexOf(range)
      let next: number
      if (e.key === 'ArrowRight') next = (idx + 1) % RANGE_TABS.length
      else if (e.key === 'ArrowLeft') next = (idx - 1 + RANGE_TABS.length) % RANGE_TABS.length
      else if (e.key === 'Home') next = 0
      else if (e.key === 'End') next = RANGE_TABS.length - 1
      else return
      e.preventDefault()
      const target = RANGE_TABS[next]!
      setRange(target)
      setN(DEFAULT_N[target])
      tabRefs.current[next]?.focus()
    },
    [range],
  )

  // Agregado por router sobre TODA la ventana seleccionada (no por bucket):
  // un solo % y un solo tiempo sin datos por router, ponderado por la
  // duración medible de cada bucket. Si el router tiene datos de menos de la
  // mitad de la ventana, no se resume con un número (#987).
  // Los agregados solo se calculan con items DEL rango activo (#1029): los
  // items stale de la pestaña anterior no se renderizan ni se agregan.
  const viewItems = itemsRange === range ? items : []
  const routers: RouterSummary[] = [...new Set(viewItems.map((i) => i.routerId))]
    .sort()
    .map((id) => {
      const rows = viewItems.filter((i) => i.routerId === id)
      const totalMin = rows.reduce((a, r) => a + bucketMinutes(r, range), 0)
      const upMin = rows.reduce((a, r) => a + r.upMin, 0)
      const days = rows.reduce((a, r) => a + r.days, 0)
      const pct = totalMin > 0 ? Math.min(100, (upMin / totalMin) * 100) : 100
      return {
        id,
        pct,
        downMin: Math.max(0, totalMin - upMin),
        status: statusOf(pct),
        days,
        sufficient: days >= Math.max(2, n * MIN_COVERAGE),
        buckets: [...rows].sort((a, b) => a.bucket.localeCompare(b.bucket)),
      }
    })

  // Los agregados de flota solo cuentan routers con cobertura suficiente:
  // un router nuevo o sin datos no arrastra la media ni infla los huecos.
  const rated = routers.filter((r) => r.sufficient)
  const fleetPct = rated.length ? rated.reduce((a, r) => a + r.pct, 0) / rated.length : null
  const worst = rated.length ? rated.reduce((a, r) => (r.pct < a.pct ? r : a)) : null
  const totalDown = rated.reduce((a, r) => a + r.downMin, 0)

  const windowText = t(range === 'hour' ? 'reports.windowHour' : 'reports.windowDay', { n })

  // -- Barra de disponibilidad estilo Uptime Kuma (#993) -------------------
  // Un segmento por bucket (hora o día según la pestaña, la granularidad
  // real del endpoint). El tooltip muestra la fecha del segmento; el período
  // en curso, único bucket con hora real, muestra además la hora de corte.
  // Todo en UTC (timeZone explícito) para que las etiquetas coincidan con
  // los buckets del server, que son UTC.
  const dayYearFmt = new Intl.DateTimeFormat(i18n.language, { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' })
  const hourFmt = new Intl.DateTimeFormat(i18n.language, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', hour12: false, timeZone: 'UTC' })
  const todayKey = new Date().toISOString().slice(0, 10)
  const currentHourKey = new Date().toISOString().slice(0, 13) // "2026-10-02T14"
  const nowTime = new Date().toLocaleTimeString(i18n.language, { hour: '2-digit', minute: '2-digit' })

  /** Formatea solo fechas finitas: un bucket inesperado cae al texto crudo
   *  en vez de tumbar la página con un RangeError (#1029). */
  const fmtDate = (d: Date, fmt: Intl.DateTimeFormat, fallback: string): string =>
    Number.isFinite(d.getTime()) ? fmt.format(d) : fallback

  function bucketLabel(b: AvailabilityEntry): string {
    if (range === 'hour') {
      if (b.bucket === currentHourKey) return t('reports.tipCurrentHour', { time: nowTime })
      return fmtDate(new Date(`${b.bucket}:00:00Z`), hourFmt, b.bucket)
    }
    if (b.bucket === todayKey) return t('reports.tipToday', { time: nowTime })
    return fmtDate(new Date(`${b.bucket}T00:00:00Z`), dayYearFmt, b.bucket)
  }

  const initial = reduce ? false : { opacity: 0, y: 12 }

  return (
    <div className="space-y-4 md:space-y-5">
      {/* ① Page header */}
      <header>
        <div className="flex flex-wrap items-end justify-between gap-x-4 gap-y-3">
          <motion.div
            initial={initial}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.25, ease: 'easeOut', delay: 0.06 }}
          >
  <motion.nav
            initial={initial}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.25, ease: 'easeOut' }}
            aria-label={t('common.breadcrumb')}
            className="mb-1 flex items-center gap-1 text-caption text-text-muted"
          >
            <Link to="/" className="transition-colors hover:text-accent">{t('common.home')}</Link>
            <ChevronRight className="h-3 w-3" strokeWidth={1.75} aria-hidden />
            <span className="text-text-secondary">{t('nav.reports')}</span>
          </motion.nav>
            <p className="mt-0.5 text-sm text-text-secondary">{t('reports.explain', { window: windowText })}</p>
          </motion.div>
          <motion.div
            initial={initial}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.25, ease: 'easeOut', delay: 0.12 }}
            className="flex items-center gap-3"
          >
            <div className="inline-flex items-center gap-1 rounded-lg border border-border bg-surface p-1" role="group" aria-label={t('reports.rangeLabel')}>
              {N_OPTIONS[range].map((opt) => (
                <button
                  key={opt}
                  onClick={() => setN(opt)}
                  className={cn(
                    'rounded-md px-2.5 py-1 text-caption font-medium transition-colors',
                    n === opt ? 'bg-accent/15 text-accent' : 'text-text-muted hover:text-text-secondary',
                  )}
                >
                  {opt}{SUFFIX[range]}
                </button>
              ))}
            </div>
            <button
              onClick={() => {
                void load(range, n)
                if (reduce) return
                setSpin(true)
                if (spinTimer.current !== null) window.clearTimeout(spinTimer.current)
                spinTimer.current = window.setTimeout(() => {
                  spinTimer.current = null
                  setSpin(false)
                }, 650)
              }}
              className="inline-flex h-9 w-9 items-center justify-center rounded-lg border border-border bg-surface text-text-secondary transition-colors hover:border-accent/40 hover:text-accent"
              aria-label={t('common.refresh')}
              title={t('common.refresh')}
            >
              <RefreshCw className={cn('h-4 w-4 transition-transform duration-500', spin && 'rotate-[360deg]')} strokeWidth={1.75} />
            </button>
          </motion.div>
        </div>
      </header>

      {/* ② Pestañas de rango */}
      <div
        role="tablist"
        aria-label={t('reports.rangeLabel')}
        onKeyDown={onTablistKeyDown}
        className="inline-flex items-center gap-1 rounded-lg border border-border bg-surface p-1"
      >
        {RANGE_TABS.map((r, i) => (
          <button
            key={r}
            ref={(el) => {
              tabRefs.current[i] = el
            }}
            id={`tab-${r}`}
            role="tab"
            aria-selected={range === r}
            aria-controls={`panel-${r}`}
            tabIndex={range === r ? 0 : -1}
            onClick={() => changeRange(r)}
            className={cn(
              'rounded-md px-3 py-1.5 text-sm font-medium transition-colors',
              range === r ? 'bg-accent/15 text-accent' : 'text-text-muted hover:text-text-secondary',
            )}
          >
            {r === 'hour' ? t('reports.tabHour') : t('reports.tabDay')}
          </button>
        ))}
      </div>

      {/* ③ Contenido */}
      <div role="tabpanel" id={`panel-${range}`} aria-labelledby={`tab-${range}`} tabIndex={0}>
      {loading && items.length === 0 && (
        <div className="rounded-2xl border border-border bg-surface p-8 text-center text-caption text-text-muted">
          {t('reports.loading')}
        </div>
      )}
      {noApi && (
        <div className="rounded-2xl border border-border bg-surface p-8 text-center text-caption text-text-muted">
          {t('reports.noApi')}
        </div>
      )}
      {error && items.length === 0 && (
        <div className="rounded-2xl border border-border bg-surface p-8 text-center text-caption text-text-muted">
          {t('reports.error')}
        </div>
      )}
      {!loading && !error && !noApi && items.length === 0 && (
        <div className="rounded-2xl border border-border bg-surface p-8 text-center text-caption text-text-muted">
          {t('reports.empty')}
        </div>
      )}

      {items.length > 0 && (
        <>
          {/* ④ Resumen de la flota: media, peor router y tiempo sin datos total */}
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div className="rounded-2xl border border-border bg-surface p-4">
              <div className="flex items-center gap-2 text-caption text-text-muted">
                <Activity className="h-4 w-4 text-accent" strokeWidth={1.75} />
                {t('reports.fleetAvg')}
              </div>
              <p className={cn('mt-1 font-display text-h2', fleetPct !== null ? STATUS_TEXT[statusOf(fleetPct)] : 'text-text-muted')}>
                {fleetPct === null ? t('reports.insufficient') : fleetPct >= 99.9 ? '100%' : `${fleetPct.toFixed(1)}%`}
              </p>
            </div>
            <div className="rounded-2xl border border-border bg-surface p-4">
              <div className="flex items-center gap-2 text-caption text-text-muted">
                <AlertTriangle className={cn('h-4 w-4', worst && worst.status !== 'ok' ? STATUS_TEXT[worst.status] : 'text-text-muted')} strokeWidth={1.75} />
                {t('reports.worstRouter')}
              </div>
              {worst ? (
                <p className="mt-1 font-display text-h2 text-text-primary">
                  {routerLabel(worst.id)}
                  <span className={cn('ml-2 text-sm font-normal', STATUS_TEXT[worst.status])}>
                    {worst.pct >= 99.9 ? '100%' : `${worst.pct.toFixed(1)}%`}
                  </span>
                </p>
              ) : (
                <p className="mt-1 font-display text-h2 text-text-muted">{t('reports.insufficient')}</p>
              )}
            </div>
            <div className="rounded-2xl border border-border bg-surface p-4">
              <div className="flex items-center gap-2 text-caption text-text-muted">
                <Clock className="h-4 w-4 text-accent" strokeWidth={1.75} />
                {t('reports.totalDown')}
              </div>
              <p className={cn('mt-1 font-display text-h2', rated.length === 0 ? 'text-text-muted' : totalDown >= 1 ? STATUS_TEXT[statusOf(fleetPct ?? 100)] : 'text-ok')}>
                {rated.length === 0 ? t('reports.insufficient') : totalDown >= 1 ? fmtDuration(totalDown) : t('reports.downNone')}
              </p>
            </div>
          </div>

          {/* ⑤ Lista por router: un % y un tiempo sin datos por router */}
          <section className="rounded-2xl border border-border bg-surface p-5 md:p-6">
            <div className="mb-4 flex items-center gap-2">
              <CalendarDays className="h-4 w-4 text-accent" strokeWidth={1.75} />
              <h2 className="font-display text-h2 text-text-primary">{t('reports.availability')}</h2>
              <a
                href={`/api/reports/availability?range=${range}&n=${n}&format=csv`}
                download
                className="ml-auto inline-flex items-center gap-1 rounded-md border border-border px-2 py-1 text-[11px] font-medium text-text-secondary transition-colors hover:bg-hover hover:text-text-primary"
                title={t('reports.downloadCsv')}
              >
                <Download className="h-3 w-3" strokeWidth={2} />
                CSV
              </a>
            </div>
            <ul className="divide-y divide-border/60">
              {routers.map((r) => (
                <li key={r.id} className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3">
                  {/* Nombre + estado */}
                  <div className="flex min-w-40 items-center gap-2">
                    <span className={cn('h-2 w-2 shrink-0 rounded-full', r.sufficient ? STATUS_DOT[r.status] : 'bg-border-strong')} aria-hidden="true" />
                    <span className="font-medium text-text-primary">{routerLabel(r.id)}</span>
                    {r.sufficient ? (
                      <span className={cn('text-caption', STATUS_TEXT[r.status])}>{t(`reports.status_${r.status}`)}</span>
                    ) : (
                      <span className="text-caption text-text-muted">{t('reports.insufficient')}</span>
                    )}
                  </div>
                  {/* Barra de disponibilidad (#993): segmentos rectangulares
                      contiguos, uno por bucket, con tooltip de fecha y tiempo
                      sin datos. Atenuada si la cobertura es insuficiente (#987) */}
                  <div className={cn('flex min-w-24 flex-1 items-center gap-0.5', !r.sufficient && 'opacity-60')}>
                    {r.buckets.map((b) => {
                      const down = bucketDownMin(b, range)
                      const st = statusOf(b.upPct)
                      const label = bucketLabel(b)
                      const pctText = b.upPct >= 99.9 ? '100%' : `${b.upPct.toFixed(1)}%`
                      const downText = down >= 1 ? t('reports.downTime', { duration: fmtDuration(down) }) : t('reports.downNone')
                      return (
                        <Tooltip key={b.bucket}>
                          <TooltipTrigger
                            aria-label={`${label}: ${pctText}, ${downText}`}
                            className={cn(
                              'h-4 min-w-1 flex-1 rounded-[2px] transition-transform duration-150 hover:scale-y-125',
                              STATUS_DOT[st],
                            )}
                          />
                          <TooltipContent
                            side="top"
                            sideOffset={6}
                            className="border border-border-strong bg-elevated text-text-primary shadow-xl"
                          >
                            <p className="font-medium">{label}</p>
                            <p className={cn('text-caption', STATUS_TEXT[st])}>
                              {pctText} · {t(`reports.status_${st}`)}
                            </p>
                            <p className="text-caption text-text-secondary">{downText}</p>
                          </TooltipContent>
                        </Tooltip>
                      )
                    })}
                  </div>
                  {/* % agregado + tiempo sin datos en unidades humanas; con
                      cobertura insuficiente no se inventa un número (#987) */}
                  <div className="ml-auto text-right">
                    {r.sufficient ? (
                      <>
                        <span className={cn('font-mono text-mono-sm font-semibold', STATUS_TEXT[r.status])}>
                          {r.pct >= 99.9 ? '100%' : `${r.pct.toFixed(1)}%`}
                        </span>
                        <p className="text-caption text-text-muted">
                          {r.downMin >= 1 ? t('reports.downTime', { duration: fmtDuration(r.downMin) }) : t('reports.downNone')}
                        </p>
                      </>
                    ) : (
                      <p className="text-caption text-text-muted">
                        {t(range === 'hour' ? 'reports.coverageHours' : 'reports.coverage', { days: r.days, total: n })}
                      </p>
                    )}
                  </div>
                </li>
              ))}
            </ul>
            <p className="mt-4 text-caption text-text-muted">{t('reports.footnote')}</p>
          </section>

          {/* #2374: Insights (caidas, horas punta y semana tipica de presencia) */}
          <InsightsReports />

          {/* #1493: histórico de presencia por cliente (datos ya capturados) */}
          <ClientPresenceSection />
        </>
      )}
      </div>
    </div>
  )
}

// ---------------------------------------------------------------------------
// #1493: histórico de presencia por cliente. La captura nunca se dejó de hacer
// (device_events #184 + roam_events #771) y el endpoint sigue vivo
// (GET /api/devices/{mac}/presence); #985 solo retiró esta vista.
// ---------------------------------------------------------------------------
interface PresenceInterval {
  routerId: string
  /** AP dentro del router cuando se conoce (#2570). */
  ap?: string
  startMs: number
  endMs: number | null
}

interface PresenceData {
  mac: string
  days: number
  nowMs: number
  intervals: PresenceInterval[]
  connects24h: number
}

/** Inicio del día local de un instante (ms). */
function startOfDayMs(ms: number): number {
  const d = new Date(ms)
  d.setHours(0, 0, 0, 0)
  return d.getTime()
}

function fmtSpan(ms: number): string {
  const min = Math.round(ms / 60000)
  const h = Math.floor(min / 60)
  const m = min % 60
  if (h === 0) return `${m} min`
  return m === 0 ? `${h} h` : `${h} h ${m} min`
}

function ClientPresenceSection() {
  const { t, i18n } = useTranslation()
  const { devices } = useNetPulse()
  const [days, setDays] = useState(7)
  const [mac, setMac] = useState('')
  const [query, setQuery] = useState('')
  const [open, setOpen] = useState(false)
  const [data, setData] = useState<PresenceData | null>(null)
  const [status, setStatus] = useState<'idle' | 'loading' | 'error' | 'noapi'>('idle')

  const clients = useMemo(() => {
    const q = query.trim().toLowerCase()
    return devices
      .filter((d) => d.mac)
      .filter((d) => !q || `${d.name ?? ''} ${d.ip ?? ''} ${d.mac}`.toLowerCase().includes(q))
      .sort((a, b) => (a.name || a.ip || a.mac).localeCompare(b.name || b.ip || b.mac))
      .slice(0, 50)
  }, [devices, query])

  const label = (d: { name?: string; ip?: string; mac: string }) => d.name || d.ip || d.mac
  const selected = devices.find((d) => d.mac === mac)

  useEffect(() => {
    if (!mac) {
      setData(null)
      setStatus('idle')
      return
    }
    let cancelled = false
    setStatus('loading')
    fetchJson<PresenceData>(`/api/devices/${encodeURIComponent(mac)}/presence?days=${days}`)
      .then((res) => {
        if (cancelled) return
        if (res.ok) {
          setData(res.data)
          setStatus('idle')
        } else if (res.kind === 'no-api') {
          setData(null)
          setStatus('noapi')
        } else {
          setData(null)
          setStatus('error')
        }
      })
      .catch(() => {
        if (!cancelled) {
          setData(null)
          setStatus('error')
        }
      })
    return () => {
      cancelled = true
    }
  }, [mac, days])

  const now = data?.nowMs ?? Date.now()
  const dayStarts = Array.from({ length: days }, (_, i) => startOfDayMs(now) - (days - 1 - i) * 86_400_000)
  const rangeStart = dayStarts[0] ?? startOfDayMs(now) - (days - 1) * 86_400_000
  const spans = (data?.intervals ?? [])
    .map((iv) => ({ routerId: iv.routerId, ap: iv.ap, s: Math.max(iv.startMs, rangeStart), e: Math.min(iv.endMs ?? now, now) }))
    .filter((iv) => iv.e > iv.s)
  const totalMs = spans.reduce((acc, iv) => acc + (iv.e - iv.s), 0)

  const lang = i18n.language || 'es'
  const dayFmt = new Intl.DateTimeFormat(lang, { day: '2-digit', month: '2-digit' })
  const timeFmt = new Intl.DateTimeFormat(lang, { hour: '2-digit', minute: '2-digit' })

  return (
    <section className="rounded-2xl border border-border bg-surface p-5 md:p-6">
      <div className="mb-4 flex flex-wrap items-start gap-3">
        <Users className="mt-1 h-4 w-4 text-accent" strokeWidth={1.75} />
        <div className="min-w-0 flex-1">
          <h2 className="font-display text-h2 text-text-primary">{t('reports.presence.title')}</h2>
          <p className="mt-1 text-caption text-text-muted">{t('reports.presence.caption')}</p>
        </div>
        <label className="flex items-center gap-2 text-caption text-text-muted">
          {t('reports.presence.range')}
          <select
            value={days}
            onChange={(e) => setDays(Number(e.target.value))}
            className="h-9 rounded-lg border border-border bg-canvas px-2 text-sm text-text-primary"
          >
            <option value={7}>{t('reports.presence.days', { n: 7 })}</option>
            <option value={30}>{t('reports.presence.days', { n: 30 })}</option>
          </select>
        </label>
      </div>

      <div className="relative max-w-md">
        <input
          type="search"
          value={query}
          placeholder={t('reports.presence.search')}
          aria-label={t('reports.presence.search')}
          onChange={(e) => {
            setQuery(e.target.value)
            setOpen(true)
            setMac('')
          }}
          onFocus={() => setOpen(true)}
          onBlur={() => window.setTimeout(() => setOpen(false), 120)}
          className="h-9 w-full rounded-lg border border-border bg-canvas px-3 text-sm text-text-primary placeholder:text-text-muted"
        />
        {open && (
          <ul className="absolute z-20 mt-1 max-h-64 w-full overflow-auto rounded-lg border border-border bg-surface shadow-lg">
            {clients.length === 0 && <li className="px-3 py-2 text-sm text-text-muted">{t('reports.presence.noMatch')}</li>}
            {clients.map((d) => (
              <li key={d.mac}>
                <button
                  type="button"
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => {
                    setMac(d.mac)
                    setQuery(label(d))
                    setOpen(false)
                  }}
                  className="flex w-full items-center justify-between gap-3 px-3 py-2 text-left text-sm text-text-primary hover:bg-elevated"
                >
                  <span className="truncate">{label(d)}</span>
                  <span className="shrink-0 text-caption text-text-muted">{d.ip || d.mac}</span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>

      {!mac && <p className="mt-4 text-sm text-text-muted">{t('reports.presence.pick')}</p>}
      {mac && status === 'loading' && <p className="mt-4 text-sm text-text-muted">{t('reports.presence.loading')}</p>}
      {mac && status === 'error' && <p className="mt-4 text-sm text-danger">{t('reports.presence.error')}</p>}
      {mac && status === 'noapi' && <p className="mt-4 text-sm text-text-muted">{t('reports.presence.noapi')}</p>}

      {mac && status === 'idle' && data && (
        <>
          <div className="mt-4 flex flex-wrap items-center gap-x-6 gap-y-2 text-sm text-text-secondary">
            <span>
              {t('reports.presence.online')}: <span className="text-text-primary">{fmtSpan(totalMs)}</span>
            </span>
            <span>
              {t('reports.presence.sessions')}: <span className="text-text-primary">{spans.length}</span>
            </span>
            <span>
              {t('reports.presence.connects24h')}: <span className="text-text-primary">{data.connects24h}</span>
            </span>
          </div>

          {spans.length === 0 ? (
            <p className="mt-4 text-sm text-text-muted">
              {t('reports.presence.empty')}
              {selected?.lastSeenMs
                ? ` ${t('reports.presence.lastSeen', { when: relTimeFromTs(Math.floor((selected.lastSeenMs ?? 0) / 1000)) ?? '' })}`
                : ''}
            </p>
          ) : (
            <div className="mt-4 space-y-1">
              {dayStarts.map((dayStart) => {
                const dayEnd = dayStart + 86_400_000
                const daySpans = spans
                  .map((iv) => ({ ...iv, s: Math.max(iv.s, dayStart), e: Math.min(iv.e, dayEnd) }))
                  .filter((iv) => iv.e > iv.s)
                return (
                  <div key={dayStart} className="flex items-center gap-3">
                    <span className="w-12 shrink-0 text-caption tabular-nums text-text-muted">{dayFmt.format(dayStart)}</span>
                    <div className="relative h-3 flex-1 overflow-hidden rounded-full bg-elevated">
                      {daySpans.map((iv, i) => (
                        <div
                          key={i}
                          className="absolute top-0 h-full bg-accent/80"
                          style={{
                            left: `${((iv.s - dayStart) / 86_400_000) * 100}%`,
                            width: `${((iv.e - iv.s) / 86_400_000) * 100}%`,
                          }}
                          title={`${timeFmt.format(iv.s)} - ${timeFmt.format(iv.e)}${iv.routerId ? ` · ${iv.routerId}` : ''}${iv.ap ? ` · ${t('devices.detail.ap')} ${iv.ap}` : ''}`}
                        />
                      ))}
                    </div>
                    <span className="w-20 shrink-0 text-right text-caption tabular-nums text-text-muted">
                      {daySpans.length > 0 ? fmtSpan(daySpans.reduce((a, iv) => a + (iv.e - iv.s), 0)) : '—'}
                    </span>
                  </div>
                )
              })}
              <div className="flex items-center justify-between pt-1 text-caption text-text-muted">
                <span>00:00</span>
                <span>12:00</span>
                <span>24:00</span>
              </div>
            </div>
          )}
        </>
      )}
    </section>
  )
}
