/**
 * NetPulse — Tipos de dominio (canon design.md §11 / api-contract.md).
 * Son la forma JSON exacta que sirve el backend (`/api/*`): mismos nombres
 * de campo en camelCase, sin capa de mapeo. `mock.ts` re-exporta estos tipos
 * para no romper imports existentes.
 */

// ---------------------------------------------------------------------------
// Tipos base
// ---------------------------------------------------------------------------

export type Status = 'online' | 'warn' | 'offline' | 'paused'
export type TimeRange = '1h' | '24h' | '7d' | '30d'

export interface Router {
  id: string
  /** Nombre corto (UI): "Gateway", "Salón"… */
  name: string
  /** Modelo completo: "GL.iNet Flint 2 (GL-MT6000)" */
  model: string
  /** Modelo corto para captions: "GL.iNet Flint 2" */
  modelShort: string
  role: string
  /** Pill de rol: "Principal" | "AP" | "SW" | "EXT" | "modem" */
  roleBadge: 'Principal' | 'AP' | 'SW' | 'EXT' | 'modem'
  ip: string
  /** MAC del bridge br-lan (live) */
  mac?: string
  /** Descripción del firmware (live, system board) */
  firmware?: string
  /** Versión objetivo configurada por el admin (issue #241). Ausente si no se configura. */
  firmwareTarget?: string
  /** true = el firmware instalado no cumple el target configurado (live). */
  firmwareOutdated?: boolean
  /** #2346: serie OpenWrt instalada (p. ej. "24.10") cuando ya no recibe
   *  parches de seguridad. Ausente = serie soportada o desconocida. */
  firmwareSeriesEol?: string
  /** Router configurado para funcionar solo con agente (sin SSH). */
  agentOnly?: boolean
  /** #1085: unidad pausada (no se sondea ni alerta; insignia "paused"). */
  disabled?: boolean
  /** Tipo de dispositivo: "glinet"|"openwrt"|"managed-switch"|"external". */
  type?: string
  /** #2269: sitio de la unidad (etiqueta libre). Ausente si no configurado. */
  site?: string
  /** #2343: conexiones a Internet de la unidad y cuál lleva el tráfico.
   *  Ausente si la unidad no lo reporta; la topología pinta los uplinks de
   *  respaldo cuando hay dos o más. */
  multiWan?: MultiWanInfo
  /** #1757: bridge VLAN filtering por puerto (id, tagged, pvid y nombre de
   *  LuCI). La topología cruza el puerto del cliente con esta lista para
   *  etiquetar su VLAN. Ausente si la unidad no lo reporta. */
  vlans?: VlanPort[]
  /** #1917: vía que produjo el inventario ("agent"|"external"|"snmp"|"ssh").
   *  Ausente si la unidad no tiene sondeo del que sacarlo. */
  inventorySource?: string
  /** #1917: cómo está configurada la unidad. "auto" (default), "agent" (solo
   *  agente, sin SSH) o "ssh" (nunca esperar agente). */
  inventoryMode?: string
  /** #1917: epoch ms del sondeo que produjo ese inventario. */
  inventoryAt?: number
  status: Status
  /** Salud 0–100 */
  health: number
  /**
   * #603: el router responde pero su host key SSH no casa con la registrada.
   * La conexión se rechaza (posible MITM) hasta que el admin confirme el
   * re-onboard explícito (POST /api/routers/{id}/accept-host-key).
   */
  hostKeyChanged?: boolean
  /**
   * #1703: motivo de caída de una unidad empujada por una integración
   * (p. ej. RouterOS): código estable que la UI traduce a texto. Solo llega
   * con la unidad offline/unreachable y con integración detrás.
   */
  statusReason?: string
  /** #1703: último error crudo del pusher, para el tooltip del motivo. */
  statusReasonMsg?: string
  /**
   * #441: false cuando la fuente del router no puede reportar métricas de
   * sistema (switch SNMP o pusher beacon/scraper). En ese caso cpu/ram/temp
   * llegan a null y la UI no los pinta. Ausente = disponibles.
   */
  vitalsAvailable?: boolean
  /**
   * #661: true si el router se sondea por SNMP. Distingue un managed-switch
   * sondeado por SNMP (reporta contadores de bytes → la gráfica se pinta en
   * bps) de un beacon/external que solo reporta tramas (fps).
   */
  snmpEnabled?: boolean
  cpu: number | null // %
  ram: number | null // %
  temp: number | null // °C
  uptime: string
  clients: number
  /**
   * Clientes online por banda (2.4/5/6 GHz + cable), issue #645. Live lo envía
   * el server (misma fuente que `clients`); en demo no viaja en el Router.
   */
  bandSplit?: { band24: number; band5: number; band6: number; cable: number }
  /**
   * #2517: la unidad tiene radios WiFi según el último sondeo conocido (no
   * depende de los clientes). Ausente = sin dato todavía.
   */
  hasWifi?: boolean
  /** Métrica en umbral (se pinta --warn), p. ej. 'temp' en Patio */
  hotMetric?: 'cpu' | 'ram' | 'temp'
  /** Umbral efectivo de temperatura alta (°C) resuelto para este router (issue #716). */
  tempThreshold?: number
  /**
   * Backhaul del AP (C1): 'wifi' = uplink inalámbrico (se dibuja dashed
   * ámbar); 'cable'/ausente = cableado o desconocido.
   */
  backhaul?: 'cable' | 'wifi'
  /**
   * El AP se anuncia por LLDP en el puerto del uplink (C2): el frontend
   * añade el sufijo "· LLDP" a la etiqueta del enlace. Ausente = sin dato.
   */
  lldp?: LldpInfo | null
  /** Sparkline de tráfico 24h (Mbps, 24 puntos) */
  sparkline: number[]
  /**
   * Latencia sondeada de la unidad en ms (#1384): ping unidad→gateway en
   * no-gateway, latencia WAN en el gateway. Ausente si la fuente no la
   * sondea (agent-only/external/SNMP): la tabla de enlaces pinta "—".
   */
  latencyMs?: number
  /**
   * #1369: aviso de config subóptima del lldpd del router, reportado por el
   * agente. Código estable ("lldpd-bridge-only"); se traduce en la UI.
   * Ausente = sin aviso.
   */
  lldpHint?: string
  /**
   * #2314: versión del kernel en ejecución (osrelease leído por el agente).
   * Ausente cuando la fuente no lo reporta (desconocido).
   */
  kernel?: string
  /** #2269 fase 2: interfaz que lleva la ruta por defecto (salida a Internet). */
  defaultRoute?: string
  /**
   * #2314: true si el kernel de la unidad queda por debajo del fix de alguna
   * CVE conocida (badge en la flota). Ausente cuando el kernel se desconoce.
   */
  securityAdvisory?: boolean
  /** #2270: subred LAN normalizada ("192.168.1.0/24"), vacia si no se conoce. */
  lanSubnet?: string
  /** #2270: otras unidades de sitio distinto que comparten esa subred. */
  subnetShared?: string[]
  /**
   * #2271: pilas de túnel activas detectadas en la unidad
   * (wireguard|tailscale|zerotier|openvpn|tor). Ausente con agentes antiguos
   * o sin pilas. La UI avisa solo con más de una.
   */
  tunnels?: string[]
  /**
   * #2271: pila dueña de la ruta por defecto cuando sale por una interfaz de
   * túnel. Vacía/ausente si no la hay o no es de túnel.
   */
  tunnelDefault?: string
}

