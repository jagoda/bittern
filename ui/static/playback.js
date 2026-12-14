// Bittern recordings wall. One page cursor drives every pane. The server owns
// the minute, the range and the playlist window; this file only plays the HLS
// the server handed it, keeps the readout in step, and re-renders the page
// through the ordinary GET when the cursor settles (ADR 0043, ADR 0044).
(function () {
  "use strict";

  var OPENING_TIMEOUT = 12000;
  var STALL_TIMEOUT = 10000;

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
  if (!form || !grid) return;

  var reviewLayer = document.getElementById("playback-review");

  var range = document.getElementById("playback-cursor");
  var clock = document.getElementById("playback-clock");
  var timeInput = document.getElementById("playback-time");
  var stateWord = document.getElementById("playback-transport-state");
  var playButton = document.getElementById("recordings-play");
  var transportRow = document.querySelector(".recordings-transport");
  var degraded = document.getElementById("recordings-degraded");
  if (!clock) return;

  var cursor = number(form.getAttribute("data-playback-cursor"), 0);
  var windowStart = number(grid.getAttribute("data-window-start"), cursor);
  var windowEnd = number(grid.getAttribute("data-window-end"), cursor + 1);
  var players = [];
  var redirecting = false;
  var timeFormatter = new Intl.DateTimeFormat("en-GB", {
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  });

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
    if (!timeInput) return;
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

  function showUnavailable(player, message) {
    player.failed = true;
    var name = player.cameraName;
    var text = message || (name
      ? "The recording from " + name + " cannot be shown in this browser."
      : "This recording cannot be shown in this browser.");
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
      showUnavailable(
        player,
        player.cameraName
          ? "The recording from " + player.cameraName + " did not start."
          : "The recording did not start.",
      );
    }, OPENING_TIMEOUT);
  }

  function clearOpeningTimer(player) {
    if (player.openingTimer === null) return;
    window.clearTimeout(player.openingTimer);
    player.openingTimer = null;
  }

  function markOpened(player) {
    if (player.failed || player.opened) return;
    player.opened = true;
    clearOpeningTimer(player);
    setPlaying(player);
  }

  function startProgressWatch(player) {
    stopProgressWatch(player);
    if (!player.video) return;
    player.lastProgress = player.video.currentTime;
    player.progressSince = Date.now();
    player.progressTick = Date.now();
    player.progressTimer = window.setInterval(function () {
      if (player.failed || !player.video) return;
      var now = Date.now();
      var elapsed = now - player.progressTick;
      player.progressTick = now;
      // A suspended or throttled page can jump the wall clock without
      // advancing the video. That is not evidence of a stalled segment, so
      // the window restarts instead of raising a false failure.
      if (elapsed > 3000) {
        player.lastProgress = player.video.currentTime;
        player.progressSince = now;
        return;
      }
      if (player.video.paused || player.video.ended) {
        player.lastProgress = player.video.currentTime;
        player.progressSince = now;
        return;
      }
      if (player.video.currentTime > player.lastProgress + 0.05) {
        player.lastProgress = player.video.currentTime;
        player.progressSince = now;
        return;
      }
      if (now - player.progressSince < STALL_TIMEOUT) return;
      showUnavailable(
        player,
        player.cameraName
          ? "The recording from " + player.cameraName + " stopped playing."
          : "The recording stopped playing.",
      );
    }, 1000);
  }

  function stopProgressWatch(player) {
    if (player.progressTimer === null) return;
    window.clearInterval(player.progressTimer);
    player.progressTimer = null;
  }

  function settleIfNothingPlays() {
    if (!players.length) return;
    for (var index = 0; index < players.length; index += 1) {
      if (!players[index].failed) return;
    }
    if (transport.state === "playing") transport.frozen = currentEpoch();
    stopTicker();
    transport.state = "paused";
    // No pane can play. The panes carry the reason; a transport word or a
    // server-side "cameras can play" band would claim a player the page does
    // not have.
    if (stateWord) stateWord.hidden = true;
    if (degraded) degraded.hidden = true;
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
    markPlayhead(epoch);
  }

  function markPlayhead(epoch) {
    var timeline = document.getElementById("playback-timeline");
    var playhead = document.getElementById("playback-playhead");
    if (!timeline || !playhead) return;
    var start = number(timeline.getAttribute("data-start"), cursor);
    var end = number(timeline.getAttribute("data-end"), start + 1);
    if (end <= start) return;
    var bounded = Math.min(Math.max(epoch, start), end);
    playhead.setAttribute(
      "x",
      String(((bounded - start) / (end - start)) * 100),
    );
  }

  // The review layer has two honest forms, both measured from the rendered
  // rail. At day scale an item of 30 to 40 seconds is about 0.1 to 0.7 CSS
  // pixels wide (ADR 0048), so a band narrower than one CSS pixel is not
  // drawn: the hour that holds it keeps a tick per severity present, each
  // spanning that hour. An hour draws its items' own start and end only when
  // every item in it is at least one CSS pixel wide, which is the hour scale:
  // a rail whose recorded range is an hour, or a few hours on a wide screen.
  // The disclosure lists every item, so the drawing is never the only record.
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
    player.playRequested = true;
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
      showUnavailable(
        player,
        player.cameraName
          ? "The recording from " + player.cameraName + " cannot play."
          : "This recording cannot play.",
      );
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
      showUnavailable(
        player,
        player.cameraName
          ? "The recording from " + player.cameraName + " cannot play."
          : "This recording cannot play.",
      );
      return;
    }
    if (retry && retry.catch) {
      retry.catch(function () {
        showUnavailable(
          player,
          player.cameraName
            ? "The recording from " + player.cameraName + " cannot play."
            : "This recording cannot play.",
        );
      });
    }
  }

  function mediaReady(player) {
    if (player.failed || !player.video) return;
    if (player.video.readyState >= 2) markOpened(player);
    if (player.pendingRetry) retryMutedPlay(player);
  }

  function pauseTransport() {
    if (transport.state === "paused" && transport.pausedByUser) return;
    transport.frozen = minuteEpoch(currentEpoch());
    transport.pausedByUser = true;
    transport.state = "paused";
    stopTicker();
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
      var player = players[index];
      if (!player.failed && !player.opened) startOpeningTimer(player);
      playVideo(player, transport.frozen);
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
      opened: false,
      usesNative: false,
      probing: false,
      openingTimer: null,
      progressTimer: null,
      lastProgress: 0,
      progressSince: 0,
      progressTick: 0,
      playRetryUsed: false,
      pendingRetry: false,
      playRequested: false,
    };
    pane.setAttribute("data-playback-engine", "none");
    if (!source) {
      showUnavailable(player);
      return player;
    }

    video.muted = true;
    video.defaultMuted = true;
    video.playsInline = true;
    video.addEventListener("loadeddata", function () {
      mediaReady(player);
    });
    video.addEventListener("canplay", function () {
      mediaReady(player);
    });
    video.addEventListener("playing", function () {
      markOpened(player);
      startTransport();
      startProgressWatch(player);
    });
    video.addEventListener("error", function () {
      if (player.failed) return;
      var code = video.error ? video.error.code : 0;
      if (player.usesNative && code === 4) {
        probeNativeError(player);
        return;
      }
      showUnavailable(player);
    });
    startOpeningTimer(player);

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
      hls.on(HlsClass.Events.MANIFEST_PARSED, function (event, data) {
        var levels = data && data.levels ? data.levels : hls.levels;
        if (!levels || levels.length === 0) {
          showGap(player);
          return;
        }
        // Parsing a manifest is not a frame. The loading line stays until
        // mediaReady or the playing event proves the video has data.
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
    var nativeStartRequested = false;
    var startNative = function () {
      if (nativeStartRequested || player.failed) return;
      if (player.playRequested || player.pendingRetry) {
        // A resume or the retry path already asked this element to play.
        nativeStartRequested = true;
        return;
      }
      nativeStartRequested = true;
      playVideo(player);
    };
    video.addEventListener("loadedmetadata", startNative);
    video.addEventListener("canplay", startNative);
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
      var preview = "To " + parts.hour + ":" + parts.minute;
      clock.textContent = preview;
      range.setAttribute("aria-valuetext", preview);
      markPlayhead(epoch);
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
      clearOpeningTimer(player);
      stopProgressWatch(player);
      if (player.hls) {
        player.hls.destroy();
        player.hls = null;
      }
    }
  });

  markPlayhead(cursor);
  layoutReview();
  window.addEventListener("resize", layoutReview);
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
