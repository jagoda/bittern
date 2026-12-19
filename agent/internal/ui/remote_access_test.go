package ui

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bittern.invalid/agent/internal/apply"
	"bittern.invalid/agent/internal/auth"
	"bittern.invalid/agent/internal/config"
	secretstore "bittern.invalid/agent/internal/secrets"
	"bittern.invalid/agent/internal/sshkeys"
)

const (
	uiWGPrivateKey  = "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE="
	uiWGPreshared   = "AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM="
	uiWGPeerKey     = "AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI="
	uiWGPrivateKey2 = "BAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQ="
	uiSSHPublicKey  = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8g owner@test"
	uiSSHPublicKey2 = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA second@test"
)

func remoteAccessValues() url.Values {
	values := baseConfigurationValues()
	values.Set("wireguard_enabled", "on")
	values.Set("wireguard_address", "10.8.0.2/32")
	values.Set("wireguard_peer_public_key", uiWGPeerKey)
	values.Set("wireguard_endpoint", "vpn.example.com:51820")
	values.Set("wireguard_allowed_ips", "10.8.0.0/24")
	values.Set("wireguard_persistent_keepalive", "25")
	values.Set("wireguard_private_key", uiWGPrivateKey)
	values.Set("wireguard_preshared_key", uiWGPreshared)
	values.Set("ssh_enabled", "on")
	return values
}

func writeRemoteAccessFixture(t *testing.T, enabled bool, authorizedKeys []string) (string, string) {
	t.Helper()
	configPath := filepath.Join(t.TempDir(), "appliance.yaml")
	document := configurationFixture
	document = strings.Replace(document, "schema_version: 5", "schema_version: 6", 1)
	remote := "remote_access:\n  wireguard:\n    enabled: false\n  ssh:\n    enabled: false\n    authorized_keys: []\n"
	if enabled {
		if len(authorizedKeys) == 0 {
			remote = "remote_access:\n  wireguard:\n    enabled: false\n  ssh:\n    enabled: false\n    authorized_keys: []\n"
		} else {
			remote = "remote_access:\n  wireguard:\n    enabled: false\n  ssh:\n    enabled: false\n    authorized_keys:\n"
			for _, key := range authorizedKeys {
				remote += "      - \"" + key + "\"\n"
			}
		}
	}
	if !contains(document, "remote_access:") {
		document = strings.Replace(document, "\nupdates:\n", "\n"+remote+"\nupdates:\n", 1)
	}
	if err := os.WriteFile(configPath, []byte(document), 0o644); err != nil {
		t.Fatal(err)
	}
	secretsPath := filepath.Join(t.TempDir(), "secrets.yaml")
	return configPath, secretsPath
}

func contains(value, substring string) bool { return strings.Contains(value, substring) }

func TestConfigurationRendersRemoteAccessWithoutEchoingSecrets(t *testing.T) {
	configPath, secretsPath := writeRemoteAccessFixture(t, true, []string{uiSSHPublicKey})
	if err := secretstore.UpdateWireGuardKeys(secretsPath, secretstore.WireGuardKeyUpdate{
		PrivateKey:   uiWGPrivateKey,
		PresharedKey: uiWGPreshared,
	}); err != nil {
		t.Fatal(err)
	}
	hostKeyDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostKeyDir, "ssh_host_ed25519_key.pub"), []byte(uiSSHPublicKey+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	server, client := newTestServer(t, Options{
		ConfigPath:    configPath,
		SecretsPath:   secretsPath,
		SSHHostKeyDir: hostKeyDir,
	})
	statusCode, body := getPage(t, client, server.URL+"/ui/configuration")
	if statusCode != http.StatusOK {
		t.Fatalf("configuration status = %d\n%s", statusCode, body)
	}
	assertContains(t, body,
		`id="wireguard_enabled" name="wireguard_enabled" type="checkbox" value="on"`,
		`id="wireguard_address"`,
		`id="wireguard_peer_public_key"`,
		`id="wireguard_endpoint"`,
		`id="wireguard_allowed_ips"`,
		`id="wireguard_persistent_keepalive"`,
		`id="wireguard_private_key" name="wireguard_private_key" type="password" value=""`,
		`id="wireguard_preshared_key" name="wireguard_preshared_key" type="password" value=""`,
		`A private key is saved`,
		`A preshared key is saved`,
		`data-ssh-key-fingerprint="SHA256:mKqU`,
		`data-ssh-host-key-fingerprint="SHA256:mKqU`,
		`owner@test`,
		`id="ssh_enabled"`,
		`action="/ui/configuration/ssh-keys"`,
		`action="/ui/configuration/ssh-keys/remove"`,
	)
	for _, secret := range []string{uiWGPrivateKey, uiWGPreshared} {
		if strings.Contains(body, secret) {
			t.Fatalf("configuration page echoed a WireGuard secret %q", secret)
		}
	}
}

