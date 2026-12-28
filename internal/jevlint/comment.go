package jevlint

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/liorheber/ci-kit/internal/githubx"
)

func (r Report) coverage() (int, int, int) {
	local, decisions, skipped := r.DeterministicRules, r.DecisionRules, 0
	if r.JevSkipped {
		decisions, skipped = 0, decisions
	}
	if len(r.Trace) > 0 {
		local, decisions, skipped = 0, 0, 0
		for _, t := range r.Trace {
			switch {
			case t.Status == "skipped":
				skipped++
			case t.Kind == "decision":
				decisions++
			default:
				local++
			}
		}
	}

	return local, decisions, skipped
}

// Only findings that were not posted inline belong in the status comment.
func commentMarkdown(r Report, inline int) string {
	local, decisions, skipped := r.coverage()
	title := "Passed"
	switch {
	case !r.OK:
		title = "Failed"
	case r.Warnings > 0:
		title = "Passed · " + count(r.Warnings, "warning")
	case local+decisions == 0:
		title = "No checks ran"
	}
	if inline > 0 {
		title += " · " + count(inline, "line") + " flagged inline"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "### Lint · %s\n\n", title)
	if r.Error != "" {
		fmt.Fprintf(&b, "**Error** · %s\n\n", commentText(r.Error))
	}
	if !r.OK && r.Errors == 0 && r.Warnings > 0 && r.Error == "" {
		b.WriteString("Warnings block this run because `--fail-on-warning` is set.\n\n")
	}
	switch r.SkipReason {
	case "no_rules":
		if local+skipped == 0 {
			b.WriteString("No lint rules configured. Run `ci-kit init` to create a policy.\n\n")
		}
	case "offline", "missing_api_key":
		reason := "offline mode"
		if r.SkipReason == "missing_api_key" {
			reason = "no API key available"
		}
		fmt.Fprintf(&b, "%s skipped · %s.\n\n", count(r.DecisionRules, "decision rule"), reason)
	case "out_of_scope":
		b.WriteString("No decision rules match the changed paths.\n\n")
	}
	if r.Truncated {
		n := 0
		for _, t := range r.Trace {
			if t.Reason == "partial_diff" {
				n++
			}
		}
		if n > 0 {
			fmt.Fprintf(&b, "Partial diff · skipped %s requiring the full diff.\n\n", count(n, "rule"))
		} else {
			b.WriteString("The model saw a partial diff. Review the remaining changes manually.\n\n")
		}
	}

	if len(r.Findings) == 0 && r.Error == "" && local+decisions > 0 && !r.Truncated && (!r.JevSkipped || r.DecisionRules == 0) {
		return strings.TrimSpace(b.String()) + " · " + count(local+decisions, "rule") + " ran · " + fmt.Sprint(skipped) + " skipped\n"
	}
	details := commentFindings(&b, r)
	label := "Rule coverage"
	if r.Errors > 0 {
		label = "Finding details"
	} else if r.Warnings > 0 {
		label = "Warning details"
	}
	fmt.Fprintf(&b, "\n<details><summary>%s · %s ran · %d skipped</summary>\n\n", label, count(local+decisions, "rule"), skipped)
	b.WriteString(details)
	fmt.Fprintf(&b, "\n%s · ", r.fileSummary())
	if r.Base != "" && r.Head != "" {
		fmt.Fprintf(&b, "%s · ", commentCode(fmt.Sprintf("%.8s..%.8s", r.Base, r.Head)))
	}
	fmt.Fprintf(&b, "%s · %s", count(local, "local rule"), count(decisions, "decision rule"))
	if model := strings.Trim(r.JevProvider+"/"+r.JevModel, "/"); decisions > 0 && model != "" {
		fmt.Fprintf(&b, " · %s · %s", commentCode(model), count(r.JevRequests, "request"))
	}
	b.WriteString("\n\n")
	for _, t := range r.Trace {
		if b.Len() > 52000 {
			b.WriteString("Use `--json --explain` for the full trace.\n")
			break
		}
		if t.Status == "skipped" {
			fmt.Fprintf(&b, "- Skipped %s · %s\n", commentCode(t.RuleID), commentText(strings.ReplaceAll(t.Reason, "_", " ")))
		} else if t.Witness != "" {
			fmt.Fprintf(&b, "- %s satisfied by %s\n", commentCode(t.RuleID), commentCode(t.Witness))
		}
	}
	b.WriteString("\n</details>\n")
	return b.String()
}

