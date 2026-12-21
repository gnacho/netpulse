/**
 * NetPulse — Modelo del mapa de topología (v5, mockup aprobado 2-Ago-2026).
 *
 * `buildTopologyModel` deriva todo del bundle del DataProvider (mock en demo,
 * API en live). Vocabulario visual:
 *   - Chip por dispositivo: 26px cable (con puerto FDB) / 24px wifi (badge de
 *     banda; ámbar si señal débil). Badge "LLDP" si el vecino se anuncia.
 *   - Verde sólido = cable físico (WAN, uplinks cableados, cableados, CTs);
 *     discontinuo = inalámbrico (uplink wifi ámbar) o túnel (WG violeta).
 *   - DistributionNode: puerto con varias MACs en el FDB → OUI heterogéneo =
 *     "Switch o bridge (inferido)" (círculo dashed); OUI de hipervisor =
 *     host con badge +N y sus CTs/VMs anidados en grid.
 *   - Túneles WG trazados peer → Internet (el camino físico real es la nube).
 * Layout: gateway/APs en coordenadas canónicas; wifi en anillos concéntricos
 * con arcos prohibidos (uplink, etiqueta, WAN, abanico cableado); cableados
 * en abanicos por hub; CTs en grid bajo el host.
 */
import type { Band, Device, DeviceType, DistributionNode, Router, TopoSemantics, TopoSemLink, WanInfo, WGPeer, WireGuardStats } from '@/data/mock'
import type { WorkloadItem } from '@/data/types'
import { relaxDistNodes } from './distLayout'

/** Regla de honestidad del censo (FACET-TOPOLOGY-CANVAS): solo running/Up/ok
 *  (sin distinguir mayúsculas) es verde; todo lo demás es warn en el mapa.
 *  Exportada: el tooltip la usa para contar los caídos del resumen. */
export const workloadRunning = (state: string | undefined) => {
  const s = (state ?? 'running').toLowerCase()
  return s === 'running' || s === 'up' || s === 'ok'
}

/** viewBox del lienzo SVG */
export const VB_W = 1000
export const VB_H = 850

/** Caja rectangular en coordenadas del mapa (el `View` de TopologyMap). */
export interface Box {
  x: number
  y: number
  w: number
  h: number
}

/** Lienzo declarado: el espacio en el que el layout cree que coloca los nodos. */
export const CANVAS: Box = { x: 0, y: 0, w: VB_W, h: VB_H }

/** Margen alrededor del contenido medido, en unidades del mapa. Tiene que
 *  absorber las animaciones en bucle: los anillos del nodo de Internet laten
 *  y la caja medida respira ~12 unidades por arriba según el instante en que
 *  se mida. */
const FIT_PAD = 40
/** La caja encajada se redondea hacia fuera a esta rejilla para que dos medidas
 *  tomadas en fases distintas del latido den el mismo encuadre, en vez de un
 *  zoom ligeramente distinto en cada carga. Muestreada cada 250 ms sobre la
 *  misma topología, la caja medida respira unas 13 unidades (y de -18 a -31,
 *  ancho de 985 a 996), así que la rejilla va bastante por encima: con 20 el
 *  encuadre cambiaba entre cargas. */
const FIT_GRID = 50

/** Zoom máximo: la mitad del lienzo declarado. */
export const MIN_W = VB_W / 2
/**
 * Zoom mínimo por defecto: el doble del lienzo.
 *
 * Es un SUELO, no un techo: `clampView` admite una vista encajada más ancha
 * que esto (#2492). Medido en el navegador, un tope duro de 2× dejaba fuera
 * del encuadre inicial a toda flota cuyo contenido pasara de 2000 unidades:
 * una de quince sitios con veinte clientes por unidad dibuja una caja de 5476
 * y se quedaba viendo el 37% de su ancho. `fitView` medía bien y `clampView`
 * recortaba justo después, así que "restablecer vista" - el botón cuyo único
 * trabajo es enseñar el mapa - era precisamente el que dejaba fuera la mitad,
 * y los nodos de fuera solo se alcanzaban paneando sin nada que avisara.
 */
export const MAX_W = VB_W * 2

/**
 * Suelo de tamaño del texto del mapa (#2490).
 *
 * Los textos se dimensionan en unidades del viewBox, así que su tamaño REAL en
 * pantalla es el nominal multiplicado por la escala de la vista, y esa escala
 * baja tanto con el zoom como con el ancho de la ventana. Medido en el
 * navegador con la demo tal cual, sin flota grande ni zoom: a 1920 px el
 * nombre de una unidad se dibuja a 12,4 px, y a 1024 px a 6,7 px, con 30 de
 * los 31 textos del mapa por debajo de 7 px.
 */
export const MIN_LABEL_PX = 9
/** Tamaño nominal del nombre de una unidad: la referencia de su suelo. */
export const LABEL_BASE = 13
/**
 * Suelo aparte para los distintivos pequeños (`LLDP`, `+N`).
 *
 * Son deliberadamente discretos: dicen de dónde salió un dato o cuántos
 * clientes no caben, y agrandarlos hasta el tamaño de un nombre los
 * convertiría en lo primero que se mira. Pero con el factor de los nombres se
 * quedan clavados en una fracción suya (6,0 px frente a 9,0 px del nombre a
 * 1024 px), que ya no es discreto sino ilegible. Con suelo propio se quedan
 * pequeños y legibles a la vez.
 */
export const MIN_BADGE_PX = 6
/** Tamaño nominal del distintivo más pequeño: la referencia de su suelo. */
export const BADGE_BASE = 6.5

/**
 * Cuánto hay que agrandar un texto del mapa para que no baje de `minPx`.
 *
 * Devuelve el multiplicador que se publica como variable CSS y consumen los
 * `font-size` del SVG. Nunca encoge: por encima del suelo devuelve 1 y los
 * tamaños quedan exactamente como estaban, que es lo que pasa en una pantalla
 * ancha sin zoom. Como el mismo factor multiplica a todos los textos de su
 * familia, la jerarquía de tamaños entre ellos se mantiene.
 *
 * Sin medida del contenedor (primer render, SVG oculto) devuelve 1 en vez de
 * inventarse una escala: el `ResizeObserver` vuelve a llamar en cuanto la hay.
 */
export function factorTexto(anchoPx: number, viewW: number, minPx: number, basePx: number): number {
  if (!(anchoPx > 0) || !(viewW > 0)) return 1
  return Math.max(1, minPx / (basePx * (anchoPx / viewW)))
}

/** Tamaño nominal de la segunda línea de un rótulo. */
export const SUB_BASE = 10.5
/** Separación entre las dos líneas de un rótulo, en unidades del viewBox. */
export const SEP_ROTULO = 15

/**
 * Desplazamiento vertical de cada línea de un rótulo de nodo (#2495).
 *
 * Va en `em` y no en unidades fijas por dos razones distintas:
 *
 * - La separación entre las líneas tiene que crecer con la fuente. Con un
 *   hueco fijo, el suelo de texto (#2490) subía la segunda línea encima de la
 *   primera: medido a 1024 px, los pares de textos solapados pasaban de 2 a 13.
 * - El despeje sobre el nodo también. Con 14 unidades fijas los solapes caían
 *   a 0 en 1920, 1366 y 1280, pero a 1024, con el factor en 1,34, quedaba uno
 *   vivo porque el rótulo crece hacia abajo, contra el nodo.
 *
 * Cada `em` se resuelve contra el tamaño de SU línea, por eso los divisores
 * son distintos. Y en `dy`, que es un atributo, y no en un `transform` de
 * CSS: la exportación a SVG/PNG copia una lista cerrada de propiedades
 * calculadas que no lo incluye, y el fichero habría salido descuadrado.
 */
export function dyRotulo(despeje: number): { titulo: string; sub: string } {
  return {
    titulo: `${(-despeje / LABEL_BASE).toFixed(4)}em`,
    sub: `${((SEP_ROTULO - despeje) / SUB_BASE).toFixed(4)}em`,
  }
}

/**
 * ¿Se dibujan los distintivos de esquina (`LLDP`, `+N`) a esta escala? (#2500)
 *
 * No se agrandan como los rótulos: su píldora es un `rect` de tamaño fijo y
 * el texto se le salía por los cuatro lados en cuanto el suelo lo estiraba
 * (a 1024 px el texto pedía 11,6 unidades en una píldora de 10). Si para que
 * se lea hiciera falta agrandarlo, es que a esta escala ya no se lee, así que
 * se quita. No se pierde nada: el `+N` repite lo que dice el subtítulo del
 * host ("· 10 CT") y el `LLDP` está también en la etiqueta del enlace.
 *
 * Sin medida del contenedor se dibujan: no se esconde lo que no se ha podido
 * medir.
 */
export function distintivosVisibles(anchoPx: number, viewW: number): boolean {
  return factorTexto(anchoPx, viewW, MIN_BADGE_PX, BADGE_BASE) === 1
}

/**
 * Encaja una vista en los límites de zoom y paneo.
 *
 * `maxW` sube el tope de alejamiento cuando el contenido dibujado no cabe en
 * el tope por defecto. El mapa lo pasa con el ancho de su propia caja medida:
 * alejarse más allá de lo que hay dibujado no sirve de nada, pero alejarse
 * hasta verlo todo es justamente lo que se espera del botón de ajustar.
 */
export function clampView(v: Box, maxW: number = MAX_W): Box {
  const w = clamp(v.w, MIN_W, Math.max(MAX_W, maxW))
  const h = w * (VB_H / VB_W)
  // Los topes de paneo se ensanchan con la vista: una vista más grande que el
  // lienzo (la que encaja el contenido, #2469) no cabía dentro de los topes
  // fijos y el clamp la desplazaba, recortando justo lo que venía a enseñar.
  const extraW = Math.max(0, w - VB_W)
  const extraH = Math.max(0, h - VB_H)
  return {
    w,
    h,
    x: clamp(v.x, -VB_W / 2 - extraW, VB_W * 1.5 - w + extraW),
    y: clamp(v.y, -VB_H / 2 - extraH, VB_H * 1.5 - h + extraH),
  }
}

/**
 * Encaja una caja de contenido medida en una vista que la contenga entera (#2469).
 *
 * El layout coloca nodos fuera de `CANVAS`: medido sobre los datos de la demo,
 * dos chips de cliente caen en x 1012..1051 y el nodo de Internet asoma por
 * encima de y=0, así que la vista por defecto (y el fichero exportado, que
 * declaraba "lienzo completo") recortaban nodos que existen. Las posiciones
 * salen de fórmulas desde el centro (anillos, abanicos de hub, fila de peers),
 * de modo que el desborde es por construcción y no un caso raro de la demo.
 *
 * En pantalla el lienzo declarado actúa de SUELO (`suelo: true`): una flota que
 * cabe conserva exactamente el encuadre de siempre y la vista solo se aleja
 * cuando hay algo fuera. Un fichero exportado no quiere ese suelo: es una foto
 * del mapa y la franja vacía del lienzo solo añade peso y margen muerto.
 * `null` (sin medida posible) devuelve el lienzo tal cual.
 */
export function fitView(content: Box | null, { pad = FIT_PAD, suelo = true }: { pad?: number; suelo?: boolean } = {}): Box {
  if (!content || !(content.w > 0) || !(content.h > 0)) return { ...CANVAS }
  const haciaFuera = (v: number) => Math.ceil(v / FIT_GRID) * FIT_GRID
  const haciaDentro = (v: number) => Math.floor(v / FIT_GRID) * FIT_GRID
  const min = (a: number, b: number) => (suelo ? Math.min(a, b) : b)
  const max = (a: number, b: number) => (suelo ? Math.max(a, b) : b)

  let x = min(CANVAS.x, haciaDentro(content.x - pad))
  let y = min(CANVAS.y, haciaDentro(content.y - pad))
  let w = max(CANVAS.x + CANVAS.w, haciaFuera(content.x + content.w + pad)) - x
  const h = max(CANVAS.y + CANVAS.h, haciaFuera(content.y + content.h + pad)) - y

  // La vista mantiene la proporción del lienzo (clampView la recalcula igual):
  // se agranda el lado corto y se centra, nunca se recorta el largo.
  const ratio = CANVAS.h / CANVAS.w
  if (h > w * ratio) {
    const ancho = h / ratio // manda el alto: se ensancha a los dos lados
    x -= (ancho - w) / 2
    w = ancho
  } else {
    y -= (w * ratio - h) / 2 // manda el ancho: el sobrante vertical se reparte
  }
  // Se redondea hacia fuera (origen abajo, tamaño arriba) para que la caja
  // devuelta siga conteniendo el contenido después de redondear, y el alto se
  // deriva del ancho igual que hace clampView, de modo que la vista encajada
  // sea punto fijo del clamp y no se mueva sola al aplicarla.
  const wFinal = Math.ceil(w)
  return { x: Math.floor(x), y: Math.floor(y), w: wFinal, h: wFinal * ratio }
}

// ---------------------------------------------------------------------------
// Tipos
// ---------------------------------------------------------------------------

export interface RouterNode {
  kind: 'router'
  id: string
  router: Router
  x: number
  y: number
  /** radio del círculo interior */
  r: number
  label: { x: number; y: number; anchor: 'start' | 'middle' | 'end' }
  /** #2269: color del sitio (ausente si la unidad no tiene sitio). */
  siteColor?: string
}

export interface PeerNode {
  kind: 'peer'
  id: string // `peer-${peer.id}`
  peer: WGPeer
  x: number
  y: number
}

/** Chip de un dispositivo cliente (wifi o cableado). */
export interface ChipNode {
  kind: 'chip'
  id: string // device id
  device: Device
  x: number
  y: number
  /** lado del chip en px (26 cable, 24/22 wifi según anillo) */
  size: number
  wired: boolean
  band: Band
  weak: boolean
  /** hub del que cuelga: router id | distnode id | device id (host/switch) */
  hubId: string
  /** CT/VM anidado bajo un hipervisor (grid, sin enlace propio al router) */
  isCt: boolean
  /** CT sintetizado del censo de un facet (huésped empujado, no cliente
   * de red): sin banda, sin IP; el estado del push manda en el color. */
  isWorkload?: boolean
  /** 'warn' = el censo reporta el workload caído (no running/Up/ok) */
  workloadState?: 'ok' | 'warn'
  /** estado crudo del censo (p. ej. "stopped"), para el tooltip */
  workloadRaw?: string
  /** #1757: VLAN del puerto del cliente cableado (bridge VLAN filtering).
   *  Ausente si la unidad no publica VLANs o el puerto no aparece. */
  vlan?: { id: number; name?: string; pvid: boolean }
}

/** Vista de un DistributionNode kind=inferred (círculo dashed, sin IP). */
export interface DistNodeView {
  kind: 'dist'
  id: string
  node: DistributionNode
  x: number
  y: number
  r: number
}

export type TopoLinkKind = 'wan' | 'wan-peer' | 'uplink' | 'wired' | 'dist' | 'wg'

export interface TopoLink {
  id: string
  kind: TopoLinkKind
  d: string
  /** uplink inalámbrico (backhaul wifi): dashed ámbar */
  wifi?: boolean
  /** #2269: enlace entre unidades de sitios distintos (trazo discontinuo) */
  interSite?: boolean
  /** #2439: la unidad remota no cuelga de un cable, está al otro extremo de un
   *  túnel WireGuard. Lo resuelve el servidor (`WGPeer.siteRouterId`) casando
   *  las redes del peer con la LAN de cada unidad. Sin esto el enlace se
   *  etiquetaba "Cable 1G", que para un sitio a 400 km es sencillamente falso. */
  tunnel?: boolean
  /** #2343: WAN de respaldo que no lleva el tráfico (trazo discontinuo) */
  wanInactive?: boolean
  /** posición de la etiqueta del enlace (sin etiqueta si label='') */
  lx: number
  ly: number
  /**
   * #2472: hacia dónde CRECE el texto desde (lx, ly). Las etiquetas de los
   * uplinks salían todas ancladas por la izquierda, así que las de los
   * enlaces que bajan hacia la izquierda se metían encima de su vecina: con
   * cuatro unidades eran 7 px y pasaba desapercibido, con la quinta son 66 y
   * el texto queda ilegible en la portada. Anclando cada una al lado por el
   * que se aleja del padre, el texto crece hacia fuera del abanico.
   */
  lanchor?: 'start' | 'end'
  label: string
  /** #2343: clave i18n de la etiqueta cuando se traduce (p. ej. WAN de respaldo) */
  labelKey?: string
  labelVars?: Record<string, string | number>
  width: number
  /** nº de paquetes animados simultáneos (∝ Mbps; guardrail global ≤60) */
  packets: number
  /** duración del viaje del paquete (s); menor = más tráfico */
  packetDur: number
  from: string
  to: string
}

export interface BackhaulRow {
  id: string // coincide con TopoLink.id
  a: string
  b: string
  /** clave i18n de `b` cuando el nombre del extremo B se traduce (p. ej. "Switch inferido · lan3") */
  bKey?: string
  bVars?: Record<string, string | number>
  kind: TopoLinkKind
  type: string
  speed: string
  /** Latencia del extremo destino en ms, formateada (#1384); "—" sin dato. */
  ping: string
  signal: string
  tone: 'ok' | 'warn' | 'tunnel' | 'danger'
  statusLabel: string
  note?: string
  spark: number[]
  sparkColor: string
}

export interface TopologyInput {
  routers: Router[]
  devices: Device[]
  wan: WanInfo
  wireguard: WireGuardStats
  distributionNodes?: DistributionNode[]
  /**
   * Semántica de topología precalculada server-side (SPEC-65 D65-3/D65-9 B2):
   * anillos (miembros y orden), enlaces (from/to/kind) y "+N" de peers
   * ocultos. La GEOMETRÍA (coordenadas, radios, paths) sigue 100% aquí.
   * Ausente (servidor viejo o demo local) → cálculo local exacto de siempre.
   */
  topology?: TopoSemantics
  /** Versión del view-model (SPEC-65 D65-4): la semántica aplica si vm >= 1. */
  vm?: number
  /**
   * #2347: en el mapa, los peers WireGuard sin handshake reciente se ocultan
   * por defecto (igual que la tarjeta del router). El toggle del mapa los
   * vuelve a pintar; el contador de la leyenda sigue dando el total real.
   */
  hideDisconnectedPeers?: boolean
  /**
   * Posiciones fijadas por el usuario ("lock layout", issue #656): chipId →
   * {x,y}. Si se pasan, se aplican sobre las calculadas por el layout para
   * los chips que existan, ANTES de generar los enlaces (así los cables
   * conectan con la posición real). Los chips sin posición guardada (p. ej.
   * dispositivos nuevos) conservan su posición automática.
   */
  seedPositions?: Record<string, { x: number; y: number; ts?: number }>
  /**
   * #2438: sitios que el usuario ha quitado del mapa. Agrupar no era filtrar:
   * medido sobre el modelo, con tres sitios y veinte clientes por unidad la
   * vista encajada obliga a una escala de 0.20, a la que no se lee una
   * etiqueta. Quitar un sitio de la fila es lo único que la recupera (colapsar
   * solo sus clientes la deja en 0.41, porque el ancho lo marca el número de
   * sitios y no su contenido).
   *
   * El sitio del gateway no se puede ocultar y se ignora si llega aquí: es la
   * raíz del dibujo, y un mapa sin ella no tiene de qué colgar el resto.
   */
  hiddenSites?: string[]
}

