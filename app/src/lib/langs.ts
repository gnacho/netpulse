/**
 * Los idiomas del panel, en un solo sitio (#2572).
 *
 * Antes de esto, la lista vivía copiada como `'es' | 'en' | 'zh' | 'ru'` en
 * siete ficheros (i18n, Settings, AuthContext, AuthGate, push, sw, push-i18n) y
 * otras tres veces en el servidor. Añadir un idioma era buscar ese literal por
 * el repo y esperar no dejarse ninguno; con diez idiomas eso no se sostiene.
 *
 * Un idioma nuevo son dos cosas: su catálogo en `public/locales/<lang>/` y una
 * entrada aquí. El resto (selector de Settings, detección del navegador,
 * notificaciones push, formateadores de fecha y número) sale de esta tabla, y
 * el test de paridad `src/i18nParity.test.ts` comprueba que el catálogo está
 * completo antes de que la release salga.
 */

export interface LangInfo {
  /** Nombre del idioma EN ESE IDIOMA: quien lo busca en el selector no lee inglés. */
  readonly label: string
  /** Locale para `Intl.NumberFormat` (separador de miles y decimales). */
  readonly num: string
  /** Locale para fechas y horas. */
  readonly date: string
  /** Valor del atributo `lang` del documento (#666: evita que el navegador ofrezca traducir). */
  readonly html: string
}

/**
 * Orden del selector: inglés primero por ser el idioma por defecto del panel, y
 * el resto por el nombre nativo, que es como la gente los busca.
 */
export const LANGS = {
  en: { label: 'English', num: 'en-US', date: 'en-GB', html: 'en' },
  de: { label: 'Deutsch', num: 'de-DE', date: 'de-DE', html: 'de' },
  es: { label: 'Español', num: 'es-ES', date: 'es-ES', html: 'es' },
  fr: { label: 'Français', num: 'fr-FR', date: 'fr-FR', html: 'fr' },
  it: { label: 'Italiano', num: 'it-IT', date: 'it-IT', html: 'it' },
  pt: { label: 'Português', num: 'pt-PT', date: 'pt-PT', html: 'pt' },
  ru: { label: 'Русский', num: 'ru-RU', date: 'ru-RU', html: 'ru' },
  zh: { label: '中文', num: 'zh-CN', date: 'zh-CN', html: 'zh-CN' },
  ja: { label: '日本語', num: 'ja-JP', date: 'ja-JP', html: 'ja' },
  ko: { label: '한국어', num: 'ko-KR', date: 'ko-KR', html: 'ko' },
} as const satisfies Record<string, LangInfo>

export type AppLang = keyof typeof LANGS

/** Lo que puede estar guardado en `netpulse-lang` y en `users.language`. */
export type LangChoice = 'auto' | AppLang

/** Idioma que ve quien no ha elegido ninguno (#237: no seguir al navegador por defecto). */
export const DEFAULT_LANG: AppLang = 'en'

export const APP_LANGS = Object.keys(LANGS) as AppLang[]

export function isAppLang(value: unknown): value is AppLang {
  return typeof value === 'string' && value in LANGS
}

export function isLangChoice(value: unknown): value is LangChoice {
  return value === 'auto' || isAppLang(value)
}

/**
 * Idioma de la app a partir de una etiqueta del navegador ('pt-BR' → 'pt').
 *
 * Quien no encaje en ninguno recibe inglés. Hasta #2572 el resto caía en
 * español, que era la lengua del proyecto cuando solo había dos idiomas, y
 * dejaba al alemán, al polaco o al turco leyendo español.
 */
export function resolveLang(tag: string | undefined): AppLang {
  const base = (tag ?? '').toLowerCase().split(/[-_]/)[0]
  return isAppLang(base) ? base : DEFAULT_LANG
}

export const FALLBACK_LOCALE: LangInfo = LANGS[DEFAULT_LANG]

/** Datos de formato del idioma activo, con el inglés de red de seguridad. */
export function langInfo(tag: string | undefined): LangInfo {
  const base = (tag ?? '').toLowerCase().slice(0, 2)
  return isAppLang(base) ? LANGS[base] : FALLBACK_LOCALE
}
