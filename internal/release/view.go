package release

import (
	"fmt"
	"strings"

	"github.com/liorheber/ci-kit/internal/changefacts"
	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/rich"
)

// ReviewStep is advisory. Keep it out of published notes, model evidence,
// saved edits, release labels and readiness decisions.
type ReviewStep struct {
	SuggestedCopy string            `json:"suggested_copy,omitempty"`
	Declaration   *changefacts.Fact `json:"declaration,omitempty"`
	NamedInNote   *bool             `json:"named_in_note,omitempty"`
	Kind          string            `json:"kind"`
	SHA           string            `json:"sha,omitempty"`
	Impact        string            `json:"impact"`
	Check         string            `json:"check"`
	Source        *Evidence         `json:"source,omitempty"`
	URL           string            `json:"url,omitempty"`
}

func (r Report) reviewSteps() []ReviewStep {
	steps := []ReviewStep{}
	by := r.index()
	add := func(kind, sha, impact, check string, e Evidence) {
		step := ReviewStep{Kind: kind, SHA: sha, Impact: impact, Check: check}
		if e.Path != "" {
			step.Source = &e
			step.URL = githubx.BlobURL(r.Scope.Repo, e.SHA, e.Path, e.Line)
		}
		steps = append(steps, step)
	}
	for _, b := range r.Quality.Blockers {
		c := by[b.SHA]
		var ev Evidence
		for _, e := range c.Evidence {
			if b.Reason == "Missing migration guidance" && impact(e.Detail) {
				ev = e
				break
			}
		}
		fix := b.Fix
		if b.Reason == "Missing migration guidance" {
			fix = "Add Migration: with the affected callers and their upgrade steps."
			if r.Scope.PR == 0 {
				fix = r.fixCommand(c)
			}
		}
		title := b.Reason
		if ev.Path != "" {
			title = ev.Detail
		}
		add("blocker", c.SHA, title, fix, ev)
	}
	if len(r.Entries) == 0 && len(steps) == 0 {
		reason := r.exclusions()
		if reason == "" {
			reason = "No changes in the selected range"
		}
		check := "Check the comparison base and the selected audience."
		if len(r.Changes) > 0 {
			switch r.Changes[0].Excluded {
			case "internal":
				check = "Preview with --audience internal to include maintenance changes."
			case "flagged":
				check = "Confirm rollout before announcing this feature to customers."
			case "author":
				check = "Confirm Release-Note: none is intentional."
			case "docs":
				check = "Preview with --audience developers to include documentation changes."
			case "reverted", "revert":
				check = "Verify the original change and its revert cancel out."
			}
		}
		add("excluded", "", reason, check, Evidence{})
	}
	for _, c := range r.Changes {
		if c.Excluded != "" || c.Truncated {
			continue
		}
		if c.Migration != "" {
			add("migration", c.SHA, c.Migration, "Test the upgrade against the previous release.", Evidence{})
		}
		if c.Flag != "" {
			add("rollout", c.SHA, "Feature flag "+c.Flag, "Verify both flag states and identify who receives the feature.", Evidence{})
		}
		if c.Deprecated != "" {
			add("deprecation", c.SHA, c.Deprecated, "Name the replacement and the last supported version.", Evidence{})
		}
	}
	for _, c := range r.Changes {
		if c.Excluded != "" || c.Truncated || r.Audience == "customers" {
			continue
		}
		for _, f := range c.facts {
			kind := map[string]string{"added": "new", "changed": "changed", "removed": "removed"}[f.Change]
			if f.Kind == "dependency" {
				kind = "dependency"
			}
			if f.After == "false" && f.Change == "added" && (f.Kind == "option" || f.Kind == "input") {
				kind = "opt-in"
			}
			detail := f.Summary()
			if f.Kind == "dependency" {
				detail = f.Change + " " + detail
			}
			// A literal name check is reproducible. It cannot determine
			// whether the author covered the behavior in different words.
			named := false
			for _, word := range strings.FieldsFunc(c.Note, func(r rune) bool {
				return !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_@/-", r)
			}) {
				if word == f.Name {
					named = true
					break
				}
			}
			check := f.Check
			if f.Change == "added" && (f.Kind == "option" || f.Kind == "input") && !named {
				check = "The draft doesn’t name " + f.Name + ". Explain when to use it."
				if kind == "opt-in" {
					check = "The draft doesn’t name " + f.Name + ". Show how to opt in."
				}
				if f.Kind == "input" && kind == "opt-in" {
					check = "Test with " + f.Name + " omitted, then set " + f.Name + " to true and confirm the effect."
				}
			}
			add(kind, c.SHA, detail, check, Evidence{Path: f.Path, Line: f.Line, SHA: f.SHA, Detail: detail})
			step := &steps[len(steps)-1]
			f.URL = step.URL
			step.Declaration = &f
			step.NamedInNote = &named
			if !named && f.Change == "added" && !c.Breaking && c.Flag == "" && c.Deprecated == "" && c.Migration == "" && r.Quality.Ready && r.Audience == "developers" {
				step.SuggestedCopy = optionCopy(f)
			}
		}
		for _, p := range c.preview {
			if strings.HasSuffix(p.name, " action") {
				ev := p.location
				ev.Detail = p.detail
				add("fallback", c.SHA, p.name+" · "+p.detail, "Compare an omitted input with an explicit override.", ev)
			}
		}
	}
	for _, c := range r.Changes {
		if c.Excluded != "" || c.Truncated || c.Breaking {
			continue
		}
		if c.Source == "title" && len(c.facts) == 0 {
			var e Evidence
			if len(c.Evidence) > 0 {
				e = c.Evidence[0]
			}
			check := "Draft based on the title. Confirm the user impact or add Release-Note: wording."
			for _, doc := range c.Evidence {
				if doc.Detail == "Documentation updated" {
					check = "Check the title-based draft against the updated guide in " + doc.Path + "."
					e = doc
					break
				}
			}
			add("copy", c.SHA, c.Note, check, e)
		}
	}
	return steps
}

