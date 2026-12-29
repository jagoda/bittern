package sshkeys

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testPublicKey(t *testing.T, comment string) string {
	t.Helper()
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keyType := []byte("ssh-ed25519")
	var blob []byte
	blob = binary.BigEndian.AppendUint32(blob, uint32(len(keyType)))
	blob = append(blob, keyType...)
	blob = binary.BigEndian.AppendUint32(blob, uint32(len(public)))
	blob = append(blob, public...)
	line := "ssh-ed25519 " + base64.StdEncoding.EncodeToString(blob)
	if comment != "" {
		line += " " + comment
	}
	return line
}

func TestParsePublicKeyAndFingerprint(t *testing.T) {
	line := testPublicKey(t, "owner@laptop")
	parsed, err := ParsePublicKey(line)
	if err != nil {
		t.Fatalf("valid key rejected: %v", err)
	}
	if parsed.Type != "ssh-ed25519" || parsed.Comment != "owner@laptop" || !strings.HasPrefix(parsed.Fingerprint, "SHA256:") {
		t.Fatalf("parsed = %+v", parsed)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.Fields(line)[1])
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(decoded)
	want := "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
	if parsed.Fingerprint != want {
		t.Fatalf("fingerprint = %q, want %q", parsed.Fingerprint, want)
	}
	for _, bad := range []string{
		"",
		"command=\"touch /tmp/x\" " + line,
		"from=\"*\" " + line,
		"ssh-dss " + base64.StdEncoding.EncodeToString([]byte("not a key")),
		"ssh-ed25519 " + base64.StdEncoding.EncodeToString([]byte("short")),
		"ssh-ed25519 !!!notbase64!!!",
		strings.TrimSpace(line) + "\nssh-ed25519 AAAA",
	} {
		if _, err := ParsePublicKey(bad); err == nil {
			t.Fatalf("bad key accepted: %q", bad)
		}
	}
}

func TestRenderAuthorizedKeysRejectsDuplicatesAndIsCanonical(t *testing.T) {
	first := testPublicKey(t, "first")
	second := testPublicKey(t, "second")
	content, summary, err := RenderAuthorizedKeys([]string{first, second})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Count != 2 || len(summary.Fingerprints) != 2 {
		t.Fatalf("summary = %+v", summary)
	}
	lines := strings.Split(strings.TrimSpace(string(content)), "\n")
	if len(lines) != 2 || lines[0] != first || lines[1] != second {
		t.Fatalf("content = %q", content)
	}
	// Same key blob with a different comment is a duplicate fingerprint.
	secondKey := strings.Fields(second)
	dup := secondKey[0] + " " + secondKey[1] + " another-comment"
	if _, _, err := RenderAuthorizedKeys([]string{second, dup}); err == nil {
		t.Fatal("duplicate fingerprint was accepted")
	}
	empty, summary, err := RenderAuthorizedKeys(nil)
	if err != nil || len(empty) != 0 || summary.Count != 0 {
		t.Fatalf("empty keys = %q, summary = %+v, err = %v", empty, summary, err)
	}
}

func TestAuditRecordContainsNoKeyMaterial(t *testing.T) {
	line := testPublicKey(t, "owner")
	parsed, err := ParsePublicKey(line)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "ssh", "audit.log")
	if err := AppendAudit(path, "add", parsed, time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"action":"add"`) || !strings.Contains(string(data), `"fingerprint":"SHA256:`) {
		t.Fatalf("audit log = %s", data)
	}
	if strings.Contains(string(data), strings.Fields(line)[1]) {
		t.Fatal("audit log contains the raw public key blob")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("audit mode = %o, want 600", info.Mode().Perm())
	}
}

func TestHostKeyFingerprint(t *testing.T) {
	dir := t.TempDir()
	line := testPublicKey(t, "host")
	if err := os.WriteFile(filepath.Join(dir, "ssh_host_ed25519_key.pub"), []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fingerprint, err := HostKeyFingerprint(dir)
	if err != nil {
		t.Fatal(err)
	}
	want, err := FingerprintFromLine(line)
	if err != nil || fingerprint != want {
		t.Fatalf("fingerprint = %q, want %q (err %v)", fingerprint, want, err)
	}
}

func TestResetClearsAuthorizedKeysAndRegeneratesHostKeys(t *testing.T) {
	dir := t.TempDir()
	authPath := filepath.Join(dir, "ssh", "authorized_keys")
	directory := filepath.Dir(authPath)
	if err := os.MkdirAll(directory, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, []byte(testPublicKey(t, "old")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ClearAuthorizedKeys(authPath); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(authPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 0 {
		t.Fatalf("authorized_keys after reset = %q, want empty", data)
	}
	authInfo, err := os.Stat(authPath)
	if err != nil {
		t.Fatal(err)
	}
	if authInfo.Mode().Perm() != 0o644 {
		t.Fatalf("authorized_keys mode after reset = %o, want 644", authInfo.Mode().Perm())
	}
	directoryInfo, err := os.Stat(directory)
	if err != nil {
		t.Fatal(err)
	}
	if directoryInfo.Mode().Perm() != 0o750 {
		t.Fatalf("authorized_keys directory mode after reset = %o, want 750", directoryInfo.Mode().Perm())
	}

	missing := filepath.Join(dir, "new-ssh", "authorized_keys")
	if err := ClearAuthorizedKeys(missing); err != nil {
		t.Fatal(err)
	}
	missingInfo, err := os.Stat(filepath.Dir(missing))
	if err != nil {
		t.Fatal(err)
	}
	if missingInfo.Mode().Perm() != 0o750 {
		t.Fatalf("new authorized_keys directory mode = %o, want 750", missingInfo.Mode().Perm())
	}
	hostDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(hostDir, "ssh_host_ed25519_key"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hostDir, "ssh_host_ed25519_key.pub"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	called := false
	runner := func(name string, args ...string) error {
		called = name == "ssh-keygen" && len(args) == 1 && args[0] == "-A"
		if _, err := os.Stat(filepath.Join(hostDir, "ssh_host_ed25519_key")); !os.IsNotExist(err) {
			t.Fatalf("old host private key still exists before ssh-keygen")
		}
		return os.WriteFile(filepath.Join(hostDir, "ssh_host_ed25519_key.pub"), []byte(testPublicKey(t, "new")+"\n"), 0o644)
	}
	if err := RegenerateHostKeys(hostDir, runner); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("ssh-keygen -A was not invoked")
	}
	if _, err := os.Stat(filepath.Join(hostDir, "ssh_host_ed25519_key.pub")); err != nil {
		t.Fatal("new host public key is missing")
	}
}
