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
	playbackBasePath   = BasePath + "/recordings"
	playbackWindowSize = 3600
	playbackPageBudget = 6 * time.Second
	// playbackFutureSlack tolerates the few seconds between the browser clock,
	// the appliance clock, and a segment Frigate closed just now.
	playbackFutureSlack = 60 * time.Second
	// playbackMaxDaySpan bounds an explicit viewer day. A daylight-saving day
	// is 23 or 25 hours; the limit leaves room for a zone that shifts by two.
	playbackMaxDaySpan = 27 * time.Hour
	// playbackZoneCookie carries the IANA zone the browser resolved for this
	// viewer. The value is not a secret and never names the appliance zone.
	playbackZoneCookie = "bittern_ui_time_zone"
)

// recordingTile is one camera in the recorded wall. MediaURL is empty for a
// gap or an unavailable camera, so the page never renders a player that cannot
// play. A hidden pane never gets a tile, so no media session is opened for it.
type recordingTile struct {
	CameraID   string
	CameraName string
	State      string
	StateText  string
	GapText    string
	MediaURL   string
	MediaStart int64
}

// recordingPane is one slot of the recordings wall. It mirrors livePane so the
// page reuses live's wall markup and CSS: a visible occupied pane carries the
// recorded tile, a visible empty pane keeps live's placeholder and camera
// chooser, and a hidden slot carries neither and stays hidden (ADR 0044
// decision 2).
type recordingPane struct {
	Number     int
	Area       string
	PaneID     string
	Visible    bool
	Occupied   bool
	Empty      bool
	CameraID   string
	CameraName string
	Cameras    []liveCameraOption
	Tile       recordingTile
}

// recordingWall is the recordings page's wall chrome. It is resolved from the
// same liveGrid the live wall uses, so the layout cookie, the six layouts and
// the per-pane camera assignment stay one mechanism. The chrome keeps the
// layout picker and carries no full-screen control (ADR 0044 decision 2).
type recordingWall struct {
	Layout      int
	Layouts     []liveLayoutChoice
	LayoutURL   string
	PaneURL     string
	CSRF        string
	NextURL     string
	NotInWall   int
	AutoLayout  int
	LayoutValue string
	Prior       int
	Panes       []recordingPane
}

// recordingDayOption is one entry in the day picker. Start and End are the
// viewer's local midnight instants, so the form sends explicit bounds rather
// than asking the server to assume a calendar day in one fixed zone.
type recordingDayOption struct {
	Value    string
	Label    string
	Start    int64
	End      int64
	Selected bool
	Recorded bool
	Disabled bool
}

// recordingCoverageBucket is one fixed-width cell of the slider's coverage
// track. Seconds is the cell's share of the recorded extent; Recorded is
// "recorded" or "gap". The cell is hourly, so a minute inside an hour never
// becomes a stripe of its own.
type recordingCoverageBucket struct {
	Hour     int
	Recorded string
	Seconds  int64
	Left     float64
	Width    float64
	Label    string
}

// reviewBand is one review item drawn on the recorded rail. A review item is
// non-overlapping per camera and carries a start and an end, so a band spans
// the item's own time rather than a guessed minimum width. Its visible time is
// rendered by the shared time element in the template, not stored here.
type reviewBand struct {
	ID            string
	CameraName    string
	Severity      string
	SeverityLabel string
	Start         int64
	End           int64
	At            time.Time
	Hour          int
	URL           string
}

// reviewHour is one wall-clock hour of the review track. When a band is
// narrower than one CSS pixel the track draws one tick per severity present in
// the hour, so a day-scale rail stays readable without claiming a span.
type reviewHour struct {
	Hour            int
	ReviewCount     int
	ReviewAlert     bool
	ReviewDetection bool
}

