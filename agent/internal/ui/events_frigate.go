package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strconv"
	"strings"
)

const (
	// eventsReviewMaxWindow bounds one review query to a little more than the
	// longest appliance-zone day, so a daylight-saving day still fits and a
	// caller can never ask for the whole history.
	eventsReviewMaxWindow = 26 * 3600
	eventsReviewMaxBytes  = 4 << 20
	eventsClipMaxBytes    = 8 << 20
	// eventsClipLookupLimit keeps the one bounded event query that answers
	// has_clip far below a full-history read. A result at the limit is treated
	// as incomplete, so a busy day becomes "unknown" rather than a false
	// "clip unavailable" for the rows the read did not reach.
	eventsClipLookupLimit = 10000
)

// errEventsRange is a request this client refuses before it reaches Frigate:
// an inverted, negative, or over-long window.
var errEventsRange = errors.New("event range is not valid")

// reviewItemData is the documented data object on a Frigate review row. The
// lists that decide this page are the objects, sub-labels, zones and the event
// IDs whose clips the item refers to. Unknown keys are ignored, so a field
// this page does not read is treated as absent.
type reviewItemData struct {
	Detections []string `json:"detections"`
	Objects    []string `json:"objects"`
	SubLabels  []string `json:"sub_labels"`
	Zones      []string `json:"zones"`
}

// reviewItem is the documented part of a Frigate 0.18.3 review row. The row
// carries no has_clip field, so clip availability is read from the event rows
// named by data.detections in one bounded query.
type reviewItem struct {
	ID        string         `json:"id"`
	Camera    string         `json:"camera"`
	StartTime float64        `json:"start_time"`
	EndTime   *float64       `json:"end_time"`
	Severity  string         `json:"severity"`
	ThumbPath string         `json:"thumb_path"`
	Data      reviewItemData `json:"data"`
}

// eventClip is the documented part of a Frigate event row used for clip
// availability. A pruned recording flips has_clip to false while the event and
// its review row can survive until review retention expires.
type eventClip struct {
	ID      string `json:"id"`
	HasClip bool   `json:"has_clip"`
}

// eventsFrigateClient reads the unauthenticated loopback review and event API.
// It embeds the playback client for its timeout, size limit and error mapping,
// and builds every path itself.
type eventsFrigateClient struct {
	*playbackFrigateClient
}

func newEventsFrigateClient(baseURL string) *eventsFrigateClient {
	return &eventsFrigateClient{playbackFrigateClient: newPlaybackFrigateClient(baseURL)}
}

// reviewItems returns the review rows that overlap one bounded window. The
// window is always explicit; there is no default that could read a day or the
// whole history. It reads every camera, which is the events list's contract.
func (c *eventsFrigateClient) reviewItems(ctx context.Context, after, before int64) ([]reviewItem, error) {
	return c.reviewItemsFor(ctx, after, before, nil)
}

// reviewItemsFor adds the optional camera filter the recordings rail uses, so
// one bounded query covers the wall's visible cameras instead of one query per
// marker. An empty list keeps the events list's all-camera read.
func (c *eventsFrigateClient) reviewItemsFor(ctx context.Context, after, before int64, cameras []string) ([]reviewItem, error) {
	if !eventsWindowValid(after, before) {
		return nil, errEventsRange
	}
	query := url.Values{
		"after":  {strconv.FormatInt(after, 10)},
		"before": {strconv.FormatInt(before, 10)},
	}
	if len(cameras) > 0 {
		cleaned := make([]string, 0, len(cameras))
		for _, camera := range cameras {
			camera = strings.TrimSpace(camera)
			if camera != "" {
				cleaned = append(cleaned, camera)
			}
		}
		if len(cleaned) > 0 {
			query.Set("cameras", strings.Join(cleaned, ","))
		}
	}
	var items []reviewItem
	if err := c.getJSON(ctx, "/api/review?"+query.Encode(), &items, eventsReviewMaxBytes); err != nil {
		return nil, err
	}
	return items, nil
}

// eventClips returns has_clip for the events that start in one bounded window.
// The caller maps the review row's detection IDs onto this result.
func (c *eventsFrigateClient) eventClips(ctx context.Context, after, before int64) (map[string]bool, error) {
	if !eventsWindowValid(after, before) {
		return nil, errEventsRange
	}
	query := url.Values{
		"after":  {strconv.FormatInt(after, 10)},
		"before": {strconv.FormatInt(before, 10)},
		"limit":  {strconv.Itoa(eventsClipLookupLimit)},
	}
	var rows []eventClip
	if err := c.getJSON(ctx, "/api/events?"+query.Encode(), &rows, eventsClipMaxBytes); err != nil {
		return nil, err
	}
	if len(rows) >= eventsClipLookupLimit {
		return nil, fmt.Errorf("%w: clip lookup reached its limit", errPlaybackUpstream)
	}
	clips := make(map[string]bool, len(rows))
	for _, row := range rows {
		if row.ID == "" {
			continue
		}
		clips[row.ID] = row.HasClip
	}
	return clips, nil
}

func eventsWindowValid(after, before int64) bool {
	if after < 0 || before <= after {
		return false
	}
	return before-after <= eventsReviewMaxWindow
}

// reviewThumbTarget turns the row's documented thumb_path into one upstream
// URL. It accepts only a clean path under /media/frigate/clips/review/, strips
// the documented /media/frigate prefix, and never accepts a host, query,
// fragment, backslash, escape, or dot segment.
func reviewThumbTarget(baseURL, thumbPath string) (*url.URL, error) {
	const (
		mediaPrefix = "/media/frigate"
		reviewRoot  = mediaPrefix + "/clips/review/"
	)
	cleaned := strings.TrimSpace(thumbPath)
	if cleaned == "" || !strings.HasPrefix(cleaned, reviewRoot) {
		return nil, errors.New("review thumbnail is outside the review directory")
	}
	for _, char := range cleaned {
		if char == '\\' || char == '%' || char == '?' || char == '#' || char == 0 {
			return nil, errors.New("review thumbnail path is not a plain local path")
		}
		if char < 0x20 || char == 0x7f {
			return nil, errors.New("review thumbnail path is not a plain local path")
		}
	}
	// A dot segment or a doubled separator changes the cleaned path, so the
	// strict equality check refuses it rather than resolving it.
	if path.Clean(cleaned) != cleaned {
		return nil, errors.New("review thumbnail path is not clean")
	}
	target, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || target.Scheme == "" || target.Host == "" {
		return nil, errors.New("recording service base is invalid")
	}
	target.Path = strings.TrimPrefix(cleaned, mediaPrefix)
	target.RawPath = ""
	target.RawQuery = ""
	target.Fragment = ""
	return target, nil
}
