package jevlint

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/liorheber/ci-kit/internal/githubx"
	"github.com/liorheber/ci-kit/internal/gitx"
	"github.com/liorheber/ci-kit/internal/term"
)

var repoPart = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]*$`)

func (r Report) linkFindings(findings []Finding, changed []gitx.ChangedFile) {
	repo := githubx.ReadRepo()
	if repo == nil || !repoPart.MatchString(repo.Owner) || !repoPart.MatchString(repo.Name) {
		return
	}
	deleted := map[string]bool{}
	for _, f := range changed {
		deleted[f.Path] = f.Status == gitx.StatusDeleted
	}
	for i := range findings {
		f := &findings[i]
		if f.File == "" {
			continue
		}
		sha := r.Head
		if deleted[f.File] {
			sha = r.Base
		}
		parts := strings.Split(f.File, "/")
		for j, p := range parts {
			parts[j] = url.PathEscape(p)
		}
		f.URL = fmt.Sprintf("https://github.com/%s/%s/blob/%s/%s", repo.Owner, repo.Name, sha, strings.Join(parts, "/"))
		if f.Line > 0 {
			f.URL += fmt.Sprintf("#L%d", f.Line)
		}
	}
}

// Keep untrusted rule text, paths and model identifiers on one line, including
// in Actions logs where extra lines can be interpreted as workflow commands.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return ' '
		}
		return r
	}, s)
	s = strings.ReplaceAll(strings.Join(strings.Fields(s), " "), "##[", "# #[")
	if strings.HasPrefix(s, "::") {
		s = ": " + s[1:]
	}
	return s
}

func count(n int, name string) string {
	if n != 1 {
		name += "s"
	}
	return fmt.Sprintf("%d %s", n, name)
}

func Human(r Report) string {
	out := render(r, false)
	if r.Comment != "" {
		out += "\nPR comment · " + clean(r.Comment) + "\n"
	}
	return out
}

func render(r Report, md bool) string {
	var b strings.Builder
	code, text := clean, clean
	if md {
		code = func(s string) string { return githubx.EscapeInlineCode(clean(s)) }
		text = func(s string) string { return githubx.EscapeMarkdownInline(clean(s)) }
	}
	title := "Lint passed"
	if !r.OK {
		title = "Lint failed"
	}
	if r.OK {
		if r.DeterministicRules == 0 && r.JevSkipped {
			title = "No lint checks ran"
		}
		if local, models, _ := r.coverage(); len(r.Trace) > 0 && local+models == 0 {
			title = "No lint checks ran"
		}
		if r.DeterministicRules+r.DecisionRules == 0 && r.SkipReason != "out_of_scope" {
			title = "No lint rules configured"
		}
	}
	title += " · " + count(r.Errors, "error") + " · " + count(r.Warnings, "warning")
	if md {
		title = "## " + title + "\n"
	} else {
		title = term.Bold(title)
	}
	fmt.Fprintln(&b, title)
	scope := count(r.DeterministicRules, "local rule")
	if len(r.Trace) > 0 {
		ran, skipped := 0, 0
		for _, rule := range r.Trace {
			if rule.Kind == "decision" {
				continue
			}
			if rule.Status == "skipped" {
				skipped++
			} else {
				ran++
			}
		}
		scope = count(ran, "local rule") + " ran"
		if skipped > 0 {
			scope += fmt.Sprintf(" · %d skipped", skipped)
		}
	}
	fmt.Fprintf(&b, "%s · %s · %s\n", code(fmt.Sprintf("%.8s..%.8s", r.Base, r.Head)), r.fileSummary(), scope)
	if md && (r.SkipReason != "no_rules" || r.DeterministicRules == 0) {
		b.WriteString("\n")
	}
	switch r.SkipReason {
	case "no_rules":
		if r.DeterministicRules == 0 {
			fmt.Fprintf(&b, "Run %s to create a policy or supply %s.\n", code("ci-kit init"), code("--config"))
		}
	case "partial_diff":
		fmt.Fprintln(&b, "Decision rules require a complete diff. No model request was sent.")
	case "out_of_scope":
		fmt.Fprintln(&b, "No decision rules match the changed paths.")
	case "missing_api_key":
		if r.JevProvider == "" {
			fmt.Fprintf(&b, "%s skipped · no supported API key detected.\n", count(r.DecisionRules, "decision rule"))
		} else {
			fmt.Fprintf(&b, "%s skipped · no API key for %s.\n", count(r.DecisionRules, "decision rule"), code(r.JevProvider))
		}
	case "offline":
		fmt.Fprintf(&b, "%s skipped · offline mode.\n", count(r.DecisionRules, "decision rule"))
	default:
		if r.Error == "" || r.JevProvider != "" {
			fmt.Fprintf(&b, "%s · %s · %s\n", count(r.DecisionRules, "decision rule"), code(r.JevProvider+"/"+r.JevModel), count(r.JevRequests, "request"))
			if r.Truncated {
				b.WriteString("The model saw a partial diff. Check the remaining changes manually.\n")
			}
		}
	}
	if r.Error != "" {
		if md {
			fmt.Fprintf(&b, "\n**Error:** %s\n", text(r.Error))
		} else {
			fmt.Fprintf(&b, "\n%s  %s\n", term.Red("Error"), text(r.Error))
		}
	}
	if !r.OK && r.Errors == 0 && r.Error == "" {
		b.WriteString("\nWarnings block this run because --fail-on-warning is set.\n")
	}
	shown := 0
	for _, f := range r.Findings {
		if md && (shown >= 20 || b.Len() > 48000) {
			break
		}
		loc := f.File
		if f.Line > 0 {
			loc += fmt.Sprintf(":%d", f.Line)
		}
		if loc == "" {
			loc = "Whole diff"
		}
		label := code(loc)
		if md && strings.HasPrefix(f.URL, "https://github.com/") && !strings.ContainsAny(f.URL, "()\r\n ") {
			label = "[" + label + "](" + f.URL + ")"
		}
		severity := "Error"
		if f.Severity == "warning" {
			severity = "Warning"
		}
		if md {
			fmt.Fprintf(&b, "\n### %s · %s · %s\n\n", severity, label, code(f.RuleID))
		} else {
			if severity == "Warning" {
				severity = term.Yellow(severity)
			} else {
				severity = term.Red(severity)
			}
			fmt.Fprintf(&b, "\n%s  %s  ·  %s\n", severity, label, code(f.RuleID))
		}
		if f.Evidence != "" {
			if md {
				fmt.Fprintf(&b, "> %s\n\n", code(f.Evidence))
			} else {
				fmt.Fprintf(&b, "  %s\n", code(f.Evidence))
			}
		}
		msg := f.Message
		if msg == f.Evidence {
			msg = ""
		}
		if f.Remediation != f.Message {
			msg = strings.TrimSpace(msg + " " + f.Remediation)
		}
		if md {
			fmt.Fprintf(&b, "%s\n", text(msg))
		} else {
			fmt.Fprintf(&b, "  %s\n", text(msg))
		}
		shown++
	}
	if shown < len(r.Findings) {
		fmt.Fprintf(&b, "\n%d more findings. See the full lint job for details.\n", len(r.Findings)-shown)
	}
	if len(r.Trace) > 0 {
		if md {
			b.WriteString("\n<details><summary>Rule coverage</summary>\n\n")
		} else {
			b.WriteString("\nRule coverage\n")
		}
		results := make(map[string]RuleEval)
		for _, res := range r.JevResults {
			results[res.RuleID] = res
		}
		for _, t := range r.Trace {
			if md && b.Len() > 48000 {
				b.WriteString("\nUse `--json --explain` for the full trace.\n")
				break
			}
			detail := count(t.Files, "file")
			if t.Reason != "" {
				detail = strings.ReplaceAll(t.Reason, "_", " ")
			}
			if t.Witness != "" {
				detail += " · satisfied by " + code(t.Witness)
			}
			if t.Findings > 0 {
				detail += " · " + count(t.Findings, "finding")
			}
			if t.Kind == "decision" {
				detail += fmt.Sprintf(" · warn %.3f · fail %.3f", t.WarnThreshold, t.FailThreshold)
			}
			fmt.Fprintf(&b, "- %s · %s · %s · %s\n", code(t.RuleID), t.Kind, t.Status, detail)
			if res, ok := results[t.RuleID]; t.Kind == "decision" && ok && len(res.Questions) > 0 {
				fmt.Fprintf(&b, "  - Score %.3f\n", res.Score)
				for _, q := range res.Questions {
					if md && b.Len() > 48000 {
						break
					}
					invert := ""
					if q.Invert {
						invert = ", inverted"
					}
					fmt.Fprintf(&b, "  - %s (p %.3f%s, weight %.3f, value %.3f)\n", text(q.Question), q.Probability, invert, q.Weight, q.Value)
				}
			}
		}
		if md {
			b.WriteString("\n</details>\n")
		}
	}
	if len(r.Findings) > 0 && r.DeterministicRules > 0 && r.JevSkipped && (r.Config == ".ci-kit.yml" || r.Config == ".ci-kit.yaml") {
		fmt.Fprintf(&b, "\nRecheck after committing · %s\n", code(fmt.Sprintf("ci-kit lint --base %.12s --offline --explain", r.Base)))
	}
	return b.String()
}
