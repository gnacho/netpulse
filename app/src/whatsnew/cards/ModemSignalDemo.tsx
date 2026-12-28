import { RadioTower } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

/**
 * Demo de la conexión móvil (#2408): señal de LTE y 5G por separado,
 * portadoras activas con su banda y el histórico que se llena mientras se lee
 * el módem. El módem de verdad lo lee el agente desde wwand.
 */
const CELLS = [
  { tech: 'LTE', band: 'B3 · 20 MHz', rsrp: '-92 dBm', quality: 'good', bars: [9, 11, 10, 13, 12, 14] },
  { tech: '5G', band: 'n78 · 100 MHz', rsrp: '-78 dBm', quality: 'excellent', bars: [14, 17, 16, 19, 18, 21] },
] as const

const HISTORY = [11, 14, 13, 16, 15, 18, 17, 20, 19, 22, 21, 24]

export function ModemSignalDemo() {
  const { t } = useTranslation()
  const step = useDemoClock(10, 380)
  const visible = step + 1

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2.5">
      <div className="rounded-lg border border-border bg-surface p-3">
        <div className="flex items-center justify-between gap-2">
          <span className="flex min-w-0 items-center gap-1.5">
            <RadioTower className="h-3.5 w-3.5 shrink-0 text-accent" strokeWidth={1.75} aria-hidden="true" />
            <span className="truncate text-[10px] font-semibold uppercase tracking-wide text-text-muted">
              {t('routerDetail.modem.title')}
            </span>
          </span>
          <span className="flex shrink-0 items-center gap-1.5 rounded-md bg-ok/10 px-1.5 py-0.5 text-[10px] font-medium text-ok">
            <span className="h-1.5 w-1.5 rounded-full bg-ok" aria-hidden="true" />
            {t('routerDetail.modem.connected')}
          </span>
        </div>

        <div className="mt-2 grid grid-cols-2 gap-2">
          {CELLS.map((cell) => (
            <div key={cell.tech} className="rounded-md border border-border/60 bg-elevated/30 px-2 py-1.5">
              <div className="flex items-baseline justify-between gap-1">
                <span className="text-[11px] font-semibold text-text-primary">{cell.tech}</span>
                <span className="truncate font-mono text-[9px] text-text-muted">{cell.band}</span>
              </div>
              <div className="mt-1 flex items-end justify-between gap-1">
                <span className="font-mono text-[11px] text-text-primary">{cell.rsrp}</span>
                <span
                  className={cn(
                    'shrink-0 rounded px-1 py-0.5 text-[9px] font-medium',
                    cell.quality === 'excellent' ? 'bg-ok/10 text-ok' : 'bg-warn/10 text-warn',
                  )}
                >
                  {t(`routerDetail.modem.quality.${cell.quality}`)}
                </span>
              </div>
              <div className="mt-1.5 flex h-5 items-end gap-0.5" aria-hidden="true">
                {cell.bars.map((h, i) => (
                  <span
                    key={i}
                    className={cn('flex-1 rounded-sm', i < visible % cell.bars.length + 1 ? 'bg-accent/70' : 'bg-border/50')}
                    style={{ height: `${h}px` }}
                  />
                ))}
              </div>
            </div>
          ))}
        </div>

        <div className="mt-2 flex items-center gap-1.5 border-t border-border pt-2">
          <span className="shrink-0 text-[9px] uppercase text-text-muted">{t('routerDetail.modem.carriers')}</span>
          <span className="truncate rounded bg-accent-soft px-1.5 py-0.5 font-mono text-[9px] text-accent">B3 · 20 MHz</span>
          <span className="truncate rounded bg-accent-soft px-1.5 py-0.5 font-mono text-[9px] text-accent">n78 · 100 MHz</span>
        </div>
      </div>

      <div className="rounded-lg border border-border bg-surface px-3 py-2">
        <div className="flex h-10 items-end gap-1" aria-hidden="true">
          {HISTORY.map((h, i) => (
            <span
              key={i}
              className={cn(
                'flex-1 rounded-sm transition-colors duration-200',
                i < visible ? 'bg-accent/70' : 'bg-border/40',
              )}
              style={{ height: `${h}px` }}
            />
          ))}
        </div>
      </div>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.modem-signal.caption')}
      </p>
    </div>
  )
}
