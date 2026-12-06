// build-langs.mjs — genera las rutas prerenderizadas por idioma de la landing
// (issue #842). Carga cada página con el runtime real (Playwright, ?hl=<lang>),
// aplica las traducciones igual que en el navegador, y congela el HTML con
// lang/canonical/hreflang correctos y los enlaces internos reescritos a la
// ruta del idioma. El selector de idioma de las páginas generadas navega a la
// ruta del idioma elegido en vez de recargar con ?hl=.
//
// Uso (desde web/):  npm install && npm run build:langs
// Salida:            web/langs/<lang>/{index,features,home-assistant,integrations}/index.html
// Deploy:            subir web/langs/* a la raíz del docroot (/<lang>/...).
import { chromium } from 'playwright'
import { mkdir, writeFile, readFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const WEB = path.dirname(fileURLToPath(import.meta.url))
const OUT = path.join(WEB, 'langs')
const BASE = 'https://netpulse.cloudless.club'
const LANGS = ['es', 'en', 'zh', 'ar', 'hi', 'pt', 'fr', 'ja', 'ru', 'de']
// Idiomas con página de changelog (#2148). El resto del sitio enlaza a /en/.
const CHANGELOG_LANGS = ['es', 'en', 'zh', 'ru']
// BCP-47 para og:locale de cada idioma prerenderizado.
const OG_LOCALE = {
  es: 'es_ES', en: 'en_US', zh: 'zh_CN', ar: 'ar_SA', hi: 'hi_IN',
  pt: 'pt_PT', fr: 'fr_FR', ja: 'ja_JP', ru: 'ru_RU', de: 'de_DE',
}
// slug = ruta limpia del idioma (con / final); esSlug = ruta raíz en nginx
// (sin / final: /features tiene location exacta propia); outDir = destino.
const PAGES = [
  { file: 'index.html', slug: '', esSlug: '', outDir: '' },
  { file: 'features.html', slug: 'features/', esSlug: 'features', outDir: 'features' },
  { file: 'home-assistant.html', slug: 'home-assistant/', esSlug: 'home-assistant', outDir: 'home-assistant' },
  { file: 'integrations.html', slug: 'integrations/', esSlug: 'integrations', outDir: 'integrations' },
  // Changelog (#2148): solo en los idiomas de la app. El resto del sitio
  // enlaza a /en/changelog/ y el selector cae a la home del idioma elegido.
  { file: 'changelog.html', slug: 'changelog/', esSlug: 'changelog', outDir: 'changelog', langs: ['es', 'en', 'zh', 'ru'] },
]

// URL canónica absoluta de una página de idioma. El español es el x-default:
// vive en la raíz (/) y /es/ canonicaliza a ella para no duplicar contenido.
const urlFor = (lang, slug, esSlug) =>
  lang === 'es' ? `${BASE}/${esSlug}` : `${BASE}/${lang}/${slug}`

// Los src/href relativos (app.js, assets, styles.css, i18n.js) se absolutizan
// a la raíz: en /<lang>/ un "app.js" relativo apuntaría a /<lang>/app.js (404).
function fixAssets(html) {
  return html
    .replace(/src="(?!\/|https?:|data:)([^"]*)"/g, 'src="/$1"')
    .replace(/poster="(?!\/|https?:|data:)([^"]*)"/g, 'poster="/$1"')
    .replace(/href="(?!\/|https?:|data:|#)([^"]*)"/g, 'href="/$1"')
    // El prerender corre en un viewport ancho y el JS deja el video en
    // preload="auto". Se guarda metadata y el runtime lo sube en escritorio.
    .replace(/preload="auto"/g, 'preload="metadata"')
}

// Sustituye el bloque canonical/hreflang por el de la URL limpia del idioma.
function fixHead(html, lang, slug, esSlug, pageLangs = LANGS) {
  const canonical = `<link rel="canonical" href="${urlFor(lang, slug, esSlug)}" />`
  const alternates = [
    ...pageLangs.map(
      (l) => `<link rel="alternate" hreflang="${l}" href="${urlFor(l, slug, esSlug)}" />`,
    ),
    `<link rel="alternate" hreflang="x-default" href="${BASE}/${esSlug}" />`,
  ].join('\n  ')
  const block = new RegExp(
    '<link rel="canonical"[^>]*>\\s*(<link rel="alternate"[^>]*>\\s*)+',
    'g',
  )
  if (!block.test(html)) throw new Error('bloque canonical/hreflang no encontrado')
  html = html.replace(block, `${canonical}\n  ${alternates}\n  `)
  html = html.replace(
    /<meta property="og:url" content="[^"]*"\s*\/?>/,
    `<meta property="og:url" content="${urlFor(lang, slug, esSlug)}" />`,
  )
  html = html.replace(
    /<meta property="og:locale" content="[^"]*"\s*\/?>/,
    `<meta property="og:locale" content="${OG_LOCALE[lang]}" />`,
  )
  return html
}

