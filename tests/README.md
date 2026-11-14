# tests

`tests/` is the home of the test strategy and its harnesses. It covers golden renders for every
template, a QEMU two-NIC boot harness, virtual cameras for onboarding and recording, update and
power-cut tests, hardware-in-the-loop soak tests, and the release gates that must pass before an
image or bundle is published. The release-gate details are defined in ADR 0012.

## Boundaries

In scope:

- Schema fixtures and expected outcomes for `appliance.yaml`, with a reference validator
- Fixtures and expected output for golden configuration renders
- QEMU images and scripts for a two-NIC appliance boot
- Virtual ONVIF/RTSP cameras and network isolation assertions
- Update, rollback, power-cut, and hardware-in-the-loop soak tests
- Release gates: Frigate advisories, CVE and SBOM checks, signatures, reproducibility

Out of scope:

- Frigate's own upstream test suite, which stays upstream
- Application code under test, which lives in the component directories
- Performance benchmarking of Frigate beyond the modest appliance targets
- Production monitoring and telemetry collection

Status: local checks and schema version 1 fixtures exist. The renderer, QEMU harness, virtual
cameras, update tests, and hardware tests are not implemented yet.

Schema inputs and expected outcomes are in [tests/schema/cases.json](schema/cases.json), and the
reference validator is [tests/checks/validate_config.py](checks/validate_config.py). Its contract is
in [schema/validation.md](../schema/validation.md).

Related: [architecture](../docs/architecture.md), [ADR 0012](../docs/adr/README.md).
