package ui

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultFrigateURL = "http://127.0.0.1:5000"
	snapshotTimeout   = 45 * time.Second
	snapshotRetry     = 2 * time.Second
	snapshotMaxBytes  = 8 << 20
)

// SnapshotResult is the visible camera check after apply. Err is a short,
// non-secret explanation; the wizard shows it on the done page.
type SnapshotResult struct {
	CameraID    string
	ContentType string
	Bytes       int
	CheckedAt   time.Time
	Err         string
}

// Succeeded reports whether Frigate returned a JPEG for the camera.
func (r SnapshotResult) Succeeded() bool {
	return r.Err == "" && r.Bytes > 0
}

// SnapshotChecker proves the adopted camera reaches Frigate after apply.
type SnapshotChecker interface {
	Check(context.Context, string) (SnapshotResult, error)
}

// FrigateSnapshotChecker reads the unauthenticated loopback API that the
// QEMU harness already uses. It retries while Frigate starts the camera, and
// returns the last failure instead of blocking the wizard forever.
type FrigateSnapshotChecker struct {
	BaseURL string
	Client  *http.Client
	Now     func() time.Time
	Retry   time.Duration
	Timeout time.Duration
}

// Check requests the camera's latest JPEG from Frigate.
func (c FrigateSnapshotChecker) Check(ctx context.Context, cameraID string) (SnapshotResult, error) {
	base := strings.TrimSpace(c.BaseURL)
	if base == "" {
		base = defaultFrigateURL
	}
	retry := c.Retry
	if retry <= 0 {
		retry = snapshotRetry
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = snapshotTimeout
	}
	now := c.Now
	if now == nil {
		now = time.Now
	}
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}

	deadline := now().Add(timeout)
	target := strings.TrimRight(base, "/") + "/api/" + url.PathEscape(cameraID) + "/latest.jpg"
	last := SnapshotResult{CameraID: cameraID, Err: "Frigate did not return a camera picture yet"}
	for {
		result := fetchSnapshot(ctx, client, target)
		result.CameraID = cameraID
		result.CheckedAt = now()
		if result.Succeeded() {
			return result, nil
		}
		last = result
		if now().Add(retry).After(deadline) {
			return last, fmt.Errorf("%s", last.Err)
		}
		select {
		case <-ctx.Done():
			last.Err = "the camera check ran out of time before Frigate delivered a picture"
			return last, ctx.Err()
		case <-time.After(retry):
		}
	}
}

func fetchSnapshot(ctx context.Context, client *http.Client, target string) SnapshotResult {
	result := SnapshotResult{}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		result.Err = "the camera check request could not be built"
		return result
	}
	response, err := client.Do(request)
	if err != nil {
		result.Err = "Frigate is not reachable on the appliance loopback address yet"
		return result
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		result.Err = fmt.Sprintf("Frigate answered the camera check with HTTP %d", response.StatusCode)
		return result
	}
	contentType := response.Header.Get("Content-Type")
	if !strings.HasPrefix(strings.ToLower(contentType), "image/") {
		result.Err = "Frigate answered the camera check without an image"
		return result
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, snapshotMaxBytes+1))
	if err != nil {
		result.Err = "the camera picture could not be read"
		return result
	}
	if len(data) == 0 || len(data) > snapshotMaxBytes {
		result.Err = "Frigate returned an empty or oversized camera picture"
		return result
	}
	result.ContentType = contentType
	result.Bytes = len(data)
	return result
}

// MockSnapshotChecker returns a fixed successful result for previews and tests.
type MockSnapshotChecker struct{}

// Check returns a sample JPEG result.
func (MockSnapshotChecker) Check(context.Context, string) (SnapshotResult, error) {
	return SnapshotResult{
		ContentType: "image/jpeg",
		Bytes:       48213,
		CheckedAt:   time.Now(),
	}, nil
}
