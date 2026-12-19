package ui

import (
	"errors"
	"net/http"
	"net/netip"
	"strconv"
	"strings"

	"bittern.invalid/agent/internal/apply"
	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/secrets"
	"bittern.invalid/agent/internal/sshkeys"
	"bittern.invalid/agent/internal/wireguard"
)

const (
	configurationWireGuardEnabledField         = "wireguard_enabled"
	configurationWireGuardAddressField         = "wireguard_address"
	configurationWireGuardPeerKeyField         = "wireguard_peer_public_key"
	configurationWireGuardEndpointField        = "wireguard_endpoint"
	configurationWireGuardAllowedIPsField      = "wireguard_allowed_ips"
	configurationWireGuardKeepaliveField       = "wireguard_persistent_keepalive"
	configurationWireGuardPrivateKeyField      = "wireguard_private_key"
	configurationWireGuardRemovePrivateField   = "wireguard_private_key_remove"
	configurationWireGuardPresharedKeyField    = "wireguard_preshared_key"
	configurationWireGuardRemovePresharedField = "wireguard_preshared_key_remove"
	configurationWireGuardPasteField           = "wireguard_paste"
	configurationSSHEnabledField               = "ssh_enabled"
	configurationSSHPublicKeyField             = "ssh_public_key"
)

type configurationWireGuardView struct {
	Enabled             bool
	Address             string
	PeerPublicKey       string
	Endpoint            string
	AllowedIPs          string
	PersistentKeepalive string
	PresharedKey        bool
	PrivateKeySaved     bool
	PresharedKeySaved   bool
}

type configurationSSHView struct {
	Enabled            bool
	HostKeyFingerprint string
	HostKeyAvailable   bool
	Keys               []sshKeyView
}

type sshKeyView struct {
	Fingerprint string
	Type        string
	Comment     string
}

func (h *handler) wireguardSecretsPresent() (privateKey, presharedKey bool) {
	private, preshared, err := secrets.LoadWireGuardKeys(h.secretsPath())
	if err != nil {
		return false, false
	}
	return strings.TrimSpace(private) != "", strings.TrimSpace(preshared) != ""
}

func (h *handler) sshHostKeyFingerprint() string {
	directory := h.sshHostKeyDir
	if strings.TrimSpace(directory) == "" {
		directory = "/etc/ssh"
	}
	fingerprint, err := sshkeys.HostKeyFingerprint(directory)
	if err != nil {
		return ""
	}
	return fingerprint
}

func sshKeyViews(keys []string) []sshKeyView {
	views := make([]sshKeyView, 0, len(keys))
	for _, line := range keys {
		parsed, err := sshkeys.ParsePublicKey(line)
		if err != nil {
			continue
		}
		views = append(views, sshKeyView{
			Fingerprint: parsed.Fingerprint,
			Type:        parsed.Type,
			Comment:     parsed.Comment,
		})
	}
	return views
}

func parseWireGuardAllowedIPs(raw string, cfg *config.Config) ([]string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, ""
	}
	values, err := wireguard.SplitList(raw)
	if err != nil {
		return nil, "Enter allowed IPs as comma-separated CIDR networks, for example 10.8.0.0/24. Default routes are not allowed."
	}
	lanPrefix, lanOK := parseIPv4Prefix(cfg.Network.LAN0.Subnet)
	camPrefix, camOK := parseIPv4Prefix(cfg.Network.CAM0.Address)
	for _, value := range values {
		prefix, err := wireguard.ValidateAllowedIP(value)
		if err != nil {
			return nil, "Enter allowed IPs as comma-separated CIDR networks without host bits or default routes."
		}
		if lanOK && prefix.Overlaps(lanPrefix) {
			return nil, "Allowed IPs must not overlap the house network lan0."
		}
		if camOK && prefix.Overlaps(camPrefix.Masked()) {
			return nil, "Allowed IPs must not overlap the camera network cam0."
		}
	}
	return values, ""
}

func parseIPv4Prefix(value string) (netip.Prefix, bool) {
	prefix, err := netip.ParsePrefix(value)
	if err != nil || !prefix.Addr().Is4() {
		return netip.Prefix{}, false
	}
	return prefix, true
}

func validateWireGuardAddress(value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New("enter the tunnel address with a CIDR prefix, for example 10.8.0.2/32")
	}
	_, err := wireguard.ValidateAddress(value)
	return err
}

func validateWireGuardPublicKey(value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New("enter the peer WireGuard public key")
	}
	if err := wireguard.ValidateKey(value); err != nil {
		return errors.New("enter a WireGuard public key encoded as 32 bytes of base64")
	}
	return nil
}

func validateWireGuardEndpoint(value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New("enter the peer endpoint as host:port")
	}
	if err := wireguard.ValidateEndpoint(value); err != nil {
		return errors.New("enter the endpoint as host:port, for example vpn.example.com:51820")
	}
	return nil
}

func parsePersistentKeepalive(raw string) (*int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 || value > 65535 {
		return nil, errors.New("enter keepalive seconds from 0 to 65535, or leave it blank")
	}
	return &value, nil
}

