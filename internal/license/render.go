package license

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/rich"
	"github.com/liorheber/ci-kit/internal/term"
)

func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}
		return r
	}, s)
	s = strings.ReplaceAll(strings.ReplaceAll(s, "##[", "# ["), "::", ": :")
	return strings.Join(strings.Fields(s), " ")
}

func (d Result) label() string {
	if d.Version == "" {
		return d.Name
	}
	return d.Name + "@" + d.Version
}

func (d Result) identifier() string {
	if d.License != "" {
		return d.License
	}
	if d.Text != "" {
		return "unidentified terms"
	}
	return "unknown"
}

func (d Result) reason() string {
	for _, s := range d.Reasons {
		if s != "Preapproved by license.allow." {
			return s
		}
	}
	if len(d.Obligations) > 0 {
		return "Requires " + strings.Join(d.Obligations, ", ")
	}
	if len(d.Reasons) > 0 {
		return d.Reasons[0]
	}
	return "Requirements satisfied."
}

func (r Report) prioritized() []Result {
	list := slices.Clone(r.Dependencies)
	priority := func(d Result) int {
		switch {
		case d.Status == "blocked":
			return 0
		case d.Status == "review":
			return 1
		case len(d.Warnings) > 0:
			return 2
		case len(d.Obligations) > 0:
			return 3
		default:
			return 4
		}
	}
	slices.SortStableFunc(list, func(a, b Result) int { return priority(a) - priority(b) })
	return list
}

func (r Report) View() rich.View {
	s := r.Summary
	v := rich.View{Name: "license", Title: "Dependency licenses", Status: r.Status, Tone: rich.Good,
		Metrics: [3]string{fmt.Sprintf("%d allowed", s.Allowed), fmt.Sprintf("%d blocked", s.Blocked), fmt.Sprintf("%d to review", s.Review)},
		Columns: [3]string{"Dependency", "License", "Decision"}}
	if r.Status == "blocked" {
		v.Tone = rich.Danger
	} else if r.Status == "review" || s.Warnings > 0 {
		v.Tone = rich.Caution
	}
	for _, d := range r.prioritized() {
		tone := rich.Good
		if d.Status == "blocked" {
			tone = rich.Danger
		} else if d.Status == "review" || len(d.Warnings) > 0 {
			tone = rich.Caution
		}
		v.Rows = append(v.Rows, rich.Row{
			{Label: clean(d.label()), Detail: clean(d.Manifest)},
			{Label: clean(d.identifier()), Detail: clean(d.Source)},
			{Label: d.Status, Detail: clean(d.reason()), Tone: tone},
		})
		if len(v.Rows) >= 5 {
			break
		}
	}
	return v
}

