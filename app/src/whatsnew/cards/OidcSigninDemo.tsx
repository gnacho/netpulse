import { ArrowRight, Lock, RefreshCw, ShieldCheck, User, UserCog } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

/**
 * Demo del inicio de sesión con OpenID Connect (#2507, #2508).
 *
 * Es opcional y va apagado: solo cuando el servidor tiene configurado un
 * proveedor aparece en el login, debajo del formulario de siempre, el botón de
 * entrar con OpenID Connect. Las cuentas locales siguen ahí y un admin local se
 * conserva siempre, que es la puerta de vuelta si el proveedor falla.
 *
 * El reloj recorre lo que ve quien entra: el login con el botón nuevo, la ida
 * al proveedor, y la sesión ya abierta con la cuenta creada a partir de sus
 * grupos. El grupo de admins decide el rol al CREAR la cuenta, no en cada
 * entrada, y la demo lo dice en la fila del grupo para no prometer más.
 *
 * Las etiquetas del formulario y del botón son las del login real.
 */
export function OidcSigninDemo() {
  const { t } = useTranslation()
  // Ciclo de 3,8 s: los GIF de las notas se graban en ventanas de 4 s.
  const step = useDemoClock(10, 380)
  const pulsado = step >= 2 && step < 3
  const yendo = step >= 3 && step < 5
  const dentro = step >= 5

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2.5">
      {!dentro ? (
        <div className="space-y-2 rounded-lg border border-border bg-surface p-3">
          {/* El formulario local sigue en su sitio: OIDC se suma, no lo sustituye. */}
          <div className="space-y-1.5 opacity-60">
            <div className="flex h-7 items-center gap-1.5 rounded-md border border-border bg-elevated px-2">
              <User className="h-3 w-3 shrink-0 text-text-muted" strokeWidth={1.75} aria-hidden="true" />
              <span className="truncate text-[10px] text-text-muted">{t('login.username')}</span>
            </div>
            <div className="flex h-7 items-center gap-1.5 rounded-md border border-border bg-elevated px-2">
              <Lock className="h-3 w-3 shrink-0 text-text-muted" strokeWidth={1.75} aria-hidden="true" />
              <span className="truncate text-[10px] text-text-muted">{t('login.password')}</span>
            </div>
            <div className="flex h-7 items-center justify-center gap-1 rounded-md bg-accent/40 text-[10px] font-semibold text-canvas">
              {t('login.enter')}
              <ArrowRight className="h-3 w-3" strokeWidth={1.75} aria-hidden="true" />
            </div>
          </div>

          <div
            className={cn(
              'flex min-h-8 items-center justify-center gap-1.5 rounded-md border px-2 py-1 text-center text-[11px] font-semibold transition-colors duration-200',
              pulsado || yendo
                ? 'border-accent/60 bg-accent-soft text-accent'
                : 'border-border text-text-primary',
            )}
          >
            {yendo ? (
              <RefreshCw className="h-3.5 w-3.5 shrink-0 animate-spin text-accent" strokeWidth={1.75} aria-hidden="true" />
            ) : (
              <ShieldCheck className="h-3.5 w-3.5 shrink-0 text-accent" strokeWidth={1.75} aria-hidden="true" />
            )}
            <span className="truncate">
              {yendo ? t('whatsnew.cards.oidc-signin.redirecting') : t('login.oidc')}
            </span>
          </div>
        </div>
      ) : (
        <div className="rounded-lg border border-border bg-surface p-3">
          <p className="truncate text-caption font-semibold text-text-primary">
            {t('whatsnew.cards.oidc-signin.signedIn')}
          </p>
          <div className="mt-2 flex items-center gap-2 rounded-md border border-border bg-elevated px-2 py-1.5">
            <UserCog className="h-3.5 w-3.5 shrink-0 text-text-muted" strokeWidth={1.75} aria-hidden="true" />
            <span className="min-w-0 flex-1 truncate text-[11px] font-medium text-text-primary">maria</span>
            <span className="shrink-0 text-[10px] text-accent">OIDC</span>
            <span className="shrink-0 rounded-full bg-ok/10 px-1.5 py-0.5 text-[9px] font-semibold uppercase tracking-wider text-ok">
              {t('settings.users.roleAdmin')}
            </span>
          </div>
          <div className="mt-2 flex items-baseline justify-between gap-2">
            <span className="truncate text-[10px] text-text-muted">{t('whatsnew.cards.oidc-signin.group')}</span>
            <span className="shrink-0 rounded border border-border bg-elevated px-1.5 py-0.5 font-mono text-[10px] text-text-secondary">
              netpulse-admins
            </span>
          </div>
          <div className="mt-1.5 flex items-baseline justify-between gap-2">
            <span className="truncate text-[10px] text-text-muted">{t('whatsnew.cards.oidc-signin.localAdmin')}</span>
            <span className="shrink-0 font-mono text-[10px] text-text-secondary">admin</span>
          </div>
        </div>
      )}

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.oidc-signin.caption')}
      </p>
    </div>
  )
}
