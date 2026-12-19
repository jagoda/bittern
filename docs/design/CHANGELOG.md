# Design system changelog

- Date: 2026-12-19
- Status: Accepted; v0.38 current. The tokens, fact rows and component variants from v0.1 to v0.5 are
  implemented in `ui/static/bittern.css` and the templates; the v0.3 flow layer is binding from v0.6,
  when [ADR 0027](../adr/0027-flow-layer-above-patterns.md) was accepted with amendments P1 and P3.
- Applies to: every change to a token, a component, a pattern, a flow, or a rule in
  [README.md](README.md), [tokens.md](tokens.md), [components.md](components.md),
  [patterns.md](patterns.md), [flows.md](flows.md), or [professional-test.md](professional-test.md).
- Process: [evolution.md](evolution.md) defines the change classes and the evidence bar.
  [review.md](review.md) defines the review that a change passes before it is recorded here.

The changelog records what changed in the design system, when, why, and on what evidence. It is
not a second tracker and it is not a release note for the appliance: the note is the evidence, the
ticket owns the fix, and the ADR owns the decision. This file answers "what did the system look
like at vN, and why is it different now".

Versions are internal to the design documents. Bittern does not publish a package and has no
second consumer, so there is no SemVer promise, no changeset tooling, and no codemod. A version is
a date-stamped batch of class changes; the date is how it maps to an app release.

## v0.38: 2026-12-19

