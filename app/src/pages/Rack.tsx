// "use no memo": el compilador de React miscompila el patrón de esta página
// (componente top-level + valor useMemo del padre como prop -> referencia
// fuera de ámbito en el bundle). #1151/#1176.
"use no memo"

/**
 * NetPulse - Página Rack `/rack` (rack canvas, fase 1).
 * Canvas con racks y montajes (snap al grid, save explícito), patch de
 * cables port-to-port y visibilidad de cables. Dominio en lib/rackGeometry
 * + lib/rackFaceplates; wire en lib/rackApi (snake_case).
 */
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ReactFlow,
  ReactFlowProvider,
  useNodesState,
  useReactFlow,
  Background,
  BackgroundVariant,
} from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import { Cable, Cctv, Download, Image as ImageIcon, Link2, Monitor, Network, Pencil, Plus, RefreshCw, Router as RouterIcon, Save, Server, Trash2, TriangleAlert, Upload } from 'lucide-react'
import { toast } from 'sonner'
import { SectionHeader } from '@/components/SectionHeader'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from '@/components/ui/alert-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { SegmentedControl } from '@/components/SegmentedControl'
import { RackNode, type RackNodeType } from '@/components/rack/RackNode'
import { MountNode, type MountNodeType } from '@/components/rack/MountNode'
import { COL_PX, U_PX, mountRelPos, rackHeightPx, rackWidthPx, relPosToCell } from '@/components/rack/layout'
import type { CableVisibility, GhostState } from '@/components/rack/types'
import { findSlot, type Footprint } from '@/lib/rackGeometry'
import { FACEPLATES, getFaceplate, layoutPhysicalPorts, seedPorts, suggestFaceplate, type RackPortKind } from '@/lib/rackFaceplates'
import { computeStalePorts } from '@/lib/rackStale'
import { computeRackProblems, type RackProblem } from '@/lib/rackProblems'
import { ProblemsPanel } from '@/components/rack/ProblemsPanel'
import * as api from '@/lib/rackApi'
import type { CableDTO, MountDTO, ProfileDTO, RackDTO } from '@/lib/rackApi'
import type { Router } from '@/data/types'
import { useNetPulse } from '@/data/DataProvider'
import { useServicesVisibility } from '@/hooks/useServicesVisibility'
import { useAuth } from '@/data/AuthContext'

const nodeTypes = { rack: RackNode, mount: MountNode }

interface Working {
  racks: RackDTO[]
  mounts: MountDTO[]
  cables: CableDTO[]
  profiles: Map<string, ProfileDTO>
  audit: Record<string, string>
  problems: api.RackProblemDTO[]
}

let localSeq = 0
const localId = (p: string) => `${p}-local-${++localSeq}`

// #1804: tipos que no se montan en un rack. El resto de clientes cableados sí
// se ofrece: el tipo lo adivina el clasificador y excluir por conjetura era lo
// que dejaba equipos fuera de la lista.
const NOT_RACKABLE = new Set(['movil', 'tablet', 'portatil', 'aspirador', 'videoportero', 'clima', 'caldera'])

