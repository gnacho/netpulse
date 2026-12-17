import { HardDrive } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { useDemoClock } from '../useDemoClock'

const FROM = 'v0.1.0-6177fc6'
const TO = 'v0.1.0-9be8cd5'

/**
 * Demo del firmware de switches gestionados (#2355): la imagen validada en el
 * servidor se escribe en el switch, con los estados de subida, reinicio y fin.
 */
export function SwitchFirmwareDemo() {
  const { t } = useTranslation()
  const step = useDemoClock(12, 420)
  const phase = step < 4 ? 'ready' : step < 7 ? 'uploading' : step < 10 ? 'rebooting' : 'done'
  const pct = phase === 'ready' ? 0 : phase === 'uploading' ? 35 : phase === 'rebooting' ? 80 : 100

  return (
    <div className="flex h-full min-h-[220px] flex-col gap-2">
      <div className="rounded-lg border border-border bg-surface p-2.5">
        <div className="flex items-center gap-2">
          <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-accent-soft text-accent">
            <HardDrive className="h-3.5 w-3.5" strokeWidth={1.75} aria-hidden="true" />
          </span>
          <div className="min-w-0 flex-1">
            <p className="truncate text-caption font-semibold text-text-primary">Switch oficina</p>
            <p className="truncate font-mono text-[10px] text-text-muted">
              192.168.1.20 · {t('switchFirmware.running')} {FROM}
            </p>
          </div>
          <span
            className={cn(
              'shrink-0 rounded-lg px-2 py-1 text-[10px] font-medium',
              phase === 'ready' ? 'bg-accent text-canvas' : 'bg-accent-soft text-accent',
            )}
          >
            {phase === 'ready' ? t('switchFirmware.flash') : t('switchFirmware.flashing')}
          </span>
        </div>

        <div className="mt-2 flex flex-wrap items-center gap-1.5 rounded-md bg-canvas px-2 py-1.5 text-[10px]">
          <span className="text-text-muted">{t('switchFirmware.image')}</span>
          <span className="font-mono text-text-secondary">netpulse-rtl-switch.bin</span>
          <span className="font-mono text-text-muted">{TO}</span>
          <span className="ml-auto rounded-full bg-accent/10 px-1.5 py-0.5 font-medium text-accent">
            {t('switchFirmware.validated')}
          </span>
        </div>

        {phase !== 'ready' && (
          <div className="mt-2">
            <div className="h-1.5 overflow-hidden rounded-full bg-elevated">
              <div
                className="h-full rounded-full bg-accent transition-all duration-500"
                style={{ width: `${pct}%` }}
              />
            </div>
            <p className={cn('mt-1 text-[10px] leading-snug', phase === 'done' ? 'text-accent' : 'text-text-muted')}>
              {phase === 'uploading' && t('switchFirmware.stateUploading')}
              {phase === 'rebooting' && t('switchFirmware.stateRebooting')}
              {phase === 'done' && t('switchFirmware.stateDone', { from: FROM, version: TO })}
            </p>
          </div>
        )}
      </div>

      <p className="mt-auto text-[10px] leading-tight text-text-muted">
        {t('whatsnew.cards.switch-firmware.caption')}
      </p>
    </div>
  )
}
