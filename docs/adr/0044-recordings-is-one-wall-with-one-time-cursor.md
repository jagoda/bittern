# 0044. Recordings is one wall with one time cursor

*`/ui/recordings` shows the camera wall at one retained minute, moves that single minute forward or
back, and reaches live in one labelled action, without event lists, clips or export.*

- Status: Proposed; a separate event destination and the event list superseded in part by
  [ADR 0047](./0047-event-review-and-review-bands-on-playback.md)
- Date: 2026-12-05
- Deciders: maintainer
- Related: [ADR 0016](./0016-bittern-owns-frigate-config.md),
  [ADR 0022](./0022-community-functionality-ux-wins.md),
  [ADR 0026](./0026-design-system-and-ui-review.md),
  [ADR 0027](./0027-flow-layer-above-patterns.md),
  [ADR 0034](./0034-live-view-owned-by-bittern.md),
  [ADR 0037](./0037-nvr-grid-per-pane-quality-and-full-screen.md),
  [ADR 0038](./0038-live-wall-controls-act-in-place.md),
  [ADR 0043](./0043-recorded-playback-uses-frigate-hls-through-the-agent.md),
  [ADR 0047](./0047-event-review-and-review-bands-on-playback.md),
  [design system](../design/README.md), [patterns](../design/patterns.md),
  [flows](../design/flows.md), [copy](../design/copy.md),
  [implementation plan](../plan/implementation-plan.md),
  [recordings-first slice](../notes/2026-12-05-recordings-first-slice.md)

## Context

