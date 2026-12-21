/**
 * NetPulse — exportacion de la topologia a SVG/PNG (#2345).
 *
 * El SVG exportado es autonomo: se clona el SVG en pantalla, se copian los
 * estilos calculados de cada elemento (tema claro/oscuro y colores actuales)
 * y se resuelve el fondo. Antes de serializar se quitan las direcciones MAC e
 * IP (texto, titulos e ids) y los atributos interactivos (data-*, aria-*),
 * de modo que el fichero solo lleva nombres, enlaces, puertos y bandas. El
 * mapa en pantalla no se toca.
 */

import { type Box, fitView } from './model'

const MAC_RE = /\b(?:[0-9A-Fa-f]{2}[:-]){5}[0-9A-Fa-f]{2}\b/g
const IPV4_RE = /\b(?:\d{1,3}\.){3}\d{1,3}\b/g

/** Estilos calculados que hacen falta para que el SVG se vea igual solo. */
const STYLE_PROPS = [
  'fill',
  'fill-opacity',
  'stroke',
  'stroke-width',
  'stroke-dasharray',
  'stroke-dashoffset',
  'stroke-linecap',
  'stroke-linejoin',
  'stroke-opacity',
  'opacity',
  'font-family',
  'font-size',
  'font-weight',
  'letter-spacing',
  'text-anchor',
  'dominant-baseline',
  'paint-order',
  'visibility',
] as const

/** Quita direcciones MAC e IPv4 de un texto y limpia los separadores que
 *  quedan colgando ("IP · lan3" -> "lan3"). */
export function stripAddresses(value: string): string {
  let out = value.replace(MAC_RE, '').replace(IPV4_RE, '')
  out = out.replace(/\(\s*\)/g, '')
  out = out.replace(/\s*·\s*·\s*/g, ' · ')
  out = out.replace(/^\s*·\s*/, '').replace(/\s*·\s*$/, '')
  out = out.replace(/\s{2,}/g, ' ')
  return out.trim()
}

