# browser

`tests/browser/` is the opt-in Playwright check for the responsive Bittern UI. It loads every
owner-facing route in a real Chromium layout engine at two phone widths and two desktop widths, fails
on page-level horizontal overflow, an unreachable control, an overlapped control, a visible image
outside the viewport, or a control below its role's touch target, and writes one full-page screenshot
per route and width. The screenshots
exist for the agent implementing a change to read at every width before human review, not only for a
human reviewer; the assertions still measure the viewport. The decision and its boundaries are
in [ADR 0025](../../docs/adr/0025-browser-check-for-the-responsive-ui.md).

This check is not part of `make check`, `make test`, `make schema`, `make style-check`,
`make link-check`, or `make ui-test`. It needs Node, a downloaded browser, and network access once
to install them, so it stays a deliberate developer step.

## Provision

The check is pinned to one pair: Playwright selects the Chromium revision, so there is no second
version to keep in step. The current pair is:

| Component | Version |
| --- | --- |
| Node.js | 24.22.3 |
| npm | 11.19.1 |
| `@playwright/test` | 1.65.1 (exact, no range) |
| Chromium revision | 1255 |
| Chromium build | 159.0.8154.6 (Chrome for Testing) |

From the repository root:

```sh
cd tests/browser
npm ci
npx playwright install --with-deps chromium
```

`--with-deps` installs the system libraries and needs root or passwordless sudo. The browser lives
in the container or user cache, so a recreated development container provisions it again. To change
the pair, update `package.json`, run `npm install` to refresh `package-lock.json`, install the new
Chromium, update this table, and run the check in the same change.

If Node, the package, or the browser is missing, `make ui-browser-check` fails with the exact
missing fact and the command above instead of a stack trace.

## Run

```sh
make ui-browser-check
```

The target builds `bitternd` into the gitignored `build/browser/`, then the harness starts it with a
throwaway config, secrets file, auth state, and state root. The daemon runs on two loopback ports
with `--ui --ui-mock --ui-insecure-http`; `--ui-mock-apply` lets the preview wizard finish its apply
page without writing any system file. The harness completes the real setup and login flow, walks
`routes.json`, and removes the temporary root on exit.

The kiosk checks start additional throwaway daemons with `--kiosk-listen` on a free loopback port and
a real TLS certificate generated on the fly with `openssl` (a test-only prerequisite for that part
of the check). They walk the kiosk setup page with its QR block and on-screen keyboard, the live-only
viewer, mouse-only sign-in through the on-screen keyboard, the full admin UI after sign-in and the
logout return to the viewer, at all four widths. The screenshots are
`kiosk-setup-<width>x<height>.png`, `kiosk-live-...`, `kiosk-login-...`,
`kiosk-admin-live-...` and `kiosk-admin-status-...`.

Screenshots go to `build/ui-screenshots/` and nowhere else, named
`<screen>-<width>x<height>.png`. A screen whose loaded page contains a closed `<details>`
disclosure also gets `<screen>-<width>x<height>-expanded.png`, written after the default state has
been measured, with every closed disclosure opened. The `-expanded` image is written only when at
least one disclosure opens; a page with no disclosures, or with every disclosure already open, gets
none. Each image is a full-page capture (`fullPage: true`): the whole document at that viewport
width, however tall it is, with no scaling, cropping, or tiling. The default image for a screen is
written before that screen's assertions run, so a failing screen still leaves its screenshot. The
expanded image is a review artifact only: the assertions still measure the default state at the 360
by 800, 390 by 844, 1280 by 800, and 1920 by 1080 viewport, never the expanded state or the
full-page image. A disclosure that throws or disappears while opening produces a warning for that
screen and never fails the check. That directory is already covered by the repository's `/build/`
ignore rule. No screenshot is committed while [OQ-28](../../docs/open-questions.md) is open.

## Actions

An entry may also name `actions`, an ordered list of interaction steps to run after the page loads
and before its screenshot. Each step has an `action` name and a CSS `selector` for the first matching
element:

