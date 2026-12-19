package update

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bittern.invalid/agent/internal/release"
)

// publishBaselineRelease adds one signed release to the fake channel. The
// mutate hook sets the compatibility the release declares.
func publishBaselineRelease(t *testing.T, env *testEnv, channel *fakeChannel, generation int64, mutate func(*release.Manifest)) {
	t.Helper()
	dir := env.newSourceDir(t)
	env.writeBundle(t, dir, bundleSpec{
		generation: generation,
		files:      defaultFiles(),
		mutate: func(manifest *release.Manifest) {
			manifest.Channel = release.ChannelBeta
			if mutate != nil {
				mutate(manifest)
			}
		},
	})
	channel.add(fmt.Sprintf("app-beta-%06d", generation), dir, false)
}

// olderEraOptions models a baseline built before the tolerant helper read. It
// is the state a preparation kit from an older era leaves on an appliance.
func olderEraOptions(t *testing.T, env *testEnv, channel *fakeChannel) CheckOptions {
	t.Helper()
	// The field shape is a live configuration at schema 3, before the schema 4
	// owner blocks and schema 5 kiosk policy existed. The fixture is a real
	// version 3 document.
	fixture, err := os.ReadFile(filepath.Join("..", "..", "..", "schema", "migrations", "v2_to_v3", "expected", "no-cameras.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	document := strings.Replace(string(fixture), "channel: stable", "channel: beta", 1)
	if err := os.WriteFile(env.configPath, []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	options := channelCheckOptions(t, env, channel)
	options.UpdaterLevel = release.UpdaterVersion1
	options.Now = func() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) }
	return options
}

func TestCheckRefusesAReleaseThatNeedsANewerBaseline(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*release.Manifest)
	}{
		{
			name: "a declared floor above the baseline",
			mutate: func(m *release.Manifest) {
				m.Compatibility.UpdaterMin = release.UpdaterVersion2
			},
		},
		{
			name: "a live configuration newer than the helper reads",
			// The field shape: a signed manifest that understates its floor,
			// installed by a kit whose helper only knows schema 2, on an
			// appliance whose configuration is already at schema 3.
			mutate: func(m *release.Manifest) {
				m.Compatibility.UpdaterMin = release.UpdaterVersion1
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			env := newTestEnv(t)
			channel := newFakeChannel(t)
			publishBaselineRelease(t, env, channel, 2, test.mutate)

			result, err := CheckChannel(olderEraOptions(t, env, channel))
			if err == nil {
				t.Fatal("the check accepted a release the baseline cannot perform")
			}
			if result.Result != CheckBaselineTooOld {
				t.Fatalf("result = %q, want %q and not a check failure", result.Result, CheckBaselineTooOld)
			}
			if result.Available != nil {
				t.Fatalf("the refused release is offered as installable: %+v", result.Available)
			}
			if result.RequiredUpdaterMin != release.UpdaterVersion2 {
				t.Fatalf("required_updater_min = %d, want the level that would perform it (%d)", result.RequiredUpdaterMin, release.UpdaterVersion2)
			}
			if result.UpdaterLevel != release.UpdaterVersion1 {
				t.Fatalf("updater_level = %d, want the reporting baseline level %d", result.UpdaterLevel, release.UpdaterVersion1)
			}
			// The record keeps the internal rule for support. It must never be
			// the sentence an owner reads.
			if !strings.Contains(result.Reason, "compatibility.updater") {
				t.Fatalf("the check record does not preserve the rule: %q", result.Reason)
			}
			assertOwnerCopy(t, BaselineTooOldHeadline, BaselineTooOldSummary)
		})
	}
}

// TestAReleaseTheBaselineCanPerformIsInstalled is the other half of the refusal:
// a release whose declared floor this build meets, on an appliance at a schema
// this build reads, must install. A refusal that also blocks a workable release
// is not a fix.
func TestAReleaseTheBaselineCanPerformIsInstalled(t *testing.T) {
	env := newTestEnv(t)
	dir := env.newSourceDir(t)
	env.writeBundle(t, dir, bundleSpec{
		generation: 1,
		files:      defaultFiles(),
		mutate: func(manifest *release.Manifest) {
			manifest.Compatibility.UpdaterMin = UpdaterVersion
		},
	})
	result := env.mustInstall(t, dir)
	if result.Status != ResultCommitted {
		t.Fatalf("install status = %q, want committed", result.Status)
	}
	state, present, err := Committed(env.stateRoot)
	if err != nil || !present {
		t.Fatalf("read the committed state: present=%t err=%v", present, err)
	}
	if state.CommittedGeneration != 1 {
		t.Fatalf("committed generation = %d, want 1", state.CommittedGeneration)
	}
}

