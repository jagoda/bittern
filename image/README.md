# image

The `image/` component builds `bittern-os`, the reproducible Debian 13 appliance image. It owns the
mkosi build definition, the partition layout, the read-only root and writable state partitions, the
A/B OS slots, first-boot provisioning, and image signing. The image ships product software, not site
settings: device identity and configuration are created at first boot by the agent and the setup
flow.

## Boundaries

In scope:

- mkosi build definition, package manifests, kernel and firmware selection, image assembly
- Partition layout, bootloader, A/B slots, slot selection, and rollback markers
- First-boot provisioning, machine identity, and factory reset hooks
- Reproducible build metadata, signing, and release artifacts

Out of scope:

- Frigate itself and its configuration (agent and templates)
- Device configuration UI (ui)
- Application bundle updates and their transactions (agent)
- Fleet management and per-device config distribution (fleet)

## Package set

[packages.txt](packages.txt) is the provisional package set for the image and the beta preparation
kit. It includes `qrencode`, which renders the first-boot setup QR from standard input, and
`sqlite3`, which the update transaction uses for the Frigate database snapshot. The token is never a
command argument or a file. Keep the list in step with `PACKAGES` in
[packaging/install.sh](../packaging/install.sh) until BIT-032 creates the mkosi manifest.

The package set also carries the opt-in WireGuard remote-access path from
[ADR 0050](../docs/adr/0050-wireguard-remote-access-and-tunnel-only-ssh.md), implemented on
2026-12-19; see the
[implementation note](../docs/notes/2026-12-19-wireguard-remote-access-implementation.md). The
package set carries `wireguard-tools` for `wg`, `openssh-server` for tunnel-only `sshd` and
`ssh-keygen`, `openssh-sftp-server` because
Debian skips it under `--no-install-recommends`, and `sudo` for the validated `bittern-admin`
sudoers drop-in. The beta kit installer creates the non-root `bittern-admin` account with
`/bin/bash`, its `/home/bittern-admin` home mode 0700, a locked password, the `sudo` group, and a
root-owned sudoers drop-in at `/etc/sudoers.d/bittern-admin` (mode 0440, exact rule
`bittern-admin ALL=(ALL:ALL) NOPASSWD: ALL`), and creates the root-owned `/etc/bittern/ssh`
directory mode 0750. The mkosi image build must do the same once implemented. The authoritative
`/etc/bittern/ssh/authorized_keys` file lives outside the account's write access and is managed
only by the agent; no default password or login key is shipped.

The installer and image package set include `openssh-server` without leaving a default OpenSSH
listener: the installer disables `ssh.service` and `ssh.socket` without masking them and stops both
from a console run; from an active SSH session it disables them for the next boot only, leaves the
current session and listener active, and warns to reboot to close the listener. The agent can then
enable and bind `sshd` only on the WireGuard tunnel address when the owner turns on WireGuard and
SSH. The installer generates or preserves persistent host keys under `/etc/ssh` with
private keys mode 0600 and root ownership; `PasswordAuthentication no`,
`KbdInteractiveAuthentication no`, public-key-only access and `AllowUsers bittern-admin` are part
of the core-rendered sshd contract, not an installer default. The agent and core renderer own
`/etc/ssh/sshd_config.d`, the WireGuard and SSH service configuration and the atomic
root-owned authorized-keys write; the image and kit only provide the packages, account, sudoers,
directories, host keys and default-off unit state. The core `sshkeys` package provides helpers to
clear authorized keys and regenerate host keys for factory reset; they are unit-tested but not yet
wired into the BIT-010 reset transaction, so factory reset does not yet run them. Existing devices
need a new beta kit or `bittern-os` image for these OS pieces because an app-only update cannot
deliver packages, the account, sudoers, host keys or base system units.

The provisional set also carries the optional local kiosk session, with no desktop environment or
display manager (ADR 0007): `cage` as the maintained Wayland kiosk compositor, `chromium` and its
separate `chromium-sandbox` setuid fallback, `openssl` for the kiosk wrapper's certificate SPKI pin,
`libpam-systemd` for the logind session that gives libseat DRM and input access, `fonts-dejavu-core`,
and the Mesa, libva and Intel media VA-API userspace needed for local video playback. The kiosk and
console-login units, kiosk launcher, sysusers entry, minimal PAM session stack and Chromium policy
live under [packaging](../packaging/) and [agent/packaging](../agent/packaging/) until the mkosi
manifest copies them into the image.
`bittern-kiosk.service` skips without a DRM display and is not a boot dependency. The image build
must also disable `getty@tty1.service` and `getty@tty2.service` and apply the sysusers entry, as
`packaging/install.sh` does (the installer disables them for the next boot without stopping an
active getty), so the kiosk and authenticated console login own those VTs.

Status: the mkosi image build is not implemented yet; the beta preparation kit installs this package
set, the kiosk and console-login units, and the default-off WireGuard/OpenSSH prerequisites
(`bittern-admin`, sudoers, `/etc/bittern/ssh`, host keys, and disabled `ssh.service`/`ssh.socket`).
The WireGuard, tunnel-only SSH and installer prerequisites landed on 2026-12-19; QEMU and HIL
verification remain open under
[OQ-72](../docs/open-questions.md#register).

Related: [architecture](../docs/architecture.md), [ADR 0007](../docs/adr/README.md).