| Action | Fields | Effect |
| --- | --- | --- |
| `click` | `selector` | Clicks the first element matching the selector. |
| `fill` | `selector`; `value` | Fills the first matching input with the string value, used by the recordings time-entry case. |
| `select` | `selector`; `value` | Selects one option in the first matching select, used by the recordings speed case. |
| `choose` | `selector`; `value` | Selects one option in a pane's camera chooser and waits for the page load the change submits. |
| `submit` | `selector` | Clicks a submit control and waits for the page load it causes, including a round trip back to the same URL. |
| `wait` | `selector`; optional `state`; optional `decoded` | Waits for the first element to reach `state` (`attached`, `detached`, `visible`, or `hidden`; default `visible`). With `decoded: true` it then waits for the element to be an `img` that is `complete` with `naturalWidth > 0`. |
| `pause` | `selector` | Runs the recordings pause check: it waits for a pane to settle, clicks Pause and records the held cursor for the entry's assertions. |
| `pause-opening` | `selector` (the Pause button) | Clicks Pause while the recorded panes are still opening, then waits for the transport word "Paused"; used by the opening-pause case. |
| `seek` | `selector` (a minute link) | Follows Back 1 minute or Forward 1 minute and waits for the `at` query to change; used by the back-minute case. |
| `scrub` | `selector`; `offset` | Moves the range by `offset` seconds and dispatches `input` without settling it, so the screenshot is the scrubbing state. |
| `cookie` | `selector` (validated but unused); `name`; `value`; optional `path` | Sets a first-party cookie and reloads, used to read a saved wall layout. |

The screenshot is written after every action succeeds, so a failed action leaves no image for that
screen and fails the check. An unknown action, unknown wait state, missing selector, or timeout is a
failure that names the entry and step; nothing is skipped. This list exists to reach a state that
only appears after interaction, not to become a general test framework.

The camera list with a test picture taken is the first screen to use it. The `picture-taken` entry
clicks `Test picture` on `/ui/cameras`, waits for `img[data-picture-image]` to become visible and
decoded, then captures and measures that state as `cameras-picture-taken-<width>x<height>.png`. The
`-expanded` capture still applies.


## Recordings checks

`tests/browser/recordings.mjs` walks twenty-four recordings variants at the four widths: the
default recorded day, a retained empty day, a typed minute, playing, a 2x speed selection, a starved
picture, back one minute, the media end, paused, scrubbing, a four-camera gap, a one-camera gap
from the saved layout, a minute gap, a stalled segment, a pause during opening, a rejected play, a
clamped out-of-day minute, outside retention, media unavailable, no JavaScript, a layout change, a
camera change, a two-camera wall with spare cells, and a sixteen-slot wall with one visible pane. A
separate daemon with only the two fixture cameras runs the two-camera wall check itself, because
the auto layout's spare cells are a property of the inventory; it writes
`recordings-two-cameras-1280x800.png`.
It checks the day, time, transport, rail and wall order; that the Speed select is labelled, offers
1x, 1.5x and 2x and starts at 1x; that playback advances at 1x in real time and presents frames,
and that selecting 2x plays at 2x, changing to 1.5x does not seek, and pause and resume keep the
chosen rate; that the coverage is one track inside the
rail, with hourly cells, a fill and no stroke, no second timeline or legend, and a real gap cell in
the one-camera case; that the readout follows the last presented frame's media time after load and
after the back-minute seek, that `currentTime` advances while Playing, and that a starved picture is
named "Picture not keeping up" with its observed rate while the readout holds; that the media end
holds the last frame and offers Play again; that a failed play names "The
browser could not start the recording." in the status and the alert; that the picture is not
selectable or draggable, is keyboard reachable after its first frame, keeps its accessible name and
toggles the transport on a click; that the controls start the picture within 40 percent of 1280x800
and the 360x800 picture is at least square; that the coverage twistie is gone, one bounded coverage
line and its `Open events` link are below the picture, and the degraded band is below the picture;
that a layout change and a camera change keep the minute through the server round trip; that a
sixteen-slot wall makes recorded media requests only for its visible occupied panes; that a
two-camera wall shows placeholder cells, a chooser per visible pane and the layout picker; that a
real pointer click on a pane's camera glyph focuses its native select; the viewer-local time note;
the default-day landing and the empty-day copy; the typed minute's canonical `at` redirect; the
bounded union line
across all cameras; the gap and camera-unavailable pane sentences; the degraded band and its Open
cameras action; the stalled and rejected-play named states, with no black video box and no
"Opening" word; the no-JavaScript surface (day and time controls, readout, one Open, the JavaScript
sentence, Live; no rail, transport or wall); the saved one-pane layout and its rail gap; and the
pause URL. Each player-bearing case also reads `data-playback-engine` and prints a `NOTE` line with
the recorded player paths, so the run states whether Chromium used hls.js or native HLS.

