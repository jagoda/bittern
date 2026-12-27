# ui

`ui/` contains `bittern-ui`, the browser interface for appliance management. It is server-rendered
Go `html/template` with HTMX for partial updates, and every page works without JavaScript
([ADR 0019](../docs/adr/0019-ui-stack.md)). It covers the first-run wizard, camera onboarding and
management, live view, recordings, events, owner configuration, status and health, and update
controls. Logs, the support bundle download, and reset actions are not implemented yet; they are
scoped in
[BIT-010](../docs/plan/implementation-plan.md#bit-010-factory-reset-and-support-bundle-skeleton),
[BIT-030](../docs/plan/implementation-plan.md#bit-030-status-page-reboot-and-shutdown-actions), and
[BIT-031](../docs/plan/implementation-plan.md#bit-031-diagnostics-packet-download). It talks to
`bitternd` over a local API and never writes rendered system files itself; mutations go through the
agent apply transaction. Live view follows
[ADR 0034](../docs/adr/0034-live-view-owned-by-bittern.md), with the wall, per-pane quality and
full-screen rules in
[ADR 0037](../docs/adr/0037-nvr-grid-per-pane-quality-and-full-screen.md). The six-pane layouts, the
per-pane quality control, the capacity model, the overlay and full screen are implemented; the
number of live panes is decided by the device class and its own dropped-frame counter. The Frigate UI
is not a product surface.

The product serves the UI over TLS on `0.0.0.0:443` with a self-signed certificate generated at
first boot. The certificate carries `localhost`, `127.0.0.1` and `::1` loopback SANs in addition to
the hostname and `lan0` address. The wizard and every page show its SHA-256 fingerprint; the browser
warning is explained rather than suppressed. `--ui-insecure-http` is a loopback-only development
mode and is not part of the product service. `--kiosk-listen` serves the kiosk surface on a separate
loopback TLS listener (`127.0.0.1:8443` in the product service) and shares the certificate, secrets
and handler state with the web surface. The status API stays on its separate loopback listener.

## Viewer time

Every browser-facing timestamp is a `<time datetime="...Z" data-local-time>` element rendered by the
shared helper in `agent/internal/ui/view.go`. The server writes the UTC instant and a visible UTC
fallback, and `ui/static/local-time.js` changes only the visible text to the viewer's IANA zone from
`Intl.DateTimeFormat().resolvedOptions().timeZone`. The page names that zone once, for example "Times
are shown in your local time (Europe/Stockholm)." A fragment swapped by HTMX is converted by the same
script.

UTC stays in `appliance.yaml`, the API, logs on disk, and anything an operator greps or pastes into a
ticket. A support bundle, a log excerpt, an incident, or an export prints UTC with an explicit `Z` or
offset and is never copied from the localized text on screen. Those surfaces do not exist in this
tree yet; when they are added they use the same rule.

Without JavaScript or `Intl`, every visible timestamp is UTC and the page says UTC, so the fallback is
never a silently wrong local time. The recordings day is the viewer's local day: the browser sends
explicit `start` and `end` instants for local midnight, so a daylight-saving day is 23 or 25 hours and
the day label, the clips, and the coverage track agree. The coverage line below the picture restates
the union of the displayed cameras' segment intervals, so overlapping coverage counts once, and its
start and end labels anchor the recorded extent in viewer-local time.

Viewer time is derived from the browser, not from a new appliance time-zone setting. A settings screen
for the appliance zone is a deliberate follow-up after the schema change, not part of this UI change.

## Recordings player

`/ui/recordings` is one wall at one retained minute. The day and time controls, the readout and the
transport sit in one compact toolbar; the recorded coverage is painted into the slider's own track
as hourly cells, and the merged union is one bounded text line below the picture beside an `Open
events` link. Each visible pane carries live's camera glyph, the tested layout picker sits below the
wall, and the retention promise is the last line. There is no second coverage bar, legend, twistie or
per-item review list.

The media element and its presented picture are the clock. `bitternd` sends each tile the start
instant of the recording row that covers the cursor and a VOD playlist from that instant;
`playback.js` seeks to `cursor - mediaStart`, then derives the readout, the slider, the time entry
and the one-minute links from `mediaStart` plus the media time of the last frame the browser
presented, falling back to `currentTime` only where the browser reports no frames. A starved
picture is named as "Picture not keeping up" instead of advancing the readout. The browser uses
native HLS on Safari and the pinned hls.js on the other MSE browsers. The transport word follows
the media's `playing`, `waiting`, `stalled`, `error` and `ended` events; a play that never starts
or a stall that does not recover names the failure in the pane and in the live status, and the
picture is not selectable or draggable.

The transport row carries a labelled `Speed` select with `1x`, `1.5x` and `2x`; every new view
starts at 1x. Changing speed sets the native media rate on every pane without seeking or pausing,
keeps pitch preserved where supported, and leaves the media timeline as the one clock. The hls.js
VOD buffer is bounded with played media evicted. The player does not apply 1x by a timer; the
recording path is 1x when the client can decode the recorded main profile. A slower picture is
client decode or presentation starvation, not an HLS or agent rate limit; the diagnosis and the
single-pane or lower-profile mitigations are in
[the playback rate note](../docs/notes/2026-12-19-recordings-playback-rate.md).

The exact control contract, the 40 percent height budget at 1280x800, the square picture at 360x800
and the camera and layout round trip are in the
[Recordings pattern](../docs/design/patterns.md#recordings) and
[time range component](../docs/design/components.md#time-range-and-marked-spans). The diagnostics
and the 2026-12-13 fixes are in
[the recordings player note](../docs/notes/2026-12-13-recordings-player-defects.md), and the
2026-12-19 rate diagnosis and Speed control are in
[the playback rate note](../docs/notes/2026-12-19-recordings-playback-rate.md).

## Implemented flow

The UI is served behind `bitternd --ui`. Without `--ui-mock` its applier persists the wizard's
`appliance.yaml` changes and calls the BIT-011 apply transaction. The apply POST starts one
persisted operation under the state root and redirects to `/ui/wizard/apply`; the operation page
polls a live fragment with HTMX, shows the current step, elapsed time, completed and remaining steps,
and survives a reload or a closed browser. The Technical details disclosure sits outside the live
region, so an open disclosure and its focus survive every poll. A lost poll shows a reconnecting
notice and leaves the panel in place. A second start is refused while one runs. On completion the
operation leads to `/ui/wizard/result`, which names every camera and its own picture check, or names
the failing step, the restored generation, the state of every camera, and the next action after a
failure or rollback. A camera the appliance refuses at apply time is named there and again on its
own card on the review, so one camera's settings are never summed up as a whole-configuration
failure. `--ui-mock` keeps the stub and writes nothing. The camera step discovers cameras on `cam0` with layered,
best-effort evidence:
the dnsmasq lease and ARP table, ONVIF WS-Discovery, an unauthenticated ONVIF device-information
attempt, and an RTSP `OPTIONS` probe. ONVIF is an optimization, not a requirement. Discovery is
read-only and bounded; every layer result is shown, and a camera that does not appear can always be
entered by address with its credentials.

First boot writes the authoritative one-time setup token to `/etc/bittern/secrets.yaml` and a mode
0600 convenience copy to `/var/lib/bittern/setup-token`. The local console shows a QR for
`https://<lan0-address>/ui/setup#token=<token>`, the token in readable groups, and a separate short
one-time code. Scan the QR with the device that opens the wizard; the setup page reads the fragment
locally, clears it with `history.replaceState` before submitting, and posts the token once in the
form body. The fragment never reaches the server, an access log, or a `Referer`.

The first visit to `/ui/` is resolved from device state. Before setup completes it redirects to
`/ui/setup` and then `/ui/wizard`; after setup it sends a device with a camera to `/ui/live` and a
device with no camera to `/ui/status`. The setup-complete marker is
`/var/lib/bittern/setup-complete.json`, mode 0600. It is written when the first-run apply succeeds,
not when the administrator password is created, so a half-finished setup keeps landing on setup. A
legacy successful `operation.json` is migrated once so devices that completed setup before the
marker existed do not return to the wizard. A requested local `next` target wins over the landing
default and is validated by `SafeNextOr`; absolute URLs, protocol-relative paths, dot segments and
paths outside `/ui` are refused.

The setup page accepts the token or short code and asks the owner to set the administrator
password. The short code is a separate value, stored only as a
hash and expiry in `/etc/bittern/secrets.yaml`, and expires after 10 minutes. Both credentials use
the same per-address and global rate limit. The password is stored as a salted
PBKDF2-HMAC-SHA256 hash with 600,000 iterations in `/var/lib/bittern/auth.json`; both token copies
and the short-code material are removed and neither credential can be reused. Later visits use
`/ui/login`. If no local console is available, `sudo bittern setup-token --qr` prints the same block
on the appliance terminal or over SSH.

The header marks the current destination with `aria-current="page"`, omits `Setup` after the setup
marker exists, omits `Live` when the device has no configured camera, and adds `Configuration` once
the first run is complete. `Cameras` and `Status` remain available because their screens have useful
empty and recovery states.

`Events` sits between `Recordings` and `Configuration` when at least one camera is configured.
`/ui/events` lists one appliance-zone day of Frigate review items for every managed camera, newest
first, with a day query, a proxied thumbnail per row, and inline playback through the existing
recordings media route. A row whose clip was pruned says so and keeps its Recordings link. Every
row links to the recordings page at that item's start without JavaScript.
`/ui/events/thumb/{id}` looks the row up on the loopback API and proxies only the row's own path
under `/media/frigate/clips/review/`.

The Configuration destination renders the curated `appliance.yaml` values with one apply action: the
time zone, the recording mode, the pre- and post-capture seconds, the retention window, automatic
camera management, detection and events, the kiosk admin idle timeout, and the opt-in remote access
section. The remote-access section edits the WireGuard address, peer public key, endpoint, allowed
IPs, keepalive, the SSH enable flag, and write-only private and preshared keys with saved markers
and explicit removal. A strict single-interface, single-peer `wg-quick` paste subset fills the same
fields without running hooks or directives, and keys never echo after entry. Copy warns that an
SSH key signs in as `bittern-admin` with full administrator sudo and that key possession is
root-equivalent; it also describes the outbound tunnel, policy routing, default-route/DNS
isolation and tunnel-only SSH. A separate SSH authorized-keys card adds and removes public keys by
fingerprint through the same applier; the generated root-owned `authorized_keys` file is replaced
atomically, removal blocks new sessions, and each change writes a fingerprint-only audit record to
`<state-root>/ssh/audit.log`. The host-key fingerprint is shown for verification in both the
configuration page and the status panel. A validation failure re-renders the page at 422 with
every value kept. The remote-access implementation landed on 2026-12-19; see
[the implementation note](../docs/notes/2026-12-19-wireguard-remote-access-implementation.md) and
[OQ-72](../docs/open-questions.md#register) for the open QEMU/HIL verification. The opt-in browser
check's fixture enables remote access and captures `/ui/configuration` at all four widths; the
add/remove, paste and key-rotation interaction tests are Go UI tests. A successful apply returns
to the page with the applied generation and apply time from the generation manifest; a failed
apply returns there with the failing step, the previous generation still running, and no repeated
transaction on reload. The page never edits the camera
inventory, and the one applier and apply transaction remain the only writer.

The setup page keeps working with JavaScript disabled: the grouped token or short code is entered by
hand. `ui/static/setup-fragment.js` only fills the field and clears the fragment when JavaScript is
available. `sudo bittern setup-token` without `--qr` keeps the plain token output for scripts.

Sessions are server-side, expire after 12 hours, and use a `Secure`, `HttpOnly`,
`SameSite=Strict` cookie scoped to `/ui`. Every mutating form carries a per-session CSRF token. Login
and setup attempts are limited per remote address and globally, with a short lockout. The login
page returns the same message for an unknown user and a wrong password. Every flow works without
JavaScript.

## Routes

`agent/internal/ui/routes.go` is the route inventory. The mux, the route tests, and the later
BIT-020 browser check read it. A handler that is not in the inventory fails the guard test. The
table below is generated from the inventory, and `TestUIRouteTableREADME` fails when the two drift.
The BIT-020 column is the route's responsive flag. Regenerate the table from `agent/` with
`go test ./internal/ui -run TestUIRouteTableREADME -update`; do not edit it by hand.

<!-- BEGIN uiRoutes table: generated by agent/internal/ui/routes_readme_test.go; do not edit -->

| Method | Path | Template | Auth | BIT-020 |
| --- | --- | --- | --- | --- |
| GET | `/ui` | - | Yes | No |
| GET | `/ui/{$}` | - | Yes | No |
| GET | `/ui/login` | `login` | No | Yes |
| POST | `/ui/login` | `login` | No | No |
| GET | `/ui/setup` | `setup` | No | Yes |
| POST | `/ui/setup` | `setup` | No | No |
| POST | `/ui/logout` | - | Yes | No |
| GET | `/ui/wizard` | `welcome` | Yes | Yes |
| GET | `/ui/wizard/network` | `network` | Yes | Yes |
| POST | `/ui/wizard/network` | - | Yes | No |
| GET | `/ui/wizard/storage` | `storage` | Yes | Yes |
| POST | `/ui/wizard/storage` | - | Yes | No |
| GET | `/ui/wizard/camera` | `camera` | Yes | Yes |
| POST | `/ui/wizard/camera/continue` | - | Yes | No |
| POST | `/ui/wizard/camera/discover` | - | Yes | No |
| POST | `/ui/wizard/camera` | `camera` | Yes | No |
| GET | `/ui/wizard/camera/{ref}/settings` | `camera` | Yes | Yes |
| POST | `/ui/wizard/camera/{ref}/settings` | `camera` | Yes | No |
| POST | `/ui/wizard/camera/{ref}/remove` | - | Yes | No |
| GET | `/ui/wizard/review` | `review` | Yes | Yes |
| POST | `/ui/wizard/apply` | - | Yes | No |
| GET | `/ui/wizard/apply` | `operation` | Yes | Yes |
| GET | `/ui/wizard/apply/fragment` | `operation-panel` | Yes | No |
| GET | `/ui/wizard/result` | `operation-result` | Yes | Yes |
| GET | `/ui/wizard/done` | `done` | Yes | Yes |
| POST | `/ui/wizard/cancel` | - | Yes | No |
| GET | `/ui/cameras` | `cameras` | Yes | Yes |
| GET | `/ui/cameras/{id}/edit` | `camera` | Yes | Yes |
| POST | `/ui/cameras/{id}/edit` | `camera` | Yes | No |
| POST | `/ui/cameras/{id}/discover` | - | Yes | No |
| POST | `/ui/cameras/{id}/snapshot` | - | Yes | No |
| GET | `/ui/cameras/{id}/picture` | - | Yes | Yes |
| GET | `/ui/cameras/{id}/remove` | `camera-remove` | Yes | Yes |
| POST | `/ui/cameras/{id}/remove` | `camera-remove` | Yes | No |
| GET | `/ui/live` | `live` | Yes | Yes |
| GET | `/ui/live/{camera}` | `live` | Yes | Yes |
| POST | `/ui/live/layout` | - | Yes | No |
| POST | `/ui/live/pane` | - | Yes | No |
| GET | `/ui/live/{camera}/status` | `live-status` | Yes | No |
| GET | `/ui/live/media/{camera}/{profile}/{kind...}` | - | Yes | No |
| GET | `/ui/recordings` | `playback` | Yes | Yes |
| GET | `/ui/recordings/media/{camera}/{start}/{end}/{file}` | - | Yes | No |
| GET | `/ui/events` | `events` | Yes | Yes |
| GET | `/ui/events/thumb/{id}` | - | Yes | No |
| GET | `/ui/configuration` | `configuration` | Yes | Yes |
| POST | `/ui/configuration` | `configuration` | Yes | No |
| POST | `/ui/configuration/ssh-keys` | `configuration` | Yes | No |
| POST | `/ui/configuration/ssh-keys/remove` | `configuration` | Yes | No |
| GET | `/ui/status` | `status` | Yes | Yes |
| POST | `/ui/status/updates/check` | - | Yes | No |
| POST | `/ui/status/updates/install` | - | Yes | No |
| GET | `/ui/status/updates/recovery` | `update-recovery` | Yes | Yes |
| POST | `/ui/status/updates/recovery` | - | Yes | No |
| GET | `/ui/status/updates/rollback` | `update-rollback` | Yes | Yes |
| POST | `/ui/status/updates/rollback` | - | Yes | No |
| GET | `/ui/status/fragment` | `status-panel` | Yes | No |
| GET | `/ui/status/updates/fragment` | `update-card-fragment` | Yes | No |
| GET | `/ui/kiosk/session` | - | No | No |
| POST | `/ui/kiosk/terminal` | - | No | No |
| GET | `/ui/static/` | - | No | No |
| * | `/ui/` | `error` | Yes | Yes |

<!-- END uiRoutes table -->

`--ui-mock` selects the mock status provider, which makes every documented overall state
(`booting`, `ready`, `degraded`, `updating`, and `failed`) selectable from the status page. Without
that flag the status page uses the real BIT-006 builder, and the setup network and storage checks
read the same builder through `ui.AgentChecks`. `--ui-mock` keeps the sample `ui.MockChecks` data.
The status page is one column at phone width and a two-column card grid from 60rem. The overall
state, configuration, render checks, network interfaces and hardware cards span both columns; the
remaining cards pair up. Only the Updates card is live. Its facts and actions refresh every 15
seconds, or every 2 seconds while an update or rollback is running, so the current step updates
without a second progress surface. The rest of the status page, including the Technical details
disclosure and the table scroll regions, stays in place. A lost poll shows a reconnecting notice
beside the live card and leaves the last content visible until the next successful poll. A failed or
rolled-back apply is reported by a page-level banner immediately after the overall summary, with one
Review configuration action and the raw reason in Technical details; the overall state stays
independent of the apply outcome until [OQ-55](../docs/open-questions.md#register) is decided.

The Updates card is the browser update surface. It names the running version, the factory version
on a kit baseline, the last check time and result, the verified offered version and update number,
the current install or rollback step, a failed step and its plain reason, or the rolled-back
running and last installed versions with the next-update rule. A failed, offline, or rate-limited
check is never shown as up to date, and a release this appliance's installer cannot perform is shown
as cannot install with the current preparation kit named as the remedy and no install action. Check
and install act in place through HTMX: the handler returns
the whole update card, the URL stays the same, the page does not reload, and the preparing or
downloading step and the progress region appear where the action was. Without JavaScript the same
forms post and redirect to status. Rollback keeps its confirmation page and its POST redirect.
Install is absent without a verified newer version, rollback is absent without a saved previous
version, and every action is absent while an operation runs.
Manual rollback has its own confirmation page and states that configuration and recordings are not
reverted. `AgentUpdateService` calls the same `internal/update` functions as the CLI; the verified
download runs in the background, then the fixed `bittern-update.service` owns the transaction and
the status document exposes its journal as `current_operation`. `--ui-mock` previews the card with
`?update=baseline`, `available`, `up-to-date`, `installing`, `failed`, `rolled-back`, `offline`,
`rate-limited`, `check-failed`, or `baseline-too-old`.

A preview build names the review configuration as a preview instead of showing the temporary
preview path; a real appliance shows the configured path. The apply boundary is an `Applier`
interface: `AgentApplier` writes the validated config and calls the apply transaction, `StubApplier`
returns `apply is not implemented`, and tests use a fake. `AgentApplier` also implements
`OperationApplier`, which observes the transaction steps without changing them. The operation
record is `<state-root>/operation.json` at mode 0600 and contains the step key and label, counts,
start and finish times, the camera names and addresses, and the redacted result; it never contains a
camera URL, a username or a password.

The camera form collects a username and password for each camera. The wizard builds the complete RTSP
URL with percent-encoded credentials, keeps the password out of every rendered page, and passes one
URL per camera to the applier in memory. `AgentApplier` writes each URL atomically to `secrets.yaml`
at mode 0600 under that camera's own `cameras.<id>.rtsp_url` key, then writes `appliance.yaml` with
only the key names. The transaction renders the camera env file from those keys and refuses a
duplicate environment name. A run that does not commit restores `secrets.yaml` as it was, so a
sign-in never outlives the configuration that references it.
The credential key is not a browser field. Leaving both fields blank keeps the saved credential when
the camera address, port and path are unchanged, or records a no-auth camera. A camera that names a
key which is missing fails before the config is written. No password is ever returned to the
browser or written to a log.

The discovery list shows one compact row per candidate: the radio, address and seen state, with
the hardware address, vendor, model and sources on one line below. Each candidate's layer results
stay behind a no-script evidence disclosure. Choosing a radio sends an HTMX GET for the same page
with `selected=<address>` and swaps the camera identity fields; the handler fills the name, address
and hardware address from a candidate discovery actually reported, keeps the wizard session
untouched, and never invents a value. The name is the reported vendor and model, or `Camera N` in
list order when neither is useful. With HTMX, a name the owner has typed is sent with the selection
and is never replaced. The secondary Use this camera button submits the same GET without HTMX and
renders the full page, so a browser without JavaScript still completes the step. A status line names
the camera that filled the form. A failed probe is evidence, not a dead end, so manual entry always
remains available. The optional hardware address, RTSP port, path and sign-in fields sit in one
collapsed Advanced settings disclosure, grouped as camera identity, stream and camera sign-in,
already filled with port `554` and path `/`. When the address is inside the pool and discovery has
no hardware address, the owner can open that disclosure and finish the reservation by hand. The
chosen camera's vendor and model are stored as display metadata in its `appliance.yaml` entry.
Discovery never sends credentials, refuses an XAddr outside `cam0`, and refuses redirects.

If the selected address is inside the `cam0` dynamic pool, the wizard uses the MAC from its own
discovery result (never from the form) and writes a reservation. The renderer emits the Bittern-owned
`/etc/dnsmasq.d/bittern-reservation.conf`, and the cleanup script recognises its name and generated
header. A manual reservation in another file is left alone and fails the clean-state check.
After apply, the result page asks the recording service for each camera's latest JPEG through the
loopback API and shows the picture, or the failure, on that camera's own row. It never rolls back a
committed apply for a missing picture; it says the configuration stays applied and that the camera is
not recording.

`/ui/cameras` is the managed list. It reads the status document's `cameras` section, which combines
`appliance.yaml` with the non-secret `<state-root>/camera-health.json` written by adoption, an edit,
and the explicit Test picture action. The page never calls a camera to render. Each card shows the
name, enabled state, address, last seen time, and either one compact check summary or the checks
that are failing, with Edit, Test picture, and Remove. MAC, vendor/model, the per-check states, the
last test picture, and the check detail sit behind a no-script Details disclosure. Edit and remove
call the same `Applier`; remove also deletes the camera's secret. The native camera UI action is
deliberately absent until the proxy ticket. A failed test picture is shown as failed and degrades the
camera section.

`GET /ui/cameras/{id}/picture` serves the test picture after a successful test. It resolves the
camera from `appliance.yaml`, fetches the JPEG once from the loopback recording service with a 5
second timeout, and rejects a response that is not JPEG data or is larger than 8 MiB. A successful
response is `image/jpeg` with `Cache-Control: no-store`; failures are a short sentence with the same
cache header. The bytes stay in memory for that response only. They are never written to the health
cache or the status document, never logged, and never included in a support bundle. The card shows
the image only after the recorded test at the cache-busting time in the URL, and replaces it with a
sentence and the retry action when the fetch fails.

The TLS certificate is loaded from `/etc/bittern/tls/server.crt` and the private key from
`tls.private_key_pem` in `/etc/bittern/secrets.yaml`. A missing certificate or key stops the daemon
instead of falling back to HTTP. The `--ui-certificate`, `--ui-secrets`, and `--ui-auth-state` flags
override the paths for tests. Security headers are a self-only CSP with `media-src 'self' blob:` for
the same-origin MSE object URL, `nosniff`,
`X-Frame-Options: DENY`, `frame-ancestors 'none'`, and `Referrer-Policy: no-referrer`. HSTS is not
set because the certificate is self-signed. HTMX injects an indicator `<style>` element that
`style-src 'self'` blocks, which logs a console error on every HTMX page. The defect and the two
remedies are recorded in
[the HTMX CSP note](../docs/notes/2026-11-18-htmx-inline-style-csp.md) and
[BIT-034](../docs/plan/implementation-plan.md#bit-034-remove-the-htmx-inline-style-csp-console-error);
this change does not alter the policy.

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
and the kiosk view; there is no separate mobile UI. The base layout keeps the viewport
declaration, uses fluid widths, keeps tables readable at narrow widths, keeps forms usable without
zoom, and gives controls touch-friendly targets.

The page shell fills the device width with only `--layout-gutter` as inset, and
`--layout-gutter-wide` at 80rem and above. There is no page maximum. Prose stays at
`--measure-prose`, help text at `--measure-hint`, controls at `--measure-control`, and tables use
the extra room or scroll inside `.table-wrap`; no table may widen the document. The header uses the
same full-width shell because it is navigation chrome for a dashboard, not prose. The live grid owns
the viewport on the live page, so its footer is omitted and its grid rows size to the available
height.

The browser check enforces the touch-target rule by role as failures: a control in a navigation, an
action row, or a whole-row target must reach 44 by 44 CSS pixels, and a control everywhere else
must reach the 24 by 24 floor and only warns from 24 to 43, so an inline prose link stays advisory.
Hit area counts, so a camera discovery candidate is measured by its whole label. Navigation and
action-row links carry the 44 target without changing the type scale; the brand, sign-out and
primary buttons reach 44. Inline links inside a sentence can stay below 44 because enlarging them
would distort the surrounding text. The roles and the current counts are in
[tests/browser](../tests/browser/README.md#touch-targets-by-role). Long unbreakable strings such as
the TLS certificate fingerprint wrap inside the footer instead of widening the page.

Every UI change is checked at phone width, around 360 to 390 CSS pixels, and at desktop width, at
least 1280 CSS pixels, before merge. `make ui-browser-check` measures 360 by 800, 390 by 844, 1280
by 800 and 1920 by 1080, writes one screenshot per route and width to the gitignored
`build/ui-screenshots/`, and is documented in [tests/browser](../tests/browser/README.md). The setup
token QR and short code, login, wizard, status, updates, camera, live, recordings, and error screens
all count. Logs, the support bundle, and reset have no screen yet, so the check cannot cover them
([BIT-010](../docs/plan/implementation-plan.md#bit-010-factory-reset-and-support-bundle-skeleton),
[BIT-030](../docs/plan/implementation-plan.md#bit-030-status-page-reboot-and-shutdown-actions),
[BIT-031](../docs/plan/implementation-plan.md#bit-031-diagnostics-packet-download)). A setup or
control flow that requires copying a secret between devices is a defect unless no reasonable
alternative exists; the setup token QR exchange in
[BIT-019](../docs/plan/implementation-plan.md#bit-019-setup-token-qr-exchange) is the model; the QR
and fragment design is in
[the setup token QR note](../docs/notes/2026-11-15-setup-token-qr.md). The screen-by-screen acceptance
and screenshot requirement are in
[BIT-020](../docs/plan/implementation-plan.md#bit-020-responsive-and-mobile-friendly-web-ui).

## Vendored assets

HTMX is version 2.0.11, vendored as `static/htmx-2.0.11.min.js` with its license in
`static/htmx-2.0.11.LICENSE` (version and checksum checked against the vendored file on
2026-11-21). The setup fragment reader is `static/setup-fragment.js`, the slow-action busy state is
`static/form-busy.js`, and `static/reconnect-panel.js` shows the reconnecting notice after a failed
poll. All are local scripts allowed by the self-only CSP, and there is no inline script. The SHA-256
of the HTMX script is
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
[architecture](../docs/architecture.md), [ADR 0019](../docs/adr/0019-ui-stack.md),
[ADR 0034](../docs/adr/0034-live-view-owned-by-bittern.md).

## Kiosk surface

`--kiosk-listen` adds the second TLS listener for the local kiosk display. Its policy is selected
only by the listener request context, never by a query parameter, path prefix, host, header or cookie
on the web listener. The web surface stays login-first for every route, including live view and
media.

The kiosk state resolves from the existing boot and configuration sources. While setup is incomplete
the kiosk lands on `/ui/setup`: before the administrator exists the page renders the local setup
block with the QR, grouped token and short code, and the on-screen keyboard; after the password
exists it requires sign-in and continues the wizard. With setup complete and no configured camera
the kiosk lands on sign-in. With at least one configured camera and no kiosk session it shows the
live-only viewer using the existing live templates, with a visible Sign in control and no
administrator navigation. A signed-in kiosk session gets the full administrator UI; logout or
expiry returns to the live viewer when a camera is configured and to sign-in otherwise.

The unauthenticated kiosk allowlist admits only the setup and sign-in flows, the live page, the
single camera page, the live status fragment, the live media proxy including its WebSocket upgrade,
the static assets and the non-extending session check. Recordings, events, camera settings,
configuration, status, updates, PTZ and every other mutating request are denied on the kiosk
without an authenticated session. The allowlist never applies to the web listener.

Kiosk sessions use a separate `bittern_kiosk_session` cookie over the same `/ui` path, CSRF token
scheme and rate limiter as the web session, without sharing a session identifier between the two
listeners. `kiosk.idle_timeout` in `appliance.yaml` is the server-enforced idle deadline, default
`15m` and range `1m` to `12h`, under the existing 12-hour absolute cap. Only authenticated user
navigation and mutation extends it; media, polling, static files, WebSocket traffic and the session
check do not. Admin responses carry `Cache-Control: no-store` and the expiry deadline; the kiosk
client rechecks at that deadline and on visibility change. The on-screen keyboard is loaded only on
the kiosk surface and is a complete mouse/touch path for sign-in and local setup while hardware
keyboards still work. The kiosk sign-in card ends with a quiet Admin terminal control that posts to
`/ui/kiosk/terminal` with the guest CSRF token and switches the local display to tty2. It is absent
from the kiosk setup page, live view and administrator pages, and from the web login.

## Live view

Live view follows [ADR 0034](../docs/adr/0034-live-view-owned-by-bittern.md) for the media path and
the authentication boundary, [ADR 0037](../docs/adr/0037-nvr-grid-per-pane-quality-and-full-screen.md)
for the wall, and [ADR 0039](../docs/adr/0039-compact-pane-controls-and-in-place-status-actions.md)
for the compact glyph controls and click dismissal. `/ui/live` is the wall; `/ui/live/{camera}` is
the same wall with one pane fixed to that camera and a link-based main and sub choice. The page reads the enabled cameras from
`appliance.yaml`, and every player is a stable node outside every HTMX swap region. One camera state
line for the selected pane polls every 15 seconds; the player is never inside that poll, because a
swap would destroy playback, fullscreen and focus
([UX-14](../docs/principles.md#ux-14-live-updates-must-not-disturb-state-the-user-owns)).

The browser never receives an upstream URL, host, port, go2rtc stream name or camera address. It
asks for one of Bittern's own media routes:

| Route | Upstream |
| --- | --- |
| `/ui/live/media/{camera}/{profile}/ws` | go2rtc `/api/ws?src=<server-resolved stream>` |
| `/ui/live/media/{camera}/{profile}/stream.m3u8` | go2rtc `/api/stream.m3u8?src=<server-resolved stream>` |
| `/ui/live/media/{camera}/{profile}/hls/playlist.m3u8` | go2rtc `/api/hls/playlist.m3u8?id=<opaque id>` |
| `/ui/live/media/{camera}/{profile}/hls/init.mp4` | go2rtc `/api/hls/init.mp4?id=<opaque id>` |
| `/ui/live/media/{camera}/{profile}/hls/segment.m4s` | go2rtc `/api/hls/segment.m4s?id=<opaque id>&n=<segment>` |
| `/ui/live/media/{camera}/{profile}/hls/segment.ts` | go2rtc `/api/hls/segment.ts?id=<opaque id>&n=<segment>` |
| `/ui/live/media/{camera}/{profile}/snapshot.jpg` | Frigate loopback `/api/<camera>/latest.jpg` |

`bitternd` resolves the camera and profile against the rendered inventory, then opens exactly one
allowed upstream request. The proxy refuses absolute-form targets, traversal and encoded
separators, caller-supplied `src` or host values, unknown endpoints, non-GET methods and redirect
following. It drops the browser cookie and authorization header before the upstream call, sets
`Cache-Control: no-store` on every media response, and never logs a media path or query string.
Every media request passes the administrator session. A navigation without a session gets the login
page with a bounded return path; a fragment gets `HX-Redirect` to its parent page and media gets
`401` with no login HTML. A WebSocket revalidates the session every 30 seconds and closes when it
ends. The proxy keeps a hard sixteen-connection ceiling per session.

### The wall

The layout set is 1, 4, 6, 8, 9 and 16 panes. `agent/internal/ui/live_layout.go` is the only place
the geometry is decided: `liveAreasForCount` returns a square cell grid and one rectangle per pane,
and `templateAreas` renders the CSS `grid-template-areas` value. For 6 and 8 the side is half the
pane count, the primary is the first side-1 rows and columns, the next side-1 panes are the rest of
the last column, and the last side panes are the bottom row. The stylesheet holds the six matching
blocks because the CSP forbids an inline style; `TestStylesheetMatchesTheAreaFunction` fails if the
two drift. `auto` is not a layout: it resolves to the smallest layout that holds every enabled
camera, capped at 16.

The wall fills the view from below the header to the bottom of the viewport on both axes, with no
page scroll. Panes touch except for the one pixel `--border-width` gap, and a pane has no border,
radius, padding, surface or card. The video and the snapshot are contained and letterboxed; the
picture is never cropped. An empty pane shows one `Choose camera` control on the JavaScript path,
and the select and submit form without JavaScript. A pane in a failure state keeps its camera name
and one sentence.

The layout cookie is `bittern_live_layout`, a first-party, `HttpOnly`, `Secure`, `SameSite=Strict`
cookie scoped to `/ui/live` with a one-year lifetime. It carries the layout, one camera per pane and
one quality per pane, and nothing else. Unknown cameras and duplicates are dropped, a stored count
outside the set clamps down to the largest layout at or below it, and a missing or broken cookie is
automatic. The server renders all sixteen pane slots; a slot outside the current layout is hidden and
holds no live connection. A layout choice updates the wall in place, shows and hides slots, keeps the
players that stay visible, and persists with an inline `POST /ui/live/layout` that returns `204`.
`POST /ui/live/pane` stores one pane's quality or camera; the browser also applies that pane change
in place. Both endpoints keep their ordinary form path for the no-JavaScript page.

### Per-pane quality

Automatic quality is `main` in the one-pane layout and `sub` in every multi-pane layout. A pane's
own overlay has a compact native radio group with one glyph for Main stream, Sub stream and Snapshots,
the stream names in visually hidden text, a check glyph and a thicker border on the selected choice,
and a short current-stream word. The camera chooser is one camera glyph over the native select. The
shown overlay stays within 30 percent of a sixteen-pane cell at 360 and 1280, and the browser check
measures it. Choosing a live quality closes the current media connection and opens the same
authenticated route with the other profile: the page does not reload and the player island is not
swapped. A manual choice is stored per pane in the cookie and is never overridden by automation. A
camera whose `distinct_qualities` is one stream shows one glyph, `One stream`, and the reason that
main and sub use the same picture.

### Capacity

Capacity is the number of automatic panes allowed to hold a live media connection. The class prior
is 4 below 44rem, 8 from 44rem to below 80rem, and 16 at 80rem and above, and the proxy maximum is
16. The browser's own `getVideoPlaybackQuality()` counters are read every two seconds and the last
six samples cover ten seconds. A pane is hot above 2 percent dropped in the current and the previous
window. `ui/static/live-capacity.js` is the one state machine: a hot automatic main pane steps down
to sub before any demotion, one automatic pane is demoted per twenty-second window in
least-visible order, never a manual pane, promotion needs 300 seconds since the last demotion and a
60-second quiet window below 0.5 percent, and each direction moves one pane per interval. Panes
beyond capacity show the snapshot and refresh it every 15 seconds while the tab is visible. The wall
exposes `data-device-prior`, `data-live-count` and `data-live-capacity`, and says in the overlay when
a manual choice puts it above the tested capacity.

### Overlay and full screen

Every occupied pane has its own compact control overlay. It holds that pane's current-stream word,
the three stream glyphs and the camera glyph; no quality or camera control for a pane sits in the
wall overlay. The overlay is shown for the pane under the pointer or keyboard focus and hides with
the wall's 3000 ms idle rule. Its hidden state is `data-live-pane-overlay-state="hidden"` with
`opacity: 0`, `pointer-events: none`, `visibility: hidden` and the `inert` attribute, so it cannot
take focus or intercept a click meant for the video. A click that starts on a shown video dismisses
that pane's overlay and the wall overlay without navigating or stopping playback; a click elsewhere
on the wall dismisses the wall overlay, and a click that starts with the overlays hidden reveals
them. The camera name and a failure sentence are pane content outside the control overlay and fade
with the same idle state.

The wall overlay carries only the layout picker, the full screen control and wall-level state and
hints. The layout picker is a native radio group with one inline SVG per arrangement, including the
primary-plus-right-and-bottom shapes for six and eight. Each icon is `aria-hidden`; the layout name
is the accessible label. The selected choice is the checked radio plus a thicker border and stronger
weight, so the state survives greyscale.

An empty slot is a placeholder with one centered plus icon and `Choose camera`, not a visible form.
Pressing it opens that pane's camera chooser. It has no player and opens no media session. Without
JavaScript the chooser is a visible select and submit form.

Full screen calls `requestFullscreen()` on the wall synchronously in the click handler, so the
current layout fills the screen with no header, toolbar, border or padding and the same one pixel
gap. A refusal shows a plain-language notice instead of failing silently. There is no exit button:
Escape exits, including while a pane overlay has focus, and a swipe down of at least 120 CSS pixels
exits on touch. Entering full screen shows that hint. A layout change while full screen stays in full
screen.

### Keyboard and selection

The wall is one tab stop with a roving tabindex on the selected pane; hidden slots are not stops.
Arrow keys move by the centre points of the rendered visible areas, Home goes to the first visible
pane and End to the last. A pane's overlay appears when it takes focus. Tab reveals the selected
pane's overlay and moves into its first control; Shift+Tab reveals it with focus on its last control.
Tab from the last pane control reaches the wall overlay, and Shift+Tab from the first wall control
returns to the pane. Focus inside an overlay suspends hiding, and Escape exits full screen or hides
the overlays and returns focus to the selected pane. The selected pane is shown by the inset focus
ring and its own overlay, never by a border, and its state changes are announced in a polite live
region inside that pane only.

### Player

`ui/static/live-player.js` owns the wall and one island per pane. A player's states are connecting,
playing, switching, stalled, reconnecting, snapshot, offline, unsupported and session ended.
Recovery is bounded to three retries with visible 1, 2 and 4 second waits, then HLS where the
browser supports it, then the snapshot with a retry action. The player refuses to mount inside an
HTMX swap region at runtime, and a template guard test checks the same rule.

The media box is the pane, not the video element's intrinsic size, so metadata cannot move the
layout and the picture is contained inside it. The current camera model has one RTSP path, so `main`
and `sub` resolve to the same path and the page says one stream until BIT-027 collects real ONVIF
profiles.

## Boundaries

In scope:

- First-run and network setup, including confirmation of LAN and camera links
- Guided camera onboarding with discovery results and manual RTSP fallback
- Status, health, update progress, and update history
- Log viewing, redacted support bundle download, and reset flows with confirmation

Out of scope:

- Being the video wall: live view is a Bittern surface specified by ADR 0034; event review and
  recorded playback follow in BIT-024 and BIT-025. Frigate settings stay in Frigate's own UI, which
  is a support path, not a product surface.
- Owning or editing Frigate `config.yml` in Git-managed mode
- Direct root operations; all mutations go through the agent API
