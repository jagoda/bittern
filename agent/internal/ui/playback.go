package ui

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/timezone"
)

const (
	playbackBasePath   = BasePath + "/recordings"
	playbackWindowSize = 3600
	playbackPageBudget = 6 * time.Second
	// playbackFutureSlack tolerates the few seconds between the browser clock,
	// the appliance clock, and a segment Frigate closed just now.
	playbackFutureSlack = 60 * time.Second
)

// recordingTile is one camera in the recorded wall. MediaURL is empty for a
// gap or an unavailable camera, so the page never renders a player that cannot
// play.
type recordingTile struct {
	CameraID   string
	CameraName string
	Area       string
	State      string
	StateText  string
	GapText    string
	MediaURL   string
}

// recordingDayOption is one entry in the day picker.
type recordingDayOption struct {
	Value    string
	Label    string
	Selected bool
	Recorded bool
	Disabled bool
}

// recordingHourCell is one cell of the aggregated timeline.
type recordingHourCell struct {
	Hour     int
	Recorded string
	Seconds  int64
	Text     string
}

// recordingsView is the whole recordings page data.
type recordingsView struct {
	Cameras  []config.Camera
	Tiles    []recordingTile
	Days     []recordingDayOption
	Timeline []recordingHourCell

	Day           string
	Cursor        int64
	Clock         string
	Readout       string
	RecordedStart int64
	RecordedEnd   int64
	WindowEnd     int64
	Now           int64
	DayStart      int64
	DayEnd        int64
	Zone          string
	ZoneSuffix    string
	Retention     int

	Layout      int
	LayoutValue string

	HasRange    bool
	NoCameras   bool
	Empty       bool
	Unavailable bool

	EmptyTitle         string
	EmptyMessage       string
	UnavailableMessage string

	NothingRetained        bool
	NothingRetainedTitle   string
	NothingRetainedMessage string
	NearestDayLabel        string
	NearestDayURL          string

	OutOfDay        bool
	OutOfDayMessage string
	OutOfDayClock   string
	OutOfDayURL     string

	BackURL        string
	ForwardURL     string
	DegradedText   string
	HasUnavailable bool
}

// cameraRecording is one displayed camera's summary for the selected day.
type cameraRecording struct {
	camera    config.Camera
	hours     map[int]float64
	available bool
}

