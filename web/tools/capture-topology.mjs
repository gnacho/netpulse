// Captura el mapa de topología REAL de la app para la landing (issue #2460).
//
//   node tools/capture-topology.mjs [--url http://localhost:5173]
//
// Por qué existe: la landing llevaba su PROPIA copia de `buildTopologyModel`
// dentro de `src/app.ts`, buildless a propósito, y nada avisaba cuando la copia
// y el producto dejaban de coincidir. Ya habían dejado de coincidir: el módem
// como nodo real (#2440), el orden de peers urgentes y caídos, y la etiqueta de
// túnel (#2439) estaban en el producto y no en la copia, así que la página que
// vende el mapa enseñaba un mapa que el producto ya no dibuja.
//
// Lo que sale de aquí es el mapa de verdad: el script abre la app en modo demo
// y pulsa su propio botón de exportar, el de #2345, así que el dibujo lo genera
// el mismo código que usa cualquiera desde la aplicación. No queda una segunda
// implementación que mantener y la deriva deja de ser posible.
//
// Dos decisiones medidas:
//
//   - WebP y no el SVG que el botón descarga. El SVG autocontenido pesa 503 KB
//     porque el export inlinea los estilos calculados en cada elemento, y el
//     servidor de la landing NO comprime (medido: `app.js` viaja con
//     content-length 102284 y sin content-encoding). Un megabyte en la portada
//     para dos mapas no sale a cuenta; en WebP son decenas de KB, igual que las
//     otras 33 capturas de assets/.
//   - La conversión la hace el propio Chromium (canvas.toBlob con image/webp),
//     no ImageMagick ni cwebp. Así el script no añade ningún requisito al que
//     solo quiera regenerar las imágenes.
//
// Por qué vive en web/ y no junto a scripts/release_media.py: el Playwright del
// tool de uv pide un Chromium que este equipo no tiene, mientras que la landing
// ya trae su propio Playwright fijado en package.json. Un script más en web/ no
// añade dependencias; uno en scripts/ sí.
import { chromium } from 'playwright'
import { mkdir, writeFile, stat } from 'node:fs/promises'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const HERE = dirname(fileURLToPath(import.meta.url))
const OUT_DIR = join(HERE, '..', 'assets')

// Los dos temas que la landing ya conmuta para el resto de capturas. No hay
// variante por idioma: lo único con texto son los nombres de los equipos de la
// demo, que son los mismos en todos los idiomas.
const THEMES = ['light', 'dark']

// x2 como el resto de capturas (son @2x para pantallas densas; la landing las
// sirve a la mitad).
const SCALE = 2

// Margen alrededor del contenido al reencuadrar, en unidades del viewBox.
const PAD = 24

// Una imagen pequeña es un mapa vacío: la demo no cargó. Mejor fallar que
// publicar un recuadro en blanco en la portada.
const MIN_BYTES = 10000

function arg(name, fallback) {
  const i = process.argv.indexOf(`--${name}`)
  return i >= 0 && process.argv[i + 1] ? process.argv[i + 1] : fallback
}

const BASE = arg('url', 'http://localhost:5173').replace(/\/$/, '')

/** Lee el fichero que el navegador acaba de descargar, sin tocar el disco. */
async function downloadText(download) {
  const stream = await download.createReadStream()
  const chunks = []
  for await (const chunk of stream) chunks.push(chunk)
  return Buffer.concat(chunks).toString('utf8')
}

const browser = await chromium.launch()
const problems = []
await mkdir(OUT_DIR, { recursive: true })

