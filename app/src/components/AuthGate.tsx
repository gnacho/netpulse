/**
 * NetPulse - AuthGate y Login.
 *
 * - Backend presente: `GET /api/auth/me` → 401 ⇒ redirect a `/login`;
 *   200 ⇒ render de la app.
 * - Sin backend (modo demo local): pasa directo — la preview estática sigue
 *   funcionando sin login.
 * - Mientras resuelve: skeleton de carga acorde al sistema visual.
 */
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import i18n from '@/i18n'
import { Navigate } from 'react-router'
import { motion } from 'framer-motion'
import { AuthProvider } from '@/data/AuthContext'
import type { AuthUser } from '@/data/AuthContext'
import { setShareScope } from '@/lib/share'
import { clearShare, hasShare } from '@/lib/share'
import { type LangChoice } from '@/lib/langs'

type GateState = 'loading' | 'authed' | 'login' | 'demo' | 'offline' | 'share-invalid'

async function checkSession(): Promise<{ state: GateState; auth: AuthUser | null }> {
  // Modo demo local (botón "Entrar como demo" del login): sin backend ni sesión.
  // Un enlace compartido nunca entra en demo: es una sesión live de solo lectura.
  if (!hasShare() && sessionStorage.getItem('netpulse-demo') === '1') return { state: 'demo', auth: null }
  try {
    const res = await fetch('/api/auth/me', { signal: AbortSignal.timeout(10_000) })
    // Enlace compartido (#2266): si el bearer es un share inválido/caducado el
    // server responde 401 → estado dedicado, no login ni demo.
    if (res.status === 401) return { state: hasShare() ? 'share-invalid' : 'login', auth: null }
    // 5xx (u otro no-200): no es demo, el servidor existe pero no responde.
    if (!res.ok) return { state: 'offline', auth: null }
    // La preview estática responde HTML con 200 (SPA fallback): no es sesión
    if (!(res.headers.get('content-type') ?? '').includes('application/json')) return { state: 'demo', auth: null }
    const data = (await res.json()) as {
      user?: string
      role?: 'admin' | 'user'
      oidc?: boolean
      language?: LangChoice
      displayName?: string
      scopeKind?: string
      scopeId?: string
    }
    if (!data?.user) return { state: 'demo', auth: null }
    // #2266 fase 2: el alcance del enlace compartido guia la vista.
    if (data.scopeKind) setShareScope(data.scopeKind, data.scopeId ?? '')
    return {
      state: 'authed',
      auth: {
        user: data.user,
        role: data.role ?? 'user',
        oidc: data.oidc === true,
        language: data.language ?? 'auto',
        displayName: data.displayName ?? '',
      },
    }
  } catch {
    // Timeout o error de red: no es demo, es que no se alcanza el servidor.
    return { state: 'offline', auth: null }
  }
}

/** Enlace compartido inválido o caducado (issue #2266). */
function GateShareInvalid() {
  const { t } = useTranslation()
  return (
    <div className="flex min-h-[100dvh] items-center justify-center bg-canvas px-4" role="alert">
      <motion.div
        initial={{ opacity: 0, scale: 0.9 }}
        animate={{ opacity: 1, scale: 1 }}
        transition={{ duration: 0.3, ease: 'easeOut' }}
        className="flex flex-col items-center gap-4 text-center"
      >
        <span className="flex h-14 w-14 items-center justify-center rounded-2xl bg-gradient-to-br from-accent/20 to-tunnel/20 ring-1 ring-accent/30">
          <img src="/logo.svg" alt="" className="h-9 w-9" />
        </span>
        <h1 className="font-display text-xl font-bold text-text-primary">{t('share.invalidTitle')}</h1>
        <p className="max-w-xs text-caption text-text-muted">{t('share.invalidBody')}</p>
        <button
          type="button"
          onClick={() => {
            clearShare()
            window.location.assign('/login')
          }}
          className="mt-1 rounded-lg bg-accent px-4 py-2 text-sm font-semibold text-canvas transition-colors hover:bg-accent/90"
        >
          {t('share.invalidCta')}
        </button>
      </motion.div>
    </div>
  )
}

