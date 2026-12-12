# 0046. The appliance zone drives camera overlays and the recording engine

*The IANA zone in `appliance.yaml` is the one zone for the appliance, the cameras, and the Frigate
container; a camera gets the best tier it accepts, and its clock and its overlay zone are reported as
two separate facts.*

- Status: Accepted
- Date: 2026-12-12
- Deciders: product owner, maintainer
- Related: [ADR 0005](./0005-dual-nic-isolated-camera-network.md),
  [ADR 0016](./0016-bittern-owns-frigate-config.md),
  [ADR 0035](./0035-appliance-as-time-authority.md),
  [ADR 0045](./0045-apply-verifies-live-engine-config.md),
  [architecture](../architecture.md), [status contract](../status.md),
  [camera time note](../notes/2026-11-27-camera-time-onvif.md),
  [time sync and timezone note](../notes/2026-12-12-camera-time-sync-and-timezone.md),
  [Frigate assessment](../research/frigate-assessment.md), [OQ-41](../open-questions.md),
  [OQ-43](../open-questions.md), [OQ-56](../open-questions.md)

## Context

[ADR 0035](./0035-appliance-as-time-authority.md) makes the appliance the time authority for the
camera segment. It keeps the system and hardware clocks in UTC, serves NTP to `cam0` only, and
prefers an ONVIF NTP configuration over a pushed time. It deliberately leaves camera time zones in
NTP mode out of scope and leaves Frigate's own time zone out of scope.

That is not enough for the picture. A camera burns its local time into its own overlay. A camera
whose UTC is correct but whose zone is wrong shows the wrong date and hour in the only timestamp the
owner sees in the video. A camera whose fixed offset was copied before a daylight-saving change
shows the wrong hour until something writes the new offset. The owner sees a permanently wrong
artefact, not a transient status.

The value already exists. `identity.timezone` has been required since
[schema version 1](../../schema/versions/v1/appliance.schema.json) and the current
[schema](../../schema/appliance.schema.json) requires it. The setup review step already prefills it
from the browser's `Intl.DateTimeFormat().resolvedOptions().timeZone`, allows an override, and falls
back to `UTC`. The applier already writes it. What is missing is that the value does not reach the
system time zone, the Frigate container, or a camera zone in NTP mode, and an unknown zone is
silently normalised instead of rejected.

The camera side already has an ONVIF Device client, a per-camera 15 minute check, and a cached
capability result (`agent/internal/cameratime`, `agent/internal/onvif`). The change is therefore in
the zone layer, not a new protocol stack.

## Decision

**1. There is one zone value, and it is the existing `identity.timezone`.**

- The value is an IANA name such as `Europe/Stockholm`. It is validated against the tz database when
  `appliance.yaml` is loaded and when the CLI or UI writes it. An unknown name is a validation error
  at `$.identity.timezone`, never a silent `UTC`.
- No new schema field and no schema version bump are needed. The field has been required since
  version 1 and every migration preserves it. A no-op version 4 would force every device through a
  migration for no shape change, so this decision does not add one. Older version 1 and version 2
  documents keep loading through the existing migration chain.
- The system clock and the hardware clock stay UTC. The zone changes labels, not the instant.

**2. The same value has three consumers.**

- The appliance's own system zone. The apply transaction sets `/etc/timezone` and makes
  `/etc/localtime` point at the matching zone file, as a journalled step after validation and before
  unit restarts. A failed apply restores the previous zone. The step is idempotent and verifies its
  own result. `timedatectl set-timezone` is not used, so no code gains a clock-setting path.
- The Frigate container. The compose renderer writes `environment: TZ: <identity.timezone>`. Frigate
  uses the container zone for its log timestamps and for the local time of its 02:00 region-grid
  refresh; its recording directory tree stays UTC. The generated compose file is covered by the normal
  golden-render test.
- The camera overlay. `bitternd` gives each camera the best zone tier it accepts, described below.

The three consumers are read from the same field, so they cannot disagree about the zone. The
`chrony` render is unchanged: NTP carries UTC and a time zone is not a clock source.

**3. Camera zone tiers are probed downward and the result is recorded per camera.**

The tiers, best first:

