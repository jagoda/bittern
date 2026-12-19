# 0050. WireGuard remote access and tunnel-only SSH

*The owner can opt in to one self-hosted WireGuard tunnel that carries key-only OpenSSH for a
dedicated root-equivalent `bittern-admin` account, with no SSH on the LAN, camera, or tailnet
interfaces.*

- Status: Accepted
- Date: 2026-12-19
- Deciders: project owner
- Related: [ADR-0006](./0006-declarative-config-and-renderer.md),
  [ADR-0007](./0007-mkosi-os-image-and-releases.md),
  [ADR-0009](./0009-remote-access-via-tailscale.md),
  [ADR-0010](./0010-security-and-privacy-posture.md),
  [ADR-0016](./0016-bittern-owns-frigate-config.md),
  [ADR-0017](./0017-reset-levels-and-decommissioning.md),
  [ADR-0022](./0022-community-functionality-ux-wins.md),
  [ADR-0036](./0036-update-bundles-deliver-subsystem-changes.md),
  [ADR-0042](./0042-declare-an-installer-compatibility-floor.md),
  [ADR-0048](./0048-owner-configuration-plane.md),
  [ADR-0049](./0049-kiosk-mode-authentication-and-boot-state.md),
  [architecture](../architecture.md), [open questions](../open-questions.md),
  [implementation plan](../plan/implementation-plan.md),
  [kiosk note](../notes/2026-11-15-kiosk-mode.md),
  [decision note](../notes/2026-12-19-wireguard-remote-access.md),
  [implementation note](../notes/2026-12-19-wireguard-remote-access-implementation.md)

## Context

[ADR 0009](./0009-remote-access-via-tailscale.md) makes Tailscale the default remote-access and
support path. It keeps the appliance outbound-only and rejects self-hosted WireGuard as the default
because key distribution, NAT traversal, and support tooling become the project's or owner's
problem. Some owners and sites still want a self-hosted path that does not depend on a third-party
coordination plane. That is a narrower requirement than replacing Tailscale: it is an explicit
opt-in, it accepts the key-management burden, and it adds no Tailscale dependency.

The beta preparation kit is transferred to the appliance and installed from a shell. The LAN has no
SSH listener by design ([ADR 0010](./0010-security-and-privacy-posture.md)), so a remote owner
without physical access cannot transfer the kit or run `sudo ./install.sh --dry-run` and
`sudo ./install.sh`. An opt-in tunnel with a key-only SSH service gives the owner that path without
opening SSH on the LAN, camera segment, or tailnet.

