package render

import (
	"bytes"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"bittern.invalid/agent/internal/assets"
	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/livestream"
)

// FrigateCameraEnvPath is the generated env file interface for camera RTSP
// URLs. Apply writes it mode 0600 from /etc/bittern/secrets.yaml before the
// Frigate config check and unit start.
const FrigateCameraEnvPath = "/var/lib/bittern/frigate/cameras.env"

const (
	frigateDefaultsPath = "defaults/frigate.yaml"
	frigateDefaultsWire = 1

	frigateConfigOutput  = "frigate/config.yml"
	frigateComposeOutput = "compose/compose.yaml"
	frigateUnitOutput    = "systemd/bittern-frigate.service"

	frigateLiveConfigDir = "/var/lib/bittern/frigate"
	frigateLiveConfig    = frigateLiveConfigDir + "/config.yml"
	frigateLiveCompose   = "/var/lib/bittern/compose/compose.yaml"
	frigateLiveEnv       = FrigateCameraEnvPath
	frigateDefaultMedia  = "/var/lib/bittern/media"
)

var (
	frigateDigestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	frigateGroupPattern  = regexp.MustCompile(`^[0-9]+$`)
	loadFrigateDefaults  = sync.OnceValues(func() (*frigateDefaults, error) {
		data, err := assets.Defaults.ReadFile(frigateDefaultsPath)
		if err != nil {
			return nil, fmt.Errorf("render: read %s: %w", frigateDefaultsPath, err)
		}
		decoder := yaml.NewDecoder(bytes.NewReader(data))
		decoder.KnownFields(true)
		var defaults frigateDefaults
		if err := decoder.Decode(&defaults); err != nil {
			return nil, fmt.Errorf("render: decode %s: %w", frigateDefaultsPath, err)
		}
		if err := defaults.validate(); err != nil {
			return nil, fmt.Errorf("render: %s: %w", frigateDefaultsPath, err)
		}
		return &defaults, nil
	})
)

type frigateDefaults struct {
	SchemaVersion int                                `yaml:"schema_version"`
	Image         frigateImageDefaults               `yaml:"image"`
	Runtime       frigateRuntimeDefaults             `yaml:"runtime"`
	Config        frigateConfigDefaults              `yaml:"config"`
	Detectors     map[string]frigateDetectorDefaults `yaml:"detectors"`
	VideoDecode   map[string]frigateDecodeDefaults   `yaml:"video_decode"`
}

type frigateImageDefaults struct {
	Registry   string `yaml:"registry"`
	Repository string `yaml:"repository"`
	Tag        string `yaml:"tag"`
	Digest     string `yaml:"digest"`
	Verified   string `yaml:"verified"`
}

func (i frigateImageDefaults) reference() string {
	return fmt.Sprintf("%s/%s:%s@%s", i.Registry, i.Repository, i.Tag, i.Digest)
}

type frigateRuntimeDefaults struct {
	ShmSize         string             `yaml:"shm_size"`
	Restart         string             `yaml:"restart"`
	NoNewPrivileges bool               `yaml:"no_new_privileges"`
	Log             frigateLogDefaults `yaml:"log"`
	CacheTmpfsSize  int64              `yaml:"cache_tmpfs_size"`
}

type frigateLogDefaults struct {
	Driver  string `yaml:"driver"`
	MaxSize string `yaml:"max_size"`
	MaxFile int    `yaml:"max_file"`
}

type frigateConfigDefaults struct {
	AuthEnabled            bool                    `yaml:"auth_enabled"`
	AuthResetAdminPassword bool                    `yaml:"auth_reset_admin_password"`
	MQTTEnabled            bool                    `yaml:"mqtt_enabled"`
	TelemetryVersionCheck  bool                    `yaml:"telemetry_version_check"`
	IPv6Enabled            bool                    `yaml:"ipv6_enabled"`
	Listen                 frigateListenDefaults   `yaml:"listen"`
	DatabasePath           string                  `yaml:"database_path"`
	DetectFPS              int                     `yaml:"detect_fps"`
	Snapshots              frigateSnapshotDefaults `yaml:"snapshots"`
}

type frigateListenDefaults struct {
	Internal string `yaml:"internal"`
	External string `yaml:"external"`
}

type frigateSnapshotDefaults struct {
	Enabled     bool `yaml:"enabled"`
	Timestamp   bool `yaml:"timestamp"`
	BoundingBox bool `yaml:"bounding_box"`
	Quality     int  `yaml:"quality"`
}

