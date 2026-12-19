package firstboot

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"strings"
	"time"
)

type certificateInfo struct {
	Path          string
	Fingerprint   string
	IPAddresses   int
	HasLANAddress bool
}

func ensureCertificate(
	path string,
	identity identityRecord,
	secrets secretsDocument,
	hostname string,
	lanAddress string,
	refreshAddress bool,
	random io.Reader,
	now time.Time,
) (certificateInfo, error) {
	key, err := parsePrivateKey(secrets.TLS.PrivateKeyPEM)
	if err != nil {
		return certificateInfo{}, err
	}

	if data, readErr := os.ReadFile(path); readErr == nil {
		certificate, parseErr := parseCertificate(data)
		if parseErr == nil && certificateMatches(certificate, identity, key) {
			// Certificates issued before kiosk mode lack the loopback SANs.
			// Regenerate them when first boot or a verified local maintenance
			// run encounters them; a certificate that already carries the
			// loopback names stays put unless the configured LAN address is
			// not covered and the caller asked to refresh the address.
			loopbackComplete := certificateHasLoopbackSANs(certificate, hostname)
			lanComplete := lanAddress == "" || certificateHasIP(certificate, lanAddress)
			if loopbackComplete && !(refreshAddress && !lanComplete) {
				_ = os.Chmod(path, 0o644)
				return certificateDetails(path, certificate), nil
			}
		}
	} else if !os.IsNotExist(readErr) {
		return certificateInfo{}, readErr
	}

	if random == nil {
		random = rand.Reader
	}
	serial, err := randomSerial(random)
	if err != nil {
		return certificateInfo{}, err
	}
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   hostname,
			Organization: []string{"Bittern"},
			// The identity id makes a reset visible without a private file.
			SerialNumber: identity.ID,
		},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              certificateDNSNames(hostname),
	}
	template.IPAddresses = certificateIPAddresses(lanAddress)
	der, err := x509.CreateCertificate(random, template, template, &key.PublicKey, key)
	if err != nil {
		return certificateInfo{}, err
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		return certificateInfo{}, err
	}
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := writeFileAtomic(path, data, 0o644); err != nil {
		return certificateInfo{}, err
	}
	return certificateDetails(path, certificate), nil
}

func parseCertificate(data []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, fmt.Errorf("no PEM certificate block")
	}
	return x509.ParseCertificate(block.Bytes)
}

func certificateMatches(certificate *x509.Certificate, identity identityRecord, key *ecdsa.PrivateKey) bool {
	if certificate.Subject.SerialNumber != identity.ID {
		return false
	}
	want, err := x509.MarshalPKIXPublicKey(key.Public())
	if err != nil {
		return false
	}
	got, err := x509.MarshalPKIXPublicKey(certificate.PublicKey)
	if err != nil {
		return false
	}
	return string(want) == string(got)
}

func certificateDetails(path string, certificate *x509.Certificate) certificateInfo {
	sum := sha256.Sum256(certificate.Raw)
	parts := make([]string, len(sum))
	for index, value := range sum {
		parts[index] = strings.ToUpper(hex.EncodeToString([]byte{value}))
	}
	return certificateInfo{
		Path:          path,
		Fingerprint:   strings.Join(parts, ":"),
		IPAddresses:   len(certificate.IPAddresses),
		HasLANAddress: certificateHasLANAddress(certificate),
	}
}

func certificateDNSNames(hostname string) []string {
	names := []string{hostname}
	if !strings.EqualFold(hostname, "localhost") {
		names = append(names, "localhost")
	}
	return names
}

func certificateIPAddresses(lanAddress string) []net.IP {
	addresses := make([]net.IP, 0, 3)
	if address := net.ParseIP(strings.TrimSpace(lanAddress)); address != nil && address.To4() != nil {
		addresses = append(addresses, address.To4())
	}
	addresses = append(addresses, net.ParseIP("127.0.0.1").To4(), net.ParseIP("::1"))
	return addresses
}

func certificateHasLoopbackSANs(certificate *x509.Certificate, hostname string) bool {
	hasHostname := false
	hasLocalhost := false
	for _, name := range certificate.DNSNames {
		if strings.EqualFold(name, hostname) {
			hasHostname = true
		}
		if strings.EqualFold(name, "localhost") {
			hasLocalhost = true
		}
	}
	hasV4 := false
	hasV6 := false
	for _, address := range certificate.IPAddresses {
		if address.Equal(net.ParseIP("127.0.0.1")) {
			hasV4 = true
		}
		if address.Equal(net.ParseIP("::1")) {
			hasV6 = true
		}
	}
	return hasHostname && hasLocalhost && hasV4 && hasV6
}

func certificateHasIP(certificate *x509.Certificate, value string) bool {
	address := net.ParseIP(strings.TrimSpace(value))
	if address == nil {
		return true
	}
	for _, candidate := range certificate.IPAddresses {
		if candidate.Equal(address) {
			return true
		}
	}
	return false
}

func certificateHasLANAddress(certificate *x509.Certificate) bool {
	for _, address := range certificate.IPAddresses {
		if !address.IsLoopback() {
			return true
		}
	}
	return false
}

func randomSerial(reader io.Reader) (*big.Int, error) {
	var value [16]byte
	if _, err := io.ReadFull(reader, value[:]); err != nil {
		return nil, err
	}
	value[0] &= 0x7f
	serial := new(big.Int).SetBytes(value[:])
	if serial.Sign() == 0 {
		serial.SetInt64(1)
	}
	return serial, nil
}
