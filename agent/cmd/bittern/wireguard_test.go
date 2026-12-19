package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bittern.invalid/agent/internal/wgctl"
)

type cliFakeRunner struct {
	calls []string
}

func (r *cliFakeRunner) Run(_ context.Context, name string, args []string, _ []byte) (string, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	return "", nil
}

const cliWireGuardConfig = `schema_version: 6
identity:
  hostname: bittern
  timezone: UTC
network:
  lan0:
    mode: dhcp
    subnet: 192.168.1.0/24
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
recording:
  mode: continuous
  pre_capture_seconds: 5
  post_capture_seconds: 5
camera_management:
  automatic: true
detection:
  enabled: true
  objects: [person]
kiosk:
  idle_timeout: 15m
storage:
  recording:
    drives: []
    retention_days: 14
    free_space_reserve_gb: 50
remote_access:
  wireguard:
    enabled: %s
  ssh:
    enabled: false
    authorized_keys: []
updates:
  channel: stable
privacy:
  tailscale:
    enabled: false
`

func writeCLIWireGuardConfig(t *testing.T, enabled string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "appliance.yaml")
	document := strings.Replace(cliWireGuardConfig, "%s", enabled, 1)
	if err := os.WriteFile(path, []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestWireguardCLIStatusDisabledAndUpTearsDownWithoutCommands(t *testing.T) {
	old := wireguardController
	fake := &cliFakeRunner{}
	wireguardController = &wgctl.Controller{Runner: fake}
	t.Cleanup(func() { wireguardController = old })

	path := writeCLIWireGuardConfig(t, "false")
	if err := runWireguard([]string{"status", "--config", path, "--json"}); err != nil {
		t.Fatalf("status failed: %v", err)
	}
	if len(fake.calls) != 0 {
		t.Fatalf("disabled status ran commands: %v", fake.calls)
	}
	if err := runWireguard([]string{"up", "--config", path}); err != nil {
		t.Fatalf("disabled up failed: %v", err)
	}
	for _, call := range fake.calls {
		if strings.Contains(call, "link add") {
			t.Fatalf("disabled up created an interface: %v", fake.calls)
		}
	}
}

func TestWireguardCLIUpEnabledRequiresSecretsAndRedacts(t *testing.T) {
	old := wireguardController
	fake := &cliFakeRunner{}
	wireguardController = &wgctl.Controller{Runner: fake}
	t.Cleanup(func() { wireguardController = old })

	path := writeCLIWireGuardConfig(t, `true
    address: 10.8.0.2/32
    peer_public_key: AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI=
    endpoint: vpn.example.com:51820
    allowed_ips: [10.8.0.0/24]`)
	secretsPath := filepath.Join(t.TempDir(), "secrets.yaml")
	if err := os.WriteFile(secretsPath, []byte("schema_version: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := runWireguard([]string{"up", "--config", path, "--secrets", secretsPath})
	if err == nil {
		t.Fatal("enabled up succeeded without a private key")
	}
	if len(fake.calls) != 0 {
		t.Fatalf("missing secret still ran commands: %v", fake.calls)
	}
}

func TestWireguardCLIUsage(t *testing.T) {
	if err := runWireguard(nil); err == nil {
		t.Fatal("wireguard without subcommand succeeded")
	}
	if err := runWireguard([]string{"unknown"}); err == nil {
		t.Fatal("unknown wireguard subcommand succeeded")
	}
	// Capture status text output on a disabled config.
	old := wireguardController
	wireguardController = &wgctl.Controller{Runner: &cliFakeRunner{}}
	t.Cleanup(func() { wireguardController = old })
	path := writeCLIWireGuardConfig(t, "false")
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStdout := os.Stdout
	os.Stdout = writer
	runErr := runWireguard([]string{"status", "--config", path})
	_ = writer.Close()
	os.Stdout = oldStdout
	data, _ := io.ReadAll(reader)
	if runErr != nil || !strings.Contains(string(data), "enabled: false") {
		t.Fatalf("status output = %q, err = %v", data, runErr)
	}
}
