package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"bittern.invalid/agent/internal/apply"
	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/timezone"
)

const configurationFixture = `schema_version: 5

identity:
  hostname: bittern
  timezone: Europe/Berlin

network:
  lan0:
    mode: dhcp
    subnet: 192.168.1.0/24
    gateway: 192.168.1.1
  cam0:
    mode: static
    address: 10.77.0.1/24
    dhcp:
      pool_start: 10.77.0.50
      pool_end: 10.77.0.199
      reservation_start: 10.77.0.10
      reservation_end: 10.77.0.49
      gateway: 10.77.0.1
      ntp_server: 10.77.0.1

cameras:
  - id: front_door
    name: Front door
    address: 10.77.0.20
    rtsp_port: 554
    rtsp_path: /stream1
  - id: driveway
    name: Driveway
    address: 10.77.0.21
    rtsp_port: 554
    rtsp_path: /stream2

recording:
  mode: events
  pre_capture_seconds: 7
  post_capture_seconds: 9

camera_management:
  automatic: false

detection:
  enabled: true
  objects:
    - car
    - dog

kiosk:
  idle_timeout: 30m

storage:
  recording:
    mount_point: /var/lib/bittern/media
    drives: []
    retention_days: 21
    free_space_reserve_gb: 50

updates:
  channel: stable

privacy:
  tailscale:
    enabled: false
    camera_subnet_route: false
`

