import { AnimatePresence, motion } from 'framer-motion'
import { Wifi } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useDemoClock } from '../useDemoClock'

/**
 * Demo del AP de cada estación (#2570): un cliente asociado a un controlador
 * que habla por varios APs cambia de AP, el detalle del dispositivo lo dice,
 * el roaming queda con el AP nuevo y la presencia se corta en el cambio.
 */
const APS = [
  { name: 'AP 1', bssid: '74:AC:B9:00:00:01' },
  { name: 'AP 2', bssid: '74:AC:B9:00:00:02' },
] as const

export function AccessPointDemo() {
  const { t } = useTranslation()
  // Ciclo de 3,8 s: los GIF de las notas se graban en ventanas de 4 s.
  const step = useDemoClock(10, 380)
  const ap = APS[step < 5 ? 0 : 1]

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2.5">
      <div className="rounded-lg border border-border bg-surface p-3">
        <div className="flex items-center gap-2">
          <Wifi className="h-4 w-4 shrink-0 text-accent" strokeWidth={1.75} aria-hidden="true" />
          <div className="min-w-0">
            <p className="truncate text-[11px] font-semibold text-text-primary">Pixel 9</p>
            <p className="font-mono text-[9px] text-text-muted">A8:BB:CC:DD:EE:10</p>
          </div>
        </div>

        <div className="mt-2 flex items-center justify-between gap-2 rounded-md border border-border bg-canvas px-2 py-1.5">
          <span className="shrink-0 text-[9px] uppercase tracking-wide text-text-muted">
            {t('devices.detail.ap')}
          </span>
          <AnimatePresence mode="wait" initial={false}>
            <motion.span
              key={ap.bssid}
              initial={{ opacity: 0, y: 4 }}
              animate={{ opacity: 1, y: 0 }}
              exit={{ opacity: 0, y: -4 }}
              transition={{ duration: 0.25 }}
              className="flex min-w-0 items-baseline gap-1.5"
            >
              <span className="truncate text-[11px] font-medium text-text-primary">{ap.name}</span>
              <span className="truncate font-mono text-[9px] text-text-muted">{ap.bssid}</span>
            </motion.span>
          </AnimatePresence>
        </div>
      </div>

      <div className="rounded-lg border border-border bg-canvas px-3 py-2">
        <p className="text-[9px] uppercase tracking-wide text-text-muted">{t('roaming.events.title')}</p>
        <div className="mt-1 flex items-center gap-1.5">
          <span className="rounded bg-elevated px-1.5 py-0.5 font-mono text-[9px] text-text-secondary">{ap.bssid}</span>
          <span className="truncate text-[10px] text-text-muted">{t('roaming.events.connected')}</span>
        </div>
      </div>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.access-point.caption')}
      </p>
    </div>
  )
}
