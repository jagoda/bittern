// Opt-in headless browser check for the Bittern UI (ADR 0025).
//
// Run it through `make ui-browser-check`, which provisions the daemon and the
// pinned Node package. The harness starts its own bitternd, signs in through
// the real auth flow, walks tests/browser/routes.json at every width, writes
// one full-page screenshot per route and width under build/ui-screenshots for
// visual review, plus a second image with every closed disclosure opened, and
// fails on page overflow, an unreachable control, an overlapped control, a
// visible image outside the viewport, or a control below its role's touch
// target measured in the viewport.

import { existsSync } from "node:fs";
import { mkdir, readFile, rm } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { checkLayout } from "./assertions.mjs";
import { LIVE_CHECK_COUNT, runLivePlayerChecks } from "./live.mjs";
import {
  checkRecordingsPage,
  expandPlaybackPath,
  pauseRecordings,
  runRecordingsTwoCameraCheck,
  waitForRecordingsState,
} from "./recordings.mjs";
import { ROUTING_CHECK_COUNT, runRoutingChecks } from "./routing.mjs";
import { KIOSK_CHECK_COUNT, runKioskChecks } from "./kiosk.mjs";
import {
  LIVE_APPLIANCE_YAML,
  PLAYBACK_ZONE,
  TWO_CAMERA_APPLIANCE_YAML,
  startBitternd,
} from "./server.mjs";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const ROOT = path.resolve(HERE, "../..");
const SCREENSHOT_DIR = path.join(ROOT, "build", "ui-screenshots");
const WIDTHS = [
  { name: "phone-narrow", width: 360, height: 800 },
  { name: "phone", width: 390, height: 844 },
  { name: "desktop", width: 1280, height: 800 },
  { name: "desktop-wide", width: 1920, height: 1080 },
];
const ACTION_TIMEOUT = 15_000;
const WAIT_STATES = new Set(["attached", "detached", "visible", "hidden"]);

// The manifest actions are deliberately a short list, not a test framework:
// each one performs one browser step before the screenshot is written.
const ACTIONS = {
  // A stored per-device layout is a cookie the owner cannot see. The manifest
  // sets it and reloads so a screenshot can show a saved layout without
  // driving the preset form first.
  cookie: async (page, action) => {
    if (typeof action.name !== "string" || typeof action.value !== "string") {
      throw new Error("cookie action needs a name and a value");
    }
    const url = new URL(page.url());
    await page.context().addCookies([
      {
        name: action.name,
        value: action.value,
        domain: url.hostname,
        path: action.path || "/",
        httpOnly: true,
        secure: false,
        sameSite: "Strict",
      },
    ]);
    await page.reload({ waitUntil: "load" });
  },
  click: async (page, action) => {
    await page.locator(action.selector).first().click();
  },
  fill: async (page, action) => {
    if (typeof action.value !== "string") {
      throw new Error("fill action needs a string value");
    }
    await page.locator(action.selector).first().fill(action.value);
  },
  select: async (page, action) => {
    if (typeof action.value !== "string") {
      throw new Error("select action needs a string value");
    }
    await page.locator(action.selector).first().selectOption(action.value);
  },
  // A pane's camera chooser is live's glyph select: once the script runs, the
  // change itself is the server round trip, so this action waits for its load.
  choose: async (page, action) => {
    if (typeof action.value !== "string") {
      throw new Error("choose action needs a string value");
    }
    const loaded = page.waitForEvent("load", { timeout: ACTION_TIMEOUT });
    await page.locator(action.selector).first().selectOption(action.value);
    await loaded;
  },
  // Submit a form whose answer is a 303 and a page load. The load listener is
  // armed first, so a round trip that returns to the same URL (a layout or
  // camera change at the same minute) is still waited for.
  submit: async (page, action) => {
    const loaded = page.waitForEvent("load", { timeout: ACTION_TIMEOUT });
    await page.locator(action.selector).first().click();
    await loaded;
  },
  pause: async (page, action, result) => {
    await page.locator(action.selector).first();
    await pauseRecordings(page, result);
  },
  // Follow one of the page's own minute links and wait for the new minute.
  // The next page is a new playlist, so this is the real seek path.
  seek: async (page, action) => {
    const before = new URL(page.url()).searchParams.get("at") || "";
    await Promise.all([
      page.waitForURL(
        (url) => (url.searchParams.get("at") || "") !== before,
        { timeout: ACTION_TIMEOUT },
      ),
      page.locator(action.selector).first().click(),
    ]);
  },
  "pause-opening": async (page, action) => {
    await page.locator(action.selector).first().click();
    await page.waitForFunction(
      () =>
        document.getElementById("playback-transport-state")?.textContent.trim() ===
        "Paused",
      null,
      { timeout: ACTION_TIMEOUT },
    );
  },
  // Move the cursor without settling it: the page keeps the last picture and
  // the readout says where the drag is going, which is the scrubbing state.
  scrub: async (page, action) => {
    const offset = Number(action.offset);
    if (!Number.isFinite(offset)) {
      throw new Error("scrub action needs a numeric offset in seconds");
    }
    await page.locator(action.selector).first().evaluate((element, delta) => {
      element.value = String(Number(element.value) + delta);
      element.dispatchEvent(new Event("input", { bubbles: true }));
    }, offset);
  },
  wait: async (page, action) => {
    const state = action.state ?? "visible";
    if (!WAIT_STATES.has(state)) {
      throw new Error(
        `unknown wait state ${JSON.stringify(state)}; ` +
          `supported states are ${[...WAIT_STATES].join(", ")}`,
      );
    }
    await page
      .locator(action.selector)
      .first()
      .waitFor({ state, timeout: ACTION_TIMEOUT });
    if (action.decoded) {
      await page.waitForFunction(
        (selector) => {
          const element = document.querySelector(selector);
          return (
            element instanceof HTMLImageElement &&
            element.complete &&
            element.naturalWidth > 0
          );
        },
        action.selector,
        { timeout: ACTION_TIMEOUT },
      );
    }
  },
};

async function readJSON(file) {
  return JSON.parse(await readFile(file, "utf8"));
}

function slugFor(entry) {
  return entry.variant ? `${entry.route}-${entry.variant}` : entry.route;
}

async function waitForPage(page) {
  await page.evaluate(() => document.fonts.ready.then(() => true));
}

