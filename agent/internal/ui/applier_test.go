package ui

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"bittern.invalid/agent/internal/apply"
	"bittern.invalid/agent/internal/config"
)

const applierFixture = `schema_version: 1

identity:
  hostname: bittern
  timezone: UTC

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

cameras: []

storage:
  recording:
    device_role: recording
    retention_days: 14
    free_space_reserve_gb: 50

updates:
  channel: stable

privacy:
  tailscale:
    enabled: false
    camera_subnet_route: false
`

func writeApplierFixture(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "appliance.yaml")
	if err := os.WriteFile(path, []byte(applierFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAgentApplierPersistsWizardChangesAndCallsApply(t *testing.T) {
	configPath := writeApplierFixture(t)
	var applied *config.Config
	applier := AgentApplier{applyFn: func(cfg *config.Config, _ apply.Options) (apply.Result, error) {
		applied = cfg
		return apply.Result{Status: apply.StatusApplied, Generation: 4}, nil
	}}

	camera := config.Camera{
		ID:      "front_door",
		Name:    "Front door",
		Address: "10.77.0.20",
	}
	err := applier.Apply(context.Background(), ApplyRequest{
		ConfigPath:  configPath,
		Hostname:    "kitchen",
		LANMode:     "DHCP",
		LANAddress:  "192.168.50.20/24",
		CAM0Address: "10.77.0.1/24",
		StoragePath: "/mnt/recordings",
		Cameras:     []config.Camera{camera},
	})
	if err != nil {
		t.Fatal(err)
	}
	if applied == nil {
		t.Fatal("apply transaction was not called")
	}
	if applied.Identity.Hostname != "kitchen" {
		t.Fatalf("hostname = %q, want kitchen", applied.Identity.Hostname)
	}
	if applied.Network.LAN0.Subnet != "192.168.50.0/24" {
		t.Fatalf("lan0 subnet = %q, want 192.168.50.0/24", applied.Network.LAN0.Subnet)
	}
	if applied.Network.LAN0.Gateway != nil {
		t.Fatalf("gateway outside the new subnet was kept: %v", *applied.Network.LAN0.Gateway)
	}
	if applied.Storage.Recording.MountPointValue() != "/mnt/recordings" ||
		applied.Storage.Recording.DeviceRoleValue() != "" {
		t.Fatalf("recording selector not replaced: %+v", applied.Storage.Recording)
	}
	if len(applied.Cameras) != 1 || applied.Cameras[0].ID != "front_door" {
		t.Fatalf("cameras = %+v", applied.Cameras)
	}

	reloaded, validationErrors := config.Load(configPath)
	if len(validationErrors) != 0 {
		t.Fatalf("written config is invalid: %v", validationErrors)
	}
	if reloaded.Identity.Hostname != "kitchen" || len(reloaded.Cameras) != 1 {
		t.Fatalf("written config was not updated: %+v", reloaded)
	}
}

func TestAgentApplierRejectsInvalidSetupWithoutWritingOrApplying(t *testing.T) {
	configPath := writeApplierFixture(t)
	before, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	called := false
	applier := AgentApplier{applyFn: func(*config.Config, apply.Options) (apply.Result, error) {
		called = true
		return apply.Result{}, nil
	}}

	err = applier.Apply(context.Background(), ApplyRequest{
		ConfigPath:  configPath,
		Hostname:    "bittern",
		LANMode:     "DHCP",
		LANAddress:  "192.168.50.20/24",
		CAM0Address: "10.77.0.1/24",
		StoragePath: "/mnt/recordings",
		Cameras: []config.Camera{{
			ID:      "front_door",
			Name:    "Front door",
			Address: "192.168.50.30",
		}},
	})
	if err == nil {
		t.Fatal("camera on the lan0 subnet was accepted")
	}
	if called {
		t.Fatal("invalid setup reached the apply transaction")
	}
	after, readErr := os.ReadFile(configPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(before) != string(after) {
		t.Fatal("invalid setup changed appliance.yaml")
	}
}
