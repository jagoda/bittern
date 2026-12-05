# The installer declares a compatibility floor, and the refusal names the remedy

- Date: 2026-11-29
- Status: landed. Decision in
  [ADR 0042](../adr/0042-declare-an-installer-compatibility-floor.md).
- Related: [the helper runs the active bundle](2026-11-28-helper-runs-the-active-bundle.md),
  [unit delivery and manifest v2](2026-11-28-unit-delivery-manifest-v2.md),
  [the update starts from the active bundle](2026-11-28-update-start-from-the-active-bundle.md),
  [release signing and key custody](../adr/0029-release-signing-and-key-custody.md),
  [BIT-009](../plan/implementation-plan.md#bit-009-app-bundle-update-transaction-with-rollback).

## The gap

Three mitigations closed the stranded-helper defect: the helper runs the active bundle, the
manifest stays at version 1 with the subsystem declarations moved into the payload
([ADR 0041](../adr/0041-keep-the-app-bundle-manifest-at-version-1.md)), and the configuration read
tolerates a newer document. None of them answers the question the owner asks next. A device whose preparation
kit predates a capability its release needs still has an installer that cannot perform the update,
and the only statement it could make was an internal one.

`compatibility.updater_min` already existed and was already enforced. What was missing was an
honest number and an owner-facing refusal.

## What updater_min did before this change

| Fact | Where it was |
| --- | --- |
| Declared in every manifest | `agent/internal/release/manifest.go` line 66, decoded at line 348, validated non-negative at line 650 |
| Enforced at install | `agent/internal/update/verify.go` line 84, inside `verifyCompatibility` |
| Enforced at check | `agent/internal/update/channel.go` line 144, the same function |
| Set by the packer | `agent/cmd/bittern-release/manifest.go` line 224, raised to 2 only when a unit was declared |
| Set by the build | `UPDATER_MIN ?= 1` in the `Makefile`, passed as `--updater-min` |
| Reported by a device | `UpdaterVersion int64 = 2` in `agent/internal/update/types.go` line 28, a fact of the build that nothing displayed |

So it was enforced, and the enforcement had no honest input. A files-only release that can read and
leave schema version 3 shipped with `updater_min: 1`, because the packer raised the number only for
a declared unit and the build passed 1 by hand. A version 1 helper read the manifest, saw a floor it
met, accepted the release, and failed at preflight with `config.invalid` on the migrated document.
That is the field failure with the defensive layers removed.

The same enforcement produced a second bad outcome. When the floor did exceed the helper, the check
reported `failed`, so the card said "Bittern could not read the update list. It cannot say whether an
update is available." That is false in both directions: the list was read, and the appliance cannot
install the release.

## The declaration

`agent/internal/release/capability.go` declares the installer version once, with one version per
capability set rather than one per release:

| Version | Capability |
| --- | --- |
| 1 | Canonical manifest version 1, a payload it installs without applying declarations, and a configuration document at or below schema 2 read strictly |
| 2 | The declarations document applied so its units and migrations take effect, and a configuration document newer than the helper's own schema version read for its stable fields |

`UpdaterSchemaCeiling` is 2 and is frozen with version 1, not read from `config.SchemaVersion`. A
version 1 helper is a build that shipped when schema 2 was newest, so the ceiling is a fact about
that build. If it followed the current schema version, a schema bump would silently lower the floor
of every existing release.

`update.UpdaterVersion` is now an alias of `release.UpdaterVersion`. There is one number.

## What the baseline reports

The number is reported in three places, so an owner and support can see what the installed
installer can do without reading Go source:

| Surface | What it says |
| --- | --- |
| The kit `VERSION` stamp | `installer_level: 2`, written by `bittern-release installer-level` so the build script cannot repeat the number |
| `bittern update status` | `installer level: 2`, beside the committed generation |
| `check.json` | `updater_level`, the level that ran the check, and `required_updater_min`, the floor that refused the release |

## The derivation

`release.RequiredUpdaterVersion` derives a release's floor from what the manifest uses. `schema_max`
above the version 1 ceiling raises it, and a legacy inline subsystem declaration raises it because no
version 1 reader parses it. A declarations payload document does not raise it: ADR 0041 makes the
document a file an older helper installs and ignores, which is a completed update rather than a
refusal. The packer calls the derivation before signing, raises the declared value to it, and
refuses a value above the version this build implements, because a release no baseline can install
would make every device report an update it can never take.

`--updater-min` is now optional. `UPDATER_MIN` is gone from the `Makefile`, so the number is not
maintained by hand. A declared value may still raise the floor, which withholds a release from an
older baseline, and may never lower it, because a floor that understates the need cannot be corrected
once the manifest is signed.

The device trusts the signed number, so the packer rule governs releases packed from now on. A
manifest signed before the derivation can still understate its floor. For those the device applies a
second rule: the helper must read the configuration document the appliance already has, so a live
schema above `UpdaterSchemaCeiling` raises the requirement to version 2 whatever the manifest
declares. This is the exact shape of the field device, and it is what makes the refusal appear at
check time rather than as a preflight error.

## The refusal

`CheckBaselineTooOld` is a completed check result, not a failure and not up to date. It carries no
candidate, so the card offers no install action, and it records the level that ran the check and the
floor that refused the release. The card, the install action, and the root CLI share one sentence
set from `agent/internal/update/check.go`:

> This appliance's installer is too old for that release
>
> Nothing on the appliance has changed. Reinstall from the current preparation kit, then check for
> updates again.

The root cause the check record keeps is `compatibility.updater` with both versions. It stays in
`check.json`, the journal, and the history, and it is never the sentence the card renders. An install
attempt that reaches the helper with a stale card is rejected before the target is written live and
the card shows the same remedy.

A cached refusal inside the minimum check interval keeps its answer. It does not decay into "could
not check" and it cannot become "up to date".

## Tests

| Test | What it asserts |
| --- | --- |
| `TestRequiredUpdaterVersionDerivesTheFloorFromTheManifest` | Every manifest fact that raises the floor, that a declarations payload does not, and the reason string the packer prints. |
| `TestRequiredUpdaterVersionNeverExceedsWhatThisBuildImplements` | No manifest shape the verifier accepts can derive a floor above the implemented version. |
| `TestUpdaterSchemaCeilingIsTheVersion1Limit` | The ceiling is frozen with version 1 and does not follow the current schema. |
| `TestPackDerivesTheMinimumBaselineFromTheRelease` | A pack without `--updater-min` records 1 or 2 from `schema_max`, and a declarations payload leaves it at 1. |
| `TestPackKeepsADeclaredFloorAboveTheDerivedOne` | A declared value may raise the floor. |
| `TestPackRefusesAFloorNoBaselineCanMeet` | A floor above the implemented version fails and leaves no manifest. |
| `TestManifestRecordsTheDerivedFloor` | The signing path records the same floor and prints why it moved. |
| `TestCheckRefusesAReleaseThatNeedsANewerBaseline` | A declared floor, and a live configuration newer than the helper reads, both report `baseline-too-old` with the remedy and no candidate. |
| `TestAReleaseTheBaselineCanPerformIsInstalled` | A release at the implemented floor commits, so the refusal does not block workable updates. |
| `TestACurrentBaselineSeesNoRefusal` | A current baseline sees `update-available` and records both levels. |
| `TestAnOlderEraKitIsNeverLeftWithAnUpdateItCannotInstallAndCannotExplain` | The class: not up to date, not a check failure, no install action, plain copy with the remedy, the cached answer preserved, and the record carrying both levels. |
| `TestUpdateCardRefusesWithTheRemedyAndNoRuleText` | The rendered card: state badge, headline, remedy, no install action, no rule text. |
| `TestInstallRefusesAReleaseTheBaselineCannotPerform` | The install action gives the same remedy and leaves no request. |
| `TestRejectedHelperRefusalShowsTheRemedy` | A rejection that reached the helper shows the remedy instead of the generic rejection sentence. |
| `TestCurrentBaselineCardOffersTheInstall` | The other direction: a performable release is still offered. |

## UI review

```
Page: Appliance status, Updates card
Route: /ui/status?update=baseline-too-old
Template: ui/templates/update_card.html
Widths: 360 / 390 / 1280 / 1920
State: degraded section on a working page
Flow: n/a, a check result rendered in place; no route change, no handoff
Q1: pass, the card's job is to say whether a verified update is offered; it has no filled button
    because there is no action that installs this release, and "Check for updates" is the one
    secondary action
Q2: pass, badge, headline, remedy, then the facts; the intended order
Q3: pass, no new token or literal; make design-check passes
Q4: pass, the summary wraps at 360 and 1280 with no clipping or page scroll; the fact rows stay
    inside the card
Q5: pass, the state is explicit and shares the "cannot install" word between badge and check result
Q6: pass, tab order is Check for updates, then the page links; visible focus unchanged
Q7: pass, the failing state names the installer and the remedy, and the install action is absent
Q8: pass, the badge has a visible label, the action is a native button, and the target is the
    standard control height
Q9: pass, sentence case, one noun per object, the remedy is a sentence not a fragment
Q10: pass, no path, rule name, version number, or service name in primary copy
Q11 to Q16: n/a, the state has no transition and no handoff; the install action is absent rather
    than landing anywhere
Findings:
- none. The pre-existing live-view camera select warning is off this flow and is unchanged.
```

## What remains

- The bench box now runs a level 2 baseline in behavior through the `app-beta-00000c` kit installed
  on 2026-12-05. The bundle at that tag predates `78bc0cb`, so the visible stamp does not appear yet:
  `bittern update status` prints no installer level line, and `check.json` has no `updater_level` or
  `required_updater_min`. Both appear when a bundle built at or after `78bc0cb` is installed, and a
  kit built at or after that commit includes `installer_level: 2` in `VERSION`
  ([the bench kit reinstall](2026-12-05-bench-kit-reinstall.md)).
- The OS image delivers the baseline and the application together, so this class does not exist
  there: there is no separately aged installer to declare a floor against. That is the durable fix,
  and it is not part of this change.
- A manifest signed before the derivation keeps its understated floor. The live-configuration rule
  catches the case that matters, an appliance already migrated, but a device at schema 2 can still
  accept a release that will strand it on the next migration. The packer rule prevents new ones.
- The refusal is reported on the status card and the root CLI. The status JSON does not carry a
  dedicated installer-level field; the check record and `bittern update status` do. A support bundle
  field is worth adding when the bundle format next changes.
