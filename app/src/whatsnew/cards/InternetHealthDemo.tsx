import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

/**
 * Demo de Internet health (#335, #343): la línea se mide desde el router
 * principal, cada caída queda con su hora y duración, y cuando se confirma un
 * corte el router traza la ruta y dice dónde se paró.
 */
const SEGMENT_A = '0,25 20,27 40,24 60,26 80,23'
const SEGMENT_B = '124,24 140,26 160,25 180,23 200,24'

export function InternetHealthDemo() {
  const { t } = useTranslation()
  // Ciclo de 3,8 s: los GIF de las notas se graban en ventanas de 4 s.
  const step = useDemoClock(10, 380)
  const down = step >= 5

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2.5">
      <div className="rounded-lg border border-border bg-surface p-3">
        <div className="flex items-center justify-between gap-2">
          <span className="truncate text-[10px] font-semibold uppercase tracking-wide text-text-muted">
            {t('home.internet.title')}
          </span>
          <span
            className={cn(
              'flex shrink-0 items-center gap-1.5 rounded-md px-1.5 py-0.5 text-[10px] font-medium transition-colors duration-300',
              down ? 'bg-danger/10 text-danger' : 'bg-ok/10 text-ok',
            )}
          >
            <span className={cn('h-1.5 w-1.5 rounded-full', down ? 'bg-danger' : 'bg-ok')} aria-hidden="true" />
            {down ? t('home.internet.state.down') : t('home.internet.state.up')}
          </span>
        </div>

        <svg viewBox="0 0 200 48" className="mt-2 h-16 w-full" preserveAspectRatio="none" aria-hidden="true">
          <rect x="82" y="0" width="38" height="48" fill="rgb(var(--danger) / 0.12)" />
          <line x1="0" y1="40" x2="200" y2="40" stroke="rgb(var(--border))" strokeWidth="0.5" />
          <polyline points={SEGMENT_A} fill="none" stroke="rgb(var(--accent))" strokeWidth="1.5" />
          <polyline points={SEGMENT_B} fill="none" stroke="rgb(var(--accent))" strokeWidth="1.5" />
        </svg>

        <div className="flex items-center justify-between gap-2 text-[10px]">
          <span className="text-text-muted">{t('home.internet.subtitle')}</span>
          <span className={cn('shrink-0 font-mono', down ? 'text-danger' : 'text-text-secondary')}>
            {down ? t('home.internet.noAnswer') : '12 ms'}
          </span>
        </div>
      </div>

      <div
        className={cn(
          'rounded-lg border px-3 py-2 transition-colors duration-300',
          down ? 'border-danger/40 bg-danger/10' : 'border-border bg-surface',
        )}
      >
        <div className="flex items-center justify-between gap-2 text-[10px]">
          <span className="font-semibold text-text-primary">{t('home.internet.outages')}</span>
          <span className="shrink-0 font-mono text-text-muted">12:40 - 12:52</span>
        </div>
        <p className="mt-0.5 truncate text-[10px] text-text-secondary">{t('home.internet.break.noRoute')}</p>
      </div>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.internet-health.caption')}
      </p>
    </div>
  )
}
