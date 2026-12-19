# Kiosk mode on an attached display

- Date: 2026-11-15
- Updated: 2026-11-26. [OQ-23](../open-questions.md) is resolved by
  [ADR 0034](../adr/0034-live-view-owned-by-bittern.md). The kiosk can reuse the Bittern live
  surface, but it still needs its own display, session, authentication and recovery decision. The
  dependency below is historical and no longer blocks on OQ-23.
- Updated: 2026-12-19. Owner directed kiosk mode. The authentication, boot-state, input, timeout
  and setup decisions are recorded in
  [ADR 0049](../adr/0049-kiosk-mode-authentication-and-boot-state.md); OQ-25 is resolved and the
  remaining stack, endpoint, recovery, test and BOM questions are OQ-66 to OQ-71. See the
  2026-12-19 update below. The original note is kept as history.
- Updated: 2026-12-19. ADR 0049 is Accepted and the kiosk implementation landed. See
  [the kiosk implementation note](2026-12-19-kiosk-mode-implementation.md) and the implementation
  update below; the earlier text remains history.
- Status: Accepted and implemented on 2026-12-19
  ([ADR 0049](../adr/0049-kiosk-mode-authentication-and-boot-state.md)); the earlier deferred text
  and owner-decision update remain below as history.
- Related: [ADR 0049](../adr/0049-kiosk-mode-authentication-and-boot-state.md),
  [kiosk implementation note](2026-12-19-kiosk-mode-implementation.md),
  [OQ-25](../open-questions.md), [OQ-23](../open-questions.md),
  [OQ-66 to OQ-71](../open-questions.md#register),
  [ADR 0009](../adr/0009-remote-access-via-tailscale.md),
  [ADR 0019](../adr/0019-ui-stack.md), [architecture](../architecture.md),
  [UI](../../ui/README.md), [BOM research](../research/bom-2026-11-14.md),
  [implementation plan](../plan/implementation-plan.md)

This note records a possible local kiosk mode for later. It is not an ADR, a ticket or a plan
change, and no implementation is scheduled.

## The idea

The appliance could boot to a local full-screen UI on an attached display, in addition to the
network UI. A small screen beside the appliance would show status, live view and recent events
without a phone or laptop. The display stays optional; a headless appliance remains the default.

## One interface, not a fork

Reuse `bittern-ui`: the same Go `html/template` pages, the same HTMX assets, the same handlers and
the same TLS service. The local browser points at a loopback TLS endpoint instead of the LAN
address. The kiosk does not get its own templates, API or build.

A kiosk principal is separate from the network administrator. It gets a local device credential or
PIN, a limited start page, and an explicit admin unlock before configuration, reset or other
privileged actions. The network admin password is not stored in the display session, and physical
access alone must not grant administration.

The kiosk shell is a minimal full-screen browser with a start page for status, live and review, and
no address bar or desktop. Touch targets, an on-screen keyboard where needed, and overscan margins
belong in the shell, not in a second UI. This is a current idea, not a decision.

## Boot behavior

A systemd unit starts a full-screen session under cage or greetd with no desktop environment. It can
be the default local session when a display is present, but the appliance must boot headless if the
session or display fails. The kiosk is a view, not a boot dependency.

It must not make the appliance unserviceable. Keep a documented escape path:

- VT switch to a text console, and a GRUB or boot-menu entry that does not start the kiosk.
- The Tailscale support path from ADR 0009, with local network UI access as the fallback.
- Physical access to keyboard, USB and monitor for recovery.
- Updates, reset, support bundles and logs reachable even when the kiosk browser is wedged.

The exact escape sequence and fallback unit belong in the ADR and runbook, not here.

## Lift

| Area | Work | Main dependency |
| --- | --- | --- |
| Local session and auth | Session unit, kiosk principal, local credential or PIN, admin unlock, idle timeout and audit | A principal model beyond the current single admin login |
| Image and display packages | cage or greetd, browser engine, fonts, input and touch drivers, DRM and GPU support, screen blanking, overscan | Image size, boot target and package maintenance |
| Live and review | Live view, event list, clips, snapshots and a touch-friendly review flow | OQ-23; the largest part |
| Recovery and support | Escape path, VT and boot menu, support access, and update or reset entry while the local UI is broken | A new recovery design |
| Testing | Virtual display and screenshots in QEMU; HIL with monitor, touch, video, power and update | Test harness and reference hardware |
| ADR, OQ and BOM | Write the ADR, keep OQ-25, and add display, touch and mounting choices to the BOM if promoted | The display choice is not in the current BOM |

## Why it is not v1

Kiosk mode depends on OQ-23 for live and review, on a display and touch choice that the BOM does not
make, and on a recovery design for a local session that can fail. None of that is needed for the
current clean-install and hardware gate, which boots to a reachable network wizard and does not
require a monitor. An ADR is required before implementation. This note only keeps the idea and its
costs visible.

## Testing sketch

QEMU with a virtual display and screenshot capture: boot to the kiosk session, render the start page,
sign in with the local credential, reach live and review, open admin unlock, and survive a browser or
session restart. The existing headless QEMU path must stay green.

HIL on the reference unit with a real monitor and touch: overscan and scaling, touch targets and the
on-screen keyboard, video decode while recording, power cut and update rollback, and the documented
kiosk escape. A wedged kiosk must leave the network UI, Tailscale support, or the physical console
and the recovery path working.

## Next step

Deferred. Revisit after the v1 hardware gate, answer OQ-23, choose the display, and write the ADR.
No implementation ticket now.

## Update 2026-12-19: owner decision

This section records the owner's direction after the original note above. It does not erase the
earlier idea, which proposed a separate kiosk principal, a local credential or PIN, and review or
event surfaces on the kiosk. Those earlier details are history and are not the decision.

[ADR 0049](../adr/0049-kiosk-mode-authentication-and-boot-state.md) is Proposed pending review and
records the agreed kiosk authentication, boot-state, session and setup policy:

- **Two surfaces with distinct policies.** The web-facing UI is unchanged: login is required first
  for every route, including live view and media. The kiosk reuses the Bittern UI and has an
  unauthenticated live-only viewer plus the authenticated full admin UI. The kiosk policy is scoped
  to a server-side local request context and never makes live public on the web surface.
- **Boot and session states.** Setup incomplete shows the setup flow on the kiosk display, not a
  login dead end. Setup complete with zero configured cameras shows sign-in. Setup complete with at
  least one configured camera and no session shows live view only with a visible Sign in control.
  A signed-in kiosk shows the full admin UI. Expired session or explicit logout returns to live view
  when a camera is configured, otherwise sign-in. Configured means setup complete and at least one
  camera in the applied configuration, not stream health; an offline camera stays on the live
  screen with its offline state instead of falling back to login. The server enforces this and
  redirects promptly, including idle expiry, with no-store responses so back and history cannot
  show stale admin UI.
- **Live-only unauthenticated viewer.** No recordings playback, events, settings, PTZ, support,
  reset, logs, updates, camera native UI or mutating requests without sign-in. Live-screen-only
  presentation controls that do not configure or navigate may be considered, but the server
  enforces an explicit allowlist rather than hiding navigation.
- **Mouse-only sign-in.** The kiosk signs in the existing administrator password and grants full
  admin. A full on-screen keyboard covers password and local setup input: mouse/touch, masking,
  shift and symbols, no hover-only action, visible focus and large targets. No separate kiosk PIN,
  principal or credential is introduced now; a future PIN or limited principal is deferred and
  would need its own ADR with its security tradeoff.
- **Configurable idle timeout.** The kiosk admin idle timeout is an `appliance.yaml` field,
  provisionally `kiosk.idle_timeout`, default 15 minutes, range 1 minute to 12 hours, with the
  existing 12-hour absolute session cap retained. Only authenticated user interaction counts as
  activity; live playback, media traffic and background polling do not extend it. The field needs
  a schema migration and migration test when implemented; the exact name, format, default and
  range remain provisional under OQ-71.
- **Setup on the kiosk display.** While setup is incomplete, the kiosk display renders the setup
  QR, grouped token and short code. This has the same physical-access exposure as the current
  `/dev/tty1` console block. The block is never rendered by the network-facing UI, status, logs or
  support bundle, and it clears when setup completes. Network setup stays token-gated; the phone/QR
  path and the on-screen keyboard for local setup input remain available.
- **Accepted tradeoffs and boundaries.** Booting to live view exposes live cameras to anyone with
  physical access to the display without login; that is deliberate. The kiosk and its mouse-only
  sign-in do not replace the keyboard/console/SSH terminal escape hatch for a wedged session or a
  lost password. Kiosk failure must not block boot, recording or the web UI.

**Still open.** The owner decision does not choose the kiosk display and session stack
(cage/greetd/browser and OS user, [OQ-66](../open-questions.md#register)), the local loopback or
host endpoint and TLS certificate handling versus the existing 443 listener
([OQ-67](../open-questions.md#register)), the OS administrator, console, SSH and terminal escape
hatch and credential recovery ([OQ-68](../open-questions.md#register)), QEMU guest display and input
test capability ([OQ-69](../open-questions.md#register)), or the display and touch BOM
([OQ-70](../open-questions.md#register)). The idle-timeout field name, format, default and range
remain provisional in [OQ-71](../open-questions.md#register). The original Lift table above still
describes most of the work, except that the unauthenticated kiosk viewer does not get review or
event surfaces and the kiosk does not get a separate PIN or principal now.

**Next step.** Review and accept or amend
[ADR 0049](../adr/0049-kiosk-mode-authentication-and-boot-state.md), answer OQ-66 to OQ-71, and
add an implementation ticket only after the blocking stack, endpoint, recovery and test questions
are settled. No implementation is scheduled by this note; the implementation plan records the
proposed ADR and keeps kiosk implementation unscheduled until it is accepted.

## Update 2026-12-19: implementation landed

ADR 0049 was accepted and the kiosk implementation landed on 2026-12-19. The earlier owner-decision
section above is preserved as history; the current stack, schema field, tests and remaining
HIL/QEMU/recovery work are in
[the kiosk implementation note](2026-12-19-kiosk-mode-implementation.md). In short:

- `bitternd` serves the kiosk on the loopback TLS listener `127.0.0.1:8443` (`--kiosk-listen`),
  reusing the appliance certificate with loopback SANs and pinning only its SPKI hash in Chromium;
  the web 443 listener stays login-first.
- The kiosk runs `cage` and Chromium as the unprivileged `bittern-kiosk` user on tty1 under
  systemd/logind, skips without a connected DRM display, and is not a boot dependency.
- Schema version 5 adds `kiosk.idle_timeout` (whole minutes and hours, default `15m`, range `1m` to
  `12h`, with the 12-hour absolute cap retained) and `/ui/configuration` edits it.
- The authenticated tty2 escape hatch is `/usr/bin/bittern console-login`, which checks the existing
  administrator password and starts a root shell only after authentication.
- OQ-66, OQ-67 and OQ-71 are answered; OQ-68 remains partly open for Tailscale SSH policy and
  lost-password recovery (the OS administrator account and tunnel-only SSH model landed on
  2026-12-19 under [ADR 0050](../adr/0050-wireguard-remote-access-and-tunnel-only-ssh.md), see the
  [WireGuard implementation note](2026-12-19-wireguard-remote-access-implementation.md)), and
  OQ-69 and OQ-70 remain open for
  QEMU display/input capability and the display/touch BOM and HIL.
