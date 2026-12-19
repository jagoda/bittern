# Migrations

Schema version 6 is current. The supported migration path is version 1 to version 2, then version 2
to version 3, then version 3 to version 4, then version 4 to version 5, then version 5 to version 6.
Version 1, version 2, version 3, version 4 and version 5 documents are migrated before validation,
and version 6 documents are left unchanged.

The migration contract, test requirements, and current layout are in
[validation.md](../validation.md#migration-contract). The pure Go implementation is
`agent/internal/config/migrate.go`, and `tests/checks/validate_config.py` mirrors it for the
reference validator.

## v1 to v2

| Version 1 | Version 2 |
| --- | --- |
| `schema_version: 1` | `schema_version: 2` |
| `storage.recording.device_role: recording` | `storage.recording.drives: [{device_role: recording}]` |
| `storage.recording.mount_point: ...` only | The mount point is kept and `drives` becomes `[]` |
| No `network.*.match` | No match is added; the logical name remains the kernel interface name |
| No `hardware` | No hardware block is added |

The migration is deterministic, performs no I/O, and does not mutate its input. It changes no camera,
update, or privacy field. Unknown keys are preserved so the version 2 schema can reject them at the
same path.

## v2 to v3

| Version 2 | Version 3 |
| --- | --- |
| `schema_version: 2` | `schema_version: 3` |
| No camera `profiles` key | No `profiles` key is added; the camera keeps the single configured path |
| Everything else | Preserved unchanged, including cameras, storage, updates, privacy, and any unknown keys so validation can reject them |

The migration is version only. A version 2 camera has no `profiles` object, so the version 3 document
has none either and the single-stream degradation from
[ADR 0037](../../docs/adr/0037-nvr-grid-per-pane-quality-and-full-screen.md) is the migrated state.
Profiles are collected at adoption through the ONVIF Media service, not by the migration.

The empty `drives` list is the explicit unconfigured media state and resolves
[OQ-24](../../docs/open-questions.md). It does not mean that a mount unit is rendered. Pool mount
units and the mergerfs service remain a BIT-011 follow-up.

## v3 to v4

| Version 3 | Version 4 |
| --- | --- |
| `schema_version: 3` | `schema_version: 4` |
| No `recording` block | `recording` with `mode: continuous`, `pre_capture_seconds: 5`, and `post_capture_seconds: 5` |
| No `camera_management` block | `camera_management` with `automatic: true` |
| No `detection` block | `detection` with `enabled: true` and `objects: [person]` |
| `identity.timezone` and `storage.recording.retention_days` | Preserved unchanged, including a non-default zone or retention |
| Everything else | Preserved unchanged, including cameras, updates, privacy, and any unknown keys so validation can reject them |

The migration adds only the schema defaults for the owner configuration plane. It does not reinterpret
retention, move the time zone, or invent a camera service. A version 3 document with a camera keeps
its camera and credentials reference exactly as written.

## v4 to v5

| Version 4 | Version 5 |
| --- | --- |
| `schema_version: 4` | `schema_version: 5` |
| No `kiosk` block | `kiosk` with `idle_timeout: 15m` |
| Everything else | Preserved unchanged, including cameras, recording, storage, updates, privacy, and any unknown keys so validation can reject them |

The migration adds the kiosk admin idle timeout default, `15m`, recorded in
[OQ-71](../../docs/open-questions.md#register). It does not change any owner value the version 4
document already set, and it performs no I/O.

## v5 to v6

| Version 5 | Version 6 |
| --- | --- |
| `schema_version: 5` | `schema_version: 6` |
| No `remote_access` block | `remote_access.wireguard.enabled: false`, `remote_access.ssh.enabled: false`, and `remote_access.ssh.authorized_keys: []` |
| Everything else | Preserved unchanged, including cameras, recording, storage, kiosk, updates, privacy, and any unknown keys so validation can reject them |

The migration adds the opt-in remote-access defaults only. It does not invent a tunnel peer,
address, key, or authorized key. Existing kiosk values and earlier owner fields are preserved. The
migration and schema version 6 landed on 2026-12-19; see
[ADR 0050](../../docs/adr/0050-wireguard-remote-access-and-tunnel-only-ssh.md) and
[the implementation note](../../docs/notes/2026-12-19-wireguard-remote-access-implementation.md).

## Layout

| Path | Purpose |
| --- | --- |
| `v1_to_v2/input/device-role.yaml` | Version 1 fixture with a recording device role |
| `v1_to_v2/input/mount-point.yaml` | Version 1 fixture with a mount point only |
| `v1_to_v2/expected/device-role.yaml` | Expected version 2 document with one drive selector |
| `v1_to_v2/expected/mount-point.yaml` | Expected version 2 document with an empty drive list |
| `v2_to_v3/input/camera.yaml` | Version 2 fixture with a camera and no credentials |
| `v2_to_v3/input/credentials.yaml` | Version 2 fixture with a camera that uses `credentials_ref` |
| `v2_to_v3/input/no-cameras.yaml` | Version 2 fixture with no cameras |
| `v2_to_v3/expected/*.yaml` | Exact expected version 3 documents, differing only in `schema_version` |
| `v3_to_v4/input/camera.yaml` | Version 3 fixture with a camera and non-default time zone and retention |
| `v3_to_v4/input/no-cameras.yaml` | Version 3 fixture with no cameras |
| `v3_to_v4/expected/*.yaml` | Exact expected version 4 documents with the owner blocks |
| `v4_to_v5/input/camera.yaml` | Version 4 fixture with a camera |
| `v4_to_v5/input/no-cameras.yaml` | Version 4 fixture with no cameras |
| `v4_to_v5/expected/*.yaml` | Exact expected version 5 documents with the kiosk policy |
| `../versions/v1/appliance.schema.json` | Frozen version 1 schema used to validate the inputs |
| `../versions/v2/appliance.schema.json` | Frozen version 2 schema used to validate the inputs |
| `../versions/v3/appliance.schema.json` | Frozen version 3 schema used to validate the inputs |
| `../versions/v4/appliance.schema.json` | Frozen version 4 schema used to validate the inputs |
| `../versions/v5/appliance.schema.json` | Frozen version 5 schema used to validate the migration inputs |
| `v5_to_v6/input/camera.yaml` | Version 5 fixture with a camera |
| `v5_to_v6/input/no-cameras.yaml` | Version 5 fixture with no cameras |
| `v5_to_v6/expected/*.yaml` | Exact expected version 6 documents with disabled remote access and empty authorized keys |

`agent/internal/config/migration_test.go` checks the golden pairs against the frozen schemas, the
current schema, the no-mutation rule, and the typed parse result. It also checks that a version 6
document is unchanged and that version 1, version 2, version 3, version 4 and version 5 documents
still load.
Run it with `make test`.

Related: [schema README](../README.md), [open questions](../../docs/open-questions.md),
[ADR 0018](../../docs/adr/0018-recording-capacity-pool.md),
[ADR 0037](../../docs/adr/0037-nvr-grid-per-pane-quality-and-full-screen.md),
[ADR 0050](../../docs/adr/0050-wireguard-remote-access-and-tunnel-only-ssh.md).