// Enlaces internos de página apuntan a la ruta del mismo idioma. Solo se
// tocan las tres páginas conocidas; assets, styles.css, i18n.js, og y demás
// quedan en la raíz compartida.
function fixLinks(html, lang) {
  return html
    .replace(/href="\/home-assistant/g, `href="/${lang}/home-assistant`)
    .replace(/href="\/integrations/g, `href="/${lang}/integrations`)
    .replace(/href="\/features/g, `href="/${lang}/features`)
    .replace(/href="\/"\/?/g, `href="/${lang}/"`)
    .replace(/href="\/#how/g, `href="/${lang}/#how`)
    .replace(/href="\/#faq/g, `href="/${lang}/#faq`)
    .replace(/href="\/#free/g, `href="/${lang}/#free`)
    .replace(/href="\/#install/g, `href="/${lang}/#install`)
    .replace(new RegExp(`href="/${lang}/features"`, 'g'), `href="/${lang}/features/"`)
    .replace(new RegExp(`href="/${lang}/integrations"`, 'g'), `href="/${lang}/integrations/"`)
    .replace(new RegExp(`href="/${lang}/home-assistant"`, 'g'), `href="/${lang}/home-assistant/"`)
    // Changelog: solo hay página en los idiomas de la app; el resto enlaza al
    // inglés, que es el idioma en que se escriben las notas.
    .replace(/href="\/changelog/g, `href="/${CHANGELOG_LANGS.includes(lang) ? lang : 'en'}/changelog`)
}

async function main() {
  // CHROMIUM_PATH permite usar el navegador ya instalado en la máquina cuando
  // la caché de Playwright no tiene la build que espera esta versión.
  let written = 0
  const browser = await chromium.launch(
    process.env.CHROMIUM_PATH ? { executablePath: process.env.CHROMIUM_PATH } : {},
  )
  const errors = []
  for (const lang of LANGS) {
    for (const page of PAGES) {
      if (page.langs && !page.langs.includes(lang)) continue
      const ctx = await browser.newContext()
      const pg = await ctx.newPage()
      pg.on('pageerror', (e) => errors.push(`${lang}/${page.file}: ${e}`))
      const fileUrl = `file://${path.join(WEB, page.file)}?hl=${lang}`
      // #1933: 'load' y no 'networkidle'. La página se carga desde file:// y
      // sigue pidiendo fuentes y capturas externas, así que el contador de
      // red puede no llegar a cero dentro del presupuesto y el prerender
      // fallaba al azar con un timeout que no tenía que ver con el cambio.
      // Lo que sí está garantizado es el evento load; los renders dinámicos
      // (ticker, contadores) los cubre la espera de abajo.
      await pg.goto(fileUrl, { waitUntil: 'load' })
      await pg.waitForTimeout(700) // renders dinámicos (ticker, shots, contadores)
      let html = await pg.evaluate(() => '<!DOCTYPE html>\n' + document.documentElement.outerHTML)
      await ctx.close()

      if (!html.includes(`lang="${lang}"`)) {
        throw new Error(`lang attr no aplicado en ${lang}/${page.file}`)
      }
      html = fixHead(html, lang, page.slug, page.esSlug, page.langs)
      html = fixLinks(html, lang)
      html = html.replace(`/${lang}/features#`, `/${lang}/features/#`)
      html = fixAssets(html)
      // El runtime detecta el idioma en la ruta y usa este slug para navegar
      // entre prerenders. Sin scripts inline, compatibles con la CSP de producción.
      html = html.replace('<html ', `<html data-prerender-slug="${page.slug}" `)
      const outDir = path.join(OUT, lang, page.outDir)
      await mkdir(outDir, { recursive: true })
      await writeFile(path.join(outDir, 'index.html'), html)
      written++
      process.stdout.write(`${lang}/${page.file} `)
    }
    process.stdout.write('\n')
  }
  await browser.close()
  if (errors.length) {
    console.error('ERRORES DE PÁGINA:')
    errors.forEach((e) => console.error(' -', e))
    process.exit(1)
  }
  console.log(`OK: ${written} páginas en ${OUT} (${LANGS.length} idiomas)`)
}

main().catch((e) => {
  console.error(e)
  process.exit(1)
})
