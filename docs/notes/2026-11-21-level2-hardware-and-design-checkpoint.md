# Level 2 hardware and design checkpoint

- Date: 2026-11-21
- Status: session checkpoint. Level 2 has not been re-run; the gate stays unproven.
- Scope: `ba1682a..4281ed7`, 38 commits.
- Related: [Level 2 run](2026-11-17-level2-hardware-run.md),
  [review register](2026-11-21-review-register.md),
  [implementation plan](../plan/implementation-plan.md), [open questions](../open-questions.md),
  [design system](../design/README.md).

## Where the product stands

The 2026-11-17 Level 2 run failed its reboot checks: `systemd-networkd` and `bittern-frigate` were
disabled after reboot. A fresh-payload run on 2026-11-21 failed first boot at
`restart:dnsmasq.service`, before `cam0` had its address. The reboot failures were recorded on
2026-11-18 and the dnsmasq failure on 2026-11-21; all three are fixed and each has a regression.

| Failure | Fix | Regression that covers it |
| --- | --- | --- |
| networkd disabled after reboot | `b3b7174` makes `install.sh` enable and verify `systemd-networkd.service` with the other units. | The QEMU firstboot install path disables every baseline unit and asserts networkd enabled after install and after the post-apply reboot; clean-network starts with it disabled and asserts it after reboot (`tests/qemu/run.py`). |
| Frigate not enabled or running after reboot | `24eab9c` enables the rendered `bittern-frigate.service` and verifies it before starting the stack. | `TestFrigateUnitStartRestartAndStop` asserts enable before start; `TestFrigateEnableFailureRollsBackFilesAndUnit` covers failure. The QEMU post-apply reboot asserts enabled, active and a running container. |
| dnsmasq restarted before `cam0` existed | `ac87037` restarts networkd first, adds a bounded `wait:cam0-address` gate before the units that bind `cam0`, uses the same order on rollback, and retries once after a first-boot rollback. | `TestFirstApplyRestartsNetworkdBeforeCam0UnitsAndWaits`, `TestRollbackRestartsNetworkdBeforeCam0UnitsAndWaits`, `TestFirstBootWaitsForCam0BeforeRestartingCam0Units`; `make qemu-firstboot-late-camera` passed on 2026-11-21. |

The gate has not been re-run since any fix. The plan queue still says to rebuild the payload from a
commit with the fixes and rerun Level 2; [the Level 2 note](2026-11-17-level2-hardware-run.md) still
records a gate failure. The fixes are not a pass.

## What changed in this session, by theme

- **Design system.** `2eccf2e..b445c56` added the four research notes; `924e156..7684cd9` added the
  tokens, components, patterns, flows, review test, ADR 0026 and the `ui-design` skill, the tokenized
  stylesheet, `make design-check`, and the fact-row, camera-surface and destructive-link fixes.
  `383d0c1..55a24ce` added the target, width and screenshot budgets and the by-role touch target;
  `8170e48` and `36596f0` applied one primary action and owner terms. The browser check measures 360
  by 800, 390 by 844, 1280 by 800 and 1920 by 1080.
- **Engineering process.** `d94cee8` added [defect classes](../engineering/defect-classes.md) and
  [field parity](../engineering/field-parity.md) and put `unit_enablement.py` in `make check`;
  `ec0fc52` added the design check; `ace401e` repaired the QEMU adoption fixture; `1a9de5a` created
  BIT-035. A class seen twice gets a class audit, and a test declares its baseline and its
  differences from the field case.
- **Four audits and the verified register.** Document truth `fd613da`, UI conformance `00d821b`,
  scripts and safety `e35f466` and tests `3cd197f` produced 92 findings; the flow note adds 18.
  `a758d91` verified all 110, merged overlaps and kept 67 rows; three findings were wholly wrong and
  four needed corrected wording. `8fc371d` created BIT-037 to BIT-041 and framed the boot decision;
  `01d7368` corrected the plan and runbooks; `b48d0b5` closed the storage-script safety gaps.
- **Boot hazard.** `4fd1b8d` accepted ADR 0028. `2c5e484` implemented it: the media line is
  `defaults,noatime,nofail,x-systemd.device-timeout=30s`; Frigate gates on `RequiresMountsFor` and an
  `ExecStartPre` mountpoint check; status distinguishes `not-attached`, `not-mounted` and
  `write-test-failed`; `storage-setup.sh` rewrites an older line, so installed appliances migrate.
  This reverses the runbook's blanket no-`nofail` rule.