// Render limits the terminal and job summary, leaving the full inventory in JSON.
func (r Report) Render(markdown bool) string {
	var b strings.Builder
	heading, bullet, indent := "", "  ", "    "
	text := clean
	if markdown {
		heading, bullet, indent = "## ", "- ", "  "
		text = func(s string) string { return githubx.EscapeMarkdownInline(clean(s)) }
	}
	s := r.Summary
	title := fmt.Sprintf("Dependency licenses · %s · %d of %d checked", r.Status, s.Checked, s.Total)
	if r.Strict && r.Status == "review" {
		title += " · strict check failed"
	}
	if !markdown {
		title = term.Bold(title)
	}
	fmt.Fprintln(&b, heading+title)
	if !markdown {
		fmt.Fprintf(&b, "%d allowed · %d blocked · %d to review · %d warnings\n", s.Allowed, s.Blocked, s.Review, s.Warnings)
	}
	if r.Base != "" {
		fmt.Fprintf(&b, "\nChanges since %s in the working tree.\n", text(r.Base))
	}
	if len(r.Gaps) > 0 {
		fmt.Fprintf(&b, "\nCoverage gaps (%d)\n\n", len(r.Gaps))
		for _, g := range r.Gaps[:min(5, len(r.Gaps))] {
			fmt.Fprintln(&b, bullet+text(g))
		}
	}
	if s.Checked > 0 && !r.PolicyConfigured {
		fmt.Fprintln(&b, "\nNo license rules configured. Add your reviewed identifiers or requirements under license in .ci-kit.yml.")
		if s.Checked > 10 {
			counts := map[string]int{}
			for _, d := range r.Dependencies {
				counts[d.identifier()]++
			}
			ids := sortedNames(counts)
			slices.SortStableFunc(ids, func(a, b string) int { return counts[b] - counts[a] })
			fmt.Fprintln(&b)
			for _, id := range ids[:min(len(ids), 12)] {
				fmt.Fprintf(&b, "%s%4d  %s\n", bullet, counts[id], text(id))
			}
			if len(ids) > 12 {
				fmt.Fprintf(&b, "%s… and %d other identifiers\n", bullet, len(ids)-12)
			}
			fmt.Fprintln(&b, "\nUse --json to inspect each package and its evidence.")
		}
	}
	if s.Checked > 0 && (r.PolicyConfigured || s.Checked <= 10) {
		b.WriteString("\n")
		list := r.prioritized()
		for i, d := range list {
			if i >= 10 || b.Len() > 30000 {
				fmt.Fprintf(&b, "\n%d more dependencies. Use --json for the full inventory.\n", len(list)-i)
				break
			}
			state := d.Status
			if !markdown {
				switch state {
				case "blocked":
					state = term.Red("✗ blocked")
				case "review":
					state = term.Yellow("? review")
				case "allowed":
					state = term.Green("✓ allowed")
				}
			}
			fmt.Fprintf(&b, "%s%s · %s · %s\n", bullet, state, text(d.label()), text(d.identifier()))
			if c := d.Change; c != nil {
				label := "Change · " + c.Kind
				if c.PreviousVersion != "" && c.PreviousVersion != d.Version {
					label += " from " + c.PreviousVersion
				}
				if c.PreviousLicense != "" && c.PreviousLicense != d.License {
					label += " · previously " + c.PreviousLicense
				}
				fmt.Fprintln(&b, indent+text(label))
			}
			source := d.Source
			if source == "" {
				source = d.Manifest
			}
			if d.Via != "" {
				source += " via " + d.Via
			}
			fmt.Fprintf(&b, "%s%s\n", indent, text(source))
			if len(d.Reasons) == 0 && len(d.Obligations) == 0 {
				fmt.Fprintln(&b, indent+text(d.reason()))
			}
			for _, reason := range d.Reasons {
				if !r.PolicyConfigured && d.Issue == "" && !d.Unverified {
					continue
				}
				fmt.Fprintln(&b, indent+text(reason))
			}
			if len(d.Obligations) > 0 {
				fmt.Fprintln(&b, indent+"Requires "+text(strings.Join(d.Obligations, ", ")))
			}
			for _, warning := range d.Warnings {
				fmt.Fprintln(&b, indent+"Warning · "+text(warning))
			}
			for _, c := range d.Checks {
				if c.Evidence != "" && (c.Result == "violated" || c.Result == "required") {
					fmt.Fprintf(&b, "%sLine %d · %s\n", indent, c.Line, text(c.Evidence))
				}
			}
			b.WriteString("\n")
		}
	}
	if r.Decision.Planned > r.Decision.Requests {
		fmt.Fprintf(&b, "Jev · %d distinct requests before limits\n", r.Decision.Planned)
	}
	if r.Decision.Requests > 0 {
		fmt.Fprintf(&b, "Jev · %s · %d requests · %d reused\n", r.Decision.Provider, r.Decision.Requests, r.Decision.Reused)
	}
	if r.Decision.SkipReason != "" {
		fmt.Fprintln(&b, "Jev · "+strings.ReplaceAll(r.Decision.SkipReason, "_", " "))
	}
	if r.Notices != nil {
		fmt.Fprintf(&b, "\nDraft notices · %s · %d included · %d missing\n", text(r.Notices.Path), r.Notices.Included, r.Notices.Missing)
	}
	return b.String()
}
