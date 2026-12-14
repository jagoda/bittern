package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"bittern.invalid/agent/internal/auth"
)

// eventsFrigateStub is a loopback review, event and thumbnail fixture. It
// records every request so a test can prove the browser never supplied an
// upstream path and the review query stayed bounded.
type eventsFrigateStub struct {
	mu sync.Mutex

	items        []reviewItem
	clips        map[string]bool
	reviewStatus int
	eventsStatus int
	thumb        []byte
	thumbType    string
	thumbStatus  int

	requests      []string
	thumbRequests []string
}

func (s *eventsFrigateStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, r.URL.RequestURI())

	switch {
	case r.URL.Path == "/api/review":
		if s.reviewStatus != 0 {
			w.WriteHeader(s.reviewStatus)
			return
		}
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
		camera := r.URL.Query().Get("cameras")
		rows := make([]reviewItem, 0, len(s.items))
		for _, item := range s.items {
			if item.StartTime >= float64(before) {
				continue
			}
			if item.EndTime != nil && *item.EndTime <= float64(after) {
				continue
			}
			if camera != "" && item.Camera != camera {
				continue
			}
			rows = append(rows, item)
		}
		_ = json.NewEncoder(w).Encode(rows)
	case r.URL.Path == "/api/events":
		if s.eventsStatus != 0 {
			w.WriteHeader(s.eventsStatus)
			return
		}
		rows := make([]eventClip, 0, len(s.clips))
		for id, hasClip := range s.clips {
			rows = append(rows, eventClip{ID: id, HasClip: hasClip})
		}
		_ = json.NewEncoder(w).Encode(rows)
	case strings.HasPrefix(r.URL.Path, "/clips/review/"):
		s.thumbRequests = append(s.thumbRequests, r.URL.RequestURI())
		if s.thumbStatus != 0 {
			w.WriteHeader(s.thumbStatus)
			return
		}
		contentType := s.thumbType
		if contentType == "" {
			contentType = "image/jpeg"
		}
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(s.thumb)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func eventsStubJPEG() []byte {
	return []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0xff, 0xd9}
}

func eventsFloat(value float64) *float64 { return &value }

func eventsStubItem(id, camera string, start, end int64, severity string, objects, subLabels, detections []string) reviewItem {
	return reviewItem{
		ID:        id,
		Camera:    camera,
		StartTime: float64(start),
		EndTime:   eventsFloat(float64(end)),
		Severity:  severity,
		ThumbPath: "/media/frigate/clips/review/thumb-" + id + ".webp",
		Data: reviewItemData{
			Detections: detections,
			Objects:    objects,
			SubLabels:  subLabels,
		},
	}
}

func eventsTestServer(t *testing.T, stub *eventsFrigateStub, cameras ...playbackCameraSeed) (*httptest.Server, *http.Client) {
	t.Helper()
	if cameras == nil {
		cameras = []playbackCameraSeed{
			{ID: "front_door", Name: "Front door"},
			{ID: "driveway", Name: "Driveway"},
		}
	}
	configPath, secretsPath := writePlaybackFixture(t, "UTC", 14, cameras...)
	frigate := httptest.NewServer(stub)
	t.Cleanup(frigate.Close)
	return newTestServer(t, Options{
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		FrigateURL:  frigate.URL,
		Now:         func() time.Time { return testNow },
	})
}

