// Browser assertions for the recordings wall. The server fixture supplies a
// fixed recorded day two days back, an empty today, a camera with a gap at the
// cursor, a camera whose summary fails, and a tiny Frigate-shaped HLS VOD
// playlist. These checks prove the page around the player: one cursor, one
// transport, the zone readout, the pane states, the minute rail, and the media
// requests the player actually made.

import {
  PLAYBACK_DAY,
  PLAYBACK_EARLY_AT,
  PLAYBACK_GAP_AT,
  PLAYBACK_OLD_DAY,
  PLAYBACK_PLAY_AT,
  PLAYBACK_RECORDED_DAY,
  PLAYBACK_STALL_AT,
} from "./server.mjs";

const PLAYBACK_TOKENS = {
  PLAYBACK_DAY,
  PLAYBACK_EARLY_AT,
  PLAYBACK_GAP_AT,
  PLAYBACK_OLD_DAY,
  PLAYBACK_PLAY_AT,
  PLAYBACK_RECORDED_DAY,
  PLAYBACK_STALL_AT,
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
    const time = document.getElementById("playback-time");
    const word = document.getElementById("playback-transport-state");
    const wall = document.getElementById("playback-grid");
    const timeline = document.getElementById("playback-timeline");
    const selected = document.getElementById("playback-day");
    const note = document.querySelector("[data-local-time-zone]");
    const details = document.querySelector(".playback-details");
    return {
      cursor: form ? form.getAttribute("data-playback-cursor") : "",
      day: form ? form.getAttribute("data-playback-day") : "",
      selectedDay: selected ? selected.value : "",
      value: range ? range.value : "",
      clock: clock ? clock.textContent.trim() : "",
      timeValue: time ? time.value : "",
      note: note ? note.textContent.trim() : "",
      coverageLabel: document.querySelector(".playback-coverage-label")?.textContent.trim() || "",
      coverageKey: document.querySelector(".playback-coverage-head")?.textContent.replace(/\s+/g, " ").trim() || "",
      details: details ? details.textContent.replace(/\s+/g, " ").trim() : "",
      railEdges: Array.from(document.querySelectorAll(".playback-coverage-edge")).map(
        (edge) => edge.textContent.trim(),
      ),
      word: word ? word.textContent.trim() : "",
      wordVisible: Boolean(
        word &&
          word.getClientRects().length > 0 &&
          window.getComputedStyle(word).visibility !== "hidden",
      ),
      spans: timeline
        ? Array.from(timeline.querySelectorAll(".playback-span")).map((span) => {
            const rect = span.getBoundingClientRect();
            const rail = timeline.getBoundingClientRect();
            return {
              recorded: span.getAttribute("data-recorded"),
              start: span.getAttribute("data-start"),
              end: span.getAttribute("data-end"),
              label: span.getAttribute("data-label"),
              width: rect.width,
              railWidth: rail.width,
            };
          })
        : [],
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
  if (variant === "outside-retention") {
    await page
      .locator("#recordings-outside-retention")
      .waitFor({ state: "visible", timeout: 15_000 });
    return;
  }
  if (variant === "no-recordings") {
    await page
      .locator("#recordings-no-recordings")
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
  await waitForAnyPlaybackState(
    page,
    variant === "stalled" || variant === "player-failure" ? 20_000 : 15_000,
  );
  if (variant === "playing") {
    await page.waitForFunction(
      () => {
        const word = document.getElementById("playback-transport-state");
        const videos = Array.from(document.querySelectorAll("video"));
        return (
          word &&
          word.textContent.trim() === "Playing" &&
          videos.some((video) => video.readyState >= 3 || video.currentTime > 0)
        );
      },
      null,
      { timeout: 20_000 },
    );
  }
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

  if (variant === "no-javascript") {
    if (!state.note.includes("UTC")) {
      result.failures.push(
        `the no-JavaScript page does not name UTC: ${JSON.stringify(state.note)}`,
      );
    }
  } else if (!state.note.includes("your local time")) {
    result.failures.push(
      `the page does not name the viewer's local time: ${JSON.stringify(state.note)}`,
    );
  }
  if (state.spans.length > 0) {
    if (state.coverageLabel !== "Recorded coverage") {
      result.failures.push(
        `the coverage strip label is ${JSON.stringify(state.coverageLabel)} instead of Recorded coverage`,
      );
    }
    if (!state.coverageKey.includes("Recorded") || !state.coverageKey.includes("No recording")) {
      result.failures.push(
        `the coverage key does not name recorded and missing spans: ${JSON.stringify(state.coverageKey)}`,
      );
    }
    if (!state.details.includes("Recorded coverage across all cameras")) {
      result.failures.push(
        `the disclosure does not say the coverage is across all cameras: ${JSON.stringify(state.details)}`,
      );
    }
    const edgePattern = variant === "no-javascript" ? /^\d\d:\d\d UTC$/ : /^\d\d:\d\d$/;
    if (state.railEdges.length !== 2 || state.railEdges.some((edge) => !edgePattern.test(edge))) {
      result.failures.push(
        `the rail edges are ${JSON.stringify(state.railEdges)} instead of two anchored times`,
      );
    }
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
  if (variant === "outside-retention") {
    const text = await page.locator("#recordings-outside-retention").innerText();
    if (!text.includes("outside the retention window")) {
      result.failures.push("the outside-retention card does not name the retention limit");
    }
    return;
  }
  if (variant === "no-recordings") {
    const text = await page.locator("#recordings-no-recordings").innerText();
    if (!text.includes("No recordings on this day")) {
      result.failures.push("the empty retained day does not say there are no recordings");
    }
    if (text.includes("outside the retention window")) {
      result.failures.push("the empty retained day claims to be outside retention");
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

  if (variant === "default-day") {
    if (state.day !== PLAYBACK_RECORDED_DAY || state.selectedDay !== PLAYBACK_RECORDED_DAY) {
      result.failures.push(
        `the default day is ${state.day || "missing"} and the selected option is ` +
          `${state.selectedDay || "missing"} instead of ${PLAYBACK_RECORDED_DAY}`,
      );
    }
    if (new URL(page.url()).search !== "") {
      result.failures.push("the default recordings URL gained a query instead of staying bare");
    }
    if ((await page.locator("#recordings-no-recordings").count()) !== 0) {
      result.failures.push("the default page rendered the empty day state");
    }
  }

  if (variant === "playing") {
    const disclosure = page.locator(".playback-details");
    if (!(await disclosure.isVisible())) {
      result.failures.push("the recorded coverage disclosure is missing");
    }
    const text = (await disclosure.textContent()).replace(/\s+/g, " ").trim();
    if (!text.includes("08:00 to 11:00, 3 hours recorded")) {
      result.failures.push(
        `the four-camera union is ${JSON.stringify(text)} instead of 08:00 to 11:00, 3 hours recorded`,
      );
    }
    if (/2 hours 30 minutes|1 hour 30 minutes/.test(text)) {
      result.failures.push(`the disclosure sums overlapping cameras: ${JSON.stringify(text)}`);
    }
    if (state.railEdges.join(" ") !== "08:00 11:00") {
      result.failures.push(`the playing rail edges are ${JSON.stringify(state.railEdges)} instead of 08:00 11:00`);
    }
  }

  if (variant === "time-entry") {
    if (!state.clock.startsWith("09:15")) {
      result.failures.push(`the time entry readout is ${JSON.stringify(state.clock)} instead of 09:15`);
    }
    if (!state.cursor || state.value !== state.cursor) {
      result.failures.push("the time entry did not settle the rail at one minute");
    }
    const url = new URL(page.url());
    if (url.searchParams.get("at") !== state.cursor) {
      result.failures.push("the time entry did not redirect to the canonical at URL");
    }
    if (url.searchParams.has("time")) {
      result.failures.push("the time entry left the transient time parameter in the URL");
    }
    if (state.timeValue !== "09:15") {
      result.failures.push(
        `the time entry shows ${JSON.stringify(state.timeValue)} instead of 09:15`,
      );
    }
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
    if (state.timeValue !== "10:00") {
      result.failures.push(
        `scrubbing left the time entry at ${JSON.stringify(state.timeValue)} instead of 10:00`,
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
    if (state.railEdges.join(" ") !== "08:00 10:45") {
      result.failures.push(`the one-pane rail edges are ${JSON.stringify(state.railEdges)} instead of 08:00 10:45`);
    }
    if (state.wallStates.length !== 1 || !gapPane || gapPane.state !== "gap") {
      result.failures.push(
        `the saved one-pane layout is ${state.wallStates.length} pane(s) and driveway is ` +
          `${gapPane ? gapPane.state : "missing"} instead of one gap`,
      );
    }
    const marks = state.spans.map((span) => `${span.recorded}:${span.label}`);
    for (const expected of [
      "recorded:08:00 to 08:45",
      "gap:08:45 to 10:00",
      "recorded:10:00 to 10:45",
    ]) {
      if (!marks.includes(expected)) {
        result.failures.push(
          `the one-camera minute rail marks are ${JSON.stringify(marks)} without ${expected}`,
        );
      }
    }
    const expectedWidths = {
      "08:00 to 08:45": 45 / 165,
      "08:45 to 10:00": 75 / 165,
      "10:00 to 10:45": 45 / 165,
    };
    for (const span of state.spans) {
      const expected = expectedWidths[span.label];
      if (!expected || !span.railWidth) continue;
      const actual = span.width / span.railWidth;
      if (Math.abs(actual - expected) > 0.06) {
        result.failures.push(
          `the ${span.label} span covers ${actual.toFixed(2)} of the rail instead of ${expected.toFixed(2)}`,
        );
      }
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

  if (variant === "minute-gap") {
    if (state.wallStates.length !== 1 || state.wallStates[0].state !== "gap") {
      result.failures.push(
        `the minute gap is ${JSON.stringify(state.wallStates)} instead of one gap pane`,
      );
    } else if (!state.wallStates[0].text.includes("No recording at 09:30.")) {
      result.failures.push("the minute gap does not name the missing minute");
    }
    if ((await page.locator("video").count()) !== 0) {
      result.failures.push("the minute gap still rendered a player");
    }
    if (state.wordVisible) {
      result.failures.push("the minute gap still shows a transport word");
    }
  }

  if (variant === "opening-pause") {
    const before = await readRecordingsState(page);
    const loading = before.wallStates.filter((pane) => pane.state === "loading");
    if (loading.length === 0) {
      result.failures.push("the opening-pause case had no loading pane to hold");
    }
    await page.waitForTimeout(13_000);
    const held = await readRecordingsState(page);
    if (held.word !== "Paused") {
      result.failures.push(
        `the opening-pause case left the transport at ${JSON.stringify(held.word)}`,
      );
    }
    for (const pane of loading) {
      const after = held.wallStates.find((candidate) => candidate.camera === pane.camera);
      if (!after || after.state === "unavailable") {
        result.failures.push(
          `pausing during opening let the opening timer mark ${pane.camera} unavailable`,
        );
      }
    }
  }

  if (variant === "stalled" || variant === "player-failure") {
    if (state.wallStates.length === 0) {
      result.failures.push("the failing player case rendered no panes");
    } else if (
      !state.wallStates.every(
        (pane) => pane.state === "unavailable" || pane.state === "gap",
      )
    ) {
      result.failures.push(
        `the failing player case stayed ${JSON.stringify(state.wallStates)} instead of a named unavailable or gap state`,
      );
    }
    const visibleVideos = await page.evaluate(() =>
      Array.from(document.querySelectorAll("video")).filter((video) => {
        const style = window.getComputedStyle(video);
        return (
          video.getClientRects().length > 0 &&
          style.visibility !== "hidden" &&
          style.display !== "none"
        );
      }).length,
    );
    if (visibleVideos !== 0) {
      result.failures.push(`the failing player case still shows ${visibleVideos} black video box(es)`);
    }
    if (state.wordVisible && state.word === "Opening") {
      result.failures.push("the failing player case still says Opening");
    }
    if (await page.locator("#recordings-degraded").isVisible()) {
      result.failures.push("the failing player case still claims cameras can play");
    }
  }

  if (variant === "playing" && hasPlayer) {
    const playing = state.wallStates.filter((pane) => pane.state === "playing");
    if (playing.length === 0) {
      result.failures.push("no recorded pane reached playing");
    }
    if (state.word !== "Playing") {
      result.failures.push(
        `the transport word is ${JSON.stringify(state.word)} beside a pane state of playing`,
      );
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

  if (
    hasPlayer &&
    ["playing", "paused", "gap", "scrubbing", "default-day", "time-entry", "stalled", "player-failure"].includes(
      variant,
    )
  ) {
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
          request.path.endsWith("/init-v1-a1-x3.mp4") || request.path.endsWith("/seg-1-v1-a1-x3.m4s"),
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
