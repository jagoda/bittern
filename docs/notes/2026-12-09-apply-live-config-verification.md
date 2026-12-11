# Apply live config verification

2026-12-09. Handoff for the change that makes apply notice a running Frigate engine whose record block
differs from `appliance.yaml`.

## What changed

- `agent/internal/apply` compares every generated file with the live file before it builds the plan.
  A missing file, a different SHA-256, or different permission bits is drift. A drifted target is
  written and its unit restarted even when the committed generation manifest already records the
  desired hash.
- When the Frigate config file on disk matches the render, apply asks the running engine for
  `GET /api/config`. A difference in `record.enabled`, `record.continuous.days` or
  `record.motion.days` marks `bittern-frigate.service` for restart. An unreachable engine is not
  evidence of drift and does not turn a no-op apply into a restart.
- A transaction that changes or restarts the recording service adds a `frigate-recording` health
  probe after the existing `frigate-api` liveness probe. It reads `GET /api/config`, retries within
  two minutes, and compares the three values with the record block parsed from the generated
  `config.yml`. A connection refusal is reported as an unreachable API, not as a config difference.
- A persistent difference fails the transaction with the field, the live value and the expected
  value, and rolls back. For example:

  ```
  health check frigate-recording failed: the running Frigate record block does not match the generated configuration: record.continuous.days: the running Frigate reports 0, the generated configuration expects 14. The container did not load the generated config.yml; rerun the apply and, if it repeats, check "docker inspect frigate" for the /config/config.yml mount.
  ```
- A converged appliance still writes nothing, starts nothing and restarts nothing. The old no-op
  test now runs as `TestApplyConvergedGenerationWritesNothing` and a recording variant,
  `TestApplyConvergedRecordingApplianceWritesNothing`.

## Contracts for other workers

The operation record already carries the failure text. This change adds a stable failure kind for
the UI:

| Field | Value |
| --- | --- |
| `Operation.FailureKind` | `recording-config` |
| `Operation.Failure` | The exact health-gate sentence above, including the field, live value and expected value |
| `Operation.FailingStep` | `health:frigate-recording` |
| `Operation.FailingStepLabel` | `Checking the running recording settings` |
| `Operation.Result.Health[]` | The final health outcomes, including a `frigate-recording` entry. After a successful rollback that entry can read `passed`, because the rollback probe replaced the forward probe result; use `Operation.Failure` for the mismatch detail |

`agent/internal/ui/operation.go` sets the kind when the failing step is
`health:frigate-recording`. The operation schema version is unchanged because the record uses
existing string fields. The result page currently shows the sentence under technical details and the
generic "new configuration was not applied" primary copy; the primary-copy treatment is the UI
worker's change.

The row is deliberately inside existing fields, so a UI build that does not know the kind still
renders the failure as a technical detail instead of losing it.

## Evidence

- Frigate 0.18.3 `/api/config` returns the resolved config, including the record block. The internal
  loopback listener treats the request as an unauthenticated admin request, so no credential is
  needed on `127.0.0.1:5000`. The record fields are `enabled` (bool), `continuous.days` and
  `motion.days` (floats). Sources and access dates are in
  [the Frigate assessment](../research/frigate-assessment.md#live-config-verification-verified-2026-12-09).
- Docker Compose recreates a container for a service configuration or image change, not for a change
  to the content of a bind-mounted file. A file bind mount keeps the mounted inode, so an atomic
  rename leaves the running container on the old file. This is also why the rendered unit uses
  `docker compose down` and `up` on restart.
- `/api/config` was used rather than a digest of the container's `/config/config.yml`. The API
  reports the values the engine loaded, while a file digest only proves what the container can see.
  The digest remains a fallback if the API stops exposing the values.

## Tests

- `go build ./...` and `go test ./...` pass in `agent/` (2026-12-09).
- New apply tests: converged recording appliance is a no-op; a drifted live file is rewritten and its
  unit restarted (content, mode and missing); a stale running record is repaired by a restart with no
  file write; a record that stays stale fails at `health:frigate-recording` with the field values and
  rolls back; a changed record that never reaches the engine fails and rolls back; a render change
  only inside `record.continuous.days` writes only `frigate/config.yml` and restarts only
  `bittern-frigate.service`.
- New system tests: `/api/config` match and mismatch, retry until the engine loads, connection
  refusal reported as unreachable rather than a config mismatch, an empty record block treated as a
  mismatch, and `ReadLiveFile` content, mode and missing-file behavior.
- New UI test: the operation record carries `FailureKind` `recording-config`, the exact failure
  sentence and the `frigate-recording` health entry. The forward failure text stays in
  `Operation.Failure`; `Operation.Result.Health` reports the final probe outcome after a rollback.

## What remains

- The QEMU assertion is handled by the QEMU harness change and is not run here: a
  `storage.recording.retention_days` change, a container recreation, a `/api/config` match, and a
  second no-op apply. See the added bullet in
  [BIT-011](../plan/implementation-plan.md#bit-011-apply-pipeline-and-first-boot-provisioning).
- The UI primary-copy treatment for `recording-config` is handled by the UI worker; the data
  contract above is ready for it.
- The update transaction's own health gate still checks liveness only. Extending it is a follow-up,
  not part of this change.
- [OQ-53](../open-questions.md#register) records whether the verified surface should grow beyond the
  record block. The record block is the provisional scope of
  [ADR 0045](../adr/0045-apply-verifies-live-engine-config.md).
