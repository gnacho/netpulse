/**
 * NetPulse — Página Topología `/topology` (topology.md).
 * Header con controles → mapa SVG animado (pan/zoom) → leyenda + enlaces.
 */
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { motion, useReducedMotion } from 'framer-motion'
import { Check, ChevronRight, Download, MapPin, Maximize, Maximize2, Minimize2, Pencil, RefreshCw, RotateCcw, Search, Tag, X, ZoomIn, ZoomOut } from 'lucide-react'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Switch } from '@/components/ui/switch'
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { LegendCard, LegendSheet } from '@/components/topology/LegendCard'
import { LinksTable } from '@/components/topology/LinksTable'
import {
  OVERLAY_CLOSE_GRACE_MS,
  exitFullscreenCompat,
  getFullscreenElement,
  hasOpenOverlay,
  requestFullscreenCompat,
  shouldExitFullscreenOnEscape,
  shouldExitOnFullscreenChange,
} from '@/components/topology/fullscreen'

import { TopologyMap } from '@/components/topology/TopologyMap'
import type { TopologyMapApi, View } from '@/components/topology/TopologyMap'
import { TopologyOverridesManager } from '@/components/topology/TopologyOverridesManager'
import { buildTopologyModel } from '@/components/topology/model'
import { useNetPulse } from '@/data/DataProvider'
import { useAuth } from '@/data/AuthContext'
import type { Device } from '@/data/mock'
import { cn } from '@/lib/utils'

const EASE = [0.16, 1, 0.3, 1] as [number, number, number, number]

/** #2344: nodo localizable por el buscador del mapa (router, chip o
 *  nodo de distribucion). */
interface SearchTarget {
  id: string
  x: number
  y: number
  radius: number
  name?: string
  ip?: string
  mac?: string
}

/** #2344: busca por nombre, IP o MAC (sin distinguir mayusculas; la MAC
 *  tambien casa sin separadores, p. ej. "aabbcc"). */
function matchTargets(targets: SearchTarget[], raw: string): SearchTarget[] {
  const q = raw.trim().toLowerCase()
  if (!q) return []
  const bareQ = q.replace(/[^a-z0-9]/g, '')
  return targets.filter((s) => {
    const name = (s.name ?? '').toLowerCase()
    const ip = (s.ip ?? '').toLowerCase()
    if (name.includes(q) || ip.includes(q)) return true
    const mac = (s.mac ?? '').toLowerCase()
    if (!mac) return false
    if (mac.includes(q)) return true
    if (bareQ.length < 4) return false
    return mac.replace(/[^a-z0-9]/g, '').includes(bareQ)
  })
}

function ControlButton({
  label,
  onClick,
  disabled,
  pressed,
  children,
}: {
  label: string
  onClick?: () => void
  disabled?: boolean
  pressed?: boolean
  children: React.ReactNode
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      disabled={disabled}
      aria-label={label}
      aria-pressed={pressed}
      title={label}
      className="flex h-9 w-9 items-center justify-center rounded-lg text-text-secondary transition-colors duration-150 hover:bg-hover hover:text-text-primary active:bg-hover disabled:cursor-not-allowed disabled:opacity-50 disabled:hover:bg-transparent disabled:hover:text-text-secondary"
    >
      {children}
    </button>
  )
}