// showRecordings renders the recorded wall for one local day and one shared
// wall-clock cursor. The server owns the camera selection, the range bounds,
// and the playlist start; the browser only seeks by loading this page again.
// A requested day or minute is never silently replaced. A value outside the
// retained or recorded range renders a named state with the nearest useful
// action instead.
func (h *handler) showRecordings(w http.ResponseWriter, r *http.Request) {
	cameras, ok := h.liveCameras(w, r)
	if !ok {
		return
	}
	if len(cameras) == 0 {
		h.renderRecordingsPage(w, r, recordingsView{NoCameras: true})
		return
	}
	cfg, validationErrors := config.Load(h.configPath())
	if len(validationErrors) != 0 || cfg == nil {
		h.renderError(w, r, "Bittern could not read the saved configuration, so it cannot show recordings. Nothing was changed.", false)
		return
	}
	zone := timezone.Normalize(cfg.Identity.Timezone)
	location := timezone.Load(zone)
	now := h.now()
	retention := cfg.Storage.Recording.RetentionDays
	grid := resolveLiveGrid(liveLayoutFromRequest(r), cameras, "")
	displayed := displayedRecordingCameras(grid, cameras)
	query := r.URL.Query()

	day, dayStart, dayEnd, dayOK := playbackDay(query.Get("day"), now, location)
	if !dayOK {
		// An unreadable date cannot be named in the picker, so the page falls
		// back to today rather than inventing a day.
		day, dayStart, dayEnd, _ = playbackDay("", now, location)
	}
	today := playbackDayStart(now, location)
	earliest := playbackEarliestDay(now, location, retention)
	retained := !dayStart.Before(earliest) && !dayStart.After(today)

	view := recordingsView{
		Cameras:     displayed,
		Days:        playbackDayOptions(now, location, retention, nil, day),
		Day:         day,
		Now:         now.Unix(),
		DayStart:    dayStart.Unix(),
		DayEnd:      dayEnd.Unix(),
		Zone:        zone,
		ZoneSuffix:  playbackZoneSuffix(now, location),
		Retention:   retention,
		Layout:      grid.Layout,
		LayoutValue: grid.LayoutValue,
	}
	view.Days = playbackIncludeAskedDay(view.Days, dayStart)
	if len(displayed) == 0 {
		view.Empty = true
		view.EmptyTitle = "No cameras on this wall"
		view.EmptyMessage = "Open Live to see the wall."
		playbackSetCursor(&view, now.Unix(), location)
		h.renderRecordingsPage(w, r, view)
		return
	}

	client := newPlaybackFrigateClient(h.frigateURL)
	ctx, cancel := context.WithTimeout(r.Context(), playbackPageBudget)
	defer cancel()
	days, err := client.recordingDays(ctx, zone)
	if err != nil {
		h.renderRecordingsUnavailable(w, r, view, "Bittern cannot read the recordings right now. Nothing was changed.")
		return
	}
	view.Days = playbackDayOptions(now, location, retention, days, day)
	view.Days = playbackIncludeAskedDay(view.Days, dayStart)
	if nearest, ok := playbackNearestRecordedDay(dayStart, earliest, today, days); ok {
		view.NearestDayLabel = playbackDayLabel(nearest)
		view.NearestDayURL = playbackDayURL(nearest.Format("2006-01-02"))
	}

	requestedAt, atGiven := playbackRequestedAt(query)
	if !retained {
		view.NothingRetained = true
		view.NothingRetainedTitle = "Nothing retained for this day"
		view.NothingRetainedMessage = fmt.Sprintf(
			"%s is outside the %d days of recordings Bittern keeps.",
			playbackDayLabel(dayStart), retention,
		)
		cursor := playbackRoundMinute(now.Unix())
		if atGiven {
			cursor = requestedAt
		}
		playbackSetCursor(&view, cursor, location)
		h.renderRecordingsPage(w, r, view)
		return
	}

	recordings := make([]cameraRecording, 0, len(displayed))
	anyUnavailable := false
	for _, camera := range displayed {
		summaries, err := client.cameraSummary(ctx, camera.ID, zone)
		if err != nil {
			recordings = append(recordings, cameraRecording{camera: camera})
			anyUnavailable = true
			continue
		}
		recordings = append(recordings, cameraRecording{
			camera:    camera,
			hours:     playbackHoursForDay(summaries, day),
			available: true,
		})
	}

	aggregated := aggregatePlaybackHours(recordings)
	firstHour, lastHour, hasFootage := playbackHourSpan(aggregated)
	if !hasFootage {
		if anyUnavailable {
			h.renderRecordingsUnavailable(w, r, view, "Bittern cannot read every recording for this day. Nothing was changed.")
			return
		}
		view.NothingRetained = true
		view.NothingRetainedTitle = "Nothing retained for this day"
		view.NothingRetainedMessage = fmt.Sprintf(
			"Bittern has no recording for %s on these cameras.",
			playbackDayLabel(dayStart),
		)
		cursor := playbackRoundMinute(now.Unix())
		if atGiven {
			cursor = requestedAt
		}
		playbackSetCursor(&view, cursor, location)
		h.renderRecordingsPage(w, r, view)
		return
	}
	view.Timeline = buildPlaybackTimeline(aggregated, firstHour, lastHour)

	lower := dayStart.Unix()
	upper := dayEnd.Unix()
	if nowUnix := now.Unix(); nowUnix < upper {
		upper = nowUnix
	}
	minStart, maxEnd, haveBounds, err := recordingBounds(ctx, client, recordings, dayStart, lower, upper)
	if err != nil {
		h.renderRecordingsUnavailable(w, r, view, "Bittern cannot read the recordings for this day right now. Nothing was changed.")
		return
	}
	if !haveBounds || maxEnd <= minStart {
		view.NothingRetained = true
		view.NothingRetainedTitle = "Nothing retained for this day"
		view.NothingRetainedMessage = fmt.Sprintf(
			"Bittern has no recording for %s on these cameras.",
			playbackDayLabel(dayStart),
		)
		cursor := playbackRoundMinute(now.Unix())
		if atGiven {
			cursor = requestedAt
		}
		playbackSetCursor(&view, cursor, location)
		h.renderRecordingsPage(w, r, view)
		return
	}

	firstMinute := playbackRoundMinute(minStart)
	lastMinute := playbackRoundMinute(maxEnd)
	if lastMinute < minStart {
		lastMinute = firstMinute
	}
	cursor := lastMinute
	if atGiven {
		cursor = requestedAt
	}
	localCursor := playbackSetCursor(&view, cursor, location)
	view.RecordedStart = minStart
	view.RecordedEnd = maxEnd
	if cursor < minStart || cursor > maxEnd {
		view.OutOfDay = true
		targetMinute := lastMinute
		targetLocal := time.Unix(lastMinute, 0).In(location)
		if cursor < minStart {
			targetMinute = firstMinute
			targetLocal = time.Unix(firstMinute, 0).In(location)
			view.OutOfDayMessage = fmt.Sprintf(
				"No recording at %s on this day. The first recording that day is at %s.",
				localCursor.Format("15:04"), targetLocal.Format("15:04"),
			)
		} else {
			view.OutOfDayMessage = fmt.Sprintf(
				"No recording at %s on this day. The last recording that day is at %s.",
				localCursor.Format("15:04"), targetLocal.Format("15:04"),
			)
		}
		view.OutOfDayClock = targetLocal.Format("15:04")
		view.OutOfDayURL = playbackSeekURL(day, targetMinute)
		h.renderRecordingsPage(w, r, view)
		return
	}

	windowEnd := playbackWindowEnd(cursor, now.Unix())
	view.HasRange = true
	view.WindowEnd = windowEnd
	view.BackURL = playbackSeekURL(day, cursor-60)
	view.ForwardURL = playbackSeekURL(day, cursor+60)

	areas := recordingAreas(grid)
	for _, recording := range recordings {
		gapText := fmt.Sprintf("No recording at %s.", localCursor.Format("15:04"))
		tile := recordingTile{
			CameraID:   recording.camera.ID,
			CameraName: recording.camera.Name,
			Area:       areas[recording.camera.ID],
			State:      "gap",
			StateText:  gapText,
			GapText:    gapText,
		}
		switch {
		case !recording.available:
			tile.State = "unavailable"
			tile.StateText = fmt.Sprintf("%s is not available.", recording.camera.Name)
		case recording.hours[localCursor.Hour()] > 0:
			tile.State = "loading"
			tile.StateText = fmt.Sprintf("Loading recording at %s.", localCursor.Format("15:04"))
			tile.MediaURL = playbackMediaURL(recording.camera.ID, cursor, windowEnd)
		}
		view.Tiles = append(view.Tiles, tile)
	}
	view.DegradedText = playbackDegradedText(view.Tiles, localCursor)
	for _, tile := range view.Tiles {
		if tile.State == "unavailable" {
			view.HasUnavailable = true
			break
		}
	}

	h.renderRecordingsPage(w, r, view)
}

