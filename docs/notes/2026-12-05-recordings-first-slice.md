# Recordings first slice: one wall at one minute, HLS through the agent

- Date: 2026-12-05
- Status: design decided, implementation not started. Decisions in
  [ADR 0043](../adr/0043-recorded-playback-uses-frigate-hls-through-the-agent.md) and
  [ADR 0044](../adr/0044-recordings-is-one-wall-with-one-time-cursor.md). Design-layer entries in
  [components.md](../design/components.md#time-range-and-marked-spans),
  [patterns.md](../design/patterns.md#recordings), [flows.md](../design/flows.md), and
  [copy.md](../design/copy.md#glossary).
- Type: `UX` and `PLAN`, with a verified upstream section.
- Scope: `docs/` only. No template, stylesheet, agent code or vendored file changed, so there is no
  browser run and no screenshot in this note.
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

In: the wall at one retained minute, the shared cursor, play and pause, one minute back and forward,
the day control limited to days with recordings inside the retained window, HLS playback, the gap,
out-of-window, camera-unavailable and media-unavailable states, the retained-window copy, and the
no-JavaScript form.

Out, deliberately: event clips and event playback, thumbnails from recordings, export, audio, a
per-pane recorded quality choice, full screen, a camera-scoped recordings destination, and the
nearest-recording jump.

The BIT-024 dependency does not block the slice. Clips live inside event review, and a wall at a minute
needs no event. The implementation plan keeps its original scope text and records the split beside it,
so a later reader sees both the original intent and what shipped.

Two departures from the reviewed spec are worth naming because they are decisions, not omissions:

- PB4 no longer promises a nearest recorded minute. The review approved the pattern with the sentence
  "No recording at HH:MM." and the rail as the evidence of where footage is;
  [BIT-047](../plan/implementation-plan.md#bit-047-nearest-recording-lookup) adds the bounded lookup and
  the sentence that may follow it. Inventing the copy before the lookup exists would have promised a
  number the page cannot prove.
- PB11 is gated in this slice, not deferred. The server renders the day control, the readout, one
  "Open" submit, the JavaScript-requirement sentence and the Live exit. PB5's stream glyphs stay
  deferred, because the renderer records the main profile only, so there is nothing to choose between.

## Verified media facts, 2026-12-05

Read from the pinned Frigate 0.18.3 source, its API schema, its nginx config, the media handler and its
recordings documentation. No image was run for this note, so nothing here rests on a live observation.
The VOD paths belong to the pin review.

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
- The rail cannot resolve a minute by pointer position at any acceptance width: about 0.23 pixels per
  minute at 360 and about 0.86 at 1280. The rail is the coarse control and the readout is the truth.
- No nearest-minute jump. A gap is left by stepping or dragging until BIT-047 lands.
- No event clips, no thumbnails from recordings, no export, no audio.
- The page names a minute only where the bounded queries returned one. Where they did not, it names the
  day and the fact, and no bound.
- The player is a new runtime dependency. Its version, checksum and licence row belong to the frontend
  change, which also owns the file.

## What this note does not change

No template, no stylesheet, no agent code, no vendored file, no `THIRD_PARTY_NOTICES.md`, no open
question, and no accepted ADR. No copy-inventory row was added, because the inventory lists current
violations in existing templates and this surface has none yet; the glossary row in
[copy.md](../design/copy.md#glossary) is the place a new word enters. The media path is decided, so no
open question was added for it, and the per-stream recording question was checked and is answered by the
renderer and the schema, so it was not added either.

## Next step

Implement the pattern and the component against a recorded fixture: the wall, the cursor in the URL, the
transport, the rail with its spans, and the four unavailable states. The first proof is a browser case
that seeks inside a retained window, plays across a segment boundary, and shows the gap state, at four
widths. The second is the test that no Frigate URL, camera address or credential reaches the HTML or the
player data.
