package ui

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/timezone"
)

const (
	eventsBasePath   = BasePath + "/events"
	eventsPageBudget = 6 * time.Second
	// eventsMaxRows keeps one day's response readable and bounded. The page
	// never paginates by offset; a bigger day points at Recordings instead.
	eventsMaxRows = 300
)

// eventRow is one review item as the page renders it. A review item is
// non-overlapping per camera; its start and end are the clip boundaries the
// inline player asks the existing VOD range proxy for.
type eventRow struct {
	ID            string
	CameraID      string
	CameraName    string
	Severity      string
	SeverityLabel string
	Start         int64
	StartLabel    string
	DateTime      string
	DurationLabel string
	Labels        string
	ThumbURL      string
	RecordingsURL string
	MediaURL      string
	ClipState     string
	ClipText      string
}

// eventsView is the whole Events page data.
type eventsView struct {
	Day         string
	DayLabel    string
	TodayDay    string
	EarliestDay string
	PrevURL     string
	NextURL     string
	TodayURL    string

	Rows        []eventRow
	HasPlayable bool

	ZoneSuffix string
	Retention  int

	NoCameras        bool
	OutsideRetention bool
	Future           bool
	Unavailable      bool
	Empty            bool
	Limited          bool
	ClipCheckFailed  bool

	EmptyTitle         string
	EmptyMessage       string
	UnavailableMessage string
	LimitedMessage     string
}

type eventRecord struct {
	row          eventRow
	end          int64
	inProgress   bool
	detectionIDs []string
}

// showEvents renders one appliance-zone day of Frigate review items, newest
// first. The day is the page's linkable state. An unreadable day is a named
// error; a day outside retention is a named empty state, never a silent
// replacement.
func (h *handler) showEvents(w http.ResponseWriter, r *http.Request) {
	cfg, validationErrors := config.Load(h.configPath())
	if len(validationErrors) != 0 || cfg == nil {
		h.render(w, r, http.StatusInternalServerError, "error", pageData{
			Title:     "Events are not available",
			Message:   "Bittern could not read the saved configuration, so it cannot show events. Nothing was changed.",
			NextStep:  "Open status to see the appliance, then try again.",
			BackURL:   BasePath + "/status",
			BackLabel: "Open status",
		})
		return
	}
	cameras := make([]config.Camera, 0, len(cfg.Cameras))
	for _, camera := range cfg.Cameras {
		if camera.IsEnabled() {
			cameras = append(cameras, camera)
		}
	}
	if len(cameras) == 0 {
		h.render(w, r, http.StatusOK, "events", pageData{
			Title:  "Events",
			Events: eventsView{NoCameras: true},
		})
		return
	}

	zone := timezone.Normalize(cfg.Identity.Timezone)
	location := timezone.Load(zone)
	now := h.now()
	retention := cfg.Storage.Recording.RetentionDays
	query := r.URL.Query()
	day, dayStart, dayEnd, dayOK := playbackDay(query.Get("day"), now, location)
	if !dayOK {
		h.render(w, r, http.StatusBadRequest, "error", pageData{
			Title:     "That day is not valid",
			Message:   "Bittern reads an events day as a date, for example 2026-12-14.",
			NextStep:  "Open events and choose a day inside the retained window.",
			BackURL:   eventsBasePath,
			BackLabel: "Open events",
		})
		return
	}
	today := playbackDayStart(now, location)
	earliest := playbackEarliestDay(now, location, retention)
	view := eventsView{
		Day:         day,
		DayLabel:    playbackDayLabel(dayStart),
		TodayDay:    today.Format("2006-01-02"),
		EarliestDay: earliest.Format("2006-01-02"),
		ZoneSuffix:  playbackZoneSuffix(now, location),
		Retention:   retention,
	}
	if !dayStart.Equal(today) {
		view.TodayURL = eventsDayURL(today.Format("2006-01-02"))
	}
	if dayStart.After(earliest) {
		view.PrevURL = eventsDayURL(dayStart.AddDate(0, 0, -1).Format("2006-01-02"))
	}
	if dayStart.Before(today) {
		view.NextURL = eventsDayURL(dayStart.AddDate(0, 0, 1).Format("2006-01-02"))
	}

	if dayStart.After(now) {
		view.Future = true
		view.TodayURL = eventsDayURL(today.Format("2006-01-02"))
		h.render(w, r, http.StatusOK, "events", pageData{Title: "Events", Events: view})
		return
	}
	if dayStart.Before(earliest) {
		view.OutsideRetention = true
		h.render(w, r, http.StatusOK, "events", pageData{Title: "Events", Events: view})
		return
	}

	lower := dayStart.Unix()
	upper := dayEnd.Unix()
	if nowUnix := now.Unix(); nowUnix < upper {
		upper = nowUnix
	}
	if upper <= lower {
		view.Empty = true
		view.EmptyTitle = "No events on " + view.DayLabel
		view.EmptyMessage = eventsEmptyMessage(view)
		h.render(w, r, http.StatusOK, "events", pageData{Title: "Events", Events: view})
		return
	}

	client := newEventsFrigateClient(h.frigateURL)
	ctx, cancel := context.WithTimeout(r.Context(), eventsPageBudget)
	defer cancel()
	items, err := h.eventsReviewForDay(ctx, dayStart, dayEnd, now)
	if err != nil {
		view.Unavailable = true
		view.UnavailableMessage = "Bittern cannot read events from the recording service right now. Nothing was changed."
		h.render(w, r, http.StatusOK, "events", pageData{Title: "Events", Events: view})
		return
	}

	records := eventsRecords(items, cameras, day, location, lower, upper, now.Unix())
	if len(records) == 0 {
		view.Empty = true
		view.EmptyTitle = "No events on " + view.DayLabel
		view.EmptyMessage = eventsEmptyMessage(view)
		h.render(w, r, http.StatusOK, "events", pageData{Title: "Events", Events: view})
		return
	}
	if len(records) > eventsMaxRows {
		records = records[:eventsMaxRows]
		view.Limited = true
		view.LimitedMessage = fmt.Sprintf(
			"Showing the newest %d events on %s. Open Recordings to review earlier times.",
			eventsMaxRows, view.DayLabel,
		)
	}

	clips, clipErr := client.eventClips(ctx, eventsClipLower(records, lower)-1, upper+1)
	if clipErr != nil {
		view.ClipCheckFailed = true
	}
	for index := range records {
		record := &records[index]
		hasClip := false
		if clipErr == nil {
			for _, detection := range record.detectionIDs {
				if clips[detection] {
					hasClip = true
					break
				}
			}
		}
		record.row = eventsClipState(record.row, record.end, record.inProgress, hasClip, clipErr != nil)
		if record.row.MediaURL != "" {
			view.HasPlayable = true
		}
		view.Rows = append(view.Rows, record.row)
	}
	h.render(w, r, http.StatusOK, "events", pageData{Title: "Events", Events: view})
}

