package firstboot

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testCertificateSecrets(t *testing.T) (secretsDocument, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pemData := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})
	return secretsDocument{TLS: secretsTLS{PrivateKeyPEM: string(pemData)}}, key
}

func TestCertificateIncludesLoopbackSANsAndStaysStable(t *testing.T) {
	secrets, _ := testCertificateSecrets(t)
	identity := identityRecord{SchemaVersion: 1, ID: "identity-1"}
	path := filepath.Join(t.TempDir(), "tls", "server.crt")
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	first, err := ensureCertificate(path, identity, secrets, "bittern", "192.168.1.44", false, rand.Reader, now)
	if err != nil {
		t.Fatal(err)
	}
	certificate := readCert(t, path)
	if len(certificate.DNSNames) != 2 || certificate.DNSNames[0] != "bittern" || certificate.DNSNames[1] != "localhost" {
		t.Fatalf("DNS SANs = %v", certificate.DNSNames)
	}
	if len(certificate.IPAddresses) != 3 ||
		!certificate.IPAddresses[0].Equal(net.ParseIP("192.168.1.44")) ||
		!certificate.IPAddresses[1].Equal(net.ParseIP("127.0.0.1")) ||
		!certificate.IPAddresses[2].Equal(net.ParseIP("::1")) {
		t.Fatalf("IP SANs = %v", certificate.IPAddresses)
	}
	if !first.HasLANAddress {
		t.Fatal("generated certificate did not report its LAN address")
	}
	second, err := ensureCertificate(path, identity, secrets, "bittern", "192.168.1.44", true, rand.Reader, now)
	if err != nil {
		t.Fatal(err)
	}
	if second.Fingerprint != first.Fingerprint {
		t.Fatal("certificate was regenerated when all SANs were already present")
	}
}

func TestCertificateRegeneratesLegacyCertificateWithoutLoopbackSANs(t *testing.T) {
	secrets, key := testCertificateSecrets(t)
	identity := identityRecord{SchemaVersion: 1, ID: "identity-legacy"}
	path := filepath.Join(t.TempDir(), "tls", "server.crt")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	serial := big.NewInt(42)
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "bittern", Organization: []string{"Bittern"}, SerialNumber: identity.ID},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"bittern"},
		IPAddresses:           []net.IP{net.ParseIP("192.168.1.44").To4()},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		t.Fatal(err)
	}
	legacy := readCert(t, path)
	info, err := ensureCertificate(path, identity, secrets, "bittern", "192.168.1.44", false, rand.Reader, now)
	if err != nil {
		t.Fatal(err)
	}
	regenerated := readCert(t, path)
	if certificateDetails(path, legacy).Fingerprint == info.Fingerprint {
		t.Fatal("legacy certificate without loopback SANs was not regenerated")
	}
	if len(regenerated.DNSNames) != 2 || regenerated.DNSNames[1] != "localhost" {
		t.Fatalf("regenerated DNS SANs = %v", regenerated.DNSNames)
	}
	var hasV4, hasV6 bool
	for _, address := range regenerated.IPAddresses {
		if address.Equal(net.ParseIP("127.0.0.1")) {
			hasV4 = true
		}
		if address.Equal(net.ParseIP("::1")) {
			hasV6 = true
		}
	}
	if !hasV4 || !hasV6 {
		t.Fatalf("regenerated IP SANs = %v, want loopback v4 and v6", regenerated.IPAddresses)
	}
}

func TestCertificateAddsLANAddressOnlyWhenRefreshed(t *testing.T) {
	secrets, _ := testCertificateSecrets(t)
	identity := identityRecord{SchemaVersion: 1, ID: "identity-refresh"}
	path := filepath.Join(t.TempDir(), "tls", "server.crt")
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	before, err := ensureCertificate(path, identity, secrets, "bittern", "", false, rand.Reader, now)
	if err != nil {
		t.Fatal(err)
	}
	if before.HasLANAddress {
		t.Fatal("a certificate generated without a LAN address claimed one")
	}
	kept, err := ensureCertificate(path, identity, secrets, "bittern", "192.168.1.44", false, rand.Reader, now)
	if err != nil {
		t.Fatal(err)
	}
	if kept.Fingerprint != before.Fingerprint {
		t.Fatal("a pre-apply certificate changed without the refresh flag")
	}
	refreshed, err := ensureCertificate(path, identity, secrets, "bittern", "192.168.1.44", true, rand.Reader, now)
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.Fingerprint == before.Fingerprint || !refreshed.HasLANAddress {
		t.Fatal("refresh did not add the LAN address")
	}
	stable, err := ensureCertificate(path, identity, secrets, "bittern", "192.168.1.44", true, rand.Reader, now)
	if err != nil {
		t.Fatal(err)
	}
	if stable.Fingerprint != refreshed.Fingerprint {
		t.Fatal("a certificate with every SAN was regenerated on refresh")
	}
}
