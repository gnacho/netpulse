#!/bin/bash
# NetPulse — script de actualización (lo lanza el updater del backend, corre
# como netpulse). Único flujo soportado: Go.
#   - Go   (/opt/netpulse/server-go/netpulse): git pull → binario precompilado
#          de CI (go-latest) → verificación sha256 → swap atómico → reinicio
#          diferido.
# Progreso (issue #280): cada paso emite STEP:<nombre> y los hitos largos
# PROGRESS:<0-100>; el updater los reenvía al frontend vía SSE.
#
# Safeguards (issue #425):
#   - Backup de .ssh/ y de la BD antes de tocar nada.
#   - Restauración automática de .ssh/ si git lo borró o regeneró.
#   - El binario anterior se conserva como .prev hasta que el post-update
#     healthcheck pase.
#   - Si tras el reinicio no se ven routers, se hace rollback al binario,
#     claves y BD anteriores y se reinicia de nuevo.
set -e

# ---------------------------------------------------------------- funciones
# Van arriba y el script se puede cargar con NETPULSE_UPDATE_LIB_ONLY=1 para
# probarlas sin ejecutar nada (deploy/tests/update-fetch.test.sh). Es la única
# forma de tener un gate real sobre esto: el cuerpo del script instala un
# binario y reinicia un servicio, así que no se puede ejecutar en CI.

# fetch_retry URL DESTINO — descarga con reintentos y espera creciente.
#
# Un asset recién publicado es direccionable antes de estar servible, y la
# descarga devuelve 403 durante esa ventana (#2414). Sin reintento, el updater
# se iba al fallback del asset más reciente, que puede ser otro commit, y
# además se quedaba sin el digest, de modo que los dos safeguards caían a la
# vez. Reintentar es más barato que cualquiera de las dos consecuencias.
fetch_retry() {
  url="$1"
  dest="$2"
  attempts="${FETCH_ATTEMPTS:-4}"
  delay="${FETCH_DELAY:-5}"
  i=1
  while [ "$i" -le "$attempts" ]; do
    if curl -fsSL -m 300 "$url" -o "$dest"; then
      if [ "$i" -gt 1 ]; then echo "descarga conseguida en el intento $i"; fi
      return 0
    fi
    if [ "$i" -lt "$attempts" ]; then
      echo "aviso: la descarga falló (intento $i de $attempts); reintento en ${delay}s"
      sleep "$delay"
      delay=$((delay * 2))
    fi
    i=$((i + 1))
  done
  return 1
}

# asset_digest FICHERO_JSON NOMBRE_ASSET — imprime el sha256 publicado, si hay.
asset_digest() {
  [ -s "$1" ] || return 0
  awk -v want="\"$2\"" '$0 ~ "\"name\": *" want {f=1} f && /"digest"/ {print; exit}' "$1" |
    grep -oE 'sha256:[0-9a-f]+' || true
}

# asset_newest FICHERO_JSON ARCH — imprime el asset MÁS RECIENTE de esa
# arquitectura, por updated_at.
#
# El fallback anterior era `grep -oP ... | head -1`, y la API devuelve los
# assets ordenados por NOMBRE, que aquí empieza por el sha del commit: el
# "primero" es el de hex más bajo, no el último publicado (#2414). Medido en
# la release go-latest real, head -1 daba 03c47974 cuando el reciente era
# 9ad87d0c. Instalar un commit arbitrario es peor que instalar el anterior,
# porque puede ser más viejo que el que ya está puesto.
asset_newest() {
  [ -s "$1" ] || return 0
  python3 -c '
import json, sys
try:
    assets = json.load(open(sys.argv[1])).get("assets") or []
except Exception:
    sys.exit(0)
cand = [a for a in assets
        if a.get("name", "").startswith("netpulse-server-")
        and a.get("name", "").endswith("-linux-" + sys.argv[2] + ".tar.gz")
        and a.get("state") == "uploaded"]
if cand:
    print(max(cand, key=lambda a: a.get("updated_at") or "")["name"])
' "$1" "$2" 2>/dev/null || true
}