type frigateDetectorDefaults struct {
	Name    string   `yaml:"name"`
	Type    string   `yaml:"type"`
	Device  string   `yaml:"device"`
	Devices []string `yaml:"devices"`
	Groups  []string `yaml:"groups"`
}

type frigateDecodeDefaults struct {
	HwaccelArgs string   `yaml:"hwaccel_args"`
	Devices     []string `yaml:"devices"`
	Groups      []string `yaml:"groups"`
}

func (d frigateDefaults) validate() error {
	if d.SchemaVersion != frigateDefaultsWire {
		return fmt.Errorf("unsupported schema version %d", d.SchemaVersion)
	}
	if d.Image.Registry == "" || d.Image.Repository == "" {
		return fmt.Errorf("image registry and repository are required")
	}
	if d.Image.Tag == "" || isFloatingTag(d.Image.Tag) {
		return fmt.Errorf("image tag %q is missing or floating", d.Image.Tag)
	}
	if !frigateDigestPattern.MatchString(d.Image.Digest) {
		return fmt.Errorf("image digest %q is not sha256:<64 lowercase hex>", d.Image.Digest)
	}
	if d.Runtime.ShmSize == "" || d.Runtime.Restart == "" {
		return fmt.Errorf("runtime shm_size and restart are required")
	}
	if d.Runtime.Log.Driver == "" || d.Runtime.Log.MaxSize == "" || d.Runtime.Log.MaxFile < 1 {
		return fmt.Errorf("runtime log rotation policy is incomplete")
	}
	if d.Runtime.CacheTmpfsSize < 1 {
		return fmt.Errorf("runtime cache_tmpfs_size must be positive")
	}
	if d.Config.Listen.Internal == "" || d.Config.Listen.External == "" {
		return fmt.Errorf("config listen addresses are required")
	}
	if d.Config.DatabasePath == "" {
		return fmt.Errorf("config database_path is required")
	}
	if d.Config.DetectFPS < 1 || d.Config.DetectFPS > 10 {
		return fmt.Errorf("config detect_fps must be between 1 and 10")
	}
	if d.Config.Snapshots.Quality < 0 || d.Config.Snapshots.Quality > 100 {
		return fmt.Errorf("config snapshots quality must be between 0 and 100")
	}
	for _, name := range []string{"cpu", "openvino", "coral_usb", "hailo8"} {
		detector, ok := d.Detectors[name]
		if !ok {
			return fmt.Errorf("detector %q is not defined", name)
		}
		if detector.Name == "" || detector.Type == "" {
			return fmt.Errorf("detector %q needs a config name and Frigate type", name)
		}
		if err := validateDeviceList("detector "+name, detector.Devices); err != nil {
			return err
		}
		if err := validateGroupList("detector "+name, detector.Groups); err != nil {
			return err
		}
	}
	for _, name := range []string{"auto", "none", "vaapi", "qsv"} {
		decode, ok := d.VideoDecode[name]
		if !ok {
			return fmt.Errorf("video decode %q is not defined", name)
		}
		if err := validateDeviceList("video decode "+name, decode.Devices); err != nil {
			return err
		}
		if err := validateGroupList("video decode "+name, decode.Groups); err != nil {
			return err
		}
	}
	return nil
}

func isFloatingTag(tag string) bool {
	switch strings.ToLower(tag) {
	case "latest", "stable", "dev", "main", "master", "edge":
		return true
	default:
		return false
	}
}

func validateDeviceList(name string, devices []string) error {
	for _, device := range devices {
		if device == "" {
			return fmt.Errorf("%s has an empty device entry", name)
		}
	}
	return nil
}

// validateGroupList keeps group_add numeric. Docker resolves a group name in
// the container image, and the upstream Frigate image has no render entry.
func validateGroupList(name string, groups []string) error {
	for _, group := range groups {
		if !frigateGroupPattern.MatchString(group) {
			return fmt.Errorf("%s group %q is not a numeric GID", name, group)
		}
	}
	return nil
}

// FrigateImageReference returns the pinned tag and digest from defaults.
func FrigateImageReference() (string, error) {
	defaults, err := loadFrigateDefaults()
	if err != nil {
		return "", err
	}
	return defaults.Image.reference(), nil
}