/** Chip "+N" de un anillo desbordado (posición ya calculada, geometría local).
 *  `devices` = clientes ocultos del anillo (los que el "+N" resume), para que
 *  el chip sea interactivo y los liste (issue #117). */
export interface RingOverflowChip {
  routerId: string
  count: number
  devices: Device[]
  x: number
  y: number
}

/** #2438: un sitio remoto ya colocado, con su raíz y sus unidades. */
export interface SiteGroup {
  /** Etiqueta de sitio tal cual la escribió el usuario. */
  site: string
  root: RouterNode
  units: RouterNode[]
  /** Todas (raíz incluida), para medir el recinto del grupo. */
  nodes: RouterNode[]
  /**
   * Recinto que encierra el sitio con sus clientes. El mapa lo dibuja para que
   * "esto está en otro sitio" se vea sin leer nombres de equipo, que es como
   * había que averiguarlo hasta ahora.
   */
  bbox: { x: number; y: number; w: number; h: number }
}

export interface TopologyModel {
  gatewayNode: RouterNode | null
  apNodes: RouterNode[]
  /** Switches gestionados de la flota (roleBadge SW). Sin tope: el reparto es
   *  un abanico calculado sobre el total, así que el cuarto switch también
   *  recibe sitio propio (#1279, medido en #2457). */
  switchNodes: RouterNode[]
  /**
   * #2438: una flota repartida entre dos sitios. Cada grupo es un sitio que no
   * es el del gateway: su raíz (por donde entra, al otro extremo del túnel) y
   * las unidades que cuelgan de ella. Van agrupados y no sueltos en `apNodes`
   * porque el mapa tiene que poder rotular el sitio y porque sus unidades no
   * cuelgan de la LAN de aquí.
   */
  siteGroups: SiteGroup[]
  /**
   * #2438: nombres de todos los sitios remotos de la flota, estén dibujados o
   * no, ordenados. La interfaz construye con esto el control de filtrado; sin
   * los ocultos no habría forma de volver a enseñar uno.
   */
  remoteSiteNames: string[]
  /** Los que ahora mismo están fuera del dibujo, ya saneados: sin el sitio del
   *  gateway y sin nombres de sedes que ya no existen. */
  hiddenSiteNames: string[]
  routerNodes: RouterNode[]
  internetNode: { id: 'internet'; x: number; y: number }
  /** #2440: el módem de la flota (roleBadge "modem"), nodo real en el camino
   *  de salida, entre Internet y el gateway. Null cuando la salida es una
   *  nube anónima (la mayoría de instalaciones). */
  modemNode: RouterNode | null
  /**
   * Peers WireGuard visibles como hoja: los configurados (issue #1440) menos
   * los túneles de sitio, que #2439 dibuja como la arista entre las dos
   * unidades. Activos primero y caídos después, atenuados y sin túnel: un peer
   * sin handshake reciente sigue en el mapa para que una caída site-to-site no
   * sea invisible.
   */
  peerNodes: PeerNode[]
  /** Peers configurados que exceden las coordenadas canónicas (chip "+N") */
  hiddenPeers: WGPeer[]
  /**
   * #2439: peer que está al otro extremo del túnel de cada unidad, por id de
   * router. El mapa lo usa para enseñar el estado del túnel (handshake, tráfico,
   * IP de wg0) en la unidad remota, que es el nodo que lo representa desde que
   * el peer dejó de dibujarse como hoja.
   */
  tunnelPeerByRouter: Map<string, WGPeer>
  chips: ChipNode[]
  distNodes: DistNodeView[]
  /** CTs/VMs anidados por host hipervisor (hostId → chips en grid) */
  ctsByHost: Map<string, ChipNode[]>
  /** nº de CTs por host (badge +N) */
  ctCountByHost: Map<string, number>
  /** origen del hipervisor por hostId ("" = L2; "proxmox" = API PVE, #561) */
  hypervisorSourceByHost: Map<string, string>
  /**
   * Hosts hipervisor conocidos (hostId), tengan o no invitados (#1446). Un
   * nodo PVE sin CTs/VMs sigue siendo un hipervisor: el mapa lo pinta como tal
   * en vez de degradarlo a cliente cableado.
   */
  hypervisorHosts: Set<string>
  /** radios de los anillos wifi realmente usados por router (guías punteadas) */
  ringRadii: Map<string, number[]>
  /**
   * Chips "+N" por anillo desbordado (SPEC-65 D65-3 hiddenPeers, solo con
   * semántica server-side): clientes del anillo que exceden el aforo visible.
   */
  ringOverflowChips: RingOverflowChip[]
  links: TopoLink[]
  totalPackets: number
  activeLinkCount: number
  backhauls: BackhaulRow[]
  /** Peers con túnel levantado (handshake reciente). NO cuenta los caídos. */
  activePeerCount: number
  /** Peers WireGuard configurados en total (activos + caídos), #1440. */
  totalPeerCount: number
  wan: WanInfo
  relatedTo: (nodeId: string) => { nodes: Set<string>; links: Set<string> }
}

// ---------------------------------------------------------------------------
// Colores (hex para SVG; alineados con design.md §3)
// ---------------------------------------------------------------------------

export const COLOR = {
  accent: '#22D3EE',
  tunnel: '#A78BFA',
  ok: '#34D399',
  warn: '#FBBF24',
  danger: '#F87171',
  info: '#60A5FA',
} as const

/**
 * Paleta de bandas wifi (issue #986): una FAMILIA de color distinta por banda
 * para que se diferencien de un vistazo en tema claro y oscuro (antes 2.4 GHz
 * azul #60A5FA y 5 GHz cian #22D3EE eran dos azules casi iguales, y 6 GHz
 * caía al verde por defecto, igual que el cable).
 *   - 2.4 GHz: naranja (cálido; la banda legacy/lenta)
 *   - 5 GHz:   cian (familia del acento de la app; la banda principal)
 *   - 6 GHz:   fucsia (la banda más nueva; alejada del violeta de túneles WG)
 *   - 60 GHz:  pizarra (WiGig, prácticamente inexistente en este ámbito)
 * Reservados y por eso NO usados aquí: ámbar (señal débil y uplinks wifi),
 * violeta (túneles WG) y verde (cable/estado ok). Mismo hex en ambos temas:
 * nivel 500 de Tailwind, con saturación suficiente sobre el canvas claro
 * (#F3F5F9) y el oscuro (#070B12).
 */
export const BAND_HEX = {
  '2.4 GHz': '#F97316', // orange-500
  '5 GHz': '#06B6D4', // cyan-500
  '6 GHz': '#D946EF', // fuchsia-500
  '60 GHz': '#94A3B8', // slate-400
} as const

/**
 * #2269: color estable por sitio para pintar el anillo de cada unidad en la
 * topología. Usa SOLO la paleta del design system (COLOR), sin colores sueltos
 * nuevos, y evita ámbar (estado warn/uplink wifi) y rojo (offline) para no
 * confundir el estado con el sitio. Determinista por nombre de sitio.
 */
export const SITE_COLORS = [COLOR.accent, COLOR.tunnel, COLOR.info, COLOR.ok] as const

export function siteColor(site: string | undefined): string | undefined {
  const s = (site ?? '').trim()
  if (s === '') return undefined
  let h = 0
  for (let i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) | 0
  return SITE_COLORS[Math.abs(h) % SITE_COLORS.length]
}

export function bandColor(band: Band, weak: boolean): string {
  if (weak) return COLOR.warn
  return BAND_HEX[band as keyof typeof BAND_HEX] ?? COLOR.ok
}

/**
 * Clases Tailwind del badge de banda en DOM (panel usteer). Misma paleta que
 * BAND_HEX: clases literales (el JIT no ve clases dinámicas), mantener en sync.
 */
export function bandBadgeClass(band: string): string {
  switch (band) {
    case '2.4 GHz':
      return 'bg-[#F97316]/10 text-[#F97316]'
    case '5 GHz':
      return 'bg-[#06B6D4]/10 text-[#06B6D4]'
    case '6 GHz':
      return 'bg-[#D946EF]/10 text-[#D946EF]'
    default:
      return 'bg-info/10 text-info'
  }
}

/**
 * Detección de banda 6 GHz en la red (issue #991). El frontend no recibe un
 * flag de capacidad hardware por router, así que la fuente de verdad es:
 *   - algún router reporta clientes online en 6 GHz (Router.bandSplit.band6 > 0,
 *     issue #645; misma fuente que el contador `clients`), O
 *   - algún cliente figura con banda '6 GHz' (Device.band).
 * Limitación conocida: una red con radio 6G pero sin clientes asociados aún
 * no se detecta (no hay señal de hardware en los tipos). Cuando la red no
 * tiene 6 GHz, la UI no la menciona (filtro Conexión de Clientes, leyenda de
 * topología); BAND_HEX conserva la entrada por si la banda aparece.
 */
export function networkHasBand6(
  routers: ReadonlyArray<Pick<Router, 'bandSplit'>>,
  devices: ReadonlyArray<Pick<Device, 'band'>>,
): boolean {
  return routers.some((r) => (r.bandSplit?.band6 ?? 0) > 0) || devices.some((d) => d.band === '6 GHz')
}

export function statusColor(status: Router['status']): string {
  if (status === 'warn') return COLOR.warn
  if (status === 'offline') return COLOR.danger
  return COLOR.ok
}

/** Color del enlace según tipo (verde = cable físico; ámbar = uplink wifi). */
export function linkColor(link: Pick<TopoLink, 'kind' | 'wifi'>): string {
  if (link.kind === 'wg') return COLOR.tunnel
  if (link.kind === 'uplink' && link.wifi) return COLOR.warn
  return COLOR.ok
}

// ---------------------------------------------------------------------------
// Coordenadas canónicas del lienzo (mockup v5: QA de colisiones hecha)
// ---------------------------------------------------------------------------

const GATEWAY_COORD = { x: 500, y: 250, r: 40, label: { x: 446, y: 312, anchor: 'end' as const } }
const AP_RADIUS = 32
const AP_ARC_CENTER = 90
const AP_ARC_HALF = 70
const AP_BASE_Y = 545

function apCoords(n: number, total: number): { x: number; y: number; r: number; label: { x: number; y: number; anchor: 'end' | 'start' | 'middle' } } {
  let angle: number
  if (total === 1) {
    angle = AP_ARC_CENTER
  } else {
    angle = AP_ARC_CENTER - AP_ARC_HALF + (2 * AP_ARC_HALF * n) / (total - 1)
  }
  const x = Math.round(GATEWAY_COORD.x + 280 * Math.cos(rad(angle)))
  const y = Math.round(AP_BASE_Y + 25 * Math.sin(rad(angle - AP_ARC_CENTER)))
  return {
    x, y, r: AP_RADIUS,
    // #692: label DEBAJO del nodo (anchor middle). A los lados chocaba con el
    // abanico cableado (150-210°, oeste) en los APs de la izquierda y con los
    // chips wifi; el modelo ya excluye el ángulo del label al repartir los
    // chips wifi, así que colocándolo abajo ese sector queda libre solo.
    label: { x, y: y + AP_RADIUS + 20, anchor: 'middle' as const },
  }
}
/**
 * #2438: una unidad de OTRO sitio no cuelga de la LAN del gateway, así que no
 * puede ir en su arco de APs. Allí se leía como un AP más, a 280 px de un
 * gateway del que está a kilómetros, y sus clientes se mezclaban con los del AP
 * vecino: justo la pregunta que un mapa por sitios existe para contestar (qué
 * se quedó sin red cuando cayó el túnel) quedaba sin respuesta.
 *
 * Los sitios remotos van en una fila POR DEBAJO del sitio principal, ordenados
 * por nombre para que el dibujo no baile entre recargas. Caben ahí porque desde
 * #2469 la vista se ajusta al contenido medido: antes, salirse del lienzo de
 * 1000x850 era recortar nodos, y por eso una segunda raíz parecía cara.
 */
const SITE_BASE_Y = AP_BASE_Y + 330
const SITE_RADIUS = 36
/** Hueco mínimo entre los recintos de dos sitios contiguos. */
const SITE_GAP = 70
/** Lo que ocupan los clientes alrededor de una unidad, con sus anillos. */
const SITE_CLIENT_R = 150
/** Arco propio de cada sitio remoto, por debajo de su raíz. */
const SITE_AP_RADIUS = 200
const SITE_AP_ARC_HALF = 58

/**
 * Posiciones de los sitios remotos, centradas bajo el gateway pero SALTÁNDOSE
 * su vertical: ahí cae el AP central del arco local, y medido en el mapa de la
 * demo el túnel bajaba por esa línea y pasaba justo por encima de él, que se
 * lee como "para llegar al otro sitio se pasa por este AP". Con un número impar
 * de sitios la fila se descentra medio paso; con uno par ya no hace falta.
 */
function siteSlots(total: number): number[] {
  const medio = (total - 1) / 2
  const sesgo = total % 2 === 1 ? 0.5 : 0
  return Array.from({ length: total }, (_, k) => k - medio + sesgo)
}

/**
 * Lo ancho que va a salir un sitio, antes de colocarlo. Medido sobre los datos:
 * con un paso fijo entre sitios, dos de tres APs y nueve clientes cada uno se
 * pisaban el recinto (x 130..573 contra 442..1035), y un recinto que se come
 * medio sitio vecino deja de contestar la pregunta por la que existe. El ancho
 * no puede salir de la caja ya medida porque los clientes se colocan a partir
 * de la posición de su unidad, que es justo lo que estamos decidiendo aquí.
 */
function siteWidth(aps: number, maxClients: number): number {
  const extremo = aps > 1 ? SITE_AP_RADIUS * Math.sin(rad(SITE_AP_ARC_HALF)) : 0
  // Un aforo grande saca anillos extra; crecen hacia fuera, así que suman.
  const anillosExtra = Math.max(0, Math.ceil((maxClients - 16) / 8)) * 28
  return 2 * (extremo + SITE_CLIENT_R + anillosExtra)
}

function siteRootCoord(k: number, total: number, step: number) {
  const x = Math.round(GATEWAY_COORD.x + siteSlots(total)[k]! * step)
  return {
    x,
    y: SITE_BASE_Y,
    r: SITE_RADIUS,
    label: { x, y: SITE_BASE_Y + SITE_RADIUS + 20, anchor: 'middle' as const },
  }
}

function siteApCoord(n: number, total: number, root: { x: number; y: number }) {
  const angle = total === 1 ? AP_ARC_CENTER : AP_ARC_CENTER - SITE_AP_ARC_HALF + (2 * SITE_AP_ARC_HALF * n) / (total - 1)
  const x = Math.round(root.x + SITE_AP_RADIUS * Math.cos(rad(angle)))
  const y = Math.round(root.y + SITE_AP_RADIUS * Math.sin(rad(angle)))
  return { x, y, r: AP_RADIUS, label: { x, y: y + AP_RADIUS + 20, anchor: 'middle' as const } }
}

const INTERNET_COORD = { x: 500, y: 26 }
const PEER_COORDS = [
  { x: 265, y: 26 },
  { x: 735, y: 26 },
  { x: 140, y: 26 },
  { x: 860, y: 26 },
]
/** Duración del paquete animado por peer en los túneles WG. Las curvas se
 *  calculan SIEMPRE dinámicas (peer → posición real de Internet): las
 *  estáticas canónicas quedaban desancladas cuando el layout cambia (#677). */
const WG_DURS = [3, 3.4]
/** Anillos wifi: radios ajustados para caber muchos chips (el resolver de
 *  colisiones mantiene 0 solapes). Suma de caps = topoGatewayRingCap (60) /
 *  topoAPRingCap (40) del server — deben coincidir para que GW_RING_VISIBLE
 *  no corte antes de tiempo. */
const GATEWAY_RINGS = [
  { r: 84, cap: 8 },
  { r: 116, cap: 14 },
  { r: 148, cap: 18 },
  { r: 180, cap: 20 },
]
const AP_RINGS = [
  { r: 78, cap: 8 },
  { r: 112, cap: 14 },
  { r: 148, cap: 18 },
]
/** Abanicos cableados: gateway tiene sector este (switch inferido) y oeste */
const GW_EAST_FAN: [number, number] = [336, 24] // wrap (a1 < a0)
const GW_WEST_FAN: [number, number] = [150, 210]
const AP_WIRED_FAN: [number, number] = [150, 210]
const DIST_FAN_RADIUS = 112
/** distnodes: hasta DIST_FAN_MAX hijos en abanico de 136°; con más, el arco
 *  de radio fijo los amontona (issue #5 bug 2: 8 bocas tras un switch en el
 *  mismo puerto) → anillos concéntricos alrededor del círculo dashed. */
const DIST_FAN_MAX = 5
const DIST_RINGS = [
  { r: 66, cap: 8 },
  { r: 110, cap: 14 },
]
const HUB_FAN_RADIUS = 96
/** device-hubs (switch gestionado): con más de HUB_FAN_MAX hijos, el abanico
 *  fijo de 90° a r=HUB_FAN_RADIUS los apiña (muchos puertos en el mismo
 *  switch) → anillos concéntricos, igual que los distnodes. */
const HUB_FAN_MAX = 8
const HUB_RINGS = [
  { r: 58, cap: 6 },
  { r: 94, cap: 12 },
]
const ROUTER_FAN_RADIUS = 176
/** Hosts hipervisores del gateway: lejos (su grid de CTs necesita espacio) */
const HYPERVISOR_FAN_RADIUS = 244
/** Host hipervisor de un switch/AP (no-gateway): radio desde su switch/AP.
 *  > ROUTER_FAN_RADIUS para quedar fuera del abanico de cableados directos;
 *  el resolver de colisiones lo acomoda si algún vecino está demasiado cerca. */
const HUB_HOST_RADIUS = 224
/** Grid de CTs bajo el host hipervisor */
const CT_COLS = 5
const CT_DX = 46
const CT_DY = 44
const CT_OFFSET_Y = 64
/** Grid de cableados directos del gateway (a partir de N, el abanico oeste
 *  de 60° los apiña: se pasa a filas×columnas al oeste, decisión 2-Ago-2026) */
const GW_GRID_MIN = 6
const GW_GRID_ROWS = 4
const GW_GRID_DX = 56
const GW_GRID_DY = 50
const GW_GRID_R0 = 160

// ---------------------------------------------------------------------------
// Utilidades de ángulos y layout (portadas del mockup aprobado)
// ---------------------------------------------------------------------------

const rad = (d: number) => (d * Math.PI) / 180
const norm = (a: number) => ((a % 360) + 360) % 360
const angleTo = (x: number, y: number, tx: number, ty: number) => norm((Math.atan2(ty - y, tx - x) * 180) / Math.PI)
const pos = (cx: number, cy: number, degA: number, r: number) => ({
  x: Math.round((cx + r * Math.cos(rad(degA))) * 10) / 10,
  y: Math.round((cy + r * Math.sin(rad(degA))) * 10) / 10,
})

/** Arco [±half] alrededor de `center`, como hasta 2 intervalos sin wrap. */
function arcAround(center: number, half: number): [number, number][] {
  const s = norm(center - half)
  const e = norm(center + half)
  return s <= e ? [[s, e]] : [[s, 360], [0, e]]
}

/** Hueco angular más grande cuya posición a `radius` de `origin` quede DENTRO
 *  del viewport (margen `m`). Si el hueco más grande apunta fuera del lienzo
 *  (p. ej. un switch en la esquina), se prueba el siguiente. Portable. */
