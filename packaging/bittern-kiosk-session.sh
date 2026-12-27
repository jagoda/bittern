#!/bin/sh
# Bittern local kiosk session launcher.
#
# Runs as the unprivileged bittern-kiosk user from bittern-kiosk.service. It
# verifies the local display and certificate, pins only the appliance
# certificate's SPKI hash for the loopback kiosk origin, waits for the local
# kiosk listener, and then execs cage with Chromium as the single kiosk client.
# The browser sandbox stays enabled and no other certificate is trusted.
set -eu
# shellcheck shell=sh

PATH=/usr/bin:/bin
export PATH

if [ -n "${BITTERN_KIOSK_CERT:-}" ]; then
    CERT_PATH=$BITTERN_KIOSK_CERT
    CERT_FROM_CREDENTIAL=0
elif [ -n "${CREDENTIALS_DIRECTORY:-}" ]; then
    # systemd LoadCredential=tls-cert:/etc/bittern/tls/server.crt hands the
    # unprivileged session a readable copy without widening /etc/bittern.
    CERT_PATH=$CREDENTIALS_DIRECTORY/tls-cert
    CERT_FROM_CREDENTIAL=1
else
    CERT_PATH=/etc/bittern/tls/server.crt
    CERT_FROM_CREDENTIAL=0
fi
URL=${BITTERN_KIOSK_URL:-https://127.0.0.1:8443/ui}
MANAGED_RUNTIME_DIR=/run/bittern-kiosk
if [ -n "${BITTERN_KIOSK_RUNTIME_DIR:-}" ]; then
    RUNTIME_DIR=$BITTERN_KIOSK_RUNTIME_DIR
    RUNTIME_DIR_OVERRIDDEN=1
else
    RUNTIME_DIR=$MANAGED_RUNTIME_DIR
    RUNTIME_DIR_OVERRIDDEN=0
fi
DRM_DIR=${BITTERN_KIOSK_DRM_DIR:-/sys/class/drm}
RENDER_DEVICE=${BITTERN_KIOSK_RENDER_DEVICE:-/dev/dri/renderD128}
CAGE=${BITTERN_KIOSK_CAGE:-/usr/bin/cage}
CHROMIUM=${BITTERN_KIOSK_CHROMIUM:-/usr/bin/chromium}
OPENSSL=${BITTERN_KIOSK_OPENSSL:-/usr/bin/openssl}
FINDMNT=${BITTERN_KIOSK_FINDMNT:-findmnt}
HOST=${BITTERN_KIOSK_HOST:-127.0.0.1}
PORT=${BITTERN_KIOSK_PORT:-8443}
WAIT_SECONDS=${BITTERN_KIOSK_WAIT_SECONDS:-60}

log() {
    printf '%s\n' "bittern-kiosk-session: $*" >&2
}

die() {
    log "error: $*"
    exit 1
}

is_mountpoint() {
    _path=$1
    command -v "$FINDMNT" >/dev/null 2>&1 || return 1
    _target=$("$FINDMNT" -n -o TARGET --target "$_path" 2>/dev/null || true)
    [ -n "$_target" ] || return 1
    _target_real=$(readlink -f -- "$_target" 2>/dev/null || printf '%s' "$_target")
    _path_real=$(readlink -f -- "$_path" 2>/dev/null || printf '%s' "$_path")
    [ "$_target_real" = "$_path_real" ]
}

check_display() {
    _connected=0
    for _status in "$DRM_DIR"/card*-*/status; do
        [ -r "$_status" ] || continue
        if [ "$(cat -- "$_status" 2>/dev/null || true)" = connected ]; then
            _connected=1
            break
        fi
    done
    if [ "$_connected" -eq 0 ]; then
        log "no connected DRM display under $DRM_DIR; kiosk session skipped"
        exit 0
    fi
}

log_render_device() {
    if [ ! -e "$RENDER_DEVICE" ]; then
        log "warning: no render node at $RENDER_DEVICE; Chromium cannot use hardware video decode"
        return 0
    fi
    if [ -r "$RENDER_DEVICE" ] && [ -w "$RENDER_DEVICE" ]; then
        log "hardware video decode render node is accessible: $RENDER_DEVICE"
        return 0
    fi
    log "warning: $RENDER_DEVICE is not readable and writable by $(id -un); Chromium cannot use hardware video decode"
}

check_certificate() {
    [ ! -L "$CERT_PATH" ] || die "refusing symlink certificate: $CERT_PATH"
    [ -f "$CERT_PATH" ] || die "appliance certificate is missing: $CERT_PATH; first boot has not completed"
    [ -r "$CERT_PATH" ] || die "cannot read appliance certificate: $CERT_PATH"
    if [ "$CERT_FROM_CREDENTIAL" -eq 0 ]; then
        _cert_uid=$(stat -c '%u' -- "$CERT_PATH" 2>/dev/null) ||
            die "cannot establish the owner of $CERT_PATH"
        [ "$_cert_uid" = 0 ] ||
            die "refusing appliance certificate $CERT_PATH owned by uid $_cert_uid, not root"
    fi

    SPKI=$(
        "$OPENSSL" x509 -in "$CERT_PATH" -pubkey -noout 2>/dev/null |
            "$OPENSSL" pkey -pubin -outform der 2>/dev/null |
            "$OPENSSL" dgst -sha256 -binary 2>/dev/null |
            "$OPENSSL" enc -base64 -A 2>/dev/null
    ) || SPKI=
    case "$SPKI" in
        ''|*[!A-Za-z0-9+/=]*)
            die "could not compute a base64 SHA-256 SPKI pin from $CERT_PATH"
            ;;
    esac
}

