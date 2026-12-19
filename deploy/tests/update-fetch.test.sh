#!/bin/bash
# Tests de las funciones de deploy/update.sh (#2414).
#
# El cuerpo de update.sh instala un binario y reinicia un servicio, así que no
# se puede ejecutar en CI. Por eso las funciones viven arriba del script y
# NETPULSE_UPDATE_LIB_ONLY=1 lo carga sin ejecutar nada: es la única forma de
# tener un gate real sobre esta lógica en vez de revisarla a ojo.
#
#   bash deploy/tests/update-fetch.test.sh
set -u

HERE="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=/dev/null
NETPULSE_UPDATE_LIB_ONLY=1 . "$HERE/../update.sh"
# update.sh declara `set -e` antes de las funciones y al cargarlo se hereda
# aquí: sin esto, el primer caso que falla corta la suite y oculta el resto
# (visto al ejecutarla contra el código anterior, que murió en el intento 1 de
# fetch_retry dejando sin probar los demás).
set +e

PASS=0
FAIL=0
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

ok() { PASS=$((PASS + 1)); echo "  ok   $1"; }
ko() { FAIL=$((FAIL + 1)); echo "  FAIL $1"; echo "       esperado: $2"; echo "       obtenido: $3"; }
eq() { if [ "$2" = "$3" ]; then ok "$1"; else ko "$1" "$2" "$3"; fi; }

# Réplica reducida de la release go-latest real. Clave del caso: la API
# devuelve los assets ordenados por NOMBRE (el sha del commit), que no tiene
# nada que ver con el orden de publicación.
cat > "$TMP/release.json" <<'JSON'
{
  "assets": [
    {"name": "netpulse-server-03c47974-linux-amd64.tar.gz", "state": "uploaded", "updated_at": "2026-12-19T17:34:48Z", "digest": "sha256:aaaa0000"},
    {"name": "netpulse-server-03c47974-linux-arm64.tar.gz", "state": "uploaded", "updated_at": "2026-12-19T17:34:50Z", "digest": "sha256:bbbb1111"},
    {"name": "netpulse-server-9ad87d0c-linux-amd64.tar.gz", "state": "uploaded", "updated_at": "2026-12-19T18:22:04Z", "digest": "sha256:cccc2222"},
    {"name": "netpulse-server-dcd76a6f-linux-amd64.tar.gz", "state": "uploaded", "updated_at": "2026-12-19T15:25:47Z", "digest": "sha256:dddd3333"}
  ]
}
JSON

echo "== asset_newest: el fallback coge el último publicado, no el primero por nombre"
eq "amd64 -> 9ad87d0c (18:22), no 03c47974 (17:34) que es el primero del JSON" \
  "netpulse-server-9ad87d0c-linux-amd64.tar.gz" \
  "$(asset_newest "$TMP/release.json" amd64)"
eq "arm64 no se contamina con los assets amd64" \
  "netpulse-server-03c47974-linux-arm64.tar.gz" \
  "$(asset_newest "$TMP/release.json" arm64)"
eq "arquitectura sin assets -> vacío, para que el flujo aborte en vez de instalar otra cosa" \
  "" "$(asset_newest "$TMP/release.json" riscv64)"
eq "JSON ausente -> vacío y sin reventar" "" "$(asset_newest "$TMP/no-existe.json" amd64)"
echo '{roto' > "$TMP/roto.json"
eq "JSON corrupto -> vacío y sin reventar" "" "$(asset_newest "$TMP/roto.json" amd64)"

# Un asset a medio subir no es instalable: GitHub lo lista antes de servirlo.
cat > "$TMP/subiendo.json" <<'JSON'
{"assets": [
  {"name": "netpulse-server-aaaaaaaa-linux-amd64.tar.gz", "state": "uploaded", "updated_at": "2026-12-19T10:00:00Z"},
  {"name": "netpulse-server-bbbbbbbb-linux-amd64.tar.gz", "state": "starter", "updated_at": "2026-12-19T19:00:00Z"}
]}
JSON
eq "se ignora el asset que aún se está subiendo (state != uploaded)" \
  "netpulse-server-aaaaaaaa-linux-amd64.tar.gz" \
  "$(asset_newest "$TMP/subiendo.json" amd64)"

