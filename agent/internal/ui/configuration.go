package ui

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"bittern.invalid/agent/internal/apply"
	"bittern.invalid/agent/internal/assets"
	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/secrets"
	"bittern.invalid/agent/internal/timezone"
	"bittern.invalid/agent/internal/wireguard"
)

const (
	configurationTimezoneField     = "timezone"
	configurationModeField         = "recording_mode"
	configurationPreField          = "pre_capture_seconds"
	configurationPostField         = "post_capture_seconds"
	configurationRetentionField    = "retention_days"
	configurationAutomaticField    = "automatic"
	configurationDetectionField    = "detection_enabled"
	configurationObjectsField      = "detection_objects"
	configurationKioskEnabledField = "kiosk_enabled"
	configurationKioskField        = "kiosk_idle_timeout"

	configurationMinCaptureSeconds = 0
	configurationMaxCaptureSeconds = 60
	configurationMinRetentionDays  = 1
	configurationMaxRetentionDays  = 3650
)

// configurationCommonObjects is the short list of labels the owner can tick.
// A stored label outside this list keeps its own checkbox, so a configuration
// written by the CLI is never silently dropped by the UI.
var configurationCommonObjects = []string{
	"person", "bicycle", "car", "motorcycle", "bus", "truck", "cat", "dog", "bird",
}

var configurationObjectPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// configurationTimezoneListPath is the checked-in IANA list. The select needs
// the full list, and the file is generated from tzdata by
// agent/scripts/generate-timezones.sh.
const configurationTimezoneListPath = "defaults/timezones.txt"

// configurationTimezones is read once from the embedded defaults. A missing or
// empty file still leaves UTC selectable, so the form cannot render empty.
var configurationTimezones = loadConfigurationTimezones()

func loadConfigurationTimezones() []string {
	data, err := assets.Defaults.ReadFile(configurationTimezoneListPath)
	if err != nil {
		return []string{timezone.Default}
	}
	seen := make(map[string]bool)
	zones := make([]string, 0, 500)
	for _, line := range strings.Split(string(data), "\n") {
		zone := strings.TrimSpace(line)
		if zone == "" || strings.HasPrefix(zone, "#") || seen[zone] {
			continue
		}
		seen[zone] = true
		zones = append(zones, zone)
	}
	if !seen[timezone.Default] {
		zones = append(zones, timezone.Default)
	}
	sort.Strings(zones)
	return zones
}

// configurationView is the template-facing form. The strings keep what the
// owner typed on a rejected submit instead of re-rendering a parsed value.
type configurationView struct {
	Timezone         string
	Mode             string
	PreCapture       string
	PostCapture      string
	Retention        string
	Automatic        bool
	Detection        bool
	Objects          []configurationObjectChoice
	KioskEnabled     bool
	KioskIdleTimeout string
	Zones            []configurationZoneChoice
	WireGuard        configurationWireGuardView
	SSH              configurationSSHView
	Applied          configurationApplyRecord
	SchemaVersion    int
}

type configurationZoneChoice struct {
	Value    string
	Label    string
	Selected bool
}

type configurationObjectChoice struct {
	Value   string
	Label   string
	Checked bool
}

// configurationApplyRecord is the persistent result of the last committed
// apply. It comes from the apply state, never from a one-shot query message.
type configurationApplyRecord struct {
	Known        bool
	Generation   int
	AppliedTime  time.Time
	AppliedAtUTC string
}

// showConfiguration renders the curated document from appliance.yaml and the
// last committed generation from the apply record.
func (h *handler) showConfiguration(w http.ResponseWriter, r *http.Request) {
	cfg, validationErrors := config.Load(h.configPath())
	if len(validationErrors) != 0 || cfg == nil {
		h.renderError(w, r, "Bittern could not read the saved configuration, so it cannot show these settings. Nothing was changed.", false)
		return
	}
	view := h.configurationViewFromConfig(cfg)
	view.Applied = h.configurationApplyRecord()
	view.SchemaVersion = cfg.SchemaVersion
	h.renderConfiguration(w, r, http.StatusOK, view, nil, configurationApplyError(r.URL.Query()), configurationFlash(r.URL.Query().Get("flash")))
}

