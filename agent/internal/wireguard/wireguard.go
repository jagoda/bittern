// Package wireguard holds the pure validation and parsing rules for the
// opt-in WireGuard remote-access configuration. It never reads secrets files,
// executes commands, or stores secret values outside the parsed wg-quick
// result.
package wireguard

import (
	"encoding/base64"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

const (
	// InterfaceName is the kernel WireGuard interface owned by Bittern.
	InterfaceName = "wg0"
	// TableID is the dedicated policy-routing table for traffic sourced from
	// the tunnel address. The main routing table is never modified.
	TableID = 51820
	// KeyBytes is the length of a Curve25519 WireGuard key.
	KeyBytes = 32
)

// DecodeKey strictly decodes and validates a base64 WireGuard key. It never
// includes the input value in its error.
func DecodeKey(value string) ([]byte, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed != value || len(trimmed) != 44 || !strings.HasSuffix(trimmed, "=") {
		return nil, fmt.Errorf("a WireGuard key must be 32 bytes encoded as 44 base64 characters")
	}
	if strings.ContainsAny(trimmed, "\r\n\t \x00") {
		return nil, fmt.Errorf("a WireGuard key contains whitespace or a control character")
	}
	for _, r := range trimmed[:43] {
		if !(r >= 'A' && r <= 'Z') && !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '+' && r != '/' {
			return nil, fmt.Errorf("a WireGuard key must be 32 bytes encoded as base64")
		}
	}
	decoded, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil || len(decoded) != KeyBytes {
		return nil, fmt.Errorf("a WireGuard key must decode to exactly 32 bytes")
	}
	return decoded, nil
}

// ValidateKey reports whether value is a 32-byte base64 WireGuard key.
func ValidateKey(value string) error {
	_, err := DecodeKey(value)
	return err
}

// ValidateAddress validates the tunnel address/CIDR. The address may carry a
// host prefix such as /32 or /24, but it must parse as an IP prefix.
func ValidateAddress(value string) (netip.Prefix, error) {
	value = strings.TrimSpace(value)
	prefix, err := netip.ParsePrefix(value)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("the tunnel address must be an IP address with a CIDR prefix, for example 10.8.0.2/32")
	}
	if prefix.Addr().IsUnspecified() {
		return netip.Prefix{}, fmt.Errorf("the tunnel address must not be an unspecified address")
	}
	if prefix.Addr().Zone() != "" {
		return netip.Prefix{}, fmt.Errorf("the tunnel address must not carry an IPv6 zone")
	}
	return prefix, nil
}

// ValidateAllowedIP validates one AllowedIPs entry. It must be a canonical
// network CIDR (host bits clear) in IPv4 or IPv6. Standard values such as
// 0.0.0.0/0 and ::/0 are accepted.
func ValidateAllowedIP(value string) (netip.Prefix, error) {
	value = strings.TrimSpace(value)
	prefix, err := netip.ParsePrefix(value)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("allowed IPs must be CIDR networks, for example 10.8.0.0/24 or 0.0.0.0/0")
	}
	if prefix != prefix.Masked() || value != prefix.String() {
		return netip.Prefix{}, fmt.Errorf("allowed IP %s has host bits set or is not canonical; use the network address %s", value, prefix.Masked())
	}
	if prefix.Bits() == 0 {
		return netip.Prefix{}, fmt.Errorf("allowed IP default route %s is not supported; list specific CIDRs so the main route is never replaced", value)
	}
	if prefix.Addr().Zone() != "" {
		return netip.Prefix{}, fmt.Errorf("allowed IPs must not carry an IPv6 zone")
	}
	return prefix, nil
}

// ValidateEndpoint validates host:port. The host may be a DNS name, an IPv4
// address, or a bracketed IPv6 literal. The port must be 1 to 65535.
func ValidateEndpoint(value string) error {
	if value != strings.TrimSpace(value) || value == "" {
		return fmt.Errorf("the endpoint must be host:port without surrounding whitespace")
	}
	if strings.ContainsAny(value, "\r\n\t \x00") {
		return fmt.Errorf("the endpoint must not contain whitespace or control characters")
	}
	host, portText, err := net.SplitHostPort(value)
	if err != nil {
		return fmt.Errorf("the endpoint must be host:port, for example vpn.example.com:51820")
	}
	if host == "" {
		return fmt.Errorf("the endpoint needs a host before the port")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("the endpoint port must be a number from 1 to 65535")
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() != "" {
			return fmt.Errorf("the endpoint must not carry an IPv6 zone")
		}
		return nil
	}
	if len(host) > 253 {
		return fmt.Errorf("the endpoint host name is too long")
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return fmt.Errorf("the endpoint host name has an invalid label")
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return fmt.Errorf("the endpoint host name label must not start or end with a hyphen")
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '-' {
				return fmt.Errorf("the endpoint host name contains an invalid character")
			}
		}
	}
	return nil
}

// SplitList parses a comma- or newline-separated list of CIDRs used by the
// owner form. Empty entries are rejected.
func SplitList(raw string) ([]string, error) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n'
	})
	if len(fields) == 0 {
		return nil, fmt.Errorf("enter at least one allowed CIDR")
	}
	result := make([]string, 0, len(fields))
	seen := make(map[string]bool, len(fields))
	for _, field := range fields {
		value := strings.TrimSpace(field)
		if value == "" {
			continue
		}
		prefix, err := ValidateAllowedIP(value)
		if err != nil {
			return nil, err
		}
		canonical := prefix.String()
		if seen[canonical] {
			return nil, fmt.Errorf("allowed IP %s is listed more than once", canonical)
		}
		seen[canonical] = true
		result = append(result, canonical)
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("enter at least one allowed CIDR")
	}
	return result, nil
}