func (h *handler) renderRecordingsPage(w http.ResponseWriter, r *http.Request, view recordingsView) {
	h.render(w, r, http.StatusOK, "playback", pageData{
		Title:      "Recordings",
		BodyClass:  "recordings-page",
		Recordings: view,
	})
}

func (h *handler) renderRecordingsUnavailable(w http.ResponseWriter, r *http.Request, view recordingsView, message string) {
	view.Unavailable = true
	view.UnavailableMessage = message
	view.HasRange = false
	view.Tiles = nil
	view.Timeline = nil
	h.renderRecordingsPage(w, r, view)
}

// displayedRecordingCameras keeps the wall's visible, occupied panes in pane
// order. Empty panes have no recordings to show.
func displayedRecordingCameras(grid liveGrid, cameras []config.Camera) []config.Camera {
	byID := make(map[string]config.Camera, len(cameras))
	for _, camera := range cameras {
		byID[camera.ID] = camera
	}
	displayed := make([]config.Camera, 0, len(grid.Panes))
	for _, pane := range grid.Panes {
		if !pane.Visible || !pane.Occupied {
			continue
		}
		if camera, ok := byID[pane.CameraID]; ok {
			displayed = append(displayed, camera)
		}
	}
	return displayed
}

func recordingAreas(grid liveGrid) map[string]string {
	areas := make(map[string]string, len(grid.Panes))
	for _, pane := range grid.Panes {
		if pane.Occupied {
			areas[pane.CameraID] = pane.Area
		}
	}
	return areas
}

