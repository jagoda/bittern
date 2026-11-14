# QEMU harness: environment, design and first KVM run

- Date: 2026-11-14
- Ticket: BIT-004, with the BIT-005 fixture bundle
- Status: harness written and statically checked; guest never booted in this container

## Environment facts

Measured or confirmed in this pi-agent container before writing the harness:

| Fact | Consequence |
| --- | --- |
| `/dev/kvm` is absent, and the device cgroup refuses the device with `EPERM`. | QEMU can only use TCG here. A TCG boot is not a useful measurement for the release gate, so it was not run. |
| There is no Docker daemon and no Docker CLI. | The Frigate config check, image pull, compose start, and authenticated smoke test cannot run here. They are written but unexecuted. |
| There is no `/dev/net/tun`. | The camera segment cannot use TAP or a Linux bridge. It must stay in userspace. |
| The host has 14 vCPU, 62 GB RAM, and roughly 640 GB free under the workspace. | Two 4 vCPU guests plus a 20 GB overlay fit comfortably. The camera and appliance each boot once. |

No boot time, snapshot restore time, or Frigate start time is claimed for this container. The runner's
budgets are limits to test on a KVM host, not measurements.

## Design consequences

- **Userspace camera segment.** The appliance and camera guests share `cam0` through QEMU's Unix
  datagram network backend (`-netdev dgram`). There is no host interface, route, bridge, or TAP on
  `10.77.0.0/24`, and the host needs no network privileges. The camera is a second Debian cloud guest
  running a MediaMTX RTSP server fed by an `ffmpeg` test pattern, so it has a real IP stack on the
  segment.
- **Two guests, one cold boot each.** The appliance gets `lan0` on QEMU user networking and `cam0` on
  the datagram segment. The camera gets `mgmt0` on user networking for package installation and a
  loopback-only host test forward, plus `cam0` on the same datagram segment. Both are snapshotted after
  cloud-init, Docker, and the camera service are ready.
- **Snapshot reset.** The qcow2 overlays hold a `baseline` VM snapshot. The first run pays the full
  cold boot; each test then uses QMP `loadvm baseline` instead of rebooting. The runner reports the
  cold boot and restore times separately.
- **Accelerator detection.** The runner uses KVM only if it can open `/dev/kvm` and `KVM_GET_API_VERSION`
  succeeds. Otherwise it prints the reason and falls back to `-accel tcg,thread=multi`. A host with
  neither accelerator fails before QEMU starts.
- **No host port exposure.** All user-net forwards bind `127.0.0.1`. The camera's RTSP test forward is
  loopback-only as well. The harness does not publish Frigate or camera ports on the host LAN.
- **Large artifacts stay out of git.** The Debian image is cached under `build/qemu/cache/`, and all
  overlays, seeds, keys, sockets, serial logs, and results live under `build/qemu/`. The base image is
  pinned by URL, sha256, and the published sha512 in `tests/qemu/config.json`.

## What was actually run here

- The Debian 13 genericcloud image was fetched once to compute and cross-check the pinned checksums.
  Its sha256 is `e2d95cfb631bf38e30017c32653c2536b8d95447d4083040faffd147942ab9e9`; its sha512 matches
  the published `SHA512SUMS` for build `20261111-2659`.
- The Python runner compiles. The cloud-init and compose YAML parse as YAML. Shell scripts pass `sh -n`.
- The firewall fixture was submitted to `nft -c -f` with nftables 1.0.6, but the check could not run:
  netlink cache initialization returns `Operation not permitted` even through `sudo`, and `unshare`
  is denied. The static bundle check validates the required rules, but the nftables syntax checker
  remains unrun. The rules were not applied to a guest.
- The RTSP fixture command was exercised on the host with MediaMTX 1.21.3 and ffmpeg 5.1, then
  probed with ffprobe. Direct `ffmpeg -f rtsp -rtsp_flags listen` was also tried and does not work,
  because `rtsp_flags listen` is a demuxer option. MediaMTX is fetched by the camera guest at the
  pinned URL and sha256 in `tests/qemu/config.json`; it is not committed. This checks the fixture
  syntax, not the guest network path.
- `make check` covers links, style, the static harness checks, and the BIT-005 bundle manifest check.

## What remains unverified

- No QEMU process was started. Cloud-init convergence, MAC-based interface naming, Docker installation,
  snapshot creation, and snapshot restore have never run.
- The KVM and TCG budgets in `tests/qemu/config.json` are unmeasured. The KVM budget is the gate; the TCG
  budget only prevents an accidental infinite wait.
- The Frigate digest was resolved through the OCI registry API with curl, not pulled by Docker. The
  config check, compose health, authenticated snapshot, and firewall port checks have not run.
- The fixture nftables rules have not been loaded in the guest, and `nft -c` could not initialize
  netlink in this container. Their syntax is unverified beyond the static shape check.

## First run on a KVM container

1. Confirm the recreated container has a usable KVM device:

   ```sh
   test -r /dev/kvm && test -w /dev/kvm
   python3 - <<'PY'
   import fcntl, os
   fd = os.open("/dev/kvm", os.O_RDWR)
   print("KVM_GET_API_VERSION", fcntl.ioctl(fd, 0xAE00, 0))
   os.close(fd)
   PY
   ```

2. Install the host-side harness tools if the image does not already have them:

   ```sh
   sudo apt-get install qemu-system-x86 qemu-utils cloud-image-utils openssh-client
   ```

3. Prepare and run the harness. The first command fetches the pinned image and creates the overlays.
   The second boots both guests once, saves the baseline, and runs the tests with snapshot restores:

   ```sh
   python3 tests/qemu/run.py prepare
   make qemu-test
   ```

   `make qemu-test` is intentionally outside `make check`; it is slow and needs a booted guest.

4. Read `build/qemu/logs/test-results-*.json` and the serial logs. Record the actual cold boot and
   snapshot restore times in this note and, if they differ, adjust the KVM budget with evidence. Do not
   raise a budget merely to make a run pass.

5. Exercise BIT-005 on the same booted guest. Copy `tests/fixtures/frigate/` into the appliance guest,
   then run its config check and smoke script with the QEMU-safe compose file:

   ```sh
   tar -C tests/fixtures -cf - frigate \
     | ssh -i build/qemu/ssh/id_ed25519 -p 2222 bittern@127.0.0.1 \
         'rm -rf /tmp/frigate && tar -C /tmp -xf -'
   ssh -i build/qemu/ssh/id_ed25519 -p 2222 bittern@127.0.0.1 \
     'cd /tmp/frigate && ./smoke.sh'
   ```

   After Frigate is healthy, run the firewall probe from the host:

   ```sh
   python3 tests/qemu/run.py firewall
   ```

6. If a step fails, leave this note and the ticket open with the failing command, the log path, and the
   first error line. Do not replace an unrun check with a claim.

## If KVM is still unavailable

The runner falls back to TCG, but a TCG run is an explicit slow path, not a release measurement. Start
it only when the wall-clock cost is acceptable, and record the chosen accelerator at the top of the
run results. If neither KVM nor TCG can start, stop and report the exact accelerator error.