func TestEventsPageListsNewestFirstAndBoundsTheDay(t *testing.T) {
	alertStart := playbackStart(t, time.UTC, 2026, 11, 14, 10, 30)
	alertEnd := alertStart + 80
	detectionStart := playbackStart(t, time.UTC, 2026, 11, 14, 9, 10)
	stub := &eventsFrigateStub{
		items: []reviewItem{
			eventsStubItem("review-alert", "front_door", alertStart, alertEnd, "alert",
				[]string{"person"}, []string{"delivery"}, []string{"event-alert"}),
			eventsStubItem("review-detection", "driveway", detectionStart, detectionStart+60, "detection",
				[]string{"car"}, nil, []string{"event-detection"}),
			eventsStubItem("review-old", "front_door", detectionStart-86400, detectionStart-86300, "alert",
				[]string{"person"}, nil, []string{"event-old"}),
		},
		clips: map[string]bool{
			"event-alert":     true,
			"event-detection": true,
			"event-old":       true,
		},
		thumb: eventsStubJPEG(),
	}
	server, client := eventsTestServer(t, stub)

	body := getPageBody(t, client, server.URL+"/ui/events?day=2026-11-14")
	assertContains(t, body,
		"<h1>Events</h1>",
		`data-events-id="review-alert"`,
		`data-events-id="review-detection"`,
		`data-events-camera="front_door"`,
		`data-events-severity="alert"`,
		"10:30",
		"09:10",
		"1 minute 20 seconds",
		"Person, Delivery",
		"Alert",
		"Detection",
		`href="/ui/recordings?day=2026-11-14&amp;at=`+strconv.FormatInt(alertStart, 10)+`"`,
		`src="/ui/recordings/media/front_door/`+strconv.FormatInt(alertStart, 10)+`/`+strconv.FormatInt(alertEnd, 10)+`/master.m3u8"`,
		`/ui/events/thumb/review-alert?day=2026-11-14`,
	)
	if strings.Contains(body, `data-events-id="review-old"`) {
		t.Fatal("the page rendered a review row from another day")
	}
	if strings.Index(body, "10:30") > strings.Index(body, "09:10") {
		t.Fatal("events are not newest first")
	}
	if len(stub.requests) == 0 {
		t.Fatal("the page did not ask the recording service for events")
	}
	reviewQuery := stub.requests[0]
	dayStart := playbackStart(t, time.UTC, 2026, 11, 14, 0, 0)
	now := testNow.Unix()
	assertContains(t, reviewQuery,
		"/api/review?after="+strconv.FormatInt(dayStart, 10)+
			"&before="+strconv.FormatInt(now, 10),
	)
	if strings.Contains(reviewQuery, "offset=") || strings.Contains(reviewQuery, "limit=") {
		t.Fatalf("the review query used offset paging or an unbounded default: %s", reviewQuery)
	}
	for _, request := range stub.requests {
		if strings.HasPrefix(request, "/api/events") && !strings.Contains(request, "after=") {
			t.Fatalf("the clip lookup was unbounded: %s", request)
		}
	}
}

func TestEventsPageEmptyStates(t *testing.T) {
	alertStart := playbackStart(t, time.UTC, 2026, 11, 14, 10, 30)
	stub := &eventsFrigateStub{
		items: []reviewItem{
			eventsStubItem("review-alert", "front_door", alertStart, alertStart+60, "alert", []string{"person"}, nil, []string{"event-alert"}),
			eventsStubItem("review-driveway", "driveway", alertStart-3600, alertStart-3540, "detection", []string{"car"}, nil, []string{"event-driveway"}),
		},
		clips: map[string]bool{"event-alert": true, "event-driveway": true},
		thumb: eventsStubJPEG(),
	}
	server, client := eventsTestServer(t, stub)

	body := getPageBody(t, client, server.URL+"/ui/events?day=2026-11-14")
	assertContains(t, body, `data-events-camera="driveway"`, `data-events-camera="front_door"`)
	for _, request := range stub.requests {
		if strings.HasPrefix(request, "/api/review") && strings.Contains(request, "cameras=") {
			t.Fatalf("the day-only list sent a camera filter: %s", request)
		}
	}

	emptyBody := getPageBody(t, client, server.URL+"/ui/events?day=2026-11-13")
	assertContains(t, emptyBody,
		`id="events-empty"`,
		"No events on 13 Nov 2026",
		"Bittern found no alert or detection on these cameras on 13 Nov 2026.",
	)

	noCameraServer, noCameraClient := eventsTestServer(t, &eventsFrigateStub{}, []playbackCameraSeed{}...)
	noCameraBody := getPageBody(t, noCameraClient, noCameraServer.URL+"/ui/events")
	assertContains(t, noCameraBody,
		`id="events-no-cameras"`,
		"No cameras yet",
		`href="/ui/wizard/camera"`,
	)

	unavailableStub := &eventsFrigateStub{reviewStatus: http.StatusInternalServerError}
	unavailableServer, unavailableClient := eventsTestServer(t, unavailableStub)
	unavailableBody := getPageBody(t, unavailableClient, unavailableServer.URL+"/ui/events?day=2026-11-14")
	assertContains(t, unavailableBody,
		`id="events-unavailable"`,
		"Events are not available",
		"state-failed",
		`href="/ui/status"`,
	)

	before := len(stub.requests)
	outsideBody := getPageBody(t, client, server.URL+"/ui/events?day=2020-01-01")
	assertContains(t, outsideBody, `id="events-outside-retention"`, "outside the events Bittern keeps")
	if len(stub.requests) != before {
		t.Fatal("a day outside retention still asked the recording service")
	}

	futureBody := getPageBody(t, client, server.URL+"/ui/events?day=2026-11-20")
	assertContains(t, futureBody, `id="events-future"`, "That day has not happened yet")

	status, invalidBody := getPage(t, client, server.URL+"/ui/events?day=not-a-day")
	if status != http.StatusBadRequest {
		t.Fatalf("invalid day status = %d, want %d\n%s", status, http.StatusBadRequest, invalidBody)
	}
	assertContains(t, invalidBody, "That day is not valid")
}

