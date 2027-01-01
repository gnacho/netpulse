import { AnimatePresence, motion } from 'framer-motion'
import { TriangleAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useDemoClock } from '../useDemoClock'

/**
 * Demo del panel de problemas del rack (#2592): dos entradas, se resalta el
 * equipo de la primera, se corrige y la entrada desaparece.
 */
const UNITS = ['Patch 24', 'Switch 8', 'Router'] as const

export function RackProblemsDemo() {
  const { t } = useTranslation()
  // Ciclo de 3,8 s: los GIF de las notas se graban en ventanas de 4 s.
  const step = useDemoClock(10, 380)
  const selected = step >= 3 && step < 6
  const fixed = step >= 6
  const problems = [
    ...(fixed ? [] : [{ key: 'port', text: t('rack.problems.cable_missing_port', { a: 'Switch 8', port: '9' }) }]),
    { key: 'link', text: t('rack.problems.link_undeclared', { a: 'Router', b: 'Patch 24' }) },
  ]

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2.5">
      <div className="space-y-1 rounded-lg border border-border bg-canvas p-2">
        {UNITS.map((name) => (
          <div
            key={name}
            className={`flex items-center justify-between rounded border px-2 py-1 transition-colors ${
              selected && name === 'Switch 8' ? 'border-accent bg-accent/15' : 'border-border bg-elevated'
            }`}
          >
            <span className="text-[10px] font-medium text-text-primary">{name}</span>
            <span className="flex gap-0.5" aria-hidden="true">
              {Array.from({ length: 8 }, (_, i) => (
                <span key={i} className="h-1.5 w-1.5 rounded-[1px] bg-text-muted/50" />
              ))}
            </span>
          </div>
        ))}
      </div>

      <div className="overflow-hidden rounded-lg border border-border bg-surface">
        <div className="flex items-center gap-1.5 px-2.5 py-1.5">
          <TriangleAlert className="h-3.5 w-3.5 shrink-0 text-warn" strokeWidth={1.75} aria-hidden="true" />
          <span className="flex-1 text-[11px] font-semibold text-text-primary">{t('rack.problems.title')}</span>
          <span className="rounded-full bg-warn/15 px-1.5 text-[10px] tabular-nums text-warn">{problems.length}</span>
        </div>
        <AnimatePresence initial={false}>
          {problems.map((p) => (
            <motion.p
              key={p.key}
              initial={{ opacity: 0, height: 0 }}
              animate={{ opacity: 1, height: 'auto' }}
              exit={{ opacity: 0, height: 0 }}
              transition={{ duration: 0.25 }}
              className={`overflow-hidden border-t border-border text-[10px] leading-snug ${
                selected && p.key === 'port' ? 'bg-accent/10 text-text-primary' : 'text-text-secondary'
              }`}
            >
              <span className="block px-2.5 py-1.5">{p.text}</span>
            </motion.p>
          ))}
        </AnimatePresence>
      </div>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">{t('whatsnew.cards.rack-problems.caption')}</p>
    </div>
  )
}