// submitConfiguration validates the five settings and applies the whole
// curated document through the one applier. Cameras stay nil, so the applier
// keeps the stored inventory rather than replacing it with an empty list.
func (h *handler) submitConfiguration(w http.ResponseWriter, r *http.Request) {
	cfg, validationErrors := config.Load(h.configPath())
	if len(validationErrors) != 0 || cfg == nil {
		h.renderError(w, r, "Bittern could not read the saved configuration, so it cannot apply these settings. Nothing was changed.", false)
		return
	}
	if err := r.ParseForm(); err != nil {
		h.renderError(w, r, "The configuration did not reach the appliance. Nothing was changed.", true)
		return
	}
	form := configurationFormFromRequest(r)
	values, fieldErrors := h.parseConfigurationForm(r, cfg)
	view := h.configurationViewFromForm(cfg, form)
	view.Applied = h.configurationApplyRecord()
	view.SchemaVersion = cfg.SchemaVersion
	if len(fieldErrors) != 0 {
		h.renderConfiguration(w, r, http.StatusUnprocessableEntity, view, fieldErrors, "", "")
		return
	}
	if h.operations.running() {
		h.renderConfiguration(w, r, http.StatusOK, view, nil, "Bittern is already applying a configuration. Wait for it to finish on the status page, then apply this change again. The previous configuration is still running.", "")
		return
	}

	recording := config.RecordingPolicy{
		Mode:               values.Mode,
		PreCaptureSeconds:  values.PreCapture,
		PostCaptureSeconds: values.PostCapture,
	}
	retention := values.Retention
	management := config.CameraManagement{Automatic: values.Automatic}
	detection := config.Detection{Enabled: values.Detection, Objects: values.Objects}
	kioskEnabled := values.KioskEnabled
	kiosk := config.Kiosk{Enabled: &kioskEnabled, IdleTimeout: values.KioskIdle}
	authorizedKeys := append([]string(nil), cfg.RemoteAccess.SSH.AuthorizedKeys...)
	remoteAccess := config.RemoteAccess{
		WireGuard: values.WireGuard,
		SSH:       config.SSHAccess{Enabled: values.SSHEnabled, AuthorizedKeys: authorizedKeys},
	}
	request := ApplyRequest{
		ConfigPath:       h.configPath(),
		SecretsPath:      h.secretsPath(),
		Timezone:         values.Timezone,
		Recording:        &recording,
		RetentionDays:    &retention,
		CameraManagement: &management,
		Detection:        &detection,
		Kiosk:            &kiosk,
		RemoteAccess:     &remoteAccess,
		WireGuardKeys:    values.WireGuardKeys,
	}
	result, applyErr := h.applyConfiguration(r.Context(), request)
	if applyErr != nil {
		http.Redirect(w, r, configurationFailureDestination(result, view.Applied.Generation), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, BasePath+"/configuration?flash=applied", http.StatusSeeOther)
}

// applyConfiguration keeps the synchronous camera-edit cadence while still
// reading the transaction result when the applier exposes it. The operation
// view is not used here: the apply is the same blocking call the camera edit
// makes, and the result is persisted.
func (h *handler) applyConfiguration(ctx context.Context, request ApplyRequest) (apply.Result, error) {
	if applier, ok := h.applier.(OperationApplier); ok {
		return applier.ApplyWithProgress(ctx, request, nil)
	}
	return apply.Result{}, h.applier.Apply(ctx, request)
}

func (h *handler) renderConfiguration(w http.ResponseWriter, r *http.Request, code int, view configurationView, fieldErrors map[string]string, applyError, notice string) {
	h.render(w, r, code, "configuration", pageData{
		Title:         "Configuration",
		Preview:       h.preview,
		Configuration: view,
		Errors:        fieldErrors,
		ErrorList:     orderedConfigurationErrors(fieldErrors),
		ApplyError:    applyError,
		Notice:        notice,
	})
}

func (h *handler) configurationView(cfg *config.Config) configurationView {
	view := h.configurationViewFromConfig(cfg)
	view.Applied = h.configurationApplyRecord()
	view.SchemaVersion = cfg.SchemaVersion
	return view
}

func (h *handler) configurationViewFromConfig(cfg *config.Config) configurationView {
	keepalive := ""
	if cfg.RemoteAccess.WireGuard.PersistentKeepalive != nil {
		keepalive = strconv.Itoa(*cfg.RemoteAccess.WireGuard.PersistentKeepalive)
	}
	form := configurationFormState{
		Timezone:                     cfg.Identity.Timezone,
		Mode:                         cfg.Recording.ModeValue(),
		PreCapture:                   strconv.Itoa(cfg.Recording.PreCaptureSeconds),
		PostCapture:                  strconv.Itoa(cfg.Recording.PostCaptureSeconds),
		Retention:                    strconv.Itoa(cfg.Storage.Recording.RetentionDays),
		Automatic:                    cfg.CameraManagement.Automatic,
		Detection:                    cfg.Detection.Enabled,
		Objects:                      cfg.Detection.ObjectsValue(),
		KioskEnabled:                 cfg.Kiosk.EnabledValue(),
		KioskIdle:                    cfg.Kiosk.IdleTimeout,
		WireGuardEnabled:             cfg.RemoteAccess.WireGuard.Enabled,
		WireGuardAddress:             cfg.RemoteAccess.WireGuard.AddressValue(),
		WireGuardPeerPublicKey:       cfg.RemoteAccess.WireGuard.PeerPublicKeyValue(),
		WireGuardEndpoint:            cfg.RemoteAccess.WireGuard.EndpointValue(),
		WireGuardAllowedIPs:          strings.Join(cfg.RemoteAccess.WireGuard.AllowedIPs, ", "),
		WireGuardPersistentKeepalive: keepalive,
		SSHEnabled:                   cfg.RemoteAccess.SSH.Enabled,
	}
	if strings.TrimSpace(form.KioskIdle) == "" {
		form.KioskIdle = config.DefaultKioskIdleTimeoutText
	}
	return h.configurationViewFromForm(cfg, form)
}

// configurationFormState is the parsed or stored form with integer values
// already accepted. The page keeps the strings for re-rendering.
type configurationFormState struct {
	Timezone                     string
	Mode                         string
	PreCapture                   string
	PostCapture                  string
	Retention                    string
	Automatic                    bool
	Detection                    bool
	Objects                      []string
	KioskEnabled                 bool
	KioskIdle                    string
	WireGuardEnabled             bool
	WireGuardAddress             string
	WireGuardPeerPublicKey       string
	WireGuardEndpoint            string
	WireGuardAllowedIPs          string
	WireGuardPersistentKeepalive string
	WireGuardPrivateKey          string
	WireGuardRemovePrivateKey    bool
	WireGuardPresharedKey        string
	WireGuardRemovePresharedKey  bool
	WireGuardPaste               string
	SSHEnabled                   bool
}

func (h *handler) configurationViewFromForm(cfg *config.Config, form configurationFormState) configurationView {
	privateSaved, presharedSaved := h.wireguardSecretsPresent()
	view := configurationView{
		Timezone:         form.Timezone,
		Mode:             form.Mode,
		PreCapture:       form.PreCapture,
		PostCapture:      form.PostCapture,
		Retention:        form.Retention,
		Automatic:        form.Automatic,
		Detection:        form.Detection,
		Objects:          configurationObjectChoices(form.Objects),
		KioskEnabled:     form.KioskEnabled,
		KioskIdleTimeout: form.KioskIdle,
		Zones:            configurationZoneChoices(form.Timezone),
		SchemaVersion:    cfg.SchemaVersion,
		WireGuard: configurationWireGuardView{
			Enabled:             form.WireGuardEnabled,
			Address:             form.WireGuardAddress,
			PeerPublicKey:       form.WireGuardPeerPublicKey,
			Endpoint:            form.WireGuardEndpoint,
			AllowedIPs:          form.WireGuardAllowedIPs,
			PersistentKeepalive: form.WireGuardPersistentKeepalive,
			PresharedKey:        cfg.RemoteAccess.WireGuard.PresharedKey,
			PrivateKeySaved:     privateSaved,
			PresharedKeySaved:   presharedSaved,
		},
		SSH: configurationSSHView{
			Enabled:            form.SSHEnabled,
			HostKeyFingerprint: h.sshHostKeyFingerprint(),
			HostKeyAvailable:   h.sshHostKeyFingerprint() != "",
			Keys:               sshKeyViews(cfg.RemoteAccess.SSH.AuthorizedKeys),
		},
	}
	return view
}

// configurationZoneChoices marks the stored zone selected and sorts the full
// list. A stored zone that is valid but outside the checked-in list is kept as
// its own marked option, so opening the form can never replace the value with
// a different zone. A blank stored value selects UTC.
func configurationZoneChoices(current string) []configurationZoneChoice {
	current = strings.TrimSpace(current)
	if current == "" {
		current = timezone.Default
	}
	found := false
	choices := make([]configurationZoneChoice, 0, len(configurationTimezones)+1)
	for _, zone := range configurationTimezones {
		selected := zone == current
		if selected {
			found = true
		}
		choices = append(choices, configurationZoneChoice{
			Value:    zone,
			Label:    zone,
			Selected: selected,
		})
	}
	if !found {
		choices = append(choices, configurationZoneChoice{
			Value:    current,
			Label:    current + " (not in the list)",
			Selected: true,
		})
		sort.SliceStable(choices, func(i, j int) bool {
			return choices[i].Value < choices[j].Value
		})
	}
	return choices
}

func configurationFormFromRequest(r *http.Request) configurationFormState {
	return configurationFormState{
		Timezone:                     strings.TrimSpace(r.PostFormValue(configurationTimezoneField)),
		Mode:                         strings.TrimSpace(r.PostFormValue(configurationModeField)),
		PreCapture:                   strings.TrimSpace(r.PostFormValue(configurationPreField)),
		PostCapture:                  strings.TrimSpace(r.PostFormValue(configurationPostField)),
		Retention:                    strings.TrimSpace(r.PostFormValue(configurationRetentionField)),
		Automatic:                    configurationCheckbox(r, configurationAutomaticField),
		Detection:                    configurationCheckbox(r, configurationDetectionField),
		Objects:                      configurationSubmittedObjects(r),
		KioskEnabled:                 configurationCheckbox(r, configurationKioskEnabledField),
		KioskIdle:                    strings.TrimSpace(r.PostFormValue(configurationKioskField)),
		WireGuardEnabled:             configurationCheckbox(r, configurationWireGuardEnabledField),
		WireGuardAddress:             strings.TrimSpace(r.PostFormValue(configurationWireGuardAddressField)),
		WireGuardPeerPublicKey:       strings.TrimSpace(r.PostFormValue(configurationWireGuardPeerKeyField)),
		WireGuardEndpoint:            strings.TrimSpace(r.PostFormValue(configurationWireGuardEndpointField)),
		WireGuardAllowedIPs:          strings.TrimSpace(r.PostFormValue(configurationWireGuardAllowedIPsField)),
		WireGuardPersistentKeepalive: strings.TrimSpace(r.PostFormValue(configurationWireGuardKeepaliveField)),
		WireGuardPrivateKey:          strings.TrimSpace(r.PostFormValue(configurationWireGuardPrivateKeyField)),
		WireGuardRemovePrivateKey:    configurationCheckbox(r, configurationWireGuardRemovePrivateField),
		WireGuardPresharedKey:        strings.TrimSpace(r.PostFormValue(configurationWireGuardPresharedKeyField)),
		WireGuardRemovePresharedKey:  configurationCheckbox(r, configurationWireGuardRemovePresharedField),
		WireGuardPaste:               r.PostFormValue(configurationWireGuardPasteField),
		SSHEnabled:                   configurationCheckbox(r, configurationSSHEnabledField),
	}
}

func configurationCheckbox(r *http.Request, field string) bool {
	switch strings.TrimSpace(r.PostFormValue(field)) {
	case "on", "true", "1":
		return true
	default:
		return false
	}
}

func configurationSubmittedObjects(r *http.Request) []string {
	raw := r.PostForm[configurationObjectsField]
	seen := make(map[string]bool, len(raw))
	objects := make([]string, 0, len(raw))
	for _, value := range raw {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		objects = append(objects, value)
	}
	return objects
}

func configurationObjectChoices(selected []string) []configurationObjectChoice {
	chosen := make(map[string]bool, len(selected))
	for _, value := range selected {
		chosen[value] = true
	}
	seen := make(map[string]bool, len(configurationCommonObjects)+len(selected))
	choices := make([]configurationObjectChoice, 0, len(configurationCommonObjects)+len(selected))
	add := func(value string) {
		if seen[value] {
			return
		}
		seen[value] = true
		choices = append(choices, configurationObjectChoice{
			Value:   value,
			Label:   configurationObjectLabel(value),
			Checked: chosen[value],
		})
	}
	for _, value := range configurationCommonObjects {
		add(value)
	}
	for _, value := range selected {
		if value != "" {
			add(value)
		}
	}
	return choices
}

func configurationObjectLabel(value string) string {
	if value == "" {
		return ""
	}
	return strings.ToUpper(value[:1]) + value[1:]
}

type configurationValues struct {
	Timezone      string
	Mode          string
	PreCapture    int
	PostCapture   int
	Retention     int
	Automatic     bool
	Detection     bool
	Objects       []string
	KioskEnabled  bool
	KioskIdle     string
	WireGuard     config.WireGuard
	SSHEnabled    bool
	WireGuardKeys secrets.WireGuardKeyUpdate
}

// parseConfigurationForm mirrors schema version 7. It never clamps a value:
// every rejected field keeps what the owner typed and gets its own message.
// Key values are write-only and never included in the returned view or errors.
func (h *handler) parseConfigurationForm(r *http.Request, cfg *config.Config) (configurationValues, map[string]string) {
	form := configurationFormFromRequest(r)
	values := configurationValues{
		Timezone:     form.Timezone,
		Mode:         form.Mode,
		Automatic:    form.Automatic,
		Detection:    form.Detection,
		Objects:      form.Objects,
		KioskEnabled: form.KioskEnabled,
		KioskIdle:    form.KioskIdle,
		SSHEnabled:   form.SSHEnabled,
	}
	fieldErrors := map[string]string{}
	if !timezone.Valid(form.Timezone) {
		fieldErrors[configurationTimezoneField] = "Choose a time zone Bittern knows, for example Europe/Berlin."
	}
	switch form.Mode {
	case "continuous", "events":
	default:
		fieldErrors[configurationModeField] = "Choose Continuous or Events."
	}
	var err error
	if values.PreCapture, err = parseConfigurationInt(form.PreCapture, configurationMinCaptureSeconds, configurationMaxCaptureSeconds); err != nil {
		fieldErrors[configurationPreField] = "Enter a whole number of seconds from 0 to 60."
	}
	if values.PostCapture, err = parseConfigurationInt(form.PostCapture, configurationMinCaptureSeconds, configurationMaxCaptureSeconds); err != nil {
		fieldErrors[configurationPostField] = "Enter a whole number of seconds from 0 to 60."
	}
	if values.Retention, err = parseConfigurationInt(form.Retention, configurationMinRetentionDays, configurationMaxRetentionDays); err != nil {
		fieldErrors[configurationRetentionField] = "Enter a whole number of days from 1 to 3650."
	}
	for _, object := range form.Objects {
		if !configurationObjectPattern.MatchString(object) {
			fieldErrors[configurationObjectsField] = "Choose from the objects Bittern can track."
			break
		}
	}
	if form.Detection && len(form.Objects) == 0 {
		fieldErrors[configurationObjectsField] = "Choose at least one object while detection is on."
	}
	if _, err := config.ParseKioskIdleTimeout(form.KioskIdle); err != nil {
		fieldErrors[configurationKioskField] = "Enter a duration from 1m to 12h, for example 15m or 1h30m."
	}

	values.WireGuard, values.WireGuardKeys, values.SSHEnabled = h.parseRemoteAccessForm(r, cfg, form, fieldErrors)
	return values, fieldErrors
}

func (h *handler) parseRemoteAccessForm(r *http.Request, cfg *config.Config, form configurationFormState, fieldErrors map[string]string) (config.WireGuard, secrets.WireGuardKeyUpdate, bool) {
	privateSaved, presharedSaved := h.wireguardSecretsPresent()
	address := form.WireGuardAddress
	peerKey := form.WireGuardPeerPublicKey
	endpoint := form.WireGuardEndpoint
	allowedRaw := form.WireGuardAllowedIPs
	keepaliveRaw := form.WireGuardPersistentKeepalive
	privateInput := form.WireGuardPrivateKey
	presharedInput := form.WireGuardPresharedKey
	if paste := strings.TrimSpace(form.WireGuardPaste); paste != "" {
		parsed, err := wireguard.ParsePaste(paste)
		if err != nil {
			fieldErrors[configurationWireGuardPasteField] = "The pasted WireGuard configuration was not accepted. " + err.Error()
		} else {
			address = parsed.Address
			peerKey = parsed.PeerPublicKey
			endpoint = parsed.Endpoint
			allowedRaw = strings.Join(parsed.AllowedIPs, ", ")
			keepaliveRaw = strconv.Itoa(parsed.PersistentKeepalive)
			privateInput = parsed.PrivateKey
			presharedInput = parsed.PresharedKey
		}
	}

	wg := config.WireGuard{Enabled: form.WireGuardEnabled}
	if address != "" {
		if err := validateWireGuardAddress(address); err != nil {
			fieldErrors[configurationWireGuardAddressField] = err.Error()
		} else {
			prefix, _ := wireguard.ValidateAddress(address)
			normalized := prefix.String()
			wg.Address = &normalized
		}
	} else if wg.Enabled {
		fieldErrors[configurationWireGuardAddressField] = "Enter the tunnel address with a CIDR prefix, for example 10.8.0.2/32."
	}
	if peerKey != "" {
		if err := validateWireGuardPublicKey(peerKey); err != nil {
			fieldErrors[configurationWireGuardPeerKeyField] = err.Error()
		} else {
			value := peerKey
			wg.PeerPublicKey = &value
		}
	} else if wg.Enabled {
		fieldErrors[configurationWireGuardPeerKeyField] = "Enter the peer WireGuard public key."
	}
	if endpoint != "" {
		if err := validateWireGuardEndpoint(endpoint); err != nil {
			fieldErrors[configurationWireGuardEndpointField] = err.Error()
		} else {
			value := endpoint
			wg.Endpoint = &value
		}
	} else if wg.Enabled {
		fieldErrors[configurationWireGuardEndpointField] = "Enter the peer endpoint as host:port."
	}
	if allowedRaw != "" {
		allowed, message := parseWireGuardAllowedIPs(allowedRaw, cfg)
		if message != "" {
			fieldErrors[configurationWireGuardAllowedIPsField] = message
		} else {
			wg.AllowedIPs = allowed
		}
	} else if wg.Enabled {
		fieldErrors[configurationWireGuardAllowedIPsField] = "Enter at least one allowed CIDR network."
	}
	if keepalive, err := parsePersistentKeepalive(keepaliveRaw); err != nil {
		fieldErrors[configurationWireGuardKeepaliveField] = err.Error()
	} else if keepalive != nil {
		wg.PersistentKeepalive = keepalive
	}

	update := secrets.WireGuardKeyUpdate{}
	if privateInput != "" {
		if err := wireguard.ValidateKey(privateInput); err != nil {
			fieldErrors[configurationWireGuardPrivateKeyField] = "Enter a WireGuard private key encoded as 32 bytes of base64."
		} else if form.WireGuardRemovePrivateKey {
			fieldErrors[configurationWireGuardPrivateKeyField] = "Enter a new private key or remove the saved key, not both."
		} else {
			update.PrivateKey = privateInput
		}
	} else if form.WireGuardRemovePrivateKey {
		if wg.Enabled {
			fieldErrors[configurationWireGuardPrivateKeyField] = "A private key is required while remote access is enabled."
		} else {
			update.RemovePrivateKey = true
		}
	} else if wg.Enabled && !privateSaved {
		fieldErrors[configurationWireGuardPrivateKeyField] = "Enter the WireGuard private key; no private key is saved."
	}

	presharedPresent := cfg.RemoteAccess.WireGuard.PresharedKey && presharedSaved
	if presharedInput != "" {
		if err := wireguard.ValidateKey(presharedInput); err != nil {
			fieldErrors[configurationWireGuardPresharedKeyField] = "Enter a preshared key encoded as 32 bytes of base64, or leave it blank."
		} else if form.WireGuardRemovePresharedKey {
			fieldErrors[configurationWireGuardPresharedKeyField] = "Enter a new preshared key or remove the saved key, not both."
		} else {
			update.PresharedKey = presharedInput
			presharedPresent = true
		}
	} else if form.WireGuardRemovePresharedKey {
		update.RemovePresharedKey = true
		presharedPresent = false
	} else if cfg.RemoteAccess.WireGuard.PresharedKey && !presharedSaved {
		fieldErrors[configurationWireGuardPresharedKeyField] = "The saved preshared key is missing; enter it or choose Remove saved preshared key."
		presharedPresent = true
	}
	wg.PresharedKey = presharedPresent

	sshEnabled := form.SSHEnabled
	if sshEnabled && !wg.Enabled {
		fieldErrors[configurationSSHEnabledField] = "Turn on the WireGuard tunnel before enabling SSH."
	}
	return wg, update, sshEnabled
}

func parseConfigurationInt(raw string, minimum, maximum int) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, errors.New("empty")
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, err
	}
	if value < minimum || value > maximum {
		return 0, errors.New("out of range")
	}
	return value, nil
}

