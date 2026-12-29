#!/bin/sh
# Bittern beta preparation kit installer for a manual Debian 13 amd64 test machine.
#
# This is a beta bootstrap, not the product image installer. It verifies the
# bundled kit, installs the packages the beta device needs, installs the static
# binaries and the fixed launcher entry points, the units, and the CI test trust
# anchor, and leaves first boot to systemd on the next boot. Every step is
# idempotent.
set -eu

# Debian 13 splits the Docker CLI out of docker.io into docker-cli. docker.io
# only Recommends docker-cli, so --no-install-recommends skips it and leaves
# /usr/bin/docker absent. Keep docker-cli explicit.
#
# Debian's systemd-networkd no longer writes /etc/resolv.conf when
# systemd-resolved is absent. The beta kit must install the resolver and let
# it take its DNS servers from the lan0 DHCP lease; do not hard-code a public
# resolver.
#
# Kiosk: cage is the maintained Wayland kiosk compositor (ADR 0022), Chromium
# provides the browser, and chromium-sandbox keeps its setuid sandbox fallback
# because --no-install-recommends skips recommends. libpam-systemd supplies the
# logind PAM session and the logind seat backend for libseat, so no seatd daemon
# is needed. fonts-dejavu-core covers the UI text, and the Mesa, libva and Intel
# media VA-API packages provide DRM/GPU compositing and local video decode. No
# desktop environment or display manager is added (ADR 0007). openssl is
# explicit because the kiosk wrapper computes the certificate SPKI pin with it.
#
# Opt-in WireGuard remote access and tunnel-only SSH: wireguard-tools provides
# wg, openssh-server provides sshd and ssh-keygen, openssh-sftp-server is
# explicit because --no-install-recommends skips it even though Debian's
# openssh-server only recommends it, and sudo provides visudo plus the sudo
# group for the bittern-admin NOPASSWD drop-in. The installer disables
# ssh.service and ssh.socket after install; the agent enables SSH only when
# WireGuard remote access is configured.
PACKAGES='docker.io docker-cli docker-compose nftables dnsmasq chrony tzdata curl ca-certificates openssl systemd-resolved qrencode sqlite3 cage chromium chromium-sandbox libpam-systemd fonts-dejavu-core libgl1-mesa-dri libva2 libva-drm2 intel-media-va-driver wireguard-tools openssh-server openssh-sftp-server sudo'
RESOLV_CONF=/etc/resolv.conf
RESOLV_CONF_BACKUP=/etc/resolv.conf.bittern-poc.bak
RESOLVED_STUB_RESOLV_CONF='../run/systemd/resolve/stub-resolv.conf'
RESOLVED_UNIT=systemd-resolved.service

# First boot consumes this one-line file when it creates appliance.yaml. It is
# install-time input, not an appliance.yaml field: the installer writes it, and
# an existing appliance.yaml is never overwritten. The value comes from the
# generated kit VERSION stamp, never from a hand edit on the device.
INSTALL_CHANNEL_FILE=/etc/bittern/install-channel

# The kit installs its anchor into the rotation store. The image store stays
# absent on a kit device; the release loader reads both stores and trusts the
# union.
TRUST_ROTATION_DIR=/etc/bittern/trust/release-keys

# The install preflight bootstraps the management link and a local resolver
# before apt runs. The bootstrap .network lives in /run so it is transient: it
# disappears on reboot, and first boot writes the rendered files under /etc.
BOOTSTRAP_NETWORK_DIR=/run/systemd/network
BOOTSTRAP_NETWORK_FILE=$BOOTSTRAP_NETWORK_DIR/90-bittern-bootstrap.network

# The appliance never uses Docker's bridge or NAT: Frigate uses host networking
# and the Frigate config check uses --network none. Disable both so Docker does
# not need iptables or create docker0, and so a host firewall reload cannot
# leave Docker with stale rules (ADR 0004).
DOCKER_DAEMON_JSON=/etc/docker/daemon.json
DOCKER_DAEMON_CONFIG='{"iptables": false, "ip-forward": false, "bridge": "none"}'
DOCKER_CONFIG_CHANGED=0
NFTABLES_ENABLE_DROPIN=/etc/systemd/system/nftables.service.d/10-bittern-enable.conf
KIOSK_SESSION_BIN=/usr/libexec/bittern/bittern-kiosk-session
KIOSK_SYSUSERS_FILE=/usr/lib/sysusers.d/bittern-kiosk.conf
KIOSK_PAM_FILE=/etc/pam.d/bittern-kiosk
KIOSK_POLICY_FILE=/etc/chromium/policies/managed/bittern-kiosk.json

# Remote administration account and default-off SSH state. The account has no
# password; access is public-key only through keys managed by the agent, and
# the sudoers drop-in grants NOPASSWD sudo over the WireGuard SSH tunnel.
ADMIN_USER=bittern-admin
ADMIN_GROUP=bittern-admin
ADMIN_HOME=/home/bittern-admin
ADMIN_SYSUSERS_FILE=/usr/lib/sysusers.d/bittern-admin.conf
ADMIN_TMPFILES_FILE=/usr/lib/tmpfiles.d/bittern-admin.conf
ADMIN_SUDOERS_FILE=/etc/sudoers.d/bittern-admin
ADMIN_SSH_DIR=/etc/bittern/ssh
SSH_UNITS='ssh.socket ssh.service'

DRY_RUN=0
OS_RELEASE=${BITTERN_OS_RELEASE:-/etc/os-release}
SCRIPT_DIR=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)

usage() {
    cat <<'EOF'
usage: sudo ./install.sh [--dry-run] [--os-release PATH]

Install the Bittern beta preparation kit on a manual Debian 13 amd64 test
machine.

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
        bittern-launch \
        platform.json \
        bittern-first-boot.service \
        bittern-image-prewarm.service \
        bittern-update.service \
        bitternd.service \
        bittern-kiosk.service \
        bittern-console-login.service \
        bittern-console-login.path \
        bittern-kiosk-tty2.service \
        bittern-kiosk-session.sh \
        bittern-kiosk.sysusers.conf \
        bittern-kiosk.pam \
        bittern-kiosk.policy.json \
        bittern-admin.sysusers.conf \
        bittern-admin.tmpfiles.conf \
        bittern-admin.sudoers \
        install.sh \
        cleanup.sh \
        storage-setup.sh \
        README.md \
        VERSION \
        SHA256SUMS
    do
        [ -f "$SCRIPT_DIR/$_file" ] || die "kit is incomplete: missing $_file"
    done

    log "verifying bundled SHA256SUMS"
    (cd "$SCRIPT_DIR" && sha256sum --check --strict SHA256SUMS) ||
        die "bundled checksums do not match; re-copy the kit"
}

install_packages() {
    command -v apt-get >/dev/null 2>&1 || die "apt-get is not available; this payload expects Debian"

    check_resolver_conflicts
    ensure_install_network

    log "installing Debian packages: $PACKAGES"
    run env DEBIAN_FRONTEND=noninteractive apt-get update ||
        die "apt-get update failed; check the Debian mirror and network"
    # shellcheck disable=SC2086
    run env DEBIAN_FRONTEND=noninteractive apt-get install \
        --yes --no-install-recommends $PACKAGES ||
        die "package installation failed. On Debian 13 the compose package is docker-compose; docker-compose-v2 does not exist."

    if [ "$DRY_RUN" -eq 0 ]; then
        command -v qrencode >/dev/null 2>&1 ||
            die "the qrencode command is missing after package installation; the setup QR would not work"
        command -v sqlite3 >/dev/null 2>&1 ||
            die "the sqlite3 command is missing after package installation; the update database backup would fail"
        command -v cage >/dev/null 2>&1 ||
            die "the cage command is missing after package installation; the kiosk session would not start"
        [ -x /usr/bin/chromium ] ||
            die "the chromium command is missing after package installation; the kiosk session would not start"
        [ -u /usr/lib/chromium/chrome-sandbox ] ||
            die "the Chromium sandbox helper is missing or not setuid at /usr/lib/chromium/chrome-sandbox; install chromium-sandbox"
        [ -f /usr/lib/x86_64-linux-gnu/security/pam_systemd.so ] ||
            die "pam_systemd.so is missing after package installation; the kiosk logind seat session would not work"
        [ -f /usr/lib/x86_64-linux-gnu/dri/iHD_drv_video.so ] ||
            die "the Intel VA-API driver is missing after package installation; local video decode would not be accelerated"
        [ -x /usr/bin/openssl ] ||
            die "the openssl command is missing after package installation; the kiosk certificate pin could not be computed"
        command -v wg >/dev/null 2>&1 ||
            die "the wg command is missing after package installation; WireGuard remote access would not work"
        [ -x /usr/sbin/sshd ] ||
            die "the sshd binary is missing at /usr/sbin/sshd; WireGuard SSH remote access would not work"
        [ -x /usr/lib/openssh/sftp-server ] ||
            die "the sftp-server binary is missing at /usr/lib/openssh/sftp-server; install openssh-sftp-server because --no-install-recommends skips it"
        command -v sudo >/dev/null 2>&1 ||
            die "the sudo command is missing after package installation; bittern-admin could not run the beta kit"
        [ -x /usr/bin/ssh-keygen ] ||
            die "the ssh-keygen command is missing after package installation; SSH host keys could not be ensured"
    fi
}