| Tier | ONVIF value | DST handling | Re-apply needed |
| --- | --- | --- | --- |
| `iana` | The IANA name, for example `Europe/Stockholm`, with `DaylightSavings` set to the current state | The camera's own tz database computes the offset | No |
| `posix` | A POSIX string generated from tzdata, for example `CET-1CEST,M3.5.0,M10.5.0/3`, with `DaylightSavings` set to the current state | The rule travels with the string; the camera flips itself | No |
| `offset` | The offset in force now, for example `CET-1` or `CEST-2`, with `DaylightSavings=false` | Bittern re-applies at the next transition | Yes |
| `camera` | The camera's own zone, preserved so the clock source keeps working | The camera's own rules, which may be wrong | Not applicable |

- Detection is per camera and never assumed from a model, vendor, or streaming profile. The client
  reads the clock first, tries the tier writes, and reads the clock back. A write that returns a SOAP
  fault after the camera has changed its state is accepted only when the read-back proves the change.
- The ONVIF `DaylightSavings` boolean is the current state, not a policy switch. It follows
  `now.In(zone).IsDST()` for the name and POSIX tiers; the fixed-offset tier sends false because the
  offset already includes the current shift. Sending true in winter would ask the camera to add an
  hour it has not earned.
- The accepted tier, the value sent, whether the camera's local time confirmed it, and the detail are
  cached with the camera health record. They are derived state, never written into `appliance.yaml`.
- A camera that accepts the name but does not report its local time is recorded as accepted but
  unconfirmed. It is not reported as verified.
- If every tier is refused, the clock path is still kept where possible with the camera's own zone.
  The result is a specific per-camera zone detail, not a silent skip. The clock and the zone are
  separate findings: `ok` clock plus `camera` zone is a correct recording clock and a possibly wrong
  overlay.
- The tier probe adds ONVIF operations. The per-client operation bound moves from 16 to 32, still
  under the 15 second per-camera budget and the five second per-operation bound.

**4. A fixed offset is re-applied at the transition, not only on the periodic check.**

- The runner derives the next offset transition from the tz database with
  `timezone.NextTransition`, which scans and then bisects the transition instant. A camera in the
  `offset` tier has its next check brought forward to one minute after that instant. The runner's
  existing one minute loop then runs the pass at that time.
- The cheap 15 minute reconcile stays. It repairs a camera that was offline at the transition, a
  camera whose zone changed outside Bittern, and a camera that lost its configuration. It is
  read-only when the camera already agrees.
- The worst case for a healthy `offset` camera is one minute after the transition. A camera that is
  offline or failing at the transition keeps the old offset until its first successful check after it
  returns. That is one interval (15 minutes) for a healthy camera, one hour after three consecutive
  failures, and six hours after 24 hours of continuous failure. The overlay is wrong for that window;
  the recording clock is not.
- The `iana` and `posix` tiers need no re-apply. The camera's own rule changes the label. If a camera
  accepts a POSIX rule but does not actually apply its DST part, that is a device defect recorded by
  [OQ-43](../open-questions.md); the periodic check cannot detect it without a transition.

**5. The owner sees clock and overlay separately.**

The camera time section gains `zone_tier`, `zone_verified`, and `zone_detail`. The camera card shows a
separate overlay sentence under the clock sentence. `zone_tier=camera` says the camera refused the
zone and the picture may show the wrong local time, even when the clock badge is `ok`. Technical
details name the tier and the value. Mechanism names do not enter primary copy.

**6. Out of scope.**

- A per-camera zone override. One appliance zone is the product decision.
- A settings screen for changing the zone after setup. Setup owns the value; [OQ-56](../open-questions.md)
  records the missing surface.
- Frigate's `ui.timezone` setting. Bittern's own UI and status are the browser surface; Bittern does
  not serve Frigate's UI.
- The upstream NTP source set, which remains [OQ-20](../open-questions.md).
- A change to the camera clock source. The NTP-first order from ADR 0035 is unchanged.

## Consequences

### Positive

- The overlay and the recording timeline can be made to agree without asking the owner for a second
  value, a per-camera zone, or a manual offset.
- A camera that accepts a name or a POSIX rule handles its own daylight saving. Only the weakest
  device needs a re-apply, and that re-apply is scheduled at the transition rather than left to the
  next routine poll.
- The system logs, the Frigate logs, and the camera overlay all name the same zone, so a support
  bundle has one frame of reference.
