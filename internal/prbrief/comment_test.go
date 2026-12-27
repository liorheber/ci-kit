package prbrief

import (
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/review"
)

func TestCommentLeadsWithSelectedFileAndRetainsRisks(t *testing.T) {
	b := Brief{BlastRadius: BlastRadius{FileCount: 3}, TestGaps: 1, Intent: "private description", ReviewPlan: []ReviewItem{
		{Path: "schema.sql", Reason: "Possible data loss", Check: "Rehearse a restore.", priority: 10},
		{Path: "cmd/checkout.go", Line: 4, URL: "https://github.com/org/repo/blob/sha/cmd/checkout.go#L4", Reason: "Behavior change", Command: "go test ./cmd", Check: "Check output.", Callers: []Reference{{Path: "cmd/main.go", Line: 8}}},
		{Path: "lib/fees.go", Reason: "Calculation changed", Check: "Check rounding.", TestStatus: "removed"},
	}}
	a := &review.Analysis{LLM: &review.Provider{Name: "vercel", Model: "example"}, Advice: &review.Advice{Target: 2, Focus: "Will old arguments work? @team", Verification: "Compare exit codes. </details>", Rationale: "Two inputs changed."}}
	md := CommentMarkdown(b, a)
	visible, details, found := strings.Cut(md, "<details>")
	if !found || strings.Count(md, "</details>") != 1 || strings.Contains(md, "@team") || strings.Contains(md, b.Intent) || strings.Contains(visible, "Two inputs changed") || !strings.Contains(visible, "[`cmd/checkout.go:4`]("+b.ReviewPlan[1].URL+")") {
		t.Fatal(md)
	}
	for _, want := range []string{"Will old arguments work?", "Compare exit codes.", "go test ./cmd", "Possible data loss", "Removed test", "Check rounding."} {
		if !strings.Contains(visible, want) {
			t.Errorf("missing %q in %s", want, visible)
		}
	}
	for _, want := range []string{"AI suggestion", "cmd/checkout.go:4", "cmd/main.go:8", "Two inputs changed.", "1 file without paired test edits", "vercel example"} {
		if !strings.Contains(details, want) {
			t.Errorf("missing %q in %s", want, details)
		}
	}
	if a.Advice == nil {
		t.Fatal("mutated model report")
	}
}

func TestCommentFallbackAndBounds(t *testing.T) {
	b := Brief{ScanLimited: true, BlastRadius: BlastRadius{FileCount: 1}, ReviewPlan: []ReviewItem{{Path: "src/main.go", Reason: "Behavior change", TestStatus: "removed", Check: "Check the CLI."}}}
	a := &review.Analysis{LLM: &review.Provider{Name: "example", Error: "invalid or incomplete response"}}
	md := CommentMarkdown(b, a)
	visible, details, _ := strings.Cut(md, "<details>")
	if !strings.Contains(visible, "1 file changed") || !strings.Contains(visible, "Partial scan") || strings.Count(visible, "Check the CLI.") != 1 || strings.Contains(visible, "unavailable") || !strings.Contains(details, "unavailable") {
		t.Fatal(md)
	}
	for i := 0; i < 1000; i++ {
		b.ReviewPlan = append(b.ReviewPlan, ReviewItem{Path: strings.Repeat("a", 110), Reason: "File change"})
	}
	if md = CommentMarkdown(b, nil); len(md) > 54000 || !strings.Contains(md, "--json") || !strings.HasSuffix(md, "</details>\n") {
		t.Fatal(len(md))
	}
	b.ReviewPlan = nil
	if !strings.Contains(CommentMarkdown(b, nil), "Only tests or stories changed") {
		t.Fatal("missing story fallback")
	}
	if !strings.Contains(CommentMarkdown(Brief{}, nil), "No changes between") {
		t.Fatal("empty diff")
	}
}

func TestReviewTargetsIncludeBeyondComment(t *testing.T) {
	b := Brief{Intent: "private description", ReviewPlan: []ReviewItem{
		{Path: "first.go"}, {Path: "second.go"}, {Path: "third.go"},
		{Path: "fourth.go", Line: 8, Check: "Check output.", Command: "go test ./fourth", Tests: []Reference{{Path: "fourth_test.go", Status: "modified"}}, TestStatus: "changed"},
	}}
	got := reviewTargets(b, nil)
	if strings.Contains(got, b.Intent) || !strings.Contains(got, "fourth.go:8") || !strings.Contains(got, "fourth_test.go") || !strings.Contains(got, "go test ./fourth") {
		t.Fatal(got)
	}
}
