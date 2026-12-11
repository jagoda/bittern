package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	playbackFrigateTimeout    = 2 * time.Second
	playbackSummaryMaxBytes   = 1 << 20
	playbackRecordingMaxBytes = 4 << 20
)

var (
	// errPlaybackNotFound is the loopback API's explicit "no such recording"
	// answer. The page treats it as an empty result; the media proxy maps it to
	// the same 404 the browser would otherwise see from Frigate.
	errPlaybackNotFound = errors.New("recording service has no such recording")
	// errPlaybackUpstream covers a transport failure, a non-2xx answer other
	// than 404, and a response this client cannot decode. It never contains a
	// URL, host, credential, or camera address.
	errPlaybackUpstream = errors.New("recording service request failed")
)

// playbackDaySummary is one camera's calendar day in Frigate's hourly summary.
type playbackDaySummary struct {
	Day   string                `json:"day"`
	Hours []playbackHourSummary `json:"hours"`
}

// playbackHourSummary is one hour of one camera's summary. Duration is in
// seconds; Frigate already rounds it to a whole number.
type playbackHourSummary struct {
	Hour     string  `json:"hour"`
	Duration float64 `json:"duration"`
}

// playbackSegment is the part of a Frigate recording row this slice needs.
type playbackSegment struct {
	StartTime float64 `json:"start_time"`
	EndTime   float64 `json:"end_time"`
}

// playbackFrigateClient reads the unauthenticated loopback recording API. It
// deliberately has no generic URL fetch: the caller names a camera and either
// a timezone or a bounded time window, and the client builds the path.
type playbackFrigateClient struct {
	BaseURL string
	Client  *http.Client
}

func newPlaybackFrigateClient(baseURL string) *playbackFrigateClient {
	base := strings.TrimSpace(baseURL)
	if base == "" {
		base = defaultFrigateURL
	}
	return &playbackFrigateClient{
		BaseURL: strings.TrimRight(base, "/"),
		Client:  &http.Client{Timeout: playbackFrigateTimeout},
	}
}

// recordingDays answers which calendar days have footage in the configured
// zone. Frigate returns a JSON object keyed by YYYY-MM-DD.
func (c *playbackFrigateClient) recordingDays(ctx context.Context, zone string) (map[string]bool, error) {
	query := url.Values{"timezone": {zone}}
	days := make(map[string]bool)
	if err := c.getJSON(ctx, "/api/recordings/summary?"+query.Encode(), &days, playbackSummaryMaxBytes); err != nil {
		return nil, err
	}
	return days, nil
}

// cameraSummary answers one camera's hourly summary. Frigate returns one entry
// per day with an hours list.
func (c *playbackFrigateClient) cameraSummary(ctx context.Context, camera, zone string) ([]playbackDaySummary, error) {
	query := url.Values{"timezone": {zone}}
	path := "/api/" + url.PathEscape(camera) + "/recordings/summary?" + query.Encode()
	var days []playbackDaySummary
	if err := c.getJSON(ctx, path, &days, playbackSummaryMaxBytes); err != nil {
		return nil, err
	}
	return days, nil
}

// recordingsBetween returns the recording rows that overlap the bounded window.
// The recordings page asks for the selected day, bounded by the retention day
// and by now, so the rail and the per-minute playable check share one query.
func (c *playbackFrigateClient) recordingsBetween(ctx context.Context, camera string, after, before int64) ([]playbackSegment, error) {
	query := url.Values{
		"after":  {strconv.FormatInt(after, 10)},
		"before": {strconv.FormatInt(before, 10)},
	}
	path := "/api/" + url.PathEscape(camera) + "/recordings?" + query.Encode()
	var segments []playbackSegment
	if err := c.getJSON(ctx, path, &segments, playbackRecordingMaxBytes); err != nil {
		return nil, err
	}
	return segments, nil
}

func (c *playbackFrigateClient) getJSON(ctx context.Context, path string, target any, limit int64) error {
	if ctx == nil {
		ctx = context.Background()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return fmt.Errorf("%w: request could not be built", errPlaybackUpstream)
	}
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: playbackFrigateTimeout}
	}
	response, err := client.Do(request)
	if err != nil {
		return errPlaybackUpstream
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return errPlaybackNotFound
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return fmt.Errorf("%w: HTTP %d", errPlaybackUpstream, response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return fmt.Errorf("%w: response could not be read", errPlaybackUpstream)
	}
	if int64(len(body)) > limit {
		return fmt.Errorf("%w: response is too large", errPlaybackUpstream)
	}
	if err := json.Unmarshal(body, target); err != nil {
		return fmt.Errorf("%w: response could not be decoded", errPlaybackUpstream)
	}
	return nil
}
