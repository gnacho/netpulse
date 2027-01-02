import {
  Activity,
  ArrowUpDown,
  BellOff,
  DoorOpen,
  EyeOff,
  HardDrive,
  HeartPulse,
  KeyRound,
  Languages,
  LogIn,
  Link2,
  Maximize2,
  Radar,
  RadioTower,
  RefreshCw,
  Search,
  Shapes,
  ShieldAlert,
  Tag,
  Timer,
  TriangleAlert,
  Waypoints,
  Wifi,
} from 'lucide-react'
import type { WhatsNewCard } from './types'
import { IconPickerDemo } from './cards/IconPickerDemo'
import { DnsDemo } from './cards/DnsDemo'
import { PresenceDemo } from './cards/PresenceDemo'
import { LanguagesDemo } from './cards/LanguagesDemo'
import { TenLanguagesDemo } from './cards/TenLanguagesDemo'
import { InternetHealthDemo } from './cards/InternetHealthDemo'
import { ModemSignalDemo } from './cards/ModemSignalDemo'
import { AccessPointDemo } from './cards/AccessPointDemo'
import { OpenPortsDemo } from './cards/OpenPortsDemo'
import { IntegrationUpdatesDemo } from './cards/IntegrationUpdatesDemo'
import { RackProblemsDemo } from './cards/RackProblemsDemo'
import { TopologyFullscreenDemo } from './cards/TopologyFullscreenDemo'
import { AlertActionsDemo } from './cards/AlertActionsDemo'
import { NameSourceDemo } from './cards/NameSourceDemo'
import { PrivacyModeDemo } from './cards/PrivacyModeDemo'
import { TopologySearchDemo } from './cards/TopologySearchDemo'
import { InsightsDemo } from './cards/InsightsDemo'
import { FirmwareEolDemo } from './cards/FirmwareEolDemo'
import { ShareLinksDemo } from './cards/ShareLinksDemo'
import { EnrollCodeDemo } from './cards/EnrollCodeDemo'
import { SwitchFirmwareDemo } from './cards/SwitchFirmwareDemo'
import { NameSourceOrderDemo } from './cards/NameSourceOrderDemo'
import { AlertExceptionsDemo } from './cards/AlertExceptionsDemo'
import { NameCandidatesDemo } from './cards/NameCandidatesDemo'
import { ClientDiscoveryDemo } from './cards/ClientDiscoveryDemo'
import { SnmpVerdictDemo } from './cards/SnmpVerdictDemo'
import { CollectorVersionDemo } from './cards/CollectorVersionDemo'
import { SitesTopologyDemo } from './cards/SitesTopologyDemo'
import { UnitCadenceDemo } from './cards/UnitCadenceDemo'
import { OidcSigninDemo } from './cards/OidcSigninDemo'
import { ChannelsApListDemo } from './cards/ChannelsApListDemo'
import { SshHostKeyDemo } from './cards/SshHostKeyDemo'

/**
 * Registro de novedades (#2116): la única fuente de qué se cuenta de cada
 * release. Añadir una release es añadir tarjetas aquí y sus textos en los
 * diez catálogos, nada más.
 *
 * La demo de cada tarjeta usa los tokens y los componentes reales cuando puede
 * (el catálogo de iconos, las etiquetas traducidas), y datos de muestra cuando
 * la pantalla necesita un backend. Nunca una captura: envejecen y no siguen al
 * tema ni al idioma.
 */
