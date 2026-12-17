import { ShieldOff } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

/**
 * Demo de las excepciones de alerta con caducidad (#2292): una activa que ve
 * subir sus coincidencias y otra ya caducada, ambas con su badge y fechas.
 */
export function AlertExceptionsDemo() {
  const { t, i18n } = useTranslation()
  const step = useDemoClock(10, 480)
  const lang = i18n.language || 'en'
  const fmt = (ts: number) =>
    new Intl.DateTimeFormat(lang, { day: '2-digit', month: 'short' }).format(ts)
  const now = Date.now()
  const rows = [
    {
      id: 'active',
      kind: 'unknown-device',
      host: 'Salón',
      target: 'lan3',
      hits: 3 + Math.floor(step / 2),
      expiresAt: now + 2 * 86_400_000,
      lastHit: now,
      expired: false,
    },
    {
      id: 'expired',
      kind: 'wan-down',
      host: 'Gateway',
      target: 'wan',
      hits: 12,
      expiresAt: now - 86_400_000,
      lastHit: now - 2 * 86_400_000,
      expired: true,
    },
  ]

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2">
      <p className="text-caption font-medium text-text-primary">{t('alerts.exceptions.title')}</p>

      <div className="space-y-1.5">
        {rows.map((x) => (
          <div
            key={x.id}
            className={cn(
              'flex items-start gap-2.5 rounded-xl border border-border bg-elevated p-2.5 transition-opacity duration-200',
              x.expired && 'opacity-60',
            )}
          >
            <span
              className={cn(
                'flex h-7 w-7 shrink-0 items-center justify-center rounded-lg',
                x.expired ? 'bg-danger/10 text-danger' : 'bg-accent/10 text-accent',
              )}
            >
              <ShieldOff className="h-3.5 w-3.5" strokeWidth={1.75} aria-hidden="true" />
            </span>
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-1">
                <span className="text-[11px] font-medium text-text-primary">
                  {t(`alerts.types.${x.kind}.title`)}
                </span>
                <span className="rounded-md bg-surface px-1 py-0.5 text-[10px] text-text-muted">{x.host}</span>
                <span className="rounded-md bg-surface px-1 py-0.5 text-[10px] text-text-muted">{x.target}</span>
                {x.expired && (
                  <span className="rounded-md bg-danger/10 px-1 py-0.5 text-[9px] font-bold uppercase tracking-[0.05em] text-danger">
                    {t('alerts.exceptions.expired')}
                  </span>
                )}
              </div>
              <p className="mt-0.5 text-[10px] text-text-muted">
                {t('alerts.exceptions.hits', { count: x.hits })} ·{' '}
                {t('alerts.exceptions.expiresOn', { date: fmt(x.expiresAt) })} ·{' '}
                {t('alerts.exceptions.lastHit', { date: fmt(x.lastHit) })}
              </p>
            </div>
          </div>
        ))}
      </div>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.alert-exceptions.caption')}
      </p>
    </div>
  )
}
