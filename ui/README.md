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
writes nothing. The camera step discovers cameras on `cam0` with layered, best-effort evidence:
the dnsmasq lease and ARP table, ONVIF WS-Discovery, an unauthenticated ONVIF device-information
attempt, and an RTSP `OPTIONS` probe. ONVIF is an optimization, not a requirement. Discovery is
read-only and bounded; every layer result is shown, and a camera that does not appear can always be
entered by address with its credentials.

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

## Routes

`agent/internal/ui/routes.go` is the route inventory. The mux, the route tests, and the later
BIT-020 browser check read this table. A handler that is not in the table fails the guard test.

| Method | Path | Template | Auth | BIT-020 | Purpose |
| --- | --- | --- | --- | --- | --- |
| GET | `/ui` | - | Yes | No | Redirect to `/ui/` |
| GET | `/ui/{$}` | - | Yes | No | Redirect to the wizard |
| GET | `/ui/login` | `login` | No | Yes | Administrator sign-in after setup |
| POST | `/ui/login` | `login` | No | No | Sign in, or show the sign-in error |
| GET | `/ui/setup` | `setup` | No | Yes | One-time token and administrator password, first visit only |
| POST | `/ui/setup` | `setup` | No | No | Complete setup, or show the setup error |
| POST | `/ui/logout` | - | Yes | No | Ends the server-side session |
| GET | `/ui/wizard` | `welcome` | Yes | Yes | Welcome and the first-run path |
| GET | `/ui/wizard/network` | `network` | Yes | Yes | Network check against the live status document |
| POST | `/ui/wizard/network` | - | Yes | No | Continue to storage |
| GET | `/ui/wizard/storage` | `storage` | Yes | Yes | Storage check against the live status document |
| POST | `/ui/wizard/storage` | - | Yes | No | Continue to the camera step |
| GET | `/ui/wizard/camera` | `camera` | Yes | Yes | Discovered cameras on `cam0`, manual IPv4 fallback, camera name, RTSP details, username and password |
| POST | `/ui/wizard/camera/continue` | - | Yes | No | Continue to the camera step |
| POST | `/ui/wizard/camera/discover` | - | Yes | No | Runs discovery again after the rate-limit interval |
| POST | `/ui/wizard/camera` | `camera` | Yes | No | Validate the camera, then review or show the form error |
| GET | `/ui/wizard/review` | `review` | Yes | Yes | Readable list of the configuration the apply step would receive |
| POST | `/ui/wizard/apply` | `review` | Yes | No | Apply, then done or show the apply error |
| GET | `/ui/wizard/done` | `done` | Yes | Yes | Completion page after a successful apply call |
| POST | `/ui/wizard/cancel` | - | Yes | No | Clear the wizard session and return to welcome |
| GET | `/ui/cameras` | `cameras` | Yes | Yes | Managed camera list from the status contract with edit, test snapshot, and remove |
| GET | `/ui/cameras/{id}/edit` | `camera` | Yes | Yes | Camera edit form; the change goes through the same apply transaction |
| POST | `/ui/cameras/{id}/edit` | `camera` | Yes | No | Apply the camera change, or show the form error |
| POST | `/ui/cameras/{id}/discover` | - | Yes | No | Runs discovery again for the camera edit form |
| POST | `/ui/cameras/{id}/snapshot` | - | Yes | No | Explicit snapshot test; records health without calling the camera on every render |
| GET | `/ui/cameras/{id}/remove` | `camera-remove` | Yes | Yes | Confirmation, apply without the camera, and secret deletion |
| POST | `/ui/cameras/{id}/remove` | `camera-remove` | Yes | No | Remove the camera, or show the apply error |
| GET | `/ui/status` | `status` | Yes | Yes | Read-only status on the BIT-006 contract |
| GET | `/ui/status/fragment` | `status-panel` | Yes | No | HTMX-only status refresh; the full page is the no-JavaScript fallback |
| GET | `/ui/static/` | - | No | No | Embedded stylesheet and the pinned HTMX file |
| * | `/ui/` | `error` | Yes | Yes | 404 fallback for anything else under `/ui/` |

