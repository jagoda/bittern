package ui

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/status"
)

func newChecksBuilder(t *testing.T, probes status.Probes) *status.Builder {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "status", "testdata", "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, validationErrors := config.Parse(data)
	if len(validationErrors) != 0 {
		t.Fatalf("checks fixture is invalid: %v", validationErrors)
	}
	probes.Config = status.ConfigProbeFunc(func(string) status.ConfigObservation {
		return status.ConfigObservation{Present: true, Config: cfg}
	})
	if probes.Frigate == nil {
		cameras := 1
		probes.Frigate = status.FrigateProbeFunc(func(context.Context) status.FrigateObservation {
			return status.FrigateObservation{Reachable: true, CameraCount: &cameras}
		})
	}
	return status.New("/etc/bittern/appliance.yaml", status.Options{
		Probes:    probes,
		Now:       func() time.Time { return testNow },
		StateRoot: t.TempDir(),
	})
}

func TestAgentChecksUseLiveStatus(t *testing.T) {
	lanAddress := "192.168.1.50/24"
	camAddress := "10.77.0.1/24"
	carrierUp := true
	free := uint64(1 << 40)
	members := 1
	checks := AgentChecks{Builder: newChecksBuilder(t, status.Probes{
		Network: status.NetworkProbeFunc(func(context.Context) status.NetworkObservation {
			return status.NetworkObservation{
				LAN0: status.InterfaceObservation{Present: true, Address: &lanAddress, Carrier: &carrierUp},
				CAM0: status.InterfaceObservation{Present: true, Address: &camAddress, Carrier: &carrierUp},
			}
		}),
		Storage: status.StorageProbeFunc(func(context.Context, string) status.StorageObservation {
			return status.StorageObservation{
				Present:        true,
				FreeBytes:      &free,
				MemberCount:    &members,
				MissingMembers: []string{},
			}
		}),
	})}

	network := checks.Network(context.Background())
	if network.LANAddress != lanAddress || !network.LANCarrier {
		t.Fatalf("unexpected lan0 check: %+v", network)
	}
	if network.CAMAddress != camAddress || !network.CAMCarrier {
		t.Fatalf("unexpected cam0 check: %+v", network)
	}
	assertContains(t, network.Detail, lanAddress, camAddress, "carrier up")

	storage := checks.Storage(context.Background())
	if storage.Path != status.DefaultMediaPath || !storage.Present {
		t.Fatalf("unexpected storage check: %+v", storage)
	}
	if storage.Free != "1 TiB" || storage.Reserve != "50 GiB" {
		t.Fatalf("unexpected storage amounts: %+v", storage)
	}
	assertContains(t, storage.Detail, "present", "1 TiB", "50 GiB", "1 member", "No pool members are missing")
}

func TestAgentChecksReportsCameraCarrierDown(t *testing.T) {
	lanAddress := "192.168.1.50/24"
	camAddress := "10.77.0.1/24"
	carrierUp := true
	carrierDown := false
	check := (AgentChecks{Builder: newChecksBuilder(t, status.Probes{
		Network: status.NetworkProbeFunc(func(context.Context) status.NetworkObservation {
			return status.NetworkObservation{
				LAN0: status.InterfaceObservation{Present: true, Address: &lanAddress, Carrier: &carrierUp},
				CAM0: status.InterfaceObservation{Present: true, Address: &camAddress, Carrier: &carrierDown},
			}
		}),
	})}).Network(context.Background())

	if check.CAMAddress != camAddress {
		t.Fatalf("cam0 address = %q, want %q", check.CAMAddress, camAddress)
	}
	if check.CAMCarrier {
		t.Fatal("cam0 carrier is reported up with the link down")
	}
	assertContains(t, check.Detail, camAddress, "carrier down", "degraded")
}

func TestAgentChecksReportsMissingMediaPath(t *testing.T) {
	const probeError = "stat /var/lib/bittern/media: no such file or directory"
	check := (AgentChecks{Builder: newChecksBuilder(t, status.Probes{
		Storage: status.StorageProbeFunc(func(context.Context, string) status.StorageObservation {
			return status.StorageObservation{LastError: probeError}
		}),
	})}).Storage(context.Background())

	if check.Present {
		t.Fatalf("missing media path is reported present: %+v", check)
	}
	if check.Path != status.DefaultMediaPath {
		t.Fatalf("media path = %q, want %q", check.Path, status.DefaultMediaPath)
	}
	if check.Free != "Unavailable" {
		t.Fatalf("free space = %q, want Unavailable", check.Free)
	}
	assertContains(t, check.Detail, "is missing", "no such file or directory")
}

func TestAgentChecksWithoutBuilderReportsUnavailable(t *testing.T) {
	checks := AgentChecks{}

	network := checks.Network(context.Background())
	if network.LANAddress != "Unavailable" || network.CAMAddress != "Unavailable" {
		t.Fatalf("network check invented an address without a builder: %+v", network)
	}
	assertContains(t, network.Detail, "unavailable", "not configured")

	storage := checks.Storage(context.Background())
	if storage.Path != "Unavailable" || storage.Present {
		t.Fatalf("storage check invented a drive without a builder: %+v", storage)
	}
	assertContains(t, storage.Detail, "unavailable", "not configured")
}

func TestMockChecksStillReturnSamples(t *testing.T) {
	network := MockChecks{}.Network(context.Background())
	if network.LANAddress != "192.168.1.50/24" || !network.LANCarrier ||
		network.CAMAddress != "10.77.0.1/24" || !network.CAMCarrier {
		t.Fatalf("unexpected mock network check: %+v", network)
	}

	storage := MockChecks{}.Storage(context.Background())
	if storage.Path != "/var/lib/bittern/media" || !storage.Present ||
		storage.Free != "1 TiB" || storage.Reserve != "100 GiB" {
		t.Fatalf("unexpected mock storage check: %+v", storage)
	}
}
