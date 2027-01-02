import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { APP_LANGS, DEFAULT_LANG, isLangChoice, LANGS, resolveLang, type LangChoice } from '@/lib/langs'
import { Link } from 'react-router'
import { AnimatePresence, motion, useReducedMotion } from 'framer-motion'
import { BadgeCheck, CalendarClock, Check, ChevronDown, ChevronRight, ChevronUp, CircleAlert, Copy, Database, Download, ExternalLink, Eye, EyeOff, FileText, FlaskConical, Gauge, HardDrive, History, KeyRound, Loader2, Lock, LogOut, MonitorSmartphone, Moon, Pencil, Plus, Power, Radar, RefreshCw, Send, RotateCcw, RotateCw, Router as RouterIcon, Server, Settings2, Shield, ShieldCheck, Star, Sun, Trash2, TriangleAlert, UserCog, Users, Volume2, Wifi, X } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import Integrations from './Integrations'
import SnmpCommunityField from '@/components/routers/SnmpCommunityField'
import { LoadError } from '@/components/LoadError'
import { DeviceNameOrderCard } from '@/components/DeviceNameOrderCard'
import { HealthRing } from '@/components/HealthRing'
import { KnownMacsManager } from '@/components/KnownMacsManager'
import { SegmentedControl } from '@/components/SegmentedControl'
import { TokensManager } from '@/components/TokensManager'
import { ShareLinksCard } from '@/components/ShareLinksCard'
import { TopologyOverridesManager } from '@/components/topology/TopologyOverridesManager'
import { ReadinessPanel, type UpdateReadiness } from '@/components/UpdateReadiness'
import { UpdateDialog } from '@/components/UpdateDialog'
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from '@/components/ui/alert-dialog'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Slider } from '@/components/ui/slider'
import { Switch } from '@/components/ui/switch'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { InfoTip } from '@/components/InfoTip'
import { InternetHealthSettings } from '@/components/InternetHealthSettings'
import { useNetPulse } from '@/data/DataProvider'
import type { DiscoveryOverrides } from '@/data/types'
import { fmtEs } from '@/data/mock'
import { useAuth } from '@/data/AuthContext'
import { getVapidKey, postPushSubscribe, postPushTest, postPushUnsubscribe, pushContext, unsubscribeCurrentDevice, urlBase64ToUint8Array } from '@/data/push'
import { useServicesVisibility } from '@/hooks/useServicesVisibility'
import type { ServicesVisibility } from '@/hooks/useServicesVisibility'
import { useIntegrations } from '@/hooks/useIntegrations'
import { fetchIntegrations } from '@/lib/integrationsApi'
import type { IntegrationsState } from '@/hooks/useIntegrations'
import { dateLocale, relTimeFromTs } from '@/i18n'
import { cn, copyToClipboard, exitDemo } from '@/lib/utils'
import { useTempUnit } from '@/lib/temperature'
import { notifyBanner } from '@/lib/update-check'
import { PALETTES, type PaletteId, type ThemeMode } from '@/lib/theme-boot'
import { updateErrorText } from '@/lib/updateErrors'
import TelegramCard from '@/components/TelegramCard'
import { EnrollCodeBox, type EnrollCodeData } from '@/components/routers/EnrollCodeBox'
import AppriseCard from '@/components/AppriseCard'
import NtfyCard from '@/components/NtfyCard'
import MqttCard from '@/components/MqttCard'
import HttpsCard from '@/components/HttpsCard'
import pkg from '../../package.json'
import { useServerVersion } from '@/hooks/useServerVersion'

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

/** Estado persistido en localStorage (settings.md §Interactions) */
// Idioma de las notificaciones push (#889): ajuste server-wide (kv
// alerts.lang). Los pushes ntfy/telegram/webhook se traducen server-side con
// los mismos catálogos de la app (#888).
function AlertsLangControl({ onSaved }: { onSaved: () => void }) {
  const { t } = useTranslation()
  const [lang, setLang] = useState('')
  const [supported, setSupported] = useState<string[]>([])
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    void (async () => {
      try {
        const res = await fetch('/api/settings/alerts-lang')
        if (!res.ok) return
        const body = (await res.json()) as { lang: string; supported: string[] }
        setLang(body.lang)
        // EN primero: es el idioma por defecto del servidor (#889).
        setSupported([...body.supported].sort((a, b) => (a === 'en' ? -1 : b === 'en' ? 1 : a.localeCompare(b))))
      } catch {
        /* se queda el estado vacío; el select queda deshabilitado */
      }
    })()
  }, [])

  const change = async (next: string) => {
    setLang(next)
    setSaving(true)
    try {
      const res = await fetch('/api/settings/alerts-lang', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ lang: next }),
      })
      if (res.ok) onSaved()
    } finally {
      setSaving(false)
    }
  }

  // #998: una sola etiqueta (el título de la subsección, con la explicación
  // en el (i)); el select ya no repite un label que decía lo mismo.
  return (
    <select
      id="alerts-lang"
      aria-label={t('settings.alertsLang.title')}
      value={lang}
      disabled={saving || supported.length === 0}
      onChange={(e) => void change(e.target.value)}
      className="rounded-lg border border-border bg-elevated px-2.5 py-1.5 text-sm text-text-primary disabled:opacity-50"
    >
      {supported.map((l) => (
        <option key={l} value={l}>
          {l}
        </option>
      ))}
    </select>
  )
}

function useStoredState<T>(key: string, initial: T): [T, (v: T) => void] {
  const [state, setState] = useState<T>(() => {
    try {
      const raw = localStorage.getItem(key)
      return raw !== null ? (JSON.parse(raw) as T) : initial
    } catch {
      return initial
    }
  })
  const set = useCallback(
    (v: T) => {
      setState(v)
      try {
        localStorage.setItem(key, JSON.stringify(v))
      } catch {
        /* modo privado */
      }
    },
    [key],
  )
  return [state, set]
}