- **Storage automation.** `b1d4c4e` added one idempotent `storage-setup.sh`, run by `install.sh` after
  the packages; a drive labelled `bittern-media` with ext4 mounts non-destructively with no manual
  mount, chmod, UUID or fstab line. `b48d0b5` closed ST-1 to ST-8 and ST-10 with 37 tests. This is the
  POC stopgap, not BIT-012; ST-11 and ST-12 remain in BIT-037.
- **Watched apply operation.** `30d9507` made apply a persisted, reload-safe operation with step and
  elapsed progress, a refused second start, and a result page that names a failed stage and the
  restored configuration. `36596f0` moved the screens to owner terms; the three UI tests are in
  [the apply note](2026-11-21-apply-operation-progress.md).
- **Image prewarm.** `4281ed7` added `bittern-image-prewarm.service`, which runs after first boot and
  Docker, pulls the pinned image in the background, exposes `sections.frigate.image`, and makes apply
  refuse until the image is ready. Its QEMU assertions were added but not executed; a leftover
  `chronyd` blocked the fixture.
- **Audience and copy.** `fc5d6ab` added [the audience](../design/audience.md),
  [the copy rules and glossary](../design/copy.md), and a 133-row
  [copy inventory](../design/copy-inventory.md). The rules bind new and changed owner-facing strings;
  the rewrite follows BIT-035.

## What is decided and what is not

| Item | State |
| --- | --- |
| [ADR 0027](../adr/0027-flow-layer-above-patterns.md) | Accepted 2026-11-21. The flow layer is binding for routes, entries, exits, redirects and destinations; copy is descriptive. Amendment P3 requires a transition contract to state current handler behaviour and the target separately, and to name the owning ticket. |
| [ADR 0028](../adr/0028-missing-recording-drive-and-boot.md) | Accepted 2026-11-21. A missing recording drive does not block boot; Frigate refuses to start unless the media path is a real mount; recording never falls back to the OS disk. [OQ-31](../open-questions.md) is answered by this ADR. |
| [OQ-26](../open-questions.md) | Answered 2026-11-21 by role: 44 by 44 for navigation, action rows and whole-row targets, with 24 by 24 as the hard floor for every other control. |
| [OQ-27](../open-questions.md) | Answered 2026-11-21: 360 is the supported minimum and a floor that must pass; 360 and 390 are both acceptance widths, measured with 1280 and 1920. |
| [OQ-28](../open-questions.md) | Answered 2026-11-21: per-run screenshots stay gitignored under `build/ui-screenshots/`; a curated set goes with each gate result or release. |
| [OQ-29](../open-questions.md) | Still open with a provisional working rule since 2026-11-17: every UI ticket adds its routes to `tests/browser/routes.json` in the same change. |
| [OQ-30](../open-questions.md) | Still open. Decide after BIT-029 by measuring sequential add against the four-camera, 30-minute MVP budget. |
| [OQ-32](../open-questions.md) | Still open. Which destination replaces `Setup` after the first run; BIT-036 owns the current contradiction, not the decision. |
| [OQ-33](../open-questions.md) | Still open. Which states are stable URLs and which are transient; decide with the operation view before an HTMX swap changes state. |

## What is owned but not done

All eight are unqueued and none has a named owner. BIT-041 owns recording the queue state and the
default maintainer owner.