func TestConfigurationRemoteAccessStructuredSubmitKeepsSecretsWriteOnly(t *testing.T) {
	configPath, secretsPath := writeRemoteAccessFixture(t, true, []string{uiSSHPublicKey})
	var applied *config.Config
	applier := AgentApplier{applyFn: func(cfg *config.Config, _ apply.Options) (apply.Result, error) {
		applied = cfg
		return apply.Result{Status: apply.StatusApplied, Generation: 4}, nil
	}}
	server, client := newTestServer(t, Options{
		Applier:     applier,
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
	})
	values := remoteAccessValues()
	statusCode, body := postPage(t, client, server.URL+"/ui/configuration", values)
	if statusCode != http.StatusOK {
		t.Fatalf("configuration status = %d\n%s", statusCode, body)
	}
	assertContains(t, body, "Configuration applied.")
	if applied == nil {
		t.Fatal("apply was not called")
	}
	if !applied.RemoteAccess.WireGuard.Enabled || applied.RemoteAccess.WireGuard.AddressValue() != "10.8.0.2/32" ||
		applied.RemoteAccess.WireGuard.PeerPublicKeyValue() != uiWGPeerKey ||
		applied.RemoteAccess.WireGuard.EndpointValue() != "vpn.example.com:51820" ||
		applied.RemoteAccess.WireGuard.PersistentKeepaliveValue() != 25 ||
		!applied.RemoteAccess.WireGuard.PresharedKey || !applied.RemoteAccess.SSH.Enabled {
		t.Fatalf("applied remote access = %+v", applied.RemoteAccess)
	}
	if len(applied.RemoteAccess.SSH.AuthorizedKeys) != 1 || applied.RemoteAccess.SSH.AuthorizedKeys[0] != uiSSHPublicKey {
		t.Fatalf("authorized keys changed: %+v", applied.RemoteAccess.SSH.AuthorizedKeys)
	}
	configData, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{uiWGPrivateKey, uiWGPreshared} {
		if strings.Contains(string(configData), secret) {
			t.Fatalf("appliance.yaml contains WireGuard secret %q", secret)
		}
		if strings.Contains(body, secret) {
			t.Fatalf("response echoed WireGuard secret %q", secret)
		}
	}
	private, preshared, err := secretstore.LoadWireGuardKeys(secretsPath)
	if err != nil {
		t.Fatal(err)
	}
	if private != uiWGPrivateKey || preshared != uiWGPreshared {
		t.Fatal("secrets.yaml did not receive the submitted WireGuard keys")
	}
	info, err := os.Stat(secretsPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("secrets.yaml mode = %o, want 600", info.Mode().Perm())
	}

	// Blank secret fields keep the saved keys; explicit rotation updates only
	// the private key; explicit removal clears both when disabled.
	values.Set("wireguard_private_key", "")
	values.Set("wireguard_preshared_key", "")
	values.Set("wireguard_allowed_ips", "10.8.0.0/24")
	if statusCode, body = postPage(t, client, server.URL+"/ui/configuration", values); statusCode != http.StatusOK {
		t.Fatalf("keep secrets status = %d\n%s", statusCode, body)
	}
	private, preshared, _ = secretstore.LoadWireGuardKeys(secretsPath)
	if private != uiWGPrivateKey || preshared != uiWGPreshared {
		t.Fatal("blank secret fields changed saved keys")
	}

	values.Set("wireguard_private_key", uiWGPrivateKey2)
	if statusCode, body = postPage(t, client, server.URL+"/ui/configuration", values); statusCode != http.StatusOK {
		t.Fatalf("rotate key status = %d\n%s", statusCode, body)
	}
	private, preshared, _ = secretstore.LoadWireGuardKeys(secretsPath)
	if private != uiWGPrivateKey2 || preshared != uiWGPreshared {
		t.Fatal("rotation did not replace only the private key")
	}
	configData, _ = os.ReadFile(configPath)
	if strings.Contains(string(configData), uiWGPrivateKey2) || strings.Contains(body, uiWGPrivateKey2) {
		t.Fatal("rotated private key leaked")
	}

	values.Del("wireguard_enabled")
	values.Del("ssh_enabled")
	values.Del("wireguard_private_key")
	values.Set("wireguard_private_key_remove", "on")
	values.Set("wireguard_preshared_key_remove", "on")
	if statusCode, body = postPage(t, client, server.URL+"/ui/configuration", values); statusCode != http.StatusOK {
		t.Fatalf("remove keys status = %d\n%s", statusCode, body)
	}
	private, preshared, _ = secretstore.LoadWireGuardKeys(secretsPath)
	if private != "" || preshared != "" {
		t.Fatal("explicit removal left WireGuard keys in secrets.yaml")
	}
}

