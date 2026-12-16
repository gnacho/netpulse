/**
 * NetPulse — modo privacidad (#2372, idea 3).
 *
 * Presentacion pura: cuando esta activo, difumina (CSS blur) todo el texto
 * que son DATOS y no etiquetas de la interfaz. La clasificacion es
 * conservadora: un elemento con texto directo se marca para difuminar si no
 * coincide exactamente con una cadena del catalogo i18n actual (asi IPs, MACs,
 * nombres de dispositivo, hostnames y SSIDs siempre quedan tapados incluso si
 * son dinamicos), salvo que este dentro de navegacion, cabecera, controles o
 * un ancestro ya marcado.
 *
 * Persistencia por navegador (`localStorage`), sin cambios de API. El modo se
 * re-aplica con un MutationObserver para sobrevivir a los re-renders de React.
 */
import i18n from '@/i18n'

export const PRIVACY_STORAGE_KEY = 'netpulse-privacy-mode'
export const PRIVACY_CHANGE_EVENT = 'netpulse-privacy-change'
const BLUR_ATTR = 'data-privacy-blur'

let observer: MutationObserver | null = null
let scheduled = false

/** Etiquetas de interfaz del idioma activo (minúsculas, sin espacios extra). */
function uiLabels(): Set<string> {
  const out = new Set<string>()
  const add = (node: unknown) => {
    if (typeof node === 'string') {
      const s = node.trim().toLowerCase()
      if (s) out.add(s)
      return
    }
    if (Array.isArray(node)) {
      for (const v of node) add(v)
      return
    }
    if (node && typeof node === 'object') {
      for (const v of Object.values(node as Record<string, unknown>)) add(v)
    }
  }
  try {
    const langs = [i18n.language, 'en'].filter(Boolean) as string[]
    for (const lng of langs) {
      const l = lng.slice(0, 2)
      add(i18n.getResourceBundle(l, 'translation'))
    }
    // Cadenas sin cargar todavia: el catalogo en memoria tambien sirve.
    if (i18n.store?.data) add(i18n.store.data)
  } catch {
    /* sin i18n: se clasifica todo como dato */
  }
  return out
}

// Patrones que siempre son sensibles aunque coincidan con una etiqueta.
const SENSITIVE_RE = /\b(?:[0-9a-f]{2}[:-]){5}[0-9a-f]{2}\b|\b(?:\d{1,3}\.){3}\d{1,3}\b|[0-9a-f]{12,}\b/i

/** Elementos que no se difuminan: navegacion, header, controles y dialogos de
 *  seleccion. Los botones se dejan legibles para poder apagar el modo. */
const SKIP_SELECTOR = 'header, nav, aside, button, select, option, textarea, input, script, style, [data-privacy-allow="1"]'

function hasDirectText(el: Element): boolean {
  for (const n of el.childNodes) {
    if (n.nodeType === Node.TEXT_NODE && (n.nodeValue ?? '').trim() !== '') return true
  }
  return false
}

function directText(el: Element): string {
  let out = ''
  for (const n of el.childNodes) {
    if (n.nodeType === Node.TEXT_NODE) out += n.nodeValue ?? ''
  }
  return out.replace(/\s+/g, ' ').trim()
}

/** Marca o desmarca un subarbol segun corresponda. */
function processRoot(root: ParentNode, labels: Set<string>): void {
  const scope = root instanceof Document ? root.body : root
  if (!scope) return
  const seen = new Set<Element>()
  const walk = (el: Element) => {
    if (seen.has(el)) return
    seen.add(el)
    if (el.matches(SKIP_SELECTOR)) return
    // Si un ancestro ya esta marcado, no hace falta marcar hijos (el blur del
    // ancestro tapa todo el subarbol).
    if (el.parentElement?.closest(`[${BLUR_ATTR}="1"]`)) return
    if (hasDirectText(el)) {
      const text = directText(el)
      const lower = text.toLowerCase()
      const sensitive = SENSITIVE_RE.test(text) || (text !== '' && !labels.has(lower))
      if (sensitive) {
        el.setAttribute(BLUR_ATTR, '1')
        return
      }
      // Ya no es dato (p. ej. las etiquetas i18n se cargaron despues): quitar
      // la marca si la habia y seguir con los hijos.
      if (el.hasAttribute(BLUR_ATTR)) el.removeAttribute(BLUR_ATTR)
    }
    for (const child of Array.from(el.children)) walk(child)
  }
  if (scope instanceof Element && scope.children.length === 0 && hasDirectText(scope)) {
    const text = directText(scope)
    if (SENSITIVE_RE.test(text) || (text !== '' && !labels.has(text.toLowerCase()))) {
      if (!scope.matches(SKIP_SELECTOR)) scope.setAttribute(BLUR_ATTR, '1')
    }
    return
  }
  for (const child of Array.from(scope.children)) walk(child)
}

