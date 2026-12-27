package prbrief

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/review"
)

func Human(r Report) string {
	out := summary(r.Brief, r.Analysis, false)
	if r.Comment != "" {
		out += "\nPR comment · " + clean(r.Comment) + "\n"
	}
	return out
}

func Render(b Brief) string {
	return render(b, nil)
}

func render(b Brief, analysis *review.Analysis) string {
	report := summary(b, analysis, true)
	detail := safeText(details(b), true)
	if len(report)+len(detail) > 54000 {
		detail = "Run `ci-kit pr-brief --json` for the full file inventory and review plan.\n"
	}
	return report + "\n<details><summary>Why this happened · How it's happening</summary>\n\n" + detail + "\n</details>\n"
}

func clean(s string) string { return safeText(s, false) }

func safeText(s string, formatted bool) string {
	s = strings.Map(func(r rune) rune {
		// Preserve Markdown line breaks and githubx mention separators.
		if formatted && (r == '\n' || r == '\u200b') {
			return r
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, s)
	return strings.ReplaceAll(strings.ReplaceAll(s, "##[", "# ["), "::", ": :")
}

func summary(b Brief, analysis *review.Analysis, md bool) string {
	var out strings.Builder
	title, subtitle, indent := "", "", "  "
	code := clean
	if md {
		title, subtitle, indent = "## ", "### ", "> "
		code = func(s string) string { return githubx.EscapeInlineCode(clean(s)) }
	}
	location := locationLabel(md, code)
	fmt.Fprintf(&out, "%sPR brief · %s · %d file", title, b.Classification, b.BlastRadius.FileCount)
	if b.BlastRadius.FileCount != 1 {
		out.WriteString("s")
	}
	if b.TestGaps > 0 {
		if b.TestGaps == 1 && b.BlastRadius.FileCount == 1 {
			out.WriteString(" · No matching test update")
		} else {
			fmt.Fprintf(&out, " · %d without a matching test update", b.TestGaps)
		}
	}
	out.WriteString("\n")
	if md {
		out.WriteString("\n")
	} else {
		out.WriteString("Why this happened · ")
	}
	intent := strings.Join(strings.Fields(clean(b.Intent)), " ")
	if runes := []rune(intent); len(runes) > 160 {
		intent = string(runes[:159]) + "…"
	}
	if md {
		intent = githubx.EscapeMarkdownInline(intent)
	}
	out.WriteString(intent + "\n")
	if digest := b.digest(md); digest != "" {
		out.WriteString("\n" + digest)
	}
	if b.ScanLimited {
		out.WriteString("\nSome source files exceeded scan limits. Reference and test matches are partial.\n")
	}
	if b.BlastRadius.FileCount == 0 {
		out.WriteString("\nNo changes between these revisions.\n")
	} else if len(b.ReviewPlan) == 0 && !md {
		out.WriteString("\nOnly tests or stories changed. Inspect the full inventory with --markdown.\n")
	}
	// Keep the full local ranking stable in JSON. In the short report, lead
	// with the selected evidence and avoid repeating the same generic check.
	selected := -1
	if analysis != nil && analysis.Advice != nil {
		selected = analysis.Advice.Target - 1
	}
	targets := summaryTargets(b.ReviewPlan, selected)
	checks := map[string]bool{}
	for _, idx := range targets {
		item := b.ReviewPlan[idx]
		where := location(item.Path, item.Line, item.URL)
		if item.Side == "base" {
			where += " (base)"
		}
		if item.Added+item.Removed > 0 {
			where += fmt.Sprintf(" · +%d −%d", item.Added, item.Removed)
		}
		fmt.Fprintf(&out, "\n%s%s · %s\n", subtitle, item.Reason, where)
		if md {
			out.WriteString("\n")
		}
		evidence := targetEvidence(item, location, code)
		if len(evidence) > 0 {
			sep := "\n"
			if md {
				sep = "  \n"
			}
			out.WriteString(indent + strings.Join(evidence, sep+indent) + "\n")
			if md {
				out.WriteString("\n")
			}
		}
		if idx == selected {
			out.WriteString(analysis.Render(md))
		} else if !checks[item.Check] && (selected < 0 || item.priority >= 10 || item.TestStatus == "removed") {
			if !md {
				out.WriteString(indent)
			}
			out.WriteString(item.Check)
			if item.Command != "" {
				out.WriteString(" Run " + code(item.Command) + ".")
			}
			out.WriteString("\n")
		}
		checks[item.Check] = true
		if !md && item.URL != "" {
			out.WriteString(indent + item.URL + "\n")
		}
	}
	if selected < 0 {
		out.WriteString(analysis.Render(md))
	}
	if n := len(b.ReviewPlan) - len(targets); n > 0 {
		fmt.Fprintf(&out, "\n%d more review targets in %s.\n", n, code("brief.review_plan"))
	}
	return out.String()
}

// Prefer distinct checks when several files have the same generic prompt.
// Keep high-priority findings and fill unused slots with other source links.
func summaryTargets(plan []ReviewItem, selected int) []int {
	var targets, extra []int
	seen := map[string]bool{}
	if selected >= 0 {
		targets = append(targets, selected)
		seen[plan[selected].Check] = true
	}
	for i, item := range plan {
		if len(targets) == 3 {
			break
		}
		if i == selected {
			continue
		}
		if seen[item.Check] && item.priority < 10 {
			if len(extra) < 3 {
				extra = append(extra, i)
			}
			continue
		}
		seen[item.Check] = true
		targets = append(targets, i)
	}
	return append(targets, extra[:min(len(extra), 3-len(targets))]...)
}

func locationLabel(md bool, code func(string) string) func(string, int, string) string {
	return func(name string, line int, link string) string {
		if line > 0 {
			name += ":" + itoa(line)
		}
		label := code(name)
		if md && link != "" {
			return "[" + label + "](" + link + ")"
		}
		return label
	}
}

func targetEvidence(item ReviewItem, location func(string, int, string) string, code func(string) string) []string {
	evidence := []string{}
	if len(item.Callers) > 0 {
		first := item.Callers[0]
		label := "Imported by "
		if first.Kind == "package" {
			label = "Package imported by "
		}
		ref := label + location(first.Path, first.Line, first.URL)
		if len(item.Callers) > 1 {
			ref += " and " + itoa(len(item.Callers)-1) + " more"
		}
		evidence = append(evidence, ref)
	}
	test := map[string]string{"changed": "Updated test", "removed": "Removed test", "unchanged": "Unchanged test", "no_match": "No matching test found", "unknown": "Test match unknown"}[item.TestStatus]
	if ref := item.NearbyTest; ref != nil {
		test = "No direct match. Go test changed in the same directory · " + location(ref.Path, ref.Line, ref.URL)
	}
	if test != "" {
		for _, ref := range item.Tests {
			if ref.testStatus() == item.TestStatus {
				test += " " + location(ref.Path, ref.Line, ref.URL)
				if ref.Assertion != "" {
					test += " expects " + code(ref.Assertion)
				}
				break
			}
		}
		evidence = append(evidence, test)
	}
	return evidence
}