func TestACurrentBaselineSeesNoRefusal(t *testing.T) {
	env := newTestEnv(t)
	channel := newFakeChannel(t)
	publishBaselineRelease(t, env, channel, 2, func(m *release.Manifest) {
		// The floor a schema 6 bundle derives. This build implements it.
		m.Compatibility.UpdaterMin = release.UpdaterVersion2
		m.Compatibility.SchemaMax = 6
	})

	if err := writeTestConfig(env.configPath, release.ChannelBeta, false); err != nil {
		t.Fatal(err)
	}
	options := channelCheckOptions(t, env, channel)
	result, err := CheckChannel(options)
	if err != nil {
		t.Fatalf("the current baseline refused a release it implements: %v", err)
	}
	if result.Result != CheckUpdateAvailable || result.Available == nil {
		t.Fatalf("result = %q, available = %+v, want an offered update", result.Result, result.Available)
	}
	if result.UpdaterLevel != UpdaterVersion {
		t.Fatalf("updater_level = %d, want %d", result.UpdaterLevel, UpdaterVersion)
	}
	if result.RequiredUpdaterMin != release.UpdaterVersion2 {
		t.Fatalf("required_updater_min = %d, want %d", result.RequiredUpdaterMin, release.UpdaterVersion2)
	}
}

// TestAnOlderEraKitIsNeverLeftWithAnUpdateItCannotInstallAndCannotExplain is
// the class test. A preparation kit from an older era must never be left with
// an update it cannot install and cannot explain: the check must not report up
// to date, must not report a generic failure, must not offer the install
// action, and must say in plain words what to do. The cached answer inside the
// minimum interval must keep the same refusal instead of decaying into a check
// failure.
func TestAnOlderEraKitIsNeverLeftWithAnUpdateItCannotInstallAndCannotExplain(t *testing.T) {
	env := newTestEnv(t)
	channel := newFakeChannel(t)
	// The release is the shape that stranded the field device: a files-only
	// manifest that can read and leave schema 6, installed by a kit whose
	// helper only knows schema 2.
	publishBaselineRelease(t, env, channel, 2, func(m *release.Manifest) {
		m.ManifestVersion = release.ManifestVersionV1
		m.Subsystems = nil
		m.Compatibility.UpdaterMin = release.UpdaterVersion1
		m.Compatibility.SchemaMax = 6
	})

	options := olderEraOptions(t, env, channel)
	first, err := CheckChannel(options)
	if err == nil {
		t.Fatal("the older era baseline accepted an update it cannot perform")
	}

	// 1. It is neither up to date nor a check failure.
	if first.Result == CheckUpToDate {
		t.Fatal("the card would say up to date when the truth is cannot install")
	}
	if first.Result == CheckFailed {
		t.Fatalf("the card would say the update list was unreadable: %q", first.Reason)
	}
	if first.Result != CheckBaselineTooOld {
		t.Fatalf("result = %q, want %q", first.Result, CheckBaselineTooOld)
	}

	// 2. There is no install action, because no candidate is offered.
	if first.Available != nil {
		t.Fatalf("a candidate the baseline cannot install is offered: %+v", first.Available)
	}

	// 3. The explanation is plain, names the installer, and names the remedy,
	//    with no internal rule text.
	assertOwnerCopy(t, BaselineTooOldHeadline, BaselineTooOldSummary)
	if !strings.Contains(BaselineTooOldHeadline, "installer") {
		t.Fatalf("the owner copy does not name the installer: %q", BaselineTooOldHeadline)
	}
	if !strings.Contains(BaselineTooOldSummary, "preparation kit") {
		t.Fatalf("the owner copy does not name the remedy: %q", BaselineTooOldSummary)
	}

	// 4. A second check inside the minimum interval keeps the refusal. It must
	//    not turn into "could not check" and must not be replaced by up to date.
	second, err := CheckChannel(options)
	if err != nil {
		t.Fatalf("the cached refusal became a check error: %v", err)
	}
	if !second.Cached {
		t.Fatal("the second check did not use the stored record")
	}
	if second.Result != CheckBaselineTooOld || second.RequiredUpdaterMin != release.UpdaterVersion2 {
		t.Fatalf("cached result = %q (required %d), want the refusal %q (required %d)",
			second.Result, second.RequiredUpdaterMin, CheckBaselineTooOld, release.UpdaterVersion2)
	}

	// 5. The record on disk carries the same explanation, so a restart does not
	//    lose it and support can read what refused the release.
	stored, present, readErr := ReadCheck(env.stateRoot)
	if readErr != nil || !present {
		t.Fatalf("read the check record: present=%t err=%v", present, readErr)
	}
	if stored.Result != CheckBaselineTooOld {
		t.Fatalf("stored result = %q, want %q", stored.Result, CheckBaselineTooOld)
	}
	if stored.UpdaterLevel != release.UpdaterVersion1 || stored.RequiredUpdaterMin != release.UpdaterVersion2 {
		t.Fatalf("stored levels = %d/%d, want the refusing baseline and the required floor",
			stored.UpdaterLevel, stored.RequiredUpdaterMin)
	}
}

// assertOwnerCopy is the guard on the one refusal sentence set. A rule name, a
// version number, or a path in the copy fails here rather than in a screenshot
// review.
func assertOwnerCopy(t *testing.T, headline, summary string) {
	t.Helper()
	for _, text := range []string{headline, summary} {
		if strings.TrimSpace(text) == "" {
			t.Fatal("the refusal copy is empty")
		}
		for _, forbidden := range []string{"compatibility.", "updater", "schema", "rule", "/etc/", "/var/"} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("the owner copy contains %q: %q", forbidden, text)
			}
		}
		if strings.Contains(text, "  ") {
			t.Fatalf("the owner copy has a doubled space: %q", text)
		}
	}
	if !strings.HasSuffix(summary, ".") {
		t.Fatalf("the remedy is not a complete sentence: %q", summary)
	}
}
