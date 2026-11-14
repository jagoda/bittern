package status

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"time"

	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/hardware"
	"bittern.invalid/agent/internal/render"
)

// ConfigObservation is the result of loading and validating appliance.yaml.
type ConfigObservation struct {
	Present bool
	Config  *config.Config
	Errors  []config.Error
}

// ConfigProbe loads the configuration for a status build.
type ConfigProbe interface {
	Load(path string) ConfigObservation
}

// ConfigProbeFunc adapts a function to ConfigProbe.
type ConfigProbeFunc func(path string) ConfigObservation

// Load calls f.
func (f ConfigProbeFunc) Load(path string) ConfigObservation { return f(path) }

// RenderProbe renders a valid configuration in memory.
type RenderProbe interface {
	Render(*config.Config) ([]render.File, error)
}

// RenderProbeFunc adapts a function to RenderProbe.
type RenderProbeFunc func(*config.Config) ([]render.File, error)

// Render calls f.
func (f RenderProbeFunc) Render(cfg *config.Config) ([]render.File, error) { return f(cfg) }

// FrigateObservation is one probe of Frigate's loopback API.
type FrigateObservation struct {
	Reachable   bool
	Version     *string
	CameraCount *int
	LastError   string
}

// FrigateProbe probes Frigate's unauthenticated API.
type FrigateProbe interface {
	Probe(context.Context) FrigateObservation
}

// FrigateProbeFunc adapts a function to FrigateProbe.
type FrigateProbeFunc func(context.Context) FrigateObservation

// Probe calls f.
func (f FrigateProbeFunc) Probe(ctx context.Context) FrigateObservation { return f(ctx) }

// StorageObservation is one read-only observation of the recording path.
type StorageObservation struct {
	Present        bool
	FreeBytes      *uint64
	MemberCount    *int
	MissingMembers []string
	LastError      string
}

// StorageProbe observes the recording media path.
type StorageProbe interface {
	Probe(context.Context, string) StorageObservation
}

// StorageProbeFunc adapts a function to StorageProbe.
type StorageProbeFunc func(context.Context, string) StorageObservation

// Probe calls f.
func (f StorageProbeFunc) Probe(ctx context.Context, path string) StorageObservation {
	return f(ctx, path)
}

// InterfaceObservation is one interface's live address and carrier.
type InterfaceObservation struct {
	Present   bool
	Address   *string
	Carrier   *bool
	LastError string
}

// NetworkObservation holds both fixed interface roles.
type NetworkObservation struct {
	LAN0 InterfaceObservation
	CAM0 InterfaceObservation
}

// NetworkProbe observes lan0 and cam0.
type NetworkProbe interface {
	Probe(context.Context) NetworkObservation
}

// NetworkProbeFunc adapts a function to NetworkProbe.
type NetworkProbeFunc func(context.Context) NetworkObservation

// Probe calls f.
func (f NetworkProbeFunc) Probe(ctx context.Context) NetworkObservation { return f(ctx) }

// UpdateObservation is the current OS slot and bundle generation.
type UpdateObservation struct {
	Known      bool
	Slot       *string
	Generation *int64
	LastError  string
}

// UpdateProbe reports update state.
type UpdateProbe interface {
	Probe(context.Context) UpdateObservation
}

// UpdateProbeFunc adapts a function to UpdateProbe.
type UpdateProbeFunc func(context.Context) UpdateObservation

// Probe calls f.
func (f UpdateProbeFunc) Probe(ctx context.Context) UpdateObservation { return f(ctx) }

// ResetObservation is the last completed reset record.
type ResetObservation struct {
	Known       bool
	Level       *string
	CompletedAt *time.Time
	LastError   string
}

// ResetProbe reports reset state.
type ResetProbe interface {
	Probe(context.Context) ResetObservation
}

// ResetProbeFunc adapts a function to ResetProbe.
type ResetProbeFunc func(context.Context) ResetObservation

// Probe calls f.
func (f ResetProbeFunc) Probe(ctx context.Context) ResetObservation { return f(ctx) }

