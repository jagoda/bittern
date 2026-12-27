// Kiosk mode browser checks. These run on a real TLS kiosk listener alongside
// the web harness: the setup block and mouse keyboard on the kiosk setup page,
// the live-only viewer, mouse-only sign-in with the on-screen keyboard, full
// admin UI after sign-in and logout back to the viewer. Each changed screen is
// measured at the four review widths and written under build/ui-screenshots.

import { mkdir } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { checkLayout } from "./assertions.mjs";
import {
  CAMERA_APPLIANCE_YAML,
  ONE_CAMERA_ONE_STREAM_APPLIANCE_YAML,
  ONE_CAMERA_PROFILES_APPLIANCE_YAML,
  startBitternd,
} from "./server.mjs";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const SCREENSHOT_DIR = path.resolve(HERE, "../../build/ui-screenshots");

const WIDTHS = [
  { name: "phone-narrow", width: 360, height: 800 },
  { name: "phone", width: 390, height: 844 },
  { name: "desktop", width: 1280, height: 800 },
  { name: "desktop-wide", width: 1920, height: 1080 },
];

export const KIOSK_CHECK_COUNT = 4 * WIDTHS.length + 4 + 5 + 5 * WIDTHS.length + 2;

async function checkTerminalAbsent(page, label, failures) {
  if ((await page.locator('[data-kiosk-terminal="true"]').count()) !== 0) {
    failures.push(`${label}: Admin terminal control is rendered`);
  }
  if ((await page.locator('form[action="/ui/kiosk/terminal"]').count()) !== 0) {
    failures.push(`${label}: Admin terminal form is rendered`);
  }
}

async function checkLoginTerminalControl(page, label, failures) {
  const control = page.locator('[data-kiosk-terminal="true"]');
  if ((await control.count()) !== 1) {
    failures.push(`${label}: Admin terminal control is missing or repeated`);
    return;
  }
  if ((await page.locator("aside.kiosk-terminal").count()) !== 0) {
    failures.push(`${label}: Admin terminal rendered as the global banner`);
  }
  const form = control.locator("form.kiosk-terminal-form");
  if ((await form.getAttribute("action")) !== "/ui/kiosk/terminal") {
    failures.push(`${label}: Admin terminal form action is not /ui/kiosk/terminal`);
  }
  if ((await form.locator('input[name="csrf_token"]').count()) !== 1) {
    failures.push(`${label}: Admin terminal form has no CSRF field`);
  }
  const button = page.getByRole("button", { name: "Switch to admin terminal" });
  if ((await button.count()) !== 1 || !(await button.isVisible())) {
    failures.push(`${label}: Switch to admin terminal button is missing or hidden`);
  } else {
    const describedBy = await button.getAttribute("aria-describedby");
    const hint = control.locator("#kiosk-terminal-hint");
    if (describedBy !== "kiosk-terminal-hint" || (await hint.count()) !== 1) {
      failures.push(`${label}: Admin terminal button has no linked hint`);
    }
    const transparent = new Set(["rgba(0, 0, 0, 0)", "transparent"]);
    const styles = await button.evaluate((element) => {
      const style = getComputedStyle(element);
      return { backgroundColor: style.backgroundColor, borderColor: style.borderColor };
    });
    if (!transparent.has(styles.backgroundColor) || !transparent.has(styles.borderColor)) {
      failures.push(`${label}: Admin terminal control is not muted (filled background or border)`);
    }
    await button.focus();
    const focused = await button.evaluate((element) => document.activeElement === element);
    if (!focused) {
      failures.push(`${label}: Admin terminal button is not keyboard focusable`);
    }
    await button.evaluate((element) => element.blur());
  }
  const text = await control.innerText();
  for (const required of ["Admin terminal", "tty2", "Ctrl+Alt+F1", "chvt 1"]) {
    if (!text.includes(required)) {
      failures.push(`${label}: Admin terminal hint is missing ${JSON.stringify(required)}`);
    }
  }
  const placement = await control.evaluate((element) => {
    const loginForm = document.querySelector('form[action="/ui/login"]');
    const card = element.closest(".card");
    const box = element.getBoundingClientRect();
    const formBox = loginForm?.getBoundingClientRect();
    const style = getComputedStyle(element);
    return {
      insideCard: Boolean(card),
      belowForm: Boolean(formBox && box.top >= formBox.bottom - 1),
      position: style.position,
      background: style.backgroundColor,
    };
  });
  if (!placement.insideCard || !placement.belowForm) {
    failures.push(`${label}: Admin terminal control is not at the bottom of the sign-in form card`);
  }
  if (["fixed", "sticky", "absolute"].includes(placement.position)) {
    failures.push(`${label}: Admin terminal control covers the page (${placement.position})`);
  }
  if (!new Set(["rgba(0, 0, 0, 0)", "transparent"]).has(placement.background)) {
    failures.push(`${label}: Admin terminal control has a banner background`);
  }
}

