// Start bitternd for the browser check.
//
// The daemon gets a throwaway config, auth state, and state root, so the check
// never reads or writes the appliance paths. The UI mock serves the documented
// status states and discovery samples; the auth store still uses its real
// setup and login flow.

import { spawn } from "node:child_process";
import { existsSync } from "node:fs";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

export const SETUP_TOKEN = "browser-check-setup-token";
export const ADMIN_PASSWORD = "browser-check-password";

const APPLIANCE_YAML = `schema_version: 1

identity:
  hostname: bittern
  timezone: UTC

network:
  lan0:
    mode: dhcp
    subnet: 192.168.1.0/24
    gateway: 192.168.1.1
  cam0:
    mode: static
    address: 10.77.0.1/24
    dhcp:
      pool_start: 10.77.0.50
      pool_end: 10.77.0.199
      reservation_start: 10.77.0.10
      reservation_end: 10.77.0.49
      gateway: 10.77.0.1
      ntp_server: 10.77.0.1

cameras:
  - id: front_door
    name: Front door
    address: 10.77.0.20
    rtsp_port: 554
    rtsp_path: /stream1
  - id: driveway
    name: Driveway
    address: 10.77.0.21
    rtsp_port: 554
    rtsp_path: /stream2
  - id: side_gate
    name: Side gate
    address: 10.77.0.22
    rtsp_port: 554
    rtsp_path: /stream3
  - id: back_garden
    name: Back garden
    address: 10.77.0.23
    rtsp_port: 554
    rtsp_path: /stream4

storage:
  recording:
    device_role: recording
    retention_days: 14
    free_space_reserve_gb: 50

updates:
  channel: stable

privacy:
  tailscale:
    enabled: false
    camera_subnet_route: false
`;

const SECRETS_YAML = `schema_version: 1
identity:
  id: browser-check
setup_token: ${SETUP_TOKEN}
tls: {}
`;

// The recordings fixture is anchored to the previous UTC day, captured once so
// a run that crosses midnight still asks the same day. The previous day keeps
// the fixture's recorded hours in the past, so the page does not read them as
// outside today when the check runs before 10:30. The recorded hours and the
// gap are fixed relative to that day, so the browser walk never depends on a
// real Frigate, a camera, or the wall clock moving during a case.
const HERE = path.dirname(fileURLToPath(import.meta.url));
const PLAYBACK_FIXTURE_DIR = path.join(HERE, "fixtures", "playback");
export const PLAYBACK_CLOCK = new Date(Date.now() - 24 * 60 * 60 * 1000);
export const PLAYBACK_DAY = PLAYBACK_CLOCK.toISOString().slice(0, 10);
const playbackDayStart = Date.UTC(
  PLAYBACK_CLOCK.getUTCFullYear(),
  PLAYBACK_CLOCK.getUTCMonth(),
  PLAYBACK_CLOCK.getUTCDate(),
) / 1000;
const playbackEpoch = (hour, minute = 0) => playbackDayStart + hour * 3600 + minute * 60;
export const PLAYBACK_PLAY_AT = String(playbackEpoch(10, 30));
export const PLAYBACK_GAP_AT = String(playbackEpoch(9, 30));
export const PLAYBACK_EARLY_AT = String(playbackEpoch(6, 0));
export const PLAYBACK_OLD_DAY = new Date(
  Date.UTC(
    PLAYBACK_CLOCK.getUTCFullYear(),
    PLAYBACK_CLOCK.getUTCMonth(),
    PLAYBACK_CLOCK.getUTCDate() - 30,
  ),
).toISOString().slice(0, 10);

// side_gate answers the day summary but then fails its camera summary, so the
// page can show one pane's unavailable state next to cameras that can play.
// driveway records the first and last hour but not the middle, which is the
// deliberate gap at PLAYBACK_GAP_AT. Every other camera records all three
// hours. A disabled camera is not in liveCameras at all, so it cannot produce
// the unavailable pane; the stub failure is the state the page can render.
const PLAYBACK_CAMERAS = {
  front_door: { hours: { 8: 3600, 9: 3600, 10: 3600 } },
  driveway: { hours: { 8: 3600, 10: 3600 } },
  side_gate: { unavailable: true },
  back_garden: { hours: { 8: 1800, 9: 1800, 10: 1800 } },
};

function playbackSummary(camera) {
  const fixture = PLAYBACK_CAMERAS[camera];
  if (!fixture || fixture.unavailable) {
    return null;
  }
  return [
    {
      day: PLAYBACK_DAY,
      hours: Object.entries(fixture.hours).map(([hour, duration]) => ({
        hour: String(hour).padStart(2, "0"),
        duration,
      })),
    },
  ];
}

