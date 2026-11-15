# GK41 hardware run: first boot to one camera

- Date: 2026-11-15
- Status: first hardware run. M2 passes on the GK41 with the manual bridges below.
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
  [BIT-014](../plan/implementation-plan.md#bit-014-long-running-operation-progress).

## What ran

The payload install, first boot after the recovery bridge, TLS setup wizard, administrator password,
and camera add completed. The status document reported overall `ready` at generation 4 with one
camera, and the loopback API returned a 2688x1520 JPEG snapshot. The Coral appeared in the status
document, and the Frigate log printed `TPU found` after one failed load and a restart. The run
therefore proves M2 on hardware, not only in QEMU.

## Manual bridges

| Bridge | Why |
| --- | --- |
| `/etc/docker/daemon.json` with `iptables: false`, `ip-forward: false`, `bridge: none` | Docker otherwise created `docker0` and NAT chains against the appliance firewall. |
| `systemctl enable nftables` | The installed unit was not enabled, so the rendered table did not survive a reboot. |
| `systemctl restart dnsmasq chrony` | Both had started on package defaults before first boot wrote the rendered config; the old plain `start:` was a no-op. |
| Compose `group_add` override with numeric GIDs `44` and `992` | Docker resolves group names inside the Frigate image, which has no `render` group; numeric host GIDs match `/dev/dri`. |
| Manual `.link` and temporary `.network` files | First-boot rollback left `/etc/systemd/network` empty; the generated names and management address had to be restored from the console. |
| Manual camera DHCP reservation at `10.77.0.20` | There is no discovery or reservation write yet; the camera needed the fixed address named in the config. |

## Failures and owners

| Failure | Owner |
| --- | --- |
| Missing `/usr/bin/docker` (`docker-cli`) | [Compose and docker-cli fix](2026-11-15-compose-standalone.md): install `docker-cli` explicitly. |
| Missing `docker-compose` plugin path | Same fix: start Compose through `/usr/bin/docker-compose`. |
| First-boot `.link` activation | [Apply udev activation](2026-11-15-apply-udev-trigger.md): reload, trigger, wait before the health gate. |
| Zero-generation rollback | [First-boot NIC roles](2026-11-15-firstboot-nic-roles.md): skip interface probes when rolling back to generation zero. |
| nftables service not enabled | `apply-unit-restart` starts or restarts it; persistent enable still needs an installer or image step. |
| dnsmasq and chrony not restarted after config write | `apply-unit-restart`: restart active units, start inactive ones, then probe DHCP and chrony. |
| Docker bridge and NAT against the appliance firewall | [Docker after the firewall](2026-11-15-docker-firewall.md): daemon policy with no bridge or iptables. |
| `group_add` names resolved inside the Frigate image | `frigate-group-add`: numeric `video` 44 and `render` 992 GIDs. |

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
