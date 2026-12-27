// Package config loads, validates and type-checks appliance.yaml schema
// version 7. A version 1, version 2, version 3, version 4, version 5 or
// version 6 document is migrated to version 7 before validation.
//
// Validation runs in three stages: YAML parsing with duplicate-key rejection,
// JSON Schema structural validation, and the cross-field semantic rules from
// schema/validation.md. A document reaches the typed Config only after all
// three stages pass.
package config

import (
	"fmt"
	"strings"
	"time"
)

// SchemaVersion is the appliance.yaml schema version this package understands.
const SchemaVersion = 7

// Config is a validated appliance.yaml document.
type Config struct {
	SchemaVersion    int              `yaml:"schema_version"`
	Identity         Identity         `yaml:"identity"`
	Network          Network          `yaml:"network"`
	Cameras          []Camera         `yaml:"cameras"`
	Storage          Storage          `yaml:"storage"`
	Recording        RecordingPolicy  `yaml:"recording"`
	CameraManagement CameraManagement `yaml:"camera_management"`
	Detection        Detection        `yaml:"detection"`
	Kiosk            Kiosk            `yaml:"kiosk"`
	RemoteAccess     RemoteAccess     `yaml:"remote_access"`
	Updates          Updates          `yaml:"updates"`
	Privacy          Privacy          `yaml:"privacy"`
	Hardware         *Hardware        `yaml:"hardware,omitempty"`
}

// Identity is the stable device identity.
type Identity struct {
	Hostname string `yaml:"hostname"`
	Timezone string `yaml:"timezone"`
}

// Network holds the two fixed interface roles from ADR 0005.
type Network struct {
	LAN0 LAN0 `yaml:"lan0"`
	CAM0 CAM0 `yaml:"cam0"`
}

// LAN0 is the house LAN interface.
type LAN0 struct {
	Mode    string  `yaml:"mode"`
	Subnet  string  `yaml:"subnet"`
	Gateway *string `yaml:"gateway,omitempty"`
	Match   *Match  `yaml:"match,omitempty"`
}

// Match selects the physical NIC for a logical interface role. Exactly one of
// MAC or PCI is set by the schema; an absent match means the logical name is
// also the kernel interface name.
type Match struct {
	MAC *string `yaml:"mac,omitempty"`
	PCI *string `yaml:"pci,omitempty"`
}

// CAM0 is the isolated camera interface.
type CAM0 struct {
	Mode    string   `yaml:"mode"`
	Address string   `yaml:"address"`
	DHCP    CAM0DHCP `yaml:"dhcp"`
	Match   *Match   `yaml:"match,omitempty"`
}

// CAM0DHCP is the DHCP and NTP configuration served only on cam0.
type CAM0DHCP struct {
	PoolStart        string `yaml:"pool_start"`
	PoolEnd          string `yaml:"pool_end"`
	ReservationStart string `yaml:"reservation_start"`
	ReservationEnd   string `yaml:"reservation_end"`
	Gateway          string `yaml:"gateway"`
	NTPServer        string `yaml:"ntp_server"`
}

// Camera is one camera inventory entry. Credentials are referenced by key,
// never included.
type Camera struct {
	ID             string          `yaml:"id"`
	Name           string          `yaml:"name"`
	Address        string          `yaml:"address"`
	Enabled        *bool           `yaml:"enabled,omitempty"`
	RTSPPort       *int            `yaml:"rtsp_port,omitempty"`
	RTSPPath       *string         `yaml:"rtsp_path,omitempty"`
	MAC            *string         `yaml:"mac,omitempty"`
	Vendor         *string         `yaml:"vendor,omitempty"`
	Model          *string         `yaml:"model,omitempty"`
	CredentialsRef *string         `yaml:"credentials_ref,omitempty"`
	Profiles       *CameraProfiles `yaml:"profiles,omitempty"`
}