/** Serializa el SVG del mapa como fichero autonomo, sin MAC ni IP. */
export function buildStandaloneSvg(svg: SVGSVGElement): string {
  // Caja del fichero: lo que el mapa dibuja de verdad, no el lienzo declarado
  // (#2469). Se mide sobre el SVG vivo porque solo el navegador sabe lo que
  // ocupan los textos y los iconos; si la medida no esta disponible, fitView
  // devuelve el lienzo y el fichero sale como salia antes.
  let medida: Box | null = null
  try {
    const bb = svg.getBBox()
    medida = { x: bb.x, y: bb.y, w: bb.width, h: bb.height }
  } catch {
    /* sin layout (jsdom, SVG oculto): se exporta el lienzo declarado */
  }
  // Sin suelo: el fichero encuadra lo dibujado, no el lienzo declarado. Una
  // red pequena no tiene por que viajar rodeada de la franja vacia del canvas.
  const caja = fitView(medida, { suelo: false })

  const clone = svg.cloneNode(true) as SVGSVGElement
  const liveEls = [svg, ...Array.from(svg.querySelectorAll('*'))]
  const cloneEls = [clone, ...Array.from(clone.querySelectorAll('*'))]

  // 1. Estilos calculados -> inline, para que el fichero no dependa de las
  //    hojas de estilo ni de las variables CSS del tema.
  for (let i = 0; i < cloneEls.length; i++) {
    const live = liveEls[i]
    const el = cloneEls[i] as SVGElement | undefined
    if (!live || !el) continue
    const cs = window.getComputedStyle(live)
    for (const prop of STYLE_PROPS) {
      const val = cs.getPropertyValue(prop)
      if (val) el.style.setProperty(prop, val)
    }
  }

  // 2. Fondo del tema actual (el canvas sobre el que se dibuja el mapa).
  const bg =
    window.getComputedStyle(svg).backgroundColor &&
    window.getComputedStyle(svg).backgroundColor !== 'rgba(0, 0, 0, 0)'
      ? window.getComputedStyle(svg).backgroundColor
      : window.getComputedStyle(document.body).backgroundColor || '#0b1220'
  // El fondo cubre la caja exportada en coordenadas del mapa: con "100%" sobre
  // un viewBox que empieza en negativo, la franja de fuera del lienzo se queda
  // sin pintar y el fichero sale con una banda transparente.
  const rect = document.createElementNS('http://www.w3.org/2000/svg', 'rect')
  rect.setAttribute('x', String(caja.x))
  rect.setAttribute('y', String(caja.y))
  rect.setAttribute('width', String(caja.w))
  rect.setAttribute('height', String(caja.h))
  rect.setAttribute('fill', bg)
  clone.insertBefore(rect, clone.firstChild)

  // 3. Metadatos interactivos fuera: data-*, aria-*, role, tabindex y class
  //    (el estilo ya va en linea). Nada de esto aporta al fichero estatico y
  //    data-node-id puede llevar el id interno del dispositivo.
  for (const el of [clone, ...Array.from(clone.querySelectorAll('*'))]) {
    for (const attr of Array.from(el.attributes)) {
      const name = attr.name
      if (name.startsWith('data-') || name.startsWith('aria-') || name === 'role' || name === 'tabindex' || name === 'class') {
        el.removeAttribute(name)
      }
    }
    // El id del chip/enlace puede derivar de la MAC en live: se limpia y,
    // si queda vacio, se quita. Los ids referenciados por url(#...)/href
    // (filtros, gradientes) no llevan direcciones y sobreviven.
    const id = el.getAttribute('id')
    if (id) {
      const clean = stripAddresses(id)
      if (!clean) el.removeAttribute('id')
      else if (clean !== id) el.setAttribute('id', clean)
    }
  }

  // 4. Texto (nodos de texto y <title>) sin direcciones.
  const walker = document.createTreeWalker(clone, NodeFilter.SHOW_TEXT)
  let node = walker.nextNode()
  while (node) {
    const raw = node.nodeValue ?? ''
    const clean = stripAddresses(raw)
    if (clean !== raw) node.nodeValue = clean
    node = walker.nextNode()
  }

  // 5. Mapa completo (no solo el zoom actual) y xmlns para que el fichero abra
  //    en cualquier visor. "Completo" es la caja medida: el viewBox fijo de
  //    antes decia ser el lienzo entero y recortaba los nodos que el layout
  //    coloca fuera de el (#2469).
  clone.setAttribute('xmlns', 'http://www.w3.org/2000/svg')
  clone.setAttribute('viewBox', `${caja.x} ${caja.y} ${caja.w} ${caja.h}`)
  clone.setAttribute('width', String(caja.w))
  clone.setAttribute('height', String(caja.h))
  clone.removeAttribute('style') // el style del svg en pantalla es del contenedor
  clone.setAttribute('style', `background:${bg}`)

  const xml = new XMLSerializer().serializeToString(clone)
  return `<?xml version="1.0" encoding="UTF-8"?>\n${xml}`
}

/** Rasteriza un SVG autonomo a PNG (2x para que el texto salga nitido). */
export function svgToPngBlob(svgText: string, scale = 2): Promise<Blob | null> {
  return new Promise((resolve) => {
    const url = URL.createObjectURL(new Blob([svgText], { type: 'image/svg+xml;charset=utf-8' }))
    const img = new Image()
    img.onload = () => {
      const canvas = document.createElement('canvas')
      // Del propio fichero, no del lienzo declarado: desde #2469 el SVG se
      // encuadra a lo dibujado y escribir 1000x850 aqui rasterizaba el mapa a
      // una resolucion que ya no es la suya.
      const w = img.naturalWidth || img.width || 1000
      const h = img.naturalHeight || img.height || 850
      canvas.width = Math.round(w * scale)
      canvas.height = Math.round(h * scale)
      const ctx = canvas.getContext('2d')
      if (!ctx) {
        URL.revokeObjectURL(url)
        resolve(null)
        return
      }
      ctx.drawImage(img, 0, 0, canvas.width, canvas.height)
      URL.revokeObjectURL(url)
      canvas.toBlob((blob) => resolve(blob), 'image/png')
    }
    img.onerror = () => {
      URL.revokeObjectURL(url)
      resolve(null)
    }
    img.src = url
  })
}

export function downloadBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}
