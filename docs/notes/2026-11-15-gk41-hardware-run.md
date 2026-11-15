# GK41 hardware run: first boot to one camera

- Date: 2026-11-15
- Status: first hardware run. M2 passed on hardware with the manual bridges below.
- Hardware: Minisforum GK41, Celeron J4125, 7.6 GiB RAM, dual Realtek GbE, UHD 600, USB Coral
  (`1a6e:089a` before initialization, `18d1:9302` after), 1 TB WD Purple on a USB SATA adapter,
  Amcrest IP4M-1026EB camera at `10.77.0.20`.
- Debian: 13 trixie, current package payload from `make poc-payload`.
- Frigate: 0.18.2, pinned to
  `sha256:fd60f99ffd4eb6c42360ed4e14953e270586f239309ab3983e55b2e97ffac09a` in
  [defaults/frigate.yaml](../../defaults/frigate.yaml).
- Related: [GK41 POC runbook](../runbooks/gk41-poc.md),
  [QEMU first boot](2026-11-14-qemu-firstboot.md),
  [compose and docker-cli](2026-11-15-compose-standalone.md),
  [Docker after the firewall](2026-11-15-docker-firewall.md),
  [apply udev activation](2026-11-15-apply-udev-trigger.md),
  [first-boot NIC roles](2026-11-15-firstboot-nic-roles.md),
  [BIT-013](../plan/implementation-plan.md#bit-013-frigate-image-prewarm-and-offline-image-path),
  [BIT-014](../plan/implementation-plan.md#bit-014-long-running-operation-progress),
  [BIT-015](../plan/implementation-plan.md#bit-015-frigate-administrator-password-reconciliation).

## What ran

The payload install, first boot after the recovery bridge, TLS setup wizard, administrator password,
and camera add completed. The status document reported overall `ready` at generation 4 with one
camera, and the loopback API returned a 2688x1520 JPEG snapshot. The Coral appeared in the status
document, and the Frigate log printed `TPU found` after one failed load and a restart. The run
therefore proves M2 on hardware, not only in QEMU.

## Manual bridges

| Bridge | Why | Removed by |
| --- | --- | --- |
| `/etc/docker/daemon.json` with `iptables: false`, `ip-forward: false`, `bridge: none` | Docker otherwise created `docker0` and NAT chains against the appliance firewall. | `docker-firewall` (merged) |
| `systemctl enable nftables` | The installed unit was not enabled, so the rendered table did not survive a reboot. | `apply-unit-restart` (in flight) |
| `systemctl restart dnsmasq chrony` | Both had started on package defaults before first boot wrote the rendered config; the old plain `start:` was a no-op. | `apply-unit-restart` (in flight) |
| Compose `group_add` override with numeric GIDs `44` and `992` | Docker resolves group names inside the Frigate image, which has no `render` group; numeric host GIDs match `/dev/dri`. | `frigate-group-add` (in flight) |
| Manual `.link` and temporary `.network` files | First-boot rollback left `/etc/systemd/network` empty; the generated names and management address had to be restored from the console. | `firstboot-roles` and `apply-udev-trigger` (merged) |
| Manual camera DHCP reservation at `10.77.0.20` | There is no discovery or reservation write yet; the camera needed the fixed address named in the config. | [BIT-008](../plan/implementation-plan.md#bit-008-camera-discovery-and-adoption-on-cam0) (open ticket) |

## Bug ledger

Every failure observed in the run is below. A merged row is on `main`; an in-flight row is on a
branch that is not merged.

| Symptom | Evidence in the run | Owned by | State |
| --- | --- | --- | --- |
| Missing `/usr/bin/docker` (`docker-cli`) | Installer stopped at `docker compose version`; `/usr/bin/docker` was absent. | `compose-cli-fix` (main; [note](2026-11-15-compose-standalone.md)) | merged |
| `docker compose` plugin path | Compose existed only at `/usr/libexec/docker/cli-plugins/docker-compose`; the CLI lookup failed. | standalone `docker-compose` (main; [note](2026-11-15-compose-standalone.md)) | merged |
| First boot wrote no NIC matches, wireless confused the proposal, zero-generation rollback failed health | `health:lan0-link` failed and rollback repeated the probe because no `lan0` existed; `wlp1s0` was in the inventory. | `firstboot-roles` (main; [note](2026-11-15-firstboot-nic-roles.md)) | merged |
| `.link` not activated before health | Health probes ran before udev applied the rendered names; no `lan0` existed at the gate. | `apply-udev-trigger` (main; [note](2026-11-15-apply-udev-trigger.md)) | merged |
| Docker bridge/NAT and missing iptables after the firewall | `systemctl enable --now docker` failed with `failed to create NAT chain DOCKER: iptables not found`. | `docker-firewall` (main; [note](2026-11-15-docker-firewall.md)) | merged |
| Wizard network/storage sample data | Wizard showed sample addresses and storage instead of the live status document. | `ui-real-checks` (main) | merged |
| Installer dry-run dnsmasq | Dry run failed when `/etc/dnsmasq.conf` was absent instead of printing the planned include. | Installer dry-run dnsmasq fix (main) | merged |
| `cam0` carrier down at first boot | `cam0` had carrier 0; the address and health had to survive an idle camera segment. | Carrierless `cam0` fix (main; [QEMU note](2026-11-14-qemu-firstboot.md)) | merged |
| First-boot directory mode | systemd warned about the `/etc/bittern` mode; the units and installer disagreed. | `firstboot-roles` (main, `ConfigurationDirectoryMode=0750`) | merged |
| dnsmasq and chrony not restarted after config write | Installer-started units kept package defaults after first boot wrote the rendered config; DHCP port 67 had no listener. | `apply-unit-restart` (in flight) | in flight |
| `nftables` not enabled at boot | The rendered table did not survive a reboot until `systemctl enable nftables`. | `apply-unit-restart` (in flight; installer enable added after this note was first written) | in flight |
| `group_add` names resolved inside the Frigate image | Compose failed before start because the image has no `render` group; the override used host GIDs 44 and 992. | `frigate-group-add` (in flight) | in flight |
| Apply progress invisible | Review and apply held the browser request with no current step or elapsed time through generation 4. | [BIT-014](../plan/implementation-plan.md#bit-014-long-running-operation-progress) | open ticket |
| Frigate administrator password not reconciled with the image user table | The stored password was never applied to Frigate, so the loopback 8971 support login has no usable credential. | [BIT-015](../plan/implementation-plan.md#bit-015-frigate-administrator-password-reconciliation) | open ticket |
| Stock-name rename not exercised by the QEMU scenario | The GK41 needed the stock-name rename and recovery; QEMU guests start as `lan0` and `cam0` from cloud-init. | [BIT-011 follow-up](../plan/implementation-plan.md#bit-011-follow-ups), not a product bug | open ticket |
| Camera reservation is manual because adoption does not exist | Added the `10.77.0.20` reservation by hand; no discovery or adoption path wrote it. | [BIT-008](../plan/implementation-plan.md#bit-008-camera-discovery-and-adoption-on-cam0) | open ticket |
| SSH on `lan0` is absent | Console used; the temporary nft rule only, removed after setup. | [ADR 0009](../adr/0009-remote-access-via-tailscale.md) support path, temporary rule only | by design |
| Redactor masks the nft table name; networkd logs `Could not set hostname: Access denied` | Apply log redacted `inet bittern`; networkd journal repeated the hostname error. | No ticket (cosmetic) | cosmetic |

M2 passed on hardware. This is the complete list known at the date of the run, not a claim that no
other defect exists.

## What this does not prove

Live view, playback or review ([OQ-23](../open-questions.md)), discovery or adoption
([BIT-008](../plan/implementation-plan.md#bit-008-camera-discovery-and-adoption-on-cam0)), updates or
reset, and the signed image. It also does not yet prove a clean install with no manual steps.

## Next concrete step

Build the next payload with `apply-unit-restart` and `frigate-group-add`, install it on this same
GK41, and repeat a clean Debian install with no manual `.link`, `.network`, nftables, dnsmasq,
chrony, `group_add`, or reservation steps. Confirm nftables is enabled and active after reboot. Then
move to P2 discovery
([BIT-008](../plan/implementation-plan.md#bit-008-camera-discovery-and-adoption-on-cam0)). The next
payload must be verified on this same hardware before any BOM decision is called settled.