function playBeep() {
  try {
    const Ctor =
      window.AudioContext ??
      (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext
    if (!Ctor) return
    const ctx = new Ctor()
    const osc = ctx.createOscillator()
    const gain = ctx.createGain()
    osc.type = 'sine'
    osc.frequency.value = 880
    gain.gain.setValueAtTime(0.0001, ctx.currentTime)
    gain.gain.exponentialRampToValueAtTime(0.08, ctx.currentTime + 0.05)
    gain.gain.exponentialRampToValueAtTime(0.0001, ctx.currentTime + 0.6)
    osc.connect(gain)
    gain.connect(ctx.destination)
    osc.start()
    osc.stop(ctx.currentTime + 0.65)
    osc.onended = () => void ctx.close()
  } catch {
    /* audio no disponible */
  }
}

// ---------------------------------------------------------------------------
// Tarjeta base de sección
// ---------------------------------------------------------------------------

interface CardProps {
  title: string
  caption?: string
  index: number
  reduce: boolean
  children: React.ReactNode
  headerSlot?: React.ReactNode
  className?: string
}

function Card({ title, caption, index, reduce, children, headerSlot, className }: CardProps) {
  return (
    <motion.section
      initial={reduce ? false : { opacity: 0, y: 12 }}
      animate={{ opacity: 1, y: 0 }}
      transition={{ duration: 0.3, ease: 'easeOut', delay: reduce ? 0 : 0.08 + index * 0.06 }}
      className={cn('h-full rounded-2xl border border-border bg-surface p-5', className)}
    >
      <div className="mb-4 flex items-start justify-between gap-3">
        <div>
          <h2 className="font-display text-h2 text-text-primary">{title}</h2>
          {caption && <p className="mt-0.5 text-sm text-text-secondary">{caption}</p>}
        </div>
        {headerSlot}
      </div>
      {children}
    </motion.section>
  )
}

// ---------------------------------------------------------------------------
// Fila con switch
// ---------------------------------------------------------------------------

interface SwitchRowProps {
  icon?: LucideIcon
  label: string
  caption?: string
  checked: boolean
  onCheckedChange: (v: boolean) => void
  trailing?: React.ReactNode
  disabled?: boolean
  /** Acento rojo: la función escribe en los routers (Labs). */
  danger?: boolean
}

function SwitchRow({ icon: Icon, label, caption, checked, onCheckedChange, trailing, disabled = false, danger = false }: SwitchRowProps) {
  return (
    <div className="flex items-center justify-between gap-4 py-2.5">
      <div className="flex min-w-0 items-center gap-3">
        {Icon && (
          <span className={cn('flex h-8 w-8 shrink-0 items-center justify-center rounded-lg', danger ? 'bg-danger/10 text-danger' : 'bg-elevated text-text-secondary')}>
            <Icon className="h-4 w-4" strokeWidth={1.75} />
          </span>
        )}
        <div className="min-w-0">
          <div className="text-sm font-medium text-text-primary">{label}</div>
          {caption && <div className="text-caption text-text-muted">{caption}</div>}
        </div>
      </div>
      {/* gap-2.5: 10px entre el icono de configurar (trailing) y el check (#1018) */}
      <div className="flex shrink-0 items-center gap-2.5">
        {trailing}
        {/* danger: el acento rojo va en el CHECK (escribe en los routers),
            no en el texto de la fila. */}
        <Switch
          checked={checked}
          onCheckedChange={onCheckedChange}
          disabled={disabled}
          aria-label={label}
          className={danger ? 'data-[state=checked]:bg-danger' : undefined}
        />
      </div>
    </div>
  )
}

// ---------------------------------------------------------------------------
// ② Apariencia — previews de tema
// ---------------------------------------------------------------------------

function ThemePreview({ variant }: { variant: ThemeMode }) {
  // Preview pintado con los tokens reales (scope .light/.dark) mediante estilos
  // inline: así el color cambia con el scope del div (las clases bg-* de
  // Tailwind resuelven --color-* en :root y NO heredan el scope interno).
  // Prohibido hex duplicados: siempre via var(--token).
  const half = (
    <div
      className="flex h-full w-full flex-col gap-1 p-1.5"
      style={{ backgroundColor: 'rgb(var(--canvas))' }}
    >
      <div className="h-1.5 w-2/3 rounded-full" style={{ backgroundColor: 'rgb(var(--text-primary) / 0.25)' }} />
      <div className="flex flex-1 gap-1">
        <div className="w-1/3 rounded-sm" style={{ backgroundColor: 'rgb(var(--elevated))' }} />
        <div className="flex flex-1 flex-col gap-1">
          <div className="h-1/2 rounded-sm" style={{ backgroundColor: 'rgb(var(--accent))' }} />
          <div className="flex-1 rounded-sm" style={{ backgroundColor: 'rgb(var(--elevated))' }} />
        </div>
      </div>
    </div>
  )
  if (variant === 'dark') return <div className="dark h-full">{half}</div>
  if (variant === 'light') return <div className="light h-full">{half}</div>
  return (
    <div className="grid h-full grid-cols-2">
      <div className="dark">{half}</div>
      <div className="light">{half}</div>
    </div>
  )
}

const THEME_OPTIONS: { value: ThemeMode; labelKey: string; icon: LucideIcon }[] = [
  { value: 'dark', labelKey: 'settings.themeDark', icon: Moon },
  { value: 'light', labelKey: 'settings.themeLight', icon: Sun },
  { value: 'system', labelKey: 'settings.themeSystem', icon: MonitorSmartphone },
]

// ---------------------------------------------------------------------------
// ③ PWA — evento beforeinstallprompt
// ---------------------------------------------------------------------------

interface BeforeInstallPromptEvent extends Event {
  prompt: () => Promise<void>
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>
}

function Confetti({ burstKey, reduce }: { burstKey: number; reduce: boolean }) {
  const parts = useMemo(
    () =>
      Array.from({ length: 24 }, (_, i) => ({
        x: (Math.random() - 0.5) * 260,
        y: -(Math.random() * 140 + 40) + 240,
        r: Math.random() * 360,
        c: i % 2 === 0 ? '#22D3EE' : '#A78BFA',
        s: 4 + Math.random() * 4,
        d: Math.random() * 0.15,
      })),
      [burstKey],
  )
  if (!burstKey || reduce) return null
  return (
    <div className="pointer-events-none absolute inset-x-0 top-10 z-20 flex justify-center overflow-visible" aria-hidden="true">
      {parts.map((p, i) => (
        <motion.span
          key={`${burstKey}-${i}`}
          initial={{ x: 0, y: 0, opacity: 1, scale: 1 }}
          animate={{ x: p.x, y: p.y, opacity: 0, rotate: p.r, scale: 0.6 }}
          transition={{ duration: 1.2, delay: p.d, ease: 'easeOut' }}
          style={{ backgroundColor: p.c, width: p.s, height: p.s }}
          className="absolute rounded-full"
        />
      ))}
    </div>
  )
}

// ---------------------------------------------------------------------------
// Gestión de routers (modo live): CRUD contra /api/config/routers
// ---------------------------------------------------------------------------

type RouterType = 'glinet' | 'openwrt' | 'managed-switch' | 'external'

/** #2042: versiones de SNMP que habla el poller del servidor. */
type SnmpVersion = '1' | '2c' | '3'

// Protocolos USM que acepta el servidor (internal/snmp/poller.go). Se
// mantienen aquí para no pedirlos por API: son estáticos.
const SNMP_V3_AUTH_PROTOS = ['MD5', 'SHA', 'SHA224', 'SHA256', 'SHA384', 'SHA512']
const SNMP_V3_PRIV_PROTOS = ['DES', 'AES', 'AES192', 'AES256', 'AES192C', 'AES256C']


interface ConfigRouter {
  id: string
  name: string | null
  host: string
  type: RouterType
  is_gateway: boolean
  agent_only: boolean
  /** #1917: "auto" | "agent" | "ssh". El servidor deriva agent_only de aqui. */
  inventory_mode?: string
  discovery_overrides?: DiscoveryOverrides
  disabled: boolean
  firmware_target: string
  snmp_enabled: boolean
  snmp_community_set: boolean
  /** #2042: "1" | "2c" | "3". */
  snmp_version: SnmpVersion
  snmp_v3_user?: string
  snmp_v3_security_level?: string
  snmp_v3_auth_proto?: string
  snmp_v3_auth_pass_set: boolean
  snmp_v3_priv_proto?: string
  snmp_v3_priv_pass_set: boolean
  snmp_port: number
  snmp_poll_interval: number
  // #2444: cadencia de sondeo de ESTA unidad en segundos. Ausente o 0 = sigue
  // la global (el servidor omite el campo cuando vale 0).
  poll_interval?: number
  // #2505: cada cuánto empuja el agente nativo de ESTA unidad, en segundos.
  // Ausente o 0 = usa el default del binario. Es la otra mitad de
  // poll_interval: aquella manda sobre el sondeo SSH del servidor, esta sobre
  // el push del agente.
  agent_interval?: number
  ssh_port?: number
  temp_threshold?: number | null
  console_polling?: boolean
  /** #2269: sitio de la unidad (etiqueta libre). Vacío = sin sitio. */
  site?: string
}

interface DiscoverCandidate {
  host: string
  hostname?: string
  isGateway: boolean
  authorized: boolean
  model: string | null
  configured: boolean
}

interface SnmpV3FieldsProps {
  idPrefix: string
  user: string
  onUser: (v: string) => void
  level: string
  onLevel: (v: string) => void
  authProto: string
  onAuthProto: (v: string) => void
  authPass: string
  onAuthPass: (v: string) => void
  /** Edición: la passphrase está guardada en el servidor. */
  authPassSet?: boolean
  onAuthPassClear?: () => void
  privProto: string
  onPrivProto: (v: string) => void
  privPass: string
  onPrivPass: (v: string) => void
  privPassSet?: boolean
  onPrivPassClear?: () => void
}

// SnmpV3Fields (#2042): bloque USM compartido por el alta y la edición. Los
// campos se ocultan según el nivel de seguridad, que es lo que manda en
// gosnmp: noAuthNoPriv no lleva ni auth ni priv, authNoPriv solo auth.
function SnmpV3Fields(props: SnmpV3FieldsProps) {
  const { t } = useTranslation()
  const inputClass =
    'w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none'
  const labelClass =
    'mb-1 block text-caption font-medium uppercase tracking-[0.06em] text-text-muted'
  const needsAuth = props.level !== 'noAuthNoPriv'
  const needsPriv = props.level === 'authPriv'
  return (
    <div className="grid grid-cols-2 gap-2.5">
      <div className="col-span-2">
        <label htmlFor={`${props.idPrefix}-user`} className={labelClass}>
          {t('settings.routers.snmpV3User')}
        </label>
        <input
          id={`${props.idPrefix}-user`}
          type="text"
          value={props.user}
          onChange={(e) => props.onUser(e.target.value)}
          placeholder="monitor"
          aria-label={t('settings.routers.snmpV3User')}
          className={inputClass}
        />
      </div>
      <div>
        <label htmlFor={`${props.idPrefix}-level`} className={labelClass}>
          {t('settings.routers.snmpV3SecurityLevel')}
        </label>
        <select
          id={`${props.idPrefix}-level`}
          value={props.level}
          onChange={(e) => props.onLevel(e.target.value)}
          aria-label={t('settings.routers.snmpV3SecurityLevel')}
          className={inputClass}
        >
          <option value="noAuthNoPriv">noAuthNoPriv</option>
          <option value="authNoPriv">authNoPriv</option>
          <option value="authPriv">authPriv</option>
        </select>
      </div>
      {needsAuth && (
        <div>
          <label htmlFor={`${props.idPrefix}-auth-proto`} className={labelClass}>
            {t('settings.routers.snmpV3AuthProto')}
          </label>
          <select
            id={`${props.idPrefix}-auth-proto`}
            value={props.authProto}
            onChange={(e) => props.onAuthProto(e.target.value)}
            aria-label={t('settings.routers.snmpV3AuthProto')}
            className={inputClass}
          >
            {SNMP_V3_AUTH_PROTOS.map((p) => (
              <option key={p} value={p}>
                {p}
              </option>
            ))}
          </select>
        </div>
      )}
      {needsAuth && (
        <div className={needsPriv ? '' : 'col-span-2'}>
          <label htmlFor={`${props.idPrefix}-auth-pass`} className={labelClass}>
            {t('settings.routers.snmpV3AuthPass')}
          </label>
          <input
            id={`${props.idPrefix}-auth-pass`}
            type="password"
            autoComplete="new-password"
            value={props.authPass}
            onChange={(e) => props.onAuthPass(e.target.value)}
            placeholder={props.authPassSet ? '••••••••' : t('settings.routers.snmpV3PassPlaceholder')}
            aria-label={t('settings.routers.snmpV3AuthPass')}
            className={inputClass}
          />
          {props.authPassSet && props.onAuthPassClear && (
            <div className="mt-1 flex items-center gap-2 text-xs text-muted-foreground">
              <span>{t('settings.routers.snmpV3PassConfigured')}</span>
              <button type="button" className="text-primary underline" onClick={props.onAuthPassClear}>
                {t('settings.routers.snmpV3PassClear')}
              </button>
            </div>
          )}
        </div>
      )}
      {needsPriv && (
        <div>
          <label htmlFor={`${props.idPrefix}-priv-proto`} className={labelClass}>
            {t('settings.routers.snmpV3PrivProto')}
          </label>
          <select
            id={`${props.idPrefix}-priv-proto`}
            value={props.privProto}
            onChange={(e) => props.onPrivProto(e.target.value)}
            aria-label={t('settings.routers.snmpV3PrivProto')}
            className={inputClass}
          >
            {SNMP_V3_PRIV_PROTOS.map((p) => (
              <option key={p} value={p}>
                {p}
              </option>
            ))}
          </select>
        </div>
      )}
      {needsPriv && (
        <div>
          <label htmlFor={`${props.idPrefix}-priv-pass`} className={labelClass}>
            {t('settings.routers.snmpV3PrivPass')}
          </label>
          <input
            id={`${props.idPrefix}-priv-pass`}
            type="password"
            autoComplete="new-password"
            value={props.privPass}
            onChange={(e) => props.onPrivPass(e.target.value)}
            placeholder={props.privPassSet ? '••••••••' : t('settings.routers.snmpV3PassPlaceholder')}
            aria-label={t('settings.routers.snmpV3PrivPass')}
            className={inputClass}
          />
          {props.privPassSet && props.onPrivPassClear && (
            <div className="mt-1 flex items-center gap-2 text-xs text-muted-foreground">
              <span>{t('settings.routers.snmpV3PassConfigured')}</span>
              <button type="button" className="text-primary underline" onClick={props.onPrivPassClear}>
                {t('settings.routers.snmpV3PassClear')}
              </button>
            </div>
          )}
        </div>
      )}
      <p className="col-span-2 text-caption leading-relaxed text-text-muted">
        {t('settings.routers.snmpV3PassHint')}
      </p>
    </div>
  )
}

function RoutersManager({ reduce, onSaved }: { reduce: boolean; onSaved: () => void }) {
  const { t } = useTranslation()
  const { refresh, reinstallAgent } = useNetPulse()
  const [list, setList] = useState<ConfigRouter[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [host, setHost] = useState('')
  const [name, setName] = useState('')
  const [type, setType] = useState<RouterType>('openwrt')
  const [gateway, setGateway] = useState(false)
  const [inventoryMode, setInventoryMode] = useState('auto')
  const [addSshPort, setAddSshPort] = useState(22)
  const [addSnmpEnabled, setAddSnmpEnabled] = useState(false)
  const [addSnmpVersion, setAddSnmpVersion] = useState<SnmpVersion>('2c')
  const [addSnmpCommunity, setAddSnmpCommunity] = useState('')
  const [addSnmpV3User, setAddSnmpV3User] = useState('')
  const [addSnmpV3Level, setAddSnmpV3Level] = useState('authPriv')
  const [addSnmpV3AuthProto, setAddSnmpV3AuthProto] = useState('SHA')
  const [addSnmpV3AuthPass, setAddSnmpV3AuthPass] = useState('')
  const [addSnmpV3PrivProto, setAddSnmpV3PrivProto] = useState('AES')
  const [addSnmpV3PrivPass, setAddSnmpV3PrivPass] = useState('')
  const [addSnmpPort, setAddSnmpPort] = useState(161)
  const [addSnmpPollInterval, setAddSnmpPollInterval] = useState(60)
  const [submitting, setSubmitting] = useState(false)
  // #2268: tras crear una unidad, el codigo corto de enrolamiento se genera en
  // el propio alta (ya existe el slug) y se muestra con su cuenta atras.
  const [addEnroll, setAddEnroll] = useState<{ slug: string; data: EnrollCodeData } | null>(null)
  const [confirmDeleteFor, setConfirmDeleteFor] = useState<string | null>(null)
  // Aviso tras regenerar el token: "hot" (aplicado en caliente) o "manual".
  // Routers con agente nativo (GET /api/agents): marcan cuáles tienen
  // acceso root para poder regenerar su token (Labs). Se guardan las claves
  // del agente, no solo el slug: el slug no es el id del router.
  const [editing, setEditing] = useState<ConfigRouter | null>(null)
  const [editHost, setEditHost] = useState('')
  const [editName, setEditName] = useState('')
  const [editSite, setEditSite] = useState('')
  const [editType, setEditType] = useState<RouterType>('openwrt')
  const [editGateway, setEditGateway] = useState(false)
  const [editInventoryMode, setEditInventoryMode] = useState('auto')
  const [editDisabled, setEditDisabled] = useState(false)
  const [editFirmwareTarget, setEditFirmwareTarget] = useState('')
  const [editSnmpEnabled, setEditSnmpEnabled] = useState(false)
  const [editConsolePolling, setEditConsolePolling] = useState(true)
  const [editSnmpVersion, setEditSnmpVersion] = useState<SnmpVersion>('2c')
  const [editSnmpV3User, setEditSnmpV3User] = useState('')
  const [editSnmpV3Level, setEditSnmpV3Level] = useState('authPriv')
  const [editSnmpV3AuthProto, setEditSnmpV3AuthProto] = useState('SHA')
  const [editSnmpV3AuthPass, setEditSnmpV3AuthPass] = useState('')
  const [editSnmpV3AuthPassSet, setEditSnmpV3AuthPassSet] = useState(false)
  const [editSnmpV3AuthPassTouched, setEditSnmpV3AuthPassTouched] = useState(false)
  const [editSnmpV3PrivProto, setEditSnmpV3PrivProto] = useState('AES')
  const [editSnmpV3PrivPass, setEditSnmpV3PrivPass] = useState('')
  const [editSnmpV3PrivPassSet, setEditSnmpV3PrivPassSet] = useState(false)
  const [editSnmpV3PrivPassTouched, setEditSnmpV3PrivPassTouched] = useState(false)
  const [editSnmpCommunity, setEditSnmpCommunity] = useState('')
  const [editSnmpCommunitySet, setEditSnmpCommunitySet] = useState(false)
  const [editSnmpCommunityTouched, setEditSnmpCommunityTouched] = useState(false)
  const [editSnmpPort, setEditSnmpPort] = useState(161)
  const [editSnmpPollInterval, setEditSnmpPollInterval] = useState(60)
  const [editPollInterval, setEditPollInterval] = useState('')
  // #2505: la cadencia del agente y el aviso de que se está reinstalando para
  // aplicarla, que es lo único que la hace efectiva.
  const [editAgentInterval, setEditAgentInterval] = useState('')
  const [reinstallingAgent, setReinstallingAgent] = useState(false)
  const [editSshPort, setEditSshPort] = useState(22)
  const [editTempThreshold, setEditTempThreshold] = useState('')
  const [editSubmitting, setEditSubmitting] = useState(false)
  const [pubkey, setPubkey] = useState<{ publicKey: string; fingerprint: string } | null>(null)
  const [copied, setCopied] = useState(false)
  const [copyFailed, setCopyFailed] = useState(false)
  const [rotating, setRotating] = useState(false)
  const [rotateConfirmOpen, setRotateConfirmOpen] = useState(false)
  const [rotateError, setRotateError] = useState<string | null>(null)
  const [scanning, setScanning] = useState(false)
  const [candidates, setCandidates] = useState<DiscoverCandidate[] | null>(null)
  const [showAddForm, setShowAddForm] = useState(false)

  const load = useCallback(async () => {
    try {
      const rRes = await fetch('/api/config/routers')
      if (rRes.status === 401) {
        window.location.assign('/login')
        return
      }
      if (!rRes.ok) throw new Error(`HTTP ${rRes.status}`)
      const json = (await rRes.json()) as { routers: ConfigRouter[] }
      setList(json.routers)
      setError(null)
    } catch {
      setError(t('settings.routers.errorGeneric'))
    } finally {
      setLoading(false)
    }
  }, [t])

  useEffect(() => {
    void load()
  }, [load])

  // Clave pública SSH del servidor (para autorizarla en los routers)
  useEffect(() => {
    let disposed = false
    void (async () => {
      try {
        const res = await fetch('/api/config/sshkey')
        if (!res.ok) return
        const json = (await res.json()) as { publicKey: string; fingerprint: string }
        if (!disposed) setPubkey(json)
      } catch {
        /* sin clave: se muestra el bloque vacío */
      }
    })()
    return () => {
      disposed = true
    }
  }, [])

  const copyKey = async () => {
    if (!pubkey) return
    // Helper con fallback para orígenes no seguros (http://<ip> de la LAN):
    // navigator.clipboard no existe ahí y el botón no copiaba nada (#466).
    const ok = await copyToClipboard(pubkey.publicKey)
    setCopyFailed(!ok)
    setCopied(ok)
    window.setTimeout(() => {
      setCopied(false)
      setCopyFailed(false)
    }, 1500)
  }

  const rotateKey = async () => {
    if (rotating) return
    setRotating(true)
    setRotateError(null)
    try {
      const res = await fetch('/api/config/sshkey/rotate', { method: 'POST' })
      if (!res.ok) {
        const body = (await res.json().catch(() => ({}))) as { message?: string }
        throw new Error(body.message ?? `HTTP ${res.status}`)
      }
      const json = (await res.json()) as { publicKey: string; fingerprint: string }
      setPubkey({ publicKey: json.publicKey, fingerprint: json.fingerprint })
      setCopied(false)
      setRotateConfirmOpen(false)
    } catch (err) {
      setRotateError(err instanceof Error ? err.message : t('settings.routers.errorGeneric'))
    } finally {
      setRotating(false)
    }
  }

  const discover = async () => {
    if (scanning) return
    setScanning(true)
    setError(null)
    try {
      const res = await fetch('/api/config/discover?force=1')
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      const json = (await res.json()) as { results: DiscoverCandidate[] }
      setCandidates(json.results)
    } catch {
      setError(t('settings.routers.errorGeneric'))
    } finally {
      setScanning(false)
    }
  }

  const addCandidate = async (cand: DiscoverCandidate) => {
    try {
      const host = cand.hostname?.trim() || cand.host
      const res = await fetch('/api/config/routers', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          host,
          name: cand.hostname?.trim() || undefined,
          type: /GL[.-]?iNet|GL-[A-Z]/i.test(cand.model || '') ? 'glinet' : 'openwrt',
          gateway: cand.isGateway,
        }),
      })
      if (!res.ok && res.status !== 409) throw new Error(`HTTP ${res.status}`)
      setCandidates((prev) =>
        prev?.map((x) => (x.host === cand.host ? { ...x, configured: true } : x)) ?? prev,
      )
      await load()
      refresh()
      onSaved()
    } catch {
      setError(t('settings.routers.errorGeneric'))
    }
  }

  // #2268: genera el codigo corto para una unidad recien creada. Si el router
  // aun no tiene token de agente (alta nueva, enroll-code responde 404), lo
  // crea primero con POST /api/agents y vuelve a pedir el codigo.
  const createEnrollForNewUnit = async (slug: string): Promise<EnrollCodeData | null> => {
    try {
      const fetchCode = async (): Promise<EnrollCodeData | 'missing' | null> => {
        const r = await fetch(`/api/agents/${encodeURIComponent(slug)}/enroll-code`, { method: 'POST' })
        if (r.ok) {
          const j = (await r.json()) as { code?: string; curl?: string; expiresAt?: number }
          if (!j.code || !j.curl) return null
          return { code: j.code, curl: j.curl, expiresAt: j.expiresAt ?? Date.now() + 10 * 60 * 1000 }
        }
        return r.status === 404 ? 'missing' : null
      }
      let res = await fetchCode()
      if (res === 'missing') {
        const mk = await fetch('/api/agents', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ slug }),
        })
        if (!mk.ok) return null
        res = await fetchCode()
      }
      return res && res !== 'missing' ? res : null
    } catch {
      return null
    }
  }

  const add = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!host.trim() || submitting) return
    setSubmitting(true)
    setError(null)
    setAddEnroll(null)
    try {
      const res = await fetch('/api/config/routers', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          host: host.trim(),
          name: name.trim() || undefined,
          type,
          gateway,
          inventory_mode: inventoryMode,
          ssh_port: addSshPort,
          snmp_enabled: addSnmpEnabled,
          snmp_version: addSnmpVersion,
          // En v3 la comunidad no se usa: se omite para no guardar basura.
          snmp_community: addSnmpVersion === '3' ? undefined : addSnmpCommunity.trim() || undefined,
          snmp_v3_user: addSnmpVersion === '3' ? addSnmpV3User.trim() || undefined : undefined,
          snmp_v3_security_level: addSnmpVersion === '3' ? addSnmpV3Level : undefined,
          snmp_v3_auth_proto: addSnmpVersion === '3' ? addSnmpV3AuthProto : undefined,
          snmp_v3_auth_pass:
            addSnmpVersion === '3' && addSnmpV3Level !== 'noAuthNoPriv'
              ? addSnmpV3AuthPass
              : undefined,
          snmp_v3_priv_proto: addSnmpVersion === '3' ? addSnmpV3PrivProto : undefined,
          snmp_v3_priv_pass:
            addSnmpVersion === '3' && addSnmpV3Level === 'authPriv' ? addSnmpV3PrivPass : undefined,
          snmp_port: addSnmpPort,
          snmp_poll_interval: addSnmpPollInterval,
        }),
      })
      if (res.status === 409) {
        setError(t('settings.routers.errorDuplicate'))
        return
      }
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      // #2268: el alta devuelve el router creado (su id es el slug). Si es una
      // unidad de agente, se genera ya el codigo corto para el router.
      const created = (await res.json().catch(() => null)) as { router?: { id?: string } } | null
      const createdSlug = created?.router?.id ?? ''
      const enrollUnit = type === 'openwrt' || type === 'glinet'
      setHost('')
      setName('')
      setType('openwrt')
      setGateway(false)
      setInventoryMode('auto')
      setAddSshPort(22)
      setAddSnmpEnabled(false)
      setAddSnmpVersion('2c')
      setAddSnmpCommunity('')
      setAddSnmpV3User('')
      setAddSnmpV3Level('authPriv')
      setAddSnmpV3AuthProto('SHA')
      setAddSnmpV3AuthPass('')
      setAddSnmpV3PrivProto('AES')
      setAddSnmpV3PrivPass('')
      setAddSnmpPort(161)
      setAddSnmpPollInterval(60)
      setShowAddForm(false)
      await load()
      refresh()
      onSaved()
      if (enrollUnit && createdSlug) {
        const data = await createEnrollForNewUnit(createdSlug)
        if (data) setAddEnroll({ slug: createdSlug, data })
      }
    } catch {
      setError(t('settings.routers.errorGeneric'))
    } finally {
      setSubmitting(false)
    }
  }

  const openEdit = (r: ConfigRouter) => {
    setEditing(r)
    setEditHost(r.host)
    setEditName(r.name ?? '')
    setEditSite(r.site ?? '')
    setEditType(r.type)
    setEditGateway(r.is_gateway)
    setEditInventoryMode(r.inventory_mode ?? (r.agent_only ? 'agent' : 'auto'))
    setEditDisabled(r.disabled ?? false)
    setEditFirmwareTarget(r.firmware_target ?? '')
    setEditSnmpEnabled(r.snmp_enabled ?? false)
    setEditConsolePolling(r.console_polling ?? true)
    setEditSnmpVersion(r.snmp_version === '1' || r.snmp_version === '3' ? r.snmp_version : '2c')
    setEditSnmpV3User(r.snmp_v3_user ?? '')
    setEditSnmpV3Level(r.snmp_v3_security_level ?? 'authPriv')
    setEditSnmpV3AuthProto(r.snmp_v3_auth_proto ?? 'SHA')
    setEditSnmpV3AuthPass('')
    setEditSnmpV3AuthPassSet(r.snmp_v3_auth_pass_set ?? false)
    setEditSnmpV3AuthPassTouched(false)
    setEditSnmpV3PrivProto(r.snmp_v3_priv_proto ?? 'AES')
    setEditSnmpV3PrivPass('')
    setEditSnmpV3PrivPassSet(r.snmp_v3_priv_pass_set ?? false)
    setEditSnmpV3PrivPassTouched(false)
    setEditSnmpCommunity('')
    setEditSnmpCommunitySet(r.snmp_community_set)
    setEditSnmpCommunityTouched(false)
    setEditSnmpPort(r.snmp_port ?? 161)
    setEditSnmpPollInterval(r.snmp_poll_interval ?? 60)
    // #2444: vacío = sigue la cadencia global, que es lo que significa 0.
    setEditPollInterval(r.poll_interval ? String(r.poll_interval) : '')
    // #2505: vacío = el default del binario del agente.
    setEditAgentInterval(r.agent_interval ? String(r.agent_interval) : '')
    setEditSshPort(r.ssh_port ?? 22)
    setEditTempThreshold(r.temp_threshold != null ? String(r.temp_threshold) : '')
    setError(null)
  }

  const saveEdit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!editing || editSubmitting) return
    setEditSubmitting(true)
    setError(null)
    try {
      const res = await fetch(`/api/config/routers/${encodeURIComponent(editing.id)}`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          host: editHost.trim(),
          name: editName.trim() || undefined,
          type: editType,
          site: editSite.trim(),
          gateway: editGateway,
          inventory_mode: editInventoryMode,
          disabled: editDisabled,
          firmware_target: editFirmwareTarget.trim(),
          snmp_enabled: editSnmpEnabled,
          snmp_version: editSnmpVersion,
          snmp_community: editSnmpCommunityTouched ? editSnmpCommunity.trim() : undefined,
          snmp_v3_user: editSnmpVersion === '3' ? editSnmpV3User.trim() : undefined,
          snmp_v3_security_level: editSnmpVersion === '3' ? editSnmpV3Level : undefined,
          snmp_v3_auth_proto: editSnmpVersion === '3' ? editSnmpV3AuthProto : undefined,
          // Las passphrases solo viajan si el usuario las toca: nil conserva
          // el secreto guardado y "" lo borra.
          snmp_v3_auth_pass: editSnmpVersion === '3' && editSnmpV3AuthPassTouched ? editSnmpV3AuthPass : undefined,
          snmp_v3_priv_proto: editSnmpVersion === '3' ? editSnmpV3PrivProto : undefined,
          snmp_v3_priv_pass: editSnmpVersion === '3' && editSnmpV3PrivPassTouched ? editSnmpV3PrivPass : undefined,
          snmp_port: editSnmpPort,
          snmp_poll_interval: editSnmpPollInterval,
          poll_interval: editPollInterval.trim() === '' ? 0 : Number(editPollInterval),
          agent_interval: editAgentInterval.trim() === '' ? 0 : Number(editAgentInterval),
          ssh_port: editSshPort,
          temp_threshold: editTempThreshold.trim() === '' ? 0 : Number(editTempThreshold),
          console_polling: editConsolePolling,
        }),
      })
      if (res.status === 409) {
        setError(t('settings.routers.errorDuplicate'))
        return
      }
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      // #2505: la cadencia del agente vive en el env que le escribe el
      // instalador, así que guardarla no cambia nada hasta reinstalarlo. El
      // servidor dice cuándo hace falta - solo si el número ha cambiado de
      // verdad y la unidad corre el binario - y aquí se encadena, porque un
      // ajuste que se guarda y no hace nada es peor que no tenerlo.
      const saved = (await res.json().catch(() => ({}))) as { agent_reinstall_required?: boolean }
      if (saved.agent_reinstall_required) {
        setReinstallingAgent(true)
        try {
          const out = await reinstallAgent(editing.id)
          // null = la petición no se hizo (fuera de modo live, p. ej. la demo).
          // No es un éxito, así que se cuenta como lo que es: el número está
          // guardado y el agente sigue con el anterior.
          if (!out || !out.recovered) {
            // El script terminó pero el agente no volvió a empujar: el número
            // está guardado y el agente sigue con el anterior, que es
            // exactamente lo que el operador necesita saber.
            setError(t('settings.routers.agentIntervalReinstallFailed'))
            return
          }
        } catch {
          setError(t('settings.routers.agentIntervalReinstallFailed'))
          return
        } finally {
          setReinstallingAgent(false)
        }
      }
      setEditing(null)
      await load()
      refresh()
      onSaved()
    } catch {
      setError(t('settings.routers.errorGeneric'))
    } finally {
      setEditSubmitting(false)
    }
  }

  const remove = async (r: ConfigRouter) => {
    try {
      const res = await fetch(`/api/config/routers/${encodeURIComponent(r.id)}`, { method: 'DELETE' })
      if (!res.ok && res.status !== 204) throw new Error(`HTTP ${res.status}`)
      setConfirmDeleteFor(null)
      await load()
      refresh()
    } catch {
      setError(t('settings.routers.errorGeneric'))
    }
  }

  return (
    <Card
      title={t('settings.routers.title')}
      caption={t('settings.routers.caption')}
      index={4}
      reduce={reduce}
      headerSlot={
        <div className="flex items-center gap-2">
          <InfoTip text={t('settings.routers.hint')} />
          <button
            type="button"
            onClick={() => void discover()}
            disabled={scanning}
            className="flex items-center gap-1.5 rounded-lg border border-border bg-elevated px-3 py-2 text-sm font-medium text-text-secondary transition-colors duration-150 hover:border-accent/40 hover:text-accent disabled:opacity-50"
          >
            <Radar className={cn('h-4 w-4', scanning && 'animate-pulse')} strokeWidth={1.75} />
            {scanning ? t('settings.routers.discovering') : t('settings.routers.discover')}
          </button>
          <button
            type="button"
            aria-expanded={showAddForm}
            onClick={() => setShowAddForm((v) => !v)}
            className="flex items-center gap-1.5 rounded-lg border border-accent bg-accent-soft px-3 py-2 text-sm font-medium text-accent transition-colors duration-150 hover:brightness-105"
          >
            <Plus className="h-4 w-4" strokeWidth={1.75} />
            {t('settings.routers.addDevice')}
          </button>
        </div>
      }
    >
      {/* Lista configurada (tabla como en el mockup: IP | Nombre | Rol | Acciones) */}
      {loading ? (
        <p className="text-caption text-text-muted">…</p>
      ) : list.length === 0 ? (
        <p className="rounded-xl bg-elevated px-3.5 py-2.5 text-caption leading-relaxed text-text-muted">
          {t('settings.routers.empty')}
        </p>
      ) : (
        <div className="overflow-x-auto rounded-xl border border-border">
          <table className="w-full border-collapse text-left text-[13px]">
            <thead>
              <tr className="border-b border-border">
                <th className="px-3.5 py-2.5 text-[10px] font-semibold uppercase tracking-wider text-text-muted">IP</th>
                <th className="px-3.5 py-2.5 text-[10px] font-semibold uppercase tracking-wider text-text-muted">{t('settings.routers.name')}</th>
                <th className="px-3.5 py-2.5 text-[10px] font-semibold uppercase tracking-wider text-text-muted">{t('settings.routers.role')}</th>
                <th className="px-3.5 py-2.5 text-right text-[10px] font-semibold uppercase tracking-wider text-text-muted">{t('settings.routers.actions')}</th>
              </tr>
            </thead>
            <tbody>
              {list.map((r) => (
                <tr key={r.id} className="border-b border-border/60 transition-colors last:border-0 hover:bg-hover/40">
                  <td className="px-3.5 py-2.5 font-mono text-[12px] font-medium text-text-primary">{r.host}</td>
                  <td className="px-3.5 py-2.5 text-text-secondary">{r.name && r.name !== r.host ? r.name : '—'}</td>
                  <td className="px-3.5 py-2.5">
                    {r.disabled ? (
                      <span className="rounded bg-elevated px-1.5 py-0.5 text-[10px] font-bold uppercase tracking-wide text-warn ring-1 ring-inset ring-warn/40">
                        {t('settings.routers.disabledBadge')}
                      </span>
                    ) : r.is_gateway ? (
                      <span className="rounded bg-accent-soft px-1.5 py-0.5 text-[10px] font-bold uppercase tracking-wide text-accent">
                        {t('settings.routers.gatewayBadge')}
                      </span>
                    ) : r.inventory_mode === 'ssh' ? (
                      <span className="rounded bg-elevated px-1.5 py-0.5 text-[10px] font-bold uppercase tracking-wide text-text-muted ring-1 ring-inset ring-border">
                        {t('settings.routers.inventoryModeSshBadge')}
                      </span>
                    ) : r.agent_only ? (
                      <span className="rounded bg-elevated px-1.5 py-0.5 text-[10px] font-bold uppercase tracking-wide text-text-muted ring-1 ring-inset ring-border">
                        {t('settings.routers.agentOnlyBadge')}
                      </span>
                    ) : r.type === 'managed-switch' ? (
                      <span className="rounded bg-elevated px-1.5 py-0.5 text-[10px] font-bold uppercase tracking-wide text-text-muted ring-1 ring-inset ring-border">
                        {t('settings.routers.typeManaged')}
                      </span>
                    ) : r.type === 'external' ? (
                      <span className="rounded bg-elevated px-1.5 py-0.5 text-[10px] font-bold uppercase tracking-wide text-text-muted ring-1 ring-inset ring-border">
                        {t('settings.routers.typeExternal')}
                      </span>
                    ) : (
                      <span className="rounded bg-elevated px-1.5 py-0.5 text-[10px] font-bold uppercase tracking-wide text-text-primary ring-1 ring-inset ring-border">
                        {t('settings.routers.openWrtBadge')}
                      </span>
                    )}
                  </td>
                  <td className="px-3.5 py-2.5">
                    <span className="flex items-center justify-end gap-1.5">
                      <button
                        type="button"
                        onClick={() => openEdit(r)}
                        aria-label={t('settings.routers.edit')}
                        title={t('settings.routers.edit')}
                        className="flex h-7 w-7 items-center justify-center rounded-lg border border-border text-text-muted transition-colors duration-150 hover:border-accent/40 hover:text-accent"
                      >
                        <Pencil className="h-3.5 w-3.5" strokeWidth={1.75} />
                      </button>
                    </span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <AlertDialog open={confirmDeleteFor !== null} onOpenChange={(open) => !open && setConfirmDeleteFor(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('settings.routers.deleteTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('settings.routers.deleteDesc')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('settings.users.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                const target = list.find((x) => x.id === confirmDeleteFor)
                if (target) void remove(target)
              }}
              className="bg-danger text-canvas hover:bg-danger/90"
            >
              <Trash2 className="mr-1.5 h-4 w-4" strokeWidth={2} />
              {t('settings.routers.delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Panel de descubrimiento (candidatos) y alta manual (issue #144) */}
      <div className="mt-4 border-t border-border pt-4">
        <p className="text-caption text-text-muted">{t('settings.routers.discoverCaption')}</p>
        {candidates !== null && (
          <ul className="mt-3 flex flex-col gap-2">
            {candidates.length === 0 && (
              <li className="rounded-xl bg-elevated px-3.5 py-2.5 text-caption text-text-muted">
                {t('settings.routers.discoverNone')}
              </li>
            )}
            {candidates.map((cand) => (
              <li
                key={cand.host}
                className="flex items-center gap-3 rounded-xl border border-border bg-elevated px-3.5 py-2.5"
              >
                <RouterIcon className="h-4 w-4 shrink-0 text-text-muted" strokeWidth={1.75} />
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <span className="truncate text-sm font-medium text-text-primary">
                      {cand.model || cand.hostname || cand.host}
                    </span>
                    {cand.isGateway && (
                      <span className="rounded-full bg-accent-soft px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wider text-accent">
                        {t('settings.routers.gatewayBadge')}
                      </span>
                    )}
                  </div>
                  <div className="font-mono text-caption text-text-muted">{cand.hostname ? `${cand.host} (${cand.hostname})` : cand.host}</div>
                </div>
                {cand.configured ? (
                  <span className="shrink-0 text-caption text-text-muted">{t('settings.routers.alreadyAdded')}</span>
                ) : cand.authorized ? (
                  <button
                    type="button"
                    onClick={() => void addCandidate(cand)}
                    className="flex shrink-0 items-center gap-1.5 rounded-lg bg-accent px-3 py-1.5 text-xs font-medium text-canvas transition-opacity hover:opacity-90"
                  >
                    <Plus className="h-3.5 w-3.5" strokeWidth={2} />
                    {t('settings.routers.add')}
                  </button>
                ) : (
                  <span className="flex shrink-0 items-center gap-1.5 rounded-full bg-warn/10 px-2.5 py-1 text-[10px] font-semibold uppercase tracking-wider text-warn">
                    <KeyRound className="h-3 w-3" strokeWidth={2} />
                    {t('settings.routers.needsKey')}
                  </span>
                )}
              </li>
            ))}
          </ul>
        )}

        {showAddForm && (
        <form onSubmit={(e) => void add(e)} className="mt-3">
        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          <input
            type="text"
            required
            value={host}
            onChange={(e) => setHost(e.target.value)}
            placeholder={t('settings.routers.host')}
            aria-label={t('settings.routers.host')}
            className="rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
          />
          <input
            type="text"
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder={t('settings.routers.name')}
            aria-label={t('settings.routers.name')}
            className="rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
          />
          <input
            type="text"
            min={1}
            max={65535}
            value={addSshPort}
            onChange={(e) => setAddSshPort(Number(e.target.value))}
            placeholder={t('settings.routers.sshPort')}
            aria-label={t('settings.routers.sshPort')}
            title={t('settings.routers.sshPortHint')}
            className="rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
          />
        </div>
        <div className="mt-2.5 flex flex-wrap items-center gap-3">
          <SegmentedControl
            options={[
              { value: 'openwrt', label: 'OpenWrt' },
              { value: 'glinet', label: 'GL.iNet' },
              { value: 'managed-switch', label: t('settings.routers.typeManaged') },
              { value: 'external', label: t('settings.routers.typeExternal') },
            ]}
            value={type}
            onChange={(v) => setType(v as RouterType)}
            ariaLabel={t('settings.routers.type')}
          />
          <label className="flex cursor-pointer items-center gap-2 text-sm text-text-secondary">
            <Switch checked={gateway} onCheckedChange={setGateway} />
            {t('settings.routers.gateway')}
          </label>
          <div className="flex items-center gap-2 text-sm text-text-secondary">
            <span>{t('settings.routers.inventoryMode')}</span>
            <SegmentedControl
              options={[
                { value: 'auto', label: t('settings.routers.inventoryModeAuto') },
                { value: 'agent', label: t('settings.routers.inventoryModeAgent') },
                { value: 'ssh', label: t('settings.routers.inventoryModeSsh') },
              ]}
              value={inventoryMode}
              onChange={setInventoryMode}
              ariaLabel={t('settings.routers.inventoryMode')}
            />
          </div>
          <button
            type="submit"
            disabled={submitting || !host.trim()}
            className="ml-auto flex items-center gap-2 rounded-lg bg-accent px-4 py-2 text-sm font-medium text-canvas transition-opacity duration-150 hover:opacity-90 disabled:opacity-40"
          >
            <Plus className="h-4 w-4" strokeWidth={2} />
            {submitting ? t('settings.routers.adding') : t('settings.routers.add')}
          </button>
        </div>
        {(type === 'managed-switch' || type === 'external') && (
          <div className="mt-2.5 space-y-2.5 rounded-lg border border-border bg-canvas/50 p-3">
            <label className="flex cursor-pointer items-center gap-2 text-sm text-text-secondary">
              <Switch checked={addSnmpEnabled} onCheckedChange={setAddSnmpEnabled} />
              {t('settings.routers.snmpEnabled')}
              <InfoTip text={t('settings.routers.snmpEnabledHint')} />
            </label>
            {addSnmpEnabled && (
              <div className="space-y-2.5">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-caption font-medium uppercase tracking-[0.06em] text-text-muted">
                    {t('settings.routers.snmpVersion')}
                  </span>
                  <SegmentedControl
                    options={[
                      { value: '1', label: 'v1' },
                      { value: '2c', label: 'v2c' },
                      { value: '3', label: 'v3' },
                    ]}
                    value={addSnmpVersion}
                    onChange={setAddSnmpVersion}
                    ariaLabel={t('settings.routers.snmpVersion')}
                  />
                  <InfoTip text={t('settings.routers.snmpVersionHint')} />
                </div>
                {addSnmpVersion === '3' ? (
                  <SnmpV3Fields
                    idPrefix="add-snmp"
                    user={addSnmpV3User}
                    onUser={setAddSnmpV3User}
                    level={addSnmpV3Level}
                    onLevel={setAddSnmpV3Level}
                    authProto={addSnmpV3AuthProto}
                    onAuthProto={setAddSnmpV3AuthProto}
                    authPass={addSnmpV3AuthPass}
                    onAuthPass={setAddSnmpV3AuthPass}
                    privProto={addSnmpV3PrivProto}
                    onPrivProto={setAddSnmpV3PrivProto}
                    privPass={addSnmpV3PrivPass}
                    onPrivPass={setAddSnmpV3PrivPass}
                  />
                ) : (
                  <div>
                    <div className="mb-1 flex items-center gap-1">
                      <label htmlFor="add-snmp-community" className="block text-caption font-medium uppercase tracking-[0.06em] text-text-muted">
                        {t('settings.routers.snmpCommunity')}
                      </label>
                      <InfoTip text={t('settings.routers.snmpCommunityHint')} />
                    </div>
                    <SnmpCommunityField
                      id="add-snmp-community"
                      value={addSnmpCommunity}
                      onChange={setAddSnmpCommunity}
                      ariaLabel={t('settings.routers.snmpCommunity')}
                    />
                  </div>
                )}
                <div className="grid grid-cols-2 gap-2.5">
                  <div>
                    <label htmlFor="add-snmp-port" className="mb-1 block text-caption font-medium uppercase tracking-[0.06em] text-text-muted">
                      {t('settings.routers.snmpPort')}
                    </label>
                    <input
                      id="add-snmp-port"
                      type="text"
                      min={1}
                      max={65535}
                      value={addSnmpPort}
                      onChange={(e) => setAddSnmpPort(Number(e.target.value))}
                      aria-label={t('settings.routers.snmpPort')}
                      className="w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
                    />
                  </div>
                  <div>
                    <label htmlFor="add-snmp-poll-interval" className="mb-1 block text-caption font-medium uppercase tracking-[0.06em] text-text-muted">
                      {t('settings.routers.snmpPollInterval')}
                    </label>
                    <input
                      id="add-snmp-poll-interval"
                      type="text"
                      min={10}
                      max={3600}
                      value={addSnmpPollInterval}
                      onChange={(e) => setAddSnmpPollInterval(Number(e.target.value))}
                      aria-label={t('settings.routers.snmpPollInterval')}
                      className="w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
                    />
                  </div>
                </div>
              </div>
            )}
          </div>
        )}
        {error && <p className="mt-2 text-caption text-danger">{error}</p>}
        </form>
        )}
        {/* #2268: codigo corto de enrolamiento generado en el propio alta. */}
        {addEnroll && (
          <div className="mt-3 rounded-xl border border-border bg-elevated px-3.5 py-2.5">
            <div className="flex items-center justify-between gap-2">
              <div className="min-w-0 truncate text-sm font-semibold text-text-primary">
                {t('routerDetail.enrollTitle')} · <span className="font-mono">{addEnroll.slug}</span>
              </div>
              <button
                type="button"
                onClick={() => setAddEnroll(null)}
                aria-label={t('common.close')}
                className="shrink-0 rounded-lg px-2 py-1 text-caption text-text-muted transition-colors hover:bg-hover hover:text-text-primary"
              >
                {t('common.close')}
              </button>
            </div>
            <p className="mt-0.5 text-caption text-text-muted">{t('routerDetail.enrollHint')}</p>
            <EnrollCodeBox data={addEnroll.data} />
          </div>
        )}
      </div>

      {/* Edición en popup (issue #144): el form de edición ya no se cuela al
          fondo de la tarjeta; abre un diálogo centrado. */}
      <Dialog open={editing !== null} onOpenChange={(open) => !open && setEditing(null)}>
        {editing && (
          <DialogContent className="max-w-md">
            <DialogHeader>
              <DialogTitle className="flex items-center gap-2">
                <Pencil className="h-4 w-4 text-accent" strokeWidth={1.75} />
                {t('settings.routers.editTitle', { id: editing.id })}
              </DialogTitle>
              <DialogDescription>{t('settings.routers.editHint')}</DialogDescription>
            </DialogHeader>
            <form onSubmit={(e) => void saveEdit(e)} className="space-y-3">
              <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                <div>
                  <label htmlFor="edit-host" className="mb-1 block text-caption font-medium uppercase tracking-[0.06em] text-text-muted">
                    {t('settings.routers.host')}
                  </label>
                  <input
                    id="edit-host"
                    type="text"
                    required
                    value={editHost}
                    onChange={(e) => setEditHost(e.target.value)}
                    placeholder={t('settings.routers.host')}
                    aria-label={t('settings.routers.host')}
                    className="w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
                  />
                </div>
                <div>
                  <label htmlFor="edit-name" className="mb-1 flex items-center gap-1 text-caption font-medium uppercase tracking-[0.06em] text-text-muted">
                    {t('settings.routers.name')}
                    <InfoTip text={t('settings.routers.nameOverrideHint')} />
                  </label>
                  <input
                    id="edit-name"
                    type="text"
                    value={editName}
                    onChange={(e) => setEditName(e.target.value)}
                    placeholder={t('settings.routers.name')}
                    aria-label={t('settings.routers.name')}
                    className="w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
                  />
                </div>
              </div>
              <div>
                <label htmlFor="edit-site" className="mb-1 flex items-center gap-1 text-caption font-medium uppercase tracking-[0.06em] text-text-muted">
                  {t('settings.routers.site')}
                  <InfoTip text={t('settings.routers.siteHint')} />
                </label>
                <input
                  id="edit-site"
                  type="text"
                  value={editSite}
                  onChange={(e) => setEditSite(e.target.value)}
                  placeholder={t('settings.routers.site')}
                  aria-label={t('settings.routers.site')}
                  className="w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
                />
              </div>
              <div>
                <label htmlFor="ssh-port" className="mb-1 block text-caption font-medium uppercase tracking-[0.06em] text-text-muted">
                  {t('settings.routers.sshPort')}
                </label>
                <input
                  id="ssh-port"
                  type="text"
                  min={1}
                  max={65535}
                  value={editSshPort}
                  onChange={(e) => setEditSshPort(Number(e.target.value))}
                  aria-label={t('settings.routers.sshPort')}
                  title={t('settings.routers.sshPortHint')}
                  className="rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
                />
              </div>
              <div>
                <label htmlFor="poll-interval" className="mb-1 flex items-center gap-1 text-caption font-medium uppercase tracking-[0.06em] text-text-muted">
                  {t('settings.routers.pollInterval')}
                  <InfoTip text={t('settings.routers.pollIntervalHint')} />
                </label>
                <input
                  id="poll-interval"
                  type="number"
                  min={10}
                  max={86400}
                  value={editPollInterval}
                  onChange={(e) => setEditPollInterval(e.target.value)}
                  placeholder={t('settings.routers.pollIntervalPlaceholder')}
                  aria-label={t('settings.routers.pollInterval')}
                  className="w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
                />
              </div>
              <div>
                <label htmlFor="agent-interval" className="mb-1 flex items-center gap-1 text-caption font-medium uppercase tracking-[0.06em] text-text-muted">
                  {t('settings.routers.agentInterval')}
                  <InfoTip text={t('settings.routers.agentIntervalHint')} />
                </label>
                <input
                  id="agent-interval"
                  type="number"
                  min={10}
                  max={86400}
                  value={editAgentInterval}
                  onChange={(e) => setEditAgentInterval(e.target.value)}
                  placeholder={t('settings.routers.agentIntervalPlaceholder')}
                  aria-label={t('settings.routers.agentInterval')}
                  className="w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
                />
              </div>
              <div>
                <label htmlFor="temp-threshold" className="mb-1 flex items-center gap-1 text-caption font-medium uppercase tracking-[0.06em] text-text-muted">
                  {t('settings.routers.tempThreshold')}
                  <InfoTip text={t('settings.routers.tempThresholdHint')} />
                </label>
                <input
                  id="temp-threshold"
                  type="number"
                  min={0}
                  max={150}
                  value={editTempThreshold}
                  onChange={(e) => setEditTempThreshold(e.target.value)}
                  placeholder="65"
                  aria-label={t('settings.routers.tempThreshold')}
                  className="w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
                />
              </div>
              <div className="flex flex-wrap items-center gap-3">
                <SegmentedControl
                  options={[
                    { value: 'openwrt', label: 'OpenWrt' },
                    { value: 'glinet', label: 'GL.iNet' },
                    { value: 'managed-switch', label: t('settings.routers.typeManaged') },
                    { value: 'external', label: t('settings.routers.typeExternal') },
                  ]}
                  value={editType}
                  onChange={(v) => setEditType(v as RouterType)}
                  ariaLabel={t('settings.routers.type')}
                />
                <label className="flex cursor-pointer items-center gap-2 text-sm text-text-secondary">
                  <Switch checked={editGateway} onCheckedChange={setEditGateway} />
                  {t('settings.routers.gateway')}
                </label>
                <div className="flex items-center gap-2 text-sm text-text-secondary">
                  <span>{t('settings.routers.inventoryMode')}</span>
                  <SegmentedControl
                    options={[
                      { value: 'auto', label: t('settings.routers.inventoryModeAuto') },
                      { value: 'agent', label: t('settings.routers.inventoryModeAgent') },
                      { value: 'ssh', label: t('settings.routers.inventoryModeSsh') },
                    ]}
                    value={editInventoryMode}
                    onChange={setEditInventoryMode}
                    ariaLabel={t('settings.routers.inventoryMode')}
                  />
                  <InfoTip text={t('settings.routers.inventoryModeHint')} />
                </div>
                {/* #1085: pausa la unidad sin borrarla ni perder histórico. */}
                <label className="flex cursor-pointer items-center gap-2 text-sm text-text-secondary">
                  <Switch checked={editDisabled} onCheckedChange={setEditDisabled} />
                  {t('settings.routers.disabled')}
                  <InfoTip text={t('settings.routers.disabledHint')} />
                </label>
                {editType === 'managed-switch' && (
                  <label className="flex cursor-pointer items-start gap-2 text-sm text-text-secondary">
                    <Switch checked={editConsolePolling} onCheckedChange={setEditConsolePolling} className="mt-0.5" />
                    <span className="flex items-center gap-1">
                      {t('settings.routers.consolePolling')}
                      <InfoTip text={t('settings.routers.consolePollingHint')} />
                    </span>
                  </label>
                )}
              </div>
              {(editType === 'openwrt' || editType === 'glinet') && (
                <div>
                  <label htmlFor="firmware-target" className="mb-1 block text-caption font-medium uppercase tracking-[0.06em] text-text-muted">
                    {t('settings.routers.firmwareTarget')}
                  </label>
                  <input
                    id="firmware-target"
                    type="text"
                    value={editFirmwareTarget}
                    onChange={(e) => setEditFirmwareTarget(e.target.value)}
                    placeholder={t('settings.routers.firmwareTargetPlaceholder')}
                    aria-label={t('settings.routers.firmwareTarget')}
                    className="w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
                  />
                  <p className="mt-1 text-caption leading-relaxed text-text-muted">{t('settings.routers.firmwareTargetHint')}</p>
                </div>
              )}
              {(editType === 'managed-switch' || editType === 'external' || editSnmpEnabled) && (
                <div className="space-y-2.5 rounded-lg border border-border bg-canvas/50 p-3">
                  <label className="flex cursor-pointer items-center gap-2 text-sm text-text-secondary">
                    <Switch checked={editSnmpEnabled} onCheckedChange={setEditSnmpEnabled} />
                    {t('settings.routers.snmpEnabled')}
                    <InfoTip text={t('settings.routers.snmpEnabledHint')} />
                  </label>
                  {editSnmpEnabled && (
                    <div className="space-y-2.5">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="text-caption font-medium uppercase tracking-[0.06em] text-text-muted">
                          {t('settings.routers.snmpVersion')}
                        </span>
                        <SegmentedControl
                          options={[
                            { value: '1', label: 'v1' },
                            { value: '2c', label: 'v2c' },
                            { value: '3', label: 'v3' },
                          ]}
                          value={editSnmpVersion}
                          onChange={setEditSnmpVersion}
                          ariaLabel={t('settings.routers.snmpVersion')}
                        />
                        <InfoTip text={t('settings.routers.snmpVersionHint')} />
                      </div>
                      {editSnmpVersion === '3' ? (
                        <SnmpV3Fields
                          idPrefix="edit-snmp"
                          user={editSnmpV3User}
                          onUser={setEditSnmpV3User}
                          level={editSnmpV3Level}
                          onLevel={setEditSnmpV3Level}
                          authProto={editSnmpV3AuthProto}
                          onAuthProto={setEditSnmpV3AuthProto}
                          authPass={editSnmpV3AuthPass}
                          onAuthPass={(v) => {
                            setEditSnmpV3AuthPass(v)
                            setEditSnmpV3AuthPassTouched(true)
                          }}
                          authPassSet={editSnmpV3AuthPassSet}
                          onAuthPassClear={
                            editSnmpV3AuthPassSet
                              ? () => {
                                  setEditSnmpV3AuthPass('')
                                  setEditSnmpV3AuthPassSet(false)
                                  setEditSnmpV3AuthPassTouched(true)
                                }
                              : undefined
                          }
                          privProto={editSnmpV3PrivProto}
                          onPrivProto={setEditSnmpV3PrivProto}
                          privPass={editSnmpV3PrivPass}
                          onPrivPass={(v) => {
                            setEditSnmpV3PrivPass(v)
                            setEditSnmpV3PrivPassTouched(true)
                          }}
                          privPassSet={editSnmpV3PrivPassSet}
                          onPrivPassClear={
                            editSnmpV3PrivPassSet
                              ? () => {
                                  setEditSnmpV3PrivPass('')
                                  setEditSnmpV3PrivPassSet(false)
                                  setEditSnmpV3PrivPassTouched(true)
                                }
                              : undefined
                          }
                        />
                      ) : (
                        <div>
                          <div className="mb-1 flex items-center gap-1">
                            <label htmlFor="snmp-community" className="block text-caption font-medium uppercase tracking-[0.06em] text-text-muted">
                              {t('settings.routers.snmpCommunity')}
                            </label>
                            <InfoTip text={t('settings.routers.snmpCommunityHint')} />
                          </div>
                          <SnmpCommunityField
                            id="snmp-community"
                            value={editSnmpCommunity}
                            onChange={(v) => { setEditSnmpCommunity(v); setEditSnmpCommunityTouched(true) }}
                            ariaLabel={t('settings.routers.snmpCommunity')}
                          />
                          {editSnmpCommunitySet && !editSnmpCommunityTouched && (
                            <div className="mt-1 flex items-center gap-2 text-xs text-muted-foreground">
                              <span>{t('settings.routers.snmpCommunityConfigured')}</span>
                              <button
                                type="button"
                                className="text-primary underline"
                                onClick={() => {
                                  setEditSnmpCommunity('')
                                  setEditSnmpCommunitySet(false)
                                  setEditSnmpCommunityTouched(true)
                                }}
                              >
                                {t('settings.routers.snmpCommunityClear')}
                              </button>
                            </div>
                          )}
                        </div>
                      )}
                      <div className="grid grid-cols-2 gap-2.5">
                        <div>
                          <label htmlFor="snmp-port" className="mb-1 block text-caption font-medium uppercase tracking-[0.06em] text-text-muted">
                            {t('settings.routers.snmpPort')}
                          </label>
                          <input
                            id="snmp-port"
                            type="text"
                            min={1}
                            max={65535}
                            value={editSnmpPort}
                            onChange={(e) => setEditSnmpPort(Number(e.target.value))}
                            aria-label={t('settings.routers.snmpPort')}
                            className="w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
                          />
                        </div>
                        <div>
                          <label htmlFor="snmp-poll-interval" className="mb-1 block text-caption font-medium uppercase tracking-[0.06em] text-text-muted">
                            {t('settings.routers.snmpPollInterval')}
                          </label>
                          <input
                            id="snmp-poll-interval"
                            type="text"
                            min={10}
                            max={3600}
                            value={editSnmpPollInterval}
                            onChange={(e) => setEditSnmpPollInterval(Number(e.target.value))}
                            aria-label={t('settings.routers.snmpPollInterval')}
                            className="w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
                          />
                        </div>
                      </div>
                    </div>
                  )}
                </div>
              )}
              {error && <p className="text-caption text-danger">{error}</p>}
              <div className="flex items-center justify-between gap-2">
                <button
                  type="button"
                  onClick={() => {
                    setConfirmDeleteFor(editing.id)
                    setEditing(null)
                  }}
                  className="inline-flex items-center gap-1.5 rounded-lg border border-danger/30 bg-danger/10 px-3 py-2 text-sm font-medium text-danger transition-colors duration-150 hover:bg-danger/15"
                >
                  <Trash2 className="h-4 w-4" strokeWidth={1.75} />
                  {t('settings.routers.delete')}
                </button>
                <div className="flex gap-2">
                  <button
                    type="button"
                    onClick={() => setEditing(null)}
                    className="rounded-lg border border-border px-3 py-2 text-sm font-medium text-text-secondary transition-colors duration-150 hover:text-text-primary"
                  >
                    {t('settings.users.cancel')}
                  </button>
                  <button
                    type="submit"
                    disabled={editSubmitting || !editHost.trim()}
                    className="flex items-center gap-2 rounded-lg bg-accent px-4 py-2 text-sm font-medium text-canvas transition-opacity duration-150 hover:opacity-90 disabled:opacity-40"
                  >
                    <Pencil className="h-4 w-4" strokeWidth={2} />
                    {/* #2505: reinstalar el agente por SSH tarda bastante más
                        que guardar, así que el botón dice en qué se está
                        yendo el tiempo en lugar de quedarse en "Guardando". */}
                    {reinstallingAgent
                      ? t('settings.routers.agentIntervalReinstalling')
                      : editSubmitting
                        ? t('settings.routers.saving')
                        : t('settings.routers.save')}
                  </button>
                </div>
              </div>
            </form>
          </DialogContent>
        )}
      </Dialog>

      {/* Clave pública SSH del servidor */}
      <div className="mt-4 border-t border-border pt-4">
        <div className="flex items-center gap-2">
          <KeyRound className="h-4 w-4 text-text-muted" strokeWidth={1.75} />
          <span className="text-sm font-medium text-text-primary">{t('settings.routers.sshKeyTitle')}</span>
          <InfoTip text={t('settings.routers.sshKeyCaption')} />
        </div>
        {pubkey && (
          <div className="mt-2.5 flex items-start gap-2">
            <code className="min-w-0 flex-1 break-all rounded-lg border border-border bg-elevated px-3 py-2 font-mono text-[11px] leading-relaxed text-text-secondary">
              {pubkey.publicKey}
            </code>
            <button
              type="button"
              onClick={() => void copyKey()}
              className="flex shrink-0 items-center gap-1.5 rounded-lg border border-border bg-elevated px-3 py-2 text-xs font-medium text-text-secondary transition-colors duration-150 hover:border-accent/40 hover:text-accent"
            >
              {copied ? <Check className="h-3.5 w-3.5 text-ok" strokeWidth={2} /> : <Copy className="h-3.5 w-3.5" strokeWidth={1.75} />}
              {copied ? t('settings.routers.copied') : copyFailed ? t('settings.routers.copyFailed') : t('settings.routers.copy')}
            </button>
            <button
              type="button"
              onClick={() => {
                setRotateError(null)
                setRotateConfirmOpen(true)
              }}
              className="flex shrink-0 items-center gap-1.5 rounded-lg border border-border bg-elevated px-3 py-2 text-xs font-medium text-text-secondary transition-colors duration-150 hover:border-red-500/40 hover:text-red-500"
            >
              <RotateCw className="h-3.5 w-3.5" strokeWidth={1.75} />
              {t('settings.routers.rotateKey')}
            </button>
          </div>
        )}
      </div>

      <AlertDialog open={rotateConfirmOpen} onOpenChange={setRotateConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('settings.routers.rotateKeyTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('settings.routers.rotateKeyCaption')}</AlertDialogDescription>
          </AlertDialogHeader>
          {rotateError && <p className="text-sm text-red-500">{rotateError}</p>}
          <AlertDialogFooter>
            <AlertDialogCancel disabled={rotating}>{t('settings.users.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={(e) => {
                e.preventDefault()
                void rotateKey()
              }}
              disabled={rotating}
              className="bg-red-600 text-white hover:bg-red-700"
            >
              <RotateCw className="mr-1.5 h-4 w-4" strokeWidth={2} />
              {rotating ? t('settings.routers.rotating') : t('settings.routers.rotateKeyConfirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Card>
  )
}


// ---------------------------------------------------------------------------
// Gestión de usuarios (solo admin): CRUD contra /api/users
// ---------------------------------------------------------------------------

interface ManagedUser {
  id: number
  username: string
  role: 'admin' | 'user'
  oidc?: boolean
}

function UsersManager({ reduce, onSaved }: { reduce: boolean; onSaved: () => void }) {
  const { t } = useTranslation()
  const auth = useAuth()
  const [list, setList] = useState<ManagedUser[]>([])
  const [error, setError] = useState<string | null>(null)
  const [editingPassFor, setEditingPassFor] = useState<number | null>(null)
  const [passDraft, setPassDraft] = useState('')
  const [confirmDeleteFor, setConfirmDeleteFor] = useState<number | null>(null)
  const [newUser, setNewUser] = useState('')
  const [newPass, setNewPass] = useState('')
  const [newAdmin, setNewAdmin] = useState(false)
  const [showCreateForm, setShowCreateForm] = useState(false)
  const [submitting, setSubmitting] = useState(false)

  const load = useCallback(async () => {
    try {
      const res = await fetch('/api/users')
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      const json = (await res.json()) as { users: ManagedUser[] }
      setList(json.users)
      setError(null)
    } catch {
      setError(t('settings.users.errorGeneric'))
    }
  }, [t])

  useEffect(() => {
    let disposed = false
    void (async () => {
      try {
        const res = await fetch('/api/users')
        if (!res.ok) return
        const json = (await res.json()) as { users: ManagedUser[] }
        if (!disposed) setList(json.users)
      } catch {
        /* sin permisos o sin backend: la tarjeta no se muestra */
      }
    })()
    return () => {
      disposed = true
    }
  }, [])

  const add = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!newUser.trim() || !newPass || submitting) return
    setSubmitting(true)
    setError(null)
    try {
      const res = await fetch('/api/users', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ username: newUser.trim(), password: newPass, role: newAdmin ? 'admin' : 'user' }),
      })
      if (res.status === 409) {
        setError(t('settings.users.errorDuplicate'))
        return
      }
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      setNewUser('')
      setNewPass('')
      setNewAdmin(false)
      setShowCreateForm(false)
      await load()
      onSaved()
    } catch {
      setError(t('settings.users.errorGeneric'))
    } finally {
      setSubmitting(false)
    }
  }

  const remove = async (u: ManagedUser) => {
    try {
      const res = await fetch(`/api/users/${u.id}`, { method: 'DELETE' })
      if (!res.ok && res.status !== 204) {
        const body = (await res.json().catch(() => null)) as { message?: string } | null
        throw new Error(body?.message ?? `HTTP ${res.status}`)
      }
      await load()
    } catch (err) {
      setError(err instanceof Error ? err.message : t('settings.users.errorGeneric'))
    }
  }

  const changeRole = async (u: ManagedUser, admin: boolean) => {
    try {
      const res = await fetch(`/api/users/${u.id}/role?role=${admin ? 'admin' : 'user'}`, { method: 'PUT' })
      if (!res.ok && res.status !== 204) {
        const body = (await res.json().catch(() => null)) as { message?: string } | null
        throw new Error(body?.message ?? `HTTP ${res.status}`)
      }
      await load()
      onSaved()
    } catch (err) {
      setError(err instanceof Error ? err.message : t('settings.users.errorGeneric'))
    }
  }

  const changePassword = async (u: ManagedUser) => {
    if (passDraft.length < 6) return
    try {
      const res = await fetch(`/api/users/${u.id}/password`, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ password: passDraft }),
      })
      if (!res.ok && res.status !== 204) {
        const body = (await res.json().catch(() => null)) as { message?: string } | null
        throw new Error(body?.message ?? `HTTP ${res.status}`)
      }
      setEditingPassFor(null)
      setPassDraft('')
      onSaved()
    } catch (err) {
      setError(err instanceof Error ? err.message : t('settings.users.errorGeneric'))
    }
  }

  return (
    <Card title={t('settings.users.title')} caption={t('settings.users.caption')} index={5} reduce={reduce}>
      <ul className="flex flex-col gap-2">
        {list.map((u) => (
          <li key={u.id} className="rounded-xl border border-border bg-elevated px-3.5 py-2.5">
            <div className="flex items-center gap-3">
              <UserCog className="h-4 w-4 shrink-0 text-text-muted" strokeWidth={1.75} />
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                  <span className="truncate text-sm font-medium text-text-primary">{u.username}</span>
                  {u.oidc && <span className="shrink-0 text-caption text-accent">OIDC</span>}
                  {auth?.user === u.username && (
                    <span className="rounded-full bg-ok/10 px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wider text-ok">
                      {t('settings.users.you')}
                    </span>
                  )}
                </div>
              </div>
              <label className="flex shrink-0 cursor-pointer items-center gap-2 text-caption text-text-secondary" title={t('settings.users.roleAdmin')}>
                {t('settings.users.roleAdmin')}
                <Switch
                  checked={u.role === 'admin'}
                  onCheckedChange={(v) => void changeRole(u, v)}
                  disabled={auth?.user === u.username}
                />
              </label>
              {!u.oidc && (
                <button
                  type="button"
                  onClick={() => {
                    setEditingPassFor(editingPassFor === u.id ? null : u.id)
                    setPassDraft('')
                    setConfirmDeleteFor(null)
                  }}
                  aria-label={t('settings.users.changePassword')}
                  title={t('settings.users.changePassword')}
                  className={cn(
                    'flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border transition-colors duration-150',
                    editingPassFor === u.id ? 'border-accent/50 text-accent' : 'border-border text-text-muted hover:border-accent/40 hover:text-accent',
                  )}
                >
                  <KeyRound className="h-4 w-4" strokeWidth={1.75} />
                </button>
              )}
              {auth?.user !== u.username &&
                (confirmDeleteFor === u.id ? (
                  <span className="flex shrink-0 items-center gap-1.5">
                    <button
                      type="button"
                      onClick={() => void remove(u)}
                      className="rounded-lg bg-danger px-2.5 py-1.5 text-[11px] font-semibold text-canvas transition-opacity hover:opacity-90"
                    >
                      {t('settings.users.confirmDelete')}
                    </button>
                    <button
                      type="button"
                      onClick={() => setConfirmDeleteFor(null)}
                      className="rounded-lg border border-border px-2.5 py-1.5 text-[11px] font-medium text-text-secondary transition-colors hover:text-text-primary"
                    >
                      {t('settings.users.cancel')}
                    </button>
                  </span>
                ) : (
                  <button
                    type="button"
                    onClick={() => {
                      setConfirmDeleteFor(u.id)
                      setEditingPassFor(null)
                    }}
                    aria-label={t('settings.users.delete')}
                    className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border text-text-muted transition-colors duration-150 hover:border-danger/40 hover:text-danger"
                  >
                    <Trash2 className="h-4 w-4" strokeWidth={1.75} />
                  </button>
                ))}
            </div>
            {editingPassFor === u.id && (
              <form
                className="mt-2.5 flex items-center gap-2 border-t border-border pt-2.5"
                onSubmit={(e) => {
                  e.preventDefault()
                  void changePassword(u)
                }}
              >
                <input
                  type="password"
                  required
                  minLength={6}
                  value={passDraft}
                  onChange={(e) => setPassDraft(e.target.value)}
                  placeholder={t('settings.users.newPassword')}
                  aria-label={t('settings.users.newPassword')}
                  autoComplete="new-password"
                  className="min-w-0 flex-1 rounded-lg border border-border bg-elevated px-3 py-1.5 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
                />
                <button
                  type="submit"
                  disabled={passDraft.length < 6}
                  className="shrink-0 rounded-lg bg-accent px-3 py-1.5 text-xs font-semibold text-canvas transition-opacity hover:opacity-90 disabled:opacity-40"
                >
                  {t('settings.users.savePassword')}
                </button>
              </form>
            )}
          </li>
        ))}
      </ul>

      {/* Alta de usuario colapsada tras botón (SPEC-65 D65-7b) */}
      <div className="mt-4 border-t border-border pt-4">
        <button
          type="button"
          aria-expanded={showCreateForm}
          onClick={() => setShowCreateForm((v) => !v)}
          className="flex items-center gap-2 rounded-lg border border-border bg-elevated px-3.5 py-2 text-sm font-medium text-text-secondary transition-colors duration-150 hover:border-accent/40 hover:text-accent"
        >
          <Plus className="h-4 w-4" strokeWidth={1.75} />
          {t('settings.users.createUser')}
        </button>
        {showCreateForm && (
        <form onSubmit={(e) => void add(e)} className="mt-3">
        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          <input
            type="text"
            required
            value={newUser}
            onChange={(e) => setNewUser(e.target.value)}
            placeholder={t('settings.users.username')}
            aria-label={t('settings.users.username')}
            className="rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
          />
          <input
            type="password"
            required
            minLength={6}
            value={newPass}
            onChange={(e) => setNewPass(e.target.value)}
            placeholder={t('settings.users.password')}
            aria-label={t('settings.users.password')}
            autoComplete="new-password"
            className="rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
          />
        </div>
        <div className="mt-2.5 flex flex-wrap items-center gap-3">
          <label className="flex cursor-pointer items-center gap-2 text-sm text-text-secondary">
            <Switch checked={newAdmin} onCheckedChange={setNewAdmin} />
            {t('settings.users.roleAdmin')}
          </label>
          <button
            type="submit"
            disabled={submitting || !newUser.trim() || newPass.length < 6}
            className="ml-auto flex items-center gap-2 rounded-lg bg-accent px-4 py-2 text-sm font-medium text-canvas transition-opacity duration-150 hover:opacity-90 disabled:opacity-40"
          >
            <Plus className="h-4 w-4" strokeWidth={2} />
            {submitting ? t('settings.users.adding') : t('settings.users.add')}
          </button>
        </div>
        {error && <p className="mt-2 text-caption text-danger">{error}</p>}
        </form>
        )}
      </div>
    </Card>
  )
}


// ---------------------------------------------------------------------------
// AdGuard Home: GL.iNet on-router o estándar remoto (kv servidor)
// ---------------------------------------------------------------------------

function AdGuardManager({ reduce, onSaved }: { reduce: boolean; onSaved: () => void }) {
  const { t } = useTranslation()
  const { routers } = useNetPulse()
  const gwIp = routers.find((r) => r.roleBadge === 'Principal')?.ip ?? routers[0]?.ip ?? ''
  const [mode, setMode] = useState<'glinet' | 'standard'>('glinet')
  const [scheme, setScheme] = useState<'http' | 'https'>('http')
  const [host, setHost] = useState('')
  const [port, setPort] = useState<string>('3000')
  const [user, setUser] = useState('root')
  const [password, setPassword] = useState('')
  const [insecure, setInsecure] = useState(false)
  const [passSet, setPassSet] = useState(false)
  const [editing, setEditing] = useState(false)
  const [saving, setSaving] = useState(false)
  const [disabling, setDisabling] = useState(false)
  const [detecting, setDetecting] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [detectNote, setDetectNote] = useState<string | null>(null)
  // Sin vista hasta que llega la config real: en diálogo, renderizar antes
  // mostraba el form con valores por defecto como si fuera la config.
  const [loaded, setLoaded] = useState(false)
  const [editSnapshot, setEditSnapshot] = useState<{
    mode: 'glinet' | 'standard'
    scheme: 'http' | 'https'
    host: string
    port: string
    user: string
    insecure: boolean
  } | null>(null)

  useEffect(() => {
    let disposed = false
    void (async () => {
      try {
        const res = await fetch('/api/config/adguard')
        if (!res.ok) return
        const json = (await res.json()) as {
          mode: 'glinet' | 'standard'
          scheme?: 'http' | 'https'
          host: string
          port: number
          user: string
          passSet: boolean
          insecure?: boolean
        }
        if (disposed) return
        setMode(json.mode || 'glinet')
        setScheme(json.scheme === 'https' ? 'https' : 'http')
        setHost(json.host || (json.mode === 'glinet' ? gwIp : ''))
        setPort(json.port ? String(json.port) : '3000')
        setUser(json.user || 'root')
        setPassSet(json.passSet)
        setInsecure(json.insecure === true)
      } catch {
        if (!disposed && gwIp) setHost((h) => h || gwIp)
      } finally {
        if (!disposed) setLoaded(true)
      }
    })()
    return () => {
      disposed = true
    }
  }, [gwIp])

  const displayHost = mode === 'glinet' ? host : `${scheme}://${host}:${port}`

  // Detectar (#964): POST /api/config/adguard/detect sondea la presencia de
  // AdGuard Home (gateway primero, luego flota) y pre-rellena mode/host/port.
  // La password la confirma el usuario después (el detect no toca credenciales).
  // OJO: el nombre NO puede empezar por "use" (eslint rules-of-hooks lo
  // tomaría por un hook).
  const applyDetected = async () => {
    if (detecting) return
    setDetecting(true)
    setError(null)
    setDetectNote(null)
    try {
      const res = await fetch('/api/config/adguard/detect', { method: 'POST' })
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      const json = (await res.json()) as {
        found: boolean
        mode?: 'glinet' | 'standard'
        host?: string
        port?: number
        source?: string
      }
      if (!json.found || !json.host) {
        setDetectNote(t('settings.adguard.detectNotFound'))
        return
      }
      setMode(json.mode === 'standard' ? 'standard' : 'glinet')
      setScheme('http')
      setInsecure(false)
      setHost(json.host)
      setPort(String(json.port || 3000))
      setEditing(true)
      setDetectNote(t('settings.adguard.detectFound', { host: json.host }))
    } catch {
      setError(t('settings.adguard.errorGeneric'))
    } finally {
      setDetecting(false)
    }
  }

  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!host.trim() || saving) return
    const portNum = parseInt(port, 10)
    if (mode === 'standard' && (Number.isNaN(portNum) || portNum < 1 || portNum > 65535)) {
      setError(t('settings.adguard.errorGeneric'))
      return
    }
    setSaving(true)
    setError(null)
    try {
      const payload: Record<string, unknown> = {
        mode,
        host: host.trim(),
        user: user.trim() || 'root',
        password: password || undefined,
      }
      if (mode === 'standard') {
        payload.port = portNum
        payload.scheme = scheme
        payload.insecure = insecure
      }
      const res = await fetch('/api/config/adguard', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      })
      if (!res.ok && res.status !== 204) throw new Error(`HTTP ${res.status}`)
      setPassSet(true)
      setPassword('')
      setEditSnapshot(null)
      setEditing(false)
      onSaved()
    } catch {
      setError(t('settings.adguard.errorGeneric'))
    } finally {
      setSaving(false)
    }
  }

  // DELETE /api/config/adguard: desactiva AdGuard (borra la config) para que
  // deje de sondearse y de penalizar la salud (#813).
  const disable = async () => {
    if (disabling) return
    setDisabling(true)
    setError(null)
    try {
      const res = await fetch('/api/config/adguard', { method: 'DELETE' })
      if (!res.ok && res.status !== 204) throw new Error(`HTTP ${res.status}`)
      setPassSet(false)
      setPassword('')
      setHost('')
      setScheme('http')
      setInsecure(false)
      setEditSnapshot(null)
      setEditing(false)
      onSaved()
    } catch {
      setError(t('settings.adguard.errorGeneric'))
    } finally {
      setDisabling(false)
    }
  }

  // SPEC-65 D65-7c: configurado y sin editar → vista compacta (icono + host +
  // chip ok + Editar). Sin configurar → form directo como antes.
  if (!loaded) {
    return (
      <Card title={t('settings.adguard.title')} caption={t('settings.adguard.caption')} index={5} reduce={reduce}>
        <p className="py-3 text-caption text-text-muted">{t('common.loading')}</p>
      </Card>
    )
  }
  if (passSet && !editing) {
    return (
      <Card title={t('settings.adguard.title')} caption={t('settings.adguard.caption')} index={5} reduce={reduce} headerSlot={<InfoTip text={t('settings.adguard.hint')} />}>
        <div className="flex items-center gap-3 rounded-xl border border-border bg-elevated px-3.5 py-2.5">
          <ShieldCheck className="h-4 w-4 shrink-0 text-text-muted" strokeWidth={1.75} />
          <span className="min-w-0 flex-1 truncate font-mono text-sm font-medium text-text-primary">{displayHost}</span>
          <span className="flex shrink-0 items-center gap-1.5 rounded-full bg-ok/10 px-2.5 py-1 text-[10px] font-semibold uppercase tracking-wider text-ok">
            {t('settings.adguard.configured')}
          </span>
          <button
            type="button"
            onClick={() => {
              setEditSnapshot({ mode, scheme, host, port, user, insecure })
              setEditing(true)
            }}
            aria-label={t('settings.adguard.edit')}
            title={t('settings.adguard.edit')}
            className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border text-text-muted transition-colors duration-150 hover:border-accent/40 hover:text-accent"
          >
            <Pencil className="h-4 w-4" strokeWidth={1.75} />
          </button>
          <button
            type="button"
            onClick={() => void disable()}
            disabled={disabling}
            aria-label={t('settings.adguard.disable')}
            title={t('settings.adguard.disable')}
            className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-danger/30 text-danger transition-colors duration-150 hover:border-danger/60 hover:bg-danger/10 disabled:opacity-40"
          >
            <Power className="h-4 w-4" strokeWidth={1.75} />
          </button>
        </div>
        {error && <p className="mt-2 text-caption text-danger">{error}</p>}
      </Card>
    )
  }

  return (
    <Card title={t('settings.adguard.title')} caption={t('settings.adguard.caption')} index={5} reduce={reduce} headerSlot={<InfoTip text={t('settings.adguard.hint')} />}>
      <form onSubmit={(e) => void save(e)}>
        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-4">
          <select
            value={mode}
            onChange={(e) => setMode(e.target.value as 'glinet' | 'standard')}
            aria-label={t('settings.adguard.mode')}
            className="rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary focus:border-accent focus:outline-none"
          >
            <option value="glinet">{t('settings.adguard.modeGlinet')}</option>
            <option value="standard">{t('settings.adguard.modeStandard')}</option>
          </select>
          {mode === 'standard' && (
            <select
              value={scheme}
              onChange={(e) => {
                const next = e.target.value as 'http' | 'https'
                setScheme(next)
                if (next === 'http') setInsecure(false)
              }}
              aria-label={t('settings.adguard.scheme')}
              className="rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary focus:border-accent focus:outline-none"
            >
              <option value="http">HTTP</option>
              <option value="https">HTTPS</option>
            </select>
          )}
          <input
            type="text"
            required
            value={host}
            onChange={(e) => setHost(e.target.value)}
            placeholder={mode === 'glinet' ? t('settings.adguard.hostGlinet') : t('settings.adguard.hostStandard')}
            aria-label={t('settings.adguard.host')}
            className="rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
          />
          {mode === 'standard' && (
            <input
              type="text"
              min={1}
              max={65535}
              required
              value={port}
              onChange={(e) => setPort(e.target.value)}
              placeholder={t('settings.adguard.port')}
              aria-label={t('settings.adguard.port')}
              className="rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
            />
          )}
          <input
            type="text"
            value={user}
            onChange={(e) => setUser(e.target.value)}
            placeholder={mode === 'glinet' ? t('settings.adguard.userGlinet') : t('settings.adguard.userStandard')}
            aria-label={t('settings.adguard.user')}
            className="rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
          />
          <input
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            placeholder={passSet ? t('settings.adguard.passKeep') : t('settings.adguard.pass')}
            aria-label={t('settings.adguard.pass')}
            autoComplete="new-password"
            className="rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
          />
        </div>
        {mode === 'standard' && scheme === 'https' && (
          <label className="mt-3 flex cursor-pointer items-start gap-2.5 rounded-lg border border-border bg-elevated px-3 py-2.5 text-sm text-text-secondary">
            <Switch
              checked={insecure}
              onCheckedChange={setInsecure}
              aria-label={t('settings.adguard.insecure')}
              className="mt-0.5"
            />
            <span>
              <span className="block font-medium text-text-primary">{t('settings.adguard.insecure')}</span>
              <span className="mt-0.5 block text-caption text-text-muted">{t('settings.adguard.insecureHint')}</span>
            </span>
          </label>
        )}
        <div className="mt-2.5 flex flex-wrap items-center gap-3">
          <span className={cn('flex items-center gap-1.5 rounded-full px-2.5 py-1 text-[10px] font-semibold uppercase tracking-wider', passSet ? 'bg-ok/10 text-ok' : 'bg-warn/10 text-warn')}>
            {passSet ? t('settings.adguard.configured') : t('settings.adguard.notConfigured')}
          </span>
          <button
            type="button"
            onClick={() => void applyDetected()}
            disabled={detecting || saving}
            className="flex items-center gap-2 rounded-lg border border-border px-3 py-2 text-sm font-medium text-text-secondary transition-colors duration-150 hover:border-accent/40 hover:text-accent disabled:opacity-40"
          >
            {detecting ? <Loader2 className="h-4 w-4 animate-spin" strokeWidth={1.75} /> : <Radar className="h-4 w-4" strokeWidth={1.75} />}
            {detecting ? t('settings.adguard.detecting') : t('settings.adguard.detect')}
          </button>
          <button
            type="submit"
            disabled={saving || !host.trim() || (mode === 'standard' && (!port || Number.isNaN(parseInt(port, 10)))) || (!passSet && !password)}
            className="ml-auto flex items-center gap-2 rounded-lg bg-accent px-4 py-2 text-sm font-medium text-canvas transition-opacity duration-150 hover:opacity-90 disabled:opacity-40"
          >
            {saving ? t('settings.adguard.saving') : t('settings.adguard.save')}
          </button>
          {passSet && editing && (
            <button
              type="button"
              onClick={() => {
                if (editSnapshot) {
                  setMode(editSnapshot.mode)
                  setScheme(editSnapshot.scheme)
                  setHost(editSnapshot.host)
                  setPort(editSnapshot.port)
                  setUser(editSnapshot.user)
                  setInsecure(editSnapshot.insecure)
                }
                setEditSnapshot(null)
                setEditing(false)
                setPassword('')
                setError(null)
              }}
              className="rounded-lg border border-border px-3 py-2 text-sm font-medium text-text-secondary transition-colors duration-150 hover:text-text-primary"
            >
              {t('settings.users.cancel')}
            </button>
          )}
        </div>
        {error && <p className="mt-2 text-caption text-danger">{error}</p>}
        {detectNote && <p className="mt-2 text-caption text-text-muted">{detectNote}</p>}
      </form>
    </Card>
  )
}

