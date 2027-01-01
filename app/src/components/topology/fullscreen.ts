/**
 * Fullscreen helpers for the topology map (#2599).
 *
 * Fullscreen is requested on `document.documentElement` rather than the map
 * container so Radix dialogs, sheets and menus portaled into `document.body`
 * remain inside the fullscreen subtree instead of being hidden by the browser
 * top layer. When the Fullscreen API is unavailable or rejected (for example
 * in Safari on iPhone), the map still fills the viewport via fixed positioning.
 */

/** `data-passive` marks a dialog that Esc does not close (the install prompt):
 *  it must not keep the map in full screen. */
export const OPEN_OVERLAY_SELECTOR =
  '[role="dialog"]:not([data-passive]), [role="alertdialog"], [role="menu"], [role="listbox"]'

/** Window after an Escape keydown that closed an overlay during which a
 *  browser-triggered `fullscreenchange` should keep viewport fullscreen. */
export const OVERLAY_CLOSE_GRACE_MS = 250

export interface FullscreenElementLike {
  requestFullscreen?: () => Promise<void> | void
  webkitRequestFullscreen?: () => Promise<void> | void
}

export interface FullscreenDocumentLike {
  fullscreenElement?: Element | null
  webkitFullscreenElement?: Element | null
  exitFullscreen?: () => Promise<void> | void
  webkitExitFullscreen?: () => Promise<void> | void
}

export function getFullscreenElement(doc: FullscreenDocumentLike): Element | null {
  return doc.fullscreenElement ?? doc.webkitFullscreenElement ?? null
}

export function hasOpenOverlay(root: Pick<Document, 'querySelector'>): boolean {
  return root.querySelector(OPEN_OVERLAY_SELECTOR) !== null
}

export async function requestFullscreenCompat(el: FullscreenElementLike | null | undefined): Promise<boolean> {
  if (!el) return false
  const fn = el.requestFullscreen ?? el.webkitRequestFullscreen
  if (typeof fn !== 'function') return false
  try {
    await fn.call(el)
    return true
  } catch {
    return false
  }
}

export async function exitFullscreenCompat(doc: FullscreenDocumentLike | null | undefined): Promise<boolean> {
  if (!doc || !getFullscreenElement(doc)) return false
  const fn = doc.exitFullscreen ?? doc.webkitExitFullscreen
  if (typeof fn !== 'function') return false
  try {
    await fn.call(doc)
    return true
  } catch {
    return false
  }
}

export function shouldExitFullscreenOnEscape(opts: {
  active: boolean
  key: string
  defaultPrevented: boolean
  hasOpenOverlay: boolean
  overlayClosedOnKeydown?: boolean
}): boolean {
  if (!opts.active || opts.key !== 'Escape') return false
  if (opts.defaultPrevented || opts.hasOpenOverlay || opts.overlayClosedOnKeydown) return false
  return true
}

export function shouldExitOnFullscreenChange(opts: {
  active: boolean
  fullscreenElement: Element | null
  hasOpenOverlay: boolean
  recentlyClosedOverlay: boolean
}): boolean {
  if (!opts.active || opts.fullscreenElement !== null) return false
  if (opts.hasOpenOverlay || opts.recentlyClosedOverlay) return false
  return true
}
