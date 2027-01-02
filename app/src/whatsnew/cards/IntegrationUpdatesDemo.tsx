import { RotateCw } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useDemoClock } from '../useDemoClock'

const ROWS = [
  { name: 'OPNsense', from: '1.2.0', to: '1.3.0' },
  { name: 'Kubernetes', from: '0.9.1', to: null },
] as const

/**
 * Demo de la versión nueva de una integración (#2668): la fila dice a qué
 * versión se puede pasar, se pulsa el botón y queda al día.
 */
export function IntegrationUpdatesDemo() {
  const { t } = useTranslation()
  // Ciclo de 3,8 s: los GIF de las notas se graban en ventanas de 4 s.
  const step = useDemoClock(10, 380)
  const updating = step >= 4 && step < 7
  const done = step >= 7

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2.5">
      {ROWS.map((r) => {
        const pending = r.to !== null && !done
        return (
          <div key={r.name} className="flex min-h-[72px] flex-col justify-center gap-2 rounded-lg border border-border bg-surface px-3 py-2">
            <div className="flex min-h-[26px] items-center justify-between gap-2">
              <span className="text-[12px] font-semibold text-text-primary">{r.name}</span>
              <span
                className={`flex h-[26px] items-center gap-1.5 rounded-md border text-[10px] font-medium transition-colors ${
                  pending ? `border-accent/40 px-2 text-accent ${updating ? 'bg-accent/20' : ''}` : 'border-border px-1.5 text-text-muted'
                }`}
              >
                <RotateCw
                  className={`h-3 w-3 ${updating && pending ? 'animate-spin' : ''}`}
                  strokeWidth={1.75}
                  aria-hidden="true"
                />
                {pending && t('integrations.actions.updateTo', { version: r.to })}
              </span>
            </div>
            <span className="text-[10px] tabular-nums text-text-secondary">
              {t('integrations.meta.version')}: {r.to !== null && done ? r.to : r.from}
              {pending && (
                <span className="ml-1.5 font-medium text-accent">({t('integrations.meta.available', { version: r.to })})</span>
              )}
            </span>
          </div>
        )
      })}

      <p className="mt-auto text-[10px] leading-tight text-text-muted">{t('whatsnew.cards.integration-updates.caption')}</p>
    </div>
  )
}
