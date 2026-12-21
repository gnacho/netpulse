/**
 * NetPulse — Mapa SVG animado de la red (v5, mockup aprobado 2-Ago-2026).
 * Chips por dispositivo (cable 26px / wifi 24px con badge de banda), nodos de
 * distribución inferidos del FDB (círculo dashed), CTs anidados bajo su
 * hipervisor (badge +N), túneles WG trazados peer → Internet, flujo de
 * paquetes SMIL ∝ Mbps, pan (drag) + zoom (wheel/pinch) sobre el viewBox,
 * tooltips y coordinación hover con la tabla de enlaces.
 */
import { memo, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { CSSProperties, PointerEvent as ReactPointerEvent, RefObject } from 'react'
import { useNavigate } from 'react-router'
import { animate, motion, useReducedMotion } from 'framer-motion'
import { Cloud, Laptop, Network, Router as RouterIcon, Server, ShipWheel, Smartphone, Tablet, Tag } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { manufacturerLabel, relTime, roleLabel } from '@/i18n'
import type { Device, DistributionNode, PeerType, Router, WanInfo, WGPeer } from '@/data/mock'
import { fmtEs } from '@/data/mock'
import { StatusPill } from '@/components/StatusPill'
import { Switch } from '@/components/ui/switch'
import { useNetPulse } from '@/data/DataProvider'
import { DEVICE_ICONS, deviceIcon, workloadIcon } from '@/components/DeviceRow'
import { fmtTemp, useTempUnit } from '@/lib/temperature'
import { cn } from '@/lib/utils'
import type { ChipNode, DistNodeView, RouterNode, TopologyModel } from './model'
import { CANVAS, COLOR, LABEL_BASE, MAX_W, MIN_LABEL_PX, MIN_W, VB_H, VB_W, bandColor, clamp, clampView, distintivosVisibles, dyRotulo, factorTexto, fitView, linkColor, statusColor, workloadRunning } from './model'
import { buildStandaloneSvg, downloadBlob, svgToPngBlob } from './export'

/** Nombre preferente de un puerto: la etiqueta LuCI si existe, si no el id
 * físico (issue #258). */
/**
 * Qué clase de invitado es un chip anidado bajo un hipervisor. isCt es
 * posicional (cuelga del host, se dibuja en la rejilla), no dice QUÉ es: una
 * VM salía rotulada "CT" porque compartían etiqueta. Solo el sello del
 * hipervisor distingue las dos, así que sin ese dato se dice "contenedor",
 * que es lo que la inferencia L2 puede afirmar.
 */
function guestKind(d: Device): 'ct' | 'vm' {
  return d.infra === 'vm' ? 'vm' : 'ct'
}

export function portName(port: string | undefined, label: string | undefined): string {
  return label || port || '—'
}

// ---------------------------------------------------------------------------
// API imperativa expuesta a la página (botones de zoom del header)
// ---------------------------------------------------------------------------

export interface TopologyMapApi {
  zoomIn?: () => void
  zoomOut?: () => void
  reset?: () => void
  /** #2344: vista actual y restauración para el buscador (Escape). */
  getView?: () => View
  setView?: (v: View) => void
  /** #2344: centra y encuadra el mapa en un punto (sin cambiar el layout). */
  focusOn?: (x: number, y: number, radius?: number) => void
  /** #2345: descarga el mapa como SVG o PNG autonomos, sin MAC ni IP. */
  exportSvg?: () => void
  exportPng?: () => Promise<void>
}

export interface View {
  x: number
  y: number
  w: number
  h: number
}

/** Vista de partida mientras no hay nada medido: el lienzo declarado. Lo que
 *  de verdad se aplica al montar y al restablecer es `fitView` de la caja
 *  dibujada, que contiene este lienzo y además los nodos que el layout coloca
 *  fuera de él (#2469). */
const INITIAL_VIEW: View = { ...CANVAS }
/** Chip "+N" de peers WG que exceden las 4 coordenadas canónicas (zona de
 *  peers, entre la órbita de Internet y el peer interior derecho) */
/** Icono por tipo de peer (#2461). Antes era `type === 'movil' ? Smartphone :
 *  Laptop`, que dibujaba un túnel de sitio como el portátil de alguien, justo
 *  debajo del comentario de #1440 que presume de que una caída site-to-site ya
 *  no queda invisible. Al ser `Record<PeerType, ...>`, un tipo de peer nuevo
 *  rompe `tsc -b` en vez de salir dibujado como un portátil por descarte. */
const PEER_ICONS: Record<PeerType, LucideIcon> = {
  movil: Smartphone,
  portatil: Laptop,
  tablet: Tablet,
  sitio: Network,
  desconocido: Laptop,
}

const PEERS_OVERFLOW_COORD = { x: 560, y: 26 }

/**
 * Hueco extra sobre el nodo cuando lleva distintivo en la esquina (#2495).
 *
 * Los distintivos (`LLDP`, `+N`) se clavan en la esquina superior derecha del
 * icono y el rótulo del nodo se dibuja justo encima, así que la segunda línea
 * del rótulo aterrizaba exactamente donde vive el distintivo. Pasaba en la
 * vista por defecto de la demo, sin zoom: `LLDP` sobre `192.168.8.13 · lan3`
 * y `+10` sobre `hypervisor · lan5 · 10 CT`. El número de solapes no cambiaba
 * con la anchura de la ventana (2 a 1920, 2 a 1366, 2 a 1024), que es lo que
 * delata que el problema está en el layout y no en la escala.
 *
 * Se sube el rótulo en vez de bajar el distintivo porque el distintivo pegado
 * a la esquina del icono es lo que se reconoce de un vistazo, y porque estas
 * 14 unidades sobre un lienzo de 1412 no se notan.
 *
 * El valor está en unidades del viewBox, pero `LabelText` lo aplica en `em`:
 * un despeje fijo se queda corto en cuanto el suelo de texto (#2490) agranda
 * la fuente, porque el rótulo crece hacia abajo, contra el nodo. Con 14
 * unidades fijas los solapes caían de 2 a 0 en 1920, 1366 y 1280, pero a 1024
 * px, con el factor en 1,34, quedaba uno vivo.
 */
const DESPEJE_DISTINTIVO = 14

/**
 * Visibilidad de los distintivos, decidida en `applyView` (#2500).
 *
 * El casteo es porque una variable CSS no encaja en el tipo cerrado de
 * `visibility`, que solo admite sus palabras clave.
 */
const VIS_DISTINTIVO: CSSProperties = { visibility: 'var(--map-distintivos, visible)' as CSSProperties['visibility'] }

// Persistencia de la vista (issue #777): el zoom/pan se guardan en el
// navegador y se restauran al volver a abrir la topología, de modo que el
// escala elegida (en el modo edición o con los botones/rueda) sobrevive a la
// sesión. "Restablecer vista" vuelve a INITIAL_VIEW y eso es lo que se
// persiste, así que el borrado no hace falta.
const VIEW_KEY = 'netpulse.topology.view'

/**
 * Ancho máximo que se acepta de una vista guardada.
 *
 * No es un tope de zoom, es un detector de basura: aquí todavía no se ha
 * medido nada, así que no hay con qué comparar. Se deja holgado a propósito
 * porque el encuadre de una flota grande es legítimamente ancho (una de seis
 * sitios con veinte clientes por unidad ronda las 8300 unidades), y lo que
 * queda fuera del rango no se recorta: se descarta como corrupto y el mapa
 * vuelve a encuadrar solo, que es lo correcto.
 */
const SAVED_VIEW_MAX_W = VB_W * 100

/** Carga la vista guardada validando tipos y rango. null si no hay nada
 *  guardado o el valor está corrupto. */
function loadSavedView(): View | null {
  try {
    const raw = localStorage.getItem(VIEW_KEY)
    if (!raw) return null
    const v = JSON.parse(raw) as Partial<View>
    if (typeof v.x !== 'number' || typeof v.y !== 'number' || typeof v.w !== 'number' || typeof v.h !== 'number') {
      return null
    }
    if (!Number.isFinite(v.w) || v.w < MIN_W || v.w > SAVED_VIEW_MAX_W) return null
    // El ancho se respeta tal cual (#2492): clamparlo con el tope por defecto
    // encogía la vista encajada de una flota grande en cada recarga, y el
    // usuario volvía a un mapa recortado sin haber tocado nada. Solo se ajusta
    // el paneo, y a los límites que corresponden a ESE ancho.
    return clampView({ x: v.x, y: v.y, w: v.w, h: v.h }, v.w)
  } catch {
    return null
  }
}

// ---------------------------------------------------------------------------
// Tooltip
// ---------------------------------------------------------------------------

type TooltipData =
  | { kind: 'router'; id: string; router: Router; x: number; y: number }
  | { kind: 'internet'; id: string; x: number; y: number }
  | { kind: 'peer'; id: string; peer: WGPeer; x: number; y: number }
  | { kind: 'peersOverflow'; id: string; peers: WGPeer[]; x: number; y: number }
  | { kind: 'ringOverflow'; id: string; routerName: string; devices: Device[]; x: number; y: number }
  | {
      kind: 'chip'
      id: string
      chip: ChipNode
      /** >0 si el chip es un host hipervisor (nota "no es un switch") */
      hostCtCount?: number
      /** device host cuando el chip es un CT/VM anidado */
      ctHost?: Device
      x: number
      y: number
    }
  | { kind: 'dist'; id: string; node: DistributionNode; x: number; y: number }

type TooltipState = TooltipData & { left: number; top: number; below: boolean }

/** #2049: a dónde navega un nodo del mapa, si es que navega. La usa el
 *  tooltip para no prometer "Click to view detail" en nodos que solo abren su
 *  tarjeta (peers, internet, desbordes de anillo y distribuciones). */
function tooltipNavTarget(tip: TooltipData, tagging: boolean): string | null {
  switch (tip.kind) {
    case 'router':
      return `/routers/${tip.id}`
    case 'chip':
      // Un chip con etiquetado abre el panel y un CT anidado no tiene página
      // propia: en ambos casos no hay "detail" que enseñar.
      if (tagging || tip.chip.isCt) return null
      return `/devices?q=${encodeURIComponent(tip.chip.device.mac ?? tip.chip.device.name)}`
    default:
      return null
  }
}

function MiniStat({ label, value, hot }: { label: string; value: string; hot?: boolean }) {
  return (
    <div className="rounded-lg bg-canvas/60 px-2 py-1.5">
      <div className="text-caption uppercase tracking-[0.06em] text-text-muted">{label}</div>
      <div className={cn('font-mono text-mono-sm', hot ? 'text-warn' : 'text-text-primary')}>{value}</div>
    </div>
  )
}

/** #1441: switch "Urgente" del peer dentro de la tarjeta del mapa. Lee el
 * peer vivo del bundle (el tooltip guarda una copia) para que el estado se
 * actualice al instante tras el cambio optimista. */
function PeerUrgentToggle({ peer }: { peer: WGPeer }) {
  const { t } = useTranslation()
  const { wireguard, setPeerUrgent } = useNetPulse()
  if (!peer.key) return null
  const live = wireguard.peers.find((p) => p.key === peer.key) ?? peer
  return (
    <div className="mt-2 flex items-center justify-between gap-2 rounded-lg bg-surface px-2.5 py-1.5">
      <span className="min-w-0">
        <span className="block text-caption font-semibold text-text-primary">{t('topology.peer.urgent')}</span>
        <span className="block text-[10px] leading-tight text-text-muted">{t('topology.peer.urgentHint')}</span>
      </span>
      <Switch
        checked={live.urgent}
        onCheckedChange={(checked) => setPeerUrgent(live.key, checked)}
        aria-label={t('topology.peer.urgentAria', { name: live.name })}
        className="pointer-events-auto"
        onClick={(e) => e.stopPropagation()}
      />
    </div>
  )
}

/**
 * #2439: estado del túnel de sitio dentro de la tarjeta de la unidad remota.
 * Es la misma información que daba el chip de peer que colgaba de Internet
 * (handshake, tráfico, IP de wg0 y el interruptor de urgente), contada en el
 * nodo que de verdad está al otro extremo en vez de en una hoja aparte.
 */
function TunnelCard({ peer }: { peer: WGPeer }) {
  const { t } = useTranslation()
  const { wireguard } = useNetPulse()
  const live = wireguard.peers.find((p) => p.key === peer.key) ?? peer
  return (
    <div className="mt-2 rounded-lg border border-border bg-surface p-2">
      <div className="flex items-center justify-between gap-2">
        <span className="truncate text-caption font-semibold text-text-primary">{peer.name}</span>
        <span className="flex items-center gap-1.5">
          {live.urgent && <StatusPill tone="warn" label={t('topology.peer.urgent')} />}
          {peer.active ? (
            <StatusPill tone="tunnel" label={t('common.active')} pulse />
          ) : (
            <StatusPill tone="danger" label={t('topology.peer.down')} />
          )}
        </span>
      </div>
      <div className="mt-0.5 font-mono text-caption text-text-muted">
        {peer.tunnelIp} · wg0 · {t('topology.viaInternet')}
      </div>
      {!peer.active && <div className="mt-1 text-caption text-danger">{t('topology.peer.downHint')}</div>}
      <div className="mt-1.5 grid grid-cols-2 gap-1.5">
        <MiniStat label="Handshake" value={relTime(peer.lastHandshake)} />
        <MiniStat label={t('topology.tunnel')} value={peer.active ? 'WireGuard' : '—'} />
        <MiniStat label={t('topology.received')} value={`↓ ${peer.rx}`} />
        <MiniStat label={t('topology.sent')} value={`↑ ${peer.tx}`} />
      </div>
      <PeerUrgentToggle peer={peer} />
    </div>
  )
}

function TooltipCard({
  tip,
  touch,
  wan,
  tunnelPeerByRouter,
  portOwnerName,
  onTagDevice,
  onOpen,
  onPointerEnter,
  onPointerLeave,
}: {
  tip: TooltipState
  touch: boolean
  wan: WanInfo
  /** #2439: peer al otro extremo del túnel de cada unidad. Desde que el túnel
   *  de sitio dejó de dibujarse como hoja, su estado se cuenta aquí: en la
   *  tarjeta de la unidad que está al otro extremo. */
  tunnelPeerByRouter: Map<string, WGPeer>
  /** #2049: a dónde lleva este nodo. Sin target no se promete navegación. */
  onOpen?: () => void
  /** nombre del equipo dueño del puerto de un nodo (D8: tooltip dist): el
   *  padre de la cadena si lo hay, y si no el router */
  portOwnerName: (node: DistributionNode) => string
  /** etiquetar el dispositivo desde la propia tarjeta (#656 feedback: más
   *  sencillo que introducir la MAC a mano) */
  onTagDevice?: (device: Device) => void
  /** puente de hover (issue #255): cancelar el cierre al entrar en el popup */
  onPointerEnter?: () => void
  onPointerLeave?: () => void
}) {
  const { t } = useTranslation()
  const [tempUnit] = useTempUnit()
  const { wireguard } = useNetPulse()
  // El tooltip guarda una copia del peer: para el flag urgente se lee el vivo.
  const livePeer =
    tip.kind === 'peer' ? wireguard.peers.find((p) => p.key === tip.peer.key) ?? tip.peer : null
  const overflowUrgentCount =
    tip.kind === 'peersOverflow'
      ? tip.peers.filter((p) => (wireguard.peers.find((x) => x.key === p.key) ?? p).urgent).length
      : 0
  return (
    <div
      className={cn(
        // En puntero fino el popup participa del hover (puente para que no se
        // cierre al viajar del nodo al popup); en táctil sigue transparente.
        touch ? 'pointer-events-none' : 'pointer-events-auto',
        'absolute z-20 w-72 -translate-x-1/2 rounded-xl border border-border-strong bg-elevated p-3 shadow-lg',
        tip.below ? 'translate-y-[14px]' : '-translate-y-[calc(100%+14px)]',
      )}
      style={{ left: tip.left, top: tip.top }}
      role="tooltip"
      // #656: el pointerdown NO debe burbujear al contenedor del mapa: si lo
      // hace, arranca un pan (captura de puntero + drag) y cualquier micro
      // movimiento al pulsar "Etiquetar" desplaza el mapa, un chip pasa bajo
      // el cursor, su hover reemplaza esta tarjeta y el clic se pierde.
      onPointerDown={(e) => e.stopPropagation()}
      onPointerEnter={onPointerEnter}
      onPointerLeave={onPointerLeave}
    >
      {tip.kind === 'router' && (
        <div>
          <div className="flex items-center justify-between gap-2">
            <span className="font-display text-sm font-semibold text-text-primary">{tip.router.name}</span>
            <StatusPill
              tone={tip.router.status === 'warn' ? 'warn' : 'ok'}
              label={tip.router.status === 'warn' ? t('common.status.warn') : t('common.status.online')}
            />
          </div>
          <div className="mt-0.5 text-caption text-text-muted">{tip.router.modelShort} · {tip.router.ip}</div>
          <div className="mt-2 grid grid-cols-2 gap-1.5">
            {/* #441: sin vitals (switch SNMP/beacon) se muestra un guion */}
            <MiniStat label="CPU" value={tip.router.cpu === null ? '—' : `${tip.router.cpu} %`} />
            <MiniStat label="RAM" value={tip.router.ram === null ? '—' : `${tip.router.ram} %`} />
            <MiniStat label={t('routers.colTemp')} value={tip.router.temp === null ? '—' : fmtTemp(tip.router.temp, tempUnit)} hot={tip.router.hotMetric === 'temp'} />
            <MiniStat label={t('routers.colClients')} value={String(tip.router.clients)} />
          </div>
          {/* #2439: esta unidad está al otro extremo de un túnel, así que el
              estado del túnel se cuenta aquí. Antes vivía en un chip de peer
              que colgaba de Internet, y el mismo enlace salía dos veces en el
              mapa. */}
          {tunnelPeerByRouter.get(tip.router.id) && (
            <TunnelCard peer={tunnelPeerByRouter.get(tip.router.id)!} />
          )}
          <div className="mt-2 text-caption font-semibold text-accent">
            {onOpen && (
              <button
                type="button"
                onClick={(e) => {
                  e.stopPropagation()
                  onOpen()
                }}
                className="text-left text-caption font-semibold text-accent hover:underline"
              >
                {touch ? t('topology.tapAgainDetail') : t('topology.clickDetail')}
              </button>
            )}
          </div>
        </div>
      )}
      {tip.kind === 'internet' && (
        <div>
          <div className="flex items-center justify-between gap-2">
            <span className="font-display text-sm font-semibold text-text-primary">Internet · {wan.isp}</span>
            <StatusPill tone="ok" label={t('common.status.online')} />
          </div>
          <div className="mt-2 grid grid-cols-2 gap-1.5">
            <MiniStat label={t('routerDetail.wan.publicIp')} value={wan.publicIp} />
            <MiniStat label={t('topology.defaultRoute')} value={wan.gateway || '—'} />
            <MiniStat label={t('topology.plan')} value={wan.plan} />
            <MiniStat label={t('home.latency')} value={wan.latencyMs > 0 ? `${Math.round(wan.latencyMs)} ms` : '—'} />
            <MiniStat label={t('home.traffic.loss')} value={`${wan.lossPct} %`} />
          </div>
        </div>
      )}
      {tip.kind === 'peer' && (
        <div>
          <div className="flex items-center justify-between gap-2">
            <span className="font-display text-sm font-semibold text-text-primary">{tip.peer.name}</span>
            <span className="flex items-center gap-1.5">
              {livePeer?.urgent && <StatusPill tone="warn" label={t('topology.peer.urgent')} />}
              {tip.peer.active ? (
                <StatusPill tone="tunnel" label={t('common.active')} pulse />
              ) : (
                <StatusPill tone="danger" label={t('topology.peer.down')} />
              )}
            </span>
          </div>
          <div className="mt-0.5 font-mono text-caption text-text-muted">
            {tip.peer.tunnelIp} · wg0 · {t('topology.viaInternet')}
          </div>
          {!tip.peer.active && (
            <div className="mt-1 text-caption text-danger">{t('topology.peer.downHint')}</div>
          )}
          <div className="mt-2 grid grid-cols-2 gap-1.5">
            <MiniStat label="Handshake" value={relTime(tip.peer.lastHandshake)} />
            <MiniStat label={t('topology.tunnel')} value={tip.peer.active ? 'WireGuard' : '—'} />
            <MiniStat label={t('topology.received')} value={`↓ ${tip.peer.rx}`} />
            <MiniStat label={t('topology.sent')} value={`↑ ${tip.peer.tx}`} />
          </div>
          <PeerUrgentToggle peer={tip.peer} />
        </div>
      )}
      {tip.kind === 'peersOverflow' && (
        <div>
          <div className="flex items-center justify-between gap-2">
            <span className="font-display text-sm font-semibold text-text-primary">
              {overflowUrgentCount > 0
                ? t('topology.peers.overflowTitleUrgent', { count: tip.peers.length, urgent: overflowUrgentCount })
                : t('topology.peers.overflowTitle', { count: tip.peers.length })}
            </span>
            {tip.peers.some((p) => p.active) ? (
              <StatusPill tone="tunnel" label={t('common.active')} pulse />
            ) : (
              <StatusPill tone="danger" label={t('topology.peer.down')} />
            )}
          </div>
          <div className="mt-2 space-y-1.5">
            {tip.peers.map((p) => (
              <div key={p.id} className="flex items-center justify-between gap-3 text-caption">
                <span className="flex min-w-0 items-center gap-1.5 font-semibold text-text-primary">
                  {(wireguard.peers.find((x) => x.key === p.key) ?? p).urgent && (
                    <span className="font-bold text-warn" aria-label={t('topology.peer.urgent')} title={t('topology.peer.urgent')}>
                      !
                    </span>
                  )}
                  <span className="truncate">{p.name}</span>
                </span>
                <span className="font-mono text-text-muted">
                  {p.active ? `Handshake ${relTime(p.lastHandshake)}` : t('topology.peer.down')}
                </span>
              </div>
            ))}
          </div>
        </div>
      )}
      {tip.kind === 'ringOverflow' && (
        <div>
          <div className="flex items-center justify-between gap-2">
            <span className="font-display text-sm font-semibold text-text-primary">
              {t('topology.ring.overflowTitle', { count: tip.devices.length, router: tip.routerName })}
            </span>
            <StatusPill tone="accent" label="+N" />
          </div>
          <div className="mt-2 max-h-48 space-y-1.5 overflow-y-auto">
            {tip.devices.length === 0 && <div className="text-caption text-text-muted">—</div>}
            {tip.devices.map((d) => {
              const Icon = deviceIcon(d)
              return (
                <div key={d.id} className="flex items-center gap-2 text-caption">
                  <Icon className="h-3.5 w-3.5 shrink-0 text-text-muted" strokeWidth={1.75} />
                  <span className="min-w-0 flex-1 truncate font-semibold text-text-primary">{d.name}</span>
                  <span className="shrink-0 text-text-muted">{d.band === 'cable' ? t('common.cable') : d.band}</span>
                  {d.ip && <span className="shrink-0 font-mono text-text-muted">{d.ip}</span>}
                </div>
              )
            })}
          </div>
          <div className="mt-2 border-t border-border pt-1.5 text-caption font-semibold text-accent">
            {onOpen && (
              <button
                type="button"
                onClick={(e) => {
                  e.stopPropagation()
                  onOpen()
                }}
                className="text-left text-caption font-semibold text-accent hover:underline"
              >
                {touch ? t('topology.tapAgainDetail') : t('topology.clickDetail')}
              </button>
            )}
          </div>
        </div>
      )}
      {tip.kind === 'chip' && (
        <ChipTooltip
          chip={tip.chip}
          hostCtCount={tip.hostCtCount}
          ctHost={tip.ctHost}
          onTag={onTagDevice ? () => onTagDevice(tip.chip.device) : undefined}
        />
      )}
      {tip.kind === 'dist' && tip.node.kind === 'managed' && (
        <div>
          <div className="flex items-center justify-between gap-2">
            <span className="font-display text-sm font-semibold text-text-primary">
              {tip.node.name ?? t('topology.dist.managed')}
            </span>
            {/* #1325: la procedencia se alinea con la evidencia real del nodo
                (LLDP si el router lo vio anunciarse; si no, el integrador).
                Antes era "LLDP" en todas las cajas gestionadas. */}
            <StatusPill tone="accent" label={distBadge(tip.node) || t('topology.dist.managed')} />
          </div>
          <div className="mt-0.5 text-caption text-text-muted">
            {[tip.node.ip, portName(tip.node.port, tip.node.portLabel)].filter(Boolean).join(' · ')}
          </div>
          <div className="mt-2 grid grid-cols-2 gap-1.5">
            <MiniStat label={t('topology.dist.port', { owner: portOwnerName(tip.node) })} value={portName(tip.node.port, tip.node.portLabel)} />
            <MiniStat label={t('topology.dist.macs')} value={String(tip.node.macCount)} />
          </div>
          {/* #1325 (item 1): work-around defensivo. La label del distnode
              (name/ip) y la del puerto (lldp.chassis/mgmt) resuelven al MISMO
              vecino por vías distintas; si el chasis LLDP repite el nombre del
              nodo, se pinta UNA sola línea (el nombre ya identifica al peer).
              Mientras el server no unifique las dos vías. */}
          {tip.node.lldp && tip.node.lldp.chassis !== tip.node.name && (
            <div className="mt-2 text-caption font-semibold text-accent">
              {t('topology.lldpIdentified', {
                chassis: tip.node.lldp.chassis ?? '—',
                mgmt: tip.node.lldp.mgmt ?? '—',
                caps: tip.node.lldp.caps ?? '—',
                port: tip.node.lldp.portDesc ?? '—',
              })}
            </div>
          )}
        </div>
      )}
      {tip.kind === 'dist' && tip.node.kind !== 'managed' && (
        <div>
          <div className="flex items-center justify-between gap-2">
            <span className="font-display text-sm font-semibold text-text-primary">{t('topology.dist.title')}</span>
            <StatusPill tone="muted" label={t('topology.dist.inferred')} />
          </div>
          <div className="mt-0.5 text-caption text-text-muted">{t('topology.dist.noIp')}</div>
          <div className="mt-2 grid grid-cols-2 gap-1.5">
            <MiniStat label={t('topology.dist.port', { owner: portOwnerName(tip.node) })} value={portName(tip.node.port, tip.node.portLabel)} />
            <MiniStat label={t('topology.dist.macs')} value={String(tip.node.macCount)} />
          </div>
          <div className="mt-2 text-caption leading-snug text-text-secondary">
            {t('topology.dist.fdbNote', { count: tip.node.macCount })}
          </div>
        </div>
      )}
    </div>
  )
}

/** Tooltip de un chip de dispositivo (cliente, hub, host hipervisor o CT). */
function ChipTooltip({
  chip,
  hostCtCount = 0,
  ctHost,
  onTag,
}: {
  chip: ChipNode
  /** >0 si el chip es un host hipervisor (badge +N en el mapa) */
  hostCtCount?: number
  /** device host cuando el chip es un CT/VM anidado */
  ctHost?: Device
  /** etiquetar el dispositivo desde la tarjeta (admin+live) */
  onTag?: () => void
}) {
  const { t } = useTranslation()
  const d = chip.device
  return (
    <div>
      <div className="flex items-center justify-between gap-2">
        <span className="font-display text-sm font-semibold text-text-primary">{d.name}</span>
        <StatusPill
          tone={chip.workloadState === 'warn' ? 'warn' : chip.isCt ? 'muted' : chip.wired ? 'ok' : chip.weak ? 'warn' : 'ok'}
          label={chip.isCt ? t(`topology.${guestKind(d)}.pill`) : chip.wired ? t('common.cable') : d.band}
        />
      </div>
      <div className="mt-0.5 font-mono text-caption text-text-muted">
        {chip.isWorkload ? (d.manufacturer || t('topology.ct.pill')) : manufacturerLabel(d.manufacturer)} · {d.mac}
      </div>
      {!chip.isWorkload && (
      <div className="mt-2 space-y-1.5">
        {/* Conexión + IP en una horizontal; la IP no se trunca (issue #149) */}
        <div className="flex items-center justify-between gap-2 rounded-lg bg-canvas/60 px-2 py-1.5">
          <span className="flex min-w-0 items-center gap-3">
            <span className="font-mono text-mono-sm font-semibold text-text-primary">
              {chip.wired ? 'Ethernet' : 'Wi-Fi'}
            </span>
            <span className="shrink-0 text-caption uppercase tracking-[0.12em] text-text-muted">IP</span>
          </span>
          <span className="truncate font-mono text-mono-sm text-text-primary">{d.ip || '—'}</span>
        </div>
        <div className="grid grid-cols-2 gap-1.5">
          <MiniStat
            label={chip.wired ? t('topology.port') : t('topology.signal')}
            value={chip.wired ? portName(d.port ?? undefined, d.portLabel) : `${d.signalDbm ?? '—'} dBm`}
            hot={!chip.wired && chip.weak}
          />
          <MiniStat label={t('topology.traffic')} value={`${d.trafficMbps >= 1 ? fmtEs(d.trafficMbps, 1) : fmtEs(d.trafficMbps, 2)} Mbps`} />
        </div>
        {chip.vlan && (
          <MiniStat
            label={t('topology.vlan')}
            value={`${chip.vlan.id}${chip.vlan.name ? ` · ${chip.vlan.name}` : ''}`}
          />
        )}
      </div>
      )}
      {d.lldp && (
        <div className="mt-2 text-caption font-semibold text-accent">
          {t('topology.lldpIdentified', {
            chassis: d.lldp.chassis ?? '—',
            mgmt: d.lldp.mgmt ?? '—',
            caps: d.lldp.caps ?? '—',
            port: d.lldp.portDesc ?? '—',
          })}
        </div>
      )}
      {chip.isWorkload ? (
        <div
          className={cn(
            'mt-2 text-caption font-semibold leading-snug',
            chip.workloadState === 'warn' ? 'text-warn' : 'text-text-secondary',
          )}
        >
          {chip.workloadState === 'warn'
            ? t('topology.ct.stateDown', { state: chip.workloadRaw || 'down' })
            : t('topology.ct.stateRunning')}
        </div>
      ) : chip.isCt ? (
        <div className="mt-2 text-caption leading-snug text-text-secondary">
          {ctHost
            ? t(`topology.${guestKind(d)}.noteIn`, { host: ctHost.name, port: portName(ctHost.port ?? undefined, ctHost.portLabel) })
            : t(`topology.${guestKind(d)}.note`)}
        </div>
      ) : null}
      {!chip.isCt && d.facet?.workloadsKnown && (
        <div className="mt-2 flex items-start gap-1.5 text-caption font-semibold leading-snug text-text-secondary">
          {/* El timón marca el facette: "un Kubernetes vive en esta caja".
              Rueda genérica (no logo de Helm), identidad por texto. */}
          <ShipWheel className="mt-0.5 h-3 w-3 shrink-0 text-text-muted" strokeWidth={2} aria-hidden />
          <span>
            {d.facet.label} · {d.facet.workloadCount ?? 0} ·{' '}
            {(d.facet.workloadItems ?? []).filter((w) => !workloadRunning(w.state)).length === 0
              ? t('topology.host.workloadAllRunning')
              : t('topology.host.workloadDown', {
                  count: (d.facet.workloadItems ?? []).filter((w) => !workloadRunning(w.state)).length,
                })}
          </span>
        </div>
      )}
      {!chip.isCt && !d.facet?.workloadsKnown && hostCtCount > 0 && (
        <div className="mt-2 text-caption leading-snug text-text-secondary">
          {t('topology.host.note', { count: hostCtCount })}
        </div>
      )}
      {!chip.isCt && chip.weak && (
        <div className="mt-1 text-caption font-semibold text-warn">{t('topology.weakSignal')}</div>
      )}
      {onTag && (
        <button
          type="button"
          onClick={(e) => {
            e.stopPropagation()
            onTag()
          }}
          className="mt-2.5 flex h-7 w-full items-center justify-center gap-1.5 rounded-lg border border-border bg-canvas/40 px-2.5 text-[11px] font-medium text-text-secondary transition-colors duration-150 hover:border-accent/40 hover:text-accent"
        >
          <Tag className="h-3 w-3" strokeWidth={1.75} />
          {t('topology.tagThis')}
        </button>
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------
// Paquete animado (SMIL animateMotion sobre el path del enlace)
// ---------------------------------------------------------------------------

const PacketDot = memo(function PacketDot({
  pathId,
  dur,
  begin,
  color,
}: {
  pathId: string
  dur: number
  begin: number
  color: string
}) {
  return (
    <circle r={2.6} fill={color} opacity={0.95}>
      <animateMotion dur={`${dur}s`} begin={`${begin}s`} repeatCount="indefinite">
        <mpath href={`#${pathId}`} />
      </animateMotion>
    </circle>
  )
})

// ---------------------------------------------------------------------------
// Anillos de estado alrededor de los nodos router
// ---------------------------------------------------------------------------

function StatusRing({ node, delay, reduce }: { node: RouterNode; delay: number; reduce: boolean }) {
  const R = node.r + 6
  const C = 2 * Math.PI * R
  const target = C * (1 - node.router.health / 100)
  return (
    <g transform="rotate(-90)">
      <circle r={R} fill="none" stroke="rgb(var(--border))" strokeWidth={3} />
      <motion.circle
        r={R}
        fill="none"
        stroke={statusColor(node.router.status)}
        strokeWidth={3}
        strokeLinecap="round"
        strokeDasharray={C}
        initial={reduce ? { strokeDashoffset: target } : { strokeDashoffset: C }}
        animate={{ strokeDashoffset: target }}
        transition={reduce ? { duration: 0 } : { delay, duration: 0.8, ease: 'easeOut' }}
      />
    </g>
  )
}

// ---------------------------------------------------------------------------
// Mapa
// ---------------------------------------------------------------------------

interface TopologyMapProps {
  model: TopologyModel
  apiRef: RefObject<TopologyMapApi>
  showLabels: boolean
  flow: boolean
  hoverLink: string | null
  onHoverLink: (id: string | null) => void
  /** #2344: nodo seleccionado por el buscador (se atenua el resto). */
  focusNodeId?: string | null
  /**
   * Modo etiquetado (issue #142 Fase B): si se pasa, el clic en un chip NO
   * navega a /devices sino que notifica el dispositivo para abrir el panel
   * de overrides manuales. Ausente → comportamiento normal.
   */
  onTagDevice?: (device: Device) => void
  /**
   * Modo edición de layout (issue #656): si se pasa `editMode`, los nodos router
   * y los chips se vuelven arrastrables para ajustar distancias (p. ej.
   * alejar/acercar un satélite). `onMoveNode(id, x, y)` se notifica con la
   * nueva posición (coordenadas del viewBox) durante el arrastre; la posición
   * se persiste luego fuera.
   */
  editMode?: boolean
  onMoveNode?: (id: string, x: number, y: number) => void
}

export function TopologyMap({
  model,
  apiRef,
  showLabels,
  flow,
  hoverLink,
  onHoverLink,
  focusNodeId = null,
  onTagDevice,
  editMode = false,
  onMoveNode,
}: TopologyMapProps) {
  const { t } = useTranslation()
  const reduce = useReducedMotion()
  const navigate = useNavigate()
  const { chips, ctsByHost, ctCountByHost, distNodes, hiddenPeers, hypervisorHosts, hypervisorSourceByHost, internetNode, links, peerNodes, relatedTo, ringOverflowChips, routerNodes, tunnelPeerByRouter, wan } = model
  // #2371: subtítulo del nodo Internet: el tipo de conexión declarado por el
  // admin delante del plan; sin tipo, solo el plan (antes se hardcodeaba
  // "Fibra").
  const wanConnLabel = wan.connectionType ? t(`routerDetail.wan.connTypes.${wan.connectionType}`) : ''
  const wanSubLine = [wanConnLabel, wan.plan].filter((s) => s && s !== '—').join(' ')
  /** peers caídos dentro del chip "+N" (#1440): el chip lo dice en el aria-label */
  const hiddenDownCount = hiddenPeers.filter((p) => !p.active).length
  /** peers urgentes dentro del chip "+N" (#1441): insignia "!" + aria-label */
  const hiddenUrgentCount = hiddenPeers.filter((p) => p.urgent).length
  const containerRef = useRef<HTMLDivElement>(null)
  const svgRef = useRef<SVGSVGElement>(null)
  const [initialView] = useState<View | null>(() => loadSavedView())
  const viewRef = useRef<View>(initialView ?? { ...INITIAL_VIEW })
  /** Guarda contra escrituras redundantes de localStorage (p. ej. los frames
   *  de la animación de "Restablecer vista"). Se inicializa con la vista
   *  cargada para no re-escribir el mismo valor al montar. */
  const lastSavedView = useRef<View | null>(initialView)
  const pointers = useRef(new Map<number, { x: number; y: number }>())
  const drag = useRef<{ px: number; py: number } | null>(null)
  const pinch = useRef<{ view0: View; mid0: { x: number; y: number }; dist0: number } | null>(null)
  const moved = useRef(false)
  /** Retardo de cierre del tooltip (issue #255): el cursor debe poder viajar
   *  desde el nodo hasta el popup sin que este desaparezca. */
  const hoverCloseTimer = useRef<number | null>(null)
  /** Arrastre de un nodo en modo edición (issue #656): posición base del nodo
   *  y del cursor al empezar, para moverlo de forma relativa (sin salto). */
  const dragNode = useRef<{ id: string; startX: number; startY: number; startCX: number; startCY: number } | null>(null)
  /** Throttle a un cambio por frame: onPointerMove puede disparar muchas veces
   *  por frame y el re-layout del modelo es caro; se acumula y se aplica una
   *  vez por requestAnimationFrame. */
  const dragFrame = useRef<number | null>(null)
  const dragPending = useRef<{ id: string; x: number; y: number } | null>(null)

  const [hoverNode, setHoverNode] = useState<string | null>(null)
  const [tooltip, setTooltip] = useState<TooltipState | null>(null)
  // #2049: destino del nodo que tiene abierta la tarjeta. null = ese nodo no
  // navega, así que no se promete "Click to view detail".
  const tooltipTarget = tooltip ? tooltipNavTarget(tooltip, Boolean(onTagDevice)) : null

  const hoverCapable = useMemo(
    () =>
      typeof window !== 'undefined' &&
      window.matchMedia('(hover: hover) and (pointer: fine)').matches,
    [],
  )

  // -- aplicar vista (imperativo, sin re-render) -----------------------------
  const persistView = useCallback((v: View) => {
    const l = lastSavedView.current
    if (l && l.x === v.x && l.y === v.y && l.w === v.w && l.h === v.h) return
    lastSavedView.current = v
    try {
      localStorage.setItem(VIEW_KEY, JSON.stringify(v))
    } catch {
      /* localStorage no disponible: solo vista en memoria */
    }
  }, [])

  /** Vista que contiene todo lo dibujado (#2469). Se mide sobre el SVG vivo
   *  porque solo el navegador sabe lo que ocupan textos e iconos; fitView usa
   *  el lienzo declarado como suelo, así que un mapa que cabe no se mueve. */
  const fitRef = useRef<View>({ ...INITIAL_VIEW })

  /**
   * Techo de alejamiento. Por defecto son 2× el lienzo, pero nunca menos de lo
   * que hay dibujado (#2492): con un tope fijo, `fitView` medía la caja real y
   * `clampView` la recortaba un instante después, así que el encuadre de
   * partida y el botón de restablecer enseñaban un mapa cortado y los nodos de
   * fuera solo aparecían paneando, sin nada que avisara de que estaban ahí.
   * Tampoco menos que la vista guardada del usuario, que se midió cuando el
   * mapa era el que era y todavía no se ha vuelto a medir.
   */
  const techoW = useCallback(
    () => Math.max(MAX_W, fitRef.current.w, initialView?.w ?? 0),
    [initialView],
  )

  /**
   * Ancho del contenedor en px, cacheado.
   *
   * `applyView` corre en cada frame mientras se arrastra el mapa, y leer el
   * layout ahí serían tantos reflows como frames. El ancho solo cambia cuando
   * cambia la ventana o el sidebar, que es justo lo que observa esto.
   */
  const anchoRef = useRef(0)
  useEffect(() => {
    const el = containerRef.current
    if (!el) return
    const medir = () => {
      anchoRef.current = el.getBoundingClientRect().width
    }
    medir()
    const ro = new ResizeObserver(medir)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  const applyView = useCallback((v: View) => {
    const cv = clampView(v, techoW())
    viewRef.current = cv
    const svg = svgRef.current
    svg?.setAttribute('viewBox', `${cv.x} ${cv.y} ${cv.w} ${cv.h}`)
    // #2490: el suelo del texto se recalcula aquí porque depende de la vista
    // Y del ancho en pantalla, y los dos cambian por su cuenta (zoom, ventana,
    // sidebar). Es una propiedad CSS y no estado de React a propósito: esto
    // corre en cada frame de arrastre y un re-render del mapa entero por
    // frame no es negociable.
    const ancho = anchoRef.current
    svg?.style.setProperty('--map-k', String(factorTexto(ancho, cv.w, MIN_LABEL_PX, LABEL_BASE)))
    // #2500: los distintivos no se agrandan, se quitan. Se usa `visibility`
    // y no un tamaño porque es de las propiedades que copia la exportación a
    // SVG/PNG, así que el fichero sale igual que la pantalla.
    svg?.style.setProperty('--map-distintivos', distintivosVisibles(ancho, cv.w) ? 'visible' : 'hidden')
    persistView(cv)
  }, [persistView, techoW])

  const medirEncaje = useCallback((): View => {
    const svg = svgRef.current
    if (!svg) return fitRef.current
    try {
      const bb = svg.getBBox()
      fitRef.current = fitView({ x: bb.x, y: bb.y, w: bb.width, h: bb.height })
    } catch {
      /* sin layout: se queda la última medida (o el lienzo) */
    }
    return fitRef.current
  }, [])

  // El SVG declara INITIAL_VIEW en el JSX; al montar se aplica la vista
  // guardada (issue #777) en cuanto existe el ref.
  useEffect(() => {
    applyView(viewRef.current)
  }, [applyView])

  // Sin vista guardada, el encuadre de partida es el del contenido. Hay que
  // medir DESPUÉS de las animaciones de entrada: mientras los nodos entran, la
  // caja todavía no es la definitiva y saldría un encuadre corto.
  useEffect(() => {
    if (initialView) return // el usuario tiene su vista: no se le toca
    applyView(medirEncaje())
    const base = { ...viewRef.current } // ya pasada por clampView
    const t = window.setTimeout(() => {
      // Si entretanto hubo pan o zoom, el encuadre es cosa del usuario.
      const v = viewRef.current
      if (v.x !== base.x || v.y !== base.y || v.w !== base.w || v.h !== base.h) return
      applyView(medirEncaje())
    }, reduce ? 150 : 1800)
    return () => window.clearTimeout(t)
  }, [initialView, applyView, medirEncaje, reduce])

  const zoomAt = useCallback(
    (clientX: number, clientY: number, factor: number) => {
      const el = containerRef.current
      if (!el) return
      const rect = el.getBoundingClientRect()
      const v = viewRef.current
      const px = clientX - rect.left
      const py = clientY - rect.top
      const newW = clamp(v.w * factor, MIN_W, techoW())
      const newH = newW * (VB_H / VB_W)
      applyView({
        w: newW,
        h: newH,
        x: v.x + (px / rect.width) * v.w - (px / rect.width) * newW,
        y: v.y + (py / rect.height) * v.h - (py / rect.height) * newH,
      })
      setTooltip(null)
    },
    [applyView, techoW],
  )

  const zoomCenter = useCallback(
    (factor: number) => {
      const el = containerRef.current
      if (!el) return
      const rect = el.getBoundingClientRect()
      zoomAt(rect.left + rect.width / 2, rect.top + rect.height / 2, factor)
    },
    [zoomAt],
  )

  const resetView = useCallback(() => {
    const from = { ...viewRef.current }
    // "Restablecer vista" vuelve al mapa entero, que es la caja dibujada y no
    // el lienzo declarado: si no, el botón devolvía a una vista que recorta.
    const to = medirEncaje()
    if (reduce) {
      applyView({ ...to })
      return
    }
    animate(0, 1, {
      duration: 0.4,
      ease: [0.16, 1, 0.3, 1],
      onUpdate: (t) => {
        applyView({
          x: from.x + (to.x - from.x) * t,
          y: from.y + (to.y - from.y) * t,
          w: from.w + (to.w - from.w) * t,
          h: from.h + (to.h - from.h) * t,
        })
      },
    })
  }, [applyView, medirEncaje, reduce])

  // #2344: centra y encuadra la vista en un punto del mapa. El layout no se
  // toca (solo la vista); radius decide el encuadre (chip pequeno, router
  // mayor). Respeta reduce-motion y reutiliza la vista persistida.
  const focusOn = useCallback(
    (x: number, y: number, radius = 40) => {
      const w = clamp(Math.max(260, radius * 8), MIN_W, MAX_W)
      const h = w * (VB_H / VB_W)
      const to = clampView({ x: x - w / 2, y: y - h / 2, w, h }, techoW())
      const from = { ...viewRef.current }
      if (reduce) {
        applyView(to)
        return
      }
      animate(0, 1, {
        duration: 0.35,
        ease: [0.16, 1, 0.3, 1],
        onUpdate: (t) => {
          applyView({
            x: from.x + (to.x - from.x) * t,
            y: from.y + (to.y - from.y) * t,
            w: from.w + (to.w - from.w) * t,
            h: from.h + (to.h - from.h) * t,
          })
        },
      })
    },
    [applyView, reduce, techoW],
  )

  // #2345: exportacion del mapa a SVG/PNG sin direcciones MAC ni IP. El SVG
  // se genera de una copia clonada con los estilos calculados; el mapa en
  // pantalla no se modifica.
  const exportSvg = useCallback(() => {
    const svg = svgRef.current
    if (!svg) return
    const text = buildStandaloneSvg(svg)
    downloadBlob(new Blob([text], { type: 'image/svg+xml;charset=utf-8' }), 'netpulse-topology.svg')
  }, [])

  const exportPng = useCallback(async () => {
    const svg = svgRef.current
    if (!svg) return
    const blob = await svgToPngBlob(buildStandaloneSvg(svg))
    if (blob) downloadBlob(blob, 'netpulse-topology.png')
  }, [])

  // API para los botones del header, el buscador y la exportacion
  useEffect(() => {
    apiRef.current = {
      zoomIn: () => zoomCenter(1 / 1.3),
      zoomOut: () => zoomCenter(1.3),
      reset: resetView,
      getView: () => ({ ...viewRef.current }),
      setView: (v) => applyView(v),
      focusOn,
      exportSvg,
      exportPng,
    }
  }, [apiRef, zoomCenter, resetView, applyView, focusOn, exportSvg, exportPng])

  // Rueda: zoom (listener no-pasivo para evitar scroll de página)
  useEffect(() => {
    const el = containerRef.current
    if (!el) return
    const onWheel = (e: WheelEvent) => {
      e.preventDefault()
      zoomAt(e.clientX, e.clientY, Math.exp(e.deltaY * 0.0016))
    }
    el.addEventListener('wheel', onWheel, { passive: false })
    return () => el.removeEventListener('wheel', onWheel)
  }, [zoomAt])

  // -- gestos pointer (pan con 1 dedo, pinch con 2) ---------------------------
  const onPointerDown = useCallback((e: ReactPointerEvent<HTMLDivElement>) => {
    // #1983: con un nodo en la mano, un segundo dedo no debe armar un pan o
    // un pinch: al levantar el primero el lienzo se movia bajo el nodo.
    if (dragNode.current) return
    containerRef.current?.setPointerCapture(e.pointerId)
    pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
    moved.current = false
    const rect = containerRef.current?.getBoundingClientRect()
    if (pointers.current.size === 1) {
      drag.current = { px: e.clientX, py: e.clientY }
      pinch.current = null
    } else if (pointers.current.size === 2 && rect) {
      drag.current = null
      const pts = [...pointers.current.values()]
      pinch.current = {
        view0: { ...viewRef.current },
        mid0: {
          x: (pts[0]!.x + pts[1]!.x) / 2 - rect.left,
          y: (pts[0]!.y + pts[1]!.y) / 2 - rect.top,
        },
        dist0: Math.hypot(pts[0]!.x - pts[1]!.x, pts[0]!.y - pts[1]!.y) || 1,
      }
    }
  }, [])

  // -- arrastre de nodos en modo edición (issue #656) ------------------------
  // En editMode, un pointerdown sobre un nodo router/chip inicia su arrastre
  // (stopPropagation para no arrancar el pan del lienzo). Durante el move se
  // re-laya el modelo con la posición del nodo (throttleado a 1/frame); al soltar
  // se limpia el estado.
  const startNodeDrag = useCallback(
    (id: string, startX: number, startY: number, e: ReactPointerEvent) => {
      if (!editMode || !onMoveNode) return
      e.stopPropagation()
      e.preventDefault()
      // Registrar el puntero y anular pan/pinch: el onPointerDown del
      // contenedor NO corre (el stopPropagation lo impide) y sin registro el
      // onPointerMove hace early-return → el arrastre no movía nada (bug
      // encontrado al validar el preview).
      pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
      drag.current = null
      pinch.current = null
      dragNode.current = { id, startX, startY, startCX: e.clientX, startCY: e.clientY }
      moved.current = true
      containerRef.current?.setPointerCapture(e.pointerId)
      setTooltip(null)
      setHoverNode(null)
    },
    [editMode, onMoveNode],
  )

  const flushNodeDrag = useCallback(() => {
    if (dragFrame.current !== null) {
      cancelAnimationFrame(dragFrame.current)
      dragFrame.current = null
    }
    const p = dragPending.current
    dragPending.current = null
    if (p) onMoveNode?.(p.id, Math.round(p.x), Math.round(p.y))
  }, [onMoveNode])

  const onPointerMove = useCallback(
    (e: ReactPointerEvent<HTMLDivElement>) => {
      if (!pointers.current.has(e.pointerId)) return
      pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
      const el = containerRef.current
      if (!el) return
      const rect = el.getBoundingClientRect()

      // arrastre de nodo en edición: mover al nodo (y su subárbol, vía el
      // layout del modelo) sin pan del lienzo.
      if (dragNode.current) {
        moved.current = true
        const d = dragNode.current
        const v = viewRef.current
        const dx = ((e.clientX - d.startCX) / rect.width) * v.w
        const dy = ((e.clientY - d.startCY) / rect.height) * v.h
        dragPending.current = { id: d.id, x: d.startX + dx, y: d.startY + dy }
        if (dragFrame.current === null) {
          dragFrame.current = requestAnimationFrame(() => {
            dragFrame.current = null
            const p = dragPending.current
            dragPending.current = null
            if (p) onMoveNode?.(p.id, Math.round(p.x), Math.round(p.y))
          })
        }
        return
      }

      if (pinch.current && pointers.current.size >= 2) {
        const pts = [...pointers.current.values()]
        const mid = {
          x: (pts[0]!.x + pts[1]!.x) / 2 - rect.left,
          y: (pts[0]!.y + pts[1]!.y) / 2 - rect.top,
        }
        const cur = Math.hypot(pts[0]!.x - pts[1]!.x, pts[0]!.y - pts[1]!.y) || 1
        const { view0, mid0, dist0 } = pinch.current
        const factor = dist0 / cur
        const newW = clamp(view0.w * factor, MIN_W, techoW())
        const newH = newW * (VB_H / VB_W)
        applyView({
          w: newW,
          h: newH,
          x: view0.x + (mid0.x / rect.width) * view0.w - (mid.x / rect.width) * newW,
          y: view0.y + (mid0.y / rect.height) * view0.h - (mid.y / rect.height) * newH,
        })
        moved.current = true
        setTooltip(null)
        return
      }

      if (drag.current && pointers.current.size === 1) {
        const v = viewRef.current
        const dx = ((e.clientX - drag.current.px) / rect.width) * v.w
        const dy = ((e.clientY - drag.current.py) / rect.height) * v.h
        if (Math.abs(e.clientX - drag.current.px) + Math.abs(e.clientY - drag.current.py) > 3) {
          moved.current = true
          setTooltip(null)
        }
        applyView({ ...v, x: v.x - dx, y: v.y - dy })
        drag.current = { px: e.clientX, py: e.clientY }
      }
    },
    [applyView, onMoveNode, techoW],
  )

  const endPointer = useCallback(
    (e: ReactPointerEvent<HTMLDivElement>) => {
      if (dragNode.current) {
        flushNodeDrag()
        dragNode.current = null
      }
      pointers.current.delete(e.pointerId)
      if (pointers.current.size < 2) pinch.current = null
      if (pointers.current.size === 0) drag.current = null
      if (containerRef.current?.hasPointerCapture(e.pointerId)) {
        containerRef.current.releasePointerCapture(e.pointerId)
      }
    },
    [flushNodeDrag],
  )

  // -- tooltips ---------------------------------------------------------------
  // #1045: en modo edición de layout se suprime cualquier apertura de tarjeta
  // (hover/focus de routers, chips, internet, peers) para no estorbar al arrastrar.
  const openTooltip = useCallback(
    (data: TooltipData) => {
      if (editMode) return
      const el = containerRef.current
    if (!el) return
    const rect = el.getBoundingClientRect()
    const v = viewRef.current
    // nodos en la zona superior del mapa: tooltip hacia abajo
    const below = data.kind === 'internet' || data.kind === 'peer' || data.kind === 'peersOverflow'
    const left = clamp(((data.x - v.x) / v.w) * rect.width, 130, rect.width - 130)
    const rawTop = ((data.y - v.y) / v.h) * rect.height
    const top = below ? clamp(rawTop, 16, rect.height - 190) : clamp(rawTop, 190, rect.height - 20)
    setTooltip({ ...data, left, top, below })
    },
    [editMode],
  )

  // #1045: si se activa el modo edición con una tarjeta abierta, cerrarla.
  useEffect(() => {
    if (editMode) setTooltip(null)
  }, [editMode])

  // El cierre no es inmediato: si el cursor deja el nodo rumbo al popup (que
  // flota sobre él), un retardo evita que el popup desaparezca antes de
  // poder clicarlo (issue #255). Entrar en otro nodo o en el propio popup lo
  // cancela (el tooltip nuevo reemplaza al viejo al instante). #656: 1,2 s
  // para viajar hasta la tarjeta y usar su botón "Etiquetar"; si el puntero
  // pasa por otro chip, ese chip abre su propia tarjeta sin esperar.
  const scheduleClose = useCallback(() => {
    if (!hoverCapable) return
    if (hoverCloseTimer.current !== null) return
    hoverCloseTimer.current = window.setTimeout(() => {
      hoverCloseTimer.current = null
      setTooltip(null)
      setHoverNode(null)
    }, 1200)
  }, [hoverCapable])

  const cancelClose = useCallback(() => {
    if (hoverCloseTimer.current !== null) {
      window.clearTimeout(hoverCloseTimer.current)
      hoverCloseTimer.current = null
    }
  }, [])

  // Limpieza del timer al desmontar (evita setState tras unmount).
  useEffect(
    () => () => {
      if (hoverCloseTimer.current !== null) window.clearTimeout(hoverCloseTimer.current)
      if (dragFrame.current !== null) cancelAnimationFrame(dragFrame.current)
    },
    [],
  )

  const closeHover = scheduleClose

  // -- interacción con nodos ---------------------------------------------------
  const handleNodeHover = useCallback(
    (data: TooltipData, e: ReactPointerEvent) => {
      if (e.pointerType !== 'mouse') return
      cancelClose()
      setHoverNode(data.id)
      openTooltip(data)
    },
    [cancelClose, openTooltip],
  )

  /** Teclado (issue #255): el foco abre el popup igual que el hover. */
  const handleNodeFocus = useCallback(
    (data: TooltipData) => {
      if (!hoverCapable) return
      cancelClose()
      setHoverNode(data.id)
      openTooltip(data)
    },
    [hoverCapable, cancelClose, openTooltip],
  )

  const handleNodeClick = useCallback(
    (data: TooltipData, navTo?: string) => {
      if (moved.current) return
      if (hoverCapable) {
        if (navTo) navigate(navTo)
        return
      }
      if (tooltip?.id === data.id) {
        if (navTo) navigate(navTo)
        return
      }
      setHoverNode(data.id)
      openTooltip(data)
    },
    [hoverCapable, navigate, openTooltip, tooltip?.id],
  )

  /** click en nodo: no propagar al fondo (que cerraría el tooltip) */
  const nodeClick = useCallback(
    (e: { stopPropagation: () => void }, data: TooltipData, navTo?: string) => {
      e.stopPropagation()
      handleNodeClick(data, navTo)
    },
    [handleNodeClick],
  )

  // -- atenuación por hover / búsqueda (#2344) ---------------------------------
  const highlightId = hoverNode ?? focusNodeId ?? null
  const related = useMemo(() => (highlightId ? relatedTo(highlightId) : null), [highlightId, relatedTo])
  /** chip por id (para resolver el host de un CT en tooltips) */
  const chipById = useMemo(() => new Map(chips.map((c) => [c.id, c])), [chips])
  /** nombre visible de un router por id (D8: "Puerto de <router>") */
  const routerName = useCallback(
    (id: string) => routerNodes.find((n) => n.id === id)?.router.name ?? id,
    [routerNodes],
  )
  /**
   * De quién es el puerto en el que cuelga un nodo. `port` es del PADRE, no
   * del router: en una cadena (AP → switch → router) el puerto del AP es una
   * boca del switch, y etiquetarlo "Puerto de <router>" señalaba un equipo
   * que ni siquiera tiene esa boca.
   */
  const portOwnerName = useCallback(
    (node: DistributionNode) => {
      const parent = node.parent ? distNodes.find((n) => n.id === node.parent) : undefined
      return parent ? (parent.node.name ?? parent.node.ip ?? t('topology.dist.managed')) : routerName(node.routerId)
    },
    [distNodes, routerName, t],
  )
  /** datos del tooltip de un chip: +N si es host hipervisor, host si es CT */
  const chipTip = useCallback(
    (chip: ChipNode): TooltipData => ({
      kind: 'chip',
      id: chip.id,
      chip,
      hostCtCount: ctCountByHost.get(chip.id) ?? 0,
      ctHost: chip.isCt ? chipById.get(chip.hubId)?.device : undefined,
      x: chip.x,
      y: chip.y - chip.size / 2 - 6,
    }),
    [ctCountByHost, chipById],
  )
  const nodeOpacity = useCallback(
    (id: string) => {
      if (!related) return 1
      return related.nodes.has(id) ? 1 : 0.4
    },
    [related],
  )
  const linkHighlighted = useCallback(
    (id: string) => hoverLink === id || (related?.links.has(id) ?? false),
    [hoverLink, related],
  )

  const showFlow = flow && !reduce

  // delays de la coreografía de montaje (0 si reduced-motion)
  const T = reduce ? 0 : 1

  const springPop = (delay: number) =>
    reduce
      ? { duration: 0 }
      : { delay, type: 'spring' as const, stiffness: 260, damping: 20 }

  // ---------------------------------------------------------------------------
  // Render
  // ---------------------------------------------------------------------------

  return (
    <div
      ref={containerRef}
      className="absolute inset-0 touch-none select-none"
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={endPointer}
      onPointerCancel={endPointer}
    >
      <svg
        ref={svgRef}
        viewBox={`${INITIAL_VIEW.x} ${INITIAL_VIEW.y} ${INITIAL_VIEW.w} ${INITIAL_VIEW.h}`}
        preserveAspectRatio="xMidYMid meet"
        className="h-full w-full"
        role="img"
        aria-label={t('topology.mapAria')}
        onClick={() => {
          if (!moved.current) {
            setTooltip(null)
            setHoverNode(null)
          }
        }}
      >
        <defs>
          <linearGradient id="topo-gw-grad" x1="0" y1="0" x2="1" y2="1">
            <stop offset="0%" stopColor={COLOR.accent} stopOpacity="0.28" />
            <stop offset="100%" stopColor={COLOR.tunnel} stopOpacity="0.28" />
          </linearGradient>
          <filter id="glow-ok" x="-50%" y="-50%" width="200%" height="200%">
            <feGaussianBlur stdDeviation="3" result="blur" />
            <feFlood floodColor={COLOR.ok} floodOpacity="0.4" result="color" />
            <feComposite in="color" in2="blur" operator="in" result="glow" />
            <feMerge><feMergeNode in="glow" /><feMergeNode in="SourceGraphic" /></feMerge>
          </filter>
          <filter id="glow-warn" x="-50%" y="-50%" width="200%" height="200%">
            <feGaussianBlur stdDeviation="4" result="blur" />
            <feFlood floodColor={COLOR.warn} floodOpacity="0.5" result="color" />
            <feComposite in="color" in2="blur" operator="in" result="glow" />
            <feMerge><feMergeNode in="glow" /><feMergeNode in="SourceGraphic" /></feMerge>
          </filter>
          <filter id="glow-danger" x="-50%" y="-50%" width="200%" height="200%">
            <feGaussianBlur stdDeviation="4" result="blur" />
            <feFlood floodColor={COLOR.danger} floodOpacity="0.5" result="color" />
            <feComposite in="color" in2="blur" operator="in" result="glow" />
            <feMerge><feMergeNode in="glow" /><feMergeNode in="SourceGraphic" /></feMerge>
          </filter>
          <filter id="glow-tunnel" x="-50%" y="-50%" width="200%" height="200%">
            <feGaussianBlur stdDeviation="3" result="blur" />
            <feFlood floodColor={COLOR.tunnel} floodOpacity="0.35" result="color" />
            <feComposite in="color" in2="blur" operator="in" result="glow" />
            <feMerge><feMergeNode in="glow" /><feMergeNode in="SourceGraphic" /></feMerge>
          </filter>
        </defs>

        {/* --------------------- Sitios remotos (#2438) ----------------------- */}
        {/* Al fondo del todo: encierra el sitio con sus clientes para que "esto
            está en otro edificio" se vea de un vistazo. Hasta ahora la única
            pista era leer los nombres de los equipos uno a uno. */}
        <g aria-hidden>
          {model.siteGroups.map((g) => {
            const color = g.root.siteColor ?? COLOR.tunnel
            return (
              <g key={`site-${g.site}`}>
                <rect
                  x={g.bbox.x} y={g.bbox.y} width={g.bbox.w} height={g.bbox.h} rx={28}
                  fill={color} fillOpacity={0.045}
                  stroke={color} strokeOpacity={0.3} strokeWidth={1.5} strokeDasharray="7 7"
                />
                <text
                  x={g.bbox.x + 18} y={g.bbox.y + 26}
                  className="font-mono uppercase tracking-[0.1em]"
                  style={{ fontSize: 'calc(14px * var(--map-k, 1))' }}
                  fill={color} fillOpacity={0.85}
                >
                  {g.site}
                </text>
              </g>
            )
          })}
        </g>

        {/* ------------------------- Anillos guía wifi ------------------------- */}
        {/* guías para TODOS los anillos usados (el modelo añade anillos extra
            si el wifi supera el aforo de los dos primeros) */}
        <g aria-hidden>
          {routerNodes.filter((n) => n.id !== model.modemNode?.id).map((node) =>
            (model.ringRadii.get(node.id) ?? (node.id === model.gatewayNode?.id ? [96, 130] : [82, 120])).map((r) => (
              <circle
                key={`${node.id}-ring-${r}`}
                cx={node.x}
                cy={node.y}
                r={r}
                fill="none"
                stroke="rgb(var(--border-strong))"
                strokeWidth={1}
                strokeDasharray="2 6"
                opacity={0.3}
              />
            )),
          )}
        </g>

        {/* ------------------------- Enlaces ------------------------- */}
        <g>
          {links.map((link, i) => {
            const highlighted = linkHighlighted(link.id)
            const isWg = link.kind === 'wg'
            const isWifiUp = link.kind === 'uplink' && link.wifi
            const drawDelay = link.kind === 'wan' ? 0.25 : link.kind === 'uplink' ? 0.8 + i * 0.12 : 1.5
            const stroke = linkColor(link)
            const baseOpacity = link.kind === 'wired' ? 0.45 : link.kind === 'dist' ? 0.55 : isWifiUp ? 0.8 : link.kind === 'uplink' ? 0.55 : 0.9
            // #2269: enlace entre sitios distintos se dibuja discontinuo.
            // #2343: el WAN de respaldo sin trafico va discontinuo.
            // #2439: la unidad unida por tunel se dibuja con el MISMO trazo que
            // los tuneles wg ('7 7'), antes que con el de inter-sitio: lo que
            // tiene que leerse de un vistazo es que eso va por WireGuard, no
            // por un cable. Va primero que interSite porque las dos cosas son
            // ciertas a la vez (otro sitio Y tunel) y la del tunel es la que
            // explica por que la latencia no es de LAN.
            const dash = isWg || link.tunnel ? '7 7' : isWifiUp ? '8 6' : link.interSite ? '10 6' : link.wanInactive ? '6 5' : undefined
            return (
              <g key={link.id}>
                {/* base */}
                {/* #2343: un enlace discontinuo (WAN de respaldo sin trafico) se
                    pinta sin animar pathLength: framer-motion pisa el
                    strokeDasharray con "1 1" al animar pathLength y el trazo
                    discontinuo se perdia. */}
                {link.wanInactive ? (
                  <path
                    id={`topo-link-${link.id}`}
                    d={link.d}
                    fill="none"
                    stroke={stroke}
                    strokeWidth={link.width}
                    strokeLinecap="round"
                    strokeDasharray={dash}
                    opacity={baseOpacity}
                  />
                ) : (
                  <motion.path
                    id={`topo-link-${link.id}`}
                    d={link.d}
                    fill="none"
                    stroke={stroke}
                    strokeWidth={link.width}
                    strokeLinecap="round"
                    strokeDasharray={dash}
                    opacity={baseOpacity}
                    filter={isWg ? 'url(#glow-tunnel)' : undefined}
                    initial={reduce ? { pathLength: 1 } : { pathLength: 0 }}
                    animate={{ pathLength: 1 }}
                    transition={reduce ? { duration: 0 } : { delay: drawDelay * T, duration: 0.4, ease: 'easeOut' }}
                  />
                )}
                {/* flujo del dash en túneles WG */}
                {isWg && !reduce && (
                  <motion.path
                    d={link.d}
                    fill="none"
                    stroke={COLOR.tunnel}
                    strokeWidth={link.width}
                    strokeLinecap="round"
                    strokeDasharray="7 7"
                    initial={{ opacity: 0 }}
                    animate={{ opacity: 0.9, strokeDashoffset: [0, -28] }}
                    transition={{
                      opacity: { delay: 1.8 * T, duration: 0.4 },
                      strokeDashoffset: { duration: 1.4, repeat: Infinity, ease: 'linear' },
                    }}
                  />
                )}
                {/* highlight (hover tabla / nodo) */}
                <motion.path
                  d={link.d}
                  fill="none"
                  stroke={isWg ? COLOR.tunnel : COLOR.accent}
                  strokeWidth={link.width + 1.5}
                  strokeLinecap="round"
                  style={{ filter: `drop-shadow(0 0 6px ${isWg ? COLOR.tunnel : COLOR.accent})` }}
                  initial={false}
                  animate={{ opacity: highlighted ? 1 : 0 }}
                  transition={{ duration: 0.3 }}
                />
                {/* zona de hit ampliada */}
                <path
                  d={link.d}
                  fill="none"
                  stroke="transparent"
                  strokeWidth={link.kind === 'wired' ? 8 : 16}
                  className="cursor-pointer"
                  onPointerEnter={(e) => {
                    if (e.pointerType === 'mouse') onHoverLink(link.id)
                  }}
                  onPointerLeave={(e) => {
                    if (e.pointerType === 'mouse') onHoverLink(null)
                  }}
                />
              </g>
            )
          })}

          {/* paquetes animados (∝ Mbps, color del enlace) */}
          {showFlow &&
            links
              .filter((l) => l.packets > 0)
              .map((l) =>
                Array.from({ length: l.packets }, (_, i) => (
                  <PacketDot
                    key={`${l.id}-p${i}`}
                    pathId={`topo-link-${l.id}`}
                    dur={l.packetDur}
                    begin={-((l.packetDur / l.packets) * i)}
                    color={linkColor(l)}
                  />
                )),
              )}
        </g>

        {/* ------------------------- Internet ------------------------- */}
        <g
          transform={`translate(${internetNode.x} ${internetNode.y})`}
          className="cursor-pointer outline-none"
          role="button"
          tabIndex={0}
          aria-label={t('topology.internetAria', { isp: wan.isp, plan: wan.plan })}
          onPointerEnter={(e) =>
            handleNodeHover({ kind: 'internet', id: 'internet', x: internetNode.x, y: internetNode.y + 46 }, e)
          }
          onPointerLeave={closeHover}
          onFocus={() => handleNodeFocus({ kind: 'internet', id: 'internet', x: internetNode.x, y: internetNode.y + 46 })}
          onBlur={closeHover}
          onClick={(e) =>
            nodeClick(e, { kind: 'internet', id: 'internet', x: internetNode.x, y: internetNode.y + 46 })
          }
          onKeyDown={(e) => {
            if (e.key === 'Enter' || e.key === ' ') {
              e.preventDefault()
              handleNodeClick({ kind: 'internet', id: 'internet', x: internetNode.x, y: internetNode.y + 46 })
            }
          }}
        >
          <motion.g
            initial={reduce ? { opacity: 1 } : { opacity: 0, scale: 0 }}
            animate={{ opacity: nodeOpacity('internet'), scale: 1 }}
            transition={reduce ? { duration: 0.2 } : { ...springPop(0), opacity: { duration: 0.2 } }}
            style={{ transformBox: 'fill-box', transformOrigin: 'center' }}
          >
            {!reduce && (
              <motion.circle
                r={42}
                fill={COLOR.ok}
                initial={{ opacity: 0.08 }}
                animate={{ opacity: [0.05, 0.15, 0.05] }}
                transition={{ duration: 5, repeat: Infinity, ease: 'easeInOut' }}
              />
            )}
            {/* anillo orbital con punto rotando 24s (mockup v5) */}
            {!reduce && (
              <g aria-hidden>
                <circle r={38} fill="none" stroke={COLOR.ok} strokeWidth={1.2} strokeDasharray="3 7" opacity={0.55} />
                <circle r={3} fill={COLOR.ok} cx={0} cy={-38} />
                <animateTransform attributeName="transform" type="rotate" from="0" to="360" dur="24s" repeatCount="indefinite" />
              </g>
            )}
            <circle r={28} fill="rgb(var(--elevated))" stroke={COLOR.ok} strokeWidth={2} />
            <Cloud x={-12} y={-10} width={24} height={20} className="text-ok" strokeWidth={1.75} aria-hidden />
          </motion.g>
        </g>

        {/* ------------------------- Routers ------------------------- */}
        {routerNodes.map((node, i) => {
          const isGw = node.router.roleBadge === 'Principal'
          const isWarn = node.router.status === 'warn'
          const isOffline = node.router.status === 'offline'
          const glowFilter = isOffline ? 'url(#glow-danger)' : isWarn ? 'url(#glow-warn)' : undefined
          const delay = isGw ? 0.55 : 1.0 + (i - 1) * 0.15
          const Icon = RouterIcon
          // #2269: el anillo de una unidad no-gateway lleva el color de su
          // sitio (si lo tiene); el estado y el gateway mandan por encima.
          const siteStroke = !isGw && !isOffline && !isWarn && node.siteColor ? node.siteColor : undefined
          return (
            <motion.g
              key={node.id}
              transform={`translate(${node.x} ${node.y})`}
              className={editMode ? 'cursor-grab outline-none' : 'cursor-pointer outline-none'}
              role="button"
              tabIndex={0}
              data-node-id={node.id}
              // #2438: una unidad SIEMPRE lleva su nombre al lado y un chip de
              // cliente no; el guardián de la captura los distingue por esto.
              data-node-kind="router"
              aria-label={t('topology.routerAria', { name: node.router.name, model: node.router.modelShort, clients: node.router.clients })}
              animate={{ opacity: nodeOpacity(node.id) }}
              transition={{ duration: 0.2 }}
              onPointerDown={editMode ? (e) => startNodeDrag(node.id, node.x, node.y, e) : undefined}
              onPointerEnter={(e) =>
                handleNodeHover({ kind: 'router', id: node.id, router: node.router, x: node.x, y: node.y - node.r - 10 }, e)
              }
              onPointerLeave={closeHover}
              onFocus={() =>
                handleNodeFocus({ kind: 'router', id: node.id, router: node.router, x: node.x, y: node.y - node.r - 10 })
              }
              onBlur={closeHover}
              onClick={(e) =>
                nodeClick(
                  e,
                  { kind: 'router', id: node.id, router: node.router, x: node.x, y: node.y - node.r - 10 },
                  `/routers/${node.id}`,
                )
              }
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault()
                  handleNodeClick(
                    { kind: 'router', id: node.id, router: node.router, x: node.x, y: node.y - node.r - 10 },
                    `/routers/${node.id}`,
                  )
                }
              }}
            >
              {/* halo permanente del gateway / pulso de aviso */}
              {isGw && !reduce && (
                <motion.circle
                  r={node.r + 18}
                  fill={COLOR.accent}
                  initial={{ opacity: 0.1 }}
                  animate={{ opacity: [0.08, 0.22, 0.08] }}
                  transition={{ duration: 6, repeat: Infinity, ease: 'easeInOut' }}
                />
              )}
              {isWarn && !reduce && (
                <circle r={node.r + 8} fill="none" stroke={COLOR.warn} strokeWidth={2}>
                  <animate attributeName="r" values={`${node.r + 8};${node.r + 22}`} dur="1.6s" repeatCount="indefinite" />
                  <animate attributeName="opacity" values="0.6;0" dur="1.6s" repeatCount="indefinite" />
                </circle>
              )}
              <motion.g
                initial={reduce ? { scale: 1 } : { scale: 0 }}
                animate={{ scale: 1 }}
                transition={springPop(delay * T)}
                style={{ transformBox: 'fill-box', transformOrigin: 'center' }}
              >
                <circle
                  r={node.r}
                  fill={isGw ? 'url(#topo-gw-grad)' : 'rgb(var(--elevated))'}
                  stroke={isOffline ? COLOR.danger : isWarn ? COLOR.warn : isGw ? COLOR.accent : siteStroke ?? 'rgb(var(--border-strong))'}
                  strokeWidth={isGw || isWarn || isOffline || siteStroke ? 2 : 1.5}
                  filter={glowFilter}
                />
                <StatusRing node={node} delay={(delay + 0.2) * T} reduce={reduce ?? false} />
                <Icon
                  x={-node.r * 0.44}
                  y={-node.r * 0.44}
                  width={node.r * 0.88}
                  height={node.r * 0.88}
                  className={isWarn ? 'text-warn' : 'text-accent'}
                  strokeWidth={1.75}
                  aria-hidden
                />
              </motion.g>
            </motion.g>
          )
        })}

        {/* ------------------------- Peers WireGuard ------------------------- */}
        {/* #1440: se dibujan TODOS los peers configurados. Un peer sin
            handshake reciente sigue en el mapa, atenuado, con borde discontinuo
            y sin túnel: una caída site-to-site ya no queda invisible. */}
        {peerNodes.map((node, i) => {
          const PeerIcon = PEER_ICONS[node.peer.type] ?? Laptop
          const down = !node.peer.active
          return (
            <g key={node.id} transform={`translate(${node.x} ${node.y})`}>
              <motion.g
                initial={reduce ? { opacity: 1 } : { opacity: 0, scale: 0.6 }}
                animate={{ opacity: 1, scale: 1 }}
                transition={reduce ? { duration: 0 } : { delay: 1.8 * T + i * 0.12, duration: 0.35 }}
                style={{ transformBox: 'fill-box', transformOrigin: 'center' }}
              >
                <motion.g
                  className="cursor-pointer outline-none"
                  role="button"
                  tabIndex={0}
                  aria-label={
                    down
                      ? node.peer.urgent
                        ? t('topology.peerAriaUrgentDown', { name: node.peer.name, ip: node.peer.tunnelIp })
                        : t('topology.peerAriaDown', { name: node.peer.name, ip: node.peer.tunnelIp })
                      : node.peer.urgent
                        ? t('topology.peerAriaUrgent', { name: node.peer.name, ip: node.peer.tunnelIp })
                        : t('topology.peerAria', { name: node.peer.name, ip: node.peer.tunnelIp })
                  }
                  animate={{ opacity: nodeOpacity(node.id) * (down ? 0.55 : 1) }}
                  transition={{ duration: 0.2 }}
                  onPointerEnter={(e) =>
                    handleNodeHover({ kind: 'peer', id: node.id, peer: node.peer, x: node.x, y: node.y + 30 }, e)
                  }
                  onPointerLeave={closeHover}
                  onFocus={() => handleNodeFocus({ kind: 'peer', id: node.id, peer: node.peer, x: node.x, y: node.y + 30 })}
                  onBlur={closeHover}
                  onClick={(e) =>
                    nodeClick(e, { kind: 'peer', id: node.id, peer: node.peer, x: node.x, y: node.y + 30 })
                  }
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault()
                      handleNodeClick({ kind: 'peer', id: node.id, peer: node.peer, x: node.x, y: node.y + 30 })
                    }
                  }}
                >
                  {!reduce && !down && (
                    <circle r={22} fill="none" stroke={COLOR.tunnel} strokeWidth={1.5}>
                      <animate attributeName="r" values="18;27" dur="2.2s" repeatCount="indefinite" />
                      <animate attributeName="opacity" values="0.5;0" dur="2.2s" repeatCount="indefinite" />
                    </circle>
                  )}
                  <rect
                    x={-18}
                    y={-18}
                    width={36}
                    height={36}
                    rx={11}
                    fill="rgb(var(--elevated))"
                    stroke={down ? COLOR.danger : COLOR.tunnel}
                    strokeWidth={1.5}
                    strokeDasharray={down ? '4 3' : undefined}
                  />
                  <PeerIcon
                    x={-9}
                    y={-9}
                    width={18}
                    height={18}
                    className={down ? 'text-danger' : 'text-tunnel'}
                    strokeWidth={1.75}
                    aria-hidden
                  />
                  {/* #1441: la urgencia NO se marca con color (el color ya dice
                      activo/caído): anillo exterior + insignia "!" que también
                      lee el aria-label del grupo. */}
                  {node.peer.urgent && (
                    <>
                      <rect
                        x={-22.5}
                        y={-22.5}
                        width={45}
                        height={45}
                        rx={14}
                        fill="none"
                        stroke={COLOR.warn}
                        strokeWidth={1.5}
                        aria-hidden
                      />
                      <circle cx={18.5} cy={-18.5} r={7.5} fill="rgb(var(--elevated))" stroke={COLOR.warn} strokeWidth={1.5} aria-hidden />
                      <text x={18.5} y={-15.3} textAnchor="middle" fontSize={9.5} fontWeight={800} fill={COLOR.warn} aria-hidden style={{ fontSize: 'calc(9.5px * var(--map-k, 1))' }}>
                        !
                      </text>
                    </>
                  )}
                </motion.g>
                {/* Estado caído sin depender del color: texto + trazo discontinuo
                    (el aria-label del grupo ya lo dice para lectores de pantalla). */}
                {down && (
                  <text
                    x={0}
                    y={34}
                    textAnchor="middle"
                    fontSize={9}
                    style={{ fontSize: 'calc(9px * var(--map-k, 1))' }}
                    fontWeight={700}
                    letterSpacing="0.04em"
                    fill={COLOR.danger}
                    aria-hidden
                  >
                    {`× ${t('topology.peer.down')}`}
                  </text>
                )}
              </motion.g>
            </g>
          )
        })}

        {/* ------------------------- Peers ocultos ("+N") ---------------------- */}
        {hiddenPeers.length > 0 && (
          <g transform={`translate(${PEERS_OVERFLOW_COORD.x} ${PEERS_OVERFLOW_COORD.y})`}>
            <motion.g
              initial={reduce ? { opacity: 1 } : { opacity: 0, scale: 0.6 }}
              animate={{ opacity: nodeOpacity('peers-overflow'), scale: 1 }}
              transition={reduce ? { duration: 0 } : { delay: 2.1 * T, duration: 0.35 }}
              style={{ transformBox: 'fill-box', transformOrigin: 'center' }}
            >
              <g
                className="cursor-pointer outline-none"
                role="button"
                tabIndex={0}
                aria-label={
                  hiddenUrgentCount > 0
                    ? hiddenDownCount > 0
                      ? t('topology.peers.overflowAriaUrgentDown', { count: hiddenPeers.length, urgent: hiddenUrgentCount, down: hiddenDownCount })
                      : t('topology.peers.overflowAriaUrgent', { count: hiddenPeers.length, urgent: hiddenUrgentCount })
                    : hiddenDownCount > 0
                      ? t('topology.peers.overflowAriaDown', { count: hiddenPeers.length, down: hiddenDownCount })
                      : t('topology.peers.overflowAria', { count: hiddenPeers.length })
                }
                onPointerEnter={(e) =>
                  handleNodeHover(
                    { kind: 'peersOverflow', id: 'peers-overflow', peers: hiddenPeers, x: PEERS_OVERFLOW_COORD.x, y: PEERS_OVERFLOW_COORD.y + 30 },
                    e,
                  )
                }
                onPointerLeave={closeHover}
                onFocus={() =>
                  handleNodeFocus({
                    kind: 'peersOverflow',
                    id: 'peers-overflow',
                    peers: hiddenPeers,
                    x: PEERS_OVERFLOW_COORD.x,
                    y: PEERS_OVERFLOW_COORD.y + 30,
                  })
                }
                onBlur={closeHover}
                onClick={(e) =>
                  nodeClick(
                    e,
                    { kind: 'peersOverflow', id: 'peers-overflow', peers: hiddenPeers, x: PEERS_OVERFLOW_COORD.x, y: PEERS_OVERFLOW_COORD.y + 30 },
                  )
                }
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault()
                    handleNodeClick({
                      kind: 'peersOverflow',
                      id: 'peers-overflow',
                      peers: hiddenPeers,
                      x: PEERS_OVERFLOW_COORD.x,
                      y: PEERS_OVERFLOW_COORD.y + 30,
                    })
                  }
                }}
              >
                <rect
                  x={-15}
                  y={-11}
                  width={30}
                  height={22}
                  rx={8}
                  fill="rgb(var(--elevated))"
                  stroke={hiddenDownCount === hiddenPeers.length ? COLOR.danger : COLOR.tunnel}
                  strokeWidth={1.5}
                  strokeDasharray={hiddenDownCount > 0 ? '3 2' : undefined}
                />
                <text
                  x={0}
                  y={3.5}
                  textAnchor="middle"
                  fontSize={9.5}
                  style={{ fontSize: 'calc(9.5px * var(--map-k, 1))' }}
                  fontWeight={700}
                  fill={hiddenDownCount === hiddenPeers.length ? COLOR.danger : COLOR.tunnel}
                >
                  +{hiddenPeers.length}
                </text>
                {/* #1441: hay urgentes dentro del chip; la insignia "!" no
                    depende del color y el tooltip dice cuántos. */}
                {hiddenUrgentCount > 0 && (
                  <>
                    <circle cx={17} cy={-11} r={7.5} fill="rgb(var(--elevated))" stroke={COLOR.warn} strokeWidth={1.5} aria-hidden />
                    <text x={17} y={-7.8} textAnchor="middle" fontSize={9.5} fontWeight={800} fill={COLOR.warn} aria-hidden style={{ fontSize: 'calc(9.5px * var(--map-k, 1))' }}>
                      !
                    </text>
                  </>
                )}
              </g>
            </motion.g>
          </g>
        )}

        {/* --------- Clientes ocultos del anillo ("+N", semántica server) ------ */}
        {ringOverflowChips.map((chip, i) => {
          const routerName = routerNodes.find((n) => n.id === chip.routerId)?.router.name ?? chip.routerId
          const tip: Extract<TooltipData, { kind: 'ringOverflow' }> = {
            kind: 'ringOverflow',
            id: `ring-overflow-${chip.routerId}`,
            routerName,
            devices: chip.devices,
            x: chip.x,
            y: chip.y + 30,
          }
          return (
            <g key={`ring-overflow-${chip.routerId}`} transform={`translate(${chip.x} ${chip.y})`}>
              <motion.g
                initial={reduce ? { opacity: 1 } : { opacity: 0, scale: 0.6 }}
                animate={{ opacity: nodeOpacity(`ring-overflow-${chip.routerId}`), scale: 1 }}
                transition={reduce ? { duration: 0 } : { delay: (2.2 + i * 0.1) * T, duration: 0.35 }}
                style={{ transformBox: 'fill-box', transformOrigin: 'center' }}
              >
                <g
                  className="cursor-pointer outline-none"
                  role="button"
                  tabIndex={0}
                  aria-label={t('topology.ring.overflowAria', { count: chip.count, router: routerName })}
                  onPointerEnter={(e) => handleNodeHover(tip, e)}
                  onPointerLeave={closeHover}
                  onFocus={() => handleNodeFocus(tip)}
                  onBlur={closeHover}
                  onClick={(e) => nodeClick(e, tip)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault()
                      handleNodeClick(tip)
                    }
                  }}
                >
                  <rect x={-15} y={-11} width={30} height={22} rx={8} fill="rgb(var(--elevated))" stroke={COLOR.accent} strokeWidth={1.5} />
                  <text x={0} y={3.5} textAnchor="middle" fontSize={9.5} fontWeight={700} fill={COLOR.accent} style={{ fontSize: 'calc(9.5px * var(--map-k, 1))' }}>
                    +{chip.count}
                  </text>
                </g>
              </motion.g>
            </g>
          )
        })}

        {/* ------------------------- Nodos de distribución (switch inferido) --- */}
        {distNodes.map((dv, i) => (
          <DistNodeGroup
            key={dv.id}
            dv={dv}
            delay={(1.5 + i * 0.1) * T}
            reduce={reduce ?? false}
            opacity={nodeOpacity(dv.id)}
            onDragStart={editMode ? (e) => startNodeDrag(dv.id, dv.x, dv.y, e) : undefined}
            onHover={(e) => handleNodeHover({ kind: 'dist', id: dv.id, node: dv.node, x: dv.x, y: dv.y - dv.r - 12 }, e)}
            onLeave={closeHover}
            onFocus={() => handleNodeFocus({ kind: 'dist', id: dv.id, node: dv.node, x: dv.x, y: dv.y - dv.r - 12 })}
            onBlur={closeHover}
            onClick={(e) => nodeClick(e, { kind: 'dist', id: dv.id, node: dv.node, x: dv.x, y: dv.y - dv.r - 12 })}
          />
        ))}

        {/* ------------------------- Chips de dispositivos ------------------------- */}
        {chips.map((chip, i) => (
          <ChipGroup
            key={chip.id}
            chip={chip}
            ctCount={ctCountByHost.get(chip.id) ?? 0}
            hostSource={hypervisorSourceByHost.get(chip.id)}
            isHypervisor={hypervisorHosts.has(chip.id)}
            delay={(1.6 + Math.min(i * 0.02, 0.8)) * T}
            reduce={reduce ?? false}
            opacity={nodeOpacity(chip.id)}
            onDragStart={editMode ? (e) => startNodeDrag(chip.id, chip.x, chip.y, e) : undefined}
            onHover={(e) => handleNodeHover(chipTip(chip), e)}
            onLeave={closeHover}
            onFocus={() => handleNodeFocus(chipTip(chip))}
            onBlur={closeHover}
            onClick={(e) => {
              // #1983: un arrastre en modo edicion termina en click; sin este
              // corte se abria el panel de etiquetado en cada arrastre.
              if (moved.current) return
              if (onTagDevice) {
                nodeClick(e, chipTip(chip))
                onTagDevice(chip.device)
                return
              }
              if (chip.isCt) {
                nodeClick(e, chipTip(chip))
                return
              }
              nodeClick(
                e,
                chipTip(chip),
                `/devices?q=${encodeURIComponent(chip.device.mac ?? chip.device.name)}`,
              )
            }}
          />
        ))}

        {/* ------------------------- Etiquetas ------------------------- */}
        <motion.g
          initial={false}
          animate={{ opacity: showLabels ? 1 : 0 }}
          transition={{ duration: 0.2 }}
          pointerEvents="none"
          aria-hidden={!showLabels}
        >
          {/* Internet */}
          <LabelText x={548} y={54} anchor="start" delay={2.0 * T} reduce={reduce ?? false}
            title={`Internet · ${wan.isp}`} sub={wanSubLine} />
          {/* Gateway */}
          {model.gatewayNode && (
            <LabelText forNode={model.gatewayNode.id} x={model.gatewayNode.label.x} y={model.gatewayNode.label.y} anchor={model.gatewayNode.label.anchor}
              delay={2.05 * T} reduce={reduce ?? false}
              title={model.gatewayNode.router.name}
              sub={`${model.gatewayNode.router.modelShort} · ${roleLabel(model.gatewayNode.router.roleBadge)} · ${t('common.clientsCount', { count: model.gatewayNode.router.clients })}`} />
          )}
          {/* APs */}
          {model.apNodes.map((node, i) => (
            <LabelText key={node.id} forNode={node.id} x={node.label.x} y={node.label.y} anchor={node.label.anchor}
              delay={(2.1 + i * 0.03) * T} reduce={reduce ?? false}
              title={node.router.name}
              sub={node.router.status === 'warn'
                ? `${t('common.clientsCount', { count: node.router.clients })} · ${t('common.status.warn')}`
                : t('common.clientsCount', { count: node.router.clients })}
              subColor={node.router.status === 'warn' ? COLOR.warn : undefined} />
          ))}
          {/* Switches gestionados de la flota (#1279): su label ya se
              calculaba en el modelo pero no se renderizaba, y los switches
              SNMP quedaban como círculos anónimos en el mapa. */}
          {model.switchNodes.map((node, i) => (
            <LabelText key={node.id} forNode={node.id} x={node.label.x} y={node.label.y} anchor={node.label.anchor}
              delay={(2.2 + i * 0.03) * T} reduce={reduce ?? false}
              title={node.router.name}
              sub={node.router.status === 'warn'
                ? `${t('common.clientsCount', { count: node.router.clients })} · ${t('common.status.warn')}`
                : t('common.clientsCount', { count: node.router.clients })}
              subColor={node.router.status === 'warn' ? COLOR.warn : undefined} />
          ))}
          {/* #2438: unidades de otro sitio. Sin esto quedaban como círculos
              anónimos: el mapa pinta los nodos desde routerNodes pero los
              rótulos van por colección, y estas no estaban en ninguna. */}
          {model.siteGroups.flatMap((g, gi) =>
            g.nodes.map((node, i) => (
              <LabelText key={node.id} forNode={node.id} x={node.label.x} y={node.label.y} anchor={node.label.anchor}
                delay={(2.25 + (gi * 4 + i) * 0.03) * T} reduce={reduce ?? false}
                title={node.router.name}
                sub={node.router.status === 'warn'
                  ? `${t('common.clientsCount', { count: node.router.clients })} · ${t('common.status.warn')}`
                  : t('common.clientsCount', { count: node.router.clients })}
                subColor={node.router.status === 'warn' ? COLOR.warn : undefined} />
            )),
          )}
          {/* Módem de la flota (#2440): nodo real en el camino de salida. */}
          {model.modemNode && (
            <LabelText forNode={model.modemNode.id} x={model.modemNode.label.x} y={model.modemNode.label.y} anchor={model.modemNode.label.anchor}
              delay={2.05 * T} reduce={reduce ?? false}
              title={model.modemNode.router.name}
              sub={`${roleLabel(model.modemNode.router.roleBadge)} · ${model.modemNode.router.modelShort}`} />
          )}
          {/* Distnodes (inferidos / gestionados vía LLDP) */}
          {distNodes.map((dv, i) =>
            dv.node.kind === 'managed' ? (
              <LabelText key={dv.id} x={dv.x} y={dv.y - 34} despeje={DESPEJE_DISTINTIVO} anchor="middle" delay={(2.15 + i * 0.03) * T}
                reduce={reduce ?? false} title={dv.node.name ?? t(dv.node.role === 'ap' ? 'topology.dist.ap' : 'topology.dist.managed')}
                sub={[dv.node.ip ?? distBadge(dv.node), portName(dv.node.port, dv.node.portLabel)].filter(Boolean).join(' · ')}
                subColor={COLOR.accent} />
            ) : (
              <LabelText key={dv.id} x={dv.x} y={dv.y - 34} anchor="middle" delay={(2.15 + i * 0.03) * T}
                reduce={reduce ?? false} title={t('topology.dist.title')}
                sub={`${t('topology.dist.inferred')} · ${portName(dv.node.port, dv.node.portLabel)}`} />
            ),
          )}
          {/* Hosts hipervisores (badge +N ya en el chip; etiqueta con puerto y nº CTs).
              #1446: también los hosts SIN invitados (nodo PVE de un clúster que
              no tiene CTs/VMs): antes solo se etiquetaban los de `ctsByHost` y
              un nodo vacío quedaba como cliente cableado anónimo. */}
          {[...new Set([...ctsByHost.keys(), ...hypervisorHosts])].map((hostId, i) => {
            const host = chips.find((c) => c.id === hostId)
            if (!host) return null
            // #561: el host sellado vía API PVE se etiqueta "Proxmox"; el
            // inferido por L2 mantiene la etiqueta genérica de hipervisor.
            const hostKind =
              hypervisorSourceByHost.get(hostId) === 'proxmox'
                ? t('topology.host.proxmox')
                : t('topology.host.hypervisor')
            return (
              <LabelText key={hostId} x={host.x} y={host.y - 38} despeje={(ctCountByHost.get(hostId) ?? 0) > 0 || host.device.lldp ? DESPEJE_DISTINTIVO : 0} anchor="middle" delay={(2.18 + i * 0.03) * T}
                reduce={reduce ?? false} title={host.device.name}
                sub={`${hostKind} · ${portName(host.device.port ?? undefined, host.device.portLabel)} · ${ctCountByHost.get(hostId) ?? 0} CT`} />
            )
          })}
          {/* Peers */}
          {peerNodes.map((node, i) => (
            // #692: label DEBAJO del icono (anchor middle); a los lados el
            // texto se montaba sobre el propio icono y sobre el peer vecino.
            <LabelText key={node.id} x={node.x} y={node.y + 34} anchor="middle"
              delay={(2.2 + i * 0.03) * T} reduce={reduce ?? false}
              title={node.peer.name} sub={t('topology.peerVia')} subColor={COLOR.tunnel} />
          ))}
          {/* Etiquetas de enlace */}
          {links
            .filter((l) => l.label || l.labelKey)
            .map((l, i) => (
              <motion.text
                key={l.id}
                x={l.lx}
                y={l.ly}
                textAnchor={l.lanchor ?? 'start'}
                fontSize={10}
                className="fill-text-muted font-mono"
                style={{ paintOrder: 'stroke', fontSize: 'calc(10px * var(--map-k, 1))' }}
                stroke="rgb(var(--canvas))"
                strokeWidth={3}
                initial={reduce ? { opacity: 0.9 } : { opacity: 0 }}
                animate={{ opacity: 0.9 }}
                transition={{ delay: (2.25 + i * 0.03) * T, duration: reduce ? 0 : 0.3 }}
              >
                {l.labelKey ? (l.labelVars ? t(l.labelKey, l.labelVars) : t(l.labelKey)) : l.label}
              </motion.text>
            ))}
        </motion.g>
      </svg>

      {/* tooltip flotante */}
      {tooltip && (
        <TooltipCard
          tip={tooltip}
          onOpen={
            tooltipTarget
              ? () => {
                  navigate(tooltipTarget)
                  setTooltip(null)
                  setHoverNode(null)
                }
              : undefined
          }
          touch={!hoverCapable}
          wan={wan}
          tunnelPeerByRouter={tunnelPeerByRouter}
          portOwnerName={portOwnerName}
          onTagDevice={
            onTagDevice
              ? (device) => {
                  onTagDevice(device)
                  setTooltip(null)
                  setHoverNode(null)
                }
              : undefined
          }
          onPointerEnter={cancelClose}
          onPointerLeave={scheduleClose}
        />
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------
// Etiqueta de nodo (título + subtítulo)
// ---------------------------------------------------------------------------

/**
 * Procedencia de una caja gestionada: LLDP si el router la vio anunciarse, y
 * si no el integrador que la reportó (p. ej. "proxmox"). Antes decía "LLDP"
 * en todas. "" = sin procedencia conocida.
 */
function distBadge(n: DistributionNode): string {
  if (n.lldp) return 'LLDP'
  return n.source ? n.source.toUpperCase() : ''
}

function LabelText({
  x,
  y,
  anchor,
  title,
  sub,
  subColor,
  delay,
  reduce,
  forNode,
  despeje = 0,
}: {
  x: number
  y: number
  anchor: 'start' | 'middle' | 'end'
  title: string
  sub: string
  subColor?: string
  delay: number
  reduce: boolean
  /** Unidades que el rótulo entero se aparta del nodo para no pisar su
   *  distintivo de esquina (#2495). Se aplica a las DOS líneas por igual, así
   *  que la separación entre ellas no cambia. */
  despeje?: number
  /** Unidad que rotula. Lo usa el guardián de la captura para cazar un nodo
   *  dibujado sin nombre: los círculos salen de una lista y los rótulos de
   *  otras cuatro, y una clase de nodo nueva se queda muda sin que nada avise
   *  (#2438). */
  forNode?: string
}) {
  const dy = dyRotulo(despeje)
  return (
    <motion.g
      data-label-for={forNode}
      initial={reduce ? { opacity: 1 } : { opacity: 0 }}
      animate={{ opacity: 1 }}
      transition={{ delay, duration: reduce ? 0 : 0.3 }}
    >
      <text x={x} y={y} dy={dy.titulo} textAnchor={anchor} fontSize={13} fontWeight={600} className="fill-text-primary"
        style={{ paintOrder: 'stroke', fontSize: 'calc(13px * var(--map-k, 1))' }} stroke="rgb(var(--canvas))" strokeWidth={4}>
        {title}
      </text>
      <text x={x} y={y} dy={dy.sub} textAnchor={anchor} fontSize={10.5} className={subColor ? undefined : 'fill-text-secondary'}
        style={{ paintOrder: 'stroke', fontSize: 'calc(10.5px * var(--map-k, 1))' }}
        stroke="rgb(var(--canvas))" strokeWidth={3} fill={subColor}>
        {sub}
      </text>
    </motion.g>
  )
}

// ---------------------------------------------------------------------------
// Nodo de distribución inferido (círculo dashed, sin IP)
// ---------------------------------------------------------------------------

const DistNodeGroup = memo(function DistNodeGroup({
  dv,
  delay,
  reduce,
  opacity,
  onHover,
  onLeave,
  onFocus,
  onBlur,
  onClick,
  onDragStart,
}: {
  dv: DistNodeView
  delay: number
  reduce: boolean
  opacity: number
  onHover: (e: ReactPointerEvent) => void
  onLeave: () => void
  onFocus: () => void
  onBlur: () => void
  onClick: (e: { stopPropagation: () => void }) => void
  onDragStart?: (e: ReactPointerEvent) => void
}) {
  const { t } = useTranslation()
  const SwitchIcon = DEVICE_ICONS.switch
  const managed = dv.node.kind === 'managed'
  return (
    <motion.g
      transform={`translate(${dv.x} ${dv.y})`}
      className={onDragStart ? 'cursor-grab outline-none' : 'cursor-pointer outline-none'}
      role="button"
      tabIndex={0}
      data-node-id={dv.id}
      aria-label={
        managed
          ? `${dv.node.name ?? t('topology.dist.managed')}, LLDP, ${dv.node.ip ?? ''} ${portName(dv.node.port, dv.node.portLabel)}`
          : `${t('topology.dist.title')}, ${t('topology.dist.inferred')}, ${portName(dv.node.port, dv.node.portLabel)}`
      }
      animate={{ opacity }}
      transition={{ duration: 0.2 }}
      onPointerDown={onDragStart}
      onPointerEnter={onHover}
      onPointerLeave={onLeave}
      onFocus={onFocus}
      onBlur={onBlur}
      onClick={onClick}
      onKeyDown={(e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault()
          onClick(e)
        }
      }}
    >
      <motion.g
        initial={reduce ? { scale: 1 } : { scale: 0 }}
        animate={{ scale: 1 }}
        transition={reduce ? { duration: 0 } : { delay, type: 'spring', stiffness: 260, damping: 20 }}
        style={{ transformBox: 'fill-box', transformOrigin: 'center' }}
      >
        {/* managed: sólido con borde cyan (identificado vía LLDP);
            inferred: círculo dashed (no podemos afirmarlo) */}
        <circle
          r={dv.r + 5}
          fill="none"
          stroke={managed ? COLOR.accent : 'rgb(var(--text-muted))'}
          strokeWidth={1}
          strokeDasharray={managed ? undefined : '2 5'}
          opacity={managed ? 0.5 : 0.6}
        />
        <circle
          r={dv.r}
          fill={managed ? 'rgb(var(--elevated))' : 'rgb(var(--elevated) / 0.65)'}
          stroke={managed ? COLOR.accent : 'rgb(var(--text-muted))'}
          strokeWidth={1.5}
          strokeDasharray={managed ? undefined : '4 4'}
        />
        <SwitchIcon x={-10} y={-10} width={20} height={20} className={managed ? 'text-accent' : 'text-text-secondary'} strokeWidth={1.75} aria-hidden />
        {/* badge LLDP (misma geometría que el badge de los chips) */}
        {managed && (
          <g aria-hidden style={VIS_DISTINTIVO}>
            <rect x={dv.r - 4} y={-dv.r - 4} width={22} height={10} rx={5} fill="rgb(var(--elevated))" stroke={COLOR.accent} strokeWidth={1} />
            <text x={dv.r + 7} y={-dv.r + 3.4} textAnchor="middle" fontSize={6.5} fontWeight={800} fill={COLOR.accent} letterSpacing="0.04em">
              LLDP
            </text>
          </g>
        )}
      </motion.g>
    </motion.g>
  )
})

// ---------------------------------------------------------------------------
// Chip de dispositivo (cliente wifi/cable, hub, host hipervisor o CT)
// ---------------------------------------------------------------------------

/** #1757: color estable por id de VLAN. Paleta corta y repetible: el objetivo
 *  es distinguir segmentos de un vistazo, no codificar una semántica fija. */
const VLAN_COLORS = ['#60A5FA', '#F472B6', '#FBBF24', '#34D399', '#A78BFA', '#FB923C'] as const
const vlanColor = (id: number) =>
  VLAN_COLORS[((Math.trunc(id) % VLAN_COLORS.length) + VLAN_COLORS.length) % VLAN_COLORS.length]!

const ChipGroup = memo(function ChipGroup({
  chip,
  ctCount,
  hostSource,
  isHypervisor = false,
  delay,
  reduce,
  opacity,
  onHover,
  onLeave,
  onFocus,
  onBlur,
  onClick,
  onDragStart,
}: {
  chip: ChipNode
  ctCount: number
  /** origen del host hipervisores ("proxmox" = sellado vía API PVE, #561) */
  hostSource?: string
  /** el chip es un host hipervisor conocido, aunque no tenga invitados (#1446) */
  isHypervisor?: boolean
  delay: number
  reduce: boolean
  opacity: number
  onHover: (e: ReactPointerEvent) => void
  onLeave: () => void
  onFocus: () => void
  onBlur: () => void
  onClick: (e: { stopPropagation: () => void }) => void
  onDragStart?: (e: ReactPointerEvent) => void
}) {
  const d = chip.device
  const S = chip.size
  const half = S / 2
  // #845: el icono elegido por el usuario manda sobre el tipo deducido.
  // El huésped del censo (facet) NO es un cliente: glifo por especie
  // (pod→hexágono, cubo→contenedor, CPU→VM), nunca CircuitBoard.
  const Icon = chip.isWorkload ? workloadIcon(d.manufacturer) : deviceIcon(d)
  // #1757: la VLAN manda sobre el color del borde para que dos clientes del
  // mismo puerto/VLAN se lean como el mismo segmento. LLDP sigue con su badge.
  // Facet CT caído (FACET-TOPOLOGY-CANVAS): el estado del censo manda - un
  // huésped no-running se busca POR COLOR desde el mapa, ámbar = hay un
  // problema bajo este hipervisor.
  const stroke = chip.workloadState === 'warn'
    ? COLOR.warn
    : chip.vlan
      ? vlanColor(chip.vlan.id)
      : d.lldp
        ? COLOR.accent
        : chip.wired
          ? COLOR.ok
          : 'rgb(var(--border-strong))'
  // Host hipervisor (Proxmox…): mini NODO redondo con sus CTs detrás, no un
  // chip cuadrado más (#656 feedback). Acento cuando viene de la API PVE.
  // #1446: un host sin invitados sigue siendo host (si no, caía a cliente).
  const isHost = (ctCount > 0 || isHypervisor) && !chip.isCt
  const hostStroke = hostSource === 'proxmox' ? COLOR.accent : COLOR.ok
  return (
    <g
      transform={`translate(${chip.x} ${chip.y})`}
      data-node-id={chip.id}
      data-vlan-id={chip.vlan ? String(chip.vlan.id) : undefined}
      className={onDragStart ? 'cursor-grab' : undefined}
      onPointerDown={onDragStart}
    >
      <motion.g
        className="cursor-pointer outline-none"
        role="button"
        tabIndex={0}
        aria-label={`${d.name}, ${chip.wired ? 'cable' : d.band}`}
        initial={reduce ? { opacity: 1, scale: 1 } : { opacity: 0, scale: 0 }}
        animate={{ opacity, scale: 1 }}
        transition={reduce ? { duration: 0 } : { delay, type: 'spring', stiffness: 300, damping: 18 }}
        style={{ transformBox: 'fill-box', transformOrigin: 'center' }}
        onPointerEnter={onHover}
        onPointerLeave={onLeave}
        onFocus={onFocus}
        onBlur={onBlur}
        onClick={onClick}
        onKeyDown={(e) => {
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault()
            onClick(e)
          }
        }}
      >
      {isHost ? (
        <>
          {/* halo suave + círculo del mini nodo */}
          <circle r={half + 4} fill="none" stroke={hostStroke} strokeWidth={1} opacity={0.35} />
          <circle
            r={half}
            fill="rgb(var(--elevated))"
            stroke={hostStroke}
            strokeWidth={1.6}
          />
          <Server
            x={-8}
            y={-8}
            width={16}
            height={16}
            style={{ color: hostStroke }}
            strokeWidth={1.75}
            aria-hidden
          />
        </>
      ) : (
        <>
          <rect
            x={-half}
            y={-half}
            width={S}
            height={S}
            rx={7}
            fill="rgb(var(--elevated))"
            stroke={stroke}
            strokeWidth={chip.wired ? 1.3 : 1.1}
          />
          <Icon
            x={-7}
            y={-7}
            width={14}
            height={14}
            style={{ color: chip.workloadState === 'warn' ? COLOR.warn : chip.wired ? COLOR.ok : 'rgb(var(--text-primary))' }}
            strokeWidth={1.9}
            aria-hidden
          />
          {/* badge de banda (wifi): esquina inferior derecha. Los CT de facet
              no tienen banda: son huéspedes del censo, no clientes wifi. */}
          {!chip.wired && !chip.isWorkload && (
            <circle
              cx={half - 2}
              cy={half - 2}
              r={3.8}
              fill={bandColor(chip.band, chip.weak)}
              stroke="rgb(var(--canvas))"
              strokeWidth={1.4}
            />
          )}
        </>
      )}
      {/* badge LLDP: esquina superior derecha */}
      {d.lldp && (
        <g aria-hidden style={VIS_DISTINTIVO}>
          <rect x={half - 4} y={-half - 4} width={22} height={10} rx={5} fill="rgb(var(--elevated))" stroke={COLOR.accent} strokeWidth={1} />
          <text x={half + 7} y={-half + 3.4} textAnchor="middle" fontSize={6.5} fontWeight={800} fill={COLOR.accent} letterSpacing="0.04em">
            LLDP
          </text>
        </g>
      )}
      {/* badge +N de CTs (host hipervisor) */}
      {ctCount > 0 && (
        <g aria-hidden style={VIS_DISTINTIVO}>
          <circle cx={half + 1} cy={-half - 1} r={8} fill="rgb(var(--elevated))" stroke={hostStroke} strokeWidth={1.2} />
          <text x={half + 1} y={-half + 2} textAnchor="middle" fontSize={8} fontWeight={700} fill={hostStroke}>
            +{ctCount}
          </text>
        </g>
      )}
      <title>{d.name}</title>
      </motion.g>
    </g>
  )
})
