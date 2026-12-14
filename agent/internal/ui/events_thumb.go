package ui

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/timezone"
)

const (
	eventsThumbTimeout        = 5 * time.Second
	eventsThumbMaxBytes       = 4 << 20
	eventsThumbCompleteMaxAge = 3600
	eventsThumbIDMaxLength    = 128
)

// showEventThumb proxies one review row's thumbnail. The browser names a row
// id and a day; the handler looks the row up on the loopback API and reads the
// row's own thumb_path. A path is never accepted from the query string, and
// the row's path must stay under the review thumbnail directory.
func (h *handler) showEventThumb(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if !eventThumbIDValid(id) {
		writePlaybackMediaError(w, http.StatusBadRequest, "That event is not valid.")
		return
	}
	dayValue := strings.TrimSpace(r.URL.Query().Get("day"))
	if dayValue == "" {
		writePlaybackMediaError(w, http.StatusBadRequest, "The events day is missing.")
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
	dayStart, err := time.ParseInLocation("2006-01-02", dayValue, location)
	if err != nil {
		writePlaybackMediaError(w, http.StatusBadRequest, "The events day is not valid.")
		return
	}
	today := playbackDayStart(now, location)
	earliest := playbackEarliestDay(now, location, cfg.Storage.Recording.RetentionDays)
	if dayStart.After(today) || dayStart.Before(earliest) {
		writePlaybackMediaError(w, http.StatusNotFound, "")
		return
	}
	lower := dayStart.Unix()
	upper := dayStart.AddDate(0, 0, 1).Unix()
	if nowUnix := now.Unix(); nowUnix < upper {
		upper = nowUnix
	}
	if upper <= lower {
		writePlaybackMediaError(w, http.StatusNotFound, "")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), eventsPageBudget)
	defer cancel()
	items, err := h.eventsReviewForDay(ctx, dayStart, dayStart.AddDate(0, 0, 1), now)
	if err != nil {
		writePlaybackMediaError(w, http.StatusBadGateway, "Bittern cannot read events from the recording service right now.")
		return
	}
	var item *reviewItem
	for index := range items {
		if items[index].ID == id {
			item = &items[index]
			break
		}
	}
	if item == nil {
		writePlaybackMediaError(w, http.StatusNotFound, "")
		return
	}
	target, err := reviewThumbTarget(h.frigateURL, item.ThumbPath)
	if err != nil {
		// A row that points outside the review directory is refused as not
		// found rather than forwarded or explained.
		writePlaybackMediaError(w, http.StatusNotFound, "")
		return
	}

	thumbCtx, cancelThumb := context.WithTimeout(r.Context(), eventsThumbTimeout)
	defer cancelThumb()
	request, err := http.NewRequestWithContext(thumbCtx, http.MethodGet, target.String(), nil)
	if err != nil {
		writePlaybackMediaError(w, http.StatusBadGateway, "Bittern could not build that preview request.")
		return
	}
	response, err := liveHTTPClient.Do(request)
	if err != nil {
		writePlaybackMediaError(w, http.StatusBadGateway, "The event preview is not available right now.")
		return
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		writePlaybackMediaError(w, http.StatusNotFound, "")
		return
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		writePlaybackMediaError(w, http.StatusBadGateway, "The event preview is not available right now.")
		return
	}
	contentType := eventThumbContentType(response.Header.Get("Content-Type"))
	if contentType == "" {
		writePlaybackMediaError(w, http.StatusBadGateway, "The event preview is not an image Bittern can show.")
		return
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, eventsThumbMaxBytes+1))
	if err != nil {
		writePlaybackMediaError(w, http.StatusBadGateway, "The event preview could not be read.")
		return
	}
	if len(data) > eventsThumbMaxBytes {
		writePlaybackMediaError(w, http.StatusBadGateway, "The event preview is too large.")
		return
	}
	cache := fmt.Sprintf("private, max-age=%d", eventsThumbCompleteMaxAge)
	if item.EndTime == nil || *item.EndTime > float64(now.Unix()) {
		cache = "no-store"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
	w.Header().Set("Cache-Control", cache)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func eventThumbIDValid(id string) bool {
	if id == "" || len(id) > eventsThumbIDMaxLength {
		return false
	}
	for _, char := range id {
		if char == '/' || char == '\\' || char == '?' || char == '#' ||
			char < 0x20 || char == 0x7f {
			return false
		}
	}
	return true
}

// eventThumbContentType accepts only the image types review thumbnails use.
// The value is rebuilt from the parsed media type, so an upstream parameter
// cannot smuggle a different header.
func eventThumbContentType(value string) string {
	mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(value))
	if err != nil {
		return ""
	}
	switch strings.ToLower(mediaType) {
	case "image/jpeg", "image/png", "image/webp":
		return strings.ToLower(mediaType)
	default:
		return ""
	}
}
