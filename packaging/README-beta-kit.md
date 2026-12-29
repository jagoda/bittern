# Bittern beta preparation kit

This kit is not an update payload. It is unsigned, must be verified with the published SHA-256
before running, and installs only the CI test anchor.

Baseline version `@BASELINE_VERSION@`, generation 0, source commit
`@PAYLOAD_COMMIT@`.

This kit installs the factory baseline, not a published application bundle. The
baseline version uses the `0.0.0-factory-` prefix and generation 0, so it never
equals a bundle built from the same commit. The status API reports it with
`baseline: true`; a published bundle reports `baseline: false`.

This archive prepares a disposable Debian 13 amd64 test machine for the beta channel. It installs
the Bittern CLI baseline, the status and UI daemon, the fixed launcher for the operator CLI, agent,
and update helper, the units, the provisional platform metadata, and the CI test trust anchor. It is
a bootstrap for a bench device, not a product image and not a signed application bundle. A signed
bundle is installed later through the update path.

## Contents

| File | Purpose |
| --- | --- |
| `bittern` | Operator CLI baseline: `detect`, `render`, `first-boot`, `setup-token --qr`, `console-login`, `kiosk-terminal`, `image`, `update`; installed at `/usr/libexec/bittern/bittern-baseline` |
| `bitternd` | Status API and TLS wizard daemon baseline |
| `bittern-launch` | Fixed launcher installed at `/usr/bin/bittern` for the operator CLI, `/usr/libexec/bittern/bitternd` for the agent, and `/usr/libexec/bittern/bittern-update` for the update helper; execs the active bundle binary or the installed baseline |
| `platform.json` | Provisional image platform metadata installed at `/usr/lib/bittern/platform.json` with generation 1 |
| `bittern-first-boot.service` | Oneshot provisioning unit |
| `bittern-image-prewarm.service` | Background prewarm of the pinned recording-software image |
| `bittern-update.service` | Fixed app bundle update worker; reads the 0600 request record and exits |
| `bitternd.service` | Status and UI daemon unit, including the loopback kiosk listener |
| `bittern-kiosk.service` | Optional tty1 kiosk session unit; skipped without a DRM display |
| `bittern-console-login.service` | Authenticated tty2 console escape service |
| `bittern-console-login.path` | Activates the console escape service when setup writes `auth.json` |
| `bittern-kiosk-tty2.service` | On-demand root oneshot that switches the local display to tty2 for the kiosk Admin terminal control; not enabled at boot |
| `bittern-kiosk-session.sh` | Kiosk launcher: cert SPKI pin, display check, cage and Chromium flags |
| `bittern-kiosk.sysusers.conf` | Unprivileged `bittern-kiosk` account definition |
| `bittern-kiosk.pam` | Minimal logind session PAM stack for the kiosk user |
| `bittern-kiosk.policy.json` | Chromium kiosk policy for downloads, printing, sign-in and developer tools |
| `bittern-admin.sysusers.conf` | Locked-password `bittern-admin` account with `/bin/bash`, `/home/bittern-admin`, its dedicated `bittern-admin` group and `sudo` group membership |
| `bittern-admin.tmpfiles.conf` | `bittern-admin` home and `0750 root:bittern-admin` `/etc/bittern` and `/etc/bittern/ssh` authorized-keys directories |
| `bittern-admin.sudoers` | Fixed `bittern-admin ALL=(ALL:ALL) NOPASSWD: ALL` drop-in validated with `visudo -cf` |
| `install.sh` | Checksum-verified beta kit installer |
| `cleanup.sh` | Idempotent test-device cleanup, not the product reset |
| `storage-setup.sh` | Idempotent recording-drive setup, list and interactive choice |
| `templates/` | Renderer inputs carried for inspection and the later installer path |
| `trust/release-keys/@KEY_ID@.pub` | CI test anchor installed into `/etc/bittern/trust/release-keys` |
| `VERSION` | Generated version stamp: `baseline: true`, `channel`, generation 0, the baseline version, the installer level this baseline reports, the source commit, and the payload digest |
| `SHA256SUMS` | Checksums for every file above and this README; the published checksum file beside the tarball names the tarball |

The kit contains no manifest and no signature. It never carries a release anchor. The update helper
uses the test anchor only for bench bundles signed by the CI test key.

The units in this table are the fixed kit baseline. A signed app bundle may also declare a bounded
`bittern-bundle-*` service or timer in `usr/lib/bittern/subsystems.json`; the update transaction
installs, enables, or disables that unit and rolls it back with the rest of the transaction. The
manifest stays version 1, so a helper that predates declarations still installs the bundle and
ignores the document. A helper or launcher unit fix therefore ships as an app update, not as a new
kit.