function widestGapCenterInView(
  origin: { x: number; y: number },
  points: { x: number; y: number }[],
  radius: number,
  m = 30,
): number {
  if (points.length === 0) return 0
  const angles = points.map((p) => angleTo(origin.x, origin.y, p.x, p.y)).sort((a, b) => a - b)
  const gaps: { start: number; gap: number }[] = []
  for (let i = 0; i < angles.length; i++) {
    const start = angles[i]!
    const next = angles[(i + 1) % angles.length]! + (i === angles.length - 1 ? 360 : 0)
    gaps.push({ start, gap: next - start })
  }
  gaps.sort((a, b) => b.gap - a.gap)
  const inView = (a: number) => {
    const p = pos(origin.x, origin.y, a, radius)
    return p.x >= m && p.x <= VB_W - m && p.y >= m && p.y <= VB_H - m
  }
  const fallback = gaps[0] ? norm(gaps[0].start + gaps[0].gap / 2) : 0
  for (const g of gaps) {
    const center = norm(g.start + g.gap / 2)
    if (inView(center)) return center
  }
  // ningún hueco está dentro: probar ángulos cardinales, y si nada, el primero
  for (const a of [90, 180, 270, 0, 135, 225]) {
    if (inView(a)) return a
  }
  return fallback
}

/** Hueco angular más grande entre `points` cuya posición a `radius` del origen
 *  caiga DENTRO de uno de los arcos permitidos `allowed` y del viewport.
 *  El host hipervisor de un AP/switch usa esta variante: el cable que sale del
 *  AP hacia el host no debe cruzar sus clientes wifi, así que el host se
 *  restringe a los arcos que el AP ya excluye del wifi (hacia el gateway y el
 *  fan cableado). Si ningún hueco cae en un arco permitido, se prueba el centro
 *  de cada arco y, en última instancia, el hueco más grande (issue #141). */
function widestGapCenterInArcs(
  origin: { x: number; y: number },
  points: { x: number; y: number }[],
  radius: number,
  allowed: [number, number][],
  m = 30,
): number {
  if (points.length === 0) return 0
  const angles = points.map((p) => angleTo(origin.x, origin.y, p.x, p.y)).sort((a, b) => a - b)
  const gaps: { start: number; gap: number }[] = []
  for (let i = 0; i < angles.length; i++) {
    const start = angles[i]!
    const next = angles[(i + 1) % angles.length]! + (i === angles.length - 1 ? 360 : 0)
    gaps.push({ start, gap: next - start })
  }
  gaps.sort((a, b) => b.gap - a.gap)
  const inView = (a: number) => {
    const p = pos(origin.x, origin.y, a, radius)
    return p.x >= m && p.x <= VB_W - m && p.y >= m && p.y <= VB_H - m
  }
  const inAllowed = (a: number) =>
    allowed.some(([s, e]) => {
      const a2 = norm(a)
      return s <= e ? a2 >= s && a2 <= e : a2 >= s || a2 <= e
    })
  for (const g of gaps) {
    const center = norm(g.start + g.gap / 2)
    if (inAllowed(center) && inView(center)) return center
  }
  for (const [s, e] of allowed) {
    const span = e >= s ? e - s : e + 360 - s
    const center = norm(s + span / 2)
    if (inView(center)) return center
  }
  for (const a of [90, 180, 270, 0, 135, 225]) {
    if (inAllowed(a) && inView(a)) return a
  }
  return gaps[0] ? norm(gaps[0].start + gaps[0].gap / 2) : 0
}

/** arcos libres = [0,360) menos exclusiones (intervalos sin wrap) */
function freeArcs(excludes: [number, number][]): [number, number][] {
  const ex = excludes
    .map(([s, e]): [number, number] => [Math.max(0, s), Math.min(360, e)])
    .filter(([s, e]) => e > s)
    .sort((a, b) => a[0] - b[0])
  const free: [number, number][] = []
  let cur = 0
  for (const [s, e] of ex) {
    if (s > cur) free.push([cur, s])
    cur = Math.max(cur, e)
  }
  if (cur < 360) free.push([cur, 360])
  return free
}

/** reparte items en anillos concéntricos evitando arcos prohibidos */
const CHIP_GAP = 6
function ringLayoutCount<T extends { x: number; y: number; size?: number }>(
  items: T[],
  node: { x: number; y: number },
  rings: { r: number; cap: number }[],
  excludes: [number, number][],
): number {
  const free = freeArcs(excludes)
  const totalFree = free.reduce((a, [s, e]) => a + (e - s), 0)
  if (totalFree <= 0) return 0
  // #1416: unidad pegada al borde izquierdo → rellenar primero los arcos que
  // apuntan hacia DENTRO (el lado con más sitio). #1791: en el borde derecho
  // el abanico va hacia FUERA, a la derecha, para no amontonar los chips
  // sobre los enlaces que llegan desde el centro del diagrama. El hint es el
  // ángulo cardinal de ese lado; los arcos se reordenan por distancia
  // angular de su punto medio al hint (los de su lado primero; orden estable
  // en el resto). Unidades centradas: sin cambio (sideHint null conserva el
  // orden documental 0°→360°).
  const sideHint = node.x < VB_W / 3 ? 0 : node.x > (2 * VB_W) / 3 ? 0 : null
  const arcMid = ([s, e]: [number, number]) => norm(s + (e - s) / 2)
  const angDist = (a: number, b: number) => {
    const d = norm(a - b)
    return Math.min(d, 360 - d)
  }
  const fillArcs = sideHint === null ? free : [...free].sort((x, y) => angDist(arcMid(x), sideHint) - angDist(arcMid(y), sideHint))
  let idx = 0
  for (const ring of rings) {
    if (idx >= items.length) break
    const chipSize = items[idx]?.size ?? 24
    const minArcDeg = ((chipSize + CHIP_GAP) * 180) / (Math.PI * ring.r)
    let ringPlaced = 0
    for (let ai = 0; ai < fillArcs.length && ringPlaced < ring.cap && idx < items.length; ai++) {
      const [s, e] = fillArcs[ai]!
      const arcLen = e - s
      const maxFit = Math.max(1, Math.floor(arcLen / minArcDeg))
      const remaining = items.length - idx
      const k = Math.min(maxFit, ring.cap - ringPlaced, remaining)
      for (let i = 0; i < k; i++) {
        const a = s + (arcLen * (i + 0.5)) / k
        const p = pos(node.x, node.y, a, ring.r)
        Object.assign(items[idx++]!, p)
        ringPlaced++
      }
    }
  }
  return idx
}

function ringLayout<T extends { x: number; y: number; size?: number }>(
  items: T[],
  node: { x: number; y: number },
  rings: { r: number; cap: number }[],
  excludes: [number, number][],
): void {
  ringLayoutCount(items, node, rings, excludes)
  // Fallback anti (0,0): los que no cupieron se colocan en el primer arco libre
  // del anillo más externo (mejor que quedar apilados en el origen).
  const free = freeArcs(excludes)
  const outer = rings[rings.length - 1]
  const freeArr = free.filter(([s, e]) => e - s > 0)
  if (!outer || freeArr.length === 0) return
  const [s0, e0] = freeArr[0]!
  let placed = 0
  for (const item of items) {
    if (item.x === 0 && item.y === 0) {
      const n = placed
      const a = s0 + ((e0 - s0) * (n + 0.5)) / Math.max(1, items.filter((i) => i.x === 0 && i.y === 0).length)
      Object.assign(item, pos(node.x, node.y, a, outer.r))
      placed++
    }
  }
}

/** abanico de items en un arco (soporta wrap: a1 < a0) */
function fanLayout<T extends { x: number; y: number }>(
  items: T[],
  node: { x: number; y: number },
  r: number,
  a0: number,
  a1: number,
): void {
  if (a1 < a0) a1 += 360
  const n = items.length
  items.forEach((d, i) => {
    const a = a0 + ((a1 - a0) * (n === 1 ? 0.5 : i / (n - 1)))
    Object.assign(d, pos(node.x, node.y, norm(a), r))
  })
}

/** grid de filas × columnas al oeste del gateway (muchas bocas cableadas
 *  directas: el abanico de 60° las apiñaría). Llena por columnas hacia el
 *  oeste; la última columna parcial queda centrada verticalmente. */
function gridLayoutWest<T extends { x: number; y: number }>(items: T[], node: { x: number; y: number }): void {
  items.forEach((d, i) => {
    const col = Math.floor(i / GW_GRID_ROWS)
    const row = i % GW_GRID_ROWS
    const inThisCol = Math.min(GW_GRID_ROWS, items.length - col * GW_GRID_ROWS)
    d.x = node.x - GW_GRID_R0 - col * GW_GRID_DX
    d.y = node.y + (row - (inThisCol - 1) / 2) * GW_GRID_DY
  })
}

/** Resolución de colisiones por empuje iterativo + fuerza centrípeta.
 *  Cada chip tiene opcionalmente un hubId que lo atrae suavemente hacia su
 *  padre. Los nodos fijos (routers, distnodes) no se mueven.
 *  La fuerza centrípeta usa un RADIO OBJETIVO (restDist = la distancia que el
 *  layout inicial le asignó al chip respecto a su hub): atrae si el chip se
 *  ha separado (colisión lo empujó lejos) y empuja si se ha amontonado sobre
 *  el hub. Así los chips "respiran" alrededor de su posición canónica sin
 *  dispersarse ni amontonarse.
 *
 *  NORMA DE SEPARACIÓN (9-Ago-2026): los items fijos (routers, Internet,
 *  distnodes, switches) llevan un `margin` extra además de su radio — un chip
 *  no puede quedar a menos de `r_nodo + r_chip + margin + padding`. Antes solo
 *  evitaba que quedaran DENTRO del radio, así que un chip podía quedar pegado
 *  visualmente al borde de un router (p. ej. el host del switch a 85px del
 *  gateway parecía "pegado"). */
function resolveCollisions(
  items: { x: number; y: number; r: number; fixed?: boolean; margin?: number; hubX?: number; hubY?: number; restDist?: number; id?: string }[],
  iterations = 80,
  padding = 14,
  segments: { x1: number; y1: number; x2: number; y2: number; ownerId?: string }[] = [],
  cableMargin = 6,
): void {
  for (let iter = 0; iter < iterations; iter++) {
    let moved = false
    for (let i = 0; i < items.length; i++) {
      for (let j = i + 1; j < items.length; j++) {
        const a = items[i]!
        const b = items[j]!
        const dx = b.x - a.x
        const dy = b.y - a.y
        const dist = Math.sqrt(dx * dx + dy * dy) || 0.001
        // El margen de un nodo fijo SOLO aplica a chips de OTRO hub (no a los
        // propios de su anillo — si no, empuja todo el anillo del router hacia
        // fuera y el layout se expande). isOwn = el chip no-fijo tiene este
        // nodo como hub (hubX/hubY coinciden con las coords del fijo).
        const ownOfA = (b.hubX !== undefined && b.hubY !== undefined && Math.abs(b.hubX - a.x) < 0.5 && Math.abs(b.hubY - a.y) < 0.5)
        const ownOfB = (a.hubX !== undefined && a.hubY !== undefined && Math.abs(a.hubX - b.x) < 0.5 && Math.abs(a.hubY - b.y) < 0.5)
        const aSpace = a.r + (a.fixed && !ownOfB ? (a.margin ?? 0) : 0)
        const bSpace = b.r + (b.fixed && !ownOfA ? (b.margin ?? 0) : 0)
        const minDist = aSpace + bSpace + padding
        if (dist < minDist) {
          const overlap = (minDist - dist) * 0.45
          const nx = dx / dist
          const ny = dy / dist
          if (!a.fixed) { a.x -= nx * overlap; a.y -= ny * overlap }
          if (!b.fixed) { b.x += nx * overlap; b.y += ny * overlap }
          moved = true
        }
      }
    }
    // repulsión de segmentos (cables ajenos): empuje perpendicular al cable
    for (let i = 0; i < items.length; i++) {
      const it = items[i]!
      if (it.fixed || it.id === undefined) continue
      for (const seg of segments) {
        if (seg.ownerId === it.id) continue // el propio cable no se auto-repele
        const px = it.x, py = it.y
        const d = distToSegment(px, py, seg.x1, seg.y1, seg.x2, seg.y2)
        if (d >= it.r + cableMargin) continue
        const vx = seg.x2 - seg.x1
        const vy = seg.y2 - seg.y1
        const len = Math.hypot(vx, vy) || 1
        const t = clamp(((px - seg.x1) * vx + (py - seg.y1) * vy) / (len * len), 0, 1)
        const projX = seg.x1 + t * vx
        const projY = seg.y1 + t * vy
        const nx = (px - projX) / (d || 0.001)
        const ny = (py - projY) / (d || 0.001)
        const push = (it.r + cableMargin - d) * 0.4
        it.x += nx * push
        it.y += ny * push
        moved = true
      }
    }
    // fuerza centrípeta hacia el radio objetivo: proporcional a la desviación
    for (const item of items) {
      if (item.fixed || item.hubX === undefined || item.restDist === undefined) continue
      const dx = item.hubX! - item.x
      const dy = item.hubY! - item.y
      const dist = Math.sqrt(dx * dx + dy * dy) || 0.001
      const pull = (dist - item.restDist) * 0.04
      if (Math.abs(pull) > 0.02) {
        item.x += (dx / dist) * pull
        item.y += (dy / dist) * pull
        moved = true
      }
    }
    if (!moved) break
  }
}

/** distancia mínima del punto (px,py) al segmento (x1,y1)-(x2,y2) */
function distToSegment(px: number, py: number, x1: number, y1: number, x2: number, y2: number): number {
  const vx = x2 - x1, vy = y2 - y1
  const len2 = vx * vx + vy * vy || 1
  const t = clamp(((px - x1) * vx + (py - y1) * vy) / len2, 0, 1)
  const qx = x1 + t * vx, qy = y1 + t * vy
  return Math.hypot(px - qx, py - qy)
}

/** Exportado porque el mapa topa con los mismos límites que el modelo. */
export function clamp(v: number, lo: number, hi: number): number {
  return v < lo ? lo : v > hi ? hi : v
}

/** flujo de paquetes ∝ tráfico (mockup: umbrales 35/15/2 Mbps, guardrail 60).
 *  `alive`: enlace físico activo sin medición de tráfico (live no mide Mbps
 *  por cliente) → 1 paquete lento para que el cable "respire" (5s). */
function flowFor(mbps: number, alive = false): { packets: number; packetDur: number } {
  const packets = mbps >= 35 ? 3 : mbps >= 15 ? 2 : mbps >= 2 ? 1 : alive ? 1 : 0
  return { packets, packetDur: Math.max(1.6, 5 - mbps / 12) }
}

/**
 * Tag de evidencia real del uplink (#1325). El server manda `evidence` por
 * enlace; el front ya no decide el "· LLDP" por node.router.lldp (heurístico
 * del router), que podía etiquetar "LLDP" un enlace resuelto por FDB/device.
 * Vacía = fallback al gateway (sin evidencia, sin tag).
 */
function evidenceTag(evidence?: string): string {
  switch (evidence) {
    case 'lldp':
      return ' · LLDP'
    case 'fdb':
      return ' · FDB'
    case 'device':
      return ' · device'
    case 'override':
      return ' · manual'
    default:
      return ''
  }
}

// ---------------------------------------------------------------------------
// Builder
// ---------------------------------------------------------------------------

/**
 * Reparte la flota entre lo que se dibuja y lo que el usuario ha quitado del
 * mapa (#2438).
 *
 * Devuelve también los nombres de TODOS los sitios remotos, ocultos incluidos:
 * sin esa lista la interfaz no podría ofrecer volver a enseñar un sitio que
 * acaba de esconder, que es la trampa obvia de un filtro que se guarda entre
 * sesiones.
 */
function aplicarSitiosOcultos(routers: Router[], devices: Device[], hiddenSites: string[]) {
  const siteOf = (r: Router) => (r.site ?? '').trim()
  const gateway = routers.find((r) => r.roleBadge === 'Principal') ?? routers[0]
  const homeSite = gateway ? siteOf(gateway) : ''
  // Un sitio remoto es el de una unidad que no es la del gateway. Con el
  // gateway sin etiquetar no hay sitios remotos en absoluto, que es como está
  // toda instalación existente.
  const remoteSiteNames =
    homeSite === ''
      ? []
      : [
          ...new Set(
            routers.filter((r) => r.id !== gateway?.id && siteOf(r) !== '' && siteOf(r) !== homeSite).map(siteOf),
          ),
        ].sort()

  // Solo se acepta lo que sea un sitio remoto CONOCIDO. Eso descarta de una vez
  // tres cosas: el sitio del gateway (no está en la lista por construcción, y
  // es la raíz del dibujo), las cadenas vacías y los nombres de sedes que ya
  // no existen, que es lo que queda guardado en el navegador cuando una se
  // retira de la flota. Se ordena porque de aquí sale el orden del menú.
  const hiddenSiteNames = [...new Set(hiddenSites.map((s) => s.trim()))]
    .filter((s) => remoteSiteNames.includes(s))
    .sort()

  const oculto = new Set(hiddenSiteNames)
  // Sin comprobación aparte para el gateway: su sitio nunca puede estar en
  // `oculto`, porque `remoteSiteNames` se construye descartando `homeSite`.
  // Probado quitando esa guarda: ningún test cambiaba, que es como se ve que
  // una condición no defiende de nada.
  const visibles = routers.filter((r) => !oculto.has(siteOf(r)))
  const idsVisibles = new Set(visibles.map((r) => r.id))
  return {
    routers: visibles,
    // Los clientes del sitio oculto se van con él. Es la parte que no se ve
    // venir: un cliente inalámbrico desaparece solo al quedarse sin router,
    // pero uno CABLEADO lo recoge `hubOf` y lo cuelga del gateway de aquí,
    // así que el NAS de la otra sede acababa dibujado en este edificio.
    devices: devices.filter((d) => idsVisibles.has(d.routerId)),
    remoteSiteNames,
    hiddenSiteNames,
  }
}

