import { Check, RefreshCw, Router } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

/**
 * Demo de las dos cadencias por unidad (#2444, #2505).
 *
 * Son dos cosas distintas y las dos tenían que ser alcanzables: el sondeo manda
 * sobre lo que el servidor sale a buscar por SSH, y el push sobre lo que el
 * agente envía por su cuenta. La del agente vive en la config que escribe su
 * instalador, así que guardar el número no cambiaría nada: por eso el panel
 * reinstala el agente y dice que lo está haciendo mientras tarda.
 *
 * El reloj recorre los tres estados: el formulario con las dos cadencias, el
 * guardado que encadena la reinstalación, y el agente ya empujando con la nueva.
 */
export function UnitCadenceDemo() {
  const { t } = useTranslation()
  // Ciclo de 3,8 s: la ventana con la que se graban los GIF de las notas es de
  // 4 s, así que un ciclo más largo se quedaría sin enseñar el final.
  const step = useDemoClock(10, 380)
  const reinstalando = step >= 4 && step < 7
  const aplicado = step >= 7

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2.5">
      <div className="rounded-lg border border-border bg-surface p-3">
        <div className="flex items-center gap-2">
          <Router className="h-3.5 w-3.5 shrink-0 text-text-muted" strokeWidth={1.75} aria-hidden="true" />
          <p className="truncate text-caption font-semibold text-text-primary">
            {t('whatsnew.cards.unit-cadence.panel')}
          </p>
        </div>

        <div className="mt-2.5 space-y-2">
          <div className="flex items-baseline justify-between gap-2">
            <span className="text-[10px] text-text-muted">
              {t('whatsnew.cards.unit-cadence.polling')}
            </span>
            <span className="rounded border border-border bg-elevated px-1.5 py-0.5 font-mono text-[11px] text-text-secondary">
              1800
            </span>
          </div>
          <div className="flex items-baseline justify-between gap-2">
            <span className="text-[10px] text-text-muted">
              {t('whatsnew.cards.unit-cadence.agentPush')}
            </span>
            <span
              className={cn(
                'rounded border px-1.5 py-0.5 font-mono text-[11px] transition-colors duration-300',
                step >= 2
                  ? 'border-accent bg-accent/10 text-accent'
                  : 'border-border bg-elevated text-text-muted',
              )}
            >
              {step >= 2 ? '300' : t('whatsnew.cards.unit-cadence.default')}
            </span>
          </div>
        </div>
      </div>

      <div
        className={cn(
          'flex items-start gap-2 rounded-lg border px-2.5 py-2 transition-all duration-300',
          reinstalando && 'translate-y-0 border-accent/30 bg-accent/10 opacity-100',
          aplicado && 'translate-y-0 border-ok/30 bg-ok/10 opacity-100',
          !reinstalando && !aplicado && 'translate-y-1 border-border opacity-0',
        )}
      >
        {aplicado ? (
          <Check className="mt-0.5 h-3.5 w-3.5 shrink-0 text-ok" strokeWidth={2} aria-hidden="true" />
        ) : (
          <RefreshCw className="mt-0.5 h-3.5 w-3.5 shrink-0 animate-spin text-accent" strokeWidth={1.75} aria-hidden="true" />
        )}
        <p className={cn('text-[10px] leading-snug', aplicado ? 'text-ok' : 'text-accent')}>
          {aplicado
            ? t('whatsnew.cards.unit-cadence.applied')
            : t('whatsnew.cards.unit-cadence.reinstalling')}
        </p>
      </div>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.unit-cadence.caption')}
      </p>
    </div>
  )
}
