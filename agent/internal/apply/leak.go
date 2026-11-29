package apply

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"bittern.invalid/agent/internal/redact"
)

// generatedSecretLocation reports where a generated file carries a value the
// redactor would mask. It returns a YAML path, or a line and its key, and never
// returns the value itself. The guard uses it so a failure names the file and
// the field, which tells a future author to fix the renderer rather than only
// reporting that some secret is present.
func generatedSecretLocation(source string, data []byte, redactor *redact.Redactor) (string, bool) {
	if redactor == nil || len(data) == 0 {
		return "", false
	}
	if strings.HasSuffix(source, ".yml") || strings.HasSuffix(source, ".yaml") {
		var document yaml.Node
		if err := yaml.Unmarshal(data, &document); err == nil {
			return yamlSecretLocation(&document, redactor, "")
		}
	}
	return textSecretLocation(data, redactor)
}

// yamlSecretLocation checks scalar values and comments, not key names. A key is
// not a credential value: auth.reset_admin_password is a product setting and
// must not match a camera username that happens to be admin.
func yamlSecretLocation(node *yaml.Node, redactor *redact.Redactor, path string) (string, bool) {
	if node == nil {
		return "", false
	}
	if location, found := yamlCommentLocation(node, redactor, path); found {
		return location, true
	}
	switch node.Kind {
	case yaml.DocumentNode:
		for _, child := range node.Content {
			if location, found := yamlSecretLocation(child, redactor, path); found {
				return location, true
			}
		}
	case yaml.MappingNode:
		for index := 0; index+1 < len(node.Content); index += 2 {
			key := node.Content[index].Value
			childPath := key
			if path != "" {
				childPath = path + "." + key
			}
			if location, found := yamlSecretLocation(node.Content[index+1], redactor, childPath); found {
				return location, true
			}
		}
	case yaml.SequenceNode:
		for index, child := range node.Content {
			childPath := fmt.Sprintf("%s[%d]", path, index)
			if path == "" {
				childPath = fmt.Sprintf("[%d]", index)
			}
			if location, found := yamlSecretLocation(child, redactor, childPath); found {
				return location, true
			}
		}
	case yaml.ScalarNode:
		if node.Tag == "!!null" {
			return "", false
		}
		if node.Value != "" && redactor.Leaks(node.Value) {
			if path == "" {
				path = "(document)"
			}
			return path, true
		}
	}
	return "", false
}

func yamlCommentLocation(node *yaml.Node, redactor *redact.Redactor, path string) (string, bool) {
	for _, comment := range []string{node.HeadComment, node.LineComment, node.FootComment} {
		if comment != "" && redactor.Leaks(comment) {
			if path == "" {
				path = "(document)"
			}
			return path + " (comment)", true
		}
	}
	return "", false
}

// textSecretLocation checks the value side of a key=value or key: value line,
// and the whole line when it has no separator. A non-YAML generated file has no
// reliable structure, but a key name is still not a credential value.
func textSecretLocation(data []byte, redactor *redact.Redactor) (string, bool) {
	for index, line := range strings.Split(string(data), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		value, key := lineValue(line)
		if value == "" || !redactor.Leaks(value) {
			continue
		}
		if key != "" {
			return fmt.Sprintf("line %d (%s)", index+1, key), true
		}
		return fmt.Sprintf("line %d", index+1), true
	}
	return "", false
}

func lineValue(line string) (string, string) {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "#") {
		return trimmed, ""
	}
	separator := len(trimmed)
	for _, candidate := range []byte{'=', ':'} {
		if index := strings.IndexByte(trimmed, candidate); index > 0 && index < separator {
			separator = index
		}
	}
	if separator == len(trimmed) {
		return trimmed, ""
	}
	key := strings.TrimSpace(trimmed[:separator])
	value := strings.TrimSpace(trimmed[separator+1:])
	if value == "" {
		return trimmed, ""
	}
	return value, key
}