export function isPrivacyOn(): boolean {
  try {
    return localStorage.getItem(PRIVACY_STORAGE_KEY) === '1'
  } catch {
    return false
  }
}

function clearMarks(): void {
  document.querySelectorAll(`[${BLUR_ATTR}]`).forEach((el) => el.removeAttribute(BLUR_ATTR))
}

let pendingRoots = new Set<Element>()

function scan(): void {
  scheduled = false
  if (!isPrivacyOn() || !document.body) return
  const labels = uiLabels()
  if (pendingRoots.size > 0) {
    const roots = Array.from(pendingRoots)
    pendingRoots = new Set()
    for (const r of roots) {
      if (!r.isConnected) continue
      processRoot(r, labels)
    }
    return
  }
  processRoot(document, labels)
}

function scheduleScan(root?: Element): void {
  if (root) pendingRoots.add(root)
  if (scheduled) return
  scheduled = true
  if (typeof requestAnimationFrame === 'function') {
    requestAnimationFrame(scan)
  } else {
    setTimeout(scan, 0)
  }
}

function startObserver(): void {
  if (observer || !document.body) return
  observer = new MutationObserver((mutations) => {
    if (!isPrivacyOn()) return
    // Cambios propios (atributos) no disparan el observer; solo nodos/texto.
    for (const m of mutations) {
      if (m.type !== 'childList' && m.type !== 'characterData') continue
      const el = m.target.nodeType === Node.ELEMENT_NODE ? (m.target as Element) : m.target.parentElement
      if (el) pendingRoots.add(el)
    }
    if (pendingRoots.size > 0) scheduleScan()
  })
  observer.observe(document.body, { childList: true, subtree: true, characterData: true })
}

function stopObserver(): void {
  observer?.disconnect()
  observer = null
}

/** Activa o desactiva el modo privacidad (persistente por navegador). */
export function setPrivacyMode(on: boolean): void {
  try {
    if (on) localStorage.setItem(PRIVACY_STORAGE_KEY, '1')
    else localStorage.removeItem(PRIVACY_STORAGE_KEY)
  } catch {
    /* sin storage: solo vive en esta pagina */
  }
  if (on) {
    document.documentElement.setAttribute('data-privacy', '1')
    startObserver()
    scan()
  } else {
    document.documentElement.removeAttribute('data-privacy')
    stopObserver()
    clearMarks()
  }
  window.dispatchEvent(new CustomEvent(PRIVACY_CHANGE_EVENT, { detail: { on } }))
}

/** Aplica el modo guardado antes del primer pintado y engancha el observer. */
export function bootPrivacy(): void {
  const on = isPrivacyOn()
  if (on) {
    document.documentElement.setAttribute('data-privacy', '1')
  } else {
    document.documentElement.removeAttribute('data-privacy')
  }
  const attach = () => {
    if (!on) return
    startObserver()
    scan()
  }
  if (document.body) attach()
  else document.addEventListener('DOMContentLoaded', attach, { once: true })
  // Cuando i18next termina de cargar el catalogo, reclasificar: las etiquetas
  // dejan de confundirse con datos.
  i18n.on('loaded', () => {
    if (isPrivacyOn()) scheduleScan()
  })
  i18n.on('languageChanged', () => {
    if (isPrivacyOn()) scheduleScan()
  })
}
