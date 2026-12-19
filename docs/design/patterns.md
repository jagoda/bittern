# Patterns

- Date: 2026-11-18; updated 2026-12-19
- Status: Accepted. The token and component layer underneath these patterns is implemented in
  `ui/static/bittern.css` and the templates. The pattern rules remain the review target where the
  current screens do not yet meet them, and the v0.3 flow layer in [flows.md](flows.md) is binding
  from v0.6.
- Applies to: the first-run wizard, the add-and-list step, status, camera list and detail, camera
  edit, a long-running operation, a destructive action, the live wall, the recordings wall, and a
  degraded or error state.
- Companion documents: [README.md](README.md), [audience.md](audience.md), [copy.md](copy.md),
  [copy-inventory.md](copy-inventory.md), [tokens.md](tokens.md),
  [components.md](components.md), [flows.md](flows.md),
  [professional-test.md](professional-test.md).

A pattern knows the shape of one screen and the steps inside it, not the route sequence or the
transition between screens; those are in [flows.md](flows.md). A pattern composes components from
[components.md](components.md), uses tokens from [tokens.md](tokens.md), and does not restyle a
component. Each pattern names its one job, where the primary action sits, its steps, its states,
and the rules a reviewer can check.

## First-run wizard

**Job.** Move an unconfigured appliance to a valid applied configuration once, from a phone, with
enough evidence for the owner to trust the result.

**Primary action.** One per step, at the bottom of the step in normal flow. The final primary
action is "Apply configuration" on the review screen. The apply itself moves to the operation
pattern; the review screen does not hold the request open.

**Steps.**

1. Setup token and administrator password at `/ui/setup`. The token arrives by QR or fragment, or
   by the grouped fallback code. Nothing is copied between devices.
2. Welcome at `/ui/wizard`. State what will happen and that nothing is written until Apply.
3. Network at `/ui/wizard/network`. Show lan0 and cam0, the address, and carrier. One action:
   continue.
4. Storage at `/ui/wizard/storage`. Show the media path, presence, free space, and reserve.
5. The camera step at `/ui/wizard/camera`. The cameras added so far, one row each, then the add
   control. Adding a camera opens the add destination, where the search on cam0, a compact candidate
   and the manual address are the same step; a camera already in the list is changed on its own
   settings destination. The add-and-list pattern below owns the rows, the per-camera settings and
   the validation.
6. Review at `/ui/wizard/review`. Group by camera, show the source of every discovered value and
   each camera's own values, give each group a Change settings link, and name the one effect that
   applies every camera.
