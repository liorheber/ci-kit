package config

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestPolicySchema(t *testing.T) {
	var schema struct {
		ID string `json:"$id"`
	}
	if err := json.Unmarshal([]byte(Schema), &schema); err != nil || schema.ID != SchemaURL || !strings.Contains(DefaultYAML(), "$schema="+schema.ID) {
		t.Fatal(schema, err)
	}
	if _, err := ValidateFile("../..", ".ci-kit.yml"); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		ScaffoldYAML(KnownPresets()),
		"presets: [go]\nforbidden: [{id: go-no-ioutil, disabled: true}]",
		"jev: {rules: [{id: test, instructions: Check}]}\njev_rules: [{id: old, instructions: Check}]",
		"decision_rules: [{id: risk, type: choice, instructions: Check, fail_choices: [high]}]",
		"visual_diff: {stories: [{files: ['src/**'], paths: ['/iframe.html?id=card']}]}",
	} {
		if err := validate([]byte(raw)); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
	// Keep the copyable policy examples executable.
	for _, guide := range []string{"lint", "license", "test-check"} {
		doc, err := os.ReadFile("../../docs/" + guide + ".md")
		if err != nil {
			t.Fatal(err)
		}
		for _, block := range strings.Split(string(doc), "```yaml\n")[1:] {
			text, _, _ := strings.Cut(block, "```")
			if err := validate([]byte(text)); err != nil {
				t.Errorf("invalid docs/%s.md example: %v\n%s", guide, err, text)
			}
		}
	}
}

func TestInvalidPolicy(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"ignore: node_modules", "/ignore"},
		{"file_types: ['*.py']", "/file_types/0"},
		{"presets: [python]", "/presets"},
		{"targets: {typo: {paths: ['**']}}", "unknown or disabled"},
		{"forbidden: [{id: rule, pattern: x, file_typo: [x], message: check}]", "file_typo"},
		{"tokens: [{id: broken, pattern: '['}]", "broken"},
		{"layers: [{name: bad, cannot_import: [lib], import_pattern: 'import'}]", "capture group"},
		{"limits: [{id: huge, max_bytes: .inf}]", "JSON compatible"},
		{"pairs: [{id: bad, paths: ['**']}]", "require_changed"},
		{"decision_rules: [{id: invalid, instructions: check, warn_threshold: .nan}]", "JSON compatible"},
		{"decision_rules: [{id: invalid, instructions: check, warn_threshold: 0.99}]", "warn_threshold"},
		{"decision_rules: [{id: test, questions: [{question: check, weith: 2}]}]", "weith"},
		{"visual_diff: {stories: [{files: ['**'], paths: ['//other']}]}", "/paths/0"},
		{"version: 1\n---\nversion: 1", "single YAML"},
	} {
		if err := validate([]byte(tc.raw)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %s", tc.raw, err, tc.want)
		}
	}
}

func TestPresetTargets(t *testing.T) {
	cfg, err := Parse([]byte(`
presets: [typescript, go]
targets:
  ts-no-debugger: {file_types: [vue, astro], exclude: ["generated/**"]}
  ts-untyped-escape: {paths: ["ui/**/*.vue"]}
  go-tests-with-behavior: {file_types: [tmpl]}
  go-no-ioutil: {exclude: []}
`))
	if err != nil {
		t.Fatal(err)
	}
	debug := cfg.Forbidden[1]
	if debug.ID != "ts-no-debugger" || debug.Pattern == "" || len(debug.Paths) != 0 || len(debug.FileTypes) != 2 || len(debug.Exclude) != 1 {
		t.Fatal(debug)
	}
	if r := cfg.Jev.Rules[0]; len(r.WhenChanged) != 0 || len(r.Paths) != 1 || r.Instructions == "" {
		t.Fatal(r)
	}
	if r := cfg.Pairs[0]; len(r.WhenChanged) != 0 || len(r.FileTypes) != 1 || len(r.RequireChanged) != 1 {
		t.Fatal(r)
	}
	if r := cfg.Forbidden[2]; len(r.Exclude) != 0 || len(r.Paths) != 1 {
		t.Fatal(r)
	}
	original, _ := Parse([]byte("presets: [typescript]"))
	if len(original.Forbidden[1].Paths) == 0 {
		t.Fatal("mutated built-in preset")
	}
}
