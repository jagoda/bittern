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
`ConfigurationDirectory=bittern` create the state and config roots.

The unit keeps the hardening baseline but must write more than the status
daemon: `ReadWritePaths` grants `/etc/bittern`, `/var/lib/bittern`,
`/etc/systemd/network`, `/etc/nftables.conf`, `/etc/dnsmasq.d`, and `/etc/chrony`.
It keeps `CAP_NET_ADMIN` for `nft -c` and the firewall health probe, and it does
not enable `PrivateDevices` because hardware detection needs the physical device
tree. Do not widen these paths or capabilities without changing the apply
transaction and its tests.

## Status daemon

`bitternd.service` is a hardening baseline, not the final apply unit. It makes
the system read-only, confines network access to loopback, drops capabilities,
and applies a system-call filter. The apply implementation must add only the
writable paths and privileges it actually needs. Do not weaken the baseline as
a shortcut.

Related: [status contract](../../docs/status.md), [architecture](../../docs/architecture.md).