// CameraProfiles names the ONVIF media profiles for the two Bittern streams.
// Each side is optional; an absent sub means the main stream is the only
// stream (ADR 0037).
type CameraProfiles struct {
	Main *CameraProfile `yaml:"main,omitempty"`
	Sub  *CameraProfile `yaml:"sub,omitempty"`
}

// CameraProfile is one ONVIF media profile. It stores paths and reported stream
// facts only, never a host, userinfo, credential or full URI.
type CameraProfile struct {
	ProfileToken string  `yaml:"profile_token"`
	RTSPPath     string  `yaml:"rtsp_path"`
	SnapshotPath *string `yaml:"snapshot_path,omitempty"`
	Width        *int    `yaml:"width,omitempty"`
	Height       *int    `yaml:"height,omitempty"`
	Codec        *string `yaml:"codec,omitempty"`
}

// Profile returns the named stream profile, or nil when it is not present.
func (c Camera) Profile(name string) *CameraProfile {
	if c.Profiles == nil {
		return nil
	}
	switch name {
	case "main":
		return c.Profiles.Main
	case "sub":
		return c.Profiles.Sub
	default:
		return nil
	}
}

// HasProfile reports whether the camera carries the named stream profile.
func (c Camera) HasProfile(name string) bool {
	return c.Profile(name) != nil
}

// StreamPath returns the RTSP path for a stream profile. A profile path takes
// precedence; otherwise the camera-level path is the fallback for both names.
func (c Camera) StreamPath(name string) string {
	if profile := c.Profile(name); profile != nil && profile.RTSPPath != "" {
		return profile.RTSPPath
	}
	return c.RTSPPathValue()
}

// IsEnabled applies the schema default for camera.enabled.
func (c Camera) IsEnabled() bool {
	return c.Enabled == nil || *c.Enabled
}

// RTSPPortValue applies the schema default for camera.rtsp_port.
func (c Camera) RTSPPortValue() int {
	if c.RTSPPort == nil {
		return 554
	}
	return *c.RTSPPort
}

// RTSPPathValue applies the schema default for camera.rtsp_path.
func (c Camera) RTSPPathValue() string {
	if c.RTSPPath == nil {
		return "/"
	}
	return *c.RTSPPath
}

// Storage holds the storage roles. Schema version 4 has one local recording
// pool and no network storage.
type Storage struct {
	Recording Recording `yaml:"recording"`
}

// Recording is the recording pool from ADR 0018.
type Recording struct {
	MountPoint         *string `yaml:"mount_point,omitempty"`
	Drives             []Drive `yaml:"drives"`
	RetentionDays      int     `yaml:"retention_days"`
	FreeSpaceReserveGB int     `yaml:"free_space_reserve_gb"`
}

// Drive is one recording pool member selector.
type Drive struct {
	ByID       *string `yaml:"by_id,omitempty"`
	Serial     *string `yaml:"serial,omitempty"`
	DeviceRole *string `yaml:"device_role,omitempty"`
}

// MountPointValue returns the configured mount point, or an empty string when
// no single media path is configured.
func (r Recording) MountPointValue() string {
	if r.MountPoint == nil {
		return ""
	}
	return *r.MountPoint
}

// DeviceRoleValue returns the first configured device role, or an empty string
// when every member is named by by_id or serial instead.
func (r Recording) DeviceRoleValue() string {
	for _, drive := range r.Drives {
		if drive.DeviceRole != nil {
			return *drive.DeviceRole
		}
	}
	return ""
}

// RecordingPolicy is the owner recording mode and event capture window.
// Continuous mode keeps today's 24/7 recording; events mode records only alerts
// and detections.
type RecordingPolicy struct {
	Mode               string `yaml:"mode"`
	PreCaptureSeconds  int    `yaml:"pre_capture_seconds"`
	PostCaptureSeconds int    `yaml:"post_capture_seconds"`
}

// ModeValue applies the schema default for recording.mode.
func (r RecordingPolicy) ModeValue() string {
	if r.Mode == "" {
		return "continuous"
	}
	return r.Mode
}