// playbackHoursForDay returns the selected day's duration per local hour. A
// daylight-saving day can carry the same hour twice in Frigate's answer; the
// two durations describe the same wall-clock cell and are added.
func playbackHoursForDay(summaries []playbackDaySummary, day string) map[int]float64 {
	hours := make(map[int]float64)
	for _, summary := range summaries {
		if summary.Day != day {
			continue
		}
		for _, hour := range summary.Hours {
			value, err := strconv.Atoi(strings.TrimSpace(hour.Hour))
			if err != nil || value < 0 || value > 23 || hour.Duration <= 0 {
				continue
			}
			hours[value] += hour.Duration
		}
	}
	return hours
}

func aggregatePlaybackHours(recordings []cameraRecording) map[int]float64 {
	hours := make(map[int]float64)
	for _, recording := range recordings {
		if !recording.available {
			continue
		}
		for hour, seconds := range recording.hours {
			hours[hour] += seconds
		}
	}
	return hours
}

func playbackHourSpan(hours map[int]float64) (int, int, bool) {
	first := 24
	last := -1
	for hour, seconds := range hours {
		if seconds <= 0 {
			continue
		}
		if hour < first {
			first = hour
		}
		if hour > last {
			last = hour
		}
	}
	if last < first {
		return 0, 0, false
	}
	return first, last, true
}

// buildPlaybackTimeline makes one equal cell per recorded hour span. The map
// is keyed by local hour, so it can never exceed the 24 wall-clock hours even
// on a 25-hour fall-back day.
func buildPlaybackTimeline(hours map[int]float64, first, last int) []recordingHourCell {
	if last < first {
		return nil
	}
	cells := make([]recordingHourCell, 0, last-first+1)
	for hour := first; hour <= last; hour++ {
		seconds := math.Round(hours[hour])
		cell := recordingHourCell{Hour: hour, Seconds: int64(seconds), Recorded: "none"}
		switch {
		case seconds <= 0:
		case seconds >= 3600:
			cell.Recorded = "full"
		default:
			cell.Recorded = "partial"
		}
		if cell.Recorded != "none" {
			cell.Text = fmt.Sprintf("%02d:00 to %02d:00, %s recorded", hour, hour+1, playbackDurationLabel(cell.Seconds))
		}
		cells = append(cells, cell)
	}
	return cells
}

func playbackDurationLabel(seconds int64) string {
	if seconds < 60 {
		return "less than a minute"
	}
	minutes := seconds / 60
	if minutes < 60 {
		return playbackCount(minutes, "minute")
	}
	hours := minutes / 60
	remainder := minutes % 60
	label := playbackCount(hours, "hour")
	if remainder != 0 {
		label += " " + playbackCount(remainder, "minute")
	}
	return label
}

func playbackCount(value int64, unit string) string {
	if value == 1 {
		return "1 " + unit
	}
	return strconv.FormatInt(value, 10) + " " + unit + "s"
}