function RackCanvas() {
  const { t } = useTranslation()
  const np = useNetPulse()
  // #1151: nombre real de las unidades de flota por MAC (los routers/switches
  // de la flota no están en np.devices - eso son clientes).
  const routerNameByMac = useMemo(
    () => new Map(np.routers.flatMap((r) => (r.mac ? [[r.mac.toUpperCase(), r.name] as const] : []))),
    [np.routers],
  )
  // #1804: los perfiles guardados antes de este cambio solo llevan el id de la
  // boca (snmp-49153 en un switch SNMP). La etiqueta legible se resuelve
  // contra el detalle vivo de cada unidad montada, una vez por MAC.
  const routerIdByMac = useMemo(
    () => new Map(np.routers.flatMap((r) => (r.mac ? [[r.mac.toUpperCase(), r.id] as const] : []))),
    [np.routers],
  )
  const [portLabels, setPortLabels] = useState<Map<string, Record<string, string>>>(new Map())
  // #2010: bocas que el sondeo ve HOY como físicas, por MAC. Los perfiles
  // sembrados antes de 2.51.0 guardaron también LAG, VLAN y virtuales y
  // ninguna ruta los reconciliaba, así que el frontal y el panel de puertos
  // del detalle no coincidían nunca. Con esto el frontal pinta lo vivo y la
  // limpieza de lo guardado es explícita.
  const [livePhysicalPorts, setLivePhysicalPorts] = useState<Map<string, string[]>>(new Map())
  const services = useServicesVisibility()[0]
  const auth = useAuth()
  const isAdmin = auth?.role === 'admin'

  const [working, setWorking] = useState<Working>({ racks: [], mounts: [], cables: [], profiles: new Map(), audit: {}, problems: [] })

  const labelMacs = useMemo(() => {
    const out = new Set<string>()
    for (const m of working.mounts) if (m.device_mac) out.add(m.device_mac.toUpperCase())
    return out
  }, [working.mounts])

  useEffect(() => {
    let cancelled = false
    void (async () => {
      for (const mac of labelMacs) {
        if (portLabels.has(mac) && livePhysicalPorts.has(mac)) continue
        const rid = routerIdByMac.get(mac)
        if (!rid) continue
        try {
          const res = await fetch(`/api/routers/${encodeURIComponent(rid)}`)
          if (!res.ok) continue
          const detail = await res.json()
          const eth: { id?: string; iface?: string; name?: string; label?: string; family?: string }[] = detail?.extras?.ethPorts ?? []
          const map: Record<string, string> = {}
          // #2010: mismo filtro que el sembrado (mountRouter): familia vacía
          // y nada de wlan. Solo se apunta si el sondeo devolvió algo, para
          // no dar por obsoleto un perfil cuando la unidad está caída.
          const live: string[] = []
          for (const p of eth) {
            const id = p.id || p.iface || p.name || ''
            const label = p.label || p.iface || ''
            if (id && label) map[id] = label
            if (id && !p.family && !id.startsWith('wlan')) live.push(id)
          }
          if (!cancelled) {
            setPortLabels((prev) => new Map(prev).set(mac, map))
            if (live.length > 0) setLivePhysicalPorts((prev) => new Map(prev).set(mac, live))
          }
        } catch {
          // Sin detalle: el tooltip cae al id, como antes.
        }
      }
    })()
    return () => {
      cancelled = true
    }
  }, [labelMacs, routerIdByMac, portLabels, livePhysicalPorts])
  const [loaded, setLoaded] = useState(false)
  const [activeRackId, setActiveRackId] = useState<string | null>(null)
  const [patchMode, setPatchMode] = useState(false)
  const [draft, setDraft] = useState<{ mountId: string; portId: string } | null>(null)
  const [visibility, setVisibility] = useState<CableVisibility>('always')
  const [hoverMountId, setHoverMountId] = useState<string | null>(null)
  // Equipo bajo el puntero, para la visibilidad de cables "al pasar". Va aparte
  // de hoverMountId (una boca) para no reconstruir los nodos en cada entrada.
  const [hoverNodeMountId, setHoverNodeMountId] = useState<string | null>(null)
  const [selectedCableId, setSelectedCableId] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [addOpen, setAddOpen] = useState(false)
  const [editOpen, setEditOpen] = useState(false)
  const [editName, setEditName] = useState('')
  const [editU, setEditU] = useState('12')
  const [editLocation, setEditLocation] = useState('')
  const [addName, setAddName] = useState('')
  const [addU, setAddU] = useState('12')
  const [addLocation, setAddLocation] = useState('')
  const [deleteRackOpen, setDeleteRackOpen] = useState(false)
  // #2590: export/import portable del canvas (documento JSON versionado).
  const [exportOpen, setExportOpen] = useState(false)
  const [exportRedact, setExportRedact] = useState(false)
  const [exportPreview, setExportPreview] = useState('')
  const [exportBusy, setExportBusy] = useState(false)
  const [importOpen, setImportOpen] = useState(false)
  const [importMode, setImportMode] = useState<'merge' | 'replace'>('merge')
  const [importDoc, setImportDoc] = useState<unknown | null>(null)
  const [importName, setImportName] = useState('')
  const [importReport, setImportReport] = useState<api.RackImportReport | null>(null)
  const [importBusy, setImportBusy] = useState(false)
  // #2591: export de la elevacion a SVG/PNG.
  const [imageOpen, setImageOpen] = useState(false)
  const [imageScope, setImageScope] = useState<'current' | 'all'>('current')
  const [imageTheme, setImageTheme] = useState<'dark' | 'light'>('dark')
  const [imageRedact, setImageRedact] = useState(false)
  const [imageLabels, setImageLabels] = useState(true)
  const [imageSvg, setImageSvg] = useState('')
  const [imageBusy, setImageBusy] = useState(false)
  const [selectedMountId, setSelectedMountId] = useState<string | null>(null)
  // Diálogo de colocación: se pregunta SIEMPRE (altura U; puertos si es
  // patch panel), venga del picker por clic o por drag & drop.
  const [mountAsk, setMountAsk] = useState<{
    rackId: string
    mac?: string
    deviceType: string
    label: string
    faceplateId?: string
    physicalPorts?: { id: string; kind: RackPortKind; label?: string }[]
    defaultU: number
    isPatch: boolean
    /** punto de drop en coords relativas al rack (coloca donde se soltó) */
    dropRel?: { x: number; y: number }
  } | null>(null)
  const [askU, setAskU] = useState('1')
  const [askPorts, setAskPorts] = useState('24')
  // #1804: ancho del montaje. El rack son 12 columnas; media balda son 6 y un
  // tercio son 4, para meter dos o tres equipos en el mismo U.
  const [askWidth, setAskWidth] = useState<'full' | 'half' | 'third'>('full')

  // Dirty tracking (todo lo que Save debe persistir).
  const [newMountIds, setNewMountIds] = useState<Set<string>>(new Set())
  const [movedMountIds, setMovedMountIds] = useState<Set<string>>(new Set())
  const [deletedMounts, setDeletedMounts] = useState<{ id: string; rackId: string }[]>([])
  const [newCables, setNewCables] = useState<Set<string>>(new Set())
  const [deletedCables, setDeletedCables] = useState<Set<string>>(new Set())
  const [profileChanges, setProfileChanges] = useState<Map<string, ProfileDTO>>(new Map())
  const [rackMoves, setRackMoves] = useState<Map<string, { x: number; y: number }>>(new Map())

  const dirty =
    newMountIds.size > 0 ||
    movedMountIds.size > 0 ||
    deletedMounts.length > 0 ||
    newCables.size > 0 ||
    deletedCables.size > 0 ||
    profileChanges.size > 0 ||
    rackMoves.size > 0

  const draggingRef = useRef(false)
  const { setViewport, screenToFlowPosition } = useReactFlow()

  // Altura restante real de la ventana para el canvas: el contenido superior
  // (header, toolbar, banner de avisos) es variable, un calc fijo se queda corto.
  const canvasWrapRef = useRef<HTMLDivElement>(null)
  const [canvasH, setCanvasH] = useState(560)
  useEffect(() => {
    const el = canvasWrapRef.current
    if (!el) return
    const update = () => setCanvasH(Math.max(320, window.innerHeight - el.getBoundingClientRect().top - 12))
    update()
    const t = setTimeout(update, 400)
    window.addEventListener('resize', update)
    return () => {
      clearTimeout(t)
      window.removeEventListener('resize', update)
    }
  }, [loaded, working.racks.length])

  const fitCanvas = useCallback(() => {
    const row = canvasWrapRef.current
    if (!row || working.racks.length === 0) return
    const W = row.clientWidth - 268 // aside w-64 + gap-3
    const H = canvasH
    let minX = Infinity
    let minY = Infinity
    let maxX = -Infinity
    let maxY = -Infinity
    for (const r of working.racks) {
      const move = rackMoves.get(r.id)
      const x = move?.x ?? r.position_x
      const y = move?.y ?? r.position_y
      minX = Math.min(minX, x)
      minY = Math.min(minY, y)
      maxX = Math.max(maxX, x + rackWidthPx())
      maxY = Math.max(maxY, y + rackHeightPx(r.u_height))
    }
    const pad = 48
    const bw = Math.max(1, maxX - minX)
    const bh = Math.max(1, maxY - minY)
    const zoom = Math.min(1, (W - pad) / bw, (H - pad) / bh)
    setViewport({
      x: (W - bw * zoom) / 2 - minX * zoom,
      y: (H - bh * zoom) / 2 - minY * zoom,
      zoom,
    })
  }, [working.racks, rackMoves, canvasH, setViewport])

  // RF v12 añade la clase light/dark propia; sin colorMode el canvas cae en
  // el tema claro y pisaría los tokens del app. Ligamos al tema real.
  const [lightTheme, setLightTheme] = useState(() => document.documentElement.classList.contains('light'))
  useEffect(() => {
    const obs = new MutationObserver(() => setLightTheme(document.documentElement.classList.contains('light')))
    obs.observe(document.documentElement, { attributes: true, attributeFilter: ['class'] })
    return () => obs.disconnect()
  }, [])
  const [nodes, setNodes, onNodesChange] = useNodesState<RackNodeType | MountNodeType>([])
  // Cables: capa overlay con coordenadas de PANTALLA medidas del DOM.
  // Nada de matemáticas de flujo: se mide donde está pintada cada boca.
  const cableLayerRef = useRef<HTMLDivElement>(null)
  const [portRects, setPortRects] = useState<Record<string, { x: number; y: number }>>({})
  const recomputePortRects = useCallback(() => {
    const layer = cableLayerRef.current
    if (!layer) return
    const base = layer.getBoundingClientRect()
    const out: Record<string, { x: number; y: number }> = {}
    for (const btn of layer.parentElement?.querySelectorAll('button[data-port]') ?? []) {
      const mountId = (btn.closest('[data-mount]') as HTMLElement | null)?.getAttribute('data-mount')
      if (!mountId) continue
      const r = (btn as HTMLElement).getBoundingClientRect()
      out[`${mountId}|${btn.getAttribute('data-port')}`] = {
        x: r.x + r.width / 2 - base.x,
        y: r.y + r.height / 2 - base.y,
      }
    }
    setPortRects(out)
  }, [])
  useEffect(() => {
    const id = requestAnimationFrame(() => recomputePortRects())
    return () => cancelAnimationFrame(id)
  }, [nodes, visibility, recomputePortRects])
  const cancelRef = useRef(0)
  // Última posición de drag (RF puede disparar dragStop con posición previa).
  const dragPosRef = useRef<{ x: number; y: number } | null>(null)
  // Posiciones actuales de los nodos rack (para hit-testing de drops y drags).
  const rackPosRef = useRef<Map<string, { x: number; y: number }>>(new Map())
  useEffect(() => {
    const m = new Map<string, { x: number; y: number }>()
    for (const n of nodes) {
      if (n.type === 'rack') m.set(n.id.replace('rack-', ''), n.position)
    }
    rackPosRef.current = m
  }, [nodes])

  /** Rack cuyo rect contiene el punto (flow coords), con el punto relativo. */
  const rackAtPoint = useCallback((x: number, y: number): { rack: RackDTO; relX: number; relY: number } | null => {
    for (const r of working.racks) {
      const pos = rackPosRef.current.get(r.id) ?? { x: r.position_x, y: r.position_y }
      if (x >= pos.x && x <= pos.x + rackWidthPx() && y >= pos.y && y <= pos.y + rackHeightPx(r.u_height)) {
        return { rack: r, relX: x - pos.x, relY: y - pos.y }
      }
    }
    return null
  }, [working.racks])
  // Los nodos cargan asíncronos: fitView de init no los ve. Reenfocamos cada
  // vez que cambia el número de nodos, con margen y sin pasar de escala 1.
  // Encuadre determinista: calculamos el viewport desde el MODELO (posiciones
  // de rack y tamaños conocidos), sin depender de la medición de RF ni de
  // fitView con nodos asíncronos (race conocida: encuadres a escala 0.3).
  useEffect(() => {
    if (nodes.length === 0) return
    const t1 = requestAnimationFrame(() => {
      cancelRef.current = requestAnimationFrame(() => fitCanvas())
    })
    cancelRef.current = t1
    return () => cancelAnimationFrame(cancelRef.current)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [nodes.length, canvasH])


  const [uplinkUnit, setUplinkUnit] = useState('')
  const reload = useCallback(async () => {
    const b = await api.fetchRackBundle()
    // #1186: la unidad central designada (para el selector del toolbar)
    void api
      .fetchUplinkUnit()
      .then((r) => setUplinkUnit(r.id ?? ''))
      .catch(() => undefined)
    setWorking({
      racks: b.racks,
      mounts: b.mounts,
      cables: b.cables,
      profiles: new Map(b.profiles.map((p) => [p.mac, p])),
      audit: b.audit ?? {},
      problems: b.problems ?? [],
    })
    setNewMountIds(new Set())
    setMovedMountIds(new Set())
    setDeletedMounts([])
    setNewCables(new Set())
    setDeletedCables(new Set())
    setProfileChanges(new Map())
    setRackMoves(new Map())
    setDraft(null)
    setSelectedCableId(null)
    setLoaded(true)
    // Rack activo por defecto: descubrible el botón Eliminar y el destino de
    // los montajes del picker sin necesidad de un clic previo.
    setActiveRackId((cur) => (cur && b.racks.some((r) => r.id === cur) ? cur : b.racks[0]?.id ?? null))
  }, [])

  useEffect(() => {
    reload().catch((e) => toast.error(String(e)))
  }, [reload])

  // --- Modelo derivado ---
  const deviceByMac = useMemo(() => new Map(np.devices.map((d) => [d.mac.toUpperCase(), d])), [np.devices])
  const rackById = useMemo(() => new Map(working.racks.map((r) => [r.id, r])), [working.racks])
  const mountById = useMemo(() => new Map(working.mounts.map((m) => [m.id, m])), [working.mounts])

  const plateFor = useCallback(
    (m: MountDTO) => {
      if (m.device_mac) {
        const prof = working.profiles.get(m.device_mac)
        const plate = getFaceplate(prof?.faceplate_id || m.faceplate_id || '')
        if (plate) return plate
        // Perfil placeholder/vacío: sugerimos por el tipo detectado del
        // dispositivo (un switch nunca debe quedarse sin bocas LAN).
        const devType = deviceByMac.get(m.device_mac.toUpperCase())?.type ?? ''
        return suggestFaceplate(devType) ?? getFaceplate('blank-1u')!
      }
      return getFaceplate(m.faceplate_id || 'blank-1u') || getFaceplate('blank-1u')!
    },
    [working.profiles, deviceByMac],
  )

  const portsFor = useCallback(
    (m: MountDTO) => {
      const plate = plateFor(m)
      if (m.device_mac) {
        const declared = working.profiles.get(m.device_mac)?.ports
        if (declared && declared.length > 0) {
          const zone = plate.portZone ?? { xStart: 0.24, xEnd: 0.94 }
          // #2010: si el sondeo ya dice qué bocas son físicas, el frontal pinta
          // solo esas. Lo guardado sigue intacto hasta que el usuario limpie
          // (banner de puertos obsoletos), así que esto es solo presentación.
          const live = livePhysicalPorts.get(m.device_mac.toUpperCase())
          const liveSet = live && live.length > 0 ? new Set(live) : null
          const kept = liveSet ? declared.filter((p) => liveSet.has(p.id)) : declared
          if (liveSet && kept.length !== declared.length) {
            if (kept.length === 0) return seedPorts(plate)
            return layoutPhysicalPorts(kept.map((p) => ({ id: p.id, kind: p.kind as RackPortKind })), zone)
          }
          // Sanado de layouts legacy: si las bocas declaradas invaden la
          // zona de la etiqueta de su plantilla, se re-disponen con la zona
          // correcta (p. ej. perfiles creados antes de la zona por plantilla).
          const minX = Math.min(...declared.map((p) => p.x))
          if (minX < zone.xStart - 0.02) {
            return layoutPhysicalPorts(
              declared.map((p) => ({ id: p.id, kind: p.kind as RackPortKind })),
              zone,
            )
          }
          return declared
        }
        return seedPorts(plate)
      }
      return seedPorts(plate)
    },
    [working.profiles, plateFor, livePhysicalPorts],
  )


  const statusFor = useCallback(
    (m: MountDTO): 'online' | 'offline' | 'unknown' => {
      if (m.status_pin && m.status_pin !== 'auto') return m.status_pin as 'online' | 'offline' | 'unknown'
      if (!m.device_mac) return 'unknown'
      const d = deviceByMac.get(m.device_mac.toUpperCase())
      if (!d) return 'unknown'
      return d.online ? 'online' : 'offline'
    },
    [deviceByMac],
  )

  const footprintsOfRack = useCallback(
    (rackId: string, excludeMountId?: string): Footprint[] =>
      working.mounts
        .filter((m) => m.rack_id === rackId && m.id !== excludeMountId)
        .map((m) => ({ uStart: m.u_start, uHeight: m.u_height, colStart: m.col_start, colSpan: m.col_span })),
    [working.mounts],
  )

  const capacityFor = useCallback(
    (m: MountDTO) => (plateFor(m).passThrough ? 2 : 1),
    [plateFor],
  )

  const cablesOnPort = useCallback(
    (mountId: string, portId: string) =>
      working.cables.filter(
        (c) =>
          !deletedCables.has(c.id) &&
          ((c.from_mount === mountId && c.from_port === portId) || (c.to_mount === mountId && c.to_port === portId)),
      ),
    [working.cables, deletedCables],
  )

  // #2010: puertos guardados en el perfil que el dispositivo ya no informa
  // como físicos. Se calcula con el sondeo (una consulta por MAC montada, la
  // misma del tooltip) y solo cuando ese sondeo dio bocas: una unidad caída o
  // un perfil sin detalle no marcan nada.
  const stalePorts = useMemo(
    () =>
      computeStalePorts(
        working.mounts,
        working.profiles,
        livePhysicalPorts,
        (mountId, portId) => cablesOnPort(mountId, portId).length > 0,
      ),
    [working.mounts, working.profiles, livePhysicalPorts, cablesOnPort],
  )

  const staleTotal = stalePorts.reduce((n, s) => n + s.ids.length, 0)
  const staleRemovable = stalePorts.reduce((n, s) => n + (s.ids.length - s.cabled.length), 0)
  const staleCabled = stalePorts.reduce((n, s) => n + s.cabled.length, 0)
  const staleUnits = stalePorts
    .map((s) => `${routerNameByMac.get(s.mac) ?? s.mac} (${s.ids.length})`)
    .join(', ')

  // Limpieza explícita: quita del perfil las bocas que ya no existen, dejando
  // intactas las que tienen cable y los kinds/etiquetas de las que sobreviven.
  const [cleaningStale, setCleaningStale] = useState(false)
  const cleanStalePorts = useCallback(async () => {
    const targets = stalePorts
      .map((s) => ({ mac: s.mac, drop: s.ids.filter((id) => !s.cabled.includes(id)) }))
      .filter((s) => s.drop.length > 0)
    if (targets.length === 0) {
      toast.error(t('rack.staleNothing'))
      return
    }
    setCleaningStale(true)
    let removed = 0
    try {
      for (const target of targets) {
        const prof = working.profiles.get(target.mac)
        if (!prof) continue
        const drop = new Set(target.drop)
        await api.upsertProfile(target.mac, {
          faceplate_id: prof.faceplate_id,
          u_height: prof.u_height,
          col_span: prof.col_span,
          color: prof.color,
          ports: prof.ports.filter((p) => !drop.has(p.id)),
        })
        removed += target.drop.length
      }
      toast.success(t('rack.staleCleaned', { count: removed }))
      reload().catch((e) => toast.error(String(e)))
    } catch (e) {
      toast.error(String(e))
    } finally {
      setCleaningStale(false)
    }
  }, [stalePorts, working.profiles, reload, t])

  const mountName = (m: MountDTO) =>
    m.label ||
    deviceByMac.get(m.device_mac?.toUpperCase() ?? '')?.name ||
    routerNameByMac.get(m.device_mac?.toUpperCase() ?? '') ||
    ''

  // #2592: panel de problemas.
  const problems = useMemo(
    () =>
      computeRackProblems({
        server: working.problems,
        mounts: working.mounts,
        cables: working.cables,
        movedMountIds,
        profiles: working.profiles,
        liveByMac: livePhysicalPorts,
      }),
    [working, movedMountIds, livePhysicalPorts],
  )
  const problemMountName = (id?: string) => {
    const m = id ? mountById.get(id) : undefined
    return m ? mountName(m) || t(plateFor(m).nameKey) : ''
  }
  // Un cable roto no se puede pintar (le falta una boca): se marca también su
  // montaje. Si no, con el cable basta.
  const selectProblem = (p: RackProblem) => {
    const drawable = p.cableId !== undefined && !p.kind.startsWith('cable_missing')
    setSelectedCableId(p.cableId ?? null)
    setSelectedMountId(drawable ? null : p.mountId ?? null)
    const rackId = p.mountId ? mountById.get(p.mountId)?.rack_id : undefined
    if (rackId) setActiveRackId(rackId)
    fitCanvas()
  }

  // --- Nodos ---
  useEffect(() => {
    if (!loaded) return
    const ghostByRack = new Map<string, GhostState | null>()
    const next: (RackNodeType | MountNodeType)[] = []
    for (const r of working.racks) {
      const move = rackMoves.get(r.id)
      next.push({
        id: `rack-${r.id}`,
        type: 'rack',
        position: move ?? { x: r.position_x, y: r.position_y },
        draggable: true,
        data: {
          name: r.name,
          location: r.location ?? '',
          uHeight: r.u_height,
          numbering: r.numbering,
          selected: activeRackId === r.id,
          ghost: ghostByRack.get(r.id) ?? null,
          onSelect: () => {
            setActiveRackId(r.id)
            setSelectedMountId(null)
            setSelectedCableId(null)
          },
        },
      })
    }
    for (const m of working.mounts) {
      const rack = rackById.get(m.rack_id)
      if (!rack) continue
      const plate = plateFor(m)
      next.push({
        id: `mount-${m.id}`,
        type: 'mount',
        parentId: `rack-${m.rack_id}`,
        position: mountRelPos(rack.u_height, m.u_start, m.u_height, m.col_start),
        draggable: true,
        selectable: true,
        style: { width: m.col_span * COL_PX, height: m.u_height * U_PX },
        data: {
          plate,
          ports: portsFor(m).map((p) => ({
            ...p,
            label: p.label ?? (m.device_mac ? portLabels.get(m.device_mac.toUpperCase())?.[p.id] : undefined),
          })),
          mountId: m.id,
          label: mountName(m),
          color: m.device_mac ? working.profiles.get(m.device_mac)?.color || undefined : undefined,
          status: statusFor(m),
          selected: selectedMountId === m.id,
          onSelect: () => setSelectedMountId((cur) => (cur === m.id ? null : m.id)),
          onUnmount: isAdmin ? () => unmount(m.id) : undefined,
          patchFacing:
            plate.passThrough === true ||
            plate.artwork === 'switch' ||
            plate.artwork === 'router' ||
            plate.artwork === 'panel' ||
            plate.rows.reduce((n, r) => n + r.count, 0) >= 8,
          portsVisible: patchMode || hoverMountId === m.id,
          portState: (portId: string) => {
            const cabled = cablesOnPort(m.id, portId).length > 0
            const drafting = draft?.mountId === m.id && draft?.portId === portId
            return { cabled, drafting, interactive: patchMode }
          },
          onPortClick: (portId: string) => handlePortClick(m.id, portId),
          onPortEnter: () => setHoverMountId(m.id),
          onPortLeave: () => setHoverMountId((h) => (h === m.id ? null : h)),
        },
      })
    }
    if (!draggingRef.current) setNodes(next)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [loaded, working, activeRackId, patchMode, draft, rackMoves, deletedCables, hoverMountId, selectedMountId, isAdmin, routerNameByMac])

  // handlePortClick se declara después; referencia estable vía ref.
  const portClickRef = useRef<(mountId: string, portId: string) => void>(() => {})
  const handlePortClick = useCallback(
    (mountId: string, portId: string) => portClickRef.current(mountId, portId),
    [],
  )
  useEffect(() => {
    portClickRef.current = (mountId: string, portId: string) => {
      if (!patchMode) return
      if (!draft) {
        setDraft({ mountId, portId })
        return
      }
      if (draft.mountId === mountId && draft.portId === portId) {
        setDraft(null)
        return
      }
      const target = mountById.get(mountId)
      if (!target) return
      const busy = cablesOnPort(mountId, portId).length
      if (busy >= capacityFor(target)) {
        toast.error(t('rack.patchBusy'))
        return
      }
      const c: CableDTO = {
        id: localId('cable'),
        from_mount: draft.mountId,
        from_port: draft.portId,
        to_mount: mountId,
        to_port: portId,
        type: 'ethernet',
        origin: 'manual',
        created_at: Date.now(),
      }
      setWorking((w) => ({ ...w, cables: [...w.cables, c] }))
      setNewCables((s) => new Set(s).add(c.id))
      setDraft(null)
    }
  }, [patchMode, draft, mountById, cablesOnPort, capacityFor, t])

  // --- Drag & snap ---
  const onNodeDrag = useCallback(
    (_: unknown, node: (typeof nodes)[number]) => {
      if (node.type !== 'mount') return
      const mountId = node.id.replace('mount-', '')
      const m = mountById.get(mountId)
      const origRack = m && rackById.get(m.rack_id)
      if (!m || !origRack) return
      const origPos = rackPosRef.current.get(origRack.id) ?? { x: origRack.position_x, y: origRack.position_y }
      dragPosRef.current = node.position
      // El rack destino se decide por el CENTRO del montaje (el top-left
      // puede quedar 6px fuera del rect con agarres centrales).
      const absX = origPos.x + node.position.x
      const absY = origPos.y + node.position.y
      const absCx = absX + (m.col_span * COL_PX) / 2
      const absCy = absY + (m.u_height * U_PX) / 2
      const hit = rackAtPoint(absCx, absCy) ?? { rack: origRack, relX: node.position.x, relY: node.position.y }
      const cell = relPosToCell(hit.rack.u_height, hit.relX, hit.relY, m.u_height)
      const fp = findSlot(hit.rack.u_height, footprintsOfRack(hit.rack.id, mountId), cell.uStart, cell.colStart, m.u_height, m.col_span)
      const ghost: GhostState | null = fp
        ? { ...fp, valid: true }
        : {
            uStart: Math.min(Math.max(cell.uStart, 1), hit.rack.u_height - m.u_height + 1),
            uHeight: m.u_height,
            colStart: Math.min(Math.max(cell.colStart, 0), 12 - m.col_span),
            colSpan: m.col_span,
            valid: false,
          }
      setNodes((ns) =>
        ns.map((n) =>
          n.id === `rack-${hit.rack.id}` && n.type === 'rack'
            ? { ...n, data: { ...n.data, ghost } }
            : n,
        ),
      )
    },
    [mountById, rackById, footprintsOfRack, rackAtPoint, setNodes],
  )

  const onNodeDragStop = useCallback(
    (_: unknown, node: (typeof nodes)[number]) => {
      draggingRef.current = false
      if (node.type === 'rack') {
        const id = node.id.replace('rack-', '')
        setRackMoves((m) => new Map(m).set(id, node.position))
        return
      }
      if (node.type !== 'mount') return
      const mountId = node.id.replace('mount-', '')
      const m = mountById.get(mountId)
      const origRack = m && rackById.get(m.rack_id)
      if (!m || !origRack) return
      const origPos = rackPosRef.current.get(origRack.id) ?? { x: origRack.position_x, y: origRack.position_y }
      const pos = dragPosRef.current ?? node.position
      dragPosRef.current = null
      const absX = origPos.x + pos.x
      const absY = origPos.y + pos.y
      const absCx = absX + (m.col_span * COL_PX) / 2
      const absCy = absY + (m.u_height * U_PX) / 2
      const hit = rackAtPoint(absCx, absCy) ?? { rack: origRack, relX: pos.x, relY: pos.y }
      const cell = relPosToCell(hit.rack.u_height, hit.relX, hit.relY, m.u_height)
      const fp = findSlot(hit.rack.u_height, footprintsOfRack(hit.rack.id, mountId), cell.uStart, cell.colStart, m.u_height, m.col_span)
      setNodes((ns) =>
        ns.map((n) =>
          n.id === `rack-${hit.rack.id}` && n.type === 'rack' ? { ...n, data: { ...n.data, ghost: null } } : n,
        ),
      )
      if (!fp) {
        toast.error(t('rack.noSpace'))
        return
      }
      if (fp.uStart === m.u_start && fp.colStart === m.col_start && hit.rack.id === m.rack_id) return
      // Entre racks el upsert MUEVE la fila (ON CONFLICT rack_id): los
      // cables del montaje sobreviven; no hay delete en el origen.
      setWorking((w) => ({
        ...w,
        mounts: w.mounts.map((mm) =>
          mm.id === mountId ? { ...mm, rack_id: hit.rack.id, u_start: fp.uStart, col_start: fp.colStart } : mm,
        ),
      }))
      if (!newMountIds.has(mountId)) setMovedMountIds((s) => new Set(s).add(mountId))
    },
    [mountById, rackById, footprintsOfRack, rackAtPoint, newMountIds, setNodes, t],
  )

  // --- Montar desde el picker ---
  const mountAt = useCallback(
    (rackId: string, fp: Footprint, partial: Omit<MountDTO, 'id' | 'rack_id' | 'u_start' | 'col_start' | 'status_pin' | 'port_visibility'>) => {
      const m: MountDTO = {
        ...partial,
        id: localId('mount'),
        rack_id: rackId,
        u_start: fp.uStart,
        col_start: fp.colStart,
        status_pin: 'auto',
        port_visibility: 'auto',
      }
      setWorking((w) => ({ ...w, mounts: [...w.mounts, m] }))
      setNewMountIds((s) => new Set(s).add(m.id))
      setActiveRackId(rackId)
    },
    [],
  )

  const prepareDeviceMount = useCallback(
    (
      mac: string,
      deviceType: string,
      label: string,
      physicalPorts?: { id: string; kind: RackPortKind; label?: string }[],
      rackId?: string,
      dropRel?: { x: number; y: number },
    ) => {
      const rid = rackId ?? activeRackId ?? working.racks[0]?.id
      if (!rid || !rackById.get(rid)) {
        toast.error(t('rack.emptyHint'))
        return
      }
      const existing = working.profiles.get(mac)
      // Sin sugerencia para el tipo detectado: faceplate genérico 1U (el
      // usuario lo afina después); mejor eso que un placeholder sin puertos
      // por el que el auto-cableado no puede parchar. Un perfil placeholder
      // (faceplate vacío) también se sustituye por la sugerencia.
      const plate =
        (existing ? getFaceplate(existing.faceplate_id) : undefined) ??
        suggestFaceplate(deviceType) ??
        getFaceplate('server-1u')
      const defU = existing?.u_height ?? plate?.uHeight ?? 1
      setMountAsk({
        rackId: rid,
        mac,
        deviceType,
        label,
        physicalPorts,
        faceplateId: plate?.id ?? 'server-1u',
        defaultU: defU,
        isPatch: false,
        dropRel,
      })
      setAskU(String(defU))
      setAskWidth('full')
    },
    [activeRackId, working.racks, rackById, working.profiles, t],
  )

  const prepareAccessoryMount = useCallback(
    (faceplateId: string, rackId?: string, dropRel?: { x: number; y: number }) => {
      const rid = rackId ?? activeRackId ?? working.racks[0]?.id
      const rack = rid ? rackById.get(rid) : undefined
      const plate = getFaceplate(faceplateId)
      if (!rack || !plate) {
        toast.error(t('rack.emptyHint'))
        return
      }
      const isPatch = plate.passThrough === true
      setMountAsk({ rackId: rid!, deviceType: '', label: '', faceplateId, defaultU: plate.uHeight, isPatch, dropRel })
      setAskU(String(plate.uHeight))
      setAskPorts(faceplateId === 'patch-panel-12p' ? '12' : faceplateId === 'patch-panel-48p' ? '48' : '24')
      setAskWidth('full')
    },
    [activeRackId, working.racks, rackById, t],
  )

  // Confirmación del diálogo: hueco final según la altura elegida y staging.
  const commitMount = useCallback(() => {
    const ask = mountAsk
    if (!ask) return
    const rack = rackById.get(ask.rackId)
    if (!rack) return
    // Patch panel: el nº de puertos elegido decide la variante del catálogo.
    let faceplateId = ask.faceplateId ?? ''
    let uHeight = Math.min(45, Math.max(1, parseInt(askU, 10) || ask.defaultU))
    if (ask.isPatch) {
      faceplateId = askPorts === '12' ? 'patch-panel-12p' : askPorts === '48' ? 'patch-panel-48p' : 'patch-panel-1u'
      // La altura la impone la variante (48p = 2U).
      uHeight = getFaceplate(faceplateId)?.uHeight ?? uHeight
    }
    const plate = getFaceplate(faceplateId)
    // #1804: un panel de parcheo manda su ancho de plantilla; el resto usa el
    // que eligio el usuario (completo, media balda o un tercio).
    const colSpan = ask.isPatch ? (plate?.colSpan ?? 12) : askWidth === 'half' ? 6 : askWidth === 'third' ? 4 : 12
    // Coloca donde se soltó (snap al hueco libre más cercano a ese punto);
    // sin punto de drop, el primer hueco libre desde abajo.
    let dropU = 1
    let dropCol = 0
    if (ask.dropRel) {
      const cell = relPosToCell(rack.u_height, ask.dropRel.x, ask.dropRel.y, uHeight)
      dropU = cell.uStart
      dropCol = cell.colStart
    }
    const fp = findSlot(rack.u_height, footprintsOfRack(rack.id), dropU, dropCol, uHeight, colSpan)
    if (!fp) {
      toast.error(t('rack.noSpace'))
      return
    }
    if (ask.mac) {
      const existing = working.profiles.get(ask.mac)
      if (plate && (!existing || (existing.ports.length === 0 && !existing.faceplate_id) || existing.u_height !== uHeight || existing.col_span !== colSpan)) {
        const prof: ProfileDTO = {
          mac: ask.mac,
          faceplate_id: plate.id,
          u_height: uHeight,
          col_span: colSpan,
          color: '',
          // Bocas físicas reales cuando el poller las conoce (flota);
          // si no, la plantilla siembra las típicas. La zona horizontal
          // viene de la plantilla para no pisar la etiqueta.
          ports:
            ask.physicalPorts && ask.physicalPorts.length > 0
              ? layoutPhysicalPorts(ask.physicalPorts, plate.portZone)
              : seedPorts(plate),
        }
        setProfileChanges((pm) => new Map(pm).set(ask.mac!, prof))
        setWorking((w) => ({ ...w, profiles: new Map(w.profiles).set(ask.mac!, prof) }))
      }
    }
    mountAt(rack.id, fp, {
      device_mac: ask.mac ?? '',
      faceplate_id: faceplateId,
      u_height: uHeight,
      col_span: colSpan,
      label: ask.label,
    })
    setMountAsk(null)
  }, [mountAsk, askU, askPorts, askWidth, rackById, footprintsOfRack, working.profiles, mountAt, t])

  // Los routers de flota traen sus bocas reales del poller (extras.ethPorts).
  const mountRouter = useCallback(
    async (router: { id: string; mac?: string; name: string }, rackId?: string, dropRel?: { x: number; y: number }) => {
      if (!router.mac) return
      let physical: { id: string; kind: RackPortKind; label?: string }[] | undefined
      try {
        const res = await fetch(`/api/routers/${encodeURIComponent(router.id)}`)
        if (res.ok) {
          const detail = await res.json()
          const eth: { id?: string; iface?: string; name?: string; label?: string; family?: string }[] =
            detail?.extras?.ethPorts ?? []
          physical = eth
            // #1804: `family` sale del ifType IANA del sondeo. vlan, lag,
            // bridge, tunnel y virtual no son bocas del frontal: un Omada
            // declara vlan1 (ifIndex 1) y el port-channel (32769) como
            // ethernet y ocupaban sitio en el panel. Las bocas físicas llegan
            // sin familia.
            .filter((p) => !p.family)
            .map((p) => ({ id: p.id || p.iface || p.name || '', label: p.label || p.iface || '' }))
            .filter((p) => p.id && !p.id.startsWith('wlan'))
            .map((p) => {
              // #1804: el id sigue siendo la clave (snmp-49153); el label es lo
              // que se pinta en el tooltip, para no enseñar un ifIndex.
              const k = /sfp\+|10g|fiber|fibre/i.test(p.id) ? 'sfp+' : /sfp/i.test(p.id) ? 'sfp' : 'rj45'
              return { id: p.id, kind: k as RackPortKind, label: p.label || undefined }
            })
        }
      } catch {
        physical = undefined
      }
      prepareDeviceMount(router.mac, 'router', router.name, physical, rackId, dropRel)
    },
    [prepareDeviceMount],
  )

  // --- Rack ops ---
  const openAddRack = useCallback(() => {
    setAddName(`Rack ${working.racks.length + 1}`)
    setAddU('12')
    setAddLocation('')
    setAddOpen(true)
  }, [working.racks.length])

  const submitAddRack = useCallback(async () => {
    // A la derecha del último rack para que nazcan separados visualmente.
    const maxX = working.racks.reduce((acc, r) => Math.max(acc, (rackMoves.get(r.id)?.x ?? r.position_x) + rackWidthPx()), 0)
    try {
      const r = await api.createRack({
        name: addName.trim() || 'Rack',
        u_height: Math.min(45, Math.max(1, parseInt(addU, 10) || 12)),
        location: addLocation.trim(),
        position_x: working.racks.length === 0 ? 40 : maxX + 40,
        position_y: 40,
      })
      setWorking((w) => ({ ...w, racks: [...w.racks, r] }))
      setActiveRackId(r.id)
      setAddOpen(false)
    } catch (e) {
      toast.error(String(e))
    }
  }, [working.racks, rackMoves, addName, addU, addLocation])

  const openEditRack = useCallback(() => {
    const r = activeRackId ? rackById.get(activeRackId) : undefined
    if (!r) return
    setEditName(r.name)
    setEditU(String(r.u_height))
    setEditLocation(r.location ?? '')
    setEditOpen(true)
  }, [activeRackId, rackById])

  const submitEditRack = useCallback(async () => {
    const r = activeRackId ? rackById.get(activeRackId) : undefined
    if (!r) return
    try {
      await api.saveRack({
        ...r,
        name: editName.trim() || r.name,
        u_height: Math.min(45, Math.max(1, parseInt(editU, 10) || r.u_height)),
        location: editLocation.trim(),
      })
      toast.success(t('rack.rackUpdated'))
      setEditOpen(false)
      await reload()
    } catch (e) {
      toast.error(String(e))
    }
  }, [activeRackId, rackById, editName, editU, editLocation, reload, t])

  const confirmDeleteRack = useCallback(async () => {
    const rackId = activeRackId
    if (!rackId) return
    try {
      await api.deleteRack(rackId)
      toast.success(t('rack.rackDeleted'))
      setDeleteRackOpen(false)
      await reload()
    } catch (e) {
      toast.error(String(e))
    }
  }, [activeRackId, reload, t])

  // --- Save explícito: nada persiste sin Save ---
  const save = useCallback(async () => {
    setSaving(true)
    try {
      for (const [id, pos] of rackMoves) {
        const r = rackById.get(id)
        if (r) await api.saveRack({ ...r, position_x: pos.x, position_y: pos.y })
      }
      const rackIds = new Set<string>()
      for (const m of working.mounts) {
        if (newMountIds.has(m.id) || movedMountIds.has(m.id)) rackIds.add(m.rack_id)
      }
      for (const d of deletedMounts) rackIds.add(d.rackId)
      for (const rid of rackIds) {
        const upsert = working.mounts.filter((m) => m.rack_id === rid && (newMountIds.has(m.id) || movedMountIds.has(m.id)))
        const del = deletedMounts.filter((d) => d.rackId === rid).map((d) => d.id)
        await api.saveLayout({ rack_id: rid, upsert, delete: del })
      }
      for (const [mac, prof] of profileChanges) {
        await api.upsertProfile(mac, {
          faceplate_id: prof.faceplate_id,
          u_height: prof.u_height,
          col_span: prof.col_span,
          color: prof.color,
          ports: prof.ports,
        })
      }
      // Un cable persistido que toca un montaje borrado no se borra a pie:
      // la cascada del layout (ON DELETE CASCADE) ya se lo llevó.
      const deletedMountIds = new Set(deletedMounts.map((d) => d.id))
      for (const cid of deletedCables) {
        if (newCables.has(cid)) continue
        const c = working.cables.find((cc) => cc.id === cid)
        if (c && (deletedMountIds.has(c.from_mount) || deletedMountIds.has(c.to_mount))) continue
        await api.deleteCable(cid).catch(() => undefined)
      }
      for (const c of working.cables) {
        if (!newCables.has(c.id)) continue
        if (deletedMountIds.has(c.from_mount) || deletedMountIds.has(c.to_mount)) continue
        const created = await api.addCable({
          from_mount: c.from_mount,
          from_port: c.from_port,
          to_mount: c.to_mount,
          to_port: c.to_port,
          type: c.type,
          label: c.label,
          properties: c.properties,
          origin: c.origin,
        })
        setWorking((w) => ({ ...w, cables: w.cables.map((cc) => (cc.id === c.id ? created : cc)) }))
      }
      toast.success(t('rack.saved'))
      await reload()
      np.refresh()
    } catch (e) {
      toast.error(`${t('rack.saveFailed')}: ${String(e)}`)
    } finally {
      setSaving(false)
    }
  }, [working, rackById, rackMoves, newMountIds, movedMountIds, deletedMounts, profileChanges, deletedCables, newCables, reload, np, t])

  // api.saveRack no existe aún: lo añadimos (UpdateRack endpoint ya existe en Go).
  // Desmontar: el montaje sale del rack (staging); sus cables se descartan
  // del working copy (al guardar, el layout borra el montaje y la cascada
  // del server se lleva los cables).
  // Refs para que el compiler pueda estabilizar el callback (deps de maps/sets).
  const mountByIdRef = useRef<Map<string, MountDTO>>(new Map())
  useEffect(() => {
    mountByIdRef.current = mountById
  }, [mountById])
  const newMountIdsRef = useRef<Set<string>>(new Set())
  useEffect(() => {
    newMountIdsRef.current = newMountIds
  }, [newMountIds])

  // Función plana (no useCallback): el compiler no logra preservar su
  // memoización manual por las lecturas de ref; los consumidores usan ref.
  const unmount = (mountId: string) => {
      const m = mountByIdRef.current.get(mountId)
      if (!m) return
      setWorking((w) => ({
        ...w,
        mounts: w.mounts.filter((mm) => mm.id !== mountId),
        cables: w.cables.filter((c) => c.from_mount !== mountId && c.to_mount !== mountId),
      }))
      if (newMountIdsRef.current.has(mountId)) {
        setNewMountIds((prev) => {
          const n = new Set(prev)
          n.delete(mountId)
          return n
        })
      } else {
        setDeletedMounts((d) => [...d, { id: mountId, rackId: m.rack_id }])
        setMovedMountIds((prev) => {
          const n = new Set(prev)
          n.delete(mountId)
          return n
        })
      }
      setSelectedMountId(null)
      toast.success(t('rack.unmounted'))
  }
  const unmountRef = useRef(unmount)
  useEffect(() => {
    unmountRef.current = unmount
  })

  // #1186: cambia la unidad central del auto-cableado y refresca el bundle
  // (el sync de cables detectados corre en la lectura del GET).
  const changeUplinkUnit = useCallback(
    async (id: string) => {
      try {
        await api.setUplinkUnit(id)
        setUplinkUnit(id)
        toast.success(t('rack.uplinkUnitSet'))
        await reload()
      } catch (e) {
        toast.error(String(e))
      }
    },
    [reload, t],
  )

  const runImport = useCallback(async () => {
    if (dirty) {
      toast.error(t('rack.importNeedsSave'))
      return
    }
    try {
      const res = await api.importCables()
      toast.success(
        t('rack.importResult', { created: res.created, skipped: res.skipped, noFree: res.noFreePort }),
      )
      await reload()
    } catch (e) {
      toast.error(String(e))
    }
  }, [dirty, reload, t])

  const loadExportPreview = useCallback(
    async (redact: boolean) => {
      setExportBusy(true)
      try {
        const doc = await api.exportRackFile(redact)
        setExportPreview(JSON.stringify(doc, null, 2))
      } catch (e) {
        toast.error(`${t('rack.transferFailed')}: ${String(e)}`)
      } finally {
        setExportBusy(false)
      }
    },
    [t],
  )

  const openExport = useCallback(() => {
    setExportRedact(false)
    setExportOpen(true)
    void loadExportPreview(false)
  }, [loadExportPreview])

  const downloadExport = useCallback(async () => {
    try {
      const doc = await api.exportRackFile(exportRedact)
      const blob = new Blob([JSON.stringify(doc, null, 2)], { type: 'application/json' })
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `netpulse-rack${exportRedact ? '-redacted' : ''}-${new Date().toISOString().slice(0, 10)}.json`
      a.click()
      URL.revokeObjectURL(url)
    } catch (e) {
      toast.error(`${t('rack.transferFailed')}: ${String(e)}`)
    }
  }, [exportRedact, t])

  const onImportFile = useCallback(
    async (e: React.ChangeEvent<HTMLInputElement>) => {
      const file = e.target.files?.[0]
      setImportReport(null)
      if (!file) {
        setImportDoc(null)
        setImportName('')
        return
      }
      setImportName(file.name)
      try {
        const parsed: unknown = JSON.parse(await file.text())
        setImportDoc(parsed)
      } catch {
        setImportDoc(null)
        toast.error(t('rack.importInvalid'))
      }
    },
    [t],
  )

  const runImportCheck = useCallback(async () => {
    if (!importDoc) return
    setImportBusy(true)
    try {
      setImportReport(await api.importRackFile(importDoc, importMode, true))
    } catch (e) {
      setImportReport(null)
      toast.error(`${t('rack.transferFailed')}: ${String(e)}`)
    } finally {
      setImportBusy(false)
    }
  }, [importDoc, importMode, t])

  const runImportFile = useCallback(async () => {
    if (!importDoc) return
    if (dirty) {
      toast.error(t('rack.importNeedsSave'))
      return
    }
    setImportBusy(true)
    try {
      await api.importRackFile(importDoc, importMode, false)
      toast.success(t('rack.importDone'))
      setImportOpen(false)
      setImportDoc(null)
      setImportName('')
      setImportReport(null)
      await reload()
    } catch (e) {
      toast.error(`${t('rack.transferFailed')}: ${String(e)}`)
    } finally {
      setImportBusy(false)
    }
  }, [dirty, importDoc, importMode, reload, t])

  const openImage = useCallback(() => {
    setImageScope(activeRackId ? 'current' : 'all')
    setImageTheme(lightTheme ? 'light' : 'dark')
    setImageRedact(false)
    setImageLabels(true)
    setImageOpen(true)
  }, [activeRackId, lightTheme])

  useEffect(() => {
    if (!imageOpen) return
    let cancelled = false
    setImageBusy(true)
    const rack = imageScope === 'current' && activeRackId ? activeRackId : undefined
    void (async () => {
      try {
        const svg = await api.fetchRackElevation({ rack, theme: imageTheme, redact: imageRedact, labels: imageLabels })
        if (!cancelled) setImageSvg(svg)
      } catch (e) {
        if (!cancelled) {
          setImageSvg('')
          toast.error(`${t('rack.imageFailed')}: ${String(e)}`)
        }
      } finally {
        if (!cancelled) setImageBusy(false)
      }
    })()
    return () => {
      cancelled = true
    }
  }, [imageOpen, imageScope, imageTheme, imageRedact, imageLabels, activeRackId, t])

  // CSP img-src 'self' data: -> la vista previa va como data URL, no blob:.
  const imageDataUrl = useMemo(
    () => (imageSvg ? `data:image/svg+xml;charset=utf-8,${encodeURIComponent(imageSvg)}` : ''),
    [imageSvg],
  )

  const downloadImage = useCallback(
    async (kind: 'svg' | 'png') => {
      if (!imageSvg) return
      const rackName = imageScope === 'current' && activeRackId ? rackById.get(activeRackId)?.name ?? 'rack' : 'all'
      const safe = rackName.replace(/[^a-zA-Z0-9._-]+/g, '-')
      const base = `netpulse-rack-${safe}${imageRedact ? '-redacted' : ''}-${new Date().toISOString().slice(0, 10)}`
      try {
        if (kind === 'svg') {
          downloadBlob(new Blob([imageSvg], { type: 'image/svg+xml' }), `${base}.svg`)
          return
        }
        downloadBlob(await rasterizeSvg(imageSvg, 2), `${base}.png`)
      } catch (e) {
        toast.error(`${t('rack.imageFailed')}: ${String(e)}`)
      }
    },
    [imageSvg, imageRedact, imageScope, activeRackId, rackById, t],
  )

  // Drop desde el picker: punto en coords de flow, rack destino y diálogo
  // de colocación (mismo flujo que el clic).
  const onPickerDrop = useCallback(
    (e: React.DragEvent) => {
      e.preventDefault()
      const raw = e.dataTransfer.getData(DND_MIME)
      if (!raw) return
      let payload: PickerDragPayload
      try {
        payload = JSON.parse(raw)
      } catch {
        return
      }
      const flow = screenToFlowPosition({ x: e.clientX, y: e.clientY })
      const hit = rackAtPoint(flow.x, flow.y)
      if (!hit) {
        toast.error(t('rack.dropNoRack'))
        return
      }
      const dropRel = { x: hit.relX, y: hit.relY }
      if (payload.type === 'accessory' && payload.faceplateId) {
        prepareAccessoryMount(payload.faceplateId, hit.rack.id, dropRel)
      } else if (payload.type === 'router' && payload.routerId && payload.mac) {
        void mountRouter({ id: payload.routerId, mac: payload.mac, name: payload.label ?? '' }, hit.rack.id, dropRel)
      } else if (payload.type === 'device' && payload.mac) {
        prepareDeviceMount(payload.mac, payload.deviceType ?? '', payload.label ?? '', undefined, hit.rack.id, dropRel)
      }
    },
    [screenToFlowPosition, rackAtPoint, prepareAccessoryMount, mountRouter, prepareDeviceMount, t],
  )

  // --- Selección: montajes vía onSelectionChange; Delete gestiona cable o montaje ---
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setDraft(null)
        setSelectedCableId(null)
        setSelectedMountId(null)
      }
      if (e.key === 'Delete' || e.key === 'Backspace') {
        if (selectedCableId) {
          setDeletedCables((s) => new Set(s).add(selectedCableId))
          setWorking((w) => ({ ...w, cables: w.cables.filter((c) => c.id !== selectedCableId) }))
          setSelectedCableId(null)
          toast.success(t('rack.cableDeleted'))
        } else if (selectedMountId) {
          unmountRef.current(selectedMountId)
        }
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [selectedCableId, selectedMountId, t])

  // --- Picker data ---
  const mountedMacs = useMemo(
    () => new Set(working.mounts.map((m) => m.device_mac?.toUpperCase() ?? '')),
    [working.mounts],
  )
  // Solo cableados: el rack es físico; WiFi (2.4/5/6/60 GHz) queda fuera.
  const unmountedDevices = useMemo(
    () =>
      // #1804: el criterio es "cliente cableado que se puede atornillar", no
      // una lista corta de tipos. El allowlist anterior (switch, servidor,
      // ordenador, camara) dejaba fuera módems, placas SBC, impresoras y todo
      // lo que el clasificador no supo etiquetar (`desconocido`), y el
      // reportero veía 7 de sus 32 clientes. El tipo es una heurística, así
      // que se excluye solo lo que no tiene sentido en una balda: equipos
      // portátiles y electrodomésticos de sala.
      np.devices.filter(
        (d) =>
          !mountedMacs.has(d.mac.toUpperCase()) &&
          (d.band === 'cable' || d.band === '—') &&
          d.infra !== 'ct' &&
          d.infra !== 'vm' &&
          !NOT_RACKABLE.has(d.type),
      ),
    [np.devices, mountedMacs],
  )
  const unmountedRouters = useMemo(
    () => np.routers.filter((r) => r.mac && !mountedMacs.has(r.mac.toUpperCase())),
    [np.routers, mountedMacs],
  )
  const accessoryPlates = useMemo(() => FACEPLATES.filter((p) => p.group === 'accessory'), [])

  if (!services.rack) {
    return (
      <div className="flex h-full flex-col">
        <div className="mx-auto my-auto max-w-md rounded-xl border border-border bg-surface p-6 text-center">
          <TriangleAlert size={24} className="mx-auto mb-2 text-warn" aria-hidden />
          <p className="text-sm font-semibold text-text-primary">{t('rack.disabledTitle')}</p>
          <p className="mt-1 text-[13px] text-text-secondary">{t('rack.disabledText')}</p>
        </div>
      </div>
    )
  }

  return (
      <div className="flex h-full flex-col">
      {/* Aviso beta: vista en desarrollo, no usar en producción */}
      <div
        className="mb-3 flex items-start gap-3 rounded-xl border border-warn/40 bg-warn/10 px-4 py-3"
        role="note"
        data-testid="rack-beta-banner"
      >
        <TriangleAlert size={18} className="mt-0.5 shrink-0 text-warn" aria-hidden />
        <div className="min-w-0">
          <p className="text-[13px] font-semibold text-text-primary">{t('rack.betaTitle')}</p>
          <p className="mt-0.5 text-[12px] leading-snug text-text-secondary">{t('rack.betaText')}</p>
        </div>
      </div>

      <SectionHeader title={t('rack.title')}>
        <p className="mt-0.5 text-sm text-text-secondary">{t('rack.subtitle')}</p>
      </SectionHeader>

      {/* Toolbar */}
      <div className="mt-3 flex flex-wrap items-center gap-2">
        {/* #1186: unidad central del auto-cableado (su FDB es la verdad) */}
        <div className="flex h-9 items-center gap-1.5 rounded-xl border border-border bg-surface px-3">
          <span className="text-[12px] text-text-muted">{t('rack.uplinkUnit')}</span>
          <Select value={uplinkUnit} onValueChange={(v) => void changeUplinkUnit(v)}>
            <SelectTrigger className="h-7 w-44 border-0 bg-transparent px-1 text-[13px] text-text-secondary">
              <SelectValue placeholder={t('rack.uplinkUnitNone')} />
            </SelectTrigger>
            <SelectContent>
              {np.routers
                .filter((r) => r.mac)
                .map((r) => (
                  <SelectItem key={r.id} value={r.id}>
                    {r.name}
                  </SelectItem>
                ))}
            </SelectContent>
          </Select>
        </div>
        <button
          type="button"
          onClick={openAddRack}
          disabled={!isAdmin}
          className="flex h-9 items-center gap-1.5 rounded-xl border border-border bg-surface px-3 text-[13px] font-medium text-text-secondary transition-colors hover:border-accent/40 hover:text-accent disabled:opacity-50"
        >
          <Plus size={15} /> {t('rack.addRack')}
        </button>
        <button
          type="button"
          onClick={() => setPatchMode((p) => !p)}
          disabled={!isAdmin}
          aria-pressed={patchMode}
          className={
            'flex h-9 items-center gap-1.5 rounded-xl border px-3 text-[13px] font-medium transition-colors disabled:opacity-50 ' +
            (patchMode ? 'border-accent/60 bg-accent/10 text-accent' : 'border-border bg-surface text-text-secondary hover:border-accent/40 hover:text-accent')
          }
        >
          <Cable size={15} /> {t('rack.patch')}
        </button>
        <SegmentedControl<CableVisibility>
          ariaLabel={t('rack.visibility')}
          options={[
            { value: 'hover', label: t('rack.visibilityHover') },
            { value: 'always', label: t('rack.visibilityAlways') },
            { value: 'hidden', label: t('rack.visibilityHidden') },
          ]}
          value={visibility}
          onChange={setVisibility}
          size="sm"
        />
        <button
          type="button"
          onClick={() => void runImport()}
          disabled={!isAdmin}
          className="flex h-9 items-center gap-1.5 rounded-xl border border-border bg-surface px-3 text-[13px] font-medium text-text-secondary transition-colors hover:border-accent/40 hover:text-accent disabled:opacity-50"
        >
          <Link2 size={15} /> {t('rack.import')}
        </button>
        <button
          type="button"
          onClick={openExport}
          className="flex h-9 items-center gap-1.5 rounded-xl border border-border bg-surface px-3 text-[13px] font-medium text-text-secondary transition-colors hover:border-accent/40 hover:text-accent"
        >
          <Download size={15} /> {t('rack.export')}
        </button>
        <button
          type="button"
          onClick={openImage}
          disabled={working.racks.length === 0}
          className="flex h-9 items-center gap-1.5 rounded-xl border border-border bg-surface px-3 text-[13px] font-medium text-text-secondary transition-colors hover:border-accent/40 hover:text-accent disabled:opacity-50"
        >
          <ImageIcon size={15} /> {t('rack.image')}
        </button>
        <button
          type="button"
          onClick={() => setImportOpen(true)}
          disabled={!isAdmin}
          className="flex h-9 items-center gap-1.5 rounded-xl border border-border bg-surface px-3 text-[13px] font-medium text-text-secondary transition-colors hover:border-accent/40 hover:text-accent disabled:opacity-50"
        >
          <Upload size={15} /> {t('rack.importTitle')}
        </button>
        <div className="ml-auto flex items-center gap-2">
          {activeRackId && (
            <button
              type="button"
              onClick={openEditRack}
              disabled={!isAdmin}
              className="flex h-9 items-center gap-1.5 rounded-xl border border-border bg-surface px-3 text-[13px] font-medium text-text-secondary transition-colors hover:border-accent/40 hover:text-accent disabled:opacity-50"
            >
              <Pencil size={15} /> {t('rack.editRack')}
            </button>
          )}
          {activeRackId && (
            <button
              type="button"
              onClick={() => setDeleteRackOpen(true)}
              disabled={!isAdmin}
              className="flex h-9 items-center gap-1.5 rounded-xl border border-border bg-surface px-3 text-[13px] font-medium text-text-secondary transition-colors hover:border-danger/50 hover:text-danger disabled:opacity-50"
            >
              <Trash2 size={15} /> {t('rack.deleteRack')}
            </button>
          )}
          <button
            type="button"
            onClick={save}
            disabled={!dirty || saving || !isAdmin}
            className="flex h-9 items-center gap-1.5 rounded-xl bg-accent px-4 text-[13px] font-semibold text-black transition-opacity disabled:opacity-40"
          >
            <Save size={15} /> {saving ? t('rack.saving') : t('rack.save')}
            {dirty && <span className="ml-0.5 inline-block h-1.5 w-1.5 rounded-full bg-black/70" aria-label={t('rack.unsaved')} />}
          </button>
        </div>
      </div>

      {/* #2010: perfiles sembrados antes de 2.51.0 conservan LAG/VLAN/CPU.
          El frontal ya pinta solo lo vivo; esto ofrece limpiar lo guardado. */}
      {stalePorts.length > 0 && (
        <div
          className="mt-3 flex flex-wrap items-start gap-3 rounded-xl border border-warn/30 bg-warn/10 px-4 py-3"
          role="note"
          data-testid="rack-stale-ports"
        >
          <TriangleAlert size={16} className="mt-0.5 shrink-0 text-warn" aria-hidden />
          <div className="min-w-0 flex-1">
            <p className="text-[13px] font-semibold text-text-primary">
              {t('rack.staleTitle', { count: staleTotal })}
            </p>
            <p className="mt-0.5 text-[12px] leading-snug text-text-secondary">
              {t('rack.staleHint', { units: staleUnits })}
            </p>
            {staleCabled > 0 && (
              <p className="mt-1 text-[12px] leading-snug text-warn">
                {t('rack.staleCabled', { count: staleCabled })}
              </p>
            )}
          </div>
          <button
            type="button"
            onClick={() => void cleanStalePorts()}
            disabled={!isAdmin || cleaningStale || staleRemovable === 0}
            className="flex h-8 items-center gap-1.5 rounded-lg border border-warn/40 bg-surface px-3 text-[12px] font-semibold text-warn transition-colors hover:bg-warn/10 disabled:opacity-40"
          >
            <RefreshCw size={14} /> {t('rack.staleClean')}
          </button>
        </div>
      )}

      <div ref={canvasWrapRef} className="mt-3 flex gap-3" style={{ height: canvasH }}>
        {/* Picker (izquierda, arrastrable al canvas) */}
        <RackPicker
          isAdmin={isAdmin}
          unmountedRouters={unmountedRouters}
          unmountedDevices={unmountedDevices}
          accessoryPlates={accessoryPlates}
          onRouter={(r) => void mountRouter(r)}
          onDevice={(d) => prepareDeviceMount(d.mac, d.type, d.name)}
          onAccessory={(id) => prepareAccessoryMount(id)}
        />

        {/* Canvas */}
        <div className="relative min-w-0 flex-1 overflow-hidden rounded-xl border border-border bg-canvas">
          {!loaded ? null : working.racks.length === 0 ? (
            <div className="flex h-full flex-col items-center justify-center gap-3 text-text-secondary">
              <Server size={32} className="opacity-40" />
              <p className="text-sm">{t('rack.empty')}</p>
              {isAdmin && (
                <button
                  type="button"
                  onClick={openAddRack}
                  className="flex h-9 items-center gap-1.5 rounded-xl bg-accent px-4 text-[13px] font-semibold text-black"
                >
                  <Plus size={15} /> {t('rack.addRack')}
                </button>
              )}
            </div>
          ) : (
            <>
            <ReactFlow
              nodes={nodes}
              onNodesChange={onNodesChange}
              onNodeDragStart={() => {
                draggingRef.current = true
              }}
              onNodeDrag={onNodeDrag}
              onNodeDragStop={onNodeDragStop}
              onNodeMouseEnter={(_, n) => {
                if (n.type === 'mount') setHoverNodeMountId(n.id.replace('mount-', ''))
              }}
              onNodeMouseLeave={() => setHoverNodeMountId(null)}
              nodeTypes={nodeTypes}
              deleteKeyCode={null}
              nodesConnectable={false}
              elementsSelectable={false}
              onPaneClick={() => {
                setSelectedMountId(null)
                setSelectedCableId(null)
              }}
              onMove={() => recomputePortRects()}
              onDragOver={(e) => {
                e.preventDefault()
                e.dataTransfer.dropEffect = 'copy'
              }}
              onDrop={onPickerDrop}
              minZoom={0.25}
              maxZoom={2.5}
              // @xyflow v13: forceColorMode prop removed; forcing mode via
              // the .react-flow.light/.dark class is the documented successor.
              className={lightTheme ? 'light' : 'dark'}
              proOptions={{ hideAttribution: true }}
            >
              <Background variant={BackgroundVariant.Dots} gap={24} size={1} />
            </ReactFlow>
            {/* Capa de cables: overlay en coordenadas de pantalla medidas del
                DOM (rects reales de las bocas), curva con comba colgante. */}
            <div ref={cableLayerRef} className="pointer-events-none absolute inset-0 z-10">
              <svg className="absolute inset-0 h-full w-full" style={{ pointerEvents: 'none' }}>
                {working.cables.map((c) => {
                  const sel = c.id === selectedCableId
                  if (!sel && visibility === 'hidden') return null
                  if (
                    !sel &&
                    visibility === 'hover' &&
                    ![c.from_mount, c.to_mount].some((id) => id === hoverNodeMountId || id === selectedMountId)
                  ) {
                    return null
                  }
                  const audit = working.audit[c.id] ?? (c.origin === 'manual' ? 'manual-only' : 'detected')
                  const manualOnly = audit === 'manual-only'
                  const A = portRects[`${c.from_mount}|${c.from_port}`]
                  const B = portRects[`${c.to_mount}|${c.to_port}`]
                  if (!A || !B) return null
                  const dist = Math.hypot(B.x - A.x, B.y - A.y) || 1
                  const sag = Math.min(dist * 0.2, 70)
                  let px = (B.y - A.y) / dist
                  let py = -(B.x - A.x) / dist
                  if (py < 0) {
                    px = -px
                    py = -py
                  }
                  const cx = (A.x + B.x) / 2 + px * sag
                  const cy = (A.y + B.y) / 2 + py * sag
                  const stroke = sel
                    ? 'rgb(var(--accent))'
                    : manualOnly
                      ? 'rgb(var(--warn))'
                      : c.type === 'fiber'
                        ? 'rgb(var(--tunnel))'
                        : 'rgb(var(--text-muted))'
                  return (
                    <g
                      key={c.id}
                      style={{ pointerEvents: 'stroke', cursor: 'pointer' }}
                      onClick={(e) => {
                        e.stopPropagation()
                        setSelectedCableId(sel ? null : c.id)
                      }}
                    >
                      <path d={`M ${A.x} ${A.y} Q ${cx} ${cy} ${B.x} ${B.y}`} stroke="transparent" strokeWidth={12} fill="none" />
                      <path
                        d={`M ${A.x} ${A.y} Q ${cx} ${cy} ${B.x} ${B.y}`}
                        stroke={stroke}
                        strokeWidth={sel ? 2.5 : 1.5}
                        strokeDasharray={manualOnly ? '6 4' : undefined}
                        fill="none"
                      />
                      {audit === 'confirmed' && <circle cx={cx} cy={cy} r={3} fill="rgb(var(--ok))" />}
                    </g>
                  )
                })}
              </svg>
            </div>
            </>
          )}
          <ProblemsPanel problems={problems} nameOf={problemMountName} onSelect={selectProblem} />
          {draft && (
            <div className="pointer-events-none absolute bottom-3 left-1/2 -translate-x-1/2 rounded-lg border border-border bg-surface px-3 py-1.5 text-[12px] text-text-secondary">
              {t('rack.drafting', { port: draft.portId })}
            </div>
          )}
        </div>

      </div>

      {/* Diálogo de creación: nombre + altura U (los racks nuevos nacen a la
          derecha del último, separados visualmente). */}
      <Dialog open={addOpen} onOpenChange={setAddOpen}>
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle>{t('rack.createTitle')}</DialogTitle>
          </DialogHeader>
          <div className="flex flex-col gap-3 py-2">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="rack-name">{t('rack.createName')}</Label>
              <Input id="rack-name" value={addName} onChange={(e) => setAddName(e.target.value)} maxLength={40} />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="rack-u">{t('rack.createU')}</Label>
              {/* #1804: la lista fija no cubre racks caseros. Un campo libre,
                  acotado al rango que ya valida submitAddRack (1..45). */}
              <Input
                id="rack-u"
                type="number"
                inputMode="numeric"
                min={1}
                max={45}
                value={addU}
                onChange={(e) => setAddU(e.target.value.replace(/[^0-9]/g, ''))}
                className="w-full"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="rack-location">{t('rack.createLocation')}</Label>
              <Input id="rack-location" value={addLocation} onChange={(e) => setAddLocation(e.target.value)} maxLength={60} placeholder={t('rack.locationPlaceholder')} />
            </div>
          </div>
          <DialogFooter>
            <button
              type="button"
              onClick={() => setAddOpen(false)}
              className="h-9 rounded-xl border border-border px-4 text-[13px] font-medium text-text-secondary transition-colors hover:text-text-primary"
            >
              {t('rack.createCancel')}
            </button>
            <button
              type="button"
              onClick={() => void submitAddRack()}
              className="h-9 rounded-xl bg-accent px-4 text-[13px] font-semibold text-black"
            >
              {t('rack.createSubmit')}
            </button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Diálogo de colocación: altura U (y puertos en patch panels). */}
      <Dialog open={mountAsk !== null} onOpenChange={(o) => !o && setMountAsk(null)}>
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle>
              {mountAsk?.isPatch ? t('rack.askTitlePatch') : t('rack.askTitle', { name: mountAsk?.label || t(getFaceplate(mountAsk?.faceplateId ?? '')?.nameKey ?? '') })}
            </DialogTitle>
          </DialogHeader>
          <div className="flex flex-col gap-3 py-2">
            {mountAsk?.isPatch && (
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="ask-ports">{t('rack.askPorts')}</Label>
                <Select
                  value={askPorts}
                  onValueChange={(v) => {
                    setAskPorts(v)
                    const variant = getFaceplate(v === '12' ? 'patch-panel-12p' : v === '48' ? 'patch-panel-48p' : 'patch-panel-1u')
                    if (variant) setAskU(String(variant.uHeight))
                  }}
                >
                  <SelectTrigger id="ask-ports" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {['12', '24', '48'].map((n) => (
                      <SelectItem key={n} value={n}>
                        {n}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            )}
            {!mountAsk?.isPatch && (
              <div className="flex flex-col gap-1.5">
                <Label>{t('rack.askWidth')}</Label>
                <div className="flex gap-1">
                  {(['full', 'half', 'third'] as const).map((w) => (
                    <button
                      key={w}
                      type="button"
                      aria-pressed={askWidth === w}
                      onClick={() => setAskWidth(w)}
                      className={
                        'inline-flex h-8 flex-1 items-center justify-center rounded-lg border px-2 text-xs font-medium transition-colors ' +
                        (askWidth === w
                          ? 'border-accent bg-accent/10 text-text-primary'
                          : 'border-border bg-surface text-text-muted hover:bg-hover')
                      }
                    >
                      {t(w === 'full' ? 'rack.widthFull' : w === 'half' ? 'rack.widthHalf' : 'rack.widthThird')}
                    </button>
                  ))}
                </div>
              </div>
            )}
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="ask-u">{t('rack.askHeight')}</Label>
              <Input
                id="ask-u"
                type="number"
                min={1}
                max={45}
                value={askU}
                onChange={(e) => setAskU(e.target.value)}
                className="w-full"
              />
            </div>
          </div>
          <DialogFooter>
            <button
              type="button"
              onClick={() => setMountAsk(null)}
              className="h-9 rounded-xl border border-border px-4 text-[13px] font-medium text-text-secondary transition-colors hover:text-text-primary"
            >
              {t('rack.createCancel')}
            </button>
            <button
              type="button"
              onClick={() => commitMount()}
              className="h-9 rounded-xl bg-accent px-4 text-[13px] font-semibold text-black"
            >
              {t('rack.askPlace')}
            </button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Edición de propiedades del rack activo (nombre + altura U). */}
      <Dialog open={editOpen} onOpenChange={setEditOpen}>
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle>{t('rack.editTitle')}</DialogTitle>
          </DialogHeader>
          <div className="flex flex-col gap-3 py-2">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="rack-edit-name">{t('rack.createName')}</Label>
              <Input id="rack-edit-name" value={editName} onChange={(e) => setEditName(e.target.value)} maxLength={40} />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="rack-edit-u">{t('rack.createU')}</Label>
              <Input
                id="rack-edit-u"
                type="number"
                inputMode="numeric"
                min={1}
                max={45}
                value={editU}
                onChange={(e) => setEditU(e.target.value.replace(/[^0-9]/g, ''))}
                className="w-full"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="rack-edit-location">{t('rack.createLocation')}</Label>
              <Input id="rack-edit-location" value={editLocation} onChange={(e) => setEditLocation(e.target.value)} maxLength={60} placeholder={t('rack.locationPlaceholder')} />
            </div>
          </div>
          <DialogFooter>
            <button
              type="button"
              onClick={() => setEditOpen(false)}
              className="h-9 rounded-xl border border-border px-4 text-[13px] font-medium text-text-secondary transition-colors hover:text-text-primary"
            >
              {t('rack.createCancel')}
            </button>
            <button
              type="button"
              onClick={() => void submitEditRack()}
              className="h-9 rounded-xl bg-accent px-4 text-[13px] font-semibold text-black"
            >
              {t('rack.editSubmit')}
            </button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Confirmación in-app de borrado de rack (cascada incluida). */}
      <AlertDialog open={deleteRackOpen} onOpenChange={setDeleteRackOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('rack.deleteTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('rack.deleteDesc', { name: rackById.get(activeRackId ?? '')?.name ?? '' })}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('rack.deleteCancel')}</AlertDialogCancel>
            <AlertDialogAction onClick={() => void confirmDeleteRack()} className="bg-danger text-white hover:bg-danger/90">
              {t('rack.deleteConfirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* #2590: export portable del canvas (JSON versionado, con redaccion). */}
      <Dialog open={exportOpen} onOpenChange={setExportOpen}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{t('rack.exportTitle')}</DialogTitle>
          </DialogHeader>
          <label className="flex items-start gap-2 text-sm text-text-primary">
            <input
              type="checkbox"
              className="mt-0.5"
              checked={exportRedact}
              onChange={(e) => {
                const next = e.target.checked
                setExportRedact(next)
                void loadExportPreview(next)
              }}
            />
            <span>
              {t('rack.exportRedact')}
              <span className="block text-[12px] text-text-muted">{t('rack.exportRedactHint')}</span>
            </span>
          </label>
          <pre
            className="max-h-64 overflow-auto rounded-lg border border-border bg-canvas p-2 text-[11px] leading-snug text-text-secondary"
            data-testid="rack-export-preview"
          >
            {exportBusy ? '...' : exportPreview}
          </pre>
          <DialogFooter>
            <button
              type="button"
              onClick={() => setExportOpen(false)}
              className="h-9 rounded-xl border border-border px-4 text-[13px] font-medium text-text-secondary transition-colors hover:text-text-primary"
            >
              {t('rack.createCancel')}
            </button>
            <button
              type="button"
              onClick={() => void downloadExport()}
              className="flex h-9 items-center gap-1.5 rounded-xl bg-accent px-4 text-[13px] font-semibold text-black"
            >
              <Download size={15} /> {t('rack.exportDownload')}
            </button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* #2590: import portable del canvas (merge o replace, con comprobacion). */}
      <Dialog
        open={importOpen}
        onOpenChange={(o) => {
          setImportOpen(o)
          if (!o) {
            setImportDoc(null)
            setImportName('')
            setImportReport(null)
          }
        }}
      >
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t('rack.importTitle')}</DialogTitle>
          </DialogHeader>
          <div className="space-y-3 text-sm">
            <div className="space-y-1">
              <Label htmlFor="rack-import-file">{t('rack.importChoose')}</Label>
              <input
                id="rack-import-file"
                type="file"
                accept="application/json,.json"
                onChange={(e) => void onImportFile(e)}
                className="block w-full text-[12px] text-text-secondary file:mr-2 file:rounded-lg file:border file:border-border file:bg-surface file:px-2 file:py-1 file:text-[12px] file:text-text-secondary"
              />
              {importName && <p className="text-[11px] text-text-muted">{importName}</p>}
            </div>
            <div className="space-y-1">
              <Label>{t('rack.importMode')}</Label>
              <SegmentedControl<'merge' | 'replace'>
                ariaLabel={t('rack.importMode')}
                options={[
                  { value: 'merge', label: t('rack.importMerge') },
                  { value: 'replace', label: t('rack.importReplace') },
                ]}
                value={importMode}
                onChange={(v) => {
                  setImportMode(v)
                  setImportReport(null)
                }}
                size="sm"
              />
              {importMode === 'replace' && <p className="text-[12px] text-danger">{t('rack.importReplaceWarn')}</p>}
            </div>
            {importReport && (
              <div
                className="space-y-1 rounded-lg border border-border bg-canvas p-2 text-[12px] text-text-secondary"
                data-testid="rack-import-report"
              >
                {(
                  [
                    ['racks', importReport.racks, t('rack.importTypeRacks')],
                    ['mounts', importReport.mounts, t('rack.importTypeMounts')],
                    ['cables', importReport.cables, t('rack.importTypeCables')],
                    ['profiles', importReport.profiles, t('rack.importTypeProfiles')],
                  ] as const
                ).map(([key, counts, label]) => (
                  <div key={key} className="flex justify-between gap-2">
                    <span>{label}</span>
                    <span>{t('rack.importCounts', { created: counts.created, updated: counts.updated, deleted: counts.deleted })}</span>
                  </div>
                ))}
              </div>
            )}
          </div>
          <DialogFooter>
            <button
              type="button"
              onClick={() => setImportOpen(false)}
              className="h-9 rounded-xl border border-border px-4 text-[13px] font-medium text-text-secondary transition-colors hover:text-text-primary"
            >
              {t('rack.createCancel')}
            </button>
            <button
              type="button"
              onClick={() => void runImportCheck()}
              disabled={!importDoc || importBusy}
              className="h-9 rounded-xl border border-border bg-surface px-4 text-[13px] font-medium text-text-secondary transition-colors hover:border-accent/40 hover:text-accent disabled:opacity-40"
            >
              {t('rack.importCheck')}
            </button>
            <button
              type="button"
              onClick={() => void runImportFile()}
              disabled={!importDoc || importBusy}
              className={
                'h-9 rounded-xl px-4 text-[13px] font-semibold disabled:opacity-40 ' +
                (importMode === 'replace' ? 'bg-danger text-white hover:bg-danger/90' : 'bg-accent text-black')
              }
            >
              {t('rack.importRun')}
            </button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      {/* #2591: export de la elevacion a SVG/PNG, con tema y redaccion. */}
      <Dialog open={imageOpen} onOpenChange={setImageOpen}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>{t('rack.imageTitle')}</DialogTitle>
          </DialogHeader>
          <div className="space-y-3 text-sm">
            <div className="flex flex-wrap items-end gap-4">
              <div className="space-y-1">
                <Label>{t('rack.imageScope')}</Label>
                <SegmentedControl<'current' | 'all'>
                  ariaLabel={t('rack.imageScope')}
                  options={
                    activeRackId
                      ? [
                          { value: 'current', label: t('rack.imageScopeCurrent') },
                          { value: 'all', label: t('rack.imageScopeAll') },
                        ]
                      : [{ value: 'all', label: t('rack.imageScopeAll') }]
                  }
                  value={activeRackId ? imageScope : 'all'}
                  onChange={setImageScope}
                  size="sm"
                />
              </div>
              <div className="space-y-1">
                <Label>{t('settings.theme')}</Label>
                <SegmentedControl<'dark' | 'light'>
                  ariaLabel={t('settings.theme')}
                  options={[
                    { value: 'dark', label: t('settings.themeDark') },
                    { value: 'light', label: t('settings.themeLight') },
                  ]}
                  value={imageTheme}
                  onChange={setImageTheme}
                  size="sm"
                />
              </div>
            </div>
            <div className="flex flex-col gap-1.5">
              <label className="flex items-center gap-2 text-sm text-text-primary">
                <input type="checkbox" checked={imageRedact} onChange={(e) => setImageRedact(e.target.checked)} />
                {t('rack.exportRedact')}
              </label>
              <label className="flex items-center gap-2 text-sm text-text-primary">
                <input type="checkbox" checked={imageLabels} onChange={(e) => setImageLabels(e.target.checked)} />
                {t('rack.imageCableLabels')}
              </label>
            </div>
            <div className="flex max-h-72 min-h-24 items-center justify-center overflow-auto rounded-lg border border-border bg-canvas p-2">
              {imageDataUrl ? (
                <img src={imageDataUrl} alt="" className="max-h-64 max-w-full object-contain" data-testid="rack-image-preview" />
              ) : (
                <span className="text-[12px] text-text-muted">{imageBusy ? '...' : ''}</span>
              )}
            </div>
          </div>
          <DialogFooter>
            <button
              type="button"
              onClick={() => setImageOpen(false)}
              className="h-9 rounded-xl border border-border px-4 text-[13px] font-medium text-text-secondary transition-colors hover:text-text-primary"
            >
              {t('rack.createCancel')}
            </button>
            <button
              type="button"
              onClick={() => void downloadImage('svg')}
              disabled={!imageSvg}
              className="flex h-9 items-center gap-1.5 rounded-xl border border-border bg-surface px-4 text-[13px] font-medium text-text-secondary transition-colors hover:border-accent/40 hover:text-accent disabled:opacity-40"
            >
              <Download size={15} /> {t('rack.imageDownloadSvg')}
            </button>
            <button
              type="button"
              onClick={() => void downloadImage('png')}
              disabled={!imageSvg || imageBusy}
              className="flex h-9 items-center gap-1.5 rounded-xl bg-accent px-4 text-[13px] font-semibold text-black disabled:opacity-40"
            >
              <Download size={15} /> {t('rack.imageDownloadPng')}
            </button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}

function downloadBlob(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  URL.revokeObjectURL(url)
}

/** #2591: rasteriza el SVG de la elevacion a PNG para descargarlo. */
async function rasterizeSvg(svg: string, scale: number): Promise<Blob> {
  // La CSP solo permite data: en img-src, asi que la imagen se carga como
  // data URL (igual que la vista previa).
  const img = new window.Image()
  img.decoding = 'async'
  await new Promise<void>((resolve, reject) => {
    img.onload = () => resolve()
    img.onerror = () => reject(new Error('image load failed'))
    img.src = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`
  })
  const w = img.naturalWidth || 800
  const h = img.naturalHeight || 600
  const canvas = document.createElement('canvas')
  canvas.width = Math.round(w * scale)
  canvas.height = Math.round(h * scale)
  const ctx = canvas.getContext('2d')
  if (!ctx) throw new Error('canvas unavailable')
  ctx.drawImage(img, 0, 0, canvas.width, canvas.height)
  return await new Promise<Blob>((resolve, reject) => {
    canvas.toBlob((b) => (b ? resolve(b) : reject(new Error('png encode failed'))), 'image/png')
  })
}

interface PickerDragPayload {
  type: 'device' | 'router' | 'accessory'
  mac?: string
  routerId?: string
  deviceType?: string
  label?: string
  faceplateId?: string
}

const DND_MIME = 'application/x-netpulse-rack'

function RackPicker({
  isAdmin,
  unmountedRouters,
  unmountedDevices,
  accessoryPlates,
  onRouter,
  onDevice,
  onAccessory,
}: {
  isAdmin: boolean
  unmountedRouters: Router[]
  unmountedDevices: { id: string; mac: string; type: string; name: string }[]
  accessoryPlates: typeof FACEPLATES
  onRouter: (r: Router) => void
  onDevice: (d: { mac: string; type: string; name: string }) => void
  onAccessory: (faceplateId: string) => void
}) {
  const { t } = useTranslation()
  const dragStart = (payload: PickerDragPayload) => (e: React.DragEvent) => {
    e.dataTransfer.setData(DND_MIME, JSON.stringify(payload))
    e.dataTransfer.effectAllowed = 'copy'
  }
  return (
    <aside className="hidden w-64 shrink-0 flex-col gap-4 overflow-y-auto rounded-xl border border-border bg-surface p-3 md:flex">
      <p className="text-[12px] leading-snug text-text-secondary">{t('rack.pickHint')}</p>
      <PickerGroup title={t('rack.pickFleet')}>
        {unmountedRouters.map((r) => (
          <PickerItem
            key={r.id}
            icon={<RouterIcon size={13} />}
            label={r.name}
            meta={r.modelShort || 'router'}
            disabled={!isAdmin}
            draggable={isAdmin}
            onDragStart={dragStart({ type: 'router', routerId: r.id, mac: r.mac, label: r.name })}
            onClick={() => onRouter(r)}
          />
        ))}
      </PickerGroup>
      <PickerGroup title={t('rack.pickDevice')}>
        <p className="mb-1 text-[10.5px] leading-snug text-text-muted">{t('rack.pickDeviceHint')}</p>
        {unmountedDevices.length === 0 && <p className="text-[11px] text-text-muted">—</p>}
        {unmountedDevices.slice(0, 60).map((d) => (
          <PickerItem
            key={d.id}
            icon={<TypeIcon type={d.type} />}
            label={d.name}
            meta={d.type}
            disabled={!isAdmin}
            draggable={isAdmin}
            onDragStart={dragStart({ type: 'device', mac: d.mac, deviceType: d.type, label: d.name })}
            onClick={() => onDevice(d)}
          />
        ))}
      </PickerGroup>
      <PickerGroup title={t('rack.pickAccessory')}>
        {accessoryPlates.map((p) => (
          <PickerItem
            key={p.id}
            label={t(p.nameKey)}
            meta={`${p.uHeight}U · ${p.colSpan}/12`}
            disabled={!isAdmin}
            draggable={isAdmin}
            onDragStart={dragStart({ type: 'accessory', faceplateId: p.id })}
            onClick={() => onAccessory(p.id)}
          />
        ))}
      </PickerGroup>
    </aside>
  )
}

function TypeIcon({ type }: { type: string }) {
  const cls = 'text-text-muted'
  switch (type) {
    case 'switch':
      return <Network size={13} className={cls} aria-hidden />
    case 'servidor':
      return <Server size={13} className={cls} aria-hidden />
    case 'ordenador':
      return <Monitor size={13} className={cls} aria-hidden />
    case 'camara':
      return <Cctv size={13} className={cls} aria-hidden />
    default:
      return <Network size={13} className={cls} aria-hidden />
  }
}

function PickerGroup({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div>
      <h3 className="mb-1.5 text-[11px] font-semibold uppercase tracking-wide text-text-muted">{title}</h3>
      <div className="flex flex-col gap-1">{children}</div>
    </div>
  )
}

function PickerItem({
  icon,
  label,
  meta,
  onClick,
  disabled,
  draggable,
  onDragStart,
}: {
  label: string
  meta: string
  onClick: () => void
  disabled?: boolean
  draggable?: boolean
  onDragStart?: (e: React.DragEvent) => void
  icon?: React.ReactNode
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      disabled={disabled}
      draggable={draggable}
      onDragStart={onDragStart}
      className="flex cursor-grab items-center justify-between gap-2 rounded-lg border border-border/60 px-2.5 py-1.5 text-left text-[13px] text-text-secondary transition-colors hover:border-accent/40 hover:text-accent active:cursor-grabbing disabled:opacity-50"
    >
      <span className="flex min-w-0 flex-1 items-center gap-1.5">
        {icon}
        <span className="truncate" title={label}>
          {label}
        </span>
      </span>
      {/* #1804: el nombre de la unidad manda. Antes el modelo era shrink-0 y
          el hostname se truncaba primero; ahora el modelo se queda con un
          maximo del 45% y es el que cede el sitio. */}
      <span className="max-w-[45%] shrink-0 truncate text-[10px] uppercase text-text-muted" title={meta}>
        {meta}
      </span>
    </button>
  )
}

export default function Rack() {
  return (
    <ReactFlowProvider>
      <RackCanvas />
    </ReactFlowProvider>
  )
}
