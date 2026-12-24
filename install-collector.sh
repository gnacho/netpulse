#!/bin/sh
# =============================================================================
# NetPulse Collector — one-liner installer (Linux server)
#
#   Sidecar that probes TCP latency/availability to each router (reading the
#   router list from netpulse.db READ-ONLY) and stores its own time-series
#   SQLite (raw → 5-min buckets → daily). Companion of the NetPulse app.
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/gnacho/netpulse/main/install-collector.sh | sh
#   sh install-collector.sh --version=1.0.0 --unattended
#   sh install-collector.sh --dry-run
#   sh install-collector.sh --uninstall [--purge]
#
# Requirements: Linux with systemd, amd64 / arm64 / armv7.
# Verifies sha256 of every download (checksums.txt).
#
# Layout:
#   /usr/local/bin/netpulse-collector   binary
#   /var/lib/netpulse-collector/data    metrics.db + state.json
# =============================================================================
set -eu

APP_NAME="netpulse-collector"
GH_REPO="gnacho/netpulse"
BIN_NAME="netpulse-collector"
DEFAULT_PORT="9100"
INSTALL_DIR="/usr/local/bin"
STATE_DIR="/var/lib/$APP_NAME"
SERVICE_NAME="$APP_NAME"
# Where the collector looks for the app's DB (read-only) to learn the routers:
NETPULSE_DB="/var/lib/netpulse/data/netpulse.db"

NETPULSE_VERSION=""; UNATTENDED=0; DRY_RUN=0; UNINSTALL=0; PURGE=0

# ---------------------------------------------------------------- logging ---
if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
    C_G=$(printf '\033[32m'); C_R=$(printf '\033[31m'); C_Y=$(printf '\033[33m'); C_B=$(printf '\033[1m'); C_0=$(printf '\033[0m')
else C_G=""; C_R=""; C_Y=""; C_B=""; C_0=""; fi
info()  { printf '%s--%s %s\n' "$C_B" "$C_0" "$*"; }
ok()    { printf '%s✓%s %s\n' "$C_G" "$C_0" "$*"; }
warn()  { printf '%s!%s %s\n' "$C_Y" "$C_0" "$*" >&2; }
err()   { printf '%s✗ %s%s\n' "$C_R" "$*" "$C_0" >&2; }
fatal() { _c=$1; shift; err "$*"; exit "$_c"; }
run()   { if [ "$DRY_RUN" -eq 1 ]; then info "[dry-run] $*"; else "$@"; fi; }

# wire_collector_db RUTA_DB — le dice al SERVIDOR dónde está la base del
# colector, que es lo único que faltaba para que el sidecar sirva de algo.
#
# El servidor lee esa ruta de COLLECTOR_DB y este instalador nunca la ponía
# (#2429): dejaba un colector muestreando para siempre en un fichero que nadie
# leía. Medido en una instalación real: 397.230 buckets escritos y
# `/api/collector/metrics` respondiendo `available:false`.
#
# Se escribe como drop-in y no tocando la unidad ni el .env del servidor: así
# es idempotente, se ve de un vistazo de dónde salió y `systemctl revert` lo
# deshace. Las rutas y el propio systemctl son inyectables para poder probar
# esto sin un systemd delante (tests/install-collector.test.sh).
wire_collector_db() {
    _db="$1"
    _unit="${SERVER_SERVICE:-netpulse-go}"
    _sysd="${SYSTEMD_DIR:-/etc/systemd/system}"
    _ctl="${SYSTEMCTL:-systemctl}"

    # Sin unidad del servidor aquí, no hay nada que cablear: el servidor puede
    # estar en otra máquina, y en ese caso callarse sería dejar al operador con
    # el mismo agujero sin saberlo.
    if ! ${SUDO:-} $_ctl cat "$_unit" >/dev/null 2>&1; then
        info "no $_unit unit on this host: the server cannot be wired from here"
        info "on the host running the server, add COLLECTOR_DB and restart it:"
        info "  systemctl edit $_unit    # [Service] Environment=COLLECTOR_DB=$_db"
        return 0
    fi

    _dir="$_sysd/$_unit.service.d"
    run ${SUDO:-} mkdir -p "$_dir"
    if [ "${DRY_RUN:-0}" -eq 1 ]; then
        info "[dry-run] would write $_dir/10-collector-db.conf with COLLECTOR_DB=$_db"
    else
        ${SUDO:-} tee "$_dir/10-collector-db.conf" >/dev/null <<EOF
# Written by install-collector.sh (#2429). The server reads the collector's
# time-series database from this path; without it the sidecar is invisible to
# the server and everything it samples goes unread.
[Service]
Environment=COLLECTOR_DB=$_db
EOF
    fi
    run ${SUDO:-} $_ctl daemon-reload
    # El reinicio es lo que hace efectivo el cableado. Si el servidor no está
    # corriendo no se arranca: eso es decisión de quien lo instaló, no de este
    # script.
    if ${SUDO:-} $_ctl is-active --quiet "$_unit" 2>/dev/null; then
        run ${SUDO:-} $_ctl restart "$_unit"
        ok "server wired to the collector DB and restarted ($_unit)"
    else
        ok "server wired to the collector DB ($_unit, not running: it will pick it up on start)"
    fi
}

