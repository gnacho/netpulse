import test from 'node:test'
import assert from 'node:assert/strict'
import {
  OPEN_OVERLAY_SELECTOR,
  exitFullscreenCompat,
  getFullscreenElement,
  hasOpenOverlay,
  requestFullscreenCompat,
  shouldExitFullscreenOnEscape,
  shouldExitOnFullscreenChange,
} from './fullscreen.ts'

test('#2599 Esc closes an open dialog first and leaves fullscreen only when none is open', () => {
  assert.equal(
    shouldExitFullscreenOnEscape({
      active: true,
      key: 'Escape',
      defaultPrevented: false,
      hasOpenOverlay: true,
    }),
    false,
  )
  assert.equal(
    shouldExitFullscreenOnEscape({
      active: true,
      key: 'Escape',
      defaultPrevented: false,
      hasOpenOverlay: false,
      overlayClosedOnKeydown: true,
    }),
    false,
  )
  assert.equal(
    shouldExitFullscreenOnEscape({
      active: true,
      key: 'Escape',
      defaultPrevented: true,
      hasOpenOverlay: false,
    }),
    false,
  )
  assert.equal(
    shouldExitFullscreenOnEscape({
      active: true,
      key: 'Enter',
      defaultPrevented: false,
      hasOpenOverlay: false,
    }),
    false,
  )
  assert.equal(
    shouldExitFullscreenOnEscape({
      active: false,
      key: 'Escape',
      defaultPrevented: false,
      hasOpenOverlay: false,
    }),
    false,
  )
  assert.equal(
    shouldExitFullscreenOnEscape({
      active: true,
      key: 'Escape',
      defaultPrevented: false,
      hasOpenOverlay: false,
    }),
    true,
  )
})

test('#2599 fullscreenchange exits only when native fullscreen ends with no open overlay', () => {
  const fakeEl = {} as Element
  assert.equal(
    shouldExitOnFullscreenChange({
      active: true,
      fullscreenElement: fakeEl,
      hasOpenOverlay: false,
      recentlyClosedOverlay: false,
    }),
    false,
  )
  assert.equal(
    shouldExitOnFullscreenChange({
      active: true,
      fullscreenElement: null,
      hasOpenOverlay: true,
      recentlyClosedOverlay: false,
    }),
    false,
  )
  assert.equal(
    shouldExitOnFullscreenChange({
      active: true,
      fullscreenElement: null,
      hasOpenOverlay: false,
      recentlyClosedOverlay: true,
    }),
    false,
  )
  assert.equal(
    shouldExitOnFullscreenChange({
      active: false,
      fullscreenElement: null,
      hasOpenOverlay: false,
      recentlyClosedOverlay: false,
    }),
    false,
  )
  assert.equal(
    shouldExitOnFullscreenChange({
      active: true,
      fullscreenElement: null,
      hasOpenOverlay: false,
      recentlyClosedOverlay: false,
    }),
    true,
  )
})

test('#2599 requestFullscreenCompat falls back cleanly when Fullscreen API is unavailable or rejected', async () => {
  let called = 0
  assert.equal(
    await requestFullscreenCompat({
      requestFullscreen: async () => {
        called++
      },
    }),
    true,
  )
  assert.equal(called, 1)

  let webkitCalled = 0
  assert.equal(
    await requestFullscreenCompat({
      webkitRequestFullscreen: () => {
        webkitCalled++
      },
    }),
    true,
  )
  assert.equal(webkitCalled, 1)

  // iPhone Safari: no Fullscreen API on documentElement -> graceful CSS fallback
  assert.equal(await requestFullscreenCompat({}), false)
  assert.equal(await requestFullscreenCompat(null), false)
  assert.equal(
    await requestFullscreenCompat({
      requestFullscreen: async () => {
        throw new Error('Permissions check failed')
      },
    }),
    false,
  )
})

test('#2599 exitFullscreenCompat exits only when an element is in native fullscreen', async () => {
  const fakeEl = {} as Element
  let exited = 0
  assert.equal(
    await exitFullscreenCompat({
      fullscreenElement: null,
      exitFullscreen: async () => {
        exited++
      },
    }),
    false,
  )
  assert.equal(exited, 0)

  assert.equal(
    await exitFullscreenCompat({
      fullscreenElement: fakeEl,
      exitFullscreen: async () => {
        exited++
      },
    }),
    true,
  )
  assert.equal(exited, 1)

  let webkitExited = 0
  assert.equal(
    getFullscreenElement({ webkitFullscreenElement: fakeEl }),
    fakeEl,
  )
  assert.equal(
    await exitFullscreenCompat({
      webkitFullscreenElement: fakeEl,
      webkitExitFullscreen: () => {
        webkitExited++
      },
    }),
    true,
  )
  assert.equal(webkitExited, 1)
})

test('#2599 hasOpenOverlay queries dialogs, alertdialogs, menus and listboxes', () => {
  let lastSelector = ''
  assert.equal(
    hasOpenOverlay({
      querySelector(sel: string) {
        lastSelector = sel
        return {} as Element
      },
    }),
    true,
  )
  assert.equal(lastSelector, OPEN_OVERLAY_SELECTOR)
  assert.equal(
    hasOpenOverlay({
      querySelector() {
        return null
      },
    }),
    false,
  )
})
