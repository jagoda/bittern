# Camera time sync and the timezone value

- Date: 2026-12-12
- Status: implementation and decision record. The appliance, Frigate and camera zone paths landed
  together; the device capability tiers are tested against the Go fake, not a product camera.
- Type: investigation, implementation, and open-question triage.
- Related: [ADR 0035](../adr/0035-appliance-as-time-authority.md),
  [ADR 0046](../adr/0046-appliance-zone-drives-camera-overlays.md),
  [camera time note](2026-11-27-camera-time-onvif.md),
  [appliance time note](2026-11-27-appliance-time.md),
  [Frigate assessment](../research/frigate-assessment.md), [status contract](../status.md),
  [OQ-41](../open-questions.md), [OQ-43](../open-questions.md), [OQ-56](../open-questions.md)

## The owner question

"How does camera time sync work? I assume we need to define the timezone for this somewhere."

The answer has two halves. Clock synchronisation already has a design and code: the appliance takes
time from the house network, serves it to cameras on `cam0`, and sets a camera that supports ONVIF
time operations. The timezone is also already in the configuration as `identity.timezone`; what was
missing was that the value did not reach the system, the Frigate container, or a camera whose clock
source is NTP. This change connects those three consumers and makes an unknown zone fail load.

## How time sync works today

| Question | Answer | Evidence |
| --- | --- | --- |
| Who provides time to the appliance? | `chronyd` is a client on `lan0` only. The provisional source is `pool pool.ntp.org iburst`; the source set is [OQ-20](../open-questions.md). | `templates/chrony/chrony.conf.tmpl:13-17` |
| Who serves time to cameras? | The same `chronyd` serves NTP on the `cam0` address only, with `allow <cam0 subnet>` and `local stratum 10`. | `templates/chrony/chrony.conf.tmpl:19-37` |
| Which network path and ports? | Camera DHCP on UDP 67, camera NTP on UDP 123, both accepted on `cam0` only. No NTP accept exists on `lan0` or the tailnet, and the forward chain has no route between the segments. | `templates/nftables/bittern.nft.tmpl:37-45`, `:48-52`; `templates/dnsmasq/dnsmasq.conf.tmpl:1-12` |
| How do cameras find the server? | DHCP option 42 points at the appliance. The ONVIF path also writes the appliance's `cam0` address as the manual NTP server. | `templates/dnsmasq/dnsmasq.conf.tmpl:11`; `agent/internal/cameratime/sync.go:321` (`tryNTP`) |
| What happens on a camera NIC with no internet route? | The appliance serves the last known time at stratum 10, so every camera can still agree with the recording timeline. The status reports the appliance as `never-synchronised` or `drifted` rather than claiming the clock is right. A source-less appliance does not correct its own drift. | `templates/chrony/chrony.conf.tmpl:19-24`; `docs/status.md:116-142` |
| Does the camera get a clock if the appliance is offline at boot? | Yes. No boot unit waits for `chrony.service`; first boot is ordered before `bitternd` and has no time dependency. | `agent/packaging/bittern-first-boot.service`; [ADR 0035](../adr/0035-appliance-as-time-authority.md) section 3 |
| What is the clock interval? | Adoption marks a camera due; thereafter one check per camera every 15 minutes, with hourly and six-hourly backoff after failures. | `agent/internal/cameratime/runner.go:19-35`, `:137-212`; [ADR 0035](../adr/0035-appliance-as-time-authority.md) section 5 |

The system and hardware clocks are UTC. `rtcsync` copies the UTC system clock to the RTC, and no
product path calls `date -s`, `hwclock`, `settimeofday`, or `clock_settime`. The static assertion is
`TestNoCodeSetsLocalClock` in `agent/internal/timezone/timezone_test.go`.

## How a camera gets the right overlay time

The camera clock and the camera overlay zone are separate. A camera can have the right UTC instant
and still burn the wrong local hour into its picture. The sync path therefore tries the zone tiers
below, once per camera, and caches the first one the device keeps.

| Tier | What Bittern sends | DST handling | Re-apply at a transition |
| --- | --- | --- | --- |
| `iana` | The IANA name, for example `Europe/Stockholm`, with `DaylightSavings` set to the current state | The camera's tz database computes the offset | None |
| `posix` | A POSIX string generated from tzdata, for example `CET-1CEST,M3.5.0,M10.5.0/3` | The rule travels in the string; the camera flips itself | None for DST; the rule is re-applied if tzdata changes it |
| `offset` | The offset in force now, for example `CET-1` or `CEST-2` | Bittern changes the offset | Yes, scheduled at the next transition |
| `camera` | The camera's own zone, preserved so its clock source keeps working | The camera's own rule, which may be wrong | Not applicable |

