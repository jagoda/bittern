# ui

`ui/` contains `bittern-ui`, the browser interface for appliance management. It is server-rendered
Go `html/template` with HTMX for partial updates, and every page works without JavaScript
([ADR 0019](../docs/adr/0019-ui-stack.md)). It covers the first-run wizard, camera onboarding,
status and health, update controls, logs, support bundle download, and reset. It talks to `bitternd`
over a local API and never writes rendered system files itself; mutations go through the agent apply
transaction. Live video delivery is still open ([OQ-23](../docs/open-questions.md)); the Frigate UI
is not a product surface.

The product serves the UI over TLS on 443 with a self-signed certificate generated at first boot.
The wizard and console show its SHA-256 fingerprint; the browser warning is documented rather than
suppressed. A POC may run over HTTP with a written warning, but HTTP is not the product path.

## Implemented skeleton

The BIT-007 skeleton is implemented behind `bitternd --ui` on the loopback listener. Without
`--ui-mock` its applier persists the wizard's `appliance.yaml` changes and calls the BIT-011 apply
transaction. `--ui-mock` keeps the stub and writes nothing. The skeleton does not discover cameras.

| Path | Purpose |
| --- | --- |
| `/ui/wizard` | Welcome and the first-run path |
| `/ui/wizard/network` | Network check against sample setup data |
| `/ui/wizard/storage` | Storage check against sample setup data |
| `/ui/wizard/camera` | Camera name, IPv4 address, RTSP port, RTSP path, and credential key |
| `/ui/wizard/review` | Readable list of the configuration the apply step would receive |
| `/ui/wizard/done` | Completion page after a successful apply call |
| `/ui/status` | Read-only status on the BIT-006 contract |
| `/ui/status/fragment` | HTMX-only status refresh; the full page is the no-JavaScript fallback |
| `/ui/static/` | Embedded stylesheet and the pinned HTMX file |

`--ui-mock` selects the mock status provider, which makes every documented overall state
(`booting`, `ready`, `degraded`, `updating`, and `failed`) selectable from the status page. Without
that flag the status page uses the real BIT-006 builder. Setup network and storage checks remain
sample data in this skeleton. The apply boundary is an `Applier` interface: `AgentApplier` writes the
validated config and calls the apply transaction, `StubApplier` returns `apply is not implemented`,
and tests use a fake.

The pages provide labels for every input, fieldsets and legends for grouped fields, a skip link,
keyboard order from the document order, visible `:focus-visible` styles, and a palette checked
against WCAG 2.2 AA contrast. The rendered HTML is parsed in tests, which fail on an input without a
label.

## Vendored assets

HTMX is version 2.0.11, vendored as `static/htmx-2.0.11.min.js` with its license in
`static/htmx-2.0.11.LICENSE`. The SHA-256 of the script is
`d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717`. Bittern never loads it from the
network. Record the version and checksum in the app bundle manifest when that manifest exists.

`agent/scripts/sync-assets.sh` copies `templates/` and `static/` into the Go module before a build.
`make assets` runs the same step, and `make ui-test` runs the UI tests.

## Not in this skeleton

TLS on 443, certificate fingerprint display, and real network and storage probes are still missing.
First boot outside the UI owns identity, secrets and certificate generation. Authentication, CSRF
protection, and rate limiting at the browser boundary are also not wired yet. Camera discovery is
BIT-008.

Related: [UI skeleton note](../docs/notes/2026-11-14-ui-skeleton.md),
[status contract](../docs/status.md), [implementation plan](../docs/plan/implementation-plan.md),
[architecture](../docs/architecture.md), [ADR 0019](../docs/adr/0019-ui-stack.md).

## Boundaries

In scope:

- First-run and network setup, including confirmation of LAN and camera links
- Guided camera onboarding with discovery results and manual RTSP fallback
- Status, health, update progress, and update history
- Log viewing, redacted support bundle download, and reset flows with confirmation

Out of scope:

- Being the video wall: recordings and Frigate settings stay in Frigate's own UI, which is a support
  path, not a product surface; live view is [OQ-23](../docs/open-questions.md).
- Owning or editing Frigate `config.yml` in Git-managed mode
- Direct root operations; all mutations go through the agent API
