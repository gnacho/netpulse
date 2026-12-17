import { Link2, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

/**
 * Demo de los enlaces de solo lectura (#2266): se elige el alcance y la
 * duración, se crea el enlace y queda la fila con su uso y el botón de revocar.
 */
export function ShareLinksDemo() {
  const { t } = useTranslation()
  const step = useDemoClock(12, 480)
  const unitScope = step >= 4
  const created = step >= 7

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2">
      <p className="flex items-center gap-1.5 text-caption font-semibold text-text-primary">
        <Link2 className="h-3.5 w-3.5 text-accent" strokeWidth={1.75} aria-hidden="true" />
        {t('settings.share.title')}
      </p>

      <div className="flex flex-wrap items-end gap-2">
        <div className="min-w-0">
          <p className="text-[9px] text-text-muted">{t('settings.share.scopeLabel')}</p>
          <div className="mt-0.5 flex h-7 items-center gap-1 rounded-lg border border-border bg-canvas px-2 text-[11px] text-text-primary">
            <span className="truncate">{unitScope ? t('settings.share.scopeUnit') : t('settings.share.scopeFleet')}</span>
            {unitScope && <span className="text-text-muted">· Salón</span>}
          </div>
        </div>
        <div>
          <p className="text-[9px] text-text-muted">{t('settings.share.hoursLabel')}</p>
          <div className="mt-0.5 flex h-7 items-center rounded-lg border border-border bg-canvas px-2 text-[11px] text-text-primary">
            24 h
          </div>
        </div>
        <span
          className={cn(
            'ml-auto inline-flex h-7 items-center rounded-lg bg-accent px-2.5 text-[11px] font-medium text-canvas transition-transform duration-200',
            created && 'scale-90 opacity-80',
          )}
        >
          {t('settings.share.create')}
        </span>
      </div>

      <div
        className={cn(
          'space-y-1 transition-all duration-300',
          created ? 'translate-y-0 opacity-100' : 'pointer-events-none translate-y-1 opacity-0',
        )}
      >
        <p className="text-[10px] text-text-muted">{t('settings.share.createdHint')}</p>
        <div className="truncate rounded-lg border border-border bg-canvas px-2 py-1 font-mono text-[10px] text-text-primary">
          https://netpulse.example/s/8f3k2m9q
        </div>
      </div>

      <ul className="space-y-1">
        {created ? (
          <li className="flex items-center justify-between gap-2 rounded-lg border border-border bg-canvas px-2 py-1 text-[10px]">
            <span className="truncate text-text-secondary">
              24 h · {t('settings.share.usesLabel', { count: 1 })}{' '}
              <span className="text-text-muted">{t('settings.share.neverUsed')}</span>
            </span>
            <span className="inline-flex shrink-0 items-center gap-1 text-text-muted">
              <Trash2 className="h-3 w-3" strokeWidth={1.75} aria-hidden="true" />
              {t('settings.share.revoke')}
            </span>
          </li>
        ) : (
          <li className="text-[10px] text-text-muted">{t('settings.share.empty')}</li>
        )}
      </ul>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.share-links.caption')}
      </p>
    </div>
  )
}
