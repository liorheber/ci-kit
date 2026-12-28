package config

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v5"
	"gopkg.in/yaml.v3"
)

//go:embed ci-kit.schema.json
var Schema string

const SchemaURL = "https://raw.githubusercontent.com/liorheber/ci-kit/main/internal/config/ci-kit.schema.json"

var policySchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	return jsonschema.CompileString(SchemaURL, Schema)
})

// ValidateFile checks the source document before presets, defaults and aliases
// are resolved. Regular lint remains compatible with older, permissive YAML.
func ValidateFile(cwd, explicit string) (string, error) {
	raw, path, err := readConfig(cwd, explicit)
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", fmt.Errorf("no policy found, supply --config or run ci-kit init")
	}
	if err := validate(raw); err != nil {
		return path, fmt.Errorf("%s: %w", path, err)
	}
	return path, nil
}

func validate(raw []byte) error {
	var doc any
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&doc); err != nil {
		return fmt.Errorf("invalid YAML: %w", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("expected a single YAML document")
	}
	// YAML also admits non-JSON values such as infinity and non-string map keys.
	if _, err := json.Marshal(doc); err != nil {
		return fmt.Errorf("policy must be JSON compatible: %w", err)
	}
	schema, err := policySchema()
	if err != nil {
		return err
	}
	if err := schema.Validate(doc); err != nil {
		if v, ok := err.(*jsonschema.ValidationError); ok {
			for len(v.Causes) > 0 {
				v = v.Causes[0]
			}
			if v.InstanceLocation == "" {
				return fmt.Errorf("policy: %s", v.Message)
			}
			return fmt.Errorf("%s: %s", v.InstanceLocation, v.Message)
		}
		return err
	}
	cfg, err := Parse(raw)
	if err != nil {
		return err
	}
	for _, rule := range cfg.Forbidden {
		if _, err := regexp.Compile(rule.Pattern); err != nil {
			return fmt.Errorf("forbidden %s pattern: %w", rule.ID, err)
		}
	}
	for _, rule := range cfg.Tokens {
		if _, err := regexp.Compile(rule.Pattern); err != nil {
			return fmt.Errorf("tokens %s pattern: %w", rule.ID, err)
		}
	}
	for _, rule := range cfg.Layers {
		if _, err := rule.ImportRegexp(); err != nil {
			return err
		}
	}
	return nil
}

func (r LayerRule) ImportRegexp() (*regexp.Regexp, error) {
	if r.ImportPattern == "" {
		return nil, nil
	}
	re, err := regexp.Compile(r.ImportPattern)
	if err != nil {
		return nil, fmt.Errorf("layer %s import_pattern: %w", r.Name, err)
	}
	if re.NumSubexp() == 0 {
		return nil, fmt.Errorf("layer %s import_pattern needs a capture group for the dependency", r.Name)
	}
	return re, nil
}