async function capture(page, slug, width, failures, warnings) {
  await page.evaluate(() => document.fonts.ready.then(() => true));
  await mkdir(SCREENSHOT_DIR, { recursive: true });
  await page.screenshot({
    path: path.join(SCREENSHOT_DIR, `${slug}-${width.width}x${width.height}.png`),
    fullPage: true,
  });
  const layout = await checkLayout(page);
  failures.push(...layout.failures.map((failure) => `${slug} at ${width.width}px: ${failure}`));
  warnings.push(...layout.warnings.map((warning) => `${slug} at ${width.width}px: ${warning}`));
}

async function pageLoaded(page, timeout = 15000) {
  await page.waitForLoadState("load", { timeout });
}

async function runSetupPages(browser, binary) {
  const failures = [];
  const warnings = [];
  const server = await startBitternd({
    binary,
    applianceYAML: CAMERA_APPLIANCE_YAML,
    setupComplete: false,
    kiosk: true,
  });
  try {
    for (const width of WIDTHS) {
      const context = await browser.newContext({
        viewport: { width: width.width, height: width.height },
        ignoreHTTPSErrors: true,
      });
      try {
        const page = await context.newPage();
        await page.goto(`${server.kioskURL}/ui`, { waitUntil: "load", timeout: 15000 });
        await pageLoaded(page);
        if (new URL(page.url()).pathname !== "/ui/setup") {
          failures.push(
            `kiosk setup ${width.width}px: root landed on ${new URL(page.url()).pathname}, want /ui/setup`,
          );
        }
        const setupText = await page.locator("main").innerText();
        for (const required of ["Set up Bittern", "Setup code", "Setup token", "Short code"]) {
          if (!setupText.includes(required)) {
            failures.push(`kiosk setup ${width.width}px: missing ${JSON.stringify(required)}`);
          }
        }
        if ((await page.locator('[data-kiosk-setup="true"]').count()) !== 1) {
          failures.push(`kiosk setup ${width.width}px: setup block is missing`);
        }
        const qrCount = await page.locator('[data-kiosk-setup="true"] svg').count();
        if (qrCount !== 1) {
          failures.push(`kiosk setup ${width.width}px: QR SVG is missing (count ${qrCount})`);
        }
        if ((await page.locator('[data-kiosk-keyboard-panel="true"]').count()) !== 1) {
          failures.push(`kiosk setup ${width.width}px: on-screen keyboard is missing`);
        }
        await checkTerminalAbsent(page, `kiosk setup ${width.width}px`, failures);
        // The setup block is only on the kiosk surface, never the web one.
        await capture(page, "kiosk-setup", width, failures, warnings);
      } catch (error) {
        failures.push(`kiosk setup ${width.width}px: ${error.message}`);
      } finally {
        await context.close();
      }
    }
  } finally {
    await server.stop();
  }
  return { failures, warnings };
}

async function ensureLayer(page, layer) {
  const visible = await page.locator(`[data-kiosk-layer="${layer}"]`).isVisible();
  if (visible) return;
  const action = layer === "symbols" ? "symbols" : "letters";
  await page.locator(`[data-kiosk-action="${action}"]:visible`).first().click();
  await page.locator(`[data-kiosk-layer="${layer}"]`).waitFor({ state: "visible", timeout: 5000 });
}

