# GK41 clean install

- Date: 2026-11-15
- Status: definition and checklist for the next hardware check, not a product install
- Hardware: Minisforum GK41, Celeron J4125, 8 GB, dual Realtek Gigabit Ethernet, UHD 600,
  USB Coral, 1 TB recording drive, Amcrest IP4M-1026EB camera at `10.77.0.20`
- Payload: `make poc-payload` from the commit under test
- Related: [GK41 POC runbook](gk41-poc.md),
  [GK41 hardware run](../notes/2026-11-15-gk41-hardware-run.md),
  [first-boot NIC roles](../notes/2026-11-15-firstboot-nic-roles.md),
  [Docker after the firewall](../notes/2026-11-15-docker-firewall.md),
  [ADR 0005](../adr/0005-dual-nic-isolated-camera-network.md),
  [ADR 0009](../adr/0009-remote-access-via-tailscale.md),
  [ADR 0014](../adr/0014-dedicated-recording-drive.md),
  [ADR 0016](../adr/0016-bittern-owns-frigate-config.md),
  [ADR 0018](../adr/0018-recording-capacity-pool.md)

This runbook answers one question: what does "clean install" mean, and when is a fresh Debian
install required? It defines two levels. Level 1 is the next check on the existing GK41. Level 2 is
the release gate.

The [GK41 POC runbook](gk41-poc.md) remains the full hardware checklist. This document is the
clean-install definition, the Level 1 removal procedure, and the acceptance checks that decide
whether a run counts.

## What clean install means

A clean install is a run in which the payload creates every Bittern-managed file, unit, container,
firewall table, network file, and service policy from an empty Bittern state. No manual bridge from
an earlier run remains, and no acceptance check is satisfied by a command the operator ran by hand.

Two things are not appliance bridges:

- Setting the Amcrest camera to a static `10.77.0.20` in its own web UI. That is camera setup, not an
  appliance bridge. It is allowed at both levels.