/** #2314: una CVE conocida cuyo fix el kernel de la unidad aún no alcanza.
 *  La sirve el backend en `GET /api/routers/{id}` (securityAdvisories). */
export interface SecurityAdvisory {
  id: string
  title: string
  url: string
  description: string
}

export interface WanInfo {
  plan: string
  downMbps: number
  upMbps: number
  latencyMs: number
  lossPct: number
  publicIp: string
  isp: string
  /**
   * #2371: tipo de conexión declarado por el admin (fiber, cable, dsl,
   * cellular, satellite, fixed-wireless, other). Ausente = sin configurar;
   * la UI no pinta etiqueta de tipo en ese caso.
   */
  connectionType?: string
  peakTodayMbps: number
  peakTodayTime: string
  avgDownMbps: number
  total24h: number // bytes; se formatea en cliente con el locale activo (#899)
  /**
   * #2047: resumen por rango ("1h", "24h", "7d", "30d"). Existe para que las
   * cifras de debajo de la gráfica sigan al rango seleccionado. `samples` = 0
   * significa que ese rango no tiene datos y no se pinta cifra.
   */
  rangeStats?: Record<string, { peakMbps: number; avgMbps: number; totalBytes: number; samples: number; lossPct?: number }>
  /** Conexión WAN real (issue #276), solo live: protocolo, gateway, DNS. */
  proto?: string
  gateway?: string
  dns?: string[]
  /**
   * #2418: interfaz de cuyos contadores salen las cifras de tráfico. Con PPPoE
   * es la boca física y no el device lógico, porque con flow offloading por
   * hardware solo la boca cuenta la bajada. Se enseña porque esa boca puede
   * llevar más VLANs que la de internet. Ausente = el origen no lo reporta.
   */
  rateIface?: string
  /** IPv6 global del uplink (#2226). Ausente si el origen no la reporta. */
  ipv6?: string
  /** Velocidad contratada declarada por el admin (Mbps, issue #151). Ausente si no configurada. */
  contractDownMbps?: number
  contractUpMbps?: number
  /** Última medición real del speedtest (issue #511). Ausente sin tests. */
  speedtestDownMbps?: number
  speedtestUpMbps?: number
  /** Unix ms de la última medición. */
  speedtestTsMs?: number
  speedtestServer?: string
}

export interface TrafficPoint {
  /** Etiqueta del eje X ("14:00", "Lun", "12 nov"…) */
  t: string
  down: number // Mbps
  up: number // Mbps
}

export interface HealthScore {
  score: number
  label: 'Excelente' | 'Bueno' | 'Atención'
  caption: string
  note: string
  breakdown: { label: string; delta: number }[]
  // noData (#2450): no hay fuente para esa dimensión, así que no hay nota.
  // La barra se pinta neutra y sin cifra en vez de un 100 que nadie midió.
  subscores?: { key: string; label: string; score: number; noData?: boolean }[]
}

