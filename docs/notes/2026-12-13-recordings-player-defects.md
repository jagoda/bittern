# Recordings player: four defects from the appliance

- Date: 2026-12-13
- Status: fixed on `recordings-player-defects`; the browser and Go checks are the evidence.
- Surface: `/ui/recordings` at 360x800, 390x844, 1280x800 and 1920x1080, on the owner's
  `app-beta-00000f` appliance and in the Chromium browser check.
- Related: [BIT-025](../plan/implementation-plan.md#bit-025-playback-and-recording-timeline),
  [ADR 0043](../adr/0043-recorded-playback-uses-frigate-hls-through-the-agent.md),
  [ADR 0044](../adr/0044-recordings-is-one-wall-with-one-time-cursor.md), the
  [Recordings pattern](../design/patterns.md#recordings), and the
  [time range component](../design/components.md#time-range-and-marked-spans).

The owner's report was four findings, not a taste review:

1. The bar under the slider was unintelligible.
2. The picture could be selected but did not play.
3. The video clock and the selector clock did not match.
4. The controls took roughly half the screen before the picture.

The appliance screenshot showed "Playing 10:28" beside a frame whose burned-in clock read
10:19:43, a striped coverage bar from 00:00 to 18:11, and a control card that pushed the wall to
the bottom of the viewport.

## Finding 1: the coverage bar became a barcode

- Evidence: the separate `#playback-timeline` SVG drew one `rect` per segment with a dashed
  stroke. On a day of short segments that is hundreds of 1 px stripes. At 1280 px a 24 hour span is
  under one pixel per minute, so the detail was unrenderable as well as unreadable.
- Diagnosis: the page had two time visuals, a slider for the minute and a second bar for
  coverage, and the second one tried to draw every segment. Two previous passes changed the span
  positions and the legend; neither removed the second control.
- Fix: the coverage is painted into the slider's own track, behind the thumb, as hourly buckets.
  The separate bar, its legend and its SVG are gone. The fill layer is one SVG inside the rail,
  one `rect` per hourly cell, with a fill and no stroke. A cell is recorded when any footage
  overlaps it; a gap shows only when a whole cell is empty. The exact ranges remain in the
  collapsed "Recorded coverage across all cameras" disclosure below the picture.
- Why hourly: at 360 CSS pixels a full-day rail is about 13.7 px per hour, which reads at a glance;
  a quarter-hour bucket would be 3.4 px and would return to noise. The track keeps 24 hourly cells
  on a normal day (25 on a fall-back day) because the rail's bounds are the recorded extent, not the
  calendar day. The file header records the measured 13.7 px/hour.
- Evidence: `TestPlaybackCoverageBucketsAreHourlyAndNotAStripe` asserts 24 hourly cells for a
  24 hour extent, a real gap cell, and clipped first and last cells. The browser `layout-gap` case
  reads three cells (08:00 recorded, 09:00 gap, 10:00 recorded), confirms adjacent cells touch, and
  confirms every cell has a fill and no stroke.

## Finding 2: a still frame that claimed to be playing

- Evidence: the video element is the picture. The page used `hls.js` whenever
  `Hls.isSupported()` returned true, including Safari, and used native HLS only as a fallback.
  The owner's Safari screenshot shows the native video element and a stalled frame. The page set
  the transport word from a `Date.now()` ticker, not from the media, so a decoder stall still read
  "Playing" and the button still said "Pause".
- Diagnosis: two defects stacked. The engine choice contradicted
  [ADR 0043](../adr/0043-recorded-playback-uses-frigate-hls-through-the-agent.md), which intends
  native HLS on Safari, and the transport was not media-driven. Upstream Frigate VOD playlists can
  contain empty fMP4 fragments that strict Apple decoders reject
  (<https://github.com/blakeblackshear/frigate/discussions/23452>, checked 2026-12-13); the user's
  stalled frame is consistent with that path, and the timer turned it into a false "Playing".
- Fix: Apple platforms use native HLS first; `navigator.vendor` and the iOS user agent decide the
  platform because desktop Chromium also answers "maybe" to `canPlayType`. `hls.js` is the
  fallback for every other MSE browser. The transport word now follows `playing`, `waiting`,
  `stalled`, `error` and `ended`. An opening or stall that does not recover in 12 or 10 seconds
  names the failure, hides the black video box and shows "The browser could not start the
  recording." with the next action. The picture is no longer selectable or draggable: the pane and
  video set `user-select: none` and the video is not draggable. A click on the picture toggles the
  same play/pause action, and the video becomes a keyboard target only after its first real frame,
  so the loading overlay cannot cover a focusable control. The accessible name is on the video.
- Evidence: the browser `playing` case clicks the picture, sees Pause then Play, and checks pause
  and resume. `stalled` and `player-failure` assert every pane ends unavailable, the video boxes
  are hidden, and the page carries the named alert. Chromium still uses `hls.js` and the browser
  check records that path. Safari itself is not available in this container; the evidence for the
  engine choice is the platform rule and the screenshot's native player chrome. A reader can
  reproduce on macOS Safari by opening a recorded minute with a Frigate VOD playlist that contains
  an empty fragment and watching whether the page now says "Waiting" or names the stall instead of
  advancing a timer.

## Finding 3: the readout was a second clock

- Evidence: the readout was `cursor + elapsed wall time`. The media element's `currentTime` was
  never read back. The screenshot's 10:28 readout and 10:19:43 frame is the stall plus the timer,
  not eight minutes of playback.
- Diagnosis: the cursor was applied only as a page query. The media URL started at the requested
  cursor and the page assumed the picture began there; the server did not tell the browser which
  instant the first decoded frame represented.
- Fix: the server sends each tile's `data-playback-media-start`, the start of the recording row
  that covers the cursor, capped so the media window stays inside the 7200 second ceiling. The
  browser seeks each video to `cursor - mediaStart` on metadata, then computes the wall clock as
  `mediaStart + currentTime`. The readout, the slider position, the time entry and the one-minute
  links all come from that one value. A seek that clamps shows the actual minute in the pane
  ("Showing 10:19.") instead of the asked minute.
- Evidence: `TestPlaybackMediaStartUsesTheCoveringSegment` covers the covering-row start, the
  window ceiling and the no-coverage case. The browser `playing`, `seek-back` and `paused` cases
  assert that the readout equals the media clock after load and after the back-minute navigation,
  and that `currentTime` actually advances while the transport says Playing. The fixture's segments
  start three seconds before the wall minute, so the seek is not a no-op. The `ended` case waits for
  the sixteen second fixture to finish and asserts that the last frame stays, the word is "End of
  recording", the button offers Play, and the URL did not move.

## Finding 4: the controls ate the picture

- Evidence: at 1280x800 the old card, hint, readout, rail, legend and disclosure pushed the wall
  top past 680 px. The page had no room for the picture.
- Diagnosis: every control was its own block in a card, the time hint was visible, the coverage
  had a caption and key, and the disclosure was open in the card above the wall.
- Fix: one compact toolbar holds the day, time, Open, the readout and the transport on one row at
  desktop widths and wraps at 360. The coverage is the rail's track. The exact ranges disclosure
  and the retention promise sit below the picture, collapsed or one line. The degraded band also
  sits below the picture so it cannot push the picture down. At 360 the wall is square, so the
  picture is at least as tall as it is wide. The browser check asserts the wall top is at most 40
  percent of the 1280x800 viewport and that the 360x800 wall is at least square.
- Evidence: the browser run at the four widths, `recordings-playing-1280x800.png` (wall top
  310 px) and `recordings-playing-360x800.png` (328 by 328 picture).

## Residual tolerance

Frigate starts a VOD playlist at a keyframe when the requested start is inside a recording file, and
its API does not expose that keyframe's timestamp. The server avoids the case by asking for the
covering recording row's own start; when the two hour media ceiling forces an earlier start than the
row, the first frame can be up to one keyframe interval before the advertised instant. The readout is
therefore exact to the segment the server asked for and to the media's own position, with a residual
tolerance of one keyframe or segment interval. That is a seconds-scale bound, not the minutes-scale
timer drift the owner saw.

## What was not reproduced

The Safari stall itself was not reproduced in this container: the browser check runs Chromium
only, and no Safari or iOS runtime is available. Chromium plays the fixture through `hls.js`, and
the page's media-event and seek assertions run there. The engine choice for Safari is a platform
rule, not a claim that the empty-fragment stall is fixed upstream; if native HLS also stalls, the
page now names the stall instead of advancing a false clock. A reader with a Mac can reproduce by
opening a recorded minute whose VOD playlist contains an empty fMP4 fragment and checking the
transport word and the frozen readout.

The coverage choice at 360 was to keep hourly buckets, not remove the visual strip: 13.7 px per
hour at a full-day extent is readable, and the one-camera fixture's three-hour track shows the
one-hour gap unmistakably at 360. The text disclosure remains the exact record and the fallback
for a shorter than 6 px bucket.

## Review record

- Page: Recordings. Route: `/ui/recordings`. Template: `playback.html`.
- Widths: 360x800, 390x844, 1280x800, 1920x1080.
- States: default day, playing, paused, ended, scrubbing, back one minute, four-camera gap,
  one-camera layout gap, minute gap, opening and pause, stalled, rejected play, out of day, outside
  retention, no recordings, media unavailable, no JavaScript.
- Flow: Q11 to Q16 are `n/a`; the page is a read-only GET, and the minute seek is the same route's
  `at` parameter, whose contract did not change.

| Question | Result and evidence |
| --- | --- |
| Q1 job and primary action | Pass. The job is to watch one retained minute and move it. Zero filled buttons; the play/pause control is the primary action. |
| Q2 first three things | Pass. At 360 and 1280: the Recordings title, the day/time/clock toolbar, then the picture and its coverage track. The wall is the largest region at both widths. |
| Q3 tokens | Pass. `make design-check` passes; the 8 px track uses `--space-8`, the fill uses `--color-text`, the boundary uses `--color-border-control`; no raw value or shadow. |
| Q4 widths and height | Pass. Four-width screenshots; wall top 313 px at 1280x800 (39 percent), wall 328x328 at 360x800, 358x358 at 390x844; no horizontal overflow. |
| Q5 states | Pass. Opening, playing, waiting, paused, ended, scrubbing, gap, unavailable, retention, out-of-day, media unavailable, player failure and no JavaScript were walked; each names its state and next action. |
| Q6 keyboard | Pass. Day, time, Open, Back, Pause, Forward, Live, rail, then the picture after its first frame; focus ring on the rail and inset on the picture; no covered control in the loading state. |
| Q7 errors | Pass. A failed or stalled load names "The browser could not start the recording." in the pane and the alert, and the next action is Open the next minute or Play. |
| Q8 labels and targets | Pass. Day, Time, Recorded time and Recorded video labels; 44 targets; the loading overlay never covers a focusable video. |
| Q9 copy | Pass. Sentence case; "Recorded time", "Scrubbing", "End of recording", "Cannot play"; no "playback" or "VOD" in primary copy. |
| Q10 identifiers | Pass. No Frigate, path, host, status code or internal engine name reaches the page. |
| Q11 to Q16 transitions | `n/a`. The route is a GET; the minute seek keeps the canonical `?day=&start=&end=&at=` contract and the default-day/time-entry cases already cover reload, bookmark and result. |
| Findings | The four reported defects are fixed. No blocker or major is open. The Safari evidence gap is stated above; the fixture's 16 second end is now the `ended` case. The 13.7 px/hour full-day bucket at 360 is judged readable and is the stated reason the visual strip stayed. |

## Checks

- `PATH=/usr/local/go/bin:$PATH make check`: pass.
- `cd tests/browser && npm ci && make ui-browser-check`: pass, 0 failures. The run's screenshots
  were read at 360x800, 390x844, 1280x800 and 1920x1080, including the playing, gap, layout-gap,
  no-JavaScript and expanded-disclosure states.
- The Safari path is stated as unverified above; the Chromium engine path is recorded in the run's
  NOTE line.