## Prepare

Download `bittern-beta-kit.tar.gz` and `SHA256SUMS` from the same published release. Do not pipe a
download into an interpreter or a root shell.

```sh
sha256sum -c SHA256SUMS
tar -xzf bittern-beta-kit.tar.gz
cd bittern-beta-kit
```

The checksum file downloaded beside the tarball names the kit archive. Compare its digest with the
release page if the download crossed an untrusted network. The kit is unsigned, so the published
checksum and release immutability are the integrity check. After extraction, the kit's own
`SHA256SUMS` covers its members and `install.sh` checks it before changing anything.

## Install

```sh
sudo ./install.sh
sudo reboot
```

Before apt runs, `install.sh` bootstraps the install session's network. It finds the physical
Ethernet link with carrier, excludes `cam0` and any camera MAC named in a generated `10-cam0.link`
or `/etc/bittern/appliance.yaml`, and brings the candidate links up. If the management link has no
IPv4 address or default route, it writes a transient DHCP `.network` under `/run/systemd/network`,
uses `networkd`/`networkctl` (with `dhclient` as the fallback), and waits up to 60 seconds for an
address and default route. It then seeds `/etc/resolv.conf` from the DHCP-provided DNS or the
default gateway and verifies `getent hosts deb.debian.org`. If no management link, DHCP lease, or
local resolver can be obtained, it stops before apt with a clear message. It never writes a public
resolver. A dry run prints the planned bootstrap actions and changes nothing.

`install.sh` installs `docker.io`, `docker-cli`, `docker-compose`, `nftables`, `dnsmasq`, `chrony`,
`tzdata`, `curl`, `ca-certificates`, `openssl`, `systemd-resolved`, `qrencode`, `sqlite3`, `cage`,
`chromium`, `chromium-sandbox`, `libpam-systemd`, `fonts-dejavu-core`, `libgl1-mesa-dri`, `libva2`,
`libva-drm2`, `intel-media-va-driver`, `wireguard-tools`, `openssh-server`,
`openssh-sftp-server`, and `sudo` with `--no-install-recommends`. `openssl` is explicit
because the kiosk wrapper computes the certificate SPKI pin with it. Debian 13 splits the
Docker CLI (`/usr/bin/docker`) into `docker-cli`, which `docker.io` only recommends, so
`docker-cli` is listed explicitly. `chromium-sandbox` is listed explicitly because Debian ships the
setuid sandbox fallback separately and skips it with `--no-install-recommends`; `libpam-systemd`
supplies the logind PAM module and seat provider for libseat. `wireguard-tools` provides `wg` for
the opt-in tunnel, `openssh-server` provides tunnel-only `sshd` and `ssh-keygen`, and
`openssh-sftp-server` is explicit because `--no-install-recommends` skips the SFTP server even
though beta kit transfer over SFTP needs it. `sudo` provides `visudo` and the `sudo` group for the
`bittern-admin` drop-in. The installer checks `/usr/bin/docker`, `/usr/bin/docker-compose`,
`qrencode`, `sqlite3`, `cage`, `/usr/bin/chromium`, the setuid `chrome-sandbox` helper,
`pam_systemd.so`, the Intel VA-API driver, `openssl`, `wg`, `/usr/sbin/sshd`,
`/usr/lib/openssh/sftp-server`, `sudo` and `ssh-keygen` after the package step. The update database
backup fails closed without `sqlite3`.

The installer enables every boot unit it installs in one verified step after the packages and unit
files are in place: `docker.service`, `nftables.service`, `systemd-networkd.service`,
`systemd-resolved.service`, `dnsmasq.service`, `chrony.service`,
`bittern-first-boot.service`, `bittern-image-prewarm.service`, `bittern-update.service`,
`bitternd.service`, `bittern-kiosk.service`, `bittern-console-login.service`, and
`bittern-console-login.path`. It also installs the fixed on-demand
`bittern-kiosk-tty2.service` unit, which has no `[Install]` section and is deliberately not
enabled; bitternd starts it only from the kiosk Admin terminal control. The installer clears
failed state, enables each boot unit, checks
`systemctl is-enabled`, and stops with a clear error naming the
reboot consequence. It does not rely on the Debian package postinst for dnsmasq or chrony. The
rendered `bittern-frigate.service` does not exist until the first camera apply, so apply owns its
enablement and verifies it before starting the stack. The installer also disables `getty@tty1.service`
and `getty@tty2.service` for the next boot without stopping an active getty, so a run started from
tty1 or tty2 still reaches `enable_units` and the completion notes. Any getty active on those VTs
ends at the reboot, when the kiosk and authenticated console escape take over.