package_installed() {
    [ "$(dpkg-query -W -f='${Status}' "$1" 2>/dev/null || true)" = "install ok installed" ]
}

prepare_storage() {
    log "preparing recording storage without formatting"
    if [ "$DRY_RUN" -eq 1 ]; then
        log "+ $SCRIPT_DIR/storage-setup.sh < /dev/null (non-destructive; no --format)"
        return 0
    fi

    _storage_rc=0
    "$SCRIPT_DIR/storage-setup.sh" < /dev/null || _storage_rc=$?
    case "$_storage_rc" in
        0)
            log "recording storage is mounted at /var/lib/bittern/media"
            ;;
        2)
            warn "no eligible recording drive was found; the install continues without recordings and the wizard reports storage"
            ;;
        3)
            warn "a recording drive needs formatting; the install continues without recordings. Run the printed --format command before first boot"
            ;;
        4)
            warn "a recording drive needs an explicit choice; the install continues without recordings. Run storage-setup.sh --list, then choose with --device PATH before first boot"
            ;;
        *)
            warn "recording storage setup failed with exit $_storage_rc; the install continues without recordings. Fix the printed error and run storage-setup.sh before first boot"
            ;;
    esac
}

camera_macs() {
    # The camera side must never be selected as the management link. The
    # generated 10-cam0.link carries its MAC, and a first-boot appliance.yaml
    # carries the same match. A clean Debian install has neither, so the runbook
    # also requires the camera NIC to stay unplugged until first boot.
    {
        for _cm_link in /etc/systemd/network/*cam0*.link; do
            [ -f "$_cm_link" ] || continue
            sed -n 's/^[[:space:]]*MACAddress=//p' "$_cm_link"
        done
        if [ -f /etc/bittern/appliance.yaml ]; then
            awk '
                /^[[:space:]]*cam0:[[:space:]]*$/ { in_cam0 = 1; next }
                in_cam0 && /^[^[:space:]]/ { in_cam0 = 0 }
                in_cam0 && /^[[:space:]]*mac:[[:space:]]*/ {
                    sub(/^[[:space:]]*mac:[[:space:]]*/, "")
                    print
                    in_cam0 = 0
                }
            ' /etc/bittern/appliance.yaml
        fi
    } | tr 'A-F' 'a-f' | awk 'NF && !seen[$0]++'
}

physical_ethernet_links() {
    _pel_camera_macs=$1
    for _pel_dir in /sys/class/net/*; do
        [ -d "$_pel_dir" ] || continue
        _pel_name=${_pel_dir##*/}
        case "$_pel_name" in
            lo|cam0|docker*|veth*|br-*|virbr*|tun*|tap*|wg*|tailscale*|cni*|flannel*|dummy*|bond*|wl*)
                continue
                ;;
        esac
        # Only physical links have a device symlink. This excludes the QEMU
        # harness socket links, bridges, and other virtual interfaces.
        [ -e "$_pel_dir/device" ] || continue
        [ "$(cat "$_pel_dir/type" 2>/dev/null || printf '0')" = 1 ] || continue
        [ ! -e "$_pel_dir/wireless" ] || continue
        [ ! -e "$_pel_dir/phy80211" ] || continue
        _pel_mac=$(cat "$_pel_dir/address" 2>/dev/null || true)
        case " $_pel_camera_macs " in
            *" $_pel_mac "*)
                continue
                ;;
        esac
        printf '%s\n' "$_pel_name"
    done
}

select_management_link() {
    _sml_candidates=$1
    _sml_live=
    for _sml_name in $_sml_candidates; do
        _sml_carrier=$(cat "/sys/class/net/$_sml_name/carrier" 2>/dev/null || printf '0')
        if [ "$_sml_carrier" = 1 ]; then
            _sml_live="$_sml_live $_sml_name"
        fi
    done
    # Word splitting is the point: each candidate becomes one positional argument.
    # shellcheck disable=SC2086
    set -- $_sml_live
    if [ "$#" -eq 0 ]; then
        return 1
    fi
    if [ "$#" -eq 1 ]; then
        printf '%s\n' "$1"
        return 0
    fi

    _sml_default=$(ip -4 route show default 2>/dev/null |
        awk '{ for (i = 1; i < NF; i++) if ($i == "dev") { print $(i + 1); exit } }')
    for _sml_name in "$@"; do
        if [ "$_sml_name" = "$_sml_default" ]; then
            printf '%s\n' "$_sml_name"
            return 0
        fi
    done
    for _sml_name in "$@"; do
        if [ "$_sml_name" = lan0 ]; then
            printf '%s\n' "$_sml_name"
            return 0
        fi
    done
    printf 'multiple Ethernet links have carrier: %s\n' "$*" >&2
    return 2
}

network_has_ipv4() {
    ip -4 -o addr show dev "$1" 2>/dev/null | grep -q ' inet '
}

network_has_default_route() {
    ip -4 route show default 2>/dev/null | grep -q "dev $1"
}

networkd_lease_file() {
    _nlf_ifindex=$(cat "/sys/class/net/$1/ifindex" 2>/dev/null || true)
    [ -n "$_nlf_ifindex" ] || return 1
    for _nlf_file in /run/systemd/netif/leases/*; do
        [ -f "$_nlf_file" ] || continue
        case "${_nlf_file##*/}" in
            "$_nlf_ifindex"|"$_nlf_ifindex".*)
                printf '%s\n' "$_nlf_file"
                return 0
                ;;
        esac
    done
    return 1
}

ipv4_values() {
    # Both separators map to a newline; the repeated replacement is intentional.
    # shellcheck disable=SC2020
    tr ' ,' '\n\n' | tr '\t' '\n' |
        sed 's/^[[:space:]]*//; s/[[:space:]]*$//' |
        grep -E '^[0-9]{1,3}(\.[0-9]{1,3}){3}$' |
        awk '!seen[$0]++'
}

dhcp_dns_servers() {
    _dds_iface=$1
    _dds_lease=$(networkd_lease_file "$_dds_iface" || true)
    if [ -n "$_dds_lease" ]; then
        sed -n 's/^DNS=//p' "$_dds_lease" | ipv4_values || true
    fi
    if command -v networkctl >/dev/null 2>&1; then
        networkctl status "$_dds_iface" 2>/dev/null |
            sed -n 's/^[[:space:]]*DNS:[[:space:]]*//p' | ipv4_values || true
    fi
    if command -v resolvectl >/dev/null 2>&1; then
        resolvectl dns "$_dds_iface" 2>/dev/null |
            grep -oE '([0-9]{1,3}\.){3}[0-9]{1,3}' | ipv4_values || true
    fi
    return 0
}

default_gateway_for() {
    ip -4 route show default dev "$1" 2>/dev/null |
        awk '{ for (i = 1; i < NF; i++) if ($i == "via") { print $(i + 1); exit } }'
}

write_bootstrap_network() {
    _wbn_iface=$1
    log "+ write $BOOTSTRAP_NETWORK_FILE for $_wbn_iface (transient, removed at reboot)"
    if [ "$DRY_RUN" -eq 1 ]; then
        return 0
    fi
    install -d -o root -g root -m 0755 "$BOOTSTRAP_NETWORK_DIR" ||
        die "could not create $BOOTSTRAP_NETWORK_DIR for the install network bootstrap"
    _wbn_tmp=$(mktemp "$BOOTSTRAP_NETWORK_FILE.XXXXXX") ||
        die "could not create a temporary bootstrap network file"
    cat > "$_wbn_tmp" <<EOF
# Written by Bittern packaging/install.sh for the install session only.
# This file lives in /run and disappears on reboot.
[Match]
Name=$_wbn_iface

[Network]
DHCP=ipv4
IPv6AcceptRA=no

[DHCPv4]
UseDNS=yes
EOF
    chmod 0644 "$_wbn_tmp"
    chown root:root "$_wbn_tmp"
    if ! mv -f "$_wbn_tmp" "$BOOTSTRAP_NETWORK_FILE"; then
        rm -f "$_wbn_tmp"
        die "could not install $BOOTSTRAP_NETWORK_FILE"
    fi
    log "network: wrote $BOOTSTRAP_NETWORK_FILE for $_wbn_iface"
}

