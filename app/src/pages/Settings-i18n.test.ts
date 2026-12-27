import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { APP_LANGS } from '../lib/langs'

// Los catálogos de verdad, los que se publican. Probar contra uno inventado
// diría que el objeto tiene las claves y no diría nada sobre lo que se lee en
// pantalla.
const LANGS = APP_LANGS
const catalogo = (lang: string) =>
  JSON.parse(readFileSync(new URL(`../../public/locales/${lang}/translation.json`, import.meta.url), 'utf8'))

const fuente = readFileSync(new URL('./Settings.tsx', import.meta.url), 'utf8')

const resolver = (cat: Record<string, unknown>, clave: string): unknown =>
  clave.split('.').reduce<unknown>((o, k) => (o && typeof o === 'object' ? (o as Record<string, unknown>)[k] : undefined), cat)

// #2444: la cadencia por unidad es un campo con tres claves (etiqueta, pista y
// placeholder) y cuatro idiomas. Un ajuste cuya pista no existe en un catálogo
// sale en pantalla como "settings.routers.pollIntervalHint", que es peor que no
// tener pista: parece un fallo de la app.
test('#2444 el intervalo de sondeo por unidad está en los cuatro catálogos', () => {
  for (const lang of LANGS) {
    const cat = catalogo(lang)
    for (const clave of ['pollInterval', 'pollIntervalHint', 'pollIntervalPlaceholder']) {
      const valor = resolver(cat, `settings.routers.${clave}`)
      assert.equal(typeof valor, 'string', `${lang}: falta settings.routers.${clave}`)
      assert.ok((valor as string).trim().length > 0, `${lang}: settings.routers.${clave} está vacío`)
    }
  }
})

// La pista es el único sitio donde se explica que el campo vacío NO significa
// "no sondear" sino "seguir la cadencia global". Si se queda en una línea
// suelta, el ajuste es adivinable y alguien lo pondrá a 1.
test('#2444 la pista explica el campo, no lo nombra', () => {
  for (const lang of LANGS) {
    const hint = resolver(catalogo(lang), 'settings.routers.pollIntervalHint') as string
    const etiqueta = resolver(catalogo(lang), 'settings.routers.pollInterval') as string
    assert.notEqual(hint, etiqueta, `${lang}: la pista repite la etiqueta`)
    assert.ok(hint.length > 40, `${lang}: la pista no explica nada (${hint.length} caracteres)`)
  }
})

// #2505: la cadencia del agente tiene las mismas tres claves que su gemela, más
// dos que solo existen porque el ajuste no es instantáneo: el aviso de que se
// está reinstalando el agente y el de que la reinstalación ha fallado. Ese
// segundo texto es el que distingue "guardado y aplicado" de "guardado y el
// agente sigue con el número viejo", así que no puede faltar en un idioma.
test('#2505 la cadencia del agente está en los cuatro catálogos', () => {
  for (const lang of LANGS) {
    const cat = catalogo(lang)
    for (const clave of [
      'agentInterval',
      'agentIntervalHint',
      'agentIntervalPlaceholder',
      'agentIntervalReinstalling',
      'agentIntervalReinstallFailed',
    ]) {
      const valor = resolver(cat, `settings.routers.${clave}`)
      assert.equal(typeof valor, 'string', `${lang}: falta settings.routers.${clave}`)
      assert.ok((valor as string).trim().length > 0, `${lang}: settings.routers.${clave} está vacío`)
    }
  }
})

// Y su pista tiene que explicar la consecuencia, no solo el número: cambiar
// este campo reinstala el agente por SSH. Quien lo toque sin saberlo verá su
// agente reiniciarse y no sabrá por qué.
test('#2505 la pista del agente explica el campo, no lo nombra', () => {
  for (const lang of LANGS) {
    const hint = resolver(catalogo(lang), 'settings.routers.agentIntervalHint') as string
    const etiqueta = resolver(catalogo(lang), 'settings.routers.agentInterval') as string
    assert.notEqual(hint, etiqueta, `${lang}: la pista repite la etiqueta`)
    assert.ok(hint.length > 40, `${lang}: la pista no explica nada (${hint.length} caracteres)`)
    // Y no es la de poll_interval copiada: son dos cadencias distintas y
    // confundirlas es el error que el campo nuevo puede provocar.
    const gemela = resolver(catalogo(lang), 'settings.routers.pollIntervalHint') as string
    assert.notEqual(hint, gemela, `${lang}: la pista del agente repite la del sondeo SSH`)
  }
})

// Gate general, no solo de #2444: cada clave settings.routers.* que la pantalla
// pide tiene que existir en los cuatro idiomas. Esta pantalla es la que más
// claves tiene de toda la app y es donde una traducción a medias se nota.
test('toda clave settings.routers.* que usa Ajustes existe en los cuatro catálogos', () => {
  const usadas = new Set<string>()
  for (const m of fuente.matchAll(/t\('(settings\.routers\.[A-Za-z0-9_.]+)'/g)) {
    const clave = m[1]
    if (clave) usadas.add(clave)
  }
  assert.ok(usadas.size > 20, `se esperaban muchas claves, se encontraron ${usadas.size}`)

  const faltan: string[] = []
  for (const lang of LANGS) {
    const cat = catalogo(lang)
    for (const clave of usadas) {
      if (typeof resolver(cat, clave) !== 'string') faltan.push(`${lang}: ${clave}`)
    }
  }
  assert.deepEqual(faltan, [], `claves sin traducir:\n${faltan.join('\n')}`)
})
