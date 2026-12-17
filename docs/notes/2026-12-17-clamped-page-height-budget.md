# The clamped recordings page starts the wall below the PB17 height budget

- Date: 2026-12-17
- Status: open; found while merging `origin/main` into `recordings-wall-player` (PR 8) at
  `2810da6`. No code, template or design rule changes in this commit.
- Surface: `/ui/recordings` in the clamped state, an explicit minute before the day's first
  recording, at 360x800, 390x844, 1280x800 and 1920x1080, on the browser fixture in Chromium.
- Related: [PB2 and PB17](../design/patterns.md#recordings), the
  [design changelog](../design/CHANGELOG.md) batches v0.35 (the clamp) and v0.36 (the wall),
  [the recordings wall parity note](2026-12-15-recordings-wall-parity.md),
  [BIT-033](../plan/implementation-plan.md#bit-033-visual-quality-pass-across-phone-and-desktop),
  and `tests/browser/recordings.mjs`.

The merge is the first state where the clamp notice sits above a wall. On `origin/main` the clamp
replaced the out-of-day card with a notice and no wall; on this branch the wall replaced the
out-of-day card with no notice. Together they render the notice and the wall on the same page, and
the notice pushes the picture past PB17's 40 percent budget at 1280x800. Both gates pass because
the browser height-budget assertion does not cover the clamped variant.

## What was measured

`state.grid` top from `readRecordingsState` in `tests/browser/recordings.mjs`, confirmed against the
full-page captures by locating the first pane background row (`#1c1b18`). Both agree exactly.

| Width | Wall top, not clamped | Wall top, clamped | Budget or fold | Clamped result |
| --- | --- | --- | --- | --- |
| 1280x800 | 313 px (39.1%) | 419 px (52.4%) | 320 px (40 percent) | over PB17 by 99 px |
| 1920x1080 | 313 px | 419 px (19.4%) | 432 px (40 percent) | pass; a taller viewport absorbs the notice |
| 360x800 | 660 px | 790 px | 800 px fold | 10 px of picture in the first screen |
| 390x844 | 660 px | 790 px | 844 px fold | 54 px of picture in the first screen |

The square-picture half of PB17 still passes on the clamped page: 328x328 at 360x800 and 358x358 at
390x844, the same as every other recorded state.

The whole difference is the notice. Its box is 56 px tall at 1280 and 80 px at 360, and it carries
the margins above and below it, so the wall moves from 313 to 419 and from 660 to 790.

## Why the gate missed it

- `checkHeightBudget` runs only for the variant list it names: `playing`, `paused`, `ended`, `gap`,
  `layout-gap`, `minute-gap`, `scrubbing`, `time-entry` and `seek-back`. The `default-day`,
  `wall-layout`, `wall-camera`, `starved` and `out-of-day` variants never reach it.
- The `out-of-day` branch returns as soon as its own assertions pass: the notice names both minutes,
  the clock and the time field read the opened minute, and the wall with a video element exists. It
  returns before any height or fold check.
- The phone half of the function asserts only that the picture is at least square, which the clamped
  page satisfies, and nothing asserts where the picture sits against the fold.
- PB17's 40 percent clause is therefore proven for the variants the list names and unproven for the
  clamped state, which is the state the notice changes.

## Finding

| Field | Content |
| --- | --- |
| Type | UX |
| Finding | The clamped page starts the wall at 419 px of 1280x800, 52.4 percent, over PB17's 40 percent budget, and leaves only a 10 px sliver of picture in the first 360x800 screen. |
| Evidence | The table above: `state.grid.top` 419 and 790 from `readRecordingsState`, matched row for row against the four-width captures; `checkHeightBudget`'s variant list and the `out-of-day` early return in `tests/browser/recordings.mjs`. |
| Impact | On a 1280x800 screen the notice costs the owner 106 px of picture and leaves 381 px of wall in the first screen; at 360x800 the notice costs 130 px and the picture is effectively at the fold. The player is meant to be the primary content on this page (PB17), and the clamp is the one state where the page asks the owner to read a message before the picture. No control is covered and no flow is blocked. |
| Owner | The maintainer, as a design decision; the change itself belongs to whoever picks an option below. |
| Destination | This note, plus [PB17](../design/patterns.md#recordings) or the recordings template in the change that picks an option. |
| Status | open |

## Options

**(a) Move the clamp notice below the picture, next to the degraded band.** PB17 already puts the
exact ranges disclosure and the degraded band below the picture, so the notice joins the one place
the pattern already accepts page-level sentences. It keeps the 40 percent budget and the wall top at
313 px at 1280x800, and it keeps the notice on the page and in the status role. The cost is that the
notice loses its position above the fold: on a phone the owner sees the picture first and has to
scroll to read why the minute moved. It also changes where the clamp notice sits, and this branch
did not write that notice; it is `origin/main` copy and placement, so the change moves another
change's element rather than its own.

**(b) Amend PB17 to exempt a clamp notice.** This states that the picture may start lower in a
user-caused state, which is defensible: the owner asked for a minute the day does not have, and the
page answers the ask before the picture. It needs a design batch in the
[changelog](../design/CHANGELOG.md) and a PB17 edit, so it is a design decision, not a fix, and it
tells every later surface that the budget is conditional. The measured 52.4 percent would then be
within the rule, and the phone fold cost would stay as it is.

**(c) Leave it and accept the exception.** The cheapest option and the one this merge takes. It
leaves PB17's text true for the variants the check lists and false for the clamped page, which is
the kind of quietly-unmet rule the design system exists to prevent.

**Recommendation: (a).** It is the smallest change that keeps both the notice and the rule, it
reuses a position the pattern already accepts for page-level sentences, and it keeps PB17
unconditional. It does move a notice this branch did not write, and it trades a phone
above-the-fold notice for the budget. That trade is the owner's to make, so the decision belongs to
the owner, not to this merge.

## Triage

Triage: the clamped page is outside `checkHeightBudget`, so the assertion should include it in the
same change that picks option (a) or option (b); until then PB17's 40 percent clause is proven only
for the variants the check names, and the note records an owner decision rather than a fix.
