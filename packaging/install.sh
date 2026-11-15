#!/bin/sh
# Bittern POC payload installer for a manual Debian 13 amd64 test machine.
#
# This is a proof-of-concept bridge, not the product image installer. It
# verifies the bundled payload, installs only the packages the POC needs,
# installs the two static binaries and units, and leaves first boot to systemd
# on the next boot. Every step is idempotent.
set -eu

# Debian 13 splits the Docker CLI out of docker.io into docker-cli. docker.io
# only Recommends docker-cli, so --no-install-recommends skips it and leaves
# /usr/bin/docker absent. Keep docker-cli explicit.
#
# Debian's systemd-networkd no longer writes /etc/resolv.conf when
# systemd-resolved is absent. The POC payload must install the resolver and let
# it take its DNS servers from the lan0 DHCP lease; do not hard-code a public
# resolver.
PACKAGES='docker.io docker-cli docker-compose nftables dnsmasq chrony curl ca-certificates systemd-resolved'
RESOLV_CONF=/etc/resolv.conf
RESOLV_CONF_BACKUP=/etc/resolv.conf.bittern-poc.bak
RESOLVED_STUB_RESOLV_CONF='../run/systemd/resolve/stub-resolv.conf'
RESOLVED_UNIT=systemd-resolved.service

# The appliance never uses Docker's bridge or NAT: Frigate uses host networking
# and the Frigate config check uses --network none. Disable both so Docker does
# not need iptables or create docker0, and so a host firewall reload cannot
# leave Docker with stale rules (ADR 0004).
DOCKER_DAEMON_JSON=/etc/docker/daemon.json
DOCKER_DAEMON_CONFIG='{"iptables": false, "ip-forward": false, "bridge": "none"}'
DOCKER_CONFIG_CHANGED=0
NFTABLES_ENABLE_DROPIN=/etc/systemd/system/nftables.service.d/10-bittern-enable.conf

DRY_RUN=0
OS_RELEASE=${BITTERN_OS_RELEASE:-/etc/os-release}
SCRIPT_DIR=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)

usage() {
    cat <<'EOF'
usage: sudo ./install.sh [--dry-run] [--os-release PATH]

Install the Bittern POC payload on a manual Debian 13 amd64 test machine.

  --dry-run          verify the payload and print every planned action
  --os-release PATH  read Debian identity from PATH instead of /etc/os-release
  -h, --help         show this help

The os-release override exists so this script can be exercised on a Debian 12
development container with a Debian 13 fixture. It does not relax the root,
Debian 13, or amd64 checks.
EOF
}

log() {
    printf '%s\n' "$*"
}

warn() {
    printf 'warning: %s\n' "$*" >&2
}

die() {
    printf 'error: %s\n' "$*" >&2
    exit 1
}

run() {
    log "+ $*"
    if [ "$DRY_RUN" -eq 0 ]; then
        "$@"
    fi
}

parse_args() {
    while [ "$#" -gt 0 ]; do
        case "$1" in
            --dry-run)
                DRY_RUN=1
                ;;
            --os-release)
                [ "$#" -ge 2 ] || die "--os-release needs a path"
                OS_RELEASE=$2
                shift
                ;;
            --os-release=*)
                OS_RELEASE=${1#*=}
                ;;
            -h|--help)
                usage
                exit 0
                ;;
            *)
                usage >&2
                die "unknown argument: $1"
                ;;
        esac
        shift
    done
    [ -n "$OS_RELEASE" ] || die "the os-release path is empty"
}

