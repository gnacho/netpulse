import { motion, useReducedMotion } from 'framer-motion'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { Router } from '@/data/mock'
import type { WanInfo } from '@/data/types'
import { SectionHeader } from '@/components/SectionHeader'
import { getRouterExtras, PeerKind, portPeerDetail, portPeerLabel } from '@/components/routers/routerExtras'
import type { EthPort, RouterExtras, SfpInfo } from '@/components/routers/routerExtras'
import { EMPTY_EXTRAS, useNetPulse } from '@/data/DataProvider'
import { Activity, ChevronDown, ChevronRight, Network } from 'lucide-react'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { fmtTemp, useTempUnit } from '@/lib/temperature'
import { cn } from '@/lib/utils'

/**
 * Panel visual de puertos Ethernet - dibuja las bocas RJ45 del chasis con
 * LEDs de link/actividad, ocupación y qué dispositivo hay en cada boca.
 * Variante compacta (APs con 4 bocas o menos, col-span-5) y ancha (gateway,
 * AP con chasis de 5+ bocas, col-span-12).
 */

/** fmtPortBps: rate de una boca en humano ("12.4 Mbps" · "320 kbps" · "0").
 *  undefined (sin dato todavia) -> "-" para no confundirlo con 0 real. */
function fmtPortBps(bps?: number): string {
  if (bps === undefined || Number.isNaN(bps)) return '-'
  if (bps >= 1e9) return `${(bps / 1e9).toFixed(1)} Gbps`
  if (bps >= 1e6) return `${(bps / 1e6).toFixed(1)} Mbps`
  if (bps >= 1e3) return `${Math.round(bps / 1e3)} kbps`
  return `${Math.round(bps)} bps`
}

