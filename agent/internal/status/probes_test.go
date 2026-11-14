package status

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHTTPFrigateProbe(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			_, _ = w.Write([]byte("0.18.2\n"))
		case "/api/stats":
			_, _ = w.Write([]byte(`{"cameras":{"front_door":{"camera_fps":5}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	observation := NewHTTPFrigateProbe(server.URL, time.Second).Probe(context.Background())
	if !observation.Reachable {
		t.Fatalf("server was not reachable: %s", observation.LastError)
	}
	if observation.Version == nil || *observation.Version != "0.18.2" {
		t.Fatalf("version: %v", observation.Version)
	}
	if observation.CameraCount == nil || *observation.CameraCount != 1 {
		t.Fatalf("camera count: %v", observation.CameraCount)
	}
	if observation.LastError != "" {
		t.Fatalf("unexpected error: %s", observation.LastError)
	}
}

func TestHTTPFrigateProbePartialFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/version" {
			_, _ = w.Write([]byte("0.18.2"))
			return
		}
		http.Error(w, "stats unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	observation := NewHTTPFrigateProbe(server.URL, time.Second).Probe(context.Background())
	if !observation.Reachable {
		t.Fatal("version success should make Frigate reachable")
	}
	if observation.CameraCount != nil {
		t.Fatalf("camera count should be unknown: %d", *observation.CameraCount)
	}
	if !strings.Contains(observation.LastError, "503") {
		t.Fatalf("stats failure was not recorded: %q", observation.LastError)
	}
}

func TestHTTPFrigateProbeUnreachable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no", http.StatusInternalServerError)
	}))
	defer server.Close()

	observation := NewHTTPFrigateProbe(server.URL, time.Second).Probe(context.Background())
	if observation.Reachable {
		t.Fatal("HTTP failure should not be reported as reachable")
	}
	if observation.LastError == "" {
		t.Fatal("unreachable probe did not record an error")
	}
}

func TestFileStorageProbe(t *testing.T) {
	present := FileStorageProbe{}.Probe(context.Background(), t.TempDir())
	if !present.Present || present.FreeBytes == nil || present.MemberCount == nil {
		t.Fatalf("existing directory was not observed: %+v", present)
	}
	if *present.MemberCount != 1 {
		t.Fatalf("member count: %d", *present.MemberCount)
	}

	missing := FileStorageProbe{}.Probe(context.Background(), t.TempDir()+"/absent")
	if missing.Present {
		t.Fatalf("missing path was reported present: %+v", missing)
	}
	if missing.LastError == "" {
		t.Fatal("missing path did not record an error")
	}
}