// Events reports whether the owner chose event-only recording.
func (r RecordingPolicy) Events() bool {
	return r.ModeValue() == "events"
}

// CameraManagement gates the automatic camera services. The flag has no
// Frigate key; it controls the appliance's NTP server and camera time pushes.
type CameraManagement struct {
	Automatic bool `yaml:"automatic"`
}

// AutomaticValue reports the automatic camera policy. A parsed document always
// carries the required field; a directly built Config that omits it is treated
// as off, so no automatic service starts without an explicit owner value.
func (c CameraManagement) AutomaticValue() bool {
	return c.Automatic
}

// Detection is the owner object detection policy.
type Detection struct {
	Enabled bool     `yaml:"enabled"`
	Objects []string `yaml:"objects"`
}

// ObjectsValue returns the configured object labels. The renderer never emits
// an empty Frigate track list: an empty list falls back to the schema default,
// person. detect.enabled already stops detection, and the owner's last chosen
// list is kept in the document rather than cleared when detection is turned
// off.
func (d Detection) ObjectsValue() []string {
	if len(d.Objects) == 0 {
		return []string{"person"}
	}
	return append([]string(nil), d.Objects...)
}

// Kiosk is the local kiosk mode policy.
type Kiosk struct {
	Enabled     *bool  `yaml:"enabled,omitempty"`
	IdleTimeout string `yaml:"idle_timeout"`
}

// EnabledValue applies the schema default for kiosk.enabled. A directly built
// Config that omits the field keeps the shipped kiosk behaviour on.
func (k Kiosk) EnabledValue() bool {
	return k.Enabled == nil || *k.Enabled
}

// DefaultKioskIdleTimeout is the provisional kiosk admin idle timeout from
// ADR 0049 and OQ-71.
const DefaultKioskIdleTimeout = 15 * time.Minute

// DefaultKioskIdleTimeoutText is the schema spelling of the idle timeout
// default.
const DefaultKioskIdleTimeoutText = "15m"

// MinKioskIdleTimeout and MaxKioskIdleTimeout bound the configured timeout.
const (
	MinKioskIdleTimeout = time.Minute
	MaxKioskIdleTimeout = 12 * time.Hour
)

// ParseKioskIdleTimeout parses a whole-minute or whole-hour duration from the
// schema's duration format.
func ParseKioskIdleTimeout(value string) (time.Duration, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, fmt.Errorf("kiosk idle timeout is empty")
	}
	if _, err := time.ParseDuration(value); err != nil {
		return 0, fmt.Errorf("kiosk idle timeout %q is not a duration", value)
	}
	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("kiosk idle timeout %q is not a duration", value)
	}
	if duration < MinKioskIdleTimeout || duration > MaxKioskIdleTimeout {
		return 0, fmt.Errorf("kiosk idle timeout %q is outside 1m to 12h", value)
	}
	return duration, nil
}

// IdleTimeoutDuration returns the configured duration. A directly built Config
// that omits the field uses the schema default.
func (k Kiosk) IdleTimeoutDuration() (time.Duration, error) {
	if strings.TrimSpace(k.IdleTimeout) == "" {
		return DefaultKioskIdleTimeout, nil
	}
	return ParseKioskIdleTimeout(k.IdleTimeout)
}

// IdleTimeoutValue returns the duration, falling back to the default when the
// stored value cannot be read.
func (k Kiosk) IdleTimeoutValue() time.Duration {
	duration, err := k.IdleTimeoutDuration()
	if err != nil {
		return DefaultKioskIdleTimeout
	}
	return duration
}

// RemoteAccess holds the opt-in remote-access configuration. WireGuard is the
// transport and tunnel-only SSH is the only listening service. Secrets are
// referenced from /etc/bittern/secrets.yaml and never stored here.
type RemoteAccess struct {
	WireGuard WireGuard `yaml:"wireguard"`
	SSH       SSHAccess `yaml:"ssh"`
}

