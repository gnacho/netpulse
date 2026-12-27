import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Check, Loader2, Send } from 'lucide-react'
import { InfoTip } from '@/components/InfoTip'
import { Switch } from '@/components/ui/switch'

interface SavedConfig {
  urlSet: boolean
  tag: string
  enabled: boolean
  urgentOnly: boolean
}

const endpoint = '/api/settings/apprise'
const inputClass = 'w-full rounded-md border border-border bg-elevated px-2.5 py-1.5 text-xs text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none'
const actionClass = 'inline-flex h-9 items-center gap-1.5 rounded-xl px-3 text-[13px] font-medium disabled:cursor-not-allowed disabled:opacity-50'

export default function AppriseCard({ onSaved }: { onSaved: (enabled: boolean, urlSet: boolean) => void }) {
  const { t } = useTranslation()
  const [saved, setSaved] = useState<SavedConfig | null>(null)
  const [url, setUrl] = useState('')
  const [tag, setTag] = useState('')
  const [urgentOnly, setUrgentOnly] = useState(true)
  const [busy, setBusy] = useState<'save' | 'test' | 'clear' | null>(null)
  const [error, setError] = useState('')
  const [tested, setTested] = useState(false)

  useEffect(() => {
    const controller = new AbortController()
    void (async () => {
      try {
        const res = await fetch(endpoint, { signal: controller.signal })
        if (!res.ok) throw new Error()
        const { urlSet, enabled, tag, urgentOnly }: SavedConfig = await res.json()
        if (controller.signal.aborted) return
        setSaved({ urlSet, enabled, tag, urgentOnly })
        setTag(tag)
        setUrgentOnly(urgentOnly)
      } catch {
        if (!controller.signal.aborted) setError('common.loadError')
      }
    })()
    return () => controller.abort()
  }, [])

  const dirty = saved && (url.trim() !== '' || tag.trim() !== saved.tag || urgentOnly !== saved.urgentOnly)

  function editing() {
    setError('')
    setTested(false)
  }

  async function save(clear = false) {
    if (!saved || busy) return
    if (clear && !window.confirm(t('settings.apprise.clearConfirm'))) return
    editing()
    setBusy(clear ? 'clear' : 'save')
    // First-time setup enables delivery. Editing an existing, paused channel
    // must not silently turn it back on. Its switch is on the Notifications row.
    const enabled = !clear && (!saved.urlSet || saved.enabled)
    const nextTag = clear ? '' : tag.trim()
    const nextUrgent = clear || urgentOnly
    try {
      const res = await fetch(endpoint, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(clear ? { clear: true, enabled: false } : {
          enabled, urgentOnly, tag: nextTag, ...(url.trim() ? { url: url.trim() } : {}),
        }),
      })
      if (!res.ok) throw new Error()
      setUrl('')
      setTag(nextTag)
      setUrgentOnly(nextUrgent)
      setSaved({ urlSet: !clear, enabled, tag: nextTag, urgentOnly: nextUrgent })
      onSaved(enabled, !clear)
    } catch {
      setError('settings.apprise.saveFailed')
    } finally {
      setBusy(null)
    }
  }

  async function test() {
    if (busy || dirty || !saved?.urlSet || !saved.enabled) return
    editing()
    setBusy('test')
    try {
      const res = await fetch(`${endpoint}/test`, { method: 'POST' })
      if (!res.ok) throw new Error()
      setTested(true)
    } catch {
      setError('settings.apprise.testFailed')
    } finally {
      setBusy(null)
    }
  }

  if (!saved) return error
    ? <p role="alert" className="text-caption text-danger">{t(error)}</p>
    : <p role="status" className="text-caption text-text-muted">{t('common.loading')}</p>

  return (
    <fieldset disabled={busy !== null} className="space-y-3">
      <div>
        <label htmlFor="apprise-url" className="mb-1 block text-sm font-medium text-text-primary">{t('settings.apprise.url')}</label>
        <input id="apprise-url" type="password" autoComplete="new-password" spellCheck={false}
          aria-describedby="apprise-url-hint" className={inputClass} value={url}
          placeholder={saved.urlSet ? t('settings.apprise.urlKeep') : undefined}
          onChange={(e) => { editing(); setUrl(e.target.value) }} />
        <p id="apprise-url-hint" className="mt-1 text-caption text-text-muted">{t('settings.apprise.urlHint')}</p>
      </div>
      <div>
        <label htmlFor="apprise-tag" className="mb-1 block text-sm font-medium text-text-primary">{t('settings.apprise.tag')}</label>
        <input id="apprise-tag" type="text" className={inputClass} value={tag} aria-describedby="apprise-tag-hint"
          onChange={(e) => { editing(); setTag(e.target.value) }} />
        <p id="apprise-tag-hint" className="mt-1 text-caption text-text-muted">{t('settings.apprise.tagHint')}</p>
      </div>
      <div className="flex items-center justify-between gap-4">
        <span className="flex items-center gap-1 text-sm font-medium text-text-primary">
          {t('settings.ntfy.urgentOnly')} <InfoTip text={t('settings.ntfy.urgentOnlyHint')} />
        </span>
        <Switch checked={urgentOnly} disabled={busy !== null} aria-label={t('settings.ntfy.urgentOnly')}
          onCheckedChange={(v) => { editing(); setUrgentOnly(v) }} />
      </div>
      <div className="flex flex-wrap gap-2">
        <button type="button" onClick={() => void save()} disabled={!dirty || (!saved.urlSet && !url.trim())}
          className={`${actionClass} bg-accent font-semibold text-canvas hover:opacity-90`}>
          {busy === 'save' ? <Loader2 className="h-4 w-4 animate-spin" /> : <Check className="h-4 w-4" />}
          {saved.urlSet ? t('common.save') : t('settings.apprise.saveEnable')}
        </button>
        <button type="button" onClick={() => void test()} disabled={!saved.urlSet || !saved.enabled || !!dirty}
          className={`${actionClass} border border-border bg-elevated text-text-primary hover:bg-hover`}>
          {busy === 'test' ? <Loader2 className="h-4 w-4 animate-spin" /> : <Send className="h-4 w-4" />}
          {t('settings.apprise.sendTest')}
        </button>
        {saved.urlSet && <button type="button" onClick={() => void save(true)} className={`${actionClass} text-danger hover:bg-hover`}>
          {t('settings.apprise.clear')}
        </button>}
      </div>
      {(!saved.enabled || dirty) && <p className="text-caption text-text-muted">{t('settings.apprise.testHint')}</p>}
      {error && <p role="alert" className="text-caption text-danger">{t(error)}</p>}
      {tested && <p role="status" className="text-caption text-ok">{t('settings.apprise.testSent')}</p>}
    </fieldset>
  )
}
