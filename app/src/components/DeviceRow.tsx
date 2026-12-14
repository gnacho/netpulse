import {
  AirVent,
  Antenna,
  Baby,
  BatteryCharging,
  BellRing,
  Blinds,
  Bot,
  Box,
  Cable,
  Camera,
  Car,
  Cast,
  Cctv,
  CircuitBoard,
  Cloud,
  Coffee,
  Cpu,
  Database,
  DoorClosed,
  Droplets,
  EthernetPort,
  Fan,
  Flame,
  Gamepad2,
  Gauge,
  HardDrive,
  Headphones,
  Heater,
  Hexagon,
  Home,
  Lamp,
  LampCeiling,
  Laptop,
  Lightbulb,
  LockKeyhole,
  Microwave,
  Monitor,
  Network,
  PawPrint,
  Plug,
  PlugZap,
  Power,
  Printer,
  Projector,
  Refrigerator,
  RobotVacuum,
  Router,
  SatelliteDish,
  Scale,
  ScanFace,
  Server,
  Shield,
  SignalHigh,
  SignalLow,
  SignalMedium,
  SignalZero,
  Siren,
  Smartphone,
  SolarPanel,
  Speaker,
  Tablet,
  Thermometer,
  Toilet,
  Tv,
  WashingMachine,
  Watch,
  Webcam,
  Wifi,
} from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { Device, DeviceType } from '@/data/mock'
import { fmtEs, signalLevel } from '@/data/mock'
import { useNetPulse } from '@/data/DataProvider'
import { Sparkline } from '@/components/Sparkline'
import { cn } from '@/lib/utils'

/** Mapeo semántico tipo → icono (design.md §6) */
export const DEVICE_ICONS: Record<DeviceType, LucideIcon> = {
  ordenador: Monitor,
  tv: Tv,
  movil: Smartphone,
  portatil: Laptop,
  tablet: Tablet,
  consola: Gamepad2,
  iot: Lightbulb,
  camara: Cctv,
  aspirador: RobotVacuum,
  videoportero: BellRing,
  clima: AirVent,
  caldera: Heater,
  placa: CircuitBoard,
  altavoz: Speaker,
  servidor: Server,
  switch: Network,
  modem: Router,
  desconocido: CircuitBoard,
}

export const ICON_OVERRIDES: Record<string, LucideIcon> = {
  monitor: Monitor,
  laptop: Laptop,
  smartphone: Smartphone,
  tablet: Tablet,
  tv: Tv,
  gamepad: Gamepad2,
  camera: Camera,
  cctv: Cctv,
  vacuum: RobotVacuum,
  doorbell: BellRing,
  'air-vent': AirVent,
  heater: Heater,
  'circuit-board': CircuitBoard,
  speaker: Speaker,
  router: Network,
  server: Server,
  watch: Watch,
  car: Car,
  home: Home,
  printer: Printer,
  plug: Plug,
  shield: Shield,
  'help-circle': CircuitBoard,
  wifi: Wifi,
  ethernet: EthernetPort,
  refrigerator: Refrigerator,
  'washing-machine': WashingMachine,
  microwave: Microwave,
  coffee: Coffee,
  toilet: Toilet,
  droplets: Droplets,
  flame: Flame,
  thermometer: Thermometer,
  fan: Fan,
  'plug-zap': PlugZap,
  'battery-charging': BatteryCharging,
  'solar-panel': SolarPanel,
  power: Power,
  lightbulb: Lightbulb,
  lamp: Lamp,
  'lamp-ceiling': LampCeiling,
  'lock-keyhole': LockKeyhole,
  'door-closed': DoorClosed,
  'scan-face': ScanFace,
  webcam: Webcam,
  siren: Siren,
  'paw-print': PawPrint,
  baby: Baby,
  scale: Scale,
  projector: Projector,
  cast: Cast,
  headphones: Headphones,
  'hard-drive': HardDrive,
  database: Database,
  cloud: Cloud,
  cpu: Cpu,
  bot: Bot,
  antenna: Antenna,
  'satellite-dish': SatelliteDish,
  blinds: Blinds,
  gauge: Gauge,
}