// eventsReviewForDay shares one review read between the list and every
// thumbnail for that day. The cache key is the appliance-zone day range; the
// upstream upper bound is still clipped to now so an in-progress item is
// current.
func (h *handler) eventsReviewForDay(ctx context.Context, dayStart, dayEnd time.Time, now time.Time) ([]reviewItem, error) {
	key := eventsReviewKey{after: dayStart.Unix(), before: dayEnd.Unix()}
	return h.reviewCache.getOrLoad(ctx, key, now, func(ctx context.Context) ([]reviewItem, error) {
		lower := dayStart.Unix()
		upper := dayEnd.Unix()
		if nowUnix := now.Unix(); nowUnix < upper {
			upper = nowUnix
		}
		if upper <= lower {
			return nil, nil
		}
		return newEventsFrigateClient(h.frigateURL).reviewItems(ctx, lower, upper)
	})
}

// eventsRecords filters review rows to applied cameras and the asked day,
// sorts them newest first, and turns each into the row the template reads.
func eventsRecords(items []reviewItem, cameras []config.Camera, day string, location *time.Location, lower, upper, now int64) []eventRecord {
	names := make(map[string]string, len(cameras))
	for _, camera := range cameras {
		names[camera.ID] = camera.Name
	}
	records := make([]eventRecord, 0, len(items))
	for _, item := range items {
		cameraName, ok := names[item.Camera]
		if !ok {
			continue
		}
		start := int64(math.Floor(item.StartTime))
		if start < 0 || start >= upper {
			continue
		}
		inProgress := item.EndTime == nil
		end := now
		if item.EndTime != nil {
			end = int64(math.Ceil(*item.EndTime))
		}
		if end <= start {
			if !inProgress {
				continue
			}
			end = start + 1
		}
		if !inProgress && end <= lower {
			continue
		}
		startLocal := time.Unix(start, 0).In(location)
		startLabel := startLocal.Format("15:04")
		if startLocal.Format("2006-01-02") != day {
			startLabel = startLocal.Format("2 Jan 15:04")
		}
		severity := strings.ToLower(strings.TrimSpace(item.Severity))
		duration := playbackDurationLabel(end - start)
		if inProgress {
			duration = "In progress"
		}
		records = append(records, eventRecord{
			row: eventRow{
				ID:            item.ID,
				CameraID:      item.Camera,
				CameraName:    cameraName,
				Severity:      severity,
				SeverityLabel: eventsSeverityLabel(severity),
				Start:         start,
				StartLabel:    startLabel,
				DateTime:      startLocal.Format(time.RFC3339),
				DurationLabel: duration,
				Labels:        eventLabels(item.Data),
				ThumbURL:      eventsThumbURL(item.ID, day),
				RecordingsURL: eventsRecordingsURL(startLocal.Format("2006-01-02"), start),
			},
			end:          end,
			inProgress:   inProgress,
			detectionIDs: item.Data.Detections,
		})
	}
	sort.SliceStable(records, func(left, right int) bool {
		if records[left].row.Start != records[right].row.Start {
			return records[left].row.Start > records[right].row.Start
		}
		return records[left].row.ID > records[right].row.ID
	})
	return records
}

