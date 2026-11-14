# ui

`ui/` contains `bittern-ui`, the browser interface for appliance management. It covers the first-run
wizard, camera onboarding, status and health, update controls, logs, support bundle download, and
reset. It talks to `bitternd` over a local API and never writes system files itself. Live view and
recordings stay in Frigate's own UI, which Bittern links to rather than reimplementing.

## Boundaries

In scope:

- First-run and network setup, including confirmation of LAN and camera links
- Guided camera onboarding with discovery results and manual RTSP fallback
- Status, health, update progress, and update history
- Log viewing, redacted support bundle download, and reset flows with confirmation

Out of scope:

- Being the video wall: live view, recordings, and Frigate settings (Frigate UI)
- Owning or editing Frigate `config.yml` in Git-managed mode
- Direct root operations; all mutations go through the agent API

Status: not implemented yet.

Related: [architecture](../docs/architecture.md), [ADR 0002](../docs/adr/README.md).
