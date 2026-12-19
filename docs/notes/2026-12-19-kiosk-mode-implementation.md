# Kiosk mode implementation

- Date: 2026-12-19
- Status: landed on `kiosk-core` (merged as `dfc294b`); [ADR 0049](../adr/0049-kiosk-mode-authentication-and-boot-state.md)
  is Accepted and implemented.
- Scope: local kiosk listener and policy, schema version 5 idle timeout, cage/Chromium session,
  tty2 console escape, browser, Go, packaging and QEMU support, and the affected docs.
- Related: [ADR 0049](../adr/0049-kiosk-mode-authentication-and-boot-state.md),
  [the 2026-11-15 kiosk note](2026-11-15-kiosk-mode.md), [OQ-25](../open-questions.md),
  [OQ-66 to OQ-71](../open-questions.md#register), [UI README](../../ui/README.md),
  [status contract](../status.md), [architecture](../architecture.md),
  [image README](../../image/README.md),
  [packaging README](../../packaging/README-beta-kit.md),
  [agent packaging README](../../agent/packaging/README.md).

The owner accepted the kiosk design in ADR 0049 and built it through the image/systemd slice
(`d726bca`, `eca12b4`) and the kiosk core slice (`ac8896a`, merged as `dfc294b`).

## What landed

| Area | Landed implementation |
| --- | --- |
| Listener and policy | `bitternd --kiosk-listen` serves a separate loopback TLS listener (`127.0.0.1:8443` in `bitternd.service`), disabled by default and refusing a non-loopback bind. Kiosk policy is selected only by the server-side listener request context, never by a query, path, header, host or cookie on the web listener. The web listener on `0.0.0.0:443` stays login-first for every route. The kiosk allowlist admits setup and sign-in while allowed, the live wall and single-camera pages, live status, live media including WebSocket, static assets and the non-extending session check; recordings, events, configuration, status, logs, updates, support, reset, PTZ and other mutations are denied without a kiosk session. |
| Boot states and setup | The kiosk resolves setup incomplete, zero configured cameras, live viewer with at least one configured camera, and authenticated admin from the same server-side state sources as the web UI. Setup renders the QR, grouped token and short code only on the kiosk surface while setup is incomplete and clears them when setup completes or the token is consumed. The network setup page remains token-gated and never renders the block. |
| Session and idle timeout | Kiosk sessions use the separate `bittern_kiosk_session` cookie (`Secure`, `HttpOnly`, `SameSite=Strict`, path `/ui`), CSRF and the existing rate limiter. Schema version 5 adds required `kiosk.idle_timeout` as a whole-minutes/hours duration string (`^(?:[0-9]+h)?(?:[0-9]+m)?$`) with default `15m` and range `1m` to `12h`; the 12-hour absolute cap is retained. The server tracks activity only on authenticated kiosk navigation and mutations, not media, polling, static files, WebSocket traffic, snapshots or the session check, and enforces the deadline with `no-store` and expiry metadata. `/ui/configuration` edits the field. |
| Input | The kiosk sign-in uses the existing administrator password and grants the full administrator UI; no separate PIN, principal or account exists. The kiosk-only on-screen keyboard provides letters, shift, caps, numbers, symbols, backspace, tab and enter with password masking, visible focus and mouse/touch targets. The web login has no keyboard panel or kiosk script. |
| Display stack | `bittern-kiosk.service` runs `cage` and Chromium on tty1 as the unprivileged `bittern-kiosk` account (locked password, `/usr/sbin/nologin`) under systemd/logind with a minimal PAM session stack and ephemeral `/run/bittern-kiosk` profile. It skips without a connected DRM display, runs `cage -s` for VT switching, is not a boot dependency, and pins only the appliance certificate SPKI hash from a systemd `LoadCredential=` copy using `openssl`; Chromium's sandbox stays on and there is no blanket certificate-ignore flag. The installer installs and enables the units, creates the account, and disables `getty@tty1.service` and `getty@tty2.service`. |
| Console escape | `bittern-console-login.service` runs `/usr/bin/bittern console-login` as root on tty2 with no autologin. It authenticates the existing appliance administrator password from `/var/lib/bittern/auth.json` with retries, backoff and rate limiting, fails closed without a password, refuses non-root callers, and starts an interactive root shell only after success. `bittern-console-login.path` activates the service in the same boot when setup writes `auth.json`. The appliance administrator password is not synced to an OS administrator account. |
| Delivery and docs | Units and launcher files live under `agent/packaging/` and `packaging/`, are included in the beta preparation kit, and are covered by the cleanup script. Certificate generation adds `localhost`, `127.0.0.1` and `::1` loopback SANs and regenerates a legacy certificate on the next provisioning run. ADR 0049, the ADR index, open questions, UI/status/agent/packaging/schema docs and the runbooks record the shipped behavior. |

## Tests

- `agent/internal/ui/kiosk_test.go` covers listener-only policy selection, the boot-state matrix,
  setup block rendering and clearing, the live-only allowlist, kiosk-only keyboard markup, idle
  extension rules, the non-extending session check, the 12-hour absolute cap, denied admin media and
  WebSocket revalidation after expiry, `no-store` and expiry metadata, configured idle timeouts and
  kiosk login rate limiting.
- `agent/internal/auth/kiosk_test.go` covers the separate cookie attributes and session id space,
  idle and absolute expiry, the shared administrator credential and rate limiter, and web-session
  isolation.
- `agent/internal/config/config_test.go` and `agent/internal/config/migration_test.go` cover
  duration parsing, the default and range, the v4 to v5 golden migration, unchanged v5 documents and
  loading older versions. `tests/schema/cases.json` and the fixtures under `tests/schema/fixtures/`
  cover a valid v5 document, malformed format and out-of-range timeout.
- `agent/internal/firstboot/certificate_test.go` covers loopback SANs and legacy certificate
  regeneration. `agent/cmd/bittern/console_test.go` covers console-login success, wrong-password
  retries and lockout, unconfigured state, non-root refusal, missing TTY and the attempts bound.
  `agent/cmd/bitternd/main_test.go` covers the disabled default, loopback validation and the
  product service contract for `--kiosk-listen 127.0.0.1:8443`.
- `tests/packaging/test_kiosk_session.py` covers the session wrapper's headless skip, certificate
  SPKI pin, symlink refusal, missing certificate, unreachable endpoint failures, managed runtime
  mountpoint acceptance, overridden runtime mountpoint refusal and the start log;
  `tests/cleanup/test_cleanup.py` covers kiosk and console file removal, and
  `tests/checks/unit_enablement.py` expects the new units.
- `tests/browser/kiosk.mjs` is the opt-in Playwright kiosk check (`make ui-browser-check`, not part
  of `make check`). It walks the kiosk setup page with its QR block and keyboard, live-only viewer,
  mouse-only keyboard sign-in, full admin UI and logout at 360, 390, 1280 and 1920 widths.
- `tests/qemu/run.py firstboot` installs the kiosk and console units, asserts the
  `bittern-kiosk` account, package prerequisites and disabled tty1/tty2 getty, and confirms the
  kiosk unit skips on the headless guest. It does not capture a virtual display or inject input.

The documentation update passed `make link-check`, `make style-check`, `make design-check`,
`git diff --check` and `make check` on 2026-12-19. The opt-in browser check and the QEMU/HIL runs
were not run in this documentation pass.

## Remaining work

- **OQ-68 remains partly open.** The local tty2 `bittern console-login` escape hatch,
  existing-administrator-password authentication, and the product OS administrator account and
  tunnel-only SSH model are implemented; the latter landed on 2026-12-19 under
  [ADR 0050](../adr/0050-wireguard-remote-access-and-tunnel-only-ssh.md) and the
  [WireGuard implementation note](2026-12-19-wireguard-remote-access-implementation.md). Still
  open: the Tailscale SSH policy
  conflict between [ADR 0009](../adr/0009-remote-access-via-tailscale.md) and BIT-022,
  lost-administrator-password recovery without erasing recordings if it is not settled by the
  console/reset path, and real-hardware verification of VT switching between tty1 and tty2, a
  wedged kiosk and a failed display session.
- **OQ-69 remains open.** The QEMU harness has no virtual display capture or QMP input injection, so
  the booted cage/Chromium session, display screenshots, injected mouse/touch/keyboard input, idle
  expiry and session transitions inside the guest, and VT switching remain unverified. The browser
  kiosk check exercises the UI in Chromium, not the booted session.
- **OQ-70 remains open.** The reference display, touch input and mounting hardware are not chosen or
  added to the BOM. HIL still must verify drivers, resolution, touch targets, overscan, touch and
  hardware keyboard input, certificate-pin acceptance, headless DRM skip, video decode while
  recording, power cut and update rollback, and the escape hatch on real hardware.
- **Legacy certificate refresh.** A device that already completed first boot with a certificate
  generated before kiosk mode lacks the loopback SANs; the new first-boot code would regenerate it
  on the next provisioning run, but after the first-boot marker exists that needs a factory reset
  until a dedicated certificate refresh command lands.