`--ui-mock` selects the mock status provider, which makes every documented overall state
(`booting`, `ready`, `degraded`, `updating`, and `failed`) selectable from the status page. Without
that flag the status page uses the real BIT-006 builder, and the setup network and storage checks
read the same builder through `ui.AgentChecks`. `--ui-mock` keeps the sample `ui.MockChecks` data.
The apply boundary is an `Applier` interface: `AgentApplier` writes the validated config and calls
the apply transaction, `StubApplier` returns `apply is not implemented`, and tests use a fake.

The camera form collects a username and password. The wizard builds the complete RTSP URL with
percent-encoded credentials, keeps the password out of every rendered page, and passes the URL to the
applier in memory. `AgentApplier` writes it atomically to `secrets.yaml` at mode 0600 under a
server-generated `cameras.<id>.rtsp_url` key, then writes `appliance.yaml` with only that key name.
The credential key is not a browser field. Leaving both fields blank keeps the saved credential when
the camera address, port and path are unchanged, or records a no-auth camera. A camera that names a
key which is missing fails before the config is written. No password is ever returned to the
browser or written to a log.

The discovery list shows every candidate's address, MAC, vendor and model when the ONVIF scopes or
the unauthenticated device response report them, and each layer's result. The sources are shown
separately: `dhcp lease`, `arp`, `ws-discovery`, `onvif-device`, and `rtsp`. A failed probe is
evidence, not a dead end; the page says the manual address and credentials always work. When the
address is inside the pool and discovery has no MAC, the optional MAC field lets the owner finish
the reservation by hand. The chosen camera's vendor and model are stored as display metadata in its
`appliance.yaml` entry. Discovery never sends credentials, refuses an XAddr outside `cam0`, and
refuses redirects.

If the selected address is inside the `cam0` dynamic pool, the wizard uses the MAC from its own
discovery result (never from the form) and writes a reservation. The renderer emits the Bittern-owned
`/etc/dnsmasq.d/bittern-reservation.conf`, and the cleanup script recognises its name and generated
header. A manual reservation in another file is left alone and fails the clean-state check.
After apply, the done page asks Frigate for the camera's latest JPEG through the loopback API and
shows success or a specific failure.

`/ui/cameras` is the managed list. It reads the status document's `cameras` section, which combines
`appliance.yaml` with the non-secret `<state-root>/camera-health.json` written by adoption, an edit,
and the explicit Test snapshot action. The page never calls a camera to render. Each row shows name,
address, MAC, vendor/model, stream and snapshot health, recording state, last seen, and enabled
state, with Edit, Test snapshot, and Remove. Edit and remove call the same `Applier`; remove also
deletes the camera's secret. The native camera UI action is deliberately absent until the proxy
ticket, and the page says so. A failed snapshot is shown as failed and degrades the camera section.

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

## Findings and principles

Every finding from a run, review, incident, report, or research task is captured in a dated note
under [docs/notes](../docs/notes/), triaged to a ticket, open question, ADR, research note, or
documented no action, and distilled into the relevant [principles](../docs/principles.md) when it
recurs. Every UI change applies the [UX review checklist](../docs/principles.md#ux-review-checklist).
The loop is in
[the findings and principles process](../docs/notes/2026-11-15-findings-and-principles-process.md).
A repeated finding without a principle or regression test is a process failure.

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
The BIT-008 POC slice implements the layered lease, ARP, WS-Discovery, unauthenticated ONVIF device
and RTSP evidence, credential entry, the reservation and the managed camera list. Authenticated ONVIF
Media profiles and stream URIs, a bounded unicast sweep, re-probing, and the packet-capture
acceptance check remain open in BIT-008. The native camera UI proxy is a separate ticket; the list
does not wait for it. Camera capability controls (PTZ and presets, profile selection, event source
status, and unsupported-capability messages) are scoped in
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
