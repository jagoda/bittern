# WireGuard remote access and tunnel-only SSH

- Date: 2026-12-19
- Status: decision recorded in
  [ADR 0050](../adr/0050-wireguard-remote-access-and-tunnel-only-ssh.md); implementation landed on
  2026-12-19, see [the implementation note](2026-12-19-wireguard-remote-access-implementation.md).
  The original decision change was documentation only and is kept below. No QEMU or HIL
  verification has been run.
- Type: `PLAN` and `security`.
- Scope: one ADR, the ADR index, open questions OQ-68 and OQ-72, architecture, implementation plan,
  and the WireGuard/SSH decision note.
- Related: [ADR 0009](../adr/0009-remote-access-via-tailscale.md),
  [ADR 0010](../adr/0010-security-and-privacy-posture.md),
  [ADR 0017](../adr/0017-reset-levels-and-decommissioning.md),
  [ADR 0036](../adr/0036-update-bundles-deliver-subsystem-changes.md),
  [ADR 0048](../adr/0048-owner-configuration-plane.md),
  [ADR 0049](../adr/0049-kiosk-mode-authentication-and-boot-state.md),
  [OQ-68](../open-questions.md#register), [OQ-72](../open-questions.md#register),
  [kiosk note](2026-11-15-kiosk-mode.md), [architecture](../architecture.md).

## Decision

The owner agreed on 2026-12-19 to an opt-in, default-disabled WireGuard remote-access path with
tunnel-only SSH, recorded as Accepted in
[ADR 0050](../adr/0050-wireguard-remote-access-and-tunnel-only-ssh.md). Tailscale remains the
accepted remote-access and support decision from
[ADR 0009](../adr/0009-remote-access-via-tailscale.md); this path is a self-hosted alternative with
no Tailscale dependency and does not supersede it.

- One WireGuard interface (`wg0`) and one peer in v1. The device initiates outbound UDP to the
  owner-supplied endpoint with persistent keepalive, so it works behind NAT without a LAN inbound
  port. The owner configures it on `/ui/configuration` with structured fields and/or a restricted
  `wg-quick` subset. Command, save, DNS and route-override directives are rejected, including
  `PostUp`, `PostDown`, `PreUp`, `PreDown`, `SaveConfig`, and `DNS`. Keys, CIDRs and the endpoint
  are validated.
- The WireGuard private key and optional preshared key live only in `/etc/bittern/secrets.yaml` at
  mode 0600 and are never rendered, echoed, logged, or included in status or a support bundle. The
  runtime helper reads them at service start. A dedicated policy routing table and rules keep the
  tunnel from replacing the `lan0` default route or breaking `cam0`, recording, DNS or the network
  UI. A disabled or failed tunnel is not a boot dependency.
- OpenSSH listens only on the WireGuard address or interface, never on `lan0`, `cam0`,
  `tailscale0`, `0.0.0.0` or `::`. Authentication is public-key only: no password,
  keyboard-interactive or root login; no agent, X11 or TCP forwarding; SFTP enabled for beta kit
  transfer; `AllowUsers bittern-admin`.
- `bittern-admin` is a non-root OS account with `/bin/bash`, a home directory and
  `bittern-admin ALL=(ALL:ALL) NOPASSWD: ALL`. Possession of an authorized key is root-equivalent,
  and the UI and documentation state that. Authorized keys are managed only from the authenticated
  web console, validated as OpenSSH public keys, shown with SHA-256 fingerprints, and written to a
  root-owned authoritative file atomically so removal blocks new sessions immediately. The host-key
  fingerprint is shown for verification, and factory reset regenerates host keys.
- Schema version 6 adds the remote-access configuration and a v5 to v6 migration defaulting to
  disabled with no peer or keys. Packages `wireguard-tools`, `openssh-server`,
  `openssh-sftp-server` and `sudo` land in the installer kit and `bittern-os` image. The installer
  and image create the account, sudoers rule and units and disable the default OpenSSH listener
  until configured. Status and health report WireGuard and SSH state without secrets. nftables
  admits TCP 22 on `wg0` only while enabled and never accepts SSH on LAN, camera or tailnet
  interfaces.
- Delivery to existing devices requires a new installer kit or image, not an app-only update.
  Packages, OS accounts, sudoers, host keys and base system units are outside the
  [ADR 0036](../adr/0036-update-bundles-deliver-subsystem-changes.md) bundle allowlist. The future
  OS image update loop is the intended delivery path once it exists.
- The local kiosk/display and tty2 `bittern console-login` escape hatch remain independent recovery
  paths. A broken or lost tunnel never removes local recovery.

## Tradeoffs and findings

| Finding | Consequence | Destination |
| --- | --- | --- |
| Key possession is root-equivalent through NOPASSWD sudo. | A stolen key or owner laptop compromises the appliance. The UI copy must say so plainly rather than imply the account is lower privilege. | ADR 0050, BIT-048 UI copy and tests |
| WireGuard keys are new secret material. | The helper must read them without writing rendered files, process arguments, logs, status or support bundles; secret scanners and tests are required. | ADR 0050, BIT-048 |
| Tunnel-only SSH still adds an OpenSSH daemon and package lifecycle. | A bad bind, sshd option or nftables rule could expose SSH beyond `wg0`; listener, firewall and forwarding tests are required. | ADR 0050, BIT-048 |
| WireGuard configuration errors can cut the only remote path. | Wrong endpoint, peer key, allowed IP, NAT behavior or missing client route forces local recovery through the kiosk or tty2 escape hatch. The tunnel must never block boot, recording, UI or updates. | ADR 0050, BIT-048, OQ-72 |
| One peer and one interface only. | Multi-peer and site-to-site routing are deferred to a later ADR; the owner must route the appliance tunnel address on the remote peer. | ADR 0050 |
| Packages and base units cannot ride the app bundle. | Existing devices need a new kit or image; field rollout cannot be an app-only update. | ADR 0050, BIT-048, ADR 0036, ADR 0042 |
| Local recovery must stay independent. | Kiosk display and tty2 `bittern console-login` remain usable if WireGuard or `sshd` fails, and factory reset regenerates host keys. | ADR 0049, ADR 0050, ADR 0017 |

## Still open

- **OQ-68** remains partly open. The `bittern-admin` and tunnel-only OpenSSH model for the WireGuard
  path is decided, and the tty2 console escape already exists. The Tailscale SSH policy conflict
  between [ADR 0009](../adr/0009-remote-access-via-tailscale.md) and BIT-022,
  lost-administrator-password recovery without erasing recordings, and real-hardware verification
  remain unsettled.
- **OQ-72** is new and tracks QEMU and HIL verification scope for WireGuard and tunnel-only SSH:
  handshake behind NAT, listener and firewall boundaries, route isolation, secret redaction,
  disabled or failed tunnel behavior, authorized-key removal, host-key reset, and transfer plus
  install of the beta kit over the tunnel. It does not duplicate OQ-69 or OQ-70, which cover the
  kiosk display/input and BOM.
- At the time of the decision change, no code, tests, image or packaging files were changed and
  implementation was proceeding in parallel under BIT-048. The implementation update below records
  what landed; do not claim QEMU or HIL verification until the runs are recorded.

## Implementation update (2026-12-19)

[BIT-048](../plan/implementation-plan.md#bit-048-wireguard-remote-access-and-tunnel-only-ssh)
implementation landed in the image/packaging slice (merged as `2f22e70`) and the core slice (merged
as `faccee2`). Schema version 6 and the v5 to v6 migration, the strict WireGuard validation and
paste parser, the `bittern wireguard up|down|status` helper with policy table `51820`, the
tunnel-only sshd and `ssh.service` drop-ins, root-owned atomic authorized keys with fingerprints and
audit, the wg0-only nftables rule, the `bittern-admin` account and sudoers, default-off SSH in the
installer, and the `/ui/configuration` remote-access and key-management surface are implemented.
The decision and tradeoffs above are unchanged. See
[the implementation note](2026-12-19-wireguard-remote-access-implementation.md) for the shipped
detail and test evidence.

Still open after implementation: QEMU and HIL verification in
[OQ-72](../open-questions.md#register), the Tailscale SSH policy conflict and
lost-administrator-password recovery in [OQ-68](../open-questions.md#register), wiring the
factory-reset host-key regeneration and authorized-key clearing helpers into the BIT-010 reset
transaction, and shipping the OS pieces to existing devices through a new kit or image.

## Next step

Run and record the QEMU and HIL verification evidence against OQ-72, including the beta kit flow
over SFTP with `sudo ./install.sh --dry-run`, `sudo ./install.sh` and reboot. Wire the reset helpers
into BIT-010 and revisit OQ-68 when the Tailscale SSH policy and lost-password recovery paths are
settled.
