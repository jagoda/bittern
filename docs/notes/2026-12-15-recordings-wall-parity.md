# The recordings wall mirrors live, and the coverage twistie is gone

- Date: 2026-12-15
- Status: implemented; the Go cases and the four-width browser check are the evidence.
- Surface: `/ui/recordings` at 360x800, 390x844, 768x1024, 1280x800 and 1920x1080, on the browser
  fixture and in the Chromium check.
- Related: [BIT-025](../plan/implementation-plan.md#bit-025-playback-and-recording-timeline),
  [ADR 0043](../adr/0043-recorded-playback-uses-frigate-hls-through-the-agent.md),
  [ADR 0044](../adr/0044-recordings-is-one-wall-with-one-time-cursor.md),
  [ADR 0047](../adr/0047-event-review-and-review-bands-on-playback.md), the
  [Recordings pattern](../design/patterns.md#recordings), the
  [time range component](../design/components.md#time-range-and-marked-spans), and
  [the 2026-12-13 player note](2026-12-13-recordings-player-defects.md).

The owner's report had three findings:

1. The "Recorded coverage across all cameras" `<details>` was useless and its list was huge.
2. It was unclear how to select a different camera or show multiple cameras.
3. The layout options and controls on recordings did not mirror the live view.

## What changed

**The disclosure is one bounded line.** The wall keeps the merged union of the displayed cameras'
segments, but restates it as one sentence below the picture, for example "Recorded coverage 08:00 to
11:00, 3 hours." The line names at most three spans and then "and more", so a day with many
fragments cannot turn into a list again. It is followed by an `Open events` link carrying the visible
day to `/ui/events?day=...`, where alerts and detections are rows. The rail keeps its hourly coverage
track and its review bands; the wall renders no per-item review list (PB13, PB20). The two loops, the
disclosure, `recordingsView.Timeline` and the positioned rail-span type and builder are deleted; the
duration formatter now serves the coverage line.

**The wall is live's wall.** All sixteen slots render on every recorded minute. A visible occupied
pane carries the recorded tile it already built; a visible empty pane carries live's placeholder and
camera chooser; a hidden slot stays hidden and holds no media URL, so it opens no HLS session. The
wall carries live's layout picker, the same six layouts, the same per-device `bittern_live_layout`
cookie and the same pane camera assignment. Both controls are a server round trip: the layout and
pane POSTs accept a recordings `next`, validate only `day`, `start`, `end` and `at` with the page's
own readers, and 303 back to the same canonical recordings URL with the minute preserved. Any other
next target falls back to the live wall, and live's own `safeLiveNext` stays strict.

**The camera chooser is live's glyph.** Each visible pane renders live's camera form over a native
select. With script running, the change itself submits the form, so the no-JavaScript "Use this
camera" submit button is hidden and the pane overlay stays one 24 pixel glyph; without script the
button remains the submit path. A recorded pane still carries no stream choice, because there is one
recorded rendition (PB5).

**The layout picker sits below the wall.** Live's overlay is `position: absolute` over the top of the
wall and fades after three seconds. The recordings wall is square at phone width and has no full
screen, so the same floating bar covered the top row of pictures and their camera choosers: at
360x800 the bar is about 138 pixels tall over a 328 pixel wall, above the 30 percent overlay budget,
and the Chromium check flags a covered video or chooser. The picker therefore keeps live's markup,
classes and control set but is a static row directly under the wall. The picture is never covered,
the layout choices are visible without a reveal gesture, and the 1280x800 height budget still holds
because the row is below the picture rather than above it. This is the one deliberate difference from
live's position; the alternative considered was live's three-second fade, rejected because a touch
tap on the picture must keep toggling playback (PB18) and so could not reveal the bar without also
pausing.

## Evidence

- Go: `TestRecordingsPageCoverageLineAggregatesDisplayedCameras`,
  `TestPlaybackCoverageIsTheUnionOfDisplayedCameras`, `TestPlaybackCoverageLineCapsSpansAndKeepsTheUnion`,
  `TestRecordingsWallLayoutReturnsToTheMinute`, `TestRecordingsWallPaneReturnsToTheMinute` and
  `TestRecordingsWallNextRejectsForeignTargets`. `TestRecordingsPageEmptyDayAndUnavailableMedia`
  covers the empty visible wall with placeholders and choosers, and the unchanged no-camera card.
- Browser, `tests/browser/recordings.mjs`: no twistie and one coverage line in every rail state; a
  layout change at 10:30 keeps `at=10:30`, stores the six-pane layout and shows two spare cells; a
  camera change in pane 1 keeps the minute and a pointer click on the glyph focuses the native
  select; a sixteen-slot wall with one
  visible pane makes recorded media requests for that pane's camera only; a two-camera wall shows
  spare-cell placeholders, a chooser per visible pane and the complete layout picker; the
  no-JavaScript page shows no wall layout picker. The two-camera wall runs on a daemon whose
  inventory is those two cameras, so the two spare cells in the automatic four-pane layout are the
  real owner case.
- Screenshots read at 360x800, 390x844, 768x1024, 1280x800 and 1920x1080, including the playing,
  spare-cell, six-pane, gap, out-of-day, outside-retention, media-unavailable and no-JavaScript
  states.

## Follow-ups

- Full screen stays out of scope for recordings (ADR 0044 decision 2 and item 9). No control is
  added for it.
- The roving-tabindex wall model is not implemented on recordings. The live wall is one tab stop with
  an arrow-key geometry run by `live-player.js`; the recorded wall exposes each visible pane's camera
  glyph in normal tab order instead. Recording the gap rather than claiming parity: a later ticket
  may add the roving model, but it must not take the chooser out of the tab order.

## Review record

- Widths: 360x800, 390x844, 768x1024, 1280x800, 1920x1080.
- States: default day, playing, paused, gap, one-camera gap, minute gap, six-pane layout, camera
  change, two-camera spare cells, sixteen slots with one visible pane, out of day, outside
  retention, no recordings, media unavailable and no JavaScript.
- Q1: pass. No filled button; Pause stays the primary action and the layout buttons are secondary
  icon buttons.
- Q2 and Q4: pass. The wall starts at 313 px at 1280x800, under the 40 percent budget, and the
  360x800 picture is square (328x328). No horizontal overflow at any width. At 360 the picture starts
  about 660 px down because the phone header, day, time, transport and rail stack; that cost
  predates this change and belongs to [BIT-033](../plan/implementation-plan.md).
- Q5: pass. A pane names its own state; an empty visible pane says "Choose camera"; the current
  layout is marked by border, `aria-pressed` and a visually hidden name, never by colour alone.
- Q6: pass. The pane camera glyph and the layout buttons are native controls in normal tab order,
  the rail keeps the only arrow-key scope, and no control is covered: the floating layout bar was
  moved below the wall for exactly that reason.
- Q7: pass, unchanged. The player failure states still name the failure and the next action.
- Q8: the pane camera glyph is 24x24, its inline floor, with the 44 advisory warning; this is the
  same glyph live ships. Every layout button is 44.
- Q9 and Q10: pass. Sentence case, no "playback", no Frigate URL, port, path or status code.
- Q11 to Q16: the layout and camera POSTs 303 to the same canonical recordings URL, a foreign next
  falls back to live, a reload or bookmark keeps the minute, and the player failure states are
  unchanged.
- Findings: no blocker or major. The 360 fold cost is pre-existing and deferred to BIT-033.