// Proxmox VE (#561/#764): inventario read-only para sellar hypervisor/ct en
// Dispositivos. Multi-instancia: varios clusters o nodos sueltos, cada uno
// con su URL + token de solo lectura (el secret nunca vuelve del servidor).
interface PveInstanceCfg {
  id: string
  name: string
  url: string
  tokenId: string
  secret?: string
  caPem?: string
  fingerprintSha256?: string
  insecure?: boolean
}

function ProxmoxManager({ reduce, onSaved }: { reduce: boolean; onSaved: () => void }) {
  const { t } = useTranslation()
  const [instances, setInstances] = useState<PveInstanceCfg[]>([])
  const [editing, setEditing] = useState<PveInstanceCfg | null>(null)
  const [isNew, setIsNew] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)
  /** resultado del último test: mensaje + si el token está ciego */
  const [tested, setTested] = useState<{ msg: string; limited: boolean } | null>(null)
  const [detecting, setDetecting] = useState(false)
  const [detectNote, setDetectNote] = useState<string | null>(null)

  const load = async () => {
    try {
      const res = await fetch('/api/config/proxmox')
      if (!res.ok) return
      const json = (await res.json()) as { instances?: PveInstanceCfg[] }
      setInstances(json.instances ?? [])
    } catch {
      // sin servidor → no-op
    }
  }

  useEffect(() => {
    void load()
  }, [])

  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!editing || saving) return
    // #1057: el PUT hace upsert por id y un id vacío se coerciona a
    // "default" en el server (legado): sin esta guarda, añadir una segunda
    // instancia dejando el id vacío (o duplicado) pisa la primera.
    if (isNew) {
      const newId = editing.id.trim()
      if (newId === '') {
        setError(t('settings.proxmox.idRequired'))
        return
      }
      if (instances.some((i) => i.id === newId)) {
        setError(t('settings.proxmox.idDuplicate'))
        return
      }
    }
    setSaving(true)
    setError(null)
    try {
      const body: Record<string, unknown> = {
        id: editing.id.trim(),
        name: editing.name.trim(),
        url: editing.url.trim(),
        tokenId: editing.tokenId.trim(),
        caPem: editing.caPem?.trim() ?? '',
        fingerprintSha256: editing.fingerprintSha256?.trim() ?? '',
        insecure: editing.insecure === true,
      }
      if (editing.secret) body.secret = editing.secret
      const res = await fetch('/api/config/proxmox', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      })
      if (!res.ok && res.status !== 204) {
        const b = (await res.json().catch(() => ({}))) as { message?: string }
        throw new Error(b.message ?? `HTTP ${res.status}`)
      }
      setEditing(null)
      await load()
      onSaved()
    } catch (err) {
      setError(String(err).replace(/^Error:\s*/, '') || t('settings.proxmox.errorGeneric'))
    } finally {
      setSaving(false)
    }
  }

  /**
   * Probar la conexión. Guardar no daba señal alguna: un token sin permisos
   * autentica igual y Proxmox devuelve listas vacías con 200, así que la
   * integración se quedaba muda sin decir por qué.
   */
  const test = async (inst: PveInstanceCfg) => {
    if (saving) return
    setSaving(true)
    setError(null)
    setTested(null)
    try {
      const body: Record<string, unknown> = {
        id: inst.id.trim(), url: inst.url.trim(), tokenId: inst.tokenId.trim(),
        caPem: inst.caPem?.trim() ?? '',
        fingerprintSha256: inst.fingerprintSha256?.trim() ?? '',
        insecure: inst.insecure === true,
      }
      if (inst.secret) body.secret = inst.secret
      const res = await fetch('/api/config/proxmox/test', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      })
      const j = (await res.json().catch(() => ({}))) as {
        ok?: boolean; version?: string; nodes?: number; vms?: number; cts?: number
        limited?: boolean; error?: string; message?: string
      }
      if (!res.ok) throw new Error(j.message ?? `HTTP ${res.status}`)
      if (!j.ok) throw new Error(j.error ?? t('settings.proxmox.errorGeneric'))
      setTested({
        msg: t('settings.proxmox.testOk', {
          version: j.version ?? '—', nodes: j.nodes ?? 0, vms: j.vms ?? 0, cts: j.cts ?? 0,
        }),
        limited: j.limited === true,
      })
    } catch (err) {
      setError(String(err).replace(/^Error:\s*/, '') || t('settings.proxmox.errorGeneric'))
    } finally {
      setSaving(false)
    }
  }

  const remove = async (id: string) => {
    if (saving) return
    setSaving(true)
    setError(null)
    try {
      const res = await fetch(`/api/config/proxmox/${encodeURIComponent(id)}`, { method: 'DELETE' })
      if (!res.ok && res.status !== 204) throw new Error(`HTTP ${res.status}`)
      await load()
      onSaved()
    } catch {
      setError(t('settings.proxmox.errorGeneric'))
    } finally {
      setSaving(false)
    }
  }

  const empty = {
    id: '', name: '', url: '', tokenId: '', secret: '',
    caPem: '', fingerprintSha256: '', insecure: false,
  }

  // Detectar (#967): POST /api/config/proxmox/detect barre la /24 de los
  // hosts de la flota en dos fases (TCP :8006 masivo + confirmación TLS en
  // serie) y devuelve los PVE confirmados. Decisión multi-host: se pre-
  // rellena el formulario de nueva instancia con el PRIMER host y la nota
  // lista todos los encontrados, para cambiar la URL a mano si es otro.
  // OJO: el nombre NO puede empezar por "use" (eslint rules-of-hooks).
  const applyDetected = async () => {
    if (detecting) return
    setDetecting(true)
    setError(null)
    setDetectNote(null)
    try {
      const res = await fetch('/api/config/proxmox/detect', { method: 'POST' })
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      const json = (await res.json()) as { found: boolean; hosts?: string[] }
      const hosts = json.hosts ?? []
      if (!json.found || hosts.length === 0) {
        setDetectNote(t('settings.proxmox.detectNotFound'))
        return
      }
      setIsNew(true)
      setEditing({ ...empty, url: `https://${hosts[0]}:8006` })
      setDetectNote(
        hosts.length > 1
          ? t('settings.proxmox.detectFoundMany', { hosts: hosts.join(', ') })
          : t('settings.proxmox.detectFound', { host: hosts[0] }),
      )
    } catch {
      setError(t('settings.proxmox.errorGeneric'))
    } finally {
      setDetecting(false)
    }
  }

  return (
    <Card title={t('settings.proxmox.title')} caption={t('settings.proxmox.caption')} index={5} reduce={reduce} headerSlot={<InfoTip text={t('settings.proxmox.hintShort')} />}>
      <div className="space-y-2.5">
        {instances.map((inst) => (
          <div key={inst.id} className="flex items-center gap-3 rounded-xl border border-border bg-elevated px-3.5 py-2.5">
            <Server className="h-4 w-4 shrink-0 text-text-muted" strokeWidth={1.75} />
            <div className="min-w-0 flex-1">
              <p className="truncate text-sm font-medium text-text-primary">
                {inst.name || inst.id}
                <span className="ml-1.5 font-mono text-xs text-text-muted">({inst.id})</span>
              </p>
              <p className="truncate font-mono text-xs text-text-secondary">{inst.url}</p>
            </div>
            <span className="flex shrink-0 items-center gap-1.5 rounded-full bg-ok/10 px-2.5 py-1 text-[10px] font-semibold uppercase tracking-wider text-ok">
              {t('settings.proxmox.configured')}
            </span>
            <button
              type="button"
              onClick={() => {
                setIsNew(false)
                setEditing({ ...inst, secret: '' })
                setError(null)
                setDetectNote(null)
              }}
              aria-label={t('settings.proxmox.edit')}
              title={t('settings.proxmox.edit')}
              className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border text-text-muted transition-colors duration-150 hover:border-accent/40 hover:text-accent"
            >
              <Pencil className="h-4 w-4" strokeWidth={1.75} />
            </button>
            <button
              type="button"
              onClick={() => void remove(inst.id)}
              aria-label={t('settings.proxmox.delete')}
              title={t('settings.proxmox.delete')}
              className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-danger/30 text-danger transition-colors duration-150 hover:border-danger/60 disabled:opacity-40"
              disabled={saving}
            >
              <Trash2 className="h-4 w-4" strokeWidth={1.75} />
            </button>
          </div>
        ))}

        {editing ? (
          <form onSubmit={(e) => void save(e)} className="space-y-2.5 rounded-xl border border-border bg-canvas p-3">
            <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
              <input
                type="text"
                value={editing.name}
                onChange={(e) => setEditing({ ...editing, name: e.target.value })}
                placeholder={t('settings.proxmox.instanceName')}
                aria-label={t('settings.proxmox.instanceName')}
                className="rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
              />
              <input
                type="text"
                value={isNew ? editing.id : editing.id}
                disabled={!isNew}
                onChange={(e) => setEditing({ ...editing, id: e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, '') })}
                placeholder="casa"
                aria-label={t('settings.proxmox.instanceId')}
                className="rounded-lg border border-border bg-elevated px-3 py-2 font-mono text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none disabled:opacity-60"
              />
            </div>
            <input
              type="text"
              value={editing.url}
              onChange={(e) => setEditing({ ...editing, url: e.target.value })}
              placeholder="https://192.168.1.100:8006"
              aria-label={t('settings.proxmox.url')}
              className="w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
            />
            <textarea
              value={editing.caPem ?? ''}
              onChange={(e) => setEditing({ ...editing, caPem: e.target.value })}
              placeholder={t('settings.proxmox.caPemPlaceholder')}
              aria-label={t('settings.proxmox.caPem')}
              rows={3}
              className="w-full resize-y rounded-lg border border-border bg-elevated px-3 py-2 font-mono text-xs text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
            />
            <input
              type="text"
              value={editing.fingerprintSha256 ?? ''}
              onChange={(e) => setEditing({ ...editing, fingerprintSha256: e.target.value })}
              placeholder={t('settings.proxmox.fingerprintPlaceholder')}
              aria-label={t('settings.proxmox.fingerprint')}
              className="w-full rounded-lg border border-border bg-elevated px-3 py-2 font-mono text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
            />
            <label className="flex items-start gap-2 text-caption text-text-secondary">
              <input
                type="checkbox"
                checked={editing.insecure === true}
                onChange={(e) => setEditing({ ...editing, insecure: e.target.checked })}
                className="mt-0.5 h-4 w-4"
              />
              <span>{t('settings.proxmox.insecure')}</span>
            </label>
            {editing.insecure === true && (
              <p className="text-caption leading-relaxed text-warn">{t('settings.proxmox.insecureHint')}</p>
            )}
            <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
              <input
                type="text"
                value={editing.tokenId}
                onChange={(e) => setEditing({ ...editing, tokenId: e.target.value })}
                placeholder="root@pam!netpulse"
                aria-label={t('settings.proxmox.tokenId')}
                className="rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
              />
              <input
                type="password"
                value={editing.secret ?? ''}
                onChange={(e) => setEditing({ ...editing, secret: e.target.value })}
                placeholder={!isNew ? t('settings.proxmox.secretKeep') : t('settings.proxmox.secret')}
                aria-label={t('settings.proxmox.secret')}
                autoComplete="new-password"
                className="rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
              />
            </div>
            <div className="flex flex-wrap items-center gap-3">
              <button
                type="submit"
                disabled={saving || !editing.url.trim() || !editing.tokenId.trim() || (isNew && !editing.id.trim())}
                className="ml-auto flex items-center gap-2 rounded-lg bg-accent px-4 py-2 text-sm font-medium text-canvas transition-opacity duration-150 hover:opacity-90 disabled:opacity-40"
              >
                {saving ? t('settings.proxmox.saving') : t('settings.proxmox.save')}
              </button>
              <button
                type="button"
                onClick={() => void test(editing)}
                disabled={saving || !editing.url.trim() || !editing.tokenId.trim()}
                className="rounded-lg border border-border px-3 py-2 text-sm font-medium text-text-secondary transition-colors duration-150 hover:text-text-primary disabled:opacity-40"
              >
                {t('settings.proxmox.test')}
              </button>
              <button
                type="button"
                onClick={() => {
                  setEditing(null)
                  setError(null)
                  setTested(null)
                  setDetectNote(null)
                }}
                className="rounded-lg border border-border px-3 py-2 text-sm font-medium text-text-secondary transition-colors duration-150 hover:text-text-primary"
              >
                {t('settings.users.cancel')}
              </button>
            </div>
            {error && <p className="text-caption text-danger">{error}</p>}
            {tested && (
              <div className="space-y-1">
                <p className="text-caption text-ok">{tested.msg}</p>
                {/* El caso que motiva el test: conecta, pero no ve nada. */}
                {tested.limited && (
                  <p className="text-caption leading-relaxed text-warn">{t('settings.proxmox.testLimited')}</p>
                )}
              </div>
            )}
          </form>
        ) : (
          <div className="flex flex-col gap-2.5 sm:flex-row">
            <button
              type="button"
              onClick={() => {
                setIsNew(true)
                setEditing({ ...empty })
                setError(null)
                setDetectNote(null)
              }}
              disabled={saving || detecting}
              className="flex flex-1 items-center justify-center gap-2 rounded-xl border border-dashed border-border px-3 py-2.5 text-sm font-medium text-text-secondary transition-colors duration-150 hover:border-accent/40 hover:text-accent disabled:opacity-40"
            >
              <Plus className="h-4 w-4" strokeWidth={1.75} />
              {t('settings.proxmox.add')}
            </button>
            <button
              type="button"
              onClick={() => void applyDetected()}
              disabled={detecting || saving}
              className="flex items-center justify-center gap-2 rounded-xl border border-border px-3 py-2.5 text-sm font-medium text-text-secondary transition-colors duration-150 hover:border-accent/40 hover:text-accent disabled:opacity-40"
            >
              {detecting ? <Loader2 className="h-4 w-4 animate-spin" strokeWidth={1.75} /> : <Radar className="h-4 w-4" strokeWidth={1.75} />}
              {detecting ? t('settings.proxmox.detecting') : t('settings.proxmox.detect')}
            </button>
          </div>
        )}
      </div>
      {error && !editing && <p className="mt-2 text-caption text-danger">{error}</p>}
      {detectNote && <p className="mt-2 text-caption text-text-muted">{detectNote}</p>}
    </Card>
  )
}


