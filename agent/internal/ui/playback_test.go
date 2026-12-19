package ui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// playbackFrigateStub is a loopback Frigate fixture for the recordings page and
// media proxy. It records the paths, query strings and Range headers the
// handlers build so a test can assert the browser never supplied them.
type playbackFrigateStub struct {
	mu sync.Mutex

	days             map[string]bool
	daysStatus       int
	summaries        map[string][]playbackDaySummary
	summaryStatus    map[string]int
	segments         map[string][]playbackSegment
	recordingsStatus int
	review           []reviewItem
	reviewStatus     int

	playlist       string
	playlists      map[string]string
	playlistStatus int
	segmentBody    string
	segmentStatus  int
	segmentHeaders map[string]string

	requests  []string
	lastPath  string
	lastQuery string
	lastRange string
}

func (s *playbackFrigateStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, r.URL.RequestURI())
	s.lastPath = r.URL.Path
	s.lastQuery = r.URL.RawQuery
	s.lastRange = r.Header.Get("Range")

	path := strings.TrimSuffix(r.URL.Path, "/")
	switch {
	case path == "/api/review":
		if s.reviewStatus != 0 {
			w.WriteHeader(s.reviewStatus)
			return
		}
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
		rows := make([]reviewItem, 0, len(s.review))
		for _, item := range s.review {
			if item.StartTime >= float64(before) {
				continue
			}
			if item.EndTime != nil && *item.EndTime <= float64(after) {
				continue
			}
			if r.URL.Query().Get("cameras") != "" && !strings.Contains(r.URL.Query().Get("cameras")+",", item.Camera+",") {
				continue
			}
			rows = append(rows, item)
		}
		_ = json.NewEncoder(w).Encode(rows)
	case path == "/api/recordings/summary":
		if s.daysStatus != 0 {
			w.WriteHeader(s.daysStatus)
			return
		}
		_ = json.NewEncoder(w).Encode(s.days)
	case strings.HasSuffix(path, "/recordings/summary"):
		camera := strings.TrimSuffix(strings.TrimPrefix(path, "/api/"), "/recordings/summary")
		if status := s.summaryStatus[camera]; status != 0 {
			w.WriteHeader(status)
			return
		}
		_ = json.NewEncoder(w).Encode(s.summaries[camera])
	case strings.HasSuffix(path, "/recordings"):
		camera := strings.TrimSuffix(strings.TrimPrefix(path, "/api/"), "/recordings")
		if s.recordingsStatus != 0 {
			w.WriteHeader(s.recordingsStatus)
			return
		}
		_ = json.NewEncoder(w).Encode(s.segments[camera])
	case strings.HasPrefix(path, "/vod/"):
		file := path[strings.LastIndex(path, "/")+1:]
		if body, ok := s.playlists[file]; ok {
			status := s.playlistStatus
			if status == 0 {
				status = http.StatusOK
			}
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
			return
		}
		if s.playlist != "" {
			status := s.playlistStatus
			if status == 0 {
				status = http.StatusOK
			}
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(s.playlist))
			return
		}
		status := s.segmentStatus
		if status == 0 {
			status = http.StatusOK
		}
		for name, value := range s.segmentHeaders {
			w.Header().Set(name, value)
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(s.segmentBody))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

type playbackCameraSeed struct {
	ID      string
	Name    string
	Address string
	Enabled *bool
}

func boolPtr(value bool) *bool { return &value }

