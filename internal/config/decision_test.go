package config

import (
	"strings"
	"testing"
)

func TestDecisionRuleMigration(t *testing.T) {
	cfg, err := Parse([]byte(`
presets: [go]
decision:
  provider: OpenAI
  rules:
    - id: go-swallowed-errors
      type: boolean
      instructions: Check the override
decision_rules:
  - id: weighted
    questions:
      - question: Does this need review?
jev_rules:
  - id: earlier
    instructions: Is there data loss?
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Jev.Provider != "openai" || len(cfg.Jev.Rules) != 4 || cfg.Jev.Rules[1].Instructions != "Check the override" || cfg.Jev.Rules[2].Questions[0].Weight != 1 {
		t.Fatalf("merged rules: %#v", cfg.Jev)
	}
	if _, err := Parse([]byte(DefaultYAML())); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		"decision: {provider: anthropic}\njev: {provider: vercel}",
		"decision: {provider: unknown}",
		"decision: {base_url: 'https://example.test'}",
		"decision_rules: [{id: one, instructions: check, fail_threshold: 1.1}]",
		"decision_rules: [{id: one, instructions: check, warn_threshold: .nan}]",
		"decision_rules: [{id: one, questions: [{question: check, weight: .inf}]}]",
		"decision_rules: [{id: one, instructions: check}]\njev_rules: [{id: one, instructions: again}]",
	} {
		if _, err := Parse([]byte(raw)); err == nil || !strings.Contains(err.Error(), "decision") {
			t.Errorf("expected decision config error for %q, got %v", raw, err)
		}
	}
}