for (const theme of THEMES) {
  const ctx = await browser.newContext({
    viewport: { width: 1600, height: 1000 },
    deviceScaleFactor: 2,
    acceptDownloads: true,
  })
  const page = await ctx.newPage()
  await page.goto(`${BASE}/login`)
  // El idioma se fija a inglés para que el diálogo de exportar tenga los
  // rótulos que este script busca, pase lo que pase con el idioma del
  // navegador de quien lo ejecute.
  await page.evaluate((mode) => {
    sessionStorage.setItem('netpulse-demo', '1')
    localStorage.setItem('netpulse-theme-mode', JSON.stringify(mode))
    localStorage.setItem('i18nextLng', 'en')
  }, theme)
  await page.goto(`${BASE}/topology`)
  // El mapa, no la página: un enlace ya dibujado dentro del SVG. `attached` y
  // no `visible` porque el primer enlace (internet hacia el gateway) es una
  // línea vertical, su bounding box mide 0 de ancho y Playwright lo da por
  // invisible aunque esté pintado en pantalla.
  await page.waitForSelector("svg path[id^='topo-link-']", { state: 'attached', timeout: 60000 })
  // Las animaciones de entrada son de framer-motion y el export clona el DOM
  // tal y como esté: sin esta espera el mapa sale con los nodos a mitad de
  // camino y los trazos recortados.
  await page.waitForTimeout(3500)

  await page.getByRole('button', { name: 'Export' }).first().click()
  const [download] = await Promise.all([
    page.waitForEvent('download'),
    page.getByRole('button', { name: 'Download SVG' }).click(),
  ])
  let svgText = await downloadText(download)

  // Reencuadre al contenido. El export fija `viewBox="0 0 1000 850"` para dar
  // "el lienzo completo", pero con los datos de la demo el dibujo se sale de
  // ese lienzo: medido, la caja del contenido es x 55..1051, y -30..750, así
  // que un switch de la derecha y la fila de peers de arriba salen cortados,
  // y abajo sobran 100 unidades en blanco. Es un defecto del mapa, no de esta
  // captura (issue aparte), pero la portada no puede enseñar un nodo partido:
  // aquí se reencuadra a lo que realmente hay dibujado. Se enseña más, nunca
  // menos, y el dibujo es byte a byte el del producto.
  const box = await page.evaluate((pad) => {
    const svg = document.querySelector("svg:has(path[id^='topo-link-'])")
    const bb = svg.getBBox()
    return {
      x: Math.floor(bb.x - pad),
      y: Math.floor(bb.y - pad),
      w: Math.ceil(bb.width + pad * 2),
      h: Math.ceil(bb.height + pad * 2),
    }
  }, PAD)
  svgText = svgText
    .replace('viewBox="0 0 1000 850"', `viewBox="${box.x} ${box.y} ${box.w} ${box.h}"`)
    .replace('width="1000"', `width="${box.w}"`)
    .replace('height="850"', `height="${box.h}"`)
  if (!svgText.includes(`viewBox="${box.x} ${box.y}`)) {
    problems.push(`${theme}: el SVG exportado ya no trae viewBox="0 0 1000 850"`)
    await ctx.close()
    continue
  }

  // La conversión va en una pestaña en blanco: la app tiene CSP y ahí las URL
  // de blob para imágenes no están permitidas.
  const blank = await ctx.newPage()
  await blank.goto('about:blank')
  const dataUrl = await blank.evaluate(
    async ({ svg, w, h, scale }) => {
      const url = URL.createObjectURL(new Blob([svg], { type: 'image/svg+xml;charset=utf-8' }))
      try {
        const img = new Image()
        await new Promise((resolve, reject) => {
          img.onload = resolve
          img.onerror = () => reject(new Error('el navegador no pudo dibujar el SVG'))
          img.src = url
        })
        const canvas = document.createElement('canvas')
        canvas.width = w * scale
        canvas.height = h * scale
        const cx = canvas.getContext('2d')
        cx.drawImage(img, 0, 0, canvas.width, canvas.height)
        return canvas.toDataURL('image/webp', 0.86)
      } finally {
        URL.revokeObjectURL(url)
      }
    },
    { svg: svgText, w: box.w, h: box.h, scale: SCALE },
  )
  await blank.close()

  if (!dataUrl.startsWith('data:image/webp')) {
    problems.push(`${theme}: el navegador no devolvió WebP`)
    await ctx.close()
    continue
  }
  const out = join(OUT_DIR, `topology-${theme}.webp`)
  await writeFile(out, Buffer.from(dataUrl.split(',')[1], 'base64'))
  const { size } = await stat(out)
  console.log(`  ${theme} -> assets/topology-${theme}.webp (${size} bytes, ${box.w * SCALE}x${box.h * SCALE})`)
  if (size < MIN_BYTES) problems.push(`${theme}: solo ${size} bytes`)
  await ctx.close()
}

await browser.close()
if (problems.length > 0) {
  console.error(`FALLO: ${problems.join('; ')}`)
  process.exit(2)
}
