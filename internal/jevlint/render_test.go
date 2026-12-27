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
