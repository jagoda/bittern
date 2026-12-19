package secrets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const (
	testWGPrivateKey = "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE="
	testWGPreshared  = "AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM="
)

func TestUpdateWireGuardKeysPreservesUnrelatedSecretsAndMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.yaml")
	initial := `# keep this comment
schema_version: 1
identity:
  id: test
admin_password: admin-secret
tls:
  private_key_pem: key
cameras:
  front_door:
    username: viewer
    password: camera-secret
`
	if err := os.WriteFile(path, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := UpdateWireGuardKeys(path, WireGuardKeyUpdate{
		PrivateKey:   testWGPrivateKey,
		PresharedKey: testWGPreshared,
	}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}
	private, preshared, err := LoadWireGuardKeys(path)
	if err != nil {
		t.Fatal(err)
	}
	if private != testWGPrivateKey || preshared != testWGPreshared {
		t.Fatal("WireGuard keys did not round trip")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "camera-secret") || !strings.Contains(string(data), "# keep this comment") {
		t.Fatalf("unrelated secrets or comment were not preserved:\n%s", data)
	}
	document, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	values := strings.Join(document.Values(), "\n")
	if !strings.Contains(values, testWGPrivateKey) || !strings.Contains(values, testWGPreshared) {
		t.Fatal("Document.Values did not include WireGuard secret values")
	}

	// Blank updates keep the saved keys; explicit removal deletes only the
	// selected key and prunes the empty mapping.
	if err := UpdateWireGuardKeys(path, WireGuardKeyUpdate{}); err != nil {
		t.Fatal(err)
	}
	if private, preshared, _ = LoadWireGuardKeys(path); private != testWGPrivateKey || preshared != testWGPreshared {
		t.Fatal("empty update changed saved keys")
	}
	if err := UpdateWireGuardKeys(path, WireGuardKeyUpdate{RemovePresharedKey: true}); err != nil {
		t.Fatal(err)
	}
	if private, preshared, _ = LoadWireGuardKeys(path); private != testWGPrivateKey || preshared != "" {
		t.Fatal("preshared removal did not keep the private key")
	}
	if err := UpdateWireGuardKeys(path, WireGuardKeyUpdate{RemovePrivateKey: true}); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	var parsed map[string]any
	if err := yaml.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	if _, exists := parsed["remote_access"]; exists {
		t.Fatalf("empty remote_access mapping was left behind:\n%s", data)
	}
	if _, exists := parsed["cameras"]; !exists {
		t.Fatal("camera secrets were lost")
	}
}

func TestUpdateWireGuardKeysRejectsInvalidKeysWithoutEcho(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.yaml")
	if err := os.WriteFile(path, []byte("schema_version: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bad := "not-a-wireguard-key"
	err := UpdateWireGuardKeys(path, WireGuardKeyUpdate{PrivateKey: bad})
	if err == nil {
		t.Fatal("invalid key accepted")
	}
	if strings.Contains(err.Error(), bad) {
		t.Fatal("error echoed the invalid key value")
	}
}
