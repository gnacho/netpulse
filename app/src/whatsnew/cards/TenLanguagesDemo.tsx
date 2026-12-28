import { motion } from 'framer-motion'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

/**
 * Demo de los diez idiomas (#2572): el mismo panel en los diez, con una
 * etiqueta de navegación y una fecha, porque el trabajo no fueron solo las
 * cadenas: fechas y números siguen a cada idioma.
 *
 * Las cadenas son datos de la demo, no copy de la UI: se muestran todas a la
 * vez y por eso no pueden salir de un catálogo que solo carga el idioma
 * activo. Están copiadas de `nav.devices` de cada catálogo y la fecha sale de
 * `Intl.DateTimeFormat` con el locale de `lib/langs.ts`, así que si una
 * traducción cambia, esta tarjeta queda desfasada y no rota.
 */
const LOCALES = [
  { code: 'en', short: 'EN', nav: 'Clients', date: '19 Nov 2026' },
  { code: 'de', short: 'DE', nav: 'Clients', date: '19. Nov. 2026' },
  { code: 'es', short: 'ES', nav: 'Clientes', date: '19 nov 2026' },
  { code: 'fr', short: 'FR', nav: 'Clients', date: '19 nov. 2026' },
  { code: 'it', short: 'IT', nav: 'Client', date: '19 nov 2026' },
  { code: 'pt', short: 'PT', nav: 'Clientes', date: '19/11/2026' },
  { code: 'ru', short: 'Рус', nav: 'Клиенты', date: '19 нояб. 2026 г.' },
  { code: 'zh', short: '中文', nav: '客户端', date: '2026年11月19日' },
  { code: 'ja', short: '日本語', nav: 'クライアント', date: '2026年11月19日' },
  { code: 'ko', short: '한국어', nav: '클라이언트', date: '2026년 11월 19일' },
] as const

export function TenLanguagesDemo() {
  const { t } = useTranslation()
  // Ciclo de 3,8 s: los GIF de las notas se graban en ventanas de 4 s.
  const step = useDemoClock(LOCALES.length, 380)
  const active = LOCALES[step]!

  return (
    <div className="flex h-full min-h-[150px] flex-col justify-center gap-3">
      <div className="grid grid-cols-5 gap-1 rounded-lg border border-border bg-surface p-1">
        {LOCALES.map((l) => (
          <span
            key={l.code}
            className={cn(
              'truncate rounded-md px-1 py-1 text-center text-[10px] font-medium transition-colors',
              active.code === l.code ? 'bg-accent-soft text-accent' : 'text-text-muted',
            )}
          >
            {l.short}
          </span>
        ))}
      </div>

      <div className="rounded-lg border border-border bg-canvas px-3 py-2">
        <p className="text-[10px] uppercase tracking-wider text-text-muted">{t('whatsnew.navigation')}</p>
        <div className="mt-1 flex items-baseline justify-between gap-2">
          <motion.span
            key={active.code + '-nav'}
            initial={{ opacity: 0, y: 4 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.25 }}
            className="truncate text-caption font-medium text-text-primary"
          >
            {active.nav}
          </motion.span>
          <motion.span
            key={active.code + '-date'}
            initial={{ opacity: 0, y: 4 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{ duration: 0.25 }}
            className="shrink-0 font-mono text-[10px] text-text-secondary"
          >
            {active.date}
          </motion.span>
        </div>
      </div>

      <p className="text-[10px] leading-tight text-text-muted">{t('whatsnew.cards.ten-languages.caption')}</p>
    </div>
  )
}