// ensureRemoteAccessSecrets applies the write-only key update, then verifies
// the enabled tunnel has the keys it needs before appliance.yaml is written.
func ensureRemoteAccessSecrets(cfg *config.Config, secretsPath string, update secrets.WireGuardKeyUpdate) error {
	if cfg == nil {
		return nil
	}
	if update.Changed() {
		if err := secrets.UpdateWireGuardKeys(secretsPath, update); err != nil {
			return err
		}
	}
	if !cfg.RemoteAccess.WireGuard.Enabled {
		return nil
	}
	privateKey, presharedKey, err := secrets.LoadWireGuardKeys(secretsPath)
	if err != nil {
		return errors.New("ui: the WireGuard secrets file could not be read")
	}
	if err := wireguard.ValidateKey(privateKey); err != nil {
		return errors.New("ui: enter the WireGuard private key; no valid private key is saved")
	}
	if cfg.RemoteAccess.WireGuard.PresharedKey {
		if err := wireguard.ValidateKey(presharedKey); err != nil {
			return errors.New("ui: enter the WireGuard preshared key or turn preshared key off")
		}
	}
	return nil
}

// addSSHKey validates and stores one authorized public key through the one
// applier. The apply writes authorized_keys atomically; the next SSH session
// uses the updated list.
func (h *handler) addSSHKey(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.renderError(w, r, "The SSH key did not reach the appliance. Nothing was changed.", true)
		return
	}
	cfg, validationErrors := config.Load(h.configPath())
	if len(validationErrors) != 0 || cfg == nil {
		h.renderError(w, r, "Bittern could not read the saved configuration, so it cannot manage SSH keys. Nothing was changed.", false)
		return
	}
	view := h.configurationView(cfg)
	raw := strings.TrimSpace(r.PostFormValue(configurationSSHPublicKeyField))
	parsed, err := sshkeys.ParsePublicKey(raw)
	if err != nil {
		h.renderConfiguration(w, r, http.StatusUnprocessableEntity, view, map[string]string{configurationSSHPublicKeyField: err.Error()}, "", "")
		return
	}
	next := append([]string(nil), cfg.RemoteAccess.SSH.AuthorizedKeys...)
	if _, summary, err := sshkeys.ParseAuthorizedKeys(next); err == nil {
		for _, fingerprint := range summary.Fingerprints {
			if fingerprint == parsed.Fingerprint {
				message := "That SSH public key is already saved (" + parsed.Fingerprint + ")."
				h.renderConfiguration(w, r, http.StatusUnprocessableEntity, view, map[string]string{configurationSSHPublicKeyField: message}, "", "")
				return
			}
		}
	}
	next = append(next, parsed.Line)
	result, applyErr := h.applyConfiguration(r.Context(), ApplyRequest{
		ConfigPath:     h.configPath(),
		SecretsPath:    h.secretsPath(),
		AuthorizedKeys: &next,
	})
	if applyErr != nil {
		h.renderConfiguration(w, r, http.StatusOK, view, nil, configurationApplyFailureMessage(result, h.configurationApplyRecord().Generation), "")
		return
	}
	h.auditSSHKey("add", parsed, r)
	http.Redirect(w, r, BasePath+"/configuration?flash=ssh-key-added", http.StatusSeeOther)
}

// removeSSHKey removes one authorized key by fingerprint through the one
// applier. authorized_keys is rewritten atomically so new sessions are
// blocked immediately; existing sessions are untouched.
func (h *handler) removeSSHKey(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.renderError(w, r, "The SSH key change did not reach the appliance. Nothing was changed.", true)
		return
	}
	cfg, validationErrors := config.Load(h.configPath())
	if len(validationErrors) != 0 || cfg == nil {
		h.renderError(w, r, "Bittern could not read the saved configuration, so it cannot manage SSH keys. Nothing was changed.", false)
		return
	}
	view := h.configurationView(cfg)
	fingerprint := strings.TrimSpace(r.PostFormValue("fingerprint"))
	next := make([]string, 0, len(cfg.RemoteAccess.SSH.AuthorizedKeys))
	var removed *sshkeys.PublicKey
	for _, line := range cfg.RemoteAccess.SSH.AuthorizedKeys {
		parsed, err := sshkeys.ParsePublicKey(line)
		if err != nil {
			continue
		}
		if parsed.Fingerprint == fingerprint {
			copy := parsed
			removed = &copy
			continue
		}
		next = append(next, parsed.Line)
	}
	if removed == nil {
		message := "That SSH key is no longer saved."
		h.renderConfiguration(w, r, http.StatusUnprocessableEntity, view, map[string]string{configurationSSHPublicKeyField: message}, "", "")
		return
	}
	result, applyErr := h.applyConfiguration(r.Context(), ApplyRequest{
		ConfigPath:     h.configPath(),
		SecretsPath:    h.secretsPath(),
		AuthorizedKeys: &next,
	})
	if applyErr != nil {
		h.renderConfiguration(w, r, http.StatusOK, view, nil, configurationApplyFailureMessage(result, h.configurationApplyRecord().Generation), "")
		return
	}
	h.auditSSHKey("remove", *removed, r)
	http.Redirect(w, r, BasePath+"/configuration?flash=ssh-key-removed", http.StatusSeeOther)
}

func (h *handler) auditSSHKey(action string, key sshkeys.PublicKey, _ *http.Request) {
	path := h.stateRootPath() + "/ssh/audit.log"
	_ = sshkeys.AppendAudit(path, action, key, h.now())
}

func configurationApplyFailureMessage(result apply.Result, previousGeneration int) string {
	step := configurationFailureStep(configurationResultStep(result))
	message := "The configuration was not applied. The failing step was " + step + ". The previous configuration is still running"
	if result.PreviousGeneration > 0 {
		previousGeneration = result.PreviousGeneration
	}
	if previousGeneration > 0 {
		message += " (generation " + strconv.Itoa(previousGeneration) + ")"
	}
	message += ". Check status, then apply again."
	return message
}