// FrigateImageDigest returns the pinned image digest for technical details.
func FrigateImageDigest() (string, error) {
	defaults, err := loadFrigateDefaults()
	if err != nil {
		return "", err
	}
	return defaults.Image.Digest, nil
}

// FrigateCameraSecret is the interface the apply task uses to write the
// generated env file. The renderer names the env var and the profile; apply
// reads the camera's sign-in from /etc/bittern/secrets.yaml and builds the
// complete URL for that profile. The secret file holds the account once, never
// one URL per profile.
type FrigateCameraSecret struct {
	CameraID  string `json:"camera_id"`
	SecretKey string `json:"secret_key"`
	EnvName   string `json:"env_name"`
	Profile   string `json:"profile"`
}

// FrigateCameraSecrets lists the RTSP URL secrets required by the rendered
// Frigate config. A camera without credentials_ref gets a direct URL and needs
// no secret. The value at SecretKey is a per-camera account, never a password
// fragment and never a complete URL.
//
// Both profiles get their own env var when the camera has a distinct sub
// profile, so each quality has its own credentialed URL. A camera with one
// stream emits one mapping; both go2rtc keys point at it.
func FrigateCameraSecrets(cfg *config.Config) []FrigateCameraSecret {
	if !hasEnabledFrigateCamera(cfg) {
		return nil
	}
	secrets := make([]FrigateCameraSecret, 0, len(cfg.Cameras)*len(livestream.Profiles()))
	for _, camera := range cfg.Cameras {
		main, ok := frigateCameraSecret(camera, livestream.ProfileMain)
		if !ok {
			continue
		}
		secrets = append(secrets, main)
		sub, ok := frigateCameraSecret(camera, livestream.ProfileSub)
		if ok && sub.EnvName != main.EnvName {
			secrets = append(secrets, sub)
		}
	}
	return secrets
}

// frigateCameraSecret maps one profile to its env var. A camera with one
// stream maps both profile names to the main env var, so the renderer and
// apply always agree on the placeholder and the env file line.
func frigateCameraSecret(camera config.Camera, profile string) (FrigateCameraSecret, bool) {
	if camera.CredentialsRef == nil || strings.TrimSpace(*camera.CredentialsRef) == "" {
		return FrigateCameraSecret{}, false
	}
	envName := FrigateRTSPEnvName(camera.ID)
	switch profile {
	case livestream.ProfileMain:
	case livestream.ProfileSub:
		if hasDistinctSubProfile(camera) {
			envName = FrigateSubRTSPEnvName(camera.ID)
		}
	default:
		return FrigateCameraSecret{}, false
	}
	return FrigateCameraSecret{
		CameraID:  camera.ID,
		SecretKey: strings.TrimSpace(*camera.CredentialsRef),
		EnvName:   envName,
		Profile:   profile,
	}, true
}

// FrigateStreamPlaceholder returns the config placeholder for one profile. It
// is the only path by which a credentialed stream enters config.yml. Frigate
// 0.18.3 substitutes single-brace {FRIGATE_*} placeholders from the container
// environment in camera input paths and in go2rtc streams; compose supplies
// that environment from the mode 0600 cameras.env file. The pinned 0.18.3
// source and bundled go2rtc 1.9.14 are recorded in
// docs/notes/2026-11-29-credentials-in-generated-config.md.
func FrigateStreamPlaceholder(camera config.Camera, profile string) (string, bool) {
	secret, ok := frigateCameraSecret(camera, profile)
	if !ok {
		return "", false
	}
	return "{" + secret.EnvName + "}", true
}

// hasDistinctSubProfile reports whether the camera has a sub profile whose path
// differs from main. A sub profile naming the main path is one stream.
func hasDistinctSubProfile(camera config.Camera) bool {
	if !camera.HasProfile(livestream.ProfileSub) {
		return false
	}
	return camera.StreamPath(livestream.ProfileSub) != camera.StreamPath(livestream.ProfileMain)
}

// FrigateRTSPEnvName maps a camera id to the main-stream env var referenced in
// config.yml.
func FrigateRTSPEnvName(cameraID string) string {
	return frigateRTSPEnvName(cameraID, "")
}

// FrigateSubRTSPEnvName maps a camera id to the sub-stream env var.
func FrigateSubRTSPEnvName(cameraID string) string {
	return frigateRTSPEnvName(cameraID, "SUB_")
}

