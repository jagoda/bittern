package apply

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bittern.invalid/agent/internal/config"
	secretstore "bittern.invalid/agent/internal/secrets"
)

const (
	applyWGPrivateKey = "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE="
	applyWGPreshared  = "AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM="
	applyWGPeerKey    = "AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI="
	applySSHKey       = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8g owner@test"
)

func remoteAccessConfig(t *testing.T, enabled bool, keys []string) *config.Config {
	t.Helper()
	cfg := testConfig(t, "10.77.0.1/24")
	address := "10.8.0.2/32"
	peer := applyWGPeerKey
	endpoint := "vpn.example.com:51820"
	keepalive := 25
	cfg.RemoteAccess.WireGuard = config.WireGuard{
		Enabled:             enabled,
		Address:             &address,
		PeerPublicKey:       &peer,
		Endpoint:            &endpoint,
		AllowedIPs:          []string{"10.8.0.0/24"},
		PersistentKeepalive: &keepalive,
		PresharedKey:        true,
	}
	cfg.RemoteAccess.SSH = config.SSHAccess{Enabled: enabled, AuthorizedKeys: append([]string(nil), keys...)}
	cfg.Recording = config.RecordingPolicy{Mode: "continuous", PreCaptureSeconds: 5, PostCaptureSeconds: 5}
	cfg.CameraManagement = config.CameraManagement{Automatic: true}
	cfg.Detection = config.Detection{Enabled: true, Objects: []string{"person"}}
	cfg.Kiosk = config.Kiosk{IdleTimeout: "15m"}
	return cfg
}

