/**
 * ShareLinksCard — enlaces de solo lectura y caducables (#2266, fase 1).
 *
 * Lista, crea y revoca enlaces contra /api/share (solo admin). Es UI: la
 * autorizacion y el consumo de los enlaces viven en el servidor.
 */
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link2, Loader2, Trash2 } from 'lucide-react'
import { useNetPulse } from '@/data/DataProvider'

interface ShareLink {
  id: string
  createdAt: number
  expiresAt: number
  singleUse?: boolean
  uses: number
  lastUsedAt: number
  revoked: boolean
}

function fmt(ms: number): string {
  if (!ms) return '—'
  try {
    return new Date(ms).toLocaleString()
  } catch {
    return '—'
  }
}

export function ShareLinksCard() {
  const { t } = useTranslation()
  const { routers, devices } = useNetPulse()
  const [links, setLinks] = useState<ShareLink[]>([])
  const [scopeKind, setScopeKind] = useState<'fleet' | 'unit' | 'site' | 'device'>('fleet')
  const [scopeId, setScopeId] = useState('')
  const [hours, setHours] = useState(24)
  // #2266: un enlace de un solo uso se canjea una vez por una sesion de solo
  // lectura (el panel no lo consume en cada refresco).
  const [singleUse, setSingleUse] = useState(false)
  const [created, setCreated] = useState('')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')

  const load = useCallback(async () => {
    const res = await fetch('/api/share')
    if (!res.ok) {
      setErr(t('settings.share.error'))
      return
    }
    const data = (await res.json()) as { links?: ShareLink[] }
    setLinks(data.links ?? [])
    setErr('')
  }, [t])

  useEffect(() => {
    void load()
  }, [load])

  const create = async () => {
    setBusy(true)
    setErr('')
    setCreated('')
    try {
      const res = await fetch('/api/share', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ hours, singleUse, scopeKind, scopeId: scopeKind === 'fleet' ? '' : scopeId }),
      })
      if (!res.ok) {
        setErr(t('settings.share.error'))
        return
      }
      const data = (await res.json()) as { url?: string }
      setCreated(data.url ?? '')
      await load()
    } catch {
      setErr(t('settings.share.error'))
    } finally {
      setBusy(false)
    }
  }

  // #2266: sitios y dispositivos para el alcance del enlace.
  const sites = useMemo(() => {
    const set = new Set<string>()
    for (const r of routers) {
      const s = r.site?.trim()
      if (s) set.add(s)
    }
    return Array.from(set).sort((a, b) => a.localeCompare(b))
  }, [routers])
  const deviceOptions = useMemo(
    () =>
      devices
        .filter((d) => d.mac)
        .slice()
        .sort((a, b) => (a.name || a.ip || a.mac).localeCompare(b.name || b.ip || b.mac)),
    [devices],
  )

  const revoke = async (id: string) => {
    try {
      await fetch(`/api/share/${encodeURIComponent(id)}`, { method: 'DELETE' })
      await load()
    } catch {
      setErr(t('settings.share.error'))
    }
  }

  return (
    <section className="h-full rounded-2xl border border-border bg-surface p-5">
      <h2 className="flex items-center gap-2 font-display text-h2 text-text-primary">
        <Link2 className="h-4 w-4 text-accent" strokeWidth={1.75} aria-hidden="true" />
        {t('settings.share.title')}
      </h2>
      <p className="mt-0.5 text-sm text-text-secondary">{t('settings.share.intro')}</p>

      <div className="mt-4 flex flex-wrap items-end gap-2">
        <label className="text-caption text-text-muted">
          {t('settings.share.hoursLabel')}
          <select
            value={hours}
            onChange={(e) => setHours(Number(e.target.value))}
            className="ml-2 rounded-lg border border-border bg-canvas px-2 py-1.5 text-sm text-text-primary"
          >
            <option value={1}>1 h</option>
            <option value={24}>24 h</option>
            <option value={168}>7 d</option>
          </select>
        </label>
        <label className="text-caption text-text-muted">
          {t('settings.share.scopeLabel')}
          <select
            value={scopeKind}
            onChange={(e) => {
              const v = e.target.value
              setScopeKind(v === 'unit' || v === 'site' || v === 'device' ? v : 'fleet')
              setScopeId('')
            }}
            className="ml-2 rounded-lg border border-border bg-canvas px-2 py-1.5 text-sm text-text-primary"
          >
            <option value="fleet">{t('settings.share.scopeFleet')}</option>
            <option value="unit">{t('settings.share.scopeUnit')}</option>
            <option value="site">{t('settings.share.scopeSite')}</option>
            <option value="device">{t('settings.share.scopeDevice')}</option>
          </select>
        </label>
        {scopeKind === 'unit' && (
          <label className="text-caption text-text-muted">
            {t('settings.share.unitLabel')}
            <select
              value={scopeId}
              onChange={(e) => setScopeId(e.target.value)}
              className="ml-2 rounded-lg border border-border bg-canvas px-2 py-1.5 text-sm text-text-primary"
            >
              <option value="">—</option>
              {routers.map((r) => (
                <option key={r.id} value={r.id}>
                  {r.name}
                </option>
              ))}
            </select>
          </label>
        )}
        {scopeKind === 'site' && (
          <label className="text-caption text-text-muted">
            {t('settings.share.siteLabel')}
            <select
              value={scopeId}
              onChange={(e) => setScopeId(e.target.value)}
              className="ml-2 rounded-lg border border-border bg-canvas px-2 py-1.5 text-sm text-text-primary"
            >
              <option value="">—</option>
              {sites.map((s) => (
                <option key={s} value={s}>
                  {s}
                </option>
              ))}
            </select>
          </label>
        )}
        {scopeKind === 'device' && (
          <label className="text-caption text-text-muted">
            {t('settings.share.deviceLabel')}
            <select
              value={scopeId}
              onChange={(e) => setScopeId(e.target.value)}
              className="ml-2 max-w-[14rem] rounded-lg border border-border bg-canvas px-2 py-1.5 text-sm text-text-primary"
            >
              <option value="">—</option>
              {deviceOptions.map((d) => (
                <option key={d.mac} value={d.mac}>
                  {d.name || d.ip || d.mac}
                </option>
              ))}
            </select>
          </label>
        )}
        <label className="flex cursor-pointer items-center gap-2 text-caption text-text-muted">
          <input
            type="checkbox"
            checked={singleUse}
            onChange={(e) => setSingleUse(e.target.checked)}
            className="h-4 w-4 accent-accent"
          />
          {t('settings.share.singleUse')}
        </label>
        <button
          type="button"
          onClick={() => void create()}
          disabled={busy || (scopeKind !== 'fleet' && !scopeId)}
          className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-accent px-3 text-sm font-medium text-canvas transition-opacity hover:opacity-90 disabled:opacity-40"
        >
          {busy && <Loader2 className="h-3.5 w-3.5 animate-spin" strokeWidth={1.75} />}
          {t('settings.share.create')}
        </button>
      </div>

      {created && (
        <div className="mt-3">
          <p className="text-caption text-text-muted">{t('settings.share.createdHint')}</p>
          <input
            readOnly
            value={created}
            onFocus={(e) => e.currentTarget.select()}
            className="mt-1 w-full rounded-lg border border-border bg-canvas px-2 py-1.5 font-mono text-caption text-text-primary"
          />
        </div>
      )}
      {err && <p className="mt-2 text-caption text-danger">{err}</p>}

      <ul className="mt-4 space-y-1.5">
        {links.length === 0 && <li className="text-caption text-text-muted">{t('settings.share.empty')}</li>}
        {links.map((l) => (
          <li
            key={l.id}
            className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-canvas px-3 py-1.5 text-caption"
          >
            <span className={l.revoked ? 'text-text-muted line-through' : 'text-text-secondary'}>
              {l.singleUse && (
                <span className="mr-1.5 rounded bg-elevated px-1.5 py-0.5 text-[10px] font-semibold uppercase text-text-muted">
                  {t('settings.share.singleUseBadge')}
                </span>
              )}
              {fmt(l.expiresAt)} · {t('settings.share.usesLabel', { count: l.uses })}
              <span className="ml-2 text-text-muted">
                {l.lastUsedAt > 0
                  ? t('settings.share.lastUsed', { when: fmt(l.lastUsedAt) })
                  : t('settings.share.neverUsed')}
              </span>
            </span>
            {!l.revoked && (
              <button
                type="button"
                onClick={() => void revoke(l.id)}
                className="inline-flex items-center gap-1 text-danger hover:underline"
              >
                <Trash2 className="h-3 w-3" strokeWidth={1.75} aria-hidden="true" /> {t('settings.share.revoke')}
              </button>
            )}
          </li>
        ))}
      </ul>
    </section>
  )
}
