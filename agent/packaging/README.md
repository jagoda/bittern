# packaging

`bitternd.service` is a sample systemd unit for the status and UI daemon.
`bittern-first-boot.service` is the oneshot that provisions a fresh install.
Nothing installs either unit yet; the image and app bundle packaging work in the
implementation plan will decide the installed paths, users, and service
ordering.

## First boot

The first-boot unit runs `bittern first-boot` after `local-fs.target` and before
`bitternd.service`. `ConditionPathExists=!/var/lib/bittern/first-boot.json`
makes it skip after a successful run, while a missing marker after a power cut
runs the same idempotent provisioning path again. `StateDirectory=bittern` and
`ConfigurationDirectory=bittern` create the state and config roots. The run
writes the TLS certificate, the Frigate administrator password, and the
authoritative one-time UI setup token into the config root. It writes the
operator convenience copy to `/var/lib/bittern/setup-token` at mode 0600 and
prints instructions only. Nothing prints the token to the journal. The operator
reads it with `sudo bittern setup-token` on the terminal or over SSH.

The unit keeps the hardening baseline but must write more than the status
daemon: `ReadWritePaths` grants `/etc/bittern`, `/var/lib/bittern`,
`/etc/systemd/network`, `/etc/nftables.conf`, `/etc/dnsmasq.d`, and `/etc/chrony`.
It keeps `CAP_NET_ADMIN` for `nft -c` and the firewall health probe, and it does
not enable `PrivateDevices` because hardware detection needs the physical device
tree. Do not widen these paths or capabilities without changing the apply
transaction and its tests.

## Status and UI daemon

`bitternd.service` is a hardening baseline, not the final apply unit. It runs the
status API on loopback and the authenticated UI on `0.0.0.0:443`, makes the
system read-only except `/var/lib/bittern` and the appliance and secrets files,
drops every capability except `CAP_NET_BIND_SERVICE`, and applies a system-call
filter. The nftables ruleset is the network boundary for the UI listener; an
`IPAddressDeny=any` rule cannot be kept because it would also block LAN clients.
Do not treat this unit as network-sandboxed: without that directive, the
firewall template is the only layer that limits which LAN clients reach 443.
The apply implementation must add only the writable paths and privileges it
actually needs. Do not weaken the rest of the baseline as a shortcut.

Related: [status contract](../../docs/status.md), [architecture](../../docs/architecture.md).