function Jack({ port, index, wan }: { port: EthPort; index: number; wan?: WanInfo }) {
  const { t } = useTranslation()
  const reduce = useReducedMotion()
  const isWan = port.id === 'wan'

  const aria = port.up
    ? t('routerDetail.ports.ariaUsed', { label: port.label, connectedTo: portPeerLabel(port) || t('routerDetail.ports.unknownDevice'), speed: port.speed ? `, ${port.speed}` : '' })
    : t('routerDetail.ports.ariaFree', { label: port.label })

  const hasWanInfo = isWan && wan && (wan.proto || wan.publicIp || wan.ipv6 || wan.gateway || (wan.dns?.length ?? 0) > 0)

  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <motion.div
          initial={reduce ? false : { opacity: 0, y: 10 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.3, ease: 'easeOut', delay: 0.08 + index * 0.06 }}
          className="group flex w-[84px] shrink-0 flex-col items-center"
          role="img"
          aria-label={aria}
        >
          {/* LEDs link / act */}
          <div className="mb-1 flex w-9 items-center justify-between">
            <span className={cn('h-1.5 w-1.5 rounded-full', port.up ? 'bg-ok' : 'bg-border-strong/50')} />
            <span
              className={cn(
                'h-1.5 w-1.5 rounded-full',
                port.up ? 'bg-ok' : 'bg-border-strong/50',
                port.up && !reduce && 'animate-pulse',
              )}
            />
          </div>

          {/* Cuerpo del conector */}
          <div
            className={cn(
              'relative h-12 w-12 rounded-md border-2 transition-all duration-150 group-hover:-translate-y-0.5',
              port.up && isWan && 'border-accent/60 bg-canvas shadow-glow-accent',
              port.up && !isWan && 'border-ok/50 bg-canvas',
              !port.up && 'border-border bg-canvas/50',
            )}
          >
            {/* Pines dorados */}
            <div className="absolute inset-x-[7px] top-[5px] flex justify-between">
              {Array.from({ length: 8 }).map((_, i) => (
                <span
                  key={i}
                  className={cn(
                    'h-2.5 w-[2px] rounded-full',
                    port.up ? 'bg-warn/80' : 'bg-border-strong/50',
                  )}
                />
              ))}
            </div>
            {/* Apertura */}
            <div
              className={cn(
                'absolute inset-x-[6px] bottom-[5px] h-[18px] rounded-[3px] border',
                port.up ? 'border-border/80 bg-black/50' : 'border-border/50 bg-black/25',
              )}
            />
          </div>

          {/* Etiquetas */}
          <div className="mt-1.5 w-full text-center">
            <div className={cn('font-mono text-[10px] font-semibold tracking-wide', isWan ? 'text-accent' : 'text-text-secondary')}>
              {port.label}
            </div>
            {port.health && port.up && (
              <div
                className={cn(
                  'mx-auto mt-0.5 inline-block rounded-full px-1.5 py-px font-mono text-[9px] font-bold',
                  port.health.score >= 85 && 'bg-ok/15 text-ok',
                  port.health.score >= 60 && port.health.score < 85 && 'bg-warn/15 text-warn',
                  port.health.score < 60 && 'bg-error/15 text-error',
                )}
              >
                {port.health.score}
              </div>
            )}
            {port.up ? (
              <>
                <div className="mt-0.5 w-full truncate text-caption font-medium text-text-primary">
                  {(() => {
                    const peer = portPeerLabel(port)
                    // #1040: agregación / switch inferido llevan icono de red:
                    // la app ADIVINA el par, no lo conoce.
                    const inferred = (port.deviceCount ?? 0) > 0 || port.peerKind === PeerKind.InferredSwitch
                    const peerWithCue = inferred ? (
                      <span className="inline-flex max-w-full items-center gap-1">
                        <Network className="h-3 w-3 shrink-0 text-text-muted" strokeWidth={1.75} />
                        <span className="truncate">{peer}</span>
                      </span>
                    ) : (
                      peer
                    )
                    return peer && peer === port.label ? (
                      <span className="font-mono text-[10px] text-text-muted">{port.deviceMac ?? ''}</span>
                    ) : peer && port.deviceMac ? (
                      <Link
                        to={`/devices?q=${encodeURIComponent(port.deviceMac)}`}
                        className="transition-colors hover:text-accent hover:underline"
                        onClick={(e) => e.stopPropagation()}
                      >
                        {peerWithCue}
                      </Link>
                    ) : peer ? (
                      peerWithCue
                    ) : (
                      t('routerDetail.ports.inUse')
                    )
                  })()}
                  {port.lldpPeers && port.lldpPeers.length > 1 && (
                    <span className="ml-1 shrink-0 font-mono text-[9px] text-text-muted">
                      +{port.lldpPeers.length - 1}
                    </span>
                  )}
                </div>
                {port.speed && <div className="font-mono text-[10px] text-text-muted">{port.speed}</div>}
                {(port.rxBps !== undefined || port.txBps !== undefined) && (
                  <div className="font-mono text-[10px] text-text-muted">
                    ↓{fmtPortBps(port.rxBps)} ↑{fmtPortBps(port.txBps)}
                  </div>
                )}
              </>
            ) : (
              <div className="mt-0.5 text-caption text-text-muted">{t('routerDetail.ports.free')}</div>
            )}
          </div>
        </motion.div>
      </TooltipTrigger>
      <TooltipContent
        side="top"
        align="center"
        sideOffset={6}
        className="w-max min-w-56 max-w-[24rem] border border-border-strong bg-elevated text-text-primary shadow-xl"
      >
        {!port.up ? (
          <span className="text-caption text-text-muted">{t('routerDetail.ports.freeLabel', { label: port.label })}</span>
        ) : (
          <div>
            {/* Cabecera: etiqueta + estado */}
            <div className="flex items-center justify-between gap-2">
              <span className="font-display text-sm font-semibold text-text-primary">{port.label}</span>
              <span className="flex items-center gap-1.5 text-caption text-text-secondary">
                <span className="h-1.5 w-1.5 rounded-full bg-ok" aria-hidden="true" />
                {port.speed ?? t('routerDetail.ports.inUse')}
              </span>
            </div>

            {isWan && hasWanInfo ? (
              /* Boca WAN: conexión a Internet */
              <div className="mt-1 text-caption leading-snug text-text-secondary">
                {(() => {
                  const peer = portPeerLabel(port)
                  return peer ? <div>{peer}</div> : null
                })()}
                {wan!.proto && <div className="mt-0.5 font-mono text-caption text-accent">{wan!.proto.toUpperCase()}</div>}
              </div>
            ) : (
              /* Boca LAN: dispositivo conectado. #2182: si LLDP anuncia a
                 varios vecinos (uplink hacia un switch), se listan todos en
                 vez de nombrar solo al primero. */
              (() => {
                const peers = port.lldpPeers ?? []
                if (peers.length > 1) {
                  return (
                    <div className="mt-1">
                      <div className="text-[10px] uppercase tracking-[0.06em] text-text-muted">
                        {t('routerDetail.ports.lldpPeers')}
                      </div>
                      <ul className="mt-0.5 space-y-0.5">
                        {peers.map((peer, i) => {
                          const name = peer.chassis || peer.portDesc || peer.mgmt
                          if (!name) return null
                          return (
                            <li key={`${peer.chassis ?? ''}-${peer.portDesc ?? ''}-${i}`} className="text-caption text-text-primary">
                              {name}
                              {peer.mgmt && <span className="font-mono text-text-muted"> · {peer.mgmt}</span>}
                              {peer.portDesc && peer.chassis && (
                                <span className="text-text-muted"> · {peer.portDesc}</span>
                              )}
                            </li>
                          )
                        })}
                      </ul>
                    </div>
                  )
                }
                const peer = portPeerLabel(port)
                return peer ? (
                  <div className="mt-1 text-caption font-medium text-text-primary">
                    {peer}
                  </div>
                ) : null
              })()
            )}

            {isWan && hasWanInfo && wan ? (
              <div className="mt-2 grid grid-cols-2 gap-1.5">
                {wan.publicIp && <MiniStat label={t('routerDetail.ports.wanPublicIp')} value={wan.publicIp} />}
                {wan.ipv6 && <MiniStat label={t('routerDetail.ports.wanIpv6')} value={wan.ipv6} />}
                {wan.gateway && <MiniStat label={t('routerDetail.ports.wanGateway')} value={wan.gateway} />}
                {wan.dns && wan.dns.length > 0 && (
                  <div className="col-span-2">
                    <MiniStat label={t('routerDetail.ports.wanDns')} value={wan.dns.join(' · ')} />
                  </div>
                )}
              </div>
            ) : (
              (port.deviceMac || port.deviceCount || port.detail) && (
                <div className="mt-2 grid grid-cols-2 gap-1.5">
                  {port.deviceMac && <MiniStat label="MAC" value={port.deviceMac} />}
                  {(port.detail || port.deviceCount) && <MiniStat label={t('routerDetail.ports.deviceDetail')} value={portPeerDetail(port)} />}
                  {(port.rxBps !== undefined || port.txBps !== undefined) && (
                    <div className="col-span-2">
                      <MiniStat
                        label={t('routerDetail.ports.traffic')}
                        value={`↓ ${fmtPortBps(port.rxBps)} · ↑ ${fmtPortBps(port.txBps)}`}
                      />
                    </div>
                  )}
                  {(port.rxErrors ?? 0) + (port.txErrors ?? 0) > 0 && (
                    <div className="col-span-2">
                      <MiniStat
                        label={t('routerDetail.ports.errors')}
                        value={`RX ${port.rxErrors ?? 0} · TX ${port.txErrors ?? 0}`}
                      />
                    </div>
                  )}
                </div>
              )
            )}
            {port.sfp && <SfpDetail sfp={port.sfp} />}
          </div>
        )}
      </TooltipContent>
    </Tooltip>
  )
}

