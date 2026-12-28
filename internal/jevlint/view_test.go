package jevlint

import (
	"strings"
	"testing"
)

func TestViewDistinguishesMissingAndMeasuredScores(t *testing.T) {
	r := Report{Errors: 1, Warnings: 1, Trace: []RuleTrace{
		{RuleID: "skip", Status: "skipped", Reason: "out_of_scope"},
		{RuleID: "warn", Kind: "decision", Status: "matched", WarnThreshold: .5, FailThreshold: .8},
		{RuleID: "fail", Kind: "decision", Status: "matched"},
		{RuleID: "choice", Kind: "decision", Status: "pass"},
	}, Findings: []Finding{
		{RuleID: "warn", Severity: "warning"}, {RuleID: "fail", Severity: "error", Evidence: incompleteDecision},
	}, JevResults: []RuleEval{
		{RuleID: "warn", Score: .65, Questions: []QuestionScore{{}}},
		{RuleID: "fail", Score: .9, Questions: []QuestionScore{{}}},
		{RuleID: "choice"},
	}}
	got := r.View().Overview()
	if strings.Index(got, "`fail`") > strings.Index(got, "`warn`") || !strings.Contains(got, "Score 0.650") || strings.Count(got, "Score ") != 1 || !strings.Contains(got, "Incomplete response") || !strings.Contains(got, "3 ran · 1 skipped") {
		t.Fatal(got)
	}
	r = Report{OK: true, Trace: r.Trace[:1]}
	if r.View().Status != "No checks ran" {
		t.Fatal(r.View())
	}
}
