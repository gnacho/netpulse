/**
 * Integraciones server-side (#968): toggles de servicios y notificaciones
 * leídos de GET /api/settings/integrations y escritos con PUT partial-safe
 * (solo la clave tocada). Apprise refleja el estado del canal; MQTT refleja
 * la config efectiva del publisher (env + kv).
 */
import { useCallback, useEffect, useState } from 'react'

export interface IntegrationsState {
  apprise: boolean
  ntfy: boolean
  telegram: boolean
  proxmox: boolean
  mqtt: boolean
  mcp: boolean
  externalAgents: boolean
}

const DEFAULTS: IntegrationsState = { apprise: false, ntfy: true, telegram: true, proxmox: true, mqtt: false, mcp: false, externalAgents: true }

// parseIntegrations: mapea la view del servidor (#968 + MCP #1114). mcp solo
// es true si el despliegue lo habilitó por env (mcpLocked=false) y el toggle
// está activo; mcpLocked=true (sin env) lo muestra apagado y bloqueado.
function parseIntegrations(d: Record<string, unknown>): IntegrationsState {
  return {
    apprise: d.apprise === true,
    ntfy: d.ntfy !== false,
    telegram: d.telegram !== false,
    proxmox: d.proxmox !== false,
    mqtt: d.mqtt === true,
    mcp: d.mcp === true,
    externalAgents: d.externalAgents !== false,
  }
}

export function useIntegrations(enabled = true): {
  integrations: IntegrationsState
  loaded: boolean
  mcpLocked: boolean
  setIntegration: (k: keyof IntegrationsState, v: boolean) => Promise<boolean>
  syncIntegration: (k: keyof IntegrationsState, v: boolean) => void
} {
  const [integrations, setIntegrations] = useState<IntegrationsState>(DEFAULTS)
  const [mcpLocked, setMcpLocked] = useState(true)
  const [loaded, setLoaded] = useState(false)

  useEffect(() => {
    if (!enabled) return
    let alive = true
    void fetch('/api/settings/integrations')
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (!alive || !d) return
        setIntegrations(parseIntegrations(d))
        setMcpLocked(d.mcpLocked === true)
        setLoaded(true)
      })
      .catch(() => undefined)
    return () => {
      alive = false
    }
  }, [enabled])

  const syncIntegration = useCallback((k: keyof IntegrationsState, v: boolean) => {
    setIntegrations((prev) => ({ ...prev, [k]: v }))
  }, [])

  const setIntegration = useCallback((k: keyof IntegrationsState, v: boolean) => {
    // Optimista: el toggle responde al instante; si el PUT falla se revierte
    // leyendo el estado real del servidor.
    syncIntegration(k, v)
    return fetch('/api/settings/integrations', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ [k]: v }),
    })
      .then((r) => {
        if (r.ok) return r.json()
        throw new Error(`HTTP ${r.status}`)
      })
      .then((d) => {
        if (d) {
          setIntegrations(parseIntegrations(d))
          setMcpLocked(d.mcpLocked === true)
        }
        return true
      })
      .catch(async () => {
        syncIntegration(k, !v)
        // Revertir con la verdad del servidor antes de permitir otro intento.
        await fetch('/api/settings/integrations')
          .then((r) => (r.ok ? r.json() : null))
          .then((d) => {
            if (d) {
              setIntegrations(parseIntegrations(d))
              setMcpLocked(d.mcpLocked === true)
            }
          })
          .catch(() => undefined)
        return false
      })
  }, [syncIntegration])

  return { integrations, loaded, mcpLocked, setIntegration, syncIntegration }
}
