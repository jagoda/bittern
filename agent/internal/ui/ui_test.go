package ui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"bittern.invalid/agent/internal/assets"
	"bittern.invalid/agent/internal/status"
)

var testNow = time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)

type fakeApplier struct {
	err   error
	calls []ApplyRequest
}

func (f *fakeApplier) Apply(_ context.Context, request ApplyRequest) error {
	f.calls = append(f.calls, request)
	return f.err
}

func newTestServer(t *testing.T, options Options) (*httptest.Server, *http.Client) {
	t.Helper()
	if options.Now == nil {
		options.Now = func() time.Time { return testNow }
	}
	if options.Status == nil {
		options.Status = MockStatusProvider{Now: func() time.Time { return testNow }}
	}
	if options.Checks == nil {
		options.Checks = MockChecks{}
	}
	if options.Applier == nil {
		options.Applier = &fakeApplier{}
	}
	handler, err := NewHandler(options)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := server.Client()
	client.Jar = jar
	return server, client
}

func getPage(t *testing.T, client *http.Client, target string) (int, string) {
	t.Helper()
	response, err := client.Get(target)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, string(body)
}

func postPage(t *testing.T, client *http.Client, target string, values url.Values) (int, string) {
	t.Helper()
	response, err := client.PostForm(target, values)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, string(body)
}

func assertContains(t *testing.T, body string, values ...string) {
	t.Helper()
	for _, value := range values {
		if !strings.Contains(body, value) {
			t.Errorf("page does not contain %q", value)
		}
	}
}

func completeToReview(t *testing.T, client *http.Client, base string) string {
	t.Helper()
	statusCode, body := getPage(t, client, base+"/ui/wizard")
	if statusCode != http.StatusOK {
		t.Fatalf("welcome status: %d", statusCode)
	}
	assertContains(t, body, "Welcome to Bittern", "Check the network")
	if _, body = postPage(t, client, base+"/ui/wizard/network", url.Values{}); !strings.Contains(body, "Network check") {
		t.Fatal("network step did not render after welcome")
	}
	if _, body = postPage(t, client, base+"/ui/wizard/storage", url.Values{}); !strings.Contains(body, "Storage check") {
		t.Fatal("storage step did not render after network")
	}
	statusCode, body = postPage(t, client, base+"/ui/wizard/camera", url.Values{
		"name":            {"Front door"},
		"address":         {"10.77.0.20"},
		"rtsp_port":       {"554"},
		"rtsp_path":       {"/stream1"},
		"credentials_ref": {"cameras.front_door"},
	})
	if statusCode != http.StatusOK {
		t.Fatalf("review status: %d\n%s", statusCode, body)
	}
	return body
}

func TestWizardCompletesWithoutJavaScript(t *testing.T) {
	applier := &fakeApplier{}
	server, client := newTestServer(t, Options{Applier: applier})

	review := completeToReview(t, client, server.URL)
	assertContains(t, review,
		"Review configuration",
		"Nothing has been written yet",
		"Front door",
		"10.77.0.20",
		"554",
		"/stream1",
		"cameras.front_door",
		"camera_1",
		"/etc/bittern/appliance.yaml",
	)
	if strings.Contains(review, `type="password"`) {
		t.Fatal("review page contains a password input")
	}

	statusCode, done := postPage(t, client, server.URL+"/ui/wizard/apply", url.Values{})
	if statusCode != http.StatusOK {
		t.Fatalf("done status: %d\n%s", statusCode, done)
	}
	assertContains(t, done, "Setup complete", "Open status")
	if len(applier.calls) != 1 {
		t.Fatalf("apply calls: %d", len(applier.calls))
	}
	request := applier.calls[0]
	if len(request.Cameras) != 1 {
		t.Fatalf("cameras in apply request: %d", len(request.Cameras))
	}
	camera := request.Cameras[0]
	if camera.Name != "Front door" || camera.Address != "10.77.0.20" ||
		camera.RTSPPortValue() != 554 || camera.RTSPPathValue() != "/stream1" {
		t.Fatalf("unexpected camera in apply request: %+v", camera)
	}
	if camera.CredentialsRef == nil || *camera.CredentialsRef != "cameras.front_door" {
		t.Fatalf("unexpected credential reference: %+v", camera.CredentialsRef)
	}
	if request.ConfigPath != "/etc/bittern/appliance.yaml" {
		t.Fatalf("unexpected config path: %s", request.ConfigPath)
	}
}

func TestStubApplyExplainsWhatToDoNext(t *testing.T) {
	server, client := newTestServer(t, Options{Applier: StubApplier{}})
	completeToReview(t, client, server.URL)

	statusCode, body := postPage(t, client, server.URL+"/ui/wizard/apply", url.Values{})
	if statusCode != http.StatusOK {
		t.Fatalf("apply status: %d", statusCode)
	}
	assertContains(t, body,
		"apply is not implemented",
		"Nothing on the appliance has changed",
		"BIT-011",
		"The configuration was not applied",
	)
	if strings.Contains(body, "goroutine") || strings.Contains(body, "panic:") {
		t.Fatal("apply error page leaks a stack trace")
	}
}

func TestCameraValidationKeepsValuesAndExplainsFix(t *testing.T) {
	server, client := newTestServer(t, Options{})
	getPage(t, client, server.URL+"/ui/wizard")

	statusCode, body := postPage(t, client, server.URL+"/ui/wizard/camera", url.Values{
		"name":      {""},
		"address":   {"not-an-address"},
		"rtsp_port": {"70000"},
		"rtsp_path": {"stream1"},
	})
	if statusCode != http.StatusUnprocessableEntity {
		t.Fatalf("camera error status: %d", statusCode)
	}
	assertContains(t, body,
		"Check the camera details",
		"Enter a camera name",
		"Enter an IPv4 address",
		"Enter a port from 1 to 65535",
		"Start the RTSP path with a slash",
		`value="not-an-address"`,
		`value="stream1"`,
	)
}

