package wireguard

import (
	"strings"
	"testing"
)

const testKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

func TestDecodeKeyValidatesLengthAndBase64(t *testing.T) {
	if err := ValidateKey(testKey); err != nil {
		t.Fatalf("valid key rejected: %v", err)
	}
	for _, bad := range []string{
		"",
		"too-short",
		strings.Repeat("A", 44),
		testKey[:43] + "!",
		" " + testKey,
	} {
		if err := ValidateKey(bad); err == nil {
			t.Fatalf("bad key %q was accepted", bad)
		}
	}
}

func TestValidateEndpointAndCIDRs(t *testing.T) {
	for _, good := range []string{"vpn.example.com:51820", "192.0.2.10:51820", "[2001:db8::1]:51820"} {
		if err := ValidateEndpoint(good); err != nil {
			t.Fatalf("endpoint %q rejected: %v", good, err)
		}
	}
	for _, bad := range []string{"vpn.example.com", "vpn.example.com:0", "vpn.example.com:65536", "bad host:51820", "https://vpn.example.com:51820", "10.0.0.1:abc"} {
		if err := ValidateEndpoint(bad); err == nil {
			t.Fatalf("bad endpoint %q accepted", bad)
		}
	}
	for _, good := range []string{"10.8.0.2/32", "10.8.0.2/24", "fd00::2/128"} {
		if _, err := ValidateAddress(good); err != nil {
			t.Fatalf("address %q rejected: %v", good, err)
		}
	}
	for _, bad := range []string{"10.8.0.2", "not-an-address/32", "0.0.0.0/0", "fe80::1%eth0/64"} {
		if _, err := ValidateAddress(bad); err == nil {
			t.Fatalf("bad address %q accepted", bad)
		}
	}
	for _, good := range []string{"10.8.0.0/24", "fd00::/64"} {
		if _, err := ValidateAllowedIP(good); err != nil {
			t.Fatalf("allowed IP %q rejected: %v", good, err)
		}
	}
	for _, bad := range []string{"10.8.0.1/24", "10.8.0.0/33", "10.8.0.0", "nonsense", "0.0.0.0/0", "::/0"} {
		if _, err := ValidateAllowedIP(bad); err == nil {
			t.Fatalf("bad allowed IP %q accepted", bad)
		}
	}
}

func TestParsePasteAcceptsStandardSubset(t *testing.T) {
	input := `
[Interface]
PrivateKey = ` + testKey + `
Address = 10.8.0.2/32

[Peer]
PublicKey = ` + testKey + `
PresharedKey = ` + testKey + `
Endpoint = vpn.example.com:51820
AllowedIPs = 10.8.0.0/24, fd00::/64
PersistentKeepalive = 25
`
	parsed, err := ParsePaste(input)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Address != "10.8.0.2/32" || parsed.PrivateKey != testKey ||
		parsed.PeerPublicKey != testKey || parsed.PresharedKey != testKey ||
		parsed.Endpoint != "vpn.example.com:51820" || parsed.PersistentKeepalive != 25 ||
		len(parsed.AllowedIPs) != 2 || parsed.AllowedIPs[0] != "10.8.0.0/24" {
		t.Fatalf("parsed config = %+v", parsed)
	}
}

func TestParsePasteRejectsUnsafeAndUnknownDirectives(t *testing.T) {
	base := `[Interface]
PrivateKey = ` + testKey + `
Address = 10.8.0.2/32
`
	peer := `
[Peer]
PublicKey = ` + testKey + `
Endpoint = vpn.example.com:51820
AllowedIPs = 10.8.0.0/24
`
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{"postup", base + "PostUp = touch /tmp/pwn\n" + peer, "PostUp is not supported"},
		{"preup", base + "PreUp = id\n" + peer, "PreUp is not supported"},
		{"dns", base + "DNS = 1.1.1.1\n" + peer, "DNS is not supported"},
		{"saveconfig", base + "SaveConfig = true\n" + peer, "SaveConfig is not supported"},
		{"unknown", base + "Magic = yes\n" + peer, "unsupported [Interface] directive"},
		{"multiple peers", base + peer + peer, "only one [Peer] is supported"},
		{"missing key", "[Interface]\nAddress = 10.8.0.2/32\n" + peer, "no PrivateKey"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := ParsePaste(testCase.content)
			if err == nil || !strings.Contains(err.Error(), testCase.want) {
				t.Fatalf("error = %v, want mention of %q", err, testCase.want)
			}
			if err != nil && strings.Contains(err.Error(), testKey) {
				t.Fatal("parse error repeated a private key")
			}
		})
	}
}