7. Apply. Return the operation view owned by
   [BIT-014](../plan/implementation-plan.md#bit-014-long-running-operation-progress), then the
   done screen.
8. Done at `/ui/wizard/done`. Say what was applied, what is running, and what failed, including a
   partial camera check.

**Components.** Page shell, title block and lede, stepper, preview notice, plain section and card,
fact list, table and table wrapper, fieldset and field, disclosure, alert, button, busy state, page
links.

**States.** First visit, token expired, token rate-limited, no JavaScript, network carrier down,
storage missing, camera found, camera auth required, camera unreachable, no camera found, partial
discovery, one or several cameras added, a camera that failed its check, the pending list cleared,
validation error, review, applying, apply failed, apply succeeded but health failed, already
configured, session expired.

**Rules.**

| ID | Rule | Check |
| --- | --- | --- |
| W1 | A wizard is used only for ordered, unfamiliar work; a repeat owner gets direct edit. | Q1 and template read; a configured appliance does not replay the wizard. |
| W2 | Show the step and the total: "Step 4 of 6: Cameras" at phone width; full list at desktop width. Mark the current step with `aria-current="step"`. | Q2, Q6, and 360 and 1280 screenshots. |
| W3 | Back never validates and never loses answers. Continue validates only the current step. | Submit test and Q7. |
| W4 | Every step has one primary action at the bottom in normal flow. The action names the next effect. | Q1 and template read. |
| W5 | Review groups by object, shows the source of each discovered value, and gives each group a Change settings link. | Q1, Q3, and Q10; review screenshot. |
| W6 | The final button names the effect: "Apply configuration", not "Finish" or "OK". | Q9 and template read. |
| W7 | After apply, the wizard is not the edit surface. The owner edits from the camera list. | Q1 and the route inventory in [routes.go](../../agent/internal/ui/routes.go). |
| W8 | The flow works without JavaScript, including the setup token and every form. | No-JavaScript test and Q5. |
| W9 | A partial success names the part that failed. "Setup complete" is not allowed when a camera or health check failed. | Q5 and the done-screen state matrix. |
| W10 | The primary action stays in normal flow. A sticky bar is allowed only when the form exceeds about one and a half screens, and it must not cover the focused field. | Q4 and Q6 at 360. |

The current review screen has only "Edit camera" and "Back to welcome", so it fails W5. The current
done screen can say "Setup complete" beside a failed snapshot, so it fails W9. The current apply
POST blocks, so it fails the operation pattern below.

## Add-and-list

**Job.** Build a list of items one at a time, each with its own settings and its own secret, and
commit the whole list once. The camera step is the first use: several cameras on one appliance,
often with different sign-ins, added in one setup and applied together.

**Primary action.** The step's continue action at the end of the step in normal flow, after the add
form, which names the destination it leads to: "Review configuration". The add control is a link or
a secondary button, never a second filled button, and it is available at every list size. Each
item's own settings destination has one filled action, "Add camera" or "Save camera settings", at
the bottom of its form. A row's Edit settings and Remove from list are quiet links or secondary
buttons.

**Steps.**

1. Read the list at the top of the step: one row per item, in the order the items were added.
2. Read a row's deciding facts: the name, the address or path that identifies it, where the values
   came from, its secret state, and its check state.
3. Add an item with the add control. The add destination searches first, keeps the manual fallback
   and asks for that item's own sign-in and stream values; the item's search evidence sits behind a
   disclosure, not in the row. Choosing a discovered candidate fills that camera's name, address and
   hardware address in place and names the camera that filled them; the secondary fallback control
   repeats the same selection for a browser without HTMX, so the normal path needs no second submit.
   The values filled belong to the item being added, never to another item.
4. On success the owner returns to the step, the new row appears in its outcome state, and every
   other row is unchanged.
5. Change an item with its row's Edit settings. Save returns to the destination the settings was
   opened from; a validation failure stays on that item's destination.
6. Remove an item from the list with its row's Remove from list. No confirmation: nothing has been
   written yet.
7. Continue to the one review with the step's filled action. The review lists every item with its
   own values and applies them all once.

**Components.** Page shell, title block and lede, stepper, plain section and card, fact list, state
pill, button, link, disclosure, inline alert, error summary, empty state, page links. The pattern
adds no component and no token: a row composes the existing card, fact list, state pill and link,
and a pending item's settings reuse the edit form's fieldset, field, disclosure and error summary.
If a pending row needs an anatomy the camera card does not have, that is a component change with
its own evidence, not a row restyled from this pattern.

**States.** No items yet, one item, several items, an item whose check failed, an item not applied
yet, search empty, search failed, add validation failed, settings validation failed, the item is not
in this list, session lost, and the review that follows the list.

**Rules.**

| ID | Rule | Check |
| --- | --- | --- |
| A1 | The list sits at the top of the step and the add control below it. Adding never clears, reorders, or hides the list, and the add control is never disabled by another item's state. | Q1 and Q5; two-item screenshots at 360 and 1280. |
| A2 | One row per item, carrying the item's own name, the facts that identify it, its secret state and its check state, plus Edit settings and Remove from list. Do not repeat an item in a summary and a row. | Q1 and Q2; template read. |
| A3 | Validation is per item. Only the item being added or edited is validated, the failure renders on that item's destination, no other row changes, and the next add is available immediately. A refusal the appliance reports at apply belongs to the item it names and is shown on that item's row, with the raw detail behind technical details. | Q15; the failed-add, two-item and apply-refusal tests. |
| A4 | Settings are per item. A row's Edit settings renders that item's own values only, including its own advanced disclosure. Opening one item's settings, or its disclosure, changes nothing on another item. | Q11 and Q15; a two-item walk. |
| A5 | A saved secret is never rendered. A blank secret field keeps the saved secret only while the address, port and path are unchanged; a changed endpoint asks for it again and says why. | Q10; [E6](#edit-form) and [UX-10](../principles.md#ux-10-editing-keeps-unchanged-secrets-and-never-echoes-them); the redaction and reveal tests. |
| A6 | Remove from list is not a destructive action: nothing is written yet, so it needs no confirmation and no dedicated page. The row says what is lost, which is the secret typed for that item, and the label is never the destructive one. | Q9; [D6](#destructive-action); the remove-from-list test. |
| A7 | The continue action is available as soon as one item is in the list, and it validates nothing that is already in the list. An item whose check failed stays in the list and does not block continue. | Q1 and Q15; the failed-check row test. |
| A8 | An empty list is an empty state: why it is empty, that nothing is applied yet, and one action that adds the first item. It never links to another flow that does not add the item. | Q1, Q5 and [C5](copy.md#empty-states); empty-state screenshot. |
| A9 | An item's saved identity is assigned when it is added and does not change when its name changes, so a rename keeps its saved secret and never moves it to another item. | Q10; the rename test that reads the secret back. |

The empty state, the remove-from-list action and the per-item validation are the parts the camera
list's add-from-listing path inherits when [BIT-029](../plan/implementation-plan.md#bit-029-multi-camera-inventory-and-add-from-listing)
lands it. That path's rows are applied cameras, so its remove is the destructive pattern in
[D1 to D7](#destructive-action), and the two labels must stay distinct on both surfaces. The
pattern's destinations are in [flows.md](flows.md#the-camera-step); this section owns the rows, the
per-item settings and the validation.

## Status page

**Job.** Answer "is the appliance working, and if not, what do I do?" in one screen, with evidence
available on demand.

**Primary action.** When the appliance is ok, the page has no filled button; its primary action is
the first text link to the next real task, usually "Manage cameras". When the appliance is
degraded or failed, the first repair action becomes the only filled button and sits at the top of
the ranked issue list.

**Steps.**

1. Read the overall state sentence and the time the status was built.
2. Read the ranked issues, first the one that needs a decision.
3. Open the failing section, then its evidence, if the cause is not obvious.
4. Take the next action: retry, open a section, or go to the object that owns the failure.
5. Refresh, or wait for the update card's 15 second refresh, without losing focus or scroll position.

**Components.** Page shell, title block and lede, status summary, section heading, status badge,
fact list, table and table wrapper, inline alert, disclosure, empty state, page links.

**States.** Booting, ready, degraded, updating, failed, unknown section, not applicable section,
stale status, partial data, no data yet, unavailable API, expired session, reconnecting, factory
version, update available, up to date, update check failed, update cannot install, update installing,
update failed, update rolled back, update waiting, update interrupted, update stuck, update cannot
read the settings, leftover download, update service stopped, not enough free space, update recovery
started, update recovered, apply failed without a completed restore, apply rolled back.

**Rules.**

| ID | Rule | Check |
| --- | --- | --- |
| S1 | One overall sentence, then issues ranked by what needs a decision. Do not render nine equal cards with no entry point. | Q2 and 1280 and 1920 screenshots. |
| S2 | The overall state is a word plus shape plus colour, and the word is repeated in the sentence. | Q5 and greyscale screenshot. |
| S3 | Unknown is not zero. Not applicable is not "has not reported yet". Stale data says when it was built. | Q5 and the status tests named in [UX-2](../principles.md#ux-2-a-failure-names-the-step-the-effect-and-the-next-action). |
| S4 | Every failing section names the failing step, the effect, and the next action. | Q7 and the state matrix. |
| S5 | Evidence, raw paths, and per-check detail sit behind a disclosure, not in the primary sentence. | Q10 and template read. |
| S6 | The update card refreshes every 15 seconds, or every 2 seconds while an update or rollback runs. The poll replaces only the card's live facts and actions, keeps the action controls with stable ids, and never replaces the status page's disclosures, table wrappers, or other controls. It does not move focus, steal scroll, or announce every unchanged section. | Q6, the live refresh browser check, and a keyboard pass with the fragment refresh. |
| S7 | Tables are comparison only, inside a named focusable scroll region; rows that are records stack as a description list below 44rem. | Q4 and Q6; keyboard pass and 360 screenshot. |
| S8 | A healthy page may have no filled button. A degraded page has exactly one repair action. | Q1 and the state matrix. |
| S9 | The update card always names the running version and the last check result. A failed, offline, rate-limited, or too-old-installer check never reads as up to date. A check that found a release this appliance cannot install says so in plain words, names the current preparation kit as the remedy, and offers no install action. The factory baseline is named as the factory version. | Q5 and Q7; the update card state tests, the refusal state tests, and the four-width screenshots. |
| S10 | Update actions are POST forms with the administrator session and a CSRF token. Check and install answer an HTMX request with the card fragment only and no redirect, so the result and progress appear in place; the ordinary POST still redirects for a browser without JavaScript. The fragment is never the status page or another page shell. Install is absent without a verified newer version; roll back is absent without a saved previous version; every action is absent while an update or rollback runs. | Q5, Q8, Q11 and Q14; the action guard, session, CSRF, inline-card and install browser checks. |
| S11 | Install and rollback show the current step and the measured progress, and the update card's live region polls every two seconds while either runs. A failure names the step and the effect, and offers the next action. | Q5, Q7, and Q14; the operation fragment and state tests. |
| S12 | A manual rollback asks for confirmation on its own destination and states that configuration and recordings are not reverted. It is a secondary, destructive-variant action, not the page's filled action. | Q1, Q9, and Q13; the rollback confirmation test and 360 screenshot. |
| S13 | A live poll that cannot reach the daemon shows a reconnecting notice beside the live region, leaves the panel and its owner state in place, and clears the notice after the next successful poll. | Q6 and the live refresh browser check with the fragment request aborted. |
| S15 | A stuck update state names the state, the effect, and one recovery action, and hides check, install, and rollback while it stands. The recovery action has its own confirmation destination at `/ui/status/updates/recovery` that states what changes and what is not touched. A recovery that starts a transaction reports started, recovered, or still stuck with the reason; it never claims success from a cleared request alone. | Q5, Q7, and Q11 to Q15; the recovery state tests and the four-width screenshots. |
| S14 | A card action that does not navigate acts in place and must not replace the page with itself. Installing from the status page keeps the URL, does not reload the page, and shows the preparing or downloading step and the progress region in the update card. The HTMX response is the card fragment, never the status page, and a marker outside the card survives the swap. | Q11 and Q14; the status install browser check at four widths, including the page-structure and outside-marker assertions. |
| S16 | A terminal apply attempt that did not commit is a page-level banner immediately after the overall summary and before the first section card. Failed with no completed restore is `.alert`; rolled back is `.notice notice-degraded`. The banner says what happened, what it affects, and what to do, offers one "Review configuration" action at `/ui/wizard/review`, shows the attempt time when the contract supplies one, and keeps the raw reason in Technical details. An older response with only `apply_state` renders the generic banner without an invented time or reason. | Q5, Q7, and Q10; the apply outcome tests and the four-width screenshots at `/ui/status?apply=failed` and `/ui/status?apply=rolled-back`. |

**Apply outcome states.** The overall state stays independent of the latest apply attempt, as the
status contract requires. The banner carries the outcome, not the badge, until
[OQ-55](../open-questions.md#register) decides whether a proven live drift should degrade it.

| State | Where | What the owner reads | Next action |
| --- | --- | --- | --- |
| Failed, no completed restore | page banner, `.alert` | "The last configuration change did not finish." The effect names a possible mix of old and new settings, and the recording effect when the failure kind is known. The attempt time follows when recorded. | Review configuration |
| Rolled back | page banner, `.notice notice-degraded` | "The last configuration change was undone." The effect says the requested change is not active and recording continues with the previous settings. The attempt time follows when recorded. | Review configuration |
| Failed or rolled back without failure detail | page banner from `apply_state` alone | Generic wording from the state, with no invented time, kind, or reason. | Review configuration |
| Applied, not applied, applying, or rolling back | no banner | A transient attempt belongs to the operation view; the status page keeps the overall state. | none |

The current status page has an overall badge and reason, but then nine cards of equal weight. It
also says "This section has not reported yet" for sections that may be not applicable. S1 and S3
are the first fixes.

The update card is one independent card in the status grid. It composes the existing section
heading, status badge, fact list, inline alert, button, link, and page links; it adds no variant and
no token. Its job is to say what version is running, whether a verified update is offered, what the
last check found, and the one update action the owner can take. The card is persistent: an unknown
section, a failed check, and a running operation each render a named state instead of an empty card.
The actions go to the authenticated POST routes under `/ui/status/updates/`, and a manual rollback
has a dedicated confirmation destination at `/ui/status/updates/rollback`. The states and the
limitation are recorded in
[the update card note](../notes/2026-11-22-update-card-ui.md). The refusal state that names the
installer and the preparation kit is recorded in
[the installer compatibility floor note](../notes/2026-11-29-installer-compatibility-floor.md).

## Live view

**Job.** Show the cameras clearly, say whether each stream is live, and recover or name the exact
failure without reloading the appliance.

**Primary action.** While the streams play there is no filled action. The quality control is a
secondary choice. When a stream cannot start, the player's one retry action is the next step, and
the snapshot remains visible. The layout picker and the pane camera picker are secondary controls.

**Steps.**

1. Read the grid or the single camera: each camera name, its live state and the sentence that says
   what is happening.
2. Watch a stream, or read the snapshot when the stream cannot start.
3. Choose a layout of one, four, six, eight, nine or sixteen panes from the icon radio group, or
   leave it automatic. The wall changes in place and every player that stays visible keeps playing.
   Bittern remembers the choice on this device only.
4. Press an empty placeholder, or use that pane's camera chooser, to assign a camera. The pane fills
   in place; no form stays on an empty pane.
5. Select a pane and read its stream selector and current-stream line. Choose main, sub or snapshot.
   A manual choice stays until the owner changes it; a one-stream camera shows one option and why.
6. Enter full screen to fit the chosen layout to the whole screen. Leave with Escape, or swipe down
   at least 120 pixels on a touch screen. The wall shows that hint on entry and says so if the browser
   refuses full screen.
7. Read each pane's camera name and state in its own overlay; the name fades with the overlay, and a
   failed pane keeps its name and one sentence.
8. If a stream stalls or drops, read the bounded reconnect attempt and wait, or take the named next
   action.

**Components.** Page shell, page title block, plain section, status badge, live player island, live
pane and overlay, camera picker, layout picker, button, link.

**States.** No cameras, one camera, several cameras, a grid with empty panes, connecting, playing,
switching, stalled, reconnecting, offline, unsupported codec, session ended, device limit, a wall
above the tested capacity, not started on this screen, no JavaScript, camera removed, camera
disabled, snapshot available and snapshot unavailable.

**Rules.**

| ID | Rule | Check |
| --- | --- | --- |
| LV1 | The single-camera view uses the full content width, one active player, and a camera picker only when more than one enabled camera exists. | Q1 and Q2; 360 and 1280 screenshots. |
| LV2 | The player is a stable node outside every HTMX swap region. A sibling server-owned line may poll; the player never is its target. | The template guard, the runtime `closest()` check, and the browser poll walk. |
| LV3 | Every connection state has a word, a sentence and, when it cannot recover, a next action. A retry label names the action. | Q5 and Q7; the browser state walk. |
| LV4 | Recovery is bounded and visible. The page names the attempt and the wait, then falls back to HLS or the snapshot. | Q5; the player state walk and the proxy tests. |
| LV5 | The stream control is a compact icon radio group for main, sub and snapshots with accessible names, and the pane overlay prints the current stream as a word. The selected choice carries a check glyph and a thicker border, so it is never colour alone. A camera with one configured stream shows one glyph and the reason rather than three choices that do nothing. | Q9; the compact-control, selector, current-stream and one-stream browser checks. |
| LV6 | The browser receives no upstream URL, camera address, stream name or credential. | Q10; the live template scan and the proxy tests. |
| LV7 | The class prior and the current capacity are enforced before a connection opens, and the active count is exposed. | Q4 and Q8; the browser capacity checks at 360, 390, 1280 and 1920. |
| LV8 | Without JavaScript the page still shows the latest snapshot and a named next action. | Q5; the no-JavaScript template path. |
| LV9 | The layout is data: one of 1, 4, 6, 8, 9 or 16 panes from one area rule over a grid of areas, `auto` resolved from the enabled inventory, a per-pane camera assignment, and a per-device cookie. The picker is a native radio group with one inline SVG per arrangement, an accessible name, and a selected state that does not rely on colour. A new count is a row in the area function, not a template. | Q1 and Q6; the area, layout, cookie, icon and preset tests; the layout screenshots. |
| LV10 | A class prior of 4, 8 or 16 live panes and a dropped-frame signal decide how many panes play. Demotion takes the least-visible automatic pane after two 10 second windows above 2 percent, promotion returns one pane after 300 seconds quiet and 60 seconds below 0.5 percent, a manual quality is never touched, and the proxy enforces a hard 16. The page says when it is above the tested capacity. | Q5; the capacity, hysteresis, manual-choice and proxy-limit tests. |
| LV11 | Each pane is its own player island. One failing camera names itself in its own pane while the others keep playing, and replacing one pane replaces only that island. | Q5 and Q11; the failure and assignment checks; the template guard. |
| LV12 | A pane plays sub by default in a multi-pane layout and main in the single-pane layout, and its selector switches main, sub and snapshot at runtime without a reload. A layout choice and a camera assignment act in place, keep the players that stay visible, and never navigate. Full screen keeps the layout and the pane choices. | Q11 to Q16; the quality, in-place, layout and full-screen checks. |
| LV13 | A poll during playback leaves every player, every open control and the chosen layout alone. | Q6; the grid poll check and the player isolation guard. |
| LV14 | The media box sizes from the space it is given on both axes. It is never the stream's native size, never wider than its container and never taller than the available height. The picture is contained and letterboxed, never cropped. An aspect box reserves the space before the first frame, so metadata cannot move the layout. The grid fills the view without page scrolling; the phone shows one pane in the available area without horizontal scrolling. | Q4; the 1920x1080 and 3840x2160 browser cases at four widths, the reserved-box check and the QEMU live phase. |
| LV15 | Full screen contains the current layout, with no header, toolbar, border or padding. The layout, the pane names and the quality choices are unchanged; the one pixel gap remains. It is requested directly from the click on the wall; a refusal shows a plain-language notice. It leaves by Escape, a swipe down of at least 120 pixels on touch, or the browser's own exit, and there is no exit button. Escape still exits while a pane overlay has focus. | Q6 and Q8; the full-screen, refusal, hint and gesture checks for six and eight at four widths. |
| LV16 | A pane's quality, camera and pane controls live in that pane's own compact overlay, shown for the pane under the pointer or keyboard focus and hidden after three seconds. Three stream glyphs and one camera glyph replace the text stack, and the shown overlay stays within 30 percent of the smallest sixteen-pane cell at 360 and 1280. A hidden pane overlay is inert and click-through. A click that starts on a shown video dismisses that pane's overlay and the wall overlay, a click elsewhere on the wall dismisses the wall overlay, and a click that starts hidden reveals the controls. The wall overlay carries only the layout picker and full screen. Tab reveals the pane overlay with visible focus, Escape exits full screen, and the no-JavaScript path keeps real forms. | Q6 and Q8; the compact-control, area-budget, click-dismiss, click-through, Tab and Escape checks; the no-JavaScript template path. |
| LV17 | The pane wall is one tab stop with a roving tabindex and arrow-key geometry over visible panes only. The selected pane is the focused pane, shown by the inset focus ring and its own overlay, never by a border. Every occupied pane has a camera name; a failed pane keeps it. | Q6 and Q9; the keyboard pass and the selected-pane check. |
| LV18 | An empty pane is a distinct placeholder with one centered plus icon and "Choose camera", not a visible form. The whole pane opens its own camera chooser, it holds no player and opens no media session, and fourteen placeholders at sixteen panes read as empty slots. | Q2 and Q4; the placeholder, no-session and sixteen-pane screenshots. |

Slice 1a implements LV1 to LV8. Slice 1b implemented the 1/2/4/9 presets.
[ADR 0037](../adr/0037-nvr-grid-per-pane-quality-and-full-screen.md) replaced LV9, LV10, LV12, LV14
and LV15 and added LV16 and LV17; [BIT-023](../plan/implementation-plan.md#bit-023-live-view) landed
the replacement on 2026-11-27. [ADR 0038](../adr/0038-live-wall-controls-act-in-place.md) replaces
the control model in LV5, LV9 and LV12, the full-screen exit in LV15, the overlay split in LV16 and
the visible-pane keyboard rule in LV17, and adds LV18. The browser cases named in each rule are in
`tests/browser/live.mjs`.

## Time display

**Job.** Show every browser-facing timestamp in the viewer's own time zone without changing what the
appliance stores, logs, exports, or answers over its API.

**Rule.** UTC is the data. The browser is the display. A stored instant, an API value, an
`appliance.yaml` value, a log line, a support bundle, and an incident or export keep UTC with an
explicit `Z` or offset. Only the visible `<time>` text changes. The conversion lives in one shared
helper, not in a page's handler or template arithmetic.

| ID | Rule | Check |
| --- | --- | --- |
| T1 | One shared time element. Every browser-facing timestamp renders through `time[data-local-time]` with its UTC instant in `datetime` and its UTC fallback text. `ui/static/local-time.js` is the only code that replaces the visible text. | `rg` for `time[data-local-time]` and for a second formatter; the Go time-element tests. |
| T2 | The viewer zone comes from `Intl.DateTimeFormat().resolvedOptions().timeZone`, carried back in the `bittern_ui_time_zone` first-party cookie and validated as an IANA name. It is not an appliance setting and not a reason to ask the owner to configure anything. | The browser check runs in `Europe/Stockholm`; the status, camera, operation and recordings screenshots read the local note and times. |
| T3 | The page names the zone once, in plain words, next to the first block of times: "Times are shown in your local time (Europe/Stockholm)." A timestamp does not repeat the zone suffix beside every value. | Q9; the four-width screenshots and the local-time browser assertion. |
| T4 | A calendar day is the viewer's local day. Its start and end are explicit instants from the browser, not a `YYYY-MM-DD` string interpreted as UTC. The day length follows the IANA rules, so a daylight-saving day is 23 or 25 hours. | The recordings unit cases for spring-forward and fall-back, and the fixture that anchors its day at local midnight. |
| T5 | Without JavaScript, or without `Intl`, every visible time is UTC and the shared note says UTC and why. The page never silently shows the wrong zone. | The no-JavaScript recordings case and the server fallback assertions. |
| T6 | Text that leaves the screen, including a support bundle, a log excerpt, and an incident export, is UTC with an explicit `Z` or offset. It is not localized and it is not copied from the visible `<time>` text. | Template and export-route read; the UTC `datetime` remains the source. |
| T7 | A fragment swap re-renders the new times through the same helper. Status, operation and update fragments do not carry their own formatter. | The HTMX swap path in `local-time.js` and the status live-refresh case. |
| T8 | A time-only label, such as the rail's start and end, uses the same shared time element and time-only format. It does not add a second formatter. | Q5 and Q9; the 360 and 1280 rail screenshots and the browser edge-label assertion. |
| T9 | A media clock is the media's own position. A readout that names a recorded minute derives it from the loaded segment's start instant plus `currentTime`; the requested minute is a request, not a displayed fact. When the media starts earlier or a seek clamps, the page says what it shows. | The browser clock-agreement cases after load and after a seek, and the `currentTime` advance assertion. |

The recordings page is the first surface that also changes its server query, because a day is data,
not decoration: the browser sends the local day's start and end instants and the server groups and
queries that interval. Every other browser timestamp is an absolute instant, so the shared time
element is enough and the page needs no second request.

## Recordings

**Job.** Show the camera wall at one retained minute, let the owner move that one minute forward or
back within what is kept, and leave for live in one labelled action.

**Primary action.** None is filled. The page commits nothing and asks for no decision, so the filled
button count is zero and the primary action is the play/pause control in the single transport row, a
word plus a glyph at a 44 target. The day control, the one-minute steps and the rail are secondary.
This is the same shape as the healthy status page and the playing live wall, which have no filled
action either.

**Steps.**

1. Read the day, the time and the transport. The day and the readout are the viewer's local day and
   clock; the readout is the only precise value on the page.
2. Read the wall. Each pane carries its camera name and its own state; no pane carries a transport.
3. Move the one cursor: drag the rail, use the arrow keys, or press one minute back or forward. Every
   visible pane follows the same minute.
4. Play, pause, or step. The Speed control starts at 1x and offers 1.5x and 2x for the whole wall.
   A gap in one camera does not stop the others, and a gap in all of them is the page's no-recording
   state.
5. Choose another day from the days that have recordings inside the retained window, or type a wall
   time in the native time entry and press the same "Open" action.
6. When the wall cannot play, read the reason and take the one repair action: status for the media, the
   camera list for a camera.
7. Leave for live with "Live", or follow the header.

**Components.** Page shell without the footer, as on the live wall; title block and lede; fieldset and
field with its read-only value variant; [time range and marked spans](components.md#time-range-and-marked-spans)
with its one coverage track and its review bands; [time element](components.md#browser-time); button;
link; page links; inline alert; status badge; live pane and compact pane overlay; the live player
island for the recorded media element.

**States.** The state matrix follows. Each row names where it renders, what the owner reads, and the
one next action.

| State | Where | What the owner sees and reads | Next action |
| --- | --- | --- | --- |
| Opening | page | Reserved boxes and camera names, then an indicator after 250 ms. "Opening the recording from 21:53." | wait; after about 12 seconds the pane names that the browser could not start the recording |
| Playing | page | Pictures and readout run from the media element's own position at the chosen speed (1x on load), overlays hide after three seconds. "Playing from 21:53." | pause, step, Speed, Live |
| Waiting | page and panes | The last frame stays visible, the readout stops at the media position. "Waiting for the recording." | wait; after about 10 seconds the pane names the stall and the page offers play again |
| Paused | page | One held frame per pane, readout static at the media position. "Paused at 21:53." | play, step, Live |
| Scrubbing | page and panes | The readout follows the cursor, the transport word is "Scrubbing", the picture still shows the last settled minute. "To 21:47." and the pane line "Showing 21:53". | release the rail, or step one minute |
| End of recording | page and panes | The last frame stays, the readout holds the media end. "End of recording." | one minute forward, or play again |
| No recording for this camera at this minute | one pane | The camera name, no picture, the track shows the gap. "No recording at 21:53." | one minute back or forward, or the rail |
| No recordings on a retained day | page | No rail, no player, the day control keeps the day. "No recordings on this day. Bittern has no recording on 7 Dec 2026." | "Open 6 Dec 2026" or Live |
| A day outside the retention window | page | No rail, no player, the day control keeps the asked day. "7 Nov 2026 is outside the 14-day retention window." | "Open 8 Dec 2026" or Live |
| The asked minute is outside the day's recordings | page, notice above the wall | The nearest recorded minute opens; the readout and the time entry show that minute. "No recording at 19:00. Opened the last recording at 09:27." | the player, the step links, or Live |
| Camera unavailable | one pane | Name and one line, no media request. "Front door is not available. It was disabled in Bittern's configuration." | "Open cameras" |
| Recording cannot play | page and one pane | The camera name, no picture, the pane line and the page alert name the browser failure. "The browser could not start the recording."; the status word is "Cannot play." | open the next minute, play again, or Live |
| Media unavailable | page | No player at all, a failed badge. "Bittern cannot read the recordings. The recording drive is not connected." | "Open status" |
| Degraded section | page band below the wall | An amber band that names what still works without pushing the picture down. "Three cameras can play. Front door has no recording at 21:53." | the transport, or "Open status" |
| Session ended | page and player | The player stops, one top-level sign-in replaces the page, and the minute survives the round trip in `next`. | sign in |
| No JavaScript | page | The day and time controls, the readout, one "Open" submit, the JavaScript sentence, and Live. | "Open" |

Two rules carry a limit in this slice: PB5's glyph half is deferred with the schema reason, and PB9's
overlay half is `n/a` because the coverage is the rail's own track and no element overlays a pane.
PB11 is implemented by the no-JavaScript browser case. A rule marked as a limit states why, so the
next reader does not read the gap as a pass. The first slice landed on 2026-12-05; the 2026-12-09
correction added the newest-recorded-day landing, the retained empty-day copy, the minute rail, the
time entry and the named player failures; the 2026-12-13 correction replaced the second coverage bar
with the rail's own track, made the media element the clock, and moved the details below the
picture; the 2026-12-15 correction removed that coverage disclosure in favour of one bounded line
and the Events link, and gave the recorded wall live's per-pane camera chooser and layout picker;
the 2026-12-19 correction added PB21, the transient Speed control with a 1x default and bounded HLS
VOD buffering. Its browser cases are in `tests/browser/recordings.mjs`.

**Rules.**

| ID | Rule | Check |
| --- | --- | --- |
| PB1 | One cursor per screen. One `day` and one `at` are shared by every pane; a pane never has its own cursor, and no pane moves the cursor on its own. | Q1 and Q11; a four-pane walk where only one pane has a gap. |
| PB2 | The cursor is persistent state under F8: `?day=&start=&end=&at=` renders the same viewer-local day and minute after a reload, a bookmark, or a second tab, and the ask is never clamped silently. An explicit minute outside the day's recorded range opens the nearest recorded minute, and the page names the ask and the minute it opened. An absent day lands on the newest retained day with footage; an explicitly asked day stays asked even when it is empty. | Q11, Q13 and Q14; the reload, bookmark, default-day, out-of-window, empty-day and out-of-range cases. |
| PB3 | No false playback. A pane never presents a frame as the cursor minute when it is the previous one, and it says which minute it shows. The readout is the media element's position, never a wall-clock timer. | Q5; the scrubbing state and the browser clock-agreement assertions at load and after a seek. |
| PB4 | A gap is a fact, not an instruction. The pane keeps its camera name, says "No recording at HH:MM.", and the rail's own track shows where footage is. Inside a gap this slice does not name a nearest recorded minute, and no copy may imply one; [BIT-047](../plan/implementation-plan.md#bit-047-nearest-recording-lookup) adds the lookup and the sentence that may follow it. A request outside the day's recorded range is not a gap: it opens the boundary minute and names the adjustment under PB2. | Q5 and Q9; the gap state, the boundary clamp, and a string read against [copy.md](copy.md#glossary). |
| PB5 | One transport for the wall. A pane overlay carries the camera name and that pane's state only, and no stream glyphs, because the recorded stream is the main profile and there is nothing to choose. A per-pane recorded-quality choice is deferred until the schema records a second stream. | Q1 and Q9; template read; `n/a` for the glyph half, with the schema and renderer reason. |
| PB6 | Transport state is a word beside the readout, in sentence case, and never colour alone. It follows the media element's `playing`, `waiting`, `stalled`, `error` and `ended` events, never the click that asked for playback. The page adds no badge variant for playing, paused or opening; a badge appears only for a real failure or degraded state. | Q5 and Q9; the greyscale read, the component inventory and the stalled, player-failure, opening-pause and ended browser cases. |
| PB7 | The day control offers only days inside the retained window that have at least one recording, and the window is stated in words with its unit. Retention is a maximum, not a promise of continuous coverage: a retained day with no footage says so and is never described as outside the window. | Q5 and Q9; the day fixture with a pruned day and a retained empty day. |
| PB8 | When the recordings cannot be read, the page renders no player, names the reason, and offers one repair action that lands on status. | Q5 and Q7; the media-unavailable state at four widths. |
| PB9 | The coverage is painted into the slider's own track, behind the thumb, and never becomes a second bar, a legend or an element over a pane. The 30 percent overlay budget in LV16 is `n/a` while the coverage stays in the track. | `n/a` for the overlay; the browser asserts there is no `#playback-timeline` and the coverage layer takes no pointer events. Reopen it if an overlay is proposed. |
| PB10 | The cursor is a native range: arrows move one minute, Home and End go to the first and last recorded minute, and the page adds no second arrow-key scope. The day row's native time entry resolves to the same `at` minute through the same "Open" action. The pane wall's arrow geometry applies only while the wall has focus. | Q6; the keyboard pass with the rail focused and then the wall focused, and the time-entry case. |
| PB11 | Without JavaScript the page renders the day control, the readout, one "Open" submit, the sentence that playing a recording needs JavaScript, and the Live exit. It does not promise a still frame. | Q5 and Q14; the no-JavaScript browser case, which also checks that the rail, transport and wall are not visible. |
| PB12 | The media box is reserved before the first frame, so changing the cursor never moves the layout and the transport stays usable while a pane opens. | Q4; the reserved-box check at four widths. |
| PB13 | The rail is one control. Its own track is the coverage: hourly buckets wide enough to read, recorded cells filled and empty cells left as the track, with no per-segment stroke and no second bar, legend or separate marker lane. Contiguous footage is one continuous run; a gap shows only when a whole bucket has no footage. The merged union is restated as one bounded line below the picture, naming at most three spans and ending "and more"; there is no twistie and no row per span. The link to Events for the visible day sits directly under it, and the track's ends are labelled in viewer-local time. Coverage is the union of the displayed cameras' segment intervals, never a sum. | Q5 and Q9; the 360 and 1280 screenshots, the 24-cell unit case, the layout-gap cells, the coverage-line cap and union cases, and the browser edge-label assertions. |
| PB14 | The recording day and its segment bounds are the viewer's local day, sent as explicit start and end instants. The page does not assume the appliance zone or a UTC calendar day. | Q5 and Q11; the daylight-saving unit cases and the browser fixture at local midnight. |
| PB15 | One clock, from the presented picture. The server sends the loaded segment's start instant; the readout, the rail value, the time entry and the one-minute links derive from `mediaStart` plus the media time of the last frame the browser presented, and fall back to `currentTime` only where the browser reports no frames. A seek is applied and confirmed, and a clamped or earlier start is named as the minute actually shown. The readout cannot outrun the picture when the media clock runs on without it. | Q5, Q11 and Q15; the browser clock agreement after load and after the back-minute seek against a presented frame's media time, and the readout holding while the frame report is frozen and `currentTime` advances. |
| PB16 | The page names a failed media load and a starved picture. If play does not start or a stall does not recover, the pane line and the page alert say "The browser could not start the recording." or the stopped-playing sentence, the status word says "Cannot play", and the next action stays visible; the page never leaves a black still behind a Pause label. When segments are buffered and the clock runs but the browser presents almost no frames, the pane says the picture is not keeping up and gives the observed rate, the status word says "Picture not keeping up", the last frame stays visible, and the load is not treated as failed. | Q5 and Q7; the stalled, player-failure, opening-pause and starved-picture browser cases and their accessible status. |
| PB17 | The player is the primary content. The controls sit in one compact toolbar, the bounded coverage line and the degraded band sit below the picture, and at 1280x800 the picture starts within 40 percent of the viewport. At 360x800 the picture is at least as tall as it is wide. | Q2 and Q4; the browser height-budget assertion at 1280x800 and the square-picture assertion at 360x800. |
| PB18 | The picture is not text- or image-selectable and has no draggable still. A click on the picture toggles the same play/pause action, the video is keyboard reachable once it has a frame, and its accessible name starts "Recorded video from". | Q6 and Q8; the browser click, tabindex and accessible-name assertions. |
| PB19 | The review marks share the one rail. The rail's own track draws the visible day's review bands for the wall's cameras: an alert is a solid band, a detection is a striped band, and no second timeline, marker lane, legend or playhead is added. The marks take no pointer events, focus or key handler; the native range keeps every pointer and arrow-key action, and one bounded review read covers the visible day and camera set. | Q1, Q3, Q6 and Q10; the template, the greyscale read, and the browser pointer and keyboard checks. |
| PB20 | A band narrower than one CSS pixel is not drawn; its hour keeps one tick per severity present, spanning that hour, so a day-scale rail never claims a span it cannot show. A drawable band spans the item's own start and end. The wall renders no per-item review list: the bounded coverage line is the recorded record, and the Events link for the visible day is the keyboard path for the pointer marks, where every item is a row. | Q5 and Q8; the day-scale and hour-scale screenshots, the alert and detection greyscale read, and the events-link assertion. |
| PB21 | Every new recording view starts at 1x. The Speed select is labelled, offers 1x, 1.5x and 2x, and changes the native media element rate for every pane without seeking, pausing or replacing the one media clock. Pitch stays preserved where the browser supports it. Pause and resume keep the exact media position and the chosen rate; the URL stays minute-granular. Playback must advance at the chosen rate against wall time and present frames at 1x; a decoder that cannot keep up is a client limit, not a player timing loop. The VOD buffer is bounded and played media is evicted. | Q5, Q9 and Q15; the Go template and script contract cases, the browser `speed` case (2x, 1.5x without a jump, pause/resume), and the 1x wall-to-media and frame-presentation assertions in the playing and back-minute cases. |

**Review checks.** Walk the state matrix with a fixture that has one continuous camera, one camera
with a gap, one disabled camera, one stalled segment and no recording drive; read the four widths,
including the square picture at 360 and the 40 percent control budget at 1280; tab the rail and the
picture in both scopes; check the readout against the video's own position after load and after the
back-minute seek; read the copy against [copy.md](copy.md#glossary) and the forbidden words in
[the slice note](../notes/2026-12-05-recordings-first-slice.md); and confirm the URL contract with a
reload, a bookmark and a pasted out-of-window minute.

## Managed-device list and detail

**Job.** Show every camera Bittern manages, its state, the one fact that decides the next action,
and a path to edit, test, or remove it.

**Primary action.** "Add camera" is the page-level primary action. It sits above the list when the
list is empty and in the page header row when the list is populated. Each card's Edit is a
secondary button or a link, not a second filled primary action. Testing a picture is a secondary
action on the card. Removing a camera is a quiet destructive link that leads to the destructive
pattern.

**Steps.**

1. Scan the list for a camera in a failed or degraded state.
2. Read the address or last seen time as the deciding fact.
3. Open Details for checks, MAC, vendor, model, and the last test picture.
4. Edit, test, or remove from the card.
5. Return to the list with a persistent flash that says what changed.

**Components.** Page shell, title block and lede, plain section and card, camera card, test picture
preview, status badge, state pill, fact list, disclosure, empty state, button, link, page links,
inline alert.

**States.** Empty, one camera, many cameras, long name, non-ASCII name, disabled, ok, degraded,
failed, unknown, never tested, test picture shown, test picture unavailable, auth required,
unreachable, removed, apply running, removal failed.

**Rules.**

| ID | Rule | Check |
| --- | --- | --- |
| L1 | One row or card per camera. Do not repeat a camera in a summary and a detail card. | Q1 and template read. |
| L2 | Each card shows one state word, the address or last seen time, and one next action. | Q2 and 360 and 1280 screenshots. |
| L3 | A failing check is shown on the card; the full check set is behind Details. | Q5 and template read. |
| L4 | Disabled is a lifecycle state, not a health failure. It uses the state pill, not a red status badge. | Q5 and greyscale screenshot. |
| L5 | The empty state offers a direct add action, not only "Open setup". | Q1 and Q5; empty-state screenshot. |
| L6 | Long and non-ASCII names wrap without clipping or pushing the action off screen. | Q4 and the long-name fixture at 360. |
| L7 | Removing a camera never happens from the list; it goes through the destructive pattern. | Q1 and template read. |
| L8 | A flash result persists after the redirect and is not a toast. | Q5 and the redirect test. |

The current list puts a filled Edit button on every card and the empty state's only action is
"Open setup", so L5 and the primary-action rule fail. The current card already keeps the detail
behind a disclosure, which is the part to keep.

## Edit form

**Job.** Change one camera's settings safely, with the current values visible, the secret never
echoed, and one clear apply action.

**Primary action.** "Apply camera change" at the bottom of the form in normal flow. "Cancel" is a
link back to the list. The form is one column at every width, with the control maximum from
[tokens.md](tokens.md).

**Steps.**

1. Open the camera from the list. The page names the camera and the fact that a change is being
   made.
2. Show current values, grouped by owner model: identity, stream, sign-in.
3. Keep required fields visible. Put optional overrides in a named disclosure, not in the main
   path. The sub stream override is one such disclosure: it is tested by connecting before saving,
   and a blank value removes the saved sub profile.
4. On submit, validate, keep values, link and focus the summary, and repeat the message at the
   field.
5. Apply through the operation pattern if the apply is slow. On success, return to the list with a
   persistent result.
6. A changed address or stream asks for credentials again. An unchanged secret stays saved and is
   never rendered.

**Components.** Page shell, title block and lede, fieldset and field, label, hint, error,
disclosure, button, link, inline alert, error summary, busy state.

**States.** Unchanged, changed, required missing, invalid value, address changed, credentials
needed, credentials kept, discovery refresh, apply running, apply failed, saved, camera removed
while editing.

**Rules.**

| ID | Rule | Check |
| --- | --- | --- |
| E1 | The label is visible above the field and never replaced by a placeholder or a visually hidden label. | Q8 and template read. |
| E2 | Required fields are marked on the field. Optional fields are marked or grouped as optional. Never put a required field inside an "Optional" group. | Q7 and Q8; template read. |
| E3 | Optional overrides live in a disclosure whose summary names the fields. Required identity and stream fields stay outside it. | Q1 and Q9; template read. |
| E4 | Validate on submit, not on every keystroke. Keep every value. Link and focus the summary. Repeat the same message at the field. | Q7 and the submit test. |
| E5 | Error copy says what happened and how to fix it, without "invalid", blame, or a raw status code. | Q7 and Q9; string read. |
| E6 | A saved secret is never rendered. A blank credential field keeps the saved secret only when the address, port, and path are unchanged. | Q10, the applier tests in [UX-10](../principles.md#ux-10-editing-keeps-unchanged-secrets-and-never-echoes-them), and a template scan. |
| E7 | Use `inputmode="numeric"` for ports, `inputmode="decimal"` for IPv4, `autocomplete` for credentials and one-time codes, and a show/hide control for a password. | Q8 and a template read. |
| E8 | The primary action sits at the bottom of the form. A sticky bar is allowed only for a form longer than about one and a half screens, with safe-area padding and no covering of the focused field. | Q4 and Q6 at 360. |
| E9 | After apply, return to the camera list or detail, not to the wizard. | Q1 and the route inventory in [routes.go](../../agent/internal/ui/routes.go). |

The current form puts required port and path inside "Advanced settings" whose hint says "Optional",
does not link or focus the error summary, and has no password show/hide. E2, E4, and E7 are the
first fixes. The current secret behavior is the part to keep.

## Long-running operation

**Job.** Show what is running, how long it has run, what happened last, and whether the owner can
leave or retry, without faking progress.

**Primary action.** There is no filled primary action while the operation runs. The only actions
are a safe "Close this page" or "Back to status" link when leaving is safe, and "Retry" after a
failure. A second start is refused with a plain message.

**Steps.**

1. The owner starts the operation from the review or edit screen.
2. Under 100ms: no indicator; the result appears directly.
3. 100ms to 1 second: change the control state, no spinner.
4. After 250ms: show a sentence with the step and an indeterminate indicator.
5. After 10 seconds: show named steps, elapsed time, and the last result. Use a percentage only if
   it is measured.
6. The operation persists. A refresh or a reopened tab returns to the same state.
7. On success, show what changed and the next real task.
8. On failure, name the failing step, the effect, whether it rolled back, and the next action.

**Components.** Page shell, title block and lede, busy button, status badge, fact list, inline
alert, disclosure, button, link, page links.

**States.** Not started, queued, running, waiting for the recording software, validating, writing,
restarting, health checking, succeeded, succeeded but health failed, failed, rolled back, busy
second start, reconnected, stale view.

**Rules.**

| ID | Rule | Check |
| --- | --- | --- |
| O1 | No indicator under 100ms. No spinner flash for an instant action. | Q5 and the fake-slow test. |
| O2 | An indicator appears after about 250ms and has a sentence beside it. | Q5 and [UX-11](../principles.md#ux-11-show-a-visual-progress-indicator-after-250ms). |
| O3 | Over 10 seconds shows named steps, elapsed time, and the last result. No fake percentage, no stall at 99 percent. | Q5 and the BIT-014 operation test. |
| O4 | The operation survives refresh, a reopened tab, and a closed browser. The owner can return to it. | BIT-014 acceptance test and Q5. |
| O5 | One operation at a time. A second start gets a plain "already running" message, not a duplicate run. | BIT-014 acceptance test. |
| O6 | The page says whether it is safe to close. If it is safe, say so; if not, say why. | Q5 and copy read. |
| O7 | A failure names the failing step, the effect, the rollback result, and the next action. | Q7 and the failure test. |
| O8 | Reduced motion removes the spinner movement but keeps the step, the elapsed time, and the result. | Q5 and the reduced-motion pass. |
| O9 | The result is persistent, not a toast. A refresh shows the same result. | Q5 and the reload test. |
| O10 | The live region carries the step, progress, and status only. Technical details sit outside it, so an open disclosure and its focus survive every poll. A lost poll shows a reconnecting notice and does not replace the panel. | Q6 and the operation live-region test. |

The apply now starts a persisted operation, redirects to `/ui/wizard/apply`, and records the
current step, the elapsed time, and the terminal result. A reload shows the same operation, and a
second start is refused. The operation section in the status contract, the update, reset and
prewarm writers, and the no-JavaScript automatic refresh remain with
[BIT-014](../plan/implementation-plan.md#bit-014-long-running-operation-progress).

## Destructive action

**Job.** Remove or reset an object with the exact effect stated, a deliberate confirmation, and no
change if the owner cancels or the action fails.

**Primary action.** The destructive button, placed after the effect statement, in normal flow. It
repeats the action: "Remove camera", not "Yes". "Cancel" is a link back to the object. A low-blast
action does not get a dialog; it happens and offers undo. A high-blast action gets a dedicated
confirmation page, not a modal.

**Steps.**

1. The owner chooses Remove from the camera card.
2. The confirmation page names the object, what is deleted, what is kept, and what stops.
3. The owner confirms with the destructive button or cancels with the link.
4. The action runs. A failure changes nothing and says so. A success returns to the list with a
   persistent result.

**Components.** Page shell, title block and lede, fact list, inline alert, destructive button,
link, page links.

**States.** Not confirmed, confirmed, typed phrase required, phrase mismatch, cancelled, running,
failed, succeeded, object already gone.

**Rules.**

| ID | Rule | Check |
| --- | --- | --- |
| D1 | A destructive action names the object and the exact effect: what stops, what is deleted, what is kept. | Q1 and Q9; template read. |
| D2 | The primary button repeats the action. No "Yes", "OK", or "Are you sure?". | Q9 and template read. |
| D3 | Camera removal uses a dedicated confirmation page, not a modal. Typed confirmation is only for wipe and reset, per [ADR 0017](../adr/0017-reset-levels-and-decommissioning.md). | Q1 and the ADR; template read. |
| D4 | The destructive button uses the destructive variant, not the primary action style, and is not red alone. | Q5 and Q9; greyscale screenshot. |
| D5 | A cancelled or failed action changes nothing and says so. | Q7 and the remove test. |
| D6 | A low-blast action prefers undo over a dialog. A routine action is not confirmed just because it is reversible. | Q1 and the interaction research. |
| D7 | The destructive action is never pre-ticked, never the default focus, and never hidden behind a hover. | Q6 and template read. |

The camera remove page names the camera, the address, and the effect, and states that recordings
are kept. The confirmation uses the destructive button variant, and the camera list reaches it
through the quiet destructive link.

## Degraded or error state

**Job.** Tell the owner what still works, what does not, why, and what to do next, without calling
a warning a failure or a stale value live.

**Primary action.** The first repair action: retry, open the failing section, or go to the object
that owns the failure. It is the only filled button on the screen. If the page cannot repair
anything, it has no filled button and the next step is a text link.

**Steps.**

1. State the overall condition in one sentence.
2. Name what still works and what does not.
3. Name the failing step and the effect.
4. Offer the next action, then the evidence behind a disclosure.
5. Say when the state was built and whether it is stale.

**Components.** Page shell, title block and lede, status summary, status badge, inline alert,
fact list, table, disclosure, button, link.

**States.** Degraded, failed, partial, unknown, not applicable, stale, offline from the update
channel, authentication required, apply health failure, apply failed without a completed restore,
apply rolled back, data missing, API unreachable.

**Rules.**

| ID | Rule | Check |
| --- | --- | --- |
| R1 | Degraded is not failed. Amber is not red. A warning names what still works. | Q5 and greyscale screenshot. |
| R2 | The page says what still works, what does not, and what to watch. | Q5 and copy read. |
| R3 | The failing step, the effect, and the next action are in text. No "An error occurred". | Q7 and template read. |
| R4 | Unknown, not applicable, empty, and zero are distinct. None is rendered as a blank or a healthy value. | Q5 and the status tests. |
| R5 | A stale state says when the last good status was built. It does not pretend to be live. | Q5 and the stale fixture. |
| R6 | Evidence stays available behind a disclosure. The primary copy does not contain a path, identifier, HTTP status, or service name. | Q10 and template read. |
| R7 | The page works without JavaScript and the error state is reachable from the normal route. | No-JavaScript test and Q5. |

The current status page separates the overall state from section states, which is the part to
keep. It does not separate "has not reported yet" from "not applicable", and it uses red for
several conditions that are not blocking failures. R1 and R4 are the first fixes.

## Cross-pattern rules

These apply to every pattern above.

| Rule | Check |
| --- | --- |
| One primary action per decision. A read-only page may have none. | Q1 and template read. |
| The primary action is in normal flow, at the bottom of the form or at the top of the ranked issue list. | Q1, Q4, and Q6. |
| State is word plus shape plus colour, and the word is repeated in the sentence. | Q5 and greyscale screenshot. |
| No modal for a routine action. A modal is only for a short decision that needs the context behind it, and v1 has none. | Q1 and template read; no dialog markup in the route templates. |
| No action depends on hover. | Q6 and Q8; keyboard and touch pass. |
| No secret is rendered, logged, or placed in a URL. | Q10 and the security tests in [SEC-1](../principles.md#sec-1-a-secret-has-one-storage-location-and-a-redaction-test). |
| The same noun is used across the flow: camera, setup, status, configuration, apply. | Q9 and a string search. |
| A result persists after a redirect or a reload. | Q5 and the reload test. |
| The page works at all four acceptance widths: 360, the supported minimum, and 390, 1280, and 1920, with no page-level horizontal scroll. | Q4 and the BIT-020 browser check. |
| Every interactive control meets its role's target: 44 by 44 for navigation, action rows, and whole-row targets, and 24 by 24 elsewhere, including a link inside a sentence. | Q8 and the browser check warning list read by role. |
| The page works with JavaScript disabled. | Q5 and the no-JavaScript test. |

## Copy rules

These apply to every pattern above and to every owner-facing string in a template or a handler.
The owner is in [audience.md](audience.md), the glossary and the sentence rules are in
[copy.md](copy.md), and the current violations and their replacements are in
[copy-inventory.md](copy-inventory.md).

| ID | Rule | Check |
| --- | --- | --- |
| C1 | Primary copy uses only the glossary's owner term. An internal term appears only where the glossary allows it. | Q9 and a string read against [copy.md](copy.md#glossary). |
| C2 | The default path never names a component the owner did not install. Say what the component does and keep its name for technical details. | Q9 and the component table in [copy.md](copy.md#components-the-owner-did-not-install). |
| C3 | A hint says what to type, gives one example, and says what happens if the field is left blank. It does not explain the protocol, the file, or the service. | Q7 and a hint read without its label. |
| C4 | An error names the effect and the next action, says what was kept, and keeps the raw cause out of primary copy. | Q7 and [copy.md](copy.md#errors). |
| C5 | An empty state says why it is empty and offers one action that fills it. | Q1 and Q5, and [copy.md](copy.md#empty-states). |
| C6 | A confirmation names the object, what stops, what is deleted, and what is kept. The button repeats the action. | Q9 and [copy.md](copy.md#confirmations). |
| C7 | A disclosure holds optional detail only. No required field, error, consequence, secret, state, security instruction, or only action is behind a summary. | Q1 and Q5, and the never list in [copy.md](copy.md#disclosures-and-technical-details). |
| C8 | The same object has the same name on every screen in the flow. | Q9 and a string search. |

The copy rules are new at v0.7 and the current screens do not yet meet them. The inventory is the
work list, and the rewrite is one change after
[BIT-035](../plan/implementation-plan.md#bit-035-decouple-qemu-assertions-from-rendered-copy).

## What the patterns do not decide

- The exact route for the operation view.
  [BIT-014](../plan/implementation-plan.md#bit-014-long-running-operation-progress) owns it.
- Whether the status page uses one column or two at 1920.
  [BIT-033](../plan/implementation-plan.md#bit-033-visual-quality-pass-across-phone-and-desktop)
  owns the visual pass, and the answer is a layout choice, not a new pattern.
- How the add destination selects a candidate, by master-detail or stepwise.
  [BIT-028](../plan/implementation-plan.md#bit-028-camera-onboarding-ux) owns the form; the
  destinations around it are in [flows.md](flows.md#the-camera-step).

Related: [README.md](README.md), [tokens.md](tokens.md), [components.md](components.md),
[professional-test.md](professional-test.md),
[the interaction research](../research/2026-11-21-ui-design-interaction.md).