// ---------------------------------------------------------------------------
// Bloque «Sistema» en Acerca de (SPEC-65 D65-6/7e): GET /api/system/info
// ---------------------------------------------------------------------------

interface SystemInfoData {
  version: string
  goVersion: string
  os: string
  arch: string
  distro: string
  kernel: string
  cpuModel: string
  cpuCores: number
  memTotalMb: number
  uptimeS: number
  demo: boolean
  // Colector sidecar (#2419): no tiene vía de actualización, así que una
  // instalación se queda en el build con el que nació. Hasta ahora nada lo
  // decía; el colector auditado llevaba cuatro meses de retraso.
  collectorPresent?: boolean
  collectorVersion?: string
  collectorStale?: boolean
}

function fmtUptime(s: number): string {
  if (!s || s <= 0) return '—'
  const d = Math.floor(s / 86400)
  const h = Math.floor((s % 86400) / 3600)
  const m = Math.floor((s % 3600) / 60)
  if (d > 0) return `${d}d ${h}h`
  if (h > 0) return `${h}h ${m}m`
  if (m > 0) return `${m}m`
  return `${Math.floor(s)}s`
}

function SystemInfoBlock({ bare = false }: { bare?: boolean }) {
  const { t } = useTranslation()
  const [info, setInfo] = useState<SystemInfoData | null>(null)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    let disposed = false
    void (async () => {
      try {
        const res = await fetch('/api/system/info')
        // La preview estática responde HTML con 200: no es el endpoint
        if (!res.ok || !(res.headers.get('content-type') ?? '').includes('application/json')) {
          throw new Error(`HTTP ${res.status}`)
        }
        const json = (await res.json()) as SystemInfoData
        if (!disposed) setInfo(json)
      } catch {
        if (!disposed) setFailed(true)
      }
    })()
    return () => {
      disposed = true
    }
  }, [])

  // Fetch fallido o servidor en demo: solo App + React + caption (SPEC-65 D65-7e)
  const server = info && !info.demo ? info : null
  const rows: { label: string; value: string }[] = [
    { label: t('settings.about.sysApp'), value: `v${server?.version || pkg.version}` },
    // Solo si hay colector: en una instalación sin sidecar la fila sobra.
    // Un colector que no reporta versión ya es la respuesta (es anterior al
    // cambio que la publica), así que se dice en vez de dejarlo en blanco.
    ...(server?.collectorPresent
      ? [
          {
            label: t('settings.about.sysCollector'),
            value: server.collectorVersion
              ? `v${server.collectorVersion}${server.collectorStale ? ` · ${t('settings.about.sysCollectorStale')}` : ''}`
              : t('settings.about.sysCollectorUnknown'),
          },
        ]
      : []),
    ...(server ? [{ label: t('settings.about.sysGo'), value: server.goVersion || '—' }] : []),
    { label: t('settings.about.sysReact'), value: React.version },
    ...(server
      ? [
          { label: t('settings.about.sysOs'), value: `${server.distro || server.os} ${server.arch}`.trim() || '—' },
          { label: t('settings.about.sysKernel'), value: server.kernel || '—' },
          {
            label: t('settings.about.sysCpu'),
            value: server.cpuModel ? `${server.cpuModel} (${server.cpuCores})` : server.cpuCores > 0 ? `${server.cpuCores}` : '—',
          },
          {
            label: t('settings.about.sysRam'),
            value: server.memTotalMb > 0 ? `${(server.memTotalMb / 1024).toFixed(1)} GiB` : '—',
          },
          { label: t('settings.about.sysUptime'), value: fmtUptime(server.uptimeS) },
        ]
      : []),
  ]

  return (
    <div className={bare ? '' : 'mt-5 border-t border-border pt-4'}>
      <div className="text-caption font-semibold uppercase tracking-[0.06em] text-text-muted">
        {t('settings.about.system')}
      </div>
      {!info && !failed ? (
        <div className="mt-2.5 grid animate-pulse grid-cols-1 gap-x-6 gap-y-2.5 sm:grid-cols-2" aria-hidden="true">
          {Array.from({ length: 4 }).map((_, i) => (
            <div key={i} className="flex items-baseline justify-between gap-3">
              <span className="h-3 w-14 rounded bg-elevated" />
              <span className="h-3 w-24 rounded bg-elevated" />
            </div>
          ))}
        </div>
      ) : (
        <>
          <dl className="mt-2.5 grid grid-cols-1 gap-x-6 gap-y-1.5 sm:grid-cols-2">
            {rows.map((r) => (
              <div key={r.label} className="flex items-baseline justify-between gap-3">
                <dt className="shrink-0 text-caption text-text-muted">{r.label}</dt>
                <dd className="truncate font-mono text-caption text-text-secondary">{r.value}</dd>
              </div>
            ))}
          </dl>
          {!server && <p className="mt-2 text-caption text-text-muted">{t('settings.about.demoNoServer')}</p>}
        </>
      )}
    </div>
  )
}

// Retención de eventos de presencia/roaming (#771): días de conservación de
// device_events y roam_events (0 = conservar siempre). La poda la aplica un
// loop horario en el servidor.
function PresenceRetentionRow() {
  const { t } = useTranslation()
  const { isDemo } = useNetPulse()
  const [days, setDays] = useState<number | null>(null)
  const [busy, setBusy] = useState(false)
  const [savedTick, setSavedTick] = useState(false)

  useEffect(() => {
    if (isDemo) {
      // En demo no hay sesión API: la preferencia vive en localStorage.
      const raw = localStorage.getItem('netpulse.presence.retention')
      setDays(raw ? Number(raw) || 30 : 30)
      return
    }
    let cancelled = false
    fetch('/api/settings/presence')
      .then((r) => (r.ok ? r.json() : null))
      .then((j) => {
        if (!cancelled && j && typeof j.retention_days === 'number') setDays(j.retention_days)
      })
      .catch(() => {})
    return () => {
      cancelled = true
    }
  }, [isDemo])

  if (days === null) return null

  const save = async () => {
    setBusy(true)
    try {
      if (isDemo) {
        localStorage.setItem('netpulse.presence.retention', String(days))
        setSavedTick(true)
        setTimeout(() => setSavedTick(false), 2500)
        return
      }
      const res = await fetch('/api/settings/presence', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ retention_days: days }),
      })
      if (res.ok) {
        setSavedTick(true)
        setTimeout(() => setSavedTick(false), 2500)
      }
    } catch {
      /* sin conexión: se reintenta al volver a abrir Ajustes */
    } finally {
      setBusy(false)
    }
  }

  return (
    <div>
      <div className="flex items-center gap-1.5 text-sm font-medium text-text-primary">
        {t('settings.data.presenceRetention')}
        <InfoTip text={t('settings.data.presenceRetentionNote')} />
      </div>
      <div className="mt-2 flex items-center gap-2">
        <input
          type="number"
          min={0}
          max={365}
          value={days}
          disabled={busy}
          onChange={(e) => setDays(Math.max(0, Math.min(365, Number(e.target.value) || 0)))}
          aria-label={t('settings.data.presenceRetention')}
          className="h-8 w-24 rounded-lg border border-border bg-elevated px-2 font-mono text-sm text-text-primary focus-visible:border-accent/50"
        />
        <span className="text-caption text-text-muted">{t('settings.data.presenceRetentionDays')}</span>
        <button
          type="button"
          disabled={busy}
          onClick={() => void save()}
          className="inline-flex h-8 items-center rounded-lg border border-border bg-elevated px-3 text-xs font-medium text-text-secondary transition-colors hover:bg-hover hover:text-text-primary disabled:opacity-60"
        >
          {savedTick ? '✓' : t('common.save')}
        </button>
      </div>
    </div>
  )
}

// RoamCollectRow (#907): cadencia del collector de eventos hostapd/DAWN
// (logread por router). La retención del histórico se ajusta en la fila de
// arriba (presence.retention_days); esta fila es solo el intervalo de ingesta.
function RoamCollectRow() {
  const { t } = useTranslation()
  const { isDemo } = useNetPulse()
  const [secs, setSecs] = useState<number | null>(null)
  const [busy, setBusy] = useState(false)
  const [savedTick, setSavedTick] = useState(false)

  useEffect(() => {
    if (isDemo) {
      setSecs(60)
      return
    }
    let cancelled = false
    fetch('/api/settings/roaming')
      .then((r) => (r.ok ? r.json() : null))
      .then((j) => {
        if (!cancelled && j && typeof j.collectIntervalSec === 'number') setSecs(j.collectIntervalSec)
      })
      .catch(() => {})
    return () => {
      cancelled = true
    }
  }, [isDemo])

  if (secs === null || isDemo) return null

  const save = async () => {
    setBusy(true)
    try {
      const res = await fetch('/api/settings/roaming', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ collectIntervalSec: secs }),
      })
      if (res.ok) {
        setSavedTick(true)
        setTimeout(() => setSavedTick(false), 2500)
      }
    } catch {
      /* sin conexión: se reintenta al volver a abrir Ajustes */
    } finally {
      setBusy(false)
    }
  }

  return (
    <div>
      <div className="flex items-center gap-1.5 text-sm font-medium text-text-primary">
        {t('settings.data.roamCollect')}
        <InfoTip text={t('settings.data.roamCollectNote')} />
      </div>
      <div className="mt-2 flex items-center gap-2">
        <input
          type="number"
          min={15}
          max={3600}
          value={secs}
          disabled={busy}
          onChange={(e) => setSecs(Math.max(15, Math.min(3600, Number(e.target.value) || 60)))}
          aria-label={t('settings.data.roamCollect')}
          className="h-8 w-24 rounded-lg border border-border bg-elevated px-2 font-mono text-sm text-text-primary focus-visible:border-accent/50"
        />
        <span className="text-caption text-text-muted">{t('settings.data.roamCollectSecs')}</span>
        <button
          type="button"
          disabled={busy}
          onClick={() => void save()}
          className="inline-flex h-8 items-center rounded-lg border border-border bg-elevated px-3 text-xs font-medium text-text-secondary transition-colors hover:bg-hover hover:text-text-primary disabled:opacity-60"
        >
          {savedTick ? '✓' : t('common.save')}
        </button>
      </div>
    </div>
  )
}

// LimitHistoryRow (#975): interruptor maestro «Limitar historial» (ON por
// defecto; OFF = sin poda, retención ilimitada). El icono Settings2 abre un
// Dialog con los dos ajustes finos: retención de presencia (#771) e
// intervalo de ingesta de itinerancia (#907, independiente del límite).
function LimitHistoryRow({ onSaved }: { onSaved: () => void }) {
  const { t } = useTranslation()
  const { isDemo } = useNetPulse()
  const [enabled, setEnabled] = useState<boolean | null>(null)
  const [open, setOpen] = useState(false)

  useEffect(() => {
    if (isDemo) {
      setEnabled(localStorage.getItem('netpulse.history.limit') !== '0')
      return
    }
    let cancelled = false
    fetch('/api/settings/history-limit')
      .then((r) => (r.ok ? r.json() : null))
      .then((j) => {
        if (!cancelled && j && typeof j.enabled === 'boolean') setEnabled(j.enabled)
      })
      .catch(() => {})
    return () => {
      cancelled = true
    }
  }, [isDemo])

  if (enabled === null) return null

  const toggle = (v: boolean) => {
    setEnabled(v)
    onSaved()
    if (isDemo) {
      localStorage.setItem('netpulse.history.limit', v ? '1' : '0')
      return
    }
    void fetch('/api/settings/history-limit', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ enabled: v }),
    }).catch(() => {})
  }

  return (
    <div>
      <SwitchRow
        label={t('settings.data.limitHistory')}
        caption={t('settings.data.limitHistoryCaption')}
        checked={enabled}
        onCheckedChange={toggle}
        trailing={
          <span className="flex items-center gap-1">
            <InfoTip text={t('settings.data.limitHistoryHint')} />
            <button
              type="button"
              onClick={() => setOpen(true)}
              aria-label={t('settings.data.limitHistoryDialog')}
              title={t('settings.data.limitHistoryDialog')}
              className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border text-text-muted transition-colors duration-150 hover:border-accent/40 hover:text-accent"
            >
              <Settings2 className="h-4 w-4" strokeWidth={1.75} />
            </button>
          </span>
        }
      />
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="max-w-lg" aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle>{t('settings.data.limitHistoryDialog')}</DialogTitle>
          </DialogHeader>
          <div className="space-y-5">
            <PresenceRetentionRow />
            <RoamCollectRow />
          </div>
        </DialogContent>
      </Dialog>
    </div>
  )
}

// #1034: retención del log de alertas en días (kv alerts.retentionDays, por
// /api/settings/thresholds). 0 = poda temporal off (la cota de 500 filas
// sigue aplicando). Efecto sin reinicio: la poda horaria y la de arranque le
// releen el kv en cada pasada.
function AlertRetentionRow({ onSaved }: { onSaved: () => void }) {
  const { t } = useTranslation()
  const { isDemo } = useNetPulse()
  const [days, setDays] = useState<number | null>(null)

  useEffect(() => {
    if (isDemo) {
      setDays(30)
      return
    }
    let cancelled = false
    fetch('/api/settings/thresholds')
      .then((r) => (r.ok ? r.json() : null))
      .then((j) => {
        if (!cancelled && j && typeof j.alertRetentionDays === 'number')
          setDays(j.alertRetentionDays)
      })
      .catch(() => {})
    return () => {
      cancelled = true
    }
  }, [isDemo])

  if (days === null) return null

  const save = (raw: number) => {
    if (!Number.isFinite(raw)) return
    const v = Math.max(0, Math.min(365, Math.round(raw)))
    setDays(v)
    onSaved()
    if (isDemo) return
    void fetch('/api/settings/thresholds', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ alertRetentionDays: v }),
    }).catch(() => {})
  }

  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <div className="min-w-0">
        <div className="flex items-center gap-1 text-sm font-medium text-text-primary">
          {t('settings.data.alertRetention')}
          <InfoTip text={t('settings.data.alertRetentionHint')} />
        </div>
        <div className="mt-0.5 text-caption text-text-muted">
          {t('settings.data.alertRetentionCaption')}
        </div>
      </div>
      <input
        type="number"
        min={0}
        max={365}
        value={days}
        onChange={(e) => save(Number(e.target.value))}
        aria-label={t('settings.data.alertRetention')}
        className="w-24 rounded-lg border border-border bg-elevated px-3 py-2 text-right text-sm text-text-primary focus:border-accent focus:outline-none"
      />
    </div>
  )
}

function BackupsPanel() {
  const { t } = useTranslation()
  const [cfg, setCfg] = useState<{ enabled: boolean; frequency_h: number; retention_days: number; last_run: string; time: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const [backupBusy, setBackupBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [okMsg, setOkMsg] = useState<string | null>(null)

  const load = useCallback(async () => {
    try {
      const res = await fetch('/api/settings/backup')
      if (res.ok) setCfg(await res.json())
    } catch { /* ignore */ }
  }, [])

  useEffect(() => { void load() }, [load])

  const save = async (patch: Record<string, unknown>) => {
    setBusy(true)
    setError(null)
    try {
      const res = await fetch('/api/settings/backup', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(patch),
      })
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      setCfg(await res.json())
    } catch {
      setError(t('settings.admin.backup.saveError'))
    } finally {
      setBusy(false)
    }
  }

  const runBackup = async () => {
    setBackupBusy(true)
    setError(null)
    try {
      const res = await fetch('/api/backup/run', { method: 'POST' })
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      setOkMsg(t('settings.admin.backup.done'))
      setTimeout(() => setOkMsg(null), 3000)
      await load()
    } catch {
      setError(t('settings.admin.backup.error'))
    } finally {
      setBackupBusy(false)
    }
  }

  const locale = dateLocale()

  const fmtDate = (iso: string | null) => {
    if (!iso) return '—'
    try {
      return new Date(iso).toLocaleString(locale, {
        day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit',
      })
    } catch { return iso }
  }

  if (!cfg) return <div className="animate-pulse space-y-3"><div className="h-6 w-48 rounded bg-elevated" /><div className="h-6 w-32 rounded bg-elevated" /></div>

  return (
    <div className="w-full space-y-3">
      <div className="flex flex-wrap items-center gap-3">
        <label className="flex items-center gap-2 cursor-pointer">
          <Switch
            checked={cfg.enabled}
            onCheckedChange={() => void save({ enabled: !cfg.enabled })}
            disabled={busy}
          />
          <span className="text-sm text-text-primary">{t('settings.admin.backup.autoBackup')}</span>
        </label>

        <button
          type="button"
          disabled={backupBusy}
          onClick={() => void runBackup()}
          className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-border bg-elevated px-3 text-xs font-medium text-text-secondary transition-colors hover:bg-hover hover:text-text-primary disabled:opacity-60"
        >
          <HardDrive className="h-3.5 w-3.5" strokeWidth={1.75} />
          {backupBusy ? t('settings.admin.backup.running') : t('settings.admin.backup.runNow')}
        </button>

        <a
          href="/api/backup/download"
          className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-border bg-elevated px-3 text-xs font-medium text-text-secondary transition-colors hover:bg-hover hover:text-text-primary"
        >
          <Download className="h-3.5 w-3.5" strokeWidth={1.75} />
          {t('settings.admin.backup.export')}
        </a>
      </div>

      {cfg.enabled && (
        <div className="flex flex-wrap items-center gap-3">
          <label className="flex items-center gap-2 text-caption text-text-muted">
            <span>{t('settings.admin.backup.frequency')}</span>
            <select
              value={cfg.frequency_h}
              disabled={busy}
              onChange={(e) => void save({ frequency_h: parseInt(e.target.value, 10) })}
              className="rounded-lg border border-border bg-elevated px-2 py-1 text-xs text-text-primary"
            >
              {[1, 6, 12, 24, 48, 72].map((h) => (
                <option key={h} value={h}>{h}h</option>
              ))}
            </select>
          </label>
          <label className="flex items-center gap-2 text-caption text-text-muted">
            <span>{t('settings.admin.backup.retention')}</span>
            <select
              value={cfg.retention_days}
              disabled={busy}
              onChange={(e) => void save({ retention_days: parseInt(e.target.value, 10) })}
              className="rounded-lg border border-border bg-elevated px-2 py-1 text-xs text-text-primary"
            >
              {[1, 3, 7, 14, 30].map((d) => (
                <option key={d} value={d}>{d} {t('settings.admin.backup.days')}</option>
              ))}
            </select>
          </label>
          <label className="flex items-center gap-2 text-caption text-text-muted">
            <span>{t('settings.admin.backup.time')}</span>
            <input
              type="time"
              value={cfg.time || ''}
              disabled={busy}
              onChange={(e) => void save({ time: e.target.value })}
              className="rounded-lg border border-border bg-elevated px-2 py-1 text-xs text-text-primary"
            />
            <span className="hidden text-[11px] text-text-muted sm:inline">{t('settings.admin.backup.timeHint')}</span>
          </label>
        </div>
      )}

      <p className="text-caption text-text-muted">
        {cfg.last_run
          ? t('settings.admin.backup.lastRun', { date: fmtDate(cfg.last_run) })
          : t('settings.admin.backup.noBackups')}
      </p>
      <p className="text-caption text-text-muted">{t('settings.admin.backup.scope')}</p>

      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {okMsg && <p role="status" className="text-xs text-ok">{okMsg}</p>}
    </div>
  )
}

// ---------------------------------------------------------------------------
// Velocidad WAN contratada (issue #151) — declarada por el admin en kv y
// persistida vía GET/PUT /api/settings/wanspeed. Se muestra como sub-sección
// de la tarjeta «Datos y umbrales» (mismo ámbito: métricas WAN).
// ---------------------------------------------------------------------------

function WanSpeedCard({ onSaved, disabled = false }: { onSaved: () => void; disabled?: boolean }) {
  const { t } = useTranslation()
  const { refresh: refreshOverview } = useNetPulse()
  const [down, setDown] = useState('')
  const [up, setUp] = useState('')
  const [busy, setBusy] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [saved, setSaved] = useState(false)
  const loaded = useRef(false)

  // ——— Test manual real (issue #627 / #511): POST /api/speedtest/run y poll
  // de /api/speedtest/status. La API solo expone running/last (no la fase
  // concreta), así que la barra de fases es una progresión estimada local.
  const [testing, setTesting] = useState(false)
  const [testDone, setTestDone] = useState(false)
  const [testError, setTestError] = useState<string | null>(null)
  const [testProgress, setTestProgress] = useState(0)
  const pollTimer = useRef<number | undefined>(undefined)
  const progTimer = useRef<number | undefined>(undefined)
  const testStarted = useRef(0)
  const testPhase = testProgress < 8 ? 0 : testProgress < 55 ? 1 : 2

  const stopTestTimers = () => {
    window.clearInterval(pollTimer.current)
    window.clearInterval(progTimer.current)
    pollTimer.current = undefined
    progTimer.current = undefined
  }

  const runTest = async () => {
    if (testing || disabled) return
    setTesting(true)
    setTestDone(false)
    setTestError(null)
    setTestProgress(0)
    testStarted.current = Date.now()
    try {
      const res = await fetch('/api/speedtest/run', { method: 'POST' })
      if (res.status === 503) {
        setTesting(false)
        setTestError(t('settings.speedtest.unavailable'))
        return
      }
      if (!res.ok && res.status !== 409) {
        setTesting(false)
        setTestError(t('settings.wanSpeed.testFailed'))
        return
      }
    } catch {
      setTesting(false)
      setTestError(t('settings.wanSpeed.testFailed'))
      return
    }

    // Progresión visual (~30 s de estimación) mientras el poll confirma running.
    progTimer.current = window.setInterval(() => {
      setTestProgress((p) => Math.min(100, Math.max(p, ((Date.now() - testStarted.current) / 30000) * 100)))
    }, 300)

    const poll = async () => {
      try {
        const r = await fetch('/api/speedtest/status')
        if (!r.ok) return
        const st = (await r.json()) as {
          running: boolean
          lastError?: string
          last?: { downMbps?: number; upMbps?: number } | null
        }
        if (st.running) return
        // Terminó: aplicar el último resultado real a los campos (sin guardar).
        stopTestTimers()
        setTestProgress(100)
        if (st.last && typeof st.last.downMbps === 'number' && typeof st.last.upMbps === 'number') {
          setDown(String(Math.round(st.last.downMbps)))
          setUp(String(Math.round(st.last.upMbps)))
          setTestDone(true)
          window.setTimeout(() => setTestDone(false), 4000)
        } else {
          setTestError(st.lastError || t('settings.wanSpeed.testFailed'))
        }
        setTesting(false)
      } catch {
        /* el siguiente poll reintentará */
      }
    }
    pollTimer.current = window.setInterval(() => void poll(), 1500)
  }

  // Limpieza al desmontar.
  useEffect(() => stopTestTimers, [])

  // Carga el valor persistido una sola vez al montar (no se pisa al guardar).
  useEffect(() => {
    let alive = true
    void fetch('/api/settings/wanspeed')
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (!alive || !d || loaded.current) return
        loaded.current = true
        if (typeof d.downMbps === 'number') setDown(String(d.downMbps))
        if (typeof d.upMbps === 'number') setUp(String(d.upMbps))
      })
      .catch(() => undefined)
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [])

  const invalid = (v: string) => {
    const n = Number(v)
    return !Number.isFinite(n) || n <= 0 || n > 100000
  }

  const save = useCallback(async () => {
    if (invalid(down) || invalid(up)) {
      setError(t('settings.wanSpeed.invalid'))
      return
    }
    setError(null)
    setBusy(true)
    try {
      const res = await fetch('/api/settings/wanspeed', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ downMbps: Number(down), upMbps: Number(up) }),
      })
      if (!res.ok) {
        setError(t('settings.wanSpeed.saveError'))
        return
      }
      loaded.current = true
      setSaved(true)
      window.setTimeout(() => setSaved(false), 2000)
      refreshOverview() // la capacidad contratada del gráfico WAN se actualiza en vivo
      onSaved()
    } finally {
      setBusy(false)
    }
  }, [down, up, onSaved, refreshOverview, t])

  const phaseLabel =
    testPhase === 0
      ? t('settings.wanSpeed.phaseServer')
      : testPhase === 1
        ? t('settings.wanSpeed.phaseDown')
        : t('settings.wanSpeed.phaseUp')

  return (
    <div className="space-y-3">
      <div>
        <div className="flex items-center gap-1 text-sm font-medium text-text-primary">
          {t('settings.wanSpeed.title')}
          <InfoTip text={t('settings.wanSpeed.hint')} />
        </div>
        <div className="text-caption text-text-muted">{t('settings.wanSpeed.caption')}</div>
      </div>

      {/* Descarga + Subida + test de velocidad en la MISMA fila */}
      <div className="grid grid-cols-1 items-end gap-3 sm:grid-cols-2 lg:grid-cols-[1fr_1fr_auto]">
        <label className="block">
          <span className="text-label uppercase text-text-muted">{t('settings.wanSpeed.down')}</span>
          <input
            type="text"
            inputMode="decimal"
            value={down}
            onChange={(e) => setDown(e.target.value)}
            disabled={disabled || loading}
            aria-label={t('settings.wanSpeed.down')}
            className="mt-1 h-9 w-full rounded-lg border border-border bg-elevated px-3 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
          />
        </label>
        <label className="block">
          <span className="text-label uppercase text-text-muted">{t('settings.wanSpeed.up')}</span>
          <input
            type="text"
            inputMode="decimal"
            value={up}
            onChange={(e) => setUp(e.target.value)}
            disabled={disabled || loading}
            aria-label={t('settings.wanSpeed.up')}
            className="mt-1 h-9 w-full rounded-lg border border-border bg-elevated px-3 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
          />
        </label>
        {!disabled && (
          <div className="lg:justify-self-end">
            {testing ? (
              <button
                type="button"
                disabled
                className="inline-flex h-9 shrink-0 cursor-not-allowed items-center gap-1.5 rounded-xl border border-accent/40 bg-accent-soft px-3 text-[13px] font-medium text-accent opacity-70"
              >
                <Loader2 className="h-4 w-4 animate-spin" strokeWidth={1.75} />
                {phaseLabel}…
              </button>
            ) : (
              <button
                type="button"
                onClick={() => void runTest()}
                disabled={disabled || busy || loading}
                className="inline-flex h-9 shrink-0 cursor-pointer items-center gap-1.5 rounded-xl border border-border bg-elevated px-3 text-[13px] font-medium text-text-primary transition-colors hover:border-accent/40 hover:text-accent disabled:cursor-not-allowed disabled:opacity-60"
              >
                <Gauge className="h-4 w-4" strokeWidth={1.75} />
                {t('settings.wanSpeed.runTest')}
              </button>
            )}
          </div>
        )}
      </div>

      {/* Barra de fases cuando corre el test */}
      {!disabled && testing && (
        <div className="space-y-2.5 rounded-xl border border-border bg-elevated/60 p-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="flex items-center gap-2 text-caption font-medium text-accent">
              <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden />
              {phaseLabel}…
            </span>
            <span className="font-mono text-[10px] text-text-muted">{Math.round(testProgress)} %</span>
          </div>
          {/* Barra de progreso de fases */}
          <div className="flex items-center gap-1.5">
            {[t('settings.wanSpeed.phaseServer'), t('settings.wanSpeed.phaseDown'), t('settings.wanSpeed.phaseUp')].map(
              (label, i) => {
                const active = i === testPhase
                const done = i < testPhase || testProgress >= 100
                return (
                  <span
                    key={label}
                    className={cn(
                      'h-1.5 flex-1 rounded-full transition-colors duration-300',
                      done || active ? 'bg-accent' : 'bg-border-strong',
                    )}
                  />
                )
              },
            )}
          </div>
          <div className="h-1 w-full overflow-hidden rounded-full bg-border/60">
            <div
              className="h-full rounded-full bg-accent/70 transition-[width] duration-300 ease-linear"
              style={{ width: `${testProgress}%` }}
            />
          </div>
          <p className="text-caption text-text-muted">{t('settings.wanSpeed.testHint')}</p>
        </div>
      )}

      <div className="flex flex-wrap items-center gap-3">
        <button
          type="button"
          onClick={() => void save()}
          disabled={disabled || busy || loading || testing}
          className="inline-flex h-9 shrink-0 cursor-pointer items-center gap-1.5 rounded-xl bg-accent px-3 text-[13px] font-semibold text-canvas transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50"
        >
          {busy ? t('settings.wanSpeed.saving') : t('settings.wanSpeed.save')}
        </button>
        {saved && (
          <span role="status" className="text-caption text-ok">
            {t('settings.wanSpeed.saved')}
          </span>
        )}
        {testDone && (
          <span role="status" className="text-caption text-ok">
            {t('settings.wanSpeed.testApplied', { down, up })}
          </span>
        )}
        {testError && (
          <span role="alert" className="text-caption text-danger">
            {testError}
          </span>
        )}
        {error && (
          <span role="alert" className="text-caption text-danger">
            {error}
          </span>
        )}
      </div>
    </div>
  )
}

// ---------------------------------------------------------------------------
// Identidad de la conexión WAN (issue #2371): nombre del ISP y tipo de
// conexión declarados por el admin. Sub-sección de "Datos y umbrales" junto a
// la velocidad contratada: es la misma declaración manual, sin auto-detección.
// ---------------------------------------------------------------------------

const WAN_CONNECTION_TYPES = ['fiber', 'cable', 'dsl', 'cellular', 'satellite', 'fixed-wireless', 'other'] as const

