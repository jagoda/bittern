# QEMU live phase follows the compact wall controls

- Date: 2026-11-28
- Status: complete. The full firstboot scenario passed under KVM with the updated live phase.
- Type: verification and test update.
- Related: [ADR 0038](../adr/0038-live-wall-controls-act-in-place.md),
  [ADR 0039](../adr/0039-compact-pane-controls-and-in-place-status-actions.md),
  [compact wall controls](2026-11-28-compact-wall-controls.md),
  [Amcrest sub-stream detection](2026-11-28-amcrest-substream-detection.md),
  [QEMU live browser check](../../tests/browser/qemu-live.mjs),
  [QEMU harness](../../tests/qemu/run.py), [harness README](../../tests/qemu/README.md).

## What changed

The QEMU live phase still carried assertions from before the in-place wall and the compact controls.
It posted the old numeric `preset`, read `data-live-tile` and `data-live-preset`, asked for a layout
through `details.live-layout-disclosure`, and read the old per-pane quality select. None of those
exist after the compact wall change.

`tests/qemu/run.py` now reads the current wall:

- sixteen pane slots with four visible in the automatic layout, two occupied and two placeholders;
- the layout picker is seven native radio values `auto`, `1`, `4`, `6`, `8`, `9` and `16`, and the
  old preset and tile hooks are absent;
- the layout POST sends `layout`, not `preset`;
- every pane has its own overlay, the wall overlay carries no pane quality or camera control, and
  the full-screen exit button is gone;
- the two occupied panes play sub with `one-stream` true for the profile-less fixture.

`tests/browser/qemu-live.mjs` now drives the compact wall in Chromium:

- the layout icons are the visible selection and the no-JavaScript numeric buttons are hidden;
- a pointer on pane 2 reveals only pane 2's overlay;
- the one-stream pane hides the glyph group, shows the one-stream glyph, keeps the current word
  `One stream`, and keeps the stored reason in the accessibility tree;
- a click that starts on the pane video dismisses the pane overlay and the wall overlay, keeps the
  same player node playing, advances the video time, changes no URL, and causes no navigation;
- the layout change from four to sixteen panes keeps the page URL and the player node, causes no
  navigation, and leaves both players playing;
- full screen enters on the wall, has no exit button, and exits with Escape and a 140-pixel downward
  touch swipe;
- the page at 1280x800 has no overflow and both players reach 1920x1080.

The hook table in [the harness README](../../tests/qemu/README.md) now lists the compact pane hooks
and no longer lists `data-live-tile`, `data-live-preset` or `data-live-quality-select`.

## Result

The full scenario ran under KVM with exit status 0:

```text
$ PATH=/usr/local/go/bin:$PATH python3 tests/qemu/run.py firstboot
qemu-harness: accelerator: kvm (/dev/kvm KVM_GET_API_VERSION=12)
qemu-harness: firstboot phase: live-view
qemu-harness:   pass: authenticated live wall renders sixteen slots with two cameras in the
automatic four-pane layout; the layout picker is arrangement-icon radios; pane overlays carry the
compact current-stream word and stream glyph; a video click dismisses the pane and wall overlays
while playback continues; fourteen placeholders hold no player; HLS master, session playlist and
3572-byte segment arrived through the proxy; browser wall: landing /ui/live, automatic four panes,
camera_1 playing at 1920x1080, camera_2 playing at 1920x1080; seven arrangement-icon radios; the
pane overlay appeared and a video click dismissed it with playback running; four to sixteen panes
changed in place with the same player node and both players playing; fourteen placeholders with no
visible control; one-stream glyph; full screen exits with Escape and a 140-pixel swipe; page
1280x800 in 1280x800, screenshots live-view.png, live-view-placeholders.png (4.7s)
qemu-harness: firstboot scenario passed
```

All 23 firstboot phases passed. The live-view phase took 4.67 seconds. Logs are in
`build/qemu/logs/firstboot-20261128-095855/`.

## Next

The release preflight and the generation 7 dispatch follow. Capacity priors and the real ONVIF
profile collection remain [OQ-44](../open-questions.md#oq-44), [OQ-46](../open-questions.md#oq-46)
and BIT-027.