# health_is_new JSON SEGUNDOS_DESDE_EL_REINICIO — ¿contesta el proceso NUEVO?
#
# El paso verify preguntaba a /api/health nada más tocar el flag de reinicio,
# y el reinicio es DIFERIDO (lo hace una unidad systemd.path). El proceso
# VIEJO sigue sirviendo y contesta devicesTotal>0 en la primera vuelta, así
# que el healthcheck daba OK sin haber comprobado el binario nuevo: el
# "healthcheck OK" lo firmaba la versión que íbamos a sustituir (#2414).
# Medido: el servicio arrancó después del STEP:done.
#
# uptimeSec distingue los dos procesos sin tocar la API: el nuevo no puede
# llevar arriba más tiempo del transcurrido desde que pedimos el reinicio. El
# margen absorbe el redondeo a segundos del contador.
health_is_new() {
  echo "$1" | python3 -c '
import sys, json
elapsed = int(sys.argv[1])
margin = int(sys.argv[2])
try:
    up = json.load(sys.stdin).get("uptimeSec")
except Exception:
    sys.exit(1)
if up is None:
    sys.exit(2)
sys.exit(0 if up <= elapsed + margin else 1)
' "$2" "${HEALTH_UPTIME_MARGIN:-10}" 2>/dev/null
}

if [ -n "${NETPULSE_UPDATE_LIB_ONLY:-}" ]; then
  return 0 2>/dev/null || exit 0
fi
# ------------------------------------------------------------ fin funciones

REPO_ROOT="${REPO_ROOT:-/opt/netpulse}"
DATA_DIR="${DATA_DIR:-/opt/netpulse/server/data}"
RESTART_DIR="${RESTART_DIR:-/opt/netpulse/server-go/data}"
SERVER_BIN="${SERVER_BIN:-/opt/netpulse/server-go/netpulse}"
PORT="${PORT:-3000}"
HEALTH_URL="http://127.0.0.1:${PORT}/api/health"

cd "$REPO_ROOT"

SSH_DIR="$DATA_DIR/.ssh"
DB_FILE="${DB_DIR:-$DATA_DIR}/netpulse.db"
BACKUP_DIR="$DATA_DIR/.update-backup-$(date +%Y%m%d-%H%M%S)"
PREV_BIN="$SERVER_BIN.prev"

mkdir -p "$BACKUP_DIR"

echo "STEP:backup"
# Respaldo de las claves SSH (si no existe, no hay nada que proteger).
if [ -d "$SSH_DIR" ]; then
  cp -a "$SSH_DIR" "$BACKUP_DIR/"
  echo "copia de seguridad de .ssh en $BACKUP_DIR/.ssh"
fi
# Respaldo consistente de la BD. Preferimos sqlite3 VACUUM INTO; si no está
# disponible, usamos Python; como último recurso cp (a riesgo del admin).
if [ -f "$DB_FILE" ]; then
  if command -v sqlite3 >/dev/null 2>&1; then
    sqlite3 "$DB_FILE" ".backup '$BACKUP_DIR/netpulse.db'" || cp -a "$DB_FILE" "$BACKUP_DIR/netpulse.db"
  elif python3 -c "import sqlite3" >/dev/null 2>&1; then
    python3 - <<PYEOF
import sqlite3, sys
src, dst = "$DB_FILE", "$BACKUP_DIR/netpulse.db"
try:
    c = sqlite3.connect(src)
    c.execute("VACUUM INTO ?", (dst,))
    c.close()
except Exception as e:
    print(e, file=sys.stderr)
    sys.exit(1)
PYEOF
  else
    cp -a "$DB_FILE" "$BACKUP_DIR/netpulse.db"
  fi
  # La BD con las series comprime a un tercio y con KEEP=3 son cientos de MB
  # en un disco pequeño (#1862). Sin gzip se queda sin comprimir.
  if command -v gzip >/dev/null 2>&1 && gzip -9 "$BACKUP_DIR/netpulse.db" 2>/dev/null; then
    echo "copia de seguridad de BD comprimida en $BACKUP_DIR/netpulse.db.gz"
  else
    rm -f "$BACKUP_DIR/netpulse.db.gz"
    echo "copia de seguridad de BD en $BACKUP_DIR/netpulse.db"
  fi
fi

echo "STEP:fetch"
# Dos layouts soportados:
#   - rolling (dev): REPO_ROOT es un clone git → fetch + reset al main.
#   - estable (install.sh / CT): REPO_ROOT es solo el árbol de fuentes, sin
#     .git (el fetch moría aquí y el update abortaba). El único dato que
#     necesita el flujo Go es el SHA de main, que se resuelve vía ls-remote
#     anónimo (repo público).
if git -C "$REPO_ROOT" rev-parse --git-dir >/dev/null 2>&1; then
  timeout 60 git -C "$REPO_ROOT" fetch origin main
  git -C "$REPO_ROOT" reset --hard origin/main
  SHA=$(git -C "$REPO_ROOT" rev-parse HEAD)
