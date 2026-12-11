# 0045. Apply verifies the running engine and reconciles live drift

*An apply compares the live files and the running Frigate record block with the render, not only the
committed generation manifest.*

- Status: Proposed
- Date: 2026-12-09
- Deciders: project owner
- Related: [ADR-0006](./0006-declarative-config-and-renderer.md),
  [ADR-0008](./0008-updates-rollback-and-reset.md),
  [ADR-0016](./0016-bittern-owns-frigate-config.md), [architecture](../architecture.md),
  [Frigate assessment](../research/frigate-assessment.md),
  [apply live verification note](../notes/2026-12-09-apply-live-config-verification.md)

## Context

Bittern owns Frigate's `config.yml` ([ADR 0016](./0016-bittern-owns-frigate-config.md)) and replaces
it atomically. The rendered file is a single-file bind mount into the container at
`/config/config.yml`. An atomic rename on the host replaces the inode, while the running container
keeps the inode it mounted at start. `docker compose up -d` recreates a container when the service
configuration or image changes, not when the content of a bind-mounted file changes, so it does not
re-resolve the mount. Only a service restart, which runs `docker compose down` and `up`, recreates
the container.

Before this decision the apply plan compared the new render with the committed generation manifest.
If the manifest matched, a re-apply wrote nothing and started or restarted nothing. The health gate
checked `/api/version` only. A live appliance could therefore report continuous retention from
`appliance.yaml` while the running engine still used an event-only record block, and no re-apply
could repair it. The no-op test locked that behaviour in.

`GET /api/config` returns the resolved engine configuration, including `record.enabled`,
`record.continuous.days` and `record.motion.days`, on the unauthenticated internal listener. The
pinned 0.18.3 facts and the Compose behaviour are dated in
[the Frigate assessment](../research/frigate-assessment.md#live-config-verification-verified-2026-12-09).

## Decision

Apply reconciles live state, not only the generation manifest.

- Before planning, apply compares every generated file with the live file at its target path. A
  missing file, a different content hash, or different permission bits is drift. A drifted target
  is written and its owning unit is restarted even when the committed generation manifest already
  records the desired hash.
- When the Frigate config file on disk matches the render but the engine may still be stale, apply
  asks the running engine for its record block. A difference in `record.enabled`,
  `record.continuous.days` or `record.motion.days` marks `bittern-frigate.service` for restart. An
  engine that is not reachable is not evidence of drift and does not turn a converged apply into a
  restart.
- A transaction that changes or restarts the recording service verifies the running record block
  after the restart. The probe reads `GET /api/config`, retries within a bounded window, and
  compares the three fields with the values parsed from the generated `config.yml`. A slow start is
  waited for; a connection refusal is reported as an unreachable API, never as a configuration
  difference.
- A record block that still differs after the bounded window fails the transaction with the
  mismatched field, the live value and the expected value. The failure is the health step
  `health:frigate-recording`, it reaches the operation record, and the transaction rolls back.
- The verified Frigate surface is the record block only. Other generated Frigate settings keep the
  liveness gate and the file comparison until [OQ-53](../open-questions.md#register) decides whether
  to compare the whole resolved config.
- A converged appliance stays a no-op: matching live files and a matching engine record write
  nothing, start nothing and restart nothing.

## Consequences

### Positive

- A stale engine cannot be reported as a successful apply.
- A re-apply repairs a hand-edited live file or a stale container without a factory reset or a
  shell.
- The failure names the exact field and both values, so support does not have to infer why
  retention differs.
- The file comparison covers every generated target, not only Frigate.

### Negative / costs

- Every apply reads the live files before planning. That is a small cost on a handful of generated
  files, and it makes apply depend on live-readable paths that were previously write-only.
- A pre-plan engine query adds one bounded loopback request when the Frigate config is otherwise
  unchanged.
- The record probe is a curated check. A change to another Frigate section can still be stale in
  the running engine while the record block passes. OQ-53 records the wider question.
- A persistent mismatch can fail a transaction whose files were already correct, and the rollback
  may also fail verification if the engine cannot load the previous file either. That is reported
  rather than hidden.

### Follow-ups

- Add the QEMU assertion: change only a record retention value, assert the container was recreated
  and `/api/config` matches the render, then re-apply with no change and assert no restart. The
  apply library tests cover the plan and the probe; the QEMU level is not yet exercised.
- Surface the `recording-config` operation failure kind in the apply result page. The current page
  shows the detail under technical details and the generic result copy.
- Decide OQ-53: whether to compare the whole resolved Frigate config, a digest of the container
  file, or keep the curated record block.
- Consider the same record verification in the update transaction's own health gate. It still uses
  the liveness probe only.

## Alternatives considered

- **Compare the manifest only and document the restart requirement.** Rejected: the field report is
  exactly a manifest match with a stale engine, and a manual restart is not an acceptable repair
  path.
- **Always restart the recording service on every apply.** Rejected: it breaks the no-op guarantee,
  interrupts recordings for unchanged configuration, and hides whether the live state actually
  matched.
- **Compare a digest of the container's `/config/config.yml` with the host file.** Not chosen as
  the primary check. It proves the file the container sees, but it does not prove the engine loaded
  those values, and it needs a `docker exec` or a container path read. `/api/config` reports the
  loaded values directly. The digest remains a possible fallback if the API stops exposing them.
- **Compare the whole `/api/config` document with the generated file.** Not chosen for this change.
  The API returns a resolved config with defaults and masks, not the generated file, so a whole
  document comparison needs normalization and a much larger contract. OQ-53 owns that decision.
- **Do nothing and rely on status.** Rejected: status showed the intended retention while the engine
  recorded event-only segments, so the page was confidently wrong.

## References

- [Frigate assessment, live config verification](../research/frigate-assessment.md#live-config-verification-verified-2026-12-09)
- Frigate 0.18.3 API: <https://github.com/blakeblackshear/frigate/blob/v0.18.3/frigate/api/app.py>
- Frigate 0.18.3 record config:
  <https://github.com/blakeblackshear/frigate/blob/v0.18.3/frigate/config/camera/record.py>
- Docker Compose `up`: <https://docs.docker.com/compose/reference/up/>
- Docker bind mounts: <https://docs.docker.com/engine/storage/bind-mounts/>
- [Apply live verification note](../notes/2026-12-09-apply-live-config-verification.md)
