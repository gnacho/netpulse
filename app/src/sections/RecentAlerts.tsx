import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import { motion } from 'framer-motion'
import { RefreshCw, ShieldCheck } from 'lucide-react'
import { AlertItem } from '@/components/AlertItem'
import { SectionHeader } from '@/components/SectionHeader'
import { useNetPulse } from '@/data/DataProvider'
import { isHiddenByLevel } from '@/data/alertConfig'
import { readUnreadOnly, writeUnreadOnly } from '@/lib/alertViewPrefs'
import { cn } from '@/lib/utils'

/** ⑥ Alertas recientes (home.md §⑥) */
export function RecentAlerts() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const { alerts, unreadAlerts, alertsConfig, markAlertsRead, snoozeAlert, unsnoozeAlert } = useNetPulse()
  const [readIds, setReadIds] = useState<Set<string>>(new Set())
  const [spinning, setSpinning] = useState(false)
  // Timer del spin del botón de recheck: en un ref para limpiarlo en unmount
  // (#227).
  const spinTimer = useRef<number | null>(null)
  useEffect(() => () => {
    if (spinTimer.current !== null) window.clearTimeout(spinTimer.current)
  }, [])
  // #1662: una categoría en "Nada" tampoco asoma en esta tarjeta.
  const feed = useMemo(
    () => alerts.filter((a) => !isHiddenByLevel(a, alertsConfig)),
    [alerts, alertsConfig],
  )
  const recent = feed.slice(0, 4)
  // #916/#2217: toggle "solo no leídas", activado por defecto y compartido con
  // la página Alertas (misma clave y mismo helper). Persistente en
  // localStorage (preferencia de vista, no de negocio).
  const [unreadOnly, setUnreadOnly] = useState(readUnreadOnly)
  const toggleUnreadOnly = () => {
    setUnreadOnly((prev) => {
      const next = !prev
      writeUnreadOnly(next)
      return next
    })
  }
  const visible = (unreadOnly ? feed.filter((a) => !a.read && !readIds.has(a.id)) : recent).slice(0, 4)
  // El badge muestra el total de no leídas (como la campana), no solo de las
  // visibles. `readIds` descuenta lo marcado aquí mientras llega el snapshot
  // del servidor (#891), sin restar dos veces cuando el provider ya recalculó
  // el contador (#2217).
  const unread = useMemo(
    () => Math.max(0, unreadAlerts - feed.filter((a) => readIds.has(a.id) && !a.read).length),
    [unreadAlerts, feed, readIds],
  )

  const markReadAndGo = (id: string) => {
    setReadIds((prev) => new Set(prev).add(id))
    markAlertsRead([id])
    navigate('/alerts')
  }

  return (
    <section className="flex h-full flex-col rounded-2xl border border-border bg-surface p-5">
      <SectionHeader title={t('nav.alerts')} linkTo="/alerts" linkLabel={t('common.viewAll')} className="mb-3">
        {unread > 0 && (
          <span className="flex h-5 min-w-5 items-center justify-center rounded-full bg-warn px-1.5 font-mono text-[11px] font-semibold text-canvas">
            {unread}
          </span>
        )}
        <button
          type="button"
          onClick={toggleUnreadOnly}
          aria-pressed={unreadOnly}
          className={cn(
            'rounded-lg border px-2 py-0.5 text-[11px] font-medium transition-colors',
            unreadOnly
              ? 'border-accent/40 bg-accent/15 text-accent'
              : 'border-border text-text-muted hover:text-text-secondary',
          )}
        >
          {t('home.recentAlerts.unreadOnly')}
        </button>
      </SectionHeader>
      <div className="-mx-3 flex flex-1 flex-col space-y-1">
        {visible.length === 0 && (
          // Estado vacío (#992): icono + microtexto, centrado en la tarjeta.
          // #2217: con el filtro activo y todo leído, el estado lo dice y
          // ofrece ver todas (desactiva el filtro) o abrir el registro.
          unreadOnly && feed.length > 0 ? (
            <div className="flex flex-1 flex-col items-center justify-center gap-2 px-3 py-6 text-center">
              <ShieldCheck className="h-8 w-8 text-ok" strokeWidth={1.5} aria-hidden="true" />
              <p className="text-sm font-medium text-text-secondary">{t('home.recentAlerts.emptyUnreadTitle')}</p>
              <p className="text-caption text-text-muted">{t('home.recentAlerts.emptyUnreadDesc')}</p>
              <button
                type="button"
                onClick={toggleUnreadOnly}
                className="mt-1 rounded-lg border border-accent/40 bg-accent/15 px-2.5 py-1 text-[11px] font-medium text-accent transition-colors hover:bg-accent/20"
              >
                {t('alerts.emptyFilteredAction')}
              </button>
              <Link to="/alerts" className="text-caption font-medium text-accent transition-colors hover:text-accent/80">
                {t('home.recentAlerts.openLog')}
              </Link>
            </div>
          ) : (
            <div className="flex flex-1 flex-col items-center justify-center gap-2 px-3 py-6 text-center">
              <ShieldCheck className="h-8 w-8 text-ok" strokeWidth={1.5} aria-hidden="true" />
              <p className="text-sm font-medium text-text-secondary">{t('home.recentAlerts.emptyTitle')}</p>
              <p className="text-caption text-text-muted">{t('home.recentAlerts.allRead')}</p>
            </div>
          )
        )}
        {visible.map((a, i) => (
          <motion.div
            key={a.id}
            initial={{ opacity: 0, y: 12 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.3, ease: 'easeOut', delay: 0.15 + i * 0.07 }}
          >
            <AlertItem
              alert={{ ...a, read: a.read || readIds.has(a.id) }}
              onClick={() => markReadAndGo(a.id)}
              onMarkRead={(id) => {
                setReadIds((prev) => new Set(prev).add(id))
                markAlertsRead([id])
              }}
              onSnooze={snoozeAlert}
              onUnsnooze={unsnoozeAlert}
            />
          </motion.div>
        ))}
      </div>
      <div className="mt-3 flex items-center justify-between border-t border-border pt-3">
        <span className="text-caption text-text-muted">{t('home.recentAlerts.lastCheck')}</span>
        <button
          type="button"
          aria-label={t('home.recentAlerts.recheck')}
          onClick={() => {
            setSpinning(true)
            if (spinTimer.current !== null) window.clearTimeout(spinTimer.current)
            spinTimer.current = window.setTimeout(() => {
              spinTimer.current = null
              setSpinning(false)
            }, 450)
          }}
          className="flex h-7 w-7 items-center justify-center rounded-lg text-text-muted transition-colors hover:bg-hover hover:text-accent"
        >
          <RefreshCw className={cn('h-3.5 w-3.5 transition-transform duration-500', spinning && 'rotate-[360deg]')} strokeWidth={1.75} />
        </button>
      </div>
    </section>
  )
}
