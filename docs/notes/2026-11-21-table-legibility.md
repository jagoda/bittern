# Table legibility at phone width

- Date: 2026-11-21
- Status: fixed. `make ui-browser-check` reports 0 failures and 0 warnings.
- Applies to: `ui/static/bittern.css`, `ui/templates/status_panel.html`,
  `ui/templates/network.html`, and every table on the status and wizard network pages.
- Related: [design conformance F13](2026-11-21-review-design-conformance.md#findings),
  [table and table wrapper](../design/components.md#table-and-table-wrapper),
  [tokens](../design/tokens.md), [changelog v0.15](../design/CHANGELOG.md).

## Finding

`status-ready-360x800.png` showed `genera ted`, `carries the genera ted header`, and `na tive
checks` in the configuration file checks table. `overflow-wrap: anywhere` on every `th` and `td`
broke ordinary words because the three columns were compressed into the 294 pixel content width of
the card at 360. The same wrapper had no `tabindex`, role, or accessible name, so once a table
overflowed a keyboard user could not scroll it (F13, latent at the measured widths before this
change).

## Fix

| Layer | Rule |
| --- | --- |
| Words | `th` and `td` use `overflow-wrap: normal`. A cell whose whole value is a path, address, UUID, or digest gets `.break-token`, the only rule that permits a break inside a value. |
| Width | A table that compares three or more columns gets `.table-wide` and `min-inline-size: var(--measure-table)`, 32rem. It scrolls inside `.table-wrap` instead of squeezing a column. Two-column tables keep their fluid width because their values fit at 360. |
| Keyboard | `.table-wrap` renders `role="region"`, `tabindex="0"`, and `aria-labelledby` pointing at the table's caption. The three-column status wrapper scrolls to its last column; the page itself stays at `scrollWidth` 360. |

Tables affected: configuration problems, configuration file checks, status network connections,
and the wizard network connections. The wizard review and camera pages contain no table.

## Measurements at 360 by 800

| Screen | Before | After |
| --- | --- | --- |
| Status, ready | 3809 | 3585 |
| Status, failed | 3314 | 3242 |
| Status, degraded | 3857 | 3633 |
| Status, updating | 3833 | 3609 |
| Wizard network | 1183 | 1183 |
| Wizard review | 2585 | 2585 |
| Cameras | 830 | 830 |

The status pages get shorter because the message column no longer wraps every two or three
characters. The render-checks wrapper measures 294 by 318 with a 512 pixel table inside; it scrolls
218 pixels to the last column. Every ordinary word fits its cell. The only line break inside a token
is at the hyphen in the check name `native-checkers`, a normal break opportunity rather than a
mid-syllable break.

## Verification

- `make ui-browser-check`: 0 failures, 0 warnings at 360x800, 390x844, 1280x800, and 1920x1080.
- `make design-check`, `make ui-test`, and `make check` pass; the routes test asserts every table
  wrapper is a named, focusable region.
- Keyboard focus on each wrapper draws the 3px focus ring at 3px offset, and the wrapper scrolls to
  reveal its last column.