func frigateRTSPEnvName(cameraID, profile string) string {
	var name strings.Builder
	name.WriteString("FRIGATE_CAMERA_")
	for _, char := range strings.ToUpper(cameraID) {
		switch {
		case char >= 'A' && char <= 'Z':
			name.WriteRune(char)
		case char >= '0' && char <= '9':
			name.WriteRune(char)
		case char == '_':
			name.WriteRune(char)
		default:
			name.WriteRune('_')
		}
	}
	name.WriteString("_")
	name.WriteString(profile)
	name.WriteString("RTSP_URL")
	return name.String()
}

// CameraStreamURL builds the complete RTSP URL for one profile from the
// camera's stored path and its per-camera account. Apply calls it to fill the
// env file; the value never enters config.yml. An empty username produces a
// URL with no user information.
func CameraStreamURL(camera config.Camera, profile, username, password string) string {
	return CameraStreamURLWithFallback(camera, profile, username, password, "")
}

// CameraStreamURLWithFallback is CameraStreamURL with the path from an older
// complete-URL secret. The fallback is used only when the camera has no
// explicit rtsp_path and no profile path, so an existing device keeps its
// stream after the secrets migration.
func CameraStreamURLWithFallback(camera config.Camera, profile, username, password, fallbackPath string) string {
	parsed := &url.URL{
		Scheme: "rtsp",
		Host:   net.JoinHostPort(camera.Address, strconv.Itoa(camera.RTSPPortValue())),
	}
	if username != "" || password != "" {
		if password == "" {
			parsed.User = url.User(username)
		} else {
			parsed.User = url.UserPassword(username, password)
		}
	}
	streamPath := camera.StreamPath(profile)
	if fallbackPath != "" && camera.RTSPPath == nil && !camera.HasProfile(profile) {
		streamPath = fallbackPath
	}
	path, query := splitStreamPath(streamPath)
	parsed.Path = path
	parsed.RawQuery = query
	return parsed.String()
}

func splitStreamPath(value string) (string, string) {
	if index := strings.IndexByte(value, '?'); index >= 0 {
		return value[:index], value[index+1:]
	}
	return value, ""
}

func hasEnabledFrigateCamera(cfg *config.Config) bool {
	if cfg == nil {
		return false
	}
	for _, camera := range cfg.Cameras {
		if camera.IsEnabled() {
			return true
		}
	}
	return false
}

func frigateFiles(cfg *config.Config) ([]File, error) {
	if !hasEnabledFrigateCamera(cfg) {
		// Frigate with zero cameras is not a valid service. First boot writes
		// an empty inventory, so it gets no config, compose file or unit and
		// its health gate does not depend on Frigate.
		return nil, nil
	}

	defaults, err := loadFrigateDefaults()
	if err != nil {
		return nil, err
	}
	detectorKey := "cpu"
	detectorDevice := ""
	if cfg.Hardware != nil && cfg.Hardware.Detector != nil {
		detectorKey = cfg.Hardware.Detector.Type
		if cfg.Hardware.Detector.Device != nil {
			detectorDevice = strings.TrimSpace(*cfg.Hardware.Detector.Device)
		}
	}
	detectorDefaults, ok := defaults.Detectors[detectorKey]
	if !ok {
		return nil, fmt.Errorf("render: no Frigate detector mapping for %q", detectorKey)
	}
	decodeKey := "none"
	if cfg.Hardware != nil && cfg.Hardware.VideoDecode != nil {
		decodeKey = cfg.Hardware.VideoDecode.Acceleration
	}
	decodeDefaults, ok := defaults.VideoDecode[decodeKey]
	if !ok {
		return nil, fmt.Errorf("render: no Frigate video decode mapping for %q", decodeKey)
	}

	configDocument, err := frigateConfigDocument(cfg, defaults, detectorDefaults, detectorDevice, decodeDefaults)
	if err != nil {
		return nil, err
	}
	configData, err := marshalGenerated(cfg.SchemaVersion, configDocument)
	if err != nil {
		return nil, fmt.Errorf("render: encode Frigate config: %w", err)
	}

	composeDocument, err := frigateComposeDocument(cfg, defaults, detectorDefaults, detectorDevice, decodeDefaults)
	if err != nil {
		return nil, err
	}
	composeData, err := marshalGenerated(cfg.SchemaVersion, composeDocument)
	if err != nil {
		return nil, fmt.Errorf("render: encode Frigate compose file: %w", err)
	}

	unitData := generated(cfg.SchemaVersion, []byte(frigateUnit(cfg)))

	return []File{
		{Path: frigateComposeOutput, Data: composeData},
		{Path: frigateConfigOutput, Data: configData},
		{Path: frigateUnitOutput, Data: unitData},
	}, nil
}

