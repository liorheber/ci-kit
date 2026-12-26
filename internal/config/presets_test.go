package config

import "testing"

func TestPresetsLoadAndOverride(t *testing.T) {
	cfg, err := Parse([]byte(`
version: 1
presets: [go, security]
disable: [go-panic-library]
forbidden:
  - id: go-no-ioutil
    pattern: '"io/ioutil"'
    message: overridden ioutil rule
    paths: ["**/*.go"]
jev_rules:
  - id: risky-migration
    description: Flag unsafe schema changes without a safe rollout path
    fail_threshold: 0.75
    warn_threshold: 0.50
    questions:
      - question: "Does this diff alter or drop an existing database column or table?"
        weight: 0.50
      - question: "Does this change lack a safe default or backfill for existing rows?"
        weight: 0.35
      - question: "Is a rollback plan or migration test missing from this PR?"
        weight: 0.15
`))
	if err != nil {
		t.Fatal(err)
	}
	foundIoutil := false
	foundPanic := false
	for _, rule := range cfg.Forbidden {
		if rule.ID == "go-no-ioutil" {
			foundIoutil = true
			if rule.Message != "overridden ioutil rule" {
				t.Fatalf("override failed: %#v", rule)
			}
		}
		if rule.ID == "go-panic-library" {
			foundPanic = true
		}
	}
	if !foundIoutil {
		t.Fatal("expected go preset forbidden rule")
	}
	if foundPanic {
		t.Fatal("disabled preset rule should be dropped")
	}
	foundWeighted := false
	for _, rule := range cfg.Jev.Rules {
		if rule.ID == "risky-migration" {
			foundWeighted = true
			if len(rule.Questions) != 3 {
				t.Fatalf("questions=%d", len(rule.Questions))
			}
		}
	}
	if !foundWeighted {
		t.Fatal("expected jev_rules weighted rule")
	}
}

func TestRejectsInvalidWeightedRule(t *testing.T) {
	_, err := Parse([]byte(`
version: 1
jev_rules:
  - id: bad
    questions:
      - question: ""
        weight: 1
`))
	if err == nil {
		t.Fatal("expected empty question error")
	}
	_, err = Parse([]byte(`
version: 1
jev_rules:
  - id: bad-weight
    questions:
      - question: "Does this fail?"
        weight: -1
`))
	if err == nil {
		t.Fatal("expected negative weight error")
	}
}

func TestUnknownPreset(t *testing.T) {
	if _, err := Parse([]byte("version: 1\npresets: [nope]\n")); err == nil {
		t.Fatal("expected unknown preset")
	}
}

func TestSingleQuestionShorthandStillWorks(t *testing.T) {
	cfg, err := Parse([]byte(`
version: 1
jev:
  rules:
    - id: swallowed-errors
      type: noul
      instructions: Does this change swallow errors silently?
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Jev.Rules[0].Instructions == "" || cfg.Jev.Rules[0].MultiQuestion() {
		t.Fatalf("rule=%#v", cfg.Jev.Rules[0])
	}
}
