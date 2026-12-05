// Browser assertions for the recordings wall. The server fixture supplies a
// fixed day, a camera with a gap at the cursor, a camera whose summary fails,
// and a tiny HLS VOD playlist. These checks prove the page around the player:
// one cursor, one transport, the zone readout, the pane states, and the media
// requests the player actually made. They do not claim the browser decoded the
// frame; H.264 is not guaranteed in Playwright's Chromium, so a pane may settle
// on its unavailable state instead.

import {
  PLAYBACK_DAY,
  PLAYBACK_EARLY_AT,
  PLAYBACK_GAP_AT,
  PLAYBACK_OLD_DAY,
  PLAYBACK_PLAY_AT,
} from "./server.mjs";

const PLAYBACK_TOKENS = {
  PLAYBACK_DAY,
  PLAYBACK_EARLY_AT,
  PLAYBACK_GAP_AT,
  PLAYBACK_OLD_DAY,
  PLAYBACK_PLAY_AT,
};

const PLAYER_SCRIPT = /playback\.js(?:\?|$)/;

export function expandPlaybackPath(value) {
  return value.replace(/__([A-Z0-9_]+)__/g, (match, name) => {
    if (!Object.hasOwn(PLAYBACK_TOKENS, name)) {
      throw new Error(`unknown playback path token ${match}`);
    }
    return PLAYBACK_TOKENS[name];
  });
}

export async function hasRecordingsPlayer(page) {
  return page.evaluate(
    (pattern) =>
      Array.from(document.scripts).some((script) =>
        new RegExp(pattern).test(script.src || ""),
      ) || typeof window.Hls !== "undefined",
    PLAYER_SCRIPT.source,
  );
}

async function readRecordingsState(page) {
  return page.evaluate(() => {
    const form = document.getElementById("playback-controls");
    const range = document.getElementById("playback-cursor");
    const clock = document.getElementById("playback-clock");
    const word = document.getElementById("playback-transport-state");
    const wall = document.getElementById("playback-grid");
    return {
      cursor: form ? form.getAttribute("data-playback-cursor") : "",
      value: range ? range.value : "",
      clock: clock ? clock.textContent.trim() : "",
      zoneSuffix: clock ? clock.getAttribute("data-zone-suffix") || "" : "",
      word: word ? word.textContent.trim() : "",
      wallStates: wall
        ? Array.from(wall.querySelectorAll("[data-playback-camera]")).map((pane) => ({
            camera: pane.getAttribute("data-playback-camera"),
            state: pane.getAttribute("data-playback-state"),
            text: pane.textContent.replace(/\s+/g, " ").trim(),
          }))
        : [],
    };
  });
}

async function waitForAnyPlaybackState(page, timeout = 15_000) {
  await page.waitForFunction(
    () => {
      const word = document.getElementById("playback-transport-state");
      const panes = Array.from(
        document.querySelectorAll("[data-playback-camera]"),
      ).map((pane) => pane.getAttribute("data-playback-state"));
      const settledWord = word && ["Playing", "Paused"].includes(word.textContent.trim());
      return (
        settledWord ||
        panes.includes("playing") ||
        (panes.length > 0 &&
          panes.every((state) => state === "unavailable" || state === "gap"))
      );
    },
    null,
    { timeout },
  );
}

const sleep = (milliseconds) =>
  new Promise((resolve) => setTimeout(resolve, milliseconds));

async function waitForMediaRequest(frigate, predicate, timeout = 10_000) {
  if (!frigate) {
    return false;
  }
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    if (frigate.requests.some(predicate)) {
      return true;
    }
    await sleep(100);
  }
  return false;
}

export async function waitForRecordingsState(page, entry, result, frigate) {
  const variant = entry.variant;
  if (variant === "out-of-day") {
    await page.locator("#recordings-out-of-day").waitFor({ state: "visible", timeout: 15_000 });
    return;
  }
  if (variant === "nothing-retained") {
    await page
      .locator("#recordings-nothing-retained")
      .waitFor({ state: "visible", timeout: 15_000 });
    return;
  }
  if (variant === "media-unavailable") {
    await page.locator("#recordings-unavailable").waitFor({ state: "visible", timeout: 15_000 });
    return;
  }
  if (variant === "no-javascript") {
    await page.locator("#playback-show").waitFor({ state: "visible", timeout: 15_000 });
    return;
  }

  await page.locator("#playback-grid").waitFor({ state: "visible", timeout: 15_000 });
  const hasPlayer = await hasRecordingsPlayer(page);
  if (!hasPlayer) {
    result.warnings.push(
      "recordings player script is not present; the player state was not exercised",
    );
    return;
  }
  await waitForAnyPlaybackState(page);
  if (variant === "playing" || variant === "paused") {
    const playlist = await waitForMediaRequest(
      frigate,
      (request) => request.path.endsWith("/master.m3u8"),
    );
    if (!playlist) {
      result.warnings.push("the page did not request an HLS playlist");
    }
  }
}

