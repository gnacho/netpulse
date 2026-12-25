import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { InfoTip } from '@/components/InfoTip'
import type { InternetHealth } from '@/lib/internetHealth'

/** What the main router pings to know whether the internet is up (#335). */
export function InternetHealthSettings({ onSaved, disabled = false }: { onSaved: () => void; disabled?: boolean }) {
  const { t } = useTranslation()
  const [enabled, setEnabled] = useState(true)
  const [targets, setTargets] = useState('1.1.1.1, 9.9.9.9')
  // Without the saved values, saving would write the defaults over them.
  const [loaded, setLoaded] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    if (disabled) return
    let alive = true
    void fetch('/api/internet-health?hours=1')
      .then((r) => (r.ok ? (r.json() as Promise<InternetHealth>) : Promise.reject(new Error())))
      .then((d) => {
        if (!alive) return
        setEnabled(d.settings.enabled)
        setTargets(d.settings.targets.join(', '))
        setLoaded(true)
      })
      .catch(() => alive && setError(t('settings.internetHealth.loadError')))
    return () => {
      alive = false
    }
  }, [disabled, t])

  const save = async () => {
    setError('')
    setBusy(true)
    try {
      const res = await fetch('/api/settings/internet-health', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ enabled, targets: targets.split(/[\s,]+/).filter(Boolean) }),
      })
      if (res.ok) onSaved()
      else setError(t(res.status === 400 ? 'settings.internetHealth.badTargets' : 'settings.wan.saveError'))
    } catch {
      setError(t('settings.wan.saveError'))
    } finally {
      setBusy(false)
    }
  }
  const locked = disabled || !loaded

  return (
    <div className="space-y-3">
      <div>
        <div className="flex items-center gap-1 text-sm font-medium text-text-primary">
          {t('settings.internetHealth.title')}
          <InfoTip text={t('settings.internetHealth.hint')} />
        </div>
        <div className="text-caption text-text-muted">{t('settings.internetHealth.caption')}</div>
      </div>
      <label className="flex items-center gap-2 text-sm text-text-primary">
        <input
          type="checkbox" checked={enabled} disabled={locked} onChange={(e) => setEnabled(e.target.checked)}
          className="h-4 w-4 accent-[rgb(var(--accent))]"
        />
        {t('settings.internetHealth.enable')}
      </label>
      <label className="block">
        <span className="text-label uppercase text-text-muted">{t('settings.internetHealth.targets')}</span>
        <input
          type="text" value={targets} disabled={locked || !enabled} onChange={(e) => setTargets(e.target.value)}
          className="mt-1 h-9 w-full rounded-lg border border-border bg-elevated px-3 font-mono text-sm text-text-primary focus:border-accent focus:outline-none disabled:opacity-50"
        />
      </label>
      <div className="flex flex-wrap items-center gap-3">
        <button
          type="button" onClick={() => void save()} disabled={locked || busy}
          className="inline-flex h-9 shrink-0 cursor-pointer items-center rounded-xl bg-accent px-3 text-[13px] font-semibold text-canvas transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50"
        >
          {busy ? t('settings.wan.saving') : t('settings.wan.save')}
        </button>
        {error && <span role="alert" className="text-caption text-danger">{error}</span>}
      </div>
    </div>
  )
}
