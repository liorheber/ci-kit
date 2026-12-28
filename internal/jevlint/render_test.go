package jevlint

import (
	"strings"
	"testing"
)

func TestLintCoverageCollapsedBelowResult(t *testing.T) {
	r := Report{Command: "lint", OK: true, DeterministicRules: 1, Trace: []RuleTrace{{RuleID: "demo-rule"}}}
	md := Markdown(r)
	if !strings.HasPrefix(md, "## Lint passed") || !strings.Contains(md, "<details><summary>Rule coverage</summary>") || !strings.Contains(md, "demo-rule") || !strings.Contains(md, "</details>") || strings.Contains(Human(r), "<details>") {
		t.Fatal(md)
	}
}

func TestRenderErrorAndCommentStatus(t *testing.T) {
	r := Report{
		Command:            "lint",
		OK:                 false,
		DeterministicRules: 1,
		Error:              "provider timeout [bad](https://example.invalid)\n::error::spoof",
		Comment:            "skipped (missing token)",
	}
	human := Human(r)
	if !strings.Contains(human, "Lint failed") || !strings.Contains(human, "provider timeout") || !strings.Contains(human, "PR comment · skipped (missing token)") {
		t.Fatalf("unexpected human output:\n%s", human)
	}
	if strings.Contains(human, "--fail-on-warning") || strings.Contains(human, "\n::error::") {
		t.Fatalf("human output had misleading warning or unescaped command:\n%s", human)
	}
	md := Markdown(r)
	if !strings.Contains(md, "## Lint failed") || !strings.Contains(md, "**Error:**") || strings.Contains(md, "[bad](https://example.invalid)") || strings.Contains(md, "PR comment ·") {
		t.Fatalf("unexpected markdown output:\n%s", md)
	}
	cm := commentMarkdown(r, 0)
	if !strings.Contains(cm, "### Lint · Failed") || !strings.Contains(cm, "**Error** ·") || strings.Contains(cm, "[bad](https://example.invalid)") {
		t.Fatalf("unexpected comment markdown:\n%s", cm)
	}
}
