package release

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/review"
)

func (r Report) index() map[string]Change {
	by := map[string]Change{}
	for _, c := range r.Changes {
		by[c.SHA] = c
	}
	return by
}
func (r Report) ref(c Change, md bool) string {
	label, target := short(c.SHA), "/commit/"+c.SHA
	if c.PR > 0 {
		label = fmt.Sprintf("#%d", c.PR)
		target = fmt.Sprintf("/pull/%d", c.PR)
	}
	if md && r.Scope.Repo != "" {
		return "[" + label + "](https://github.com/" + r.Scope.Repo + target + ")"
	}
	return label
}
func anchor(repo string, e Evidence, md bool) string {
	loc := e.Path
	if e.Line > 0 {
		loc += fmt.Sprintf(":%d", e.Line)
	}
	if !md {
		return loc
	}
	code := githubx.EscapeInlineCode(loc)
	link := githubx.BlobURL(repo, e.SHA, e.Path, e.Line)
	if link == "" {
		return code
	}
	return "[" + code + "](" + link + ")"
}

func draftWarning(r Report) string {
	var b strings.Builder
	if len(r.Quality.Blockers) > 0 {
		b.WriteString("> **Draft · Review required**  \n")
	}
	by := r.index()
	for _, f := range r.Quality.Blockers {
		text := by[f.SHA].Note
		if text != "" {
			text = githubx.EscapeMarkdownInline(text) + " "
		}
		fmt.Fprintf(&b, "> %s%s. %s  \n", text, f.Reason, f.Fix)
	}
	if len(r.Quality.Blockers) > 0 {
		b.WriteString("\n")
	}
	return b.String()
}
func (r Report) markdown() string {
	var b strings.Builder
	by := r.index()
	last := ""
	b.WriteString(draftWarning(r))
	for _, e := range r.Entries {
		if e.Section != last {
			if last != "" {
				b.WriteString("\n")
			}
			fmt.Fprintf(&b, "## %s\n\n", e.Section)
			last = e.Section
		}
		var links []string
		for _, id := range e.Sources {
			links = append(links, r.ref(by[id], true))
		}
		fmt.Fprintf(&b, "- %s", githubx.EscapeMarkdownInline(e.Text))
		if r.Audience != "customers" {
			fmt.Fprintf(&b, " (%s)", strings.Join(links, ", "))
		}
		b.WriteString("\n")
		for _, id := range e.Sources {
			if migration := by[id].Migration; migration != "" {
				fmt.Fprintf(&b, "  - %s\n", githubx.EscapeMarkdownInline(sentence(migration)))
			}
		}
	}
	return b.String()
}

func count(n int, name string) string {
	if n != 1 {
		name += "s"
	}
	return fmt.Sprintf("%d %s", n, name)
}
func (r Report) previewStatus() string {
	status := "Ready for review"
	if len(r.Entries) == 0 {
		status = "No release notes"
	}
	if n := len(r.Quality.Blockers); n > 0 {
		status = count(n, "blocker")
	}
	return status
}
func (r Report) headline() string {
	title := "Release"
	if r.Tag != "" {
		title += " " + r.Tag
	}
	if r.Scope.PR > 0 {
		title = fmt.Sprintf("Release preview · PR #%d", r.Scope.PR)
	}
	return title + " · " + r.previewStatus()
}
func (r Report) stats() string {
	summary := fmt.Sprintf("%d of %s included in %s", r.Quality.Included, count(len(r.Changes), "change"), count(len(r.Entries), "note"))
	if r.Quality.Breaking > 0 {
		summary += fmt.Sprintf(" · %d breaking", r.Quality.Breaking)
	}
	return summary
}