// recordingsView is the whole recordings page data.
type recordingsView struct {
	Cameras  []config.Camera
	Tiles    []recordingTile
	Days     []recordingDayOption
	Coverage []recordingCoverageBucket

	// Wall is the recorded wall: live's sixteen pane slots plus the camera and
	// layout controls. CoverageLine restates the merged union as one bounded
	// sentence below the picture, and EventsURL carries the visible day to the
	// review list (PB13, PB20).
	Wall         recordingWall
	CoverageLine string
	EventsURL    string

	// Reviews are the visible day's review items for the wall's cameras. The
	// rail draws them as bands; the coverage line carries the same day to Events,
	// where every item is a row. ReviewHours is the hour lane the marker layer
	// falls back to at day scale.
	Reviews           []reviewBand
	ReviewHours       []reviewHour
	ReviewUnavailable bool
	ReviewMessage     string

	Day           string
	Cursor        int64
	Clock         string
	TimeValue     string
	Readout       string
	RecordedStart int64
	RecordedEnd   int64
	RailStart     time.Time
	RailEnd       time.Time
	WindowEnd     int64
	Now           int64
	DayStart      int64
	DayEnd        int64
	Zone          string
	ZoneLocal     bool
	Retention     int

	HasRange    bool
	NoCameras   bool
	Empty       bool
	Unavailable bool

	UnavailableMessage string

	NoRecordings            bool
	NoRecordingsTitle       string
	NoRecordingsMessage     string
	OutsideRetention        bool
	OutsideRetentionTitle   string
	OutsideRetentionMessage string
	NearestDayLabel         string
	NearestDayURL           string

	Clamped        bool
	ClampedMessage string

	BackURL        string
	ForwardURL     string
	DegradedText   string
	HasUnavailable bool
}

// cameraRecording is one displayed camera's segments for the selected day.
type cameraRecording struct {
	camera    config.Camera
	segments  []playbackSegment
	available bool
}

// playbackInterval is one coverage interval in epoch seconds. The segment
// times are floating point in Frigate's answer, so the rail keeps them as
// floats until it rounds the range bounds to whole minutes.
type playbackInterval struct {
	Start float64
	End   float64
}

