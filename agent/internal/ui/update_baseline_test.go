package ui

import (
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bittern.invalid/agent/internal/status"
	"bittern.invalid/agent/internal/update"
)

func writeCheckRecord(t *testing.T, stateRoot string, check update.Check) {
	t.Helper()
	path := update.CheckPath(stateRoot)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	check.SchemaVersion = update.CheckSchemaVersion
	check.Channel = "beta"
	check.CheckedAt = "2026-11-29T12:00:00Z"
	data, err := json.MarshalIndent(check, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

// baselineTooOldDocument is a ready appliance at generation 1 whose last check
// found a release its installer cannot perform.
func baselineTooOldDocument() status.Document {
	checked := "2026-11-29T12:00:00Z"
	version := "0.1.1"
	generation := int64(1)
	return status.Document{
		State: status.StateReady,
		Sections: status.Sections{
			Updates: status.UpdatesSection{
				State:               status.SectionOK,
				CurrentVersion:      &version,
				CurrentGeneration:   &generation,
				RunningGeneration:   &generation,
				CommittedVersion:    &version,
				CommittedGeneration: &generation,
				LastCheck: status.UpdateCheckSection{
					CheckedAt: &checked,
					Result:    update.CheckBaselineTooOld,
					Reason:    "compatibility.updater: the updater version 1 is older than the minimum 2",
				},
			},
		},
	}
}

// TestUpdateCardRefusesWithTheRemedyAndNoRuleText asserts the refusal the owner
// reads: it names the installer, it names the remedy, it offers no install
// action, it never claims the appliance is up to date, and no internal rule text
// reaches the page.
func TestUpdateCardRefusesWithTheRemedyAndNoRuleText(t *testing.T) {
	server, client := newTestServer(t, Options{Status: fixedStatusProvider{document: baselineTooOldDocument()}})
	pageStatus, body := getPage(t, client, server.URL+"/ui/status")
	if pageStatus != 200 {
		t.Fatalf("status page: %d", pageStatus)
	}
	assertContains(t, body,
		"Cannot install",
		html.EscapeString(update.BaselineTooOldHeadline),
		html.EscapeString(update.BaselineTooOldSummary),
		"Check for updates",
	)
	for _, forbidden := range []string{
		"Up to date",
		"Install update",
		"/ui/status/updates/install",
		"compatibility.updater",
		"is older than the minimum",
		"Update check failed",
		"could not read the update list",
	} {
		if strings.Contains(body, forbidden) {
			t.Errorf("the refusal page contains %q", forbidden)
		}
	}
}

// TestInstallRefusesAReleaseTheBaselineCannotPerform asserts the second half of
// the requirement: an owner who acts on a stale card, or posts the install
// action directly, gets the same plain remedy and no queued request.
func TestInstallRefusesAReleaseTheBaselineCannotPerform(t *testing.T) {
	stateRoot := t.TempDir()
	writeCheckRecord(t, stateRoot, update.Check{
		Result:             update.CheckBaselineTooOld,
		Reason:             "compatibility.updater: the updater version 1 is older than the minimum 2",
		UpdaterLevel:       1,
		RequiredUpdaterMin: 2,
	})
	service := &AgentUpdateService{StateRoot: stateRoot}
	service.install()

	progress := service.Progress()
	if !progress.Failed {
		t.Fatalf("progress = %+v, want a refusal", progress)
	}
	if progress.Failure != update.BaselineTooOldHeadline {
		t.Fatalf("failure = %q, want the plain refusal", progress.Failure)
	}
	if progress.FailureAction != update.BaselineTooOldSummary {
		t.Fatalf("action = %q, want the remedy", progress.FailureAction)
	}
	if progress.FailureDetail != "" {
		t.Fatalf("the refusal carried internal detail: %q", progress.FailureDetail)
	}
	if _, err := os.Stat(update.RequestPath(stateRoot)); !os.IsNotExist(err) {
		t.Fatalf("the refusal left an update request behind: %v", err)
	}
}

// TestCurrentBaselineCardOffersTheInstall asserts the other direction: a
// release this build can perform is offered with its install action.
func TestCurrentBaselineCardOffersTheInstall(t *testing.T) {
	checked := "2026-11-29T12:00:00Z"
	version := "0.1.1"
	available := "0.1.2"
	generation := int64(1)
	next := int64(2)
	document := status.Document{
		State: status.StateReady,
		Sections: status.Sections{
			Updates: status.UpdatesSection{
				State:               status.SectionOK,
				CurrentVersion:      &version,
				CurrentGeneration:   &generation,
				RunningGeneration:   &generation,
				CommittedVersion:    &version,
				CommittedGeneration: &generation,
				AvailableVersion:    &available,
				AvailableGeneration: &next,
				LastCheck: status.UpdateCheckSection{
					CheckedAt: &checked,
					Result:    update.CheckUpdateAvailable,
				},
			},
		},
	}
	server, client := newTestServer(t, Options{Status: fixedStatusProvider{document: document}})
	_, body := getPage(t, client, server.URL+"/ui/status")
	assertContains(t, body, "Update available", "Install update", "/ui/status/updates/install")
	if strings.Contains(body, "Cannot install") || strings.Contains(body, "installer is too old") {
		t.Fatal("a performable release was refused")
	}
}

// TestRejectedHelperRefusalShowsTheRemedy covers a rejection that reached the
// helper: the history reason is the internal rule, and the card must still show
// the plain remedy rather than the rule.
func TestRejectedHelperRefusalShowsTheRemedy(t *testing.T) {
	finished := "2026-11-29T12:00:00Z"
	document := status.Document{
		State: status.StateDegraded,
		Sections: status.Sections{
			Updates: status.UpdatesSection{
				State: status.SectionOK,
				LastOperation: &status.UpdateOperationSection{
					Result:     update.ResultRejected,
					FailedStep: update.StepPreflight,
					Reason:     "compatibility.updater: the updater version 1 is older than the minimum 2",
					FinishedAt: &finished,
				},
			},
		},
	}
	server, client := newTestServer(t, Options{Status: fixedStatusProvider{document: document}})
	_, body := getPage(t, client, server.URL+"/ui/status")
	assertContains(t, body, html.EscapeString(update.BaselineTooOldSummary))
	// The rule text may appear in the technical details disclosure, which is
	// where internal detail belongs. The primary message must not be the
	// generic rejection sentence.
	if strings.Contains(body, "Bittern did not accept the offered version") {
		t.Fatal("the primary copy was the generic rejection sentence, not the remedy")
	}
}

// The preview fixture must not drift from the real card: it is what the browser
// check screenshots.
func TestPreviewBaselineTooOldMatchesTheRealCard(t *testing.T) {
	preview := MockStatusDocument("ready|baseline-too-old", time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC))
	if preview.Sections.Updates.LastCheck.Result != update.CheckBaselineTooOld {
		t.Fatalf("preview result = %q", preview.Sections.Updates.LastCheck.Result)
	}
	server, client := newTestServer(t, Options{
		Status:      MockStatusProvider{Now: func() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) }},
		MockPreview: true,
	})
	_, body := getPage(t, client, server.URL+"/ui/status?update=baseline-too-old")
	assertContains(t, body, html.EscapeString(update.BaselineTooOldHeadline), html.EscapeString(update.BaselineTooOldSummary))
}
