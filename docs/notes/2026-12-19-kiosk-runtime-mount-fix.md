# Kiosk runtime directory bind mount

- Date: 2026-12-19
- Status: fixed in this change; regression tests in `tests/packaging/test_kiosk_session.py`.
- Scope: `packaging/bittern-kiosk-session.sh`, `tests/packaging/test_kiosk_session.py`,
  `agent/packaging/README.md`, `packaging/README-beta-kit.md`, and the
  [kiosk implementation note](2026-12-19-kiosk-mode-implementation.md).
- Related: [kiosk implementation note](2026-12-19-kiosk-mode-implementation.md),
  [agent packaging README](../../agent/packaging/README.md),
  [packaging README](../../packaging/README-beta-kit.md).

## Finding

| ID | Type | Finding | Evidence | Impact | Destination | Status |
| --- | --- | --- | --- | --- | --- | --- |
| KI-M1 | bug | `bittern-kiosk.service` sets `ProtectSystem=strict` with `ReadWritePaths=/run/bittern-kiosk`, so systemd presents a writable bind mount there inside the service namespace. `prepare_runtime` refused every mountpoint, including that systemd-managed runtime directory, and exited 1 before starting cage or logging why. | Device report: unit exited in about 180ms with `ExecMainStatus=1` and no visible wrapper log while the `bitternd` kiosk listener worked. `is_mountpoint "$RUNTIME_DIR" && die ...` ran before the start path. | Blocker: the kiosk session never started on a display-equipped device. | Fixed in `packaging/bittern-kiosk-session.sh`: accept a mountpoint only at the default, unoverridden systemd path `/run/bittern-kiosk` after the existing directory, symlink and ownership checks; refuse mountpoints at any overridden path; log `starting cage and Chromium on <url>` before exec. | fixed |

## Verification

- `python3 tests/packaging/test_kiosk_session.py -v` passes 8 tests, including a staged managed
  runtime mountpoint that proceeds, an overridden runtime mountpoint that is refused, an override
  naming the managed path that is still refused, and the start log line.
- `make check` passes in full after the change.