function playbackSegmentsFor(camera, after, before) {
  const fixture = PLAYBACK_CAMERAS[camera];
  if (!fixture || fixture.unavailable) {
    return [];
  }
  const segments = [];
  for (const [hour, duration] of Object.entries(fixture.hours)) {
    const start = playbackEpoch(Number(hour));
    const end = start + duration;
    if (start < before && end > after) {
      segments.push({ start_time: start, end_time: end });
    }
  }
  return segments;
}

async function loadPlaybackFixture() {
  const [playlist, init, segment] = await Promise.all([
    readFile(path.join(PLAYBACK_FIXTURE_DIR, "master.m3u8")),
    readFile(path.join(PLAYBACK_FIXTURE_DIR, "init.mp4")),
    readFile(path.join(PLAYBACK_FIXTURE_DIR, "segment-0.m4s")),
  ]);
  return { playlist, init, segment };
}

// A tiny Frigate stand-in for the recordings page and media proxy. It answers
// only the documented endpoints the slice reads, logs every request, and can
// be stopped and started again on the same port for the media-unavailable
// case. It never authenticates and never leaves loopback.
export async function startFrigateStub() {
  const fixtures = await loadPlaybackFixture();
  const requests = [];
  let server = null;
  let port = 0;

  const handler = (request, response) => {
    const url = new URL(request.url, "http://127.0.0.1");
    requests.push({
      method: request.method,
      path: url.pathname,
      query: url.search,
      requestURL: request.url,
    });
    const send = (status, contentType, body) => {
      response.writeHead(status, {
        "Content-Type": contentType,
        "Content-Length": Buffer.byteLength(body),
        "Cache-Control": "no-store",
      });
      response.end(body);
    };
    const json = (value) =>
      send(200, "application/json; charset=utf-8", JSON.stringify(value));

    if (url.pathname === "/api/recordings/summary") {
      json({ [PLAYBACK_DAY]: true });
      return;
    }
    const summaryMatch = url.pathname.match(/^\/api\/([^/]+)\/recordings\/summary$/);
    if (summaryMatch) {
      const camera = decodeURIComponent(summaryMatch[1]);
      const summary = playbackSummary(camera);
      if (summary === null) {
        send(500, "application/json; charset=utf-8", JSON.stringify({ error: "summary failed" }));
        return;
      }
      json(summary);
      return;
    }
    const recordingsMatch = url.pathname.match(/^\/api\/([^/]+)\/recordings$/);
    if (recordingsMatch) {
      const camera = decodeURIComponent(recordingsMatch[1]);
      const after = Number(url.searchParams.get("after"));
      const before = Number(url.searchParams.get("before"));
      json(playbackSegmentsFor(camera, after, before));
      return;
    }
    const vodMatch = url.pathname.match(
      /^\/vod\/([^/]+)\/start\/(\d+)\/end\/(\d+)\/([^/]+)$/,
    );
    if (vodMatch) {
      const file = decodeURIComponent(vodMatch[4]);
      if (file === "master.m3u8" || file === "index.m3u8") {
        send(200, "application/vnd.apple.mpegurl", fixtures.playlist);
        return;
      }
      if (file === "init.mp4") {
        send(200, "video/mp4", fixtures.init);
        return;
      }
      if (/^segment-\d+\.m4s$/.test(file)) {
        send(200, "video/mp4", fixtures.segment);
        return;
      }
    }
    send(404, "text/plain; charset=utf-8", "");
  };

  const listen = () =>
    new Promise((resolve, reject) => {
      server = createServer(handler);
      server.unref();
      server.on("error", reject);
      server.listen(port || 0, "127.0.0.1", () => {
        port = server.address().port;
        resolve();
      });
    });

  const stop = () =>
    new Promise((resolve) => {
      if (!server) {
        resolve();
        return;
      }
      const closing = server;
      server = null;
      closing.close(() => resolve());
    });

  await listen();

  return {
    get url() {
      return `http://127.0.0.1:${port}`;
    },
    get running() {
      return server !== null;
    },
    requests,
    clearRequests() {
      requests.length = 0;
    },
    stop,
    start: listen,
  };
}

// The live view checks get their own daemon with the same fixed four-camera
// inventory, so the wall checks do not depend on the route walk's auth state.
// Two cameras report distinct main and sub profiles so the per-pane quality
// control has a real choice to make; the other two report one stream and must
// say so. The stored profiles survive the version 1 to version 3 migration,
// which is exactly the degradation path ADR 0037 describes.
export const LIVE_APPLIANCE_YAML = APPLIANCE_YAML
  .replace(
    `  - id: front_door
    name: Front door
    address: 10.77.0.20
    rtsp_port: 554
    rtsp_path: /stream1
`,
    `  - id: front_door
    name: Front door
    address: 10.77.0.20
    rtsp_port: 554
    rtsp_path: /stream1
    profiles:
      main:
        profile_token: Profile_1
        rtsp_path: /stream1
      sub:
        profile_token: Profile_2
        rtsp_path: /stream1_sub
`,
  )
  .replace(
    `  - id: driveway
    name: Driveway
    address: 10.77.0.21
    rtsp_port: 554
    rtsp_path: /stream2
`,
    `  - id: driveway
    name: Driveway
    address: 10.77.0.21
    rtsp_port: 554
    rtsp_path: /stream2
    profiles:
      main:
        profile_token: Profile_1
        rtsp_path: /stream2
      sub:
        profile_token: Profile_2
        rtsp_path: /stream2_sub
`,
  );