func TestConfigurationRemoteAccessPasteParserAndRejections(t *testing.T) {
	configPath, secretsPath := writeRemoteAccessFixture(t, false, nil)
	applier := &fakeApplier{}
	server, client := newTestServer(t, Options{
		Applier:     applier,
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
	})
	before, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	paste := `[Interface]
PrivateKey = ` + uiWGPrivateKey + `
Address = 10.9.0.2/32

[Peer]
PublicKey = ` + uiWGPeerKey + `
PresharedKey = ` + uiWGPreshared + `
Endpoint = vpn.example.com:51820
AllowedIPs = 10.9.0.0/24
PersistentKeepalive = 25
`
	values := baseConfigurationValues()
	values.Set("wireguard_enabled", "on")
	values.Set("ssh_enabled", "on")
	values.Set("wireguard_paste", paste)
	statusCode, body := postPage(t, client, server.URL+"/ui/configuration", values)
	if statusCode != http.StatusOK {
		t.Fatalf("paste apply status = %d\n%s", statusCode, body)
	}
	if len(applier.calls) != 1 {
		t.Fatalf("paste apply calls = %d", len(applier.calls))
	}
	call := applier.calls[0]
	if call.RemoteAccess == nil || call.RemoteAccess.WireGuard.AddressValue() != "10.9.0.2/32" ||
		call.WireGuardKeys.PrivateKey != uiWGPrivateKey || call.WireGuardKeys.PresharedKey != uiWGPreshared {
		t.Fatalf("paste did not populate the apply request: %+v", call)
	}
	if strings.Contains(body, uiWGPrivateKey) || strings.Contains(body, uiWGPreshared) {
		t.Fatal("paste response echoed key material")
	}
	after, _ := os.ReadFile(configPath)
	if !bytes.Equal(before, after) {
		t.Fatal("fake applier wrote the config; rejection path should not")
	}

	rejections := []struct {
		name   string
		values url.Values
		want   string
	}{
		{
			name: "unsafe PostUp directive",
			values: func() url.Values {
				v := baseConfigurationValues()
				v.Set("wireguard_paste", strings.Replace(paste, "[Peer]", "PostUp = touch /tmp/pwn\n\n[Peer]", 1))
				return v
			}(),
			want: "PostUp is not supported",
		},
		{
			name: "DNS override",
			values: func() url.Values {
				v := baseConfigurationValues()
				v.Set("wireguard_paste", strings.Replace(paste, "[Peer]", "DNS = 1.1.1.1\n\n[Peer]", 1))
				return v
			}(),
			want: "DNS is not supported",
		},
	}
	for _, testCase := range rejections {
		t.Run(testCase.name, func(t *testing.T) {
			applier.calls = nil
			statusCode, body := postPage(t, client, server.URL+"/ui/configuration", testCase.values)
			if statusCode != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422\n%s", statusCode, body)
			}
			assertContains(t, body, testCase.want)
			if len(applier.calls) != 0 {
				t.Fatal("rejected paste reached the applier")
			}
			if strings.Contains(body, uiWGPrivateKey) || strings.Contains(body, uiWGPreshared) {
				t.Fatal("rejected paste response echoed a key")
			}
		})
	}

	invalid := []struct {
		name   string
		change func(url.Values)
		want   string
	}{
		{"invalid private key", func(v url.Values) { v.Set("wireguard_private_key", "not-a-key") }, "WireGuard private key"},
		{"missing private key", func(v url.Values) { v.Set("wireguard_private_key", "") }, "no private key is saved"},
		{"invalid endpoint", func(v url.Values) { v.Set("wireguard_endpoint", "vpn.example.com:99999") }, "host:port"},
		{"default route", func(v url.Values) { v.Set("wireguard_allowed_ips", "0.0.0.0/0") }, "Default routes"},
		{"camera overlap", func(v url.Values) { v.Set("wireguard_allowed_ips", "10.77.0.0/24") }, "camera network"},
		{"ssh requires wireguard", func(v url.Values) { v.Del("wireguard_enabled") }, "Turn on the WireGuard tunnel"},
	}
	for _, testCase := range invalid {
		t.Run(testCase.name, func(t *testing.T) {
			applier.calls = nil
			values := remoteAccessValues()
			testCase.change(values)
			statusCode, body := postPage(t, client, server.URL+"/ui/configuration", values)
			if statusCode != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422\n%s", statusCode, body)
			}
			assertContains(t, body, testCase.want)
			if len(applier.calls) != 0 {
				t.Fatal("invalid configuration reached the applier")
			}
			if strings.Contains(body, uiWGPrivateKey) || strings.Contains(body, uiWGPreshared) {
				t.Fatal("validation response echoed a key")
			}
		})
	}
}

