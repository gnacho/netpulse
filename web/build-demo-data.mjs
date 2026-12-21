// build-demo-data.mjs - escribe en el fuente de la landing los números de la
// demo, leyéndolos del canon de la app.
//
// Por qué existe (#2476): estaban pegados a mano con un comentario que decía de
// dónde venían, y nada los ataba a `app/src/data/demo-canon.json`, que se
// genera desde Go. Derivaron: #2472 dio un segundo sitio a la flota y la
// landing se quedó enseñando cuatro routers y 65 dispositivos mientras la demo
// enlazada desde la propia página enseñaba cinco y 68. El criterio ya estaba
// escrito en el HTML, en el comentario del stage de la topología: aquí se
// enseña el producto, no una reimplementación que se queda atrás.
//
// Toca dos ficheros, porque la copia estaba en dos sitios:
//
//   src/app.ts   los datos que pintan las tarjetas de la maqueta.
//   src/i18n.ts  los recuentos que la prosa cita en los diez idiomas, que ahora
//                se escriben como {devices} y {routers} y los sustituye t().
//
// Se escribe DENTRO de esos ficheros, entre marcadores, en vez de en uno
// aparte, porque la landing carga scripts clásicos (sin módulos): un fichero
// más significaría otro <script> en cada HTML prerenderizado y otra entrada que
// cuadrar en la CSP, a cambio de nada.
//
// DEMO_TRAFFIC no entra: sus series por rango no están en el canon, vienen del
// mock del front, así que sigue escrito a mano y fuera del bloque.
//
// Uso (desde web/):  node build-demo-data.mjs          escribe
//                    node build-demo-data.mjs --check  falla si está obsoleto
import { readFile, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const WEB = path.dirname(fileURLToPath(import.meta.url))
const ROOT = path.dirname(WEB)
const CANON = path.join(ROOT, 'app', 'src', 'data', 'demo-canon.json')

const BEGIN = '/* === generado por build-demo-data.mjs desde app/src/data/demo-canon.json === */'
const END = '/* === fin del bloque generado === */'
const AVISO = [
  '// No editar a mano: `node build-demo-data.mjs` lo reescribe y el CI comprueba',
  '// que sigue coincidiendo con el canon.',
]

// Solo los campos que la landing pinta. Un volcado entero metería 60 KB de
// datos muertos en el fichero que descarga cada visitante.
const CAMPOS_WAN = ['downMbps', 'upMbps', 'latencyMs', 'lossPct', 'peakTodayMbps', 'avgDownMbps', 'total24h']
const CAMPOS_ADGUARD = ['blockedPct', 'blocked24h', 'queries24h', 'trackersBlocked', 'dnsLatencyMs', 'clientsUsing', 'topBlocked']
const CAMPOS_ROUTER = ['id', 'name', 'model', 'roleBadge', 'status', 'health', 'cpu', 'ram', 'temp', 'uptime', 'clients', 'sparkline']

const toma = (obj, campos) => {
  const out = {}
  for (const k of campos) if (obj[k] !== undefined) out[k] = obj[k]
  return out
}

const canon = JSON.parse(await readFile(CANON, 'utf8'))

const bloqueApp = [
  BEGIN,
  ...AVISO,
  `const DEMO_HEALTH = ${canon.health.score}`,
  `const DEMO_DEVICES = ${canon.deviceTotals.total}`,
  `const DEMO_WAN = ${JSON.stringify(toma(canon.wan, CAMPOS_WAN))}`,
  `const DEMO_ADGUARD = ${JSON.stringify(toma(canon.adguard, CAMPOS_ADGUARD))}`,
  'const DEMO_ROUTERS = [',
  ...canon.routers.map((r) => `  ${JSON.stringify(toma(r, CAMPOS_ROUTER))},`),
  ']',
  END,
].join('\n')

// Los mismos recuentos que cita la prosa. `devices` es el total de la flota,
// que es lo que dice "una red de muestra de N dispositivos".
const bloqueI18n = [
  BEGIN,
  ...AVISO,
  'const CANON = {',
  `  devices: ${canon.deviceTotals.total},`,
  `  routers: ${canon.routers.length},`,
  `  plan: ${JSON.stringify(canon.wan.plan)},`,
  '}',
  END,
].join('\n')

/** Sustituye el bloque entre marcadores; devuelve el texto nuevo. */
function sustituye(texto, bloque, rel) {
  const i = texto.indexOf(BEGIN)
  const j = texto.indexOf(END)
  if (i === -1 || j === -1) {
    console.error(`marcadores no encontrados en ${rel}`)
    process.exit(1)
  }
  return texto.slice(0, i) + bloque + texto.slice(j + END.length)
}

const objetivos = [
  { rel: 'src/app.ts', bloque: bloqueApp },
  { rel: 'src/i18n.ts', bloque: bloqueI18n },
]

const comprobar = process.argv.includes('--check')
let obsoleto = false

for (const o of objetivos) {
  const abs = path.join(WEB, o.rel)
  const antes = await readFile(abs, 'utf8')
  const despues = sustituye(antes, o.bloque, o.rel)
  if (comprobar) {
    if (despues !== antes) {
      console.error(`${o.rel}: desactualizado respecto al canon`)
      obsoleto = true
    }
  } else if (despues !== antes) {
    await writeFile(abs, despues)
    console.log(`${o.rel}: reescrito`)
  } else {
    console.log(`${o.rel}: sin cambios`)
  }
}

// El número de la flota no puede aparecer suelto en la prosa: si alguien lo
// teclea en vez de usar {devices}, se queda atrás en cuanto cambie el canon,
// que es exactamente cómo la landing acabó diciendo 65 contra los 68 de la
// demo que ella misma enlaza. Diez idiomas: nadie va a repasarlos a mano.
const i18n = await readFile(path.join(WEB, 'src', 'i18n.ts'), 'utf8')
const prosa = i18n.slice(i18n.indexOf(END) + END.length)
for (const [nombre, valor] of [['devices', canon.deviceTotals.total], ['routers', canon.routers.length]]) {
  // `routers` es un dígito y aparece en mil sitios legítimos (medidas, colores);
  // solo el total de dispositivos se puede buscar como literal sin ruido.
  if (nombre !== 'devices') continue
  const suelto = new RegExp(`(^|[^0-9.,])${valor}([^0-9.,%]|$)`, 'm')
  if (suelto.test(prosa)) {
    console.error(`src/i18n.ts: el total de la flota (${valor}) aparece como literal en la prosa; usar {${nombre}}`)
    obsoleto = true
  }
}

// Y al revés: las claves que hablan del tamaño de la flota tienen que llevar el
// hueco. Sin esto, borrar {devices} pasaba el control: la frase se quedaba sin
// número y nadie se enteraba. Diez idiomas por clave, uno por cada traducción.
const IDIOMAS = 10
const HOJAS_CON_FLOTA = ['f7p', 'a6', 'demoP', 'demoL1']
const reClave = new RegExp(`(^|[{,\\s])"?(${HOJAS_CON_FLOTA.join('|')})"?\\s*:\\s*(['"])((?:\\\\.|(?!\\3).)*)\\3`, 'g')
const vistas = Object.fromEntries(HOJAS_CON_FLOTA.map((h) => [h, 0]))
for (const m of prosa.matchAll(reClave)) {
  vistas[m[2]] += 1
  if (!m[4].includes('{devices}')) {
    console.error(`src/i18n.ts: ${m[2]} habla de la flota sin {devices}: ${m[4].slice(0, 60)}`)
    obsoleto = true
  }
}
for (const [hoja, n] of Object.entries(vistas)) {
  if (n !== IDIOMAS) {
    console.error(`src/i18n.ts: ${hoja} aparece ${n} veces y los idiomas son ${IDIOMAS}`)
    obsoleto = true
  }
}

// Los HTML llevan el texto en castellano de cada clave como respaldo: es lo que
// ve quien llega antes de que corra el JS, y lo que leen los buscadores en la
// raíz. Las cuatro claves que citan el tamaño de la flota tienen que decir el
// número del canon, porque ahí el respaldo no puede llevar {devices}.
const CLAVES_CON_FLOTA = ['features.f7p', 'faq.a6', 'featuresPage.demoP', 'featuresPage.demoL1']
const HTMLS = ['index.html', 'features.html']
const flota = String(canon.deviceTotals.total)
for (const f of HTMLS) {
  const html = await readFile(path.join(WEB, f), 'utf8')
  for (const clave of CLAVES_CON_FLOTA) {
    const re = new RegExp(`data-i18n="${clave.replace('.', '\\.')}"[^>]*>([^<]*)<`)
    const m = html.match(re)
    if (!m) continue
    if (!m[1].includes(flota)) {
      console.error(`${f}: el respaldo de ${clave} no cita los ${flota} dispositivos del canon`)
      obsoleto = true
    }
  }
}

if (comprobar) {
  if (obsoleto) {
    console.error('regenerar con: cd web && node build-demo-data.mjs')
    process.exit(1)
  }
  console.log(`demo-data: al día (${canon.routers.length} routers, ${canon.deviceTotals.total} dispositivos)`)
} else if (obsoleto) {
  process.exit(1)
}