async function runActions(page, entry, result) {
  const actions = entry.actions ?? [];
  if (!Array.isArray(actions)) {
    throw new Error(`entry ${slugFor(entry)} actions must be a list`);
  }
  for (const [index, action] of actions.entries()) {
    const name = action && typeof action === "object" ? action.action : undefined;
    const run = Object.hasOwn(ACTIONS, name) ? ACTIONS[name] : undefined;
    if (!run) {
      throw new Error(
        `entry ${slugFor(entry)} action ${index + 1} names unknown action ` +
          `${JSON.stringify(name)}; supported actions are ${Object.keys(ACTIONS).join(", ")}`,
      );
    }
    if (!action || typeof action.selector !== "string" || action.selector.trim() === "") {
      throw new Error(
        `entry ${slugFor(entry)} action ${index + 1} (${name}) needs a selector`,
      );
    }
    try {
      await run(page, action, result);
    } catch (error) {
      throw new Error(
        `entry ${slugFor(entry)} action ${index + 1} (${name} ${action.selector}) ` +
          `failed: ${error.message}`,
      );
    }
  }
}

// Open every closed <details> after the default state has been measured, so a
// reviewer can see the expanded content too. This is a review artifact only:
// any failure here becomes a warning and never fails the check.
async function captureExpandedDisclosures({ page, screenshot, result }) {
  const expandedScreenshot = screenshot.replace(/\.png$/, "-expanded.png");
  try {
    const report = await page.evaluate(() => {
      const closed = Array.from(document.querySelectorAll("details:not([open])"));
      const warnings = [];
      let opened = 0;
      for (const details of closed) {
        try {
          if (!details.isConnected) {
            throw new Error("element disappeared before it could be opened");
          }
          details.open = true;
          if (!details.open) {
            throw new Error("element did not open");
          }
          if (!details.isConnected) {
            throw new Error("element disappeared while it was being opened");
          }
          opened += 1;
        } catch (error) {
          const label = details.id ? `details#${details.id}` : "details";
          warnings.push(`could not open ${label}: ${error.message}`);
        }
      }
      return { opened, warnings };
    });
    result.warnings.push(...report.warnings);
    if (report.opened === 0) {
      return;
    }
    // The default-state assertions may have scrolled the page or its main
    // container; return both to the top so the expanded image shows the same
    // heading and time-zone note as the default one.
    await page.evaluate(() => {
      window.scrollTo(0, 0);
      document.documentElement.scrollTop = 0;
      document.body.scrollTop = 0;
      const main = document.querySelector("main");
      if (main) main.scrollTop = 0;
    });
    await page.screenshot({ path: expandedScreenshot, fullPage: true });
    result.expanded = true;
  } catch (error) {
    result.warnings.push(
      `could not capture the expanded disclosure state: ${error.message}`,
    );
  }
}

async function runLiveRefreshCheck({ page, width, result }) {
  const reconnectScreenshot = path.join(
    SCREENSHOT_DIR,
    `status-live-reconnect-${width.width}x${width.height}.png`,
  );

  const readState = () =>
    page.evaluate(() => {
      const details = document.getElementById("status-technical-details");
      const table = document.getElementById("status-config-problems-scroll");
      const card = document.getElementById("update-card-live");
      return {
        open: Boolean(details && details.open),
        focus: document.activeElement ? document.activeElement.id : "",
        left: table ? table.scrollLeft : 0,
        top: table ? table.scrollTop : 0,
        marker: table ? table.dataset.liveMarker : "",
        card: card ? card.textContent.trim() : "",
      };
    });

  const initial = await page.evaluate(() => {
    const details = document.getElementById("status-technical-details");
    const summary = document.getElementById("status-technical-summary");
    const table = document.getElementById("status-config-problems-scroll");
    if (!details || !summary) {
      throw new Error("the status technical details disclosure is missing");
    }
    details.open = true;
    summary.focus();
    if (table) {
      table.dataset.liveMarker = "kept";
      table.scrollLeft = Math.min(24, table.scrollWidth - table.clientWidth);
      table.scrollTop = Math.min(12, table.scrollHeight - table.clientHeight);
    }
    window.__bitternLivePolls = 0;
    document.body.addEventListener("htmx:afterRequest", (event) => {
      const element = event.detail.elt;
      if (
        element &&
        element.id === "update-card-live" &&
        event.detail.successful
      ) {
        window.__bitternLivePolls += 1;
      }
    });
    const card = document.getElementById("update-card-live");
    return {
      open: details.open,
      focus: document.activeElement ? document.activeElement.id : "",
      left: table ? table.scrollLeft : 0,
      top: table ? table.scrollTop : 0,
      marker: table ? table.dataset.liveMarker : "",
      card: card ? card.textContent.trim() : "",
    };
  });

  if (!initial.open || initial.focus !== "status-technical-summary") {
    throw new Error("the disclosure did not open or keep focus before the poll");
  }

  await page.waitForFunction(() => window.__bitternLivePolls >= 2, null, {
    timeout: 15_000,
  });
  const afterPolls = await readState();
  if (!afterPolls.open) {
    throw new Error("the disclosure closed after two live polls");
  }
  if (afterPolls.focus !== "status-technical-summary") {
    throw new Error(`focus moved to ${afterPolls.focus || "nothing"} after two live polls`);
  }
  if (afterPolls.left !== initial.left || afterPolls.top !== initial.top) {
    throw new Error("the table scroll position changed after two live polls");
  }
  if (afterPolls.marker !== "kept") {
    throw new Error("the table wrapper was replaced by the live poll");
  }

  const abortFragment = (route) => route.abort("failed");
  await page.route("**/ui/status/updates/fragment*", abortFragment);
  await page.locator("#update-card-reconnect").waitFor({
    state: "visible",
    timeout: 10_000,
  });
  const duringOutage = await readState();
  if (!duringOutage.open) {
    throw new Error("the disclosure closed while the live poll was offline");
  }
  if (duringOutage.focus !== "status-technical-summary") {
    throw new Error("focus was lost while the live poll was offline");
  }
  if (
    duringOutage.left !== initial.left ||
    duringOutage.top !== initial.top ||
    duringOutage.marker !== "kept"
  ) {
    throw new Error("the table state changed while the live poll was offline");
  }
  if (duringOutage.card !== afterPolls.card) {
    throw new Error("the live card content was clobbered while the poll was offline");
  }
  await page.screenshot({ path: reconnectScreenshot, fullPage: true });
  result.liveScreenshot = true;

  await page.unroute("**/ui/status/updates/fragment*", abortFragment);
  const pollsBeforeRecovery = await page.evaluate(() => window.__bitternLivePolls);
  await page.waitForFunction(
    (count) => window.__bitternLivePolls > count,
    pollsBeforeRecovery,
    { timeout: 15_000 },
  );
  await page.locator("#update-card-reconnect").waitFor({
    state: "hidden",
    timeout: 5_000,
  });
  const recovered = await readState();
  if (!recovered.open || recovered.focus !== "status-technical-summary") {
    throw new Error("the disclosure or focus was lost after the poll recovered");
  }
  if (
    recovered.left !== initial.left ||
    recovered.top !== initial.top ||
    recovered.marker !== "kept"
  ) {
    throw new Error("the table state changed after the poll recovered");
  }
}

