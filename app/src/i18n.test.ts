import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

// Node 26 SÍ declara `localStorage` (devuelve undefined con un aviso), así que
// un `localStorage?.getItem(...)` le bastaría. Pero hay runtimes que no lo
// declaran en absoluto, y ahí leer el identificador pelado es un ReferenceError
// que el `?.` no cubre: solo lo cubre el `typeof`. Se borra el global para
// probar ese caso y no el fácil. Por eso el import es dinámico: el estático se
// eleva por encima de este borrado.
delete (globalThis as Record<string, unknown>).localStorage
const { default: i18n, fmtUptime, dhcpLease } = await import('./i18n')

// Hasta #2486 este fichero no se podía ni importar fuera del navegador, así que
// los quince formateadores que viven aquí y usa media app no tenían una sola
// prueba. Esto es la prueba de que el desbloqueo es real, no teórico.
//
// El catálogo es el de verdad, el que se publica en public/locales: probar los
// formateadores contra un catálogo inventado diría que la interpolación
// funciona y no diría nada sobre lo que la gente lee.
const catalogo = (lang: string) =>
  JSON.parse(readFileSync(new URL(`../public/locales/${lang}/translation.json`, import.meta.url), 'utf8'))
for (const lang of ['en', 'es']) {
  i18n.addResourceBundle(lang, 'translation', catalogo(lang), true, true)
}
await i18n.changeLanguage('en')

test('#2486 fmtUptime traduce y respeta el singular', () => {
  assert.equal(fmtUptime('12d 5h'), '12 days, 5h')
  // La clave lleva count: d, así que un día es uptime_one. Un "1 days" delata
  // que el count se perdió por el camino.
  assert.equal(fmtUptime('1d 0h'), '1 day, 0h')
})

test('#2486 fmtUptime deja pasar lo que no sabe leer', () => {
  // El valor viene del router; si llega en otro formato se enseña tal cual, que
  // es más honesto que inventarse un cero.
  assert.equal(fmtUptime('up 3 weeks'), 'up 3 weeks')
  assert.equal(fmtUptime(''), '')
})

test('#2486 dhcpLease traduce los dos estados fijos y deja pasar el resto', () => {
  assert.equal(dhcpLease('IP fija (reserva)'), 'Static IP (reservation)')
  assert.equal(dhcpLease('Expirado'), 'Expired')
  assert.equal(dhcpLease('vete a saber'), 'vete a saber')
})

test('#2486 los formateadores siguen al idioma activo', async () => {
  await i18n.changeLanguage('es')
  assert.equal(fmtUptime('12d 5h'), '12 días, 5 h')
  assert.equal(dhcpLease('IP fija (reserva)'), 'IP fija (reserva)')
  await i18n.changeLanguage('en')
})