function GateSkeleton() {
  const { t } = useTranslation()
  return (
    <div className="flex min-h-[100dvh] items-center justify-center bg-canvas" role="status" aria-label={t('auth.checking')}>
      <motion.div
        initial={{ opacity: 0, scale: 0.9 }}
        animate={{ opacity: 1, scale: 1 }}
        transition={{ duration: 0.3, ease: 'easeOut' }}
        className="flex flex-col items-center gap-4"
      >
        <span className="flex h-14 w-14 items-center justify-center rounded-2xl bg-gradient-to-br from-accent/20 to-tunnel/20 ring-1 ring-accent/30">
          <img src="/logo.svg" alt="" className="h-9 w-9" />
        </span>
        <span className="flex items-center gap-2 font-mono text-caption text-text-muted">
          <span className="relative flex h-2 w-2">
            <span className="absolute inline-flex h-full w-full rounded-full bg-accent opacity-75 animate-ping-soft" />
            <span className="relative inline-flex h-2 w-2 rounded-full bg-accent" />
          </span>
          {t('auth.connecting')}
        </span>
      </motion.div>
    </div>
  )
}

function GateOffline({ onRetry }: { onRetry: () => void }) {
  const { t } = useTranslation()
  return (
    <div className="flex min-h-[100dvh] items-center justify-center bg-canvas px-4" role="alert">
      <motion.div
        initial={{ opacity: 0, scale: 0.9 }}
        animate={{ opacity: 1, scale: 1 }}
        transition={{ duration: 0.3, ease: 'easeOut' }}
        className="flex flex-col items-center gap-4 text-center"
      >
        <span className="flex h-14 w-14 items-center justify-center rounded-2xl bg-gradient-to-br from-accent/20 to-tunnel/20 ring-1 ring-accent/30">
          <img src="/logo.svg" alt="" className="h-9 w-9" />
        </span>
        <h1 className="font-display text-xl font-bold text-text-primary">{t('auth.offlineTitle')}</h1>
        <p className="max-w-xs text-caption text-text-muted">{t('auth.offlineBody')}</p>
        <button
          type="button"
          onClick={onRetry}
          className="mt-1 rounded-lg bg-accent px-4 py-2 text-sm font-semibold text-canvas transition-colors hover:bg-accent/90"
        >
          {t('auth.retry')}
        </button>
      </motion.div>
    </div>
  )
}

export function AuthGate({ children }: { children: React.ReactNode }) {
  const [state, setState] = useState<GateState>('loading')
  const [auth, setAuth] = useState<AuthUser | null>(null)
  // Nonce que fuerza re-ejecutar checkSession() desde el botón "Reintentar".
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    let cancelled = false
    void checkSession().then(({ state: s, auth: a }) => {
      if (cancelled) return
      setState(s)
      setAuth(a)
      if (s === 'authed') window.dispatchEvent(new Event('netpulse-authed'))
      // Idioma por usuario (BD) sobre la autodetección del navegador
      if (a?.language && a.language !== 'auto') {
        void i18n.changeLanguage(a.language)
        localStorage.setItem('i18nextLng', a.language)
      }
    })
    return () => {
      cancelled = true
    }
  }, [attempt])

  // Refetch bajo demanda (SPEC-65 D65-5): tras cambiar displayName/idioma, la
  // página emite 'netpulse-auth-refresh' y el contexto se actualiza sin reload.
  useEffect(() => {
    const onRefresh = () => {
      void checkSession().then(({ state: s, auth: a }) => {
        if (s === 'authed') setAuth(a)
      })
    }
    window.addEventListener('netpulse-auth-refresh', onRefresh)
    return () => window.removeEventListener('netpulse-auth-refresh', onRefresh)
  }, [])

  // Enlace compartido (#2266): si un fetch con share devuelve 401/403 a mitad
  // de sesión, el DataProvider emite este evento y pasamos al estado inválido.
  useEffect(() => {
    const onInvalid = () => setState('share-invalid')
    window.addEventListener('netpulse-share-invalid', onInvalid)
    return () => window.removeEventListener('netpulse-share-invalid', onInvalid)
  }, [])

  if (state === 'loading') return <GateSkeleton />
  if (state === 'login') return <Navigate to="/login" replace />
  if (state === 'share-invalid') return <GateShareInvalid />
  if (state === 'offline')
    return (
      <GateOffline
        onRetry={() => {
          setState('loading')
          setAttempt((n) => n + 1)
        }}
      />
    )
  return <AuthProvider auth={auth}>{children}</AuthProvider>
}
