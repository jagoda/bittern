// Kiosk admin session expiry: schedule a redirect at the server-authoritative
// deadline and re-check when the tab becomes visible or restored from history.
// The check endpoint never extends the idle deadline. All redirects land on
// the live viewer or sign-in chosen by the server for the current boot state.
(function () {
  "use strict";

  var meta = document.querySelector('meta[name="bittern-kiosk-expires"]');
  var checking = false;
  var timer = null;

  function parseExpiry(value) {
    if (!value) return NaN;
    return Date.parse(value);
  }

  function schedule(value) {
    if (timer !== null) {
      window.clearTimeout(timer);
      timer = null;
    }
    var deadline = parseExpiry(value);
    if (!Number.isFinite(deadline)) return;
    var delay = Math.max(0, deadline - Date.now());
    if (delay > 2147483647) delay = 2147483647;
    timer = window.setTimeout(check, delay);
  }

  function check() {
    if (checking) return;
    checking = true;
    window
      .fetch("/ui/kiosk/session", {
        method: "GET",
        credentials: "same-origin",
        cache: "no-store",
        headers: { Accept: "application/json" },
      })
      .then(function (response) {
        if (!response.ok) throw new Error("session check failed");
        return response.json();
      })
      .then(function (payload) {
        checking = false;
        if (payload.authenticated) {
          schedule(payload.expires_at);
          return;
        }
        var target = payload.redirect || "/ui/live";
        window.location.assign(target);
      })
      .catch(function () {
        checking = false;
        if (timer !== null) window.clearTimeout(timer);
        timer = window.setTimeout(check, 5000);
      });
  }

  if (meta) {
    schedule(meta.getAttribute("content"));

    document.addEventListener("visibilitychange", function () {
      if (document.visibilityState === "visible") check();
    });

    window.addEventListener("pageshow", function (event) {
      if (event.persisted) check();
    });

    document.addEventListener("htmx:afterRequest", function (event) {
      var xhr = event.detail && event.detail.xhr;
      if (!xhr) return;
      var expiry = xhr.getResponseHeader("X-Bittern-Kiosk-Expires");
      if (expiry) schedule(expiry);
    });
  }
})();