- Preparing the dedicated recording drive before first boot. That is still a manual step today
  because [BIT-012](../plan/implementation-plan.md#bit-012-storage-selection-and-preparation) has
  not landed. It is allowed only because the runbook states it plainly, and it limits the claim in
  the storage section below.

A manual camera DHCP reservation is an appliance bridge. If the camera stays DHCP and the appliance
has to serve a reservation written by hand, the run does not test a clean install. The reservation
writer is the open [BIT-008](../plan/implementation-plan.md#bit-008-camera-discovery-and-adoption-on-cam0)
gap.

## The two levels

| Level | Starting point | What it proves | What it does not prove |
| --- | --- | --- | --- |
| Level 1 | The existing Debian 13 install, with all Bittern state and manual bridges removed | The payload can take a Debian system with no Bittern leftovers to first boot, wizard, camera, and a firewall that survives reboot | That the same payload works on a stock Debian install with no prepared package, image, network, or storage state |
| Level 2 | A fresh Debian 13 install from installer media, then the same payload | The release gate: a stock Debian install plus the payload reaches the same state with no manual appliance bridge | Nothing about the signed mkosi image, updates, or reset, which are later work |

Level 1 can pass while Level 2 still fails. Level 1 inherits Debian packages, an installed Docker
image, a prepared dnsmasq include, and a mounted recording drive from the previous run. Level 2
starts with none of that. The payload must install the package set, write the daemon policy, create
the dnsmasq include from stock Debian, rename stock interfaces, initialize an empty state tree, and
pull the pinned Frigate image cold. A cached image or a leftover package can hide a failure that a
fresh install exposes.

The mkosi image in [ADR 0007](../adr/0007-mkosi-os-image-and-releases.md) will make Level 2 routine
later. The image will carry Debian, the package set, the units, and first boot, so the release gate
becomes flash, boot, and onboard instead of Debian installer plus payload. Until then, Level 2 is a
manual Debian install.

## When a fresh Debian install is required

Use Level 1 when the Debian install is known good and the question is whether the payload now
removes the manual bridges. Use Level 2, with a fresh Debian install, when making the release
decision, after any change to the installer package list or the first-boot network path, or when
Level 1 cannot show an empty baseline because a manual change cannot be identified or removed. A
device that only passes Level 1 is not a release pass.

## Scope limits today

### Storage

The apply transaction does not format, mount, or create mount units for the recording drive. It
renders Frigate `config.yml`, compose, and the Frigate unit, all of which reference
`/var/lib/bittern/media`, but the drive must already be mounted there before the camera apply. First
boot can record a detected non-root disk in `appliance.yaml`, but it does not create the media path,
format a filesystem, write an fstab entry, mount the drive, or assemble a pool. The POC runbook
mounts the drive before first boot so the same path is present for the first-boot marker, the camera
apply, and Frigate.

The single ext4 mount and fstab line are still the POC workaround described in the
[POC runbook](gk41-poc.md#prepare-the-recording-drive). [BIT-012](../plan/implementation-plan.md#bit-012-storage-selection-and-preparation)
owns the product path. Therefore the clean-install claim in this runbook covers the appliance
software path, not storage preparation. A Level 2 run today still needs the documented manual
storage step, and that exception must be recorded with the result. A literal no-manual-steps Level 2
is not achievable until BIT-012 lands.

### Camera

Set the Amcrest to a static `10.77.0.20` in its own UI before the run. Use `10.77.0.1` as its
gateway and NTP server if the UI asks. That is camera setup and does not count against either level.

If the camera stays DHCP, the appliance needs a manual `dhcp-host` reservation for `10.77.0.20`.
That is a manual appliance bridge and the run is not a clean install. Remove any such reservation
during Level 1 cleanup. Do not add one during the run.

### Frigate image

BIT-013 has not landed. The first camera apply can still download the pinned image. Level 1 may use
an image cached by the previous run; Level 2 starts cold unless the same manual pre-pull from the
[POC runbook](gk41-poc.md#prewarm-the-frigate-image) is repeated. A pre-pull is an optimization, not
an appliance bridge, but a cold-pull failure at Level 2 is a Level 2 failure and must be recorded.

### Apply progress and the Frigate support login

BIT-014 has not landed. The review page can hold the browser request for several minutes during a
cold image pull or a slow apply. Wait for the result in the same tab and do not start a second
apply. The terminal, status API, and journal remain the authoritative evidence.

BIT-015 has not landed. The stored Frigate administrator password is not reconciled with the
Frigate user table, so the loopback 8971 support login is not a pass condition for this runbook.
The camera and snapshot checks use the unauthenticated loopback 5000 API and the Bittern status
document.

## Renderer and installer path audit

The cleanup below follows the live destinations in `agent/internal/apply/layout.go` and the files
written by `packaging/install.sh`. Do not substitute remembered filenames from an earlier hardware
run.

| Path | Kind | Level 1 action |
| --- | --- | --- |
| `/etc/systemd/system/bittern-first-boot.service`, `/etc/systemd/system/bitternd.service` | installed by `install.sh` | remove the unit files and their drop-in directories |
| `/etc/systemd/system/bittern-frigate.service` | renderer output `systemd/bittern-frigate.service` | remove |
| `/usr/bin/bittern`, `/usr/bin/bitternd` | installed by `install.sh` | remove |
| `/etc/bittern/` | installer directory, first-boot config, secrets, TLS | remove the whole tree |
| `/var/lib/bittern/` | state root, Frigate config, compose, camera env, generations, marker | unmount the media drive, remove the tree, recreate the media mount point, remount |
| `/etc/docker/daemon.json` | written by `install.sh` | remove; the installer writes it again |
| `/etc/systemd/network/10-lan0.link`, `/etc/systemd/network/10-cam0.link` | renderer `.link` output, named by role | remove both |
| `/etc/systemd/network/10-lan0.network`, `/etc/systemd/network/10-cam0.network` | renderer networkd output | remove both |
| `/etc/nftables.conf` | renderer `nftables/bittern.nft`; overwrites the Debian conffile | remove the rendered file and restore the `nftables` package conffile |
| `/etc/dnsmasq.d/bittern.conf` | renderer `dnsmasq/dnsmasq.conf`; stock `/etc/dnsmasq.conf` is not the render target | remove the drop-in |
| `/etc/dnsmasq.conf` | Debian stock; `install.sh` may append one `conf-dir` block | restore `.bittern-poc.bak`; remove only the installer-created single-line file when no stock file existed |
| `/etc/dnsmasq.conf.bittern-poc.bak` | installer backup of the stock file | restore it over `/etc/dnsmasq.conf` |
| `/etc/chrony/chrony.conf` | renderer `chrony/chrony.conf`; overwrites the Debian conffile | remove the rendered file and restore the `chrony` package conffile |
| `/var/lib/bittern/compose/*override*` | manual override from the hardware run | remove before deleting the state tree |

The renderer names `.link` files `10-<role>.link`. The MAC address is inside `[Match]`, not in the
filename, so the only generated link names are `10-lan0.link` and `10-cam0.link`. A file named by
MAC is not renderer output; inspect it instead of deleting it as if it were generated.

## Level 1: clean the existing Debian install

Keep the console attached. Work through every command in order. If a command fails for a reason
other than an absent unit or file, stop and fix that reason before continuing. `packaging/cleanup.sh`
will replace steps 1 to 9 once it lands; until then these manual commands remain the fallback.

### Preconditions

- The payload is built, copied, and its SHA-256 is recorded.
- The camera is static at `10.77.0.20` in its own UI, or the run is declared not clean.
- The recording drive is already formatted, present in `/etc/fstab`, and mounted at
  `/var/lib/bittern/media`. BIT-012 has not made this automatic.
- No other network manager owns the two appliance NICs. First boot owns `lan0` and `cam0` through
  systemd-networkd.

Confirm the recording mount before deleting anything:

```sh
findmnt -M /var/lib/bittern/media
```

Expected: the target is `/var/lib/bittern/media`. If there is no output, stop. Do not delete a
media directory that is sitting on the OS drive.

### 1. Stop and disable the Bittern units

```sh
sudo systemctl disable --now bittern-frigate.service 2>/dev/null || true
sudo systemctl disable --now bitternd.service 2>/dev/null || true
sudo systemctl disable --now bittern-first-boot.service 2>/dev/null || true
sudo /usr/bin/docker-compose -f /var/lib/bittern/compose/compose.yaml down --remove-orphans 2>/dev/null || true
sudo systemctl stop docker
```

Expected: the Bittern units are disabled and stopped. An absent `bittern-frigate.service` is normal
before the first camera apply. The compose command is best effort because the container may already
be gone.

### 2. Remove the unit files, drop-ins, and binaries

```sh
sudo rm -f /etc/systemd/system/bittern-first-boot.service \
  /etc/systemd/system/bitternd.service \
  /etc/systemd/system/bittern-frigate.service
sudo rm -rf /etc/systemd/system/bittern-first-boot.service.d \
  /etc/systemd/system/bitternd.service.d \
  /etc/systemd/system/bittern-frigate.service.d
sudo rm -f /usr/bin/bittern /usr/bin/bitternd
sudo systemctl daemon-reload
sudo systemctl reset-failed bittern-first-boot.service bitternd.service bittern-frigate.service 2>/dev/null || true
```

Expected: no Bittern unit, drop-in, or binary remains. The drop-in directories are removed even when
they are empty because a leftover drop-in can change a reinstalled unit.

### 3. Remove the compose override before the state tree

Docker Compose auto-loads an override file beside the compose file. The hardware run used one for
the numeric `group_add` fix. The renderer now carries the numeric GIDs, but a leftover override must
still go.

```sh
sudo find /var/lib/bittern/compose -maxdepth 1 -type f \
  \( -name 'compose.override.yaml' -o -name 'compose.override.yml' -o -name 'docker-compose.override.yml' \) \
  -print -delete 2>/dev/null || true
```

Expected: the command prints and deletes any matching override. No override remains.

### 4. Remove the state tree, unmounting the media drive first

This runbook chooses to unmount the media drive first, not to exclude it from the delete. The
recording filesystem and its data stay on the drive. Unmounting detaches them so `rm -rf` cannot
cross the mount, then the mount point is recreated and the drive is mounted again.

```sh
sudo umount /var/lib/bittern/media
findmnt -M /var/lib/bittern/media >/dev/null && echo media-still-mounted || echo media-unmounted
sudo rm -rf /etc/bittern /var/lib/bittern
sudo install -d -o root -g root -m 0755 /var/lib/bittern/media
sudo mount /var/lib/bittern/media
findmnt -M /var/lib/bittern/media
```

Expected: `media-unmounted` before the delete, then the media path is mounted again after the
recreated mount point. The drive's ext4 filesystem and recordings are intact. If `umount` reports
that the target is busy, stop and find the process holding it. Do not use `umount -l` to get past a
busy mount.

This removes `/etc/bittern` and everything under `/var/lib/bittern`, including `appliance.yaml`,
`secrets.yaml`, the TLS certificate, `auth.json`, the setup token, `first-boot.json`, identity,
generations, the apply journal, Frigate config, the camera env file, compose, and logs. Only the
recording drive survives.

If the final `mount` fails, the fstab entry needed by the POC storage workaround is missing. Stop and
restore it before continuing. Do not mount the drive by hand and continue as if the run were clean.

### 5. Remove the Docker daemon policy

```sh
sudo rm -f /etc/docker/daemon.json
sudo rm -f /etc/docker/daemon.json.bittern-poc.*
```

Expected: no Bittern Docker policy remains. Docker is stopped, and `install.sh` writes the policy and
starts Docker later.

### 6. Remove the manual dnsmasq reservation and restore the stock dnsmasq and chrony files

Find any manual camera reservation first. The rendered `bittern.conf` has no `dhcp-host` lines, so a
reservation is a separate file or a hand edit.

```sh
sudo grep -RIn --include='*.conf' -E '^[[:space:]]*dhcp-host=.*10\.77\.0\.20' /etc/dnsmasq.d /etc/dnsmasq.conf 2>/dev/null || true
```

Expected before removal: the command names the manual reservation. Remove the matching drop-in:

```sh
sudo sh -c 'grep -RIl --include="*.conf" -E "^[[:space:]]*dhcp-host=.*10\.77\.0\.20" /etc/dnsmasq.d 2>/dev/null | while read -r f; do printf "%s\n" "$f"; rm -f "$f"; done'
```

If the reservation is a line in `/etc/dnsmasq.conf` rather than a drop-in, remove exactly that line:

```sh
sudo sed -i '/^[[:space:]]*dhcp-host=.*10\.77\.0\.20[[:space:]]*$/d' /etc/dnsmasq.conf
```

The renderer writes DHCP to `/etc/dnsmasq.d/bittern.conf`, not to `/etc/dnsmasq.conf`. The installer
only modifies `/etc/dnsmasq.conf` when Debian does not already load `/etc/dnsmasq.d`: it saves the
original as `/etc/dnsmasq.conf.bittern-poc.bak` and appends one `conf-dir` block, or creates a
minimal file when the package did not provide one. Remove the rendered drop-in and restore the
stock file:

```sh
sudo rm -f /etc/dnsmasq.d/bittern.conf
if [ -e /etc/dnsmasq.conf.bittern-poc.bak ]; then
  sudo mv /etc/dnsmasq.conf.bittern-poc.bak /etc/dnsmasq.conf
elif [ -e /etc/dnsmasq.conf ] &&
     [ "$(sudo grep -c '' /etc/dnsmasq.conf)" = "1" ] &&
     sudo grep -qx 'conf-dir=/etc/dnsmasq.d/,*.conf' /etc/dnsmasq.conf; then
  sudo rm -f /etc/dnsmasq.conf
fi
```

Check that an installer append did not lose its backup. Expected: no output. If this prints
`dnsmasq-append-without-backup`, stop and restore `/etc/dnsmasq.conf` before continuing.

```sh
sudo grep -q '^# Added by Bittern packaging/install.sh' /etc/dnsmasq.conf 2>/dev/null && echo dnsmasq-append-without-backup || true
```

Bittern writes the rendered chrony file directly to `/etc/chrony/chrony.conf`. That is Debian's
stock conffile, not a drop-in, and neither `install.sh` nor apply keeps a backup. Remove the
rendered file and restore the package copy:

```sh
sudo rm -f /etc/chrony/chrony.conf
sudo env DEBIAN_FRONTEND=noninteractive apt-get install --reinstall --yes \
  -o Dpkg::Options::="--force-confmiss" chrony
```

Expected: no manual reservation, no `bittern.conf`, no installer dnsmasq backup or append without a
backup, and `/etc/chrony/chrony.conf` restored from the package. If apt cannot reach a mirror or the
package cache, stop. Do not leave chrony without its stock conffile.

### 7. Remove the rendered nftables file, restore the stock file, and remove the table

Bittern writes the rendered ruleset directly to `/etc/nftables.conf`. That is Debian's stock
conffile, and neither `install.sh` nor apply keeps a backup. Remove the rendered file, restore the
package copy, then remove the live table and the manual enable:

```sh
sudo rm -f /etc/nftables.conf
sudo env DEBIAN_FRONTEND=noninteractive apt-get install --reinstall --yes \
  -o Dpkg::Options::="--force-confmiss" nftables
sudo systemctl disable --now nftables.service 2>/dev/null || true
sudo nft delete table inet bittern 2>/dev/null || true
```

Expected: `/etc/nftables.conf` is the stock package file without `table inet bittern`,
`nftables.service` is not enabled, and `inet bittern` is gone. Deleting the table live removes the
rendered firewall from the running kernel. The rendered file was replaced with the stock file, so a
later nftables start cannot reload the Bittern table.

### 8. Remove the rendered network files

The renderer names `.link` files by role, not by MAC. The MAC address is inside `[Match]`, so the
only generated link names are `10-lan0.link` and `10-cam0.link`. The generated network files are
`10-lan0.network` and `10-cam0.network`. Check for generated files before removing them:

```sh
sudo grep -l 'Generated by Bittern from appliance.yaml; do not edit.' /etc/systemd/network/* 2>/dev/null || true
```

Expected before removal: only those four filenames. If another name appears, stop and inspect it. Do
not delete a file named by MAC or a hand-written recovery file as if it were renderer output.

```sh
sudo rm -f /etc/systemd/network/10-lan0.link /etc/systemd/network/10-cam0.link
sudo rm -f /etc/systemd/network/10-lan0.network /etc/systemd/network/10-cam0.network
```

Expected: no Bittern `.link` or `.network` file remains. Do not hand-create replacements. First boot
will generate them from the detected NIC matches after the payload is installed.

### 9. Confirm the clean baseline

```sh
sudo test ! -e /etc/bittern && echo etc-bittern-removed
sudo test ! -e /var/lib/bittern/first-boot.json && echo marker-removed
sudo test ! -e /etc/docker/daemon.json && echo docker-policy-removed
sudo test ! -e /etc/dnsmasq.d/bittern.conf && echo dnsmasq-render-removed
sudo test ! -e /etc/dnsmasq.conf.bittern-poc.bak && echo dnsmasq-backup-resolved
sudo grep -q '^# Added by Bittern packaging/install.sh' /etc/dnsmasq.conf 2>/dev/null && echo dnsmasq-append-without-backup || true
sudo test ! -e /etc/systemd/network/10-lan0.link && echo lan0-link-removed
sudo test ! -e /etc/systemd/network/10-cam0.link && echo cam0-link-removed
sudo test ! -e /etc/systemd/network/10-lan0.network && echo lan0-network-removed
sudo test ! -e /etc/systemd/network/10-cam0.network && echo cam0-network-removed
if sudo test -e /etc/nftables.conf; then
  echo nftables-stock-present
  if sudo grep -q 'table inet bittern' /etc/nftables.conf; then
    echo nftables-still-rendered
  else
    echo nftables-stock-restored
  fi
else
  echo nftables-stock-missing
fi
if sudo test -e /etc/chrony/chrony.conf; then
  echo chrony-stock-present
  if sudo grep -q 'Generated by Bittern' /etc/chrony/chrony.conf; then
    echo chrony-still-rendered
  else
    echo chrony-stock-restored
  fi
else
  echo chrony-stock-missing
fi
sudo nft list table inet bittern 2>/dev/null && echo table-still-present || echo table-removed
systemctl is-enabled nftables.service 2>/dev/null || true
findmnt -M /var/lib/bittern/media
```

Expected: every `*-removed` line prints, `dnsmasq-backup-resolved`, `nftables-stock-present`,
`nftables-stock-restored`, `chrony-stock-present`, and `chrony-stock-restored` print,
`dnsmasq-append-without-backup` does not print, `table-removed` prints, `nftables.service` prints
`disabled`, `not-found`, or nothing, and the recording drive is the only Bittern-related mount left.
If any check prints `*-still-present` or `*-still-rendered`, stop and restore that item before
installing the payload. If `nftables-stock-missing` or `chrony-stock-missing` prints, stop and
restore the package conffile before continuing.

## Install and verify the payload

Run this section unchanged at Level 1 and Level 2. At Level 2 it follows a fresh Debian install and
the manual recording-drive preparation. At Level 1 it follows the cleanup above.

### Build the payload and verify the copy

On the development machine:

```sh
make poc-payload
sha256sum build/payload/bittern-poc-*.tar.gz
```

On the appliance, compare the SHA-256 with the development machine:

```sh
sha256sum bittern-poc-*.tar.gz
```

Expected: the two hashes match.

### Run the installer

```sh
tar -xzf bittern-poc-*.tar.gz
cd bittern-poc-*/
sudo ./install.sh --dry-run
sudo ./install.sh
```

Expected installer output includes:

```text
verifying bundled SHA256SUMS
installing Debian packages: docker.io docker-cli docker-compose nftables dnsmasq chrony curl ca-certificates
docker: Docker version ...
docker-compose: Docker Compose version ...
install complete: reboot, then read the setup token with sudo bittern setup-token
```

A dry run prints the planned package, Docker, dnsmasq, binary, and unit actions and changes nothing.

Check the installed policy and unit enablement:

```sh
sudo cat /etc/docker/daemon.json
systemctl is-enabled bittern-first-boot.service bitternd.service
stat -c '%a %U:%G %n' /etc/bittern /var/lib/bittern
systemctl is-active docker
test ! -e /sys/class/net/docker0 && echo no-docker0
```

Expected: `/etc/docker/daemon.json` is exactly
`{"iptables": false, "ip-forward": false, "bridge": "none"}`, both Bittern units are `enabled`,
`/etc/bittern` and `/var/lib/bittern` are `750 root:root`, Docker is `active`, and `no-docker0`
prints.

### First boot

Connect the house LAN to one NIC, leave the camera NIC unplugged, plug in the Coral, and reboot:

```sh
sudo reboot
```

After the reboot, first boot overwrites the restored stock `/etc/chrony/chrony.conf` and
`/etc/nftables.conf` with renderer output, and writes `/etc/dnsmasq.d/bittern.conf`. That is
expected. The checks below confirm the rendered state, not the stock files restored during cleanup.

```sh
systemctl status bittern-first-boot.service --no-pager
sudo journalctl -u bittern-first-boot.service -b --no-pager
sudo test -e /var/lib/bittern/first-boot.json && echo first-boot-complete || echo first-boot-incomplete
sudo cat /var/lib/bittern/first-boot.json
```

Expected: first boot is `active (exited)`, the journal has no failed step, `first-boot-complete`
prints, and the marker has `generation: 1`, `nic_roles_confirmed: true`, and
`recording_configured: true` because the media path was mounted.

Check the interfaces and the first generation:

```sh
ip -br link
networkctl status lan0 cam0
ip -br address show lan0 cam0
systemctl is-active nftables dnsmasq chrony systemd-networkd bitternd
sudo grep -q 'Generated by Bittern' /etc/chrony/chrony.conf && echo chrony-rendered
sudo grep -q 'Generated by Bittern' /etc/dnsmasq.d/bittern.conf && echo dnsmasq-rendered
sudo grep -q 'table inet bittern' /etc/nftables.conf && echo nftables-rendered
sudo nft list table inet bittern
```

Expected: `lan0` and `cam0` exist with stock names renamed, `lan0` has a DHCP lease and the default
route, `cam0` has `10.77.0.1/24` and no default route even while its carrier is down, the five units
are `active`, `chrony-rendered`, `dnsmasq-rendered`, and `nftables-rendered` print, and
`inet bittern` exists.

Do not run `systemctl enable nftables` here. The post-reboot check decides whether the payload owns
that or the operator does.

### Setup token, TLS, and administrator password

Read the token on the console. Do not redirect it into a file, a log, or a support bundle.

```sh
sudo bittern setup-token
sudo stat -c '%a %U:%G %n' /var/lib/bittern/setup-token
```

Expected: the command prints one token value and the file is `600 root:root`. Use the placeholder
`<setup-token>` when writing the result.

Get the LAN address and open the wizard:

```sh
ip -4 -br address show lan0
```

Open `https://<lan0-address>/ui/` from the house LAN and accept the self-signed certificate warning.
Compare the browser fingerprint with the console:

```sh
sudo openssl x509 -in /etc/bittern/tls/server.crt -noout -fingerprint -sha256
```

Expected: the fingerprints match. Enter `<setup-token>` once and set `<admin-password>`. Do not write
either value into the run record.

Confirm setup removed both token copies:

```sh
sudo test ! -e /var/lib/bittern/setup-token && echo setup-token-file-removed
sudo grep -q '^setup_token:' /etc/bittern/secrets.yaml && echo setup-token-still-present || echo setup-token-secret-removed
```

Expected: `setup-token-file-removed` and `setup-token-secret-removed`.

### Camera and apply

Connect the camera NIC and confirm the link is up:

```sh
networkctl status cam0
ip -br address show cam0
```

Expected: `cam0` carrier is up and the address is still `10.77.0.1/24`. The camera answers at
`10.77.0.20` because it was set static in its own UI. No appliance reservation exists.

In the wizard, add the camera with the RTSP URL placeholder form
`rtsp://<camera-user>:<camera-password>@10.77.0.20:554/stream1`. Review and apply. Do not pre-pull
the image just to make the check pass at Level 1; at Level 2 a cold pull is part of the gate.

After apply:

```sh
sudo cat /var/lib/bittern/current
sudo curl -fsS http://127.0.0.1:8080/api/status | python3 -c '
import json, sys
d = json.load(sys.stdin)
assert d["state"] == "ready", d["state"]
assert d["sections"]["render"]["generation"] == "2", d["sections"]["render"]
assert d["sections"]["render"]["apply_state"] == "applied", d["sections"]["render"]
assert d["sections"]["frigate"]["state"] == "ok", d["sections"]["frigate"]
assert d["sections"]["storage"]["present"] is True, d["sections"]["storage"]
assert d["sections"]["network"]["state"] == "ok", d["sections"]["network"]
assert "coral_usb" in d["sections"]["hardware"]["accelerators"], d["sections"]["hardware"]
print("status-ready-generation-2")
'
```

Expected: `/var/lib/bittern/current` contains `2`, and the status assertion prints
`status-ready-generation-2`. A higher generation means an extra apply happened and must be explained
in the record. A lower generation means the camera apply did not commit.

Check the Frigate unit, API, Coral, and a JPEG snapshot:

```sh
systemctl is-active bittern-frigate.service
sudo curl -fsS http://127.0.0.1:5000/api/version
for dev in /sys/bus/usb/devices/*; do
  [ -r "$dev/idVendor" ] || continue
  printf '%s:%s %s\n' "$(cat "$dev/idVendor")" "$(cat "$dev/idProduct")" "$dev"
done | grep -E '1a6e:089a|18d1:9302|18d1:9303'
sudo sed -n '/^detectors:/,/^[^ ]/p' /var/lib/bittern/frigate/config.yml
sudo docker logs --tail 200 frigate 2>&1 | grep -E 'TPU found|Coral'
sudo curl -fsS -o /tmp/bittern-snapshot.jpg http://127.0.0.1:5000/api/camera_1/latest.jpg
file /tmp/bittern-snapshot.jpg
```

Expected: the unit is `active`, the API returns the pinned Frigate version, the USB scan shows one
of the Coral IDs, the config has `type: edgetpu` with `device: usb`, the log names `TPU found` or
the Coral, and `file` reports `JPEG image data`. A CPU detector, a missing Coral line, or a non-JPEG
snapshot is a failure, not a partial pass.

### Reboot and no-manual-step checks

Reboot once:

```sh
sudo reboot
```

After the reboot, run every check below. None of them may be preceded by a manual enable, a manual
`nft -f`, a manual `.link`, a manual `.network`, a manual `dhcp-host`, a compose override, or a
manual daemon policy.

```sh
systemctl is-enabled nftables.service
systemctl is-active nftables.service
sudo nft list table inet bittern
systemctl is-enabled bittern-first-boot.service bitternd.service
systemctl is-active bitternd.service
systemctl is-enabled dnsmasq.service chrony.service systemd-networkd.service
systemctl is-active dnsmasq.service chrony.service systemd-networkd.service
sudo test -s /var/lib/bittern/first-boot.json && echo first-boot-marker-present
sudo cat /var/lib/bittern/current
ip -br address show lan0 cam0
sudo curl -fsS http://127.0.0.1:8080/api/status | python3 -c '
import json, sys
d = json.load(sys.stdin)
assert d["state"] == "ready", d["state"]
assert d["sections"]["render"]["generation"] == "2", d["sections"]["render"]
assert d["sections"]["frigate"]["state"] == "ok", d["sections"]["frigate"]
print("status-ready-after-reboot")
'
sudo curl -fsS -o /tmp/bittern-snapshot-after-reboot.jpg http://127.0.0.1:5000/api/camera_1/latest.jpg
file /tmp/bittern-snapshot-after-reboot.jpg
```

Expected:

- `systemctl is-enabled nftables.service` prints `enabled`. This is the release-gate check. The
  2026-11-15 payload enables only `bittern-first-boot.service` and `bitternd.service` in
  `packaging/install.sh`; apply starts nftables but does not enable it. This check is therefore
  expected to fail until the `apply-unit-restart` fix is in the payload. The hardware ledger records
  that fix in flight, and it must land before the gate can pass. If the command prints `disabled` or
  `not-found`, Level 1 fails. Do not work around it with `systemctl enable nftables`.
- `nftables.service` is `active` and `nft list table inet bittern` shows the table. No manual load
  is allowed.
- `bittern-first-boot.service` and `bitternd.service` are `enabled`, and `bitternd` is `active`.
- dnsmasq, chrony, and systemd-networkd are `enabled` and `active`.
- The first-boot marker is present and `current` still contains `2`.
- `lan0` keeps its DHCP address and `cam0` keeps `10.77.0.1/24`.
- The status assertion prints `status-ready-after-reboot`, and the new snapshot is JPEG data.

If any check fails, stop. Do not proceed to Level 2 and do not hide the failure with a manual step.

## Level 2: fresh Debian release gate

Level 2 repeats the same payload and verification on a clean Debian 13 install. The Debian install
is the setup, not part of the Bittern acceptance path.

1. Download Debian 13 (trixie) amd64 and verify its published checksum on the development machine.
2. Boot the installer in UEFI mode with Secure Boot off. Install minimal Debian, no desktop, no
   container stack, and no unattended upgrades. Use UTC, a local administrator with `sudo`, the
   OpenSSH server, and a key. Keep the console usable because the rendered firewall has no SSH
   accept rule ([ADR 0009](../adr/0009-remote-access-via-tailscale.md)).
3. Put the root filesystem on the OS drive, not on the recording drive. Do not configure the two
   appliance NICs in NetworkManager, ifupdown, or a desktop applet.
4. Install no Bittern unit, binary, container, package, daemon policy, firewall table, network file,
   or DHCP reservation. The payload owns all of those.
5. Prepare the recording drive exactly as the POC runbook describes, including the fstab line, and
   mount it at `/var/lib/bittern/media`. This is the known manual exception from BIT-012. Record it
   with the result.
6. Set the camera static at `10.77.0.20` in its own UI. Do not create an appliance reservation.
7. Run the install and verification section above without changes, then run the reboot checks.

Level 2 passes only when every check passes and the only manual steps were the Debian install, the
camera static address, and the documented recording-drive preparation. If the run needs a manual
`systemctl enable`, `.link`, `.network`, nftables load, dnsmasq reservation, compose override, or
Docker policy, it is not a Level 2 pass.

Common ways Level 1 can pass while Level 2 fails:

| Difference | Level 1 | Level 2 |
| --- | --- | --- |
| Package state | Docker, dnsmasq, chrony, and nftables are already installed | `install.sh` must install them from stock Debian |
| Docker image | The pinned Frigate image may be cached | The first apply pulls it cold unless BIT-013 lands |
| dnsmasq include | The previous run may have prepared `/etc/dnsmasq.conf` | The installer must create or append the include |
| Network backend | systemd-networkd and the NIC `.link` handling may already be enabled | A minimal Debian install may use ifupdown or NetworkManager; first boot must still make networkd own the links |
| Interface names | Prior `.link` files were removed but the kernel and udev state are warm | Stock names must survive the first-boot rename |
| Service enablement | Prior enablement can persist | Package defaults and apply must produce the enabled state |
| Firewall | The old table is deleted during cleanup | The payload must create and enable the table from empty state |
| Storage | The existing fstab mount is retained | The mount and fstab line must be recreated manually until BIT-012 |

## Failure handling

If any check fails, stop at that check. Do not apply a manual workaround and then continue as if the
run passed. A workaround turns a clean-install failure into an untested manual bridge.

Collect these files before changing anything:

```sh
sudo journalctl -u bitternd.service -u bittern-first-boot.service -b --no-pager > /tmp/bittern-units.log
sudo cat /var/lib/bittern/journal.json > /tmp/bittern-apply-journal.json 2>/dev/null || true
sudo sh -c 'for f in /var/lib/bittern/generations/*/manifest.json; do printf "== %s ==\n" "$f"; cat "$f"; done' > /tmp/bittern-manifests.log
sudo curl -fsS http://127.0.0.1:8080/api/status > /tmp/bittern-status.json
sudo journalctl -u bittern-frigate.service -b --no-pager > /tmp/bittern-frigate.log
sudo docker logs --tail 500 frigate > /tmp/bittern-frigate-container.log 2>&1 || true
sudo dmesg --ctime | grep -Ei 'usb|reset|sd[a-z]|nvme|error' > /tmp/bittern-dmesg.txt
```

The apply journal is `/var/lib/bittern/journal.json`. The per-generation manifests carry the check
and health results. The status document is already redacted. The Frigate log may contain an operator
typed camera URL, so read it before sharing. Never include `/etc/bittern/secrets.yaml`, the setup
token, the administrator password, or a camera URL with credentials.

Add the new symptom to the Bug ledger in the
[GK41 hardware run](../notes/2026-11-15-gk41-hardware-run.md#bug-ledger) before trying a different
approach. The row needs the symptom, the command that failed, the expected and actual result, an
owner, and a state. An owner is a named fix branch or a BIT ticket, not "investigate later". Do not
close the row until Level 1 and Level 2 both pass.

If Level 1 fails, stop and fix it before running Level 2. A Level 2 run on top of an unresolved
Level 1 failure only moves the same defect to a more expensive setup and loses the comparison.