// SSHAccess is the tunnel-only OpenSSH policy. AuthorizedKeys holds public
// keys only; the generated authorized_keys file contains exactly this list.
type SSHAccess struct {
	Enabled        bool     `yaml:"enabled"`
	AuthorizedKeys []string `yaml:"authorized_keys"`
}

// WireGuard is one outbound-initiated WireGuard interface and one peer.
// Address is the tunnel address/CIDR, PeerPublicKey and Endpoint describe the
// remote peer, AllowedIPs is the CIDR list routed through a dedicated policy
// routing table, PersistentKeepalive is optional seconds, and PresharedKey is
// only a presence flag. The private key and optional preshared key value live
// in secrets.yaml.
type WireGuard struct {
	Enabled             bool     `yaml:"enabled"`
	Address             *string  `yaml:"address,omitempty"`
	PeerPublicKey       *string  `yaml:"peer_public_key,omitempty"`
	Endpoint            *string  `yaml:"endpoint,omitempty"`
	AllowedIPs          []string `yaml:"allowed_ips,omitempty"`
	PersistentKeepalive *int     `yaml:"persistent_keepalive,omitempty"`
	PresharedKey        bool     `yaml:"preshared_key,omitempty"`
}

// AddressValue returns the configured tunnel address/CIDR or empty.
func (w WireGuard) AddressValue() string {
	if w.Address == nil {
		return ""
	}
	return *w.Address
}

// PeerPublicKeyValue returns the peer public key or empty.
func (w WireGuard) PeerPublicKeyValue() string {
	if w.PeerPublicKey == nil {
		return ""
	}
	return *w.PeerPublicKey
}

// EndpointValue returns the peer endpoint or empty.
func (w WireGuard) EndpointValue() string {
	if w.Endpoint == nil {
		return ""
	}
	return *w.Endpoint
}

// AllowedIPsValue returns a copy of the configured allowed IP CIDRs.
func (w WireGuard) AllowedIPsValue() []string {
	return append([]string(nil), w.AllowedIPs...)
}

// PersistentKeepaliveValue applies the schema default of zero seconds.
func (w WireGuard) PersistentKeepaliveValue() int {
	if w.PersistentKeepalive == nil {
		return 0
	}
	return *w.PersistentKeepalive
}

// Configured reports whether the public tunnel fields needed for a peer are
// present, even when the feature is disabled. It lets the status and UI show a
// staged configuration without treating disabled as a fault.
func (w WireGuard) Configured() bool {
	return strings.TrimSpace(w.AddressValue()) != "" &&
		strings.TrimSpace(w.PeerPublicKeyValue()) != "" &&
		strings.TrimSpace(w.EndpointValue()) != "" &&
		len(w.AllowedIPs) > 0
}

// Updates records the release channel.
type Updates struct {
	Channel string `yaml:"channel"`
}

// Privacy holds the decided privacy-relevant configuration.
type Privacy struct {
	Tailscale Tailscale `yaml:"tailscale"`
}

// Tailscale is the optional outbound-only remote access from ADR 0009.
type Tailscale struct {
	Enabled           bool  `yaml:"enabled"`
	CameraSubnetRoute *bool `yaml:"camera_subnet_route,omitempty"`
}

// CameraSubnetRouteValue applies the schema default for
// privacy.tailscale.camera_subnet_route.
func (t Tailscale) CameraSubnetRouteValue() bool {
	return t.CameraSubnetRoute != nil && *t.CameraSubnetRoute
}

// Hardware holds the optional detector and video decode choices.
type Hardware struct {
	Detector    *Detector    `yaml:"detector,omitempty"`
	VideoDecode *VideoDecode `yaml:"video_decode,omitempty"`
}

// Detector names the object detector selected for Frigate.
type Detector struct {
	Type   string  `yaml:"type"`
	Device *string `yaml:"device,omitempty"`
}

// VideoDecode names the video decode acceleration selected for Frigate.
type VideoDecode struct {
	Acceleration string `yaml:"acceleration"`
}
