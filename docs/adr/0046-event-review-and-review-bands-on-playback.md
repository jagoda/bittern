# 0046. Event review and review bands on playback

*Events is a first-class destination fed by Frigate review items, played inline through the existing
HLS range proxy, and drawn as hour-aggregated review bands on the recordings timeline.*

- Status: Accepted
- Date: 2026-12-14
- Deciders: maintainer
- Related: [ADR 0016](./0016-bittern-owns-frigate-config.md),
  [ADR 0019](./0019-ui-stack.md), [ADR 0022](./0022-community-functionality-ux-wins.md),
  [ADR 0026](./0026-design-system-and-ui-review.md),
  [ADR 0027](./0027-flow-layer-above-patterns.md),
  [ADR 0043](./0043-recorded-playback-uses-frigate-hls-through-the-agent.md),
  [ADR 0044](./0044-recordings-is-one-wall-with-one-time-cursor.md),
  [architecture](../architecture.md), [flows](../design/flows.md),
  [patterns](../design/patterns.md), [copy](../design/copy.md),
  [design system](../design/README.md), [open questions](../open-questions.md),
  [implementation plan](../plan/implementation-plan.md),
  [Frigate assessment](../research/frigate-assessment.md),
  [recordings-first slice](../notes/2026-12-05-recordings-first-slice.md),
  [events review note](../notes/2026-12-14-events-review.md)

## Context

