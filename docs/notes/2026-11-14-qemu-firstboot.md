# QEMU first boot, TLS wizard and one camera

- Date: 2026-11-14
- Ticket: M2 first boot to a reachable wizard
- Status: blocked on the renderer's Frigate compose volume. Phases through the wizard apply pass;
  the apply reaches the Frigate health gate and rolls back. The product image is out of scope.
- Command: `python3 tests/qemu/run.py firstboot`
- Log: `build/qemu/logs/firstboot-<timestamp>/summary.json` and `failure-guest.txt` in the same
  directory. `build/qemu/` is gitignored.

## What the scenario does

The harness restores the baseline snapshot, builds `bittern` and `bitternd` with `CGO_ENABLED=0` on
the host, installs them in `/usr/bin`, installs `bittern-first-boot.service` and `bitternd.service`,
and runs `systemctl daemon-reload`. It then takes the QEMU camera link down only while first boot
detects the two NICs, restores it when `appliance.yaml` appears, and lets apply start dnsmasq and
chrony with `cam0` up. A single reboot lets udev and systemd-networkd consume the generated `.link`
and `.network` files.

The harness adds two management-only nftables rules on `lan0`, SSH and 443, through a drop-in on
`nftables.service`. The rendered `/etc/nftables.conf` is asserted not to contain them.

## Results

| Phase | Result |
| --- | --- |
| Baseline restore and readiness | Pass, about 7 s |
| Static host builds, install and unit reload | Pass, about 4 s |
| First boot, marker and rendered tree | Pass, generation 1, NIC roles confirmed, 19 files |
| Reboot and marker skip | Pass, about 14 s |
| Setup token read | Pass, file and secrets mode 0600, token absent from the service journal |
| TLS UI | Pass, `/ui/` redirects to `/ui/setup`; plain HTTP gets an HTTP 400 instead of the UI |
| Wizard setup token and admin password | Pass |
| Network, storage and camera steps | Pass, camera at `10.77.0.20:8554/cam0` |
| Review and apply | Reached apply; rollback on the Frigate health gate |
| Applied assertions and snapshot on the committed branch | Not reached |
| Diagnostic with local renderer edits | Pass, generation 2, Frigate healthy, one camera, snapshot `image/jpeg` 11838 bytes |

The apply checks passed for chrony, dnsmasq, the pinned Frigate image config and nftables. The
Frigate container started and its log reported
`NotADirectoryError: [Errno 20] Not a directory: '/config/config.yaml'`. The renderer compose file
mounts the file `/var/lib/bittern/frigate/config.yml` at `/config`, but the pinned image expects
`/config` to be a directory containing `config.yml`. A temporary local check with the directory mount
then showed the second renderer issue: the mount is read-only, and Frigate must create
`/config/model_cache` and the go2rtc files. With that also relaxed locally, Frigate became healthy and
the loopback 5000 API answered `/api/version`, `/api/stats` and a JPEG snapshot. The committed branch
still has the blocking renderer behaviour.

## Product wiring fixed in this change

| Area | Change |
| --- | --- |
| Chrony check | Debian's AppArmor profile cannot read the staged generation. The check copies the config to `/etc/chrony` for the duration of `chronyd -p` and removes it. |
| Apply health | The health gate keeps `/api/version` on the loopback 5000 API and retries for five minutes. The external 8971 listener returned 400 before an administrator user existed. |
| Apply timeouts | The Frigate config check and unit start get fifteen minutes for the first image pull instead of the old 30 second command timeout. |
| TLS wizard | The UI listener keeps a 20 minute write timeout for the apply response instead of the old 10 seconds. |
| `bittern-first-boot.service` | `/etc` is writable because atomic replacement of `/etc/nftables.conf` creates a temporary file beside it. |
| `bitternd.service` | The daemon runs apply itself, so it grants `/etc` and `/var/lib/bittern`, and keeps `CAP_NET_ADMIN` with `AF_NETLINK` for `nft -c`. |

## Harness-only environment

Debian 13 comments out `conf-dir=/etc/dnsmasq.d/,*.conf` in `/etc/dnsmasq.conf`. The appliance
cloud-init writes the include before first boot so the rendered drop-in is loaded. Product packaging
still needs to own that include; the renderer target stays `/etc/dnsmasq.d/bittern.conf`.

The baseline snapshot is taken before the first-boot scenario. The scenario always restores it first,
so a failed run leaves no state in the next run. It leaves the guests running after a failure for
inspection; `run.py reset` restores the baseline.

## What remains

- Fix the renderer compose volume to mount the Frigate config directory at `/config`, not the
  `config.yml` file, and make that mount writable. This is the blocking product change.
- Decide the product packaging that makes Debian load `/etc/dnsmasq.d/bittern.conf`, or move the
  dnsmasq target with a new ADR-level decision.
- Reconcile the stored Frigate administrator password with the image's user table. The loopback 5000
  snapshot was unauthenticated in this run, but the stored credential is still not applied to Frigate
  as ADR 0010 requires.
- Run the committed scenario again after the renderer fix and record the JPEG content type, bytes and
  the full file assertions without local edits.
- Repeat on the GK41 manual Debian install, including real NIC carrier states, the recording drive,
  Coral and VAAPI.