func writePlaybackFixture(t *testing.T, zone string, retention int, cameras ...playbackCameraSeed) (string, string) {
	t.Helper()
	data := applierFixture
	data = strings.Replace(data, "timezone: UTC", "timezone: "+zone, 1)
	data = strings.Replace(data, "retention_days: 14", fmt.Sprintf("retention_days: %d", retention), 1)
	var block strings.Builder
	var secretBlock strings.Builder
	block.WriteString("cameras:\n")
	secretBlock.WriteString("cameras:\n")
	for index, camera := range cameras {
		address := camera.Address
		if address == "" {
			address = fmt.Sprintf("10.77.0.%d", 20+index)
		}
		name := camera.Name
		if name == "" {
			name = camera.ID
		}
		fmt.Fprintf(&block, "  - id: %s\n    name: %s\n    address: %s\n    rtsp_port: 554\n    rtsp_path: /stream1\n    credentials_ref: cameras.%s.rtsp_url\n", camera.ID, name, address, camera.ID)
		if camera.Enabled != nil {
			fmt.Fprintf(&block, "    enabled: %t\n", *camera.Enabled)
		}
		fmt.Fprintf(&secretBlock, "  %s:\n    rtsp_url: rtsp://viewer:secret@%s:554/stream1\n", camera.ID, address)
	}
	if len(cameras) == 0 {
		block.WriteString("  []\n")
	}
	data = strings.Replace(data, "cameras: []\n", block.String(), 1)
	configPath := filepath.Join(t.TempDir(), "appliance.yaml")
	if err := os.WriteFile(configPath, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	secretsPath := filepath.Join(t.TempDir(), "secrets.yaml")
	if err := os.WriteFile(secretsPath, []byte(secretBlock.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return configPath, secretsPath
}

func playbackStart(t *testing.T, location *time.Location, year int, month time.Month, day, hour, minute int) int64 {
	t.Helper()
	return time.Date(year, month, day, hour, minute, 0, 0, location).Unix()
}

var playbackCursorPattern = regexp.MustCompile(`id="playback-cursor"[^>]*min="([0-9]+)"[^>]*max="([0-9]+)"[^>]*value="([0-9]+)"`)

func playbackCursorValues(t *testing.T, body string) (int64, int64, int64) {
	t.Helper()
	match := playbackCursorPattern.FindStringSubmatch(body)
	if len(match) != 4 {
		t.Fatalf("page has no range input with bounds and value:\n%s", body)
	}
	min, _ := strconv.ParseInt(match[1], 10, 64)
	max, _ := strconv.ParseInt(match[2], 10, 64)
	value, _ := strconv.ParseInt(match[3], 10, 64)
	return min, max, value
}

func setPlaybackZone(t *testing.T, client *http.Client, serverURL, zone string) {
	t.Helper()
	u, err := url.Parse(serverURL)
	if err != nil {
		t.Fatal(err)
	}
	client.Jar.SetCookies(u, []*http.Cookie{{
		Name:  playbackZoneCookie,
		Value: zone,
		Path:  "/ui",
	}})
}

func TestRecordingsPageSpeedControlDefaultsToOneX(t *testing.T) {
	configPath, secretsPath := writePlaybackFixture(t, "UTC", 14, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	stub := &playbackFrigateStub{
		days: map[string]bool{"2026-11-14": true},
		segments: map[string][]playbackSegment{
			"front_door": {{StartTime: float64(playbackStart(t, time.UTC, 2026, 11, 14, 10, 0)), EndTime: float64(playbackStart(t, time.UTC, 2026, 11, 14, 11, 0))}},
		},
	}
	frigate := httptest.NewServer(stub)
	defer frigate.Close()
	server, client := newTestServer(t, Options{
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		FrigateURL:  frigate.URL,
	})

	setPlaybackZone(t, client, server.URL, "UTC")
	_, body := getPage(t, client, server.URL+"/ui/recordings?day=2026-11-14&at="+strconv.FormatInt(playbackStart(t, time.UTC, 2026, 11, 14, 10, 30), 10))
	assertContains(t, body,
		`<div class="playback-speed-field">`,
		`<label for="recordings-speed">Speed</label>`,
		`<select id="recordings-speed">`,
		`<option value="1" selected="selected">1x</option>`,
		`<option value="1.5">1.5x</option>`,
		`<option value="2">2x</option>`,
	)
}

func TestRecordingsPageBoundsAndDefaultCursor(t *testing.T) {
	configPath, secretsPath := writePlaybackFixture(t, "UTC", 14, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	stub := &playbackFrigateStub{
		days: map[string]bool{"2026-11-14": true},
		segments: map[string][]playbackSegment{
			"front_door": {{StartTime: float64(playbackStart(t, time.UTC, 2026, 11, 14, 8, 10)), EndTime: float64(playbackStart(t, time.UTC, 2026, 11, 14, 11, 59))}},
		},
	}
	frigate := httptest.NewServer(stub)
	defer frigate.Close()
	server, client := newTestServer(t, Options{
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		FrigateURL:  frigate.URL,
	})

	status, body := getPage(t, client, server.URL+"/ui/recordings")
	if status != http.StatusOK {
		t.Fatalf("recordings status = %d\n%s", status, body)
	}
	assertContains(t, body,
		`<body class="recordings-page">`,
		"<h1>Recordings</h1>",
		`href="/ui/live"`,
		`id="recordings-back"`,
		`<form id="playback-controls" method="get" action="/ui/recordings"`,
		`<label for="playback-time">Time</label>`,
		`<input type="time" id="playback-time" name="time" step="60"`,
		`<button type="submit" id="playback-show" class="button secondary">Open</button>`,
		`id="playback-clock"`,
		`aria-valuetext="11:58"`,
		`>11:58</output>`,
		`data-local-time-zone="true"`,
		`Times are shown in UTC because this page needs JavaScript`,
		`<noscript><p class="hint">Playing a recording needs JavaScript.</p><div class="action-links"><a href="/ui/live">Live</a></div></noscript>`,
		`data-day-start="`+strconv.FormatInt(playbackStart(t, time.UTC, 2026, 11, 14, 0, 0), 10)+`"`,
		`data-playback-start="`+strconv.FormatInt(playbackStart(t, time.UTC, 2026, 11, 14, 0, 0), 10)+`"`,
		`data-playback-end="`+strconv.FormatInt(playbackStart(t, time.UTC, 2026, 11, 15, 0, 0), 10)+`"`,
		`data-start="`+strconv.FormatInt(playbackStart(t, time.UTC, 2026, 11, 14, 0, 0), 10)+`"`,
		`<div id="playback-coverage" class="playback-coverage" aria-hidden="true">`,
		`<label for="playback-cursor" class="playback-range-label">Recorded time</label>`,
		`data-local-time-format="time">08:10 UTC</time>`,
		`data-local-time-format="time">11:59 UTC</time>`,
		`aria-label="Recording controls"`,
	)
	if strings.Contains(body, "11:58:00") {
		t.Fatal("the visible readout still shows seconds")
	}
	if strings.Contains(body, "Recorded playback") {
		t.Fatal("the transport uses the internal playback word")
	}
	if strings.Contains(body, "Show this time") {
		t.Fatal("recordings page still uses the old submit label")
	}
	for _, form := range regexp.MustCompile(`(?s)<form[^>]*method="get"[^>]*>.*?</form>`).FindAllString(body, -1) {
		if strings.Contains(form, `name="csrf_token"`) {
			t.Fatal("a GET form carries a CSRF token")
		}
	}
	if strings.Contains(body, `controls="controls"`) {
		t.Fatal("a tile video has its own transport controls")
	}
	if strings.Contains(body, `value="2026-11-13"`) {
		t.Fatal("the day picker lists a retained day without recordings")
	}
	coverageAt := strings.Index(body, `id="playback-coverage"`)
	transportAt := strings.Index(body, `class="recordings-transport"`)
	gridAt := strings.Index(body, `id="playback-grid"`)
	if coverageAt < 0 || transportAt < 0 || gridAt < 0 || !(transportAt < coverageAt && coverageAt < gridAt) {
		t.Fatalf("transport, coverage and wall order = %d, %d, %d", transportAt, coverageAt, gridAt)
	}
	min, max, cursor := playbackCursorValues(t, body)
	recordMin := playbackStart(t, time.UTC, 2026, 11, 14, 8, 10)
	recordMax := playbackStart(t, time.UTC, 2026, 11, 14, 11, 59)
	wantCursor := playbackStart(t, time.UTC, 2026, 11, 14, 11, 58)
	if min != recordMin || max != recordMax {
		t.Fatalf("range bounds = %d..%d, want %d..%d", min, max, recordMin, recordMax)
	}
	if cursor != wantCursor {
		t.Fatalf("default cursor = %d, want %d", cursor, wantCursor)
	}
	mediaStart := playbackStart(t, time.UTC, 2026, 11, 14, 10, 0)
	assertContains(t, body,
		`data-playback-camera="front_door" data-playback-state="loading"`,
		`data-playback-gap="No recording at 11:58."`,
		`data-playback-media-start="`+strconv.FormatInt(mediaStart, 10)+`"`,
		`data-hour="8" data-recorded="recorded"`,
		`data-hour="11" data-recorded="recorded"`,
		`/ui/recordings/media/front_door/`+strconv.FormatInt(mediaStart, 10)+`/`+strconv.FormatInt(testNow.Unix(), 10)+`/master.m3u8`,
		`<p class="playback-coverage-line">Recorded coverage 08:10 to 11:59, 3 hours 49 minutes.`,
		`href="/ui/events?day=2026-11-14">Open events</a>`,
		`data-recordings-wall="true"`,
		`data-layout="1"`,
		`data-live-layout-value="auto"`,
		`data-live-layout-form="true"`,
		`data-live-layout-buttons="true"`,
		`name="next" value="`+strings.ReplaceAll(playbackSeekURL("2026-11-14",
			playbackStart(t, time.UTC, 2026, 11, 14, 0, 0),
			playbackStart(t, time.UTC, 2026, 11, 15, 0, 0),
			wantCursor), "&", "&amp;")+`"`,
	)
	if strings.Contains(body, `class="disclosure playback-details"`) {
		t.Fatal("the recordings wall still renders the coverage disclosure")
	}
	if strings.Contains(body, `data-live-layout-radios="true"`) {
		t.Fatal("the recordings layout form still renders live's hidden radio group")
	}
	if count := strings.Count(body, `data-playback-pane=`); count != 16 {
		t.Fatalf("the wall rendered %d pane slots, want all sixteen", count)
	}
	if count := strings.Count(body, `hidden="hidden"`); count == 0 {
		t.Fatal("a one-pane wall did not render its hidden slots")
	}

	asked := playbackStart(t, time.UTC, 2026, 11, 14, 8, 30)
	_, _, cursor = playbackCursorValues(t, getPageBody(t, client, server.URL+"/ui/recordings?day=2026-11-14&at="+strconv.FormatInt(asked, 10)))
	if cursor != asked {
		t.Fatalf("asked cursor = %d", cursor)
	}

	body = getPageBody(t, client, server.URL+"/ui/recordings?day=2026-11-14&at=1")
	assertContains(t, body,
		`id="recordings-clamped"`,
		`role="status"`,
		"No recording at 00:00. Opened the first recording at 08:10.",
		`aria-valuetext="08:10"`,
		`>08:10</output>`,
		`id="playback-time" name="time" step="60" value="08:10"`,
		`id="playback-grid"`,
		`<video`,
		`id="playback-day"`,
	)
	if strings.Contains(body, `id="recordings-out-of-day"`) {
		t.Fatal("an out-of-day minute still renders the old dead end")
	}
	min, max, cursor = playbackCursorValues(t, body)
	if min != recordMin || max != recordMax || cursor != recordMin {
		t.Fatalf("first clamp range = %d..%d at %d, want %d..%d at %d", min, max, cursor, recordMin, recordMax, recordMin)
	}
	body = getPageBody(t, client, server.URL+"/ui/recordings?day=2026-11-14&at=9999999999")
	assertContains(t, body,
		`id="recordings-clamped"`,
		"No recording at 17:46. Opened the last recording at 11:58.",
		`aria-valuetext="11:58"`,
		`>11:58</output>`,
		`id="playback-time" name="time" step="60" value="11:58"`,
		`id="playback-grid"`,
	)
	min, max, cursor = playbackCursorValues(t, body)
	if min != recordMin || max != recordMax || cursor != wantCursor {
		t.Fatalf("last clamp range = %d..%d at %d, want %d..%d at %d", min, max, cursor, recordMin, recordMax, wantCursor)
	}

	for _, asked := range []string{"2020-01-01", "2030-01-01"} {
		body = getPageBody(t, client, server.URL+"/ui/recordings?day="+asked)
		assertContains(t, body,
			`value="`+asked+`" data-start="`,
			`id="recordings-outside-retention"`,
			`data-requested-day="`+asked+`"`,
			"That day is outside the retention window",
			`is outside the 14-day retention window.`,
			`href="/ui/recordings?day=2026-11-14&amp;start=`+strconv.FormatInt(playbackStart(t, time.UTC, 2026, 11, 14, 0, 0), 10)+`&amp;end=`+strconv.FormatInt(playbackStart(t, time.UTC, 2026, 11, 15, 0, 0), 10)+`"`,
		)
		if strings.Contains(body, `id="playback-cursor"`) || strings.Contains(body, `id="playback-timeline"`) || strings.Contains(body, `<video`) {
			t.Fatal("a day outside retention still renders a range, rail or player")
		}
	}
}

func TestRecordingsPageClampsToTheNearestRecordedMinute(t *testing.T) {
	configPath, secretsPath := writePlaybackFixture(t, "UTC", 14, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	segments := map[string][]playbackSegment{
		"front_door": {{
			// The row runs through 09:30 and 30 seconds, so 09:30 is the last
			// minute that carries footage and 09:27 is the first.
			StartTime: float64(playbackStart(t, time.UTC, 2026, 11, 14, 9, 27)),
			EndTime:   float64(playbackStart(t, time.UTC, 2026, 11, 14, 9, 30) + 30),
		}},
	}
	stub := &playbackFrigateStub{
		days:     map[string]bool{"2026-11-14": true},
		segments: segments,
	}
	frigate := httptest.NewServer(stub)
	defer frigate.Close()
	server, client := newTestServer(t, Options{
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		FrigateURL:  frigate.URL,
	})
	at := func(hour, minute int) int64 {
		return playbackStart(t, time.UTC, 2026, 11, 14, hour, minute)
	}

	body := getPageBody(t, client, server.URL+"/ui/recordings?day=2026-11-14&at="+strconv.FormatInt(at(19, 0), 10))
	assertContains(t, body,
		`id="recordings-clamped"`,
		"No recording at 19:00. Opened the last recording at 09:30.",
		`aria-valuetext="09:30"`,
		`>09:30</output>`,
		`id="playback-time" name="time" step="60" value="09:30"`,
		`id="playback-grid"`,
	)
	if min, max, cursor := playbackCursorValues(t, body); min != at(9, 27) || max != at(9, 31) || cursor != at(9, 30) {
		t.Fatalf("last clamp range = %d..%d at %d", min, max, cursor)
	}

	body = getPageBody(t, client, server.URL+"/ui/recordings?day=2026-11-14&at="+strconv.FormatInt(at(1, 0), 10))
	assertContains(t, body,
		`id="recordings-clamped"`,
		"No recording at 01:00. Opened the first recording at 09:27.",
		`aria-valuetext="09:27"`,
		`>09:27</output>`,
		`id="playback-time" name="time" step="60" value="09:27"`,
		`id="playback-grid"`,
	)
	if min, max, cursor := playbackCursorValues(t, body); min != at(9, 27) || max != at(9, 31) || cursor != at(9, 27) {
		t.Fatalf("first clamp range = %d..%d at %d", min, max, cursor)
	}

	body = getPageBody(t, client, server.URL+"/ui/recordings?day=2026-11-14&at="+strconv.FormatInt(at(9, 28), 10))
	if strings.Contains(body, `id="recordings-clamped"`) {
		t.Fatal("an in-range explicit minute was reported as clamped")
	}
	assertContains(t, body,
		`aria-valuetext="09:28"`,
		`>09:28</output>`,
		`id="playback-time" name="time" step="60" value="09:28"`,
		`id="playback-grid"`,
	)

	body = getPageBody(t, client, server.URL+"/ui/recordings?day=2026-11-13&at="+strconv.FormatInt(at(19, 0), 10))
	assertContains(t, body,
		`id="recordings-no-recordings"`,
		"Bittern has no recording on 13 Nov 2026.",
	)
	if strings.Contains(body, `id="recordings-clamped"`) || strings.Contains(body, `id="playback-grid"`) {
		t.Fatal("a day with no recordings was clamped to a player")
	}
}

func TestRecordingsPageTimezoneAndDaylightSaving(t *testing.T) {
	location, _ := time.LoadLocation("Europe/Berlin")
	now := time.Date(2026, 3, 29, 12, 0, 0, 0, time.UTC)
	configPath, secretsPath := writePlaybackFixture(t, "Europe/Berlin", 14, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	stub := &playbackFrigateStub{
		days: map[string]bool{"2026-03-29": true},
		summaries: map[string][]playbackDaySummary{
			"front_door": {{Day: "2026-03-29", Hours: []playbackHourSummary{{Hour: "10", Duration: 1800}}}},
		},
		segments: map[string][]playbackSegment{
			"front_door": {{StartTime: float64(playbackStart(t, location, 2026, 3, 29, 10, 0)), EndTime: float64(playbackStart(t, location, 2026, 3, 29, 10, 30))}},
		},
	}
	frigate := httptest.NewServer(stub)
	defer frigate.Close()
	server, client := newTestServer(t, Options{
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		FrigateURL:  frigate.URL,
		Now:         func() time.Time { return now },
	})
	setPlaybackZone(t, client, server.URL, "Europe/Berlin")
	body := getPageBody(t, client, server.URL+"/ui/recordings?day=2026-03-29")
	dayStart := time.Date(2026, 3, 29, 0, 0, 0, 0, location)
	dayEnd := time.Date(2026, 3, 30, 0, 0, 0, 0, location)
	if dayEnd.Sub(dayStart) != 23*time.Hour {
		t.Fatalf("spring-forward day = %s, want 23h", dayEnd.Sub(dayStart))
	}
	assertContains(t, body,
		`data-day-start="`+strconv.FormatInt(dayStart.Unix(), 10)+`"`,
		`data-day-end="`+strconv.FormatInt(dayEnd.Unix(), 10)+`"`,
	)
	fallStart := time.Date(2026, 10, 25, 0, 0, 0, 0, location)
	fallEnd := time.Date(2026, 10, 26, 0, 0, 0, 0, location)
	if fallEnd.Sub(fallStart) != 25*time.Hour {
		t.Fatalf("fall-back day = %s, want 25h", fallEnd.Sub(fallStart))
	}
	fallNow := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	_, _, fallEnd, _ = playbackRequestedDay(url.Values{"day": {"2026-10-25"}}, fallNow, location)
	if fallEnd.Sub(fallStart) != 25*time.Hour {
		t.Fatalf("playbackRequestedDay fall-back end = %s, want 25h", fallEnd.Sub(fallStart))
	}
	if navSection("/ui/recordings") != "recordings" {
		t.Fatal("recordings is not a nav section")
	}
}

func TestRecordingsPageNamesTheViewerZoneAndRendersLocalTime(t *testing.T) {
	location, _ := time.LoadLocation("Europe/Berlin")
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	configPath, secretsPath := writePlaybackFixture(t, "UTC", 3650, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	stub := &playbackFrigateStub{
		days: map[string]bool{"2026-07-01": true},
		segments: map[string][]playbackSegment{
			"front_door": {{StartTime: float64(playbackStart(t, location, 2026, 7, 1, 10, 0)), EndTime: float64(playbackStart(t, location, 2026, 7, 1, 10, 31))}},
		},
	}
	frigate := httptest.NewServer(stub)
	defer frigate.Close()
	server, client := newTestServer(t, Options{
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		FrigateURL:  frigate.URL,
		Now:         func() time.Time { return now },
	})
	setPlaybackZone(t, client, server.URL, "Europe/Berlin")
	body := getPageBody(t, client, server.URL+"/ui/recordings?day=2026-07-01")
	assertContains(t, body,
		`data-recordings-zone="Europe/Berlin"`,
		`data-recordings-zone-local="true"`,
		`aria-valuetext="10:30"`,
		`>10:30</output>`,
	)
	if strings.Contains(body, "CEST") || strings.Contains(body, "CET (") {
		t.Fatal("the page still appends a zone suffix to every minute")
	}
}

func TestPlaybackRequestedDayUsesExplicitInstantsAndDST(t *testing.T) {
	location, _ := time.LoadLocation("Europe/Berlin")
	spring := time.Date(2026, 3, 29, 12, 0, 0, 0, time.UTC)
	fall := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	for _, testCase := range []struct {
		name  string
		now   time.Time
		day   string
		hours time.Duration
	}{
		{name: "spring forward", now: spring, day: "2026-03-29", hours: 23 * time.Hour},
		{name: "fall back", now: fall, day: "2026-10-25", hours: 25 * time.Hour},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			day, start, end, ok := playbackRequestedDay(url.Values{"day": {testCase.day}}, testCase.now, location)
			if !ok || day != testCase.day {
				t.Fatalf("day = %q, ok = %t", day, ok)
			}
			if got := end.Sub(start); got != testCase.hours {
				t.Fatalf("day length = %s, want %s", got, testCase.hours)
			}
			startValue := strconv.FormatInt(start.Unix(), 10)
			endValue := strconv.FormatInt(end.Unix(), 10)
			_, explicitStart, explicitEnd, ok := playbackRequestedDay(url.Values{
				"day":   {testCase.day},
				"start": {startValue},
				"end":   {endValue},
			}, testCase.now, location)
			if !ok || explicitStart.Unix() != start.Unix() || explicitEnd.Unix() != end.Unix() {
				t.Fatalf("explicit instants were not used: %s..%s", explicitStart, explicitEnd)
			}
		})
	}
}

func TestRecordingsPageCoverageLineAggregatesDisplayedCameras(t *testing.T) {
	configPath, secretsPath := writePlaybackFixture(t, "UTC", 14,
		playbackCameraSeed{ID: "front_door", Name: "Front door"},
		playbackCameraSeed{ID: "back_yard", Name: "Back yard"},
	)
	start := playbackStart(t, time.UTC, 2026, 11, 14, 8, 0)
	end := playbackStart(t, time.UTC, 2026, 11, 14, 12, 0)
	stub := &playbackFrigateStub{
		days: map[string]bool{"2026-11-14": true},
		summaries: map[string][]playbackDaySummary{
			"front_door": {{Day: "2026-11-14", Hours: []playbackHourSummary{{Hour: "9", Duration: 1800}}}},
			"back_yard": {{Day: "2026-11-14", Hours: []playbackHourSummary{
				{Hour: "9", Duration: 1800},
				{Hour: "10", Duration: 900},
			}}},
		},
		segments: map[string][]playbackSegment{
			"front_door": {{StartTime: float64(start), EndTime: float64(end)}},
			"back_yard":  {{StartTime: float64(start), EndTime: float64(end)}},
		},
	}
	frigate := httptest.NewServer(stub)
	defer frigate.Close()
	server, client := newTestServer(t, Options{
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		FrigateURL:  frigate.URL,
	})
	jarURL, _ := url.Parse(server.URL)
	client.Jar.SetCookies(jarURL, []*http.Cookie{{
		Name:  liveLayoutCookieName,
		Value: url.Values{"p": {"4"}, "t": {"front_door", "back_yard"}, "q": {"", ""}}.Encode(),
	}})
	body := getPageBody(t, client, server.URL+"/ui/recordings")
	assertContains(t, body,
		`data-layout="4"`,
		`data-playback-camera="front_door"`,
		`data-playback-camera="back_yard"`,
		`data-hour="8" data-recorded="recorded"`,
		`data-hour="11" data-recorded="recorded"`,
		`<p class="playback-coverage-line">Recorded coverage 08:00 to 12:00, 4 hours.`,
		`href="/ui/events?day=2026-11-14">Open events</a>`,
	)
	if count := strings.Count(body, `data-playback-camera=`); count != 2 {
		t.Fatalf("recorded wall has %d cameras, want 2", count)
	}
	if count := strings.Count(body, `data-playback-pane=`); count != 16 {
		t.Fatalf("recorded wall rendered %d pane slots, want all sixteen", count)
	}
	if count := strings.Count(body, `data-live-placeholder="true"`); count != 2 {
		t.Fatalf("the four-pane wall has %d spare-cell placeholders, want 2", count)
	}
	if strings.Contains(body, `id="recordings-empty"`) {
		t.Fatal("a wall with occupied panes rendered the empty-wall card")
	}
}

func TestPlaybackCoverageIsTheUnionOfDisplayedCameras(t *testing.T) {
	dayStart := time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)
	lower := dayStart.Unix()
	upper := dayStart.AddDate(0, 0, 1).Unix()
	span := func(startHour, startMinute, endHour, endMinute int) playbackInterval {
		return playbackInterval{
			Start: float64(playbackStart(t, time.UTC, 2026, 11, 14, startHour, startMinute)),
			End:   float64(playbackStart(t, time.UTC, 2026, 11, 14, endHour, endMinute)),
		}
	}
	tests := []struct {
		name          string
		cameras       [][]playbackInterval
		wantIntervals int
		wantSeconds   float64
		wantTexts     []string
	}{
		{
			name:          "overlapping cameras count once",
			cameras:       [][]playbackInterval{{span(8, 0, 8, 40)}, {span(8, 10, 8, 50)}},
			wantIntervals: 1,
			wantSeconds:   50 * 60,
			wantTexts:     []string{"Recorded coverage 08:00 to 08:50, 50 minutes."},
		},
		{
			name:          "disjoint cameras are both kept",
			cameras:       [][]playbackInterval{{span(8, 0, 8, 20)}, {span(8, 40, 9, 0)}},
			wantIntervals: 2,
			wantSeconds:   40 * 60,
			wantTexts:     []string{"Recorded coverage 08:00 to 08:20, 08:40 to 09:00, 40 minutes."},
		},
		{
			name:          "one camera fills the hour",
			cameras:       [][]playbackInterval{{span(8, 0, 9, 0)}},
			wantIntervals: 1,
			wantSeconds:   60 * 60,
			wantTexts:     []string{"Recorded coverage 08:00 to 09:00, 1 hour."},
		},
		{
			name: "three staggered 50 minute cameras fill one hour",
			cameras: [][]playbackInterval{
				{span(8, 0, 8, 50)},
				{span(8, 5, 8, 55)},
				{span(8, 10, 9, 0)},
			},
			wantIntervals: 1,
			wantSeconds:   60 * 60,
			wantTexts:     []string{"Recorded coverage 08:00 to 09:00, 1 hour."},
		},
		{
			name: "coverage outside the selected day does not leak in",
			cameras: [][]playbackInterval{{
				{Start: float64(dayStart.Add(-30 * time.Minute).Unix()), End: float64(dayStart.Add(-10 * time.Minute).Unix())},
				{Start: float64(playbackStart(t, time.UTC, 2026, 11, 14, 8, 0)), End: float64(playbackStart(t, time.UTC, 2026, 11, 14, 8, 20))},
				{Start: float64(upper + 10*60), End: float64(upper + 30*60)},
			}},
			wantIntervals: 1,
			wantSeconds:   20 * 60,
			wantTexts:     []string{"Recorded coverage 08:00 to 08:20, 20 minutes."},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			recordings := make([]cameraRecording, 0, len(testCase.cameras))
			for _, camera := range testCase.cameras {
				segments := make([]playbackSegment, 0, len(camera))
				for _, interval := range camera {
					segments = append(segments, playbackSegment{StartTime: interval.Start, EndTime: interval.End})
				}
				recordings = append(recordings, cameraRecording{segments: segments, available: true})
			}
			intervals, _, _, ok := playbackAggregateSegments(recordings, lower, upper)
			if !ok {
				t.Fatal("coverage was empty")
			}
			if len(intervals) != testCase.wantIntervals {
				t.Fatalf("intervals = %d, want %d: %+v", len(intervals), testCase.wantIntervals, intervals)
			}
			total := 0.0
			for _, interval := range intervals {
				total += interval.End - interval.Start
			}
			if total != testCase.wantSeconds {
				t.Fatalf("covered seconds = %.0f, want %.0f", total, testCase.wantSeconds)
			}
			spans := playbackCoverageLine(intervals, dayStart)
			if len(testCase.wantTexts) != 1 {
				t.Fatalf("case %q needs one consolidated sentence", testCase.name)
			}
			if spans != testCase.wantTexts[0] {
				t.Fatalf("coverage line = %q, want %q", spans, testCase.wantTexts[0])
			}
		})
	}
}

func TestRecordingsPageEmptyDayAndUnavailableMedia(t *testing.T) {
	configPath, secretsPath := writePlaybackFixture(t, "UTC", 14, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	stub := &playbackFrigateStub{days: map[string]bool{"2026-11-14": true}, summaries: map[string][]playbackDaySummary{"front_door": nil}}
	frigate := httptest.NewServer(stub)
	defer frigate.Close()
	server, client := newTestServer(t, Options{ConfigPath: configPath, SecretsPath: secretsPath, FrigateURL: frigate.URL})

	body := getPageBody(t, client, server.URL+"/ui/recordings?day=2026-11-13")
	assertContains(t, body,
		`id="recordings-no-recordings"`,
		"No recordings on this day",
		"Bittern has no recording on 13 Nov 2026.",
		`id="playback-day"`,
		`href="/ui/recordings?day=2026-11-14&amp;start=`+strconv.FormatInt(playbackStart(t, time.UTC, 2026, 11, 14, 0, 0), 10)+`&amp;end=`+strconv.FormatInt(playbackStart(t, time.UTC, 2026, 11, 15, 0, 0), 10)+`"`,
	)
	if strings.Contains(body, `id="playback-cursor"`) || strings.Contains(body, "<video") || strings.Contains(body, `id="playback-timeline"`) {
		t.Fatal("an empty day renders a player, range or timeline")
	}

	stub.daysStatus = http.StatusInternalServerError
	body = getPageBody(t, client, server.URL+"/ui/recordings")
	assertContains(t, body, "Recordings are not available", `id="recordings-unavailable"`, `id="playback-day"`)
	if strings.Contains(body, "<video") || strings.Contains(body, `id="playback-cursor"`) || strings.Contains(body, `id="playback-grid"`) {
		t.Fatal("unavailable media still renders a player or range")
	}

	jarURL, _ := url.Parse(server.URL)
	client.Jar.SetCookies(jarURL, []*http.Cookie{{
		Name:  liveLayoutCookieName,
		Value: url.Values{"p": {"1"}, "t": {""}, "q": {""}}.Encode(),
	}})
	body = getPageBody(t, client, server.URL+"/ui/recordings")
	assertContains(t, body,
		`id="playback-grid"`,
		`data-layout="1"`,
		`data-live-placeholder="true"`,
		`data-live-camera-form="true"`,
		`class="live-layout-form"`,
		`>Use this camera</button>`,
		`Choose camera`,
	)
	if strings.Contains(body, `id="recordings-empty"`) {
		t.Fatal("an empty visible wall still renders the no-cameras card")
	}
	if strings.Contains(body, "<video") || strings.Contains(body, `id="playback-cursor"`) || strings.Contains(body, `id="playback-controls"`) {
		t.Fatal("the empty wall still renders a player or range")
	}

	// A device with no camera at all keeps the card: there is no camera to put
	// on the wall, so the placeholders would be a dead end.
	noCameraConfig, noCameraSecrets := writePlaybackFixture(t, "UTC", 14)
	noCameraServer, noCameraClient := newTestServer(t, Options{ConfigPath: noCameraConfig, SecretsPath: noCameraSecrets})
	body = getPageBody(t, noCameraClient, noCameraServer.URL+"/ui/recordings")
	assertContains(t, body, "No cameras to record", `href="/ui/wizard/camera"`)
	if strings.Contains(body, `id="playback-grid"`) {
		t.Fatal("a device with no camera rendered a wall")
	}
}

func TestRecordingsPageReviewBandsUseTheVisibleCameraAndDay(t *testing.T) {
	configPath, secretsPath := writePlaybackFixture(t, "UTC", 14,
		playbackCameraSeed{ID: "front_door", Name: "Front door"},
		playbackCameraSeed{ID: "driveway", Name: "Driveway"},
	)
	dayStart := playbackStart(t, time.UTC, 2026, 11, 14, 0, 0)
	railStart := playbackStart(t, time.UTC, 2026, 11, 14, 10, 0)
	railEnd := playbackStart(t, time.UTC, 2026, 11, 14, 11, 59)
	alertStart := playbackStart(t, time.UTC, 2026, 11, 14, 10, 30)
	lateStart := playbackStart(t, time.UTC, 2026, 11, 14, 10, 45)
	detectionStart := playbackStart(t, time.UTC, 2026, 11, 14, 10, 20)
	outsideStart := playbackStart(t, time.UTC, 2026, 11, 14, 9, 0)
	hours := []playbackHourSummary{{Hour: "10", Duration: 3600}, {Hour: "11", Duration: 3599}}
	segments := []playbackSegment{{StartTime: float64(railStart), EndTime: float64(railEnd)}}
	stub := &playbackFrigateStub{
		days: map[string]bool{"2026-11-14": true},
		summaries: map[string][]playbackDaySummary{
			"front_door": {{Day: "2026-11-14", Hours: hours}},
			"driveway":   {{Day: "2026-11-14", Hours: hours}},
		},
		segments: map[string][]playbackSegment{
			"front_door": segments,
			"driveway":   segments,
		},
		review: []reviewItem{
			eventsStubItem("review-alert", "front_door", alertStart, alertStart+80, "alert",
				[]string{"person"}, nil, []string{"event-alert"}),
			eventsStubItem("review-detection", "driveway", detectionStart, detectionStart+60, "detection",
				[]string{"car"}, nil, []string{"event-detection"}),
			eventsStubItem("review-detection-late", "front_door", lateStart, lateStart+60, "detection",
				[]string{"car"}, nil, []string{"event-detection-late"}),
			eventsStubItem("review-early", "front_door", outsideStart, outsideStart+60, "detection",
				[]string{"car"}, nil, []string{"event-early"}),
			eventsStubItem("review-other-camera", "back_garden", detectionStart, detectionStart+60, "alert",
				[]string{"person"}, nil, []string{"event-other"}),
		},
	}
	frigate := httptest.NewServer(stub)
	defer frigate.Close()
	server, client := newTestServer(t, Options{
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		FrigateURL:  frigate.URL,
	})
	jarURL, _ := url.Parse(server.URL)
	client.Jar.SetCookies(jarURL, []*http.Cookie{{
		Name:  liveLayoutCookieName,
		Value: url.Values{"p": {"1"}, "t": {"front_door"}, "q": {""}}.Encode(),
	}})

	body := getPageBody(t, client, server.URL+"/ui/recordings?day=2026-11-14&at="+strconv.FormatInt(alertStart, 10))
	assertContains(t, body,
		`id="playback-review"`,
		`data-review-start="`+strconv.FormatInt(railStart, 10)+`"`,
		`data-review-end="`+strconv.FormatInt(railEnd, 10)+`"`,
		`class="playback-review-band" data-severity="alert" data-start="`+strconv.FormatInt(alertStart, 10)+`" data-end="`+strconv.FormatInt(alertStart+80, 10)+`" data-hour="10"`,
		`class="playback-review-band" data-severity="detection" data-start="`+strconv.FormatInt(lateStart, 10)+`" data-end="`+strconv.FormatInt(lateStart+60, 10)+`" data-hour="10"`,
		`data-hour="10" data-review-count="2" data-review-alert="true" data-review-detection="true"`,
		`<span class="playback-review-tick" data-severity="alert"></span>`,
		`<span class="playback-review-tick" data-severity="detection"></span>`,
		`<p class="playback-coverage-line">Recorded coverage 10:00 to 11:59, 1 hour 59 minutes.`,
		`href="/ui/events?day=2026-11-14">Open events</a>`,
		`A band marks an alert or a detection in the recorded time.`,
	)
	if strings.Contains(body, `class="disclosure playback-details"`) {
		t.Fatal("the wall still renders the coverage disclosure")
	}
	if strings.Contains(body, `class="playback-review-list"`) {
		t.Fatal("the wall still lists every review item as a row")
	}
	if strings.Contains(body, `data-start="`+strconv.FormatInt(detectionStart, 10)+`"`) {
		t.Fatal("the rail drew a band for a camera that is not on the wall")
	}
	if strings.Contains(body, `data-start="`+strconv.FormatInt(outsideStart, 10)+`"`) {
		t.Fatal("the rail drew a band that starts before the recorded range")
	}

	reviewRequests := make([]string, 0, 1)
	for _, request := range stub.requests {
		if strings.HasPrefix(request, "/api/review") {
			reviewRequests = append(reviewRequests, request)
		}
	}
	if len(reviewRequests) != 1 {
		t.Fatalf("the page made %d review requests, want one bounded read: %v", len(reviewRequests), reviewRequests)
	}
	request := reviewRequests[0]
	assertContains(t, request,
		"/api/review?after="+strconv.FormatInt(dayStart, 10)+
			"&before="+strconv.FormatInt(testNow.Unix(), 10)+
			"&cameras=front_door",
	)
	if strings.Contains(request, "driveway") || strings.Contains(request, "offset=") || strings.Contains(request, "limit=") {
		t.Fatalf("the review query was not the one bounded visible-camera read: %s", request)
	}
}

func TestRecordingsPageReviewFailureKeepsThePlayer(t *testing.T) {
	configPath, secretsPath := writePlaybackFixture(t, "UTC", 14, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	start := playbackStart(t, time.UTC, 2026, 11, 14, 10, 0)
	end := playbackStart(t, time.UTC, 2026, 11, 14, 11, 59)
	stub := &playbackFrigateStub{
		days: map[string]bool{"2026-11-14": true},
		summaries: map[string][]playbackDaySummary{
			"front_door": {{Day: "2026-11-14", Hours: []playbackHourSummary{{Hour: "10", Duration: 3600}, {Hour: "11", Duration: 3599}}}},
		},
		segments: map[string][]playbackSegment{
			"front_door": {{StartTime: float64(start), EndTime: float64(end)}},
		},
		reviewStatus: http.StatusInternalServerError,
	}
	frigate := httptest.NewServer(stub)
	defer frigate.Close()
	server, client := newTestServer(t, Options{ConfigPath: configPath, SecretsPath: secretsPath, FrigateURL: frigate.URL})

	body := getPageBody(t, client, server.URL+"/ui/recordings?day=2026-11-14&at="+strconv.FormatInt(start, 10))
	assertContains(t, body,
		`id="playback-grid"`,
		`<video class="playback-video"`,
		`id="playback-cursor"`,
		`id="playback-review-unavailable"`,
		"Bittern cannot read the alerts and detections for this day right now. The recording still plays.",
	)
	if strings.Contains(body, `id="playback-review"`) || strings.Contains(body, `class="playback-review-band"`) || strings.Contains(body, `class="playback-review-tick"`) {
		t.Fatal("a review read failure still drew a band or a tick")
	}
	if strings.Contains(body, "Alerts and detections</p>") {
		t.Fatal("a review read failure still rendered the review list")
	}
}

func TestPlaybackCoverageLineCapsSpansAndKeepsTheUnion(t *testing.T) {
	dayStart := time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)
	interval := func(startHour, startMinute, endHour, endMinute int) playbackInterval {
		return playbackInterval{
			Start: float64(playbackStart(t, time.UTC, 2026, 11, 14, startHour, startMinute)),
			End:   float64(playbackStart(t, time.UTC, 2026, 11, 14, endHour, endMinute)),
		}
	}
	// Segment ends carry seconds from a real recorder. The line floors the
	// first minute and ceils the last, the same grid the rail draws.
	intervals := []playbackInterval{
		{Start: float64(playbackStart(t, time.UTC, 2026, 11, 14, 8, 0)) + 3, End: float64(playbackStart(t, time.UTC, 2026, 11, 14, 8, 20)) - 3},
		interval(9, 0, 9, 20),
		interval(10, 0, 10, 20),
		interval(11, 0, 11, 20),
		interval(12, 0, 12, 20),
	}
	line := playbackCoverageLine(intervals, dayStart)
	want := "Recorded coverage 08:00 to 08:20, 09:00 to 09:20, 10:00 to 10:20 and more, 1 hour 40 minutes."
	if line != want {
		t.Fatalf("coverage line = %q, want %q", line, want)
	}
	if strings.Count(line, " to ") != 3 {
		t.Fatalf("the line named %d spans, want a bounded three", strings.Count(line, " to "))
	}
	if line := playbackCoverageLine(nil, dayStart); line != "" {
		t.Fatalf("an empty union produced %q", line)
	}
}

func TestPlaybackMinuteBoundsAlign(t *testing.T) {
	start := playbackStart(t, time.UTC, 2026, 11, 14, 8, 10) + 30
	end := playbackStart(t, time.UTC, 2026, 11, 14, 11, 59) + 30
	if floor := playbackRoundMinute(start); floor != playbackStart(t, time.UTC, 2026, 11, 14, 8, 10) {
		t.Fatalf("floor minute = %d", floor)
	}
	if ceiling := playbackCeilMinute(end); ceiling != playbackStart(t, time.UTC, 2026, 11, 14, 12, 0) {
		t.Fatalf("ceil minute = %d", ceiling)
	}
	if last := playbackLastRecordedMinute(end); last != playbackStart(t, time.UTC, 2026, 11, 14, 11, 59) {
		t.Fatalf("last recorded minute = %d", last)
	}
	if last := playbackLastRecordedMinute(end - 30); last != playbackStart(t, time.UTC, 2026, 11, 14, 11, 58) {
		t.Fatalf("last recorded minute at an exact boundary = %d", last)
	}
}

func TestRecordingsPageDefaultsToTheNewestRecordedDay(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	configPath, secretsPath := writePlaybackFixture(t, "UTC", 14, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	recordedDay := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	stub := &playbackFrigateStub{
		days: map[string]bool{"2026-12-07": true},
		segments: map[string][]playbackSegment{
			"front_door": {{
				StartTime: float64(recordedDay.Add(20 * time.Hour).Unix()),
				EndTime:   float64(recordedDay.Add(20*time.Hour + 10*time.Minute).Unix()),
			}},
		},
	}
	frigate := httptest.NewServer(stub)
	defer frigate.Close()
	server, client := newTestServer(t, Options{
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		FrigateURL:  frigate.URL,
		Now:         func() time.Time { return now },
	})

	body := getPageBody(t, client, server.URL+"/ui/recordings")
	assertContains(t, body,
		`data-playback-day="2026-12-07"`,
		`value="2026-12-07" data-start="`,
		`data-recorded="true" selected="selected"`,
		`aria-valuetext="20:09"`,
		`id="playback-grid"`,
	)
	if strings.Contains(body, `id="recordings-no-recordings"`) || strings.Contains(body, `id="recordings-outside-retention"`) {
		t.Fatal("the default page landed on an empty day instead of the newest recorded day")
	}
}

func TestRecordingsPageTimeEntryUsesTheCanonicalAtURL(t *testing.T) {
	configPath, secretsPath := writePlaybackFixture(t, "UTC", 14, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	start := playbackStart(t, time.UTC, 2026, 11, 14, 8, 0)
	end := playbackStart(t, time.UTC, 2026, 11, 14, 12, 0)
	stub := &playbackFrigateStub{
		days: map[string]bool{"2026-11-14": true},
		segments: map[string][]playbackSegment{
			"front_door": {{StartTime: float64(start), EndTime: float64(end)}},
		},
	}
	frigate := httptest.NewServer(stub)
	defer frigate.Close()
	server, client := newTestServer(t, Options{
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		FrigateURL:  frigate.URL,
	})
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	defer func() { client.CheckRedirect = nil }()

	response, err := client.Get(server.URL + "/ui/recordings?day=2026-11-14&time=09%3A15")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("time entry status = %d, want 303", response.StatusCode)
	}
	location, err := url.Parse(response.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if got := location.Query().Get("day"); got != "2026-11-14" {
		t.Fatalf("time entry day = %q", got)
	}
	if got := location.Query().Get("start"); got != strconv.FormatInt(playbackStart(t, time.UTC, 2026, 11, 14, 0, 0), 10) {
		t.Fatalf("time entry start = %q", got)
	}
	if got := location.Query().Get("end"); got != strconv.FormatInt(playbackStart(t, time.UTC, 2026, 11, 15, 0, 0), 10) {
		t.Fatalf("time entry end = %q", got)
	}
	if got := location.Query().Get("at"); got != strconv.FormatInt(playbackStart(t, time.UTC, 2026, 11, 14, 9, 15), 10) {
		t.Fatalf("time entry at = %q", got)
	}

	client.CheckRedirect = nil
	body := getPageBody(t, client, server.URL+response.Header.Get("Location"))
	assertContains(t, body,
		`aria-valuetext="09:15"`,
		`>09:15</output>`,
		`id="playback-time" name="time" step="60" value="09:15"`,
		`<label for="playback-cursor" class="playback-range-label">Recorded time</label>`,
	)
}

func TestRecordingsPageGapInsideARecordedHour(t *testing.T) {
	configPath, secretsPath := writePlaybackFixture(t, "UTC", 14, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	stub := &playbackFrigateStub{
		days: map[string]bool{"2026-11-14": true},
		segments: map[string][]playbackSegment{
			"front_door": {
				{
					StartTime: float64(playbackStart(t, time.UTC, 2026, 11, 14, 10, 0)),
					EndTime:   float64(playbackStart(t, time.UTC, 2026, 11, 14, 10, 20)),
				},
				{
					StartTime: float64(playbackStart(t, time.UTC, 2026, 11, 14, 10, 40)),
					EndTime:   float64(playbackStart(t, time.UTC, 2026, 11, 14, 11, 0)),
				},
			},
		},
	}
	frigate := httptest.NewServer(stub)
	defer frigate.Close()
	server, client := newTestServer(t, Options{
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		FrigateURL:  frigate.URL,
	})

	body := getPageBody(t, client, server.URL+"/ui/recordings?day=2026-11-14&at="+strconv.FormatInt(playbackStart(t, time.UTC, 2026, 11, 14, 10, 30), 10))
	assertContains(t, body,
		`data-playback-camera="front_door" data-playback-state="gap"`,
		`data-playback-gap="No recording at 10:30."`,
	)
	if strings.Contains(body, `<video`) {
		t.Fatal("a minute without media still rendered a player")
	}
}

func TestPlaybackCoverageBucketsAreHourlyAndNotAStripe(t *testing.T) {
	dayStart := time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)
	at := func(hour, minute int) int64 {
		return playbackStart(t, time.UTC, 2026, 11, 14, hour, minute)
	}
	fullDay := []playbackInterval{{
		Start: float64(dayStart.Unix()),
		End:   float64(dayStart.Add(24 * time.Hour).Unix()),
	}}
	buckets := buildPlaybackCoverageBuckets(fullDay, dayStart.Unix(), dayStart.Add(24*time.Hour).Unix(), dayStart)
	if len(buckets) != 24 {
		t.Fatalf("a 24 hour extent made %d buckets, want 24", len(buckets))
	}
	for index, bucket := range buckets {
		if bucket.Hour != index || bucket.Seconds != 3600 || bucket.Recorded != "recorded" {
			t.Fatalf("bucket %d = %+v, want hour %d, 3600 seconds, recorded", index, bucket, index)
		}
	}

	intervals := []playbackInterval{
		{Start: float64(at(8, 0)), End: float64(at(9, 0))},
		{Start: float64(at(10, 0)), End: float64(at(11, 0))},
	}
	buckets = buildPlaybackCoverageBuckets(intervals, at(8, 0), at(11, 0), dayStart)
	if len(buckets) != 3 {
		t.Fatalf("a three hour extent made %d buckets, want 3", len(buckets))
	}
	if buckets[0].Recorded != "recorded" || buckets[1].Recorded != "gap" || buckets[2].Recorded != "recorded" {
		t.Fatalf("bucket fills = %s, %s, %s; want recorded, gap, recorded", buckets[0].Recorded, buckets[1].Recorded, buckets[2].Recorded)
	}

	buckets = buildPlaybackCoverageBuckets(
		[]playbackInterval{{Start: float64(at(8, 10)), End: float64(at(11, 59))}},
		at(8, 10),
		at(12, 0),
		dayStart,
	)
	if len(buckets) != 4 {
		t.Fatalf("a clipped extent made %d buckets, want 4", len(buckets))
	}
	if buckets[0].Seconds != 50*60 || buckets[1].Seconds != 3600 || buckets[3].Seconds != 3600 {
		t.Fatalf("clipped bucket seconds = %d, %d, %d", buckets[0].Seconds, buckets[1].Seconds, buckets[3].Seconds)
	}
	if buckets[0].Label != "08:10 to 09:00" || buckets[3].Label != "11:00 to 12:00" {
		t.Fatalf("clipped bucket labels = %q, %q", buckets[0].Label, buckets[3].Label)
	}
}

func TestPlaybackMediaStartUsesTheCoveringSegment(t *testing.T) {
	covering := playbackSegment{
		StartTime: float64(playbackStart(t, time.UTC, 2026, 11, 14, 10, 29)),
		EndTime:   float64(playbackStart(t, time.UTC, 2026, 11, 14, 10, 39)),
	}
	cursor := playbackStart(t, time.UTC, 2026, 11, 14, 10, 30)
	windowEnd := playbackStart(t, time.UTC, 2026, 11, 14, 11, 30)
	segment, ok := playbackCoveringSegment([]playbackSegment{
		{StartTime: float64(playbackStart(t, time.UTC, 2026, 11, 14, 10, 0)), EndTime: float64(playbackStart(t, time.UTC, 2026, 11, 14, 10, 20))},
		covering,
	}, cursor)
	if !ok || segment.StartTime != covering.StartTime {
		t.Fatalf("covering segment = %+v, %t", segment, ok)
	}
	if start := playbackMediaStart(segment, cursor, windowEnd); start != playbackStart(t, time.UTC, 2026, 11, 14, 10, 29) {
		t.Fatalf("media start = %d, want the segment start", start)
	}
	if _, ok := playbackCoveringSegment([]playbackSegment{covering}, playbackStart(t, time.UTC, 2026, 11, 14, 10, 45)); ok {
		t.Fatal("a minute after the segment still reported coverage")
	}

	// A row that opens a few seconds into a minute still overlaps that minute.
	// The first clamp must not land on a minute the page then renders as a gap.
	midMinute := playbackSegment{
		StartTime: float64(playbackStart(t, time.UTC, 2026, 11, 14, 10, 30) + 3),
		EndTime:   float64(playbackStart(t, time.UTC, 2026, 11, 14, 10, 31)),
	}
	segment, ok = playbackCoveringSegment([]playbackSegment{midMinute}, playbackStart(t, time.UTC, 2026, 11, 14, 10, 30))
	if !ok || segment.StartTime != midMinute.StartTime {
		t.Fatalf("mid-minute segment = %+v, %t", segment, ok)
	}
	if start := playbackMediaStart(segment, playbackStart(t, time.UTC, 2026, 11, 14, 10, 30), windowEnd); start != playbackStart(t, time.UTC, 2026, 11, 14, 10, 30) {
		t.Fatalf("mid-minute media start = %d, want the cursor minute", start)
	}
	if _, ok := playbackCoveringSegment([]playbackSegment{midMinute}, playbackStart(t, time.UTC, 2026, 11, 14, 10, 31)); ok {
		t.Fatal("a minute after the mid-minute segment still reported coverage")
	}

	// When a row that began before the minute overlaps it too, that row is the
	// shortest pre-roll and the one the media window starts from.
	beforeMinute := playbackSegment{
		StartTime: float64(playbackStart(t, time.UTC, 2026, 11, 14, 10, 29) + 53),
		EndTime:   float64(playbackStart(t, time.UTC, 2026, 11, 14, 10, 30) + 3),
	}
	segment, ok = playbackCoveringSegment([]playbackSegment{midMinute, beforeMinute}, playbackStart(t, time.UTC, 2026, 11, 14, 10, 30))
	if !ok || segment.StartTime != beforeMinute.StartTime {
		t.Fatalf("overlapping segment = %+v, %t, want the pre-minute row", segment, ok)
	}
	if start := playbackMediaStart(segment, playbackStart(t, time.UTC, 2026, 11, 14, 10, 30), windowEnd); start != playbackStart(t, time.UTC, 2026, 11, 14, 10, 29)+53 {
		t.Fatalf("overlapping media start = %d, want the pre-minute row start", start)
	}

	long := playbackSegment{
		StartTime: float64(playbackStart(t, time.UTC, 2026, 11, 14, 8, 10)),
		EndTime:   float64(playbackStart(t, time.UTC, 2026, 11, 14, 11, 59)),
	}
	start := playbackMediaStart(long, playbackStart(t, time.UTC, 2026, 11, 14, 11, 58), windowEnd)
	if got := windowEnd - start; got != playbackMediaMaxWindow {
		t.Fatalf("media window = %d seconds, want the %d second ceiling", got, playbackMediaMaxWindow)
	}
}

// TestRecordingsWallLayoutReturnsToTheMinute proves the recordings wall's
// layout picker is the live wall's form plus the page's return target: a layout
// change is a server round trip that lands back on the canonical recordings URL
// with the same day and minute.
func TestRecordingsWallLayoutReturnsToTheMinute(t *testing.T) {
	configPath, secretsPath := writePlaybackFixture(t, "UTC", 14,
		playbackCameraSeed{ID: "front_door", Name: "Front door"},
		playbackCameraSeed{ID: "back_yard", Name: "Back yard"},
	)
	server, client := newTestServer(t, Options{ConfigPath: configPath, SecretsPath: secretsPath})
	disableRedirects(client)
	dayStart := playbackStart(t, time.UTC, 2026, 11, 14, 0, 0)
	dayEnd := playbackStart(t, time.UTC, 2026, 11, 15, 0, 0)
	at := playbackStart(t, time.UTC, 2026, 11, 14, 10, 30)
	next := playbackSeekURL("2026-11-14", dayStart, dayEnd, at)

	request, err := http.NewRequest(http.MethodPost, server.URL+"/ui/live/layout",
		strings.NewReader(url.Values{"layout": {"6"}, "next": {next}}.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	_ = readBody(t, response)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("layout POST status = %d, want 303", response.StatusCode)
	}
	if location := response.Header.Get("Location"); location != next {
		t.Fatalf("layout POST landed on %q, want the recordings minute %q", location, next)
	}
	var saved *http.Cookie
	for _, cookie := range response.Cookies() {
		if cookie.Name == liveLayoutCookieName && cookie.Value != "" {
			saved = cookie
		}
	}
	if saved == nil {
		t.Fatal("layout POST did not save the layout cookie")
	}
	stored, err := url.ParseQuery(saved.Value)
	if err != nil {
		t.Fatal(err)
	}
	if layout := stored.Get("p"); layout != "6" {
		t.Fatalf("saved layout = %q, want 6 from the single layout field", layout)
	}
}

// TestRecordingsWallPaneReturnsToTheMinute proves a camera swap on one pane
// keeps the minute through the same validator the layout form uses.
func TestRecordingsWallPaneReturnsToTheMinute(t *testing.T) {
	configPath, secretsPath := writePlaybackFixture(t, "UTC", 14,
		playbackCameraSeed{ID: "front_door", Name: "Front door"},
		playbackCameraSeed{ID: "back_yard", Name: "Back yard"},
	)
	server, client := newTestServer(t, Options{ConfigPath: configPath, SecretsPath: secretsPath})
	disableRedirects(client)
	dayStart := playbackStart(t, time.UTC, 2026, 11, 14, 0, 0)
	dayEnd := playbackStart(t, time.UTC, 2026, 11, 15, 0, 0)
	at := playbackStart(t, time.UTC, 2026, 11, 14, 10, 30)
	next := playbackSeekURL("2026-11-14", dayStart, dayEnd, at)

	request, err := http.NewRequest(http.MethodPost, server.URL+"/ui/live/pane",
		strings.NewReader(url.Values{
			"pane": {"2"}, "action": {"camera"}, "camera": {"back_yard"}, "next": {next},
		}.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	_ = readBody(t, response)
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("pane POST status = %d, want 303", response.StatusCode)
	}
	if location := response.Header.Get("Location"); location != next {
		t.Fatalf("pane POST landed on %q, want the recordings minute %q", location, next)
	}
}

// TestRecordingsWallNextRejectsForeignTargets keeps the return target to the
// canonical recordings URL. A next that names another destination, carries an
// unknown parameter, or holds a value the page cannot read falls back to live,
// never to an open redirect.
func TestRecordingsWallNextRejectsForeignTargets(t *testing.T) {
	configPath, secretsPath := writePlaybackFixture(t, "UTC", 14,
		playbackCameraSeed{ID: "front_door", Name: "Front door"},
	)
	server, client := newTestServer(t, Options{ConfigPath: configPath, SecretsPath: secretsPath})
	disableRedirects(client)
	dayStart := playbackStart(t, time.UTC, 2026, 11, 14, 0, 0)
	dayEnd := playbackStart(t, time.UTC, 2026, 11, 15, 0, 0)
	good := playbackSeekURL("2026-11-14", dayStart, dayEnd, dayStart+10*3600)
	cases := map[string]string{
		"absolute url":     "https://evil.example/ui/recordings?day=2026-11-14&at=1",
		"network path":     "//evil.example" + good,
		"another page":     "/ui/status",
		"live page":        "/ui/live",
		"unknown param":    good + "&next=/ui/live",
		"unreadable day":   "/ui/recordings?day=not-a-day",
		"unreadable at":    "/ui/recordings?day=2026-11-14&at=soon",
		"unreadable start": "/ui/recordings?day=2026-11-14&start=abc",
		"fragment":         good + "#recorded",
	}
	for name, next := range cases {
		t.Run(name, func(t *testing.T) {
			request, err := http.NewRequest(http.MethodPost, server.URL+"/ui/live/layout",
				strings.NewReader(url.Values{"layout": {"4"}, "next": {next}}.Encode()))
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			response, err := client.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			_ = readBody(t, response)
			if response.StatusCode != http.StatusSeeOther {
				t.Fatalf("layout POST status = %d, want 303", response.StatusCode)
			}
			if location := response.Header.Get("Location"); location != BasePath+"/live" {
				t.Fatalf("next %q landed on %q, want the live wall", next, location)
			}
		})
	}
}