// showRecordings renders the recorded wall for one local day and one shared
// wall-clock cursor. The server owns the camera selection, the range bounds,
// and the playlist start; the browser only seeks by loading this page again.
// A requested day or minute is never silently replaced. A day outside the
// retained range keeps its named state; a minute outside the day's recorded
// range opens the nearest recorded minute and names the adjustment.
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
	zone, zoneLocal := playbackViewerZone(r)
	location := timezone.Load(zone)
	now := h.now()
	retention := cfg.Storage.Recording.RetentionDays
	grid := resolveLiveGrid(liveLayoutFromRequest(r), cameras, liveCSRF(r))
	displayed := displayedRecordingCameras(grid, cameras)
	query := r.URL.Query()

	requestedDay := strings.TrimSpace(query.Get("day"))
	startParam, hasStart := playbackRequestedEpoch(query, "start")
	endParam, hasEnd := playbackRequestedEpoch(query, "end")
	dayGiven := requestedDay != "" || (hasStart && hasEnd && endParam > startParam)
	day, dayStart, dayEnd, dayOK := playbackRequestedDay(query, now, location)
	if !dayOK {
		// An unreadable date cannot be named in the picker, so the page falls
		// back to today rather than inventing a day.
		dayGiven = false
		day, dayStart, dayEnd, _ = playbackRequestedDay(url.Values{}, now, location)
	}
	today := playbackDayStart(now, location)
	earliest := playbackEarliestDay(now, location, retention)
	retained := !dayStart.Before(earliest) && !dayStart.After(today)

	view := recordingsView{
		Cameras:   displayed,
		Days:      playbackDayOptions(now, location, retention, nil, day),
		Day:       day,
		Now:       now.Unix(),
		DayStart:  dayStart.Unix(),
		DayEnd:    dayEnd.Unix(),
		Zone:      zone,
		ZoneLocal: zoneLocal,
		Retention: retention,
		Wall: newRecordingWall(grid, playbackDayHref(day,
			dayStart.Unix(), dayEnd.Unix())),
	}
	if len(displayed) == 0 {
		// Every visible pane is empty, but cameras exist. The wall still renders
		// with live's placeholders and camera choosers so a camera can be put on
		// it, and only a device with no camera at all keeps the card above
		// (mirrors LV18). There is no recorded range, so no rail or transport.
		view.Empty = true
		view.Wall.Panes = recordingPanes(grid, nil)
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
	if !dayGiven {
		// The landing day is the newest retained day with footage, not simply
		// today. A day the owner asked for stays asked for, even when it is
		// empty (PB2, ADR 0044 decision 5).
		if newest, ok := playbackNewestRecordedDay(earliest, today, days); ok {
			day = newest.Format("2006-01-02")
			day, dayStart, dayEnd, _ = playbackRequestedDay(url.Values{"day": {day}}, now, location)
			retained = !dayStart.Before(earliest) && !dayStart.After(today)
		}
	}
	view.Day = day
	view.DayStart = dayStart.Unix()
	view.DayEnd = dayEnd.Unix()
	view.Days = playbackDayOptions(now, location, retention, days, day)
	view.Days = playbackIncludeAskedDay(view.Days, dayStart)
	if nearest, ok := playbackNearestRecordedDay(dayStart, earliest, today, days); ok {
		view.NearestDayLabel = playbackDayLabel(nearest)
		view.NearestDayURL = playbackDayURL(nearest)
	}

	// A wall-clock time from the native time entry is resolved against the
	// chosen day, then redirected to the canonical day and at URL. The page
	// keeps one persistent contract, with no second time form in the URL.
	if requestedTime, ok := playbackRequestedTime(query, dayStart); ok {
		if _, atGiven := playbackRequestedAt(query); !atGiven {
			http.Redirect(w, r, playbackSeekURL(day, view.DayStart, view.DayEnd, requestedTime), http.StatusSeeOther)
			return
		}
	}

	requestedAt, atGiven := playbackRequestedAt(query)
	if !retained {
		view.OutsideRetention = true
		view.OutsideRetentionTitle = "That day is outside the retention window"
		view.OutsideRetentionMessage = fmt.Sprintf(
			"%s is outside the %d-day retention window.",
			playbackDayLabel(dayStart), retention,
		)
		cursor := playbackRoundMinute(now.Unix())
		if atGiven {
			cursor = requestedAt
		}
		local := playbackSetCursor(&view, cursor, location)
		if atGiven {
			view.TimeValue = local.Format("15:04")
		}
		h.renderRecordingsPage(w, r, view)
		return
	}

	lower := dayStart.Unix()
	upper := dayEnd.Unix()
	if nowUnix := now.Unix(); nowUnix < upper {
		upper = nowUnix
	}
	recordings := make([]cameraRecording, 0, len(displayed))
	anyUnavailable := false
	for _, camera := range displayed {
		segments, err := client.recordingsBetween(ctx, camera.ID, lower, upper)
		if err != nil {
			recordings = append(recordings, cameraRecording{camera: camera})
			anyUnavailable = true
			continue
		}
		recordings = append(recordings, cameraRecording{
			camera:    camera,
			segments:  segments,
			available: true,
		})
	}

	intervals, minStart, maxEnd, haveFootage := playbackAggregateSegments(recordings, lower, upper)
	if !haveFootage {
		if anyUnavailable {
			h.renderRecordingsUnavailable(w, r, view, "Bittern cannot read every recording for this day. Nothing was changed.")
			return
		}
		view.NoRecordings = true
		view.NoRecordingsTitle = "No recordings on this day"
		view.NoRecordingsMessage = fmt.Sprintf(
			"Bittern has no recording on %s.",
			playbackDayLabel(dayStart),
		)
		cursor := playbackRoundMinute(now.Unix())
		if atGiven {
			cursor = requestedAt
		}
		local := playbackSetCursor(&view, cursor, location)
		if atGiven {
			view.TimeValue = local.Format("15:04")
		}
		h.renderRecordingsPage(w, r, view)
		return
	}

	firstMinute := playbackRoundMinute(minStart)
	recordedEnd := playbackCeilMinute(maxEnd)
	if recordedEnd <= firstMinute {
		recordedEnd = firstMinute + 60
	}
	lastMinute := playbackLastRecordedMinute(maxEnd)
	if lastMinute < firstMinute {
		lastMinute = firstMinute
	}
	cursor := lastMinute
	requestedClock := ""
	if atGiven {
		cursor = requestedAt
		requestedClock = time.Unix(requestedAt, 0).In(location).Format("15:04")
	}
	// An explicit minute outside the day's recorded range is a request, not a
	// dead end. Open the nearest recorded minute and name both values, so the
	// readout, the time field and the URL carry the minute actually opened
	// (PB2, PB3, PB15). A day with no recordings at all keeps its empty state.
	switch {
	case cursor < firstMinute:
		view.Clamped = true
		view.ClampedMessage = fmt.Sprintf(
			"No recording at %s. Opened the first recording at %s.",
			requestedClock, time.Unix(firstMinute, 0).In(location).Format("15:04"),
		)
		cursor = firstMinute
	case cursor > lastMinute:
		view.Clamped = true
		view.ClampedMessage = fmt.Sprintf(
			"No recording at %s. Opened the last recording at %s.",
			requestedClock, time.Unix(lastMinute, 0).In(location).Format("15:04"),
		)
		cursor = lastMinute
	}
	localCursor := playbackSetCursor(&view, cursor, location)
	if atGiven {
		view.TimeValue = localCursor.Format("15:04")
	}
	view.RecordedStart = firstMinute
	view.RecordedEnd = recordedEnd
	view.RailStart = time.Unix(firstMinute, 0).In(location)
	view.RailEnd = time.Unix(recordedEnd, 0).In(location)
	view.Coverage = buildPlaybackCoverageBuckets(intervals, firstMinute, recordedEnd, dayStart)
	view.CoverageLine = playbackCoverageLine(intervals, dayStart)
	view.EventsURL = eventsDayURL(day)

	windowEnd := playbackWindowEnd(cursor, now.Unix())
	view.HasRange = true
	view.WindowEnd = windowEnd
	view.BackURL = playbackSeekURL(day, view.DayStart, view.DayEnd, cursor-60)
	view.ForwardURL = playbackSeekURL(day, view.DayStart, view.DayEnd, cursor+60)
	view.Wall.NextURL = playbackSeekURL(day, view.DayStart, view.DayEnd, cursor)

	tilesByCamera := make(map[string]recordingTile, len(recordings))
	for _, recording := range recordings {
		gapText := fmt.Sprintf("No recording at %s.", localCursor.Format("15:04"))
		tile := recordingTile{
			CameraID:   recording.camera.ID,
			CameraName: recording.camera.Name,
			State:      "gap",
			StateText:  gapText,
			GapText:    gapText,
		}
		switch {
		case !recording.available:
			tile.State = "unavailable"
			tile.StateText = fmt.Sprintf("%s is not available.", recording.camera.Name)
		default:
			// The selected minute must carry media for this camera. An hour
			// summary is too coarse: a gap inside a recorded hour is still a
			// gap, and the page must not render an Opening player for it.
			segment, covered := playbackCoveringSegment(recording.segments, cursor)
			if !covered {
				break
			}
			mediaStart := playbackMediaStart(segment, cursor, windowEnd)
			tile.State = "loading"
			tile.StateText = fmt.Sprintf("Loading recording at %s.", localCursor.Format("15:04"))
			tile.MediaStart = mediaStart
			tile.MediaURL = playbackMediaURL(recording.camera.ID, mediaStart, windowEnd)
		}
		tilesByCamera[recording.camera.ID] = tile
	}
	view.Wall.Panes = recordingPanes(grid, tilesByCamera)
	for _, pane := range grid.Panes {
		if !pane.Visible || !pane.Occupied {
			continue
		}
		if tile, ok := tilesByCamera[pane.CameraID]; ok {
			view.Tiles = append(view.Tiles, tile)
		}
	}
	view.DegradedText = playbackDegradedText(view.Tiles, localCursor)
	for _, tile := range view.Tiles {
		if tile.State == "unavailable" {
			view.HasUnavailable = true
			break
		}
	}

	// One bounded review read covers the visible day and the wall's cameras.
	// It never runs per marker and never runs when the page has no rail.
	reviewCameras := make([]string, 0, len(displayed))
	for _, camera := range displayed {
		reviewCameras = append(reviewCameras, camera.ID)
	}
	reviewClient := newEventsFrigateClient(h.frigateURL)
	reviewItems, reviewErr := reviewClient.reviewItemsFor(ctx, dayStart.Unix(), upper, reviewCameras)
	if reviewErr != nil {
		view.ReviewUnavailable = true
		view.ReviewMessage = "Bittern cannot read the alerts and detections for this day right now. The recording still plays."
	} else {
		view.Reviews = playbackReviewBands(reviewItems, displayed, day, view.DayStart, view.DayEnd, location, minStart, maxEnd, now.Unix())
		view.ReviewHours = playbackReviewHours(view.RailStart, view.RailEnd, view.Reviews)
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
	view.Wall.Panes = nil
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

// newRecordingWall copies live's wall chrome for the recordings page: the six
// layouts, the layout and pane form actions, the form token, the automatic
// layout and the device prior. NextURL is where both forms return after a
// no-JavaScript submit, so a layout or camera change keeps the minute.
func newRecordingWall(grid liveGrid, next string) recordingWall {
	return recordingWall{
		Layout:      grid.Layout,
		Layouts:     grid.Layouts,
		LayoutURL:   grid.LayoutURL,
		PaneURL:     grid.PaneURL,
		CSRF:        grid.CSRF,
		NextURL:     next,
		NotInWall:   grid.NotInWall,
		AutoLayout:  grid.AutoLayout,
		LayoutValue: grid.LayoutValue,
		Prior:       grid.Prior,
	}
}

// recordingPanes renders all sixteen slots the way live does. A hidden slot
// keeps no tile, so its camera opens no media session even though it stays
// assigned; a visible empty slot keeps live's placeholder and camera chooser.
func recordingPanes(grid liveGrid, tiles map[string]recordingTile) []recordingPane {
	panes := make([]recordingPane, 0, len(grid.Panes))
	for _, pane := range grid.Panes {
		recording := recordingPane{
			Number:     pane.Number,
			Area:       pane.Area,
			PaneID:     pane.PaneID,
			Visible:    pane.Visible,
			Occupied:   pane.Occupied,
			Empty:      pane.Empty,
			CameraID:   pane.CameraID,
			CameraName: pane.CameraName,
			Cameras:    pane.Cameras,
		}
		if pane.Visible && pane.Occupied {
			recording.Tile = tiles[pane.CameraID]
		}
		panes = append(panes, recording)
	}
	return panes
}

// playbackAggregateSegments merges the displayed cameras' segments into one
// union of coverage intervals. The rail is the wall's footage, so a minute one
// camera recorded is drawn even when another camera has a gap.
func playbackAggregateSegments(recordings []cameraRecording, lower, upper int64) ([]playbackInterval, int64, int64, bool) {
	intervals := make([]playbackInterval, 0, len(recordings))
	for _, recording := range recordings {
		if !recording.available {
			continue
		}
		for _, segment := range recording.segments {
			start := segment.StartTime
			end := segment.EndTime
			if end <= start {
				continue
			}
			if start < float64(lower) {
				start = float64(lower)
			}
			if end > float64(upper) {
				end = float64(upper)
			}
			if end <= start {
				continue
			}
			intervals = append(intervals, playbackInterval{Start: start, End: end})
		}
	}
	if len(intervals) == 0 {
		return nil, 0, 0, false
	}
	sort.Slice(intervals, func(first, second int) bool {
		if intervals[first].Start != intervals[second].Start {
			return intervals[first].Start < intervals[second].Start
		}
		return intervals[first].End < intervals[second].End
	})
	merged := make([]playbackInterval, 0, len(intervals))
	for _, interval := range intervals {
		if len(merged) == 0 || interval.Start > merged[len(merged)-1].End {
			merged = append(merged, interval)
			continue
		}
		if interval.End > merged[len(merged)-1].End {
			merged[len(merged)-1].End = interval.End
		}
	}
	minStart := int64(math.Floor(merged[0].Start))
	maxEnd := int64(math.Ceil(merged[len(merged)-1].End))
	if maxEnd <= minStart {
		return nil, 0, 0, false
	}
	return merged, minStart, maxEnd, true
}

// playbackCoverageLine restates the rail's coverage as one bounded sentence.
// The union is already merged, so overlapping cameras count once and the
// duration is the union's total, never a sum of camera durations. At most
// three spans are named and the rest is "and more", because one row per span
// turned the page into a long list (PB13). The alerts and detections live on
// Events, which the page links beside this line (PB20).
func playbackCoverageLine(intervals []playbackInterval, dayStart time.Time) string {
	if len(intervals) == 0 {
		return ""
	}
	const maxNamedSpans = 3
	location := dayStart.Location()
	parts := make([]string, 0, len(intervals))
	total := int64(0)
	for _, interval := range intervals {
		from := playbackRoundMinute(int64(math.Floor(interval.Start)))
		to := playbackCeilMinute(int64(math.Ceil(interval.End)))
		if to <= from {
			continue
		}
		total += to - from
		parts = append(parts, fmt.Sprintf(
			"%s to %s",
			time.Unix(from, 0).In(location).Format("15:04"),
			time.Unix(to, 0).In(location).Format("15:04"),
		))
	}
	if len(parts) == 0 {
		return ""
	}
	named := strings.Join(parts, ", ")
	if len(parts) > maxNamedSpans {
		named = strings.Join(parts[:maxNamedSpans], ", ") + " and more"
	}
	return fmt.Sprintf("Recorded coverage %s, %s.", named, playbackDurationLabel(total))
}

// buildPlaybackCoverageBuckets rasterises the merged intervals into hourly
// cells clipped to the recorded extent. A cell is recorded when any footage
// overlaps it; a gap is shown only when a whole cell has no footage. The cell
// count is at most the day's wall-clock hours (25 on a fall-back day), so a
// track never becomes a stripe per segment.
func buildPlaybackCoverageBuckets(intervals []playbackInterval, start, end int64, dayStart time.Time) []recordingCoverageBucket {
	if end <= start || len(intervals) == 0 {
		return nil
	}
	location := dayStart.Location()
	first := time.Unix(start, 0).In(location)
	hourStart := time.Date(first.Year(), first.Month(), first.Day(), first.Hour(), 0, 0, 0, location)
	total := float64(end - start)
	buckets := make([]recordingCoverageBucket, 0, 25)
	for hourStart.Unix() < end {
		bucketStart := hourStart.Unix()
		if bucketStart < start {
			bucketStart = start
		}
		bucketEnd := hourStart.Add(time.Hour).Unix()
		if bucketEnd > end {
			bucketEnd = end
		}
		if bucketEnd <= bucketStart {
			hourStart = hourStart.Add(time.Hour)
			continue
		}
		covered := false
		for _, interval := range intervals {
			if interval.Start < float64(bucketEnd) && interval.End > float64(bucketStart) {
				covered = true
				break
			}
		}
		recorded := "gap"
		if covered {
			recorded = "recorded"
		}
		buckets = append(buckets, recordingCoverageBucket{
			Hour:     hourStart.In(location).Hour(),
			Recorded: recorded,
			Seconds:  bucketEnd - bucketStart,
			Left:     float64(bucketStart-start) / total * 1000,
			Width:    float64(bucketEnd-bucketStart) / total * 1000,
			Label: fmt.Sprintf(
				"%s to %s",
				time.Unix(bucketStart, 0).In(location).Format("15:04"),
				time.Unix(bucketEnd, 0).In(location).Format("15:04"),
			),
		})
		hourStart = hourStart.Add(time.Hour)
	}
	return buckets
}

// playbackCoveringSegment returns the recording row the media window should
// start from for the selected minute. A row that starts a few seconds into
// the minute still covers it, so the first and last minute of a day are not
// reported as gaps just because Frigate opened a segment mid-minute. The
// latest row at or before the minute wins, because it is the shortest pre-roll
// whose file the VOD request can begin at. When every overlapping row starts
// after the minute, the earliest of those is the fallback.
func playbackCoveringSegment(segments []playbackSegment, minute int64) (playbackSegment, bool) {
	var before playbackSegment
	var after playbackSegment
	haveBefore := false
	haveAfter := false
	for _, segment := range segments {
		start := int64(math.Floor(segment.StartTime))
		finish := int64(math.Ceil(segment.EndTime))
		if start >= minute+60 || finish <= minute {
			continue
		}
		if start <= minute {
			if !haveBefore || start > int64(math.Floor(before.StartTime)) {
				before = segment
				haveBefore = true
			}
			continue
		}
		if !haveAfter || start < int64(math.Floor(after.StartTime)) {
			after = segment
			haveAfter = true
		}
	}
	if haveBefore {
		return before, true
	}
	return after, haveAfter
}

// playbackMediaStart is the first instant the VOD playlist can be asked for
// without exceeding the media window ceiling. It is the covering recording
// row's start when it fits; otherwise the earliest instant inside the ceiling.
// The browser computes the wall clock from this instant plus currentTime.
func playbackMediaStart(segment playbackSegment, cursor, windowEnd int64) int64 {
	start := int64(math.Floor(segment.StartTime))
	if start > cursor {
		start = cursor
	}
	if windowEnd-start > playbackMediaMaxWindow {
		start = windowEnd - playbackMediaMaxWindow
	}
	if start > cursor {
		start = cursor
	}
	if start < 0 {
		start = 0
	}
	return start
}

func playbackDurationLabel(seconds int64) string {
	if seconds < 60 {
		return "less than a minute"
	}
	minutes := seconds / 60
	remainderSeconds := seconds % 60
	if minutes < 60 {
		label := playbackCount(minutes, "minute")
		if remainderSeconds != 0 {
			label += " " + playbackCount(remainderSeconds, "second")
		}
		return label
	}
	hours := minutes / 60
	remainderMinutes := minutes % 60
	label := playbackCount(hours, "hour")
	if remainderMinutes != 0 {
		label += " " + playbackCount(remainderMinutes, "minute")
	}
	if remainderSeconds != 0 {
		label += " " + playbackCount(remainderSeconds, "second")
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

// playbackReviewBands turns the day's review rows into the bands the rail can
// draw. It keeps only rows for the wall's cameras whose start falls inside the
// recorded range, because the rail names starts: an item that began before the
// first recorded minute cannot be sought from this rail and stays on Events.
// The end is clamped to the rail so a band never claims time the rail does not
// show. A review item is non-overlapping per camera, which is why its own start
// and end are the band's span.
func playbackReviewBands(items []reviewItem, cameras []config.Camera, day string, dayStart, dayEnd int64, location *time.Location, railStart, railEnd, now int64) []reviewBand {
	names := make(map[string]string, len(cameras))
	for _, camera := range cameras {
		names[camera.ID] = camera.Name
	}
	bands := make([]reviewBand, 0, len(items))
	for _, item := range items {
		cameraName, ok := names[item.Camera]
		if !ok {
			continue
		}
		start := int64(math.Floor(item.StartTime))
		if start < 0 || start < railStart || start >= railEnd {
			continue
		}
		inProgress := item.EndTime == nil
		end := now
		if !inProgress {
			end = int64(math.Ceil(*item.EndTime))
		}
		if end <= start {
			if !inProgress {
				continue
			}
			end = start + 1
		}
		if end > railEnd {
			end = railEnd
		}
		if end <= start {
			continue
		}
		severity := strings.ToLower(strings.TrimSpace(item.Severity))
		pattern := "detection"
		if severity == "alert" {
			pattern = "alert"
		}
		local := time.Unix(start, 0).In(location)
		bands = append(bands, reviewBand{
			ID:            item.ID,
			CameraName:    cameraName,
			Severity:      pattern,
			SeverityLabel: eventsSeverityLabel(severity),
			Start:         start,
			End:           end,
			At:            local,
			Hour:          local.Hour(),
			URL:           playbackSeekURL(day, dayStart, dayEnd, start),
		})
	}
	sort.SliceStable(bands, func(left, right int) bool {
		if bands[left].Start != bands[right].Start {
			return bands[left].Start < bands[right].Start
		}
		if bands[left].CameraName != bands[right].CameraName {
			return bands[left].CameraName < bands[right].CameraName
		}
		return bands[left].ID < bands[right].ID
	})
	return bands
}

// playbackMarkReviewHours counts the bands that start in each timeline hour.
// Each severity present in the hour keeps its own tick, so a day-scale hour
// that holds both an alert and a detection draws both patterns; the details
// list names every item and severity.
func playbackMarkReviewHours(cells []reviewHour, bands []reviewBand) {
	for _, band := range bands {
		for index := range cells {
			if cells[index].Hour != band.Hour {
				continue
			}
			cells[index].ReviewCount++
			if band.Severity == "alert" {
				cells[index].ReviewAlert = true
			} else {
				cells[index].ReviewDetection = true
			}
		}
	}
}

// playbackReviewHours builds the review lane's hour cells from the rail's
// first and last recorded hour, then marks each hour a band starts in. The
// lane is separate from the coverage spans, so it still has one cell per hour
// when a day-scale span is the only drawn mark.
func playbackReviewHours(railStart, railEnd time.Time, bands []reviewBand) []reviewHour {
	if railEnd.Before(railStart) {
		return nil
	}
	// The lane covers every wall-clock hour the rail touches. A rail that ends
	// exactly on the hour does not touch the next one.
	hours := int(railEnd.Sub(railStart).Hours())
	if railEnd.Minute() == 0 && railEnd.Second() == 0 && railEnd.Nanosecond() == 0 && hours > 0 {
		hours--
	}
	first := railStart.Hour()
	cells := make([]reviewHour, 0, hours+1)
	for offset := 0; offset <= hours; offset++ {
		cells = append(cells, reviewHour{Hour: (first + offset) % 24})
	}
	playbackMarkReviewHours(cells, bands)
	return cells
}

// playbackViewerZone reads the browser's resolved IANA zone from its cookie.
// An absent, unreadable, or unknown value falls back to UTC and is reported as
// a fallback, never as the viewer's local zone.
func playbackViewerZone(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(playbackZoneCookie)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return timezone.Default, false
	}
	value, err := url.QueryUnescape(cookie.Value)
	if err != nil {
		value = cookie.Value
	}
	value = timezone.Normalize(value)
	zone := strings.TrimSpace(value)
	if !timezone.Valid(zone) {
		return timezone.Default, false
	}
	return zone, true
}

// playbackRequestedDay prefers the explicit start and end instants the browser
// computed for its local day. The day string is only a readable label and a
// fallback for a bookmark or a browser without JavaScript; it is never assumed
// to be a UTC calendar day.
func playbackRequestedDay(query url.Values, now time.Time, location *time.Location) (string, time.Time, time.Time, bool) {
	start, hasStart := playbackRequestedEpoch(query, "start")
	end, hasEnd := playbackRequestedEpoch(query, "end")
	if hasStart && hasEnd && end > start && end-start <= int64(playbackMaxDaySpan/time.Second) {
		startTime := time.Unix(start, 0).In(location)
		endTime := time.Unix(end, 0).In(location)
		return startTime.Format("2006-01-02"), startTime, endTime, true
	}
	value := strings.TrimSpace(query.Get("day"))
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

func playbackRequestedEpoch(query url.Values, name string) (int64, bool) {
	value := strings.TrimSpace(query.Get(name))
	if value == "" {
		return 0, false
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil || parsed < 0 {
		return 0, false
	}
	return parsed, true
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
			Start:    day.Unix(),
			End:      day.AddDate(0, 0, 1).Unix(),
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
		Start:    asked.Unix(),
		End:      asked.AddDate(0, 0, 1).Unix(),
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

// playbackNewestRecordedDay is the landing day when the URL carries no day.
func playbackNewestRecordedDay(earliest, today time.Time, recorded map[string]bool) (time.Time, bool) {
	for day := today; !day.Before(earliest); day = day.AddDate(0, 0, -1) {
		if recorded[day.Format("2006-01-02")] {
			return day, true
		}
	}
	return time.Time{}, false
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

// playbackRequestedTime resolves the native time entry's HH:MM against the
// selected local day. The result is the epoch minute the canonical at
// parameter carries.
func playbackRequestedTime(query url.Values, dayStart time.Time) (int64, bool) {
	values, ok := query["time"]
	if !ok || len(values) == 0 {
		return 0, false
	}
	value := strings.TrimSpace(values[0])
	parts := strings.Split(value, ":")
	if len(parts) != 2 || len(parts[0]) != 2 || len(parts[1]) != 2 {
		return 0, false
	}
	hour, hourErr := strconv.Atoi(parts[0])
	minute, minuteErr := strconv.Atoi(parts[1])
	if hourErr != nil || minuteErr != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return 0, false
	}
	local := time.Date(dayStart.Year(), dayStart.Month(), dayStart.Day(), hour, minute, 0, 0, dayStart.Location())
	return local.Unix(), true
}

func playbackDayURL(day time.Time) string {
	return playbackDayHref(day.Format("2006-01-02"), day.Unix(), day.AddDate(0, 0, 1).Unix())
}

func playbackDayHref(day string, start, end int64) string {
	return playbackBasePath + "?day=" + url.QueryEscape(day) +
		"&start=" + strconv.FormatInt(start, 10) +
		"&end=" + strconv.FormatInt(end, 10)
}

func playbackDayLabel(day time.Time) string {
	return day.Format("2 Jan 2006")
}

func playbackSeekURL(day string, start, end, at int64) string {
	return playbackDayHref(day, start, end) + "&at=" + strconv.FormatInt(at, 10)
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

func playbackCeilMinute(epoch int64) int64 {
	if epoch <= 0 {
		return epoch
	}
	if epoch%60 == 0 {
		return epoch
	}
	return epoch + (60 - epoch%60)
}

func playbackLastRecordedMinute(end int64) int64 {
	ceiling := playbackCeilMinute(end)
	if ceiling <= 0 {
		return 0
	}
	return ceiling - 60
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

// playbackSetCursor keeps the shared minute and the local readout together.
// The zone is named once at the top of the page, not repeated beside every
// minute; the day and the cursor still resolve through the IANA location.
func playbackSetCursor(view *recordingsView, cursor int64, location *time.Location) time.Time {
	local := time.Unix(cursor, 0).In(location)
	view.Cursor = cursor
	view.Clock = local.Format("15:04")
	view.Readout = view.Clock
	return local
}
