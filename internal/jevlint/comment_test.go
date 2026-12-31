package jevlint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/liorheber/ci-kit/internal/config"
)

func TestCommentAdvisory(t *testing.T) {
	r := Report{
		Command: "lint", OK: true, Warnings: 1, ChangedFiles: 17, Base: "d43f15d2", Head: "664b6901",
		DecisionRules: 1, JevProvider: "vercel", JevModel: "demo", JevRequests: 1,
		JevResults: []RuleEval{{RuleID: "coverage", Score: .571, Questions: []QuestionScore{
			{Question: "Does runtime behavior change?", Weight: .55, Probability: .98, Value: .98},
			{Question: "Is there a relevant test?", Weight: .45, Probability: .93, Value: .07, Invert: true},
		}}},
		Findings: []Finding{{RuleID: "coverage", Severity: "warning"}},
	}
	r.traceDecisions([]config.JevRule{{
		ID: "coverage", Type: "noul", Message: "Check the tests for the changed behavior.", WarnThreshold: f64(.55), FailThreshold: f64(.80),
	}}, map[string]*decisionMatch{"coverage": {files: 8}}, r.Findings)
	md := commentMarkdown(r, 0)
	visible, details, _ := strings.Cut(md, "<details>")
	if strings.TrimSpace(visible) != "### Lint · Passed · 1 warning\n\n**AI advisory** · Check the tests for the changed behavior." ||
		strings.Count(md, "<details>") != 1 || strings.Contains(md, "largest contribution") || !strings.Contains(Markdown(r), "largest contribution") {
		t.Fatal(md)
	}
	for _, want := range []string{"17 changed files", "Warning details · 1 rule ran", "vercel/demo", "`coverage`", "Score 0.571 · warning threshold 0.550", "98% yes", "Does runtime behavior change?", "93% yes", "Is there a relevant test?", "weight 0.45, inverted"} {
		if !strings.Contains(details, want) {
			t.Errorf("missing %q in %s", want, details)
		}
	}
	r.OK, r.Truncated = false, true
	visible, _, _ = strings.Cut(commentMarkdown(r, 0), "<details>")
	if !strings.Contains(visible, "Lint · Failed") || !strings.Contains(visible, "--fail-on-warning") || !strings.Contains(visible, "partial diff") || strings.Contains(visible, "Advisory") {
		t.Fatal(visible)
	}
}

func TestCommentOfflineFindings(t *testing.T) {
	t.Setenv("GITHUB_REPOSITORY", "octo/app")
	r, err := Run(Options{Command: "lint", Cwd: traceFixture(t), Base: "HEAD^", Explain: true, Offline: true})
	if err != nil {
		t.Fatal(err)
	}
	md := commentMarkdown(r, 0)
	visible, details, _ := strings.Cut(md, "<details>")
	for _, want := range []string{"### Lint · Failed", "offline mode", "Remove the debugger.", "[`src/a #1.ts:1`](https://github.com/octo/app/blob/" + r.Head + "/src/a%20%231.ts#L1)", "Update docs."} {
		if !strings.Contains(visible, want) {
			t.Errorf("missing %q in %s", want, visible)
		}
	}
	if strings.Index(visible, "**Error**") > strings.Index(md, "**Warning**") || strings.Contains(md, "never-export-this-line") || !strings.Contains(details, "5 rules ran · 2 skipped") || !strings.Contains(details, "tests/a.ts") || !strings.Contains(details, "Reduce this file by at least 1 line.") {
		t.Fatal(md)
	}
}

func TestCommentCoverage(t *testing.T) {
	for _, tc := range []struct {
		r           Report
		title, note string
	}{
		{Report{OK: true, SkipReason: "no_rules", JevSkipped: true}, "No checks ran", "ci-kit init"},
		{Report{OK: true, Trace: []RuleTrace{{Status: "skipped", Reason: "out_of_scope", RuleID: "docs"}}}, "No checks ran", "out of scope"},
		{Report{OK: true, JevSkipped: true, DecisionRules: 1, SkipReason: "missing_api_key"}, "No checks ran", "no API key"},
		{Report{OK: true, DeterministicRules: 2}, "Passed", "2 rules ran"},
	} {
		md := commentMarkdown(tc.r, 0)
		if !strings.HasPrefix(md, "### Lint · "+tc.title) || !strings.Contains(md, tc.note) {
			t.Fatal(md)
		}
	}
}

func TestCommentBoundsAndEscapes(t *testing.T) {
	unsafe := "</details>\n### injected <img> @team [click](bad) `\x1b"
	r := Report{Errors: 30, Trace: []RuleTrace{{RuleID: unsafe, Witness: unsafe}}}
	for range 30 {
		r.Findings = append(r.Findings, Finding{File: unsafe, RuleID: unsafe, Message: unsafe + strings.Repeat("語", 5000), Evidence: unsafe, URL: "https://github.com/o/p/)\n<img>"})
	}
	md := commentMarkdown(r, 0)
	if len(md) > 60000 || !utf8.ValidString(md) || strings.Count(md, "</details>") != 1 || !strings.Contains(md, "additional findings in the lint job") {
		t.Fatal(len(md))
	}
	for _, bad := range []string{"\n### injected", "<img>", "@team", "[click](", "\x1b", "https://github.com/"} {
		if strings.Contains(md, bad) {
			t.Errorf("found unsafe %q", bad)
		}
	}
}

func TestCommentIncompleteDecision(t *testing.T) {
	r := Report{
		Errors: 1, DecisionRules: 1, JevResults: []RuleEval{{RuleID: "risk", Questions: []QuestionScore{{Question: "Partial answer?", Probability: .8}}}},
		Findings: []Finding{{Kind: "decision", RuleID: "risk", Severity: "error", Message: "No answer for risk.", Remediation: "Retry the decision.", Evidence: incompleteDecision}},
	}
	md := commentMarkdown(r, 0)
	if !strings.Contains(md, "No answer for risk. Retry the decision.") || !strings.Contains(md, incompleteDecision) || strings.Contains(md, "80% yes") {
		t.Fatal(md)
	}
}

func TestCommentLinksWholeDiffDecisionOnlyForCurrentPR(t *testing.T) {
	event := filepath.Join(t.TempDir(), "event.json")
	if err := os.WriteFile(event, []byte(`{"pull_request":{"number":46,"head":{"sha":"abc"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_EVENT_PATH", event)
	t.Setenv("GITHUB_REPOSITORY", "octo/app")
	r := Report{Head: "abc", OK: true, Warnings: 1, DecisionRules: 1, Findings: []Finding{{Kind: "decision", Severity: "warning", RuleID: "tests", Message: "Check exit codes."}}}
	if md := commentMarkdown(r, 0); !strings.Contains(md, "[Files changed](https://github.com/octo/app/pull/46/files)") {
		t.Fatal(md)
	}
	r.Head = "old"
	if md := commentMarkdown(r, 0); strings.Contains(md, "/pull/46/files") {
		t.Fatal(md)
	}
}
