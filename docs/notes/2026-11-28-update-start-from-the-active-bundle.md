# The update starts from the active bundle, not the kit unit

- Date: 2026-11-28
- Status: landed. Decision in
  [ADR 0040](../adr/0040-update-starts-from-the-active-bundle.md).
- Related: [unit delivery and manifest v2](2026-11-28-unit-delivery-manifest-v2.md),
  [self-service update recovery](2026-11-28-self-service-update-recovery.md),
  [the helper runs the active bundle](2026-11-28-helper-runs-the-active-bundle.md),
  [update transaction specification](2026-11-22-update-transaction-spec.md),
  [BIT-009](../plan/implementation-plan.md#bit-009-app-bundle-update-transaction-with-rollback).

## The allowlist answer

`bittern-update.service` is **not** inside the unit allowlist, so the launcher-based unit change can
never arrive by update. Evidence:

- `agent/internal/update/units.go` sets `bitternUnitPathPrefix = "/etc/systemd/system/bittern-bundle-"`
  (line 28), and `validateUnitDeclaration` refuses a declared path that does not start with that
  prefix and does not equal `/etc/systemd/system/<name>` (lines 576 to 581). `isBundleUnitName`
  accepts only a `bittern-bundle-` service or timer name (lines 607 to 631).
- The allowlist in [the unit delivery note](2026-11-28-unit-delivery-manifest-v2.md#the-unit-allowlist)
  and in [ADR 0036](../adr/0036-update-bundles-deliver-subsystem-changes.md) section 1 names only the
  `bittern-bundle-*` unit file, its wants link, and `/var/lib/bittern/update/units.json`.
- The preparation kit installs the fixed unit at `/etc/systemd/system/bittern-update.service`
  (`packaging/install.sh` lines 1027 to 1029) and enables it (line 803). It is a kit unit, not a
  bundle unit.

The unit delivery note claimed that "a helper or launcher unit fix is now deliverable as an app
update without a preparation kit reinstall". That is true only for a `bittern-bundle-*` unit. The
`ExecStart` change to `/usr/libexec/bittern/bittern-update update helper` was outside the allowlist
and reached a beta.7 device only through the kit. This note corrects that claim.

## What changed

The install card, the manual rollback, the root CLI install and rollback, and the recovery "run with
the installed version" action now start the transaction in one transient unit,
`bittern-update-transient.service`. It runs the active verified bundle's `usr/bin/bittern` with the
fixed `update helper` arguments under the fixed unit's `[Service]` sandbox.

The shared start path is `agent/internal/update/helperstart.go`:

| Function | Role |
| --- | --- |
| `StartVerifiedHelper` | Resolves the helper with `launcher.Resolve(launcher.HelperConfig())`, starts `systemd-run --unit=bittern-update-transient.service --collect --no-block`, and returns a typed `StartError` on a resolve or start failure. |
| `StartHandoff` | Calls `StartVerifiedHelper` and removes the request this attempt wrote and an engine-written incoming download when the start fails. |
| `transientHelperArgs` | Builds the fixed command; the only variable is the resolved verified path. |
| `transientHelperProperties` | The complete transient `[Service]` property set, the mirror of `packaging/bittern-update.service`. |
| `startFailureReason` | Returns the same typed kind for the recovery result that the card and the CLI report. |

The four callers:

| Caller | Call |
| --- | --- |
| Status install card | `AgentUpdateService.startHandoff` calls `update.StartHandoff` (`agent/internal/ui/update.go`) |
| Status rollback card | The same `startHandoff` call |
| Root CLI | `update.StartHandoff` in `update install` and `update rollback` (`agent/cmd/bittern/update.go` lines 153 and 225) |
| Recovery action | `StartVerifiedHelper` with the `RecoveryOptions` seams (`agent/internal/update/recovery.go` line 372) |

One mechanism, one sandbox, one classification. The recovery action passes its existing
`ResolveHelper` and `RunHelper` seams into the same function, and the card passes the same seams from
`AgentUpdateService`, so a harness can assert one path for all three.

## The mirror and the drift test

The transient unit carries the fixed unit's complete `[Service]` set: `Type=oneshot`,
`TimeoutStartSec=2h`, `Restart=no`, `User=root`, `Group=root`, `UMask=0077`,
`StateDirectory=bittern`, `ReadWritePaths=/etc /var/lib/bittern`, the empty
`CapabilityBoundingSet` and `AmbientCapabilities`, `RestrictAddressFamilies=AF_UNIX AF_INET
AF_INET6 AF_NETLINK`, every `Protect*` and `Restrict*` directive, `LockPersonality`,
`MemoryDenyWriteExecute`, `RemoveIPC`, `NoNewPrivileges`, `SystemCallArchitectures=native`,
`SystemCallFilter=@system-service`, and `SystemCallErrorNumber=EPERM`. Only `ExecStart` differs: the
transient unit runs the resolved verified path, the fixed unit runs the fixed launcher.

`TestTransientHelperUnitMirrorsTheFixedUnit` parses `[Service]` from
`agent/packaging/bittern-update.service` and compares it with `transientHelperProperties` in both
directions. A new hardening directive in the unit fails with the missing property named, and a
transient property the unit does not carry fails as drift the other way.
`TestMirrorDriftTestDetectsFurtherHardening` proves the comparison is not vacuous by adding
`ProtectProc=invisible` to a copy of the unit and requiring the drift report.

## Failure handling

| Failure | Kind | Card step | Cleanup |
| --- | --- | --- | --- |
| The helper cannot be resolved | `start.helper-resolve` | finding the verified version to run the update | The request this attempt wrote and its incoming download are removed |
| `systemd-run` cannot create the unit | `start.transient-unit` | starting the update transaction | The same cleanup |
| The transaction itself fails | The helper's own rule | The journal's failing step | The helper's existing history, rollback, and durable failure record |

A request that predates the attempt is kept. It is the recovery input, and `PrepareStart` still clears
a stale request and download on the next attempt. `DetectRecovery` classifies a request with no
running transaction as `request-pending` and offers "start the update again", so a stale-state
retry still works.

Recovery detection now combines the fixed unit's state with the transient unit's state
(`systemctlHelperUnitState`). A transaction that outlived a `bitternd` restart is observed as live and
recovery refuses to act on it. Because the transient unit is collected on exit, the fixed unit's
state remains the durable observation for a device whose agent predates this change.

## Tests

| Test | What it asserts |
| --- | --- |
| `TestUpdateInstallStartsTheTransientHelperNotTheFixedUnit` | The card's start calls the shared path with the active bundle's resolved binary and does not call `systemctl`. |
| `TestUpdateStartFailureLeavesNoRequestAndNamesTheStep` | A failed start is `start.transient-unit`, the request is removed, and the card names the failing step. |
| `TestRecoveryUsesTheSameStartSeamsAsTheCard` | The recovery action uses the same resolve and run seams as the card. |
| `TestTransientHelperUnitMirrorsTheFixedUnit` | The fixed unit and the transient properties cannot drift apart. |
| `TestMirrorDriftTestDetectsFurtherHardening` | The mirror comparison reports a new fixed-unit hardening directive. |
| `TestVerifiedHelperStartUsesTheResolvedBundleBinary` | The start runs the path `launcher.Resolve` selected. |
| `TestVerifiedHelperStartTypedFailures` | Resolve and `systemd-run` failures are typed and retain their cause. |
| `TestFailedStartLeavesNoRequestBehind` | A written request and incoming download are removed; an earlier request is kept as the recovery input. |
| `TestStartClassificationIsSharedByTheCardAndRecovery` | The same failure produces the same kind on both paths and in the recovery result. |
| `TestPreChangeBundleStillUpdatesThroughTheFixedUnit`, `TestRecoveryStartStillUsesTheFixedUnit` | The kit still installs and enables the unit, the unit still runs the active bundle's helper, recovery "start" still targets it, and a prepared request still commits. |
| `TestUpdateInstallWritesRequestAndStartsUnit`, `TestUpdateInstallFromTheChannelQueuesTheVerifiedCandidate`, `TestUpdateRollbackQueuesTheManualRequest` | The root CLI starts the transient unit with the resolved verified binary. |
| `TestUpdateInstallRemovesRequestWhenTheUnitFailsToStart` | A failed CLI start is `start.transient-unit` and leaves no request. |

## Consequence for a device already in the field

A device on an older bundle runs the old agent, so its install and rollback still start
`bittern-update.service`, which the kit installed. The update that first carries this change is
therefore started by the old path. During that transaction the new bundle activates and `bitternd`
restarts as the new agent. From the next update, install, rollback, and recovery all start the
active bundle's helper directly.

So after one update, a helper or launcher start fix is an ordinary app update: the new bundle's
`usr/bin/bittern` is what the transient unit runs, and the fixed unit's `ExecStart` no longer has to
be current. The fixed unit stays installed and enabled as the compatibility path for a pre-change
agent and as the recovery fallback ("start the update again" and "resume" still start it). The kit
unit remains in the kit; it is no longer the primary start.

The device that was stranded before self-service recovery still needs the one-off runbook bridge
once, because its old agent cannot show the recovery card. This change does not reach backwards into
a running old agent.

## What remains

- The unit allowlist is unchanged. A bundle still cannot write `bittern-update.service`, a package
  unit, a drop-in, or an arbitrary `/etc` path. Widening it needs a new ADR.
- The transient unit has no bounded retry. A `systemd-run` failure is one typed error and the card
  offers the retry; the recovery actions are the deeper fallback.
- The `plan` step and candidate migration delivery remain the ADR 0036 slice.
- The QEMU update scenario and the bench rollout should record the transient unit name in their
  evidence the next time they run.
