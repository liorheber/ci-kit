package config

import (
	"strings"
	"testing"
)

func TestParseDefaultThresholds(t *testing.T) {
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
	if len(cfg.Jev.Rules) != 1 {
		t.Fatalf("rules=%d", len(cfg.Jev.Rules))
	}
	if cfg.Jev.Rules[0].FailThreshold == nil || *cfg.Jev.Rules[0].FailThreshold != 0.85 ||
		cfg.Jev.Rules[0].WarnThreshold == nil || *cfg.Jev.Rules[0].WarnThreshold != 0.65 {
		t.Fatalf("thresholds=%v %v", cfg.Jev.Rules[0].FailThreshold, cfg.Jev.Rules[0].WarnThreshold)
	}
}

func TestRejectsUnknownVersion(t *testing.T) {
	if _, err := Parse([]byte("version: 9\n")); err == nil {
		t.Fatal("expected error")
	}
}

func TestParseJevBaseURLPolicy(t *testing.T) {
	allowed := []string{
		"https://api.typesafe.ai",
		"https://api.typesafe.ai/",
		"  HTTPS://API.TYPESAFE.AI/  ",
	}
	for _, raw := range allowed {
		if _, err := Parse([]byte("version: 1\njev:\n  base_url: " + raw + "\n")); err != nil {
			t.Fatalf("expected canonical base_url %q to be allowed, got: %v", raw, err)
		}
	}

	rejected := []string{
		"http://127.0.0.1:8080",
		"https://evil.example.test",
		"http://api.typesafe.ai",
		"https://api.typesafe.ai.evil.test",
		"https://user:pass@api.typesafe.ai",
		"https://api.typesafe.ai/custom",
	}
	for _, raw := range rejected {
		_, err := Parse([]byte("version: 1\njev:\n  base_url: " + raw + "\n"))
		if err == nil {
			t.Fatalf("expected untrusted base_url %q to be rejected", raw)
		}
		if !strings.Contains(err.Error(), "--base-url") || !strings.Contains(err.Error(), "JEV_BASE_URL") {
			t.Fatalf("expected error for %q to mention --base-url and JEV_BASE_URL, got: %v", raw, err)
		}
	}
}

func TestDefaultYAMLOmitsBaseURL(t *testing.T) {
	if strings.Contains(DefaultYAML(), "base_url") {
		t.Fatalf("DefaultYAML should not emit base_url:\n%s", DefaultYAML())
	}
}

