import { KeyRound, RefreshCw, ShieldAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

/**
 * Demo de la clave de host SSH (#2510, #2511, #2512, #2513).
 *
 * Dos arreglos que se ven juntos. El primero: el handshake no pedía ningún
 * algoritmo y x/crypto prefiere ECDSA, así que un router con la RSA fijada y
 * las dos claves ofrecidas presentaba la ECDSA y salía como "clave de host
 * cambiada" sin haber cambiado nada. Ahora se piden los tipos de la clave
 * fijada. El segundo: durante el backoff se perdía la causa del fallo, y una
 * clave cambiada DE VERDAD pasaba a parecer un "offline" corriente.
 *
 * Arriba, la unidad que antes se marcaba en falso y ahora conecta con su RSA.
 * Abajo, la que sí cambió de clave: el reloj cuenta los reintentos y el aviso,
 * que es el mismo del detalle de la unidad, no se mueve en ninguno.
 */
export function SshHostKeyDemo() {
  const { t } = useTranslation()
  // Ciclo de 3,8 s: los GIF de las notas se graban en ventanas de 4 s.
  const step = useDemoClock(10, 380)
  const conectando = step < 2
  const intento = Math.min(3, 1 + Math.floor(step / 3))
  const reintentando = step % 3 === 2

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2.5">
      <div className="rounded-lg border border-border bg-surface p-3">
        <div className="flex items-center gap-2">
          <KeyRound className="h-3.5 w-3.5 shrink-0 text-text-muted" strokeWidth={1.75} aria-hidden="true" />
          <span className="min-w-0 flex-1 truncate text-caption font-semibold text-text-primary">rt1</span>
          <span
            className={cn(
              'shrink-0 rounded-full px-1.5 py-0.5 text-[10px] font-semibold transition-colors duration-300',
              conectando ? 'bg-border/40 text-text-muted' : 'bg-ok/10 text-ok',
            )}
          >
            {conectando ? t('whatsnew.cards.ssh-host-key.connecting') : t('whatsnew.online')}
          </span>
        </div>
        <div className="mt-2 space-y-1">
          <div className="flex items-baseline justify-between gap-2">
            <span className="truncate text-[10px] text-text-muted">{t('whatsnew.cards.ssh-host-key.pinned')}</span>
            <span className="shrink-0 font-mono text-[10px] text-text-secondary">rsa-sha2-512</span>
          </div>
          <div className="flex items-baseline justify-between gap-2">
            <span className="truncate text-[10px] text-text-muted">{t('whatsnew.cards.ssh-host-key.offered')}</span>
            <span className="shrink-0 font-mono text-[10px] text-text-secondary">ecdsa, rsa</span>
          </div>
        </div>
      </div>

      <div role="alert" className="flex items-start gap-2 rounded-lg border border-danger/50 bg-danger/10 px-2.5 py-2">
        <ShieldAlert className="mt-0.5 h-3.5 w-3.5 shrink-0 text-danger" strokeWidth={1.75} aria-hidden="true" />
        <div className="min-w-0 flex-1">
          <div className="flex items-baseline justify-between gap-2">
            <span className="truncate text-[11px] font-semibold text-danger">rt4</span>
            <span className="flex shrink-0 items-center gap-1 font-mono text-[10px] text-text-muted">
              <RefreshCw
                className={cn('h-3 w-3', reintentando && 'animate-spin')}
                strokeWidth={1.75}
                aria-hidden="true"
              />
              {t('whatsnew.cards.ssh-host-key.retry')} {intento}
            </span>
          </div>
          <p className="truncate text-[10px] font-medium text-danger">{t('routerDetail.hostKeyTitle')}</p>
        </div>
      </div>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.ssh-host-key.caption')}
      </p>
    </div>
  )
}
