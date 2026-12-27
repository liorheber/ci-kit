package cidoctor

import (
	"fmt"

	"github.com/liorheber/ci-kit/internal/rich"
)

// Restrict the overview to job metadata and classifications. Log text,
// source, maintainer notes and model responses belong in the evidence.
func (r Report) View() rich.View {
	v := rich.View{Name: "ci-doctor", Title: "CI Doctor", Status: decisions[r.Decision], Tone: rich.Caution, Flow: true,
		Columns: [3]string{"Job", "Diagnosis", "Check first"}}
	if r.Conclusion == "history" {
		o := summarize(r.Memory.Incidents)
		v.Status, v.Tone = "Incident history", rich.Info
		v.Metrics = [3]string{fmt.Sprintf("%d of %d retries passed", o.RetryPassed, o.RetryPassed+o.RetryFailed), fmt.Sprintf("%d passed later", o.LaterPassed), fmt.Sprintf("%d unresolved", o.Unresolved)}
		return v
	}
	if r.OK {
		v.Tone = rich.Good
	} else if r.Decision == "fix" {
		v.Tone = rich.Danger
	}
	scope := "Saved log"
	if r.RunID != 0 {
		scope = fmt.Sprintf("Run %d", r.RunID)
	}
	action := "Read only"
	if r.Memory != nil && r.Memory.Recorded {
		action = "History updated"
	}
	if r.Action == "rerun_requested" {
		action = "Rerun requested"
	} else if r.Action == "fix_pr" {
		action = "Fix PR available"
	}
	if r.Action == "rerun_requested" || r.Action == "fix_pr" {
		v.Status = action
	}
	v.Metrics = [3]string{scope, fmt.Sprintf("Findings · %d", len(r.Findings)), action}
	for _, f := range r.Findings[:min(3, len(r.Findings))] {
		job := f.Job
		if job == "" {
			job = scope
		}
		detail := f.Step
		if detail == "" {
			detail = "Log analysis"
		}
		next := map[string]string{
			"access": "Token permissions", "resources": "Runner capacity", "deployment": "Deployment logs",
			"test": "Failing assertion", "dependencies": "Lockfile and versions", "build": "First compiler error",
			"lint": "Reported rule", "transient": "Service availability", "gofmt": "Formatting diff",
			"unavailable": "Job annotations", "oversized": "Failing log section", "timeout": "Step duration",
			"visual": "Capture logs", "incomplete": "Run cancellation",
		}[f.Category]
		if next == "" {
			next = "First failing step"
		}
		evidence := "Inspect job logs"
		if f.Evidence != "" {
			evidence = "Log evidence below"
		}
		if len(f.Files) > 0 {
			evidence = fmt.Sprintf("Files identified · %d", len(f.Files))
		}
		v.Rows = append(v.Rows, rich.Row{
			{Label: job, Detail: detail},
			{Label: categories[f.Category], Detail: evidence, Tone: rich.Caution},
			{Label: next, Detail: decisions[r.Decision], Tone: v.Tone},
		})
	}
	return v
}
