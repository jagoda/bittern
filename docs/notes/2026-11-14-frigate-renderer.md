# Frigate config, compose, and unit rendering

- Date: 2026-11-14
- Related: [ADR 0004](../adr/0004-docker-on-bare-metal-debian.md),
  [ADR 0014](../adr/0014-dedicated-recording-drive.md),
  [ADR 0016](../adr/0016-bittern-owns-frigate-config.md),
  [ADR 0018](../adr/0018-recording-capacity-pool.md),
  [Frigate assessment](../research/frigate-assessment.md),
  [schema validation](../../schema/validation.md)

## What landed

The BIT-003 renderer now emits `frigate/config.yml`, `compose/compose.yaml`, and
`systemd/bittern-frigate.service` for a configuration with at least one enabled camera. The product
policy lives in [defaults/frigate.yaml](../../defaults/frigate.yaml) and is embedded through the
asset copy step with the templates and schema.

- The image is `ghcr.io/blakeblackshear/frigate:0.18.2` pinned by the index digest
  `sha256:fd60f99ffd4eb6c42360ed4e14953e270586f239309ab3983e55b2e97ffac09a`, re-verified through
  the anonymous GHCR OCI registry API on 2026-11-14. The fixture manifest carries the same pin.
- The compose file uses host networking, the generated config mounted read-only, the configured
  media mount, a cache tmpfs, `no-new-privileges`, bounded json-file logs, and only the devices and
  groups selected by the detector and video decode policy.
- The unit is a oneshot. `ExecStart` runs `docker compose --file ... up --detach`, `ExecStop` runs
  `down`, and `ConditionPathExists` covers the config, compose file, and media path.
- `config.yml` carries the do-not-edit header, loopback listeners from ADR 0016, the database at
  `/media/frigate/frigate.db`, continuous and motion recording plus alert and detection events, all
  retained from `storage.recording.retention_days`. Snapshots are a separate Frigate section.
- Authentication is on, `auth.reset_admin_password` is pinned false, and `objects.track: [person]`
  remains marked provisional until the schema exposes object selection.
- A configuration with no enabled cameras emits none of the three files. Frigate with zero cameras
  is not a valid service, and first boot with an empty inventory stays independent of Frigate.

Golden cases now cover the four-camera CPU build, the POC GK41 with `coral_usb` and `vaapi`, a Hailo
plus QSV build, and a no-camera document. The golden suite asserts byte-identical repeat renders,
the shared header, direct camera URLs when no secret is referenced, and the device list per
detector.

## RTSP URL secret mechanism

Frigate 0.18.2 supports `{FRIGATE_*}` substitution only in fields typed as `EnvString`. The camera
input path is one of them: `frigate/config/env.py` implements `substitute_frigate_vars`, and
`frigate/config/camera/ffmpeg.py` types `CameraInput.path` as `EnvString`. The 0.18.2 reference
config documents that `cameras[].ffmpeg.inputs[].path` may contain a `FRIGATE_` environment
variable or Docker secret. Source and docs were read at tag `v0.18.2`
(`cfa08c56b23d23280c3d0a218e5a43182c97445b`).

The rendered config therefore uses a whole-URL placeholder, not a username or password fragment:

```yaml
cameras:
  front_door:
    ffmpeg:
      inputs:
        - path: '{FRIGATE_CAMERA_FRONT_DOOR_RTSP_URL}'
          roles:
            - detect
            - record
```

The compose file references `/var/lib/bittern/frigate/cameras.env` when at least one camera has
`credentials_ref`. Apply writes that file with mode 0600. Each line is:

```text
FRIGATE_CAMERA_<CAMERA_ID_UPPER>_RTSP_URL=<complete RTSP URL>
```

`render.FrigateCameraSecrets` exposes the camera id, the `credentials_ref` key, and the env var name
so the apply task does not have to reimplement the mapping. `render.FrigateCameraEnvPath` is the
shared path. The value at `credentials_ref` in `/etc/bittern/secrets.yaml` is a complete RTSP URL,
never a password. `schema/validation.md` records this contract.

## Apply interface still to wire

The renderer adds default targets for the Frigate config, compose file, env file, and unit. The
config target passes the pinned image to the existing Frigate config check. The following work is
deliberately left to the next apply change because this task does not change the transaction:

- Write `/var/lib/bittern/frigate/cameras.env` from the secrets file before the Frigate config
  check, or pass an equivalent env file to the check. Without it, Frigate rejects an unknown
  `FRIGATE_*` placeholder, which is the correct fail-closed behavior.
- Run `systemctl daemon-reload` after installing `bittern-frigate.service` and before starting it.
- Stop and remove the unit when the last camera disappears. The current transaction can remove files
  and restart units, but it has no dedicated stop step.

## Verification

`make check`, `make test`, `make render`, and `make schema` pass. The QEMU two-NIC harness was
re-run on 2026-11-14 after the renderer change: the addresses, camera-reachable, cam0-isolated, and
snapshot-reset tests passed in 43.3 s on KVM. The harness still uses the hand-written Frigate fixture
and was not switched to renderer output.

## What remains unverified

There is no Docker daemon in this container, so the rendered config was not run through
`python3 -m frigate --validate-config`, and the compose file was not started. The output was checked
against the 0.18.2 source and reference config, and the golden suite covers deterministic rendering
and the device mapping. The QEMU harness still uses the hand-written fixture under
`tests/fixtures/frigate/`; switching it to renderer output is a separate change.

Still unverified without Docker:

- The upstream config check accepts the rendered env-placeholder path when the env file exists.
- The oneshot starts, remains active, and stops the compose project cleanly under systemd.
- Device access works on hardware for Coral, OpenVINO, Hailo, VAAPI, and QSV.
- Frigate actually keeps `frigate.db` and recordings on the media mount with the config mount
  read-only.
