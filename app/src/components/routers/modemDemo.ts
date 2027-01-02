import type { ModemInfo, OpenPortsInfo, ModemPoint } from '@/data/types'

/** Mobile modem of the demo: the 5G backup line of the gateway. */
const demoModems: Record<string, ModemInfo[]> = {
  flint2: [
    {
      name: 'wwmodem_auto', state: 'READY', rat: '5G-NSA', manufacturer: 'Quectel', model: 'RG502Q-EA',
      firmware: 'RG502QEAACR13A02M4G', simName: 'Backup', attached: true, apn: 'internet', operator: 'Demo Mobile',
      pinEnabled: false, tempC: 44, thermalMitigated: false, roaming: false,
      serving: {
        lte: { band: 3, arfcn: 1650, pci: 499, widthMhz: 20, rsrpDbm: -86, rsrqDb: -10, sinrDb: 14, rssiDbm: -57 },
        nr: { mode: 'NSA', band: 78, arfcn: 638016, pci: 211, widthMhz: 100, rsrpDbm: -93, rsrqDb: -11, sinrDb: 17 },
      },
      carriers: [
        { rat: 'lte', role: 'PCC', arfcn: 1650, pci: 499, widthMhz: 20, active: true },
        { rat: 'lte', role: 'SCC', arfcn: 100, pci: 499, widthMhz: 15, active: true },
        { rat: 'lte', role: 'SCC', arfcn: 6200, pci: 113, widthMhz: 10, active: false },
        { rat: 'nr5g', role: 'PCC', arfcn: 638016, pci: 211, widthMhz: 100, active: true },
      ],
    },
  ],
}

export function getDemoModems(id: string): ModemInfo[] | undefined {
  return demoModems[id]
}

/** Made-up but stable history: same range, same drawing. */
export function demoModemSeries(seconds: number, now = Date.now()): ModemPoint[] {
  const n = 240
  return Array.from({ length: n }, (_, i) => {
    const ts = now - (n - 1 - i) * ((seconds * 1000) / n)
    const wave = Math.sin(i / 17) * 3 + Math.sin(i / 5.3) * 1.4 + Math.sin(i * 1.9) * 0.8
    const lte = { rsrpDbm: -86 + wave, rsrqDb: -10 + wave / 4, sinrDb: 14 + wave / 1.5, rssiDbm: -57 + wave, widthMhz: i % 90 < 60 ? 35 : 20 }
    // The 5G leg drops for a while: that is what a gap looks like.
    if (i > 120 && i < 142) return { ts, lte }
    const drift = Math.cos(i / 23) * 4 + Math.sin(i * 1.3)
    return { ts, lte, nr: { rsrpDbm: -93 + drift, rsrqDb: -11 + drift / 4, sinrDb: 17 + drift / 1.5, widthMhz: 100 } }
  })
}

/** #2671: what the demo gateway lets in from the Internet. */
export const demoOpenPorts: OpenPortsInfo = {
  items: [
    { kind: 'forward', name: 'Web', proto: 'tcp', ports: '443', dest: '192.168.8.10' },
    { kind: 'router', name: 'WireGuard', proto: 'udp', ports: '51820' },
    { kind: 'upnp', name: 'PS5', proto: 'udp', ports: '9308', dest: '192.168.8.31' },
  ],
}
