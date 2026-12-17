import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

const CODE = 'K7M29QXP'
const CURL = `curl -fsSL https://netpulse.example/install.sh | sh -s -- --code ${CODE}`

function formatRemaining(totalSeconds: number): string {
  const total = Math.max(0, Math.ceil(totalSeconds))
  return `${Math.floor(total / 60)}:${String(total % 60).padStart(2, '0')}`
}

/**
 * Demo del código corto de enrolamiento (#2268): ocho caracteres con su
 * cuenta atrás de diez minutos y la línea curl que se ejecuta en el router.
 */
export function EnrollCodeDemo() {
  const { t } = useTranslation()
  const step = useDemoClock(12, 500)
  const remaining = Math.max(0, 600 - step * 55)
  const expired = remaining <= 0

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2">
      <p className="text-caption font-medium text-text-primary">{t('routerDetail.enrollTitle')}</p>
      <p className="text-[10px] leading-snug text-text-muted">{t('routerDetail.enrollHint')}</p>

      <p className="mt-1 text-sm text-text-secondary">
        {t('routerDetail.enrollCodeLabel')}{' '}
        <span
          className={cn(
            'font-mono text-lg font-semibold tracking-wider',
            expired ? 'text-text-muted line-through' : 'text-accent',
          )}
        >
          {CODE}
        </span>
        <span className={cn('ml-2 text-caption', expired ? 'text-danger' : 'text-text-muted')}>
          {expired
            ? t('routerDetail.enrollExpired')
            : t('routerDetail.enrollExpires', { time: formatRemaining(remaining) })}
        </span>
      </p>

      <pre className="whitespace-pre-wrap break-all rounded-lg bg-canvas p-2.5 text-[10px] text-text-secondary">
        {CURL}
      </pre>
      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.enroll-code.caption')}
      </p>
    </div>
  )
}
