import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  AlertCircle,
  CheckCircle2,
  HardDriveUpload,
  Loader2,
  Network,
  RefreshCw,
  Rocket,
  ShieldCheck,
  TriangleAlert,
  Upload,
} from 'lucide-react'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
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

/** Imagen guardada en el server para un switch (#2354). */
interface SwitchImage {
  name: string
  size: number
  version?: string
  modTime: number
}

/** Estado del último flasheo. Vive en memoria del server. */
interface SwitchFlashState {
  status: 'idle' | 'uploading' | 'rebooting' | 'done' | 'failed'
  version?: string
  from?: string
  image?: string
  error?: string
  startedAt?: number
  finishedAt?: number
}

/** Una fila de GET /api/switch-firmware. */
interface SwitchFirmwareItem {
  slug: string
  name: string
  host: string
  /** Nombre que el propio firmware reporta (#2356). Puede diferir de name. */
  hostname?: string
  version?: string
  images: SwitchImage[]
  flash: SwitchFlashState
}

function fmtSize(n: number): string {
  if (n >= 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(2)} MB`
  return `${Math.round(n / 1024)} KB`
}

/**
 * #2354: actualización de firmware de switches gestionados RTLPlayground.
 * No tienen agente ni sysupgrade: la imagen se sube a su consola web. Esta
 * tarjeta sube la imagen al server (que la valida por CRC antes de nada) y
 * luego dispara el flasheo con confirmación por slug.
 */
export default function SwitchFirmwareSection({ isAdmin }: { isAdmin: boolean }) {
  const { t } = useTranslation()
  const [items, setItems] = useState<SwitchFirmwareItem[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [note, setNote] = useState('')
  const [busyUpload, setBusyUpload] = useState<string>('')
  const [busyFlash, setBusyFlash] = useState<string>('')
  const [confirmSlug, setConfirmSlug] = useState<string>('')
  const [typed, setTyped] = useState('')
  const [selected, setSelected] = useState<Record<string, string>>({})
  const fileRefs = useRef<Record<string, HTMLInputElement | null>>({})

  const fetchItems = useCallback(async () => {
    try {
      const res = await fetch('/api/switch-firmware')
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      const body = (await res.json()) as SwitchFirmwareItem[]
      setItems(Array.isArray(body) ? body : [])
      setError('')
    } catch (err) {
      setError(String(err))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void fetchItems()
  }, [fetchItems])

  // Mientras haya un flasheo en curso se refresca la lista: el estado vive en
  // el server y solo cambia cuando el switch vuelve.
  const anyActive = items.some((i) => i.flash.status === 'uploading' || i.flash.status === 'rebooting')
  useEffect(() => {
    if (!anyActive) return
    const iv = setInterval(() => void fetchItems(), 3000)
    return () => clearInterval(iv)
  }, [anyActive, fetchItems])

  const upload = async (slug: string, file: File) => {
    setBusyUpload(slug)
    setError('')
    setNote('')
    try {
      const form = new FormData()
      form.append('image', file, file.name)
      const res = await fetch(`/api/switch-firmware/${encodeURIComponent(slug)}/image`, {
        method: 'POST',
        body: form,
      })
      const body = await res.json().catch(() => ({}))
      if (!res.ok) {
        throw new Error(body?.error?.message ?? body?.message ?? body?.error ?? `HTTP ${res.status}`)
      }
      setNote(t('switchFirmware.uploadOk', { version: body.version || file.name, size: fmtSize(Number(body.size) || file.size) }))
      setSelected((prev) => ({ ...prev, [slug]: body.name }))
      await fetchItems()
    } catch (err) {
      setError(`${t('switchFirmware.uploadFailed')}: ${String(err)}`)
    } finally {
      setBusyUpload('')
      const el = fileRefs.current[slug]
      if (el) el.value = ''
    }
  }

  const flash = async (slug: string) => {
    setBusyFlash(slug)
    setError('')
    setNote('')
    try {
      const res = await fetch(`/api/switch-firmware/${encodeURIComponent(slug)}/flash`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ confirm: slug, image: selected[slug] ?? '' }),
      })
      const body = await res.json().catch(() => ({}))
      if (!res.ok) {
        throw new Error(body?.error?.message ?? body?.message ?? body?.error ?? `HTTP ${res.status}`)
      }
      await fetchItems()
    } catch (err) {
      setError(`${t('switchFirmware.flashFailed')}: ${String(err)}`)
    } finally {
      setBusyFlash('')
    }
  }

  const confirmItem = items.find((i) => i.slug === confirmSlug)
  const confirmImage = confirmItem
    ? (confirmItem.images ?? []).find(
        (img) => img.name === (selected[confirmItem.slug] ?? confirmItem.images?.[0]?.name ?? ''),
      )
    : undefined

  if (loading) {
    return (
      <div className="flex items-center gap-2 rounded-2xl border border-border bg-surface px-4 py-3 text-sm text-text-secondary">
        <Loader2 className="h-4 w-4 animate-spin" strokeWidth={1.75} aria-hidden />
        <span>{t('common.loading')}</span>
      </div>
    )
  }

  if (items.length === 0) return null

  return (
    <section className="space-y-3" aria-labelledby="switch-firmware-title">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h2 id="switch-firmware-title" className="text-sm font-semibold text-text-primary">
            {t('switchFirmware.title')}
          </h2>
          <p className="mt-0.5 text-[13px] text-text-secondary">{t('switchFirmware.subtitle')}</p>
        </div>
        <button
          onClick={() => void fetchItems()}
          aria-label={t('common.refresh')}
          title={t('common.refresh')}
          className="inline-flex h-9 w-9 items-center justify-center rounded-lg border border-border bg-surface text-text-primary transition-colors hover:bg-elevated"
        >
          <RefreshCw className="h-4 w-4" strokeWidth={1.75} />
        </button>
      </div>

      {note && (
        <div className="flex items-start gap-2.5 rounded-xl border border-emerald-500/30 bg-emerald-500/10 px-4 py-3 text-sm text-emerald-700 dark:text-emerald-300">
          <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0" strokeWidth={1.75} />
          <span>{note}</span>
        </div>
      )}

      {error && (
        <div className="flex items-start gap-2.5 rounded-xl border border-rose-500/40 bg-rose-500/10 px-4 py-3 text-sm text-rose-600 dark:text-rose-400">
          <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" strokeWidth={1.75} />
          <span>{error}</span>
        </div>
      )}

      <div className="grid gap-4">
        {items.map((item) => {
          const active = item.flash.status === 'uploading' || item.flash.status === 'rebooting'
          const images = item.images ?? []
          const chosen = selected[item.slug] ?? images[0]?.name ?? ''
          return (
            <article key={item.slug} className="rounded-2xl border border-border bg-surface p-4">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="min-w-0">
                  <div className="flex items-center gap-2">
                    <Network className="h-4 w-4 text-text-muted" strokeWidth={1.75} aria-hidden />
                    <h3 className="truncate text-sm font-semibold text-text-primary">{item.name}</h3>
                    <span className="font-mono text-[11px] text-text-muted">{item.slug}</span>
                  </div>
                  <p className="mt-1 text-[13px] text-text-secondary">
                    {item.host} · {t('switchFirmware.running')}{' '}
                    <span className="font-mono text-text-primary">{item.version || t('common.unknown')}</span>
                  </p>
                  {item.hostname && item.hostname !== item.name && (
                    <p className="mt-0.5 text-[12px] text-text-muted">
                      {t('switchFirmware.deviceName', { name: item.hostname })}
                    </p>
                  )}
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  <input
                    ref={(el) => {
                      fileRefs.current[item.slug] = el
                    }}
                    type="file"
                    accept=".bin,application/octet-stream"
                    className="hidden"
                    onChange={(e) => {
                      const file = e.target.files?.[0]
                      if (file) void upload(item.slug, file)
                    }}
                  />
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={!isAdmin || !!busyUpload || active}
                    onClick={() => fileRefs.current[item.slug]?.click()}
                  >
                    {busyUpload === item.slug ? (
                      <Loader2 className="mr-1.5 h-4 w-4 animate-spin" strokeWidth={2} />
                    ) : (
                      <Upload className="mr-1.5 h-4 w-4" strokeWidth={2} />
                    )}
                    {t('switchFirmware.chooseImage')}
                  </Button>
                  <Button
                    size="sm"
                    disabled={!isAdmin || active || !chosen || !!busyFlash}
                    onClick={() => {
                      setTyped('')
                      setConfirmSlug(item.slug)
                    }}
                  >
                    {active ? (
                      <Loader2 className="mr-1.5 h-4 w-4 animate-spin" strokeWidth={2} />
                    ) : (
                      <Rocket className="mr-1.5 h-4 w-4" strokeWidth={2} />
                    )}
                    {active ? t('switchFirmware.flashing') : t('switchFirmware.flash')}
                  </Button>
                </div>
              </div>

              {images.length > 0 && (
                <div className="mt-3 flex flex-wrap items-center gap-2 text-[12px] text-text-secondary">
                  <HardDriveUpload className="h-3.5 w-3.5 text-text-muted" strokeWidth={1.75} aria-hidden />
                  <label htmlFor={`img-${item.slug}`} className="text-text-muted">
                    {t('switchFirmware.image')}
                  </label>
                  <select
                    id={`img-${item.slug}`}
                    value={chosen}
                    onChange={(e) => setSelected((prev) => ({ ...prev, [item.slug]: e.target.value }))}
                    disabled={active}
                    className="rounded-lg border border-border bg-surface px-2 py-1 font-mono text-[12px] text-text-primary"
                  >
                    {images.map((img) => (
                      <option key={img.name} value={img.name}>
                        {img.version || img.name} · {fmtSize(img.size)}
                      </option>
                    ))}
                  </select>
                  <span className="inline-flex items-center gap-1 text-emerald-600 dark:text-emerald-400">
                    <ShieldCheck className="h-3.5 w-3.5" strokeWidth={1.75} aria-hidden />
                    {t('switchFirmware.validated')}
                  </span>
                </div>
              )}

              {item.flash.status !== 'idle' && (
                <div
                  className={cn(
                    'mt-3 rounded-lg border px-3 py-2 text-[12px]',
                    item.flash.status === 'failed'
                      ? 'border-rose-500/40 bg-rose-500/10 text-rose-600 dark:text-rose-400'
                      : item.flash.status === 'done'
                        ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300'
                        : 'border-border bg-elevated text-text-secondary',
                  )}
                >
                  {item.flash.status === 'uploading' && <span>{t('switchFirmware.stateUploading')}</span>}
                  {item.flash.status === 'rebooting' && <span>{t('switchFirmware.stateRebooting')}</span>}
                  {item.flash.status === 'done' && (
                    <span>
                      {t('switchFirmware.stateDone', {
                        from: item.flash.from || t('common.unknown'),
                        version: item.flash.version || '',
                      })}
                    </span>
                  )}
                  {item.flash.status === 'failed' && (
                    <span>
                      {t('switchFirmware.stateFailed')}
                      {item.flash.error ? `: ${item.flash.error}` : ''}
                    </span>
                  )}
                </div>
              )}

              {!isAdmin && <p className="mt-2 text-[12px] text-text-muted">{t('common.adminOnly')}</p>}
            </article>
          )
        })}
      </div>

      <AlertDialog
        open={!!confirmItem}
        onOpenChange={(open) => {
          if (!open) {
            setConfirmSlug('')
            setTyped('')
          }
        }}
      >
        <AlertDialogContent className="max-w-lg">
          <AlertDialogHeader>
            <AlertDialogTitle>{t('switchFirmware.confirmTitle', { name: confirmItem?.name ?? '' })}</AlertDialogTitle>
            <AlertDialogDescription>{t('switchFirmware.confirmText')}</AlertDialogDescription>
          </AlertDialogHeader>

          {confirmItem && (
            <div className="space-y-3">
              <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
                <dt className="text-text-muted">{t('switchFirmware.confirmSwitch')}</dt>
                <dd className="min-w-0 font-medium text-text-primary">
                  {confirmItem.name} <span className="font-mono text-[12px] text-text-muted">{confirmItem.host}</span>
                </dd>
                <dt className="text-text-muted">{t('switchFirmware.confirmVersion')}</dt>
                <dd className="font-mono text-text-primary">
                  {confirmItem.version || t('common.unknown')} → {confirmImage?.version || confirmImage?.name || t('switchFirmware.imageUnknown')}
                </dd>
              </dl>

              <div className="flex items-start gap-2.5 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2.5 text-sm text-amber-700 dark:text-amber-300">
                <TriangleAlert className="mt-0.5 h-4 w-4 shrink-0" strokeWidth={1.75} />
                <span>{t('switchFirmware.noFallback')}</span>
              </div>

              <div className="space-y-1.5">
                <label htmlFor="confirm-slug" className="text-[13px] text-text-secondary">
                  {t('switchFirmware.typeSlug', { slug: confirmItem.slug })}
                </label>
                <Input
                  id="confirm-slug"
                  value={typed}
                  onChange={(e) => setTyped(e.target.value)}
                  placeholder={confirmItem.slug}
                  autoComplete="off"
                  spellCheck={false}
                  className="font-mono"
                />
              </div>
            </div>
          )}

          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={(e) => {
                e.preventDefault()
                if (!confirmItem) return
                const slug = confirmItem.slug
                setConfirmSlug('')
                setTyped('')
                void flash(slug)
              }}
              disabled={!confirmItem || typed !== confirmItem.slug}
            >
              <Rocket className="mr-1.5 h-4 w-4" strokeWidth={2} />
              {t('switchFirmware.flashNow')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  )
}
