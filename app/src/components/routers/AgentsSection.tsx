import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { Check, Clipboard, Clock, Fingerprint, KeyRound, Loader2, Radar, RotateCcw, Trash2, Unplug } from 'lucide-react'
import { motion } from 'framer-motion'
import { useNetPulse } from '@/data/DataProvider'
import { useAuth } from '@/data/AuthContext'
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
import type { AgentInfo, Router } from '@/data/types'
import { relTimeFromTs } from '@/i18n'
import { AgentRearmButton } from '@/components/routers/AgentRearmButton'
import { AgentUpgradeButton, activeUpgrade, upgradeStepText } from '@/components/routers/AgentUpgradeButton'
import { AgentBackupButton } from '@/components/routers/AgentBackupButton'
import { agentMatchesRouter, findRouterFor } from '@/lib/agentMatch'
import { cn, copyToClipboard } from '@/lib/utils'

/**
 * Sección de agentes nativos (issue #245, reubicada en /routers por #284):
 * lista cada agente registrado con su estado (fresco / caído-stale / no
 * instalado) y last-seen, y para admin expone las acciones de recuperación:
 *   - Actualizar (POST /api/agents/{slug}/upgrade, #243): self-update del
 *     agente descargando el binario embebido, con progreso en vivo.
 *   - Rearmar (canal rearm existente): preferente cuando el proceso vive pero
 *     no reporta (heartbeat stale) - NO reinstala en seco.
 *   - Reinstalar (POST /api/agents/{slug}/reinstall, #246): despliega el
 *     agente vía SSH desde el server y ROTA el token, con estados de progreso.
 *   - Copiar comando de instalación: one-liner manual como fallback para
 *     routers sin SSH (también rota el token).
 * #1702: las acciones de recuperación (rearmar/reinstalar/copiar comando)
 * se ofrecen TAMBIÉN con el agente inactivo (sin pulso): un 401 eterno tras
 * un reinicio o una mudanza del servidor se arregla rotando el token sin
 * retirar el agente ni borrar su historial. Solo Retirar sigue siendo
 * exclusivo del estado sin pulso (y Actualizar/Desinstalar, que necesitan
 * el agente vivo para tener sentido).
 */

function isOpenWrtType(t: string | undefined): boolean {
  if (!t) return true
  return t === 'glinet' || t === 'openwrt'
}

// copyText: alias del helper compartido con fallback para orígenes no
// seguros (#466); antes vivía inline aquí y en RouterInfo duplicado.
const copyText = copyToClipboard

type ReinstallState = 'idle' | 'busy' | 'done' | 'fail'
type CopyState = 'idle' | 'busy' | 'done' | 'fail'

/** Hora HH:MM:SS local desde unix segundos (timeline de upgrade, #284). */
function hhmmss(ts: number): string {
  return new Date(ts * 1000).toLocaleTimeString(undefined, {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })
}

// Ventanas de visibilidad de la timeline compacta (#446): mientras el reporte
// está vivo se muestra (ventana de 120 s de activeUpgrade); "done" desaparece
// en segundos; "failed" aguanta un poco para poder leer el error; un paso no
// terminal sin reporte fresco (upgrade sin confirmar) tiene un margen corto.
const TIMELINE_DONE_S = 10
const TIMELINE_FAILED_S = 60
const TIMELINE_STALLED_S = 90

