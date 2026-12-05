// Bittern recordings wall. One page cursor drives every pane. The server owns
// the minute, the range and the playlist window; this file only plays the HLS
// the server handed it, keeps the readout in step, and re-renders the page
// through the ordinary GET when the cursor settles (ADR 0043, ADR 0044).
(function () {
  "use strict";

  var form = document.getElementById("playback-controls");
  var grid = document.getElementById("playback-grid");
  if (!form || !grid) return;

  var range = document.getElementById("playback-cursor");
  var clock = document.getElementById("playback-clock");
  var stateWord = document.getElementById("playback-transport-state");
  var playButton = document.getElementById("recordings-play");
  var transportRow = document.querySelector(".recordings-transport");
  var degraded = document.getElementById("recordings-degraded");
  if (!clock) return;

  var zoneElement = document.querySelector("[data-recordings-zone]");
  var zone = zoneElement ? zoneElement.getAttribute("data-recordings-zone") || "" : "";
  var zoneSuffix = clock.getAttribute("data-zone-suffix") || "";
  var cursor = number(form.getAttribute("data-playback-cursor"), 0);
  var windowStart = number(grid.getAttribute("data-window-start"), cursor);
  var windowEnd = number(grid.getAttribute("data-window-end"), cursor + 1);
  var players = [];
  var redirecting = false;
  var timeFormatter = makeTimeFormatter(zone);

  var transport = {
    state: "opening",
    base: cursor,
    frozen: cursor,
    startedAt: 0,
    pausedByUser: false,
    scrubbing: false,
    scrubShown: cursor,
    navigated: false,
    timer: null,
  };

  function number(value, fallback) {
    var parsed = Number(value);
    return isFinite(parsed) ? parsed : fallback;
  }

  function makeTimeFormatter(timeZone) {
    var options = {
      hour: "2-digit",
      minute: "2-digit",
      hourCycle: "h23",
    };
    if (timeZone) options.timeZone = timeZone;
    try {
      return new Intl.DateTimeFormat("en-GB", options);
    } catch (error) {
      delete options.timeZone;
      return new Intl.DateTimeFormat("en-GB", options);
    }
  }

  // timeParts is the owner's wall clock for the appliance zone, so a cursor
  // shared by every pane reads the same as the server-rendered readout.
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
    return timeText(epoch) + (zoneSuffix ? " " + zoneSuffix : "");
  }

  function minuteEpoch(epoch) {
    return epoch - (epoch % 60);
  }

  function setStateWord(text) {
    if (!stateWord || stateWord.textContent === text) return;
    stateWord.textContent = text;
  }

  function setPaneState(player, state, text) {
    player.pane.setAttribute("data-playback-state", state);
    if (player.stateLine) {
      if (text) player.stateLine.textContent = text;
      player.stateLine.hidden = state === "playing";
    }
    if (player.showing && state !== "playing") player.showing.hidden = true;
    if (player.video) player.video.hidden = state !== "playing";
  }

  function setPlaying(player) {
    if (player.failed) return;
    setPaneState(player, "playing");
    if (transport.scrubbing && player.showing) {
      player.showing.textContent = "Showing " + timeText(transport.scrubShown) + ".";
      player.showing.hidden = false;
    }
  }

  function showGap(player) {
    player.failed = true;
    var text = player.gapText || "No recording at " + timeText(cursor) + ".";
    setPaneState(player, "gap", text);
    stopPlayer(player);
    settleIfNothingPlays();
  }

  function showUnavailable(player) {
    player.failed = true;
    var name = player.cameraName;
    var text = name
      ? "The recording from " + name + " cannot be shown in this browser."
      : "This recording cannot be shown in this browser.";
    setPaneState(player, "unavailable", text);
    stopPlayer(player);
    settleIfNothingPlays();
  }

  function stopPlayer(player) {
    if (player.hls) {
      player.hls.destroy();
      player.hls = null;
    }
    if (!player.video) return;
    player.video.pause();
    if (!player.usesNative) {
      player.video.removeAttribute("src");
      player.video.load();
    }
  }

  function settleIfNothingPlays() {
    if (!players.length) return;
    for (var index = 0; index < players.length; index += 1) {
      if (!players[index].failed) return;
    }
    if (transport.state === "playing") transport.frozen = currentEpoch();
    stopTicker();
    transport.state = "paused";
    // No pane can play. The panes carry the reason; a transport word would
    // claim a player the page does not have.
    if (stateWord) stateWord.hidden = true;
    if (playButton) {
      playButton.textContent = "Play";
      playButton.hidden = true;
    }
  }

  function currentEpoch() {
    if (transport.state !== "playing") return transport.frozen;
    var elapsed = Math.floor((Date.now() - transport.startedAt) / 1000);
    return Math.min(transport.base + elapsed, windowEnd);
  }

  function renderClock(epoch) {
    if (transport.scrubbing) return;
    var text = readout(epoch);
    clock.textContent = text;
    if (range) {
      range.setAttribute("aria-valuetext", text);
      range.value = String(minuteEpoch(epoch));
    }
    markCurrentHour(timeParts(epoch).hour);
  }

  function markCurrentHour(hour) {
    var cells = document.querySelectorAll("#playback-timeline .playback-hour");
    for (var index = 0; index < cells.length; index += 1) {
      var cell = cells[index];
      if (cell.getAttribute("data-hour") === String(Number(hour))) {
        cell.setAttribute("data-current", "true");
      } else {
        cell.removeAttribute("data-current");
      }
    }
  }

  function startTicker() {
    stopTicker();
    transport.timer = window.setInterval(tick, 1000);
  }

  function stopTicker() {
    if (transport.timer === null) return;
    window.clearInterval(transport.timer);
    transport.timer = null;
  }

  function tick() {
    if (transport.state !== "playing") return;
    var epoch = currentEpoch();
    renderClock(epoch);
    if (epoch >= windowEnd) finishWindow();
  }

  function startTransport() {
    if (transport.pausedByUser || transport.scrubbing || transport.state === "playing") return;
    transport.base = transport.frozen;
    transport.startedAt = Date.now();
    transport.state = "playing";
    setStateWord("Playing");
    if (playButton) {
      playButton.textContent = "Pause";
      playButton.hidden = false;
    }
    startTicker();
    tick();
  }

  function seekTo(player, epoch) {
    if (!player.video || player.failed) return;
    var offset = Math.max(0, epoch - windowStart);
    try {
      player.video.currentTime = offset;
    } catch (error) {
      // The media may not have metadata yet. It seeks on the next ready event.
    }
  }

  function playVideo(player, epoch) {
    if (!player.video || player.failed) return;
    player.video.muted = true;
    player.video.defaultMuted = true;
    player.video.playsInline = true;
    if (transport.pausedByUser) {
      seekTo(player, transport.frozen);
      player.video.pause();
      return;
    }
    seekTo(player, typeof epoch === "number" ? epoch : currentEpoch());
    var play = player.video.play();
    if (play && play.catch) {
      play.catch(function () {
        // A rejected play leaves the pane's state line in place; it is not a
        // recording failure and does not become a false "gap".
      });
    }
  }

  function pauseTransport() {
    if (transport.state === "paused" && transport.pausedByUser) return;
    transport.frozen = minuteEpoch(currentEpoch());
    transport.pausedByUser = true;
    transport.state = "paused";
    stopTicker();
    for (var index = 0; index < players.length; index += 1) {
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
      target.searchParams.set("at", String(minuteEpoch(epoch)));
      window.history.replaceState(window.history.state, "", target.toString());
    } catch (error) {
      // History is best effort; the readout still holds the minute.
    }
  }

  function playTransport() {
    if (transport.frozen >= windowEnd) {
      finishWindow();
      return;
    }
    transport.pausedByUser = false;
    transport.base = transport.frozen;
    transport.startedAt = Date.now();
    transport.state = "playing";
    setStateWord("Playing");
    if (playButton) playButton.textContent = "Pause";
    for (var index = 0; index < players.length; index += 1) {
      playVideo(players[index], transport.frozen);
    }
    startTicker();
    tick();
  }

  function finishWindow() {
    if (transport.navigated) return;
    transport.navigated = true;
    stopTicker();
    transport.state = "paused";
    setStateWord("Paused");
    var target = new URL(window.location.href);
    target.searchParams.set("at", String(windowEnd));
    window.location.assign(target.toString());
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
      hls: null,
      failed: false,
      usesNative: false,
      probing: false,
    };
    pane.setAttribute("data-playback-engine", "none");
    if (!source) {
      showUnavailable(player);
      return player;
    }

    video.muted = true;
    video.defaultMuted = true;
    video.playsInline = true;

    // Desktop Chromium answers "maybe" for native HLS but cannot play it.
    // hls.js wins whenever it is supported; native HLS is the Safari fallback.
    var HlsClass = window.Hls;
    if (HlsClass && HlsClass.isSupported()) {
      // The server already wrote the playlist URL into the video. hls.js takes
      // it over, so the element never fetches the media itself.
      video.removeAttribute("src");
      video.load();
      var hls = new HlsClass({ enableWorker: false });
      player.hls = hls;
      pane.setAttribute("data-playback-engine", "hls");
      hls.attachMedia(video);
      hls.on(HlsClass.Events.MEDIA_ATTACHED, function () {
        hls.loadSource(source);
      });
      hls.on(HlsClass.Events.MANIFEST_PARSED, function () {
        setPlaying(player);
        playVideo(player);
      });
      hls.on(HlsClass.Events.ERROR, function (event, data) {
        if (!data || !data.fatal) return;
        var code = hlsResponseCode(data);
        if (code === 401) {
          signIn();
          return;
        }
        if (code === 404 || code === 502) {
          showGap(player);
          return;
        }
        showUnavailable(player);
      });
      video.addEventListener("playing", function () {
        setPlaying(player);
        startTransport();
      });
      return player;
    }

    var nativeHLS = video.canPlayType("application/vnd.apple.mpegurl") !== "";
    if (!nativeHLS) {
      showUnavailable(player);
      return player;
    }

    player.usesNative = true;
    pane.setAttribute("data-playback-engine", "native");
    video.preload = "auto";
    var ready = function () {
      setPlaying(player);
      playVideo(player);
    };
    video.addEventListener("loadedmetadata", ready, { once: true });
    video.addEventListener("canplay", ready, { once: true });
    video.addEventListener("playing", function () {
      setPlaying(player);
      startTransport();
    });
    video.addEventListener("error", function () {
      var code = video.error ? video.error.code : 0;
      if (code === 4) {
        probeNativeError(player);
        return;
      }
      showUnavailable(player);
    });
    video.load();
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

  function visiblePlayers() {
    return players;
  }

  function resyncPlayers() {
    var epoch = currentEpoch();
    var offset = Math.max(0, epoch - windowStart);
    for (var index = 0; index < players.length; index += 1) {
      var player = players[index];
      if (player.failed || !player.video) continue;
      var video = player.video;
      if (Math.abs(video.currentTime - offset) > 2) {
        try {
          video.currentTime = offset;
        } catch (error) {
          // Not ready yet.
        }
      }
      if (!transport.pausedByUser && video.paused) playVideo(player);
    }
  }

  if (playButton) {
    playButton.addEventListener("click", function () {
      if (transport.state === "playing" || transport.state === "opening") {
        pauseTransport();
      } else {
        playTransport();
      }
    });
  }

  if (range) {
    range.addEventListener("input", function () {
      beginScrub();
      var epoch = number(range.value, cursor);
      var parts = timeParts(epoch);
      var preview = "To " + parts.hour + ":" + parts.minute + (zoneSuffix ? " " + zoneSuffix : "");
      clock.textContent = preview;
      range.setAttribute("aria-valuetext", preview);
      markCurrentHour(parts.hour);
    });
    range.addEventListener("change", function () {
      clearScrubbing();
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
    stopTicker();
    for (var index = 0; index < players.length; index += 1) {
      if (players[index].video) players[index].video.pause();
    }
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
    if (document.hidden) return;
    if (transport.state !== "playing") return;
    renderClock(currentEpoch());
    resyncPlayers();
    if (currentEpoch() >= windowEnd) finishWindow();
  });

  window.addEventListener("pagehide", function () {
    stopTicker();
    for (var index = 0; index < players.length; index += 1) {
      var player = players[index];
      if (player.hls) {
        player.hls.destroy();
        player.hls = null;
      }
    }
  });

  markCurrentHour(timeParts(cursor).hour);
  form.hidden = false;
  if (transportRow) transportRow.hidden = false;
  if (degraded) degraded.hidden = false;
  if (stateWord) stateWord.hidden = false;
  grid.hidden = false;
  Array.prototype.forEach.call(
    document.querySelectorAll("[data-playback-camera]"),
    function (pane) {
      var player = attachPlayer(pane);
      if (player) players.push(player);
    },
  );

  if (!visiblePlayers().length) {
    transport.state = "paused";
    if (stateWord) stateWord.hidden = true;
    if (playButton) playButton.hidden = true;
  } else if (playButton) {
    playButton.hidden = false;
  }
})();