func TestSSHKeyRoutesAddRemoveImmediateAndAudit(t *testing.T) {
	configPath, secretsPath := writeRemoteAccessFixture(t, true, nil)
	var calls []ApplyRequest
	applier := AgentApplier{applyFn: func(cfg *config.Config, _ apply.Options) (apply.Result, error) {
		// The applier wrote appliance.yaml before apply; record the staged key list.
		calls = append(calls, ApplyRequest{AuthorizedKeys: &cfg.RemoteAccess.SSH.AuthorizedKeys})
		return apply.Result{Status: apply.StatusApplied, Generation: 3}, nil
	}}
	stateRoot := t.TempDir()
	server, client := newTestServer(t, Options{
		Applier:     applier,
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		StateRoot:   stateRoot,
	})
	disableRedirects(client)
	statusCode, header, body := postPageRedirect(t, client, server.URL+"/ui/configuration/ssh-keys", url.Values{
		"ssh_public_key": {uiSSHPublicKey},
	})
	if statusCode != http.StatusSeeOther || header.Get("Location") != BasePath+"/configuration?flash=ssh-key-added" {
		t.Fatalf("add key = %d %q\n%s", statusCode, header.Get("Location"), body)
	}
	cfg, errs := config.Load(configPath)
	if len(errs) != 0 {
		t.Fatalf("config after add invalid: %v", errs)
	}
	if len(cfg.RemoteAccess.SSH.AuthorizedKeys) != 1 || cfg.RemoteAccess.SSH.AuthorizedKeys[0] != uiSSHPublicKey {
		t.Fatalf("authorized keys after add = %+v", cfg.RemoteAccess.SSH.AuthorizedKeys)
	}
	if len(calls) != 1 || calls[0].AuthorizedKeys == nil || len(*calls[0].AuthorizedKeys) != 1 {
		t.Fatalf("add apply calls = %+v", calls)
	}
	fingerprint, err := sshkeys.FingerprintFromLine(uiSSHPublicKey)
	if err != nil {
		t.Fatal(err)
	}
	audit, err := os.ReadFile(filepath.Join(stateRoot, "ssh", "audit.log"))
	if err != nil {
		t.Fatalf("audit log: %v", err)
	}
	if !strings.Contains(string(audit), `"action":"add"`) || !strings.Contains(string(audit), fingerprint) {
		t.Fatalf("audit log = %s", audit)
	}
	if strings.Contains(string(audit), strings.Fields(uiSSHPublicKey)[1]) {
		t.Fatal("audit log contains raw key blob")
	}

	// Rejected keys: options, duplicate, malformed, and missing fingerprint.
	for _, tc := range []struct {
		name string
		path string
		form url.Values
	}{
		{"options", "/ui/configuration/ssh-keys", url.Values{"ssh_public_key": {"command=\"id\" " + uiSSHPublicKey}}},
		{"duplicate", "/ui/configuration/ssh-keys", url.Values{"ssh_public_key": {uiSSHPublicKey}}},
		{"malformed", "/ui/configuration/ssh-keys", url.Values{"ssh_public_key": {"ssh-ed25519 not-base64"}}},
		{"missing fingerprint", "/ui/configuration/ssh-keys/remove", url.Values{"fingerprint": {"SHA256:missing"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			beforeCalls := len(calls)
			statusCode, _, body := postPageRedirect(t, client, server.URL+tc.path, tc.form)
			if statusCode != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422\n%s", statusCode, body)
			}
			if len(calls) != beforeCalls {
				t.Fatal("rejected key mutation reached the applier")
			}
		})
	}

	calls = nil
	statusCode, header, body = postPageRedirect(t, client, server.URL+"/ui/configuration/ssh-keys/remove", url.Values{
		"fingerprint": {fingerprint},
	})
	if statusCode != http.StatusSeeOther || header.Get("Location") != BasePath+"/configuration?flash=ssh-key-removed" {
		t.Fatalf("remove key = %d %q\n%s", statusCode, header.Get("Location"), body)
	}
	cfg, errs = config.Load(configPath)
	if len(errs) != 0 {
		t.Fatalf("config after remove invalid: %v", errs)
	}
	if len(cfg.RemoteAccess.SSH.AuthorizedKeys) != 0 {
		t.Fatalf("authorized keys after remove = %+v", cfg.RemoteAccess.SSH.AuthorizedKeys)
	}
	if len(calls) != 1 || calls[0].AuthorizedKeys == nil || len(*calls[0].AuthorizedKeys) != 0 {
		t.Fatalf("remove apply calls = %+v", calls)
	}
}

