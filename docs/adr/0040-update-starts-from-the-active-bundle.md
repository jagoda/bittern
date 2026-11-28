# 0040. Start the update in a transient unit from the active bundle

*The agent starts every update, rollback, and recovery helper run in one transient systemd unit that
runs the active verified bundle's helper under the fixed unit's sandbox, so a helper or launcher
start fix reaches a device as an ordinary update and the kit unit becomes the compatibility path.*

- Status: Accepted
- Date: 2026-11-28
- Deciders: maintainer
- Related: [ADR 0008](./0008-updates-rollback-and-reset.md),
  [ADR 0029](./0029-release-signing-and-key-custody.md),
  [ADR 0036](./0036-update-bundles-deliver-subsystem-changes.md),
  [BIT-009](../plan/implementation-plan.md#bit-009-app-bundle-update-transaction-with-rollback),
  [self-service update recovery](../notes/2026-11-28-self-service-update-recovery.md),
  [unit delivery and manifest v2](../notes/2026-11-28-unit-delivery-manifest-v2.md),
  [the helper runs the active bundle](../notes/2026-11-28-helper-runs-the-active-bundle.md),
  [fixed helper unit](../../agent/packaging/bittern-update.service),
  [shared start path](../../agent/internal/update/helperstart.go),
  [update start](../../agent/cmd/bittern/update.go),
  [recovery action](../../agent/internal/update/recovery.go)

## Context

The install and rollback cards and the root CLI started `bittern-update.service` with
`systemctl start --no-block`. That unit is installed by the preparation kit at
`/etc/systemd/system/bittern-update.service` and by the image, and its `ExecStart` is the fixed
launcher `/usr/libexec/bittern/bittern-update update helper`. The launcher execs the active verified
bundle's `usr/bin/bittern`, falling back to the `/usr/bin/bittern` baseline.

A bundle cannot change that unit. The unit delivery allowlist in ADR 0036 and in
[the unit delivery note](../notes/2026-11-28-unit-delivery-manifest-v2.md) permits only
`/etc/systemd/system/bittern-bundle-<name>.service|timer`, its `multi-user.target.wants` or
`timers.target.wants` link, and `/var/lib/bittern/update/units.json`. `validateUnitDeclaration` in
`agent/internal/update/units.go` requires the `bittern-bundle-` prefix and an exact
`/etc/systemd/system/<name>` path, and `isBundleUnitName` rejects any other name. `bittern-update.service`
is therefore outside the allowlist, and the launcher-based `ExecStart` change that fixed the
stranded beta.7 device could not arrive by update. It needed a kit reinstall, which is the defect
class the unit delivery work set out to remove.

The recovery action already has the mechanism the normal path needs. "Run the saved update another
way" resolves `launcher.Resolve(launcher.HelperConfig())` and starts the bundle's own
`bittern update helper` in a transient `systemd-run` unit, because the transaction restarts
`bitternd.service` and would otherwise kill a child in the agent's cgroup. The transient unit
mirrors the fixed unit's sandbox and its name is unique per run.

Two starts exist for one transaction, and they can diverge. A hardening directive added to the fixed
unit today does not reach the recovery path unless someone remembers to edit a second list. A helper
or launcher start fix delivered in a bundle reaches the device only if the normal path runs the
bundle's helper. [ADR 0036](./0036-update-bundles-deliver-subsystem-changes.md) already decides that
the helper runs the candidate binary for `apply-config`; this ADR applies the same rule to the start.

No Accepted ADR is contradicted. ADR 0036 keeps the fixed helper and its sandbox; this decision
uses that sandbox for the normal start. ADR 0008 requires signed updates, health-gated rollback, and
one transaction; it does not name the unit that starts it. ADR 0029 defines the trust anchor and the
verified bundle, which the resolved helper path relies on.

## Decision

The agent starts the update transaction in one transient systemd unit,
`bittern-update-transient.service`, that runs the active verified bundle's helper with the fixed
`update helper` arguments. The install card, the manual rollback, and the root CLI install and
rollback call `update.StartHandoff`, which starts through `update.StartVerifiedHelper`; the recovery
"run with the installed version" action calls `update.StartVerifiedHelper` directly with the same
seams.

1. **One shared start path.** `update.StartVerifiedHelper` resolves the helper with
   `launcher.Resolve(launcher.HelperConfig())` and starts it with `systemd-run
   --unit=bittern-update-transient.service --collect --no-block`. The recovery action passes the same
   resolve and run seams. There is no second transient start and no second sandbox list.
2. **One sandbox.** The transient unit carries the fixed unit's complete `[Service]` set: the same
   `ReadWritePaths=/etc /var/lib/bittern`, the same empty `CapabilityBoundingSet` and
   `AmbientCapabilities`, the same `RestrictAddressFamilies`, `Protect*` and `Restrict*` directives,
   the same `UMask=0077`, `User=root`, `Group=root`, `StateDirectory=bittern`, `TimeoutStartSec=2h`,
   `Type=oneshot`, and `Restart=no`. Only `ExecStart` differs, and it is the resolved verified path
   plus the fixed arguments. `TestTransientHelperUnitMirrorsTheFixedUnit` compares the unit file and
   the transient property list in both directions, so a new hardening directive in the unit fails
   the test until the transient unit carries it.
3. **The fixed unit stays.** The kit and the image keep `bittern-update.service` with the same
   contents. A device whose agent predates this change still starts that unit and updates. Recovery's
   "start the update again" and "resume" actions still start it. It is the compatibility path, not a
   second transaction implementation: it runs the same helper, request, lock, journal, rollback, and
   history.
4. **The fixed unit name stays a durable observation.** Because the transient unit is collected when
   it exits, recovery detection combines the fixed unit's state with the transient unit's state, so a
   transaction that outlived a `bitternd` restart is still observed as live and recovery refuses to
   act on it.
5. **Failure is typed and leaves no request.** A resolve or `systemd-run` failure is a
   `update.StartError` with kind `start.helper-resolve` or `start.transient-unit`. The card shows the
   failing step, one plain sentence, and one action; the recovery result reports the same kind. A
   start that fails removes the request this attempt wrote and an engine-written incoming download.
   A request that predates the attempt is kept, because it is the recovery input, and
   `PrepareStart` still clears a stale request and download on the next attempt.
6. **The resolved binary is trusted the same way.** The helper is the file the activation pointer
   names inside a bundle generation that the transaction verified against the signed manifest and
   the pinned key before promoting it. The launcher accepts only a regular, executable, root-owned
   file and never follows a symlink, exactly as for `bitternd`. The change adds no trust input and no
   new privilege: the fixed unit's launcher resolves the same file for the same request.

Out of scope: changing the unit allowlist, delivering `bittern-update.service` in a bundle, starting
or stopping bundle-declared units, and changing the transaction, the manifests, the Frigate pin, the
live wall, or the camera code. A device whose active bundle predates both the recovery feature and
this change still uses the one-off runbook bridge; this decision does not reach backwards into a
running old agent.

## Consequences

### Positive

- A helper or launcher start fix reaches a device as an ordinary signed update, after the update that
  first carries this start path. The kit reinstall is no longer the fix path for this class.
- The normal path and the recovery action cannot drift: one function, one property list, one test.
- The transaction survives the `bitternd` restart without depending on the kit unit's `ExecStart`
  being current.
- A failed start is one typed reason with one step, and no request is left for a transaction that is
  not running.
- The kit unit remains for the first update after a reinstall, for a pre-change agent, and for
  recovery.

### Negative / costs

- The transient unit is created by the agent at start time. If `systemd-run` or the systemd manager
  connection fails, the update cannot start; the card reports it and the recovery actions are the
  fallback. This is a new failure mode at start, not during the transaction.
- Recovery detection now reads two units. The transient unit is collected on exit, so the fixed unit
  remains the durable observation; a still-loaded transient unit in an odd state is reported as
  failed and the recovery actions remain available.
- The transient unit's name is fixed, so a second start while one is loaded fails instead of running
  two transactions. A retry after a collected unit is immediate; a retry while one is still loading
  waits for the first to settle.
- A signed bundle can now change the code that starts the next update. That is already true of the
  agent binary, which the bundle replaces; the start path is not a new class of trust, but it is a
  new place where a bad bundle can strand the next start. The fixed unit and the recovery actions
  remain the escape hatch.
- Documentation must state which unit is the primary path and which is compatibility, or a future
  reader will restore the kit dependency by "fixing" the card.

### Follow-ups

- Keep the mirror test current: a new sandbox directive in `bittern-update.service` must be added to
  `transientHelperProperties`, and the test names the missing property.
- Decide whether the transient unit should also learn a bounded retry or a start timeout shorter
  than the helper's own timeout. The current default is none; `systemd-run --no-block` returns after
  the job is queued.
- Revisit the unit delivery allowlist only through a new ADR if a future unit genuinely needs to
  replace a package unit. This decision deliberately does not widen it.
- The runbook bridge for a device stranded before self-service recovery stays until that device
  installs a release with the recovery card.

## Alternatives considered

- **Keep starting the fixed unit and rely on the kit.** This is the status quo and the smallest
  change. It is rejected because the launcher-based `ExecStart` fix could not arrive by update: the
  fixed unit is outside the unit allowlist, so the class repeats whenever the start path needs a fix.
  It also keeps two start implementations, since recovery already needed the transient unit.
- **Widen the unit allowlist to include `bittern-update.service`.** Rejected because the allowlist's
  prefix and ownership record are what stop a bundle replacing a package or image unit. Adding one
  fixed package unit to the allowlist would make the fixed start path bundle-writable and would need
  a second exception set for its drop-ins and environment. The transient start gets the same result
  without changing what a bundle may write.
- **Fall back to the fixed unit when the transient unit cannot be created.** Rejected as the default
  because it hides the start failure and silently runs a different helper than the verified active
  bundle. The failure is typed and visible, and the recovery actions offer the fixed unit
  deliberately. A future measured retry could change this, but it would be a visible decision.
- **Keep two transient starts, one for recovery and one for the card.** Rejected because it is the
  drift this decision exists to remove: two property lists, two classifications, and two places to
  forget a hardening directive.
- **Run the helper as a child of `bitternd`.** Rejected because the transaction restarts
  `bitternd.service`, which kills a child in the agent's cgroup and aborts the transaction. This is
  the reason the recovery action already used a transient unit.

## References

- [ADR 0008: updates, rollback, and reset](./0008-updates-rollback-and-reset.md)
- [ADR 0029: release signing and key custody](./0029-release-signing-and-key-custody.md)
- [ADR 0036: update bundles deliver subsystem changes](./0036-update-bundles-deliver-subsystem-changes.md)
- [Self-service recovery for a stuck update](../notes/2026-11-28-self-service-update-recovery.md)
- [Unit delivery and manifest version 2](../notes/2026-11-28-unit-delivery-manifest-v2.md)
- [The update helper runs the active bundle](../notes/2026-11-28-helper-runs-the-active-bundle.md)
- [Update transaction specification](../notes/2026-11-22-update-transaction-spec.md)
- [Fixed helper unit](../../agent/packaging/bittern-update.service)
- [Shared start path](../../agent/internal/update/helperstart.go)
- [Recovery action](../../agent/internal/update/recovery.go)
- systemd `systemd-run`: <https://www.freedesktop.org/software/systemd/man/latest/systemd-run.html>
- systemd `ReadWritePaths`: <https://www.freedesktop.org/software/systemd/man/latest/systemd.exec.html>
