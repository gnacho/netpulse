import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'

delete (globalThis as Record<string, unknown>).localStorage
const { default: i18n } = await import('../i18n')
const { apiErrorText, readApiError } = await import('./apiError-i18n')

const CATALOG_DIR = new URL('../../public/locales/', import.meta.url)
const catalogo = (lang: string) =>
  JSON.parse(readFileSync(new URL(`${lang}/translation.json`, CATALOG_DIR), 'utf8'))
const LANGS = readdirSync(CATALOG_DIR).filter((d) => !d.startsWith('.'))
for (const lang of LANGS) {
  i18n.addResourceBundle(lang, 'translation', catalogo(lang), true, true)
}
await i18n.changeLanguage('en')
const t = i18n.t.bind(i18n) as unknown as Parameters<typeof apiErrorText>[1]
const NS = 'orchestration.errors'

/** La respuesta que de verdad devuelve `writeError`. */
const envelopeResponse = (code: string, message: string, status = 409) =>
  new Response(JSON.stringify({ error: code, message }), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

test('#2465 el JSON crudo deja de llegar a la pantalla', async () => {
  // El caso del informe, con su mensaje literal.
  const res = envelopeResponse(
    'insecure_agent_transport',
    'el agente sigue en HTTP; los comandos privilegiados exigen HTTPS')
  const text = apiErrorText(await readApiError(res), t, NS, res)
  assert.ok(!text.includes('{'), `sigue habiendo JSON: ${text}`)
  assert.ok(!text.includes('insecure_agent_transport'), `el código llega al operador: ${text}`)
  assert.ok(!text.startsWith('Error:'), `sigue envuelto en Error: ${text}`)
  assert.equal(
    text,
    'The agent is connected, but the panel is served over HTTP and privileged commands require HTTPS.')
})

test('#2465 los seis desenlaces de aplicar tienen frase propia', async () => {
  const codes = ['agent_not_connected', 'insecure_agent_transport', 'no_agent_hub',
                 'not_found', 'plan_not_pending', 'plan_error']
  const seen = new Set<string>()
  for (const code of codes) {
    const res = envelopeResponse(code, 'prosa castellana del servidor')
    const text = apiErrorText(await readApiError(res), t, NS, res)
    assert.notEqual(text, 'prosa castellana del servidor', `${code} cae al mensaje del servidor`)
    assert.ok(!text.includes(NS), `${code} enseña la clave cruda: ${text}`)
    assert.ok(!seen.has(text), `${code} repite la frase de otro código: ${text}`)
    seen.add(text)
  }
})

test('#2465 un código con detalle variable conserva el mensaje del servidor', async () => {
  // `probe_failed` lleva el error de SSH DENTRO del mensaje y `module_error` el
  // del módulo: cambiarlos por una frase enlatada escondería lo único que
  // sirve para diagnosticar.
  const detail = 'No se pudo sondear el router por SSH: dial tcp 192.168.1.1:22: i/o timeout'
  const res = envelopeResponse('probe_failed', detail, 503)
  assert.equal(apiErrorText(await readApiError(res), t, NS, res), detail)
})

test('#2465 un cuerpo que no es JSON se enseña tal cual', async () => {
  // Un 502 de un proxy no trae sobre; inventarse una frase sería peor.
  const res = new Response('<html>502 Bad Gateway</html>', { status: 502, statusText: 'Bad Gateway' })
  const envelope = await readApiError(res)
  assert.equal(envelope.code, '')
  assert.equal(apiErrorText(envelope, t, NS, res), '<html>502 Bad Gateway</html>')
})

test('#2465 un cuerpo vacío cae al statusText', async () => {
  const res = new Response('', { status: 503, statusText: 'Service Unavailable' })
  assert.equal(apiErrorText(await readApiError(res), t, NS, res), 'Service Unavailable')
})

test('#2465 la frase está traducida en los cuatro catálogos', async () => {
  const seen = new Map<string, string>()
  for (const lang of LANGS) {
    await i18n.changeLanguage(lang)
    const res = envelopeResponse('agent_not_connected', 'el agente no está conectado')
    const text = apiErrorText(await readApiError(res), t, NS, res)
    assert.ok(text && !text.includes(NS), `${lang}: ${text}`)
    for (const [other, previous] of seen) {
      assert.notEqual(text, previous, `${lang} y ${other} dan la misma frase: no está traducida`)
    }
    seen.set(lang, text)
  }
  await i18n.changeLanguage('en')
})
