package testcheck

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
	}, term.StripANSI(s))
	s = strings.ReplaceAll(strings.ReplaceAll(s, "##[", "# ["), "::", ": :")
	return strings.Join(strings.Fields(s), " ")
}

var order = []string{FailsAfter, Flaky, PassesBefore, NotRun, FailsBefore, Accepted, NotComparable, Skipped}

var labels = map[string]string{
	FailsAfter: "fails now", Flaky: "flaky", PassesBefore: "passed before", NotRun: "did not run", NotComparable: "can't compare",
	Accepted: "accepted", Skipped: "skipped", FailsBefore: "fails before, passes now",
}

func (t *Test) urgent() bool {
	return t.Verdict == FailsAfter || t.Verdict == Flaky || t.Verdict == PassesBefore
}

func (t *Test) cause() string {
	if t.Before != nil {
		return t.Reason + t.Before.Message
	}
	return t.Reason
}

func (r Report) prioritized() []*Test {
	list := slices.Clone(r.Tests)
	slices.SortStableFunc(list, func(a, b *Test) int { return slices.Index(order, a.Verdict) - slices.Index(order, b.Verdict) })
	return list
}

func (t *Test) before() rich.Cell {
	if t.Before == nil {
		return rich.Cell{Label: "not run"}
	}
	c := rich.Cell{Label: map[string]string{"pass": "passes", "fail": "fails", "skip": "skipped"}[t.Before.Result], Detail: clean(t.Before.Message), Tone: rich.Info}
	switch {
	case t.Verdict == PassesBefore:
		c.Tone = rich.Caution
	case t.Verdict == FailsBefore:
		c.Tone = rich.Good
	case c.Label == "":
		c.Label = "can't run"
	}
	return c
}

func (t *Test) after() rich.Cell {
	if t.After == nil || t.After.Runs == 0 {
		return rich.Cell{Label: "did not run", Detail: clean(t.Reason), Tone: rich.Caution}
	}
	c := rich.Cell{Label: fmt.Sprintf("%d of %d passed", t.After.Passed, t.After.Runs), Detail: clean(t.After.Message), Tone: rich.Good}
	if t.After.Result == "skip" {
		c.Label, c.Tone = "skipped", rich.Info
	} else if t.After.Failed > 0 {
		c.Tone = rich.Danger
	}
	return c
}

func (r Report) View() rich.View {
	s := r.Summary
	v := rich.View{Name: "test-check", Title: "New tests on old code", Status: strings.ReplaceAll(r.Status, "_", " "), Tone: rich.Good,
		Metrics: [3]string{fmt.Sprintf("%d fail before", s.FailsBefore), fmt.Sprintf("%d passed before", s.PassesBefore), fmt.Sprintf("%d flaky", s.Flaky)},
		Columns: [3]string{"Test", "Old code", "New code"}}
	switch r.Status {
	case "review", "inconclusive":
		v.Tone = rich.Caution
	case "error":
		v.Tone = rich.Danger
	case "no_tests", "preview":
		v.Tone = rich.Info
	}
	for _, t := range r.prioritized() {
		if len(v.Rows) == 5 {
			break
		}
		v.Rows = append(v.Rows, rich.Row{{Label: clean(t.Name), Detail: clean(fmt.Sprintf("%s:%d", t.Path, t.Line))}, t.before(), t.after()})
	}
	return v
}

func (r Report) headline() string {
	s := r.Summary
	n := func(count int, one, many string) string {
		if count == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", count, many)
	}
	switch r.Status {
	case "no_tests":
		return "No added or edited tests"
	case "preview":
		return n(s.Tests, "test to check", "tests to check")
	case "confirmed":
		if s.Accepted > 0 {
			return fmt.Sprintf("%s before this change, %d accepted", n(s.FailsBefore, "test fails", "tests fail"), s.Accepted)
		}
		if s.Tests == 1 {
			return "The new test fails before this change and passes after it"
		}
		return fmt.Sprintf("All %d tests fail before this change and pass after it", s.Tests)
	case "error":
		return "No test ran on the new code"
	case "inconclusive":
		if s.FailsBefore == 0 {
			return fmt.Sprintf("%d of %s compared", s.Accepted, n(s.Tests, "test", "tests"))
		}
		return fmt.Sprintf("%s before this change and %s now, %d not compared", n(s.FailsBefore, "test fails", "tests fail"),
			map[bool]string{true: "passes", false: "pass"}[s.FailsBefore == 1], s.Tests-s.FailsBefore-s.Accepted)
	}
	parts := []string{}
	if s.FailsAfter > 0 {
		parts = append(parts, n(s.FailsAfter, "test fails now", "tests fail now"))
	}
	if s.Flaky > 0 {
		parts = append(parts, n(s.Flaky, "flaky test", "flaky tests"))
	}
	if s.PassesBefore > 0 {
		parts = append(parts, n(s.PassesBefore, "test already passed before this change", "tests already passed before this change"))
	}
	return strings.Join(parts, ", ")
}