export interface AdGuardStats {
  scheme?: 'http' | 'https'
  host: string
  port: number
  status: 'active' | 'inactive'
  queries24h: number
  blocked24h: number
  blockedPct: number
  trackersBlocked: number
  dnsLatencyMs: number
  clientsUsing: number
  clientsTotal: number
  topBlocked: { domain: string; count: number }[]
  filterLists: number
  rules: number
}

export type PeerType = 'movil' | 'portatil' | 'tablet' | 'sitio' | 'desconocido'

/**
 * Rol de infraestructura sellado server-side (SPEC-65 D65-2):
 * "hypervisor" (host Proxmox/VMware/…), "ct" (CT/VM anidado bajo un
 * hipervisor), "vm" (máquina virtual: solo el inventario del hipervisor
 * distingue una VM de un contenedor), "managed-switch" (switch con gestión
 * identificado por LLDP),
 * "ap" (punto de acceso gestionado, reportado por su controlador).
 */
export type DeviceInfra = 'hypervisor' | 'ct' | 'vm' | 'managed-switch' | 'ap'

export interface WGPeer {
  id: string
  /**
   * Identificador estable del peer (#1441): su clave pública en base64url sin
   * padding. `id` sale del equipo que casó por IP del túnel o de `peer-<idx>`,
   * así que cambia con el tiempo y no sirve como clave de persistencia.
   */
  key: string
  name: string
  type: PeerType
  tunnelIp: string
  active: boolean
  /** Marcado por el admin como urgente (#1441): sus caídas avisan y sus
   *  slots van primero en el mapa. Persistido en el servidor por `key`. */
  urgent: boolean
  lastHandshake: string
  rx: string
  tx: string
  /** #2439: redes que enruta el peer, normalizadas igual que `Router.lanSubnet`
   *  (forma enmascarada). Un cliente que solo trae su dirección de túnel llega
   *  sin ellas, así que la lista vacía es el caso normal de un móvil. */
  networks?: string[]
  /** #2439: unidad de la flota al otro extremo del túnel, resuelta en el
   *  servidor casando `networks` con la LAN de cada unidad. Vacío si el otro
   *  extremo no es una unidad conocida, o si la subred está duplicada y no se
   *  puede afirmar cuál de las dos es. */
  siteRouterId?: string
}

export interface WireGuardStats {
  interface: string
  subnet: string
  status: 'active' | 'inactive'
  peers: WGPeer[]
  /**
   * #2017: suma de los contadores de los peers del túnel, formateada por el
   * servidor. Es acumulada desde que el túnel arrancó: WireGuard no expone
   * ventanas y sus contadores de interfaz no se mueven. Ausente si no hay
   * peers sondeados.
   */
  transfer?: { rx: string; tx: string }
  /**
   * #2019: transferido en la ventana de 30 días, calculado con las muestras
   * por peer que persiste el servidor. Ausente cuando no hay histórico
   * todavía, que es un estado distinto de "cero bytes". `days` es la cobertura
   * real del histórico (puede ser menor que 30 en una instalación reciente) y
   * `since` la primera muestra.
   */
  transfer30d?: { rx: string; tx: string; peers: number; days: number; since?: string }
}

export type DeviceType =
  | 'ordenador'
  | 'tv'
  | 'movil'
  | 'portatil'
  | 'consola'
  | 'iot'
  | 'camara'
  | 'aspirador'
  | 'videoportero'
  | 'clima'
  | 'caldera'
  | 'placa'
  | 'altavoz'
  | 'servidor'
  | 'tablet'
  | 'switch'
  | 'modem'
  | 'desconocido'

export type Band = '6 GHz' | '5 GHz' | '2.4 GHz' | '60 GHz' | 'cable' | '—'

/** Identificación LLDP de un vecino (switch gestionado, AP, host…). */
export interface LldpInfo {
  chassis?: string
  mgmt?: string
  caps?: string
  portDesc?: string
}

/**
 * NETPULSE-ONE-LEGION: puntero del server a una fila de agente plegada
 * (facet) sobre este device. La fila del agente ya no es una caja en el
 * mapa: sus paneles se renderizan dentro del detalle del device padre.
 */
export interface DeviceFacet {
  /** id de la fila del agente (slug, p. ej. rke2-legion). */
  routerId: string
  /** Cabecera del panel: nombre del override o de la fila del agente. */
  label: string
  /** Estado de la fila del agente: false → badge "{{label}} agent down". */
  online: boolean
  /** Censo de workloads del último push (cabecera del panel sin fetch). */
  workloadCount?: number
  workloadsKnown?: boolean
  /**
   * Muestra acotada del censo que el canvas pinta como CT chips bajo el
   * host (facet→hipervisor, FACET-TOPOLOGY-CANVAS). El server la capa a
   * 64 conservando SIEMPRE los no-running: la aguja caída nunca se cae
   * de la muestra. `workloadCount` sigue siendo el total verdadero.
   */
  workloadItems?: WorkloadItem[]
}

