# 0049. Kiosk mode authentication and boot state

*A local kiosk reuses the Bittern UI with a distinct server-side policy: setup while unconfigured,
live view without login once a camera is configured, and the full administrator UI only after
mouse-only sign-in.*

- Status: Accepted
- Date: 2026-12-19
- Deciders: project owner
- Related: [ADR-0006](./0006-declarative-config-and-renderer.md),
  [ADR-0007](./0007-mkosi-os-image-and-releases.md),
  [ADR-0009](./0009-remote-access-via-tailscale.md),
  [ADR-0010](./0010-security-and-privacy-posture.md),
  [ADR-0017](./0017-reset-levels-and-decommissioning.md),
  [ADR-0019](./0019-ui-stack.md),
  [ADR-0022](./0022-community-functionality-ux-wins.md),
  [ADR-0023](./0023-camera-native-ui-proxy.md),
  [ADR-0025](./0025-browser-check-for-the-responsive-ui.md),
  [ADR-0027](./0027-flow-layer-above-patterns.md),
  [ADR-0034](./0034-live-view-owned-by-bittern.md),
  [ADR-0037](./0037-nvr-grid-per-pane-quality-and-full-screen.md),
  [ADR-0048](./0048-owner-configuration-plane.md),
  [architecture](../architecture.md), [open questions](../open-questions.md),
  [kiosk note](../notes/2026-11-15-kiosk-mode.md),
  [flow layer](../design/flows.md), [design system](../design/README.md),
  [status contract](../status.md), [implementation plan](../plan/implementation-plan.md),
  [UI README](../../ui/README.md)

## Context

[OQ-25](../open-questions.md) asks whether the appliance offers a local kiosk UI on an attached
display. The 2026-11-15 [kiosk note](../notes/2026-11-15-kiosk-mode.md) kept the idea and its costs
visible while the live view was unresolved. [ADR 0034](./0034-live-view-owned-by-bittern.md) has
since made Bittern's live view a real Bittern page on the existing UI stack, so the kiosk can reuse
that live surface instead of inventing a second one. The owner has now directed kiosk mode and made
the authentication, boot-state, input, timeout and setup decisions recorded here.

The constraints around the kiosk are already decided:

- [ADR 0019](./0019-ui-stack.md) fixes the UI as server-rendered Go `html/template` with HTMX over
  TLS on 443, with a working no-JavaScript path and one browser listener. The kiosk reuses those
  templates, handlers and tokens through a different display context; it is not a second UI.
- [ADR 0034](./0034-live-view-owned-by-bittern.md) and
  [ADR 0037](./0037-nvr-grid-per-pane-quality-and-full-screen.md) own live view, its MSE and HLS
  transports, the grid, per-pane quality and full screen. The web live routes and media stay behind
  the administrator session.
- [ADR 0010](./0010-security-and-privacy-posture.md) treats the house LAN as partially trusted and
  requires authentication, TLS, CSRF protection and rate limiting at the browser boundary.
  [ADR 0009](./0009-remote-access-via-tailscale.md) keeps Tailscale SSH and the local console as
  support and recovery paths. [ADR 0017](./0017-reset-levels-and-decommissioning.md) owns the reset
  levels and the first-run recovery path.
- [ADR 0022](./0022-community-functionality-ux-wins.md) prefers a maintained community browser and
  display session over custom code and keeps the product layer small.
  [ADR 0007](./0007-mkosi-os-image-and-releases.md) builds a minimal Debian image without a
  desktop; a kiosk session adds image packages and a boot target that are not chosen here.
- The current UI has one interactive account, `admin`, with a PBKDF2 password hash, server-side
  12-hour sessions, CSRF tokens, rate limiting and an on-memory session store
  ([status contract](../status.md)). First boot generates a one-time setup token and renders its
  QR, grouped token and short code directly to the local `/dev/tty1` console block. The
  setup-complete marker is written only after the first-run apply succeeds, so a half-finished
  setup can have an administrator password without the marker. The setup token remains the gate on
  the network-facing setup page.
- The design system applies to the kiosk: one responsive UI, no hover-only action, a 44 by 44 CSS
  pixel floor for navigation, action rows and whole-row targets, and a 24 by 24 hard floor for
  every other control ([design system](../design/README.md)).
