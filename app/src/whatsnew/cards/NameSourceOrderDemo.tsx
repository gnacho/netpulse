import { ArrowDown, ArrowUp } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

const DEFAULT_ORDER = ['reservation', 'dhcp', 'glinet', 'mdns', 'rdns'] as const
const SWAPPED_ORDER = ['dhcp', 'reservation', 'glinet', 'mdns', 'rdns'] as const

/**
 * Demo del orden global de fuentes de nombre (#2163): DHCP sube por delante
 * de la reserva con las flechas y "Guardar orden" queda listo para aplicar.
 */
export function NameSourceOrderDemo() {
  const { t } = useTranslation()
  const step = useDemoClock(12, 420)
  const swapped = step >= 6
  const order = swapped ? SWAPPED_ORDER : DEFAULT_ORDER

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2">
      <p className="text-caption font-medium text-text-primary">{t('settings.nameOrder.title')}</p>

      <ul className="space-y-1">
        {order.map((source, i) => (
          <li
            key={source}
            className={cn(
              'flex items-center gap-2 rounded-md border px-2 py-1 text-[11px] transition-colors duration-200',
              i === 0 && swapped
                ? 'border-accent/50 bg-accent-soft text-text-primary'
                : 'border-border bg-canvas text-text-secondary',
            )}
          >
            <span className="w-3 shrink-0 text-center font-mono text-[9px] text-text-muted">{i + 1}</span>
            <span className="min-w-0 flex-1 truncate">{t(`devices.detail.source.${source}`)}</span>
            <ArrowUp
              className={cn(
                'h-3 w-3',
                i === 0 && 'opacity-20',
                source === 'dhcp' && !swapped && 'text-accent',
              )}
              strokeWidth={1.75}
              aria-hidden="true"
            />
            <ArrowDown
              className={cn(
                'h-3 w-3',
                i === order.length - 1 && 'opacity-20',
                source === 'dhcp' && swapped && 'text-accent',
              )}
              strokeWidth={1.75}
              aria-hidden="true"
            />
          </li>
        ))}
      </ul>

      <div className="flex items-center justify-end gap-2">
        <span className="rounded-lg border border-border px-2 py-1 text-[10px] text-text-muted">
          {t('settings.nameOrder.reset')}
        </span>
        <span
          className={cn(
            'rounded-lg px-2 py-1 text-[10px] font-medium transition-colors duration-200',
            swapped ? 'bg-accent text-canvas' : 'bg-accent-soft text-accent',
          )}
        >
          {t('settings.nameOrder.save')}
        </span>
      </div>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.name-source-order.caption')}
      </p>
    </div>
  )
}