remove_bootstrap_network() {
    [ -f "$BOOTSTRAP_NETWORK_FILE" ] || return 0
    log "+ rm -f $BOOTSTRAP_NETWORK_FILE (install session only; first boot writes /etc/systemd/network)"
    if [ "$DRY_RUN" -eq 1 ]; then
        return 0
    fi
    rm -f "$BOOTSTRAP_NETWORK_FILE" ||
        warn "could not remove $BOOTSTRAP_NETWORK_FILE"
}

bootstrap_dhcp() {
    _bd_iface=$1
    log "network: no IPv4 address on $_bd_iface; starting DHCP for the install session"
    write_bootstrap_network "$_bd_iface"

    _bd_networkd=0
    if command -v networkctl >/dev/null 2>&1; then
        _bd_networkd=1
        log "+ systemctl start systemd-networkd.service"
        if ! systemctl start systemd-networkd.service 2>/dev/null; then
            warn "systemd-networkd did not start; trying dhclient"
            _bd_networkd=0
        fi
    else
        warn "networkctl is not available; trying dhclient"
    fi

    if [ "$_bd_networkd" -eq 1 ]; then
        _bd_reload=0
        log "+ networkctl reload"
        networkctl reload >/dev/null 2>&1 || _bd_reload=1
        log "+ networkctl reconfigure $_bd_iface"
        networkctl reconfigure "$_bd_iface" >/dev/null 2>&1 || _bd_reload=1
        if [ "$_bd_reload" -eq 1 ]; then
            log "+ systemctl restart systemd-networkd.service"
            if ! systemctl restart systemd-networkd.service >/dev/null 2>&1; then
                warn "systemd-networkd restart failed; trying dhclient"
                _bd_networkd=0
            fi
        fi
    fi

    _bd_wait=0
    while [ "$_bd_wait" -lt 60 ]; do
        if network_has_ipv4 "$_bd_iface" && network_has_default_route "$_bd_iface"; then
            _bd_address=$(ip -4 -o addr show dev "$_bd_iface" | awk '{ print $4; exit }')
            log "network: $_bd_iface obtained $_bd_address from DHCP"
            return 0
        fi
        if [ "$_bd_wait" -eq 5 ] && [ "$_bd_networkd" -eq 0 ]; then
            if command -v dhclient >/dev/null 2>&1; then
                log "+ dhclient -1 -v $_bd_iface"
                dhclient -1 -v "$_bd_iface" >/dev/null 2>&1 ||
                    warn "dhclient did not obtain a lease on $_bd_iface"
            fi
        fi
        sleep 1
        _bd_wait=$((_bd_wait + 1))
    done

    die "could not obtain an IPv4 address on $_bd_iface. Connect the house LAN to the management NIC, leave the camera NIC unplugged, verify the DHCP server, and rerun. apt was not started and no packages were changed."
}

seed_resolv_conf() {
    _src_iface=$1
    _src_source=$2
    _src_servers=$3
    log "network: no working DNS; seeding $RESOLV_CONF from the $_src_source on $_src_iface"
    if [ "$DRY_RUN" -eq 1 ]; then
        return 0
    fi
    _src_tmp=$(mktemp "$RESOLV_CONF.bittern-install.XXXXXX") ||
        die "could not create a temporary $RESOLV_CONF"
    {
        printf '# Written by Bittern packaging/install.sh from the %s on %s.\n' \
            "$_src_source" "$_src_iface"
        for _src_server in $_src_servers; do
            printf 'nameserver %s\n' "$_src_server"
        done
    } > "$_src_tmp"
    chmod 0644 "$_src_tmp"
    chown root:root "$_src_tmp"
    if ! mv -f "$_src_tmp" "$RESOLV_CONF"; then
        rm -f "$_src_tmp"
        die "could not seed $RESOLV_CONF from the $_src_source"
    fi
    log "network: seeded $RESOLV_CONF from the $_src_source on $_src_iface ($_src_servers)"
}

dns_resolves() {
    if command -v timeout >/dev/null 2>&1; then
        timeout 5 getent hosts deb.debian.org >/dev/null 2>&1
    else
        getent hosts deb.debian.org >/dev/null 2>&1
    fi
}

verify_install_dns() {
    _vid_iface=$1
    _vid_source=$2
    _vid_wait=0
    while [ "$_vid_wait" -lt 30 ]; do
        if dns_resolves; then
            log "network: getent hosts deb.debian.org resolved before apt"
            log "network: install network bootstrap ready"
            return 0
        fi
        sleep 1
        _vid_wait=$((_vid_wait + 1))
    done
    warn "current $RESOLV_CONF:"
    sed 's/^/warning:   /' "$RESOLV_CONF" >&2 || true
    die "getent hosts deb.debian.org failed after seeding $RESOLV_CONF from the $_vid_source on $_vid_iface. apt was not started and no packages were changed. Check the DHCP server and the local resolver; do not add a public resolver."
}

ensure_install_network() {
    if [ "$DRY_RUN" -eq 0 ] && [ -f "$BOOTSTRAP_NETWORK_FILE" ]; then
        log "network: removing stale $BOOTSTRAP_NETWORK_FILE before the preflight"
        rm -f "$BOOTSTRAP_NETWORK_FILE" || warn "could not remove stale $BOOTSTRAP_NETWORK_FILE"
    fi
    _ein_camera_macs=$(camera_macs)
    _ein_candidates=$(physical_ethernet_links "$_ein_camera_macs")
    if [ -z "$_ein_candidates" ]; then
        if [ "$DRY_RUN" -eq 1 ]; then
            warn "dry run: no physical Ethernet link is available; a real run would stop before apt"
            log "would verify: getent hosts deb.debian.org"
            return 0
        fi
        die "no physical Ethernet link is available for the management network. Connect the house LAN and rerun. apt was not started and no packages were changed."
    fi

    _ein_list=
    for _ein_link in $_ein_candidates; do
        _ein_list="$_ein_list $_ein_link"
    done
    log "network: candidate Ethernet links:$_ein_list"
    if [ "$DRY_RUN" -eq 1 ]; then
        log "network: would bring up the candidate links and choose the one with carrier"
    else
        for _ein_link in $_ein_candidates; do
            log "+ ip link set dev $_ein_link up"
            ip link set dev "$_ein_link" up 2>/dev/null ||
                warn "could not bring up $_ein_link"
        done
        sleep 1
    fi

    _ein_rc=0
    if _ein_iface=$(select_management_link "$_ein_candidates"); then
        :
    else
        _ein_rc=$?
        _ein_iface=
    fi
    if [ -z "$_ein_iface" ]; then
        if [ "$DRY_RUN" -eq 1 ]; then
            warn "dry run: no management Ethernet link has carrier; a real run would stop before apt"
            log "would write $BOOTSTRAP_NETWORK_FILE, obtain DHCP, seed $RESOLV_CONF from the local lease, and verify getent"
            return 0
        fi
        if [ "$_ein_rc" -eq 2 ]; then
            die "multiple Ethernet links have carrier; cannot choose the management NIC. Leave only the house LAN connected and the camera NIC unplugged, then rerun. apt was not started and no packages were changed."
        fi
        die "no management Ethernet link has carrier. Connect the house LAN to the management NIC, leave the camera NIC unplugged, and rerun. apt was not started and no packages were changed."
    fi
    log "network: management interface $_ein_iface has carrier"

    if [ "$DRY_RUN" -eq 1 ]; then
        log "would write $BOOTSTRAP_NETWORK_FILE for $_ein_iface if it has no IPv4 address"
        log "would wait for an IPv4 address and default route on $_ein_iface"
        log "would seed $RESOLV_CONF from the DHCP lease or the default gateway"
        log "would verify: getent hosts deb.debian.org"
        return 0
    fi

    if network_has_ipv4 "$_ein_iface" && network_has_default_route "$_ein_iface"; then
        log "network: $_ein_iface already has an IPv4 address and default route"
    else
        bootstrap_dhcp "$_ein_iface"
    fi

    if dns_resolves; then
        log "network: DNS already resolves deb.debian.org"
        log "network: install network bootstrap ready"
        return 0
    fi

    _ein_servers=$(dhcp_dns_servers "$_ein_iface")
    _ein_source='DHCP lease'
    if [ -z "$_ein_servers" ]; then
        _ein_gateway=$(default_gateway_for "$_ein_iface")
        if [ -n "$_ein_gateway" ]; then
            _ein_servers=$_ein_gateway
            _ein_source='default gateway'
        fi
    fi
    if [ -z "$_ein_servers" ]; then
        die "the DHCP lease on $_ein_iface provided no DNS server and no default gateway is available. apt was not started and no packages were changed. Fix the local DHCP server; do not hard-code a public resolver."
    fi

    seed_resolv_conf "$_ein_iface" "$_ein_source" "$_ein_servers"
    verify_install_dns "$_ein_iface" "$_ein_source"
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

unit_reboot_consequence() {
    case "$1" in
        docker.service)
            printf '%s' "Docker would not start after reboot, so Frigate could not run and the status page would report Degraded."
            ;;
        nftables.service)
            printf '%s' "The rendered firewall would not load after reboot."
            ;;
        systemd-networkd.service)
            printf '%s' "The appliance would lose lan0, cam0 and DNS after reboot."
            ;;
        systemd-resolved.service)
            printf '%s' "DNS would not survive a reboot."
            ;;
        dnsmasq.service)
            printf '%s' "The camera segment would lose DHCP after reboot."
            ;;
        chrony.service)
            printf '%s' "Time sync and the camera NTP server would not start after reboot."
            ;;
        bittern-first-boot.service)
            printf '%s' "First boot would not run on the next boot, so setup would not complete."
            ;;
        bittern-image-prewarm.service)
            printf '%s' "The recording software would not download in the background, so the first camera apply would have to start and wait for the download."
            ;;
        bittern-update.service)
            printf '%s' "An interrupted update would not resume after reboot."
            ;;
        bitternd.service)
            printf '%s' "The status API and UI would not start after reboot."
            ;;
        bittern-kiosk.service)
            printf '%s' "The local kiosk display would not start after reboot; the network UI, recording, and setup would still work."
            ;;
        bittern-console-login.service)
            printf '%s' "The authenticated tty2 console escape hatch would not be available after reboot."
            ;;
        bittern-console-login.path)
            printf '%s' "The tty2 console escape hatch would not activate in the same boot after setup writes the administrator password."
            ;;
        *)
            printf '%s' "The unit would not start after reboot."
            ;;
    esac
}