os_release_value() {
    _or_key=$1
    while IFS= read -r _or_line || [ -n "$_or_line" ]; do
        _or_line=$(printf '%s' "$_or_line" | tr -d '\r')
        case "$_or_line" in
            "$_or_key"=*)
                _or_value=${_or_line#*=}
                case "$_or_value" in
                    \"*\")
                        _or_value=${_or_value#\"}
                        _or_value=${_or_value%\"}
                        ;;
                    \'*\')
                        _or_value=${_or_value#\'}
                        _or_value=${_or_value%\'}
                        ;;
                esac
                printf '%s\n' "$_or_value"
                return 0
                ;;
        esac
    done < "$OS_RELEASE"
    return 1
}

check_host() {
    [ "$(id -u)" -eq 0 ] || die "run as root, for example: sudo $SCRIPT_DIR/install.sh"

    _arch=$(uname -m)
    case "$_arch" in
        x86_64|amd64)
            ;;
        *)
            die "unsupported architecture $_arch; this payload is linux/amd64 only"
            ;;
    esac

    [ -r "$OS_RELEASE" ] || die "cannot read os-release file: $OS_RELEASE"
    _id=$(os_release_value ID) || die "cannot read ID from $OS_RELEASE"
    _version=$(os_release_value VERSION_ID) || die "cannot read VERSION_ID from $OS_RELEASE"
    [ "$_id" = debian ] || die "Debian is required; $OS_RELEASE reports ID=$_id"
    case "$_version" in
        13|13.*)
            ;;
        *)
            die "Debian 13 is required; $OS_RELEASE reports VERSION_ID=$_version"
            ;;
    esac
}

verify_payload() {
    for _file in \
        bittern \
        bitternd \
        bittern-first-boot.service \
        bitternd.service \
        install.sh \
        cleanup.sh \
        README.md \
        SHA256SUMS
    do
        [ -f "$SCRIPT_DIR/$_file" ] || die "payload is incomplete: missing $_file"
    done

    log "verifying bundled SHA256SUMS"
    (cd "$SCRIPT_DIR" && sha256sum --check --strict SHA256SUMS) ||
        die "bundled checksums do not match; re-copy the payload"
}

install_packages() {
    command -v apt-get >/dev/null 2>&1 || die "apt-get is not available; this payload expects Debian"

    check_resolver_conflicts

    log "installing Debian packages: $PACKAGES"
    run env DEBIAN_FRONTEND=noninteractive apt-get update ||
        die "apt-get update failed; check the Debian mirror and network"
    # shellcheck disable=SC2086
    run env DEBIAN_FRONTEND=noninteractive apt-get install \
        --yes --no-install-recommends $PACKAGES ||
        die "package installation failed. On Debian 13 the compose package is docker-compose; docker-compose-v2 does not exist."
}

package_installed() {
    [ "$(dpkg-query -W -f='${Status}' "$1" 2>/dev/null || true)" = "install ok installed" ]
}

check_resolver_conflicts() {
    # systemd-resolved Provides and Conflicts with resolvconf. openresolv also
    # provides resolvconf and owns the same file, even though dpkg does not
    # treat it as a hard conflict. Fail before apt can remove a manager silently.
    for _conflict in resolvconf openresolv; do
        if package_installed "$_conflict"; then
            die "$_conflict is installed and conflicts with systemd-resolved; remove it with 'sudo apt-get remove $_conflict' and rerun"
        fi
    done
}

