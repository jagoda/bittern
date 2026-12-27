// Start bitternd for the browser check.
//
// The daemon gets a throwaway config, auth state, and state root, so the check
// never reads or writes the appliance paths. The UI mock serves the documented
// status states and discovery samples; the auth store still uses its real
// setup and login flow.

import { execFileSync, spawn } from "node:child_process";
import { existsSync } from "node:fs";
import { mkdir, mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

export const SETUP_TOKEN = "browser-check-setup-token";
export const ADMIN_PASSWORD = "browser-check-password";

const BROWSER_WG_PEER_KEY = "AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI=";
const BROWSER_SSH_KEY =
  "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8g owner@browser-check";

const APPLIANCE_YAML = `schema_version: 7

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

recording:
  mode: continuous
  pre_capture_seconds: 5
  post_capture_seconds: 5

camera_management:
  automatic: true

detection:
  enabled: true
  objects:
    - person

kiosk:
  enabled: true
  idle_timeout: 15m

storage:
  recording:
    mount_point: /var/lib/bittern/media
    drives: []
    retention_days: 14
    free_space_reserve_gb: 50

remote_access:
  wireguard:
    enabled: true
    address: 10.8.0.2/32
    peer_public_key: ${BROWSER_WG_PEER_KEY}
    endpoint: vpn.example.com:51820
    allowed_ips:
      - 10.8.0.0/24
    persistent_keepalive: 25
    preshared_key: false
  ssh:
    enabled: true
    authorized_keys:
      - "${BROWSER_SSH_KEY}"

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

function secretsWithPrivateKey(privateKeyPEM) {
  const indented = privateKeyPEM
    .trimEnd()
    .split("\n")
    .map((line) => `    ${line}`)
    .join("\n");
  return `schema_version: 1
identity:
  id: browser-check
setup_token: ${SETUP_TOKEN}
tls:
  private_key_pem: |
${indented}
`;
}

// The recordings fixture is anchored to the harness clock, captured once so a
// run that crosses midnight still asks the same day. The recorded day is two
// days back, so the default page has to choose it instead of today. Today has
// no footage and is the retained empty-day case. The recorded intervals are
// not whole hours: the one-pane rail case proves the marks are positioned by
// minute rather than by one equal cell per hour.
const HERE = path.dirname(fileURLToPath(import.meta.url));
const PLAYBACK_FIXTURE_DIR = path.join(HERE, "fixtures", "playback");
export const PLAYBACK_ZONE = "Europe/Stockholm";
export const PLAYBACK_CLOCK = new Date();

function zoneParts(date, timeZone) {
  const parts = new Intl.DateTimeFormat("en-CA", {
    timeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hourCycle: "h23",
  }).formatToParts(date);
  const values = {};
  for (const part of parts) {
    if (part.type !== "literal") values[part.type] = part.value;
  }
  return values;
}

function zoneOffsetMilliseconds(date, timeZone) {
  const parts = zoneParts(date, timeZone);
  const asUTC = Date.UTC(
    Number(parts.year),
    Number(parts.month) - 1,
    Number(parts.day),
    Number(parts.hour),
    Number(parts.minute),
    Number(parts.second),
  );
  return asUTC - Math.floor(date.getTime() / 1000) * 1000;
}

function zonedEpoch(year, month, day, hour = 0, minute = 0, timeZone = PLAYBACK_ZONE) {
  const wallTime = Date.UTC(year, month - 1, day, hour, minute, 0);
  let offset = zoneOffsetMilliseconds(new Date(wallTime), timeZone);
  let result = wallTime - offset;
  offset = zoneOffsetMilliseconds(new Date(result), timeZone);
  result = wallTime - offset;
  return Math.floor(result / 1000);
}

const playbackToday = zoneParts(PLAYBACK_CLOCK, PLAYBACK_ZONE);
const playbackRecorded = zoneParts(
  new Date(PLAYBACK_CLOCK.getTime() - 2 * 24 * 3600 * 1000),
  PLAYBACK_ZONE,
);
export const PLAYBACK_DAY = `${playbackToday.year}-${playbackToday.month}-${playbackToday.day}`;
export const PLAYBACK_RECORDED_DAY = `${playbackRecorded.year}-${playbackRecorded.month}-${playbackRecorded.day}`;
const playbackRecordedStart = zonedEpoch(
  Number(playbackRecorded.year),
  Number(playbackRecorded.month),
  Number(playbackRecorded.day),
);
const playbackEpoch = (hour, minute = 0) =>
  zonedEpoch(
    Number(playbackRecorded.year),
    Number(playbackRecorded.month),
    Number(playbackRecorded.day),
    hour,
    minute,
  );
export const PLAYBACK_PLAY_AT = String(playbackEpoch(10, 30));
export const PLAYBACK_GAP_AT = String(playbackEpoch(9, 30));
export const PLAYBACK_EARLY_AT = String(playbackEpoch(6, 0));
export const PLAYBACK_STALL_AT = String(playbackEpoch(10, 15));
export const PLAYBACK_OLD_DAY = new Date(
  Date.UTC(
    Number(playbackToday.year),
    Number(playbackToday.month) - 1,
    Number(playbackToday.day) - 30,
  ),
).toISOString().slice(0, 10);

// side_gate answers the day summary but then fails its camera summary, so the
// page can show one pane's unavailable state next to cameras that can play.
// driveway records 08:00 to 08:45 and 10:00 to 10:45, which is the deliberate
// minute-level gap across 09:30 and the one-pane rail's two unequal spans.
// back_garden stops at 10:30 so the play minute is a gap inside a recorded hour.
// A disabled camera is not in liveCameras at all, so it cannot produce the
// unavailable pane; the stub failure is the state the page can render.
// Segments start three seconds into the wall minute so the media element's
// currentTime is not zero at the selected cursor. The end trim keeps the
// documented gap boundaries exactly on the minute. The 10 second rows are the
// shape a real recording service writes, not one row per hour.
const PLAYBACK_SEGMENT_OFFSET = 3;
const PLAYBACK_SEGMENT_SECONDS = 10;
const PLAYBACK_CAMERAS = {
  front_door: {
    segments: [
      [8, 0, 9, 0],
      [9, 0, 10, 0],
      [10, 0, 11, 0, 6],
    ],
  },
  driveway: {
    segments: [
      [8, 0, 8, 45, 3],
      [10, 0, 10, 45, 3],
    ],
  },
  side_gate: { unavailable: true },
  back_garden: {
    segments: [
      [8, 0, 8, 30, 3],
      [9, 0, 9, 30, 3],
      [10, 0, 10, 30, 3],
    ],
  },
};

// The events fixture is anchored to the same captured day as the recordings
// fixture. One row is an alert with a kept clip, one is a detection whose clip
// was pruned, and one is still in progress on a third camera. The review rows
// are review items, not per-object events, so two rows can carry the same
// camera as long as their windows do not overlap.
export const EVENTS_DAY = PLAYBACK_DAY;
export const EVENTS_EMPTY_DAY = new Date(
  Date.UTC(
    PLAYBACK_CLOCK.getUTCFullYear(),
    PLAYBACK_CLOCK.getUTCMonth(),
    PLAYBACK_CLOCK.getUTCDate() - 1,
  ),
).toISOString().slice(0, 10);
export const EVENTS_ALERT_AT = playbackEpoch(10, 30) + 5;
const EVENTS_REVIEW = [
  {
    id: "review-front-door-alert",
    camera: "front_door",
    start_time: EVENTS_ALERT_AT,
    end_time: playbackEpoch(10, 31) + 20,
    severity: "alert",
    objects: ["person"],
    sub_labels: ["delivery"],
    detections: ["event-front-door-alert"],
  },
  {
    id: "review-driveway-detection",
    camera: "driveway",
    start_time: playbackEpoch(9, 10),
    end_time: playbackEpoch(9, 11),
    severity: "detection",
    objects: ["car"],
    sub_labels: [],
    detections: ["event-driveway-detection"],
  },
  {
    id: "review-side-gate-progress",
    camera: "side_gate",
    start_time: playbackEpoch(11, 45),
    end_time: null,
    severity: "detection",
    objects: ["person"],
    sub_labels: [],
    detections: ["event-side-gate-progress"],
  },
];
const EVENTS_CLIPS = {
  "event-front-door-alert": true,
  "event-driveway-detection": false,
  "event-side-gate-progress": false,
};

function eventsReviewRows(after, before, cameras) {
  return EVENTS_REVIEW.filter(
    (item) =>
      item.start_time < before &&
      (item.end_time === null || item.end_time > after) &&
      (cameras.length === 0 || cameras.includes(item.camera)),
  ).map((item) => ({
    id: item.id,
    camera: item.camera,
    start_time: item.start_time,
    end_time: item.end_time,
    severity: item.severity,
    thumb_path: `/media/frigate/clips/review/thumb-${item.id}.webp`,
    has_been_reviewed: false,
    data: {
      detections: item.detections,
      objects: item.objects,
      sub_labels: item.sub_labels,
      zones: [],
      audio: [],
    },
  }));
}

function eventsClipRows(after, before, cameras) {
  return EVENTS_REVIEW.filter(
    (item) =>
      item.start_time > after &&
      item.start_time < before &&
      (cameras.length === 0 || cameras.includes(item.camera)),
  ).map((item) => ({
    id: item.detections[0],
    camera: item.camera,
    start_time: item.start_time,
    label: item.objects[0] ?? "object",
    has_clip: EVENTS_CLIPS[item.detections[0]] === true,
  }));
}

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
  for (const [startHour, startMinute, endHour, endMinute, endTrim = 0] of fixture.segments) {
    const start = playbackEpoch(startHour, startMinute) + PLAYBACK_SEGMENT_OFFSET;
    const end = playbackEpoch(endHour, endMinute) + PLAYBACK_SEGMENT_OFFSET - endTrim;
    for (let segmentStart = start; segmentStart < end; segmentStart += PLAYBACK_SEGMENT_SECONDS) {
      const segmentEnd = Math.min(segmentStart + PLAYBACK_SEGMENT_SECONDS, end);
      if (segmentStart < before && segmentEnd > after) {
        segments.push({ start_time: segmentStart, end_time: segmentEnd });
      }
    }
  }
  return segments;
}

const EVENTS_FIXTURE_DIR = path.join(HERE, "fixtures", "events");

async function loadPlaybackFixture() {
  const segmentNames = Array.from(
    { length: 8 },
    (_, index) => `seg-${index + 1}-v1-a1-x3.m4s`,
  );
  const [master, index, init, thumb, ...segments] = await Promise.all([
    readFile(path.join(PLAYBACK_FIXTURE_DIR, "master.m3u8")),
    readFile(path.join(PLAYBACK_FIXTURE_DIR, "index-v1-a1.m3u8")),
    readFile(path.join(PLAYBACK_FIXTURE_DIR, "init.mp4")),
    readFile(path.join(EVENTS_FIXTURE_DIR, "thumb.jpg")),
    ...segmentNames.map((name) => readFile(path.join(PLAYBACK_FIXTURE_DIR, name))),
  ]);
  return { master, index, init, segments, thumb };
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
      json({ [PLAYBACK_RECORDED_DAY]: true });
      return;
    }
    if (url.pathname === "/api/review") {
      const after = Number(url.searchParams.get("after"));
      const before = Number(url.searchParams.get("before"));
      if (!Number.isFinite(after) || !Number.isFinite(before) || before <= after) {
        send(400, "application/json; charset=utf-8", JSON.stringify({ error: "bounded window required" }));
        return;
      }
      const cameras = (url.searchParams.get("cameras") ?? "")
        .split(",")
        .filter(Boolean);
      json(eventsReviewRows(after, before, cameras));
      return;
    }
    if (url.pathname === "/api/events") {
      const after = Number(url.searchParams.get("after"));
      const before = Number(url.searchParams.get("before"));
      if (!Number.isFinite(after) || !Number.isFinite(before) || before <= after) {
        send(400, "application/json; charset=utf-8", JSON.stringify({ error: "bounded window required" }));
        return;
      }
      const cameras = (url.searchParams.get("cameras") ?? "")
        .split(",")
        .filter(Boolean);
      json(eventsClipRows(after, before, cameras));
      return;
    }
    if (url.pathname.startsWith("/clips/review/")) {
      send(200, "image/jpeg", fixtures.thumb);
      return;
    }
    const summaryMatch = url.pathname.match(/^\/api\/([^/]+)\/recordings\/summary$/);
    if (summaryMatch) {
      const camera = decodeURIComponent(summaryMatch[1]);
      const fixture = PLAYBACK_CAMERAS[camera];
      if (!fixture || fixture.unavailable) {
        send(500, "application/json; charset=utf-8", JSON.stringify({ error: "summary failed" }));
        return;
      }
      json([{ day: PLAYBACK_RECORDED_DAY, hours: [] }]);
      return;
    }
    const recordingsMatch = url.pathname.match(/^\/api\/([^/]+)\/recordings$/);
    if (recordingsMatch) {
      const camera = decodeURIComponent(recordingsMatch[1]);
      const fixture = PLAYBACK_CAMERAS[camera];
      if (!fixture) {
        send(500, "application/json; charset=utf-8", JSON.stringify({ error: "recordings failed" }));
        return;
      }
      const after = Number(url.searchParams.get("after"));
      const before = Number(url.searchParams.get("before"));
      // The unavailable camera fails on the recorded day, where a degraded
      // pane belongs, and is merely empty on today, so the retained empty-day
      // case is not promoted to a whole-page media failure.
      if (fixture.unavailable && after === playbackRecordedStart) {
        send(500, "application/json; charset=utf-8", JSON.stringify({ error: "recordings failed" }));
        return;
      }
      json(playbackSegmentsFor(camera, after, before));
      return;
    }
    const vodMatch = url.pathname.match(
      /^\/vod\/([^/]+)\/start\/(\d+)\/end\/(\d+)\/([^/]+)$/,
    );
    if (vodMatch) {
      const file = decodeURIComponent(vodMatch[4]);
      const windowStart = Number(vodMatch[2]);
      const windowEnd = Number(vodMatch[3]);
      // Only the playlist that begins at the stall minute is delayed. Later
      // windows can contain that minute by coincidence and must still play.
      const stalled =
        windowStart <= Number(PLAYBACK_STALL_AT) &&
        Number(PLAYBACK_STALL_AT) - windowStart < 30;
      if (file === "master.m3u8") {
        send(200, "application/vnd.apple.mpegurl", fixtures.master);
        return;
      }
      if (/^index(?:-v1(?:-a1)?)?\.m3u8$/.test(file)) {
        send(200, "application/vnd.apple.mpegurl", fixtures.index);
        return;
      }
      if (stalled && /^(?:init\.mp4|init-v1(?:-a1)?(?:-x3)?\.mp4)$/.test(file)) {
        const timer = setTimeout(() => send(200, "video/mp4", fixtures.init), 20_000);
        timer.unref();
        return;
      }
      if (/^(?:init\.mp4|init-v1(?:-a1)?(?:-x3)?\.mp4)$/.test(file)) {
        send(200, "video/mp4", fixtures.init);
        return;
      }
      const segmentMatch = file.match(/^seg-(\d+)-v1(?:-a1)?(?:-x3)?\.m4s$/);
      if (segmentMatch) {
        const index = Math.min(
          Math.max(Number(segmentMatch[1]) - 1, 0),
          fixtures.segments.length - 1,
        );
        if (stalled && index === 0) {
          const timer = setTimeout(() => send(200, "video/mp4", fixtures.segments[index]), 20_000);
          timer.unref();
          return;
        }
        send(200, "video/mp4", fixtures.segments[index]);
        return;
      }
      if (/^segment-\d+\.m4s$/.test(file)) {
        send(200, "video/mp4", fixtures.segments[0]);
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
// The two-camera appliance is the live fixture without the two cameras only
// the four-camera fixture uses. The recordings wall check runs on it so the
// spare cells and the layout picker are the wall a two-camera owner sees.
export const TWO_CAMERA_APPLIANCE_YAML = LIVE_APPLIANCE_YAML
  .replace(
    `  - id: side_gate
    name: Side gate
    address: 10.77.0.22
    rtsp_port: 554
    rtsp_path: /stream3
`,
    "",
  )
  .replace(
    `  - id: back_garden
    name: Back garden
    address: 10.77.0.23
    rtsp_port: 554
    rtsp_path: /stream4
`,
    "",
  );
// One camera with a distinct sub profile is the kiosk's boot layout: the
// automatic one-pane wall must pick sub instead of decoding the main stream.
export const ONE_CAMERA_PROFILES_APPLIANCE_YAML = APPLIANCE_YAML.replace(
  `cameras:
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
`,
  `cameras:
  - id: front_door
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
);
export const ONE_CAMERA_ONE_STREAM_APPLIANCE_YAML = ONE_CAMERA_PROFILES_APPLIANCE_YAML.replace(
  `    profiles:
      main:
        profile_token: Profile_1
        rtsp_path: /stream1
      sub:
        profile_token: Profile_2
        rtsp_path: /stream1_sub
`,
  "",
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
  kiosk = false,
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
  const sshHostKeyDir = path.join(root, "ssh-host-keys");
  await mkdir(stateRoot, { recursive: true });
  await mkdir(sshHostKeyDir, { recursive: true });
  await writeFile(
    path.join(sshHostKeyDir, "ssh_host_ed25519_key.pub"),
    `${BROWSER_SSH_KEY}\n`,
    { mode: 0o644 },
  );
  await writeFile(configPath, applianceYAML, { mode: 0o644 });
  let secretsText = SECRETS_YAML;
  let certificatePath = null;
  let kioskPort = null;
  if (kiosk) {
    const tlsDir = path.join(root, "tls");
    await mkdir(tlsDir, { recursive: true });
    certificatePath = path.join(tlsDir, "server.crt");
    const keyPath = path.join(tlsDir, "server.key");
    try {
      execFileSync(
        "openssl",
        [
          "req",
          "-x509",
          "-newkey",
          "rsa:2048",
          "-nodes",
          "-keyout",
          keyPath,
          "-out",
          certificatePath,
          "-days",
          "1",
          "-subj",
          "/CN=bittern",
        ],
        { stdio: "ignore" },
      );
    } catch (error) {
      throw new Error(
        `kiosk browser check needs openssl to create a throwaway TLS certificate: ${error.message}`,
      );
    }
    secretsText = secretsWithPrivateKey(await readFile(keyPath, "utf8"));
    kioskPort = await freePort();
  }
  await writeFile(secretsPath, secretsText, { mode: 0o600 });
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
    "--ssh-host-key-dir",
    sshHostKeyDir,
  ];
  if (frigateStub) {
    args.push("--ui-frigate-url", frigateStub.url);
  }
  if (kiosk) {
    args.push(
      "--ui-certificate",
      certificatePath,
      "--kiosk-listen",
      `127.0.0.1:${kioskPort}`,
    );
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
    kioskURL: kiosk ? `https://127.0.0.1:${kioskPort}` : null,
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
