# Events review: ADR 0047, flow amendment EV1, and the BIT-024 revision

- Date: 2026-12-14
- Status: landed and closed on 2026-12-14. ADR 0047, flow amendment EV1 at v0.33, the `/ui/events`
  day list and thumbnail proxy, the review-read cache, the inline clip and the review bands on the
  recordings rail are in the tree.
- Type: `PLAN` and `UX`.
- Scope: one ADR, the events flow in the flow document, the open-question register, the
  implementation plan, the design changelog, the design README status line, the copy glossary, the
  `/ui/events` surface with its proxy and cache, the review bands on the recordings rail, and the
  recordings retention copy.
- Related: [ADR 0016](../adr/0016-bittern-owns-frigate-config.md),
  [ADR 0022](../adr/0022-community-functionality-ux-wins.md),
  [ADR 0027](../adr/0027-flow-layer-above-patterns.md),
  [ADR 0043](../adr/0043-recorded-playback-uses-frigate-hls-through-the-agent.md),
  [ADR 0044](../adr/0044-recordings-is-one-wall-with-one-time-cursor.md),
  [Frigate assessment](../research/frigate-assessment.md),
  [Frigate 0.18.3 pin](2026-11-26-frigate-0.18.3-pin.md),
  [recordings-first slice](2026-12-05-recordings-first-slice.md).

## The decision

[ADR 0047](../adr/0047-event-review-and-review-bands-on-playback.md) makes Events a first-class
destination at `/ui/events`, separate from the recordings wall. The two destinations answer
different questions: recordings answer "what footage do I have" at one minute across the wall, and
events answer "what happened" across a day, newest first.

The unit is the Frigate review item, not the per-object event. Review items are non-overlapping per
camera and carry a start, an end and a severity of alert or detection, so they make a readable list
and an honest band. Per-object events overlap and filter on start time, so a list built from them
would repeat minutes and a band built from them would claim a span one object did not occupy.

Playback reuses the HLS VOD range proxy from ADR 0043 with the item's start and end. It does not use
`/api/events/{id}/clip.mp4`, which has no `Range` support and is generated on demand; ADR 0043's
rejection of that path stands. Thumbnails are proxied under the administrator session and cached
privately, with `no-store` for an in-progress item. The recordings rail draws review bands from the
same review read and aggregates sub-pixel items by hour.

## What landed

| Commit | Change |
| --- | --- |
| 5c43399 | ADR 0047 accepted; flow amendment EV1 at v0.33; OQ-62 to OQ-65 with provisional defaults; BIT-024 revised to the review item, the HLS range, the proxy, the cache and the bands; design changelog, design README, copy glossary. |
| 7fc9420 | The `/ui/events` day list with the camera, the start and end, the severity and one thumbnail per row; the thumbnail proxy; the shared HLS attach used by the inline clip; the browser route and the header entry. |
| 81207d4 | One bounded review read shared by the list and its thumbnails through a five second in-process cache keyed by the appliance day; the in-progress clip copy; the retention copy that says "kept with the recordings for up to" the configured days. |
| 3f20d51 | The review bands on the recordings rail: marker lane inside the native range, sub-pixel items as one tick per severity per hour, disclosure links and the cursor seek. |

The Events flow, the ADR and the landing agree on one destination, one review unit, one media path
and one cursor.

## Frigate facts checked on 2026-12-14

Against the pinned 0.18.3 review API, query parameters, response model and event model:

- The review item is the non-overlapping unit per camera, with a start, an end, a severity of alert
  or detection, a thumbnail reference and the IDs of the object events inside it.
- `GET /api/review` is bounded by `before` and `after`, has `limit` and no offset, and orders by
  severity then start. The events list sorts newest first in the agent.
- The payload has no `in_progress` field; an item has no end while it is open.
- The review response does not carry `has_clip`; clip availability is on the related object records.
  The list derives it in the same bounded day read rather than guessing from the thumbnail or
  offering a play action that cannot work.
- The clip endpoint returns one MP4 without `Range`; the HLS VOD range is the seekable path and is
  already proxied by ADR 0043.
- Frigate sends no CORS header and its CSRF rule rejects cross-origin reads, so the proxy is a
  requirement rather than a convenience.

## What remains