export const ALLOWED_ICONS = Object.keys(ICON_OVERRIDES) as string[]

/** Orden de categorías del selector. Cada clave tiene su etiqueta bajo
    devices.edit.iconCategories y cada icono pertenece a un único grupo,
    para que la lista larga se pueda escanear en vez de una rejilla plana. */
export const ICON_CATEGORIES: { id: string; icons: string[] }[] = [
  {
    id: 'general',
    icons: [
      'monitor', 'laptop', 'smartphone', 'tablet', 'tv', 'gamepad', 'camera',
      'cctv', 'vacuum', 'doorbell', 'air-vent', 'heater', 'circuit-board',
      'speaker', 'router', 'server', 'watch', 'car', 'printer', 'plug',
      'shield', 'wifi', 'ethernet',
    ],
  },
  {
    id: 'kitchen',
    icons: ['refrigerator', 'washing-machine', 'microwave', 'coffee'],
  },
  {
    id: 'water',
    icons: ['toilet', 'droplets', 'flame', 'thermometer', 'fan'],
  },
  { id: 'energy', icons: ['plug-zap', 'battery-charging', 'solar-panel', 'power'] },
  { id: 'lighting', icons: ['lightbulb', 'lamp', 'lamp-ceiling'] },
  {
    id: 'security',
    icons: ['lock-keyhole', 'door-closed', 'scan-face', 'webcam', 'siren'],
  },
  {
    id: 'family',
    icons: ['paw-print', 'baby', 'scale'],
  },
  {
    id: 'media',
    icons: ['projector', 'cast', 'headphones'],
  },
  {
    id: 'network',
    icons: [
      'hard-drive', 'database', 'cloud', 'cpu', 'bot', 'antenna',
      'satellite-dish',
    ],
  },
  {
    id: 'home',
    icons: ['blinds', 'gauge', 'home'],
  },
]

export function deviceIcon(device: Device): LucideIcon {
  const override = device.iconOverride ? ICON_OVERRIDES[device.iconOverride] : undefined
  return override ?? DEVICE_ICONS[device.type] ?? CircuitBoard
}

/** Glifo de workload del censo (facet) por WorkloadItem.kind: el huésped
 * empujado NO es un cliente de red, y el fallback CircuitBoard de
 * `desconocido` mentiría ("cliente sin identificar"). Especie → glifo:
 * pod→hexágono (polígón k8s), container/ct/lxc→cubo, vm/qemu→CPU,
 * cualquier otra cosa→cubo (genérico honesto). Chairman ruling 2026-12-02:
 * pila=colección (encabezado del panel), cubo=contenedor único, hexágono=pod. */
export function workloadIcon(kind: string | undefined | null): LucideIcon {
  switch ((kind ?? '').toLowerCase()) {
    case 'pod':
      return Hexagon
    case 'vm':
    case 'qemu':
      return Cpu
    default:
      return Box
  }
}

const SIGNAL_ICONS = {
  high: SignalHigh,
  medium: SignalMedium,
  low: SignalLow,
  zero: SignalZero,
  cable: Cable,
} as const

export function SignalIcon({ dbm, className }: { dbm: number | null; className?: string }) {
  const { t } = useTranslation()
  const level = signalLevel(dbm)
  const Icon = SIGNAL_ICONS[level]
  return (
    <Icon
      className={cn(
        'h-4 w-4',
        level === 'high' && 'text-ok',
        level === 'medium' && 'text-accent',
        level === 'low' && 'text-warn',
        level === 'zero' && 'text-danger',
        level === 'cable' && 'text-text-muted',
        className,
      )}
      strokeWidth={1.75}
      aria-label={dbm === null ? t('devices.wiredConnection') : t('devices.signalDbm', { dbm })}
    />
  )
}