func TestEventsPageClipAvailablePrunedAndUnknown(t *testing.T) {
	start := playbackStart(t, time.UTC, 2026, 11, 14, 10, 0)
	stub := &eventsFrigateStub{
		items: []reviewItem{
			eventsStubItem("review-kept", "front_door", start, start+60, "alert", []string{"person"}, nil, []string{"event-kept"}),
			eventsStubItem("review-pruned", "driveway", start-60, start, "detection", []string{"car"}, nil, []string{"event-pruned"}),
		},
		clips: map[string]bool{"event-kept": true, "event-pruned": false},
		thumb: eventsStubJPEG(),
	}
	server, client := eventsTestServer(t, stub)
	body := getPageBody(t, client, server.URL+"/ui/events?day=2026-11-14")
	assertContains(t, body,
		`data-events-id="review-kept"`,
		`data-events-clip="available"`,
		`data-events-clip="pruned"`,
		"Clip unavailable.",
		`<video class="events-video"`,
	)
	if strings.Count(body, "<video") != 1 {
		t.Fatalf("the page rendered %d players, want one for the kept clip", strings.Count(body, "<video"))
	}

	stub.eventsStatus = http.StatusInternalServerError
	unknownBody := getPageBody(t, client, server.URL+"/ui/events?day=2026-11-14")
	assertContains(t, unknownBody,
		"Bittern could not check which clips are kept.",
		`data-events-clip="unknown"`,
	)
	if strings.Contains(unknownBody, "<video") {
		t.Fatal("an unverified clip rendered a player")
	}
}

func TestEventsPageWorksWithoutJavaScript(t *testing.T) {
	start := playbackStart(t, time.UTC, 2026, 11, 14, 10, 0)
	stub := &eventsFrigateStub{
		items: []reviewItem{
			eventsStubItem("review-one", "front_door", start, start+60, "alert", []string{"person"}, nil, []string{"event-one"}),
			eventsStubItem("review-two", "driveway", start-60, start, "detection", []string{"car"}, nil, []string{"event-two"}),
		},
		clips: map[string]bool{"event-one": true, "event-two": true},
		thumb: eventsStubJPEG(),
	}
	server, client := eventsTestServer(t, stub)
	body := getPageBody(t, client, server.URL+"/ui/events?day=2026-11-14")
	if count := strings.Count(body, ">Open in Recordings</a>"); count != 2 {
		t.Fatalf("each row needs its own Recordings link without JavaScript; found %d", count)
	}
	if count := strings.Count(body, `href="/ui/recordings?day=2026-11-14`); count < 2 {
		t.Fatalf("rows lost their playback-screen link; found %d", count)
	}
	assertContains(t, body,
		`class="events-thumb"`,
		`<time datetime="2026-11-14T10:00:00Z" data-local-time="true" data-local-time-format="time">10:00 UTC</time>`,
		`<video class="events-video" controls="controls" preload="none"`,
	)
}

