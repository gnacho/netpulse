/**
 * Lectura del sobre de error de la API y su texto traducido (#2465).
 *
 * `writeError` responde `{error, message}` con el código estable en `error` y
 * la frase en `message`, redactada en el servidor y en castellano. Aplicar un
 * plan hacía `throw new Error(await res.text())` y el `catch` lo pintaba con
 * `String(e)`, así que al operador le llegaba el JSON entero:
 *
 *     Error: {"error":"insecure_agent_transport","message":"el agente sigue
 *     en HTTP; los comandos privilegiados exigen HTTPS"}
 *
 * La frase útil estaba ahí dentro, envuelta en llaves y una clave que nadie
 * tiene por qué conocer, y en un idioma que no es el del panel (arranca en
 * inglés). La misma página ya lo hacía mejor cuarenta líneas más arriba, al
 * generar el plan, pero tampoco traducía.
 *
 * Aquí el código manda: si hay clave para él, el texto es el del idioma del
 * panel; si no, se enseña la frase del servidor TAL CUAL. Ese respaldo no es
 * pereza: los códigos con detalle variable (`probe_failed` lleva el error de
 * SSH, `module_error` el del módulo, `unknown_module` el nombre) llevan la
 * información DENTRO del mensaje, y cambiarla por una frase enlatada
 * escondería lo único que sirve para diagnosticar. Igual que `MqttCard`, que
 * enseña el código crudo antes que ocultar nada tras un mensaje genérico.
 */
import type { TFunction } from 'i18next'

export type ApiErrorEnvelope = { code: string; message: string }

/**
 * Lee `{error, message}` de una respuesta fallida.
 *
 * Un cuerpo que no es JSON (un 502 de un proxy, una página de error) deja el
 * código vacío y devuelve el texto, que es lo que había antes de esto y sigue
 * siendo lo más honesto: enseñar lo que llegó.
 */
export async function readApiError(res: Response): Promise<ApiErrorEnvelope> {
  // El cuerpo se lee UNA vez: `res.json()` lo consume, así que un `res.text()`
  // en el catch devuelve la cadena vacía y el respaldo se pierde. Lo cazó la
  // prueba del 502 de un proxy, que es justo cuando hace falta.
  const text = await res.text().catch(() => '')
  try {
    const body = JSON.parse(text) as { error?: string; code?: string; message?: string }
    if (body && typeof body === 'object') {
      return { code: body.error || body.code || '', message: body.message || '' }
    }
  } catch {
    /* no era JSON: se enseña lo que llegó */
  }
  return { code: '', message: text }
}

/**
 * Texto para el operador: traducción por código, con la frase del servidor y
 * el `statusText` como respaldos sucesivos.
 *
 * `ns` es el prefijo de las claves (`orchestration.errors` para los planes).
 * Una clave que falta devuelve su propio nombre en i18next, así que se
 * comprueba que la traducción existe antes de usarla: un `orchestration.errors.x`
 * en pantalla sería peor que el JSON que esto viene a quitar.
 */
export function apiErrorText(
  envelope: ApiErrorEnvelope,
  t: TFunction,
  ns: string,
  res?: { statusText?: string },
): string {
  if (envelope.code) {
    const key = `${ns}.${envelope.code}`
    const text = t(key)
    if (text && text !== key) return text
  }
  return envelope.message || res?.statusText || ''
}