[BIT-024](../plan/implementation-plan.md#bit-024-event-list-and-review) is the event list and review
ticket. It has been deferred behind the recordings wall, and
[ADR 0044](./0044-recordings-is-one-wall-with-one-time-cursor.md) deliberately left the event list out
of the recordings destination: one wall, one cursor, one transport, and no event clips. The
recordings-first slice landed the HLS range proxy, the rail, the day control and the recorded player
island. What the owner still cannot do is ask "what happened": the wall shows footage at one minute,
and the only way to find an event is to scrub minute by minute until something appears.

The design system decides how a new surface enters. Under
[the evolution rules](../design/evolution.md#change-classes), a new destination or transition is a
flow change, and a composition of existing components into a job no pattern covers is a new pattern;
the decider entry reads: "Maintainer. An ADR as well when the pattern changes a contract with the
agent, the route set, or a release promise." This change adds a route, a review read through the
agent and a marker layer on the recordings rail, so it changes two of the three. That is why this ADR
exists rather than only a section in a pattern document.

The constraints are already decided, and this ADR does not reopen them:

- One browser listener on 443 and the administrator session for every read, with Frigate's UI and API
  on loopback only ([ADR 0016](./0016-bittern-owns-frigate-config.md),
  [ADR 0019](./0019-ui-stack.md)).
- The browser surface is server-rendered Go templates with a working no-JavaScript path; a media
  feature may require JavaScript but must say so and name the fallback
  ([ADR 0019](./0019-ui-stack.md)).
- Prefer the upstream API and the smallest product layer; do not reimplement Frigate's review or
  media work ([ADR 0022](./0022-community-functionality-ux-wins.md)).
- The recordings wall is one wall with one time cursor, one transport and no camera-scoped
  destination ([ADR 0044](./0044-recordings-is-one-wall-with-one-time-cursor.md)). The events list is
  a separate destination, not a second wall.
- Recorded playback is HLS VOD through the agent, and `clip.mp4` is rejected as a playback path
  because it does not honour `Range`
  ([ADR 0043](./0043-recorded-playback-uses-frigate-hls-through-the-agent.md)).
- Every UI change follows the design system and the flow layer
  ([ADR 0026](./0026-design-system-and-ui-review.md),
  [ADR 0027](./0027-flow-layer-above-patterns.md)).

The Frigate facts below were verified on 2026-12-14 against the pinned 0.18.3 source and API schema,
not a newer release. The pin and digest are in
[the 0.18.3 note](../notes/2026-11-26-frigate-0.18.3-pin.md) and
[the assessment](../research/frigate-assessment.md). The `/vod` path and its 502 behaviour are from
the recordings assessment section verified on 2026-12-05 and are part of every digest review.

| Fact | Detail as verified on 2026-12-14 | Source |
| --- | --- | --- |
| The review item is the review unit. | A review item is one contiguous activity segment per camera. It carries a start, an end, a severity of `alert` or `detection`, a thumbnail reference and the IDs of the object events inside it. Review items do not overlap on one camera. | Frigate 0.18.3 review response and review types |
| Per-object events are a different unit. | Event records are per tracked object, overlap freely and are filtered on their start time. They carry their own IDs, labels, zones and clip flags. They are not a non-overlapping list. | Frigate 0.18.3 event API and model |
| The review query is bounded and has no offset. | `GET /api/review` takes `cameras`, `labels`, `zones`, `reviewed`, `limit`, `severity`, `before` and `after`. There is a limit and no offset. The default range is 24 hours, so the agent always passes the day bounds. | Frigate 0.18.3 review query parameters |
| The review query's order is not newest first. | 0.18.3 orders by severity ascending and then start descending, so every alert comes before every detection. A list that must be newest first sorts in the agent. | Frigate 0.18.3 review API |
| In progress is the absence of an end. | A review item is written when it starts and its end is filled when it closes. The payload has no `in_progress` boolean. | Frigate 0.18.3 review response |
| A review item outlives its clip. | The thumbnail reference is on the review item. Clip availability is a flag on the related object records (`has_clip`, `has_snapshot`), so an item can remain after its clip is pruned. The review response does not carry `has_clip` itself in 0.18.3. | Frigate 0.18.3 review response and event model |
| The clip endpoint gives no seek. | `GET /api/{camera}/start/{s}/end/{e}/clip.mp4` returns one MP4 for the whole range and does not honour `Range`. It is generated on demand. | Frigate 0.18.3 API schema and media handler |
| The HLS range is seekable and already proxied. | `GET /vod/{camera}/start/{s}/end/{e}/master.m3u8` serves the range as fMP4 HLS. `bitternd` already proxies it under the session with playlist URI rewriting. | Frigate 0.18.3 API schema and nginx config; ADR 0043 |
| The browser cannot read Frigate directly. | Frigate sets no CORS header on the review, thumbnail or media responses, and its CSRF rule rejects cross-origin reads. A proxy is a requirement. | Frigate 0.18.3 nginx config and API middleware |
| A typical item is sub-pixel at day scale. | A 30 to 40 second item is about 0.4 to 0.6 CSS pixels wide at 1280 across a full day, 0.13 to 0.17 at 360 and 0.67 to 0.89 at 1920. | Arithmetic over a 24 hour day and the acceptance widths |

Two consequences are recorded rather than assumed. A list built from per-object events would repeat
the same minute, because several objects can be in view at once, and a band built from those events
would claim a span that belongs to one object. A review item is the unit that is already
non-overlapping, and its start and end are the span the media actually covers.

## Decision

**Events is a first-class destination fed by review items, played through the HLS range proxy, and
drawn as honest bands on the existing recordings rail.**

1. **A separate destination.** There is one new destination, `/ui/events`, titled "Events", with the
   navigation entry "Events" between "Recordings" and "Configuration". It is offered after the first
   run completes and once a camera has applied recordings. A camera has applied recordings when it is
   enabled in the applied configuration and the recording service is configured for it; footage need
   not exist, because a day with no items is the page's empty state. The header reads that from the
   applied configuration; it does not call Frigate on every render. The two destinations answer
   different questions: recordings answer "what footage do I have" at one minute across the wall;
   events answer "what happened" across the day, newest first. The list is one day at a time and linkable as `?day=YYYY-MM-DD` in the
   appliance zone. An absent day is today in the appliance zone. A day with no items is a named empty
   state, and a day outside the recording retained window is a named out-of-window state, never a
   silent clamp. The day control lists days inside that window with at least one review item, read
   from the review summary rather than by scanning every day. This is not a camera-scoped recordings
   destination; ADR 0044's one wall and one cursor stand.

2. **The unit is the review item, not the per-object event.** The list shows review items for the
   cameras the appliance manages, newest first. The row carries the camera, the start and the end,
   the severity, the thumbnail and whether the clip is still available. A review item is
   non-overlapping on a camera and has a start and an end, so it makes a readable list and an honest
   band. Per-object events overlap freely and are filtered on start time, so a list built from them
   repeats the same minute and a band built from them claims a span the object did not occupy.
   Severity is `alert` or `detection` in this pin. It is secondary detail: a word beside the time, in
   sentence case and never colour alone, not a badge that implies a state and not a filter in this
   slice. The day is the only scope in this slice; camera, object, zone and severity filters are
   follow-ups. The list is a read at load and does not live-refresh. An in-progress item is shown as
   in progress and its end is filled on the next load. An item for a camera that is no longer managed
   is not listed, because the page cannot name or play it. An item with neither a thumbnail nor a
   snapshot is left out where the read can tell, because there is nothing left to show; a thumbnail
   that is gone at request time is the row's no-media state, not a reason to remove the row in place.

3. **Playback is the existing HLS range, not `clip.mp4`.** Selecting a review item plays it inline on
   the Events page, from the item's start to its end, through the
   `/ui/recordings/media/{camera}/{start}/{end}/` route that ADR 0043 already serves. That route is a
   media route, not a product destination; it keeps its recordings name and the Events page uses it
   as it is. The player is the existing recorded player island, not a second player, and it follows
   [PB6](../design/patterns.md#recordings) (a state word, never colour alone) and
   [PB12](../design/patterns.md#recordings) (a reserved box before the first frame). The page
   does not request `/api/events/{id}/clip.mp4`: the response is one MP4 without `Range` support and
   is generated on demand, so it cannot back a seek. ADR 0043's rejection of `clip.mp4` as a
   playback path stands and is not superseded. Selecting an item does not navigate to a detail
   destination, the item is not a second URL state in this slice, and one player is open at a time;
   opening another item replaces it. Without JavaScript the play action is a link to the recordings
   page at the item's start minute, where the existing no-JavaScript form opens the range; the page
   does not promise inline playback without JavaScript. A download action, if one is added later, is
   a separate decision.

4. **Every thumbnail and any media is proxied by the agent, under the session, private.** The browser
   never talks to Frigate. Frigate sends no CORS header and its CSRF rule rejects cross-origin reads,
   so a direct image or media request cannot work and is not attempted. The thumbnail route is
   the `thumb` child of `/ui/events`, under `/ui/events/thumb/{id}?day=`. It reads the review item's
   thumbnail through the loopback API, requires the administrator session, refuses a request without
   one rather than answering with a sign-in page, and takes no form token because it reads media. It
   never sets `Cache-Control: public`: an in-progress item is `no-store`, and a completed item's
   thumbnail is `private, max-age=3600`. The DOM contains Bittern paths only; no Frigate URL,
   camera address, stream path or credential is forwarded. The recordings media route keeps its
   `no-store` rule; this decision changes only the event thumbnail route.

5. **The bands belong to the existing rail.** The recordings rail draws review bands from the same
   review read as the Events list, for the visible day and the cameras the wall shows. The bands are a
   marker layer inside the existing time range, not a second timeline, not a second cursor and not an
   overlay on the panes ([PB9](../design/patterns.md#recordings)). They are fetched once per day and visible camera set, not on every
   cursor step. At day scale a default 30 to 40 second item is under one CSS pixel wide: about 0.4 to
   0.6 at 1280, 0.13 to 0.17 at 360 and 0.67 to 0.89 at 1920. A band that cannot be drawn is
   aggregated into its hour
   rather than given a fake minimum width. The aggregate spans the hour and names the hour and the
   number of items, and selecting it seeks the earliest item's start in that hour. A band that can be
   drawn spans the item's own start and end. Selecting any band seeks the existing cursor to the
   minute the band names; it does not create a second timeline or a second keyboard scope
   ([PB9](../design/patterns.md#recordings), [PB10](../design/patterns.md#recordings)). The rail
   stays the native range and the only arrow-key control. The existing disclosure
   repeats the bands as text, and following one seeks the same cursor, so the pointer action has a
   keyboard path without a second arrow scope. The one-pixel threshold is provisional and
   [OQ-60](../open-questions.md#register) records it; a different threshold changes the drawing rule,
   not the review source or the cursor.

6. **A pruned clip is a named state, and retention is the recording retention.** An item whose clip
   has been pruned is still listed while a thumbnail or snapshot remains. The row's clip-availability
   flag decides whether it offers playback: `has_clip: false` means no play action, and the row says
   the clip is no longer kept. The flag is true when at least one related object record still has a
   clip; when none does, the row offers no playback. In the pinned release the review payload does
   not carry `has_clip` itself; clip availability lives on the related object records, so the agent
   resolves the flag from them in the same bounded day read and does not guess it from the thumbnail. A playback request may
   still fail with 400 or 404 at any time, because a clip or thumbnail can be pruned between the read
   and the request; the page shows a named no-media state, keeps the row, and does not retry in a
   loop. The page does not promise a review retention period separate from recording retention: it
   states the recording retention from the status document and says the clip may be gone while the
   item remains. Frigate's review retention is upstream state and is not a product promise.

7. **No acknowledgement or reviewed state in this slice.** The list has no acknowledge control, no
   "reviewed" filter, no write to Frigate's per-user reviewed flag, and no Bittern-owned review store.
   BIT-024's Bittern-owned acknowledgement store is deferred and stays in the plan as a follow-up.
   This ADR adds no state store, database, file or migration. A later acknowledgement decision is its
   own decision because it adds state with backup, reset, age-out and migration consequences;
   [OQ-58](../open-questions.md#register) records it with a provisional default of no
   acknowledgement.

8. **Thin fields are not relied on.** The slice does not depend on fields the API does not return.
   In-progress is derived from the item having no end, not from an `in_progress` field. Severity is
   the review item's severity only; no per-object severity is shown or inferred. The agent sorts
   newest first and does not rely on the API's order. Pagination is not offset-based: the day is one
   bounded query with a limit, and a day that reaches the limit shows the newest items and says the
   list is capped rather than pretending to be complete. A field outside the payload, including
   `has_clip` on the review item, is derived from the named related record or not shown; it is never
   invented. If a later pin adds or removes a field, this decision is re-checked at the pin review.

**Supersession.** This ADR supersedes the event-playback clause and the part of
[ADR 0043](./0043-recorded-playback-uses-frigate-hls-through-the-agent.md) item 6 that would bar an
event's own thumbnail, and the separate-event-destination and event-list clauses of
[ADR 0044](./0044-recordings-is-one-wall-with-one-time-cursor.md) decision 1 and item 9. It supersedes
nothing else. ADR 0043's HLS VOD path, its rejection of `clip.mp4` as a playback path, its session
and caching rules and its no-Frigate-URL rule remain in force. ADR 0044's one wall, one cursor, one
transport, URL state, day control, rail, gap rule, no-JavaScript form and no-camera-scoped-recordings
rule remain in force. Event clips, export, audio, downloads, thumbnails from recordings, full screen
and per-pane transport remain out of scope. The old ADRs keep their status and gain a
partial-supersession clause and a reciprocal link; their decision text is not edited.

Out of scope for this ADR: acknowledgement or reviewed state, the camera, object, zone and severity
filter set, a separate event detail destination, clip downloads, export, audio, a per-object event
list, a second timeline, event retention separate from recording retention, live refresh,
notifications, and any change to the recordings wall's one cursor or transport.
[OQ-58](../open-questions.md#register) to [OQ-61](../open-questions.md#register) record the deferrals.

## Consequences

### Positive

- The owner gets "what happened" without scrubbing the wall, and the wall keeps one cursor and one
  transport. The two questions get two destinations instead of one screen that answers neither well.
- Review items do not overlap, so the list does not repeat a minute and the bands do not claim a span
  the media does not cover.
- No new playback media path, listener, port, CORS change or CSP exception. The HLS proxy and the
  recorded player island are reused, and the browser keeps one origin.
- Media stays under the session. Private caching cuts repeat thumbnail traffic without a shared cache
  and without exposing a thumbnail after the session ends.
- The rail gains review context without a second timeline or a second keyboard scope, and the
  disclosure keeps a keyboard path for the pointer action.
- A pruned clip is a named state with the recording retention beside it, not a broken player and not
  a separate review-retention promise.
- No state store means no migration, backup, reset or age-out work in this slice.

### Negative / costs

- The review payload is thinner than the event payload: labels, zones, sub-labels and per-object
  detail are not shown. The list is coarser than a per-object list, and the owner cannot ask "show me
  every person" in this slice.
- The API's severity-first order must be corrected in the agent. A busy day reaches the cap, and the
  page then shows the newest items and says so instead of paging.
- The recordings page gains a second Frigate read for the bands: one bounded review query for the
  day and the visible camera set, on top of the recordings summary and segment queries. It is one
  more read per day and camera set, not one per cursor step, and the page's latency and capacity
  budget must include it.
- A day list with many thumbnails is many images over the session. The private cache and lazy
  loading are the mitigation, but a phone on the house LAN still fetches them.
- Aggregating sub-pixel items by hour loses exact spans at day scale. The list is the precise view
  and the band is an overview; the owner may have to select the band and then the item.
- No acknowledgement means an owner cannot mark an item done. The list is a read-only account of what
  happened, and a busy day is never cleared.
- Resolving `has_clip` from the related object records is an extra read or join inside the agent. It
  must not become a per-row query.
- The Events page needs a pattern entry and a four-width browser case before it can be reviewed. This
  ADR does not supply the screenshots, so the flow rows are targets until BIT-024 lands them.

### Follow-ups

- Accepted 2026-12-14 with the events slice. The `/ui/events` surface, the review read, the
  thumbnail proxy, the inline player and the bands land in BIT-024; the flow rows in
  [flows.md](../design/flows.md#the-events-flow-amendment-ev1) are targets until they do.
- Add the review read in BIT-024: one bounded day query per visible day and camera set, the
  newest-first sort in the agent, the cap and its copy, the in-progress derivation, the review
  summary for the day control, and the clip-availability join.
- Add the thumbnail proxy under `/ui/events/thumb/{id}?day=`, its session refusal, its cache headers
  and the test that no Frigate URL, camera address or credential appears in the HTML or the response.
- Add the inline player on the Events page through the HLS range route, with the `has_clip` gate, the
  400, 404 and 502 states, and the no-JavaScript link to the recordings page at the item start.
- Add the bands to the recordings rail: the marker layer, the hour aggregation, the disclosure links
  and the cursor seek, while keeping PB9 and PB10.
- Add the fixtures and the four-width browser cases named in BIT-024. Use the review response
  fixtures for in progress, both severities, a pruned clip with a remaining thumbnail, a missing
  thumbnail, an empty day, a capped day and several cameras, and reuse the recordings HLS fixture for
  the item range.
- Add the Events pattern entry and its state matrix under the new-pattern class when the frontend
  change lands. This ADR owns the destination and the flow, not the screen pattern (ADR 0027's
  one-way rule).
- Confirm OQ-58 to OQ-61 with the maintainer. The provisional defaults are no acknowledgement, no
  severity filter, a one CSS pixel aggregation threshold and no separate detail page.
- Re-verify the review fields, the ordering and the clip flags whenever the Frigate digest moves, and
  re-date the assessment when the review section is checked.

## Alternatives considered

| Alternative | Why it was rejected |
| --- | --- |
| Build the list and the bands from per-object events. | Events overlap freely and filter on start time, so the list repeats a minute and a band claims a span one object did not occupy. The review item is the non-overlapping unit. |
| Put the event list inside the recordings wall as a panel. | The wall answers "what footage do I have" at one minute. A panel would compete with the one cursor and the one transport, and ADR 0044's one wall would become two screens in one. |
| Use `/api/events/{id}/clip.mp4` for playback. | The response is one MP4 without `Range`, so the owner can press play but cannot seek, and it is generated on demand. ADR 0043 already rejects it. |
| Use Frigate's own review UI through an iframe or proxy. | It reopens ADR 0016 and ADR 0022, puts an upstream UI on the product surface and puts a Frigate URL in the browser. |
| Give each review item its own detail page now. | A detail page adds a destination, an object-scoped URL and a second place to show the same item before the inline player is proven. OQ-61 keeps it open. |
| Draw every item at a minimum width on the rail. | A 30 to 40 second item is sub-pixel at day scale, so a minimum width would claim a span the media does not cover. Aggregate by hour and say so. |
| Add a Bittern-owned acknowledgement store now. | It adds state with backup, reset, age-out and migration consequences before the product has decided what reviewed means. BIT-024 keeps it as a follow-up. |
| Add a severity filter now. | Severity is secondary detail in this slice, and a filter is a control, a URL state and a maintenance surface. OQ-59 records the options. |
| Let the browser fetch the thumbnail or media from Frigate. | Frigate sends no CORS header and its CSRF rule rejects cross-origin reads, so it cannot work. It would also put a Frigate path and port on the product surface. |
| Cache thumbnails publicly to cut traffic. | A thumbnail is private camera content. The cache is `private` at most; in-progress items are `no-store`. |

## References

- [Architecture](../architecture.md)
- [Flows](../design/flows.md), [patterns](../design/patterns.md),
  [copy rules and glossary](../design/copy.md), [design system](../design/README.md)
- [Open questions](../open-questions.md), [implementation plan](../plan/implementation-plan.md),
  [BIT-024](../plan/implementation-plan.md#bit-024-event-list-and-review)
- [ADR 0016: Bittern owns the control surface](./0016-bittern-owns-frigate-config.md)
- [ADR 0019: UI stack and TLS](./0019-ui-stack.md)
- [ADR 0022: community functionality, UX wins](./0022-community-functionality-ux-wins.md)
- [ADR 0026: design system and UI review](./0026-design-system-and-ui-review.md)
- [ADR 0027: flow layer above patterns](./0027-flow-layer-above-patterns.md)
- [ADR 0043: recorded playback uses HLS through the agent](./0043-recorded-playback-uses-frigate-hls-through-the-agent.md)
- [ADR 0044: recordings is one wall with one time cursor](./0044-recordings-is-one-wall-with-one-time-cursor.md)
- [Frigate assessment, recordings and playback](../research/frigate-assessment.md#recordings-and-playback-verified-2026-12-05)
- [Recordings-first slice note](../notes/2026-12-05-recordings-first-slice.md)
- Frigate 0.18.3 API schema:
  <https://github.com/blakeblackshear/frigate/blob/v0.18.3/docs/static/frigate-api.yaml>
- Frigate 0.18.3 review API:
  <https://github.com/blakeblackshear/frigate/blob/v0.18.3/frigate/api/review.py>
- Frigate 0.18.3 review query parameters:
  <https://github.com/blakeblackshear/frigate/blob/v0.18.3/frigate/api/defs/query/review_query_parameters.py>
- Frigate 0.18.3 review response:
  <https://github.com/blakeblackshear/frigate/blob/v0.18.3/frigate/api/defs/response/review_response.py>
- Frigate 0.18.3 nginx config, the `/vod` auth rule:
  <https://github.com/blakeblackshear/frigate/blob/v0.18.3/docker/main/rootfs/usr/local/nginx/conf/nginx.conf>
