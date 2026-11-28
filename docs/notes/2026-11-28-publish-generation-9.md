# Publish generation 9 and the stale state recovery

- Date: 2026-11-28
- Scope: `docs/runbooks/beta-bench-rollout.md`, release dispatch only; no product code changed
- Related: [update start diagnosability](2026-11-28-update-start-diagnosability.md),
  [beta bench rollout recovery](../runbooks/beta-bench-rollout.md#recover-a-device-that-cannot-start-an-update-from-stale-state),
  [publish recovery](2026-11-23-publish-recovery.md),
  [ADR 0033](../adr/0033-dispatch-driven-release-trigger.md),
  [BIT-042](../plan/implementation-plan.md#bit-042-release-channel-and-ci-pipeline)

## What was dispatched

The release carries the update start fixes from commit `7097944`, the typed `update.StartError`
kinds, the cleanup ownership proof, the free-space preflight, and the in-place card response.

| Step | Identifier | Result |
| --- | --- | --- |
| `make release-preflight` | tag `app-beta-000009`, generation 9 | ok at `7097944ff7c65ef61ccb7e8607aa744f17c0b223` |
| Dry run dispatch | run 46177282339 | success; `publish the verified draft` skipped; no tag, draft, or release |
| Publish dispatch | run 46177663946 | tag `app-beta-000009` created after signing, draft staged, waiting at the `beta` environment |

No approval was given and no tag was created by hand. The next step is the `beta` approval in run
46177663946, then the post-approval verification in the runbook: the run is green, the tag is at the
preflight commit, `isDraft` is false, and the five assets are present.

## Finding: a reboot is not a cleanup for an orphan download

The card's next action for `start.incoming-leftover` says to restart the appliance. The fixed helper
unit starts only when `request.json` exists, and it removes the request and its source only when it
reaches its finish step. An orphan `candidate-*` download with no request therefore survives a
reboot. The next install start is what clears it, through `update.PrepareStart`, which now removes
every engine-owned `candidate-*` entry it can prove it wrote.

## Finding: refused state is manual on purpose

`PrepareStart` and `PrepareHandoff` delete only state with the full proof: a direct child of
`update/incoming`, a regular directory, owned by the agent euid, named `candidate-*`, mode 0700, and
for a request a valid local-file record with no journal. A symlink, a non-directory, another owner,
another mode, or another name is refused and every entry is left in place. That is deliberate: an
unproven path may be a kit directory, an operator's copy, or a symlink to another location, and an
automatic delete would destroy data Bittern does not own.

The runbook now has a recovery section for the refused case. It names the card sentences and the
Technical details fields that identify the state, the automatic paths (`bittern update cancel` and
the next install start), what may be moved to a quarantine outside `incoming`, what must never be
deleted or moved, and the status and listing checks that confirm the state afterwards. The move is
manual only because no safe automatic proof exists, and the section says so.

## Tests

The automatic behaviour is covered by `TestUpdateStartRetryClearsItsOwnStaleRequestAndSource`,
`TestUpdatePrepareStartClearsAnOrphanIncomingSource`, and
`TestUpdateStartCleanupRefusesAnIncomingPathItDoesNotOwn` in `agent/internal/update`. The recovery
steps are operator actions on refused paths and have no automated test; the typed start failures have
`TestUpdateStartFailuresNameTheStepReasonAndAction`.

## Unfinished

The publish run waits at `beta`. Approve it and run the verification; if the publish job fails after
approval, use the recovery dispatch with `publish_draft=app-beta-000009` instead of creating a new
generation.