func (r Report) exclusions() string {
	counts := map[string]int{}
	for _, c := range r.Changes {
		if c.Excluded != "" {
			counts[c.Excluded]++
		}
	}
	var parts []string
	if n := counts["reverted"]; n > 0 {
		parts = append(parts, count(n, "reverted pair"))
	}
	for _, key := range []string{"internal", "author", "flagged", "docs", "empty"} {
		if n := counts[key]; n > 0 {
			label := map[string]string{"internal": "internal", "author": "by author", "flagged": "behind a flag", "docs": "documentation", "empty": "empty"}[key]
			parts = append(parts, fmt.Sprintf("%d %s", n, label))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "Excluded · " + strings.Join(parts, " · ")
}

func (r Report) trailerSource(c Change) string {
	if r.Scope.PR > 0 {
		return "PR description"
	}
	return "message for commit " + short(c.SHA)
}
func (r Report) fixCommand(c Change) string {
	cmd := "ci-kit release --check"
	if r.Scope.PR > 0 {
		cmd += fmt.Sprintf(" --pr %d", r.Scope.PR)
	} else {
		if r.Scope.Base != "" {
			cmd += " --since " + short(r.Scope.Base)
		}
		cmd += " --head " + short(r.Scope.Head)
	}
	if r.Audience != "developers" {
		cmd += " --audience " + r.Audience
	}
	return cmd + " --migration '" + short(c.SHA) + "=<who and how>'"
}
func (r Report) coverage() string {
	q := r.Quality
	return fmt.Sprintf("Included changes · Source evidence %d/%d · Docs updated %d/%d", q.WithEvidence, q.Included, q.Documented, q.Included)
}
func (r Report) bounds() string {
	base := r.Scope.Since
	if base == "" || base == r.Scope.Base || r.Scope.PR != 0 || len(base) > 25 {
		base = short(r.Scope.Base)
	}
	return review.Sanitize(base) + ".." + short(r.Scope.Head)
}

func (r Report) status() []string {
	var out []string
	if r.Scope.PR > 0 && len(r.Changes) > 0 {
		out = append(out, "Labels · "+strings.Join(r.Changes[0].Labels, ", "))
	}
	if a := r.Analysis; a != nil {
		if a.Skipped != "" {
			out = append(out, "AI · "+a.Skipped)
		} else {
			names := []string{}
			for _, p := range []*review.Provider{a.LLM, a.Decision} {
				if p == nil {
					continue
				}
				name := p.Name
				if p.Error != "" {
					name += " (" + p.Error + ")"
				}
				names = append(names, name)
			}
			if a.Truncated {
				names = append(names, "partial review")
			}
			out = append(out, "AI · "+strings.Join(names, " · "))
			for _, c := range r.Changes {
				v := r.assessment(c)
				if v.Rejected != "" {
					out = append(out, r.ref(c, false)+" · Model wording withheld. "+v.Rejected)
				}
				if !c.Breaking && (high(v.Breaking) || high(v.Migration)) {
					out = append(out, r.ref(c, false)+" · Jev suggests checking compatibility and migration steps.")
				}
			}
		}
	}
	if m := r.Memory; m != nil {
		out = append(out, fmt.Sprintf("Memory · %d snapshots · %d edits", len(m.History), len(m.Corrections)))
		for _, s := range m.History[:min(3, len(m.History))] {
			out = append(out, strings.TrimSpace(s.Tag+" "+short(s.Head))+" · "+s.Audience+" · "+count(s.Entries, "note")+" · "+count(s.Blockers, "blocker"))
			for _, d := range s.Deprecations {
				out = append(out, "Prior deprecation · "+d)
			}
		}
	}
	if len(r.Actions) > 0 {
		out = append(out, "GitHub · "+strings.Join(r.Actions, ", "))
	}
	return out
}

func (r Report) migrationPrompt(c Change) string {
	for _, e := range c.Evidence {
		switch {
		case strings.HasPrefix(e.Detail, "Removed option "):
			name := githubx.EscapeInlineCode(strings.TrimPrefix(e.Detail, "Removed option "))
			return "Add `Migration:` at the end of the PR description. Explain how callers using " + name + " should update their commands. " + anchor(r.Scope.Repo, e, true)
		case impact(e.Detail):
			return "Add `Migration:` at the end of the PR description. Explain who relies on the previous value and how to adapt. " + anchor(r.Scope.Repo, e, true)
		}
	}
	return "End the PR description with `Migration:` explaining who is affected and what to do."
}

func (c Change) showPreview() bool {
	return len(c.preview) > 0 && c.Excluded == "" && !c.Truncated
}

func (p previewPoint) link(repo string) string {
	// Keep the actual switch together on narrow screens.
	name, prefix, suffix := p.name, "", ""
	if cmd, option, ok := strings.Cut(name, " --"); ok {
		prefix, name = githubx.EscapeMarkdownInline(cmd)+" ", "--"+option
	} else if action, ok := strings.CutSuffix(name, " action"); ok {
		name, suffix = action, " action"
	}
	name = githubx.EscapeInlineCode(name)
	e := p.location
	if link := githubx.BlobURL(repo, e.SHA, e.Path, e.Line); link != "" {
		name = "[" + name + "](" + link + ")"
	}
	return prefix + name + suffix
}

// Keep the current release text authoritative. The documentation option
// belongs only in an eligible developer PR preview, never in r.Notes.
func (r Report) documentedAlternative() *docProposal {
	if r.Scope.PR == 0 || r.Audience != "developers" || len(r.Changes) != 1 || len(r.Entries) != 1 || !r.Quality.Ready {
		return nil
	}
	c := r.Changes[0]
	if c.Excluded != "" || c.Truncated || (c.Source != "trailer" && c.Source != "title") ||
		c.Breaking || c.Migration != "" || c.Flag != "" || c.Deprecated != "" {
		return nil
	}
	return c.proposal
}

func (p docProposal) writeSuggestion(b *strings.Builder, repo string) {
	fmt.Fprintf(b, "**Suggested release note for the PR description**\n\n`Release-Note:` %s\n\nSource · %s\n\n", githubx.EscapeMarkdownInline(p.text), anchor(repo, p.location, true))
}

// A pasteable proposal must retain the entire author's note, fit the trailer
// limit and avoid repeating a change the author has already named.
func (r Report) suggestedTrailer() string {
	if len(r.Changes) != 1 || len(r.Entries) != 1 || !r.Quality.Ready || r.Audience == "customers" {
		return ""
	}
	c := r.Changes[0]
	if !c.showPreview() || c.Source != "trailer" || c.Breaking || c.Migration != "" || c.Flag != "" || c.Deprecated != "" {
		return ""
	}
	plain := c.Note
	md := githubx.EscapeMarkdownInline(plain)
	for _, p := range c.preview {
		if p.addendum == "" || strings.Contains(strings.ToLower(plain), strings.ToLower(p.name)) {
			return ""
		}
		plain += " " + p.addendum
		before, after, _ := strings.Cut(p.addendum, p.name)
		md += " " + githubx.EscapeMarkdownInline(before) + p.link(r.Scope.Repo) + githubx.EscapeMarkdownInline(after)
	}
	if review.Sanitize(plain) != plain {
		return ""
	}
	return md
}

func (r Report) previewChecks(b *strings.Builder) {
	for _, c := range r.Changes {
		if !c.showPreview() {
			continue
		}
		b.WriteString("**Check the draft against these changes**\n\n")
		for _, point := range c.preview {
			fmt.Fprintf(b, "- %s · %s\n", point.link(r.Scope.Repo), githubx.EscapeMarkdownInline(point.detail))
		}
		b.WriteString("\n")
	}
}

// CommentMarkdown renders the single comparison from --pr without repeating
// the PR title and links that belong in the standalone summary.
func (r Report) CommentMarkdown() string {
	var b strings.Builder
	escape := githubx.EscapeMarkdownInline
	fmt.Fprintf(&b, "### Release preview · %s\n\n", r.previewStatus())
	by := r.index()
	for _, f := range r.Quality.Blockers {
		fix := escape(f.Fix)
		switch f.Reason {
		case "Missing migration guidance":
			fix = r.migrationPrompt(by[f.SHA])
		case "Missing release copy":
			fix = "End the PR description with `Release-Note:` and one sentence describing what changes for users."
		}
		fmt.Fprintf(&b, "> **%s** · %s\n\n", escape(f.Reason), fix)
	}
	proposal := r.documentedAlternative()
	draft := r.suggestedTrailer()
	if proposal != nil {
		proposal.writeSuggestion(&b, r.Scope.Repo)
	} else if draft != "" {
		fmt.Fprintf(&b, "**Suggested edit to the PR description**\n\n`Release-Note:` %s\n\n", draft)
	} else {
		for _, e := range r.Entries {
			if len(e.Sources) == 1 && e.Text == "Change "+short(e.Sources[0])+"." {
				continue
			}
			fmt.Fprintf(&b, "**Draft · %s**\n\n%s", escape(e.Section), escape(e.Text))
			for _, id := range e.Sources {
				if m := by[id].Migration; m != "" {
					fmt.Fprintf(&b, "\n\n**Migration** · %s", escape(sentence(m)))
				}
			}
			b.WriteString("\n\n")
		}

		r.previewChecks(&b)
	}
	r.writeReview(&b, true)
	b.WriteString("<details><summary>Release details</summary>\n\n")
	fmt.Fprintf(&b, "- **Audience** · %s\n", escape(r.Audience))
	if s := r.exclusions(); s != "" {
		fmt.Fprintf(&b, "- %s\n", escape(s))
	}
	for _, c := range r.Changes {
		if c.Source != "" && c.Excluded == "" {
			source := map[string]string{
				"trailer": "`Release-Note:` in the PR description",
				"title":   "PR title", "evidence": "Code changes",
				"model": "AI suggestion", "editor": "Manual edit", "memory": "Saved edit",
			}[c.Source]
			if draft != "" || proposal != nil {
				fmt.Fprintf(&b, "- **Current draft · %s** · %s\n", escape(r.Entries[0].Section), escape(c.Note))
			}
			fmt.Fprintf(&b, "- **Source** · %s\n", source)
		}
		if len(c.Labels) > 0 {
			fmt.Fprintf(&b, "- **Classification** · %s\n", escape(strings.Join(c.Labels, ", ")))
		}
		for _, e := range c.Evidence {
			if (c.showPreview() || proposal != nil) && e.Detail == "Changed file" {
				continue
			}
			if proposal != nil && e.Detail == "Documentation updated" {
				continue
			}
			fmt.Fprintf(&b, "- %s · %s\n", escape(e.Detail), anchor(r.Scope.Repo, e, true))
		}
	}
	if proposal != nil {
		b.WriteByte('\n')
		r.previewChecks(&b)
	}
	b.WriteString("\n</details>\n")
	return b.String()
}

func (r Report) Summary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "## %s\n\n%s · %s · %s\n\n", r.headline(), githubx.EscapeInlineCode(r.bounds()), r.Audience, r.stats())
	if s := r.exclusions(); s != "" {
		b.WriteString(s + "\n\n")
	}
	by := r.index()
	for _, f := range r.Quality.Blockers {
		c := by[f.SHA]
		fmt.Fprintf(&b, "### %s · %s\n\n", f.Reason, r.ref(c, true))
		for _, e := range c.Evidence[:min(2, len(c.Evidence))] {
			fmt.Fprintf(&b, "> %s · %s  \n", anchor(r.Scope.Repo, e, true), githubx.EscapeMarkdownInline(e.Detail))
		}
		fmt.Fprintf(&b, "\n%s\n\n", f.Fix)
		if f.Reason == "Missing migration guidance" {
			fmt.Fprintf(&b, "Add `Migration:` to the end of the %s and rerun on the new head. For a local preview, replace the placeholder and run\n\n```bash\n%s\n```\n\n", r.trailerSource(c), r.fixCommand(c))
		}
	}
	heading := "Preview for " + r.Audience
	proposal := r.documentedAlternative()
	if proposal != nil {
		proposal.writeSuggestion(&b, r.Scope.Repo)
		heading = "Current draft for " + r.Audience
	}
	if r.Notes != "" {
		b.WriteString("### " + heading + "\n" + strings.ReplaceAll("\n"+strings.TrimPrefix(r.Notes, draftWarning(r)), "\n## ", "\n#### ") + "\n")
	} else {
		b.WriteString("No changes selected for this audience. Check the range and exclusions.\n\n")
	}
	r.previewChecks(&b)
	r.writeReview(&b, true)
	if r.Quality.Included > 0 {
		b.WriteString(r.coverage() + "\n\n")
	}
	for _, s := range r.status() {
		fmt.Fprintf(&b, "%s  \n", githubx.EscapeMarkdownInline(s))
	}
	if r.DraftURL != "" {
		fmt.Fprintf(&b, "\n[Open draft](%s)\n", r.DraftURL)
	}
	if len(r.Changes) > 0 {
		b.WriteString("\n<details><summary>Sources and exclusions</summary>\n\n")
		for _, c := range r.Changes {
			why := c.Source
			if c.Excluded != "" {
				why = "omitted · " + c.Excluded
			}
			fmt.Fprintf(&b, "- %s · %s · %s", r.ref(c, true), why, githubx.EscapeMarkdownInline(c.Title))
			if proposal != nil {
				fmt.Fprintf(&b, " · %s", anchor(r.Scope.Repo, proposal.location, true))
			} else if len(c.Evidence) > 0 {
				fmt.Fprintf(&b, " · %s", anchor(r.Scope.Repo, c.Evidence[0], true))
			}
			b.WriteString("\n")
		}
		b.WriteString("\n</details>\n")
	}
	return b.String()
}

