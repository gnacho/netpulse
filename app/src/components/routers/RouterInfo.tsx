import { useEffect, useRef, useState } from 'react'
import { Check, ExternalLink, LayoutDashboard, Terminal } from 'lucide-react'
import { AnimatePresence, motion, useReducedMotion } from 'framer-motion'
import { useTranslation } from 'react-i18next'
import { fmtSeenAgo, fmtUptime } from '@/i18n'
import type { Router } from '@/data/mock'
import { SectionHeader } from '@/components/SectionHeader'
import { StatusPill } from '@/components/StatusPill'
import { getRouterExtras } from '@/components/routers/routerExtras'
import type { RouterExtras } from '@/components/routers/routerExtras'
import { EMPTY_EXTRAS, useNetPulse } from '@/data/DataProvider'
import { useAgentFor } from '@/hooks/useAgentFor'
import { copyToClipboard } from '@/lib/utils'

function Row({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-3 py-2">
      <dt className="shrink-0 text-label uppercase text-text-muted">{label}</dt>
      <dd className="text-right font-mono text-mono-sm text-text-primary">{children}</dd>
    </div>
  )
}

/**
 * #1917: nombre traducido de la vía que produjo el inventario. Las claves van
 * literales en el switch para que el extractor de i18n las pueda ver.
 */
function inventorySourceLabel(source: string, t: (key: string) => string): string {
  switch (source) {
    case 'agent':
      return t('routerDetail.info.inventoryAgent')
    case 'ssh':
      return t('routerDetail.info.inventorySsh')
    case 'snmp':
      return t('routerDetail.info.inventorySnmp')
    case 'external':
      return t('routerDetail.info.inventoryExternal')
    default:
      return source
  }
}

