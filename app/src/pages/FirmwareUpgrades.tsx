import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { useNetPulse } from '@/data/DataProvider'
import { useAuth } from '@/data/AuthContext'
import { useServicesVisibility } from '@/hooks/useServicesVisibility'
import { AlertCircle, CalendarClock, ChevronRight, Cpu, Download, PartyPopper, Radar, RefreshCw, Rocket, ShieldCheck, Terminal, TriangleAlert } from 'lucide-react'
import { cn } from '@/lib/utils'
import { dateLocale, relTimeFromTs } from '@/i18n'
import { findAgentFor } from '@/lib/agentMatch'
import { AgentBackupButton } from '@/components/routers/AgentBackupButton'
import SwitchFirmwareSection from '@/components/firmware/SwitchFirmwareSection'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Switch } from '@/components/ui/switch'

interface FirmwareUpgrade {
  id: number
  routerId: string
  targetVersion: string
  targetUrl: string
  checksum: string
  status: string
  error?: string
  backupPath?: string
  startedAt: number
  finishedAt?: number
  /** Epoch ms UTC de una programación desatendida (#494); ausente = flujo manual. */
  scheduledFor?: number
  /** Motor del upgrade (#761): owut (ASU) o vacío (URL+checksum). */
  engine?: string
}

interface FirmwareItem {
  routerId: string
  name: string
  model: string
  currentVersion: string
  targetVersion: string
  targetUrl: string
  checksum: string
  /** Método preferido de la tarjeta (#1414): auto/owut/url/upload. */
  method?: string
  detectedModel?: string
  detectedBoard?: string
  detectedVersion?: string
  detectedTarget?: string
  upgrade?: FirmwareUpgrade
}

/** Resultado de la detección + check de owut por router (#695). */
interface OwutStatus {
  owutAvailable: boolean
  checkRan: boolean
  upgradeAvailable: boolean
  buildable: boolean
  /** Destino real que ASU construiría según el check (#1773). */
  versionTo?: string
  missingPkgs?: string[]
  /** #1769: paquetes que el router ya excluye de sus propias builds
   *  (attendedsysupgrade.owut.remove). Se ofrecen como relleno del campo. */
  removeConfigured?: string[]
  rawOutput?: string
  error?: string
  /** #1977: diagnostico del servidor cuando el check no dejo salida. */
  message?: string
  /** #1978: comando exacto que se lanzo en la unidad. */
  command?: string
  /** #1978: owut pide --force (downgrades en un salto de version mayor). */
  needsForce?: boolean
}

/** Versiones destino que ASU puede construir (#761). */
interface OwutVersion {
  version: string
  branch: string
  latest?: boolean
  newer?: boolean
}

interface OwutVersionsResp {
  current: string
  owutAvailable: boolean
  vendorFirmware?: string
  versions: OwutVersion[]
  error?: string
}

/** Programación recurrente (#761). */
interface RecurrenceCfg {
  enabled: boolean
  kind: 'once' | 'weekly' | 'monthly'
  atMs?: number
  dayOfWeek?: number
  dayOfMonth?: number
  time?: string
  lastRunMs?: number
}

const STATUS_COLORS: Record<string, string> = {
  requested: 'bg-amber-500/10 text-amber-600 dark:text-amber-400 border-amber-500/30',
  running: 'bg-blue-500/10 text-blue-600 dark:text-blue-400 border-blue-500/30',
  downloading: 'bg-blue-500/10 text-blue-600 dark:text-blue-400 border-blue-500/30',
  backing_up: 'bg-purple-500/10 text-purple-600 dark:text-purple-400 border-purple-500/30',
  verifying: 'bg-cyan-500/10 text-cyan-600 dark:text-cyan-400 border-cyan-500/30',
  flashing: 'bg-orange-500/10 text-orange-600 dark:text-orange-400 border-orange-500/30',
  rebooting: 'bg-indigo-500/10 text-indigo-600 dark:text-indigo-400 border-indigo-500/30',
  done: 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400 border-emerald-500/30',
  failed: 'bg-rose-500/10 text-rose-600 dark:text-rose-400 border-rose-500/30',
  scheduled: 'bg-indigo-500/10 text-indigo-600 dark:text-indigo-400 border-indigo-500/30',
}

/** Paquetes del propio stack: sus ficheros sobreviven al update
 * (NetPulse los añade a /etc/sysupgrade.conf antes de flashear). */
const STACK_PKGS = new Set(['netgrip', 'netpulse-agent', 'owpanel'])

/** versionRe: misma regla que el backend para aceptar un targetVersion. */
const versionRe = /^\d+\.\d+(\.\d+)?(-[a-zA-Z0-9.]+)?$/

/** majorJumpJS: mismo criterio que el backend (primer componente distinto). */
function majorJumpJS(current: string, target: string): boolean {
  if (!current || !target) return false
  return current.split('.')[0] !== target.split('.')[0]
}

/** dowLabel: nombre del día de la semana en el idioma de la UI. */
function dowLabel(lang: string, dow: number): string {
  // 13-Sep-2026 es domingo: día i = 13 + i.
  return new Date(2026, 8, 13 + dow).toLocaleDateString(lang, { weekday: 'long' })
}

