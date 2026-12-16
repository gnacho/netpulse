import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Eye, EyeOff } from 'lucide-react'
import { cn } from '@/lib/utils'
import { isPrivacyOn, PRIVACY_CHANGE_EVENT, setPrivacyMode } from '@/lib/privacy'

/**
 * Toggle del modo privacidad (#2372): difumina IPs, MACs, nombres de
 * dispositivo, hostnames y SSIDs en toda la interfaz para poder compartir una
 * captura. Se recuerda por navegador (localStorage) y no cambia ningun dato.
 */
export function PrivacyToggle({ className }: { className?: string }) {
  const { t } = useTranslation()
  const [on, setOn] = useState<boolean>(() => isPrivacyOn())

  useEffect(() => {
    const sync = () => setOn(isPrivacyOn())
    window.addEventListener(PRIVACY_CHANGE_EVENT, sync)
    return () => window.removeEventListener(PRIVACY_CHANGE_EVENT, sync)
  }, [])

  const toggle = useCallback(() => {
    setPrivacyMode(!isPrivacyOn())
    setOn(isPrivacyOn())
  }, [])

  const label = on ? t('topbar.privacyDisable') : t('topbar.privacyEnable')
  return (
    <button
      type="button"
      onClick={toggle}
      aria-label={label}
      title={label}
      aria-pressed={on}
      data-privacy-allow="1"
      className={cn(
        'flex h-9 w-9 items-center justify-center rounded-lg border text-text-secondary transition-colors duration-150',
        on
          ? 'border-accent/60 bg-accent-soft text-accent'
          : 'border-border bg-elevated hover:border-accent/40 hover:text-accent',
        className,
      )}
    >
      {on ? <EyeOff className="h-4 w-4" strokeWidth={1.75} /> : <Eye className="h-4 w-4" strokeWidth={1.75} />}
    </button>
  )
}