`agent/internal/timezone/transition.go:23` derives the next transition and
`agent/internal/timezone/transition.go:105` derives the POSIX rule from the real tz database.
`agent/internal/cameratime/zone.go:29` builds the tier list and `agent/internal/cameratime/zone.go:71`
compares the camera's reported local time with the expected wall clock.
`agent/internal/cameratime/sync.go:321` and `:422` try the tiers through `SetNTPMode` or
`SetManualTimeWithDST` and read the clock back. The ONVIF `DaylightSavings` flag is the current
state (`now.In(zone).IsDST()`), not a policy switch; the rule is carried by the name or the POSIX
string, and the fixed-offset tier sends false because its offset already includes the shift.

The result is recorded per camera as `zone_tier`, `zone_verified` and `zone_detail`. A camera that
accepts the write but does not report its local time is shown as accepted but unconfirmed. A camera
that refuses every tier still keeps the clock path where possible and reports the overlay as wrong.
The camera card has a separate overlay sentence, so "clock is correct" and "overlay zone is correct"
are not conflated.

For the fixed-offset tier, `zoneAwareNextCheck` brings the next check to one minute after the next
transition. The 15 minute periodic check remains as the repair path for a camera that was offline at
the transition or changed its configuration. The worst case for a healthy fixed-offset camera is one
minute of wrong overlay at a transition; an offline camera keeps the old offset until its first
successful check, which is 15 minutes when healthy, one hour after three failures, or six hours after
24 hours of failure.

## Frigate's own timezone

