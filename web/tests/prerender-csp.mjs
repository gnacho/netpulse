import assert from 'node:assert/strict'
import http from 'node:http'
import { readFile, readdir, stat } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { chromium } from 'playwright'

const web = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const expectedH1 = {
  es: 'Tus equipos de red, en una sola vista',
  en: 'Your network devices, in one view',
  zh: '在一个视图中查看你的网络设备',
  ar: 'أجهزة شبكتك في عرض واحد',
  hi: 'आपके नेटवर्क डिवाइस, एक ही व्यू में',
  pt: 'Os seus equipamentos de rede numa só vista',
  fr: 'Vos équipements réseau dans une seule vue',
  ja: 'ネットワーク機器を一つのビューに',
  ru: 'Все сетевые устройства в одном окне',
  de: 'Deine Netzwerkgeräte in einer Ansicht',
}
const mime = {
  '.html': 'text/html; charset=utf-8',
  '.css': 'text/css',
  '.js': 'text/javascript',
  '.png': 'image/png',
  '.webp': 'image/webp',
  '.svg': 'image/svg+xml',
  '.woff2': 'font/woff2',
  '.json': 'application/json',
}

const server = http.createServer(async (req, res) => {
  try {
    let pathname = decodeURIComponent(new URL(req.url, 'http://local').pathname)
    let root = web
    const localized = pathname.match(/^\/(es|en|zh|ar|hi|pt|fr|ja|ru|de)(?:\/(.*))?$/)
    if (localized) {
      root = path.join(web, 'langs', localized[1])
      pathname = `/${localized[2] || ''}`
    }
    if (pathname === '/') pathname = '/index.html'
    else if (pathname.endsWith('/')) pathname += 'index.html'
    else if (!path.extname(pathname)) pathname += '.html'
    const file = path.resolve(root, `.${pathname}`)
    if (!file.startsWith(`${path.resolve(root)}${path.sep}`)) throw new Error('unsafe path')
    const body = await readFile(file)
    res.writeHead(200, {
      'content-type': mime[path.extname(file)] || 'application/octet-stream',
      'content-security-policy': "default-src 'self'; script-src 'self' https://stats.netpulse.cloudless.club https://stat.domatix.com; style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; font-src 'self'; connect-src 'self' https://api.github.com",
    })
    res.end(body)
  } catch {
    res.writeHead(404)
    res.end('not found')
  }
})

await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
const base = `http://127.0.0.1:${server.address().port}`
const browser = await chromium.launch({ headless: true })

function watchErrors(page) {
  const errors = []
  page.on('pageerror', error => errors.push(`pageerror: ${error.message}`))
  page.on('console', message => {
    const text = message.text()
    const mockedAnalyticsIntegrity = text.includes('integrity') &&
      (text.includes('stat.domatix.com') || text.includes('stats.netpulse.cloudless.club'))
    if (message.type() === 'error' && !mockedAnalyticsIntegrity) errors.push(`console: ${text}`)
  })
  return errors
}

/**
 * Todo asset local referenciado por una página existe en disco.
 *
 * Hasta #2460 nadie lo comprobaba: una imagen que falta no rompe ningún test,
 * solo deja un hueco en la página. Y ahora la portada enseña una captura del
 * mapa que se regenera a mano con `npm run capture:topology`, así que un día
 * alguien borrará el fichero o le cambiará el nombre y la página quedará coja
 * en los diez idiomas a la vez.
 */
