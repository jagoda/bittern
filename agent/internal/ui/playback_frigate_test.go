package ui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPlaybackFrigateClientReadsDaysSummaryAndSegments(t *testing.T) {
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.RequestURI())
		switch r.URL.Path {
		case "/api/recordings/summary":
			if r.URL.Query().Get("timezone") != "Europe/Berlin" {
				t.Errorf("global timezone = %q", r.URL.Query().Get("timezone"))
			}
			_, _ = w.Write([]byte(`{"2026-11-14":true,"2026-11-13":false}`))
		case "/api/front_door/recordings/summary":
			if r.URL.Query().Get("timezone") != "Europe/Berlin" {
				t.Errorf("camera timezone = %q", r.URL.Query().Get("timezone"))
			}
			_, _ = w.Write([]byte(`[{"day":"2026-11-14","events":2,"hours":[{"hour":"09","duration":1800,"motion":10,"objects":2}]}]`))
		case "/api/front_door/recordings":
			if r.URL.Query().Get("after") != "100" || r.URL.Query().Get("before") != "200" {
				t.Errorf("recordings window = %q", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`[{"start_time":100.5,"end_time":199.5}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := newPlaybackFrigateClient(server.URL)
	if client.BaseURL != server.URL {
		t.Fatalf("base URL = %q", client.BaseURL)
	}
	ctx := context.Background()

	days, err := client.recordingDays(ctx, "Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	if !days["2026-11-14"] || days["2026-11-13"] {
		t.Fatalf("days = %+v", days)
	}
	summaries, err := client.cameraSummary(ctx, "front_door", "Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	if len(summaries) != 1 || summaries[0].Day != "2026-11-14" || len(summaries[0].Hours) != 1 ||
		summaries[0].Hours[0].Hour != "09" || summaries[0].Hours[0].Duration != 1800 {
		t.Fatalf("summaries = %+v", summaries)
	}
	segments, err := client.recordingsBetween(ctx, "front_door", 100, 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(segments) != 1 || segments[0].StartTime != 100.5 || segments[0].EndTime != 199.5 {
		t.Fatalf("segments = %+v", segments)
	}
	if len(seen) != 3 {
		t.Fatalf("requests = %v", seen)
	}
	if !strings.Contains(seen[0], "timezone=Europe%2FBerlin") {
		t.Fatalf("timezone was not escaped in %q", seen[0])
	}
}

func TestPlaybackFrigateClientMapsErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{name: "not found", status: http.StatusNotFound, body: `{"message":"missing"}`, want: errPlaybackNotFound},
		{name: "server error", status: http.StatusInternalServerError, body: `{}`, want: errPlaybackUpstream},
		{name: "malformed", status: http.StatusOK, body: `{`, want: errPlaybackUpstream},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(testCase.status)
				_, _ = w.Write([]byte(testCase.body))
			}))
			defer server.Close()
			client := newPlaybackFrigateClient(server.URL)
			_, err := client.cameraSummary(context.Background(), "front_door", "UTC")
			if !errors.Is(err, testCase.want) {
				t.Fatalf("error = %v, want %v", err, testCase.want)
			}
		})
	}
}

func TestPlaybackFrigateClientErrorOmitsTheLoopbackURL(t *testing.T) {
	client := newPlaybackFrigateClient("http://127.0.0.1:1")
	_, err := client.recordingDays(context.Background(), "UTC")
	if err == nil {
		t.Fatal("unreachable recording service returned no error")
	}
	if strings.Contains(err.Error(), "127.0.0.1") || strings.Contains(err.Error(), "http://") {
		t.Fatalf("transport error leaked the loopback URL: %v", err)
	}
}

func TestPlaybackFrigateClientTimesOut(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	client := newPlaybackFrigateClient(server.URL)
	client.Client.Timeout = 10 * time.Millisecond
	_, err := client.recordingDays(context.Background(), "UTC")
	if !errors.Is(err, errPlaybackUpstream) {
		t.Fatalf("timeout error = %v, want %v", err, errPlaybackUpstream)
	}
}

// Keep the JSON types aligned with Frigate 0.18.3's documented fields.
func TestPlaybackFrigateSummaryJSONShapes(t *testing.T) {
	for _, payload := range []string{
		`{"2026-11-14":true}`,
		`[{"day":"2026-11-14","hours":[{"hour":"10","duration":123.4}]}]`,
	} {
		var target any = &map[string]bool{}
		if strings.HasPrefix(payload, "[") {
			target = &[]playbackDaySummary{}
		}
		if err := json.Unmarshal([]byte(payload), target); err != nil {
			t.Fatalf("decode %s: %v", payload, err)
		}
	}
}