- The display stays optional and a headless appliance remains supported. Kiosk mode must not block
  boot, network UI, live recording or updates when the display or session fails.

This ADR decides the kiosk authentication, boot-state and session policy only. The display and
session stack, OS user, local endpoint and TLS certificate handling, OS administrator and terminal
escape hatch, display and touch BOM, and QEMU guest display/input capability remain undecided and
are tracked in OQ-66 to OQ-70. The idle-timeout schema name, default and range are recorded as a
provisional implementation default in OQ-71.

## Decision

**1. The web-facing UI and the kiosk surface have distinct, server-enforced authentication
policies.**

- **Web-facing UI unchanged.** The existing LAN and tailnet UI on 443 requires the administrator
  login first for every `/ui` route, including live view, live media, recordings, events, camera
  settings, configuration, status, updates, logs, support and reset. No kiosk rule makes live view
  or any media public on the web surface. The existing session, CSRF and rate-limit rules remain in
  force there.
- **Kiosk surface.** The kiosk reuses the same `bittern-ui` templates, handlers, HTMX assets and
  design tokens. It has two authentication states: an unauthenticated live-only viewer and the
  authenticated full administrator UI. The kiosk distinction is a server-side request context
  scoped to a local kiosk endpoint that is not reachable from `lan0` or the tailnet. It is not
  selected by a query parameter, path prefix, cookie or header that a LAN client could send to the
  web listener. The exact local endpoint, loopback listener or host and TLS certificate handling
  versus the existing 443 listener remain [OQ-67](../open-questions.md#register).
- The kiosk context enforces the policy on the server, not by hiding links. Direct URLs, form
  posts, media requests, WebSocket upgrades and HTMX fragments are all checked against the kiosk
  policy.

**2. The kiosk boot and session state model is fixed.**

| Device and session state | Kiosk display |
| --- | --- |
| Setup incomplete | Setup flow, reachable on the kiosk display and not a login dead end |
| Setup complete, zero configured cameras | Sign-in |
| Setup complete, at least one configured camera, no authenticated kiosk session | Live-only viewer with a visible Sign in control |
| Authenticated kiosk session | Full administrator UI |
| Kiosk session expired or explicit logout | Live-only viewer when at least one camera is configured; otherwise sign-in |

- **Setup incomplete.** While setup is incomplete the kiosk landing resolves to the setup flow.
  Before the administrator account exists, that shows the setup destination with the setup code
  block and token exchange rather than a login form that cannot succeed. After the administrator
  password exists but the setup-complete marker is absent, the setup flow requires that sign-in and
  continues the first-run wizard. Setup is reachable from the kiosk display without a shell or a
  second device.
- **Configured means configuration state.** A camera counts for the live-viewer state when setup is
  complete and the applied `appliance.yaml` has at least one configured camera. Stream health,
  Frigate health and whether the live connection starts do not decide the state. A configured
  camera that is offline stays on the live screen with its offline state instead of dropping back
  to sign-in.
- **Session end is server-side and prompt.** The server owns the kiosk session's idle deadline and
  the existing 12-hour absolute session cap. An explicit logout revokes the session. On logout or
  expiry, admin-only routes, fragments, actions and media are rejected; the kiosk returns to the
  live-only viewer when a camera is configured, otherwise to sign-in. Navigation gets a redirect,
  HTMX fragments get the existing 401 with `HX-Redirect`, and media or WebSocket requests are
  rejected or closed without admin content. The kiosk client schedules a redirect at the
  server-authoritative expiry deadline, or checks it on the next request or visibility change, so
  an idle admin screen does not remain visible indefinitely; the check itself does not extend the
  deadline.
- **No stale admin UI.** Kiosk administration responses carry `Cache-Control: no-store`. After
  logout or expiry, browser back, forward or history must not render a cached admin page or
  fragment; the server rejects the request and the kiosk lands on the live viewer or sign-in.

**3. The unauthenticated kiosk viewer is live-only and enforced by a server-side allowlist.**

The kiosk request context allows unauthenticated access only to this explicit set:

- the kiosk setup flow while setup is incomplete, and the kiosk sign-in flow;
- the live view pages and the live media, HLS, MSE WebSocket and snapshot/poster requests they need,
  scoped to configured live cameras through the existing live proxy;
- static assets required by those pages;
- live-screen-only presentation controls that do not configure, mutate appliance data, or navigate
  away from live, if they are later allowlisted. A control that requires a server write or changes
  persistent state is not allowlisted without its own check. Mute, full screen and grid controls
  are candidates only where they stay within that rule.

Everything else is denied on the kiosk without a valid authenticated kiosk session, including
recordings playback and media, events and thumbnails, camera settings and native camera UI,
configuration, status, logs, updates, support bundle, reset, PTZ commands, and every mutating
request other than the allowed sign-in and setup submissions. A hidden navigation entry is not the
enforcement point. The policy is scoped to the kiosk request context and never applies to the web
surface, where live view and all other routes remain login-required.

**4. Mouse-only sign-in uses the existing administrator password and a full on-screen keyboard.**

- The kiosk signs in the existing `admin` account with the existing password, rate limiting,
  server-side session, CSRF protection and 12-hour absolute cap. No separate kiosk account, PIN,
  principal or credential is introduced now, to keep the account and credential count small. A
  successful kiosk sign-in grants the full administrator UI and the same permissions as the web
  administrator; the operator accepts that physical access plus the administrator password grants
  full administration.
- The kiosk provides a full on-screen keyboard for the password field and for local setup input
  where needed. It works with mouse and touch, masks the password, provides shift and symbols, has
  no hover-only action, shows visible focus, and meets the design-system target sizes with large
  keys and controls. A hardware keyboard remains usable; the on-screen keyboard is the complete
  mouse-only path.
- A separate kiosk PIN, principal or reduced admin-unlock credential is deferred. If revisited it
  needs its own ADR, because it adds an account or credential and changes the authentication and
  audit model; a shared or short PIN trades security for physical convenience and must not become
  an administrator credential.

**5. Kiosk admin idle timeout is configurable, and only authenticated user interaction extends
it.**

- The timeout is an `appliance.yaml` field, provisionally `kiosk.idle_timeout`, with a provisional
  default of 15 minutes and a provisional range of 1 minute to 12 hours. The field name, duration
  format, default and range are recorded in [OQ-71](../open-questions.md#register); changing them
  later is a schema change with a migration.
- The existing 12-hour absolute session cap is retained. The idle deadline and the absolute cap
  both apply; an idle timeout never extends the absolute lifetime, and a value at or near the cap
  still expires at the absolute deadline.
- Only authenticated user interaction in the kiosk admin session counts as activity. Live playback,
  media segments, WebSocket traffic, snapshot refreshes, status or operation polling, timers and
  background requests do not extend the idle deadline. The server records activity from the
  authenticated interaction path and ignores automatic polling and media traffic.
- Expiry returns the kiosk to the state in the boot model: live viewer when at least one camera is
  configured, otherwise sign-in. The timeout is enforced server-side and the expiry redirect and
  no-store rule apply to every admin response and fragment.
- The field lands in a new schema version with a migration that gives existing and older documents
  the 15-minute default, plus a migration test and renderer/validation tests. The current schema
  version is 4 ([ADR 0048](./0048-owner-configuration-plane.md)); the next version is assigned when
  the kiosk change lands. The owner-facing path to change the value follows
  [ADR 0048](./0048-owner-configuration-plane.md)'s configuration surface and flow rules; editing
  `appliance.yaml` by hand is not the normal owner path.

**6. First-boot setup is reachable on the kiosk display and stays token-gated.**

- When setup is required, the kiosk display renders the setup block: the QR for
  `https://<lan0-address>/ui/setup#token=<token>`, the grouped token and the separate short code.
  This is the same physical-access exposure as the current `/dev/tty1` console block. The kiosk
  surface is the only browser UI that renders the block; the LAN and tailnet setup page continues
  to require entering the token or short code and never displays them.
- The setup block is rendered only while setup is incomplete and is cleared when setup completes or
  the token is consumed. It is never written to status, service logs, the support bundle or a
  network-facing response. The short-code lifetime, single-use rule, rate limits and fragment
  handling are unchanged.
- The network setup path remains token-gated, and the QR/phone path remains available. The
  on-screen keyboard covers local setup input when the owner uses the kiosk display directly; a
  hardware keyboard can still enter the values.

**7. The privacy tradeoff and recovery boundary are explicit.**

- Booting to the live-only viewer exposes live cameras to anyone with physical access to the
  attached display, without login. That is deliberate and accepted so the display is useful at a
  glance. It does not expose recordings, events, settings, logs, support or mutating controls, and
  it does not change the web surface's login requirement.
- The kiosk and its mouse-only sign-in do not replace the keyboard/console/SSH terminal escape
  hatch. If the kiosk browser or session is wedged, or the administrator password is lost, recovery
  must remain possible through the local console/VT or boot menu, SSH/Tailscale SSH, and the
  documented credential-reset path. The OS administrator, console, SSH and escape-hatch model and
  credential recovery remain [OQ-68](../open-questions.md#register). A failed display or kiosk
  session must not block boot or recording.

## Consequences

### Positive

- The operator gets a glanceable live view on the attached display without a phone or laptop, while
  the house LAN UI keeps its existing login-required posture for every route.
- Setup can be completed from the kiosk display, including the setup code block, without a shell
  or copying a secret between devices; the network path remains token-gated.
- The kiosk reuses the existing templates, live proxy, session store, password and design system,
  so there is no second UI fork, second account or second credential store.
- Server-side allowlisting and state-based routing make the unauthenticated viewer a small,
  testable boundary instead of a set of hidden links.
- An unattended kiosk leaves the full admin UI after a configurable idle timeout, with server-side
  enforcement and no stale admin page in browser history.
- The privacy cost of live video without login and the recovery dependency on the terminal/SSH path
  are recorded rather than discovered after deployment.

### Negative / costs

- Anyone with physical access to the display sees live cameras without login, and physical access
  plus the administrator password grants full administration through a mouse-only login. The
  display location and the password are the physical security boundary.
- The on-screen keyboard is new browser code and an accessibility and touch-target surface. It must
  mask input, handle shift and symbols, avoid hover-only controls and work at kiosk distances and
  sizes.
- Kiosk admin needs a second expiry rule beside the existing 12-hour cap, activity tracking that
  excludes media and polling, prompt client redirect handling and no-store handling on every admin
  response. These rules interact with existing HTMX and live playback paths.
- The idle timeout adds a schema version, migration, validation and tests, plus an owner-facing
  configuration path under ADR 0048's flow rules.
- The kiosk display, session stack, local endpoint/TLS handling, OS admin/SSH escape hatch, display
  and touch BOM and QEMU display/input test capability are still open. Implementation cannot start
  until the blocking questions are answered and the ADR is accepted.
- The kiosk adds image packages and a display session that must not become a boot dependency or
  weaken the headless path.

### Follow-ups

- Answer [OQ-66](../open-questions.md#register) to [OQ-70](../open-questions.md#register) before
  kiosk implementation: display and session stack and OS user, local endpoint and TLS handling,
  OS administrator and terminal escape hatch, QEMU display/input test capability, and display and
  touch BOM. Confirm the provisional idle-timeout field in
  [OQ-71](../open-questions.md#register) before the schema migration lands.
- When the ADR is accepted, add the kiosk implementation ticket to the
  [implementation plan](../plan/implementation-plan.md) with tests for the complete boot-state
  matrix, server-side allowlist denials, web-surface login non-regression, session expiry and
  logout, no-store and back/history, idle activity exclusion, setup block clearing and token
  redaction, and on-screen keyboard accessibility and touch targets.
- Implement the kiosk request context and policy without a client-controlled toggle; test that LAN
  and tailnet requests cannot obtain the kiosk unauth viewer policy, including forged headers,
  cookies, paths and Host values.
- Add the `kiosk.idle_timeout` schema field, migration, validation and migration test, and expose
  it through the owner configuration surface under ADR 0048 without requiring a shell or YAML
  edit.
- Implement the kiosk on-screen keyboard, setup block rendering and clearing, and the kiosk live
  viewer using the existing templates and design tokens; run the browser check at phone and
  desktop widths and add kiosk touch cases.
- Update the flow layer, UI README, status contract, architecture and setup-token runbooks when the
  kiosk routes and local endpoint are chosen; the kiosk is not implemented by this documentation
  change.

## Alternatives considered

- **Keep login required for live view on the kiosk too.** Rejected by the owner: a kiosk that must
  be signed in to show a glanceable camera wall loses its main local-display benefit. The accepted
  physical-access tradeoff is recorded here, and the web surface stays login-required.
- **Expose live view without login on the web surface, or let a query flag or cookie select kiosk
  policy.** Rejected: it makes physical-display convenience a LAN exposure and lets a client claim
  the unauth policy. The kiosk policy is scoped to a server-side local request context only.
- **Allow the unauthenticated kiosk viewer a read-only full UI, including recordings and events.**
  Rejected: recordings and events expose stored private footage and metadata; the unauthenticated
  state is live-only. Signing in with the existing password unlocks the full admin UI.
- **Fork the kiosk templates, API or a second kiosk UI.** Rejected by
  [ADR 0019](./0019-ui-stack.md), [ADR 0022](./0022-community-functionality-ux-wins.md) and the
  design system. The kiosk reuses the same pages and adds only the kiosk context policy and input
  affordances.
- **Add a separate kiosk PIN, principal or reduced admin-unlock credential now.** Deferred: it
  adds another account or credential to store, rotate, rate-limit and audit, while the existing
  administrator password plus on-screen keyboard satisfies the mouse-only requirement and grants
  full admin. A later PIN or limited principal needs its own ADR and must record the weaker-secret
  tradeoff.
- **Require a hardware keyboard for sign-in.** Rejected: the kiosk must be usable with mouse or
  touch only. The on-screen keyboard is part of the kiosk input path.
- **Use a fixed timeout, or use the full 12-hour session as the kiosk idle timeout.** Rejected: an
  unattended kiosk needs a shorter default, while a configurable field lets the owner choose a
  longer interval up to the retained 12-hour absolute cap.
- **Put the setup code back on the network UI or require SSH to read it.** Rejected: the network
  UI must stay token-gated, and the kiosk display must not be a setup dead end. The kiosk block has
  the same physical-access exposure as the existing console block and clears after setup.
- **Keep kiosk mode deferred.** Rejected by the owner's direction; the decision is recorded here
  while the unresolved stack, recovery, hardware and test choices stay in open questions.

## References

- [Architecture](../architecture.md)
- [Vision](../vision.md)
- [Open questions](../open-questions.md): OQ-25 resolved; OQ-66 to OQ-71 kiosk follow-ups
- [Kiosk mode on an attached display](../notes/2026-11-15-kiosk-mode.md)
- [Status contract](../status.md)
- [UI README](../../ui/README.md)
- [Flows](../design/flows.md)
- [Design system](../design/README.md)
- [Implementation plan](../plan/implementation-plan.md)
- [ADR-0006: declarative config and renderer](./0006-declarative-config-and-renderer.md)
- [ADR-0007: mkosi OS image and releases](./0007-mkosi-os-image-and-releases.md)
- [ADR-0009: remote access via Tailscale](./0009-remote-access-via-tailscale.md)
- [ADR-0010: security and privacy posture](./0010-security-and-privacy-posture.md)
- [ADR-0017: reset levels and decommissioning](./0017-reset-levels-and-decommissioning.md)
- [ADR-0019: UI stack and TLS](./0019-ui-stack.md)
- [ADR-0022: community functionality, UX wins](./0022-community-functionality-ux-wins.md)
- [ADR-0023: camera native UI through an authenticated proxy](./0023-camera-native-ui-proxy.md)
- [ADR-0025: browser check for the responsive UI](./0025-browser-check-for-the-responsive-ui.md)
- [ADR-0027: flow layer above patterns](./0027-flow-layer-above-patterns.md)
- [ADR-0034: live view owned by Bittern](./0034-live-view-owned-by-bittern.md)
- [ADR-0037: NVR grid, per-pane quality and full screen](./0037-nvr-grid-per-pane-quality-and-full-screen.md)
- [ADR-0048: owner configuration plane](./0048-owner-configuration-plane.md)
- [Setup token QR exchange](../notes/2026-11-15-setup-token-qr.md)
- [Setup token QR implementation](../notes/2026-11-17-setup-token-qr-implementation.md)