export interface Device {
  /** Velocidad negociada (Mbps) de la boca donde está enchufado, si se sabe. */
  speedMbps?: number
  id: string
  name: string
  /** Evidencia que produjo el nombre visible: dhcp, mdns, rdns, reserva, alias, GL.iNet o manual. */
  nameSource?: 'dhcp' | 'mdns' | 'rdns' | 'reservation' | 'known_mac' | 'glinet' | 'manual'
  /**
   * #2163 fase 2: todo lo que cada fuente propone para este cliente, en orden
   * de precedencia y sin valores repetidos. Solo llega cuando hay más de una:
   * con una sola repetiría `nameSource`. La selección no cambia.
   */
  nameCandidates?: { source: NonNullable<Device['nameSource']>; value: string }[]
  /** #2163: fuente elegida a mano para este cliente. Ausente = automática. */
  nameSourceOverride?: NonNullable<Device['nameSource']>
  type: DeviceType
  manufacturer: string
  ip: string
  mac: string
  routerId: string
  band: Band
  /** dBm; null si va por cable */
  signalDbm: number | null
  /** Tráfico actual Mbps */
  trafficMbps: number
  online: boolean
  /** Primera vez que el server lo vio es HOY (pill "Nuevo", "+N hoy"). */
  isNew?: boolean
  /** ... y esa primera vez cae dentro de los últimos 7 días (tile "New (7 days)"). */
  newThisWeek?: boolean
  sparkline: number[]
  /** Puerto físico del router/switch donde se aprende la MAC (cableados; FDB). */
  port?: string | null
  /**
   * NETPULSE-ONE-LEGION: un agent router declarado facet de ESTE device
   * (override kind=facet). La fila del agente no es una caja: su panel
   * (vitals + workloads) vive dentro del detalle de este device y el
   * badge `{{label}} agent down` aparece cuando deja de empujar.
   */
  facet?: DeviceFacet
  /**
   * Nombre amigable del puerto definido en LuCI (issue #258, `config
   * switchvlan 'port_labels'` en /etc/config/luci). La app lo muestra como
   * nombre preferente sobre `port` cuando existe.
   */
  portLabel?: string
  /**
   * #1757: interfaz AP y red a la que está asociado un cliente inalámbrico.
   * Las declara el agente desde `iw`. Vacías cuando la fuente no las expone.
   * La topología cruza `wifiIface` con el bridge VLAN filtering del router
   * para etiquetar la VLAN de la estación, igual que hace con `port` en los
   * cableados.
   */
  wifiIface?: string
  ssid?: string
  /**
   * #2570: AP al que está asociada la estación cuando la fuente lo dice
   * (`apBssid`, su MAC) y, si es un AP del mismo router en el grafo, su nodo
   * (`apId`, `apName`). Vacíos con las fuentes que no lo dicen.
   */
  apBssid?: string
  apId?: string
  apName?: string
  /** Datos LLDP cuando el vecino se anuncia (switch gestionado identificado). */
  lldp?: LldpInfo | null
  /**
   * De qué hub cuelga en el mapa de topología: id de un router (defecto,
   * = routerId), de un DistributionNode (switch inferido) o de otro Device
   * (hipervisor / switch gestionado identificado).
   */
  attachTo?: string
  /**
   * #1485: la única evidencia de este equipo es un ARP en la boca WAN del
   * gateway (primer salto del enlace: ONT/módem en bridge). El server lo
   * sella y el mapa lo reserva como chip bajo el nodo Internet; sin esto el
   * chip solo salía cuando su IP coincidía con la puerta WAN, que en PPPoE
   * es el peer del ISP y no la ONT bridged.
   */
  wanSide?: boolean
  /**
   * Rol de infraestructura sellado server-side (SPEC-65 D65-2): la app NO
   * infiere; pinta el badge si viene. Ausente = dispositivo normal (la app
   * puede seguir infiriendo como fallback para datos viejos, B2).
   */
  infra?: DeviceInfra
  /**
   * VLAN que declara una fuente que la conoce (hoy, el inventario de Proxmox
   * leyendo tag= de la config del invitado). El router no puede deducirla
   * porque el invitado cuelga del bridge del host (#1757). Ausente = sin dato.
   */
  vlan?: number
  /**
   * Una fuente resolvió la VLAN de este dispositivo (el FDB del bridge o el
   * tag= del hipervisor). Con `vlanKnown` y sin `vlan`, la respuesta es "no
   * está en ninguna VLAN conocida" y el puerto no se usa como respaldo: en un
   * trunk no dice nada (#1757).
   */
  vlanKnown?: boolean
  /** Segundos restantes del lease DHCP (issue #437). */
  leaseRemaining?: number | null
  /** Nombre del icono manual elegido por el usuario (issue #437). */
  iconOverride?: string
  /** Override manual del nombre visible (#797). El efectivo viaja en `name`. */
  nameOverride?: string
  /** Override manual del tipo (#797). El efectivo viaja en `type`. */
  typeOverride?: string
  /** #1354: avisar cuando este dispositivo se desconecta (opt-in). */
  notifyOffline?: boolean
  /**
   * Epoch ms de la primera/última vez que el server vio online al cliente
   * (#954, tabla device_seen). Ausente/0 = desconocido; la app formatea el
   * relativo con el locale activo (fmtSeenAgo).
   */
  firstSeenMs?: number
  lastSeenMs?: number
  /**
   * #1151: MACs enlazadas a este cliente (mismo dispositivo con varias
   * MACs, p. ej. una por SSID). Solo viaja en la entrada canónica.
   */
  aliasMacs?: string[]
}

