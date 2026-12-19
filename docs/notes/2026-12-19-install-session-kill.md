# Installer must not stop the session running it

- Date: 2026-12-19
- Status: fixed in this change; regression tests in `tests/packaging/test_packaging.py`.
- Scope: `packaging/install.sh`, `packaging/README-beta-kit.md`, the GK41 runbooks,
  `image/README.md`, `agent/packaging/README.md`, and `tests/packaging/test_packaging.py`.
- Related: [kiosk implementation note](2026-12-19-kiosk-mode-implementation.md),
  [WireGuard implementation note](2026-12-19-wireguard-remote-access-implementation.md),
  [GK41 POC runbook](../runbooks/gk41-poc.md),
  [packaging README](../../packaging/README-beta-kit.md).

## Findings

| ID | Type | Finding | Evidence | Impact | Destination | Status |
| --- | --- | --- | --- | --- | --- | --- |
| IN-S1 | bug | `configure_kiosk_console` ran `systemctl disable --now` on `getty@tty1.service` and `getty@tty2.service`. Run from a tty1 or tty2 login shell, stopping the current getty killed the installer before `enable_units` and `print_notes`. | Beta-kit kiosk testing: blank console with a blinking cursor and no getty after running the installer from tty1. | Blocker: no login prompt, units left unenabled, and manual recovery needed until the fixed kit is rerun. | Fixed in `packaging/install.sh`: disable both getty units for the next boot only, never stop them, verify `is-enabled` is not enabled, and allow an active getty until reboot. Shell regression tests run the function against a fake `systemctl`. | fixed |
| IN-S2 | bug | `disable_ssh_by_default` ran `systemctl disable --now` on `ssh.socket` and `ssh.service` even when the installer was running inside an SSH session, cutting the session before `install_files` and `enable_units`. | Beta-kit WireGuard and temporary-SSH testing: the SSH session dropped mid-script. | Blocker: remote session lost mid-install and the device left partially configured. | Fixed in `packaging/install.sh`: detect `SSH_CONNECTION` or `SSH_TTY`, and walk the process ancestry for the product `ssh.service` or `ssh.socket` cgroup because Debian's `sudo` `env_reset` drops the SSH variables. Under SSH, disable both units for the next boot only, leave the session and listener active, and warn to reboot; console runs keep stopping and disabling both and verifying inactive. Shell regression tests cover both paths and dry run. | fixed |

## Audit of the rest of install.sh

- `bootstrap_dhcp`: starts `systemd-networkd.service` and restarts it only when reload or
  reconfigure fails on an interface with no IPv4 address or default route. It does not stop a login,
  SSH, kiosk or agent session unit, and a working management session skips DHCP bootstrap.
- `configure_resolver`: stops the package copy of `dnsmasq.service` and restarts
  `systemd-resolved.service`. Neither owns the installer's login or SSH session; DNS can blip but
  existing connections survive.
- `start_docker`: starts or restarts `docker.service`; it does not touch login, SSH, kiosk or agent
  sessions, and a rerun with an unchanged daemon policy only starts it.
- `disable_sync_wait_units`: keeps `systemctl disable --now` for `chrony-wait.service` and
  `systemd-time-wait-sync.service`; these are wait units, not session units.
- `enable_units`, `install_files`, and `remove_bootstrap_network`: only `reset-failed`,
  `daemon-reload`, and `enable`; no stop, start, or restart.
- `configure_kiosk_console` and `disable_ssh_by_default` were the only session-owning units touched
  by stop or disable. No other `systemctl disable --now`, stop, or restart in `install.sh` can end
  the console, SSH, kiosk, or agent session running the installer.

## Recovery

Older kits can still leave a device at a blank console. Boot from GRUB with
`systemd.unit=rescue.target` and run `systemctl enable getty@tty1.service`, or boot with
`init=/bin/bash` with `/` remounted read-write and run
`systemctl --root=/ enable getty@tty1.service`. Reboot, sign in on tty1, and rerun the fixed kit.
The recovery steps are in the [GK41 POC runbook](../runbooks/gk41-poc.md#rollback-and-recovery).

## Verification

- `python3 tests/packaging/test_packaging.py -v` passes 19 tests, including fake-systemctl shell
  tests for getty disable-only behavior, SSH console and session paths, dry-run wording, and
  `is-enabled` failure handling.
- `python3 tests/cleanup/test_cleanup.py`, `python3 tests/checks/unit_enablement.py`, and
  `python3 -m py_compile tests/qemu/run.py` pass.
- `make check` passes in full after the change, including link, style, schema, bundle, cleanup,
  storage, packaging, unit enablement, release checks, and the Go test suite.
