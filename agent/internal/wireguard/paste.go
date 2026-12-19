package wireguard

import (
	"fmt"
	"strconv"
	"strings"
)

// PasteResult is the owner-provided wg-quick subset Bittern accepts. The
// private and preshared keys are returned separately so the caller can write
// them to secrets.yaml and never render them.
type PasteResult struct {
	Address             string
	PrivateKey          string
	PeerPublicKey       string
	PresharedKey        string
	Endpoint            string
	AllowedIPs          []string
	PersistentKeepalive int
}

// ParsePaste parses one [Interface] and one [Peer] from the strict wg-quick
// subset Bittern supports. Unknown directives, unsafe hooks (PreUp, PostUp,
// PreDown, PostDown), DNS overrides, SaveConfig, multiple peers, duplicate
// directives, and malformed values are rejected. Error messages never include a
// key value.
func ParsePaste(input string) (PasteResult, error) {
	if strings.TrimSpace(input) == "" {
		return PasteResult{}, fmt.Errorf("the pasted configuration is empty")
	}
	result := PasteResult{}
	section := ""
	seenInterface := false
	seenPeer := false
	seen := make(map[string]string)
	lines := strings.Split(strings.ReplaceAll(input, "\r\n", "\n"), "\n")
	for index, rawLine := range lines {
		lineNo := index + 1
		line := strings.TrimSpace(stripComment(rawLine))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			name := strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			switch name {
			case "interface":
				if seenInterface {
					return PasteResult{}, fmt.Errorf("line %d: [Interface] appears more than once", lineNo)
				}
				seenInterface = true
				section = "interface"
			case "peer":
				if seenPeer {
					return PasteResult{}, fmt.Errorf("line %d: only one [Peer] is supported", lineNo)
				}
				seenPeer = true
				section = "peer"
			default:
				return PasteResult{}, fmt.Errorf("line %d: unsupported section [%s]", lineNo, name)
			}
			continue
		}
		if section == "" {
			return PasteResult{}, fmt.Errorf("line %d: directive appears before [Interface] or [Peer]", lineNo)
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return PasteResult{}, fmt.Errorf("line %d: expected Key = Value", lineNo)
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		normalizedKey := strings.ToLower(key)
		directive := section + "." + normalizedKey
		if previous, exists := seen[directive]; exists {
			return PasteResult{}, fmt.Errorf("line %d: %s is repeated (first at line %s)", lineNo, key, previous)
		}
		seen[directive] = strconv.Itoa(lineNo)
		if value == "" {
			return PasteResult{}, fmt.Errorf("line %d: %s has no value", lineNo, key)
		}

		switch section {
		case "interface":
			switch normalizedKey {
			case "privatekey":
				if err := ValidateKey(value); err != nil {
					return PasteResult{}, fmt.Errorf("line %d: PrivateKey: %w", lineNo, err)
				}
				result.PrivateKey = value
			case "address":
				if strings.Contains(value, ",") {
					return PasteResult{}, fmt.Errorf("line %d: only one tunnel Address is supported", lineNo)
				}
				prefix, err := ValidateAddress(value)
				if err != nil {
					return PasteResult{}, fmt.Errorf("line %d: Address: %w", lineNo, err)
				}
				result.Address = prefix.String()
			case "dns":
				return PasteResult{}, fmt.Errorf("line %d: DNS is not supported; Bittern does not change the appliance resolver", lineNo)
			case "preup", "postup", "predown", "postdown", "saveconfig", "table", "mtu", "listenport":
				return PasteResult{}, fmt.Errorf("line %d: %s is not supported; Bittern does not run wg-quick hooks or override the appliance routing table", lineNo, key)
			default:
				return PasteResult{}, fmt.Errorf("line %d: unsupported [Interface] directive %s", lineNo, key)
			}
		case "peer":
			switch normalizedKey {
			case "publickey":
				if err := ValidateKey(value); err != nil {
					return PasteResult{}, fmt.Errorf("line %d: PublicKey: %w", lineNo, err)
				}
				result.PeerPublicKey = value
			case "presharedkey":
				if err := ValidateKey(value); err != nil {
					return PasteResult{}, fmt.Errorf("line %d: PresharedKey: %w", lineNo, err)
				}
				result.PresharedKey = value
			case "endpoint":
				if err := ValidateEndpoint(value); err != nil {
					return PasteResult{}, fmt.Errorf("line %d: Endpoint: %w", lineNo, err)
				}
				result.Endpoint = value
			case "allowedips":
				parts := strings.Split(value, ",")
				result.AllowedIPs = result.AllowedIPs[:0]
				seenIPs := make(map[string]bool, len(parts))
				for _, part := range parts {
					part = strings.TrimSpace(part)
					if part == "" {
						return PasteResult{}, fmt.Errorf("line %d: AllowedIPs contains an empty entry", lineNo)
					}
					prefix, err := ValidateAllowedIP(part)
					if err != nil {
						return PasteResult{}, fmt.Errorf("line %d: AllowedIPs: %w", lineNo, err)
					}
					canonical := prefix.String()
					if seenIPs[canonical] {
						return PasteResult{}, fmt.Errorf("line %d: AllowedIPs repeats %s", lineNo, canonical)
					}
					seenIPs[canonical] = true
					result.AllowedIPs = append(result.AllowedIPs, canonical)
				}
			case "persistentkeepalive":
				lower := strings.ToLower(value)
				if lower == "off" {
					result.PersistentKeepalive = 0
					continue
				}
				seconds, err := strconv.Atoi(value)
				if err != nil || seconds < 0 || seconds > 65535 {
					return PasteResult{}, fmt.Errorf("line %d: PersistentKeepalive must be off or a whole number of seconds from 1 to 65535", lineNo)
				}
				result.PersistentKeepalive = seconds
			case "preup", "postup", "predown", "postdown":
				return PasteResult{}, fmt.Errorf("line %d: %s is not supported; Bittern never runs peer hooks", lineNo, key)
			default:
				return PasteResult{}, fmt.Errorf("line %d: unsupported [Peer] directive %s", lineNo, key)
			}
		}
	}
	if !seenInterface {
		return PasteResult{}, fmt.Errorf("the pasted configuration has no [Interface] section")
	}
	if !seenPeer {
		return PasteResult{}, fmt.Errorf("the pasted configuration has no [Peer] section")
	}
	switch {
	case result.PrivateKey == "":
		return PasteResult{}, fmt.Errorf("the pasted configuration has no PrivateKey in [Interface]")
	case result.Address == "":
		return PasteResult{}, fmt.Errorf("the pasted configuration has no Address in [Interface]")
	case result.PeerPublicKey == "":
		return PasteResult{}, fmt.Errorf("the pasted configuration has no PublicKey in [Peer]")
	case result.Endpoint == "":
		return PasteResult{}, fmt.Errorf("the pasted configuration has no Endpoint in [Peer]")
	case len(result.AllowedIPs) == 0:
		return PasteResult{}, fmt.Errorf("the pasted configuration has no AllowedIPs in [Peer]")
	}
	return result, nil
}

func stripComment(line string) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
		return ""
	}
	for _, marker := range []string{" #", "\t#", " ;", "\t;"} {
		if index := strings.Index(line, marker); index >= 0 {
			line = line[:index]
		}
	}
	return line
}