else
  echo "aviso: $REPO_ROOT no es un clone git (layout estable); resolviendo HEAD de main vía ls-remote"
  SHA=$(timeout 60 git ls-remote https://github.com/gnacho/netpulse.git refs/heads/main | awk '{print $1}')
  if [ -z "$SHA" ]; then
    echo "ERROR: no se pudo resolver el HEAD de main (red o git ausente)"
    exit 1
  fi
fi

# Si git reset --hard (o git clean) eliminó .ssh, lo restauramos desde el
# backup. Esto es lo que pasó en issue #425.
if [ -d "$BACKUP_DIR/.ssh" ]; then
  if [ ! -d "$SSH_DIR" ] || [ ! -f "$SSH_DIR/id_ed25519" ] || [ ! -f "$SSH_DIR/id_ed25519.pub" ]; then
    rm -rf "$SSH_DIR"
    cp -a "$BACKUP_DIR/.ssh" "$DATA_DIR/"
    chmod 700 "$SSH_DIR" 2>/dev/null || true
    chmod 600 "$SSH_DIR/id_ed25519" 2>/dev/null || true
    chmod 644 "$SSH_DIR/id_ed25519.pub" "$SSH_DIR/known_hosts" 2>/dev/null || true
    echo "restaurada .ssh desde copia de seguridad"
  fi
fi

if [ -f "$SERVER_BIN" ]; then
  # ---------------- Flujo Go ----------------
  echo "STEP:download"
  ARCH=$(uname -m)
  case "$ARCH" in
    x86_64)  ARCH=amd64 ;;
    aarch64) ARCH=arm64 ;;
    *) echo "arquitectura no soportada: $ARCH"; exit 1 ;;
  esac
  ASSET="netpulse-server-$SHA-linux-$ARCH.tar.gz"
  rm -rf /opt/netpulse/server-go/pkg.new
  mkdir -p /opt/netpulse/server-go/pkg.new
  # Metadatos de la prerelease go-latest: fallback de asset + digest sha256
  # para el paso verify. Si la llamada falla, el flujo sigue (fallback solo
  # con el asset exacto del commit).
  RELEASE_JSON=/tmp/netpulse-go-release.json
  fetch_release_json() {
    curl -fsSL -m 30 "https://api.github.com/repos/gnacho/netpulse/releases/tags/go-latest" -o "$RELEASE_JSON" || rm -f "$RELEASE_JSON"
  }
  fetch_release_json
  # 1) asset exacto del commit, con reintentos: un asset recién publicado
  #    devuelve 403 durante unos segundos y sin reintentar nos íbamos al
  #    fallback (otro commit) perdiendo además el digest (#2414);
  # 2) si de verdad no existe (commit sin cambios en server-go/ ni app/), el
  #    asset más reciente de esta arquitectura.
  if ! fetch_retry "https://github.com/gnacho/netpulse/releases/download/go-latest/$ASSET" /tmp/netpulse-go.tgz; then
    fetch_release_json
    ASSET=$(asset_newest "$RELEASE_JSON" "$ARCH")
    if [ -n "$ASSET" ] && fetch_retry "https://github.com/gnacho/netpulse/releases/download/go-latest/$ASSET" /tmp/netpulse-go.tgz; then
      echo "aviso (#471): sin asset para el commit $SHA; instalando el más reciente ($ASSET). El updater seguirá ofreciendo actualización hasta que main publique un asset propio de su SHA."
      # El fallback decía qué asset instalaba, pero no que fuera OTRO commit:
      # el aviso pasaba de largo en el log y el historial registraba una
      # versión que no es la que corre (#2414). Se dice con el sha delante.
      RESOLVED_SHA=$(printf '%s' "$ASSET" | grep -oE '[0-9a-f]{7,40}' | head -1)
      if [ -n "$RESOLVED_SHA" ] && [ "$RESOLVED_SHA" != "$SHA" ]; then
        echo "AVISO: se instala el commit $RESOLVED_SHA, NO el pedido $SHA"
      fi
    else
      echo "ERROR: sin binario en CI para $ARCH (el CT no puede compilar Go)"
      exit 1
    fi
  fi
  echo "PROGRESS:55"

  echo "STEP:verify"
  # Digest sha256 del asset publicado por la API de GitHub. Si el campo no
  # viene (release sin digest), se avisa y continúa; si viene y NO coincide,
  # aborta (el tarball no es el publicado por CI).
  DIGEST=$(asset_digest "$RELEASE_JSON" "$ASSET")
  if [ -z "$DIGEST" ]; then
    # Los metadatos se pidieron ANTES de la descarga: si el asset acababa de
    # publicarse, la respuesta cacheada aún no lo listaba y nos quedábamos sin
    # digest justo en el despliegue recién salido de CI, que es cuando más
    # falta hace. Se vuelve a preguntar antes de rendirse (#2414).
    fetch_release_json
    DIGEST=$(asset_digest "$RELEASE_JSON" "$ASSET")
    if [ -n "$DIGEST" ]; then echo "digest obtenido al refrescar los metadatos"; fi
  fi
  if [ -n "$DIGEST" ]; then
    echo "verificando $ASSET contra $DIGEST"
    echo "${DIGEST#sha256:}  /tmp/netpulse-go.tgz" | sha256sum -c - || { echo "ERROR: sha256 del asset no coincide"; exit 1; }
  else
    echo "aviso: la API no publicó digest para $ASSET; verificación omitida"
  fi
  tar xzf /tmp/netpulse-go.tgz -C /opt/netpulse/server-go/pkg.new
  echo "PROGRESS:75"

  echo "STEP:install"
  # Swap atómico: conservamos el anterior como .prev hasta pasar el healthcheck.
  chmod +x /opt/netpulse/server-go/pkg.new/netpulse
  mv "$SERVER_BIN" "$PREV_BIN"
  if ! mv /opt/netpulse/server-go/pkg.new/netpulse "$SERVER_BIN"; then
    # Swap falló: intentar devolver el anterior y abortar.
    mv "$PREV_BIN" "$SERVER_BIN"
    rm -rf /opt/netpulse/server-go/pkg.new /tmp/netpulse-go.tgz "$RELEASE_JSON"
    echo "ERROR: swap del binario falló"
    exit 1
  fi
  rm -rf /opt/netpulse/server-go/pkg.new /tmp/netpulse-go.tgz "$RELEASE_JSON"

  echo "STEP:restart"
  # Marcador de éxito pre-reinicio (#444): el reinicio vía systemd.path mata
  # este script (hijo del servidor) y sin este fichero el updater registra
  # "update_exit_-1" aunque el swap haya ido bien. El updater lo interpreta
  # como el camino de éxito esperado y mantiene el pendingApply (#161).
  echo "$SHA" > "$REPO_ROOT/.update-applied"
  # Reinicio vía unidad systemd.path del CT (netpulse-go-restart.path vigila
  # este flag y ejecuta systemctl restart netpulse-go.service como root).
  # El dir puede no existir (DATA_DIR real vive en /opt/netpulse/server-go/data):
  # crearlo antes de tocar el flag (bug visto 1-Ago-2026: touch fallaba y el
  # binario nuevo quedaba instalado sin reiniciar).
  mkdir -p "$RESTART_DIR"
  # Instante de la petición de reinicio: todo lo que conteste con un uptime
  # mayor que lo transcurrido desde aquí es el proceso VIEJO (ver health_is_new).
  touch "$RESTART_DIR/.restart-me"
  RESTART_REQUESTED_AT=$(date +%s)

  echo "STEP:verify"
  # Esperamos a que el servidor vuelva y haya sondeado al menos un router.
  # /api/health es público; devicesTotal > 0 indica que SSH/known_hosts/BD
  # funcionan. Y antes de mirar nada de eso hay que asegurarse de que contesta
  # el binario NUEVO: el reinicio es diferido y el proceso viejo sigue
  # sirviendo mientras tanto (#2414).
  HEALTHY=0
  DEVICES=0
  AGENTS=0
  RESTARTED=0
  for i in $(seq 1 60); do
    HEALTH_JSON=$(curl -fsS --max-time 5 "$HEALTH_URL" 2>/dev/null || true)
    if [ -n "$HEALTH_JSON" ]; then
      # `|| rc=$?` y no `case $?` a secas: con set -e un fallo sin capturar en
      # la propia línea aborta el script antes de poder clasificarlo.
      rc=0
      health_is_new "$HEALTH_JSON" "$(( $(date +%s) - RESTART_REQUESTED_AT ))" || rc=$?
      case $rc in
        0) RESTARTED=1 ;;
        2) # Sin uptimeSec: servidor anterior a este campo. No se puede
           # distinguir el proceso, así que se acepta como antes y se dice.
           RESTARTED=1
           [ "$i" = 1 ] && echo "aviso: /api/health no trae uptimeSec; no puedo confirmar que conteste el binario nuevo" ;;
        *) RESTARTED=0 ;;
      esac
      if [ "$RESTARTED" = 1 ]; then
        DEVICES=$(echo "$HEALTH_JSON" | python3 -c 'import sys,json; print(json.load(sys.stdin).get("devicesTotal",0))' 2>/dev/null || echo 0)
        AGENTS=$(echo "$HEALTH_JSON" | python3 -c 'import sys,json; print(json.load(sys.stdin).get("agentsConnected",0))' 2>/dev/null || echo 0)
        if [ "$DEVICES" -gt 0 ] || [ "$AGENTS" -gt 0 ]; then
          HEALTHY=1
          break
        fi
      fi
    fi
    sleep 2
  done

  if [ "$HEALTHY" -eq 0 ]; then
    if [ "$RESTARTED" = 0 ]; then
      # Distinguir los dos fallos importa: aquí el binario nuevo ni siquiera
      # llegó a arrancar (flag de reinicio no atendido, unidad .path parada),
      # que es un modo de fallo distinto de "arrancó y no ve nada".
      echo "ERROR: el servidor no se reinició tras pedirlo (sigue contestando el proceso anterior)"
    else
      echo "ERROR: el servidor no respondió o no ve routers/agentes tras el reinicio (devices=$DEVICES)"
    fi
    DO_ROLLBACK=1
  else
    echo "healthcheck OK: devices=$DEVICES agents=$AGENTS"
  fi

  if [ "${DO_ROLLBACK:-0}" -eq 1 ]; then
    if [ -f "$PREV_BIN" ]; then
      mv "$PREV_BIN" "$SERVER_BIN"
    fi
    if [ -d "$BACKUP_DIR/.ssh" ]; then
      rm -rf "$SSH_DIR"
      cp -a "$BACKUP_DIR/.ssh" "$DATA_DIR/"
      chmod 700 "$SSH_DIR" 2>/dev/null || true
      chmod 600 "$SSH_DIR/id_ed25519" 2>/dev/null || true
      chmod 644 "$SSH_DIR/id_ed25519.pub" "$SSH_DIR/known_hosts" 2>/dev/null || true
    fi
    if [ -f "$BACKUP_DIR/netpulse.db.gz" ]; then
      # Se descomprime a un temporal y se renombra, para no dejar la BD a
      # medias si el disco se llena. Los -wal/-shm viejos se tiran: aplicarían
      # escrituras de la versión anterior sobre la BD restaurada (#1862).
      if gunzip -c "$BACKUP_DIR/netpulse.db.gz" > "$DB_FILE.restore" 2>/dev/null; then
        rm -f "$DB_FILE-wal" "$DB_FILE-shm"
        mv -f "$DB_FILE.restore" "$DB_FILE"
        echo "BD restaurada desde $BACKUP_DIR/netpulse.db.gz"
      else
        rm -f "$DB_FILE.restore"
        echo "ERROR: no pude restaurar la BD desde $BACKUP_DIR/netpulse.db.gz" >&2
      fi
    elif [ -f "$BACKUP_DIR/netpulse.db" ]; then
      rm -f "$DB_FILE-wal" "$DB_FILE-shm"
      cp -a "$BACKUP_DIR/netpulse.db" "$DB_FILE"
    fi
    # Forzamos un nuevo reinicio para levantar con la versión anterior.
    touch "$RESTART_DIR/.restart-me"
    echo "ERROR: rollback completado; versión anterior restaurada"
    exit 1
  fi

  # Todo OK: ya podemos descartar el binario anterior.
  rm -f "$PREV_BIN"

  # Purga de snapshots del updater (issue #809). Solo en el camino de éxito:
  # durante un rollback el snapshot en curso es la red de seguridad. Ruta
  # absoluta porque este script se ejecuta copiado en /tmp (no hay dirname).
  if [ -f "$REPO_ROOT/deploy/prune-update-backups.sh" ]; then
    DATA_DIR="$DATA_DIR" KEEP="${NETPULSE_UPDATE_BACKUPS_KEEP:-3}" \
      bash "$REPO_ROOT/deploy/prune-update-backups.sh" || true
  fi
fi

echo "STEP:done"
