# Declare an installer compatibility floor and refuse with the remedy

- Date: 2026-11-29
- Status: Proposed
- Supersedes: nothing. Extends
  [ADR 0029](0029-release-signing-and-key-custody.md) section 3, `compatibility.updater_min`,
  and [ADR 0041](0041-keep-the-app-bundle-manifest-at-version-1.md), which moved the subsystem
  declarations into the payload so an older reader installs the release.

## Context

ADR 0029 defines `compatibility.updater_min` as the oldest update helper that can apply a manifest,
and states that a bundle which needs a newer helper requires an image update. The field existed, was
signed, and was enforced on both the check and the install path. It had no honest input.

The build passed `--updater-min 1` by hand. The packer raised it to 2 only when a bundle declared a
unit. Nothing connected the number to the schema or format the bundle actually uses. A files-only
release that could read and leave schema version 3 therefore shipped with a floor of 1, a baseline
built when schema 2 was newest accepted it, and the update failed at preflight with an internal
configuration error. The same enforcement reported the refusal as a failed check, so the card said it
could not read the update list, which was false.

The mitigations that followed, the helper running the active bundle and the tolerant configuration
read, treat the symptom. They do not give a device a way to know, before it tries, that its installer
cannot perform a release, and they leave the owner without a next step.

## Decision

1. The installer version is declared once, as a set of numbered capability levels, in
   `agent/internal/release/capability.go`. A level names manifest formats and appliance behaviours,
   never a release or a build. Adding a level is the only way to add a capability the previous
   helper does not have.
2. The packer derives every release's `compatibility.updater_min` from what the manifest uses:
   `schema_max` above the version 1 schema ceiling raises the floor, and a legacy inline subsystem
   declaration does too, because no version 1 reader parses it. A declarations payload document does
   not raise the floor, because ADR 0041 makes it a file an older reader installs and ignores. A
   declared value may raise the derived floor and may never lower it. The packer refuses a floor
   above the version the build implements.
3. The device derives the same requirement from the live configuration. An installer that cannot
   read the configuration document the appliance already has cannot perform any update, whatever a
   manifest signed earlier declared, so the requirement rises to the tolerant-read level.
4. A check that finds a release this installer cannot perform reports a completed result,
   `baseline-too-old`, not a failure and not up to date. No candidate is offered, so no install
   action is shown.
5. The refusal is one sentence set shared by the status card, the install action, and the root CLI.
   It names the installer, states that nothing changed, and names the current preparation kit as the
   remedy. The internal rule and both versions stay in the check record, the journal, and the
   history, and never in primary copy.

## Alternatives

- A per-release number maintained by hand. It is what failed: the only person who knows a bundle
  needs the tolerant read is the one changing the schema, and nothing makes them remember.
- Deriving the floor from the declarations document. It would refuse a release an older reader can
  install and ignore, which is the wall ADR 0041 removed.
- Refuse only at install. The owner learns after acting, and the card offers an update that cannot
  work.
- Report the refusal as a failed check. It tells the owner the appliance cannot see the update
  channel, which is untrue and suggests a network retry.
- Offer the newest release the device can install instead of refusing. The generation counter is the
  anti-rollback authority, and skipping to an older generation than the newest is a second, worse
  surprise.
- Lower the manifest to an older schema. A floor that understates the need cannot be corrected after
  signing, and rewriting the document is a migration, not a compatibility statement.

## Consequences

- A release that needs a newer installer is invisible as an install action and visible as a stated
  refusal with a remedy. The device never reports up to date when the truth is cannot install.
- The floor is derived, so a change that starts using a new capability raises the floor in the same
  change. A missing capability level makes the packer refuse the release instead of publishing one
  no baseline can install.
- The device trusts the signed number, so a manifest signed before the derivation keeps its
  understated floor. The live-configuration rule covers the appliance that is already migrated; the
  packer rule prevents new ones.
- A preparation kit reinstall is a real remedy only as the documented clean install: it clears the
  activation pointer and installs a baseline whose level is current. The copy names the kit, and the
  runbook owns the procedure.
- The OS image delivers the baseline and the application together. There is no separately aged
  installer, so this class does not exist on an image device. The image does not remove the need for
  a floor on the kit path that precedes it.