func writeApplyWireGuardSecrets(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secrets.yaml")
	if err := secretstore.UpdateWireGuardKeys(path, secretstore.WireGuardKeyUpdate{
		PrivateKey:   applyWGPrivateKey,
		PresharedKey: applyWGPreshared,
	}); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestApplyWritesTunnelOnlySSHAndAuthorizedKeysAtomically(t *testing.T) {
	cfg := remoteAccessConfig(t, true, []string{applySSHKey})
	secretsPath := writeApplyWireGuardSecrets(t)
	system := newFakeSystem()
	options := testOptions(t, system)
	options.SecretsPath = secretsPath
	result, err := Apply(cfg, options)
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	if result.Status != StatusApplied {
		t.Fatalf("status = %s, want applied", result.Status)
	}
	liveFile := func(relative string) string {
		t.Helper()
		data, ok := system.files[filepath.Join(options.LiveRoot, filepath.FromSlash(relative))]
		if !ok {
			t.Fatalf("live file %s was not written", relative)
		}
		return string(data)
	}
	authorized := liveFile("etc/bittern/ssh/authorized_keys")
	if !strings.Contains(authorized, applySSHKey) {
		t.Fatalf("authorized_keys = %q", authorized)
	}
	mode := system.modes[filepath.Join(options.LiveRoot, "etc/bittern/ssh/authorized_keys")]
	if mode != 0o644 {
		t.Fatalf("authorized_keys mode = %o, want 644", mode)
	}
	sshd := liveFile("etc/ssh/sshd_config.d/00-bittern-remote-access.conf")
	if !strings.Contains(sshd, "ListenAddress 10.8.0.2") || !strings.Contains(sshd, "AllowUsers bittern-admin") {
		t.Fatalf("sshd config = %s", sshd)
	}
	unit := liveFile("etc/systemd/system/bittern-wireguard.service")
	if !strings.Contains(unit, "bittern wireguard up") {
		t.Fatalf("wireguard unit = %s", unit)
	}
	dropin := liveFile("etc/systemd/system/ssh.service.d/bittern-remote-access.conf")
	if !strings.Contains(dropin, "After=bittern-wireguard.service") {
		t.Fatalf("ssh drop-in = %s", dropin)
	}
	nft := liveFile("etc/nftables.conf")
	if !strings.Contains(nft, `iifname "wg0" tcp dport 22 accept`) {
		t.Fatalf("nftables lacks wg0 SSH rule:\n%s", nft)
	}
	// No generated or live file contains a WireGuard secret.
	for path, data := range system.files {
		for _, secret := range []string{applyWGPrivateKey, applyWGPreshared} {
			if strings.Contains(string(data), secret) {
				t.Fatalf("%s contains WireGuard secret material", path)
			}
		}
	}
	// The sshd config check ran, and the units were enabled with the tunnel
	// started before sshd.
	checkedSSH := false
	for _, check := range system.checkRequests {
		if check.Kind == CheckSSH {
			checkedSSH = true
		}
	}
	if !checkedSSH {
		t.Fatal("sshd config check did not run")
	}
	wireguardStart := firstCallContaining(system.calls, "bittern-wireguard.service")
	sshStart := firstCallContaining(system.calls, "ssh.service")
	if wireguardStart < 0 || sshStart < 0 || wireguardStart > sshStart {
		t.Fatalf("unit order wrong (wireguard %d, ssh %d): %v", wireguardStart, sshStart, system.calls)
	}
}

func TestApplyDisablingRemoteAccessStopsSSHAndTearsDownFiles(t *testing.T) {
	cfg := remoteAccessConfig(t, true, []string{applySSHKey})
	secretsPath := writeApplyWireGuardSecrets(t)
	system := newFakeSystem()
	options := testOptions(t, system)
	options.SecretsPath = secretsPath
	if result, err := Apply(cfg, options); err != nil || result.Status != StatusApplied {
		t.Fatalf("first apply = %+v, %v", result, err)
	}
	// Disable both features and remove the authorized key. The next apply must
	// write an empty authorized_keys, remove ssHD and the unit, and stop them.
	disabled := remoteAccessConfig(t, false, nil)
	result, err := Apply(disabled, options)
	if err != nil || result.Status != StatusApplied {
		t.Fatalf("disable apply = %+v, %v", result, err)
	}
	live := filepath.Join(options.LiveRoot, filepath.FromSlash("etc/bittern/ssh/authorized_keys"))
	authorized := string(system.files[live])
	if strings.Contains(authorized, applySSHKey) {
		t.Fatalf("removed SSH key remains in authorized_keys: %q", authorized)
	}
	for _, relative := range []string{"etc/ssh/sshd_config.d/00-bittern-remote-access.conf"} {
		if _, exists := system.files[filepath.Join(options.LiveRoot, filepath.FromSlash(relative))]; exists {
			t.Fatalf("disabled remote access left %s live", relative)
		}
	}
	for _, relative := range []string{
		"etc/systemd/system/bittern-wireguard.service",
		"etc/systemd/system/ssh.service.d/bittern-remote-access.conf",
		"etc/ssh/sshd_config.d/00-bittern-remote-access.conf",
	} {
		if _, exists := system.files[filepath.Join(options.LiveRoot, filepath.FromSlash(relative))]; exists {
			t.Fatalf("disabled remote access left %s live", relative)
		}
	}
	nft := string(system.files[filepath.Join(options.LiveRoot, "etc/nftables.conf")])
	if strings.Contains(nft, `iifname "wg0" tcp dport 22 accept`) {
		t.Fatal("disabled remote access left the wg0 SSH accept rule")
	}
	if callIndex(system.calls, "stop:ssh.service") < 0 || callIndex(system.calls, "disable:ssh.service") < 0 ||
		callIndex(system.calls, "stop:bittern-wireguard.service") < 0 || callIndex(system.calls, "disable:bittern-wireguard.service") < 0 {
		t.Fatalf("disabled remote access did not stop and disable ssh and the tunnel: %v", system.calls)
	}
	if callIndex(system.calls, "stop:ssh.service") > callIndex(system.calls, "stop:bittern-wireguard.service") && callIndex(system.calls, "stop:bittern-wireguard.service") >= 0 {
		t.Fatalf("ssh should stop before wireguard: %v", system.calls)
	}
}

func TestApplyRefusesEnabledWireGuardWithoutSecretsBeforeLiveWrite(t *testing.T) {
	cfg := remoteAccessConfig(t, true, []string{applySSHKey})
	system := newFakeSystem()
	options := testOptions(t, system)
	options.SecretsPath = filepath.Join(t.TempDir(), "missing-secrets.yaml")
	result, err := Apply(cfg, options)
	if err == nil {
		t.Fatal("apply accepted enabled WireGuard without a private key")
	}
	if result.Generation != 0 || len(system.files) != 0 {
		t.Fatalf("failed secret validation touched live state: %+v files=%d", result, len(system.files))
	}
	if strings.Contains(err.Error(), applyWGPrivateKey) || strings.Contains(err.Error(), applyWGPreshared) {
		t.Fatal("error leaked key material")
	}
}

func TestExecSystemSSHCheckUsesSSHDTestWhenAvailable(t *testing.T) {
	binDir := t.TempDir()
	argsFile := filepath.Join(t.TempDir(), "args.txt")
	script := "#!/bin/sh\nprintf '%s' \"$*\" > " + argsFile + "\nexit 0\n"
	if err := os.WriteFile(filepath.Join(binDir, "sshd"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))
	configPath := filepath.Join(t.TempDir(), "sshd_config")
	if err := os.WriteFile(configPath, []byte("Port 22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	system := &ExecSystem{Offline: false, CheckTimeout: 5 * time.Second}
	result := system.RunCheck(Check{Name: "ssh/sshd_config.d/00-bittern-remote-access.conf", Kind: CheckSSH, Path: configPath})
	if result.Status != CheckPassed {
		t.Fatalf("sshd check result = %+v", result)
	}
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(args)) != "-t -f "+configPath {
		t.Fatalf("sshd args = %q", args)
	}
}

func firstCallContaining(calls []string, unit string) int {
	for index, call := range calls {
		if (strings.HasPrefix(call, "start:") || strings.HasPrefix(call, "restart:")) && strings.Contains(call, unit) {
			return index
		}
	}
	return -1
}

func TestApplyRollbackRestoresEnabledRemoteAccessFilesAfterFailedDisable(t *testing.T) {
	cfg := remoteAccessConfig(t, true, []string{applySSHKey})
	disabled := remoteAccessConfig(t, false, nil)
	secretsPath := writeApplyWireGuardSecrets(t)
	system := newFakeSystem()
	options := testOptions(t, system)
	options.SecretsPath = secretsPath
	if result, err := Apply(cfg, options); err != nil || result.Status != StatusApplied {
		t.Fatalf("first apply = %+v, %v", result, err)
	}
	system.failNextProbe = 1
	result, err := Apply(disabled, options)
	if err == nil || result.Status != StatusRolledBack {
		t.Fatalf("failed disable = %+v, %v, want rolled back", result, err)
	}
	for _, relative := range []string{
		"etc/systemd/system/bittern-wireguard.service",
		"etc/systemd/system/ssh.service.d/bittern-remote-access.conf",
		"etc/ssh/sshd_config.d/00-bittern-remote-access.conf",
	} {
		if _, exists := system.files[filepath.Join(options.LiveRoot, filepath.FromSlash(relative))]; !exists {
			t.Fatalf("rollback did not restore %s", relative)
		}
	}
	nft := string(system.files[filepath.Join(options.LiveRoot, "etc/nftables.conf")])
	if !strings.Contains(nft, `iifname "wg0" tcp dport 22 accept`) {
		t.Fatal("rollback did not restore the wg0-only SSH firewall rule")
	}
}

func TestApplyStagedDisableAndRollbackRestoreRemoteAccessFiles(t *testing.T) {
	cfg := remoteAccessConfig(t, true, []string{applySSHKey})
	disabled := remoteAccessConfig(t, false, nil)
	secretsPath := writeApplyWireGuardSecrets(t)
	system := newFakeSystem()
	options := testOptions(t, system)
	options.SecretsPath = secretsPath
	if result, err := Apply(cfg, options); err != nil || result.Status != StatusApplied {
		t.Fatalf("initial apply = %+v, %v", result, err)
	}
	staged, err := ApplyStaged(disabled, options)
	if err != nil {
		t.Fatalf("staged disable failed: %v", err)
	}
	if staged.PreviousGeneration != 1 {
		t.Fatalf("staged previous generation = %d, want 1", staged.PreviousGeneration)
	}
	for _, relative := range []string{
		"etc/systemd/system/bittern-wireguard.service",
		"etc/systemd/system/ssh.service.d/bittern-remote-access.conf",
		"etc/ssh/sshd_config.d/00-bittern-remote-access.conf",
	} {
		if _, exists := system.files[filepath.Join(options.LiveRoot, filepath.FromSlash(relative))]; exists {
			t.Fatalf("staged disable left %s live", relative)
		}
	}
	if _, err := RollbackStaged(options, staged.PreviousGeneration); err != nil {
		t.Fatalf("staged rollback failed: %v", err)
	}
	for _, relative := range []string{
		"etc/systemd/system/bittern-wireguard.service",
		"etc/systemd/system/ssh.service.d/bittern-remote-access.conf",
		"etc/ssh/sshd_config.d/00-bittern-remote-access.conf",
	} {
		if _, exists := system.files[filepath.Join(options.LiveRoot, filepath.FromSlash(relative))]; !exists {
			t.Fatalf("staged rollback did not restore %s", relative)
		}
	}
}
