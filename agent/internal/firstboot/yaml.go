package firstboot

import "gopkg.in/yaml.v3"

func marshalYAML(value any) ([]byte, error) {
	return yaml.Marshal(value)
}

func unmarshalYAML(data []byte, value any) error {
	return yaml.Unmarshal(data, value)
}