func writeConfigurationFixture(t *testing.T) (string, string) {
	t.Helper()
	configPath := filepath.Join(t.TempDir(), "appliance.yaml")
	if err := os.WriteFile(configPath, []byte(configurationFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	return configPath, filepath.Join(t.TempDir(), "secrets.yaml")
}

func writeConfigurationGeneration(t *testing.T, root string, generation int, createdAt time.Time) {
	t.Helper()
	directory := filepath.Join(root, "generations", strconv.Itoa(generation))
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := apply.Manifest{
		SchemaVersion:   apply.SchemaVersion,
		Generation:      generation,
		ApplianceSchema: config.SchemaVersion,
		CreatedAt:       createdAt.UTC().Format(time.RFC3339),
		Status:          apply.StatusApplied,
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "manifest.json"), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "current"), []byte(strconv.Itoa(generation)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func baseConfigurationValues() url.Values {
	return url.Values{
		"timezone":             {"Europe/Berlin"},
		"recording_mode":       {"events"},
		"pre_capture_seconds":  {"7"},
		"post_capture_seconds": {"9"},
		"retention_days":       {"21"},
		"detection_enabled":    {"on"},
		"detection_objects":    {"car", "dog"},
		"kiosk_enabled":        {"on"},
		"kiosk_idle_timeout":   {"30m"},
	}
}

func TestConfigurationPageRendersEveryStoredValue(t *testing.T) {
	configPath, secretsPath := writeConfigurationFixture(t)
	stateRoot := t.TempDir()
	writeConfigurationGeneration(t, stateRoot, 7, testNow)
	server, client := newTestServer(t, Options{
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		StateRoot:   stateRoot,
	})
	statusCode, body := getPage(t, client, server.URL+"/ui/configuration")
	if statusCode != http.StatusOK {
		t.Fatalf("configuration status = %d\n%s", statusCode, body)
	}
	assertContains(t, body,
		`<select id="timezone" name="timezone"`,
		`<option value="Europe/Berlin" selected="selected">Europe/Berlin</option>`,
		`<option value="UTC">UTC</option>`,
		`value="events" checked="checked"`,
		`value="7"`,
		`value="9"`,
		`value="21"`,
		`id="kiosk_enabled" name="kiosk_enabled" type="checkbox" value="on" checked="checked"`,
		`id="kiosk-enabled-hint">Enabling runs the Chromium kiosk on an attached display and uses local CPU and GPU.`,
		`Disabling stops local kiosk playback and leaves web-only operation; the web UI, recording, updates, and the console remain available.`,
		`id="kiosk_idle_timeout" name="kiosk_idle_timeout" type="text" value="30m"`,
		`id="automatic" name="automatic" type="checkbox" value="on"`,
		`id="detection_enabled" name="detection_enabled" type="checkbox" value="on" checked="checked"`,
		`aria-describedby="detection-hint"`,
		`id="detection-hint">Bittern produces events and alerts while detection is on. Turning it off stops them, but recording continues.</p>`,
		`id="object-car" name="detection_objects" type="checkbox" value="car" checked="checked"`,
		`id="object-dog" name="detection_objects" type="checkbox" value="dog" checked="checked"`,
		`data-configuration-generation="7"`,
		"Generation 7",
		`<time datetime="2026-11-14T12:00:00Z" data-local-time="true">14 Nov 2026, 12:00 UTC</time>`,
		"Shortening retention, or switching to events, removes existing recorded footage",
		"Pruning runs periodically, and removed recordings cannot be recovered.",
		"When automatic camera management is off, a camera that relied on its reserved address",
		"Keep camera addresses outside the range Bittern hands out.",
		"Admin idle timeout",
		"Apply configuration",
		"Cancel",
	)
	if strings.Contains(body, `id="automatic" name="automatic" type="checkbox" value="on" checked`) {
		t.Fatal("automatic camera management is rendered checked but stored as off")
	}
	if got := strings.Count(body, "Turning it off stops them"); got != 1 {
		t.Fatalf("the detection hint renders %d times, want exactly one", got)
	}
	if got := strings.Count(body, "recording continues"); got != 1 {
		t.Fatalf("the page says recording continues %d times, want exactly one", got)
	}
	if strings.Contains(body, "Turning detection off stops events and alerts") {
		t.Fatal("the old duplicate detection sentence is still rendered")
	}
	if strings.Contains(body, `id="detection-warning"`) {
		t.Fatal("the detection note is still a separate paragraph")
	}
	if strings.Contains(body, `<datalist`) || strings.Contains(body, `list="configuration-timezones"`) {
		t.Fatal("the time zone field still renders a datalist")
	}
}

func TestConfigurationTimeZonesAreTheSortedFullList(t *testing.T) {
	if len(configurationTimezones) < 400 {
		t.Fatalf("time zone list has %d entries, want the full IANA list", len(configurationTimezones))
	}
	seen := make(map[string]bool, len(configurationTimezones))
	for index, zone := range configurationTimezones {
		if zone == "" || strings.HasPrefix(zone, "#") {
			t.Fatalf("time zone list entry %d is not a zone: %q", index, zone)
		}
		if seen[zone] {
			t.Fatalf("time zone %q appears twice", zone)
		}
		seen[zone] = true
		if index > 0 && configurationTimezones[index-1] >= zone {
			t.Fatalf("time zone list is not sorted at %q and %q", configurationTimezones[index-1], zone)
		}
		if err := timezone.Validate(zone); err != nil {
			t.Fatalf("time zone %q does not pass the existing validation: %v", zone, err)
		}
	}
	for _, zone := range []string{"UTC", "Europe/Berlin", "America/New_York", "Asia/Kolkata", "Australia/Sydney"} {
		if !seen[zone] {
			t.Fatalf("time zone list is missing %q", zone)
		}
	}
}

func TestConfigurationZoneChoicesKeepAndMarkAnUnknownStoredValue(t *testing.T) {
	choices := configurationZoneChoices("Europe/Berlin")
	selected := 0
	for _, choice := range choices {
		if choice.Selected {
			selected++
			if choice.Value != "Europe/Berlin" || choice.Label != "Europe/Berlin" {
				t.Fatalf("selected zone = %+v, want Europe/Berlin", choice)
			}
		}
	}
	if selected != 1 {
		t.Fatalf("selected zones = %d, want exactly one", selected)
	}

	choices = configurationZoneChoices("Mars/Olympus_Mons")
	selected = 0
	marked := false
	for _, choice := range choices {
		if choice.Selected {
			selected++
			if choice.Value != "Mars/Olympus_Mons" {
				t.Fatalf("selected zone = %q, want the stored value", choice.Value)
			}
			marked = choice.Label == "Mars/Olympus_Mons (not in the list)"
		}
	}
	if selected != 1 || !marked {
		t.Fatalf("unknown stored zone selected %d times, marked %v", selected, marked)
	}

	choices = configurationZoneChoices("")
	selected = 0
	for _, choice := range choices {
		if choice.Selected {
			selected++
			if choice.Value != "UTC" {
				t.Fatalf("blank stored zone selected %q, want UTC", choice.Value)
			}
		}
	}
	if selected != 1 {
		t.Fatalf("blank stored zone selected %d choices, want UTC only", selected)
	}
}

func TestConfigurationWarningsRenderWithDefaultValues(t *testing.T) {
	configPath := writeApplierFixture(t)
	secretsPath := filepath.Join(t.TempDir(), "secrets.yaml")
	server, client := newTestServer(t, Options{
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
	})
	statusCode, body := getPage(t, client, server.URL+"/ui/configuration")
	if statusCode != http.StatusOK {
		t.Fatalf("configuration status = %d\n%s", statusCode, body)
	}
	assertContains(t, body,
		`value="14"`,
		`id="kiosk_enabled" name="kiosk_enabled" type="checkbox" value="on" checked="checked"`,
		`id="kiosk_idle_timeout" name="kiosk_idle_timeout" type="text" value="15m"`,
		"Shortening retention, or switching to events, removes existing recorded footage",
		"Pruning runs periodically, and removed recordings cannot be recovered.",
		"When automatic camera management is off, a camera that relied on its reserved address",
		"Keep camera addresses outside the range Bittern hands out.",
	)
}

func TestConfigurationApplyChangesTheCuratedFieldsAndPreservesTheRest(t *testing.T) {
	configPath, secretsPath := writeConfigurationFixture(t)
	stateRoot := t.TempDir()
	writeConfigurationGeneration(t, stateRoot, 2, testNow.Add(-time.Hour))
	var applied *config.Config
	applier := AgentApplier{applyFn: func(cfg *config.Config, _ apply.Options) (apply.Result, error) {
		applied = cfg
		writeConfigurationGeneration(t, stateRoot, 3, testNow)
		return apply.Result{Status: apply.StatusApplied, Generation: 3, PreviousGeneration: 2}, nil
	}}
	server, client := newTestServer(t, Options{
		Applier:     applier,
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		StateRoot:   stateRoot,
	})
	values := url.Values{
		"timezone":             {"America/New_York"},
		"recording_mode":       {"continuous"},
		"pre_capture_seconds":  {"3"},
		"post_capture_seconds": {"4"},
		"retention_days":       {"30"},
		"automatic":            {"on"},
		"detection_enabled":    {"on"},
		"detection_objects":    {"person", "car"},
		"kiosk_enabled":        {"on"},
		"kiosk_idle_timeout":   {"1h30m"},
	}
	statusCode, body := postPage(t, client, server.URL+"/ui/configuration", values)
	if statusCode != http.StatusOK {
		t.Fatalf("configuration apply status = %d\n%s", statusCode, body)
	}
	assertContains(t, body,
		"Configuration applied.",
		`data-configuration-generation="3"`,
		"Generation 3",
		`value="America/New_York"`,
		`value="continuous" checked="checked"`,
		`value="3"`,
		`value="4"`,
		`value="30"`,
		`id="kiosk_enabled" name="kiosk_enabled" type="checkbox" value="on" checked="checked"`,
		`id="kiosk_idle_timeout" name="kiosk_idle_timeout" type="text" value="1h30m"`,
		`id="automatic" name="automatic" type="checkbox" value="on" checked="checked"`,
		`id="object-car" name="detection_objects" type="checkbox" value="car" checked="checked"`,
		`id="object-person" name="detection_objects" type="checkbox" value="person" checked="checked"`,
	)
	if strings.Contains(body, "The configuration was not applied") {
		t.Fatal("a successful apply rendered the failure alert")
	}
	if applied == nil {
		t.Fatal("the transaction did not receive the configuration")
	}
	if applied.Identity.Timezone != "America/New_York" {
		t.Fatalf("applied timezone = %q", applied.Identity.Timezone)
	}
	if applied.Recording.Mode != "continuous" || applied.Recording.PreCaptureSeconds != 3 || applied.Recording.PostCaptureSeconds != 4 {
		t.Fatalf("applied recording policy = %+v", applied.Recording)
	}
	if applied.Storage.Recording.RetentionDays != 30 {
		t.Fatalf("applied retention = %d", applied.Storage.Recording.RetentionDays)
	}
	if applied.Kiosk.IdleTimeout != "1h30m" || !applied.Kiosk.EnabledValue() {
		t.Fatalf("applied kiosk = %+v, want enabled with idle timeout 1h30m", applied.Kiosk)
	}
	if !applied.CameraManagement.Automatic {
		t.Fatal("applied automatic camera management is off")
	}
	if !applied.Detection.Enabled || strings.Join(applied.Detection.Objects, ",") != "person,car" {
		t.Fatalf("applied detection = %+v", applied.Detection)
	}
	if len(applied.Cameras) != 2 {
		t.Fatalf("applied cameras = %+v, want the stored inventory", applied.Cameras)
	}
	if applied.Identity.Hostname != "bittern" || applied.Network.CAM0.Address != "10.77.0.1/24" {
		t.Fatalf("a setting outside the plane changed: identity=%+v cam0=%+v", applied.Identity, applied.Network.CAM0)
	}
	if applied.Updates.Channel != "stable" || applied.Privacy.Tailscale.Enabled {
		t.Fatalf("an untouched document section changed: updates=%+v privacy=%+v", applied.Updates, applied.Privacy)
	}

	reloaded, validationErrors := config.Load(configPath)
	if len(validationErrors) != 0 {
		t.Fatalf("written configuration is invalid: %v", validationErrors)
	}
	if reloaded.Identity.Timezone != "America/New_York" ||
		reloaded.Recording.Mode != "continuous" ||
		reloaded.Recording.PreCaptureSeconds != 3 ||
		reloaded.Recording.PostCaptureSeconds != 4 ||
		reloaded.Storage.Recording.RetentionDays != 30 ||
		!reloaded.CameraManagement.Automatic ||
		!reloaded.Detection.Enabled ||
		strings.Join(reloaded.Detection.Objects, ",") != "person,car" ||
		!reloaded.Kiosk.EnabledValue() || reloaded.Kiosk.IdleTimeout != "1h30m" {
		t.Fatalf("written configuration did not keep the applied values: %+v", reloaded)
	}
	if len(reloaded.Cameras) != 2 {
		t.Fatalf("written camera inventory = %+v, want two cameras", reloaded.Cameras)
	}
}

func TestConfigurationDisablesKioskWhenCheckboxIsCleared(t *testing.T) {
	configPath, secretsPath := writeConfigurationFixture(t)
	stateRoot := t.TempDir()
	writeConfigurationGeneration(t, stateRoot, 2, testNow.Add(-time.Hour))
	var applied *config.Config
	applier := AgentApplier{applyFn: func(cfg *config.Config, _ apply.Options) (apply.Result, error) {
		applied = cfg
		writeConfigurationGeneration(t, stateRoot, 3, testNow)
		return apply.Result{Status: apply.StatusApplied, Generation: 3, PreviousGeneration: 2}, nil
	}}
	server, client := newTestServer(t, Options{
		Applier:     applier,
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		StateRoot:   stateRoot,
	})
	values := baseConfigurationValues()
	values.Del("kiosk_enabled")
	values.Set("kiosk_idle_timeout", "45m")
	statusCode, body := postPage(t, client, server.URL+"/ui/configuration", values)
	if statusCode != http.StatusOK {
		t.Fatalf("configuration apply status = %d\n%s", statusCode, body)
	}
	assertContains(t, body,
		"Configuration applied.",
		`id="kiosk_enabled" name="kiosk_enabled" type="checkbox" value="on" aria-describedby="kiosk-enabled-hint"`,
		`id="kiosk_idle_timeout" name="kiosk_idle_timeout" type="text" value="45m"`,
	)
	if strings.Contains(body, `id="kiosk_enabled" name="kiosk_enabled" type="checkbox" value="on" checked="checked"`) {
		t.Fatal("a disabled kiosk rendered the checkbox checked")
	}
	if applied == nil {
		t.Fatal("the transaction did not receive the configuration")
	}
	if applied.Kiosk.EnabledValue() || applied.Kiosk.IdleTimeout != "45m" {
		t.Fatalf("applied kiosk = %+v, want disabled with 45m", applied.Kiosk)
	}
	reloaded, validationErrors := config.Load(configPath)
	if len(validationErrors) != 0 {
		t.Fatalf("written configuration is invalid: %v", validationErrors)
	}
	if reloaded.Kiosk.EnabledValue() || reloaded.Kiosk.IdleTimeout != "45m" {
		t.Fatalf("reloaded kiosk = %+v, want disabled with 45m", reloaded.Kiosk)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "kiosk:\n    enabled: false\n    idle_timeout: 45m") {
		t.Fatalf("written configuration does not persist kiosk disabled:\n%s", data)
	}
}

func TestConfigurationValidationKeepsEveryValueAndWritesNothing(t *testing.T) {
	cases := []struct {
		name      string
		change    func(url.Values)
		wantError string
		wantValue string
		field     string
	}{
		{
			name:      "unknown time zone",
			change:    func(values url.Values) { values.Set("timezone", "Mars/Olympus_Mons") },
			wantError: "Choose a time zone Bittern knows",
			wantValue: `<option value="Mars/Olympus_Mons" selected="selected">Mars/Olympus_Mons (not in the list)</option>`,
			field:     "timezone",
		},
		{
			name:      "unknown recording mode",
			change:    func(values url.Values) { values.Set("recording_mode", "motion") },
			wantError: "Choose Continuous or Events",
			field:     "recording_mode",
		},
		{
			name:      "pre-capture above the range",
			change:    func(values url.Values) { values.Set("pre_capture_seconds", "61") },
			wantError: "Enter a whole number of seconds from 0 to 60",
			wantValue: `value="61"`,
			field:     "pre_capture_seconds",
		},
		{
			name:      "post-capture below the range",
			change:    func(values url.Values) { values.Set("post_capture_seconds", "-1") },
			wantError: "Enter a whole number of seconds from 0 to 60",
			wantValue: `value="-1"`,
			field:     "post_capture_seconds",
		},
		{
			name:      "retention below one day",
			change:    func(values url.Values) { values.Set("retention_days", "0") },
			wantError: "Enter a whole number of days from 1 to 3650",
			wantValue: `value="0"`,
			field:     "retention_days",
		},
		{
			name:      "detection with no object",
			change:    func(values url.Values) { values.Del("detection_objects") },
			wantError: "Choose at least one object while detection is on",
			field:     "detection_objects",
		},
		{
			name:      "kiosk idle timeout above the range",
			change:    func(values url.Values) { values.Set("kiosk_idle_timeout", "13h") },
			wantError: "Enter a duration from 1m to 12h",
			wantValue: `value="13h"`,
			field:     "kiosk_idle_timeout",
		},
		{
			name:      "kiosk idle timeout malformed",
			change:    func(values url.Values) { values.Set("kiosk_idle_timeout", "15") },
			wantError: "Enter a duration from 1m to 12h",
			wantValue: `value="15"`,
			field:     "kiosk_idle_timeout",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			configPath, secretsPath := writeConfigurationFixture(t)
			before, err := os.ReadFile(configPath)
			if err != nil {
				t.Fatal(err)
			}
			applier := &fakeApplier{}
			server, client := newTestServer(t, Options{
				Applier:     applier,
				ConfigPath:  configPath,
				SecretsPath: secretsPath,
			})
			values := baseConfigurationValues()
			testCase.change(values)
			statusCode, body := postPage(t, client, server.URL+"/ui/configuration", values)
			if statusCode != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422\n%s", statusCode, body)
			}
			assertContains(t, body, testCase.wantError, "Check the configuration", `href="#`+testCase.field+`"`)
			if testCase.wantValue != "" {
				assertContains(t, body, testCase.wantValue)
			}
			if len(applier.calls) != 0 {
				t.Fatalf("a rejected configuration reached the applier: %+v", applier.calls)
			}
			after, err := os.ReadFile(configPath)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Fatal("a rejected configuration changed appliance.yaml")
			}
		})
	}
}

