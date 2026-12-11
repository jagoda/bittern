# Recordings playback fixes: the newest day, the real HLS names, and a minute rail

- Date: 2026-12-09
- Status: landed 2026-12-09 as a correction to the first
  [BIT-025](../plan/implementation-plan.md#bit-025-playback-and-recording-timeline) slice. The
  decisions in [ADR 0043](../adr/0043-recorded-playback-uses-frigate-hls-through-the-agent.md) and
  [ADR 0044](../adr/0044-recordings-is-one-wall-with-one-time-cursor.md) are unchanged; this note
  corrects the implementation and the affected design claims.
- Type: `UX`, `PLAN`, and the second agent and frontend implementation pass.
- Scope: the recordings handler, media proxy and player, the recordings template and styles, the
  browser and QEMU fixtures, the design documents, and the Frigate research claim for the no-media
  answer. No schema, renderer, image, or accepted ADR decision text changed.
- Related: [BIT-025](../plan/implementation-plan.md#bit-025-playback-and-recording-timeline),
  [BIT-047](../plan/implementation-plan.md#bit-047-nearest-recording-lookup),
  [the first-slice note](2026-12-05-recordings-first-slice.md),
  [Frigate assessment](../research/frigate-assessment.md#recordings-and-playback-verified-2026-12-05),
  [OQ-52](../open-questions.md#register), [OQ-53](../open-questions.md#register).

## Findings

1. **The default day looked like an empty appliance.** The page opened on today, filtered the day
   picker to days with footage, then re-inserted today as a disabled selected option. A normal day
   with no footage therefore used the "Nothing retained" copy that belongs to a day older than the
   retention window. The records/QEMU fixture also recorded events only (`continuous.days: 0`,
   `motion.days: 0`) while the renderer records continuously and by motion for
   `storage.recording.retention_days`, so playback acceptance could see a day that looked event-only.
2. **The media proxy accepted the fixture, not Frigate.** The allowlist took `master.m3u8`,
   `index.m3u8`, `init.mp4` and `segment-N.m4s`, while the pinned 0.18.3 nginx-vod build emits
   `index-v1[-a1].m3u8`, `init-v1[-a1]-x3.mp4` and `seg-N-v1[-a1]-x3.m4s`. The playlist rewrite also
   produced `/ui/recordings/media/{camera}/start/{s}/end/{e}/{file}` while the route is
   `/ui/recordings/media/{camera}/{s}/{e}/{file}`, so an absolute child URI could not resolve.
   `URI="..."` attributes were not rewritten, and the player marked a pane playing on
   `MANIFEST_PARSED` before a frame existed.
3. **The rail was one equal cell per hour and the bounds were raw seconds.** The range bounds used
   raw segment seconds while the cursor was minute-floored, so a boundary could falsely report an
   out-of-day minute. The rail could not show where a span actually started or ended, and there was no
   minute-level way to enter a wall time.
4. **Inline styles are blocked.** Moving the rail marks to per-span inline `left` and `width` made the
   browser check report a content-security-policy failure. The page sends
   `style-src 'self'`, so the marks are SVG geometry attributes (`x`, `width`) set by the server and
   the playhead `x` set by `setAttribute`; no inline style is used.

## What changed

| Layer | Change |
| --- | --- |
| Day and copy | An absent `day` lands on the newest retained day with recordings, not today. An explicitly asked day is kept even when it is empty. A retained empty day says "No recordings on this day. Bittern has no recording on 9 Dec 2026."; only a day older than retention says it is outside the 14-day retention window. The meta says recordings are kept for up to 14 days. |
| Time entry | A labelled native `<input type="time" step="60">` sits beside the day control under one Open action. `time=HH:MM` is resolved against the chosen day and redirected to the canonical `day` and `at` URL; no second URL contract was added. |
| Rail | The handler queries the selected day's segments once per displayed camera, unions them across the wall, and positions recorded spans and gaps by time. The range floors the first minute and ceils the last to whole minutes; the default cursor is the last recorded minute. A minute without a segment is a server-rendered gap, not an Opening player. |
| Media names | The allowlist takes the 0.18.3 family, the pre-0.18.3 fallback, and the old fixture names: `master.m3u8`, `index[-v1][-a1].m3u8`, `init[-v1][-a1][-x3].mp4`, `seg-N-v1[-a1][-x3].m4s`, and `segment-N.m4s|.ts`. File names are anchored, length-capped, and reject `/`, `\`, `%` and `..`. |
| Query | A bounded query of at most 512 bytes with no control characters is accepted on media and forwarded unchanged. Frigate propagates a playlist request's args into every child URI. |
| Playlist rewrite | Rewrites standalone `/vod/...` paths and absolute same-origin URLs, plus `URI="..."` on `#EXT-X-MAP`, `#EXT-X-KEY`, `#EXT-X-MEDIA`, `#EXT-X-SESSION-KEY` and `#EXT-X-I-FRAME-STREAM-INF`. Relative child URIs are left alone; foreign origins and `data:` URIs are removed; query, fragment, CRLF and idempotence are preserved. |
| Player | The loading line stays until the video reaches readyState 2 or fires `playing`; parsing a manifest is not a frame. A rejected muted play retries once on `loadeddata`/`canplay`, then names that the recording cannot play. A bounded 12-second opening timer and a 10-second stalled timer name the failure; an empty manifest is a gap; the HLS path handles `video.error`. When every pane has failed, the transport word and the server-side "cameras can play" band are hidden. |
| Fixtures | The browser fixture is a realistic 0.18.3-shaped master and index with `index-v1-a1.m3u8`, `init-v1-a1-x3.mp4` and `seg-1-v1-a1-x3.m4s`. The QEMU fixture records continuously and by motion for 14 days, and `check.py` asserts both values. |
| Tests | Go covers the newest-recorded-day landing, the explicit empty day, the outside-retention copy, minute alignment, minute spans, the time-entry redirect, the per-minute gap, the Frigate file family, bounded and invalid queries, URI-attribute rewriting, same-origin and foreign absolute URIs, CRLF and idempotence. The browser walk covers the default day, the retained empty day, a typed minute, the minute rail, a stalled segment and a rejected play. |

## Follow-up review fixes

A second review of commit `17d00e7` found four regressions, fixed in the follow-up commit:

- Native HLS now starts from a one-time `loadedmetadata`/`canplay` handler through the same
  `playVideo` path as hls.js. `markOpened` still requires readyState 2 or `playing`, a per-player
  `playRequested` flag prevents a late native event from starting an element twice, and a paused
  element stays paused when its metadata arrives. Chromium does not expose native HLS, so the browser
  walk does not play that branch; it shares the same `playVideo` and paused path as the hls.js cases.
- Pausing clears every opening timer. Resuming restarts the timer only for players that have not
  opened and have not failed, so a paused opening does not later become "did not start" and a resumed
  one cannot hang forever. The browser walk has an `opening-pause` case that holds a delayed segment
  paused past the 12-second timeout and asserts no pane becomes unavailable.
- Query values now have their own 512-byte cap while the total query stays at 512 bytes and keys stay
  at 256. A 400-byte auth-signature value is tested.
- Scrubbing the rail keeps the time entry in sync with the preview minute. The entry stays blank on a
  load with no `at`, and the range form still submits the existing `day` and `at` URL.

## Verification

Run on 2026-12-09 in the worktree:

| Command | Result |
| --- | --- |
| `make ui-test` | pass |
| `make test` | pass |
| `make render` | pass |
| `make design-check` | pass |
| `make check` | pass |
| `make ui-browser-check` | pass: 0 failures, 8 warnings; 304 of 304 route-width screens, 308 screenshots (248 with expanded disclosures), 22 routes. All 8 warnings are the pre-existing live-view camera `select` advisory. |

The browser run used Playwright 1.65.1 and Chromium 1255. The recordings player used hls.js on every
player-bearing case; the native HLS path was not accepted by Chromium and was not exercised as a
successful path. The stalled case delays the init/segment response past the opening timeout; the
player-failure case rejects `play()` for the whole case.

The four-width images read in colour were `recordings-{default-day,time-entry,playing,paused,scrubbing,gap,layout-gap,minute-gap,stalled,opening-pause,player-failure,no-recordings,outside-retention,out-of-day,media-unavailable,no-javascript}-{360x800,390x844,1280x800,1920x1080}.png`.
The 360 and 1280 images for default-day, layout-gap, stalled, player-failure, no-recordings,
outside-retention and media-unavailable were read again in greyscale. The rail's recorded spans and
dashed gaps, the playhead, the filled next action and the failed badge all survive without colour. A
360-width defect found in the first read was fixed: the day selector truncated "7 Dec 2026" after the
time entry took its width, so the day field now takes the full row below 44rem and the time field and
Open share the next row.

## Remaining limits

- The degraded band is server-rendered from recording presence. When every pane fails, this change
  hides it; when one pane fails in the browser while another still plays, the band can still name the
  server-side count. [BIT-025](../plan/implementation-plan.md#bit-025-playback-and-recording-timeline)
  owns the client-side band update, as the first-slice note recorded.
- The rail cannot resolve a minute by pointer position at any acceptance width. The time entry and the
  readout are the precise path; the rail is the coarse control.
- No nearest-minute jump. [BIT-047](../plan/implementation-plan.md#bit-047-nearest-recording-lookup)
  owns the lookup and the copy that may follow it.
- The media names are pin-specific. The `-x3` suffix belongs to the nginx 1.30.7 and nginx-vod v1.9.1
  build in 0.18.3; a digest move re-opens the allowlist and the playlist test. The pre-0.18.3 names
  stay accepted for the fixture and for a downgrade.
- H.265 is copied through by Frigate and cannot be decoded by hls.js. The page names the incompatible
  state rather than leaving a black pane. Whether Bittern should render an H.264 compatibility stream
  or transcode is [OQ-53](../open-questions.md#register); no renderer or image change is made here.
- The URL still writes the minute as Unix seconds, not the `HH:MM` form in ADR 0044 and flows.
  [OQ-52](../open-questions.md#register) owns the readable form.
- N panes are N HLS sessions; the recordings wall inherits the live layout ceiling. MSE buffering
  makes a sixteen-pane recorded wall heavier than a sixteen-pane live one.

## Research correction

The 2026-12-05 assessment claimed a range with no media answers 502 in 0.18.3. The 2026-12-09 recheck
against the same pin is 404; older builds answered 502, so the proxy maps both to the same
no-recording answer. The recheck also records the 0.18.3 artifact names and the `-x3` suffix. See
[the assessment](../research/frigate-assessment.md#recordings-and-playback-verified-2026-12-05).

## What this note does not change

No schema, renderer, Frigate configuration, image, default, or accepted ADR decision text. ADR 0043
and ADR 0044 stay Proposed and keep their decisions; this note records the implementation correction
and the two follow-up questions.
