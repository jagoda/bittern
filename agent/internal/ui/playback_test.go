package ui

import (
	"encoding/json"
	"fmt"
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

	playlist       string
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

func TestRecordingsPageBoundsAndDefaultCursor(t *testing.T) {
	configPath, secretsPath := writePlaybackFixture(t, "UTC", 14, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	stub := &playbackFrigateStub{
		days: map[string]bool{"2026-11-14": true},
		summaries: map[string][]playbackDaySummary{
			"front_door": {{Day: "2026-11-14", Hours: []playbackHourSummary{
				{Hour: "08", Duration: 3600},
				{Hour: "11", Duration: 1800},
			}}},
		},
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
		`<button type="submit" id="playback-show" class="button secondary">Open</button>`,
		`id="playback-clock"`,
		`data-zone-suffix="UTC"`,
		`aria-valuetext="11:59 UTC"`,
		`>11:59 UTC</output>`,
		`<noscript><p class="hint">Playing a recording needs JavaScript.</p><div class="action-links"><a href="/ui/live">Live</a></div></noscript>`,
		`data-day-start="`+strconv.FormatInt(playbackStart(t, time.UTC, 2026, 11, 14, 0, 0), 10)+`"`,
		`aria-label="Recording controls"`,
	)
	if strings.Contains(body, "11:59:00") {
		t.Fatal("the visible readout still shows seconds")
	}
	if strings.Contains(body, "Recorded playback") {
		t.Fatal("the transport uses the internal playback word")
	}
	if strings.Contains(body, "Show this time") {
		t.Fatal("recordings page still uses the old submit label")
	}
	if strings.Contains(body, `name="csrf_token"`) {
		t.Fatal("a GET form carries a CSRF token")
	}
	if strings.Contains(body, `controls="controls"`) {
		t.Fatal("a tile video has its own transport controls")
	}
	if strings.Contains(body, `value="2026-11-13"`) {
		t.Fatal("the day picker lists a retained day without recordings")
	}
	timelineAt := strings.Index(body, `id="playback-timeline"`)
	transportAt := strings.Index(body, `class="recordings-transport"`)
	gridAt := strings.Index(body, `id="playback-grid"`)
	if timelineAt < 0 || transportAt < 0 || gridAt < 0 || !(timelineAt < transportAt && transportAt < gridAt) {
		t.Fatalf("timeline, transport and wall order = %d, %d, %d", timelineAt, transportAt, gridAt)
	}
	min, max, cursor := playbackCursorValues(t, body)
	recordMin := playbackStart(t, time.UTC, 2026, 11, 14, 8, 10)
	recordMax := playbackStart(t, time.UTC, 2026, 11, 14, 11, 59)
	wantCursor := recordMax
	if min != recordMin || max != recordMax {
		t.Fatalf("range bounds = %d..%d, want %d..%d", min, max, recordMin, recordMax)
	}
	if cursor != wantCursor {
		t.Fatalf("default cursor = %d, want %d", cursor, wantCursor)
	}
	assertContains(t, body,
		`data-hour="8" data-recorded="full" data-seconds="3600"`,
		`data-hour="9" data-recorded="none" data-seconds="0"`,
		`data-hour="11" data-recorded="partial" data-seconds="1800"`,
		`data-playback-camera="front_door" data-playback-state="loading"`,
		`data-playback-gap="No recording at 11:59."`,
		`/ui/recordings/media/front_door/`+strconv.FormatInt(wantCursor, 10)+`/`+strconv.FormatInt(testNow.Unix(), 10)+`/master.m3u8`,
		`<summary>Recorded times</summary>`,
		`08:00 to 09:00, 1 hour recorded`,
	)

	asked := playbackStart(t, time.UTC, 2026, 11, 14, 8, 30)
	_, _, cursor = playbackCursorValues(t, getPageBody(t, client, server.URL+"/ui/recordings?day=2026-11-14&at="+strconv.FormatInt(asked, 10)))
	if cursor != asked {
		t.Fatalf("asked cursor = %d", cursor)
	}

	body = getPageBody(t, client, server.URL+"/ui/recordings?day=2026-11-14&at=1")
	assertContains(t, body,
		`id="recordings-out-of-day"`,
		`data-playback-cursor="0"`,
		`data-out-of-day-target="/ui/recordings?day=2026-11-14&amp;at=1794643800"`,
		"No recording at 00:00 on this day. The first recording that day is at 08:10.",
		`Open 08:10`,
		`id="playback-day"`,
	)
	if strings.Contains(body, `id="playback-cursor"`) || strings.Contains(body, `id="playback-timeline"`) || strings.Contains(body, `<video`) {
		t.Fatal("an out-of-day minute still renders a range, rail or player")
	}
	body = getPageBody(t, client, server.URL+"/ui/recordings?day=2026-11-14&at=9999999999")
	assertContains(t, body,
		`id="recordings-out-of-day"`,
		"No recording at ",
		"The last recording that day is at 11:59.",
		`Open 11:59`,
	)

	for _, asked := range []string{"2020-01-01", "2030-01-01"} {
		body = getPageBody(t, client, server.URL+"/ui/recordings?day="+asked)
		assertContains(t, body,
			`value="`+asked+`" data-recorded="false" selected="selected" disabled="disabled"`,
			`id="recordings-nothing-retained"`,
			`data-requested-day="`+asked+`"`,
			"Nothing retained for this day",
			`href="/ui/recordings?day=2026-11-14"`,
		)
		if strings.Contains(body, `id="playback-cursor"`) || strings.Contains(body, `id="playback-timeline"`) || strings.Contains(body, `<video`) {
			t.Fatal("a day outside retention still renders a range, rail or player")
		}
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
	body := getPageBody(t, client, server.URL+"/ui/recordings?day=2026-03-29")
	dayStart := time.Date(2026, 3, 29, 0, 0, 0, 0, location)
	dayEnd := time.Date(2026, 3, 30, 0, 0, 0, 0, location)
	if dayEnd.Sub(dayStart) != 23*time.Hour {
		t.Fatalf("spring-forward day = %s, want 23h", dayEnd.Sub(dayStart))
	}
	assertContains(t, body,
		`data-zone-suffix="CEST (UTC&#43;02:00)"`,
		`data-day-start="`+strconv.FormatInt(dayStart.Unix(), 10)+`"`,
		`data-day-end="`+strconv.FormatInt(dayEnd.Unix(), 10)+`"`,
	)
	fallStart := time.Date(2026, 10, 25, 0, 0, 0, 0, location)
	fallEnd := time.Date(2026, 10, 26, 0, 0, 0, 0, location)
	if fallEnd.Sub(fallStart) != 25*time.Hour {
		t.Fatalf("fall-back day = %s, want 25h", fallEnd.Sub(fallStart))
	}
	fallNow := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	_, _, fallEnd, _ = playbackDay("2026-10-25", fallNow, location)
	if fallEnd.Sub(fallStart) != 25*time.Hour {
		t.Fatalf("playbackDay fall-back end = %s, want 25h", fallEnd.Sub(fallStart))
	}
	if navSection("/ui/recordings") != "recordings" {
		t.Fatal("recordings is not a nav section")
	}
}

func TestRecordingsPageZoneSuffixFollowsTheCursorNotTheLoadTime(t *testing.T) {
	location, _ := time.LoadLocation("Europe/Berlin")
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	configPath, secretsPath := writePlaybackFixture(t, "Europe/Berlin", 3650, playbackCameraSeed{ID: "front_door", Name: "Front door"})
	stub := &playbackFrigateStub{
		days: map[string]bool{"2026-07-01": true},
		summaries: map[string][]playbackDaySummary{
			"front_door": {{Day: "2026-07-01", Hours: []playbackHourSummary{{Hour: "10", Duration: 1800}}}},
		},
		segments: map[string][]playbackSegment{
			"front_door": {{StartTime: float64(playbackStart(t, location, 2026, 7, 1, 10, 0)), EndTime: float64(playbackStart(t, location, 2026, 7, 1, 10, 30))}},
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
	body := getPageBody(t, client, server.URL+"/ui/recordings?day=2026-07-01")
	assertContains(t, body,
		`data-zone-suffix="CEST (UTC&#43;02:00)"`,
		`aria-valuetext="10:30 CEST (UTC&#43;02:00)"`,
		`>10:30 CEST (UTC&#43;02:00)</output>`,
	)
	if strings.Contains(body, "CET (UTC&#43;01:00)") {
		t.Fatal("the page used the load-time winter offset for a summer cursor")
	}
}

func TestRecordingsPageTimelineAggregatesDisplayedCameras(t *testing.T) {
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
		`data-hour="9" data-recorded="full" data-seconds="3600"`,
		`data-hour="10" data-recorded="partial" data-seconds="900"`,
		`09:00 to 10:00, 1 hour recorded`,
		`10:00 to 11:00, 15 minutes recorded`,
	)
	if count := strings.Count(body, `data-playback-camera=`); count != 2 {
		t.Fatalf("recorded wall has %d cameras, want 2", count)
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
		`id="recordings-nothing-retained"`,
		"Nothing retained for this day",
		`id="playback-day"`,
		`href="/ui/recordings?day=2026-11-14"`,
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
		`id="recordings-empty"`,
		"No cameras on this wall",
		"Open Live to see the wall.",
		`href="/ui/live">Open live</a>`,
	)
	if strings.Contains(body, "<video") || strings.Contains(body, `id="playback-cursor"`) {
		t.Fatal("the empty wall still renders a player or range")
	}
}

func TestRecordingTimelineHasNoCellsWithoutFootage(t *testing.T) {
	first, last, ok := playbackHourSpan(map[int]float64{})
	if ok {
		t.Fatalf("empty hours returned span %d..%d", first, last)
	}
	if cells := buildPlaybackTimeline(map[int]float64{}, 24, -1); len(cells) != 0 {
		t.Fatalf("empty hours returned %d timeline cells", len(cells))
	}
}