type fakeConfigurationApplier struct {
	result apply.Result
	err    error
	calls  []ApplyRequest
}

func (f *fakeConfigurationApplier) Apply(context.Context, ApplyRequest) error {
	return f.err
}

func (f *fakeConfigurationApplier) ApplyWithProgress(_ context.Context, request ApplyRequest, _ func(apply.StepProgress)) (apply.Result, error) {
	f.calls = append(f.calls, request)
	return f.result, f.err
}

func TestConfigurationApplyFailureNamesTheStepAndPreviousGeneration(t *testing.T) {
	configPath, secretsPath := writeConfigurationFixture(t)
	stateRoot := t.TempDir()
	writeConfigurationGeneration(t, stateRoot, 4, testNow.Add(-time.Hour))
	result := apply.Result{
		Status:             apply.StatusRolledBack,
		Generation:         5,
		PreviousGeneration: 4,
		FailingStep:        "commit",
		Failure:            "raw transaction detail",
	}
	applyCalls := 0
	applier := AgentApplier{applyFn: func(cfg *config.Config, _ apply.Options) (apply.Result, error) {
		applyCalls++
		if len(cfg.Cameras) != 2 {
			t.Fatalf("the failed apply reached the transaction with %+v cameras", cfg.Cameras)
		}
		return result, errors.New("raw transaction detail")
	}}
	server, client := newTestServer(t, Options{
		Applier:     applier,
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		StateRoot:   stateRoot,
	})
	values := baseConfigurationValues()
	values.Set("timezone", "America/New_York")
	values.Set("recording_mode", "continuous")
	values.Set("retention_days", "30")
	values.Set("kiosk_idle_timeout", "45m")
	statusCode, body := postPage(t, client, server.URL+"/ui/configuration", values)
	if statusCode != http.StatusOK {
		t.Fatalf("configuration failure status = %d\n%s", statusCode, body)
	}
	// The applier writes appliance.yaml before the transaction, so the form
	// shows the stored, attempted values. The applied card and the alert name
	// the previous generation that is still running.
	assertContains(t, body,
		"The configuration was not applied",
		"The failing step was finishing the configuration.",
		"The previous configuration is still running (generation 4).",
		"This is the configuration the appliance is running now.",
		`data-configuration-generation="4"`,
		`value="America/New_York"`,
		`value="continuous" checked="checked"`,
		`value="30"`,
	)
	if strings.Contains(body, "raw transaction detail") {
		t.Fatal("the raw transaction error reached primary copy")
	}
	if applyCalls != 1 {
		t.Fatalf("transaction calls = %d, want 1", applyCalls)
	}
	stored, validationErrors := config.Load(configPath)
	if len(validationErrors) != 0 {
		t.Fatalf("stored configuration after the failed apply is invalid: %v", validationErrors)
	}
	if stored.Identity.Timezone != "America/New_York" || stored.Recording.Mode != "continuous" || stored.Storage.Recording.RetentionDays != 30 {
		t.Fatalf("stored attempted values = %+v, want the submitted document", stored)
	}
}