async function checkInPlaceCard(page, label, result) {
  const state = await page.evaluate(() => {
    const card = document.getElementById("update-card");
    const outside = document.getElementById("status-summary-heading");
    const nested = card
      ? card.querySelectorAll(
          "body, head, main, #status-panel, .status-grid, .page-shell, h1, .lede",
        )
      : [];
    return {
      cards: document.querySelectorAll("#update-card").length,
      nestedPage: nested.length,
      outsideMarker: outside ? outside.dataset.inPlaceMarker : "",
      actions: Boolean(card && card.querySelector("#update-card-actions")),
    };
  });
  if (state.cards !== 1) {
    result.failures.push(`${label} left ${state.cards} update cards`);
  }
  if (state.nestedPage !== 0) {
    result.failures.push(`${label} put page-level structure inside the update card`);
  }
  if (state.outsideMarker !== "keep") {
    result.failures.push(`${label} replaced the marker outside the update card`);
  }
  if (!state.actions) {
    result.failures.push(`${label} lost the update card actions region`);
  }
}

async function runUpdateInstallCheck({ page, width, baseURL, results }) {
  const label = `${width.name} status install in place`;
  const result = {
    index: 1000,
    label,
    slug: "status-update-install",
    width: width.name,
    failures: [],
    warnings: [],
    screenshot: false,
    expanded: false,
  };
  const screenshot = path.join(
    SCREENSHOT_DIR,
    `status-update-install-${width.width}x${width.height}.png`,
  );
  try {
    await page.goto(`${baseURL}/ui/status?update=available`, {
      waitUntil: "load",
      timeout: 15_000,
    });
    await waitForPage(page);
    const start = await page.evaluate(() => {
      window.__installMarker = "keep";
      const marker = document.getElementById("status-summary-heading");
      if (marker) {
        marker.dataset.inPlaceMarker = "keep";
      }
      window.__updateCheckDone = false;
      document.body.addEventListener("htmx:afterRequest", (event) => {
        const responseURL =
          event.detail.xhr && event.detail.xhr.responseURL
            ? event.detail.xhr.responseURL
            : "";
        if (responseURL.includes("/ui/status/updates/check")) {
          window.__updateCheckDone = true;
        }
      });
      return { url: document.location.href };
    });
    let navigations = 0;
    const onNavigation = (frame) => {
      if (frame === page.mainFrame()) navigations += 1;
    };
    page.on("framenavigated", onNavigation);
    await page.getByRole("button", { name: "Check for updates" }).click();
    await page.waitForFunction(() => window.__updateCheckDone, null, {
      timeout: 15_000,
    });
    await checkInPlaceCard(page, "check for updates", result);
    await page.getByRole("button", { name: "Install update" }).click();
    await page.waitForFunction(
      () => {
        const card = document.getElementById("update-card");
        return (
          card &&
          (card.textContent.includes("Preparing the update") ||
            card.textContent.includes("Downloading the update"))
        );
      },
      null,
      { timeout: 15_000 },
    );
    const state = await page.evaluate(() => {
      const card = document.getElementById("update-card");
      return {
        url: document.location.href,
        marker: window.__installMarker,
        text: card ? card.textContent.trim() : "",
        running: Boolean(card && card.querySelector(".update-progress-live")),
        installButton: Boolean(card && card.querySelector('button[type="submit"]')),
      };
    });
    page.off("framenavigated", onNavigation);
    if (state.url !== start.url) {
      result.failures.push(`install navigated to ${state.url}`);
    }
    if (state.marker !== "keep") {
      result.failures.push("install reloaded the page");
    }
    if (navigations !== 0) {
      result.failures.push(`install caused ${navigations} navigation(s)`);
    }
    if (
      !state.text.includes("Preparing the update") &&
      !state.text.includes("Downloading the update")
    ) {
      result.failures.push("install did not show progress in the card");
    }
    if (!state.running) {
      result.failures.push("install did not start the card's progress region");
    }
    if (state.installButton) {
      result.failures.push("install left an install button while the update is running");
    }
    await checkInPlaceCard(page, "install", result);
    await page.screenshot({ path: screenshot, fullPage: true });
    result.screenshot = true;
  } catch (error) {
    result.failures.push(`install check failed: ${error.message}`);
  }
  results.push(result);
}

async function checkLocalTime(page, entry, result) {
  const hasNote = (await page.locator("[data-local-time-zone]").count()) > 0;
  if (!hasNote) return;
  if (entry.javaScript !== false) {
    await page
      .waitForFunction(
        () => {
          const note = document.querySelector("[data-local-time-zone]");
          return note && note.textContent.includes("your local time");
        },
        null,
        { timeout: 5_000 },
      )
      .catch(() => {});
  }
  const state = await page.evaluate(() => {
    const note = document.querySelector("[data-local-time-zone]");
    return {
      note: note ? note.textContent.trim() : "",
      times: Array.from(document.querySelectorAll("time[data-local-time]"))
        .filter((element) => element.getClientRects().length > 0)
        .map((element) => ({
          text: element.textContent.trim(),
          datetime: element.getAttribute("datetime") || "",
        })),
    };
  });
  if (entry.javaScript === false) {
    if (!state.note.includes("UTC")) {
      result.failures.push(
        `the no-JavaScript note does not name UTC: ${JSON.stringify(state.note)}`,
      );
    }
    return;
  }
  if (!state.note.includes(`(${PLAYBACK_ZONE})`)) {
    result.failures.push(
      `the time note does not name ${PLAYBACK_ZONE}: ${JSON.stringify(state.note)}`,
    );
  }
  for (const time of state.times) {
    if (!time.datetime.endsWith("Z")) {
      result.failures.push(`a browser-facing time lost its UTC datetime: ${JSON.stringify(time)}`);
    }
    if (/\bUTC\b/.test(time.text)) {
      result.failures.push(`a browser-facing time was not localized: ${JSON.stringify(time)}`);
    }
  }
}