# read_collector_layout — dónde vive cada pieza de un colector YA instalado,
# leído de systemd (unidad + drop-ins) y no supuesto.
#
# El upgrade se detectaba solo por /usr/local/bin/netpulse-collector (#2524).
# Una instalación con otro layout, empezando por el de nuestra propia
# deploy/netpulse-collector.service (/opt/netpulse-collector), iba por la rama
# de instalación nueva: unidad reescrita con DATA_DIR y NETPULSE_DB por
# defecto, el colector viejo sin reiniciar y el servidor cableado a un
# metrics.db que no existía. Rellena EX_BIN, EX_DATA_DIR, EX_NETPULSE_DB,
# EX_PORT y EX_USER (vacíos si la unidad no los fija).
read_collector_layout() {
    _ctl="${SYSTEMCTL:-systemctl}"
    _env=$(${SUDO:-} $_ctl show -p Environment --value "$SERVICE_NAME" 2>/dev/null) || _env=""
    _exec=$(${SUDO:-} $_ctl show -p ExecStart --value "$SERVICE_NAME" 2>/dev/null) || _exec=""
    EX_USER=$(${SUDO:-} $_ctl show -p User --value "$SERVICE_NAME" 2>/dev/null) || EX_USER=""
    EX_BIN=$(printf '%s\n' "$_exec" | sed -n 's/.*path=\([^ ;]*\).*/\1/p' | head -n 1)
    EX_DATA_DIR=""; EX_NETPULSE_DB=""; EX_PORT=""
    for _kv in $_env; do
        case "$_kv" in
            DATA_DIR=*)    EX_DATA_DIR="${_kv#DATA_DIR=}" ;;
            NETPULSE_DB=*) EX_NETPULSE_DB="${_kv#NETPULSE_DB=}" ;;
            LISTEN=*)      EX_PORT="${_kv##*:}" ;;
        esac
    done
    return 0
}

# grant_server_read DATA_DIR — que el usuario del servidor pueda leer la base
# del colector que se le va a cablear.
#
# Con la unidad del instalador el colector corre como netpulse-collector con
# UMask=007, así que su data/ queda 0750 y metrics.db 0660 de ese grupo. El
# servidor corre como netpulse y no estaba en él (#2524): cablear COLLECTOR_DB
# le daba una ruta que no podía abrir. Va antes de wire_collector_db, que es
# quien reinicia el servidor y hace efectivo el grupo nuevo.
grant_server_read() {
    _data="$1"
    _unit="${SERVER_SERVICE:-netpulse-go}"
    _ctl="${SYSTEMCTL:-systemctl}"
    ${SUDO:-} $_ctl cat "$_unit" >/dev/null 2>&1 || return 0
    _su=$(${SUDO:-} $_ctl show -p User --value "$_unit" 2>/dev/null) || _su=""
    # Sin User= el servidor corre como root y ya lee todo.
    { [ -n "$_su" ] && [ "$_su" != "root" ]; } || return 0
    _grp=$(${STAT_CMD:-stat} -c %G "$_data" 2>/dev/null) || _grp=""
    [ -n "$_grp" ] || return 0
    case " $(${ID_CMD:-id} -nG "$_su" 2>/dev/null) " in
        *" $_grp "*) return 0 ;;
    esac
    if run ${SUDO:-} ${USERMOD_CMD:-usermod} -a -G "$_grp" "$_su"; then
        ok "server user $_su added to group $_grp (read access to the collector DB)"
    else
        warn "could not add $_su to group $_grp: the server may not be able to read $_data"
    fi
    return 0
}

