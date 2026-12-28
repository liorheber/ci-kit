package jevlint

import (
	"errors"
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/diffparse"
	"github.com/liorheber/ci-kit/internal/githubx"
)

func TestInlineReviewUsesAddedLinesAndPreservesReport(t *testing.T) {
	dir := traceFixture(t)
	r, err := Run(Options{Command: "lint", Cwd: dir, Base: "HEAD^", Offline: true})
	if err != nil {
		t.Fatal(err)
	}
	diffs, err := diffparse.Load(dir, r.Base, r.Head)
	if err != nil {
		t.Fatal(err)
	}
	pr := &githubx.PullRequest{HeadSHA: r.Head}
	post := func(_ *githubx.PullRequest, token string, lines []githubx.ReviewLine) error {
		if token != "test" || len(lines) != 1 {
			t.Fatalf("unexpected batch %+v", lines)
		}
		line := lines[0]
		if line.Path != "src/a #1.ts" || line.Line != 1 || line.Side != "RIGHT" || !strings.Contains(line.Body, "Remove the debugger.") || strings.Contains(line.Body, "never-export-this-line") {
			t.Fatal(line)
		}
		return nil
	}
	body := reviewBody(r, diffs, pr, "test", post)
	if !strings.Contains(body, "1 line flagged inline") || strings.Contains(body, "Remove the debugger.") || !strings.Contains(body, "Update docs.") || len(r.Findings) != 4 || r.OK {
		t.Fatal(body)
	}
	for _, tc := range []struct {
		head    string
		err     error
		skipped bool
	}{
		{r.Head, githubx.ErrStaleReview, true}, {r.Head, errors.New("HTTP 422"), false}, {"different", nil, false},
	} {
		pr.HeadSHA = tc.head
		body = reviewBody(r, diffs, pr, "test", func(*githubx.PullRequest, string, []githubx.ReviewLine) error {
			if pr.HeadSHA != r.Head {
				t.Fatal("tried to attach to a different revision")
			}
			return tc.err
		})
		if tc.skipped && body != "" || !tc.skipped && (!strings.Contains(body, "Remove the debugger.") || strings.Contains(body, "flagged inline")) {
			t.Fatal(body)
		}
	}
}

func TestGroupReviewByExactLocation(t *testing.T) {
	diffs := diffparse.ParseUnified("diff --git a/old b/new\n--- a/old\n+++ b/new\n@@ -3,2 +3,2 @@\n keep\n-before\n+after\n")
	findings := []Finding{
		{File: "new", Line: 4, Severity: "warning", RuleID: "warn", Message: "Second"},
		{File: "new", Line: 4, Severity: "error", RuleID: "block", Message: "First @team\n<img>"},
		{File: "old", Line: 4}, {File: "new", Line: 3}, {File: "new"}, {Kind: "decision", File: "new", Line: 4},
	}
	lines, rest := splitReview(findings, diffs)
	if len(lines) != 1 || len(rest) != 4 || lines[0].Path != "new" || lines[0].Line != 4 {
		t.Fatal(lines, rest)
	}
	body := lines[0].Body
	if !strings.Contains(body, "First") || !strings.Contains(body, "Second") || strings.Index(body, "First") > strings.Index(body, "Second") || strings.Contains(body, "@team") || strings.Contains(body, "<img>") {
		t.Fatal(body)
	}
}

func TestReviewLimitAndCompactStatus(t *testing.T) {
	h := diffparse.Hunk{}
	var findings []Finding
	for i := 1; i <= 21; i++ {
		h.Lines = append(h.Lines, diffparse.Line{Kind: diffparse.KindAdd, NewLine: i})
		findings = append(findings, Finding{File: "a", Line: i, RuleID: "lint", Message: "Remove the debug output.", Severity: "warning"})
	}
	findings[20].Severity = "error"
	lines, rest := splitReview(findings, []diffparse.FileDiff{{Path: "a", Hunks: []diffparse.Hunk{h}}})
	if len(lines) != 20 || lines[0].Line != 21 || len(rest) != 1 || rest[0].Line != 20 {
		t.Fatal(lines, rest)
	}
	body := commentMarkdown(Report{OK: true, Warnings: 1, DeterministicRules: 12}, 1)
	if strings.Count(body, "\n") != 1 || !strings.Contains(body, "flagged inline") || strings.Contains(body, "<details>") {
		t.Fatal(body)
	}
}

func TestPostLintSkipReasons(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("INPUT_GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_REPOSITORY", "")
	t.Setenv("GITHUB_EVENT_PATH", "")

	if got := postLint(Report{}, nil, "", ""); got != "skipped (missing token)" {
		t.Fatalf("missing token got %q", got)
	}
	if got := postLint(Report{}, nil, "tok", ""); got != "skipped (no pull request context)" {
		t.Fatalf("missing PR context got %q", got)
	}
}
