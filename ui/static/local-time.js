// Bittern browser time. UTC stays in every datetime attribute, in the API, in
// appliance.yaml, and in logs or exports. This file changes only the visible
// text of a shared <time data-local-time> element to the viewer's browser zone.
//
// The zone comes from Intl, never from a new appliance setting, so a viewer
// travelling to another time zone sees their own clock without reconfiguring
// the appliance. A browser without Intl keeps the server's visible UTC text.
(function () {
  "use strict";

  var COOKIE = "bittern_ui_time_zone";
  var zone = "";
  try {
    zone = String(new Intl.DateTimeFormat().resolvedOptions().timeZone || "").trim();
  } catch (error) {
    zone = "";
  }
  if (zone) setZoneCookie(zone);

  function setZoneCookie(value) {
    var secure = window.location.protocol === "https:" ? "; Secure" : "";
    document.cookie =
      COOKIE +
      "=" +
      encodeURIComponent(value) +
      "; Path=/ui; Max-Age=31536000; SameSite=Lax" +
      secure;
  }

  // localDay is the viewer's local calendar day as explicit instants. A local
  // day is not always 24 hours: the Date constructor follows the IANA rules,
  // including a 23 or 25 hour daylight-saving day.
  function localDay(value) {
    var date = value instanceof Date ? value : new Date();
    var start = new Date(date.getFullYear(), date.getMonth(), date.getDate());
    var end = new Date(date.getFullYear(), date.getMonth(), date.getDate() + 1);
    return {
      day: dateKey(start),
      start: Math.floor(start.getTime() / 1000),
      end: Math.floor(end.getTime() / 1000),
    };
  }

  function dateKey(date) {
    return (
      String(date.getFullYear()).padStart(4, "0") +
      "-" +
      String(date.getMonth() + 1).padStart(2, "0") +
      "-" +
      String(date.getDate()).padStart(2, "0")
    );
  }

  function format(value, mode) {
    if (!zone) return "";
    var options = {
      day: "numeric",
      month: mode === "long" ? "long" : "short",
      year: "numeric",
      hour: "2-digit",
      minute: "2-digit",
      hourCycle: "h23",
      timeZone: zone,
      timeZoneName: "short",
    };
    if (mode === "time") {
      options = {
        hour: "2-digit",
        minute: "2-digit",
        hourCycle: "h23",
        timeZone: zone,
      };
    }
    try {
      return new Intl.DateTimeFormat("en-GB", options).format(value);
    } catch (error) {
      return "";
    }
  }

  function renderTime(element) {
    if (!zone) return;
    var value = element.getAttribute("datetime");
    if (!value || element.getAttribute("data-local-time-rendered") === value) return;
    var date = new Date(value);
    if (isNaN(date.getTime())) return;
    var text = format(date, element.getAttribute("data-local-time-format"));
    if (!text) return;
    element.textContent = text;
    element.setAttribute("data-local-time-rendered", value);
  }

  function renderNote(note) {
    if (!zone) return;
    var text = "Times are shown in your local time (" + zone + ").";
    if (note.textContent !== text) note.textContent = text;
  }

  function render(root) {
    var scope = root && root.querySelectorAll ? root : document;
    Array.prototype.forEach.call(
      scope.querySelectorAll("time[data-local-time]"),
      renderTime,
    );
    Array.prototype.forEach.call(
      scope.querySelectorAll("[data-local-time-zone]"),
      renderNote,
    );
  }

  function renderAll() {
    render(document);
  }

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", renderAll);
  } else {
    renderAll();
  }

  // Status, operation and update fragments arrive through HTMX. Render the new
  // times after every swap without requiring the fragment to carry a script.
  document.addEventListener("htmx:afterSwap", renderAll);
  document.addEventListener("htmx:afterSettle", renderAll);
  if (window.MutationObserver && document.body) {
    var pending = false;
    new MutationObserver(function () {
      if (pending) return;
      pending = true;
      window.requestAnimationFrame(function () {
        pending = false;
        renderAll();
      });
    }).observe(document.body, { childList: true, subtree: true });
  }

  window.BitternTime = {
    zone: zone,
    cookieName: COOKIE,
    localDay: localDay,
    format: format,
  };
})();
