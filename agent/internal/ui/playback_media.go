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
)

const (
	playbackMediaMaxWindow      = 7200
	playbackPlaylistMaxBytes    = 1 << 20
	playbackPlaylistContentType = "application/vnd.apple.mpegurl"
	playbackMediaMaxQueryBytes  = 512
	playbackMediaMaxKeyBytes    = 256
	playbackMediaMaxValueBytes  = 512
	playbackMediaMaxFileBytes   = 64
)

var (
	// Frigate's nginx-vod module writes index-v1.m3u8, init-v1.mp4 and
	// seg-N-v1.m4s for video-only fMP4, with -a1 inserted when audio is
	// present. The fixture below still writes the plain names, so both
	// families are accepted. Every pattern is anchored and contains no slash.
	playbackPlaylistFile = regexp.MustCompile(`^(?:master|index(?:-f[0-9]{1,3})?(?:-v[0-9]{1,2})?(?:-a[0-9]{1,2})*)\.m3u8$`)
	playbackInitFile     = regexp.MustCompile(`^(?:init\.mp4|init(?:-c[0-9]{1,3})?(?:-f[0-9]{1,3})?-v[0-9]{1,2}(?:-a[0-9]{1,2})*(?:-x[0-9]{1,2})?\.mp4)$`)
	playbackSegmentFile  = regexp.MustCompile(`^(?:segment-[0-9]+\.(?:m4s|ts)|seg-[0-9]{1,6}(?:-f[0-9]{1,3})?-v[0-9]{1,2}(?:-a[0-9]{1,2})*(?:-x[0-9]{1,2})?\.(?:m4s|ts))$`)
	playbackURIAttribute = regexp.MustCompile(`URI="([^"]*)"`)
)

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
	playlist, allowed := playbackMediaKind(file)
	if !allowed {
		writePlaybackMediaError(w, http.StatusBadRequest, "That recorded media file is not allowed.")
		return
	}
	if !playbackMediaQueryAllowed(r.URL.RawQuery) {
		writePlaybackMediaError(w, http.StatusBadRequest, "That recorded media query is not allowed.")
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
	now := h.now()
	if !playbackMediaWindowAllowed(start, end, now, cfg.Storage.Recording.RetentionDays) {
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
		// Frigate 0.18.3 answers 404 when the VOD mapping has no media, and
		// older builds answered 502. Both are the same owner-facing result:
		// no recording here.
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
		rewritten := rewritePlaybackPlaylist(string(body), playbackMediaOrigin(h.frigateURL))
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

func playbackMediaKind(file string) (playlist bool, ok bool) {
	if len(file) > playbackMediaMaxFileBytes || strings.ContainsAny(file, "/\\%") || strings.Contains(file, "..") {
		return false, false
	}
	switch {
	case playbackPlaylistFile.MatchString(file):
		return true, true
	case playbackInitFile.MatchString(file):
		return false, true
	case playbackSegmentFile.MatchString(file):
		return false, true
	}
	return false, false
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
// directory and are left alone. URI attributes on playlist tags are rewritten
// in place as well as the standalone URI lines.
func rewritePlaybackPlaylist(body, allowedOrigin string) string {
	lines := strings.Split(body, "\n")
	for index, line := range lines {
		ending := ""
		if strings.HasSuffix(line, "\r") {
			line = strings.TrimSuffix(line, "\r")
			ending = "\r"
		}
		if strings.HasPrefix(line, "#") {
			line = playbackURIAttribute.ReplaceAllStringFunc(line, func(match string) string {
				value := strings.TrimSuffix(strings.TrimPrefix(match, `URI="`), `"`)
				return `URI="` + rewritePlaybackPlaylistURI(value, allowedOrigin) + `"`
			})
		} else if line != "" {
			line = rewritePlaybackPlaylistURI(line, allowedOrigin)
		}
		lines[index] = line + ending
	}
	return strings.Join(lines, "\n")
}

func playbackMediaOrigin(base string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		base = defaultFrigateURL
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	return parsed.Scheme + "://" + parsed.Host
}

// rewritePlaybackPlaylistURI rewrites only the configured recording service's
// /vod path, and refuses a foreign origin or a data URI rather than passing it
// to the browser. Relative child URIs already resolve under the media route.
func rewritePlaybackPlaylistURI(value, allowedOrigin string) string {
	if value == "" {
		return ""
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return value
	}
	absolute := parsed.Scheme != "" || parsed.Host != ""
	if absolute {
		if parsed.Scheme == "data" {
			return ""
		}
		if allowedOrigin == "" || !strings.EqualFold(parsed.Scheme+"://"+parsed.Host, allowedOrigin) {
			return ""
		}
	}
	rewritten, ok := playbackProxyMediaPath(parsed.Path)
	if !ok {
		if absolute {
			return ""
		}
		return value
	}
	suffix := ""
	if parsed.RawQuery != "" {
		suffix += "?" + parsed.RawQuery
	}
	if fragment := parsed.EscapedFragment(); fragment != "" {
		suffix += "#" + fragment
	}
	return rewritten + suffix
}

func playbackProxyMediaPath(path string) (string, bool) {
	if !strings.HasPrefix(path, "/vod/") {
		return "", false
	}
	parts := strings.Split(strings.TrimPrefix(path, "/vod/"), "/")
	if len(parts) != 6 || parts[1] != "start" || parts[3] != "end" {
		return "", false
	}
	return BasePath + "/recordings/media/" + parts[0] + "/" + parts[2] + "/" + parts[4] + "/" + parts[5], true
}

// playbackMediaQueryAllowed bounds and validates the query Frigate's own
// playlist passes to its children. The query never names a host or path, and
// control characters are refused after decoding as well as before.
func playbackMediaQueryAllowed(raw string) bool {
	if raw == "" {
		return true
	}
	if len(raw) > playbackMediaMaxQueryBytes {
		return false
	}
	for index := 0; index < len(raw); index++ {
		if !playbackMediaQueryByte(raw[index]) {
			return false
		}
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return false
	}
	for key, list := range values {
		if len(key) > playbackMediaMaxKeyBytes || playbackMediaControl(key) {
			return false
		}
		for _, value := range list {
			if len(value) > playbackMediaMaxValueBytes || playbackMediaControl(value) {
				return false
			}
		}
	}
	return true
}

func playbackMediaQueryByte(value byte) bool {
	switch {
	case value >= 'a' && value <= 'z':
		return true
	case value >= 'A' && value <= 'Z':
		return true
	case value >= '0' && value <= '9':
		return true
	}
	return strings.ContainsRune("-._~%!$&'()*+,;=:@/?", rune(value))
}

func playbackMediaControl(value string) bool {
	for _, character := range value {
		if character < 0x20 || character == 0x7f {
			return true
		}
	}
	return false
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

// playbackMediaWindowAllowed bounds the proxy by UTC instants and a rolling
// retention duration. It deliberately does not read the appliance time zone:
// the viewer's local day is resolved before the media URL is written, and the
// stored data stays UTC.
func playbackMediaWindowAllowed(start, end int64, now time.Time, retentionDays int) bool {
	if start < 0 || end <= start || end-start > playbackMediaMaxWindow {
		return false
	}
	if end > now.Add(playbackFutureSlack).Unix() {
		return false
	}
	if retentionDays < 1 {
		retentionDays = 1
	}
	earliest := now.Add(-time.Duration(retentionDays) * 24 * time.Hour).Unix()
	if start < earliest {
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
