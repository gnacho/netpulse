import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronDown, TriangleAlert } from 'lucide-react'
import type { RackProblem } from '@/lib/rackProblems'

/** #2592: lista de problemas del rack, encima del canvas para que se vea lo
 *  que se resalta al pulsar cada entrada. */
export function ProblemsPanel({
  problems,
  nameOf,
  onSelect,
}: {
  problems: RackProblem[]
  nameOf: (mountId?: string) => string
  onSelect: (p: RackProblem) => void
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  if (problems.length === 0) return null
  return (
    <div
      className="absolute right-3 top-3 z-20 w-80 max-w-[calc(100%-1.5rem)] overflow-hidden rounded-xl border border-border bg-surface shadow-lg"
      data-testid="rack-problems"
    >
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
        className="flex min-h-9 w-full items-center gap-2 px-3 text-[13px] font-semibold text-text-primary"
      >
        <TriangleAlert size={15} className="shrink-0 text-warn" aria-hidden />
        <span className="flex-1 text-left">{t('rack.problems.title')}</span>
        <span className="rounded-full bg-warn/15 px-2 text-[12px] tabular-nums text-warn">{problems.length}</span>
        <ChevronDown size={15} className={'shrink-0 text-text-muted transition-transform ' + (open ? 'rotate-180' : '')} aria-hidden />
      </button>
      {open && (
        <ul className="max-h-64 overflow-y-auto border-t border-border">
          {problems.map((p) => (
            <li key={p.key} className="border-b border-border last:border-b-0">
              <button
                type="button"
                onClick={() => onSelect(p)}
                className="w-full px-3 py-2 text-left text-[12px] leading-snug text-text-secondary transition-colors hover:bg-accent/10 hover:text-text-primary"
              >
                {t(`rack.problems.${p.kind}`, {
                  a: nameOf(p.mountId),
                  b: nameOf(p.otherMountId),
                  port: p.port ?? '',
                  ports: p.ports?.join(', ') ?? '',
                })}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
