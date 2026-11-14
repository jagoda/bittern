package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/logging"
	"bittern.invalid/agent/internal/redact"
	"bittern.invalid/agent/internal/render"
	"bittern.invalid/agent/internal/status"
	"bittern.invalid/agent/internal/ui"
)

func testBuilder(t *testing.T) *status.Builder {
	t.Helper()
	path := filepath.Join("..", "..", "internal", "status", "testdata", "config.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, validationErrors := config.Parse(data)
	if len(validationErrors) != 0 {
		t.Fatalf("config fixture is invalid: %v", validationErrors)
	}
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	signature := "0.18.2"
	cameras := 1
	free := uint64(1 << 40)
	members := 1
	slot := "a"
	generation := int64(7)
	level := "configuration"
	completed := now.Add(-time.Hour)
	lan := "192.168.1.50/24"
	cam := "10.77.0.1/24"
	up := true

	return status.New("/etc/bittern/appliance.yaml", status.Options{
		Probes: status.Probes{
			Config: status.ConfigProbeFunc(func(string) status.ConfigObservation {
				return status.ConfigObservation{Present: true, Config: cfg}
			}),
			Render: status.RenderProbeFunc(render.Render),
			Frigate: status.FrigateProbeFunc(func(context.Context) status.FrigateObservation {
				return status.FrigateObservation{Reachable: true, Version: &signature, CameraCount: &cameras}
			}),
			Storage: status.StorageProbeFunc(func(context.Context, string) status.StorageObservation {
				return status.StorageObservation{
					Present:        true,
					FreeBytes:      &free,
					MemberCount:    &members,
					MissingMembers: []string{},
				}
			}),
			Network: status.NetworkProbeFunc(func(context.Context) status.NetworkObservation {
				return status.NetworkObservation{
					LAN0: status.InterfaceObservation{Present: true, Address: &lan, Carrier: &up},
					CAM0: status.InterfaceObservation{Present: true, Address: &cam, Carrier: &up},
				}
			}),
			Updates: status.UpdateProbeFunc(func(context.Context) status.UpdateObservation {
				return status.UpdateObservation{Known: true, Slot: &slot, Generation: &generation}
			}),
			Reset: status.ResetProbeFunc(func(context.Context) status.ResetObservation {
				return status.ResetObservation{Known: true, Level: &level, CompletedAt: &completed}
			}),
		},
		Redactor: redact.New(),
		Now:      func() time.Time { return now },
	})
}

func TestStatusEndpoint(t *testing.T) {
	var logs bytes.Buffer
	handler := newHandler(testBuilder(t), logging.New(&logs, redact.New()), "test-1")

	request := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status code: %d", response.Code)
	}
	if contentType := response.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "application/json") {
		t.Fatalf("content type: %q", contentType)
	}

	var document status.Document
	if err := json.Unmarshal(response.Body.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	if document.Schema != status.SchemaVersion {
		t.Fatalf("schema: %d", document.Schema)
	}
	if document.State != status.StateReady {
		t.Fatalf("state: %s (%s)", document.State, document.Reason)
	}
	if strings.Count(logs.String(), "\n") != 1 {
		t.Fatalf("expected one structured log line, got %q", logs.String())
	}
}

func TestVersionEndpoint(t *testing.T) {
	handler := newHandler(testBuilder(t), logging.New(&bytes.Buffer{}, redact.New()), "test-1")
	request := httptest.NewRequest(http.MethodGet, "/api/version", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status code: %d", response.Code)
	}
	var payload struct {
		Version      string `json:"version"`
		StatusSchema int    `json:"status_schema"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Version != "test-1" || payload.StatusSchema != status.SchemaVersion {
		t.Fatalf("unexpected version payload: %+v", payload)
	}
}

func TestStatusEndpointRejectsOtherMethods(t *testing.T) {
	handler := newHandler(testBuilder(t), logging.New(&bytes.Buffer{}, redact.New()), "test-1")
	request := httptest.NewRequest(http.MethodPost, "/api/status", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /api/status returned %d", response.Code)
	}
}

func TestValidateListen(t *testing.T) {
	valid := []string{"127.0.0.1:8080", "localhost:8080", "[::1]:8080", "127.0.0.2:9000"}
	for _, address := range valid {
		if err := validateListen(address); err != nil {
			t.Errorf("%s should be accepted: %v", address, err)
		}
	}
	invalid := []string{"0.0.0.0:8080", ":8080", "192.168.1.2:8080", "127.0.0.1", "127.0.0.1:http", "127.0.0.1:0"}
	for _, address := range invalid {
		if err := validateListen(address); err == nil {
			t.Errorf("%s should be rejected", address)
		}
	}
}

func TestUIRoutesAreMountedSeparately(t *testing.T) {
	uiHandler, err := ui.NewHandler(ui.Options{
		Status:  ui.MockStatusProvider{},
		Checks:  ui.MockChecks{},
		Applier: ui.StubApplier{},
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := newHandler(testBuilder(t), logging.New(&bytes.Buffer{}, redact.New()), "test-1", uiHandler)

	request := httptest.NewRequest(http.MethodGet, "/ui/wizard", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET /ui/wizard returned %d", response.Code)
	}
	if !strings.Contains(response.Body.String(), "Welcome to Bittern") {
		t.Fatal("wizard page did not render")
	}

	request = httptest.NewRequest(http.MethodGet, "/", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusSeeOther {
		t.Fatalf("GET / returned %d", response.Code)
	}
	if location := response.Header().Get("Location"); location != "/ui/" {
		t.Fatalf("GET / location: %q", location)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/status", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET /api/status returned %d", response.Code)
	}
	if contentType := response.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "application/json") {
		t.Fatalf("status API content type: %q", contentType)
	}
}