/**
 * Nodo de distribución entre un router y varios cableados, inferido del FDB:
 * un puerto físico con varias MACs aprendidas. `inferred` = OUI heterogéneo
 * (switch o bridge desconocido, sin IP); `hypervisor` = OUI de hipervisor
 * (Proxmox/VMware/Hyper-V/KVM) → sus CTs/VMs se anidan bajo el host;
 * `managed` = switch gestionado identificado vía LLDP (tiene IP de mgmt).
 */
export interface DistributionNode {
  id: string
  kind: 'inferred' | 'hypervisor' | 'managed'
  routerId: string
  /** Puerto físico del router donde cuelga (lan3…). */
  port: string
  /**
   * id de otro DistributionNode del que cuelga este switch en una cadena
   * LLDP switch→switch (issue #300). Ausente = cuelga del router (`routerId`).
   */
  parent?: string
  /** Nombre amigable del puerto definido en LuCI (issue #258); preferente sobre `port`. */
  portLabel?: string
  /** MACs aprendidas en ese puerto (FDB). */
  macCount: number
  /** Hypervisor: id del Device host (Proxmox…), si existe como cliente. */
  hostDeviceId?: string
  /** Nombre descriptivo (host o chasis LLDP del switch gestionado). */
  name?: string
  /** Origen del hipervisor: ausente = inferido L2; "proxmox" = API PVE (#561). */
  source?: string
  /** Managed: IP de gestión anunciada por LLDP. */
  ip?: string
  lldp?: LldpInfo | null
  /**
   * Managed: chassis-MAC del switch (D1). El switch gestionado existe a la
   * vez como Device (visible en /devices); el mapa excluye su chip filtrando
   * los Devices cuya MAC coincide con esta — se representa SOLO como nodo.
   */
  mac?: string
  /**
   * Qué es realmente la caja gestionada: "switch" o "ap". `kind` sigue
   * siendo "managed" en ambos porque decide el layout (caja con MAC e IP,
   * dibujada como nodo y no como chip de cliente), pero un punto de acceso
   * no es un switch. Ausente = switch (lo único que la inferencia LLDP ha
   * encontrado nunca).
   */
  role?: 'switch' | 'ap'
  /**
   * Velocidad negociada (Mbps) del enlace por el que cuelga, cuando alguien
   * la sabe de verdad (hoy: la boca del switch, vía controlador). Ausente =
   * desconocida, y la tabla escribe "—" en vez de inventarse un valor.
   */
  speedMbps?: number
}

export type AlertSeverity = 'warn' | 'critical' | 'info' | 'ok'

/** Taxonomía de categorías de alerta (SPEC-ALERTAS §1, espejo del backend Go). */
export type AlertCategory = 'router' | 'internet' | 'clients' | 'signal' | 'vpn' | 'system'

/** Nivel de configuración por categoría (SPEC-ALERTAS §2). */
export type AlertConfigLevel = 'urgent' | 'all' | 'none'

/** Configuración de alertas: las 6 categorías con su nivel. */
export type AlertsConfig = Record<AlertCategory, AlertConfigLevel>

export interface AlertEvent {
  id: string
  /** Categoría del evento (filtrado + configuración por nivel) */
  category: AlertCategory
  /** true = "rompe silencio" (badge URGENTE; push en Bloque C) */
  urgent: boolean
  severity: AlertSeverity
  title: string
  description: string
  /** Sugerencia accionable por tipo de alerta (issue #310). Ausente si no aplica. */
  hint?: string
  /** Slug estable del tipo de alerta (issue #310): el frontend traduce
   *  título/descripción/hint por clave i18n (#671). Ausente = literal. */
  type?: string
  /** Variables de interpolación para esas claves (router, mac, temp…). */
  vars?: Record<string, string>
  /** LEGADO display: "hace 12 min" — fallback si `ts` no es válido */
  time: string
  /** Unix SEGUNDOS; el frontend calcula el tiempo relativo */
  ts: number
  read: boolean
  routerId?: string
  /** Router padre que suprime esta alerta (issue #332). Ausente si no aplica. */
  suppressedBy?: string
  /** #1349: unix segundos de cuándo se resolvió. Ausente/0 = activa. El
   *  evento resuelto se conserva en el log (pestaña Resueltas). */
  resolvedTs?: number
  /** #1349: IDs de los eventos que este evento de cierre resuelve. La UI
   *  los lista al expandirlo. */
  resolves?: string[]
  /** #1466: datos de lo que el cierre resolvió (título, ts, type y vars).
   *  Viene del server para no depender de tener el evento en la página
   *  actual del feed; si falta (servidor viejo), la UI cae a `resolves`. */
  resolved?: ResolvedAlertRef[]
  /** #2185: la alerta está pospuesta (sigue en el feed y monitorizada, pero
   *  sin avisos, escalado ni re-emisiones). */
  snoozed?: boolean
  /** #2185: unix SEGUNDOS de fin de la posposición. 0/ausente con
   *  `snoozed` = sin fecha. */
  snoozedUntil?: number
}

