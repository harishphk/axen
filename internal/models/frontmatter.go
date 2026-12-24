package models

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// StringOrSlice unmarshals either a single YAML string or a list of strings.
type StringOrSlice []string

func (s *StringOrSlice) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		var str string
		if err := value.Decode(&str); err != nil {
			return err
		}
		if str == "" {
			*s = nil
			return nil
		}
		*s = []string{str}
		return nil
	case yaml.SequenceNode:
		var list []string
		if err := value.Decode(&list); err != nil {
			return err
		}
		*s = list
		return nil
	default:
		return fmt.Errorf("expected string or list of strings")
	}
}

type Frontmatter struct {
	Name          string         `yaml:"name"`
	Description   string         `yaml:"description"`
	License       string         `yaml:"license,omitempty"`
	Compatibility string         `yaml:"compatibility,omitempty"`
	Metadata      map[string]any `yaml:"metadata,omitempty"`
	AllowedTools  StringOrSlice  `yaml:"allowed-tools,omitempty"`
	Targets       []string       `yaml:"targets,omitempty"`
}

// MetadataString returns the string representation of a top-level metadata key, if present.
func (f Frontmatter) MetadataString(key string) string {
	if f.Metadata == nil {
		return ""
	}
	v, ok := f.Metadata[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return strings.TrimSpace(fmt.Sprint(v))
}