func requestPageRedirect(t *testing.T, client *http.Client, method, target string, values url.Values) (int, http.Header, string) {
	t.Helper()
	var response *http.Response
	var err error
	if method == http.MethodPost {
		response, err = client.PostForm(target, values)
	} else {
		response, err = client.Get(target)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var buffer bytes.Buffer
	_, _ = buffer.ReadFrom(response.Body)
	return response.StatusCode, response.Header, buffer.String()
}

func postPageRedirect(t *testing.T, client *http.Client, target string, values url.Values) (int, http.Header, string) {
	t.Helper()
	response, err := client.PostForm(target, values)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var buffer bytes.Buffer
	_, _ = buffer.ReadFrom(response.Body)
	return response.StatusCode, response.Header, buffer.String()
}

func TestSSHKeyRoutesRequireAuthAndCSRFAndKioskDeniesThem(t *testing.T) {
	server := newKioskTestServer(t, kioskTestOptions{cameras: 1, setupComplete: true})
	disableClientRedirects(server.webCli)
	disableClientRedirects(server.kiCli)

	// Web route before sign-in redirects to login.
	status, header, body := server.getWeb(t, "/ui/configuration/ssh-keys", nil)
	if status != http.StatusSeeOther || !strings.HasPrefix(header.Get("Location"), BasePath+"/login") {
		t.Fatalf("unauthenticated web key route = %d %q\n%s", status, header.Get("Location"), body)
	}
	// Unauthenticated kiosk viewer is denied the configuration page and every
	// key mutation before the handler.
	for _, item := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/ui/configuration"},
		{http.MethodPost, "/ui/configuration/ssh-keys"},
		{http.MethodPost, "/ui/configuration/ssh-keys/remove"},
	} {
		var status int
		var header http.Header
		if item.method == http.MethodGet {
			status, header, _ = server.getKiosk(t, item.path, nil)
		} else {
			status, header, _ = server.postKiosk(t, item.path, url.Values{"ssh_public_key": {uiSSHPublicKey}}, nil)
		}
		if status != http.StatusSeeOther || header.Get("Location") != BasePath+"/live" {
			t.Fatalf("kiosk viewer %s %s = %d %q, want /ui/live", item.method, item.path, status, header.Get("Location"))
		}
	}

	// Sign in on the web surface and verify CSRF applies to the key routes.
	status, body = requestPage(t, server.webCli, http.MethodGet, server.web.URL+"/ui/login", nil)
	if status != http.StatusOK {
		t.Fatalf("login page = %d\n%s", status, body)
	}
	status, header, body = postPageRedirect(t, server.webCli, server.web.URL+"/ui/login", url.Values{
		auth.CSRFFormField: {csrfFromPage(t, body)},
		"username":         {auth.AdministratorUsername},
		"password":         {testPassword},
	})
	if status != http.StatusSeeOther {
		t.Fatalf("web login = %d %q\n%s", status, header.Get("Location"), body)
	}
	server.webCli.CheckRedirect = nil
	status, body = requestPage(t, server.webCli, http.MethodGet, server.web.URL+"/ui/configuration", nil)
	if status != http.StatusOK {
		t.Fatalf("authenticated configuration = %d\n%s", status, body)
	}
	status, body = requestPage(t, server.webCli, http.MethodPost, server.web.URL+"/ui/configuration/ssh-keys", url.Values{
		"ssh_public_key": {uiSSHPublicKey},
	})
	if status != http.StatusForbidden {
		t.Fatalf("CSRF-less key add = %d, want 403\n%s", status, body)
	}
}