// Render keeps the terminal and job summary short. JSON has every test and run.
func (r Report) Render(markdown bool) string {
	var b strings.Builder
	text := clean
	// Commands keep "::" intact so they can be copied and run.
	visible := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
				return ' '
			}
			return r
		}, s)
	}
	code := visible
	bullet, indent := "  ", "    "
	if markdown {
		text = func(s string) string { return githubx.EscapeMarkdownInline(clean(s)) }
		code = func(s string) string { return githubx.EscapeInlineCode(visible(s)) }
		bullet, indent = "- ", "  "
		fmt.Fprintln(&b, "## Test check · "+r.headline())
	} else {
		fmt.Fprintln(&b, term.Bold("Test check · "+r.headline()))
	}
	if r.Strict && !r.OK {
		fmt.Fprintln(&b, "\nThe strict check failed.")
	}
	if r.Status == "preview" {
		fmt.Fprintf(&b, "\nNothing ran. A full check runs these %d times on %s and once on %s.\n", r.Repeat, r.Head[:12], r.Base[:12])
	} else if len(r.Tests) > 0 {
		fmt.Fprintf(&b, "\nOld code %s · new code %s, %d run%s\n", r.Base[:12], r.Head[:12], r.Repeat, map[bool]string{false: "s"}[r.Repeat == 1])
	}
	list := r.prioritized()
	last, explained := "", ""
	short := func(s string) string {
		if r := []rune(s); len(r) > 150 {
			return string(r[:149]) + "…"
		}
		return s
	}
	for i, shown := 0, 0; i < len(list); i, shown = i+1, shown+1 {
		t := list[i]
		if shown >= 20 || b.Len() > 30000 {
			fmt.Fprintf(&b, "\n%d more tests. Use --json for all of them.\n", len(list)-i)
			break
		}
		if t.Verdict != last || i == 0 {
			title := labels[t.Verdict]
			if title == "" {
				title = "would check"
			}
			title = strings.ToUpper(title[:1]) + title[1:]
			switch {
			case markdown:
				title = "### " + title
			case t.Verdict == FailsAfter || t.Verdict == Flaky:
				title = term.Red(title)
			case t.Verdict == PassesBefore || t.Verdict == NotRun || t.Verdict == NotComparable:
				title = term.Yellow(title)
			case t.Verdict == FailsBefore || t.Verdict == Accepted:
				title = term.Green(title)
			}
			fmt.Fprintf(&b, "\n%s\n", title)
			if markdown {
				b.WriteByte('\n')
			}
			last, explained = t.Verdict, ""
		}
		// One missing function or package can hold back many tests. Explain it once.
		cause, same := t.cause(), 1
		for t.Verdict == NotRun || t.Verdict == NotComparable {
			if i+same == len(list) || list[i+same].Verdict != t.Verdict || list[i+same].cause() != cause {
				break
			}
			same++
		}
		if same > 2 {
			files := []string{}
			for _, other := range list[i : i+same] {
				if !slices.Contains(files, other.Path) {
					files = append(files, other.Path)
				}
			}
			where := files[0]
			if len(files) > 1 {
				where = fmt.Sprintf("%s and %d more", files[0], len(files)-1)
			}
			fmt.Fprintf(&b, "%s%d tests in %s\n", bullet, same, text(where))
			i += same - 1
		} else {
			fmt.Fprintf(&b, "%s%s\n%s%s · %s\n", bullet, text(t.Name), indent, text(fmt.Sprintf("%s:%d", t.Path, t.Line)), t.Change)
		}
		if (t.Verdict == NotRun || t.Verdict == NotComparable) && cause == explained {
			continue
		}
		explained = cause
		if t.Verdict != FailsBefore && t.Reason != "" {
			fmt.Fprintln(&b, indent+text(t.Reason))
		}
		if t.Verdict == Accepted {
			fmt.Fprintln(&b, indent+text(t.Allowed))
		}
		for _, side := range []*Side{t.Before, t.After} {
			if side != nil && side.Message != "" && side.Message != t.Reason {
				first, _, _ := strings.Cut(side.Message, "\n")
				fmt.Fprintln(&b, indent+text(short(first)))
			}
		}
		if t.urgent() {
			fmt.Fprintln(&b, indent+code(t.Replay))
		}
	}
	if len(r.Skipped) > 0 {
		fmt.Fprintf(&b, "\nNot checked (%d)\n", len(r.Skipped))
		if markdown {
			b.WriteByte('\n')
		}
		for _, f := range r.Skipped[:min(len(r.Skipped), 5)] {
			fmt.Fprintf(&b, "%s%s · %s\n", bullet, text(f.Path), text(f.Reason))
		}
	}
	for _, note := range r.Notes {
		fmt.Fprintln(&b, "\n"+text(note))
	}
	if r.Summary.PassesBefore > 0 {
		fmt.Fprintln(&b, "\nMake the test assert what changed. If it is meant to pass on both, say why in a comment: "+code("test-check: allow <reason>"))
	}
	return b.String()
}

// Annotate marks findings on the changed lines in a GitHub Actions run.
func (r Report) Annotate() {
	for _, t := range r.prioritized() {
		if t.urgent() {
			githubx.Annotate("warning", t.Path, t.Line, clean(t.Name)+": "+t.Reason)
		}
	}
}
