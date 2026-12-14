// Shared recorded-video attach helper for the recordings wall and the events
// list. hls.js is used whenever MSE is available; the browser's native HLS is
// the Safari fallback. The caller owns everything else: play, pause, state
// words and layout. A fatal media answer is mapped to the same three owner
// results on every page: sign in, no recording, or unavailable.
(function () {
  "use strict";

  var redirecting = false;

  function signIn() {
    if (redirecting) return;
    redirecting = true;
    var next = window.location.pathname + window.location.search;
    window.location.assign("/ui/login?next=" + encodeURIComponent(next));
  }

  function responseCode(data) {
    if (!data || !data.response) return 0;
    return Number(data.response.code) || 0;
  }

  // attach wires one video element to the HLS source. It returns a controller
  // with destroy(), and it calls onEngine("hls"|"native"), onReady(),
  // onPlaying(), onGap() or onUnavailable() exactly as the media settles.
  function attach(video, source, handlers) {
    handlers = handlers || {};
    var state = {
      hls: null,
      usesNative: false,
      destroyed: false,
      probing: false,
    };

    function call(name) {
      if (state.destroyed) return;
      if (typeof handlers[name] === "function") handlers[name]();
    }

    function engine(name) {
      if (state.destroyed) return;
      if (typeof handlers.onEngine === "function") handlers.onEngine(name);
    }

    function destroy() {
      if (state.destroyed) return;
      state.destroyed = true;
      if (state.hls) {
        state.hls.destroy();
        state.hls = null;
      }
      if (!video) return;
      video.pause();
      if (!state.usesNative) {
        video.removeAttribute("src");
        video.load();
      }
    }

    function fail(name) {
      if (state.destroyed) return;
      destroy();
      if (typeof handlers[name] === "function") handlers[name]();
    }

    function failForCode(code) {
      if (code === 401) {
        signIn();
        return;
      }
      if (code === 404 || code === 502) {
        fail("onGap");
        return;
      }
      fail("onUnavailable");
    }

    function ready() {
      call("onReady");
    }

    function playing() {
      call("onPlaying");
    }

    if (!source) {
      engine("none");
      fail("onUnavailable");
      return { destroy: destroy };
    }

    video.muted = true;
    video.defaultMuted = true;
    video.playsInline = true;

    // Desktop Chromium answers "maybe" for native HLS but cannot play it.
    // hls.js wins whenever it is supported; native HLS is the Safari fallback.
    var HlsClass = window.Hls;
    if (HlsClass && HlsClass.isSupported()) {
      // The server wrote the playlist URL into the element. hls.js takes it
      // over, so the element never fetches the media itself.
      video.removeAttribute("src");
      video.load();
      var hls = new HlsClass({ enableWorker: false });
      state.hls = hls;
      engine("hls");
      hls.attachMedia(video);
      hls.on(HlsClass.Events.MEDIA_ATTACHED, function () {
        hls.loadSource(source);
      });
      hls.on(HlsClass.Events.MANIFEST_PARSED, ready);
      hls.on(HlsClass.Events.ERROR, function (event, data) {
        if (!data || !data.fatal) return;
        failForCode(responseCode(data));
      });
      video.addEventListener("playing", playing);
      return { destroy: destroy };
    }

    var nativeHLS = video.canPlayType("application/vnd.apple.mpegurl") !== "";
    if (!nativeHLS) {
      fail("onUnavailable");
      return { destroy: destroy };
    }

    state.usesNative = true;
    engine("native");
    video.preload = "auto";
    video.addEventListener("loadedmetadata", ready, { once: true });
    video.addEventListener("canplay", ready, { once: true });
    video.addEventListener("playing", playing);
    video.addEventListener("error", function () {
      var code = video.error ? video.error.code : 0;
      if (code === 4) {
        probeNativeError();
        return;
      }
      fail("onUnavailable");
    });
    video.load();

    // A native HLS element reports a 404 as MEDIA_ERR_SRC_NOT_SUPPORTED, the
    // same code it uses for an unsupported codec. One bounded fetch separates
    // the recording gap from the browser's decoder without retrying the stream.
    function probeNativeError() {
      if (state.probing || state.destroyed) return;
      state.probing = true;
      window
        .fetch(source, {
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
            fail("onGap");
            return;
          }
          fail("onUnavailable");
        })
        .catch(function () {
          fail("onUnavailable");
        });
    }

    return { destroy: destroy };
  }

  window.BitternHLS = { attach: attach };
})();