prepare_runtime() {
    case "$RUNTIME_DIR" in
        /*) ;;
        *) die "runtime directory must be an absolute path: $RUNTIME_DIR" ;;
    esac
    [ "$RUNTIME_DIR" != / ] || die "refusing / as the runtime directory"
    [ ! -L "$RUNTIME_DIR" ] || die "refusing symlink runtime directory: $RUNTIME_DIR"
    [ -d "$RUNTIME_DIR" ] || die "runtime directory is missing: $RUNTIME_DIR"
    if is_mountpoint "$RUNTIME_DIR"; then
        # systemd mounts the RuntimeDirectory writable through ReadWritePaths
        # inside this service's namespace. Accept that bind mount only at the
        # default systemd-managed path; every override or other mountpoint is
        # still refused.
        if [ "$RUNTIME_DIR_OVERRIDDEN" -eq 1 ] ||
            [ "$RUNTIME_DIR" != "$MANAGED_RUNTIME_DIR" ]; then
            die "refusing a mountpoint as the runtime directory: $RUNTIME_DIR"
        fi
    fi
    _runtime_uid=$(stat -c '%u' -- "$RUNTIME_DIR" 2>/dev/null) ||
        die "cannot establish the owner of $RUNTIME_DIR"
    [ "$_runtime_uid" = "$(id -u)" ] ||
        die "runtime directory $RUNTIME_DIR is owned by uid $_runtime_uid, not $(id -u)"

    umask 077
    SESSION_DIR=$(mktemp -d "$RUNTIME_DIR/session.XXXXXX") ||
        die "could not create a kiosk runtime session under $RUNTIME_DIR"
    [ ! -L "$SESSION_DIR" ] || die "refusing symlink kiosk runtime session: $SESSION_DIR"
    _session_uid=$(stat -c '%u' -- "$SESSION_DIR" 2>/dev/null) ||
        die "cannot establish the owner of $SESSION_DIR"
    [ "$_session_uid" = "$(id -u)" ] ||
        die "kiosk runtime session $SESSION_DIR is owned by uid $_session_uid, not $(id -u)"
    mkdir -m 0700 -- "$SESSION_DIR/profile" "$SESSION_DIR/cache" \
        "$SESSION_DIR/config" "$SESSION_DIR/data" ||
        die "could not create the kiosk profile directories under $SESSION_DIR"
}

wait_for_endpoint() {
    [ "$WAIT_SECONDS" -gt 0 ] || return 0
    command -v timeout >/dev/null 2>&1 || die "timeout is required to wait for the kiosk endpoint"
    command -v bash >/dev/null 2>&1 || die "bash is required to probe the kiosk endpoint"
    _waited=0
    while [ "$_waited" -lt "$WAIT_SECONDS" ]; do
        if timeout 1 bash -c 'exec 3<>"/dev/tcp/$1/$2"' _ "$HOST" "$PORT" 2>/dev/null; then
            return 0
        fi
        _waited=$((_waited + 1))
        sleep 1
    done
    return 1
}

[ "$(id -u)" -ne 0 ] ||
    die "refusing to run the kiosk browser session as root"

case "$URL" in
    https://127.0.0.1:8443/*) ;;
    *) die "kiosk URL must stay on the loopback kiosk listener https://127.0.0.1:8443/: $URL" ;;
esac
case "$HOST" in
    127.0.0.1) ;;
    *) die "kiosk readiness host must be 127.0.0.1: $HOST" ;;
esac
case "$PORT" in
    ''|*[!0-9]*) die "kiosk readiness port must be numeric: $PORT" ;;
esac
case "$WAIT_SECONDS" in
    ''|*[!0-9]*) die "kiosk wait seconds must be numeric: $WAIT_SECONDS" ;;
esac
[ -x "$OPENSSL" ] || die "openssl is missing: $OPENSSL"
[ -x "$CAGE" ] || die "cage is missing: $CAGE"
[ -x "$CHROMIUM" ] || die "chromium is missing: $CHROMIUM"

check_display
log_render_device
check_certificate
prepare_runtime

if ! wait_for_endpoint; then
    die "local kiosk endpoint $HOST:$PORT did not accept connections within ${WAIT_SECONDS}s; check bitternd.service and the --kiosk-listen 127.0.0.1:8443 listener"
fi

HOME=$SESSION_DIR
XDG_RUNTIME_DIR=$RUNTIME_DIR
XDG_CONFIG_HOME=$SESSION_DIR/config
XDG_CACHE_HOME=$SESSION_DIR/cache
XDG_DATA_HOME=$SESSION_DIR/data
XDG_SESSION_TYPE=wayland
# Keep the XKB keymap deterministic for cage -s: the pc105 evdev map includes
# srvr_ctrl(fkey2vt), which maps Ctrl+Alt+F1..F12 to XF86Switch_VT_1..12.
XKB_DEFAULT_RULES=evdev
XKB_DEFAULT_MODEL=pc105
XKB_DEFAULT_LAYOUT=us
XKB_DEFAULT_VARIANT=
XKB_DEFAULT_OPTIONS=
export HOME XDG_RUNTIME_DIR XDG_CONFIG_HOME XDG_CACHE_HOME XDG_DATA_HOME XDG_SESSION_TYPE
export XKB_DEFAULT_RULES XKB_DEFAULT_MODEL XKB_DEFAULT_LAYOUT XKB_DEFAULT_VARIANT XKB_DEFAULT_OPTIONS

log "starting cage and Chromium on $URL"
exec "$CAGE" -s -d -m last -- "$CHROMIUM" \
    --kiosk \
    --ozone-platform=wayland \
    --user-data-dir="$SESSION_DIR/profile" \
    --disk-cache-dir="$SESSION_DIR/cache" \
    --disk-cache-size=67108864 \
    --password-store=basic \
    --no-first-run \
    --no-default-browser-check \
    --noerrdialogs \
    --hide-crash-restore-bubble \
    --disable-translate \
    --disable-pinch \
    --disable-print-preview \
    --disable-dev-shm-usage \
    --disable-background-networking \
    --disable-component-update \
    --disable-sync \
    --disable-default-apps \
    --no-pings \
    --disable-domain-reliability \
    --touch-events=enabled \
    --overscroll-history-navigation=0 \
    --disable-features=Translate,MediaRouter \
    --enable-features=AcceleratedVideoDecoder,AcceleratedVideoDecodeLinuxGL \
    --host-resolver-rules="MAP * ~NOTFOUND, EXCLUDE 127.0.0.1" \
    --no-proxy-server \
    --ignore-certificate-errors-spki-list="$SPKI" \
    "$URL"
