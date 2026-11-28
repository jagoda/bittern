// Host-side browser assertion for the QEMU live wall (ADR 0038). It signs in to
// the forwarded appliance UI and proves the in-place wall against the two
// virtual cameras:
//
//   - the layout picker is seven native radio choices, each labelled with an
//     arrangement icon and an accessible name, not a numeric button;
//   - the layout changes in place: no navigation, the URL is unchanged and a
//     player that stays visible keeps the same node and keeps playing;
//   - every pane owns its own overlay, with the current-stream line and the
//     stream selector, and the wall overlay holds no pane control;
//   - an empty pane is a placeholder with no player and no visible form;
//   - full screen is entered on the wall and left by Escape and by a swipe down
//     of at least 120 CSS pixels, with no exit button.
//
// The password arrives in the environment so it is not part of the process
// argument list.

import path from "node:path";

import { chromium } from "@playwright/test";

const [, , baseURL, screenshotPath] = process.argv;
const password = process.env.BITTERN_ADMIN_PASSWORD ?? "";
const PLAYER_TIMEOUT = 90000;
const LAYOUT_VALUES = ["auto", "1", "4", "6", "8", "9", "16"];

async function waitForPlaying(page, count, timeout = PLAYER_TIMEOUT) {
  await page.waitForFunction(
    (expected) =>
      document.querySelectorAll('[data-live-player][data-player-state="playing"]').length ===
      expected,
    count,
    { timeout },
  );
  await page.waitForFunction(
    (expected) => {
      const players = Array.from(document.querySelectorAll("[data-live-player]"));
      return (
        players.length === expected &&
        players.every((player) => {
          const video = player.querySelector("video");
          return (
            video instanceof HTMLVideoElement &&
            video.videoWidth >= 1920 &&
            video.videoHeight >= 1080 &&
            video.currentTime > 0
          );
        })
      );
    },
    count,
    { timeout: 30000 },
  );
}

async function showWallOverlay(page) {
  const box = await page.locator("[data-live-grid]").boundingBox();
  if (!box) throw new Error("the live wall has no box");
  await page.mouse.move(box.x + box.width / 2, box.y + box.height * 0.2);
  await page.waitForFunction(
    () => document.querySelector("[data-live-grid]")?.getAttribute("data-live-overlay") === "shown",
    null,
    { timeout: 5000 },
  );
}

async function hideWallOverlays(page) {
  await page.mouse.move(1, 1);
  await page.evaluate(() => {
    if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
  });
  await page.waitForFunction(
    () => {
      const wall = document.querySelector("[data-live-grid]");
      return (
        wall?.getAttribute("data-live-overlay") === "hidden" &&
        Array.from(document.querySelectorAll("[data-live-pane-overlay]")).every(
          (overlay) => overlay.getAttribute("data-live-pane-overlay-state") === "hidden",
        )
      );
    },
    null,
    { timeout: 8000 },
  );
}

function collectPlayers(page) {
  return page.evaluate(() =>
    Array.from(document.querySelectorAll("[data-live-player]")).map((player) => {
      const video = player.querySelector("video");
      return {
        pane: player.getAttribute("data-pane"),
        camera: player.getAttribute("data-camera-id"),
        state: player.getAttribute("data-player-state"),
        profile: player.getAttribute("data-profile"),
        videoWidth: video instanceof HTMLVideoElement ? video.videoWidth : 0,
        videoHeight: video instanceof HTMLVideoElement ? video.videoHeight : 0,
        currentTime: video instanceof HTMLVideoElement ? video.currentTime : 0,
      };
    }),
  );
}