// playbackDegradedText names what still works when at least one pane has no
// picture, so the wall is not the only place the owner can see the section is
// degraded. The band is only rendered when one pane can play, because a wall
// with no playable pane is already the no-recording state in every pane.
func playbackDegradedText(tiles []recordingTile, cursor time.Time) string {
	playable := 0
	var gaps []string
	var unavailable []string
	for _, tile := range tiles {
		switch tile.State {
		case "loading":
			playable++
		case "gap":
			gaps = append(gaps, tile.CameraName)
		case "unavailable":
			unavailable = append(unavailable, tile.CameraName)
		}
	}
	if playable == 0 || len(gaps)+len(unavailable) == 0 {
		return ""
	}
	parts := []string{playbackCount(int64(playable), "camera") + " can play."}
	if len(gaps) > 0 {
		names, plural := playbackNameList(gaps)
		verb := "has"
		if plural {
			verb = "have"
		}
		parts = append(parts, fmt.Sprintf("%s %s no recording at %s.", names, verb, cursor.Format("15:04")))
	}
	if len(unavailable) > 0 {
		names, plural := playbackNameList(unavailable)
		verb := "is"
		if plural {
			verb = "are"
		}
		parts = append(parts, fmt.Sprintf("%s %s not available.", names, verb))
	}
	return strings.Join(parts, " ")
}

func playbackNameList(names []string) (string, bool) {
	switch len(names) {
	case 0:
		return "", false
	case 1:
		return names[0], false
	case 2:
		return names[0] + " and " + names[1], true
	default:
		return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1], true
	}
}

// recordingBounds queries only each camera's first and last recorded hour.
func recordingBounds(ctx context.Context, client *playbackFrigateClient, recordings []cameraRecording, dayStart time.Time, lower, upper int64) (int64, int64, bool, error) {
	minStart := int64(0)
	maxEnd := int64(0)
	have := false
	for _, recording := range recordings {
		if !recording.available {
			continue
		}
		first, last, ok := playbackHourSpan(recording.hours)
		if !ok {
			continue
		}
		hours := []int{first}
		if last != first {
			hours = append(hours, last)
		}
		for _, hour := range hours {
			// Rebuilding the hour from the selected day's start keeps that
			// day's DST offset without consulting the process locale.
			hourStart := playbackHourStart(dayStart, hour)
			segments, err := client.recordingsBetween(ctx, recording.camera.ID, hourStart.Unix(), hourStart.Add(time.Hour).Unix())
			if err != nil {
				return 0, 0, false, err
			}
			for _, segment := range segments {
				start := int64(math.Floor(segment.StartTime))
				end := int64(math.Ceil(segment.EndTime))
				if start < lower {
					start = lower
				}
				if end > upper {
					end = upper
				}
				if end <= start {
					continue
				}
				if !have || start < minStart {
					minStart = start
				}
				if !have || end > maxEnd {
					maxEnd = end
				}
				have = true
			}
		}
	}
	return minStart, maxEnd, have, nil
}

// playbackDay parses the requested local date. An absent value is today; a
// present value is kept even when it is outside retention, so the page can
// name that day instead of silently replacing it.
func playbackDay(value string, now time.Time, location *time.Location) (string, time.Time, time.Time, bool) {
	value = strings.TrimSpace(value)
	selected := playbackDayStart(now, location)
	if value != "" {
		parsed, err := time.ParseInLocation("2006-01-02", value, location)
		if err != nil {
			return "", time.Time{}, time.Time{}, false
		}
		selected = time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, location)
	}
	return selected.Format("2006-01-02"), selected, selected.AddDate(0, 0, 1), true
}

func playbackDayStart(now time.Time, location *time.Location) time.Time {
	local := now.In(location)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, location)
}

// playbackEarliestDay is the first retained calendar day, counting today as
// one of retention_days. The media route uses the same lower bound.
func playbackEarliestDay(now time.Time, location *time.Location, retentionDays int) time.Time {
	if retentionDays < 1 {
		retentionDays = 1
	}
	return playbackDayStart(now, location).AddDate(0, 0, -(retentionDays - 1))
}

func playbackDayOptions(now time.Time, location *time.Location, retentionDays int, recorded map[string]bool, selected string) []recordingDayOption {
	today := playbackDayStart(now, location)
	earliest := playbackEarliestDay(now, location, retentionDays)
	todayValue := today.Format("2006-01-02")
	options := make([]recordingDayOption, 0, retentionDays)
	for day := today; !day.Before(earliest); day = day.AddDate(0, 0, -1) {
		value := day.Format("2006-01-02")
		if recorded != nil && !recorded[value] {
			continue
		}
		label := playbackDayLabel(day)
		if value == todayValue {
			label = "Today, " + label
		}
		options = append(options, recordingDayOption{
			Value:    value,
			Label:    label,
			Selected: value == selected,
			Recorded: recorded != nil && recorded[value],
		})
	}
	return options
}

