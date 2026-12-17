import { Radar } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

const ROWS = [
  { name: 'br-lan', device: 'eth0.1', auto: true },
  { name: 'wan', device: 'eth1', auto: false },
] as const

/**
 * Demo del panel de descubrimiento de clientes (#2235): br-lan queda en
 * Automático (on) y wan pasa de On a Automático (off), que ignora la red del
 * uplink sin borrar historial.
 */
export function ClientDiscoveryDemo() {
  const { t } = useTranslation()
  const step = useDemoClock(12, 420)
  const wanMode = step < 6 ? 'on' : 'auto'

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2">
      <p className="text-caption font-medium text-text-primary">{t('routerDetail.discovery.title')}</p>
      <p className="text-[10px] leading-snug text-text-muted">{t('routerDetail.discovery.description')}</p>

      <ul className="space-y-1.5">
        {ROWS.map((r) => {
          const mode = r.auto ? 'auto' : wanMode
          const autoLabel = r.auto ? t('routerDetail.discovery.autoOn') : t('routerDetail.discovery.autoOff')
          const options = [
            { value: 'auto', label: autoLabel },
            { value: 'on', label: t('routerDetail.discovery.on') },
            { value: 'off', label: t('routerDetail.discovery.off') },
          ] as const
          const ignored = mode === 'auto' && !r.auto

          return (
            <li
              key={r.name}
              className={cn(
                'flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-surface px-2.5 py-2 transition-opacity duration-300',
                ignored && 'opacity-70',
              )}
            >
              <div className="flex min-w-0 items-center gap-1.5 text-[11px]">
                <Radar className="h-3.5 w-3.5 shrink-0 text-text-muted" strokeWidth={1.75} aria-hidden="true" />
                <span className="truncate font-semibold text-text-primary">{r.name}</span>
                <span className="truncate font-mono text-[10px] text-text-muted">· {r.device}</span>
              </div>
              <div
                className="inline-flex items-center gap-0.5 rounded-lg border border-border bg-elevated p-0.5"
                aria-hidden="true"
              >
                {options.map((o) => (
                  <span
                    key={o.value}
                    className={cn(
                      'rounded-md px-1.5 py-0.5 text-[9px] font-medium transition-colors duration-200',
                      o.value === mode ? 'bg-accent-soft text-accent' : 'text-text-secondary',
                    )}
                  >
                    {o.label}
                  </span>
                ))}
              </div>
            </li>
          )
        })}
      </ul>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.client-discovery.caption')}
      </p>
    </div>
  )
}
