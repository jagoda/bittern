package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/secrets"
)

const defaultSecretsFilename = "secrets.yaml"

// ensureCameraSecrets gives every camera a credentials_ref and makes sure that
// reference resolves to an RTSP URL in secrets.yaml. A camera without a
// credentials_ref is treated as no-auth: it gets a generated cameras.<id>.rtsp_url
// key and the URL derived from its address, port and path. An explicitly named
// key that does not exist is an error because the wizard has no way to collect
// the username and password it would need. Existing keys are never changed.
func ensureCameraSecrets(cfg *config.Config, secretsPath string) error {
	if cfg == nil || len(cfg.Cameras) == 0 {
		return nil
	}
	if strings.TrimSpace(secretsPath) == "" {
		return errors.New("ui: secrets.yaml path is empty")
	}

	document, err := loadSecretsDocument(secretsPath)
	if err != nil {
		return err
	}
	changed := false
	for index := range cfg.Cameras {
		camera := &cfg.Cameras[index]
		requested := camera.CredentialsRef != nil && strings.TrimSpace(*camera.CredentialsRef) != ""
		key := ""
		if requested {
			key = strings.TrimSpace(*camera.CredentialsRef)
		} else {
			key = fmt.Sprintf("cameras.%s.rtsp_url", camera.ID)
		}

		exists, err := secretKeyExists(document, key)
		if err != nil {
			return fmt.Errorf("ui: camera %q secret key %q: %w", camera.ID, key, err)
		}
		if exists {
			if camera.CredentialsRef == nil || strings.TrimSpace(*camera.CredentialsRef) == "" {
				camera.CredentialsRef = stringPointer(key)
			}
			continue
		}
		if requested {
			return fmt.Errorf("ui: camera %q needs an RTSP URL with credentials at secret key %q; add the complete URL to %s or leave the credential key blank for a no-auth camera", camera.ID, key, secretsPath)
		}

		if err := setSecretValue(document, key, cameraRTSPURL(*camera)); err != nil {
			return fmt.Errorf("ui: camera %q secret key %q: %w", camera.ID, key, err)
		}
		camera.CredentialsRef = stringPointer(key)
		changed = true
	}
	if !changed {
		return nil
	}

	data, err := yaml.Marshal(document)
	if err != nil {
		return fmt.Errorf("ui: encode secrets.yaml: %w", err)
	}
	if err := secrets.WriteFileAtomic(secretsPath, data, 0o600); err != nil {
		return fmt.Errorf("ui: write secrets.yaml: %w", err)
	}
	return nil
}

func cameraRTSPURL(camera config.Camera) string {
	return fmt.Sprintf("rtsp://%s:%d%s", camera.Address, camera.RTSPPortValue(), camera.RTSPPathValue())
}

func stringPointer(value string) *string {
	return &value
}

// loadSecretsDocument keeps the YAML node tree so a rewrite preserves every
// key, value and comment that this change did not add. A missing file is an
// empty mapping; first boot normally creates the file before the wizard runs.
func loadSecretsDocument(path string) (*yaml.Node, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return newSecretsDocument(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("ui: read secrets.yaml: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return newSecretsDocument(), nil
	}

	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("ui: parse secrets.yaml: %w", err)
	}
	document := &root
	if document.Kind != yaml.DocumentNode {
		document = &yaml.Node{
			Kind:    yaml.DocumentNode,
			Content: []*yaml.Node{document},
		}
	}
	if len(document.Content) == 0 {
		document.Content = []*yaml.Node{newMappingNode()}
	}
	if document.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("ui: secrets.yaml root is not a mapping")
	}
	return document, nil
}

func newSecretsDocument() *yaml.Node {
	return &yaml.Node{
		Kind:    yaml.DocumentNode,
		Content: []*yaml.Node{newMappingNode()},
	}
}

func newMappingNode() *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
}

func secretKeyExists(document *yaml.Node, key string) (bool, error) {
	root, err := secretsMapping(document)
	if err != nil {
		return false, err
	}
	if value, ok := mappingValue(root, key); ok {
		_, usable := secretValueNode(value)
		return usable, nil
	}

	current := root
	for _, segment := range strings.Split(key, ".") {
		value, ok := mappingValue(current, segment)
		if !ok {
			return false, nil
		}
		current = value
	}
	_, usable := secretValueNode(current)
	return usable, nil
}

// secretValueNode mirrors the apply lookup: a mapping is usable when it has an
// rtsp_url member, while a scalar is usable when it is not null.
func secretValueNode(node *yaml.Node) (*yaml.Node, bool) {
	if node == nil || node.Tag == "!!null" {
		return nil, false
	}
	if node.Kind == yaml.MappingNode {
		nested, ok := mappingValue(node, "rtsp_url")
		if !ok {
			return nil, false
		}
		return secretValueNode(nested)
	}
	return node, true
}

func setSecretValue(document *yaml.Node, key, value string) error {
	root, err := secretsMapping(document)
	if err != nil {
		return err
	}
	segments := strings.Split(key, ".")
	current := root
	for index, segment := range segments {
		last := index == len(segments)-1
		existing, ok := mappingValue(current, segment)
		if last {
			if !ok {
				current.Content = append(current.Content, scalarNode(segment), scalarNode(value))
				return nil
			}
			if existing.Kind == yaml.MappingNode {
				return fmt.Errorf("the key path ends at an existing mapping")
			}
			existing.Kind = yaml.ScalarNode
			existing.Tag = "!!str"
			existing.Value = value
			existing.Style = 0
			return nil
		}
		if !ok {
			child := newMappingNode()
			current.Content = append(current.Content, scalarNode(segment), child)
			current = child
			continue
		}
		if existing.Kind != yaml.MappingNode {
			return fmt.Errorf("the key path crosses an existing value")
		}
		current = existing
	}
	return nil
}

func secretsMapping(document *yaml.Node) (*yaml.Node, error) {
	if document == nil || document.Kind != yaml.DocumentNode || len(document.Content) == 0 {
		return nil, fmt.Errorf("secrets document has no mapping")
	}
	root := document.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("secrets document root is not a mapping")
	}
	return root, nil
}

func mappingValue(mapping *yaml.Node, key string) (*yaml.Node, bool) {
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

func scalarNode(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

// secretsPathFor returns the file the applier owns. Production config lives in
// /etc/bittern, so the default is /etc/bittern/secrets.yaml. A test or
// development config keeps its secrets beside it unless SecretsPath overrides.
func secretsPathFor(configPath, override string) string {
	if override = strings.TrimSpace(override); override != "" {
		return override
	}
	return filepath.Join(filepath.Dir(configPath), defaultSecretsFilename)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