func TestParseVisualDiffStoryPathsValid(t *testing.T) {
	cfg, err := Parse([]byte(`
version: 1
visual_diff:
  stories:
    - files: ["src/ui/**"]
      paths:
        - "/"
        - "/iframe.html?id=button--primary&viewMode=story"
        - "/iframe.html?id=button--primary&viewMode=story#top"
        - "iframe.html?id=foo"
        - "pages/pricing?plan=pro#faq"
`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cfg.Visual.Stories) != 1 || len(cfg.Visual.Stories[0].Paths) != 5 {
		t.Fatalf("stories=%#v", cfg.Visual.Stories)
	}
}

func TestParseVisualDiffStoryPathsRejectsUnsafe(t *testing.T) {
	cases := []struct {
		name string
		path string
	}{
		{"empty", `""`},
		{"whitespace", `"   "`},
		{"leading whitespace", `" /iframe.html"`},
		{"trailing whitespace", `"/iframe.html "`},
		{"file scheme", `"file:///etc/passwd"`},
		{"uppercase FILE scheme", `"FILE:///etc/passwd"`},
		{"http scheme", `"http://127.0.0.1:8080/ssrf"`},
		{"uppercase HTTP scheme", `"HTTP://127.0.0.1:8080/ssrf"`},
		{"https scheme", `"https://evil.example/path"`},
		{"data scheme", `"data:text/html,<h1>hi</h1>"`},
		{"javascript scheme", `"javascript:alert(1)"`},
		{"scheme-relative", `"//evil.example/path"`},
		{"backslash trick", `"/\\evil.example"`},
		{"double backslash", `"\\\\evil.example\\share"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := "version: 1\nvisual_diff:\n  stories:\n    - files: [\"src/ui/**\"]\n      paths:\n        - " + tc.path + "\n"
			if _, err := Parse([]byte(raw)); err == nil {
				t.Fatalf("expected error for path %s", tc.path)
			}
		})
	}
}

func TestParseEmptyAndDefaultYAML(t *testing.T) {
	for _, raw := range []string{"", "\n", "# comment only\n"} {
		cfg, err := Parse([]byte(raw))
		if err != nil {
			t.Fatalf("expected empty YAML %q to parse, got: %v", raw, err)
		}
		if cfg.Version != 1 {
			t.Fatalf("expected default version 1, got %d", cfg.Version)
		}
	}
	if _, err := Parse([]byte(DefaultYAML())); err != nil {
		t.Fatalf("DefaultYAML should be valid under strict decoding: %v", err)
	}
	if _, err := Parse([]byte(ScaffoldYAML(KnownPresets()))); err != nil {
		t.Fatalf("all built-in presets should be valid under strict decoding: %v", err)
	}
}

func TestParseRejectsUnknownYAMLKeys(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"top-level typo", "version: 1\nforbiden:\n  - id: x\n    pattern: foo\n    message: bar\n"},
		{"jev rule typo", "version: 1\njev:\n  rules:\n    - id: r1\n      instructions: q?\n      fail_treshold: 0.8\n"},
		{"layer typo", "version: 1\nlayers:\n  - name: ui\n    paths: ['src/**']\n    cannot-import: ['db/**']\n"},
		{"limit typo", "version: 1\nlimits:\n  - id: l1\n    max-lines: 100\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse([]byte(tc.raw)); err == nil {
				t.Fatalf("expected unknown key error for %s", tc.name)
			}
		})
	}
}

func TestParseValidatesSeverities(t *testing.T) {
	valid := `
version: 1
forbidden:
  - id: f1
    pattern: foo
    message: no foo
    severity: error
  - id: f2
    pattern: bar
    message: no bar
    severity: warning
  - id: f3
    pattern: baz
    message: no baz
layers:
  - name: ui
    paths: ["src/ui/**"]
    cannot_import: ["src/db/**"]
    severity: warning
tokens:
  - id: t1
    pattern: old-token
    severity: error
pairs:
  - id: p1
    when_changed: ["a.go"]
    require_changed: ["a_test.go"]
    message: add test
    severity: warning
limits:
  - id: l1
    max_lines: 100
    severity: error
`
	if _, err := Parse([]byte(valid)); err != nil {
		t.Fatalf("expected valid severities to parse, got: %v", err)
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{"forbidden", "version: 1\nforbidden:\n  - id: f1\n    pattern: foo\n    message: no foo\n    severity: warn\n"},
		{"layers", "version: 1\nlayers:\n  - name: ui\n    paths: ['a']\n    cannot_import: ['b']\n    severity: fatal\n"},
		{"tokens", "version: 1\ntokens:\n  - id: t1\n    pattern: foo\n    severity: info\n"},
		{"pairs", "version: 1\npairs:\n  - id: p1\n    when_changed: ['a']\n    require_changed: ['b']\n    message: m\n    severity: warn\n"},
		{"limits", "version: 1\nlimits:\n  - id: l1\n    max_lines: 10\n    severity: err\n"},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.raw))
			if err == nil || !strings.Contains(err.Error(), "severity") {
				t.Fatalf("expected severity error for %s, got: %v", tc.name, err)
			}
		})
	}
}

func TestParseValidatesRegexesAndFlagsEagerly(t *testing.T) {
	valid := `
version: 1
forbidden:
  - id: f1
    pattern: "^foo.*bar$"
    flags: imsU
    message: no foo
tokens:
  - id: t1
    pattern: "color:\\s*#fff"
    flags: i
`
	if _, err := Parse([]byte(valid)); err != nil {
		t.Fatalf("expected valid regexes/flags to parse, got: %v", err)
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{"forbidden bad regex", "version: 1\nforbidden:\n  - id: f1\n    pattern: '[unclosed'\n    message: bad\n"},
		{"forbidden bad flag", "version: 1\nforbidden:\n  - id: f1\n    pattern: 'foo'\n    flags: ig\n    message: bad\n"},
		{"tokens bad regex", "version: 1\ntokens:\n  - id: t1\n    pattern: '(unclosed'\n"},
		{"tokens bad flag", "version: 1\ntokens:\n  - id: t1\n    pattern: 'foo'\n    flags: g\n"},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse([]byte(tc.raw)); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestParsePreservesZeroThresholdsAndEnforcesBounds(t *testing.T) {
	cfg, err := Parse([]byte(`
version: 1
jev:
  rules:
    - id: warn-all
      instructions: Any risk?
      warn_threshold: 0
    - id: fail-all
      instructions: Always flag?
      warn_threshold: 0
      fail_threshold: 0
`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Jev.Rules[0].WarnThreshold == nil || *cfg.Jev.Rules[0].WarnThreshold != 0 {
		t.Fatalf("expected warn_threshold 0 to be preserved, got %v", cfg.Jev.Rules[0].WarnThreshold)
	}
	if cfg.Jev.Rules[0].FailThreshold == nil || *cfg.Jev.Rules[0].FailThreshold != 0.85 {
		t.Fatalf("expected fail_threshold default 0.85, got %v", cfg.Jev.Rules[0].FailThreshold)
	}
	if cfg.Jev.Rules[1].FailThreshold == nil || *cfg.Jev.Rules[1].FailThreshold != 0 {
		t.Fatalf("expected fail_threshold 0 to be preserved, got %v", cfg.Jev.Rules[1].FailThreshold)
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{"negative warn", "version: 1\njev:\n  rules:\n    - id: r1\n      instructions: q?\n      warn_threshold: -0.1\n"},
		{"negative fail", "version: 1\njev:\n  rules:\n    - id: r1\n      instructions: q?\n      fail_threshold: -0.1\n"},
		{"warn > 1", "version: 1\njev:\n  rules:\n    - id: r1\n      instructions: q?\n      warn_threshold: 1.1\n"},
		{"fail > 1", "version: 1\njev:\n  rules:\n    - id: r1\n      instructions: q?\n      fail_threshold: 1.2\n"},
		{"warn > fail", "version: 1\njev:\n  rules:\n    - id: r1\n      instructions: q?\n      fail_threshold: 0.5\n      warn_threshold: 0.7\n"},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse([]byte(tc.raw)); err == nil {
				t.Fatalf("expected threshold error for %s", tc.name)
			}
		})
	}
}

func TestParseRejectsDuplicateRuleIDs(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"jev.rules", "version: 1\njev:\n  rules:\n    - id: dup\n      instructions: a?\n    - id: dup\n      instructions: b?\n"},
		{"jev.rules and jev_rules", "version: 1\njev:\n  rules:\n    - id: dup\n      instructions: a?\njev_rules:\n  - id: dup\n    instructions: b?\n"},
		{"forbidden", "version: 1\nforbidden:\n  - id: dup\n    pattern: a\n    message: a\n  - id: dup\n    pattern: b\n    message: b\n"},
		{"layers", "version: 1\nlayers:\n  - name: ui\n    paths: ['a']\n    cannot_import: ['b']\n  - name: ui\n    paths: ['c']\n    cannot_import: ['d']\n"},
		{"tokens", "version: 1\ntokens:\n  - id: dup\n    pattern: a\n  - id: dup\n    pattern: b\n"},
		{"pairs", "version: 1\npairs:\n  - id: dup\n    when_changed: ['a']\n    require_changed: ['b']\n    message: m\n  - id: dup\n    when_changed: ['c']\n    require_changed: ['d']\n    message: m\n"},
		{"limits", "version: 1\nlimits:\n  - id: dup\n    max_lines: 10\n  - id: dup\n    max_bytes: 100\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.raw))
			if err == nil || !strings.Contains(err.Error(), "duplicate") {
				t.Fatalf("expected duplicate error for %s, got: %v", tc.name, err)
			}
		})
	}
}

func TestParseRejectsIncompleteDeterministicRules(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"tokens missing pattern", "version: 1\ntokens:\n  - id: t1\n    message: deprecated\n"},
		{"layers missing name", "version: 1\nlayers:\n  - paths: ['src/ui/**']\n    cannot_import: ['src/db/**']\n"},
		{"layers missing paths", "version: 1\nlayers:\n  - name: ui\n    cannot_import: ['src/db/**']\n"},
		{"layers missing cannot_import", "version: 1\nlayers:\n  - name: ui\n    paths: ['src/ui/**']\n"},
		{"pairs missing when_changed", "version: 1\npairs:\n  - id: p1\n    require_changed: ['a_test.go']\n    message: need test\n"},
		{"pairs missing require_changed", "version: 1\npairs:\n  - id: p1\n    when_changed: ['a.go']\n    message: need test\n"},
		{"pairs missing message", "version: 1\npairs:\n  - id: p1\n    when_changed: ['a.go']\n    require_changed: ['a_test.go']\n"},
		{"limits missing bounds", "version: 1\nlimits:\n  - id: l1\n    paths: ['**/*.go']\n"},
		{"limits negative max_lines", "version: 1\nlimits:\n  - id: l1\n    max_lines: -1\n"},
		{"limits negative max_bytes", "version: 1\nlimits:\n  - id: l1\n    max_bytes: -5\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse([]byte(tc.raw)); err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}
}
