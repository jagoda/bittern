# packaging

`bitternd.service` is the status and UI daemon, including the loopback kiosk TLS
listener. `bittern-first-boot.service` is the oneshot that provisions a fresh
install. `bittern-image-prewarm.service` downloads the pinned recording-software
image in the background after first boot has written the network configuration.
`bittern-update.service` is the fixed app bundle update worker.
`bittern-kiosk.service` is the optional tty1 cage and Chromium kiosk session;
it skips without a DRM display and is not a boot dependency.
`bittern-console-login.service` is the authenticated tty2 console escape hatch,
and `bittern-console-login.path` activates it when setup writes
`/var/lib/bittern/auth.json`. The QEMU first-boot harness and the beta
preparation kit installer (`packaging/install.sh`) install all seven units and
enable them.
The installer puts the same launcher binary at `/usr/bin/bittern` for the
operator CLI, `/usr/libexec/bittern/bitternd` for the agent, and
`/usr/libexec/bittern/bittern-update` for the update helper. The CLI baseline
lives at `/usr/libexec/bittern/bittern-baseline`. The product image and app
bundle packaging work in the implementation plan will decide the final installed
paths, users, and service ordering.

The installer also prepares the default-off WireGuard remote-access contract
from ADR 0050. It creates the non-root `bittern-admin` account with `/bin/bash`, a locked
password, `/home/bittern-admin`, and `sudo` group membership through
`/usr/lib/sysusers.d/bittern-admin.conf` and
`/usr/lib/tmpfiles.d/bittern-admin.conf`. It creates the root-owned
`/etc/bittern/ssh` directory for authoritative web-managed authorized keys and
installs the root-owned 0440 `/etc/sudoers.d/bittern-admin` drop-in with the
exact rule `bittern-admin ALL=(ALL:ALL) NOPASSWD: ALL`, validated with
`visudo -cf`. The container ships `wireguard-tools`, `openssh-server`,
`openssh-sftp-server`, and `sudo`; the installer disables `ssh.service` and
`ssh.socket` without masking them, stops both from a console run, leaves them
active for the session and with a reboot warning when run over SSH, and ensures
persistent host keys under `/etc/ssh`. The core agent renderer owns `/etc/ssh/sshd_config.d`, the
WireGuard and SSH service configuration, authorized-key writes, and enabling
SSH only while the tunnel is enabled. The agent units stay independent of the
tunnel and SSH so local kiosk and console recovery still work when `sshd` or
WireGuard fails. A configured `bittern-admin` SSH key is root-equivalent and
the UI/docs must say so.

## First boot

The first-boot unit runs `bittern first-boot` after `local-fs.target` and before
`bitternd.service`. `ConditionPathExists=!/var/lib/bittern/first-boot.json`
makes it skip after a successful run, while a missing marker after a power cut
runs the same idempotent provisioning path again. `StateDirectory=bittern` and
`ConfigurationDirectory=bittern` create the state and config roots. The run
writes the TLS certificate, the Frigate administrator password, and the
authoritative one-time UI setup token into the config root. It writes the
operator convenience copy to `/var/lib/bittern/setup-token` at mode 0600. The
unit sets `BITTERN_CONSOLE=/dev/tty1`; the command then writes the setup QR, the
grouped token and the short code directly to that local console, not to stdout
or the journal. Without a local console it prints the existing instruction and
`sudo bittern setup-token --qr` prints the block on the caller's terminal. Do
not redirect that block into a file, log, or support bundle.

The unit keeps the hardening baseline but must write more than the status
daemon: `ReadWritePaths` grants `/etc` and `/var/lib/bittern`. The whole `/etc`
directory is required because the apply transaction replaces `/etc/nftables.conf`
atomically, which creates a temporary file beside the target. It keeps
`CAP_NET_ADMIN` and `AF_NETLINK` for `nft -c` and the firewall health probe, and
it does not enable `PrivateDevices` because hardware detection needs the physical
device tree. Do not widen these paths or capabilities without changing the apply
transaction and its tests.

## Recording software prewarm

The prewarm unit runs `/usr/bin/bittern image prewarm` through the CLI launcher, so after an update
it uses the active bundle's CLI and otherwise the installed baseline. It runs after
`docker.service`, `network-online.target`, and `bittern-first-boot.service`. It
is ordered after first boot but is not a dependency: first boot never waits for
the download, and a failed download does not fail first boot. The command reads
the pinned reference from the embedded defaults and writes
`/var/lib/bittern/image-prewarm.json` with `downloading`, `ready`, or `failed`.
The status builder treats Docker's local image database as authoritative for
`ready`; the state file explains a download in progress or a failure. The unit
carries no tag or digest, needs only the Docker socket, and keeps the read-only
filesystem baseline with `/var/lib/bittern` writable.

## Kiosk session

`bittern-kiosk.service` runs `packaging/bittern-kiosk-session.sh` as the
unprivileged `bittern-kiosk` account on tty1. A minimal
`/etc/pam.d/bittern-kiosk` session stack registers a logind session for libseat;
no seatd daemon or desktop session is used. The unit skips without a DRM card or
connected display, has restart limits, runs cage with `-s` for VT switching, and
is never a dependency of `bitternd`, Frigate, the network UI or updates. The
wrapper loads the appliance certificate through systemd `LoadCredential=`,
pins only its SPKI hash for `https://127.0.0.1:8443/ui`, and starts Chromium
with its sandbox on and an ephemeral profile under `/run/bittern-kiosk`. The
wrapper accepts the systemd `ReadWritePaths` bind mount at that default runtime
path, still refuses a mountpoint at any overridden runtime path as well as
symlinks and wrong ownership, and logs the start URL before exec.

## Console escape

`bittern-console-login.service` runs `/usr/bin/bittern console-login` as root on
tty2 with no autologin, with both stdout and stderr on tty2. The helper must
authenticate the existing appliance administrator password before starting a
root shell; it must fail closed when no password exists. The service requires
`/var/lib/bittern/auth.json`, and `bittern-console-login.path` watches that
path and starts the service in the same boot when setup creates it. The units
are not a boot dependency and do not block recording, the network UI or
updates.

## Status and UI daemon

`bitternd.service` runs the status API on loopback, the authenticated web UI on
`0.0.0.0:443` and the local kiosk UI on `127.0.0.1:8443`, makes the system
read-only except `/etc` and `/var/lib/bittern`,
keeps `CAP_NET_BIND_SERVICE` for 443, `CAP_NET_ADMIN` plus `AF_NETLINK` for
the apply transaction's `nft -c` check, and `CAP_NET_RAW` only to bind the
ONVIF discovery socket to `cam0`, then applies a system-call filter. The
wizard calls apply in this process, so `/etc` must be writable for the generated
network, firewall, DHCP, chrony and Frigate unit files; `ProtectSystem=strict`
still keeps `/usr`, `/boot` and the rest read-only. The nftables ruleset is the
network boundary for the UI listener; an `IPAddressDeny=any` rule cannot be kept
because it would also block LAN clients. Do not treat this unit as
network-sandboxed: without that directive, the firewall template is the only
layer that limits which LAN clients reach 443. Do not weaken the rest of the
baseline as a shortcut.

Related: [status contract](../../docs/status.md), [architecture](../../docs/architecture.md).
