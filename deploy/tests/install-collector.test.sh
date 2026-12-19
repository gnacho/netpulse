#!/bin/bash
# Tests del cableado servidor <-> colector de install-collector.sh (#2429).
#
# El cuerpo del instalador crea usuarios, descarga binarios y arranca unidades,
# así que no se puede ejecutar en CI. NETPULSE_INSTALL_LIB_ONLY=1 lo carga sin
# ejecutar nada y aquí se prueba la función sola contra un systemctl falso.
#
# Lo que se protege: un colector instalado y sano cuya base de datos el
# servidor no conoce. Medido en la instalación auditada antes del arreglo:
# 397.230 buckets escritos y /api/collector/metrics respondiendo
# {"available":false}.
#
#   bash deploy/tests/install-collector.test.sh
set -u

HERE="$(cd "$(dirname "$0")" && pwd)"
SCRIPT="$HERE/../../install-collector.sh"
# shellcheck source=/dev/null
NETPULSE_INSTALL_LIB_ONLY=1 . "$SCRIPT"
# El instalador declara `set -eu` arriba y al cargarlo se hereda: sin esto el
# primer caso que falle corta la suite y oculta los demás.
set +e

PASS=0
FAIL=0
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

ok() { PASS=$((PASS + 1)); echo "  ok   $1"; }
ko() { FAIL=$((FAIL + 1)); echo "  FAIL $1"; echo "       esperado: $2"; echo "       obtenido: $3"; }
eq() { if [ "$2" = "$3" ]; then ok "$1"; else ko "$1" "$2" "$3"; fi; }

# ------------------------------------------------------------ systemctl falso
# Comportamiento gobernado por FAKE_UNIT (¿existe la unidad aquí?) y
# FAKE_ACTIVE (¿está corriendo?). Registra cada invocación para poder afirmar
# qué se tocó y qué no.
mkdir -p "$TMP/bin"
cat > "$TMP/bin/systemctl" <<'SH'
#!/bin/sh
echo "$*" >> "$CALLS"
case "$1" in
  cat)       [ "${FAKE_UNIT:-1}" = "1" ] || exit 1 ;;
  is-active) [ "${FAKE_ACTIVE:-1}" = "1" ] || exit 3 ;;
esac
exit 0
SH
chmod +x "$TMP/bin/systemctl"

export SYSTEMCTL="$TMP/bin/systemctl"
export SERVER_SERVICE="netpulse-go"
DB="/var/lib/netpulse-collector/data/metrics.db"
DROPIN_REL="netpulse-go.service.d/10-collector-db.conf"

# wire RUTA_SYSD — corre la función con un árbol systemd limpio.
wire() {
  SYSTEMD_DIR="$1"; export SYSTEMD_DIR
  CALLS="$1/.calls"; export CALLS
  : > "$CALLS"
  DRY_RUN="${DRY_RUN:-0}" wire_collector_db "$DB" > "$1/.out" 2>&1
  echo "$?" > "$1/.rc"
}

# -------------------------------------------- caso 1: unidad presente y activa
echo "== unidad del servidor presente y corriendo"
S1="$TMP/s1"; mkdir -p "$S1"
DRY_RUN=0 FAKE_UNIT=1 FAKE_ACTIVE=1 wire "$S1"

if [ -f "$S1/$DROPIN_REL" ]; then ok "escribe el drop-in"; else ko "escribe el drop-in" "$S1/$DROPIN_REL existe" "no existe"; fi
eq "el drop-in contiene la ruta real de la BD" \
   "Environment=COLLECTOR_DB=$DB" \
   "$(grep '^Environment=' "$S1/$DROPIN_REL" 2>/dev/null)"
eq "recarga systemd" "1" "$(grep -c '^daemon-reload' "$S1/.calls")"
eq "reinicia el servidor para que lea la variable" "1" "$(grep -c '^restart netpulse-go' "$S1/.calls")"

# ------------------------------- caso 2: unidad presente pero servidor parado
echo "== unidad presente, servidor parado"
S2="$TMP/s2"; mkdir -p "$S2"
DRY_RUN=0 FAKE_UNIT=1 FAKE_ACTIVE=0 wire "$S2"

