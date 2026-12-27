import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'
import { APP_LANGS } from './lib/langs'

// #2536: la página del enlace caducado pedía claves que no existían en ningún
// catálogo. La ve gente de fuera, sin sesión, y leía "share.invalidTitle".
const src = new URL('./', import.meta.url)
const files = readdirSync(src, { recursive: true, encoding: 'utf8' }).filter((f) => f.endsWith('.tsx'))
const keys = new Set<string>()
for (const f of files) {
  for (const m of readFileSync(new URL(f, src), 'utf8').matchAll(/\bt\(\s*'share\.([\w.]+)'/g)) keys.add(m[1] ?? '')
}

for (const lang of APP_LANGS) {
  test(`#2536 todas las claves share.* usadas existen en ${lang}`, () => {
    const share = JSON.parse(readFileSync(new URL(`../public/locales/${lang}/translation.json`, import.meta.url), 'utf8')).share
    assert.ok(keys.has('invalidTitle'))
    // Los plurales viven como clave_one, clave_other...
    const missing = [...keys].filter((k) => !(k in share) && !Object.keys(share).some((s) => s.startsWith(`${k}_`)))
    assert.deepEqual(missing, [])
  })
}
