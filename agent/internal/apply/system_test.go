package apply

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestUDPSocketTableParsing(t *testing.T) {
	table := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode ref pointer drops
   0: 00000000:0043 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 12345 2 0000000000000000 0
   1: 01004D0A:0043 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 12346 2 0000000000000000 0
   2: 0100007F:0035 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 12347 2 0000000000000000 0
   3: 01004D0A:0043 0100770A:1234 01 00000000:00000000 00:00000000 00000000     0        0 12348 2 0000000000000000 0
`
	path := filepath.Join(t.TempDir(), "udp")
	if err := os.WriteFile(path, []byte(table), 0o600); err != nil {
		t.Fatal(err)
	}
	listeners, err := udpListeners(path, 67)
	if err != nil {
		t.Fatal(err)
	}
	if len(listeners) != 2 {
		t.Fatalf("listeners = %+v, want the wildcard and cam0 sockets", listeners)
	}
	if !listeners[0].IP.IsUnspecified() {
		t.Fatalf("first listener = %s, want the wildcard address", listeners[0].IP)
	}
	if listeners[1].IP.String() != "10.77.0.1" {
		t.Fatalf("second listener = %s, want 10.77.0.1", listeners[1].IP)
	}
}

func TestNetworkdInterfaceNames(t *testing.T) {
	directory := t.TempDir()
	files := map[string]string{
		"10-lan0.network":     "[Match]\nName=lan0\n\n[Network]\nDHCP=ipv4\n",
		"10-cam0.network":     "[Match]\nName=cam0\n",
		"20-wildcard.network": "[Match]\nName=eth*\n",
		"30-multiple.network": "[Match]\nName=foo bar\n",
		"40-link.network":     "[Link]\nName=ignored\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	names := networkdInterfaceNames(directory)
	want := []string{"cam0", "lan0", "foo", "bar"}
	if fmt.Sprint(names) != fmt.Sprint(want) {
		t.Fatalf("networkdInterfaceNames = %v, want %v", names, want)
	}
}

func TestProcNetIPv4Address(t *testing.T) {
	ip := procNetIP("01004D0A")
	if ip == nil || !ip.Equal(net.ParseIP("10.77.0.1")) {
		t.Fatalf("procNetIP = %v, want 10.77.0.1", ip)
	}
}

func TestDefaultHealthProbesCoverLoadedConfig(t *testing.T) {
	names := make(map[string]Probe)
	for _, probe := range DefaultHealthProbes() {
		names[probe.Name] = probe
	}
	for name, kind := range map[string]string{
		"dnsmasq-dhcp":   ProbeDHCP,
		"chrony-config":  ProbeChrony,
		"firewall-table": ProbeNftTable,
	} {
		probe, ok := names[name]
		if !ok {
			t.Errorf("default health probes are missing %s", name)
			continue
		}
		if probe.Kind != kind {
			t.Errorf("%s kind = %s, want %s", name, probe.Kind, kind)
		}
	}
}

func TestProbeAddressRetriesUntilDHCPLeaseArrives(t *testing.T) {
	calls := 0
	system := &ExecSystem{
		AddressProbeTimeout:  500 * time.Millisecond,
		AddressProbeInterval: 5 * time.Millisecond,
		addressLookup: func(string) ([]net.Addr, error) {
			calls++
			if calls < 3 {
				return nil, nil
			}
			return []net.Addr{&net.IPNet{IP: net.ParseIP("10.0.2.15"), Mask: net.CIDRMask(24, 32)}}, nil
		},
	}
	result := system.ProbeHealth(Probe{Name: "lan0-address", Kind: ProbeAddress, Target: "lan0"})
	if result.Status != ProbePassed {
		t.Fatalf("address probe = %+v, want passed after the lease arrives", result)
	}
	if calls < 3 {
		t.Fatalf("address probe read the interface %d times, want at least 3", calls)
	}
}

func TestProbeAddressStillFailsWithoutLease(t *testing.T) {
	system := &ExecSystem{
		AddressProbeTimeout:  20 * time.Millisecond,
		AddressProbeInterval: 5 * time.Millisecond,
		addressLookup: func(string) ([]net.Addr, error) {
			return nil, fmt.Errorf("no address")
		},
	}
	result := system.ProbeHealth(Probe{Name: "lan0-address", Kind: ProbeAddress, Target: "lan0"})
	if result.Status != ProbeFailed || result.Reason != "no address" {
		t.Fatalf("address probe = %+v, want a bounded failure", result)
	}
}

func TestWaitForAddressNamesTheMissingConfiguration(t *testing.T) {
	system := &ExecSystem{
		AddressProbeTimeout:  20 * time.Millisecond,
		AddressProbeInterval: 5 * time.Millisecond,
		addressLookup: func(string) ([]net.Addr, error) {
			return nil, fmt.Errorf("no address")
		},
	}
	err := system.WaitForAddress("cam0", 20*time.Millisecond)
	if err == nil {
		t.Fatal("a missing cam0 address was reported as ready")
	}
	for _, want := range []string{
		"cam0",
		"no IPv4 address",
		"10-cam0.network",
		"ConfigureWithoutCarrier=yes",
		"networkctl status cam0",
		"journalctl -u systemd-networkd",
		"rerun the apply",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("wait error does not name %q:\n%s", want, err)
		}
	}
}

func TestChronyCheckFileUsesTheAppArmorDirectory(t *testing.T) {
	directory := t.TempDir()

	staged := filepath.Join(t.TempDir(), "chrony.conf")
	content := "bindaddress 10.77.0.1\n"
	if err := os.WriteFile(staged, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	path, cleanup, err := chronyCheckFile(staged, directory)
	if err != nil {
		t.Fatalf("chronyCheckFile: %v", err)
	}
	if filepath.Dir(path) != directory {
		t.Fatalf("check path = %q, want a file in %q", path, directory)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != content {
		t.Fatalf("check file content = %q, want %q", data, content)
	}
	cleanup()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("check file still exists after cleanup: %v", err)
	}
}

func TestChronyCheckFileFailsWhenTheDirectoryIsNotWritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to a read-only directory")
	}
	directory := t.TempDir()
	if err := os.Chmod(directory, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(directory, 0o700) })

	staged := filepath.Join(t.TempDir(), "chrony.conf")
	if err := os.WriteFile(staged, []byte("bindaddress 10.77.0.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	path, cleanup, err := chronyCheckFile(staged, directory)
	defer cleanup()
	if path != "" {
		t.Fatalf("check path = %q, want no path when the directory is not writable", path)
	}
	if err == nil {
		t.Fatal("an unwritable chrony check directory was accepted")
	}
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("error = %v, want a permission error", err)
	}
	if want := "create chrony check file in " + directory; !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want it to name %q", err, want)
	}
}

func TestChronyCheckFileFailsWhenTheDirectoryIsMissing(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "missing")

	staged := filepath.Join(t.TempDir(), "chrony.conf")
	if err := os.WriteFile(staged, []byte("bindaddress 10.77.0.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	path, cleanup, err := chronyCheckFile(staged, directory)
	defer cleanup()
	if path != "" {
		t.Fatalf("check path = %q, want no path when the directory is missing", path)
	}
	if err == nil {
		t.Fatal("a missing chrony check directory was accepted")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("error = %v, want a not-exist error", err)
	}
	if want := "create chrony check file in " + directory; !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want it to name %q", err, want)
	}
}

func TestReadLiveFileReportsContentModeAndMissing(t *testing.T) {
	system := &ExecSystem{}
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte("record:\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	data, mode, err := system.ReadLiveFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "record:\n" || mode != 0o600 {
		t.Fatalf("ReadLiveFile = %q mode %04o, want content and 0600", data, mode)
	}
	if _, _, err := system.ReadLiveFile(path + ".missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing live file error = %v, want fs.ErrNotExist", err)
	}
}

func TestProbeFrigateRecordingMatchesTheRunningBlock(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		fmt.Fprint(w, `{"record":{"enabled":true,"continuous":{"days":30},"motion":{"days":14}}}`)
	}))
	defer server.Close()

	expect := FrigateRecord{Enabled: true, ContinuousDays: 30, MotionDays: 14}
	system := &ExecSystem{HTTPClient: server.Client(), RecordingProbeTimeout: 200 * time.Millisecond, RecordingProbeInterval: 5 * time.Millisecond}
	result := system.ProbeHealth(Probe{
		Name:   FrigateRecordingProbeName,
		Kind:   ProbeFrigateRecording,
		Target: server.URL + "/api/config",
		Expect: &expect,
	})
	if result.Status != ProbePassed {
		t.Fatalf("record probe = %+v, want passed", result)
	}
	if len(paths) != 1 || paths[0] != "/api/config" {
		t.Fatalf("record probe requested %v, want /api/config", paths)
	}
}

func TestProbeFrigateRecordingNamesFieldLiveAndExpected(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"record":{"enabled":true,"continuous":{"days":0},"motion":{"days":14}}}`)
	}))
	defer server.Close()

	expect := FrigateRecord{Enabled: true, ContinuousDays: 14, MotionDays: 14}
	system := &ExecSystem{HTTPClient: server.Client(), RecordingProbeTimeout: 50 * time.Millisecond, RecordingProbeInterval: 5 * time.Millisecond}
	result := system.ProbeHealth(Probe{
		Name:   FrigateRecordingProbeName,
		Kind:   ProbeFrigateRecording,
		Target: server.URL + "/api/config",
		Expect: &expect,
	})
	if result.Status != ProbeFailed {
		t.Fatalf("mismatched record probe = %+v, want failed", result)
	}
	for _, want := range []string{
		"record.continuous.days",
		"the running Frigate reports 0",
		"the generated configuration expects 14",
		"docker inspect frigate",
	} {
		if !strings.Contains(result.Reason, want) {
			t.Errorf("reason does not name %q:\n%s", want, result.Reason)
		}
	}
}