// HardwareObservation is one read-only hardware detection result.
type HardwareObservation struct {
	CPU          HardwareCPU
	MemoryBytes  uint64
	Accelerators []string
}

// HardwareProbe reports hardware details when the detection package is wired.
type HardwareProbe interface {
	Probe(context.Context) (*HardwareObservation, error)
}

// HardwareProbeFunc adapts a function to HardwareProbe.
type HardwareProbeFunc func(context.Context) (*HardwareObservation, error)

// Probe calls f.
func (f HardwareProbeFunc) Probe(ctx context.Context) (*HardwareObservation, error) {
	return f(ctx)
}

// DetectionHardwareProbe adapts the read-only hardware package to the status
// contract. Missing files in the detection roots produce an inventory with
// empty fields, not an error; only a cancelled context makes the probe fail.
type DetectionHardwareProbe struct {
	Roots hardware.Roots
}

// Probe returns CPU, memory, and the accelerator classes that are present.
func (p DetectionHardwareProbe) Probe(ctx context.Context) (*HardwareObservation, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	inventory := hardware.Detect(p.Roots)
	return &HardwareObservation{
		CPU: HardwareCPU{
			Model: inventory.CPU.Model,
			Cores: inventory.CPU.Cores,
		},
		MemoryBytes:  inventory.Memory.TotalBytes,
		Accelerators: hardwareAccelerators(inventory.Accelerators),
	}, nil
}

func hardwareAccelerators(accelerators hardware.Accelerators) []string {
	result := make([]string, 0, 3)
	if len(accelerators.DRMRenderNodes) > 0 {
		result = append(result, "openvino")
	}
	if len(accelerators.CoralUSB) > 0 {
		result = append(result, "coral_usb")
	}
	if len(accelerators.Hailo8) > 0 {
		result = append(result, "hailo8")
	}
	return result
}

// Probes is the injectable set used by a Builder. A nil field uses the
// production probe from DefaultProbes when the builder is constructed.
type Probes struct {
	Config   ConfigProbe
	Render   RenderProbe
	Frigate  FrigateProbe
	Storage  StorageProbe
	Network  NetworkProbe
	Updates  UpdateProbe
	Reset    ResetProbe
	Hardware HardwareProbe
}

// DefaultProbes returns the read-only production probes.
func DefaultProbes() Probes {
	return Probes{
		Config:   FileConfigProbe{},
		Render:   RenderProbeFunc(render.Render),
		Frigate:  NewHTTPFrigateProbe(DefaultFrigateURL, 2*time.Second),
		Storage:  FileStorageProbe{},
		Network:  SystemNetworkProbe{},
		Updates:  UnavailableUpdateProbe{},
		Reset:    UnavailableResetProbe{},
		Hardware: DetectionHardwareProbe{},
	}
}

// FileConfigProbe loads appliance.yaml from disk without writing it.
type FileConfigProbe struct{}

// Load reads and validates the file. Present reports whether the path exists,
// even when the document is invalid.
func (FileConfigProbe) Load(path string) ConfigObservation {
	_, statErr := os.Stat(path)
	cfg, validationErrors := config.Load(path)
	return ConfigObservation{
		Present: statErr == nil,
		Config:  cfg,
		Errors:  validationErrors,
	}
}

// HTTPFrigateProbe talks to Frigate's unauthenticated API on loopback.
type HTTPFrigateProbe struct {
	BaseURL string
	Client  *http.Client
}

// NewHTTPFrigateProbe returns a probe with a bounded client timeout.
func NewHTTPFrigateProbe(baseURL string, timeout time.Duration) *HTTPFrigateProbe {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return &HTTPFrigateProbe{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Client:  &http.Client{Timeout: timeout},
	}
}