type frigateConfigFile struct {
	MQTT       frigateMQTTConfig                `yaml:"mqtt"`
	Auth       frigateAuthConfig                `yaml:"auth"`
	Telemetry  frigateTelemetryConfig           `yaml:"telemetry"`
	Networking frigateNetworkingConfig          `yaml:"networking"`
	FFmpeg     *frigateFFmpegConfig             `yaml:"ffmpeg,omitempty"`
	Detectors  map[string]frigateDetectorConfig `yaml:"detectors"`
	Database   frigateDatabaseConfig            `yaml:"database"`
	Snapshots  frigateSnapshotsConfig           `yaml:"snapshots"`
	Detect     frigateDetectConfig              `yaml:"detect"`
	Record     frigateRecordConfig              `yaml:"record"`
	Objects    frigateObjectsConfig             `yaml:"objects"`
	Go2RTC     frigateGo2RTCConfig              `yaml:"go2rtc"`
	Cameras    map[string]frigateCameraConfig   `yaml:"cameras"`
}

type frigateGo2RTCConfig struct {
	Streams map[string]string `yaml:"streams"`
}

type frigateMQTTConfig struct {
	Enabled bool `yaml:"enabled"`
}

type frigateAuthConfig struct {
	Enabled            bool `yaml:"enabled"`
	ResetAdminPassword bool `yaml:"reset_admin_password"`
}

type frigateTelemetryConfig struct {
	VersionCheck bool `yaml:"version_check"`
}

type frigateNetworkingConfig struct {
	IPv6   frigateIPv6Config `yaml:"ipv6"`
	Listen frigateListen     `yaml:"listen"`
}

type frigateIPv6Config struct {
	Enabled bool `yaml:"enabled"`
}

type frigateListen struct {
	Internal string `yaml:"internal"`
	External string `yaml:"external"`
}

type frigateFFmpegConfig struct {
	HwaccelArgs string `yaml:"hwaccel_args"`
}

type frigateDetectorConfig struct {
	Type   string `yaml:"type"`
	Device string `yaml:"device,omitempty"`
}

type frigateDatabaseConfig struct {
	Path string `yaml:"path"`
}

type frigateSnapshotsConfig struct {
	Enabled     bool                 `yaml:"enabled"`
	Timestamp   bool                 `yaml:"timestamp"`
	BoundingBox bool                 `yaml:"bounding_box"`
	Quality     int                  `yaml:"quality"`
	Retain      frigateRetainDefault `yaml:"retain"`
}

type frigateRetainDefault struct {
	Default int `yaml:"default"`
}

type frigateDetectConfig struct {
	Enabled bool `yaml:"enabled"`
}

type frigateRecordConfig struct {
	Enabled    bool                      `yaml:"enabled"`
	Continuous frigateRecordRetainConfig `yaml:"continuous"`
	Motion     frigateRecordRetainConfig `yaml:"motion"`
	Alerts     frigateEventRetainConfig  `yaml:"alerts"`
	Detections frigateEventRetainConfig  `yaml:"detections"`
}

type frigateRecordRetainConfig struct {
	Days int `yaml:"days"`
}

type frigateEventRetainConfig struct {
	Retain      frigateRecordRetainConfig `yaml:"retain"`
	PreCapture  int                       `yaml:"pre_capture"`
	PostCapture int                       `yaml:"post_capture"`
}

type frigateObjectsConfig struct {
	Track []string `yaml:"track"`
}

type frigateCameraConfig struct {
	Enabled bool                    `yaml:"enabled"`
	Live    frigateCameraLiveConfig `yaml:"live"`
	FFmpeg  frigateCameraFFmpeg     `yaml:"ffmpeg"`
	Detect  frigateCameraDetect     `yaml:"detect"`
}

type frigateCameraLiveConfig struct {
	Streams map[string]string `yaml:"streams"`
}

type frigateCameraFFmpeg struct {
	Inputs []frigateCameraInput `yaml:"inputs"`
}

type frigateCameraInput struct {
	Path  string   `yaml:"path"`
	Roles []string `yaml:"roles"`
}