// Only offer wording for literal help that starts with an action. Never
// turn arbitrary help text into an instruction or append it to the notes.
func optionCopy(f changefacts.Fact) string {
	if f.Kind != "option" || f.Purpose == "" {
		return ""
	}
	verb, _, _ := strings.Cut(f.Purpose, " ")
	switch verb {
	case "add", "append", "build", "check", "compare", "enable", "export", "generate", "include", "list", "print", "publish", "read", "save", "send", "share", "show", "skip", "test", "use", "write":
		return sentence("Use " + f.Name + " to " + f.Purpose)
	}
	return ""
}

func (r Report) View() rich.View {
	q := r.Quality
	v := rich.View{Name: "release", Title: "Release preview", Status: r.previewStatus(), Tone: rich.Good,
		Metrics: [3]string{r.Audience, count(len(r.Entries), "note"), fmt.Sprintf("%d breaking · %d blocked", q.Breaking, len(q.Blockers))}}
	if len(q.Blockers) > 0 {
		v.Tone = rich.Danger
	} else if !q.Ready {
		v.Tone = rich.Caution
	}
	steps := r.Review
	if steps == nil {
		steps = r.reviewSteps()
	}
	if q.Ready && len(r.Entries) == 1 && len(steps) > 0 && steps[0].Kind != "copy" {
		entry := r.Entries[0]
		v.Highlights = append(v.Highlights, rich.Highlight{Label: "Draft", Title: entry.Section + " for " + r.Audience, Detail: entry.Text})
	}
	seen := map[string]bool{}
	for _, s := range steps {
		if s.Kind == "new" && seen[s.Check] {
			continue
		}
		seen[s.Check] = true
		tone := rich.Info
		switch s.Kind {
		case "blocker":
			tone = rich.Danger
		case "changed", "removed", "migration", "rollout", "deprecation", "copy", "excluded":
			tone = rich.Caution
		case "new", "opt-in":
			tone = rich.Good
		}
		label := map[string]string{"new": "New", "changed": "Changed", "opt-in": "Opt-in", "removed": "Removed", "dependency": "Dependency", "blocker": "Blocked", "excluded": "Omitted", "migration": "Upgrade", "rollout": "Rollout", "deprecation": "Deprecated", "copy": "Check copy", "fallback": "Default"}[s.Kind]
		detail := s.Check
		title := s.Impact
		if s.SuggestedCopy != "" {
			detail = s.SuggestedCopy
			title = "Consider adding " + s.Declaration.Name
			if s.Kind == "opt-in" {
				title += " · off by default"
			}
		}
		v.Highlights = append(v.Highlights, rich.Highlight{Label: label, Title: title, Detail: detail, Tone: tone})
		if len(v.Highlights) == 4 {
			break
		}
	}
	if len(v.Highlights) == 0 {
		by := r.index()
		for _, e := range r.Entries {
			if len(e.Sources) == 0 {
				continue
			}
			c := by[e.Sources[0]]
			detail := "Verify the draft against the change in " + short(c.SHA)
			if len(c.Evidence) > 0 {
				detail = "Verify against " + c.Evidence[0].Path
			}
			v.Highlights = append(v.Highlights, rich.Highlight{Label: e.Section, Title: e.Text, Detail: detail})
			if len(v.Highlights) == 3 {
				break
			}
		}
	}
	return v
}

func (r Report) writeReview(b *strings.Builder, md bool) {
	if r.documentedAlternative() != nil {
		return
	}
	by := r.index()
	shown := 0
	seen := map[string]bool{}
	for _, s := range r.Review {
		if c, ok := by[s.SHA]; s.SHA != "" && (!ok || c.Excluded != "" || c.Truncated) {
			continue
		}
		switch s.Kind {
		case "blocker", "migration", "fallback":
			continue // already shown with the draft
		}
		if s.Kind == "new" && seen[s.Check] {
			continue
		}
		seen[s.Check] = true
		if shown == 0 {
			if md {
				b.WriteString("**Before publishing**\n\n")
			} else {
				b.WriteString("\nBefore publishing\n")
			}
		}
		title, check := s.Impact, s.Check
		if f := s.Declaration; f != nil && f.Purpose != "" && s.SuggestedCopy == "" {
			title += " · " + f.Purpose
		}
		if md {
			title = githubx.EscapeMarkdownInline(title)
			check = githubx.EscapeMarkdownInline(check)
		}
		if s.Kind == "copy" {
			title = "Release wording"
		}
		if s.Source != nil {
			title += " · " + anchor(r.Scope.Repo, *s.Source, md)
		}
		fmt.Fprintf(b, "- %s · %s\n", title, check)
		if s.SuggestedCopy != "" {
			copy := s.SuggestedCopy
			if md {
				copy = githubx.EscapeMarkdownInline(copy)
			}
			fmt.Fprintf(b, "  - Suggested wording · %s\n", copy)
		}
		shown++
		if shown == 3 {
			break
		}
	}
	if shown > 0 {
		b.WriteByte('\n')
	}
}