func TestEventsThumbProxiesTheRowPathWithPrivateCache(t *testing.T) {
	start := playbackStart(t, time.UTC, 2026, 11, 14, 10, 0)
	stub := &eventsFrigateStub{
		items: []reviewItem{
			eventsStubItem("review-alert", "front_door", start, start+60, "alert", []string{"person"}, nil, []string{"event-alert"}),
		},
		clips: map[string]bool{"event-alert": true},
		thumb: eventsStubJPEG(),
	}
	server, client := eventsTestServer(t, stub)

	response, err := client.Get(server.URL + "/ui/events/thumb/review-alert?day=2026-11-14")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("thumb status = %d", response.StatusCode)
	}
	if string(body) != string(eventsStubJPEG()) {
		t.Fatalf("thumb bytes = %x", body)
	}
	if got := response.Header.Get("Content-Type"); got != "image/jpeg" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := response.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	if got := response.Header.Get("Cache-Control"); got != "private, max-age=3600" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if len(stub.thumbRequests) != 1 {
		t.Fatalf("thumbnail requests = %v", stub.thumbRequests)
	}
	if stub.thumbRequests[0] != "/clips/review/thumb-review-alert.webp" {
		t.Fatalf("thumbnail upstream path = %q", stub.thumbRequests[0])
	}
	if strings.Contains(stub.thumbRequests[0], "day=") {
		t.Fatalf("the browser query reached the thumbnail upstream: %q", stub.thumbRequests[0])
	}

	// An in-progress row must not be cached by any intermediary. It gets its
	// own handler because the first handler has already cached this day.
	progressItem := eventsStubItem("review-progress", "front_door", start, start+60, "detection", []string{"person"}, nil, []string{"event-progress"})
	progressItem.EndTime = nil
	progressStub := &eventsFrigateStub{
		items: []reviewItem{progressItem},
		clips: map[string]bool{"event-progress": false},
		thumb: eventsStubJPEG(),
	}
	progressServer, progressClient := eventsTestServer(t, progressStub)
	response, err = progressClient.Get(progressServer.URL + "/ui/events/thumb/review-progress?day=2026-11-14")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if got := response.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("in-progress Cache-Control = %q", got)
	}
}

func TestEventsThumbRefusesPathsOutsideTheReviewDirectory(t *testing.T) {
	start := playbackStart(t, time.UTC, 2026, 11, 14, 10, 0)
	paths := []string{
		"/etc/passwd",
		"/media/frigate/clips/review/../../etc/passwd",
		"/media/frigate/clips/review/./thumb.webp",
		"/media/frigate/clips/review//thumb.webp",
		"/media/frigate/clips/other/thumb.webp",
		"/media/frigate/clips/reviewish/thumb.webp",
		"clips/review/thumb.webp",
		`\\media\\frigate\\clips\\review\\thumb.webp`,
		"/media/frigate/clips/review/thumb%2e.webp",
		"/media/frigate/clips/review/thumb.webp?path=/etc/passwd",
		"https://example.com/clips/review/thumb.webp",
	}
	for _, thumbPath := range paths {
		t.Run(thumbPath, func(t *testing.T) {
			item := eventsStubItem("review-alert", "front_door", start, start+60, "alert", []string{"person"}, nil, []string{"event-alert"})
			item.ThumbPath = thumbPath
			stub := &eventsFrigateStub{
				items: []reviewItem{item},
				clips: map[string]bool{"event-alert": true},
				thumb: eventsStubJPEG(),
			}
			server, client := eventsTestServer(t, stub)
			response, err := client.Get(server.URL + "/ui/events/thumb/review-alert?day=2026-11-14")
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusNotFound {
				t.Fatalf("status = %d, want %d", response.StatusCode, http.StatusNotFound)
			}
			if len(stub.thumbRequests) != 0 {
				t.Fatalf("a refused path reached the thumbnail upstream: %v", stub.thumbRequests)
			}
		})
	}
}

func TestEventsThumbIgnoresAPathFromTheQueryString(t *testing.T) {
	start := playbackStart(t, time.UTC, 2026, 11, 14, 10, 0)
	stub := &eventsFrigateStub{
		items: []reviewItem{
			eventsStubItem("review-alert", "front_door", start, start+60, "alert", []string{"person"}, nil, []string{"event-alert"}),
		},
		clips: map[string]bool{"event-alert": true},
		thumb: eventsStubJPEG(),
	}
	server, client := eventsTestServer(t, stub)
	response, err := client.Get(server.URL + "/ui/events/thumb/review-alert?day=2026-11-14&thumb_path=/etc/passwd")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", response.StatusCode)
	}
	if len(stub.thumbRequests) != 1 || stub.thumbRequests[0] != "/clips/review/thumb-review-alert.webp" {
		t.Fatalf("thumbnail requests = %v", stub.thumbRequests)
	}
}

