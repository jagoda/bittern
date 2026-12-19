# Frigate assessment

Assessed 2026-11-14. Re-verify before relying on versions, ports, flags or UI behavior. Every Frigate
figure below came from that assessment session and was not re-verified while writing this document, so
treat versions, defaults and UI details as claims to check before they become fixtures or code.

Re-checked for live view on 2026-11-26 against the 0.18.2 release and its bundled go2rtc
1.9.14. The quoted facts, URLs and access dates are in
[the live view verification note](../notes/2026-11-26-live-view-upstream-verification.md). The pin
moved to 0.18.3 on 2026-11-26; the release-note review and digest are in
[the 0.18.3 pin note](../notes/2026-11-26-frigate-0.18.3-pin.md). Re-checked for recordings and
playback on 2026-12-05 against the pinned 0.18.3; those facts are in
[the section below](#recordings-and-playback-verified-2026-12-05) and in
[the recordings-first slice note](../notes/2026-12-05-recordings-first-slice.md). Re-checked for the
container time zone and recording timestamps on 2026-12-12 against the same tag; those facts are in
[the time zone section](#time-zone-verified-2026-12-12).

Live config verification was re-checked on 2026-12-09 against the pinned 0.18.3 source and the Docker Compose
reference; those facts are in
[the section below](#live-config-verification-verified-2026-12-09).

Two claims in the original assessment were out of date and were corrected on 2026-12-05. Port 8971
binds loopback and is not a LAN service, and port 5000 is a loopback support path for `bitternd`;
both follow [ADR 0016](../adr/0016-bittern-owns-frigate-config.md) and `defaults/frigate.yaml`, not
the 0.18.2 exposure table. Live video is decided by
[ADR 0034](../adr/0034-live-view-owned-by-bittern.md), not by the 0.18.2 WebRTC recommendation, and
recorded video by [ADR 0043](../adr/0043-recorded-playback-uses-frigate-hls-through-the-agent.md).
The rest of the assessment remains dated 2026-11-14.

Verdict: adopt Frigate as the NVR engine, do not fork it, pin the image by digest, and gate every
Bittern release on upstream advisories and on config-migration tests for the pinned minor.

| Question | Answer |
| --- | --- |
| Use Frigate as the engine? | Yes, see [ADR 0003](../adr/0003-frigate-as-nvr-engine.md). |
| Fork or vendor the source? | No. Use the public API, UI and config as shipped. |
| Which version? | Latest stable at build time, pinned by digest, never `latest`. v1 floor is 0.18.3, the current stable release that fixes CVE-2026-123007. |
| Exposed to the LAN? | Nothing, since [ADR 0016](../adr/0016-bittern-owns-frigate-config.md): 8971 and 5000 both bind loopback, 1984 stays loopback and is dropped at the firewall, and the only LAN listener is the Bittern UI on 443. |

## Provenance and project health

- Origin: started by Blake Blackshear, public since January 2019. A single-maintainer-origin project
  that grew into a small core team around one strong lead.
- Scale (approximate): 37.5k stars, 3.8k forks, about 430 contributor entries. Contributor entries
  count anyone who ever landed a commit and overstate the active maintainer set.
- Core maintainers: Blake Blackshear, NickM-27, hawkeye217. Bus factor is the central project risk,
  since one or two people carry review, releases and security response.
- Funding: Frigate+ subscriptions at 50 USD per year fund development. No foundation, no company with
  an SLA, and no support contract Bittern could buy.
- Namespace: repository and images sit under a personal GitHub and GHCR namespace
  (`blakeblackshear/frigate`), which is a supply-chain and continuity risk, not a naming detail.
- Cadence: 0.17.0 on 2026-02-27, 0.17.2 on 2026-06-28, 0.18.0 on 2026-09-12, 0.18.2 on 2026-10-15,
  0.18.3 on 2026-11-19. Roughly two feature releases a year with patches between, and only the
  latest minor gets fixes.
  Sitting on an old pin quietly transfers upstream security risk onto us and the owner.

## Capabilities relevant to Bittern

- Detection and recording: object detection, zones, masks, retention, alerts versus detections,
  snapshot and clip review. This is the value we resell and the reason not to build our own pipeline.
- Streaming: go2rtc provides restream, WebRTC, MSE and HLS. WebRTC makes live view feel immediate, and
  restreaming reduces camera load.
- 0.17 added the Add Camera Wizard; 0.18 completed the settings UI, and most settings apply without a
  restart. `config.yml` remains the source of truth, and config validation exists as a CLI and an HTTP
  endpoint so Bittern can check a rendered or UI-edited config before restarting the container.
- Onboarding gap: the wizard does no ONVIF LAN discovery, and upstream closed the request as not
  planned (issue #21914). The user must already know the camera's address. Bittern therefore owns
  discovery: ONVIF WS-Discovery where the camera answers it and unicast ONVIF and RTSP probing from
  `cam0` as the reliable path, then DHCP reservations after adoption. A camera at a static vendor
  fallback address such as `192.168.1.64` uses the manual URL fallback.

## Recordings and playback (verified 2026-12-05)

Rechecked 2026-12-05 against the source of the pinned Frigate 0.18.3, its API schema, its nginx
config and its recordings documentation, rechecked the media names and the no-media answer on
2026-12-09 against the same pin, and rechecked the segment and VOD duration behavior on
2026-12-19 for the playback rate diagnosis. No image was run for this section, so every row cites the file or
the page it came from. The VOD paths below are read from that release and are part of every digest
review. The decision they support is
[ADR 0043](../adr/0043-recorded-playback-uses-frigate-hls-through-the-agent.md), and the screen decision
is [ADR 0044](../adr/0044-recordings-is-one-wall-with-one-time-cursor.md). The evidence trail, including
the slice scope, is in [the recordings-first slice note](../notes/2026-12-05-recordings-first-slice.md).

| Claim | Detail as verified on 2026-12-05 and rechecked on 2026-12-09 | Source |
| --- | --- | --- |
| Recordings are served as HLS VOD for an arbitrary range. | `GET /vod/{camera}/start/{s}/end/{e}/master.m3u8` returns a playlist for the range. A seek is a new playlist for a new range, not a byte range in one body. | Frigate 0.18.3 API schema and nginx config |
| The VOD media is fMP4. | The playlist references an initialisation segment and `.m4s` media segments, so a browser needs MSE or native fMP4 HLS, not a progressive download. | Frigate 0.18.3 API schema |
| Segments are keyframe aligned. | A segment starts on a keyframe, so the picture is accurate to the segment boundary and not to an arbitrary second. | Frigate 0.18.3 recordings docs |
| A range with no media answers 404 in 0.18.3. | The pinned nginx-vod route answers 404 for a range it cannot map. Older builds answered 502, so the agent maps both to "no recording in that range", never to an internal error. | Frigate 0.18.3 nginx config, rechecked 2026-12-09 |
| The fMP4 artifact names carry the nginx-vod suffixes. | Video-only playlists reference `index-v1.m3u8`, `init-v1-x3.mp4` and `seg-N-v1-x3.m4s`; an AAC variant uses `index-v1-a1.m3u8`, `init-v1-a1-x3.mp4` and `seg-N-v1-a1-x3.m4s`. The `-x3` suffix is specific to the nginx 1.30.7 and nginx-vod v1.9.1 build in 0.18.3; pre-0.18.3 names omit it. The master is `master.m3u8`. | Frigate 0.18.3 nginx config and nginx-vod v1.9.1, verified 2026-12-09 |
| Recordings summaries are available per camera and per day. | The recordings summary endpoints return recorded seconds per day, which is what lets a day control list only days that have recordings. | Frigate 0.18.3 API schema |
| Bounded segment queries answer a window. | `GET /api/{camera}/recordings` with a start and an end returns the segments in that window. The day control uses the summary; the rail queries the selected day once per displayed camera so its marks are positioned by minute. | Frigate 0.18.3 API schema |
| The clip endpoint cannot back a scrubber. | `GET /api/{camera}/start/{s}/end/{e}/clip.mp4` returns one MP4 for the whole range and does not honour `Range`, so a player cannot seek inside it. | Frigate 0.18.3 API schema and media handler |
| Frigate sends no CORS headers on media. | Neither the VOD responses nor the clip response carries `Access-Control-Allow-Origin`, so a browser on Bittern's 443 origin cannot fetch them cross-origin. A proxy is a requirement, not a convenience. | Frigate 0.18.3 nginx config and API handlers |
| `/vod` is behind the same auth check as the API. | nginx applies the API's auth rule to `/vod`, so 8971 refuses an unauthenticated request. On the loopback 5000 surface the route is reachable unauthenticated, which is how `bitternd` uses it, as it already does for the rest of the API under [ADR 0016](../adr/0016-bittern-owns-frigate-config.md). | Frigate 0.18.3 nginx config |
| Frigate's own multi-camera history does not open one full HLS session per camera. | It plays a preview MP4 built from recording preview frames instead. That is the upstream acknowledgement that N simultaneous sessions is the expensive shape, and it is why the recordings wall inherits the live layout ceiling. | Frigate 0.18.3 recordings docs |
| The recorded stream is one per camera. | Bittern's renderer emits one FFmpeg input per camera with the roles `detect` and `record` on the main profile path, and the schema has no per-stream recording choice, so there is no recorded sub stream to offer. | `agent/internal/render/frigate.go`, `agent/internal/render/live_test.go`, `schema/README.md` |
| Recordings copy video and use 10 second segments. | The default record output preset copies the video stream (`-c:v copy`), resets timestamps on each segment (`-reset_timestamps 1`) and sets `-segment_time 10`; the VOD helper snaps `clipFrom` back to the preceding keyframe and sends one clip per recording segment with its duration. | `frigate/ffmpeg_presets.py`, `frigate/api/media.py` at v0.18.3, checked 2026-12-19 |
| nginx-vod emits 10 second keyframe-aligned fMP4 HLS. | The pinned nginx configuration sets `vod_segment_duration 10000`, `vod_align_segments_to_key_frames on`, `vod_manifest_segment_durations_mode accurate` and `vod_hls_container_format fmp4`; the playlist's `EXTINF` values follow those durations. | `docker/main/rootfs/usr/local/nginx/conf/nginx.conf` at v0.18.3, checked 2026-12-19 |

Two consequences for the plan are recorded rather than assumed. A page may name a minute only where
the bounded queries returned one, because a range outside the data answers 404 rather than an empty
list. And the browser gets no Frigate URL, so the agent rewrites every playlist URI to its own media
path; the player never learns the upstream shape.

The preview-MP4 path is upstream's answer, not Bittern's. Bittern does not use it for playback, because
a preview stream is not the recording, and copying it would make the page claim a lower fidelity than
the disk holds. It is recorded here as the cost evidence it is.

## Time zone (verified 2026-12-12)

Rechecked 2026-12-12 against the pinned Frigate 0.18.3 source and the current documentation. The
pinned release is 0.18.3, published 2026-11-19. No image was run for this section; every row cites
the file or page it came from. The decision they support is
[ADR 0046](../adr/0046-appliance-zone-drives-camera-overlays.md), and the implementation evidence is
in [the time sync and timezone note](../notes/2026-12-12-camera-time-sync-and-timezone.md).

| Claim | Detail as verified on 2026-12-12 | Source |
| --- | --- | --- |
| A container zone is part of the documented installation. | The Docker compose example carries `environment: TZ: "UTC"` with the comment "Timezone", and the QNAP command tells the operator to replace the time zone value. | <https://docs.frigate.video/frigate/installation> |
| The container zone changes Python log timestamps. | `frigate/log.py` formats records with `%(asctime)s` and no explicit converter, so the logging module uses the process local time, which Docker derives from `TZ`. | `frigate/log.py` at v0.18.3: <https://github.com/blakeblackshear/frigate/blob/v0.18.3/frigate/log.py> |
| The container zone changes the local hour of the 02:00 region-grid refresh. | `get_tomorrow_at_time` uses `tzlocal.get_localzone()` and falls back to UTC with a warning when the zone cannot be read. The camera detect process calls it with hour 2 and refreshes the region grid when that local time passes. | `frigate/util/time.py` at v0.18.3: <https://github.com/blakeblackshear/frigate/blob/v0.18.3/frigate/util/time.py>; `frigate/video/detect.py` at v0.18.3: <https://github.com/blakeblackshear/frigate/blob/v0.18.3/frigate/video/detect.py> |
| The recording tree stays UTC. | The recordings documentation states the folder structure is `YYYY-MM-DD/HH/` in UTC time. | <https://docs.frigate.video/configuration/record> |
| Event and recording times are Unix epoch values. | The Event model stores `start_time` and `end_time` as datetimes, and the API selects them and uses `datetime(..., "unixepoch", ...)` for grouping and filtering. The UI converts the epoch for display. | `frigate/models.py` and `frigate/api/event.py` at v0.18.3: <https://github.com/blakeblackshear/frigate/tree/v0.18.3> |
| The API accepts an explicit timezone for hourly and VOD queries. | The VOD and preview routes take a timezone segment and convert the requested local hour to UTC; `vod_hour_no_timezone` uses `get_localzone_name()` when the caller omits it. | `frigate/api/media.py` at v0.18.3: <https://github.com/blakeblackshear/frigate/blob/v0.18.3/frigate/api/media.py> |
| The UI has its own display timezone. | `ui.timezone` is optional and defaults to the browser's local time; `ui.time_format` is `browser`, `12hour`, or `24hour`. | <https://docs.frigate.video/configuration/advanced/reference>; `frigate/config/ui.py` at v0.18.3: <https://github.com/blakeblackshear/frigate/blob/v0.18.3/frigate/config/ui.py> |
| Bittern renders the container zone. | The compose renderer writes `environment: TZ: <identity.timezone>`; the golden compose files carry the value. | `agent/internal/render/frigate.go`; `tests/render/*/expected/compose/compose.yaml` |

A disagreement between the container zone and the appliance zone therefore does not move the
recordings, but it does put Frigate's log lines and its 02:00 region-grid refresh in a different frame
of reference from the journal. The product keeps one value for the journal and the container; a
browser timestamp is a display of the same instant and not a third zone.

## Config environment substitution

Rechecked 2026-11-29 against the pinned Frigate 0.18.3 source and the go2rtc 1.9.14 it bundles.
Frigate substitutes single-brace `{FRIGATE_NAME}` placeholders from the container environment in
camera input paths and, before writing its go2rtc config, in go2rtc stream definitions. The
substitution source is `frigate/config/env.py`; the go2rtc preprocessing is
`docker/main/rootfs/usr/local/go2rtc/create_config.py`; the go2rtc version is selected in
`docker/main/Dockerfile`. Sources are recorded with the access date in
[the credentials note](../notes/2026-11-29-credentials-in-generated-config.md). Bittern supplies
the environment from the mode 0600 `cameras.env` through compose `env_file`, so `config.yml` carries
placeholders only. go2rtc's `${ENV_VAR}` form is not the path: Frigate formats the braces first and
rejects the `${VAR}` form in a restricted source.

## Live config verification (verified 2026-12-09)

Rechecked 2026-12-09 against the source of the pinned Frigate 0.18.3 and the Docker Compose
reference. No image was run for this section, so every row cites the file or page it came from. The
decision these facts support is [ADR 0045](../adr/0045-apply-verifies-live-engine-config.md).

| Claim | Detail as verified on 2026-12-09 | Source |
| --- | --- | --- |
| `GET /api/config` returns the resolved engine config. | The handler dumps the `FrigateConfig` model with `mode="json"`, `warnings="none"`, `exclude_none=True`, then replaces the detector map. The record block is part of that document. | Frigate 0.18.3 `frigate/api/app.py` |
| The record block field names are `enabled`, `continuous.days` and `motion.days`. | `RecordConfig.enabled` is a bool default `False`. `continuous` and `motion` are `RecordRetainConfig` values whose `days` field is a float default `0`. The product renderer writes all three explicitly. | Frigate 0.18.3 `frigate/config/camera/record.py` |
| The internal loopback listener answers `/api/config` without a login. | Nginx listens on the configured internal port and proxies to uvicorn on `127.0.0.1:5001`. The `/auth` endpoint treats a request whose `x-server-port` equals the configured internal port as `remote-user: anonymous`, `remote-role: admin`, so `allow_any_authenticated()` accepts it. Bittern pins `listen.internal: 127.0.0.1:5000`. | Frigate 0.18.3 `frigate/api/auth.py`, `docker/main/rootfs/usr/local/nginx/conf/nginx.conf`, and `defaults/frigate.yaml` |
| `docker compose up -d` does not recreate a container because a bind-mounted file changed. | Compose recreates an existing container when the service configuration or image changed. The content of a bind mount is not service configuration, so an unchanged compose file leaves the container running. | Docker Compose `up` reference, accessed 2026-12-09 |
| A file bind mount keeps the inode that was mounted. | A bind mount of a file attaches that file's inode. Replacing the host path by atomic rename leaves the container reading the old inode until the container is recreated. The rendered unit restarts with `docker compose down` then `up`, which is why apply uses a service restart. | Linux `mount(2)` bind-mount semantics and the rendered `bittern-frigate.service` template |

Two limits belong with these facts. The `/api/config` document is a resolved model, not the
generated YAML, so it is not byte-comparable with the host file. And the Compose row is a
reference review, not a container run; the QEMU assertion is still the integration proof.

## Security posture

Frigate assumes a trusted LAN and an operator who understands its ports. A non-technical owner
provides neither, so each exposure becomes a control or an accepted risk with an owner. The 8971 and
5000 rows were corrected on 2026-12-05 against [ADR 0016](../adr/0016-bittern-owns-frigate-config.md)
and `defaults/frigate.yaml`; the remaining rows are dated 2026-11-14.

| Exposure | Reality | Bittern control | Owner |
| --- | --- | --- | --- |
| 8971/tcp | Authenticated UI and API over TLS, bound to loopback by `defaults/frigate.yaml` under ADR 0016 | Loopback bind only; no LAN ingress; firewall drop | network |
| 5000/tcp | Unauthenticated admin by design, bound to loopback by `defaults/frigate.yaml`, used by `bitternd` | Loopback bind only, never published, firewall drop; the browser reaches media through the 443 proxy | runtime |
| 1984/tcp | go2rtc, unauthenticated | Loopback only, firewall drop, absent from templates | runtime |
| Container user | Runs as root | Accepted risk; minimal mounts, no Docker socket | runtime |
| Admin password | Printed in logs at start | Redact in log views and support bundles | agent |
| Auth/RBAC bugs | 2026 cluster, viewer-to-root RCE fixed in 0.18.2 | Pin floor 0.18.3, no viewer accounts | release |
| NGINX2Root | CVE-2026-123007, unauthenticated HTTP/2 RCE as root, fixed in 0.18.3 | Pin floor 0.18.3, loopback listeners, firewall drop | release |
| Advisories | Published upstream, none recorded as actively exploited here | Advisory gate before every release | release |

Frigate runs as root in its container because device access and the legacy port push it there. We
shrink the blast radius with a minimal root filesystem, no Docker socket, no host mounts beyond
config, media and devices, and a host firewall that does not trust the container. Sidecar services are
attack surface too, as the go2rtc exec RCE showed, so the whole container is untrusted from the host.
The 2026 cluster matters more than its individual bugs: auth paths in a fast-moving UI get less
scrutiny than streaming code, and an auth proxy in front of 5000 would hide that, not fix it.

## Privacy posture

| Feature | Upstream default | Data leaving the appliance | Bittern default |
| --- | --- | --- | --- |
| Anonymous analytics | Off, opt-in | Daily JSON; no names, labels, IPs or credentials; kept 60 days | Off |
| Version check | On, calls `api.github.com` | Version and source IP to GitHub | Explicit choice (OQ-12), default off |
| Model downloads | One-time at start | Model requests to upstream hosts | Prefetch where licenses allow |
| STUN for WebRTC | On, `stun.l.google.com` | Public IP and timing to Google | Only for remote WebRTC; LAN and tailnet first |
| Push notifications | Off until configured | Subscription metadata to browser push services | Off; document the trade-off |
| Frigate+ | Off | Snapshots and video, kept indefinitely unless erased, stored in the US | Not supported by default |
| GenAI descriptions | Off | Thumbnails to OpenAI, Gemini or Azure; local Ollama possible | Off; local-only documented, not v1 |
| Face recognition, LPR | Off | Local biometric data, stays on device | Off; warn before enabling |

Version check is the default that surprises people: it phones GitHub, and it is disabled with
`telemetry.version_check: false`. Set it explicitly and show the consequence in the UI rather than
inheriting whatever upstream ships. Local-first is not offline, so the appliance also needs a visible
"what leaves this box" page and one place to switch each channel off.

## Licensing and trademark

- Frigate source is MIT: embedding, modifying and redistributing the container is allowed with
  attribution and the license text. go2rtc is MIT as well.
- Frigate, Frigate NVR and Frigate+ are trademarks of Frigate, Inc. The policy requires forks and
  derived products to rename and remove the logo. Bittern complies: independent name, no logo,
  independent-project disclaimer.
- Frigate+ models are licensed only for cameras the licensee owns or operates, and the terms prohibit
  customer-site deployment and hardware bundling without a commercial license. Handing an appliance
  to a relative or client is not clearly "own or operate", so Frigate+ stays out of the default
  image; see OQ-07.
- Default bundled detection models are Apache-2.0. Verify each model before redistributing it in our
  image and keep [THIRD_PARTY_NOTICES.md](../../THIRD_PARTY_NOTICES.md) current per release.
- ffmpeg builds shipped with Frigate are GPL, so distribution means honouring source-offer
  obligations for those binaries. That does not make Bittern's code GPL, but the combination needs a
  license review before the first release.
- Bittern's own license is MIT as of 2026-11-14
  ([ADR 0013](../adr/0013-branding-and-licensing-constraints.md)). The MIT grant covers Bittern's code
  and documentation, not the Bittern name or logo.

## Operational fit

- Image: `ghcr.io/blakeblackshear/frigate`, pinned by tag plus digest, mirrored to a registry Bittern
  controls if we can, with an SBOM per release.
- Networking: host networking is required for mDNS, ONVIF discovery, WebRTC and DHCP-dependent camera
  behaviour, and it removes Docker NAT from the picture. The host firewall, not Docker, is therefore
  the boundary, and Docker address pools must avoid LAN, camera and Tailscale ranges.
- Hardware: `/dev/dri` for VAAPI/QSV decode and detect, `/dev/bus/usb` for a Coral USB, `group_add`
  with the numeric Debian `video` (44) and `render` (992) GIDs, `shm_size` sized for camera count
  and resolution.
- Storage: recordings and snapshots on the data disk, SQLite state on fast local storage, config in a
  small backed-up directory. Retention belongs in the UI, because disk exhaustion is the likeliest
  field failure.
- Upgrades: container replacement plus config and database migration at start. Frigate migrates its
  own database, so our transaction backs up config and database, then verifies health afterwards.
- HA add-on prior art: the community add-on runs under the Supervisor with config at
  `/addon_configs/ccab4aaf_frigate/config.yml` and needs protection mode off (Full Access) for device
  access. Useful for config paths and pitfalls, not a substrate: HAOS gives no control over two NICs,
  firewall, update timing or first run, and the owner must learn Home Assistant. See OQ-08.

## Implications for Bittern

1. Advisory gate: block releases with an open high or critical advisory against the pinned version,
   and record any exception.
2. Pin 0.18.3 or later by digest, mirror images, and treat tracking the latest minor as a release gate.
3. Never publish 5000, 8971 or 1984. Template `listen.internal: 127.0.0.1:5000` and
   `listen.external: 127.0.0.1:8971`, as `defaults/frigate.yaml` does, and drop them at the host
   firewall.
4. Allow only 443 from LAN and tailnet; default-deny everywhere else. Port 8555 is not allowed because
   live view does not use WebRTC ([ADR 0034](../adr/0034-live-view-owned-by-bittern.md)), and 8971 is
   not a LAN service under [ADR 0016](../adr/0016-bittern-owns-frigate-config.md).
5. Decide version check explicitly (OQ-12), default off unless updates need it, and show it in the UI.
6. Disable analytics, Frigate+, GenAI and push in default templates; each is opt-in with a written
   data-flow note.
7. Back up `config.yml` before UI writes, mirror camera inventory, and detect drift rather than
   overwriting either side.
8. Maintain a camera compatibility matrix covering gateway requirements, NTP option 42, ONVIF auth,
   discovery layer and RTSP path under OQ-10 and the evidence rules in
   [ADR 0024](../adr/0024-onvif-discovery-levels.md) and [the camera matrix](../notes/camera-matrix.md).
9. Implement layered ONVIF discovery on `cam0` (BIT-008), with WS-Discovery where it works, unicast
   ONVIF and RTSP probing as the reliable path, and manual address plus RTSP credentials as the
   always-available baseline, because upstream does not.
10. Test config and database migration for every Frigate minor in QEMU before shipping a bundle.
11. Keep Frigate+ out of the default image and out of hardware bundles without a commercial license.
12. Redact the admin password from logs and support bundles, and rotate it at first boot.

## Alternatives considered

Detail and rejection reasons are in [options-considered.md](options-considered.md).

| Option | One-line verdict |
| --- | --- |
| Frigate | Chosen: best detection, streaming and UI for the effort. |
| Scrypted NVR | Paid per camera, hostile to a give-away appliance. |
| ZoneMinder | Mature but dated and CPU-heavy. |
| Shinobi | Small team, slow cadence, uncertain future. |
| Viseron, Moonfire, OpenNVR | Toolkit, no AI, and new plus AGPL. |
| Build our own | Years of work to reach Frigate's streaming quality. |

## Sources

Upstream pages relied on, with the caveat that specific URLs were not re-checked while writing:

- Documentation: <https://docs.frigate.video>; project site: <https://frigate.video>
- Repository, releases, security policy and advisories: <https://github.com/blakeblackshear/frigate>
  (see the releases, `security/policy` and `security/advisories` pages)
- ONVIF discovery issue, closed as not planned:
  <https://github.com/blakeblackshear/frigate/issues/21914>
- HA add-on repository: <https://github.com/blakeblackshear/frigate-hass-addons>
- Frigate docs, camera setup, configuration reference, hardware acceleration and storage pages
  (specific URLs not confirmed here).
- Frigate+ terms of service and model license (URL not confirmed), and the Frigate trademark policy,
  linked from the project site and repository.

Sources added on 2026-12-05, all accessed that day:

- Frigate 0.18.3 API schema, recordings, VOD and clip paths:
  <https://github.com/blakeblackshear/frigate/blob/v0.18.3/docs/static/frigate-api.yaml>
- Frigate 0.18.3 recordings documentation:
  <https://github.com/blakeblackshear/frigate/blob/v0.18.3/docs/docs/configuration/record.md>
- Frigate 0.18.3 nginx config, the `/vod` auth rule:
  <https://github.com/blakeblackshear/frigate/blob/v0.18.3/docker/main/rootfs/usr/local/nginx/conf/nginx.conf>

Sources added on 2026-12-09, all accessed that day:

- Frigate 0.18.3 `/api/config` handler:
  <https://github.com/blakeblackshear/frigate/blob/v0.18.3/frigate/api/app.py>
- Frigate 0.18.3 internal-port authentication and the `/auth` headers:
  <https://github.com/blakeblackshear/frigate/blob/v0.18.3/frigate/api/auth.py>
- Frigate 0.18.3 record config field definitions:
  <https://github.com/blakeblackshear/frigate/blob/v0.18.3/frigate/config/camera/record.py>
- Frigate 0.18.3 nginx upstream and `/api` auth rules:
  <https://github.com/blakeblackshear/frigate/blob/v0.18.3/docker/main/rootfs/usr/local/nginx/conf/nginx.conf>
- Docker Compose `up` reference, container recreation on configuration change:
  <https://docs.docker.com/compose/reference/up/>
- Docker bind mounts:
  <https://docs.docker.com/engine/storage/bind-mounts/>
- `mount(2)` manual, bind mount semantics:
  <https://man7.org/linux/man-pages/man2/mount.2.html>

All figures, dates and defaults are as recorded on 2026-11-14 except where a row names a later
verification date, and were not re-verified here; where a public URL could not be confirmed, the source
is described rather than invented.
