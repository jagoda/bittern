# agent

`agent/` contains `bitternd`, the privileged management daemon, and `bittern`, the operator CLI. The
agent is the only component that writes system configuration. It validates `appliance.yaml` against
the schema, renders templates, applies changes atomically with health checks and rollback, discovers
and onboards cameras, produces support bundles, runs the application update transaction, and performs
reset operations. The CLI is a thin client over the same local API the UI uses.

## Boundaries

In scope:

- Schema validation, migrations, and the persisted camera inventory
- Rendering, validation, atomic apply, health checks, and rollback
- Camera discovery by unicast ONVIF/RTSP probing, adoption, and DHCP reservations
- Support bundle assembly with redaction
- Application bundle updates, backups, and reset operations

Out of scope:

- NVR video processing, recording, and analytics (Frigate)
- UI rendering and browser flows (ui)
- OS image construction and A/B slot management (image)
- Owning Frigate `config.yml` when the device is in Git-managed mode

Status: not implemented yet.

Related: [architecture](../docs/architecture.md), [ADR 0006 and ADR 0008](../docs/adr/README.md).
