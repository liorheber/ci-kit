package config

import (
	"fmt"
	"slices"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

type LicensePolicy struct {
	Context      string            `yaml:"context" json:"context,omitempty"`
	Allow        []string          `yaml:"allow" json:"allow,omitempty"`
	Deny         []string          `yaml:"deny" json:"deny,omitempty"`
	Requirements []string          `yaml:"requirements" json:"requirements,omitempty"`
	Obligations  map[string]string `yaml:"obligations" json:"obligations,omitempty"`
	Unknown      string            `yaml:"unknown" json:"unknown,omitempty"`
}

// Keep the new policy strict even when loaded alongside permissive legacy lint rules.
// In particular, misspelled requirements must not silently disappear.
func (p *LicensePolicy) UnmarshalYAML(node *yaml.Node) error {
	var raw any
	if err := node.Decode(&raw); err != nil {
		return err
	}
	schema, err := policySchema()
	if err != nil {
		return err
	}
	if err := schema.Validate(map[string]any{"license": raw}); err != nil {
		return fmt.Errorf("invalid license policy: %w", err)
	}
	type plain LicensePolicy
	if err := node.Decode((*plain)(p)); err != nil {
		return err
	}
	for _, id := range p.Allow {
		if slices.Contains(p.Deny, id) {
			return fmt.Errorf("license: %q appears in both allow and deny", id)
		}
	}
	return nil
}

func (p LicensePolicy) ValidateLimits() error {
	if utf8.RuneCountInString(p.Context) > 2048 {
		return fmt.Errorf("license context exceeds 2048 characters")
	}
	if len(p.Requirements) > 16 {
		return fmt.Errorf("license supports up to 16 requirements")
	}
	for _, q := range p.Requirements {
		if utf8.RuneCountInString(q) > 512 {
			return fmt.Errorf("license requirement exceeds 512 characters")
		}
	}
	return nil
}
