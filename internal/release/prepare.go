package release

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

func high(score *float64) bool { return score != nil && *score >= .85 }
func omit(c Change) bool {
	return strings.EqualFold(c.Note, "none") && !c.Breaking && c.Deprecated == ""
}
func (r Report) assessment(c Change) Assessment {
	if r.Analysis == nil {
		return Assessment{}
	}
	return r.Analysis.Results[c.SHA]
}

// Model-only safety concerns get a review label. They never override
// observed changes, invent migration instructions, or alter the release gate.
func labels(c Change, a Assessment) []string {
	out := []string{"release:" + c.Kind}
	if c.Breaking {
		out = append(out, "release:breaking-change", "release:migration-required")
	}
	if c.Flag != "" {
		out = append(out, "release:flagged")
	}
	if c.Deprecated != "" {
		out = append(out, "release:deprecated")
	}
	if high(a.UserFacing) || (a.UserFacing == nil && (c.Kind == "feature" || c.Kind == "fix")) {
		out = append(out, "release:user-facing")
	}
	if c.Truncated || c.Breaking && missingMigration(c.Migration) || !c.Breaking && (high(a.Breaking) || high(a.Migration)) || a.Rejected != "" {
		out = append(out, "release:review")
	}
	return out
}
func missingMigration(s string) bool {
	switch strings.ToLower(strings.Trim(strings.TrimSpace(s), ".!")) {
	case "", "none", "todo", "tbd", "n/a", "pending", "unknown", "-", "…", "<verified steps>", "<who and how>":
		return true
	}
	return false
}

func (r *Report) prepare() {
	q := &r.Quality
	groups := map[string]int{}
	for i := range r.Changes {
		c := &r.Changes[i]
		a := r.assessment(*c)
		c.Labels = labels(*c, a)
		if c.Excluded != "" {
			if c.Excluded == "reverted" {
				q.Reverted++
			}
			continue
		}
		block := func(reason, fix string) { q.Blockers = append(q.Blockers, Finding{c.SHA, reason, fix}) }
		if c.Truncated {
			block("Incomplete comparison", "Inspect the omitted changes and split this change before generating notes.")
		}
		if c.Breaking {
			q.Breaking++
			if missingMigration(c.Migration) {
				c.Migration = ""
				block("Missing migration guidance", "Explain who is affected and what they should do.")
			}
		}
		switch {
		case omit(*c):
			c.Excluded = "author"
		case r.Audience == "customers" && c.Flag != "" && !c.Breaking && c.Deprecated == "":
			c.Excluded = "flagged"
		case r.Audience != "internal" && c.Kind == "internal" && c.Note == "" && !high(a.UserFacing):
			c.Excluded = "internal"
		case r.Audience == "customers" && c.Kind == "docs" && c.Note == "":
			c.Excluded = "docs"
		}
		if c.Excluded != "" {
			continue
		}
		q.Included++
		if c.Documented {
			q.Documented++
		}
		if len(c.Evidence) > 0 {
			q.WithEvidence++
		} else {
			block("Missing source evidence", "Inspect this commit and verify its files before sharing the notes.")
		}
		c.Note, c.Source = wording(*c, a)
		if c.Note == "Change "+short(c.SHA)+"." {
			block("Missing release copy", "Supply a safe description with --edit.")
		}
		section := heading(*c)
		// Explicit groups keep related changes together. Deduplicate identical
		// sentences only when they share a section and retain all source SHAs.
		key := section + "\x00" + c.Note
		if c.Group != "" {
			key = section + "\x00group\x00" + c.Group
		}
		if j, ok := groups[key]; ok {
			e := &r.Entries[j]
			e.Sources = append([]string{c.SHA}, e.Sources...)
			if !strings.Contains(" "+e.Text+" ", " "+c.Note+" ") {
				e.Text = c.Note + " " + e.Text
			}
		} else {
			groups[key] = len(r.Entries)
			r.Entries = append(r.Entries, Entry{section, c.Note, []string{c.SHA}})
		}
	}
	order := map[string]int{"Breaking changes": 0, "Deprecations": 1, "New": 2, "Improvements": 3, "Fixes": 4, "Limited rollout": 5, "Documentation": 6, "Internal": 7}
	sort.SliceStable(r.Entries, func(i, j int) bool { return order[r.Entries[i].Section] < order[r.Entries[j].Section] })
	q.Ready = q.Included > 0 && len(q.Blockers) == 0
}

func heading(c Change) string {
	switch {
	case c.Breaking:
		return "Breaking changes"
	case c.Deprecated != "":
		return "Deprecations"
	case c.Flag != "":
		return "Limited rollout"
	case c.Kind == "feature":
		return "New"
	case c.Kind == "fix":
		return "Fixes"
	case c.Kind == "docs":
		return "Documentation"
	case c.Kind == "internal":
		return "Internal"
	default:
		return "Improvements"
	}
}

var sessionDays = regexp.MustCompile(`(?i)^session_?(?:lifetime_?|ttl_?)?days changed from ([0-9]+) to ([0-9]+)$`)

func wording(c Change, a Assessment) (string, string) {
	text, source := c.Note, c.Source
	if strings.EqualFold(text, "none") {
		text = ""
	}
	if text == "" {
		switch {
		case a.Note != "":
			text, source = a.Note, "model"
		case c.Breaking && len(c.Evidence) > 0 && impact(c.Evidence[0].Detail):
			text, source = c.Evidence[0].Detail, "evidence"
			if m := sessionDays.FindStringSubmatch(text); m != nil {
				text = fmt.Sprintf("Session lifetime changed from %s days to %s days", m[1], m[2])
			}
		default:
			text, source = c.Title, "title"
		}
	} else if source == "" {
		source = "trailer"
	}
	if c.Breaking {
		for _, e := range c.Evidence {
			if m := sessionDays.FindStringSubmatch(e.Detail); m != nil && strings.Contains(text, m[1]+" days") && strings.Contains(text, m[2]+" days") {
				continue
			}
			if !impact(e.Detail) || strings.Contains(text, e.Detail) {
				continue
			}
			text = sentence(text) + " " + e.Detail
		}
	}
	if c.Deprecated != "" && c.Deprecated != "Deprecation marker added" && !strings.Contains(text, c.Deprecated) {
		text = sentence(text) + " " + c.Deprecated
	}
	if c.Flag != "" && !strings.Contains(text, c.Flag) {
		text = sentence(text) + " Availability depends on " + c.Flag
	}
	return sentence(text), source
}
func impact(detail string) bool {
	return strings.HasPrefix(detail, "Removed option ") || strings.Contains(detail, " changed from ")
}
func sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	first, n := utf8.DecodeRuneInString(s)
	word := strings.Fields(s)[0]
	if !strings.ContainsAny(word, "._-/") && !strings.ContainsFunc(word[n:], unicode.IsUpper) {
		s = string(unicode.ToUpper(first)) + s[n:]
	}
	if !strings.ContainsAny(s[len(s)-1:], ".?!") {
		s += "."
	}
	return s
}
func short(s string) string { return s[:min(8, len(s))] }
