# WireGuard remote access and tunnel-only SSH implementation

- Date: 2026-12-19
- Status: landed. [ADR 0050](../adr/0050-wireguard-remote-access-and-tunnel-only-ssh.md) is accepted
  and implemented. The image and packaging slice merged as `2f22e70` (`6bff7ba`), and the core slice
  merged as `faccee2` (`5a6307f`, `88f625f`, `492f79d`). No QEMU or HIL run is recorded yet;
  [OQ-72](../open-questions.md#register) remains open.
- Scope: schema version 6 and the v5 to v6 migration, WireGuard validation and runtime helper,
  tunnel-only SSH and authorized keys, status, the configuration UI, installer and image
  prerequisites, cleanup, tests, and the affected docs.
- Related: [ADR 0050](../adr/0050-wireguard-remote-access-and-tunnel-only-ssh.md),
  [the decision note](2026-12-19-wireguard-remote-access.md),
  [OQ-68](../open-questions.md#register), [OQ-72](../open-questions.md#register),
  [BIT-048](../plan/implementation-plan.md#bit-048-wireguard-remote-access-and-tunnel-only-ssh),
  [architecture](../architecture.md), [status contract](../status.md),
  [schema README](../../schema/README.md), [agent README](../../agent/README.md),
  [UI README](../../ui/README.md), [image README](../../image/README.md),
  [packaging README](../../packaging/README-beta-kit.md).

The owner accepted the WireGuard remote-access and tunnel-only SSH design in ADR 0050 on 2026-12-19.
The implementation landed in two merged slices after the ADR: the image and packaging prerequisites
(`6bff7ba`, merged as `2f22e70`) and the core schema, runtime, renderer, status, UI and test work
(`5a6307f`, `88f625f` and `492f79d`, merged as `faccee2`).

## What landed

| Area | Landed implementation |
| --- | --- |
| Schema and migration | Schema version 6 adds the required `remote_access` block: `remote_access.wireguard` carries `enabled`, `address`, `peer_public_key`, `endpoint`, `allowed_ips`, `persistent_keepalive` and the `preshared_key` presence flag; `remote_access.ssh` carries `enabled` and `authorized_keys`. The v5 to v6 migration defaults both features to disabled with no peer, no keys and an empty authorized-key list; v1 to v5 documents remain readable and migrate through the chain. Frozen v5 schema, examples, golden migration fixtures and schema fixtures cover valid enabled/default documents and invalid missing fields, malformed keys, endpoint ports, host bits, default routes, `lan0`/`cam0` overlap, SSH without WireGuard, authorized-key options and duplicate fingerprints. The Python reference validator and the Go product validator assert the same paths and rules. |
| Validation and restricted paste parser | `agent/internal/wireguard` validates 32-byte base64 keys, tunnel addresses, `host:port` endpoints, canonical allowed CIDRs and default-route or `lan0`/`cam0` overlap rejection. The UI paste field accepts one `[Interface]` and one `[Peer]` with only safe fields; it rejects `PreUp`, `PostUp`, `PreDown`, `PostDown`, `SaveConfig`, `DNS`, `Table`, `MTU`, `ListenPort`, unknown directives or sections, duplicate directives, multiple peers and malformed values. It never executes a directive, never shows pasted text again and never echoes a key in an error. |
| Secrets boundary | The WireGuard private key and optional preshared key live only under `remote_access.wireguard.private_key` and `remote_access.wireguard.preshared_key` in `/etc/bittern/secrets.yaml` at mode 0600. The secrets writer preserves unrelated keys and comments, writes atomically and rejects invalid keys without echoing them. The keys are never schema fields, rendered files, logs, command arguments, temporary files or status output. The UI fields are write-only and mark saved keys; apply registers the values with the redactor and secret redactor, validates their presence before any live write, and forces a `bittern-wireguard.service` restart when a key rotates. |
| Runtime helper and route isolation | `bittern wireguard up\|down\|status` is the privileged helper used by `bittern-wireguard.service`. It reads the secrets at service start and passes them to `wg setconf wg0 /dev/stdin` over a pipe. `up` creates `wg0`, assigns the tunnel address, adds allowed-IP routes only to policy table `51820` and adds a source-scoped rule (`from <tunnel address> lookup 51820`); it never changes the main default route or DNS. Any failed step tears down the partial interface, table and rules, and `down` is idempotent. `status` uses `ip -o link show` and `wg show wg0 latest-handshakes` rather than `wg dump` and redacts key material from command errors. The unit is not a boot dependency: recording, the UI and updates do not require it, and it deliberately leaves `ProtectKernelModules` off so `ip link add type wireguard` can autoload the module. |
| Rendered units and OpenSSH contract | The renderer emits `systemd/bittern-wireguard.service` only while WireGuard is enabled, and emits `ssh/sshd_config.d/00-bittern-remote-access.conf` and `systemd/ssh.service.d/bittern-remote-access.conf` only while both WireGuard and SSH are enabled. The drop-in requires, binds to and orders after the tunnel; apply starts the tunnel before `ssh.service` and stops and disables SSH before the tunnel on disable. The sshd fragment listens on the tunnel address only with `Port 22`, public-key authentication only, no password, keyboard-interactive, empty-password or root login, `AllowUsers bittern-admin`, `DenyUsers root`, the root-owned authorized-keys path, strict modes, no agent, TCP, stream-local or X11 forwarding, `DisableForwarding yes`, no tunnel or gateway ports, no user environment, `MaxAuthTries 3`, `LoginGraceTime 30` and SFTP via `/usr/lib/openssh/sftp-server`. Apply runs `sshd -t -f` on the rendered fragment when `sshd` is installed. |
| Authorized keys, fingerprints and audit | The web console adds and removes one validated OpenSSH public key at a time; supported types are `ssh-ed25519`, `ecdsa-sha2-nistp256/384/521` and `ssh-rsa` of 2048 to 16384 bits, with authorized-key options and certificates rejected. Keys are canonicalized, duplicates are rejected by SHA-256 fingerprint, and the authoritative `/etc/bittern/ssh/authorized_keys` file is root-owned and replaced atomically by apply at mode 0644, so removal blocks new sessions while existing sessions remain. Add and remove routes require the administrator session and CSRF token and are denied to the kiosk viewer. Each change appends a fingerprint-only JSON record to `<state-root>/ssh/audit.log` at mode 0600 with the action, fingerprint, key type and comment, never the raw key blob. The host-key SHA-256 fingerprint appears in the configuration page and status. `sshkeys.ClearAuthorizedKeys` and `sshkeys.RegenerateHostKeys` exist and are unit-tested for the factory-reset path, but they are not wired into the BIT-010 reset transaction yet. |
| Firewall | The nftables template admits `iifname "wg0" tcp dport 22 accept` only while WireGuard and SSH are both enabled. There is no SSH accept on `lan0`, `cam0`, `tailscale0` or a wildcard address, no forwarding between `wg0` and the LAN or camera segment, and no new inbound service on `wg0`. WireGuard return traffic uses the existing outbound/established flow and opens no inbound UDP port. |
| Configuration UI and status | `/ui/configuration` edits the public WireGuard fields, the write-only private and preshared keys with saved markers and explicit removal, the strict paste subset, the SSH enable flag, the host-key fingerprint and the authorized-keys card. Copy states that an added key signs in as `bittern-admin` with full administrator sudo. Authorized key changes go through the one applier and apply transaction. The `remote_access` status section reports configured and enabled state, `wg0`, interface state, last handshake, public peer/endpoint, redacted error, SSH configured/enabled state, tunnel-only listener state, host-key fingerprint, and authorized-key count and fingerprints. The probe treats a wildcard or any second port 22 listener as not tunnel-only. Disabled state is `ok`; a tunnel or SSH failure degrades only this section and never blocks boot, recording, the UI or updates. |
| Packages, account and installer | `wireguard-tools`, `openssh-server`, `openssh-sftp-server` and `sudo` are in both the image package list and `install.sh`. The installer creates the locked-password non-root `bittern-admin` account with `/bin/bash`, `/home/bittern-admin` mode 0700 and the `sudo` group, creates root-owned `/etc/bittern/ssh` mode 0750, installs and validates with `visudo -cf` the root-owned 0440 `/etc/sudoers.d/bittern-admin` rule `bittern-admin ALL=(ALL:ALL) NOPASSWD: ALL`, ensures persistent host keys under `/etc/ssh` with private keys 0600 root-owned, and disables and stops `ssh.service` and `ssh.socket` without masking them. No default SSH listener runs before the owner configures the tunnel. The cleanup script removes the units, drop-ins, `bittern-admin` account, home, sysusers/tmpfiles and sudoers entries, and `/etc/bittern` including authorized keys, stops and disables the SSH units without masking, and leaves host keys and unrelated sshd or `ssh.service.d` configuration for review. The QEMU firstboot scenario carries installer assertions for these prerequisites and uses its own harness-only sshd on port 2222. |
| Delivery | Packages, the OS account, sudoers, host keys and base system units are outside the app bundle allowlist in ADR 0036. Existing devices need a new beta kit or `bittern-os` image; an app-only update cannot deliver these pieces. The future OS image update loop is the intended delivery path once it exists. |

## Tests and checks

- Schema and migration: `tests/schema/cases.json` and `tests/schema/fixtures/` cover valid v6
  remote-access enabled/default documents and the invalid fixtures. `TestMigrationV5ToV6Golden`,
  `TestMigrationLeavesV6Unchanged`, `TestVersionOneAndTwoDocumentsStillLoad` and
  `TestValidatorParityWithReference` cover the migration and validator parity; `make schema` runs
  the reference suite.
- Parser and secrets: `agent/internal/wireguard/wireguard_test.go` covers key, endpoint, CIDR and
  paste-subset acceptance and rejection; `agent/internal/secrets/wireguard_test.go` covers atomic
  mode 0600 updates, preservation of unrelated secrets and no key echo on invalid input.
- Helper and CLI: `agent/internal/wgctl/wgctl_test.go` covers stdin-only `wg setconf`, policy table
  `51820` routes and source-scoped rules, no main-table or DNS commands, partial-state teardown,
  idempotent `down`, status without `wg dump`, secret redaction in errors, and rejection of a
  missing secret or default route. `agent/cmd/bittern/wireguard_test.go` covers disabled status/up,
  missing secrets, usage and status output.
- Rendering, apply and keys: `agent/internal/render/remote_access_test.go` covers disabled output,
  enabled tunnel-only SSH and firewall rules, and no secrets in any rendered file.
  `agent/internal/apply/remote_access_test.go` covers atomic root-owned authorized-key writes,
  `sshd -t` checking, disable teardown and unit ordering, missing-secret refusal before live writes,
  rollback and staged rollback restoration. `agent/internal/sshkeys/keys_test.go` covers key
  parsing, canonical rendering, duplicate rejection, fingerprinting, host-key fingerprint, audit
  records without the key blob, and the clear/regenerate reset helpers.
- Status: `agent/internal/status/remote_access_test.go` covers reported tunnel and SSH state without
  secrets, disabled state as not a fault, failure degrading only the section, and the probe
  rejecting a wildcard listener beside the tunnel listener.
- UI: `agent/internal/ui/remote_access_test.go` covers the configuration form without echoed
  secrets, structured and paste submissions, write-only key retention and rotation, key add/remove
  with audit records, CSRF and kiosk denial, atomic authorized-key writes through apply, forced
  tunnel restart on key rotation, and redaction on apply errors. The opt-in browser check's fixture
  enables remote access and captures `/ui/configuration` at all four widths; there is no dedicated
  remote-access interaction browser case.
- Packaging and cleanup: `tests/packaging/test_packaging.py` covers matching package lists,
  installer command/path checks, sysusers/tmpfiles/sudoers sources, default-off SSH, cleanup
  coverage and docs; `tests/cleanup/test_cleanup.py` covers idempotent removal of the account,
  drop-ins and authorized keys while leaving host keys and unrelated configuration;
  `tests/checks/unit_enablement.py` tracks conditional `ssh.service` and `bittern-wireguard.service`
  handling. `tests/qemu/run.py` firstboot includes the install-path assertions, but no QEMU run
  for this implementation is recorded in this change.
- Documentation pass: `make link-check`, `make style-check`, `make design-check`, `git diff --check`
  and `make check` were run on 2026-12-19. QEMU and HIL runs were not run.

## Remaining work

- **QEMU and HIL verification (OQ-72).** No QEMU or HIL run has verified a real kernel WireGuard
  handshake behind NAT, the route isolation against the live `lan0` default route, `cam0` DNS and
  recording, the live listener and nftables boundary, disabled or failed tunnel non-blocking
  behavior, SFTP transfer plus `sudo ./install.sh --dry-run`, `sudo ./install.sh` and reboot over
  the tunnel, immediate new-session rejection after key removal, host-key regeneration after
  factory reset, or the local recovery paths with a broken tunnel. The automated tests above are
  the current evidence; OQ-72 owns the remaining matrix.
- **Factory reset wiring.** `sshkeys.ClearAuthorizedKeys` and `sshkeys.RegenerateHostKeys` exist and
  are unit-tested, but the BIT-010 reset transaction does not exist yet, so factory reset does not
  yet regenerate host keys or clear authorized keys. This remains a design requirement in ADR 0017
  and ADR 0050.
- **OQ-68 remains partly open.** The `bittern-admin` account and tunnel-only OpenSSH model are
  implemented, and the tty2 console escape already exists. The Tailscale SSH policy conflict between
  ADR 0009 and BIT-022, lost-administrator-password recovery without erasing recordings, and
  real-hardware recovery verification remain open.
- **Existing devices.** A new beta kit or `bittern-os` image is required to add packages, the OS
  account, sudoers, host keys and base units; an app-only update cannot deliver them.