enable_unit() {
    # Enable a unit and prove the enablement took. The caller names the reboot
    # consequence that the shared helper prints on failure. The nftables case
    # keeps the existing no-[Install] drop-in fallback because some Debian
    # builds ship that unit without an install section.
    _eu_unit=$1
    _eu_consequence=$(unit_reboot_consequence "$_eu_unit")
    run systemctl reset-failed "$_eu_unit" || true
    if run systemctl enable "$_eu_unit"; then
        :
    else
        _fragment=$(systemctl show -p FragmentPath --value "$_eu_unit" 2>/dev/null || true)
        if [ -z "$_fragment" ] || [ ! -f "$_fragment" ]; then
            die "could not enable $_eu_unit: the unit is missing. $_eu_consequence"
        fi
        if [ "$_eu_unit" = nftables.service ] && ! grep -q '^\[Install\]' "$_fragment"; then
            warn "$_eu_unit has no [Install] section; adding an explicit WantedBy=multi-user.target drop-in at $NFTABLES_ENABLE_DROPIN"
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
            run systemctl enable "$_eu_unit" ||
                die "could not enable $_eu_unit after adding $NFTABLES_ENABLE_DROPIN. $_eu_consequence"
        else
            die "could not enable $_eu_unit. $_eu_consequence Check systemctl status $_eu_unit and $_fragment."
        fi
    fi
    if [ "$DRY_RUN" -eq 1 ]; then
        log "would verify: systemctl is-enabled $_eu_unit"
        return 0
    fi
    _enabled=$(systemctl is-enabled "$_eu_unit" 2>/dev/null || true)
    case "$_enabled" in
        enabled|enabled-runtime)
            ;;
        *)
            die "$_eu_unit is not enabled after installation ($_enabled). $_eu_consequence"
            ;;
    esac
    log "$_eu_unit: enabled for the next boot"
}

disable_sync_wait_units() {
    # Boot never waits for a clock source (ADR 0035). Debian ships the wait
    # units disabled, but an image preset or an operator can enable them, and
    # chrony-wait has no upper bound on a device with no internet. The
    # appliance must boot and serve time to cameras without one, so convergence
    # here removes both. A missing unit is not an error.
    for _ds_unit in chrony-wait.service systemd-time-wait-sync.service; do
        if ! systemctl list-unit-files --no-legend "$_ds_unit" 2>/dev/null | grep -q .; then
            continue
        fi
        run systemctl disable --now "$_ds_unit" || true
        if [ "$DRY_RUN" -eq 1 ]; then
            log "would verify: systemctl is-enabled $_ds_unit"
            continue
        fi
        _ds_state=$(systemctl is-enabled "$_ds_unit" 2>/dev/null || true)
        case "$_ds_state" in
            enabled|enabled-runtime)
                die "$_ds_unit still waits for time synchronisation and would stall a boot without a source"
                ;;
        esac
        log "$_ds_unit: disabled; boot does not wait for time synchronisation"
    done
}

enable_units() {
    # One owner for every unit the payload installs. Debian may enable some of
    # these from a package postinst, but Bittern does not rely on that: a clean
    # install, a rerun after a failure, or a system where an operator disabled a
    # unit must converge here. Apply owns the rendered Frigate unit because it
    # does not exist until the first camera apply.
    enable_unit docker.service
    enable_unit nftables.service
    enable_unit systemd-networkd.service
    enable_unit systemd-resolved.service
    enable_unit dnsmasq.service
    enable_unit chrony.service
    enable_unit bittern-first-boot.service
    enable_unit bittern-image-prewarm.service
    enable_unit bittern-update.service
    enable_unit bitternd.service
    enable_unit bittern-kiosk.service
    enable_unit bittern-console-login.service
    enable_unit bittern-console-login.path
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

    # The package postinst may already have enabled and started the unit. This
    # function only restarts it so the stub resolver file exists for the rest of
    # the install; enable_units owns the persistent enablement.
    run systemctl reset-failed "$RESOLVED_UNIT" || true
    run systemctl restart "$RESOLVED_UNIT" ||
        die "could not start $RESOLVED_UNIT; DNS would not work after installation"

    if [ "$DRY_RUN" -eq 1 ]; then
        log "would point $RESOLV_CONF at the systemd-resolved stub resolver if needed"
        log "would verify: systemctl is-active $RESOLVED_UNIT"
        return 0
    fi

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

start_docker() {
    # enable_units owns the persistent enablement. This starts the daemon with
    # the policy written by configure_docker and restarts it when the policy
    # changed. A failed docker unit from an earlier install must be cleared
    # before the daemon is started.
    run systemctl reset-failed docker.service || true
    run systemctl start docker || die "could not start the Docker service"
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
        die "docker --version failed. The beta device needs the Debian docker-cli package at /usr/bin/docker; install it before continuing."
    fi
    if [ ! -x /usr/bin/docker-compose ]; then
        die "the standalone Compose binary is missing at /usr/bin/docker-compose. The beta device needs Docker Compose v2 from the Debian docker-compose package; install it before continuing."
    fi
    if ! /usr/bin/docker-compose version >/dev/null 2>&1; then
        die "docker-compose version failed. The beta device needs Docker Compose v2 from the Debian docker-compose package at /usr/bin/docker-compose; install it before continuing."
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

install_channel() {
    # The channel is generated by the beta packer into VERSION. Refuse a value
    # the schema does not allow before first boot ever sees it.
    _ic_channel=$(sed -n 's/^channel:[[:space:]]*//p' "$SCRIPT_DIR/VERSION" | tail -n 1)
    case "$_ic_channel" in
        stable|beta)
            ;;
        *)
            die "the kit VERSION channel is '$_ic_channel'; expected stable or beta"
            ;;
    esac

    log "+ write $INSTALL_CHANNEL_FILE ($_ic_channel)"
    if [ "$DRY_RUN" -eq 1 ]; then
        return 0
    fi
    _ic_tmp=$(mktemp "$INSTALL_CHANNEL_FILE.bittern-install.XXXXXX") ||
        die "could not create a temporary $INSTALL_CHANNEL_FILE"
    printf '%s\n' "$_ic_channel" > "$_ic_tmp"
    chmod 0644 "$_ic_tmp"
    chown root:root "$_ic_tmp"
    if ! mv -f "$_ic_tmp" "$INSTALL_CHANNEL_FILE"; then
        rm -f "$_ic_tmp"
        die "could not install $INSTALL_CHANNEL_FILE"
    fi
    log "channel: first boot will record $_ic_channel unless appliance.yaml already exists"
}

find_visudo() {
    if command -v visudo >/dev/null 2>&1; then
        command -v visudo
    elif [ -x /usr/sbin/visudo ]; then
        printf '%s\n' /usr/sbin/visudo
    elif [ -x /sbin/visudo ]; then
        printf '%s\n' /sbin/visudo
    else
        return 1
    fi
}