- No camera, object, zone or severity filter. The list is site-wide for one day and names the camera
  on each row, and the day is the only scope. [OQ-63](../open-questions.md#register) defers the
  severity filter and carries the camera, object and zone set with it.
- No acknowledgement and no reviewed state. The list is a read-only account, and BIT-024's
  Bittern-owned store is deferred; [OQ-62](../open-questions.md#register) records no
  acknowledgement in this slice.
- No separate event detail page. The inline clip plus "Open in Recordings" at the item's start
  minute is the detail path, the item is not a URL state, and
  [OQ-65](../open-questions.md#register) keeps the page open.
- The list caps at the 300 newest rows on a day and says so. There is no time-window pagination:
  a busier day shows its newest rows and points at Recordings.
- Clip availability is one bounded events read for the day. When that read fails or comes back at
  its limit, the row says the clip state is unknown rather than reusing "no clip": a truncated read
  must not turn a kept clip into a pruned one.
- The Events pattern entry and its state matrix are still absent from
  [patterns.md](../design/patterns.md). The surface landed without them, and ADR 0047's follow-up
  still asks for them under the new-pattern class.
- The three Events routes are in the browser manifest (day, no-JavaScript, outside retention) and no
  screenshot is committed; the browser check writes to the untracked `build/ui-screenshots`
  directory, so the four-width read is not evidence in the tree.
- Nothing is pushed to origin.

## Corrections during integration

- **Time model, editorial.** The list originally rendered every time in the appliance zone and said
  so in the lede. Integration adopted the viewer-local rule from
  [ADR 0046](../adr/0046-appliance-zone-drives-camera-overlays.md) and the
  [time display pattern](../design/patterns.md#time-display): the row time is a shared
  `time[data-local-time]` element with UTC in `datetime`, the page names the viewer's zone once, and
  the day scope stays in the appliance zone. The correction is editorial. The old claim that the
  appliance zone changes display and camera time only is superseded by ADR 0046, which makes
  `identity.timezone` drive the system zone, the rendered Frigate `TZ` and the camera overlays.
- **Upstream inconsistency, deliberately not edited.** After origin's ADR 0046,
  [ADR 0035](../adr/0035-appliance-as-time-authority.md) section 8 and the ADR index still describe
  the zone as display-only. That was found during integration and is left as written because ADR
  0035 is Accepted; this note records the gap rather than silently rewriting a decision.
- **ADR number.** The event-review ADR moved from 0046 to
  [0047](../adr/0047-event-review-and-review-bands-on-playback.md) because origin's ADR 0046 owns
  the appliance time zone. The owner configuration plane moved from 0045 to
  [0048](../adr/0048-owner-configuration-plane.md) because origin's ADR 0045 owns apply verification.
  Both renumbers are editorial; the decisions are unchanged.

## Findings

**The manifest refresh strips hand-authored fields.** `TestBrowserRouteManifest -update` regenerates
`tests/browser/routes.json` by marshalling every entry through `browserRouteManifestEntry` in
[ui_browser_manifest_test.go](../../agent/internal/ui/ui_browser_manifest_test.go), which has fields
only for `route`, `path`, `flow`, `variant`, `prepare` and `landing`. The manifest uses three more
keys: `actions` and `frigate` on the recordings rows and `javaScript` on the no-JavaScript rows,
including the Events no-JavaScript row. Running the documented refresh command deletes those keys
from every row, and the Events row had to be restored by hand after the update. The drift test then
compares the file with the regenerated list and passes, so the harness cannot see what it dropped.
This is a defect in the generator, not in the manifest, and it has no owner yet; it is recorded here
so the command is not repeated blind. It belongs to the "generated artifact drifting from its
source" class in [defect classes](../engineering/defect-classes.md), whose enforcement row assumes
regeneration is lossless.

**The header entry is broader than the flow.**
[ADR 0047](../adr/0047-event-review-and-review-bands-on-playback.md) and
[flows.md](../design/flows.md#the-events-flow-amendment-ev1) offer Events once a camera has applied
recordings, which they define as enabled in the applied configuration with the recording service
configured for it. The header sets `ShowEventsNav` from `ShowLiveNav`, and that is
`configuredCameraCount() > 0`, which counts every camera in the loaded configuration without reading
`enabled` ([ui.go](../../agent/internal/ui/ui.go), [landing.go](../../agent/internal/ui/landing.go),
`configuredCameraCount`). The page itself filters to `camera.IsEnabled()` and renders its
"No cameras yet" state when none is enabled
([events.go](../../agent/internal/ui/events.go), `showEvents`). A device whose only camera is
disabled therefore offers the Events entry and lands on the no-cameras state. Schema version 4 has
no per-camera recording toggle, so the enabled check is the whole gap. Reported, not changed: the
fix is to count enabled cameras for the entry and to add the disabled-camera case to the nav test.
Live had the same gap: `ShowLiveNav` counted disabled cameras while the live page filters them, so a
device whose only camera is disabled offered Live and landed on "No cameras to watch". Fixed in the
events-fixups follow-up: `ShowLiveNav` now shares the enabled-camera count, and
`TestLiveNavigationRequiresAnEnabledCamera` covers the disabled-only case. The default landing still
counts every configured camera, so that device still lands on the live no-cameras state; reported,
not changed in this task.

**The thumbnail route name differs from the ADR.** ADR 0047 item 4 names the route under
`/ui/events/media/`; the route that landed is `/ui/events/thumb/{id}`
([routes.go](../../agent/internal/ui/routes.go), `events-thumb`), with the session refusal, the
`no-store` answer for an in-progress item and the `private, max-age=3600` answer for a completed one
that the decision requires. The behaviour matches and only the path name differs. The mismatch was
corrected as an editorial path-name change in the events-fixups follow-up: the three mentions now
name `/ui/events/thumb/{id}?day=`, and the decision that thumbnails are proxied under the session
with private/no-store caching is unchanged, so no superseding ADR was needed.

The lesson from the original revision still holds: the old BIT-024 was written before ADR 0043 and
ADR 0044 narrowed the media and wall contracts. A list built from overlapping records cannot also be
a band, and a new destination needs its entry, exit and linkability in the same change as its
decision. The closeout adds a second lesson in the same spirit: a generator that owns a file has to
round-trip every key the file legitimately carries, or its refresh command becomes a quiet edit.

## Next step

Write the Events screen pattern entry with its state matrix, which is the one ADR 0047 follow-up the
landed surface is missing. The events-fixups follow-up corrected the ADR path name, made the Events
entry require an enabled camera, and made the manifest refresh preserve `actions`, `frigate` and
`javaScript`. Filters, acknowledgement and the detail page stay behind OQ-63, OQ-62 and OQ-65.
Re-check the `GET /api/review` fields, the ordering and the clip flags when the Frigate digest moves.