// A checkbox and a radio are 24 px controls with the label text beside them.
// Chromium resolves the physical width rule the same way at every width; the
// assertion also catches a future logical-only sizing rule that leaves the
// control stretched in a browser that resolves the cascade per property.
async function checkConfigurationControls(page, result) {
  const controls = await page.evaluate(() => {
    return Array.from(
      document.querySelectorAll('.field input[type="checkbox"], .field input[type="radio"]'),
    ).map((input) => {
      const box = input.getBoundingClientRect();
      const label = input.closest("label");
      let labelEdge = null;
      if (label) {
        // The label wraps the control on these fields, so the label's visible
        // left edge is the first non-blank character after the control. A
        // separate label keeps its own box edge.
        if (label.contains(input)) {
          for (const node of label.childNodes) {
            if (node === input || node.nodeType !== Node.TEXT_NODE) continue;
            const match = /\S/.exec(node.textContent || "");
            if (!match) continue;
            const range = document.createRange();
            range.setStart(node, match.index);
            range.setEnd(node, match.index + 1);
            labelEdge = range.getBoundingClientRect().left;
            break;
          }
        } else {
          labelEdge = label.getBoundingClientRect().left;
        }
      }
      return {
        name: input.id || input.name || input.type,
        width: box.width,
        right: box.right,
        labelEdge,
      };
    });
  });
  if (controls.length === 0) {
    result.failures.push("the configuration form has no checkbox or radio control");
    return;
  }
  for (const control of controls) {
    if (control.width <= 0 || control.width > 32) {
      result.failures.push(
        `configuration ${control.name} is ${Math.round(control.width)}px wide; ` +
          "a checkbox or radio must be at most 32px",
      );
    }
    if (control.labelEdge === null) {
      result.failures.push(`configuration ${control.name} has no label`);
      continue;
    }
    const gap = control.labelEdge - control.right;
    if (gap < -1 || gap > 24) {
      result.failures.push(
        `configuration ${control.name} label edge is ${Math.round(gap)}px ` +
          "from the control; it must be within 24px",
      );
    }
  }
  const widest = Math.max(...controls.map((control) => control.width));
  const farthest = Math.max(
    ...controls.map((control) => control.labelEdge - control.right),
  );
  result.notes.push(
    `configuration checkbox/radio: ${controls.length} controls, widest ` +
      `${Math.round(widest)}px, farthest label gap ${Math.round(farthest)}px`,
  );
  const kiosk = await page.evaluate(() => {
    const input = document.getElementById("kiosk_enabled");
    if (!input) return { present: false };
    const label = input.closest("label");
    const hint = document.getElementById("kiosk-enabled-hint");
    return {
      present: true,
      type: input.type,
      checked: Boolean(input.checked),
      label: label ? label.textContent.trim() : "",
      describedBy: input.getAttribute("aria-describedby") || "",
      hint: hint ? hint.textContent.trim() : "",
    };
  });
  if (!kiosk.present) {
    result.failures.push("the configuration form has no kiosk enabled checkbox");
    return;
  }
  if (kiosk.type !== "checkbox") {
    result.failures.push(`kiosk enabled control is ${JSON.stringify(kiosk.type)}, want checkbox`);
  }
  if (!kiosk.label.includes("Enable kiosk display")) {
    result.failures.push(`kiosk enabled checkbox label is ${JSON.stringify(kiosk.label)}`);
  }
  if (!kiosk.checked) {
    result.failures.push("the default kiosk enabled checkbox is not checked");
  }
  if (!kiosk.describedBy.split(/\s+/).includes("kiosk-enabled-hint")) {
    result.failures.push(
      `kiosk enabled checkbox describedby is ${JSON.stringify(kiosk.describedBy)}`,
    );
  }
  for (const phrase of ["local CPU and GPU", "Disabling stops local kiosk playback"]) {
    if (!kiosk.hint.includes(phrase)) {
      result.failures.push(`kiosk enabled hint is missing ${JSON.stringify(phrase)}`);
    }
  }
}

// The events filter is one line at 640 px and wider: the day control and the
// Show events button share the row. At phone widths the button stacks below
// the day control. The form is a plain GET, so the no-JavaScript route measures
// the same geometry.
async function checkEventsFilter(page, result) {
  const geometry = await page.evaluate(() => {
    const field = document.querySelector(".events-filter-field");
    const input = field ? field.querySelector("input") : null;
    const button = document.querySelector(".events-filter .button");
    if (!field || !input || !button) return null;
    const fieldBox = field.getBoundingClientRect();
    const inputBox = input.getBoundingClientRect();
    const buttonBox = button.getBoundingClientRect();
    return {
      viewportWidth: window.innerWidth,
      fieldTop: fieldBox.top,
      fieldBottom: fieldBox.bottom,
      fieldWidth: fieldBox.width,
      inputWidth: inputBox.width,
      buttonTop: buttonBox.top,
      buttonBottom: buttonBox.bottom,
    };
  });
  if (!geometry) {
    result.failures.push("the events filter is missing its day control or button");
    return;
  }
  if (geometry.viewportWidth >= 640) {
    const sameRow =
      geometry.buttonTop < geometry.fieldBottom &&
      geometry.buttonBottom > geometry.fieldTop;
    if (!sameRow) {
      result.failures.push(
        `the events Show events button drops below the day control at ` +
          `${geometry.viewportWidth}px (field bottom ${Math.round(geometry.fieldBottom)}, ` +
          `button top ${Math.round(geometry.buttonTop)})`,
      );
    }
    if (geometry.fieldWidth > 512 || geometry.inputWidth > 512) {
      result.failures.push(
        `the events day control is ${Math.round(geometry.fieldWidth)}px wide; ` +
          "the day picker must keep a sane control width",
      );
    }
  } else if (geometry.buttonTop < geometry.fieldBottom - 1) {
    result.failures.push(
      `the events filter does not stack at ${geometry.viewportWidth}px ` +
        `(field bottom ${Math.round(geometry.fieldBottom)}, ` +
        `button top ${Math.round(geometry.buttonTop)})`,
    );
  }
  result.notes.push(
    `events filter at ${geometry.viewportWidth}px: field ` +
      `${Math.round(geometry.fieldWidth)}px wide, button top ` +
      `${Math.round(geometry.buttonTop)}px, field bottom ` +
      `${Math.round(geometry.fieldBottom)}px`,
  );
}