- A camera that refuses the zone is visible as a zone failure, not hidden behind a healthy clock.

### Negative / costs

- The zone now reaches three side effects: a system file pair, a compose environment, and a camera
  write. A failure in any of them must be reported without pretending the others succeeded.
- The tier probe costs more ONVIF operations. The 32 operation bound and the 15 second budget are
  tighter than a single-tier client, and a camera that refuses every tier takes the longest path.
- A fixed-offset camera can still be wrong for up to one minute at a transition, and longer if it is
  offline. The window is stated rather than hidden.
- A camera that accepts a name but does not report local time is only accepted, not verified. The
  product says so instead of claiming the overlay is right.
- An unknown zone now fails configuration load. A hand-edited file with a typo no longer silently
  becomes UTC, which is safer but is a breaking change for that bad input.

### Follow-ups

- Add the accepted tier, value, and verification result to the camera matrix for every tested model
  ([OQ-41](../open-questions.md), [OQ-43](../open-questions.md)).
- Measure whether the reference cameras accept the POSIX rule, and whether their DST flag changes the
  label at the transition. The generated rule is tested over the tz database, not over a camera.
- Decide where the owner edits the zone after setup ([OQ-56](../open-questions.md)).
- Add a field check that the system zone, the container `TZ`, and the camera overlay agree after an
  apply and across a DST boundary.
- Re-verify the Frigate `TZ` facts when the pin moves.
- If the owner wants a version 4 marker for this behaviour, it is a separate version-only migration
  with no field change. It is not needed to read old documents and is deliberately not added here.

## Alternatives considered

- **Use the browser zone only in the UI.** Rejected: it changes what the owner reads on screen and
  nothing in the camera or the container. The burned-in overlay is the artefact the owner actually
  sees in the recording.
- **Add no appliance value and keep UTC everywhere.** Rejected: the field already exists, and a UTC
  overlay is wrong for every owner not in UTC. It also makes the Frigate logs and the system logs
  disagree with the owner's day.
- **Set only a fixed offset on every camera.** Rejected as the primary path: an offset copied today
  is wrong after the next transition, and re-applying it is the weaker fallback. It stays as tier
  three for cameras that accept nothing better.
- **Assume every ONVIF stack accepts a POSIX string.** Rejected: the ONVIF field is a POSIX token but
  devices differ in what they implement and some accept only a manual time. The tier is detected,
  not assumed.
- **Let the periodic check handle DST.** Rejected as the only mechanism: a 15 minute poll is a worst
  case of 15 minutes of wrong overlay. The transition schedule makes it one minute for a healthy
  camera and keeps the poll as the repair path.
- **Set the system zone with `timedatectl`.** Rejected: it introduces a general clock-setting tool
  into the product and bypasses the apply journal. The direct file pair is smaller, transactional,
  and verifiable.
- **Use Frigate's `ui.timezone` instead of `TZ`.** Rejected: Bittern does not serve Frigate's UI, and
  the container `TZ` is what covers Frigate's own logs and its 02:00 region-grid refresh.

## References

All URLs accessed 2026-12-12.

- Frigate installation, including the `TZ` compose environment:
  <https://docs.frigate.video/frigate/installation>
- Frigate full reference config, including `ui.timezone` and `time_format`:
  <https://docs.frigate.video/configuration/advanced/reference>
- Frigate recording layout, stated as UTC: <https://docs.frigate.video/configuration/record>
- Frigate 0.18.3 release: <https://github.com/blakeblackshear/frigate/releases/tag/v0.18.3>
- Frigate 0.18.3 `frigate/util/time.py`, `frigate/log.py`, `frigate/api/media.py` and
  `frigate/config/ui.py` at the pinned tag:
  <https://github.com/blakeblackshear/frigate/tree/v0.18.3>
- ONVIF Core Specification 26.06, `GetSystemDateAndTime` and `SetSystemDateAndTime`:
  <https://www.onvif.org/specs/core/ONVIF-Core-Specification.pdf>
- ONVIF Device service WSDL: <https://www.onvif.org/ver10/device/wsdl/devicemgmt.wsdl>
- IANA time zone database: <https://www.iana.org/time-zones>
- [ADR 0035](./0035-appliance-as-time-authority.md), [the camera time note](../notes/2026-11-27-camera-time-onvif.md)
