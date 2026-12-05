# Recordings first slice: one wall at one minute, HLS through the agent

- Date: 2026-12-05
- Status: landed 2026-12-05 as the first [BIT-025](../plan/implementation-plan.md#bit-025-playback-and-recording-timeline)
  slice. The decisions in
  [ADR 0043](../adr/0043-recorded-playback-uses-frigate-hls-through-the-agent.md) and
  [ADR 0044](../adr/0044-recordings-is-one-wall-with-one-time-cursor.md) remain Proposed until the
  maintainer accepts them. Design-layer entries in
  [components.md](../design/components.md#time-range-and-marked-spans),
  [patterns.md](../design/patterns.md#recordings), [flows.md](../design/flows.md), and
  [copy.md](../design/copy.md#glossary).
- Type: `UX`, `PLAN`, and the first agent and frontend implementation of the slice.
- Scope: the recordings handler and media proxy under `agent/internal/ui/`, the playback template and
  player, the shared live-layout cookie path, the browser fixture, and the design documents. No
  schema, renderer, Frigate configuration, or image change.
- Related: [BIT-025](../plan/implementation-plan.md#bit-025-playback-and-recording-timeline),
  [BIT-047](../plan/implementation-plan.md#bit-047-nearest-recording-lookup),
  [BIT-024](../plan/implementation-plan.md#bit-024-event-list-and-review),
  [Frigate assessment](../research/frigate-assessment.md#recordings-and-playback-verified-2026-12-05),
  [the live wall note](2026-11-27-nvr-grid-wall.md),
  [compact wall controls](2026-11-28-compact-wall-controls.md).

## The finding

The appliance can watch now and cannot show what happened. That is the first thing an owner asks of a
recorder after the pictures are working, and it was the one NVR surface with no design, no destination
and no media path. [BIT-025](../plan/implementation-plan.md#bit-025-playback-and-recording-timeline)
described a recording browser, but it was written before the live wall existed, before the media path
was decided, and while the event list was assumed to arrive first. Nothing in it could be implemented
without deciding two things: how a browser reaches recorded video, and what the smallest surface worth
shipping is.

## What was decided

1. Recorded video is Frigate HLS VOD, proxied through `bitternd` under the administrator session, with a
   pinned hls.js for MSE and native HLS on Safari. The clip endpoint is not the path because it cannot
   seek, Frigate sends no CORS headers so a proxy is required, and the content security policy needs no
   change ([ADR 0043](../adr/0043-recorded-playback-uses-frigate-hls-through-the-agent.md)).
2. The page is one wall with one time cursor, not a camera browser. `/ui/recordings`, titled
   "Recordings", between Live and Status, with `?day=&at=` as persistent state and one transport row
   ([ADR 0044](../adr/0044-recordings-is-one-wall-with-one-time-cursor.md)).
3. A new design pattern (PB1 to PB12) and a new component (time range and marked spans). The pattern
   needs an ADR because the evolution row says "An ADR as well when the pattern changes a contract with
   the agent, the route set, or a release promise", and this one does all three.

## The scope split

In and shipped: the wall at one retained minute, the shared cursor, play, pause and the scrubbing
state, one minute back and forward, the day control limited to days with recordings inside the
retained window, HLS playback, the gap, out-of-window, camera-unavailable, degraded-section and
media-unavailable states, the retained-window copy, and the no-JavaScript form.

Out, deliberately: event clips and event playback, thumbnails from recordings, export, audio, a
per-pane recorded quality choice, full screen, a camera-scoped recordings destination, and the
nearest-recording jump. These remain the rest of BIT-025 and BIT-047.

The BIT-024 dependency does not block the slice. Clips live inside event review, and a wall at a minute
needs no event. The implementation plan keeps its original scope text and records the split beside it,
so a later reader sees both the original intent and what shipped.

Two departures from the reviewed spec are worth naming because they are decisions, not omissions:

- PB4 no longer promises a nearest recorded minute. The review approved the pattern with the sentence
  "No recording at HH:MM." and the rail as the evidence of where footage is;
  [BIT-047](../plan/implementation-plan.md#bit-047-nearest-recording-lookup) adds the bounded lookup and
  the sentence that may follow it. Inventing the copy before the lookup exists would have promised a
  number the page cannot prove.
- PB11 is implemented, not gated. The server renders the day control, the readout, one "Open"
  submit, the JavaScript-requirement sentence and the Live exit. The rail, transport and wall are
  hidden until `playback.js` initialises, so a browser without JavaScript is never promised a player.
  PB5's stream glyphs stay deferred, because the renderer records the main profile only, so there is
  nothing to choose between.

## What shipped

| Layer | What landed |
| --- | --- |
| Server | `GET /ui/recordings` resolves one local day and one minute, the retained-day picker, the aggregate rail bounds, the saved wall layout, and the pane states. `GET /ui/recordings/media/{camera}/{start}/{end}/{file}` proxies the pinned Frigate HLS VOD under the administrator session. A 401 becomes one top-level sign-in, a 404 or 502 becomes the pane gap, and no Frigate URL, camera address or credential reaches the HTML, the player data or the logs ([playback.go](../../agent/internal/ui/playback.go), [playback_media.go](../../agent/internal/ui/playback_media.go), [playback_frigate.go](../../agent/internal/ui/playback_frigate.go)). |
| Template | The day control is its own GET form, so changing the day never carries the old rail minute. The rail form carries the day and `at`. The transport, the degraded band and the wall are hidden until the player initialises. The no-JavaScript page is the day form, the readout, one "Open" submit, the JavaScript sentence and the Live exit ([playback.html](../../ui/templates/playback.html)). |
| Player | The pinned hls.js 1.7.4 takes over in Chromium and native HLS is the Safari fallback. Play, pause, one-minute steps, the native range with its arrow, Home and End semantics, the scrubbing state with a held picture and a "Showing HH:MM." pane line, the URL sync on pause, the 401 sign-in, and the hidden transport word when no pane can play ([playback.js](../../ui/static/playback.js)). |
| Layout | The wall uses the live wall's six layouts and now reads the same per-device layout cookie. The cookie path moved from `/ui/live` to `/ui`; the next live layout write expires the legacy path so one name does not carry two values ([live_layout.go](../../agent/internal/ui/live_layout.go)). |
| Styles | The rail, the 44 band with the 24 thumb, the current-hour border and outline, the marked-span patterns, the 48 pixel pane header reserve, the degraded band, and the failed badge use the existing tokens ([bittern.css](../../ui/static/bittern.css)). |
| Browser cases | Nine recordings variants at four widths: playing, paused, scrubbing, four-camera gap, one-camera gap from the saved layout, out-of-day, nothing retained, media unavailable, and no JavaScript. The five player variants with a visible disclosure also write an `-expanded` image; the no-JavaScript page writes one too because its hidden rail form still contains the native `details` ([recordings.mjs](../../tests/browser/recordings.mjs), [routes.json](../../tests/browser/routes.json)). |
| Documentation | The component entry and the changelog now record the rendered template and the browser cases; the pattern's PB11 row records the case instead of a gate. The layout cookie path and the URL form are named below. |

## Review evidence, 2026-12-05

Command: `PATH=/tmp/go/bin:$PATH make ui-browser-check`. Result: 0 failures and 8 warnings, all
pre-existing live-view warnings for a `select` label at 24 by 24; no recordings screen produced a
warning. The run checked 276 of 276 route-width screens, wrote 280 screenshots, and confirmed the
player path in its output:

```
NOTE desktop recordings-playing (...)
  - Chrome recorded player paths: hls, hls, hls (native HLS canPlayType: maybe)
```

The recordings images read in colour at 360x800, 390x844, 1280x800 and 1920x1080 were
`recordings-{playing,paused,scrubbing,gap,layout-gap,out-of-day,nothing-retained,media-unavailable,no-javascript}-<width>.png`,
and the `-expanded` copies for playing, paused, scrubbing, gap and layout-gap. The 360 and 1280
images for playing, gap, layout-gap and media unavailable were read again in greyscale: the rail's
full, gap and current-hour marks, the degraded band and the failed badge all survive without
colour. The current-hour mark is a 2 pixel surface border plus a 2 pixel text outline, not a
colour.

Keyboard and transition evidence from the same fixture at 1280: tab order was skip link, brand,
header navigation, sign out, `select#playback-day`, `button#playback-show`, `input#playback-cursor`,
`summary` "Recorded times", Back 1 minute, Pause, Forward 1 minute, Live, then the end of the
document. End, Home and ArrowRight on the rail reached the last, first and next minute. The day form
submitted `/ui/recordings?day=2026-12-05` with no `at`; the rail settled at
`?day=2026-12-05&at=1796464800` and read 10:00; Forward 1 minute read 10:01; reload kept 10:01;
Back returned to 10:00; Pause held 10:30 in the URL, the range and the readout, and reload kept
10:30. A signed-out GET returned
`/ui/login?next=%2Fui%2Frecordings%3Fday%3D2026-12-05%26at%3D1796466600`, and sign-in returned to the
same recording. With JavaScript disabled, the day form, the Open submit, the readout, the sentence
and the Live exit were visible; the rail, transport and wall were not.

| Question | Answer | Evidence |
| --- | --- | --- |
| Q1 | pass | The job is one wall at one retained minute. Playing, paused, scrubbing and gap have zero filled buttons; the out-of-day and nothing-retained cards each carry one filled next action, and the media-unavailable card carries one secondary repair action. |
| Q2 | pass | At 360 and 1280 the first fixations are the title, the control card with the readout, then the wall or its state. The control card is the loud region; the wall is the largest object. |
| Q3 | pass | `make design-check` passed. The change adds no literal, shadow, second weight or `clamp()`; the new values are `--space-48`, the degraded tokens and existing controls. |
| Q4 | pass | No horizontal scroll at 360, 390, 1280 or 1920; the pane header reserve removes the 360 overlap; the long day label is gone; the 1920 wall uses the full width. The one open-disclosure clip at 1280 is a deferred minor. |
| Q5 | pass | Playing, paused, scrubbing, gap, one-pane gap, out-of-day, nothing retained, media unavailable, no JavaScript and the degraded section were walked; the fixed findings below are the record. |
| Q6 | pass | The tab order is day, rail, transport, then the end of the document; the wall carries no tab stop or pane control. End, Home and ArrowRight work on the native range; focus rings are the shared global ring. |
| Q7 | n/a | The page has no validating form. The day form is one GET select and cannot produce a field error. |
| Q8 | pass | The day and rail have visible labels and matching accessible names; the rail is 44 tall with a 24 thumb; the summary and action links are 44; the in-sentence controls are above 24. The browser check reported no recordings target warning. |
| Q9 | pass | Sentence case throughout. "Recordings", "recording", "Live", "Open" and "Status" keep one noun per object. The duplicate "UTC (UTC)" is gone; the meta states the zone and the readout carries it. |
| Q10 | pass | Primary copy has no path, status code, Frigate URL, credential, HLS or service name. The media path exists only in the video `src`; the Open actions name their destinations. |
| Q11 | pass | Header, bookmark, pasted `?day=&at=` and the session `next` all reach the wall; the day form carries only the day; the out-of-day and nothing-retained states name the ask. |
| Q12 | pass | Open 08:00 lands the first recording; Open 5 Dec 2026 lands the nearest recorded day; Open status lands status; Open cameras lands the camera list; Live and Open live land live. |
| Q13 | pass | Back after a rail settle or a step returns the previous GET and never resubmits a mutation; pause uses `replaceState` and leaves the held minute in the current entry. |
| Q14 | pass | Every state is GET at 200. Reload keeps the minute, the day, the out-of-day ask and the unavailable state; the no-JavaScript submit is GET. |
| Q15 | pass | The media failure renders no player and one status action; a day outside retention keeps the day and offers the nearest recorded day; an out-of-range minute names the first or last recording; a failed camera summary gets the pane, the band and Open cameras. |
| Q16 | n/a | No secret or value moves between devices in this flow. |

Findings fixed in this change, in the professional-test format:

- [Major] Q5 PB11 at `/ui/recordings`, no JavaScript, all widths: the transport, the Pause button
  and the loading wall rendered without the player script. The owner was promised a player that
  could not start. Fix: hide the rail form, transport, degraded band, transport word and wall by
  default and unhide them from `playback.js`; the browser case asserts none is visible.
- [Major] Q4 Q5 at 360, gap: "Recordings are not available for Side gate." rode up over the camera
  name because the centred state text had only a 24 pixel top reserve. The owner could not read the
  pane. Fix: shorten the line to "Side gate is not available.", reserve 48 pixels for the pane head
  and clip the state box; the four-width screenshots show the line inside the pane.
- [Major] Q11 Q14 at the day control: the day submit was inside the rail form, so choosing another
  day carried the old day's `at` and landed out-of-day. The owner could not change day. Fix: split
  the day form from the rail form; the day submit carries only `day`, and the rail form carries its
  hidden day and `at`.
- [Major] Q5 PB3 at scrubbing: the readout followed the drag but the picture kept playing and no pane
  said which minute it still showed. The owner could read a frame as the target minute. Fix: freeze
  the pictures, stop the ticker, and show "Showing HH:MM." on every playing pane; a browser case and
  a screenshot now cover the state.
- [Major] Q5 PB8 at media unavailable: the card had no failed badge, two actions, and "The recording
  service did not answer" in primary copy. The owner could not tell the state or the one repair
  path. Fix: add the "Not working" badge, keep one "Open status" action, and start the sentence with
  "Bittern cannot read the recordings".
- [Major] Q1 Q5 at the saved wall: the layout cookie was scoped to `/ui/live`, so the recordings
  wall ignored the owner's saved layout. Fix: scope the cookie to `/ui`, expire the legacy path on
  the next write, and add the one-pane saved-layout browser case.
- [Major] Q5 at a wall where nothing can play: the Pause button was visible because the `.button`
  display rule beat `[hidden]`, and the transport word said "Paused" with no player. Fix: hide the
  button with a recordings rule and hide the word when no pane can play; the one-pane gap case
  checks both.
- [Major] Q5 PB8 at out-of-day: the asked minute was in the card but the readout was absent. Fix:
  render the readout for the out-of-day state as well, without the rail or a player.
- [Minor] Q2 Q6 at "Recorded times": the disclosure had no visible marker. Fix: use the shared
  `.disclosure` component so the triangle and open border are present.
- [Minor] Q9 Q10 in the zone line: "Times are shown in UTC (UTC)" and nested parentheses for a named
  zone. Fix: state `ZoneSuffix` once, for example "UTC" or "CET (UTC+01:00)".
- [Minor] Q4 at 390, nothing retained: the day label truncated as "5 Nov 2026 (not retaine". Fix:
  keep the option label "5 Nov 2026" and let the state sentence carry the retention.
- [Minor] Q8 at no JavaScript: the Live exit was a 33 by 27 inline link. Fix: put it in the action
  links row at 44 by 44.
- [Minor] Q5 at a camera-unavailable pane: the pane named the camera but the page offered no
  contextual repair. Fix: the degraded band adds "Open cameras" at 44 by 44.
- [Minor] Q9 Q12 at the empty wall: the sentence named Cameras but the card offered only Open live.
  Fix: the sentence names the offered action, and the Go test covers the empty state with a stored
  one-pane layout that assigns no camera.

Deferred findings, with the owner:

- [Minor] Q4 at 1280, "Recorded times" open: the wall shrinks until a pane's state line can clip.
  The default state is clean and the disclosure is optional; [BIT-025](../plan/implementation-plan.md#bit-025-playback-and-recording-timeline)
  owns the layout change that keeps the wall readable while the disclosure is open.
- [Minor] Q11 Q14 at the URL: ADR 0044 and [flows.md](../design/flows.md) state `at=HH:MM`; the
  shipped page writes the minute as Unix seconds. Reload, bookmark and paste all work with the shipped
  form. [OQ-52](../open-questions.md#open-questions) decides the readable form; the page keeps the
  shipped form until then.
- [Minor] Q5 at the degraded band: the band is server-rendered from the pane's recording presence. If
  the browser cannot decode HLS, the pane changes to "cannot be shown in this browser" but the band
  still says the server-side count. The fixture decodes every HLS pane, so this path is not
  screenshotted; [BIT-025](../plan/implementation-plan.md#bit-025-playback-and-recording-timeline)
  owns a client-side band update.

## Verified media facts, 2026-12-05

Read from the pinned Frigate 0.18.3 source, its API schema, its nginx config, the media handler and its
recordings documentation. No Frigate image was run for these facts, so nothing here rests on a live
observation; the browser fixture is a documented HLS stub, not Frigate. The VOD paths belong to the pin
review.

- `GET /vod/{camera}/start/{s}/end/{e}/master.m3u8` returns an HLS VOD playlist for an arbitrary range,
  over fMP4 and keyframe-aligned segments. A seek is a new playlist.
- `GET /api/{camera}/start/{s}/end/{e}/clip.mp4` returns one MP4 and does not honour `Range`, so it
  cannot be seeked. It is not the playback path (0.18.3 API schema and media handler).
- A range with no media answers 502 in 0.18.3, because the 502-to-404 mapping that used to sit in front
  of the VOD route is gone, so the caller maps it to the page's no-recording state rather than an
  internal error (0.18.3 nginx config).
- The recordings summary endpoints return recorded seconds per day, and `GET /api/{camera}/recordings`
  answers a bounded window. Together they give the day control its days and the rail its first and last
  recorded minute, without a whole-day scan.
- Frigate sends no CORS headers on media (0.18.3 nginx config and API handlers). `/vod` is behind the
  API's auth check on 8971 and is reachable unauthenticated on the loopback 5000 surface, which is how
  `bitternd` already talks to the API.
- Frigate's own multi-camera history plays a preview MP4 rather than N full HLS sessions. That is the
  upstream evidence that N sessions is the expensive shape.
- The recorded stream is the main profile: one FFmpeg input per camera with the roles `detect` and
  `record` on the main path, and no per-stream recording field in the schema.

## Known limits

- N simultaneous HLS sessions for N panes. The recordings wall inherits the live layout ceiling, and MSE
  buffers in the browser make a sixteen-pane recorded wall heavier than a sixteen-pane live one. The
  phone width is the case to measure first.
- The rail resolves its marked spans to the hour, not the minute. It spans the first to last recorded
  minute and draws one cell per recorded hour, so a partial hour at either end is not drawn to scale;
  the readout is the only precise value. The rail cannot resolve a minute by pointer position at any
  acceptance width, about 0.23 pixels per minute at 360 and about 0.86 at 1280.
- No nearest-minute jump. A gap is left by stepping or dragging until [BIT-047](../plan/implementation-plan.md#bit-047-nearest-recording-lookup)
  lands.
- No event clips, no thumbnails from recordings, no export, no audio.
- The page names a minute only where the bounded queries returned one. Where they did not, it names the
  day and the fact, and no bound.
- The URL stores the minute as Unix seconds, not the `HH:MM` form in ADR 0044 and flows.md. The
  readable form is [OQ-52](../open-questions.md#open-questions) and is not changed by this slice.
- The player is pinned at hls.js 1.7.4. Its licence row and SHA-256 are in
  [THIRD_PARTY_NOTICES.md](../../THIRD_PARTY_NOTICES.md); the file is never loaded from the network.
- The open "Recorded times" disclosure at 1280 shrinks the wall; at its smallest, a state line can
  clip. The default state is the tested one; the layout follow-up is in BIT-025.

## What this note does not change

No schema, renderer, Frigate configuration, image, or accepted ADR. ADR 0043 and ADR 0044 stay
Proposed; the implementation follows them and records the one URL departure above instead of editing
their decision text. The glossary row in [copy.md](../design/copy.md#glossary) remains the place a new
owner word enters, and this slice adds no new owner word.

## Next step

The remaining BIT-025 work is event clips and event playback, thumbnails from recordings, export,
audio, a per-pane recorded quality choice once the schema records a second stream, full screen, a
camera-scoped recordings destination, and the nearest-minute lookup in
[BIT-047](../plan/implementation-plan.md#bit-047-nearest-recording-lookup). The next proof is a real
Frigate run on the bench: play across a real segment boundary, seek into a real gap, and confirm the
media proxy's auth and no-store behavior with the pinned image. The browser fixture remains the
regression floor in the meantime.
