import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'

delete (globalThis as Record<string, unknown>).localStorage
const { default: i18n } = await import('../i18n')
const { summarizeUpgradeAll, countUpgradeAll } = await import('./upgradeAll-i18n')

// El catálogo es el publicado, no un fixture: probar la composición contra
// traducciones inventadas diría que la función concatena y no diría nada sobre
// lo que lee el operador (#2486 dejó claro cuál de las dos cosas importa).
const CATALOG_DIR = new URL('../../public/locales/', import.meta.url)
const catalogo = (lang: string) =>
  JSON.parse(readFileSync(new URL(`${lang}/translation.json`, CATALOG_DIR), 'utf8'))
const LANGS = readdirSync(CATALOG_DIR).filter((d) => !d.startsWith('.'))
for (const lang of LANGS) {
  i18n.addResourceBundle(lang, 'translation', catalogo(lang), true, true)
}
await i18n.changeLanguage('en')

const t = i18n.t.bind(i18n) as unknown as Parameters<typeof summarizeUpgradeAll>[1]
const result = (agents: { slug: string; status: string }[], sent = 0) => ({
  sent,
  total: agents.length,
  message: 'upgrade enviado a 0 de 1 agentes',
  agents,
})

test('#2494 una flota al día no se cuenta como un cero', () => {
  const summary = summarizeUpgradeAll(result([
    { slug: 'a', status: 'up_to_date' },
    { slug: 'b', status: 'up_to_date' },
    { slug: 'c', status: 'up_to_date' },
  ]), t)
  assert.equal(summary, 'All 3 agents are already up to date.')
  // Lo que se arregla es exactamente esto: antes decía "0 de 3".
  assert.ok(!/\b0\b/.test(summary ?? ''), `un cero en una flota sin problemas: ${summary}`)
})

test('#2494 una unidad que nunca reportó dice por qué se quedó fuera', () => {
  const mute = summarizeUpgradeAll(result([{ slug: 'mudo', status: 'not_connected' }]), t)
  const fine = summarizeUpgradeAll(result([{ slug: 'aldia', status: 'up_to_date' }]), t)
  assert.equal(mute, 'Update sent to 0 of 1 agent, 1 skipped: it has never reported in')
  // El defecto medido en el servidor era que estas dos frases eran idénticas:
  // el mismo "0 de 1" para "no había nada que hacer" y para "tu única unidad
  // se ha quedado fuera".
  assert.notEqual(mute, fine)
})

test('#2494 cada desenlace que se queda fuera aporta su cláusula', () => {
  const summary = summarizeUpgradeAll(result([
    { slug: 'a', status: 'sent' },
    { slug: 'b', status: 'queued' },
    { slug: 'c', status: 'insecure_transport' },
    { slug: 'd', status: 'not_openwrt' },
    { slug: 'e', status: 'not_connected' },
    { slug: 'f', status: 'reinstalled' },
    { slug: 'g', status: 'reinstall_failed' },
  ], 1), t)
  for (const fragment of [
    'Update sent to 1 of 7 agents',
    '1 reinstalled over SSH',
    '1 failed over SSH',
    '1 queued until it connects',
    '1 skipped: it has never reported in',
    '1 refused for still being on HTTP',
    '1 external, no action',
  ]) {
    assert.ok(summary?.includes(fragment), `falta "${fragment}" en: ${summary}`)
  }
})

test('#2494 un desenlace desconocido devuelve el texto del servidor', () => {
  // Un servidor más nuevo que este panel: un recuento que ignora unidades es
  // justo el defecto que esto viene a arreglar, así que aquí no se resume.
  const summary = summarizeUpgradeAll(result([
    { slug: 'a', status: 'sent' },
    { slug: 'b', status: 'teletransportado' },
  ], 1), t)
  assert.equal(summary, null)
  assert.equal(countUpgradeAll([{ slug: 'b', status: 'teletransportado' }]).unknown, 1)
})

test('#2494 el resumen está traducido en los cuatro catálogos', async () => {
  // La frase del servidor viene en castellano y el panel arranca en inglés,
  // así que una clave sin traducir devuelve la del idioma de respaldo y el
  // operador vuelve a leer algo que no es su idioma.
  const agents = [
    { slug: 'a', status: 'sent' },
    { slug: 'b', status: 'not_connected' },
    { slug: 'c', status: 'queued' },
    { slug: 'd', status: 'insecure_transport' },
  ]
  const seen = new Map<string, string>()
  for (const lang of LANGS) {
    await i18n.changeLanguage(lang)
    const summary = summarizeUpgradeAll(result(agents, 1), t)
    assert.ok(summary && summary.length > 0, `${lang}: sin resumen`)
    assert.ok(!summary.includes('routers.upgradeAll'), `${lang}: clave cruda en ${summary}`)
    for (const [other, text] of seen) {
      assert.notEqual(summary, text, `${lang} y ${other} dan la misma frase: no está traducida`)
    }
    seen.set(lang, summary)
  }
  await i18n.changeLanguage('en')
})
