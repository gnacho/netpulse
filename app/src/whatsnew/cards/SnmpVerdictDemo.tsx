import { ShieldAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

/**
 * Demo de los cuatro veredictos de la alerta de SNMP (#2430, #2434, #2442).
 *
 * Antes la alerta decía siempre lo mismo: que el aparato responde al ping pero
 * el SNMP falla, así que revisa la community y el puerto. Esa frase afirmaba
 * una medición que en muchos hosts no se había hecho, y mandaba a arreglar una
 * community inexistente en un switch que seguía entregando sus puertos por otra
 * vía. Ahora la alerta dice CÓMO se probó que el aparato está vivo, y cuándo el
 * sondeo SNMP es redundante en vez de una avería.
 *
 * La demo recorre los cuatro veredictos porque el valor del cambio está justo
 * ahí: una sola alerta que ahora distingue cuatro verdades distintas.
 */
/** Los cuatro veredictos que puede dar un sondeo SNMP que falla de verdad. */
const VERDICTS = [
  { key: 'icmp', tone: 'warn' },
  { key: 'tcp', tone: 'warn' },
  { key: 'unverified', tone: 'warn' },
  { key: 'redundant', tone: 'ok' },
] as const

export function SnmpVerdictDemo() {
  const { t } = useTranslation()
  const step = useDemoClock(16, 520)
  const verdict = Math.floor(step / 4) % VERDICTS.length
  const current = VERDICTS[verdict] ?? VERDICTS[0]

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2.5">
      <div className="flex gap-1">
        {VERDICTS.map((v, i) => (
          <span
            key={v.key}
            className={cn(
              'h-0.5 flex-1 rounded-full transition-colors duration-300',
              i === verdict ? 'bg-accent' : 'bg-border',
            )}
          />
        ))}
      </div>

      <div className="rounded-lg border border-border bg-surface p-3">
        <div className="flex items-start gap-2">
          <ShieldAlert
            className={cn(
              'mt-0.5 h-3.5 w-3.5 shrink-0 transition-colors duration-300',
              current.tone === 'ok' ? 'text-text-muted' : 'text-warn',
            )}
            strokeWidth={1.75}
            aria-hidden="true"
          />
          <div className="min-w-0">
            <p className="truncate text-caption font-semibold text-text-primary">
              {t('whatsnew.cards.snmp-verdict.alertTitle')}
            </p>
            <p className="truncate font-mono text-[10px] text-text-muted">192.168.1.6</p>
          </div>
        </div>

        <p
          key={current.key}
          className="mt-2.5 text-[10px] leading-snug text-text-secondary"
        >
          {t(`whatsnew.cards.snmp-verdict.verdicts.${current.key}`)}
        </p>
      </div>

      <div
        className={cn(
          'rounded-lg border px-2.5 py-2 transition-colors duration-300',
          current.tone === 'ok' ? 'border-border bg-surface' : 'border-warn/30 bg-warn/10',
        )}
      >
        <p
          className={cn(
            'text-[10px] leading-snug transition-colors duration-300',
            current.tone === 'ok' ? 'text-text-secondary' : 'text-warn',
          )}
        >
          {t(`whatsnew.cards.snmp-verdict.hints.${current.key}`)}
        </p>
      </div>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.snmp-verdict.caption')}
      </p>
    </div>
  )
}
