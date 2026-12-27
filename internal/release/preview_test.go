package release

import (
	"strings"
	"testing"

	"github.com/liorheber/ci-kit/internal/diffparse"
)

func TestPRPreviewLinksInterfaceChangesOnly(t *testing.T) {
	h := newHistory(t)
	const cmd = `package cli
import "flag"
func configure() {
	const name = "ship"
	set := flag.NewFlagSet(name, flag.ExitOnError)
`
	base := h.commit("initial", map[string]string{
		".local.yml":                "name: start",
		"actions/check/action.yaml": "inputs:\n  target:\n    default: ''\nruns:\n  env:\n    INPUT_TARGET: ${{ inputs.target }}\n",
		"cmd/a.go":                  cmd + "    set.Bool(\"preview\", false, \"old help\")\n}\n",
		"cmd/b.go":                  cmd + "}\n",
	})
	head := h.commit("topic", map[string]string{
		".local.yml":                "name: end",
		"actions/check/action.yaml": "inputs:\n  target:\n    default: ''\nruns:\n  env:\n    INPUT_TARGET: ${{ inputs.target || github.event.pull_request.base.sha }}\n",
		"cmd/a.go":                  cmd + "    set.Bool(\"preview\", false, \"new help\")\n}\n",
		"cmd/b.go":                  cmd + "    set.Bool(\"preview\", false, \"show a draft before sending\")\n}\n",
		"cmd/b_test.go":             cmd + "    set.Bool(\"test-only\", false, \"test helper\")\n}\n",
		"README.md":                 "Drafts",
	})
	h.git("checkout", "-q", base) // Force the scanner to use the committed PR head.
	rr := fakeRemote(t, response("GET /pulls/5", 200, map[string]any{
		"number": 5, "title": "feat: preview", "body": "Release-Note: Review your message before sending.",
		"base": map[string]string{"sha": base}, "head": map[string]string{"sha": head},
	}))
	r, err := Run(Options{Cwd: h.cwd, Repo: remoteProject, PR: 5, Token: "secret-token", Transport: rr.client.Transport})
	if err != nil || !r.Quality.Ready || len(r.Changes) != 1 || len(r.Changes[0].preview) != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	body := r.CommentMarkdown()
	visible, more, _ := strings.Cut(body, "<details>")
	for _, want := range []string{"Review your message before sending.", "[`check`]", "if target is empty", "PR base SHA", "/blob/" + head + "/actions/check/action.yaml#L6", "ship [`--preview`]", "/blob/" + head + "/cmd/b.go#L6", "is opt-in.", "Suggested edit", "Release-Note:"} {
		if !strings.Contains(visible, want) {
			t.Errorf("missing %q in %s", want, body)
		}
	}
	for _, unwanted := range []string{".local.yml", "new help", "test-only", "cmd/a.go"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("unexpected %q in %s", unwanted, body)
		}
	}
	if strings.Contains(r.Notes, "--preview") || strings.Contains(r.Notes, "target") || !strings.Contains(more, "Release-Note:") || !strings.Contains(more, "README.md#L1") {
		t.Fatal(r.Notes, body)
	}
	c := &r.Changes[0]
	original := c.Note
	suffix := " The check action uses the PR base SHA if target is empty. The new ship --preview is opt-in."
	boundary := strings.Repeat("x", 200-len(suffix)-1) + "."
	c.Note = boundary
	r.Entries[0].Text = boundary
	rendered := r.suggestedTrailer()
	for _, p := range c.preview {
		rendered = strings.ReplaceAll(rendered, p.link(r.Scope.Repo), p.name)
	}
	if rendered != boundary+suffix {
		t.Fatalf("wrong copy at 200 characters: %q", rendered)
	}
	for _, note := range []string{"x" + boundary, "Use ship --preview to compose a message."} {
		c.Note = note
		r.Entries[0].Text = note
		body := r.CommentMarkdown()
		if strings.Contains(body, "Suggested edit") || !strings.Contains(body, note) || !strings.Contains(body, "Show a draft before sending. Off by default.") {
			t.Error(body)
		}
	}
	c.Note = original
	r.Entries[0].Text = original
	for _, change := range []Change{{Excluded: "author"}, {Truncated: true}} {
		change.preview = r.Changes[0].preview
		r.Changes = []Change{change}
		if strings.Contains(r.CommentMarkdown(), "--preview") {
			t.Error("showed prompts for an excluded or partial change")
		}
	}
}

func TestPRPreviewIgnoresIndirectAndUnsafeEvidence(t *testing.T) {
	h := diffparse.Hunk{Lines: []diffparse.Line{{Kind: diffparse.KindDel, Text: "INPUT_HEAD: ${{ inputs.head }}"}, {Kind: diffparse.KindAdd, NewLine: 8}}}
	for _, line := range []string{
		"INPUT_HEAD: ${{ inputs.head || secrets.PRIVATE }}",
		"INPUT_OTHER: ${{ inputs.head || github.sha }}",
		"INPUT_HEAD: ${{ inputs.other || github.ref }}",
		"# INPUT_HEAD: ${{ inputs.head || github.sha }}",
	} {
		h.Lines[1].Text = line
		if _, ok := actionFallback("actions/push/action.yml", remoteHead, h); ok {
			t.Error(line)
		}
	}
	const src = `package cli
import "flag"
func setup(input string) {
	other := flag.NewFlagSet(input, flag.ExitOnError)
	other.Bool("unknown", false, "help text")
	set := flag.NewFlagSet("build", flag.ExitOnError)
	set.String("safe", "private", "password=unsafe")
	set.Bool("quiet", false, "notify @team")
}
`
	got := optionPoints(src)
	if len(got) != 2 || got[7].detail != "New CLI option." || got[8].detail != "New CLI option. Off by default." {
		t.Fatalf("%+v", got)
	}
}

func TestPRPreviewActionableBlockers(t *testing.T) {
	for _, tc := range []struct{ detail, want string }{
		{"Removed option --legacy", "callers using `--legacy`"},
		{"DEFAULT_LIMIT changed from 60 to 10", "relies on the previous value"},
	} {
		r := Report{Scope: Scope{Repo: remoteProject, PR: 17}, Changes: []Change{{
			SHA: remoteHead, Breaking: true, Kind: "change", Evidence: []Evidence{{Path: "api.go", SHA: remoteHead, Line: 19, Detail: tc.detail}},
		}}}
		r.prepare()
		visible, _, _ := strings.Cut(r.CommentMarkdown(), "<details>")
		for _, want := range []string{"1 blocker", "`Migration:`", tc.want, "/api.go#L19"} {
			if !strings.Contains(visible, want) {
				t.Errorf("missing %s in %s", want, visible)
			}
		}
	}
	r := Report{Scope: Scope{PR: 17}, Changes: []Change{{
		SHA: remoteHead, Title: "Change " + short(remoteHead), Kind: "change", Evidence: []Evidence{{Path: "main.go"}},
	}}}
	r.prepare()
	body := r.CommentMarkdown()
	if strings.Contains(body, "Change "+short(remoteHead)) || !strings.Contains(body, "Release-Note:") {
		t.Fatal(body)
	}
}
