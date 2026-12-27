package prbrief

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/imports"
	"github.com/liorheber/ci-kit/internal/review"
)

// CommentMarkdown starts at a real diff location. Keep the author's description
// and the full inventory in the standalone report instead of echoing them here.
func CommentMarkdown(b Brief, analysis *review.Analysis) string {
	var out, more strings.Builder
	n := b.BlastRadius.FileCount
	files := plural(n, "file")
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
	if digest := b.digest(true); digest != "" {
		out.WriteString(digest + "\n")
	}
	if overview := changeOverview(b); overview != "" {
		fmt.Fprintf(&out, "%s\n\n", overview)
	}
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
	// Keep the local safety check and its source visible once. A model with
	// metadata alone may suggest the wrong trigger or duplicate a known check.
	local := first.priority >= 10 || first.TestStatus == "removed" || first.surface != ""
	if ai {
		advice := analysis.Advice
		if local {
			fmt.Fprintf(&more, "**AI suggestion** · %s %s\n\n%s\n\n", text(advice.Focus), text(advice.Verification), text(advice.Rationale))
		} else {
			fmt.Fprintf(&out, "**%s**\n\n%s\n\n", text(advice.Focus), text(advice.Verification))
			fmt.Fprintf(&more, "**AI suggestion** · %s\n\n", text(advice.Rationale))
		}
	}
	if (!ai || local) && first.question != "" && first.TestStatus != "removed" {
		fmt.Fprintf(&out, "**%s**\n\n%s\n\n", text(first.question), text(first.Check))
	} else if !ai || local {
		fmt.Fprintf(&out, "**%s**  \n%s  \n", label, text(first.Check))
	}
	summary := "Review plan and evidence"
	fmt.Fprint(&out, "Source · ", where(first, true))
	if example := first.example; example != nil {
		kind := "Related test"
		if first.indirect {
			kind = "Test via caller"
		}
		fmt.Fprint(&out, "  \n"+kind+" · ", location(path.Base(example.Path), example.Line, example.URL))
	} else if len(first.Tests) > 0 {
		ref := first.Tests[0]
		kind := "Related test"
		if ref.testStatus() == "removed" {
			kind = "Removed test"
		}
		fmt.Fprint(&out, "  \n"+kind+" · ", location(path.Base(ref.Path), ref.Line, ref.URL))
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
			if i != lead {
				fmt.Fprintf(&out, "**%s** · %s  \n%s\n\n", text(risk), where(item, true), text(item.Check))
			}
			flagged[risk] = true
		}
	}

	// Keep supported checks for different write paths visible even if
	// the model selected another concern or returned no usable response.
	seen := map[string]bool{}
	if first.surface != "" {
		seen[first.surface] = true
	}
	for _, item := range b.ReviewPlan {
		if item.surface == "" || seen[item.surface] {
			continue
		}
		seen[item.surface] = true
		fmt.Fprintf(&out, "**%s**  \n%s  \nSource · %s", text(item.question), text(item.Check), where(item, true))
		if test := item.example; test != nil {
			kind := "Related test"
			if item.indirect {
				kind = "Test via caller"
			}
			fmt.Fprintf(&out, "  \n%s · %s", kind, location(path.Base(test.Path), test.Line, test.URL))
		}
		out.WriteString("\n\n")
	}
	if len(seen) > 0 {
		for _, workflow := range b.ReviewPlan {
			if workflow.prOutput {
				fmt.Fprintf(&out, "**Stale results**  \nFinish the older run last. Only the latest commit’s results should appear.  \nSource · %s\n\n", where(workflow, true))
				break
			}
		}
	}
	targets := summaryTargets(b.ReviewPlan, lead)
	for _, idx := range targets {
		item := b.ReviewPlan[idx]
		fmt.Fprintf(&more, "- %s · %s", where(item, false), text(item.Reason))
		if idx != lead && item.Check != first.Check && item.surface == "" {
			fmt.Fprintf(&more, "  \n  %s", text(item.Check))
		}
		if item.example != nil {
			fmt.Fprintf(&more, "  \n  %s", location(item.example.Name, item.example.Line, item.example.URL))
			more.WriteByte('\n')
			if idx != lead && item.Command != "" {
				summary = "Test commands and review plan"
				fmt.Fprintf(&more, "  %s\n", code(item.Command+" -run '^"+item.example.Name+"$'"))
			}
			continue
		}
		for _, ev := range targetEvidence(item, location, code) {
			fmt.Fprintf(&more, "  \n  %s", ev)
		}
		more.WriteByte('\n')
	}
	if b.TestGaps > 0 {
		noun := plural(b.TestGaps, "file")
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

// Scope comes from committed changes. Never restate an author claim as fact.
func changeOverview(b Brief) string {
	seen := map[string]bool{}
	var surfaces []string
	for _, item := range b.ReviewPlan {
		if item.surface != "" && !seen[item.surface] {
			seen[item.surface] = true
			surfaces = append(surfaces, item.surface)
		}
	}
	if len(surfaces) == 0 {
		// Ground the scope in categories from changed paths, without
		// claiming to know an author's motivation or the actual behavior.
		areas := []string{}
		for _, pair := range [][2]string{{"schema", "database schema"}, {"migration", "migrations"}, {"public_api", "public interfaces"}, {"ci", "CI configuration"}, {"dependencies", "dependencies"}, {"ui", "UI components"}} {
			if b.BlastRadius.Tags[pair[0]] > 0 && len(areas) < 3 {
				areas = append(areas, pair[1])
			}
		}
		if len(areas) < 2 {
			return ""
		}
		return "This touches " + strings.Join(areas[:len(areas)-1], ", ") + " and " + areas[len(areas)-1] + "."
	}
	s := "This changes how " + strings.Join(surfaces, " and ") + " are published."
	if len(surfaces) == 2 {
		s = "This PR changes how GitHub artifacts and inline reviews are published."
	}
	for _, group := range b.Groups {
		for _, f := range group.Files {
			if imports.IsStoryFile(f.Path) {
				return s + " Storybook examples also changed."
			}
		}
	}
	return s
}

// Keep a single check for each intent. Link each affected file once, with
// focused test evidence and package commands next to the relevant group.
func reviewTargets(b Brief, analysis *review.Analysis) string {
	var out strings.Builder
	lead, _, _ := strings.Cut(CommentMarkdown(b, analysis), "<details>")
	out.WriteString(lead)
	if len(b.ReviewPlan) == 0 {
		return out.String()
	}
	type groupKey struct{ reason, check string }
	var keys []groupKey
	groups := map[groupKey][]ReviewItem{}
	for _, item := range b.ReviewPlan {
		reason := commentReason(item)
		if item.surface != "" {
			reason = item.surface
		} else if item.prOutput && reason == "Workflow change" {
			reason = "PR comment permissions"
		}
		key := groupKey{reason, item.Check}
		if len(groups[key]) == 0 {
			keys = append(keys, key)
		}
		groups[key] = append(groups[key], item)
	}
	fmt.Fprintf(&out, "## Review map · %d %s in %d %s\n\n", len(b.ReviewPlan), plural(len(b.ReviewPlan), "file"), len(keys), plural(len(keys), "group"))
	code := func(s string) string { return githubx.EscapeInlineCode(clean(s)) }
	text := func(s string) string { return githubx.EscapeMarkdownInline(clean(s)) }
	location := locationLabel(true, code)
	shown := 0
	for _, key := range keys {
		items := groups[key]
		fmt.Fprintf(&out, "### %s", text(key.reason))
		if len(items) > 1 {
			fmt.Fprintf(&out, " · %d files", len(items))
		}
		out.WriteString("\n\n")
		if key.check != "" && !strings.Contains(lead, text(key.check)) && !(len(items) > 1 && key.reason == "Behavior change") {
			fmt.Fprintf(&out, "%s\n\n", text(key.check))
		}
		var commands []string
		seen := map[string]bool{}
		byDir := key.reason == "Behavior change" && len(items) > 4
		if byDir {
			sort.SliceStable(items, func(i, j int) bool { return path.Dir(items[i].Path) < path.Dir(items[j].Path) })
		}
		dir := ""
		for _, item := range items {
			if out.Len() > 52000 {
				fmt.Fprintf(&out, "\n%d more files in `ci-kit pr-brief --json`.\n", len(b.ReviewPlan)-shown)
				return out.String()
			}
			shown++
			name := item.Path
			if byDir {
				if d := path.Dir(item.Path); dir != d {
					dir = d
					fmt.Fprintf(&out, "\n**%s**", code(dir))
					if item.Command != "" {
						fmt.Fprintf(&out, " · %s", code(item.Command))
					}
					out.WriteString("\n\n")
				}
				name = path.Base(name)
			}
			where := location(name, item.Line, item.URL)
			if item.Side == "base" {
				where += " (base)"
			}
			fmt.Fprintf(&out, "- %s", where)
			cmd := item.Command
			if ref := item.example; ref != nil {
				kind := "related test"
				if item.indirect {
					kind = "test via caller"
				}
				fmt.Fprintf(&out, " · %s %s", kind, location(ref.Name, ref.Line, ref.URL))
				if cmd != "" {
					cmd += " -run '^" + ref.Name + "$'"
				}
			} else {
				// A shared package import says little about one file.
				if len(item.Callers) > 0 && item.Callers[0].Kind == "package" {
					item.Callers = nil
				}
				for _, ev := range targetEvidence(item, location, code) {
					fmt.Fprintf(&out, " · %s", ev)
				}
			}
			if !byDir && cmd != "" && !seen[cmd] && !strings.Contains(lead, code(cmd)) {
				commands = append(commands, code(cmd))
				seen[cmd] = true
			}
			out.WriteByte('\n')
		}
		if len(commands) > 0 {
			fmt.Fprintf(&out, "\nRun in a trusted checkout\n\n- %s\n", strings.Join(commands, "\n- "))
		}
		out.WriteByte('\n')
	}
	return out.String()
}

func plural(n int, noun string) string {
	if n == 1 {
		return noun
	}
	return noun + "s"
}
