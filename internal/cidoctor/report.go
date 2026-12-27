package cidoctor

import (
	"fmt"
	"strings"

	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/term"
)

// Keep untrusted log text and job names inside inline code spans in summaries.
func literal(s string) string {
	return githubx.EscapeInlineCode(s)
}

var categories = map[string]string{
	"access": "Access blocked", "resources": "Runner resources", "deployment": "Deployment failure",
	"test": "Test failure", "dependencies": "Dependency mismatch", "build": "Build error",
	"lint": "Lint failure", "transient": "Likely temporary", "gofmt": "Go formatting",
	"unknown": "Cause unclear", "unavailable": "Missing logs", "oversized": "Large log",
	"timeout": "Time limit", "visual": "Visual comparison incomplete", "incomplete": "Incomplete job",
}

var decisions = map[string]string{"none": "Workflow passed", "review": "Review required", "rerun": "Retry failed jobs once", "fix": "Fix before retrying"}

func (r Report) Render(markdown bool) string {
	if r.Conclusion == "history" {
		return r.Memory.cleanupSummary() + renderIncidents(r.Repo, r.Memory.Incidents, markdown, true)
	}
	var b strings.Builder
	title := decisions[r.Decision]
	switch r.Action {
	case "rerun_requested":
		title = "Rerun requested"
	case "fix_pr":
		title = "Fix PR available"
	case "none":
		if r.Inline {
			title = "Job diagnosis  ·  " + title
		} else if r.Memory != nil && r.Memory.Recorded {
			title += "  ·  History updated"
		} else if r.RunID != 0 && !r.OK {
			title += "  ·  No changes made"
		}
	}
	if markdown {
		fmt.Fprintf(&b, "## %s\n\n", title)
	} else {
		fmt.Fprintln(&b, term.Bold(title))
	}
	if r.RunID != 0 {
		label := fmt.Sprintf("%s · %s · attempt %d", r.Repo, r.Workflow, r.Attempt)
		if len(r.SHA) >= 7 {
			label += " · commit " + r.SHA[:7]
		}
		if markdown {
			fmt.Fprintf(&b, "%s · [Run %d](%s)\n\n", literal(label), r.RunID, r.URL)
		} else {
			fmt.Fprintln(&b, term.Dim(label))
			if len(r.Findings) == 0 || r.Action != "none" {
				fmt.Fprintln(&b, r.URL)
			}
			fmt.Fprintln(&b)
		}
	}
	fmt.Fprintln(&b, r.Reason)
	for _, f := range r.Findings {
		label := f.Job
		if f.Step != "" {
			label += " / " + f.Step
		}
		category := categories[f.Category]
		if markdown {
			fmt.Fprintf(&b, "\n### %s", category)
			if label != "" {
				fmt.Fprintf(&b, " · [%s](%s)", literal(label), f.URL)
			}
			fmt.Fprint(&b, "\n\n")
			if f.Evidence != "" {
				fmt.Fprintf(&b, "> %s\n\n", literal(f.Evidence))
			}
			fmt.Fprintln(&b, f.Advice)
		} else {
			fmt.Fprintf(&b, "\n%s", term.Cyan(category))
			if label != "" {
				fmt.Fprintf(&b, "  ·  %s", label)
			}
			fmt.Fprintln(&b)
			if f.Evidence != "" {
				fmt.Fprintf(&b, "  %s\n", f.Evidence)
			}
			fmt.Fprintf(&b, "  %s\n", f.Advice)
			if f.URL != "" {
				fmt.Fprintf(&b, "  %s\n", term.Dim("Log  "+f.URL))
			}
		}
		if len(f.Files) > 0 {
			files := strings.Join(f.Files, ", ")
			if markdown {
				files = literal(files)
			}
			fmt.Fprintln(&b, "  Files  "+files)
		}
	}
	r.Analysis.render(&b, markdown)
	if r.PRURL != "" {
		fmt.Fprintf(&b, "\nReview the changes at %s\n", r.PRURL)
	}
	if r.Memory != nil {
		fmt.Fprint(&b, r.Memory.cleanupSummary())
		if len(r.Memory.Incidents) > 0 {
			fmt.Fprintln(&b)
			fmt.Fprint(&b, renderIncidents(r.Repo, r.Memory.Incidents, markdown, false))
		}
		if r.Memory.URL != "" {
			if markdown {
				fmt.Fprintf(&b, "\n[Browse CI history](%s)\n", r.Memory.URL)
			} else {
				fmt.Fprintf(&b, "\nCI history  %s\n", r.Memory.URL)
			}
		}
	}
	if r.Next != "" {
		heading := "Next step"
		if r.Inline {
			heading = "After the workflow finishes"
		} else if r.Decision == "rerun" && strings.HasPrefix(r.Next, "ci-kit ") {
			heading = "After recovery"
		}
		if markdown {
			fmt.Fprintf(&b, "\n**%s**\n\n%s\n", heading, literal(r.Next))
		} else {
			fmt.Fprintf(&b, "\n%s\n  %s\n", term.Bold(heading), r.Next)
		}
	}
	return b.String()
}