usage() {
    cat <<EOF
NetPulse Collector — installer (TCP latency probes + time-series SQLite)

Usage: sh install-collector.sh [options]
  --version=X.Y.Z   version to install (default: latest stable release)
  --unattended      no questions (automatic when there's no TTY)
  --dry-run         describe each step without touching the system
  --uninstall       remove service, binary and user (keeps $STATE_DIR)
  --purge           with --uninstall: also remove data
  -h, --help        this help

Repo: https://github.com/$GH_REPO
EOF
    exit 0
}

# Cargable sin ejecutar nada (tests/install-collector.test.sh): es la única
# forma de tener un gate real sobre el cableado, porque el cuerpo del script
# instala binarios y reinicia servicios.
if [ -n "${NETPULSE_INSTALL_LIB_ONLY:-}" ]; then
    return 0 2>/dev/null || exit 0
fi

for arg in "$@"; do
    case "$arg" in
        --version=*)  NETPULSE_VERSION="${arg#*=}" ;;
        --unattended) UNATTENDED=1 ;;
        --dry-run)    DRY_RUN=1 ;;
        --uninstall)  UNINSTALL=1 ;;
        --purge)      PURGE=1 ;;
        -h|--help)    usage ;;
        *) fatal 10 "unknown option: $arg (try --help)" ;;
    esac
done
[ -t 0 ] || UNATTENDED=1

# -------------------------------------------------------------- elevation ---
if [ "$(id -u)" -eq 0 ]; then SUDO=""
elif command -v sudo >/dev/null 2>&1; then SUDO="sudo -E"
elif command -v doas >/dev/null 2>&1; then SUDO="doas"
else fatal 22 "I need root (or sudo/doas). Download the script and run it as root."
fi

# --------------------------------------------------------------- uninstall --
if [ "$UNINSTALL" -eq 1 ]; then
    info "uninstalling $APP_NAME"
    if [ -f "/etc/systemd/system/$SERVICE_NAME.service" ]; then
        run $SUDO systemctl stop "$SERVICE_NAME" 2>/dev/null || true
        run $SUDO systemctl disable "$SERVICE_NAME" 2>/dev/null || true
        run $SUDO rm -f "/etc/systemd/system/$SERVICE_NAME.service"
        run $SUDO systemctl daemon-reload
        ok "systemd unit removed"
    fi
    run $SUDO rm -f "$INSTALL_DIR/$BIN_NAME" "$INSTALL_DIR/$BIN_NAME.bak"
    ok "binary removed from $INSTALL_DIR"
    if id "$APP_NAME" >/dev/null 2>&1; then
        run $SUDO userdel "$APP_NAME" 2>/dev/null || warn "could not delete user $APP_NAME"
        ok "system user removed"
    fi
    # Same as install.sh: a leftover login group breaks the next install (#467).
    if getent group "$APP_NAME" >/dev/null 2>&1; then
        run $SUDO groupdel "$APP_NAME" 2>/dev/null || warn "could not delete group $APP_NAME (still in use?)"
        ok "system group removed"
    fi
    if [ "$PURGE" -eq 1 ]; then
        run $SUDO rm -rf "$STATE_DIR"
        ok "data removed (--purge)"
    else
        info "data kept in $STATE_DIR (remove with --purge)"
    fi
    ok "$APP_NAME uninstalled"
    exit 0
fi

# --------------------------------------------------------------- detection --
. /etc/os-release 2>/dev/null || true
OS_PRETTY="${PRETTY_NAME:-$(uname -s)}"

ARCH=$(uname -m)
case "$ARCH" in
    x86_64|amd64)   GOARCH=amd64 ;;
    aarch64|arm64)  GOARCH=arm64 ;;
    armv7l|armv7)   GOARCH=armv7 ;;
    *) fatal 20 "unsupported architecture: $ARCH (released: amd64, arm64, armv7)"
esac

if [ ! -d /run/systemd/system ] || ! command -v systemctl >/dev/null 2>&1; then
    fatal 23 "the collector needs systemd (this machine doesn't run it)"
fi
info "detected: $OS_PRETTY · linux/$GOARCH · systemd"