The pinned release is 0.18.3, published 2026-11-19. The facts below were re-checked on 2026-12-12
against the pinned tag and the current documentation; the source URLs are in
[the Frigate assessment](../research/frigate-assessment.md#time-zone-verified-2026-12-12).

| Question | Finding |
| --- | --- |
| Does Frigate use a container timezone? | Yes. The installation guide sets `TZ` in the compose environment and tells the operator to replace the sample value. |
| What changes with `TZ`? | Frigate's Python log formatter uses `%(asctime)s` with the default local-time converter (`frigate/log.py` at v0.18.3). Its daily 02:00 region-grid refresh uses `tzlocal.get_localzone()` and falls back to UTC with a warning when no zone can be read (`frigate/util/time.py`). |
| Does `TZ` change recording paths or event timestamps? | No. Recording directories are `YYYY-MM-DD/HH/` in UTC. The API's event and recording queries use Unix epoch values, and the hourly and VOD routes accept an explicit timezone. |
| Does Frigate have its own UI timezone? | Yes: `ui.timezone` defaults to the browser's local time, and `time_format` is `browser`, `12hour`, or `24hour`. Bittern does not serve the Frigate UI, so this is not the product surface. |
| What does Bittern render today? | The compose renderer now writes `environment: TZ: <identity.timezone>`. The golden compose files carry the value. |
| What breaks if the container zone and the appliance zone disagree? | Frigate log lines are stamped in a different zone from the journal, so a support bundle interleaves timestamps that look hours apart. Frigate's 02:00 region-grid refresh also runs at 02:00 container time, which is not the owner's 02:00. The recording tree stays UTC either way, so the archive itself does not move. |

The product does not set `ui.timezone`, because the product UI is Bittern's, and Bittern does not
serve the Frigate UI. Bittern's own browser timestamps use the viewer's browser zone, a presentation
rule; `identity.timezone` is the appliance's zone for the system, the container and the cameras, and
it is not an appliance-wide browser setting. A future embedded Frigate screen would need to set both
or explicitly document which surface is which.

## Does the product need a timezone value, and where?

NTP carries UTC. A timezone is not needed to synchronise a clock. It is needed for three labels:

1. How the appliance labels its own logs and local files.
2. How the Frigate container labels its logs and schedules its 02:00 region-grid refresh.
3. How a camera burns local time into its overlay and how ONVIF returns local time.

The existing `identity.timezone` already satisfies all three. The options considered:

| Option | Cost | Verdict |
| --- | --- | --- |
| Derive from the browser at onboarding and store it in `identity.timezone` | Already implemented: the review step prefills the browser's IANA zone, allows an override, and falls back to `UTC`. No operator typing. | Chosen. The value is stored, so it survives the browser that set it. |
| DHCP option 101 or a vendor option from the house router | A DHCP client parser, a per-router configuration, and no guarantee that the router supplies it. The camera segment has no DHCP server other than the appliance, so the value would still have to be stored for cameras. | Rejected as the source of truth. It could corroborate a value later, not replace it. |
| A new field with a schema version bump and a migration | A duplicate of a field that has been required since version 1, a migration for every device, and two values that can disagree. | Rejected. The field exists; the schema version stays 3. |
| Keep the timezone out of the product and use UTC everywhere | No new code, but every owner outside UTC gets a wrong overlay and logs that do not match their day. | Rejected. |

The setup flow is the automatic path: the owner is in the browser when the box is set up, so the
browser's zone is proposed without a prompt. When there is no browser or the value is unreadable, the
applied value is `UTC` and setup still completes. The missing piece is where to change it after
setup; that is [OQ-56](../open-questions.md).

## What breaks if it is wrong

| Failure | Consequence | Control |
| --- | --- | --- |
| A camera clock is hours off | Overlays and camera event headers show the wrong date, and clips cannot be lined up with the recording timeline. | The 15 minute check writes when the UTC differs by more than two seconds; a refusing camera is reported. |
| A camera zone is wrong while its clock is right | The recording is aligned but the burned-in date and hour are wrong, which is what the owner sees in the video. | The tier probe and the separate overlay sentence. A refused zone is never hidden by an `ok` clock. |
| A fixed offset is not re-applied at a DST transition | The overlay is one hour or 30 minutes wrong until the next check. | The transition is scheduled from tzdata, plus the periodic reconcile for a camera that was offline. |
| The Frigate container zone and the appliance zone disagree | Frigate logs are stamped in another zone and its 02:00 region-grid refresh runs at the wrong local hour. | `TZ` is rendered from the same `identity.timezone`; the recommendation is one value for both. |
| The appliance logs and the support bundle disagree | Support compares events in two frames of reference and misreads the sequence. | The system zone is applied by the same apply step, and the journal/Frigate logs carry the same zone. |
| A UI says local while the data is UTC | The owner reads a local time that no artefact uses, or a UTC time without a label. | Stored data, the API, logs and exported text stay UTC. A browser-facing timestamp renders in the viewer's own zone through the shared `<time data-local-time>` element, and the page names that zone once. The browser-local work is presentation only: it does not change the instant, the appliance zone, or what a camera is sent ([design pattern](../design/patterns.md#time-display)). |
| NTP is unreachable on the isolated camera VLAN | Cameras still get one clock from the appliance's stratum-10 local reference. The appliance itself may be wrong and says so. | ADR 0035 section 3 and the status `time` section. |

## What landed in this change

| Area | Change |
| --- | --- |
| Config | `identity.timezone` is validated against the real tz database in the Go validator and the Python reference validator. An unknown zone is `$.identity.timezone` `identity.timezone-invalid`; it is not normalised to UTC. |
| Schema | No new field and no version bump. The field has been required since version 1; the migration tests now assert that version 1 and version 2 documents keep their value. |
| System zone | `timezone.ApplySystem` writes `/etc/timezone` and points `/etc/localtime` at the matching zone file. The apply plan runs it as a journalled step after all native checks and before unit restarts, and the rollback restores the previous zone. |
| Frigate | The compose renderer writes `environment: TZ: <identity.timezone>`; every compose golden carries it. |
| Camera | The ONVIF client gained `SetManualTimeWithDST`; the camera sync tries `iana`, `posix`, `offset`, then `camera`, and caches the tier. The fixed-offset tier schedules the next check at the transition. |
| Status and UI | Each camera carries `zone_tier`, `zone_verified`, and `zone_detail`. The camera card shows a separate overlay sentence, and technical details name the tier and value. |
| Tests | tz database transitions and POSIX rules for Berlin, New York, Sydney, Lord Howe, and Kolkata; fixed-offset re-apply at a transition; system-zone write and rollback; compose golden; schema validation; configuration migration preservation; camera tier fallbacks. |

The schema version is deliberately still 3. A version 4 whose migration only changes the version
number would force every device through a transaction for no shape change, and would create a second
place where the timezone could be described. The field already exists; the change is validation and
consumers.

## Open decisions

- [OQ-41](../open-questions.md): which camera models accept NTP, a pushed time, both, or neither,
  and which honour DHCP option 42. The tier probe adds the zone result to the same matrix.
- [OQ-43](../open-questions.md): which models accept an IANA name, which accept the generated POSIX
  rule, and whether the POSIX DST part actually flips the camera at a transition. The code records
  the tier but cannot prove a future transition without the device.
- [OQ-56](../open-questions.md): where the owner changes the zone after setup. Setup captures it;
  there is no settings screen in this change.

## Verification

`PATH=/usr/local/go/bin:$PATH make check` is the gate. The camera tier paths are tested against the
Go fake endpoint in `agent/internal/cameratime/sync_test.go`; the QEMU virtual camera has no ONVIF
time endpoint, so no QEMU phase exercises them. A hardware run against the Axis reference device
remains the first field evidence for OQ-41 and OQ-43.
