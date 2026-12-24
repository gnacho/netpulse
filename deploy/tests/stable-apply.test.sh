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
    mkdir -p "$d/data"
    printf 'PORT=3000\n' > "$d/.env"
    [ -z "$2" ] || printf 'NETPULSE_BIND=%s\n' "$2" >> "$d/.env"
    echo viejo > "$d/bin"
    echo nuevo > "$d/staged"
    printf 'target=v9.9.9\nsha256=%s\nstaged=%s\n' \
        "$(sha256sum "$d/staged" | cut -d' ' -f1)" "$d/staged" > "$d/data/.stable-update"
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

echo
echo "$PASS ok, $FAIL fallos"
[ "$FAIL" -eq 0 ]
