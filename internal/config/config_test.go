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
	if cfg.Jev.Rules[0].FailThreshold != 0.85 || cfg.Jev.Rules[0].WarnThreshold != 0.65 {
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