/** #1466: referencia de un evento resuelto, autocontenida. */
export interface ResolvedAlertRef {
  id: string
  title?: string
  ts: number
  type?: string
  vars?: Record<string, string>
}

// ---------------------------------------------------------------------------
// Formas del contrato API (api-contract.md)
// ---------------------------------------------------------------------------

/** Shape de `deviceTotals` (mismo que en mock.ts). */
export interface DeviceTotals {
  total: number
  online: number
  knownOffline: number
  newToday: number
}

/**
 * Versión del view-model que la app soporta (SPEC-65 D65-4). Si el servidor
 * manda `vm` mayor → la app avisa una vez por consola y sigue (nunca rompe).
 */
export const VM_SUPPORTED = 1

export interface VlanEntry {
  id: number
  tagged: boolean
  pvid: boolean
  /** LuCI's name for the VLAN (uci show network), when the router has one. */
  name?: string
  /** #1757: the network the VLAN serves, e.g. 192.168.111.1/24. */
  subnet?: string
}

/** One internet connection of a router that has several. Read-only: the
 *  router's own panel manages them, this only shows them. */
export interface MultiWanUplink {
  name: string
  proto?: string
  /** Physical socket, when the connection has one (a modem does not). */
  port?: string
  ip?: string
  gateway?: string
  up: boolean
  /** Carrying traffic right now. While balancing, more than one is. */
  active?: boolean
  /** The preferred connection, in failover mode. */
  primary?: boolean
  /** Portion of traffic it carries while balancing. */
  sharePct?: number
  /** Mobile broadband: traffic over it costs money. */
  metered?: boolean
  /** The policy manager's own verdict: online | offline | unknown. */
  online?: string
}

export interface MultiWanInfo {
  /** off | failover | balance | custom ("custom" = set up outside the panel). */
  mode: string
  /** The panel wrote this configuration itself. */
  managed?: boolean
  active?: string
  primary?: string
  /** While balancing, each device stays on one connection at a time. */
  sticky?: boolean
  /** Empty = the router reported and has nothing to show. */
  uplinks: MultiWanUplink[]
}

/** One opening from the Internet (#2671). */
export interface OpenPort {
  /** forward = to a device; router = the router itself; network = IPv6 rule to
   *  a whole network; upnp = a device asked for it. */
  kind: 'forward' | 'router' | 'network' | 'upnp'
  name?: string
  /** tcp | udp | tcp/udp | all */
  proto: string
  /** Absent = every port. */
  ports?: string
  /** Address of the device, or the zone when the rule names none. */
  dest?: string
  destPort?: string
  /** Who it is limited to. Absent = anyone. */
  source?: string
}

export interface OpenPortsInfo {
  /** Empty = the router was read and nothing is open. */
  items: OpenPort[]
}

/** Signal of one technology of a mobile modem (#2408). A missing figure was
 *  not reported: 0 dB of SINR is a real reading. */
export interface ModemSignal {
  /** Only in 5G: NSA (on top of LTE) or SA. */
  mode?: string
  band?: number
  arfcn?: number
  pci?: number
  widthMhz?: number
  rsrpDbm?: number
  rsrqDb?: number
  sinrDb?: number
  rssiDbm?: number
}

export interface ModemCarrier {
  rat?: string
  /** PCC (the main one) or SCC. */
  role?: string
  arfcn?: number
  pci?: number
  widthMhz?: number
  /** Granted by the operator but idle when false. */
  active: boolean
}

export interface ModemInfo {
  name: string
  state?: string
  /** As the modem names it: "LTE", "5G-NSA". */
  rat?: string
  manufacturer?: string
  model?: string
  firmware?: string
  simName?: string
  attached: boolean
  apn?: string
  pinEnabled: boolean
  simBlocked?: string
  tempC?: number
  /** The modem slows itself down because it is hot. */
  thermalMitigated: boolean
  roaming: boolean
  operator?: string
  serving?: { lte?: ModemSignal; nr?: ModemSignal }
  carriers?: ModemCarrier[]
}

/** One moment of the signal history. ts in epoch ms. */
export interface ModemPoint {
  ts: number
  lte?: ModemSignal
  nr?: ModemSignal
}

/** One nested guest of a hypervisor-class host (#2227). id is a stable
 *  workload UID - never a list index - so the row survives a reordering
 *  push. kind/state arrive normalized by the producer; unrecognized
 *  strings must render as unknown, never as running. */
export interface WorkloadItem {
  id: string
  name: string
  /** pod | vm | container | ... */
  kind?: string
  /** running | pending | stopped | unknown */
  state?: string
}

/** The host's nested guests, straight from its pusher's `workloads`
 *  section. Detail-page census data: these are never clients or graph
 *  nodes (#2227). */
export interface WorkloadsInfo {
  /** Stable host/node id, when the pusher declares one. */
  parent?: string
  /**
   * The host's OWN k8s identity when a node agent pushes it:
   * "control-plane"|"worker" and "ready"|"not-ready"|"unknown".
   * Absent = not reported (API outage or non-k8s host) — render the
   * census alone, never a guessed identity.
   */
  nodeRole?: string
  nodeReady?: string
  /** Empty = the host reported and runs nothing. */
  items?: WorkloadItem[]
}

