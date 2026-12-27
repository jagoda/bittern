package apply

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bittern.invalid/agent/internal/config"
)

func kioskTestConfig(t *testing.T, enabled bool) *config.Config {
	t.Helper()
	cfg := testConfig(t, "10.77.0.1/24")
	value := enabled
	cfg.Kiosk.Enabled = &value
	cfg.Kiosk.IdleTimeout = config.DefaultKioskIdleTimeoutText
	return cfg
}

func TestKioskDisabledStopsServiceAndRendersBootDropIn(t *testing.T) {
	system := newFakeSystem()
	system.kioskUnitPresent = true
	system.kioskDisplay = true
	system.active[kioskUnit] = true
	options := testOptions(t, system)

	result := applySucceeds(t, kioskTestConfig(t, false), options)

	dropIn := liveFile(t, system, options.LiveRoot, kioskDropInDestination)
	if !strings.Contains(dropIn, "ExecCondition=/usr/bin/false") {
		t.Fatalf("kiosk drop-in does not skip the service:\n%s", dropIn)
	}
	if !contains(system.calls, "write:"+filepath.Join(options.LiveRoot, filepath.FromSlash(kioskDropInDestination))) {
		t.Fatalf("kiosk drop-in was not written: %v", system.calls)
	}
	if !contains(system.calls, "stop:"+kioskUnit) {
		t.Fatalf("disabling kiosk did not stop the unit: %v", system.calls)
	}
	if contains(system.calls, "start:"+kioskUnit) || contains(system.calls, "restart:"+kioskUnit) {
		t.Fatalf("disabling kiosk started it: %v", system.calls)
	}
	if contains(system.calls, "disable:"+kioskUnit) {
		t.Fatalf("disabling kiosk changed installer enablement: %v", system.calls)
	}
	if system.active[kioskUnit] {
		t.Fatal("kiosk unit is still active after disabling")
	}
	if result.Status != StatusApplied {
		t.Fatalf("status = %q, want applied", result.Status)
	}
}

func TestKioskEnabledStartsServiceWhenUnitAndDisplayExist(t *testing.T) {
	system := newFakeSystem()
	system.kioskUnitPresent = true
	system.kioskDisplay = true
	options := testOptions(t, system)
	cfg := kioskTestConfig(t, true)

	applySucceeds(t, cfg, options)
	if !contains(system.calls, "start:"+kioskUnit) {
		t.Fatalf("enabled kiosk did not start the unit: %v", system.calls)
	}
	if contains(system.calls, "stop:"+kioskUnit) {
		t.Fatalf("enabled kiosk stopped the unit: %v", system.calls)
	}
	if _, err := os.Stat(filepath.Join(options.LiveRoot, filepath.FromSlash(kioskDropInDestination))); !os.IsNotExist(err) {
		t.Fatalf("enabled kiosk rendered a disabled drop-in: %v", err)
	}
	if !system.active[kioskUnit] {
		t.Fatal("kiosk unit is not active after enabling")
	}

	// A converged enabled apply keeps an already active kiosk alone.
	system.calls = nil
	applySucceeds(t, cfg, options)
	if contains(system.calls, "start:"+kioskUnit) || contains(system.calls, "restart:"+kioskUnit) ||
		contains(system.calls, "stop:"+kioskUnit) {
		t.Fatalf("converged enabled kiosk acted on the running unit: %v", system.calls)
	}
}

func TestKioskReenableRemovesDropInAndStartsService(t *testing.T) {
	system := newFakeSystem()
	system.kioskUnitPresent = true
	system.kioskDisplay = true
	system.active[kioskUnit] = true
	options := testOptions(t, system)

	applySucceeds(t, kioskTestConfig(t, false), options)
	system.calls = nil
	applySucceeds(t, kioskTestConfig(t, true), options)

	if _, err := os.Stat(filepath.Join(options.LiveRoot, filepath.FromSlash(kioskDropInDestination))); !os.IsNotExist(err) {
		t.Fatalf("re-enabled kiosk left the disabled drop-in: %v", err)
	}
	if !contains(system.calls, "remove:"+filepath.Join(options.LiveRoot, filepath.FromSlash(kioskDropInDestination))) {
		t.Fatalf("re-enabled kiosk did not remove the drop-in: %v", system.calls)
	}
	if !contains(system.calls, "daemon-reload") {
		t.Fatalf("re-enabled kiosk did not reload systemd: %v", system.calls)
	}
	if !contains(system.calls, "start:"+kioskUnit) {
		t.Fatalf("re-enabled kiosk did not start the unit: %v", system.calls)
	}
	if !system.active[kioskUnit] {
		t.Fatal("kiosk unit is not active after re-enabling")
	}
}