func TestSSHKeyAdditionWritesAuthorizedKeysAtomicallyThroughApply(t *testing.T) {
	configPath, secretsPath := writeRemoteAccessFixture(t, true, nil)
	stateRoot := filepath.Join(t.TempDir(), "state")
	liveRoot := filepath.Join(t.TempDir(), "live")
	var appliedKeys []string
	applier := AgentApplier{applyFn: func(cfg *config.Config, _ apply.Options) (apply.Result, error) {
		appliedKeys = append([]string(nil), cfg.RemoteAccess.SSH.AuthorizedKeys...)
		data, err := renderAuthorizedKeysBytes(cfg.RemoteAccess.SSH.AuthorizedKeys)
		if err != nil {
			return apply.Result{}, err
		}
		target := filepath.Join(liveRoot, "etc/bittern/ssh/authorized_keys")
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return apply.Result{}, err
		}
		return apply.Result{Status: apply.StatusApplied, Generation: 1}, os.WriteFile(target, data, 0o644)
	}}
	server, client := newTestServer(t, Options{
		Applier:     applier,
		ConfigPath:  configPath,
		SecretsPath: secretsPath,
		StateRoot:   stateRoot,
	})
	disableRedirects(client)
	statusCode, _, body := postPageRedirect(t, client, server.URL+"/ui/configuration/ssh-keys", url.Values{
		"ssh_public_key": {uiSSHPublicKey},
	})
	if statusCode != http.StatusSeeOther {
		t.Fatalf("add key status = %d\n%s", statusCode, body)
	}
	if len(appliedKeys) != 1 {
		t.Fatalf("applied keys = %v", appliedKeys)
	}
	authorized, err := os.ReadFile(filepath.Join(liveRoot, "etc/bittern/ssh/authorized_keys"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(authorized), uiSSHPublicKey) {
		t.Fatalf("authorized_keys = %q", authorized)
	}
}

func renderAuthorizedKeysBytes(keys []string) ([]byte, error) {
	data, _, err := sshkeys.RenderAuthorizedKeys(keys)
	return data, err
}

func TestAgentApplierForcesWireGuardRestartOnKeyRotation(t *testing.T) {
	configPath, secretsPath := writeRemoteAccessFixture(t, false, nil)
	var seen apply.Options
	applier := AgentApplier{applyFn: func(cfg *config.Config, options apply.Options) (apply.Result, error) {
		seen = options
		return apply.Result{Status: apply.StatusApplied, Generation: 1}, nil
	}}
	address := "10.8.0.2/32"
	peer := uiWGPeerKey
	endpoint := "vpn.example.com:51820"
	remote := config.RemoteAccess{
		WireGuard: config.WireGuard{
			Enabled:       true,
			Address:       &address,
			PeerPublicKey: &peer,
			Endpoint:      &endpoint,
			AllowedIPs:    []string{"10.8.0.0/24"},
		},
		SSH: config.SSHAccess{Enabled: false, AuthorizedKeys: []string{}},
	}
	if err := applier.Apply(context.Background(), ApplyRequest{
		ConfigPath:    configPath,
		SecretsPath:   secretsPath,
		RemoteAccess:  &remote,
		WireGuardKeys: secretstore.WireGuardKeyUpdate{PrivateKey: uiWGPrivateKey},
	}); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, unit := range seen.ForceRestartUnits {
		if unit == "bittern-wireguard.service" {
			found = true
		}
	}
	if !found {
		t.Fatalf("WireGuard key rotation did not force a helper restart: %+v", seen.ForceRestartUnits)
	}
}

func TestConfigurationRemoteAccessNoSecretsAreRenderedOrServed(t *testing.T) {
	configPath, secretsPath := writeRemoteAccessFixture(t, true, nil)
	if err := secretstore.UpdateWireGuardKeys(secretsPath, secretstore.WireGuardKeyUpdate{PrivateKey: uiWGPrivateKey, PresharedKey: uiWGPreshared}); err != nil {
		t.Fatal(err)
	}
	applier := &fakeApplier{err: errors.New("secret " + uiWGPrivateKey)}
	server, client := newTestServer(t, Options{Applier: applier, ConfigPath: configPath, SecretsPath: secretsPath})
	statusCode, body := postPage(t, client, server.URL+"/ui/configuration", remoteAccessValues())
	if statusCode != http.StatusOK {
		t.Fatalf("status = %d", statusCode)
	}
	if strings.Contains(body, uiWGPrivateKey) || strings.Contains(body, uiWGPreshared) {
		t.Fatal("error path echoed a WireGuard secret")
	}
}