export const CAMERA_APPLIANCE_YAML = APPLIANCE_YAML;
export const NO_CAMERA_APPLIANCE_YAML = APPLIANCE_YAML.replace(
  /cameras:\n(?:  - .*\n(?:    .*\n)*)+/,
  "cameras: []\n",
);

function freePort() {
  return new Promise((resolve, reject) => {
    const server = net.createServer();
    server.unref();
    server.on("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const address = server.address();
      server.close(() => resolve(address.port));
    });
  });
}

async function waitForServer(baseURL, child, logs) {
  const deadline = Date.now() + 15_000;
  let lastError = "no response";
  while (Date.now() < deadline) {
    if (child.exitCode !== null) {
      throw new Error(
        `bitternd exited with code ${child.exitCode} before the UI was ready:\n${logs.join("")}`,
      );
    }
    try {
      const response = await fetch(`${baseURL}/ui/setup`, { redirect: "manual" });
      if (response.status === 200) {
        return;
      }
      lastError = `GET /ui/setup returned ${response.status}`;
    } catch (error) {
      lastError = error.message;
    }
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  throw new Error(`bitternd did not answer on ${baseURL}: ${lastError}\n${logs.join("")}`);
}

export async function startBitternd({
  binary,
  applianceYAML = APPLIANCE_YAML,
  setupComplete = false,
  frigate = true,
}) {
  if (!existsSync(binary)) {
    throw new Error(
      `bitternd binary not found at ${binary}; run: make ui-browser-check`,
    );
  }

  const root = await mkdtemp(path.join(os.tmpdir(), "bittern-ui-browser-"));
  const stateRoot = path.join(root, "state");
  const configPath = path.join(root, "appliance.yaml");
  const secretsPath = path.join(root, "secrets.yaml");
  const authPath = path.join(stateRoot, "auth.json");
  await mkdir(stateRoot, { recursive: true });
  await writeFile(configPath, applianceYAML, { mode: 0o644 });
  await writeFile(secretsPath, SECRETS_YAML, { mode: 0o600 });
  if (setupComplete) {
    await writeFile(
      path.join(stateRoot, "setup-complete.json"),
      JSON.stringify({ schema_version: 1, setup_complete: true }) + "\n",
      { mode: 0o600 },
    );
  }

  const apiPort = await freePort();
  const uiPort = await freePort();
  const baseURL = `http://127.0.0.1:${uiPort}`;
  const frigateStub = frigate === false ? null : await startFrigateStub();
  const logs = [];

  const args = [
    "--listen",
    `127.0.0.1:${apiPort}`,
    "--ui",
    "--ui-mock",
    "--ui-mock-apply",
    "--ui-insecure-http",
    "--ui-listen",
    `127.0.0.1:${uiPort}`,
    "--config",
    configPath,
    "--state-root",
    stateRoot,
    "--ui-secrets",
    secretsPath,
    "--ui-auth-state",
    authPath,
  ];
  if (frigateStub) {
    args.push("--ui-frigate-url", frigateStub.url);
  }

  const child = spawn(binary, args, {
    env: { ...process.env, TZ: "UTC" },
    stdio: ["ignore", "pipe", "pipe"],
  });
  child.stdout.setEncoding("utf8");
  child.stderr.setEncoding("utf8");
  child.stdout.on("data", (chunk) => logs.push(chunk));
  child.stderr.on("data", (chunk) => logs.push(chunk));

  try {
    await waitForServer(baseURL, child, logs);
  } catch (error) {
    child.kill("SIGKILL");
    if (frigateStub) {
      await frigateStub.stop();
    }
    await rm(root, { recursive: true, force: true });
    throw error;
  }

  return {
    baseURL,
    setupToken: SETUP_TOKEN,
    adminPassword: ADMIN_PASSWORD,
    stateRoot,
    configPath,
    frigate: frigateStub,
    async setApplianceYAML(nextYAML) {
      await writeFile(configPath, nextYAML, { mode: 0o644 });
    },
    async stop() {
      if (child.exitCode === null) {
        child.kill("SIGTERM");
        await new Promise((resolve) => {
          const timer = setTimeout(() => {
            child.kill("SIGKILL");
            resolve();
          }, 5_000);
          child.once("exit", () => {
            clearTimeout(timer);
            resolve();
          });
        });
      }
      if (frigateStub) {
        await frigateStub.stop();
      }
      await rm(root, { recursive: true, force: true });
    },
  };
}