function WanIdentityCard({ onSaved, disabled = false }: { onSaved: () => void; disabled?: boolean }) {
  const { t } = useTranslation()
  const [isp, setIsp] = useState('')
  const [connType, setConnType] = useState('')
  const [busy, setBusy] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [saved, setSaved] = useState(false)
  const loaded = useRef(false)

  // Carga el valor persistido una sola vez al montar.
  useEffect(() => {
    let alive = true
    void fetch('/api/settings/wan')
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (!alive || !d || loaded.current) return
        loaded.current = true
        if (typeof d.isp === 'string') setIsp(d.isp)
        if (typeof d.connectionType === 'string') setConnType(d.connectionType)
      })
      .catch(() => undefined)
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [])

  const save = async () => {
    if (!isp.trim() && !connType) {
      setError(t('settings.wan.required'))
      return
    }
    setError(null)
    setBusy(true)
    try {
      const res = await fetch('/api/settings/wan', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ isp: isp.trim(), connectionType: connType }),
      })
      if (!res.ok) {
        setError(t('settings.wan.saveError'))
        return
      }
      loaded.current = true
      setSaved(true)
      onSaved()
      window.setTimeout(() => setSaved(false), 2000)
    } catch {
      setError(t('settings.wan.saveError'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-3">
      <div>
        <div className="flex items-center gap-1 text-sm font-medium text-text-primary">
          {t('settings.wan.title')}
          <InfoTip text={t('settings.wan.hint')} />
        </div>
        <div className="text-caption text-text-muted">{t('settings.wan.caption')}</div>
      </div>

      <div className="grid grid-cols-1 items-end gap-3 sm:grid-cols-2">
        <label className="block">
          <span className="text-label uppercase text-text-muted">{t('settings.wan.isp')}</span>
          <input
            type="text"
            value={isp}
            onChange={(e) => setIsp(e.target.value)}
            disabled={disabled || loading}
            aria-label={t('settings.wan.isp')}
            placeholder={t('settings.wan.ispPlaceholder')}
            className="mt-1 h-9 w-full rounded-lg border border-border bg-elevated px-3 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
          />
        </label>
        <label className="block">
          <span className="text-label uppercase text-text-muted">{t('settings.wan.connectionType')}</span>
          <select
            aria-label={t('settings.wan.connectionType')}
            value={connType}
            disabled={disabled || loading}
            onChange={(e) => setConnType(e.target.value)}
            className="mt-1 h-9 w-full rounded-lg border border-border bg-elevated px-2.5 text-sm text-text-primary disabled:opacity-50"
          >
            <option value="">{t('settings.wan.connectionTypeNone')}</option>
            {WAN_CONNECTION_TYPES.map((ty) => (
              <option key={ty} value={ty}>
                {t(`routerDetail.wan.connTypes.${ty}`)}
              </option>
            ))}
          </select>
        </label>
      </div>

      <div className="flex flex-wrap items-center gap-3">
        <button
          type="button"
          onClick={() => void save()}
          disabled={disabled || busy || loading}
          className="inline-flex h-9 shrink-0 cursor-pointer items-center gap-1.5 rounded-xl bg-accent px-3 text-[13px] font-semibold text-canvas transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50"
        >
          {busy ? t('settings.wan.saving') : t('settings.wan.save')}
        </button>
        {saved && (
          <span role="status" className="text-caption text-ok">
            {t('settings.wan.saved')}
          </span>
        )}
        {error && (
          <span role="alert" className="text-caption text-danger">
            {error}
          </span>
        )}
      </div>
    </div>
  )
}

// ---------------------------------------------------------------------------
// Test de velocidad WAN (issue #511) — configuración del test periódico.
// Sub-sección de «Datos y umbrales» junto a la velocidad contratada: el
// umbral de alerta (% del plan) depende de ella.
// ---------------------------------------------------------------------------

function SpeedtestCard({ onSaved, disabled = false }: { onSaved: () => void; disabled?: boolean }) {
  const { t } = useTranslation()
  const [enabled, setEnabled] = useState(false)
  const [intervalHours, setIntervalHours] = useState(12)
  const [alertPct, setAlertPct] = useState(50)
  const [serverUrl, setServerUrl] = useState('')
  // Proveedor del test (#976): ookla/cloudflare/librespeed + custom (#1001,
  // endpoint HTTP libre cuya URL completa escribe el usuario) + ndt (#1037,
  // M-Lab NDT con autodetección de servidor).
  const [provider, setProvider] = useState<'ookla' | 'cloudflare' | 'librespeed' | 'custom' | 'ndt'>('ndt')
  const [scheduleKind, setScheduleKind] = useState<'interval' | 'auto' | 'weekly' | 'monthly'>('interval')
  const [dayOfWeek, setDayOfWeek] = useState(1)
  const [dayOfMonth, setDayOfMonth] = useState(1)
  // Hora por defecto 03:00 (#1066): valle típico del tráfico residencial.
  const [schedTime, setSchedTime] = useState('03:00')
  // #1066: con kind "auto" la hora la elige el server (la de menos tráfico
  // de su histórico) y la expone en /status: el UI la muestra solo lectura.
  const [autoTime, setAutoTime] = useState('')
  const [busy, setBusy] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [saved, setSaved] = useState(false)
  const [cfgOpen, setCfgOpen] = useState(false)
  const loaded = useRef(false)

  useEffect(() => {
    let alive = true
    void fetch('/api/settings/speedtest')
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (!alive || !d || loaded.current) return
        loaded.current = true
        setEnabled(!!d.enabled)
        if (typeof d.intervalHours === 'number') setIntervalHours(d.intervalHours)
        if (typeof d.alertPct === 'number') setAlertPct(d.alertPct)
        if (typeof d.serverUrl === 'string') setServerUrl(d.serverUrl)
        // Proveedor del test (#976): ookla/cloudflare/librespeed/custom.
        if (d.provider === 'ookla' || d.provider === 'cloudflare' || d.provider === 'librespeed' || d.provider === 'custom' || d.provider === 'ndt') {
          setProvider(d.provider)
        }
        // Migración visual de los "semanal/mensual" históricos (#744):
        // 168h/720h sin scheduleKind pasan a weekly/monthly con día y hora.
        const kind = typeof d.scheduleKind === 'string' ? d.scheduleKind : ''
        if (kind === 'interval' || kind === 'auto' || kind === 'weekly' || kind === 'monthly') {
          setScheduleKind(kind)
        } else if (d.intervalHours === 168) {
          setScheduleKind('weekly')
        } else if (d.intervalHours === 720) {
          setScheduleKind('monthly')
        }
        if (typeof d.dayOfWeek === 'number') setDayOfWeek(d.dayOfWeek)
        if (typeof d.dayOfMonth === 'number') setDayOfMonth(d.dayOfMonth)
        if (typeof d.time === 'string' && d.time) setSchedTime(d.time)
      })
      .catch(() => undefined)
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [])

  // #1066: la hora elegida por kind "auto" la calcula el server; se lee al
  // abrir el diálogo y se refresca al cambiar a "auto".
  useEffect(() => {
    if (scheduleKind !== 'auto') return
    let alive = true
    void fetch('/api/speedtest/status')
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (alive && d && typeof d.autoTime === 'string' && d.autoTime) setAutoTime(d.autoTime)
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [scheduleKind, cfgOpen])

  const bodyJson = useCallback(
    () => ({
      enabled,
      intervalHours: scheduleKind === 'interval' ? intervalHours : 12,
      serverUrl,
      provider,
      alertPct,
      scheduleKind,
      ...(scheduleKind === 'weekly' ? { dayOfWeek } : {}),
      ...(scheduleKind === 'monthly' ? { dayOfMonth } : {}),
      // "auto" no envía time: la hora la deriva el server del histórico.
      ...(scheduleKind === 'weekly' || scheduleKind === 'monthly' ? { time: schedTime } : {}),
    }),
    [enabled, intervalHours, serverUrl, provider, alertPct, scheduleKind, dayOfWeek, dayOfMonth, schedTime],
  )

  // #997: el toggle de la fila es PLANO y persiste al momento (como los
  // demás toggles server-side); las opciones solo se editan en el Dialog.
  const toggleEnabled = useCallback(
    async (v: boolean) => {
      setEnabled(v)
      setError(null)
      try {
        const res = await fetch('/api/settings/speedtest', {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ ...bodyJson(), enabled: v }),
        })
        if (!res.ok) {
          const d = await res.json().catch(() => null)
          setError(d?.detail || t('settings.speedtest.saveError'))
          return
        }
        onSaved()
      } catch {
        setError(t('settings.speedtest.saveError'))
      }
    },
    [bodyJson, onSaved, t],
  )

  const save = useCallback(async () => {
    const raw = serverUrl.trim()
    const urlOk = raw === '' || /^https?:\/\/.+\..+/.test(raw)
    if (raw === 'https://speedtest.net' || raw === 'https://www.speedtest.net' || !urlOk) {
      setError(t('settings.speedtest.invalidServer'))
      return
    }
    // LibreSpeed (#976) exige la URL base de la instancia y custom (#1001)
    // la URL completa del endpoint.
    if ((provider === 'librespeed' || provider === 'custom') && raw === '') {
      setError(t('settings.speedtest.invalidServer'))
      return
    }
    if (scheduleKind === 'interval' && ![6, 12, 24, 168, 720].includes(intervalHours)) {
      setError(t('settings.speedtest.invalid'))
      return
    }
    if ((scheduleKind === 'weekly' || scheduleKind === 'monthly') && !/^\d{2}:\d{2}$/.test(schedTime)) {
      setError(t('settings.speedtest.invalidSchedule'))
      return
    }
    if (alertPct < 0 || alertPct > 90) {
      setError(t('settings.speedtest.invalid'))
      return
    }
    setError(null)
    setBusy(true)
    try {
      const res = await fetch('/api/settings/speedtest', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(bodyJson()),
      })
      if (!res.ok) {
        const d = await res.json().catch(() => null)
        setError(d?.detail || t('settings.speedtest.saveError'))
        return
      }
      setSaved(true)
      window.setTimeout(() => setSaved(false), 2000)
      onSaved()
      setCfgOpen(false) // #1065: guardar con éxito cierra el diálogo
    } finally {
      setBusy(false)
    }
  }, [serverUrl, provider, intervalHours, alertPct, scheduleKind, schedTime, bodyJson, onSaved, t])

  // #1092: «Probar» debe funcionar también con el servidor vacío
  // (auto-detect) en los proveedores que lo soportan (Ookla, NDT,
  // Cloudflare). LibreSpeed y custom siguen exigiendo URL, igual que
  // Guardar. Mismo criterio de validación que save().
  const rawUrl = serverUrl.trim()
  const urlFormatOk = rawUrl === '' || /^https?:\/\/.+\..+/.test(rawUrl)
  const urlRequired = provider === 'librespeed' || provider === 'custom'
  const canTest =
    urlFormatOk &&
    (rawUrl === ''
      ? !urlRequired
      : rawUrl !== 'https://speedtest.net' && rawUrl !== 'https://www.speedtest.net')

  // «Probar»: guarda la URL del servidor y lanza un test de velocidad
  // inmediato (usa esa URL en el backend).
  const testUrl = useCallback(async () => {
    if (!canTest) return
    setBusy(true)
    setError(null)
    try {
      const sRes = await fetch('/api/settings/speedtest', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(bodyJson()),
      })
      if (!sRes.ok) {
        const d = await sRes.json().catch(() => null)
        setError(d?.detail || t('settings.speedtest.saveError'))
        return
      }
      const runRes = await fetch('/api/speedtest/run', { method: 'POST' })
      if (!runRes.ok) {
        setError(t('settings.speedtest.testFailed'))
        return
      }
      setSaved(true)
      window.setTimeout(() => setSaved(false), 2000)
      onSaved()
    } catch {
      setError(t('settings.speedtest.testFailed'))
    } finally {
      setBusy(false)
    }
  }, [canTest, bodyJson, onSaved, t])

  // Etiqueta/placeholder del campo URL según proveedor (#976, #1001):
  // LibreSpeed = base de instancia; custom = endpoint libre; Ookla =
  // servidor opcional; Cloudflare no usa URL.
  const urlLabel =
    provider === 'librespeed'
      ? t('settings.speedtest.librespeedUrl')
      : provider === 'custom'
        ? t('settings.speedtest.customUrl')
        : t('settings.speedtest.serverId')
  const urlPlaceholder =
    provider === 'librespeed'
      ? t('settings.speedtest.librespeedPlaceholder')
      : provider === 'custom'
        ? t('settings.speedtest.customPlaceholder')
        : provider === 'ndt'
          ? t('settings.speedtest.ndtPlaceholder')
          : t('settings.speedtest.serverPlaceholder')

  return (
    <div className="space-y-3">
      <div>
        <div className="text-sm font-medium text-text-primary">{t('settings.speedtest.title')}</div>
        <div className="text-caption text-text-muted">{t('settings.speedtest.caption')}</div>
      </div>
      {/* #997: toggle plano (persiste al cambiar); las opciones se abren
          SOLO desde el icono Settings2, en un Dialog con el mismo wrapper
          que el resto de integraciones (nada de acordeón inline). */}
      <SwitchRow
        label={t('settings.speedtest.enabled')}
        checked={enabled}
        onCheckedChange={(v) => void toggleEnabled(v)}
        disabled={disabled || loading}
        trailing={
          <ConfigGear
            label={t('settings.services.configure', { name: t('settings.speedtest.title') })}
            onClick={() => setCfgOpen(true)}
            disabled={disabled || loading}
          />
        }
      />
      {error && !cfgOpen && (
        <p role="alert" className="text-caption text-danger">
          {error}
        </p>
      )}
      <Dialog open={cfgOpen} onOpenChange={setCfgOpen}>
        <DialogContent className={integrationDialogCls} aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle>{t('settings.speedtest.title')}</DialogTitle>
          </DialogHeader>
          <div className="space-y-3">
      <label className="block">
        <span className="flex items-center gap-1 text-label uppercase text-text-muted">
          {t('settings.speedtest.provider')}
          <InfoTip text={t('settings.speedtest.providerHint')} />
        </span>
        <select
          value={provider}
          onChange={(e) => setProvider(e.target.value as 'ookla' | 'cloudflare' | 'librespeed' | 'custom' | 'ndt')}
          disabled={disabled || loading}
          aria-label={t('settings.speedtest.provider')}
          className="mt-1 w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary focus:border-accent focus:outline-none"
        >
          <option value="ookla">{t('settings.speedtest.providerOokla')}</option>
          <option value="cloudflare">{t('settings.speedtest.providerCloudflare')}</option>
          <option value="librespeed">{t('settings.speedtest.providerLibrespeed')}</option>
          <option value="custom">{t('settings.speedtest.providerCustom')}</option>
          <option value="ndt">{t('settings.speedtest.providerNdt')}</option>
        </select>
      </label>
      <div className="grid grid-cols-2 gap-3">
        <label className="block">
          <span className="flex items-center gap-1 text-label uppercase text-text-muted">
            {t('settings.speedtest.interval')}
            <InfoTip text={t('settings.speedtest.hint')} />
          </span>
          <select
            value={scheduleKind}
            onChange={(e) => setScheduleKind(e.target.value as 'interval' | 'auto' | 'weekly' | 'monthly')}
            disabled={disabled || loading}
            aria-label={t('settings.speedtest.interval')}
            className="mt-1 w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary focus:border-accent focus:outline-none"
          >
            <option value="interval">{t('settings.speedtest.kindInterval')}</option>
            <option value="auto">{t('settings.speedtest.kindAuto')}</option>
            <option value="weekly">{t('settings.speedtest.kindWeekly')}</option>
            <option value="monthly">{t('settings.speedtest.kindMonthly')}</option>
          </select>
        </label>
        {scheduleKind === 'interval' ? (
          <label className="block">
            <span className="text-label uppercase text-text-muted">{t('settings.speedtest.everyLabel')}</span>
            <select
              value={intervalHours}
              onChange={(e) => setIntervalHours(Number(e.target.value))}
              disabled={disabled || loading}
              aria-label={t('settings.speedtest.everyLabel')}
              className="mt-1 w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary focus:border-accent focus:outline-none"
            >
              {[6, 12, 24].map((h) => (
                <option key={h} value={h}>{t('settings.speedtest.intervalH', { hours: h })}</option>
              ))}
            </select>
          </label>
        ) : scheduleKind === 'auto' ? (
          <label className="block">
            <span className="text-label uppercase text-text-muted">{t('settings.speedtest.timeLabel')}</span>
            <input
              type="time"
              value={autoTime}
              readOnly
              disabled={disabled || loading}
              aria-label={t('settings.speedtest.timeLabel')}
              title={t('settings.speedtest.kindAuto')}
              className="mt-1 w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-muted focus:outline-none"
            />
          </label>
        ) : (
          <label className="block">
            <span className="text-label uppercase text-text-muted">{t('settings.speedtest.dayLabel')}</span>
            {scheduleKind === 'weekly' ? (
              <select
                value={dayOfWeek}
                onChange={(e) => setDayOfWeek(Number(e.target.value))}
                disabled={disabled || loading}
                aria-label={t('settings.speedtest.dayLabel')}
                className="mt-1 w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary focus:border-accent focus:outline-none"
              >
                {weekdayNames().map((name, i) => (
                  <option key={i} value={i}>{name}</option>
                ))}
              </select>
            ) : (
              <select
                value={dayOfMonth}
                onChange={(e) => setDayOfMonth(Number(e.target.value))}
                disabled={disabled || loading}
                aria-label={t('settings.speedtest.dayLabel')}
                className="mt-1 w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary focus:border-accent focus:outline-none"
              >
                {Array.from({ length: 31 }, (_, i) => i + 1).map((d) => (
                  <option key={d} value={d}>{d}</option>
                ))}
              </select>
            )}
          </label>
        )}
      </div>
      {scheduleKind !== 'interval' && (
        <div className="flex flex-wrap items-end gap-3">
          {(scheduleKind === 'weekly' || scheduleKind === 'monthly') && (
          <label className="block max-w-[220px]">
            <span className="text-label uppercase text-text-muted">{t('settings.speedtest.timeLabel')}</span>
            <input
              type="time"
              value={schedTime}
              onChange={(e) => setSchedTime(e.target.value)}
              disabled={disabled || loading}
              aria-label={t('settings.speedtest.timeLabel')}
              className="mt-1 w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary focus:border-accent focus:outline-none"
            />
          </label>
          )}
          <label className="block max-w-[160px]">
            <span className="flex items-center gap-1 text-label uppercase text-text-muted">
              {t('settings.speedtest.alertPctLabel')}
              <InfoTip text={t('settings.speedtest.alertPctHint')} />
            </span>
            <input
              type="text"
              inputMode="numeric"
              value={alertPct}
              onChange={(e) => setAlertPct(Number(e.target.value))}
              disabled={disabled || loading}
              aria-label={t('settings.speedtest.alertPctLabel')}
              className="mt-1 w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary focus:border-accent focus:outline-none"
            />
          </label>
        </div>
      )}
      {scheduleKind === 'interval' && (
        <label className="block max-w-[160px]">
          <span className="flex items-center gap-1 text-label uppercase text-text-muted">
            {t('settings.speedtest.alertPctLabel')}
            <InfoTip text={t('settings.speedtest.alertPctHint')} />
          </span>
          <input
            type="text"
            inputMode="numeric"
            value={alertPct}
            onChange={(e) => setAlertPct(Number(e.target.value))}
            disabled={disabled || loading}
            aria-label={t('settings.speedtest.alertPctLabel')}
            className="mt-1 w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary focus:border-accent focus:outline-none"
          />
        </label>
      )}
      {/* URL del servidor/instancia/endpoint: no aplica a Cloudflare
          (endpoints fijos); opcional en Ookla, obligatoria en LibreSpeed
          (#976) y en custom (#1001, donde es la URL completa del endpoint
          y activa el campo al elegirlo). */}
      {provider !== 'cloudflare' && (
      <div>
        <span className="text-label uppercase text-text-muted">
          {urlLabel}
        </span>
        <div className="mt-1 flex items-center gap-2">
          <input
            type="text"
            inputMode="url"
            value={serverUrl}
            onChange={(e) => setServerUrl(e.target.value)}
            disabled={disabled || loading}
            placeholder={urlPlaceholder}
            aria-label={urlLabel}
            className="w-full rounded-lg border border-border bg-elevated px-3 py-2 text-sm text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
          />
          {provider === 'ookla' && (
          <button
            type="button"
            onClick={() => setServerUrl('')}
            disabled={disabled || loading}
            title={t('settings.speedtest.serverAuto')}
            aria-label={t('settings.speedtest.serverAuto')}
            className="flex h-9 shrink-0 cursor-pointer items-center gap-1.5 rounded-lg border border-border bg-elevated px-3 text-[13px] font-medium text-text-secondary transition-colors hover:bg-hover hover:text-text-primary disabled:cursor-not-allowed disabled:opacity-60"
          >
            <RotateCcw className="h-3.5 w-3.5" strokeWidth={1.75} />
            <span className="hidden sm:inline">{t('settings.speedtest.serverAuto')}</span>
          </button>
          )}
        </div>
      </div>
      )}
      <div className="flex flex-wrap items-center gap-3">
        {/* #1092: «Probar» vive junto a Guardar (no en la fila de URL) para
            existir también con Cloudflare, y se habilita con el servidor
            vacío cuando el proveedor soporta auto-detect. */}
        <button
          type="button"
          onClick={() => void testUrl()}
          disabled={disabled || busy || loading || !canTest}
          className="inline-flex h-9 shrink-0 cursor-pointer items-center gap-1.5 rounded-xl border border-accent bg-accent-soft px-3 text-[13px] font-medium text-accent transition-colors hover:brightness-105 disabled:cursor-not-allowed disabled:opacity-50"
        >
          <Gauge className="h-4 w-4" strokeWidth={1.75} />
          {t('settings.speedtest.test')}
        </button>
        <button
          type="button"
          onClick={() => void save()}
          disabled={disabled || busy || loading}
          className="inline-flex h-9 shrink-0 cursor-pointer items-center gap-1.5 rounded-xl bg-accent px-3 text-[13px] font-semibold text-canvas transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50"
        >
          {busy ? t('settings.speedtest.saving') : t('settings.speedtest.save')}
        </button>
        {saved && (
          <span role="status" className="text-caption text-ok">
            {t('settings.speedtest.saved')}
          </span>
        )}
        {error && (
          <span role="alert" className="text-caption text-danger">
            {error}
          </span>
        )}
      </div>
          </div>
        </DialogContent>
      </Dialog>
      <SpeedtestRecent disabled={disabled} />
    </div>
  )
}

// weekdayNames: nombres localizados de domingo..sábado (0..6). 2026-09-06 fue
// domingo; se formatea esa semana completa con el locale activo.
function weekdayNames(): string[] {
  const fmt = new Intl.DateTimeFormat(dateLocale(), { weekday: 'long' })
  return Array.from({ length: 7 }, (_, i) => fmt.format(new Date(2026, 8, 6 + i)))
}

type SpeedtestHistoryItem = {
  ts: string
  downMbps: number
  upMbps: number
  pingMs?: number
  jitterMs?: number
  serverName?: string
  origin?: string
}

