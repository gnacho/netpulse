/**
 * NetPulse — recuadro del codigo corto de enrolamiento (#2268).
 *
 * Muestra el codigo de 8 caracteres, el `curl` que se ejecuta en el router y
 * la cuenta atras real hasta que caduca (10 min desde su emision). Lo usan
 * la ficha de la unidad y el alta de unidad.
 */
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

export interface EnrollCodeData {
  code: string
  curl: string
  /** epoch ms (el backend devuelve db.NowMS() + 10 min) */
  expiresAt: number
}

/** Formatea los milisegundos restantes como mm:ss (0:00 al caducar). */
export function formatEnrollRemaining(ms: number): string {
  const total = Math.max(0, Math.ceil(ms / 1000))
  const minutes = Math.floor(total / 60)
  const seconds = total % 60
  return `${minutes}:${String(seconds).padStart(2, '0')}`
}

export function EnrollCodeBox({ data }: { data: EnrollCodeData }) {
  const { t } = useTranslation()
  const [now, setNow] = useState(() => Date.now())

  useEffect(() => {
    setNow(Date.now())
    const id = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(id)
  }, [data.expiresAt])

  const remaining = data.expiresAt - now
  const expired = remaining <= 0

  return (
    <div className="mt-3">
      <p className="text-sm text-text-secondary">
        {t('routerDetail.enrollCodeLabel')}{' '}
        <span className={`font-mono text-lg font-semibold tracking-wider ${expired ? 'text-text-muted line-through' : 'text-accent'}`}>
          {data.code}
        </span>
        <span
          className={`ml-2 text-caption ${expired ? 'text-danger' : 'text-text-muted'}`}
          role="status"
          aria-live="polite"
        >
          {expired
            ? t('routerDetail.enrollExpired')
            : t('routerDetail.enrollExpires', { time: formatEnrollRemaining(remaining) })}
        </span>
      </p>
      <pre className="mt-2 overflow-x-auto rounded-lg bg-canvas p-3 text-caption text-text-secondary">{data.curl}</pre>
    </div>
  )
}
