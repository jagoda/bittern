package secrets

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"

	"bittern.invalid/agent/internal/wireguard"
)

// WireGuardKeyUpdate describes a write-only update from the owner console. An
// empty value leaves the saved key alone; Remove deletes it. A key value is
// never echoed by an error.
type WireGuardKeyUpdate struct {
	PrivateKey         string
	RemovePrivateKey   bool
	PresharedKey       string
	RemovePresharedKey bool
}

// Changed reports whether the update asks to write or remove anything.
func (u WireGuardKeyUpdate) Changed() bool {
	return strings.TrimSpace(u.PrivateKey) != "" || u.RemovePrivateKey ||
		strings.TrimSpace(u.PresharedKey) != "" || u.RemovePresharedKey
}

// SecretValues returns every supplied key value for redactor registration.
func (u WireGuardKeyUpdate) SecretValues() []string {
	var values []string
	if value := strings.TrimSpace(u.PrivateKey); value != "" {
		values = append(values, value)
	}
	if value := strings.TrimSpace(u.PresharedKey); value != "" {
		values = append(values, value)
	}
	return values
}

// LoadWireGuardKeys reads the private and preshared keys from secrets.yaml.
// Missing keys return empty strings. The returned values are secrets and must
// never be logged or rendered.
func LoadWireGuardKeys(path string) (string, string, error) {
	if strings.TrimSpace(path) == "" {
		return "", "", errors.New("secrets: empty path")
	}
	document, err := Load(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", "", nil
	}
	if err != nil {
		return "", "", errors.New("secrets: the secrets file could not be read")
	}
	return document.WireGuardPrivateKey(), document.WireGuardPresharedKey(), nil
}

// UpdateWireGuardKeys writes or removes the WireGuard keys in secrets.yaml,
// preserving every unrelated key, camera credential, and comment. The file is
// written atomically at mode 0600. Invalid keys are rejected without echoing
// their value.
func UpdateWireGuardKeys(path string, update WireGuardKeyUpdate) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("secrets: empty path")
	}
	if !update.Changed() {
		return nil
	}
	privateKey := strings.TrimSpace(update.PrivateKey)
	if privateKey != "" {
		if err := wireguard.ValidateKey(privateKey); err != nil {
			return fmt.Errorf("secrets: WireGuard private key: %w", err)
		}
	}
	presharedKey := strings.TrimSpace(update.PresharedKey)
	if presharedKey != "" {
		if err := wireguard.ValidateKey(presharedKey); err != nil {
			return fmt.Errorf("secrets: WireGuard preshared key: %w", err)
		}
	}
	if update.RemovePrivateKey && privateKey != "" {
		return errors.New("secrets: choose either a new WireGuard private key or removal, not both")
	}
	if update.RemovePresharedKey && presharedKey != "" {
		return errors.New("secrets: choose either a new WireGuard preshared key or removal, not both")
	}

	document, err := loadNodeDocument(path)
	if err != nil {
		return err
	}
	root, err := mappingRoot(document)
	if err != nil {
		return err
	}
	changed := false
	if privateKey != "" || update.RemovePrivateKey {
		if err := setPathValue(root, []string{"remote_access", "wireguard", "private_key"}, privateKey, update.RemovePrivateKey); err != nil {
			return err
		}
		changed = true
	}
	if presharedKey != "" || update.RemovePresharedKey {
		if err := setPathValue(root, []string{"remote_access", "wireguard", "preshared_key"}, presharedKey, update.RemovePresharedKey); err != nil {
			return err
		}
		changed = true
	}
	if !changed {
		return nil
	}
	pruneEmpty(root)
	data, err := yaml.Marshal(document)
	if err != nil {
		return fmt.Errorf("secrets: encode secrets.yaml: %w", err)
	}
	if err := WriteFileAtomic(path, data, 0o600); err != nil {
		return fmt.Errorf("secrets: write secrets.yaml: %w", err)
	}
	return nil
}

func loadNodeDocument(path string) (*yaml.Node, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		root := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
		return root, nil
	}
	if err != nil {
		return nil, fmt.Errorf("secrets: read secrets.yaml: %w", err)
	}
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, errors.New("secrets: the secrets file could not be parsed")
	}
	if root.Kind != yaml.DocumentNode {
		root = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{&root}}
	}
	if len(root.Content) == 0 {
		root.Content = []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}
	}
	if root.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("secrets: the secrets root is not a mapping")
	}
	return &root, nil
}

func mappingRoot(document *yaml.Node) (*yaml.Node, error) {
	if document == nil || document.Kind != yaml.DocumentNode || len(document.Content) == 0 ||
		document.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("secrets: the secrets root is not a mapping")
	}
	return document.Content[0], nil
}

func setPathValue(root *yaml.Node, segments []string, value string, remove bool) error {
	current := root
	for index, segment := range segments {
		last := index == len(segments)-1
		if last {
			if remove {
				deleteMappingKey(current, segment)
				return nil
			}
			setNodeMappingValue(current, segment, value)
			return nil
		}
		next, ok := findMappingValue(current, segment)
		if !ok {
			if remove {
				return nil
			}
			next = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			current.Content = append(current.Content, scalar(segment), next)
		} else if next.Kind != yaml.MappingNode {
			return fmt.Errorf("secrets: %s is not a mapping", segment)
		}
		current = next
	}
	return nil
}

func scalar(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func findMappingValue(mapping *yaml.Node, key string) (*yaml.Node, bool) {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return nil, false
	}
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		if mapping.Content[index].Kind == yaml.ScalarNode && mapping.Content[index].Value == key {
			return mapping.Content[index+1], true
		}
	}
	return nil, false
}

func setNodeMappingValue(mapping *yaml.Node, key, value string) {
	if existing, ok := findMappingValue(mapping, key); ok {
		existing.Kind = yaml.ScalarNode
		existing.Tag = "!!str"
		existing.Value = value
		existing.Style = 0
		existing.Content = nil
		return
	}
	mapping.Content = append(mapping.Content, scalar(key), scalar(value))
}

func deleteMappingKey(mapping *yaml.Node, key string) {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return
	}
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		if mapping.Content[index].Kind == yaml.ScalarNode && mapping.Content[index].Value == key {
			mapping.Content = append(mapping.Content[:index], mapping.Content[index+2:]...)
			return
		}
	}
}

func pruneEmpty(mapping *yaml.Node) {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return
	}
	for index := 0; index+1 < len(mapping.Content); {
		value := mapping.Content[index+1]
		if value.Kind == yaml.MappingNode {
			pruneEmpty(value)
			if len(value.Content) == 0 {
				mapping.Content = append(mapping.Content[:index], mapping.Content[index+2:]...)
				continue
			}
		}
		index += 2
	}
}