async function runEntry({ page, entry, width, baseURL, results, server }) {
  const slug = slugFor(entry);
  const entryPath = expandPlaybackPath(entry.path);
  const label = `${width.name} ${slug} (${entryPath})`;
  const target = `${baseURL}${entryPath}`;
  const screenshot = path.join(
    SCREENSHOT_DIR,
    `${slug}-${width.width}x${width.height}.png`,
  );
  const result = {
    index: entry.index,
    label,
    slug,
    width: width.name,
    failures: [],
    warnings: [],
    notes: [],
    screenshot: false,
    expanded: false,
  };

  const stopFrigate = entry.frigate === "stopped" && server && server.frigate;
  const recordingDiagnostics = [];
  const onConsole = (message) => {
    if (
      entry.route === "recordings" &&
      message.type() === "info" &&
      message.text().startsWith("[bittern recordings] ")
    ) {
      recordingDiagnostics.push(message.text());
    }
  };
  if (entry.route === "recordings") page.on("console", onConsole);
  try {
    if (stopFrigate) {
      await server.frigate.stop();
    }
    if (server && server.frigate) {
      server.frigate.clearRequests();
    }
    if (
      entry.route === "recordings" &&
      entry.variant === "paused" &&
      page.clock &&
      typeof page.clock.install === "function"
    ) {
      await page.clock.install({ time: new Date() });
    }
    if (entry.route === "recordings" && entry.variant === "player-failure") {
      await page.addInitScript(() => {
        HTMLMediaElement.prototype.play = function () {
          return Promise.reject(
            new DOMException("Playback blocked by the browser check", "NotAllowedError"),
          );
        };
      });
    }
    // The clock check compares the readout with a frame the browser actually
    // presented. Keep the last presented media time on the element so the
    // comparison still works when a short fixture ends before the assertion.
    if (
      entry.route === "recordings" &&
      ["playing", "paused", "seek-back", "time-entry"].includes(entry.variant)
    ) {
      await page.addInitScript(() => {
        const watch = (video) => {
          if (video.__checkFrameWatch) return;
          video.__checkFrameWatch = true;
          const loop = (now, metadata) => {
            if (metadata && typeof metadata.mediaTime === "number") {
              video.__checkLastPresented = {
                mediaTime: metadata.mediaTime,
                presentedFrames: metadata.presentedFrames,
                at: now,
              };
            }
            if (typeof video.requestVideoFrameCallback === "function") {
              video.requestVideoFrameCallback(loop);
            }
          };
          video.requestVideoFrameCallback(loop);
        };
        const scan = () => document.querySelectorAll("video").forEach(watch);
        document.addEventListener("DOMContentLoaded", () => {
          scan();
          new MutationObserver(scan).observe(document.body, {
            childList: true,
            subtree: true,
          });
        });
      });
    }
    // A browser that reports no new presented frames while the media clock
    // keeps running is the reported starvation: the decoder presents almost
    // nothing while currentTime advances at 1x on the audio track.
    if (entry.route === "recordings" && entry.variant === "starved") {
      // addInitScript outlives this entry, so the stub installs on the first
      // document only. Later recordings entries in the same tab need the real
      // frame counters.
      await page.addInitScript(() => {
        try {
          if (sessionStorage.getItem("bittern-check-starved-frames") === "done") {
            return;
          }
        } catch (error) {
          return;
        }
        HTMLVideoElement.prototype.getVideoPlaybackQuality = function () {
          return {
            totalVideoFrames: 0,
            droppedVideoFrames: 0,
            corruptedVideoFrames: 0,
            creationTime: 0,
            totalAudioFrames: 0,
          };
        };
        HTMLVideoElement.prototype.requestVideoFrameCallback = function () {
          return 0;
        };
      });
    }
    // Safari and Firefox expose getVideoPlaybackQuality() but leave its
    // totalVideoFrames at zero while the element presents real frames through
    // rVFC. A healthy picture must not be reported as starved in that shape.
    if (entry.route === "recordings" && entry.variant === "quality-zero") {
      await page.addInitScript(() => {
        try {
          if (sessionStorage.getItem("bittern-check-zero-frames") === "done") {
            return;
          }
        } catch (error) {
          return;
        }
        HTMLVideoElement.prototype.getVideoPlaybackQuality = function () {
          return {
            totalVideoFrames: 0,
            droppedVideoFrames: 0,
            corruptedVideoFrames: 0,
            creationTime: 0,
            totalAudioFrames: 0,
          };
        };
      });
    }
    await page.goto(target, { waitUntil: "load", timeout: 15_000 });
    await waitForPage(page);
    await runActions(page, entry, result);
    if (entry.route === "recordings") {
      await waitForRecordingsState(page, entry, result, server ? server.frigate : null);
    }
    // Full-page capture is a review artifact, not a measurement change: the
    // layout assertions below still measure the viewport. Write the image
    // before any assertion so a failing screen still produces its screenshot.
    // A locator wait scrolls its target into view, and the recordings page is
    // a fixed-height shell whose main scrolls, so return the page and its
    // scroll container to the top: the image must show the page heading and
    // the shared time-zone note, not the control band alone.
    await page.evaluate(() => {
      window.scrollTo(0, 0);
      document.documentElement.scrollTop = 0;
      document.body.scrollTop = 0;
      const main = document.querySelector("main");
      if (main) main.scrollTop = 0;
    });
    await page.screenshot({ path: screenshot, fullPage: true });
    result.screenshot = true;
    await checkLocalTime(page, entry, result);
    const expectedPath = new URL(target).pathname;
    const actualPath = new URL(page.url()).pathname;
    if (actualPath !== expectedPath) {
      result.failures.push(
        `landed on ${actualPath} instead of ${expectedPath}; the session or route state is wrong`,
      );
    }
    const layout = await checkLayout(page);
    result.failures.push(...layout.failures);
    result.warnings.push(...layout.warnings);
    if (entry.route === "recordings") {
      await checkRecordingsPage(
        page,
        entry,
        result,
        server ? server.frigate : null,
      );
    }
    if (entry.route === "recordings" && entry.variant === "starved") {
      const line = recordingDiagnostics.find((text) =>
        text.includes('"reason":"starved"'),
      );
      if (!line) {
        result.failures.push(
          "the starved picture did not log its non-secret playback diagnostic",
        );
      } else {
        try {
          const diagnostic = JSON.parse(line.slice("[bittern recordings] ".length));
          for (const key of [
            "engine",
            "codecs",
            "width",
            "height",
            "observedFps",
            "totalVideoFrames",
            "droppedVideoFrames",
            "network",
          ]) {
            if (!(key in diagnostic)) {
              result.failures.push(
                `the starved playback diagnostic is missing ${key}: ${line}`,
              );
            }
          }
          if (diagnostic.width <= 0 || diagnostic.height <= 0) {
            result.failures.push(
              `the starved playback diagnostic has no decoded resolution: ${line}`,
            );
          }
          if (
            !diagnostic.network ||
            !Array.isArray(diagnostic.network.recent) ||
            diagnostic.network.recent.length === 0
          ) {
            result.failures.push(
              `the starved playback diagnostic has no media network facts: ${line}`,
            );
          }
        } catch (error) {
          result.failures.push(
            `the starved playback diagnostic is not JSON: ${error.message}`,
          );
        }
      }
    }
    if (entry.route === "recordings" && entry.variant === "quality-zero") {
      if (recordingDiagnostics.some((text) => text.includes('"reason":"starved"'))) {
        result.failures.push(
          "a zero getVideoPlaybackQuality counter falsely reported starvation",
        );
      }
    }
    if (entry.route === "configuration") {
      await checkConfigurationControls(page, result);
    }
    if (entry.route === "events") {
      await checkEventsFilter(page, result);
    }
    if (entry.live === "refresh") {
      try {
        await runLiveRefreshCheck({ page, width, result });
      } catch (error) {
        result.failures.push(`live refresh check failed: ${error.message}`);
      }
    }
    await captureExpandedDisclosures({ page, screenshot, result });
  } catch (error) {
    result.failures.push(`could not load the page: ${error.message}`);
  } finally {
    if (entry.route === "recordings") page.off("console", onConsole);
    // The starve stub is installed by an init script that outlives this entry.
    // Mark the tab so later entries get the browser's real frame counters.
    if (entry.route === "recordings" && entry.variant === "starved") {
      await page
        .evaluate(() => sessionStorage.setItem("bittern-check-starved-frames", "done"))
        .catch(() => {});
    }
    if (entry.route === "recordings" && entry.variant === "quality-zero") {
      await page
        .evaluate(() => sessionStorage.setItem("bittern-check-zero-frames", "done"))
        .catch(() => {});
    }
    if (stopFrigate && server.frigate && !server.frigate.running) {
      await server.frigate.start();
    }
  }

  results.push(result);
}