/** ③ Info + Red (router-detail.md §③) — definition list + acciones ghost. */
export function RouterInfo({ router, extras }: { router: Router; extras?: RouterExtras }) {
  const { t } = useTranslation()
  const { isDemo } = useNetPulse()
  // #442: routers con el panel NetGrip (agente embebido) tienen una segunda
  // web UI. El puerto lo reporta el propio agente: darlo por supuesto lo
  // acierta solo en los routers que usan el de por defecto, y en las placas
  // GL.iNet el 8080 es la web de fábrica, así que el panel vive en otro.
  const netgripAgent = useAgentFor(router.id)
  // #2007: el mismo agente que decide el panel NetGrip sirve para enseñar su
  // versión en la ficha: la fila de inventario dice "agent" sin decir qué
  // agente, y el badge de flota solo la tiene en el tooltip.
  const agent = netgripAgent
  const hasNetgrip = netgripAgent?.kind === 'netgrip'
  const netgripPort = netgripAgent?.panelPort || 8090
  const ex = extras ?? (isDemo ? getRouterExtras(router.id) : EMPTY_EXTRAS)
  const reduce = useReducedMotion()
  const [toast, setToast] = useState(false)
  const timer = useRef<number | null>(null)

  useEffect(() => () => {
    if (timer.current) window.clearTimeout(timer.current)
  }, [])

  async function copySsh() {
    // Clipboard con fallback HTTP (#466); el helper vive en lib/utils.
    const ok = await copyToClipboard(`ssh root@${router.ip}`)
    setToast(ok)
    if (timer.current) window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => setToast(false), 1800)
  }

  const rows: { label: string; node: React.ReactNode }[] = [
    // #951: el slug se autogenera en el alta y salía en logs/alertas sin
    // aparecer en ningún sitio de la web; la fila ID lo hace visible.
    { label: 'ID', node: router.id },
    { label: 'IP LAN', node: router.ip },
    { label: 'MAC', node: ex.mac && ex.mac !== '—' ? ex.mac : (router.mac || '—') },
    {
      label: 'Firmware',
      node: (
        <span className="inline-flex flex-wrap items-center justify-end gap-2">
          <span>{router.firmware ?? ex.firmware}</span>
          {ex.firmwareBase && <span className="text-text-muted">{t('routerDetail.info.firmwareBase', { base: ex.firmwareBase })}</span>}
          {router.firmwareTarget && (
            <span className="text-text-muted">{t('routerDetail.info.firmwareTarget', { target: router.firmwareTarget })}</span>
          )}
          {ex.firmwareAvailable ? (
            <span title={t('routers.firmwareAvailable', { version: ex.firmwareAvailable })}>
              <StatusPill tone="warn" label={t('routers.firmwareAvailable', { version: ex.firmwareAvailable })} />
            </span>
          ) : router.firmwareOutdated ? (
            <StatusPill tone="warn" label={t('routers.firmwareOutdated')} />
          ) : ex.firmwareUpdated ? (
            <StatusPill tone="ok" label={t('routerDetail.info.updated')} />
          ) : null}
          {/* #2346: serie OpenWrt sin soporte de seguridad (independiente del target). */}
          {router.firmwareSeriesEol && (
            <span title={t('routers.firmwareEolHint', { series: router.firmwareSeriesEol })}>
              <StatusPill tone="warn" label={t('routers.firmwareEolBadge', { series: router.firmwareSeriesEol })} />
            </span>
          )}
        </span>
      ),
    },
    { label: 'Uptime', node: fmtUptime(router.uptime) },
    { label: t('routerDetail.info.lastReboot'), node: ex.lastReboot },
    { label: t('routerDetail.info.timezone'), node: ex.timezone ?? '—' },
    {
      // #1917: de dónde salió el inventario y cuánto lleva ahí. Una lectura
      // por SSH de hace cuatro horas sigue siendo válida, pero el operador
      // tiene que poder verlo en vez de dar el dato por fresco.
      label: t('routerDetail.info.inventory'),
      node: router.inventorySource ? (
        <span className="inline-flex items-center gap-1.5">
          {inventorySourceLabel(router.inventorySource, t)}
          <span className="text-text-muted">·</span>
          <span className="text-text-muted">{fmtSeenAgo(router.inventoryAt)}</span>
        </span>
      ) : (
        '—'
      ),
    },
    {
      // #2007: versión del agente instalado, si lo hay. Cierra "cómo se
      // recoge esta unidad" junto a la fila de inventario.
      label: t('routerDetail.info.agent'),
      node: agent ? (
        <span className="inline-flex flex-wrap items-center justify-end gap-1.5">
          <span>{agent.version || '—'}</span>
          {agent.kind && agent.kind !== 'native' && (
            <span className="text-text-muted">
              {agent.kind === 'netgrip' ? 'NetGrip' : t('routerDetail.info.agentExternal')}
            </span>
          )}
          {!agent.fresh && <StatusPill tone="danger" label={t('routers.agent.stale')} />}
        </span>
      ) : (
        '—'
      ),
    },
    {
      label: t('routerDetail.info.access'),
      node: router.type === 'managed-switch' || router.type === 'external' ? (
        <span className="inline-flex items-center gap-1.5">
          SNMP / API
        </span>
      ) : (
        <span className="inline-flex items-center gap-1.5">
          <Terminal className="h-3.5 w-3.5 text-text-muted" strokeWidth={1.75} />
          SSH
          <span className="rounded-full bg-danger/10 px-1.5 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-danger">root</span>
        </span>
      ),
    },
    { label: 'SoC', node: ex.soc },
  ]

  return (
    <section className="flex h-full flex-col rounded-2xl border border-border bg-surface p-5 md:p-6">
      <SectionHeader title={t('routerDetail.info.title')} />
      <dl className="mt-2 flex-1 divide-y divide-border/60">
        {rows.map((r, i) => (
          <motion.div
            key={r.label}
            initial={reduce ? false : { opacity: 0, y: 6 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.25, ease: 'easeOut', delay: 0.1 + i * 0.04 }}
          >
            <Row label={r.label}>{r.node}</Row>
          </motion.div>
        ))}
      </dl>
      <div className="mt-3 flex flex-wrap gap-2 border-t border-border pt-3.5">
        {/* #442: "Abrir WebUI" genérico: LuCI en OpenWrt, web del fabricante
            en switches gestionados/beacon (ninguno de los dos es "LuCI"). */}
        {/* #1098: el title expone la URL exacta (http plano a la IP); con
            HTTPS/LE u otro puerto el botón puede no servir y el usuario debe
            poder verlo ANTES de pulsar. */}
        <a
          href={`http://${router.ip}`}
          target="_blank"
          rel="noreferrer"
          title={`http://${router.ip}`}
          className="inline-flex h-9 items-center gap-1.5 rounded-lg border border-border px-3 text-caption font-semibold text-text-secondary transition-colors hover:border-accent/40 hover:text-accent"
        >
          <ExternalLink className="h-3.5 w-3.5" strokeWidth={1.75} />
          {t('routerDetail.info.openWebUi')}
        </a>
        {hasNetgrip && (
          <a
            href={`http://${router.ip}:${netgripPort}`}
            target="_blank"
            rel="noreferrer"
            title={t('routerDetail.info.netgripTip')}
            className="inline-flex h-9 items-center gap-1.5 rounded-lg border border-border px-3 text-caption font-semibold text-text-secondary transition-colors hover:border-accent/40 hover:text-accent"
          >
            <LayoutDashboard className="h-3.5 w-3.5" strokeWidth={1.75} />
            {t('routerDetail.info.openNetgrip')}
          </a>
        )}
        {/* #1098: mismo criterio que el botón web: mostrar el comando
            exacto que se va a copiar. */}
        {router.type !== 'managed-switch' && router.type !== 'external' && (
          <button
            onClick={copySsh}
            title={`ssh root@${router.ip}`}
            className="inline-flex h-9 items-center gap-1.5 rounded-lg border border-border px-3 text-caption font-semibold text-text-secondary transition-colors hover:border-accent/40 hover:text-accent"
          >
            <Terminal className="h-3.5 w-3.5" strokeWidth={1.75} />
            {t('routerDetail.info.copySsh')}
          </button>
        )}
      </div>

      {/* Toast "Comando copiado" */}
      <AnimatePresence>
        {toast && (
          <motion.div
            initial={reduce ? { opacity: 0 } : { opacity: 0, y: 16 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, transition: { duration: 0.3 } }}
            transition={{ duration: 0.25, ease: 'easeOut' }}
            role="status"
            className="fixed bottom-24 left-1/2 z-50 -translate-x-1/2 md:bottom-8"
          >
            <div className="flex items-center gap-2 rounded-[10px] border border-border-strong bg-elevated px-3.5 py-2.5 shadow-lg">
              <Check className="h-4 w-4 text-ok" strokeWidth={1.75} />
              <span className="text-sm font-medium text-text-primary">{t('routerDetail.info.copied')}</span>
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </section>
  )
}
