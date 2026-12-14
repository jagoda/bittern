// Events list: attach one recorded clip on demand. The server rendered the
// VOD range URL from the review item's start and end; this file only hands it
// to the shared HLS helper when the owner opens the disclosure. Without
// JavaScript the video keeps its src and the row keeps its Recordings link.
(function () {
  "use strict";

  var clips = document.querySelectorAll("[data-events-clip-details]");
  Array.prototype.forEach.call(clips, function (details) {
    var video = details.querySelector("video[data-events-source]");
    if (!video) return;
    var errorLine = details.querySelector("[data-events-clip-error]");
    var attached = false;

    function showError() {
      if (errorLine) errorLine.hidden = false;
      video.hidden = true;
    }

    function attach() {
      if (attached) return;
      attached = true;
      var source = video.getAttribute("data-events-source") ||
        video.getAttribute("src") ||
        video.currentSrc;
      if (!source || !window.BitternHLS) return;
      window.BitternHLS.attach(video, source, {
        onReady: function () {
          var play = video.play();
          if (play && play.catch) {
            play.catch(function () {
              // A rejected autoplay leaves the native controls in place.
            });
          }
        },
        onGap: showError,
        onUnavailable: showError,
      });
    }

    details.addEventListener("toggle", function () {
      if (!details.open) {
        video.pause();
        return;
      }
      attach();
    });
  });
})();