async function clickKioskKey(page, character) {
  if (/^[a-z]$/.test(character)) {
    await ensureLayer(page, "letters");
  } else if (!/[A-Z]/.test(character)) {
    await ensureLayer(page, "symbols");
  }
  const selector = `[data-kiosk-key="${character.replace(/["\\]/g, "\\$&")}"]`;
  await page.locator(selector).first().click();
}

async function typeWithKioskKeyboard(page, text) {
  for (const character of text) {
    await clickKioskKey(page, character);
  }
}

async function runKeyboardBehavior(page) {
  const failures = [];
  await page.locator("#login-password").click();
  await page.locator('[data-kiosk-action="shift"]').click();
  await clickKioskKey(page, "q");
  await clickKioskKey(page, "w");
  await page.locator('[data-kiosk-action="caps"]').click();
  await clickKioskKey(page, "a");
  await page.locator('[data-kiosk-action="caps"]').click();
  await clickKioskKey(page, "s");
  await ensureLayer(page, "symbols");
  await page.locator('[data-kiosk-key="1"]').click();
  await page.locator('[data-kiosk-key="-"]').click();
  await page.locator('[data-kiosk-action="backspace"]:visible').click();
  await ensureLayer(page, "letters");
  let value = await page.locator("#login-password").inputValue();
  if (value !== "QwAs1") {
    failures.push(`kiosk keyboard shift/caps/symbols/backspace produced ${JSON.stringify(value)}, want "QwAs1"`);
  }
  const inputType = await page.locator("#login-password").getAttribute("type");
  if (inputType !== "password") {
    failures.push(`kiosk password field type is ${JSON.stringify(inputType)}, want password`);
  }
  // Tab moves between inputs, and a fresh focus still receives typed keys.
  await page.locator('[data-kiosk-action="tab"]:visible').click();
  const activeId = await page.evaluate(() => document.activeElement && document.activeElement.id);
  if (activeId !== "login-username") {
    failures.push(`kiosk keyboard tab focused ${JSON.stringify(activeId)}, want login-username`);
  }
  await page.locator("#login-password").fill("");
  return failures;
}

async function seedAdminPassword(browser, server) {
  // Seed the administrator password through the web setup page so the kiosk
  // sees a completed setup and a configured camera.
  const bootstrap = await browser.newContext({
    viewport: { width: 1280, height: 800 },
    ignoreHTTPSErrors: true,
  });
  try {
    const setupPage = await bootstrap.newPage();
    await setupPage.goto(`${server.baseURL}/ui/setup`, { waitUntil: "load" });
    await setupPage.fill("#setup-token", server.setupToken);
    await setupPage.fill("#setup-password", server.adminPassword);
    await setupPage.fill("#setup-password-confirm", server.adminPassword);
    await Promise.all([
      setupPage.waitForURL("**/ui/wizard", { timeout: 20000 }),
      setupPage.click("button[type='submit']"),
    ]);
  } finally {
    await bootstrap.close();
  }
}

async function liveQualityState(page) {
  return page.evaluate(() => {
    const wall = document.querySelector("[data-live-grid]");
    const player = document.querySelector('[data-live-pane="1"] [data-live-player]');
    return {
      path: window.location.pathname,
      layout: wall?.getAttribute("data-layout") || "",
      preferSub: wall?.getAttribute("data-live-prefer-sub") || "",
      quality: player?.getAttribute("data-quality") || "",
      profile: player?.getAttribute("data-profile") || "",
      manual: player?.getAttribute("data-manual-quality") || "",
      mediaBase: player?.getAttribute("data-media-base") || "",
      oneStream: player?.getAttribute("data-one-stream") || "",
      jsAuto:
        window.BitternLiveWall?.autoQuality(
          window.BitternLiveWall.panes.find((pane) => pane.number === 1),
        ) || "",
    };
  });
}