func TestConfigurationNavigationStartsAfterSetupCompletes(t *testing.T) {
	if got := navSection("/ui/configuration"); got != "configuration" {
		t.Fatalf("navSection(/ui/configuration) = %q, want configuration", got)
	}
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
		Title:                "Configuration",
		Authenticated:        true,
		ShowConfigurationNav: true,
		NavSection:           "configuration",
	})
	assertContains(t, after, `<a href="/ui/configuration" aria-current="page">Configuration</a>`)
	before := render(pageData{
		Title:         "Setup",
		Authenticated: true,
		ShowSetupNav:  true,
		NavSection:    "setup",
	})
	if strings.Contains(before, `href="/ui/configuration"`) {
		t.Fatal("the header offers Configuration before the first run completes")
	}
}

func TestConfigurationDisabledKioskStaysUncheckedOnValidationError(t *testing.T) {
	configPath, secretsPath := writeConfigurationFixture(t)
	applier := &fakeApplier{}
	server, client := newTestServer(t, Options{
		Applier:     applier,
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
	})
	values := baseConfigurationValues()
	values.Del("kiosk_enabled")
	values.Set("kiosk_idle_timeout", "13h")
	statusCode, body := postPage(t, client, server.URL+"/ui/configuration", values)
	if statusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422\n%s", statusCode, body)
	}
	assertContains(t, body,
		"Enter a duration from 1m to 12h",
		`id="kiosk_enabled" name="kiosk_enabled" type="checkbox" value="on" aria-describedby="kiosk-enabled-hint"`,
		`value="13h"`,
	)
	if strings.Contains(body, `id="kiosk_enabled" name="kiosk_enabled" type="checkbox" value="on" checked="checked"`) {
		t.Fatal("a disabled kiosk re-rendered checked after a validation error")
	}
	if len(applier.calls) != 0 {
		t.Fatalf("a rejected configuration reached the applier: %+v", applier.calls)
	}
}