Every page that carries a time note is also checked: the note names `Europe/Stockholm`, and every
visible `time[data-local-time]` keeps a UTC `datetime` while its text is no longer the UTC fallback.
The browser contexts run with `Europe/Stockholm`, so every screenshot shows the viewer-local
conversion rather than the container's own zone. The fixture's recorded day is anchored to that local
zone and its local midnight instants, including a 23 or 25 hour daylight-saving day. The
no-JavaScript context deliberately has no time-zone cookie, so its screenshots show the visible UTC
fallback.

## Live wall checks

`tests/browser/live.mjs` runs after the route walk on its own daemon with a fixed four-camera
inventory. Two cameras report distinct main and sub profiles, so the per-pane stream glyph group has a
real choice; the other two report one stream and must show one glyph and the reason. The wall checks
also read the layout icons, a layout, quality and camera change in place, the full-screen hint,
refusal, Escape and swipe exits, the sixteen-pane placeholder wall with two cameras, the compact pane
overlay at 360 and 1280, the video-click dismissal, and the shown and hidden overlay for every layout
at every width. The checks stub `WebSocket`, `MediaSource`, the media element and
`getVideoPlaybackQuality()`, so every player state and a synthetic frame-drop sequence can be walked
without a camera or go2rtc.

The eight player-state checks walk connecting, playing, stalled, reconnecting, offline, unsupported,
session ended and switching on the single-camera route, and the playing case swaps the camera-state
fragment and asserts the player node, its state and its video survive. Every case asserts the player
and video are outside an `hx-*` ancestor.

The wall checks are:

| Check | What it proves | Artefacts |
| --- | --- | --- |
| Class prior | `data-device-prior` is 4 below 44rem, 8 from 44rem, and 16 at 80rem and above, and the capacity starts at the prior | Four widths plus 900px |
| Six layouts at four widths | The server pane count, the panes fill the wall, no page or container overflow, and the pane rectangles are adjacent within the one pixel gap with no overlap, measured in normal and full screen. The shown and hidden overlay is captured for each layout. | `live-wall-<layout>-overlay-<width>.png`, `live-wall-<layout>-<width>.png` and `live-wall-<layout>-full-<width>.png` |
| Overlay | Hidden and inert on boot, `pointer-events: none` and click-through, revealed by pointer movement, a key press, a tap and focus, hidden after three seconds, focus suspending the hide, Tab to the first stream glyph and Shift+Tab to the last control | `live-wall-overlay-360x800.png`, `live-wall-overlay-1280x800.png`, `live-wall-overlay-hidden-1280x800.png` |
| Compact controls | Three stream glyphs with accessible names, a camera glyph with an accessible name, a selected check glyph and a non-colour border, and a shown overlay no larger than 30 percent of a sixteen-pane cell at 360 and 1280 | `live-wall-compact-16-360x800.png`, `live-wall-compact-16-1280x800.png` |
| Click dismissal | A shown pane and wall overlay, a click on the video, both hidden, the same player still playing, and the URL unchanged | `live-wall-click-dismiss-1280x800.png` |
| No JavaScript | The overlay is visible, the layout picker is seven submit buttons with one pressed, and the pane control is a real form | none |
| Manual quality | A manual main choice survives a demotion-pressure sequence, a camera status poll and a layout change | none |
| Capacity hysteresis | The shipped model from a synthetic sequence: two windows of evidence before the first demotion, one pane per twenty seconds, a deterministic result, promotion only after 300 quiet seconds plus the 60 second window, no action in the 0.5 to 2 percent dead band, and manual panes never demoted | none |
| Snapshot panes | A manual snapshot pane opens no media session and its picture refreshes after fifteen seconds | `live-wall-snapshot-1280x800.png` |
| Keyboard | One pane tab stop, arrow keys by geometry, Home and End, Escape leaves full screen and hides the overlay | none |

