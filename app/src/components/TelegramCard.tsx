import { useState, useEffect, useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { Send, Loader2, Check, Eye, EyeOff } from 'lucide-react'
import { InfoTip } from '@/components/InfoTip'

type TelegramState = 'loading' | 'idle' | 'saving' | 'testing' | 'saved' | 'error'

interface TelegramConfig {
  botToken: string
  chatId: string
  threadId: string
  proxyUrl: string
  enabled: boolean
  botName?: string
  chatName?: string
}

export default function TelegramCard({ onSaved }: { onSaved: () => void }) {
  const { t } = useTranslation()
  const [state, setState] = useState<TelegramState>('loading')
  const [cfg, setCfg] = useState<TelegramConfig>({ botToken: '', chatId: '', threadId: '', proxyUrl: '', enabled: false })
  const [showToken, setShowToken] = useState(false)
  const [error, setError] = useState('')
  const [botName, setBotName] = useState('')
  const [chatName, setChatName] = useState('')

  useEffect(() => {
    let alive = true
    void fetch('/api/settings/telegram')
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (!alive || !d) return
        setCfg({
          botToken: d.botToken || '',
          chatId: d.chatId || '',
          threadId: d.threadId ? String(d.threadId) : '',
          proxyUrl: d.proxyUrl || '',
          enabled: !!d.enabled,
        })
        setBotName(d.botName || '')
        setChatName(d.chatName || '')
        setState('idle')
      })
      .catch(() => {
        if (alive) setState('idle')
      })
    return () => { alive = false }
  }, [])

  const save = useCallback(async () => {
    if (!cfg.botToken.trim() || !cfg.chatId.trim()) {
      setError(t('settings.telegram.incomplete'))
      setState('error')
      return
    }
    const threadId = cfg.threadId.trim()
    if (!/^\d*$/.test(threadId)) {
      setError(t('settings.telegram.threadInvalid'))
      setState('error')
      return
    }
    setState('saving')
    setError('')
    try {
      const res = await fetch('/api/settings/telegram', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          botToken: cfg.botToken,
          chatId: cfg.chatId,
          threadId: Number(threadId),
          proxyUrl: cfg.proxyUrl,
          // #1017: el enable se gobierna desde la fila exterior; al configurar
          // aquí el canal queda listo y el gate decide por evento.
          enabled: true,
        }),
      })
      const data = await res.json().catch(() => null)
      if (!res.ok) {
        setError(data?.message || data?.error || 'Save failed')
        setState('error')
        return
      }
      if (data?.botName) setBotName(data.botName)
      if (data?.chatName) setChatName(data.chatName)
      setCfg((c) => ({ ...c, enabled: true }))
      setState('saved')
      onSaved()
      setTimeout(() => setState('idle'), 1500)
    } catch {
      setError('Network error')
      setState('error')
    }
  }, [cfg, onSaved, t])

  const test = useCallback(async () => {
    if (!cfg.enabled) {
      setError(t('settings.telegram.incomplete'))
      setState('error')
      return
    }
    setState('testing')
    setError('')
    try {
      const res = await fetch('/api/settings/telegram/test', { method: 'POST' })
      if (!res.ok) {
        const data = await res.json().catch(() => null)
        setError(data?.message || data?.error || 'Test failed')
        setState('error')
        return
      }
      setState('saved')
      setTimeout(() => setState('idle'), 1500)
    } catch {
      setError('Network error')
      setState('error')
    }
  }, [cfg.enabled, t])

  if (state === 'loading') {
    return <p className="text-caption text-text-muted">{t('common.loading')}</p>
  }

  const busy = state === 'saving' || state === 'testing'

  return (
    <>
      {/* #1017: sin toggle de activar aquí - el enable vive SOLO en la
          fila de Notificaciones (integrationGate + espejo telegram.enabled). */}
      <div className="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2">
        {/* Bot token */}
        <div>
          <label className="mb-1 flex items-center gap-1 text-[11px] font-medium uppercase tracking-wider text-text-muted">
            {t('settings.telegram.botToken')}
            <InfoTip text={t('settings.telegram.botTokenHint')} />
          </label>
          <div className="flex items-center gap-1">
            <input
              type={showToken ? 'text' : 'password'}
              value={cfg.botToken}
              onChange={(e) => setCfg((c) => ({ ...c, botToken: e.target.value }))}
              placeholder="123456:ABC-DEF1234..."
              className="flex-1 rounded-md border border-border bg-elevated px-2.5 py-1.5 text-xs text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
            />
            <button
              type="button"
              onClick={() => setShowToken((v) => !v)}
              className="rounded-md border border-border p-1.5 text-text-muted hover:text-text-primary"
              title={showToken ? 'Hide' : 'Show'}
            >
              {showToken ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
            </button>
          </div>
          {botName && (
            <p className="mt-1 text-[10px] text-text-muted">
              {t('settings.telegram.bot')}: @{botName}
            </p>
          )}
        </div>

        {/* Chat ID */}
        <div>
          <label className="mb-1 block text-[11px] font-medium uppercase tracking-wider text-text-muted">
            {t('settings.telegram.chatId')}
          </label>
          <input
            type="text"
            value={cfg.chatId}
            onChange={(e) => setCfg((c) => ({ ...c, chatId: e.target.value }))}
            placeholder="-100123456789"
            className="w-full rounded-md border border-border bg-elevated px-2.5 py-1.5 text-xs text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
          />
          {chatName && (
            <p className="mt-1 text-[10px] text-text-muted">
              {t('settings.telegram.chat')}: {chatName}
            </p>
          )}
        </div>

        <div>
          <label htmlFor="telegram-thread" className="mb-1 flex items-center gap-1 text-[11px] font-medium uppercase tracking-wider text-text-muted">
            {t('settings.telegram.threadId')}
            <InfoTip text={t('settings.telegram.threadIdHint')} />
          </label>
          <input
            id="telegram-thread"
            type="text"
            inputMode="numeric"
            value={cfg.threadId}
            onChange={(e) => setCfg((c) => ({ ...c, threadId: e.target.value }))}
            placeholder="42"
            className="w-full rounded-md border border-border bg-elevated px-2.5 py-1.5 text-xs text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
          />
        </div>

        <div>
          <label htmlFor="telegram-proxy" className="mb-1 flex items-center gap-1 text-[11px] font-medium uppercase tracking-wider text-text-muted">
            {t('settings.telegram.proxyUrl')}
            <InfoTip text={t('settings.telegram.proxyUrlHint')} />
          </label>
          <input
            id="telegram-proxy"
            type="text"
            autoComplete="off"
            spellCheck={false}
            value={cfg.proxyUrl}
            onChange={(e) => setCfg((c) => ({ ...c, proxyUrl: e.target.value }))}
            placeholder="socks5://192.168.1.10:1080"
            className="w-full rounded-md border border-border bg-elevated px-2.5 py-1.5 text-xs text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
          />
        </div>
      </div>

      {/* Error */}
      {error && (
        <p className="mt-2 text-xs text-danger">{error}</p>
      )}

      {/* Actions */}
      <div className="mt-3 flex items-center gap-2">
        <button
          type="button"
          onClick={() => void save()}
          disabled={busy}
          className="inline-flex h-9 shrink-0 cursor-pointer items-center gap-1.5 rounded-xl bg-accent px-3 text-[13px] font-semibold text-canvas transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50"
        >
          {state === 'saving' ? <Loader2 className="h-4 w-4 animate-spin" /> : <Check className="h-4 w-4" strokeWidth={2.5} />}
          {t('common.save')}
        </button>

        <button
          type="button"
          onClick={() => void test()}
          disabled={busy}
          className="inline-flex h-9 shrink-0 cursor-pointer items-center gap-1.5 rounded-xl border border-border bg-elevated px-3 text-[13px] font-medium text-text-primary transition-colors hover:bg-hover disabled:cursor-not-allowed disabled:opacity-50"
        >
          {state === 'testing' ? (
            <Loader2 className="h-4 w-4 animate-spin" />
          ) : (
            <Send className="h-4 w-4" strokeWidth={1.75} />
          )}
          {t('settings.telegram.sendTest')}
        </button>
      </div>
    </>
  )
}