/** SfpDetail: sección SFP del tooltip (temperatura, potencia óptica, vendor). */
function SfpDetail({ sfp }: { sfp: SfpInfo }) {
  const { t } = useTranslation()
  const [tempUnit] = useTempUnit()
  const tempHot = sfp.temperature > 70
  const rxLow = sfp.rxPower < -14
  return (
    <div className="mt-2 border-t border-border/40 pt-2">
      <div className="mb-1 flex items-center gap-1 text-caption font-medium text-text-secondary">
        <Activity className="h-3 w-3" aria-hidden="true" />
        {t('routerDetail.ports.sfpTitle')}
      </div>
      <div className="grid grid-cols-2 gap-1.5">
        <MiniStat
          label={t('routerDetail.ports.sfpTemp')}
          value={fmtTemp(sfp.temperature, tempUnit, 1)}
        />
        <MiniStat
          label={t('routerDetail.ports.sfpRx')}
          value={`${sfp.rxPower.toFixed(1)} dBm`}
        />
        <MiniStat
          label={t('routerDetail.ports.sfpTx')}
          value={`${sfp.txPower.toFixed(1)} dBm`}
        />
        {sfp.vendor && <MiniStat label={t('routerDetail.ports.sfpVendor')} value={sfp.vendor} />}
      </div>
      {(tempHot || rxLow) && (
        <div className="mt-1 text-caption text-warn">
          {tempHot && t('routerDetail.ports.sfpWarnTemp')}
          {tempHot && rxLow && ' · '}
          {rxLow && t('routerDetail.ports.sfpWarnRx')}
        </div>
      )}
    </div>
  )
}