install_admin_sudoers() {
    _source="$SCRIPT_DIR/bittern-admin.sudoers"
    [ -f "$_source" ] || die "kit is incomplete: missing bittern-admin.sudoers"
    _visudo=$(find_visudo || true)
    if [ -n "$_visudo" ]; then
        if [ "$DRY_RUN" -eq 1 ]; then
            log "would validate bittern-admin sudoers drop-in with visudo -cf"
        else
            "$_visudo" -cf "$_source" >/dev/null ||
                die "visudo rejected the kit bittern-admin sudoers drop-in"
        fi
    elif [ "$DRY_RUN" -eq 0 ]; then
        warn "visudo is not available; installing the fixed root-owned bittern-admin sudoers drop-in without local validation"
    fi
    install_root_file "$_source" "$ADMIN_SUDOERS_FILE" 0440
    if [ "$DRY_RUN" -eq 0 ]; then
        if [ -n "$_visudo" ]; then
            "$_visudo" -cf "$ADMIN_SUDOERS_FILE" >/dev/null ||
                die "visudo rejected the installed $ADMIN_SUDOERS_FILE"
        fi
        _sudoers_meta=$(stat -c '%a %u %g' -- "$ADMIN_SUDOERS_FILE" 2>/dev/null || true)
        [ "$_sudoers_meta" = "440 0 0" ] ||
            die "$ADMIN_SUDOERS_FILE has mode/owner '$_sudoers_meta'; expected '440 0 0'"
        log "remote access: installed $ADMIN_SUDOERS_FILE (0440 root:root, NOPASSWD sudo for $ADMIN_USER)"
    fi
}

ensure_admin_user() {
    log "remote access: ensuring the $ADMIN_USER account (locked password; SSH keys only)"
    if [ "$DRY_RUN" -eq 1 ]; then
        log "+ systemd-sysusers $ADMIN_SYSUSERS_FILE"
        log "+ systemd-tmpfiles --create $ADMIN_TMPFILES_FILE"
        log "would verify: $ADMIN_USER is not uid 0, shell /bin/bash, home $ADMIN_HOME, member of sudo, password locked"
        log "would verify: $ADMIN_GROUP group exists; $ADMIN_USER can traverse and read /etc/bittern and $ADMIN_SSH_DIR but cannot write them"
        log "would verify: /etc/bittern/secrets.yaml remains 0600 root:root if present"
        return 0
    fi
    command -v systemd-sysusers >/dev/null 2>&1 ||
        die "systemd-sysusers is required to create the $ADMIN_USER account"
    systemd-sysusers "$ADMIN_SYSUSERS_FILE" ||
        die "could not apply $ADMIN_SYSUSERS_FILE"
    _au_passwd=$(getent passwd "$ADMIN_USER" || true)
    [ -n "$_au_passwd" ] ||
        die "the $ADMIN_USER account is missing after systemd-sysusers"
    _au_group=$(getent group "$ADMIN_GROUP" || true)
    [ -n "$_au_group" ] ||
        die "the $ADMIN_GROUP group is missing after systemd-sysusers"
    _au_uid=$(printf '%s\n' "$_au_passwd" | cut -d: -f3)
    _au_home=$(printf '%s\n' "$_au_passwd" | cut -d: -f6)
    _au_shell=$(printf '%s\n' "$_au_passwd" | cut -d: -f7)
    [ "$_au_uid" != 0 ] || die "$ADMIN_USER must not be uid 0"
    [ "$_au_home" = "$ADMIN_HOME" ] ||
        die "$ADMIN_USER home is $_au_home; expected $ADMIN_HOME"
    [ "$_au_shell" = /bin/bash ] ||
        die "$ADMIN_USER shell is $_au_shell; expected /bin/bash"
    _au_primary=$(id -gn "$ADMIN_USER" 2>/dev/null || true)
    [ "$_au_primary" = "$ADMIN_GROUP" ] ||
        die "$ADMIN_USER primary group is $_au_primary; expected $ADMIN_GROUP"
    _au_groups=$(id -nG "$ADMIN_USER" 2>/dev/null || true)
    case " $_au_groups " in
        *" sudo "*)
            ;;
        *)
            die "$ADMIN_USER is not in the sudo group (groups: $_au_groups)"
            ;;
    esac
    _au_shadow=$(getent shadow "$ADMIN_USER" || true)
    [ -n "$_au_shadow" ] ||
        die "the $ADMIN_USER shadow entry is missing; refusing an account without a locked password"
    _au_password=$(printf '%s\n' "$_au_shadow" | cut -d: -f2)
    case "$_au_password" in
        '')
            die "$ADMIN_USER has an empty password field; refusing a passwordless login account"
            ;;
        '!'*|'*')
            ;;
        *)
            die "$ADMIN_USER has a password hash or non-locked shadow field; expected a locked account"
            ;;
    esac
    command -v systemd-tmpfiles >/dev/null 2>&1 ||
        die "systemd-tmpfiles is required to create $ADMIN_HOME"
    systemd-tmpfiles --create "$ADMIN_TMPFILES_FILE" ||
        die "could not apply $ADMIN_TMPFILES_FILE"
    # tmpfiles.d creates or adjusts the directories. Enforce the same
    # non-recursive metadata here so an existing-device kit rerun converges even
    # if an older tmpfiles helper failed to re-group an existing directory.
    # Only the directories change; secrets.yaml and all other files keep their
    # own modes and ownership.
    for _au_dir in /etc/bittern "$ADMIN_SSH_DIR"; do
        [ -d "$_au_dir" ] && [ ! -L "$_au_dir" ] ||
            die "$_au_dir is missing or a symlink after systemd-tmpfiles"
        _au_dir_uid=$(stat -c '%u' -- "$_au_dir" 2>/dev/null) ||
            die "cannot establish the owner of $_au_dir"
        [ "$_au_dir_uid" = 0 ] ||
            die "refusing $_au_dir owned by uid $_au_dir_uid, not root"
        chown root:"$ADMIN_GROUP" "$_au_dir" ||
            die "could not set the $ADMIN_GROUP group on $_au_dir"
        chmod 0750 "$_au_dir" ||
            die "could not set mode 0750 on $_au_dir"
    done
    _au_home_meta=$(stat -c '%U:%G %a' -- "$ADMIN_HOME" 2>/dev/null || true)
    [ "$_au_home_meta" = "$ADMIN_USER:$ADMIN_USER 700" ] ||
        die "$ADMIN_HOME has owner/mode '$_au_home_meta'; expected '$ADMIN_USER:$ADMIN_USER 700'"
    for _au_dir in /etc/bittern "$ADMIN_SSH_DIR"; do
        _au_dir_meta=$(stat -c '%U:%G %a' -- "$_au_dir" 2>/dev/null || true)
        [ "$_au_dir_meta" = "root:$ADMIN_GROUP 750" ] ||
            die "$_au_dir has owner/mode '$_au_dir_meta'; expected 'root:$ADMIN_GROUP 750'"
    done
    _au_secrets=/etc/bittern/secrets.yaml
    if [ -e "$_au_secrets" ] || [ -L "$_au_secrets" ]; then
        [ -f "$_au_secrets" ] && [ ! -L "$_au_secrets" ] ||
            die "$_au_secrets is not a regular file; refusing to expose secrets to $ADMIN_USER"
        _au_secrets_meta=$(stat -c '%a %U:%G' -- "$_au_secrets" 2>/dev/null || true)
        [ "$_au_secrets_meta" = "600 root:root" ] ||
            die "$_au_secrets has mode/owner '$_au_secrets_meta'; expected '600 root:root'"
    fi
    _au_authorized_keys=$ADMIN_SSH_DIR/authorized_keys
    if [ -e "$_au_authorized_keys" ] || [ -L "$_au_authorized_keys" ]; then
        [ -f "$_au_authorized_keys" ] && [ ! -L "$_au_authorized_keys" ] ||
            die "$_au_authorized_keys is not a regular file; refusing unsafe authorized_keys"
        _au_auth_meta=$(stat -c '%a %U:%G' -- "$_au_authorized_keys" 2>/dev/null || true)
        [ "$_au_auth_meta" = "644 root:root" ] ||
            die "$_au_authorized_keys has mode/owner '$_au_auth_meta'; expected '644 root:root'"
    fi
    _au_runuser=$(command -v runuser 2>/dev/null || true)
    if [ -z "$_au_runuser" ] && [ -x /usr/sbin/runuser ]; then
        _au_runuser=/usr/sbin/runuser
    fi
    if [ -z "$_au_runuser" ] && [ -x /sbin/runuser ]; then
        _au_runuser=/sbin/runuser
    fi
    [ -n "$_au_runuser" ] ||
        die "runuser is required to verify $ADMIN_USER can read $ADMIN_SSH_DIR"
    "$_au_runuser" -u "$ADMIN_USER" -- test -x /etc/bittern ||
        die "$ADMIN_USER cannot traverse /etc/bittern; sshd could not read authorized_keys as $ADMIN_USER"
    "$_au_runuser" -u "$ADMIN_USER" -- test -x "$ADMIN_SSH_DIR" ||
        die "$ADMIN_USER cannot traverse $ADMIN_SSH_DIR; sshd could not read authorized_keys as $ADMIN_USER"
    "$_au_runuser" -u "$ADMIN_USER" -- test -r "$ADMIN_SSH_DIR" ||
        die "$ADMIN_USER cannot read $ADMIN_SSH_DIR; sshd could not read authorized_keys as $ADMIN_USER"
    "$_au_runuser" -u "$ADMIN_USER" -- test ! -w /etc/bittern ||
        die "$ADMIN_USER can write /etc/bittern; the directory must remain root-only writable"
    "$_au_runuser" -u "$ADMIN_USER" -- test ! -w "$ADMIN_SSH_DIR" ||
        die "$ADMIN_USER can write $ADMIN_SSH_DIR; the directory must remain root-only writable"
    if [ -f "$_au_authorized_keys" ]; then
        "$_au_runuser" -u "$ADMIN_USER" -- test -r "$_au_authorized_keys" ||
            die "$ADMIN_USER cannot read $_au_authorized_keys; sshd public-key authentication would fail"
        "$_au_runuser" -u "$ADMIN_USER" -- test ! -w "$_au_authorized_keys" ||
            die "$ADMIN_USER can write $_au_authorized_keys; the file must remain root-writable only"
    fi
    if [ -f "$_au_secrets" ]; then
        if "$_au_runuser" -u "$ADMIN_USER" -- test -r "$_au_secrets"; then
            die "$ADMIN_USER can read $_au_secrets; secrets must remain root-only"
        fi
    fi
    log "remote access: $ADMIN_USER account ready (uid $_au_uid, primary group $ADMIN_GROUP, locked password, sudo group, $ADMIN_HOME mode 0700; authorized keys location $ADMIN_SSH_DIR root:$ADMIN_GROUP 0750; $ADMIN_USER can read but not write it; secrets remain root-only)"
}

