package prbrief

import (
	"fmt"
	"path"
	"strings"

	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/review"
)

// CommentMarkdown starts at a real diff location. Keep the author's description
// and the full inventory in the standalone report instead of echoing them here.
func CommentMarkdown(b Brief, analysis *review.Analysis) string {
	var out, more strings.Builder
	n := b.BlastRadius.FileCount
	files := "files"
	if n == 1 {
		files = "file"
	}
	fmt.Fprintf(&out, "### PR brief · %d %s changed\n\n", n, files)
	if b.ScanLimited {
		out.WriteString("Partial scan. Some references and test matches may be missing.\n\n")
	}
	if len(b.ReviewPlan) == 0 {
		if n == 0 {
			return out.String() + "No changes between these revisions.\n"
		}
		return out.String() + "Only tests or stories changed.\n"
	}
	text := func(s string) string { return githubx.EscapeMarkdownInline(clean(s)) }
	code := func(s string) string { return githubx.EscapeInlineCode(clean(s)) }
	location := locationLabel(true, code)
	lead := 0
	ai := analysis != nil && analysis.Advice != nil && analysis.Advice.Target > 0 && analysis.Advice.Target <= len(b.ReviewPlan)
	if ai {
		lead = analysis.Advice.Target - 1
	}
	first := b.ReviewPlan[lead]
	where := func(item ReviewItem, compact bool) string {
		name := item.Path
		if compact && item.URL != "" {
			name = path.Base(name)
		}
		label := location(name, item.Line, item.URL)
		if item.Side == "base" {
			label += " (base)"
		}
		return label
	}
	if ai {
		advice := analysis.Advice
		fmt.Fprintf(&out, "**AI suggestion** · %s  \n%s\n\n**Verify** · %s\n\n", where(first, true), text(advice.Focus), text(advice.Verification))
		fmt.Fprintf(&more, "**Why this file** · %s\n\n", text(advice.Rationale))
	} else {
		fmt.Fprintf(&out, "**%s** · %s  \n%s\n\n", text(commentReason(first)), where(first, true), text(first.Check))
	}
	if first.Command != "" {
		fmt.Fprintf(&out, "Run %s.\n\n", code(first.Command))
	}
	summary := "Review plan and evidence"
	if b.TestGaps > 0 {
		noun := "files"
		if b.TestGaps == 1 {
			noun = "file"
		}
		summary = fmt.Sprintf("Review plan · %d %s without paired test edits", b.TestGaps, noun)
		more.WriteString("No matching test update was found for the marked files. Existing or shared tests may cover them.\n\n")
	}
	seen := map[string]bool{first.Check: true}
	flagged := map[string]bool{}
	for i, item := range b.ReviewPlan {
		label := where(item, false)
		// Keep each kind of local risk visible even when AI picks a different file.
		risk := commentReason(item)
		if (item.priority >= 10 || item.TestStatus == "removed") && !flagged[risk] {
			if i != lead || ai {
				fmt.Fprintf(&out, "**%s** · %s  \n%s\n\n", text(risk), where(item, true), text(item.Check))
				seen[item.Check] = true
			}
			flagged[risk] = true
		}
		var row strings.Builder
		fmt.Fprintf(&row, "- %s · %s", label, text(item.Reason))
		if item.TestStatus == "unchanged" || item.TestStatus == "no_match" || item.TestStatus == "removed" {
			row.WriteString(" · **No paired test update**")
		}
		if !seen[item.Check] {
			fmt.Fprintf(&row, "  \n  %s", text(item.Check))
			seen[item.Check] = true
		}
		for _, ev := range targetEvidence(item, location, code) {
			fmt.Fprintf(&row, "  \n  %s", ev)
		}
		if i != lead && item.Command != "" {
			fmt.Fprintf(&row, "  \n  Run %s.", code(item.Command))
		}
		if more.Len()+row.Len() > 44000 {
			more.WriteString("- Run `ci-kit pr-brief --json` for the complete review plan.\n")
			break
		}
		more.WriteString(row.String() + "\n")
	}
	if analysis != nil {
		// The suggestion is already above the fold. Retain provider diagnostics.
		info := *analysis
		info.Advice = nil
		if ai && info.LLM != nil {
			fmt.Fprintf(&more, "\nSuggested by %s\n", code(info.LLM.Name+" "+info.LLM.Model))
		}
		if info.Skipped != "" || info.Decision != nil || !ai {
			more.WriteString(info.Render(true))
		}
	}
	fmt.Fprintf(&out, "<details><summary>%s</summary>\n\n", summary)
	out.WriteString(more.String())
	out.WriteString("\n</details>\n")
	return out.String()
}

// A removed test is stronger evidence than a missing filename match.
func commentReason(item ReviewItem) string {
	if item.TestStatus == "removed" {
		return item.Reason + " · Removed test"
	}
	return item.Reason
}