func TestStatusPageCoversEveryDocumentedState(t *testing.T) {
	server, client := newTestServer(t, Options{
		Status:      MockStatusProvider{Now: func() time.Time { return testNow }},
		MockPreview: true,
	})
	states := []status.State{
		status.StateBooting,
		status.StateReady,
		status.StateDegraded,
		status.StateUpdating,
		status.StateFailed,
	}
	for _, state := range states {
		t.Run(string(state), func(t *testing.T) {
			target := fmt.Sprintf("%s/ui/status?state=%s", server.URL, state)
			statusCode, body := getPage(t, client, target)
			if statusCode != http.StatusOK {
				t.Fatalf("status page: %d", statusCode)
			}
			assertContains(t, body,
				overallLabel(state),
				"Overall state",
				"Configuration",
				"Render and validation",
				"Frigate",
				"Storage",
				"Network",
				"Updates",
				"Reset",
				"Hardware",
				"Preview another state",
			)
			if strings.Contains(body, `"schema"`) || strings.Contains(body, `"sections"`) {
				t.Fatal("status page contains raw JSON")
			}
		})
	}
}

func TestStatusPageDoesNotInventUnknownValues(t *testing.T) {
	server, client := newTestServer(t, Options{
		Status:      MockStatusProvider{Now: func() time.Time { return testNow }},
		MockPreview: true,
	})
	_, booting := getPage(t, client, server.URL+"/ui/status?state=booting")
	assertContains(t, booting, "This section has not reported yet", "Unknown")
	if strings.Contains(booting, "192.168.1.50/24") {
		t.Fatal("booting status invented a network address")
	}

	_, ready := getPage(t, client, server.URL+"/ui/status?state=ready")
	assertContains(t, ready, "192.168.1.50/24", "10.77.0.1/24", "Intel N100")
}

func TestStatusFragmentIsASinglePanel(t *testing.T) {
	server, client := newTestServer(t, Options{
		Status:      MockStatusProvider{Now: func() time.Time { return testNow }},
		MockPreview: true,
	})
	statusCode, body := getPage(t, client, server.URL+"/ui/status/fragment?state=degraded")
	if statusCode != http.StatusOK {
		t.Fatalf("fragment status: %d", statusCode)
	}
	assertContains(t, body, "Overall state", "Frigate API is unreachable")
	if strings.Contains(body, "<!DOCTYPE html>") || strings.Contains(body, "<main") {
		t.Fatal("status fragment is a full page")
	}
}

func TestVendoredHTMXIsPinned(t *testing.T) {
	const want = "d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717"
	data, err := assets.UI.ReadFile("ui/static/htmx-2.0.11.min.js")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != want {
		t.Fatalf("HTMX checksum drift: got %s, want %s", got, want)
	}
	license, err := assets.UI.ReadFile("ui/static/htmx-2.0.11.LICENSE")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(license), "Zero-Clause BSD") {
		t.Fatal("HTMX license file does not identify Zero-Clause BSD")
	}
}

func TestNoTemplateReferencesAnExternalURL(t *testing.T) {
	err := fs.WalkDir(assets.UI, "ui/templates", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		data, err := assets.UI.ReadFile(path)
		if err != nil {
			return err
		}
		lower := strings.ToLower(string(data))
		for _, marker := range []string{"http://", "https://", `src="//`, `href="//`} {
			if strings.Contains(lower, marker) {
				t.Errorf("%s references an external URL: %s", path, marker)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	server, client := newTestServer(t, Options{MockPreview: true})
	pages := []string{
		"/ui/wizard",
		"/ui/wizard/network",
		"/ui/wizard/storage",
		"/ui/wizard/camera",
		"/ui/status",
		"/ui/status?state=booting",
		"/ui/status?state=ready",
		"/ui/status?state=degraded",
		"/ui/status?state=updating",
		"/ui/status?state=failed",
		"/ui/missing",
	}
	for _, page := range pages {
		_, body := getPage(t, client, server.URL+page)
		lower := strings.ToLower(body)
		for _, marker := range []string{"http://", "https://", `src="//`, `href="//`} {
			if strings.Contains(lower, marker) {
				t.Errorf("%s references an external URL: %s", page, marker)
			}
		}
	}

	css, err := assets.UI.ReadFile("ui/static/bittern.css")
	if err != nil {
		t.Fatal(err)
	}
	lowerCSS := strings.ToLower(string(css))
	for _, marker := range []string{"http://", "https://", "@import", "url("} {
		if strings.Contains(lowerCSS, marker) {
			t.Errorf("stylesheet references an external resource: %s", marker)
		}
	}
}

func TestStaticAssetsAreServedLocally(t *testing.T) {
	server, client := newTestServer(t, Options{})
	statusCode, script := getPage(t, client, server.URL+"/ui/static/htmx-2.0.11.min.js")
	if statusCode != http.StatusOK {
		t.Fatalf("HTMX status: %d", statusCode)
	}
	if !strings.Contains(script, "var htmx=") {
		t.Fatal("HTMX script was not served")
	}
	statusCode, stylesheet := getPage(t, client, server.URL+"/ui/static/bittern.css")
	if statusCode != http.StatusOK {
		t.Fatalf("stylesheet status: %d", statusCode)
	}
	if !strings.Contains(stylesheet, ":focus-visible") {
		t.Fatal("stylesheet was not served")
	}
}
