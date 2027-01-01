# Beacon en switches Realtek

[English version](RTL-SWITCH-BEACON.md)

NetPulse puede recibir estado de bocas, contadores y la tabla de reenvío MAC directamente desde un switch Realtek compatible que ejecute RTLPlayground. El switch envía datagramas UDP a NetPulse, sin agente Linux ni scraper intermedio.

Esta vía exige una instalación avanzada de firmware. El beacon de NetPulse se mantiene en el [fork gnacho/RTLPlayground](https://github.com/gnacho/RTLPlayground), no en el RTLPlayground original. Instalarlo sustituye el firmware del switch.

## Qué recibe NetPulse

Con un build reciente del beacon, NetPulse puede mostrar:

- Estado y velocidad negociada de cada boca cada 30 segundos.
- Contadores acumulados de tramas y bytes, con tasas calculadas por el servidor.
- Errores por boca cuando el firmware incluye los campos `ie` y `oe`.
- Tabla de reenvío MAC cada 300 segundos.
- Versión de firmware, MAC de gestión y uptime cuando el build los incluye.

El beacon no aporta CPU, RAM ni temperatura del switch. La emisión LLDP y el tratamiento RMA son funciones de configuración del switch documentadas en la guía del firmware.

Un build que recibe LLDP puede enviar además los vecinos aprendidos, como sección opcional `lldp` (#2184). Cada entrada lleva el número de boca local, el id de chasis o el nombre del sistema remoto, la primera dirección de gestión, las capacidades activas y la descripción del puerto remoto. La sección es opcional y acotada: 64 vecinos como máximo y 128 caracteres por campo de texto, así que cuesta unos 80 a 120 bytes por vecino en el datagrama. Un build sin la sección simplemente no la envía, y el servidor conserva entonces los últimos vecinos conocidos; una lista vacía significa que el switch no recibió nada, que no es lo mismo que no saberlo.

Hoy un dispositivo alimentado por beacon no puede usar SNMP como segunda fuente en NetPulse. El SNMP opcional del firmware puede utilizarse de forma independiente, pero no añade otra fuente al mismo dispositivo de NetPulse.

## Requisitos

- Un switch web-managed RTL8372 o RTL8373 soportado y su perfil `MACHINE` exacto. Consulta la [lista de dispositivos soportados](https://github.com/logicog/RTLPlayground/blob/main/doc/supported_devices.md).
- Un método para respaldar y restaurar la flash original. RTLPlayground recomienda una pinza SOIC para recuperación. Una actualización fallida puede impedir que el switch arranque.
- Conectividad de red desde el switch hasta el listener UDP de NetPulse.
- Un slug de agente único. El slug se compila en el firmware y debe coincidir con el agente registrado en NetPulse.

Sigue la [guía de firmware y beacon](https://github.com/gnacho/RTLPlayground/blob/netpulse/beacon-octets/doc/beacon.md) para el build reproducible, la instalación del firmware, la configuración de bocas y la referencia del datagrama. La guía usa un tag fijo y distingue los campos añadidos en commits posteriores.

## 1. Activa el listener UDP

Define la dirección del listener en el entorno del servidor NetPulse y reinicia el servidor mediante tu proceso habitual de despliegue:

```sh
NETPULSE_BEACON_LISTEN=:5140
```

Un valor vacío desactiva el listener. Permite UDP 5140 entrante desde el switch en cualquier firewall intermedio.

## 2. Registra el agente

Crea un switch gestionado en NetPulse con la dirección de su consola y después genera su token de agente mediante la API de administración:

```text
POST /api/agents
Content-Type: application/json

{"slug":"edge-switch"}
```

El endpoint requiere una sesión de administrador y devuelve el token. Crear o rotar un token invalida el anterior.

Usa el mismo identificador `edge-switch` en los dos literales de slug compilados en `beacon.c` antes de construir el firmware. No reutilices el slug de otro switch.

## 3. Configura el switch

Desde la consola de comandos de RTLPlayground, define la dirección de NetPulse y el token del agente:

```text
beacon 192.0.2.10 <agent-token>
```

Sustituye `192.0.2.10` por la dirección del servidor NetPulse. Este comando inicia el envío periódico de estado y FDB. Admite dos argumentos porque el slug ya está compilado en el firmware.

Comandos útiles:

```text
beacon                 # muestra el estado
beacon fdb             # muestra si el envío FDB está activo
beacon fdb off         # desactiva FDB en runtime
beacon fdb on          # activa FDB en runtime
beacon off             # detiene el beacon
```

Para anunciar el switch por LLDP sin reenviar tramas LLDP reservadas a otras bocas, la guía del firmware documenta además:

```text
lldp on
rma 0e drop
```

Guarda la configuración de arranque con el mecanismo normal de RTLPlayground. Las ramas actuales del beacon incluyen los arreglos de guardado en flash. La guía del firmware las distingue de los builds alpha antiguos.

## Seguridad

El beacon v1 envía el token en claro y no firma los datagramas UDP. Úsalo solo en una LAN o red de gestión de confianza. No expongas UDP 5140 a redes no confiables ni a internet.

NetPulse valida el hash del token, limita peticiones por IP de origen y registra cambios de secuencia sospechosos. Estos controles no cifran el tráfico.

## Verificación y diagnóstico

1. Comprueba con `beacon` que el switch tiene la dirección esperada de NetPulse.
2. Confirma que el slug compilado coincide con el agente registrado y que el token no ha sido rotado.
3. Comprueba que UDP 5140 alcanza el listener de NetPulse.
4. Busca mensajes `[netpulse:beacon]` en el log del servidor. Ahí se registran datagramas malformados, tokens inválidos y anomalías de secuencia.
5. Espera el siguiente datagrama de estado de 30 segundos. Las actualizaciones FDB llegan cada 300 segundos cuando están activas.

El datagrama FDB tiene un presupuesto de tamaño fijo. Que falte una MAC en una actualización no demuestra que el cliente haya desaparecido.

El servidor web de RTLPlayground atiende una conexión cada vez. Evita peticiones paralelas contra su consola. Esto no afecta al envío UDP del beacon.

## Actualizar el firmware desde el panel (#2354)

Un switch gestionado no tiene agente ni sysupgrade: su firmware se escribe subiendo la imagen a su consola web. Cuando el servidor puede alcanzar esa consola, la página de firmware muestra una sección aparte para estos switches.

El flujo tiene dos pasos que no se mezclan:

1. `POST /api/switch-firmware/{slug}/image` sube la imagen al servidor y la valida sin abrir conexión con el switch: tamaño múltiplo de 512, como mucho 1024576 bytes, y CRC16 sobre el fichero completo igual a `0xb001`, que es el valor que exige el updater del firmware. Una imagen que no cumple se rechaza con el motivo. La imagen validada queda guardada en `DATA_DIR/firmware-switches/<slug>/` con su versión embebida (`v0.1.0-<sha>`) en el nombre.
2. `POST /api/switch-firmware/{slug}/flash` escribe la imagen en el switch: login en su consola, subida `multipart/form-data` en el campo `uploadedfile`, y espera a que el switch vuelva y reporte la versión de la imagen. Requiere `confirm` con el slug exacto.

Mientras dura el flasheo, el sondeo de consola de ese switch queda pausado: la consola sirve una petición a la vez y cada login regenera la sesión. Al terminar se reanuda y la versión cacheada se refresca.

El estado del flasheo vive en memoria del servidor y la interfaz lo consulta cada 3 segundos. Si el servidor se reinicia a mitad, el estado se pierde pero el switch ya tiene lo que se escribió.

Esta placa no tiene slot A/B. Cortar la corriente durante la escritura deja el switch sin arranque y hay que recuperarlo con pinza SPI y un volcado original. El panel lo avisa en el diálogo de confirmación, no en la letra pequeña.

Los routers OpenWrt y GL.iNet no pasan por esta vía: siguen con su flujo de owut y URL en la misma página.