ensure_ssh_host_keys() {
    log "ssh: ensuring persistent host keys under /etc/ssh"
    if [ "$DRY_RUN" -eq 1 ]; then
        log "+ ssh-keygen -A (creates only missing host keys)"
        log "would verify: host private keys are root-owned mode 0600 and public keys exist"
        return 0
    fi
    [ -d /etc/ssh ] && [ ! -L /etc/ssh ] ||
        die "/etc/ssh is missing or a symlink; cannot ensure SSH host keys"
    command -v ssh-keygen >/dev/null 2>&1 ||
        die "ssh-keygen is required to generate persistent SSH host keys"
    ssh-keygen -A >/dev/null ||
        die "ssh-keygen -A failed to generate SSH host keys"
    _hk_found=0
    for _hk_key in /etc/ssh/ssh_host_*_key; do
        [ -e "$_hk_key" ] || continue
        [ -f "$_hk_key" ] && [ ! -L "$_hk_key" ] ||
            die "$_hk_key is not a regular host key file"
        _hk_uid=$(stat -c '%u' -- "$_hk_key" 2>/dev/null) ||
            die "cannot establish the owner of $_hk_key"
        [ "$_hk_uid" = 0 ] ||
            die "$_hk_key is owned by uid $_hk_uid, not root"
        _hk_mode=$(stat -c '%a' -- "$_hk_key" 2>/dev/null || true)
        if [ "$_hk_mode" != 600 ]; then
            chmod 0600 "$_hk_key" ||
                die "could not set mode 0600 on $_hk_key"
        fi
        [ -f "${_hk_key}.pub" ] ||
            die "missing public host key ${_hk_key}.pub"
        _hk_found=1
    done
    [ "$_hk_found" -eq 1 ] ||
        die "no SSH host key pair exists under /etc/ssh after ssh-keygen -A"
    log "ssh: persistent host keys are present under /etc/ssh and private keys are mode 0600 root-owned"
}

ssh_session_active() {
    # SSH_CONNECTION and SSH_TTY are the usual markers, but Debian's sudo
    # env_reset drops them before install.sh starts. Also check the process
    # ancestry for the product ssh.service or ssh.socket cgroup: stopping
    # those units under this process would cut the session running the
    # installer. An unrelated sshd in another unit, such as a test harness on
    # another port, does not own the product listeners.
    if [ -n "${SSH_CONNECTION:-}" ] || [ -n "${SSH_TTY:-}" ]; then
        return 0
    fi
    _ssa_pid=$$
    _ssa_depth=0
    while [ "$_ssa_pid" -gt 1 ] && [ "$_ssa_depth" -lt 16 ]; do
        if [ -r "/proc/$_ssa_pid/cgroup" ] &&
            grep -Eq '(^|/)(ssh\.service|ssh\.socket|ssh@[^/]*\.service)(/|$)' \
                "/proc/$_ssa_pid/cgroup" 2>/dev/null
        then
            return 0
        fi
        _ssa_stat=
        if [ -r "/proc/$_ssa_pid/stat" ]; then
            _ssa_stat=$(cat "/proc/$_ssa_pid/stat" 2>/dev/null || true)
        fi
        _ssa_stat=${_ssa_stat##*) }
        _ssa_parent=${_ssa_stat#* }
        _ssa_parent=${_ssa_parent%% *}
        case "$_ssa_parent" in
            ''|*[!0-9]*)
                break
                ;;
        esac
        [ "$_ssa_parent" -ne "$_ssa_pid" ] || break
        _ssa_pid=$_ssa_parent
        _ssa_depth=$((_ssa_depth + 1))
    done
    return 1
}

disable_ssh_by_default() {
    # SSH must not be reachable on lan0, cam0 or a tailnet before WireGuard is
    # configured. Disable without masking so the agent can enable the unit when
    # the owner turns on WireGuard remote access.
    #
    # Stopping ssh.service or ssh.socket while the installer runs inside an SSH
    # session cuts that session before install_files and enable_units. In that
    # case disable both for the next boot only, leave the current session and
    # listener up, and warn that a reboot is required to close the listener. A
    # console run keeps stopping and disabling both units and verifying inactive.
    _ds_ssh_session=0
    if ssh_session_active; then
        _ds_ssh_session=1
        warn "ssh: active SSH session detected; disabling ssh.service and ssh.socket for the next boot only so this session survives"
    fi
    log "ssh: leaving SSH disabled by default; the agent enables it only when WireGuard is enabled"
    for _ds_unit in $SSH_UNITS; do
        if [ "$DRY_RUN" -eq 1 ]; then
            if [ "$_ds_ssh_session" -eq 1 ]; then
                log "+ systemctl disable $_ds_unit (next boot only; active SSH session stays up)"
                log "would verify: $_ds_unit is not enabled"
            else
                log "+ systemctl disable --now $_ds_unit"
                log "would verify: $_ds_unit is not enabled and not active"
            fi
            continue
        fi
        if systemctl list-unit-files --no-legend "$_ds_unit" 2>/dev/null | grep -q .; then
            if [ "$_ds_ssh_session" -eq 1 ]; then
                systemctl disable "$_ds_unit" ||
                    die "could not disable $_ds_unit; SSH must not be exposed before WireGuard is configured"
            else
                systemctl disable --now "$_ds_unit" ||
                    die "could not disable $_ds_unit; SSH must not be exposed before WireGuard is configured"
            fi
            _ds_state=$(systemctl is-enabled "$_ds_unit" 2>/dev/null || true)
            case "$_ds_state" in
                enabled|enabled-runtime)
                    die "$_ds_unit is still enabled after install; SSH must not be exposed before WireGuard is configured"
                    ;;
            esac
            if [ "$_ds_ssh_session" -eq 1 ]; then
                log "$_ds_unit: disabled for the next boot; current SSH session and listener stay active until reboot (not masked; the agent enables it only when WireGuard is configured)"
                continue
            fi
            _ds_active=$(systemctl is-active "$_ds_unit" 2>/dev/null || true)
            case "$_ds_active" in
                active|activating|reloading)
                    die "$_ds_unit is still $_ds_active after install; SSH must not be exposed before WireGuard is configured"
                    ;;
            esac
            log "$_ds_unit: disabled and stopped (not masked; the agent enables it only when WireGuard is configured)"
        else
            log "ssh: $_ds_unit is not installed; nothing to disable"
        fi
    done
    if [ "$_ds_ssh_session" -eq 1 ]; then
        warn "ssh: the current SSH session and listener stay active until reboot; reboot after the install to close the SSH listener"
    fi
}