- Class: pattern implementation
- What changed: the [Recordings](patterns.md#recordings) pattern adds PB21. The single transport
  row gains a labelled native `Speed` select with `1x`, `1.5x` and `2x`; every new view starts at
  1x, and changing speed uses the native media element rate on every pane without seeking, pausing
  or replacing the presented-frame media clock. Pitch stays preserved where the browser
  supports it, and the hls.js VOD buffer is bounded with played media evicted.
- Why: the owner reported playback still slower than real time. The browser measurement in
  [the playback rate note](../notes/2026-12-19-recordings-playback-rate.md) showed the page and
  agent proxy run at 1.000x on healthy fixtures; the lag is client decode and presentation
  starvation, when the media clock keeps running while the main-profile picture cannot keep up.
  The Speed control was requested separately and the default has to stay smooth 1x.
- Evidence: [the playback rate note](../notes/2026-12-19-recordings-playback-rate.md), the Go
  template and script contract cases, the browser `speed` case and the 1x wall-to-media and frame
  assertion in the playing and back-minute cases, and the four-width browser run.

## v0.37: 2026-12-17

- Class: pattern and corrected field behaviour
- What changed: the [Recordings](patterns.md#recordings) rules PB15 and PB16 now make the readout
  follow the last frame the browser presented, not the media clock on its own, and name a starved
  picture as its own state. The pane says the picture is not keeping up and gives the observed rate,
  the transport word says "Picture not keeping up", the last frame stays visible, and the load is not
  treated as failed. A buffering stall, a failed load, an incompatible codec and the end of the
  recording keep their own sentences. The browser case `recordings-starved` freezes the frame report
  while `currentTime` advances, and the clock assertion compares the readout with a presented frame's
  media time instead of repeating `mediaStart + currentTime`.
- Why: the owner's `Screenshot_2026-12-17_08-32-57.png` showed "Playing 05:49" beside a frame whose
  burned-in clock read 05:47:29, about 91 seconds of media clock ahead of the picture. The fixture
  measured 10 presented frames per second at 1x in the harness, so the page cannot produce the
  reported 1/30 crawl; a frozen frame report with a running clock reproduces the symptom and the page
  on HEAD kept saying "Playing". The product remedy for the starvation at its source is a playable
  recorded profile or a transcode ([OQ-53](../open-questions.md#register)), not a player trick.
- Evidence: [the starved picture note](../notes/2026-12-17-recordings-starved-picture.md) with the
  measured table, [OQ-46](../open-questions.md#register) for the counter question, the four-width
  browser run (0 failures, including `recordings-starved`, `recordings-playing`,
  `recordings-paused`, `recordings-seek-back` and `recordings-time-entry`), and the Go checks. The
  `recordings-starved` case fails against `edc323b` and passes here.

## v0.36: 2026-12-15

- Class: component and pattern
- What changed: the Recordings pattern's coverage disclosure is gone. The merged union is one
  bounded line below the picture ("Recorded coverage 08:00 to 11:00, 3 hours."), naming at most
  three spans and then "and more", with an `Open events` link for the visible day; PB13, PB17 and
  PB20 state it. The [recordings wall](patterns.md#recordings) reuses the live wall's per-pane
  camera chooser and its six-layout picker, built from the existing live pane and overlay markup and
  classes, with a server round trip that returns to the same canonical recordings URL and minute.
  The layout picker sits below the wall rather than over it, because the recorded wall is square at
  phone width and a floating bar would cover the pictures and their choosers, above the 30 percent
  overlay budget in [the live player island](components.md#live-player-island). The camera chooser
  keeps live's no-JavaScript "Use this camera" button in the markup and hides it once the change
  itself submits, so a pane overlay stays one glyph tall. The [time range and marked
  spans](components.md#time-range-and-marked-spans) anatomy loses the disclosure and gains the
  bounded coverage line.
- Why: the owner reported the disclosure as useless and its list as huge, could not find how to
  choose a different camera or show more cameras, and asked for the live wall's layout controls.
  PB13's text-restatement intent survives in one bounded line; alerts and detections are read on
  Events, so the wall no longer repeats them as rows.
- Evidence: the recordings browser cases at 360x800, 390x844, 768x1024, 1280x800 and 1920x1080 (no
  twistie, one coverage line, a layout change and a camera change that keep the minute, sixteen
  slots whose requests cover only visible occupied panes, and a two-camera wall with spare-cell
  placeholders and the layout picker); the Go coverage-line union and cap cases; and the recordings
  next-validator cases. The dated note is
  [the recordings wall parity note](../notes/2026-12-15-recordings-wall-parity.md). No screenshot is
  committed while [OQ-28](../open-questions.md#register) is open.

## v0.35: 2026-12-14

- Class: pattern implementation
- What changed: the Recordings pattern's out-of-day card is replaced by a boundary clamp. An
  explicit minute outside a day's recorded range opens the nearest recorded minute, the readout and
  the time entry show the minute actually opened, and a notice names the requested and opened
  minutes. A retained day with no recordings keeps the named empty state. PB2, PB4 and the state
  matrix now describe the clamp, and the recordings flow row matches.
- Why: the old card hid the player and dead-ended a real appliance report when a day change carried
  a stale time. The clamp keeps PB2's no-silent-replacement rule because the notice states both
  values, and PB3 keeps the readout on the media's actual minute.
- Evidence: the Go cases for the first, last and in-range minutes and the empty day, and the
  `out-of-day` browser case at four widths. No screenshot is committed while
  [OQ-28](../open-questions.md#register) is open.

## v0.34: 2026-12-14

- Class: component implementation correction
- What changed: the [field and fieldset](components.md#fieldset-and-field) checkbox and radio keep
  an explicit physical 24 px box (`width`, `height`, `min-width`, `max-width`) and `flex: 0 0 auto`,
  and their wrapping label is `justify-content: flex-start`. The events day filter stays on one row
  with its Show events button at 640 px and wider and stacks at phone width. The Configuration time
  zone is a native select over the checked-in IANA list in `defaults/timezones.txt`.
- Why: Safari resolved the physical `.field input` width over the logical checkbox and radio size,
  so the control became a wide box with the native glyph centred and the label at the far edge. The
  events field also grew by `flex: 1 1 auto` until the button wrapped below it.
- Evidence: [the config and events UI defects note](../notes/2026-12-14-config-and-events-ui-defects.md),
  the Chromium browser check at 360, 390, 1280 and 1920, and the Go configuration tests.

## v0.33: 2026-12-14

- Class: pattern
- What changed: accepted [ADR 0047](../adr/0047-event-review-and-review-bands-on-playback.md) and
  added amendment EV1, [the events flow](flows.md#the-events-flow-amendment-ev1).
  [flows.md](flows.md) gains the `/ui/events` map entry, the signed-in destination row, the header
  entry between Recordings and Configuration, three transition rows, the linkability row and the
  amendment section. The events list is day-scoped and newest first, plays a review item inline
  through the existing HLS range proxy, and draws hour-aggregated review bands on the recordings
  rail. [copy.md](copy.md#glossary) gains the owner term "Event" and "Events".
- Why: a new destination and a new transition set are a flow change under the pattern class, and the
  change adds a route, a review read through the agent and a marker layer on the existing rail. The
  ADR owns the destination, the media path and the bands; the screen pattern entry lands with the
  frontend change.
- Evidence: [ADR 0047](../adr/0047-event-review-and-review-bands-on-playback.md),
  [the events review note](../notes/2026-12-14-events-review.md),
  [OQ-62](../open-questions.md#register) to [OQ-65](../open-questions.md#register), and
  [BIT-024](../plan/implementation-plan.md#bit-024-event-list-and-review). The `/ui/events` surface
  landed on 2026-12-14 with the day list, the thumbnail proxy, the shared review read and the inline
  clip, and the recordings rail draws the review bands. The four-width browser run is the evidence;
  no screenshot is committed while [OQ-28](../open-questions.md#register) is open.

## v0.32: 2026-12-14

- Class: component and pattern implementation, corrected field and player behaviour, and pattern
- What changed: the recordings [time range and marked spans](components.md#time-range-and-marked-spans)
  now paints recorded coverage into the slider's own 8 px track as 24 hourly cells on a normal day
  (25 on a fall-back day), with a fill and no per-segment stroke. The second coverage bar, its caption, its Recorded/No recording
  key, its playhead and its SVG are removed. The fill layer is one SVG inside the track, not a
  second control: it takes no pointer events, sits behind the thumb, and contiguous cells touch.
  The [Recordings](patterns.md#recordings) pattern adds PB15 to PB18: the media element's position
  is the one clock, the transport follows media events and names a failed load, the picture is not
  selectable and is clickable, and the controls sit in one compact toolbar with the picture starting
  within 40 percent of 1280x800 and a square picture at 360x800. The exact ranges disclosure and the
  degraded band move below the picture. The [time display](patterns.md#time-display) pattern adds T9:
  a recorded readout derives from the loaded segment's start instant plus `currentTime`, not a
  wall-clock timer. `ui/README.md` records the player contract. The same version records
  [ADR 0048](../adr/0048-owner-configuration-plane.md) and made flows amendment S1, [the configuration
  flow](flows.md#the-configuration-flow-amendment-s1), binding. [flows.md](flows.md) carries the
  amendment without the provisional label, and its map entry, destination row, nav rule N6,
  transition row and linkability row are part of the accepted layer.
- Why: [the appliance run on `app-beta-00000f`](../notes/2026-12-13-recordings-player-defects.md)
  found four defects, not a style preference: the coverage bar was hundreds of one-pixel stripes,
  a stalled Safari picture still read "Playing" with a Pause button because the transport ran on a
  timer, the readout said 10:28 while the frame said 10:19:43, and the card and transport pushed the
  wall below the fold at 1280x800. Two earlier passes moved the spans and renamed the legend; the
  second bar was the defect. The owner configuration plane's schema version 4, migration and renders
  landed, so the flow that serves it is binding rather than a target.
- Evidence: the note's four diagnoses and the browser cases in `tests/browser/recordings.mjs`:
  a 24-cell unit case, the one-camera gap cells, readout and media agreement after load and after
  the back-minute seek, `currentTime` advancing while Playing, the named stalled/player-failure
  state, the picture click, the 40 percent budget at 1280x800 and the square picture at 360x800.
  The browser run at 360x800, 390x844, 1280x800 and 1920x1080 passed with 0 failures and wrote the
  screenshots read for this entry. Safari itself is not available in the container; the note says
  what the native-HLS choice is based on and how a reader can reproduce the stall. The configuration
  plane evidence is [ADR 0048](../adr/0048-owner-configuration-plane.md),
  [the config plane slice note](../notes/2026-12-14-config-plane-slice.md),
  [OQ-61](../open-questions.md#register), and
  [BIT-026](../plan/implementation-plan.md#bit-026-camera-detector-and-owner-configuration). The
  `/ui/configuration` surface landed on 2026-12-14 with the five curated settings and the
  camera-preserving applier; the four-width browser run is the evidence.

## v0.31: 2026-12-12

- Class: component and pattern implementation
- What changed: every browser-facing timestamp now uses one shared [browser time](components.md#browser-time)
  element and `ui/static/local-time.js`. The server renders the UTC instant in `datetime` and a
  visible UTC fallback; the browser replaces only the visible text with the viewer's IANA zone from
  `Intl.DateTimeFormat().resolvedOptions().timeZone`. The zone is carried in a first-party
  `bittern_ui_time_zone` cookie and is never an appliance setting. A new [Time display](patterns.md#time-display)
  pattern records T1 to T7: UTC in the data, viewer-local in the UI, one zone statement per page,
  explicit local-day instants for recordings, a visible UTC no-JavaScript fallback, and UTC in
  support bundles, log excerpts and exports. The recordings [time range and marked spans](components.md#time-range-and-marked-spans)
  keeps the minute rail from v0.29 and gains a visible "Recorded coverage" caption, Recorded and No
  recording keys, start and end time labels under the rail in viewer-local time, and a disclosure
  headed "Recorded coverage across all cameras". The coverage is the union of the displayed
  cameras' segment intervals, so overlapping coverage counts once and a span's duration is its
  merged interval length. The recordings day is the viewer's local day, sent
  as explicit `start` and `end` instants, so a daylight-saving day is 23 or 25 hours and the header
  and clips agree. The camera picture caption is a time element, and its alt text no longer repeats a
  timestamp.
- Why: the recordings page showed UTC while the clips belonged to a local day, the rail was an
  unlabeled coverage box, and an earlier hourly summary path summed overlapping cameras into
  impossible durations. An owner in another zone could not tell which day or minute they were seeing,
  and the disclosure could claim more recorded time than the window held.
- Evidence: the browser check runs at 360x800, 390x844, 1280x800 and 1920x1080 in
  `Europe/Stockholm`, and the no-JavaScript case shows the UTC fallback. The Go tests cover the UTC
  markup, the 23-hour spring-forward day, the 25-hour fall-back day, the explicit-instant query, and
  union coverage for overlapping, disjoint, full-hour, three-camera and out-of-day segments. The
  recordings fixture is anchored to local midnight. The recordings rail keeps the minute positions
  and media names from the 2026-12-09 correction.

## v0.29: 2026-12-09

- Class: component and pattern implementation, corrected field behaviour
- What changed: the [time range and marked spans](components.md#time-range-and-marked-spans) draws
  recorded spans and gaps at their real minute positions from the selected day's segments, with the
  range floor and ceiling aligned to whole minutes. The Recordings page adds a native time entry
  beside the day control, a retained empty-day state that is distinct from the outside-retention
  state, and a copied "up to" retention promise. The [Recordings](patterns.md#recordings) rules PB2,
  PB7 and PB10 record the newest-recorded-day landing, the day picker limit, and the time entry. The
  [live player island](components.md#live-player-island) recorded path keeps its loading line until
  real media readiness, retries a rejected muted play once, and names an opening or stalled failure
  rather than leaving a black pane.
- Why: a page that opened today and said "nothing retained" made a normal retention gap look like an
  empty appliance; a rail of equal hour cells could not show a minute-level span; and a manifest or a
  rejected play could leave "Opening" on a pane with no frame. Retention is a maximum, and the page
  must say that rather than imply continuous coverage.
- Evidence: [the recordings playback fixes note](../notes/2026-12-09-recordings-playback-fixes.md), the
  four-width browser run, the Go page and media tests, and the rechecked Frigate 0.18.3 media names in
  [the assessment](../research/frigate-assessment.md#recordings-and-playback-verified-2026-12-05).
  The browser cases now include the default recorded day, a retained empty day, a typed minute, a
  minute-level rail, a stalled segment and a rejected play.

## v0.30: 2026-12-09

- Class: pattern
- What changed: the status page renders a page-level apply outcome banner immediately after the
  overall summary: `.alert` for a failed attempt with no completed restore and
  `.notice notice-degraded` for a rolled-back attempt, with one Review configuration action at
  `/ui/wizard/review`. Technical details gains the apply state, the attempt time, and the raw
  reason. [patterns.md](patterns.md) adds S16 and the apply outcome state matrix; the status and
  degraded pattern state lists carry the two outcomes.
- Why: the status contract has carried `apply_failure`, `apply_failure_kind` and
  `apply_finished_at` since 2026-12-09, but no template rendered them, so a failed or rolled-back
  apply was invisible unless the owner found the wizard result page. The overall badge stayed
  `ready` because the previous applied generation was still running.
- Evidence: [the status apply drift note](../notes/2026-12-09-status-apply-drift-banner.md), the
  status page tests for failed, rolled back, absent detail, and absent time, and the four-width
  browser states `status-apply-failed-*` and `status-apply-rolled-back-*`.

## v0.28: 2026-12-05

- Class: component variant
- What changed: added the [time range and marked spans](components.md#time-range-and-marked-spans)
  component for [BIT-025](../plan/implementation-plan.md#bit-025-playback-and-recording-timeline): a
  labelled native range with a readout, a marker layer for the spans inside the range, a named
  disclosure that repeats those spans as text, a 44 band with a 24 thumb, and tabular numerals on the
  readout. The readout is the only precise value the page shows, the bounds are the data's bounds, and
  the step is the finest step the data proves.
- Why: the recordings page cannot promise a minute without a control that is honest about what a day of
  minutes can resolve, and no existing component carries a continuous axis. A plain slider restyled in
  the template would have hidden the two rules that matter, the real bounds and the readout, in one
  screen's markup.
- Evidence: [the recordings-first slice note](../notes/2026-12-05-recordings-first-slice.md), the
  decided media path in [ADR 0043](../adr/0043-recorded-playback-uses-frigate-hls-through-the-agent.md),
  and the page decision in [ADR 0044](../adr/0044-recordings-is-one-wall-with-one-time-cursor.md). The
  template and the browser cases landed on 2026-12-05: the recordings page renders the component, and
  `tests/browser/recordings.mjs` covers playing, paused, scrubbing, gap, one-pane gap, out-of-day,
  nothing retained, media unavailable and no JavaScript at four widths.

- Class: pattern
- What changed: added the [Recordings](patterns.md#recordings) pattern with rules PB1 to PB12, and the
  destination, entry, exit and `?day=&at=` linkability row in [flows.md](flows.md). The page is one
  wall with one time cursor, one transport, a day control limited to days that have recordings inside
  the retained window, and a rail that spans the day's first to last recorded minute. The glossary
  gains "Recording" with "Playback" recorded as an internal word
  ([copy.md](copy.md#glossary)).
- Why: the first recordings slice is a job no existing pattern covers, and the live view's rules
  describe live state and recovery, not a retained minute. The new pattern changes the route set and
  the agent's media contract, which is why it carries an ADR.
- Evidence: [ADR 0044](../adr/0044-recordings-is-one-wall-with-one-time-cursor.md), which quotes the
  [evolution](evolution.md#change-classes) decider rule that requires it, and
  [the slice note](../notes/2026-12-05-recordings-first-slice.md) for the scope split and the known
  limits. PB4's nearest-minute sentence and PB5's stream glyphs are deliberately not promised in this
  slice; [BIT-047](../plan/implementation-plan.md#bit-047-nearest-recording-lookup) owns the first.

## v0.27: 2026-11-29

- Class: pattern implementation and copy
- What changed: the status update card gains a "cannot install" state. It says in plain words that
  the appliance's installer is too old for the release, states that nothing changed, names the
  current preparation kit as the remedy, and offers no install action. The glossary gains "installer"
  and "preparation kit" as owner terms. See [patterns.md](patterns.md#status-page) S9 and
  [copy.md](copy.md#glossary).
- Why: a device whose installer could not perform a release reported the refusal as a failed check,
  so the card said it could not read the update list and gave the owner no next step. The type is
  useful only if the owner can name it and act on it.
- Evidence: [the installer compatibility floor note](../notes/2026-11-29-installer-compatibility-floor.md).
  The browser check reads the refusal at four widths, and the update and UI tests assert the copy,
  the absent install action, and the preserved check record.

## v0.26: 2026-11-28

- Class: pattern and flow implementation
- What changed: the status update card gains a recovery state for a stuck update. The state names
  the problem and one action, hides check, install, and rollback while it stands, and links to a
  confirmation destination at `/ui/status/updates/recovery` that states the effect and what is not
  touched. The result reports recovered, started, or still stuck with the reason. See
  [patterns.md](patterns.md#status-page) S15 and [flows.md](flows.md).
- Why: the first stranded update helper could only be cleared with a root shell. A failure that
  needs a shell to escape is a product defect.
- Evidence: [the self-service update recovery note](../notes/2026-11-28-self-service-update-recovery.md).
  The browser check reads every recovery state and the confirmation at four widths, and the update
  tests cover detection, the live-transaction refusal, quarantine, the active-bundle recovery, and
  the untouched state root.

## v0.25: 2026-11-28

- Class: component and pattern implementation, corrected field behaviour
- What changed: a pane overlay is now one short current-stream word, three 24 by 24 stream glyphs
  with accessible names and a selected check glyph, and one 24 by 24 camera glyph. The shown overlay
  stays within 30 percent of a sixteen-pane cell at 360 and 1280. A click that starts on a shown video
  dismisses that pane's overlay and the wall overlay without touching playback, a click elsewhere on
  the wall dismisses the wall overlay, and a click that starts hidden still reveals the controls. The
  status update card's check and install forms answer in place with the whole card, so progress
  appears where the action was and the page does not navigate. See
  [patterns.md](patterns.md#live-view) LV5 and LV16, [patterns.md](patterns.md#status-page) S10 and
  S14, and [components.md](components.md#live-player-island).
- Why: the second real-hardware run found the per-pane text stack still too large to read as a
  control on a sixteen-pane phone, a click on the picture did not clear the controls, and installing
  from status reloaded the page and lost the card's place.
- Evidence: [ADR 0039](../adr/0039-compact-pane-controls-and-in-place-status-actions.md) and
  [the compact wall controls note](../notes/2026-11-28-compact-wall-controls.md). The browser check
  reads the wall overlay shown and hidden for all six layouts at four widths, the compact sixteen-pane
  overlay at 360 and 1280, the video click dismissal, and the status install card at four widths, and
  passed with 0 failures.

## v0.24: 2026-11-27

- Class: component and pattern implementation, corrected field behaviour
- What changed: the wall controls act in place. The server renders sixteen pane slots and a layout
  choice shows and hides them without navigating, so the players that stay visible keep playing. Each
  occupied pane owns its overlay with the current-stream line, the explicit stream selector and the
  camera chooser; the wall overlay carries only the layout picker and full screen. The layout picker
  is a native radio group with one inline SVG per arrangement and a selected state that survives
  greyscale. An empty pane is a placeholder with no visible form. Full screen is requested directly
  from the click on the wall, a refusal shows a plain-language notice, the exit button is removed, and
  Escape or a swipe down of at least 120 pixels leaves full screen, with the gesture named on entry.
  A one-stream camera shows one selector option and the reason. See
  [patterns.md](patterns.md#live-view) LV5, LV9, LV12 and LV15 to LV18, and
  [components.md](components.md#live-player-island).
- Why: the first real-hardware run found that full screen failed silently, layout choices navigated
  and stopped the wall, one wall overlay held controls for a pane somewhere else, fourteen empty-pane
  forms read as a form grid, and the exit button hid the browser's own exit paths.
- Evidence: [ADR 0038](../adr/0038-live-wall-controls-act-in-place.md) and
  [the wall controls note](../notes/2026-11-27-wall-controls-redesign.md). The browser check reads the
  six layouts at four widths in normal and full screen, the shown and hidden pane overlay, the refusal
  notice, the swipe and Escape exits, the icon picker, the sixteen-pane placeholder case and the
  stream selector, and passed with 0 failures and 0 warnings.

## v0.23: 2026-11-27

- Class: token value, component and pattern implementation
- What changed: the v0.22 wall is implemented. The live template is one wall of panes with no
  per-pane chrome, one `Choose camera` control in an empty pane on the JavaScript path, and a short
  name scrim in each pane. The overlay is a single control surface inside the wall: the selected
  pane's name and quality, its main, sub and snapshot choice, the camera picker, the seven-option
  layout group, the full screen control and the camera state line. Two tokens are added for the name
  scrim (`--color-scrim`, `--color-on-scrim`), and `--color-focus` moves from `#0b5d4b` to `#1a7a5f`
  because the inset ring sits on video and the deeper green was 2.20:1 on the dark pane. The new
  value is 4.82:1 on the page, 5.26:1 on a surface and 3.27:1 on the pane.
- Why: the wall is now the shipped live view, so the pattern and component text describes code
  rather than a target. The focus ring is the one treatment the selected pane has, and it has to be
  visible on a camera picture; ADR 0037 fixes the answer as a token change, not a second treatment.
- Evidence: [ADR 0037](../adr/0037-nvr-grid-per-pane-quality-and-full-screen.md),
  [patterns.md](patterns.md#live-view) LV9, LV10 and LV12 to LV17,
  [components.md](components.md#live-player-island), and
  [the wall implementation note](../notes/2026-11-27-nvr-grid-wall.md). The browser check reads the
  six layouts at four widths in normal and full screen and the hidden, shown and focused overlay
  states.

## v0.22: 2026-11-27

- Class: pattern and component
- What changed: the live view becomes a full-bleed wall of 1, 4, 6, 8, 9 or 16 panes from one area
  rule, with no per-pane chrome and a one pixel gap. Each pane chooses main, sub or snapshot; sub is
  the multi-pane default and main the single-pane default. A class prior of 4, 8 or 16 live panes
  with a dropped-frame signal demotes the least-visible automatic pane to a 15 second snapshot and
  promotes it back after a quiet window. Full screen fits the chosen layout, not one player, and the
  controls live in an overlay that hides after three seconds, is inert and click-through when
  hidden, and is revealed by Tab. Panes are named by content, the wall is one tab stop, and the
  selected pane uses the inset focus ring and the overlay text instead of a border
  ([patterns.md](patterns.md#live-view), LV9, LV10, LV12 and LV14 to LV17;
  [components.md](components.md#live-player-island)).
- Why: the maintainer decided the card grid and the nine-pane ceiling do not match the NVR job. Six
  and eight with a primary pane, sixteen on a large screen, per-pane quality, and a full screen that
  keeps the wall are the product shape, and the old chrome and ceiling were guesses.
- Evidence: [ADR 0037](../adr/0037-nvr-grid-per-pane-quality-and-full-screen.md). This is a decision
  record, not an implementation. The pattern rules are the review target until
  [BIT-023](../plan/implementation-plan.md#bit-023-live-view) lands the wall, the overlay, the
  capacity state machine and the browser checks.

## v0.21: 2026-11-26

- Class: token value, breaking change, component, pattern and flow
- What changed: the page shell fills the device width with only `--layout-gutter` inset, or
  `--layout-gutter-wide` at 80rem and above. The `--layout-page-max: 68rem` token is removed.
  Prose keeps `--measure-prose`, help text keeps `--measure-hint`, controls keep
  `--measure-control`, and tables use the room or scroll inside `.table-wrap`. The header uses the
  same full-width shell and marks the current section with `aria-current="page"`; it omits `Setup`
  after setup completes and `Live` when no camera is configured. The live player media box sizes to
  both axes, the desktop grid fits the viewport, and a browser full-screen mode is added. The root
  and post-sign-in landing resolve from the setup marker and the configured camera count
  ([patterns.md](patterns.md#live-view), LV14 and LV15;
  [components.md](components.md#page-shell-and-header) and
  [components.md](components.md#live-player-island); [flows.md](flows.md#the-navigation-model)).
- Why: the maintainer reported on real hardware that the live picture ran off the screen, and asked
  for a full-width NVR dashboard with a sensible authenticated landing. A 68rem shell left the 1920
  wall no wider than the 1280 wall, and a password alone could not distinguish a finished setup from
  a half-finished one.
- Evidence: [the live view sizing note](../notes/2026-11-26-live-view-sizing.md) and
  [the full-width shell and landing note](../notes/2026-11-26-full-width-shell-and-landing.md);
  `TestResolveLandingForEveryDeviceState`, `TestLandingFollowsTheConfigurationAtRequestTime` and
  `TestSafeNextRejectsEveryEscapeAndKeepsLocalTargets`; the browser large-stream, reserved-box,
  full-screen and routing checks; `make ui-browser-check` with 0 failures and 0 warnings; the
  four-width screenshots `live-<width>.png`, `live-nine-tiles-<width>.png`, `status-ready-<width>.png`,
  `wizard-<width>.png`, `login-<width>.png`, `live-full-screen-3840x2160-<width>.png` and
  `landing-<state>-<width>.png`. [OQ-40](../open-questions.md#oq-40) is answered by this change.

## v0.20: 2026-11-26

- Class: pattern and component
- What changed: the live view gains a grid. The layout is data: the presets are one, two, four and
  nine tiles, with a per-tile camera assignment resolved by the server from a first-party per-device
  cookie. Every tile is its own player island, one failing camera keeps its own message while the
  others play, a tile opens full width in place and returns without losing the other streams, and a
  layout above the device ceiling starts the allowed tiles and says so
  ([patterns.md](patterns.md#live-view), rules LV9 to LV13). The live player island gains the grid
  tile variant, the idle state and the in-place full-width control
  ([components.md](components.md#live-player-island)).
- Why: BIT-023 slice 1b follows [ADR 0034](../adr/0034-live-view-owned-by-bittern.md) sections 4, 5
  and 7. One camera is not the product job; the owner wants to glance at all cameras, open one
  clearly, and recover without reloading the appliance. A saved desktop wall must not start nine
  streams on a phone, and one failed camera must not take the grid down.
- Evidence: [the live view slice 1b note](../notes/2026-11-26-live-view-slice-1b.md); the layout,
  cookie and proxy-limit tests in `agent/internal/ui/live_layout_test.go` and
  `live_proxy_test.go`; the grid checks in `tests/browser/live.mjs`; the browser check with 0
  failures and 0 warnings; the screenshots `live-<width>.png`, `live-nine-tiles-<width>.png`,
  `live-camera-<width>.png` and `live-full-width-1280x800.png`.

## v0.19: 2026-11-26

- Class: pattern
- What changed: the live view is now a screen pattern with one full-width camera, a camera picker
  when needed, named connection states, a bounded retry path and a no-JavaScript snapshot
  ([patterns.md](patterns.md#live-view), rules LV1 to LV8). The signed-in navigation gains `Live`
  ([flows.md](flows.md#the-navigation-model)).
- Why: [ADR 0034](../adr/0034-live-view-owned-by-bittern.md) makes the live view a Bittern product
  surface, and [UX-14](../principles.md#ux-14-live-updates-must-not-disturb-state-the-user-owns)
  requires the player to survive a live update. An owner needs one place that says whether the
  stream is live, stalled, offline or unsupported and what to do next.
- Evidence: [the live view slice note](../notes/2026-11-26-live-view-slice-1a.md); the live proxy and
  player tests in `agent/internal/ui/live_proxy_test.go`, `live_test.go` and
  `tests/browser/live.mjs`; the browser check with 0 failures and 0 warnings; the screenshots
  `live-360x800.png`, `live-390x844.png`, `live-1280x800.png` and `live-1920x1080.png`.

- Class: component
- What changed: the live player island is added with a media area, a polite status region, one
  retry action and a profile control
  ([components.md](components.md#live-player-island)). The selected profile is a bordered control,
  not a second filled action.
- Why: the player is owner state in the strongest sense. It needs stable geometry and a status
  sentence for each connection state, and the profile choice must not look like the page's primary
  action.
- Evidence: the four-width screenshots and the browser state walk listed in the pattern entry.

## v0.18: 2026-11-26

- Class: pattern and component
- What changed: live updates now replace only the volatile region. The status page polls the Updates
  card's facts and actions, not the whole status panel. The operation page polls a live region that
  excludes the Technical details disclosure. The update card and operation panel carry stable ids,
  preserve user-toggled forms and disclosures, leave table wrappers in place, and show a reconnecting
  notice beside the live region when a poll cannot reach the daemon. A fragment request with no
  session now gets a 401 with `HX-Redirect` instead of a 303 that swaps the login page into the
  panel. [patterns.md](patterns.md#status-page) records S6, S11 and S13;
  [patterns.md](patterns.md#long-running-operation) records O10; [flows.md](flows.md#signed-in-destinations)
  records the fragment auth handoff.
- Why: a whole-panel `innerHTML` swap closed the Technical details disclosure, moved focus, reset
  table scroll, and re-announced unchanged content on every poll. After an update restarted
  `bitternd`, the lost session turned the next poll into a login page inside the status panel. The
  owner had to reload to recover.
- Evidence: [the live refresh state loss note](../notes/2026-11-26-live-refresh-state-loss.md);
  `TestFragmentAuthFailureUsesHXRedirectAndNeverReturnsLoginHTML`,
  `TestStatusPagePollsOnlyTheUpdateCard`, `TestOperationFragmentPollsOnlyTheLiveRegion`; the browser
  check's `live-refresh` variant with two real polls and an aborted fragment request; the four-width
  screenshots `status-live-refresh-<width>.png` and `status-live-reconnect-<width>.png`.

## v0.17: 2026-11-22

- Class: pattern
- What changed: the status page's Updates card is now the update state and action surface. It names
  the running version, the factory baseline, the last check result, the offered version and update
  number, the current install or rollback step, a failed step and its plain reason, or a rollback and
  the next-update rule. It adds check, install, and guarded rollback actions, the last as a dedicated
  confirmation destination. [patterns.md](patterns.md#status-page) records rules S9 to S12 and
  [the update card note](../notes/2026-11-22-update-card-ui.md) records the states, action guards,
  and the manual-rollback limitation.
- Why: the previous card printed a slot that is always null and a single "Installed" or "Not
  checked" word, so an owner could not see a verified update, a failed check, or a rollback without
  a shell. A failed check could be mistaken for a healthy update state, and there was no browser
  path to install or roll back.
- Evidence: [the update card note](../notes/2026-11-22-update-card-ui.md); the update-card state and
  action tests in `agent/internal/ui/update_test.go`; the status probe tests in
  `agent/internal/status/updates_test.go`; the four-width screenshots
  `status-update-baseline-360x800.png` to `status-update-check-failed-1920x1080.png` and
  `update-rollback-confirm-360x800.png` to `update-rollback-confirm-1920x1080.png`; the browser
  check with 0 failures and 0 warnings.

## v0.16: 2026-11-21

- Class: component
- What changed: below 44rem the status render checks, configuration problems, status network, and
  wizard network tables render as `.table-stack` description lists instead of scrolling. The row
  subject and its state share the first line; the message, address, or problem detail sits beneath;
  `Problem`, `Cable`, and `Address` labels stay in text. The table, its named focusable scroll
  region, and `--measure-table` remain at 44rem and above, and the region is hidden from focus and
  the accessibility tree below the breakpoint. The caption is a visible `.table-caption` outside
  both versions so it never scrolls or disappears. [components.md](components.md#stacked-record-list)
  records the variant. This corrects the phone behaviour in [v0.15](#v015-2026-11-21).
- Why: at 360 the render-checks `Message` column was clipped at the card edge, showing `Mes` and a
  cut sentence, and nothing told the reader the table scrolled. These rows are records, not a
  comparison. CSS-only stacking would require `display: block` on table elements, which the design
  system forbids and which can drop table semantics, so the templates render an honest `dl` for
  the narrow width and keep the table for the wide width.
- Evidence: [the table legibility note](../notes/2026-11-21-table-legibility.md);
  `build/ui-screenshots/status-ready-360x800.png` and `status-ready-1280x800.png`;
  `build/ui-screenshots/status-failed-360x800.png`;
  `build/ui-screenshots/wizard-network-360x800.png`; the browser check with 0 failures and 0
  warnings at all four widths; and the routes test that asserts every table wrapper is a named,
  focusable region.

## v0.15: 2026-11-21

- Class: token
- What changed: added `--measure-table: 32rem` to `ui/static/bittern.css`, [tokens.md](tokens.md),
  and the phone and desktop layout table. It is the minimum inline size for a table that compares
  three or more columns; two-column tables keep their fluid width.
- Why: at 360 the three-column status tables compressed to a few characters per column, which forced
  `overflow-wrap: anywhere` to break ordinary words mid-syllable. A table floor lets the existing
  scroll wrapper carry the width instead.
- Evidence: [the table legibility note](../notes/2026-11-21-table-legibility.md),
  `build/ui-screenshots/status-ready-360x800.png`, and
  `build/ui-screenshots/status-failed-360x800.png`, where the 512 pixel table sits in a 294 pixel
  wrapper and the page still measures 360.

- Class: component
- What changed: [components.md](components.md#table-and-table-wrapper) records the focusable table
  region and the word rule. `status_panel.html` and `network.html` now render `.table-wrap` with
  `role="region"`, `tabindex="0"`, and `aria-labelledby` pointing at its caption. `th` and `td`
  keep `overflow-wrap: normal`; `.break-token` marks a cell whose whole value is an unbreakable
  path or address; and `.table-wide` applies the new measure. The phone media query's two overflow
  overrides are removed, and the `.table-wrap` row leaves the design debt in
  [evolution.md](evolution.md).
- Why: a keyboard user could not reach the columns the wrapper scrolled out of view, and ordinary
  words broke mid-syllable instead of letting the wrapper scroll.
- Evidence: [the table legibility note](../notes/2026-11-21-table-legibility.md) records the before
  and after heights and the keyboard focus check;
  `build/ui-screenshots/status-ready-360x800.png`,
  `build/ui-screenshots/status-failed-360x800.png`,
  `build/ui-screenshots/wizard-network-360x800.png`,
  `build/ui-screenshots/wizard-review-360x800.png`, and
  `build/ui-screenshots/cameras-360x800.png` were read at 360 by 800; the browser check passes
  with 0 failures and 0 warnings at all four widths, and the routes test asserts every table
  wrapper is a named, focusable region.

## v0.14: 2026-11-21

- Class: pattern
- What changed: the result of the one multi-camera apply now names every camera and its own picture
  check on the `/ui/wizard/result` page, with a "Picture received", "No picture yet", "Not applied"
  or "Unknown" state per camera. A committed apply that left a camera without a picture says so in
  the lede and keeps the configuration applied; a restored apply says nothing changed for any
  camera. A camera the appliance refuses at apply names itself in the result's alert and is shown
  on its own review card until that camera is corrected. The add-and-list pattern's rule A3 covers
  that apply-time refusal, and the older success page names cameras instead of their saved
  identifiers.
- Why: with several cameras, "Configuration applied" beside a dead camera read as success, and a
  validation failure at apply time could not be traced to the camera that caused it. Each camera's
  sign-in also had to stay out of the result, the operation record and the status document, and a
  restored transaction must not leave a credential for a configuration that never committed.
- Evidence: `build/ui-screenshots/wizard-result-360x800.png`,
  `build/ui-screenshots/wizard-result-1280x800.png`,
  `build/ui-screenshots/wizard-review-360x800.png`, the two-camera apply tests in
  `agent/internal/ui/multicam_test.go`, and
  [the apply-result note](../notes/2026-11-21-multi-camera-apply-result.md). The
  committed-with-a-failing-camera and refused-camera states were read from rendered pages at 360
  and 1280 because the preview apply always succeeds.

## v0.13: 2026-11-21

- Class: token
- What changed: restored `--color-action` to `#0b5d4b`, `--color-action-hover` to `#084a3c`, and
  `--color-focus` to `#0b5d4b` in `ui/static/bittern.css`. The token names are unchanged, links stay
  `#0b4f8a`, and [tokens.md](tokens.md) carries the restored values, the contrast pairs, and the
  corrected mapping.
- Why: the token refactor in `0510df9` was declared a visual no-op but changed the three values to
  the link blue, so a filled primary action read as a link and action no longer differed from link.
  The regression was found by reading `build/ui-screenshots/wizard-review-360x800.png`, where the
  Apply button was blue. No token entry recorded the change, which is exactly the case the change
  classes exist for; the action-versus-ok proximity remains a design-debt row in
  [evolution.md](evolution.md).
- Evidence: `build/ui-screenshots/wizard-review-360x800.png`, then
  `build/ui-screenshots/setup-360x800.png`, `build/ui-screenshots/cameras-360x800.png` and
  `build/ui-screenshots/camera-remove-360x800.png` at 360 by 800; the contrast pairs
  `--color-on-action` on `--color-action` 7.83:1, `--color-on-action` on `--color-action-hover`
  10.22:1, `--color-focus` on `--color-page` 7.18:1, and `--color-focus` on `--color-surface`
  7.83:1; [the regression note](../notes/2026-11-21-token-regression.md).

## v0.12: 2026-11-21

- Class: pattern
- What changed: the add-and-list pattern is now served on the camera step. The step lists the
  pending cameras with their own values, "Not applied yet", Edit settings and Remove from list; the
  add form and its discovery stay below the list, with the filled Review configuration after them
  and the no-script candidate fallback inside `<noscript>`;
  `/ui/wizard/camera/{ref}/settings` is the per-camera settings destination; and the review lists
  every pending camera with its own values, a Change settings link and one filled Apply action. The
  separate add destination in v0.10 remains a target.
- Why: cameras on one appliance often have different sign-ins, ports and paths, and a second camera
  meant replaying setup or editing after apply.
- Evidence: `build/ui-screenshots/wizard-camera-360x800.png`,
  `build/ui-screenshots/wizard-camera-1280x800.png`,
  `build/ui-screenshots/wizard-camera-settings-360x800.png`,
  `build/ui-screenshots/wizard-review-360x800.png`,
  `build/ui-screenshots/wizard-review-1280x800.png`, and the two-camera, remove, failed-add and
  per-camera settings tests in `agent/internal/ui/ui_test.go`.

## v0.11: 2026-11-21

- Class: component variant
- What changed: added the test picture preview to [components.md](components.md#test-picture-preview)
  and `ui/static/bittern.css`. After a successful `Test picture`, the camera card shows one
  authenticated JPEG from the loopback recording service, sized to the card, with an `alt` that
  names the camera and test time, a caption, a per-test cache-busting query, and a sentence for
  each failure state. The image route has a 5 second timeout and an 8 MiB cap, sets
  `Cache-Control: no-store`, and never writes the picture to disk, the status contract, or a
  support bundle.
- Why: the test previously reported a timestamp and a health badge. The owner could not see
  whether the camera was aimed, focused, or showing the right scene, so a passing test did not
  prove the camera worked as an eye.
- Evidence: `build/ui-screenshots/cameras-360x800.png`,
  `build/ui-screenshots/cameras-1920x1080.png`,
  `build/ui-screenshots/cameras-picture-360x800.png`, and
  `build/ui-screenshots/cameras-picture-1920x1080.png`, read with the failure, oversized, non-JPEG,
  and session tests in `agent/internal/ui/picture_test.go`.

## v0.10: 2026-11-21

- Class: pattern
- What changed: [flows.md](flows.md#the-camera-step) replaces step 4's single-camera destination with
  three: the list of cameras for this setup, an add destination for one camera, and a per-camera
  settings destination, with one review and one apply. [patterns.md](patterns.md#add-and-list) adds the
  add-and-list pattern and rules A1 to A9 for rows, per-item settings, per-item validation and a
  remove from the list that is not the destructive remove. [copy.md](copy.md#glossary) adds the
  "not applied yet" term and the add-versus-apply sentence rule.
- Why: cameras on one appliance often have different usernames and passwords, and the step held one
  camera, so a second camera meant replaying the wizard or editing after apply. The maintainer
  decided the multi-camera step on 2026-11-21 with per-camera settings as the hard requirement.
- Evidence: [the specification note](../notes/2026-11-21-multi-camera-step-spec.md),
  [BIT-029](../plan/implementation-plan.md#bit-029-multi-camera-inventory-and-add-from-listing),
  [OQ-30](../open-questions.md#oq-30-is-bulk-camera-add-in-scope-for-v1-and-if-so-what-is-the-batch-flow),
  and the current single-camera step in [wizard.go](../../agent/internal/ui/wizard.go) and
  [routes.go](../../agent/internal/ui/routes.go). The destinations are targets; no template or
  handler serves them yet, and no screenshot exists until BIT-029 lands.

## v0.9: 2026-11-21

- Class: component
- What changed: the camera candidate radio now fills the name, address and hardware address in the
  camera identity section through an HTMX GET with `selected=<address>`, and a status line names
  the camera that filled the form. The secondary Use this camera button remains as the same-GET
  fallback for a browser without HTMX or JavaScript. The name is the reported vendor and model, or
  `Camera N` in list order, and with HTMX a name the owner typed is kept.
- Why: the radio looked inert because the form stayed empty until a separate button was pressed, and
  choosing only the radio then submitting produced validation errors. Making the selection the
  action removes that intermediate state without adding JavaScript or a second primary action.
- Evidence: `build/ui-screenshots/wizard-camera-360x800.png`,
  `build/ui-screenshots/wizard-camera-1280x800.png`,
  `build/ui-screenshots/selection-after-360x800.png`,
  `build/ui-screenshots/selection-after-1280x800.png`, and
  `TestWizardDerivesCameraNameAndReturnsIdentityFragment` in `agent/internal/ui/ui_test.go`.

## v0.8: 2026-11-21

- Class: flow
- What changed: added `/ui/wizard/apply` and `/ui/wizard/result` to the first-run destination map,
  and recorded that the apply operation is resumable, refuses a second start, and terminates at the
  result page for success, failure, and rollback. The operation pattern's apply
  state now exists in the templates; its status section and the update, reset and prewarm writers
  remain with [BIT-014](../plan/implementation-plan.md#bit-014-long-running-operation-progress).
- Why: the review POST previously held the browser open through a multi-minute cold pull, so the
  owner could not see the running step, the elapsed time, or a persistent result. The new
  destinations make reload, back, and a second tab safe.
- Evidence: `build/ui-screenshots/wizard-operation-360x800.png`,
  `build/ui-screenshots/wizard-operation-1280x800.png`,
  `build/ui-screenshots/wizard-result-360x800.png`, and
  `build/ui-screenshots/wizard-result-1280x800.png`; the reload and busy tests in
  `agent/internal/ui/operation_test.go`.

## v0.7: 2026-11-21

- Class: token
- What changed: answered [OQ-26](../open-questions.md), [OQ-27](../open-questions.md) and
  [OQ-28](../open-questions.md) and recorded the three budgets.
  [tokens.md](tokens.md#target-size) now states the target rule by role: 44 by 44 CSS pixels for
  navigation, action rows and whole-row targets (`--touch-target`), and a 24 by 24 hard floor for
  every other control (`--touch-target-min`), including a link inside a sentence, which the WCAG 2.2
  AA SC 2.5.8 inline-text exception keeps below 44. [review.md](review.md#widths) states that 360
  CSS pixels is the supported minimum and a floor that must pass, that 360 and 390 are both
  acceptance widths, and that the check measures 360 by 800, 390 by 844, 1280 by 800 and 1920 by
  1080.
  [review.md](review.md#screenshots) keeps per-run images as gitignored working artifacts and
  attaches a curated set to each gate result or release.
- Why: the three questions had measurements but no decision, so a warning had no rule to be read
  against, the same layout work could be done twice at phone width, and a screenshot from an earlier
  run could not be found. The by-role rule also stops the 24 floor from being read as the target for
  a navigation item or a whole-row action.
- Evidence: the OQ-26 warning set at the provisional 24 floor (2026-11-21), the OQ-27 run that fixed
  the 360 status row and passed 51 screens at three widths, the four measured viewports, and the 68
  default images a four-width run writes before the expanded copies. The
  [register rows](../open-questions.md#register) carry the full evidence.

- Class: pattern
- What changed: added [audience.md](audience.md), [copy.md](copy.md) and
  [copy-inventory.md](copy-inventory.md), and the cross-pattern copy rules C1 to C8 in
  [patterns.md](patterns.md). The audience is the NVR installer and small-site administrator. The
  glossary fixes the owner term for Frigate, RTSP, ONVIF, the container image, the DHCP reservation,
  the MAC address, a filesystem path, YAML, the schema, a generation, a token and a hash. The rules
  set the hint, error, empty-state, confirmation and disclosure boundaries.
- Why: primary copy named components, protocols, paths and algorithms the owner never installed or
  asked about. A reader could finish setup only by understanding the implementation, and the
  disclosure boundary was unstated, so evidence and consequences ended up in the same place.
- Evidence: the 133-row inventory in [copy-inventory.md](copy-inventory.md), the 27 coupled QEMU
  strings counted against
  [BIT-035](../plan/implementation-plan.md#bit-035-decouple-qemu-assertions-from-rendered-copy),
  and [the audit note](../notes/2026-11-21-audience-and-copy-audit.md).

## v0.6: 2026-11-21

- Class: pattern
- What changed: accepted [ADR 0027](../adr/0027-flow-layer-above-patterns.md) with amendments P1 and
  P3, and marked [flows.md](flows.md) v0.3 binding for routes, entries, exits, redirects and
  destinations, with the wording of copy descriptive. The transition contract now states, for every
  terminal action, what the handlers do today and what the target is, with the owning ticket where
  no handler serves the target.
- Why: the review accepted the flow layer but found two gaps. Without a stated scope a flow rule
  could be used to litigate copy, and without a current-versus-target split an unimplemented
  destination could read as current behaviour. The two questions the decision did not settle, the
  header destination after the first run and the state-by-state linkability rule, are deferred.
- Evidence: [the review register](../notes/2026-11-21-review-register.md),
  [BIT-036](../plan/implementation-plan.md#bit-036-first-run-and-flow-contradictions-from-the-flow-layer),
  [ADR 0027](../adr/0027-flow-layer-above-patterns.md), [flows.md](flows.md), and
  [OQ-32](../open-questions.md#oq-32-navigation-destination-after-first-run) and
  [OQ-33](../open-questions.md#oq-33-linkable-and-transient-states).

## v0.5: 2026-11-21

- Class: component variant
- What changed: implemented the destructive button variant in `ui/static/bittern.css` and documented
  its anatomy in [components.md](components.md#button). It is an outlined button with
  `--color-failed-text` on the border and label, a `--color-surface` fill, and a
  `--color-failed-surface` hover. The camera remove confirmation now uses it for `Remove camera`,
  and the camera list reaches the same confirmation through the quiet destructive link labelled
  `Remove camera`.
- Why: the remove confirmation rendered the irreversible action in the filled primary style, so it
  looked like the safe action. The explicit variant separates it from primary and secondary while
  the effect statement and the action label carry the consequence without relying on red alone.
- Evidence: `build/ui-screenshots/camera-remove-360x800.png`,
  `build/ui-screenshots/camera-remove-1280x800.png`,
  `build/ui-screenshots/cameras-360x800.png`, and
  `build/ui-screenshots/cameras-1280x800.png`, read with the failed-border and label contrast pair
  `--color-failed-text` on `--color-surface` in [tokens.md](tokens.md).

## v0.4: 2026-11-21

- Class: component variant
- What changed: added the quiet destructive link variant to [components.md](components.md#link)
  and `ui/static/bittern.css`. The camera card's Remove action now uses the variant's
  `--color-failed-text` with the normal underline, focus ring, and body weight.
- Why: the muted Remove link read as a disabled control beside the quiet Test snapshot action, so
  the owner could not tell which action removes the camera. The variant keeps the destructive
  action lighter than a button while making it unmistakably destructive.
- Evidence: `build/ui-screenshots/cameras-360x800.png` and
  `build/ui-screenshots/cameras-1920x1080.png`, read with
  `build/ui-screenshots/camera-remove-360x800.png` and
  `build/ui-screenshots/camera-remove-1920x1080.png` to confirm the confirmation page is unchanged;
  the contrast pair `--color-failed-text` on `--color-surface` in [tokens.md](tokens.md).

## v0.3: 2026-11-21

- Class: pattern
- Status: Proposed
- What changed: added [flows.md](flows.md) as a fourth layer above patterns. It carries the
  information architecture map, the navigation model, the flow rules F1 to F8 with their costs and
  checks, the transition contract for every terminal action, and the linkability classes. Extended
  [professional-test.md](professional-test.md) with Q11 to Q16 for entry, exit, back, reload,
  failure, and cross-device handoff, and linked the new layer from [README.md](README.md) and the
  [ui-design skill](../../.pi/skills/ui-design/SKILL.md).
- Why: the doctrine governed screens and not the space between them. `Setup` stays in the header
  after setup completes and offers the first-run wizard as an ordinary destination
  ([base.html](../../ui/templates/base.html), line 18, and [wizard.go](../../agent/internal/ui/wizard.go),
  `welcome`), while failure destinations are implicit: an apply failure re-renders the review at
  200, the generic error page offers `Open setup` for a camera failure, and an expired wizard
  session lands on the camera step with no message. Back, reload, and resume had no rule at all.
- Evidence: [the flow-layer defect inventory](../notes/2026-11-21-flow-layer-defects.md),
  [BIT-036](../plan/implementation-plan.md#bit-036-first-run-and-flow-contradictions-from-the-flow-layer),
  [ADR 0027](../adr/0027-flow-layer-above-patterns.md), the route inventory in
  [routes.go](../../agent/internal/ui/routes.go), and the redirects in
  [wizard.go](../../agent/internal/ui/wizard.go) and [cameras.go](../../agent/internal/ui/cameras.go).

## v0.2: 2026-11-21

- Class: component variant
- Status: Accepted
- What changed: `.state-badge` and `.field-required` render in sentence case. The badge keeps its
  pill shape and strong weight; the required marker keeps its inline position and uses strong
  weight. `make design-check` now enforces the mechanical stylesheet rules: no colour literal or
  raw `px` or `rem` value outside `:root`, no `text-transform: uppercase`, and no `!important`.
- Why: the retire list forbids uppercase state and required markers, and the design-debt trigger
  fired with the token implementation. The stylesheet had no automated check for the token rules.
- Evidence: the [retire list](components.md#retire-list), the [token rules](tokens.md#rules), and
  `make design-check` passing on `ui/static/bittern.css`.

## v0.1: 2026-11-21

- Class: component variant
- Status: Accepted
- What changed: accepted the five stances in [README.md](README.md) and each stated cost, and set
  the system to Accepted as v0.1 with the maintainer as decider. Changed the fact list in
  [components.md](components.md): the label stacks above the value below 44rem, and above 44rem the
  row uses two columns with the label column sized to its content. The retire list names a
  two-column fact row below 44rem.
- Why: the stances were provisional, so a review could not hold a change to them. The fact-row
  rule follows the product: the values are long by nature (paths, MAC addresses, fingerprints),
  and a squeezed two-column row split `/var/lib/bittern/media` across a word boundary, which is
  worse than two extra lines. It is a deliberate exception to two-column by default, recorded as
  the rule rather than a per-screen deviation.
- Evidence: the 360 by 800 screenshot `build/ui-screenshots/wizard-storage-360x800.png` and
  [the Level 2 hardware run findings](../notes/2026-11-17-level2-hardware-run.md), finding 2.

## v0: 2026-11-21

- Class: adoption
- Status: Accepted
- What changed: adopted a documented design system for every browser surface: a token set, a
  component inventory, a pattern set, and a ten-question professional test. Added the change
  classes, the deprecation path, the design debt table, the authoring and review protocol, and the
  `ui-design` skill.
- Why: the Level 2 hardware run found a screen that passed the geometric browser check and still
  looked wrong on a phone, and the visual pass found fact rows split across a wide card and a
  single narrow column on a status page. The stylesheet had 20 colour properties, one radius, and
  many literals with no documented rule for what to use, and no review step that could say no for
  a reason.
- Evidence: [the evolution research](../research/2026-11-21-ui-design-evolution.md),
  [the foundations research](../research/2026-11-21-ui-design-foundations.md),
  [the interaction research](../research/2026-11-21-ui-design-interaction.md),
  [the precedents research](../research/2026-11-21-ui-design-precedents.md),
  [the Level 2 hardware run](../notes/2026-11-17-level2-hardware-run.md),
  [UX-12](../principles.md#ux-12-a-passing-geometric-check-is-not-proof-a-screen-looks-right),
  [UX-13](../principles.md#ux-13-read-the-full-page-screenshots-before-human-review),
  [BIT-033](../plan/implementation-plan.md#bit-033-visual-quality-pass-across-phone-and-desktop),
  [ADR 0025](../adr/0025-browser-check-for-the-responsive-ui.md),
  [ADR 0026](../adr/0026-design-system-and-ui-review.md).

### What v0 covered at adoption

This table records the adoption state on 2026-11-18. The token layer, fact-row rule, component
variants and `make design-check` landed in v0.1 to v0.4, so the table is history, not the current
implementation state.

| Area | Document | State at v0 |
| --- | --- | --- |
| Philosophy, stances, and the three-layer model | [README.md](README.md) | Proposed; every stance names its cost and its check |
| Tokens, contrast floors, and the mapping from today's CSS | [tokens.md](tokens.md) | Proposed at v0; implemented in `ui/static/bittern.css` from v0.1 |
| Component inventory with keep, extend, and retire | [components.md](components.md) | Proposed at v0; the v0.1 to v0.4 variants are implemented, the remaining extend and retire items are targets |
| Flows, primary actions, states, and rule IDs | [patterns.md](patterns.md) | Proposed; seven patterns, W1 to W10, S1 to S8, L1 to L8, E1 to E9, O1 to O9, D1 to D7, R1 to R7 |
| Ten questions, severity, and the review record | [professional-test.md](professional-test.md) | Proposed; run by the author, then by the reviewer |
| Change classes, deprecation, design debt, cadence | [evolution.md](evolution.md) | Proposed |
| Authoring and review order, findings, stop rule | [review.md](review.md) | Proposed |
| Geometry check | [tests/browser/README.md](../../tests/browser/README.md), `make ui-browser-check` | Existing and opt-in; four viewports, Chromium only |
| Agent procedure | [.pi/skills/ui-design/SKILL.md](../../.pi/skills/ui-design/SKILL.md) | Proposed |

### What v0 did not cover at adoption

- A `ui/` change. The token layer and the first component variants landed after v0 in v0.1 to v0.4
  ([README.md](README.md), [tokens.md](tokens.md), [components.md](components.md)).
- `make design-check`. It landed with v0.2 and now runs in `make check` ([evolution.md](evolution.md)).
- No committed screenshots while [OQ-28](../open-questions.md) is open.
- No touch-target floor and no acceptance width while [OQ-26](../open-questions.md) and
  [OQ-27](../open-questions.md) are open. The provisional values are 44 with a 24 floor, and the
  four measured widths.
- No kiosk surface. [OQ-25](../open-questions.md) is still open, and the kiosk would inherit these
  tokens and patterns rather than forking them.
- No second reader as a rule. The independent review is required when a second reader exists and
  is named as an accepted risk when none does.

## Entry format

One entry per class change, newest version first. A version groups the entries that landed
together; a version with one entry is normal.

| Field | Content |
| --- | --- |
| Version and date | `## vN: YYYY-MM-DD`, the date the change merged, not the date it was drafted |
| Class | One of `adoption`, `token`, `component variant`, `pattern`, `breaking`, from [evolution.md](evolution.md). A copy fix is not an entry |
| What changed | One or two sentences naming the token, component, pattern, or rule, and the file that now states it |
| Why | The finding, the rule violation, or the decision that prompted it. "It looked better" is not a why |
| Evidence | The note, ticket, ADR, contrast pair, screenshot path, or measurement that proves the change is right. Relative links only |

Template:

```markdown
## vN: YYYY-MM-DD

- Class: token | component variant | pattern | breaking | adoption
- What changed: the item, the file, and the new state in one or two sentences.
- Why: the finding, rule violation, or decision, with the owner consequence.
- Evidence: [note](../notes/YYYY-MM-DD-topic.md), [ticket](../plan/implementation-plan.md#bit-nnn),
  [ADR](../adr/NNNN-title.md), the contrast pair, or the screenshot path.
```

Example entry, not a recorded version:

```markdown
## vN: YYYY-MM-DD

- Class: token
- What changed: `--color-border-control` is added at `#8a867b` for input, button, and disclosure
  boundaries; `--color-border-subtle` stays decorative at `#c9c5bb`. [tokens.md](tokens.md) carries
  the new mapping.
- Why: the decorative border measured 1.72:1 on white and cannot identify an input boundary at the
  3:1 floor, so the owner could not see where a field starts. The two roles now have two values.
- Evidence: the contrast table in [tokens.md](tokens.md), the four-width screenshots, and the
  review record in the change.
```

### Deprecation entries

A deprecation is two entries, in this order:

1. `Deprecated` with the date, the item, the replacement, the removal date, and the inventory that
   lists every current use.
2. `Removed` with the date, the item, the evidence that the inventory is empty, and the replacement
   that is now the only path. The `Deprecated` entry stays.

The overlap rule and the paths are in [evolution.md](evolution.md#deprecation). In short: internal
refactors are atomic, a shared CSS or template contract gets one app release, and a user-visible
term gets one release with both terms named in the release note.

### How to add an entry

1. Land the docs and the check in the same change as the entry. An entry with no document update
   is a claim, not a record.
2. Choose the class from [evolution.md](evolution.md). If the change does not fit a class, it is a
   ticket fix and does not get an entry.
3. Add an entry for every class change. Bump the version when a batch of entries lands; several
   entries may share one version. Do not bump it for a review record, a typo in a sentence that
   changes nothing, or a new screenshot.
4. Link the evidence. A finding with no note, ticket, or measurement is taste, and taste does not
   enter the changelog.
5. Do not paste a screenshot, a transcript, a log, or a secret. Link the note and name the
   screenshot file.
6. Keep the newest version at the top and do not rewrite an older entry. A correction is a new
   entry with the same class and a link to the entry it corrects, because the changelog records
   what was believed and when.

Related: [README.md](README.md), [tokens.md](tokens.md), [components.md](components.md),
[patterns.md](patterns.md), [professional-test.md](professional-test.md),
[evolution.md](evolution.md), [review.md](review.md),
[ADR 0026](../adr/0026-design-system-and-ui-review.md).
