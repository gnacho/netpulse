import { motion } from 'framer-motion'
import { Maximize2, Minimize2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useDemoClock } from '../useDemoClock'

const NODES = [
  { id: 'gateway', x: 50, y: 18 },
  { id: 'switch', x: 50, y: 46 },
  { id: 'ap1', x: 22, y: 76 },
  { id: 'nas', x: 50, y: 80 },
  { id: 'ap2', x: 78, y: 76 },
] as const

const LINKS = [
  [0, 1],
  [1, 2],
  [1, 3],
  [1, 4],
] as const

/**
 * Demo del mapa a pantalla completa (#2599): se pulsa el botón, el mapa tapa
 * el menú y la cabecera, y al salir vuelve a su sitio con el mismo nodo elegido.
 */
export function TopologyFullscreenDemo() {
  const { t } = useTranslation()
  // Ciclo de 3,8 s: los GIF de las notas se graban en ventanas de 4 s.
  const step = useDemoClock(10, 380)
  const full = step >= 3 && step < 8
  const pressed = step === 2 || step === 7
  const Icon = full ? Minimize2 : Maximize2

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2.5">
      <div className="relative h-[170px] overflow-hidden rounded-lg border border-border bg-canvas">
        <div className="absolute inset-y-0 left-0 w-[22%] space-y-1.5 border-r border-border bg-surface p-2" aria-hidden="true">
          {[70, 90, 60, 80].map((w) => (
            <div key={w} className="h-1.5 rounded bg-text-muted/30" style={{ width: `${w}%` }} />
          ))}
        </div>
        <div className="absolute left-[26%] right-3 top-3 h-2 rounded bg-text-muted/30" aria-hidden="true" />

        <motion.div
          initial={false}
          animate={full ? { left: '0%', top: '0%', right: '0%', bottom: '0%' } : { left: '26%', top: '16%', right: '3%', bottom: '5%' }}
          transition={{ duration: 0.3, ease: 'easeOut' }}
          className="absolute overflow-hidden rounded-md border border-border bg-elevated"
        >
          <svg className="absolute inset-0 h-full w-full" aria-hidden="true">
            {LINKS.map(([a, b]) => (
              <line
                key={`${a}-${b}`}
                x1={`${NODES[a].x}%`}
                y1={`${NODES[a].y}%`}
                x2={`${NODES[b].x}%`}
                y2={`${NODES[b].y}%`}
                className="stroke-text-muted/50"
                strokeWidth={1.5}
              />
            ))}
          </svg>
          {NODES.map((n) => (
            <span
              key={n.id}
              aria-hidden="true"
              className={`absolute h-3.5 w-3.5 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 ${
                n.id === 'nas' ? 'border-accent bg-accent/40' : 'border-text-muted bg-surface'
              }`}
              style={{ left: `${n.x}%`, top: `${n.y}%` }}
            />
          ))}
          <span
            className={`absolute right-1.5 top-1.5 flex items-center gap-1 rounded-md border px-1.5 py-1 text-[10px] transition-colors ${
              pressed ? 'border-accent bg-accent/20 text-accent' : 'border-border bg-surface text-text-secondary'
            }`}
          >
            <Icon className="h-3 w-3" strokeWidth={1.75} aria-hidden="true" />
            {t(full ? 'topology.exitFullscreen' : 'topology.fullscreen')}
          </span>
        </motion.div>
      </div>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">{t('whatsnew.cards.topology-fullscreen.caption')}</p>
    </div>
  )
}