[BIT-025](../plan/implementation-plan.md#bit-025-playback-and-recording-timeline) describes a recording
browser with continuous recordings, event clips, a timeline of ranges and gaps, and the retained window.
[BIT-024](../plan/implementation-plan.md#bit-024-event-list-and-review) describes the event list it
would sit beside, and neither exists. The first slice therefore has to answer a product question before
it answers a feature list: what is the smallest recordings surface that is worth shipping on its own?

The design system decides how a new surface enters, and the answer is not a style choice. Under
[the evolution rules](../design/evolution.md#change-classes), a composition of existing components
into a job no pattern covers is a **new pattern**, and its decider entry reads: "Maintainer. An ADR as
well when the pattern changes a contract with the agent, the route set, or a release promise." This
pattern does all three. It adds a destination and a navigation entry to
[the flow layer](../design/flows.md), it adds agent media routes
([ADR 0043](./0043-recorded-playback-uses-frigate-hls-through-the-agent.md)), and it carries the P4
release criterion that "live view, event review, playback and camera and detector configuration pass
the phone and desktop checks" ([implementation plan](../plan/implementation-plan.md)). That is why this
ADR exists rather than only a section in the pattern document.

The constraints are already decided:

- One browser listener on 443 and the Bittern session for every read
  ([ADR 0016](./0016-bittern-owns-frigate-config.md), [ADR 0019](./0019-ui-stack.md)).
- The live wall's composition, its six layouts, its per-device layout cookie, its compact pane overlay
  and its one-tab-stop keyboard model ([ADR 0037](./0037-nvr-grid-per-pane-quality-and-full-screen.md),
  [ADR 0038](./0038-live-wall-controls-act-in-place.md)). The recordings wall mirrors that shape
  rather than inventing a second one.
- The recorded stream is the main profile only, because the renderer emits one FFmpeg input with the
  roles `detect` and `record` on the main path (`agent/internal/render/frigate.go`) and the schema has
  no per-stream recording choice.
- Retention is one appliance-wide value, `storage.recording.retention_days`, default 14
  (`schema/README.md`), so the retained window is a property of the device, not of each camera.
- Playback media arrives as HLS VOD through the agent ([ADR 0043](./0043-recorded-playback-uses-frigate-hls-through-the-agent.md)).

The facts that shape the surface:

- An owner asking "what happened" wants one moment across every camera, not one camera at a time. The
  camera-at-a-time browser is what the camera list and the live picker already do.
- A day of minutes is 1,440 positions. At 360 CSS pixels that is about 0.23 pixels per minute and at
  1280 about 0.86, so no rail can resolve a minute by pointer position. The rail is a coarse control
  and the readout is the truth.
- Minute precision at the ends of the rail can only be promised where the data proves it. The day and
  boundary facts come from bounded per-camera queries, so the copy may name a minute exactly where
  those queries returned one.
- Frigate keeps keyframe-aligned segments, so the picture is not frame-exact to an arbitrary second.
  A page that showed seconds would promise precision the media does not have.

## Decision

1. There is one destination, `/ui/recordings`, titled "Recordings", with the navigation entry
   "Recordings" between "Live" and "Status" for a signed-in session that has at least one camera. There
   is no camera-scoped recordings destination in this slice, and "Playback" stays the internal feature
   word and never appears in primary copy.
2. The page is a wall of recorded panes that mirrors the live wall: the same six layouts, the same
   per-device layout cookie, the same compact pane overlay, the same one-tab-stop keyboard model, and
   no per-pane chrome. A pane carries its camera name and that pane's state only; it carries no stream
   choice, because there is one recorded rendition. The wall overlay keeps the layout picker and carries
   no full-screen control, because full screen is out of scope here.
3. There is one time cursor for the whole wall. No pane has its own cursor, and no pane may move the
   cursor on its own. The cursor is a minute from the day's first to last recorded minute, and the
   transport is one row: play and pause, one minute back, one minute forward, and "Live".
4. The cursor and the day are the page's URL state: `?day=YYYY-MM-DD&at=HH:MM` in the appliance zone.
   The destination is **persistent** under flow rule F8: a reload, a bookmark or a second tab renders
   the same minute. A minute outside the day's recorded range opens the nearest recorded minute and
   names the adjustment; a retained day with no recordings renders the named no-recording state.
   Neither case is a silent replacement.
5. The day control lists only days inside the retained window that have at least one recording, so the
   empty and out-of-window states are reached by a stale bookmark, a pruned day or a direct URL.
6. The rail spans the day's first to last recorded minute and draws the recorded spans and the gaps
   inside it. Minute precision at both ends is asserted only where the bounded per-camera queries
   return it; where they do not, the page does not name a minute.
7. A gap is a fact, not an instruction. The gap state says "No recording at HH:MM." and the rail shows
   where footage is. Inside a gap this slice does not promise a nearest recorded minute, and the
   lookup that would prove one is its own ticket. A requested minute outside the day's first and last
   recorded minute is not a gap: it opens that boundary and names the adjustment (decision 4).
8. The page works without JavaScript in a gated form: the day control, the readout, one "Open" submit,
   the sentence that playing a recording needs JavaScript, and the "Live" exit. It does not fall back
   to a still frame, because no endpoint provides one for an arbitrary minute.
9. Out of scope: the event list, event clips, export, audio, downloads, thumbnails from recordings,
   full screen, a camera-scoped destination, and any per-pane transport.

## Consequences

### Positive

- One concept, one cursor, one transport. The owner learns one control and it applies to every camera.
- The page reuses the wall's layout, cookie, overlay and keyboard model, so there is no second wall to
  keep in step and no restyle of the live one.
- The URL is the state, so the page survives a reload, a bookmark, a second tab and a session
  round-trip through sign-in without a session store.
- The rail's honesty rule keeps the copy inside what the data proves, which is the same discipline the
  status page applies to unknown and stale values.

### Negative / costs

- A wall of N panes is N media sessions, so the cost ADR 0043 records is multiplied by the layout.
- Minute granularity will feel coarse to an owner who wants "the second the car left". The step and the
  readout are the precise path, and seconds arrive only with a finer control and a finer promise.
- No nearest-minute jump makes a gap more work to leave: the owner steps or drags. That is a deliberate
  first-slice limit with a ticket, not a finished interaction.
- Two new design-layer entries (a component and a pattern) and a flow-layer entry land before any code,
  which is the process cost of not smuggling a new surface in as a ticket fix.
- A day control that lists only days with recordings hides the days that are missing. The empty and
  out-of-window states carry that fact instead, and they are the reason the copy has to be exact.

### Follow-ups

- [BIT-047](../plan/implementation-plan.md#bit-047-nearest-recording-lookup) adds the bounded
  nearest-recording lookup, then the gap copy may name the nearest minute. Until it lands, the copy
  does not.
- The frontend change implements the pattern rules, the component entry and the flow rows, and adds the
  browser case at four widths.
- Re-verify minute precision, the rail bounds and the retained-window copy whenever the recording
  queries or the retention field change.

## Alternatives considered

| Alternative | Why it was rejected |
| --- | --- |
| A variant of the Live view pattern | The live job is "is each stream live, and how do I recover". This job is "what did the wall look like at one minute". A variant may not change a pattern's state matrix or primary action ([design system](../design/README.md#the-one-way-rule)), and the live rules describe a state machine that has no meaning for recorded media. |
| One cursor per pane | It makes the owner answer the same question N times and turns the wall into N small players. The product question is what was happening across the site at one moment. |
| Camera-at-a-time playback, reached from the camera list | It is the shape the camera list and the live picker already have, and it loses the wall. It remains a possible later destination, not this slice. |
| Clips first, timeline later | There is no event list yet (BIT-024 is deferred), so clips would need a browsing surface of their own and would still not answer "what happened at 21:53". |
| Seconds-granular scrubber | The media is keyframe-aligned and the rail cannot resolve a second at any acceptance width. The page would promise precision it cannot keep. |
| Storing the cursor in a cookie | It would make the page transient and invisible to a bookmark, and the layout cookie already carries per-device preference. The cursor is page state, so it belongs in the URL. |
| Reading Frigate's own recordings UI in an iframe | It reopens ADR 0016 and ADR 0022, and it would put an upstream UI on the product surface. |

## References

- [Design system](../design/README.md), [evolution rules](../design/evolution.md#change-classes),
  [patterns](../design/patterns.md), [components](../design/components.md),
  [flows](../design/flows.md), [copy](../design/copy.md), [tokens](../design/tokens.md)
- [ADR 0043](./0043-recorded-playback-uses-frigate-hls-through-the-agent.md)
- [BIT-025](../plan/implementation-plan.md#bit-025-playback-and-recording-timeline),
  [BIT-047](../plan/implementation-plan.md#bit-047-nearest-recording-lookup)
- [Recordings-first slice note](../notes/2026-12-05-recordings-first-slice.md)