func eventsClipState(row eventRow, end int64, inProgress, hasClip, unknown bool) eventRow {
	if inProgress {
		row.ClipState = "recording"
		row.ClipText = "Still recording. The clip appears when the event ends."
		return row
	}
	row.ClipState = "pruned"
	row.ClipText = "Clip unavailable."
	if unknown {
		row.ClipState = "unknown"
		row.ClipText = "Bittern could not check whether this clip is kept."
		return row
	}
	if !hasClip {
		return row
	}
	if end-row.Start > playbackMediaMaxWindow {
		row.ClipState = "long"
		row.ClipText = "This clip is longer than two hours. Open the recording instead."
		return row
	}
	row.ClipState = "available"
	row.ClipText = ""
	row.MediaURL = playbackMediaURL(row.CameraID, row.Start, end)
	return row
}

func eventsClipLower(records []eventRecord, fallback int64) int64 {
	lower := fallback
	for _, record := range records {
		if record.row.Start < lower {
			lower = record.row.Start
		}
	}
	if fallback-lower > eventsReviewMaxWindow-2 {
		return fallback
	}
	return lower
}

func eventsEmptyMessage(view eventsView) string {
	return fmt.Sprintf(
		"Bittern found no alert or detection on these cameras on %s. Events are kept with the recordings for up to %d days, and older items can disappear sooner when the drive fills.",
		view.DayLabel, view.Retention,
	)
}

func eventsSeverityLabel(severity string) string {
	switch severity {
	case "alert":
		return "Alert"
	case "detection":
		return "Detection"
	default:
		return "Review"
	}
}

func eventLabels(data reviewItemData) string {
	labels := make([]string, 0, len(data.Objects)+len(data.SubLabels))
	for _, label := range data.Objects {
		labels = append(labels, eventLabelText(label))
	}
	for _, label := range data.SubLabels {
		labels = append(labels, eventLabelText(label))
	}
	return strings.Join(labels, ", ")
}

// eventLabelText sentence-cases a Frigate object label for display. Labels are
// stored lowercase ("person", "delivery"); the page shows the owner the same
// word the rest of the UI uses.
func eventLabelText(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if value[0] >= 'a' && value[0] <= 'z' {
		return string(value[0]-'a'+'A') + value[1:]
	}
	return value
}

func eventsDayURL(day string) string {
	return eventsBasePath + "?day=" + url.QueryEscape(day)
}

func eventsThumbURL(id, day string) string {
	return eventsBasePath + "/thumb/" + url.PathEscape(id) + "?day=" + url.QueryEscape(day)
}

func eventsRecordingsURL(day string, start int64) string {
	return playbackBasePath + "?day=" + url.QueryEscape(day) + "&at=" + strconv.FormatInt(start, 10)
}
