package jevlint

import (
	"fmt"
	"path"
	"strings"

	"github.com/liorheber/ci-kit/internal/rich"
)

func (r Report) View() rich.View {
	local, decisions, skipped := r.coverage()
	v := rich.View{Name: "lint", Title: "Lint", Status: "Passed", Tone: rich.Good,
		Metrics: [3]string{count(r.Errors, "error"), count(r.Warnings, "warning"), fmt.Sprintf("%d ran · %d skipped", local+decisions, skipped)},
		Columns: [3]string{"Rule", "Scope", "Result"}}
	switch {
	case !r.OK:
		v.Status, v.Tone = "Failed", rich.Danger
	case local+decisions == 0:
		v.Status, v.Tone = "No checks ran", rich.Caution
	case r.Truncated:
		v.Status, v.Tone = "Passed on partial diff", rich.Caution
	case r.Warnings > 0:
		v.Status, v.Tone = "Passed with warnings", rich.Caution
	case skipped > 0:
		v.Status = "Passed with skips"
	}
	scores := map[string]float64{}
	for _, score := range r.JevResults {
		if len(score.Questions) > 0 {
			scores[score.RuleID] = score.Score
		}
	}
	failures := map[string]Finding{}
	for _, f := range r.Findings {
		if prev, ok := failures[f.RuleID]; !ok || prev.Severity == "warning" {
			failures[f.RuleID] = f
		}
	}
	// Show actionable rules first, with decision thresholds even when a
	// result falls just below the gate. Group skips by cause below.
	for _, bucket := range []string{"error", "warning", "pass"} {
		for _, t := range r.Trace {
			if t.Status == "skipped" {
				continue
			}
			f := failures[t.RuleID]
			kind := "pass"
			result := rich.Cell{Label: "Passed", Detail: "No findings", Tone: rich.Good}
			if t.Status == "matched" {
				kind = f.Severity
				result = rich.Cell{Label: kind, Detail: count(t.Findings, "finding"), Tone: rich.Danger}
				if kind == "warning" {
					result.Tone = rich.Caution
				}
			} else if t.Kind != "decision" {
				continue
			}
			if kind != bucket {
				continue
			}
			scope := rich.Cell{Label: count(t.Files, "file"), Detail: "Checked"}
			if f.File != "" {
				scope.Label = path.Base(f.File)
				if f.Line > 0 {
					scope.Detail = fmt.Sprintf("Line %d", f.Line)
				}
			}
			if t.Kind == "decision" {
				if f.Evidence == incompleteDecision {
					result.Detail = "Incomplete response"
				} else if score, ok := scores[t.RuleID]; ok {
					scope.Detail = fmt.Sprintf("Score %.3f", score)
					result.Detail = fmt.Sprintf("Warn %.3f / fail %.3f", t.WarnThreshold, t.FailThreshold)
				}
			}
			v.Rows = append(v.Rows, rich.Row{{Label: t.RuleID, Detail: t.Kind}, scope, result})
			if len(v.Rows) == 3 {
				return v
			}
		}
	}
	if len(v.Rows) == 0 && len(r.Trace) > 0 {
		outside := 0
		for _, t := range r.Trace {
			if t.Reason == "out_of_scope" {
				outside++
			}
		}
		v.Columns = [3]string{"Evaluated", "Out of scope", "Other skips"}
		reason := "All eligible rules ran"
		tone := rich.Good
		if skipped > outside {
			reason = strings.ReplaceAll(r.SkipReason, "_", " ")
			if reason == "" || r.Truncated || reason == "no rules" {
				reason = "See rule coverage"
			}
			tone = rich.Caution
		}
		v.Rows = []rich.Row{{
			{Label: count(local+decisions, "rule"), Detail: fmt.Sprintf("%d local / %d decision", local, decisions), Tone: rich.Info},
			{Label: count(outside, "rule"), Detail: "No matching paths"},
			{Label: count(skipped-outside, "rule"), Detail: reason, Tone: tone},
		}}
	}
	return v
}