func orderedConfigurationErrors(validationErrors map[string]string) []fieldError {
	order := []struct {
		field string
		label string
	}{
		{field: configurationTimezoneField, label: "Time zone"},
		{field: configurationModeField, label: "Recording mode"},
		{field: configurationPreField, label: "Pre-capture seconds"},
		{field: configurationPostField, label: "Post-capture seconds"},
		{field: configurationRetentionField, label: "Retention (days)"},
		{field: configurationObjectsField, label: "Tracked objects"},
		{field: configurationKioskEnabledField, label: "Kiosk display"},
		{field: configurationKioskField, label: "Kiosk admin idle timeout"},
		{field: configurationWireGuardAddressField, label: "Tunnel address"},
		{field: configurationWireGuardPeerKeyField, label: "Peer public key"},
		{field: configurationWireGuardEndpointField, label: "Endpoint"},
		{field: configurationWireGuardAllowedIPsField, label: "Allowed IPs"},
		{field: configurationWireGuardKeepaliveField, label: "Persistent keepalive"},
		{field: configurationWireGuardPrivateKeyField, label: "Private key"},
		{field: configurationWireGuardPresharedKeyField, label: "Preshared key"},
		{field: configurationWireGuardPasteField, label: "Pasted WireGuard configuration"},
		{field: configurationSSHEnabledField, label: "SSH through the tunnel"},
		{field: configurationSSHPublicKeyField, label: "SSH public key"},
	}
	result := make([]fieldError, 0, len(validationErrors))
	for _, entry := range order {
		if message := validationErrors[entry.field]; message != "" {
			result = append(result, fieldError{
				Field:   entry.field,
				Label:   entry.label,
				Message: message,
			})
		}
	}
	return result
}

