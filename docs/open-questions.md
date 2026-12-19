# Open questions

This is the register of decisions Bittern has not made, plus the record of the few decisions answered
in place in a design document. An open question is not a decision: nothing in this file authorises
an implementation choice. An answered row is a decision with a date, a link to the document that
states it, and its evidence; it authorises only what that document states. Agents must not silently
pick an answer, infer one from a ticket, or write code that hard-codes one option while the question
is open. If work needs an answer, stop and ask, or write the ADR that settles it.

How to use it:

- Every question has a stable ID, OQ-01 onward, and IDs are never reused. Reference the ID in
  commits, tickets and ADRs.
- Answer by writing an ADR. Then delete the row from the table and record it under "Resolved
  questions" with a link to the ADR. A token or component decision that
  [the design-system change classes](design/evolution.md#change-classes) record in a design document
  needs no ADR; keep its row and put the answer in the last cell.
- Update the "Next step / owner" cell as work happens, so the next agent knows where the thread is.
- Keep questions small enough to answer. If an entry has become two decisions, split it and assign a
  new ID; do not recycle old IDs.
- Review the register at every phase gate in the implementation plan. A question nobody has touched for
  two phases is either deferred on purpose or forgotten; say which.

Reading the columns:

- **Question** is the decision, phrased as a question with a single answer.
- **Why it matters** says what breaks or stalls while it stays open. **Blocking** marks work that
  cannot start, not work that is merely inconvenienced.
- **Options** is the shortlist already discussed, not an exhaustive survey. Adding an option is fine;
  deleting one needs a reason in the ADR.
- **Next step / owner** is the next concrete action and the role accountable for it, not the person
  who happens to be reading.

Blocking status, stated honestly:

- OQ-02 (agent language) was resolved on 2026-11-14 by [ADR 0015](adr/0015-agent-language.md), so it
  no longer blocks public release. OQ-01 (license) was resolved on 2026-11-14. OQ-24 (unconfigured
  recording media) was resolved on 2026-11-14 by schema version 2, which makes an empty
  `storage.recording.drives` list the explicit unconfigured state.
- Hardware-in-loop testing and the BOM are blocked by OQ-09. QEMU work can proceed without it.
- OQ-26 (touch-target floor), OQ-27 (360 or 390) and OQ-28 (screenshot retention) were answered on
  2026-11-21 and are no longer blocking. The decisions are in their register rows below and in
  [tokens.md](design/tokens.md#target-size), [review.md](design/review.md#widths) and
  [review.md](design/review.md#screenshots). OQ-29 (route coverage) has a provisional working rule
  since 2026-11-17: each UI ticket adds its routes to the manifest in the same change, and the drift
  test fails a missing route.
- OQ-30 (bulk camera add) does not block BIT-029: the sequential path is the interim path, and the
  question decides whether a batch flow is needed for the four-camera MVP. The camera step's list and
  its single review are specified as of 2026-11-21, so the open part is narrower: whether one search
  pass may adopt several selected cameras at once.
- OQ-31 (boot on a missing recording drive) was answered on 2026-11-21 by
  [ADR 0028](adr/0028-missing-recording-drive-and-boot.md). The stopgap mount options, the Frigate
  start gate and the status states are decided; BIT-012 still decides the product pool mounts.
- OQ-32 (the header destination after first run) and OQ-33 (linkable and transient states) do not
  block BIT-036, which fixes the current flow contradictions. OQ-32 decides what replaces `Setup`
  once a configuration surface exists; [ADR 0048](adr/0048-owner-configuration-plane.md) now supplies
  the surface (Accepted 2026-12-14), so only the placement and the `Setup` removal remain. OQ-33
  decides the state-by-state linkability assignment, which BIT-014 declares for the operation view
  when it lands.
  Accepting ADR 0027 does not mandate either change.
- OQ-34 (what `payload.sha256` covers) was answered on 2026-11-22 by
  [ADR 0031](adr/0031-update-channel-on-github-releases.md). The payload is a files-only archive,
  `payload.sha256` is its digest exactly as distributed, and the manifest lists per-file digests.
  OQ-35 (delivery model and supported base) is new and does not block the release-channel or
  transaction core. It becomes blocking before the first device that is not the maintainer's.
- OQ-36 (the publish dry run and the `beta-draft` key) was resolved on 2026-11-22 by
  [ADR 0033](adr/0033-dispatch-driven-release-trigger.md). Both `beta-draft` and `beta` admit the
  `app-beta-*` tag and the `main` branch, so the dispatch release, the dry run, and the tag-push
  fallback all reach the environment they need. The temporary dry-run policy procedure is retired.
- OQ-57 to OQ-61 are the configuration-plane questions from
  [ADR 0048](adr/0048-owner-configuration-plane.md). None blocks the documentation slice or the ADR
  review. The OQ-57 to OQ-60 provisional defaults ship in schema version 4, so they no longer block
  the `/ui/configuration` surface in BIT-026, and a different answer needs a later schema version
  with a migration. OQ-61 stays with OQ-32 and BIT-036 and does not block the route.
- OQ-62 to OQ-65 are the event-review deferrals from
  [ADR 0047](adr/0047-event-review-and-review-bands-on-playback.md). None blocks the events slice in
  [BIT-024](plan/implementation-plan.md#bit-024-event-list-and-review); the slice ships the
  provisional defaults named in their rows, and a different answer is a later change rather than a
  silent choice.
- OQ-66 to OQ-71 are the kiosk follow-ups from
  [ADR 0049](adr/0049-kiosk-mode-authentication-and-boot-state.md), accepted and implemented on
  2026-12-19. OQ-66 (cage/Chromium and the unprivileged `bittern-kiosk` user), OQ-67 (loopback TLS
  listener `127.0.0.1:8443` with certificate SPKI pin) and OQ-71 (schema v5 `kiosk.idle_timeout`,
  default `15m`, range `1m` to `12h`) are answered by the landed implementation. OQ-68 is partly
  implemented: the tty2 `bittern console-login` escape hatch using the existing administrator
  password exists, and the `bittern-admin` OS account and tunnel-only OpenSSH model for the opt-in
  WireGuard path from [ADR 0050](adr/0050-wireguard-remote-access-and-tunnel-only-ssh.md) landed on
  2026-12-19; see the
  [implementation note](notes/2026-12-19-wireguard-remote-access-implementation.md). No QEMU or HIL
  verification has been run yet. The Tailscale SSH policy conflict between
  [ADR 0009](adr/0009-remote-access-via-tailscale.md) and BIT-022 and lost-administrator-password
  recovery without erasing recordings remain open. OQ-69 (QEMU display/input) and OQ-70
  (display/touch BOM) remain open for HIL and real-hardware verification. [OQ-72](#register) tracks
  WireGuard and tunnel-SSH verification scope without duplicating OQ-69 or OQ-70.
- Nothing blocks the P0 and P1 documentation, schema and skeleton work in
  [the implementation plan](plan/implementation-plan.md). OQ-19 (recording-drive redundancy),
  OQ-20 (upstream time sources), OQ-21 (audio capture), OQ-22 (device I/O boundary), OQ-38 (the
  gated advanced view) and OQ-39 (the PTZ command path) are not blocking the shipped surfaces.
  OQ-41 to OQ-43 (camera time capability, the ONVIF authentication window and the POSIX zone shape)
  do not block adoption either: [ADR 0035](adr/0035-appliance-as-time-authority.md) adopts a camera
  whether or not it accepts time, and the camera matrix supplies the evidence later.
  OQ-44 to OQ-46 (bench decode capacity, the bench camera's ONVIF profiles and the dropped-frame
  signal) do not block the live grid: [ADR 0037](adr/0037-nvr-grid-per-pane-quality-and-full-screen.md)
  ships the priors and the one-stream degradation, and the bench runs revise them.
  OQ-47 to OQ-50 (ONVIF media precedence, the HTTP `Date` clock bootstrap, per-camera authentication
  methods and the high and low stream rule) are the compatibility follow-ups. None blocks adoption:
  the manual RTSP floor works while an answer is open. OQ-52 (the recordings URL minute form) does not
  block the first recordings slice: the shipped epoch form passes reload, bookmark and paste, and the
  readable form is a follow-up. OQ-55 (whether an apply outcome degrades the overall status) does
  not block the status-page banner: the banner is the same either way, and the provisional rule
  keeps the overall state independent until the status contract review.
  OQ-23 (live video path) was resolved on 2026-11-26 by
  [ADR 0034](adr/0034-live-view-owned-by-bittern.md). OQ-25 (local kiosk UI) was answered by owner
  direction on 2026-12-19 and is recorded in the accepted
  [ADR 0049](adr/0049-kiosk-mode-authentication-and-boot-state.md); the kiosk implementation landed
  on 2026-12-19 (see [the implementation note](notes/2026-12-19-kiosk-mode-implementation.md)), and
  its remaining verification and recovery follow-ups are OQ-68 to OQ-70. The renderer uses
  provisional defaults where it needs an answer.

## Register

| ID | Question | Why it matters | Options | Next step / owner |
| --- | --- | --- | --- | --- |
| OQ-04 | Which OS A/B update mechanism? | Update safety and rollback are core promises; the choice shapes the image and signing chain. | systemd-sysupdate (in-tree, signed, simple); RAUC (bundle format, bootloader integration); Mender (hosted control plane). | Prototype sysupdate on a QEMU image, compare with RAUC; ADR; owner: image. The proposed [ADR 0030](adr/0030-ab-from-the-first-image.md) assumes A/B from the first image but leaves the mechanism here; this question stays open until the image ADR is accepted. The delivery model and supported base are [OQ-35](#register). |
| OQ-05 | Is A/B present from day one, or added later? | Effort versus bricking risk; P3 exit criteria depend on it. | A/B from the first image; single slot with USB recovery first. | Decide together with OQ-04; owner: maintainer. The proposed [ADR 0030](adr/0030-ab-from-the-first-image.md) proposes A/B from the first image; this question stays open until the ADR is accepted. The delivery model and supported base are [OQ-35](#register). |
| OQ-06 | Disk encryption, secure boot and TPM? | Footage and secrets at rest; TPM ties an image to hardware and complicates recovery and resale. | LUKS with TPM2 unlock; LUKS with passphrase; no encryption in v1; secure boot via shim. | Threat-model addendum to ADR 0010; owner: security. |
| OQ-07 | Do we support Frigate+ models and buy a commercial license? | Better models and funding for upstream, but the terms restrict customer-site deployment and hardware bundling. | No Frigate+; owner-supplied key only; commercial license for a paid SKU. | Ask Frigate, Inc. directly; decide before any paid SKU; owner: maintainer. |
| OQ-08 | Do we ship a Home Assistant add-on? | Reaches HA users, but needs Full Access and a different config path, and splits the test matrix. | No add-on in v1; document the community add-on; first-party add-on later. | Revisit after P4; owner: maintainer. |
| OQ-09 | Which hardware SKU and BOM? | **Blocking** for HIL testing, driver and thermal validation, PoE budget and price. | N100 mini-PC, dual 2.5GbE, 8-port PoE switch, 4 TB HDD, UPS; N305 for more cameras. | Buy one reference unit, publish the BOM; owner: maintainer. |
| OQ-10 | Which cameras are supported? | Field success depends on quirks (gateway requirement, NTP option 42, ONVIF auth); support load scales with the list, and a claim without evidence is guesswork. | A tested matrix with quirks and the manual fallback; community reports only; no list. | Maintain the [camera matrix](notes/camera-matrix.md) from BIT-008 probe data and field runs: record model, firmware, discovery layer, auth, profile and RTSP path, and turn each quirk into a row and a test. [ADR 0024](adr/0024-onvif-discovery-levels.md) makes manual address plus RTSP the baseline. The POC slice already supplies address, MAC, the ONVIF name scope and layer results; profile and media evidence remain open. Owner: QA. |
| OQ-11 | Is there a multi-site or fleet control plane? | Decides whether Bittern is one appliance or a product line with hosted operations. | Per-device only; signed bundle pull from CI; hosted control plane. | Defer to P4; revisit with tailnet-based support; owner: maintainer. |
| OQ-12 | What are the telemetry and update-check defaults? | The privacy promise versus update awareness; upstream version check is on by default. | All off with manual checks; update-check only against our server; opt-in diagnostics. | Install policy is proposed in [ADR 0021](adr/0021-security-updates.md). The on-demand channel check and manual rollback landed in [the update channel and rollback slice](notes/2026-11-22-update-channel-and-manual-rollback-slice.md); automatic periodic checking, its default interval, and telemetry remain open. Decide with the privacy ADR; owner: security. |
| OQ-13 | What support and warranty model? | Determines docs, remote access, reset design and price; also who answers the phone. | Best-effort community; paid support; reseller warranty; none. | Define before the first handoff; owner: maintainer. |
| OQ-14 | Is the name and domain clear? | Needed for repository, docs, registry, signing identity and any trademark filing. | `bittern.dev`, `bittern.io`, `bittern.org`; alternate bird names if taken. | Search trademarks and registries; owner: maintainer. |
| OQ-15 | Are 8554 (RTSP restream) and Home Assistant access exposed by default? | Convenience versus attack surface; HA integration expects reachable streams. | Closed by default; open on LAN; open on tailnet only. | The BIT-003 renderer closes 8554 by default; decide before exposing it, owner: network. |
| OQ-16 | How are recordings backed up off the appliance? | The recording pool has no redundancy and v1 has no backup path ([ADR 0014](adr/0014-dedicated-recording-drive.md), [ADR 0018](adr/0018-recording-capacity-pool.md)); a failed member loses its share, and losing the pool loses all footage, but cloud breaks local-first. The primary recording target is decided; this question covers backup only. | Local USB or NAS copy target; optional S3-compatible target; both. | Decide after P2; owner: maintainer. |
| OQ-17 | Localization and accessibility scope? | Non-technical owners may not read English; accessibility is a quality bar, not a feature. | English only in v1; i18n framework from the start; a11y audit before P4. | Decide localization and the wider accessibility scope, then record it in a follow-up ADR; baseline accessibility is fixed by [ADR 0019](adr/0019-ui-stack.md); owner: frontend. |
| OQ-18 | What is the target price? | Drives BOM, license, support model and whether Frigate+ is viable. | At cost; 300-500 USD; 800 USD and up with support. | Estimate from the BOM after OQ-09; owner: maintainer. |
| OQ-19 | Does the recording pool need redundancy? | **Not blocking.** Capacity scaling is decided by [ADR 0018](adr/0018-recording-capacity-pool.md); redundancy is not. The pool has no redundancy, so a failed member loses its share of footage, and mirroring adds cost and complexity and does not replace backup. | Keep the non-redundant pool; mirror a second recording drive; external backup target. | Revisit after field data; owner: maintainer. |
| OQ-20 | Which upstream time sources should chrony use on `lan0`? | NTP is an unsolicited outbound flow in the default path, and schema version 2 has no time-source field. A public pool has privacy and availability trade-offs. | Public pool (`pool.ntp.org`, the provisional renderer default); NTP servers supplied by DHCP on `lan0`; a vendor-operated set; owner-supplied addresses. | Decide with the privacy and egress review; owner: runtime. The appliance half of ADR 0035 renders `bindacqdevice lan0` with `pool pool.ntp.org iburst` as the provisional source set, so a future choice changes the rendered source lines and the golden renders, not the serving model. |
| OQ-21 | Should the appliance capture camera audio, and under what privacy posture? | **Not blocking.** Audio can capture private conversations and changes retention, data flow, and the privacy page. | No audio in v1; off by default with explicit enablement and a data-flow note; on by default. | Write the privacy and data-flow note from [ADR 0010](adr/0010-security-and-privacy-posture.md) before any audio field ships; owner: security. |
| OQ-22 | Does `bitternd` own relays, alarm inputs, and audio, and how do Frigate events reach them? | **Not blocking.** Device I/O needs one privileged boundary; wiring Frigate directly to GPIO or relays would bypass the renderer and the trust model. Hardware choice depends on OQ-09. | `bitternd` owns device I/O; a separate privileged helper; direct Frigate integrations or MQTT. | Decide with OQ-09 and write an ADR; see [extension points](notes/2026-11-14-extension-points.md); owner: runtime. |
| OQ-26 | What is the minimum touch-target size for the Bittern UI? | BIT-020 says only "touch-friendly", so the browser check cannot pass or fail a control and the same layout work may be done twice. WCAG 2.2 AA SC 2.5.8 sets 24 by 24 CSS pixels as the minimum; Apple and Material guidance use 44 pt and 48 dp; a 44 pixel floor changes row heights and control spacing on every page. | 24 by 24 CSS pixels, the WCAG 2.2 AA floor; 44 by 44 CSS pixels, common practice and stricter for touch; 24 as the hard floor with 44 for primary actions; no numeric floor, review only. | **Answered 2026-11-21, by role.** 44 by 44 CSS pixels for navigation, action rows and any whole-row target; 24 by 24 as the hard floor for every other interactive control, including a link inside a sentence, which WCAG 2.2 AA SC 2.5.8 exempts and this system still holds to 24. Hit area counts, visual size does not. [tokens.md](design/tokens.md#target-size) states the rule with `--touch-target` and `--touch-target-min`, and [components.md](design/components.md) states it per component. Evidence: the warning set at the provisional 24 floor on 2026-11-21, where every warning was a target below 44 and the flagged links were single-line text links at 27 to 32 high while the candidate radio was 24 by 24; the count is in the evidence note below rather than in this cell. History: [ADR 0025](adr/0025-browser-check-for-the-responsive-ui.md) provisionally failed below 24 and warned below 44, and the screens were measured on 2026-11-21. Owner: frontend. |
| OQ-27 | Is the responsive scope 360 or 390 CSS pixels wide? | BIT-020's scope says the layout works from a 360 CSS pixel phone, its acceptance and the UX-8 principle measure at 390 by 844, and the [UI README](../ui/README.md) says 360 to 390. A check at 390 alone can pass a layout that breaks at 360, so a green run at one width does not prove the stated scope. The browser check measured both widths; the acceptance width was the open part. | Check 390 only, matching acceptance; check 360 only, matching scope; check both widths; keep 360 as the design floor and 390 as the acceptance width. | **Answered 2026-11-21.** 360 CSS pixels is the supported minimum and a floor that must pass. Both 360 and 390 are acceptance widths; the check measures 360 by 800, 390 by 844, 1280 by 800 and 1920 by 1080. [review.md](design/review.md#widths) states the four widths and their roles, and [patterns.md](design/patterns.md#cross-pattern-rules) carries the per-screen rule. Evidence: the 2026-11-17 run checked 51 screens at three widths and found 5 failures at 360, all on the status action row, fixed in `ui/static/bittern.css`; the re-run passed 51 screens at 360, 390 and 1280 with 0 failures, and the four-width run measured 68 route-width screens. 360 sits below every layout breakpoint (38rem, 44rem, 60rem), so neither phone width is a midpoint sample. History: [ADR 0025](adr/0025-browser-check-for-the-responsive-ui.md) provisionally measured 390 only, and 360 was added on 2026-11-17. Owner: frontend. |
| OQ-28 | Are browser-check screenshots committed, gitignored build artifacts, or only linked? | BIT-020 requires a screenshot per screen and says the screenshots are checked in with the browser test or linked from the UI README. A binary per route and width on every change is repository weight and review noise; an artifact that is not kept cannot be compared later, and a link can rot. | Commit them under `tests/browser/screenshots/`; keep them as gitignored artifacts under `build/`; commit none and link a per-run artifact directory; commit a curated set per release. | **Answered 2026-11-21.** Per-run images stay gitignored working artifacts under `build/ui-screenshots/`, and a curated set is attached to each gate result or release, not committed per change. [review.md](design/review.md#screenshots) states the retention rule and where the curated set goes. Evidence: a per-run set is 68 default full-page images (17 screens from 13 routes at four widths) plus an `-expanded` copy for each screen with a closed disclosure, and `/build/` already covers the directory; [tests/browser/README.md](../tests/browser/README.md) records how the images are written. History: BIT-020 landed on 2026-11-17 and wrote the gitignored directory, which was the de facto option, and no screenshot has been committed. Owner: maintainer. |
| OQ-29 | How do later UI tickets extend the browser check route list? | Updates, logs, support, reset and live view do not exist yet, so the check cannot cover them, and BIT-022, BIT-023, BIT-024, BIT-025, BIT-030 and BIT-031 all cite the BIT-020 checks. Without a rule each ticket either adds routes ad hoc or silently stays uncovered. | Every UI ticket adds its routes to the manifest in the same change; a separate coverage ticket per surface; the check derives routes from the UI README route table; no extension until the surface exists. | Answered provisionally on 2026-11-17: every UI ticket adds its routes to the [browser-check manifest](../tests/browser/routes.json) in the same change, and the manifest drift test fails a missing route instead of letting it stay unnoticed. This is a working rule, not a review decision, so it stays provisional; owner: frontend. |
| OQ-30 | Is bulk camera add in scope for v1, and if so what is the batch flow? | The [Level 2 hardware run](notes/2026-11-17-level2-hardware-run.md) reported that the one-camera-at-a-time flow will not support adding many cameras at once. The MVP asks for four cameras in under 30 minutes, and a batch flow changes discovery, credential collection, reservation writing, review, apply atomicity and failure handling. | Sequential add from the listing ([BIT-029](plan/implementation-plan.md#bit-029-multi-camera-inventory-and-add-from-listing)); select several discovered cameras and adopt them in one batch; import a list of addresses and credentials; defer bulk add until measured evidence shows sequential add misses the budget. | Measure the sequential add time after BIT-029, then decide against the four-camera MVP budget; owner: frontend. The camera step's list and one Review are specified on 2026-11-21 ([flows.md](design/flows.md#the-camera-step)), so only the arity of one search pass remains open; see the evidence note below. |
| OQ-32 | Which destination replaces `Setup` in the header after the first run completes? | `Setup` stays in the header after setup completes and is the only route to change configuration. [ADR 0027](adr/0027-flow-layer-above-patterns.md) says a completed flow is absent from the header (N5), and a rename with no configuration surface would relabel the first-run wizard instead of replacing it. | Keep the entry and rename it `Configuration` when a configuration surface exists; hide it until a configuration surface exists; leave it as it is and record the intent. | Leave the header unchanged for now and let [BIT-036](plan/implementation-plan.md#bit-036-first-run-and-flow-contradictions-from-the-flow-layer) own the rename and the configuration surface; [ADR 0048](adr/0048-owner-configuration-plane.md) is Accepted and supplies the destination; N3 fixes its name, so the placement and the `Setup` removal stay this row's. See the note below. Owner: frontend. |
| OQ-33 | Which UI states must be stable URLs, and which are transient? | The answer decides what a bookmark or refresh returns and whether a future HTMX swap can change state without a URL. F8 defines three classes but not every state's assignment; the current table marks setup conditional and camera remove object scoped, while the apply operation view has no route yet. | Status, camera list and camera edit stable, with setup, review, apply and remove transient; status and camera list stable only, with every object-scoped screen transient; every GET-rendered state stable, including the wizard steps encoded in the URL. | Decide with the operation view before any HTMX swap replaces a state; see the note below. Owner: frontend. |
| OQ-35 | What is the supported delivery model and base? | The image is not yet required, the packaging install path is a bridge, and the first device that is not the maintainer's needs a reproducible supported base. The choice decides packaging, support, recovery, and whether the image is the only release artifact. | The mkosi image is the only supported delivery; Debian install plus the payload remains a maintainer-only path; the image becomes required after the bridge; another supported base. | Keep [ADR 0007](adr/0007-mkosi-os-image-and-releases.md) in force and treat `packaging/install.sh` as a bridge, not product policy. The image becomes required before the first device that is not the maintainer's. Decide the delivery model and supported base before that trigger; owner: maintainer/image. |
| OQ-37 | How should an administrator session survive a `bitternd` restart? | An update stops `bitternd.service` before activation and restarts it after activation, migration, and the optional image ensure ([engine.go](../agent/internal/update/engine.go):340,347). Sessions are an in-memory map ([auth.go](../agent/internal/auth/auth.go):93,129), and `/var/lib/bittern/auth.json` holds only the password record ([auth.go](../agent/internal/auth/auth.go):158-182,241). Every browser is signed out by an update, and the status fragment then swaps the login page into the panel unless BIT-046 lands. | Persist the existing server-side session map under `/var/lib/bittern/sessions.json` (mode 0600, atomic write, prune on load); persist a signing key under `/var/lib/bittern` and use signed cookies; accept re-login and make the fragment redirect safely; persist a separate refresh token and re-establish the session on a 401. | [BIT-045](plan/implementation-plan.md#bit-045-keep-the-administrator-session-across-a-daemon-restart) is blocked until this is answered. The smallest reversible default is to persist the existing server-side sessions to `/var/lib/bittern/sessions.json`, mode 0600, written atomically, pruned on load, and cleared on logout, password change, setup, and reset. It keeps the current 12 hour absolute lifetime and opaque ids, and adds no signing key. Treat that as provisional until reviewed; owner: security and runtime. |
| OQ-38 | Should a gated advanced view proxy Frigate's own UI for the long tail? | **Not blocking, no default chosen.** The Bittern live view and native screens will not cover every Frigate setting and diagnostic. A proxy would reach the long tail, but it adds a second UI and authentication behavior, couples Bittern to Frigate's frontend and release cadence, and risks a second writer to `config.yml`. Not proxying leaves some settings as a support task. | No advanced view, with the tailnet or console Frigate UI as the documented support path; a gated, read-only advanced view proxy on a separate host and session, with no config writes; a curated set of native Bittern screens for named long-tail settings; a tailnet-only Frigate UI link with a support procedure. | Decide after BIT-023 to BIT-026, using evidence from the support path. Any proxy needs a new ADR that supersedes the exposure clause of [ADR 0016](adr/0016-bittern-owns-frigate-config.md) and preserves the one-writer rule. See the note below. Owner: frontend and security. |
| OQ-39 | How does Bittern send PTZ commands to a camera? | **Not blocking, no default chosen.** Frigate's documented movement commands are MQTT on `frigate/<camera_name>/ptz`, and product config sets `mqtt.enabled: false`. The HTTP API exposes `GET /api/<camera_name>/ptz/info` for capability and presets, not movement. go2rtc has no PTZ API. A continuous move without a verified stop path can leave a camera moving. | Enable a local MQTT broker behind Frigate and use its dispatcher; add an ONVIF client in `bitternd`; use a future documented Frigate HTTP PTZ command; ship no PTZ. | [BIT-027](plan/implementation-plan.md#bit-027-robust-onvif-profiles-ptz-and-field-interoperability) decides with a real PTZ camera, firmware and stream topology. The docs do not promise that a camera behind go2rtc accepts ONVIF commands. See the note below. Owner: runtime and frontend. |
| OQ-40 | Should the live grid use a wider page measure than the 68rem reading shell? | [ADR 0034](adr/0034-live-view-owned-by-bittern.md) reasons about tiles about 400 pixels wide at 1280 and wider at 1920, while the shared page shell capped every page at 68rem. The grid fits three columns either way; at 1920 the tiles stayed the 1280 width. | Keep 68rem everywhere; add a live-only wide maximum as a layout token; widen the shell for every page. | **Answered 2026-11-26: widen the shell for every page.** The page shell fills the device width with only `--layout-gutter` inset, and `--layout-gutter-wide` at 80rem and above. The 68rem page maximum token is removed. Prose keeps `--measure-prose`, hints keep `--measure-hint`, and controls keep `--measure-control`, so a wide screen adds room to the live grid, status panels and tables rather than to sentences. Evidence: [the full-width shell and landing note](notes/2026-11-26-full-width-shell-and-landing.md); the browser check asserts the shell fills 1280 and 1920 and that prose stays inside its measure; the four-width screenshots show the live grid, status, wizard and login pages. Owner: frontend and maintainer. |
| OQ-41 | Which cameras support NTP mode, pushed time, both, or neither, which honour DHCP option 42, and which overlay zone tier does each keep? | The time policy in [ADR 0035](adr/0035-appliance-as-time-authority.md) and the zone policy in [ADR 0046](adr/0046-appliance-zone-drives-camera-overlays.md) depend on per-camera capability, and the camera matrix has no tested product row. A camera that supports neither clock mechanism is adopted but needs its clock set by hand; a camera that refuses every zone tier keeps the right clock and a possibly wrong overlay. | A capability and zone matrix maintained from field runs; a vendor list; a manual per-camera setting. | Record the time mechanism, the NTP result, the pushed result, the accepted zone tier (`iana`, `posix`, `offset`, `camera`), the overlay result, and the evidence for every row in [the camera matrix](notes/camera-matrix.md), starting with the Axis reference device in BIT-027. Owner: QA. |
| OQ-42 | What clock skew do cameras accept on authenticated ONVIF requests, and must the header always use the camera's clock? | A camera that is hours off rejects a timestamp from the appliance, so the first authenticated time write may fail before it can fix the camera. The ten second Axis figure is a client library report, not vendor documentation. | Timestamp the first request from the camera's unauthenticated time read; timestamp from the appliance and rely on a normal window; a per-model offset rule. | Measure the accepted window on the reference camera in BIT-027, and keep the camera-clock timestamp as the provisional default until then. Owner: runtime. |
| OQ-43 | Do cameras accept an IANA name in the ONVIF `TimeZone` field, then a generated POSIX rule with DST, then a fixed offset, and does the POSIX DST part actually flip the camera? | The ONVIF `TimeZone` is defined as a POSIX string, not an IANA name, and devices differ in what they accept. [ADR 0046](adr/0046-appliance-zone-drives-camera-overlays.md) probes the three tiers downward and records the one each camera keeps; the code can prove the write and the current local time, but it cannot prove a future transition without the device. | IANA name; generated POSIX rule with DST; fixed offset with a transition re-apply; the camera's own zone with the overlay reported wrong. | Test every tier on the reference camera and a second vendor in BIT-027, record the accepted tier in [the camera matrix](notes/camera-matrix.md), and observe one real DST transition for a POSIX-rule camera. Keep the tier order provisional until then. Owner: runtime. |
| OQ-44 | What live decode capacity do the bench devices actually sustain? | [ADR 0037](adr/0037-nvr-grid-per-pane-quality-and-full-screen.md) sets class priors of 4, 8 and 16 live sub-stream panes from pixel arithmetic, not measurement. A prior that is too high overloads a device before the dropped-frame signal can react; one that is too low holds a capable device back. | Keep 4, 8 and 16; lower the phone and tablet priors; raise the phone prior and let runtime demotion find the limit. | BIT-023 records a bench run at 4, 8 and 16 sub-streams with the dropped-frame counters, CPU, memory, heat and the visible stutter, and the priors are revised in a dated note. Owner: runtime and frontend. |
| OQ-45 | Does the bench camera expose a sub stream through ONVIF, and which Media profiles does it advertise? | The schema profiles and the two-stream renderer are only useful if the camera advertises a second profile. The QEMU camera has no ONVIF at all, so no fixture proves the path today. | One profile; a main and a sub profile; several profiles with duplicate resolutions. | BIT-027 runs `GetProfiles`, `GetStreamUri` and `GetSnapshotUri` on the reference camera, records the token, resolution and codec of each profile in [the camera matrix](notes/camera-matrix.md), and the no-profile fallback is retested. Owner: runtime. |
| OQ-46 | Does `droppedVideoFrames` on the MSE path track decoder overload closely enough to drive demotion? | The capacity rule depends on the browser counter. It may count compositor drops rather than decoder drops, and a browser without the API cannot demote at all, so the prior would stand on an overloaded device. The 2026-12-17 recordings measurement adds the sharper case: a picture can starve while `droppedVideoFrames` stays 0, because the frames are never decoded or presented rather than presented and dropped. | Trust the counter with the 2 percent and 0.5 percent thresholds; add a frame-arrival or buffer-health signal from the player's own MSE pipeline; no automatic demotion. | BIT-023 logs the counter, the buffer health and the visible stutter on the bench run, and the signal or the thresholds are adjusted with the evidence. Owner: frontend. The 2026-12-17 starve run measured a healthy fixture at 10 presented frames per second with `currentTime` at 1.01 s/s and 0 dropped frames, then froze `totalVideoFrames` while `currentTime` advanced at 1.0 s/s and `droppedVideoFrames` stayed 0. The recordings player now samples `totalVideoFrames` and requestVideoFrameCallback deltas each second and names a starved picture; the product remedy for a starved recording is a playable recorded profile or a transcode, not a client-side playback trick, and that decision stays with OQ-53 and BIT-025. Owner: runtime and frontend with the maintainer. The 2026-12-19 recordings measurement adds that a four-pane 4K30 fixture kept the media clock at 1.000x with about 13 of 30 frames presented and `droppedVideoFrames` at 0 to 4, so the browser counter alone does not prove presentation kept up. See [the playback rate note](notes/2026-12-19-recordings-playback-rate.md). Owner: frontend and QA. |
| OQ-47 | When a camera advertises both Media1 and Media2, which service is authoritative, and do their profile tokens or configurations agree? | The two services have separate namespaces, profile types and stream request shapes, and the specifications do not define precedence or equivalence. Choosing the wrong service can select a token that the other service does not expose, or a stream URI that differs from the one the owner sees. | Media2 primary with a Media1 fallback; Media1 primary; compare both and require agreement before adoption. | Test the bench camera and one Media1-only camera in BIT-027, record both service namespaces and the authoritative one in the [ONVIF matrix](engineering/onvif-compatibility.md), and keep Media2 primary as the provisional rule in [the strategy note](notes/2026-11-27-onvif-compatibility-strategy.md). Owner: runtime and QA. |
| OQ-48 | Does the HTTP `Date` header from a camera match its ONVIF device clock closely enough to bootstrap WS-UsernameToken when the unauthenticated `GetSystemDateAndTime` is refused? | The strategy uses the HTTP `Date` header as the first fallback for a camera that refuses the pre-authentication time read. RFC 9110 requires the header on 2xx, 3xx and 4xx responses from an origin server with a clock, but it has one-second resolution and is not an ONVIF operation. A mismatch makes the first authenticated request fail. | HTTP `Date` fallback; appliance clock only; require the owner to set the camera clock before ONVIF is used. | Measure the header and the ONVIF clock on the bench camera with a controlled offset in BIT-027, record the result in [the ONVIF matrix](engineering/onvif-compatibility.md), and update [the strategy note](notes/2026-11-27-onvif-compatibility-strategy.md). Keep the HTTP `Date` fallback provisional until then. Owner: runtime. |
| OQ-49 | Which authentication methods does each camera and firmware accept, and can a camera's auth-mode setting remove WS-UsernameToken or HTTP Digest? | Profile S mandates WS-UsernameToken and Profile T mandates HTTP Digest, but a camera may advertise both and then be configured to accept only one. The capability flags may not reflect the configured mode, and repeated attempts risk a login lock. | Automatic bounded ladder; a per-camera fixed method chosen by the owner; capability-driven selection with an owner override. | Record the working method and account type for every row in [the ONVIF matrix](engineering/onvif-compatibility.md), test the Hikvision auth-mode setting and one Profile T-only camera in BIT-027, and keep the bounded ladder as the provisional rule. Owner: runtime and QA. |
| OQ-50 | Should the high and low stream be chosen by the deterministic ranking rule, or by the owner? | The rule in [the strategy note](notes/2026-11-27-onvif-compatibility-strategy.md) ranks eligible profiles by pixel area, bitrate limit, frame rate limit and token. It is deterministic and never uses names, but it can choose a stream the owner would not want, and the specification does not define a main or sub profile. | Deterministic ranking rule; owner picks from the advertised profiles; vendor or profile-name conventions. | Review the rule with the maintainer before schema version 3, and record the first bench-camera choice in [the ONVIF matrix](engineering/onvif-compatibility.md). Keep the ranking rule provisional until then. Owner: product and runtime. |
| OQ-51 | Should Bittern carry TLS RTSP (`rtsps`) stream URIs, and what does that cost? | The schema stores a stream path and the configured `rtsp_port`; the renderer builds `rtsp://` for both go2rtc and Frigate and the collector rejects a non-`rtsp` scheme. A camera that offers only `rtsps` therefore loses its second stream and, unlike a normal capability gap, the manual RTSP floor does not work either. go2rtc can carry `rtsps` sources, but carrying the scheme needs a schema change, a TLS port per profile, a renderer change and migration tests. | Keep the current path and report `rtsps-unsupported`; add a per-profile `scheme` and `port` in a later schema version, v5 while it is next in line; accept `rtsps` on the camera's advertised port without storing a credential; proxy or terminate the camera TLS in Bittern. | Do not half-implement it. Record the field evidence and the reason now, as this change does. Schema version 4 is the owner configuration plane ([ADR 0048](adr/0048-owner-configuration-plane.md)), so this work needs a migration that follows version 4 rather than replaces it. If a real camera needs it, version 5 adds `scheme` (one of `rtsp`, `rtsps`) and an optional `port` to each profile, the v4 to v5 migration defaults them to `rtsp` and the configured port, the renderer emits the chosen scheme for both go2rtc streams and the Frigate input, and the UI explains the encrypted stream. Estimated 3 to 5 working days: schema, migration and validation (1), collector and URI validation (1), renderer and golden renders (1), UI copy and browser check (0.5), tests and field verification (0.5 to 1.5). The Frigate pin does not change. Owner: runtime and maintainer. |
| OQ-52 | Which form should the recordings minute take in the page URL? | ADR 0044 and [flows](design/flows.md#the-information-architecture-map) state `?day=YYYY-MM-DD&at=HH:MM` in the appliance zone, while the shipped page writes the minute as Unix seconds. A wall-clock form is easier to read and share, but it is ambiguous in the repeated hour of a daylight-saving fall-back day; the epoch form is unambiguous but opaque. The cursor still persists across a reload, a bookmark and a second tab either way. | `HH:MM` in the appliance zone; the minute's Unix seconds (shipped provisionally); `HH:MM` plus an explicit UTC offset. | Keep the shipped epoch form until the maintainer decides; [the recordings-first slice note](notes/2026-12-05-recordings-first-slice.md) records the departure and the passing reload, bookmark and paste cases. Do not change the URL form in a drive-by; the decision belongs with the rest of BIT-025. Owner: frontend and maintainer. |
| OQ-53 | Should Bittern play H.265 recordings directly, transcode them, or require an H.264 camera profile? | Frigate copies the camera stream into its HLS VOD, so an H.265 camera stays H.265. hls.js reports an incompatible codec and the recordings page names that state, which is honest but means an owner with an H.265-only camera cannot play recordings. Rendering an H.264 profile, `apple_compatibility`, or transcoding each changes the camera or appliance cost. | Keep the named incompatible-codec state and document the camera requirement; render an H.264 compatibility stream for recordings; transcode recorded HLS in the agent. | Keep the named state for this slice; [the 2026-12-09 recordings playback fixes note](notes/2026-12-09-recordings-playback-fixes.md) records the evidence. Decide with BIT-025 and a real H.265 camera; the renderer and image change, if any, needs its own ADR. Owner: runtime and maintainer. The 2026-12-19 playback measurement found no player timing or HLS configuration cause for a slow picture: a client that cannot decode the main profile in real time needs a lower-demand recorded profile or a transcode, which stays this question. See [the playback rate note](notes/2026-12-19-recordings-playback-rate.md). Owner: runtime and maintainer. |
| OQ-54 | Which Frigate settings must apply verify in the running engine? | A single-file bind mount keeps the old inode after an atomic rename, and `docker compose up -d` does not recreate the container. Since 2026-12-09 the apply verifies the record block because that was the reported drift. A camera, detector, listener or hardware-decode change can be stale in the same way while `record.enabled` still matches, and a full `/api/config` comparison needs normalization because the API returns a resolved model with defaults and masked values. | Verify the record block only (shipped 2026-12-09); compare every curated Frigate field the renderer writes; compare a digest of the container's `/config/config.yml` with the host file; reconcile the whole resolved document after normalization. | Decide after the QEMU drift assertion in [BIT-011](plan/implementation-plan.md#bit-011-apply-pipeline-and-first-boot-provisioning) is run and its evidence is recorded. The record block is the provisional scope, recorded in [ADR 0045](adr/0045-apply-verifies-live-engine-config.md). Owner: runtime. |
| OQ-55 | Should a proven live drift, or a failed apply, degrade the overall status from ready to degraded? | The status contract keeps the apply outcome independent of the overall state: a failed or rolled-back attempt leaves the previous applied generation running, so `ready` can stand beside a page-level failure banner. Proven live drift means the running service was checked and differs from the generated configuration. A failed apply can also be a validation refusal, a download failure, or a rollback, and some of those leave the appliance healthy. If the badge never changes, an owner who scans only the badge can miss that the last change did not take effect. If every failed apply degrades it, a refused camera or an offline download reports the whole appliance as unhealthy. | Degrade only on proven live drift (provisional); degrade on every failed or rolled-back apply; keep the overall state independent and rely on the status-page banner. | Keep the banner and `apply_state` independent until the QEMU drift assertion and field evidence in [BIT-011](plan/implementation-plan.md#bit-011-apply-pipeline-and-first-boot-provisioning) are recorded, then decide in the status contract review. Until then, degrade only on proven live drift; a past failed attempt does not change the badge. See [the status apply drift note](notes/2026-12-09-status-apply-drift-banner.md). Owner: product and runtime. |
| OQ-56 | Where does the owner change the appliance time zone after setup? | Setup captures the browser zone into `identity.timezone` and the value drives the system zone, the Frigate container and the camera overlays ([ADR 0046](adr/0046-appliance-zone-drives-camera-overlays.md)). Before the owner configuration plane there was no supported post-setup path, and a mis-typed or moved appliance needed a path that was not editing `appliance.yaml` by hand. | A settings screen; re-run setup; a CLI setter; no change and treat the setup value as permanent. | **Answered 2026-12-14 by the settings screen.** `/ui/configuration` edits `identity.timezone` through the appliance apply transaction and validates the IANA name before it writes, so the owner has a supported post-setup path. Setup still captures the first value. [ADR 0048](adr/0048-owner-configuration-plane.md) owns the surface and [BIT-026](plan/implementation-plan.md#bit-026-camera-detector-and-owner-configuration) owns the implementation. A CLI setter remains an option and is not planned; owner: product and frontend. |
| OQ-57 | What does the owner-facing recording duration mean? | A single number could be the clip's length around an event or how long footage is kept. The two answer different questions, use different Frigate keys and different disk budgets, and a control that does not say which is which misleads the owner. | Pre-capture and post-capture seconds only; retention days only; both, as separate controls; one combined duration scalar. | Default taken provisionally and shipped in schema version 4 as `recording.pre_capture_seconds` and `recording.post_capture_seconds`: clip length as pre-capture and post-capture seconds, retention in days, and no single duration scalar. [ADR 0048](adr/0048-owner-configuration-plane.md); [BIT-026](plan/implementation-plan.md#bit-026-camera-detector-and-owner-configuration). Changing the default, or splitting it into separate alert and detection pairs, needs a later schema version with a migration; owner: product and frontend. |
| OQ-58 | Which recording modes does the owner get, and is motion-only recording one of them? | Frigate has no recording-mode key, so a mode is a promise about retention days that Bittern renders. The current product records continuous, motion and review clips. An owner mode has to map to a stable, explainable set, or the label will not match the disk. | Two modes, continuous and events; three modes, continuous, motion and events; keep the product policy with no owner mode; per-camera modes. | Default taken provisionally: two modes. `continuous` keeps all footage for the retention window; `events` keeps alert and detection clips only. Motion-only recording is not offered in v1. The renderer expresses the mode through `record.continuous.days`, `record.motion.days` and the alert and detection retain blocks. This default is shipped in schema version 4 as `recording.mode`; changing the mode set needs a later schema version with a migration; owner: runtime and product. |
| OQ-59 | What does automatic camera management cover, and what does off mean? | The appliance already assigns camera addresses and serves time on `cam0`. A switch that silently stops either can leave a camera unreachable or unsynchronised; a switch that does nothing is a false promise. | One switch for both automatic time serving and address assignment; separate switches per action; no switch, keep it product policy; extend it to discovery. | Default taken provisionally: one switch that gates the appliance's existing automatic camera actions, time sync and address assignment. It does not add or gate discovery, which stays explicit under [ADR 0024](adr/0024-onvif-discovery-levels.md). Off must state what stops and must not break recording. This default is shipped in schema version 4 as `camera_management.automatic`; changing what off covers needs a later schema version with a migration; owner: runtime and network. |
| OQ-60 | Does turning detection off stop analysis only, or also stop events and alerts? | An owner may turn detection off for privacy or load and still expect alerts. Frigate's behaviour decides the copy, the acceptance test and whether footage keeps recording. | Analysis only, with events from another source; analysis and events, no alerts; detection entirely off, no events and no alerts; per-camera only. | Default taken provisionally: detection off disables detection entirely, so no events and no alerts are produced, and footage recording is unaffected. The plane exposes one appliance-wide switch; per-camera detection stays with camera settings. This default is shipped in schema version 4 as `detection.enabled`; changing it needs a later schema version with a migration; owner: runtime and product. |
| OQ-61 | Where does the configuration plane sit in navigation, and does the `Setup` label stay? | N5 says a completed flow is absent from the header, and `Setup` currently stays after first run and opens the wizard. The plane gives the header a legitimate destination, but the placement and the `Setup` question also touch OQ-32 and BIT-036. | Replace `Setup` with `Configuration` after the first run; keep `Setup` and add `Configuration`; put configuration under Status; no header entry. | Default taken provisionally; [ADR 0048](adr/0048-owner-configuration-plane.md) (Accepted 2026-12-14) makes the destination and the `Configuration` name binding: the entry is named `Configuration` and placed before Status, and `Setup` is not offered after the first run. This row does not decide OQ-32. The plane requires a reachable destination and N3 fixes the entry's name as the destination title; N5 already requires the completed first-run flow to be absent. [OQ-32](#register) decides the final placement and the treatment of the old entry, and [BIT-036](plan/implementation-plan.md#bit-036-first-run-and-flow-contradictions-from-the-flow-layer) owns the header wiring. Confirm with OQ-32; owner: frontend. |
| OQ-62 | Should the owner be able to acknowledge an event or mark it reviewed, and where does that state live? | The events slice has no acknowledgement, so the list is a read-only account and an owner cannot mark an item done. A Bittern-owned store adds state with backup, reset, age-out and migration consequences; Frigate's per-user reviewed flag is upstream state and is not a product promise. | No acknowledgement in this slice (provisional); a Bittern-owned store keyed by the review item; Frigate's reviewed flag through its API; a local last-seen marker per day. | Default taken provisionally: no acknowledgement in this slice. [BIT-024](plan/implementation-plan.md#bit-024-event-list-and-review) keeps the deferred Bittern-owned store as a follow-up, and a later acknowledgement decision needs its own ADR if it adds a store. See [ADR 0047](adr/0047-event-review-and-review-bands-on-playback.md); owner: product and frontend. |
| OQ-63 | Should the event list filter or default by severity? | Alerts and detections differ in urgency, but a filter is a control and a URL state, and the review item is the unit. The list is one day at a time and severity is a word on the row, so a two-value filter is the first candidate. | No severity filter, severity as a word (provisional); a two-value alert and detection filter; alert-only by default with a "show detections" reveal; severity as a badge filter. | Default taken provisionally: no severity filter in this slice; severity is secondary detail and not in the URL, and the day is the only scope. Camera, object and zone filters are deferred with the same filter set. See [ADR 0047](adr/0047-event-review-and-review-bands-on-playback.md) and [BIT-024](plan/implementation-plan.md#bit-024-event-list-and-review); owner: product and frontend. |
| OQ-64 | At day scale, when should review bands aggregate to an hour, and what should the aggregate show? | A 30 to 40 second item is under one CSS pixel at both acceptance widths, so drawing every item at a minimum width would misstate its span. The threshold decides when the rail stops being an item overview and becomes an hour overview, and the aggregate must not imply one item's start and end. | Aggregate when an item's drawn span is under one CSS pixel (provisional); under two pixels; a fixed minute threshold; always aggregate to the hour. | Default taken provisionally: compute from the rail's actual pixel width; aggregate to the hour when an item's own span is under one CSS pixel, label the band with the hour and the item count, and seek to the earliest item's start in that hour. A different threshold changes the drawing rule, not the review source or the cursor. See [ADR 0047](adr/0047-event-review-and-review-bands-on-playback.md), [BIT-024](plan/implementation-plan.md#bit-024-event-list-and-review), and PB9 and PB10 in [patterns](design/patterns.md#recordings); owner: frontend. |
| OQ-65 | Is a separate event detail page needed beside the inline player, and what would it add? | The inline player answers "what happened" in the list, but it is page state: a reload returns the list and an item has no shareable URL. A detail page would add a destination, an object-scoped URL and a second place to show the same item and its media. | Inline player only (provisional); a dedicated `/ui/events/{id}` page; the recordings wall at the item start; a fragment or dialog without a URL. | Default taken provisionally: no separate detail page in this slice. The item is not a URL state, and the day is the only linkable state. If a shareable item URL or a richer evidence view is needed, it is a later flow change under [ADR 0027](adr/0027-flow-layer-above-patterns.md). See [ADR 0047](adr/0047-event-review-and-review-bands-on-playback.md) and [BIT-024](plan/implementation-plan.md#bit-024-event-list-and-review); owner: product and frontend. |
| OQ-66 | Which display and session stack runs the kiosk, and under which OS user? | [ADR 0049](adr/0049-kiosk-mode-authentication-and-boot-state.md) fixes the kiosk auth and boot policy but not the local session architecture. The choice decides image packages, attack surface, service lifecycle, input and touch handling, headless fallback and whether the browser runs as an unprivileged local user. | A full-screen browser under cage or greetd with a dedicated unprivileged kiosk user; a minimal Wayland compositor and browser service; a separate kiosk session environment; another maintained community session stack. | **Answered 2026-12-19.** The kiosk runs `cage` and Chromium on tty1 as the unprivileged `bittern-kiosk` user under systemd/logind (`bittern-kiosk.service`, minimal PAM/logind session stack, ephemeral `/run/bittern-kiosk` profile, Chromium sandbox on). The unit skips without a connected DRM display and is not a boot dependency. Evidence: `packaging/bittern-kiosk-session.sh`, `agent/packaging/bittern-kiosk.service`, `packaging/bittern-kiosk.{sysusers.conf,pam,policy.json}`; tests `tests/packaging/test_kiosk_session.py`, `agent/internal/ui/kiosk_test.go`, `tests/browser/kiosk.mjs` and the QEMU firstboot unit/account checks. See [the implementation note](notes/2026-12-19-kiosk-mode-implementation.md). Owner: image and frontend. |
| OQ-67 | How does the kiosk browser reach `bitternd` locally, and how is the TLS certificate handled? | The kiosk must be a server-side request context that is not reachable from `lan0` or the tailnet, while the web listener and its login policy stay unchanged. The local endpoint decides certificate SANs, browser trust or interstitial handling, cookie scope, CSRF origin, and whether the kiosk and web share a cookie jar or listener. | A separate loopback TLS listener on its own port reusing the appliance certificate; a loopback host on the existing 443 listener; a local certificate and trust profile in the kiosk browser; another local endpoint design. | **Answered 2026-12-19.** A dedicated loopback TLS listener on `127.0.0.1:8443` (`--kiosk-listen`, disabled by default, non-loopback rejected) reuses the appliance certificate and secrets; generated certificates carry `localhost`, `127.0.0.1` and `::1` SANs, and Chromium pins only the certificate SPKI hash via `--ignore-certificate-errors-spki-list`. The web listener stays `0.0.0.0:443` login-first; kiosk policy is selected only by the listener request context, and kiosk sessions use the separate `bittern_kiosk_session` cookie. A pre-kiosk certificate is regenerated on the next provisioning run; after the first-boot marker that needs factory reset until a refresh command lands. Evidence: `agent/internal/ui/kiosk.go`, `agent/cmd/bitternd/main.go`, `agent/internal/firstboot/certificate.go`, `packaging/bittern-kiosk-session.sh`; tests `TestKioskPolicyIsSelectedOnlyByListenerContext`, `agent/internal/auth/kiosk_test.go`, `TestCertificateIncludesLoopbackSANsAndStaysStable`, `tests/packaging/test_kiosk_session.py` and `tests/browser/kiosk.mjs`. See [the implementation note](notes/2026-12-19-kiosk-mode-implementation.md). Owner: image, runtime and security. |
| OQ-68 | What OS administrator, console, SSH and terminal escape-hatch model exists, and how is credential recovery handled? | Bittern has a local tty2 escape hatch, and the root-equivalent `bittern-admin` account and tunnel-only OpenSSH model for opt-in WireGuard remote access from [ADR 0050](adr/0050-wireguard-remote-access-and-tunnel-only-ssh.md) are implemented. The kiosk is not a boot dependency and its mouse-only sign-in does not replace the keyboard/console/SSH path. [ADR 0009](adr/0009-remote-access-via-tailscale.md) sets Tailscale SSH as an outbound support path, [ADR 0017](adr/0017-reset-levels-and-decommissioning.md) mentions console recovery, and the POC runbook adds a local admin by hand, but the Tailscale SSH policy conflict between ADR 0009 and BIT-022, lost-administrator-password recovery without erasing recordings, and HIL recovery verification remain open. | Console/VT and boot-menu bypass with a local OS administrator and key-only tunnel SSH; Tailscale SSH only with console recovery; a local console recovery service with credential rotation; another model. | **Partially implemented on 2026-12-19; still open for Tailscale SSH policy, recovery and HIL.** The local escape hatch is implemented: `bittern-console-login.service` runs `/usr/bin/bittern console-login` as root on tty2, authenticates the existing appliance administrator password with retries, backoff and rate limiting, fails closed without a password or when not root, then starts an interactive root shell; `bittern-console-login.path` activates it in the same boot once setup writes `/var/lib/bittern/auth.json`; `getty@tty1.service` and `getty@tty2.service` are disabled and cage runs with `-s` for VT switching. The WireGuard-path OS account and OpenSSH model also landed: non-root `bittern-admin` with `/bin/bash`, home and `bittern-admin ALL=(ALL:ALL) NOPASSWD: ALL`, making key possession root-equivalent; OpenSSH listening only on the WireGuard address, public-key auth only, no password, keyboard-interactive or root login, no forwarding, SFTP enabled, `AllowUsers bittern-admin`; the interface helper, policy routing, wg0-only nftables rule, root-owned atomic authorized keys, web key management with fingerprints and audit, host-key fingerprint, default-off SSH in the installer and the configuration UI. The factory-reset host-key regeneration and authorized-key clearing helpers exist and are unit-tested but are not wired into the BIT-010 reset transaction yet. QEMU and HIL verification remain open ([OQ-72](#register)). Still open: the Tailscale SSH policy conflict between [ADR 0009](adr/0009-remote-access-via-tailscale.md) and BIT-022, lost-administrator-password recovery without erasing recordings, and real-hardware verification of a wedged kiosk, failed display session, VT switch, lost password and the WireGuard/SSH path. Evidence: [ADR 0050](adr/0050-wireguard-remote-access-and-tunnel-only-ssh.md), [the WireGuard implementation note](notes/2026-12-19-wireguard-remote-access-implementation.md), `agent/cmd/bittern/console.go`, `agent/cmd/bittern/console_test.go`, `agent/cmd/bittern/wireguard.go`, `agent/internal/wgctl/`, `agent/internal/sshkeys/`, `agent/internal/ui/remote_access.go`, `agent/packaging/bittern-console-login.service`, `agent/packaging/bittern-console-login.path`. Owner: security and image. |
| OQ-69 | Can the QEMU guest test the kiosk display and input, and what virtual display/input does it need? | The existing QEMU harness is headless and checks the UI through the network and host browser; kiosk acceptance needs a booted session, rendered display screenshots, injected mouse/touch/keyboard input, idle expiry and session transitions. Real touch and overscan still need HIL. | Extend QEMU with a virtual display and capture plus QMP input injection; test the kiosk browser context with the Playwright harness and keep QEMU headless; a hybrid with QEMU boot/session checks and a virtual-display HIL rig. | **Open; blocking kiosk acceptance evidence.** QEMU firstboot now installs and enables the kiosk and console units and checks the account, package prerequisites, disabled getty and headless skip, but the harness still has no virtual display capture or QMP input injection. The booted cage/Chromium session, guest screenshots, injected mouse/touch/keyboard input, idle expiry and session transitions in the guest, and VT switching remain unverified; the Playwright kiosk check covers the UI in Chromium, not the booted session. Next step: spike a QEMU virtual display, screenshot capture and input injection, and record what QEMU can prove versus what moves to HIL. See [tests/qemu/README.md](../tests/qemu/README.md#what-is-not-tested-here). Owner: tests and QA. |
| OQ-70 | Which display, touch and mounting hardware belong in the optional kiosk BOM, and what is the reference configuration? | [OQ-09](#register) covers the appliance SKU and base BOM, not an attached display or touch input. The choice affects drivers, resolution, touch targets, brightness, overscan, mounting and price, and the kiosk display stays optional. | A separate HDMI monitor plus USB touch input; an integrated touchscreen; bring your own display with a tested compatibility list; no first-party kiosk display. | **Open; blocking HIL kiosk validation and any shipped kit.** OQ-66 is answered (cage, Chromium and the unprivileged `bittern-kiosk` user), so the remaining choice is the reference display, touch input and mounting hardware. Choose it or record no first-party option, add it to the BOM, and verify drivers, resolution, touch targets, overscan, touch and hardware keyboard input, certificate-pin acceptance, headless DRM skip, video decode while recording, power cut, update rollback and the tty2 escape in HIL. Image and test docs record what remains for HIL. Owner: maintainer and hardware. |
| OQ-71 | What are the exact schema field, duration format, default and range for the kiosk admin idle timeout? | [ADR 0049](adr/0049-kiosk-mode-authentication-and-boot-state.md) decides a configurable kiosk admin idle timeout and provisionally names `kiosk.idle_timeout` with a 15-minute default and a 1-minute to 12-hour range, with the 12-hour absolute session cap retained. The exact field and bounds are reversible until the schema lands; changing them later needs a schema migration. | `kiosk.idle_timeout` with a 15-minute default and a 1-minute to 12-hour range (provisional); a different default or range; a duration string versus integer seconds or minutes; a different section or field name. | **Answered 2026-12-19; shipped in schema version 5.** `kiosk.idle_timeout` is a required duration string of whole hours and minutes matching `^(?:[0-9]+h)?(?:[0-9]+m)?$` with at least two characters (for example `15m`, `90m`, `2h`, `1h30m`), default `15m`, allowed range `1m` to `12h` (`kiosk.idle-timeout-out-of-range`), and the 12-hour absolute session cap is retained. The v4 to v5 migration defaults existing documents to `15m`, `/ui/configuration` edits the field, and changing it later needs a later schema version with a migration. Evidence: `schema/appliance.schema.json`, `schema/validation.md`, `schema/migrations/v4_to_v5/`, `agent/internal/config/types.go`, `agent/internal/config/migrate.go`; tests `TestKioskIdleTimeoutDefaultsAndRange`, `TestMigrationV4ToV5Golden`, `TestMigrationLeavesV5Unchanged`, `TestKioskConfigIdleTimeoutIsUsedAtLogin`, and the schema fixtures `tests/schema/fixtures/invalid-v5-idle-format.yaml` and `invalid-v5-idle-range.yaml`. See [the implementation note](notes/2026-12-19-kiosk-mode-implementation.md). Owner: product, runtime and frontend. |
| OQ-72 | How will the opt-in WireGuard remote-access and tunnel-only SSH path be verified in QEMU and HIL before release, and what can each environment prove? | [ADR 0050](adr/0050-wireguard-remote-access-and-tunnel-only-ssh.md) adds an opt-in tunnel, a root-equivalent `bittern-admin` account, secrets in `/etc/bittern/secrets.yaml`, policy routing, nftables only TCP 22 on `wg0`, and kit transfer and install over SFTP. The implementation landed on 2026-12-19, but no QEMU or HIL run has verified the handshake behind NAT, no LAN, camera, or tailnet SSH listener, route isolation with the `lan0` default route, `cam0`, DNS and recording, disabled or failed tunnel non-blocking behavior, key removal, host-key reset, or `sudo ./install.sh` over the tunnel. | QEMU with a second peer or network namespace and host-side assertions for handshake, listeners, firewall, routes, and kit flow; HIL with a real NAT router, beta kit transfer, `sudo ./install.sh --dry-run`, install and reboot; a hybrid keeping QEMU for config and listener checks and HIL for NAT and kit; manual-only review. | **Open; blocking release verification of the WireGuard path, not implementation.** Automated tests cover schema v6 and the v5 to v6 migration, validator fixtures, paste-parser and key/CIDR/endpoint rejections, secrets only in `secrets.yaml` with stdin-only `wg setconf` and error redaction, policy table `51820` and source-scoped rules, render output and the wg0-only firewall rule, sshd listener/auth/forwarding configuration, atomic root-owned authorized keys with fingerprints and audit, status redaction and wildcard-listener rejection, installer account/sudoers/default-off SSH, and cleanup. Still requiring QEMU or HIL: a real kernel WireGuard handshake behind NAT with keepalive, live listener and nftables isolation against `lan0`, `cam0`, `tailscale0` and wildcard, route isolation with the live `lan0` default route, `cam0`, DNS and recording, disabled or failed tunnel not blocking boot, recording, UI or updates, SFTP beta-kit transfer with `sudo ./install.sh --dry-run`, install and reboot, new-session rejection after key removal, host-key reset once wired to BIT-010, and recovery through the kiosk and tty2 with a broken tunnel. BIT-048 defines the test matrix; update this row with the QEMU/HIL evidence. Do not duplicate OQ-69 or OQ-70 (kiosk display/input and BOM). See [the decision note](notes/2026-12-19-wireguard-remote-access.md) and [the implementation note](notes/2026-12-19-wireguard-remote-access-implementation.md). Owner: tests, QA and security. |

**OQ-62 to OQ-65 event review.** [ADR 0047](adr/0047-event-review-and-review-bands-on-playback.md)
adds the events destination and the review bands. The slice ships no acknowledgement, no severity
filter, a one-pixel aggregation threshold and no separate detail page, and each default is recorded
rather than decided for good. The acknowledgement row is the one with a state consequence:
BIT-024 keeps the Bittern-owned store as a follow-up, and a later decision needs its own ADR if it
adds a store. The other three are reversible without state or a migration; the band threshold is
expected to need a browser measurement. None of the four blocks the slice.

**OQ-66 to OQ-71 kiosk follow-ups.**
[ADR 0049](adr/0049-kiosk-mode-authentication-and-boot-state.md) was accepted and the kiosk
implementation landed on 2026-12-19; see [the kiosk note](notes/2026-11-15-kiosk-mode.md) and
[the implementation note](notes/2026-12-19-kiosk-mode-implementation.md). OQ-66, OQ-67 and OQ-71
are answered by the landed stack, loopback listener and schema version 5 field (answers above).
OQ-68 remains partly open: the tty2 authenticated console escape exists, and the `bittern-admin`
OS account and tunnel-only OpenSSH model for the opt-in WireGuard path landed on 2026-12-19 (see
[the implementation note](notes/2026-12-19-wireguard-remote-access-implementation.md)). The
Tailscale SSH policy conflict between ADR 0009 and BIT-022, lost-administrator-password recovery
without erasing recordings, wiring reset helpers into BIT-010, and hardware verification remain
open. OQ-69 and OQ-70 stay open for QEMU display/input capability and the display/touch BOM and
HIL.

**OQ-72 WireGuard and tunnel SSH verification.**
[ADR 0050](adr/0050-wireguard-remote-access-and-tunnel-only-ssh.md) and
[BIT-048](plan/implementation-plan.md#bit-048-wireguard-remote-access-and-tunnel-only-ssh) add the
opt-in WireGuard path and tunnel-only SSH to the design. The decision is accepted and the
implementation landed on 2026-12-19; see
[the implementation note](notes/2026-12-19-wireguard-remote-access-implementation.md). Automated
schema, helper, render, apply, status, UI, packaging and cleanup tests cover the implementation
contract, but no QEMU or HIL run has verified the live tunnel, handshake, route and firewall
boundaries, kit flow or recovery paths; OQ-72 owns the verification scope. The local kiosk and tty2
console escape remain the recovery paths while the tunnel is unverified, and the factory-reset
host-key regeneration helper is not wired to BIT-010 yet.



**OQ-37 session continuity.** The default above is deliberately the smallest change: it reuses the
existing session records and cookie format, adds one mode 0600 file under the state root that already
holds `auth.json`, and does not introduce a second key ceremony. The alternatives move the trust to a
signed cookie or a refresh token, which needs key rotation and invalidation rules. Whichever option is
chosen, a restart must not revive a logged-out or expired session, and no session id, CSRF token, or
session file content may appear in status, logs, or the support bundle. The evidence for the question
is in [the live refresh state loss note](notes/2026-11-26-live-refresh-state-loss.md).

**OQ-38 advanced view.** The proxy is not chosen. A read-only proxy of Frigate's UI would give the
owner the long tail without a shell, but the Frigate UI is built around Frigate's own concepts and
writes its own configuration. Serving it under the Bittern session would put a second frontend and a
second configuration path behind the administrator login. A read-only mode would keep the one-writer
rule but still add the whole UI surface, its assets, its WebSocket traffic and its version coupling.
A curated native screen is smaller but slower to cover the tail. Doing nothing keeps the support path
and leaves some settings out of the product UI. Any of these is a real trade-off; none is the
default. The question is recorded so the tail is not quietly declared out of scope.

**OQ-39 PTZ command path.** The current product config disables MQTT, so the documented Frigate PTZ
path is unavailable. A local broker adds a service to the image and another process to secure; an
ONVIF client in `bitternd` adds protocol code that Frigate already has; a future HTTP endpoint would
be the smallest option if upstream ships one; no PTZ is the safe default until a camera proves the
behavior. The decision belongs with the real camera in BIT-027, not with the live view ADR. The
safety rules for continuous move and stop are in
[ADR 0034](adr/0034-live-view-owned-by-bittern.md).

**OQ-40 live grid measure.** Answered on 2026-11-26. The live grid is the first screen whose reason
for a width is the video wall rather than prose, and the 68rem cap made the 1920 wall no wider than
the 1280 one. The shell now fills the device width at every page, with the layout gutter as the only
inset. The reading measure moves to the content that needs it: `--measure-prose` for paragraphs,
`--measure-hint` for help text, and `--measure-control` for form controls. A future screen that needs
a narrower column sets its own inline measure instead of inheriting a page maximum. The evidence is
the four-width browser run and the screenshots `live-<width>.png`, `live-nine-tiles-<width>.png`,
`status-ready-<width>.png`, `wizard-<width>.png` and `login-<width>.png`, plus
[the full-width shell note](notes/2026-11-26-full-width-shell-and-landing.md).

**OQ-41 to OQ-43 camera time capability.** [ADR 0035](adr/0035-appliance-as-time-authority.md) fixes
the mechanism order and the safety rules, but not what a given camera does. OQ-41 is the capability
matrix; OQ-42 is the authentication window that decides whether a badly skewed camera can be fixed at
all; OQ-43 is the zone tier a camera keeps and whether its DST part flips. None blocks the adoption
path, because a camera is adopted whether or not it accepts time or a zone. All three need the Axis
reference device and at least one other vendor before the matrix can claim a supported pattern.

**OQ-56 timezone setting.** The setup review step is the automatic path and still captures the first
value: it prefills the browser's IANA zone, allows an override, and falls back to UTC. The
`/ui/configuration` destination answers the post-setup path by editing `identity.timezone` through
the same apply transaction, with IANA validation before the write; [ADR 0048](adr/0048-owner-configuration-plane.md)
and [BIT-026](plan/implementation-plan.md#bit-026-camera-detector-and-owner-configuration) own it. A
CLI setter remains an option and is not planned, because a setter that bypasses the apply transaction
would break the one-value rule. See [the time sync and timezone note](notes/2026-12-12-camera-time-sync-and-timezone.md).

**OQ-47 to OQ-51 ONVIF compatibility.** [The strategy note](notes/2026-11-27-onvif-compatibility-strategy.md)
proposes Media2 as the authoritative service, the HTTP `Date` header as the first clock fallback, a
bounded authentication ladder, and a deterministic high and low profile ranking. OQ-47 decides the
service precedence, OQ-48 the HTTP `Date` fallback, OQ-49 the per-camera authentication methods, and
OQ-50 whether the owner or the rule chooses the streams. None of those blocks adoption: the manual
RTSP floor works while an answer is open. OQ-51 is different: a TLS-only camera has no manual floor,
so it stays a recorded reason until the schema and renderer can carry the scheme. OQ-47 to OQ-50 need
the Axis reference device and at least one other vendor before the matrix can claim a supported
pattern; OQ-51 needs one `rtsps`-only camera and its advertised TLS port.

**OQ-10 reference device.** The reference device for
[BIT-027](plan/implementation-plan.md#bit-027-robust-onvif-profiles-ptz-and-field-interoperability) is
a recent Axis PTZ, used for profile negotiation, PTZ presets and continuous move, home and stop,
snapshot, events, and field quirks. Its model and firmware are added to the tested-device matrix under
this question when the device is tested, with its services, profiles, authentication, and each quirk
and the evidence for it. No credential, serial number, MAC address, or site identifier is recorded.
Until that row exists the model is a candidate, not a supported camera.

**OQ-26 evidence.** On 2026-11-21 the browser-check warning list was read for this question. The
warning list is all text links 27 to 32 CSS pixels high; the candidate radio is 24 by 24 and passes
the floor. The check reports 0 failures at the provisional 24 by 24 floor. That set is the evidence
for the by-role answer: the flagged links are the inline and row links the rule distinguishes, so an
inline link stays at 24 while a navigation or action target moves to 44. The count is not a
constant: the 2026-11-21 design-conformance audit recorded 216 warnings and the review register
records 228 for the 2026-11-17 width commit, so this note cites the dated set rather than a current
figure.

**OQ-27 evidence.** On 2026-11-17 the browser check added 360 by 800 to its existing 390 by 844
and 1280 by 800 viewports. At two widths it had passed 34 route-width screens with 0 failures and
114 warnings, 57 per width. At three widths the first run checked 51 screens and found 5 failures at
360, all on the status routes: the three action links wrapped inside one inline link box, so the
centre of "Back to setup" landed in the gap between its two line boxes and was reported as covered
by the parent paragraph. `ui/static/bittern.css` now lays that row out as a wrapping flex row, and
`ui/templates/status.html` gives the row its class. The re-run passed 51 screens with 0 failures and
171 warnings, 57 per width; the 44 pixel warning set did not grow. That run is the evidence for the
answer: 360 passes, so it is the supported minimum and not a design-only floor, and both phone
widths are acceptance widths. The layout breakpoints are 38rem, 44rem and 60rem, so neither width
is a midpoint sample; the four-width run now measures 68 route-width screens and both phone widths
must pass. [review.md](design/review.md#widths) records the budgets.

**OQ-28 evidence.** As of 2026-11-21, BIT-020 has landed and `make ui-browser-check` writes one
full-page screenshot per route and width to gitignored `build/ui-screenshots/`, with no screenshot
committed. A run is 68 default images from 17 screens and 13 routes at four widths, plus an
`-expanded` copy for each screen with a closed disclosure. That set is the per-run working artifact
the answer keeps out of git; the curated set for a gate result or release is the durable record.
[review.md](design/review.md#screenshots) states the retention rule.

**OQ-30 evidence.** On 2026-11-21 the maintainer decided the camera step's shape: the cameras added
so far are listed at the top of the step, discovery and manual entry add one more, and one review
applies them all. That settles where cameras accumulate and how they are committed, and it settles
that removing one from the list is not the destructive remove. It does not settle how many cameras
one search pass may adopt: a candidate-by-candidate add (today's shape), selecting several
discovered cameras and collecting credentials for each in one pass, or importing a list of addresses
and sign-ins. All three fit the specified destinations, because they differ inside the add
destination and in what one add commits, not in the step's list or its one review. The measurement
that decides is still the four-camera time budget in the register row. Evidence:
[the step's specification](design/flows.md#the-camera-step) and
[its note](notes/2026-11-21-multi-camera-step-spec.md).

**OQ-32 navigation destination after first run.** `Setup` stays in the header after the first run
completes and is the only route to change configuration
([base.html](../ui/templates/base.html), line 18; [flows.md](design/flows.md#the-setup-defect)).
[ADR 0027](adr/0027-flow-layer-above-patterns.md) makes the navigation model binding, and N5 says a
completed flow is absent from the header, so leaving the entry is a known contradiction rather than
an undecided label.

Options: keep the entry and rename it `Configuration` when a configuration surface exists, with
[BIT-036](plan/implementation-plan.md#bit-036-first-run-and-flow-contradictions-from-the-flow-layer)
owning the route and the surface; hide the entry after the first run completes, with reconfiguration
staying a reset ([ADR 0017](adr/0017-reset-levels-and-decommissioning.md)); leave it as it is and
record the intent that the first-run wizard remains the only route to change configuration.

Recommended: leave the header unchanged for now and let BIT-036 own the rename, so accepting
ADR 0027 does not mandate an undesigned navigation change. A configuration surface is now decided in
[ADR 0048](adr/0048-owner-configuration-plane.md) and flows amendment S1, so the rename option is
viable; the header change is still BIT-036's, not a side effect of accepting ADR
0027. Renaming the entry while it opens the first-run wizard would relabel the defect instead of
fixing it.

**OQ-33 linkable and transient states.** F8 classifies a state as persistent, object scoped or
transient, and the table in [flows.md](design/flows.md#linkability) records the current assignment.
The assignment decides what a bookmark or refresh returns and what a future HTMX swap may replace
without a URL. The current table marks `/ui/setup` conditional and
`/ui/cameras/{id}/remove` object scoped, while the apply operation view has no route yet
([BIT-014](plan/implementation-plan.md#bit-014-long-running-operation-progress)). No HTMX swap
changes a state today; the status fragment is the only fragment.

Options: stable for status, the camera list and a camera edit page, with setup, review, apply and
remove transient; stable for status and the camera list only, with every object-scoped screen
transient; every GET-rendered state stable, including the wizard steps, with the session encoded in
the URL.

Recommended: the first. Status and the camera list render from appliance state, and a camera edit
page is worth a bookmark while the camera exists. Setup, review, apply and remove depend on a
session, a one-shot result or a destructive commit, so they redirect with an explanation when their
state is gone and are never the only record of a result. A future HTMX swap must keep a stable URL
for a persistent state and must not silently replace a transient one.

**OQ-57 recording duration.** Frigate has no single duration key. The clip window is
`record.alerts.pre_capture` and `post_capture`, with the same pair under `record.detections`; the
default is 5 seconds each and pre-capture is capped at 60 seconds. Retention is a `days` value per
category. The plane therefore shows seconds and days, never a derived scalar. The open part is the
grouping: one pair applied to both review categories, or two pairs. The provisional default is one
pair, because the owner thinks of one clip, and the renderer can still emit both. The Frigate facts
were checked on 2026-12-14 against the 0.18.3 record documentation, not a newer release.

**OQ-58 recording modes.** The current product defaults record continuous and motion, and retain
alerts and detections, all for `storage.recording.retention_days`
([defaults/frigate.yaml](../defaults/frigate.yaml)). With continuous mode at the same window, motion
retention is redundant; with events mode, continuous and motion days are 0 and the alert and detection
blocks carry the clips. The v3 to v4 migration defaults to continuous, so no recorded footage
changes category. Motion-only is a third state the renderer can express but the owner cannot
name; v1 does not offer it. The Frigate facts were checked on 2026-12-14 against the 0.18.3 record
documentation.

**OQ-59 automatic camera management.** The existing actions are the chrony server on `cam0` and the
DHCP reservations rendered from the camera inventory (`templates/chrony`, `templates/dnsmasq`).
Discovery is separate and explicit: WS-Discovery and unicast probing under
[ADR 0024](adr/0024-onvif-discovery-levels.md), and the plane does not add a discovery job. Turning
the switch off cannot leave the appliance serving a stale reservation or a camera with no address
without saying so; the smallest reversible default is one switch, default on, with the effect named.
Per-action switches are the fallback if one switch proves too coarse.

**OQ-60 detection off.** Frigate's recordings troubleshooting states that with `detect: enabled: false`
no alerts or detections are ever created, so alert and detection retention keeps nothing, while
continuous and motion retention still work (checked 2026-12-14). Bittern has no second event source in
v1: ONVIF events are not wired into Frigate motion or detection
([BIT-027](plan/implementation-plan.md#bit-027-robust-onvif-profiles-ptz-and-field-interoperability)).
So "analysis only with events from another source" is not available today. The copy must state that
alerts stop and recording continues.

**OQ-61 configuration navigation.** The flow amendment is in
[flows](design/flows.md#the-configuration-flow-amendment-s1). It adds N6, a
`/ui/configuration` destination and a `Configuration` header entry, and it removes the old claim that
any reconfiguration is a reset. [OQ-32](#register) still owns the final placement and the treatment of the old `Setup` entry,
and [BIT-036](plan/implementation-plan.md#bit-036-first-run-and-flow-contradictions-from-the-flow-layer)
owns the header wiring. If OQ-32 chooses a different placement, the flow amendment changes only the
header row and N6; the destination, entry, exit and persistent result stay.

## Dependencies between questions

Some questions cannot be answered well in isolation. Answer the left side first, or answer both in one
ADR:

| Pairing | Why they travel together |
| --- | --- |
| OQ-04 then OQ-05 | The A/B mechanism determines whether day-one A/B is cheap or expensive. |
| OQ-09 then OQ-06 | TPM and disk encryption depend on the chosen board and firmware. |
| OQ-09 then OQ-18 | Price follows the BOM, not the other way round. |
| OQ-12 then OQ-13 | Support access and telemetry share the same remote path and privacy story. |
| OQ-12 then OQ-20 | The telemetry and egress promise constrains whether a public NTP pool is acceptable. |

Owner roles are placeholders until the project has named people: maintainer (product and release),
security, frontend, image, runtime, network, QA, release. If a role has no owner, the maintainer owns
it by default and should say so in the next review.

## Resolved questions

Resolved questions graduate to an ADR and are listed here for history: the question, the decision, a
link to the ADR, and the date. They keep their ID and are not renumbered. The process itself is
recorded in [ADR 0001](adr/0001-adopt-architecture-decision-records.md).

| ID | Question | Resolution | Decision | Date |
| --- | --- | --- | --- | --- |
| OQ-01 | Which license does Bittern use? | MIT for all original Bittern code and documentation. No Apache-2.0, no CLA; contributions are inbound under MIT; a DCO is optional and not adopted; the Bittern name and logo are not licensed under MIT. | [ADR 0013](adr/0013-branding-and-licensing-constraints.md), [LICENSE](../LICENSE) | 2026-11-14 |
| OQ-02 | Which language for `bitternd` and the `bittern` CLI? | Go for `bitternd` and the `bittern` CLI, statically linked binaries built from vendored modules. | [ADR 0015](adr/0015-agent-language.md) | 2026-11-14 |
| OQ-03 | Which UI stack for `bittern-ui`, and how does live video reach the browser? | Server-rendered Go `html/template` with HTMX, embedded in `bitternd`, TLS by default. The live-video half was split out as OQ-23 and resolved by ADR 0034. | [ADR 0019](adr/0019-ui-stack.md), [ADR 0034](adr/0034-live-view-owned-by-bittern.md) | 2026-11-14; live view 2026-11-26 |
| OQ-23 | How does live video reach the browser? | **Resolved 2026-11-26.** Live view is a Bittern page on the authenticated 443 surface. MSE is the primary transport, HLS is the fallback, and WebRTC, 8555, go2rtc 1984 and Frigate 5000/8971 stay off the LAN and tailnet. The player is never inside an HTMX swap region. | [ADR 0034](adr/0034-live-view-owned-by-bittern.md) | 2026-11-26 |
| OQ-24 | How does the schema represent an appliance with no recording drive? | Schema version 2 requires `storage.recording.drives` and defines an empty list as the explicit unconfigured media state. Version 1 documents migrate before validation. | [ADR 0018](adr/0018-recording-capacity-pool.md), [schema v1 to v2](../schema/migrations/README.md) | 2026-11-14 |
| OQ-25 | Should the appliance offer a local kiosk UI on an attached display? | **Answered 2026-12-19 by owner direction.** Yes. The web-facing UI stays login-required for every route, including live view. The kiosk reuses the Bittern UI with an unauthenticated live-only viewer and the authenticated admin UI; setup is reachable on the kiosk display; setup complete with no cameras shows sign-in; setup complete with a configured camera and no session shows live view with Sign in; expiry or logout returns to live view if a camera is configured, otherwise sign-in; kiosk admin uses the existing administrator password with an on-screen keyboard; idle timeout is configurable with a 15-minute default and 1-minute to 12-hour range under the retained 12-hour absolute cap; the setup QR and short code render on the kiosk surface and clear after setup. Recorded in [ADR 0049](adr/0049-kiosk-mode-authentication-and-boot-state.md) (Accepted and implemented 2026-12-19); OQ-66, OQ-67 and OQ-71 are answered, OQ-68 remains partly open for Tailscale SSH policy and lost-password recovery (the WireGuard-path OS account and tunnel-only SSH model is implemented by [ADR 0050](adr/0050-wireguard-remote-access-and-tunnel-only-ssh.md), see [the implementation note](notes/2026-12-19-wireguard-remote-access-implementation.md)), and OQ-69 and OQ-70 remain open. | [ADR 0049](adr/0049-kiosk-mode-authentication-and-boot-state.md), [kiosk implementation note](notes/2026-12-19-kiosk-mode-implementation.md) | 2026-12-19 |
| OQ-31 | May a missing recording drive block boot? | **Answered 2026-11-21.** No. Boot completes and the UI reports the fault, but Frigate does not start and recording never falls back to the OS disk. The media fstab line gains `nofail` and a bounded `x-systemd.device-timeout`; the Frigate unit uses `RequiresMountsFor` and an `ExecStartPre` mountpoint check; status distinguishes not attached, attached but not mounted, and mounted but failing its write test; `storage-setup.sh` rewrites existing fstab lines, so the change migrates on its next run. The history is in the note below. | [ADR 0028](adr/0028-missing-recording-drive-and-boot.md) | 2026-11-21 |
| OQ-34 | What bytes does `payload.sha256` cover? | **Answered 2026-11-22.** The payload is a files-only archive, and `payload.sha256` is the SHA-256 of that archive exactly as distributed. `manifest.json` and `manifest.json.sig` are separate release assets, not archive members. The manifest's `files` list carries per-file size, SHA-256 and mode for the extracted tree, so both transport and installed content are checked. The rule does not depend on the delivery model. | [ADR 0031](adr/0031-update-channel-on-github-releases.md), [release signing tool note](notes/2026-11-21-release-signing-tool.md) | 2026-11-22 |
| OQ-36 | How should the publish dry run reach the `beta-draft` key without a temporary branch policy? | **Answered 2026-11-22.** Both `beta-draft` and `beta` admit the `app-beta-*` tag and the `main` branch. A dispatch at `main` carries `refs/heads/main` for the signing and approval jobs, so the branch policy admits them; the tag-push fallback still uses the tag policy. The temporary dry-run policy procedure is retired, and the no-secret dry-run environment is not needed for the release path. | [ADR 0033](adr/0033-dispatch-driven-release-trigger.md) | 2026-11-22 |

Frigate+ support remains open as OQ-07; the MIT decision does not settle it.

### OQ-31 history

**Boot hazard, recorded and answered on 2026-11-21.** Before ADR 0028,
`packaging/storage-setup.sh` wrote
`UUID=<uuid> /var/lib/bittern/media ext4 defaults,noatime 0 2`, with no `nofail`, and the
[POC runbook](runbooks/gk41-poc.md#prepare-the-recording-drive) forbade `nofail`. When the drive was
present at install and was missing at the next boot, `local-fs.target` failed; on a headless
appliance the expected result was emergency mode with no UI. That boot behaviour was inferred from
the fstab line on 2026-11-21, not measured on the GK41. `install.sh` continued with a warning when no
eligible drive was found, so an install with no drive wrote no fstab line and still booted.

Consequences: the owner lost the UI and the status page at the moment storage failed, so a cable,
enclosure or power fault became a console visit. Frigate cannot start without media, which is
correct, and recordings must not fall back to `/`, because filling the OS drive breaks updates and
the appliance ([ADR 0014](adr/0014-dedicated-recording-drive.md),
[ADR 0018](adr/0018-recording-capacity-pool.md)).

Options: keep the hard fstab failure and accept emergency mode; use a systemd mount unit with
`nofail`, an explicit degraded storage state and a Frigate start gate such as `RequiresMountsFor` or
a mount-source check, so boot continues but recording does not start on the OS disk; or fall back to
a mount on the OS disk. The fallback was rejected because it violates ADR 0014's separation and
silently fills the OS drive, and it hides the fault.

Recommended at the time: the mount unit with `nofail`, the degraded storage state and the Frigate
start gate, after measuring the boot and gate behaviour on the GK41. That option changes the
runbook's blanket no-`nofail` rule and the reading of ADR 0014's "must be mounted at boot".
[ADR 0028](adr/0028-missing-recording-drive-and-boot.md) records that decision; this note keeps the
history of the question.

Do not leave a resolved question in both places. A question resolved by an ADR moves here; a row
answered in place under the design-system change classes stays in the register with its answer and
is not copied here. Keeping both copies guarantees they diverge.

## How to answer a question

1. Timebox the investigation. If the answer needs more than a day of evidence gathering, split the
   question or choose a reversible interim option and record it as such.
2. Gather evidence, not preference: an upstream document, a spike result, a costed BOM, a legal term,
   or a test on real hardware. Link it in the ADR.
3. Write the ADR in `docs/adr/`, using the next free number. State the decision, the alternatives, the
   consequences and what would make us revisit it.
4. Move the row: delete it from the register above and add a line with the ADR link and the date.
   When [the design-system change classes](design/evolution.md#change-classes) record the decision in
   a design document instead, keep the row and put the answer, the date and the evidence in its last
   cell.
5. Update anything that referenced the ID: tickets in this repository, the implementation plan, and
   README or architecture text that hedged on the answer.

If the answer contradicts an accepted ADR, do not edit that ADR silently. Write a new ADR that
supersedes it and link both directions.