export default function Topology() {
  const { t } = useTranslation()
  const reduce = useReducedMotion()
  const { isDemo } = useNetPulse()
  const auth = useAuth()
  const { routers, devices, wan, wireguard, distributionNodes, topology, vm, lastSnapshotAt, requestServerRefresh } =
    useNetPulse()
  const [showLabels, setShowLabels] = useState(true)
  // #2347: los peers WireGuard caidos no se pintan en el mapa por defecto
  // (la tarjeta del router ya los oculta). El toggle los devuelve; el
  // contador de la leyenda sigue mostrando el total real.
  const [showDisconnectedPeers, setShowDisconnectedPeers] = useState(() => {
    try {
      return localStorage.getItem('netpulse.topology.show-disconnected-peers') === '1'
    } catch {
      return false
    }
  })
  const toggleDisconnectedPeers = (checked: boolean) => {
    setShowDisconnectedPeers(checked)
    try {
      localStorage.setItem('netpulse.topology.show-disconnected-peers', checked ? '1' : '0')
    } catch {
      /* sin localStorage: vive solo en el estado */
    }
  }
  // Flujo de paquetes: sin toggle propio (feedback #656); lo gobierna el
  // ajuste "Reducir animaciones" (netpulse-reduce-motion) y, dentro del mapa,
  // el reduce-motion del SO. Además useReducedMotion del propio mapa apaga
  // los SMIL si el SO lo pide.
  const [flow] = useState(() => {
    try {
      return localStorage.getItem('netpulse-reduce-motion') !== 'true'
    } catch {
      return true
    }
  })
  const [hoverLink, setHoverLink] = useState<string | null>(null)
  const mapApi = useRef<TopologyMapApi>({})
  // #2345: exportacion del mapa (SVG/PNG sin MAC ni IP) con aviso previo.
  const [exportOpen, setExportOpen] = useState(false)
  // #2599: full-screen mode for the topology map (Fullscreen API on <html> so
  // portaled dialogs stay visible, with fixed viewport fallback for iOS Safari).
  const [fullscreen, setFullscreen] = useState(false)
  const fullscreenRef = useRef(false)
  fullscreenRef.current = fullscreen
  const overlayClosingAtRef = useRef(0)
  const prevFullscreenRef = useRef(false)

  const toggleFullscreen = useCallback(() => {
    const next = !fullscreenRef.current
    setFullscreen(next)
    if (next) {
      void requestFullscreenCompat(document.documentElement)
    } else {
      void exitFullscreenCompat(document)
    }
  }, [])

  useEffect(() => {
    const root = document.documentElement
    if (fullscreen) {
      root.dataset.topologyFullscreen = '1'
    } else {
      delete root.dataset.topologyFullscreen
    }
  }, [fullscreen])

  // Ensure fullscreen state and document attribute are cleaned up on unmount
  // (e.g., navigating to a router or device detail from a tooltip).
  useEffect(() => {
    return () => {
      delete document.documentElement.dataset.topologyFullscreen
      void exitFullscreenCompat(document)
    }
  }, [])

  // Fit visible nodes when entering fullscreen; refresh text scale on exit
  // without discarding the user's pan/zoom.
  useEffect(() => {
    const wasFull = prevFullscreenRef.current
    prevFullscreenRef.current = fullscreen
    if (fullscreen && !wasFull) {
      const id = window.setTimeout(() => mapApi.current.reset?.(), 120)
      return () => window.clearTimeout(id)
    }
    if (!fullscreen && wasFull) {
      const id = window.setTimeout(() => {
        const v = mapApi.current.getView?.()
        if (v) mapApi.current.setView?.(v)
      }, 120)
      return () => window.clearTimeout(id)
    }
  }, [fullscreen])

  // Esc closes an open dialog/sheet/menu first and only leaves fullscreen when
  // none is open. Capture phase records whether an overlay was open before
  // Radix closes it; fullscreenchange keeps viewport fullscreen if the browser
  // exited native fullscreen while an overlay was open.
  useEffect(() => {
    if (!fullscreen) return
    let overlayClosedOnKeydown = false

    const onKeyDownCapture = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      overlayClosedOnKeydown = hasOpenOverlay(document)
      if (overlayClosedOnKeydown) {
        overlayClosingAtRef.current = Date.now()
      }
    }

    const onKeyDown = (e: KeyboardEvent) => {
      if (
        shouldExitFullscreenOnEscape({
          active: fullscreenRef.current,
          key: e.key,
          defaultPrevented: e.defaultPrevented,
          hasOpenOverlay: hasOpenOverlay(document),
          overlayClosedOnKeydown,
        })
      ) {
        setFullscreen(false)
        void exitFullscreenCompat(document)
      }
      overlayClosedOnKeydown = false
    }

    const onFullscreenChange = () => {
      const fsEl = getFullscreenElement(document)
      const open = hasOpenOverlay(document)
      const recent = Date.now() - overlayClosingAtRef.current < OVERLAY_CLOSE_GRACE_MS
      if (
        shouldExitOnFullscreenChange({
          active: fullscreenRef.current,
          fullscreenElement: fsEl,
          hasOpenOverlay: open,
          recentlyClosedOverlay: recent,
        })
      ) {
        setFullscreen(false)
      } else if (fsEl === null && open) {
        // Browsers like Chrome consume Esc to exit native fullscreen without
        // delivering keydown to the page; forward Esc so the open dialog closes.
        overlayClosingAtRef.current = Date.now()
        const target = document.activeElement instanceof HTMLElement ? document.activeElement : document
        target.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }))
      }
    }

    document.addEventListener('keydown', onKeyDownCapture, true)
    document.addEventListener('keydown', onKeyDown)
    document.addEventListener('fullscreenchange', onFullscreenChange)
    document.addEventListener('webkitfullscreenchange', onFullscreenChange)
    return () => {
      document.removeEventListener('keydown', onKeyDownCapture, true)
      document.removeEventListener('keydown', onKeyDown)
      document.removeEventListener('fullscreenchange', onFullscreenChange)
      document.removeEventListener('webkitfullscreenchange', onFullscreenChange)
    }
  }, [fullscreen])

  // Etiquetado manual (issue #142 Fase B): clic en un chip abre el panel de
  // overrides con esa MAC preseleccionada. Solo admin y modo live.
  const canTag = !isDemo && auth?.role === 'admin'
  // Editar layout (issue #656): solo admin y modo live, como "Etiquetar".
  const canEdit = !isDemo && auth?.role === 'admin'
  const [tagSheetOpen, setTagSheetOpen] = useState(false)
  const [tagMac, setTagMac] = useState<string | undefined>(undefined)

  const handleTagDevice = (device: Device) => {
    setTagMac(device.mac ?? device.name)
    setTagSheetOpen(true)
  }

  // -- editar layout (issue #656) --------------------------------------------
  // Modo edición: el admin arrastra routers/APs y chips para ajustar distancias
  // (p. ej. alejar/acercar un satélite). Las posiciones se persisten en el
  // navegador, y fuera del modo edición el layout queda congelado a lo guardado
  // (no se reordena); solo se re-edita al entrar de nuevo o al "Restablecer".
  const LAYOUT_KEY = 'netpulse.topology.layout'
  const [editMode, setEditMode] = useState(false)
  const [layout, setLayout] = useState<Record<string, { x: number; y: number; ts?: number }>>(() => {
    try {
      return JSON.parse(localStorage.getItem(LAYOUT_KEY) || '{}')
    } catch {
      return {}
    }
  })

  // -- #2438: filtrar sitios ---------------------------------------------------
  // Agrupar los sitios no bastaba. Medido sobre el modelo, con tres sitios y
  // veinte clientes por unidad la vista encajada obliga a una escala de 0.20:
  // a eso no se le lee una etiqueta. Y colapsar el contenido de los sitios
  // remotos solo la sube a 0.41, porque el ancho de la fila lo marca cuántos
  // sitios hay. Lo único que recupera el mapa es sacar sitios de la fila.
  const HIDDEN_SITES_KEY = 'netpulse.topology.hidden-sites'
  const [hiddenSites, setHiddenSites] = useState<string[]>(() => {
    try {
      const guardado = JSON.parse(localStorage.getItem(HIDDEN_SITES_KEY) || '[]')
      return Array.isArray(guardado) ? guardado.filter((s): s is string => typeof s === 'string') : []
    } catch {
      return []
    }
  })
  const guardarSitiosOcultos = (siguiente: string[]) => {
    setHiddenSites(siguiente)
    try {
      localStorage.setItem(HIDDEN_SITES_KEY, JSON.stringify(siguiente))
    } catch {
      /* sin localStorage: vive solo en el estado */
    }
  }
  const alternarSitio = (site: string, visible: boolean) =>
    guardarSitiosOcultos(visible ? hiddenSites.filter((s) => s !== site) : [...new Set([...hiddenSites, site])])

  // Quitar un sitio sin reencuadrar no sirve de nada: el mapa se queda con el
  // mismo zoom y un hueco enorme donde estaba la sede, que es exactamente la
  // escala ilegible que se quería arreglar. Verificado en la demo antes de
  // añadir esto: 68 nodos pasaban a 64 y la vista no se movía.
  //
  // No se hace al montar (ahí ya encuadra el propio mapa, y si el usuario
  // tenía una vista guardada es suya y no se le toca): solo cuando el filtro
  // cambia, que es una acción explícita cuyo objetivo ES el encuadre.
  const primerFiltro = useRef(true)
  useEffect(() => {
    if (primerFiltro.current) {
      primerFiltro.current = false
      return
    }
    // Un frame de margen: el reencuadre se mide sobre el SVG vivo, y en el
    // mismo tick los nodos que se van siguen en el DOM.
    const t = window.setTimeout(() => mapApi.current.reset?.(), 120)
    return () => window.clearTimeout(t)
  }, [hiddenSites])

  const model = useMemo(
    () =>
      buildTopologyModel({
        routers,
        devices,
        wan,
        wireguard,
        distributionNodes,
        topology,
        vm,
        seedPositions: Object.keys(layout).length > 0 ? layout : undefined,
        hideDisconnectedPeers: !showDisconnectedPeers,
        hiddenSites,
      }),
    [
      routers,
      devices,
      wan,
      wireguard,
      distributionNodes,
      topology,
      vm,
      layout,
      showDisconnectedPeers,
      hiddenSites,
    ],
  )

  // Ni la tabla de enlaces ni la leyenda se filtran: su problema no es la escala
  // (es una lista, y crece hacia abajo) y es donde se lee si un backhaul está
  // caído. Quitar de ahí la sede oculta sería esconder la avería junto con el
  // dibujo. Y el resumen de la leyenda ("N enlaces activos") cuenta la red,
  // no el dibujo: medido en la demo, con la sede oculta pasaba de 9 a 8
  // enlaces activos mientras seguía diciendo 62 clientes, que es un recuento
  // real junto a otro del dibujo. Mismo criterio que #2347 con los peers
  // ocultos: ocultar cambia lo que se ve, nunca lo que se afirma.
  //
  // El segundo cálculo solo se paga cuando hay un filtro puesto; sin él, que
  // es toda instalación de un solo sitio, es el mismo objeto.
  const modelSinFiltrar = useMemo(
    () =>
      model.hiddenSiteNames.length === 0
        ? model
        : buildTopologyModel({
            routers,
            devices,
            wan,
            wireguard,
            distributionNodes,
            topology,
            vm,
            seedPositions: Object.keys(layout).length > 0 ? layout : undefined,
            hideDisconnectedPeers: !showDisconnectedPeers,
          }),
    [model, routers, devices, wan, wireguard, distributionNodes, topology, vm, layout, showDisconnectedPeers],
  )

  // -- #2344: buscador en el mapa (nombre, IP o MAC) ---------------------------
  // Typing enfoca el primer match; Enter recorre los demas; Escape limpia y
  // devuelve la vista que habia antes de buscar. Sin resultados no se toca
  // la vista ni el layout.
  const searchTargets = useMemo<SearchTarget[]>(() => {
    const out: SearchTarget[] = []
    for (const n of model.routerNodes) {
      out.push({ id: n.id, x: n.x, y: n.y, radius: n.r + 16, name: n.router.name, ip: n.router.ip, mac: n.router.mac })
    }
    for (const c of model.chips) {
      out.push({
        id: c.id,
        x: c.x,
        y: c.y,
        radius: Math.max(18, c.size),
        name: c.device.name,
        ip: c.device.ip,
        mac: c.device.mac,
      })
    }
    for (const d of model.distNodes) {
      out.push({ id: d.id, x: d.x, y: d.y, radius: d.r + 12, name: d.node.name, ip: d.node.ip })
    }
    return out
  }, [model])

  const [search, setSearch] = useState('')
  const [matchIdx, setMatchIdx] = useState(0)
  const savedViewRef = useRef<View | null>(null)
  const matches = useMemo(() => matchTargets(searchTargets, search), [searchTargets, search])
  const activeHit = search.trim() && matches.length > 0 ? matches[matchIdx % matches.length] : null

  const focusHit = (hit: SearchTarget) => {
    if (!savedViewRef.current) savedViewRef.current = mapApi.current.getView?.() ?? null
    mapApi.current.focusOn?.(hit.x, hit.y, hit.radius)
  }
  const handleSearchChange = (value: string) => {
    setSearch(value)
    setMatchIdx(0)
    const found = matchTargets(searchTargets, value)
    if (found.length > 0) focusHit(found[0]!)
  }
  const clearSearch = () => {
    setSearch('')
    setMatchIdx(0)
    if (savedViewRef.current) {
      mapApi.current.setView?.(savedViewRef.current)
      savedViewRef.current = null
    }
  }
  const handleSearchKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter') {
      e.preventDefault()
      if (matches.length === 0) return
      const next = (matchIdx + 1) % matches.length
      setMatchIdx(next)
      focusHit(matches[next]!)
    } else if (e.key === 'Escape') {
      e.preventDefault()
      clearSearch()
    }
  }

  // Durante el arrastre, onMoveNode actualiza la posición del nodo en `layout`
  // (vía semilla → el modelo recalcula y los hijos se re-derivan alrededor).
  // #1377: la semilla lleva ts (epoch ms) para que el modelo sepa si el pin de
  // un hijo es anterior al de su padre (entonces lo sigue) o posterior (manda).
  const handleMoveNode = (id: string, x: number, y: number) => {
    setLayout((prev) => (prev[id] && prev[id]!.x === x && prev[id]!.y === y ? prev : { ...prev, [id]: { x, y, ts: Date.now() } }))
  }

  const handleSaveLayout = () => {
    try {
      localStorage.setItem(LAYOUT_KEY, JSON.stringify(layout))
    } catch {
      /* si no cabe, se ignora */
    }
    setEditMode(false)
  }

  const handleResetLayout = () => {
    setLayout({})
    try {
      localStorage.removeItem(LAYOUT_KEY)
    } catch {
      /* localStorage no disponible */
    }
    setEditMode(false)
  }

  // Botón "Refrescar": POST /api/refresh → el backend sondea ya y empuja el
  // snapshot por SSE. El icono gira hasta que llega ese snapshot (sin recargar
  // ni re-montar el grafo) o hasta el timeout de seguridad de 10 s.
  const [refreshing, setRefreshing] = useState(false)
  const refreshStartRef = useRef(0)
  const refreshTimeoutRef = useRef<number | undefined>(undefined)

  const stopRefreshSpin = () => {
    window.clearTimeout(refreshTimeoutRef.current)
    refreshTimeoutRef.current = undefined
    refreshStartRef.current = 0
    setRefreshing(false)
  }

  useEffect(() => {
    if (refreshing && refreshStartRef.current > 0 && lastSnapshotAt >= refreshStartRef.current) {
      stopRefreshSpin()
    }
  }, [lastSnapshotAt, refreshing])

  useEffect(() => () => window.clearTimeout(refreshTimeoutRef.current), [])

  const handleRefresh = () => {
    if (refreshing) return
    setRefreshing(true)
    refreshStartRef.current = Date.now()
    void requestServerRefresh().then((waiting) => {
      if (waiting) {
        // 202/429: espera al próximo snapshot SSE (o al timeout de 10 s)
        refreshTimeoutRef.current = window.setTimeout(stopRefreshSpin, 10_000)
      } else {
        // Demo local o petición fallida: no llegará snapshot; spin breve
        refreshTimeoutRef.current = window.setTimeout(stopRefreshSpin, 800)
      }
    })
  }

  const controlMotion = (i: number) =>
    reduce
      ? {}
      : {
          initial: { opacity: 0, x: 12 },
          animate: { opacity: 1, x: 0 },
          transition: { delay: 0.1 + i * 0.06, duration: 0.3, ease: EASE },
        }

  const zoomControls = (
    <>
      <ControlButton label={t('topology.zoomIn')} onClick={() => mapApi.current.zoomIn?.()}>
        <ZoomIn className="h-[18px] w-[18px]" strokeWidth={1.75} />
      </ControlButton>
      <ControlButton label={t('topology.zoomOut')} onClick={() => mapApi.current.zoomOut?.()}>
        <ZoomOut className="h-[18px] w-[18px]" strokeWidth={1.75} />
      </ControlButton>
      <ControlButton label={t('topology.resetView')} onClick={() => mapApi.current.reset?.()}>
        <Maximize className="h-[18px] w-[18px]" strokeWidth={1.75} />
      </ControlButton>
      <ControlButton
        label={fullscreen ? t('topology.exitFullscreen') : t('topology.fullscreen')}
        onClick={toggleFullscreen}
        pressed={fullscreen}
      >
        {fullscreen ? (
          <Minimize2 className="h-[18px] w-[18px]" strokeWidth={1.75} />
        ) : (
          <Maximize2 className="h-[18px] w-[18px]" strokeWidth={1.75} />
        )}
      </ControlButton>
    </>
  )

  return (
    <div className="space-y-4 md:space-y-5">
      {/* ① Page header */}
      <header className="flex flex-wrap items-end justify-between gap-x-4 gap-y-3">
        <motion.div
          initial={reduce ? undefined : { opacity: 0, y: 12 }}
          animate={{ opacity: 1, y: 0 }}
          transition={reduce ? { duration: 0 } : { duration: 0.3, ease: EASE }}
        >
          <nav aria-label={t('common.breadcrumb')} className="mb-1 flex items-center gap-1 text-caption text-text-muted">
            <Link to="/" className="transition-colors hover:text-accent">
              {t('common.home')}
            </Link>
            <ChevronRight className="h-3 w-3" strokeWidth={1.75} aria-hidden />
            <span className="text-text-secondary" aria-current="page">
              {t('nav.topology')}
            </span>
          </nav>
          <p className="mt-0.5 text-sm text-text-secondary">{t('topology.subtitle')}</p>
        </motion.div>

        <div className="flex flex-wrap items-center gap-2">
          {canTag && (
            <motion.div {...controlMotion(0)}>
              <button
                type="button"
                onClick={() => {
                  setTagMac(undefined)
                  setTagSheetOpen(true)
                }}
                aria-label={t('topology.tagDevices')}
                title={t('topology.tagDevices')}
                className="flex h-9 items-center gap-1.5 rounded-xl border border-border bg-surface px-3 text-[13px] font-medium text-text-secondary transition-colors duration-150 hover:border-accent/40 hover:text-accent"
              >
                <Tag className="h-4 w-4" strokeWidth={1.75} />
                <span className="hidden sm:inline">{t('topology.tagDevices')}</span>
              </button>
            </motion.div>
          )}
          {/* Toggle de etiquetas junto a "Etiquetar dispositivos" (#990): los
              dos controles de rotulación del mapa van pegados. */}
          <motion.label
            {...controlMotion(1)}
            className="flex cursor-pointer items-center gap-2 rounded-xl border border-border bg-surface px-3 py-2 text-sm font-medium text-text-secondary"
          >
            <Switch checked={showLabels} onCheckedChange={setShowLabels} aria-label={t('topology.showLabels')} />
            {t('topology.labels')}
          </motion.label>
          {/* #2347: peers WireGuard caidos ocultos por defecto; el toggle los pinta. */}
          <motion.label
            {...controlMotion(2)}
            title={t('topology.showDisconnectedPeers')}
            className="flex cursor-pointer items-center gap-2 rounded-xl border border-border bg-surface px-3 py-2 text-sm font-medium text-text-secondary"
          >
            <Switch
              checked={showDisconnectedPeers}
              onCheckedChange={toggleDisconnectedPeers}
              aria-label={t('topology.showDisconnectedPeers')}
            />
            <span className="hidden sm:inline">{t('topology.disconnectedPeers')}</span>
          </motion.label>
          {/* #2438: elegir qué sitios se dibujan. Solo aparece si la flota está
              repartida: una instalación de un solo sitio (toda instalación
              existente) no gana nada con un filtro de un elemento. */}
          {model.remoteSiteNames.length > 0 && (
            <motion.div {...controlMotion(2)}>
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <button
                    type="button"
                    title={t('topology.filterSites')}
                    aria-label={t('topology.filterSites')}
                    className="flex h-9 items-center gap-1.5 rounded-xl border border-border bg-surface px-3 text-[13px] font-medium text-text-secondary transition-colors hover:bg-hover hover:text-text-primary"
                  >
                    <MapPin className="h-4 w-4" strokeWidth={1.75} />
                    <span className="hidden sm:inline">
                      {model.hiddenSiteNames.length > 0
                        ? t('topology.sitesVisible', {
                            visible: model.remoteSiteNames.length - model.hiddenSiteNames.length + 1,
                            total: model.remoteSiteNames.length + 1,
                          })
                        : t('topology.sites')}
                    </span>
                  </button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="border-border bg-elevated">
                  {/* El sitio del gateway no se lista: es la raíz del dibujo y no
                      se puede quitar, así que una casilla fija y deshabilitada
                      solo serviría para invitar a pulsarla. */}
                  {model.remoteSiteNames.map((site) => (
                    <DropdownMenuCheckboxItem
                      key={site}
                      checked={!model.hiddenSiteNames.includes(site)}
                      onCheckedChange={(v) => alternarSitio(site, v === true)}
                      onSelect={(e) => e.preventDefault()}
                      className="text-text-primary focus:bg-hover"
                    >
                      {site}
                    </DropdownMenuCheckboxItem>
                  ))}
                  {model.hiddenSiteNames.length > 0 && (
                    <DropdownMenuItem
                      onSelect={() => guardarSitiosOcultos([])}
                      className="gap-2 text-text-secondary focus:bg-hover"
                    >
                      <RotateCcw className="h-4 w-4" strokeWidth={1.75} />
                      {t('topology.showAllSites')}
                    </DropdownMenuItem>
                  )}
                </DropdownMenuContent>
              </DropdownMenu>
            </motion.div>
          )}
          <motion.div
            {...controlMotion(2)}
            className="flex items-center gap-0.5 rounded-xl border border-border bg-surface p-1"
          >
            <ControlButton
              label={refreshing ? t('topology.refreshing') : t('topology.refreshNow')}
              onClick={handleRefresh}
              disabled={refreshing}
            >
              <RefreshCw
                className={`h-[18px] w-[18px] ${refreshing ? 'animate-spin' : ''}`}
                strokeWidth={1.75}
              />
            </ControlButton>
          </motion.div>
          <motion.div
            {...controlMotion(3)}
            className="flex items-center gap-0.5 rounded-xl border border-border bg-surface p-1"
            role="group"
            aria-label={t('topology.zoomControls')}
          >
            {zoomControls}
          </motion.div>
          <motion.div
            {...controlMotion(4)}
            className="flex items-center gap-0.5 rounded-xl border border-border bg-surface p-1"
          >
            <button
              type="button"
              onClick={() => setExportOpen(true)}
              aria-label={t('topology.export.button')}
              title={t('topology.export.button')}
              className="flex h-9 items-center gap-1.5 rounded-lg px-3 text-[13px] font-medium text-text-secondary transition-colors hover:bg-hover hover:text-accent"
            >
              <Download className="h-4 w-4" strokeWidth={1.75} />
              <span className="hidden sm:inline">{t('topology.export.button')}</span>
            </button>
          </motion.div>
          {canEdit && (
            <motion.div
              {...controlMotion(4)}
              className="flex items-center gap-1.5 rounded-xl border border-border bg-surface p-1"
            >
              {editMode ? (
                <>
                  <button
                    type="button"
                    onClick={handleSaveLayout}
                    className="flex h-9 items-center gap-1.5 rounded-lg bg-accent px-3 text-[13px] font-semibold text-canvas transition-opacity hover:opacity-90"
                  >
                    <Check className="h-4 w-4" strokeWidth={2} />
                    {t('topology.editSave')}
                  </button>
                  <button
                    type="button"
                    onClick={handleResetLayout}
                    aria-label={t('topology.editReset')}
                    title={t('topology.editReset')}
                    className="flex h-9 w-9 items-center justify-center rounded-lg text-text-secondary transition-colors hover:bg-hover hover:text-text-primary"
                  >
                    <RotateCcw className="h-4 w-4" strokeWidth={1.75} />
                  </button>
                </>
              ) : (
                <button
                  type="button"
                  onClick={() => setEditMode(true)}
                  aria-label={t('topology.edit')}
                  title={t('topology.editHint')}
                  className="flex h-9 items-center gap-1.5 rounded-lg px-3 text-[13px] font-medium text-text-secondary transition-colors hover:bg-hover hover:text-accent"
                >
                  <Pencil className="h-4 w-4" strokeWidth={1.75} />
                  <span className="hidden sm:inline">{t('topology.edit')}</span>
                </button>
              )}
            </motion.div>
          )}
        </div>
      </header>

      {/* ② Map canvas */}
      <section
        className={cn(
          'bg-canvas',
          fullscreen
            ? 'fixed inset-0 z-[45] m-0 h-auto min-h-0 overscroll-none rounded-none border-0'
            : 'relative h-[70dvh] min-h-[420px] rounded-2xl border border-border lg:h-[600px]',
        )}
        aria-label={t('topology.interactiveMap')}
      >
        <div
          className={cn('mesh-bg pointer-events-none absolute inset-0 overflow-hidden', !fullscreen && 'rounded-2xl')}
          aria-hidden
        />
        <TopologyMap
          model={model}
          apiRef={mapApi}
          showLabels={showLabels}
          flow={flow}
          hoverLink={hoverLink}
          onHoverLink={setHoverLink}
          focusNodeId={activeHit?.id ?? null}
          onTagDevice={canTag ? handleTagDevice : undefined}
          editMode={canEdit && editMode}
          onMoveNode={canEdit && editMode ? handleMoveNode : undefined}
        />
        {/* #2344: buscador sobre el lienzo (nombre, IP o MAC) */}
        <div
          className={cn(
            'absolute z-10 flex items-center gap-2',
            fullscreen
              ? 'left-[calc(0.75rem+env(safe-area-inset-left))] top-[calc(0.75rem+env(safe-area-inset-top))] max-w-[calc(100%-5rem-env(safe-area-inset-left)-env(safe-area-inset-right))]'
              : 'left-3 top-3 max-w-[calc(100%-1.5rem)]',
          )}
          onPointerDown={(e) => e.stopPropagation()}
        >
          <div className="relative">
            <Search
              className="pointer-events-none absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-text-muted"
              strokeWidth={1.75}
              aria-hidden
            />
            <input
              type="text"
              role="searchbox"
              value={search}
              onChange={(e) => handleSearchChange(e.target.value)}
              onKeyDown={handleSearchKeyDown}
              aria-label={t('topology.search.placeholder')}
              placeholder={t('topology.search.placeholder')}
              className="h-9 w-52 rounded-xl border border-border bg-elevated/90 pl-8 pr-8 text-sm text-text-primary placeholder:text-text-muted backdrop-blur-md focus:border-accent focus:outline-none sm:w-64"
            />
            {search && (
              <button
                type="button"
                onClick={clearSearch}
                aria-label={t('topology.search.clear')}
                title={t('topology.search.clear')}
                className="absolute right-2 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded-md text-text-muted transition-colors hover:bg-hover hover:text-text-primary"
              >
                <X className="h-3.5 w-3.5" strokeWidth={2} />
              </button>
            )}
          </div>
          {search.trim() && (
            <span
              role="status"
              className="rounded-lg border border-border bg-elevated/90 px-2 py-1 text-caption text-text-muted backdrop-blur-md"
            >
              {matches.length > 0
                ? t('topology.search.count', { current: (matchIdx % matches.length) + 1, total: matches.length })
                : t('topology.search.noResults')}
            </span>
          )}
        </div>
        {/* Aviso de modo edición (issue #656): recordatorio visible de que los
            nodos son arrastrables mientras se edita el layout. */}
        {canEdit && editMode && (
          <div
            className={cn(
              'pointer-events-none absolute left-1/2 z-10 -translate-x-1/2 rounded-xl border border-accent/40 bg-elevated/95 px-4 py-2 text-caption font-medium text-accent shadow-lg backdrop-blur-md',
              fullscreen ? 'bottom-[calc(0.75rem+env(safe-area-inset-bottom))]' : 'bottom-3',
            )}
            role="status"
          >
            {t('topology.editBanner')}
          </div>
        )}
        {/* Zoom flotante (móvil: los controles del header quedan lejos del mapa;
            en pantalla completa también en desktop porque el header queda debajo) */}
        <div
          className={cn(
            'absolute z-10 flex flex-col gap-0.5 rounded-xl border border-border bg-elevated/90 p-1 backdrop-blur-md',
            fullscreen
              ? 'right-[calc(0.75rem+env(safe-area-inset-right))] top-[calc(0.75rem+env(safe-area-inset-top))]'
              : 'right-3 top-3 lg:hidden',
          )}
          onPointerDown={(e) => e.stopPropagation()}
        >
          {zoomControls}
        </div>
        {/* ③ Leyenda como bottom sheet en móvil. Se recorta a la sección del
            mapa (wrapper overflow-hidden): la sección no puede llevar
            overflow-hidden porque recortaría los tooltips (#88). Sin este
            recorte, el sheet cerrado (trasladado y:236) cuelga por debajo del
            mapa y tapa la tabla de enlaces (#183). */}
        <div
          className={cn(
            'pointer-events-none absolute overflow-hidden',
            fullscreen
              ? 'left-[env(safe-area-inset-left)] right-[env(safe-area-inset-right)] top-0 bottom-[env(safe-area-inset-bottom)]'
              : 'inset-0 rounded-2xl',
          )}
        >
          <LegendSheet model={modelSinFiltrar} />
        </div>
      </section>



      {/* ③ + ④ Leyenda y enlaces (#1384): ambas a todo lo ancho, apiladas;
          la leyenda va en una sola fila de columnas (desktop; en móvil solo
          la lista de enlaces, la leyenda vive en el sheet del mapa). */}
      <div className="grid grid-cols-1 gap-4 md:gap-5">
        <div className="hidden lg:block">
          <LegendCard model={modelSinFiltrar} />
        </div>
        <LinksTable
          model={modelSinFiltrar}
          hoverLink={hoverLink}
          onHoverLink={setHoverLink}
          hiddenSiteNames={model.hiddenSiteNames}
        />
      </div>

      {/* #2345: aviso previo a la descarga (sin MAC ni IP en el fichero). */}
      <Dialog open={exportOpen} onOpenChange={setExportOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t('topology.export.title')}</DialogTitle>
            <DialogDescription>{t('topology.export.notice')}</DialogDescription>
          </DialogHeader>
          <div className="flex flex-wrap items-center justify-end gap-2 pt-2">
            <button
              type="button"
              onClick={() => {
                mapApi.current.exportSvg?.()
                setExportOpen(false)
              }}
              className="inline-flex h-9 items-center rounded-lg border border-border px-3 text-[13px] font-medium text-text-secondary transition-colors hover:border-accent/40 hover:text-accent"
            >
              {t('topology.export.svg')}
            </button>
            <button
              type="button"
              onClick={() => {
                void mapApi.current.exportPng?.()
                setExportOpen(false)
              }}
              className="inline-flex h-9 items-center rounded-lg bg-accent px-3 text-[13px] font-semibold text-canvas transition-opacity hover:opacity-90"
            >
              {t('topology.export.png')}
            </button>
          </div>
        </DialogContent>
      </Dialog>

      {/* Etiquetado manual de hardware (issue #142 Fase B): clic en un chip
          abre este panel con la MAC preseleccionada; también se abre desde el
          botón "Etiquetar" del header (sin preselección). */}
      <Sheet open={tagSheetOpen} onOpenChange={setTagSheetOpen}>
        <SheetContent side="right" className="w-full max-w-md overflow-y-auto">
          <SheetHeader>
            <SheetTitle className="flex items-center gap-2">
              <Tag className="h-4 w-4 text-accent" strokeWidth={1.75} />
              {t('topology.tagDevices')}
            </SheetTitle>
            <SheetDescription>{t('settings.overrides.caption')}</SheetDescription>
          </SheetHeader>
          <TopologyOverridesManager initialMac={tagMac} />
        </SheetContent>
      </Sheet>
    </div>
  )
}