## Remote access account and default-off SSH

The installer prepares the opt-in WireGuard remote-access path from
[ADR 0050](../docs/adr/0050-wireguard-remote-access-and-tunnel-only-ssh.md), implemented on
2026-12-19; see the
[implementation note](../docs/notes/2026-12-19-wireguard-remote-access-implementation.md). It
prepares the path without turning it on. It applies `bittern-admin.sysusers.conf` through
`systemd-sysusers` and
`bittern-admin.tmpfiles.conf` through `systemd-tmpfiles`, creating the non-root `bittern-admin`
account with `/bin/bash`, its `/home/bittern-admin` home mode 0700, its dedicated
`bittern-admin` group, `sudo` group membership and a locked password. It creates `/etc/bittern`
and `/etc/bittern/ssh` as `0750 root:bittern-admin` for the authoritative `authorized_keys` file,
so `sshd` can read the root-owned 0644 file after switching to `bittern-admin` while the account
cannot write the directories; root-only files such as `/etc/bittern/secrets.yaml` keep mode 0600
root:root. The core agent owns that file and the
`/etc/ssh/sshd_config.d` drop-in that binds `sshd` only to the tunnel address with
`PasswordAuthentication no`, `KbdInteractiveAuthentication no`, public-key-only auth, no root
login, no forwarding and `AllowUsers bittern-admin`. Authorized keys are managed only from the
authenticated web console, live root-owned outside `bittern-admin`'s write access, are updated
atomically, and record fingerprint-only audit entries under the state root. The installer creates
no key and no password.

The installer installs `bittern-admin.sudoers` as a root-owned `/etc/sudoers.d/bittern-admin` drop-in
mode 0440 containing the exact rule `bittern-admin ALL=(ALL:ALL) NOPASSWD: ALL`, and validates it
with `visudo -cf` when available. That makes possession of an authorized SSH key root-equivalent:
any key holder can run any command as root, including the beta kit installer. The web UI and this
documentation must state that tradeoff; treat a configured key as the appliance administrator
credential and remove it when it is no longer trusted.

SSH is disabled by default. After package installation the installer disables `ssh.socket` and
`ssh.service`, never masks them, and never enables them. When it runs from a local console it uses
`systemctl disable --now`, stops both units, and verifies both are neither enabled nor active. When
it detects an active SSH session it disables both units for the next boot only, leaves the current
session and listener active, and prints a warning to reboot to close the SSH listener. Detection
checks `SSH_CONNECTION` and `SSH_TTY` and also walks the process ancestry for the product
`ssh.service` or `ssh.socket` cgroup, because Debian's `sudo` `env_reset` drops the SSH variables
before the script starts; an unrelated sshd in another unit, such as the QEMU harness sshd on port
2222, is not treated as the product listener. SSH host keys are generated with `ssh-keygen -A` if the
package postinst did not create them, persist under `/etc/ssh`, and are verified root-owned mode
0600 for the private keys. The agent enables and starts `ssh.service` only when the owner enables
WireGuard remote access and the tunnel interface exists; otherwise no OpenSSH listener runs on
`lan0`, `cam0`, a tailnet or `0.0.0.0`. Reboot and local console recovery remain independent of SSH
and the tunnel. No QEMU or HIL run has verified the tunnel handshake, route isolation, listener
boundary or kit transfer over SFTP yet; [OQ-72](../docs/open-questions.md#register) tracks that
work.

These packages, the OS account, sudoers, host keys and base system units are an installer kit or
OS image change, not an app bundle change. Existing devices need a new beta kit or `bittern-os`
image under [ADR 0036](../docs/adr/0036-update-bundles-deliver-subsystem-changes.md) and ADR 0050;
an app-only update cannot deliver them. The factory-reset host-key regeneration and authorized-key
clearing helpers exist in the core agent but are not wired to the BIT-010 reset transaction yet.

## Kiosk and console escape

`bittern-kiosk.service` runs cage and Chromium as the unprivileged `bittern-kiosk` account on tty1,
with no login shell and a locked password created from `/usr/lib/sysusers.d/bittern-kiosk.conf`. It
uses a minimal `/etc/pam.d/bittern-kiosk` stack (`pam_permit` at the account stage and
`pam_systemd.so` at the session stage) to allow the locked no-login account and register a logind
session on tty1; libseat uses that logind session for DRM and input access, so no seatd
daemon is installed. The browser points at `https://127.0.0.1:8443/ui`, the loopback kiosk listener
started by `bitternd` with `--kiosk-listen 127.0.0.1:8443`. The session launcher pins only the
appliance certificate's SHA-256 SPKI hash from `/etc/bittern/tls/server.crt` (passed through systemd
`LoadCredential=`) with `--ignore-certificate-errors-spki-list`; it does not use the blanket ignore
flag, does not disable Chromium's sandbox, and keeps the LAN and tailnet TLS validation unchanged.
The profile, cache, config and data directories are unique per run under the systemd-managed,
ephemeral `/run/bittern-kiosk` runtime directory and are cleared when the unit stops. The launcher
accepts the systemd `ReadWritePaths` bind mount only at that default runtime path, refuses a
mountpoint at any overridden runtime path, still rejects symlinks and wrong ownership, and logs
`starting cage and Chromium on <url>` before exec. The unit skips when no DRM card or connected
display is present, has restart limits, and is not a dependency of `bitternd`, Frigate, the network
UI or updates.