function assertLiveQuality(label, state, expected, failures) {
  for (const [key, value] of Object.entries(expected)) {
    if (state[key] !== value) {
      failures.push(
        `kiosk live quality ${label}: ${key} = ${JSON.stringify(state[key])}, want ${JSON.stringify(value)}`,
      );
    }
  }
}

async function runLiveQualityChecks(browser, binary) {
  const failures = [];
  const server = await startBitternd({
    binary,
    applianceYAML: ONE_CAMERA_PROFILES_APPLIANCE_YAML,
    setupComplete: true,
    kiosk: true,
  });
  try {
    await seedAdminPassword(browser, server);

    // The unauthenticated kiosk viewer boots the automatic one-pane wall on
    // the distinct sub stream.
    const viewerContext = await browser.newContext({
      viewport: { width: 1280, height: 800 },
      ignoreHTTPSErrors: true,
    });
    try {
      const page = await viewerContext.newPage();
      await page.goto(`${server.kioskURL}/ui`, { waitUntil: "load", timeout: 15000 });
      await page.waitForSelector("[data-live-player]", { timeout: 10000 });
      const state = await liveQualityState(page);
      assertLiveQuality(
        "kiosk viewer one-pane auto",
        state,
        {
          path: "/ui/live",
          layout: "1",
          preferSub: "true",
          quality: "sub",
          profile: "sub",
          manual: "",
          mediaBase: "/ui/live/media/front_door/sub",
          oneStream: "false",
          jsAuto: "sub",
        },
        failures,
      );
    } catch (error) {
      failures.push(`kiosk live quality viewer: ${error.message}`);
    } finally {
      await viewerContext.close();
    }

    // An explicit manual pane quality still wins over the kiosk preference.
    const manualContext = await browser.newContext({
      viewport: { width: 1280, height: 800 },
      ignoreHTTPSErrors: true,
    });
    try {
      const values = new URLSearchParams();
      values.set("v", "2");
      values.set("p", "1");
      values.append("t", "front_door");
      values.append("q", "main");
      await manualContext.addCookies([
        {
          name: "bittern_live_layout",
          value: values.toString(),
          domain: "127.0.0.1",
          path: "/ui",
          httpOnly: true,
          secure: true,
          sameSite: "Strict",
        },
      ]);
      const page = await manualContext.newPage();
      await page.goto(`${server.kioskURL}/ui/live`, { waitUntil: "load", timeout: 15000 });
      await page.waitForSelector("[data-live-player]", { timeout: 10000 });
      const state = await liveQualityState(page);
      assertLiveQuality(
        "kiosk viewer manual main",
        state,
        {
          layout: "1",
          preferSub: "true",
          quality: "main",
          profile: "main",
          manual: "main",
          mediaBase: "/ui/live/media/front_door/main",
        },
        failures,
      );
    } catch (error) {
      failures.push(`kiosk live quality manual: ${error.message}`);
    } finally {
      await manualContext.close();
    }

    // An authenticated kiosk administrator keeps the same automatic sub
    // preference on the wall.
    const adminContext = await browser.newContext({
      viewport: { width: 1280, height: 800 },
      ignoreHTTPSErrors: true,
    });
    try {
      const page = await adminContext.newPage();
      await page.goto(`${server.kioskURL}/ui/login`, { waitUntil: "load", timeout: 15000 });
      await page.fill("#login-username", "admin");
      await page.fill("#login-password", server.adminPassword);
      await Promise.all([
        page.waitForURL((url) => url.pathname === "/ui/live", { timeout: 15000 }),
        page.click("form[data-kiosk-form='true'] button[type='submit']"),
      ]);
      await page.waitForSelector("[data-live-player]", { timeout: 10000 });
      const state = await liveQualityState(page);
      assertLiveQuality(
        "kiosk admin one-pane auto",
        state,
        {
          layout: "1",
          preferSub: "true",
          quality: "sub",
          profile: "sub",
          manual: "",
          mediaBase: "/ui/live/media/front_door/sub",
        },
        failures,
      );
    } catch (error) {
      failures.push(`kiosk live quality admin: ${error.message}`);
    } finally {
      await adminContext.close();
    }

    // The web desktop surface keeps main in the one-pane layout.
    const webContext = await browser.newContext({
      viewport: { width: 1280, height: 800 },
    });
    try {
      const page = await webContext.newPage();
      await page.goto(`${server.baseURL}/ui/login`, { waitUntil: "load", timeout: 15000 });
      await checkTerminalAbsent(page, "kiosk terminal web login", failures);
      await page.fill("#login-username", "admin");
      await page.fill("#login-password", server.adminPassword);
      await Promise.all([
        page.waitForURL((url) => url.pathname === "/ui/live", { timeout: 15000 }),
        page.click("form[action='/ui/login'] button[type='submit']"),
      ]);
      await page.waitForSelector("[data-live-player]", { timeout: 10000 });
      await checkTerminalAbsent(page, "kiosk terminal web live", failures);
      const state = await liveQualityState(page);
      assertLiveQuality(
        "web one-pane auto",
        state,
        {
          layout: "1",
          preferSub: "false",
          quality: "main",
          profile: "main",
          manual: "",
          mediaBase: "/ui/live/media/front_door/main",
          jsAuto: "main",
        },
        failures,
      );
    } catch (error) {
      failures.push(`kiosk live quality web: ${error.message}`);
    } finally {
      await webContext.close();
    }

    // Without a distinct sub profile the kiosk falls back to the one stream
    // and says so instead of asking for a missing sub.
    await server.setApplianceYAML(ONE_CAMERA_ONE_STREAM_APPLIANCE_YAML);
    const fallbackContext = await browser.newContext({
      viewport: { width: 1280, height: 800 },
      ignoreHTTPSErrors: true,
    });
    try {
      const page = await fallbackContext.newPage();
      await page.goto(`${server.kioskURL}/ui/live`, { waitUntil: "load", timeout: 15000 });
      await page.waitForSelector("[data-live-player]", { timeout: 10000 });
      const state = await liveQualityState(page);
      assertLiveQuality(
        "kiosk viewer one-stream fallback",
        state,
        {
          layout: "1",
          preferSub: "true",
          quality: "main",
          profile: "main",
          manual: "",
          mediaBase: "/ui/live/media/front_door/main",
          oneStream: "true",
          jsAuto: "main",
        },
        failures,
      );
    } catch (error) {
      failures.push(`kiosk live quality one-stream fallback: ${error.message}`);
    } finally {
      await fallbackContext.close();
    }
  } finally {
    await server.stop();
  }
  return failures;
}

