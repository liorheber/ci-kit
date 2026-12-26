package cidoctor

import (
	"fmt"
	"strings"
)

func renderIncidents(repo string, entries []Incident, markdown, full bool) string {
	var b strings.Builder
	heading := "Related CI failures"
	if full {
		heading = "CI history for " + repo
	}
	if markdown {
		heading = "## " + heading
	}
	fmt.Fprintln(&b, heading)
	if len(entries) == 0 {
		fmt.Fprintln(&b, "\nNo recorded failures yet.")
		return b.String()
	}
	outcomes := summarize(entries)
	passed, failed := outcomes.RetryPassed, outcomes.RetryFailed
	if passed+failed > 0 {
		fmt.Fprintf(&b, "\n%d of %d observed retries passed on the same commit.\n", passed, passed+failed)
	}
	if !full && len(entries) > 4 {
		entries = entries[:4]
	}
	base := "https://github.com/" + repo
	link := func(label, url string) string {
		if markdown {
			return "[" + label + "](" + url + ")"
		}
		return label + " " + url
	}
	for _, entry := range entries {
		label := clean(entry.Workflow + " / " + entry.Job)
		if entry.Step != "" {
			label += " / " + clean(entry.Step)
		}
		label += " · " + clean(entry.Branch)
		if markdown {
			label = literal(label)
		}
		date, _, _ := strings.Cut(clean(entry.Date), "T")
		if markdown {
			date = literal(date)
		}
		run := link(fmt.Sprintf("Run %d, attempt %d", entry.Run, entry.Attempt), fmt.Sprintf("%s/actions/runs/%d/attempts/%d", base, entry.Run, entry.Attempt))
		category := categories[entry.Category]
		if entry.Signal != "" {
			signal := clean(entry.Signal)
			if markdown {
				signal = literal(signal)
			}
			category += " (" + signal + ")"
		}
		fmt.Fprintf(&b, "\n- %s · %s · %s  \n  %s  \n", date, category, run, label)
		if entry.Note != "" {
			note := clean(entry.Note)
			if markdown {
				note = literal(note)
			}
			fmt.Fprintf(&b, "  Maintainer note · %s  \n", note)
		}
		if entry.PR > 0 {
			fmt.Fprintf(&b, "  %s · ", link(fmt.Sprintf("Fix PR #%d", entry.PR), fmt.Sprintf("%s/pull/%d", base, entry.PR)))
		} else if entry.Action == "rerun_requested" {
			fmt.Fprint(&b, "  Rerun requested · ")
		} else {
			fmt.Fprint(&b, "  ")
		}
		outcome := map[string]string{"retry_passed": "Retry passed", "retry_failed": "Retry failed", "later_commit_passed": "A later commit passed"}[entry.Outcome]
		if outcome == "" {
			fmt.Fprintln(&b, "No follow-up observed")
			continue
		}
		fmt.Fprint(&b, link(outcome, fmt.Sprintf("%s/actions/runs/%d/attempts/%d", base, entry.Followup, entry.FollowupAttempt)))
		if entry.Outcome == "later_commit_passed" {
			fmt.Fprint(&b, " · "+link("Compare commits", fmt.Sprintf("%s/compare/%s...%s", base, entry.SHA, entry.FollowupSHA)))
		}
		fmt.Fprintln(&b)
	}
	return b.String()
}

func (m *Memory) cleanupSummary() string {
	if m.Pruned == 0 {
		return ""
	}
	if m.Recorded {
		return fmt.Sprintf("Removed %d old records from active CI history. Earlier Git commits remain.\n\n", m.Pruned)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Preview only. Retention would remove %d old records from active CI history.\n\n", m.Pruned)
	for _, i := range m.Expiring {
		fmt.Fprintf(&b, "- Run %d, attempt %d, job %d · %s\n", i.Run, i.Attempt, i.JobID, categories[i.Category])
	}
	fmt.Fprintln(&b)
	return b.String()
}