async function completeSetup(page, setupToken, adminPassword) {
  try {
    await page.fill("#setup-token", setupToken);
    await page.fill("#setup-password", adminPassword);
    await page.fill("#setup-password-confirm", adminPassword);
    await Promise.all([
      page.waitForURL("**/ui/wizard", { timeout: 15_000 }),
      page.click("button[type='submit']"),
    ]);
  } catch (error) {
    const alert = await page.locator(".alert").innerText().catch(() => "");
    throw new Error(
      `setup did not complete: ${error.message}${alert ? ` (${alert})` : ""}`,
    );
  }
}

async function signIn(page, adminPassword) {
  try {
    await page.fill("#login-username", "admin");
    await page.fill("#login-password", adminPassword);
    await Promise.all([
      page.waitForURL(
        (url) =>
          url.pathname === "/ui/wizard" ||
          url.pathname === "/ui/live" ||
          url.pathname === "/ui/status",
        { timeout: 15_000 },
      ),
      page.click("button[type='submit']"),
    ]);
  } catch (error) {
    const alert = await page.locator(".alert").innerText().catch(() => "");
    throw new Error(
      `sign-in did not complete: ${error.message}${alert ? ` (${alert})` : ""}`,
    );
  }
}

async function addCamera(page, baseURL, values) {
  try {
    await page.goto(`${baseURL}/ui/wizard/camera`, { waitUntil: "load" });
    // The sign-in fields sit in a closed disclosure. Open the one that owns
    // them, the same step a keyboard user takes.
    await page
      .locator("details.advanced-settings")
      .filter({ has: page.locator("#camera-username") })
      .evaluate((details) => { details.open = true; });
    await page.fill("#camera-name", values.name);
    await page.fill("#camera-address", values.address);
    await page.fill("#camera-port", values.port);
    await page.fill("#camera-path", values.path);
    await page.fill("#camera-username", values.username);
    await page.fill("#camera-password", values.password);
    await page.locator("#camera-form button[type='submit']").click();
    await page
      .locator(".camera-card h3", { hasText: values.name })
      .waitFor({ timeout: 15_000 });
  } catch (error) {
    const alert = await page.locator(".alert").innerText().catch(() => "");
    throw new Error(
      `the camera step did not add ${values.name}: ${error.message}${alert ? ` (${alert})` : ""}`,
    );
  }
}

async function ensureCameraList(page, baseURL, state) {
  if (state.cameras) {
    return;
  }
  await addCamera(page, baseURL, {
    name: "Front door",
    address: "10.77.0.20",
    port: "554",
    path: "/stream1",
    username: "viewer",
    password: "camera-password",
  });
  await addCamera(page, baseURL, {
    name: "Driveway",
    address: "10.77.0.21",
    port: "8554",
    path: "/live",
    username: "driveway",
    password: "camera-password-2",
  });
  state.cameras = true;
}

async function ensureCameraReview(page, baseURL, state) {
  if (state.review) {
    return;
  }
  await ensureCameraList(page, baseURL, state);
  try {
    await page.goto(`${baseURL}/ui/wizard/camera`, { waitUntil: "load" });
    await Promise.all([
      page.waitForURL("**/ui/wizard/review", { timeout: 15_000 }),
      page.getByRole("button", { name: "Review configuration" }).click(),
    ]);
    state.review = true;
  } catch (error) {
    const alert = await page.locator(".alert").innerText().catch(() => "");
    throw new Error(
      `the camera step did not reach review: ${error.message}${alert ? ` (${alert})` : ""}`,
    );
  }
}

async function startApply(page, baseURL, state) {
  await ensureCameraReview(page, baseURL, state);
  if (state.started || state.applied) {
    return;
  }
  try {
    await Promise.all([
      page.waitForURL("**/ui/wizard/apply", { timeout: 15_000 }),
      page.getByRole("button", { name: "Apply configuration" }).click(),
    ]);
    state.started = true;
  } catch (error) {
    const alert = await page.locator(".alert").innerText().catch(() => "");
    throw new Error(
      `the apply step did not reach the operation page: ${error.message}${alert ? ` (${alert})` : ""}`,
    );
  }
}