// configurationApplyRecord reads the applied generation and the generation's
// creation time from the apply state. A missing record is Unknown, never a
// blank and never a claim that something was applied.
func (h *handler) configurationApplyRecord() configurationApplyRecord {
	manifest, generation, err := apply.CurrentManifest(h.stateRootPath())
	if err == nil && generation > 0 {
		record := configurationApplyRecord{
			Known:      true,
			Generation: generation,
		}
		if manifest == nil || strings.TrimSpace(manifest.CreatedAt) == "" {
			return record
		}
		created, err := time.Parse(time.RFC3339, manifest.CreatedAt)
		if err != nil {
			return record
		}
		record.AppliedTime = created
		record.AppliedAtUTC = created.UTC().Format(time.RFC3339)
		return record
	}
	// A preview or a device whose generation directory is gone can still have
	// the persisted operation record from the first-run apply.
	operation := h.operations.snapshot()
	if operation == nil || operation.Result == nil {
		return configurationApplyRecord{}
	}
	generation = operation.Result.Generation
	if operation.State != operationStateSucceeded {
		generation = operation.Result.PreviousGeneration
	}
	if generation == 0 || strings.TrimSpace(operation.FinishedAt) == "" {
		return configurationApplyRecord{}
	}
	record := configurationApplyRecord{Known: true, Generation: generation}
	applied, err := time.Parse(time.RFC3339, operation.FinishedAt)
	if err != nil {
		return record
	}
	record.AppliedTime = applied
	record.AppliedAtUTC = applied.UTC().Format(time.RFC3339)
	return record
}