export interface VlanPort {
  port: string
  vlans: VlanEntry[]
}

/** Enlace semántico del mapa (SPEC-65 D65-3), sin geometría. */
export interface TopoSemLink {
  /** id: router | device | distnode | "internet" | "peer-<wgPeerId>" */
  from: string
  to: string
  kind: 'wan' | 'wan-peer' | 'uplink' | 'wired' | 'dist' | 'wg'
  /** puerto físico si aplica */
  port?: string
  /** velocidad negociada en la boca del padre (Mbps), 0/ausente = sin dato (#1321) */
  speedMbps?: number
  /**
   * Evidencia real que resolvió el uplink del hijo (#1325): "override" |
   * "lldp" | "device" | "fdb". Ausente/vacía = fallback al gateway (sin
   * evidencia: el front no pinta tag). Solo en enlaces kind='uplink'.
   */
  evidence?: string
}

/**
 * Override manual de topología (issue #142, Fase A/B): capa 2 sobre el
 * autodiscover aplicada server-side. El admin etiqueta hardware sin tocar
 * la inferencia automática.
 *   - kind 'hypervisor': el host es un hipervisor; los CTs del mismo puerto
 *     se anidan bajo él.
 *   - kind 'switch': el equipo es un switch gestionado (aunque sin LLDP).
 *   - kind 'attach': el dispositivo cuelga de `parent` (VM con MAC random).
 */
export type TopologyOverrideKind = 'hypervisor' | 'switch' | 'attach' | 'facet'

export interface TopologyOverride {
  /** id = mac normalizada */
  id: string
  mac: string
  kind: TopologyOverrideKind
  name?: string
  parent?: string
  enabled: boolean
  createdAt: number
  updatedAt: number
}

/**
 * Modelo SEMÁNTICO de la topología (SPEC-65 D65-3): asignaciones de anillo,
 * enlaces y conteos de peers ocultos llegan calculados del servidor; la app
 * conserva solo la geometría de píxeles. Ausente en snapshots viejos → la
 * app usa su cálculo local como fallback.
 */
export interface TopoSemantics {
  links: TopoSemLink[]
  /** routerId → ids de Device en su anillo (cableados primero, luego 5/2.4 GHz) */
  rings: Record<string, string[]>
  /** routerId → nº de clientes no pintados como chip (el "+N") */
  hiddenPeers?: Record<string, number>
}

/** Bundle de `GET /api/overview` y del evento SSE `snapshot`. */
export interface OverviewBundle {
  health: HealthScore
  wan: WanInfo
  traffic: Record<TimeRange, TrafficPoint[]>
  adguard: AdGuardStats
  wireguard: WireGuardStats
  routers: Router[]
  deviceTotals: DeviceTotals
  topDevices: Device[]
  alerts: AlertEvent[]
  unreadAlerts: number
  /**
   * Nodos de distribución inferidos del FDB (switches/hipervisores entre un
   * router y sus cableados). Ausente/vacío si aún no hay datos FDB (live sin
   * colector o primera pasada): el mapa cuelga los cableados del router.
   */
  distributionNodes?: DistributionNode[]
  /**
   * Segundos desde el arranque del proceso server (#887). Ausente en
   * servidores viejos → el frontend no aplica la gracia post-arranque.
   */
  serverUptimeSec?: number
  /**
   * Versión del view-model (SPEC-65 D65-4). Siempre presente en servidores
   * nuevos; ausente en servidores viejos (se asume VM_SUPPORTED).
   */
  vm?: number
  /** Semántica de topología precalculada (SPEC-65 D65-3); ausente = fallback local. */
  topology?: TopoSemantics
  /** Disponibilidad de usteer (roaming/band-steering); ausente = no mostrar /roaming. */
  usteer?: { available: boolean }
  /** Daemon de roaming detectado: none | dawn | usteer | both (#428). */
  roamingDaemon?: 'none' | 'dawn' | 'usteer' | 'both'
  /** true si algún router reporta DAWN; la UI avisa de su deprecación (#426). */
  dawnDeprecated?: boolean
  /** Menú de orquestación activado por el admin (#121); ausente = oculto. */
  orchestration?: boolean
  /** Devices from the same polled snapshot as topology.rings. When present,
   *  the frontend uses this instead of the separate /api/devices fetch
   *  to guarantee ID consistency with topology rings. */
  devices?: Device[]
  ts: number
}

/**
 * Estado de un agente calculado por el server (#2267): un único estado por
 * agente derivado de lastSeen, rechazo, enrolamiento y conexión SSE.
 */
export type AgentState = 'rejected' | 'online' | 'reconnecting' | 'stale' | 'pending' | 'never_seen'

/**
 * Item de `GET /api/agents` (Fase 3): agente nativo registrado en un router.
 * `slug` coincide con el `id` del router (mismo alfabeto que routerstore).
 * `fresh` = el agente empujó dentro del TTL (~90 s); false → caído, el
 * backend vuelve a sondear por SSH.
 */