func TestEventsThumbRequiresDayAndSession(t *testing.T) {
	start := playbackStart(t, time.UTC, 2026, 11, 14, 10, 0)
	stub := &eventsFrigateStub{
		items: []reviewItem{
			eventsStubItem("review-alert", "front_door", start, start+60, "alert", []string{"person"}, nil, []string{"event-alert"}),
		},
		clips: map[string]bool{"event-alert": true},
		thumb: []byte("not-an-image"),
	}
	server, client := eventsTestServer(t, stub)
	status, body := getPage(t, client, server.URL+"/ui/events/thumb/review-alert")
	if status != http.StatusBadRequest {
		t.Fatalf("missing day status = %d\n%s", status, body)
	}

	authServer := newAuthTestServer(t, routeTestSetupToken, auth.DefaultRateLimitPolicy())
	if _, err := authServer.store.CompleteSetup(routeTestSetupToken, testPassword, "127.0.0.1:1"); err != nil {
		t.Fatal(err)
	}
	status, body = getPage(t, authServer.client, authServer.server.URL+"/ui/events/thumb/review-alert?day=2026-11-14")
	if status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated thumb status = %d, want %d\n%s", status, http.StatusUnauthorized, body)
	}
	if strings.Contains(body, "<!DOCTYPE") {
		t.Fatal("an unauthenticated thumbnail request rendered the login page")
	}
}

func TestEventsFrigateClientBoundsAndParsesReviewRows(t *testing.T) {
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.RequestURI())
		_, _ = w.Write([]byte(`[{"id":"review-1","camera":"front_door","start_time":100.5,"end_time":160.5,"severity":"alert","thumb_path":"/media/frigate/clips/review/thumb.webp","data":{"detections":["event-1"],"objects":["person"],"sub_labels":["delivery"],"zones":["porch"],"unknown":"ignored"},"future_field":true}]`))
	}))
	defer server.Close()
	client := newEventsFrigateClient(server.URL)
	items, err := client.reviewItems(context.Background(), 100, 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	item := items[0]
	if item.ID != "review-1" || item.Camera != "front_door" || item.StartTime != 100.5 ||
		item.EndTime == nil || *item.EndTime != 160.5 || item.Severity != "alert" ||
		item.ThumbPath != "/media/frigate/clips/review/thumb.webp" {
		t.Fatalf("item = %+v", item)
	}
	if len(item.Data.Detections) != 1 || item.Data.Detections[0] != "event-1" ||
		len(item.Data.Objects) != 1 || item.Data.SubLabels[0] != "delivery" {
		t.Fatalf("data = %+v", item.Data)
	}
	if len(seen) != 1 || !strings.Contains(seen[0], "/api/review?after=100&before=200") {
		t.Fatalf("requests = %v", seen)
	}

	for _, window := range [][2]int64{{200, 100}, {-1, 100}, {100, 100}, {0, eventsReviewMaxWindow + 1}} {
		before := len(seen)
		if _, err := client.reviewItems(context.Background(), window[0], window[1]); !errors.Is(err, errEventsRange) {
			t.Fatalf("window %v error = %v, want %v", window, err, errEventsRange)
		}
		if len(seen) != before {
			t.Fatalf("window %v reached the upstream", window)
		}
	}
}

func TestEventsFrigateClientReviewCameraFilter(t *testing.T) {
	var seen string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.URL.Query().Get("cameras")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer server.Close()
	client := newEventsFrigateClient(server.URL)

	if _, err := client.reviewItemsFor(context.Background(), 100, 200, []string{"front_door", "driveway"}); err != nil {
		t.Fatal(err)
	}
	if seen != "front_door,driveway" {
		t.Fatalf("review cameras = %q, want the wall's visible cameras", seen)
	}
	if _, err := client.reviewItems(context.Background(), 100, 200); err != nil {
		t.Fatal(err)
	}
	if seen != "" {
		t.Fatalf("the events list sent a camera filter: %q", seen)
	}
}

func TestEventsFrigateClientReadsClipAvailability(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/events") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("cameras") != "" {
			t.Errorf("the events list sent a camera filter: %q", r.URL.Query().Get("cameras"))
		}
		_, _ = w.Write([]byte(`[{"id":"event-1","has_clip":true,"future_field":1},{"id":"event-2","has_clip":false}]`))
	}))
	defer server.Close()
	client := newEventsFrigateClient(server.URL)
	clips, err := client.eventClips(context.Background(), 100, 200)
	if err != nil {
		t.Fatal(err)
	}
	if !clips["event-1"] || clips["event-2"] {
		t.Fatalf("clips = %+v", clips)
	}
}

