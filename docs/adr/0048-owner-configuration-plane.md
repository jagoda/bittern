# 0048. Owner configuration plane

*Bittern exposes one curated, reversible configuration destination, separate from the first-run wizard
and from reset.*

- Status: Accepted
- Date: 2026-12-14
- Deciders: maintainer
- Related: [ADR-0006](./0006-declarative-config-and-renderer.md),
  [ADR-0016](./0016-bittern-owns-frigate-config.md),
  [ADR-0017](./0017-reset-levels-and-decommissioning.md),
  [ADR-0019](./0019-ui-stack.md), [ADR-0024](./0024-onvif-discovery-levels.md),
  [ADR-0027](./0027-flow-layer-above-patterns.md),
  [architecture](../architecture.md), [flows](../design/flows.md),
  [open questions](../open-questions.md),
  [implementation plan](../plan/implementation-plan.md),
  [Frigate assessment](../research/frigate-assessment.md),
  [Frigate 0.18.3 pin](../notes/2026-11-26-frigate-0.18.3-pin.md)

## Context

After the first run completes, Bittern has no owner-facing way to change a device setting. The
first-run wizard is transient, shaped for a first configuration, and has no configured check; the
flow layer records `Setup` staying in the header after completion as a defect against N1 and N5
([flows](../design/flows.md)). The only other route is configuration reset, which replaces
`appliance.yaml` with a minimal default and clears the camera inventory
([ADR 0017](./0017-reset-levels-and-decommissioning.md)). Using reset to correct a time zone destroys
the site's camera setup and recording continuity. The camera list edits one camera and cannot change a
device-wide setting.

