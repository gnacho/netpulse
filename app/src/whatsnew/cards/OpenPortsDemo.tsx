import { AnimatePresence, motion } from 'framer-motion'
import { ArrowRight, Bell, DoorOpen } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useDemoClock } from '../useDemoClock'

const KNOWN = [
  { port: 'TCP 443', target: 'nas' },
  { port: 'UDP 51820', target: null },
] as const

/**
 * Demo de los puertos abiertos a Internet (#2671): la lista del router, una
 * consola que abre uno por UPnP y el aviso que llega.
 */
export function OpenPortsDemo() {
  const { t } = useTranslation()
  // Ciclo de 3,8 s: los GIF de las notas se graban en ventanas de 4 s.
  const step = useDemoClock(10, 380)
  const opened = step >= 3
  const alerted = step >= 4
  const rows = [
    ...KNOWN.map((r) => ({ port: r.port, target: r.target ?? t('routerDetail.openPorts.router'), upnp: false })),
    ...(opened ? [{ port: 'UDP 3074', target: 'PS5', upnp: true }] : []),
  ]

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2.5">
      <div className="min-h-[122px] overflow-hidden rounded-lg border border-border bg-surface">
        <div className="flex items-center gap-1.5 px-2.5 py-1.5">
          <DoorOpen className="h-3.5 w-3.5 shrink-0 text-text-muted" strokeWidth={1.75} aria-hidden="true" />
          <span className="text-[11px] font-semibold text-text-primary">{t('routerDetail.openPorts.title')}</span>
        </div>
        <AnimatePresence initial={false}>
          {rows.map((r) => (
            <motion.div
              key={r.port}
              initial={{ opacity: 0, height: 0 }}
              animate={{ opacity: 1, height: 'auto' }}
              exit={{ opacity: 0, height: 0 }}
              transition={{ duration: 0.25 }}
              className={`overflow-hidden border-t border-border text-[11px] ${r.upnp ? 'bg-accent/10' : ''}`}
            >
              <span className="flex items-center gap-2 px-2.5 py-1.5">
                <span className="font-mono text-text-primary">{r.port}</span>
                <ArrowRight className="h-3 w-3 shrink-0 text-text-muted" strokeWidth={1.75} aria-hidden="true" />
                <span className="font-medium text-text-primary">{r.target}</span>
                {r.upnp && <span className="ml-auto rounded-full bg-accent/15 px-1.5 text-[10px] text-accent">UPnP</span>}
              </span>
            </motion.div>
          ))}
        </AnimatePresence>
      </div>

      <motion.div
        initial={false}
        animate={{ opacity: alerted ? 1 : 0, y: alerted ? 0 : 8 }}
        transition={{ duration: 0.25 }}
        className="flex items-start gap-2 rounded-lg border border-warn/40 bg-warn/10 px-2.5 py-2"
      >
        <Bell className="mt-0.5 h-3.5 w-3.5 shrink-0 text-warn" strokeWidth={1.75} aria-hidden="true" />
        <span className="text-[11px] leading-snug">
          <span className="block font-semibold text-text-primary">{t('alerts.types.open-port-upnp.title', { target: 'PS5' })}</span>
          <span className="text-text-secondary">
            {t('alerts.types.open-port-upnp.description', { router: 'gateway', port: 'UDP 3074' })}
          </span>
        </span>
      </motion.div>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">{t('whatsnew.cards.open-ports.caption')}</p>
    </div>
  )
}
