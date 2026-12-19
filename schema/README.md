# schema

`schema/` owns the JSON Schema for `appliance.yaml`, the device configuration file. The schema
defines the version field, the shape of every section, allowed values, and the contract between the
UI, CLI, renderer, and fleet bundles. Schema versions and migrations live here, with examples used by
tests and documentation.

Status: schema version 6 is current, with a four-camera example, a POC example, a reference validator,
the Go product validator in `agent/internal/config`, and pure v1 to v2, v2 to v3, v3 to v4, v4 to v5
and v5 to v6 migrations. Version 1, version 2, version 3, version 4 and version 5 documents are
migrated to version 6 before validation. Version 4 adds the owner configuration plane: recording
mode and capture window, automatic camera management, and global object detection. Version 5 adds the
kiosk admin idle timeout, `kiosk.idle_timeout`, with the 15 minute default and 1 minute to 12 hour
range recorded in [OQ-71](../docs/open-questions.md#register). Version 6 adds opt-in remote access:
one WireGuard interface and peer, the tunnel-only SSH enable flag, and the authorized public keys;
it landed on 2026-12-19; see the
[implementation note](../docs/notes/2026-12-19-wireguard-remote-access-implementation.md). The
daemon, apply pipeline, and UI are implemented at the skeleton level described in the component
READMEs.

## Files

| Path | Purpose |
| --- | --- |
| `appliance.schema.json` | JSON Schema draft 2020-12 for `appliance.yaml` version 6 |
| `versions/v1/appliance.schema.json` | Frozen version 1 schema kept for migration fixtures and old documents |
| `versions/v2/appliance.schema.json` | Frozen version 2 schema kept for migration fixtures and old documents |
| `versions/v3/appliance.schema.json` | Frozen version 3 schema kept for migration fixtures and old documents |
| `versions/v4/appliance.schema.json` | Frozen version 4 schema kept for migration fixtures and old documents |
| `versions/v5/appliance.schema.json` | Frozen version 5 schema kept for migration fixtures and old documents |
| `examples/four-cameras.yaml` | Valid version 6 example with four cameras, the owner plane, the kiosk policy, remote-access defaults, and a local recording mount point |
| `examples/poc-gk41.yaml` | Valid version 6 POC profile with NIC matches, a recording member, detector fields, the kiosk policy, and remote-access defaults |
| `validation.md` | Validator contract, structural and semantic rules, migration contract |
| [migrations/README.md](migrations/README.md) | Version 1 to version 2, version 2 to version 3, version 3 to version 4, version 4 to version 5, and version 5 to version 6 migration rules, fixtures, and tests |

## Contract

- `appliance.yaml` is the single source of truth for device configuration, as decided in
  [ADR 0006](../docs/adr/0006-declarative-config-and-renderer.md).
- `schema_version` is a required integer and version 6 is current. A version 1, version 2, version 3,
  version 4 or version 5 document is migrated to version 6 before validation and is never accepted as
  a version 6 document without that migration. A missing, older, or newer version is rejected; it is
  never guessed or migrated implicitly. Frozen schemas under `versions/` are not part of the live
  check; they exist only to validate migration inputs.
- Unknown keys are rejected at every level. Adding a setting requires a schema change, documentation,
  a migration if the version changes, and a test.
- Defaults are annotations in the schema and defaults for the UI and agent when they create a new
  document. JSON Schema validation does not insert them, so required fields must still be present.
- Secrets never appear in this document. On a device, secrets live in `/etc/bittern/secrets.yaml`
  with mode 0600, and camera entries reference a key there through `credentials_ref`. The referenced
  value is a complete RTSP URL, not a username or password, and the renderer passes it to Frigate
  through environment substitution. This is the hard rule in [AGENTS.md](../AGENTS.md): never commit
  a secret, never print one, and never render a file that contains one. WireGuard private keys and
  optional preshared keys live under `remote_access.wireguard` in `/etc/bittern/secrets.yaml` and
  never in `appliance.yaml`; only public keys and a preshared-key presence flag appear here. The
  example uses placeholder key names, never a password or username.
- The camera schema has no credential fields. `additionalProperties: false` rejects `password`,
  `username`, `secret`, and every other unknown key with a JSON path.
- Version 6 has no network-storage target, no mirror or RAID setting, and no backup target. The
  recording pool is local and follows [ADR 0018](../docs/adr/0018-recording-capacity-pool.md).
- The schema does not encode open questions. See "Not in version 6" below.

## Development prerequisites

The reference validator uses a real JSON Schema implementation rather than a hand-rolled subset. On
Debian, install the system packages once:

```sh
sudo apt-get install python3-yaml python3-jsonschema
```

These versions were used for the schema reference checks:

| Package | Version | License | Use |
| --- | --- | --- | --- |
| `python3-yaml` | `6.0-3+b2` | MIT | Safe YAML loading |
| `python3-jsonschema` | `4.10.3-1` | MIT | Draft 2020-12 structural validation |

They are development prerequisites for `tests/checks/validate_config.py`, not runtime dependencies of
the appliance. The agent language is Go ([ADR 0015](../docs/adr/0015-agent-language.md)); this Python
validator is a development reference, not the product. The checks run offline and do not fetch the
`$schema` or any other URL. If either module is missing, `make schema` exits with a clear install
message instead of silently passing.

## Top-level fields

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `schema_version` | integer, constant `6` | yes | none | Document schema version |
| `identity` | object | yes | none | Device name and time zone |
| `network` | object | yes | none | The two fixed interface roles and optional NIC matches |
| `cameras` | array | yes | `[]` | Camera inventory; may be empty on first boot |
| `storage` | object | yes | none | Recording pool members and retention |
| `recording` | object | yes | none | Owner recording mode and event capture window |
| `camera_management` | object | yes | none | Owner policy for automatic camera services |
| `detection` | object | yes | none | Owner object detection policy |
| `kiosk` | object | yes | none | Kiosk mode session policy |
| `remote_access` | object | yes | disabled defaults | Opt-in WireGuard tunnel and tunnel-only SSH policy |
| `updates` | object | yes | none | Release channel |
| `privacy` | object | yes | none | Privacy-relevant settings that are decided |
| `hardware` | object | no | none | Detector and video decode choices |

## identity

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `hostname` | string, DNS label | yes | `bittern` | Hostname of the appliance |
| `timezone` | string, IANA name | yes | `UTC` | Owner-editable IANA zone for the system, the recording engine and the camera overlays; validated against the tz database, never silently defaulted. The clock itself stays UTC |

## network

`lan0` connects to the house LAN and `cam0` connects to the isolated camera segment. Both interfaces
are required, and their subnets must not overlap. See
[ADR 0005](../docs/adr/0005-dual-nic-isolated-camera-network.md).

### network.lan0

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `mode` | string, constant `dhcp` | yes | `dhcp` | `lan0` uses DHCP with a static reservation |
| `subnet` | string, IPv4 network CIDR | yes | none | House LAN subnet, for example `192.168.1.0/24` |
| `gateway` | string, IPv4 | no | none, learned by DHCP | Expected LAN gateway, checked against `subnet` |
| `match` | object | no | none | Physical NIC selector; absent means `lan0` is the kernel interface name |

### network.lan0.match and network.cam0.match

A match object selects the physical NIC for the logical role. Exactly one of `mac` or `pci` is
required. The renderer emits a systemd `.link` file only when a match is present.

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `mac` | string, MAC address | one of `mac` or `pci` | none | MAC address, for example `aa:bb:cc:dd:ee:01`; renders `MACAddress=` |
| `pci` | string, PCI address | one of `mac` or `pci` | none | PCI address, for example `0000:01:00.0`; renders `Path=pci-...` |

An absent match is the development and POC fallback: the logical role name must already be the kernel
interface name. First boot writes `mac` whenever it has named a role from a wired NIC, falling back
to `pci` when the NIC has no usable MAC. Two wired NICs always get both matches, including when
both or neither have carrier; that ambiguous case is marked unconfirmed and records an owner note
to confirm or swap the roles in the wizard. Wireless and virtual NICs are not part of the two-role
proposal.

### network.cam0

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `mode` | string, constant `static` | yes | `static` | `cam0` uses a static address, has no default gateway, and has IPv6 disabled |
| `address` | string, IPv4 CIDR | yes | none | Appliance address on the camera segment, for example `10.77.0.1/24` |
| `dhcp` | object | yes | none | DHCP and NTP options served only on `cam0` |
| `match` | object | no | none | Physical NIC selector; absent means `cam0` is the kernel interface name |

### network.cam0.dhcp

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `pool_start` | string, IPv4 | yes | none | First address of the dynamic DHCP pool |
| `pool_end` | string, IPv4 | yes | none | Last address of the dynamic DHCP pool |
| `reservation_start` | string, IPv4 | yes | none | First address reserved for cameras |
| `reservation_end` | string, IPv4 | yes | none | Last address reserved for cameras |
| `gateway` | string, IPv4 | yes | none | Gateway option advertised to cameras; must be inside the `cam0` subnet |
| `ntp_server` | string, IPv4 | yes | none | NTP server option advertised to cameras; must be inside the `cam0` subnet |

## cameras

`cameras` is an ordered list. `id` is the stable key used in generated configuration, while `name` is
the display label. Addresses must be unique, must be on `cam0`, and must not be on `lan0`.

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `id` | string, `^[a-z][a-z0-9_]{0,31}$` | yes | none | Stable camera identifier |
| `name` | string, 1 to 64 characters | yes | none | Display name |
| `address` | string, IPv4 | yes | none | Camera address on the `cam0` subnet |
| `enabled` | boolean | no | `true` | Whether the camera is enabled |
| `rtsp_port` | integer, 1 to 65535 | no | `554` | Camera RTSP port |
| `rtsp_path` | string, starts with `/` | no | `/` | RTSP path |
| `mac` | string, MAC address | no | none | Camera MAC. When set and automatic camera management is on, the camera is inside a Bittern-owned DHCP reservation and may use an address inside the dynamic pool |
| `vendor` | string, 1 to 128 characters | no | none | Device-reported manufacturer from ONVIF discovery, shown in the camera list |
| `model` | string, 1 to 128 characters | no | none | Device-reported model or name from ONVIF discovery, shown in the camera list |
| `credentials_ref` | string, key pattern | no | none | Key in `/etc/bittern/secrets.yaml` for this camera's username and password, and optionally its separate ONVIF account; required when the camera needs authentication, never a credential value |
| `profiles` | object | no | none | Optional ONVIF main and sub profiles from ADR 0037. Absent means the camera-level path is the only stream |

### cameras[].profiles

`profiles` is optional. `main` and `sub` are each optional. An absent `profiles` object means the
camera-level `rtsp_path` is the only stream. An absent `sub` means the main stream is the only
stream. In both cases both stream names resolve to that one path. A profile path takes precedence
when present. The renderer emits two go2rtc keys per camera; when there is one stream both keys point
at it.

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `profile_token` | string, 1 to 128 characters | yes | none | Opaque ONVIF profile token from `GetProfiles` |
| `rtsp_path` | string, path with optional query, at most 2048 characters | yes | none | RTSP path beginning with `/`; must not contain `://` or `@` |
| `snapshot_path` | string, path with optional query, at most 2048 characters | no | none | ONVIF snapshot path and query for this profile |
| `width` | integer, 1 to 16384 | no | none | Width in pixels reported by the camera |
| `height` | integer, 1 to 16384 | no | none | Height in pixels reported by the camera |
| `codec` | string, 1 to 32 characters | no | none | Codec reported by the camera, such as `h264` |

A profile stores no host, userinfo, credential or full URI. The schema rejects a path that does not
begin with `/`, contains `://` or `@`, or exceeds the string cap. The camera-level `rtsp_path` remains
the manual or fallback path. A camera that uses `credentials_ref` stores one account under that key;
the renderer builds each profile's URL from the account and the profile path, so two profiles produce
two credentialed URLs and one stream produces one URL under both keys. Profiles are collected at
adoption by the bounded ONVIF Media probe, not by the migration and never at render time. An owner
can also set a sub stream path in the camera settings; Bittern connects and verifies it before
saving it under `profiles.sub`, and a blank path removes it. A version 2 document migrates with no
`profiles` key and therefore keeps the one-stream behaviour.

A camera address inside the dynamic pool is accepted only when `mac` is set. With automatic camera
management on, the renderer then emits one `dhcp-host=<mac>,<address>` line into
`/etc/dnsmasq.d/bittern-reservation.conf`.
dnsmasq excludes a reserved address from dynamic allocation, so a camera adopted while it held a
pool lease keeps the address. A camera outside the pool needs no MAC and no reservation. MAC
addresses are unique across cameras. A reservation written by hand in another file is not
Bittern-owned and is neither rendered nor removed by cleanup.

## storage

`storage.recording` describes the local recording pool from
[ADR 0018](../docs/adr/0018-recording-capacity-pool.md). The pool presents one media path and has zero
or more member selectors. A missing drive or member is a hard failure and there is no fallback to the
OS drive.

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `mount_point` | string, absolute path | no | none | Single media path for the pool, normally `/var/lib/bittern/media` |
| `drives` | array of selectors | yes | `[]` | Pool members; an empty list means no recording drive is configured |
| `retention_days` | integer, 1 to 3650 | yes | `14` | Owner-editable days of recordings kept before pruning |
| `free_space_reserve_gb` | integer, 1 to 100000 | yes | `50` | Free space kept on the recording pool in GiB |

Each `drives` entry names exactly one member selector:

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `by_id` | string, `/dev/disk/by-id/...` | one of `by_id`, `serial`, or `device_role` | none | Stable by-id path of the member drive |
| `serial` | string, 1 to 128 characters | one of `by_id`, `serial`, or `device_role` | none | Serial number of the member drive |
| `device_role` | string, constant `recording` | one of `by_id`, `serial`, or `device_role` | none | Device role resolved to a recording member |

An empty `drives` list is valid and is the explicit unconfigured media state. It resolves OQ-24 in the
schema and is what first boot writes when it has no confident recording candidate. The v1 to v2
migration maps a v1 `device_role` to one drive entry and a v1 mount-point-only recording to an empty
drive list.

A `mount_point` is accepted only at `/var/lib/bittern/media` or under `/mnt`, `/media`, or
`/run/media`. Every other path is rejected as an OS-drive path, including `/`, `/boot`, `/etc`,
`/usr`, `/var`, `/var/lib/bittern`, and `/var/lib/bittern/backups`. The validator also normalizes
`..` before checking, so a path cannot escape an accepted root.

## recording

`recording` is owner policy and produces no appliance service of its own. The renderer maps it to
Frigate's `record` section. `mode: continuous` keeps 24/7 recording and uses `retention_days` for
continuous and motion retention. `mode: events` sets continuous and motion retention to zero and
keeps alert and detection event recordings for `retention_days`.

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `mode` | string, `continuous` or `events` | yes | `continuous` | Continuous 24/7 recording or event-only recording |
| `pre_capture_seconds` | integer, 0 to 60 | yes | `5` | Seconds before an event included in alert and detection recordings |
| `post_capture_seconds` | integer, 0 to 60 | yes | `5` | Seconds after an event included in alert and detection recordings |

Frigate 0.18.3 defines `record.alerts.pre_capture` and `record.detections.pre_capture` with
`MAX_PRE_CAPTURE = 60` (checked 2026-12-14). Bittern rejects a larger value with a JSON-path error
instead of clamping it. Post-capture has no Frigate maximum, but Bittern caps it at 60 for a bounded
event window.

## camera_management

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `automatic` | boolean | yes | `true` | Whether the appliance runs its automatic camera services |

This block has no Frigate key and the renderer invents none. When `automatic` is true, the
appliance serves NTP to the camera subnet, advertises itself as the DHCP NTP server, sets camera
clocks, and renders the Bittern-owned dnsmasq `dhcp-host` reservations. When it is false, chrony
still acquires time on `lan0` but the renderer emits `port 0` with no `bindaddress` or `allow` line,
the dnsmasq NTP option is omitted, no `dhcp-host` reservation file is rendered, and the camera time
runner performs no pass. The switch gates only actions that already exist; it does not add discovery
or gate explicit discovery (ADR 0024).

## detection

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `enabled` | boolean | yes | `true` | Whether object detection is enabled for every camera |
| `objects` | array of labels | yes | `[person]` | Frigate object labels to track |

`objects` is the global Frigate `objects.track` list. A label is a lowercase identifier matching
`^[a-z][a-z0-9_]{0,63}$`; the list is unique and must contain at least one entry while `enabled` is
true. An empty list is valid only when detection is disabled, and the owner's last chosen list is
kept in the document rather than cleared. The renderer emits top-level `detect.enabled` and also ANDs
the global value into each camera's `detect.enabled`, because the per-camera key overrides the
global one in Frigate. It never emits an empty `objects.track`: an empty stored list falls back to
`person`, and `detect.enabled: false` is what stops detection.

## kiosk

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `idle_timeout` | duration string, `1m` to `12h` | yes | `15m` | Idle timeout for a signed-in kiosk administrator session |

The duration is whole hours and minutes, for example `15m`, `90m`, `2h`, or `1h30m`. `15m` is the
shipped schema default recorded in [OQ-71](../docs/open-questions.md#register), answered on
2026-12-19; changing the default, format or range needs a later schema version with a migration.
The kiosk reuses the existing administrator password and the existing 12-hour absolute session cap;
the idle timeout never extends a session past that cap. Only authenticated user interaction in the
kiosk admin session extends the idle deadline. The owner changes this value through
`/ui/configuration`.

## remote_access

`remote_access` is the opt-in WireGuard tunnel and tunnel-only OpenSSH policy, decided in
[ADR 0050](../docs/adr/0050-wireguard-remote-access-and-tunnel-only-ssh.md) and implemented on
2026-12-19; see the
[implementation note](../docs/notes/2026-12-19-wireguard-remote-access-implementation.md). The
migration defaults
both features to disabled with no peer, no keys, and an empty authorized-key list. The private key
and optional preshared key are never schema fields; they live only in `/etc/bittern/secrets.yaml`
under `remote_access.wireguard.private_key` and `remote_access.wireguard.preshared_key`. The web
form also accepts a restricted single-interface, single-peer `wg-quick` paste subset that maps to
these fields; hooks, DNS, `SaveConfig`, route-table overrides, multiple peers and malformed values
are rejected before the document is written.

### remote_access.wireguard

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `enabled` | boolean | yes | `false` | Whether the WireGuard tunnel is enabled |
| `address` | string, IP CIDR | when enabled | none | Tunnel address with prefix, for example `10.8.0.2/32`; used as the only sshd listener and policy-route source |
| `peer_public_key` | string, 32-byte base64 | when enabled | none | Remote peer WireGuard public key, not a secret |
| `endpoint` | string, `host:port` | when enabled | none | Remote peer endpoint the appliance connects outbound to |
| `allowed_ips` | array of CIDR networks | when enabled | none | CIDRs routed through a dedicated policy table for traffic sourced from the tunnel address; default routes and `lan0` or `cam0` overlaps are rejected |
| `persistent_keepalive` | integer seconds, 0 to 65535 | no | `0` | Keepalive interval so the device works behind NAT |
| `preshared_key` | boolean | no | `false` | Whether a preshared key is stored in `secrets.yaml`; the value never appears here |

### remote_access.ssh

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `enabled` | boolean | yes | `false` | Whether tunnel-only OpenSSH is enabled; requires the WireGuard tunnel |
| `authorized_keys` | array of OpenSSH public key strings | yes | `[]` | Public keys allowed to sign in as `bittern-admin`; no authorized-key options, duplicates rejected by fingerprint |

The renderer emits root-owned `ssh/authorized_keys` only from this list. Adding or removing a key
updates the file atomically on apply, records a fingerprint-only audit entry under the state root,
and sshd reads it per connection so removal blocks new sessions immediately. The SSH host-key
fingerprint is shown in the owner configuration and status surfaces.

## hardware

`hardware` is optional. First boot fills it from read-only detection when evidence exists.

### hardware.detector

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `type` | string, `cpu`, `openvino`, `coral_usb`, or `hailo8` | yes | none | Object detector implementation |
| `device` | string, at least 1 character | no | none | Detector device, such as `usb`, a PCI address, or a render node |

### hardware.video_decode

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `acceleration` | string, `auto`, `none`, `vaapi`, or `qsv` | yes | `auto` | Video decode acceleration mode |

First boot writes `vaapi` when detection finds a DRM render node and `none` otherwise. It does not
claim QSV because detection only sees the render node, not the vendor-specific media stack.

## updates

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `channel` | string, `stable` or `beta` | yes | `stable` | Release channel recorded by this device |

`updates` intentionally has no update mechanism, A/B, automatic-update, or update-check field while
OQ-04, OQ-05, and OQ-12 remain open.

The preparation kit records its install-time channel in `/etc/bittern/install-channel`, a one-line
root-owned file outside `appliance.yaml`. First boot reads it only when it creates a new
`appliance.yaml`; a missing file means the schema default `stable`. An existing configuration is
never overwritten, so an owner's later channel change survives a reinstall. The file is install-time
input, not a configuration field, and is deliberately not part of this schema.

## privacy

| Field | Type | Required | Default | Meaning |
| --- | --- | --- | --- | --- |
| `tailscale` | object | yes | none | Optional outbound-only remote access |
| `tailscale.enabled` | boolean | yes | `false` | Whether Tailscale is enabled |
| `tailscale.camera_subnet_route` | boolean | no | `false` | Whether the opt-in `10.77.0.0/24` subnet route is advertised to the tailnet |

The privacy section currently carries only the remote-access settings decided in
[ADR 0009](../docs/adr/0009-remote-access-via-tailscale.md). It is deliberately not a general
telemetry or egress panel.

## Not in version 6

These settings are open questions and must not be added as fields until an ADR resolves them:

| Open question | Why there is no field |
| --- | --- |
| OQ-04, OQ-05 | OS A/B update mechanism and whether A/B ships day one |
| OQ-06 | Disk encryption, secure boot, and TPM |
| OQ-07 | Frigate+ models and commercial licensing |
| OQ-12 | Telemetry and update-check defaults; a toggle now would silently answer it |
| OQ-15 | Whether port 8554 and Home Assistant access are exposed |
| OQ-16 | Off-appliance recording backup |
| OQ-19 | Recording-pool redundancy, mirror, or RAID |
| OQ-20 | Upstream NTP sources; the renderer uses a provisional public pool |

No network-storage, SMB, NFS, or share-credential fields exist. No pool mount units or mergerfs
service are rendered from `drives` in this version; that is a BIT-011 follow-up. Adding any of these
needs an ADR or another resolution in [open questions](../docs/open-questions.md), then a new schema
version.

## Validation and migrations

Run `make schema` to validate the example, or run the reference validator directly:

```sh
python3 tests/checks/validate_config.py schema/examples/four-cameras.yaml
python3 tests/checks/validate_config.py --suite tests/schema/cases.json
```

The validator contract, error format, rule identifiers, YAML parser behavior, and migration contract
are in [validation.md](validation.md). The fixture inputs and expected outcomes are in
[tests/schema/cases.json](../tests/schema/cases.json). `make check` runs the schema suite, then
style, bundle and Go test checks, offline and without reading secrets. The Go parity test
`TestValidatorParityWithReference` reads the same manifest and asserts the same paths and rules.

The v1 to v2, v2 to v3, v3 to v4, v4 to v5 and v5 to v6 migrations are in
`agent/internal/config/migrate.go` and are mirrored by `tests/checks/validate_config.py`. Their
golden fixtures are under [migrations/v1_to_v2](migrations/v1_to_v2/),
[migrations/v2_to_v3](migrations/v2_to_v3/), [migrations/v3_to_v4](migrations/v3_to_v4/),
[migrations/v4_to_v5](migrations/v4_to_v5/), and [migrations/v5_to_v6](migrations/v5_to_v6/). The
frozen v1, v2, v3, v4 and v5 schemas are under [versions/v1](versions/v1/), [versions/v2](versions/v2/),
[versions/v3](versions/v3/), [versions/v4](versions/v4/), and [versions/v5](versions/v5/). Run the
migration tests with `make test`.

Related: [architecture](../docs/architecture.md),
[ADR 0005](../docs/adr/0005-dual-nic-isolated-camera-network.md),
[ADR 0006](../docs/adr/0006-declarative-config-and-renderer.md),
[ADR 0014](../docs/adr/0014-dedicated-recording-drive.md),
[ADR 0018](../docs/adr/0018-recording-capacity-pool.md),
[ADR 0050](../docs/adr/0050-wireguard-remote-access-and-tunnel-only-ssh.md).