[BIT-026](../plan/implementation-plan.md#bit-026-camera-detector-and-owner-configuration) already
calls for camera, detector, recording, retention, notification and zone settings. It is a schema and
surface list, not a destination decision, and it leaves the owner with no place to change the
appliance-wide settings the product already has or is about to add.

The constraints on the destination are already decided. [ADR 0016](./0016-bittern-owns-frigate-config.md)
makes `appliance.yaml` authoritative, gives `bitternd` the only write path to Frigate's `config.yml`,
and rules out raw Frigate passthrough. [ADR 0006](./0006-declarative-config-and-renderer.md) makes the
schema versioned with ordered migrations, and every new field carries a renderer change, validation,
and tests. [ADR 0019](./0019-ui-stack.md) keeps the browser surface server-rendered Go templates with
HTMX on 443. [ADR 0027](./0027-flow-layer-above-patterns.md) makes the flow layer binding for
destinations, entries, exits and navigation rules, and the design system makes a new destination a flow
change with an ADR when it changes the route set.

The Frigate facts that shape the setting list were re-checked on 2026-12-14 against the pinned 0.18.3
documentation and source, not a newer release. The repository pin and digest are in
[the 0.18.3 note](../notes/2026-11-26-frigate-0.18.3-pin.md) and the
[Frigate assessment](../research/frigate-assessment.md); `defaults/frigate.yaml` still names 0.18.3,
verified 2026-11-26.

| Fact | Detail as verified on 2026-12-14 | Source |
| --- | --- | --- |
| There is no recording-mode key. | Frigate has `record.enabled` and retention blocks, not a `mode` key. The owner-visible mode is an outcome of the days values and the review retention. | Frigate 0.18.3 `docs/docs/configuration/record.md` |
| Mode is expressed through retention. | `record.continuous.days` keeps continuous footage, `record.motion.days` keeps motion footage, and `record.alerts.retain` and `record.detections.retain` keep review clips and their `days` and `mode`. | Frigate 0.18.3 record documentation |
| Clip length is pre- and post-capture seconds. | `record.alerts.pre_capture`, `record.alerts.post_capture`, and the `record.detections` equivalents are seconds around a review item. The default is 5 seconds each, and pre-capture is capped at 60 seconds. | Frigate 0.18.3 record documentation |
| There is no top-level timezone key. | The container takes its zone from the `TZ` environment variable. Frigate's `ui.timezone` only changes the display in Frigate's own UI, which is not a product surface. | Frigate 0.18.3 installation documentation and `frigate/config/ui.py` |
| Detection off stops events and alerts, not recording. | With `detect.enabled: false` no alerts or detections are created, so alert and detection retention keeps nothing. Continuous and motion retention still work. | Frigate recordings troubleshooting, checked 2026-12-14 |

Bittern's renderer already maps `storage.recording.retention_days` to continuous, motion, snapshot,
alert and detection retention (`agent/internal/render/frigate.go`), and `identity.timezone` is already a
schema field. The plane is therefore mostly a destination over fields that exist or are small
extensions, not a second configuration engine.

ADR 0017 is complemented, not contradicted. Its three reset levels, their blast radii, their
confirmation rules and their handoff workflow stay binding. The plane is not a reset level: it destroys
no configuration, never removes the camera inventory, identity or secrets, and applies atomically. It
is not footage-neutral. Lowering `storage.recording.retention_days` prunes recordings older than the
new window, and switching to `events` sets continuous and motion retention to zero, so continuous
footage outside the event clips is pruned. Reset stays the route for identity, network, storage and
camera-inventory destruction, for decommissioning, and for recovering an administrator password. The
flow statement that reconfiguration is a reset is in [flows](../design/flows.md), not a decision in
ADR 0017, and flow amendment S1 below updates it. No accepted ADR text is edited, and no superseding
ADR is needed for this change.

## Decision

**Bittern exposes one curated configuration destination for a named set of reversible configuration
values, separate from the first-run wizard and from destructive configuration reset.**

1. The destination is `/ui/configuration`, titled "Configuration", for a signed-in owner after the
   first run completes. Configuration is the owner term for this object in
   [copy.md](../design/copy.md#glossary); the destination edits the same configuration document, so it
   does not add a second name. It is persistent: it renders from `appliance.yaml` and the route alone,
   so a reload, a bookmark and a second tab show the current configuration.
2. The first slice edits exactly these values, and no others:
   - the appliance time zone, `identity.timezone`;
   - the recording mode, `continuous` or `events`;
   - the clip length, as pre-capture and post-capture seconds;
   - the retention window, `storage.recording.retention_days`;
   - automatic camera management;
   - detection and events.
3. The destination is one page with grouped sections and one filled action, "Apply configuration". Its
   single decision is the curated configuration document. The action follows
   [copy.md](../design/copy.md#sentence-rules): "Apply" is the product verb for writing a
   configuration, and a button names what happens to the object. The edit-form reading that produced
   "Save" is not the rule for this write. A later split into one destination per section is a flow
   change, not a schema change, and is not part of this decision.
4. An apply writes `appliance.yaml` only through the agent API and the existing render, validate, apply
   and rollback transaction. The plane is not a second writer, does not call Frigate's API to change
   configuration, and does not expose a raw Frigate editor. One writer per
   [ADR 0016](./0016-bittern-owns-frigate-config.md) still holds.
5. The new fields land in schema version 4 with a v3 to v4 migration, per
   [ADR 0006](./0006-declarative-config-and-renderer.md). The migration defaults to today's behaviour:
   continuous recording, which keeps the same footage as today's continuous plus motion defaults,
   5 second pre- and post-capture, detection on, automatic camera management on, the existing retention
   and the existing zone. The UI and CLI read older schema versions.
6. Recording mode is an owner concept rendered from retention, not a Frigate key. `continuous` keeps
   all footage for the retention window; `events` keeps alert and detection clips only. Motion-only
   recording is not offered in v1. The renderer expresses the mode through `record.continuous.days`,
   `record.motion.days`, and the `alerts` and `detections` retain blocks.
7. Clip length and retention are separate controls. Clip length is pre-capture and post-capture
   seconds, applied to alert and detection clips; retention is a number of days. There is no single
   "duration" scalar, because the two answer different questions and map to different Frigate keys.
8. Automatic camera management is one switch that gates the appliance's own automatic camera actions
   that already exist: serving time on `cam0` and assigning camera addresses through DHCP reservations.
   It does not add discovery, and it does not gate discovery; discovery stays explicit under
   [ADR 0024](./0024-onvif-discovery-levels.md).
9. Detection and events is one appliance-wide switch. Turning it off disables Frigate detection, so no
   events and no alerts are produced; footage recording is unaffected. Per-camera detection stays with
   camera settings, not with this plane.
10. After an apply the owner returns to `/ui/configuration`, and the destination shows the applied
    generation and apply time from the apply record. That is the persistent result; a one-shot query
    message is not. A validation failure re-renders the same destination at 422 with the values
    intact. An apply failure returns to the destination, names the failing step, names the restored
    generation, and does not repeat the apply on reload.
11. A signed-in owner reaches the destination from one header entry after the first run completes.
    Under N3 the entry carries the destination's name, `Configuration`, and `Setup` is not offered
    after that completion (N5). The header placement and the removal wiring remain
    [OQ-32](../open-questions.md#register)'s and
    [BIT-036](../plan/implementation-plan.md#bit-036-first-run-and-flow-contradictions-from-the-flow-layer)'s;
    flow amendment S1 in [flows](../design/flows.md) records the plane's requirement.
12. The plane never performs a reset. It states the difference: reversible configuration is here;
    identity, network, storage, camera-inventory destruction and media erasure are a reset
    ([ADR 0017](./0017-reset-levels-and-decommissioning.md)), and configuration reset keeps its role
    for the destructive case. The link to the reset destination is deferred, not removed: no reset
    destination exists yet, and
    [BIT-010](../plan/implementation-plan.md#bit-010-factory-reset-and-support-bundle-skeleton) owns
    it. The link is added when that destination exists, and until then the page must not claim or
    offer reset.

This ADR does not supersede any accepted ADR. ADR 0017's reset levels remain binding, and ADR 0016's
one-writer rule is applied, not changed.

Out of scope for this ADR: a raw Frigate configuration editor, zone and mask editing, notification
channels, per-camera detector assignment, network or identity editing beyond the time zone, camera
add or remove, user accounts, localization, and any change to the reset levels. The camera and detector
settings in BIT-026 still follow their own scope and the ADR 0016 rules.

## Consequences

### Positive

- A wrong time zone, a retention change, or a recording-mode change no longer costs the camera
  inventory. The owner has a configuration route that keeps the site setup, and reset keeps its
  destructive role. The one thing that route cannot restore is footage a retention or mode change
  prunes; see the recording-loss consequence below.
- The one-writer rule holds. The plane submits a configuration document; `bitternd` validates,
  migrates, renders, applies and rolls back. There is no second source of truth and no drift.
- The zone and retention already exist in the schema, and the mode, clip capture, automatic
  management and detection switches are small extensions; all six become reachable without a shell.
- The header gets a legitimate destination after the first run, which is the missing half of the
  `Setup` defect class in the flow layer. N1, N3 and N5 can all be satisfied.
- The result is persistent and the apply transaction is the same one used by the wizard and the camera
  list, so a failed apply restores the previous generation and reports it.

### Negative / costs

- Schema version 4 needs a migration, fixtures, and compatibility for older UI and CLI readers. The
  migration must default to today's recording behaviour, including the fact that current motion
  retention becomes redundant once continuous mode keeps the same window.
- One apply re-applies the whole curated document. A time zone change can restart Frigate and leave a
  short recording gap, because the zone reaches the container through its environment. The owner pays
  that cost for a change that looks small.
- An owner can now choose `events` and lose continuous footage, or turn detection off and lose every
  alert. Turning detection back on restores alerts. The copy must say what stops before the apply, not
  after it, and it must not call a pruned recording reversible.
- A mode or retention change is a recording-loss action. Switching to `events` keeps alert and
  detection clips only, so continuous footage outside them is pruned; lowering the retention window
  prunes older recordings. The pruned footage does not come back. The surface must warn before the
  owner applies such a change and name what will be pruned, and the warning is part of the acceptance
  test.
- The page adds a route, templates, validation states, a browser-check case at four widths, and a flow
  document change. It is one more surface to keep aligned with the handlers.
- The navigation change touches OQ-32 and BIT-036. The header wiring is not part of this
  documentation slice.
- A single page with one apply combines values that are not otherwise related. The curated document is
  one object for this slice, so one invalid section blocks every other change, including a valid
  time-zone change, because the whole document is validated and applied together. Per-section apply
  stays rejected for this first slice: it would multiply the apply transactions, the recording gaps
  and the rollback paths, and it needs its own flow decision. If the coupling proves unacceptable,
  splitting the page is a later flow change.

### Follow-ups

- Accepted 2026-12-14, when the implementation landed. The flow change is recorded in the design
  changelog and the amended flow carries its version; amendment S1 and the configuration entry stay,
  and the rejection path is closed.
- Editorial note, recorded during integration on 2026-12-14: the time authority changed after this
  decision. [ADR 0046](./0046-appliance-zone-drives-camera-overlays.md) makes `identity.timezone` drive
  the system zone, the rendered Frigate `TZ` and the camera overlays. The earlier statement in
  [ADR 0035](./0035-appliance-as-time-authority.md) section 8 that the zone is display and
  camera-time only is superseded by ADR 0046. The plane's decision and its setting do not change;
  the page's hint now names the wider effect.
- Land schema version 4, its migration, fixtures and validation in
  [BIT-026](../plan/implementation-plan.md#bit-026-camera-detector-and-owner-configuration).
- Render the mode, clip capture, automatic management and detection switches into the managed Frigate
  fragments and the chrony, dnsmasq and reservation outputs, with a golden render for each mode and a
  Frigate config check before apply.
- Add the `/ui/configuration` route, its templates, the four-width browser cases, and the route
  manifest entry. The page follows the review checklist in
  [principles](../principles.md#ux-review-checklist) and the flow rules F1 to F8.
- Confirm the four open questions this decision depends on: [OQ-57](../open-questions.md#register) to
  [OQ-60](../open-questions.md#register) for the setting semantics, and
  [OQ-61](../open-questions.md#register) for the navigation placement shared with OQ-32 and BIT-036.
- Test the migration from version 3, a rejected value, a failed apply and rollback, a reload after an
  apply, a bookmark, and the no-JavaScript form. The detection-off case asserts that recording
  continues and that no event or alert is produced. The recording-loss warning is asserted before the
  apply for a lowered retention and for a switch to `events`.
- Link to the reset destination when
  [BIT-010](../plan/implementation-plan.md#bit-010-factory-reset-and-support-bundle-skeleton) lands it.
  Until then the page must not claim or offer reset; the link is deferred, not removed.

## Alternatives considered

- **Reuse the first-run wizard as the configuration surface.** Rejected: the wizard is transient,
  depends on a server-side session, is shaped for a first configuration, and is the destination N5
  requires a completed flow to leave. Its review commits a whole first run, and a repeat visit has no
  configured check. Relabeling it "Configuration" would rename the defect instead of fixing it.
- **Expose a raw Frigate configuration passthrough.** Rejected by
  [ADR 0016](./0016-bittern-owns-frigate-config.md): it moves Frigate's schema into the product,
  defeats validation, invites drift, and adds a second writer. The plane is the curated subset that
  ADR 0016 already permits.
- **Keep reset as the only reconfiguration route.** Rejected: configuration reset clears the camera
  inventory and replaces the configuration with a minimal default, so correcting a time zone costs the
  site setup and recording continuity. It is also not reversible in the sense the vision requires for
  a configuration change.
- **Edit `appliance.yaml` on disk.** Rejected: it needs a shell, bypasses validation, the renderer and
  the apply transaction, and is overwritten or rejected by the next apply. The owner the product is
  built for cannot use it, and it makes support depend on the file's location and syntax.
- **Add only per-camera settings and leave device settings to reset.** Rejected: the time zone,
  recording mode, clip capture, retention, automatic management and detection are device-wide, and the
  owner's first post-setup change is likely to be one of them. Per-camera settings do not answer them.
- **Do nothing and document the reset workaround.** Rejected: it keeps a destructive action as the
  normal path for a reversible change, which the vision's reversibility principle and the flow layer's
  N5 both reject, and it leaves the `Setup` defect without a replacement destination.

## References

- [Architecture](../architecture.md)
- [Flows](../design/flows.md)
- [Copy rules and glossary](../design/copy.md): the owner term "Configuration" and the verb "Apply".
- [Open questions](../open-questions.md)
- [Implementation plan: BIT-026](../plan/implementation-plan.md#bit-026-camera-detector-and-owner-configuration)
- [ADR-0006: declarative config and renderer](./0006-declarative-config-and-renderer.md)
- [ADR-0016: Bittern owns the control surface](./0016-bittern-owns-frigate-config.md)
- [ADR-0017: reset levels and decommissioning](./0017-reset-levels-and-decommissioning.md)
- [ADR-0019: UI stack and TLS](./0019-ui-stack.md)
- [ADR-0024: ONVIF discovery levels](./0024-onvif-discovery-levels.md)
- [ADR-0027: flow layer above patterns](./0027-flow-layer-above-patterns.md)
- [Frigate assessment](../research/frigate-assessment.md)
- Frigate 0.18.3 recording documentation:
  <https://github.com/blakeblackshear/frigate/blob/v0.18.3/docs/docs/configuration/record.md>
- Frigate 0.18.3 installation documentation, `TZ`:
  <https://docs.frigate.video/frigate/installation>
- Frigate recordings troubleshooting, detection disabled:
  <https://docs.frigate.video/troubleshooting/recordings>
- Frigate 0.18.3 UI configuration source:
  <https://github.com/blakeblackshear/frigate/blob/v0.18.3/frigate/config/ui.py>
