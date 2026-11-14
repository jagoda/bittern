// Package config loads, validates and type-checks appliance.yaml schema
// version 1.
//
// Validation runs in three stages: YAML parsing with duplicate-key rejection,
// JSON Schema structural validation, and the cross-field semantic rules from
// schema/validation.md. A document reaches the typed Config only after all
// three stages pass.
package config

// SchemaVersion is the appliance.yaml schema version this package understands.
const SchemaVersion = 1

// Config is a validated appliance.yaml document.
type Config struct {
	SchemaVersion int      `yaml:"schema_version"`
	Identity      Identity `yaml:"identity"`
	Network       Network  `yaml:"network"`
	Cameras       []Camera `yaml:"cameras"`
	Storage       Storage  `yaml:"storage"`
	Updates       Updates  `yaml:"updates"`
	Privacy       Privacy  `yaml:"privacy"`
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
}

// CAM0 is the isolated camera interface.
type CAM0 struct {
	Mode    string   `yaml:"mode"`
	Address string   `yaml:"address"`
	DHCP    CAM0DHCP `yaml:"dhcp"`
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
	ID             string  `yaml:"id"`
	Name           string  `yaml:"name"`
	Address        string  `yaml:"address"`
	Enabled        *bool   `yaml:"enabled,omitempty"`
	RTSPPort       *int    `yaml:"rtsp_port,omitempty"`
	RTSPPath       *string `yaml:"rtsp_path,omitempty"`
	CredentialsRef *string `yaml:"credentials_ref,omitempty"`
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

// Storage holds the storage roles. Schema version 1 has one local recording
// drive and no network storage.
type Storage struct {
	Recording Recording `yaml:"recording"`
}

// Recording is the dedicated recording drive from ADR 0014.
type Recording struct {
	MountPoint         *string `yaml:"mount_point,omitempty"`
	DeviceRole         *string `yaml:"device_role,omitempty"`
	RetentionDays      int     `yaml:"retention_days"`
	FreeSpaceReserveGB int     `yaml:"free_space_reserve_gb"`
}

// MountPointValue returns the configured mount point, or an empty string when
// the drive is named by device role instead.
func (r Recording) MountPointValue() string {
	if r.MountPoint == nil {
		return ""
	}
	return *r.MountPoint
}

// DeviceRoleValue returns the configured device role, or an empty string when
// the drive is named by mount point instead.
func (r Recording) DeviceRoleValue() string {
	if r.DeviceRole == nil {
		return ""
	}
	return *r.DeviceRole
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
