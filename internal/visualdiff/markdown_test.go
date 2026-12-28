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

func TestMarkdownIncludesSanitizedErrorTargetMessageAndHumanCommentStatus(t *testing.T) {
	r := Report{
		Results: []TargetResult{{
			ID:      "button--error",
			Status:  "error",
			Message: "capture timeout [click](https://example.invalid) <img src=x> @team\n::error::injected",
		}},
		Failures: 1,
		Errors:   1,
		Comment:  "skipped (missing token)",
	}
	md := Markdown(r)
	if !strings.Contains(md, "### Target 1 · `button--error`") {
		t.Fatalf("expected target error section:\n%s", md)
	}
	if !strings.Contains(md, "capture timeout") {
		t.Fatalf("expected error message in markdown:\n%s", md)
	}
	for _, forbidden := range []string{
		"[click](https://example.invalid)",
		"<img src=x>",
		"@team",
		"\n::error::",
	} {
		if strings.Contains(md, forbidden) {
			t.Fatalf("markdown contained unescaped %q:\n%s", forbidden, md)
		}
	}
	human := Human(r)
	if !strings.Contains(human, "PR comment · skipped (missing token)") {
		t.Fatalf("expected PR comment status in Human output:\n%s", human)
	}
	emptyHuman := Human(Report{Comment: "skipped (no pull request context)"})
	if !strings.Contains(emptyHuman, "PR comment · skipped (no pull request context)") {
		t.Fatalf("expected PR comment status in empty Human output:\n%s", emptyHuman)
	}
}
