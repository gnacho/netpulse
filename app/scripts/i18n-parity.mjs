#!/usr/bin/env node
// #2572: comprueba que cada catálogo de public/locales dice lo mismo que el
// inglés. Con diez idiomas y 3300 claves, una cadena nueva que solo entra en
// en/es no se nota hasta que alguien abre el panel en japonés y lee inglés a
// medias; esto lo convierte en un fallo del test suite y del CI.
//
// Qué comprueba, y por qué cada cosa:
//   - claves: mismas claves que el inglés, ni de menos (pantalla sin traducir)
//     ni de más (clave muerta que nadie lee y que arrastra el siguiente cambio).
//   - plurales: i18next elige la forma con Intl.PluralRules, así que el ruso
//     necesita few/many y el japonés no necesita one. Se exige lo que el idioma
//     pide y se permite lo que sobre (el zh de siempre lleva _one sin usarlo).
//   - placeholders: {{count}} perdido = "Se han caído routers" sin el número.
//   - HTML: una etiqueta mal cerrada en un catálogo rompe el render de esa vista.
//   - listas: los 17 valores que son array deben seguir teniendo el mismo largo.
//   - vacíos: una cadena vacía es peor que la inglesa, deja el hueco en blanco.
import { readFileSync, readdirSync } from 'node:fs'

export const BASE_LANG = 'en'
const PLURAL_SUFFIX = /_(zero|one|two|few|many|other)$/

const localesDir = (root) => new URL(`public/locales/`, root)

/** Lee los idiomas presentes en public/locales (el disco manda, no una lista escrita a mano). */
export function listLanguages(root) {
  return readdirSync(localesDir(root), { withFileTypes: true })
    .filter((e) => e.isDirectory())
    .map((e) => e.name)
    .sort()
}

export function loadCatalog(root, lang) {
  return JSON.parse(readFileSync(new URL(`${lang}/translation.json`, localesDir(root)), 'utf8'))
}

/** Aplana a `a.b.c` -> valor, que es como las pide la app (`t('alerts.title')`). */
export function flatten(obj, prefix = '', out = new Map()) {
  for (const [k, v] of Object.entries(obj)) {
    const key = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) flatten(v, key, out)
    else out.set(key, v)
  }
  return out
}

/** Nombres de variable de los `{{var}}` y `{{var, format}}`, sin duplicados y ordenados. */
export function placeholders(value) {
  const text = Array.isArray(value) ? value.join('\u0000') : String(value)
  const names = new Set()
  for (const m of text.matchAll(/\{\{\s*([\w.]+)\s*(?:,[^}]*)?\}\}/g)) names.add(m[1])
  return [...names].sort()
}

/** Etiquetas HTML del valor, en orden: i18next las reinyecta con <Trans>. */
export function htmlTags(value) {
  const text = Array.isArray(value) ? value.join('\u0000') : String(value)
  return [...text.matchAll(/<\/?([a-zA-Z][\w-]*)[^>]*>/g)].map((m) => m[1].toLowerCase()).sort()
}

/**
 * Categorías de plural que el idioma necesita DE VERDAD en este panel.
 *
 * `resolvedOptions().pluralCategories` no sirve tal cual: en español incluye
 * `many`, que el CLDR reserva para millones ("1,2 millones de routers"), y
 * exigirlo marcaría como rotas las veinte familias de plural que el catálogo
 * español lleva bien desde siempre. Aquí se pregunta al mismo Intl que usa
 * i18next por los números que la app enseña (puertos, clientes, alertas,
 * días), y se exige solo lo que sale.
 */
export function requiredPluralCategories(lang) {
  const rules = new Intl.PluralRules(lang, { type: 'cardinal' })
  const cats = new Set()
  for (let n = 0; n <= 200; n++) cats.add(rules.select(n))
  return cats
}

/**
 * Compara un idioma contra el inglés y devuelve la lista de problemas.
 * Cada problema es una línea legible: la idea es que el fallo del test diga
 * qué clave arreglar, no "los catálogos no coinciden".
 */
