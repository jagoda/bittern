# The operator CLI runs the active bundle

- Date: 2026-11-29
- Status: landed.
- Related: [ADR 0040](../adr/0040-update-starts-from-the-active-bundle.md),
  [the update helper runs the active bundle](2026-11-28-helper-runs-the-active-bundle.md),
  [the update starts from the active bundle](2026-11-28-update-start-from-the-active-bundle.md),
  [the launcher](../../agent/internal/launcher/launcher.go),
  [the preparation kit installer](../../packaging/install.sh),
  [EN-8](../principles.md#en-8-the-operator-cli-resolves-the-same-build-as-the-running-agent).

## Defect

A real device that had updated to generation 11 ran the agent from the active bundle but ran the
operator CLI from the kit baseline. `sudo bittern update status` reported generation 11 as available,
while `sudo bittern update check` failed with `config.invalid` because the live `appliance.yaml` is
schema version 3 and the baseline was built for schema version 2.

`/usr/bin/bittern` was the kit baseline. `bitternd.service` already started the fixed launcher and
ran `/var/lib/bittern/app/bundles/11/files/usr/bin/bitternd`; the update helper already ran the
active bundle's `usr/bin/bittern`. The CLI was the third entry point and the only one still pinned
to the kit. The CLI could therefore disagree with the running agent about the configuration schema,
the update state, and every other behavior that changed in a bundle. A diagnostic command that
describes a different build makes the appliance's own evidence lie, even when the underlying agent
is healthy.

## What changed

`/usr/bin/bittern` is now the same fixed launcher as the agent and helper. The installer puts the
actual baseline at `/usr/libexec/bittern/bittern-baseline`, then installs one launcher binary under
three fixed names:

| Entry point | Installed name | Profile | Bundle path | Baseline |
| --- | --- | --- | --- | --- |
| Operator CLI | `/usr/bin/bittern` | CLI | `usr/bin/bittern` | `/usr/libexec/bittern/bittern-baseline` |
| Update helper | `/usr/libexec/bittern/bittern-update` | helper | `usr/bin/bittern` | `/usr/libexec/bittern/bittern-baseline` |
| Agent | `/usr/libexec/bittern/bitternd` | agent | `usr/bin/bitternd` | `/usr/bin/bitternd` |

All three call `launcher.RunInstalled`, which selects the profile with `launcher.ConfigForName` and
then calls the one `launcher.Resolve` function. The CLI and helper share `HelperConfig`; the agent
uses `DefaultConfig`. The update start and recovery paths call
`launcher.Resolve(launcher.HelperConfig())` directly, so they use the same helper profile as the CLI
without another resolution path. There is one pointer, one state root, one owner check, one path
check, and one set of fallback rules.

The kit contents did not gain a new member. The same `bittern` file is now installed as the baseline,
and the same `bittern-launch` file is installed at all three entry points. A device that has never
updated has no activation pointer, so the launcher runs the baseline and behaves as it did before.

This does not change [ADR 0040](../adr/0040-update-starts-from-the-active-bundle.md)'s decision: the
helper still runs the active verified bundle. Only its fallback baseline path moved from
`/usr/bin/bittern` to `/usr/libexec/bittern/bittern-baseline`, because `/usr/bin/bittern` is now the
launcher for the same bundle binary.

## Fallback and refusal rules

| Pointer or binary state | Result |
| --- | --- |
| No pointer, empty pointer, generation `0`, or an unreadable pointer | Run the profile's installed baseline |
| Pointer path is relative, unclean, outside the state root, or the bundle path escapes the files tree | Refuse the pointer |
| Pointer content is not a canonical positive generation | Refuse the pointer |
| Bundle binary is missing, a symlink, not a regular file, not executable, or not root-owned | Refuse the bundle binary |
| Baseline is missing, a symlink, not a regular file, not executable, or not root-owned | Refuse the baseline |

A refusal is not a fallback. Once an activation pointer exists, an invalid bundle must fail visibly
instead of silently running the kit code under a bundle generation's name.

## Tests

| Test | What it asserts |
| --- | --- |
| `TestOperatorCLIEntryPointRunsTheActiveBundle` | `/usr/bin/bittern` resolves the active bundle's `usr/bin/bittern` |
| `TestOperatorCLIEntryPointFallsBackToTheBaselineWithoutAPointer` | The CLI runs `/usr/libexec/bittern/bittern-baseline` with no pointer |
| `TestOperatorCLIEntryPointRefusesAnEscapingPointer` | An unclean pointer path is refused |
| `TestOperatorCLIEntryPointRefusesANonRegularBundleBinary` | A directory at the bundle CLI path is refused |
| `TestOperatorCLIEntryPointRefusesABundleBinaryOwnedByAnotherUser` | A bundle CLI owned by another uid is refused |
| `TestLauncherEntryPointsShareOneResolutionRule` | The CLI, helper, and agent share the state root, pointer, owner, and `Resolve` path |
| `TestPreparationKitInstallsTheLauncherAndPlatformMetadata` | The installer puts the baseline at the new path and never at the launcher path |
| `TestPreparationKitInstallsOneLauncherAtEveryEntryPoint` | The installer installs the same launcher at all three entry points |

The cleanup test fixture also carries the baseline and all three launcher paths, so
`make check` exercises their removal as part of the existing cleanup suite.

## Consequence for a device that has already updated

A device whose kit predates this change still has the old baseline at `/usr/bin/bittern`, and a
bundle cannot replace it: the update transaction's allowlist does not include `/usr/bin`. The fix
therefore reaches that device through the current preparation kit or a new image once. The bench box
took that one-time kit install on 2026-12-05 with the `app-beta-00000c` kit and now runs the launcher
([the bench kit reinstall](2026-12-05-bench-kit-reinstall.md)). The general statement above still
applies to every other device whose kit predates this change. Until then, the active bundle's CLI
can be run directly from the pointer path, or through the helper launcher:

```sh
sudo /usr/libexec/bittern/bittern-update update status
```

After the one kit install, `/usr/bin/bittern` is the launcher and every later app update changes the
CLI together with the agent. No further kit install is needed for CLI and agent parity.

## What remains

- The installer and image own `/usr/bin`. A future decision that delivers launcher changes through a
  bundle needs a new unit or path allowlist, not a wider general writable root.
- The QEMU update scenario already runs `bittern update status` after each generation. It should
  also assert the executable behind `/usr/bin/bittern` is the active bundle, so the live scenario
  names this contract directly.