if [ -f "$S2/$DROPIN_REL" ]; then ok "escribe el drop-in igualmente"; else ko "escribe el drop-in igualmente" "existe" "no existe"; fi
eq "no arranca un servidor que estaba parado" "0" "$(grep -c '^restart' "$S2/.calls")"
eq "no hace start por su cuenta" "0" "$(grep -c '^start' "$S2/.calls")"

# ------------------------------- caso 3: el servidor vive en otra máquina
# Callarse aquí deja al operador con el mismo agujero sin saberlo: el colector
# muestrea y nadie lee. Tiene que decir qué hacer en el host del servidor.
echo "== sin unidad del servidor en este host"
S3="$TMP/s3"; mkdir -p "$S3"
DRY_RUN=0 FAKE_UNIT=0 wire "$S3"

if [ -f "$S3/$DROPIN_REL" ]; then ko "no escribe nada en un host sin servidor" "sin drop-in" "escrito"; else ok "no escribe nada en un host sin servidor"; fi
eq "no toca systemd más allá de comprobar la unidad" "1" "$(wc -l < "$S3/.calls" | tr -d ' ')"
if grep -q "COLLECTOR_DB=$DB" "$S3/.out"; then ok "dice la variable exacta que hay que poner a mano"; else ko "dice la variable exacta que hay que poner a mano" "COLLECTOR_DB=$DB en la salida" "$(cat "$S3/.out")"; fi
# El instalador corre con `set -e`: devolver != 0 aquí mataría el script
# después de haber instalado y arrancado el colector.
eq "la función no aborta el instalador" "0" "$(cat "$S3/.rc")"

# ------------------------------------------------- caso 4: idempotencia
echo "== reinstalar no duplica el cableado"
DRY_RUN=0 FAKE_UNIT=1 FAKE_ACTIVE=1 wire "$S1"
DRY_RUN=0 FAKE_UNIT=1 FAKE_ACTIVE=1 wire "$S1"
eq "una sola línea Environment tras tres pasadas" "1" "$(grep -c '^Environment=COLLECTOR_DB=' "$S1/$DROPIN_REL")"
eq "un solo fichero de drop-in" "1" "$(find "$S1" -name '10-collector-db.conf' | wc -l | tr -d ' ')"

# ------------------------------------------------------- caso 5: dry-run
echo "== dry-run no toca nada"
S5="$TMP/s5"; mkdir -p "$S5"
DRY_RUN=1 FAKE_UNIT=1 FAKE_ACTIVE=1 wire "$S5"
if [ -f "$S5/$DROPIN_REL" ]; then ko "dry-run no escribe el drop-in" "sin fichero" "escrito"; else ok "dry-run no escribe el drop-in"; fi
eq "dry-run no reinicia el servidor" "0" "$(grep -c '^restart' "$S5/.calls")"

# ----------------------- caso 6: la llamada sigue en el cuerpo del instalador
# Sin esto, alguien puede borrar la invocación y dejar la función muerta: los
# casos de arriba seguirían en verde y el bug volvería intacto.
echo "== el instalador llama a la función"
eq "hay exactamente una invocación en el cuerpo" "1" \
   "$(grep -cE '^wire_collector_db ' "$SCRIPT")"

# ----------------------- caso 7: cablea la MISMA ruta en la que escribe el colector
# El colector recibe DATA_DIR=$STATE_DIR/data en su unidad; cablear cualquier
# otra ruta reproduce el bug con el aspecto de estar arreglado.
echo "== la ruta cableada es donde el colector escribe de verdad"
eq "la unidad del colector apunta a \$STATE_DIR/data" "1" \
   "$(grep -cE '^Environment=DATA_DIR=\$STATE_DIR/data$' "$SCRIPT")"
eq "el cableado apunta a esa misma ruta" "1" \
   "$(grep -cE '^wire_collector_db "\$STATE_DIR/data/metrics\.db"$' "$SCRIPT")"

echo
echo "  $PASS ok, $FAIL fallos"
[ "$FAIL" -eq 0 ]
