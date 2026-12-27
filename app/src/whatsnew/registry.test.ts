import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'
import { APP_LANGS } from '../lib/langs'

// Los catálogos publicados, no uno inventado: lo que importa es lo que se lee
// en pantalla. Se leen los FICHEROS fuente como texto, igual que el gate de
// Ajustes, porque importar el registro arrastraría React y el catálogo de
// iconos a un runner que no tiene DOM.
const LANGS = APP_LANGS
const catalogo = (lang: string) =>
  JSON.parse(readFileSync(new URL(`../../public/locales/${lang}/translation.json`, import.meta.url), 'utf8'))

const resolver = (cat: Record<string, unknown>, clave: string): unknown =>
  clave.split('.').reduce<unknown>((o, k) => (o && typeof o === 'object' ? (o as Record<string, unknown>)[k] : undefined), cat)

const registry = readFileSync(new URL('./registry.tsx', import.meta.url), 'utf8')

const ids = [...registry.matchAll(/^\s*id: '([a-z0-9-]+)',$/gm)].flatMap((m) => (m[1] ? [m[1]] : []))

// #2401: una release se publicó sin sus tarjetas y la página de novedades se
// quedó con el resto de versiones en blanco. El primer requisito de una tarjeta es
// tener título y cuerpo en todos los idiomas: sin eso, lo que sale en pantalla
// es "whatsnew.cards.<id>.title", que parece un fallo de la app.
test('cada tarjeta del registro tiene título y cuerpo en todos los catálogos', () => {
  assert.ok(ids.length > 0, 'no se han leído ids del registro')
  for (const lang of LANGS) {
    const cat = catalogo(lang)
    for (const id of ids) {
      for (const campo of ['title', 'body']) {
        const valor = resolver(cat, `whatsnew.cards.${id}.${campo}`)
        assert.equal(typeof valor, 'string', `${lang}: falta whatsnew.cards.${id}.${campo}`)
        assert.ok((valor as string).trim().length > 0, `${lang}: whatsnew.cards.${id}.${campo} está vacío`)
      }
    }
  }
})

// Y la demo de cada tarjeta pide sus propias claves. Son las que se ven dentro
// del recuadro animado, que es de donde se graban los GIF de las notas: una que
// falte sale como su clave en la imagen que acompaña a la release.
test('cada clave que piden las demos existe en todos los catálogos', () => {
  const dir = new URL('./cards/', import.meta.url)
  const claves = new Set<string>()
  for (const f of readdirSync(dir)) {
    if (!f.endsWith('.tsx')) continue
    const fuente = readFileSync(new URL(f, dir), 'utf8')
    for (const m of fuente.matchAll(/t\('(whatsnew\.cards\.[A-Za-z0-9.-]+)'\)/g)) {
      if (m[1]) claves.add(m[1])
    }
  }
  assert.ok(claves.size > 0, 'no se han leído claves de las demos')
  for (const lang of LANGS) {
    const cat = catalogo(lang)
    for (const clave of claves) {
      const valor = resolver(cat, clave)
      assert.equal(typeof valor, 'string', `${lang}: falta ${clave}`)
    }
  }
})

// Cada tarjeta nombra un PR, que es el enlace con el que se comprueba lo que
// cuenta. Un id repetido, en cambio, rompe el GIF: el grabador localiza la
// tarjeta por data-demo-id y grabaría dos veces la misma.
test('los ids del registro son únicos y cada tarjeta cita su PR', () => {
  assert.equal(new Set(ids).size, ids.length, `ids repetidos: ${ids.join(', ')}`)
  const prs = [...registry.matchAll(/^\s*pr: (\d+),$/gm)].length
  assert.equal(prs, ids.length, `${ids.length} tarjetas y ${prs} PR citados`)
})

// El checklist de release pide las dos superficies a la vez: la tarjeta en
// novedades y el flujo en la Ayuda para cada pantalla nueva. Un flujo que entra
// en Help.tsx sin su texto sale como "help.flows.<key>.title" y una lista de
// pasos vacía, el mismo fallo que #2401 pero en la Ayuda.
test('cada flujo de la Ayuda tiene título, intro y pasos en todos los catálogos', () => {
  const help = readFileSync(new URL('../pages/Help.tsx', import.meta.url), 'utf8')
  const keys = [...help.matchAll(/\{ key: '([A-Za-z0-9]+)', icon: /g)].flatMap((m) => (m[1] ? [m[1]] : []))
  assert.ok(keys.length > 0, 'no se han leído flujos de Help.tsx')
  for (const lang of LANGS) {
    const cat = catalogo(lang)
    for (const key of keys) {
      for (const campo of ['title', 'subtitle', 'intro']) {
        const valor = resolver(cat, `help.flows.${key}.${campo}`)
        assert.equal(typeof valor, 'string', `${lang}: falta help.flows.${key}.${campo}`)
      }
      const pasos = resolver(cat, `help.flows.${key}.steps`)
      assert.ok(Array.isArray(pasos) && pasos.length > 0, `${lang}: help.flows.${key}.steps vacío`)
    }
  }
})
