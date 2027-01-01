#!/bin/bash
# Tests del helper root del auto-update estable que instala install.sh (#2534).
#
# Se extrae tal cual del instalador y se ejecuta entero contra un systemctl,
# un sleep y un curl falsos. El curl solo contesta en FAKE_LISTEN, que es lo
# que hace un servidor con NETPULSE_BIND.
#
#   bash deploy/tests/stable-apply.test.sh
set -u

HERE="$(cd "$(dirname "$0")" && pwd)"
SCRIPT="${SCRIPT:-$HERE/../../install.sh}"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
PASS=0
FAIL=0

HELPER="$TMP/helper"
sed -n "/<<'EOF_HELPER'/,/^EOF_HELPER\$/p" "$SCRIPT" | sed '1d;$d' > "$HELPER"
[ -s "$HELPER" ] || { echo "no se pudo extraer el helper de install.sh"; exit 1; }
sh -n "$HELPER" || exit 1

mkdir -p "$TMP/bin"
for c in systemctl sleep logger; do printf '#!/bin/sh\nexit 0\n' > "$TMP/bin/$c"; done
cat > "$TMP/bin/curl" <<'SH'
#!/bin/sh
fail=0
for a in "$@"; do
    url="$a"
    case "$a" in -f*) fail=1 ;; esac
done
if [ "$url" != "http://$FAKE_LISTEN:3000/api/health" ]; then
    printf '000'
    exit 7
fi
printf '%s' "$FAKE_CODE"
[ "$fail" -eq 1 ] && [ "$FAKE_CODE" -ge 400 ] && exit 22
exit 0
SH
chmod +x "$TMP/bin/"*

# caso <nombre> <NETPULSE_BIND> <dónde escucha> <código http> <binario final>
caso() {
    d="$TMP/state"
    rm -rf "$d"
    mkdir -p "$d/data/updates"
    printf 'PORT=3000\n' > "$d/.env"
    [ -z "$2" ] || printf 'NETPULSE_BIND=%s\n' "$2" >> "$d/.env"
    echo viejo > "$d/bin"
    echo nuevo > "$d/data/updates/netpulse.new"
    printf 'target=v9.9.9\nsha256=%s\nstaged=%s\n' \
        "$(sha256sum "$d/data/updates/netpulse.new" | cut -d' ' -f1)" "$d/data/updates/netpulse.new" > "$d/data/.stable-update"
    PATH="$TMP/bin:$PATH" FAKE_LISTEN="$3" FAKE_CODE="$4" STATE_DIR="$d" SERVER_BIN="$d/bin" \
        sh "$HELPER" >/dev/null 2>&1
    got="$(cat "$d/bin") $(cat "$d/data/.stable-update.error" 2>/dev/null)"
    want="$5 "
    [ "$5" = nuevo ] || want="$5 stable_healthcheck_failed"
    if [ "$got" = "$want" ]; then
        PASS=$((PASS + 1))
        echo "  ok   $1"
    else
        FAIL=$((FAIL + 1))
        echo "  FAIL $1: esperado '$want', obtenido '$got'"
    fi
}

caso "sin NETPULSE_BIND"           ""               127.0.0.1    200 nuevo
caso "todas las interfaces"        0.0.0.0          127.0.0.1    200 nuevo
caso "dirección de la LAN"         192.168.1.10     192.168.1.10 200 nuevo
caso "dirección entre comillas"    '"192.168.1.10"' 192.168.1.10 200 nuevo
caso "IPv6"                        fd00::10         '[fd00::10]' 200 nuevo
caso "LAN con solo HTTPS (426)"    192.168.1.10     192.168.1.10 426 nuevo
caso "nadie escucha: vuelve atrás" 192.168.1.10     ninguna      200 viejo
caso "error 500: vuelve atrás"     ""               127.0.0.1    500 viejo

check() {
    if [ "$2" = "$3" ]; then PASS=$((PASS + 1)); echo "  ok   $1"
    else FAIL=$((FAIL + 1)); echo "  FAIL $1: esperado '$3', obtenido '$2'"; fi
}
# marcador <target> [fichero preparado]: deja todo listo y ejecuta el helper.
marcador() {
    staged="${2:-$d/data/updates/netpulse.new}"
    mkdir -p "$d/data/updates" "$(dirname "$staged")"
    echo viejo > "$d/bin"
    echo nuevo > "$staged"
    printf 'target=%s\nsha256=%s\nstaged=%s\n' \
        "$1" "$(sha256sum "$staged" | cut -d' ' -f1)" "$staged" > "$d/data/.stable-update"
    PATH="$TMP/bin:$PATH" FAKE_LISTEN=127.0.0.1 FAKE_CODE=200 STATE_DIR="$d" SERVER_BIN="$d/bin" \
        sh "$HELPER" >/dev/null 2>&1
}

# El helper solo escribe dentro del directorio de datos, también si sus
# ficheros de estado ya existen y son enlaces.
d="$TMP/state"; rm -rf "$d"; mkdir -p "$d/data"
ln -s "$TMP/fuera-applied" "$d/data/.update-applied"
ln -s "$TMP/fuera-error" "$d/data/.stable-update.error"
marcador v9.9.9
check "estado: instala" "$(cat "$d/bin")" nuevo
check "estado: versión aplicada" "$(cat "$d/data/.update-applied")" v9.9.9
check "estado: legible por el servicio" "$(stat -c %a "$d/data/.update-applied")" 644
check "estado: nada fuera al aplicar" "$(find "$TMP" -maxdepth 1 -name "fuera*" | wc -l)" 0
check "sin restos junto al binario" "$(find "$d" -maxdepth 1 -name "bin.update*" | wc -l)" 0
rm -f "$d/data/.stable-update.error"
ln -s "$TMP/fuera-error" "$d/data/.stable-update.error"
marcador v9
check "estado: nada fuera al fallar" "$(find "$TMP" -maxdepth 1 -name "fuera*" | wc -l)" 0

for v in v9 "v9.9.9 x" v9.9.9-rc1 9.9.9; do
    rm -rf "$d"
    marcador "$v"
    check "versión no válida: $v" "$(cat "$d/bin") $(cat "$d/data/.stable-update.error")" "viejo stable_marker_invalid"
done
rm -rf "$d"
marcador v9.9.9 "$d/otro/fichero"
check "fichero fuera de updates/" "$(cat "$d/bin") $(ls "$d/otro")" "viejo fichero"

echo
echo "$PASS ok, $FAIL fallos"
[ "$FAIL" -eq 0 ]
