/**
 * Tipos del gate de paridad de traducciones (#2572).
 *
 * El gate es un `.mjs` porque también se ejecuta a mano desde la terminal, sin
 * pasar por el compilador (`node scripts/i18n-parity.mjs ru`). Para que
 * `src/i18nParity.test.ts` lo pueda importar con `tsc -b` activado hace falta
 * declarar aquí lo que exporta; si no, el build falla con TS7016 y el test se
 * queda fuera del CI, que es justo lo que no queremos.
 */

/** Idioma de referencia: el original, contra el que se comparan los otros nueve. */
export declare const BASE_LANG: 'en'

/** Códigos de los catálogos que hay en `public/locales`, ordenados. */
export declare function listLanguages(root: URL | string): string[]

/** Catálogo anidado de un idioma, tal y como está en disco. */
export declare function loadCatalog(root: URL | string, lang: string): Record<string, unknown>

/** Aplana un catálogo a `clave.con.puntos` → valor. */
export declare function flatten(
  obj: Record<string, unknown>,
  prefix?: string,
  out?: Map<string, unknown>,
): Map<string, unknown>

/** Los `{{placeholders}}` de una cadena, ordenados y con repeticiones. */
export declare function placeholders(value: unknown): string[]

/** Las etiquetas HTML o de `<Trans>` de una cadena, en orden. */
export declare function htmlTags(value: unknown): string[]

/** Categorías de plural que exige la gramática de un idioma para 0..200. */
export declare function requiredPluralCategories(lang: string): Set<string>

/** Problemas de un idioma contra el inglés, uno por línea legible. */
export declare function compareLanguage(
  baseFlat: Map<string, unknown>,
  langFlat: Map<string, unknown>,
  lang: string,
): string[]

/** Informe completo: idioma → problemas (lista vacía si está al día). */
export declare function checkAll(root: URL | string): Map<string, string[]>