if command -v curl >/dev/null 2>&1; then FETCH="curl -fsSL --retry 3 --connect-timeout 10"
elif command -v wget >/dev/null 2>&1; then FETCH="wget -q -O-"
else fatal 21 "I need curl or wget"
fi
fetch_to() { $FETCH "$1" > "$2"; }
command -v sha256sum >/dev/null 2>&1 || fatal 21 "missing sha256sum (coreutils)"

# ------------------------------------------------------ port pre-flight -----
port_in_use() {
    if command -v ss >/dev/null 2>&1; then
        ss -tln 2>/dev/null | awk '{print $4}' | grep -qE "[:.]${1}\$"
    elif command -v netstat >/dev/null 2>&1; then
        netstat -tln 2>/dev/null | awk '{print $4}' | grep -qE "[:.]${1}\$"
    else
        return 1  # can't check: assume free
    fi
}
pick_port() {
    _p=$1; _end=$((_p + 20))
    while [ "$_p" -le "$_end" ]; do
        if ! port_in_use "$_p"; then printf '%s' "$_p"; return 0; fi
        _p=$((_p + 1))
    done
    return 1
}

# Fresh install only: an upgrade keeps the port from the existing unit (#2524).
tty_ok() { (exec 3<>/dev/tty) 2>/dev/null; }

# choose_port WANT — interactive (TTY): asks, suggesting the next free port.
# Non-interactive: prints the next free one. Fails if none is free.
choose_port() {
    _want=$1
    _next=$(pick_port "$((_want + 1))") || _next=""
    if [ "$UNATTENDED" -eq 0 ] && tty_ok; then
        while :; do
            printf 'Port %s is already in use.\nWhich port should the collector listen on? [%s] ' \
                "$_want" "${_next:-none free}" > /dev/tty
            IFS= read -r _r < /dev/tty || _r=""
            _r="${_r:-$_next}"
            case "$_r" in
                ''|*[!0-9]*) printf 'Please enter a port number.\n' > /dev/tty; continue ;;
            esac
            if [ "$_r" -lt 1 ] || [ "$_r" -gt 65535 ]; then
                printf 'Out of range (1-65535).\n' > /dev/tty; continue
            fi
            if port_in_use "$_r"; then
                printf 'Port %s is also in use.\n' "$_r" > /dev/tty; continue
            fi
            printf '%s' "$_r"; return 0
        done
    fi
    [ -n "$_next" ] || return 1
    printf '%s' "$_next"
}

PORT="$DEFAULT_PORT"

# ------------------------------------------------------- existing install --
# Una unidad ya instalada manda, venga de este script, de
# deploy/netpulse-collector.service o de una mano: se reutilizan su binario,
# su DATA_DIR, su NETPULSE_DB y su puerto (#2524). Solo una unidad con el
# layout de este script se reescribe; cualquier otra se deja como está y se
# actualiza el binario en su sitio.
BIN_PATH="$INSTALL_DIR/$BIN_NAME"
DATA_DIR="$STATE_DIR/data"
HAVE_UNIT=0; UPGRADING=0; OWN_LAYOUT=1
if $SUDO systemctl cat "$SERVICE_NAME" >/dev/null 2>&1; then
    HAVE_UNIT=1; UPGRADING=1
    read_collector_layout
    if [ -n "$EX_BIN" ]; then BIN_PATH="$EX_BIN"; fi
    if [ -n "$EX_DATA_DIR" ]; then DATA_DIR="$EX_DATA_DIR"; fi
    if [ -n "$EX_NETPULSE_DB" ]; then NETPULSE_DB="$EX_NETPULSE_DB"; fi
    if [ -n "$EX_PORT" ]; then PORT="$EX_PORT"; fi
    if [ "$BIN_PATH" != "$INSTALL_DIR/$BIN_NAME" ] || [ "$DATA_DIR" != "$STATE_DIR/data" ] \
        || [ "${EX_USER:-$APP_NAME}" != "$APP_NAME" ]; then
        OWN_LAYOUT=0
    fi
    info "previous install detected: upgrade mode (data is preserved)"
    [ "$OWN_LAYOUT" -eq 1 ] || info "custom layout kept as is: binary $BIN_PATH, data $DATA_DIR"
elif [ -x "$BIN_PATH" ]; then
    UPGRADING=1
    info "previous binary detected: upgrade mode (data is preserved)"
fi

