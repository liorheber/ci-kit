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
			if dir := path.Dir(item.Path); dir != "." && !strings.HasPrefix(dir, ".") && len(dir)+len(name) < 52 {
				name = path.Join(path.Base(dir), name)
			}
		}
		label := location(name, item.Line, item.URL)
		if item.Side == "base" {
			label += " (base)"
		}
		return label
	}
	label := text(commentReason(first))
	if ai {
		advice := analysis.Advice
		fmt.Fprintf(&out, "**%s**\n\n%s\n\n", text(advice.Focus), text(advice.Verification))
		fmt.Fprintf(&more, "**AI suggestion** · %s\n\n", text(advice.Rationale))
	} else if first.question != "" {
		fmt.Fprintf(&out, "**%s**\n\n%s\n\n", text(first.question), text(first.Check))
	} else {
		fmt.Fprintf(&out, "**%s** · %s\n\n", label, text(first.Check))
	}
	summary := "Review plan and evidence"
	fmt.Fprint(&out, "**Source** · ", where(first, true))
	if example := first.example; example != nil {
		fmt.Fprint(&out, "  \n**Related test** · ", location(path.Base(example.Path), example.Line, example.URL))
	} else if len(first.Tests) > 0 {
		ref := first.Tests[0]
		kind := "Related test"
		if ref.testStatus() == "removed" {
			kind = "Removed test"
		}
		fmt.Fprint(&out, "  \n**"+kind+"** · ", location(path.Base(ref.Path), ref.Line, ref.URL))
		if ai && ref.Assertion != "" {
			fmt.Fprint(&out, " expects ", code(ref.Assertion))
		}
	} else if ref := first.NearbyTest; ref != nil {
		fmt.Fprint(&out, "  \n**Nearby test** · ", location(path.Base(ref.Path), ref.Line, ref.URL))
	}
	out.WriteString("\n\n")
	if first.Command != "" {
		if first.example != nil {
			summary = "Test command and review plan"
			fmt.Fprintf(&more, "Run the related test in a trusted checkout.\n\n```sh\n%s -run '^%s$'\n```\n\n", first.Command, first.example.Name)
		} else {
			fmt.Fprintf(&out, "%s\n\n", code(first.Command))
		}
	}
	// Never let an advisory selection hide local data loss or permission risks.
	flagged := map[string]bool{}
	for i, item := range b.ReviewPlan {
		risk := commentReason(item)
		if (item.priority >= 10 || item.TestStatus == "removed") && !flagged[risk] {
			if i != lead || ai {
				fmt.Fprintf(&out, "**%s** · %s  \n%s\n\n", text(risk), where(item, true), text(item.Check))
			}
			flagged[risk] = true
		}
	}

	targets := summaryTargets(b.ReviewPlan, lead)
	for _, idx := range targets {
		item := b.ReviewPlan[idx]
		fmt.Fprintf(&more, "- %s · %s", where(item, false), text(item.Reason))
		if idx != lead && item.Check != first.Check {
			fmt.Fprintf(&more, "  \n  %s", text(item.Check))
		}
		for _, ev := range targetEvidence(item, location, code) {
			fmt.Fprintf(&more, "  \n  %s", ev)
		}
		more.WriteByte('\n')
	}
	if b.TestGaps > 0 {
		noun := "files"
		if b.TestGaps == 1 {
			noun = "file"
		}
		fmt.Fprintf(&more, "\n%d %s without paired test edits. Shared tests may cover these changes.\n", b.TestGaps, noun)
	}
	if len(targets) < len(b.ReviewPlan) {
		fmt.Fprintf(&more, "\nAll %d review targets · `ci-kit pr-brief --json`\n", len(b.ReviewPlan))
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
	if ai {
		summary += " · AI suggestion"
	}
	fmt.Fprintf(&out, "<details><summary>%s</summary>\n\n", summary)
	if more.Len()+out.Len() > 53000 {
		out.WriteString("Run `ci-kit pr-brief --json` for the full plan.\n")
	} else {
		out.WriteString(more.String())
	}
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

// The artifact can show the ranked inventory without putting dozens of
// targets in the conversation or repeating the PR description.
func reviewTargets(b Brief, analysis *review.Analysis) string {
	var out strings.Builder
	lead, _, _ := strings.Cut(CommentMarkdown(b, analysis), "<details>")
	out.WriteString(lead)
	if len(b.ReviewPlan) == 0 {
		return out.String()
	}
	fmt.Fprintf(&out, "## Review targets · %d\n\n", len(b.ReviewPlan))
	code := func(s string) string { return githubx.EscapeInlineCode(clean(s)) }
	location := locationLabel(true, code)
	for i, item := range b.ReviewPlan {
		if out.Len() > 52000 {
			fmt.Fprintf(&out, "%d more targets in `ci-kit pr-brief --json`.\n", len(b.ReviewPlan)-i)
			break
		}
		where := location(item.Path, item.Line, item.URL)
		if item.Side == "base" {
			where += " (base)"
		}
		fmt.Fprintf(&out, "### %d. %s · %s\n\n%s\n\n", i+1, githubx.EscapeMarkdownInline(clean(commentReason(item))), where, githubx.EscapeMarkdownInline(clean(item.Check)))
		for _, evidence := range targetEvidence(item, location, code) {
			fmt.Fprintf(&out, "- %s\n", evidence)
		}
		if item.Command != "" {
			cmd := item.Command
			if item.example != nil {
				cmd += " -run '^" + item.example.Name + "$'"
			}
			fmt.Fprintf(&out, "- In a trusted checkout run %s\n", code(cmd))
		}
		out.WriteByte('\n')
	}
	return out.String()
}
