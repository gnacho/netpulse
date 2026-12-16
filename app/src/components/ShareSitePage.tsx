/**
 * ShareSitePage — vista de solo lectura para un enlace compartido con alcance
 * de sitio (#2266): unidades con ese sitio y sus dispositivos. No usa el
 * DataProvider (el overview da 403 en alcances acotados).
 */
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Router as RouterIcon } from 'lucide-react'
import { getShareScope } from '@/lib/share'

interface SiteRouter {
  id: string
  name?: string
  modelShort?: string
  ip?: string
  status?: string
  roleBadge?: string
}

interface SiteClient {
  mac?: string
  name?: string
  ip?: string
  band?: string
  online?: boolean
}

export function ShareSitePage() {
  const { t } = useTranslation()
  const scope = getShareScope()
  const site = scope?.id ?? ''
  const [routers, setRouters] = useState<SiteRouter[]>([])
  const [clients, setClients] = useState<SiteClient[]>([])
  const [err, setErr] = useState('')

  useEffect(() => {
    if (!site) return
    let cancelled = false
    void (async () => {
      try {
        const [rRes, dRes] = await Promise.all([fetch('/api/routers'), fetch('/api/devices')])
        if (!rRes.ok) {
          if (!cancelled) setErr(t('share.siteError'))
          return
        }
        const rData = (await rRes.json()) as { routers?: SiteRouter[] }
        if (cancelled) return
        setRouters(rData.routers ?? [])
        if (dRes.ok) {
          const dData = (await dRes.json()) as { items?: SiteClient[]; devices?: SiteClient[] }
          if (!cancelled) setClients(dData.items ?? dData.devices ?? [])
        }
      } catch {
        if (!cancelled) setErr(t('share.siteError'))
      }
    })()
    return () => {
      cancelled = true
    }
  }, [site, t])

  return (
    <div className="flex w-full flex-col gap-4">
      <header className="flex items-center gap-2.5">
        <RouterIcon className="h-5 w-5 text-accent" strokeWidth={1.75} aria-hidden="true" />
        <h1 className="font-display text-h1 text-text-primary">{site}</h1>
        <span className="rounded-full border border-border px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-text-muted">
          {t('share.unitReadOnly')}
        </span>
      </header>

      {err && (
        <p role="alert" className="rounded-xl border border-warn/50 bg-warn/10 px-4 py-3 text-sm text-warn">
          {err}
        </p>
      )}

      <section className="rounded-2xl border border-border bg-surface p-5">
        <h2 className="font-display text-h2 text-text-primary">{t('share.siteRouters')}</h2>
        <p className="mt-0.5 text-caption text-text-muted">{t('share.routersCount', { count: routers.length })}</p>
        <ul className="mt-3 space-y-1.5">
          {routers.length === 0 && <li className="text-caption text-text-muted">{t('share.noRouters')}</li>}
          {routers.map((r) => (
            <li
              key={r.id}
              className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-canvas px-3 py-1.5 text-caption"
            >
              <span className="min-w-0 truncate text-text-primary">{r.name || r.id}</span>
              <span className="font-mono text-text-muted">{r.ip || r.id}</span>
            </li>
          ))}
        </ul>
      </section>

      <section className="rounded-2xl border border-border bg-surface p-5">
        <h2 className="font-display text-h2 text-text-primary">{t('share.devices')}</h2>
        <p className="mt-0.5 text-caption text-text-muted">{t('share.devicesCount', { count: clients.length })}</p>
        <ul className="mt-3 space-y-1.5">
          {clients.length === 0 && <li className="text-caption text-text-muted">{t('share.noDevices')}</li>}
          {clients.map((c, i) => (
            <li
              key={c.mac ?? i}
              className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-canvas px-3 py-1.5 text-caption"
            >
              <span className="min-w-0 truncate text-text-primary">{c.name || c.mac || '—'}</span>
              <span className="font-mono text-text-muted">{c.ip || c.mac || ''}</span>
            </li>
          ))}
        </ul>
      </section>
    </div>
  )
}