func TestKioskAbsentUnitAndNoDisplayAreSafe(t *testing.T) {
	t.Run("disabled without kiosk unit", func(t *testing.T) {
		system := newFakeSystem()
		system.kioskUnitPresent = false
		options := testOptions(t, system)
		result := applySucceeds(t, kioskTestConfig(t, false), options)
		if result.Status != StatusApplied {
			t.Fatalf("status = %q, want applied", result.Status)
		}
		if contains(system.calls, "stop:"+kioskUnit) || contains(system.calls, "start:"+kioskUnit) {
			t.Fatalf("absent kiosk unit was acted on: %v", system.calls)
		}
		if _, ok := system.files[filepath.Join(options.LiveRoot, filepath.FromSlash(kioskDropInDestination))]; !ok {
			t.Fatal("disabled configuration did not write the drop-in for an absent unit")
		}
	})

	t.Run("enabled without kiosk unit", func(t *testing.T) {
		system := newFakeSystem()
		system.kioskUnitPresent = false
		system.kioskDisplay = true
		options := testOptions(t, system)
		result := applySucceeds(t, kioskTestConfig(t, true), options)
		if result.Status != StatusApplied {
			t.Fatalf("status = %q, want applied", result.Status)
		}
		if contains(system.calls, "start:"+kioskUnit) || contains(system.calls, "stop:"+kioskUnit) {
			t.Fatalf("absent kiosk unit was acted on: %v", system.calls)
		}
	})

	t.Run("enabled without DRM display", func(t *testing.T) {
		system := newFakeSystem()
		system.kioskUnitPresent = true
		system.kioskDisplay = false
		options := testOptions(t, system)
		result := applySucceeds(t, kioskTestConfig(t, true), options)
		if result.Status != StatusApplied {
			t.Fatalf("status = %q, want applied", result.Status)
		}
		if contains(system.calls, "start:"+kioskUnit) || contains(system.calls, "restart:"+kioskUnit) {
			t.Fatalf("kiosk started without a DRM display: %v", system.calls)
		}
	})
}

func TestKioskRollbackRestoresDisabledDropInAndStopsService(t *testing.T) {
	system := newFakeSystem()
	system.kioskUnitPresent = true
	system.kioskDisplay = true
	system.active[kioskUnit] = true
	options := testOptions(t, system)

	applySucceeds(t, kioskTestConfig(t, false), options)

	system.calls = nil
	system.failNextProbe = 1
	result, err := Apply(kioskTestConfig(t, true), options)
	if err == nil {
		t.Fatal("a failed health probe was reported as success")
	}
	if result.Status != StatusRolledBack {
		t.Fatalf("status = %q, want rolled back", result.Status)
	}
	if !contains(system.calls, "stop:"+kioskUnit) {
		t.Fatalf("rollback did not stop the kiosk it started: %v", system.calls)
	}
	if _, ok := system.files[filepath.Join(options.LiveRoot, filepath.FromSlash(kioskDropInDestination))]; !ok {
		t.Fatal("rollback did not restore the disabled drop-in")
	}
	if system.active[kioskUnit] {
		t.Fatal("rollback left the kiosk active while disabled")
	}
}

func TestExecSystemKioskHostDetectsUnitAndDisplay(t *testing.T) {
	root := t.TempDir()
	unitPath := filepath.Join(root, "etc/systemd/system/bittern-kiosk.service")
	if err := os.MkdirAll(filepath.Dir(unitPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(unitPath, []byte("[Unit]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	drmDir := filepath.Join(root, "dri")
	if err := os.MkdirAll(drmDir, 0o755); err != nil {
		t.Fatal(err)
	}
	system := &ExecSystem{DRMGlob: filepath.Join(drmDir, "card*")}
	if !system.KioskUnitPresent(root) {
		t.Fatal("installed kiosk unit was reported absent")
	}
	if system.KioskDisplayPresent() {
		t.Fatal("DRM display was reported present with no card node")
	}
	if err := os.WriteFile(filepath.Join(drmDir, "card0"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if !system.KioskDisplayPresent() {
		t.Fatal("DRM card node was not detected")
	}
	if system.KioskUnitPresent(t.TempDir()) {
		t.Fatal("missing kiosk unit was reported present")
	}
	if (&ExecSystem{Offline: true, KioskUnitPath: unitPath}).KioskUnitPresent(root) ||
		(&ExecSystem{Offline: true}).KioskDisplayPresent() {
		t.Fatal("offline system reported kiosk runtime available")
	}
}
