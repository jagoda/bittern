# Configuration and Events UI defects from the appliance

- Date: 2026-12-14
- Status: fixed on `ui-defects` and `recordings-clamp`; the Chromium browser check, the Go
  configuration tests and the recordings playback tests are the evidence.
- Surface: `/ui/configuration` and `/ui/events` at 360x800, 390x844, 1280x800 and 1920x1080, in
  Chromium. Safari is not available in this container.
- Related: [recordings player defects](2026-12-13-recordings-player-defects.md),
  [events review](2026-12-14-events-review.md), the
  [field component](../design/components.md#fieldset-and-field), and
  [ADR 0048](../adr/0048-owner-configuration-plane.md).

The owner reported five defects from the appliance. This change fixes reports 1 to 3 and checks
report 4. Report 5 is the other worker's player fix and report 6 is the clamp landed by
`recordings-clamp`; both are cross-referenced rather than duplicated here.

| # | Report | Disposition |
| --- | --- | --- |
| 1 | A checkbox or radio is detached from its label at wide widths in Safari. | Fixed in `ui/static/bittern.css`; Chromium assertion added. |
| 2 | The Configuration time zone is a free-text field with a datalist, not a list. | Replaced with a native `<select>` over the full IANA list. |
| 3 | The Events filter row wraps: the day field fills the row and Show events drops below it at desktop width. | Fixed with a fixed day control at 640 px and wider; the same stack remains at phone width. |
| 4 | The Events lede and empty-state card may be stranded against a very wide edge at 1920. | Checked; the reading measure holds and no CSS change was needed. |
| 5 | Recordings playback: the bar was a barcode, a still frame claimed to play, the clocks disagreed, and the controls ate the picture. | Other worker. See [the recordings note](2026-12-13-recordings-player-defects.md). |
| 6 | A time outside a day's recordings rendered "That time is outside the recordings" with no player. | Fixed in `recordings-clamp`; see section 5. |

## 1. The control gap

- Evidence: `.field input` set physical `width: 100%` and
  `max-width: calc(var(--measure-control) - var(--space-32))`. The checkbox and radio rule set only
  logical `inline-size`, `block-size` and `max-inline-size`. The owner's Safari screenshot shows a
  wide box with the native glyph centred and the label text at the far edge.
- Diagnosis: the text-field rule and the control rule describe the same box with different
  properties. A browser that resolves the cascade per property rather than mapping the logical
  aliases keeps the physical `width: 100%` and `max-width`, so the 24 px logical size loses. The
  control stretches, the glyph centres in the stretched box, and the flex label puts its text after
  the wide control.
- Fix: the checkbox and radio rule now sets `width`, `height`, `min-width` and `max-width` to
  `--touch-target-min` (24 px), adds `flex: 0 0 auto`, and the wrapping label uses
  `justify-content: flex-start` with the existing 8 px `gap`. The rest of the form is unchanged.
- Why physical properties: the physical declarations are the ones the `.field input` rule already
  sets, so the later, more specific control rule now overrides them in every cascade. The logical
  aliases are removed rather than kept beside them, so no browser has to choose between two
  representations of the same box.
- Safari cannot be tested here: the container has Chromium only, and there is no Safari or WebKit
  runtime. The Chromium check prevents the regression in the engine available; the physical
  declarations are the reason the Safari path changes.

## 2. The time zone select

- Source: [`defaults/timezones.txt`](../../defaults/timezones.txt), generated from tzdata 2026f by
  [`agent/scripts/generate-timezones.sh`](../../agent/scripts/generate-timezones.sh). It holds 484
  sorted IANA names, including `UTC` and the common links an owner may have stored, for example
  `US/Eastern`.
- Change: the Configuration field is a native `<select name="timezone">` with the stored zone
  selected. The handler builds the option list from the embedded defaults, sorts it, and marks a
  stored value that is valid but absent from the list as `<value> (not in the list)` and keeps it
  selected instead of dropping it. A blank stored value selects `UTC`.
- Contract: the form still posts one IANA string and `appliance.yaml` still stores
  `identity.timezone`; the schema version and the JSON Schema are unchanged. Server validation is
  unchanged apart from the select-appropriate message "Choose a time zone Bittern knows".
- Test: every option passes the existing `timezone.Validate`; the list is sorted, has no duplicate,
  and contains UTC and the fixture zones. The rendered page has no datalist and selects the stored
  zone.

## 3. The Events filter row

- Evidence: `.events-filter-field` used `flex: 1 1 auto`, so the day field grew to its control
  measure and pushed Show events onto the next line at desktop width.
- Fix: the field is `flex: 1 1 100%` and stacks at phone width; at `min-width: 40rem` it is
  `flex: 0 0 calc(var(--measure-control) / 2)`, a 256 px day control, with the button still
  `flex: none` beside it. The route, the `day` parameter, the GET form and the events data are
  unchanged, and the form works with JavaScript disabled.

## 4. The wide card read

At 1920 the lede and the empty-state card text keep the `--measure-prose` measure (65ch); the card
stays full width and its content starts at the card's own gutter. The browser shell check asserts
the measure at 1280 and 1920, and the screenshots show no text stranded at the far edge. No CSS
change was needed.

## 5. The recordings clamp

- Report: on a day whose recordings end at 09:27, `?day=<day>&at=19:00` rendered "That time is
  outside the recordings" with no player. A day change that carried a stale time reached the same
  dead end.
- Fix: the out-of-day card is replaced by a boundary clamp. The nearest recorded minute opens, a
  notice names the requested and opened minutes, and the readout, time field and rail show the
  minute actually opened. A retained day with no recordings keeps its named empty state. The
  [patterns](../design/patterns.md) text and the [flows](../design/flows.md) row describe the
  clamp.
- Evidence: the Go cases for the first, last and in-range minutes and the empty day, and the
  `out-of-day` browser case at four widths.

## Browser evidence

New assertions in `tests/browser/check.mjs`:

- `/ui/configuration`: every checkbox and radio is at most 32 px wide, and the label text edge is
  within 24 px of the control's right edge. The run measured 13 controls, widest 24 px, farthest
  label gap 8 px at 360, 390, 1280 and 1920.
- `/ui/events`: at 640 px and wider the day control and Show events share a row and the day field is
  at most 512 px wide; below 640 the button is below the field. The run measured a 256 px field at
  1280 and 1920 with the button top at 280 px and the field bottom at 330 px, and a 294/324 px field
  at 360/390 with the button below it.

Screenshots read at 360x800, 390x844, 1280x800 and 1920x1080, including the four Configuration
`-expanded` images: `configuration-*.png`, `configuration-*-expanded.png`, `events-*.png`,
`events-no-javascript-*.png` and `events-outside-retention-*.png`. The recordings clamp is read in
`recordings-out-of-day-*.png`.

## Checks

- `PATH=/usr/local/go/bin:$PATH make check`: pass.
- `make ui-test`: pass.
- `make design-check`, `make style-check`, `make link-check`: pass.
- `make ui-browser-check`: pass, 0 failures, 8 pre-existing advisory warnings on the Live camera
  selector.
