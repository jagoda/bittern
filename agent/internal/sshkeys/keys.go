// Package sshkeys validates OpenSSH public keys and renders the root-owned
// authorized_keys file for the tunnel-only SSH server. Public keys are public
// data and live in appliance.yaml (remote_access.ssh.authorized_keys) and the
// generated authorized_keys file; private keys and host keys are never written
// here.
package sshkeys

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// PublicKey is one validated OpenSSH public key.
type PublicKey struct {
	Type        string
	Blob        []byte
	Base64      string
	Comment     string
	Fingerprint string
	Line        string
}

// ParsePublicKey validates one OpenSSH authorized_keys-style public key line.
// Options or certificates are rejected: the line must begin with a supported
// key type. Multiple keys, control characters, and unsupported types or key
// lengths are rejected. The error never echoes the input value.
func ParsePublicKey(input string) (PublicKey, error) {
	if input != strings.TrimSpace(input) {
		return PublicKey{}, errors.New("the SSH public key has leading or trailing whitespace")
	}
	if input == "" {
		return PublicKey{}, errors.New("enter an SSH public key")
	}
	if strings.ContainsAny(input, "\r\n\x00") || len(input) > 16384 {
		return PublicKey{}, errors.New("enter exactly one SSH public key on one line")
	}
	for _, r := range input {
		if unicode.IsControl(r) {
			return PublicKey{}, errors.New("the SSH public key contains a control character")
		}
	}
	fields := strings.Fields(input)
	if len(fields) < 2 {
		return PublicKey{}, errors.New("the SSH public key needs a key type and a base64 key")
	}
	keyType := fields[0]
	if strings.Contains(keyType, "=") || strings.Contains(keyType, "\"") || strings.HasPrefix(keyType, "-") {
		return PublicKey{}, errors.New("SSH key options are not allowed; enter only the key type, base64 key, and optional comment")
	}
	if !supportedType(keyType) {
		return PublicKey{}, fmt.Errorf("unsupported SSH key type %q; use ssh-ed25519, ecdsa-sha2-nistp256, ecdsa-sha2-nistp384, ecdsa-sha2-nistp521, or ssh-rsa", keyType)
	}
	encoded := fields[1]
	blob, err := decodeKeyBase64(encoded)
	if err != nil {
		return PublicKey{}, errors.New("the SSH public key is not valid base64")
	}
	if err := validateBlob(keyType, blob); err != nil {
		return PublicKey{}, err
	}
	comment := ""
	if len(fields) > 2 {
		comment = strings.Join(fields[2:], " ")
		if strings.ContainsAny(comment, "\r\n\x00") {
			return PublicKey{}, errors.New("the SSH public key comment contains a control character")
		}
	}
	canonical := base64.StdEncoding.EncodeToString(blob)
	line := keyType + " " + canonical
	if comment != "" {
		line += " " + comment
	}
	return PublicKey{
		Type:        keyType,
		Blob:        blob,
		Base64:      canonical,
		Comment:     comment,
		Fingerprint: Fingerprint(blob),
		Line:        line,
	}, nil
}

// Summary is the validated, fingerprintable view of an authorized key list.
// It contains public fingerprints and key types only, never raw private data.
type Summary struct {
	Count        int         `json:"count"`
	Fingerprints []string    `json:"fingerprints"`
	Keys         []PublicKey `json:"-"`
}

// ParseAuthorizedKeys validates every key, rejects duplicate fingerprints, and
// returns the canonical lines and summary.
func ParseAuthorizedKeys(keys []string) ([]string, Summary, error) {
	lines := make([]string, 0, len(keys))
	summary := Summary{Count: len(keys), Fingerprints: make([]string, 0, len(keys))}
	seen := make(map[string]int, len(keys))
	for index, line := range keys {
		parsed, err := ParsePublicKey(line)
		if err != nil {
			return nil, Summary{}, fmt.Errorf("authorized key %d: %w", index+1, err)
		}
		if first, duplicate := seen[parsed.Fingerprint]; duplicate {
			return nil, Summary{}, fmt.Errorf("authorized key %d duplicates key %d (%s)", index+1, first+1, parsed.Fingerprint)
		}
		seen[parsed.Fingerprint] = index
		lines = append(lines, parsed.Line)
		summary.Fingerprints = append(summary.Fingerprints, parsed.Fingerprint)
		summary.Keys = append(summary.Keys, parsed)
	}
	return lines, summary, nil
}

// RenderAuthorizedKeys returns the exact canonical content for the generated
// authorized_keys file. An empty key list produces an empty file.
func RenderAuthorizedKeys(keys []string) ([]byte, Summary, error) {
	lines, summary, err := ParseAuthorizedKeys(keys)
	if err != nil {
		return nil, Summary{}, err
	}
	var content bytes.Buffer
	for _, line := range lines {
		content.WriteString(line)
		content.WriteByte('\n')
	}
	return content.Bytes(), summary, nil
}

// SummarizeAuthorizedKeys returns the count and fingerprints of a config key
// list without failing the status page on a malformed document. Invalid lines
// are skipped and counted only as configured entries.
func SummarizeAuthorizedKeys(keys []string) Summary {
	summary := Summary{Count: len(keys), Fingerprints: []string{}}
	seen := make(map[string]bool, len(keys))
	for _, line := range keys {
		parsed, err := ParsePublicKey(line)
		if err != nil || seen[parsed.Fingerprint] {
			continue
		}
		seen[parsed.Fingerprint] = true
		summary.Fingerprints = append(summary.Fingerprints, parsed.Fingerprint)
		summary.Keys = append(summary.Keys, parsed)
	}
	return summary
}

