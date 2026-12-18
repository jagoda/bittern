# Recordings playback crawls: the clock ran without the picture

- Date: 2026-12-17
- Status: page fix implemented on `rec-crawl`; the device-side cause is not proven and stays open.
- Surface: `/ui/recordings`, the recorded HLS fixture in `tests/browser/fixtures/playback/`, and the
  owner's `Screenshot_2026-12-17_08-32-57.png`.
- Related: [OQ-46](../open-questions.md#register), [OQ-53](../open-questions.md#register),
  [BIT-025](../plan/implementation-plan.md#bit-025-playback-and-recording-timeline),
  [ADR 0043](../adr/0043-recorded-playback-uses-frigate-hls-through-the-agent.md),
  [PB15 and PB16](../design/patterns.md#recordings).

The owner's screenshot showed the readout "Playing 05:49" beside a frame whose burned-in clock read
05:47:29. The media clock was about 91 seconds ahead of the presented picture. The reported rate was
roughly one second of picture per thirty seconds of wall time.

## What was measured

The browser harness ran the real fixture playlist and eight 2 second segments in headless Chromium,
stubbing nothing in the healthy run. `currentTime`, `playbackRate`, `readyState`,
`getVideoPlaybackQuality()`, `requestVideoFrameCallback` metadata and the HLS requests were logged
from the test side.

| Run | Presented frames | Media clock | `droppedVideoFrames` | Notes |
| --- | --- | --- | --- | --- |
| Real fixture, healthy | 10.0 per second | 1.01 s per second | 0 | `MANIFEST_PARSED` 2, `FRAG_LOADED` 12, `BUFFER_APPENDED` 14, 0 errors; last presented frame 0.03 to 0.07 s behind `currentTime` |
| Frozen frame report | constant `totalVideoFrames` | 1.0 s per second (`currentTime` 8.0 to 13.0 in 5 s) | 0 | the page on HEAD still said "Playing" |
| Audio-only element | 0 video frames | 2.89 s in 3.00 s | n/a | the media clock advances with no picture at all |

The fixture has no audio track. `init.mp4` contains one `trak` with a `vide` handler, and during
playback `webkitAudioDecodedByteCount` and `totalAudioFrames` stayed 0. The AAC-driven clock of the
owner's recording therefore could not be reproduced from this fixture. The frozen-frame run
reproduces the page-visible symptom, and the audio-only run shows that `currentTime` is not evidence
that a picture was presented.

## What the measurements answer

1. In the harness the picture keeps up with the clock: 10 presented frames per second at 1x, with an
   average clock advance of 1.01 s per second. There is no 1/30 crawl in the harness and none in the
   page's own loop.
2. The page's own code cannot cause a true 1/30 picture crawl. It writes `currentTime` only in the
   seek path, never sets `playbackRate`, attaches hls.js once per pane, and the fixture's `EXTINF`
   matches the segment duration. A page timer can move a readout, not the decoder. The reported 1/30
   rate is consistent with the main profile's picture starving while the media clock runs on the
   audio track.
3. The readout origin is the loaded segment's start plus the media position, not the first presented
   frame. In the healthy run `mediaStart + currentTime` and `mediaStart + rVFC mediaTime` agreed
   within 0.07 s, so there was no origin error to hide. The first presented frame after load was
   `mediaTime` 0 while the readout already showed the seek target, because the readout followed a
   requested position. When presentation stalls, that same readout keeps moving with the clock.
4. The fixture has no audio track. A starved picture still advances the clock: with a frozen frame
   report, `currentTime` advanced at 1.0 s per second for five seconds while the page said "Playing";
   an audio-only element advanced 2.89 s in 3.00 s with zero video frames. This is the mechanism the
   owner is hitting. The device's codec or decoder limit is the leading explanation but is not proven
   by this harness.

The decisive facts are the presented-frame numbers and the frozen-picture run, not a codec claim.

## What changed

- `ui/static/playback.js` samples presented frames each second in the existing one second watch,
  from `requestVideoFrameCallback` media time where available and from `getVideoPlaybackQuality()`
  deltas otherwise. The pane keeps the last frame and names the starved picture and its observed
  rate, and the transport word is "Picture not keeping up", never "Playing". The state names a
  buffering stall separately from a starved picture.
- `currentEpoch` derives the readout from the last presented frame's media time when the browser
  exposes one, and from `currentTime` only when it does not. The wire format is unchanged: whole
  epoch seconds in the URL, minute text in the readout ([OQ-52](../open-questions.md#register)).
- `onPlaying` no longer restarts the stall window. Only an actual frame advance resets the starve
  window.
- `tests/browser/recordings.mjs` gains the `recordings-starved` case and checks the readout against
  a presented frame's media time instead of repeating `mediaStart + currentTime`.

`recordings-starved` fails against `edc323b` and passes with this change. The browser cases
`recordings-playing`, `recordings-paused`, `recordings-seek-back` and `recordings-time-entry` keep
the existing advance assertion and now compare against a presented frame as well.

## Known limit

The degraded band below the wall still says how many cameras can play, and it counts a starved pane
as one that can play. The starve is a client-side state; naming it in the band needs a
server-visible fact or a client update of the band, and both belong with BIT-025. This change does
not touch the handler, the template or the band.

## Open questions

1. Client and device codec capability. Which recorded profile level, resolution and bitrate can the
   owner's browser decode at 1x? Is the starvation a codec, level, resolution or bitrate limit, or a
   compositor limit on that device? Owner: frontend and QA. Next step: record
   `MediaCapabilities.decodingInfo` for the recorded profile beside the field screenshot and the
   camera's main-profile settings, on the device that showed the crawl. This is the missing fact
   behind [OQ-46](../open-questions.md#register).
2. Whether to record a compatibility profile. Should the renderer record a second, playable rendition
   for recordings, transcode on the appliance, or require an H.264 camera profile? Owner: runtime and
   maintainer. Next step: decide with [OQ-53](../open-questions.md#register) and BIT-025, and write
   the ADR before any renderer or image change. A per-pane stream choice in the player is not the
   remedy and is not implemented; recordings always use the main profile
   ([ADR 0043](../adr/0043-recorded-playback-uses-frigate-hls-through-the-agent.md)).
