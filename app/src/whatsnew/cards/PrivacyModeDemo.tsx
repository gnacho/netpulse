import { Eye, EyeOff } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

const ROWS = [
  { name: 'Pixel 8', ip: '192.168.1.57', mac: '9C:53:22:1A:4B:7E' },
  { name: 'Salón', ip: '192.168.1.22', mac: '94:83:C4:99:99:99' },
]

/**
 * Demo del modo privacidad (#2372): el botón de la barra superior difumina
 * IPs, MACs y nombres en toda la interfaz mientras las etiquetas siguen
 * legibles. La demo alterna el estado y aplica el mismo desenfoque.
 */
export function PrivacyModeDemo() {
  const { t } = useTranslation()
  const step = useDemoClock(12, 420)
  const on = step >= 4
  const label = on ? t('topbar.privacyDisable') : t('topbar.privacyEnable')
  const blur = on ? { filter: 'blur(5px)' } : undefined

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2">
      <div className="flex justify-end">
        <span
          title={label}
          aria-hidden="true"
          className={cn(
            'flex h-8 w-8 items-center justify-center rounded-lg border transition-colors duration-200',
            on
              ? 'border-accent/60 bg-accent-soft text-accent'
              : 'border-border bg-elevated text-text-secondary',
          )}
        >
          {on ? <EyeOff className="h-4 w-4" strokeWidth={1.75} /> : <Eye className="h-4 w-4" strokeWidth={1.75} />}
        </span>
      </div>

      <div className="space-y-1.5">
        {ROWS.map((r) => (
          <div key={r.mac} className="rounded-lg border border-border bg-surface px-3 py-2">
            <div className="flex items-center justify-between gap-2">
              <span
                className="truncate text-caption font-medium text-text-primary transition-[filter] duration-300"
                style={blur}
              >
                {r.name}
              </span>
              <span
                className="shrink-0 rounded-md bg-hover px-1.5 py-0.5 font-mono text-[10px] text-text-secondary transition-[filter] duration-300"
                style={blur}
              >
                {r.ip}
              </span>
            </div>
            <div className="mt-0.5 flex items-center gap-2 text-[10px]">
              <span className="font-mono uppercase tracking-[0.06em] text-text-muted">MAC</span>
              <span className="font-mono text-text-secondary transition-[filter] duration-300" style={blur}>
                {r.mac}
              </span>
            </div>
          </div>
        ))}
      </div>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.privacy-mode.caption')}
      </p>
    </div>
  )
}