export function buildTopologyModel({
  routers: routersIn,
  devices: devicesIn,
  wan,
  wireguard,
  distributionNodes = [],
  topology,
  vm,
  seedPositions,
  hideDisconnectedPeers = true,
  hiddenSites = [],
}: TopologyInput): TopologyModel {
  // #2438: los sitios ocultos salen del modelo ENTERO, unidades y clientes.
  // Dejar fuera la unidad y dentro sus clientes sería peor que no filtrar:
  // `hubOf` ancla al gateway a todo cliente cuyo router no resuelva, así que
  // los clientes de la otra sede aparecerían colgando del gateway de aquí,
  // que es una afirmación falsa sobre dónde está la gente.
  const { routers, devices, remoteSiteNames, hiddenSiteNames } = aplicarSitiosOcultos(routersIn, devicesIn, hiddenSites)
  // SPEC-65 D65-3/D65-9 B2: la semántica server-side aplica con vm >= 1 y
  // `topology` presente; sin ella, fallback EXACTO al cálculo local.
  const sem = topology && (vm ?? 1) >= 1 ? topology : undefined
  const gateway = routers.find((r) => r.roleBadge === 'Principal') ?? routers[0]
  // #2440: el módem de la flota es la salida a Internet (unidad real aguas
  // ARRIBA del gateway), no un AP que cuelga de su LAN. Se clasifica aparte:
  // sale del anillo de APs y se dibuja como nodo en el camino de salida.
  const modem = routers.find((r) => r.id !== gateway?.id && r.roleBadge === 'modem')
  const noGateway = routers.filter((r) => r.id !== gateway?.id && r.roleBadge !== 'SW' && r.roleBadge !== 'modem')
  // #2438: el sitio del gateway es "aquí". Una unidad sin sitio también es de
  // aquí: así es como está TODA instalación existente, y no puede acabar en un
  // grupo fantasma por no haber rellenado una etiqueta.
  const siteOf = (r: Router) => (r.site ?? '').trim()
  const homeSite = gateway ? siteOf(gateway) : ''
  const remoteUnits = homeSite === '' ? [] : noGateway.filter((r) => siteOf(r) !== '' && siteOf(r) !== homeSite)
  const aps = noGateway.filter((r) => !remoteUnits.includes(r))
  const switches = routers.filter((r) => r.roleBadge === 'SW')

  // Un sitio remoto por grupo, ordenados por nombre: el dibujo no puede bailar
  // porque el servidor devuelva las unidades en otro orden.
  const remoteSites = [...new Set(remoteUnits.map(siteOf))].sort().map((site) => {
    const units = remoteUnits.filter((r) => siteOf(r) === site)
    // La raíz es por donde entra el sitio: su gateway. Si nadie se declara
    // principal, la que enruta una LAN; si tampoco, la primera por nombre, que
    // al menos es estable.
    const root =
      units.find((r) => r.roleBadge === 'Principal') ??
      units.find((r) => (r.lanSubnet ?? '').trim() !== '') ??
      [...units].sort((a, b) => a.name.localeCompare(b.name))[0]!
    return { site, root, aps: units.filter((r) => r.id !== root.id) }
  })

  const gatewayNode: RouterNode | null = gateway
    ? { kind: 'router', id: gateway.id, router: gateway, ...GATEWAY_COORD, siteColor: siteColor(gateway.site) }
    : null
  // Posición provisional; se fija en el hueco de salida (punto medio
  // Internet↔gateway) cuando el gateway coloca Internet en su círculo virtual.
  const modemNode: RouterNode | null = modem
    ? {
        kind: 'router',
        id: modem.id,
        router: modem,
        x: GATEWAY_COORD.x,
        y: GATEWAY_COORD.y - 120,
        r: 28,
        label: { x: GATEWAY_COORD.x + 34, y: GATEWAY_COORD.y - 126, anchor: 'start' as const },
        siteColor: siteColor(modem.site),
      }
    : null
  const internetNode = { id: 'internet' as const, ...INTERNET_COORD, r: 42 }
  const apNodes: RouterNode[] = aps.map((router, i) => ({ kind: 'router', id: router.id, router, ...apCoords(i, aps.length), siteColor: siteColor(router.site) }))
  // #2438: cada sitio remoto es su propia raíz con su propio abanico. Los
  // chips de cliente ya cuelgan de la posición de su unidad, así que viajan
  // con ella sin tocar nada más.
  // El paso lo marca el sitio más ancho: una fila de columnas desiguales con
  // paso fijo acaba pisándose en cuanto uno crece.
  // El aforo sale de los dispositivos que vamos a dibujar, no del contador que
  // declara la unidad: son esos chips los que ocupan sitio.
  const aforo = new Map<string, number>()
  for (const d of devices) aforo.set(d.routerId, (aforo.get(d.routerId) ?? 0) + 1)
  const clientesDe = (r: Router) => Math.max(r.clients, aforo.get(r.id) ?? 0)
  const sitePaso =
    Math.max(0, ...remoteSites.map((s) => siteWidth(s.aps.length, Math.max(0, ...[s.root, ...s.aps].map(clientesDe))))) + SITE_GAP
  const siteGroups: Omit<SiteGroup, 'bbox'>[] = remoteSites.map((s, k) => {
    const rootCoord = siteRootCoord(k, remoteSites.length, sitePaso)
    const root: RouterNode = { kind: 'router', id: s.root.id, router: s.root, ...rootCoord, siteColor: siteColor(s.root.site) }
    const units = s.aps.map((router, i) => ({
      kind: 'router' as const,
      id: router.id,
      router,
      ...siteApCoord(i, s.aps.length, rootCoord),
      siteColor: siteColor(router.site),
    }))
    return { site: s.site, root, units, nodes: [root, ...units] }
  })
  const remoteNodes: RouterNode[] = siteGroups.flatMap((g) => g.nodes)
  // Switches gestionados: REFACTOR PORTABLE (9-Ago-2026).
  // Se colocan en el HUECO ANGULAR MÁS GRANDE alrededor del gateway (lejos de
  // los APs y del Internet), apilados radialmente. Antes se fijaban en una
  // esquina (190,120) — coordenadas específicas de la red del autor que no
  // funcionan con otras topologías (más/menos APs, otro switch...).
  const switchAnchor = gatewayNode
    ? (() => {
        const others = [...apNodes, internetNode].map((p) => ({ x: p.x, y: p.y }))
        const r = GATEWAY_RINGS[GATEWAY_RINGS.length - 1]!.r + 100
        const a = widestGapCenterInView(gatewayNode, others, r)
        return { x: Math.round(gatewayNode.x + r * Math.cos(rad(a))), y: Math.round(gatewayNode.y + r * Math.sin(rad(a))), angle: a }
      })()
    : { x: 190, y: 120, angle: 180 }
  // #1422: sin límite artificial de 3. Todos los switches se colocan EN LA
  // LÍNEA PERPENDICULAR al rayo del anchor (la dirección tangente del hueco),
  // centrados en él y escalonados ligeramente en la dirección del rayo para
  // que los cables de uplink no se monten. La fila crece a lo largo del hueco
  // y el clamp la mantiene dentro del lienzo.
  const switchNodes: RouterNode[] = switches.map((router, i) => {
    const n = Math.max(1, switches.length)
    const perp = switchAnchor.angle + 90
    const off = (i - (n - 1) / 2) * 72
    const stagger = (i % 2) * 26
    const x = clamp(Math.round(switchAnchor.x + off * Math.cos(rad(perp)) + stagger * Math.cos(rad(switchAnchor.angle))), 70, VB_W - 70)
    const y = clamp(Math.round(switchAnchor.y + off * Math.sin(rad(perp)) + stagger * Math.sin(rad(switchAnchor.angle))), 70, VB_H - 70)
    const isLeft = x < (gatewayNode?.x ?? 500)
    return {
      kind: 'router' as const,
      id: router.id,
      router,
      x,
      y,
      r: 28,
      label: { x: isLeft ? x - 34 : x + 34, y: y - 6, anchor: isLeft ? 'end' as const : 'start' as const },
      siteColor: siteColor(router.site),
    }
  })
  const routerNodes: RouterNode[] = gatewayNode
    ? [gatewayNode, ...apNodes, ...switchNodes, ...remoteNodes, ...(modemNode ? [modemNode] : [])]
    : [...apNodes, ...switchNodes, ...remoteNodes, ...(modemNode ? [modemNode] : [])]
  const routerById = new Map(routerNodes.map((n) => [n.id, n]))

  // -- layout personalizado (issue #656): nodos router ------------------------
  // Si el admin ha fijado la posición de un router (p. ej. alejar/acercar un
  // AP/satélite), esa posición manda. Se aplica ANTES del cálculo de anillos y
  // distnodes para que todo lo que cuelga de ese router (chips wifi/cable,
  // switches) se RE-DERIVE alrededor de la posición movida. Los nodos sin
  // semilla conservan el layout automático.
  if (seedPositions) {
    for (const rn of routerNodes) {
      const p = seedPositions[rn.id]
      if (!p) continue
      rn.x = p.x
      rn.y = p.y
      const isLeft = rn.x < (gatewayNode?.x ?? 500)
      rn.label = {
        x: isLeft ? rn.x - rn.r - 6 : rn.x + rn.r + 6,
        y: rn.y - 6,
        anchor: isLeft ? ('end' as const) : ('start' as const),
      }
    }
  }

  // D1: el switch gestionado existe como Device Y como distnode managed, pero
  // en el mapa se representa SOLO como nodo managed: se excluye de los chips
  // cualquier Device cuya MAC coincida con la chassis-MAC de un distnode.
  const managedMacs = new Set(
    distributionNodes.filter((n) => n.kind === 'managed' && n.mac).map((n) => n.mac!.toUpperCase()),
  )
  // #1042: el equipo aguas arriba del gateway (módem/ONT del ISP) se descubre
  // por ARP como un cliente más, pero vive en el lado WAN: si su IP coincide
  // con la puerta de enlace WAN se dibuja bajo el nodo Internet (chip propio
  // junto al enlace WAN), no como cliente LAN. La semántica server ya lo
  // excluye de los anillos; aquí se excluye de la lista online para el
  // fallback sin semántica y se reserva el device para el chip.
  const wanPeerDev =
    devices.find((d) => d.online && d.wanSide) ??
    devices.find((d) => d.online && wan.gateway && d.ip && d.ip === wan.gateway)
  // Chip del wan peer, creado tras fijar la posición final de Internet.
  let wanPeerChip: ChipNode | null = null
  const online = devices.filter(
    (d) => d.online && !managedMacs.has(d.mac.toUpperCase()) && d.id !== wanPeerDev?.id,
  )
  const deviceById = new Map(online.map((d) => [d.id, d]))
  const distById = new Map(distributionNodes.map((n) => [n.id, n]))
  /** hub al que cuelga un dispositivo: attachTo (si existe y resuelve) o su router.
   *  Regla de anclaje (2-Ago-2026, decisión usuario): un cableado SIN evidencia
   *  (ni attachTo ni puerto FDB) se ancla al GATEWAY — sin evidencia no se
   *  afirma que cuelgue de un AP. */
  const hubOf = (d: Device): string => {
    if (d.attachTo && (routerById.has(d.attachTo) || distById.has(d.attachTo) || deviceById.has(d.attachTo))) {
      return d.attachTo
    }
    // A wired client with no FDB port is force-anchored to the gateway unless
    // its routerId resolves to a managed switch. Attribution to a wireless AP
    // is not trustworthy without port evidence (rule 2-Ago-2026), but a
    // switch/NAS reports its own downstream clients first-party (e.g. a Docker
    // container behind the NAS, portless because its veth is in the port
    // denylist); honoring that routerId keeps the chip coherent with the unit's
    // client count. Mirrors the hubOf guard in server topo_semantics.go.
    if (
      isWired(d) && !d.port && gatewayNode &&
      routerById.get(d.routerId)?.router.roleBadge !== 'SW'
    ) {
      return gatewayNode.id
    }
    return d.routerId
  }
  // SPEC-65 D65-3/D65-9 B2: con semántica server-side, los anillos llegan
  // calculados (miembros y orden: cableados primero, luego 5/2.4 GHz) junto
  // con el "+N" (hiddenPeers = ring − aforo visible de los anillos canónicos:
  // gateway 5+8=13, AP 7+13=20). Sin semántica, fallback al cálculo local.
  const GW_RING_VISIBLE = GATEWAY_RINGS.reduce((a, r) => a + r.cap, 0)
  const AP_RING_VISIBLE = AP_RINGS.reduce((a, r) => a + r.cap, 0)
  const ringOrder = new Map<string, string[]>()
  const ringVisible = new Map<string, Set<string>>()
  const ringOverflow = new Map<string, number>()
  if (sem) {
    for (const node of routerNodes) {
      const ring = sem.rings[node.id] ?? []
      ringOrder.set(node.id, ring)
      const cap = node.id === gatewayNode?.id ? GW_RING_VISIBLE : AP_RING_VISIBLE
      ringVisible.set(node.id, new Set(ring.slice(0, cap)))
      const hidden = sem.hiddenPeers?.[node.id] ?? 0
      if (hidden > 0) ringOverflow.set(node.id, hidden)
    }
  }
  const childrenOf = (hubId: string): Device[] => {
    const ring = ringOrder.get(hubId)
    if (ring) return ring.map((id) => deviceById.get(id)).filter((d): d is Device => d !== undefined)
    return online.filter((d) => hubOf(d) === hubId)
  }
  /** Chips visibles del anillo: con semántica, los ocultos ("+N") no se pintan. */
  const isVisibleInRing = (d: Device): boolean => {
    if (!sem) return true
    const vis = ringVisible.get(hubOf(d))
    return vis ? vis.has(d.id) : true
  }
  const isWired = (d: Device) => d.band === 'cable'

  /** Hubs que son dispositivos con hijos propios (switch gestionado, hipervisor) */
  const deviceHubs = new Set<string>()
  for (const d of online) {
    const h = d.attachTo
    if (h && deviceById.has(h)) deviceHubs.add(h)
  }
  // #2123: los device-hubs se dibujan de padre a hijo. El Set va en orden del
  // dataset, así que un hub colgado de otro hub se visitaba antes de que su
  // padre tuviera posición y se perdía con todo su subárbol. Orden top-down:
  // primero los que cuelgan de un router o distnode, luego sus hijos.
  const hubParent = new Map<string, string>()
  const hubOrder: string[] = []
  for (const hubId of deviceHubs) {
    const d = deviceById.get(hubId)
    if (d) hubParent.set(hubId, hubOf(d))
  }
  {
    const pending = new Set(deviceHubs)
    while (pending.size > 0) {
      let moved = false
      for (const id of [...pending]) {
        const parent = hubParent.get(id) ?? ''
        if (deviceHubs.has(parent) && pending.has(parent)) continue
        hubOrder.push(id)
        pending.delete(id)
        moved = true
      }
      if (!moved) {
        // Ciclo de attach (dato incoherente): no colgar el layout por eso.
        hubOrder.push(...pending)
        break
      }
    }
  }

  // -- posicionamiento de hubs cableados (distnodes + device-hubs) y anchors --
  const distNodes: DistNodeView[] = []
  const anchorPos = new Map<string, { x: number; y: number }>() // hubId → pos
  const fanArcByRouter = new Map<string, [number, number][]>() // arcos ocupados por cableados (prohibidos para wifi)
  /** hosts hipervisores (distnode kind=hypervisor con hostDeviceId) */
  const hypervisorHosts = new Set(
    distributionNodes.filter((n) => n.kind === 'hypervisor' && n.hostDeviceId).map((n) => n.hostDeviceId!),
  )
  // Facet/etiqueta (FACET-TOPOLOGY-CANVAS): el trato de hipervisor también
  // lo siembra el lado DEVICE. Un facet que reporta censo es una cara de
  // hipervisor sobre este box, y el sello `infra=hypervisor` que el server
  // proyecta desde el override manual del admin merece el mismo trato que
  // el distnode de Proxmox. Solo visual: el grid CT de estos hosts se
  // sintetiza abajo (nunca se duplica un host ya alimentado por distnode).
  for (const d of devices) {
    if (d.infra === 'hypervisor' || d.facet?.workloadsKnown) hypervisorHosts.add(d.id)
  }
  /** origen del hipervisor por host ("proxmox" = sellado vía API PVE, #561) */
  const hypervisorSourceByHost = new Map<string, string>()
  for (const n of distributionNodes) {
    if (n.kind === 'hypervisor' && n.hostDeviceId && n.source) {
      hypervisorSourceByHost.set(n.hostDeviceId, n.source)
    }
  }

  for (const node of routerNodes) {
    const isGw = node.id === gatewayNode?.id
    // Los distnodes inferidos y gestionados (LLDP) son anchors propios; el
    // hipervisor se posiciona vía su device host (hub), el distnode solo
    // aporta metadatos (puerto, macCount).
    const dists = distributionNodes.filter(
      (n) => n.routerId === node.id && (n.kind === 'inferred' || n.kind === 'managed') && !n.parent,
    )
    const directWired = childrenOf(node.id).filter((d) => isWired(d) && isVisibleInRing(d))
    const hubs = directWired.filter((d) => deviceHubs.has(d.id))
    const plain = directWired.filter((d) => !deviceHubs.has(d.id))

    // Anchors: todo cuelga de abanicos; gateway separa este/oeste
    const anchors: { id: string; kind: 'dist' | 'hub' | 'dev'; ref: DistributionNode | Device }[] = [
      ...dists.map((n) => ({ id: n.id, kind: 'dist' as const, ref: n })),
      ...hubs.map((d) => ({ id: d.id, kind: 'hub' as const, ref: d })),
      ...plain.map((d) => ({ id: d.id, kind: 'dev' as const, ref: d })),
    ]
    if (anchors.length === 0) continue

    const placed: { id: string; kind: 'dist' | 'hub' | 'dev'; ref: DistributionNode | Device; x: number; y: number }[] = []
    if (isGw) {
      // distnodes (switch inferido) al ESTE r134; hosts hipervisores al OESTE
      // r300 (su grid de CTs necesita espacio, mockup: pve a ~310px); resto OESTE r134
      const east = anchors.filter((a) => a.kind === 'dist')
      const farWest = anchors.filter((a) => a.kind === 'hub' && hypervisorHosts.has(a.id))
      const west = anchors.filter((a) => a.kind !== 'dist' && !farWest.includes(a))
      const eastItems = east.map((a) => ({ ...a, x: 0, y: 0 }))
      const farWestItems = farWest.map((a) => ({ ...a, x: 0, y: 0 }))
      const westItems = west.map((a) => ({ ...a, x: 0, y: 0 }))
      // distnodes del gateway (switch inferido al ESTE): fuera del círculo
      // virtual wifi (radio base máximo + margen) para no invadir la zona de
      // clientes wifi del Flint.
      fanLayout(eastItems, node, GATEWAY_RINGS[GATEWAY_RINGS.length - 1]!.r + 50, GW_EAST_FAN[0], GW_EAST_FAN[1])
      fanLayout(farWestItems, node, HYPERVISOR_FAN_RADIUS, 160, 200)
      if (westItems.length >= GW_GRID_MIN) {
        gridLayoutWest(westItems, node)
      } else {
        fanLayout(westItems, node, ROUTER_FAN_RADIUS, GW_WEST_FAN[0], GW_WEST_FAN[1])
      }
      placed.push(...eastItems, ...farWestItems, ...westItems)
      fanArcByRouter.set(node.id, [...arcAround(0, 26), [GW_WEST_FAN[0] - 8, GW_WEST_FAN[1] + 8]])
    } else {
      // No-gateway (AP o switch): separar los hosts hipervisores (necesitan
      // espacio para su grid de CTs) del resto de cableados directos.
      // REFACTOR PORTABLE (9-Ago-2026): el host se coloca en el CENTRO del
      // hueco angular más grande entre los vecinos (gateway, distnodes de este
      // router y otros routers) — regla de máxima distancia, sin arcos
      // hardcodeados por red. El radio se ajusta para que quede fuera del
      // círculo de sus propios cableados y dentro del viewport.
      // #1791: el abanico cableado se abre HACIA FUERA de la unidad (desde el
      // gateway hacia ella), no siempre al oeste. Con el arco fijo [150,210],
      // una unidad en el borde derecho abanicaba a sus clientes hacia el
      // gateway, por encima de los enlaces entre unidades: el reporter lo
      // pidio como "fan clients to the right for units on the RIGHT edge".
      // En una unidad a la izquierda el resultado es el de antes (180 grados).
      const outward = gatewayNode
        ? angleTo(gatewayNode.x, gatewayNode.y, node.x, node.y)
        : (AP_WIRED_FAN[0] + AP_WIRED_FAN[1]) / 2
      const wiredFan: [number, number] = [outward - 30, outward + 30]
      const farWest = anchors.filter((a) => a.kind === 'hub' && hypervisorHosts.has(a.id))
      const rest = anchors.filter((a) => !farWest.includes(a))
      const farWestItems = farWest.map((a) => ({ ...a, x: 0, y: 0 }))
      const restItems = rest.map((a) => ({ ...a, x: 0, y: 0 }))
      fanLayout(restItems, node, ROUTER_FAN_RADIUS, wiredFan[0], wiredFan[1])
      // Vecinos desde los que alejarse: gateway, los distnodes del switch/AP y
      // los demás routers (APs/switches) — el host se abre paso en el hueco.
      const neighbors: { x: number; y: number }[] = []
      if (gatewayNode) neighbors.push(gatewayNode)
      for (const other of routerNodes) {
        if (other.id !== node.id) neighbors.push(other)
      }
      for (const dv of distNodes) neighbors.push(dv)
      // El cable del host no debe cruzar los clientes wifi del propio AP/switch:
      // el host se restringe a los arcos que el wifi ya excluye (hacia el
      // gateway y el fan cableado), donde este router no tiene clientes (issue
      // #141). En su interior se elige el hueco angular más grande.
      const hostArcs: [number, number][] = []
      if (gatewayNode) {
        hostArcs.push(...arcAround(angleTo(node.x, node.y, gatewayNode.x, gatewayNode.y), 27))
      }
      hostArcs.push([wiredFan[0] - 10, wiredFan[1] + 10])
      const gapAngle = widestGapCenterInArcs(node, neighbors, HUB_HOST_RADIUS, hostArcs)
      fanLayout(farWestItems, node, HUB_HOST_RADIUS, gapAngle - 20, gapAngle + 20)
      placed.push(...restItems, ...farWestItems)
      fanArcByRouter.set(node.id, [[wiredFan[0] - 8, wiredFan[1] + 8]])
    }

    for (const p of placed) {
      anchorPos.set(p.id, { x: p.x, y: p.y })
      if (p.kind === 'dist') {
        const dn = p.ref as DistributionNode
        distNodes.push({ kind: 'dist', id: dn.id, node: dn, x: p.x, y: p.y, r: 20 })
      }
    }
  }

  // Switch→switch chains (issue #300): los distnodes con `parent` se anclan
  // alrededor de su switch padre (no del router), continuando la cadena. El
  // servidor envía el padre antes que sus hijos, así que la posición del
  // padre ya está en anchorPos.
  const chainByParent = new Map<string, DistributionNode[]>()
  for (const cn of distributionNodes) {
    if ((cn.kind !== 'inferred' && cn.kind !== 'managed') || !cn.parent) continue
    const list = chainByParent.get(cn.parent) ?? []
    list.push(cn)
    chainByParent.set(cn.parent, list)
  }
  for (const [parentId, children] of chainByParent) {
    const parent = anchorPos.get(parentId)
    if (!parent) continue
    const upstream = (() => {
      const dn = distById.get(parentId)
      if (dn?.parent) return anchorPos.get(dn.parent) ?? null
      const rn = routerById.get(dn?.routerId ?? '')
      return rn ? { x: rn.x, y: rn.y } : null
    })()
    const center = upstream ? angleTo(upstream.x, upstream.y, parent.x, parent.y) : 90
    const placed = children.map((cn) => ({ cn, x: 0, y: 0 }))
    fanLayout(placed, parent, DIST_FAN_RADIUS, center - 40, center + 40)
    for (const p of placed) {
      anchorPos.set(p.cn.id, { x: p.x, y: p.y })
      distNodes.push({ kind: 'dist', id: p.cn.id, node: p.cn, x: p.x, y: p.y, r: 20 })
    }
  }

  // #1957: separar los distnodes entre sí y de los nodos fijos ANTES de
  // aplicar los pines del usuario. El resolver de colisiones general los
  // trata como fijos y solo empuja chips, así que sin este pase un switch
  // inferido podía nacer solapado con otro nodo y había que arrastrarlo.
  if (distNodes.length > 0) {
    const obstacles = [
      ...routerNodes.map((rn) => ({ x: rn.x, y: rn.y, r: rn.r, margin: rn.id === gatewayNode?.id ? 40 : 26 })),
      { x: internetNode.x, y: internetNode.y, r: 30, margin: 30 },
    ]
    for (const hostId of hypervisorHosts) {
      const p = anchorPos.get(hostId)
      if (p) obstacles.push({ x: p.x, y: p.y, r: 14, margin: 16 })
    }
    const relaxed = relaxDistNodes(
      distNodes.map((dn) => ({ id: dn.id, x: dn.x, y: dn.y, r: dn.r })),
      obstacles,
      { width: VB_W, height: VB_H },
    )
    for (const dn of distNodes) {
      const p = relaxed.get(dn.id)
      if (!p) continue
      dn.x = p.x
      dn.y = p.y
      if (anchorPos.has(dn.id)) anchorPos.set(dn.id, { x: p.x, y: p.y })
    }
  }

  // -- layout personalizado (issue #656): distnodes ---------------------------
  // Igual que los routers: si el admin fijó la posición de un distnode (switch
  // inferido/gestionado, incluidos los de cadena), se aplica ANTES de colocar
  // sus chips hijos (abanico/anillos) para que se re-deriven alrededor de la
  // posición movida. El resolver de colisiones los trata como fixed, así que
  // nada los desplaza después.
  // #1377: si el router dueño del distnode se pineó DESPUÉS (ts mayor), el
  // pin del distnode es del cluster viejo y se ignora: el distnode sigue a su
  // router y el grupo se mueve junto. Un pin posterior del distnode sí manda.
  if (seedPositions) {
    for (const dv of distNodes) {
      const p = seedPositions[dv.id]
      if (!p) continue
      const owner = seedPositions[dv.node.routerId]
      if (owner && (owner.ts ?? 0) > (p.ts ?? 0)) continue
      dv.x = p.x
      dv.y = p.y
      if (anchorPos.has(dv.id)) anchorPos.set(dv.id, { x: p.x, y: p.y })
    }
  }

  // -- chips de dispositivos --------------------------------------------------
  const chips: ChipNode[] = []
  // #1757: nombre de la red para una VLAN conocida por su id. El router
  // declara qué subred/nombre vive en cada VLAN y el agregado sale de ahí: el
  // dato del cliente (FDB o tag= del hipervisor) solo trae el id.
  const vlanNameOf = (id: number): string | undefined => {
    for (const r of routers) {
      for (const entry of r.vlans ?? []) {
        for (const v of entry.vlans) {
          if (v.id === id && v.name) return v.name
        }
      }
    }
    return undefined
  }
  const vlanOf = (d: Device): ChipNode['vlan'] => {
    // #1757: la VLAN que el servidor resolvió para este cliente manda. Sale de
    // la evidencia exacta del bridge (la VLAN con la que aprendió su MAC) o del
    // `tag=` que declara el hipervisor para el invitado. El puerto solo se usa
    // cuando no hay dato.
    if (d.vlan) return { id: d.vlan, name: vlanNameOf(d.vlan), pvid: false }
    // #1757: si una fuente resolvió la VLAN y la respuesta fue "ninguna", el
    // puerto no es un respaldo. El host de Proxmox y sus invitados sin tag=
    // cuelgan de un trunk, y el PVID de ese puerto (o su primera VLAN) es la
    // de otro cliente, no la suya.
    if (d.vlanKnown) return undefined
    // #1757: `bridge vlan show` lista también las interfaces AP (wlan0,
    // wlan1) como puertos del bridge, así que la estación inalámbrica se
    // resuelve por su interfaz igual que un cliente cableado por su puerto.
    // Si el agente no declara ninguna de las dos cosas, no hay VLAN.
    const port = isWired(d) ? d.port : d.wifiIface
    if (!port) return undefined
    const ports = routers.find((r) => r.id === d.routerId)?.vlans
    if (!ports) return undefined
    for (const entry of ports) {
      if (entry.port !== port) continue
      const hit = entry.vlans.find((v) => v.pvid) ?? entry.vlans[0]
      if (hit) return { id: hit.id, name: hit.name, pvid: hit.pvid }
    }
    return undefined
  }

  const mkChip = (d: Device, hubId: string, isCt = false): ChipNode => ({
    kind: 'chip',
    id: d.id,
    device: d,
    x: 0,
    y: 0,
    size: isWired(d) ? 22 : 20,
    wired: isWired(d),
    band: d.band,
    weak: d.signalDbm != null && d.signalDbm <= -65,
    hubId,
    isCt,
    vlan: vlanOf(d),
  })

  // wifi: anillos con arcos prohibidos (uplink, etiqueta, WAN, fan cableado)
  const ringRadii = new Map<string, number[]>()
  for (const node of routerNodes) {
    const isGw = node.id === gatewayNode?.id
    const wifi = childrenOf(node.id)
      .filter((d) => !isWired(d) && isVisibleInRing(d))
      .map((d) => mkChip(d, node.id))
    if (wifi.length === 0) continue
    const excludes: [number, number][] = []
    if (isGw) {
      // WAN hacia Internet: arco amplio (el icono de Internet está sobre el
      // gateway y su halo ocupa ±35°; sin esto un chip del anillo exterior
      // quedaría a ~80px del icono).
      excludes.push(...arcAround(270, 35))
      if (gatewayNode) excludes.push(...arcAround(angleTo(gatewayNode.x, gatewayNode.y, gatewayNode.label.x, gatewayNode.label.y), 22))
      for (const ap of apNodes) excludes.push(...arcAround(angleTo(node.x, node.y, ap.x, ap.y), 15))
      // switches gestionados: ahora al NW del gateway; sin este exclude los
      // chips wifi del anillo externo (r=190) caerían encima del icono del switch.
      for (const sw of switchNodes) excludes.push(...arcAround(angleTo(node.x, node.y, sw.x, sw.y), 20))
    } else {
      if (gatewayNode) excludes.push(...arcAround(angleTo(node.x, node.y, gatewayNode.x, gatewayNode.y), 27))
      excludes.push(...arcAround(angleTo(node.x, node.y, node.label.x, node.label.y), 22))
    }
    excludes.push(...(fanArcByRouter.get(node.id) ?? []))
    const baseRings = isGw ? GATEWAY_RINGS : AP_RINGS
    const rings = [...baseRings]
    // Anillos extra: la capacidad REAL por anillo depende del arco libre (los
    // excludes —WAN, APs, switches, label, fan cableado— restan grados). El cap
    // nominal (360°) sobrestima y deja chips en (0,0); por eso se añaden anillos
    // hasta que ringLayout coloque TODOS los chips (devuelve cuántos colocó).
    const extraCap = (r: number) => Math.max(10, Math.floor(360 / ((20 + CHIP_GAP) * 180) * (Math.PI * r)))
    let placed = 0
    for (let guard = 0; guard < 8 && placed < wifi.length; guard++) {
      const last = rings[rings.length - 1]!
      const cap = rings[rings.length - 1]!.cap + 2
      rings.push({ r: last.r + 34, cap: Math.max(extraCap(last.r + 34), cap) })
      // re-colocar desde el principio (las posiciones parciales se recalcular)
      wifi.forEach((c) => { c.x = 0; c.y = 0 })
      placed = ringLayoutCount(wifi, node, rings, excludes)
    }
    ringRadii.set(node.id, rings.map((r) => r.r))
    ringLayout(wifi, node, rings, excludes)
    wifi.forEach((c, i) => {
      if (i >= baseRings[0]!.cap) c.size = 20
    })
    chips.push(...wifi)

    // -- CÍRCULO VIRTUAL del gateway (9-Ago-2026) ---------------------------
    // El gateway se procesa primero (routerNodes = [gateway, ...APs, ...switches]).
    // Conocido su radio wifi real, se reposicionan los APs y switches a partir
    // del BORDE del círculo (radio + margen), de modo que ningún AP/switch
    // invada la zona de los clientes wifi del gateway. Internet también se aleja.
    if (isGw && gatewayNode) {
      // El círculo virtual usa el radio del anillo wifi BASE del gateway (el
      // anillo exterior canónico), no el radio real con anillos extra — los
      // anillos extra solo crecen en arcos libres parciales, no alrededor de
      // los APs. Así un AP/switch nunca invade la zona de clientes wifi sin
      // ser empujado absurdamente lejos.
      const ringRadiiGw = ringRadii.get(node.id)
      const baseMax = GATEWAY_RINGS[GATEWAY_RINGS.length - 1]!.r
      const gwRingRadius = ringRadiiGw?.[ringRadiiGw.length - 1] ?? baseMax
      const clearDist = Math.max(baseMax, Math.min(gwRingRadius, baseMax + 80)) + 36
      // Internet: sobre el gateway (misma x), empujado hacia arriba del viewport.
      const targetY = Math.max(24, gatewayNode.y - clearDist)
      internetNode.y = targetY
      // #2440: el módem de flota ocupa el hueco de salida: punto medio entre
      // Internet y el borde superior del gateway (la posición que usa el chip
      // wan-peer), pero como nodo real con su etiqueta. La semilla del admin
      // manda, igual que en el resto de nodos.
      if (modemNode && !seedPositions?.[modemNode.id]) {
        const gwTop = { x: gatewayNode.x, y: gatewayNode.y - gatewayNode.r }
        modemNode.x = (internetNode.x + gwTop.x) / 2
        modemNode.y = (internetNode.y + gwTop.y) / 2
        modemNode.label = { x: modemNode.x + modemNode.r + 6, y: modemNode.y - 6, anchor: 'start' as const }
      }
      // #1042: el módem/ONT aguas arriba cuelga del nodo Internet: chip junto
      // a la línea WAN (punto medio Internet↔gateway, desplazado a un lado).
      if (wanPeerDev) {
        const gwTop = { x: gatewayNode.x, y: gatewayNode.y - gatewayNode.r }
        const mx = (internetNode.x + gwTop.x) / 2
        const my = (internetNode.y + gwTop.y) / 2
        wanPeerChip = { ...mkChip(wanPeerDev, 'internet'), x: mx, y: my }
        chips.push(wanPeerChip)
      }
      // APs y switches: a lo largo del vector desde el gateway hasta su posición
      // canónica, empujados hasta quedar a >= clearDist (fuera del círculo).
      const pushOut = (rn: RouterNode) => {
        // Si el admin fijó este nodo en el layout personalizado, se respeta su
        // posición (no se le empuja fuera del círculo virtual): la semilla manda.
        if (seedPositions?.[rn.id]) return
        const dx = rn.x - gatewayNode.x
        const dy = rn.y - gatewayNode.y
        const d = Math.sqrt(dx * dx + dy * dy) || 1
        if (d >= clearDist) return
        const k = clearDist / d
        rn.x = Math.round(gatewayNode.x + dx * k)
        rn.y = Math.round(gatewayNode.y + dy * k)
        const isLeft = rn.x < gatewayNode.x
        rn.label.x = isLeft ? rn.x - rn.r - 6 : rn.x + rn.r + 6
        rn.label.y = rn.y - 6
        rn.label.anchor = isLeft ? 'end' as const : 'start' as const
      }
      for (const ap of apNodes) pushOut(ap)
      for (const sw of switchNodes) pushOut(sw)
    }
  }

  // cableados directos del router: ya tienen anchorPos
  for (const node of routerNodes) {
    for (const d of childrenOf(node.id).filter(isWired)) {
      if (deviceHubs.has(d.id)) continue // el hub se renderiza como chip con hijos
      const p = anchorPos.get(d.id)
      if (!p) continue
      const c = mkChip(d, node.id)
      Object.assign(c, p)
      chips.push(c)
    }
  }

  // hijos de device-hubs (switch gestionado): abanico alrededor del hub
  const hubChips: ChipNode[] = []
  const placedAsChild = new Set<string>()
  for (const hubId of hubOrder) {
    const hubDev = deviceById.get(hubId)
    if (!hubDev) continue
    const parentHub = hubOf(hubDev)
    const p = anchorPos.get(hubId)
    if (!p) continue
    // #2123: si el padre es otro device-hub, este ya se pintó como chip del
    // abanico de su padre (y ahí quedó su posición). Un chip propio más era el
    // equipo duplicado que se veía en el mapa.
    if (!placedAsChild.has(hubId)) {
      const hc = mkChip(hubDev, parentHub)
      Object.assign(hc, p)
      hubChips.push(hc)
    }
    // Los CTs de un hipervisor NO van en el abanico: los renderiza el loop
    // dedicado (grid bajo el host, isCt=true). Meterlos aquí también duplicaba
    // chips (key ct-*) y enlaces (key wired-ct-*).
    const kids = hypervisorHosts.has(hubId) ? [] : childrenOf(hubId).map((d) => mkChip(d, hubId))
    // #2123: el abanico de un hub anidado tiene que salir por el lado contrario
    // al padre. Antes solo se buscaba el padre entre los routers, así que para
    // un padre que es otro device-hub se usaba la propia posición del hub como
    // origen, el ángulo salía indefinido y el hijo acababa encima del abuelo.
    const parentPos =
      routerById.get(parentHub) ??
      anchorPos.get(parentHub) ?? { x: p.x, y: p.y }
    const center = angleTo(parentPos.x, parentPos.y, p.x, p.y)
    if (kids.length > HUB_FAN_MAX) {
      // Muchos hijos cableados (switch con varios puertos): anillos concéntricos
      // alrededor del hub, excluyendo el sector por donde entra el enlace desde
      // el router padre (para que las líneas no crucen los chips).
      const excludes = arcAround(center, 25)
      const rings = [...HUB_RINGS]
      let cap = rings.reduce((a, r) => a + r.cap, 0)
      while (cap < kids.length) {
        const last = rings[rings.length - 1]!
        rings.push({ r: last.r + 34, cap: last.cap + 5 })
        cap = rings.reduce((a, r) => a + r.cap, 0)
      }
      ringLayout(kids, p, rings, excludes)
    } else {
      fanLayout(kids, p, HUB_FAN_RADIUS, center - 45, center + 45)
    }
    // #2123: un hijo que es hub necesita su posición para que su propio abanico
    // se dibuje cuando el recorrido llegue a él.
    for (const kid of kids) {
      if (!deviceHubs.has(kid.id)) continue
      anchorPos.set(kid.id, { x: kid.x, y: kid.y })
      placedAsChild.add(kid.id)
    }
    chips.push(...kids)
  }
  chips.push(...hubChips)

  // hijos de distnodes inferidos: hasta DIST_FAN_MAX en abanico de 136°; con
  // más, anillos concéntricos (el arco único los solapa — issue #5 bug 2).
  for (const dv of distNodes) {
    const kids = childrenOf(dv.id).map((d) => mkChip(d, dv.id))
    const from = dv.node.parent
      ? distNodes.find((n) => n.id === dv.node.parent)
      : routerById.get(dv.node.routerId)
    const center = from ? angleTo(from.x, from.y, dv.x, dv.y) : 0
    if (kids.length > DIST_FAN_MAX) {
      // anillos alrededor del círculo dashed: se excluye el sector hacia el
      // router (por donde entra el enlace dist-*) para que las líneas no
      // crucen los chips
      const excludes = from ? arcAround(angleTo(dv.x, dv.y, from.x, from.y), 20) : []
      const rings = [...DIST_RINGS]
      let cap = rings.reduce((a, r) => a + r.cap, 0)
      while (cap < kids.length) {
        const last = rings[rings.length - 1]!
        rings.push({ r: last.r + 34, cap: last.cap + 5 })
        cap = rings.reduce((a, r) => a + r.cap, 0)
      }
      ringLayout(kids, dv, rings, excludes)
    } else {
      fanLayout(kids, dv, DIST_FAN_RADIUS, center - 68, center + 68)
    }
    chips.push(...kids)
  }

  // -- layout personalizado (issue #656): HOSTS hipervisores -----------------
  // La semilla de un host se aplica ANTES de calcular el grid de sus CTs para
  // que estos se re-deriven alrededor de la posición movida (arrastre del
  // host = arrastras también sus CTs/VMs). Además el host se dibuja como mini
  // nodo redondo: tamaño mayor que un chip normal.
  if (seedPositions) {
    for (const c of chips) {
      if (!hypervisorHosts.has(c.id)) continue
      c.size = 30
      const p = seedPositions[c.id]
      if (!p) continue
      // #1377: si el hub del host (router/switch, posiblemente vía su
      // distnode) se pineó después que el host, la semilla del host es del
      // cluster viejo: no se aplica y el grid de CTs se re-deriva alrededor
      // de la posición re-derivada del host (el grupo sigue al padre).
      let hubTs = seedPositions[c.hubId]?.ts ?? 0
      const hubDist = distById.get(c.hubId)
      if (hubDist) hubTs = Math.max(hubTs, seedPositions[hubDist.routerId]?.ts ?? 0)
      if (hubTs > (p.ts ?? 0)) continue
      c.x = p.x
      c.y = p.y
    }
  } else {
    for (const c of chips) {
      if (hypervisorHosts.has(c.id)) c.size = 30
    }
  }

  // CTs de hipervisores: grid bajo el host (badge +N en el chip del host)
  const ctsByHost = new Map<string, ChipNode[]>()
  const ctCountByHost = new Map<string, number>()
  for (const dn of distributionNodes.filter((n) => n.kind === 'hypervisor' && n.hostDeviceId)) {
    const hostId = dn.hostDeviceId!
    const hostChip = chips.find((c) => c.id === hostId)
    const kids = childrenOf(hostId).map((d) => mkChip(d, hostId, true))
    if (!hostChip || kids.length === 0) continue
    // #1757: sin herencia. Un invitado sin `tag=` en Proxmox no vive en la
    // VLAN del puerto donde cuelga el host, vive en la VLAN nativa del bridge
    // del host (la 1, sin etiquetar). Heredar la del host pintaba invitados no
    // etiquetados con la VLAN del puerto del hipervisor, que no es la suya.
    kids.forEach((c, i) => {
      c.x = hostChip.x - ((Math.min(kids.length, CT_COLS) - 1) * CT_DX) / 2 + (i % CT_COLS) * CT_DX
      c.y = hostChip.y + CT_OFFSET_Y + Math.floor(i / CT_COLS) * CT_DY
      c.size = 22
    })
    ctsByHost.set(hostId, kids)
    ctCountByHost.set(hostId, kids.length)
    chips.push(...kids)
  }

  // -- facet CT grid (FACET-TOPOLOGY-CANVAS) --------------------------------
  // Hipervisores tratados por lado device (facet con censo / sello
  // infra=hypervisor) SIN distnode: los huéspedes no son clientes de red
  // (el censo viaja en el payload, no tiene MAC), así que childrenOf no
  // pinta nada y el grid se sintetiza desde facet.workloadItems. Un host
  // alimentado por distnode (Proxmox) queda byte-for-byte en el bucle de
  // arriba: nunca se duplica. El grid se capa a FACET_CT_CAP chips; el
  // badge del host muestra el censo COMPLETO (ctCountByHost = total
  // verdadero), y el estado caído viaja en el chip (warn) para que el
  // mapa grite lo que el panel detalla.
  const FACET_CT_CAP = 12
  const facetCtDevice = (w: WorkloadItem, host: Device): Device => ({
    id: `ct-${host.id}-${w.id}`,
    name: w.name,
    type: 'desconocido' as DeviceType,
    manufacturer: w.kind ?? '',
    ip: '',
    mac: '',
    routerId: host.routerId,
    band: '—',
    signalDbm: null,
    trafficMbps: 0,
    online: (w.state ?? 'running').toLowerCase() === 'running',
    sparkline: [],
    infra: 'ct',
  })
  const distFedHosts = new Set(
    distributionNodes.filter((n) => n.kind === 'hypervisor' && n.hostDeviceId).map((n) => n.hostDeviceId!),
  )
  for (const d of devices) {
    if (!hypervisorHosts.has(d.id) || distFedHosts.has(d.id)) continue
    const items = d.facet?.workloadItems ?? []
    if (items.length === 0) continue
    const hostChip = chips.find((c) => c.id === d.id)
    if (!hostChip) continue
    const kids = items.slice(0, FACET_CT_CAP).map((w) => {
      const c = mkChip(facetCtDevice(w, d), d.id, true)
      c.isWorkload = true
      c.workloadState = workloadRunning(w.state) ? 'ok' : 'warn'
      c.workloadRaw = w.state
      return c
    })
    kids.forEach((c, i) => {
      c.x = hostChip.x - ((Math.min(kids.length, CT_COLS) - 1) * CT_DX) / 2 + (i % CT_COLS) * CT_DX
      c.y = hostChip.y + CT_OFFSET_Y + Math.floor(i / CT_COLS) * CT_DY
      c.size = 22
    })
    ctsByHost.set(d.id, kids)
    ctCountByHost.set(d.id, d.facet?.workloadCount ?? items.length)
    chips.push(...kids)
  }

  // -- lock layout (issue #656) --------------------------------------------
  // Aplicar las posiciones fijadas por el usuario sobre las calculadas por el
  // layout automático. Solo se aplican a los chips que existan en la semilla;
  // los chips nuevos (sin posición guardada) se quedan en su posición actual,
  // de modo que el mapa no se reordena aunque aparezcan/desaparezcan nodos.
  // Va ANTES de la generación de enlaces: los cables se dibujan desde la
  // posición real del chip tras el override.
  if (seedPositions) {
    for (const c of chips) {
      // Los CTs de un host hipervisor NO se pinnean nunca por su propia
      // semilla: siguen la posición del host (el grid se deriva de él).
      // Con la condición antigua (solo si el host tenía semilla), un CT con
      // posición guardada y un host sin fijar se pintaba dos veces: el grid
      // bajo el host y el pin de su semilla vieja (#1378).
      if (c.isCt && hypervisorHosts.has(c.hubId)) continue
      const p = seedPositions[c.id]
      if (!p) continue
      // #1377: si el hub del chip (router/AP/switch/distnode) se pineó
      // DESPUÉS que el chip (ts mayor), la semilla del chip es del cluster
      // viejo y se ignora: el chip se re-deriva alrededor del padre movido
      // y el grupo se mueve junto, igual que los CTs con su hipervisor.
      // Un pin del chip POSTERIOR al del padre sí se respeta (reubicar un
      // hijo a mano sigue funcionando; la próxima vez que se arrastre el
      // padre, el hijo volverá a seguirlo). Semillas antiguas sin ts (=0)
      // se tratan como las más viejas.
      // Cadena: si el hub es un distnode (p. ej. el nodo hipervisor de un
      // host Proxmox), quien puede llevar el pin nuevo es su ROUTER dueño
      // (switch16 -> dist-pve-citadel-01 -> chip citadel-01), así que el ts
      // del cluster del hub es el máximo de ambos niveles.
      const hub = seedPositions[c.hubId]
      let hubTs = hub?.ts ?? 0
      const hubDist = distById.get(c.hubId)
      if (hubDist) hubTs = Math.max(hubTs, seedPositions[hubDist.routerId]?.ts ?? 0)
      if (hubTs > (p.ts ?? 0)) continue
      c.x = p.x
      c.y = p.y
    }
  }

  // Chips "+N" de anillos desbordados (solo con semántica server-side):
  // posición en el anillo externo — geometría 100% local (ángulo libre:
  // gateway 60° entre el fan WAN y el uplink patio; AP 250° bajo el router).
  const ringOverflowChips: RingOverflowChip[] = []
  for (const [routerId, count] of ringOverflow) {
    const node = routerById.get(routerId)
    if (!node) continue
    const radii = ringRadii.get(routerId)
    const isGw = routerId === gatewayNode?.id
    const r = radii?.[radii.length - 1] ?? (isGw ? GATEWAY_RINGS : AP_RINGS)[(isGw ? GATEWAY_RINGS : AP_RINGS).length - 1]!.r
    // Clientes ocultos = miembros del anillo que exceden el aforo visible
    // (issue #117: el chip "+N" los lista al hacer clic, como peers-overflow).
    const hidden = online.filter((d) => hubOf(d) === routerId && !isVisibleInRing(d))
    ringOverflowChips.push({ routerId, count, devices: hidden, ...pos(node.x, node.y, isGw ? 60 : 250, r) })
  }

  // -- peers WireGuard (arriba; túnel trazado vía Internet) -------------------
  // Hay 4 coordenadas canónicas. #1440: se dibujan TODOS los peers
  // configurados, no solo los activos: un túnel caído era invisible en el
  // mapa. #1441 añade la urgencia al orden de slots: urgentes activos →
  // activos → urgentes caídos → caídos (el orden del API se respeta dentro de
  // cada grupo). Un caído nunca desplaza a un activo de su coordenada, y los
  // 4 primeros coinciden con los enlaces `wg` de la semántica del servidor,
  // que aplica las mismas dos pasadas (urgentes activos primero). Los que
  // exceden van al chip "+N".
  // #2439: unidades que están al otro extremo de un túnel de sitio, por id.
  // El servidor es quien lo resuelve (casando las redes del peer con la LAN de
  // cada unidad); aquí solo se consume para no etiquetar como cable algo que
  // viaja por WireGuard. Se incluyen los peers caídos a propósito: el enlace
  // sigue siendo un túnel aunque ahora mismo no pase tráfico, y llamarlo cable
  // mientras está roto sería el peor momento para mentir.
  //
  // Solo cuentan las unidades que tienen uplink dibujado (AP o switch): el
  // túnel se representa en ese enlace, y la puerta de enlace no tiene uplink
  // donde apoyarlo. Un `siteRouterId` que no case con ninguna de ellas (otra
  // flota, una unidad que ya no está) no existe para esta tabla.
  // #2438: las raíces de los sitios remotos también tienen uplink (es
  // literalmente el túnel), aunque desde entonces ya no estén en apNodes.
  const conUplink = new Set([...apNodes, ...switchNodes, ...remoteNodes].map((n) => n.id))
  const tunnelPeerByRouter = new Map<string, WGPeer>()
  for (const peer of wireguard.peers) {
    const id = peer.siteRouterId
    if (id && conUplink.has(id) && !tunnelPeerByRouter.has(id)) tunnelPeerByRouter.set(id, peer)
  }
  const tunnelLabel = (peer: WGPeer): string => `Túnel WireGuard · ${peer.name}${peer.active ? '' : ' · caído'}`

  const activePeers = wireguard.peers.filter((p) => p.active)
  const peerRank = (p: WGPeer): number => (p.active ? 0 : 2) + (p.urgent ? 0 : 1)
  // #2439: un túnel cuyo otro extremo es una unidad del mapa ya está dibujado
  // como la arista que une las dos unidades, así que no se dibuja ADEMÁS como
  // una hoja colgando de Internet. Mientras se dibujaban las dos cosas, el
  // mismo túnel aparecía dos veces en el mapa y dos veces en la tabla de
  // enlaces (una como "Internet → apartamento" y otra como "Gateway →
  // Apartamento"), que es justo la confusión que la hoja provoca: parece que el
  // sitio remoto entra por la VPN y además cuelga de la puerta de enlace.
  // Los contadores de peers NO se filtran: hablan de la configuración de
  // WireGuard, donde el túnel de sitio sigue siendo un peer como cualquier otro.
  const tunelDeSitio = new Set([...tunnelPeerByRouter.values()].map((p) => p.id))
  // #2347: con hideDisconnectedPeers solo entran al mapa los peers con
  // handshake reciente. Los contadores (abajo) siguen calculandose sobre la
  // lista completa, asi que ocultar no falsea el "0 of N VPN peers".
  const drawnPeers = (hideDisconnectedPeers ? activePeers : wireguard.peers).filter((p) => !tunelDeSitio.has(p.id))
  const orderedPeers = [...drawnPeers].sort((a, b) => peerRank(a) - peerRank(b))
  const peerNodes: PeerNode[] = orderedPeers.slice(0, PEER_COORDS.length).map((peer, i) => ({
    kind: 'peer',
    id: `peer-${peer.id}`,
    peer,
    ...PEER_COORDS[i]!,
  }))
  const hiddenPeers = orderedPeers.slice(PEER_COORDS.length)

  // -- tráfico agregado de un sub-árbol (para el flujo ∝ Mbps) ----------------
  const subtreeTraffic = (hubId: string, seen = new Set<string>()): number => {
    if (seen.has(hubId)) return 0
    seen.add(hubId)
    let sum = 0
    for (const d of childrenOf(hubId)) {
      sum += d.trafficMbps + subtreeTraffic(d.id, seen)
    }
    // distnodes que cuelgan de este hub: su sub-árbol también viaja por el
    // enlace del hub (el hipervisor ya cuenta vía su device host).
    for (const dn of distributionNodes) {
      if (dn.kind === 'hypervisor') continue
      if ((dn.parent ?? dn.routerId) !== hubId) continue
      sum += subtreeTraffic(dn.id, seen)
    }
    const dn = distById.get(hubId)
    if (dn?.kind === 'hypervisor' && dn.hostDeviceId) {
      const host = deviceById.get(dn.hostDeviceId)
      if (host) sum += host.trafficMbps
    }
    return sum
  }

  // Curva de un túnel WG peer → Internet: sale del borde del icono del peer
  // en dirección a Internet y ENTRA en el borde del nodo Internet por el lado
  // que mira a ese peer (mismo radio que el cable WAN). Antes el final era un
  // offset fijo (-26,+22) que caía dentro del anillo orbital del nodo, se
  // solapaba con su pie ("Internet · —") y cruzaba el cable WAN, que sale del
  // borde inferior (#1433).
  const wgTunnelPath = (node: { x: number; y: number }): string => {
    const start = pos(node.x, node.y, angleTo(node.x, node.y, internetNode.x, internetNode.y), 20)
    const end = pos(internetNode.x, internetNode.y, angleTo(internetNode.x, internetNode.y, node.x, node.y), internetNode.r + 4)
    const dx = end.x - start.x
    const dy = end.y - start.y
    const sag = Math.min(26, Math.hypot(dx, dy) * 0.1)
    const mx = (start.x + end.x) / 2
    const my = (start.y + end.y) / 2 + sag
    return `M ${start.x} ${start.y} Q ${mx} ${my}, ${end.x} ${end.y}`
  }

  // --- NORMA DE SEPARACIÓN DE CABLES (9-Ago-2026) ---
  // Se recogen los segmentos hub→chip de todos los enlaces (uplinks, dist,
  // wired, CTs). El resolver empuja cada chip fuera de los cables AJENOS (los
  // que no le pertenecen) con un margen, para que ningún dispositivo quede
  // encima de un cable de otro.
  const repelSegments: { x1: number; y1: number; x2: number; y2: number; ownerId?: string }[] = []
  for (const c of chips) {
    if (!c.wired || c.isCt) continue
    const hub = routerNodes.find(rn => rn.id === c.hubId) ?? distNodes.find(dn => dn.id === c.hubId)
    if (!hub) continue
    repelSegments.push({ x1: hub.x, y1: hub.y, x2: c.x, y2: c.y, ownerId: c.id })
  }
  for (const [hostId, cts] of ctsByHost) {
    const hostChip = chips.find((c) => c.id === hostId)
    if (!hostChip) continue
    for (const ct of cts) repelSegments.push({ x1: hostChip.x, y1: hostChip.y, x2: ct.x, y2: ct.y, ownerId: ct.id })
  }
  for (const dn of distNodes) {
    const from = dn.node.parent
      ? distNodes.find((n) => n.id === dn.node.parent)
      : routerById.get(dn.node.routerId)
    if (from) repelSegments.push({ x1: from.x, y1: from.y, x2: dn.x, y2: dn.y })
  }
  for (const rn of routerNodes) {
    if (rn.id === gatewayNode?.id || !gatewayNode) continue
    repelSegments.push({ x1: gatewayNode.x, y1: gatewayNode.y, x2: rn.x, y2: rn.y })
  }

  // --- Resolución de colisiones ---
  // Routers fijos (no se mueven); chips se empujan y atraen hacia su hub padre.
  // restDist = distancia inicial hub→chip (la posición canónica del layout);
  // el resolver la usa como radio objetivo para que los chips no se dispersen
  // tras una colisión ni se amontonen sobre el hub.
  // Los nodos fijos llevan MARGEN (norma de separación): un chip no puede
  // quedar pegado al borde de un router/distnode/Internet — mínimo
  // r_nodo + r_chip + margin + padding. El gateway (r40) usa margen mayor.
  const collidables: { x: number; y: number; r: number; fixed?: boolean; margin?: number; hubX?: number; hubY?: number; restDist?: number; id?: string }[] = [
    ...routerNodes.map((rn) => ({ x: rn.x, y: rn.y, r: rn.r, fixed: true, margin: rn.id === gatewayNode?.id ? 40 : 26 })),
    { x: internetNode.x, y: internetNode.y, r: 30, fixed: true, margin: 30 },
  ]
  // chips: buscar coords del hub padre
  for (const c of chips) {
    const hub = routerNodes.find(rn => rn.id === c.hubId) ?? distNodes.find(dn => dn.id === c.hubId)
    const isHost = hypervisorHosts.has(c.id)
    if (hub) {
      const restDist = Math.sqrt((c.x - hub.x) ** 2 + (c.y - hub.y) ** 2)
      // Los hosts hipervisores son NODOS con hijos (CTs): fijos, como los
      // distnodes — no deben ser desplazados por los cables ajenos (si no, el
      // resolver los lanza a la esquina). Sus CTs sí se acomodan a su alrededor.
      collidables.push({
        id: c.id, x: c.x, y: c.y, r: c.size / 2,
        fixed: isHost, margin: isHost ? 16 : undefined,
        hubX: hub.x, hubY: hub.y, restDist,
      })
    } else {
      collidables.push({ id: c.id, x: c.x, y: c.y, r: c.size / 2, fixed: isHost, margin: isHost ? 16 : undefined })
    }
  }
  // distnodes fijos
  for (const dn of distNodes) {
    collidables.push({ x: dn.x, y: dn.y, r: dn.r, fixed: true, margin: 14 })
  }
  resolveCollisions(collidables, 80, 14, repelSegments)
  // Escribir posiciones de vuelta (solo chips; routers y distnodes son fixed)
  let ci = routerNodes.length + 1 // +1 = Internet (añadido tras los routers)
  for (const c of chips) { const ref = collidables[ci]!; c.x = ref.x; c.y = ref.y; ci++ }

  // #2343: uplinks extra del gateway (multi-WAN). El principal sigue en el
  // enlace WAN de siempre; los demas se dibujan al lado, discontinuos
  // mientras no llevan el trafico. Con una sola conexion no hay extras.
  const wanUplinks =
    gatewayNode?.router.multiWan && gatewayNode.router.multiWan.uplinks.length >= 2
      ? gatewayNode.router.multiWan.uplinks
      : []
  const wanPrimary = wanUplinks.find((u) => u.primary) ?? wanUplinks.find((u) => u.active) ?? wanUplinks[0]
  const wanBackups = wanUplinks.filter((u) => u !== wanPrimary)

  // -- enlaces -----------------------------------------------------------------
  const links: TopoLink[] = []
  if (gatewayNode) {
    // WAN: path dinámico desde el borde del icono de Internet hasta el
    // gateway. Con módem de flota el camino son dos saltos (Internet→módem→
    // gateway); sin él, el salto directo de siempre.
    if (modemNode) {
      const wanEdge = pos(internetNode.x, internetNode.y, 90, internetNode.r + 4)
      const mTop = { x: modemNode.x, y: modemNode.y - modemNode.r }
      links.push({
        id: 'wan-modem', kind: 'wan',
        d: `M ${wanEdge.x} ${wanEdge.y} C ${wanEdge.x} ${(wanEdge.y + mTop.y) / 2}, ${mTop.x} ${(wanEdge.y + mTop.y) / 2}, ${mTop.x} ${mTop.y}`,
        lx: 0, ly: 0, label: '',
        width: 3, ...flowFor(600),
        from: 'internet', to: modemNode.id,
      })
      const mBottom = { x: modemNode.x, y: modemNode.y + modemNode.r }
      const gwTop = { x: gatewayNode.x, y: gatewayNode.y - gatewayNode.r }
      links.push({
        id: 'wan', kind: 'wan',
        d: `M ${mBottom.x} ${mBottom.y} C ${mBottom.x} ${(mBottom.y + gwTop.y) / 2}, ${gwTop.x} ${(mBottom.y + gwTop.y) / 2}, ${gwTop.x} ${gwTop.y}`,
        lx: internetNode.x + 18, ly: Math.round((mBottom.y + gwTop.y) / 2), label: `Fibra ${wan.plan} · ${wan.latencyMs} ms`,
        width: 3, ...flowFor(600),
        from: modemNode.id, to: gatewayNode.id,
      })
    } else {
      const wanEdge = pos(internetNode.x, internetNode.y, 90, internetNode.r + 4)
      const gwTop = { x: gatewayNode.x, y: gatewayNode.y - gatewayNode.r }
      const d = `M ${wanEdge.x} ${wanEdge.y} C ${wanEdge.x} ${(wanEdge.y + gwTop.y) / 2}, ${gwTop.x} ${(wanEdge.y + gwTop.y) / 2}, ${gwTop.x} ${gwTop.y}`
      links.push({
        id: 'wan', kind: 'wan',
        d,
        lx: internetNode.x + 18, ly: Math.round((wanEdge.y + gwTop.y) / 2), label: `Fibra ${wan.plan} · ${wan.latencyMs} ms`,
        width: 3, ...flowFor(600),
        from: 'internet', to: gatewayNode.id,
      })
    }
    // #1042: el módem/ONT aguas arriba cuelga de Internet, junto a la línea WAN.
    if (wanPeerChip) {
      const a = pos(internetNode.x, internetNode.y, angleTo(internetNode.x, internetNode.y, wanPeerChip.x, wanPeerChip.y), internetNode.r + 2)
      links.push({
        id: 'wan-peer', kind: 'wan-peer',
        d: `M ${a.x} ${a.y} L ${wanPeerChip.x} ${wanPeerChip.y}`,
        lx: 0, ly: 0, label: '',
        width: 1.5, ...flowFor(30),
        from: 'internet', to: wanPeerChip.id,
      })
    }
  }
  // #2438: `parent` por defecto es el gateway, que es de donde cuelga todo en
  // una flota de un solo sitio. Dentro de un sitio remoto el padre es SU raíz:
  // un AP de la casa de la familia no llega por el gateway de aquí, llega por
  // el router de allí, y dibujar ese cable cruzando el mapa sería mentir.
  const makeUplink = (node: RouterNode, parent?: RouterNode) => {
    const isWifi = node.router.backhaul === 'wifi'
    const isSwitch = node.router.roleBadge === 'SW'
    const traffic = subtreeTraffic(node.id)
    const tunnelPeer = tunnelPeerByRouter.get(node.router.id)
    const label = tunnelPeer
      ? tunnelLabel(tunnelPeer)
      : isWifi
      ? 'WiFi uplink'
      : isSwitch
        ? `Switch ${node.router.name}${node.router.lldp ? ' · LLDP' : ''}`
        : `Cable 1G${node.router.lldp ? ' · LLDP' : ''}`
    const from = parent ?? gatewayNode ?? null
    // #2269: enlace inter-sitio cuando la unidad cuelga de la puerta de enlace
    // y su sitio difiere (ambos con sitio no vacío).
    const interSite =
      !!from &&
      node.router.site?.trim() !== '' &&
      from.router.site?.trim() !== '' &&
      node.router.site?.trim() !== from.router.site?.trim()
    let d = ''
    let lx = 0, ly = 0
    let lanchor: 'start' | 'end' = 'start'
    if (from) {
      const edge = pos(from.x, from.y, angleTo(from.x, from.y, node.x, node.y), from.r + 2)
      const dx = node.x - edge.x
      const dy = node.y - edge.y
      d = `M ${edge.x} ${edge.y} C ${edge.x + dx * 0.35} ${edge.y + dy * 0.15}, ${node.x - dx * 0.15} ${node.y - dy * 0.35}, ${node.x} ${node.y}`
      // #2472: al 65% del camino y anclada por el lado hacia el que se aleja
      // del padre, no en el punto medio anclada siempre por la izquierda. Los
      // uplinks salen en abanico desde el mismo centro: en el punto medio las
      // etiquetas caen todas en la misma banda estrecha y el texto de una se
      // mete encima de la vecina. Con cuatro unidades el solape medido eran 7
      // px; con la quinta del segundo sitio, 66, y la portada queda ilegible.
      lx = Math.round(edge.x + dx * 0.65)
      ly = Math.round(edge.y + dy * 0.65)
      lanchor = dx < 0 ? 'end' : 'start'
    }
    links.push({
      // #2439: con túnel, `wifi` se apaga aunque la unidad remota tenga
      // backhaul inalámbrico: ese wifi es el suyo, dentro de su sitio, no la
      // forma en que llega hasta aquí.
      id: `uplink-${node.id}`, kind: 'uplink', wifi: isWifi && !tunnelPeer, interSite, tunnel: !!tunnelPeer,
      d, lx, ly, lanchor,
      label,
      width: isSwitch ? 2 : isWifi ? 2 : 3, ...flowFor(Math.max(traffic, isWifi ? 40 : isSwitch ? 60 : 120)),
      from: from?.id ?? 'internet', to: node.id,
    })
  }
  apNodes.forEach((n) => makeUplink(n))
  switchNodes.forEach((n) => makeUplink(n))
  for (const g of siteGroups) {
    // La raíz sí cuelga del gateway de aquí: ese enlace es el túnel.
    makeUplink(g.root)
    for (const u of g.units) makeUplink(u, g.root)
  }
  // enlaces router → distnode / device-hub / cableado directo
  const distUpstream = (dv: DistNodeView): { x: number; y: number; r: number } | null => {
    if (dv.node.parent) return distNodes.find((n) => n.id === dv.node.parent) ?? null
    return routerById.get(dv.node.routerId) ?? null
  }
  for (const dv of distNodes) {
    const from = distUpstream(dv)
    if (!from) continue
    const edge = pos(from.x, from.y, angleTo(from.x, from.y, dv.x, dv.y), from.r + 2)
    const mid = { x: (edge.x + dv.x) / 2, y: (edge.y + dv.y) / 2 }
    links.push({
      id: `dist-${dv.id}`, kind: 'dist',
      d: `M ${edge.x} ${edge.y} Q ${mid.x + 6} ${mid.y - 6}, ${dv.x} ${dv.y}`,
      lx: 0, ly: 0, label: '',
      width: 2.5, ...flowFor(subtreeTraffic(dv.id), true),
      from: dv.node.parent ?? dv.node.routerId, to: dv.id,
    })
  }
  // #1485/#1495: con semántica del server, el enlace wan-peer llega en
  // topology.links; el chip debe existir ANTES de chipById o el enlace
  // quedaría colgando de un extremo inexistente (pasaba en flotas PPPoE,
  // donde el fallback por IP no casa y solo la semántica conoce el peer).
  if (
    !wanPeerChip && wanPeerDev && gatewayNode &&
    (topology?.links ?? []).some((l) => l.kind === 'wan-peer')
  ) {
    const gwTop = { x: gatewayNode.x, y: gatewayNode.y - gatewayNode.r }
    const mx = (internetNode.x + gwTop.x) / 2
    const my = (internetNode.y + gwTop.y) / 2
    wanPeerChip = { ...mkChip(wanPeerDev, 'internet'), x: mx, y: my }
    chips.push(wanPeerChip)
  }
  const chipById = new Map(chips.map((c) => [c.id, c]))
  const hubPos = (hubId: string): { x: number; y: number; r: number } | null => {
    const rn = routerById.get(hubId)
    if (rn) return { x: rn.x, y: rn.y, r: rn.r }
    const dv = distNodes.find((n) => n.id === hubId)
    if (dv) return { x: dv.x, y: dv.y, r: dv.r }
    const c = chipById.get(hubId)
    if (c) return { x: c.x, y: c.y, r: c.size / 2 }
    return null
  }
  for (const chip of chips) {
    if (chip.isCt || !chip.wired) continue // wifi "va suelto" (sin línea); CTs cuelgan del host
    const hub = hubPos(chip.hubId)
    if (!hub) continue
    const a = angleTo(hub.x, hub.y, chip.x, chip.y)
    const edge = pos(hub.x, hub.y, a, hub.r + 2)
    const dx = chip.x - edge.x
    const dy = chip.y - edge.y
    const c1x = edge.x + dx * 0.5 - dy * 0.1
    const c1y = edge.y + dy * 0.5 + dx * 0.1
    const mbps = deviceHubs.has(chip.id) ? chip.device.trafficMbps + subtreeTraffic(chip.id) : chip.device.trafficMbps
    links.push({
      id: `wired-${chip.id}`, kind: 'wired',
      d: `M ${edge.x} ${edge.y} Q ${c1x} ${c1y}, ${chip.x} ${chip.y}`,
      lx: 0, ly: 0, label: '',
      width: 1.4, ...flowFor(mbps, true),
      from: chip.hubId, to: chip.id,
    })
  }
  // CTs: línea sólida desde el host (su tráfico viaja por el cable del host)
  for (const [hostId, cts] of ctsByHost) {
    const hostChip = chipById.get(hostId)
    if (!hostChip) continue
    for (const ct of cts) {
      links.push({
        id: `wired-${ct.id}`, kind: 'wired',
        d: `M ${hostChip.x} ${hostChip.y + hostChip.size / 2} L ${ct.x} ${ct.y - ct.size / 2}`,
        lx: 0, ly: 0, label: '',
        width: 1.2, ...flowFor(ct.device.trafficMbps, true),
        from: hostId, to: ct.id,
      })
    }
  }
  peerNodes.forEach((node, i) => {
    // #1440: un peer caído no tiene túnel. Sin enlace no hay camino hacia
    // Internet que dibujar (ni paquetes que animar).
    if (!node.peer.active) return
    links.push({
      id: `wg-${node.peer.id}`, kind: 'wg',
      d: wgTunnelPath(node), lx: 0, ly: 0, label: '',
      width: 2, packets: 1, packetDur: WG_DURS[i] ?? 3.2,
      from: node.id, to: 'internet',
    })
  })

  // SPEC-65 D65-3/D65-9 B2: con semántica server-side, la LISTA de enlaces
  // (from/to/kind) la manda el servidor; aquí solo se asigna la geometría
  // (paths, etiquetas, flujo). En canon hay paridad 1:1 con los enlaces
  // derivados localmente (golden test Go), así que se reutiliza la geometría
  // ya calculada; para un enlace sin equivalente local (live con datos que
  // el cálculo local no reproduce) se genera con las mismas reglas visuales.
  if (sem) {
    /** Geometría de un enlace semántico sin equivalente derivado localmente. */
    const semLinkGeometry = (sl: TopoSemLink, wgIdx: number): TopoLink | null => {
      const curveEdge = (a: { x: number; y: number; r: number }, b: { x: number; y: number }) =>
        pos(a.x, a.y, angleTo(a.x, a.y, b.x, b.y), a.r + 2)
      const curve = (a: { x: number; y: number; r: number }, b: { x: number; y: number }): string => {
        const edge = curveEdge(a, b)
        const dx = b.x - edge.x
        const dy = b.y - edge.y
        return `M ${edge.x} ${edge.y} Q ${edge.x + dx * 0.5 - dy * 0.1} ${edge.y + dy * 0.5 + dx * 0.1}, ${b.x} ${b.y}`
      }
      switch (sl.kind) {
        case 'wan': {
          if (!gatewayNode || sl.to !== gatewayNode.id) return null
          return {
            id: 'wan', kind: 'wan',
            d: 'M 500 92 C 500 122, 500 162, 500 208',
            lx: 518, ly: 162, label: `Fibra ${wan.plan} · ${wan.latencyMs} ms`,
            width: 3, ...flowFor(600),
            from: sl.from, to: sl.to,
          }
        }
        case 'wan-peer': {
          // #1485/#1495: el chip ya se creó antes de chipById; aquí solo se
          // dibuja el enlace Internet↔chip que emite la semántica.
          if (!gatewayNode || !wanPeerChip) return null
          const a = pos(internetNode.x, internetNode.y, angleTo(internetNode.x, internetNode.y, wanPeerChip.x, wanPeerChip.y), internetNode.r + 2)
          return {
            id: 'wan-peer', kind: 'wan-peer',
            d: `M ${a.x} ${a.y} L ${wanPeerChip.x} ${wanPeerChip.y}`,
            lx: 0, ly: 0, label: '',
            width: 1.5, ...flowFor(30),
            from: 'internet', to: wanPeerChip.id,
          }
        }
        case 'uplink': {
          const i = apNodes.findIndex((n) => n.id === sl.to)
          const node = i >= 0 ? apNodes[i] : routerById.get(sl.to)
          if (!node) return null
          const isWifi = node.router.backhaul === 'wifi'
          // #1321: el enlace dice la velocidad real si el padre la midió en
          // esa boca y el puerto por el que entra; sin dato, "1G" genérico.
          const speedText = sl.speedMbps && sl.speedMbps > 0
            ? (sl.speedMbps >= 1000
              ? `${(sl.speedMbps / 1000).toFixed(sl.speedMbps % 1000 === 0 ? 0 : 1)} Gbps`
              : `${sl.speedMbps} Mbps`)
            : '1G'
          const portSuffix = sl.port ? ` · ${sl.port}` : ''
          // #2439: si la unidad está al otro extremo de un túnel de sitio, el
          // enlace lo dice. La velocidad medida en la boca del padre no aplica
          // aquí: no hay boca, y "Cable 1G" era falso de cabo a rabo.
          const tunnelPeer = tunnelPeerByRouter.get(node.router.id)
          const label = tunnelPeer
            ? tunnelLabel(tunnelPeer)
            : isWifi ? 'WiFi uplink' : `Cable ${speedText}${evidenceTag(sl.evidence)}${portSuffix}`
          // #1047: el padre lo decide la semántica (FDB del switch cuando no
          // hay LLDP); solo se cae al gateway si el server no lo resolvió.
          // #1060: el padre puede ser un distnode (círculo inferido/gestionado):
          // el uplink sale del círculo, no del router.
          const from =
            routerById.get(sl.from) ??
            distNodes.find((n) => n.id === sl.from) ??
            gatewayNode ??
            null
          const d = from ? curve(from, node) : ''
          // #2269: enlace inter-sitio (ambos extremos routers con sitio distinto).
          const fromRouter = routerById.get(sl.from)
          const interSite =
            !!fromRouter &&
            !!node.router.site?.trim() &&
            !!fromRouter.router.site?.trim() &&
            node.router.site?.trim() !== fromRouter.router.site?.trim()
          // #1279: el uplink generado (sin equivalente local) ponía la
          // etiqueta en (0,0) y se amontonaba arriba a la izquierda del
          // mapa; va en el punto medio del enlace, como makeUplink.
          const edge = from ? curveEdge(from, node) : null
          // #2472: la etiqueta va al 65% del camino hacia su unidad, no en el
          // punto medio. Los uplinks salen en abanico desde el mismo centro,
          // así que cuanto más lejos del vértice se pongan las etiquetas, más
          // separadas quedan entre sí; en el punto medio caían todas en la
          // misma banda estrecha.
          const lt = 0.65
          return {
            id: `uplink-${node.id}`, kind: 'uplink', wifi: isWifi && !tunnelPeer, interSite, tunnel: !!tunnelPeer,
            d,
            lx: edge ? Math.round(edge.x + (node.x - edge.x) * lt) : 0,
            ly: edge ? Math.round(edge.y + (node.y - edge.y) * lt) : 0,
            lanchor: edge && node.x < edge.x ? 'end' : 'start',
            label,
            width: isWifi ? 2 : 3, ...flowFor(Math.max(subtreeTraffic(node.id), isWifi ? 40 : 120)),
            from: sl.from, to: sl.to,
          }
        }
        case 'dist': {
          const dv = distNodes.find((n) => n.id === sl.to)
          const from = routerById.get(sl.from) ?? distNodes.find((n) => n.id === sl.from)
          if (!dv || !from) return null
          const edge = pos(from.x, from.y, angleTo(from.x, from.y, dv.x, dv.y), from.r + 2)
          const mid = { x: (edge.x + dv.x) / 2, y: (edge.y + dv.y) / 2 }
          return {
            id: `dist-${dv.id}`, kind: 'dist',
            d: `M ${edge.x} ${edge.y} Q ${mid.x + 6} ${mid.y - 6}, ${dv.x} ${dv.y}`,
            lx: 0, ly: 0, label: '',
            width: 2.5, ...flowFor(subtreeTraffic(dv.id), true),
            from: sl.from, to: sl.to,
          }
        }
        case 'wired': {
          const chip = chipById.get(sl.to)
          const hub = hubPos(sl.from)
          if (!chip || !hub) return null
          const mbps = deviceHubs.has(chip.id) ? chip.device.trafficMbps + subtreeTraffic(chip.id) : chip.device.trafficMbps
          return {
            id: `wired-${chip.id}`, kind: 'wired',
            d: curve(hub, chip),
            lx: 0, ly: 0, label: '',
            width: chip.isCt ? 1.2 : 1.4, ...flowFor(mbps, true),
            from: sl.from, to: sl.to,
          }
        }
        case 'wg': {
          const pn = peerNodes.find((p) => p.id === sl.from)
          // #1440: sin túnel no hay enlace que dibujar.
          if (!pn || !pn.peer.active) return null
          return {
            id: `wg-${pn.peer.id}`, kind: 'wg',
            d: wgTunnelPath(pn), lx: 0, ly: 0, label: '',
            width: 2, packets: 1, packetDur: WG_DURS[wgIdx] ?? 3.2,
            from: sl.from, to: sl.to,
          }
        }
      }
    }
    const derivedByKey = new Map(links.map((l) => [`${l.kind}|${l.from}|${l.to}`, l] as const))
    const semLinks: TopoLink[] = []
    let wgIdx = 0
    for (const sl of sem.links) {
      // #2347: un enlace wg a un peer oculto no se pinta (ni por la via
      // derivada ni por la semantica del servidor).
      if (sl.kind === 'wg' && !peerNodes.some((p) => p.id === sl.from)) continue
      const key = `${sl.kind}|${sl.from}|${sl.to}` as const
      const hit = derivedByKey.get(key)
      if (hit) {
        semLinks.push(hit)
        derivedByKey.delete(key)
        if (sl.kind === 'wg') wgIdx++
        continue
      }
      const gen = semLinkGeometry(sl, sl.kind === 'wg' ? wgIdx++ : 0)
      if (gen) semLinks.push(gen)
    }
    links.length = 0
    links.push(...semLinks)
    // #1279: dos semLinks sobre la misma pareja de nodos (enlace real +
    // huérfano) dibujaban ambos sus etiquetas en el mismo punto y se
    // solapaban; una sola etiqueta por pareja de nodos, la primera.
    const labeledPair = new Set<string>()
    for (const l of links) {
      if (!l.label) continue
      const pair = l.from < l.to ? `${l.from}|${l.to}` : `${l.to}|${l.from}`
      if (labeledPair.has(pair)) {
        l.label = ''
      } else {
        labeledPair.add(pair)
      }
    }
  }

  // #2343: enlaces de los WAN de respaldo. Van despues de la reconciliacion
  // semantica porque el servidor solo conoce el enlace 'wan' principal; asi
  // no los absorbe el mapa derivadoByKey (misma pareja internet->gateway).
  if (gatewayNode) {
    wanBackups.forEach((u, i) => {
      const dir = i % 2 === 0 ? -1 : 1
      const off = 34 + Math.floor(i / 2) * 22
      const start = pos(internetNode.x, internetNode.y, 90 - dir * off, internetNode.r + 4)
      const end = pos(gatewayNode.x, gatewayNode.y, 270 + dir * off, gatewayNode.r)
      const my = Math.round((start.y + end.y) / 2)
      const state = u.active ? 'Active' : u.up ? 'Idle' : 'Down'
      links.push({
        id: `wan-backup-${i + 1}`, kind: 'wan',
        d: `M ${start.x} ${start.y} C ${start.x + dir * 38} ${my}, ${end.x + dir * 38} ${my}, ${end.x} ${end.y}`,
        lx: Math.round((start.x + end.x) / 2) + dir * 46, ly: my,
        label: '', labelKey: `topology.links.wanBackup${state}`, labelVars: { name: u.name },
        width: 2, ...flowFor(0, !!u.active),
        wanInactive: !u.active,
        from: 'internet', to: gatewayNode.id,
      })
    })
  }

  /** Guardrail de rendimiento: máx ~60 paquetes simultáneos (mockup) */
  let totalPackets = links.reduce((acc, l) => acc + l.packets, 0)
  if (totalPackets > 60) {
    for (const l of [...links].sort((a, b) => b.packets - a.packets)) {
      if (totalPackets <= 60) break
      const cut = Math.min(l.packets - 1, totalPackets - 60)
      if (cut > 0) {
        l.packets -= cut
        totalPackets -= cut
      }
    }
  }

  /** Enlaces activos de la red: WAN + uplinks + distribución (dist-*) + el
   *  cable de cada host hipervisor (wired-<host>) — sin túneles WG. Cuadra
   *  con las filas físicas de la LinksTable (D7); la única fila no contada
   *  es el túnel WireGuard (se muestra aparte, tone 'tunnel'). */
  const activeLinkCount = links.filter(
    (l) =>
      l.kind === 'wan' ||
      l.kind === 'uplink' ||
      l.kind === 'dist' ||
      (l.kind === 'wired' && hypervisorHosts.has(l.to)),
  ).length

  // Tabla de backhauls (topology.md §④)
  /**
   * Nombre del equipo del que cuelga un dispositivo, resuelto por el mismo
   * hubOf que usa el mapa: un nodo de distribución (switch, AP, hipervisor),
   * otro dispositivo que hace de hub, o el router. Nada de asumir el router:
   * el host Proxmox cuelga del switch y la tabla lo anunciaba colgando del
   * OpenWrt, que es el enlace de más arriba, no el suyo.
   */
  const hubNameOf = (d: Device): string => {
    const id = hubOf(d)
    const dn = distById.get(id)
    if (dn) return dn.name ?? dn.ip ?? id
    const rn = routerById.get(id)
    if (rn) return rn.router.name
    return deviceById.get(id)?.name ?? id
  }
  /**
   * Velocidad de un enlace, o "—" si nadie la ha medido. La tabla escribía
   * "1 Gbps" en toda fila de distribución y "866 Mbps PHY · −58 dBm" en un
   * uplink wifi sin tener el dato de ninguno de los dos: números inventados
   * con aspecto de medida. Hoy solo el controlador reporta velocidad real
   * (la negociada en su boca) y solo eso se pinta.
   */
  const linkSpeed = (mbps?: number): string => {
    if (!mbps || mbps <= 0) return '—'
    return mbps >= 1000 ? `${(mbps / 1000).toFixed(mbps % 1000 === 0 ? 0 : 1)} Gbps` : `${mbps} Mbps`
  }
  const backhauls: BackhaulRow[] = []
  // #1063: la columna A de un uplink debe nombrar al padre REAL que dice la
  // semántica server-side (sem.links kind 'uplink': from = id de router o de
  // distnode, p. ej. el padre aprendido por FDB #1047/#1060), no siempre el
  // gateway. Sin semántica o sin match → gateway (comportamiento de siempre,
  // demo incluido).
  const uplinkSemByNodeId = new Map<string, TopoSemLink>()
  // #1384: velocidad del cable de un dispositivo cuando el padre la midió
  // en esa boca (server, fillWiredSpeeds: p. ej. los hipervisores en las
  // bocas a 2,5 G del switch gestionado, aunque el device no traiga
  // speedMbps de ningún controlador).
  const wiredSemSpeedByTo = new Map<string, number>()
  if (sem) {
    for (const sl of sem.links) {
      if (sl.kind === 'uplink') uplinkSemByNodeId.set(sl.to, sl)
      if (sl.kind === 'wired' && sl.speedMbps && sl.speedMbps > 0) wiredSemSpeedByTo.set(sl.to, sl.speedMbps)
    }
  }
  const uplinkParentName = (nodeId: string): string => {
    const fromId = uplinkSemByNodeId.get(nodeId)?.from
    if (fromId) {
      const rn = routerById.get(fromId)
      if (rn) return rn.router.name
      const dn = distById.get(fromId) ?? distNodes.find((n) => n.id === fromId)?.node
      if (dn) return dn.name ?? dn.ip ?? dn.id
    }
    return gatewayNode?.router.name ?? ''
  }
  // #1321: puerto (y velocidad si el padre la midió) del uplink de una
  // unidad, desde la semántica server-side; "—" honesta si no hay dato.
  const uplinkPortSuffix = (nodeId: string): string => {
    const port = uplinkSemByNodeId.get(nodeId)?.port
    return port ? ` · ${port}` : ''
  }
  const uplinkSpeed = (nodeId: string): string =>
    linkSpeed(uplinkSemByNodeId.get(nodeId)?.speedMbps)
  // #1384: ping del enlace = latencia sondeada del equipo destino (ms, un
  // decimal bajo 10 ms para que se aprecien las LAN); "—" sin sonda.
  const fmtPing = (ms?: number): string => {
    if (ms == null || ms < 0) return '—'
    if (ms === 0) return '<1 ms'
    return ms < 10 ? `${ms.toFixed(1)} ms` : `${Math.round(ms)} ms`
  }
  if (gatewayNode) {
    backhauls.push({
      id: 'wan', a: gatewayNode.router.name, b: 'Internet', kind: 'wan',
      type: wan.connectionType ? `topology.links.${wan.connectionType}Wan` : 'topology.links.fiberWan', speed: wan.plan,
      ping: fmtPing(wan.latencyMs), signal: '—',
      tone: 'ok', statusLabel: 'common.status.online',
      spark: gatewayNode.router.sparkline, sparkColor: COLOR.accent,
    })
    // #2343: una fila por WAN de respaldo, con su estado real (activa, en
    // espera o caida); el trafico de esa conexion no se mide, "—".
    wanBackups.forEach((u, i) => {
      const active = !!u.active
      const down = !u.up
      backhauls.push({
        id: `wan-backup-${i + 1}`, a: gatewayNode.router.name, b: 'Internet', kind: 'wan',
        type: 'topology.links.backupWan',
        speed: u.name,
        ping: '—', signal: '—',
        tone: active ? 'ok' : down ? 'danger' : 'warn',
        statusLabel: active
          ? 'routerDetail.multiWan.active'
          : down
            ? 'routerDetail.multiWan.offline'
            : 'routerDetail.multiWan.standby',
        spark: gatewayNode.router.sparkline, sparkColor: active ? COLOR.accent : COLOR.warn,
      })
    })
  }
  /**
   * Fila de uplink de una unidad de flota.
   *
   * `padre` solo se pasa para las unidades de un sitio remoto: ahí el padre no
   * es el gateway de aquí sino la raíz de SU sitio, y `uplinkParentName` cae
   * al gateway cuando la semántica no dice otra cosa, que es lo que pasa con
   * una flota repartida.
   */
  const filaUplink = (node: RouterNode, padre?: RouterNode) => {
    // #1384: el uplink lo lista TODA unidad de flota no-gateway, no solo los
    // APs: el switch gestionado (roleBadge SW) también cuelga del gateway y
    // su enlace (p. ej. Flint2 <-> KP-9000 a 2,5 Gbps) estaba en el mapa y
    // en la semántica pero no en la tabla. No hay duplicado con el bucle
    // 'dist' de abajo: la sombra distnode del switch se absorbe server-side
    // (#1374/#1376) y no llega en distributionNodes.
    const isWifi = node.router.backhaul === 'wifi'
    // #2439: la unidad al otro extremo de un túnel no llega por un cable ni
    // por el wifi de esta casa. La tabla decía "Cable" con una velocidad
    // medida en una boca que no existe.
    const tunnelPeer = tunnelPeerByRouter.get(node.router.id)
    backhauls.push({
      id: `uplink-${node.id}`,
      a: padre ? padre.router.name : `${uplinkParentName(node.id)}${uplinkPortSuffix(node.id)}`,
      b: node.router.name,
      kind: 'uplink',
      type: tunnelPeer ? 'topology.links.siteTunnel' : isWifi ? 'topology.links.wifiUplink' : 'common.cable',
      // El contrato no trae señal del backhaul de un AP, así que no se
      // afirma ninguna. La velocidad sí cuando el padre la midió en esa
      // boca (#1321); "—" si nadie la midió. El tono sí es información
      // real: un enlace por wifi merece mirarse más que uno por cable.
      // #2439: por un túnel no hay boca negociada que enseñar, así que la
      // velocidad se calla en vez de inventarse. El tono es el mismo que el de
      // un peer (tunnel/danger): lo que importa de un sitio remoto es si el
      // túnel está en pie.
      speed: tunnelPeer ? '—' : uplinkSpeed(node.id),
      ping: fmtPing(node.router.latencyMs),
      signal: '—',
      tone: tunnelPeer ? (tunnelPeer.active ? 'tunnel' : 'danger') : isWifi ? 'warn' : 'ok',
      statusLabel: tunnelPeer
        ? (tunnelPeer.active ? 'common.status.online' : 'common.status.offline')
        : isWifi ? 'common.status.warn' : 'common.status.online',
      spark: node.router.sparkline,
      sparkColor: tunnelPeer && !tunnelPeer.active ? COLOR.danger : isWifi ? COLOR.warn : COLOR.accent,
    })
  }
  for (const node of [...apNodes, ...switchNodes]) filaUplink(node)
  // #2438: las unidades de un sitio remoto también. Al agruparlas fuera de
  // `apNodes` (primera mitad de la issue) se cayeron de esta tabla sin que
  // nadie lo notara, y con ellas el ÚNICO sitio donde se lee que el túnel de
  // una sede está caído: en el mapa es una arista de color, aquí es una fila
  // con su estado. Medido en el escenario de dos sitios: 7 filas antes de
  // etiquetar los sitios, 3 después.
  for (const g of siteGroups) {
    filaUplink(g.root) // su uplink es el túnel hasta aquí
    for (const u of g.units) filaUplink(u, g.root)
  }
  // D7: enlaces de distribución — el mapa ya los dibuja (dist-*) y
  // activeLinkCount los cuenta; la tabla también los lista.
  for (const dv of distNodes) {
    const parent = dv.node.parent ? distNodes.find((n) => n.id === dv.node.parent) : undefined
    const rn = routerById.get(dv.node.routerId)
    if (!parent && !rn) continue
    const a = parent ? (parent.node.name ?? parent.node.ip ?? '') : (rn?.router.name ?? '')
    const spark = rn?.router.sparkline ?? []
    if (dv.node.kind === 'managed') {
      // La procedencia es LLDP solo si el router vio el anuncio; una caja que
      // solo conoce un integrador llevaba "LLDP" y el tipo "switch".
      const via = dv.node.lldp ? 'LLDP' : (dv.node.source ? dv.node.source.toUpperCase() : '')
      backhauls.push({
        id: `dist-${dv.id}`, a,
        b: [dv.node.name, dv.node.ip, via, dv.node.portLabel ?? dv.node.port].filter(Boolean).join(' · '),
        kind: 'dist', type: dv.node.role === 'ap' ? 'topology.links.managedAp' : 'topology.links.managedSwitch',
        speed: linkSpeed(dv.node.speedMbps), ping: fmtPing(rn?.router.latencyMs), signal: '—',
        tone: 'ok', statusLabel: 'common.status.online',
        spark, sparkColor: COLOR.accent,
      })
    } else {
      backhauls.push({
        id: `dist-${dv.id}`, a,
        b: '', bKey: 'topology.links.inferredSwitch', bVars: { port: dv.node.portLabel ?? dv.node.port },
        kind: 'dist', type: 'common.cable',
        speed: linkSpeed(dv.node.speedMbps), ping: fmtPing(rn?.router.latencyMs), signal: '—',
        tone: 'ok', statusLabel: 'common.status.online',
        spark, sparkColor: COLOR.ok,
      })
    }
  }
  // D7: cable del hipervisor (host con sus CTs/VMs anidados).
  for (const dn of distributionNodes.filter((n) => n.kind === 'hypervisor' && n.hostDeviceId)) {
    const host = deviceById.get(dn.hostDeviceId!)
    if (!host) continue
    // La boca la manda el DEVICE, no el nodo: el nodo se crea con lo que el
    // host tenía al sellar Proxmox y los sellos posteriores (UniFi) afinan
    // la del device — nombre de boca incluido.
    const port = host.portLabel ?? host.port ?? dn.portLabel ?? dn.port
    backhauls.push({
      id: `wired-${host.id}`, a: hubNameOf(host),
      b: [host.name, port, `${ctCountByHost.get(host.id) ?? 0} CT`].filter(Boolean).join(' · '),
      kind: 'wired', type: 'topology.links.hypervisorCable',
      // #1384: primero la boca medida por el padre en este sondeo (sem
      // wired, fillWiredSpeeds); si no, el sello del controlador en el
      // device; si ninguno, "—" honesta.
      speed: linkSpeed(wiredSemSpeedByTo.get(host.id) ?? host.speedMbps), ping: '—', signal: '—',
      tone: 'ok', statusLabel: 'common.status.online',
      spark: host.sparkline, sparkColor: COLOR.ok,
    })
  }
  // La tabla canónica muestra un único túnel (el más reciente): el primer
  // peer ACTIVO; si no hay ninguno, el primero configurado, ya marcado caído
  // (#1440: antes se pintaba como "activo" aunque estuviera sin handshake).
  const backhaulPeer = peerNodes.find((n) => n.peer.active) ?? peerNodes[0]
  if (backhaulPeer) {
    const node = backhaulPeer
    const device = devices.find((d) => d.id === node.peer.id)
    backhauls.push({
      id: `wg-${node.peer.id}`, a: 'Internet', b: node.peer.name, kind: 'wg',
      type: 'WireGuard', speed: '—', ping: '—', signal: '—',
      tone: node.peer.active ? 'tunnel' : 'danger',
      statusLabel: node.peer.active ? 'common.active' : 'topology.peer.down',
      spark: device?.sparkline ?? [0, 0], sparkColor: node.peer.active ? COLOR.tunnel : COLOR.danger,
    })
  }

  const activePeerCount = activePeers.length
  const totalPeerCount = wireguard.peers.length

  // Adyacencia (hover: atenuar nodos no relacionados)
  const adjacency = new Map<string, { nodes: Set<string>; links: Set<string> }>()
  const ensure = (id: string) => {
    let entry = adjacency.get(id)
    if (!entry) {
      entry = { nodes: new Set([id]), links: new Set() }
      adjacency.set(id, entry)
    }
    return entry
  }
  for (const link of links) {
    ensure(link.from).nodes.add(link.to)
    ensure(link.from).links.add(link.id)
    ensure(link.to).nodes.add(link.from)
    ensure(link.to).links.add(link.id)
  }
  const relatedTo = (nodeId: string) =>
    adjacency.get(nodeId) ?? { nodes: new Set([nodeId]), links: new Set<string>() }

  // #2438: el recinto se mide sobre lo ya colocado (unidades, sus etiquetas y
  // sus clientes), no sobre una caja fija: un sitio con tres cacharros y otro
  // con treinta no ocupan lo mismo, y una caja de tamaño único mentiría sobre
  // uno de los dos.
  const MARGEN_SITIO = 30
  const siteGroupsOut: SiteGroup[] = siteGroups.map((g) => {
    const idsDelSitio = new Set(g.nodes.map((n) => n.id))
    const xs: number[] = []
    const ys: number[] = []
    for (const n of g.nodes) {
      xs.push(n.x - n.r, n.x + n.r)
      ys.push(n.y - n.r, n.y + n.r, n.label.y + 6)
    }
    for (const c of chips) {
      if (!idsDelSitio.has(c.hubId)) continue
      xs.push(c.x - c.size, c.x + c.size)
      ys.push(c.y - c.size, c.y + c.size)
    }
    const x = Math.min(...xs) - MARGEN_SITIO
    const y = Math.min(...ys) - MARGEN_SITIO
    return { ...g, bbox: { x, y, w: Math.max(...xs) + MARGEN_SITIO - x, h: Math.max(...ys) + MARGEN_SITIO - y } }
  })

  return {
    gatewayNode,
    apNodes,
    switchNodes,
    siteGroups: siteGroupsOut,
    remoteSiteNames,
    hiddenSiteNames,
    routerNodes,
    internetNode,
    modemNode,
    peerNodes,
    hiddenPeers,
    tunnelPeerByRouter,
    chips,
    distNodes,
    ctsByHost,
    ctCountByHost,
    hypervisorSourceByHost,
    hypervisorHosts,
    ringRadii,
    ringOverflowChips,
    links,
    totalPackets,
    activeLinkCount,
    backhauls,
    activePeerCount,
    totalPeerCount,
    wan,
    relatedTo,
  }
}