func TestReviewThumbTargetAllowlist(t *testing.T) {
	valid, err := reviewThumbTarget("http://127.0.0.1:5000", "/media/frigate/clips/review/thumb-front_door-1.webp")
	if err != nil {
		t.Fatal(err)
	}
	if got := valid.String(); got != "http://127.0.0.1:5000/clips/review/thumb-front_door-1.webp" {
		t.Fatalf("valid target = %q", got)
	}
	for _, value := range []string{
		"",
		"/etc/passwd",
		"/media/frigate/clips/review/../../etc/passwd",
		"/media/frigate/clips/review/./thumb.webp",
		"/media/frigate/clips/review//thumb.webp",
		"/media/frigate/clips/reviewish/thumb.webp",
		"/media/frigate/clips/other/thumb.webp",
		"clips/review/thumb.webp",
		`\\media\\frigate\\clips\\review\\thumb.webp`,
		"/media/frigate/clips/review/thumb%2e.webp",
		"/media/frigate/clips/review/thumb.webp?x=1",
		"https://example.com/clips/review/thumb.webp",
	} {
		if _, err := reviewThumbTarget("http://127.0.0.1:5000", value); err == nil {
			t.Fatalf("reviewThumbTarget accepted %q", value)
		}
	}
	if _, err := reviewThumbTarget("not a URL", "/media/frigate/clips/review/thumb.webp"); err == nil {
		t.Fatal("an invalid recording service base was accepted")
	}
}

func TestEventsPageNavAndRouteMarking(t *testing.T) {
	if navSection("/ui/events") != "events" {
		t.Fatal("events is not a nav section")
	}
	if navSection("/ui/events/thumb/review-1") != "events" {
		t.Fatal("the thumbnail route is not in the events nav section")
	}
	routeFound := false
	for _, entry := range uiRoutes {
		if entry.Name == "events" {
			routeFound = true
			if !entry.Auth || !entry.Responsive || entry.Template != "events" {
				t.Fatalf("events route flags = auth %t, responsive %t, template %q", entry.Auth, entry.Responsive, entry.Template)
			}
		}
		if entry.Name == "events-thumb" && (!entry.Auth || entry.Responsive) {
			t.Fatalf("events-thumb flags = auth %t, responsive %t", entry.Auth, entry.Responsive)
		}
	}
	if !routeFound {
		t.Fatal("the events route is missing")
	}
}

func TestEventsPageThumbContentTypeRefusesNonImages(t *testing.T) {
	for _, value := range []string{"text/html", "image/svg+xml", "", "application/octet-stream"} {
		if got := eventThumbContentType(value); got != "" {
			t.Fatalf("eventThumbContentType(%q) = %q", value, got)
		}
	}
	for _, value := range []string{"image/jpeg", "image/png", "image/webp", "image/webp; charset=binary"} {
		if got := eventThumbContentType(value); got == "" {
			t.Fatalf("eventThumbContentType(%q) was refused", value)
		}
	}
}

func TestEventsPageMarksNavOnlyWithACamera(t *testing.T) {
	templates, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	render := func(data pageData) string {
		t.Helper()
		var output bytes.Buffer
		if err := templates.ExecuteTemplate(&output, "head", data); err != nil {
			t.Fatal(err)
		}
		return output.String()
	}
	after := render(pageData{
		Title:         "Events",
		Authenticated: true,
		ShowLiveNav:   true,
		ShowEventsNav: true,
		NavSection:    "events",
	})
	assertContains(t, after, `<a href="/ui/events" aria-current="page">Events</a>`)
	if strings.Index(after, `href="/ui/recordings"`) > strings.Index(after, `href="/ui/events"`) {
		t.Fatal("Events is not between Recordings and Configuration")
	}
	before := render(pageData{
		Title:         "Status",
		Authenticated: true,
		ShowLiveNav:   true,
	})
	if strings.Contains(before, `href="/ui/events"`) {
		t.Fatal("a device without a camera rendered the Events navigation entry")
	}
}