func wrap(b *strings.Builder, prefix, s string) {
	line := prefix
	for _, word := range strings.Fields(s) {
		if line != prefix {
			if utf8.RuneCountInString(line+" "+word) > 78 {
				b.WriteString(line + "\n")
				line = prefix
			} else {
				line += " "
			}
		}
		line += word
	}
	b.WriteString(line + "\n")
}
func (r Report) Human() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s · %s\n", r.headline(), r.Audience)
	wrap(&b, "", r.bounds()+" · "+r.stats())
	if s := r.exclusions(); s != "" {
		wrap(&b, "", s)
	}
	by := r.index()
	for _, f := range r.Quality.Blockers {
		c := by[f.SHA]
		fmt.Fprintf(&b, "\n%s · %s\n", f.Reason, r.ref(c, false))
		if len(c.Evidence) > 0 {
			e := c.Evidence[0]
			wrap(&b, "  ", anchor("", e, false)+" · "+e.Detail)
		}
		wrap(&b, "  ", f.Fix)
		if f.Reason == "Missing migration guidance" {
			wrap(&b, "  ", "Add Migration: to the end of the "+r.trailerSource(c)+" and rerun on the new head.")
			fmt.Fprintln(&b, "  For a local preview, replace the placeholder and run")
			cmd, tail, _ := strings.Cut(r.fixCommand(c), " --migration ")
			fmt.Fprintf(&b, "  %s \\\n    --migration %s\n", cmd, tail)
		}
	}
	if len(r.Entries) == 0 {
		b.WriteString("\nNo changes selected. Check the range and audience.\n")
	}
	if !r.Quality.Ready && len(r.Entries) > 0 {
		b.WriteString("\nDraft preview\n")
	}
	last := ""
	for _, e := range r.Entries {
		if e.Section != last {
			b.WriteString("\n" + e.Section + "\n")
			last = e.Section
		}
		var refs []string
		for _, id := range e.Sources {
			refs = append(refs, r.ref(by[id], false))
		}
		wrap(&b, "  ", e.Text+"  "+strings.Join(refs, ", "))
		for _, id := range e.Sources {
			if m := by[id].Migration; m != "" {
				wrap(&b, "    ", "Upgrade · "+sentence(m))
			}
		}
	}
	b.WriteString("\n")
	r.writeReview(&b, false)
	if r.Quality.Included > 0 {
		b.WriteString(r.coverage() + "\n")
	}
	for _, line := range r.status() {
		wrap(&b, "", line)
	}
	if r.DraftURL != "" {
		b.WriteString(r.DraftURL + "\n")
	}
	return b.String()
}
