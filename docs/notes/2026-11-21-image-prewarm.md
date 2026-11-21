# Recording software image prewarm

- Date: 2026-11-21
- Scope: first-boot image prewarm, compose pull policy, status image state, apply refusal.
- Ticket: [BIT-013](../plan/implementation-plan.md#bit-013-frigate-image-prewarm-and-offline-image-path)

## What changed

`packaging/install.sh` installs and enables `bittern-image-prewarm.service`. The unit runs
`bittern image prewarm` after `docker.service`, `network-online.target`, and
`bittern-first-boot.service`. It is ordered after first boot but is not a dependency: first boot
never waits for the download, and a failed download is recorded rather than failing first boot. The
command reads the pinned reference and digest from the embedded `defaults/frigate.yaml`, writes
`/var/lib/bittern/image-prewarm.json`, and skips the pull when the image is already present.

The rendered compose sets `pull_policy: missing`, so starting the service uses the local image. The
status contract adds `sections.frigate.image` with `state` (`absent`, `downloading`, `ready`,
`failed`), the pinned `digest`, and `last_error`. Docker's local image database is authoritative for
`ready`; the state file explains a running or failed download. The status page calls it "the
recording software" and keeps the digest in Technical details. A camera apply refuses before the
generation, journal, or live write when the image is not ready and gives the owner the next action
in owner terms.

## Findings recorded

- The unit state file is written once at the start of the download. A process killed by the unit
  timeout would leave `downloading` behind; the status probe reports it as `failed` after the
  30 minute timeout. A heartbeat would be more precise and is not worth another moving part yet.
- The installer and the unit do not carry the tag or digest, but the POC payload still deploys the
  whole `bittern` binary to resolve it. The product image metadata and the payload manifest that
  carry the reference at build time remain open in BIT-013.
- An image that is absent locally and whose registry connection is down reports `absent` or
  `failed` from the recorded prewarm, so the apply refusal names the next action without claiming a
  registry check that did not run.

## Unfinished

- The offline archive path (`docker load`, digest verification, air-gapped acceptance) is not
  implemented.
- The dry-run installer does not print a planned pull, because the installer never pulls; the
  prewarm unit does. BIT-013's acceptance still lists that dry-run line.
- The QEMU assertions were added but did not complete here. `python3 tests/qemu/run.py firstboot`
  was attempted twice: the `guests` and `install` phases passed, then the pre-existing `first-boot`
  fixture failed before the new `image-prewarm` phase because `chrony.service` found a leftover
  chronyd process after the baseline snapshot restore (`Another chronyd may already be running
  (pid=2124)`). The failure is in the harness fixture, not in this change, but it leaves the new
  assertions unexecuted.
- No bare-metal run has measured the prewarm overlap with the wizard or the registry throughput on
  the GK41 network.

## Next step

Clear the leftover chronyd between the baseline restore and the pre-first-boot fixture (or run on a
host where the snapshot restore does not leave the process behind), then run `make qemu-firstboot`.
Confirm the `image-prewarm` phase passes, the post-reboot status reports `frigate.image.state:
ready`, and the camera apply makes no registry request. Then record the hardware timing in the
Level 2 runbook.
