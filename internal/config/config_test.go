package config

import "testing"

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