/** MiniStat: celda de dato del tooltip (mismo patrón que la topología).
 *  #1149: el valor hace wrap (break-words) en vez de truncar: lo único que
 *  importa (IP, MAC, detalle) no se recorta por la derecha; el tooltip ya
 *  crece con el contenido hasta max-w y aquí cae a una segunda línea. */
function MiniStat({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-lg bg-canvas/60 px-2 py-1.5">
      <div className="text-caption uppercase tracking-[0.06em] text-text-muted">{label}</div>
      <div className="break-words font-mono text-mono-sm text-text-primary" title={value}>
        {value}
      </div>
    </div>
  )
}

// FAMILY_LABEL_KEY (#1125): familia ifType (IANA) -> clave i18n de la
// etiqueta del grupo de interfaces virtuales. El server emite las cinco de
// ifType ("lag"|"vlan"|"bridge"|"tunnel"|"virtual") y, desde #1757, "wifi"
// para las interfaces AP del agente (phy0-ap0, wlan0: /proc/net/dev no da
// ifType, así que se reconoce por nombre).
const FAMILY_LABEL_KEY: Record<string, string> = {
  lag: 'routerDetail.ports.fam_lag',
  vlan: 'routerDetail.ports.fam_vlan',
  bridge: 'routerDetail.ports.fam_bridge',
  tunnel: 'routerDetail.ports.fam_tunnel',
  wifi: 'routerDetail.ports.fam_wifi',
  virtual: 'routerDetail.ports.fam_virtual',
  // #2009: la interfaz de CPU de algunos switches (ifType other(1)) ya no
  // cuenta como boca, pero sigue listada en el grupo virtual.
  cpu: 'routerDetail.ports.fam_cpu',
}