install_root_file() {
    # Install a root-owned configuration file without following a symlink in
    # the target or any existing path component, and refuse a target whose
    # ownership cannot be established. Safe to run twice.
    _source=$1
    _target=$2
    _mode=$3
    [ -f "$_source" ] || die "kit is incomplete: missing $_source"
    _ancestor=${_target%/*}
    [ -n "$_ancestor" ] || _ancestor=/
    while [ "$_ancestor" != / ] && [ -n "$_ancestor" ]; do
        if [ -L "$_ancestor" ]; then
            die "refusing to install $_target: symlink in path at $_ancestor"
        fi
        if [ -e "$_ancestor" ] && [ ! -d "$_ancestor" ]; then
            die "refusing to install $_target: $_ancestor is not a directory"
        fi
        _ancestor=${_ancestor%/*}
        [ -n "$_ancestor" ] || _ancestor=/
    done
    if [ -e "$_target" ] || [ -L "$_target" ]; then
        if [ -L "$_target" ] || [ ! -f "$_target" ]; then
            die "refusing to replace $_target: not a regular file"
        fi
        _target_uid=$(stat -c '%u' -- "$_target" 2>/dev/null) ||
            die "cannot establish the owner of $_target"
        [ "$_target_uid" = 0 ] ||
            die "refusing to replace $_target owned by uid $_target_uid, not root"
    fi
    _dir=${_target%/*}
    [ -n "$_dir" ] || _dir=/
    if [ "$_dir" != / ]; then
        [ ! -L "$_dir" ] || die "refusing symlinked directory $_dir"
        if [ -e "$_dir" ]; then
            [ -d "$_dir" ] || die "refusing $_dir: not a directory"
            _dir_uid=$(stat -c '%u' -- "$_dir" 2>/dev/null) ||
                die "cannot establish the owner of $_dir"
            [ "$_dir_uid" = 0 ] ||
                die "refusing $_dir owned by uid $_dir_uid, not root"
        fi
    fi
    run install -d -o root -g root -m 0755 "$_dir" ||
        die "could not create $_dir"
    run install -o root -g root -m "$_mode" "$_source" "$_target" ||
        die "could not install $_target"
}

install_files() {
    run install -d -o root -g root -m 0755 /usr/libexec/bittern ||
        die "could not create /usr/libexec/bittern"

    # /usr/bin/bittern is the operator CLI launcher, so the CLI baseline lives
    # beside the other launcher targets outside /usr/bin. A never-updated device
    # has no activation pointer and the launcher runs this baseline.
    install_binary "$SCRIPT_DIR/bittern" /usr/libexec/bittern/bittern-baseline
    install_binary "$SCRIPT_DIR/bitternd" /usr/bin/bitternd

    # One launcher binary serves all three entry points: /usr/bin/bittern for
    # the operator CLI, /usr/libexec/bittern/bitternd for the agent, and
    # /usr/libexec/bittern/bittern-update for the update helper. The installed
    # name selects the profile and every profile uses the same resolution path.
    install_binary "$SCRIPT_DIR/bittern-launch" /usr/bin/bittern
    install_binary "$SCRIPT_DIR/bittern-launch" /usr/libexec/bittern/bitternd
    install_binary "$SCRIPT_DIR/bittern-launch" /usr/libexec/bittern/bittern-update

    # The platform provider reads this root-owned file and fails closed without
    # it. Generation 1 is provisional until the image ADR fixes the layout.
    run install -d -o root -g root -m 0755 /usr/lib/bittern ||
        die "could not create /usr/lib/bittern"
    run install -o root -g root -m 0644 \
        "$SCRIPT_DIR/platform.json" /usr/lib/bittern/platform.json ||
        die "could not install /usr/lib/bittern/platform.json"

    run install -o root -g root -m 0644 \
        "$SCRIPT_DIR/bittern-first-boot.service" \
        /etc/systemd/system/bittern-first-boot.service ||
        die "could not install bittern-first-boot.service"
    run install -o root -g root -m 0644 \
        "$SCRIPT_DIR/bittern-image-prewarm.service" \
        /etc/systemd/system/bittern-image-prewarm.service ||
        die "could not install bittern-image-prewarm.service"
    run install -o root -g root -m 0644 \
        "$SCRIPT_DIR/bittern-update.service" \
        /etc/systemd/system/bittern-update.service ||
        die "could not install bittern-update.service"
    run install -o root -g root -m 0644 \
        "$SCRIPT_DIR/bitternd.service" \
        /etc/systemd/system/bitternd.service ||
        die "could not install bitternd.service"
    run install -o root -g root -m 0644 \
        "$SCRIPT_DIR/bittern-kiosk.service" \
        /etc/systemd/system/bittern-kiosk.service ||
        die "could not install bittern-kiosk.service"
    run install -o root -g root -m 0644 \
        "$SCRIPT_DIR/bittern-console-login.service" \
        /etc/systemd/system/bittern-console-login.service ||
        die "could not install bittern-console-login.service"
    run install -o root -g root -m 0644 \
        "$SCRIPT_DIR/bittern-console-login.path" \
        /etc/systemd/system/bittern-console-login.path ||
        die "could not install bittern-console-login.path"
    # On-demand Admin terminal switch unit. It has no [Install] section and is
    # deliberately not in enable_units; bitternd starts it only from the
    # kiosk-only Admin terminal control, so it is never a boot dependency.
    run install -o root -g root -m 0644 \
        "$SCRIPT_DIR/bittern-kiosk-tty2.service" \
        /etc/systemd/system/bittern-kiosk-tty2.service ||
        die "could not install bittern-kiosk-tty2.service"

    install_binary "$SCRIPT_DIR/bittern-kiosk-session.sh" "$KIOSK_SESSION_BIN"
    install_root_file "$SCRIPT_DIR/bittern-kiosk.sysusers.conf" \
        "$KIOSK_SYSUSERS_FILE" 0644
    install_root_file "$SCRIPT_DIR/bittern-kiosk.pam" \
        "$KIOSK_PAM_FILE" 0644
    install_root_file "$SCRIPT_DIR/bittern-kiosk.policy.json" \
        "$KIOSK_POLICY_FILE" 0644
    install_root_file "$SCRIPT_DIR/bittern-admin.sysusers.conf" \
        "$ADMIN_SYSUSERS_FILE" 0644
    install_root_file "$SCRIPT_DIR/bittern-admin.tmpfiles.conf" \
        "$ADMIN_TMPFILES_FILE" 0644

    for _dir in /etc/bittern "$ADMIN_SSH_DIR" /var/lib/bittern; do
        [ ! -L "$_dir" ] || die "refusing symlinked directory $_dir"
        if [ -e "$_dir" ]; then
            [ -d "$_dir" ] || die "refusing $_dir: not a directory"
            _dir_uid=$(stat -c '%u' -- "$_dir" 2>/dev/null) ||
                die "cannot establish the owner of $_dir"
            [ "$_dir_uid" = 0 ] ||
                die "refusing $_dir owned by uid $_dir_uid, not root"
        fi
    done
    # Keep an existing root:bittern-admin directory group on a kit rerun, and
    # use root:root only before the account group exists on a fresh install.
    # ensure_admin_user applies tmpfiles and verifies the final ownership.
    _bittern_config_group=root
    if getent group "$ADMIN_GROUP" >/dev/null 2>&1; then
        _bittern_config_group=$ADMIN_GROUP
    fi
    run install -d -o root -g "$_bittern_config_group" -m 0750 /etc/bittern "$ADMIN_SSH_DIR" ||
        die "could not create /etc/bittern and $ADMIN_SSH_DIR"
    run install -d -o root -g root -m 0750 /var/lib/bittern ||
        die "could not create /var/lib/bittern"

    install_channel

    # The anchor goes into the rotation store, not the image store. The
    # installed helper reads both stores; a kit device has no image store and
    # that is a valid deployment.
    run install -d -o root -g root -m 0755 "$TRUST_ROTATION_DIR" ||
        die "could not create $TRUST_ROTATION_DIR"
    _trust_count=0
    for _trust_key in "$SCRIPT_DIR"/trust/release-keys/*.pub; do
        [ -f "$_trust_key" ] || continue
        run install -o root -g root -m 0644 "$_trust_key" \
            "$TRUST_ROTATION_DIR/$(basename "$_trust_key")" ||
            die "could not install the CI test anchor $(basename "$_trust_key")"
        _trust_count=$((_trust_count + 1))
    done
    [ "$_trust_count" -gt 0 ] ||
        die "kit is incomplete: no trust anchor in $SCRIPT_DIR/trust/release-keys"

    run systemctl daemon-reload || die "systemctl daemon-reload failed"
}

ensure_kiosk_user() {
    log "kiosk: ensuring the unprivileged bittern-kiosk account"
    if [ "$DRY_RUN" -eq 1 ]; then
        log "+ systemd-sysusers $KIOSK_SYSUSERS_FILE"
        log "would verify: bittern-kiosk is not uid 0 and has no login shell"
        return 0
    fi
    command -v systemd-sysusers >/dev/null 2>&1 ||
        die "systemd-sysusers is required to create the bittern-kiosk account"
    systemd-sysusers "$KIOSK_SYSUSERS_FILE" ||
        die "could not apply $KIOSK_SYSUSERS_FILE"
    _ku_passwd=$(getent passwd bittern-kiosk || true)
    [ -n "$_ku_passwd" ] ||
        die "the bittern-kiosk account is missing after systemd-sysusers"
    _ku_uid=$(printf '%s\n' "$_ku_passwd" | cut -d: -f3)
    _ku_shell=$(printf '%s\n' "$_ku_passwd" | cut -d: -f7)
    [ "$_ku_uid" != 0 ] ||
        die "bittern-kiosk must not be uid 0"
    case "$_ku_shell" in
        /usr/sbin/nologin|/sbin/nologin|/bin/false)
            ;;
        *)
            die "bittern-kiosk has login shell $_ku_shell; expected /usr/sbin/nologin"
            ;;
    esac
    _ku_group=$(getent group bittern-kiosk || true)
    [ -n "$_ku_group" ] ||
        die "the bittern-kiosk group is missing after systemd-sysusers"
    log "kiosk: bittern-kiosk account ready (uid $_ku_uid, shell $_ku_shell)"
}

configure_kiosk_console() {
    # getty@tty1 would race the kiosk compositor and getty@tty2 would race the
    # authenticated escape hatch. Disable both for the next boot only, leaving
    # other VTs untouched: the installer may be running from tty1 or tty2, and
    # stopping that getty would end the session before enable_units and the
    # completion notes run. Any getty still active ends at the reboot, when the
    # kiosk and console login units take over those VTs.
    for _kc_unit in getty@tty1.service getty@tty2.service; do
        _kc_state=$(systemctl is-enabled "$_kc_unit" 2>/dev/null || true)
        case "$_kc_state" in
            enabled|enabled-runtime)
                log "+ systemctl disable $_kc_unit (next boot only; the current TTY session stays up until reboot)"
                if [ "$DRY_RUN" -eq 0 ]; then
                    systemctl disable "$_kc_unit" ||
                        die "could not disable $_kc_unit; it would conflict with the kiosk or console login on its TTY"
                fi
                ;;
            *)
                log "console: $_kc_unit is already disabled ($_kc_state)"
                ;;
        esac
        if [ "$DRY_RUN" -eq 1 ]; then
            log "would verify: systemctl is-enabled $_kc_unit is not enabled"
            continue
        fi
        _kc_state=$(systemctl is-enabled "$_kc_unit" 2>/dev/null || true)
        case "$_kc_state" in
            enabled|enabled-runtime)
                die "$_kc_unit is still enabled after installation; it would conflict with the kiosk or console login on its TTY"
                ;;
        esac
        log "console: $_kc_unit is disabled for the next boot; an active getty ends at reboot"
    done
}

print_notes() {
    cat <<'EOF'

BETA PREPARATION KIT WARNING
This kit is an unsigned beta bootstrap for disposable test hardware. It is not
an update payload, not a product image, and does not install unattended
upgrades. It installs only the CI test anchor, never a release anchor. Do not
run it on a machine you cannot reinstall.

RECORDING DRIVE
The installer runs the payload's storage-setup.sh in non-destructive mode
without a terminal. It mounts a drive labelled bittern-media that already
carries ext4, and never formats one. An unlabelled drive is listed but not
chosen without a person, so the install continues and first boot reports
storage unconfigured. To prepare a blank drive or choose an unlabelled one,
run storage-setup.sh, then the command it prints, before the first boot. See
docs/runbooks/gk41-poc.md.

RECORDING SOFTWARE
After the reboot, Bittern downloads the pinned recording software in the
background while you work through setup. The status page reports whether it is
downloading, ready, or failed. If the download has not finished, the apply waits
for it; if no download is running, the apply starts one in a named step.

KIOSK AND CONSOLE ESCAPE
On a machine with a DRM display, bittern-kiosk.service starts cage and
Chromium as the unprivileged bittern-kiosk user on tty1 at
https://127.0.0.1:8443/ui. The service is enabled but skipped when no DRM card
or connected display is present, and no boot, recording, network UI, or update
unit depends on it. The kiosk pages offer an Admin terminal control that
switches the local display to tty2 through the fixed on-demand
bittern-kiosk-tty2.service unit; it is not enabled at boot and takes no
parameters. Ctrl+Alt+F2 also reaches bittern-console-login.service on tty2;
bittern-console-login.path activates it when setup writes auth.json; it runs
'bittern console-login' and requires the appliance administrator password
before opening a root shell. From tty2, press Ctrl+Alt+F1 or run 'chvt 1' to
return to the kiosk. getty@tty1 and getty@tty2 are disabled for the next boot
so neither VT is raced by an unauthenticated login prompt; a getty active now
ends at reboot, when tty1 switches to the kiosk and tty2 to the authenticated
console escape.

REMOTE ACCESS AND SSH
SSH is disabled by default: ssh.service and ssh.socket are disabled and
stopped, not masked. If the installer ran from an active SSH session, they
were disabled for the next boot only and the current session and listener stay
active until reboot; reboot to close the SSH listener. The bittern-admin
account has a locked password, is in the sudo group, and has a root-owned 0440
sudoers drop-in granting NOPASSWD sudo so the owner can run a beta kit over the
opt-in WireGuard SSH tunnel. Only SSH keys managed by the appliance UI can log
in; a configured key is root-equivalent. The agent enables and manages SSH
only when WireGuard remote access is configured. The rendered firewall also
has no SSH accept rule.

TEMPORARY SSH (LEGACY POC)
The legacy lan0 SSH bridge is not enabled by the installer: SSH is disabled
and has no firewall accept rule. If a POC run truly needs it while no console
is attached, enable and start ssh.socket for the session and use a live rule as
a named temporary exception, then remove the rule and reboot to return to the
default. If the installer runs over that session, it disables the units for
the next boot only and warns to reboot to close the listener:

  sudo nft insert rule inet bittern input iifname "lan0" tcp dport 22 accept comment "bittern-poc-ssh"
  sudo nft -a list chain inet bittern input | grep bittern-poc-ssh
  sudo nft delete rule inet bittern input handle <handle>

A separate nft table with an accept rule does not bypass the rendered drop,
because accept is not final across base chains. A reboot removes the live rule.
Do not persist it.

SETUP TOKEN
After the first boot, the console shows a QR for the setup URL with the token in
the URL fragment, the same token in readable groups, and a short one-time code.
Scan the QR with the phone or laptop that will run the wizard. If no local
console is attached, read the same block on the appliance terminal or over the
temporary SSH path:

  sudo bittern setup-token --qr

The token and short code are single use. The short code expires after 10
minutes. Never redirect the token or QR output into a file, log, or support
bundle.

NETWORK AND RESOLVER
Before apt, the installer brings up the management Ethernet link with carrier,
excludes cam0 and known camera MACs, writes a transient DHCP .network under
/run/systemd/network, and waits for an IPv4 address and default route. It seeds
/etc/resolv.conf from the DHCP-provided DNS or the default gateway, verifies
getent hosts deb.debian.org, and stops before apt if that fails. It never
hard-codes a public resolver. Do not configure the NIC or /etc/resolv.conf by
hand.

After the package step the installer makes systemd-resolved own /etc/resolv.conf.
DNS still comes from the lan0 DHCP lease. The /run bootstrap file disappears at
the next reboot, and first boot writes the generated network files under /etc.
EOF
}

parse_args "$@"
check_host
verify_payload

if [ "$DRY_RUN" -eq 1 ]; then
    log "Bittern beta preparation kit installer: dry run on $(uname -m) with $OS_RELEASE"
else
    log "Bittern beta preparation kit installer: $OS_RELEASE on $(uname -m)"
fi

install_packages
disable_ssh_by_default
ensure_ssh_host_keys
prepare_storage
configure_docker
start_docker
configure_resolver
ensure_dnsmasq_include
install_files
ensure_kiosk_user
ensure_admin_user
install_admin_sudoers
configure_kiosk_console
enable_units
disable_sync_wait_units
remove_bootstrap_network

if [ "$DRY_RUN" -eq 1 ]; then
    log "dry run complete: no packages, files, units, or services were changed"
else
    log "install complete: reboot, then scan the setup QR on the local console"
fi
print_notes
