import { TriangleAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

/**
 * Demo de la serie OpenWrt sin soporte (#2346): la ficha de la unidad pasa de
 * mostrar solo la versión instalada a añadir el badge EOL y el aviso con el
 * enlace a la lista de soporte.
 */
export function FirmwareEolDemo() {
  const { t } = useTranslation()
  const step = useDemoClock(10, 420)
  const flagged = step >= 3

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2.5">
      <div className="rounded-lg border border-border bg-surface p-3">
        <div className="flex items-center gap-2">
          <span className="flex h-7 w-7 items-center justify-center rounded-lg bg-accent-soft font-display text-[11px] font-semibold text-accent">
            G
          </span>
          <div className="min-w-0">
            <p className="truncate text-caption font-semibold text-text-primary">Gateway</p>
            <p className="truncate font-mono text-[10px] text-text-muted">GL.iNet Flint 2</p>
          </div>
        </div>
        <div className="mt-2.5">
          <p className="text-[9px] font-medium uppercase tracking-[0.06em] text-text-muted">FIRMWARE</p>
          <div className="mt-0.5 flex flex-wrap items-center gap-1.5 font-mono text-[11px] text-text-secondary">
            <span>OpenWrt 24.10.8</span>
            <span
              className={cn(
                'rounded-full bg-warn/10 px-1.5 py-0.5 text-[10px] font-semibold text-warn transition-all duration-300',
                flagged ? 'opacity-100' : 'scale-90 opacity-0',
              )}
            >
              {t('routers.firmwareEolBadge', { series: '24.10' })}
            </span>
          </div>
        </div>
      </div>

      <div
        className={cn(
          'flex items-start gap-2 rounded-lg border border-warn/30 bg-warn/10 px-2.5 py-2 transition-all duration-300',
          flagged ? 'translate-y-0 opacity-100' : 'translate-y-1 opacity-0',
        )}
      >
        <TriangleAlert className="mt-0.5 h-3.5 w-3.5 shrink-0 text-warn" strokeWidth={1.75} aria-hidden="true" />
        <p className="text-[10px] leading-snug text-warn">{t('routers.firmwareEolHint', { series: '24.10' })}</p>
      </div>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.firmware-eol.caption')}
      </p>
    </div>
  )
}
