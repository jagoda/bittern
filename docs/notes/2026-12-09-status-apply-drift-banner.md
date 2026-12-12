# Status page: the latest apply outcome is visible

- Date: 2026-12-09
- Status: landed 2026-12-09 on the `ui-apply-drift` branch. The agent contract in
  [status.md](../status.md#document) is unchanged; this change consumes it.
- Type: `UX` and `PLAN` for the status page, its tests, and the design documents.
- Scope: `ui/templates/status_panel.html`, `ui/templates/operation_result.html`,
  `agent/internal/ui/apply_notice.go`, the mock status document and preview query, the status and
  operation tests, `tests/browser/routes.json`, and the design documents.
- Related: issue #3 item 2, [OQ-53](../open-questions.md#register) for the verified setting scope,
  [OQ-54](../open-questions.md#register) for the overall-state question, and
  [the apply live-config verification note](2026-12-09-apply-live-config-verification.md).

## The finding

The status contract has reported the latest terminal apply attempt since the preceding branch, but no
template rendered it. `RenderSection.ApplyState`, `ApplyFailure`, `ApplyFailureKind` and
`ApplyFinishedAt` were serialized on `/api/status` and then dropped by the status page. A failed apply
was visible only on the wizard result page; a rolled-back apply left the badge at `ready` with no
page-level sign that the requested change was not running. That is the state-contract failure
[UX-2](../principles.md#ux-2-a-failure-names-the-step-the-effect-and-the-next-action) exists to
prevent: the page said the appliance was working while the owner's last change had not taken effect.

## What changed

| Layer | What landed |
| --- | --- |
| Banner | A page-level inline alert immediately after the overall summary and before the Configuration card. `.alert` for a failed attempt with no completed restore; `.notice notice-degraded` for a rolled-back attempt. It shows one Review configuration action to `/ui/wizard/review` and the attempt time when `apply_finished_at` is present ([status_panel.html](../../ui/templates/status_panel.html), [apply_notice.go](../../agent/internal/ui/apply_notice.go)). |
| Copy | Failed: "The last configuration change did not finish." Rolled back: "The last configuration change was undone." The body names the effect and the next action. `recording-config` adds the recording-service sentence; `recording-image` names the undownloaded recording software; an absent kind uses the generic sentence. An older response with only `apply_state` renders the generic banner with no invented time or reason. No path, system noun, kind identifier, or raw failure appears in primary copy. |
| Technical details | Rows for the apply state, the attempt time, and the raw `apply_failure` string. Each row is omitted when its field is absent, so there is no empty row, no "Unknown", and no "Not yet". |
| Mock and query | `--ui-mock` gains `?apply=failed`, `?apply=rolled-back`, and `?apply=failed-no-detail`. The hint flows through `buildStatus` and `statusQuery`, so the refresh link and the update-card fragment keep it. |
| Operation result | A `recording-config` refusal now names what happened on the result page: "The recording service kept different settings", the saved-but-not-loaded sentence, the restore or no-restore effect, and the next action. The agent-supplied `FailingStepLabel` still appears; the raw field values stay in Technical details. |
| Design documents | [patterns.md](../design/patterns.md#status-page) gains S16, the apply outcome state matrix, and the two states in the status and degraded lists. [CHANGELOG.md](../design/CHANGELOG.md) records v0.29, [README.md](../design/README.md) reports v0.29, and [OQ-54](../open-questions.md#register) records the overall-state question with a provisional answer. |

Status-page sentence for the note rather than the contract: the overall state and the section states
remain independent of `apply_state`; a terminal apply outcome is a page-level banner, not a change to
the badge, until OQ-54 is decided.

## What the owner sees

| State | Banner class | Heading | Effect and next action | Attempt time |
| --- | --- | --- | --- | --- |
| Failed, no completed restore, `recording-config` | `.alert` | The last configuration change did not finish | The recording service did not load the new recording settings; no restore is recorded, so old and new settings may be mixed. Review the configuration. | When supplied |
| Failed, no completed restore, no kind | `.alert` | The last configuration change did not finish | The new configuration was not confirmed and no restore is recorded; a change may not be active. Review the configuration. | When supplied |
| Failed, `recording-image` | `.alert` | The last configuration change did not finish | The recording software could not start; recording may be stopped until it is downloaded. Review the configuration. | When supplied |
| Rolled back, `recording-config` | `.notice notice-degraded` | The last configuration change was undone | The recording service kept its old settings; the previous configuration was restored and recording continues with it. Review the configuration. | When supplied |
| Rolled back, no kind | `.notice notice-degraded` | The last configuration change was undone | The requested change is not active and the appliance is running the previous settings. Review the configuration. | When supplied |
| Applied, not applied, applying, rolling back | none | none | The operation view owns a running attempt; a committed or never-run attempt needs no banner. | none |

## Tests

- `TestStatusPageShowsApplyOutcomeBanner` covers the failed, rolled-back, no-detail, and no-time
  cases and checks the class, the owner copy, the one action, and the absence of raw detail.
- `TestStatusPageKeepsApplyFailureDetailInTechnicalDetails` proves the raw string and the state and
  time rows are in Technical details and not in the banner.
- `TestStatusPageOmitsAnApplyBannerWhenTheAttemptCommitted` covers applied, not-applied, applying,
  and rolling-back.
- `TestStatusPagePreviewPreservesTheApplyHint` proves the preview hint survives into the refresh
  link and the update-card fragment URL.
- `TestOperationClassifiesRecordingConfigFailure` now checks the recording-config result copy.
- The existing status and operation suites stay green. `agent/internal/status/builder_test.go`
  already covers the outcome fields, the clear on success, and redaction; this change does not
  alter the builder.

## Browser evidence

`make ui-browser-check` passed with 0 failures and 8 warnings. All eight are on the live screen,
not on a status screen: the `select[name='camera']` inline control is 24 by 24, below the 44
advisory target and above the enforced 24 floor. The run wrote 288 screenshots (232 expanded) from 71 screens and 22 routes.

The two new status variants are in `tests/browser/routes.json` and were read at every width in
colour, plus the expanded Technical details copy:

| State | 360x800 | 390x844 | 1280x800 | 1920x1080 |
| --- | --- | --- | --- | --- |
| `apply=failed` | `build/ui-screenshots/status-apply-failed-360x800.png` | `build/ui-screenshots/status-apply-failed-390x844.png` | `build/ui-screenshots/status-apply-failed-1280x800.png` | `build/ui-screenshots/status-apply-failed-1920x1080.png` |
| `apply=rolled-back` | `build/ui-screenshots/status-apply-rolled-back-360x800.png` | `build/ui-screenshots/status-apply-rolled-back-390x844.png` | `build/ui-screenshots/status-apply-rolled-back-1280x800.png` | `build/ui-screenshots/status-apply-rolled-back-1920x1080.png` |

The expanded copy for each screen is the `-expanded.png` file beside it. The 360x800 and
1280x800 images were read again in greyscale for the red/amber severity and the banner boundary;
those reads are saved as `status-apply-failed-360x800-grey.png`, `status-apply-failed-1280x800-grey.png`,
`status-apply-rolled-back-360x800-grey.png`, and `status-apply-rolled-back-1280x800-grey.png`.
The unchecked fixed-time cases in the unit tests are not browser states.

The operation result page's recording-config copy is covered by
`TestOperationClassifiesRecordingConfigFailure`. The browser harness has no failure-operation
variant, so a local review server with a fixed `operation.json` rendered it for the four widths. The
images are `build/ui-screenshots/operation-result-recording-config-<width>x<height>.png`, with the
`-expanded` copy for Technical details; the 360 and 1280 images were read in colour and the
expanded copy was read. This is review evidence only and is not in `routes.json`, because the
harness has no prepare state for a failed apply.

## Professional test

Page: status
Route: `/ui/status?apply=failed` and `/ui/status?apply=rolled-back`
Template: `status_panel.html`, `operation_result.html`
Widths: 360 / 390 / 1280 / 1920
State: failed apply, rolled-back apply, absent detail, absent time, committed
Flow: status banner -> `/ui/wizard/review`; operation result -> review
Q1: pass. The status page stays read-only; the banner's single text action is Review configuration.
Q2: pass. First fixations at 360 and 1280: the page title, the overall summary, then the coloured
banner and its heading. The banner is above the Configuration card.
Q3: pass. No new CSS, colour, radius, spacing, or type literal; the banner composes `.alert`,
`.notice`, `.notice-degraded`, `.status-wide`, `.meta`, and `.action-links`.
Q4: pass. No page-level overflow at any width; the banner body wraps inside the prose measure and
the action row wraps at 360. Screenshot evidence above.
Q5: pass. Both severities, no-detail, no-time, and no-banner states are rendered and asserted.
Unknown is not used for a missing attempt time; the time row is omitted.
Q6: pass. The banner adds one focusable link in document order after the summary; the existing tab
order and the technical-details keyboard path are unchanged. The browser check reported no control
outside its role's target.
Q7: pass. The banner names what happened, the effect, and the next action; the raw field names live
only in Technical details.
Q8: pass. The action is a link in the action-row role and meets the 44 target; the banner adds no
input and no second navigation.
Q9: pass. Sentence case, one noun for configuration, "recording service" and "recording software"
from the glossary, and one Review configuration label.
Q10: pass. No path, `apply_state` value, failure kind, service name, or raw reason in primary copy.
The technical-details rows intentionally carry the raw values.
Q11: pass. The banner's entry is the status page; Review configuration lands on the review
destination the wizard already serves. No new redirect.
Q12: pass. The one exit names its destination; the refresh, cameras and setup links are unchanged.
Q13: pass. The banner is server-rendered, so Back and Refresh show the same outcome from the status
document; the review destination owns its own history.
Q14: pass. The status page is a GET; a reload re-reads the same document. The preview query is
preserved in the refresh link and the update fragment.
Q15: pass. The failed attempt keeps the previous applied generation and the banner says what is not
active; the owner can retry from review without losing the saved configuration.
Q16: n/a. The banner moves no secret and the status document contains no credential, URL, or token.

Findings: none open. The banner is intentionally not a badge change; that is OQ-54, not a defect in
this change.

Operation result addendum, `/ui/wizard/result` with a rolled-back `recording-config` record:
Q1 pass, the page explains the failed apply and offers Open status and Return to review. Q2 pass,
the title, the applied state and the red alert lead. Q3 pass, no new style. Q4 pass at all four
widths, with the alert body wrapping and no overflow. Q5 pass, the page says the previous
configuration was restored and what is running. Q7 pass, the alert names the recording service, the
effect and the next action. Q8 pass, the two links keep their existing roles. Q9 pass, sentence case
and one verb for apply. Q10 pass, `health:frigate-recording` and the field values stay in Technical
details. Q11 pass, the result is the destination after the apply operation. Q12 pass, both exits name
their destinations. Q13 pass, a reload re-reads the same record. Q14 pass, the result is a GET. Q15
pass, the previous configuration is restored and the owner retries from review. Q16 n/a, no secret
moves.

## Browser harness note

The full check first failed on all nine recordings variants because the harness anchored its fixture
to the current UTC day while the container clock was 00:14, before the fixture's 10:30 recording. The
recordings page correctly read that day's recording hours as future, so it rendered the empty state
and the recordings assertions timed out. The harness now anchors the fixture to the previous UTC day,
so its recorded hours are always in the past; the day and gap are still captured once per run. The
change is test-only and is in the same commit series as this note.

## Left open

- [OQ-54](../open-questions.md#register): whether a proven live drift, or any failed apply, should
  degrade the overall status from `ready` to `degraded`. The provisional recommendation is to degrade
  only on proven live drift; this change keeps the badge independent and makes the outcome explicit.
- A status probe that observes live drift on its own does not exist yet. The current banner describes
  the last terminal attempt; the QEMU drift assertion in BIT-011 is the evidence that decides whether
  the probe and the state should follow.
- The banner action is a text link in the action row, not a filled button. If OQ-54 resolves toward
  degrading the overall state, the status-page primary-action rule (S8) becomes the place to decide
  whether Review configuration becomes the page's filled action.