export const CARDS: WhatsNewCard[] = [
  {
    id: 'open-ports',
    version: '2.64.0',
    icon: DoorOpen,
    author: 'gnacho',
    pr: 2673,
    Demo: OpenPortsDemo,
  },
  {
    id: 'integration-updates',
    version: '2.64.0',
    icon: RefreshCw,
    author: 'gnacho',
    pr: 2672,
    Demo: IntegrationUpdatesDemo,
  },
  {
    id: 'topology-fullscreen',
    version: '2.63.1',
    icon: Maximize2,
    author: 'boblin',
    pr: 2645,
    Demo: TopologyFullscreenDemo,
  },
  {
    id: 'rack-problems',
    version: '2.63.1',
    icon: TriangleAlert,
    author: 'gnacho',
    pr: 2604,
    Demo: RackProblemsDemo,
  },
  {
    id: 'ten-languages',
    version: '2.62.0',
    icon: Languages,
    author: 'gnacho',
    pr: 2573,
    Demo: TenLanguagesDemo,
  },
  {
    id: 'internet-health',
    version: '2.62.0',
    icon: HeartPulse,
    author: 'gnacho',
    pr: 2558,
    Demo: InternetHealthDemo,
  },
  {
    id: 'modem-signal',
    version: '2.62.0',
    icon: RadioTower,
    author: 'gnacho',
    pr: 2557,
    Demo: ModemSignalDemo,
  },
  {
    id: 'access-point',
    version: '2.62.0',
    icon: Wifi,
    author: 'gnacho',
    pr: 2587,
    Demo: AccessPointDemo,
  },
  {
    id: 'oidc-signin',
    version: '2.61.0',
    icon: LogIn,
    author: 'dougmaitelli',
    pr: 2508,
    Demo: OidcSigninDemo,
  },
  {
    id: 'channels-ap-list',
    version: '2.61.0',
    icon: Wifi,
    author: 'gnacho',
    pr: 2518,
    Demo: ChannelsApListDemo,
  },
  {
    id: 'ssh-host-key',
    version: '2.61.0',
    icon: KeyRound,
    author: 'gnacho',
    pr: 2511,
    Demo: SshHostKeyDemo,
  },
  {
    id: 'sites-topology',
    version: '2.60.0',
    icon: Waypoints,
    author: 'gnacho',
    pr: 2491,
    Demo: SitesTopologyDemo,
  },
  {
    id: 'unit-cadence',
    version: '2.60.0',
    icon: Timer,
    author: 'gnacho',
    pr: 2506,
    Demo: UnitCadenceDemo,
  },
  {
    id: 'snmp-verdict',
    version: '2.60.0',
    icon: ShieldAlert,
    author: 'gnacho',
    pr: 2443,
    Demo: SnmpVerdictDemo,
  },
  {
    id: 'collector-version',
    version: '2.60.0',
    icon: HardDrive,
    author: 'gnacho',
    pr: 2441,
    Demo: CollectorVersionDemo,
  },
  {
    id: 'privacy-mode',
    version: '2.59.0',
    icon: EyeOff,
    author: 'gnacho',
    pr: 2385,
    Demo: PrivacyModeDemo,
  },
  {
    id: 'topology-search',
    version: '2.59.0',
    icon: Search,
    author: 'gnacho',
    pr: 2376,
    Demo: TopologySearchDemo,
  },
  {
    id: 'insights',
    version: '2.59.0',
    icon: Activity,
    author: 'gnacho',
    pr: 2386,
    Demo: InsightsDemo,
  },
  {
    id: 'firmware-eol',
    version: '2.59.0',
    icon: TriangleAlert,
    author: 'gnacho',
    pr: 2378,
    Demo: FirmwareEolDemo,
  },
  {
    id: 'share-links',
    version: '2.58.0',
    icon: Link2,
    author: 'gnacho',
    pr: 2335,
    Demo: ShareLinksDemo,
  },
  {
    id: 'enroll-code',
    version: '2.58.0',
    icon: KeyRound,
    author: 'gnacho',
    pr: 2333,
    Demo: EnrollCodeDemo,
  },
  {
    id: 'switch-firmware',
    version: '2.58.0',
    icon: HardDrive,
    author: 'gnacho',
    pr: 2355,
    Demo: SwitchFirmwareDemo,
  },
  {
    id: 'name-source-order',
    version: '2.57.0',
    icon: ArrowUpDown,
    author: 'gnacho',
    pr: 2284,
    Demo: NameSourceOrderDemo,
  },
  {
    id: 'alert-exceptions',
    version: '2.57.0',
    icon: ShieldAlert,
    author: 'gnacho',
    pr: 2301,
    Demo: AlertExceptionsDemo,
  },
  {
    id: 'name-candidates',
    version: '2.56.0',
    icon: Tag,
    author: 'gnacho',
    pr: 2279,
    Demo: NameCandidatesDemo,
  },
  {
    id: 'client-discovery',
    version: '2.56.0',
    icon: Radar,
    author: 'gnacho',
    pr: 2235,
    Demo: ClientDiscoveryDemo,
  },
  {
    id: 'alert-actions',
    version: '2.55.0',
    icon: BellOff,
    author: 'gnacho',
    pr: 2186,
    Demo: AlertActionsDemo,
  },
  {
    id: 'name-source',
    version: '2.55.0',
    icon: Tag,
    author: 'gnacho',
    pr: 2177,
    Demo: NameSourceDemo,
  },
  {
    id: 'icon-picker',
    version: '2.54.0',
    icon: Shapes,
    author: 'Bann-DEV',
    pr: 2107,
    Demo: IconPickerDemo,
  },
  {
    id: 'dns-activity',
    version: '2.54.0',
    icon: Radar,
    author: 'gnacho',
    pr: 2081,
    Demo: DnsDemo,
  },
  {
    id: 'presence',
    version: '2.54.0',
    icon: Activity,
    author: 'gnacho',
    pr: 2108,
    Demo: PresenceDemo,
  },
  {
    id: 'languages',
    version: '2.54.0',
    icon: Languages,
    // Autoría mixta: chino de @Bann-DEV (#2070), ruso de @sers88 (#2083). El
    // crédito va en el texto y el pie se queda sin firma, que firmar a uno
    // solo por el trabajo de dos es peor que no firmar.
    author: '',
    pr: 2070,
    Demo: LanguagesDemo,
  },
]

/** Compara versiones numéricas ("2.54.0" contra "2.53.99"), sin prerelease. */
function compareVersions(a: string, b: string): number {
  const pa = a.split('.').map((n) => Number.parseInt(n, 10) || 0)
  const pb = b.split('.').map((n) => Number.parseInt(n, 10) || 0)
  for (let i = 0; i < Math.max(pa.length, pb.length); i++) {
    const d = (pa[i] ?? 0) - (pb[i] ?? 0)
    if (d !== 0) return d
  }
  return 0
}

/** Releases con tarjetas, la más nueva primero. */
export const CARD_VERSIONS: string[] = [...new Set(CARDS.map((c) => c.version))].sort(compareVersions).reverse()

/** La release más nueva del registro: la que enciende el punto del sidebar. */
export const LATEST_CARD_VERSION: string = CARD_VERSIONS[0] ?? ''

export function cardsForVersion(version: string): WhatsNewCard[] {
  return CARDS.filter((c) => c.version === version)
}
