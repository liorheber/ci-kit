package visualdiff

import (
	"strings"
	"testing"
)

func TestMarkdownReport(t *testing.T) {
	md := Markdown(Report{
		Results:        []TargetResult{{ID: "button--primary", Status: "fail", DiffPixels: 12, MismatchRatio: 0.01}},
		Failures:       1,
		ChangedUIFiles: []string{"src/ui/Button.tsx"},
	})
	if !strings.Contains(md, "Visual diff") || !strings.Contains(md, "button--primary") {
		t.Fatalf("md=%s", md)
	}
	if FindStoryIndex("storybook-static")[0] == "" {
		t.Fatal("index")
	}
}

func TestMarkdownEscapesUntrustedFields(t *testing.T) {
	md := Markdown(Report{
		Results: []TargetResult{{
			ID:            "story|id`[x](#m)`\nline",
			Status:        "fail|bad`tick`\nnext",
			DiffPixels:    5,
			MismatchRatio: 0.05,
		}},
		Failures:       1,
		ChangedUIFiles: []string{"src/ui/Btn`[link](#m)`.tsx"},
		Error:          "[err-link](https://example.invalid) <details>err</details>\n# Fake heading\n/approve",
	})

	for _, forbidden := range []string{
		"`src/ui/Btn`[link](#m)`.tsx`",
		"[err-link](https://example.invalid)",
		"<details>err</details>",
		"\n# Fake heading",
		"\n/approve",
	} {
		if strings.Contains(md, forbidden) {
			t.Fatalf("visualdiff markdown contained unescaped %q:\n%s", forbidden, md)
		}
	}
	if !strings.Contains(md, "`` src/ui/Btn`[link](#m)`.tsx ``") {
		t.Fatalf("expected multi-backtick code span for changed UI file:\n%s", md)
	}
	if !strings.Contains(md, "`` story\\|id`[x](#m)` line ``") {
		t.Fatalf("expected escaped target ID in table:\n%s", md)
	}
	if !strings.Contains(md, "`` fail\\|bad`tick` next ``") {
		t.Fatalf("expected escaped status in table:\n%s", md)
	}
}