async function runViewerAndSignIn(browser, binary) {
  const failures = [];
  const warnings = [];
  let keyboardFailures = null;
  const server = await startBitternd({
    binary,
    applianceYAML: CAMERA_APPLIANCE_YAML,
    setupComplete: true,
    kiosk: true,
  });
  try {
    await seedAdminPassword(browser, server);

    for (const width of WIDTHS) {
      const context = await browser.newContext({
        viewport: { width: width.width, height: width.height },
        ignoreHTTPSErrors: true,
      });
      try {
        const page = await context.newPage();
        await page.goto(`${server.kioskURL}/ui`, { waitUntil: "load", timeout: 15000 });
        await pageLoaded(page);
        if (new URL(page.url()).pathname !== "/ui/live") {
          failures.push(
            `kiosk viewer ${width.width}px: landed on ${new URL(page.url()).pathname}, want /ui/live`,
          );
        }
        if ((await page.locator("[data-kiosk-sign-in]").count()) !== 1) {
          failures.push(`kiosk viewer ${width.width}px: Sign in control is missing`);
        }
        const viewerNav = await page.evaluate(() =>
          Array.from(document.querySelectorAll(".site-header nav a")).map((link) =>
            link.getAttribute("href"),
          ),
        );
        if (viewerNav.some((href) => href !== "/ui/login?next=/ui/live")) {
          failures.push(`kiosk viewer ${width.width}px: admin navigation is visible: ${viewerNav.join(", ")}`);
        }
        const viewerText = await page.locator("main").innerText();
        if (viewerText.includes("Recordings") || viewerText.includes("Configuration")) {
          failures.push(`kiosk viewer ${width.width}px: admin destinations rendered on live viewer`);
        }
        await checkTerminalAbsent(page, `kiosk viewer ${width.width}px`, failures);
        await capture(page, "kiosk-live", width, failures, warnings);

        // A direct admin URL on the unauthenticated viewer redirects to live.
        await page.goto(`${server.kioskURL}/ui/status`, {
          waitUntil: "load",
          timeout: 15000,
        });
        if (new URL(page.url()).pathname !== "/ui/live") {
          failures.push(
            `kiosk viewer ${width.width}px: direct /ui/status ended on ${new URL(page.url()).pathname}`,
          );
        }

        await page.goto(`${server.kioskURL}/ui/login`, { waitUntil: "load", timeout: 15000 });
        if ((await page.locator('[data-kiosk-keyboard-panel="true"]').count()) !== 1) {
          failures.push(`kiosk login ${width.width}px: on-screen keyboard is missing`);
        }
        await checkLoginTerminalControl(page, `kiosk login ${width.width}px`, failures);
        await capture(page, "kiosk-login", width, failures, warnings);
        if (keyboardFailures === null) {
          keyboardFailures = await runKeyboardBehavior(page);
        }
        await page.locator("#login-password").click();
        await typeWithKioskKeyboard(page, server.adminPassword);
        const typed = await page.locator("#login-password").inputValue();
        if (typed !== server.adminPassword) {
          failures.push(
            `kiosk login ${width.width}px: on-screen keyboard typed ${JSON.stringify(typed)}, want the administrator password`,
          );
        }
        await page.locator('[data-kiosk-action="enter"]:visible').click();
        await page.waitForURL(
          (url) => url.pathname === "/ui/live",
          { timeout: 15000 },
        );
        const adminNav = await page.evaluate(() =>
          Array.from(document.querySelectorAll(".site-header nav a")).map((link) =>
            link.getAttribute("href"),
          ),
        );
        for (const href of ["/ui/live", "/ui/recordings", "/ui/configuration", "/ui/status"]) {
          if (!adminNav.includes(href)) {
            failures.push(`kiosk admin ${width.width}px: navigation is missing ${href}`);
          }
        }
        await checkTerminalAbsent(page, `kiosk admin live ${width.width}px`, failures);
        await capture(page, "kiosk-admin-live", width, failures, warnings);
        await page.goto(`${server.kioskURL}/ui/status`, { waitUntil: "load", timeout: 15000 });
        const statusText = await page.locator("main").innerText();
        if (!statusText.includes("Appliance status")) {
          failures.push(`kiosk admin ${width.width}px: status page did not render after sign-in`);
        }
        await checkTerminalAbsent(page, `kiosk admin status ${width.width}px`, failures);
        await capture(page, "kiosk-admin-status", width, failures, warnings);
        await Promise.all([
          page.waitForURL((url) => url.pathname === "/ui/live", { timeout: 15000 }),
          page.getByRole("button", { name: "Sign out" }).click(),
        ]);
        if ((await page.locator("[data-kiosk-sign-in]").count()) !== 1) {
          failures.push(`kiosk logout ${width.width}px: did not return to the live viewer with Sign in`);
        }
      } catch (error) {
        failures.push(`kiosk viewer ${width.width}px: ${error.message}`);
      } finally {
        await context.close();
      }
    }
  } finally {
    await server.stop();
  }
  if (keyboardFailures !== null) {
    failures.push(...keyboardFailures);
  }
  return { failures, warnings };
}

export async function runKioskChecks({ browser, binary }) {
  const setup = await runSetupPages(browser, binary);
  const viewer = await runViewerAndSignIn(browser, binary);
  const quality = await runLiveQualityChecks(browser, binary);
  return {
    failures: [...setup.failures, ...viewer.failures, ...quality],
    warnings: [...setup.warnings, ...viewer.warnings],
  };
}