export default function FirmwareUpgrades() {
  const { t, i18n } = useTranslation()
  const auth = useAuth()
  const { routers, agents } = useNetPulse()
  // #1146: la visibilidad de la página la controla el toggle de Servicios.
  const [services] = useServicesVisibility()
  const isAdmin = auth?.role === 'admin'

  const [items, setItems] = useState<FirmwareItem[]>([])
  const [edits, setEdits] = useState<Record<string, Partial<FirmwareItem>>>({})
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  const [confirmId, setConfirmId] = useState<string | null>(null)
  // #629: estado de "autodetectar imagen" por router.
  const [resolveBusy, setResolveBusy] = useState<Record<string, boolean>>({})
  // #695: estado del check owut por router.
  const [owutBusy, setOwutBusy] = useState<Record<string, boolean>>({})
  const [owutResult, setOwutResult] = useState<Record<string, OwutStatus>>({})
  // #761: versiones para el desplegable e instalación de owut.
  const [owutVersions, setOwutVersions] = useState<Record<string, OwutVersionsResp>>({})
  // #1414: pasos owut por pasos (download) y subida de imagen local.
  const [owutDlBusy, setOwutDlBusy] = useState<Record<string, boolean>>({})
  const [owutDlOutput, setOwutDlOutput] = useState<Record<string, string>>({})
  // #1769: la imagen solo puede flashearse tras un download exitoso de esta
  // sesión (el server además pre-comprueba /tmp/firmware.bin por SSH).
  const [owutDlOk, setOwutDlOk] = useState<Record<string, boolean>>({})
  const [uploadBusy, setUploadBusy] = useState<Record<string, boolean>>({})
  const [uploadInfo, setUploadInfo] = useState<Record<string, { name: string; size: number; checksum: string }>>({})
  // #1414: SHA256 de referencia introducido por el admin para contrastarlo
  // con el calculado por el server al subir la imagen.
  const [uploadExpected, setUploadExpected] = useState<Record<string, string>>({})
  const [uploadVerify, setUploadVerify] = useState<Record<string, 'match' | 'mismatch'>>({})
  // #1414: backups de config en el server (lista perezosa por tarjeta).
  const [fwBackups, setFwBackups] = useState<Record<string, { name: string; size: number; ts: number }[]>>({})
  const [fwBackupsLoaded, setFwBackupsLoaded] = useState<Record<string, boolean>>({})

  const loadFwBackups = async (id: string) => {
    if (fwBackupsLoaded[id]) return
    setFwBackupsLoaded((prev) => ({ ...prev, [id]: true }))
    try {
      const res = await fetch(`/api/firmware-backups/${encodeURIComponent(id)}`)
      if (!res.ok) return
      const body = (await res.json()) as { name: string; size: number; ts: number }[]
      setFwBackups((prev) => ({ ...prev, [id]: body }))
    } catch {
      /* el bloque queda vacío; se reintenta al replegar de nuevo */
      setFwBackupsLoaded((prev) => ({ ...prev, [id]: false }))
    }
  }
  const [versionsBusy, setVersionsBusy] = useState<Record<string, boolean>>({})
  const [installBusy, setInstallBusy] = useState<Record<string, boolean>>({})
  const [owutConfirmId, setOwutConfirmId] = useState<string | null>(null)
  // #1769: confirmación para escribir la lista de exclusión en el router.
  const [excludeConfirmId, setExcludeConfirmId] = useState<string | null>(null)
  // #761: paquetes a excluir de la build ASU (locales sin feed, p. ej. netgrip).
  const [removePkgs, setRemovePkgs] = useState<Record<string, string>>({})
  // #1978: confirmacion explicita para aceptar los avisos de owut (--force).
  const [owutForce, setOwutForce] = useState<Record<string, boolean>>({})
  // #761: upgrade done cuya fiesta ya se cerro (routerId -> upgrade.id).
  const [dismissedDone, setDismissedDone] = useState<Record<string, number>>({})
  // #761: programación recurrente.
  const [recurrence, setRecurrence] = useState<Record<string, RecurrenceCfg>>({})
  const [recNext, setRecNext] = useState<Record<string, number>>({})
  const [scheduleId, setScheduleId] = useState<string | null>(null)
  const [recKind, setRecKind] = useState<'once' | 'weekly' | 'monthly'>('once')
  const [recAt, setRecAt] = useState('')
  const [recDow, setRecDow] = useState(1)
  const [recDom, setRecDom] = useState(1)
  const [recTime, setRecTime] = useState('04:00')

  const sortedRouters = useMemo(() => {
    return [...routers].sort((a, b) => (a.roleBadge === 'Principal' ? -1 : 1) || a.name.localeCompare(b.name))
  }, [routers])

  // Solo dispositivos con OpenWrt vanilla: son los únicos actualizables
  // desde aquí (los GL.iNet se actualizan por su propia vía; SNMP y
  // externos quedan fuera de esta página y se gestionan donde corresponde).
  const compatibleItems = useMemo(() => {
    const compatIds = new Set(sortedRouters.filter((r) => !r.type || r.type === 'openwrt').map((r) => r.id))
    return items.filter((it) => compatIds.has(it.routerId) || !sortedRouters.some((r) => r.id === it.routerId))
  }, [items, sortedRouters])
  const hiddenCount = items.length - compatibleItems.length

  const fetchItems = async () => {
    setLoading(true)
    setError('')
    try {
      const res = await fetch('/api/firmware-upgrades')
      if (!res.ok) throw new Error(await res.text())
      const data = (await res.json()) as FirmwareItem[]
      setItems(data)
      // #761: al completar un upgrade, el check previo (banner verde / salida)
      // queda caduco: fuera, que no vuelva tras el exito.
      const nowMs = Date.now()
      data.forEach((it) => {
        if (
          it.upgrade?.status === 'done' &&
          it.upgrade.finishedAt &&
          nowMs / 1000 - it.upgrade.finishedAt < 600
        ) {
          setOwutResult((prev) => {
            if (!prev[it.routerId]) return prev
            const next = { ...prev }
            delete next[it.routerId]
            return next
          })
        }
      })
      const initialEdits: Record<string, Partial<FirmwareItem>> = {}
      data.forEach((it) => {
        // #477 P2 / #761: modelo y versión actual SIEMPRE prefilleados con
        // lo detectado del board info; solo editables sin detección posible.
        initialEdits[it.routerId] = {
          model: it.detectedBoard || it.detectedModel || it.model || '',
          currentVersion: it.detectedVersion || it.currentVersion || '',
          targetVersion: it.targetVersion || it.detectedVersion || '',
          targetUrl: it.targetUrl,
          checksum: it.checksum,
        }
      })
      // #1898: no pisar las ediciones locales al recargar. El auto-refresco
      // de un upgrade en curso (cada 10 s) devolvía el desplegable al target
      // del servidor mientras el usuario estaba eligiendo otra versión.
      setEdits((prev) => {
        const next = { ...initialEdits }
        data.forEach((it) => {
          const p = prev[it.routerId]
          if (!p) return
          next[it.routerId] = {
            ...next[it.routerId],
            targetVersion: p.targetVersion ?? it.targetVersion ?? it.detectedVersion ?? '',
            targetUrl: p.targetUrl ?? it.targetUrl,
            checksum: p.checksum ?? it.checksum,
          }
        })
        return next
      })
    } catch (e) {
      setError(String(e))
    } finally {
      setLoading(false)
    }
  }

  const loadRecurrence = async (id: string) => {
    try {
      const res = await fetch(`/api/firmware-upgrades/${encodeURIComponent(id)}/recurrence`)
      if (!res.ok) return
      const body = (await res.json()) as { recurrence: RecurrenceCfg; nextRunMs?: number }
      setRecurrence((prev) => ({ ...prev, [id]: body.recurrence }))
      const next = body.nextRunMs ?? 0
      setRecNext((prev) => ({ ...prev, [id]: next }))
    } catch {
      // fail-silent
    }
  }

  // #761: versiones del desplegable (owut versions en el router).
  const fetchVersions = async (id: string) => {
    setVersionsBusy((prev) => ({ ...prev, [id]: true }))
    try {
      const res = await fetch(`/api/firmware-upgrades/${encodeURIComponent(id)}/owut-versions`)
      const body = (await res.json().catch(() => ({}))) as OwutVersionsResp
      if (!res.ok) throw new Error((body as { error?: { message?: string } })?.error?.message ?? `HTTP ${res.status}`)
      setOwutVersions((prev) => ({ ...prev, [id]: body }))
    } catch (e) {
      setOwutVersions((prev) => ({ ...prev, [id]: { current: '', owutAvailable: false, versions: [], error: String(e) } }))
    } finally {
      setVersionsBusy((prev) => ({ ...prev, [id]: false }))
    }
  }

  useEffect(() => {
    fetchItems()
  }, [])

  // Al cargar items: recurrencia y versiones por router (admin).
  useEffect(() => {
    if (items.length && isAdmin) {
      items.forEach((it) => {
        void loadRecurrence(it.routerId)
        if (!owutVersions[it.routerId]) void fetchVersions(it.routerId)
      })
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [items])

  // #761: auto-refresco mientras haya un upgrade en curso (owut tarda y el
  // router se reinicia al final; el estado vive en el server).
  const anyActive = items.some((it) => {
    const s = it.upgrade?.status
    return !!s && s !== 'done' && s !== 'failed'
  })
  useEffect(() => {
    if (!anyActive) return
    const iv = setInterval(() => void fetchItems(), 10_000)
    return () => clearInterval(iv)
  }, [anyActive])

  // Barra de progreso fluida: reloj local de 1s mientras hay upgrade activo
  // (patron del ticker de agentes #691; el fetch sigue a 10 s).
  const [nowSec, setNowSec] = useState(() => Math.floor(Date.now() / 1000))
  useEffect(() => {
    if (!anyActive) return
    const iv = setInterval(() => setNowSec(Math.floor(Date.now() / 1000)), 1000)
    return () => clearInterval(iv)
  }, [anyActive])

  const updateEdit = (id: string, patch: Partial<FirmwareItem>) => {
    if (patch.targetVersion !== undefined) {
      // #1769: la imagen descargada corresponde al target con el que se
      // generó; al cambiar el target hay que volver a descargar.
      setOwutDlOk((prev) => ({ ...prev, [id]: false }))
    }
    setEdits((prev) => ({ ...prev, [id]: { ...prev[id], ...patch } }))
  }

  // #629: resolver la imagen del firmware a partir del board info detectado
  // (vía /image) y prerrellenar targetVersion/targetUrl/checksum. Se resuelve
  // para la versión objetivo ya escrita (edits), o la detectada si no hay.
  const resolveImage = async (id: string) => {
    const e = edits[id]
    if (!e) return
    setResolveBusy((prev) => ({ ...prev, [id]: true }))
    setError('')
    try {
      const item = items.find((x) => x.routerId === id)
      const ver = e.targetVersion || item?.detectedVersion || ''
      const qs = ver ? `?version=${encodeURIComponent(ver)}` : ''
      const res = await fetch(`/api/firmware-upgrades/${encodeURIComponent(id)}/image${qs}`)
      if (!res.ok) {
        const body = await res.json().catch(() => ({}))
        throw new Error(body?.error?.message ?? body?.message ?? `HTTP ${res.status}`)
      }
      const img = (await res.json()) as { version?: string; url: string; checksum?: string }
      setEdits((prev) => ({
        ...prev,
        [id]: {
          ...prev[id],
          targetVersion: prev[id]?.targetVersion || img.version || '',
          targetUrl: img.url,
          checksum: img.checksum || '',
        },
      }))
    } catch (err) {
      setError(String(err))
    } finally {
      setResolveBusy((prev) => ({ ...prev, [id]: false }))
    }
  }

  // #695/#761: comprobar con owut ("Comprobar").
  const runOwutCheck = async (id: string, target?: string) => {
    setOwutBusy((prev) => ({ ...prev, [id]: true }))
    setError('')
    try {
      const res = await fetch(`/api/firmware-upgrades/${encodeURIComponent(id)}/owut-check`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ targetVersion: target || '' }),
      })
      const body = await res.json().catch(() => ({}))
      if (!res.ok) throw new Error(body.message ?? body.error ?? (await res.text()))
      const status = body as OwutStatus
      setOwutResult((prev) => ({ ...prev, [id]: status }))
      // #1769: si el router ya excluye paquetes de sus propias builds, se
      // rellena el campo con esa lista para no retipearla. Nunca se pisa lo
      // que el usuario haya escrito, y sigue sin enviarse nada que él no vea.
      const configured = status.removeConfigured ?? []
      if (configured.length > 0) {
        setRemovePkgs((prev) => (prev[id]?.trim() ? prev : { ...prev, [id]: configured.join(' ') }))
      }
    } catch (err) {
      // #1977: el fallo se pinta en la propia tarjeta, no solo en el aviso
      // de la cabecera de la pagina, que queda fuera de vista al hacer scroll.
      setOwutResult((prev) => ({
        ...prev,
        [id]: {
          owutAvailable: true,
          checkRan: false,
          upgradeAvailable: false,
          buildable: false,
          error: String(err),
        },
      }))
    } finally {
      setOwutBusy((prev) => ({ ...prev, [id]: false }))
    }
  }

  // #1769: añade a attendedsysupgrade.owut.remove los paquetes que ASU
  // reporta como missing. Escribe configuración en el router, así que solo
  // corre tras la confirmación del admin.
  const addRouterExclusions = async (id: string) => {
    const pkgs = owutResult[id]?.missingPkgs ?? []
    if (pkgs.length === 0) return
    setBusy((prev) => ({ ...prev, [id]: 'exclude' }))
    setError('')
    try {
      const res = await fetch(`/api/firmware-upgrades/${encodeURIComponent(id)}/owut-exclusions`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ packages: pkgs }),
      })
      const body = await res.json().catch(() => ({}))
      if (!res.ok) throw new Error(body?.error?.message ?? body?.message ?? `HTTP ${res.status}`)
      const list: string[] = body.removeConfigured ?? []
      setOwutResult((prev) => (prev[id] ? { ...prev, [id]: { ...prev[id], removeConfigured: list } } : prev))
      if (list.length > 0) setRemovePkgs((prev) => ({ ...prev, [id]: list.join(' ') }))
      setExcludeConfirmId(null)
    } catch (err) {
      setError(String(err))
    } finally {
      setBusy((prev) => ({ ...prev, [id]: '' }))
    }
  }

  // #761: instalar owut en el router (apk/opkg).
  const installOwut = async (id: string) => {
    setInstallBusy((prev) => ({ ...prev, [id]: true }))
    setError('')
    try {
      const res = await fetch(`/api/firmware-upgrades/${encodeURIComponent(id)}/owut-install`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({}),
      })
      const body = await res.json().catch(() => ({}))
      if (!res.ok) throw new Error(body?.error?.message ?? body?.message ?? `HTTP ${res.status}`)
      await fetchVersions(id)
      await runOwutCheck(id)
    } catch (err) {
      setError(String(err))
    } finally {
      setInstallBusy((prev) => ({ ...prev, [id]: false }))
    }
  }

  // #1898: persistir el target es también lo que hace que la selección del
  // desplegable se quede donde el usuario la dejó. Vive aparte del botón
  // Guardar porque el desplegable lo llama solo, sin estado "busy".
  const postTarget = async (id: string, e: Partial<FirmwareItem>) => {
    const res = await fetch(`/api/firmware-upgrades/${encodeURIComponent(id)}/target`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        model: e.model ?? '',
        currentVersion: e.currentVersion ?? '',
        targetVersion: e.targetVersion ?? '',
        targetUrl: e.targetUrl ?? '',
        checksum: e.checksum ?? '',
      }),
    })
    if (!res.ok) {
      const body = await res.json().catch(() => ({}))
      throw new Error(body?.error?.message ?? body?.message ?? `HTTP ${res.status}`)
    }
    // Sin recarga completa: la tarjeta refleja lo guardado y el resto de
    // ediciones locales (URL, checksum, exclusiones) no se toca.
    setItems((prev) => prev.map((it) => (it.routerId === id ? { ...it, targetVersion: e.targetVersion ?? '' } : it)))
  }

  const saveTarget = async (id: string) => {
    const e = edits[id]
    if (!e) return
    setBusy((prev) => ({ ...prev, [id]: 'save' }))
    try {
      await postTarget(id, e)
      await fetchItems()
    } catch (err) {
      setError(String(err))
    } finally {
      setBusy((prev) => ({ ...prev, [id]: '' }))
    }
  }

  // #1898: elegir una versión la guarda en el acto. Antes el cambio vivía solo
  // en `edits` (estado local de la página), así que al refrescar o al salir y
  // volver el desplegable regresaba al target que tuviera el servidor.
  const chooseTarget = (item: FirmwareItem, value: string) => {
    updateEdit(item.routerId, { targetVersion: value })
    const e = { ...edits[item.routerId], targetVersion: value }
    // Sin modelo detectado el servidor rechaza el target: la selección se
    // queda local (y ya no la pisa la recarga) hasta que haya modelo.
    if (!e.model) return
    setError('')
    postTarget(item.routerId, e).catch((err) => setError(String(err)))
  }

  // #519: descartar el aviso de un intento de upgrade fallido/obsoleto.
  const dismissUpgrade = async (id: string) => {
    setBusy((prev) => ({ ...prev, [id]: 'dismiss' }))
    try {
      const res = await fetch(`/api/firmware-upgrades/${encodeURIComponent(id)}/failure`, { method: 'DELETE' })
      if (!res.ok) throw new Error(await res.text())
      await fetchItems()
    } catch (err) {
      setError(String(err))
    } finally {
      setBusy((prev) => ({ ...prev, [id]: '' }))
    }
  }

  // #1776: un intento que lleva mas de 15 min en requested/running/rebooting
  // esta atascado (el router no volvio, el SSH murio y nadie cerro el
  // registro). El reset lo borra para poder relanzar sin llamar a la API a
  // mano. Un intento reciente se respeta: puede estar trabajando de verdad.
  const STALE_UPGRADE_MS = 15 * 60 * 1000
  const isStaleUpgrade = (item: FirmwareItem) => {
    const s = item.upgrade?.status
    if (s !== 'requested' && s !== 'running' && s !== 'rebooting') return false
    return Date.now() - (item.upgrade?.startedAt ?? 0) * 1000 > STALE_UPGRADE_MS
  }
  const resetUpgrade = async (id: string) => {
    setBusy((prev) => ({ ...prev, [id]: 'reset' }))
    try {
      const res = await fetch(`/api/firmware-upgrades/${encodeURIComponent(id)}/reset`, { method: 'POST' })
      if (!res.ok) throw new Error(await res.text())
      await fetchItems()
    } catch (err) {
      setError(String(err))
    } finally {
      setBusy((prev) => ({ ...prev, [id]: '' }))
    }
  }

  const startUpgrade = async (id: string) => {
    setBusy((prev) => ({ ...prev, [id]: 'upgrade' }))
    try {
      const res = await fetch(`/api/firmware-upgrades/${encodeURIComponent(id)}/upgrade`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({}),
      })
      const body = await res.json().catch(() => ({}))
      if (!res.ok) throw new Error(body.message ?? (await res.text()))
      await fetchItems()
    } catch (err) {
      setError(String(err))
    } finally {
      setBusy((prev) => ({ ...prev, [id]: '' }))
    }
  }

  // #761: attended upgrade vía owut/ASU desde lo detectado/elegido.
  const startOwutUpgrade = async (id: string) => {
    const e = edits[id]
    if (!e?.targetVersion) return
    setBusy((prev) => ({ ...prev, [id]: 'upgrade' }))
    try {
      const res = await fetch(`/api/firmware-upgrades/${encodeURIComponent(id)}/owut-upgrade`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          targetVersion: e.targetVersion,
          removePackages: (removePkgs[id] ?? '').split(/[\s,]+/).filter(Boolean),
          force: !!owutForce[id],
        }),
      })
      const body = await res.json().catch(() => ({}))
      if (!res.ok) throw new Error(body?.error?.message ?? body?.message ?? `HTTP ${res.status}`)
      await fetchItems()
    } catch (err) {
      setError(String(err))
    } finally {
      setBusy((prev) => ({ ...prev, [id]: '' }))
    }
  }

  // #1414: método preferido de la tarjeta (selector auto/owut/url/upload).
  const setMethod = async (id: string, method: string) => {
    try {
      const res = await fetch(`/api/firmware-upgrades/${encodeURIComponent(id)}/method`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ method }),
      })
      const body = await res.json().catch(() => ({}))
      if (!res.ok) throw new Error(body?.error?.message ?? body?.message ?? `HTTP ${res.status}`)
      await fetchItems()
    } catch (err) {
      setError(String(err))
    }
  }

  // #1414: subir una imagen desde local. El server la guarda, calcula el
  // sha256 y la deja como target del flujo clásico (URL servida por el
  // propio server, alcanzable por el agente).
  const uploadImage = async (id: string, file: File) => {
    setUploadBusy((prev) => ({ ...prev, [id]: true }))
    setError('')
    try {
      const fd = new FormData()
      fd.append('image', file)
      const res = await fetch(`/api/firmware-upgrades/${encodeURIComponent(id)}/image`, { method: 'POST', body: fd })
      const body = await res.json().catch(() => ({}))
      if (!res.ok) throw new Error(body?.error?.message ?? body?.message ?? `HTTP ${res.status}`)
      setUploadInfo((prev) => ({ ...prev, [id]: { name: body.name ?? file.name, size: body.size ?? file.size, checksum: body.checksum ?? '' } }))
      // #1414: contrasta con el SHA256 de referencia, si el admin lo dio.
      const expected = (uploadExpected[id] ?? '').trim().toLowerCase()
      const computed = (body.checksum ?? '').trim().toLowerCase()
      if (expected && computed) {
        setUploadVerify((prev) => ({ ...prev, [id]: expected === computed ? 'match' : 'mismatch' }))
      } else {
        setUploadVerify((prev) => {
          const next = { ...prev }
          delete next[id]
          return next
        })
      }
      await fetchItems()
    } catch (err) {
      setError(String(err))
    } finally {
      setUploadBusy((prev) => ({ ...prev, [id]: false }))
    }
  }

  // #1414: paso intermedio del flujo owut por pasos: construye y descarga la
  // imagen en el router SIN flashear, para revisar antes de instalar.
  // #1769: acepta SOLO la lista de exclusión que el usuario escribió a mano
  // (owut -r). Sin lista, ASU rechaza los routers con paquetes de terceros
  // y su mensaje es el que hay que ver: nada de exclusión silenciosa.
  const runOwutDownload = async (id: string, targetOverride?: string, force = false) => {
    const e = edits[id]
    setOwutDlBusy((prev) => ({ ...prev, [id]: true }))
    setOwutDlOk((prev) => ({ ...prev, [id]: false }))
    setOwutDlOutput((prev) => ({ ...prev, [id]: '' }))
    setError('')
    try {
      const stored = (removePkgs[id] ?? '').trim()
      const removePackages = stored ? stored.split(/[\s,]+/).filter(Boolean) : []
      const res = await fetch(`/api/firmware-upgrades/${encodeURIComponent(id)}/owut-download`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ targetVersion: targetOverride || e?.targetVersion || '', removePackages, force }),
      })
      const body = await res.json().catch(() => ({}))
      if (!res.ok) {
        setOwutDlOutput((prev) => ({ ...prev, [id]: String(body.output ?? body?.message ?? `HTTP ${res.status}`) }))
        throw new Error(body?.message ?? `HTTP ${res.status}`)
      }
      setOwutDlOutput((prev) => ({ ...prev, [id]: String(body.output ?? '') }))
      setOwutDlOk((prev) => ({ ...prev, [id]: true }))
    } catch (err) {
      setError(String(err))
    } finally {
      setOwutDlBusy((prev) => ({ ...prev, [id]: false }))
    }
  }

  // #1414: paso final del flujo owut por pasos: flashea la imagen descargada.
  const runOwutInstallImage = async (id: string) => {
    setBusy((prev) => ({ ...prev, [id]: 'upgrade' }))
    try {
      const res = await fetch(`/api/firmware-upgrades/${encodeURIComponent(id)}/owut-install-image`, { method: 'POST' })
      const body = await res.json().catch(() => ({}))
      if (!res.ok) throw new Error(body?.error?.message ?? body?.message ?? `HTTP ${res.status}`)
      await fetchItems()
    } catch (err) {
      setError(String(err))
    } finally {
      setBusy((prev) => ({ ...prev, [id]: '' }))
    }
  }

  // #761: guardar la programación recurrente (una vez / semanal / mensual).
  const saveRecurrence = async (id: string) => {
    setError('')
    const payload: RecurrenceCfg = { enabled: true, kind: recKind }
    if (recKind === 'once') {
      if (!recAt) {
        setError(t('firmwareUpgrades.recNeedDate'))
        return
      }
      payload.atMs = new Date(recAt).getTime()
    } else if (recKind === 'weekly') {
      payload.dayOfWeek = recDow
      payload.time = recTime
    } else {
      payload.dayOfMonth = recDom
      payload.time = recTime
    }
    try {
      // #1898: el disparo programado flashea el target GUARDADO en el servidor
      // (`runRecurrenceShot`), no el que este diálogo enseña. Si difieren se
      // guarda primero: programar sin target guardado desactivaba la
      // recurrencia al vencer con "no firmware target saved".
      const edit = edits[id]
      const item = items.find((x) => x.routerId === id)
      if (edit?.model && edit.targetVersion && edit.targetVersion !== item?.targetVersion) {
        await postTarget(id, edit)
      }
      const res = await fetch(`/api/firmware-upgrades/${encodeURIComponent(id)}/recurrence`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      })
      const body = await res.json().catch(() => ({}))
      if (!res.ok) throw new Error(body?.error?.message ?? body?.message ?? `HTTP ${res.status}`)
      setScheduleId(null)
      await loadRecurrence(id)
    } catch (err) {
      setError(String(err))
    }
  }

  const removeRecurrence = async (id: string) => {
    try {
      const res = await fetch(`/api/firmware-upgrades/${encodeURIComponent(id)}/recurrence`, { method: 'DELETE' })
      if (!res.ok) throw new Error(await res.text())
      await loadRecurrence(id)
    } catch (err) {
      setError(String(err))
    }
  }

  const upgradeActive = (item: FirmwareItem) => {
    const s = item.upgrade?.status
    return !!s && s !== 'done' && s !== 'failed' && s !== 'scheduled'
  }

  // #494: cancelar una programación one-shot aún no iniciada (legacy).
  const cancelSchedule = async (id: string) => {
    setBusy((prev) => ({ ...prev, [id]: 'cancel' }))
    try {
      const res = await fetch(`/api/firmware-upgrades/${encodeURIComponent(id)}/schedule`, { method: 'DELETE' })
      if (!res.ok) throw new Error(await res.text())
      await fetchItems()
    } catch (err) {
      setError(String(err))
    } finally {
      setBusy((prev) => ({ ...prev, [id]: '' }))
    }
  }

  const scheduledPending = (item: FirmwareItem) => item.upgrade?.status === 'scheduled'

  // #477: el upgrade usa el target GUARDADO (no el buffer de edición), así
  // que el modal resume exactamente lo que se va a flashear.
  const confirmItem = items.find((i) => i.routerId === confirmId)
  const confirmName = confirmItem
    ? sortedRouters.find((r) => r.id === confirmItem.routerId)?.name ?? confirmItem.name
    : ''
  const owutConfirm = items.find((i) => i.routerId === owutConfirmId)
  const owutConfirmName = owutConfirm
    ? sortedRouters.find((r) => r.id === owutConfirm.routerId)?.name ?? owutConfirm.name
    : ''
  const scheduleItem = items.find((i) => i.routerId === scheduleId)
  const scheduleName = scheduleItem
    ? sortedRouters.find((r) => r.id === scheduleItem.routerId)?.name ?? scheduleItem.name
    : ''

  // Oculta con el toggle de Servicios: aviso en vez de contenido (patrón rack).
  if (!services.actualizaciones) {
    return (
      <div className="flex h-full flex-col">
        <div className="mx-auto my-auto max-w-md rounded-xl border border-border bg-surface p-6 text-center">
          <TriangleAlert size={24} className="mx-auto mb-2 text-warn" aria-hidden />
          <p className="text-sm font-semibold text-text-primary">{t('firmwareUpgrades.disabledTitle')}</p>
          <p className="mt-1 text-[13px] text-text-secondary">{t('firmwareUpgrades.disabledText')}</p>
        </div>
      </div>
    )
  }

  return (
    <div className="space-y-4 md:space-y-5">
      <header className="flex flex-wrap items-end justify-between gap-x-4 gap-y-3">
        <div>
          <nav aria-label={t('common.breadcrumb')} className="mb-1 flex items-center gap-1 text-caption text-text-muted">
            <Link to="/" className="transition-colors hover:text-accent">{t('common.home')}</Link>
            <ChevronRight className="h-3 w-3" strokeWidth={1.75} aria-hidden />
            <span className="text-text-secondary" aria-current="page">{t('nav.firmwareUpgrades')}</span>
          </nav>
          <p className="mt-0.5 text-sm text-text-secondary">{t('firmwareUpgrades.subtitle')}</p>
        </div>
        <button
          onClick={fetchItems}
          disabled={loading}
          aria-label={t('common.refresh')}
          title={t('common.refresh')}
          className="inline-flex h-9 w-9 items-center justify-center rounded-lg border border-border bg-surface text-text-primary transition-colors hover:bg-elevated disabled:opacity-50"
        >
          <RefreshCw className={cn('h-4 w-4', loading && 'animate-spin')} strokeWidth={1.75} />
        </button>
      </header>

      {!isAdmin && (
        <div className="flex items-start gap-3 rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-3 text-sm text-amber-700 dark:text-amber-300">
          <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" strokeWidth={1.75} />
          <span>{t('common.adminOnly')}</span>
        </div>
      )}

      {/* #1444: estado del chequeo periódico de releases (cadencia + último chequeo). */}
      <ReleasesCheckCard />

      <ConfigBackupScheduleCard />

      {error && (
        <div className="flex items-start gap-3 rounded-xl border border-rose-500/40 bg-rose-500/10 px-4 py-3 text-sm text-rose-600 dark:text-rose-400">
          <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" strokeWidth={1.75} />
          <span>{error}</span>
        </div>
      )}

      {items.length === 0 && !loading && (
        <div className="rounded-2xl border border-border bg-surface p-8 text-center text-sm text-text-secondary">
          <p>{t('firmwareUpgrades.empty')}</p>
          {items.length > 0 && <p className="mt-1 text-xs text-text-muted">{t('firmwareUpgrades.compatibleNote', { count: items.length })}</p>}
        </div>
      )}

      {hiddenCount > 0 && (
        <p className="mb-3 text-[12px] text-text-muted" data-testid="fw-compat-note">
          {t('firmwareUpgrades.compatibleNote', { count: hiddenCount })}
        </p>
      )}

      <div className="grid gap-4">
        {compatibleItems.map((item) => {
          const e = edits[item.routerId] ?? {}
          const active = upgradeActive(item)
          const scheduled = scheduledPending(item)
          const owut = owutResult[item.routerId]
          const versions = owutVersions[item.routerId]
          const vendorFw = versions?.vendorFirmware
          const owutAvail = !vendorFw && (owut?.owutAvailable ?? versions?.owutAvailable ?? false)
          const detectedCurrent = item.detectedVersion || e.currentVersion || ''
          const detectedModel = item.detectedBoard || item.detectedModel || ''
          const rec = recurrence[item.routerId]
          const targetSel = e.targetVersion ?? ''
          // #1414: método de la tarjeta. auto = comportamiento actual (owut y
          // URL visibles a la vez).
          const m = item.method || 'auto'
          const uploaded = uploadInfo[item.routerId]
          const hasUploadedImage = (item.targetUrl ?? '').includes('/api/firmware-image/') || !!uploaded
          // Opciones del desplegable (#761): la instalada + superiores (si
          // las hubiera) + el target ya guardado (downgrade explícito previo).
          const currentVer = item.detectedVersion || ''
          const opts: string[] = []
          if (currentVer && !opts.includes(currentVer)) opts.push(currentVer)
          if (
            item.targetVersion &&
            item.targetVersion !== currentVer &&
            versionRe.test(item.targetVersion) &&
            !opts.includes(item.targetVersion)
          ) {
            opts.push(item.targetVersion)
          }
          ;(versions?.versions ?? [])
            .filter((v) => v.newer)
            .forEach((v) => {
              if (!opts.includes(v.version)) opts.push(v.version)
            })
          // #1773: el Version-to del check es la fuente fiable del siguiente
          // destino (la lista de `owut versions` suele ir antigua).
          if (
            owut?.versionTo &&
            owut.versionTo !== currentVer &&
            versionRe.test(owut.versionTo) &&
            !opts.includes(owut.versionTo)
          ) {
            opts.push(owut.versionTo)
          }
          // #1779: objetivo por defecto = última versión disponible, para no
          // flashear a ciegas la versión instalada por olvidar el desplegable.
          const latestOpt =
            owut?.versionTo && owut.versionTo !== currentVer
              ? owut.versionTo
              : ((versions?.versions ?? []).filter((v) => v.newer).map((v) => v.version).pop() ?? '')
          const effTarget = targetSel || latestOpt
          const majorWarn = majorJumpJS(detectedCurrent, effTarget)
          // #761: exito reciente (owut done < 10 min sin cerrar): fiesta.
          const justDone =
            item.upgrade &&
            item.upgrade.status === 'done' &&
            item.upgrade.engine === 'owut' &&
            item.upgrade.finishedAt &&
            Date.now() / 1000 - item.upgrade.finishedAt < 600 &&
            dismissedDone[item.routerId] !== item.upgrade.id
          if (justDone && item.upgrade) {
            const up = item.upgrade
            const dur = Math.max(1, (up.finishedAt ?? up.startedAt) - up.startedAt)
            return (
              <div key={item.routerId} className="rounded-2xl border border-emerald-500/30 bg-emerald-500/5 p-5" data-testid="fw-success">
                <div className="mb-6 flex items-center gap-3">
                  <Cpu className="h-5 w-5 text-accent" strokeWidth={1.75} />
                  <div>
                    <h2 className="text-base font-semibold text-text-primary">
                      {sortedRouters.find((r) => r.id === item.routerId)?.name ?? item.name}
                    </h2>
                    <p className="text-xs text-text-muted">{detectedModel || item.model || t('common.unknown')}</p>
                  </div>
                </div>
                <div className="flex flex-col items-center gap-3 py-6 text-center">
                  <PartyPopper className="h-16 w-16 text-emerald-500" strokeWidth={1.5} />
                  <p className="text-lg font-semibold text-text-primary">{t('firmwareUpgrades.successTitle')}</p>
                  <p className="max-w-md text-sm text-text-secondary">
                    {t('firmwareUpgrades.successBody', {
                      to: up.targetVersion,
                      dur: String(dur),
                    })}
                  </p>
                  <button
                    type="button"
                    onClick={() => {
                      setDismissedDone((prev) => ({ ...prev, [item.routerId]: up.id }))
                      setOwutResult((prev) => {
                        if (!prev[item.routerId]) return prev
                        const next = { ...prev }
                        delete next[item.routerId]
                        return next
                      })
                      void fetchItems()
                    }}
                    className="mt-2 inline-flex h-9 items-center gap-2 rounded-lg bg-accent px-4 text-sm font-medium text-canvas transition-colors hover:bg-accent/90"
                  >
                    {t('firmwareUpgrades.successDismiss')}
                  </button>
                </div>
              </div>
            )
          }
          // #761: mientras corre el upgrade, la tarjeta ES el proceso (icono,
          // fase, barra y consola); el resto del formulario desaparece.
          if (active && item.upgrade) {
            const up = item.upgrade
            const elapsed = Math.max(0, nowSec - up.startedAt)
            const rebooting = up.status === 'rebooting'
            const pct = rebooting ? 96 : Math.min((elapsed / 300) * 95, 95)
            const phase = rebooting
              ? t('firmwareUpgrades.stepRebooting')
              : elapsed < 90
                ? t('firmwareUpgrades.phaseBuild')
                : elapsed < 300
                  ? t('firmwareUpgrades.phaseDownload')
                  : t('firmwareUpgrades.phaseFlash')
            const stamp = (sec: number) => `${Math.floor(sec / 60)}:${String(sec % 60).padStart(2, '0')}`
            const cmdVer =
              up.targetVersion && item.detectedVersion && up.targetVersion !== item.detectedVersion
                ? ` -V '${up.targetVersion}'`
                : ''
            const lines: string[] = [
              `$ owut upgrade -q${cmdVer}`,
              `[${stamp(0)}] ${t('firmwareUpgrades.consoleContact')}`,
            ]
            if (elapsed >= 10) lines.push(`[${stamp(10)}] ${t('firmwareUpgrades.consoleBuild')}`)
            if (elapsed >= 90) lines.push(`[${stamp(90)}] ${t('firmwareUpgrades.consoleDownload')}`)
            if (elapsed >= 180) lines.push(`[${stamp(180)}] ${t('firmwareUpgrades.consoleVerify')}`)
            if (elapsed >= 300) lines.push(`[${stamp(300)}] ${t('firmwareUpgrades.consoleWrite')}`)
            if (rebooting) lines.push(`[${stamp(elapsed)}] ${t('firmwareUpgrades.consoleReboot')}`)
            return (
              <div key={item.routerId} className="rounded-2xl border border-border bg-surface p-5">
                <div className="mb-6 flex items-center gap-3">
                  <Cpu className="h-5 w-5 text-accent" strokeWidth={1.75} />
                  <div>
                    <h2 className="text-base font-semibold text-text-primary">
                      {sortedRouters.find((r) => r.id === item.routerId)?.name ?? item.name}
                    </h2>
                    <p className="text-xs text-text-muted">{detectedModel || item.model || t('common.unknown')}</p>
                  </div>
                  <span
                    className={cn(
                      'ml-auto rounded-full border px-2.5 py-0.5 text-xs font-medium',
                      STATUS_COLORS[up.status] ?? 'bg-text-muted/10 text-text-muted border-text-muted/30'
                    )}
                  >
                    {t(`firmwareUpgrades.status.${up.status}`, { defaultValue: up.status })}
                  </span>
                </div>

                <div className="flex flex-col items-center gap-3 py-4" data-testid="fw-progress">
                  <RefreshCw className="h-14 w-14 animate-pulse text-accent" strokeWidth={1.5} />
                  <p className="text-sm font-medium text-text-primary">{phase}</p>
                  <p className="font-mono text-xs text-text-muted">{stamp(elapsed)}</p>
                  <div className="w-full max-w-md">
                    <div className="h-1.5 overflow-hidden rounded-full bg-accent/20">
                      <div
                        className="h-full rounded-full bg-accent transition-all duration-1000 ease-linear"
                        style={{ width: `${pct}%` }}
                      />
                    </div>
                  </div>
                  <pre className="mt-2 w-full max-w-md overflow-x-auto whitespace-pre-wrap rounded-lg border border-border bg-canvas px-3 py-2.5 font-mono text-xs leading-relaxed text-text-secondary">
                    {lines.join('\n')}
                    {'\n'}
                    <span className="animate-pulse">▌</span>
                  </pre>
                </div>
              </div>
            )
          }
          return (
            <div
              key={item.routerId}
              className="rounded-2xl border border-border bg-surface p-5"
            >
              <div className="mb-4 flex items-center gap-3">
                <Cpu className="h-5 w-5 text-accent" strokeWidth={1.75} />
                <div>
                  <h2 className="text-base font-semibold text-text-primary">
                    {sortedRouters.find((r) => r.id === item.routerId)?.name ?? item.name}
                  </h2>
                  <p className="text-xs text-text-muted">{detectedModel || item.model || t('common.unknown')}</p>
                </div>
                {item.upgrade && (
                  <span
                    className={cn(
                      'ml-auto rounded-full border px-2.5 py-0.5 text-xs font-medium',
                      STATUS_COLORS[item.upgrade.status] ?? 'bg-text-muted/10 text-text-muted border-text-muted/30'
                    )}
                  >
                    {t(`firmwareUpgrades.status.${item.upgrade.status}`, { defaultValue: item.upgrade.status })}
                  </span>
                )}
                {isAdmin && isStaleUpgrade(item) && (
                  <button
                    onClick={() => void resetUpgrade(item.routerId)}
                    disabled={busy[item.routerId] === 'reset'}
                    title={t('firmwareUpgrades.resetStaleHint')}
                    className="rounded-lg border border-border bg-surface px-2.5 py-1 text-xs font-medium text-text-primary transition-colors hover:bg-canvas disabled:opacity-50"
                  >
                    {busy[item.routerId] === 'reset' ? t('common.loading') : t('firmwareUpgrades.resetStale')}
                  </button>
                )}
              </div>

              <div className="mt-3 flex flex-wrap items-center gap-2">
                <span className="text-caption text-text-muted">{t('firmwareUpgrades.method')}</span>
                <select
                  value={m}
                  onChange={(ev) => void setMethod(item.routerId, ev.target.value)}
                  disabled={!isAdmin}
                  className="rounded-lg border border-border bg-canvas px-2.5 py-1.5 text-xs font-medium text-text-primary disabled:opacity-60"
                >
                  <option value="auto">{t('firmwareUpgrades.methodAuto')}</option>
                  <option value="owut">{t('firmwareUpgrades.methodOwut')}</option>
                  <option value="url">{t('firmwareUpgrades.methodUrl')}</option>
                  <option value="upload">{t('firmwareUpgrades.methodUpload')}</option>
                </select>
              </div>

              <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
                <label className="flex flex-col gap-1">
                  <span className="text-caption text-text-muted">{t('firmwareUpgrades.model')} *</span>
                  <input
                    type="text"
                    value={detectedModel || e.model || ''}
                    onChange={(ev) => updateEdit(item.routerId, { model: ev.target.value })}
                    disabled={!isAdmin || !!detectedModel}
                    className="rounded-lg border border-border bg-canvas px-3 py-2 text-sm text-text-primary disabled:opacity-60"
                    placeholder={detectedModel ? '' : 'glinet-flint2'}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-caption text-text-muted">{t('firmwareUpgrades.currentVersion')}</span>
                  <input
                    type="text"
                    value={detectedCurrent}
                    onChange={(ev) => updateEdit(item.routerId, { currentVersion: ev.target.value })}
                    disabled={!isAdmin || !!item.detectedVersion}
                    className="rounded-lg border border-border bg-canvas px-3 py-2 text-sm text-text-primary disabled:opacity-60"
                    placeholder={item.detectedVersion ? '' : '23.05.3'}
                  />
                </label>
                {!vendorFw && (
                <label className="flex flex-col gap-1">
                  <span className="text-caption text-text-muted">{t('firmwareUpgrades.targetVersion')} *</span>
                  <select
                    value={effTarget}
                    onChange={(ev) => chooseTarget(item, ev.target.value)}
                    disabled={!isAdmin || active || versionsBusy[item.routerId]}
                    className="h-[38px] rounded-lg border border-border bg-canvas px-3 text-sm text-text-primary disabled:opacity-60"
                  >
                    {opts.length === 0 && <option value="">{t('firmwareUpgrades.notDetected')}</option>}
                    {opts.map((v) => {
                      const info = versions?.versions.find((x) => x.version === v)
                      const label = [
                        v,
                        v === currentVer ? t('firmwareUpgrades.installedTag') : '',
                        info?.latest ? t('firmwareUpgrades.latestTag') : '',
                        owut?.versionTo === v ? t('firmwareUpgrades.asuLatestTag') : '',
                      ]
                        .filter(Boolean)
                        .join(' · ')
                      return (
                        <option key={v} value={v}>
                          {label}
                        </option>
                      )
                    })}
                  </select>
                </label>
                )}
              </div>

              {vendorFw && (
                <div className="mt-3 flex items-start gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2.5 text-sm text-amber-700 dark:text-amber-300">
                  <TriangleAlert className="mt-0.5 h-4 w-4 shrink-0" strokeWidth={1.75} />
                  <span>{t('firmwareUpgrades.vendorNote')}</span>
                </div>
              )}

              {!vendorFw && majorWarn && (
                <div className="mt-3 flex items-start gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-sm text-amber-700 dark:text-amber-300">
                  <TriangleAlert className="mt-0.5 h-4 w-4 shrink-0" strokeWidth={1.75} />
                  <span>{t('firmwareUpgrades.majorWarn', { from: detectedCurrent, to: effTarget })}</span>
                </div>
              )}

              {!vendorFw && (m === 'auto' || m === 'url') && (
              <details className="mt-3 rounded-lg border border-border bg-canvas px-3 py-2">
                <summary className="cursor-pointer text-sm font-medium text-text-secondary">
                  {t('firmwareUpgrades.advanced')}
                </summary>
                <div className="mt-3 grid gap-4 sm:grid-cols-2">
                  <label className="flex flex-col gap-1 sm:col-span-2">
                    <span className="text-caption text-text-muted">{t('firmwareUpgrades.targetUrl')}</span>
                    <input
                      type="text"
                      value={e.targetUrl ?? ''}
                      onChange={(ev) => updateEdit(item.routerId, { targetUrl: ev.target.value })}
                      disabled={!isAdmin}
                      className="rounded-lg border border-border bg-canvas px-3 py-2 text-sm text-text-primary disabled:opacity-60"
                      placeholder="https://downloads.openwrt.org/.../openwrt-...-squashfs-sysupgrade.bin"
                    />
                  </label>
                  <label className="flex flex-col gap-1">
                    <span className="text-caption text-text-muted">{t('firmwareUpgrades.checksum')}</span>
                    <input
                      type="text"
                      value={e.checksum ?? ''}
                      onChange={(ev) => updateEdit(item.routerId, { checksum: ev.target.value })}
                      disabled={!isAdmin}
                      className="rounded-lg border border-border bg-canvas px-3 py-2 text-sm text-text-primary disabled:opacity-60"
                      placeholder="sha256"
                    />
                  </label>
                  {isAdmin && item.detectedBoard && (
                    <div className="flex items-end">
                      <button
                        type="button"
                        onClick={() => void resolveImage(item.routerId)}
                        disabled={resolveBusy[item.routerId]}
                        className="inline-flex h-9 items-center gap-1.5 rounded-lg border border-border bg-elevated px-3 text-xs font-medium text-text-secondary transition-colors duration-150 hover:border-accent/40 hover:text-accent disabled:opacity-50"
                      >
                        <Radar className={cn('h-3.5 w-3.5', resolveBusy[item.routerId] && 'animate-pulse')} strokeWidth={1.75} />
                        {resolveBusy[item.routerId] ? t('firmwareUpgrades.detectImageBusy') : t('firmwareUpgrades.detectImage')}
                      </button>
                    </div>
                  )}
                </div>
              </details>
              )}

              {!active && (m === 'auto' || m === 'owut') && (owut || owutDlOutput[item.routerId]) && (
                <div className="mt-3 space-y-2">
                  {owut?.error && (
                    <div className="flex items-start gap-2 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-sm text-rose-600 dark:text-rose-400">
                      <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" strokeWidth={1.75} />
                      <span>{t('firmwareUpgrades.owutCheckFailed')} {owut.error}</span>
                    </div>
                  )}
                  {!owut?.error && owut?.message && (
                    <div className="flex items-start gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-sm text-amber-700 dark:text-amber-300">
                      <TriangleAlert className="mt-0.5 h-4 w-4 shrink-0" strokeWidth={1.75} />
                      <span>{owut.message}</span>
                    </div>
                  )}
                  {owut?.checkRan && owut.buildable && owut.upgradeAvailable && (
                    <div className="flex items-start gap-2 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2.5 text-sm text-emerald-700 dark:text-emerald-300">
                      <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0" strokeWidth={1.75} />
                      <span>{t('firmwareUpgrades.owutUpgradeAvailable')}</span>
                    </div>
                  )}
                  {owut?.checkRan && owut.buildable && !owut.upgradeAvailable && (
                    <div className="flex items-start gap-2 rounded-lg border border-border bg-canvas px-3 py-2.5 text-sm text-text-secondary">
                      <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0 text-text-muted" strokeWidth={1.75} />
                      <span>{t('firmwareUpgrades.owutUpToDate')}</span>
                    </div>
                  )}
                  {owut?.checkRan && !owut.buildable && (
                    <div className="flex items-start gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2.5 text-sm text-amber-700 dark:text-amber-300">
                      <TriangleAlert className="mt-0.5 h-4 w-4 shrink-0" strokeWidth={1.75} />
                      <span>
                        {owut.missingPkgs?.length
                          ? (owut.missingPkgs as string[]).some((pkg) => STACK_PKGS.has(pkg))
                            ? t('firmwareUpgrades.missingPkgsBannerStack', { pkgs: owut.missingPkgs.join(', ') })
                            : t('firmwareUpgrades.missingPkgsBanner', { pkgs: owut.missingPkgs.join(', ') })
                          : `${t('firmwareUpgrades.owutNotBuildable')} ${t('firmwareUpgrades.owutNotBuildableHint')}`}
                      </span>
                      {!!owut.missingPkgs?.length && (
                        <button
                          type="button"
                          onClick={() => setExcludeConfirmId(item.routerId)}
                          disabled={busy[item.routerId] === 'exclude'}
                          className="ml-auto shrink-0 self-center rounded-lg border border-amber-500/40 px-2.5 py-1 text-xs font-medium transition-colors hover:bg-amber-500/10 disabled:opacity-50"
                        >
                          {busy[item.routerId] === 'exclude'
                            ? t('common.loading')
                            : t('firmwareUpgrades.excludeAddRouter')}
                        </button>
                      )}
                    </div>
                  )}
                  {owut?.rawOutput && (
                    <details className="rounded-lg border border-border bg-canvas px-3 py-2">
                      <summary className="cursor-pointer text-sm font-medium text-text-secondary">
                        {t('firmwareUpgrades.owutOutput')}
                      </summary>
                      <pre className="mt-2 overflow-x-auto whitespace-pre-wrap break-all font-mono text-xs leading-relaxed text-text-secondary">
                        {owut.command ? `$ ${owut.command}\n\n` : ''}
                        {owut.rawOutput}
                      </pre>
                    </details>
                  )}
                  {owutDlOutput[item.routerId] && (
                    <details className="rounded-lg border border-border bg-canvas px-3 py-2">
                      <summary className="cursor-pointer text-sm font-medium text-text-secondary">
                        {t('firmwareUpgrades.owutDownloadOutput')}
                      </summary>
                      <pre className="mt-2 overflow-x-auto whitespace-pre-wrap break-all font-mono text-xs leading-relaxed text-text-secondary">
                        {owutDlOutput[item.routerId]}
                      </pre>
                    </details>
                  )}
                </div>
              )}

              {!vendorFw && m === 'upload' && (
                <div className="mt-3 rounded-lg border border-border bg-canvas px-3 py-2.5">
                  <p className="text-sm font-medium text-text-secondary">{t('firmwareUpgrades.uploadTitle')}</p>
                  <p className="mt-0.5 text-xs text-text-muted">{t('firmwareUpgrades.uploadHint')}</p>
                  {/* #1414: SHA256 de referencia (de la publicación de la
                      imagen) para contrastar con el calculado al subir. */}
                  <label className="mt-2 flex flex-col gap-1">
                    <span className="text-caption text-text-muted">{t('firmwareUpgrades.uploadExpected')}</span>
                    <input
                      type="text"
                      value={uploadExpected[item.routerId] ?? ''}
                      onChange={(ev) => {
                        const v = ev.target.value
                        setUploadExpected((prev) => ({ ...prev, [item.routerId]: v }))
                        const computed = (uploaded?.checksum ?? '').trim().toLowerCase()
                        const expected = v.trim().toLowerCase()
                        setUploadVerify((prev) => {
                          const next = { ...prev }
                          if (expected && computed) next[item.routerId] = expected === computed ? 'match' : 'mismatch'
                          else delete next[item.routerId]
                          return next
                        })
                      }}
                      disabled={!isAdmin}
                      placeholder={t('firmwareUpgrades.uploadExpectedPlaceholder')}
                      spellCheck={false}
                      autoComplete="off"
                      className="rounded-lg border border-border bg-surface px-3 py-2 font-mono text-xs text-text-primary disabled:opacity-60"
                    />
                  </label>
                  <div className="mt-2 flex flex-wrap items-center gap-2">
                    <input
                      type="file"
                      accept=".bin,application/octet-stream"
                      disabled={!isAdmin || uploadBusy[item.routerId]}
                      onChange={(ev) => {
                        const f = ev.target.files?.[0]
                        if (f) void uploadImage(item.routerId, f)
                        ev.target.value = ''
                      }}
                      className="text-xs text-text-secondary file:mr-2 file:rounded-lg file:border file:border-border file:bg-elevated file:px-3 file:py-1.5 file:text-xs file:font-medium file:text-text-primary"
                    />
                    {uploadBusy[item.routerId] && <span className="text-xs text-text-muted">{t('firmwareUpgrades.uploadBusy')}</span>}
                  </div>
                  {hasUploadedImage && (
                    <div className="mt-2 space-y-1 text-xs">
                      <p className="text-emerald-700 dark:text-emerald-300">
                        {uploaded
                          ? t('firmwareUpgrades.uploadedInfo', { name: uploaded.name, size: Math.round((uploaded.size / 1024 / 1024) * 10) / 10 })
                          : t('firmwareUpgrades.uploadedSaved')}
                      </p>
                      {uploaded?.checksum && (
                        <p className="break-all font-mono text-text-muted">
                          {t('firmwareUpgrades.uploadComputed')}: {uploaded.checksum}
                        </p>
                      )}
                      {uploadVerify[item.routerId] === 'match' && (
                        <p className="font-medium text-emerald-700 dark:text-emerald-300">{t('firmwareUpgrades.uploadChecksumMatch')}</p>
                      )}
                      {uploadVerify[item.routerId] === 'mismatch' && (
                        <p className="rounded-md border border-rose-500/40 bg-rose-500/10 px-2 py-1 font-medium text-rose-600 dark:text-rose-400">
                          {t('firmwareUpgrades.uploadChecksumMismatch')}
                        </p>
                      )}
                      {uploaded?.checksum && !uploadVerify[item.routerId] && !(uploadExpected[item.routerId] ?? '').trim() && (
                        <p className="rounded-md border border-amber-500/30 bg-amber-500/10 px-2 py-1 text-amber-700 dark:text-amber-300">
                          {t('firmwareUpgrades.uploadChecksumNote')}
                        </p>
                      )}
                    </div>
                  )}
                </div>
              )}

              <div className="mt-3 flex justify-end">
                <AgentBackupButton agent={findAgentFor(agents, item.routerId)} routerId={item.routerId} allowSsh />
              </div>

              <details
                className="mt-3 rounded-lg border border-border bg-canvas px-3 py-2"
                onToggle={(ev) => {
                  if ((ev.target as HTMLDetailsElement).open) void loadFwBackups(item.routerId)
                }}
              >
                <summary className="cursor-pointer text-sm font-medium text-text-secondary">
                  {t('firmwareUpgrades.backupsTitle')}
                </summary>
                <ul className="mt-2 space-y-1">
                  {(fwBackups[item.routerId] ?? []).length === 0 && (
                    <li className="text-xs text-text-muted">{t('firmwareUpgrades.backupsEmpty')}</li>
                  )}
                  {(fwBackups[item.routerId] ?? []).map((b) => (
                    <li key={b.name} className="flex items-center justify-between gap-2 text-xs">
                      <span className="truncate text-text-secondary">
                        {new Date(b.ts * 1000).toLocaleString()} · {Math.round((b.size / 1024) * 10) / 10} KB
                      </span>
                      <a
                        href={`/api/firmware-backups/${encodeURIComponent(item.routerId)}/file?name=${encodeURIComponent(b.name)}`}
                        className="shrink-0 font-medium text-accent hover:underline"
                      >
                        {t('firmwareUpgrades.backupsDownload')}
                      </a>
                    </li>
                  ))}
                </ul>
              </details>

              {item.upgrade?.error && (                <div className="mt-4 flex items-center justify-between gap-3 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-sm text-rose-600 dark:text-rose-400">
                  {/* Timestamp del fallo: un error antiguo NO debe leerse como
                      estado presente del agente (feedback #477). */}
                  <span>
                    {t('firmwareUpgrades.lastFailure')}
                    {relTimeFromTs(item.upgrade.startedAt) ? ` (${relTimeFromTs(item.upgrade.startedAt)})` : ''}:{' '}
                    {item.upgrade.error || t('firmwareUpgrades.emptyFailure')}
                  </span>
                  {isAdmin && (
                    <button
                      onClick={() => void dismissUpgrade(item.routerId)}
                      disabled={busy[item.routerId] === 'dismiss' || active}
                      className="inline-flex h-7 shrink-0 items-center gap-1.5 rounded-lg border border-rose-500/40 px-2.5 text-xs font-medium transition-colors hover:bg-rose-500/10 disabled:opacity-50"
                    >
                      {busy[item.routerId] === 'dismiss' ? t('common.loading') : t('firmwareUpgrades.dismiss')}
                    </button>
                  )}
                </div>
              )}

              {isAdmin && !vendorFw && (
                <div className="mt-4 space-y-3 border-t border-border pt-3">
                  <div className="flex flex-wrap items-center gap-3">
                    {(m === 'auto' || m === 'owut') && !owutAvail && versions !== undefined && (
                      <button
                        type="button"
                        onClick={() => void installOwut(item.routerId)}
                        disabled={installBusy[item.routerId]}
                        title={t('firmwareUpgrades.tipInstallOwut')}
                        className="inline-flex h-9 items-center gap-2 rounded-lg border border-border bg-elevated px-4 text-sm font-medium text-text-primary transition-colors hover:bg-canvas disabled:opacity-50"
                      >
                        <Download className={cn('h-4 w-4', installBusy[item.routerId] && 'animate-pulse')} strokeWidth={1.75} />
                        {installBusy[item.routerId] ? t('firmwareUpgrades.installingOwut') : t('firmwareUpgrades.installOwut')}
                      </button>
                    )}
                    {/* #1769: la exclusión de paquetes es siempre explícita:
                        el campo nace vacío y solo lo que el usuario escriba
                        va al `-r` de owut (download y one-shot). */}
                    {(m === 'auto' || m === 'owut') && owutAvail && (
                      <label className="flex flex-col gap-1">
                        <span className="text-caption text-text-muted">{t('firmwareUpgrades.excludePkgs')}</span>
                        <input
                          type="text"
                          value={removePkgs[item.routerId] ?? ''}
                          onChange={(ev) => setRemovePkgs((prev) => ({ ...prev, [item.routerId]: ev.target.value }))}
                          placeholder="netgrip"
                          className="rounded-lg border border-border bg-canvas px-3 py-2 font-mono text-sm text-text-primary"
                        />
                        <span className="text-xs text-text-muted">{t('firmwareUpgrades.excludePkgsHint')}</span>
                        {(owutResult[item.routerId]?.removeConfigured?.length ?? 0) > 0 && (
                          <span className="text-xs text-text-muted">
                            {t('firmwareUpgrades.excludePkgsFromRouter', {
                              pkgs: (owutResult[item.routerId]?.removeConfigured ?? []).join(', '),
                            })}
                          </span>
                        )}
                        {/* #1978: los saltos de version mayor bajan algunos
                            paquetes y owut no sigue sin --force. Se pide
                            confirmacion, nunca se fuerza por defecto. */}
                        {owutResult[item.routerId]?.needsForce && (
                          <label className="mt-1 flex items-start gap-2 text-xs text-amber-700 dark:text-amber-300">
                            <input
                              type="checkbox"
                              checked={!!owutForce[item.routerId]}
                              onChange={(ev) =>
                                setOwutForce((prev) => ({ ...prev, [item.routerId]: ev.target.checked }))
                              }
                              className="mt-0.5"
                            />
                            <span>
                              {t('firmwareUpgrades.forceDowngrades')}
                              <span className="block text-text-muted">{t('firmwareUpgrades.forceDowngradesHint')}</span>
                            </span>
                          </label>
                        )}
                      </label>
                    )}
                    {/* #1414 (feedback #1414): los tres pasos owut van juntos
                        y en orden, separados del "Actualizar" a pelo. El
                        grupo lleva tooltips que explican qué hace cada botón. */}
                    {(m === 'auto' || m === 'owut') && (
                      <div
                        className="flex flex-wrap items-center gap-2 rounded-xl border border-border bg-surface px-2.5 py-2"
                        role="group"
                        aria-label={t('firmwareUpgrades.owutStepsGroup')}
                      >
                        <button
                          type="button"
                          onClick={() => void runOwutCheck(item.routerId, effTarget)}
                          disabled={owutBusy[item.routerId] || !owutAvail}
                          title={!owutAvail ? t('firmwareUpgrades.owutUnavailable') : t('firmwareUpgrades.checkTooltip')}
                          className="inline-flex h-9 items-center gap-2 rounded-lg border border-border bg-elevated px-4 text-sm font-medium text-text-primary transition-colors hover:bg-canvas disabled:opacity-50"
                        >
                          <Terminal className={cn('h-4 w-4', owutBusy[item.routerId] && 'animate-pulse')} strokeWidth={1.75} />
                          {owutBusy[item.routerId] ? t('firmwareUpgrades.owutBusy') : t('firmwareUpgrades.check')}
                        </button>
                        {owutAvail && (
                          <>
                            <button
                              type="button"
                              onClick={() => {
                                // #1769: la exclusión es explícita; si ASU
                                // necesita quitar paquetes, fallará y su
                                // salida es la que guía al usuario.
                                void runOwutDownload(item.routerId, effTarget, !!owutForce[item.routerId])
                              }}
                              disabled={owutDlBusy[item.routerId] || !!active}
                              title={t('firmwareUpgrades.tipOwutDownload')}
                              className="inline-flex h-9 items-center gap-2 rounded-lg border border-border bg-elevated px-4 text-sm font-medium text-text-primary transition-colors hover:bg-canvas disabled:opacity-50"
                            >
                              <Download className={cn('h-4 w-4', owutDlBusy[item.routerId] && 'animate-pulse')} strokeWidth={1.75} />
                              {owutDlBusy[item.routerId] ? t('firmwareUpgrades.owutDownloading') : t('firmwareUpgrades.owutDownload')}
                            </button>
                            <button
                              type="button"
                              onClick={() => void runOwutInstallImage(item.routerId)}
                              disabled={!!active || busy[item.routerId] === 'upgrade' || scheduled || !owutDlOk[item.routerId]}
                              title={
                                owutDlOk[item.routerId]
                                  ? t('firmwareUpgrades.tipOwutInstallImage')
                                  : t('firmwareUpgrades.tipOwutInstallNeedsDownload')
                              }
                              className="inline-flex h-9 items-center gap-2 rounded-lg border border-border bg-elevated px-4 text-sm font-medium text-text-primary transition-colors hover:bg-canvas disabled:opacity-50"
                            >
                              <Rocket className="h-4 w-4" strokeWidth={1.75} />
                              {t('firmwareUpgrades.owutInstallImage')}
                            </button>
                          </>
                        )}
                      </div>
                    )}
                    {/* #1414: en modo owut el "Guardar" no hace nada útil (el
                        target viaja en el cuerpo de owut-upgrade; era
                        heredado del flujo URL). Solo se muestra para los
                        métodos que persisten target para el flujo clásico. */}
                    {m !== 'owut' && (
                      <button
                        onClick={() => saveTarget(item.routerId)}
                        disabled={busy[item.routerId] === 'save' || !e.targetVersion || !e.model}
                        title={t('firmwareUpgrades.tipSave')}
                        className="inline-flex h-9 items-center gap-2 rounded-lg bg-accent px-4 text-sm font-medium text-canvas transition-colors hover:bg-accent/90 disabled:opacity-50"
                      >
                        {busy[item.routerId] === 'save' ? t('common.loading') : t('common.save')}
                      </button>
                    )}
                    <button
                      onClick={() => {
                        if (owutAvail && (m === 'auto' || m === 'owut')) {
                          // #1769: sin prerrelleno; la exclusión se decide
                          // en el diálogo, campo a campo.
                          setOwutConfirmId(item.routerId)
                        } else {
                          setConfirmId(item.routerId)
                        }
                      }}
                      disabled={active || busy[item.routerId] === 'upgrade' || scheduled || (!effTarget && !(m === 'upload' && hasUploadedImage))}
                      title={owutAvail && (m === 'auto' || m === 'owut') ? t('firmwareUpgrades.tipUpgradeOwut') : undefined}
                      className="inline-flex h-9 items-center gap-2 rounded-lg border border-border bg-elevated px-4 text-sm font-medium text-text-primary transition-colors hover:bg-canvas disabled:opacity-50"
                    >
                      {active
                        ? t('firmwareUpgrades.inProgress')
                        : busy[item.routerId] === 'upgrade'
                          ? t('common.loading')
                          : t('firmwareUpgrades.upgrade')}
                    </button>
                    <button
                      onClick={() => {
                        const rc = recurrence[item.routerId]
                        setRecKind(rc?.enabled ? rc.kind : 'once')
                        setRecAt('')
                        setScheduleId(item.routerId)
                      }}
                      disabled={active}
                      title={t('firmwareUpgrades.tipSchedule')}
                      className="inline-flex h-9 items-center gap-2 rounded-lg border border-border bg-elevated px-4 text-sm font-medium text-text-primary transition-colors hover:bg-canvas disabled:opacity-50"
                    >
                      <CalendarClock className="h-4 w-4 text-accent" strokeWidth={1.75} />
                      {t('firmwareUpgrades.schedule')}
                    </button>
                  </div>

                  {scheduled ? (
                    // #494: programación one-shot pendiente (legacy).
                    <div className="flex flex-wrap items-center gap-3">
                      <span className="inline-flex items-center gap-1.5 text-sm text-text-secondary">
                        <CalendarClock className="h-4 w-4 text-accent" strokeWidth={1.75} />
                        {t('firmwareUpgrades.scheduledFor', {
                          time: item.upgrade?.scheduledFor ? new Date(item.upgrade.scheduledFor).toLocaleString() : '',
                        })}
                      </span>
                      <button
                        onClick={() => void cancelSchedule(item.routerId)}
                        disabled={busy[item.routerId] === 'cancel'}
                        className="inline-flex h-9 items-center gap-2 rounded-lg border border-border bg-elevated px-4 text-sm font-medium text-text-primary transition-colors hover:bg-canvas disabled:opacity-50"
                      >
                        {busy[item.routerId] === 'cancel' ? t('common.loading') : t('firmwareUpgrades.cancelSchedule')}
                      </button>
                    </div>
                  ) : rec?.enabled ? (
                    <div className="flex flex-wrap items-center gap-3">
                      <span className="inline-flex items-center gap-1.5 text-sm text-text-secondary">
                        <CalendarClock className="h-4 w-4 text-accent" strokeWidth={1.75} />
                        {t('firmwareUpgrades.recScheduled', {
                          when: (recNext[item.routerId] ?? 0) > 0 ? new Date(recNext[item.routerId] ?? 0).toLocaleString() : '',
                          kind: t(`firmwareUpgrades.rec_${rec.kind}`),
                        })}
                      </span>
                      <button
                        onClick={() => void removeRecurrence(item.routerId)}
                        className="inline-flex h-9 items-center gap-2 rounded-lg border border-border bg-elevated px-4 text-sm font-medium text-text-primary transition-colors hover:bg-canvas disabled:opacity-50"
                      >
                        {t('firmwareUpgrades.recRemove')}
                      </button>
                    </div>
                  ) : null}
                </div>
              )}
            </div>
          )
        })}
      </div>

      {/* #2354: switches gestionados RTLPlayground (sin agente ni sysupgrade). */}
      <SwitchFirmwareSection isAdmin={isAdmin} />

      {/* #477: confirmación del motor clásico (URL + checksum). */}
      <AlertDialog open={!!confirmItem} onOpenChange={(open) => !open && setConfirmId(null)}>
        <AlertDialogContent className="max-w-lg">
          <AlertDialogHeader>
            <AlertDialogTitle>{t('firmwareUpgrades.confirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('firmwareUpgrades.confirmReboot')}</AlertDialogDescription>
          </AlertDialogHeader>

          {confirmItem && (
            <div className="space-y-3">
              <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
                <dt className="text-text-muted">{t('firmwareUpgrades.confirmRouter')}</dt>
                <dd className="min-w-0 font-medium text-text-primary">
                  {confirmName}
                  {confirmItem.model ? <span className="font-normal text-text-muted"> · {confirmItem.model}</span> : null}
                </dd>
                <dt className="text-text-muted">{t('firmwareUpgrades.confirmVersion')}</dt>
                <dd className="font-mono text-text-primary">
                  {confirmItem.currentVersion || t('common.unknown')} → {confirmItem.targetVersion}
                </dd>
                <dt className="text-text-muted">{t('firmwareUpgrades.confirmImage')}</dt>
                <dd className="min-w-0 break-all font-mono text-xs leading-relaxed text-text-secondary">
                  {confirmItem.targetUrl}
                </dd>
                <dt className="text-text-muted">{t('firmwareUpgrades.checksum')}</dt>
                <dd className="min-w-0 break-all font-mono text-xs leading-relaxed text-text-secondary">
                  {confirmItem.checksum || t('firmwareUpgrades.confirmNoChecksumShort')}
                </dd>
              </dl>

              {confirmItem.checksum ? (
                <div className="flex items-start gap-2.5 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2.5 text-sm text-emerald-700 dark:text-emerald-300">
                  <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0" strokeWidth={1.75} />
                  <span>{t('firmwareUpgrades.confirmVerified')}</span>
                </div>
              ) : (
                <div className="flex items-start gap-2.5 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2.5 text-sm text-amber-700 dark:text-amber-300">
                  <TriangleAlert className="mt-0.5 h-4 w-4 shrink-0" strokeWidth={1.75} />
                  <span>{t('firmwareUpgrades.confirmNoChecksum')}</span>
                </div>
              )}

              <div className="flex items-start gap-2.5 rounded-lg border border-border bg-canvas px-3 py-2.5 text-sm text-text-secondary">
                <TriangleAlert className="mt-0.5 h-4 w-4 shrink-0 text-text-muted" strokeWidth={1.75} />
                <span>{t('firmwareUpgrades.confirmDowntime')}</span>
              </div>
            </div>
          )}

          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={(e) => {
                e.preventDefault()
                if (!confirmId) return
                const id = confirmId
                setConfirmId(null)
                void startUpgrade(id)
              }}
              disabled={!!confirmId && busy[confirmId] === 'upgrade'}
            >
              <Rocket className="mr-1.5 h-4 w-4" strokeWidth={2} />
              {confirmId && busy[confirmId] === 'upgrade' ? t('common.loading') : t('firmwareUpgrades.confirmAction')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* #761: confirmación owut/ASU (actualizar desde lo detectado). */}
      {/* #1769: confirmación antes de escribir la lista en el router. */}
      <AlertDialog open={!!excludeConfirmId} onOpenChange={(open) => !open && setExcludeConfirmId(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('firmwareUpgrades.excludeAddTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('firmwareUpgrades.excludeAddBody', {
                pkgs: (excludeConfirmId ? owutResult[excludeConfirmId]?.missingPkgs ?? [] : []).join(', '),
              })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => excludeConfirmId && void addRouterExclusions(excludeConfirmId)}
            >
              {t('firmwareUpgrades.excludeAddAction')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={!!owutConfirm} onOpenChange={(open) => !open && setOwutConfirmId(null)}>
        <AlertDialogContent className="max-w-lg">
          <AlertDialogHeader>
            <AlertDialogTitle>{t('firmwareUpgrades.owutConfirmTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('firmwareUpgrades.owutConfirmBody')}</AlertDialogDescription>
          </AlertDialogHeader>

          {owutConfirm && (
            <div className="space-y-3">
              <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
                <dt className="text-text-muted">{t('firmwareUpgrades.confirmRouter')}</dt>
                <dd className="min-w-0 font-medium text-text-primary">{owutConfirmName}</dd>
                <dt className="text-text-muted">{t('firmwareUpgrades.confirmVersion')}</dt>
                <dd className="font-mono text-text-primary">
                  {owutConfirm.detectedVersion || owutConfirm.currentVersion || t('common.unknown')} →{' '}
                  {edits[owutConfirm.routerId]?.targetVersion}
                </dd>
              </dl>

              <div className="flex items-start gap-2.5 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2.5 text-sm text-emerald-700 dark:text-emerald-300">
                <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0" strokeWidth={1.75} />
                <span>{t('firmwareUpgrades.owutConfirmPackages')}</span>
              </div>

              <div className="flex items-start gap-2.5 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2.5 text-sm text-amber-700 dark:text-amber-300">
                <TriangleAlert className="mt-0.5 h-4 w-4 shrink-0" strokeWidth={1.75} />
                <span>{t('firmwareUpgrades.owutConfirmVendor')}</span>
              </div>

              <div className="flex items-start gap-2.5 rounded-lg border border-border bg-canvas px-3 py-2.5 text-sm text-text-secondary">
                <TriangleAlert className="mt-0.5 h-4 w-4 shrink-0 text-text-muted" strokeWidth={1.75} />
                <span>{t('firmwareUpgrades.confirmDowntime')}</span>
              </div>

              <label className="flex flex-col gap-1">
                <span className="text-caption text-text-muted">{t('firmwareUpgrades.excludePkgs')}</span>
                <input
                  type="text"
                  value={removePkgs[owutConfirm.routerId] ?? ''}
                  onChange={(ev) => setRemovePkgs((prev) => ({ ...prev, [owutConfirm.routerId]: ev.target.value }))}
                  placeholder="netgrip"
                  className="rounded-lg border border-border bg-canvas px-3 py-2 font-mono text-sm text-text-primary"
                />
                <span className="text-xs text-text-muted">{t('firmwareUpgrades.excludePkgsHint')}</span>
              </label>
            </div>
          )}

          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={(e) => {
                e.preventDefault()
                if (!owutConfirmId) return
                const id = owutConfirmId
                setOwutConfirmId(null)
                void startOwutUpgrade(id)
              }}
              disabled={!!owutConfirmId && busy[owutConfirmId] === 'upgrade'}
            >
              <Rocket className="mr-1.5 h-4 w-4" strokeWidth={2} />
              {owutConfirmId && busy[owutConfirmId] === 'upgrade' ? t('common.loading') : t('firmwareUpgrades.confirmAction')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* #761: diálogo de programación (fecha/hora + recurrencia). */}
      <AlertDialog open={!!scheduleItem} onOpenChange={(open) => !open && setScheduleId(null)}>
        <AlertDialogContent className="max-w-md">
          <AlertDialogHeader>
            <AlertDialogTitle>{t('firmwareUpgrades.scheduleTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('firmwareUpgrades.scheduleBody')}</AlertDialogDescription>
          </AlertDialogHeader>

          {scheduleItem && (
            <div className="space-y-4">
              <p className="text-sm text-text-secondary">
                {scheduleName} · <span className="font-mono">{detectedVersionOf(scheduleItem) || t('common.unknown')}</span> →{' '}
                <span className="font-mono">{edits[scheduleItem.routerId]?.targetVersion}</span>
              </p>

              <div className="flex gap-2">
                {(['once', 'weekly', 'monthly'] as const).map((k) => (
                  <button
                    key={k}
                    type="button"
                    onClick={() => setRecKind(k)}
                    className={cn(
                      'h-9 flex-1 rounded-lg border px-3 text-sm font-medium transition-colors',
                      recKind === k
                        ? 'border-accent bg-accent/10 text-accent'
                        : 'border-border bg-canvas text-text-secondary hover:bg-elevated'
                    )}
                  >
                    {t(`firmwareUpgrades.rec_${k}`)}
                  </button>
                ))}
              </div>

              {recKind === 'once' && (
                <label className="flex flex-col gap-1">
                  <span className="text-caption text-text-muted">{t('firmwareUpgrades.recDate')}</span>
                  <input
                    type="datetime-local"
                    value={recAt}
                    onChange={(ev) => setRecAt(ev.target.value)}
                    className="h-9 rounded-lg border border-border bg-canvas px-3 text-sm text-text-primary"
                  />
                </label>
              )}
              {recKind === 'weekly' && (
                <div className="grid grid-cols-2 gap-3">
                  <label className="flex flex-col gap-1">
                    <span className="text-caption text-text-muted">{t('firmwareUpgrades.recDay')}</span>
                    <select
                      value={recDow}
                      onChange={(ev) => setRecDow(Number(ev.target.value))}
                      className="h-9 rounded-lg border border-border bg-canvas px-3 text-sm text-text-primary"
                    >
                      {[1, 2, 3, 4, 5, 6, 0].map((d) => (
                        <option key={d} value={d}>
                          {dowLabel(i18n.language, d)}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="flex flex-col gap-1">
                    <span className="text-caption text-text-muted">{t('firmwareUpgrades.recTime')}</span>
                    <input
                      type="time"
                      value={recTime}
                      onChange={(ev) => setRecTime(ev.target.value)}
                      className="h-9 rounded-lg border border-border bg-canvas px-3 text-sm text-text-primary"
                    />
                  </label>
                </div>
              )}
              {recKind === 'monthly' && (
                <div className="grid grid-cols-2 gap-3">
                  <label className="flex flex-col gap-1">
                    <span className="text-caption text-text-muted">{t('firmwareUpgrades.recDayOfMonth')}</span>
                    <select
                      value={recDom}
                      onChange={(ev) => setRecDom(Number(ev.target.value))}
                      className="h-9 rounded-lg border border-border bg-canvas px-3 text-sm text-text-primary"
                    >
                      {Array.from({ length: 31 }, (_, i) => i + 1).map((d) => (
                        <option key={d} value={d}>
                          {d}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="flex flex-col gap-1">
                    <span className="text-caption text-text-muted">{t('firmwareUpgrades.recTime')}</span>
                    <input
                      type="time"
                      value={recTime}
                      onChange={(ev) => setRecTime(ev.target.value)}
                      className="h-9 rounded-lg border border-border bg-canvas px-3 text-sm text-text-primary"
                    />
                  </label>
                </div>
              )}

              <p className="text-xs text-text-muted">{t('firmwareUpgrades.recIdempotentHint')}</p>
            </div>
          )}

          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={(e) => {
                e.preventDefault()
                if (!scheduleId) return
                const id = scheduleId
                setScheduleId(null)
                void saveRecurrence(id)
              }}
            >
              <CalendarClock className="mr-1.5 h-4 w-4" strokeWidth={2} />
              {t('firmwareUpgrades.schedule')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}

function detectedVersionOf(item: FirmwareItem): string {
  return item.detectedVersion || item.currentVersion || ''
}

// #1444: tarjeta compacta del chequeo periódico de releases publicados:
// cadencia configurable (igual de flexible que el test de velocidad WAN),
// último chequeo y botón de comprobar ahora.
function ReleasesCheckCard() {
  const { t } = useTranslation()
  const { isDemo } = useNetPulse()
  const auth = useAuth()
  const isAdmin = auth?.role === 'admin'
  const [state, setState] = useState<{
    versions: string[]
    ts: number
    available: boolean
    intervalHours: number
    // #1478: último intento (puede fallar sin tirar la lista buena).
    lastAttemptTs?: number
    lastError?: string
    nextRetrySeconds?: number
  } | null>(null)
  const [busy, setBusy] = useState(false)

  const loadState = () =>
    fetch('/api/firmware/releases')
      .then((r) => (r.ok ? r.json() : null))
      .then((j) => {
        if (j) setState(j)
      })
      .catch(() => {})

  useEffect(() => {
    if (isDemo) return
    let cancelled = false
    fetch('/api/firmware/releases')
      .then((r) => (r.ok ? r.json() : null))
      .then((j) => {
        if (!cancelled && j) setState(j)
      })
      .catch(() => {})
    return () => {
      cancelled = true
    }
  }, [isDemo])

  if (isDemo) return null

  const checkNow = () => {
    setBusy(true)
    fetch('/api/firmware/releases/refresh', { method: 'POST' })
      .then((r) => (r.ok ? r.json() : null))
      .then((j) => {
        if (!j) {
          // #1478: el fallo deja lastError/lastAttemptTs en el server; releer
          // el estado para que la tarjeta lo enseñe sin recargar la página.
          void loadState()
          return
        }
        setState((prev) =>
          prev
            ? { ...prev, ts: j.ts ?? 0, available: true, lastAttemptTs: j.ts ?? prev.lastAttemptTs, lastError: '', nextRetrySeconds: 0 }
            : prev,
        )
      })
      .catch(() => {})
      .finally(() => setBusy(false))
  }
  const changeInterval = (h: number) => {
    setState((prev) => (prev ? { ...prev, intervalHours: h } : prev))
    void fetch('/api/firmware/releases/settings', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ intervalHours: h }),
    }).catch(() => {})
  }

  return (
    <div className="rounded-2xl border border-border bg-surface p-4">
      <div className="flex flex-wrap items-center gap-x-5 gap-y-2">
        <div className="min-w-0 flex-1">
          <div className="text-sm font-medium text-text-primary">{t('firmwareUpgrades.releasesTitle')}</div>
          <div className="mt-0.5 text-caption text-text-muted">{t('firmwareUpgrades.releasesCaption')}</div>
          {state?.lastError && (
            <div className="mt-1 flex items-start gap-1.5 text-caption text-warn">
              <TriangleAlert className="mt-0.5 h-3.5 w-3.5 shrink-0" strokeWidth={1.75} />
              <span>
                {t('firmwareUpgrades.releasesAttemptFailed', {
                  when: relTimeFromTs(state.lastAttemptTs) ?? '',
                  error: state.lastError,
                })}
                {state.nextRetrySeconds && state.nextRetrySeconds > 0
                  ? ` · ${t('firmwareUpgrades.releasesRetryIn', { mins: Math.max(1, Math.ceil(state.nextRetrySeconds / 60)) })}`
                  : ''}
              </span>
            </div>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm text-text-secondary">
          <span>
            {t('firmwareUpgrades.releasesLast')}:{' '}
            <span className="text-text-primary">
              {state && state.ts > 0
                ? `${relTimeFromTs(state.ts)} · ${t('firmwareUpgrades.releasesVersions', { count: state.versions.length })}`
                : t('firmwareUpgrades.releasesNever')}
            </span>
          </span>
          <label className="flex items-center gap-1.5">
            {t('firmwareUpgrades.releasesInterval')}
            <select
              value={state?.intervalHours ?? 24}
              onChange={(ev) => changeInterval(Number(ev.target.value))}
              disabled={!isAdmin}
              className="h-8 rounded-lg border border-border bg-canvas px-2 text-sm text-text-primary disabled:opacity-60"
              aria-label={t('firmwareUpgrades.releasesInterval')}
            >
              {[6, 12, 24, 48, 168].map((h) => (
                <option key={h} value={h}>
                  {h}
                  {t('firmwareUpgrades.releasesHours')}
                </option>
              ))}
            </select>
          </label>
          <button
            type="button"
            onClick={checkNow}
            disabled={busy || !isAdmin}
            className="inline-flex h-8 items-center gap-2 rounded-lg border border-border bg-canvas px-3 text-sm font-medium text-text-primary transition-colors hover:bg-elevated disabled:opacity-50"
          >
            <RefreshCw className={cn('h-4 w-4', busy && 'animate-spin')} strokeWidth={1.75} />
            {t('firmwareUpgrades.releasesCheckNow')}
          </button>
        </div>
      </div>
    </div>
  )
}


function ConfigBackupScheduleCard() {
  const { t } = useTranslation()
  const { isDemo } = useNetPulse()
  const auth = useAuth()
  const isAdmin = auth?.role === 'admin'
  const [schedule, setSchedule] = useState<{
    enabled: boolean
    dayOfWeek: number
    time: string
    lastRunMs?: number
    nextRunMs?: number
  } | null>(null)
  const [saving, setSaving] = useState(false)
  const [feedback, setFeedback] = useState<'saved' | 'error' | null>(null)

  useEffect(() => {
    if (!isAdmin || isDemo) return
    let cancelled = false
    fetch('/api/settings/config-backup-schedule')
      .then((r) => (r.ok ? r.json() : null))
      .then((data) => {
        if (!cancelled && data) setSchedule(data)
      })
      .catch(() => {})
    return () => {
      cancelled = true
    }
  }, [isAdmin, isDemo])

  if (isDemo || !isAdmin) return null
  if (!schedule) return null

  const locale = dateLocale()
  const days = Array.from({ length: 7 }, (_, i) =>
    new Intl.DateTimeFormat(locale, { weekday: 'long' }).format(new Date(2026, 8, 6 + i)),
  )
  const lastRun = relTimeFromTs(schedule.lastRunMs)
  const nextRun = relTimeFromTs(schedule.nextRunMs)

  const save = async () => {
    setSaving(true)
    setFeedback(null)
    try {
      const res = await fetch('/api/settings/config-backup-schedule', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          enabled: schedule.enabled,
          dayOfWeek: schedule.dayOfWeek,
          time: schedule.time,
        }),
      })
      if (!res.ok) throw new Error('save failed')
      const saved = await res.json()
      setSchedule(saved)
      setFeedback('saved')
    } catch {
      setFeedback('error')
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="rounded-2xl border border-border bg-surface p-4">
      <div className="flex flex-wrap items-center gap-x-5 gap-y-3">
        <div className="min-w-0 flex-1">
          <p className="text-sm font-medium text-text-primary">{t('firmwareUpgrades.backupScheduleTitle')}</p>
          <p className="mt-0.5 text-caption text-text-muted">{t('firmwareUpgrades.backupScheduleCaption')}</p>
        </div>
        <label className="flex items-center gap-2 text-sm text-text-primary">
          <Switch
            checked={schedule.enabled}
            onCheckedChange={(enabled) => {
              setSchedule({ ...schedule, enabled })
              setFeedback(null)
            }}
            aria-label={t('firmwareUpgrades.backupScheduleEnabled')}
          />
          {t('firmwareUpgrades.backupScheduleEnabled')}
        </label>
        <label className="flex items-center gap-2 text-sm text-text-muted">
          {t('firmwareUpgrades.backupScheduleDay')}
          <select
            className="rounded-lg border border-border bg-canvas px-2 py-1 text-sm text-text-primary disabled:opacity-50"
            value={schedule.dayOfWeek}
            disabled={!schedule.enabled}
            onChange={(e) => {
              setSchedule({ ...schedule, dayOfWeek: Number(e.target.value) })
              setFeedback(null)
            }}
          >
            {days.map((day, i) => (
              <option key={i} value={i}>
                {day}
              </option>
            ))}
          </select>
        </label>
        <label className="flex items-center gap-2 text-sm text-text-muted">
          {t('firmwareUpgrades.backupScheduleTime')}
          <input
            type="time"
            className="rounded-lg border border-border bg-canvas px-2 py-1 text-sm text-text-primary disabled:opacity-50"
            value={schedule.time}
            disabled={!schedule.enabled}
            onChange={(e) => {
              setSchedule({ ...schedule, time: e.target.value })
              setFeedback(null)
            }}
          />
        </label>
        <button
          type="button"
          className="rounded-lg bg-accent px-3 py-1.5 text-sm font-medium text-white disabled:opacity-50"
          onClick={() => void save()}
          disabled={saving}
        >
          {t('firmwareUpgrades.backupScheduleSave')}
        </button>
      </div>
      {(lastRun || nextRun) && (
        <p className="mt-2 text-caption text-text-muted">
          {lastRun && t('firmwareUpgrades.backupScheduleLastRun', { when: lastRun })}
          {lastRun && nextRun ? ' · ' : ''}
          {nextRun && t('firmwareUpgrades.backupScheduleNextRun', { when: nextRun })}
        </p>
      )}
      {feedback && (
        <p className={cn('mt-2 text-caption', feedback === 'saved' ? 'text-emerald-500' : 'text-rose-400')}>
          {t(feedback === 'saved' ? 'firmwareUpgrades.backupScheduleSaved' : 'firmwareUpgrades.backupScheduleError')}
        </p>
      )}
    </div>
  )
}