// AuditRecord is the non-secret audit record written when the web console
// adds or removes an authorized key.
type AuditRecord struct {
	Time        string `json:"time"`
	Action      string `json:"action"`
	Fingerprint string `json:"fingerprint"`
	Type        string `json:"type"`
	Comment     string `json:"comment,omitempty"`
}

// AppendAudit appends one JSON line to the audit file at mode 0600. It never
// writes the raw public key blob.
func AppendAudit(path, action string, key PublicKey, now time.Time) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	data, err := json.Marshal(AuditRecord{
		Time:        now.UTC().Format(time.RFC3339),
		Action:      action,
		Fingerprint: key.Fingerprint,
		Type:        key.Type,
		Comment:     key.Comment,
	})
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("the SSH key audit log is a symlink")
		}
		if !info.Mode().IsRegular() {
			return errors.New("the SSH key audit log is not a regular file")
		}
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	if _, err := file.Write(data); err != nil {
		return err
	}
	return file.Sync()
}

func supportedType(keyType string) bool {
	switch keyType {
	case "ssh-ed25519", "ssh-rsa", "ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521":
		return true
	default:
		return false
	}
}

func decodeKeyBase64(value string) ([]byte, error) {
	if value == "" || strings.ContainsAny(value, " \t\r\n") {
		return nil, errors.New("empty key")
	}
	if decoded, err := base64.StdEncoding.DecodeString(value); err == nil {
		return decoded, nil
	}
	if decoded, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(value, "=")); err == nil {
		return decoded, nil
	}
	return nil, errors.New("invalid base64")
}

func validateBlob(keyType string, blob []byte) error {
	reader := &wireReader{data: blob}
	wireType, ok := reader.readString()
	if !ok {
		return errors.New("the SSH public key blob is truncated")
	}
	if string(wireType) != keyType {
		return errors.New("the SSH public key type does not match its blob")
	}
	switch keyType {
	case "ssh-ed25519":
		key, ok := reader.readString()
		if !ok || len(key) != ed25519.PublicKeySize {
			return errors.New("an ssh-ed25519 key must contain a 32-byte public key")
		}
		if bytes.Equal(key, make([]byte, ed25519.PublicKeySize)) {
			return errors.New("the SSH public key is all zero")
		}
	case "ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521":
		curveName := map[string]string{
			"ecdsa-sha2-nistp256": "nistp256",
			"ecdsa-sha2-nistp384": "nistp384",
			"ecdsa-sha2-nistp521": "nistp521",
		}[keyType]
		pointSize := map[string]int{
			"ecdsa-sha2-nistp256": 65,
			"ecdsa-sha2-nistp384": 97,
			"ecdsa-sha2-nistp521": 133,
		}[keyType]
		curve, ok := reader.readString()
		if !ok || string(curve) != curveName {
			return errors.New("the ECDSA key curve does not match its type")
		}
		point, ok := reader.readString()
		if !ok || len(point) != pointSize || point[0] != 0x04 {
			return errors.New("the ECDSA public point has the wrong length or encoding")
		}
	case "ssh-rsa":
		eBytes, ok := reader.readString()
		if !ok {
			return errors.New("the RSA public exponent is missing")
		}
		nBytes, ok := reader.readString()
		if !ok {
			return errors.New("the RSA public modulus is missing")
		}
		e := new(big.Int).SetBytes(trimMPInt(eBytes))
		n := new(big.Int).SetBytes(trimMPInt(nBytes))
		if e.Sign() <= 0 || e.Bit(0) == 0 || e.BitLen() > 32 {
			return errors.New("the RSA public exponent is invalid")
		}
		if n.BitLen() < 2048 {
			return errors.New("an ssh-rsa key must be at least 2048 bits")
		}
		if n.BitLen() > 16384 {
			return errors.New("the ssh-rsa key is too large")
		}
	}
	if remaining := len(blob) - reader.offset; remaining != 0 {
		return errors.New("the SSH public key blob has trailing data")
	}
	return nil
}

func trimMPInt(value []byte) []byte {
	if len(value) > 0 && value[0] == 0 {
		return value[1:]
	}
	return value
}

type wireReader struct {
	data   []byte
	offset int
}

func (r *wireReader) readString() ([]byte, bool) {
	if len(r.data)-r.offset < 4 {
		return nil, false
	}
	length := int(binary.BigEndian.Uint32(r.data[r.offset : r.offset+4]))
	r.offset += 4
	if length < 0 || length > len(r.data)-r.offset {
		return nil, false
	}
	value := r.data[r.offset : r.offset+length]
	r.offset += length
	return value, true
}

// Fingerprint returns the OpenSSH SHA-256 fingerprint of a public key blob.
func Fingerprint(blob []byte) string {
	sum := sha256.Sum256(blob)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// FingerprintFromLine parses a public key line and returns its SHA-256
// fingerprint. It is used for host key .pub files and UI display.
func FingerprintFromLine(line string) (string, error) {
	key, err := ParsePublicKey(line)
	if err != nil {
		return "", err
	}
	return key.Fingerprint, nil
}

// HostKeyFingerprint returns the SHA-256 fingerprint of the first available
// SSH host public key in dir, preferring ed25519.
func HostKeyFingerprint(dir string) (string, error) {
	if dir == "" {
		dir = "/etc/ssh"
	}
	for _, name := range []string{"ssh_host_ed25519_key.pub", "ssh_host_ecdsa_key.pub", "ssh_host_rsa_key.pub"} {
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			fingerprint, err := FingerprintFromLine(strings.TrimSpace(line))
			if err == nil {
				return fingerprint, nil
			}
		}
	}
	return "", errors.New("no SSH host public key is available yet")
}