func playbackIncludeAskedDay(options []recordingDayOption, asked time.Time) []recordingDayOption {
	value := asked.Format("2006-01-02")
	for _, option := range options {
		if option.Value == value {
			return options
		}
	}
	label := playbackDayLabel(asked)
	askedOption := recordingDayOption{
		Value:    value,
		Label:    label,
		Selected: true,
		Disabled: true,
	}
	return append([]recordingDayOption{askedOption}, options...)
}

// playbackNearestRecordedDay returns the retained day with footage closest to
// the asked day. The caller uses it as the explicit next action, never as a
// silent replacement.
func playbackNearestRecordedDay(asked, earliest, today time.Time, recorded map[string]bool) (time.Time, bool) {
	best := time.Time{}
	bestDistance := 0.0
	for day := today; !day.Before(earliest); day = day.AddDate(0, 0, -1) {
		if recorded == nil || !recorded[day.Format("2006-01-02")] {
			continue
		}
		distance := math.Abs(day.Sub(asked).Hours())
		if best.IsZero() || distance < bestDistance {
			best = day
			bestDistance = distance
		}
	}
	return best, !best.IsZero()
}

func playbackRequestedAt(query url.Values) (int64, bool) {
	values, ok := query["at"]
	if !ok || len(values) == 0 {
		return 0, false
	}
	parsed, err := strconv.ParseInt(strings.TrimSpace(values[0]), 10, 64)
	if err != nil {
		return 0, false
	}
	return playbackRoundMinute(parsed), true
}

func playbackDayURL(day string) string {
	return playbackBasePath + "?day=" + url.QueryEscape(day)
}

func playbackDayLabel(day time.Time) string {
	return day.Format("2 Jan 2006")
}

func playbackSeekURL(day string, at int64) string {
	return playbackBasePath + "?day=" + url.QueryEscape(day) + "&at=" + strconv.FormatInt(at, 10)
}

func playbackMediaURL(camera string, start, end int64) string {
	return playbackBasePath + "/media/" + url.PathEscape(camera) + "/" +
		strconv.FormatInt(start, 10) + "/" + strconv.FormatInt(end, 10) + "/master.m3u8"
}

func playbackRoundMinute(epoch int64) int64 {
	if epoch < 0 {
		return epoch
	}
	return epoch - epoch%60
}

func playbackWindowEnd(cursor, now int64) int64 {
	end := cursor + playbackWindowSize
	if end > now {
		end = now
	}
	if end <= cursor {
		end = cursor + 1
	}
	return end
}

func playbackHourStart(dayStart time.Time, hour int) time.Time {
	return time.Date(dayStart.Year(), dayStart.Month(), dayStart.Day(), hour, 0, 0, 0, dayStart.Location())
}

// playbackZoneSuffix is the short zone label the player appends to its clock,
// for example "CET (UTC+01:00)" or "UTC".
func playbackZoneSuffix(value time.Time, location *time.Location) string {
	if location == nil {
		location = time.UTC
	}
	zone, offset := value.In(location).Zone()
	if offset == 0 && zone == "UTC" {
		return "UTC"
	}
	sign := "+"
	if offset < 0 {
		sign = "-"
		offset = -offset
	}
	return fmt.Sprintf("%s (UTC%s%02d:%02d)", zone, sign, offset/3600, offset%3600/60)
}

// playbackSetCursor keeps the shared minute, readout and zone offset together.
// The offset belongs to the cursor instant, not to the moment the page loads.
func playbackSetCursor(view *recordingsView, cursor int64, location *time.Location) time.Time {
	local := time.Unix(cursor, 0).In(location)
	view.Cursor = cursor
	view.Clock = local.Format("15:04")
	view.ZoneSuffix = playbackZoneSuffix(local, location)
	view.Readout = view.Clock + " " + view.ZoneSuffix
	return local
}
