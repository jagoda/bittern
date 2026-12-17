# 0043. Recorded playback uses Frigate HLS through the agent

*Bittern plays recorded video from Frigate's HLS VOD endpoints, proxied through `bitternd` under the
administrator session, with one pinned hls.js and native HLS on Safari, and never exposes a Frigate
URL, port or credential to the browser.*

- Status: Proposed; event playback and event thumbnails superseded in part by
  [ADR 0047](./0047-event-review-and-review-bands-on-playback.md)
- Date: 2026-12-05
- Deciders: maintainer
- Related: [ADR 0016](./0016-bittern-owns-frigate-config.md),
  [ADR 0019](./0019-ui-stack.md), [ADR 0022](./0022-community-functionality-ux-wins.md),
  [ADR 0025](./0025-browser-check-for-the-responsive-ui.md),
  [ADR 0026](./0026-design-system-and-ui-review.md),
  [ADR 0034](./0034-live-view-owned-by-bittern.md),
  [ADR 0037](./0037-nvr-grid-per-pane-quality-and-full-screen.md),
  [ADR 0038](./0038-live-wall-controls-act-in-place.md),
  [ADR 0044](./0044-recordings-is-one-wall-with-one-time-cursor.md),
  [ADR 0047](./0047-event-review-and-review-bands-on-playback.md),
  [architecture](../architecture.md), [open questions](../open-questions.md),
  [implementation plan](../plan/implementation-plan.md), [UI README](../../ui/README.md),
  [Frigate assessment](../research/frigate-assessment.md),
  [recordings-first slice](../notes/2026-12-05-recordings-first-slice.md)

## Context