Local recovery already exists. The kiosk display and the authenticated tty2
`bittern console-login` escape hatch remain available
([ADR 0049](./0049-kiosk-mode-authentication-and-boot-state.md)), and
[ADR 0017](./0017-reset-levels-and-decommissioning.md) already regenerates SSH host keys on a
factory reset. [OQ-68](../open-questions.md#register) is partly open: the tty2 escape hatch uses the
existing appliance administrator password, while the Tailscale SSH policy conflict between ADR 0009
and BIT-022, lost-administrator-password recovery without erasing recordings, and hardware
verification are not settled. OQ-69 (QEMU display and input capability) and OQ-70 (display and
touch BOM) remain kiosk-specific open questions; they do not cover this path. This ADR does not
resolve those open parts, and it does not supersede ADR 0009.

The owner agreed this design on 2026-12-19 and implementation is proceeding under
[BIT-048](../plan/implementation-plan.md#bit-048-wireguard-remote-access-and-tunnel-only-ssh).
QEMU and hardware-in-the-loop verification have not been completed;
[OQ-72](../open-questions.md#register) tracks the verification scope. Existing devices need a new
installer kit or OS image because packages, the OS account, sudoers, and base system units are
outside the app bundle allowlist ([ADR 0036](./0036-update-bundles-deliver-subsystem-changes.md)).

## Decision

**1. An opt-in WireGuard tunnel is available and disabled by default.**

- One WireGuard interface (`wg0`) and one peer are supported in v1. Bittern uses the Linux WireGuard
  implementation and `wireguard-tools`; it adds no custom VPN, no coordination service, and no
  Tailscale dependency. Multi-peer, site-to-site routing, and a camera subnet route are deferred.
- The tunnel is off by default and is enabled only from the Bittern web configuration destination
  (`/ui/configuration`) under [ADR 0048](./0048-owner-configuration-plane.md). Disabled means no
  interface, listener, or firewall rule from this feature is active.
- The device initiates outbound UDP to the owner-supplied endpoint with a persistent keepalive so it
  can work behind NAT without an inbound port on `lan0`. The owner supplies the endpoint, tunnel
  address, peer public key, allowed IPs, keepalive, the interface private key, and an optional
  preshared key. The owner also configures the remote peer to route the appliance tunnel address;
  Bittern does not modify the remote client.
- The configuration form accepts structured fields and may accept a restricted `wg-quick` subset.
  Keys, CIDRs, and the endpoint (host or address and port) are validated before the apply. Any
  restricted `wg-quick` parser rejects command, save, DNS, and route-override directives, including
  `PostUp`, `PostDown`, `PreUp`, `PreDown`, `SaveConfig`, and `DNS`. Allowed IPs that claim the
  default route or overlap the appliance LAN and camera subnets are rejected. The parser never
  executes a directive.
- The WireGuard private key and optional preshared key live only in `/etc/bittern/secrets.yaml` at
  mode `0600`. They are not schema fields, are write-only in the form, and are never rendered into a
  config file, echoed after entry, logged, shown in status, included in a support bundle, or placed
  on a command line or temporary file. A privileged runtime helper reads the secret at service
  start and configures the interface without writing key material into generated output.
- Routing is isolated with a dedicated policy routing table and rules (or an equivalent fwmark
  mechanism). The WireGuard tunnel never replaces or captures the appliance default route on
  `lan0`, never joins the `cam0` camera segment, never changes local DNS or dnsmasq, and never
  interferes with recording traffic. The tunnel carries only traffic the policy rules explicitly
  select.
- WireGuard is not a boot dependency. Disabled, misconfigured, or failed tunnel state must not block
  boot, recording, the network UI, updates, or local recovery. Tunnel failure is reported in its
  own status and health fields and does not make the appliance fail.

**2. OpenSSH is available only through the WireGuard tunnel.**

- The OpenSSH server listens only on the WireGuard interface or address when the tunnel and SSH are
  enabled. It never listens on `lan0`, `cam0`, `tailscale0`, `0.0.0.0`, or `::`. There is no LAN,
  camera-segment, or tailnet SSH accept rule. This decision covers the OpenSSH server used by the
  WireGuard path; the Tailscale SSH policy conflict in OQ-68 remains open.
- Authentication is public-key only. Password authentication, keyboard-interactive authentication,
  and root login are disabled. Agent forwarding, X11 forwarding, and TCP forwarding are disabled.
  SFTP is enabled (`openssh-sftp-server`) for beta kit transfer, and `AllowUsers bittern-admin`
  limits login to the one OS account.
- A dedicated non-root operating-system account `bittern-admin` is created with `/bin/bash`, a home
  directory, and full passwordless sudo through the exact rule
  `bittern-admin ALL=(ALL:ALL) NOPASSWD: ALL`. The account is non-root, but possession of an
  authorized SSH key is root-equivalent. The owner can transfer the beta kit over SFTP and run
  `sudo ./install.sh --dry-run`, `sudo ./install.sh`, and a reboot. The UI copy and documentation
  state the root-equivalence explicitly.
- Authorized keys are managed only from the authenticated administrator web console. Each entry is
  validated as one OpenSSH public key, with no authorized-key options, and its SHA-256 fingerprint
  is shown. The authoritative `authorized_keys` file is root-owned and outside `bittern-admin`'s
  write access. It is updated atomically (temporary file in the same directory, `fsync`, rename,
  root ownership and mode) so removing a key blocks new sessions immediately. Existing established
  sessions are not retroactively terminated by a key removal.
- The SSH host-key SHA-256 fingerprint is shown in the web console for out-of-band verification.
  Host keys are generated for the appliance, and a factory reset removes and regenerates them with
  the rest of the identity and secrets ([ADR 0017](./0017-reset-levels-and-decommissioning.md));
  the reset also clears the authorized keys and remote-access configuration.
- The local kiosk/display and the tty2 `bittern console-login` escape hatch remain independent
  recovery paths. They do not depend on the WireGuard tunnel or `sshd`, and losing the tunnel or its
  keys does not remove them. Lost-administrator-password recovery remains open in OQ-68.

**3. Schema, packages, firewall, status, and delivery.**

- Schema version 6 adds the remote-access configuration: the WireGuard enable flag and public
  parameters (tunnel address, peer public key, endpoint, allowed IPs, persistent keepalive), the SSH
  enable flag, and the authorized public keys. A v5 to v6 migration defaults existing and older
  documents to disabled with no peer, no keys, and no authorized keys; older schema versions remain
  readable by the UI and CLI. The WireGuard private key and optional preshared key are not schema
  fields and live only in `/etc/bittern/secrets.yaml`.
- The `bittern-os` image and the installer kit add the Debian packages `wireguard-tools`,
  `openssh-server`, `openssh-sftp-server`, and `sudo`. The installer/image creates `bittern-admin`
  with `/bin/bash` and its home, installs the sudoers rule, creates the root-owned authorized-keys
  location, and installs the OpenSSH and WireGuard units without enabling a default OpenSSH
  listener. Fresh and upgraded devices must not leave `ssh.service` listening on `0.0.0.0` or `::`
  before the owner configures the tunnel.
- Status and health report the WireGuard enabled/configured state, interface state, last handshake
  or redacted failure, and the SSH enabled/configured state, tunnel-only listener state, host-key
  fingerprint, and authorized-key count and fingerprints. They never include the private key,
  preshared key, key material, or unredacted errors.
- The nftables ruleset keeps default deny for input and forward. It admits TCP 22 on `wg0` only
  while the tunnel and SSH are enabled, admits no SSH on `lan0`, `cam0`, or `tailscale0`, and adds
  no other inbound service on `wg0` in v1. There is no forwarding between `wg0` and `lan0` or
  `cam0`. WireGuard return traffic uses the existing outbound/established flow and opens no public
  inbound port.
- Delivery to existing devices requires a new installer kit or `bittern-os` image, not an app-only
  update. The app bundle cannot install Debian packages, create the OS account, write sudoers or
  host keys, or install base system units under
  [ADR 0036](./0036-update-bundles-deliver-subsystem-changes.md). Once the
  [ADR 0007](./0007-mkosi-os-image-and-releases.md) and
  [ADR 0008](./0008-updates-rollback-and-reset.md) OS image update path exists, it is the intended
  delivery path for these changes. The installer compatibility floor and release kit rules apply to
  the kit that carries them ([ADR 0042](./0042-declare-an-installer-compatibility-floor.md)).

This ADR does not supersede any accepted ADR. ADR 0009 remains the default remote-access and support
decision; WireGuard is an opt-in, default-off alternative for owners who accept key distribution and
NAT responsibility. ADR 0009's rejection of self-hosted WireGuard as the default still stands.

Out of scope for v1: multiple peers, site-to-site routing, a camera subnet route, managing the
remote peer's configuration, exposing the Bittern web UI or Frigate UI over `wg0`, and resolving the
Tailscale SSH policy conflict or lost-administrator-password recovery in OQ-68.

## Consequences

### Positive

- A self-hosted remote-access option works behind NAT without a public inbound port, a port forward,
  or a Tailscale dependency, and it remains off until the owner enables it.
- The owner can transfer the beta kit and run the installer over an encrypted tunnel without
  enabling SSH on the LAN or breaking camera isolation.
- The SSH surface is narrow and explicit: key-only, tunnel-only, no root or password login, no
  forwarding, one named account, immediate key removal for new sessions, and a verifiable host-key
  fingerprint.
- WireGuard keys stay in the existing mode 0600 secrets store, and route isolation keeps the tunnel
  from hijacking the default route, DNS, recording, or camera traffic.
- The existing kiosk, tty2 console escape hatch, and factory reset remain independent recovery
  paths.

### Negative / costs

- Possession of an authorized SSH key is root-equivalent because `bittern-admin` has full
  passwordless sudo. A copied key or compromised owner laptop gives full control of the appliance;
  the product must state this risk rather than present the account as lower privilege.
- WireGuard adds secret-handling code and tests: the helper must read the private and preshared
  keys without rendering, echoing, logging, or leaking them to status, support bundles, command
  lines, or temporary files. Key loss requires local recovery or a new configuration.
- OpenSSH adds a root-level network daemon and package-update obligation. A mistake in the bind
  address, sshd configuration, or nftables rule could expose SSH beyond the tunnel or widen the
  attack surface; tests must prove the listener and firewall boundaries.
- WireGuard configuration errors can cut the only remote path. A wrong endpoint, peer key, NAT
  behavior, allowed IP, or missing route on the remote client leaves the owner dependent on the
  local kiosk or tty2 escape hatch. The tunnel is never a boot dependency, and failure is reported
  without blocking recording, UI, or updates.
- One peer and one interface limit v1 to a single owner path. Multi-peer and site-to-site use need a
  later ADR, and the user must route the appliance tunnel address on the remote side.
- Existing devices cannot get this through the app update loop. They need a new installer kit or
  OS image, and the future OS image update path is the long-term delivery mechanism. Until then,
  field rollout is slower than an app bundle.
- QEMU and HIL evidence is still missing for the handshake, NAT path, route isolation, firewall
  boundary, kit transfer, and recovery cases; OQ-72 owns the verification scope.

### Follow-ups

- Implement
  [BIT-048](../plan/implementation-plan.md#bit-048-wireguard-remote-access-and-tunnel-only-ssh):
  schema version 6 and the v5 to v6 migration, validation, renderer, runtime helper, systemd units,
  config screen, authorized-key manager, fingerprints, status and health, nftables rules, installer
  kit, image packages, account, sudoers, and cleanup/reset integration.
- Add tests for rejected directives and unsafe route or DNS overrides, invalid keys/CIDRs/endpoints,
  secrets absent from `appliance.yaml`, rendered files, logs, status, support bundle, command lines,
  and temporary files, and failed or disabled tunnels not blocking boot, recording, UI, or updates.
- Add tests for the listener bound only to the WireGuard interface, no SSH on LAN, camera, or
  tailnet interfaces, key-only auth and disabled forwarding, SFTP, the sudoers rule, atomic
  authorized-key addition and removal, immediate new-session rejection, host-key fingerprint
  display, and factory reset host-key regeneration.
- Prove the beta kit flow over the tunnel: SFTP transfer, `sudo ./install.sh --dry-run`,
  `sudo ./install.sh`, and reboot, with the beta kit and new image. Do not claim QEMU or HIL success
  until the runs are recorded.
- Answer [OQ-72](../open-questions.md#register) for the QEMU and HIL verification scope, and revisit
  [OQ-68](../open-questions.md#register) when the Tailscale SSH policy conflict and
  lost-administrator-password recovery are settled.
- Document the new installer kit/image requirement for existing devices and the future OS image
  update path; keep the installer compatibility floor and release notes aligned.

## Alternatives considered

- **Keep Tailscale as the only remote path.** This is the status quo under ADR 0009 and still the
  default support model, but it does not meet the requirement for a self-hosted option with no
  coordination-plane dependency. It remains rejected only as the sole path, not as the default.
- **Enable OpenSSH on `lan0`, `tailscale0`, or `0.0.0.0`.** Rejected: the house LAN is only
  partially trusted, camera isolation must not be weakened, and an all-interface listener would
  expose SSH beyond the owner's tunnel. Tunnel-only binding keeps the rule narrow and testable.
- **Password SSH, root login, or keyboard-interactive authentication.** Rejected: password and
  keyboard-interactive auth add brute-force and credential-reuse risk, and root login removes the
  named-account boundary. Key-only auth on the tunnel is the smaller surface.
- **Allow agent, X11, or TCP forwarding.** Rejected: forwarding turns the tunnel into a general
  pivot and bypasses the intended no-forwarding boundary. SFTP plus the shell covers kit transfer
  and installation.
- **A restricted account with no sudo, or a separate sudo password.** Rejected: the installer needs
  root privileges from the tunnel, and a separate OS password would create another credential to
  manage. `bittern-admin` with NOPASSWD sudo is explicitly root-equivalent, which is easier to
  explain honestly than a weak half-admin boundary.
- **Use `wg-quick` directly with arbitrary shell hooks or DNS/route overrides.** Rejected:
  `PostUp`, `PostDown`, `PreUp`, `PreDown`, `SaveConfig`, DNS, and route overrides execute or apply
  root-level behavior outside Bittern's validation and can hijack the default route or break local
  DNS. A restricted subset plus policy routing is the bounded alternative.
- **Use the kernel interface without policy routing and let `wg-quick` install routes.** Rejected:
  the appliance has a carefully isolated dual-NIC layout; a WireGuard route must not replace the
  `lan0` default route, leak into `cam0`, or alter recording traffic.
- **Rewrite the host-network path or put SSH in Tailscale SSH only.** Rejected for this decision:
  a separate admin account and host package would still be needed, and the 0009 versus BIT-022
  Tailscale SSH policy conflict remains open. Tailscale SSH does not provide the no-dependency
  self-hosted path requested here.
- **Support multiple peers and site-to-site routing now.** Rejected: v1 needs one owner path for
  kit transfer and administration. Multi-peer and site-to-site routing widen routing, ACL, and
  support complexity and need their own decision.
- **Deliver the feature through the app bundle.** Rejected: packages, OS accounts, sudoers, host
  keys, and base system units are outside the ADR 0036 bundle allowlist. Existing devices require a
  new installer kit or image.

## References

- [ADR-0006: declarative config and renderer](./0006-declarative-config-and-renderer.md)
- [ADR-0007: mkosi OS image and releases](./0007-mkosi-os-image-and-releases.md)
- [ADR-0009: remote access via Tailscale](./0009-remote-access-via-tailscale.md)
- [ADR-0010: security and privacy posture](./0010-security-and-privacy-posture.md)
- [ADR-0016: Bittern owns the control surface and the Frigate config](./0016-bittern-owns-frigate-config.md)
- [ADR-0017: reset levels and decommissioning](./0017-reset-levels-and-decommissioning.md)
- [ADR-0022: community functionality, UX wins](./0022-community-functionality-ux-wins.md)
- [ADR-0036: update bundles deliver subsystem changes through the fixed helper](./0036-update-bundles-deliver-subsystem-changes.md)
- [ADR-0042: declare an installer compatibility floor](./0042-declare-an-installer-compatibility-floor.md)
- [ADR-0048: owner configuration plane](./0048-owner-configuration-plane.md)
- [ADR-0049: kiosk mode authentication and boot state](./0049-kiosk-mode-authentication-and-boot-state.md)
- [Architecture](../architecture.md)
- [Open questions](../open-questions.md): OQ-68, OQ-69, OQ-70, and OQ-72
- [Implementation plan: BIT-048](../plan/implementation-plan.md#bit-048-wireguard-remote-access-and-tunnel-only-ssh)
- [Kiosk and escape-hatch note](../notes/2026-11-15-kiosk-mode.md)
- [WireGuard remote-access decision note](../notes/2026-12-19-wireguard-remote-access.md)
- [WireGuard remote-access implementation note](../notes/2026-12-19-wireguard-remote-access-implementation.md)
- WireGuard documentation: <https://www.wireguard.com/quickstart/>
- `wg-quick` man page: <https://git.zx2c4.com/wireguard-tools/about/doc/wg-quick.8/>
- OpenSSH `sshd_config`: <https://man.openbsd.org/sshd_config>
- OpenSSH `authorized_keys`: <https://man.openbsd.org/sshd.8#AUTHORIZED_KEYS_FILE_FORMAT>
- Debian packages: <https://packages.debian.org/>
