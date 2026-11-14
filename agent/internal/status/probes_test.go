package status

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"bittern.invalid/agent/internal/hardware"
)

func TestHTTPFrigateProbe(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			_, _ = w.Write([]byte("0.18.2\n"))
		case "/api/stats":
			_, _ = w.Write([]byte(`{"cameras":{"front_door":{"camera_fps":5}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	observation := NewHTTPFrigateProbe(server.URL, time.Second).Probe(context.Background())
	if !observation.Reachable {
		t.Fatalf("server was not reachable: %s", observation.LastError)
	}
	if observation.Version == nil || *observation.Version != "0.18.2" {
		t.Fatalf("version: %v", observation.Version)
	}
	if observation.CameraCount == nil || *observation.CameraCount != 1 {
		t.Fatalf("camera count: %v", observation.CameraCount)
	}
	if observation.LastError != "" {
		t.Fatalf("unexpected error: %s", observation.LastError)
	}
}

func TestHTTPFrigateProbePartialFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/version" {
			_, _ = w.Write([]byte("0.18.2"))
			return
		}
		http.Error(w, "stats unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	observation := NewHTTPFrigateProbe(server.URL, time.Second).Probe(context.Background())
	if !observation.Reachable {
		t.Fatal("version success should make Frigate reachable")
	}
	if observation.CameraCount != nil {
		t.Fatalf("camera count should be unknown: %d", *observation.CameraCount)
	}
	if !strings.Contains(observation.LastError, "503") {
		t.Fatalf("stats failure was not recorded: %q", observation.LastError)
	}
}

func TestHTTPFrigateProbeUnreachable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no", http.StatusInternalServerError)
	}))
	defer server.Close()

	observation := NewHTTPFrigateProbe(server.URL, time.Second).Probe(context.Background())
	if observation.Reachable {
		t.Fatal("HTTP failure should not be reported as reachable")
	}
	if observation.LastError == "" {
		t.Fatal("unreachable probe did not record an error")
	}
}

func TestFileStorageProbe(t *testing.T) {
	present := FileStorageProbe{}.Probe(context.Background(), t.TempDir())
	if !present.Present || present.FreeBytes == nil || present.MemberCount == nil {
		t.Fatalf("existing directory was not observed: %+v", present)
	}
	if *present.MemberCount != 1 {
		t.Fatalf("member count: %d", *present.MemberCount)
	}

	missing := FileStorageProbe{}.Probe(context.Background(), t.TempDir()+"/absent")
	if missing.Present {
		t.Fatalf("missing path was reported present: %+v", missing)
	}
	if missing.LastError == "" {
		t.Fatal("missing path did not record an error")
	}
}

func TestDetectionHardwareProbe(t *testing.T) {
	root := t.TempDir()
	sysRoot := filepath.Join(root, "sys")
	procRoot := filepath.Join(root, "proc")
	devRoot := filepath.Join(root, "dev")

	write := func(relative, content string) {
		t.Helper()
		path := filepath.Join(root, relative)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mkdir := func(relative string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(root, relative), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	write("proc/cpuinfo", "processor : 0\nmodel name : Intel(R) Celeron(R) J4125 CPU @ 2.00GHz\ncpu cores : 4\n")
	write("proc/meminfo", "MemTotal:       16777216 kB\n")
	mkdir("dev/dri")
	write("dev/dri/renderD128", "")
	write("sys/bus/usb/devices/1-1/idVendor", "18d1\n")
	write("sys/bus/usb/devices/1-1/idProduct", "9302\n")
	write("sys/bus/pci/devices/0000:02:00.0/vendor", "0x1e60\n")
	write("sys/bus/pci/devices/0000:02:00.0/device", "0x2864\n")

	probe := DetectionHardwareProbe{Roots: hardware.Roots{Sys: sysRoot, Proc: procRoot, Dev: devRoot}}
	observation, err := probe.Probe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if observation.CPU.Model != "Intel(R) Celeron(R) J4125 CPU @ 2.00GHz" || observation.CPU.Cores != 4 {
		t.Fatalf("unexpected CPU: %+v", observation.CPU)
	}
	if observation.MemoryBytes != 16<<30 {
		t.Fatalf("memory: %d", observation.MemoryBytes)
	}
	wantAccelerators := []string{"openvino", "coral_usb", "hailo8"}
	if !reflect.DeepEqual(observation.Accelerators, wantAccelerators) {
		t.Fatalf("accelerators: want %v, got %v", wantAccelerators, observation.Accelerators)
	}
}

func TestDefaultProbesWiresHardware(t *testing.T) {
	if DefaultProbes().Hardware == nil {
		t.Fatal("production probes do not include hardware detection")
	}
}
