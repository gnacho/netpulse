import { Search, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

const NODES = [
  { id: 'gateway', name: 'Gateway', ip: '192.168.1.1', mac: 'A4:2B:8C:10:00:01' },
  { id: 'salon', name: 'Salón', ip: '192.168.1.22', mac: '94:83:C4:99:99:99' },
  { id: 'pixel8', name: 'Pixel 8', ip: '192.168.1.57', mac: '8C:EA:48:5D:11:22' },
  { id: 'pixeltv', name: 'Pixel TV', ip: '192.168.1.58', mac: '8C:EA:48:5D:11:23' },
]

/**
 * Demo del buscador de topología (#2344): escribe "Pixel", enseña el contador
 * de coincidencias y recorre la primera y la segunda como hace Enter.
 */
export function TopologySearchDemo() {
  const { t } = useTranslation()
  const step = useDemoClock(14, 320)
  const query = step === 0 ? '' : step === 1 ? 'P' : step === 2 ? 'Pi' : step === 3 ? 'Pix' : 'Pixel'
  const q = query.trim().toLowerCase()
  const compact = q.replace(/[:-]/g, '')
  const matches = !q
    ? []
    : NODES.filter(
        (n) =>
          n.name.toLowerCase().includes(q) ||
          n.ip.includes(q) ||
          n.mac.toLowerCase().includes(q) ||
          n.mac.toLowerCase().replace(/[:-]/g, '').includes(compact),
      )
  const matchIdx = matches.length > 0 ? (step >= 9 ? 1 : 0) % matches.length : 0
  const activeId = matches[matchIdx]?.id ?? null
  const searching = q.length > 0

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2">
      <div className="flex items-center gap-2">
        <div className="relative min-w-0 flex-1">
          <Search
            className="pointer-events-none absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-text-muted"
            strokeWidth={1.75}
            aria-hidden="true"
          />
          <div className="flex h-9 items-center rounded-xl border border-border bg-elevated pl-8 pr-7 text-sm">
            <span className={cn('truncate', query ? 'text-text-primary' : 'text-text-muted')}>
              {query || t('topology.search.placeholder')}
            </span>
          </div>
          {query && (
            <X
              className="absolute right-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-text-muted"
              strokeWidth={2}
              aria-hidden="true"
            />
          )}
        </div>
        {searching && (
          <span className="shrink-0 rounded-lg border border-border bg-elevated px-2 py-1 text-caption text-text-muted">
            {matches.length > 0
              ? t('topology.search.count', { current: matchIdx + 1, total: matches.length })
              : t('topology.search.noResults')}
          </span>
        )}
      </div>

      <ul className="space-y-1">
        {NODES.map((n) => {
          const active = n.id === activeId
          const dimmed = searching && !matches.some((m) => m.id === n.id)
          return (
            <li
              key={n.id}
              className={cn(
                'flex items-center justify-between gap-2 rounded-lg border px-2.5 py-1.5 transition-all duration-200',
                active
                  ? 'border-accent/60 bg-accent-soft'
                  : dimmed
                    ? 'border-border bg-canvas opacity-40'
                    : 'border-border bg-surface',
              )}
            >
              <span className={cn('truncate text-caption font-medium', active ? 'text-accent' : 'text-text-primary')}>
                {n.name}
              </span>
              <span className="shrink-0 font-mono text-[10px] text-text-muted">{n.ip}</span>
            </li>
          )
        })}
      </ul>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.topology-search.caption')}
      </p>
    </div>
  )
}