`bittern-console-login.service` runs as root on tty2 with no autologin and starts
`/usr/bin/bittern console-login`. The helper contract is: authenticate the existing appliance
administrator password on the service TTY, and only then start an interactive root shell on that
TTY; it should re-prompt in-process after a wrong password, and without a configured password it
must refuse, with no default credential or passwordless shell. The unit requires
`/var/lib/bittern/auth.json` so it stays inactive until setup writes the password record, and
`bittern-console-login.path` (`PathExists=/var/lib/bittern/auth.json`) activates it in the same boot
when that record appears. This is the local recovery path when the kiosk is wedged; cage runs with
`-s` so VT switching is available, and the kiosk service pins explicit XKB defaults
(`evdev`/`pc105`/`us`) so the pc105 keymap maps Ctrl+Alt+F1..F12 to `XF86_Switch_VT_*`. Both stdout
and stderr go to tty2 so prompts and errors are visible on the escape hatch. When the prototype
keyboard or XKB setup does not deliver that hardware shortcut, the kiosk pages also render an
**Admin terminal** control once the administrator password exists. Its kiosk-only, CSRF-protected
POST endpoint starts the fixed root oneshot `bittern-kiosk-tty2.service`, which runs
`/usr/bin/bittern kiosk-terminal` with no arguments and activates tty2 through the `VT_ACTIVATE`
ioctl on `/dev/tty0` outside bitternd's `PrivateDevices` sandbox. It cannot choose another VT or run
arbitrary commands and is not a boot dependency. From tty2, press Ctrl+Alt+F1 or run `chvt 1` to
return to the kiosk. Switching between tty1 and tty2 with the logind/libseat session and the
on-screen control still needs QEMU or HIL verification.

The installer also installs the same fixed launcher binary at three entry points, all mode 0755 and
root-owned: `/usr/bin/bittern` for the operator CLI, `/usr/libexec/bittern/bitternd` for the agent,
and `/usr/libexec/bittern/bittern-update` for the update helper. The actual CLI baseline is installed
at `/usr/libexec/bittern/bittern-baseline`, because `/usr/bin/bittern` is the launcher.

The operator CLI and the update helper use the same profile. Both read
`/var/lib/bittern/app/current`, exec `usr/bin/bittern` from the active bundle, and fall back to the
installed `/usr/libexec/bittern/bittern-baseline` when no bundle is active or the pointer cannot be
read. `bitternd.service` starts the agent profile, which execs `usr/bin/bitternd` and falls back to
`/usr/bin/bitternd`. A present but malformed pointer, a bundle binary that is not a regular
root-owned executable, or a path that escapes the bundle tree is refused instead of executed. On a
device that has never updated, the missing pointer selects the baseline, so the CLI and units behave
as before.

`platform.json` is installed as `/usr/lib/bittern/platform.json`, mode 0644 and root-owned, with
`schema_version` 1 and `generation` 1. Generation 1 is provisional until the image ADR fixes the
image layout; the update provider still fails closed when the file is missing or not root-owned.

The prewarm unit runs after Docker and the network are up and after first boot has written the
network configuration. It downloads the pinned image from the embedded defaults in the background,
overlapping with the setup wizard. A failed download does not fail first boot: the status page
reports it, and the apply prepares the image in a named step before any live write.

The installer writes `/etc/docker/daemon.json` with `iptables` disabled, `ip-forward` disabled, and
the default bridge set to `none`. Frigate uses host networking and the Frigate config check uses
`--network none`. If a different `daemon.json` already exists, the installer reports it and stops
instead of overwriting it.