type frigateCameraDetect struct {
	Enabled bool `yaml:"enabled"`
	FPS     int  `yaml:"fps"`
}

func frigateConfigDocument(cfg *config.Config, defaults *frigateDefaults, detector frigateDetectorDefaults, hardwareDevice string, decode frigateDecodeDefaults) (frigateConfigFile, error) {
	retentionDays := cfg.Storage.Recording.RetentionDays
	// Continuous mode keeps today's 24/7 recording. Events mode sets both
	// continuous and motion retention to zero and keeps alert and detection
	// event recordings for the retention window instead.
	continuousDays := 0
	motionDays := 0
	if !cfg.Recording.Events() {
		continuousDays = retentionDays
		motionDays = retentionDays
	}
	document := frigateConfigFile{
		MQTT: frigateMQTTConfig{Enabled: defaults.Config.MQTTEnabled},
		Auth: frigateAuthConfig{
			Enabled:            defaults.Config.AuthEnabled,
			ResetAdminPassword: defaults.Config.AuthResetAdminPassword,
		},
		Telemetry: frigateTelemetryConfig{VersionCheck: defaults.Config.TelemetryVersionCheck},
		Networking: frigateNetworkingConfig{
			IPv6: frigateIPv6Config{Enabled: defaults.Config.IPv6Enabled},
			Listen: frigateListen{
				Internal: defaults.Config.Listen.Internal,
				External: defaults.Config.Listen.External,
			},
		},
		Detectors: map[string]frigateDetectorConfig{
			detector.Name: {
				Type:   detector.Type,
				Device: frigateDetectorDevice(detector, hardwareDevice),
			},
		},
		Database: frigateDatabaseConfig{Path: defaults.Config.DatabasePath},
		Snapshots: frigateSnapshotsConfig{
			Enabled:     defaults.Config.Snapshots.Enabled,
			Timestamp:   defaults.Config.Snapshots.Timestamp,
			BoundingBox: defaults.Config.Snapshots.BoundingBox,
			Quality:     defaults.Config.Snapshots.Quality,
			Retain:      frigateRetainDefault{Default: retentionDays},
		},
		Detect: frigateDetectConfig{Enabled: cfg.Detection.Enabled},
		Record: frigateRecordConfig{
			Enabled:    true,
			Continuous: frigateRecordRetainConfig{Days: continuousDays},
			Motion:     frigateRecordRetainConfig{Days: motionDays},
			Alerts: frigateEventRetainConfig{
				Retain:      frigateRecordRetainConfig{Days: retentionDays},
				PreCapture:  cfg.Recording.PreCaptureSeconds,
				PostCapture: cfg.Recording.PostCaptureSeconds,
			},
			Detections: frigateEventRetainConfig{
				Retain:      frigateRecordRetainConfig{Days: retentionDays},
				PreCapture:  cfg.Recording.PreCaptureSeconds,
				PostCapture: cfg.Recording.PostCaptureSeconds,
			},
		},
		Objects: frigateObjectsConfig{Track: cfg.Detection.ObjectsValue()},
		Go2RTC:  frigateGo2RTCConfig{Streams: make(map[string]string, len(cfg.Cameras)*len(livestream.Profiles()))},
		Cameras: make(map[string]frigateCameraConfig, len(cfg.Cameras)),
	}
	if decode.HwaccelArgs != "" {
		document.FFmpeg = &frigateFFmpegConfig{HwaccelArgs: decode.HwaccelArgs}
	}
	for _, camera := range cfg.Cameras {
		liveStreams := make(map[string]string, len(livestream.Profiles()))
		for _, stream := range LiveStreams(camera) {
			// The renderer owns the go2rtc stream names. Both keys are always
			// emitted; a camera without profiles points both at the one
			// configured path (ADR 0037).
			document.Go2RTC.Streams[stream.Key] = stream.Source
			liveStreams[livestream.ProfileLabel(stream.Profile)] = stream.Key
		}
		document.Cameras[camera.ID] = frigateCameraConfig{
			Enabled: camera.IsEnabled(),
			Live:    frigateCameraLiveConfig{Streams: liveStreams},
			FFmpeg:  frigateCameraFFmpeg{Inputs: frigateCameraInputs(camera)},
			// The per-camera key overrides the global one in Frigate, so a
			// global detection switch must also turn every camera's key off.
			Detect: frigateCameraDetect{Enabled: camera.IsEnabled() && cfg.Detection.Enabled, FPS: defaults.Config.DetectFPS},
		}
	}
	return document, nil
}