async function ensureApplied(page, baseURL, state) {
  await ensureCameraReview(page, baseURL, state);
  if (state.applied) {
    return;
  }
  if (!state.started) {
    await startApply(page, baseURL, state);
  }
  try {
    await page.waitForURL("**/ui/wizard/result", { timeout: 20_000 });
    state.applied = true;
  } catch (error) {
    const alert = await page.locator(".alert").innerText().catch(() => "");
    throw new Error(
      `the apply step did not reach the result page: ${error.message}${alert ? ` (${alert})` : ""}`,
    );
  }
}

async function prepareEntry(page, entry, baseURL, state) {
  if (entry.prepare === "cameras") {
    await ensureCameraList(page, baseURL, state);
  } else if (entry.prepare === "review") {
    await ensureCameraReview(page, baseURL, state);
  } else if (entry.prepare === "started") {
    await startApply(page, baseURL, state);
  } else if (entry.prepare === "applied") {
    await ensureApplied(page, baseURL, state);
  }
}

async function main() {
  const packageJSON = await readJSON(path.join(HERE, "package.json"));
  const pinnedPlaywright = packageJSON.devDependencies["@playwright/test"];

  let playwright;
  try {
    playwright = await import("@playwright/test");
  } catch {
    console.error(
      `ui-browser-check needs @playwright/test ${pinnedPlaywright}; ` +
        "run: cd tests/browser && npm ci",
    );
    process.exitCode = 1;
    return;
  }
  const { chromium } = playwright;

  const manifest = await readJSON(path.join(HERE, "routes.json"));
  manifest.forEach((entry, index) => {
    entry.index = index;
  });

  const browserJSON = await readJSON(
    path.join(HERE, "node_modules", "playwright-core", "browsers.json"),
  );
  const chromiumPin = browserJSON.browsers.find((browser) => browser.name === "chromium");
  const executable = chromium.executablePath();
  if (!existsSync(executable)) {
    console.error(
      `ui-browser-check needs the pinned Chromium ${chromiumPin.browserVersion} ` +
        `(revision ${chromiumPin.revision}) at ${executable}; ` +
        "run: cd tests/browser && npx playwright install --with-deps chromium",
    );
    process.exitCode = 1;
    return;
  }

  const binary = process.env.BITTERND_BIN
    ? path.resolve(process.env.BITTERND_BIN)
    : path.join(ROOT, "build", "browser", "bitternd");

  await rm(SCREENSHOT_DIR, { recursive: true, force: true });
  await mkdir(SCREENSHOT_DIR, { recursive: true });

  let server;
  let liveServer;
  let browser;
  try {
    server = await startBitternd({ binary });
    browser = await chromium.launch({ headless: true });
    const browserVersion = browser.version();

    const manifestRoutes = [...new Set(manifest.map((entry) => entry.route))];
    console.log("Bittern UI browser check (ADR 0025)");
    console.log(
      `Playwright ${pinnedPlaywright}, Chromium ${chromiumPin.revision} ` +
        `(${chromiumPin.browserVersion}, running ${browserVersion})`,
    );
    console.log(`bitternd: ${binary}`);
    console.log(
      `routes: ${manifest.length} screens from ${manifestRoutes.length} routes ` +
        `in tests/browser/routes.json`,
    );
    console.log(
      `widths: ${WIDTHS.map((w) => `${w.width}x${w.height} (${w.name})`).join(", ")}`,
    );
    console.log(`screenshots: ${path.relative(ROOT, SCREENSHOT_DIR)}/`);
    console.log("");

    const results = [];
    const setupEntries = manifest.filter((entry) => entry.flow === "setup");
    const guestEntries = manifest.filter((entry) => entry.flow === "guest");
    const authEntries = manifest.filter((entry) => entry.flow === "auth");

    const setupPages = [];
    for (const width of WIDTHS) {
      const viewport = { width: width.width, height: width.height };
      const context = await browser.newContext({ viewport, timezoneId: PLAYBACK_ZONE });
      const page = await context.newPage();
      for (const entry of setupEntries) {
        await runEntry({ page, entry, width, baseURL: server.baseURL, results, server });
      }
      setupPages.push({ width, page, context });
    }
    if (setupPages.length === 0) {
      throw new Error("routes.json has no setup route; the auth state cannot be seeded");
    }
    await completeSetup(setupPages[0].page, server.setupToken, server.adminPassword);
    for (const setupPage of setupPages) {
      await setupPage.context.close();
    }

    for (const width of WIDTHS) {
      const viewport = { width: width.width, height: width.height };
      const context = await browser.newContext({ viewport, timezoneId: PLAYBACK_ZONE });
      const page = await context.newPage();
      for (const entry of guestEntries) {
        await runEntry({ page, entry, width, baseURL: server.baseURL, results, server });
      }
      await signIn(page, server.adminPassword);

      const state = { cameras: false, review: false, started: false, applied: false };
      const loginEntries = authEntries.filter((entry) => entry.javaScript !== false);
      const noScriptEntries = authEntries.filter((entry) => entry.javaScript === false);
      for (const entry of loginEntries) {
        try {
          await prepareEntry(page, entry, server.baseURL, state);
          await runEntry({ page, entry, width, baseURL: server.baseURL, results, server });
        } catch (error) {
          results.push({
            index: entry.index,
            label: `${width.name} ${slugFor(entry)} (${expandPlaybackPath(entry.path)})`,
            slug: slugFor(entry),
            width: width.name,
            failures: [error.message],
            warnings: [],
            notes: [],
            screenshot: false,
            expanded: false,
          });
        }
      }
      await context.close();

      if (noScriptEntries.length > 0) {
        const noScriptContext = await browser.newContext({
          viewport,
          timezoneId: PLAYBACK_ZONE,
          javaScriptEnabled: false,
        });
        try {
          const noScriptPage = await noScriptContext.newPage();
          await noScriptPage.goto(`${server.baseURL}/ui/login`, {
            waitUntil: "load",
            timeout: 15_000,
          });
          await signIn(noScriptPage, server.adminPassword);
          for (const entry of noScriptEntries) {
            try {
              await runEntry({
                page: noScriptPage,
                entry,
                width,
                baseURL: server.baseURL,
                results,
                server,
              });
            } catch (error) {
              results.push({
                index: entry.index,
                label: `${width.name} ${slugFor(entry)} (${expandPlaybackPath(entry.path)})`,
                slug: slugFor(entry),
                width: width.name,
                failures: [error.message],
                warnings: [],
                notes: [],
                screenshot: false,
                expanded: false,
              });
            }
          }
        } finally {
          await noScriptContext.close();
        }
      }
    }

    // The install check changes the mock update service's progress for the
    // whole daemon, so each width gets a fresh daemon. That also gives a real
    // install-in-progress screenshot at every width instead of the first one
    // leaving the later pages already installing.
    for (const width of WIDTHS) {
      const updateServer = await startBitternd({ binary });
      const viewport = { width: width.width, height: width.height };
      const context = await browser.newContext({ viewport, timezoneId: PLAYBACK_ZONE });
      try {
        const page = await context.newPage();
        await page.goto(`${updateServer.baseURL}/ui/setup`, { waitUntil: "load" });
        await completeSetup(page, updateServer.setupToken, updateServer.adminPassword);
        await runUpdateInstallCheck({
          page,
          width,
          baseURL: updateServer.baseURL,
          results,
        });
      } finally {
        await context.close();
        await updateServer.stop();
      }
    }

    const widthOrder = new Map(WIDTHS.map((width, index) => [width.name, index]));
    results.sort(
      (left, right) =>
        left.index - right.index || widthOrder.get(left.width) - widthOrder.get(right.width),
    );

    let failureCount = 0;
    let warningCount = 0;
    // The live view checks use their own daemon with a fixed four-camera
    // inventory, so an earlier failed route step cannot change their layout.
    liveServer = await startBitternd({ binary, applianceYAML: LIVE_APPLIANCE_YAML });
    const setupContext = await browser.newContext();
    try {
      const setupPage = await setupContext.newPage();
      await setupPage.goto(`${liveServer.baseURL}/ui/setup`, { waitUntil: "load" });
      await completeSetup(setupPage, liveServer.setupToken, liveServer.adminPassword);
    } finally {
      await setupContext.close();
    }
    const liveFailures = await runLivePlayerChecks({
      browser,
      baseURL: liveServer.baseURL,
      adminPassword: liveServer.adminPassword,
    });
    // The two-camera recordings wall needs a daemon whose inventory is those
    // two cameras, so the auto layout's spare cells are the real owner case.
    let twoCameraFailures = [];
    let twoCameraServer = null;
    try {
      twoCameraServer = await startBitternd({
        binary,
        applianceYAML: TWO_CAMERA_APPLIANCE_YAML,
      });
      const twoCameraSetup = await browser.newContext();
      try {
        const setupPage = await twoCameraSetup.newPage();
        await setupPage.goto(`${twoCameraServer.baseURL}/ui/setup`, { waitUntil: "load" });
        await completeSetup(
          setupPage,
          twoCameraServer.setupToken,
          twoCameraServer.adminPassword,
        );
      } finally {
        await twoCameraSetup.close();
      }
      twoCameraFailures = await runRecordingsTwoCameraCheck({
        browser,
        baseURL: twoCameraServer.baseURL,
        adminPassword: twoCameraServer.adminPassword,
      });
    } finally {
      if (twoCameraServer) {
        await twoCameraServer.stop();
      }
    }
    liveFailures.push(...twoCameraFailures);
    if (liveFailures.length > 0) {
      failureCount += liveFailures.length;
      console.log(`FAIL live-view (${LIVE_CHECK_COUNT} player, ceiling and grid checks)`);
      for (const failure of liveFailures) {
        console.log(`  - ${failure}`);
      }
    } else {
      console.log(
        `passed live-view: ${LIVE_CHECK_COUNT} player, ceiling and grid checks`,
      );
    }
    const routingFailures = await runRoutingChecks({ browser, binary });
    if (routingFailures.length > 0) {
      failureCount += routingFailures.length;
      console.log(`FAIL routing (${ROUTING_CHECK_COUNT} gate and landing checks)`);
      for (const failure of routingFailures) {
        console.log(`  - ${failure}`);
      }
    } else {
      console.log(
        `passed routing: ${ROUTING_CHECK_COUNT} gate and landing checks`,
      );
    }
    const kioskResult = await runKioskChecks({ browser, binary });
    for (const warning of kioskResult.warnings) {
      warningCount += 1;
      console.log(`WARN kiosk`);
      console.log(`  - ${warning}`);
    }
    if (kioskResult.failures.length > 0) {
      failureCount += kioskResult.failures.length;
      console.log(`FAIL kiosk (${KIOSK_CHECK_COUNT} setup, viewer and keyboard checks)`);
      for (const failure of kioskResult.failures) {
        console.log(`  - ${failure}`);
      }
    } else {
      console.log(
        `passed kiosk: ${KIOSK_CHECK_COUNT} setup, viewer and keyboard checks`,
      );
    }
    for (const result of results) {
      if (result.failures.length > 0) {
        failureCount += result.failures.length;
        console.log(`FAIL ${result.label}`);
        for (const failure of result.failures) {
          console.log(`  - ${failure}`);
        }
      }
      if (result.warnings.length > 0) {
        warningCount += result.warnings.length;
        console.log(`WARN ${result.label}`);
        for (const warning of result.warnings) {
          console.log(`  - ${warning}`);
        }
      }
      if (result.notes && result.notes.length > 0) {
        console.log(`NOTE ${result.label}`);
        for (const note of result.notes) {
          console.log(`  - ${note}`);
        }
      }
    }

    const routeResults = results.filter((result) => result.slug !== "status-update-install");
    const screenshotCount = results.filter((result) => result.screenshot).length;
    const expandedCount = results.filter((result) => result.expanded).length;
    const expectedScreens = manifest.length * WIDTHS.length;
    console.log("");
    console.log(
      `checked ${routeResults.length} of ${expectedScreens} route-width screens, ` +
        `wrote ${screenshotCount} screenshots (${expandedCount} with expanded ` +
        `disclosures), ${manifestRoutes.length} routes at ${WIDTHS.length} widths`,
    );
    if (failureCount > 0) {
      console.log(`browser check failed: ${failureCount} failure(s), ${warningCount} warning(s)`);
      process.exitCode = 1;
    } else {
      console.log(`browser check passed: 0 failures, ${warningCount} warning(s)`);
    }
  } finally {
    if (browser) {
      await browser.close();
    }
    if (server) {
      await server.stop();
    }
    if (liveServer) {
      await liveServer.stop();
    }
  }
}

main().catch((error) => {
  console.error(`ui-browser-check: ${error.message}`);
  process.exitCode = 1;
});
