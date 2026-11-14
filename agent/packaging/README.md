# packaging

`bitternd.service` is a sample systemd unit for the status-only daemon. Nothing installs it yet; the
image and app bundle packaging work in the implementation plan will decide the installed paths,
users, and service ordering.

The unit is a hardening baseline, not the final apply unit. It makes the system read-only, confines
network access to loopback, drops capabilities, and applies a system-call filter. The apply
implementation must add only the writable paths and privileges it actually needs. Do not weaken the
baseline as a shortcut.

Related: [status contract](../../docs/status.md), [architecture](../../docs/architecture.md).