async function run() {
  if (!baseURL || !screenshotPath || !password) {
    throw new Error("usage: qemu-live.mjs <base-url> <screenshot> with BITTERN_ADMIN_PASSWORD");
  }
  const failures = [];
  const evidence = {
    landing: "",
    initial: null,
    layoutPicker: null,
    paneOverlays: null,
    stream: null,
    dismiss: null,
    placeholder: null,
    inPlaceLayout: null,
    fullscreen: null,
    players: [],
    overflow: null,
    leaked: [],
    screenshots: [],
  };
  const browser = await chromium.launch({ headless: true });
  try {
    const context = await browser.newContext({
      ignoreHTTPSErrors: true,
      viewport: { width: 1280, height: 800 },
      hasTouch: true,
    });
    const page = await context.newPage();
    let navigations = 0;
    page.on("framenavigated", (frame) => {
      if (frame === page.mainFrame()) navigations += 1;
    });

    await page.goto(`${baseURL}/ui/login`, { waitUntil: "load", timeout: 30000 });
    await page.fill("#login-username", "admin");
    await page.fill("#login-password", password);
    await Promise.all([
      page.waitForURL(
        (url) =>
          url.pathname === "/ui/wizard" ||
          url.pathname === "/ui/live" ||
          url.pathname === "/ui/status",
        { timeout: 30000 },
      ),
      page.click("button[type='submit']"),
    ]);
    evidence.landing = new URL(page.url()).pathname;
    if (evidence.landing !== "/ui/live") {
      failures.push(`sign-in landed on ${evidence.landing}, want /ui/live`);
      await page.goto(`${baseURL}/ui/live`, { waitUntil: "load", timeout: 30000 });
    }

    // The fresh context has no layout cookie, so the wall resolves automatic.
    // Two cameras make the four-pane layout.
    await page.waitForFunction(
      () =>
        document.querySelector("[data-live-grid]")?.getAttribute("data-layout") === "4" &&
        document.querySelectorAll('[data-live-pane][data-live-visible="true"]').length === 4,
      null,
      { timeout: 30000 },
    );
    await waitForPlaying(page, 2);
    const initial = await page.evaluate(() => {
      const wall = document.querySelector("[data-live-grid]");
      const visible = Array.from(
        document.querySelectorAll('[data-live-pane][data-live-visible="true"]'),
      );
      return {
        layout: wall?.getAttribute("data-layout"),
        stored: wall?.getAttribute("data-live-layout-value"),
        visiblePanes: visible.length,
        occupied: visible.filter(
          (pane) => pane.getAttribute("data-live-occupied") === "true",
        ).length,
        placeholders: visible.filter(
          (pane) => pane.getAttribute("data-live-occupied") === "false",
        ).length,
        players: document.querySelectorAll("[data-live-player]").length,
        playing: document.querySelectorAll(
          '[data-live-player][data-player-state="playing"]',
        ).length,
      };
    });
    evidence.initial = initial;
    if (
      initial.layout !== "4" ||
      initial.stored !== "auto" ||
      initial.visiblePanes !== 4 ||
      initial.occupied !== 2 ||
      initial.placeholders !== 2 ||
      initial.players !== 2 ||
      initial.playing !== 2
    ) {
      failures.push(`initial wall is not the automatic four-pane wall: ${JSON.stringify(initial)}`);
    }

    // The layout picker is a native radio group with one arrangement icon and
    // one accessible name per choice. The numeric buttons exist only for the
    // no-JavaScript path and are hidden once the wall is enhanced.
    await showWallOverlay(page);
    const picker = await page.evaluate(() => {
      const labels = Array.from(
        document.querySelectorAll(
          "fieldset[data-live-layout-radios] label.live-layout-radio",
        ),
      );
      const buttons = Array.from(
        document.querySelectorAll("[data-live-layout-buttons] button"),
      );
      return {
        values: labels.map((label) => label.querySelector("input")?.value || ""),
        icons: labels.filter((label) =>
          label.querySelector(".live-layout-icon svg"),
        ).length,
        names: labels.map(
          (label) => label.querySelector(".visually-hidden")?.textContent.trim() || "",
        ),
        buttonsHidden: Boolean(
          document.querySelector("[data-live-layout-buttons]")?.hidden,
        ),
        buttonsVisible: buttons.filter((button) => {
          const style = getComputedStyle(button);
          return (
            button.getClientRects().length > 0 &&
            style.display !== "none" &&
            style.visibility !== "hidden"
          );
        }).length,
        selected: document.querySelector("input[name='layout']:checked")?.value || "",
      };
    });
    evidence.layoutPicker = picker;
    if (JSON.stringify(picker.values) !== JSON.stringify(LAYOUT_VALUES)) {
      failures.push(`layout picker values are ${JSON.stringify(picker.values)}`);
    }
    if (picker.icons !== LAYOUT_VALUES.length || picker.names.some((name) => !name)) {
      failures.push(`layout picker icons or names are incomplete: ${JSON.stringify(picker)}`);
    }
    if (picker.buttonsVisible !== 0 || !picker.buttonsHidden) {
      failures.push("layout picker still shows the numeric no-JavaScript buttons");
    }
    if (picker.selected !== "auto") {
      failures.push(`layout picker selected ${picker.selected}, want automatic`);
    }

    // Every pane owns an overlay. An occupied pane carries the compact
    // current-stream word, the stream glyphs and the camera glyph; the wall
    // overlay carries none of them.
    const firstPane = await page.evaluate(() => {
      const pane = document.querySelector(
        '[data-live-pane][data-live-visible="true"][data-live-occupied="true"]',
      );
      const qualityGroup = pane?.querySelector("[data-live-quality-group]");
      const qualitySingle = pane?.querySelector("[data-live-quality-single]");
      const wall = document.querySelector("[data-live-overlay-panel]");
      const choices = Array.from(
        pane?.querySelectorAll("[data-live-quality-choice]") || [],
      );
      return {
        count: document.querySelectorAll("[data-live-pane]").length,
        overlays: document.querySelectorAll("[data-live-pane-overlay]").length,
        wallQuality: Boolean(
          wall?.querySelector(
            "[data-live-quality-block], [data-live-quality-choice], [data-live-quality-single]",
          ),
        ),
        wallCamera: Boolean(wall?.querySelector("[data-live-camera-select]")),
        oneStream: pane?.getAttribute("data-one-stream"),
        groupHidden: qualityGroup?.hidden ?? null,
        singleHidden: qualitySingle?.hidden ?? null,
        choices: choices.map((input) => ({
          value: input.value,
          checked: input.checked,
          disabled: input.disabled,
        })),
        choiceLabels: Array.from(
          pane?.querySelectorAll("label.live-quality-choice .visually-hidden") || [],
        ).map((label) => label.textContent.trim()),
        selected: choices.find((input) => input.checked)?.value || "",
        current:
          pane?.querySelector("[data-live-current-stream]")?.textContent.trim() || "",
        currentWord:
          pane?.querySelector("[data-live-current-stream-value]")?.textContent.trim() || "",
        currentSuffixHidden:
          pane?.querySelector("[data-live-current-suffix]")?.hidden ?? null,
        reason:
          pane?.querySelector("[data-live-one-stream]")?.textContent.trim() || "",
      };
    });
    evidence.stream = firstPane;
    if (firstPane.count !== 16 || firstPane.overlays !== 16) {
      failures.push(
        `pane overlays are ${firstPane.overlays} for ${firstPane.count} panes, want 16 and 16`,
      );
    }
    if (firstPane.wallQuality || firstPane.wallCamera) {
      failures.push("the wall overlay carries a pane quality or camera control");
    }
    if (!firstPane.current || !firstPane.currentWord) {
      failures.push("the occupied pane has no current-stream line");
    }
    if (firstPane.oneStream === "true") {
      if (
        !firstPane.groupHidden ||
        firstPane.singleHidden !== false ||
        firstPane.currentWord.toLowerCase() !== "one stream" ||
        firstPane.currentSuffixHidden !== true ||
        !firstPane.reason.toLowerCase().includes("second stream")
      ) {
        failures.push(`one-stream compact control is not honest: ${JSON.stringify(firstPane)}`);
      }
    } else if (
      firstPane.groupHidden ||
      firstPane.singleHidden !== true ||
      !["Main stream", "Sub stream", "Snapshots"].every((name) =>
        firstPane.choiceLabels.includes(name),
      ) ||
      !["Main", "Sub", "Still"].includes(firstPane.currentWord)
    ) {
      failures.push(`multi-stream compact control is incomplete: ${JSON.stringify(firstPane)}`);
    }

    // A pointer over one pane reveals that pane's overlay and only that pane's
    // overlay.
    const paneTwo = await page.locator('[data-live-pane="2"]').boundingBox();
    await page.mouse.move(paneTwo.x + paneTwo.width / 2, paneTwo.y + paneTwo.height / 2);
    await page.waitForFunction(
      () =>
        document
          .querySelector('[data-live-pane="2"] [data-live-pane-overlay]')
          ?.getAttribute("data-live-pane-overlay-state") === "shown",
      null,
      { timeout: 5000 },
    );
    const exclusive = await page.evaluate(() => ({
      shown: Array.from(document.querySelectorAll("[data-live-pane-overlay]"))
        .filter(
          (overlay) =>
            overlay.getAttribute("data-live-pane-overlay-state") === "shown",
        )
        .map((overlay) => overlay.closest("[data-live-pane]")?.getAttribute("data-live-pane")),
    }));
    evidence.paneOverlays = exclusive;
    if (
      exclusive.shown.length !== 1 ||
      exclusive.shown[0] !== "2"
    ) {
      failures.push(`pane overlays are not per pane: ${JSON.stringify(exclusive)}`);
    }

    // A click that starts on a shown video dismisses that pane's overlay and
    // the wall overlay, and playback continues in the same player.
    navigations = 0;
    const beforeDismiss = await page.evaluate(() => {
      const pane = document.querySelector('[data-live-pane="2"]');
      const player = pane?.querySelector("[data-live-player]");
      const video = player?.querySelector("video");
      window.__qemuDismiss = { player };
      return {
        url: window.location.href,
        paneShown:
          pane
            ?.querySelector("[data-live-pane-overlay]")
            ?.getAttribute("data-live-pane-overlay-state") === "shown",
        wallShown:
          document
            .querySelector("[data-live-grid]")
            ?.getAttribute("data-live-overlay") === "shown",
        state: player?.getAttribute("data-player-state") || "",
        active: player?.getAttribute("data-player-active") || "",
        currentTime: video instanceof HTMLVideoElement ? video.currentTime : 0,
      };
    });
    const dismissBox = await page.locator('[data-live-pane="2"] video').boundingBox();
    if (!dismissBox) throw new Error("pane 2 has no video box");
    await page.mouse.click(
      dismissBox.x + dismissBox.width / 2,
      dismissBox.y + dismissBox.height * 0.3,
    );
    await page.waitForFunction(
      () =>
        document
          .querySelector('[data-live-pane="2"] [data-live-pane-overlay]')
          ?.getAttribute("data-live-pane-overlay-state") === "hidden" &&
        document.querySelector("[data-live-grid]")?.getAttribute("data-live-overlay") ===
          "hidden",
      null,
      { timeout: 5000 },
    );
    await page.waitForTimeout(700);
    const afterDismiss = await page.evaluate(() => {
      const pane = document.querySelector('[data-live-pane="2"]');
      const player = pane?.querySelector("[data-live-player]");
      const video = player?.querySelector("video");
      return {
        url: window.location.href,
        paneHidden:
          pane
            ?.querySelector("[data-live-pane-overlay]")
            ?.getAttribute("data-live-pane-overlay-state") === "hidden",
        wallHidden:
          document
            .querySelector("[data-live-grid]")
            ?.getAttribute("data-live-overlay") === "hidden",
        samePlayer: player === window.__qemuDismiss.player,
        state: player?.getAttribute("data-player-state") || "",
        active: player?.getAttribute("data-player-active") || "",
        currentTime: video instanceof HTMLVideoElement ? video.currentTime : 0,
      };
    });
    evidence.dismiss = {
      ...beforeDismiss,
      ...afterDismiss,
      advanced: afterDismiss.currentTime > beforeDismiss.currentTime,
      urlUnchanged: afterDismiss.url === beforeDismiss.url,
      navigations,
    };
    if (!beforeDismiss.paneShown || !beforeDismiss.wallShown) {
      failures.push(`the pane overlay was not shown before the video click: ${JSON.stringify(evidence.dismiss)}`);
    }
    if (!afterDismiss.paneHidden || !afterDismiss.wallHidden) {
      failures.push(`the video click did not dismiss both overlays: ${JSON.stringify(evidence.dismiss)}`);
    }
    if (
      !afterDismiss.samePlayer ||
      afterDismiss.state !== "playing" ||
      afterDismiss.active !== "true" ||
      !evidence.dismiss.advanced ||
      afterDismiss.url !== beforeDismiss.url ||
      navigations !== 0
    ) {
      failures.push(`the video click did not leave playback running: ${JSON.stringify(evidence.dismiss)}`);
    }

    await page.screenshot({
      path: path.resolve(screenshotPath),
      fullPage: true,
    });
    evidence.screenshots.push(path.basename(screenshotPath));

    // A layout change acts in place. The pane that stays visible keeps the
    // same player node and keeps playing, and the page never navigates.
    await showWallOverlay(page);
    await page.evaluate(() => {
      window.__qemuBefore = {
        url: window.location.href,
        player: document.querySelector('[data-live-pane="1"] [data-live-player]'),
      };
    });
    navigations = 0;
    const before = await collectPlayers(page);
    await page.locator("#live-layout-16").check({ force: true });
    await page.waitForFunction(
      () =>
        document.querySelector("[data-live-grid]")?.getAttribute("data-layout") === "16" &&
        document.querySelectorAll('[data-live-pane][data-live-visible="true"]').length === 16,
      null,
      { timeout: 5000 },
    );
    await waitForPlaying(page, 2);
    await page.waitForTimeout(500);
    const inPlace = await page.evaluate(() => {
      const player = document.querySelector('[data-live-pane="1"] [data-live-player]');
      return {
        from: "4",
        to: document.querySelector("[data-live-grid]")?.getAttribute("data-layout"),
        selected: document.querySelector("input[name='layout']:checked")?.value || "",
        urlUnchanged: window.location.href === window.__qemuBefore.url,
        samePlayerNode: player === window.__qemuBefore.player,
        connected: Boolean(player?.isConnected),
        visiblePanes: document.querySelectorAll(
          '[data-live-pane][data-live-visible="true"]',
        ).length,
      };
    });
    inPlace.navigations = navigations;
    inPlace.playersBefore = before.length;
    inPlace.playersAfter = (await collectPlayers(page)).length;
    inPlace.playingAfter = await page.evaluate(
      () =>
        document.querySelectorAll(
          '[data-live-player][data-player-state="playing"]',
        ).length,
    );
    evidence.inPlaceLayout = inPlace;
    if (
      inPlace.to !== "16" ||
      inPlace.selected !== "16" ||
      !inPlace.urlUnchanged ||
      inPlace.navigations !== 0 ||
      !inPlace.samePlayerNode ||
      !inPlace.connected ||
      inPlace.playersBefore !== 2 ||
      inPlace.playersAfter !== 2 ||
      inPlace.playingAfter !== 2
    ) {
      failures.push(`layout did not change in place: ${JSON.stringify(inPlace)}`);
    }

    // At sixteen panes with two cameras, fourteen panes are placeholders. A
    // placeholder has no player and no visible form at rest.
    await hideWallOverlays(page);
    const placeholder = await page.evaluate(() => {
      const empty = Array.from(
        document.querySelectorAll(
          '[data-live-pane][data-live-visible="true"][data-live-occupied="false"]',
        ),
      );
      const controls = empty
        .flatMap((pane) =>
          Array.from(pane.querySelectorAll("select, button, input, a[href]")),
        )
        .filter((control) => {
          const style = getComputedStyle(control);
          return (
            control.getClientRects().length > 0 &&
            style.display !== "none" &&
            style.visibility !== "hidden"
          );
        });
      return {
        visibleEmpty: empty.length,
        placeholders: empty.filter((pane) =>
          pane.querySelector("[data-live-placeholder]"),
        ).length,
        text:
          empty[0]?.querySelector("[data-live-placeholder]")?.textContent.trim() || "",
        playersInEmpty: empty.reduce(
          (count, pane) => count + pane.querySelectorAll("[data-live-player]").length,
          0,
        ),
        visibleControls: controls.length,
      };
    });
    evidence.placeholder = placeholder;
    if (
      placeholder.visibleEmpty !== 14 ||
      placeholder.placeholders !== 14 ||
      !placeholder.text.includes("Choose camera") ||
      placeholder.playersInEmpty !== 0 ||
      placeholder.visibleControls !== 0
    ) {
      failures.push(`placeholders are not empty slots: ${JSON.stringify(placeholder)}`);
    }
    await page.screenshot({
      path: path.resolve(screenshotPath.replace(/\.png$/, "-placeholders.png")),
      fullPage: false,
    });
    evidence.screenshots.push(
      path.basename(screenshotPath.replace(/\.png$/, "-placeholders.png")),
    );

    // Full screen is entered directly on the wall, has no exit button, and
    // leaves by Escape and by a downward touch swipe of at least 120 pixels.
    await showWallOverlay(page);
    await page.locator("[data-live-fullscreen]").click();
    await page.waitForFunction(() => Boolean(document.fullscreenElement), null, {
      timeout: 5000,
    });
    const entered = await page.evaluate(() => {
      const hint = document.querySelector("[data-live-fullscreen-hint]");
      return {
        onWall: document.fullscreenElement?.getAttribute("data-live-grid") === "true",
        exitButtons: document.querySelectorAll("[data-live-exit]").length,
        hint: hint && !hint.hidden ? hint.textContent : "",
      };
    });
    if (!entered.onWall) failures.push("full screen did not enter on the wall");
    if (entered.exitButtons !== 0) failures.push("full screen still renders an exit button");
    if (!/Escape/.test(entered.hint)) failures.push("the full-screen hint does not name Escape");
    if (!/swipe down/i.test(entered.hint)) {
      failures.push("the full-screen hint does not name the swipe gesture");
    }
    if (!/120 pixels/.test(entered.hint)) {
      failures.push("the full-screen hint does not name the 120-pixel threshold");
    }
    await page.evaluate(() => {
      document
        .querySelector('[data-live-pane="1"] [data-live-camera-select]')
        ?.focus();
    });
    await page.keyboard.press("Escape");
    await page.waitForFunction(() => !document.fullscreenElement, null, {
      timeout: 5000,
    });
    const escaped = await page.evaluate(
      () => !document.fullscreenElement,
    );

    await showWallOverlay(page);
    await page.locator("[data-live-fullscreen]").click();
    await page.waitForFunction(() => Boolean(document.fullscreenElement), null, {
      timeout: 5000,
    });
    await page.evaluate(() => {
      const wall = document.querySelector("[data-live-grid]");
      const box = wall.getBoundingClientRect();
      const x = box.left + box.width / 2;
      wall.dispatchEvent(
        new PointerEvent("pointerdown", {
          bubbles: true,
          pointerType: "touch",
          clientX: x,
          clientY: box.top + 80,
        }),
      );
      wall.dispatchEvent(
        new PointerEvent("pointerup", {
          bubbles: true,
          pointerType: "touch",
          clientX: x,
          clientY: box.top + 80 + 140,
        }),
      );
    });
    await page.waitForFunction(() => !document.fullscreenElement, null, {
      timeout: 5000,
    });
    const swiped = await page.evaluate(() => !document.fullscreenElement);
    evidence.fullscreen = {
      ...entered,
      escaped,
      swiped,
    };
    if (!escaped) failures.push("Escape did not exit full screen");
    if (!swiped) failures.push("a 140-pixel swipe down did not exit full screen");

    evidence.players = await collectPlayers(page);
    evidence.overflow = await page.evaluate(() => ({
      scrollWidth: document.documentElement.scrollWidth,
      scrollHeight: document.documentElement.scrollHeight,
      bodyScrollWidth: document.body.scrollWidth,
      bodyScrollHeight: document.body.scrollHeight,
      viewportWidth: window.innerWidth,
      viewportHeight: window.innerHeight,
    }));
    const body = await page.evaluate(() => document.body.innerHTML);
    for (const forbidden of ["rtsp://", "camera_1_main", "camera_2_sub", "127.0.0.1:1984"]) {
      if (body.includes(forbidden)) evidence.leaked.push(forbidden);
    }
    const overflow = evidence.overflow;
    if (
      overflow.scrollWidth > overflow.viewportWidth + 1 ||
      overflow.scrollHeight > overflow.viewportHeight + 1 ||
      overflow.bodyScrollWidth > overflow.viewportWidth + 1 ||
      overflow.bodyScrollHeight > overflow.viewportHeight + 1
    ) {
      failures.push(`the page overflows: ${JSON.stringify(overflow)}`);
    }
    if (evidence.leaked.length) {
      failures.push(`the live page leaked ${evidence.leaked.join(", ")}`);
    }
    if (
      evidence.players.length !== 2 ||
      evidence.players.some(
        (player) =>
          player.state !== "playing" ||
          player.videoWidth < 1920 ||
          player.videoHeight < 1080,
      )
    ) {
      failures.push(`the wall is not playing both cameras: ${JSON.stringify(evidence.players)}`);
    }
  } catch (error) {
    failures.push(error.stack || error.message);
  } finally {
    await browser.close();
  }
  evidence.failures = failures;
  console.log(JSON.stringify(evidence));
  if (failures.length) process.exitCode = 1;
}

run().catch((error) => {
  console.error(error.stack || error.message);
  process.exitCode = 1;
});