Eight large-stream checks then run 1920x1080 and 3840x2160 at all four widths and assert the pane
geometry is unchanged when metadata arrives.

`tests/browser/routing.mjs` runs the three device states at all four widths on fresh daemons: an
uninitialized device with cameras, an initialized device with no camera, and an initialized device
with cameras. Each case asserts the gate is setup or sign-in before any content, then the landing is
`/ui/wizard`, `/ui/status` or `/ui/live`. Two more checks prove a requested `next` target wins over
the default and that removing the last camera changes the next visit's landing to status. The
landing screenshots are `landing-<state>-<width>.png`.

`tests/browser/qemu-live.mjs` is the host-side QEMU assertion. It signs in to the forwarded
appliance, opens the authenticated live grid, waits for the four stored tiles and for both applied
virtual cameras to report playing at 1920 by 1080, asserts the guest document has no horizontal or
vertical overflow, and writes `build/qemu/logs/<run>/live-view.png`.

## What is checked

The viewport list is provisional under [OQ-26](../../docs/open-questions.md) and
[OQ-27](../../docs/open-questions.md):

| Name | CSS pixels |
| --- | --- |
| phone-narrow | 360 by 800 |
| phone | 390 by 844 |
| desktop | 1280 by 800 |
| desktop-wide | 1920 by 1080 |

The manifest has 90 screens from 24 routes, so each run checks 360 route-width screens and writes
360 default full-page screenshots, plus an `-expanded` copy for each screen with a closed
disclosure. Four fresh daemons add one status install-in-progress screenshot per width, so the
review set is 364 images; the kiosk, routing and two-camera checks add their own named screenshots
described above. The `landing` field on the wizard, live and status entries records which device state
treats that screen as its default; the routing checks above use the same three states. Thirty-seven
status variants cover the five overall states, the update card, the typed update start failures, the
recovery states, and the failed and rolled-back apply banners: factory baseline with an offered
update, up to date, update available, installing, failed, rolled back, offline, rate limited, a
failed check, and the update start failures. The `live` `nine-tiles` variant sets the saved layout
cookie and reloads, so the nine-pane wall and its empty-pane controls appear at every width. The
`live-refresh` variant opens Technical details, focuses
its summary, marks a table scroll region, and waits for two real update-card polls. It then aborts
the fragment request, asserts the disclosure, focus, scroll, and card content are unchanged, and
writes `status-live-reconnect-<width>x<height>.png` with the reconnecting notice visible. A separate
fresh daemon per width clicks Check for updates and then Install update, asserting the URL, a page
marker, the navigation count, one card with no page-level structure inside it, and the progress card.
It writes `status-update-install-<width>x<height>.png`. The rollback confirmation has a target and a
no-target variant.
Each form factor has two sizes so a layout that only breaks at one end of
its range is caught: two phone widths for the narrow end and two desktop widths for the wide end.
The 360 width is the BIT-020 scope floor and the 390 width is the current acceptance width.
Measuring both is evidence for [OQ-27](../../docs/open-questions.md), not a decision between them.

For every route and width the harness asserts, against that width's viewport:

