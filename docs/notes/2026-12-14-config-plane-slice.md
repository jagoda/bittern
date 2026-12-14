# Owner configuration plane: ADR 0045, flow amendment S1, and the BIT-026 split

- Date: 2026-12-14
- Status: landed and closed on 2026-12-14. Schema version 4, the renderer, the
  `/ui/configuration` surface and the design documents are in the tree.
- Type: `PLAN` and `UX`.
- Scope: one ADR, the flow document, the open-question register, the implementation plan, the
  design system documents, the configuration words in [the vision](../vision.md) and
  [architecture](../architecture.md), and the configuration surface itself.
- Related: [ADR 0016](../adr/0016-bittern-owns-frigate-config.md),
  [ADR 0017](../adr/0017-reset-levels-and-decommissioning.md),
  [ADR 0027](../adr/0027-flow-layer-above-patterns.md),
  [Frigate 0.18.3 pin](2026-11-26-frigate-0.18.3-pin.md),
  [Frigate assessment](../research/frigate-assessment.md).

## The decision

[ADR 0045](../adr/0045-owner-configuration-plane.md) defines one curated configuration
destination at `/ui/configuration` that destroys no configuration, separate from the first-run
wizard and from reset. The first slice covers the time zone, the recording mode, pre-capture and
post-capture seconds, retention, automatic camera management, and detection and events. The plane
writes only through the agent and the existing render, validate, apply and rollback transaction, so
the one-writer rule in ADR 0016 still holds.

ADR 0017 is complemented, not contradicted. The plane is not a reset level and keeps the cameras,
identity and secrets, but lowering retention or switching to `events` is a recording-loss action,
so the surface warns before the apply. Reset stays the route for identity, network, storage and
camera-inventory destruction, decommissioning, and administrator password recovery.

## What landed

| Commit | Change |
| --- | --- |
| 9dc8ea8 | Schema version 4 and the v3 to v4 migration. |
| 0d40b45 | Renderer, reservation gating and the camera-preserve fix. |
| a4f4bf1 | Footage and reset-link corrections in the ADR, flow, plan and this note. |
| c0669f1 | ADR 0045 accepted; flow amendment S1 binding; design changelog v0.29. |
| 8955376 | `/ui/configuration` destination, nav rule N6 and browser route. |
| 409c3ea | Design README and test README version alignment. |
| a3cfb13, 54ada4b | Detection note demoted from warning to hint, then folded into the hint. |

The Frigate facts were checked on 2026-12-14 against the pinned 0.18.3 documentation and source:
there is no recording-mode key, clip length is pre- and post-capture seconds, there is no top-level
timezone key, and detection off stops alerts and detections while recording continues.

## What remains

- The reset link waits on
  [BIT-010](../plan/implementation-plan.md#bit-010-factory-reset-and-support-bundle-skeleton); no
  reset destination exists yet and the page must not claim or offer reset until it ships.
- OQ-53 to OQ-57 remain open. The OQ-53 to OQ-56 defaults ship provisionally in schema version 4,
  so a different answer needs a later schema version with a migration. OQ-57's provisional default
  ships as the `Configuration` nav entry, while its final placement still overlaps OQ-32 and
  BIT-036.
- Nothing is pushed to origin.

The next concrete step is the BIT-026 acceptance test: one apply at `/ui/configuration` that changes
the time zone and the recording mode, returns to the destination with the applied generation
visible after a reload, and leaves the camera inventory, identity and secrets untouched. The
recording-loss warning and the footage it names come before the apply.

## Findings loop

The slice review found that [tokens](../design/tokens.md), [patterns](../design/patterns.md) and
[components](../design/components.md) still described the v0.3 flow layer as proposed, although the
v0.6 acceptance made it binding and v0.29 amends it. The three status lines are corrected in this
pass to match [the design README](../design/README.md).
