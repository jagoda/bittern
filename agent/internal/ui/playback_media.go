package ui

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/timezone"
)

const (
	playbackMediaMaxWindow      = 7200
	playbackPlaylistMaxBytes    = 1 << 20
	playbackPlaylistContentType = "application/vnd.apple.mpegurl"
)

var playbackSegmentFile = regexp.MustCompile(`^segment-[0-9]+\.(m4s|ts)$`)

// servePlaybackMedia is the recorded media proxy. The browser names a
// configured camera, a bounded epoch window, and one file from a strict
// allowlist. It never supplies a host, upstream path, or arbitrary file.
func (h *handler) servePlaybackMedia(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writePlaybackMediaError(w, http.StatusMethodNotAllowed, "Bittern serves recorded media only with GET.")
		return
	}
	cameraID := strings.TrimSpace(r.PathValue("camera"))
	file := strings.TrimSpace(r.PathValue("file"))
	playlist := file == "master.m3u8" || file == "index.m3u8"
	if file != "init.mp4" && !playlist && !playbackSegmentFile.MatchString(file) {
		writePlaybackMediaError(w, http.StatusBadRequest, "That recorded media file is not allowed.")
		return
	}
	if !playlist && r.URL.RawQuery != "" {
		writePlaybackMediaError(w, http.StatusBadRequest, "Recorded media segments do not accept a query.")
		return
	}
	start, ok := playbackEpoch(r.PathValue("start"))
	if !ok {
		writePlaybackMediaError(w, http.StatusBadRequest, "The recording start is not a whole epoch second.")
		return
	}
	end, ok := playbackEpoch(r.PathValue("end"))
	if !ok {
		writePlaybackMediaError(w, http.StatusBadRequest, "The recording end is not a whole epoch second.")
		return
	}
	if end <= start || end-start > playbackMediaMaxWindow {
		writePlaybackMediaError(w, http.StatusBadRequest, "The recording window is not valid.")
		return
	}
	camera, ok := h.enabledCamera(cameraID)
	if !ok {
		writePlaybackMediaError(w, http.StatusNotFound, "")
		return
	}
	cfg, validationErrors := config.Load(h.configPath())
	if len(validationErrors) != 0 || cfg == nil {
		writePlaybackMediaError(w, http.StatusServiceUnavailable, "Bittern could not read the saved configuration.")
		return
	}
	zone := timezone.Normalize(cfg.Identity.Timezone)
	location := timezone.Load(zone)
	now := h.now()
	if !playbackMediaWindowAllowed(start, end, now, location, cfg.Storage.Recording.RetentionDays) {
		writePlaybackMediaError(w, http.StatusBadRequest, "The recording window is outside the retained recordings.")
		return
	}
	target, err := playbackMediaTarget(h.frigateURL, camera.ID, start, end, file, r.URL.RawQuery)
	if err != nil {
		writePlaybackMediaError(w, http.StatusBadRequest, "Bittern could not build that recorded media request.")
		return
	}
	request, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target.String(), nil)
	if err != nil {
		writePlaybackMediaError(w, http.StatusBadGateway, "Bittern could not build that recorded media request.")
		return
	}
	if rangeHeader := strings.TrimSpace(r.Header.Get("Range")); rangeHeader != "" {
		request.Header.Set("Range", rangeHeader)
	}
	response, err := liveHTTPClient.Do(request)
	if err != nil {
		writePlaybackMediaError(w, http.StatusBadGateway, "The recording is not available on this appliance.")
		return
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusBadGateway {
		// Frigate 0.18.3 answers 502 when the VOD mapping has no media. Both
		// are the same owner-facing result: no recording here.
		writePlaybackMediaError(w, http.StatusNotFound, "")
		return
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		writePlaybackMediaError(w, http.StatusBadGateway, "The recording is not available right now.")
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	copyPlaybackMediaHeaders(w.Header(), response.Header)
	if playlist {
		body, err := io.ReadAll(io.LimitReader(response.Body, playbackPlaylistMaxBytes+1))
		if err != nil {
			writePlaybackMediaError(w, http.StatusBadGateway, "The recording playlist could not be read.")
			return
		}
		if len(body) > playbackPlaylistMaxBytes {
			writePlaybackMediaError(w, http.StatusBadGateway, "The recording playlist is too large.")
			return
		}
		rewritten := rewritePlaybackPlaylist(string(body))
		w.Header().Set("Content-Type", playbackPlaylistContentType)
		w.Header().Set("Content-Length", strconv.Itoa(len(rewritten)))
		status := http.StatusOK
		if response.StatusCode == http.StatusPartialContent {
			status = http.StatusPartialContent
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, rewritten)
		return
	}
	w.WriteHeader(response.StatusCode)
	_, _ = io.Copy(w, response.Body)
}

func copyPlaybackMediaHeaders(destination, source http.Header) {
	for _, name := range []string{"Accept-Ranges", "Content-Range", "Content-Length", "Content-Type"} {
		if value := source.Get(name); value != "" {
			destination.Set(name, value)
		}
	}
}

// rewritePlaybackPlaylist points upstream absolute VOD URIs back at Bittern's
// authenticated proxy. Relative URIs already resolve against the current media
// directory and are left alone.
func rewritePlaybackPlaylist(body string) string {
	lines := strings.Split(body, "\n")
	for index, line := range lines {
		ending := ""
		if strings.HasSuffix(line, "\r") {
			line = strings.TrimSuffix(line, "\r")
			ending = "\r"
		}
		if strings.HasPrefix(line, "/vod/") && !strings.HasPrefix(line, "#") {
			path, query := line, ""
			if position := strings.IndexAny(path, "?#"); position >= 0 {
				path, query = path[:position], path[position:]
			}
			line = BasePath + "/recordings/media" + strings.TrimPrefix(path, "/vod") + query
		}
		lines[index] = line + ending
	}
	return strings.Join(lines, "\n")
}

func playbackMediaTarget(base, camera string, start, end int64, file, rawQuery string) (*url.URL, error) {
	base = strings.TrimSpace(base)
	if base == "" {
		base = defaultFrigateURL
	}
	target, err := url.Parse(base)
	if err != nil || target.Scheme == "" || target.Host == "" {
		return nil, errors.New("recording service base is invalid")
	}
	target.Path = "/vod/" + camera + "/start/" + strconv.FormatInt(start, 10) +
		"/end/" + strconv.FormatInt(end, 10) + "/" + file
	target.RawPath = ""
	target.RawQuery = rawQuery
	return target, nil
}

func playbackEpoch(value string) (int64, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	for _, character := range value {
		if character < '0' || character > '9' {
			return 0, false
		}
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, false
	}
	return parsed, true
}

func playbackMediaWindowAllowed(start, end int64, now time.Time, location *time.Location, retentionDays int) bool {
	if start < 0 || end <= start || end-start > playbackMediaMaxWindow {
		return false
	}
	if end > now.Add(playbackFutureSlack).Unix() {
		return false
	}
	if start < playbackEarliestDay(now, location, retentionDays).Unix() {
		return false
	}
	return true
}

func writePlaybackMediaError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if message != "" {
		_, _ = fmt.Fprintln(w, message)
	}
}
