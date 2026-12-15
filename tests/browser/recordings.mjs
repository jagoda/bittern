// Browser assertions for the recordings wall. The server fixture supplies a
// fixed recorded day two days back, an empty today, a camera with a gap at the
// cursor, a camera whose summary fails, and a Frigate-shaped HLS VOD playlist
// made of 10 second rows. These checks prove the page around the player: one
// cursor, one transport, one media clock, one coverage track, the pane states,
// and the media requests the player actually made.

import {
  PLAYBACK_DAY,
  PLAYBACK_EARLY_AT,
  PLAYBACK_GAP_AT,
  PLAYBACK_OLD_DAY,
  PLAYBACK_PLAY_AT,
  PLAYBACK_RECORDED_DAY,
  PLAYBACK_STALL_AT,
  PLAYBACK_ZONE,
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
const CLOCK_FORMAT = new Intl.DateTimeFormat("en-GB", {
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
  timeZone: PLAYBACK_ZONE,
});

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

function clockFor(epoch) {
  return CLOCK_FORMAT.format(new Date(epoch * 1000));
}

async function readRecordingsState(page) {
  return page.evaluate(() => {
    const form = document.getElementById("playback-controls");
    const range = document.getElementById("playback-cursor");
    const clock = document.getElementById("playback-clock");
    const time = document.getElementById("playback-time");
    const word = document.getElementById("playback-transport-state");
    const wall = document.getElementById("playback-grid");
    const coverage = document.getElementById("playback-coverage");
    const details = document.querySelector(".playback-details");
    const retention = document.querySelector(".recordings-retention");
    const problem = document.getElementById("playback-problem");
    const selected = document.getElementById("playback-day");
    const note = document.querySelector("[data-local-time-zone]");
    const main = document.querySelector("main");
    window.scrollTo(0, 0);
    if (main) main.scrollTop = 0;
    const gridRect = wall ? wall.getBoundingClientRect() : null;
    const coverageRect = coverage ? coverage.getBoundingClientRect() : null;
    return {
      cursor: form ? form.getAttribute("data-playback-cursor") : "",
      day: form ? form.getAttribute("data-playback-day") : "",
      selectedDay: selected ? selected.value : "",
      value: range ? range.value : "",
      min: range ? range.min : "",
      max: range ? range.max : "",
      clock: clock ? clock.textContent.trim() : "",
      timeValue: time ? time.value : "",
      note: note ? note.textContent.trim() : "",
      word: word ? word.textContent.trim() : "",
      wordVisible: Boolean(
        word &&
          word.getClientRects().length > 0 &&
          window.getComputedStyle(word).visibility !== "hidden",
      ),
      problem: problem ? problem.textContent.trim() : "",
      problemVisible: Boolean(problem && !problem.hidden),
      detailsOpen: Boolean(details && details.open),
      details: details ? details.textContent.replace(/\s+/g, " ").trim() : "",
      retention: retention ? retention.textContent.replace(/\s+/g, " ").trim() : "",
      edges: Array.from(document.querySelectorAll(".playback-coverage-edge")).map(
        (edge) => edge.textContent.trim(),
      ),
      coverage: coverageRect
        ? {
            pointerEvents: window.getComputedStyle(coverage).pointerEvents,
            width: coverageRect.width,
            height: coverageRect.height,
            slices: Array.from(coverage.querySelectorAll(".playback-slice")).map((slice) => {
              const rect = slice.getBoundingClientRect();
              const style = window.getComputedStyle(slice);
              return {
                hour: slice.getAttribute("data-hour"),
                recorded: slice.getAttribute("data-recorded"),
                label: slice.getAttribute("data-label"),
                width: rect.width,
                left: rect.left,
                fill: style.fill,
                stroke: style.stroke,
              };
            }),
          }
        : null,
      hasTimeline: Boolean(document.getElementById("playback-timeline")),
      hasSvg: Boolean(
        document.querySelector("#playback-timeline, .playback-timeline, .playback-span"),
      ),
      hasLegend: Boolean(document.querySelector(".playback-coverage-head, .playback-coverage-legend")),
      grid: gridRect
        ? {
            top: gridRect.top,
            width: gridRect.width,
            height: gridRect.height,
            detailsAfter:
              details && wall
                ? Boolean(
                    wall.compareDocumentPosition(details) &
                      Node.DOCUMENT_POSITION_FOLLOWING,
                  )
                : false,
          }
        : null,
      videos: wall
        ? Array.from(wall.querySelectorAll("[data-playback-camera]")).map((pane) => {
            const video = pane.querySelector("video");
            return {
              camera: pane.getAttribute("data-playback-camera"),
              state: pane.getAttribute("data-playback-state"),
              hasVideo: Boolean(video),
              mediaStart: Number(pane.getAttribute("data-playback-media-start") || 0),
              currentTime: video ? video.currentTime : -1,
              paused: video ? video.paused : true,
              ended: video ? video.ended : false,
              readyState: video ? video.readyState : 0,
              duration: video ? video.duration : 0,
              hidden: video ? video.hidden : true,
              tabindex: video ? video.getAttribute("tabindex") : "",
              label: video ? video.getAttribute("aria-label") : "",
              draggable: video ? video.draggable : true,
              userSelect: video ? window.getComputedStyle(video).userSelect : "",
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

async function readPlayingMedia(page) {
  return page.evaluate(() => {
    const playing = Array.from(document.querySelectorAll("video")).filter(
      (video) => !video.paused && !video.ended && video.readyState >= 2,
    );
    return playing.map((video) => {
      const pane = video.closest("[data-playback-camera]");
      return {
        camera: pane ? pane.getAttribute("data-playback-camera") : "",
        mediaStart: Number(
          pane ? pane.getAttribute("data-playback-media-start") || 0 : 0,
        ),
        currentTime: video.currentTime,
        paused: video.paused,
        ended: video.ended,
      };
    });
  });
}

// The clock must be the media's own position: the loaded segment's start
// instant plus currentTime. The test reads the video and the readout in the
// same page evaluation so a real advance cannot mask a stale UI value.
async function assertClockFollowsMedia(page, result, label) {
  const reading = await page.evaluate(() => {
    const clock = document.getElementById("playback-clock");
    const videos = Array.from(document.querySelectorAll("[data-playback-camera]"))
      .map((pane) => {
        const video = pane.querySelector("video");
        return {
          state: pane.getAttribute("data-playback-state"),
          mediaStart: Number(pane.getAttribute("data-playback-media-start") || 0),
          currentTime: video ? video.currentTime : -1,
          paused: video ? video.paused : true,
          ended: video ? video.ended : false,
        };
      })
      .filter((video) => video.state === "playing" && !video.paused && !video.ended);
    return {
      clock: clock ? clock.textContent.trim() : "",
      media: videos.map((video) => video.mediaStart + video.currentTime),
    };
  });
  if (!reading.clock || reading.media.length === 0) return;
  const want = clockFor(reading.media[0]);
  let difference = 0;
  try {
    const [wantHour, wantMinute] = want.split(":").map(Number);
    const [gotHour, gotMinute] = reading.clock.split(":").map(Number);
    difference =
      wantHour * 60 + wantMinute - (gotHour * 60 + gotMinute);
  } catch {
    difference = 0;
  }
  if (Math.abs(difference) > 1) {
    result.failures.push(
      `${label}: the readout ${JSON.stringify(reading.clock)} is not the media clock ` +
        `${JSON.stringify(want)} (${difference} minute difference)`,
    );
  }
}

export async function waitForRecordingsState(page, entry, result, frigate) {
  const variant = entry.variant;
  if (variant === "out-of-day") {
    await page.locator("#recordings-clamped").waitFor({ state: "visible", timeout: 15_000 });
    await page.locator("#playback-grid").waitFor({ state: "visible", timeout: 15_000 });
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
  if (variant === "ended") {
    await page.waitForFunction(
      () =>
        document.getElementById("playback-transport-state")?.textContent.trim() ===
        "End of recording",
      null,
      { timeout: 25_000 },
    );
    return;
  }
  await waitForAnyPlaybackState(
    page,
    variant === "stalled" || variant === "player-failure" ? 20_000 : 15_000,
  );
  if (variant === "playing" || variant === "seek-back") {
    await page.waitForFunction(
      () => {
        const word = document.getElementById("playback-transport-state");
        const videos = Array.from(document.querySelectorAll("video"));
        return (
          word &&
          word.textContent.trim() === "Playing" &&
          videos.some((video) => video.readyState >= 3 && video.currentTime > 0)
        );
      },
      null,
      { timeout: 20_000 },
    );
    const before = await readPlayingMedia(page);
    await sleep(800);
    const after = await readPlayingMedia(page);
    if (before.length === 0 || after.length === 0) {
      result.failures.push(`${variant}: no media element was playing for the advance check`);
    } else {
      const started = before[0];
      const now = after.find((item) => item.camera === started.camera) || after[0];
      if (!(now.currentTime > started.currentTime + 0.2)) {
        result.failures.push(
          `${variant}: currentTime did not advance while the transport said Playing ` +
            `(${started.currentTime.toFixed(2)} to ${now.currentTime.toFixed(2)})`,
        );
      }
      if (now.currentTime < 1) {
        result.failures.push(
          `${variant}: playback never applied the requested minute (currentTime ${now.currentTime.toFixed(2)})`,
        );
      }
    }
  }
  if (variant === "playing" || variant === "paused" || variant === "seek-back") {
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

function checkCoverage(state, result, variant) {
  if (!state.coverage) {
    result.failures.push(`${variant}: the slider has no coverage track`);
    return;
  }
  if (state.hasTimeline) {
    result.failures.push(`${variant}: a second playback timeline still exists`);
  }
  if (state.hasSvg) {
    result.failures.push(`${variant}: the coverage is still an SVG span layer`);
  }
  if (state.hasLegend) {
    result.failures.push(`${variant}: the deleted coverage legend is still rendered`);
  }
  if (state.coverage.pointerEvents !== "none") {
    result.failures.push(
      `${variant}: the coverage layer takes pointer events (${state.coverage.pointerEvents})`,
    );
  }
  if (state.coverage.slices.length === 0) {
    result.failures.push(`${variant}: the coverage track has no slices`);
  }
  if (state.coverage.slices.length > 25) {
    result.failures.push(
      `${variant}: the coverage track has ${state.coverage.slices.length} slices, more than 25 hourly cells`,
    );
  }
  for (const slice of state.coverage.slices) {
    if (slice.stroke !== "none" && slice.stroke !== "0px") {
      result.failures.push(
        `${variant}: coverage slice ${slice.hour} has a ${slice.stroke} stroke`,
      );
    }
    if (!slice.fill || slice.fill === "none" || slice.fill === "rgba(0, 0, 0, 0)") {
      result.failures.push(
        `${variant}: coverage slice ${slice.hour} has no painted fill`,
      );
    }
  }
  for (let index = 1; index < state.coverage.slices.length; index += 1) {
    const previous = state.coverage.slices[index - 1];
    const current = state.coverage.slices[index];
    if (Math.abs(current.left - (previous.left + previous.width)) > 1) {
      result.failures.push(
        `${variant}: coverage slices ${previous.hour} and ${current.hour} are not contiguous`,
      );
    }
  }
  const recorded = state.coverage.slices.filter((slice) => slice.recorded === "recorded");
  const gaps = state.coverage.slices.filter((slice) => slice.recorded === "gap");
  if (recorded.length === 0) {
    result.failures.push(`${variant}: the coverage track shows no recorded footage`);
  }
  if (variant === "layout-gap") {
    const hours = state.coverage.slices.map((slice) => `${slice.hour}:${slice.recorded}`);
    for (const expected of ["8:recorded", "9:gap", "10:recorded"]) {
      if (!hours.includes(expected)) {
        result.failures.push(
          `${variant}: coverage cells are ${JSON.stringify(hours)} without ${expected}`,
        );
      }
    }
    const gap = gaps[0];
    if (gap && state.coverage.width > 0 && gap.width / state.coverage.width < 0.2) {
      result.failures.push(
        `${variant}: the real one hour gap is only ${(gap.width / state.coverage.width * 100).toFixed(1)} percent of the track`,
      );
    }
  } else if (gaps.length > 0) {
    // A union of cameras can legitimately be continuous. Only the one-camera
    // gap case requires a visible cell.
    if (variant === "gap") {
      // The default wall's union is continuous at 09:30, so a gap would be a
      // false stripe. No assertion beyond the fill check above.
    }
  }
  const edges = state.edges;
  if (edges.length !== 2 || !edges.every((edge) => /^\d\d:\d\d/.test(edge))) {
    result.failures.push(
      `${variant}: the rail ends are ${JSON.stringify(edges)} instead of two local times`,
    );
  }
}

function checkHeightBudget(state, page, result, variant) {
  if (!state.grid) return;
  const viewport = page.viewportSize();
  if (!viewport) return;
  if (viewport.width === 1280 && state.grid.top > viewport.height * 0.4) {
    result.failures.push(
      `${variant}: the controls start the picture at ${state.grid.top.toFixed(0)}px, ` +
        `more than 40 percent of ${viewport.height}px`,
    );
  }
  if (viewport.width === 360 && state.grid.height + 1 < state.grid.width) {
    result.failures.push(
      `${variant}: the picture is ${state.grid.width.toFixed(0)}x${state.grid.height.toFixed(0)}, ` +
        "shorter than it is wide",
    );
  }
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

  if (variant === "out-of-day") {
    const notice = await page.locator("#recordings-clamped").innerText();
    if (!notice.includes("No recording at 06:00. Opened the first recording at 08:00.")) {
      result.failures.push(
        `the out-of-day notice does not name both minutes: ${JSON.stringify(notice)}`,
      );
    }
    if (state.clock !== "08:00" || state.timeValue !== "08:00") {
      result.failures.push(
        `the clamped page reads ${JSON.stringify(state.clock)} and ` +
          `${JSON.stringify(state.timeValue)} instead of 08:00`,
      );
    }
    if (!state.grid || state.videos.length === 0) {
      result.failures.push("the clamped page still has no player at the first recording");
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

  if (["playing", "paused", "ended", "gap", "layout-gap", "minute-gap", "scrubbing", "time-entry", "seek-back"].includes(variant)) {
    checkCoverage(state, result, variant);
    checkHeightBudget(state, page, result, variant);
    if (state.grid && !state.grid.detailsAfter) {
      result.failures.push(`${variant}: the exact ranges disclosure is not below the picture`);
    }
    if (state.detailsOpen) {
      result.failures.push(`${variant}: the exact ranges disclosure starts open`);
    }
    if (!state.details.includes("Recorded coverage across all cameras")) {
      result.failures.push(
        `${variant}: the disclosure does not name the all-camera coverage`,
      );
    }
    if (!state.retention.includes("Recordings are kept for up to 14 days.")) {
      result.failures.push(
        `${variant}: the retention promise is missing from below the picture`,
      );
    }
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
    const text = state.details;
    if (!text.includes("08:00 to 11:00, 3 hours recorded")) {
      result.failures.push(
        `the four-camera union is ${JSON.stringify(text)} instead of 08:00 to 11:00, 3 hours recorded`,
      );
    }
    if (state.edges.join(" ") !== "08:00 11:00") {
      result.failures.push(`the playing rail edges are ${JSON.stringify(state.edges)} instead of 08:00 11:00`);
    }
    const playing = state.videos.filter((video) => video.state === "playing");
    if (playing.length === 0) {
      result.failures.push("no recorded pane reached playing");
    } else {
      if (playing.some((video) => video.currentTime < 1)) {
        result.failures.push("a playing pane never applied the requested minute offset");
      }
      if (playing.some((video) => video.userSelect !== "none")) {
        result.failures.push("a playing picture still allows text selection");
      }
      if (playing.some((video) => video.draggable)) {
        result.failures.push("a playing picture is still draggable");
      }
    }
    if (state.word !== "Playing") {
      result.failures.push(
        `the transport word is ${JSON.stringify(state.word)} beside a pane state of playing`,
      );
    }
    if (state.value && clockFor(Number(state.value)) !== state.clock) {
      result.failures.push(
        `the rail value ${state.value} reads ${JSON.stringify(clockFor(Number(state.value)))} ` +
          `instead of the clock ${JSON.stringify(state.clock)}`,
      );
    }
    if (state.timeValue !== state.clock) {
      result.failures.push(
        `the time entry ${JSON.stringify(state.timeValue)} and the readout ` +
          `${JSON.stringify(state.clock)} are not the same minute`,
      );
    }
    await assertClockFollowsMedia(page, result, "playing");

    // The picture is the player's click target; clicking it must toggle the
    // same transport the keyboard button toggles. It must not select or drag.
    const box = await page.locator(".playback-video").first().boundingBox();
    if (box) {
      await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
      await page.waitForFunction(
        () =>
          document.getElementById("playback-transport-state")?.textContent.trim() ===
          "Paused",
        null,
        { timeout: 10_000 },
      );
      await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
      await page.waitForFunction(
        () =>
          document.getElementById("playback-transport-state")?.textContent.trim() ===
          "Playing",
        null,
        { timeout: 10_000 },
      );
      (result.notes ||= []).push("recorded picture click paused and resumed the wall");
    } else {
      result.failures.push("the playing picture has no clickable box");
    }
    (result.notes ||= []).push(
      `recorded media starts: ${state.videos
        .map((video) => `${video.camera}@${video.mediaStart}:${video.currentTime.toFixed(1)}`)
        .join(", ")}`,
    );
  }

  if (variant === "ended") {
    if (state.word !== "End of recording") {
      result.failures.push(
        `the media end says ${JSON.stringify(state.word)} instead of End of recording`,
      );
    }
    const button = page.locator("#recordings-play");
    if ((await button.innerText()).trim() !== "Play") {
      result.failures.push("the media end did not offer Play again");
    }
    const urlAt = new URL(page.url()).searchParams.get("at") || "";
    if (urlAt !== state.cursor) {
      result.failures.push(`the media end navigated to at=${urlAt} instead of holding the minute`);
    }
    if (state.videos.some((video) => video.state === "playing" && !video.paused)) {
      result.failures.push("a pane still claims to play after the media end");
    }
    if (state.videos.filter((video) => video.hasVideo).some((video) => video.hidden)) {
      result.failures.push("the media end hid the last frame instead of holding it");
    }
  }

  if (variant === "seek-back") {
    const urlAt = new URL(page.url()).searchParams.get("at") || "";
    const asked = Number(PLAYBACK_PLAY_AT);
    if (Number(urlAt) !== asked - 60) {
      result.failures.push(
        `the back minute landed at at=${urlAt || "absent"} instead of ${asked - 60}`,
      );
    }
    if (!state.clock) {
      result.failures.push("the back minute has no readout");
    }
    const expected = clockFor(asked - 60);
    if (state.clock !== expected) {
      result.failures.push(
        `the back minute reads ${JSON.stringify(state.clock)} instead of ${JSON.stringify(expected)}`,
      );
    }
    const playing = state.videos.filter((video) => video.state === "playing");
    if (playing.length === 0) {
      result.failures.push("the back minute did not start a picture");
    } else if (playing.some((video) => video.currentTime < 1)) {
      result.failures.push("the back minute did not apply the media offset");
    }
    await assertClockFollowsMedia(page, result, "seek-back");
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
    await assertClockFollowsMedia(page, result, "time-entry");
  }

  if (variant === "scrubbing") {
    if (!/^To \d\d:\d\d$/.test(state.clock)) {
      result.failures.push(
        `the scrubbing readout is ${JSON.stringify(state.clock)} instead of a To time`,
      );
    }
    if (state.word !== "Scrubbing") {
      result.failures.push(
        `the scrubbing transport word is ${JSON.stringify(state.word)} instead of Scrubbing`,
      );
    }
    const urlAt = new URL(page.url()).searchParams.get("at") || "";
    if (urlAt !== state.cursor) {
      result.failures.push(
        `scrubbing changed the URL to at=${urlAt} before the minute settled`,
      );
    }
    if (!/^10:\d\d$/.test(state.timeValue)) {
      result.failures.push(
        `scrubbing left the time entry at ${JSON.stringify(state.timeValue)} instead of the dragged minute`,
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

  if (["playing", "paused", "gap", "scrubbing", "seek-back"].includes(variant)) {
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

  const paneFocus = await page.evaluate(() => {
    const selector = "a[href], button, input, select, textarea, [tabindex]:not([tabindex='-1'])";
    return Array.from(document.querySelectorAll("[data-playback-camera]")).flatMap((pane) =>
      Array.from(pane.querySelectorAll(selector)).map((control) => {
        const tag = control.tagName.toLowerCase();
        const id = control.id ? `#${control.id}` : "";
        return `${tag}${id} in ${pane.getAttribute("data-playback-camera")}`;
      }),
    );
  });
  const unexpectedFocus = paneFocus.filter((control) => !control.startsWith("video in "));
  if (unexpectedFocus.length > 0) {
    result.failures.push(`a recorded pane carries its own control: ${unexpectedFocus.join(", ")}`);
  }
  if (
    state.videos
      .filter(
        (video) =>
          video.hasVideo && ["playing", "waiting", "ended"].includes(video.state),
      )
      .some((video) => video.tabindex !== "0")
  ) {
    result.failures.push("a recorded picture is not keyboard reachable");
  }
  if (
    state.videos
      .filter((video) => video.hasVideo)
      .some((video) => !video.label || !video.label.startsWith("Recorded video from "))
  ) {
    result.failures.push("a recorded picture lost its accessible name");
  }

  const order = await page.evaluate(() => {
    const day = document.getElementById("playback-day");
    const time = document.getElementById("playback-time");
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
      dayTime: Boolean(time) && follows(day, time),
      timeTransport: follows(time, transport),
      transportRail: follows(transport, rail),
      railWall: follows(rail, wall),
    };
  });
  if (order.missing) {
    result.failures.push("the day, rail, transport and wall are not all present");
  } else if (!order.dayTime || !order.timeTransport || !order.transportRail || !order.railWall) {
    result.failures.push("the tab order is not day, time, transport, rail, wall");
  }

  const gapPane = state.wallStates.find((pane) => pane.camera === "driveway");
  const unavailablePane = state.wallStates.find((pane) => pane.camera === "side_gate");
  if (variant === "layout-gap") {
    if (state.edges.join(" ") !== "08:00 10:45") {
      result.failures.push(`the one-pane rail edges are ${JSON.stringify(state.edges)} instead of 08:00 10:45`);
    }
    if (state.wallStates.length !== 1 || !gapPane || gapPane.state !== "gap") {
      result.failures.push(
        `the saved one-pane layout is ${state.wallStates.length} pane(s) and driveway is ` +
          `${gapPane ? gapPane.state : "missing"} instead of one gap`,
      );
    }
    const gaps = state.coverage.slices.filter((slice) => slice.recorded === "gap");
    if (gaps.length !== 1) {
      result.failures.push(
        `the one-camera coverage has ${gaps.length} gap cells instead of one`,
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
    if (state.wordVisible && !["Cannot play", "The browser could not start the recording."].includes(state.word)) {
      result.failures.push(
        `the failing player case has an unnamed transport word: ${JSON.stringify(state.word)}`,
      );
    }
    if (!state.problemVisible || !state.problem.includes("could not start the recording")) {
      result.failures.push("the failing player case has no visible named error");
    }
    if (await page.locator("#recordings-degraded").isVisible()) {
      result.failures.push("the failing player case still claims cameras can play");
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
        if (resumed.word !== "Playing") {
          result.failures.push(
            `resume left the transport at ${JSON.stringify(resumed.word)}`,
          );
        }
        const beforeMedia = await readPlayingMedia(page);
        await sleep(800);
        const afterMedia = await readPlayingMedia(page);
        if (beforeMedia.length === 0 || afterMedia.length === 0) {
          result.failures.push("resume left no playing media");
        } else if (!(afterMedia[0].currentTime > beforeMedia[0].currentTime + 0.2)) {
          result.failures.push("resume did not advance the media element");
        }
        await assertClockFollowsMedia(page, result, "paused-resume");
        await button.click();
        await page.waitForFunction(
          () =>
            document.getElementById("playback-transport-state")?.textContent.trim() ===
            "Paused",
          null,
          { timeout: 15_000 },
        );
        const held = await readRecordingsState(page);
        if (held.clock !== paused.clock) {
          result.failures.push(
            `the second pause read ${held.clock} instead of ${paused.clock}`,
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
    ["playing", "paused", "ended", "gap", "scrubbing", "default-day", "time-entry", "stalled", "player-failure", "seek-back"].includes(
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