- `document.documentElement.scrollWidth <= window.innerWidth + 1`.
- The page shell fills the viewport width, with only the layout gutter as inset.
- At 1280 and 1920, every prose block stays within its `--measure-prose` or `--measure-hint` value.
- Every visible link, button, input, select, textarea, and non-negative tab target can be scrolled
  fully into the viewport and can be focused.
- The centre of every such control is the control itself, or a descendant, rather than another
  element covering it.
- A control below its role's touch target fails. A control in the 24 floor role that reaches 24
  but not 44 warns instead of failing. The rule is [touch targets by role](#touch-targets-by-role).
- Every visible image is decoded and its rendered box has non-zero width and height and fits inside
  the viewport after scrolling to it. An image is a replaced element, so it is measured separately
  from the controls.

The live-refresh screen additionally asserts that two real polls keep the open disclosure, the
focused summary, the table scroll position, and the table wrapper in place. It aborts the fragment
request to prove that a lost poll shows the reconnecting notice without replacing the card. These
are behaviour checks, not markup checks.

A skip link that is deliberately off-screen until focused is measured after focus brings it into
view. An off-screen control that does not appear on focus still fails.

## Touch targets by role

The accepted rule is 44 by 44 CSS pixels for an interactive control in a navigation, an action row,
or a whole-row target, and 24 by 24 as the hard floor everywhere else, including a link inside a
sentence. Hit area counts and visual size does not: a control in its own wrapping `<label>` is
measured by the label, because clicking anywhere on the label activates the control.

The roles live in one rule list in `assertions.mjs` (`TARGET_RULES`, with `FLOOR` as the fallback).
An element that matches more than one role takes the first match, and every 44 role is listed before
the floor, so a control that matches both a 44 role and the floor gets 44. The same role block is in
`ui/static/bittern.css`.

| Role | Target | Selector hooks |
| --- | --- | --- |
| navigation | 44 by 44 | `nav`, `[role='navigation']`, `.site-header`, `.action-links`, `.page-links` |
| action row | 44 by 44 | `.form-actions`, `.camera-actions`, `.candidate-actions`, `.discovery-actions` |
| button | 44 by 44 | `button`, `.button`, `[role='button']`, `input[type='submit']`, `input[type='button']`, `input[type='reset']` |
| whole-row target | 44 by 44 | `label.candidate-row`; the label is the hit area |
| inline (floor) | 24 by 24 | everything else, including links inside prose |

A failure names the role and the measured size, for example `a "Refresh now" is 99x32, below the
44x44 navigation target`. A control in the floor role between 24 and 43 warns instead, so an inline
prose link stays visible as advisory without failing the run. The current templates have no inline
prose links, so a clean run reports 0 failures and 0 warnings across the 360 route-width screens; the
state links and every back link are in a 44 role.

`routes.json` covers every `Responsive` row in `agent/internal/ui/routes.go`, plus all five status
states. The `cameras` route has a `picture` variant that previews the test picture in `--ui-mock`, a
`picture-taken` variant that clicks `Test picture` and captures the loaded image, and the
`camera-picture` route loads the image endpoint directly. Each entry names the route, the concrete
path, the auth flow (`setup`, `guest`, or `auth`), and any wizard preparation (`cameras`,
`review`, `started`, or `applied`).

The Go test in `agent/internal/ui/ui_browser_manifest_test.go` fails when a responsive route is
missing from the manifest or the manifest names a route that is not a responsive entry. Regenerate
it with:

```sh
cd agent && go test ./internal/ui -run TestBrowserRouteManifest -update
```

The `-update` flag is shared with the generated route table in `ui/README.md`.

## Limitations

This is Chromium only, at fixed viewports. It does not test Firefox or WebKit, real touch input,
device pixel ratio, dynamic viewport units, browser zoom, the self-signed TLS interstitial, or
whether a physical camera can scan the setup QR. It is not a pixel-diff tool; a green run is
geometry evidence, not a substitute for looking at the full-page screenshots. The browser check does
not run in CI and is not a release gate.
