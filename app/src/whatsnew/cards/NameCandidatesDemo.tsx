import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

const CANDIDATES = [
  { source: 'reservation', value: 'Shelly Plug S' },
  { source: 'dhcp', value: 'esp-plug-4a2c' },
  { source: 'glinet', value: 'shelly-plug-sala' },
  { source: 'mdns', value: 'shelly-plug-sala.local' },
  { source: 'rdns', value: 'plug.livingroom.lan' },
] as const

/**
 * Demo de todos los nombres candidatos de un cliente (#2163): la ficha los
 * revela en el orden del servidor y deja resaltado el que está en uso.
 */
export function NameCandidatesDemo() {
  const { t } = useTranslation()
  const step = useDemoClock(10, 420)
  const revealed = Math.min(CANDIDATES.length, Math.floor((step * CANDIDATES.length) / 6) + 1)
  const highlight = step >= 6

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2.5">
      <div className="rounded-lg border border-border bg-surface px-3 py-2">
        <p className="truncate text-caption font-medium text-text-primary">Shelly Plug S</p>
        <p className="truncate font-mono text-[10px] text-text-muted">9C:53:22:1A:4B:7E · 192.168.1.57</p>
      </div>

      <div className="min-w-0">
        <p className="mb-1 text-[9px] font-medium uppercase tracking-[0.06em] text-text-muted">
          {t('devices.detail.nameSource')}
        </p>
        <ul className="space-y-1">
          {CANDIDATES.map((c, i) => (
            <li
              key={c.source}
              className={cn(
                'flex items-center justify-between gap-2 rounded-md border px-2 py-1 text-[11px] transition-all duration-300',
                i < revealed ? 'opacity-100' : 'opacity-0',
                i === 0 && highlight
                  ? 'border-accent/50 bg-accent-soft text-text-primary'
                  : 'border-border bg-canvas text-text-secondary',
              )}
            >
              <span className="truncate font-mono">{c.value}</span>
              <span className="shrink-0 text-[10px] text-text-muted">
                {t(`devices.detail.source.${c.source}`)}
              </span>
            </li>
          ))}
        </ul>
      </div>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.name-candidates.caption')}
      </p>
    </div>
  )
}
