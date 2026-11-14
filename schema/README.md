# schema

`schema/` owns the JSON Schema for `appliance.yaml`, the device configuration file. It defines the
version field, the shape of every section, allowed values, and the compatibility contract between the
UI, the CLI, the renderer, and any fleet bundle. Schema versions and migrations live here, together
with examples that are used by tests and documentation.

## Boundaries

In scope:

- JSON Schema documents for each supported schema version
- Migration definitions between adjacent versions
- Annotated examples, including a minimal first-boot config and a four-camera config
- Validation rules that are expressible in the schema rather than in the renderer

Out of scope:

- Rendering templates or applying configuration (agent)
- Product default values (defaults)
- Secret values, which live in `/etc/bittern/secrets.yaml` and are referenced, not embedded
- Runtime state such as leases, generations, and health history

Status: not implemented yet.

Related: [architecture](../docs/architecture.md), [ADR 0006](../docs/adr/README.md).