echo "== asset_digest"
eq "digest del asset pedido, no el del primero del fichero" \
  "sha256:cccc2222" \
  "$(asset_digest "$TMP/release.json" netpulse-server-9ad87d0c-linux-amd64.tar.gz)"
eq "asset inexistente -> vacío (el flujo avisa y sigue)" \
  "" "$(asset_digest "$TMP/release.json" netpulse-server-ffffffff-linux-amd64.tar.gz)"
eq "JSON ausente -> vacío" "" "$(asset_digest "$TMP/no-existe.json" cualquiera.tar.gz)"

echo "== health_is_new: distingue el proceso nuevo del viejo"
rc=0; health_is_new '{"uptimeSec": 3291}' 4 || rc=$?
eq "el proceso VIEJO (55 min arriba, 4 s desde el reinicio) se rechaza" 1 "$rc"
rc=0; health_is_new '{"uptimeSec": 3}' 4 || rc=$?
eq "el proceso NUEVO (3 s arriba) se acepta" 0 "$rc"
rc=0; health_is_new '{"uptimeSec": 12}' 4 || rc=$?
eq "margen de 10 s: 12 s de uptime con 4 transcurridos sigue valiendo (redondeo)" 0 "$rc"
rc=0; health_is_new '{"uptimeSec": 60}' 4 || rc=$?
eq "60 s de uptime con 4 transcurridos NO vale ni con margen" 1 "$rc"
rc=0; health_is_new '{"ok": true, "devicesTotal": 159}' 4 || rc=$?
eq "sin uptimeSec -> código 2 (no se puede saber, el flujo lo avisa)" 2 "$rc"
rc=0; health_is_new 'no soy json' 4 || rc=$?
eq "respuesta no-JSON -> no se acepta" 1 "$rc"
rc=0; health_is_new '{"uptimeSec": 0}' 0 || rc=$?
eq "arranque justo en el mismo segundo se acepta" 0 "$rc"

echo "== fetch_retry: reintenta el 403 del asset recién publicado"
# curl se sustituye por un doble que falla las dos primeras veces, que es el
# 403 transitorio observado. FETCH_DELAY=0 para no dormir en el test.
CALLS="$TMP/calls"; : > "$CALLS"
curl() {
  echo x >> "$CALLS"
  n=$(wc -l < "$CALLS")
  if [ "$n" -lt 3 ]; then return 22; fi   # 22 = HTTP >= 400 con -f
  return 0
}
out="$(FETCH_ATTEMPTS=4 FETCH_DELAY=0 fetch_retry http://ejemplo/asset.tgz "$TMP/dl" 2>&1)"; rc=$?
eq "acaba bien tras los fallos transitorios" 0 "$rc"
eq "hizo exactamente 3 intentos" 3 "$(wc -l < "$CALLS")"
case "$out" in *"intento 3"*) ok "informa del intento en el que lo consiguió" ;;
  *) ko "informa del intento en el que lo consiguió" "menciona 'intento 3'" "$out" ;; esac

: > "$CALLS"
curl() { echo x >> "$CALLS"; return 22; }
rc=0; FETCH_ATTEMPTS=3 FETCH_DELAY=0 fetch_retry http://ejemplo/asset.tgz "$TMP/dl" >/dev/null 2>&1 || rc=$?
eq "un 404 de verdad acaba fallando (no reintenta para siempre)" 1 "$rc"
eq "agotó los 3 intentos configurados" 3 "$(wc -l < "$CALLS")"
unset -f curl

echo
echo "resultado: $PASS ok, $FAIL fallos"
[ "$FAIL" -eq 0 ]