/** Fila de un agente con sus acciones de recuperación (estado local). */
function AgentRow({ agent, router, nowSec, facet }: { agent?: AgentInfo; router: Router | undefined; nowSec: number; facet?: { name?: string; parentName?: string } }) {
  const { t } = useTranslation()
  const { reinstallAgent, uninstallAgent, removeAgent, createAgentInstall, refreshAgents } = useNetPulse()
  const auth = useAuth()
  const [reinstallState, setReinstallState] = useState<ReinstallState>('idle')
  const [reinstallMsg, setReinstallMsg] = useState('')
  // #1894: salida del script de instalación; sobrevive al mensaje temporal.
  const [reinstallOut, setReinstallOut] = useState('')
  const [uninstallState, setUninstallState] = useState<ReinstallState>('idle')
  const [uninstallMsg, setUninstallMsg] = useState('')
  const [copyState, setCopyState] = useState<CopyState>('idle')

  const isNetgrip = agent?.kind === 'netgrip'
  const isOpenWrt = isOpenWrtType(router?.type)
  const isStale = agent !== undefined && !agent.fresh
  // #483: sin agente = TOD router nativo OpenWrt sin agente (antes solo los
  // agent-only): la fila ofrece Instalar, que registra y despliega.
  const isMissing = agent === undefined
  const canRecover = isOpenWrt && (isStale || isMissing) && auth?.role === 'admin'
  // #443: reinstall disponible SIEMPRE para admins en agentes nativos OpenWrt
  // (sanos o caídos): antes solo aparecía cuando estaba stale o faltaba, y el
  // duplicado vivía en la tarjeta Info del detalle.
  const canReinstall = auth?.role === 'admin' && isOpenWrt && (agent !== undefined || isMissing)
  // #1899: copia de config de una unidad que solo responde por SSH. El server
  // hace el backup, así que el botón necesita el id del router (aquí no hay
  // agente del que sacarlo) y el mismo criterio de tipo que el endpoint y el
  // header del detalle: OpenWrt vanilla, nunca una unidad agent-only.
  const backupRouterId = agent?.routerId ?? router?.id
  const canSshBackup = !!router && !router.agentOnly && (!router.type || router.type === 'openwrt')
  // #624: desinstalar el agente vía SSH (liberar espacio en routers con poco
  // room, p. ej. UniFi 6 Lite). Solo agentes nativos OpenWrt con agente
  // presente: no tiene sentido desinstalar algo que no está, ni un NetGrip
  // (que se gestiona desde su propio panel) ni un scraper externo.
  const canUninstall = auth?.role === 'admin' && isOpenWrt && agent !== undefined && agent.kind !== 'external' && agent.kind !== 'netgrip'
  // #1382: retirar el agente de la flota (revoca token + olvida estado) solo
  // se ofrece con el agente SIN pulso (equipo apagado o quitado de la red):
  // retirar uno vivo deja un proceso empujando contra un token revocado.
  // Es la única baja posible de agentes netgrip/external (sin SSH).
  const canRemove = auth?.role === 'admin' && agent !== undefined && !agent.fresh
  const [removeState, setRemoveState] = useState<ReinstallState>('idle')
  const [removeMsg, setRemoveMsg] = useState('')
  const [confirmRemove, setConfirmRemove] = useState(false)
  // #1803: las dos acciones de configuracion de la unidad viven aqui, junto al
  // resto de acciones del agente, en vez de repartidas entre Settings > Flota
  // (regenerar token) y el detalle de la unidad (olvidar host key).
  const canRotate =
    auth?.role === 'admin' && agent !== undefined && agent.kind !== 'netgrip' && agent.kind !== 'external'
  const [rotateState, setRotateState] = useState<ReinstallState>('idle')
  const [rotateMsg, setRotateMsg] = useState('')
  const [confirmRotate, setConfirmRotate] = useState(false)
  // #1477: olvidar la host key SSH solo aplica a unidades que NetPulse sondea
  // por SSH; un agente-only o un scraper no hablan SSH con el servidor.
  const canForgetHostKey =
    auth?.role === 'admin' && !!router && !router.agentOnly &&
    (router.type === 'openwrt' || router.type === 'glinet')
  const [forgetState, setForgetState] = useState<ReinstallState>('idle')
  const [forgetMsg, setForgetMsg] = useState('')
  const [confirmForget, setConfirmForget] = useState(false)

  const slug = agent?.slug ?? router?.id ?? ''
  // #691: el relativo se calcula con el reloj compartido nowSec (prop), no con
  // Date.now() interno; así avanza segundo a segundo y solo cae cuando llega
  // un push realmente nuevo (antes se recalculaba en renders esporádicos y
  // oscilaba hacia atrás con cada snapshot).
  const lastSeen = agent?.lastSeen ? relTimeFromTs(agent.lastSeen, nowSec * 1000) ?? t('routers.agents.never') : t('routers.agents.never')
  const live = agent ? activeUpgrade(agent, nowSec) : undefined

  // Timeline compacta (#446): una sola línea por agente, visible mientras el
  // upgrade está en marcha y un instante tras cerrarse (nada de 5 min).
  const up = agent?.upgrade
  const showTimeline =
    up !== undefined &&
    (live !== undefined
      ? true
      : up.step === 'done'
        ? nowSec - up.ts < TIMELINE_DONE_S
        : up.step === 'failed'
          ? nowSec - up.ts < TIMELINE_FAILED_S
          : up.step !== 'queued' && nowSec - up.ts < TIMELINE_STALLED_S)

  // #1894: los fallos que ocurren en el navegador llegan como código corto
  // ('timeout', 'network'), no como mensaje del servidor. Traducirlos evita
  // que la fila enseñe la palabra "network" en rojo y nada más.
  const clientFailText = (code?: string) => {
    if (code === 'timeout') return t('routers.agents.sshTimeout')
    if (code === 'network') return t('routers.agents.sshUnreachable')
    return code ?? ''
  }

  const reinstall = async () => {
    if (reinstallState === 'busy') return
    // #483: primera instalación vs reinstalación: mismo endpoint (reinstall
    // crea el token si el agente no existía), textos distintos.
    const confirmKey = isMissing ? 'routers.agents.installConfirm' : 'routers.agents.reinstallConfirm'
    const doneKey = isMissing ? 'routers.agents.installDone' : 'routers.agents.reinstallDone'
    const pendingKey = isMissing ? 'routers.agents.installPending' : 'routers.agents.reinstallPending'
    const failKey = isMissing ? 'routers.agents.installFail' : 'routers.agents.reinstallFail'
    if (!window.confirm(t(confirmKey, { router: router?.name ?? slug }))) return
    setReinstallState('busy')
    setReinstallMsg('')
    setReinstallOut('')
    const res = await reinstallAgent(slug)
    setReinstallOut(res?.output ?? '')
    if (res && !res.error) {
      setReinstallState('done')
      setReinstallMsg(res.recovered ? t(doneKey) : t(pendingKey))
      // #1894: refrescar la flota al terminar. Sin esto la tarjeta seguia
      // enseñando el estado anterior y parecia un fallo hasta recargar.
      await refreshAgents()
      window.setTimeout(() => setReinstallState('idle'), 8000)
    } else {
      // #1894: el fallo NO se auto-oculta. Un error que desaparece a los 8 s
      // no se puede leer, copiar ni adjuntar a un reporte.
      setReinstallState('fail')
      setReinstallMsg(clientFailText(res?.error) || t(failKey))
    }
  }

  // #624: desinstala el agente del router (detiene init, borra binario/env)
  // y revoca su token. Confirmación explícita: acción destructiva.
  const uninstall = async () => {
    if (uninstallState === 'busy') return
    if (!window.confirm(t('routers.agents.uninstallConfirm', { router: router?.name ?? slug }))) return
    setUninstallState('busy')
    setUninstallMsg('')
    const res = await uninstallAgent(slug)
    if (res && !res.error) {
      setUninstallState('done')
      setUninstallMsg(t('routers.agents.uninstallDone'))
      // #624: tras desinstalar, refrescar la lista para que la fila pase a
      // "instalar" (agente ausente).
      await refreshAgents()
    } else {
      setUninstallState('fail')
      setUninstallMsg(clientFailText(res?.error) || t('routers.agents.uninstallFail'))
    }
    window.setTimeout(() => setUninstallState('idle'), 8000)
  }

  const copyCmd = async () => {
    if (copyState === 'busy') return
    setCopyState('busy')
    const res = await createAgentInstall(slug)
    const ok = res ? await copyText(res.install) : false
    setCopyState(ok ? 'done' : 'fail')
    window.setTimeout(() => setCopyState('idle'), 4000)
  }

  // #1382: retira el agente de la flota (DELETE /api/agents/{slug}: revoca
  // el token y olvida su estado). Para equipos dados de baja de la red; si
  // vuelven a conectar con el token viejo recibirán 401 (re-enrolar).
  // Confirmación con diálogo propio (AlertDialog), acción destructiva.
  // #1803: regenerar el token del agente (antes en Settings > Flota). Pide
  // hot:true para que el servidor lo aplique por SSH si puede y la unidad no
  // quede fuera esperando un reinstall.
  const rotateToken = async () => {
    if (rotateState === 'busy' || !slug) return
    setRotateState('busy')
    setRotateMsg('')
    try {
      const res = await fetch('/api/agents', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ slug, hot: true }),
      })
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      const created = (await res.json()) as { token: string; method?: string; manualReason?: string }
      await copyToClipboard(created.token)
      setRotateState('done')
      setRotateMsg(
        created.method === 'hot'
          ? t('settings.routers.rotateTokenHotApplied')
          : created.manualReason === 'netgrip'
            ? t('settings.routers.rotateTokenNetgrip')
            : created.manualReason === 'ssh_failed'
              ? t('settings.routers.rotateTokenManualNeeded')
              : t('settings.routers.rotateTokenSavedNoAgent'),
      )
      await refreshAgents()
    } catch {
      setRotateState('fail')
      setRotateMsg(t('routers.agents.rotateFail'))
    }
    window.setTimeout(() => setRotateState('idle'), 8000)
  }

  // #1477/#1803: olvidar la host key SSH de la unidad (misma llamada que el
  // re-onboard de #603). Sale del detalle para estar junto a Reinstalar.
  const forgetHostKey = async () => {
    if (forgetState === 'busy' || !router) return
    setForgetState('busy')
    setForgetMsg('')
    try {
      const res = await fetch(`/api/routers/${encodeURIComponent(router.id)}/accept-host-key`, { method: 'POST' })
      if (res.status === 202 || res.status === 200) {
        setForgetState('done')
        setForgetMsg(t('routerDetail.hostKeyForgetDone'))
      } else {
        setForgetState('fail')
        setForgetMsg(t('routerDetail.hostKeyForgetError', { status: res.status }))
      }
    } catch {
      setForgetState('fail')
      setForgetMsg(t('routerDetail.hostKeyForgetError', { status: 'network' }))
    }
    window.setTimeout(() => setForgetState('idle'), 8000)
  }

  const remove = async () => {
    if (removeState === 'busy') return
    setRemoveState('busy')
    setRemoveMsg('')
    const res = await removeAgent(slug)
    if (res && !res.error) {
      setRemoveState('done')
      setRemoveMsg(t('routers.agents.removeDone'))
      await refreshAgents()
    } else {
      setRemoveState('fail')
      setRemoveMsg(clientFailText(res?.error) || t('routers.agents.removeFail'))
    }
    window.setTimeout(() => setRemoveState('idle'), 8000)
  }

  return (
    <>
    <motion.tr
      initial={{ opacity: 0, y: 6 }}
      animate={{ opacity: 1, y: 0 }}
      transition={{ duration: 0.25, ease: 'easeOut' }}
      className={cn(
        'border-b border-border/60 last:border-0',
        // #1382: agente sin pulso (equipo apagado o quitado de la red):
        // toda la fila en acento rojo. Desde #1702 la fila también ofrece
        // las acciones de recuperación (rearmar/reinstalar/copiar comando)
        // para arreglar un token rechazado sin borrar el historial.
        isStale && 'bg-danger/5',
      )}
    >
      <td className="py-3 pr-3">
        <div className="flex min-w-0 items-center gap-2.5">
          {router ? (
            <Link
              to={`/routers/${router.id}`}
              className="font-medium text-text-primary transition-colors hover:text-accent"
            >
              {router.name}
            </Link>
          ) : facet ? (
            <span className="font-medium text-text-primary">
              {facet.name ?? slug}
              {facet.parentName ? ` @ ${facet.parentName}` : ''}
            </span>
          ) : (
            <span className="font-medium text-text-primary">{slug}</span>
          )}
          <span className="font-mono text-caption text-text-muted">{slug}</span>
        </div>
      </td>
      <td className="py-3 pr-3">
        <div className="flex flex-wrap items-center gap-2">
          {agent ? (
            <span
              title={agent.fresh ? t('routers.agent.freshTip', { version: agent.version }) : t('routers.agent.staleTip')}
              className="inline-flex items-center gap-1.5 text-caption font-semibold"
            >
              <span className={cn('h-1.5 w-1.5 rounded-full', agent.fresh ? 'bg-ok' : 'bg-danger')} aria-hidden="true" />
              <span className={agent.fresh ? 'text-ok' : 'text-danger'}>
                {agent.fresh ? t('routers.agents.active') : t('routers.agents.inactive')}
              </span>
            </span>
          ) : (
            <span title={t('routers.agent.notInstalledTip')} className="inline-flex items-center gap-1.5 text-caption font-semibold text-danger">
              <span className="h-1.5 w-1.5 rounded-full bg-danger" aria-hidden="true" />
              {t('routers.agents.notInstalled')}
            </span>
          )}
          {/* #1717: el servidor está rechazando sus pushes con 401 (token
              viejo tras un reinicio o un cambio de servidor). El primer push
              válido lo limpia, así que desaparece solo al Rearmar/Reinstalar. */}
          {agent?.rejectedAt ? (
            <span
              title={
                agent.rejectedReason === 'stale_payload'
                  ? t('routers.agents.rejectedTipStale')
                  : agent.rejectedReason === 'invalid_signature'
                    ? t('routers.agents.rejectedTipSignature')
                    : t('routers.agents.rejectedTip')
              }
              className="inline-flex items-center rounded-full border border-danger/40 bg-danger/10 px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-danger"
            >
              {t('routers.agents.rejectedBadge')}
            </span>
          ) : null}
        </div>
      </td>
      <td className="py-3 pr-3">
        {agent ? (
          agent.kind === 'netgrip' ? (
            <span
              title={t('routers.agents.netgripTip')}
              className="inline-flex items-center rounded-full border border-accent/40 bg-accent/10 px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-accent"
            >
              {t('routers.agents.kindNetgrip')}
            </span>
          ) : agent.kind === 'external' ? (
            <span
              title={t('routers.agents.externalTip', { interval: agent.interval ?? 0 })}
              className="inline-flex items-center rounded-full border border-border bg-surface px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-text-muted"
            >
              {t('routers.agents.kindExternal')}
            </span>
          ) : (
            <span className="inline-flex items-center rounded-full border border-border bg-surface px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-text-secondary">
              {t('routers.agents.kindNetpulse')}
            </span>
          )
        ) : (
          <span className="text-caption text-text-faint">-</span>
        )}
      </td>
      <td className="py-3 pr-3">
        <span className="font-mono text-caption text-text-secondary">{lastSeen}</span>
      </td>
      <td className="py-3 pr-3">
        <span className="flex items-center gap-2">
          <span className="font-mono text-caption text-text-secondary">
            {agent?.version ? (agent.kind === 'external' || agent.kind === 'netgrip' ? agent.version : `v${agent.version}`) : '-'}
          </span>
        </span>
      </td>
      <td className="py-3">
        <div className="flex flex-wrap items-center gap-2">
          {/* Agente con pulso: acciones completas. Con el agente SIN pulso
              (#1702) las acciones de recuperación siguen disponibles abajo
              (rearmar/reinstalar/copiar comando arreglan un token rechazado
              sin borrar el historial); solo se ocultan Actualizar y
              Desinstalar, que necesitan el agente vivo para tener sentido. */}
          {!isStale && (
          <>
          {/* Actualizar: self-update del agente con progreso en vivo (#243).
              NetGrip (#363): el evento SSE dispara el self-update del propio
              panel; el reinstall no aplica (no hay proceso standalone). */}
          <AgentUpgradeButton agent={agent} className="h-8" />
          {/* #1462: snapshot standalone de la config (SSE config_backup);
              el resultado se confirma al aparecer la entrada en la lista de
              backups de la unidad. #1899: sin agente la copia la hace el
              server por SSH, así que la fila de una unidad solo SSH también
              ofrece el botón. */}
          <AgentBackupButton agent={agent} routerId={backupRouterId} allowSsh={canSshBackup} className="h-8" />
          {isNetgrip ? (
            // #363: NetGrip fresco se auto-actualiza desde su panel; el hint
            // lo explica.
            <span className="text-caption text-text-muted">
              {t('routers.agents.netgripHint')}
            </span>
          ) : (
            <>
          {/* #443: Reinstalar vía SSH desde el server; siempre visible para
              admins en agentes nativos OpenWrt (la acción se mudó aquí desde
              la tarjeta Info del detalle). */}
          {canReinstall && (
            <button
              type="button"
              onClick={() => void reinstall()}
              disabled={reinstallState === 'busy'}
              title={t(isMissing ? 'routers.agents.installTip' : 'routers.agents.reinstallTip')}
              className={cn(
                'inline-flex h-8 items-center gap-1.5 rounded-lg border px-2.5 text-caption font-semibold transition-colors disabled:opacity-50',
                reinstallState === 'done'
                  ? 'border-ok/40 bg-ok/10 text-ok'
                  : reinstallState === 'fail'
                    ? 'border-danger/40 bg-danger/10 text-danger'
                    : 'border-border text-text-secondary hover:border-accent/40 hover:text-accent',
              )}
            >
              <RotateCcw className={cn('h-3.5 w-3.5', reinstallState === 'busy' && 'animate-spin')} strokeWidth={1.75} />
              {reinstallState === 'busy'
                ? t(isMissing ? 'routers.agents.installing' : 'routers.agents.reinstalling')
                : reinstallState === 'done'
                  ? t(isMissing ? 'routers.agents.installed' : 'routers.agents.reinstalled')
                  : reinstallState === 'fail'
                    ? t('routers.agents.reinstallRetry')
                    : t(isMissing ? 'routers.agents.install' : 'routers.agents.reinstall')}
            </button>
          )}
          {/* #624: Desinstalar vía SSH desde el server - libera espacio en
              routers con poco room (p. ej. UniFi 6 Lite) donde el reinstall
              no cabe; hay que quitarlo antes de reinstalar. */}
          {canUninstall && (
            <button
              type="button"
              onClick={() => void uninstall()}
              disabled={uninstallState === 'busy'}
              title={t('routers.agents.uninstallTip')}
              className={cn(
                'inline-flex h-8 items-center gap-1.5 rounded-lg border px-2.5 text-caption font-semibold transition-colors disabled:opacity-50',
                uninstallState === 'done'
                  ? 'border-ok/40 bg-ok/10 text-ok'
                  : uninstallState === 'fail'
                    ? 'border-danger/40 bg-danger/10 text-danger'
                    : 'border-border text-text-secondary hover:border-danger/40 hover:text-danger',
              )}
            >
              <Unplug className={cn('h-3.5 w-3.5', uninstallState === 'busy' && 'animate-pulse')} strokeWidth={1.75} />
              {uninstallState === 'busy'
                ? t('routers.agents.uninstalling')
                : uninstallState === 'done'
                  ? t('routers.agents.uninstalled')
                  : uninstallState === 'fail'
                    ? t('routers.agents.uninstallRetry')
                    : t('routers.agents.uninstall')}
            </button>
          )}
          {canRecover && !isNetgrip && (
            <button
              type="button"
              onClick={() => void copyCmd()}
              disabled={copyState === 'busy'}
              title={t('routers.agents.copyCmdTip')}
              className={cn(
                'inline-flex h-8 items-center gap-1.5 rounded-lg border border-border px-2.5 text-caption font-semibold text-text-secondary transition-colors hover:border-accent/40 hover:text-accent disabled:opacity-50',
                copyState === 'done' && 'border-ok/40 bg-ok/10 text-ok',
                copyState === 'fail' && 'border-danger/40 bg-danger/10 text-danger',
              )}
            >
              {copyState === 'busy' ? (
                <Clipboard className="h-3.5 w-3.5 animate-pulse" strokeWidth={1.75} />
              ) : copyState === 'done' ? (
                <Check className="h-3.5 w-3.5" strokeWidth={1.75} />
              ) : (
                <Clipboard className="h-3.5 w-3.5" strokeWidth={1.75} />
              )}
              {copyState === 'done'
                ? t('routers.agents.copied')
                : copyState === 'fail'
                  ? t('routers.agents.cmdFail')
                  : t('routers.agents.copyCmd')}
            </button>
          )}
            </>
          )}
          </>
          )}
          {/* #1702: agente inactivo (sin pulso): las acciones de recuperación
              junto a Retirar. Rearmar reinicia el servicio por SSH (primer
              intento, heartbeat stale); Reinstalar rota el token y redespliega
              (arregla el 401 de un token invalidado por un reinicio o una
              mudanza del servidor); Copiar comando es el fallback manual
              cuando el server no llega por SSH. NetGrip: solo Rearmar (el
              backend reinicia su servicio y rechaza reinstall/manual con
              netgrip_managed, y rotar el token sin aplicarlo lo dejaría en
              401 eterno). Externos: nada (sin SSH, solo Retirar). */}
          {isStale && agent && agent.kind !== 'external' && (
          <>
          <AgentRearmButton agent={agent} />
          {!isNetgrip && canReinstall && (
            <button
              type="button"
              onClick={() => void reinstall()}
              disabled={reinstallState === 'busy'}
              title={t('routers.agents.reinstallTip')}
              className={cn(
                'inline-flex h-8 items-center gap-1.5 rounded-lg border px-2.5 text-caption font-semibold transition-colors disabled:opacity-50',
                reinstallState === 'done'
                  ? 'border-ok/40 bg-ok/10 text-ok'
                  : reinstallState === 'fail'
                    ? 'border-danger/40 bg-danger/10 text-danger'
                    : 'border-border text-text-secondary hover:border-accent/40 hover:text-accent',
              )}
            >
              <RotateCcw className={cn('h-3.5 w-3.5', reinstallState === 'busy' && 'animate-spin')} strokeWidth={1.75} />
              {reinstallState === 'busy'
                ? t('routers.agents.reinstalling')
                : reinstallState === 'done'
                  ? t('routers.agents.reinstalled')
                  : reinstallState === 'fail'
                    ? t('routers.agents.reinstallRetry')
                    : t('routers.agents.reinstall')}
            </button>
          )}
          {!isNetgrip && canRecover && (
            <button
              type="button"
              onClick={() => void copyCmd()}
              disabled={copyState === 'busy'}
              title={t('routers.agents.copyCmdTip')}
              className={cn(
                'inline-flex h-8 items-center gap-1.5 rounded-lg border border-border px-2.5 text-caption font-semibold text-text-secondary transition-colors hover:border-accent/40 hover:text-accent disabled:opacity-50',
                copyState === 'done' && 'border-ok/40 bg-ok/10 text-ok',
                copyState === 'fail' && 'border-danger/40 bg-danger/10 text-danger',
              )}
            >
              {copyState === 'busy' ? (
                <Clipboard className="h-3.5 w-3.5 animate-pulse" strokeWidth={1.75} />
              ) : copyState === 'done' ? (
                <Check className="h-3.5 w-3.5" strokeWidth={1.75} />
              ) : (
                <Clipboard className="h-3.5 w-3.5" strokeWidth={1.75} />
              )}
              {copyState === 'done'
                ? t('routers.agents.copied')
                : copyState === 'fail'
                  ? t('routers.agents.cmdFail')
                  : t('routers.agents.copyCmd')}
            </button>
          )}
          </>
          )}
          {/* #1382: Retirar de la flota (server-side, cualquier kind): revoca
              el token y olvida el estado. Solo con el agente sin pulso
              (equipo apagado o quitado de la red); si vuelve hay que
              re-enrolarlo. */}
          {/* #1803: configuracion de la unidad, antes repartida entre
              Settings > Flota y el detalle de la unidad. */}
          {canRotate && (
            <button
              type="button"
              onClick={() => setConfirmRotate(true)}
              disabled={rotateState === 'busy'}
              title={t('routers.agents.rotateTip')}
              className={cn(
                'inline-flex h-8 items-center gap-1.5 rounded-lg border px-2.5 text-caption font-semibold transition-colors disabled:opacity-50',
                rotateState === 'done'
                  ? 'border-ok/40 bg-ok/10 text-ok'
                  : rotateState === 'fail'
                    ? 'border-danger/40 bg-danger/10 text-danger'
                    : 'border-border text-text-secondary hover:border-danger/40 hover:text-danger',
              )}
            >
              {rotateState === 'busy' ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" strokeWidth={1.75} />
              ) : (
                <KeyRound className="h-3.5 w-3.5" strokeWidth={1.75} />
              )}
              {rotateState === 'busy'
                ? t('routers.agents.rotating')
                : rotateState === 'done'
                  ? t('routers.agents.rotated')
                  : rotateState === 'fail'
                    ? t('routers.agents.rotateRetry')
                    : t('routers.agents.rotate')}
            </button>
          )}
          {canForgetHostKey && (
            <button
              type="button"
              onClick={() => setConfirmForget(true)}
              disabled={forgetState === 'busy'}
              title={t('routers.agents.forgetHostKeyTip')}
              className={cn(
                'inline-flex h-8 items-center gap-1.5 rounded-lg border px-2.5 text-caption font-semibold transition-colors disabled:opacity-50',
                forgetState === 'done'
                  ? 'border-ok/40 bg-ok/10 text-ok'
                  : forgetState === 'fail'
                    ? 'border-danger/40 bg-danger/10 text-danger'
                    : 'border-border text-text-secondary hover:border-danger/40 hover:text-danger',
              )}
            >
              <Fingerprint className={cn('h-3.5 w-3.5', forgetState === 'busy' && 'animate-pulse')} strokeWidth={1.75} />
              {forgetState === 'busy'
                ? t('routers.agents.forgetting')
                : forgetState === 'done'
                  ? t('routers.agents.forgotten')
                  : forgetState === 'fail'
                    ? t('routers.agents.forgetRetry')
                    : t('routers.agents.forgetHostKey')}
            </button>
          )}
          {canRemove && (
            <button
              type="button"
              onClick={() => setConfirmRemove(true)}
              disabled={removeState === 'busy'}
              title={t('routers.agents.removeTip')}
              className={cn(
                'inline-flex h-8 items-center gap-1.5 rounded-lg border px-2.5 text-caption font-semibold transition-colors disabled:opacity-50',
                removeState === 'done'
                  ? 'border-ok/40 bg-ok/10 text-ok'
                  : removeState === 'fail'
                    ? 'border-danger/40 bg-danger/10 text-danger'
                    : 'border-border text-text-secondary hover:border-danger/40 hover:text-danger',
              )}
            >
              <Trash2 className={cn('h-3.5 w-3.5', removeState === 'busy' && 'animate-pulse')} strokeWidth={1.75} />
              {removeState === 'busy'
                ? t('routers.agents.removing')
                : removeState === 'done'
                  ? t('routers.agents.removed')
                  : removeState === 'fail'
                    ? t('routers.agents.removeRetry')
                    : t('routers.agents.remove')}
            </button>
          )}
        </div>
        {reinstallMsg && reinstallState !== 'idle' && (
          <p className={cn('mt-1.5 text-caption', reinstallState === 'fail' ? 'text-danger' : 'text-text-muted')}>
            {reinstallMsg}
          </p>
        )}
        {reinstallOut && (
          <details className="mt-1.5 rounded-lg border border-border bg-canvas px-2 py-1.5" open={reinstallState === 'fail'}>
            <summary className="cursor-pointer text-caption text-text-muted">{t('routers.agents.outputTitle')}</summary>
            <pre className="mt-1 max-h-56 overflow-auto whitespace-pre-wrap break-all font-mono text-[11px] text-text-secondary">{reinstallOut}</pre>
          </details>
        )}
        {uninstallMsg && uninstallState !== 'idle' && (
          <p className={cn('mt-1.5 text-caption', uninstallState === 'fail' ? 'text-danger' : 'text-text-muted')}>
            {uninstallMsg}
          </p>
        )}
        {removeMsg && removeState !== 'idle' && (
          <p className={cn('mt-1.5 text-caption', removeState === 'fail' ? 'text-danger' : 'text-text-muted')}>
            {removeMsg}
          </p>
        )}
        {rotateMsg && rotateState !== 'idle' && (
          <p className={cn('mt-1.5 text-caption', rotateState === 'fail' ? 'text-danger' : 'text-text-muted')}>
            {rotateMsg}
          </p>
        )}
        {forgetMsg && forgetState !== 'idle' && (
          <p className={cn('mt-1.5 text-caption', forgetState === 'fail' ? 'text-danger' : 'text-text-muted')}>
            {forgetMsg}
          </p>
        )}
      </td>
    </motion.tr>
    {showTimeline && up &&
      (() => {
        // Resumen de una línea (#446): paso actual en vivo, resultado terminal
        // o último paso conocido si el reporte dejó de llegar. El detalle
        // completo (paso + HH:MM:SS) queda en tooltip y aria-label.
        const steps = up.steps ?? []
        const first = steps[0]
        const last = steps[steps.length - 1]
        const dur = first && last && steps.length >= 2 ? Math.max(1, last.ts - first.ts) : undefined
        const done = up.step === 'done' && live === undefined
        const failed = up.step === 'failed'
        const summary =
          live !== undefined
            ? `${upgradeStepText(up, t)} · ${Math.max(0, nowSec - (first?.ts ?? up.ts))}s`
            : done
              ? t('routers.agent.upgraded') +
                (dur !== undefined ? ' ' + t('routers.agent.timelineSummary', { count: steps.length, secs: dur }) : '')
              : failed
                ? `${t('routers.agent.upgradeFail')}${up.error ? `: ${up.error}` : ''}`
                : `${upgradeStepText(up, t)} · ${Math.max(0, nowSec - up.ts)}s`
        const detail = steps.map((s) => `${upgradeStepText(s, t)} ${hhmmss(s.ts)}`).join(' · ')
        return (
          <motion.tr
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            transition={{ duration: 0.2 }}
            className="border-b border-border/60 last:border-0"
          >
            <td colSpan={6} className="pb-2 pt-0">
              <div
                role="status"
                aria-live="polite"
                title={detail}
                aria-label={`${t('routers.agent.timeline')}: ${detail}`}
                className="flex items-center gap-2 overflow-hidden whitespace-nowrap rounded-lg bg-canvas/60 px-3 py-1 text-caption"
              >
                {live !== undefined ? (
                  <Loader2 className="h-3 w-3 shrink-0 animate-spin text-accent" strokeWidth={2} aria-hidden="true" />
                ) : done ? (
                  <Check className="h-3 w-3 shrink-0 text-ok" strokeWidth={2} aria-hidden="true" />
                ) : (
                  <Clock className={cn('h-3 w-3 shrink-0', failed ? 'text-danger' : 'text-text-muted')} strokeWidth={2} aria-hidden="true" />
                )}
                <span className="shrink-0 text-label font-medium uppercase text-text-muted">{t('routers.agent.timeline')}</span>
                <span className={cn('truncate font-mono', failed ? 'text-danger' : done ? 'text-ok' : 'text-text-secondary')}>
                  {summary}
                </span>
                {live !== undefined && up.step === 'downloading' && (up.pct ?? 0) > 0 && (
                  <span className="h-1 w-16 shrink-0 overflow-hidden rounded-full bg-border" aria-hidden="true">
                    <span className="block h-full rounded-full bg-accent transition-[width]" style={{ width: `${up.pct ?? 0}%` }} />
                  </span>
                )}
              </div>
            </td>
          </motion.tr>
        )
      })()}
      {/* #1382: confirmación propia (no window.confirm) de la retirada del
          agente de la flota. */}
      <AlertDialog open={confirmRemove} onOpenChange={setConfirmRemove}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('routers.agents.removeTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('routers.agents.removeConfirm', { router: router?.name ?? slug })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('settings.users.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => void remove()}
              className="bg-danger text-danger-foreground hover:bg-danger/90"
            >
              {t('routers.agents.remove')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
      {/* #1803: confirmaciones de las dos acciones de configuracion. */}
      <AlertDialog open={confirmRotate} onOpenChange={setConfirmRotate}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('settings.routers.rotateTokenTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('settings.routers.rotateTokenCaption', { name: router?.name ?? slug })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('settings.users.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                setConfirmRotate(false)
                void rotateToken()
              }}
              className="bg-danger text-danger-foreground hover:bg-danger/90"
            >
              {t('settings.routers.regenerateToken')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
      <AlertDialog open={confirmForget} onOpenChange={setConfirmForget}>
        <AlertDialogContent className="border-danger/40 bg-surface">
          <AlertDialogHeader>
            <AlertDialogTitle>{t('routerDetail.hostKeyForgetDialogTitle')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t('routerDetail.hostKeyForgetDialogDesc', { name: router?.name ?? slug })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => {
                setConfirmForget(false)
                void forgetHostKey()
              }}
              className="bg-destructive text-white hover:bg-destructive/90"
            >
              {t('routerDetail.hostKeyForgetConfirm')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}

/** Switch embebido anunciándose por broadcast sin parar (#291). */
interface DiscoveredAgent {
  ip: string
  dev: string
  fw?: string
  ports?: number
  lastSeen: number
}

/** Franja de descubrimiento: switches RTLPlayground encontrados en la LAN
 * esperando pareado (slug + token + comando beacon). Solo admin (#291). */
function DiscoveredStrip() {
  const { t } = useTranslation()
  const auth = useAuth()
  const { createAgentInstall } = useNetPulse()
  const [found, setFound] = useState<DiscoveredAgent[]>([])
  const [slugByIp, setSlugByIp] = useState<Record<string, string>>({})
  const [pairByIp, setPairByIp] = useState<Record<string, { token?: string; error?: string; busy?: boolean }>>({})

  useEffect(() => {
    if (auth?.role !== 'admin') return
    let disposed = false
    const load = async () => {
      try {
        const res = await fetch('/api/agents/discovered', { signal: AbortSignal.timeout(4000) })
        if (!res.ok) return
        const j = (await res.json()) as { discovered?: DiscoveredAgent[] }
        if (!disposed) setFound(j.discovered ?? [])
      } catch {
        /* sin candidatos o sin sesión */
      }
    }
    void load()
    const id = window.setInterval(load, 30_000)
    return () => {
      disposed = true
      window.clearInterval(id)
    }
  }, [auth?.role])

  if (auth?.role !== 'admin' || found.length === 0) return null

  const pair = async (ip: string) => {
    const slug = (slugByIp[ip] ?? '').trim().toLowerCase().replace(/[^a-z0-9-]/g, '')
    if (!slug) return
    setPairByIp((m) => ({ ...m, [ip]: { busy: true } }))
    const res = await createAgentInstall(slug)
    setPairByIp((m) => ({
      ...m,
      [ip]: res && res.token ? { token: res.token } : { error: 'fail' },
    }))
  }

  return (
    <div className="mb-4 flex flex-col gap-2 rounded-2xl border border-accent/30 bg-accent/5 p-4" role="status">
      <p className="flex items-center gap-2 text-caption font-semibold text-accent">
        <Radar className="h-4 w-4 animate-pulse" strokeWidth={1.75} aria-hidden="true" />
        {t('routers.agents.discoveredTitle', { count: found.length })}
      </p>
      {found.map((c) => {
        const pairState = pairByIp[c.ip] ?? {}
        return (
          <div key={c.ip} className="flex flex-wrap items-center gap-2 rounded-xl bg-surface px-3.5 py-2.5">
            <span className="font-mono text-caption text-text-secondary">{c.ip}</span>
            <span className="text-caption font-medium text-text-primary">{c.dev}</span>
            {c.fw && <span className="rounded-full border border-border px-2 py-0.5 font-mono text-[10px] text-text-muted">{c.fw}</span>}
            {pairState.token ? (
              <code className="min-w-0 flex-1 truncate rounded-lg bg-canvas px-2 py-1 font-mono text-caption text-ok" title={`beacon <ip-netpulse> <token>`}>
                beacon &lt;ip-netpulse&gt; {pairState.token.slice(0, 12)}…
              </code>
            ) : (
              <>
                <input
                  value={slugByIp[c.ip] ?? ''}
                  onChange={(e) => setSlugByIp((m) => ({ ...m, [c.ip]: e.target.value }))}
                  placeholder={t('routers.agents.discoveredSlug')}
                  aria-label={t('routers.agents.discoveredSlug')}
                  className="h-8 w-36 rounded-lg border border-border bg-canvas px-2.5 font-mono text-caption text-text-primary outline-none focus:border-accent/50"
                />
                <button
                  type="button"
                  onClick={() => void pair(c.ip)}
                  disabled={pairState.busy}
                  className="inline-flex h-8 items-center rounded-lg bg-accent px-3 text-caption font-semibold text-canvas transition-opacity hover:opacity-90 disabled:opacity-50"
                >
                  {pairState.busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" strokeWidth={2} aria-hidden="true" /> : t('routers.agents.discoveredPair')}
                </button>
                {pairState.error && <span className="text-caption text-danger">{t('routers.agents.discoveredFail')}</span>}
              </>
            )}
            <span className="ml-auto text-caption text-text-muted">{t('routers.agents.discoveredHint')}</span>
          </div>
        )
      })}
    </div>
  )
}

/** Sección de flota de agentes (issue #245): registrados + routers agent-only
 * sin agente. Vive al final de la página /routers (#284). */
export function AgentsSection() {
  const { t } = useTranslation()
  const { agents, routers, devices } = useNetPulse()

  // Facet overrides (agent rows folded into a host device): the Agents table
  // must not re-mint a "second host" identity for a faceted slug — label it
  // with the facet name and the device it folds into instead of a bare slug.
  const [facetBySlug, setFacetBySlug] = useState<Record<string, { name?: string; parentName?: string }>>({})
  useEffect(() => {
    let dead = false
    fetch('/api/topology/overrides')
      .then((r) => (r.ok ? r.json() : { overrides: [] }))
      .then((j) => {
        if (dead) return
        const m: Record<string, { name?: string; parentName?: string }> = {}
        for (const o of (j.overrides ?? []) as { mac: string; kind: string; name?: string; parent?: string }[]) {
          if (o.kind !== 'facet') continue
          const dev = devices.find((d) => d.mac.toUpperCase() === (o.parent ?? '').toUpperCase())
          m[o.mac] = { name: o.name || undefined, parentName: dev?.name || undefined }
        }
        setFacetBySlug(m)
      })
      .catch(() => {})
    return () => { dead = true }
  }, [devices])

  // Filas: agentes registrados (por slug) + routers agent-only sin agente.
  const rows = useMemo(() => {
    const out: { agent?: AgentInfo; router?: Router }[] = agents.map((a) => ({
      agent: a,
      router: findRouterFor(routers, a),
    }))
    // #483: también fila para TODO router nativo OpenWrt sin agente (no solo
    // agent-only): el botón Instalar registra el agente y lo despliega por
    // SSH. El emparejamiento usa las tres claves (routerId de tabla, slug y
    // hostname del board) para no duplicar filas en routers legacy cuyo id
    // de overview difiere del id de tabla.
    for (const r of routers) {
      if (!isOpenWrtType(r.type)) continue
      const covered = agents.some((a) => agentMatchesRouter(a, r.id))
      if (!covered) out.push({ router: r })
    }
    return out
  }, [agents, routers])

  // #691: reloj compartido de 1 s para TODA la tabla (relativos de "Visto" y
  // progreso de timelines). Antes el ticker solo corría dentro de una fila con
  // timeline de upgrade visible: sin upgrades en marcha la celda "Visto" se
  // quedaba congelada entre snapshots y saltaba hacia atrás con cada push del
  // agente (oscilación 39-44-18-23 s del reporte).
  const [nowSec, setNowSec] = useState(() => Math.floor(Date.now() / 1000))
  const hasRows = rows.length > 0
  useEffect(() => {
    if (!hasRows) return
    const timer = window.setInterval(() => setNowSec(Math.floor(Date.now() / 1000)), 1000)
    return () => window.clearInterval(timer)
  }, [hasRows])

  const down = rows.filter(({ agent }) => (agent ? !agent.fresh : true)).length
  const total = rows.length

  return (
    <section className="rounded-2xl border border-border bg-surface p-5 md:p-6" aria-labelledby="agents-section-title">
      <div className="mb-4">
        <h2 id="agents-section-title" className="font-display text-h2 text-text-primary">{t('routers.agents.title')}</h2>
        <p className="text-caption text-text-muted">{t('routers.agents.subtitle', { total, down })}</p>
      </div>
      <DiscoveredStrip />
      {rows.length === 0 ? (
        <p className="py-8 text-center text-sm text-text-secondary">{t('routers.agents.empty')}</p>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead>
              <tr className="border-b border-border">
                <th className="pb-2.5 pr-3 text-label font-medium uppercase text-text-muted">{t('routers.agents.colDevice')}</th>
                <th className="pb-2.5 pr-3 text-label font-medium uppercase text-text-muted">{t('routers.agents.colStatus')}</th>
                <th className="pb-2.5 pr-3 text-label font-medium uppercase text-text-muted">{t('routers.agents.colAgent')}</th>
                <th className="pb-2.5 pr-3 text-label font-medium uppercase text-text-muted">{t('routers.agents.colLastSeen')}</th>
                <th className="pb-2.5 pr-3 text-label font-medium uppercase text-text-muted">{t('routers.agents.colVersion')}</th>
                <th className="pb-2.5 text-label font-medium uppercase text-text-muted">{t('routers.agents.colActions')}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map(({ agent, router }) => (
                <AgentRow key={agent?.slug ?? router?.id ?? ''} agent={agent} router={router} nowSec={nowSec} facet={agent ? facetBySlug[agent.slug] : undefined} />
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}
