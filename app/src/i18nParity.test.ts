import { test } from 'node:test'
import assert from 'node:assert/strict'
import { checkAll, listLanguages, BASE_LANG } from '../scripts/i18n-parity.mjs'

// #2572: el panel se publica en diez idiomas y cada release añade cadenas. Sin
// esta puerta, las nuevas entran en en/es y los otros ocho se quedan con
// pantallas a medio traducir hasta que alguien las abre y lo cuenta. El fallo
// enseña la clave exacta, que es lo único accionable cuando faltan veinte.
const root = new URL('../', import.meta.url)
const report = checkAll(root)

for (const [lang, problems] of report) {
  test(`#2572 el catálogo ${lang} dice lo mismo que ${BASE_LANG}`, () => {
    assert.deepEqual(
      problems,
      [],
      `${lang}: ${problems.length} problemas de paridad.\n  - ${problems.slice(0, 30).join('\n  - ')}` +
        (problems.length > 30 ? `\n  ... y ${problems.length - 30} más` : '') +
        `\n\nSe reproduce con: cd app && node scripts/i18n-parity.mjs`,
    )
  })
}

test('#2572 están los diez idiomas que la app promete', () => {
  // La lista sale del disco, así que esto protege de un catálogo borrado por
  // accidente en un rebase, no de que falte el que se está añadiendo.
  const expected = ['de', 'en', 'es', 'fr', 'it', 'ja', 'ko', 'pt', 'ru', 'zh']
  assert.deepEqual(listLanguages(root), expected)
})
