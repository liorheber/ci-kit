package config

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

type TestCheck struct {
	Strict  bool     `yaml:"strict" json:"strict,omitempty"`
	Repeat  int      `yaml:"repeat" json:"repeat,omitempty"`
	Setup   string   `yaml:"setup" json:"setup,omitempty"`
	Command string   `yaml:"command" json:"command,omitempty"`
	Tests   []string `yaml:"tests" json:"tests,omitempty"`
	Support []string `yaml:"support" json:"support,omitempty"`
}

// A misspelled key would quietly turn a gate off, so this section is strict
// even when older lint rules in the same file are not.
func (t *TestCheck) UnmarshalYAML(node *yaml.Node) error {
	var raw any
	if err := node.Decode(&raw); err != nil {
		return err
	}
	schema, err := policySchema()
	if err != nil {
		return err
	}
	if err := schema.Validate(map[string]any{"test_check": raw}); err != nil {
		return fmt.Errorf("invalid test_check settings: %w", err)
	}
	type plain TestCheck
	return node.Decode((*plain)(t))
}
