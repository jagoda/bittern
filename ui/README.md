# ui

`ui/` contains `bittern-ui`, the browser interface for appliance management. It is server-rendered
Go `html/template` with HTMX for partial updates, and every page works without JavaScript
([ADR 0019](../docs/adr/0019-ui-stack.md)). It covers the first-run wizard, camera onboarding,
status and health, update controls, logs, support bundle download, and reset. It talks to `bitternd`
over a local API and never writes system files itself. Live video delivery is still open
([OQ-23](../docs/open-questions.md)); the Frigate UI is not a product surface.

The product serves the UI over TLS on 443 with a self-signed certificate generated at first boot.
The wizard and console show its SHA-256 fingerprint; the browser warning is documented rather than
suppressed. A POC may run over HTTP with a written warning, but HTTP is not the product path.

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

Status: not implemented yet.

Related: [architecture](../docs/architecture.md), [ADR 0019](../docs/adr/0019-ui-stack.md).
