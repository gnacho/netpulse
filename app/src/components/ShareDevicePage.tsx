/**
 * ShareDevicePage — vista de solo lectura para un enlace compartido con
 * alcance de un solo dispositivo (#2266). /api/devices ya devuelve solo esa
 * MAC (filtrado en el servidor); aqui se pinta su ficha minima.
 */
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { MonitorSmartphone } from 'lucide-react'
import { getShareScope } from '@/lib/share'

interface SharedDevice {
  mac?: string
  name?: string
  ip?: string
  band?: string
  online?: boolean
}

export function ShareDevicePage() {
  const { t } = useTranslation()
  const scope = getShareScope()
  const mac = scope?.id ?? ''
  const [device, setDevice] = useState<SharedDevice | null>(null)
  const [loaded, setLoaded] = useState(false)
  const [err, setErr] = useState('')

  useEffect(() => {
    let cancelled = false
    void (async () => {
      try {
        const res = await fetch('/api/devices')
        if (!res.ok) {
          if (!cancelled) setErr(t('share.deviceError'))
          return
        }
        const data = (await res.json()) as { items?: SharedDevice[]; devices?: SharedDevice[] }
        if (cancelled) return
        const list = data.items ?? data.devices ?? []
        setDevice(list[0] ?? null)
        setLoaded(true)
      } catch {
        if (!cancelled) setErr(t('share.deviceError'))
      }
    })()
    return () => {
      cancelled = true
    }
  }, [t])

  return (
    <div className="flex w-full flex-col gap-4">
      <header className="flex items-center gap-2.5">
        <MonitorSmartphone className="h-5 w-5 text-accent" strokeWidth={1.75} aria-hidden="true" />
        <h1 className="font-display text-h1 text-text-primary">{device?.name || mac}</h1>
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
        {loaded && !device ? (
          <p className="text-caption text-text-muted">{t('share.noDevice')}</p>
        ) : (
          <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
            {([
              ['share.deviceName', device?.name],
              ['share.ip', device?.ip],
              ['share.mac', mac],
              ['share.band', device?.band],
              ['share.status', device ? (device.online ? t('share.online') : t('share.offline')) : undefined],
            ] as Array<[string, string | undefined]>).map(([key, value]) => (
              <div key={key}>
                <dt className="text-caption text-text-muted">{t(key)}</dt>
                <dd className="font-mono text-sm text-text-primary">{value || '—'}</dd>
              </div>
            ))}
          </dl>
        )}
      </section>
    </div>
  )
}
