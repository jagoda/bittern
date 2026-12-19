# Recordings playback rate: 1x by default and the decode-starvation diagnosis

- Date: 2026-12-19
- Status: landed on `playback-smoothness`; the browser and Go checks are the evidence.
- Surface: `/ui/recordings` at 360x800, 390x844, 1280x800 and 1920x1080, the browser HLS fixture,
  and synthetic 1080p25 and 4K30 HLS fixtures in the same stub.
- Related: [BIT-025](../plan/implementation-plan.md#bit-025-playback-and-recording-timeline),
  [ADR 0043](../adr/0043-recorded-playback-uses-frigate-hls-through-the-agent.md),
  [ADR 0044](../adr/0044-recordings-is-one-wall-with-one-time-cursor.md),
  [OQ-46](../open-questions.md#register), [OQ-53](../open-questions.md#register), the
  [Recordings pattern](../design/patterns.md#recordings), and the
  [2026-12-13 player note](2026-12-13-recordings-player-defects.md).

The owner reported that recording playback still ran slower than real time and asked for a
smooth 1x default with user-selectable faster speeds.

## Root cause

The recording path does not apply a slow rate. The lag is client-side decode and presentation
starvation: the browser's media clock (and any audio track) keeps time while the main-profile
picture cannot be decoded and presented at 1x, or the whole media clock slows when the client is
CPU-starved. It is not HLS fragmentation, transcoding, segment serving, the agent proxy, or the
page's clock logic.

Evidence, read from the implementation and measured in headless Chromium:

1. `ui/static/playback.js` never assigns `playbackRate` before this change, and no timer writes
   `currentTime`. It seeks once when a player starts, seeks on an explicit transport action, and
   derives the readout from `mediaStart + currentTime`. A page timer cannot slow a decoder.
2. `agent/internal/ui/playback_media.go` copies Frigate's playlist and segment responses directly
   with `io.Copy` and no rate limit, sleep or transcode. The playlist rewrite preserves `EXTINF`
   and segment order; it changes only URIs.
3. The pinned Frigate 0.18.3 nginx configuration sets `vod_mode mapped`, `vod_segment_duration
   10000`, `vod_align_segments_to_key_frames on`, `vod_manifest_segment_durations_mode accurate`
   and fMP4 HLS. Its record preset copies video (`-c:v copy`) and resets timestamps per 10 second
   segment. `vod_ts` maps recording durations and snaps `clipFrom` back to a keyframe. No evidence
   of a fragment rate mismatch or server-side transcode was found.
4. The browser harness measured the real agent and HLS.js path with a still fixture (320x180,
   10 fps), a generated 1080p25 HLS fixture with AAC audio (6 Mbit/s) and a generated 4K30 HLS
   fixture with AAC audio (20 Mbit/s), in one-pane and four-pane layouts:

| Fixture and load | Wall time | Media clock | `playbackRate` | Presented frames | Result |
| --- | --- | --- | --- | --- | --- |
| Browser fixture, 4 panes | 3.81 s | 3.81 s | 1.00 | 10.0 per second | 1.000x |
| 1080p25, 1 pane | 3.80 s | 3.80 s | 1.00 | 25.0 per second | 1.000x |
| 1080p25, 4 panes | 3.81 s | 3.81 s | 1.00 | 19.4 to 25.2 per second | 1.000x |
| 1080p25, 4 panes, 6x CPU throttle | 4.41 s | 4.40 s | 1.00 | 12.0 to 16.3 per second | 1.000x |
| 1080p25, 4 panes, 50x CPU throttle | 21.09 s | 15.90 s | 1.00 | 19 decoded frames/s of 25 | media clock 0.75x |
| 4K30, 4 panes, 8x CPU throttle | 8.02 s | 8.02 s | 1.00 | 12.8 to 13.2 presented/s of 30 | picture starved at 1x clock |

The 4K30 throttled run is the decisive split: `currentTime` advanced 1.000x, the decoder produced
about 30 frames per second in `getVideoPlaybackQuality()` totals, but `requestVideoFrameCallback`
presented only about 13 per second on the throttled renderer. The older 2026-12-13 observation of
a picture advancing far slower than the readout is the same mechanism with a starved main-profile
decoder. The 50x run also shows a constrained client can slow the media clock itself.

The smallest mitigations available without forking Frigate are operational or configuration
choices: use the recordings layout picker's One pane to decode one main stream at a time, enable
browser hardware decoding, or lower the camera main stream's resolution or bitrate (or use an H.264
camera profile). A recorded compatibility rendition or transcode is the open product decision in
[OQ-53](../open-questions.md#register); the player does not hide a decoder limit by pretending to
play faster. The recordings wall keeps mirroring live and keeps the main profile
([ADR 0044](../adr/0044-recordings-is-one-wall-with-one-time-cursor.md), PB5).

## What changed

| Layer | Change |
| --- | --- |
| Speed control | The single transport row gains a labelled native `Speed` select with `1x`, `1.5x` and `2x`. Every recording view starts at 1x, including a reload or a new minute; speed is transient page state like the rest of the transport. No JavaScript leaves the control hidden with the transport row. |
| Player rate | `playback.js` sets both `defaultPlaybackRate` and `playbackRate` on every pane through the native media element, applies the rate before play and after media readiness or a repeated `playing` event, and keeps `preservesPitch` on where supported. Changing speed never seeks or pauses, so the media timeline keeps running and the readout stays tied to the presented-frame media clock (falling back to `currentTime` where the browser reports no frames). Pause now holds the exact media instant for resume instead of flooring to the minute; the URL and readout stay minute-granular. |
| Buffering | HLS.js keeps `enableWorker: false` (the CSP has no worker source), and explicitly sets `maxBufferLength: 30`, `maxBufferSize: 60 MB`, `backBufferLength: 10` and `capLevelToPlayerSize: true`. The VOD forward buffer is bounded, played media is evicted, and a future multi-level master cannot decode more pixels than a pane shows. |
| Tests | The Go UI test asserts the rendered Speed control and its 1x default, and a script contract test guards the rate and buffer settings. The browser check adds a `speed` variant that selects 2x, measures 2x against wall and media clocks with frames presented, changes to 1.5x without a timeline jump, and checks pause and resume keep the rate and position. The existing playing and back-minute cases now also require 1.000x wall-to-media progression and frame presentation. |

## Checks

- `PATH=/usr/lib/go/bin:$PATH make check`: pass, including the Go UI tests, render, schema,
  style, mutation, and release checks.
- `PATH=/usr/lib/go/bin:$PATH make ui-test`: pass (`bittern.invalid/agent/internal/ui`), including
  the new Speed template case and the playback script contract case.
- `PATH=/usr/lib/go/bin:$PATH make ui-browser-check`: pass, 0 failures, 8 pre-existing live-view
  warnings, 340 of 340 route-width screens and 344 screenshots at 24 routes and four widths. The
  new `recordings-speed` case passed at all four widths and measured 2x and 1.5x without seeking.
- A bounded targeted browser run of the playing, speed, and media-end cases at all four widths also
  passed with 0 failures after pause/resume was changed to hold the exact media instant.
- `make design-check`: pass; the speed field uses existing tokens only.

## Remaining limits

- On a client whose decoder or compositor cannot sustain the recorded main stream, the player
  cannot make the picture 1x at the player layer. The new Speed control is a multiplier on that
  client's capacity, not a transcode. The owner-facing route is the same as above: One pane,
  hardware decode, or a lower-demand camera profile; the recorded compatibility decision remains
  [OQ-53](../open-questions.md#register).
- Speed is not persisted across a page reload or minute seek because the URL contract stays the
  canonical minute only. A persisted preference would be a later choice and is not shipped.
- The browser check runs Chromium with hls.js. Native Safari HLS shares the same HTMLMediaElement
  rate properties but the native path is not exercised for the speed variant in this container.