func TestProbeFrigateRecordingRetriesUntilTheEngineLoads(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			fmt.Fprint(w, `{"record":{"enabled":true,"continuous":{"days":0},"motion":{"days":14}}}`)
			return
		}
		fmt.Fprint(w, `{"record":{"enabled":true,"continuous":{"days":14},"motion":{"days":14}}}`)
	}))
	defer server.Close()

	expect := FrigateRecord{Enabled: true, ContinuousDays: 14, MotionDays: 14}
	system := &ExecSystem{HTTPClient: server.Client(), RecordingProbeTimeout: time.Second, RecordingProbeInterval: 5 * time.Millisecond}
	result := system.ProbeHealth(Probe{
		Name:   FrigateRecordingProbeName,
		Kind:   ProbeFrigateRecording,
		Target: server.URL + "/api/config",
		Expect: &expect,
	})
	if result.Status != ProbePassed {
		t.Fatalf("record probe did not wait for the engine to load: %+v", result)
	}
	if calls.Load() < 3 {
		t.Fatalf("record probe read the engine %d times, want at least 3", calls.Load())
	}
}

func TestProbeFrigateRecordingDoesNotCallAnUnreachableEngineAConfigMismatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{}`)
	}))
	url := server.URL + "/api/config"
	server.Close()

	expect := FrigateRecord{Enabled: true, ContinuousDays: 14, MotionDays: 14}
	system := &ExecSystem{HTTPClient: &http.Client{Timeout: time.Second}, RecordingProbeTimeout: 50 * time.Millisecond, RecordingProbeInterval: 5 * time.Millisecond}
	result := system.ProbeHealth(Probe{
		Name:   FrigateRecordingProbeName,
		Kind:   ProbeFrigateRecording,
		Target: url,
		Expect: &expect,
	})
	if result.Status != ProbeFailed {
		t.Fatalf("unreachable engine probe = %+v, want failed", result)
	}
	if !strings.Contains(result.Reason, "did not answer GET /api/config") {
		t.Fatalf("reason = %q, want an unreachable message", result.Reason)
	}
	for _, unwanted := range []string{"does not match the generated configuration", "record.continuous.days"} {
		if strings.Contains(result.Reason, unwanted) {
			t.Fatalf("unreachable engine was reported as a config mismatch: %s", result.Reason)
		}
	}
}

func TestReadRecordingConfigDistinguishesNoEvidenceFromAMissingBlock(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.Error(w, "nope", http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, `{}`)
	}))
	defer server.Close()

	system := &ExecSystem{HTTPClient: server.Client()}
	view, _, ok := system.readRecordingConfig(server.URL)
	if !ok {
		t.Fatal("a 200 response without a record block was treated as no evidence")
	}
	if view.Matches(FrigateRecord{Enabled: true, ContinuousDays: 14, MotionDays: 14}) {
		t.Fatal("an empty record block matched the generated record")
	}
	if _, _, ok := system.readRecordingConfig(server.URL + "/missing"); ok {
		t.Fatal("an HTTP error was treated as a usable engine view")
	}
}