export function PortPanel({ router, extras, className, snmpStats }: {
  router: Router
  extras?: RouterExtras
  className?: string
  snmpStats?: { ok?: number; fail?: number; lastErr?: string }
}) {
  const { t } = useTranslation()
  const { isDemo, wan } = useNetPulse()
  const ex = extras ?? (isDemo ? getRouterExtras(router.id) : EMPTY_EXTRAS)
  // #1125: las interfaces no físicas (LAG/VLAN/bridge/túnel/virtual) ya no se
  // descartan (#1115): se listan en la sección colapsada de abajo. El chasis
  // y el contador usados/total solo cuentan bocas físicas.
  const ports = ex.ethPorts.filter((p) => !p.family)
  const virtualPorts = ex.ethPorts.filter((p) => p.family)
  const [virtualOpen, setVirtualOpen] = useState(() => localStorage.getItem('np-ports-virtual-open') === '1')
  const toggleVirtual = () =>
    setVirtualOpen((v) => {
      const next = !v
      localStorage.setItem('np-ports-virtual-open', next ? '1' : '0')
      return next
    })
  const used = ports.filter((p) => p.up).length
  // #1757: VLAN de una interfaz no física, cruzando su nombre con la tabla de
  // VLANs del router (la misma regla que usa la topología: PVID manda y sin
  // PVID se toma la primera entrada). En un AP las interfaces AP aparecen
  // como puertos del bridge, así que esto dice a qué VLAN sirve cada SSID.
  const vlanOfIface = (p: EthPort) => {
    const name = p.iface ?? p.label
    const entry = router.vlans?.find((e) => e.port === name)
    return entry ? (entry.vlans.find((v) => v.pvid) ?? entry.vlans[0]) : undefined
  }
  const wirelessUplink = ex.backhaul?.kind === 'wireless'
  // #1383: la info WAN del contexto es la del gateway; pintarla en la boca
  // "wan" de cualquier otra unidad (p.ej. un AP cuyo uplink entra por su ex
  // boca WAN) le cuelga una IP pública y DNS que no son suyos.
  const jackWan = router.roleBadge === 'Principal' ? wan : undefined

  // Separador visual tras el puerto WAN
  const wanPorts = ports.filter((p) => p.id === 'wan')
  const lanPorts = ports.filter((p) => p.id !== 'wan')

  return (
    <section className={cn('rounded-2xl border border-border bg-surface p-5 md:p-6', className)}>
      <SectionHeader title={t('routerDetail.ports.title')} />
      <p className="mt-1 text-caption text-text-muted">
        {t('routerDetail.ports.usedOf', { used, total: ports.length, count: ports.length })}
        {wirelessUplink && t('routerDetail.ports.wirelessUplink')}
      </p>

      {/* #930: salud del sondeo SNMP del switch (último error en tooltip). */}
      {snmpStats && snmpStats.ok !== undefined && (
        <p
          className="mt-1.5 inline-flex items-center gap-1.5 rounded-md bg-elevated/60 px-2 py-0.5 font-mono text-caption text-text-secondary"
          title={snmpStats.lastErr || undefined}
        >
          <Activity className="h-3 w-3 text-text-muted" aria-hidden="true" />
          {t('routerDetail.snmp.summary', { ok: snmpStats.ok, fail: snmpStats.fail ?? 0 })}
        </p>
      )}

      {/* Chasis: TODAS las bocas en una sola horizontal (sin wrap); si no
          caben (móvil, chasis largos), scroll horizontal en vez de apilar.
          #929: excepción para chasis muy largos (>16 bocas, p. ej. switches
          de 24-48 puertos): ahí el scroll horizontal es peor que un wrap. */}
      <div
        className={cn(
          'mt-4 items-start gap-x-4 rounded-xl border border-border/70 bg-elevated/40 px-4 py-4',
          ports.length > 16 ? 'flex flex-wrap gap-y-3' : 'flex flex-nowrap overflow-x-auto',
        )}
      >
        {wanPorts.map((p, i) => (
          <Jack key={p.id} port={p} index={i} wan={jackWan} />
        ))}
        {wanPorts.length > 0 && lanPorts.length > 0 && (
          <div className="mx-1 h-[104px] w-px shrink-0 self-center bg-border/70" aria-hidden="true" />
        )}
        {lanPorts.map((p, i) => (
          <Jack key={p.id} port={p} index={wanPorts.length + i} />
        ))}
      </div>

      {/* Leyenda */}
      <div className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-caption text-text-muted">
        <span className="inline-flex items-center gap-1.5">
          <span className="h-1.5 w-1.5 rounded-full bg-ok" /> {t('routerDetail.ports.inUse')}
        </span>
        <span className="inline-flex items-center gap-1.5">
          <span className="h-1.5 w-1.5 rounded-full bg-border-strong/50" /> {t('routerDetail.ports.free')}
        </span>
        {ports.some((p) => p.id === 'wan' && p.up) && (
          <span className="inline-flex items-center gap-1.5">
            <span className="font-mono text-[10px] font-semibold text-accent">WAN</span> {t('routerDetail.ports.internetLink')}
          </span>
        )}
      </div>

      {/* #1125: las interfaces no físicas (LAG/VLAN/bridge/túnel) se listan
          aquí, agrupadas y colapsadas por defecto, en vez de desaparecer de
          la tarjeta (#1115): nada se oculta y el chasis queda limpio. El
          estado plegado se recuerda. */}
      {virtualPorts.length > 0 && (
        <div className="mt-4 rounded-xl border border-border/70 bg-elevated/40">
          <button
            type="button"
            onClick={toggleVirtual}
            aria-expanded={virtualOpen}
            className="flex w-full cursor-pointer items-center gap-2 px-4 py-2.5 text-caption font-medium text-text-secondary transition-colors hover:text-text-primary"
          >
            {virtualOpen ? (
              <ChevronDown className="h-3.5 w-3.5" strokeWidth={1.75} aria-hidden />
            ) : (
              <ChevronRight className="h-3.5 w-3.5" strokeWidth={1.75} aria-hidden />
            )}
            {t('routerDetail.ports.virtualGroup', { count: virtualPorts.length })}
          </button>
          {virtualOpen && (
            <ul className="border-t border-border/60 px-4 py-2">
              {virtualPorts.map((p) => {
                const vl = vlanOfIface(p)
                const hasRate = p.rxBps !== undefined || p.txBps !== undefined
                return (
                <li key={p.id} className="flex items-center gap-3 py-1.5 text-caption">
                  <span className="inline-flex w-16 shrink-0 justify-center rounded border border-border px-1.5 py-0.5 font-mono text-[10px] font-semibold uppercase tracking-wide text-text-muted">
                    {t(FAMILY_LABEL_KEY[p.family ?? ''] ?? 'routerDetail.ports.fam_virtual', { defaultValue: p.family })}
                  </span>
                  <span className="truncate font-mono text-mono-sm text-text-primary">{p.label}</span>
                  {vl && (
                    <span
                      className="shrink-0 rounded border border-border px-1 font-mono text-[10px] text-text-muted"
                      title={vl.name ? `${t('routerDetail.vlans.id')} ${vl.id} · ${vl.name}` : `${t('routerDetail.vlans.id')} ${vl.id}`}
                    >
                      {t('routerDetail.vlans.id')} {vl.id}
                    </span>
                  )}
                  <span className="ml-auto inline-flex shrink-0 items-center gap-2">
                    {hasRate && (
                      <span className="font-mono text-[10px] text-text-muted">
                        ↓ {fmtPortBps(p.rxBps)} ↑ {fmtPortBps(p.txBps)}
                      </span>
                    )}
                    {p.speed && <span className="text-text-muted">{p.speed}</span>}
                    <span
                      className={p.up ? 'h-1.5 w-1.5 rounded-full bg-ok' : 'h-1.5 w-1.5 rounded-full bg-border-strong/50'}
                      title={p.up ? t('routerDetail.ports.inUse') : t('routerDetail.ports.free')}
                    />
                  </span>
                </li>
                )
              })}
            </ul>
          )}
        </div>
      )}
    </section>
  )
}
