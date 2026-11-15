# ui

`ui/` contains `bittern-ui`, the browser interface for appliance management. It is server-rendered
Go `html/template` with HTMX for partial updates, and every page works without JavaScript
([ADR 0019](../docs/adr/0019-ui-stack.md)). It covers the first-run wizard, camera onboarding,
status and health, update controls, logs, support bundle download, and reset. It talks to `bitternd`
over a local API and never writes rendered system files itself; mutations go through the agent apply
transaction. Live video delivery is still open ([OQ-23](../docs/open-questions.md)) and is scoped in
[the media surfaces note](../docs/notes/2026-11-14-media-surfaces.md); the Frigate UI is not a
product surface.

The product serves the UI over TLS on `0.0.0.0:443` with a self-signed certificate generated at
first boot. The wizard and every page show its SHA-256 fingerprint; the browser warning is explained
rather than suppressed. `--ui-insecure-http` is a loopback-only development mode and is not part of
the product service. The status API stays on its separate loopback listener.

## Implemented flow

The UI is served behind `bitternd --ui`. Without `--ui-mock` its applier persists the wizard's
`appliance.yaml` changes and calls the BIT-011 apply transaction. `--ui-mock` keeps the stub and
writes nothing. The skeleton does not discover cameras.

First boot writes the authoritative one-time setup token to `/etc/bittern/secrets.yaml` and a mode
0600 convenience copy to `/var/lib/bittern/setup-token`. It prints instructions only. Read the token
on the appliance terminal or over SSH with `sudo bittern setup-token`. The first visit to `/ui/`
redirects to `/ui/setup`, which requires that token and asks the owner to set the administrator
password. The password is stored as a salted PBKDF2-HMAC-SHA256 hash with 600,000 iterations in
`/var/lib/bittern/auth.json`; both token copies are removed and the token cannot be reused. Later
visits use `/ui/login`. The current console read is temporary; BIT-019 adds a QR exchange so the
token does not have to be copied between devices, and the setup page will accept the fragment token
once.

Sessions are server-side, expire after 12 hours, and use a `Secure`, `HttpOnly`,
`SameSite=Strict` cookie scoped to `/ui`. Every mutating form carries a per-session CSRF token. Login
and setup attempts are limited per remote address and globally, with a short lockout. The login
page returns the same message for an unknown user and a wrong password. Every flow works without
JavaScript.

| Path | Purpose |
| --- | --- |
| `/ui/setup` | One-time token and administrator password, first visit only |
| `/ui/login` | Administrator sign-in after setup |
| `/ui/logout` | Ends the server-side session |
| `/ui/wizard` | Welcome and the first-run path |
| `/ui/wizard/network` | Network check against the live status document |
| `/ui/wizard/storage` | Storage check against the live status document |
| `/ui/wizard/camera` | Camera name, IPv4 address, RTSP port, RTSP path, and optional credential key |
| `/ui/wizard/review` | Readable list of the configuration the apply step would receive |
| `/ui/wizard/done` | Completion page after a successful apply call |
| `/ui/status` | Read-only status on the BIT-006 contract |
| `/ui/status/fragment` | HTMX-only status refresh; the full page is the no-JavaScript fallback |
| `/ui/static/` | Embedded stylesheet and the pinned HTMX file |

`--ui-mock` selects the mock status provider, which makes every documented overall state
(`booting`, `ready`, `degraded`, `updating`, and `failed`) selectable from the status page. Without
that flag the status page uses the real BIT-006 builder, and the setup network and storage checks
read the same builder through `ui.AgentChecks`. `--ui-mock` keeps the sample `ui.MockChecks` data.
The apply boundary is an `Applier` interface: `AgentApplier` writes the validated config and calls
the apply transaction, `StubApplier` returns `apply is not implemented`, and tests use a fake.

A camera without a credential key is no-auth. `AgentApplier` generates `cameras.<id>.rtsp_url`, derives
the URL from the camera address, port and path, and writes it to `secrets.yaml` atomically at mode 0600
before writing `appliance.yaml`. Existing secrets are never overwritten. A camera that names a key
which is missing fails before the config is written; credential entry for authenticated cameras is
still missing.

The TLS certificate is loaded from `/etc/bittern/tls/server.crt` and the private key from
`tls.private_key_pem` in `/etc/bittern/secrets.yaml`. A missing certificate or key stops the daemon
instead of falling back to HTTP. The `--ui-certificate`, `--ui-secrets`, and `--ui-auth-state` flags
override the paths for tests. Security headers are a self-only CSP, `nosniff`,
`X-Frame-Options: DENY`, `frame-ancestors 'none'`, and `Referrer-Policy: no-referrer`. HSTS is not
set because the certificate is self-signed.

The pages provide labels for every input, fieldsets and legends for grouped fields, a skip link,
keyboard order from the document order, visible `:focus-visible` styles, and a palette checked
against WCAG 2.2 AA contrast. The rendered HTML is parsed in tests, which fail on an input without a
label.

## Responsive and mobile requirement

Every web interface is responsive and mobile friendly. The same templates serve phones, desktops,
and the future kiosk view; there is no separate mobile UI. The base layout keeps the viewport
declaration, uses fluid widths, keeps tables readable at narrow widths, keeps forms usable without
zoom, and gives controls touch-friendly targets.

Every UI change is checked at phone width, around 360 to 390 CSS pixels, and at desktop width, at
least 1280 CSS pixels, before merge. The setup token QR and short code, login, wizard, status,
updates, logs, support, reset, camera, and error screens all count. A setup or control flow that
requires copying a secret between devices is a defect unless no reasonable alternative exists; the
setup token QR exchange in
[BIT-019](../docs/plan/implementation-plan.md#bit-019-setup-token-qr-exchange) is the model; the QR
and fragment design is in
[the setup token QR note](../docs/notes/2026-11-15-setup-token-qr.md). The screen-by-screen acceptance
and screenshot requirement are in
[BIT-020](../docs/plan/implementation-plan.md#bit-020-responsive-and-mobile-friendly-web-ui).

## Vendored assets

HTMX is version 2.0.11, vendored as `static/htmx-2.0.11.min.js` with its license in
`static/htmx-2.0.11.LICENSE`. The SHA-256 of the script is
`d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717`. Bittern never loads it from the
network. Record the version and checksum in the app bundle manifest when that manifest exists.

`agent/scripts/sync-assets.sh` copies `templates/` and `static/` into the Go module before a build.
`make assets` runs the same step, and `make ui-test` runs the UI tests.

## Still missing

Real network and storage checks are wired to the status builder. Camera discovery is BIT-008.
Camera capability controls (PTZ and presets, profile selection, event source status, and
unsupported-capability messages) are scoped in
[BIT-027](../docs/plan/implementation-plan.md#bit-027-robust-onvif-profiles-ptz-and-field-interoperability).
Certificate rotation outside an identity reset, password recovery beyond a console reset, and a
support bundle are not part of this change.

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