func configurationFlash(code string) string {
	switch code {
	case "applied":
		return "Configuration applied."
	case "ssh-key-added":
		return "SSH public key added."
	case "ssh-key-removed":
		return "SSH public key removed. New sessions with that key are blocked."
	default:
		return ""
	}
}

// configurationApplyError turns the failure into owner copy. The raw error,
// the internal step key, and any path stay out of primary copy.
func configurationApplyError(query url.Values) string {
	if query.Get("apply") != "failed" {
		return ""
	}
	step := configurationFailureStep(query.Get("step"))
	generation := strings.TrimSpace(query.Get("generation"))
	message := "The configuration was not applied. The failing step was " + step + ". The previous configuration is still running"
	if value, err := strconv.Atoi(generation); err == nil && value > 0 {
		message += " (generation " + strconv.Itoa(value) + ")"
	}
	message += ". Check status, then apply again."
	return message
}

func configurationFailureDestination(result apply.Result, previousGeneration int) string {
	values := url.Values{}
	values.Set("apply", "failed")
	if step := configurationResultStep(result); step != "" {
		values.Set("step", step)
	}
	generation := result.PreviousGeneration
	if generation == 0 {
		generation = previousGeneration
	}
	if generation > 0 {
		values.Set("generation", strconv.Itoa(generation))
	}
	return BasePath + "/configuration?" + values.Encode()
}