// Probe reads the version and camera count. A failure at either endpoint is
// recorded, and the first successful request makes Reachable true.
func (p *HTTPFrigateProbe) Probe(ctx context.Context) FrigateObservation {
	var observation FrigateObservation
	version, err := p.get(ctx, "/api/version", 512)
	if err != nil {
		observation.LastError = "version: " + err.Error()
		return observation
	}
	observation.Reachable = true
	if trimmed := strings.TrimSpace(string(version)); trimmed != "" {
		observation.Version = &trimmed
	}

	stats, err := p.get(ctx, "/api/stats", 8<<20)
	if err != nil {
		observation.LastError = "stats: " + err.Error()
		return observation
	}
	var payload struct {
		Cameras map[string]json.RawMessage `json:"cameras"`
	}
	if err := json.Unmarshal(stats, &payload); err != nil {
		observation.LastError = "stats: decode: " + err.Error()
		return observation
	}
	count := len(payload.Cameras)
	observation.CameraCount = &count
	return observation
}

func (p *HTTPFrigateProbe) get(ctx context.Context, path string, limit int64) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, p.BaseURL+path, nil)
	if err != nil {
		return nil, err
	}
	client := p.Client
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Second}
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, fmt.Errorf("http status %s", response.Status)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, limit))
	if err != nil {
		return nil, err
	}
	return body, nil
}

// FileStorageProbe reads the path and its filesystem statistics.
type FileStorageProbe struct{}

// Probe reports a missing path as absent rather than returning an error that
// aborts the whole status build.
func (FileStorageProbe) Probe(ctx context.Context, path string) StorageObservation {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return StorageObservation{LastError: err.Error()}
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		return StorageObservation{LastError: err.Error()}
	}
	if !info.IsDir() {
		return StorageObservation{Present: true, LastError: fmt.Sprintf("%s is not a directory", path)}
	}

	var stats syscall.Statfs_t
	if err := syscall.Statfs(path, &stats); err != nil {
		return StorageObservation{Present: true, LastError: err.Error()}
	}
	free := uint64(stats.Bavail) * uint64(stats.Bsize)
	members := 1
	return StorageObservation{
		Present:        true,
		FreeBytes:      &free,
		MemberCount:    &members,
		MissingMembers: []string{},
	}
}

// SystemNetworkProbe reads interface addresses with the standard library and
// carrier state from sysfs. It needs no elevated privileges.
type SystemNetworkProbe struct{}

// Probe observes lan0 and cam0 by their fixed names.
func (SystemNetworkProbe) Probe(ctx context.Context) NetworkObservation {
	return NetworkObservation{
		LAN0: probeInterface(ctx, "lan0"),
		CAM0: probeInterface(ctx, "cam0"),
	}
}

func probeInterface(ctx context.Context, name string) InterfaceObservation {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return InterfaceObservation{LastError: err.Error()}
		}
	}
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return InterfaceObservation{LastError: err.Error()}
	}
	observation := InterfaceObservation{Present: true}

	addresses, err := iface.Addrs()
	if err != nil {
		observation.LastError = err.Error()
	} else {
		for _, address := range addresses {
			network, ok := address.(*net.IPNet)
			if !ok || network.IP.To4() == nil {
				continue
			}
			value := network.String()
			observation.Address = &value
			break
		}
	}

	if data, err := os.ReadFile("/sys/class/net/" + name + "/carrier"); err == nil {
		carrier := strings.TrimSpace(string(data)) == "1"
		observation.Carrier = &carrier
	} else if observation.LastError == "" {
		observation.LastError = err.Error()
	}
	return observation
}

// UnavailableUpdateProbe reports an explicit unknown until BIT-009 implements
// the update transaction and a persistent current-generation record.
type UnavailableUpdateProbe struct{}

// Probe returns no update evidence.
func (UnavailableUpdateProbe) Probe(context.Context) UpdateObservation {
	return UpdateObservation{LastError: "update state is not implemented in this build"}
}

// UnavailableResetProbe reports an explicit unknown until BIT-010 implements
// the reset record.
type UnavailableResetProbe struct{}

// Probe returns no reset evidence.
func (UnavailableResetProbe) Probe(context.Context) ResetObservation {
	return ResetObservation{LastError: "reset state is not implemented in this build"}
}
