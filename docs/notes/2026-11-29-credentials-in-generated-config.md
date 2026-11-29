# Camera credentials in generated configuration

- Date: 2026-11-29
- Related: [ADR 0034](../adr/0034-live-view-owned-by-bittern.md),
  [ADR 0037](../adr/0037-nvr-grid-per-pane-quality-and-full-screen.md),
  [camera profile collection](2026-11-27-camera-profile-collection.md),
  [secrets contract](../../agent/README.md),
  [SEC-1](../principles.md#sec-1-a-secret-has-one-storage-location-and-a-redaction-test),
  [EN-7](../principles.md#en-7-a-safety-guard-that-fires-is-a-missing-test)

## Finding

- Type: `bug` and `security`.
- Finding: An update rolled back at `apply-config` with
  `apply: generated file frigate/config.yml contains a secret value`. The camera account used the
  common username `admin`. The guard matched that value inside the product key
  `auth.reset_admin_password`, not inside a credential value. The complete camera URL never reached
  `config.yml`.
- Evidence: The update helper registers every scalar in `/etc/bittern/secrets.yaml`, and
  `ApplyStaged` registered every camera account value. The old guard compared the redacted raw file
  bytes, so a value appearing in a key name counted as a leak. `frigate/config.yml` always carries
  `auth.reset_admin_password: false`. Before the fix,
  `TestApplyStagedAcceptsCredentialedProfiles` failed with the exact field message.
- Impact: Every update failed on a device whose camera username, password, or another registered
  value appeared in a generated key or comment. Manual apply did not fail because it registered only
  complete camera URLs with the guard.
- Owner: `agent/internal/render` and `agent/internal/apply`.
- Destination: Fixed in this change, with
  [EN-7](../principles.md#en-7-a-safety-guard-that-fires-is-a-missing-test).
- Status: fixed 2026-11-29.

The reproduction used `tests/render/profiles/appliance.yaml`, a credentialed camera with a distinct
main and sub profile, and a secrets file with `username: admin`. The old guard named only
`frigate/config.yml` and the word `secret`. The only credential occurrence in that file was the
username inside the key `auth.reset_admin_password`. No camera URL or password was present.

## Substitution mechanism

The pinned Frigate image is 0.18.3. It substitutes single-brace `{FRIGATE_NAME}` placeholders from
the container environment in camera input paths and in go2rtc stream definitions. The bundled
go2rtc is 1.9.14, selected by the Frigate 0.18.3 Dockerfile.

| Fact | Source | Accessed |
| --- | --- | --- |
| Camera input paths and other typed fields use `substitute_frigate_vars`, which reads `FRIGATE_*` from the process environment and `/run/secrets` | `https://raw.githubusercontent.com/blakeblackshear/frigate/v0.18.3/frigate/config/env.py` | 2026-11-29 |
| go2rtc streams are formatted with `str.format(**FRIGATE_ENV_VARS)` before the go2rtc config is written, so the same `{FRIGATE_*}` placeholder works there | `https://raw.githubusercontent.com/blakeblackshear/frigate/v0.18.3/docker/main/rootfs/usr/local/go2rtc/create_config.py` | 2026-11-29 |
| The image bundles go2rtc v1.9.14 | `https://raw.githubusercontent.com/blakeblackshear/frigate/v0.18.3/docker/main/Dockerfile` | 2026-11-29 |

Bittern therefore uses one mechanism: the renderer emits `{FRIGATE_CAMERA_<ID>_RTSP_URL}` or
`{FRIGATE_CAMERA_<ID>_SUB_RTSP_URL}`, compose passes the mode 0600
`/var/lib/bittern/frigate/cameras.env` with `env_file`, and apply writes each complete profile URL
there. go2rtc's own `${ENV_VAR}` form is not used: Frigate replaces the braces first, and the pinned
Frigate explicitly rejects the `${VAR}` form in a go2rtc source unless arbitrary exec is enabled.

## Fix

- `FrigateStreamPlaceholder` is the only path by which a credentialed stream enters `config.yml`.
  It resolves main and sub through the same per-profile mapping that `FrigateCameraSecrets` gives
  apply, so the placeholder and the env line cannot disagree. A camera with one stream keeps one
  env var under both keys.
- The apply guard scans generated values and comments, never key names. A YAML file is parsed and
  the first field path is reported; a text file reports the line and its key. The message names the
  file and key, contains no value, and points at the renderer and the env file.
- `redact.Leaks` is the scan form of the redactor. It treats an exact registered value, a complete
  registered URL, a long literal substring, and a credential form as a leak. It does not treat a
  short username or password inside an ordinary word as a leak.
- Both `Apply` and `ApplyStaged` now register every camera account value with the guard. They use
  the same rule, so a manual apply and an update cannot disagree.
- A new golden, `tests/render/credentialed-profiles`, renders one credentialed camera with distinct
  main and sub profiles. A scan test reads every staged and live generated file except
  `cameras.env` and fails if any stored credential value appears.

## Tests

- `TestApplyStagedAcceptsCredentialedProfiles` is the field regression. It fails with the old guard
  message and passes after the fix.
- `TestApplyStagedGeneratedFilesCarryNoStoredCredential` scans every staged and live generated file
  for every value in the secrets document.
- `TestApplyGuardNamesTheFileAndKeyWithoutTheValue` asserts the message names
  `frigate/config.yml` and `cameras.driveway.ffmpeg.inputs[0].path`, contains no value, and points at
  the renderer.
- `TestCredentialedProfilesRenderOnePlaceholderPerProfile` and
  `TestGeneratedFilesContainNoCredentialURL` cover the renderer golden and all credentialed render
  fixtures.
- `TestLeaksMatchesValuesNotWords` fixes the scan semantics in the redactor package.

## Still unverified

- The QEMU update scenario was not rerun against a real device after this change.
- No real camera has supplied the two profiles used by the new golden. The renderer contract is
  proven; the ONVIF collection contract remains covered by the fake camera only.