// frigateCameraInputs keeps recording isolated from detection. Frigate 0.18.3
// builds one ffmpeg command per input with all of that input's roles; a shared
// detect+record input decodes the main stream for detection and also copies it
// to the recording segment, so a stalled detect decoder or decode-surface hang
// stalls the record output and wallclock timestamps arrive in bursts. A
// record-only input copies the main stream without decoding it, while the
// detect-only input decodes the distinct sub stream when the camera has one
// and otherwise the main stream. Both paths carry the same placeholder and
// credential rules as the live streams.
func frigateCameraInputs(camera config.Camera) []frigateCameraInput {
	recordPath := cameraRTSPPath(camera)
	detectPath := recordPath
	if hasDistinctSubProfile(camera) {
		detectPath = cameraStreamSource(camera, livestream.ProfileSub)
	}
	return []frigateCameraInput{
		{Path: recordPath, Roles: []string{"record"}},
		{Path: detectPath, Roles: []string{"detect"}},
	}
}

func cameraRTSPPath(camera config.Camera) string {
	return cameraStreamSource(camera, livestream.ProfileMain)
}

// cameraStreamSource is the go2rtc source for one profile. A credentialed
// camera gets the placeholder for that profile, so main and sub keep distinct
// URLs while config.yml carries no value. Without a credential reference the
// profile path is rendered directly and a profile path takes precedence.
func cameraStreamSource(camera config.Camera, profile string) string {
	if placeholder, ok := FrigateStreamPlaceholder(camera, profile); ok {
		return placeholder
	}
	return directRTSPURL(camera, camera.StreamPath(profile))
}

func frigateDetectorDevice(defaults frigateDetectorDefaults, hardwareDevice string) string {
	if hardwareDevice == "" {
		return defaults.Device
	}
	switch defaults.Type {
	case "edgetpu":
		return hardwareDevice
	case "openvino":
		// Frigate expects CPU, GPU, NPU or AUTO. First boot records a DRM
		// render node path, which is evidence for the device but not a valid
		// OpenVINO device name.
		if !strings.HasPrefix(hardwareDevice, "/") && !strings.Contains(hardwareDevice, ":") {
			return hardwareDevice
		}
	}
	return defaults.Device
}

func directRTSPURL(camera config.Camera, path string) string {
	return fmt.Sprintf("rtsp://%s:%d%s", camera.Address, camera.RTSPPortValue(), path)
}

type frigateComposeFile struct {
	Name     string                 `yaml:"name"`
	Services frigateComposeServices `yaml:"services"`
}

type frigateComposeServices struct {
	Frigate frigateComposeService `yaml:"frigate"`
}

type frigateComposeService struct {
	Image         string                `yaml:"image"`
	PullPolicy    string                `yaml:"pull_policy"`
	ContainerName string                `yaml:"container_name"`
	NetworkMode   string                `yaml:"network_mode"`
	Restart       string                `yaml:"restart"`
	ShmSize       string                `yaml:"shm_size"`
	Devices       []string              `yaml:"devices,omitempty"`
	GroupAdd      []string              `yaml:"group_add,omitempty"`
	SecurityOpt   []string              `yaml:"security_opt"`
	Environment   map[string]string     `yaml:"environment,omitempty"`
	EnvFile       []string              `yaml:"env_file,omitempty"`
	Volumes       []any                 `yaml:"volumes"`
	Logging       frigateComposeLogging `yaml:"logging"`
}

type frigateComposeLogging struct {
	Driver  string                   `yaml:"driver"`
	Options frigateComposeLogOptions `yaml:"options"`
}

type frigateComposeLogOptions struct {
	MaxSize string `yaml:"max-size"`
	MaxFile string `yaml:"max-file"`
}

type frigateComposeTmpfs struct {
	Type   string                  `yaml:"type"`
	Target string                  `yaml:"target"`
	Tmpfs  frigateComposeTmpfsSize `yaml:"tmpfs"`
}

type frigateComposeTmpfsSize struct {
	Size int64 `yaml:"size"`
}