configure_docker() {
    _daemon_dir=${DOCKER_DAEMON_JSON%/*}

    if [ -e "$DOCKER_DAEMON_JSON" ] || [ -L "$DOCKER_DAEMON_JSON" ]; then
        if [ ! -f "$DOCKER_DAEMON_JSON" ]; then
            die "$DOCKER_DAEMON_JSON exists but is not a regular file; refusing to replace it"
        fi
        _current=$(cat "$DOCKER_DAEMON_JSON")
        if [ "$_current" = "$DOCKER_DAEMON_CONFIG" ]; then
            log "docker: $DOCKER_DAEMON_JSON already has the Bittern network policy"
            return 0
        fi
        warn "docker: $DOCKER_DAEMON_JSON exists with different settings"
        warn "docker: Bittern requires $DOCKER_DAEMON_CONFIG"
        die "refusing to overwrite $DOCKER_DAEMON_JSON. Move it aside or merge the required keys, then rerun."
    fi

    log "docker: writing $DOCKER_DAEMON_JSON with $DOCKER_DAEMON_CONFIG"
    if [ "$DRY_RUN" -eq 1 ]; then
        log "+ install -d -o root -g root -m 0755 $_daemon_dir"
        log "+ write $DOCKER_DAEMON_JSON"
        DOCKER_CONFIG_CHANGED=1
        return 0
    fi

    install -d -o root -g root -m 0755 "$_daemon_dir" ||
        die "could not create $_daemon_dir"
    _tmp=$(mktemp "$DOCKER_DAEMON_JSON.bittern-poc.XXXXXX") ||
        die "could not create a temporary file beside $DOCKER_DAEMON_JSON"
    printf '%s\n' "$DOCKER_DAEMON_CONFIG" > "$_tmp"
    chmod 0644 "$_tmp"
    chown root:root "$_tmp"
    if ! mv -f "$_tmp" "$DOCKER_DAEMON_JSON"; then
        rm -f "$_tmp"
        die "could not install $DOCKER_DAEMON_JSON"
    fi
    DOCKER_CONFIG_CHANGED=1
}

enable_nftables() {
    # The rendered firewall is loaded by nftables.service. Enable it now so a
    # reboot cannot come up without the firewall. The first boot apply starts
    # it with the rendered table; this only makes that start survive reboots.
    run systemctl reset-failed nftables.service || true
    if run systemctl enable nftables.service; then
        :
    else
        _fragment=$(systemctl show -p FragmentPath --value nftables.service 2>/dev/null || true)
        if [ -z "$_fragment" ] || [ ! -f "$_fragment" ]; then
            die "could not enable nftables.service: the unit is missing. The firewall would not load after reboot; check that the nftables package installed /lib/systemd/system/nftables.service."
        fi
        if grep -q '^\[Install\]' "$_fragment"; then
            die "could not enable nftables.service. The firewall would not load after reboot; check systemctl status nftables.service and $_fragment."
        fi
        warn "nftables.service has no [Install] section; adding an explicit WantedBy=multi-user.target drop-in at $NFTABLES_ENABLE_DROPIN"
        run install -d -o root -g root -m 0755 "${NFTABLES_ENABLE_DROPIN%/*}" ||
            die "could not create the nftables.service drop-in directory"
        _tmp=$(mktemp "${NFTABLES_ENABLE_DROPIN}.bittern.XXXXXX") ||
            die "could not create a temporary nftables.service drop-in"
        printf '%s\n' '[Install]' 'WantedBy=multi-user.target' > "$_tmp"
        chmod 0644 "$_tmp"
        chown root:root "$_tmp"
        if ! mv -f "$_tmp" "$NFTABLES_ENABLE_DROPIN"; then
            rm -f "$_tmp"
            die "could not install $NFTABLES_ENABLE_DROPIN"
        fi
        run systemctl daemon-reload || die "systemctl daemon-reload failed after the nftables drop-in"
        run systemctl enable nftables.service ||
            die "could not enable nftables.service after adding $NFTABLES_ENABLE_DROPIN. The firewall would not load after reboot."
    fi
    if [ "$DRY_RUN" -eq 1 ]; then
        log "would verify: systemctl is-enabled nftables.service"
        return 0
    fi
    _enabled=$(systemctl is-enabled nftables.service 2>/dev/null || true)
    case "$_enabled" in
        enabled|enabled-runtime)
            ;;
        *)
            die "nftables.service is not enabled after installation ($_enabled). The firewall would not load after reboot."
            ;;
    esac
    log "nftables: nftables.service is enabled for the next boot"
}

configure_resolver() {
    # A stock dnsmasq starts on port 53 beside the resolver and can win the
    # bind before the rendered config sets port=0. First boot restarts dnsmasq
    # with the rendered DHCP-only config, so stop the package copy first unless
    # that config is already in place.
    if systemctl is-active --quiet dnsmasq.service 2>/dev/null &&
        ! grep -qs '^[[:space:]]*port=0' /etc/dnsmasq.d/bittern.conf; then
        run systemctl stop dnsmasq.service || true
        log "dnsmasq: stopped until first boot writes the rendered DHCP-only config"
    fi

    # The package postinst may already have enabled and started the unit. Repeat
    # both so a rerun after a failed first attempt converges.
    run systemctl reset-failed "$RESOLVED_UNIT" || true
    run systemctl enable "$RESOLVED_UNIT" ||
        die "could not enable $RESOLVED_UNIT; DNS would not survive a reboot"
    run systemctl restart "$RESOLVED_UNIT" ||
        die "could not start $RESOLVED_UNIT; DNS would not work after installation"

    if [ "$DRY_RUN" -eq 1 ]; then
        log "would point $RESOLV_CONF at the systemd-resolved stub resolver if needed"
        log "would verify: systemctl is-enabled $RESOLVED_UNIT"
        log "would verify: systemctl is-active $RESOLVED_UNIT"
        return 0
    fi

    _enabled=$(systemctl is-enabled "$RESOLVED_UNIT" 2>/dev/null || true)
    case "$_enabled" in
        enabled|enabled-runtime)
            ;;
        *)
            die "$RESOLVED_UNIT is not enabled after installation ($_enabled). DNS would not survive a reboot."
            ;;
    esac
    systemctl is-active --quiet "$RESOLVED_UNIT" ||
        die "$RESOLVED_UNIT is not active after installation. DNS would be lost until the next boot."

    _resolv_target=$(readlink "$RESOLV_CONF" 2>/dev/null || true)
    case "$_resolv_target" in
        "$RESOLVED_STUB_RESOLV_CONF"|/run/systemd/resolve/stub-resolv.conf)
            ;;
        *)
            if [ -e "$RESOLV_CONF" ] && [ ! -L "$RESOLV_CONF" ] && [ ! -f "$RESOLV_CONF" ]; then
                die "$RESOLV_CONF exists but is not a regular file or symlink; refusing to replace it"
            fi
            if [ -f "$RESOLV_CONF" ] && [ ! -L "$RESOLV_CONF" ]; then
                log "resolver: preserving the existing $RESOLV_CONF at $RESOLV_CONF_BACKUP"
                cp -a "$RESOLV_CONF" "$RESOLV_CONF_BACKUP" ||
                    die "could not preserve the existing $RESOLV_CONF"
            fi
            log "+ ln -sfn $RESOLVED_STUB_RESOLV_CONF $RESOLV_CONF"
            ln -sfn "$RESOLVED_STUB_RESOLV_CONF" "$RESOLV_CONF" ||
                die "could not point $RESOLV_CONF at systemd-resolved"
            ;;
    esac

    [ -s /run/systemd/resolve/stub-resolv.conf ] ||
        die "systemd-resolved did not create /run/systemd/resolve/stub-resolv.conf; $RESOLV_CONF would be empty after reboot"
    log "resolver: $RESOLVED_UNIT owns $RESOLV_CONF and takes DNS from the lan0 DHCP lease"
}

enable_docker() {
    # A failed docker unit from an earlier install must be cleared before the
    # daemon is started with the new configuration.
    run systemctl reset-failed docker.service || true
    run systemctl enable --now docker || die "could not enable the Docker service"
    if [ "$DOCKER_CONFIG_CHANGED" -eq 1 ]; then
        run systemctl restart docker ||
            die "could not restart Docker after writing $DOCKER_DAEMON_JSON"
    fi
    if [ "$DRY_RUN" -eq 1 ]; then
        log "would verify: /usr/bin/docker --version"
        log "would verify: /usr/bin/docker-compose version"
        return 0
    fi
    if [ ! -x /usr/bin/docker ]; then
        die "the Docker CLI is missing at /usr/bin/docker. Debian 13 provides it in the docker-cli package; install docker-cli before continuing."
    fi
    if ! /usr/bin/docker --version >/dev/null 2>&1; then
        die "docker --version failed. The POC needs the Debian docker-cli package at /usr/bin/docker; install it before continuing."
    fi
    if [ ! -x /usr/bin/docker-compose ]; then
        die "the standalone Compose binary is missing at /usr/bin/docker-compose. The POC needs Docker Compose v2 from the Debian docker-compose package; install it before continuing."
    fi
    if ! /usr/bin/docker-compose version >/dev/null 2>&1; then
        die "docker-compose version failed. The POC needs Docker Compose v2 from the Debian docker-compose package at /usr/bin/docker-compose; install it before continuing."
    fi
    log "docker: $(/usr/bin/docker --version | sed -n '1p')"
    log "docker-compose: $(/usr/bin/docker-compose version | sed -n '1p')"
}

dnsmasq_include_active() {
    _dnsmasq_conf=/etc/dnsmasq.conf
    if [ -r "$_dnsmasq_conf" ] &&
        grep -Eq '^[[:space:]]*conf-dir=/etc/dnsmasq\.d/?([[:space:]]*,[[:space:]]*\*\.conf)?[[:space:]]*$' "$_dnsmasq_conf"
    then
        log "dnsmasq: $_dnsmasq_conf loads /etc/dnsmasq.d/*.conf"
        return 0
    fi

    _dnsmasq_defaults=/etc/default/dnsmasq
    if [ -r "$_dnsmasq_defaults" ]; then
        _config_dir=$(sed -n 's/^[[:space:]]*CONFIG_DIR=//p' "$_dnsmasq_defaults" | tail -n 1 | tr -d '"')
        case "$_config_dir" in
            /etc/dnsmasq.d|/etc/dnsmasq.d,*|/etc/dnsmasq.d/*)
                log "dnsmasq: the Debian wrapper in $_dnsmasq_defaults loads /etc/dnsmasq.d"
                return 0
                ;;
        esac
    fi
    return 1
}

ensure_dnsmasq_include() {
    if dnsmasq_include_active; then
        return 0
    fi

    warn "dnsmasq does not load /etc/dnsmasq.d; adding a conf-dir line to /etc/dnsmasq.conf"

    if [ "$DRY_RUN" -eq 1 ]; then
        log "+ append 'conf-dir=/etc/dnsmasq.d/,*.conf' to /etc/dnsmasq.conf"
        if [ ! -e /etc/dnsmasq.conf ]; then
            log "+ create /etc/dnsmasq.conf with that line if the package does not provide it"
        fi
        return 0
    fi

    if [ ! -e /etc/dnsmasq.conf ]; then
        warn "/etc/dnsmasq.conf is missing after package installation; creating a minimal one"
        _tmp=$(mktemp /etc/dnsmasq.conf.bittern-poc.XXXXXX)
        printf '%s\n' 'conf-dir=/etc/dnsmasq.d/,*.conf' > "$_tmp"
        chmod 0644 "$_tmp"
        chown root:root "$_tmp"
        mv "$_tmp" /etc/dnsmasq.conf
        log "created /etc/dnsmasq.conf with conf-dir=/etc/dnsmasq.d/,*.conf"
        return 0
    fi

    _backup=/etc/dnsmasq.conf.bittern-poc.bak
    if [ ! -e "$_backup" ]; then
        cp -a /etc/dnsmasq.conf "$_backup"
        log "backed up /etc/dnsmasq.conf to $_backup"
    fi

    _tmp=$(mktemp /etc/dnsmasq.conf.bittern-poc.XXXXXX)
    cp /etc/dnsmasq.conf "$_tmp"
    cat >> "$_tmp" <<'EOF'

# Added by Bittern packaging/install.sh: load drop-ins when Debian does not.
conf-dir=/etc/dnsmasq.d/,*.conf
EOF
    chmod --reference=/etc/dnsmasq.conf "$_tmp"
    chown --reference=/etc/dnsmasq.conf "$_tmp"
    mv "$_tmp" /etc/dnsmasq.conf
    log "added conf-dir=/etc/dnsmasq.d/,*.conf to /etc/dnsmasq.conf"
}

install_binary() {
    _source=$1
    _target=$2
    _temporary="${_target}.bittern-poc.$$"
    log "+ install -o root -g root -m 0755 $_source $_temporary"
    log "+ mv -f $_temporary $_target"
    if [ "$DRY_RUN" -eq 0 ]; then
        install -o root -g root -m 0755 "$_source" "$_temporary"
        mv -f "$_temporary" "$_target"
    fi
}

install_files() {
    install_binary "$SCRIPT_DIR/bittern" /usr/bin/bittern
    install_binary "$SCRIPT_DIR/bitternd" /usr/bin/bitternd

    run install -o root -g root -m 0644 \
        "$SCRIPT_DIR/bittern-first-boot.service" \
        /etc/systemd/system/bittern-first-boot.service ||
        die "could not install bittern-first-boot.service"
    run install -o root -g root -m 0644 \
        "$SCRIPT_DIR/bitternd.service" \
        /etc/systemd/system/bitternd.service ||
        die "could not install bitternd.service"

    run install -d -o root -g root -m 0750 /etc/bittern /var/lib/bittern ||
        die "could not create /etc/bittern and /var/lib/bittern"

    run systemctl daemon-reload || die "systemctl daemon-reload failed"
    run systemctl enable bittern-first-boot.service bitternd.service ||
        die "could not enable the Bittern units"
}

print_notes() {
    cat <<'EOF'

POC WARNING
This payload is a proof-of-concept bridge for disposable test hardware. It is
not a product image, has no update or reset path, and does not install
unattended upgrades. Do not run it on a machine you cannot reinstall.

RECORDING DRIVE
First boot records a recording drive only when it is already mounted at
/var/lib/bittern/media. Format and mount the dedicated drive before the first
boot; see docs/runbooks/gk41-poc.md.

TEMPORARY SSH
The rendered firewall has no SSH accept rule. Use the console, or add a live
rule after first boot and remove it when the management path is no longer
needed:

  sudo nft insert rule inet bittern input iifname "lan0" tcp dport 22 accept comment "bittern-poc-ssh"
  sudo nft -a list chain inet bittern input | grep bittern-poc-ssh
  sudo nft delete rule inet bittern input handle <handle>

A separate nft table with an accept rule does not bypass the rendered drop,
because accept is not final across base chains. A reboot removes the live rule.
Do not persist it.

SETUP TOKEN
After the first boot and reboot, read the one-time token on the console or over
the temporary SSH path:

  sudo bittern setup-token

The token is single use. Never redirect it into a file, log, or support bundle.

RESOLVER
The installer makes systemd-resolved own /etc/resolv.conf. DNS comes from the
lan0 DHCP lease. Do not add a public resolver by hand.
EOF
}

parse_args "$@"
check_host
verify_payload

if [ "$DRY_RUN" -eq 1 ]; then
    log "Bittern POC payload installer: dry run on $(uname -m) with $OS_RELEASE"
else
    log "Bittern POC payload installer: $OS_RELEASE on $(uname -m)"
fi

install_packages
enable_nftables
configure_docker
enable_docker
configure_resolver
ensure_dnsmasq_include
install_files

if [ "$DRY_RUN" -eq 1 ]; then
    log "dry run complete: no packages, files, units, or services were changed"
else
    log "install complete: reboot, then read the setup token with sudo bittern setup-token"
fi
print_notes