interface DeviceRowProps {
  device: Device
  /** compact: nombre + caption + sparkline + tráfico (home); full: IP/MAC + chips */
  variant?: 'compact' | 'full'
  className?: string
  onClick?: () => void
}

/** Fila de dispositivo 56px (design.md §10.5) */
export function DeviceRow({ device, variant = 'compact', className, onClick }: DeviceRowProps) {
  const { t } = useTranslation()
  const { routers } = useNetPulse()
  const routerName = (id: string) => routers.find((r) => r.id === id)?.name ?? id
  const Icon = deviceIcon(device)
  return (
    <div
      onClick={onClick}
      className={cn(
        'group flex h-14 items-center gap-3 rounded-xl px-3 transition-colors duration-150 hover:bg-hover',
        onClick && 'cursor-pointer',
        className,
      )}
    >
      <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-elevated text-text-secondary">
        <Icon className="h-[18px] w-[18px]" strokeWidth={1.75} />
      </div>
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          <span className="truncate text-sm font-medium text-text-primary" translate="no">{device.name}</span>
          {device.isNew && (
            <span className="rounded-full bg-accent-soft px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-accent">
              {t('devices.new')}
            </span>
          )}
          {/* #2178: VLAN del cliente cuando una fuente la resuelve. */}
          {device.vlan !== undefined && device.vlan > 0 && (
            <span className="shrink-0 rounded border border-border px-1 font-mono text-[10px] text-text-muted">
              {t('devices.detail.vlan')} {device.vlan}
            </span>
          )}
          {/* NETPULSE-ONE-LEGION: badge del agente facet caído (la caja
              plegada nunca vuelve; el device lleva la noticia). */}
          {device.facet && !device.facet.online && (
            <span className="shrink-0 rounded-full bg-warn/10 px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-warn">
              {t('devices.facet.down', { label: device.facet.label })}
            </span>
          )}
        </div>
        <div className="truncate text-caption text-text-muted">
          {variant === 'compact' ? (
            <span>
              {routerName(device.routerId)} · {device.band}
            </span>
          ) : (
            <span className="inline-flex items-center gap-1.5 font-mono text-mono-sm">
              {device.ip ? (
                device.ip
              ) : (
                // #2111: cliente asociado sin dirección. La marca dice lo que
                // la fila no puede enseñar, en vez de dejar el hueco.
                <span
                  className="rounded bg-warn/10 px-1.5 py-0.5 font-sans text-[10px] font-medium uppercase tracking-wide text-warn"
                  title={
                    device.band !== 'cable' && device.band !== '—'
                      ? t('devices.noIpHint')
                      : undefined
                  }
                >
                  {t('devices.noIp')}
                </span>
              )}
              {device.mac !== '—' && <span className="text-text-muted/70"> · {device.mac}</span>}
            </span>
          )}
        </div>
      </div>
      {variant === 'full' && (
        <div className="hidden items-center gap-2 md:flex">
          <span className="rounded-full bg-elevated px-2 py-0.5 text-caption font-medium text-text-secondary">
            {routerName(device.routerId)}
          </span>
          <span className="rounded-full bg-elevated px-2 py-0.5 font-mono text-caption text-text-secondary">
            {device.band}
          </span>
          {device.signalDbm !== null && (
            <span className="font-mono text-mono-sm text-text-muted">{device.signalDbm} dBm</span>
          )}
        </div>
      )}
      {variant === 'compact' && (
        <Sparkline
          data={device.sparkline}
          width={60}
          height={20}
          className="hidden shrink-0 text-accent transition-all sm:block"
        />
      )}
      <div className="flex shrink-0 items-center gap-2">
        <span className="font-mono text-mono-sm text-accent">
          {device.trafficMbps >= 1 ? fmtEs(device.trafficMbps, 1) : fmtEs(device.trafficMbps, 2)} Mbps
        </span>
        <SignalIcon dbm={device.signalDbm} />
      </div>
    </div>
  )
}
