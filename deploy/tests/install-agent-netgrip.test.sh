#!/bin/bash
# Tests de `install-agent.sh --update-netgrip`: el instalador entero contra un
# ssh, un scp, un curl y un wget falsos. No sale a la red.
#
#   bash deploy/tests/install-agent-netgrip.test.sh
set -u

HERE="$(cd "$(dirname "$0")" && pwd)"
SCRIPT="${SCRIPT:-$HERE/../../install-agent.sh}"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
PASS=0
FAIL=0
ok() { PASS=$((PASS + 1)); echo "  ok   $1"; }
ko() { FAIL=$((FAIL + 1)); echo "  FAIL $1"; sed 's/^/       /' "$TMP/out"; }

mkdir -p "$TMP/bin" "$TMP/tmp"
cat > "$TMP/bin/ssh" <<'SH'
#!/bin/sh
case "$*" in
    *"apk info netgrip"*) echo "netgrip-0.1.0-r1 description:" ;;
    *"netgrip -version"*) [ -z "$FAKE_VER" ] || echo "$FAKE_VER" ;;
    *openwrt_release*) echo "${FAKE_ARCH:-aarch64_cortex-a53}" ;;
    *"command -v apk"*) [ -z "$FAKE_OPKG" ] ;;
    *"sh -s"*) cat >/dev/null ;;
    *"apk add"*|*"opkg install"*) echo install >> "$CALLS" ;;
    *"netgrip restart"*) echo restart >> "$CALLS" ;;
esac
SH
cat > "$TMP/bin/scp" <<'SH'
#!/bin/sh
for a in "$@"; do [ -f "$a" ] && cat "$a" >> "$CALLS"; done
exit 0
SH
# Como los de verdad: curl escribe en la salida o en -o FICHERO, y wget solo en
# la salida (su -o es el registro).
cat > "$TMP/bin/fetch" <<'SH'
#!/bin/sh
out=""
while [ "$#" -gt 0 ]; do
    case "$1" in
        -o) out="$2"; shift ;;
        https://*) url="$1" ;;
    esac
    shift
done
echo "$url" >> "$URLS"
body() {
    case "$url" in
        */releases/latest) echo '{"tag_name": "v0.2.0"}' ;;
        *.sha256) [ -n "$FAKE_SUM" ] && echo "$FAKE_SUM" ;; # sin suma: falla, como un 404
        *) echo paquete ;;
    esac
}
if [ -n "$out" ] && [ "$(basename "$0")" = curl ]; then body > "$out"; else body; fi
SH
chmod +x "$TMP/bin/"*
SUM="$(echo paquete | sha256sum | cut -d' ' -f1)"

# caso <nombre> <curl|wget> <suma publicada> <rc> <llamadas esperadas>
caso() {
    rm -rf "$TMP/path"
    mkdir "$TMP/path"
    for c in sh cat grep sed head cut sort mktemp rm sha256sum awk tr basename dirname uname; do
        ln -s "$(command -v "$c")" "$TMP/path/$c"
    done
    cp "$TMP/bin/ssh" "$TMP/bin/scp" "$TMP/path/"
    cp "$TMP/bin/fetch" "$TMP/path/$2"
    : > "$TMP/calls"
    : > "$TMP/urls"
    PATH="$TMP/path" TMPDIR="$TMP/tmp" CALLS="$TMP/calls" URLS="$TMP/urls" FAKE_SUM="$3" \
        FAKE_VER="${FAKE_VER:-}" FAKE_ARCH="${FAKE_ARCH:-}" FAKE_OPKG="${FAKE_OPKG:-}" sh "$SCRIPT" \
        --host 192.0.2.1 --server http://192.0.2.10:3000 --slug rt1 --token t --update-netgrip \
        > "$TMP/out" 2>&1
    rc=$?
    if [ "$rc" = "$4" ] && [ "$(tr '\n' ' ' < "$TMP/calls")" = "$5" ]; then ok "$1"
    else ko "$1: rc=$rc (esperado $4), llamadas: $(tr '\n' ' ' < "$TMP/calls")"; fi
}

caso "actualiza con curl"        curl "$SUM" 0  "paquete install restart "
caso "actualiza con wget"        wget "$SUM" 0  "paquete install restart "
caso "suma distinta: no instala" curl "$(printf '0%.0s' $(seq 64))" 33 ""
caso "sin suma: no instala"      curl ""     42 ""

# El registro de apk dice 0.1.0, pero el panel ya se actualizó solo.
FAKE_VER=v0.2.0 caso "versión del binario: nada que hacer" curl "$SUM" 0 "restart "
FAKE_VER=dev caso "versión rara: vale la del registro" curl "$SUM" 0 "paquete install restart "
FAKE_ARCH=riscv64_generic caso "arquitectura sin paquete" curl "$SUM" 20 ""

# paquete <arquitectura de OpenWrt> <opkg o vacío> <fichero esperado>
paquete() {
    FAKE_ARCH="$1" FAKE_OPKG="$2" caso "$1 ${2:-apk}: instala" curl "$SUM" 0 "paquete install restart "
    if grep -q "/v0.2.0/$3\$" "$TMP/urls"; then ok "$1 ${2:-apk}: $3"; else ko "$1 ${2:-apk}: no baja $3"; fi
}
paquete aarch64_cortex-a53 ""   netgrip-0.2.0-r1-arm64.apk
paquete mipsel_24kc        ""   netgrip-0.2.0-r1-mipsle.apk
paquete x86_64             ""   netgrip-0.2.0-r1-amd64.apk
paquete arm_cortex-a9      ""   netgrip-0.2.0-r1-armv7.apk
paquete aarch64_cortex-a53 opkg netgrip_0.2.0-1_aarch64_cortex-a53.ipk
paquete mips_24kc          opkg netgrip_0.2.0-1_mips_24kc.ipk

if [ -z "$(ls -A "$TMP/tmp")" ]; then ok "sin temporales"; else ko "quedan temporales"; fi

echo
echo "$PASS ok, $FAIL fallos"
[ "$FAIL" -eq 0 ]
