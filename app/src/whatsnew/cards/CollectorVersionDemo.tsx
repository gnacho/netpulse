import { HardDrive, TriangleAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

/**
 * Demo de la versión del colector (#2426, #2419).
 *
 * El colector no publicaba su versión y no tiene ruta de actualización, así que
 * una instalación se quedaba con la build con la que nació, indefinidamente y
 * en silencio: la instancia auditada corría un colector cuatro meses y cincuenta
 * versiones por detrás del servidor que tenía al lado. Ahora la publica en su
 * propia base de datos, Ajustes la enseña junto a la del servidor, y cuando se
 * queda atrás la alerta lo dice y trae el remedio en vez de repetir el problema.
 */
export function CollectorVersionDemo() {
  const { t } = useTranslation()
  const step = useDemoClock(12, 440)
  const behind = step >= 4

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2.5">
      <div className="rounded-lg border border-border bg-surface p-3">
        <div className="flex items-center gap-2">
          <HardDrive className="h-3.5 w-3.5 shrink-0 text-text-muted" strokeWidth={1.75} aria-hidden="true" />
          <p className="truncate text-caption font-semibold text-text-primary">
            {t('whatsnew.cards.collector-version.panel')}
          </p>
        </div>

        <div className="mt-2.5 space-y-1.5">
          <div className="flex items-baseline justify-between gap-2">
            <span className="text-[10px] text-text-muted">
              {t('whatsnew.cards.collector-version.server')}
            </span>
            <span className="font-mono text-[11px] text-text-secondary">2.60.0</span>
          </div>
          <div className="flex items-baseline justify-between gap-2">
            <span className="text-[10px] text-text-muted">
              {t('whatsnew.cards.collector-version.collector')}
            </span>
            <span className="flex items-center gap-1.5">
              <span className="font-mono text-[11px] text-text-secondary">2.51.0</span>
              <span
                className={cn(
                  'rounded-full bg-warn/10 px-1.5 py-0.5 text-[10px] font-semibold text-warn transition-all duration-300',
                  behind ? 'opacity-100' : 'scale-90 opacity-0',
                )}
              >
                {t('whatsnew.cards.collector-version.badge')}
              </span>
            </span>
          </div>
        </div>
      </div>

      <div
        className={cn(
          'flex items-start gap-2 rounded-lg border border-warn/30 bg-warn/10 px-2.5 py-2 transition-all duration-300',
          behind ? 'translate-y-0 opacity-100' : 'translate-y-1 opacity-0',
        )}
      >
        <TriangleAlert className="mt-0.5 h-3.5 w-3.5 shrink-0 text-warn" strokeWidth={1.75} aria-hidden="true" />
        <p className="text-[10px] leading-snug text-warn">
          {t('whatsnew.cards.collector-version.alert')}
        </p>
      </div>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.collector-version.caption')}
      </p>
    </div>
  )
}
