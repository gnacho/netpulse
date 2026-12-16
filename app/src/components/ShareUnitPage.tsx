/**
 * ShareUnitPage — vista de solo lectura para un enlace compartido con alcance
 * de unidad (#2266 fase 2). No usa el DataProvider: un enlace de unidad no
 * puede pedir /api/overview (403), asi que carga su unidad y sus dispositivos
 * directamente de las dos rutas que la lista blanca permite.
 */
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Router as RouterIcon } from 'lucide-react'
import { getShareScope } from '@/lib/share'

interface UnitRouter {
  id: string
  name?: string
  model?: string
  ip?: string
  site?: string
  kernel?: string
  status?: string
  online?: boolean
}

interface UnitClient {
  mac?: string
  name?: string
  ip?: string
  band?: string
  online?: boolean
}

export function ShareUnitPage() {
  const { t } = useTranslation()
  const scope = getShareScope()
  const id = scope?.id ?? ''
  const [router, setRouter] = useState<UnitRouter | null>(null)
  const [clients, setClients] = useState<UnitClient[]>([])
  const [err, setErr] = useState('')

  useEffect(() => {
    if (!id) return
    let cancelled = false
    void (async () => {
      try {
        const [rRes, dRes] = await Promise.all([
          fetch(`/api/routers/${encodeURIComponent(id)}`),
          fetch(`/api/devices?routerId=${encodeURIComponent(id)}`),
        ])
        if (!rRes.ok) {
          if (!cancelled) setErr(t('share.unitError'))
          return
        }
        const detail = (await rRes.json()) as { router?: UnitRouter; clients?: UnitClient[] }
        if (cancelled) return
        setRouter(detail.router ?? null)
        let list = detail.clients ?? []
        if (dRes.ok) {
          const devs = (await dRes.json()) as { items?: UnitClient[]; devices?: UnitClient[] }
          const got = devs.items ?? devs.devices
          if (got?.length) list = got
        }
        setClients(list)
      } catch {
        if (!cancelled) setErr(t('share.unitError'))
      }
    })()
    return () => {
      cancelled = true
    }
  }, [id, t])

  return (
    <div className="flex w-full flex-col gap-4">
      <header className="flex items-center gap-2.5">
        <RouterIcon className="h-5 w-5 text-accent" strokeWidth={1.75} aria-hidden="true" />
        <h1 className="font-display text-h1 text-text-primary">{router?.name ?? id}</h1>
        <span className="rounded-full border border-border px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-text-muted">
          {t('share.unitReadOnly')}
        </span>
      </header>

      {err && (
        <p role="alert" className="rounded-xl border border-warn/50 bg-warn/10 px-4 py-3 text-sm text-warn">
          {err}
        </p>
      )}

      {router && (
        <section className="rounded-2xl border border-border bg-surface p-5">
          <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
            {([
              ['share.ip', router.ip],
              ['share.site', router.site],
              ['share.model', router.model],
              ['share.kernel', router.kernel],
            ] as Array<[string, string | undefined]>).map(([key, value]) => (
              <div key={key}>
                <dt className="text-caption text-text-muted">{t(key)}</dt>
                <dd className="font-mono text-sm text-text-primary">{value || '—'}</dd>
              </div>
            ))}
          </dl>
        </section>
      )}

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