async function assertLocalAssetsExist() {
  const paginas = []
  async function recorrer(dir) {
    for (const entrada of await readdir(dir, { withFileTypes: true })) {
      if (entrada.name === 'node_modules' || entrada.name.startsWith('.')) continue
      const ruta = path.join(dir, entrada.name)
      if (entrada.isDirectory()) await recorrer(ruta)
      else if (entrada.name.endsWith('.html')) paginas.push({ file: ruta, dir })
    }
  }
  await recorrer(web)
  assert.ok(paginas.length >= 40, `se esperaban las páginas prerenderizadas, hay ${paginas.length}`)

  const faltan = []
  let comprobados = 0
  for (const pagina of paginas) {
    const html = await readFile(pagina.file, 'utf8')
    for (const [, ref] of html.matchAll(/(?:src|href)="([^"]+)"/g)) {
      if (/^(?:https?:|data:|mailto:|#|\/\/)/.test(ref)) continue
      const ext = path.extname(ref.split('?')[0])
      if (!ext || ext === '.html') continue // las rutas limpias las cubren los 404 del servidor
      const limpio = ref.split('?')[0].split('#')[0]
      // El prerender reescribe los src relativos a absolutos desde la raíz del
      // sitio; los href de las plantillas sin procesar siguen siendo relativos.
      const destino = limpio.startsWith('/')
        ? path.join(web, limpio.slice(1))
        : path.join(pagina.dir, limpio)
      comprobados++
      try {
        await stat(destino)
      } catch {
        // Las capturas de las notas de versión viven en docs/releases/ y
        // build-changelog.mjs las copia a web/assets/releases/, que está en
        // .gitignore por el peso de los GIF. Ese copiado no forma parte de
        // `npm run build`, así que en CI el directorio no existe: lo que se
        // comprueba entonces es la fuente versionada, que es lo que de verdad
        // importa (un nombre mal escrito falla igual).
        const enDocs = ref.startsWith('/assets/releases/')
          ? path.join(web, '..', 'docs', 'releases', limpio.slice('/assets/releases/'.length))
          : null
        if (enDocs) {
          try {
            await stat(enDocs)
            continue
          } catch { /* tampoco está en docs: es un fallo de verdad */ }
        }
        faltan.push(`${path.relative(web, pagina.file)} -> ${ref}`)
      }
    }
  }
  assert.deepEqual(faltan, [], 'assets referenciados que no existen en disco')
  assert.ok(comprobados >= 200, `se comprobaron solo ${comprobados} referencias`)
  return comprobados
}

async function assertNoInlineScripts(page) {
  const count = await page.locator('script:not([src]):not([type="application/ld+json"])').count()
  assert.equal(count, 0, 'the prerender must not depend on executable inline scripts')
}

try {
  // Lo primero: es barato, no necesita navegador y su error dice el fichero
  // exacto que falta, en vez de un timeout esperando a que una imagen cargue.
  const comprobados = await assertLocalAssetsExist()
  const descriptions = new Set()
  for (const lang of Object.keys(expectedH1)) {
    const html = await readFile(path.join(web, 'langs', lang, 'index.html'), 'utf8')
    descriptions.add(html.match(/<meta name="description" content="([^"]*)"/)?.[1])
  }
  assert.equal(descriptions.size, 10, 'each language needs its own home page description')
  console.log(`OK: ${comprobados} local asset references exist on disk`)

  const context = await browser.newContext({ locale: 'es-ES' })
  await context.addInitScript(() => localStorage.setItem('netpulse-web-lang', 'es'))
  await context.route('https://stat.domatix.com/**', route => route.fulfill({ status: 200, contentType: 'text/javascript', body: '' }))
  await context.route('https://stats.netpulse.cloudless.club/**', route => route.fulfill({ status: 200, contentType: 'text/javascript', body: '' }))
  await context.route('https://api.github.com/**', route => route.fulfill({ status: 200, contentType: 'application/json', body: '{}' }))

  for (const [lang, h1] of Object.entries(expectedH1)) {
    const page = await context.newPage()
    const errors = watchErrors(page)
    const response = await page.goto(`${base}/${lang}/integrations/`, { waitUntil: 'networkidle' })
    assert.equal(response.status(), 200)
    assert.equal(await page.locator('html').getAttribute('lang'), lang)
    assert.equal((await page.locator('h1').innerText()).trim(), h1)
    assert.equal(await page.locator('#hardware tbody tr').count(), 7)
    assert.equal(
      await page.locator('#hardware tbody th', { hasText: 'OPNsense' }).count(),
      1,
      `${lang}: the hardware table must list OPNsense`,
    )
    assert.equal(
      await page.locator('#routers .card.feature h3', { hasText: 'OPNsense' }).count(),
      1,
      `${lang}: the external agents must include OPNsense`,
    )
    await assertNoInlineScripts(page)
    assert.deepEqual(errors, [], `${lang}: browser errors`)
    await page.close()
  }

  const page = await context.newPage()
  const errors = watchErrors(page)
  await page.goto(`${base}/en/integrations/`, { waitUntil: 'networkidle' })
  await page.locator('#langSelect').selectOption('de')
  await page.waitForURL('**/de/integrations/')
  await page.waitForLoadState('networkidle')
  assert.equal(await page.locator('html').getAttribute('lang'), 'de')
  assert.equal((await page.locator('h1').innerText()).trim(), expectedH1.de)
  await assertNoInlineScripts(page)
  assert.deepEqual(errors, [], 'language selector: browser errors')
  await page.close()

  // #2460: la portada enseña el mapa exportado de la propia app. Que el
  // fichero exista lo cubre assertLocalAssetsExist; aquí se comprueba que el
  // navegador lo decodifica (un WebP truncado existe y no se ve) y que el
  // conmutador de tema pide la variante correcta.
  const mapa = await context.newPage()
  const mapaErrors = watchErrors(mapa)
  await mapa.goto(`${base}/es/`, { waitUntil: 'networkidle' })
  await mapa.locator('.tstep[data-stage="2"]').scrollIntoViewIfNeeded()
  await mapa.waitForFunction(() => {
    const img = document.getElementById('topoShot')
    return img instanceof HTMLImageElement && img.complete && img.naturalWidth > 0
  }, null, { timeout: 15000 })
  const mapaInfo = await mapa.evaluate(() => {
    const img = document.getElementById('topoShot')
    return { src: img.getAttribute('src'), alt: img.alt, ancho: img.naturalWidth }
  })
  assert.match(mapaInfo.src, /topology-dark\.webp$/, 'el tema oscuro es el de partida')
  assert.ok(mapaInfo.alt.length > 20, `el mapa necesita texto alternativo traducido, hay "${mapaInfo.alt}"`)
  assert.ok(mapaInfo.ancho >= 1000, `la captura debería ser @2x, mide ${mapaInfo.ancho}`)
  await mapa.evaluate(() => document.querySelector('#themeSeg button[data-mode="light"]').click())
  await mapa.waitForFunction(() => document.getElementById('topoShot').getAttribute('src').includes('light'), null, { timeout: 5000 })
  assert.deepEqual(mapaErrors, [], 'mapa de la portada: browser errors')
  await mapa.close()

  // #2476: la maqueta de la portada enseña números de la demo. Estaban pegados
  // a mano y derivaron; ahora salen del canon, y esto comprueba lo que el
  // visitante lee de verdad, no lo que dice el fichero generado. De paso cubre
  // el fallo que destapó la quinta unidad: el canon dice "online" y la tarjeta
  // comparaba con "ok", así que los routers en pie salían rotulados AVISO.
  const canon = JSON.parse(await readFile(path.join(web, '..', 'app', 'src', 'data', 'demo-canon.json'), 'utf8'))
  const flota = await context.newPage()
  const flotaErrors = watchErrors(flota)
  await flota.goto(`${base}/es/`, { waitUntil: 'networkidle' })
  await flota.locator('.tstep[data-stage="3"]').scrollIntoViewIfNeeded()
  await flota.waitForFunction((n) => document.querySelectorAll('#routerGrid .rcard').length === n, canon.routers.length, { timeout: 15000 })
  const tarjetas = await flota.evaluate(() =>
    [...document.querySelectorAll('#routerGrid .rcard')].map((c) => ({
      nombre: c.querySelector('.name').textContent.trim(),
      pill: c.querySelector('.statuspill').textContent.trim(),
      clase: c.querySelector('.statuspill').className,
    })),
  )
  for (const [i, r] of canon.routers.entries()) {
    const esAviso = r.status === 'warn'
    assert.equal(
      tarjetas[i].clase.includes('warn'),
      esAviso,
      `${r.name} está "${r.status}" en el canon y la tarjeta dice "${tarjetas[i].pill}"`,
    )
    assert.equal(tarjetas[i].pill, esAviso ? 'Aviso' : 'En línea', `${r.name}: rótulo de estado`)
  }
  const flotaTexto = await flota.evaluate(() => ({
    devs: document.querySelector('#heroStrip [data-canon="devices"]').textContent.trim(),
    pie: document.getElementById('footDemo').textContent,
    demo: document.querySelector('[data-i18n="features.f7p"]').textContent,
  }))
  const total = String(canon.deviceTotals.total)
  assert.equal(flotaTexto.devs, total, 'el contador de la cabecera cuenta la flota del canon')
  assert.ok(flotaTexto.pie.includes(`${total} devs`), `el pie cita la flota: "${flotaTexto.pie}"`)
  assert.ok(flotaTexto.demo.includes(total), `la frase del modo demo cita la flota: "${flotaTexto.demo}"`)
  assert.deepEqual(flotaErrors, [], 'maqueta de la flota: browser errors')
  await flota.close()
  console.log(`OK: la maqueta de la portada enseña los ${canon.routers.length} routers y los ${total} clientes del canon`)

  const source = await context.newPage()
  const sourceErrors = watchErrors(source)
  await source.goto(`${base}/integrations`, { waitUntil: 'networkidle' })
  await source.locator('#langSelect').selectOption('en')
  assert.equal(new URL(source.url()).pathname, '/integrations')
  assert.equal((await source.locator('h1').innerText()).trim(), expectedH1.en)
  assert.deepEqual(sourceErrors, [], 'source page: browser errors')
  await source.close()
  await context.close()

  console.log('OK: 10 localized routes, clean-URL language selection, source-page selection and the exported topology map under CSP')
} finally {
  await browser.close()
  server.close()
}
