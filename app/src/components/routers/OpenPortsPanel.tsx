import { ArrowRight, DoorOpen } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { Device, OpenPort, OpenPortsInfo } from '@/data/types'
import { SectionHeader } from '@/components/SectionHeader'
import { StatusPill } from '@/components/StatusPill'

function portText(t: (k: string) => string, proto: string, ports?: string): string {
  const range = ports ? ports.replaceAll(',', ', ') : t('routerDetail.openPorts.allPorts')
  return proto === 'all' ? range : `${proto.toUpperCase()} ${range}`
}

function Row({ item, devices }: { item: OpenPort; devices: Device[] }) {
  const { t } = useTranslation()
  const device = item.dest ? devices.find((d) => d.ip === item.dest) : undefined
  const target =
    item.kind === 'router'
      ? t('routerDetail.openPorts.router')
      : item.kind === 'network' && item.dest && !item.dest.includes(':')
        ? t('routerDetail.openPorts.network', { zone: item.dest })
        : (device?.name ?? item.dest)
  return (
    <li className="flex flex-wrap items-center gap-x-2.5 gap-y-1 py-2.5">
      <span className="font-mono text-mono-sm text-text-primary">{portText(t, item.proto, item.ports)}</span>
      <ArrowRight className="h-3.5 w-3.5 shrink-0 text-text-muted" strokeWidth={1.75} aria-hidden="true" />
      <span className="font-medium text-text-primary">{target}</span>
      {device && device.name !== item.dest && (
        <span className="font-mono text-mono-sm text-text-secondary">{item.dest}</span>
      )}
      {item.destPort && (
        <span className="text-caption text-text-muted">
          {t('routerDetail.openPorts.toPort', { port: item.destPort })}
        </span>
      )}
      {item.name && <span className="min-w-0 break-words text-caption text-text-muted">{item.name}</span>}
      <span className="flex-1" />
      {item.source && <StatusPill tone="muted" label={t('routerDetail.openPorts.onlyFrom', { source: item.source })} />}
      {item.kind === 'upnp' && <StatusPill tone="info" label="UPnP" />}
      {item.kind === 'network' && <StatusPill tone="info" label="IPv6" />}
      {!item.ports && <StatusPill tone="warn" label={t('routerDetail.openPorts.everything')} />}
    </li>
  )
}

/**
 * What the router lets in from the Internet (#2671), read from its firewall
 * and from UPnP. It shows, it does not close: the router's panel does that.
 */
export function OpenPortsPanel({ info, devices }: { info: OpenPortsInfo; devices: Device[] }) {
  const { t } = useTranslation()
  const items = info.items ?? []
  return (
    <section className="rounded-2xl border border-border bg-surface p-5 md:p-6 lg:col-span-12">
      <div className="flex items-center gap-2">
        <DoorOpen className="h-4 w-4 text-text-muted" strokeWidth={1.75} aria-hidden="true" />
        <SectionHeader title={t('routerDetail.openPorts.title')} />
      </div>
      {items.length === 0 ? (
        <p className="mt-3 text-sm text-text-secondary">{t('routerDetail.openPorts.none')}</p>
      ) : (
        <ul className="mt-3 divide-y divide-border/60">
          {items.map((it, i) => (
            <Row key={`${it.kind}-${it.proto}-${it.ports}-${it.dest}-${i}`} item={it} devices={devices} />
          ))}
        </ul>
      )}
      <p className="mt-3 text-caption text-text-muted">{t('routerDetail.openPorts.note')}</p>
    </section>
  )
}