// SpeedtestRecent (#744): lista de los últimos tests con origen (auto/manual),
// servidor, ping y jitter. Los datos ya viajan en /api/speedtest/history.
function SpeedtestRecent({ disabled = false }: { disabled?: boolean }) {
  const { t } = useTranslation()
  const [items, setItems] = useState<SpeedtestHistoryItem[]>([])
  const [count, setCount] = useState(5)
  const [open, setOpen] = useState(false)

  useEffect(() => {
    if (disabled) return
    let alive = true
    void fetch('/api/speedtest/history?hours=2160')
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (!alive || !d) return
        const list: SpeedtestHistoryItem[] = d.items ?? []
        setItems([...list].reverse())
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [disabled])

  const locale = dateLocale()
  const fmt = new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })

  if (!open) {
    return (
      <button
        type="button"
        onClick={() => setOpen(true)}
        disabled={disabled}
        className="mt-1 text-caption text-accent hover:underline disabled:opacity-50"
      >
        {t('settings.speedtest.recentShow')}
      </button>
    )
  }

  return (
    <div className="mt-3 border-t border-border pt-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-label uppercase text-text-muted">{t('settings.speedtest.recentTitle')}</span>
        <div className="flex items-center gap-2">
          <label className="flex items-center gap-1.5 text-caption text-text-muted">
            <span>{t('settings.speedtest.recentCount')}</span>
            <select
              value={count}
              onChange={(e) => setCount(Number(e.target.value))}
              aria-label={t('settings.speedtest.recentCount')}
              className="rounded-lg border border-border bg-elevated px-2 py-1 text-xs text-text-primary"
            >
              {[3, 5, 10].map((n) => (
                <option key={n} value={n}>{n}</option>
              ))}
            </select>
          </label>
          <button
            type="button"
            onClick={() => setOpen(false)}
            className="flex items-center gap-1 text-caption text-accent hover:underline"
          >
            <ChevronUp className="h-4 w-4" strokeWidth={1.75} />
            {t('settings.speedtest.recentHide')}
          </button>
        </div>
      </div>
      {items.length === 0 ? (
        <p className="mt-2 text-caption text-text-muted">{t('settings.speedtest.noRecent')}</p>
      ) : (
        <div className="mt-2 overflow-x-auto">
          <table className="w-full text-caption">
            <thead>
              <tr className="text-left text-text-muted">
                <th className="py-1 pr-3 font-medium">{t('settings.speedtest.colWhen')}</th>
                <th className="py-1 pr-3 font-medium">{t('settings.speedtest.colOrigin')}</th>
                <th className="py-1 pr-3 font-medium">↓</th>
                <th className="py-1 pr-3 font-medium">↑</th>
                <th className="py-1 pr-3 font-medium">ping</th>
                <th className="py-1 pr-3 font-medium">jitter</th>
                <th className="py-1 font-medium">{t('settings.speedtest.colServer')}</th>
              </tr>
            </thead>
            <tbody className="font-mono text-text-secondary">
              {items.slice(0, count).map((it, idx) => (
                <tr key={`${it.ts}-${idx}`} className="border-t border-border/60">
                  <td className="py-1.5 pr-3">
                    {(() => {
                      try {
                        return fmt.format(new Date(it.ts))
                      } catch {
                        return it.ts
                      }
                    })()}
                  </td>
                  <td className="py-1.5 pr-3">
                    <span
                      className={`rounded-full border px-1.5 py-0.5 text-[10px] font-semibold uppercase tracking-wide ${
                        it.origin === 'manual'
                          ? 'border-accent/40 bg-accent/10 text-accent'
                          : 'border-border bg-surface text-text-muted'
                      }`}
                    >
                      {it.origin === 'manual' ? t('settings.speedtest.originManual') : t('settings.speedtest.originAuto')}
                    </span>
                  </td>
                  <td className="py-1.5 pr-3 text-accent">{fmtEs(it.downMbps, 1)}</td>
                  <td className="py-1.5 pr-3 text-tunnel">{fmtEs(it.upMbps, 1)}</td>
                  <td className="py-1.5 pr-3">{it.pingMs !== undefined ? `${fmtEs(it.pingMs, 0)} ms` : '—'}</td>
                  <td className="py-1.5 pr-3">{it.jitterMs !== undefined ? `${fmtEs(it.jitterMs, 0)} ms` : '—'}</td>
                  <td className="py-1.5 truncate">{it.serverName || '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------
// Página Ajustes `/settings` (settings.md)
// ---------------------------------------------------------------------------

// Clave de integración configurable desde la tarjeta (icono Settings2 que
// abre el Dialog con su manager, #968).
type IntegrationDialogKey = 'adguard' | 'proxmox' | 'ntfy' | 'telegram' | 'mqtt' | 'mcp' | 'complementos'

// Los diálogos de configuración van GRANDES (#968, #977): el manager
// (formularios, tablas) necesita el ancho casi completo. Wrapper compartido
// por Servicios, Notificaciones (#996) y el test periódico (#997).
const integrationDialogCls = 'w-[calc(100vw-2rem)] max-w-[900px] max-h-[88vh] overflow-y-auto sm:max-w-[900px]'

// ConfigGear: icono Settings2 que abre el Dialog de configuración (#968).
// Compartido por Servicios, Notificaciones (#996) y el test periódico (#997).
function ConfigGear({ label, onClick, disabled = false }: { label: string; onClick: () => void; disabled?: boolean }) {
  return (
    <button
      type="button"
      onClick={onClick}
      disabled={disabled}
      aria-label={label}
      title={label}
      className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border text-text-muted transition-colors duration-150 hover:border-accent/40 hover:text-accent disabled:opacity-50"
    >
      <Settings2 className="h-4 w-4" strokeWidth={1.75} />
    </button>
  )
}

// ---------------------------------------------------------------------------
// Integración MCP (#1114): endpoint /mcp para asistentes de IA. El toggle es
// el server-side settings.integrations.mcp (aplica sin reinicio); sin
// NETPULSE_MCP_ENABLED=1 en el servidor el endpoint no existe y el toggle
// queda bloqueado. Los tokens de API son la ÚNICA auth del endpoint: se
// gestionan aquí mismo (crear/revocar).
// ---------------------------------------------------------------------------
function McpIntegration({ onToggle }: { onToggle: () => void }) {
  const { t } = useTranslation()
  const { integrations, setIntegration, mcpLocked } = useIntegrations()
  const [copied, setCopied] = useState(false)
  const endpoint = `${window.location.origin}/mcp`

  return (
    <div>
      <div className="flex items-center gap-2">
        <KeyRound className="h-4 w-4 text-accent" strokeWidth={1.75} />
        <h3 className="text-sm font-semibold text-text-primary">{t('settings.mcp.title')}</h3>
      </div>
      <p className="mt-1 text-caption text-text-muted">{t('settings.mcp.description')}</p>

      {mcpLocked ? (
        <div className="mt-3 flex items-start gap-2 rounded-lg border border-warning/30 bg-warning/5 px-3 py-2 text-caption text-text-secondary">
          <CircleAlert className="mt-0.5 h-4 w-4 shrink-0 text-warning" strokeWidth={1.75} />
          <span>{t('settings.mcp.lockedHint')}</span>
        </div>
      ) : (
        <div className="mt-2 divide-y divide-border/60">
          <SwitchRow
            label={t('settings.mcp.enabled')}
            checked={integrations.mcp}
            disabled={mcpLocked}
            onCheckedChange={(v) => {
              setIntegration('mcp', v)
              onToggle()
            }}
          />
        </div>
      )}

      <div className="mt-3">
        <div className="text-label uppercase text-text-muted">{t('settings.mcp.endpoint')}</div>
        <div className="mt-1 flex items-center gap-2">
          <code className="min-w-0 flex-1 truncate rounded-lg bg-elevated px-3 py-2 text-caption text-text-primary">{endpoint}</code>
          <button
            type="button"
            onClick={() => {
              void copyToClipboard(endpoint).then(() => {
                setCopied(true)
                setTimeout(() => setCopied(false), 1500)
              })
            }}
            aria-label={t('settings.mcp.copy')}
            title={t('settings.mcp.copy')}
            className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border text-text-muted transition-colors duration-150 hover:border-accent/40 hover:text-accent"
          >
            {copied ? <Check className="h-4 w-4 text-accent" strokeWidth={1.75} /> : <Copy className="h-4 w-4" strokeWidth={1.75} />}
          </button>
        </div>
        <p className="mt-1.5 flex items-start gap-1.5 text-caption text-text-muted">
          <ShieldCheck className="mt-0.5 h-3.5 w-3.5 shrink-0" strokeWidth={1.75} />
          {t('settings.mcp.endpointHint')}
        </p>
      </div>

      <div className="mt-5 border-t border-border pt-4">
        <div className="text-label uppercase text-text-muted">{t('settings.mcp.tokensTitle')}</div>
        <p className="mt-1 text-caption text-text-muted">{t('settings.mcp.tokensHint')}</p>
        <div className="mt-2">
          <TokensManager />
        </div>
      </div>
    </div>
  )
}

function ServicesCard({
  reduce,
  onSaved,
  disabled = false,
  orchOn,
  orchBusy,
  toggleOrchestration,
}: {
  reduce: boolean
  onSaved: () => void
  disabled?: boolean
  orchOn: boolean
  orchBusy: boolean
  toggleOrchestration: (enabled: boolean) => void
}) {
  const { t } = useTranslation()
  const [services, setService] = useServicesVisibility()
  // Toggles server-side de integraciones (#968): se leen del servidor al
  // montar (coherencia entre navegadores) y se escriben al cambiar. mcpLocked
  // (#1114): sin NETPULSE_MCP_ENABLED=1 el endpoint /mcp no existe y el
  // toggle queda bloqueado con una explicación.
  const { integrations, setIntegration, mcpLocked } = useIntegrations(!disabled)
  const [dialog, setDialog] = useState<IntegrationDialogKey | null>(null)
  // #2668: the list of external agents lives in its dialog, so the row says
  // when one of them has a new version. The server looks the versions up in
  // the background: the second read gets them if the first one was too early.
  const [agentUpdates, setAgentUpdates] = useState(0)
  const agentsDialogOpen = dialog === 'complementos'
  useEffect(() => {
    if (disabled || !integrations.externalAgents || agentsDialogOpen) return
    let alive = true
    const read = () =>
      void fetchIntegrations()
        .then((r) => {
          if (alive) setAgentUpdates(r.integrations.filter((i) => i.updateAvailable).length)
        })
        .catch(() => undefined)
    read()
    const again = window.setTimeout(read, 8000)
    return () => {
      alive = false
      window.clearTimeout(again)
    }
  }, [disabled, integrations.externalAgents, agentsDialogOpen])
  const networkRows: { key: keyof ServicesVisibility; label: string; caption: string; dialogKey?: IntegrationDialogKey }[] = [
    { key: 'adguard', label: 'AdGuard Home', caption: t('settings.services.adguardCaption'), dialogKey: 'adguard' },
    { key: 'wireguard', label: 'WireGuard', caption: t('settings.services.wireguardCaption') },
    { key: 'openvpn', label: 'OpenVPN', caption: t('settings.services.openvpnCaption') },
    // #1146: visibilidad de la página de actualizaciones (ya no es Labs).
    { key: 'actualizaciones', label: t('nav.firmwareUpgrades'), caption: t('settings.services.firmwareUpgradesCaption') },
    // #1407: el rack se gradúa de Labs, con toggle propio en Servicios.
    { key: 'rack', label: t('nav.rack'), caption: t('settings.services.rackCaption') },
  ]
  // #996: el grupo Integraciones se queda SOLO con MQTT y Proxmox (estado e
  // inventario); ntfy y Telegram son canales de aviso y viven en la tarjeta
  // de Notificaciones. MCP (#1157) ya NO es Labs: fila visible siempre, como
  // una integración más; sigue desactivado por defecto en el servidor
  // (NETPULSE_MCP_ENABLED) y la fila queda bloqueada (locked) si falta.
  const integrationRows: { key: keyof IntegrationsState; label: string; caption: string; dialogKey: IntegrationDialogKey; locked?: boolean; labs?: boolean; danger?: boolean }[] = [
    { key: 'proxmox', label: 'Proxmox VE', caption: t('settings.services.proxmoxCaption'), dialogKey: 'proxmox' },
    { key: 'mqtt', label: 'MQTT', caption: t('settings.services.mqttCaption'), dialogKey: 'mqtt' },
    { key: 'mcp', label: 'MCP', caption: t('settings.services.mcpCaption'), dialogKey: 'mcp', locked: mcpLocked },
  ]

  // AdGuard (#813): el toggle de Servicios también controla el sondeo y la
  // penalización EN EL SERVIDOR. Se lee al montar (coherencia entre
  // navegadores) y se escribe al cambiar.
  useEffect(() => {
    let alive = true
    void fetch('/api/settings/services')
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (alive && d && typeof d.adguard === 'boolean') setService('adguard', d.adguard)
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [setService])

  const onServiceToggle = (key: keyof ServicesVisibility, v: boolean) => {
    setService(key, v)
    if (key === 'adguard') {
      void fetch('/api/settings/services', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ adguard: v }),
      }).catch(() => undefined)
    }
  }

  // Icono Settings2 como trailing del SwitchRow: abre el Dialog con el
  // manager de la integración (#968).
  const gear = (dialogKey: IntegrationDialogKey, name: string) => (
    <ConfigGear label={t('settings.services.configure', { name })} onClick={() => setDialog(dialogKey)} />
  )

  return (
    <Card
      title={t('settings.services.title')}
      caption={t('settings.services.caption')}
      index={3}
      reduce={reduce}
      headerSlot={
        <div className="flex shrink-0 items-center gap-2">
          <span className="text-label uppercase tracking-[0.06em] text-text-muted">{t('settings.labs.title')}</span>
          <Switch
            checked={services.labs}
            onCheckedChange={(v) => {
              setService('labs', v)
              onSaved()
            }}
            disabled={disabled}
            aria-label={t('settings.services.labs')}
            className="data-[state=checked]:bg-danger"
          />
        </div>
      }
    >
      {/* Servicios en dos columnas (Labs incluido) y debajo Integraciones,
          también en dos columnas (#1146). Sin divide-y: en flujo de 2
          columnas pinta líneas a mitad de fila. */}
      <div>
        <div className="pb-1 text-label uppercase text-text-muted">{t('settings.services.networkGroup')}</div>
        <div className="grid grid-cols-1 gap-x-6 sm:grid-cols-2">
          {networkRows.map((row) => (
            <SwitchRow
              key={row.key}
              label={row.label}
              caption={row.caption}
              checked={services[row.key]}
              disabled={disabled}
              trailing={row.dialogKey ? gear(row.dialogKey, row.label) : undefined}
              onCheckedChange={(v) => {
                onServiceToggle(row.key, v)
                onSaved()
              }}
            />
          ))}
        </div>

        <div className="pb-1 pt-4 text-label uppercase text-text-muted">{t('settings.services.integrationsGroup')}</div>
        <div className="grid grid-cols-1 gap-x-6 sm:grid-cols-2">
          {integrationRows.filter((row) => !row.labs).map((row) => (
            <SwitchRow
              key={row.key}
              label={row.label}
              caption={row.caption}
              checked={integrations[row.key]}
              disabled={disabled || row.locked}
              danger={row.danger}
              trailing={gear(row.dialogKey, row.label)}
              onCheckedChange={(v) => {
                setIntegration(row.key, v)
                onSaved()
              }}
            />
          ))}
          <div className="flex items-center justify-between gap-4 py-2.5">
            <div className="flex min-w-0 items-center gap-3">
              <div className="min-w-0">
                <p className="text-sm font-medium text-text-primary">{t('settings.services.externalAgents')}</p>
                {integrations.externalAgents && agentUpdates > 0 ? (
                  <p className="truncate text-caption font-medium text-accent">
                    {t('settings.services.externalAgentsUpdates', { n: agentUpdates })}
                  </p>
                ) : (
                  <p className="truncate text-caption text-text-muted">{t('settings.services.externalAgentsCaption')}</p>
                )}
              </div>
            </div>
            <div className="flex shrink-0 items-center gap-2.5">
              {integrations.externalAgents && gear('complementos', t('settings.services.externalAgents'))}
              <Switch
                checked={integrations.externalAgents}
                onCheckedChange={(v) => {
                  setIntegration('externalAgents', v)
                  onSaved()
                }}
                disabled={disabled}
                aria-label={t('settings.services.externalAgents')}
              />
            </div>
          </div>
        </div>
      </div>

      {/* Labs: subtarjeta con acento rojo (#1146) con las filas labs
          restantes (orquestación e integraciones marcadas labs). Sin Labs
          activo no se muestra nada de este bloque. El rack ya no está aquí
          (#1407): tiene su fila propia en Servicios de red. */}
      {services.labs && (
        <div className="mt-4 rounded-xl border border-danger/30 bg-danger/5 p-4">
          <div className="mb-1 flex items-center gap-1.5">
            <TriangleAlert className="h-3.5 w-3.5 text-danger" aria-hidden />
            <span className="text-label uppercase tracking-[0.06em] text-danger">{t('settings.labs.title')}</span>
          </div>
          <p className="mb-2 text-caption text-text-muted">{t('settings.services.labsCaption')}</p>
          <div className="grid grid-cols-1 gap-x-6 sm:grid-cols-2">
            <SwitchRow
              label={t('settings.admin.orchestration')}
              caption={t('settings.services.orchestrationHint')}
              checked={orchOn}
              onCheckedChange={(v) => void toggleOrchestration(v)}
              disabled={orchBusy || disabled}
              danger
            />
            {integrationRows.filter((row) => row.labs).map((row) => (
              <SwitchRow
                key={row.key}
                label={row.label}
                caption={row.caption}
                checked={integrations[row.key]}
                disabled={disabled || row.locked}
                danger={row.danger}
                trailing={gear(row.dialogKey, row.label)}
                onCheckedChange={(v) => {
                  setIntegration(row.key, v)
                  onSaved()
                }}
              />
            ))}
          </div>
        </div>
      )}

      {/* Diálogos de configuración de integraciones (#968): los managers
          viven SOLO en diálogo (#977: las cards sueltas ya no están en el
          flujo). Título sr-only: el Card del manager ya lo muestra. */}
      <Dialog open={dialog === 'adguard'} onOpenChange={(o) => { if (!o) setDialog(null) }}>
        <DialogContent className={integrationDialogCls} aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle className="sr-only">{t('settings.adguard.title')}</DialogTitle>
          </DialogHeader>
          <AdGuardManager reduce={reduce} onSaved={() => { onSaved(); setDialog(null) }} />
        </DialogContent>
      </Dialog>
      <Dialog open={dialog === 'proxmox'} onOpenChange={(o) => { if (!o) setDialog(null) }}>
        <DialogContent className={integrationDialogCls} aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle className="sr-only">{t('settings.proxmox.title')}</DialogTitle>
          </DialogHeader>
          <ProxmoxManager reduce={reduce} onSaved={() => { onSaved(); setDialog(null) }} />
        </DialogContent>
      </Dialog>
      <Dialog open={dialog === 'mqtt'} onOpenChange={(o) => { if (!o) setDialog(null) }}>
        <DialogContent className={integrationDialogCls} aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle className="sr-only">{t('settings.mqtt.title')}</DialogTitle>
          </DialogHeader>
          <MqttCard onSaved={() => { onSaved(); setDialog(null) }} bare />
        </DialogContent>
      </Dialog>
      <Dialog open={dialog === 'complementos'} onOpenChange={(o) => { if (!o) setDialog(null) }}>
        <DialogContent className="w-[calc(100vw-2rem)] max-h-[94vh] overflow-y-auto sm:max-w-[1300px]" aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle className="sr-only">{t('settings.services.externalAgents')}</DialogTitle>
          </DialogHeader>
          <Integrations bare firmwares />
        </DialogContent>
      </Dialog>
      <Dialog open={dialog === 'mcp'} onOpenChange={(o) => { if (!o) setDialog(null) }}>
        <DialogContent className={integrationDialogCls} aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle className="sr-only">{t('settings.mcp.title')}</DialogTitle>
          </DialogHeader>
          <McpIntegration onToggle={() => onSaved()} />
        </DialogContent>
      </Dialog>
    </Card>
  )
}

// ---------------------------------------------------------------------------
// Canales de envío de avisos dentro de la card de Notificaciones (#996):
// El interruptor y la configuración se gestionan en la misma fila.
// ---------------------------------------------------------------------------
type NotifChannel = 'ntfy' | 'telegram' | 'apprise'

function NotifChannels({ onSaved, disabled = false }: { onSaved: () => void; disabled?: boolean }) {
  const { t } = useTranslation()
  const { integrations, setIntegration, syncIntegration, loaded } = useIntegrations(!disabled)
  const [dialog, setDialog] = useState<NotifChannel | null>(null)
  const [configured, setConfigured] = useState<Partial<Record<NotifChannel, boolean>>>({})
  const [toggling, setToggling] = useState<NotifChannel | null>(null)
  const [toggleError, setToggleError] = useState(false)
  useEffect(() => {
    if (disabled || dialog) return
    let alive = true
    void Promise.all([
      fetch('/api/settings/ntfy').then((r) => (r.ok ? r.json() : null)).catch(() => null),
      fetch('/api/settings/telegram').then((r) => (r.ok ? r.json() : null)).catch(() => null),
      fetch('/api/settings/apprise').then((r) => (r.ok ? r.json() : null)).catch(() => null),
    ]).then(([n, g, a]) => {
      if (!alive) return
      setConfigured({
        ntfy: !!(n && typeof n.topic === 'string' && n.topic.trim() !== ''),
        telegram: !!(g && g.tokenSet && typeof g.chatId === 'string' && g.chatId.trim() !== ''),
        apprise: a?.urlSet,
      })
    })
    return () => {
      alive = false
    }
  }, [dialog, disabled])
  const rows: { key: NotifChannel; label: string; caption: string }[] = [
    { key: 'ntfy', label: 'ntfy', caption: t('settings.notif.ntfyCaption') },
    { key: 'telegram', label: 'Telegram', caption: t('settings.notif.telegramCaption') },
    { key: 'apprise', label: 'Apprise', caption: t('settings.notif.appriseCaption') },
  ]
  return (
    <div className="mt-4 grid grid-cols-1 gap-x-6 border-t border-border pt-4 sm:grid-cols-2">
      {rows.map((row) => (
        <SwitchRow
          key={row.key}
          label={row.label}
          caption={row.caption}
          checked={integrations[row.key]}
          disabled={disabled || !loaded || toggling !== null || (row.key === 'apprise' && configured.apprise === undefined)}
          trailing={
            <span className="flex items-center gap-2.5">
              {integrations[row.key] && configured[row.key] === false && !disabled && (
                <button
                  type="button"
                  onClick={() => setDialog(row.key)}
                  className="rounded-full bg-warn/10 px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wider text-warn transition-colors hover:bg-warn/20"
                >
                  {t('settings.notif.notConfigured')}
                </button>
              )}
              <ConfigGear label={t('settings.services.configure', { name: row.label })} disabled={disabled || toggling !== null} onClick={() => setDialog(row.key)} />
            </span>
          }
          onCheckedChange={async (v) => {
            setToggleError(false)
            if (row.key === 'apprise' && v && !configured.apprise) {
              setDialog('apprise')
              return
            }
            setToggling(row.key)
            const ok = await setIntegration(row.key, v)
            setToggling(null)
            if (ok) onSaved()
            else setToggleError(true)
          }}
        />
      ))}
      {toggleError && <p role="alert" className="text-caption text-danger">{t('settings.notif.toggleFailed')}</p>}
      <Dialog open={dialog === 'apprise'} onOpenChange={(o) => { if (!o) setDialog(null) }}>
        <DialogContent className={integrationDialogCls} aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle>Apprise</DialogTitle>
          </DialogHeader>
          <AppriseCard onSaved={(enabled, urlSet) => {
            syncIntegration('apprise', enabled)
            setConfigured((prev) => ({ ...prev, apprise: urlSet }))
            setToggleError(false)
            onSaved()
          }} />
        </DialogContent>
      </Dialog>
      <Dialog open={dialog === 'ntfy'} onOpenChange={(o) => { if (!o) setDialog(null) }}>
        <DialogContent className={integrationDialogCls} aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle className="sr-only">{t('settings.ntfy.title')}</DialogTitle>
          </DialogHeader>
          <NtfyCard onSaved={() => { onSaved(); setDialog(null) }} bare />
        </DialogContent>
      </Dialog>
      <Dialog open={dialog === 'telegram'} onOpenChange={(o) => { if (!o) setDialog(null) }}>
        <DialogContent className={integrationDialogCls} aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle className="sr-only">{t('settings.telegram.title')}</DialogTitle>
          </DialogHeader>
          <TelegramCard onSaved={() => { onSaved(); setDialog(null) }} />
        </DialogContent>
      </Dialog>
    </div>
  )
}

// ---------------------------------------------------------------------------
// Subsección «Notificaciones push» dentro de la card de Notificaciones
// (#977; antes card suelta, SPEC-PUSH §2). Versión compacta: el texto largo
// vive en el (i) del título de la subsección.
// ---------------------------------------------------------------------------

type PushCardState =
  | 'loading'
  | 'insecure' // sin contexto seguro (HTTP en LAN que no sea localhost)
  | 'unsupported' // sin SW / PushManager / Notification
  | 'demo' // demo local: no se simula (una suscripción sin servidor nunca recibiría nada)
  | 'denied' // permiso de notificaciones denegado en el navegador
  | 'enabled' // suscripción push activa
  | 'disabled' // todo listo, falta activar

function PushNotificationsCard({ onSaved }: { onSaved: () => void }) {
  const { t, i18n } = useTranslation()
  const { isDemo } = useNetPulse()
  const [state, setState] = useState<PushCardState>('loading')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  // #1973: resultado del envio de prueba, debajo del interruptor.
  const [testState, setTestState] = useState<'idle' | 'busy' | 'ok' | 'fail' | 'expired' | 'limited'>('idle')
  const [testReason, setTestReason] = useState('')

  // Detección del estado real: soporte → demo → permiso → suscripción viva
  useEffect(() => {
    let cancelled = false
    void (async () => {
      const ctx = pushContext()
      if (ctx !== 'ok') {
        setState(ctx)
        return
      }
      if (isDemo) {
        setState('demo')
        return
      }
      if (Notification.permission === 'denied') {
        setState('denied')
        return
      }
      try {
        const reg = await navigator.serviceWorker.getRegistration()
        const sub = reg ? await reg.pushManager.getSubscription() : null
        if (!cancelled) setState(sub ? 'enabled' : 'disabled')
      } catch {
        if (!cancelled) setState('disabled')
      }
    })()
    return () => {
      cancelled = true
    }
  }, [isDemo])

  /** requestPermission → pushManager.subscribe(VAPID) → POST /api/push/subscribe */
  const enable = useCallback(async () => {
    if (busy) return
    setBusy(true)
    setError(null)
    try {
      const perm = await Notification.requestPermission()
      if (perm !== 'granted') {
        setState(perm === 'denied' ? 'denied' : 'disabled')
        return
      }
      const vapid = await getVapidKey()
      if (!vapid) {
        setError(t('settings.push.errorServer'))
        return
      }
      const reg = await navigator.serviceWorker.ready
      // Timeout de seguridad: si el push service del navegador no responde
      // (sin red, FCM inalcanzable…) el botón no se queda «Activando…»
      const sub = await Promise.race([
        reg.pushManager.subscribe({
          userVisibleOnly: true,
          applicationServerKey: urlBase64ToUint8Array(vapid) as BufferSource,
        }),
        new Promise<never>((_, reject) =>
          window.setTimeout(() => reject(new Error('push subscribe timeout')), 15000),
        ),
      ])
      const json = sub.toJSON()
      // #1334: el idioma efectivo (resuelto) viaja con la suscripción; el
      // server compone el push en ese idioma. 'auto' nunca se persiste: se
      // resuelve aquí a es|en|zh|ru (i18n.language ya está resuelto por el
      // detector / el ajuste del usuario).
      const ok = await postPushSubscribe({
        endpoint: sub.endpoint,
        keys: { auth: json.keys?.auth ?? '', p256dh: json.keys?.p256dh ?? '' },
        language: resolveLang(i18n.language),
      })
      if (!ok) {
        // El servidor no la guardó: baja local para no dejar estado fantasma
        await sub.unsubscribe().catch(() => false)
        setError(t('settings.push.errorServer'))
        return
      }
      setState('enabled')
      onSaved()
    } catch {
      setError(t('settings.push.errorGeneric'))
    } finally {
      setBusy(false)
    }
  }, [busy, t, i18n, onSaved])

  /** Baja local + POST /api/push/unsubscribe (best-effort: el servidor purga 404/410) */
  const disable = useCallback(async () => {
    if (busy) return
    setBusy(true)
    setError(null)
    try {
      const reg = await navigator.serviceWorker.getRegistration()
      const sub = reg ? await reg.pushManager.getSubscription() : null
      if (sub) {
        const endpoint = sub.endpoint
        await sub.unsubscribe().catch(() => false)
        await postPushUnsubscribe(endpoint)
      }
      setState('disabled')
      onSaved()
    } catch {
      setError(t('settings.push.errorGeneric'))
    } finally {
      setBusy(false)
    }
  }, [busy, t, onSaved])

  /** #1973: manda una notificación de prueba a este dispositivo. */
  const sendTest = useCallback(async () => {
    if (testState === 'busy') return
    setTestState('busy')
    setTestReason('')
    try {
      const reg = await navigator.serviceWorker.getRegistration()
      const sub = reg ? await reg.pushManager.getSubscription() : null
      if (!sub) {
        setState('disabled')
        setTestState('fail')
        setTestReason(t('settings.push.testExpired'))
        return
      }
      const result = await postPushTest(sub.endpoint)
      if (!result) {
        setTestState('fail')
        setTestReason(t('settings.push.testGeneric'))
        return
      }
      if (result.ok) {
        setTestState('ok')
        return
      }
      if (result.expired) {
        // El servidor ya borro la suscripcion: la baja local deja el
        // interruptor en off y evita reintentos contra un endpoint muerto.
        await sub.unsubscribe().catch(() => false)
        setState('disabled')
        setTestState('expired')
        onSaved()
        return
      }
      if (result.error === 'rate_limited') {
        setTestState('limited')
        return
      }
      setTestState('fail')
      setTestReason(result.reason || result.error || t('settings.push.testGeneric'))
    } catch {
      setTestState('fail')
      setTestReason(t('settings.push.testGeneric'))
    }
  }, [testState, t, onSaved])

  // #998: la activación es un check como el resto de la sección, visible en
  // todos los estados. Sin HTTPS la página no es un contexto seguro y el
  // navegador no permite suscribirse a Web Push (pushContext() ->
  // window.isSecureContext), así que el check queda deshabilitado y la nota
  // de abajo explica el porqué.
  const toggleable = state === 'enabled' || state === 'disabled'

  return (
    <div className="space-y-2">
      {state === 'loading' ? (
        <p className="text-caption text-text-muted">{t('settings.push.checking')}</p>
      ) : (
        <div className="flex items-center justify-between gap-4 py-1">
          <span className="text-sm text-text-secondary">
            {state === 'enabled' ? t('settings.push.stateOn') : t('settings.push.stateOff')}
          </span>
          {/* El aviso aparece ENCIMA del check al intentar activarlo
              (tooltip top sobre el wrapper; el Switch disabled no recibe
              hover por sí solo). */}
          <Tooltip>
            <TooltipTrigger asChild>
              <span className="inline-flex cursor-not-allowed">
                <Switch
                  checked={state === 'enabled'}
                  disabled={busy || !toggleable}
                  onCheckedChange={(v) => void (v ? enable() : disable())}
                  aria-label={t('settings.push.title')}
                />
              </span>
            </TooltipTrigger>
            {!toggleable && (
              <TooltipContent side="top" className="max-w-xs border border-border-strong bg-elevated text-text-primary">
                {t(`settings.push.${state === 'demo' ? 'demoNote' : state}`)}
              </TooltipContent>
            )}
          </Tooltip>
        </div>
      )}

      {state === 'enabled' && (
        <div className="space-y-2 pt-1">
          <button
            type="button"
            onClick={() => void sendTest()}
            disabled={testState === 'busy'}
            className="inline-flex h-9 items-center gap-2 rounded-lg border border-border bg-elevated px-3 text-sm font-medium text-text-secondary transition-colors duration-150 hover:border-accent/40 hover:text-accent disabled:opacity-50"
          >
            <Send className="h-4 w-4" strokeWidth={1.75} />
            {testState === 'busy' ? t('settings.push.testBusy') : t('settings.push.test')}
          </button>
          {testState === 'ok' && (
            <p role="status" className="rounded-lg bg-ok/10 px-3 py-2 text-caption text-ok">
              {t('settings.push.testSent')}
            </p>
          )}
          {testState === 'limited' && (
            <p role="status" className="rounded-lg bg-elevated px-3 py-2 text-caption text-text-muted">
              {t('settings.push.testRateLimited')}
            </p>
          )}
          {testState === 'expired' && (
            <p role="status" className="rounded-lg bg-warn/10 px-3 py-2 text-caption text-warn">
              {t('settings.push.testExpired')}
            </p>
          )}
          {testState === 'fail' && (
            <p role="alert" className="rounded-lg bg-danger/10 px-3 py-2 text-caption text-danger">
              {t('settings.push.testFailed', { reason: testReason })}
            </p>
          )}
        </div>
      )}

      {state === 'denied' && (
        <p className="rounded-xl bg-warn/10 px-3 py-2 text-caption leading-relaxed text-warn">
          {t('settings.push.denied')}
        </p>
      )}

      {state === 'unsupported' && (
        <p className="rounded-xl bg-elevated px-3 py-2 text-caption leading-relaxed text-text-muted">
          {t('settings.push.unsupported')}
        </p>
      )}

      {state === 'demo' && (
        <p className="rounded-xl bg-elevated px-3 py-2 text-caption leading-relaxed text-text-muted">
          {t('settings.push.demoNote')}
        </p>
      )}

      {error && (
        <p role="alert" className="mt-3 rounded-lg bg-danger/10 px-3 py-2 text-caption text-danger">
          {error}
        </p>
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------
// Modo demo (issue #4): activar/desactivar desde la UI sin reinstalar.
// El instalador ya no pregunta por demo (default BD limpia); este card es la
// vía de explorarla después. Solo visible para admin con backend real (en el
// demo local sin backend no hay .env que tocar).
// ---------------------------------------------------------------------------
function DemoCard({ onSaved }: { reduce?: boolean; onSaved: () => void }) {
  const { t } = useTranslation()
  const [serverMode, setServerMode] = useState<'demo' | 'live' | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    void (async () => {
      try {
        const res = await fetch('/api/health', { signal: AbortSignal.timeout(3000) })
        if (!res.ok) return
        const json = (await res.json()) as { mode?: string }
        if (json.mode === 'demo' || json.mode === 'live') setServerMode(json.mode)
      } catch {
        /* sin backend: el card no se muestra */
      }
    })()
  }, [])

  const switchMode = useCallback(
    async (enable: boolean) => {
      if (busy) return
      setBusy(true)
      setError(null)
      try {
        const res = await fetch('/api/demo/enable', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ enable }),
          signal: AbortSignal.timeout(15_000),
        })
        if (!res.ok) {
          setError(`${t('settings.demo.title')} — HTTP ${res.status}`)
          setBusy(false)
          return
        }
        onSaved()
        // El servidor se está reiniciando (flag .restart-me → systemd.path).
        // Recargar en unos segundos para recoger el nuevo modo.
        window.setTimeout(() => window.location.reload(), 6000)
      } catch {
        setError(`${t('settings.demo.title')} — fetch error`)
        setBusy(false)
      }
    },
    [busy, onSaved, t],
  )

  if (serverMode === null) return null

  // Switch compacto de la AdminBar (issue #118): el checkbox de la tarjeta
  // grande se sustituye por este toggle de una línea.
  return (
    <label
      className="inline-flex h-9 shrink-0 cursor-pointer items-center gap-2 rounded-xl border border-border bg-elevated px-3 text-[13px] font-medium text-text-secondary transition-colors hover:bg-hover hover:text-text-primary"
      title={t('settings.demo.caption')}
    >
      <FlaskConical className="h-4 w-4 shrink-0 text-text-muted" strokeWidth={1.75} aria-hidden="true" />
      <span className="hidden sm:inline">{t('settings.demo.title')}</span>
      <Switch
        checked={serverMode === 'demo'}
        onCheckedChange={(v) => void switchMode(v)}
        disabled={busy}
        aria-label={t('settings.demo.title')}
      />
      {busy && <span className="h-2 w-2 animate-ping-soft rounded-full bg-accent" aria-hidden="true" />}
      {error && (
        <span role="alert" className="text-caption text-danger">
          {error}
        </span>
      )}
    </label>
  )
}

// ---------------------------------------------------------------------------
// Página Ajustes `/settings` (settings.md)
// ---------------------------------------------------------------------------

/** Widget inline de "Comprobar actualizaciones" para la AdminBar. Usa los
 *  endpoints /api/update/status y /api/update/apply (misma lógica que
 *  UpdateBanner, sin banner): al pulsar comprueba y muestra estado compacto.
 *  Con readiness (issue #160): los checks previos bloquean el botón. */
interface NetPulseUpdateStatus {
  current: string
  latest: string | null
  latestMsg: string | null
  latestBody?: string | null
  commits?: { sha: string; subject: string }[] | null
  compareUrl?: string | null
  updateAvailable: boolean
  canApply: boolean
  repo: string
  updating: false | { step: string }
  readiness?: UpdateReadiness | null
  checkFailed?: boolean
  checkErr?: string
}

// checkErrText mapea el errCode crudo del updater a un motivo humano (#743).
function checkErrText(err: string | undefined, t: (k: string) => string): string {
  switch (err) {
    case 'no_token':
    case 'github_403':
      return t('settings.about.checkErrRate')
    case 'network':
    case 'timeout':
      return t('settings.about.checkErrNet')
    case 'release_pending':
      return t('settings.about.checkErrPending')
    default:
      return err || t('settings.about.checkErrNet')
  }
}

// AutoUpdatePanel (#759): programación del auto-update del propio server.
function AutoUpdatePanel() {
  const { t, i18n } = useTranslation()
  const [enabled, setEnabled] = useState(false)
  const [kind, setKind] = useState<'daily' | 'weekly' | 'monthly'>('daily')
  const [time, setTime] = useState('04:00')
  const [dow, setDow] = useState(1)
  const [dom, setDom] = useState(1)
  const [info, setInfo] = useState<{ lastRunMs?: number; lastResult?: string; nextRunMs?: number }>({})
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')

  const load = async () => {
    try {
      const res = await fetch('/api/settings/autoupdate')
      if (!res.ok) return
      const body = (await res.json()) as {
        settings: { enabled: boolean; kind: string; time: string; dayOfWeek?: number; dayOfMonth?: number }
        lastRunMs?: number
        lastResult?: string
        nextRunMs?: number
      }
      setEnabled(body.settings.enabled)
      if (body.settings.kind === 'weekly' || body.settings.kind === 'monthly') setKind(body.settings.kind)
      if (body.settings.time) setTime(body.settings.time)
      if (typeof body.settings.dayOfWeek === 'number') setDow(body.settings.dayOfWeek)
      if (typeof body.settings.dayOfMonth === 'number') setDom(body.settings.dayOfMonth)
      setInfo({ lastRunMs: body.lastRunMs, lastResult: body.lastResult, nextRunMs: body.nextRunMs })
    } catch {
      // fail-silent
    }
  }
  useEffect(() => {
    void load()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const save = async () => {
    setBusy(true)
    setErr('')
    try {
      const res = await fetch('/api/settings/autoupdate', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          enabled,
          kind,
          time,
          dayOfWeek: kind === 'weekly' ? dow : undefined,
          dayOfMonth: kind === 'monthly' ? dom : undefined,
        }),
      })
      const body = (await res.json().catch(() => ({}))) as { error?: { message?: string } }
      if (!res.ok) throw new Error(body?.error?.message ?? `HTTP ${res.status}`)
      await load()
    } catch (e) {
      setErr(String(e))
    } finally {
      setBusy(false)
    }
  }

  const dowLabel = (d: number) => new Date(2026, 8, 13 + d).toLocaleDateString(i18n.language, { weekday: 'long' })
  const resultText = (r?: string) =>
    r === 'applied'
      ? t('settings.autoupdate.resultApplied')
      : r === 'up-to-date'
        ? t('settings.autoupdate.resultUpToDate')
        : r === 'check-failed'
          ? t('settings.autoupdate.resultCheckFailed')
          : r === 'cannot-apply'
            ? t('settings.autoupdate.resultCannotApply')
            : ''

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-end gap-3">
        <label className="flex flex-col gap-1">
          <span className="flex items-center gap-1 text-caption text-text-muted">
            {t('settings.autoupdate.mode')}
            <InfoTip text={t('settings.autoupdate.hint')} />
          </span>
          <select
            value={enabled ? kind : 'off'}
            onChange={(ev) => {
              const v = ev.target.value
              setEnabled(v !== 'off')
              if (v === 'daily' || v === 'weekly' || v === 'monthly') setKind(v)
            }}
            className="h-9 rounded-lg border border-border bg-canvas px-3 text-sm text-text-primary"
          >
            <option value="off">{t('settings.autoupdate.off')}</option>
            <option value="daily">{t('settings.autoupdate.daily')}</option>
            <option value="weekly">{t('settings.autoupdate.weekly')}</option>
            <option value="monthly">{t('settings.autoupdate.monthly')}</option>
          </select>
        </label>
        {enabled && kind === 'weekly' && (
          <label className="flex flex-col gap-1">
            <span className="text-caption text-text-muted">{t('settings.autoupdate.dayOfWeek')}</span>
            <select
              value={dow}
              onChange={(ev) => setDow(Number(ev.target.value))}
              className="h-9 rounded-lg border border-border bg-canvas px-3 text-sm text-text-primary"
            >
              {[1, 2, 3, 4, 5, 6, 0].map((d) => (
                <option key={d} value={d}>
                  {dowLabel(d)}
                </option>
              ))}
            </select>
          </label>
        )}
        {enabled && kind === 'monthly' && (
          <label className="flex flex-col gap-1">
            <span className="text-caption text-text-muted">{t('settings.autoupdate.dayOfMonth')}</span>
            <select
              value={dom}
              onChange={(ev) => setDom(Number(ev.target.value))}
              className="h-9 rounded-lg border border-border bg-canvas px-3 text-sm text-text-primary"
            >
              {Array.from({ length: 31 }, (_, i) => i + 1).map((d) => (
                <option key={d} value={d}>
                  {d}
                </option>
              ))}
            </select>
          </label>
        )}
        {enabled && (
          <label className="flex flex-col gap-1">
            <span className="text-caption text-text-muted">{t('settings.autoupdate.time')}</span>
            <input
              type="time"
              value={time}
              onChange={(ev) => setTime(ev.target.value)}
              className="h-9 rounded-lg border border-border bg-canvas px-3 text-sm text-text-primary"
            />
          </label>
        )}
        <button
          type="button"
          onClick={() => void save()}
          disabled={busy}
          className="inline-flex h-9 items-center gap-2 rounded-lg bg-accent px-4 text-sm font-medium text-canvas transition-colors hover:bg-accent/90 disabled:opacity-50"
        >
          {busy ? t('common.loading') : t('common.save')}
        </button>
      </div>

      {err && <p className="text-sm text-danger">{err}</p>}

      {enabled && info.nextRunMs != null && (
        <p className="text-sm text-text-secondary">
          {t('settings.autoupdate.next')}: {new Date(info.nextRunMs).toLocaleString()}
        </p>
      )}
      {info.lastResult && (
        <p className="text-sm text-text-secondary">
          {t('settings.autoupdate.last')}: {resultText(info.lastResult)}
          {info.lastRunMs ? ` (${new Date(info.lastRunMs).toLocaleString()})` : ''}
        </p>
      )}
    </div>
  )
}

function UpdateCheckInline() {
  const { t } = useTranslation()
  const [status, setStatus] = useState<NetPulseUpdateStatus | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState(false)
  const [dialogOpen, setDialogOpen] = useState(false)

  const check = async () => {
    setBusy(true)
    setError(false)
    try {
      // #795: el botón debe FORZAR un chequeo fresco contra GitHub. Leer solo
      // /api/update/status devuelve el resultado del último check (arranque o
      // tick de 24 h) y puede decir "up to date" con una release ya publicada.
      let res = await fetch('/api/update/check', { method: 'POST' })
      if (!res.ok) res = await fetch('/api/update/status')
      if (!res.ok) throw new Error('status')
      const data = (await res.json()) as NetPulseUpdateStatus
      setStatus(data)
      if (data.updateAvailable && data.latest) notifyBanner(data.latest)
    } catch {
      setError(true)
    } finally {
      setBusy(false)
    }
  }

  // Al cerrar el asistente: refrescar el estado (issue #280).
  const handleDialogChange = useCallback(
    (open: boolean) => {
      setDialogOpen(open)
      if (!open) void check()
    },
    [],
  )

  const ready = status?.readiness ? status.readiness.ready : true

  return (
    <div className="flex flex-col gap-1">
      {status?.updateAvailable && status.latest ? (
        status.canApply ? (
          <button
            type="button"
            onClick={() => setDialogOpen(true)}
            disabled={!ready}
            className="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-xl border border-accent bg-accent-soft px-3 text-[13px] font-medium text-accent transition-colors hover:brightness-105 disabled:cursor-not-allowed disabled:opacity-60"
          >
            <Download className="h-4 w-4 shrink-0" strokeWidth={1.75} aria-hidden="true" />
            <span className="hidden sm:inline">{t('update.button')}</span>
          </button>
        ) : (
          <a
            href={`https://github.com/${status.repo || 'gnacho/netpulse'}/releases`}
            target="_blank"
            rel="noreferrer"
            className="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-xl border border-border bg-elevated px-3 text-[13px] font-medium text-text-primary transition-colors hover:bg-hover"
          >
            <ExternalLink className="h-4 w-4 shrink-0" strokeWidth={1.75} aria-hidden="true" />
            <span className="hidden sm:inline">{t('update.getRelease')}</span>
          </a>
        )
      ) : (
        <button
          type="button"
          onClick={() => void check()}
          disabled={busy}
          className="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-xl border border-border bg-elevated px-3 text-[13px] font-medium text-text-secondary transition-colors hover:bg-hover hover:text-text-primary disabled:opacity-60"
        >
          <RefreshCw className={`h-4 w-4 shrink-0 ${busy ? 'animate-spin' : ''}`} strokeWidth={1.75} aria-hidden="true" />
          <span className="hidden sm:inline">{t('settings.about.checkUpdates')}</span>
        </button>
      )}
      {status?.updateAvailable && status.latest ? (
        <span className="text-[10px] font-medium text-accent">
          {t('settings.about.updateAvailable', { version: status.latest })}
        </span>
      ) : status?.checkFailed ? (
        <span role="alert" className="text-[10px] font-medium text-warn">
          {t('settings.about.checkFailed', { reason: checkErrText(status.checkErr, t) })}
        </span>
      ) : status?.updateAvailable === false ? (
        <span className="text-[10px] font-medium text-ok">{t('settings.about.upToDateShort')}</span>
      ) : error ? (
        <span role="alert" className="text-[10px] font-medium text-rose-500">
          {t('settings.about.updateError')}
        </span>
       ) : null}
      {status?.updateAvailable && status.canApply && status.readiness && (
        <div className="mt-2 w-[260px]">
          <ReadinessPanel readiness={status.readiness} compact />
        </div>
      )}
      <UpdateDialog open={dialogOpen} onOpenChange={handleDialogChange} initialStatus={status} />
    </div>
  )
}

/** Historial de actualizaciones (issue #159): tabla con los últimos applies
 *  (SHA from→to, fecha, estado, duración) servida por GET /api/updates/history. */
interface UpdateHistoryRow {
  id: number
  ts: number
  action: string
  channel: string
  versionFrom?: string
  versionTo?: string
  initiatedBy: string
  status: string
  durationMs?: number
  error?: string
}

function UpdateHistoryCard() {
  const { t } = useTranslation()
  const [rows, setRows] = useState<UpdateHistoryRow[] | null>(null)
  const [failed, setFailed] = useState(false)
  const [open, setOpen] = useState(false)

  const load = useCallback(async () => {
    setFailed(false)
    try {
      const res = await fetch('/api/updates/history')
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      const json = (await res.json()) as { history?: UpdateHistoryRow[] }
      setRows(json.history ?? [])
    } catch {
      setFailed(true)
    }
  }, [])

  useEffect(() => { void load() }, [load])

  const statusLabel = (s: string) =>
    s === 'success' ? t('update.history.success') : s === 'failed' ? t('update.history.failed') : t('update.history.running')
  const statusCls = (s: string) =>
    s === 'success' ? 'text-ok' : s === 'failed' ? 'text-rose-500' : 'text-amber-600 dark:text-amber-400'

  const downloadLog = () => {
    if (!rows) return
    const lines = ['# NetPulse - historial de actualizaciones', '# exportado ' + new Date().toISOString(), '', 'fecha\tdesde\thasta\tiniciado_por\tduracion\testado\terror', ...rows.map((r) => [new Date(r.ts).toISOString(), r.versionFrom ?? '', r.versionTo ?? '', r.initiatedBy ?? '', r.durationMs != null ? (r.durationMs / 1000).toFixed(1) + 's' : '', r.status, r.status === 'failed' ? (r.error ?? '') : ''].join('\t'))]
    const blob = new Blob([lines.join('\n')], { type: 'text/plain' })
    const a = document.createElement('a')
    a.href = URL.createObjectURL(blob)
    a.download = 'netpulse-historial-actualizaciones.log'
    a.click()
    URL.revokeObjectURL(a.href)
  }

  const count = rows?.length ?? 0
  const last = rows && rows[0] ? rows[0] : null

  return (
    <div className="rounded-2xl border border-border bg-surface p-4 md:p-5">
      <div className="flex w-full items-center justify-between gap-3 text-left">
        <button
          type="button"
          onClick={() => setOpen((v) => !v)}
          aria-expanded={open}
          aria-controls="update-history-details"
          className="flex min-w-0 flex-1 items-center gap-2 text-left"
        >
          <History className="h-4 w-4 shrink-0 text-accent" strokeWidth={1.75} aria-hidden="true" />
          <div className="min-w-0">
            <h3 className="text-sm font-semibold text-text-primary">{t('update.history.title')}</h3>
            <p className="text-xs text-text-muted">
              {rows === null
                ? t(failed ? 'common.loadError' : 'settings.about.checking')
                : last
                  ? t('update.history.summary', { count, date: relTimeFromTs(last.ts) ?? new Date(last.ts).toLocaleString(), status: statusLabel(last.status) })
                  : t('update.history.empty')}
            </p>
          </div>
        </button>
        <span className="flex shrink-0 items-center gap-2">
          <button
            type="button"
            onClick={downloadLog}
            disabled={!rows || rows.length === 0}
            className="inline-flex items-center gap-1.5 rounded-lg border border-border bg-elevated px-3 py-1.5 text-xs font-medium text-text-secondary transition-colors duration-150 hover:border-accent/40 hover:text-accent disabled:cursor-not-allowed disabled:opacity-50"
          >
            <Download className="h-3.5 w-3.5" strokeWidth={1.75} />
            {t('update.history.download')}
          </button>
          <button
            type="button"
            onClick={() => setOpen((v) => !v)}
            aria-label={t('update.history.title')}
            aria-expanded={open}
            aria-controls="update-history-details"
            className="flex h-8 w-8 items-center justify-center rounded-lg text-text-muted transition-colors duration-150 hover:text-text-primary"
          >
            <ChevronDown className={cn('h-4 w-4 transition-transform duration-200', open && 'rotate-180')} strokeWidth={2} aria-hidden="true" />
          </button>
        </span>
      </div>

      {open && (
        <div className="mt-3" id="update-history-details">
          {failed ? (
            <LoadError onRetry={() => void load()} />
          ) : rows === null ? (
            <p className="text-xs text-text-muted">{t('settings.about.checking')}</p>
          ) : rows.length === 0 ? (
            <p className="text-xs text-text-secondary">{t('update.history.empty')}</p>
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full min-w-[540px] text-left text-xs">
                <thead>
                  <tr className="border-b border-border text-text-muted">
                    <th className="py-2 pr-3 font-medium">{t('update.history.date')}</th>
                    <th className="py-2 pr-3 font-medium">{t('update.history.from')}</th>
                    <th className="py-2 pr-3 font-medium">{t('update.history.to')}</th>
                    <th className="py-2 pr-3 font-medium">{t('update.history.initiatedBy')}</th>
                    <th className="py-2 pr-3 font-medium">{t('update.history.duration')}</th>
                    <th className="py-2 font-medium">{t('update.history.status')}</th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((r) => (
                    <tr key={r.id} className="border-b border-border/60 last:border-0">
                      <td className="whitespace-nowrap py-2 pr-3 text-text-secondary">
                        {relTimeFromTs(r.ts) ?? new Date(r.ts).toLocaleString()}
                      </td>
                      <td className="py-2 pr-3 font-mono text-text-primary">{r.versionFrom ?? '—'}</td>
                      <td className="py-2 pr-3 font-mono text-text-primary">{r.versionTo ?? '—'}</td>
                      <td className="py-2 pr-3 text-text-secondary">{r.initiatedBy || '—'}</td>
                      <td className="py-2 pr-3 text-text-secondary">
                        {r.durationMs != null ? `${(r.durationMs / 1000).toFixed(1)} s` : '—'}
                      </td>
                      <td className="py-2">
                        <span className={cn('font-semibold', statusCls(r.status))}>{statusLabel(r.status)}</span>
                        {/* Solo en los fallos: un éxito también guarda un código ahí (restarted_by_update). */}
                        {r.status === 'failed' && r.error && (
                          <p className="mt-0.5 max-w-xs text-text-muted" title={r.error}>{updateErrorText(t, r.error)}</p>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      )}
    </div>
  )
}

function AdoptionCard() {
  const { t } = useTranslation()
  const [data, setData] = useState<{ token: string; server_fp: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const [copied, setCopied] = useState<string | null>(null)
  const [reveal, setReveal] = useState(false)
  const [confirmRotate, setConfirmRotate] = useState(false)

  const fetchToken = async () => {
    setBusy(true)
    try {
      const res = await fetch('/api/pairing/token')
      if (res.ok) setData(await res.json())
    } catch { /* ignore */ } finally { setBusy(false) }
  }

  useEffect(() => { void fetchToken() }, [])

  const rotate = async () => {
    setBusy(true)
    try {
      const res = await fetch('/api/pairing/rotate', { method: 'POST' })
      if (res.ok) setData(await res.json())
    } catch { /* ignore */ } finally { setBusy(false) }
  }

  const copy = (val: string, label: string) => {
    void copyToClipboard(val).then((ok) => {
      if (ok) {
        setCopied(label)
        setTimeout(() => setCopied(null), 2000)
      }
    })
  }

  if (!data?.token) return null

  // Máscara: solo los últimos 4 caracteres visibles (issue #145). El token
  // completo se copia sin necesidad de revelarlo.
  const masked = `••••••••••••${data.token.slice(-4)}`

  return (
    <div className="rounded-xl border border-border bg-surface p-4">
      <div className="mb-3 flex items-center gap-2">
        <Wifi className="h-4 w-4 text-accent" strokeWidth={1.75} aria-hidden="true" />
        <h3 className="text-sm font-semibold text-text-primary">{t('settings.adoption.title')}</h3>
        <InfoTip text={t('settings.adoption.hint')} />
      </div>

      <div className="space-y-2">
        <div className="flex items-center gap-2">
          <code className="flex-1 truncate rounded-lg bg-elevated px-2.5 py-1.5 font-mono text-xs text-text-primary">
            {reveal ? data.token : masked}
          </code>
          <button
            type="button"
            onClick={() => setReveal((v) => !v)}
            aria-label={reveal ? t('settings.adoption.hide') : t('settings.adoption.reveal')}
            title={reveal ? t('settings.adoption.hide') : t('settings.adoption.reveal')}
            className="rounded-lg border border-border px-2 py-1.5 text-text-secondary hover:bg-hover"
          >
            {reveal ? <EyeOff className="h-3.5 w-3.5" strokeWidth={1.75} /> : <Eye className="h-3.5 w-3.5" strokeWidth={1.75} />}
          </button>
          <button type="button" onClick={() => copy(data.token, 'token')} className="rounded-lg border border-border px-2 py-1.5 text-xs text-text-secondary hover:bg-hover" title={t('common.copy')}>
            <Copy className="h-3.5 w-3.5" strokeWidth={1.75} />
          </button>
          {copied === 'token' && <span className="text-[10px] text-ok">✓</span>}
          <button
            type="button"
            onClick={() => setConfirmRotate(true)}
            disabled={busy}
            className="inline-flex shrink-0 items-center gap-1.5 rounded-lg border border-border bg-elevated px-3 py-1.5 text-xs font-medium text-text-secondary transition-colors hover:bg-hover disabled:opacity-60"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${busy ? 'animate-spin' : ''}`} strokeWidth={1.75} />
            {t('settings.adoption.rotate')}
          </button>
        </div>

        {data.server_fp && (
          <div className="flex items-center gap-2">
            <code className="flex-1 truncate rounded-lg bg-elevated px-2.5 py-1.5 font-mono text-xs text-text-primary">{data.server_fp}</code>
            <button type="button" onClick={() => copy(data.server_fp, 'fp')} className="rounded-lg border border-border px-2 py-1.5 text-xs text-text-secondary hover:bg-hover" title={t('common.copy')}>
              <Copy className="h-3.5 w-3.5" strokeWidth={1.75} />
            </button>
            {copied === 'fp' && <span className="text-[10px] text-ok">✓</span>}
          </div>
        )}
      </div>

      {/* Confirmación de rotación (issue #145): invalida todos los pairings
          pendientes, no puede ser un clic suelto. */}
      <AlertDialog open={confirmRotate} onOpenChange={setConfirmRotate}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('settings.adoption.rotateTitle')}</AlertDialogTitle>
            <AlertDialogDescription>{t('settings.adoption.rotateDesc')}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('settings.users.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                setConfirmRotate(false)
                void rotate()
              }}
              className="bg-danger text-canvas hover:bg-danger/90"
            >
              {t('settings.adoption.rotateConfirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}


// ---------------------------------------------------------------------------
// Rediseño columna única (mockup v3): etiqueta de sección con línea
// ---------------------------------------------------------------------------

function SectionLabel({ children }: { children: React.ReactNode }) {
  return (
    <div className="flex scroll-mt-32 items-center gap-3">
      <h2 className="font-display text-xs font-semibold uppercase tracking-[0.12em] text-text-muted">
        {children}
      </h2>
      <span className="h-px flex-1 bg-border" aria-hidden="true" />
    </div>
  )
}

interface SettingsIndexItem {
  href: string
  label: string
  /** Sección visible solo con backend real (no demo). */
  adminOnly?: boolean
}

/** Índice sticky de la página (scroll-spy). Las secciones se anclan por id. */
function SettingsIndex({ items }: { items: SettingsIndexItem[] }) {
  const { t } = useTranslation()
  const [active, setActive] = useState<string>(items[0]?.href ?? '')
  useEffect(() => {
    const observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.isIntersecting) setActive(`#${entry.target.id}`)
        }
      },
      // La sección "activa" es la que cruza la franja central del viewport.
      { rootMargin: '-20% 0px -65% 0px', threshold: 0 },
    )
    for (const item of items) {
      const el = document.getElementById(item.href.slice(1))
      if (el) observer.observe(el)
    }
    return () => observer.disconnect()
  }, [items])

  const go = (e: React.MouseEvent<HTMLAnchorElement>, href: string) => {
    e.preventDefault()
    const el = document.getElementById(href.slice(1))
    if (!el) return
    el.scrollIntoView({ behavior: 'smooth', block: 'start' })
    // Corrige el ancla tras el scrollIntoView sin CSS scroll-margin.
    const topbar = 56 + 8
    const y = el.getBoundingClientRect().top + window.scrollY - topbar
    window.scrollTo({ top: Math.max(0, y), behavior: 'smooth' })
    setActive(href)
    history.replaceState(null, '', href)
  }

  return (
    <nav
      aria-label={t('settings.sections.label')}
      className="sticky top-14 z-20 -mx-4 mt-5 border-b border-border bg-canvas/85 px-4 py-2 backdrop-blur-md md:-mx-6 md:px-6"
    >
      <div className="flex gap-1.5 overflow-x-auto pb-0.5">
        {items.map((item) => (
          <a
            key={item.href}
            href={item.href}
            onClick={(e) => go(e, item.href)}
            className={cn(
              'shrink-0 rounded-full px-3 py-1 text-xs font-medium transition-colors duration-150',
              active === item.href
                ? 'bg-accent-soft text-accent'
                : 'text-text-secondary hover:bg-hover hover:text-text-primary',
            )}
          >
            {item.label}
          </a>
        ))}
      </div>
    </nav>
  )
}

export default function Settings() {
  const { t, i18n } = useTranslation()
  const reduce = useReducedMotion() ?? false
  const { devices, wan, isDemo, refresh: refreshOverview } = useNetPulse()
  const auth = useAuth()
  // La cabecera de "Acerca de" muestra la versión que corre el server, como el
  // sello del sidebar. package.json no se versiona en cada release y se había
  // quedado en 2.50.0 (#2516): solo vale de respaldo si /api/health no contesta.
  const serverVersion = useServerVersion()
  const [adminPanel, setAdminPanel] = useState<'users' | 'backups' | 'autoupdate' | null>(null)
  const [logoutError, setLogoutError] = useState<string | null>(null)

  // ——— Orquestación (issue #121): toggle opt-in en la AdminBar ———
  const [orchOn, setOrchOn] = useState(false)
  const [orchBusy, setOrchBusy] = useState(false)
  const orchTouched = useRef(false)
  useEffect(() => {
    let alive = true
    void fetch('/api/settings/orchestration')
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (alive && d && !orchTouched.current) setOrchOn(!!d.enabled)
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [])
  const toggleOrchestration = useCallback(async (enabled: boolean) => {
    orchTouched.current = true
    setOrchOn(enabled)
    setOrchBusy(true)
    try {
      const res = await fetch('/api/settings/orchestration', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ enabled }),
      })
      if (!res.ok) {
        setOrchOn(!enabled)
        return
      }
      refreshOverview() // el overview propaga el flag → el nav se actualiza
    } finally {
      setOrchBusy(false)
    }
  }, [refreshOverview])

  // ——— Language ———
  // With no explicit choice the panel runs in English (see i18n.ts), so the
  // selector shows English rather than "Auto": it has to say what is
  // actually happening. Picking "Auto" here still goes back to following
  // the browser, and every choice is persisted.
  const [lang, setLang] = useState<LangChoice>(() => {
    const raw = localStorage.getItem('netpulse-lang')
    return isLangChoice(raw) ? raw : DEFAULT_LANG
  })
  const setLanguage = useCallback((v: LangChoice) => {
    setLang(v)
    localStorage.setItem('netpulse-lang', v)
    if (v === 'auto') {
      localStorage.removeItem('i18nextLng')
      i18n.services.languageDetector.detect()
      void i18n.changeLanguage()
      localStorage.removeItem('i18nextLng')
    } else {
      void i18n.changeLanguage(v)
    }
    // Fuente de verdad: users.language en el backend (modo live)
    if (!isDemo) {
      void fetch('/api/users/me/language', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ language: v }),
      }).catch(() => undefined)
    }
  }, [i18n, isDemo])

  // ——— Toast "Preferencias guardadas" ———
  const [toastKey, setToastKey] = useState<number | null>(null)
  const toastTimer = useRef<number | undefined>(undefined)
  const notify = useCallback(() => {
    window.clearTimeout(toastTimer.current)
    setToastKey(Date.now())
    toastTimer.current = window.setTimeout(() => setToastKey(null), 1800)
  }, [])
  useEffect(() => () => window.clearTimeout(toastTimer.current), [])

  // ——— Cambio de la propia contraseña (Mi sesión) ———
  const [showPwdForm, setShowPwdForm] = useState(false)
  const [pwCurrent, setPwCurrent] = useState('')
  const [pwNew, setPwNew] = useState('')
  const [pwConfirm, setPwConfirm] = useState('')
  const [pwRevokeTokens, setPwRevokeTokens] = useState(false)
  const [tokensVersion, setTokensVersion] = useState(0) // remounts the token list
  const [pwBusy, setPwBusy] = useState(false)
  const [pwError, setPwError] = useState<string | null>(null)
  const [pwChanged, setPwChanged] = useState(false)

  const submitOwnPassword = useCallback(async () => {
    if (pwBusy || !pwCurrent || pwNew.length < 10 || pwNew !== pwConfirm) return
    setPwBusy(true)
    setPwError(null)
    setPwChanged(false)
    try {
      const res = await fetch('/api/auth/password', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ current: pwCurrent, password: pwNew, revokeTokens: pwRevokeTokens }),
      })
      if (!res.ok) {
        const body = (await res.json().catch(() => null)) as { message?: string } | null
        throw new Error(body?.message ?? t('settings.session.pwError'))
      }
      setPwChanged(true)
      setPwCurrent('')
      setPwNew('')
      setPwConfirm('')
      if (pwRevokeTokens) setTokensVersion((v) => v + 1)
      setPwRevokeTokens(false)
      notify()
    } catch (err) {
      setPwError(err instanceof Error ? err.message : t('settings.session.pwError'))
    } finally {
      setPwBusy(false)
    }
  }, [pwBusy, pwCurrent, pwNew, pwConfirm, pwRevokeTokens, t, notify])

  // ——— Nombre para el saludo del Resumen (SPEC-65 D65-5/7d) ———
  const [nameDraft, setNameDraft] = useState('')
  const [nameBaseline, setNameBaseline] = useState('')
  const [nameBusy, setNameBusy] = useState(false)
  const [nameError, setNameError] = useState<string | null>(null)
  // Patrón shared-shell (#119): el nombre es texto clickable; al editar se
  // muestra un input inline con ✓/✕.
  const [editingName, setEditingName] = useState(false)
  useEffect(() => {
    let v = auth?.displayName ?? ''
    if (isDemo) {
      try {
        v = localStorage.getItem('netpulse-displayname') ?? v
      } catch {
        /* modo privado */
      }
    }
    setNameBaseline(v)
    setNameDraft(v)
  }, [isDemo, auth?.displayName])

  const saveDisplayName = useCallback(async () => {
    const v = nameDraft.trim()
    if (nameBusy || v === nameBaseline) return
    setNameBusy(true)
    setNameError(null)
    if (isDemo) {
      try {
        localStorage.setItem('netpulse-displayname', v)
      } catch {
        /* modo privado */
      }
      window.dispatchEvent(new Event('netpulse-auth-refresh'))
      setNameBaseline(v)
      setNameDraft(v)
      setNameBusy(false)
      notify()
      return
    }
    try {
      const res = await fetch('/api/users/me/display-name', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ displayName: v }),
      })
      if (res.status === 404 || res.status === 405) {
        // Endpoint aún no desplegado: fallback local (mismo almacén que el demo)
        try {
          localStorage.setItem('netpulse-displayname', v)
        } catch {
          /* modo privado */
        }
      } else if (!res.ok && res.status !== 204) {
        throw new Error(`HTTP ${res.status}`)
      }
      window.dispatchEvent(new Event('netpulse-auth-refresh'))
      setNameBaseline(v)
      setNameDraft(v)
      notify()
    } catch {
      setNameError(t('settings.users.errorGeneric'))
    } finally {
      setNameBusy(false)
    }
  }, [nameDraft, nameBaseline, nameBusy, isDemo, notify, t])


  // ——— Tema (compatible con ThemeToggle: 'netpulse-theme' = light|dark) ———
  const [mode, setMode] = useStoredState<ThemeMode>(
    'netpulse-theme-mode',
    typeof localStorage !== 'undefined' && localStorage.getItem('netpulse-theme') === 'light' ? 'light' : 'dark',
  )
  const [resolvedLight, setResolvedLight] = useState(false)
  useEffect(() => {
    const mq = window.matchMedia('(prefers-color-scheme: light)')
    const apply = () => {
      const light = mode === 'light' || (mode === 'system' && mq.matches)
      document.documentElement.classList.toggle('light', light)
      document.documentElement.classList.toggle('dark', !light)
      try {
        localStorage.setItem('netpulse-theme', light ? 'light' : 'dark')
      } catch {
        /* noop */
      }
      setResolvedLight(light)
    }
    apply()
    if (mode !== 'system') return
    mq.addEventListener('change', apply)
    return () => mq.removeEventListener('change', apply)
  }, [mode])

  // ——— Paleta completa (canvas, surface, accent, semantic...) ———
  const [paletteId, setPaletteId] = useStoredState<PaletteId>('netpulse-palette', 'netpulse')
  useEffect(() => {
    const palette = PALETTES.find((x) => x.id === paletteId) ?? PALETTES[0]!
    const vars = resolvedLight ? palette.light : palette.dark
    const root = document.documentElement
    for (const [key, value] of Object.entries(vars)) {
      root.style.setProperty(`--${key}`, value)
    }
    root.setAttribute('data-palette', paletteId)
  }, [paletteId, resolvedLight])

  // ——— Densidad (compacta ≈ −15 % de tamaños/paddings vía rem) ———
  const [density, setDensity] = useStoredState<'comoda' | 'compacta'>('netpulse-density', 'comoda')
  useEffect(() => {
    document.documentElement.style.fontSize = density === 'compacta' ? '13.5px' : ''
    return () => {
      document.documentElement.style.fontSize = ''
    }
  }, [density])

  // ——— Reducir animaciones (fuerza las reglas de prefers-reduced-motion) ———
  const [reduceMotion, setReduceMotion] = useStoredState('netpulse-reduce-motion', false)
  useEffect(() => {
    const STYLE_ID = 'netpulse-reduce-motion-style'
    if (reduceMotion && !document.getElementById(STYLE_ID)) {
      const el = document.createElement('style')
      el.id = STYLE_ID
      el.textContent =
        'html.reduce-motion *,html.reduce-motion *::before,html.reduce-motion *::after{animation-duration:0.01ms !important;animation-iteration-count:1 !important;transition-duration:0.01ms !important;scroll-behavior:auto !important}'
      document.head.appendChild(el)
    }
    document.documentElement.classList.toggle('reduce-motion', reduceMotion)
  }, [reduceMotion])

  // ——— Datos y umbrales ———
  const [units, setUnits] = useStoredState<'mbps' | 'mbs'>('netpulse-units', 'mbps')
  const [tempUnit, setTempUnit] = useTempUnit()
  const [decimalEs, setDecimalEs] = useStoredState('netpulse-decimal-es', true)
  const [refresh, setRefresh] = useStoredState<'3' | '5' | '10' | '0'>('netpulse-refresh', '3')
  const [signalT, setSignalTState] = useState(-70)
  const [latencyT, setLatencyT] = useStoredState('netpulse-th-latency', 50)
  // #1452: margen de histéresis y muestras consecutivas de la
  // auto-resolución de la alerta de señal débil. Mismo ámbito server-wide
  // que el umbral (kv via /api/settings/thresholds); en demo degradan a
  // localStorage como el umbral.
  const [weakHystT, setWeakHystTState] = useState(3)
  const [weakSamplesT, setWeakSamplesTState] = useState(3)

  // #904: el umbral de señal es server-wide (kv alerts.weak_signal_dbm):
  // alimenta la alerta "Señal débil" y es el mismo para todos los clientes.
  // En demo no hay API: se degrada a localStorage. Guardado con debounce
  // mínimo (al soltar el slider) via PUT.
  useEffect(() => {
    if (isDemo) {
      try {
        const raw = localStorage.getItem('netpulse-th-signal')
        const n = raw !== null ? (JSON.parse(raw) as number) : -70
        if (Number.isFinite(n)) setSignalTState(n)
      } catch {
        /* valor por defecto */
      }
      return
    }
    let cancelled = false
    fetch('/api/settings/thresholds')
      .then((r) => (r.ok ? r.json() : null))
      .then((j) => {
        if (!cancelled && j && typeof j.weakSignalDbm === 'number') setSignalTState(j.weakSignalDbm)
      })
      .catch(() => {})
    return () => {
      cancelled = true
    }
  }, [isDemo])

  const setSignalT = useCallback(
    (v: number) => {
      setSignalTState(v)
      if (isDemo) {
        try {
          localStorage.setItem('netpulse-th-signal', JSON.stringify(v))
        } catch {
          /* modo privado */
        }
        return
      }
      void fetch('/api/settings/thresholds', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ weakSignalDbm: v }),
      }).catch(() => {})
    },
    [isDemo],
  )

  useEffect(() => {
    if (isDemo) {
      try {
        const h = localStorage.getItem('netpulse-th-weak-hyst')
        const hn = h !== null ? (JSON.parse(h) as number) : 3
        if (Number.isFinite(hn)) setWeakHystTState(hn)
        const s = localStorage.getItem('netpulse-th-weak-samples')
        const sn = s !== null ? (JSON.parse(s) as number) : 3
        if (Number.isFinite(sn)) setWeakSamplesTState(sn)
      } catch {
        /* valor por defecto */
      }
      return
    }
    let cancelled = false
    fetch('/api/settings/thresholds')
      .then((r) => (r.ok ? r.json() : null))
      .then((j) => {
        if (cancelled || !j) return
        if (typeof j.weakSignalHysteresisDbm === 'number') setWeakHystTState(j.weakSignalHysteresisDbm)
        if (typeof j.weakSignalResolveSamples === 'number') setWeakSamplesTState(j.weakSignalResolveSamples)
      })
      .catch(() => {})
    return () => {
      cancelled = true
    }
  }, [isDemo])

  const setWeakHyst = useCallback(
    (v: number) => {
      setWeakHystTState(v)
      if (isDemo) {
        try {
          localStorage.setItem('netpulse-th-weak-hyst', JSON.stringify(v))
        } catch {
          /* modo privado */
        }
        return
      }
      void fetch('/api/settings/thresholds', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ weakSignalHysteresisDbm: v }),
      }).catch(() => {})
    },
    [isDemo],
  )

  const setWeakSamples = useCallback(
    (v: number) => {
      setWeakSamplesTState(v)
      if (isDemo) {
        try {
          localStorage.setItem('netpulse-th-weak-samples', JSON.stringify(v))
        } catch {
          /* modo privado */
        }
        return
      }
      void fetch('/api/settings/thresholds', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ weakSignalResolveSamples: v }),
      }).catch(() => {})
    },
    [isDemo],
  )

  const weakCount = devices.filter((d) => d.signalDbm !== null && d.signalDbm < signalT).length
  const latencyHot = wan.latencyMs > latencyT
  const previewScore = Math.max(
    40,
    Math.min(100, 100 - weakCount * 2 - (latencyHot ? 6 : 0)),
  )

  // ——— Notificaciones visuales ———
  const [navBadge, setNavBadge] = useStoredState('netpulse-notif-badge', true)
  const [pulseDots, setPulseDots] = useStoredState('netpulse-notif-pulse', true)
  const [sound, setSound] = useStoredState('netpulse-notif-sound', false)
  const [waveKey, setWaveKey] = useState(0)

  // ——— PWA install ———
  const [deferred, setDeferred] = useState<BeforeInstallPromptEvent | null>(null)
  const [installed, setInstalled] = useState<boolean>(
    () =>
      window.matchMedia('(display-mode: standalone)').matches ||
      (navigator as unknown as { standalone?: boolean }).standalone === true,
  )
  const [confettiKey, setConfettiKey] = useState(0)
  const isIOS = useMemo(
    () =>
      /iPad|iPhone|iPod/.test(navigator.userAgent) ||
      (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1),
    [],
  )
  useEffect(() => {
    const onPrompt = (e: Event) => {
      e.preventDefault()
      setDeferred(e as BeforeInstallPromptEvent)
    }
    const onInstalled = () => {
      setInstalled(true)
      setConfettiKey((k) => k + 1)
    }
    window.addEventListener('beforeinstallprompt', onPrompt)
    window.addEventListener('appinstalled', onInstalled)
    return () => {
      window.removeEventListener('beforeinstallprompt', onPrompt)
      window.removeEventListener('appinstalled', onInstalled)
    }
  }, [])

  const install = async () => {
    if (!deferred) return
    await deferred.prompt()
    const choice = await deferred.userChoice
    if (choice.outcome === 'accepted') {
      setInstalled(true)
      setConfettiKey((k) => k + 1)
    }
    setDeferred(null)
  }

  // ——— Índice de secciones (rediseño v3): estable entre renders ———
  const settingsIndexItems = useMemo(
    () => [
      { href: '#sec-personalizacion', label: t('settings.sections.personalization') },
      { href: '#sec-servicios', label: t('settings.sections.services') },
      { href: '#sec-notificaciones', label: t('settings.sections.notifications') },
      ...(!isDemo && auth?.role === 'admin'
        ? [
            { href: '#sec-red', label: t('settings.sections.network') },
            { href: '#sec-cuenta', label: t('settings.sections.account') },
            { href: '#sec-admin', label: t('settings.sections.administration') },
          ]
        : []),
      { href: '#sec-acerca', label: t('settings.sections.about') },
    ],
    [t, isDemo, auth?.role],
  )

  return (
    <div className="w-full">
      {/* ① Page header */}
      <nav aria-label={t('common.breadcrumb')} className="mb-1 flex items-center gap-1 text-caption text-text-muted">
        <Link to="/" className="transition-colors hover:text-accent">{t('common.home')}</Link>
        <ChevronRight className="h-3 w-3" strokeWidth={1.75} aria-hidden />
        <span className="text-text-secondary">{t('nav.settings')}</span>
      </nav>
      <motion.p
        initial={reduce ? false : { opacity: 0 }}
        animate={{ opacity: 1 }}
        transition={{ duration: 0.3, delay: reduce ? 0 : 0.15 }}
        className="mt-0.5 text-caption text-text-muted"
      >
        {t('settings.subtitle')}
      </motion.p>

      {/* Modo demo: Ajustes en solo lectura — no se puede cambiar la configuración de la red */}
      {isDemo && (
        <motion.div
          initial={reduce ? false : { opacity: 0, y: 8 }}
          animate={{ opacity: 1, y: 0 }}
          transition={{ duration: 0.3, delay: reduce ? 0 : 0.2 }}
          className="mt-4 flex items-start gap-2.5 rounded-xl border border-warn/30 bg-warn/10 px-4 py-3 text-caption leading-relaxed text-warn"
          role="status"
        >
          <Lock className="mt-0.5 h-4 w-4 shrink-0" strokeWidth={1.75} />
          <span>{t('settings.demoReadOnly')}</span>
        </motion.div>
      )}

      {/* Índice de la página (rediseño v3): navegación rápida entre secciones */}
      <SettingsIndex items={settingsIndexItems} />
      {/* Tarjetas apiladas a ancho completo (rediseño v3): una columna, con
          etiquetas de sección. El orden visual lo controla `order-*`; los
          ids de cada SectionLabel alimentan el índice sticky y el scroll-spy. */}
      <div className="mt-4 flex flex-col gap-4 md:gap-5">
        <div className="scroll-mt-32 order-10" id="sec-personalizacion">
          <SectionLabel>{t('settings.sections.personalization')}</SectionLabel>
        </div>

        {/* El resto de etiquetas viven aquí con su order; flex las coloca
            junto a la primera tarjeta de cada sección. */}
        <div className="scroll-mt-32 order-40" id="sec-servicios">
          <SectionLabel>{t('settings.sections.services')}</SectionLabel>
        </div>
        <div className="scroll-mt-32 order-50" id="sec-notificaciones">
          <SectionLabel>{t('settings.sections.notifications')}</SectionLabel>
        </div>
        {!isDemo && auth?.role === 'admin' && (
          <div className="scroll-mt-32 order-80" id="sec-red">
            <SectionLabel>{t('settings.sections.network')}</SectionLabel>
          </div>
        )}
        {!isDemo && auth?.role === 'admin' && (
          <div className="scroll-mt-32 order-160" id="sec-cuenta">
            <SectionLabel>{t('settings.sections.account')}</SectionLabel>
          </div>
        )}
        <div className="scroll-mt-32 order-190" id="sec-admin">
          <SectionLabel>{t('settings.sections.administration')}</SectionLabel>
        </div>
        <div className="scroll-mt-32 order-230" id="sec-acerca">
          <SectionLabel>{t('settings.sections.about')}</SectionLabel>
        </div>

        {/* ④ Datos y umbrales (primera tarjeta de Personalización) */}
        <div className="order-30">
          <Card
            title={t('settings.data.title')}
            caption={t('settings.data.caption')}
            index={2}
            reduce={reduce}
            headerSlot={
              <div className="flex flex-col items-center gap-1">
                <HealthRing
                  value={previewScore}
                  size={56}
                  stroke={5}
                  animateIn={false}
                  ariaLabel={t('settings.data.simHealthAria', { score: previewScore })}
                  center={<span className="font-mono text-[11px] font-semibold text-text-primary">{previewScore}</span>}
                />
                <span className="text-[10px] font-medium text-text-muted">{t('settings.data.simHealth')}</span>
              </div>
            }
          >
            {/* cols-2: Unidades de medida (una fila) + Refresco (izq) | umbrales (der) */}
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-4">
                <div>
                  <div className="text-sm font-medium text-text-primary">{t('settings.data.unitsTitle')}</div>
                  <div className="mt-2 flex flex-wrap items-start gap-4">
                    <div>
                      <div className="text-caption text-text-muted">{t('settings.data.units')}</div>
                      <div className="mt-1.5">
                        <SegmentedControl
                          options={[
                            { value: 'mbps', label: 'Mbps' },
                            { value: 'mbs', label: 'MB/s' },
                          ]}
                          value={units}
                          onChange={(v) => {
                            setUnits(v)
                            notify()
                          }}
                          ariaLabel={t('settings.data.units')}
                        />
                      </div>
                    </div>
                    <div>
                      <div className="flex items-center gap-1 text-caption text-text-muted">
                        {t('settings.data.tempUnit')}
                        <InfoTip text={t('settings.data.tempNote')} />
                      </div>
                      <div className="mt-1.5">
                        <SegmentedControl
                          options={[
                            { value: 'c', label: '°C' },
                            { value: 'f', label: '°F' },
                          ]}
                          value={tempUnit}
                          onChange={(v) => {
                            setTempUnit(v)
                            notify()
                          }}
                          ariaLabel={t('settings.data.tempUnit')}
                        />
                      </div>
                    </div>
                    <div>
                      <div className="text-caption text-text-muted">{t('settings.data.decimalEs')}</div>
                      <div className="mt-1.5 flex h-9 items-center">
                        <Switch
                          checked={decimalEs}
                          onCheckedChange={(v) => {
                            setDecimalEs(v)
                            notify()
                          }}
                          aria-label={t('settings.data.decimalEs')}
                        />
                      </div>
                    </div>
                  </div>
                </div>
                <div>
                  <div className="text-sm font-medium text-text-primary">{t('settings.data.refresh')}</div>
                  <div className="mt-2">
                    <SegmentedControl
                      options={[
                        { value: '3', label: '3 s' },
                        { value: '5', label: '5 s' },
                        { value: '10', label: '10 s' },
                        { value: '0', label: t('settings.data.paused') },
                      ]}
                      value={refresh}
                      onChange={(v) => {
                        setRefresh(v)
                        notify()
                        // El DataProvider re-arma el polling de respaldo del
                        // SSE al instante (sin recargar la página).
                        window.dispatchEvent(new Event('netpulse-refresh-change'))
                      }}
                      ariaLabel={t('settings.data.refresh')}
                    />
                  </div>
                </div>
                {/* Limitar historial (#975): toggle maestro + diálogo con
                    retención de presencia (#771) e ingesta de itinerancia (#907) */}
                <LimitHistoryRow onSaved={notify} />
                <AlertRetentionRow onSaved={notify} />
              </div>

              {/* Sliders de umbrales */}
              <div className="space-y-5">
                {(
                  [
                    {
                      key: 'signal',
                      label: t('topology.weakSignal'),
                      value: signalT,
                      set: setSignalT,
                      min: -80,
                      max: -60,
                      format: (v: number) => `${v} dBm`.replace('-', '−'),
                      caption:
                        weakCount === 0
                          ? t('settings.data.signalCaptionNone')
                          : t('settings.data.signalCaption', { count: weakCount }),
                      captionHot: weakCount > 0,
                    },
                    {
                      key: 'weakHyst',
                      label: t('settings.data.weakHystLabel'),
                      value: weakHystT,
                      set: setWeakHyst,
                      min: 1,
                      max: 10,
                      format: (v: number) => `${v} dBm`,
                      caption: t('settings.data.weakHystCaption'),
                      captionHot: false,
                    },
                    {
                      key: 'weakSamples',
                      label: t('settings.data.weakSamplesLabel'),
                      value: weakSamplesT,
                      set: setWeakSamples,
                      min: 1,
                      max: 10,
                      format: (v: number) => `${v}`,
                      caption: t('settings.data.weakSamplesCaption'),
                      captionHot: false,
                    },
                    {
                      key: 'latency',
                      label: t('settings.data.latencyLabel'),
                      value: latencyT,
                      set: setLatencyT,
                      min: 20,
                      max: 200,
                      format: (v: number) => `${v} ms`,
                      caption: latencyHot
                        ? t('settings.data.latencyCaptionHot', { ms: wan.latencyMs })
                        : t('settings.data.latencyCaptionOk', { ms: wan.latencyMs }),
                      captionHot: latencyHot,
                    },
                  ] as const
                ).map((s) => (
                  <div key={s.key}>
                    <div className="flex items-baseline justify-between gap-3">
                      <label htmlFor={`th-${s.key}`} className="text-sm font-medium text-text-primary">
                        {s.label}
                      </label>
                      <motion.span
                        key={s.value}
                        animate={reduce ? undefined : { scale: [1.15, 1] }}
                        transition={{ duration: 0.18 }}
                        className="font-mono text-mono-sm text-accent"
                      >
                        {s.format(s.value)}
                      </motion.span>
                    </div>
                    <Slider
                      id={`th-${s.key}`}
                      min={s.min}
                      max={s.max}
                      step={1}
                      value={[s.value]}
                      onValueChange={([v]) => {
                        if (v === undefined) return
                        s.set(v)
                        notify()
                      }}
                      className="mt-3"
                      aria-label={s.label}
                    />
                    <AnimatePresence mode="wait" initial={false}>
                      <motion.p
                        key={s.caption}
                        initial={reduce ? false : { opacity: 0 }}
                        animate={{ opacity: 1 }}
                        exit={reduce ? undefined : { opacity: 0 }}
                        transition={{ duration: 0.15 }}
                        className={cn('mt-1.5 text-caption', s.captionHot ? 'text-warn' : 'text-text-muted')}
                      >
                        {s.caption}
                      </motion.p>
                    </AnimatePresence>
                  </div>
                ))}
              </div>
            </div>

            {/* divider: Velocidad WAN contratada (izq) | Test de velocidad periódico (der) */}
            <div className="mt-4 grid gap-6 border-t border-border pt-4 sm:grid-cols-2">
              {/* Velocidad WAN contratada (issue #151) — sub-sección del mismo ámbito */}
              <WanSpeedCard onSaved={notify} disabled={isDemo} />

              {/* Test de velocidad WAN periódico (issue #511) */}
              <SpeedtestCard onSaved={notify} disabled={isDemo} />

              {/* Identidad de la conexión WAN (issue #2371): ISP + tipo */}
              <WanIdentityCard onSaved={notify} disabled={isDemo} />

              {/* Salud de Internet (issue #335): qué sondea el router principal */}
              <InternetHealthSettings onSaved={notify} disabled={isDemo} />
            </div>
          </Card>
        </div>

        {/* #2163: orden global de fuentes de nombre. Solo admin y live: es
            una preferencia del servidor, no del navegador. */}
        {!isDemo && auth?.role === 'admin' && (
          <div className="order-35">
            <DeviceNameOrderCard />
          </div>
        )}

        {/* ② Apariencia: tema (40%) | paleta + acento + densidad (60%) */}
        <div className="order-20">
          <Card title={t('settings.appearance')} caption={t('settings.appearanceCaption')} index={0} reduce={reduce}>
            <div className="grid grid-cols-1 gap-6 xl:grid-cols-5">
              {/* Tema (40%): 3 tarjetas en fila, previews que distinguen claro/oscuro/sistema */}
              <div className="xl:col-span-2">
                <div className="text-caption font-semibold uppercase tracking-[0.06em] text-text-muted">{t('settings.theme')}</div>
                <div className="mt-2 grid grid-cols-3 gap-2" role="radiogroup" aria-label={t('nav.theme')}>
                  {THEME_OPTIONS.map((opt) => {
                    const active = mode === opt.value
                    return (
                      <button
                        key={opt.value}
                        type="button"
                        role="radio"
                        aria-checked={active}
                        onClick={() => {
                          setMode(opt.value)
                          notify()
                        }}
                        className={cn(
                          'group relative flex flex-col gap-1.5 rounded-xl border p-1.5 text-left transition-colors duration-150',
                          active ? 'border-accent bg-accent-soft' : 'border-border bg-elevated hover:border-accent/40',
                        )}
                      >
                        <span className="relative block aspect-[4/3] overflow-hidden rounded-lg">
                          <ThemePreview variant={opt.value} />
                          {active && (
                            <motion.span
                              initial={{ scale: 0 }}
                              animate={{ scale: 1 }}
                              className="absolute right-1 top-1 flex h-4 w-4 items-center justify-center rounded-full bg-accent text-canvas"
                            >
                              <Check className="h-2.5 w-2.5" strokeWidth={3} />
                            </motion.span>
                          )}
                        </span>
                        <span className="flex items-center gap-1 px-0.5 text-[11px] font-medium text-text-primary">
                          <opt.icon className={cn('h-3 w-3', active ? 'text-accent' : 'text-text-muted')} strokeWidth={1.75} />
                          {t(opt.labelKey)}
                        </span>
                      </button>
                    )
                  })}
                </div>
              </div>

              {/* Paleta (2 columnas) | densidad + animaciones (60%) */}
              <div className="xl:col-span-3">
                <div className="grid grid-cols-1 gap-6 sm:grid-cols-2">
                  {/* Paleta en 2 columnas, tarjetas compactas (misma altura que Tema) */}
                  <div className="flex flex-col gap-4">
                    <div>
                      <div className="text-caption font-semibold uppercase tracking-[0.06em] text-text-muted">{t('settings.palette')}</div>
                      <div className="mt-2 grid grid-cols-2 gap-2">
                        {PALETTES.map((p) => {
                          const active = paletteId === p.id
                          return (
                            <motion.button
                              key={p.id}
                              type="button"
                              aria-label={t(p.labelKey)}
                              aria-pressed={active}
                              whileTap={reduce ? undefined : { scale: 0.98 }}
                              onClick={() => {
                                setPaletteId(p.id)
                                notify()
                              }}
                              className={cn(
                                'group relative flex items-center gap-2 rounded-lg border px-2 py-3.5 transition-all duration-150',
                                active
                                  ? 'border-accent shadow-[0_0_0_1px_rgb(var(--accent)/0.3)]'
                                  : 'border-border hover:border-border-strong',
                              )}
                            >
                              <span className="flex shrink-0 items-center gap-1">
                                <span
                                  className="h-3.5 w-3.5 rounded-full"
                                  style={{ backgroundColor: `rgb(${p.dark.accent})` }}
                                />
                                <span
                                  className="h-2.5 w-2.5 rounded-full"
                                  style={{ backgroundColor: `rgb(${p.dark.tunnel})` }}
                                />
                                <span
                                  className="ml-0.5 h-2.5 w-5 rounded"
                                  style={{ backgroundColor: `rgb(${p.dark.canvas})`, border: `1px solid rgb(${p.dark.border})` }}
                                />
                              </span>
                              <span className="min-w-0 truncate text-[11px] font-medium text-text-primary">{t(p.labelKey)}</span>
                              {active && (
                                <Check className="ml-auto h-3 w-3 shrink-0 text-accent" strokeWidth={2.5} />
                              )}
                            </motion.button>
                          )
                        })}
                      </div>
                    </div>
                  </div>

                  {/* Densidad + Desactivar animaciones (a la derecha) */}
                  <div className="flex flex-col gap-4">
                    {/* Densidad */}
                    <div>
                      <div className="text-caption font-semibold uppercase tracking-[0.06em] text-text-muted">{t('settings.density')}</div>
                      <div className="mt-2">
                        <SegmentedControl
                          options={[
                            { value: 'comoda', label: t('settings.densityComfy') },
                            { value: 'compacta', label: t('settings.densityCompact') },
                          ]}
                          value={density}
                          onChange={(v) => {
                            setDensity(v)
                            notify()
                          }}
                          ariaLabel={t('settings.density')}
                        />
                      </div>
                    </div>
                    <div className="border-t border-border pt-1">
                      <SwitchRow
                        label={t('settings.reduceMotion')}
                        caption={t('settings.reduceMotionCaption')}
                        checked={!reduceMotion}
                        onCheckedChange={(v) => {
                          setReduceMotion(!v)
                          notify()
                        }}
                      />
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </Card>
        </div>

        {/* Servicios visibles (checks) — sección independiente */}
        <div className="order-45">
          <ServicesCard reduce={reduce} onSaved={notify} disabled={isDemo} orchOn={orchOn} orchBusy={orchBusy} toggleOrchestration={toggleOrchestration} />
        </div>

        {/* ⑤ Notificaciones (visuales + push + idioma, #977) */}
        <div className="order-60">
          <Card title={t('settings.notif.title')} caption={t('settings.notif.caption')} index={3} reduce={reduce}>
            <div className="grid grid-cols-1 gap-x-6 gap-y-0 sm:grid-cols-3">
              <SwitchRow
                label={t('settings.notif.badge')}
                caption={t('settings.notif.badgeCaption')}
                checked={navBadge}
                onCheckedChange={(v) => {
                  setNavBadge(v)
                  notify()
                }}
              />
              <SwitchRow
                label={t('settings.notif.pulse')}
                caption={t('settings.notif.pulseCaption')}
                checked={pulseDots}
                onCheckedChange={(v) => {
                  setPulseDots(v)
                  notify()
                }}
              />
              <SwitchRow
                label={t('settings.notif.sound')}
                caption={sound ? t('settings.notif.soundOn') : t('settings.notif.soundOff')}
                checked={sound}
                onCheckedChange={(v) => {
                  setSound(v)
                  notify()
                  if (v) {
                    playBeep()
                    setWaveKey((k) => k + 1)
                  }
                }}
                trailing={
                  <button
                    type="button"
                    onClick={() => {
                      playBeep()
                      setWaveKey((k) => k + 1)
                    }}
                    aria-label={t('settings.notif.testSound')}
                    title={t('settings.notif.testSound')}
                    className="relative flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-elevated text-text-secondary transition-colors hover:text-accent"
                  >
                    <Volume2 className="h-4 w-4" strokeWidth={1.75} />
                    {!reduce && (
                      <motion.span
                        key={waveKey}
                        className="pointer-events-none absolute inset-0 rounded-lg border border-accent"
                        initial={{ opacity: 0.8, scale: 1 }}
                        animate={{ opacity: 0, scale: 1.5 }}
                        transition={{ duration: 0.6, ease: 'easeOut' }}
                      />
                    )}
                  </button>
                }
              />
            </div>
            {/* Los canales de envío se configuran en el servidor y requieren admin. */}
            <NotifChannels onSaved={notify} disabled={isDemo || auth?.role !== 'admin'} />

            {/* Push + idioma en una fila de dos columnas (#1146) */}
            <div className="mt-4 grid grid-cols-1 gap-x-6 gap-y-4 border-t border-border pt-4 sm:grid-cols-2">
              <div className="flex flex-col">
                <div className="mb-2 flex items-center gap-1.5">
                  <span className="text-sm font-medium text-text-primary">{t('settings.push.title')}</span>
                  <InfoTip text={t('settings.push.note')} />
                </div>
                <PushNotificationsCard onSaved={notify} />
              </div>
              {!isDemo && (
                <div className="flex items-start justify-between gap-3">
                  <div className="flex items-center gap-1.5">
                    <span className="text-sm font-medium text-text-primary">{t('settings.alertsLang.title')}</span>
                    <InfoTip text={t('settings.alertsLang.description')} />
                  </div>
                  <AlertsLangControl onSaved={notify} />
                </div>
              )}
            </div>
          </Card>
        </div>

        {/* MQTT (#977) se configura desde el icono Settings2 de la tarjeta
            Integraciones (Servicios); ntfy/Telegram (#996) desde las filas
            de la propia tarjeta de Notificaciones. */}

        {/* AdminBar canónica: Actualizaciones → Usuarios → Modo demo (derecha).
            Solo admin y modo live. Los paneles (Usuarios) se despliegan debajo;
            Routers y AdGuard son tarjetas de dominio que siguen en el grid. */}
        {!isDemo && auth?.role === 'admin' && (
          <div className="order-200">
            <div className="rounded-2xl border border-l-4 border-l-accent bg-accent/[0.03] p-4 shadow-soft md:p-5">
              <div className="flex flex-wrap items-start gap-3 sm:gap-4">
                <div className="flex h-9 shrink-0 items-center gap-2">
                  <Shield className="h-5 w-5 text-accent" strokeWidth={1.75} aria-hidden="true" />
                  <h2 className="font-display text-[15px] font-semibold text-text-primary">{t('settings.admin.title')}</h2>
                </div>
                <div className="hidden h-6 w-px bg-border sm:block" />

                {/* 1. Comprobar actualizaciones (widget inline) */}
                <UpdateCheckInline />

                {/* 1b. Auto-actualización programada (desplegable, #759) */}
                <button
                  type="button"
                  aria-expanded={adminPanel === 'autoupdate'}
                  onClick={() => setAdminPanel(adminPanel === 'autoupdate' ? null : 'autoupdate')}
                  className={[
                    'inline-flex h-9 shrink-0 items-center gap-1.5 rounded-xl border px-3 text-[13px] font-medium transition-colors',
                    adminPanel === 'autoupdate'
                      ? 'border-accent bg-accent-soft text-accent'
                      : 'border-border bg-elevated text-text-secondary hover:bg-hover hover:text-text-primary',
                  ].join(' ')}
                >
                  <CalendarClock className="h-4 w-4 shrink-0" strokeWidth={1.75} aria-hidden="true" />
                  <span className="hidden sm:inline">{t('settings.autoupdate.button')}</span>
                  <ChevronDown
                    className={`h-3.5 w-3.5 shrink-0 transition-transform ${adminPanel === 'autoupdate' ? 'rotate-180' : ''}`}
                    aria-hidden="true"
                  />
                </button>

                {/* 2. Respaldos (desplegable) */}
                <button
                  type="button"
                  aria-expanded={adminPanel === 'backups'}
                  onClick={() => setAdminPanel(adminPanel === 'backups' ? null : 'backups')}
                  className={[
                    'inline-flex h-9 shrink-0 items-center gap-1.5 rounded-xl border px-3 text-[13px] font-medium transition-colors',
                    adminPanel === 'backups'
                      ? 'border-accent bg-accent-soft text-accent'
                      : 'border-border bg-elevated text-text-secondary hover:bg-hover hover:text-text-primary',
                  ].join(' ')}
                >
                  <Database className="h-4 w-4 shrink-0" strokeWidth={1.75} aria-hidden="true" />
                  <span className="hidden sm:inline">{t('settings.admin.backup.button')}</span>
                  <ChevronDown
                    className={`h-3.5 w-3.5 shrink-0 transition-transform ${adminPanel === 'backups' ? 'rotate-180' : ''}`}
                    aria-hidden="true"
                  />
                </button>

                {/* 3. Usuarios (desplegable) */}
                <button
                  type="button"
                  aria-expanded={adminPanel === 'users'}
                  onClick={() => setAdminPanel(adminPanel === 'users' ? null : 'users')}
                  className={[
                    'inline-flex h-9 shrink-0 items-center gap-1.5 rounded-xl border px-3 text-[13px] font-medium transition-colors',
                    adminPanel === 'users'
                      ? 'border-accent bg-accent-soft text-accent'
                      : 'border-border bg-elevated text-text-secondary hover:bg-hover hover:text-text-primary',
                  ].join(' ')}
                >
                  <Users className="h-4 w-4 shrink-0" strokeWidth={1.75} aria-hidden="true" />
                  <span className="hidden sm:inline">{t('settings.users.title')}</span>
                  <ChevronDown
                    className={`h-3.5 w-3.5 shrink-0 transition-transform ${adminPanel === 'users' ? 'rotate-180' : ''}`}
                    aria-hidden="true"
                  />
                </button>

                {/* 4. Modo demo a la derecha */}
                <div className="ml-auto">
                  <DemoCard onSaved={notify} />
                </div>
              </div>

              {adminPanel === 'autoupdate' && (
                <div className="mt-4 border-t border-border pt-4">
                  <AutoUpdatePanel />
                </div>
              )}
              {adminPanel === 'backups' && (
                <div className="mt-4 border-t border-border pt-4">
                  <BackupsPanel />
                </div>
              )}
              {adminPanel === 'users' && (
                <div className="mt-4 border-t border-border pt-4">
                  <UsersManager reduce={reduce} onSaved={notify} />
                </div>
              )}
            </div>
          </div>
        )}

        {/* API Tokens (#330): bearer tokens con scopes para integraciones.
            Viven en la zona de Administración (#999), entre la AdminBar y
            el historial de actualizaciones. */}
        {!isDemo && (
          <div className="order-205">
            <Card title={t('tokens.title')} index={6} reduce={reduce}>
              <TokensManager key={tokensVersion} />
              <ShareLinksCard />
            </Card>
          </div>
        )}

        {/* Gestión de routers — solo admin y con backend (modo live); la API
            exige rol admin en las mutaciones (auditoría v2.4.0 §2, #7) */}
        {!isDemo && auth?.role === 'admin' && (
          <div className="order-90">
            <RoutersManager reduce={reduce} onSaved={notify} />
          </div>
        )}

        {/* Overrides manuales de topología (issue #142): etiquetar hardware
            como hipervisor/switch y asignar dispositivos a hosts. Solo admin
            y modo live; los cambios se aplican server-side en el overview. */}
        {!isDemo && auth?.role === 'admin' && (
          <div className="order-100">
            <Card
              title={t('settings.overrides.title')}
              caption={t('settings.overrides.caption')}
              index={5}
              reduce={reduce}
              headerSlot={<InfoTip text={t('settings.overrides.hint')} />}
            >
              <TopologyOverridesManager onSaved={notify} />
            </Card>
          </div>
        )}

        {/* Dispositivos de confianza (issue #196): allowlist de MACs que no
            avisan como «desconocido» y cuyo nombre se usa como alias.
            Versión mínima (#1000): el contexto va en el InfoTip. */}
        {!isDemo && auth?.role === 'admin' && (
          <div className="order-110">
            <Card
              title={t('settings.knownMacs.title')}
              index={5}
              reduce={reduce}
              headerSlot={<InfoTip text={t('settings.knownMacs.info')} />}
            >
              <KnownMacsManager onSaved={notify} />
            </Card>
          </div>
        )}

        {/* Adopción de agentes (pairing token + server fingerprint) */}
        {!isDemo && auth?.role === 'admin' && (
          <div className="order-120">
            <AdoptionCard />
          </div>
        )}

        {/* FORK: HTTPS with the server's private CA, and what plain HTTP may
            still do (HttpsCard). Admin only, live mode. */}
        {!isDemo && auth?.role === 'admin' && (
          <div className="order-121" id="https">
            <Card title={t('settings.https.title')} index={5} reduce={reduce}>
              <HttpsCard onSaved={notify} />
            </Card>
          </div>
        )}

        {/* AdGuard Home y Proxmox VE (#968): sus managers viven SOLO en el
            Dialog que abre el icono Settings2 de la tarjeta Integraciones;
            ya no son tarjetas sueltas del flujo. */}

        {/* Mi perfil (issue #119): card canónica del shared-shell — avatar,
            nombre editable (clic → input inline ✓/✕), idioma, contraseña y
            salir en UNA línea en desktop (envuelve en móvil). */}
        <div className="order-170">
          <Card title={t('settings.session.title')} index={5} reduce={reduce}>
            <div className="flex flex-wrap items-center gap-x-5 gap-y-4 lg:flex-nowrap">
              {/* Avatar */}
              <div
                aria-hidden="true"
                className="flex h-11 w-11 shrink-0 items-center justify-center rounded-full bg-accent-soft font-display text-lg font-bold uppercase text-accent"
              >
                {(nameBaseline || auth?.user || 'N').slice(0, 1)}
              </div>

              {/* Nombre editable inline (patrón shared-shell) */}
              <div className="min-w-0 flex-1">
                {editingName ? (
                  <div className="flex items-center gap-1.5">
                    <input
                      id="session-display-name"
                      type="text"
                      value={nameDraft}
                      maxLength={40}
                      autoFocus
                      onChange={(e) => setNameDraft(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') {
                          e.preventDefault()
                          void saveDisplayName()
                        }
                        if (e.key === 'Escape') {
                          setNameDraft(nameBaseline)
                          setEditingName(false)
                        }
                      }}
                      placeholder={auth?.user ?? ''}
                      className="h-9 w-full min-w-[140px] rounded-lg border border-border bg-elevated px-3 text-sm font-medium text-text-primary placeholder:text-text-muted focus:border-accent focus:outline-none"
                    />
                    <button
                      type="button"
                      onClick={() => void saveDisplayName()}
                      disabled={nameBusy || nameDraft.trim() === nameBaseline}
                      aria-label={t('settings.adguard.save')}
                      className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-accent text-canvas transition-opacity hover:opacity-90 disabled:opacity-50"
                    >
                      <Check className="h-4 w-4" strokeWidth={2.5} />
                    </button>
                    <button
                      type="button"
                      onClick={() => {
                        setNameDraft(nameBaseline)
                        setEditingName(false)
                      }}
                      aria-label={t('settings.users.cancel')}
                      className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg border border-border text-text-muted transition-colors hover:bg-hover hover:text-text-primary"
                    >
                      <X className="h-4 w-4" strokeWidth={2} />
                    </button>
                  </div>
                ) : (
                  <button
                    type="button"
                    onClick={() => {
                      setNameDraft(nameBaseline)
                      setEditingName(true)
                    }}
                    title={t('settings.session.editName')}
                    className="group flex min-w-0 items-center gap-1.5 text-left"
                  >
                    <span className="truncate text-base font-semibold leading-tight text-text-primary">
                      {nameBaseline || auth?.user || '—'}
                    </span>
                    <Pencil
                      className="h-3.5 w-3.5 shrink-0 text-text-muted opacity-0 transition-opacity duration-150 group-hover:opacity-100"
                      strokeWidth={1.75}
                      aria-hidden="true"
                    />
                  </button>
                )}
                {nameError && (
                  <p role="alert" className="mt-1.5 text-caption text-danger">
                    {nameError}
                  </p>
                )}
              </div>

              {/* Idioma (única fuente de verdad; movido de Apariencia, #119) */}
              <select
                aria-label={t('settings.language')}
                value={lang}
                onChange={(e) => {
                  setLanguage(e.target.value as LangChoice)
                  notify()
                }}
                className="h-9 shrink-0 rounded-lg border border-border bg-elevated px-2.5 text-sm text-text-primary"
              >
                <option value="auto">🌐 {t('settings.languageAuto')}</option>
                {APP_LANGS.map((code) => (
                  <option key={code} value={code}>
                    {LANGS[code].label}
                  </option>
                ))}
              </select>

              {/* Contraseña */}
              {!isDemo && !auth?.oidc && (
                <button
                  type="button"
                  aria-expanded={showPwdForm}
                  onClick={() => setShowPwdForm((v) => !v)}
                  className="flex h-9 shrink-0 items-center gap-2 rounded-lg border border-border bg-elevated px-3 text-sm font-medium text-text-primary transition-colors duration-150 hover:bg-hover"
                >
                  <KeyRound className="h-4 w-4" strokeWidth={1.75} />
                  <span className="hidden sm:inline">{t('settings.session.changePassword')}</span>
                </button>
              )}

              {/* Salir (derecha, destructivo) */}
              <button
                type="button"
                onClick={() => {
                  if (isDemo) {
                    exitDemo()
                    return
                  }
                  setLogoutError(null)
                  void (async () => {
                    // #1631 F-20: la suscripción push se retira antes de
                    // revocar la cookie, porque la baja exige sesión válida.
                    await unsubscribeCurrentDevice()
                    try {
                      const res = await fetch('/api/auth/logout', { method: 'POST' })
                      if (!res.ok) {
                        // #1631 F-19: no afirmar que la sesión terminó si el
                        // servidor no revocó la cookie.
                        setLogoutError(t('settings.session.logoutError'))
                        return
                      }
                      window.dispatchEvent(new Event('netpulse-unauthorized'))
                      window.location.assign('/login')
                    } catch {
                      setLogoutError(t('settings.session.logoutError'))
                    }
                  })()
                }}
                className="ml-auto flex h-9 shrink-0 items-center gap-2 rounded-lg border border-danger/30 bg-danger/10 px-3 text-sm font-medium text-danger transition-colors duration-150 hover:bg-danger/15"
              >
                <LogOut className="h-4 w-4" strokeWidth={1.75} />
                <span className="hidden sm:inline">{isDemo ? t('demo.exit') : t('settings.session.logout')}</span>
              </button>
            </div>

            {logoutError && (
              <p role="alert" className="mt-2 text-caption text-danger">
                {logoutError}
              </p>
            )}

            {showPwdForm && !isDemo && !auth?.oidc && (
              <form
                className="mt-4 flex max-w-md flex-col gap-3 border-t border-border pt-4"
                onSubmit={(e) => {
                  e.preventDefault()
                  void submitOwnPassword()
                }}
              >
                <input
                  type="password"
                  autoComplete="current-password"
                  value={pwCurrent}
                  onChange={(e) => setPwCurrent(e.target.value)}
                  placeholder={t('settings.session.pwCurrent')}
                  aria-label={t('settings.session.pwCurrent')}
                  className="h-10 rounded-lg border border-border bg-elevated px-3 text-sm text-text-primary"
                />
                <input
                  type="password"
                  autoComplete="new-password"
                  value={pwNew}
                  onChange={(e) => setPwNew(e.target.value)}
                  placeholder={t('settings.session.pwNew')}
                  aria-label={t('settings.session.pwNew')}
                  className="h-10 rounded-lg border border-border bg-elevated px-3 text-sm text-text-primary"
                />
                <p className="-mt-1 text-caption text-text-muted">{t('settings.session.pwMinLength')}</p>
                <input
                  type="password"
                  autoComplete="new-password"
                  value={pwConfirm}
                  onChange={(e) => setPwConfirm(e.target.value)}
                  placeholder={t('settings.session.pwConfirm')}
                  aria-label={t('settings.session.pwConfirm')}
                  className="h-10 rounded-lg border border-border bg-elevated px-3 text-sm text-text-primary"
                />
                <label className="flex cursor-pointer items-start gap-2 text-sm text-text-primary">
                  <input
                    type="checkbox"
                    checked={pwRevokeTokens}
                    onChange={(e) => setPwRevokeTokens(e.target.checked)}
                    className="mt-0.5 h-4 w-4 shrink-0 accent-accent"
                  />
                  <span>
                    {t('settings.session.pwRevokeTokens')}
                    <span className="block text-caption text-text-muted">{t('settings.session.pwRevokeTokensHint')}</span>
                  </span>
                </label>
                {pwError && (
                  <p role="alert" className="rounded-lg bg-danger/10 px-3 py-2 text-caption text-danger">
                    {pwError}
                  </p>
                )}
                {pwChanged && (
                  <p role="status" className="rounded-lg bg-ok/10 px-3 py-2 text-caption text-ok">
                    {t('settings.session.pwChanged')}
                  </p>
                )}
                <button
                  type="submit"
                  disabled={pwBusy || !pwCurrent || pwNew.length < 10 || pwNew !== pwConfirm}
                  className="flex h-10 items-center justify-center rounded-lg bg-accent px-4 text-sm font-semibold text-canvas transition-opacity hover:opacity-90 disabled:opacity-50"
                >
                  {pwBusy ? t('settings.session.pwSubmitting') : t('settings.session.pwSubmit')}
                </button>
                {pwNew.length > 0 && pwConfirm.length > 0 && pwNew !== pwConfirm && (
                  <p role="alert" className="text-caption text-danger">{t('settings.session.pwMismatch')}</p>
                )}
              </form>
            )}
          </Card>
        </div>

        {/* ⑥ Acerca de */}
        <div className="order-230">
          <Card title={t('settings.about.title')} index={6} reduce={reduce}>
            {/* Dos columnas como el mockup: izq descripción+enlaces | der Sistema */}
            <div className="grid gap-6 md:grid-cols-2">
              <div>
                <div className="flex items-start gap-4">
                  <motion.img
                    src="/logo.svg"
                    alt=""
                    className="h-12 w-12 shrink-0"
                    initial={reduce ? false : { opacity: 0, scale: 0.85 }}
                    animate={{ opacity: 1, scale: 1 }}
                    transition={{ duration: 0.5, ease: 'easeOut' }}
                  />
                  <div>
                    <div className="flex flex-wrap items-baseline gap-x-2">
                      <span className="font-display text-h2 font-bold text-text-primary">NetPulse</span>
                      <span className="font-mono text-caption text-text-muted">v{serverVersion || pkg.version}</span>
                    </div>
                    <p className="mt-1.5 text-sm leading-relaxed text-text-secondary">
                      {t('settings.about.desc')}
                    </p>
                  </div>
                </div>

                <div className="mt-4 grid grid-cols-1 gap-2 sm:grid-cols-2">
                  {[
                    { icon: Star, label: t('settings.about.starGithub'), href: 'https://github.com/gnacho/netpulse' },
                    { icon: FileText, label: t('settings.about.visitWeb'), href: 'https://netpulse.cloudless.club' },
                    { icon: CircleAlert, label: t('settings.about.reportIssue'), href: 'https://github.com/gnacho/netpulse/issues' },
                    { icon: ShieldCheck, label: t('settings.about.privacy'), href: 'https://cloudless.club' },
                  ].map((item, i) => {
                    const cls = "flex items-center gap-2.5 rounded-xl border border-border px-3.5 py-2.5 text-sm text-text-secondary transition-colors duration-150 hover:border-accent/40 hover:text-accent"
                    return (
                      <motion.div
                        key={item.label}
                        initial={reduce ? false : { opacity: 0, y: 8 }}
                        animate={{ opacity: 1, y: 0 }}
                        transition={{ duration: 0.25, ease: 'easeOut', delay: reduce ? 0 : 0.2 + i * 0.06 }}
                      >
                        {item.href ? (
                          <a href={item.href} target="_blank" rel="noreferrer" className={cls}>
                            <item.icon className="h-4 w-4 shrink-0" strokeWidth={1.75} />
                            <span className="leading-snug">{item.label}</span>
                          </a>
                        ) : (
                          <div className={cls}>
                            <item.icon className="h-4 w-4 shrink-0" strokeWidth={1.75} />
                            <span className="leading-snug">{item.label}</span>
                          </div>
                        )}
                      </motion.div>
                    )
                  })}
                </div>

                {/* Push + PWA compactos (issue #156). FORK: push moved to its own
                    card under Notifications; the app install stays here. */}
                <div className="mt-4 flex flex-wrap items-center gap-2">
                  {!installed && (
                    <Confetti burstKey={confettiKey} reduce={reduce} />
                  )}
                  {installed ? (
                    <span className="inline-flex shrink-0 items-center gap-1.5 rounded-full bg-ok/10 px-2.5 py-1 text-[10px] font-semibold uppercase tracking-wider text-ok">
                      <BadgeCheck className="h-3.5 w-3.5" strokeWidth={2} />
                      {t('settings.pwa.installed')}
                    </span>
                  ) : isIOS ? (
                    <span className="shrink-0 text-caption text-text-muted">{t('settings.pwa.iosHow')}</span>
                  ) : deferred ? (
                    <button
                      type="button"
                      onClick={() => void install()}
                      className="flex shrink-0 items-center gap-1.5 rounded-lg bg-accent px-3 py-1.5 text-xs font-semibold text-canvas transition-opacity hover:opacity-90"
                    >
                      <Download className="h-3.5 w-3.5" strokeWidth={2} />
                      {t('settings.pwa.install')}
                    </button>
                  ) : null}
                </div>
              </div>

              {/* Derecha: Sistema + historial de actualizaciones */}
              <div>
                <SystemInfoBlock bare />
                {!isDemo && auth?.role === 'admin' && (
                  <div className="mt-4">
                    <UpdateHistoryCard />
                  </div>
                )}
              </div>
            </div>
          </Card>
        </div>
      </div>

      {/* Toast de confirmación (bottom-center; sobre la tab bar en móvil) */}
      <AnimatePresence>
        {toastKey !== null && (
          <motion.div
            key={toastKey}
            initial={{ opacity: 0, y: 12 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: 8 }}
            transition={{ duration: 0.2, ease: 'easeOut' }}
            role="status"
            className="fixed bottom-20 left-1/2 z-50 -translate-x-1/2 md:bottom-6"
          >
            <span className="inline-flex items-center gap-2 rounded-full border border-border bg-elevated px-4 py-2 text-xs font-medium text-text-primary shadow-lg">
              <Check className="h-3.5 w-3.5 text-ok" strokeWidth={2} />
              {t('settings.saved')}
            </span>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}