if [ "$HAVE_UNIT" -eq 0 ]; then
    if port_in_use "$DEFAULT_PORT"; then
        PORT=$(choose_port "$DEFAULT_PORT") \
            || fatal 25 "port $DEFAULT_PORT is busy and no free port found in $((DEFAULT_PORT + 1))-$((DEFAULT_PORT + 21))"
        warn "port $DEFAULT_PORT is already in use — the collector will listen on $PORT instead"
    else
        ok "port $DEFAULT_PORT is free"
    fi
fi

# --------------------------------------------------------- resolve version --
if [ -z "$NETPULSE_VERSION" ]; then
    info "resolving latest stable version"
    NETPULSE_VERSION=$($FETCH "https://api.github.com/repos/$GH_REPO/releases/latest" \
        | grep -oE '"tag_name"[[:space:]]*:[[:space:]]*"[^"]*"' | head -1 | cut -d'"' -f4) \
        || fatal 31 "could not resolve the latest version. Use --version=X.Y.Z"
    [ -n "$NETPULSE_VERSION" ] || fatal 31 "no stable release found yet. Use --version=X.Y.Z"
fi
VERSION_NORM=$(echo "$NETPULSE_VERSION" | sed 's/^v//')
case "$NETPULSE_VERSION" in
    v*) NETPULSE_TAG="$NETPULSE_VERSION" ;;
    *)  NETPULSE_TAG="v$NETPULSE_VERSION" ;;
esac
ASSET="${BIN_NAME}_${VERSION_NORM}_linux_${GOARCH}.tar.gz"
BASE_URL="https://github.com/$GH_REPO/releases/download/$NETPULSE_TAG"
info "version: $NETPULSE_VERSION"

$FETCH "https://github.com/$GH_REPO" >/dev/null \
    || fatal 30 "no access to github.com (proxy? DNS? firewall?)"

# ---------------------------------------------------------- download+verify --
TMP=$(mktemp -d) || fatal 34 "mktemp failed"
cleanup() { rm -rf "$TMP"; return 0; }
trap cleanup EXIT INT TERM

info "downloading $ASSET"
fetch_to "$BASE_URL/$ASSET" "$TMP/$ASSET" || fatal 32 "download failed: $BASE_URL/$ASSET"
fetch_to "$BASE_URL/checksums.txt" "$TMP/checksums.txt" || fatal 32 "checksums.txt not found in release $NETPULSE_VERSION"
[ -s "$TMP/$ASSET" ] || fatal 32 "downloaded asset is empty"

SUM_FILE=$(sha256sum "$TMP/$ASSET" | awk '{print $1}')
SUM_REF=$(grep "  $ASSET\$" "$TMP/checksums.txt" | awk '{print $1}')
[ -n "$SUM_REF" ] || fatal 33 "$ASSET not listed in checksums.txt"
[ "$SUM_FILE" = "$SUM_REF" ] || fatal 33 "sha256 MISMATCH for $ASSET — corrupt or tampered download"
ok "sha256 verified"

tar -tzf "$TMP/$ASSET" >/dev/null 2>&1 || fatal 34 "tarball is corrupt"
tar -xzf "$TMP/$ASSET" -C "$TMP"
[ -s "$TMP/$BIN_NAME" ] || fatal 34 "tarball does not contain $BIN_NAME"

# ------------------------------------------------------------------ install --
run $SUDO install -d -m 0755 "$(dirname "$BIN_PATH")"
if [ "$UPGRADING" -eq 1 ] && [ -e "$BIN_PATH" ]; then
    run $SUDO cp -a "$BIN_PATH" "$BIN_PATH.bak"
    info "previous binary backed up: $BIN_PATH.bak"
fi
run $SUDO install -T -m 0755 "$TMP/$BIN_NAME" "$BIN_PATH"
ok "binary installed at $BIN_PATH"

# Usuario, grupos y directorio de estado son del layout de este script: una
# unidad ajena ya trae los suyos y no se le crean usuarios que no usa.
if [ "$OWN_LAYOUT" -eq 1 ]; then
    if ! id "$APP_NAME" >/dev/null 2>&1; then
        # Reuse a leftover login group from a previous uninstall (#467).
        if getent group "$APP_NAME" >/dev/null 2>&1; then
            run $SUDO useradd --system -g "$APP_NAME" --home-dir "$STATE_DIR" --shell /usr/sbin/nologin "$APP_NAME"
        else
            run $SUDO useradd --system --home-dir "$STATE_DIR" --shell /usr/sbin/nologin "$APP_NAME"
        fi
        ok "system user $APP_NAME created"
    fi
    run $SUDO install -d -m 0750 -o "$APP_NAME" -g "$APP_NAME" "$STATE_DIR"

    # Read access to the app's DB: join the netpulse group if it exists
    if getent group netpulse >/dev/null 2>&1; then
        run $SUDO usermod -a -G netpulse "$APP_NAME" 2>/dev/null || true
        ok "user $APP_NAME added to group netpulse (read access to netpulse.db)"
    else
        info "no netpulse group found: set NETPULSE_DB in the unit if the app's DB lives elsewhere"
    fi
