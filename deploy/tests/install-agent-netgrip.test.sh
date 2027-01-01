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
    *"uname -m"*) echo aarch64 ;;
    *"sh -s"*) cat >/dev/null ;;
    *"apk add"*) echo install >> "$CALLS" ;;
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
    PATH="$TMP/path" TMPDIR="$TMP/tmp" CALLS="$TMP/calls" FAKE_SUM="$3" sh "$SCRIPT" \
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
if [ -z "$(ls -A "$TMP/tmp")" ]; then ok "sin temporales"; else ko "quedan temporales"; fi

echo
echo "$PASS ok, $FAIL fallos"
[ "$FAIL" -eq 0 ]
