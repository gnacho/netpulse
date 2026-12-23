import { Check, ChevronDown, Wifi } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

/**
 * Demo del selector de APs de Canales y Roaming (#2517, #2518).
 *
 * El selector filtraba por el recuento de clientes por banda, así que un AP al
 * que se le iba el último cliente desaparecía de la lista y la lista bailaba
 * con cada móvil que entraba o salía (regresión de #1285). Ahora manda si la
 * unidad tiene radios WiFi en su último sondeo: un AP vacío sigue siendo un AP,
 * y un switch no lo es aunque tenga clientes detrás.
 *
 * El reloj vacía el AP seleccionado: el contador baja a cero y la fila no se
 * mueve. El switch de la flota no sale nunca, que es lo que pinta la nota de
 * abajo.
 */
const APS = [
  { name: 'rt1', gateway: true, base: 9 },
  { name: 'rt2', gateway: false, base: 4 },
] as const

export function ChannelsApListDemo() {
  const { t } = useTranslation()
  // Ciclo de 3,8 s: los GIF de las notas se graban en ventanas de 4 s.
  const step = useDemoClock(10, 380)
  // El AP seleccionado pierde un cliente por paso hasta quedarse a cero.
  const clientesRt3 = Math.max(0, 3 - Math.floor(step / 2))

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2.5">
      <div className="rounded-lg border border-border bg-surface p-3">
        <div className="flex items-center justify-between gap-2 rounded-md border border-border bg-elevated px-2 py-1.5">
          <span className="flex min-w-0 items-center gap-1.5">
            <Wifi className="h-3.5 w-3.5 shrink-0 text-accent" strokeWidth={1.75} aria-hidden="true" />
            <span className="truncate text-[11px] font-semibold text-text-primary">rt3</span>
          </span>
          <ChevronDown className="h-3.5 w-3.5 shrink-0 text-text-muted" strokeWidth={1.75} aria-hidden="true" />
        </div>

        <ul className="mt-2 space-y-1">
          {APS.map((ap) => (
            <li key={ap.name} className="flex items-center gap-2 rounded-md px-2 py-1">
              <span className="h-3 w-3 shrink-0" />
              <span className="min-w-0 flex-1 truncate text-[11px] text-text-secondary">
                {ap.name}
                {ap.gateway ? t('channelPlan.gateway') : ''}
              </span>
              <span className="shrink-0 font-mono text-[10px] text-text-muted">{ap.base}</span>
            </li>
          ))}
          <li className="flex items-center gap-2 rounded-md bg-accent-soft px-2 py-1">
            <Check className="h-3 w-3 shrink-0 text-accent" strokeWidth={2} aria-hidden="true" />
            <span className="min-w-0 flex-1 truncate text-[11px] font-medium text-text-primary">rt3</span>
            <span
              className={cn(
                'shrink-0 font-mono text-[10px] transition-colors duration-300',
                clientesRt3 === 0 ? 'text-warn' : 'text-text-secondary',
              )}
            >
              {clientesRt3}
            </span>
          </li>
        </ul>

        <div className="mt-2 flex items-baseline justify-between gap-2 border-t border-border pt-2">
          <span className="truncate text-[10px] text-text-muted">{t('whatsnew.cards.channels-ap-list.clients')}</span>
          <span
            className={cn(
              'shrink-0 rounded-full px-1.5 py-0.5 text-[9px] font-semibold transition-colors duration-300',
              clientesRt3 === 0 ? 'bg-ok/10 text-ok' : 'bg-border/40 text-text-muted',
            )}
          >
            {clientesRt3 === 0
              ? t('whatsnew.cards.channels-ap-list.stillListed')
              : t('whatsnew.cards.channels-ap-list.listed')}
          </span>
        </div>
      </div>

      <p className="text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.channels-ap-list.switchNote')}
      </p>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.channels-ap-list.caption')}
      </p>
    </div>
  )
}