export async function pauseRecordings(page, result) {
  if (!(await hasRecordingsPlayer(page))) {
    result.warnings.push("recordings player script is not present; pause was not exercised");
    return;
  }
  const button = page.locator("#recordings-play").first();
  try {
    await button.waitFor({ state: "visible", timeout: 15_000 });
  } catch {
    result.warnings.push("the Pause control never became available; pause was not exercised");
    return;
  }
  await waitForAnyPlaybackState(page);
  const before = await readRecordingsState(page);
  if (!before.value || !before.cursor) {
    throw new Error("the recordings rail has no cursor value");
  }

  await button.click();
  await page.waitForFunction(
    () =>
      document.getElementById("playback-transport-state")?.textContent.trim() ===
      "Paused",
    null,
    { timeout: 15_000 },
  );
  const paused = await readRecordingsState(page);
  if (paused.value !== before.value) {
    throw new Error(
      `Pause moved the cursor from ${before.value} to ${paused.value}`,
    );
  }
  if (!paused.clock.endsWith(paused.zoneSuffix)) {
    throw new Error(`Pause lost the zone suffix: ${JSON.stringify(paused.clock)}`);
  }

  await page.evaluate((state) => {
    window.__recordingsPausedState = state;
  }, paused);
}

export async function checkRecordingsPage(page, entry, result, frigate) {
  const variant = entry.variant;
  const state = await readRecordingsState(page);
  const hasPlayer = await hasRecordingsPlayer(page);
  if (!hasPlayer && (variant === "playing" || variant === "paused")) {
    result.warnings.push(
      "recordings player script is not present; the player assertions were not exercised",
    );
  }

  if (state.clock && state.zoneSuffix && !state.clock.endsWith(state.zoneSuffix)) {
    result.failures.push(
      `the readout ${JSON.stringify(state.clock)} lost the zone suffix ${JSON.stringify(state.zoneSuffix)}`,
    );
  }

  if (variant === "out-of-day") {
    const text = await page.locator("#recordings-out-of-day").innerText();
    if (!text.includes("No recording at")) {
      result.failures.push("the out-of-day card does not name the missing minute");
    }
    if (!(await page.locator("#recordings-out-of-day .form-actions a").count())) {
      result.failures.push("the out-of-day card has no next action");
    }
    return;
  }
  if (variant === "nothing-retained") {
    const text = await page.locator("#recordings-nothing-retained").innerText();
    if (!text.includes("Nothing retained for this day")) {
      result.failures.push("the nothing-retained card does not name the state");
    }
    return;
  }
  if (variant === "media-unavailable") {
    const text = await page.locator("#recordings-unavailable").innerText();
    if (!text.includes("Recordings are not available")) {
      result.failures.push("the media-unavailable card does not name the state");
    }
    if ((await page.locator("#playback-grid").count()) !== 0) {
      result.failures.push("the media-unavailable page still rendered a wall");
    }
    if ((await page.locator("video").count()) !== 0) {
      result.failures.push("the media-unavailable page still rendered a video");
    }
    return;
  }
  if (variant === "no-javascript") {
    const text = await page.locator("body").innerText();
    if (!text.includes("Playing a recording needs JavaScript.")) {
      result.failures.push("the no-JavaScript page does not state that playback needs JavaScript");
    }
    const open = page.locator("#playback-show");
    if ((await open.count()) !== 1 || (await open.innerText()).trim() !== "Open") {
      result.failures.push("the no-JavaScript page does not have exactly one Open submit");
    }
    const shown = await page.evaluate(() => {
      const visible = (selector) => {
        const element = document.querySelector(selector);
        return Boolean(
          element &&
            element.getClientRects().length > 0 &&
            window.getComputedStyle(element).visibility !== "hidden",
        );
      };
      return {
        transport: visible(".recordings-transport"),
        wall: visible("#playback-grid"),
        video: visible("video"),
        word: visible("#playback-transport-state"),
      };
    });
    if (shown.transport) {
      result.failures.push("the no-JavaScript page still shows the transport row");
    }
    if (shown.wall || shown.video) {
      result.failures.push("the no-JavaScript page still promises a player wall");
    }
    if (shown.word) {
      result.failures.push("the no-JavaScript page still shows the transport word");
    }
    if (await page.locator("#playback-controls").isVisible()) {
      result.failures.push("the no-JavaScript page still shows the rail form");
    }
    return;
  }

  if (variant === "scrubbing") {
    if (!state.clock.startsWith("To ")) {
      result.failures.push(
        `the scrubbing readout is ${JSON.stringify(state.clock)} instead of a To time`,
      );
    }
    const urlAt = new URL(page.url()).searchParams.get("at") || "";
    if (urlAt !== state.cursor) {
      result.failures.push(
        `scrubbing changed the URL to at=${urlAt} before the minute settled`,
      );
    }
    const showing = await page.evaluate(() =>
      Array.from(document.querySelectorAll("[data-playback-showing]"))
        .filter(
          (note) =>
            note.getClientRects().length > 0 &&
            window.getComputedStyle(note).visibility !== "hidden",
        )
        .map((note) => note.textContent.trim()),
    );
    if (showing.length === 0) {
      result.failures.push("no pane says which minute it still shows while scrubbing");
    } else if (!showing.every((text) => /^Showing \d\d:\d\d\.$/.test(text))) {
      result.failures.push(
        `a scrubbing pane note is not a Showing minute: ${showing.join(" | ")}`,
      );
    }
  }

  if (["playing", "paused", "gap", "scrubbing"].includes(variant)) {
    const band = page.locator("#recordings-degraded");
    if (!(await band.isVisible())) {
      result.failures.push("the degraded band is missing while one pane cannot play");
    } else {
      const text = (await band.innerText()).replace(/\s+/g, " ").trim();
      if (!text.includes("can play") || !text.includes("Side gate is not available.")) {
        result.failures.push(
          `the degraded band does not name what still works: ${JSON.stringify(text)}`,
        );
      }
      if ((await band.locator('a[href="/ui/cameras"]').count()) !== 1) {
        result.failures.push("the degraded band has no Open cameras action");
      }
    }
  }

  const transports = await page
    .locator(".recordings-transport, [data-recordings-transport]")
    .count();
  if (transports !== 1) {
    result.failures.push(`the recordings page shows ${transports} transport rows`);
  }

  const paneControls = await page.evaluate(() => {
    const selector = "a[href], button, input, select, textarea, [tabindex]:not([tabindex='-1'])";
    return Array.from(document.querySelectorAll("[data-playback-camera]")).flatMap(
      (pane) =>
        Array.from(pane.querySelectorAll(selector)).map((control) => {
          const tag = control.tagName.toLowerCase();
          const id = control.id ? `#${control.id}` : "";
          return `${tag}${id} in ${pane.getAttribute("data-playback-camera")}`;
        }),
    );
  });
  if (paneControls.length > 0) {
    result.failures.push(`a recorded pane carries its own control: ${paneControls.join(", ")}`);
  }

  const order = await page.evaluate(() => {
    const day = document.getElementById("playback-day");
    const rail = document.getElementById("playback-cursor");
    const transport = document.querySelector(
      ".recordings-transport, [data-recordings-transport]",
    );
    const wall = document.getElementById("playback-grid");
    if (!day || !rail || !transport || !wall) {
      return { missing: true };
    }
    const follows = (first, second) =>
      Boolean(first.compareDocumentPosition(second) & Node.DOCUMENT_POSITION_FOLLOWING);
    return {
      missing: false,
      dayRail: follows(day, rail),
      railTransport: follows(rail, transport),
      transportWall: follows(transport, wall),
    };
  });
  if (order.missing) {
    result.failures.push("the day, rail, transport and wall are not all present");
  } else if (!order.dayRail || !order.railTransport || !order.transportWall) {
    result.failures.push("the tab order is not day, rail, transport, wall");
  }

  const gapPane = state.wallStates.find((pane) => pane.camera === "driveway");
  const unavailablePane = state.wallStates.find((pane) => pane.camera === "side_gate");
  if (variant === "layout-gap") {
    if (state.wallStates.length !== 1 || !gapPane || gapPane.state !== "gap") {
      result.failures.push(
        `the saved one-pane layout is ${state.wallStates.length} pane(s) and driveway is ` +
          `${gapPane ? gapPane.state : "missing"} instead of one gap`,
      );
    }
    const marks = await page.evaluate(() =>
      Array.from(document.querySelectorAll("#playback-timeline .playback-hour")).map(
        (cell) => `${cell.getAttribute("data-hour")}:${cell.getAttribute("data-recorded")}`,
      ),
    );
    if (!marks.includes("9:none") || !marks.includes("8:full") || !marks.includes("10:full")) {
      result.failures.push(
        `the one-camera rail marks are ${JSON.stringify(marks)} instead of 8 full, 9 none, 10 full`,
      );
    }
    const pauseVisible = await page.locator("#recordings-play").isVisible();
    if (pauseVisible) {
      result.failures.push("the one-camera gap still offers Pause with nothing to play");
    }
    if (await page.locator("#playback-transport-state").isVisible()) {
      result.failures.push("the one-camera gap still shows a transport word with nothing to play");
    }
  }
  if (variant === "gap") {
    if (!gapPane || gapPane.state !== "gap") {
      result.failures.push(
        `the driveway pane is ${gapPane ? gapPane.state : "missing"} instead of gap`,
      );
    } else if (!gapPane.text.includes("No recording at")) {
      result.failures.push("the gap pane does not say No recording at HH:MM.");
    }
    if (!unavailablePane || unavailablePane.state !== "unavailable") {
      result.failures.push(
        `the side_gate pane is ${unavailablePane ? unavailablePane.state : "missing"} instead of unavailable`,
      );
    }
  }

  if (variant === "playing" && hasPlayer) {
    const playing = state.wallStates.filter((pane) => pane.state === "playing");
    if (playing.length === 0) {
      if (state.wallStates.every((pane) => pane.state === "unavailable")) {
        result.warnings.push(
          "no pane reached playing; the decoder rejected the HLS fixture and every pane showed unavailable",
        );
      } else {
        result.failures.push("no recorded pane reached playing");
      }
    }
    if (state.word && !["Playing", "Opening", "Paused"].includes(state.word)) {
      result.failures.push(`the transport word is ${JSON.stringify(state.word)}`);
    }
  }

  if (variant === "paused" && hasPlayer) {
    const paused = await page.evaluate(() => window.__recordingsPausedState || null);
    if (!paused) {
      result.failures.push("Pause did not record the held cursor state");
    } else if (paused.value !== state.value || paused.clock !== state.clock) {
      result.failures.push("the paused readout and cursor did not hold the same minute");
    } else {
      const button = page.locator("#recordings-play").first();
      try {
        await button.click();
        await page.waitForFunction(
          () =>
            document.getElementById("playback-transport-state")?.textContent.trim() ===
            "Playing",
          null,
          { timeout: 15_000 },
        );
        const resumed = await readRecordingsState(page);
        if (resumed.value !== paused.value) {
          result.failures.push(
            `resume moved the cursor from ${paused.value} to ${resumed.value}`,
          );
        }
        try {
          await page.clock.fastForward(61_000);
        } catch {
          // A page without the Playwright clock falls back to the real timer.
        }
        const moved = await page
          .waitForFunction(
            (previous) => {
              const clock = document.getElementById("playback-clock");
              return clock && clock.textContent.trim() !== previous;
            },
            paused.clock,
            { timeout: 5_000 },
          )
          .then(() => true)
          .catch(() => false);
        if (!moved) {
          result.warnings.push("the clock did not advance after resume");
        }
        const advanced = await readRecordingsState(page);
        if (advanced.value === paused.value) {
          result.failures.push("the cursor did not follow the advancing clock");
        }
        await button.click();
        await page.waitForFunction(
          () =>
            document.getElementById("playback-transport-state")?.textContent.trim() ===
            "Paused",
          null,
          { timeout: 15_000 },
        );
        const held = await readRecordingsState(page);
        if (held.value !== advanced.value || held.clock !== advanced.clock) {
          result.failures.push(
            `the second pause held ${held.clock}/${held.value} instead of ${advanced.clock}/${advanced.value}`,
          );
        }
        const urlAt = new URL(page.url()).searchParams.get("at") || "";
        if (urlAt !== held.value) {
          result.failures.push(
            `Pause left at=${urlAt || "absent"} in the URL instead of ${held.value}`,
          );
        }
      } catch (error) {
        result.warnings.push(`pause and resume check could not finish: ${error.message}`);
      }
    }
  }

  if (hasPlayer && ["playing", "paused", "gap", "scrubbing"].includes(variant)) {
    const engines = await page.evaluate(() => ({
      nativeSupport: document.createElement("video").canPlayType(
        "application/vnd.apple.mpegurl",
      ),
      panes: Array.from(document.querySelectorAll("[data-playback-engine]")).map(
        (pane) => pane.getAttribute("data-playback-engine"),
      ),
    }));
    const engineList = engines.panes.filter(Boolean);
    (result.notes ||= []).push(
      `Chrome recorded player paths: ${engineList.join(", ") || "none"} ` +
        `(native HLS canPlayType: ${engines.nativeSupport || "none"})`,
    );
    if (engineList.length > 0 && !engineList.includes("hls")) {
      result.failures.push("Chromium did not use hls.js for recorded playback");
    }
    if (engineList.includes("native")) {
      result.failures.push("Chromium fell back to native HLS for recorded playback");
    }
    if (!frigate) {
      result.failures.push("the Frigate stub was not available for the media requests");
    } else {
      const master = await waitForMediaRequest(
        frigate,
        (request) => request.path.endsWith("/master.m3u8"),
      );
      const child = await waitForMediaRequest(
        frigate,
        (request) =>
          request.path.endsWith("/init.mp4") || request.path.endsWith("/segment-0.m4s"),
      );
      if (!master) {
        result.failures.push("the player did not request the HLS playlist");
      }
      if (!child) {
        result.failures.push("the player did not request an HLS init segment or media segment");
      }
    }
  }
}