`install.sh` also installs the kiosk files, applies the kiosk and `bittern-admin` sysusers entries,
installs the sudoers drop-in, and disables default SSH before enablement. Its dry run prints the
package, network, Docker, resolver, dnsmasq, kiosk and admin user, sudoers, SSH disablement, host
key, tty disablement, binary, file, and unit actions and changes nothing.

`install.sh` also runs `storage-setup.sh` in its non-destructive mode after the package step, with
stdin from `/dev/null` so it never prompts. A drive labelled `bittern-media` that already carries
ext4 is mounted at `/var/lib/bittern/media`, its fstab line is repaired if needed, and the end state
is verified. A blank, unlabelled, or ambiguous drive is never formatted by the installer. The
install continues with a clear warning when no recording drive is mounted, because the appliance can
install and boot without recordings and the wizard reports storage.

## Test trust anchor

`install.sh` copies `trust/release-keys/@KEY_ID@.pub` to
`/etc/bittern/trust/release-keys/@KEY_ID@.pub` with mode 0644. The rotation directory is created
mode 0755 and root-owned. The kit does not create or write `/usr/lib/bittern/trust/release-keys`;
that image store belongs to the product image. The release loader reads both stores, trusts the
union, and accepts a missing store when the other one has at least one key. A duplicate key id with
the same bytes is one key, and a duplicate with different bytes is rejected.

That key is the public half of the CI-only test key, and its key id is the lowercase SHA-256 of the
file. It signs bench bundles only. It is never the release key and must never be installed as a
release anchor. A production release is signed offline under ADR 0029 and is not trusted by a device
that carries only this anchor.

## Install-time channel

`install.sh` reads the generated `channel` line from `VERSION`, validates it against the schema
values `stable` and `beta`, and writes it as a one-line root-owned file at
`/etc/bittern/install-channel`, mode 0644. First boot consumes that file only when it creates a new
`appliance.yaml`. If the file is absent, first boot writes the schema default `stable`. An existing
`appliance.yaml` is never overwritten, so a channel the operator later sets in the configuration
survives a reinstall. The file is install-time input, not an `appliance.yaml` field.

## Before first boot

- Run `storage-setup.sh` if the installer did not mount a recording drive. A drive labelled
  `bittern-media` that already carries ext4 is mounted without formatting; a blank or unlabelled
  drive needs the list and the exact `--format` or `--device` command the script prints. The mount
  must be present before first boot, or first boot leaves storage unconfigured. BIT-012 replaces
  this POC path with wizard storage selection and rendered pool mount units.
- Plug in the USB Coral before first boot so detection records it.
- Connect the house LAN to one NIC and leave the camera NIC unplugged until the first boot has
  proposed the roles.
- Keep a local console attached. The rendered firewall has no SSH accept rule, and the installer
  disables `ssh.service` and `ssh.socket`; a console run also stops them, while a run started from
  an active SSH session leaves that session and listener active until the reboot, which closes the
  listener. Configure opt-in WireGuard remote access from the web UI before relying on tunnel SSH.

After first boot, the local console shows a QR for
`https://<lan0-address>/ui/setup#token=<token>`, the grouped setup token, and a short one-time code.
Scan the QR with the phone or laptop that will run the wizard. If no local console is attached, run
`sudo bittern setup-token --qr` on the appliance terminal or over the temporary SSH path. Never
redirect that output into a file, log, or support bundle.

## Cleanup

`cleanup.sh` is a test and development tool, not the product factory reset. It removes the Bittern
units and binaries, including the apply-rendered `bittern-wireguard.service`, generated live
config, the `bittern-admin` account, its home, sysusers and tmpfiles entries and sudoers drop-in,
Bittern-generated sshd drop-ins under `/etc/ssh/sshd_config.d` (`00-bittern-remote-access.conf`),
the Bittern `ssh.service.d/bittern-remote-access.conf` drop-in, `/etc/bittern` (including
`/etc/bittern/ssh/authorized_keys`), state except the media recordings, the Bittern firewall table,
and the Frigate container. It stops and disables `ssh.service` and `ssh.socket` without masking
them, and leaves the Debian SSH host keys and unrelated sshd or `ssh.service.d` drop-ins for
manual review. It restores the Debian stock chrony and nftables
conffiles before it removes any dnsmasq file. By default it keeps the live generated `.link` and
`.network` files. Run it without arguments for a plan, then with `--yes` to execute. Docker images
and media recordings stay unless `--purge-images` or the guarded `--purge-media` is used.

The full checklist is `docs/runbooks/gk41-poc.md` in the Bittern repository. The Level 1 cleanup
procedure is in `docs/runbooks/gk41-clean-install.md`.