[BIT-025](../plan/implementation-plan.md#bit-025-playback-and-recording-timeline) needs a recording
browser. It cannot start until the browser has a way to reach recorded video, and until now the only
media path Bittern had was live: go2rtc MSE and HLS restream, decided in
[ADR 0034](./0034-live-view-owned-by-bittern.md). That path plays a camera's current stream. It
cannot play a minute that is already on disk.

The constraints are already decided, and this ADR does not reopen them:

- [ADR 0016](./0016-bittern-owns-frigate-config.md) makes Bittern the only browser-facing control
  surface. Frigate's UI and API are loopback support paths. The only LAN listener is the Bittern UI on
  443, `defaults/frigate.yaml` binds `127.0.0.1:5000` and `127.0.0.1:8971`, and the nftables goldens
  drop 8971, 5000, 1984, 8554 and 8555 on both segments.
- [ADR 0019](./0019-ui-stack.md) fixes the browser at TLS on 443 with server-rendered Go templates and
  a working no-JavaScript path. The content security policy already sent on every page is
  `default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self'; media-src 'self' blob:;
  connect-src 'self'; object-src 'none'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'`
  (`agent/internal/ui/ui.go`).
- [ADR 0022](./0022-community-functionality-ux-wins.md) says to use a community component as shipped
  and never fork, patch or restyle it, and to keep Bittern's layer as small as possible.
- The recorded stream is the main profile. The renderer emits one FFmpeg input per camera with the
  roles `detect` and `record` on the main path (`agent/internal/render/frigate.go`), and the schema
  has no per-stream recording choice, so every camera has exactly one recorded rendition. Playback
  therefore has nothing to choose between per pane.

The upstream facts were verified on 2026-12-05 against the pinned Frigate 0.18.3 and are recorded in
[the assessment](../research/frigate-assessment.md#recordings-and-playback-verified-2026-12-05). The
facts that decide this ADR are:

- Frigate records keyframe-aligned fMP4 segments and serves them as an HLS VOD playlist for an
  arbitrary start and end: `GET /vod/{camera}/start/{s}/end/{e}/master.m3u8`. A seek inside one
  recording is a new playlist for a new range, not a byte range in one response.
- `GET /api/{camera}/start/{s}/end/{e}/clip.mp4` returns one MP4 for the whole range and does not
  honour `Range`, so a player cannot seek inside it.
- Frigate sets no CORS headers on the VOD or clip responses. A browser on the Bittern origin cannot
  fetch either one directly, so a proxy is a requirement rather than a convenience.
- `/vod` sits behind the same auth check as the API on 8971, and is reachable unauthenticated on the
  loopback 5000 surface that `bitternd` already uses.
- The VOD paths below are read from the pinned 0.18.3 release and are re-verified whenever the image
  digest moves.
- Frigate's own multi-camera history plays a preview MP4 built from recording preview frames rather
  than opening one full HLS session per camera, which is evidence for what N simultaneous sessions
  cost.

## Decision

1. Recorded video reaches the browser as HLS VOD only. `bitternd` requests
   `/vod/{camera}/start/{s}/end/{e}/master.m3u8` and the playlists and segments it references from
   the loopback Frigate API, and re-serves them under `/ui/recordings/media/{camera}/{start}/{end}/`
   on the administrator session with `Cache-Control: no-store`. Every request requires the
   administrator session, and a media request without one is refused rather than answered with a
   sign-in page, so the page can offer one top-level sign-in instead of injecting HTML into a player.
   These routes read media, so they take no form token.
2. The agent rewrites every playlist URI to its own media path and never forwards a Frigate URL, a
   camera address, a stream path or a credential. The DOM contains Bittern paths only.
3. The player is a vendored, pinned hls.js for MSE browsers, initialised with `enableWorker: false`,
   and the browser's native HLS where it exists (Safari). No other player is added in this slice, and
   the live player island's MSE path is not reused or refactored.
4. The content security policy does not change. `media-src 'self' blob:` already allows MSE from
   same-origin segments, `connect-src 'self'` allows the segment fetches, and `enableWorker: false`
   keeps hls.js off a worker, so the absent `worker-src` directive never falls back to a blocked
   `blob:` script.
5. The range the agent asks Frigate for is bounded to the asked minute and the retained day, and it
   never widens past the window the page is showing. That bound is a request detail and never moves
   the cursor silently: a cursor outside the day's recorded range opens the nearest recorded minute,
   and the page names the requested minute and the minute it actually opened (PB2, PB15). A retained
   day with no recordings keeps its named no-recording state. A range with no media is the same named
   state: Frigate answers 502 for a range it cannot build a playlist for, and the agent maps that to
   the page's no-recording state rather than to an error page.
6. Out of scope, and named so a reader does not infer them: event clips, event playback, export,
   audio, per-stream quality choice, downloads, and thumbnails from recordings.

## Consequences

### Positive

- No new listener, no new port, no CORS change and no CSP exception. The browser keeps one origin.
- One media path serves playback, the live view stays on go2rtc, and neither has to know about the
  other.
- Seeking is the format's own operation. A minute, an hour or a whole day is the same request shape,
  and the agent does not buffer or transcode.
- Native HLS on Safari means the fallback path has no third-party code at all.

### Negative / costs

- A wall of N panes opens N simultaneous HLS sessions. That is the cost of the feature and the reason
  the layout count bounds playback exactly as it bounds live capacity (LV10 in
  [patterns.md](../design/patterns.md#live-view) is the live rule; the recordings pattern inherits the
  ceiling).
- hls.js is a new runtime dependency under Apache-2.0. It is vendored, pinned and checksummed, and
  `THIRD_PARTY_NOTICES.md` gets its row and hash in the frontend change that adds the file. This ADR
  records the dependency, not the file.
- A seek is a new playlist, so seek latency is the playlist and first-segment round trip, not zero.
  The page shows the settling state rather than pretending the picture is already at the cursor.
- HLS segment boundaries decide what can be shown. The cursor is minute-granular and the picture is
  keyframe-accurate, so the page must never claim a frame belongs to a minute it does not.
- The playlist builder is upstream code on a pinned release. A pin change re-opens the `/vod` path
  family and the 502 behaviour, so both are part of the pin review.
- MSE holds decoded buffers in the browser. Sixteen panes of recorded video is heavier than sixteen
  live sub-stream panes, and the phone width is the case to measure.

### Follow-ups

- The frontend change vendors hls.js, records its version and SHA-256, adds the
  `THIRD_PARTY_NOTICES.md` row, and adds the browser case that plays a recorded fixture across a
  segment boundary and seeks inside the retained window.
- Add the recorded fixture and the QEMU or stub media path named in BIT-025, including the 502 range
  and the unauthenticated refusal.
- Add the test that no Frigate URL, camera address or credential appears in the HTML or the player
  data, in the shape of the live template scan.
- Re-verify the `/vod` paths and the 502 behaviour whenever the Frigate digest moves, and re-date the
  assessment section when it is checked.

## Alternatives considered

| Alternative | Why it was rejected |
| --- | --- |
| `/api/{camera}/start/{s}/end/{e}/clip.mp4` for the whole range | The response is one MP4 without `Range`, so the owner can press play but cannot seek, which is the feature. |
| A custom fMP4 demuxer or remuxer in the browser | It reinvents hls.js and moves a media pipeline into Bittern's own code, against ADR 0022 and the smallest-layer rule. |
| Embedding Frigate's UI or its player | It reopens ADR 0016 and ADR 0022, puts an upstream UI on the product surface, and puts a Frigate URL in the browser. |
| Preview frames only, one still per minute | It answers "what happened" with a slideshow, not playback, and would still need a second path later. |
| go2rtc as the recorded source | go2rtc serves live restream. It has no recorded-archive VOD, so it is the wrong source for footage already on disk. |
| WebRTC for recorded video | It needs port 8555 and peer connectivity for media that is not real time, and ADR 0034 already excludes it from the LAN path. |
| Transcoding or remuxing in the agent | It adds CPU and a pipeline on an appliance whose budget is decode, for a format the browser already consumes. |

## References

- Frigate 0.18.3 recordings docs and API schema:
  <https://github.com/blakeblackshear/frigate/blob/v0.18.3/docs/static/frigate-api.yaml>
- Frigate 0.18.3 nginx config, the `/vod` auth rule:
  <https://github.com/blakeblackshear/frigate/blob/v0.18.3/docker/main/rootfs/usr/local/nginx/conf/nginx.conf>
- Frigate 0.18.3 recordings documentation:
  <https://github.com/blakeblackshear/frigate/blob/v0.18.3/docs/docs/configuration/record.md>
- hls.js, Apache-2.0: <https://github.com/video-dev/hls.js>
- [Frigate assessment, recordings and playback](../research/frigate-assessment.md#recordings-and-playback-verified-2026-12-05)
- [Recordings-first slice note](../notes/2026-12-05-recordings-first-slice.md)
