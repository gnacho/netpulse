import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'

/** Fallo al cargar un bloque, con reintento (#2537). Un error no es "sin datos". */
export function LoadError({ onRetry, className }: { onRetry: () => void; className?: string }) {
  const { t } = useTranslation()
  return (
    <div role="alert" className={cn('flex flex-wrap items-center gap-x-3 gap-y-1 text-caption', className)}>
      <span className="text-danger">{t('common.loadError')}</span>
      <button
        type="button"
        onClick={onRetry}
        className="font-semibold text-accent transition-opacity hover:opacity-80"
      >
        {t('auth.retry')}
      </button>
    </div>
  )
}
