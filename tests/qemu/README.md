# QEMU two-NIC harness

This directory contains the BIT-004 development harness. It boots two Debian cloud guests on a host
without hardware: an appliance guest with two virtio NICs and a camera guest that serves a synthetic
RTSP stream. The camera segment is a userspace datagram socket between the two QEMU processes, so the
harness needs no TAP device, bridge, root network setup, or Docker socket on the host.

Status: implemented and statically checked, **not executed in this container**. The container has no
`/dev/kvm`, and a TCG boot was deliberately skipped. The first execution belongs on a KVM-enabled
container. See [the harness note](../../docs/notes/2026-11-14-qemu-harness.md) for the exact procedure.

## Topology

```text
host
  |-- QEMU appliance: lan0 user networking, SSH and service forwards on 127.0.0.1
  |       cam0: 10.77.0.1/24
  |-- QEMU camera: mgmt0 user networking, SSH and RTSP forward on 127.0.0.1
  |       cam0: 10.77.0.20/24
  |
  `-- cam0 is a Unix datagram segment between the two QEMU processes only.
      The host has no interface or route on 10.77.0.0/24.
```

The appliance has one DHCP NIC (`lan0`) with the default route and one static NIC (`cam0`) with no
gateway. The camera guest has a management NIC for package installation and a host-side test forward,
plus the isolated `cam0` NIC. The RTSP fixture binds on the camera's `cam0` address and on its
management NIC; the host-side test forward is bound to `127.0.0.1` only.

## Requirements

Host packages:

```sh
sudo apt-get install qemu-system-x86 qemu-utils cloud-image-utils openssh-client
```

The camera guest installs `ffmpeg` with cloud-init. The appliance guest installs `docker.io`,
`docker-compose-v2`, `nftables`, and `curl`. Those installs happen inside the guests on first boot and
need outbound access through QEMU user networking. The host does not need Docker.

## Usage

```sh
python3 tests/qemu/run.py prepare   # fetch and verify the image, build overlays and seeds
python3 tests/qemu/run.py boot      # cold boot once, then savevm baseline
python3 tests/qemu/run.py test      # loadvm baseline before each test
python3 tests/qemu/run.py reset     # loadvm baseline manually
python3 tests/qemu/run.py console   # print recent appliance serial output
python3 tests/qemu/run.py status
python3 tests/qemu/run.py stop
```

`prepare --force` recreates the overlays and snapshots. `prepare --refresh-image` fetches the image
again. The Debian image is cached under `build/qemu/cache/`; all overlays, seeds, sockets, serial logs,
and test results live under `build/qemu/`, which is gitignored. Never commit a disk image.

The image URL and sha256 are pinned in [config.json](config.json). The published SHA512 is checked as a
second, independent value. The cached image is lazily fetched on first `prepare`.

## Accelerator selection

The runner opens `/dev/kvm` and issues `KVM_GET_API_VERSION`. If that succeeds, it uses `-accel kvm` and
`-cpu host`. Otherwise it prints the reason and uses `-accel tcg,thread=multi` with `-cpu max`. If QEMU
has neither accelerator, the runner fails with one line naming the reason. It never silently degrades.

The time budgets are in [config.json](config.json):

| Budget | KVM | TCG |
| --- | --- | --- |
| Cold boot, including Docker and camera install | 180 s | 1800 s |
| Snapshot restore and guest readiness | 30 s | 180 s |
| Full test suite | 600 s | 3600 s |

The KVM budget is the real gate. None of these budgets has been measured in this container, because
the guest was not booted here. The first KVM run records the actual values in `build/qemu/logs/` and
the run report. If the KVM budget is exceeded, treat it as a harness failure rather than raising the
budget without evidence.

## Snapshot reset

The first cold boot is the expensive step. After both guests are ready, the runner issues `savevm
baseline` through QMP to each qcow2 overlay. Every test starts with `loadvm baseline` on both guests,
so package installation and camera startup happen once. `run.py reset` does the same restore manually.
The appliance's serial console is written to `build/qemu/logs/appliance-serial.log`; QEMU's own output
is in `build/qemu/logs/*-qemu.log`.

## Tests

| Test | Assertion |
| --- | --- |
| `addresses` | `cam0` has `10.77.0.1/24`, `lan0` gets DHCP and the default route, and IPv6 is off on `cam0`. |
| `camera-reachable` | RTSP `OPTIONS` succeeds from the appliance to `10.77.0.20:8554` and from the host through the camera guest's loopback-bound forward. |
| `cam0-isolated` | The host cannot open a TCP connection to the appliance's `cam0` address. |
| `snapshot-reset` | A file created after the snapshot disappears after `loadvm`, and the network state is ready again. |

`run.py firewall` is the BIT-005 companion. It applies
`tests/fixtures/frigate/nftables/frigate-fixture.nft` in the appliance guest, adds the harness-only SSH
rule, and probes the forwarded `8971`, `5000`, `1984`, and `8554` ports from the host. It requires
Frigate to be running in the guest.

## Cloud-init and first boot

The templates in `cloud-init/` are rendered into `build/qemu/seeds/` with a generated ephemeral SSH
key. The key is never committed. Cloud-init sets interface names by MAC address, assigns the two
addresses, installs Docker in the appliance, installs `ffmpeg` in the camera, and starts the RTSP
fixture as a systemd service.

The camera fixture is deliberately synthetic. Direct `ffmpeg -f rtsp -rtsp_flags listen` was checked
on 2026-11-14 and does not work: `rtsp_flags listen` belongs to the RTSP demuxer, not the muxer. The
fixture therefore runs the pinned MediaMTX RTSP server and publishes a test pattern into it:

```sh
ffmpeg -f lavfi -i testsrc=size=640x360:rate=10 -c:v libx264 \
  -preset ultrafast -tune zerolatency -pix_fmt yuv420p -g 20 \
  -f rtsp -rtsp_transport tcp rtsp://127.0.0.1:8554/cam0
```

MediaMTX 1.21.3 (MIT) is fetched by the camera guest from the pinned release URL and verified against
sha256 `0a2ea7eba96023631efa1bea7804823a9145b043b6646a8a05798d4ac24ed635` before use. It is not committed
or shipped. It is not a camera compatibility test; it exercises the network path, the RTSP listener,
and snapshot reset without a vendor appliance.

## What is not tested here

- The harness has never booted. Cloud-init convergence, interface naming, the ffmpeg service, and
  QMP snapshot restore are unverified until the first KVM run.
- The Frigate config check and smoke test need Docker and the pinned image. They are documented in
  `tests/fixtures/frigate/` but were not run in this container.
- The firewall fixture was not accepted by `nft -c` here: the container cannot initialize the netlink
  cache, even with `sudo` (no `CAP_NET_ADMIN`, and `unshare` is denied). Only its required shape is
  checked. It was not applied to a booted guest.

Related: [tests README](../README.md), [QEMU harness note](../../docs/notes/2026-11-14-qemu-harness.md),
[ADR 0012](../../docs/adr/0012-testing-and-release-gates.md).