func configurationResultStep(result apply.Result) string {
	return configurationFailureCode(result.FailingStep)
}

// configurationFailureCode reduces a transaction step key to a short code so a
// raw destination path never reaches the URL or primary copy.
func configurationFailureCode(key string) string {
	switch {
	case key == "":
		return ""
	case key == "generation", key == "image", key == "commit", key == "rollback-commit":
		return key
	case strings.HasPrefix(key, "check:"):
		return "check"
	case strings.HasPrefix(key, "write:"):
		return "write"
	case strings.HasPrefix(key, "remove:"):
		return "remove"
	case strings.HasPrefix(key, "udev-"):
		return "udev"
	case strings.HasPrefix(key, "daemon-reload"):
		return "daemon-reload"
	case key == "stop:bittern-kiosk.service":
		return "kiosk-stop"
	case key == "start:bittern-kiosk.service":
		return "kiosk-start"
	case strings.HasPrefix(key, "stop:"):
		return "stop"
	case strings.HasPrefix(key, "start:"), strings.HasPrefix(key, "restart:"), strings.HasPrefix(key, "enable:"):
		return "start"
	case strings.HasPrefix(key, "disable:"):
		return "disable"
	case strings.HasPrefix(key, "health:"):
		return "health"
	default:
		return "apply"
	}
}

func configurationFailureStep(code string) string {
	switch {
	case code == "":
		return "applying the configuration"
	case code == "generation":
		return "preparing the saved configuration"
	case code == "image":
		return "waiting for the recording software"
	case code == "commit":
		return "finishing the configuration"
	case code == "rollback-commit":
		return "restoring the previous configuration"
	case code == "check":
		return "checking the configuration"
	case code == "write":
		return "saving the configuration"
	case code == "remove":
		return "removing the replaced settings"
	case code == "udev":
		return "refreshing the network connections"
	case code == "daemon-reload":
		return "refreshing the appliance services"
	case code == "stop":
		return "stopping the recording service"
	case code == "start":
		return "starting the recording service"
	case code == "kiosk-stop":
		return "stopping the local kiosk display"
	case code == "kiosk-start":
		return "starting the local kiosk display"
	case code == "disable":
		return "turning off an appliance service"
	case code == "health":
		return "checking the appliance"
	default:
		return "applying the configuration"
	}
}
