# The bench kit reinstall fixes the operator CLI

- Date: 2026-12-05
- Status: verified on the bench box. The kit facts were checked on 2026-12-05 against the published
  `app-beta-00000c` assets.
- Related: [ADR 0042](../adr/0042-declare-an-installer-compatibility-floor.md),
  [the operator CLI runs the active bundle](2026-11-29-operator-cli-runs-the-active-bundle.md),
  [the installer compatibility floor](2026-11-29-installer-compatibility-floor.md),
  [the update helper runs the active bundle](2026-11-28-helper-runs-the-active-bundle.md),
  [reinstall the kit](../runbooks/beta-bench-rollout.md#reinstall-the-kit-over-an-already-updated-box),
  [the preparation kit installer](../../packaging/install.sh),
  [EN-8](../principles.md#en-8-the-operator-cli-resolves-the-same-build-as-the-running-agent).

## Defect

The bench box was a Debian 13 amd64 appliance at generation 11 whose active bundle predated the
launcher fix. `/usr/bin/bittern` was still the old kit baseline, built for schema version 2, so the
operator CLI read a different build from the running agent. `sudo bittern update check` failed
`config.invalid` with `schema_version value must be 2` while `sudo bittern update status` still
reported generation 11 as available.

The CLI therefore described a different configuration schema and a different update state from the
agent. This is the field case the
[operator CLI note](2026-11-29-operator-cli-runs-the-active-bundle.md) and
[EN-8](../principles.md#en-8-the-operator-cli-resolves-the-same-build-as-the-running-agent)
describe: the diagnostic command was reading the kit instead of the active bundle.

## The reinstall

Download the kit and its checksum from release `app-beta-00000c` (generation 12, tag at
`8ae851bbf85ac60270b7e3f6df02238e3f04eeda`). Do not pipe a download into a root shell.

```sh
mkdir -p ~/bittern-bench
cd ~/bittern-bench
curl -fLO https://github.com/jagoda/bittern/releases/download/app-beta-00000c/bittern-beta-kit.tar.gz
curl -fLO https://github.com/jagoda/bittern/releases/download/app-beta-00000c/SHA256SUMS
sha256sum -c SHA256SUMS
tar -xzf bittern-beta-kit.tar.gz
cd bittern-beta-kit
cat VERSION
sudo ./install.sh --dry-run
sudo ./install.sh
sudo reboot
```

`sha256sum -c SHA256SUMS` printed `bittern-beta-kit.tar.gz: OK`. The installer also verifies the
kit's own `SHA256SUMS` before it changes anything. The archive digest was verified against the
published release asset on 2026-12-05.

`cat VERSION` printed:

```text
product: bittern
baseline: true
channel: beta
generation: 0
version: 0.0.0-factory-8ae851bbf85a
source_commit: 8ae851bbf85ac60270b7e3f6df02238e3f04eeda
payload_sha256: 5e03c99d5c258933b7a818784172f6a315f408d0cc2873c7ab9217041be53728
```

There is no `installer_level` line because `78bc0cb` landed four minutes after the tag. The dry run
printed the planned actions and changed nothing. The install completed and the box rebooted.

## What the installer touched

The behavior was checked against `git show app-beta-00000c:packaging/install.sh`.

- It creates `/etc/bittern` and `/var/lib/bittern` if absent, root-owned mode 0750.
- It never overwrites an existing `/etc/bittern/appliance.yaml`. It reads that file only to exclude
  camera MACs from the management link choice.
- It writes `/etc/bittern/install-channel` from the kit `VERSION` channel. First boot consumes that
  file only when it creates a new `appliance.yaml`.
- It installs the CI test anchor into `/etc/bittern/trust/release-keys` and leaves other anchors
  there in place.
- It does not touch `/var/lib/bittern/app/current`, `app/bundles/`, `update/request.json`,
  `update/journal.json`, `update/state.json`, or `update/history/`.

The installer replaces the kit-owned binaries, units, and `/usr/lib/bittern/platform.json` so the
launcher and baseline come from the current kit. It does not install a new application generation;
the update check and update transaction still do that.

## Outcome

After the reboot, `sudo bittern update check` succeeded instead of failing on the schema. The update
to generation 12 (`app-beta-00000c`) installed and committed, and the box reports generation 12
running. `/usr/bin/bittern` is now the launcher and resolves the active bundle's `usr/bin/bittern`.

Nothing was hand-edited. There was no change to `/etc/bittern/appliance.yaml`, the request, the
journal, `app/current`, `state.json`, history, bundles, or trust stores.

## What the run proves

- The `8ae851b` baseline reads schema 3 and runs the launcher.
- `/usr/bin/bittern` resolves the active bundle, so the operator CLI, the agent, and the update
  helper now run the same build.
- The [ADR 0042](../adr/0042-declare-an-installer-compatibility-floor.md) refusal remedy,
  "Reinstall from the current preparation kit, then check for updates again", works end to end on a
  real device.

## Installer-level lag

The generation 12 bundle is tagged before `78bc0cb`, so on the box today `sudo bittern update status`
does not print `installer level: 2`. The `8ae851b` build predates the status field, so it prints no
installer level line at all, and `check.json` has no `updater_level` or `required_updater_min`. The
baseline behaves at level 2, but the running build predates the reporting change.

The visible stamp appears when a bundle built at or after `78bc0cb` is installed. A kit built at or
after that commit also carries `installer_level: 2` in `VERSION`.

## Evidence

| Check | Result |
| --- | --- |
| Kit asset | `bittern-beta-kit.tar.gz` from `app-beta-00000c`, generation 12 |
| Tag | `8ae851bbf85ac60270b7e3f6df02238e3f04eeda` |
| Archive checksum | `bittern-beta-kit.tar.gz: OK`; independently verified against the published asset |
| `VERSION` baseline | `true`, channel `beta`, generation `0` |
| `VERSION` version | `0.0.0-factory-8ae851bbf85a` |
| `VERSION` source commit | `8ae851bbf85ac60270b7e3f6df02238e3f04eeda` |
| `VERSION` payload digest | `5e03c99d5c258933b7a818784172f6a315f408d0cc2873c7ab9217041be53728` |
| `VERSION` installer level | absent |
| Installer | `--dry-run` changed nothing; the real run completed; the box rebooted |
| CLI check | `sudo bittern update check` completed and no longer failed on `config.invalid` |
| Update | generation 12 (`app-beta-00000c`) installed and committed; the box reports generation 12 running |
| Hand edits | none: `appliance.yaml`, the request, journal, `app/current`, `state.json`, history, bundles, and trust stores were unchanged |

## What remains

- The level 2 stamp is not visible until a bundle built at or after `78bc0cb` is installed. Support
  should not read the absent installer level line on the box as a failed reinstall.
- The QEMU update scenario still does not assert that the executable behind `/usr/bin/bittern` is
  the active bundle. That assertion remains open in the operator CLI note.
- No further kit install is needed for CLI and agent parity on this box. Later application updates
  replace the CLI together with the agent.
- The reinstall procedure is now in the
  [beta bench rollout runbook](../runbooks/beta-bench-rollout.md#reinstall-the-kit-over-an-already-updated-box),
  so the next device does not need a one-off sequence.