export function compareLanguage(baseFlat, langFlat, lang) {
  const problems = []
  const canonical = (k) => k.replace(PLURAL_SUFFIX, '')
  const isPlural = (k) => PLURAL_SUFFIX.test(k)

  const baseSingles = new Set([...baseFlat.keys()].filter((k) => !isPlural(k)))
  const langSingles = new Set([...langFlat.keys()].filter((k) => !isPlural(k)))
  for (const k of baseSingles) if (!langSingles.has(k)) problems.push(`falta la clave ${k}`)
  for (const k of langSingles) if (!baseSingles.has(k)) problems.push(`clave que ya no existe en ${BASE_LANG}: ${k}`)

  // Plurales: por familia, no por sufijo, porque cada idioma trae los suyos.
  const basePluralFamilies = new Set([...baseFlat.keys()].filter(isPlural).map(canonical))
  const langPluralFamilies = new Set([...langFlat.keys()].filter(isPlural).map(canonical))
  const needed = requiredPluralCategories(lang)
  for (const family of basePluralFamilies) {
    if (!langPluralFamilies.has(family)) {
      problems.push(`falta el plural ${family}_* (hacen falta ${[...needed].join('/')})`)
      continue
    }
    for (const cat of needed) {
      if (!langFlat.has(`${family}_${cat}`)) problems.push(`falta la forma ${family}_${cat}`)
    }
  }
  for (const family of langPluralFamilies) {
    // Pluralizar algo que el inglés resuelve con una sola cadena es legítimo:
    // "2 clients" es una frase y en ruso son tres. Solo molesta la familia
    // huérfana de verdad, la que no tiene nada detrás en el catálogo base.
    if (basePluralFamilies.has(family) || baseSingles.has(family)) continue
    problems.push(`plural que ya no existe en ${BASE_LANG}: ${family}_*`)
  }

  // Contenido: se recorre el idioma, no el inglés, porque cada idioma trae sus
  // propias formas de plural. Una forma que el inglés no tiene (el `few` ruso,
  // o el `other` único del japonés) se compara contra el `_other` inglés, que
  // es la que lleva el `{{count}}`.
  for (const [key, value] of langFlat) {
    const family = canonical(key)
    const baseValue = baseFlat.has(key)
      ? baseFlat.get(key)
      : isPlural(key)
        ? (baseFlat.get(`${family}_other`) ?? baseFlat.get(family))
        : undefined
    if (baseValue === undefined) continue

    if (Array.isArray(baseValue)) {
      if (!Array.isArray(value)) problems.push(`${key}: debería ser una lista de ${baseValue.length} elementos`)
      else if (value.length !== baseValue.length)
        problems.push(`${key}: la lista tiene ${value.length} elementos y en ${BASE_LANG} son ${baseValue.length}`)
    } else if (typeof value !== 'string') {
      problems.push(`${key}: debería ser texto`)
    } else if (value.trim() === '' && String(baseValue).trim() !== '') {
      problems.push(`${key}: está vacía`)
    }

    const basePh = placeholders(baseValue)
    const ph = placeholders(value)
    if (basePh.join(',') !== ph.join(',')) {
      problems.push(`${key}: placeholders {{${ph.join('}} {{')}}} en vez de {{${basePh.join('}} {{')}}}`)
    }

    const baseTags = htmlTags(baseValue)
    const tags = htmlTags(value)
    if (baseTags.join(',') !== tags.join(',')) {
      problems.push(`${key}: etiquetas HTML <${tags.join('> <')}> en vez de <${baseTags.join('> <')}>`)
    }
  }

  return problems
}

/** Comprueba todos los idiomas del disco. Devuelve un Map<lang, problemas[]>. */
export function checkAll(root) {
  const baseFlat = flatten(loadCatalog(root, BASE_LANG))
  const report = new Map()
  for (const lang of listLanguages(root)) {
    if (lang === BASE_LANG) continue
    report.set(lang, compareLanguage(baseFlat, flatten(loadCatalog(root, lang)), lang))
  }
  return report
}

// CLI: `node scripts/i18n-parity.mjs` desde app/. Sale 1 si algo falta, para
// poder usarlo en un hook o a mano mientras se traduce.
if (import.meta.url === `file://${process.argv[1]}`) {
  const root = new URL('../', import.meta.url)
  const report = checkAll(root)
  let total = 0
  for (const [lang, problems] of report) {
    total += problems.length
    const label = problems.length === 0 ? 'ok' : `${problems.length} problemas`
    console.log(`${lang}: ${label}`)
    for (const p of problems.slice(0, 40)) console.log(`  - ${p}`)
    if (problems.length > 40) console.log(`  ... y ${problems.length - 40} más`)
  }
  console.log(total === 0 ? '\ni18n: paridad completa' : `\ni18n: ${total} problemas`)
  process.exit(total === 0 ? 0 : 1)
}