func frigateComposeDocument(cfg *config.Config, defaults *frigateDefaults, detector frigateDetectorDefaults, hardwareDevice string, decode frigateDecodeDefaults) (frigateComposeFile, error) {
	devices := append([]string(nil), detector.Devices...)
	devices = appendUnique(devices, decode.Devices...)
	groups := append([]string(nil), detector.Groups...)
	groups = appendUnique(groups, decode.Groups...)
	media := cfg.Storage.Recording.MountPointValue()
	if media == "" {
		media = frigateDefaultMedia
	}

	service := frigateComposeService{
		Image: defaults.Image.reference(),
		// The prewarm unit owns the download. Starting the service uses the
		// local image so an apply never turns into a multi-GB registry wait.
		PullPolicy:    "missing",
		ContainerName: "frigate",
		NetworkMode:   "host",
		Restart:       defaults.Runtime.Restart,
		ShmSize:       defaults.Runtime.ShmSize,
		Devices:       devices,
		GroupAdd:      groups,
		Volumes: []any{
			// Frigate writes model_cache and go2rtc state under /config. The
			// directory is writable and the managed file is mounted read-only
			// inside it so Bittern remains the only writer of config.yml.
			frigateLiveConfigDir + ":/config",
			frigateLiveConfig + ":/config/config.yml:ro",
			media + ":/media/frigate",
			frigateComposeTmpfs{
				Type:   "tmpfs",
				Target: "/tmp/cache",
				Tmpfs:  frigateComposeTmpfsSize{Size: defaults.Runtime.CacheTmpfsSize},
			},
		},
		Environment: map[string]string{
			// Frigate uses TZ for its log timestamps and the local time of its
			// daily maintenance task. The recording tree itself stays UTC.
			// Keeping this equal to identity.timezone means the container, the
			// appliance and the camera overlays name the same zone.
			"TZ": cfg.Identity.Timezone,
		},
		Logging: frigateComposeLogging{
			Driver: defaults.Runtime.Log.Driver,
			Options: frigateComposeLogOptions{
				MaxSize: defaults.Runtime.Log.MaxSize,
				MaxFile: fmt.Sprintf("%d", defaults.Runtime.Log.MaxFile),
			},
		},
	}
	if defaults.Runtime.NoNewPrivileges {
		service.SecurityOpt = []string{"no-new-privileges:true"}
	}
	if len(FrigateCameraSecrets(cfg)) > 0 {
		service.EnvFile = []string{frigateLiveEnv}
	}

	return frigateComposeFile{
		Name:     "bittern-frigate",
		Services: frigateComposeServices{Frigate: service},
	}, nil
}

func appendUnique(values []string, extras ...string) []string {
	for _, extra := range extras {
		seen := false
		for _, value := range values {
			if value == extra {
				seen = true
				break
			}
		}
		if !seen {
			values = append(values, extra)
		}
	}
	return values
}

func frigateUnit(cfg *config.Config) string {
	media := cfg.Storage.Recording.MountPointValue()
	if media == "" {
		media = frigateDefaultMedia
	}
	// The media mount is a hard start gate, not a path-exists condition.
	// systemd creates the mount point directory when a nofail mount fails, so
	// ConditionPathExists=/var/lib/bittern/media would pass on the OS disk and
	// Frigate would record into the root filesystem. RequiresMountsFor orders
	// the unit after the mount, and the ExecStartPre assertion refuses to
	// start unless the path is actually a mount point.
	return fmt.Sprintf(`[Unit]
Description=Bittern Frigate NVR
Documentation=file:///usr/share/doc/bittern/README.md
Requires=docker.service
RequiresMountsFor=%s
After=docker.service network-online.target
Wants=network-online.target
ConditionPathExists=%s
ConditionPathExists=%s

[Service]
Type=oneshot
RemainAfterExit=yes
WorkingDirectory=/var/lib/bittern/compose
ExecStartPre=/usr/bin/mountpoint -q %s
ExecStart=/usr/bin/docker-compose --file %s up --detach --remove-orphans
ExecStop=/usr/bin/docker-compose --file %s down --remove-orphans
TimeoutStartSec=600
TimeoutStopSec=180

[Install]
WantedBy=multi-user.target
`, media, frigateLiveConfig, frigateLiveCompose, media, frigateLiveCompose, frigateLiveCompose)
}

func marshalGenerated(schemaVersion int, value any) ([]byte, error) {
	data, err := yaml.Marshal(value)
	if err != nil {
		return nil, err
	}
	return generated(schemaVersion, data), nil
}
