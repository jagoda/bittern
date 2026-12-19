// Bittern recordings wall. One page cursor drives every pane. The server owns
// the minute, the range and the playlist window; this file only plays the HLS
// the server handed it and derives the clock from the media element's own
// position. The transport word follows media events, never the click that
// asked for them (ADR 0043, ADR 0044).
(function () {
  "use strict";

  var OPENING_TIMEOUT = 12000;
  var STALL_TIMEOUT = 10000;
  var PLAYBACK_RATES = [1, 1.5, 2];
  // The picture can starve while the media clock, driven by the audio track,
  // keeps running at 1x. Below three presented frames per second over a four
  // second window, the pane says so instead of claiming to play.
  var STARVE_WINDOW = 4000;
  var STARVE_FPS = 3;

  // The recordings day is the viewer's local day. Before a player starts, make
  // sure the server rendered this day with the browser's own IANA zone and with
  // explicit local-midnight instants. The zone comes from Intl, never from a
  // new appliance setting; the cookie only carries it back to the server.
  var zoneElement = document.querySelector("[data-recordings-zone]");
  if (zoneElement && window.BitternTime && window.BitternTime.zone) {
    if (reloadForViewerDay(zoneElement, window.BitternTime)) return;
  }

  var form = document.getElementById("playback-controls");
  var grid = document.getElementById("playback-grid");
  if (!grid) return;
  var overlay = document.querySelector("[data-live-overlay-panel]");

  // The camera chooser is live's form: a camera glyph over the native select.
  // With script running a change is the submit, so the no-JavaScript "Use this
  // camera" button is hidden and the pane overlay stays one glyph tall. Without
  // script the button remains the submit path.
  Array.prototype.forEach.call(
    document.querySelectorAll("[data-live-camera-form]"),
    function (cameraForm) {
      Array.prototype.forEach.call(
        cameraForm.querySelectorAll("[data-live-inline-hide]"),
        function (control) {
          control.hidden = true;
        },
      );
      var select = cameraForm.querySelector("[data-live-camera-select]");
      if (!select) return;
      select.addEventListener("change", function () {
        cameraForm.submit();
      });
    },
  );

  if (!form) {
    // Every visible pane is empty, so there is no rail or transport, but the
    // wall still carries live's placeholders and camera choosers. The forms are
    // the no-JavaScript path, so showing the wall is all this script does.
    grid.hidden = false;
    if (overlay) overlay.hidden = false;
    return;
  }

  var reviewLayer = document.getElementById("playback-review");

  var range = document.getElementById("playback-cursor");
  var clock = document.getElementById("playback-clock");
  var timeInput = document.getElementById("playback-time");
  var stateWord = document.getElementById("playback-transport-state");
  var playButton = document.getElementById("recordings-play");
  var speedSelect = document.getElementById("recordings-speed");
  var speedField = speedSelect ? speedSelect.closest(".playback-speed-field") : null;
  var transportRow = document.querySelector(".recordings-transport");
  var degraded = document.getElementById("recordings-degraded");
  var problem = document.getElementById("playback-problem");
  var backLink = document.getElementById("recordings-back");
  var forwardLink = document.getElementById("recordings-forward");
  if (!clock) return;

  var cursor = number(form.getAttribute("data-playback-cursor"), 0);
  var windowEnd = number(grid.getAttribute("data-playback-window-end"), cursor + 1);
  var players = [];
  var redirecting = false;
  var timeFormatter = new Intl.DateTimeFormat("en-GB", {
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  });

  var transport = {
    state: "opening",
    frozen: cursor,
    pausedByUser: false,
    scrubbing: false,
    scrubShown: cursor,
    ended: false,
    speed: 1,
  };

  function number(value, fallback) {
    var parsed = Number(value);
    return isFinite(parsed) ? parsed : fallback;
  }

  function validPlaybackRate(value) {
    var parsed = Number(value);
    if (!isFinite(parsed) || parsed <= 0) return 1;
    for (var index = 0; index < PLAYBACK_RATES.length; index += 1) {
      if (Math.abs(PLAYBACK_RATES[index] - parsed) < 0.001) return PLAYBACK_RATES[index];
    }
    return 1;
  }

  // applyPlaybackRate sets the native media rate without touching currentTime.
  // Changing speed is the media element's own operation, so the timeline keeps
  // running and the readout stays tied to the same media position. Pitch stays
  // preserved where the browser supports it, including when a camera has audio.
  function applyPlaybackRate(player) {
    if (!player || !player.video) return;
    var rate = validPlaybackRate(transport.speed);
    try {
      player.video.defaultPlaybackRate = rate;
      if (player.video.playbackRate !== rate) player.video.playbackRate = rate;
    } catch (error) {
      // A browser that refuses a rate keeps its default 1x playback.
    }
    try {
      if ("preservesPitch" in player.video) player.video.preservesPitch = true;
      else if ("webkitPreservesPitch" in player.video) player.video.webkitPreservesPitch = true;
      else if ("mozPreservesPitch" in player.video) player.video.mozPreservesPitch = true;
    } catch (error) {
      // Pitch preservation is best effort; the playback rate still applies.
    }
  }

  function applyPlaybackRates() {
    for (var index = 0; index < players.length; index += 1) {
      applyPlaybackRate(players[index]);
    }
  }

  function setPlaybackSpeed(value) {
    var rate = validPlaybackRate(value);
    transport.speed = rate;
    if (speedSelect) speedSelect.value = String(rate);
    applyPlaybackRates();
  }

  // reloadForViewerDay returns true when it has started a navigation. The
  // server owns the day's data, so a zone or boundary mismatch is a reload,
  // not a silent relabel.
  function reloadForViewerDay(element, bitternTime) {
    var url = new URL(window.location.href);
    var serverZone = element.getAttribute("data-recordings-zone") || "";
    var serverLocal = element.getAttribute("data-recordings-zone-local") === "true";
    var dayValue = url.searchParams.get("day") || "";
    var at = Number(url.searchParams.get("at"));
    var start = Number(url.searchParams.get("start"));
    var hasAt = isFinite(at) && at > 0;
    var hasStart = isFinite(start) && start > 0;
    // A bare recordings URL asks the server for the newest retained day with
    // footage. Do not turn it into today's explicit day, which would hide that
    // landing rule. Only refresh the same URL once the viewer zone is known.
    if (!dayValue && !hasAt && !hasStart) {
      if (serverLocal && serverZone === bitternTime.zone) return false;
      window.location.replace(url.toString());
      return true;
    }
    var target = new Date();
    if (hasAt) {
      target = new Date(at * 1000);
    } else if (/^\d{4}-\d{2}-\d{2}$/.test(dayValue)) {
      var parts = dayValue.split("-");
      target = new Date(Number(parts[0]), Number(parts[1]) - 1, Number(parts[2]), 12);
    } else if (hasStart) {
      target = new Date(start * 1000);
    }
    var bounds = bitternTime.localDay(target);
    if (
      serverLocal &&
      serverZone === bitternTime.zone &&
      dayValue === bounds.day &&
      start === bounds.start &&
      Number(url.searchParams.get("end")) === bounds.end
    ) {
      return false;
    }
    url.searchParams.set("day", bounds.day);
    url.searchParams.set("start", String(bounds.start));
    url.searchParams.set("end", String(bounds.end));
    window.location.replace(url.toString());
    return true;
  }

  // timeParts is the viewer's local wall clock, the same zone the server used
  // for this day's explicit boundaries.
  function timeParts(epoch) {
    var parts = timeFormatter.formatToParts(new Date(epoch * 1000));
    var hour = "";
    var minute = "";
    for (var index = 0; index < parts.length; index += 1) {
      if (parts[index].type === "hour") hour = parts[index].value;
      if (parts[index].type === "minute") minute = parts[index].value;
    }
    if (hour === "24") hour = "00";
    return { hour: hour, minute: minute };
  }

  function timeText(epoch) {
    var parts = timeParts(epoch);
    return parts.hour + ":" + parts.minute;
  }

  function readout(epoch) {
    return timeText(epoch);
  }

  function syncTimeEntry(epoch) {
    if (!timeInput || document.activeElement === timeInput) return;
    var parts = timeParts(epoch);
    timeInput.value = parts.hour + ":" + parts.minute;
  }

  function minuteEpoch(epoch) {
    return epoch - (epoch % 60);
  }

  function setStateWord(text) {
    if (!stateWord || stateWord.textContent === text) return;
    stateWord.textContent = text;
  }

  function showProblem(text) {
    if (!problem) return;
    problem.textContent = text;
    problem.hidden = false;
  }

  function clearProblem() {
    if (!problem) return;
    problem.textContent = "";
    problem.hidden = true;
  }

  function setPaneState(player, state, text) {
    var keepsPicture = state === "playing" || state === "waiting" || state === "ended";
    player.pane.setAttribute("data-playback-state", state);
    if (player.stateLine) {
      if (text) player.stateLine.textContent = text;
      player.stateLine.hidden = keepsPicture;
    }
    if (player.video) player.video.hidden = !keepsPicture;
    if (!player.showing) return;
    if (state === "waiting") {
      player.showing.textContent = "Waiting for the recording.";
      player.showing.hidden = false;
    } else if (state === "ended") {
      player.showing.textContent = "The recording ends here.";
      player.showing.hidden = false;
    } else if (state === "playing") {
      player.showing.hidden = true;
    } else {
      player.showing.hidden = true;
    }
  }

  function setPlaying(player) {
    if (player.failed) return;
    player.opened = true;
    setPaneState(player, "playing");
    if (transport.scrubbing && player.showing) {
      player.showing.textContent = "Showing " + timeText(transport.scrubShown) + ".";
      player.showing.hidden = false;
    }
  }

  function setWaiting(player) {
    if (player.failed || transport.pausedByUser) return;
    setPaneState(player, "waiting");
    if (player === leader()) setStateWord("Waiting for the recording");
  }

  function showGap(player) {
    player.failed = true;
    player.failureKind = "gap";
    var text = player.gapText || "No recording at " + timeText(cursor) + ".";
    setPaneState(player, "gap", text);
    stopPlayer(player);
    settleIfNothingPlays();
  }

  function showUnavailable(player, message) {
    if (!player.failureLogged) {
      player.failureLogged = true;
      reportPlaybackDiagnostic(player, "unavailable", 0);
    }
    player.failed = true;
    player.failureKind = "unavailable";
    var name = player.cameraName;
    var text = message || (name
      ? "The recording from " + name + " cannot be shown in this browser."
      : "This recording cannot be shown in this browser.");
    setPaneState(player, "unavailable", text);
    stopPlayer(player);
    settleIfNothingPlays();
  }

  function showPlaybackFailure(player) {
    if (player.failed) return;
    if (!player.failureLogged) {
      player.failureLogged = true;
      reportPlaybackDiagnostic(player, "play-failed", 0);
    }
    player.failed = true;
    player.failureKind = "play";
    var name = player.cameraName;
    var text = name
      ? "The browser could not start the recording from " + name + "."
      : "The browser could not start the recording.";
    player.failureText = text;
    setPaneState(player, "unavailable", text);
    stopPlayer(player);
    settleIfNothingPlays();
  }

  function stopPlayer(player) {
    clearOpeningTimer(player);
    stopProgressWatch(player);
    player.pendingRetry = false;
    if (player.hls) {
      player.hls.destroy();
      player.hls = null;
    }
    if (!player.video) return;
    if (
      player.frameRequest &&
      typeof player.video.cancelVideoFrameCallback === "function"
    ) {
      player.video.cancelVideoFrameCallback(player.frameRequest);
    }
    player.frameRequest = 0;
    player.video.pause();
    if (!player.usesNative) {
      player.video.removeAttribute("src");
      player.video.load();
    }
  }

  function startOpeningTimer(player) {
    clearOpeningTimer(player);
    player.openingTimer = window.setTimeout(function () {
      player.openingTimer = null;
      if (player.failed || player.opened) return;
      showPlaybackFailure(player);
    }, OPENING_TIMEOUT);
  }

  function clearOpeningTimer(player) {
    if (player.openingTimer === null) return;
    window.clearTimeout(player.openingTimer);
    player.openingTimer = null;
  }

  // watchFrames records the media time and count of frames the compositor
  // actually presented. The media clock can run ahead of it: currentTime is
  // driven by the audio track while a starved decoder delivers almost no
  // picture. The readout and the starvation test use this count when the
  // browser exposes it, so a healthy picture is never accused from a broken
  // decoder counter.
  function watchFrames(player) {
    var video = player.video;
    if (!video || typeof video.requestVideoFrameCallback !== "function") return;
    function onFrame(now, metadata) {
      if (player.failed || !player.video) return;
      player.rvfcFrames += 1;
      if (metadata) {
        // A frame the compositor presents before a seek completes still
        // belongs to the old position; the readout must not fall back to it.
        if (isFinite(metadata.mediaTime) && !player.seekPending) {
          player.presentedMediaTime = metadata.mediaTime;
          player.rvfcMediaTimeSeen = true;
        }
      }
      if (typeof player.video.requestVideoFrameCallback === "function") {
        player.frameRequest = player.video.requestVideoFrameCallback(onFrame);
      }
    }
    try {
      player.frameRequest = video.requestVideoFrameCallback(onFrame);
      player.rvfcSupported = true;
    } catch (error) {
      player.rvfcSupported = false;
    }
  }

  // framesPresented counts presented frames, not decoded frames. Some Safari
  // and Firefox builds expose getVideoPlaybackQuality().totalVideoFrames but
  // leave it at zero, and on Chromium it counts frames the decoder produced
  // even when the compositor cannot present them. requestVideoFrameCallback is
  // the only cross-browser presentation counter, so it wins when present; the
  // quality counter stays the fallback for browsers without rVFC, and when
  // neither exists the frame test stays off rather than guessing.
  function framesPresented(player) {
    if (!player.video) return null;
    if (player.rvfcSupported) return player.rvfcFrames;
    var video = player.video;
    if (typeof video.getVideoPlaybackQuality === "function") {
      try {
        var quality = video.getVideoPlaybackQuality();
        if (quality && isFinite(quality.totalVideoFrames)) {
          return quality.totalVideoFrames;
        }
      } catch (error) {
        return null;
      }
    }
    return null;
  }

  function roundDiagnostic(value, places) {
    var factor = Math.pow(10, places);
    var parsed = Number(value);
    if (!isFinite(parsed)) return 0;
    return Math.round(parsed * factor) / factor;
  }

  // mediaNetworkSummary names the recent recorded media requests without a
  // URL, query or credential, so the console diagnostic stays safe to paste.
  function mediaNetworkSummary(player) {
    var requests = [];
    try {
      if (
        !window.performance ||
        typeof window.performance.getEntriesByType !== "function"
      ) {
        return null;
      }
      var resources = window.performance.getEntriesByType("resource");
      for (var index = 0; index < resources.length; index += 1) {
        var entry = resources[index];
        var name = entry && entry.name ? String(entry.name) : "";
        if (name.indexOf("/ui/recordings/media/") === -1) continue;
        var path = name.split("?")[0];
        try {
          path = new URL(name, window.location.href).pathname;
        } catch (error) {
          // Keep the query-free string when URL parsing is unavailable.
        }
        if (player.mediaPathPrefix && path.indexOf(player.mediaPathPrefix) !== 0) continue;
        requests.push({
          file: path.substring(path.lastIndexOf("/") + 1),
          ms: roundDiagnostic(entry.duration, 0),
          waitMs: roundDiagnostic(
            Math.max(0, (entry.responseStart || 0) - (entry.requestStart || 0)),
            0,
          ),
          bytes: roundDiagnostic(
            entry.transferSize || entry.encodedBodySize || 0,
            0,
          ),
        });
      }
    } catch (error) {
      return null;
    }
    var slowest = 0;
    var totalBytes = 0;
    for (var count = 0; count < requests.length; count += 1) {
      if (requests[count].ms > slowest) slowest = requests[count].ms;
      totalBytes += requests[count].bytes;
    }
    return {
      requests: requests.length,
      slowestMs: slowest,
      totalBytes: totalBytes,
      recent: requests.slice(-4),
    };
  }

  function codecFamily(codecs) {
    var value = String(codecs || "").toLowerCase();
    if (
      value.indexOf("hev1") !== -1 ||
      value.indexOf("hvc1") !== -1 ||
      value.indexOf("hevc") !== -1
    ) {
      return "hevc";
    }
    if (value.indexOf("avc1") !== -1 || value.indexOf("avc3") !== -1) {
      return "h264";
    }
    if (value.indexOf("av01") !== -1) return "av1";
    return "";
  }

  // playbackDiagnostic is the non-secret fact set for an owner report: what
  // the browser is decoding, what it claims to present, and how the media
  // arrived. It carries no URL, query, credential, host or user name.
  function playbackDiagnostic(player, reason, rate) {
    var video = player.video || {};
    var quality = null;
    try {
      if (typeof video.getVideoPlaybackQuality === "function") {
        quality = video.getVideoPlaybackQuality();
      }
    } catch (error) {
      quality = null;
    }
    return {
      reason: reason,
      engine: player.usesNative ? "native-hls" : player.hls ? "hls.js" : "none",
      codecs: player.codecs || "",
      codecFamily: codecFamily(player.codecs),
      bitrate: player.bitrate || 0,
      width: video.videoWidth || 0,
      height: video.videoHeight || 0,
      readyState: video.readyState || 0,
      hlsError: player.lastHlsError || "",
      codecError: player.codecError || "",
      mediaError: video.error ? video.error.code : 0,
      currentTime: roundDiagnostic(video.currentTime, 2),
      presentedMediaTime: roundDiagnostic(player.presentedMediaTime, 2),
      playbackRate: roundDiagnostic(video.playbackRate, 2),
      observedFps: roundDiagnostic(rate, 1),
      rvfcFrames: player.rvfcSupported ? player.rvfcFrames : null,
      totalVideoFrames:
        quality && isFinite(quality.totalVideoFrames)
          ? quality.totalVideoFrames
          : null,
      droppedVideoFrames:
        quality && isFinite(quality.droppedVideoFrames)
          ? quality.droppedVideoFrames
          : null,
      bufferedAhead: roundDiagnostic(bufferedAhead(video), 1),
      network: mediaNetworkSummary(player),
    };
  }

  function reportPlaybackDiagnostic(player, reason, rate) {
    if (!window.console || typeof window.console.info !== "function") return;
    try {
      var diagnostic = playbackDiagnostic(player, reason, rate);
      window.console.info(
        "[bittern recordings] " + JSON.stringify(diagnostic),
      );
    } catch (error) {
      // Diagnostics are best effort and never change playback behavior.
    }
  }

  function starveText(rate) {
    if (rate < 0.5) {
      return (
        "The recording is playing but the picture is not keeping up: " +
        "under 1 frame per second."
      );
    }
    var rounded = rate < 10 ? Math.round(rate * 10) / 10 : Math.round(rate);
    var frames = rounded === 1 ? "1 frame" : rounded + " frames";
    return (
      "The recording is playing but the picture is not keeping up: about " +
      frames +
      " per second."
    );
  }

  function markStarved(player, rate) {
    var wasStarved = player.starved;
    player.starved = true;
    if (!wasStarved) reportPlaybackDiagnostic(player, "starved", rate);
    if (player.showing) {
      player.showing.textContent = starveText(rate);
      player.showing.hidden = false;
    }
    if (transport.state === "playing") setStateWord("Picture not keeping up");
  }

  function clearStarved(player) {
    if (!player.starved) return;
    player.starved = false;
    if (player.showing && !transport.scrubbing) {
      player.showing.textContent = "";
      player.showing.hidden = true;
    }
    if (transport.state !== "playing") return;
    // A buffering player owns the waiting word, not this test.
    if (player.video && player.video.readyState < 3) return;
    for (var index = 0; index < players.length; index += 1) {
      if (players[index].starved) return;
    }
    setStateWord("Playing");
  }

  function bufferedAhead(video) {
    var position = video.currentTime;
    for (var index = 0; index < video.buffered.length; index += 1) {
      if (
        video.buffered.start(index) <= position + 0.25 &&
        video.buffered.end(index) > position
      ) {
        return video.buffered.end(index) - position;
      }
    }
    return 0;
  }

  function resetProgress(player, now) {
    var position = player.video ? player.video.currentTime : player.lastProgress;
    player.lastProgress = position;
    player.progressSince = now;
    player.lastFrames = null;
    player.starveSince = 0;
    player.starveFrames = 0;
    player.starveClockStart = position;
  }

  function startProgressWatch(player) {
    if (!player.video) return;
    // A repeated playing event is not evidence that frames moved. Keep the
    // existing stall and starve windows; only the samples reset them.
    if (player.progressTimer !== null) return;
    player.lastProgress = player.video.currentTime;
    player.progressSince = Date.now();
    player.progressTick = Date.now();
    player.lastFrames = null;
    player.starveSince = 0;
    player.starveFrames = 0;
    player.starveClockStart = player.video.currentTime;
    if (player.presentedMediaTime === null) {
      player.presentedMediaTime = player.video.currentTime;
    }
    player.progressTimer = window.setInterval(function () {
      if (player.failed || !player.video) return;
      var now = Date.now();
      var elapsed = now - player.progressTick;
      player.progressTick = now;
      // A suspended or throttled page can jump the wall clock without
      // advancing the video. That is not evidence of a stalled segment, so
      // the window restarts instead of raising a false failure.
      if (elapsed > 3000 || document.hidden) {
        resetProgress(player, now);
        return;
      }
      if (player.video.paused || player.video.ended) {
        clearStarved(player);
        resetProgress(player, now);
        return;
      }
      var position = player.video.currentTime;
      var frames = framesPresented(player);
      var frameDelta = 0;
      if (frames !== null) {
        if (player.lastFrames === null) {
          player.lastFrames = frames;
        } else if (frames > player.lastFrames) {
          frameDelta = frames - player.lastFrames;
          player.lastFrames = frames;
          // Without a presented-frame timestamp the sample position is the
          // last frame the page can prove was presented; it never advances
          // between frame increases.
          if (!player.rvfcMediaTimeSeen) player.presentedMediaTime = position;
        } else if (frames < player.lastFrames) {
          player.lastFrames = frames;
        }
      }
      if (position > player.lastProgress + 0.05) {
        player.lastProgress = position;
        player.progressSince = now;
      }
      if (now - player.progressSince >= STALL_TIMEOUT) {
        player.failed = true;
        player.failureKind = "play";
        var name = player.cameraName;
        var stoppedText = name
          ? "The recording from " + name + " stopped playing at " +
            timeText(playerEpoch(player)) + "."
          : "The recording stopped playing at " +
            timeText(playerEpoch(player)) + ".";
        player.failureText = stoppedText;
        setPaneState(player, "unavailable", stoppedText);
        stopPlayer(player);
        settleIfNothingPlays();
        return;
      }
      // Not a stall yet; the picture test below decides the other way a
      // recording can stop moving.
      if (frames === null) return;
      // No segments arriving is a buffering stall, named by the waiting state
      // and the stall timer. A starved picture is the other case: the data is
      // here, the media clock runs, and the frames do not reach the screen.
      if (player.video.readyState < 3 && bufferedAhead(player.video) < 1) {
        player.starveSince = 0;
        player.starveFrames = 0;
        player.starveClockStart = position;
        clearStarved(player);
        return;
      }
      if (player.starveSince === 0) {
        player.starveSince = now;
        player.starveFrames = 0;
        player.starveClockStart = position;
        return;
      }
      player.starveFrames += frameDelta;
      var span = now - player.starveSince;
      if (span < STARVE_WINDOW) return;
      var rate = player.starveFrames / (span / 1000);
      var clockMoved = position - player.starveClockStart;
      // The media clock is running but the picture is not. A slow but honest
      // stream (a camera below three frames per second) is not accused.
      if (clockMoved > (span / 1000) * 0.5 && rate < STARVE_FPS) {
        markStarved(player, rate);
      } else {
        clearStarved(player);
      }
      player.starveSince = now;
      player.starveFrames = 0;
      player.starveClockStart = position;
    }, 1000);
  }

  function stopProgressWatch(player) {
    if (player.progressTimer === null) return;
    window.clearInterval(player.progressTimer);
    player.progressTimer = null;
  }

  function leader() {
    var index;
    var player;
    for (index = 0; index < players.length; index += 1) {
      player = players[index];
      if (
        !player.failed &&
        player.opened &&
        player.video &&
        !player.video.paused &&
        !player.video.ended
      ) {
        return player;
      }
    }
    for (index = 0; index < players.length; index += 1) {
      player = players[index];
      if (!player.failed && player.opened && player.video) return player;
    }
    return null;
  }

  // currentEpoch is the leader media element's wall clock. There is no second
  // cursor: the loaded segment's start plus the last presented frame is the
  // one clock when the browser reports frames, and currentTime is the fallback
  // when it does not. A media clock that runs without the picture cannot move
  // the readout.
  function playerEpoch(player) {
    if (!player.video) return player.mediaStart;
    var presented = player.presentedMediaTime;
    if (presented === null || !isFinite(presented)) {
      return player.mediaStart + player.video.currentTime;
    }
    return player.mediaStart + presented;
  }

  function currentEpoch() {
    var player = leader();
    if (player) return playerEpoch(player);
    return transport.frozen;
  }

  function setSeekLink(link, epoch) {
    if (!link) return;
    try {
      var url = new URL(link.getAttribute("href"), window.location.href);
      url.searchParams.set("at", String(minuteEpoch(epoch)));
      link.setAttribute("href", url.pathname + url.search);
    } catch (error) {
      // History is best effort; the server render still holds a usable minute.
    }
  }

  function updateSeekLinks(epoch) {
    setSeekLink(backLink, epoch - 60);
    setSeekLink(forwardLink, epoch + 60);
  }

  function renderClock(epoch) {
    if (transport.scrubbing) return;
    var text = readout(epoch);
    clock.textContent = text;
    if (range) {
      var minimum = number(range.min, epoch);
      var maximum = number(range.max, epoch);
      var bounded = Math.min(Math.max(epoch, minimum), maximum);
      range.setAttribute("aria-valuetext", text);
      range.value = String(minuteEpoch(bounded));
    }
    syncTimeEntry(epoch);
    updateSeekLinks(epoch);
  }

  // The review track has two honest forms, both measured against the rendered
  // rail. At day scale an item of 30 to 40 seconds is about 0.1 to 0.7 CSS
  // pixels wide (ADR 0047), so a band narrower than one CSS pixel is not drawn:
  // the hour that holds it keeps a tick per severity present, each spanning
  // that hour. An hour draws its items' own start and end only when every item
  // in it is at least one CSS pixel wide, which is the hour scale: a rail whose
  // recorded range is an hour, or a few hours on a wide screen. The details
  // disclosure lists every item, so the drawing is never the only record.
  function layoutReview() {
    if (!reviewLayer) return;
    var railStart = number(reviewLayer.getAttribute("data-review-start"), 0);
    var railEnd = number(reviewLayer.getAttribute("data-review-end"), 0);
    var span = railEnd - railStart;
    var width = reviewLayer.clientWidth;
    if (!(span > 0) || !(width > 0)) return;
    var bands = reviewLayer.querySelectorAll(".playback-review-band");
    var cells = reviewLayer.querySelectorAll(".playback-review-hour");
    var aggregate = {};
    var index;
    for (index = 0; index < bands.length; index += 1) {
      var at = number(bands[index].getAttribute("data-start"), 0);
      var to = number(bands[index].getAttribute("data-end"), at);
      var hour = bands[index].getAttribute("data-hour") || "";
      if (!(to > at)) {
        bands[index].hidden = true;
        continue;
      }
      if (((to - at) / span) * width < 1) aggregate[hour] = true;
    }
    for (index = 0; index < bands.length; index += 1) {
      var band = bands[index];
      if (aggregate[band.getAttribute("data-hour") || ""]) {
        band.hidden = true;
        continue;
      }
      var bandStart = number(band.getAttribute("data-start"), railStart);
      var bandEnd = number(band.getAttribute("data-end"), bandStart);
      band.hidden = false;
      band.style.left = ((bandStart - railStart) / span) * width + "px";
      band.style.width = ((bandEnd - bandStart) / span) * width + "px";
    }
    for (index = 0; index < cells.length; index += 1) {
      var cell = cells[index];
      var cellHour = cell.getAttribute("data-hour") || "";
      var ticks = cell.querySelectorAll(".playback-review-tick");
      var hoursMode = aggregate[cellHour] === true;
      for (var tickIndex = 0; tickIndex < ticks.length; tickIndex += 1) {
        ticks[tickIndex].hidden = !hoursMode;
      }
      cell.setAttribute("data-review-mode", hoursMode ? "hours" : "bands");
    }
  }

  function seekPlayer(player, epoch) {
    if (!player.video || player.failed) return;
    var offset = Math.max(0, epoch - player.mediaStart);
    var duration = player.video.duration;
    if (isFinite(duration) && duration > 0 && offset > duration) {
      offset = Math.max(0, duration - 0.25);
    }
    try {
      player.video.currentTime = offset;
      player.seekPending = true;
      // The requested position is the best the page can prove until a frame at
      // it presents. It is a position, never a running clock.
      player.presentedMediaTime = player.video.currentTime;
      player.lastFrames = null;
      player.starveSince = 0;
      player.starveFrames = 0;
      player.starveClockStart = player.video.currentTime;
    } catch (error) {
      // The media may not have metadata yet. It seeks on the next ready event.
    }
  }

  function playVideo(player, epoch) {
    if (!player.video || player.failed) return;
    player.video.muted = true;
    player.video.defaultMuted = true;
    player.video.playsInline = true;
    applyPlaybackRate(player);
    if (transport.pausedByUser) {
      seekPlayer(player, transport.frozen);
      player.video.pause();
      return;
    }
    seekPlayer(player, typeof epoch === "number" ? epoch : currentEpoch());
    var play;
    try {
      play = player.video.play();
    } catch (error) {
      handlePlayRejection(player);
      return;
    }
    if (play && play.catch) {
      play.catch(function () {
        handlePlayRejection(player);
      });
    }
  }

  function handlePlayRejection(player) {
    if (player.failed) return;
    if (player.playRetryUsed) {
      showPlaybackFailure(player);
      return;
    }
    player.playRetryUsed = true;
    player.pendingRetry = true;
    if (!player.video) return;
    if (player.video.readyState >= 2) retryMutedPlay(player);
  }

  function retryMutedPlay(player) {
    if (player.failed || !player.pendingRetry || !player.video) return;
    player.pendingRetry = false;
    player.video.muted = true;
    player.video.defaultMuted = true;
    var retry;
    try {
      retry = player.video.play();
    } catch (error) {
      showPlaybackFailure(player);
      return;
    }
    if (retry && retry.catch) {
      retry.catch(function () {
        showPlaybackFailure(player);
      });
    }
  }

  function mediaReady(player) {
    if (player.failed || !player.video) return;
    applyPlaybackRate(player);
    if (player.pendingRetry) retryMutedPlay(player);
  }

  function settleIfNothingPlays() {
    if (!players.length) return;
    var failure = null;
    for (var index = 0; index < players.length; index += 1) {
      if (!players[index].failed) return;
      if (!failure && players[index].failureKind === "play") failure = players[index];
    }
    transport.state = "paused";
    if (failure) {
      setStateWord("Cannot play");
      showProblem(
        (failure.failureText || "The browser could not start the recording.") +
          " Open the next minute, or play again.",
      );
    } else if (stateWord) {
      stateWord.hidden = true;
    }
    if (degraded) degraded.hidden = true;
    if (speedField) speedField.hidden = true;
    if (playButton) {
      playButton.textContent = "Play";
      playButton.hidden = false;
    }
  }

  function onPlaying(player) {
    if (!player.video) return;
    applyPlaybackRate(player);
    clearOpeningTimer(player);
    player.opened = true;
    if (transport.scrubbing) {
      player.video.pause();
      return;
    }
    // The picture becomes a keyboard target only once it has a real frame.
    // While it is loading, the transport button is the keyboard path and the
    // loading line is not a control the video can hide behind.
    player.video.setAttribute("tabindex", "0");
    if (transport.pausedByUser) {
      player.video.pause();
      return;
    }
    clearProblem();
    setPlaying(player);
    transport.state = "playing";
    transport.ended = false;
    setStateWord("Playing");
    if (playButton) {
      playButton.textContent = "Pause";
      playButton.hidden = false;
    }
    startProgressWatch(player);
    renderClock(currentEpoch());
  }

  function onWaiting(player) {
    if (!player.video || player.failed) return;
    if (transport.pausedByUser || player.video.paused || player.video.ended) return;
    // A waiting event during the first load is the opening state the panel
    // already renders. Only a picture that has started can stall.
    if (!player.opened) return;
    setWaiting(player);
  }

  function onEnded(player) {
    if (!player.video || player.failed) return;
    player.ended = true;
    var another = false;
    for (var index = 0; index < players.length; index += 1) {
      var candidate = players[index];
      if (
        candidate !== player &&
        !candidate.failed &&
        candidate.video &&
        !candidate.video.paused &&
        !candidate.video.ended
      ) {
        another = true;
        break;
      }
    }
    setPaneState(player, "ended");
    if (another) return;
    transport.state = "paused";
    transport.frozen = minuteEpoch(playerEpoch(player));
    setStateWord("End of recording");
    if (playButton) {
      playButton.textContent = "Play";
      playButton.hidden = false;
    }
    renderClock(transport.frozen);
  }

  function handleError(player) {
    if (!player.video || player.failed) return;
    var code = player.video.error ? player.video.error.code : 0;
    if (player.usesNative && code === 4) {
      probeNativeError(player);
      return;
    }
    showUnavailable(player);
  }

  function pauseTransport() {
    if (transport.state === "paused" && transport.pausedByUser) return;
    // Keep the exact media instant for resume. The URL and readout are still
    // minute-granular, but pausing must not rewind the picture to the minute
    // start when the owner continues.
    transport.frozen = currentEpoch();
    transport.pausedByUser = true;
    transport.state = "paused";
    for (var index = 0; index < players.length; index += 1) {
      clearOpeningTimer(players[index]);
      if (players[index].video) players[index].video.pause();
    }
    setStateWord("Paused");
    if (playButton) playButton.textContent = "Play";
    renderClock(transport.frozen);
    syncURL(transport.frozen);
  }

  function syncURL(epoch) {
    var day = form.getAttribute("data-playback-day");
    if (!day) return;
    try {
      var target = new URL(window.location.href);
      target.searchParams.set("day", day);
      target.searchParams.set("start", form.getAttribute("data-playback-start") || "");
      target.searchParams.set("end", form.getAttribute("data-playback-end") || "");
      target.searchParams.set("at", String(minuteEpoch(epoch)));
      window.history.replaceState(window.history.state, "", target.toString());
    } catch (error) {
      // History is best effort; the readout still holds the minute.
    }
  }

  function playTransport() {
    if (transport.frozen >= windowEnd && !transport.ended) {
      // The loaded window is over. Replay from the requested minute rather than
      // asking the media element for a position it no longer has.
      transport.frozen = cursor;
    }
    var target = transport.ended ? cursor : transport.frozen;
    transport.pausedByUser = false;
    transport.ended = false;
    transport.state = "opening";
    clearProblem();
    setStateWord("Opening");
    if (playButton) {
      playButton.textContent = "Pause";
      playButton.hidden = false;
    }
    for (var index = 0; index < players.length; index += 1) {
      var player = players[index];
      if (player.failed) continue;
      startOpeningTimer(player);
      playVideo(player, target);
    }
  }

  function togglePlayback() {
    if (transport.state === "playing" || transport.state === "opening") {
      pauseTransport();
    } else {
      playTransport();
    }
  }

  function signIn() {
    if (redirecting) return;
    redirecting = true;
    var next = window.location.pathname + window.location.search;
    window.location.assign("/ui/login?next=" + encodeURIComponent(next));
  }

  function hlsResponseCode(data) {
    if (!data || !data.response) return 0;
    return Number(data.response.code) || 0;
  }

  // Native HLS is the Safari path. canPlayType alone is not enough: desktop
  // Chromium answers "maybe" for the MIME type but cannot decode HLS, so the
  // Apple platform is part of the decision. hls.js is the fallback for every
  // MSE browser that is not Safari.
  function canPlayNativeHLS(video) {
    var vendor = navigator.vendor || "";
    var userAgent = navigator.userAgent || "";
    var apple = vendor === "Apple Computer, Inc." || /iPad|iPhone|iPod/.test(userAgent);
    return apple && video.canPlayType("application/vnd.apple.mpegurl") !== "";
  }

  function attachPlayer(pane) {
    var video = pane.querySelector("video");
    if (!video) return null;
    var source = video.getAttribute("src") || video.currentSrc;
    var nameElement = pane.querySelector(".playback-camera-name");
    var player = {
      pane: pane,
      video: video,
      stateLine: pane.querySelector("[data-playback-state-text]"),
      showing: pane.querySelector("[data-playback-showing]"),
      gapText: pane.getAttribute("data-playback-gap") || "",
      cameraName: nameElement ? nameElement.textContent.trim() : "",
      source: source,
      mediaStart: number(pane.getAttribute("data-playback-media-start"), cursor),
      hls: null,
      failed: false,
      failureKind: "",
      opened: false,
      ended: false,
      usesNative: false,
      probing: false,
      openingTimer: null,
      progressTimer: null,
      lastProgress: 0,
      progressSince: 0,
      progressTick: 0,
      lastFrames: null,
      rvfcSupported: false,
      rvfcFrames: 0,
      rvfcMediaTimeSeen: false,
      frameRequest: 0,
      presentedMediaTime: null,
      seekPending: false,
      mediaPathPrefix: "",
      codecs: "",
      bitrate: 0,
      lastHlsError: "",
      codecError: "",
      failureLogged: false,
      starveSince: 0,
      starveFrames: 0,
      starveClockStart: 0,
      starved: false,
      playRetryUsed: false,
      pendingRetry: false,
    };
    pane.setAttribute("data-playback-engine", "none");
    try {
      player.mediaPathPrefix = new URL(source, window.location.href).pathname.replace(
        /[^/]*$/,
        "",
      );
    } catch (error) {
      player.mediaPathPrefix = "";
    }
    if (!source) {
      showUnavailable(player);
      return player;
    }

    video.muted = true;
    video.defaultMuted = true;
    video.playsInline = true;
    video.draggable = false;
    applyPlaybackRate(player);
    watchFrames(player);
    video.addEventListener("loadeddata", function () {
      mediaReady(player);
    });
    video.addEventListener("canplay", function () {
      mediaReady(player);
    });
    video.addEventListener("playing", function () {
      onPlaying(player);
    });
    video.addEventListener("waiting", function () {
      onWaiting(player);
    });
    video.addEventListener("stalled", function () {
      onWaiting(player);
    });
    video.addEventListener("timeupdate", function () {
      if (transport.scrubbing || transport.pausedByUser) return;
      if (player === leader()) renderClock(currentEpoch());
    });
    video.addEventListener("seeked", function () {
      if (player.failed || !player.video) return;
      player.seekPending = false;
      player.presentedMediaTime = player.video.currentTime;
      var actual = player.mediaStart + player.video.currentTime;
      if (player === leader()) renderClock(actual);
      if (Math.abs(actual - cursor) > 2 && player.showing) {
        player.showing.textContent = "Showing " + timeText(actual) + ".";
        player.showing.hidden = false;
      }
    });
    video.addEventListener("ended", function () {
      onEnded(player);
    });
    video.addEventListener("error", function () {
      handleError(player);
    });
    pane.addEventListener("click", function (event) {
      if (event.target.closest("a, button, input, select, textarea")) return;
      event.preventDefault();
      togglePlayback();
    });
    video.addEventListener("keydown", function (event) {
      if (event.key !== " " && event.key !== "Enter") return;
      event.preventDefault();
      togglePlayback();
    });
    video.addEventListener("dragstart", function (event) {
      event.preventDefault();
    });
    startOpeningTimer(player);

    if (canPlayNativeHLS(video)) {
      player.usesNative = true;
      pane.setAttribute("data-playback-engine", "native");
      video.preload = "auto";
      var nativeStartRequested = false;
      var startNative = function () {
        if (nativeStartRequested || player.failed) return;
        nativeStartRequested = true;
        seekPlayer(player, cursor);
        playVideo(player, cursor);
      };
      video.addEventListener("loadedmetadata", startNative);
      video.addEventListener("canplay", startNative);
      video.load();
      return player;
    }

    var HlsClass = window.Hls;
    if (HlsClass && HlsClass.isSupported()) {
      // The server already wrote the playlist URL into the video. hls.js takes
      // it over, so the element never fetches the media itself.
      video.removeAttribute("src");
      video.load();
      // The recordings playlist is VOD. Keep the forward buffer bounded, drop
      // played media so a long session cannot grow memory without limit, and
      // cap a future multi-level master to the pane's displayed size. Changing
      // playback rate never seeks; the native media timeline keeps running.
      var hls = new HlsClass({
        enableWorker: false,
        maxBufferLength: 30,
        maxBufferSize: 60 * 1000 * 1000,
        backBufferLength: 10,
        capLevelToPlayerSize: true,
      });
      player.hls = hls;
      pane.setAttribute("data-playback-engine", "hls");
      hls.attachMedia(video);
      hls.on(HlsClass.Events.MEDIA_ATTACHED, function () {
        hls.loadSource(source);
      });
      hls.on(HlsClass.Events.MANIFEST_PARSED, function (event, data) {
        var levels = data && data.levels ? data.levels : hls.levels;
        if (!levels || levels.length === 0) {
          showGap(player);
          return;
        }
        var level = levels[0];
        if (level) {
          var codecs = level.videoCodec || (level.attrs && level.attrs.CODECS) || "";
          if (
            level.audioCodec &&
            codecs.indexOf(level.audioCodec) === -1
          ) {
            codecs = codecs ? codecs + "," + level.audioCodec : level.audioCodec;
          }
          player.codecs = codecs;
          player.bitrate = Number(level.bitrate) || 0;
        }
        seekPlayer(player, cursor);
        playVideo(player, cursor);
      });
      hls.on(HlsClass.Events.ERROR, function (event, data) {
        if (!data) return;
        if (data.details) player.lastHlsError = String(data.details);
        if (!data.fatal) return;
        var code = hlsResponseCode(data);
        if (code === 401) {
          signIn();
          return;
        }
        if (code === 404 || code === 502) {
          showGap(player);
          return;
        }
        if (
          data.reason &&
          (data.details === "manifestIncompatibleCodecsError" ||
            data.details === "bufferAddCodecError" ||
            data.details === "bufferIncompatibleCodecsError")
        ) {
          player.codecError = String(data.reason);
        }
        showUnavailable(player);
      });
      return player;
    }

    showUnavailable(player);
    return player;
  }

  // A native HLS element reports a 404 as MEDIA_ERR_SRC_NOT_SUPPORTED, the
  // same code it uses for an unsupported codec. One bounded fetch separates
  // the recording gap from the browser's decoder without retrying the stream.
  function probeNativeError(player) {
    if (player.probing || player.failed) return;
    player.probing = true;
    window
      .fetch(player.source, {
        credentials: "same-origin",
        cache: "no-store",
        headers: { Accept: "application/vnd.apple.mpegurl" },
      })
      .then(function (response) {
        if (response.status === 401) {
          signIn();
          return;
        }
        if (response.status === 404 || response.status === 502) {
          showGap(player);
          return;
        }
        showUnavailable(player);
      })
      .catch(function () {
        showUnavailable(player);
      });
  }

  var dayForm = document.getElementById("playback-day-form");
  if (dayForm) {
    dayForm.addEventListener("submit", function () {
      var select = document.getElementById("playback-day");
      var option = select && select.options[select.selectedIndex];
      if (!option) return;
      var dayStart = option.getAttribute("data-start");
      var dayEnd = option.getAttribute("data-end");
      if (!dayStart || !dayEnd) return;
      appendHidden(dayForm, "start", dayStart);
      appendHidden(dayForm, "end", dayEnd);
    });
  }

  function appendHidden(owner, name, value) {
    var input = owner.querySelector('input[type="hidden"][name="' + name + '"]');
    if (!input) {
      input = document.createElement("input");
      input.type = "hidden";
      input.name = name;
      owner.appendChild(input);
    }
    input.value = value;
  }

  if (playButton) {
    playButton.addEventListener("click", togglePlayback);
  }

  if (speedSelect) {
    // Every new recording view starts at 1x; the chosen speed is transient page
    // state, like the open minute, and never changes the media timeline.
    speedSelect.value = "1";
    speedSelect.addEventListener("change", function () {
      setPlaybackSpeed(speedSelect.value);
    });
  }

  if (range) {
    range.addEventListener("input", function () {
      beginScrub();
      var epoch = number(range.value, cursor);
      var parts = timeParts(epoch);
      var preview = "To " + parts.hour + ":" + parts.minute;
      clock.textContent = preview;
      range.setAttribute("aria-valuetext", preview);
      syncTimeEntry(epoch);
    });
    range.addEventListener("change", function () {
      clearScrubbing();
      syncTimeEntry(number(range.value, cursor));
      // The browser's ordinary GET carries day and at. The server owns the new
      // minute and the new playlist window.
      form.submit();
    });
  }

  // The picture keeps the last settled minute while the rail is held, so each
  // pane says which minute it still shows until the new page loads (PB3).
  function beginScrub() {
    if (transport.scrubbing) return;
    transport.scrubbing = true;
    transport.scrubShown = currentEpoch();
    transport.frozen = minuteEpoch(transport.scrubShown);
    transport.state = "paused";
    for (var index = 0; index < players.length; index += 1) {
      if (players[index].video) players[index].video.pause();
    }
    setStateWord("Scrubbing");
    if (playButton) playButton.textContent = "Play";
    showScrubbing();
  }

  function showScrubbing() {
    if (transport.state !== "playing" && transport.state !== "paused") return;
    var text = "Showing " + timeText(transport.scrubShown) + ".";
    for (var index = 0; index < players.length; index += 1) {
      var player = players[index];
      if (!player.showing || player.failed || !player.video) continue;
      player.showing.textContent = text;
      player.showing.hidden = false;
    }
  }

  function clearScrubbing() {
    transport.scrubbing = false;
    for (var index = 0; index < players.length; index += 1) {
      if (players[index].showing) players[index].showing.hidden = true;
    }
  }

  document.addEventListener("visibilitychange", function () {
    if (document.hidden || transport.state !== "playing") return;
    renderClock(currentEpoch());
    if (transport.pausedByUser) return;
    for (var index = 0; index < players.length; index += 1) {
      var player = players[index];
      if (!player.failed && player.opened && player.video && player.video.paused) {
        playVideo(player, currentEpoch());
      }
    }
  });

  window.addEventListener("pagehide", function () {
    for (var index = 0; index < players.length; index += 1) {
      var player = players[index];
      clearOpeningTimer(player);
      stopProgressWatch(player);
      if (player.hls) {
        player.hls.destroy();
        player.hls = null;
      }
    }
  });

  form.hidden = false;
  if (transportRow) transportRow.hidden = false;
  if (degraded) degraded.hidden = false;
  if (stateWord) stateWord.hidden = false;
  grid.hidden = false;
  if (overlay) overlay.hidden = false;
  // Measure only after the form and rail are visible; a hidden form has no
  // width, and a band positioned from zero would never paint.
  layoutReview();
  window.addEventListener("resize", layoutReview);
  Array.prototype.forEach.call(
    document.querySelectorAll("[data-playback-camera]"),
    function (pane) {
      // A slot beyond the layout stays in the DOM and keeps its camera, but it
      // must not open an HLS session the owner cannot see.
      if (pane.hidden) return;
      var player = attachPlayer(pane);
      if (player) players.push(player);
    },
  );

  if (!players.length) {
    transport.state = "paused";
    if (stateWord) stateWord.hidden = true;
    if (speedField) speedField.hidden = true;
    if (playButton) playButton.hidden = true;
  } else if (playButton) {
    playButton.hidden = false;
  }
})();
