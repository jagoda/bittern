package status

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bittern.invalid/agent/internal/config"
)

const statusAuthorizedKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8g owner@test"

func TestRemoteAccessStatusReportsTunnelSSHStateWithoutSecrets(t *testing.T) {
	cfg, errs := config.Parse([]byte(`schema_version: 6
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
updates:
  channel: stable
privacy:
  tailscale:
    enabled: false
remote_access:
  wireguard:
    enabled: true
    address: 10.8.0.2/32
    peer_public_key: AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI=
    endpoint: vpn.example.com:51820
    allowed_ips: [10.8.0.0/24]
    persistent_keepalive: 25
    preshared_key: true
  ssh:
    enabled: true
    authorized_keys:
      - "` + statusAuthorizedKey + `"
`))
	if len(errs) != 0 {
		t.Fatalf("config invalid: %v", errs)
	}
	handshake := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	probes := healthyProbes(t)
	probes.Config = ConfigProbeFunc(func(string) ConfigObservation {
		return ConfigObservation{Present: true, Config: cfg}
	})
	probes.RemoteAccess = RemoteAccessProbeFunc(func(context.Context, *config.Config) RemoteAccessObservation {
		return RemoteAccessObservation{
			InterfaceUp:        true,
			LastHandshake:      &handshake,
			SSHListener:        true,
			HostKeyFingerprint: "SHA256:hostfingerprint",
		}
	})
	document := newTestBuilder(t, probes).Build(context.Background())
	section := document.Sections.RemoteAccess
	if section.State != SectionOK || !section.WireGuardEnabled || !section.WireGuardConfigured ||
		!section.InterfaceUp || section.LastHandshake == nil || !section.LastHandshake.Equal(handshake) ||
		!section.SSHEnabled || !section.SSHTunnelListener || section.SSHHostKeyFingerprint != "SHA256:hostfingerprint" ||
		section.AuthorizedKeyCount != 1 || len(section.AuthorizedKeyFingerprints) != 1 ||
		!strings.HasPrefix(section.AuthorizedKeyFingerprints[0], "SHA256:") {
		t.Fatalf("remote access section = %+v", section)
	}
	if document.State != StateReady {
		t.Fatalf("remote access changed overall state to %s: %s", document.State, document.Reason)
	}
	data, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	for _, leaked := range []string{"AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE=", "AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM=", "PRIVATE KEY"} {
		if strings.Contains(string(data), leaked) {
			t.Fatalf("status document leaked key material %q", leaked)
		}
	}
}

func TestRemoteAccessDisabledIsNotAFaultAndFailureDegradesOnlyItsSection(t *testing.T) {
	cfg, errs := config.Parse([]byte(`schema_version: 6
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
updates:
  channel: stable
privacy:
  tailscale:
    enabled: false
remote_access:
  wireguard:
    enabled: false
  ssh:
    enabled: false
    authorized_keys: []
`))
	if len(errs) != 0 {
		t.Fatalf("config invalid: %v", errs)
	}
	probes := healthyProbes(t)
	probes.Config = ConfigProbeFunc(func(string) ConfigObservation {
		return ConfigObservation{Present: true, Config: cfg}
	})
	document := newTestBuilder(t, probes).Build(context.Background())
	if document.Sections.RemoteAccess.State != SectionOK || document.Sections.RemoteAccess.WireGuardEnabled {
		t.Fatalf("disabled remote access = %+v", document.Sections.RemoteAccess)
	}
	if document.State != StateReady {
		t.Fatalf("disabled remote access changed overall state: %s", document.State)
	}
}

func TestSystemRemoteAccessProbeRequiresTunnelOnlySSHListener(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "appliance.yaml")
	if err := os.WriteFile(configPath, []byte(`schema_version: 6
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
    enabled: true
    address: 10.8.0.2/32
    peer_public_key: AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI=
    endpoint: vpn.example.com:51820
    allowed_ips: [10.8.0.0/24]
  ssh:
    enabled: true
    authorized_keys: []
updates:
  channel: stable
privacy:
  tailscale:
    enabled: false
`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, errs := config.Load(configPath)
	if len(errs) != 0 {
		t.Fatalf("config invalid: %v", errs)
	}
	procDir := t.TempDir()
	hostDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostDir, "ssh_host_ed25519_key.pub"), []byte(statusAuthorizedKey+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// /proc/net/tcp local address 10.8.0.2:22 in little-endian hex (0A080002:0016), state 0A.
	if err := os.WriteFile(filepath.Join(procDir, "tcp"), []byte("  sl  local_address rem_address   st\n   0: 0200080A:0016 00000000:0000 0A\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	probe := &SystemRemoteAccessProbe{HostKeyDir: hostDir, ProcNetDir: procDir}
	observation := probe.Probe(context.Background(), cfg)
	if !observation.SSHListener {
		t.Fatalf("tunnel-only listener was not detected: %+v", observation)
	}
	// A wildcard listener alongside the tunnel listener is not tunnel-only.
	if err := os.WriteFile(filepath.Join(procDir, "tcp"), []byte("  sl  local_address rem_address   st\n   0: 0200080A:0016 00000000:0000 0A\n   1: 00000000:0016 00000000:0000 0A\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if observation := probe.Probe(context.Background(), cfg); observation.SSHListener || observation.SSHError == "" {
		t.Fatalf("wildcard listener must not be reported as tunnel-only: %+v", observation)
	}
}