export interface AgentInfo {
  slug: string
  /** id del router asociado. Puede no coincidir con `slug` (#282). */
  routerId?: string
  /** Hostname del board del último payload: tercera clave de emparejamiento
   *  para routers legacy cuyo id de overview difiere del id de tabla (#483). */
  hostname?: string
  /** Unix SEGUNDOS del último push; null si nunca empujó */
  lastSeen: number | null
  /** Versión del binario netpulse-agent ("" si aún no se conoce) */
  version?: string
  /** "native" (agente netpulse-agent) o "external" (pusher tipo scraper, #285/#288) */
  kind?: 'native' | 'external' | 'netgrip'
  /** Cadencia de push declarada en segundos (solo externos, #288) */
  interval?: number
  /** Puerto en el que responde el panel del propio router, tal y como lo
   *  reporta su agente. Ausente = no lo reporta (agente antiguo). */
  panelPort?: number
  fresh: boolean
  /**
   * Estado calculado por el server (#2267): rejected/online/reconnecting/
   * stale/pending/never_seen. Ausente en servidores viejos (la UI cae al
   * comportamiento binario fresh/caído).
   */
  state?: AgentState
  /** Unix SEGUNDOS desde cuándo vale `state` (0 = desconocido). */
  stateSince?: number
  /**
   * Unix SEGUNDOS del último push rechazado por autenticación (401, #1717).
   * Ausente/0 = sin rechazos pendientes: el primer push válido lo limpia, así
   * que el badge desaparece solo al recuperar el token (Rearm/Reinstall).
   */
  rejectedAt?: number
  /**
   * Motivo del último 401 (#2211): `unauthorized`, `invalid_signature` o
   * `stale_payload`. Permite decir en el tooltip qué mirar (token, versión del
   * agente o reloj) en vez de solo "rechazado".
   */
  rejectedReason?: string
  /**
   * true si el agente reporta una versión distinta de la del binario embebido
   * (Fase 6.3, issue #243): hay upgrade disponible vía POST /api/agents/{slug}/upgrade.
   */
  updateAvailable?: boolean
  /**
   * Progreso en vivo del self-update (#284): último paso reportado por el
   * agente (o sembrado por el server al enviar el comando). Ausente si no
   * hay actividad reciente.
   */
  upgrade?: AgentUpgradeProgress
}

/** Paso de progreso del self-update de un agente (GET /api/agents, #284). */
export interface AgentUpgradeProgress {
  /** requested | downloading | verifying | swapping | restarting | restart_failed | done | failed | queued */
  step: 'requested' | 'downloading' | 'verifying' | 'swapping' | 'restarting' | 'restart_failed' | 'done' | 'failed' | 'queued'
  /** 0-100, solo en "downloading" */
  pct?: number
  /** mensaje de error, solo en "failed" */
  error?: string
  /** Unix SEGUNDOS del último reporte */
  ts: number
  /** Historia de pasos recorridos con sus timestamps (timeline, #284). */
  steps?: { step: AgentUpgradeProgress['step']; pct?: number; ts: number }[]
}

/** Respuesta paginada (`GET /api/devices`, `GET /api/alerts`). */
export interface Paged<T> {
  items: T[]
  total: number
  page: number
  pageSize: number
  /** Solo `GET /api/devices`: inventario agrupado por tipo con conteos. */
  typeCounts?: Record<string, number>
}

/** Parámetros de `GET /api/devices?q=&routerId=&band=&type=&status=&page=&pageSize=`. */
export interface DeviceQuery {
  q?: string
  routerId?: string
  band?: Band
  type?: DeviceType
  status?: 'online' | 'offline'
  page?: number
  pageSize?: number
}

/** Parámetros de `GET /api/alerts?severity=&category=&unread=&page=&pageSize=`. */
export interface AlertQuery {
  severity?: AlertSeverity
  category?: AlertCategory
  unread?: boolean
  page?: number
  pageSize?: number
}

export interface ReanchorRecommendation {
  mac: string
  currentBssid: string
  currentHostname: string
  currentIface: string
  currentSignal: number
  recommendedBssid: string
  recommendedHostname: string
  recommendedIface: string
  recommendedSignal: number
  deltaDbm: number
}

export interface ReanchorResponse {
  daemon: 'none' | 'dawn' | 'usteer' | 'both'
  recommendations: ReanchorRecommendation[]
}

/** #1889: una red lógica de OpenWrt tal como la declara UCI, con su device,
 *  subred, VLAN, miembros y el tráfico del device (ausente sin contadores). */
export interface NetworkInfo {
  name: string
  device?: string
  proto?: string
  subnet?: string
  vlan?: number
  ports?: string[]
  /** #1942: clientes atribuidos por el server (puerto FDB, VLAN o wifi-iface). */
  clientMacs?: string[]
  rxBps?: number
  txBps?: number
}

export type DiscoveryMode = 'auto' | 'on' | 'off'
export type DiscoveryKind = 'network' | 'device'

export interface DiscoveryOverrides {
  networks?: Record<string, string>
  devices?: Record<string, string>
}

export interface DiscoveryIface {
  kind: DiscoveryKind
  name: string
  devices?: string[]
  up?: boolean
  mode: DiscoveryMode
  auto: boolean
  effective: boolean
  neighbours: number
}