fi

# SELinux: context fix, degrade to warning
if command -v getenforce >/dev/null 2>&1 && [ "$(getenforce)" = "Enforcing" ]; then
    run $SUDO chcon -t bin_t "$BIN_PATH" 2>/dev/null \
        || warn "SELinux Enforcing: if the service fails, check 'ausearch -m avc -ts recent'"
fi

# ----------------------------------------------------------------- service --
if [ "$OWN_LAYOUT" -eq 0 ]; then info "existing unit kept: only the binary is replaced"
elif [ "$DRY_RUN" -eq 1 ]; then info "[dry-run] would write systemd unit + enable --now"; else
    $SUDO tee "/etc/systemd/system/$SERVICE_NAME.service" >/dev/null <<EOF
[Unit]
Description=NetPulse Collector — TCP latency probes to routers (time-series)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=$APP_NAME
Group=$APP_NAME
Environment=DATA_DIR=$DATA_DIR
Environment=NETPULSE_DB=$NETPULSE_DB
Environment=LISTEN=127.0.0.1:$PORT
ExecStart=$BIN_PATH
Restart=on-failure
RestartSec=5
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=read-only
PrivateTmp=true
LockPersonality=true
RemoveIPC=true
StateDirectory=$APP_NAME
UMask=007

[Install]
WantedBy=multi-user.target
EOF
fi
run $SUDO systemctl daemon-reload
if [ "$UPGRADING" -eq 1 ]; then run $SUDO systemctl restart "$SERVICE_NAME"
else run $SUDO systemctl enable --now "$SERVICE_NAME"; fi

if [ "$DRY_RUN" -eq 0 ]; then
    sleep 3
    if ! $SUDO systemctl is-active --quiet "$SERVICE_NAME"; then
        err "service failed to start; diagnostics:"
        $SUDO systemctl status "$SERVICE_NAME" --no-pager || true
        $SUDO journalctl -u "$SERVICE_NAME" -n 50 --no-pager || true
        exit 40
    fi
    ok "service $SERVICE_NAME active"
    if command -v curl >/dev/null 2>&1; then
        curl -fsS --max-time 5 "http://127.0.0.1:$PORT/healthz" >/dev/null 2>&1 \
            && ok "healthz OK on 127.0.0.1:$PORT" \
            || warn "service is up but healthz didn't answer yet (give it a few seconds)"
    fi
fi

# El sidecar no sirve de nada hasta que el servidor sabe dónde está su base
# (#2429). Va después del arranque a propósito: si el colector no levanta, el
# script ya ha salido y no se toca la unidad del servidor para nada.
grant_server_read "$DATA_DIR"
wire_collector_db "$DATA_DIR/metrics.db"

# ------------------------------------------------------------------ summary --
printf '\n%s================ %s installed ================%s\n' "$C_G" "$APP_NAME" "$C_0"
printf 'Version:    %s%s\n' "$NETPULSE_VERSION" "$( [ "$UPGRADING" -eq 1 ] && echo " (upgrade — previous binary at $BIN_PATH.bak)" || true)"
printf 'Binary:     %s\n' "$BIN_PATH"
printf 'Data:       %s (metrics.db, state.json)\n' "$DATA_DIR"
printf 'Health:     http://127.0.0.1:%s/healthz (localhost only)\n' "$PORT"
printf 'Routers DB: %s (read-only)\n' "$NETPULSE_DB"
printf '\nUseful commands:\n'
printf '  systemctl status %s\n  journalctl -u %s -f\n' "$SERVICE_NAME" "$SERVICE_NAME"
printf '  sh install-collector.sh              # update to the latest stable version\n'
printf '  sh install-collector.sh --uninstall\n'
printf '\nNote: the health endpoint binds to localhost only — no firewall changes.\n'
printf '%s================================================%s\n\n' "$C_G" "$C_0"
