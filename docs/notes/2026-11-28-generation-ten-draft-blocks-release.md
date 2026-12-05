# The unpublished generation 10 draft blocks the four-change release

- Date: 2026-11-28
- Status: resolved. The generation 10 draft and tag were removed on 2026-11-28 because the draft
  predated the update-path fix and was never published. Generation 10 was reclaimed; the four-change
  bundle was published as `app-beta-00000a` at `15ba7c4` on 2026-11-28. Generation 11 followed as the
  next generation. The rule is in the
  [beta bench rollout](../runbooks/beta-bench-rollout.md#remove-a-draft-that-will-never-be-published).
- Type: release run finding, resolution, and device-path analysis.
- Related: [beta bench rollout](../runbooks/beta-bench-rollout.md),
  [ADR 0033](../adr/0033-dispatch-driven-release-trigger.md),
  [ADR 0036](../adr/0036-update-bundles-deliver-subsystem-changes.md),
  [ADR 0040](../adr/0040-update-starts-from-the-active-bundle.md),
  [the helper runs the active bundle](2026-11-28-helper-runs-the-active-bundle.md),
  [self-service update recovery](2026-11-28-self-service-update-recovery.md),
  [unit delivery and manifest v2](2026-11-28-unit-delivery-manifest-v2.md),
  [the update starts from the active bundle](2026-11-28-update-start-from-the-active-bundle.md),
  [OP-2](../principles.md#op-2-an-irreversible-step-has-a-verifiable-completion-path-that-does-not-need-a-new-generation).

## What was asked

Publish the generation that carries the helper fix (the tolerant read and the launcher),
self-service update recovery, unit delivery, and the update start from the active verified bundle.

## Resolution

The preflight first failed `tag-exists` on `app-beta-00000a` (generation 10), because the generation
10 draft had been cut at `d410746`, before unit delivery (`1c7bf91`) and the update start from the
active bundle (`15ba7c4`). Publishing that draft would have left a device starting the old kit unit
and needing the recovery bridge again on the next update. It had never been published, and the
update channel skips every draft (`selectRelease` in `agent/internal/update/channel.go`), so no
device had observed it.

The release was deleted first, then the tag through the API, then the stale local tag ref. A publish
run waiting at `beta` for that draft (run
[46186174078](https://github.com/jagoda/bittern/actions/runs/46186174078)) was rejected at the
pending-deployment API, not approved, so the `bittern-release-beta` concurrency group was free. The
preflight then computed generation 10 again. The dry run
([46193158595](https://github.com/jagoda/bittern/actions/runs/46193158595)) succeeded and created no
tag, draft, or release. The real publish
([46193480337](https://github.com/jagoda/bittern/actions/runs/46193480337)) built, signed, tagged
`app-beta-00000a` at `15ba7c4`, and staged the five-asset draft. Its `publish the verified draft` job
waited at the `beta` approval gate
([job 141130246391](https://github.com/jagoda/bittern/actions/runs/46193480337/job/141130246391)),
was approved later that day, and published generation 10 with the five assets. Generation 11 followed
as the generation after it.

## The four changes were split across two generations

| Change | Commit | First generation that tagged it |
| --- | --- | --- |
| Helper reads a newer schema and runs the active bundle | `3f18bae` | 10 |
| Self-service update recovery | `ad41f66`, `d410746` | 10 |
| Unit delivery and manifest version 2 | `1c7bf91` | the old draft, then 11 |
| Update starts from the active verified bundle | `15ba7c4` | the old draft, then 11 |

`git log --oneline 7097944..d410746` prints exactly the first three commits.
`git log --oneline d410746..15ba7c4` prints exactly the last two. The old draft tag at `d410746` had
neither `units.go` nor `helperstart.go`; `15ba7c4` has both. Generation 9 (`app-beta-000009`) is the
update-start diagnosability fix only.

The generation that carried all four changes would have been generation 11, `app-beta-00000b`, at
`15ba7c4`. Removing the unpublished generation 10 draft reclaimed generation 10, so the bundle that
carries all four changes is `app-beta-00000a` at `15ba7c4`; generation 11 is the generation after it.
That is the sense in which the draft block was a numbering problem, not a content problem.

## The preflight before the removal

```text
preflight: fail
fail: [tag-exists] the computed tag app-beta-00000a already exists; a release tag is never moved or reused. Discard the stale draft or choose the next generation after investigating
```

`make release-preflight RELEASE_PREFLIGHT_ARGS=--plan` fails the same way. The script prints the
other facts only when every check passes, so they were read with its own read-only functions:
main head `15ba7c4abbfcab9624424a3ef1af647baca91b09`, `check.yml` run
[46192074787](https://github.com/jagoda/bittern/actions/runs/46192074787) `success` on that exact
head, highest published beta generation 9, next generation 10, computed tag `app-beta-00000a`.

At the time, `app-beta-00000a` existed as a draft at `d410746`. It carried the five release assets
and was not published. `git ls-remote --tags origin` showed the tag. Every preflight check other
than `tag-exists` passed; there was exactly one failure line.

The draft is not orphaned. Run
[46186174078](https://github.com/jagoda/bittern/actions/runs/46186174078) is the generation 10
publish at `d410746`; its `publish the verified draft` job is waiting at the `beta` environment
([job 141107456585](https://github.com/jagoda/bittern/actions/runs/46186174078/job/141107456585)).
Run [46185750975](https://github.com/jagoda/bittern/actions/runs/46185750975) was the generation 10
dry run on the same commit and succeeded.

## Why the dispatch could not start before the removal

`next_generation` returns the highest published beta generation plus one and skips drafts
(`packaging/release_preflight.py`). The draft is not published, so the next generation is 10, and
`check_tag_free` refuses a tag that exists (line 493). There is no generation override: the script
accepts only `--plan`, `--tag-path`, `--repo`, and `--reviewer`.

The dispatch would fail the same way in CI. The `release preflight` job runs `make
release-preflight` (`.github/workflows/release.yml` line 101), and the `release` job runs only when
the preflight succeeded (line 116). A dry run would fail the preflight and skip the release job, so
it cannot confirm success. It was not dispatched.

The recovery input did not reach this generation either. `publish_draft=app-beta-00000a` completes
the old generation 10 draft only, after the `beta` approval. That draft had the helper fix and
recovery but not unit delivery and not the transient start.

## The decision made

Two options were available. The runbook-sanctioned choice was the second:

1. Complete generation 10 first by approving the waiting run or re-dispatching
   `publish_draft=app-beta-00000a`, then publish the four-change bundle as generation 11. This would
   have published a generation that carries two of the four changes and still needs the bridge on
   the next update.
2. Remove the generation 10 draft and tag, then publish at `15ba7c4` as generation 10. The draft was
   never published, so no device had observed it, and removing it did not rewrite any history a
   device could have seen. This was chosen.

The guard exists for the case in option 1: a generation number that a device may have installed is
never reused. The removal was safe only because the draft was never published. Do not create a tag
by hand, and do not approve a waiting run for a draft that is being removed.

## The device path

State: generation 7, a request from a failed attempt, and a failed update unit.

On a release that has the recovery feature, the agent classifies that state from observations
(`agent/internal/update/recovery.go`):

| Observation | State | Action |
| --- | --- | --- |
| Request, failed unit, no journal, no relevant failure record | `request-failed` | active bundle |
| A config-rule failure record at or after the request | `helper-failure` | active bundle |
| A failure record older than the request | `request-failed` (the record is ignored) | active bundle |
| A journal plus a failed unit | `journal-failed` | active bundle |

The stale-record rule is `failureIsRelevant`, added in `d410746`. It rejects a durable failure
record that predates the request or journal it would explain, so an earlier attempt cannot relabel
a newer one. All four rows map to `RecoveryActionActiveBundle`. `Recover` refuses that action
without a request or a journal, then calls `StartVerifiedHelper`, which resolves the active bundle's
`usr/bin/bittern` with `launcher.HelperConfig()` and starts it in
`bittern-update-transient.service` with `systemd-run`. On a release that has the feature, that is
one card action and no shell.

Generation 7 does not have the feature. `git ls-tree 814ff0c agent/internal/ui` has no
`update_recovery.go`, and its install path calls `systemctl start --no-block
bittern-update.service` (`agent/internal/ui/update.go` at `814ff0c`, lines 216 and 247). The beta
kit's unit runs `/usr/bin/bittern update helper` (the same unit file at `814ff0c`), which on the
field device is the baseline built when schema version 2 was current. That baseline refuses the
migrated schema 3 document, which is the failure in the helper note. The unit is outside the bundle
allowlist (`agent/internal/update/units.go` accepts only `/etc/systemd/system/bittern-bundle-*`), so
no app update can repair its `ExecStart`.

The minimal owner path:

1. One root shell step is required: the runbook bridge. It runs the active generation's own helper
   against the saved request, not `/usr/bin/bittern`.

```sh
generation=$(cat /var/lib/bittern/app/current)
test -x "/var/lib/bittern/app/bundles/$generation/files/usr/bin/bittern"
sudo "/var/lib/bittern/app/bundles/$generation/files/usr/bin/bittern" update helper
```

Generation 7's bundle declares `SchemaVersion = 3` (`agent/internal/config/types.go` at `814ff0c`),
so it reads the document its own update wrote. No kit reinstall is required for this step, and the
runbook lists the request, journal, pointer, state, history, and trust store as files not to edit.

2. The bridge installs the candidate the saved request names. For one bridge run to land on this
   generation the request must name it. The check selects the highest published release above the
   committed generation (`selectRelease` in `agent/internal/update/channel.go`), so after this
   generation is published, one check and Install writes a request for it and then fails at the old
   unit. If the saved request names an older candidate, the bridge completes that older generation,
   and a later Install from that older agent still starts the old unit and fails, so a second bridge
   run is needed. A fresh Install replaces a stale incoming request (`PrepareHandoff`), so the owner
   can always point the request at the newest release before running the bridge.

3. Nothing after the first commit needs a shell. The transaction activates the bundle and
   `bitternd` restarts as the new agent.

The generation after this one (generation 11, after the reclaimed generation 10):

- The card install and the CLI install and rollback call `update.StartHandoff`; the recovery
  active-bundle action calls `StartVerifiedHelper`. Both reach the same resolver and the same
  `systemd-run` start of the resolved active bundle binary in `bittern-update-transient.service`.
  The fixed unit's `ExecStart` is not read by the normal start. The next update therefore needs no
  shell and no kit reinstall.
- The recovery card is present from generation 10, so a failure on the next update is visible and
  has an action. Caveat: `Start the update again` and `Resume the update` still start the fixed unit
  (`RecoveryActionStart` and `RecoveryActionResume` call `StartUnit`). On a device that never
  reinstalled the kit, that unit still runs the old baseline, so those two actions can still fail on
  a schema 3 document. The card then re-detects `journal-failed` or `helper-failure` and offers the
  active-bundle action, which uses the transient path. The shell-free path after this generation is
  the normal install and the active-bundle action.

## Verification

- The preflight output above, in default and plan mode.
- The generation 10 draft manifest was downloaded read only: manifest version 1, `updater_min` 1,
  `schema_max` 3, files `usr/bin/bittern` and `usr/bin/bitternd`, no `subsystems`. The packer emits
  version 2 only when `usr/lib/bittern/units` has an entry (`agent/cmd/bittern-release/pack.go`
  lines 316 to 319), and the bundle stage has no such entry, so the generation 10 bundle at
  `15ba7c4` stays a version 1 manifest with `updater_min` 1 and a version 1 reader (generation 7
  reports `UpdaterVersion` 1) can read it.
- The first run created no tag, draft, release, approval, or dispatch. The resolution then deleted
  the draft and its tag and dispatched the four-change bundle; its runs are recorded above. No tag
  was created by hand and no deployment was approved.
- The Go tests were not run: this container has no Go toolchain. `make style-check` and `make
  link-check` cover this note.
