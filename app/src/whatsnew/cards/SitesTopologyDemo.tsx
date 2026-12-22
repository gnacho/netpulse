import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

/**
 * Demo de la topología por sitios (#2481, #2491, #2473, #2439).
 *
 * La etiqueta de sitio existe desde #2269 y el mapa ya la usaba para el color
 * del anillo, pero el DIBUJO la ignoraba: las unidades de una casa a kilómetros
 * salían en el arco de APs del gateway de aquí, con un cable dibujado que no
 * existe y sus clientes mezclados con los del AP vecino. Aquí se ve el antes y
 * el después: la estrella con dos unidades remotas colgando de ella, y los dos
 * sitios separados unidos por el único túnel que de verdad los une.
 *
 * El mapa de verdad es SVG, así que esto también: los nodos remotos se mueven
 * con una transición sobre el transform del grupo, que es lo que hace entender
 * de un vistazo que son los MISMOS nodos cambiando de sitio, no otro dibujo.
 */
export function SitesTopologyDemo() {
  const { t } = useTranslation()
  // El ciclo entero cabe en 3,8 s a propósito: los GIF de las notas se graban
  // en ventanas de 4 s y las tarjetas se montan todas a la vez, así que un
  // ciclo más largo que esa ventana deja fuera uno de los dos estados según
  // cuándo le toque el turno a esta tarjeta.
  const step = useDemoClock(10, 380)
  const porSitios = step >= 4

  // Posiciones de los dos nodos remotos: dentro del arco de APs de aquí
  // (antes) y en su propio sitio, a la derecha (después).
  const remoto1 = porSitios ? 'translate(118px, -6px)' : 'translate(0px, 0px)'
  const remoto2 = porSitios ? 'translate(112px, 20px)' : 'translate(0px, 0px)'

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2.5">
      <div className="flex items-center justify-between gap-2">
        <p className="truncate text-caption font-semibold text-text-primary">
          {t('whatsnew.cards.sites-topology.panel')}
        </p>
        <span
          className={cn(
            'rounded-full px-1.5 py-0.5 text-[10px] font-semibold transition-colors duration-300',
            porSitios ? 'bg-ok/10 text-ok' : 'bg-warn/10 text-warn',
          )}
        >
          {porSitios
            ? t('whatsnew.cards.sites-topology.after')
            : t('whatsnew.cards.sites-topology.before')}
        </span>
      </div>

      <div className="flex-1 rounded-lg border border-border bg-surface p-2">
        <svg viewBox="0 0 300 140" className="h-full w-full" role="img" aria-label={t('whatsnew.cards.sites-topology.caption')}>
          {/* Recuadros de sitio: solo existen cuando el mapa dibuja sitios. */}
          <g className="transition-opacity duration-500" opacity={porSitios ? 1 : 0}>
            <rect x="6" y="18" width="130" height="112" rx="10" className="fill-none stroke-accent/40" strokeDasharray="4 3" />
            <rect x="166" y="18" width="128" height="112" rx="10" className="fill-none stroke-accent/40" strokeDasharray="4 3" />
            <text x="12" y="13" className="fill-current text-[9px] text-text-muted">
              {t('whatsnew.cards.sites-topology.siteA')}
            </text>
            <text x="172" y="13" className="fill-current text-[9px] text-text-muted">
              {t('whatsnew.cards.sites-topology.siteB')}
            </text>
          </g>

          {/* Enlaces del sitio de aquí: estos sí son cables. */}
          <g className="stroke-border" strokeWidth="1.5">
            <line x1="70" y1="74" x2="34" y2="40" />
            <line x1="70" y1="74" x2="34" y2="108" />
          </g>

          {/* El túnel: una sola línea, de gateway a gateway. Antes se dibujaba
              dos veces, y una de ellas colgaba de Internet como un móvil. Las
              coordenadas son las de destino porque solo se ve ya separado. */}
          <line
            x1="83"
            y1="70"
            x2="201"
            y2="38"
            className="stroke-accent transition-opacity duration-500"
            strokeWidth="1.5"
            strokeDasharray="5 4"
            opacity={porSitios ? 1 : 0}
          />
          <text
            x="108"
            y="48"
            className="fill-current text-[8px] text-accent transition-opacity duration-500"
            opacity={porSitios ? 1 : 0}
          >
            {t('whatsnew.cards.sites-topology.tunnel')}
          </text>

          {/* El cable interno del otro sitio: su gateway con su cliente, que
              antes salía en el arco de aquí mezclado con los de este AP. */}
          <line
            x1="221"
            y1="43"
            x2="226"
            y2="54"
            className="stroke-border transition-opacity duration-500"
            strokeWidth="1.5"
            opacity={porSitios ? 1 : 0}
          />

          {/* Gateway de aquí. */}
          <g>
            <circle cx="70" cy="74" r="13" className="fill-elevated stroke-accent" strokeWidth="2" />
            <text x="70" y="96" textAnchor="middle" className="fill-current text-[8px] text-text-secondary">
              gw
            </text>
          </g>

          {/* APs del sitio de aquí. */}
          <circle cx="34" cy="40" r="9" className="fill-elevated stroke-border" strokeWidth="1.5" />
          <circle cx="34" cy="108" r="9" className="fill-elevated stroke-border" strokeWidth="1.5" />

          {/* Las dos unidades del otro sitio: los mismos nodos, en su sitio. */}
          <g style={{ transform: remoto1, transition: 'transform 500ms ease-in-out' }}>
            <circle cx="94" cy="40" r="11" className="fill-elevated stroke-accent" strokeWidth="1.75" />
          </g>
          <g style={{ transform: remoto2, transition: 'transform 500ms ease-in-out' }}>
            <circle cx="118" cy="40" r="8" className="fill-elevated stroke-border" strokeWidth="1.5" />
          </g>

          {/* El cable que no existe: desaparece en cuanto el mapa entiende que
              esas dos unidades están en otro sitio. */}
          <g className="stroke-danger transition-opacity duration-300" strokeWidth="1.5" opacity={porSitios ? 0 : 1}>
            <line x1="70" y1="74" x2="94" y2="40" />
            <line x1="70" y1="74" x2="118" y2="40" />
          </g>
        </svg>
      </div>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.sites-topology.caption')}
      </p>
    </div>
  )
}
