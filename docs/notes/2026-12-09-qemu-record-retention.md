# QEMU record retention and coverage assertions

- Date: 2026-12-09
- Status: implemented in `tests/qemu/run.py` and **unverified by execution**. This container has no
  QEMU, `/dev/kvm`, or guest image cache, so no scenario was run. `python3 -m py_compile` passes, the
  pure helpers were exercised directly, and the rendered block strings were checked against
  `tests/render/four-cameras/expected/frigate/config.yml`. The update-path half ships as the new
  `run.py update --camera` variant, which is equally unrun.
- Type: harness change note.
- Related: [harness README](../../tests/qemu/README.md#recording-retention-and-coverage),
  [ADR 0016](../adr/0016-bittern-owns-frigate-config.md),
  [Frigate assessment](../research/frigate-assessment.md),
  [recordings-first slice](2026-12-05-recordings-first-slice.md),
  [QEMU firstboot note](2026-11-14-qemu-firstboot.md),
  [QEMU update scenario note](2026-11-22-qemu-update-scenario.md).

## What was added

The post-apply assertions now read Frigate's `record` block back from three places, so a healthy
container and a working snapshot no longer stand in for proof that the engine keeps footage:

| Check | Helper | Source |
| --- | --- | --- |
| Rendered block | `assert_rendered_record_block` | `/var/lib/bittern/frigate/config.yml` on the guest, exact rendered text |
| Live block | `assert_frigate_record_retention` via `frigate_config` | `GET http://127.0.0.1:5000/api/config`, JSON parsed by the harness |
| Segment coverage | `assert_recording_coverage` via `recordings_coverage` | `GET http://127.0.0.1:5000/api/camera_1/recordings?after=&before=` |

`storage.recording.retention_days` is read from `/etc/bittern/appliance.yaml` in the guest with a
regex; the schema makes the line required, so a missing line fails instead of assuming 14. The live
check compares `record.enabled`, `record.continuous.days` and `record.motion.days`. The rendered
check compares `enabled`, `continuous.days`, `motion.days`, `alerts.retain.days` and
`detections.retain.days` with the exact rendered indentation.

The live check retries while `/api/config` answers without a usable `record` block (a restarted
container answers before Frigate has loaded its configuration) for up to 120 s, and fails at once on
a block whose values differ. A timeout fails with the last answer quoted.

Coverage replaces a fixed "3600 seconds in one hour" claim, which a QEMU run can never satisfy. The
window is the current engine process's uptime, starting no earlier than the apply, trimmed 15 s at
each edge, with a 120 s minimum and a 90 percent threshold. It catches event-only recording, which
every other post-apply assertion passes: the container is healthy, the snapshot works because it
comes from the detect stream, and the status document is ready, while no segment is written because
the synthetic camera has no tracked object.

Skips are recorded, not swallowed. `summary.json` carries a `skips` list and the transcript prints
`qemu-harness: skip: ...`. A skip is used only when the harness cannot judge the check at all, which
today is one case: a coverage window shorter than 120 s after a 180 s wait.

Four module-level functions hold the logic with no VM in the way: `record_block_mismatch`,
`recording_window_seconds`, `coverage_window` and `parse_docker_time`. All four are pure and take
plain values. `tests/qemu` has no harness self-test and adding one would mean new Makefile machinery,
so they are exercised only by the scenario and were checked once by hand against the seven golden
renders and hand-built segment rows. If the harness ever grows a self test, these four are the first
candidates.

The check costs time. In `firstboot` the Docker restart immediately precedes the assertions, so the
coverage window has to grow from a few seconds to 120 s, which adds about a minute and a half to the
`assertions` phase. `adoption` pays less because it does not reboot after the apply.

## The update-scenario gap, closed by a variant

The default update scenario configures no camera, and a zero-camera configuration renders no Frigate
config, compose file or unit (`agent/internal/render/frigate.go`, covered by
`TestFrigateNoCamerasProducesNoOutput`). So after an update there is no rendered `record` block and
no container to query. `update_generation_2` asserts that premise and records the gap as a skip, and
the default scenario and its 80 s runtime are unchanged.

`run.py update --camera` (`make qemu-update-camera`) closes the gap without touching that baseline.
It inserts one phase after the baseline agent: `read_setup_token` reads the token first boot already
wrote, `wait_for_tcp` waits for the TLS UI, and `drive_wizard(second_camera=False)` configures one
fixture camera through the same wizard `firstboot` uses, so no step writes `appliance.yaml` by hand.
The camera apply moves the config, so `record_appliance_config` re-records the digest anchor that
`assert_update_state` compares against; the update transaction must never move it again.

With a camera configured, the first install renders the Frigate files and starts the engine, and the
scenario asserts both the rendered block and `GET /api/config` after the first install and again
after generation 2 stops and restarts Frigate with the candidate renderer. That is item 4 after an
apply and after an update on the same device. The variant also reaches the Frigate database backup
and restore, the image step, and the Frigate health probe inside the update transaction, which the
default scenario declares out of scope.

Cost: the pinned image is pulled, Frigate starts in the camera apply, and it restarts in the stop,
image, apply and start steps of generations 1 and 2 and of the generation 3 rollback. Expect roughly
6 to 8 minutes on KVM. The variant is opt-in for that reason.

## Separate bug fixed

`FirstbootScenario.assert_applied` hardcoded `camera_count != 2`, and `AdoptionScenario` reuses it
while adding one camera, so `make qemu-adoption` would have failed at its `assertions` phase since
`68c6354` added the live-grid check on 2026-11-26. The last recorded adoption run predates that
commit, which is why it was not noticed. Fixed in its own commit: the expected count is now a
scenario attribute, 2 in `FirstbootScenario` and 1 in `AdoptionScenario`, and the failure message
names the expected count.

## Unverified and next step

Nothing in this change has run against a real guest. The risks that need the first execution:

- Frigate's `/api/config` may not expose the `record` block exactly as the renderer writes it. The
  failure message names the field, the live value and the expected value, so a first run tells us
  whether the assertion or the renderer is wrong.
- The recordings endpoint may return an empty list for a window that starts before the first
  segment. The window starts 15 s after the engine start, which should exclude that edge; a first
  run shows the real numbers in `recording-coverage.txt`.
- The 90 percent threshold and the 15 s edges are chosen from the segment length and the keyframe
  interval, not from a measured run.
- The camera variant has never run. Its new phase depends on the update scenario reaching the wizard
  with the setup token still pending and `bitternd` already listening on 443 after `agent-baseline`.
  `read_setup_token` and `wait_for_tcp` fail loudly if either is not true.
- With a camera configured, the generation 3 health rollback now stops and restarts Frigate, and its
  health gate includes the Frigate probe. If that changes which step fails, the phase names it.

Next concrete step: run `make qemu-firstboot` on a KVM host, then `make qemu-adoption` (the
`assertions` phase carries the new checks), then `make qemu-update` (to see the recorded skip), then
`make qemu-update-camera` (to see the rendered and live block after the install and after the
update). Record the observed coverage numbers and the variant's wall time in this note. If the live
`record` block differs from the rendered one, decide whether the renderer or the assertion is wrong
before changing the threshold.