func commentFindings(b *strings.Builder, r Report) string {
	const visible = 2
	results := make(map[string]RuleEval, len(r.JevResults))
	for _, res := range r.JevResults {
		results[res.RuleID] = res
	}
	// Prioritize blockers without changing the report's finding order.
	var details strings.Builder
	diff := ""
	if pr := githubx.ReadPullRequest(); pr != nil && pr.Number > 0 && pr.HeadSHA == r.Head && r.Head != "" && repoPart.MatchString(pr.Owner) && repoPart.MatchString(pr.Repo) {
		diff = fmt.Sprintf("https://github.com/%s/%s/pull/%d/files", pr.Owner, pr.Repo, pr.Number)
	}
	shown := 0
	for _, warning := range []bool{false, true} {
		for _, f := range r.Findings {
			if (f.Severity == "warning") != warning {
				continue
			}
			if shown >= 5 || b.Len()+details.Len() > 40000 {
				break
			}
			action := commentAction(f, r.OK)
			if f.File == "" && diff != "" && f.Kind == "decision" {
				action = strings.TrimSuffix(action, "\n") + " [Files changed](" + diff + ")\n"
			}
			indent := ""
			if shown < visible {
				if len(r.Findings) > 1 {
					b.WriteString("- ")
				}
				b.WriteString(action)
			} else {
				details.WriteString("- " + action)
				indent = "  "
			}
			fmt.Fprintf(&details, "%s- %s", indent, commentCode(f.RuleID))
			if f.Evidence != "" && (f.Evidence != f.Message || f.Kind == "limit") {
				fmt.Fprintf(&details, " · %s", commentText(f.Evidence))
			}
			details.WriteByte('\n')
			if f.Kind == "decision" && f.Evidence != incompleteDecision {
				for _, q := range results[f.RuleID].Questions {
					if b.Len()+details.Len() > 40000 {
						details.WriteString(indent + "  - Use `--json --explain` for all questions.\n")
						break
					}
					invert := ""
					if q.Invert {
						invert = ", inverted"
					}
					fmt.Fprintf(&details, "%s  - Model estimate **%.0f%% yes** · %s (weight %g%s)\n", indent, q.Probability*100, commentText(q.Question), q.Weight, invert)
				}
			}
			shown++
		}
	}
	if shown > visible {
		fmt.Fprintf(b, "\n%s below.\n", count(shown-visible, "more finding"))
	}
	if shown < len(r.Findings) {
		fmt.Fprintf(b, "\n%s in the lint job.\n", count(len(r.Findings)-shown, "additional finding"))
	}

	return details.String()
}

func commentAction(f Finding, passed bool) string {
	label := "Error"
	if f.Severity == "warning" {
		label = "Warning"
		if passed && f.Kind == "decision" {
			label = "AI advisory"
		}
	}
	label = "**" + label + "**"
	if f.File != "" {
		loc := f.File
		if f.Line > 0 {
			loc += fmt.Sprintf(":%d", f.Line)
		}
		loc = commentCode(loc)
		if strings.HasPrefix(f.URL, "https://github.com/") && len(f.URL) <= 2048 && !strings.ContainsAny(f.URL, "()<>\\\r\n\t ") {
			loc = "[" + loc + "](" + f.URL + ")"
		}
		label += " · " + loc
	}
	if f.Kind == "limit" {
		// The CLI uses plural units even when the overage is one.
		f.Remediation = strings.ReplaceAll(f.Remediation, " 1 lines.", " 1 line.")
		f.Remediation = strings.ReplaceAll(f.Remediation, " 1 bytes.", " 1 byte.")
		if f.Message == f.Evidence {
			f.Message = ""
		}
	}
	msg := firstNonEmpty(f.Message, f.Remediation, f.Evidence, f.RuleID)
	if f.Remediation != "" && f.Remediation != msg && (f.Kind != "decision" || f.Evidence == incompleteDecision) {
		msg = strings.TrimRight(msg, ".") + ". " + f.Remediation
	}
	return label + " · " + commentText(msg) + "\n"
}

// Bound individual fields before escaping so Markdown fences stay balanced.
func commentField(s string) string {
	s = clean(s)
	if utf8.RuneCountInString(s) > 400 {
		return fmt.Sprintf("%.400s…", s)
	}
	return s
}

func commentText(s string) string {
	return githubx.EscapeMarkdownInline(commentField(s))
}

func commentCode(s string) string {
	s = commentField(s)
	if strings.ContainsAny(s, "<>@") {
		return githubx.EscapeMarkdownInline(s)
	}
	return githubx.EscapeInlineCode(s)
}

func (r Report) fileSummary() string {
	text := count(r.ChangedFiles, "changed file")
	if r.IgnoredFiles > 0 {
		text += fmt.Sprintf(" · %d ignored", r.IgnoredFiles)
	}
	return text
}