| Ticket | State | Blocker |
| --- | --- | --- |
| [BIT-033](../plan/implementation-plan.md#bit-033-visual-quality-pass-across-phone-and-desktop) | Visual quality pass. The token layer, fact rows, destructive Remove and `make design-check` landed; the four-width visual review did not. | BIT-028 for the camera screens; other routes can start. |
| [BIT-035](../plan/implementation-plan.md#bit-035-decouple-qemu-assertions-from-rendered-copy) | Decouple assertions from rendered copy. 138 copy-coupled literals remain (48 QEMU, 90 Go). | None; the copy rewrite waits on it. |
| [BIT-036](../plan/implementation-plan.md#bit-036-first-run-and-flow-contradictions-from-the-flow-layer) | First-run and flow contradictions, fixed in the note's priority order. | BIT-028 and BIT-029; BIT-014's status section is open. |
| [BIT-037](../plan/implementation-plan.md#bit-037-harden-the-recording-drive-stopgap) | Harden the recording-drive stopgap: ST-11 (a signal cleans up then resumes) and ST-12 (a live mount with different options is reported as configured). | None; the script and tests exist. |
| [BIT-038](../plan/implementation-plan.md#bit-038-make-the-offline-and-qemu-gates-fail-closed) | Make the offline and QEMU gates fail closed. Owns R17, R18, R60, R61, R66 and the test half of R67. | Needs the second QEMU disk; until it lands a QEMU camera apply fails at the mount gate. |
| [BIT-039](../plan/implementation-plan.md#bit-039-make-installsh-fail-closed-and-name-its-state) | Make `install.sh` fail closed. Owns R02, R14, R15, R54 and R55. | R15's boot-time port 53 ownership remains; the dry run under-reports storage. |
| [BIT-040](../plan/implementation-plan.md#bit-040-confine-test-root-scripts-and-prove-file-ownership) | Confine test-root scripts. `cleanup.sh --root` still calls the host `systemctl`, `docker` and `nft`; `--purge-network` can delete an unowned regular file by name. | None. |
| [BIT-041](../plan/implementation-plan.md#bit-041-plan-and-ticket-truth-pass) | Plan and ticket truth pass. Owns R46's remainder and R49: record the queue and owner for BIT-033 to BIT-036 and correct design evidence that lists fixed defects. | None. |

## The next concrete step

The next step is the Level 2 rerun from a fresh Debian 13 (trixie) install and a payload built at the
current head. On the development machine run `make poc-payload`, then `sha256sum build/payload/bittern-poc-*.tar.gz`; on the appliance
compare it with `sha256sum bittern-poc-*.tar.gz`, then `tar -xzf bittern-poc-*.tar.gz`,
`cd bittern-poc-*/`, `sudo ./install.sh --dry-run`, `sudo ./install.sh` and `sudo reboot`, followed by
the [runbook's reboot check block](../runbooks/gk41-clean-install.md#reboot-and-no-manual-step-checks).
The run now additionally proves the automatic storage mount through `install.sh` and
`storage-setup.sh`; the ADR 0028 boot path (`nofail` plus the Frigate mount gate: with the drive
removed the boot completes, the UI answers, Frigate does not run, and status reports `degraded` with
`detail_state: not-attached`, with no OS-disk fallback); the prewarmed image (the unit is enabled,
`frigate.image.state` is `ready`, and apply no longer performs the cold multi-GB pull); and the
ordered dnsmasq start (networkd first, a bounded wait for the rendered `cam0` address, then dnsmasq
and chrony, with the same order on rollback). It is also the first measurement of the ADR 0028 boot
path, which is still inferred from the fstab line and unit content. The single remaining manual
exception is the explicit `sudo ./storage-setup.sh --list` and `--device` choice for an unlabelled
drive, and the `--format` decision for a blank one; a drive already labelled `bittern-media` with
ext4 is mounted without input. Camera credentials are owner input, not an appliance step.

## Traps for the next agent

- The [register](2026-11-21-review-register.md) and the open-questions table are single shared files
  that every branch edits; the register itself had to verify plan rows against a tree under a
  parallel edit. Parallel work therefore conflicts in these two files. Keep edits to one row or
  section, rebase early, and re-verify against HEAD instead of resolving a conflict by choosing a
  side.
- 138 copy-coupled assertion literals remain across the suite (48 in the QEMU harness, 90 in Go
  tests), so an editorial copy change can still fail or silently weaken the tests. BIT-035 owns the
  fix; do not widen an assertion to make a copy edit pass.
- The copy rewrite must follow [copy.md](../design/copy.md) and work from
  [copy-inventory.md](../design/copy-inventory.md); it comes after BIT-035, because the QEMU
  assertions still match the current prose.
- A green geometric check is not a visual sign-off. On 2026-11-17 the browser check reported 0
  failures at both phone widths while the owner reported that wrapping and sizing were wrong. Read
  the screenshots at all four widths, apply
  [UX-12](../principles.md#ux-12-a-passing-geometric-check-is-not-proof-a-screen-looks-right) and the
  [review protocol](../design/review.md), and record the visual result separately.
- A QEMU firstboot run cannot reach a green camera apply until BIT-038 adds the mounted second disk:
  the new Frigate mount gate refuses the plain `/var/lib/bittern/media` directory on the guest root
  disk. The prewarm QEMU assertions are also unexecuted. A failure there is the harness baseline, not
  a regression in the field fixes; the hardware run is the first proof of both paths.
- ADR 0027 amendment P3 is binding: a transition contract states what the handler does today and the
  target separately, with the owning ticket. Do not implement OQ-32 or OQ-33 as if they were decided.