func TestEventsNavigationRequiresAnEnabledCamera(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		cameras string
		want    bool
	}{
		{
			name:    "no cameras",
			cameras: "cameras: []\n",
		},
		{
			name: "only a disabled camera",
			cameras: "cameras:\n" +
				"  - id: front_door\n    name: Front door\n    address: 10.77.0.20\n    enabled: false\n",
		},
		{
			name: "one enabled camera",
			cameras: "cameras:\n" +
				"  - id: front_door\n    name: Front door\n    address: 10.77.0.20\n",
			want: true,
		},
		{
			name: "one enabled and one disabled camera",
			cameras: "cameras:\n" +
				"  - id: front_door\n    name: Front door\n    address: 10.77.0.20\n" +
				"  - id: driveway\n    name: Driveway\n    address: 10.77.0.21\n    enabled: false\n",
			want: true,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			configPath := writeConfigCameras(t, testCase.cameras)
			status, body := renderSignedInPage(t, Options{
				ConfigPath: configPath,
			}, "/ui/status")
			if status != http.StatusOK {
				t.Fatalf("status page status = %d", status)
			}
			if got := strings.Contains(body, `href="/ui/events"`); got != testCase.want {
				t.Fatalf("events navigation entry present = %t, want %t", got, testCase.want)
			}
		})
	}
}

func TestEventsPageRejectsAnUnboundedReviewClientWindow(t *testing.T) {
	// The handler's own window is one day; this guards the client contract
	// against a future caller that tries to widen it.
	client := newEventsFrigateClient("http://127.0.0.1:1")
	_, err := client.reviewItems(context.Background(), 0, 86400*365)
	if !errors.Is(err, errEventsRange) {
		t.Fatalf("error = %v, want %v", err, errEventsRange)
	}
	if _, err := client.eventClips(context.Background(), 100, 200); err == nil {
		t.Fatal("an unreachable clip lookup returned no error")
	}
}

func TestEventsThumbErrorsUseNoStorePlainText(t *testing.T) {
	start := playbackStart(t, time.UTC, 2026, 11, 14, 10, 0)
	stub := &eventsFrigateStub{
		items: []reviewItem{
			eventsStubItem("review-alert", "front_door", start, start+60, "alert", []string{"person"}, nil, []string{"event-alert"}),
		},
		clips:     map[string]bool{"event-alert": true},
		thumb:     eventsStubJPEG(),
		thumbType: "text/html",
	}
	server, client := eventsTestServer(t, stub)
	response, err := client.Get(server.URL + "/ui/events/thumb/review-alert?day=2026-11-14")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d", response.StatusCode)
	}
	if got := response.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if !strings.HasPrefix(response.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("Content-Type = %q", response.Header.Get("Content-Type"))
	}
}

func TestEventsPageRendersSixRowsDeterministically(t *testing.T) {
	// The six-row case is the smallest list that proves the day window is not
	// accidentally limited to the default review API page.
	start := playbackStart(t, time.UTC, 2026, 11, 14, 8, 0)
	items := make([]reviewItem, 0, 6)
	clips := make(map[string]bool)
	for index := 0; index < 6; index++ {
		id := fmt.Sprintf("review-%d", index)
		detection := fmt.Sprintf("event-%d", index)
		items = append(items, eventsStubItem(id, "front_door", start+int64(index*60), start+int64(index*60)+30, "detection", []string{"person"}, nil, []string{detection}))
		clips[detection] = true
	}
	stub := &eventsFrigateStub{items: items, clips: clips, thumb: eventsStubJPEG()}
	server, client := eventsTestServer(t, stub)
	body := getPageBody(t, client, server.URL+"/ui/events?day=2026-11-14")
	for index := 0; index < 6; index++ {
		assertContains(t, body, fmt.Sprintf(`data-events-id="review-%d"`, index))
	}
}

func eventsReviewCallCount(stub *eventsFrigateStub) int {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	count := 0
	for _, request := range stub.requests {
		if strings.HasPrefix(request, "/api/review") {
			count++
		}
	}
	return count
}

func TestEventsThumbsShareOneReviewReadPerDay(t *testing.T) {
	start := playbackStart(t, time.UTC, 2026, 11, 14, 10, 0)
	stub := &eventsFrigateStub{
		items: []reviewItem{
			eventsStubItem("review-alert", "front_door", start, start+60, "alert", []string{"person"}, nil, []string{"event-alert"}),
		},
		clips: map[string]bool{"event-alert": true},
		thumb: eventsStubJPEG(),
	}
	server, client := eventsTestServer(t, stub)

	for range 5 {
		response, err := client.Get(server.URL + "/ui/events/thumb/review-alert?day=2026-11-14")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(io.Discard, response.Body); err != nil {
			response.Body.Close()
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("thumb status = %d", response.StatusCode)
		}
	}
	if got := eventsReviewCallCount(stub); got != 1 {
		t.Fatalf("five thumbnails for one day made %d review calls, want 1", got)
	}
	stub.mu.Lock()
	thumbRequests := len(stub.thumbRequests)
	stub.mu.Unlock()
	if thumbRequests != 5 {
		t.Fatalf("thumbnail fetches = %d, want one per image (5)", thumbRequests)
	}
}

func TestEventsReviewCacheDoesNotCrossDays(t *testing.T) {
	dayOne := playbackStart(t, time.UTC, 2026, 11, 14, 10, 0)
	dayTwo := playbackStart(t, time.UTC, 2026, 11, 13, 10, 0)
	stub := &eventsFrigateStub{
		items: []reviewItem{
			eventsStubItem("review-day-one", "front_door", dayOne, dayOne+60, "alert", []string{"person"}, nil, []string{"event-one"}),
			eventsStubItem("review-day-two", "front_door", dayTwo, dayTwo+60, "detection", []string{"car"}, nil, []string{"event-two"}),
		},
		clips: map[string]bool{"event-one": true, "event-two": true},
		thumb: eventsStubJPEG(),
	}
	server, client := eventsTestServer(t, stub)

	for _, request := range []struct {
		id  string
		day string
	}{
		{id: "review-day-one", day: "2026-11-14"},
		{id: "review-day-two", day: "2026-11-13"},
	} {
		response, err := client.Get(server.URL + "/ui/events/thumb/" + request.id + "?day=" + request.day)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s status = %d", request.day, response.StatusCode)
		}
	}
	if got := eventsReviewCallCount(stub); got != 2 {
		t.Fatalf("two days made %d review calls, want 2", got)
	}
}

func TestEventsReviewCacheExpiresAfterTTL(t *testing.T) {
	cache := newEventsReviewCache()
	now := time.Date(2026, 11, 14, 10, 0, 0, 0, time.UTC)
	key := eventsReviewKey{after: 100, before: 200}
	loads := 0
	load := func(context.Context) ([]reviewItem, error) {
		loads++
		return []reviewItem{{ID: "review-1"}}, nil
	}
	for _, step := range []struct {
		at   time.Time
		want int
	}{
		{at: now, want: 1},
		{at: now.Add(eventsReviewCacheTTL - time.Millisecond), want: 1},
		{at: now.Add(eventsReviewCacheTTL), want: 2},
	} {
		if _, err := cache.getOrLoad(context.Background(), key, step.at, load); err != nil {
			t.Fatal(err)
		}
		if loads != step.want {
			t.Fatalf("loads at %s = %d, want %d", step.at, loads, step.want)
		}
	}
}

func eventRowFragment(body, id string) string {
	marker := `data-events-id="` + id + `"`
	start := strings.Index(body, marker)
	if start < 0 {
		return ""
	}
	rest := body[start:]
	end := strings.Index(rest, "</li>")
	if end < 0 {
		return rest
	}
	return rest[:end]
}

func TestEventsPageInProgressClipCopy(t *testing.T) {
	start := playbackStart(t, time.UTC, 2026, 11, 14, 10, 0)
	progress := eventsStubItem("review-progress", "front_door", start, start+60, "detection", []string{"person"}, nil, []string{"event-progress"})
	progress.EndTime = nil
	stub := &eventsFrigateStub{
		items: []reviewItem{
			progress,
			eventsStubItem("review-pruned", "driveway", start-60, start, "alert", []string{"car"}, nil, []string{"event-pruned"}),
		},
		clips: map[string]bool{"event-progress": false, "event-pruned": false},
		thumb: eventsStubJPEG(),
	}
	server, client := eventsTestServer(t, stub)
	body := getPageBody(t, client, server.URL+"/ui/events?day=2026-11-14")

	progressRow := eventRowFragment(body, "review-progress")
	assertContains(t, progressRow,
		`data-events-clip="recording"`,
		"Still recording. The clip appears when the event ends.",
	)
	if strings.Contains(progressRow, "Clip unavailable") {
		t.Fatal("an in-progress row claims its clip is unavailable")
	}
	if strings.Contains(progressRow, "<video") {
		t.Fatal("an in-progress row rendered a player without an end")
	}

	prunedRow := eventRowFragment(body, "review-pruned")
	assertContains(t, prunedRow,
		`data-events-clip="pruned"`,
		"Clip unavailable.",
	)
	if strings.Contains(prunedRow, "Still recording") {
		t.Fatal("a finished pruned row claims it is still recording")
	}
}
